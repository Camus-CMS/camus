package visitor

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/webauthn"
)

// Passkeys (WebAuthn, see package webauthn): a key pair a device of the visitor makes for the host of the site (where
// its languages have hosts of their own, the host of its public address, see hosts.go) and keeps for them, in the
// keychain of their phone or computer, in their password manager or in a security key; the device asks for their PIN,
// fingerprint or face before it signs. A passkey signs an account in on its own, without its address or password, and
// cannot be phished: the browser gives it only to the host it was made for.
//
// The form to sign in offers it beside the password, as a button and in the autofill of the address field (where the
// browser has a passkey for the host); the account adds its passkeys in the account page, which the password confirms
// (an account without one: a sign-in a moment ago, see freshFor), and removes them there too, never the last way it
// signs in. The page of the link of an invitation or a registration offers a passkey instead of a password, which
// takes up the invitation or makes the account of the registration (see JoinWithPasskey). A passkey names its account
// by its handle, the ID of the account, which says nothing about the person; for a registration the page picks the ID
// the account will have. The page carries the sealed state of the ceremony, whose challenge counts once on every server
// (see Service.spend); the script web/passkey.js asks the browser and sends the answer with the form (do=passkey,
// passkey-add, welcome, confirm).
//
// A sign-in with a passkey is fresh, as one through a service is: an account without password changes for a while
// what asks for the password otherwise. Passkeys are offered on every site with accounts, not where the forms are
// taken elsewhere (the preview), whose host is not that of the site.

const (
	// passkeyPageTTL: how long the challenge in a page holds (the browser asks within webauthn.Timeout once the
	// visitor starts); afterwards the form says to try again, with a page that has a new one.
	passkeyPageTTL = 30 * time.Minute
	// the purposes of the sealed states of the ceremonies, followed by the name of the site
	purposePasskey     = "visitor-passkey:"      // a sign-in
	purposePasskeyAdd  = "visitor-passkey-add:"  // a passkey added in the account page
	purposePasskeyJoin = "visitor-passkey-join:" // a passkey that takes up an invitation or a registration
	// maxPasskeys: how many passkeys an account has at most; maxPasskeyName: how long the name of one is at most.
	maxPasskeys    = 10
	maxPasskeyName = 64
	// maxAnswer: how long the answer of the browser may be, in JSON.
	maxAnswer = 12 << 10
	// viaPasskey is how a session signed in with a passkey (see session.Via).
	viaPasskey = "passkey"
)

// Errors of the passkeys.
var (
	// ErrPasskeyExpired: the page waited too long, or its passkey was answered already.
	ErrPasskeyExpired = errors.New("the passkey took too long")
	// ErrTooManyPasskeys: the account has as many passkeys as it may.
	ErrTooManyPasskeys = errors.New("too many passkeys")
	// errPasskeyCopied: the counter of signatures of the passkey went back, so it may have been copied.
	errPasskeyCopied = fmt.Errorf("%w: its counter of signatures went back, so it may have been copied",
		webauthn.ErrPasskey)
)

// passkeyOffer is what a page gives web/passkey.js: the sealed state of the ceremony, and the options of WebAuthn for
// the browser in JSON.
type passkeyOffer struct {
	Token, Options string
}

// passkeyRow is a passkey of the account in its account page: its name, a line on when it was added and last signed
// in, and whether it may go (it is not the last way the account signs in).
type passkeyRow struct {
	ID, Name, Text string
	Removable      bool
}

// passkeyState is what the page carries of a ceremony, sealed: the ceremony, and when it began (Unix seconds), by
// which its challenge counts as answered until the same moment on every server (see spendChallenge); for a passkey
// that takes up an invitation or a registration, the link (see linkOf).
type passkeyState struct {
	webauthn.Pending
	At   int64  `json:"t"`
	Link string `json:"l,omitempty"`
}

// beginPasskey begins a ceremony for the browser of r, sealed for the purpose of the site: for the account (user, at
// its epoch; "": a sign-in, which the passkey names), and the link it takes up ("": none).
func (s *Service) beginPasskey(r *http.Request, st *site.Site, purpose, user string, epoch int, link string) (
	passkeyState, string, error,
) {
	begun, err := webauthn.Begin(auth.Origin(r, s.cfg.TrustForwarded))
	if err != nil {
		return passkeyState{}, "", err
	}
	pending := passkeyState{Pending: begun.For(s.rpID(r, st)), At: s.cfg.Now().Unix(), Link: link}
	pending.User, pending.Epoch = user, epoch
	token, err := s.sessions.SealValue(purpose+st.Name, pending, passkeyPageTTL)
	return pending, token, err
}

// linkOf names the link of an invitation or a registration (purpose, token) in the state of a ceremony.
func linkOf(purpose, token string) string { return purpose + hashOf(token, 32) }

