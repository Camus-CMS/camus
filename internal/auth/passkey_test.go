package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/webauthn"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

// passkeyOf is the passkey of the authenticator as an account keeps it.
func passkeyOf(a *webauthntest.Authenticator, name string) Passkey {
	return Passkey{ID: a.ID(), Name: name, PublicKey: a.PublicKey(), RPID: a.RPID, Synced: a.Synced}
}

// addPasskey adds the passkey of the authenticator in the account page of the session of the rig.
func (g *factorRig) addPasskey(device *webauthntest.Authenticator, name string) (int, answer) {
	g.t.Helper()
	var offer webauthntest.Offer
	if code := g.post("/_camus/auth/passkey/add/begin", map[string]string{"password": "a good password"}, &offer,
		withCookie(g.cookie)); code != 200 {
		g.t.Fatalf("adding a passkey begins: %d", code)
	}
	var got answer
	code := g.post("/_camus/auth/passkey/add", map[string]any{
		"token": offer.Token, "credential": device.Create(offer), "name": name,
	}, &got, withCookie(g.cookie))
	return code, got
}

// passkeySignIn signs in with the passkey of the authenticator alone.
func (g *factorRig) passkeySignIn(device *webauthntest.Authenticator) (int, answer) {
	g.t.Helper()
	var offer webauthntest.Offer
	if code := g.post("/_camus/auth/passkey/begin", map[string]string{}, &offer); code != 200 ||
		offer.Options.RPID != "example.com" || len(offer.Options.AllowCredentials) != 0 {
		g.t.Fatalf("a sign-in with a passkey begins: %d %+v", code, offer)
	}
	var got answer
	code := g.post("/_camus/auth/passkey/login", map[string]any{
		"token": offer.Token, "credential": device.Get(offer), "next": "/_camus/ui/#/media",
	}, &got)
	return code, got
}

