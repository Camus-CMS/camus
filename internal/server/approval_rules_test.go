package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/admin"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// The rules of the approvals in these tests, as a program of its own would bring them (see server.RegisterApprovalRules):
// the section test_approval_rules, the first rule whose prefix a changed file has names what it needs, and what no rule
// names needs one approval as without rules.
type prefixRule struct {
	Prefix    string `yaml:"prefix"`
	Approvals []struct {
		Name     string        `yaml:"name"`
		Count    int           `yaml:"count"`
		Roles    []string      `yaml:"roles"`
		Remind   time.Duration `yaml:"remind"`
		Deadline time.Duration `yaml:"deadline"`
		Escalate []string      `yaml:"escalate"`
	} `yaml:"approvals"`
}

type prefixRules []prefixRule

func init() {
	config.RegisterSection("test_approval_rules")
	server.RegisterApprovalRules(func(cfg *config.Config) (admin.ApprovalRules, error) {
		var rules prefixRules
		if err := cfg.Section("test_approval_rules", &rules); err != nil || rules == nil {
			return nil, err
		}
		return rules, nil
	})
}

func (rules prefixRules) Requirements(files []admin.ChangedFile) []admin.Requirement {
	var out []admin.Requirement
	add := func(requirement admin.Requirement) {
		if !slices.ContainsFunc(out, func(had admin.Requirement) bool { return had.Name == requirement.Name }) {
			out = append(out, requirement)
		}
	}
	for _, file := range files {
		matched := false
		for _, rule := range rules {
			if !strings.HasPrefix(file.Path, rule.Prefix) {
				continue
			}
			for _, approval := range rule.Approvals {
				add(admin.Requirement{
					Name: approval.Name, Count: approval.Count, Roles: approval.Roles, Remind: approval.Remind,
					Deadline: approval.Deadline, Escalate: approval.Escalate,
				})
			}
			matched = true
			break
		}
		if !matched {
			add(admin.Requirement{Name: admin.DefaultRequirement, Count: 1})
		}
	}
	return out
}

func (rules prefixRules) Roles() []string {
	var out []string
	for _, rule := range rules {
		for _, approval := range rule.Approvals {
			for _, role := range approval.Roles {
				if !slices.Contains(out, role) {
					out = append(out, role)
				}
			}
		}
	}
	return out
}

type severalApprovals struct {
	Rules bool `json:"rules"`
	Open  []struct {
		ID         string `json:"id"`
		State      string `json:"state"`
		MayApprove bool   `json:"may_approve"`
		Last       bool   `json:"last"`
		Refusal    string `json:"refusal"`
		MayReject  bool   `json:"may_reject"`
		Required   []struct {
			Name  string   `json:"name"`
			Count int      `json:"count"`
			By    []string `json:"by"`
			Yours bool     `json:"yours"`
		} `json:"required"`
		Agreements []struct {
			By string   `json:"by"`
			As []string `json:"as"`
		} `json:"agreements"`
	} `json:"open"`
}

func TestARequestWaitsForEveryApprovalTheRulesAskFor(t *testing.T) {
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
		asCarl  = as("carl", "editor,compliance")
		asFrank = as("frank", "editor,compliance")
		asDora  = as("dora", "editor")
	)
	list := func(who func(*http.Request)) severalApprovals {
		t.Helper()
		var out severalApprovals
		w := do(editorial, "GET", "/_camus/api/approvals", who)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Open) != 1 {
			t.Fatalf("the approvals: %v %s", err, w.Body)
		}
		return out
	}

	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"), asEmil)
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"message":"rates"}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	decodeJSON(t, w, &submitted)

	carl := list(asCarl)
	request := carl.Open[0]
	if !carl.Rules || len(request.Required) != 2 || request.Required[0].Name != "compliance" || !request.Required[0].Yours ||
		request.Required[1].Yours || !request.MayApprove || request.Last {
		t.Fatalf("carl gives the approval of compliance, not the last: %+v", carl)
	}
	if anna := list(asAnna).Open[0]; !anna.MayApprove || anna.Last || anna.Required[0].Yours || !anna.Required[1].Yours {
		t.Fatalf("anna, a publisher, gives the other: %+v", anna)
	}
	if dora := list(asDora).Open[0]; dora.MayApprove || dora.Refusal != "rules" || dora.MayReject {
		t.Fatalf("dora gives none of them: %+v", dora)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asDora); w.Code != 403 {
		t.Fatalf("so she cannot approve: %d %s", w.Code, w.Body)
	}

	w = do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", `{"note":"rates checked"}`, asCarl)
	var agreed struct {
		Agreed  bool     `json:"agreed"`
		Waiting []string `json:"waiting"`
	}
	decodeJSON(t, w, &agreed)
	if w.Code != 200 || !agreed.Agreed || !slices.Equal(agreed.Waiting, []string{"default"}) {
		t.Fatalf("carl's approval waits for a publisher: %d %s", w.Code, w.Body)
	}
	if carl := list(asCarl).Open[0]; carl.MayApprove || carl.Refusal != "agreed" {
		t.Fatalf("carl approved already: %+v", carl)
	}
	if frank := list(asFrank).Open[0]; frank.MayApprove || frank.Refusal != "approved_for" || !frank.MayReject {
		t.Fatalf("compliance has its approval: %+v", frank)
	}
	anna := list(asAnna).Open[0]
	if !anna.Last || len(anna.Agreements) != 1 || anna.Agreements[0].By != "carl" ||
		!slices.Equal(anna.Required[0].By, []string{"carl"}) || len(anna.Required[1].By) != 0 {
		t.Fatalf("anna gives the last approval: %+v", anna)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asAnna); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	var activations []struct {
		ReleaseID string   `json:"release_id"`
		By        string   `json:"by"`
		Approvers []string `json:"approvers"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/activations", asAnna), &activations)
	if last := activations[len(activations)-1]; last.ReleaseID != submitted.ID || last.By != "anna" ||
		!slices.Equal(last.Approvers, []string{"carl", "anna"}) {
		t.Fatalf("the activation names both: %+v", last)
	}

	// What no rule names needs one approval, as without rules.
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asEmil)
	decodeJSON(t, w, &submitted)
	if blog := list(asAnna).Open[0]; !blog.MayApprove || !blog.Last || len(blog.Required) != 1 {
		t.Fatalf("the blog needs one approval: %+v", blog)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asAnna); w.Code != 200 ||
		strings.Contains(w.Body.String(), "agreed") {
		t.Fatalf("anna's approval makes it live: %d %s", w.Code, w.Body)
	}
}