// passkeyRequest is the offer of the form to sign in: any passkey of the visitor for the host, or, for the account
// signed in, one of its own (to sign in again, see fresh).
func (s *Service) passkeyRequest(r *http.Request, st *site.Site, account *Account) *passkeyOffer {
	pending, token, err := s.beginPasskey(r, st, purposePasskey, "", 0, "")
	if err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "a sign-in with a passkey could not begin", "site", st.Name, "err", err)
		return nil
	}
	var allow []webauthn.CredentialRef
	if account != nil {
		allow = refsOf(account.Passkeys)
	}
	return offerOf(token, pending.Request(allow))
}

// passkeyCreation is the offer of the account page to add a passkey to the account.
func (s *Service) passkeyCreation(r *http.Request, st *site.Site, account *Account) *passkeyOffer {
	pending, token, err := s.beginPasskey(r, st, purposePasskeyAdd, account.ID, account.Epoch, "")
	if err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "adding a passkey could not begin", "site", st.Name, "err", err)
		return nil
	}
	return offerOf(token, pending.Creation(s.cfg.Title(r, st), userOf(account), refsOf(account.Passkeys)))
}

// userOf is the account as a passkey names it: by its ID, with its address and name for the visitor to see.
func userOf(account *Account) webauthn.User {
	return webauthn.User{
		ID: webauthn.Encoding.EncodeToString([]byte(account.ID)), Name: account.Email,
		DisplayName: cmp.Or(account.Name, account.Email),
	}
}

// passkeyJoin is the offer of the page of the link of an invitation or a registration (purpose, token) to go on with a
// passkey instead of a password: for the account (that of the invitation, or the one the registration makes, whose
// ID is new).
func (s *Service) passkeyJoin(r *http.Request, st *site.Site, purpose, token string, account *Account) *passkeyOffer {
	pending, sealed, err := s.beginPasskey(r, st, purposePasskeyJoin, account.ID, account.Epoch,
		linkOf(purpose, token))
	if err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "a passkey for a new account could not begin", "site", st.Name, "err", err)
		return nil
	}
	return offerOf(sealed, pending.Creation(s.cfg.Title(r, st), userOf(account), nil))
}

func offerOf(token string, options any) *passkeyOffer {
	data, _ := json.Marshal(options) // of plain values: it cannot fail
	return &passkeyOffer{Token: token, Options: string(data)}
}

func refsOf(keys []auth.Passkey) []webauthn.CredentialRef {
	refs := make([]webauthn.CredentialRef, 0, len(keys))
	for _, key := range keys {
		refs = append(refs, webauthn.Ref(key.ID, key.Transports))
	}
	return refs
}

// readAnswer reads the answer of the browser the form sent (credential, in JSON).
func readAnswer(credential string) (webauthn.Answer, error) {
	var answer webauthn.Answer
	if len(credential) > maxAnswer || json.Unmarshal([]byte(credential), &answer) != nil {
		return answer, webauthn.Errorf("the answer cannot be read")
	}
	return answer, nil
}

// spendChallenge takes the challenge of the ceremony as answered, on every server; false where it was before. It
// counts until the page has expired, on every server alike: a minute beyond, as At counts whole seconds.
func (s *Service) spendChallenge(r *http.Request, pending passkeyState) bool {
	until := time.Unix(pending.At, 0).Add(passkeyPageTTL + time.Minute)
	return s.spend(r.Context(), "passkey:"+pending.Challenge, until)
}

