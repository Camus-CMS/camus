package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// The tools of the MCP server for the work of the editors besides the pages (see mcp_tools.go): their tasks (see
// tasks_api.go), and the requests for approval (see approvals_api.go), which the agent follows and withdraws, but
// never decides: an approval is the judgment of a person, the second pair of eyes.
//
//	list_tasks       GET /tasks, GET /people           the tasks, and whom a task can be for
//	create_task      POST /tasks                       a task for a person or a role
//	comment_task     POST /tasks/{id}/comments         a comment on a task
//	change_comment   PATCH or DELETE /tasks/{id}/comments/{comment}
//	                                                   a comment of one's own changed, or deleted
//	change_task      PATCH /tasks/{id}                 its state (doing, done), whom it is for, its day, where a
//	                                                   comment is …
//	list_requests    GET /approvals                    the requests waiting, and the decided ones
//	withdraw_request POST /approvals/{id}/withdraw     a request of who asks goes back

// ---- Tasks --------------------------------------------------------------------------------------------------------

type mcpTasksInput struct {
	State   string `json:"state,omitempty"   jsonschema:"open (not done; the default), done or all"`
	Mine    bool   `json:"mine,omitempty"    jsonschema:"only those for you: assigned to you or to a role of yours"`
	Subject string `json:"subject,omitempty" jsonschema:"only those about this page, file or folder"`
	Below   bool   `json:"below,omitempty"   jsonschema:"with a folder as subject: also those about what lies in it"`
}

func (c *mcpCall) listTasks(_ context.Context, in mcpTasksInput) (any, error) {
	query := url.Values{}
	switch in.State {
	case "", "open":
		query.Set("state", "open")
	case "done":
		query.Set("state", "done")
	case "all":
	default:
		return nil, errors.New("state is open, done or all")
	}
	if in.Mine {
		query.Set("mine", "true")
	}
	if in.Subject != "" {
		subject, err := c.resourcePath(in.Subject)
		if err != nil {
			return nil, err
		}
		query.Set("subject", subject)
		if in.Below {
			query.Set("below", "true")
		}
	}
	var listed struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := c.json(http.MethodGet, apiURL("/_camus/api/tasks", query), nil, &listed); err != nil {
		return nil, err
	}
	listed.Tasks = slices.DeleteFunc(listed.Tasks, func(listedTask map[string]any) bool {
		subject, _ := listedTask["subject"].(string)
		return !c.ofSite(subject)
	})
	var people map[string]any
	if err := c.json(http.MethodGet, "/_camus/api/people", nil, &people); err != nil {
		return nil, err
	}
	return map[string]any{"tasks": listed.Tasks, "people": people["people"], "roles": people["roles"]}, nil
}

// ofSite says whether a task about subject (a resource path; "": about nothing in particular) is one the call may see:
// any, unless it is bound to a site, which a task about something else is not of.
func (c *mcpCall) ofSite(subject string) bool {
	if c.only == nil || subject == "" {
		return true
	}
	inSite := c.api.sites().ForResource(subject)
	return inSite != nil && inSite.Name == c.only.Name
}

type mcpCreateTaskInput struct {
	Title    string `json:"title"              jsonschema:"what is to be done, in a line"`
	Text     string `json:"text,omitempty"     jsonschema:"more about it"`
	Subject  string `json:"subject,omitempty"  jsonschema:"the page, file or folder it is about"`
	Assignee string `json:"assignee,omitempty" jsonschema:"the person it is for, by the name list_tasks gives (people)"`
	Role     string `json:"role,omitempty"     jsonschema:"or the role whose people it is for (roles)"`
	Due      string `json:"due,omitempty"      jsonschema:"the day it is to be done by, as 2026-05-31"`
	Field    string `json:"field,omitempty"    jsonschema:"for a comment on the page: its field, as fields.body"`
	Quote    string `json:"quote,omitempty"    jsonschema:"and the passage of its text, word for word as it reads"`
}

func (c *mcpCall) createTask(_ context.Context, in mcpCreateTaskInput) (any, error) {
	body := map[string]any{"title": in.Title}
	for key, value := range map[string]string{
		"text": in.Text, "assignee": in.Assignee, "role": in.Role, "due": in.Due,
	} {
		if value != "" {
			body[key] = value
		}
	}
	if in.Subject != "" {
		subject, err := c.resourcePath(in.Subject)
		if err != nil {
			return nil, err
		}
		body["subject"] = subject
	}
	if in.Field != "" {
		body["anchor"] = map[string]string{"field": in.Field, "quote": in.Quote}
	} else if in.Quote != "" {
		return nil, errors.New("a passage is quoted in a field: give the field too")
	}
	var created map[string]any
	err := c.json(http.MethodPost, "/_camus/api/tasks", body, &created)
	return created, err
}

