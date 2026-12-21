package render

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/schema"
)

// statusFiles: a concert that is cancelled, with a note and tickets; a reading that is postponed; a talk moved a week
// later and a dance moved to a later hour of its day; a course every Tuesday whose status cancels every date, one of
// them moved by its rule, and which names a start it moved from and a note, which a series does not have; a fair that
// is cancelled although it names where it moved from; and a walk that takes place as planned.
var statusFiles = map[string][]byte{
	"/sites/demo/events/index.yaml": []byte("type: event-list\ntitle: Overview\n"),
	"/sites/demo/events/concert.yaml": []byte("type: event\ntitle: Concert\nfields:\n  start: \"2026-12-01T20:00\"\n" +
		"  location: Hall\n  status: cancelled\n  date_note: The singer is ill.\n  teaser: Songs.\n  price: €12\n" +
		"  ticket_url: https://tickets.example/1\n"),
	"/sites/demo/events/reading.yaml": []byte("type: event\ntitle: Reading\nfields:\n  start: \"2026-12-02T19:00\"\n" +
		"  location: Library\n  status: postponed\n  price: €5\n"),
	"/sites/demo/events/talk.yaml": []byte("type: event\ntitle: Talk\nfields:\n  start: \"2026-12-10T19:00\"\n" +
		"  location: Hall\n  moved_from: \"2026-12-03T19:00\"\n  date_note: Tickets stay valid.\n  price: €8\n"),
	"/sites/demo/events/dance.yaml": []byte("type: event\ntitle: Dance\nfields:\n  start: \"2026-12-04T21:00\"\n" +
		"  location: Barn\n  moved_from: \"2026-12-04T20:00\"\n"),
	"/sites/demo/events/course.yaml": []byte("type: event\ntitle: Course\nfields:\n  start: \"2026-12-01T18:00\"\n" +
		"  end: \"2026-12-01T20:00\"\n  location: Hall\n  status: cancelled\n  moved_from: \"2026-11-24T18:00\"\n" +
		"  date_note: Not for a series.\n  repeat:\n    every: week\n    count: 3\n" +
		"    changes: [{date: 2026-12-08, to: 2026-12-09}]\n"),
	"/sites/demo/events/fair.yaml": []byte("type: event\ntitle: Fair\nfields:\n  start: \"2026-12-05\"\n" +
		"  location: Square\n  status: cancelled\n  moved_from: \"2026-11-28\"\n"),
	"/sites/demo/events/walk.yaml": []byte("type: event\ntitle: Walk\nfields:\n  start: \"2026-12-06T10:00\"\n" +
		"  location: Car park\n"),
}

// statusNow is the time the tests of the status ask at, before every event.
var statusNow = at("2026-11-20T12:00")

// A cancelled or postponed event stays in the list at its date, marked as such, with the note on its date after it; a
// moved one says where it was. The status of a recurring event concerns every date of it, also one its rule moved; the
// start it moved from and a note of its own are only of an event that does not recur, and only where it takes place.
func TestTheStatusOfAnEventStandsBesideItsDate(t *testing.T) {
	env := testEnv(t, statusFiles, statusNow, 1)
	list, err := env.Events(map[string]any{"source": "/events", "per_page": 20})
	if err != nil {
		t.Fatal(err)
	}
	if got := dates(list); got != "Course 12-01 18:00, Concert 12-01 20:00, Reading 12-02 19:00, Dance 12-04 21:00, "+
		"Fair 12-05 00:00, Walk 12-06 10:00, Course 12-09 18:00, Talk 12-10 19:00, Course 12-15 18:00" {
		t.Fatalf("list: %s", got)
	}
	cancelled := `<span class="date-note cancelled">Cancelled</span>`
	want := []string{
		cancelled,
		cancelled + `: <span class="date-note-text">The singer is ill.</span>`,
		`<span class="date-note postponed">Postponed, new date to follow</span>`,
		`<span class="date-note moved">Moved from <time datetime="2026-12-04T20:00:00+01:00">8 pm</time></span>`,
		cancelled,
		"",
		cancelled,
		`<span class="date-note moved">Moved from <time datetime="2026-12-03T19:00:00+01:00">Thu, 3 December 2026` +
			`</time></span>: <span class="date-note-text">Tickets stay valid.</span>`,
		cancelled,
	}
	statuses := []string{"cancelled", "cancelled", "postponed", "moved", "cancelled", "", "cancelled", "moved", "cancelled"}
	env.Lang = "en"
	for i, item := range list.Items {
		if got := string(env.DateNote(item)); got != want[i] {
			t.Errorf("%s %s: %s", item.Model.Title, item.Start, got)
		}
		if got := env.EventStatus(item.Model); got != statuses[i] {
			t.Errorf("%s %s: status %q", item.Model.Title, item.Start, got)
		}
	}
	if !list.Items[1].Cancelled || !list.Items[2].Postponed || list.Items[2].Cancelled ||
		!list.Items[7].Was.Equal(at("2026-12-03T19:00")) || !list.Items[6].Cancelled || list.Items[6].Postponed {
		t.Errorf("the events: %+v", list.Items)
	}
	env.Lang = "de"
	if got := string(env.DateNote(list.Items[2])); got != `<span class="date-note postponed">Verschoben, neuer Termin `+
		`folgt</span>` {
		t.Errorf("de: %s", got)
	}
	if got := string(env.DateNote(list.Items[7])); !strings.Contains(got, "Verlegt vom <time") {
		t.Errorf("de: %s", got)
	}

	// the page of the course, and that of the concert
	env.Lang = "en"
	course, _ := env.Load("/events/course")
	if top := env.Date(course); string(env.DateNote(top)) != cancelled || string(env.DateNote(course)) != cancelled {
		t.Errorf("the page of the course: %s / %s", env.DateNote(top), env.DateNote(course))
	}
	if next := env.Dates(course, 5); len(next) != 2 || string(env.DateNote(next[0])) != cancelled {
		t.Errorf("the dates of the course: %v", next)
	}
	concert, _ := env.Load("/events/concert")
	if got := string(env.DateNote(env.Date(concert))); got != want[1] {
		t.Errorf("the page of the concert: %s", got)
	}
}