func TestAPasskeySignsInAloneAndAsTheSecondFactorOfThePassword(t *testing.T) {
	env := newFactorRig(t, nil)
	rec := env.audited()
	password := map[string]string{"username": "anna", "password": "a good password"}
	var got answer
	env.post("/_camus/auth/login", password, &got)

	// The account page adds a passkey, which the password confirms.
	if code := env.post("/_camus/auth/passkey/add/begin", map[string]string{"password": "wrong"}, &got,
		withCookie(env.cookie)); code != 403 {
		t.Fatalf("a wrong password: %d %+v", code, got)
	}
	var offer webauthntest.Offer
	env.post("/_camus/auth/passkey/add/begin", map[string]string{"password": "a good password"}, &offer,
		withCookie(env.cookie))
	user, _ := env.s.Store.Get("anna")
	if offer.Options.RP.ID != "example.com" || offer.Options.User.Name != "anna" ||
		offer.Options.User.ID != webauthn.Encoding.EncodeToString([]byte(user.ID)) || len(offer.Options.Hints) != 0 {
		t.Fatalf("what the browser is asked: %+v", offer.Options)
	}
	key := webauthntest.New(t, false)
	if code, got := env.addPasskey(key, "YubiKey"); code != 204 {
		t.Fatalf("adding the passkey: %d %+v", code, got)
	}
	user, _ = env.s.Store.Get("anna")
	if len(user.Passkeys) != 1 || user.Passkeys[0].Name != "YubiKey" || user.Passkeys[0].RPID != "example.com" ||
		user.Passkeys[0].Synced || !slices.Equal(user.Passkeys[0].Transports, []string{"internal"}) {
		t.Fatalf("the passkey: %+v", user.Passkeys)
	}
	if updates := rec.Find(audit.ActionUserUpdate); len(updates) == 0 ||
		fmt.Sprint(updates[len(updates)-1].Details["changed"]) != "[passkeys]" ||
		updates[len(updates)-1].Details["passkeys"] != 1 {
		t.Fatalf("the audit hears of it: %+v", updates)
	}
	if code, got := env.addPasskey(key, "again"); code != 409 || got.Error != "This passkey is added already." {
		t.Fatalf("the same passkey twice: %d %+v", code, got)
	}

	// The passkey signs in alone, without the name of the account.
	env.cookie = nil
	if code, got := env.passkeySignIn(key); code != 200 || got.Redirect != "/_camus/ui/#/media" || env.cookie == nil {
		t.Fatalf("the passkey signs in: %d %+v", code, got)
	}
	p := env.s.Authenticate(cookieRequest(env.cookie))
	if p == nil || p.User != "anna" || p.Via != PasskeyProvider || !slices.Equal(p.Factors.Methods, []string{"hwk"}) ||
		p.Factors.Level != authz.LevelPhishingResistantHardware || p.Factors.Strength() != authz.DeviceBound {
		t.Fatalf("the session: %+v", p)
	}
	logins := rec.Find(audit.ActionLogin)
	if last := logins[len(logins)-1]; last.Actor.Via != PasskeyProvider || last.Actor.Level != "phrh" ||
		!last.Actor.MFA {
		t.Fatalf("the record of the sign-in: %+v", last.Actor)
	}
	if user, _ := env.s.Store.Get("anna"); user.Passkeys[0].LastUsed.IsZero() || user.LastLogin.IsZero() {
		t.Errorf("when it was used: %+v", user.Passkeys[0])
	}

	// An answer counts once; a passkey nobody has, or one answering another address, signs nobody in.
	var replay webauthntest.Offer
	env.post("/_camus/auth/passkey/begin", map[string]string{}, &replay)
	body := map[string]any{"token": replay.Token, "credential": key.Get(replay)}
	env.post("/_camus/auth/passkey/login", body, &got)
	env.cookie = nil
	if code := env.post("/_camus/auth/passkey/login", body, &got); code != 401 || !strings.Contains(got.Error,
		"took too long") || env.cookie != nil {
		t.Fatalf("the same answer twice: %d %+v", code, got)
	}
	if code, got := env.passkeySignIn(webauthntest.New(t, false)); code != 401 ||
		got.Error != "The passkey was not accepted." {
		t.Fatalf("a passkey nobody has: %d %+v", code, got)
	}
	logins = rec.Find(audit.ActionLogin)
	if last := logins[len(logins)-1]; last.Result != audit.ResultDenied || last.Details["reason"] != refusedPasskey {
		t.Fatalf("the refusal is recorded: %+v", last)
	}
	key.Origin = "http://camus.example.net"
	if code, got := env.passkeySignIn(key); code != 401 || env.cookie != nil {
		t.Fatalf("an answer for another address: %d %+v", code, got)
	}
	key.Origin = "http://example.com"

	// The password needs the passkey now, which the browser is asked for by its ID.
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "verify" || got.Code.Token != "" ||
		got.Passkey.Token == "" || len(got.Passkey.Options.AllowCredentials) != 1 ||
		got.Passkey.Options.AllowCredentials[0].ID != key.ID() || env.cookie != nil {
		t.Fatalf("the password asks for the passkey: %+v", got)
	}
	if code := env.post("/_camus/auth/passkey/second", map[string]any{
		"token": got.Passkey.Token, "credential": key.Get(got.Passkey),
	}, &got); code != 200 || env.cookie == nil {
		t.Fatalf("the passkey ends the sign-in: %d %+v", code, got)
	}
	if p := env.s.Authenticate(cookieRequest(env.cookie)); p.Via != PasswordProvider ||
		!slices.Equal(p.Factors.Methods, []string{"pwd", "hwk"}) || p.Factors.Strength() != authz.DeviceBound {
		t.Fatalf("the session: %+v", p)
	}
	if err := env.s.startSession(httptest.NewRecorder(), req("10.0.0.1"), user, PasswordProvider, passwordOnly(),
		""); !errors.Is(err, ErrNoSecondFactor) {
		t.Fatalf("the password alone: %v", err)
	}

	// The account page shows it; its password takes it away, and the password signs in alone again.
	status, _ := env.s.SecondFactorStatus("anna")
	if len(status.Passkeys) != 1 || status.Passkeys[0].Name != "YubiKey" || status.Passkeys[0].LastUsed == nil {
		t.Fatalf("status: %+v", status)
	}
	if code := env.post("/_camus/auth/passkey/remove", map[string]string{"id": "nothing", "password": "a good password"},
		&got, withCookie(env.cookie)); code != 404 {
		t.Fatalf("a passkey the account does not have: %d %+v", code, got)
	}
	if code := env.post("/_camus/auth/passkey/remove", map[string]string{
		"id": key.ID(), "password": "a good password",
	}, &got, withCookie(env.cookie)); code != 204 {
		t.Fatalf("taking it away: %d %+v", code, got)
	}
	env.cookie = nil
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "" || env.cookie == nil {
		t.Fatalf("the password alone: %+v", got)
	}
}

