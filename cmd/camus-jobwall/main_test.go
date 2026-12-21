package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// fakeJobwall is the API of Jobwall as far as the plugin uses it: the postings of the boards, by their IDs.
type fakeJobwall struct {
	mu       sync.Mutex
	postings map[string]posting // board/id → posting
	keys     map[string]string  // Idempotency-Key → board/id
	asked    []string           // "METHOD path", in order
	next     int
	status   int // what it answers instead (0: as it should)
}

func (f *fakeJobwall) serve(t *testing.T) *jobwall {
	t.Helper()
	f.postings, f.keys = map[string]posting{}, map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /boards/{board}/postings", func(w http.ResponseWriter, r *http.Request) {
		var job posting
		_ = json.NewDecoder(r.Body).Decode(&job)
		if job.Title == "" {
			http.Error(w, `{"error":"a posting needs a title"}`, http.StatusBadRequest)
			return
		}
		board := r.PathValue("board")
		if at, ok := f.keys[r.Header.Get("Idempotency-Key")]; ok {
			f.answer(w, http.StatusCreated, at)
			return
		}
		f.next++
		at := fmt.Sprintf("%s/p%d", board, f.next)
		f.postings[at] = job
		if key := r.Header.Get("Idempotency-Key"); key != "" {
			f.keys[key] = at
		}
		f.answer(w, http.StatusCreated, at)
	})
	mux.HandleFunc("PUT /boards/{board}/postings/{id}", func(w http.ResponseWriter, r *http.Request) {
		at := r.PathValue("board") + "/" + r.PathValue("id")
		if _, ok := f.postings[at]; !ok {
			http.Error(w, `{"error":"no such posting"}`, http.StatusNotFound)
			return
		}
		var job posting
		_ = json.NewDecoder(r.Body).Decode(&job)
		f.postings[at] = job
		f.answer(w, http.StatusOK, at)
	})
	mux.HandleFunc("DELETE /boards/{board}/postings/{id}", func(w http.ResponseWriter, r *http.Request) {
		at := r.PathValue("board") + "/" + r.PathValue("id")
		if _, ok := f.postings[at]; !ok {
			http.Error(w, `{"error":"no such posting"}`, http.StatusNotFound)
			return
		}
		delete(f.postings, at)
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.Method+" "+r.URL.Path)
		switch {
		case r.Header.Get("Authorization") != "Bearer key":
			http.Error(w, `{"error":"who are you?"}`, http.StatusUnauthorized)
		case f.status != 0:
			http.Error(w, `{"error":"not now"}`, f.status)
		default:
			mux.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return &jobwall{base: server.URL, key: "key", http: server.Client()}
}

func (f *fakeJobwall) answer(w http.ResponseWriter, status int, at string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, id, _ := strings.Cut(at, "/")
	_ = json.NewEncoder(w).Encode(posted{ID: id, URL: "https://jobwall.example/postings/" + id})
}

func (f *fakeJobwall) seen() ([]string, map[string]posting) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]posting, len(f.postings))
	for at, job := range f.postings {
		out[at] = job
	}
	return slices.Clone(f.asked), out
}

func (f *fakeJobwall) fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

var demoSite = plugin.Site{
	Name: "demo", BaseURL: "https://www.example.org", Settings: map[string]string{"board": "lindenhain"},
}

func jobPage(note *plugin.Note) plugin.Page {
	return plugin.Page{
		URL: "/jobs/treasurer", Link: "https://www.example.org/jobs/treasurer", Type: "job", Title: "Treasurer",
		Language: "en", Live: true, Note: note,
		Fields: map[string]any{
			"location": "Clubhouse", "employment": "volunteer", "deadline": "2026-12-01",
			"apply_url": "ref:/contact", "teaser": "You keep an eye on the finances.", "body": "## What to expect\n",
		},
	}
}

// send hands the plugin an event of a page, as Camus does, and reads its answer.
func send(t *testing.T, handler http.Handler, eventType, id string, page plugin.Page) (int, plugin.EventReply) {
	t.Helper()
	data, err := json.Marshal(plugin.PageEvent{Release: "r2", Site: demoSite, Page: page})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(plugin.Event{SpecVersion: "1.0", ID: id, Type: eventType, Data: data})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, plugin.PathEvents, strings.NewReader(string(body))))
	var reply plugin.EventReply
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatalf("the reply: %v: %s", err, w.Body)
		}
	}
	return w.Code, reply
}

