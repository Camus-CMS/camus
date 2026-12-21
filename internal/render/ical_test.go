package render

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func icsEnv(t *testing.T, base string, files map[string][]byte, now time.Time) *Env {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", BaseURL: base, Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	e := &Env{Ctx: context.Background(), Source: resource.NewMem(files), Site: reg.Sites()[0], vol: &volatility{}, viewer: &viewerState{}, r: New(nil, nil, nil)}
	e.SetRequest(now, "/events", 1)
	return e
}

// unfold turns the calendar into logical lines and checks the format on the side (CRLF, at most 75 octets).
func unfold(t *testing.T, b []byte) []string {
	t.Helper()
	s := string(b)
	if !strings.HasSuffix(s, "\r\n") || strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\r") {
		t.Fatalf("every line must end with CRLF and nothing else may contain a line break: %q", s)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(s, "\r\n"), "\r\n") {
		if len(line) > 75 {
			t.Errorf("line longer than 75 octets (%d): %q", len(line), line)
		}
		if strings.HasPrefix(line, " ") && len(out) > 0 {
			out[len(out)-1] += line[1:]
			continue
		}
		out = append(out, line)
	}
	depth := map[string]int{}
	for _, l := range out {
		if n, ok := strings.CutPrefix(l, "BEGIN:"); ok {
			depth[n]++
		}
		if n, ok := strings.CutPrefix(l, "END:"); ok {
			depth[n]--
		}
	}
	for k, v := range depth {
		if v != 0 {
			t.Errorf("unbalanced %s", k)
		}
	}
	return out
}

func has(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

func TestICalSingleEvent(t *testing.T) {
	now := at("2026-10-10T12:00")
	files := map[string][]byte{
		"/sites/demo/events/k.yaml": []byte("type: event\ntitle: \"Jazz, Blues; Soul\"\nfields:\n  start: \"2026-11-07T20:00\"\n  end: \"2026-11-07T23:00\"\n  location: Vaulted Cellar\n  address: Cellar Lane 3\n  teaser: \"Line one\\nLine two with \\\\ backslash\"\n"),
	}
	env := icsEnv(t, "https://example.org", files, now)
	m, _ := parseModel(string(files["/sites/demo/events/k.yaml"]))
	m.Path = "/sites/demo/events/k.yaml"
	out, err := ICalHandler{}.Handle(env, "ics", m)
	if err != nil || out.Status != 200 || out.ContentType != "text/calendar; charset=utf-8" || out.Headers["Content-Disposition"] != `inline; filename="k.ics"` {
		t.Fatalf("%+v %v", out, err)
	}
	lines := unfold(t, out.Body)
	for _, want := range []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "X-WR-TIMEZONE:Europe/Berlin",
		"DTSTART:20261107T190000Z", // 20:00 Berlin in November (+01:00) is 19:00 UTC
		"DTEND:20261107T220000Z",
		`SUMMARY:Jazz\, Blues\; Soul`, // comma and semicolon are escaped
		`LOCATION:Vaulted Cellar\, Cellar Lane 3`,
		`DESCRIPTION:Line one\nLine two with \\ backslash`,
		"URL:https://example.org/events/k",
		"DTSTAMP:20261107T190000Z", "END:VEVENT", "END:VCALENDAR",
	} {
		if !has(lines, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(lines, "\n"))
		}
	}
	// Summer time: the same time of day in July is 18:00 UTC.
	files2 := map[string][]byte{"/sites/demo/events/s.yaml": []byte("type: event\ntitle: Summer\nfields:\n  start: \"2026-07-04T20:00\"\n")}
	m2, _ := parseModel(string(files2["/sites/demo/events/s.yaml"]))
	m2.Path = "/sites/demo/events/s.yaml"
	out2, _ := ICalHandler{}.Handle(icsEnv(t, "", files2, now), "ics", m2)
	l2 := unfold(t, out2.Body)
	if !has(l2, "DTSTART:20260704T180000Z") {
		t.Errorf("summer time: %v", l2)
	}
	for _, l := range l2 {
		if strings.HasPrefix(l, "DTEND") || strings.HasPrefix(l, "URL:") || strings.HasPrefix(l, "LOCATION") {
			t.Errorf("no explicit end, no base_url, no location: nothing is invented (%s)", l)
		}
	}
}

