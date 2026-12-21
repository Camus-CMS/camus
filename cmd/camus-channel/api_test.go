package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// fakePretix is a ticket shop that answers like pretix, as far as the example profile asks it: it clones an event,
// changes one and lists its quotas with their availability.
type fakePretix struct {
	t        *testing.T
	mu       sync.Mutex
	events   map[string]map[string]any
	quotas   map[string][]any
	requests []string
	down     bool
}

func newFakePretix(t *testing.T) (*fakePretix, *httptest.Server) {
	t.Helper()
	shop := &fakePretix{t: t, events: map[string]map[string]any{
		"concert-template": {"slug": "concert-template", "live": false},
	}, quotas: map[string][]any{
		"concert-template": {
			map[string]any{
				"name": "Seats", "available": true, "available_number": 12.0,
				"ignore_for_event_availability": false,
			},
			map[string]any{
				"name": "Guest list", "available": true, "available_number": nil,
				"ignore_for_event_availability": true,
			},
		},
	}}
	server := httptest.NewServer(shop)
	t.Cleanup(server.Close)
	return shop, server
}

func (s *fakePretix) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	answer := func(status int, value any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	if s.down {
		answer(http.StatusServiceUnavailable, map[string]any{"detail": "Maintenance"})
		return
	}
	if r.Header.Get("Authorization") != "Token t0ken" {
		answer(http.StatusUnauthorized, map[string]any{"detail": "Invalid token."})
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/organizers/kulturkreis/events/")
	if !ok {
		answer(http.StatusNotFound, map[string]any{"detail": "Not found."})
		return
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	event := s.events[parts[0]]
	if event == nil {
		answer(http.StatusNotFound, map[string]any{"detail": "Not found."})
		return
	}
	var body map[string]any
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				s.t.Errorf("a body that is no JSON: %s", raw)
			}
		}
	}
	switch {
	case r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "clone":
		slug, _ := body["slug"].(string)
		if s.events[slug] != nil {
			answer(http.StatusBadRequest, map[string]any{"slug": []string{"This slug has already been used."}})
			return
		}
		created := map[string]any{
			"slug": slug, "live": false,
			"public_url": "https://pretix.example/kulturkreis/" + slug + "/",
		}
		for key, value := range body {
			if key != "live" { // pretix makes no event live from its interface
				created[key] = value
			}
		}
		s.events[slug] = created
		s.quotas[slug] = s.quotas[parts[0]]
		answer(http.StatusCreated, created)
	case r.Method == http.MethodPatch && len(parts) == 1:
		for key, value := range body {
			event[key] = value
		}
		answer(http.StatusOK, event)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "quotas":
		if r.URL.Query().Get("with_availability") != "true" {
			s.t.Error("the quotas are asked for without their availability")
		}
		answer(http.StatusOK, map[string]any{"count": len(s.quotas[parts[0]]), "results": s.quotas[parts[0]]})
	default:
		answer(http.StatusMethodNotAllowed, map[string]any{"detail": "Method not allowed."})
	}
}

// last is the last request the shop heard, and how many it heard.
func (s *fakePretix) last() (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		return "", 0
	}
	return s.requests[len(s.requests)-1], len(s.requests)
}

// pretixConcert is the concert of the tests as the site of the example sends it to pretix.
func pretixConcert(note *plugin.Note) plugin.PageEvent {
	page := concert()
	page.Site.Settings = map[string]string{"organizer": "kulturkreis"}
	page.Page.Language = "de"
	page.Page.Channel = map[string]string{"template": "concert-template"}
	page.Page.Note = note
	return page
}