func quiet(plug *plugin.Plugin) *plugin.Plugin {
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	return plug
}

func TestJobOffersArePostedUpdatedAndTakenDown(t *testing.T) {
	api := &fakeJobwall{}
	handler := quiet(newPlugin(api.serve(t), []string{"job"})).Handler("")

	// it goes live: posted, and the page notes the posting
	code, reply := send(t, handler, plugin.EventPagePublished, "r2@t:demo:/jobs/treasurer", jobPage(nil))
	if code != http.StatusOK || reply.Note == nil || reply.Note.Data["posting"] != "p1" ||
		reply.Note.Link != "https://jobwall.example/postings/p1" || reply.Note.Text != notePosted {
		t.Fatalf("published: %d %+v", code, reply)
	}
	// the same event again (Camus delivers at least once): still one posting
	if code, again := send(t, handler, plugin.EventPagePublished, "r2@t:demo:/jobs/treasurer",
		jobPage(nil)); code != http.StatusOK || again.Note.Data["posting"] != "p1" {
		t.Fatalf("published again: %d %+v", code, again)
	}
	_, postings := api.seen()
	want := posting{
		Reference: "demo:/jobs/treasurer", Title: "Treasurer", Location: "Clubhouse", Employment: "volunteer",
		Deadline: "2026-12-01", Apply: "https://www.example.org/contact", Summary: "You keep an eye on the finances.",
		Description: "## What to expect\n", Link: "https://www.example.org/jobs/treasurer", Language: "en",
	}
	if len(postings) != 1 || postings["lindenhain/p1"] != want {
		t.Fatalf("postings: %+v", postings)
	}

	// it changes: the posting is updated
	changed := jobPage(reply.Note)
	changed.Title = "Treasurer (m/f/d)"
	if code, got := send(t, handler, plugin.EventPageChanged, "r3@t:demo:/jobs/treasurer",
		changed); code != http.StatusOK || got.Note.Data["posting"] != "p1" {
		t.Fatalf("changed: %d %+v", code, got)
	}
	// somebody deleted the posting on Jobwall: the next change posts it anew
	asked, _ := api.seen()
	if !slices.Contains(asked, "PUT /boards/lindenhain/postings/p1") {
		t.Fatalf("asked: %v", asked)
	}
	gone := jobPage(&plugin.Note{Text: notePosted, Data: map[string]string{"posting": "p9"}})
	code, reply = send(t, handler, plugin.EventPageChanged, "r4@t:demo:/jobs/treasurer", gone)
	if code != http.StatusOK || reply.Note.Data["posting"] != "p2" {
		t.Fatalf("changed, the posting gone: %d %+v", code, reply)
	}

	// it is withdrawn: taken down, and the note forgotten
	code, reply = send(t, handler, plugin.EventPageWithdrawn, "r5@t:demo:/jobs/treasurer", jobPage(reply.Note))
	if code != http.StatusOK || !reply.Forget {
		t.Fatalf("withdrawn: %d %+v", code, reply)
	}
	if _, postings := api.seen(); len(postings) != 1 || postings["lindenhain/p2"].Title != "" {
		t.Fatalf("postings after withdrawn: %+v", postings)
	}
	// withdrawn without a posting: nothing to take down
	if code, reply := send(t, handler, plugin.EventPageWithdrawn, "r6@t:demo:/jobs/other",
		jobPage(nil)); code != http.StatusOK || !reply.Forget {
		t.Fatalf("withdrawn without a note: %d %+v", code, reply)
	}

	// taken down by hand: a change leaves it down
	before, _ := api.seen()
	down := jobPage(&plugin.Note{Text: noteTakenDown, Data: map[string]string{"down": "true"}})
	if code, reply := send(t, handler, plugin.EventPageChanged, "r7@t:demo:/jobs/treasurer",
		down); code != http.StatusOK || reply.Note != nil || reply.Forget {
		t.Fatalf("changed while down: %d %+v", code, reply)
	}
	if after, _ := api.seen(); len(after) != len(before) {
		t.Fatalf("it asked Jobwall: %v", after[len(before):])
	}
}

