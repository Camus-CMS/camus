package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/authz"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func newService(t *testing.T, trust bool) (*Service, *clock, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "auth")
	clk := &clock{t: time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)}
	s, err := NewService(Config{Dir: dir, TrustForwarded: trust, Now: clk.now, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return s, clk, dir
}

func req(ip string) *http.Request {
	r := httptest.NewRequest("POST", "/_camus/auth/login", nil)
	r.RemoteAddr = ip + ":4711"
	return r
}

func TestLoginAndSession(t *testing.T) {
	svc, clk, _ := newService(t, false)
	u, _, err := svc.CreateUser(context.Background(), "test", NewUser{Username: "Anna", Roles: []string{"editor"}, Password: "a good password"})
	if err != nil || u.MustChangePassword {
		t.Fatalf("%+v %v", u, err)
	}
	// wrong / unknown / locked: the same answer, nothing reveals which one applies
	if _, err := svc.Login(req("10.0.0.1"), "anna", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := svc.Login(req("10.0.0.1"), "nobody", "anything"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("unknown user: %v", err)
	}
	if _, err := svc.UpdateUser(context.Background(), "admin", "anna", UserUpdate{Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(req("10.0.0.1"), "anna", "a good password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("a disabled account looks like a wrong password: %v", err)
	}
	_, _ = svc.UpdateUser(context.Background(), "admin", "anna", UserUpdate{Disabled: ptr(false)})

	got, err := svc.Login(req("10.0.0.1"), " ANNA ", "a good password")
	if err != nil || got.LastLogin.IsZero() {
		t.Fatalf("login (names are case-insensitive): %+v %v", got, err)
	}
	// Sitzungscookie → Principal
	w := httptest.NewRecorder()
	r := req("10.0.0.1")
	svc.issue(w, r, got, PasswordProvider, authz.Factors{})
	ck := w.Result().Cookies()[0]
	if ck.Name != "camus_session" || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Secure || ck.MaxAge != 12*3600 || strings.Contains(ck.Value, "anna") {
		t.Errorf("cookie: %+v", ck)
	}
	with := func(c *http.Cookie) *http.Request {
		x := httptest.NewRequest("GET", "/", nil)
		x.AddCookie(c)
		return x
	}
	p := svc.Authenticate(with(ck))
	if p == nil || p.User != "anna" || p.Source != "local" || p.MustChangePassword || len(p.Roles) != 1 || p.Roles[0] != "editor" {
		t.Fatalf("principal: %+v", p)
	}
	// Roles come live from the account: a change takes effect at once, without a new login
	_, _ = svc.UpdateUser(context.Background(), "admin", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}})
	if p := svc.Authenticate(with(ck)); len(p.Roles) != 2 {
		t.Errorf("role changes apply at once: %+v", p)
	}
	// tampered with / foreign key / expired
	tampered := *ck
	tampered.Value = ck.Value[:len(ck.Value)-2] + "xx"
	if svc.Authenticate(with(&tampered)) != nil || svc.Authenticate(httptest.NewRequest("GET", "/", nil)) != nil {
		t.Error("tampered or missing cookie")
	}
	other, _, _ := newService(t, false)
	if other.Authenticate(with(ck)) != nil {
		t.Error("a cookie from another installation (other key) is worthless")
	}
	clk.advance(12*time.Hour + time.Second)
	if svc.Authenticate(with(ck)) != nil {
		t.Error("expired")
	}
}

func ptr[T any](v T) *T { return &v }

func TestSessionsEndWhenTheAccountChanges(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "root", Roles: []string{"admin"}, Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "emil", Roles: []string{"editor"}, Password: "a good password"})
	login := func() (*http.Request, *User) {
		user, err := svc.Login(req("10.0.0.2"), "emil", "a good password")
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		svc.issue(w, req("10.0.0.2"), user, PasswordProvider, authz.Factors{})
		x := httptest.NewRequest("GET", "/", nil)
		x.AddCookie(w.Result().Cookies()[0])
		return x, user
	}
	r, _ := login()
	if svc.Authenticate(r) == nil {
		t.Fatal("setup")
	}
	if _, err := svc.UpdateUser(context.Background(), "root", "emil", UserUpdate{Disabled: ptr(true)}); err != nil || svc.Authenticate(r) != nil {
		t.Errorf("a disabled account is logged out at once: %v", err)
	}
	_, _ = svc.UpdateUser(context.Background(), "root", "emil", UserUpdate{Disabled: ptr(false)})
	if svc.Authenticate(r) != nil {
		t.Error("enabling again does not revive the old session")
	}
	r, _ = login()
	if temp, err := svc.ResetPassword(context.Background(), "root", "emil"); err != nil || svc.Authenticate(r) != nil || temp == "" {
		t.Errorf("a password reset ends the sessions: %v", err)
	}
	r, _ = login2(t, svc)
	_ = r
	if err := svc.DeleteUser(context.Background(), "root", "emil"); err != nil {
		t.Fatal(err)
	}
	if svc.Authenticate(r) != nil {
		t.Error("a deleted account has no session")
	}
}

