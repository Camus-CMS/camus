package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/authz"
)

// sessionRig is a user management with its clock, its routes and a recorder of the audit events.
type sessionRig struct {
	t   *testing.T
	s   *Service
	clk *clock
	dir string
	mux *http.ServeMux
	rec *audittest.Recorder
}

func newSessionRig(t *testing.T) *sessionRig {
	t.Helper()
	svc, clk, dir := newService(t, false)
	rec := &audittest.Recorder{}
	svc.audit, svc.Store.Audit = rec, rec
	mux := http.NewServeMux()
	svc.Register(mux)
	for _, name := range []string{"anna", "ben"} {
		if _, _, err := svc.CreateUser(context.Background(), "t", NewUser{Username: name, Roles: []string{"editor"}, Password: "a good password"}); err != nil {
			t.Fatal(err)
		}
	}
	return &sessionRig{t: t, s: svc, clk: clk, dir: dir, mux: mux, rec: rec}
}

// signIn signs the account in from a browser and returns the cookie of its session.
func (g *sessionRig) signIn(name, agent string) *http.Cookie {
	g.t.Helper()
	user, _ := g.s.Store.Get(name)
	r := req("10.0.0.9")
	r.Header.Set("User-Agent", agent)
	w := httptest.NewRecorder()
	g.s.issue(w, r, user, PasswordProvider, authz.Factors{Methods: []string{"pwd"}})
	return sessionCookie(w)
}

// who returns whom the cookie signs in at this moment, "" for nobody.
func (g *sessionRig) who(c *http.Cookie) string {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.10:80"
	r.AddCookie(c)
	if p := g.s.Authenticate(r); p != nil {
		return p.User
	}
	return ""
}

func (g *sessionRig) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", "http://example.com")
	r.AddCookie(c)
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r)
	return w
}

func (g *sessionRig) ends(reason string) []audit.Event {
	var out []audit.Event
	for _, event := range g.rec.Find(audit.ActionSessionEnd) {
		if event.Details["reason"] == reason {
			out = append(out, event)
		}
	}
	return out
}

func TestASessionEndsAfterAnHourWithoutARequest(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	for range 3 { // a request every 59 minutes keeps it going
		env.clk.advance(59 * time.Minute)
		if env.who(anna) != "anna" {
			t.Fatal("a session in use goes on")
		}
	}
	session, _ := env.s.sessions.get(SessionID(anna.Value))
	if !session.Seen.Equal(env.clk.now()) || session.SeenIP != "10.0.0.10" || session.IP != "10.0.0.9" {
		t.Errorf("the last request is noted: %+v", session)
	}
	env.clk.advance(30 * time.Second)
	env.who(anna)
	if again, _ := env.s.sessions.get(session.ID); !again.Seen.Equal(session.Seen) {
		t.Error("within a minute of the last one a request is not written down")
	}
	env.clk.advance(time.Hour)
	if env.who(anna) != "" {
		t.Fatal("an hour without a request ends the session")
	}
	env.s.Sweep(context.Background())
	idle := env.ends(EndedIdle)
	if len(idle) != 1 || idle[0].Target["user"] != "anna" || idle[0].Target["session"] != session.ID ||
		idle[0].Actor.Via != audit.ViaServer || idle[0].Details["seen"] != session.Seen.UTC().Format(time.RFC3339) {
		t.Fatalf("the end is recorded by the server: %+v", idle)
	}
	if _, ok := env.s.sessions.get(session.ID); ok {
		t.Error("an idle session leaves the list")
	}
}

func TestASessionEndsWhenItsTimeIsUpOrItsAccountChanges(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	env.signIn("ben", "Safari") // idle all the while: its time counts first
	for range 24 {
		env.clk.advance(30 * time.Minute)
		env.who(anna)
	}
	if env.who(anna) != "" {
		t.Fatal("after 12 hours the session ends, however busy")
	}
	env.s.Sweep(context.Background())
	if expired := env.ends(EndedExpired); len(expired) != 2 || expired[0].Target["user"] == expired[1].Target["user"] {
		t.Fatalf("both are expired (ben's was idle as well, its time counts first): %+v", expired)
	}

	ben := env.signIn("ben", "Safari")
	locked := true
	if _, err := env.s.UpdateUser(context.Background(), "root", "ben", UserUpdate{Disabled: &locked}); err != nil {
		t.Fatal(err)
	}
	if env.who(ben) != "" {
		t.Fatal("the session of a locked account ends")
	}
	env.s.Sweep(context.Background())
	if account := env.ends(EndedAccount); len(account) != 1 || account[0].Target["user"] != "ben" ||
		account[0].Target["session"] != SessionID(ben.Value) {
		t.Fatalf("the session of the locked account: %+v", account)
	}
	if len(env.s.sessions.all()) != 0 {
		t.Errorf("the list is empty: %+v", env.s.sessions.all())
	}
}