func TestJobwallFailures(t *testing.T) {
	api := &fakeJobwall{}
	handler := quiet(newPlugin(api.serve(t), nil)).Handler("")
	noBoard := jobPage(nil)
	data, _ := json.Marshal(plugin.PageEvent{Site: plugin.Site{Name: "demo"}, Page: noBoard})
	body, _ := json.Marshal(plugin.Event{ID: "x", Type: plugin.EventPagePublished, Data: data})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, plugin.PathEvents, strings.NewReader(string(body))))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "no board") {
		t.Fatalf("without a board: %d %s", w.Code, w.Body)
	}
	untitled := jobPage(nil)
	untitled.Title = ""
	if code, _ := send(t, handler, plugin.EventPagePublished, "y", untitled); code != http.StatusUnprocessableEntity {
		t.Fatalf("a posting Jobwall refuses: %d", code)
	}
	for status, want := range map[int]int{
		http.StatusTooManyRequests: http.StatusServiceUnavailable, http.StatusBadGateway: http.StatusServiceUnavailable,
		http.StatusForbidden: http.StatusUnprocessableEntity,
	} {
		api.fail(status)
		if code, _ := send(t, handler, plugin.EventPagePublished, "z", jobPage(nil)); code != want {
			t.Errorf("Jobwall answers %d: the plugin %d, want %d", status, code, want)
		}
	}
}

func TestJobwallActions(t *testing.T) {
	api := &fakeJobwall{}
	handler := quiet(newPlugin(api.serve(t), []string{"job"})).Handler("")
	call := func(action string, page plugin.Page) (int, plugin.ActionResult) {
		body, _ := json.Marshal(plugin.ActionRequest{Action: action, Site: demoSite, Page: &page})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, plugin.PathActions+action,
			strings.NewReader(string(body))))
		var result plugin.ActionResult
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		return w.Code, result
	}
	draft := plugin.Page{URL: "/jobs/new", Type: "job", Title: "New"}
	if code, result := call("post", draft); code != http.StatusOK || result.Message != msgNotLive || result.Note != nil {
		t.Fatalf("post, not live: %d %+v", code, result)
	}
	code, result := call("post", jobPage(nil))
	if code != http.StatusOK || result.Message != msgPosted || result.Note.Data["posting"] != "p1" ||
		result.Link != "https://jobwall.example/postings/p1" {
		t.Fatalf("post: %d %+v", code, result)
	}
	code, result = call("take-down", jobPage(result.Note))
	if code != http.StatusOK || result.Message != msgTakenDown || result.Note.Data["down"] != "true" {
		t.Fatalf("take-down: %d %+v", code, result)
	}
	if _, postings := api.seen(); len(postings) != 0 {
		t.Fatalf("postings: %+v", postings)
	}
	if code, result := call("take-down", jobPage(result.Note)); code != http.StatusOK || result.Message != msgNotThere {
		t.Fatalf("take-down, not there: %d %+v", code, result)
	}
	// posting it now brings it back, though it was taken down
	if code, result := call("post", jobPage(result.Note)); code != http.StatusOK || result.Note.Data["posting"] != "p2" {
		t.Fatalf("post again: %d %+v", code, result)
	}
}

func TestJobwallManifest(t *testing.T) {
	if got := pageTypes(" job, vacancy ,,"); !slices.Equal(got, []string{"job", "vacancy"}) {
		t.Fatalf("page types: %v", got)
	}
	if got := pageTypes(""); !slices.Equal(got, []string{"job"}) {
		t.Fatalf("no page types: %v", got)
	}
	manifest := newManifest([]string{"vacancy"})
	if len(manifest.Events) != 3 || !slices.Equal(manifest.Events[0].PageTypes, []string{"vacancy"}) ||
		!slices.Equal(manifest.Actions[0].PageTypes, []string{"vacancy"}) {
		t.Fatalf("manifest: %+v", manifest)
	}
	texts := []string{
		manifest.Description, notePosted, noteTakenDown, msgPosted, msgNotLive, msgNotThere, msgTakenDown,
	}
	for _, field := range manifest.Settings {
		texts = append(texts, field.Label, field.Help)
	}
	for _, action := range manifest.Actions {
		texts = append(texts, action.Label, action.Description, action.Confirm)
	}
	for _, text := range texts {
		if text != "" && manifest.Translations["de"][text] == "" {
			t.Errorf("no German for %q", text)
		}
	}
	for _, day := range []struct{ in, want string }{
		{"2026-12-01", "2026-12-01"}, {"2026-12-01T00:00:00Z", "2026-12-01"}, {"soon", ""}, {"", ""},
	} {
		if got := dateOf(day.in); got != day.want {
			t.Errorf("dateOf(%q) = %q, want %q", day.in, got, day.want)
		}
	}
}