// login2 does not log "emil" in with the most recently set password (it is a one-time password now): create him again.
func login2(t *testing.T, svc *Service) (*http.Request, *User) {
	t.Helper()
	_ = svc.Store.Delete(context.Background(), "emil")
	user, _, err := svc.CreateUser(context.Background(), "t", NewUser{Username: "emil", Roles: []string{"editor"}, Password: "a good password"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	svc.issue(w, req("10.0.0.2"), user, PasswordProvider, authz.Factors{})
	x := httptest.NewRequest("GET", "/", nil)
	x.AddCookie(w.Result().Cookies()[0])
	return x, user
}

func TestThrottle(t *testing.T) {
	svc, clk, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"admin"}, Password: "a good password"})
	for i := 0; i < 5; i++ {
		if _, err := svc.Login(req("10.0.0.9"), "anna", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// after five failed attempts even the right password is no longer checked
	var th *ThrottledError
	if _, err := svc.Login(req("10.0.0.9"), "anna", "a good password"); !errors.As(err, &th) || th.RetryAfter < 14*time.Minute {
		t.Fatalf("locked: %v", err)
	}
	// ... but only for this pair: the same account from another address is not locked out (otherwise anybody could be
	// locked out)
	if _, err := svc.Login(req("10.0.0.10"), "anna", "a good password"); err != nil {
		t.Errorf("another address is not affected: %v", err)
	}
	clk.advance(16 * time.Minute)
	if _, err := svc.Login(req("10.0.0.9"), "anna", "a good password"); err != nil {
		t.Errorf("the lock expires: %v", err)
	}
	// A machine that tries many names is slowed down per address.
	for i := 0; i < 20; i++ {
		_, _ = svc.Login(req("10.0.0.20"), "name"+string(rune('a'+i)), "x")
	}
	if _, err := svc.Login(req("10.0.0.20"), "anna", "a good password"); !errors.As(err, &th) {
		t.Errorf("per-address limit: %v", err)
	}
	// A success resets the counters: four failed attempts, success, four failed attempts do not lock.
	for round := 0; round < 2; round++ {
		for i := 0; i < 4; i++ {
			_, _ = svc.Login(req("10.0.0.30"), "anna", "wrong")
		}
		if _, err := svc.Login(req("10.0.0.30"), "anna", "a good password"); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
	// Behind a proxy the last X-Forwarded-For entry counts (the client cannot forge it).
	r := req("10.0.0.1")
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.7")
	if ClientIP(r, false) != "10.0.0.1" || ClientIP(r, true) != "203.0.113.7" {
		t.Errorf("client ip: %s / %s", ClientIP(r, false), ClientIP(r, true))
	}
}

// guessAtOnce sends guesses at once while every check of a password waits for its turn (see hashSlots), and returns
// how many were checked and found wrong, and how many were refused unchecked. The checks go on once all but limit have
// been refused, or after two seconds.
func guessAtOnce(t *testing.T, guesses, limit int, guess func() error) (wrong, refused int) {
	t.Helper()
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	released := false
	release := func() {
		if !released {
			released = true
			for range cap(hashSlots) {
				<-hashSlots
			}
		}
	}
	defer release()
	results := make(chan error, guesses)
	for range guesses {
		go func() { results <- guess() }()
	}
	waited := time.After(2 * time.Second)
	for wrong+refused < guesses {
		select {
		case err := <-results:
			var throttled *ThrottledError
			switch {
			case errors.As(err, &throttled):
				if refused++; refused == guesses-limit {
					release()
				}
			case errors.Is(err, ErrInvalidCredentials):
				wrong++
			default:
				t.Errorf("a guess: %v", err)
				refused++
			}
		case <-waited:
			release()
		}
	}
	return wrong, refused
}

// Guesses sent at once are counted before their checks, which wait for their turn: no more are checked than the limit
// lets fail, and the others are refused at once. Counted after them, every one would pass the look at the locks before
// the first failed.
func TestGuessesSentAtOnceAreCheckedNoMoreOftenThanTheLimit(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	wrong, refused := guessAtOnce(t, 20, 5, func() error {
		_, err := svc.Login(req("10.0.0.9"), "anna", "wrong")
		return err
	})
	if wrong != 5 || refused != 15 {
		t.Errorf("twenty guesses at once: %d checked, %d refused", wrong, refused)
	}
	var th *ThrottledError
	if _, err := svc.Login(req("10.0.0.9"), "anna", "a good password"); !errors.As(err, &th) || th.RetryAfter < 14*time.Minute {
		t.Errorf("the five wrong ones lock the pair: %v", err)
	}
	// the current password that confirms a change of the account, likewise
	wrong, refused = guessAtOnce(t, 20, 5, func() error {
		_, err := svc.checkCurrentPassword(req("10.0.0.10"), "anna", "wrong")
		return err
	})
	if wrong != 5 || refused != 15 {
		t.Errorf("twenty current passwords at once: %d checked, %d refused", wrong, refused)
	}
}

func TestChangePasswordAndTemporaryPasswords(t *testing.T) {
	svc, _, _ := newService(t, false)
	u, temp, err := svc.CreateUser(context.Background(), "root",
		NewUser{Username: "newcomer", Roles: []string{"editor"}})
	if err != nil || temp == "" || !u.MustChangePassword {
		t.Fatalf("a generated password must be changed at the first login: %+v %q %v", u, temp, err)
	}
	if b, _ := os.ReadFile(svc.Store.file.path); strings.Contains(string(b), temp) {
		t.Error("the temporary password is not stored")
	}
	got, err := svc.Login(req("10.0.0.3"), "newcomer", temp)
	if err != nil || !got.MustChangePassword {
		t.Fatal(err)
	}
	p := svc.Authenticate(cookieFor(t, svc, got))
	if p == nil || !p.MustChangePassword {
		t.Fatalf("restricted until the change: %+v", p)
	}
	if _, err := svc.ChangePassword(req("10.0.0.3"), "newcomer", "wrong", "a new long password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("old password is checked: %v", err)
	}
	for _, weak := range []string{"short", temp, "newcomer", "passwort123"} {
		if _, err := svc.ChangePassword(req("10.0.0.3"), "newcomer", temp, weak); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("%q must be refused: %v", weak, err)
		}
	}
	changed, err := svc.ChangePassword(req("10.0.0.3"), "newcomer", temp, "a new long password")
	if err != nil || changed.MustChangePassword || changed.Epoch == got.Epoch {
		t.Fatalf("%+v %v", changed, err)
	}
	if svc.Authenticate(cookieFor(t, svc, got)) != nil {
		t.Error("the old session ended with the password change")
	}
	if _, err := svc.Login(req("10.0.0.3"), "newcomer", temp); !errors.Is(err, ErrInvalidCredentials) {
		t.Error("the temporary password no longer works")
	}
	if p := svc.Authenticate(cookieFor(t, svc, changed)); p == nil || p.MustChangePassword {
		t.Errorf("after the change the account is fully usable: %+v", p)
	}
	// A password chosen by the admin has to satisfy the rules.
	if _, _, err := svc.CreateUser(context.Background(), "root", NewUser{Username: "weak", Password: "short"}); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("%v", err)
	}
}

