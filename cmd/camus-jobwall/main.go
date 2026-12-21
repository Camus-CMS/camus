// Command camus-jobwall is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that posts the job
// offers of the sites on Jobwall, a job board made up for the example: a job offer that goes live is posted, one that
// changes is updated, and one that is withdrawn (deleted, moved, no longer open to everybody, or off the net from the
// time its metadata or its folder name) is taken down. The editor
// of a job offer shows its posting, with buttons to post it now and to take it down.
//
// Jobwall does not exist; the plugin shows how a plugin follows the pages of a type, and how it keeps what it needs of
// each, the ID of its posting, in a note on the page (see plugin.Note). The API it talks to:
//
//	POST   /boards/{board}/postings        a new posting → 201 {"id": "…", "url": "…"}
//	PUT    /boards/{board}/postings/{id}   the posting changed → 200 {"id": "…", "url": "…"}; 404: it is gone
//	DELETE /boards/{board}/postings/{id}   take it down → 204; 404: it is gone already
//
// with the key of the API as a bearer token and the posting as JSON (see posting). A POST for an event carries the ID
// of the event as Idempotency-Key, so that an event that comes again (Camus delivers at least once) posts once.
//
// The environment of the plugin:
//
//	JOBWALL_API_KEY     the key of the API (required)
//	JOBWALL_API_URL     the API (default https://api.jobwall.example/v1)
//	JOBWALL_PAGE_TYPES  the types of the pages it posts, separated by commas (default job, the type of the extension
//	                    club)
//
// What each site sets for it in its definition (plugins: {jobwall: {…}}): board, the board of the site on Jobwall. Of
// a page it takes the title and the fields location, employment, deadline, apply_url, teaser and body.
package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	key := strings.TrimSpace(os.Getenv("JOBWALL_API_KEY"))
	if key == "" {
		fmt.Fprintln(os.Stderr, "camus-jobwall: JOBWALL_API_KEY is not set")
		os.Exit(2)
	}
	api := &jobwall{
		base: strings.TrimRight(cmp.Or(os.Getenv("JOBWALL_API_URL"), "https://api.jobwall.example/v1"), "/"),
		key:  key,
		http: &http.Client{Timeout: 30 * time.Second},
	}
	plugin.Serve(newPlugin(api, pageTypes(os.Getenv("JOBWALL_PAGE_TYPES"))))
}

// pageTypes are the types of the pages named, separated by commas; none names job.
func pageTypes(names string) []string {
	var out []string
	for name := range strings.SplitSeq(names, ",") {
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return []string{"job"}
	}
	return out
}

// The texts the plugin answers with (translated by the manifest).
const (
	notePosted    = "Posted"
	noteTakenDown = "Taken down"
	msgPosted     = "The job offer is on Jobwall."
	msgNotLive    = "The job offer is not live yet: it is posted once it goes live."
	msgNotThere   = "The job offer is not on Jobwall."
	msgTakenDown  = "The job offer is off Jobwall; it stays on the site."
	descPlugin    = "Posts the job offers of the site on Jobwall, a job board made up for the example: a job offer " +
		"that goes live is posted, one that changes is updated, one that is withdrawn is taken down."
	helpBoard    = "The board of the site on Jobwall, as its address names it: jobwall.example/b/<board>."
	descPost     = "Posts the job offer as it is live, or updates its posting."
	descTakeDown = "Takes the posting off Jobwall. The job offer stays on the site; what changes on it is not " +
		"posted until somebody posts it again."
	confirmTakeOff = "Take the job offer off Jobwall? It stays on the site."
)