func TestICalAllDayAndStableIdentity(t *testing.T) {
	now := at("2026-10-10T12:00")
	build := func(title, start, end string) []string {
		y := "type: event\ntitle: " + title + "\nfields:\n  start: \"" + start + "\"\n"
		if end != "" {
			y += "  end: \"" + end + "\"\n"
		}
		m, _ := parseModel(y)
		m.Path = "/sites/demo/events/x.yaml"
		out, _ := ICalHandler{}.Handle(icsEnv(t, "", map[string][]byte{}, now), "ics", m)
		return unfold(t, out.Body)
	}
	// all day: DTEND is exclusive (the day after the last day)
	one := build("Day", "2026-12-12", "")
	multi := build("Two days", "2026-12-12", "2026-12-13")
	if !has(one, "DTSTART;VALUE=DATE:20261212") || !has(one, "DTEND;VALUE=DATE:20261213") {
		t.Errorf("one all-day event: %v", one)
	}
	if !has(multi, "DTSTART;VALUE=DATE:20261212") || !has(multi, "DTEND;VALUE=DATE:20261214") {
		t.Errorf("two all-day days end on the 14th (exclusive): %v", multi)
	}
	// The UID depends on the path, not on the title: a rename does not make a new appointment in the calendar.
	uid := func(l []string) string {
		for _, x := range l {
			if strings.HasPrefix(x, "UID:") {
				return x
			}
		}
		return ""
	}
	if uid(build("Old", "2026-12-12", "")) != uid(build("New", "2026-12-12", "")) || uid(one) == "" || !strings.HasSuffix(uid(one), "@camus") {
		t.Errorf("stable UID: %s", uid(one))
	}
	// The response is deterministic (same content, same bytes): important for the ETag and the cache.
	first, second := strings.Join(build("A", "2026-12-12", ""), "|"), strings.Join(build("A", "2026-12-12", ""), "|")
	if first != second {
		t.Error("two renders of the same content must be identical")
	}
}

func TestICalFeedAndFolding(t *testing.T) {
	now := at("2026-10-10T12:00")
	long := strings.Repeat("Äußerst lange Beschreibung mit Umlauten und Zeichen € 日本語 ", 6)
	files := map[string][]byte{
		"/sites/demo/events/index.yaml":  []byte("type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n"),
		"/sites/demo/events/a.yaml":      ev("Second", "2026-12-01T19:00", ""),
		"/sites/demo/events/b.yaml":      ev("First", "2026-11-01T19:00", ""),
		"/sites/demo/events/c.yaml":      []byte("type: event\ntitle: Long\nfields:\n  start: \"2026-12-24T18:00\"\n  teaser: \"" + long + "\"\n"),
		"/sites/demo/events/past.yaml":   ev("Past", "2026-01-01T19:00", ""),
		"/sites/demo/events/broken.yaml": ev("Broken", "soon", ""),
	}
	env := icsEnv(t, "", files, now)
	pageModel, _ := parseModel(string(files["/sites/demo/events/index.yaml"]))
	pageModel.Path = "/sites/demo/events/index.yaml"
	out, err := ICalHandler{}.Handle(env, "ics", pageModel)
	if err != nil {
		t.Fatal(err)
	}
	lines := unfold(t, out.Body) // checks line length and CRLF at the same time
	var summaries []string
	for _, x := range lines {
		if s, ok := strings.CutPrefix(x, "SUMMARY:"); ok {
			summaries = append(summaries, s)
		}
	}
	if strings.Join(summaries, ",") != "First,Second,Long" {
		t.Errorf("feed: only upcoming, ascending, valid ones: %v", summaries)
	}
	if !has(lines, "X-WR-CALNAME:Events") {
		t.Error("calendar name")
	}
	found := false
	for _, x := range lines {
		if strings.HasPrefix(x, "DESCRIPTION:Äußerst lange") {
			found = strings.HasSuffix(x, "日本語") // unfolds completely again and without broken characters
		}
	}
	if !found {
		t.Error("a long line is folded without breaking multi-byte characters and unfolds to the original")
	}
	// The archive is a feed of its own.
	files["/sites/demo/events/archive.yaml"] = []byte("type: event-list\ntitle: Archive\nfields:\n  phase: past\n")
	env = icsEnv(t, "", files, now)
	ma, _ := parseModel(string(files["/sites/demo/events/archive.yaml"]))
	ma.Path = "/sites/demo/events/archive.yaml"
	out, _ = ICalHandler{}.Handle(env, "ics", ma)
	if s := string(out.Body); !strings.Contains(s, "SUMMARY:Past") || strings.Contains(s, "SUMMARY:First") {
		t.Errorf("archive feed: %s", s)
	}
	// The feed depends on the time of day: it expires at the next change of state.
	if env.ValidUntil().IsZero() {
		t.Error("a feed of upcoming/past events is time dependent")
	}
	// An event without a valid start has no calendar entry.
	bad, _ := parseModel(string(files["/sites/demo/events/broken.yaml"]))
	bad.Path = "/sites/demo/events/broken.yaml"
	if out, _ := (ICalHandler{}).Handle(env, "ics", bad); out.Status != 404 {
		t.Errorf("invalid start: %d", out.Status)
	}
	article, _ := parseModel("type: article\ntitle: A\n")
	if (ICalHandler{}).Match(env, "ics", article) || !(ICalHandler{}).Match(env, "ics", pageModel) || (ICalHandler{}).Match(env, "full", pageModel) {
		t.Error("ICalHandler matches only events/events in the ics view")
	}
}