func TestAPasskeyThatIsNotRightSignsNobodyIn(t *testing.T) {
	env := newFactorRig(t, nil)
	rec := env.audited()
	var got answer
	env.post("/_camus/auth/login", map[string]string{"username": "anna", "password": "a good password"}, &got)

	// One that does not verify the person is not added.
	silent := webauthntest.New(t, false)
	silent.Silent = true
	if code, got := env.addPasskey(silent, ""); code != 422 || got.Error != "The passkey was not accepted." {
		t.Fatalf("a passkey that does not verify the person: %d %+v", code, got)
	}

	// The counter of a key that keeps one only rises: one that goes back betrays a copy.
	key := webauthntest.New(t, false)
	key.Count = 5
	if code, _ := env.addPasskey(key, ""); code != 204 {
		t.Fatal("adding the passkey")
	}
	if user, _ := env.s.Store.Get("anna"); user.Passkeys[0].Name != "Passkey" || user.Passkeys[0].SignCount != 6 {
		t.Fatalf("the passkey: %+v", user.Passkeys[0])
	}
	copied := *key
	if code, _ := env.passkeySignIn(key); code != 200 {
		t.Fatal("the passkey signs in")
	}
	if code, got := env.passkeySignIn(&copied); code != 401 || got.Error != "The passkey was not accepted." {
		t.Fatalf("a copy: %d %+v", code, got)
	}
	logins := rec.Find(audit.ActionLogin)
	if last := logins[len(logins)-1]; last.Details["reason"] != refusedPasskeyCopied || last.Target["user"] != "anna" {
		t.Fatalf("the copy is recorded: %+v", last)
	}

	// Too many wrong answers from an address are throttled.
	stranger := webauthntest.New(t, false)
	for range 5 {
		env.passkeySignIn(stranger)
	}
	if code, got := env.passkeySignIn(key); code != 429 {
		t.Fatalf("throttled: %d %+v", code, got)
	}
}

