package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Whoever decides about requests without the role editor (a role the rules of the approvals name, or the role
// publisher) looks at them, at what they change and at the website with them, and decides; they read nothing of the
// working tree and change nothing else. Whoever decides about none gets none of it.
func TestWhoDecidesWithoutTheRoleEditorLooksAndDecidesOnly(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	env.configure(`
test_approval_rules:
  - prefix: /sites/demo/
    approvals:
      - {name: compliance, count: 1, roles: [compliance]}
      - {name: default, count: 1}
`)
	editorial := env.handler("editorial")
	var (
		asCora = as("cora", "compliance")
		asPia  = as("pia", "publisher")
		asOtto = as("otto", "auditor")
	)
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"), asEmil)
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"message":"rates"}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	decodeJSON(t, w, &submitted)
	id := submitted.ID

	for _, person := range []struct {
		name    string
		who     func(*http.Request)
		decides bool
	}{{"cora", asCora, true}, {"pia", asPia, true}, {"otto", asOtto, false}} {
		var me struct {
			Editor  bool `json:"editor"`
			Decides bool `json:"decides"`
		}
		decodeJSON(t, do(editorial, "GET", "/_camus/api/me", person.who), &me)
		if me.Editor || me.Decides != person.decides {
			t.Errorf("%s decides: %+v", person.name, me)
		}
	}

	// what deciding needs
	for _, target := range []string{
		"/_camus/api/sites",
		"/_camus/api/approvals",
		"/_camus/api/approvals/" + id,
		"/_camus/api/releases/" + id + "/changes",
		"/_camus/api/releases/" + id + "/models/sites/demo/index.yaml",
		"/_camus/api/releases/" + id + "/files/sites/demo/index.yaml",
		"/_camus/api/preparations",
		"/_camus/preview-release/" + id + "/demo/",
	} {
		if w := do(editorial, "GET", target, asCora); w.Code != 200 {
			t.Errorf("cora reads %s: %d %s", target, w.Code, w.Body)
		}
		if w := do(editorial, "GET", target, asOtto); w.Code != 403 {
			t.Errorf("otto decides about nothing, so not %s: %d", target, w.Code)
		}
	}
	if w := do(editorial, "GET", "/_camus/preview-release/"+id+"/demo/", asCora); !strings.Contains(w.Body.String(),
		"Version 2") {
		t.Errorf("cora sees the website as the request makes it live: %s", w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/convert", `{"yaml":"a: 1\n"}`, asCora); w.Code != 200 {
		t.Errorf("cora compares a page as YAML: %d %s", w.Code, w.Body)
	}

	// nothing of the working tree, nothing written
	for _, call := range []struct{ method, target, body string }{
		{"GET", "/_camus/api/changes", ""},
		{"GET", "/_camus/api/resources/sites/demo/index.yaml", ""},
		{"GET", "/_camus/api/models/sites/demo/index.yaml", ""},
		{"GET", "/_camus/api/library", ""},
		{"GET", "/_camus/api/history/sites/demo/index.yaml", ""},
		{"GET", "/_camus/preview/demo/", ""},
		{"PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 3")},
		{"POST", "/_camus/api/approvals", `{"sites":["demo"]}`},
		{"POST", "/_camus/api/approvals/" + id + "/withdraw", ""},
		{"POST", "/_camus/api/publish", `{"emergency":"now"}`},
	} {
		if w := do(editorial, call.method, call.target, call.body, asCora); w.Code != 403 {
			t.Errorf("cora must not %s %s: %d %s", call.method, call.target, w.Code, w.Body)
		}
	}

	// cora gives the approval of compliance, pia, a publisher, the last one
	var list severalApprovals
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", asCora), &list)
	if len(list.Open) != 1 || !list.Open[0].MayApprove || !list.Open[0].Required[0].Yours {
		t.Fatalf("cora gives the approval of compliance: %+v", list)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+id+"/approve", `{"note":"rates checked"}`, asCora); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"agreed":true`) {
		t.Fatalf("cora approves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+id+"/approve", "", asPia); w.Code != 200 ||
		strings.Contains(w.Body.String(), "agreed") {
		t.Fatalf("pia's approval makes it live: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/", asCora); w.Code != http.StatusForbidden {
		t.Errorf("the pages of the working tree stay the editors': %d", w.Code)
	}
}