// The example of pretix against a shop that answers like pretix: an event becomes a copy of the template, its changes
// follow it, the address of its shop is proposed for the page, and the live servers ask how many tickets are left.
func TestTheExampleOfPretix(t *testing.T) {
	ctx := context.Background()
	shop, server := newFakePretix(t)
	profile, err := LoadProfile("examples/pretix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	profile.API.Base = server.URL + "/api/v1"
	if _, err := newPlugin(profile, func(string) string { return "" }); err == nil {
		t.Fatal("an api without its token starts")
	}
	served, err := newPlugin(profile, func(name string) string {
		return map[string]string{"PRETIX_TOKEN": "t0ken"}[name]
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := served.Manifest
	if manifest.Channel.Availability != functionAvailability || len(manifest.Functions) != 1 ||
		manifest.Functions[0].MaxAge != 60 || len(manifest.Settings) != 1 {
		t.Fatalf("the manifest: %+v, %+v", manifest.Channel, manifest.Functions)
	}

	// sent: a copy of the template, not on sale until somebody switches it live in pretix
	reply, err := served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, pretixConcert(nil))
	note := reply.Note
	if err != nil || note.State != plugin.StateTodo || !strings.Contains(note.Text, "not on sale yet") ||
		note.Link != "https://pretix.example/kulturkreis/events-spring/" || note.Data["id"] != "events-spring" {
		t.Fatalf("sent: %+v, %v", note, err)
	}
	if len(note.Proposals) != 1 || note.Proposals[0].Field != "ticket_url" ||
		note.Proposals[0].Value != "https://pretix.example/kulturkreis/events-spring/" {
		t.Fatalf("the proposals: %+v", note.Proposals)
	}
	if request, _ := shop.last(); request != "POST /api/v1/organizers/kulturkreis/events/concert-template/clone/" {
		t.Fatalf("the request: %s", request)
	}
	event := shop.events["events-spring"]
	if fmt.Sprint(event["name"]) != "map[de:Spring concert]" || event["date_from"] != "2026-05-09T20:00:00+02:00" ||
		event["date_to"] != "2026-05-09T22:30:00+02:00" || fmt.Sprint(event["location"]) != "map[de:Town hall]" {
		t.Fatalf("the event in the shop: %+v", event)
	}

	// changed, once it is live there: the event is changed, and the note done
	shop.events["events-spring"]["live"] = true
	page := pretixConcert(note)
	page.Page.Title = "Spring concert, moved"
	page.Page.JSONLD["startDate"] = "2026-05-16T19:30:00+02:00"
	delete(page.Page.JSONLD, "endDate")
	if reply, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, page); err != nil ||
		reply.Note.State != plugin.StateDone || reply.Note.Text != noteSent || reply.Note.Data["id"] != "events-spring" {
		t.Fatalf("changed: %+v, %v", reply.Note, err)
	}
	if request, _ := shop.last(); request != "PATCH /api/v1/organizers/kulturkreis/events/events-spring/" {
		t.Fatalf("the request: %s", request)
	}
	if event = shop.events["events-spring"]; event["date_from"] != "2026-05-16T19:30:00+02:00" ||
		event["date_to"] != nil || fmt.Sprint(event["name"]) != "map[de:Spring concert, moved]" {
		t.Fatalf("the changed event: %+v", event)
	}

	// a note that was lost: the copy is refused, since the event is there, and the note says why; what is there may
	// be the event of another page
	if reply, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, pretixConcert(nil)); err != nil ||
		reply.Note.State != plugin.StateRejected || !strings.Contains(reply.Note.Text, "already been used") {
		t.Fatalf("sent again without a note: %+v, %v", reply.Note, err)
	}
	if request, _ := shop.last(); !strings.HasPrefix(request, "POST ") {
		t.Fatalf("the request after the refused copy: %s", request)
	}

	// deleted in the shop: copied again
	delete(shop.events, "events-spring")
	if reply, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, pretixConcert(note)); err != nil ||
		reply.Note.State != plugin.StateTodo || shop.events["events-spring"] == nil {
		t.Fatalf("changed after it was deleted there: %+v, %v", reply.Note, err)
	}

	// the tickets left, as the live servers ask for them: by the address of the page, without a note
	ask := func() any {
		t.Helper()
		result, err := served.Functions[functionAvailability](ctx, plugin.FunctionRequest{
			Function: functionAvailability, Language: "de",
			Site: plugin.Site{Name: "demo", Settings: map[string]string{"organizer": "kulturkreis"}},
			Args: map[string]any{
				plugin.ArgURL: "/events/spring", plugin.ArgLink: "https://lindenhain.example/events/spring",
				plugin.ArgType: "event", plugin.ArgTitle: "Spring concert",
				plugin.ArgChannel: map[string]any{"template": "concert-template"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return result.Value
	}
	if got := ask(); got != (plugin.Availability{Left: 12}) {
		t.Fatalf("12 left, the guest list without a limit not counted: %+v", got)
	}
	if request, _ := shop.last(); request !=
		"GET /api/v1/organizers/kulturkreis/events/events-spring/quotas/?with_availability=true" {
		t.Fatalf("the request: %s", request)
	}
	shop.quotas["events-spring"] = []any{map[string]any{
		"available": true, "available_number": 140.0,
		"ignore_for_event_availability": false,
	}}
	if got := ask(); got != nil {
		t.Fatalf("many left tells nothing: %+v", got)
	}
	shop.quotas["events-spring"] = []any{map[string]any{
		"available": true, "available_number": nil,
		"ignore_for_event_availability": false,
	}}
	if got := ask(); got != nil {
		t.Fatalf("no limit tells nothing: %+v", got)
	}
	shop.quotas["events-spring"] = []any{
		map[string]any{"available": false, "available_number": 0.0, "ignore_for_event_availability": false},
		map[string]any{"available": true, "available_number": 5.0, "ignore_for_event_availability": true},
	}
	if got := ask(); got != (plugin.Availability{SoldOut: true}) {
		t.Fatalf("sold out: %+v", got)
	}
	delete(shop.events, "events-spring")
	if got := ask(); got != nil {
		t.Fatalf("an event that is not in the shop: %+v", got)
	}
	shop.down = true
	if _, err := served.Functions[functionAvailability](ctx, plugin.FunctionRequest{
		Site: plugin.Site{Settings: map[string]string{"organizer": "kulturkreis"}},
		Args: map[string]any{plugin.ArgURL: "/events/spring"},
	}); err == nil {
		t.Fatal("a shop that is down answers")
	}
	if _, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, pretixConcert(note)); err == nil ||
		plugin.IsPermanent(err) {
		t.Fatalf("a shop that is down: %v", err)
	}
	shop.down = false

	// withdrawn: offline in the shop, the note goes
	shop.events["events-spring"] = map[string]any{"slug": "events-spring", "live": true, "is_public": true}
	if reply, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn}, pretixConcert(note)); err != nil ||
		!reply.Forget || shop.events["events-spring"]["live"] != false {
		t.Fatalf("withdrawn: %+v, %v, %+v", reply, err, shop.events["events-spring"])
	}
	// one that is no longer in the shop is gone already
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn},
		pretixConcert(&plugin.Note{Data: map[string]string{"id": "elsewhere"}})); !reply.Forget {
		t.Fatalf("withdrawn, not in the shop: %+v", reply)
	}
}