func TestEventLD(t *testing.T) {
	now := at("2026-10-10T12:00")
	decode := func(js any) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(js.(interface{ String() string }).String()), &m); err != nil {
			t.Fatalf("not valid JSON: %v\n%s", err, js)
		}
		return m
	}
	pageModel, _ := parseModel("type: event\ntitle: \"Jazz </script><b>x</b> & Co\"\nfields:\n  start: \"2026-11-07T20:00\"\n  end: \"2026-11-07T23:00\"\n  location: Cellar\n  address: Lane 3\n  teaser: Short\n  image: ref:/media/a.jpg\n")
	pageModel.Path = "/sites/demo/events/k.yaml"
	env := icsEnv(t, "https://example.org", map[string][]byte{"/sites/demo/media/a.jpg": []byte("x")}, now)
	raw := env.EventLD(pageModel)
	if strings.Contains(string(raw), "</script>") || strings.Contains(string(raw), "<b>") {
		t.Errorf("the JSON must be safe inside <script>: %s", raw)
	}
	ld := decode(stringer(raw))
	if ld["@type"] != "Event" || ld["name"] != "Jazz </script><b>x</b> & Co" || ld["startDate"] != "2026-11-07T20:00:00+01:00" || ld["endDate"] != "2026-11-07T23:00:00+01:00" ||
		ld["url"] != "https://example.org/events/k" || ld["description"] != "Short" || ld["eventStatus"] != "https://schema.org/EventScheduled" {
		t.Errorf("ld: %v", ld)
	}
	if loc := ld["location"].(map[string]any); loc["@type"] != "Place" || loc["name"] != "Cellar" || loc["address"] != "Lane 3" {
		t.Errorf("location: %v", ld["location"])
	}
	// without base_url: no relative addresses as "url"/"image" (they would not be valid schema.org)
	ld = decode(stringer(icsEnv(t, "", nil, now).EventLD(pageModel)))
	if _, ok := ld["url"]; ok {
		t.Error("no url without base_url")
	}
	if _, ok := ld["image"]; ok {
		t.Error("no image without base_url")
	}
	// all day: plain dates; without an end no endDate
	d, _ := parseModel("type: event\ntitle: Day\nfields:\n  start: \"2026-12-12\"\n  end: \"2026-12-13\"\n")
	d.Path = "/sites/demo/events/d.yaml"
	ld = decode(stringer(icsEnv(t, "", nil, now).EventLD(d)))
	if ld["startDate"] != "2026-12-12" || ld["endDate"] != "2026-12-13" {
		t.Errorf("all-day: %v", ld)
	}
	if _, ok := ld["location"]; ok {
		t.Error("no location when there is none")
	}
	one, _ := parseModel("type: event\ntitle: No end\nfields:\n  start: \"2026-12-12T20:00\"\n")
	if _, ok := decode(stringer(icsEnv(t, "", nil, now).EventLD(one)))["endDate"]; ok {
		t.Error("an implied end is not published as endDate")
	}
	// invalid start: no data at all
	bad, _ := parseModel("type: event\ntitle: X\nfields:\n  start: soon\n")
	if icsEnv(t, "", nil, now).EventLD(bad) != "" {
		t.Error("an invalid start yields nothing")
	}
}

type stringer string

func (s stringer) String() string { return string(s) }

func TestAltAndAbs(t *testing.T) {
	env := icsEnv(t, "https://example.org", map[string][]byte{"/sites/demo/events/k.yaml": ev("K", "2026-11-07T20:00", "")}, at("2026-10-10T12:00"))
	pageModel, _ := parseModel(string(ev("K", "2026-11-07T20:00", "")))
	pageModel.Path = "/sites/demo/events/k.yaml"
	if env.Alt(pageModel, ".ics") != "/events/k.ics" {
		t.Errorf("Alt: %q", env.Alt(pageModel, ".ics"))
	}
	env.linkQuery = "release=R1"
	if env.Alt(pageModel, ".ics") != "/events/k.ics?release=R1" {
		t.Errorf("Alt keeps the release: %q", env.Alt(pageModel, ".ics"))
	}
	root, _ := parseModel("type: page\ntitle: Start\n")
	root.Path = "/sites/demo/index.yaml"
	if env.Alt(root, ".json") != "" {
		t.Error("the root page has no alternate address")
	}
	if env.Abs("/events/k") != "https://example.org/events/k" || icsEnv(t, "", nil, time.Now()).Abs("/x") != "" {
		t.Error("Abs needs base_url")
	}
}