func cookieFor(t *testing.T, s *Service, u *User) *http.Request {
	t.Helper()
	w := httptest.NewRecorder()
	s.issue(w, req("10.0.0.3"), u, PasswordProvider, authz.Factors{})
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	return r
}

func TestAdminSafeguards(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "root", Roles: []string{"admin"}, Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "second", Roles: []string{"admin"}, Password: "a good password"})
	// one's own account: neither lock, delete nor take away the admin role (even if there is a second admin)
	if _, err := svc.UpdateUser(context.Background(), "root", "root", UserUpdate{Disabled: ptr(true)}); !errors.Is(err, ErrSelf) {
		t.Errorf("disable self: %v", err)
	}
	if _, err := svc.UpdateUser(context.Background(), "root", "root", UserUpdate{Roles: &[]string{"editor"}}); !errors.Is(err, ErrSelf) {
		t.Errorf("demote self: %v", err)
	}
	if err := svc.DeleteUser(context.Background(), "root", "root"); !errors.Is(err, ErrSelf) {
		t.Errorf("delete self: %v", err)
	}
	// others may do it, until only the last admin is left
	if err := svc.DeleteUser(context.Background(), "root", "second"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(context.Background(), "", "root"); !errors.Is(err, ErrLastAdmin) { // in the terminal too (without an actor)
		t.Errorf("the last admin: %v", err)
	}
	// granting further roles changes nothing for the admin
	if u, err := svc.UpdateUser(context.Background(), "root", "root", UserUpdate{DisplayName: ptr("  Rosa Root "), Roles: &[]string{"admin", "editor"}}); err != nil || u.DisplayName != "Rosa Root" || u.Name() != "Rosa Root" {
		t.Errorf("%+v %v", u, err)
	}
}

