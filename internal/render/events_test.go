package render

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02T15:04", s, berlin)
	if err != nil {
		panic(err)
	}
	return t
}

func ev(title, start, end string) []byte {
	s := fmt.Sprintf("type: event\ntitle: %s\nfields:\n  start: %q\n", title, start)
	if end != "" {
		s += fmt.Sprintf("  end: %q\n", end)
	}
	return []byte(s)
}

func testEnv(t *testing.T, files map[string][]byte, now time.Time, page int) *Env {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	e := &Env{
		Ctx: context.Background(), Source: resource.NewMem(files), Site: reg.Sites()[0],
		vol: &volatility{}, viewer: &viewerState{}, search: &searchState{},
	}
	e.SetRequest(now, "/events", page)
	return e
}

func titles(p *EventPage) string {
	var out []string
	for _, e := range p.Items {
		out = append(out, e.Model.Title)
	}
	return strings.Join(out, ",")
}

var eventFiles = map[string][]byte{
	"/sites/demo/events/index.yaml":        []byte("type: event-list\ntitle: Overview\n"),
	"/sites/demo/events/2026/concert.yaml": ev("Concert", "2026-11-07T20:00", "2026-11-07T23:00"),
	"/sites/demo/events/festival.yaml":     ev("Festival", "2026-10-10T10:00", "2026-10-10T18:00"),
	"/sites/demo/events/reading.yaml":      ev("Reading", "2026-12-01T19:30", ""),
	"/sites/demo/events/open-day.yaml":     ev("Open Day", "2026-10-10", ""),
	"/sites/demo/events/old-b.yaml":        ev("Beta", "2026-06-01T20:00", ""),
	"/sites/demo/events/old-a.yaml":        ev("Alpha", "2026-06-01T20:00", ""), // the same start: the title decides
	"/sites/demo/events/old-c.yaml":        ev("Gamma", "2026-05-01T20:00", "2026-05-02T02:00"),
	"/sites/demo/events/folder/index.yaml": ev("Folder event", "2026-12-24T18:00", ""),
	"/sites/demo/events/broken.yaml":       ev("Broken", "soon", ""),
	"/sites/demo/events/article.yaml":      []byte("type: article\ntitle: No event\nfields:\n  start: \"2026-11-01T10:00\"\n"),
	"/sites/demo/events/_draft/x.yaml":     ev("Hidden", "2026-11-02T10:00", ""),
	"/sites/demo/events/invalid.yaml":      []byte("type: event\ntitle: [unclosed\n"),
}

func TestEventsUpcomingAndArchive(t *testing.T) {
	now := at("2026-10-10T12:00")
	up, err := testEnv(t, eventFiles, now, 1).Events(map[string]any{"source": "/events", "phase": "upcoming", "per_page": 50})
	if err != nil {
		t.Fatal(err)
	}
	// Running events (day, festival) count as "upcoming"; ascending by start.
	if got := titles(up); got != "Open Day,Festival,Concert,Reading,Folder event" || up.Total != 5 {
		t.Errorf("upcoming: %s (%d)", got, up.Total)
	}
	if up.Skipped != 1 {
		t.Errorf("an event without a valid start is skipped and counted: %d", up.Skipped)
	}
	states := []string{}
	for _, e := range up.Items {
		states = append(states, e.State)
	}
	if strings.Join(states, ",") != "running,running,upcoming,upcoming,upcoming" {
		t.Errorf("states: %v", states)
	}
	past, _ := testEnv(t, eventFiles, now, 1).Events(map[string]any{"source": "/events", "phase": "past", "per_page": 50})
	// The archive descending by start; with an equal start by title.
	if got := titles(past); got != "Alpha,Beta,Gamma" || past.Total != 3 {
		t.Errorf("archive: %s", got)
	}
	all, _ := testEnv(t, eventFiles, now, 1).Events(map[string]any{"source": "/events", "phase": "all", "per_page": 50})
	if all.Total != 8 {
		t.Errorf("all: %d", all.Total)
	}
	// Type and folder: only "event", not the article, not hidden ones, not the overview page.
	for _, p := range []*EventPage{up, past, all} {
		for _, e := range p.Items {
			if e.Model.Type != "event" || e.Model.Title == "Hidden" || e.Model.Title == "Overview" || e.Model.Title == "No event" {
				t.Errorf("must not appear: %s", e.Model.Title)
			}
		}
	}
	if _, err := testEnv(t, eventFiles, now, 1).Events(map[string]any{"phase": "soon"}); err == nil {
		t.Error("an unknown phase is an error, not an empty list")
	}
	if p, err := testEnv(t, eventFiles, now, 1).Events(map[string]any{"source": "/missing"}); err != nil || p.Total != 0 || p.Pages != 1 {
		t.Errorf("a missing folder is an empty list: %+v %v", p, err)
	}
}

