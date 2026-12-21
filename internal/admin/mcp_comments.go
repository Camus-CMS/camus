package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// The tools of the MCP server for the comments of the visitors below the pages of a site (see comments_api.go), for
// agents of whoever moderates them: they list the comments, and approve, refuse or delete one. What the people who
// moderate see of a writer besides the name (the address of a guest, the account) the tools leave out: an agent decides
// by what a comment says, and the addresses of the visitors stay with the site.
//
//	list_visitor_comments    GET /sites/{s}/comments          the comments that wait, show, were refused or reported
//	moderate_visitor_comment PATCH or DELETE /sites/{s}/comments/{id}
//	                                                          approve, refuse (as spam or against the rules) or delete

type mcpVisitorCommentsInput struct {
	Site  string `json:"site"            jsonschema:"the name of the site"`
	State string `json:"state,omitempty" jsonschema:"waiting (the default), shown, refused, reported or all"`
	Page  string `json:"page,omitempty"  jsonschema:"only those below the page at this public address, as /posts/hello"`
	Limit int    `json:"limit,omitempty" jsonschema:"at most so many comments (50 unless you say, at most 500)"`
}

// mcpVisitorComment is a comment as an agent sees it: without the address and the account of its writer.
type mcpVisitorComment struct {
	ID        string `json:"id"`
	Page      string `json:"page"`
	PageTitle string `json:"page_title,omitempty"`
	Parent    string `json:"parent,omitempty"`
	At        string `json:"at"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
	// EditorialTeam: a reply of the editorial team, written in the editorial UI.
	EditorialTeam bool             `json:"editorial_team,omitempty"`
	Deleted       bool             `json:"deleted,omitempty"`
	Check         map[string]any   `json:"check,omitempty"`
	Verdicts      []map[string]any `json:"verdicts,omitempty"` // of the plugins of the site
	Reports       []map[string]any `json:"reports,omitempty"`
	DecidedBy     string           `json:"decided_by,omitempty"`
}

func (c *mcpCall) listVisitorComments(_ context.Context, in mcpVisitorCommentsInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	query := url.Values{}
	switch in.State {
	case "":
		query.Set("state", "waiting")
	case "waiting", "shown", "refused", "reported":
		query.Set("state", in.State)
	case "all":
	default:
		return nil, errors.New("state is waiting, shown, refused, reported or all")
	}
	if in.Page != "" {
		query.Set("page", in.Page)
	}
	var listed struct {
		Comments []struct {
			mcpVisitorComment
			Site string `json:"site"`
		} `json:"comments"`
		Moderation string `json:"moderation"`
		Check      string `json:"check"`
	}
	target := apiURL("/_camus/api/sites/"+url.PathEscape(in.Site)+"/comments", query)
	if err := c.json(http.MethodGet, target, nil, &listed); err != nil {
		return nil, err
	}
	limit := mcpLimit(in.Limit, 50, 500)
	out := []mcpVisitorComment{}
	for _, comment := range listed.Comments {
		if len(out) == limit {
			break
		}
		comment.EditorialTeam = comment.Site != ""
		for _, report := range comment.Reports {
			delete(report, "by") // tells two reporters apart, and says nothing to an agent
		}
		out = append(out, comment.mcpVisitorComment)
	}
	return map[string]any{
		"site": in.Site, "moderation": listed.Moderation, "check": listed.Check, "total": len(listed.Comments),
		"comments": out, "more": len(listed.Comments) > len(out),
	}, nil
}

type mcpModerateInput struct {
	Site   string `json:"site"             jsonschema:"the name of the site"`
	ID     string `json:"id"               jsonschema:"the comment, as list_visitor_comments names it"`
	Page   string `json:"page"             jsonschema:"the public address of its page, as list_visitor_comments says"`
	Action string `json:"action"           jsonschema:"approve (it shows, and its reports end), refuse or delete"`
	Reason string `json:"reason,omitempty" jsonschema:"for refuse: spam, or rules (against the house rules)"`
}

func (c *mcpCall) moderateVisitorComment(_ context.Context, in mcpModerateInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	if in.ID == "" || in.Page == "" {
		return nil, errors.New("give the comment (id) and its page, as list_visitor_comments names them")
	}
	base := "/_camus/api/sites/" + url.PathEscape(in.Site) + "/comments/" + url.PathEscape(in.ID)
	switch in.Action {
	case "approve", "refuse":
		body := map[string]string{"page": in.Page, "state": "shown"}
		if in.Action == "refuse" {
			if in.Reason != "spam" && in.Reason != "rules" {
				return nil, errors.New("a comment is refused as spam, or against the house rules (rules)")
			}
			body["state"], body["reason"] = "refused", in.Reason
		}
		var decided struct {
			mcpVisitorComment
			Site string `json:"site"`
		}
		if err := c.json(http.MethodPatch, base, body, &decided); err != nil {
			return nil, err
		}
		decided.EditorialTeam = decided.Site != ""
		decided.Reports = nil
		return map[string]any{"done": in.Action, "comment": decided.mcpVisitorComment}, nil
	case "delete":
		if err := c.json(http.MethodDelete, apiURL(base, url.Values{"page": {in.Page}}), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"done": "delete", "id": in.ID,
			"note": "A comment with replies stays as deleted, without its name and text; the replies stay."}, nil
	}
	return nil, errors.New("action is approve, refuse or delete")
}