func TestSetupTokenAndBootstrap(t *testing.T) {
	svc, _, dir := newService(t, false)
	tok := svc.SetupToken()
	if !svc.SetupRequired() || len(tok) < 30 {
		t.Fatalf("a fresh installation needs setup: %q", tok)
	}
	if _, err := svc.CompleteSetup(req("10.0.0.4"), "wrong", "root", "", "a good password"); !errors.Is(err, ErrSetupToken) {
		t.Errorf("wrong token: %v", err)
	}
	if _, err := svc.CompleteSetup(req("10.0.0.4"), tok, "root", "", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("the password policy applies: %v", err)
	}
	u, err := svc.CompleteSetup(req("10.0.0.4"), tok, "Root", "Rosa", "a good password")
	if err != nil || !u.Has("admin") || u.MustChangePassword || u.Username != "root" {
		t.Fatalf("%+v %v", u, err)
	}
	if svc.SetupRequired() || svc.SetupToken() != "" {
		t.Error("the token dies with the first account")
	}
	if _, err := svc.CompleteSetup(req("10.0.0.4"), tok, "second", "", "a good password"); !errors.Is(err, ErrSetupDone) {
		t.Errorf("only once: %v", err)
	}
	// The token cannot be brute-forced.
	s2, _, _ := newService(t, false)
	var th *ThrottledError
	for i := 0; i < 6; i++ {
		_, err = s2.CompleteSetup(req("10.0.0.5"), "wrong", "root", "", "a good password")
	}
	if !errors.As(err, &th) {
		t.Errorf("setup token guessing is throttled: %v", err)
	}
	// A new process on existing data needs no setup.
	again, err := NewService(Config{Dir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil || again.SetupRequired() || again.SetupToken() != "" {
		t.Errorf("restart: %v", err)
	}
	// Bootstrap through the environment: only with an empty store, with the password rules
	s3, _, _ := newService(t, false)
	if err := s3.Bootstrap(context.Background(), "root", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("%v", err)
	}
	if err := s3.Bootstrap(context.Background(), "root", "a good password"); err != nil || s3.SetupRequired() || s3.SetupToken() != "" {
		t.Errorf("bootstrap: %v", err)
	}
	if err := s3.Bootstrap(context.Background(), "other", "a good password"); err != nil || s3.Store.Count() != 1 {
		t.Errorf("bootstrap does nothing once accounts exist: %v", err)
	}
	if err := s3.Bootstrap(context.Background(), "", ""); err != nil {
		t.Error("no variables set: nothing to do")
	}
}

func TestSessionKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth")
	_ = os.MkdirAll(dir, 0o700)
	a, err := LoadKey(dir)
	if err != nil || len(a) != 32 {
		t.Fatal(err)
	}
	b, _ := LoadKey(dir)
	if string(a) != string(b) {
		t.Error("the key is created once and then reused (sessions survive a restart)")
	}
	if st, _ := os.Stat(filepath.Join(dir, "secret.key")); st.Mode().Perm() != 0o600 {
		t.Errorf("key file mode: %v", st.Mode().Perm())
	}
	_ = os.WriteFile(filepath.Join(dir, "secret.key"), []byte("too short"), 0o600)
	if _, err := LoadKey(dir); err == nil || !strings.Contains(err.Error(), "secret.key") {
		t.Errorf("a broken key file is an error, not a silent new key (that would end all sessions): %v", err)
	}
	if _, err := NewService(Config{Dir: dir, CookieSecure: "vielleicht"}); err == nil {
		t.Error("invalid cookie_secure")
	}
	// Secure flag: automatic with HTTPS, also behind a proxy sending X-Forwarded-Proto (only when the proxy is trusted)
	s, _, _ := newService(t, true)
	user := &User{ID: "x"}
	w := httptest.NewRecorder()
	r := req("10.0.0.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	s.issue(w, r, user, PasswordProvider, authz.Factors{})
	if !w.Result().Cookies()[0].Secure {
		t.Error("secure behind a trusted https proxy")
	}
	s2, _, _ := newService(t, false)
	w = httptest.NewRecorder()
	s2.issue(w, r, user, PasswordProvider, authz.Factors{})
	if w.Result().Cookies()[0].Secure {
		t.Error("X-Forwarded-Proto is ignored without trust")
	}
}

// Logging out makes a copied cookie worthless too: its session is no longer in the list. The other sessions of the
// account go on.
func TestLogoutEndsTheSessionEvenForACopiedCookie(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	login := func() *http.Request {
		u, err := svc.Login(req("10.0.0.7"), "anna", "a good password")
		if err != nil {
			t.Fatal(err)
		}
		return cookieFor(t, svc, u)
	}
	laptop, phone := login(), login()
	stolen := *laptop.Cookies()[0] // a copy, as an attacker would have it
	if svc.Authenticate(laptop) == nil || svc.Authenticate(phone) == nil {
		t.Fatal("setup")
	}
	svc.Logout(laptop)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&stolen)
	if svc.Authenticate(r) != nil || svc.Authenticate(laptop) != nil {
		t.Error("the copied cookie is worthless after the logout")
	}
	if svc.Authenticate(phone) == nil {
		t.Error("the other session of the account goes on")
	}
	if _, err := svc.Login(req("10.0.0.7"), "anna", "a good password"); err != nil {
		t.Errorf("logging in again works: %v", err)
	}
	svc.Logout(httptest.NewRequest("GET", "/", nil)) // without a session: nothing happens, no crash
}

// Checking a password takes a hash slot like hashing one: many simultaneous logins (also for names that do not exist)
// wait for a free slot instead of each taking 19 MiB at once.
func TestPasswordChecksWaitForAHashSlot(t *testing.T) {
	hash, err := HashPassword("a good password")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cap(hashSlots); i++ { // every slot taken
		hashSlots <- struct{}{}
	}
	release := func() {
		for i := 0; i < cap(hashSlots); i++ {
			<-hashSlots
		}
	}
	verified, burned := make(chan bool, 1), make(chan struct{})
	go func() { verified <- VerifyPassword(hash, "a good password") }()
	go func() { Burn("anything"); close(burned) }()
	select {
	case <-verified:
		release()
		t.Fatal("a check must not run while every slot is taken")
	case <-burned:
		release()
		t.Fatal("the check for an unknown name must not run while every slot is taken")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	if !<-verified {
		t.Error("once a slot is free, the check runs and succeeds")
	}
	<-burned
}

func TestAnIPv6NetworkCountsAsOneAddress(t *testing.T) {
	for address, want := range map[string]string{
		"10.0.0.1":                "10.0.0.1",
		"::ffff:10.0.0.1":         "10.0.0.1", // IPv4, written as IPv6
		"2001:db8:1:2:3:4:5:6":    "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1":    "2001:db8:1:2::/64",
		"fe80::1%eth0":            "fe80::/64",
		"not an address":          "not an address",
		"2001:db8:1:3:0:0:0:1234": "2001:db8:1:3::/64",
	} {
		if got := network(address); got != want {
			t.Errorf("network(%q) = %q, want %q", address, got, want)
		}
	}
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	// Twenty names, each from another address of the same /64: the limit per address holds for the network.
	for i := range 20 {
		_, _ = svc.Login(req(fmt.Sprintf("[2001:db8:1:2::%x]", i+1)), fmt.Sprintf("name%d", i), "x")
	}
	var th *ThrottledError
	if _, err := svc.Login(req("[2001:db8:1:2:ffff::1]"), "anna", "a good password"); !errors.As(err, &th) {
		t.Errorf("another address of the network: %v", err)
	}
	if _, err := svc.Login(req("[2001:db8:1:3::1]"), "anna", "a good password"); err != nil {
		t.Errorf("another network is not affected: %v", err)
	}
}

// deviceOf is the device cookie the answer w set.
func deviceOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == deviceCookie {
			return c
		}
	}
	t.Fatal("no device cookie")
	return nil
}