func TestOnlyASessionOfTheListSignsIn(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	restarted, err := NewService(Config{Dir: env.dir, Now: env.clk.now, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(anna)
	if restarted.Authenticate(r) == nil {
		t.Fatal("the sessions outlive a restart of the server")
	}
	if st, err := os.Stat(filepath.Join(env.dir, "sessions.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the list is the owner's alone: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(env.dir, "sessions.json"))
	if strings.Contains(string(data), anna.Value) || !strings.Contains(string(data), SessionID(anna.Value)) {
		t.Error("the list names the session, not its cookie")
	}
	_ = os.Remove(filepath.Join(env.dir, "sessions.json"))
	if env.who(anna) != "" {
		t.Error("a cookie whose session is not in the list signs nobody in, however valid its seal")
	}
}

func TestAPersonSeesTheirSessionsAndEndsTheOthers(t *testing.T) {
	env := newSessionRig(t)
	laptop := env.signIn("anna", "Mozilla/5.0 (Macintosh) Firefox/140.0")
	env.clk.advance(time.Minute)
	phone := env.signIn("anna", "Mozilla/5.0 (iPhone) Safari/604.1")
	env.clk.advance(time.Minute)
	tablet := env.signIn("anna", "Mozilla/5.0 (iPad) Safari/604.1")
	ben := env.signIn("ben", "Safari")

	w := env.do("GET", "/_camus/auth/sessions", "", laptop)
	var list struct {
		Sessions []SessionView `json:"sessions"`
		Idle     int           `json:"idle"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || len(list.Sessions) != 3 || list.Idle != 3600 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	first, last := list.Sessions[0], list.Sessions[2]
	if !strings.Contains(first.Agent, "iPad") || first.Current || !last.Current || last.Title != "Password" && last.Title != "password" ||
		!last.Ends.Equal(last.Seen.Add(time.Hour)) || last.IP != "10.0.0.9" {
		t.Errorf("the newest first, the one of the request marked: %+v", list.Sessions)
	}
	if w := env.do("POST", "/_camus/auth/sessions/end", `{"id":"`+SessionID(laptop.Value)+`"}`, laptop); w.Code != http.StatusConflict {
		t.Errorf("the session of the request ends by signing out: %d", w.Code)
	}
	if w := env.do("POST", "/_camus/auth/sessions/end", `{"id":"`+SessionID(ben.Value)+`"}`, laptop); w.Code != http.StatusNotFound || env.who(ben) != "ben" {
		t.Errorf("nobody ends the session of another account here: %d", w.Code)
	}
	if w := env.do("POST", "/_camus/auth/sessions/end", `{"id":"`+SessionID(phone.Value)+`"}`, laptop); w.Code != 200 || env.who(phone) != "" || env.who(tablet) != "anna" {
		t.Fatalf("one session: %d %s", w.Code, w.Body)
	}
	if w := env.do("POST", "/_camus/auth/sessions/end", `{"others":true}`, laptop); w.Code != 200 || !strings.Contains(w.Body.String(), `"ended":1`) ||
		env.who(tablet) != "" || env.who(laptop) != "anna" {
		t.Fatalf("the others: %d %s", w.Code, w.Body)
	}
	ended := env.ends(EndedByPerson)
	if len(ended) != 2 || ended[0].Actor.User != "anna" || ended[0].Actor.Session != SessionID(laptop.Value) ||
		ended[0].Target["session"] != SessionID(phone.Value) || ended[0].Request == "" {
		t.Fatalf("each end is recorded with who ended it: %+v", ended)
	}
	r := httptest.NewRequest("POST", "/_camus/auth/sessions/end", strings.NewReader(`{"others":true}`))
	r.Header.Set("Origin", "https://evil.example")
	r.AddCookie(laptop)
	w = httptest.NewRecorder()
	env.mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("from a foreign origin: %d", w.Code)
	}
	env.s.Logout(cookieRequest(laptop))
	if env.who(laptop) != "" || env.who(ben) != "ben" {
		t.Error("the sign-out ends its session alone")
	}
}

func TestAnEndThatCannotBeRecordedDoesNotHappen(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	env.rec.Fail(func(event audit.Event) bool { return event.Action == audit.ActionSessionEnd })
	ctx := audit.WithActor(context.Background(), audit.Actor{User: "root", Via: PasswordProvider})
	if _, err := env.s.EndSessions(ctx, "anna", "", ""); err == nil || env.who(anna) != "anna" {
		t.Fatalf("not recorded, not ended: %v", err)
	}
	if _, err := env.s.EndSessions(ctx, "anna", "0123456789abcdef", ""); !errors.Is(err, ErrNoSession) {
		t.Errorf("an unknown session: %v", err)
	}
	if _, err := env.s.EndSessions(ctx, "nobody", "", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown account: %v", err)
	}
	// the server ends an idle one all the same, and the log says it could not record it
	env.clk.advance(2 * time.Hour)
	env.s.Sweep(context.Background())
	if len(env.s.sessions.all()) != 0 {
		t.Error("an idle session leaves the list even unrecorded")
	}
}

func TestTheTimeWithoutARequestIsNoLongerThanASession(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth")
	if _, err := NewService(Config{Dir: dir, SessionTTL: time.Hour, SessionIdle: 2 * time.Hour}); err == nil ||
		!strings.Contains(err.Error(), "would end none") {
		t.Errorf("idle longer than the session: %v", err)
	}
	s, err := NewService(Config{Dir: dir, SessionTTL: 30 * time.Minute})
	if err != nil || s.idle != 30*time.Minute {
		t.Errorf("the default is at most the session: %v %v", s.idle, err)
	}
}