// PasskeySignIn signs in the account whose passkey answered the form to sign in (token, its sealed state; credential,
// the answer). A passkey that is no account's, or whose answer is wrong, is ErrInvalidCredentials, and too many of
// them from an address are throttled; a page that waited too long is ErrPasskeyExpired. Only who has the passkey
// learns that the account waits for approval (ErrPending).
func (s *Service) PasskeySignIn(r *http.Request, st *site.Site, token, credential string) (*Account, error) {
	var pending passkeyState
	if !s.sessions.OpenValue(purposePasskey+st.Name, token, &pending) || pending.User != "" {
		return nil, ErrPasskeyExpired
	}
	check, ok := pending.Ceremony()
	if !ok {
		return nil, ErrPasskeyExpired
	}
	ctx, ip, key := r.Context(), auth.ClientIP(r, s.cfg.TrustForwarded), st.Name+"|"+viaPasskey
	if wait, ok := s.throttle.Check(ctx, key, ip); !ok {
		s.cfg.Log.WarnContext(ctx, "visitor sign-in throttled", "site", st.Name, "limit", "address", "via", viaPasskey)
		countLogin(ctx, st.Name, loginThrottled)
		return nil, &auth.ThrottledError{RetryAfter: wait}
	}
	fail := func(why, id string) (*Account, error) {
		s.throttle.Fail(ctx, key, ip)
		s.cfg.Log.WarnContext(ctx, "visitor sign-in failed", "site", st.Name, "account", id, "via", viaPasskey,
			"reason", why)
		countLogin(ctx, st.Name, loginFailed)
		return nil, ErrInvalidCredentials
	}
	answer, err := readAnswer(credential)
	if err != nil {
		return fail(err.Error(), "")
	}
	handle, err := webauthn.Encoding.DecodeString(answer.Response.UserHandle)
	if err != nil || !idPattern.Match(handle) {
		return fail("the passkey names no account", "")
	}
	id := string(handle)
	account, err := s.cfg.Store.Get(ctx, st.Name, id)
	switch {
	case errors.Is(err, ErrNotFound):
		return fail("unknown account", "")
	case err != nil:
		return nil, err
	case account.Disabled:
		return fail("account disabled", id)
	}
	if !s.spendChallenge(r, pending) {
		return nil, ErrPasskeyExpired
	}
	now := s.cfg.Now().UTC()
	updated, err := s.cfg.Store.Update(ctx, st.Name, id, func(stored *Account) error {
		return usePasskey(stored, check, answer, now)
	})
	if errors.Is(err, webauthn.ErrPasskey) {
		return fail(err.Error(), id)
	}
	if err != nil {
		return nil, err
	}
	s.throttle.Success(ctx, key, ip)
	if updated.Pending {
		countLogin(ctx, st.Name, loginPending)
		return nil, ErrPending
	}
	s.forget(st.Name, id)
	s.cfg.Log.InfoContext(ctx, "visitor signed in", "site", st.Name, "account", id, "via", viaPasskey)
	countLogin(ctx, st.Name, loginSuccess)
	s.event(r, st, site.EventSignIn)
	return updated, nil
}

// usePasskey checks the answer of a passkey of the account to the ceremony and takes it as used: its counter of
// signatures, when it was used, and the time of the last sign-in. It runs under the lock of the store, so that two
// answers at the same time cannot both pass the counter.
func usePasskey(account *Account, check webauthn.Ceremony, answer webauthn.Answer, now time.Time) error {
	at := slices.IndexFunc(account.Passkeys, func(key auth.Passkey) bool { return key.ID == answer.ID })
	if at < 0 {
		return webauthn.Errorf("the passkey is not one of the account")
	}
	key := &account.Passkeys[at]
	check, ok := check.Only(key.RPID)
	if !ok {
		return webauthn.Errorf("the passkey is for %q", key.RPID)
	}
	publicKey, err := webauthn.Encoding.DecodeString(key.PublicKey)
	if err != nil {
		return fmt.Errorf("the public key of the passkey %q: %w", key.ID, err)
	}
	data, err := check.VerifyAssertion(answer, publicKey)
	if err != nil {
		return err
	}
	if data.Synced != key.Synced {
		return webauthn.Errorf("the passkey says it is synced (%v), unlike when it was added", data.Synced)
	}
	if (data.SignCount != 0 || key.SignCount != 0) && data.SignCount <= key.SignCount {
		return fmt.Errorf("%w (%d after %d)", errPasskeyCopied, data.SignCount, key.SignCount)
	}
	key.SignCount, key.LastUsed = data.SignCount, now
	account.LastLogin = now
	return nil
}