func TestEventsBoundaryIsExactlyTheEnd(t *testing.T) {
	cases := map[string]struct {
		now  string
		want string // expected state of "Festival" (10:00–18:00)
	}{
		"before":     {"2026-10-10T09:59", "upcoming"},
		"at start":   {"2026-10-10T10:00", "running"},
		"inside":     {"2026-10-10T17:59", "running"},
		"at the end": {"2026-10-10T18:00", "running"}, // the end is inclusive
		"after":      {"2026-10-10T18:01", "past"},
	}
	for name, tc := range cases {
		env := testEnv(t, eventFiles, at(tc.now), 1)
		p, _ := env.Events(map[string]any{"source": "/events", "phase": "all", "per_page": 50})
		for _, it := range p.Items {
			if it.Model.Title == "Festival" && it.State != tc.want {
				t.Errorf("%s: %s, want %s", name, it.State, tc.want)
			}
		}
	}
}

func TestEventsPaging(t *testing.T) {
	now := at("2026-10-10T12:00")
	page := func(n int) *EventPage {
		p, err := testEnv(t, eventFiles, now, n).Events(map[string]any{"source": "/events", "phase": "upcoming", "per_page": 2})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p1, p2, p3 := page(1), page(2), page(3)
	if titles(p1) != "Open Day,Festival" || p1.Pages != 3 || p1.HasPrev || !p1.HasNext || p1.Next != 2 || p1.Prev != 0 {
		t.Errorf("page 1: %s %+v", titles(p1), p1)
	}
	if titles(p2) != "Concert,Reading" || !p2.HasPrev || !p2.HasNext || p2.Prev != 1 || p2.Next != 3 {
		t.Errorf("page 2: %s %+v", titles(p2), p2)
	}
	if titles(p3) != "Folder event" || p3.HasNext || !p3.HasPrev {
		t.Errorf("page 3: %s %+v", titles(p3), p3)
	}
	// Invalid page numbers are clamped, not rejected.
	if p := page(99); p.Page != 3 || titles(p) != "Folder event" {
		t.Errorf("beyond the end → last page: %+v", p)
	}
	if p := page(-4); p.Page != 1 {
		t.Errorf("below 1 → first page: %+v", p)
	}
	// An explicit option overrides the page number of the request (embedded lists: always page 1).
	if p, _ := testEnv(t, eventFiles, now, 3).Events(map[string]any{"source": "/events", "per_page": 2, "page": 1}); p.Page != 1 {
		t.Errorf("explicit page option: %+v", p)
	}
	if p, _ := testEnv(t, eventFiles, now, 1).Events(map[string]any{"source": "/events", "per_page": 5000}); p.PerPage != 100 {
		t.Errorf("per_page is capped: %d", p.PerPage)
	}
}

// The result may only be cached until the next change of state: not longer (wrong), not shorter (wasteful).
func TestEventsValidUntil(t *testing.T) {
	now := at("2026-10-10T12:00")
	for _, phase := range []string{"upcoming", "past", "all"} {
		env := testEnv(t, eventFiles, now, 1)
		if _, err := env.Events(map[string]any{"source": "/events", "phase": phase}); err != nil {
			t.Fatal(err)
		}
		// The festival ends at 18:00, nothing changes before. That also holds for the archive (the festival moves in).
		if got := env.ValidUntil(); !got.Equal(at("2026-10-10T18:00")) {
			t.Errorf("%s: valid until %v, want 18:00", phase, got)
		}
	}
	// If everything lies in the past the page is timeless: valid without limit.
	env := testEnv(t, eventFiles, at("2027-06-01T00:00"), 1)
	if _, err := env.Events(map[string]any{"source": "/events", "phase": "past"}); err != nil {
		t.Fatal(err)
	}
	if got := env.ValidUntil(); !got.IsZero() {
		t.Errorf("a page of only past events never changes: %v", got)
	}
	// The next event lies in the future: valid until its start (then it becomes "running").
	env = testEnv(t, eventFiles, at("2026-10-10T19:00"), 1)
	_, _ = env.Events(map[string]any{"source": "/events"})
	if got := env.ValidUntil(); !got.Equal(at("2026-10-10T23:59").Add(59*time.Second + 999999999*time.Nanosecond)) {
		t.Errorf("only the all-day event is left running; its end bounds the page: %v", got)
	}
	// Embedded views share the validity with the whole page.
	env = testEnv(t, eventFiles, now, 1)
	child := env.child()
	_, _ = child.Events(map[string]any{"source": "/events"})
	if env.ValidUntil().IsZero() {
		t.Error("an embedded list makes the whole page time-dependent")
	}
}

func TestEventStateAndNow(t *testing.T) {
	now := at("2026-10-10T12:00")
	state := func(start, end string) string {
		env := testEnv(t, nil, now, 1)
		var f string
		if end != "" {
			f = "  end: \"" + end + "\"\n"
		}
		m, err := parseModel("type: event\ntitle: X\nfields:\n  start: \"" + start + "\"\n" + f)
		if err != nil {
			t.Fatal(err)
		}
		return env.EventState(m)
	}
	for name, tc := range map[string]struct{ start, end, want string }{
		"future":        {"2026-11-01T10:00", "", "upcoming"},
		"running":       {"2026-10-10T10:00", "2026-10-10T18:00", "running"},
		"today, no end": {"2026-10-10T08:00", "", "running"}, // without an end until the end of the day
		"past":          {"2026-10-09T20:00", "", "past"},
		"invalid":       {"soon", "", ""},
	} {
		if got := state(tc.start, tc.end); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	env := testEnv(t, nil, now, 1)
	if env.ValidUntil().IsZero() == false {
		t.Error("nothing time-dependent has been used yet")
	}
	// Now() makes the page time-dependent: valid at most until the next full minute.
	_ = env.Now()
	if got := env.ValidUntil(); !got.Equal(at("2026-10-10T12:01")) {
		t.Errorf("Now() limits validity to the next minute: %v", got)
	}
	if env.EventState("no model") != "" || env.EventState(nil) != "" {
		t.Error("not a model: no state")
	}
}

// The formats of a German site; TestTextsAndDatesFollowTheLanguageOfThePage holds the English ones.
func TestFormattingAndWhen(t *testing.T) {
	env := testEnv(t, nil, at("2026-10-10T12:00"), 1)
	env.Site.Languages = []string{"de"}
	for layout, want := range map[string]string{
		"full": "Sa., 24. Oktober 2026", "long": "24. Oktober 2026", "short": "24.10.2026", "weekday": "Sa.", "day": "24", "month": "Okt.",
		"monthlong": "Oktober", "year": "2026", "time": "20:00", "iso": "2026-10-24T20:00:00+02:00", "dateiso": "2026-10-24",
	} {
		if got := env.Fmt(layout, "2026-10-24T20:00"); got != want {
			t.Errorf("Fmt(%s) = %q, want %q", layout, got, want)
		}
	}
	if got := env.Fmt("time", "2026-10-24"); got != "" {
		t.Errorf("a date-only value has no time of day: %q", got)
	}
	if got := env.Fmt("iso", "2026-10-24"); got != "2026-10-24" {
		t.Errorf("date-only ISO: %q", got)
	}
	if got := env.Fmt("long", "no date"); got != "no date" {
		t.Errorf("an invalid value comes back unchanged: %q", got)
	}
	for _, tc := range []struct{ start, end, want string }{
		{"2026-10-24T20:00", "2026-10-24T23:00", "Sa., 24. Oktober 2026, 20:00–23:00 Uhr"},
		{"2026-10-24T20:00", "", "Sa., 24. Oktober 2026, 20:00 Uhr"},
		{"2026-10-24T20:00", "2026-10-24T20:00", "Sa., 24. Oktober 2026, 20:00 Uhr"},
		{"2026-10-24T22:00", "2026-10-25T02:00", "Sa., 24. Oktober 2026, 22:00 Uhr bis So., 25. Oktober 2026, 02:00 Uhr"},
		{"2026-10-24", "", "Sa., 24. Oktober 2026"},
		{"2026-10-24", "2026-10-26", "Sa., 24. Oktober 2026 – Mo., 26. Oktober 2026"},
		{"2026-10-24T20:00", "2026-10-26", "Sa., 24. Oktober 2026, 20:00 Uhr bis Mo., 26. Oktober 2026"},
		{"2026-10-24T20:00", "2026-10-24", "Sa., 24. Oktober 2026, 20:00 Uhr"},
		{"broken", "", "broken"},
	} {
		if got := env.When(tc.start, tc.end); got != tc.want {
			t.Errorf("When(%q, %q) = %q, want %q", tc.start, tc.end, got, tc.want)
		}
	}
	// The time zone of the site decides how a point in time with an offset is displayed.
	if got := env.Fmt("time", "2026-10-24T18:00:00Z"); got != "20:00" {
		t.Errorf("18:00 UTC is 20:00 in Berlin: %q", got)
	}
}

func TestPageURL(t *testing.T) {
	env := testEnv(t, nil, time.Now(), 1)
	env.Path = "/events/archive"
	if env.PageURL(1) != "/events/archive" || env.PageURL(3) != "/events/archive?page=3" {
		t.Errorf("%q %q", env.PageURL(1), env.PageURL(3))
	}
	env.linkQuery = "release=R1" // audit mode: the release stays in every link
	if env.PageURL(1) != "/events/archive?release=R1" || env.PageURL(2) != "/events/archive?release=R1&page=2" {
		t.Errorf("%q %q", env.PageURL(1), env.PageURL(2))
	}
	env.page = 0
	if env.Page() != 1 {
		t.Error("the page number is at least 1")
	}
}

func parseModel(y string) (*model.Model, error) { return model.Parse("/sites/demo/x.yaml", []byte(y)) }
