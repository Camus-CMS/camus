package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

func TestTheCodesAreThoseOfRFC6238(t *testing.T) {
	// The test vectors of RFC 6238 (appendix B, SHA-1), the last six of their eight digits.
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037",
	} {
		if got := totpCode(secret, at/totpPeriod); got != want {
			t.Errorf("%d: %s, want %s", at, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	step := now.Unix() / totpPeriod
	if got, ok := checkTOTP(secret, "005 924", now, 0); !ok || got != step {
		t.Errorf("the code of now: %d %v", got, ok)
	}
	if _, ok := checkTOTP(secret, totpCode(secret, step-1), now, 0); !ok {
		t.Error("the code of the step before counts")
	}
	if _, ok := checkTOTP(secret, totpCode(secret, step-2), now, 0); ok {
		t.Error("the code of two steps before does not")
	}
	if _, ok := checkTOTP(secret, "005924", now, step); ok {
		t.Error("a code counts once")
	}
	if !isTOTPCode(" 123 456 ") || isTOTPCode("12345") || isTOTPCode("7kq2m-9xa4e") {
		t.Error("six digits are a code of the app, anything else a recovery code")
	}
	uri, err := url.Parse(otpauthURI("Camus", "anna@editorial.example.org", secret))
	if err != nil || uri.Scheme != "otpauth" || uri.Host != "totp" || uri.Path != "/Camus:anna@editorial.example.org" ||
		uri.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || uri.Query().Get("issuer") != "Camus" {
		t.Errorf("the address for the app: %v %v", uri, err)
	}
	image, err := qrImage(uri.String())
	svg, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(image, "data:image/svg+xml;base64,"))
	if err != nil || !strings.HasPrefix(string(svg), "<svg ") || !strings.Contains(string(svg), `<path d="M4 4h1v1h-1z`) {
		t.Errorf("the QR code: %.80s %v", svg, err)
	}
	codes, hashes := newRecoveryCodes()
	if len(codes) != RecoveryCodes || len(codes[0]) != recoveryLength+1 || codes[0] == codes[1] ||
		recoveryHash(strings.ToUpper(strings.ReplaceAll(codes[3], "-", " "))) != hashes[3] {
		t.Errorf("recovery codes: %v", codes)
	}
}

// factorRig is a rig whose clock the test sets, with a recorder of the audit.
type factorRig struct {
	*rig
	clk    *clock
	cookie *http.Cookie // the session the last answer gave
}

func newFactorRig(t *testing.T, cfg func(*Config)) *factorRig {
	t.Helper()
	svc, clk, dir := newService(t, false)
	if cfg != nil {
		c := Config{Dir: dir, Now: clk.now, Log: svc.log}
		cfg(&c)
		var err error
		if svc, err = NewService(c); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	svc.Register(mux)
	if _, _, err := svc.CreateUser(context.Background(), "t", NewUser{
		Username: "anna", Roles: []string{"editor"}, Password: "a good password",
	}); err != nil {
		t.Fatal(err)
	}
	return &factorRig{rig: &rig{t: t, s: svc, mux: mux}, clk: clk}
}

func sameOrigin(r *http.Request) { r.Header.Set("Origin", "http://example.com") }

// post sends the body as JSON and reads the answer into out (where it is not nil).
func (g *factorRig) post(path string, body any, out any, mods ...func(*http.Request)) int {
	g.t.Helper()
	data, _ := json.Marshal(body)
	w := g.do("POST", path, string(data), append([]func(*http.Request){sameOrigin}, mods...)...)
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero()
	}
	if out != nil && w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			g.t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if c := sessionCookie(w); c != nil && c.MaxAge > 0 {
		g.cookie = c
	}
	return w.Code
}

// code is the code of the app of the secret now.
func (g *factorRig) code(secret string) string {
	raw, err := encoding.DecodeString(secret)
	if err != nil {
		g.t.Fatal(err)
	}
	return totpCode(raw, g.clk.now().Unix()/totpPeriod)
}

type answer struct {
	Error        string `json:"error"`
	Redirect     string `json:"redirect"`
	SecondFactor string `json:"second_factor"`
	Code         struct {
		Token string `json:"token"`
	} `json:"code"`
	App           Setup              `json:"app"`
	Passkey       webauthntest.Offer `json:"passkey"`
	DeviceBound   bool               `json:"device_bound"`
	RecoveryCodes []string           `json:"recovery_codes"`
}

func TestAnAccountSignsInWithItsAppOnceItHasSetItUp(t *testing.T) {
	env := newFactorRig(t, nil)
	rec := env.audited()
	password := map[string]string{"username": "anna", "password": "a good password"}
	var got answer
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "" || env.cookie == nil {
		t.Fatalf("without an app, the password signs in: %+v", got)
	}

	// The account page sets up an app, which the password confirms and the first code of the app ends.
	var status SecondFactorStatus
	w := env.do("GET", "/_camus/auth/second-factor", "", withCookie(env.cookie))
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.SetUp || status.Needs != "one_factor" ||
		status.Setting != SecondFactorOptional || !status.Password {
		t.Fatalf("status: %s", w.Body)
	}
	if code := env.post("/_camus/auth/second-factor/begin", map[string]string{"password": "wrong"}, &got,
		withCookie(env.cookie)); code != 403 {
		t.Fatalf("a wrong password: %d %+v", code, got)
	}
	var setup Setup
	if code := env.post("/_camus/auth/second-factor/begin", map[string]string{"password": "a good password"}, &setup,
		withCookie(env.cookie)); code != 200 || setup.Token == "" || !strings.HasPrefix(setup.URI, "otpauth://totp/") ||
		!strings.HasPrefix(setup.QR, "data:image/svg+xml;base64,") {
		t.Fatalf("begin: %d %+v", code, setup)
	}
	if code := env.post("/_camus/auth/second-factor", map[string]string{"token": setup.Token, "code": "000000"}, &got,
		withCookie(env.cookie)); code != 422 || got.Error != "The code is wrong." {
		t.Fatalf("a wrong code: %d %+v", code, got)
	}
	before := env.cookie
	if code := env.post("/_camus/auth/second-factor", map[string]string{
		"token": setup.Token,
		"code":  env.code(setup.Secret),
	}, &got, withCookie(env.cookie)); code != 200 ||
		len(got.RecoveryCodes) != RecoveryCodes || env.cookie == before {
		t.Fatalf("confirm: %d %+v", code, got)
	}
	if p := env.s.Authenticate(cookieRequest(env.cookie)); !p.Factors.MFA ||
		!slices.Equal(p.Factors.Methods, []string{MethodPassword, MethodOTP}) {
		t.Fatalf("the session goes on with the app: %+v", p)
	}
	recovery := got.RecoveryCodes

	// From now on the password asks for a code; the code of the setup does not count twice.
	env.cookie = nil
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "verify" || got.Code.Token == "" ||
		got.Passkey.Token != "" || env.cookie != nil {
		t.Fatalf("the password asks for the code: %+v", got)
	}
	token := got.Code.Token
	if code := env.post("/_camus/auth/login/code", map[string]string{"token": token, "code": env.code(setup.Secret)},
		&got); code != 401 || got.Error != "The code is wrong." || env.cookie != nil {
		t.Fatalf("the same code once more: %d %+v", code, got)
	}
	env.clk.advance(totpPeriod * time.Second)
	if code := env.post("/_camus/auth/login/code", map[string]string{
		"token": token, "code": env.code(setup.Secret),
		"next": "/_camus/ui/#/media",
	}, &got); code != 200 || got.Redirect != "/_camus/ui/#/media" || env.cookie == nil {
		t.Fatalf("the next code signs in: %d %+v", code, got)
	}
	logins := rec.Find(audit.ActionLogin)
	last := logins[len(logins)-1]
	if !last.Actor.MFA || !slices.Equal(last.Actor.Methods, []string{"pwd", "otp"}) {
		t.Fatalf("the record names the factors: %+v", last.Actor)
	}
	if wrong := logins[len(logins)-2]; wrong.Result != audit.ResultDenied || wrong.Details["reason"] != refusedCode {
		t.Fatalf("the wrong code is recorded: %+v", wrong)
	}

	// A recovery code signs in once.
	for i, want := range []int{200, 401} {
		env.cookie = nil
		env.post("/_camus/auth/login", password, &got)
		if code := env.post("/_camus/auth/login/code", map[string]string{
			"token": got.Code.Token,
			"code":  strings.ToUpper(recovery[0]),
		}, &got); code != want {
			t.Fatalf("recovery code, %d. time: %d %+v", i+1, code, got)
		}
		if i == 0 {
			if p := env.s.Authenticate(cookieRequest(env.cookie)); p == nil ||
				!slices.Equal(p.Factors.Methods, []string{MethodPassword, MethodRecovery}) || !p.Factors.MFA {
				t.Errorf("recovery: %+v", p)
			}
		}
	}
	if user, _ := env.s.Store.Get("anna"); len(user.SecondFactor.RecoveryCodes) != RecoveryCodes-1 {
		t.Errorf("the code is used up: %d", len(user.SecondFactor.RecoveryCodes))
	}

	// A state of the sign-in that is too old, or of an account that changed, signs nobody in.
	env.cookie = nil
	env.post("/_camus/auth/login", password, &got)
	env.clk.advance(codeTTL + time.Second)
	if code := env.post("/_camus/auth/login/code", map[string]string{
		"token": got.Code.Token,
		"code":  env.code(setup.Secret),
	}, &got); code != 401 || !strings.Contains(got.Error, "took too long") {
		t.Fatalf("too late: %d %+v", code, got)
	}

	// An administrator takes the app away, which ends the sessions; the password signs in alone again.
	env.post("/_camus/auth/login", password, &got)
	env.post("/_camus/auth/login/code", map[string]string{"token": got.Code.Token, "code": env.code(setup.Secret)}, &got)
	session := env.cookie
	if err := env.s.ResetSecondFactor(context.Background(), "root", "anna"); err != nil {
		t.Fatal(err)
	}
	if env.s.Authenticate(cookieRequest(session)) != nil {
		t.Error("the sessions end")
	}
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "" {
		t.Errorf("without the app: %+v", got)
	}
}

// Codes sent at once are counted before they are checked, as passwords are: no more are checked than the limit lets
// fail, and the others are refused at once.
func TestCodesSentAtOnceAreCheckedNoMoreOftenThanTheLimit(t *testing.T) {
	env := newFactorRig(t, nil)
	password := map[string]string{"username": "anna", "password": "a good password"}
	var got answer
	env.post("/_camus/auth/login", password, &got)
	var setup Setup
	env.post("/_camus/auth/second-factor/begin", map[string]string{"password": "a good password"}, &setup,
		withCookie(env.cookie))
	if code := env.post("/_camus/auth/second-factor", map[string]string{"token": setup.Token,
		"code": env.code(setup.Secret)}, &got, withCookie(env.cookie)); code != 200 {
		t.Fatalf("setting up the app: %d %+v", code, got)
	}
	env.cookie = nil
	if env.post("/_camus/auth/login", password, &got) != 200 || got.Code.Token == "" {
		t.Fatalf("the password asks for the code: %+v", got)
	}
	wrongCode := "000000"
	if wrongCode == env.code(setup.Secret) {
		wrongCode = "111111"
	}

	start, results := make(chan struct{}), make(chan error, 20)
	for range 20 {
		go func() {
			<-start
			_, _, _, err := env.s.SecondFactorLogin(req("10.0.0.9"), got.Code.Token, wrongCode)
			results <- err
		}()
	}
	close(start)
	wrong, refused := 0, 0
	for range 20 {
		var throttled *ThrottledError
		switch err := <-results; {
		case errors.As(err, &throttled):
			refused++
		case errors.Is(err, ErrInvalidCredentials):
			wrong++
		default:
			t.Errorf("a code: %v", err)
		}
	}
	if wrong != 5 || refused != 15 {
		t.Errorf("twenty codes at once: %d checked, %d refused", wrong, refused)
	}
}

func TestAnAccountThatNeedsAnAppSetsItUpAtItsSignIn(t *testing.T) {
	env := newFactorRig(t, func(c *Config) { c.SecondFactor = SecondFactorRequired })
	var got answer
	password := map[string]string{"username": "anna", "password": "a good password"}
	if env.post("/_camus/auth/login", password, &got) != 200 || got.SecondFactor != "setup" || env.cookie != nil ||
		got.App.Secret == "" || got.App.QR == "" || got.Passkey.Token == "" {
		t.Fatalf("the sign-in sets up the app or a passkey: %+v", got)
	}
	setup := got.App
	if code := env.post("/_camus/auth/login/code", map[string]string{"token": setup.Token, "code": env.code(setup.Secret)},
		&got); code != 200 || len(got.RecoveryCodes) != RecoveryCodes || env.cookie == nil {
		t.Fatalf("its first code signs in: %d %+v", code, got)
	}
	if p := env.s.Authenticate(cookieRequest(env.cookie)); p == nil || !p.Factors.MFA {
		t.Fatalf("with the app: %+v", p)
	}
	if code := env.post("/_camus/auth/second-factor/remove", map[string]string{"password": "a good password"}, &got,
		withCookie(env.cookie)); code != 409 || !strings.Contains(got.Error, "needs a second factor") {
		t.Fatalf("the app is not taken away: %d %+v", code, got)
	}

	// A session without a second factor does not start where the account needs one.
	user, _ := env.s.Store.Get("anna")
	if err := env.s.startSession(httptest.NewRecorder(), req("10.0.0.1"), user, PasswordProvider, passwordOnly(),
		""); !errors.Is(err, ErrNoSecondFactor) {
		t.Fatalf("the password alone: %v", err)
	}
}

// onlyAdmins is a policy that wants a second factor of the administrators, as strong as need.
type onlyAdmins struct{ need authz.Strength }

func (p onlyAdmins) Needs(account SignInAccount) authz.Strength {
	if slices.Contains(account.Roles, "admin") {
		return max(p.need, authz.TwoFactors)
	}
	return authz.OneFactor
}

func (onlyAdmins) TokenRole(SignInAccount, string) bool { return true }

func TestThePolicyOfAProgramSaysWhoNeedsASecondFactor(t *testing.T) {
	env := newFactorRig(t, func(c *Config) { c.Policy = onlyAdmins{} })
	if _, _, err := env.s.CreateUser(context.Background(), "t", NewUser{
		Username: "root", Roles: []string{"admin"}, Password: "a good password",
	}); err != nil {
		t.Fatal(err)
	}
	var got answer
	if env.post("/_camus/auth/login", map[string]string{"username": "anna", "password": "a good password"},
		&got) != 200 || got.SecondFactor != "" {
		t.Fatalf("anna signs in with her password: %+v", got)
	}
	env.cookie = nil
	if env.post("/_camus/auth/login", map[string]string{"username": "root", "password": "a good password"},
		&got) != 200 || got.SecondFactor != "setup" || env.cookie != nil {
		t.Fatalf("the administrator sets up an app: %+v", got)
	}
	status, _ := env.s.SecondFactorStatus("root")
	if status.Needs != "two_factors" {
		t.Errorf("status: %+v", status)
	}
	if env.s.needs(&User{Username: "root", Roles: []string{"admin"}}, "sso") != authz.TwoFactors {
		t.Error("through a provider as well")
	}
	if env.s.needs(&User{Username: "anna", Roles: []string{"editor"}}, PasswordProvider) != authz.OneFactor {
		t.Error("anna needs none")
	}
}