// newManifest is what the plugin tells Camus of itself: it hears of the pages of the types, and offers its actions on
// them.
func newManifest(types []string) plugin.Manifest {
	var events []plugin.Subscription
	for _, eventType := range []string{plugin.EventPagePublished, plugin.EventPageChanged, plugin.EventPageWithdrawn} {
		events = append(events, plugin.Subscription{Type: eventType, PageTypes: types})
	}
	return plugin.Manifest{
		API:         plugin.APIVersion,
		ID:          "jobwall",
		Version:     version,
		Title:       "Jobwall",
		Description: descPlugin,
		Events:      events,
		Settings:    []plugin.Field{{Name: "board", Label: "Board", Required: true, Help: helpBoard}},
		Actions: []plugin.Action{
			{
				ID: "post", Context: plugin.ContextPage, PageTypes: types, Role: plugin.RolePublisher,
				Label: "Post now", Description: descPost,
			},
			{
				ID: "take-down", Context: plugin.ContextPage, PageTypes: types, Role: plugin.RolePublisher,
				Label: "Take down", Description: descTakeDown, Confirm: confirmTakeOff,
			},
		},
		Translations: map[string]map[string]string{"de": {
			descPlugin: "Schreibt die Stellenanzeigen der Site auf Jobwall aus, einer für das Beispiel erfundenen " +
				"Jobbörse: eine Stellenanzeige, die live geht, wird ausgeschrieben, eine geänderte aktualisiert, " +
				"eine zurückgezogene von der Börse genommen.",
			"Board": "Board",
			helpBoard: "Das Board der Site auf Jobwall, wie es seine Adresse nennt: " +
				"jobwall.example/b/<board>.",
			"Post now":  "Jetzt ausschreiben",
			descPost:    "Schreibt die Stellenanzeige so aus, wie sie live ist, oder aktualisiert ihre Ausschreibung.",
			"Take down": "Zurückziehen",
			descTakeDown: "Nimmt die Ausschreibung von Jobwall. Die Stellenanzeige bleibt auf der Site; was sich an " +
				"ihr ändert, wird erst wieder ausgeschrieben, wenn jemand sie ausschreibt.",
			confirmTakeOff: "Die Stellenanzeige von Jobwall nehmen? Sie bleibt auf der Site.",
			notePosted:     "Ausgeschrieben",
			noteTakenDown:  "Zurückgezogen",
			msgPosted:      "Die Stellenanzeige ist auf Jobwall.",
			msgNotLive:     "Die Stellenanzeige ist noch nicht live: sie wird ausgeschrieben, sobald sie live geht.",
			msgNotThere:    "Die Stellenanzeige ist nicht auf Jobwall.",
			msgTakenDown:   "Die Stellenanzeige ist nicht mehr auf Jobwall; auf der Site bleibt sie.",
		}},
	}
}

func newPlugin(api *jobwall, types []string) *plugin.Plugin {
	told := newManifest(types)
	told.Network = []string{plugin.HostOf(api.base)} // the API of the job board
	return &plugin.Plugin{
		Manifest: told,
		OnPage:   api.onPage,
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"post":      api.postNow,
			"take-down": api.takeDown,
		},
	}
}

// onPage posts a job offer that went live or changed, and takes down one that was withdrawn.
func (j *jobwall) onPage(
	ctx context.Context, event plugin.Event, data plugin.PageEvent,
) (plugin.EventReply, error) {
	board, err := boardOf(data.Site)
	if err != nil {
		return plugin.EventReply{}, err
	}
	note := data.Page.Note
	if event.Type == plugin.EventPageWithdrawn {
		if id := postingOf(note); id != "" {
			if err := j.remove(ctx, board, id); err != nil {
				return plugin.EventReply{}, err
			}
		}
		return plugin.EventReply{Forget: true}, nil
	}
	if note != nil && note.Data["down"] == "true" {
		return plugin.EventReply{}, nil // taken down by hand: it stays down until somebody posts it
	}
	posted, err := j.put(ctx, board, postingOf(note), postingFrom(data.Site, data.Page), event.ID)
	if err != nil {
		return plugin.EventReply{}, err
	}
	return plugin.EventReply{Note: posted.note()}, nil
}

// postNow posts the job offer as it is live, or updates its posting (also one that was taken down).
func (j *jobwall) postNow(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	board, err := boardOf(req.Site)
	if err != nil {
		return plugin.ActionResult{}, err
	}
	if req.Page == nil {
		return plugin.ActionResult{}, plugin.Permanent(errors.New("the action is one of a page"))
	}
	if !req.Page.Live {
		return plugin.ActionResult{Message: msgNotLive}, nil
	}
	posted, err := j.put(ctx, board, postingOf(req.Page.Note), postingFrom(req.Site, *req.Page), "")
	if err != nil {
		return plugin.ActionResult{}, err
	}
	return plugin.ActionResult{Message: msgPosted, Link: posted.URL, Note: posted.note()}, nil
}

// takeDown takes the posting of the job offer down, and notes that it stays down.
func (j *jobwall) takeDown(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	board, err := boardOf(req.Site)
	if err != nil {
		return plugin.ActionResult{}, err
	}
	if req.Page == nil {
		return plugin.ActionResult{}, plugin.Permanent(errors.New("the action is one of a page"))
	}
	id := postingOf(req.Page.Note)
	if id == "" {
		return plugin.ActionResult{Message: msgNotThere}, nil
	}
	if err := j.remove(ctx, board, id); err != nil {
		return plugin.ActionResult{}, err
	}
	return plugin.ActionResult{
		Message: msgTakenDown, Note: &plugin.Note{Text: noteTakenDown, Data: map[string]string{"down": "true"}},
	}, nil
}

