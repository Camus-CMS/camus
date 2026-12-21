package server_test

import (
	"strings"
	"testing"
)

// An administrator puts accounts into groups; a member has the roles of the group at once, and a workspace can name the
// group among its members.
func TestGroupsGiveTheirRolesAndMakeMembersOfWorkspaces(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, localOpts)
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"Start"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor"],"password":"a long password"}`,
		withSession(admin)); w.Code != 201 {
		t.Fatalf("create emil: %d %s", w.Code, w.Body)
	}
	emil, _ := loginAs(t, editorial, "emil", "a long password")
	if w := do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"my own password"}`,
		withSession(emil)); w.Code != 204 {
		t.Fatalf("change: %d", w.Code)
	} else {
		emil = cookieOf(w)
	}

	w := do(editorial, "POST", "/_camus/api/groups",
		`{"name":"editors","title":"Editors","roles":["publisher"],"members":["emil"]}`, withSession(admin))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"members":[{"username":"emil","display_name":"","counts":true}]`) {
		t.Fatalf("create the group: %d %s", w.Code, w.Body)
	}
	// emil publishes now, without signing in again
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 200 {
		t.Errorf("the role of the group: %d %s", w.Code, w.Body)
	}
	me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", withSession(emil)))
	if groups, _ := me["groups"].([]any); len(groups) != 1 || groups[0] != "editors" || me["publisher"] != true {
		t.Errorf("me: %v", me)
	}
	if list := do(editorial, "GET", "/_camus/api/users", withSession(admin)).Body.String(); !strings.Contains(list, `"groups":["editors"],"claimed":[]`) {
		t.Errorf("the account names its group: %s", list)
	}
	// a publisher reads the groups (for workspaces), only an administrator changes them
	if w := do(editorial, "GET", "/_camus/api/groups", withSession(emil)); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"editors"`) {
		t.Errorf("read as publisher: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/groups/editors", `{"roles":["admin"]}`, withSession(emil)); w.Code != 403 {
		t.Errorf("change as publisher: %d", w.Code)
	}

	// a workspace for the group: emil is a member by it
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name":"news","site":"demo","paths":["/news"],"groups":["editors"]}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/workspaces", withSession(emil)); w.Code != 200 || !strings.Contains(w.Body.String(), `"groups":["editors"]`) ||
		!strings.Contains(w.Body.String(), `"member":true`) {
		t.Errorf("emil in the workspace: %d %s", w.Code, w.Body)
	}

	// out of the group, emil loses its role at once
	if w := do(editorial, "PATCH", "/_camus/api/groups/editors", `{"description":"The editors","members":[]}`, withSession(admin)); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"description":"The editors"`) || !strings.Contains(w.Body.String(), `"members":[]`) {
		t.Fatalf("change the group: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 403 {
		t.Errorf("without the group: %d", w.Code)
	}
	// and back by the account
	if w := do(editorial, "PATCH", "/_camus/api/users/emil", `{"groups":["editors"]}`, withSession(admin)); w.Code != 200 {
		t.Errorf("into the group by the account: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 200 {
		t.Errorf("with the group again: %d", w.Code)
	}

	for name, tc := range map[string]struct {
		method, path, body string
		want               int
	}{
		"twice":         {"POST", "/_camus/api/groups", `{"name":"editors"}`, 409},
		"invalid name":  {"POST", "/_camus/api/groups", `{"name":"The Editors"}`, 422},
		"no account":    {"POST", "/_camus/api/groups", `{"name":"new","members":["nobody"]}`, 422},
		"unknown":       {"PATCH", "/_camus/api/groups/missing", `{"title":"x"}`, 404},
		"unknown group": {"PATCH", "/_camus/api/users/emil", `{"groups":["missing"]}`, 422},
	} {
		if w := do(editorial, tc.method, tc.path, tc.body, withSession(admin)); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
	}
	if w := do(editorial, "DELETE", "/_camus/api/groups/editors", "", withSession(admin)); w.Code != 204 {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/groups/editors", "", withSession(admin)); w.Code != 404 {
		t.Errorf("delete again: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 403 {
		t.Errorf("the group is gone: %d", w.Code)
	}
}

// With a gateway, its groups header makes members of a workspace; there is no management of groups.
func TestTheGroupsOfTheGatewayMakeMembersOfWorkspaces(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name":"news","site":"demo","paths":["/news"],"groups":["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name":"news"}`, asNina); w.Code != 200 {
		t.Errorf("nina, in the group newsroom of the gateway: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/groups", asPetra); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("groups with a gateway: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/groups", `{"name":"x"}`, as("root", "admin")); w.Code != 404 {
		t.Errorf("create with a gateway: %d", w.Code)
	}
}
