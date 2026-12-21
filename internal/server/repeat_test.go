package server_test

import (
	"strings"
	"testing"
	"time"
)

// A recurring event on the live site: the overview lists each of its dates and narrows them by venue and days where its
// editors switched the filter on, its page says the rule and the next dates, and the calendar carries the rule.
func TestRecurringEventsOverHTTP(t *testing.T) {
	env := newEnv(t)
	first := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Hour)
	env.write("sites/demo/events/course.yaml", "type: event\ntitle: Course\nfields:\n  start: \""+
		first.Format(time.RFC3339)+"\"\n  location: Hall\n  repeat: {every: week, count: 4}\n")
	env.write("sites/demo/events/concert.yaml", eventYAML("Concert", first.Add(48*time.Hour), time.Time{}))
	env.write("sites/demo/events/cellar.yaml", "type: event\ntitle: Reading\nfields:\n  start: \""+
		first.Add(72*time.Hour).Format(time.RFC3339)+"\"\n  location: Cellar\n")
	env.write("sites/demo/events/index.yaml",
		"type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n  per_page: 3\n  filter: true\n")
	env.write("sites/demo/program.yaml", "type: event-list\ntitle: Program\nfields:\n  phase: upcoming\n  source: /events\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")

	// in order: the course, the concert, the reading, then the course three more times
	all := do(live, "GET", "/events")
	if s := textOf(all); all.Code != 200 || !strings.Contains(s, "Course Concert") && !strings.Contains(s, "Reading") ||
		!strings.Contains(all.Body.String(), `class="event-filter"`) {
		t.Fatalf("overview (3 per page): %d %s", all.Code, s)
	}
	if s := textOf(do(live, "GET", "/events?page=2")); strings.Count(s, "Course") != 3 {
		t.Errorf("page 2: the other dates of the course: %s", s)
	}
	// the venue of the cellar: only its reading; the pages of the list keep the filter
	cellar := do(live, "GET", "/events?place=cellar")
	if s := textOf(cellar); cellar.Code != 200 || !strings.Contains(s, "Reading") || strings.Contains(s, "Course") ||
		strings.Contains(s, "Concert") {
		t.Errorf("by venue: %d %s", cellar.Code, s)
	}
	hall := do(live, "GET", "/events?place=Hall")
	if s := textOf(hall); strings.Count(s, "Course") != 2 || !strings.Contains(s, "Concert") ||
		!strings.Contains(hall.Body.String(), `href="/events?place=Hall&amp;page=2"`) {
		t.Errorf("the hall, page 1: %s", hall.Body)
	}
	if w := do(live, "GET", "/events?place=Hall&page=2"); w.Code != 200 || strings.Count(textOf(w), "Course") != 2 {
		t.Errorf("the hall, page 2: %d %s", w.Code, textOf(w))
	}
	// an overview without the filter shows no form and takes no filter from the address
	if w := do(live, "GET", "/program?place=cellar"); strings.Contains(w.Body.String(), `class="event-filter"`) ||
		!strings.Contains(textOf(w), "Course") {
		t.Errorf("no filter: %s", w.Body)
	}
	// the days: from the third date of the course on
	from := first.AddDate(0, 0, 14).Format("2006-01-02")
	if s := textOf(do(live, "GET", "/events?from="+from)); strings.Count(s, "Course") != 2 || strings.Contains(s, "Concert") {
		t.Errorf("from %s: %s", from, s)
	}
	if s := textOf(do(live, "GET", "/events?from=2099-01-01")); !strings.Contains(s, "No event matches this choice.") &&
		!strings.Contains(s, "Keine Veranstaltung passt zu dieser Auswahl.") {
		t.Errorf("nothing then: %s", s)
	}

	page := do(live, "GET", "/events/course")
	if s := textOf(page); page.Code != 200 || !strings.Contains(s, "4 times") && !strings.Contains(s, "4-mal") ||
		!strings.Contains(s, "More dates") && !strings.Contains(s, "Weitere Termine") {
		t.Errorf("event page: %d %s", page.Code, s)
	}
	cal := do(live, "GET", "/events/course.ics").Body.String()
	for _, want := range []string{"BEGIN:VTIMEZONE", "RRULE:FREQ=WEEKLY;BYDAY=", ";COUNT=4", "DTSTART;TZID="} {
		if !strings.Contains(cal, want) {
			t.Errorf("calendar lacks %q: %s", want, cal)
		}
	}
	if feed := do(live, "GET", "/events.ics").Body.String(); strings.Count(feed, "SUMMARY:Course") != 1 {
		t.Errorf("the calendar of the overview has the course once, with its rule: %s", feed)
	}
}

// A rule the schema does not allow stops the publish, with what is wrong; so does a note on a day that is no date of
// the series.
func TestPublishRejectsABrokenRule(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/events/hourly.yaml", "type: event\ntitle: Hourly\nfields:\n  start: \"2030-05-01T20:00\"\n"+
		"  location: Hall\n  repeat: {every: hour}\n")
	env.write("sites/demo/events/backwards.yaml", "type: event\ntitle: Backwards\nfields:\n"+
		"  start: \"2030-05-01T20:00\"\n  location: Hall\n  repeat: {every: day, until: 2030-04-01}\n")
	env.write("sites/demo/events/sunday.yaml", "type: event\ntitle: Sunday\nfields:\n  start: \"2030-05-01T20:00\"\n"+
		"  location: Hall\n  repeat: {every: week}\n  date_notes: {2030-05-08: With sign language, 2030-05-09: No date}\n")
	w := do(env.handler("editorial"), "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin)
	body := w.Body.String()
	if w.Code != 422 || !strings.Contains(body, `\"Repeats\" every must be day, week, month or year`) ||
		!strings.Contains(body, `\"Repeats\" until must not be before the start`) ||
		!strings.Contains(body, `\"Notes on dates\": 2030-05-09 is no date of the series`) {
		t.Errorf("%d %s", w.Code, body)
	}
}

// Notes on dates are words: a translation shows its own beside the dates the rule of its original gives, in its
// language, and the original its own.
func TestNotesOnDatesInEveryLanguage(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	env.write("sites/demo/events/kurs.yaml", "type: event\ntitle: Course\nfields:\n  start: \"2030-05-04T10:00\"\n"+
		"  location: Hall\n  repeat:\n    every: week\n    count: 4\n    changes: [{date: 2030-05-11, cancelled: true}]\n"+
		"  date_notes: {2030-05-11: The hall is closed., 2030-05-18: With sign language.}\n")
	env.write("sites/demo/de/events/kurs.yaml", "type: event\ntitle: Kurs\nmeta:\n  translation_of: ref:/events/kurs\n"+
		"fields:\n  location: Halle\n  date_notes: {2030-05-11: Die Halle ist zu., 2030-05-18: Mit Gebärdensprache.}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	if s := textOf(do(live, "GET", "/events/kurs")); !strings.Contains(s, "Cancelled : The hall is closed.") ||
		!strings.Contains(s, "With sign language.") || strings.Contains(s, "Gebärdensprache") {
		t.Errorf("the original: %s", s)
	}
	if s := textOf(do(live, "GET", "/de/events/kurs")); !strings.Contains(s, "Fällt aus : Die Halle ist zu.") ||
		!strings.Contains(s, "Mit Gebärdensprache.") || strings.Contains(s, "sign language") {
		t.Errorf("the translation: %s", s)
	}
}
