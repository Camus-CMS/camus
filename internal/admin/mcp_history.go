package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// The tools of the MCP server for the history of a page (see history_api.go and mcp_tools.go):
//
//	page_history  GET /history/{path}                 the releases in which the page changed, and its saves where
//	                                                  the audit keeps them
//	restore_page  GET /releases/{id}/models/{path},   an earlier state comes back into the draft of who asks, as
//	              GET /saves/{sum}/models/{path},     the editor would make it again by hand: they see it, save it or
//	              PUT /models/{path}                  throw it away
//
// read_page reads such a state with release or save.

type mcpHistoryInput struct {
	Path  string `json:"path"            jsonschema:"the file of the page, as /sites/blog/posts/hello.yaml"`
	Limit int    `json:"limit,omitempty" jsonschema:"at most so many states of each (20 unless you say, at most 100)"`
}

// mcpHistoryNote says what the agent does with the history of a page.
const mcpHistoryNote = "versions are the releases in which the page changed (live: the state the visitors see; " +
	"pending: waiting for an approval), saves the states it was saved in, where the audit keeps them. read_page " +
	"with release (or save: its state) shows the page as it was; restore_page brings that state back into your " +
	"draft. working says how the page in the working tree relates to the live one."

func (c *mcpCall) pageHistory(_ context.Context, in mcpHistoryInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	query := url.Values{"limit": {strconv.Itoa(mcpLimit(in.Limit, 20, 100))}}
	var history map[string]any
	if err := c.json(http.MethodGet, apiURL("/_camus/api/history"+resourcePath, query), nil, &history); err != nil {
		return nil, err
	}
	history["note"] = mcpHistoryNote
	return history, nil
}

// stateURL is the route of the page at resourcePath as a release holds it, or as a save left it; "" for neither.
func stateURL(resourcePath, release, save string) (string, error) {
	switch {
	case release != "" && save != "":
		return "", errors.New("name one state: a release or a save")
	case release != "":
		return apiURL("/_camus/api/releases/"+url.PathEscape(release)+"/models"+resourcePath, nil), nil
	case save != "":
		return apiURL("/_camus/api/saves/"+url.PathEscape(save)+"/models"+resourcePath, nil), nil
	}
	return "", nil
}

type mcpRestoreInput struct {
	Path    string `json:"path"              jsonschema:"the file of the page, as /sites/blog/posts/hello.yaml"`
	Release string `json:"release,omitempty" jsonschema:"the release whose state of the page comes back (page_history)"`
	Save    string `json:"save,omitempty"    jsonschema:"or the save whose state comes back (page_history: state)"`
}

// mcpRestored is the answer of restore_page: what was written, and from where.
type mcpRestored struct {
	mcpSaved
	From string `json:"from"` // "release <id>" or "save <sum>"
	Note string `json:"note"`
}

// restorePage writes an earlier state of a page into the draft of who asks: the editors see it there, and nothing of
// what is saved now is lost until somebody saves the draft. A page that is gone comes back as a new page.
func (c *mcpCall) restorePage(_ context.Context, in mcpRestoreInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	target, err := stateURL(resourcePath, in.Release, in.Save)
	if err != nil {
		return nil, err
	}
	if target == "" {
		return nil, errors.New("name the state that comes back: a release or a save (page_history lists them)")
	}
	var state modelDoc
	if err := c.json(http.MethodGet, target, nil, &state); err != nil {
		return nil, err
	}
	out := mcpRestored{From: "release " + in.Release}
	if in.Save != "" {
		out.From = "save " + in.Save
	}
	var now modelDoc
	err = c.json(http.MethodGet, modelURL(resourcePath, url.Values{"draft": {"1"}}), nil, &now)
	var refusal *mcpRefusal
	if errors.As(err, &refusal) && refusal.status == http.StatusNotFound { // gone: it comes back as a new page
		var answer map[string]any
		body := map[string]any{"yaml": state.YAML, "create": true}
		if err := c.json(http.MethodPut, modelURL(resourcePath, nil), body, &answer); err != nil {
			return nil, err
		}
		out.mcpSaved = c.saved(answer)
		out.Note = "The page was gone: it is there again, as a new page in the working tree."
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	body := map[string]any{"yaml": state.YAML, "version": now.Version, "draft": true}
	if err := c.json(http.MethodPut, modelURL(resourcePath, nil), body, &answer); err != nil {
		return nil, err
	}
	out.mcpSaved = c.saved(answer)
	out.Note = "The earlier state is in your draft of the page: save_draft makes it the page, discard_draft throws " +
		"it away."
	if !out.Draft { // the draft came back to the page as it is saved
		out.Note = "The page is saved in this state already: nothing changed."
	}
	return out, nil
}