// task is the task of the id, which the call may see (see ofSite).
func (c *mcpCall) task(id string) (map[string]any, error) {
	var found map[string]any
	if err := c.json(http.MethodGet, apiURL("/_camus/api/tasks/"+url.PathEscape(id), nil), nil, &found); err != nil {
		return nil, err
	}
	if subject, _ := found["subject"].(string); !c.ofSite(subject) {
		return nil, fmt.Errorf("the task %s is about %s, which is not in the site %q", id, subject, c.only.Name)
	}
	return found, nil
}

type mcpCommentInput struct {
	ID   string `json:"id"   jsonschema:"the task, as list_tasks names it"`
	Text string `json:"text" jsonschema:"the comment"`
}

func (c *mcpCall) commentTask(_ context.Context, in mcpCommentInput) (any, error) {
	if _, err := c.task(in.ID); err != nil {
		return nil, err
	}
	var commented map[string]any
	target := apiURL("/_camus/api/tasks/"+url.PathEscape(in.ID)+"/comments", nil)
	err := c.json(http.MethodPost, target, map[string]any{"text": in.Text}, &commented)
	return commented, err
}

type mcpEditCommentInput struct {
	ID      string `json:"id"               jsonschema:"the task, as list_tasks names it"`
	Comment string `json:"comment"          jsonschema:"the comment, by the id its entry in the log has"`
	Text    string `json:"text,omitempty"   jsonschema:"its new text"`
	Delete  bool   `json:"delete,omitempty" jsonschema:"delete it instead"`
}

func (c *mcpCall) editComment(_ context.Context, in mcpEditCommentInput) (any, error) {
	if _, err := c.task(in.ID); err != nil {
		return nil, err
	}
	target := apiURL("/_camus/api/tasks/"+url.PathEscape(in.ID)+"/comments/"+url.PathEscape(in.Comment), nil)
	method, body := http.MethodPatch, any(map[string]any{"text": in.Text})
	switch {
	case in.Delete:
		method, body = http.MethodDelete, nil
	case in.Text == "":
		return nil, errors.New("give the new text, or delete: true")
	}
	var changed map[string]any
	err := c.json(method, target, body, &changed)
	return changed, err
}

type mcpChangeTaskInput struct {
	ID       string  `json:"id"                 jsonschema:"the task, as list_tasks names it"`
	State    *string `json:"state,omitempty"    jsonschema:"open, doing (somebody works on it) or done"`
	Assignee *string `json:"assignee,omitempty" jsonschema:"the person it is for (empty: nobody in particular)"`
	Role     *string `json:"role,omitempty"     jsonschema:"or the role whose people it is for"`
	Due      *string `json:"due,omitempty"      jsonschema:"the day it is to be done by, as 2026-05-31 (empty: none)"`
	Title    *string `json:"title,omitempty"    jsonschema:"what is to be done, in a line"`
	Text     *string `json:"text,omitempty"     jsonschema:"more about it"`
	Field    string  `json:"field,omitempty"    jsonschema:"moves a comment to this field of its page, as fields.body"`
	Quote    string  `json:"quote,omitempty"    jsonschema:"and to this passage of its text, word for word"`
}

func (c *mcpCall) changeTask(_ context.Context, in mcpChangeTaskInput) (any, error) {
	if _, err := c.task(in.ID); err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range map[string]*string{
		"state": in.State, "assignee": in.Assignee, "role": in.Role, "due": in.Due, "title": in.Title, "text": in.Text,
	} {
		if value != nil {
			body[key] = *value
		}
	}
	if in.Field != "" {
		body["anchor"] = map[string]string{"field": in.Field, "quote": in.Quote}
	} else if in.Quote != "" {
		return nil, errors.New("a passage is quoted in a field: give the field too")
	}
	if len(body) == 0 {
		return nil, errors.New("say what changes: state, assignee, role, due, title, text or field")
	}
	var changed map[string]any
	err := c.json(http.MethodPatch, apiURL("/_camus/api/tasks/"+url.PathEscape(in.ID), nil), body, &changed)
	return changed, err
}

// ---- Requests for approval ----------------------------------------------------------------------------------------