// What the editors enter never sends a request elsewhere: an address made of it that leaves the base fails, and a
// template that cannot be made fails the note; a wrong token fails it as well.
func TestAnAPIStaysAtItsAddress(t *testing.T) {
	ctx := context.Background()
	shop, server := newFakePretix(t)
	profile, err := LoadProfile("examples/pretix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	profile.API.Base = server.URL + "/api/v1"
	served, err := newPlugin(profile, func(string) string { return "t0ken" })
	if err != nil {
		t.Fatal(err)
	}
	page := pretixConcert(nil)
	page.Page.Channel["template"] = "../../../other"
	reply, err := served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, page)
	if err != nil || reply.Note.State != plugin.StateFailed {
		t.Fatalf("a template that leaves the base: %+v, %v", reply.Note, err)
	}
	if _, heard := shop.last(); heard != 0 {
		t.Fatal("the request was sent")
	}
	channel := &apiChannel{api: profile.API}
	channel.base, _ = channel.base.Parse(server.URL + "/api/v1")
	for _, address := range []string{"https://elsewhere.example/api/v1/x", "/a/../../x", "//elsewhere.example/x"} {
		if _, err := channel.address(address); err == nil {
			t.Errorf("%s is taken", address)
		}
	}
	if got, err := channel.address("/events/?page=2"); err != nil || got != server.URL+"/api/v1/events/?page=2" {
		t.Errorf("a path below the base: %s, %v", got, err)
	}

	// a token the shop does not know
	served, _ = newPlugin(profile, func(string) string { return "wrong" })
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, pretixConcert(nil)); reply.Note.State !=
		plugin.StateFailed || reply.Note.Text != "Invalid token." {
		t.Fatalf("a wrong token: %+v", reply.Note)
	}

	// a profile with a body that is no JSON
	broken := mustProfile(t, "kind: api\ntitle: X\napi:\n  base: "+server.URL+"\n  create: {url: /x, body: '{{.Page.Title}}'}\n")
	served, _ = newPlugin(broken, func(string) string { return "" })
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, concert()); reply.Note.State !=
		plugin.StateFailed || !strings.Contains(reply.Note.Text, "no JSON") {
		t.Fatalf("a body that is no JSON: %+v", reply.Note)
	}
}