// AddPasskey adds the passkey of the answer of the browser (credential) to the ceremony of the account page (token),
// named name, after the password (see verify).
func (s *Service) AddPasskey(r *http.Request, st *site.Site, account *Account, token, credential, name,
	password string,
) (*Account, error) {
	var pending passkeyState
	if !s.sessions.OpenValue(purposePasskeyAdd+st.Name, token, &pending) || pending.User != account.ID ||
		pending.Epoch != account.Epoch {
		return nil, ErrPasskeyExpired
	}
	check, ok := pending.Ceremony()
	if !ok {
		return nil, ErrPasskeyExpired
	}
	if err := s.verify(r, st, account, password); err != nil {
		return nil, err
	}
	answer, err := readAnswer(credential)
	if err != nil {
		return nil, err
	}
	if !s.spendChallenge(r, pending) {
		return nil, ErrPasskeyExpired
	}
	key, err := s.newPasskey(check, answer, name)
	if err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(r.Context(), st.Name, account.ID, func(stored *Account) error {
		switch {
		case stored.Epoch != account.Epoch:
			return ErrPasskeyExpired
		case slices.ContainsFunc(stored.Passkeys, func(other auth.Passkey) bool { return other.ID == key.ID }):
			return webauthn.Errorf("the account has the passkey already")
		case len(stored.Passkeys) >= maxPasskeys:
			return ErrTooManyPasskeys
		}
		stored.Passkeys = append(stored.Passkeys, key)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(r.Context(), "visitor added a passkey", "site", st.Name, "account", account.ID,
		"synced", key.Synced)
	return updated, nil
}

// newPasskey is the passkey the answer of the browser to the ceremony (check) made, named name.
func (s *Service) newPasskey(check webauthn.Ceremony, answer webauthn.Answer, name string) (auth.Passkey, error) {
	made, err := check.VerifyRegistration(answer)
	if err != nil {
		return auth.Passkey{}, err
	}
	return auth.Passkey{
		ID: webauthn.Encoding.EncodeToString(made.ID), Name: passkeyName(name),
		PublicKey: webauthn.Encoding.EncodeToString(made.PublicKey), RPID: made.RPID, SignCount: made.SignCount,
		Synced: made.Synced, Transports: webauthn.KnownTransports(answer.Response.Transports),
		Created: s.cfg.Now().UTC(),
	}, nil
}

// JoinWithPasskey takes up the invitation or the registration a link names (purpose, purposeInvite or
// purposeRegister; token, the link) with the passkey of the answer of the browser (credential) to the ceremony of its
// page (ceremony), instead of a password: the account of the invitation signs in with it, and its new epoch ends the
// link; the registration makes the account with it, under the ID the passkey names (see join). A link that no longer
// holds is ErrLink, a page that waited too long ErrPasskeyExpired.
func (s *Service) JoinWithPasskey(r *http.Request, st *site.Site, purpose, token, ceremony, credential string,
) (*Account, error) {
	ctx := r.Context()
	var pending passkeyState
	if !s.sessions.OpenValue(purposePasskeyJoin+st.Name, ceremony, &pending) ||
		pending.Link != linkOf(purpose, token) || !idPattern.MatchString(pending.User) {
		return nil, ErrPasskeyExpired
	}
	check, ok := pending.Ceremony()
	if !ok {
		return nil, ErrPasskeyExpired
	}
	var claims registration
	switch purpose {
	case purposeInvite:
		invited, err := s.Link(ctx, st, purposeInvite, token)
		if err != nil {
			return nil, err
		}
		if invited.ID != pending.User || invited.Epoch != pending.Epoch {
			return nil, ErrLink
		}
	case purposeRegister:
		var err error
		if claims, err = s.registered(ctx, st, token); err != nil {
			return nil, err
		}
	default:
		return nil, ErrLink
	}
	answer, err := readAnswer(credential)
	if err != nil {
		return nil, err
	}
	if !s.spendChallenge(r, pending) {
		return nil, ErrPasskeyExpired
	}
	key, err := s.newPasskey(check, answer, "")
	if err != nil {
		return nil, err
	}
	if purpose == purposeRegister {
		if st.Registration != site.RegistrationApproval {
			key.LastUsed = key.Created // it signs in at once
		}
		return s.join(r, st, claims, Account{ID: pending.User, Passkeys: []auth.Passkey{key}})
	}
	key.LastUsed = key.Created
	updated, err := s.cfg.Store.Update(ctx, st.Name, pending.User, func(a *Account) error {
		if a.Epoch != pending.Epoch || a.Disabled { // used up meanwhile
			return ErrLink
		}
		a.Passkeys = append(a.Passkeys, key)
		a.Epoch, a.LastLogin = a.Epoch+1, key.Created
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, pending.User)
	s.cfg.Log.InfoContext(ctx, "visitor took up the invitation with a passkey", "site", st.Name,
		"account", pending.User, "synced", key.Synced)
	return updated, nil
}

// passkeyName is the name a visitor gave a passkey, cut to maxPasskeyName, else "Passkey".
func passkeyName(name string) string {
	apart := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }
	name = strings.Join(strings.FieldsFunc(name, apart), " ")
	if runes := []rune(name); len(runes) > maxPasskeyName {
		name = strings.TrimSpace(string(runes[:maxPasskeyName]))
	}
	return cmp.Or(name, "Passkey")
}

// RemovePasskey takes the passkey of the ID away from the account after the password (see verify); never the last way
// the account signs in (ErrLastWay).
func (s *Service) RemovePasskey(r *http.Request, st *site.Site, account *Account, id, password string) (*Account,
	error,
) {
	if !slices.ContainsFunc(account.Passkeys, func(key auth.Passkey) bool { return key.ID == id }) {
		return account, nil
	}
	if err := s.verify(r, st, account, password); err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(r.Context(), st.Name, account.ID, func(stored *Account) error {
		stored.Passkeys = slices.DeleteFunc(stored.Passkeys, func(key auth.Passkey) bool { return key.ID == id })
		if !stored.SignsIn() {
			return ErrLastWay
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(r.Context(), "visitor removed a passkey", "site", st.Name, "account", account.ID)
	return updated, nil
}
