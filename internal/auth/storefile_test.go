package auth

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// The accounts, the list of the sessions and the key may lie in a bucket that several servers share, and a "camus user"
// in the terminal: a change of one shows at the others within a second, two that write at once lose nothing, and a
// bucket that cannot be reached keeps the accounts read last, but refuses changes.
func TestTheAccountsLieInABucket(t *testing.T) {
	server := s3test.New(t)
	clk := &clock{t: time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)}
	open := func() (*Service, *http.ServeMux) {
		t.Helper()
		svc, err := NewService(Config{
			Bucket: server.Client(t, 0).Bucket("camus", "auth"), Now: clk.now,
			Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		if err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		svc.Register(mux)
		return svc, mux
	}
	svc, mux := open()
	ctx := context.Background()
	for _, user := range []NewUser{
		{Username: "rosa", Roles: []string{"admin"}, Password: "a good password"},
		{Username: "emil", Roles: []string{"editor"}, Password: "a good password"},
	} {
		if _, _, err := svc.CreateUser(ctx, "t", user); err != nil {
			t.Fatal(err)
		}
	}
	login := httptest.NewRequest("POST", "/_camus/auth/login", strings.NewReader(`{"username":"emil","password":"a good password"}`))
	login.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, login)
	session := sessionCookie(w)
	if w.Code != http.StatusOK || session == nil {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	signedIn := func(svc *Service) bool {
		r := httptest.NewRequest("GET", "/_camus/api/me", nil)
		r.AddCookie(session)
		return svc.Authenticate(r) != nil
	}
	if !signedIn(svc) {
		t.Fatal("the session does not sign in")
	}
	keys := server.Keys("camus")
	for _, key := range []string{"auth/users.json", "auth/sessions.json", "auth/secret.key"} {
		if !slices.Contains(keys, key) {
			t.Errorf("%s is not in the bucket: %v", key, keys)
		}
	}
	if slices.ContainsFunc(keys, func(key string) bool { return strings.HasSuffix(key, ".lock") }) {
		t.Errorf("a lock stays behind: %v", keys)
	}

	// "camus user" in the terminal: the same key, the same session, the same accounts
	cli, _ := open()
	if !signedIn(cli) || cli.Store.Count() != 2 {
		t.Fatalf("another process on the bucket: %v %d", signedIn(cli), cli.Store.Count())
	}
	if _, err := cli.UpdateUser(ctx, "t", "emil", UserUpdate{Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if !signedIn(svc) {
		t.Error("the server asks the bucket more than once a second")
	}
	clk.advance(bucketRefresh)
	if signedIn(svc) {
		t.Error("a locked account still signs in a second later")
	}

	// two that write at once lose nothing
	var wg sync.WaitGroup
	for i, writer := range []*Service{svc, cli, svc, cli, svc, cli} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := writer.CreateUser(ctx, "t", NewUser{Username: "nutzer-" + string(rune('a'+i)), Roles: []string{"editor"}}); err != nil {
				t.Errorf("create %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	clk.advance(bucketRefresh)
	if svc.Store.Count() != 8 || cli.Store.Count() != 8 {
		t.Errorf("lost updates: %d %d", svc.Store.Count(), cli.Store.Count())
	}

	// a bucket that cannot be reached
	server.Fail(http.StatusForbidden)
	clk.advance(bucketRefresh)
	if _, ok := svc.Store.Get("nutzer-a"); !ok || svc.Store.Count() != 8 {
		t.Error("the accounts read last are gone while the bucket cannot be reached")
	}
	if _, _, err := svc.CreateUser(ctx, "t", NewUser{Username: "lea", Roles: []string{"editor"}}); err == nil {
		t.Error("a change while the bucket cannot be reached")
	}
	server.Fail(0)
	if _, _, err := svc.CreateUser(ctx, "t", NewUser{Username: "lea", Roles: []string{"editor"}}); err != nil {
		t.Errorf("a change once the bucket is back: %v", err)
	}
}

// The sweep of the sessions every minute writes their list only where one ended: while none does, it takes no lock and
// writes nothing, as a bucket bills every request.
func TestTheSweepWritesTheSessionsOnlyWhereOneEnded(t *testing.T) {
	server := s3test.New(t)
	clk := &clock{t: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	svc, err := NewService(Config{
		Bucket: server.Client(t, 0).Bucket("camus", "auth"), Now: clk.now,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc.Register(mux)
	ctx := context.Background()
	if _, _, err := svc.CreateUser(ctx, "t", NewUser{Username: "rosa", Roles: []string{"editor"},
		Password: "a good password"}); err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRequest("POST", "/_camus/auth/login",
		strings.NewReader(`{"username":"rosa","password":"a good password"}`))
	login.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, login)
	if w.Code != http.StatusOK || sessionCookie(w) == nil {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}

	writes := func() int { return server.Requests("PUT") + server.Requests("POST") + server.Requests("DELETE") }
	before := writes()
	for range 3 {
		clk.advance(time.Minute)
		svc.Sweep(ctx)
	}
	if got := writes() - before; got != 0 {
		t.Errorf("no session ended, yet the sweeps wrote %d times", got)
	}
	if len(svc.sessions.all()) != 1 {
		t.Fatal("the session stays in the list")
	}
	clk.advance(2 * time.Hour) // longer than a session may rest
	svc.Sweep(ctx)
	if writes() == before || len(svc.sessions.all()) != 0 {
		t.Errorf("the session that ended leaves the list: %d writes, %d sessions", writes()-before,
			len(svc.sessions.all()))
	}
}
