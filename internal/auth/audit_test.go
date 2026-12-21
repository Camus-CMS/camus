package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
)

// audited gives the rig a recorder of the audit events.
func (g *rig) audited() *audittest.Recorder {
	rec := &audittest.Recorder{}
	g.s.audit, g.s.Store.Audit = rec, rec
	return rec
}

func TestTheChangesOfAccountsAndGroupsAreRecordedBeforeTheyAreWritten(t *testing.T) {
	env := newRig(t, false)
	rec := env.audited()
	ctx := audit.WithActor(context.Background(), audit.Actor{User: "root", Via: "password"})
	if _, _, err := env.s.CreateUser(ctx, "root", NewUser{
		Username: "anna", Email: "anna@example.org", Roles: []string{"editor"}, Password: "a good password",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.s.UpdateUser(ctx, "root", "anna", UserUpdate{
		Roles: &[]string{"editor", "publisher"}, Email: ptr("anna.berg@example.org"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.s.CreateGroup(ctx, "root", NewGroup{Name: "editors", Roles: []string{"editor"}, Members: []string{"anna"}}); err != nil {
		t.Fatal(err)
	}
	if err := env.s.DeleteUser(ctx, "root", "anna"); err != nil {
		t.Fatal(err)
	}
	if got := rec.Actions(); !slices.Equal(got, []string{
		audit.ActionUserCreate, audit.ActionUserUpdate, audit.ActionUserUpdate, audit.ActionGroupCreate,
		audit.ActionUserDelete,
	}) {
		t.Fatalf("actions: %v", got)
	}
	events := rec.Events()
	created := events[0]
	if created.Target["user"] != "anna" || created.Actor.User != "root" ||
		!slices.Equal(created.Details["roles"].([]string), []string{"editor"}) || created.Details["password"] != true {
		t.Fatalf("the account created: %+v", created)
	}
	for _, event := range events {
		for key, value := range event.Details {
			if text, ok := value.(string); ok && (text == "anna@example.org" || text == "anna.berg@example.org") {
				t.Fatalf("the e-mail address is in %s.%s", event.Action, key)
			}
		}
	}
	updated := events[1]
	if !slices.Equal(updated.Details["changed"].([]string), []string{"email", "roles"}) ||
		!slices.Equal(updated.Details["roles"].([]string), []string{"editor", "publisher"}) {
		t.Fatalf("the change of roles and address: %+v", updated)
	}
	// a group created with a member: the group, and the account that joins it
	if joined := events[2]; !slices.Equal(joined.Details["changed"].([]string), []string{"groups"}) ||
		!slices.Equal(joined.Details["groups"].([]string), []string{"editors"}) {
		t.Fatalf("the account joins the group: %+v", joined)
	}
}

func TestAChangeOfAnAccountTheAuditRefusesIsNotWritten(t *testing.T) {
	env := newRig(t, false)
	rec := env.audited()
	if _, _, err := env.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"}); err != nil {
		t.Fatal(err)
	}
	rec.Fail(func(event audit.Event) bool { return event.Action == audit.ActionUserUpdate })
	if _, err := env.s.UpdateUser(context.Background(), "t", "anna", UserUpdate{Roles: &[]string{"admin"}}); !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the recorder's error, got %v", err)
	}
	if user, _ := env.s.Store.Get("anna"); !slices.Equal(user.Roles, []string{"editor"}) {
		t.Fatalf("the roles must stay as they were: %v", user.Roles)
	}
}

func TestSignInsAreRecordedWithTheirSession(t *testing.T) {
	env := newRig(t, false)
	rec := env.audited()
	if _, _, err := env.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"}); err != nil {
		t.Fatal(err)
	}
	rec.Reset()
	same := func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }
	if w := env.do("POST", "/_camus/auth/login", `{"username":"anna","password":"wrong"}`, same); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	if w := env.do("POST", "/_camus/auth/login", `{"username":"a password?","password":"x"}`, same); w.Code != http.StatusUnauthorized {
		t.Fatalf("unknown name: %d", w.Code)
	}
	w := env.do("POST", "/_camus/auth/login", `{"username":"anna","password":"a good password"}`, same)
	if w.Code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", w.Code, w.Body)
	}
	logins := rec.Find(audit.ActionLogin)
	if len(logins) != 3 {
		t.Fatalf("sign-ins: %+v", logins)
	}
	wrong, unknown, ok := logins[0], logins[1], logins[2]
	if wrong.Result != audit.ResultDenied || wrong.Details["reason"] != refusedPassword ||
		wrong.Target["user"] != "anna" || wrong.Actor.IP != "192.0.2.10" || wrong.Actor.User != "" {
		t.Fatalf("the wrong password: %+v", wrong)
	}
	if unknown.Details["reason"] != refusedUnknown || unknown.Target != nil {
		t.Fatalf("a name nobody has is not recorded: %+v", unknown)
	}
	cookie := sessionCookie(w)
	if ok.Result != audit.ResultOK || ok.Actor.User != "anna" || ok.Actor.Session != SessionID(cookie.Value) ||
		!slices.Equal(ok.Actor.Roles, []string{"editor"}) || ok.Request == "" {
		t.Fatalf("the sign-in: %+v", ok)
	}
	if principal := env.s.Authenticate(cookieRequest(cookie)); principal.Session != ok.Actor.Session {
		t.Fatalf("the requests of the session name it: %q", principal.Session)
	}

	if w := env.do("POST", "/_camus/auth/logout", "", same, withCookie(cookie)); w.Code != http.StatusNoContent {
		t.Fatalf("sign-out: %d", w.Code)
	}
	logout := rec.Find(audit.ActionLogout)
	if len(logout) != 1 || logout[0].Actor.Session != ok.Actor.Session || logout[0].Target["user"] != "anna" ||
		logout[0].Target["session"] != ok.Actor.Session {
		t.Fatalf("the sign-out: %+v", logout)
	}
	if changed := rec.Find(audit.ActionUserUpdate); len(changed) != 0 {
		t.Fatalf("the sign-out ends its session, not the account's others: %+v", changed)
	}
}

func TestASignInThatCannotBeRecordedDoesNotHappen(t *testing.T) {
	env := newRig(t, false)
	rec := env.audited()
	if _, _, err := env.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"}); err != nil {
		t.Fatal(err)
	}
	rec.Fail(func(event audit.Event) bool { return event.Action == audit.ActionLogin })
	same := func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }
	w := env.do("POST", "/_camus/auth/login", `{"username":"anna","password":"a good password"}`, same)
	if w.Code != http.StatusServiceUnavailable || sessionCookie(w) != nil {
		t.Fatalf("no session without a record: %d %v", w.Code, w.Result().Cookies())
	}
}

func cookieRequest(cookie *http.Cookie) *http.Request {
	r, _ := http.NewRequest("GET", "/", nil)
	r.AddCookie(cookie)
	return r
}