func TestAPolicyCanRequireAPasskey(t *testing.T) {
	env := newFactorRig(t, func(c *Config) { c.Policy = onlyAdmins{need: authz.PhishingResistant} })
	if _, _, err := env.s.CreateUser(context.Background(), "t", NewUser{
		Username: "root", Roles: []string{"admin"}, Password: "a good password",
	}); err != nil {
		t.Fatal(err)
	}
	password := map[string]string{"username": "root", "password": "a good password"}

	// The administrator sets up a passkey at the sign-in: an app does not count.
	var got answer
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "setup" || got.App.Token != "" ||
		got.Passkey.Token == "" || got.DeviceBound || env.cookie != nil {
		t.Fatalf("the sign-in sets up a passkey: %+v", got)
	}
	phone := webauthntest.New(t, true)
	if code := env.post("/_camus/auth/passkey/second/new", map[string]any{
		"token": got.Passkey.Token, "credential": phone.Create(got.Passkey), "name": "iPhone",
	}, &got); code != 200 || env.cookie == nil {
		t.Fatalf("the new passkey signs in: %d %+v", code, got)
	}
	p := env.s.Authenticate(cookieRequest(env.cookie))
	if !slices.Equal(p.Factors.Methods, []string{"pwd", "swk"}) || p.Factors.Strength() != authz.PhishingResistant {
		t.Fatalf("the session: %+v", p)
	}
	status, _ := env.s.SecondFactorStatus("root")
	if status.Needs != "phishing_resistant" || len(status.Passkeys) != 1 || !status.Passkeys[0].Synced {
		t.Fatalf("status: %+v", status)
	}

	// Its last passkey stays; an app it has is not asked for, nor does a code of it start a session.
	if code := env.post("/_camus/auth/passkey/remove", map[string]string{
		"id": phone.ID(), "password": "a good password",
	}, &got, withCookie(env.cookie)); code != 409 || !strings.Contains(got.Error, "needs a second factor") {
		t.Fatalf("the last passkey: %d %+v", code, got)
	}
	if _, err := env.s.Store.Update(context.Background(), "root", func(x *User) error {
		x.SecondFactor = &SecondFactor{Secret: "x"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	env.cookie = nil
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "verify" || got.Code.Token != "" ||
		got.Passkey.Token == "" {
		t.Fatalf("only the passkey is asked for: %+v", got)
	}
	root, _ := env.s.Store.Get("root")
	if err := env.s.startSession(httptest.NewRecorder(), req("10.0.0.1"), root, PasswordProvider,
		withSecondFactor(MethodOTP), ""); !errors.Is(err, ErrNoSecondFactor) {
		t.Fatalf("a code of the app: %v", err)
	}

	// Where the policy requires a passkey that never leaves its device, a synced one is not added, and does not sign
	// in alone either.
	strict := newFactorRig(t, func(c *Config) { c.Policy = onlyAdmins{need: authz.DeviceBound} })
	rec := strict.audited()
	if _, _, err := strict.s.CreateUser(context.Background(), "t", NewUser{
		Username: "root", Roles: []string{"admin"}, Password: "a good password",
	}); err != nil {
		t.Fatal(err)
	}
	strict.post("/_camus/auth/login", password, &got)
	if !got.DeviceBound || !slices.Equal(got.Passkey.Options.Hints, []string{"security-key"}) {
		t.Fatalf("a passkey that stays on its device: %+v", got)
	}
	synced := webauthntest.New(t, true)
	if code := strict.post("/_camus/auth/passkey/second/new", map[string]any{
		"token": got.Passkey.Token, "credential": synced.Create(got.Passkey),
	}, &got); code != 422 || !strings.Contains(got.Error, "synced") || strict.cookie != nil {
		t.Fatalf("a synced passkey: %d %+v", code, got)
	}
	if _, err := strict.s.Store.Update(context.Background(), "root", func(x *User) error {
		x.Passkeys = append(x.Passkeys, passkeyOf(synced, "iPhone"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	strictRoot, _ := strict.s.Store.Get("root")
	synced.Handle = []byte(strictRoot.ID)
	if code, got := strict.passkeySignIn(synced); code != 403 ||
		got.Error != "Your account needs a passkey that stays on its device." || strict.cookie != nil {
		t.Fatalf("a synced passkey alone: %d %+v", code, got)
	}
	logins := rec.Find(audit.ActionLogin)
	if last := logins[len(logins)-1]; last.Details["reason"] != refusedNoSecondFactor {
		t.Fatalf("the refusal is recorded: %+v", last)
	}
	key := webauthntest.New(t, false)
	strict.post("/_camus/auth/login", password, &got)
	if code := strict.post("/_camus/auth/passkey/second/new", map[string]any{
		"token": got.Passkey.Token, "credential": key.Create(got.Passkey), "name": "YubiKey",
	}, &got); code != 200 {
		t.Fatalf("a security key: %d %+v", code, got)
	}
	if p := strict.s.Authenticate(cookieRequest(strict.cookie)); p.Factors.Strength() != authz.DeviceBound {
		t.Fatalf("the session: %+v", p)
	}
}

func TestTheAppAndThePasskeysStandInForEachOther(t *testing.T) {
	env := newFactorRig(t, func(c *Config) { c.SecondFactor = SecondFactorRequired })
	password := map[string]string{"username": "anna", "password": "a good password"}
	var got answer
	if env.post("/_camus/auth/login", password, &got) != 200 || got.App.Token == "" || got.Passkey.Token == "" {
		t.Fatalf("the sign-in offers an app and a passkey: %+v", got)
	}
	key := webauthntest.New(t, false)
	if code := env.post("/_camus/auth/passkey/second/new", map[string]any{
		"token": got.Passkey.Token, "credential": key.Create(got.Passkey), "name": "YubiKey",
	}, &got); code != 200 {
		t.Fatalf("a passkey: %d %+v", code, got)
	}

	// With an app as well, the app may go: the passkey stays the second factor; the last one may not.
	var setup Setup
	env.post("/_camus/auth/second-factor/begin", map[string]string{"password": "a good password"}, &setup,
		withCookie(env.cookie))
	if code := env.post("/_camus/auth/second-factor", map[string]string{
		"token": setup.Token, "code": env.code(setup.Secret),
	}, &got, withCookie(env.cookie)); code != 200 {
		t.Fatalf("the app: %d %+v", code, got)
	}
	env.cookie = nil
	if env.post("/_camus/auth/login", password, &got) != 200 || got.Code.Token == "" || got.Passkey.Token == "" {
		t.Fatalf("the password asks for either: %+v", got)
	}
	if code := env.post("/_camus/auth/passkey/second", map[string]any{
		"token": got.Passkey.Token, "credential": key.Get(got.Passkey),
	}, &got); code != 200 {
		t.Fatalf("the passkey: %d %+v", code, got)
	}
	if code := env.post("/_camus/auth/second-factor/remove", map[string]string{"password": "a good password"}, &got,
		withCookie(env.cookie)); code != 204 {
		t.Fatalf("the app goes: %d %+v", code, got)
	}
	if code := env.post("/_camus/auth/passkey/remove", map[string]string{
		"id": key.ID(), "password": "a good password",
	}, &got, withCookie(env.cookie)); code != 409 {
		t.Fatalf("the last passkey stays: %d %+v", code, got)
	}

	// An administrator takes the second factors away; the account sets up a new one at its next sign-in.
	session := env.cookie
	if err := env.s.ResetSecondFactor(context.Background(), "root", "anna"); err != nil {
		t.Fatal(err)
	}
	if user, _ := env.s.Store.Get("anna"); len(user.Passkeys) != 0 || user.SecondFactor != nil ||
		env.s.Authenticate(cookieRequest(session)) != nil {
		t.Fatalf("taken away: %+v", user)
	}
	if err := env.s.ResetSecondFactor(context.Background(), "root", "anna"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("once more: %v", err)
	}
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "setup" {
		t.Fatalf("the next sign-in sets one up: %+v", got)
	}
}