type mcpRequestsInput struct {
	Decided bool `json:"decided,omitempty" jsonschema:"also the decided ones, newest first"`
	Limit   int  `json:"limit,omitempty"   jsonschema:"at most so many decided ones (20 unless you say, at most 100)"`
}

// mcpRequest is a request for approval as list_requests names it.
type mcpRequest struct {
	ID      string    `json:"id"`
	State   string    `json:"state"` // pending, scheduled, emergency; approved, rejected, withdrawn, live …
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Message string    `json:"message,omitempty"`
	// Paths: what it publishes (at most mcpRequestPaths of them); none: everything.
	Paths     []string                  `json:"paths,omitempty"`
	MorePaths int                       `json:"more_paths,omitempty"`
	LiveAt    time.Time                 `json:"live_at,omitzero"`
	Workspace string                    `json:"workspace,omitempty"`
	Decision  *publish.ApprovalDecision `json:"decision,omitempty"`
	// Stale: it can no longer go live; Diverged: files changed again since it was submitted.
	Stale    bool     `json:"stale,omitempty"`
	Diverged []string `json:"diverged,omitempty"`
	// WaitsForYou: you may approve it, which your person does in the editorial UI; MayWithdraw: withdraw_request takes
	// it back.
	WaitsForYou bool `json:"waits_for_you,omitempty"`
	MayWithdraw bool `json:"may_withdraw,omitempty"`
}

// mcpRequestPaths bounds the paths a request names.
const mcpRequestPaths = 50

// mcpRequestsNote says what the agent does with the requests.
const mcpRequestsNote = "A person decides about a request in the editorial UI (Approvals); no tool approves or " +
	"rejects one. Tell your person of those that wait for them (waits_for_you)."

// requests are the requests the call may see: for a call bound to a site, those that publish everything, or some of
// its files.
func (c *mcpCall) requests(limit int) (open, decided []mcpRequest, err error) {
	var listed struct {
		Open    []approvalRequest `json:"open"`
		Decided []approvalRequest `json:"decided"`
	}
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	if err := c.json(http.MethodGet, apiURL("/_camus/api/approvals", query), nil, &listed); err != nil {
		return nil, nil, err
	}
	convert := func(requests []approvalRequest) []mcpRequest {
		out := []mcpRequest{}
		for _, request := range requests {
			if c.only != nil && len(request.Paths) > 0 && !slices.ContainsFunc(request.Paths, c.ofSite) {
				continue
			}
			item := mcpRequest{
				ID: request.ID, State: request.State, By: request.By, At: request.At, Message: request.Message,
				Paths: request.Paths, LiveAt: request.LiveAt, Workspace: request.Workspace,
				Decision: request.Decision, Stale: request.Stale, Diverged: request.Diverged,
				WaitsForYou: request.MayApprove, MayWithdraw: request.MayWithdraw,
			}
			if len(item.Paths) > mcpRequestPaths {
				item.Paths, item.MorePaths = item.Paths[:mcpRequestPaths], len(item.Paths)-mcpRequestPaths
			}
			out = append(out, item)
		}
		return out
	}
	return convert(listed.Open), convert(listed.Decided), nil
}

func (c *mcpCall) listRequests(_ context.Context, in mcpRequestsInput) (any, error) {
	limit := mcpLimit(in.Limit, 20, 100)
	open, decided, err := c.requests(limit)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"open": open, "note": mcpRequestsNote}
	if in.Decided {
		out["decided"] = decided
	}
	return out, nil
}

type mcpWithdrawInput struct {
	ID string `json:"id" jsonschema:"the request, as list_requests or the answer of publish names it"`
}

func (c *mcpCall) withdrawRequest(_ context.Context, in mcpWithdrawInput) (any, error) {
	if c.only != nil { // a request that publishes more than the site the call is bound to is not its to withdraw
		var request approvalRequest
		target := apiURL("/_camus/api/approvals/"+url.PathEscape(in.ID), nil)
		if err := c.json(http.MethodGet, target, nil, &request); err != nil {
			return nil, err
		}
		if len(request.Paths) == 0 || slices.ContainsFunc(request.Paths, func(p string) bool { return !c.ofSite(p) }) {
			return nil, fmt.Errorf("the request %s publishes more than the site %q", in.ID, c.only.Name)
		}
	}
	var withdrawn map[string]any
	target := apiURL("/_camus/api/approvals/"+url.PathEscape(in.ID)+"/withdraw", nil)
	err := c.json(http.MethodPost, target, map[string]any{}, &withdrawn)
	return withdrawn, err
}