func TestTheLimitOfAnAccountSparesTheBrowsersItSignedInIn(t *testing.T) {
	svc, clk, _ := newService(t, false)
	anna, _, _ := svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "bert", Roles: []string{"editor"}, Password: "a good password"})
	// Anna signed in in her browser once: it carries the device cookie, for the sign-in alone.
	w := httptest.NewRecorder()
	svc.issue(w, req("10.0.0.1"), anna, PasswordProvider, authz.Factors{})
	device := deviceOf(t, w)
	if device.Path != "/_camus/auth/" || !device.HttpOnly || device.SameSite != http.SameSiteStrictMode ||
		device.MaxAge < 300*24*3600 {
		t.Errorf("the device cookie: %+v", device)
	}
	browser := func(ip string) *http.Request {
		r := req(ip)
		r.AddCookie(device)
		return r
	}
	// Failed attempts in her browser do not count against the account.
	for range 4 {
		_, _ = svc.Login(browser("10.0.0.1"), "anna", "wrong")
	}
	// Ten addresses guess one password each, below every limit of an address.
	for i := range 10 {
		if _, err := svc.Login(req(fmt.Sprintf("192.0.2.%d", i+1)), "anna", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	var th *ThrottledError
	if _, err := svc.Login(req("192.0.2.100"), "anna", "a good password"); !errors.As(err, &th) ||
		th.RetryAfter < 14*time.Minute {
		t.Fatalf("an eleventh address, even with the right password: %v", err)
	}
	if _, err := svc.Login(browser("10.0.0.2"), "anna", "a good password"); err != nil {
		t.Errorf("her own browser gets in: %v", err)
	}
	// An unknown name is counted alike: the answer tells nobody which names exist.
	for i := range 10 {
		_, _ = svc.Login(req(fmt.Sprintf("198.51.100.%d", i+1)), "nobody", "wrong")
	}
	if _, err := svc.Login(req("198.51.100.100"), "nobody", "wrong"); !errors.As(err, &th) {
		t.Errorf("an unknown name: %v", err)
	}
	// The cookie of one account spares no other.
	for i := range 10 {
		_, _ = svc.Login(req(fmt.Sprintf("203.0.113.%d", i+1)), "bert", "wrong")
	}
	if _, err := svc.Login(browser("10.0.0.3"), "bert", "a good password"); !errors.As(err, &th) {
		t.Errorf("bert in anna's browser: %v", err)
	}
	clk.advance(16 * time.Minute)
	if _, err := svc.Login(req("192.0.2.100"), "anna", "a good password"); err != nil {
		t.Errorf("the limit runs out: %v", err)
	}
}

func TestTheDeviceCookieNamesTheLastAccounts(t *testing.T) {
	svc, _, _ := newService(t, false)
	var device *http.Cookie
	for i := 1; i <= deviceAccounts+1; i++ {
		user, _, err := svc.CreateUser(context.Background(), "t", NewUser{
			Username: fmt.Sprintf("account%d", i), Roles: []string{"editor"}, Password: "a good password",
		})
		if err != nil {
			t.Fatal(err)
		}
		r, w := req("10.0.0.1"), httptest.NewRecorder()
		if device != nil {
			r.AddCookie(device)
		}
		svc.issue(w, r, user, PasswordProvider, authz.Factors{})
		device = deviceOf(t, w)
	}
	r := req("10.0.0.1")
	r.AddCookie(device)
	if svc.Sessions.KnowsDevice(r, "account1") || !svc.Sessions.KnowsDevice(r, "account2") ||
		!svc.Sessions.KnowsDevice(r, fmt.Sprintf("account%d", deviceAccounts+1)) {
		t.Errorf("the cookie keeps the last %d accounts: %v", deviceAccounts, svc.Sessions.deviceAccounts(r))
	}
	// A session cookie or a forged value is no device cookie.
	for _, value := range []string{svc.Sessions.seal(claims{User: "account2", Exp: 1 << 40}), "account2", device.Value + "x"} {
		forged := req("10.0.0.1")
		forged.AddCookie(&http.Cookie{Name: deviceCookie, Value: value})
		if svc.Sessions.KnowsDevice(forged, "account2") {
			t.Errorf("%q passes as a device cookie", value)
		}
	}
}

// issue signs the account in through via with the factors, as a sign-in does but without recording it.
func (s *Service) issue(w http.ResponseWriter, r *http.Request, user *User, via string, factors authz.Factors) {
	value, exp := s.Sessions.begin(user, via, factors)
	if err := s.give(w, r, user, via, factors, value, exp); err != nil {
		panic(err)
	}
}