func boardOf(st plugin.Site) (string, error) {
	board := strings.TrimSpace(st.Settings["board"])
	if board == "" {
		return "", plugin.Permanent(errors.New("the site sets no board"))
	}
	return board, nil
}

// postingOf is the ID of the posting the note keeps, "" when there is none.
func postingOf(note *plugin.Note) string {
	if note == nil {
		return ""
	}
	return note.Data["posting"]
}

// posting is a job offer as Jobwall takes it.
type posting struct {
	// Reference names the job offer in the site: "<site>:<address>".
	Reference  string `json:"reference"`
	Title      string `json:"title"`
	Location   string `json:"location,omitempty"`
	Employment string `json:"employment,omitempty"` // volunteer, part-time, full-time, internship, …
	Deadline   string `json:"deadline,omitempty"`   // the last day to apply, 2006-01-02
	// Apply is where to apply: a form (https://…) or an e-mail address (mailto:…); the job offer itself where its
	// page names no other.
	Apply       string `json:"apply,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"` // Markdown
	Link        string `json:"link,omitempty"`        // the job offer on the site
	Language    string `json:"language,omitempty"`
}

func postingFrom(st plugin.Site, page plugin.Page) posting {
	return posting{
		Reference: st.Name + ":" + page.URL, Title: page.Title, Location: page.Text("location"),
		Employment: page.Text("employment"), Deadline: dateOf(page.Text("deadline")),
		Apply:   cmp.Or(st.Resolve(page.Text("apply_url")), page.Link),
		Summary: page.Text("teaser"), Description: page.Text("body"), Link: page.Link, Language: page.Language,
	}
}

// dateOf is the day of a date ("2026-12-01", or a time of that day), "" when it is none.
func dateOf(value string) string {
	if len(value) < len(time.DateOnly) {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, value[:len(time.DateOnly)]); err != nil {
		return ""
	}
	return value[:len(time.DateOnly)]
}

// posted is what Jobwall answers for a posting.
type posted struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// note is what the page keeps of the posting.
func (p posted) note() *plugin.Note {
	return &plugin.Note{Text: notePosted, Link: p.URL, Data: map[string]string{"posting": p.ID}}
}

// jobwall is the API of Jobwall.
type jobwall struct {
	base string
	key  string
	http *http.Client
}

// errGone is the answer 404: the posting is not there (any more).
var errGone = errors.New("the posting is not on Jobwall")

// put posts the job offer: it updates the posting id where there is one still, else posts it anew (with
// Idempotency-Key key, where there is one).
func (j *jobwall) put(ctx context.Context, board, id string, job posting, key string) (posted, error) {
	postings := "/boards/" + url.PathEscape(board) + "/postings"
	if id != "" {
		got, err := j.call(ctx, http.MethodPut, postings+"/"+url.PathEscape(id), job, "")
		if !errors.Is(err, errGone) {
			return got, err
		}
	}
	return j.call(ctx, http.MethodPost, postings, job, key)
}

// remove takes the posting id down; one that is gone already is fine.
func (j *jobwall) remove(ctx context.Context, board, id string) error {
	_, err := j.call(ctx, http.MethodDelete,
		"/boards/"+url.PathEscape(board)+"/postings/"+url.PathEscape(id), nil, "")
	if errors.Is(err, errGone) {
		return nil
	}
	return err
}

// call asks the API: 429 and 5xx (and an error of the network) may go away, 404 is errGone, any other 4xx is
// permanent.
func (j *jobwall) call(ctx context.Context, method, at string, body any, key string) (posted, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return posted{}, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, j.base+at, reader)
	if err != nil {
		return posted{}, err
	}
	req.Header.Set("Authorization", "Bearer "+j.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := j.http.Do(req)
	if err != nil {
		return posted{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusNoContent:
		return posted{}, nil
	case http.StatusOK, http.StatusCreated:
		var got posted
		if err := json.Unmarshal(raw, &got); err != nil || got.ID == "" {
			return posted{}, fmt.Errorf("the API of Jobwall answered %s %s without a posting: %s", method, at, raw)
		}
		return got, nil
	case http.StatusNotFound:
		return posted{}, errGone
	}
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &answer)
	err = fmt.Errorf("the API of Jobwall answered %s %s with %d: %s", method, at, resp.StatusCode,
		cmp.Or(answer.Error, strings.TrimSpace(string(raw))))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		return posted{}, err // it may go away
	}
	return posted{}, plugin.Permanent(err)
}