// A calendar knows a cancelled event as CANCELLED and a postponed one as TENTATIVE, and says what became of it, with
// the note on its date, ahead of its description; an event that takes place is written as before.
func TestACalendarKnowsTheStatusOfAnEvent(t *testing.T) {
	env := icsEnv(t, "https://example.org", statusFiles, statusNow)
	calendar := func(contentPath string) []string {
		t.Helper()
		pageModel, err := env.Load(contentPath)
		if err != nil {
			t.Fatal(err)
		}
		out, err := ICalHandler{}.Handle(env, "ics", pageModel)
		if err != nil {
			t.Fatal(err)
		}
		return unfold(t, out.Body)
	}
	for contentPath, wants := range map[string][]string{
		"/events/concert": {"STATUS:CANCELLED", `DESCRIPTION:Cancelled: The singer is ill.\n\nSongs.`},
		"/events/reading": {"STATUS:TENTATIVE", `DESCRIPTION:Postponed\, new date to follow`},
		"/events/talk":    {`DESCRIPTION:Moved from Thu\, 3 December 2026: Tickets stay valid.`},
	} {
		lines := calendar(contentPath)
		for _, want := range wants {
			if !has(lines, want) {
				t.Errorf("%s: missing %q in\n%s", contentPath, want, strings.Join(lines, "\n"))
			}
		}
	}
	if lines := strings.Join(calendar("/events/talk"), "\n"); strings.Contains(lines, "STATUS:") {
		t.Errorf("a moved event takes place:\n%s", lines)
	}
	if lines := strings.Join(calendar("/events/walk"), "\n"); strings.Contains(lines, "STATUS:") ||
		strings.Contains(lines, "DESCRIPTION:") {
		t.Errorf("an event that takes place as planned:\n%s", lines)
	}
	// the course: the series and its moved date, each an entry of its own, both cancelled
	lines := calendar("/events/course")
	if n := strings.Count(strings.Join(lines, "\n"), "STATUS:CANCELLED"); n != 2 || !has(lines, "DESCRIPTION:Cancelled") {
		t.Errorf("the course, %d cancelled:\n%s", n, strings.Join(lines, "\n"))
	}
}

// Search engines read a cancelled event as EventCancelled and a postponed one as EventPostponed, neither offering
// tickets; a moved one is EventRescheduled with the start before, and still offers them. The channels hear of every
// date of a cancelled series as cancelled.
func TestTheStructuredDataOfAnEventSayItsStatus(t *testing.T) {
	env := icsEnv(t, "https://example.org", statusFiles, statusNow)
	src, err := schema.ParseSource("extension culture", []byte(cultureFields))
	if err != nil {
		t.Fatal(err)
	}
	env.tr = &translationState{registry: schema.NewRegistry(schema.Core(), src)}
	for contentPath, want := range map[string]string{
		"/events/concert": "https://schema.org/EventCancelled",
		"/events/reading": "https://schema.org/EventPostponed",
		"/events/talk":    "https://schema.org/EventRescheduled",
		"/events/walk":    "https://schema.org/EventScheduled",
	} {
		ld := loadEvent(t, env, contentPath)
		if ld["eventStatus"] != want {
			t.Errorf("%s: %v", contentPath, ld["eventStatus"])
		}
		_, offers := ld["offers"]
		if sells := contentPath == "/events/talk"; offers != sells {
			t.Errorf("%s: offers %v", contentPath, ld["offers"])
		}
	}
	if ld := loadEvent(t, env, "/events/talk"); ld["previousStartDate"] != "2026-12-03T19:00:00+01:00" {
		t.Errorf("the start before: %v", ld["previousStartDate"])
	}
	course, _ := env.Load("/events/course")
	dates, _ := env.eventLD(course, true)["subEvent"].([]any)
	if len(dates) != 3 {
		t.Fatalf("dates: %v", dates)
	}
	for _, date := range dates {
		if status := date.(map[string]any)["eventStatus"]; status != "https://schema.org/EventCancelled" {
			t.Errorf("a date of the course: %v", date)
		}
	}
}

// A query of the pages tells of an event whether it is cancelled or postponed, and where it moved from.
func TestAQueryTellsTheStatusOfAnEvent(t *testing.T) {
	files := map[string]string{}
	for filePath, content := range statusFiles {
		files[strings.TrimPrefix(filePath, "/sites/demo")] = string(content)
	}
	env := queryEnv(t, files, nil)
	answer, _ := ask(t, env, "type=event&phase=upcoming&per_page=20")
	byTitle := map[string]answerItem{}
	for _, item := range answer.Items {
		if _, seen := byTitle[item.Title]; !seen {
			byTitle[item.Title] = item
		}
	}
	if concert := byTitle["Concert"]; !concert.Cancelled || concert.Postponed {
		t.Errorf("concert: %+v", concert)
	}
	if reading := byTitle["Reading"]; !reading.Postponed || reading.Cancelled {
		t.Errorf("reading: %+v", reading)
	}
	if talk := byTitle["Talk"]; talk.MovedFrom != "2026-12-03T19:00:00+01:00" {
		t.Errorf("talk: %+v", talk)
	}
	if walk := byTitle["Walk"]; walk.Cancelled || walk.Postponed || walk.MovedFrom != "" {
		t.Errorf("walk: %+v", walk)
	}
}