// The functions of the templates of an api.
func TestTheFunctionsOfAnAPI(t *testing.T) {
	if got, _ := asJSON(`a "b"`); got != `"a \"b\""` {
		t.Errorf("json: %s", got)
	}
	if got, _ := asJSON(nil); got != "null" {
		t.Errorf("json of nothing: %s", got)
	}
	for _, tc := range []struct {
		n    int
		in   string
		want string
	}{
		{50, "/program/2026/Jazz in the Park!", "program-2026-jazz-in-the-park"},
		{50, "Größe & Übermut", "groesse-uebermut"},
		{20, "/a-very-long-address/of-a-page/far-below", "a-very-long-a-" + slugOf(0, "")},
	} {
		got := slugOf(tc.n, tc.in)
		if tc.n == 20 {
			if len(got) != 20 || !strings.HasPrefix(got, "a-very-long-a") || got == slugOf(20, tc.in+"x") {
				t.Errorf("slug of a long name: %q", got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("slug %q: %q", tc.in, got)
		}
	}
	quotas := []any{
		map[string]any{"available": false, "n": 0.0, "skip": false},
		map[string]any{"available": true, "n": 3.0, "skip": false},
		map[string]any{"available": true, "n": nil, "skip": true},
	}
	if got := total(pluck("n", where("skip", false, quotas))); got != "3" {
		t.Errorf("total: %q", got)
	}
	if got := total(pluck("n", quotas)); got != "" {
		t.Errorf("total with one without a number: %q", got)
	}
	if !anyOf(pluck("available", quotas)) || anyOf(pluck("available", quotas[:1])) || anyOf([]any{}) {
		t.Error("any")
	}
	for name, text := range map[string]string{
		"no api":         "kind: api\ntitle: X\n",
		"no base":        "kind: api\ntitle: X\napi: {create: {url: /x}}\n",
		"no create":      "kind: api\ntitle: X\napi: {base: 'https://x.example'}\n",
		"api of a feed":  "kind: feed\ntitle: X\napi: {base: 'https://x.example', create: {url: /x}}\n",
		"bad template":   "kind: api\ntitle: X\napi: {base: 'https://x.example', create: {url: '{{.ID'}}\n",
		"bad proposal":   "kind: api\ntitle: X\napi: {base: 'https://x.example', create: {url: /x}, propose: [{field: Ticket, value: x}]}\n",
		"no avail url":   "kind: api\ntitle: X\napi: {base: 'https://x.example', create: {url: /x}, availability: {left: x}}\n",
		"no avail value": "kind: api\ntitle: X\napi: {base: 'https://x.example', create: {url: /x}, availability: {url: /y}}\n",
	} {
		if _, err := ParseProfile([]byte(text)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// A page acts at the place only on what it put there itself: another page whose ID follows from it in the same way
// (/events-spring beside /events/spring) has its copy refused, and neither changes nor withdraws the event of the
// first.
func TestAPageLeavesTheEventOfAnotherAlone(t *testing.T) {
	ctx := context.Background()
	shop, server := newFakePretix(t)
	profile, err := LoadProfile("examples/pretix.yaml")
	if err != nil {
		t.Fatal(err)
	}
	profile.API.Base = server.URL + "/api/v1"
	served, err := newPlugin(profile, func(name string) string {
		return map[string]string{"PRETIX_TOKEN": "t0ken"}[name]
	})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, pretixConcert(nil))
	if err != nil || reply.Note.Data["id"] != "events-spring" {
		t.Fatalf("sent: %+v, %v", reply.Note, err)
	}
	other := pretixConcert(nil)
	other.Page.URL, other.Page.Title = "/events-spring", "Something else"
	_, before := shop.last()
	reply, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished}, other)
	if err != nil {
		t.Fatal(err)
	}
	if name := fmt.Sprint(shop.events["events-spring"]["name"]); name != "map[de:Spring concert]" {
		t.Errorf("the other page changed the event: %s (%+v)", name, reply.Note)
	}
	if reply.Note == nil || reply.Note.Data["id"] == "events-spring" {
		t.Errorf("the note of the other page: %+v", reply.Note)
	}
	if _, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn}, other); err != nil {
		t.Fatal(err)
	}
	shop.mu.Lock()
	defer shop.mu.Unlock()
	for _, request := range shop.requests[before:] {
		if strings.HasPrefix(request, "PATCH ") || strings.HasPrefix(request, "DELETE ") {
			t.Errorf("the other page asked for %s", request)
		}
	}
}
