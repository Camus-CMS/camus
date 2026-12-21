package render

import (
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// seriesFiles: a course every Tuesday at 19:00 from 20 October 2026 to the end of the year, without 29 December, in the
// hall; a single concert in the cellar; a market on the first Saturday of every month, all day, in the square.
var seriesFiles = map[string][]byte{
	"/sites/demo/events/index.yaml": []byte("type: event-list\ntitle: Overview\n"),
	"/sites/demo/events/course.yaml": []byte("type: event\ntitle: Course\nfields:\n  start: \"2026-10-20T19:00\"\n" +
		"  end: \"2026-10-20T21:00\"\n  location: Hall\n  repeat:\n    every: week\n    until: 2026-12-31\n" +
		"    except: [2026-12-29]\n"),
	"/sites/demo/events/concert.yaml": []byte("type: event\ntitle: Concert\nfields:\n  start: \"2026-11-05T20:00\"\n" +
		"  location: Cellar\n"),
	"/sites/demo/events/market.yaml": []byte("type: event\ntitle: Market\nfields:\n  start: \"2026-11-07\"\n" +
		"  location: hall\n  repeat: {every: month, monthly: weekday}\n"),
}

// dates writes the items of a list as title and start.
func dates(p *EventPage) string {
	var out []string
	for _, item := range p.Items {
		out = append(out, item.Model.Title+" "+item.Start.In(berlin).Format("01-02 15:04"))
	}
	return strings.Join(out, ", ")
}

func TestEventsListEachDateOfASeries(t *testing.T) {
	now := at("2026-10-28T12:00")
	env := testEnv(t, seriesFiles, now, 1)
	up, err := env.Events(map[string]any{"source": "/events", "per_page": 7})
	if err != nil {
		t.Fatal(err)
	}
	want := "Course 11-03 19:00, Concert 11-05 20:00, Market 11-07 00:00, Course 11-10 19:00, Course 11-17 19:00, " +
		"Course 11-24 19:00, Course 12-01 19:00"
	if got := dates(up); got != want {
		t.Errorf("upcoming:\ngot  %s\nwant %s", got, want)
	}
	// a date is a copy of the event with its own start and end, which templates read from its fields
	date := up.Items[0].Model
	if date.Series == nil || date.Series.Title != "Course" || date.Fields["start"] != "2026-11-03T19:00:00" ||
		date.Fields["end"] != "2026-11-03T21:00:00" || env.EventState(date) != "upcoming" {
		t.Errorf("date: %+v series=%v state=%s", date.Fields, date.Series, env.EventState(date))
	}
	if date.Series.Fields["start"] != "2026-10-20T19:00" {
		t.Error("the event itself stays as it is")
	}
	// the course has 10 dates in all (29 December left out), 8 of them ahead; the market is there for a year ahead
	if up.Total != 1+8+12 {
		t.Errorf("total %d", up.Total)
	}
	// the page changes when the next date starts
	if got := env.ValidUntil(); !got.Equal(at("2026-11-03T19:00")) {
		t.Errorf("valid until %v", got)
	}

	past, _ := testEnv(t, seriesFiles, now, 1).Events(map[string]any{"source": "/events", "phase": "past"})
	if got := dates(past); got != "Course 10-27 19:00, Course 10-20 19:00" {
		t.Errorf("archive: %s", got)
	}
	// the page of a recurring event is in the state of its date that runs now or comes next
	course := up.Items[0].Model.Series
	if state := testEnv(t, seriesFiles, at("2026-11-10T20:00"), 1).EventState(course); state != "running" {
		t.Errorf("state on a date: %s", state)
	}
	if state := testEnv(t, seriesFiles, at("2027-01-05T20:00"), 1).EventState(course); state != "past" {
		t.Errorf("state after the last date: %s", state)
	}
}

// The editorial UI counts the upcoming dates of a folder as the list of a theme does: a recurring event with each of
// its dates of the year ahead, a single one while it is not over.
func TestUpcomingDatesAreThoseTheListCounts(t *testing.T) {
	for _, now := range []time.Time{at("2026-10-28T12:00"), at("2026-11-05T21:00"), at("2027-03-01T08:00")} {
		env := testEnv(t, seriesFiles, now, 1)
		list, err := env.Events(map[string]any{"source": "/events", "per_page": 1})
		if err != nil {
			t.Fatal(err)
		}
		counted := 0
		for name, data := range seriesFiles {
			pageModel, err := model.Parse(name, data)
			if err != nil {
				t.Fatal(err)
			}
			counted += UpcomingDates(pageModel, berlin, now)
		}
		if counted != list.Total {
			t.Errorf("at %v: counted %d, the list has %d", now, counted, list.Total)
		}
	}
	concert, _ := model.Parse("/sites/demo/events/concert.yaml", seriesFiles["/sites/demo/events/concert.yaml"])
	if got := UpcomingDates(concert, berlin, at("2026-11-05T21:00")); got != 1 {
		t.Errorf("a concert without an end lasts its day: %d", got)
	}
	if got := UpcomingDates(concert, berlin, at("2026-11-06T00:00")); got != 0 {
		t.Errorf("a concert of yesterday: %d", got)
	}
}

func TestEventsFilter(t *testing.T) {
	now := at("2026-10-28T12:00")
	env := testEnv(t, seriesFiles, now, 1)
	env.Path, env.listFilter = "/events", new(EventFilter) // as NewEnv makes it
	env.SetEventFilter(ParseEventFilter(url.Values{"place": {"HALL"}, "from": {"2026-12-01"}, "to": {"2026-11-15"}}))
	// without "filter" true a list takes nothing from the request
	all, _ := env.Events(map[string]any{"source": "/events", "per_page": 100})
	if all.Filter.Active() || all.Total != 21 {
		t.Errorf("unfiltered: %+v %d", all.Filter, all.Total)
	}
	page, err := env.Events(map[string]any{"source": "/events", "filter": true, "per_page": 2})
	if err != nil {
		t.Fatal(err)
	}
	// the period was given backwards; the venue matches in any case, and both events of the hall are in it
	if page.Filter != (EventFilter{Place: "HALL", From: "2026-11-15", To: "2026-12-01"}) {
		t.Errorf("filter %+v", page.Filter)
	}
	if got := dates(page); got != "Course 11-17 19:00, Course 11-24 19:00" || page.Total != 3 {
		t.Errorf("filtered: %s (%d)", got, page.Total)
	}
	// the venues are those in the period, once whatever their case
	if strings.Join(page.Places, "|") != "Hall" {
		t.Errorf("places %q", page.Places)
	}
	if got := env.PageURL(2); got != "/events?from=2026-11-15&place=HALL&to=2026-12-01&page=2" {
		t.Errorf("the other pages keep the filter: %s", got)
	}
	// the options narrow it as they say
	cellar, _ := testEnv(t, seriesFiles, now, 1).Events(map[string]any{"source": "/events", "place": "cellar"})
	if dates(cellar) != "Concert 11-05 20:00" || len(cellar.Places) != 2 {
		t.Errorf("place by option: %s %q", dates(cellar), cellar.Places)
	}
	if f := ParseEventFilter(url.Values{"from": {"soon"}, "place": {strings.Repeat("x", 201)}}); f.Active() {
		t.Errorf("no date and no venue: %+v", f)
	}
}

func TestFilterForm(t *testing.T) {
	env := icsEnv(t, "", seriesFiles, at("2026-10-28T12:00"))
	env.Path = "/events"
	env.SetEventFilter(EventFilter{Place: "Cellar", From: "2026-11-01"})
	page, _ := env.Events(map[string]any{"source": "/events", "filter": true})
	form := string(env.FilterForm(page))
	for _, want := range []string{
		`<form class="event-filter" method="get" action="/events"`,
		`<option value="">All venues</option>`,
		`<option value="Cellar" selected>Cellar</option>`,
		`<input type="date" name="from" value="2026-11-01">`,
		`<input type="date" name="to" value="">`,
		`<a class="event-filter-reset" href="/events">Show all</a>`,
	} {
		if !strings.Contains(form, want) {
			t.Errorf("form lacks %s:\n%s", want, form)
		}
	}
	env.SetEventFilter(EventFilter{})
	page, _ = env.Events(map[string]any{"source": "/events", "filter": true, "place": "Cellar"})
	page.Places, page.Filter = []string{"Cellar"}, EventFilter{}
	if form := string(env.FilterForm(page)); strings.Contains(form, "<select") || strings.Contains(form, "reset") {
		t.Errorf("one venue is no choice, and nothing to reset: %s", form)
	}
	page, _ = env.Events(map[string]any{"source": "/events"})
	if form := env.FilterForm(page); form != "" {
		t.Errorf("a list that does not follow the filter has no form: %s", form)
	}
}

func TestRepeatsAndDates(t *testing.T) {
	env := testEnv(t, seriesFiles, at("2026-12-20T12:00"), 1)
	env.r = New(nil, nil, nil)
	course, _ := env.Load("/events/course")
	market, _ := env.Load("/events/market")
	concert, _ := env.Load("/events/concert")
	if got := env.Repeats(course); got != "Every Tuesday, until 31 December 2026" {
		t.Errorf("en: %q", got)
	}
	if got := env.Repeats(market); got != "Every month on the first Saturday" {
		t.Errorf("en: %q", got)
	}
	if env.Repeats(concert) != "" || env.Dates(concert, 3) != nil {
		t.Error("an event that does not recur has no rule and no dates")
	}
	env.Lang = "de"
	if got := env.Repeats(course); got != "Jeden Dienstag, bis 31. Dezember 2026" {
		t.Errorf("de: %q", got)
	}
	// the page shows the next date at the top, and below it the ones after that
	if date := env.Date(course); date.Fields["start"] != "2026-12-22T19:00:00" || date.Series != course {
		t.Errorf("date: %v", date.Fields)
	}
	if next := env.Dates(course, 5); next != nil {
		t.Errorf("the 22nd is the last one (the 29th is left out): %v", next)
	}
	next := env.Dates(market, 2)
	if len(next) != 2 || next[0].Model.Fields["start"] != "2027-02-06" || next[1].Model.Fields["start"] != "2027-03-06" {
		t.Errorf("dates: %v", next)
	}
	if env.Date(next[0].Model) != next[0].Model || env.Date(concert) != concert {
		t.Error("a date of a series and an event that does not recur stay as they are")
	}
	// a date of a list names the rule of its event too
	if got := env.Repeats(next[0].Model); got != "Jeden Monat am ersten Samstag" {
		t.Errorf("of a date: %q", got)
	}
	// while it is edited, the page shows the first date, which its fields hold, and the upcoming ones below
	env.Edit = true
	if env.Date(course) != course || len(env.Dates(course, 5)) != 1 {
		t.Error("editing")
	}
	env.Edit = false
	for _, tc := range []struct {
		rule, en, de string
	}{
		{"{every: day, interval: 3, count: 10}", "Every 3 days, 10 times", "Alle 3 Tage, 10-mal"},
		{
			"{every: week, interval: 2, days: [th, mo]}", "Every 2 weeks on Monday, Tuesday and Thursday",
			"Alle 2 Wochen am Montag, Dienstag und Donnerstag",
		},
		{"{every: month}", "Every month on the 20th", "Jeden Monat am 20."},
		{
			"{every: month, interval: 2, monthly: weekday}", "Every 2 months on the third Tuesday",
			"Alle 2 Monate am dritten Dienstag",
		},
		{"{every: year, count: 1}", "Every year on 20 October, once", "Jedes Jahr am 20. Oktober, einmal"},
	} {
		page, err := parseModel("type: event\ntitle: X\nfields:\n  start: \"2026-10-20T19:00\"\n  repeat: " + tc.rule + "\n")
		if err != nil {
			t.Fatal(err)
		}
		env.Lang = "en"
		en := env.Repeats(page)
		env.Lang = "de"
		if de := env.Repeats(page); en != tc.en || de != tc.de {
			t.Errorf("%s: %q / %q", tc.rule, en, de)
		}
	}
}

func TestICalSeries(t *testing.T) {
	now := at("2026-10-28T12:00")
	env := icsEnv(t, "https://example.org", seriesFiles, now)
	course, _ := env.Load("/events/course")
	out, err := ICalHandler{}.Handle(env, "ics", course)
	if err != nil {
		t.Fatal(err)
	}
	lines := unfold(t, out.Body)
	for _, want := range []string{
		"BEGIN:VTIMEZONE", "TZID:Europe/Berlin",
		"BEGIN:DAYLIGHT", "DTSTART:20250330T020000", "RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU",
		"TZOFFSETFROM:+0100", "TZOFFSETTO:+0200", "TZNAME:CEST",
		"BEGIN:STANDARD", "DTSTART:20251026T030000", "RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU",
		"DTSTART;TZID=Europe/Berlin:20261020T190000", "DTEND;TZID=Europe/Berlin:20261020T210000",
		"RRULE:FREQ=WEEKLY;BYDAY=TU;WKST=MO;UNTIL=20261231T225959Z",
		"EXDATE;TZID=Europe/Berlin:20261229T190000",
	} {
		if !has(lines, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(lines, "\n"))
		}
	}
	// the overview carries each recurring event once, with its rule; an all-day one in dates
	list, _ := env.Load("/events")
	out, err = ICalHandler{}.Handle(env, "ics", list)
	if err != nil {
		t.Fatal(err)
	}
	lines = unfold(t, out.Body)
	if n := strings.Count(string(out.Body), "BEGIN:VEVENT"); n != 3 {
		t.Errorf("%d entries, want 3", n)
	}
	for _, want := range []string{
		"DTSTART;VALUE=DATE:20261107", "DTEND;VALUE=DATE:20261108", "RRULE:FREQ=MONTHLY;BYDAY=1SA",
		"DTSTART:20261105T190000Z",
	} {
		if !has(lines, want) {
			t.Errorf("missing %q", want)
		}
	}
	if got := rrule(mustRule(t, "{every: day, interval: 2, until: 2027-01-31}").Rule, allDay(t), berlin); got !=
		"FREQ=DAILY;INTERVAL=2;UNTIL=20270131" {
		t.Errorf("all day until: %s", got)
	}
	if got := rrule(mustRule(t, "{every: month, count: 5}").Rule, allDay(t), berlin); got !=
		"FREQ=MONTHLY;BYMONTHDAY=7;COUNT=5" {
		t.Errorf("monthly by date: %s", got)
	}
}

func mustRule(t *testing.T, rule string) *Event {
	t.Helper()
	page, err := parseModel("type: event\ntitle: X\nfields:\n  start: \"2026-11-07\"\n  repeat: " + rule + "\n")
	if err != nil {
		t.Fatal(err)
	}
	event, ok := testEnv(t, nil, at("2026-10-28T12:00"), 1).eventOf(page, "start", "end")
	if !ok || event.Rule == nil {
		t.Fatalf("no rule in %s", rule)
	}
	return event
}

func TestVTimezone(t *testing.T) {
	for _, tc := range []struct {
		zone string
		want []string
	}{
		{"UTC", []string{"DTSTART:20250101T000000", "TZOFFSETFROM:+0000", "TZOFFSETTO:+0000", "TZNAME:UTC"}},
		{"America/New_York", []string{
			"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU", "RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
			"TZOFFSETTO:-0400", "TZOFFSETTO:-0500",
		}},
		{"Asia/Kolkata", []string{"TZOFFSETTO:+0530"}},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		lines := vtimezone(loc, 2025)
		for _, want := range tc.want {
			if !has(lines, want) {
				t.Errorf("%s lacks %q:\n%s", tc.zone, want, strings.Join(lines, "\n"))
			}
		}
	}
	if zoneOffset(-(3*3600+30*60)) != "-0330" || zoneOffset(5*3600+30*60+30) != "+053030" {
		t.Error("offsets")
	}
}

func TestEventLDSeriesAndWebcal(t *testing.T) {
	env := icsEnv(t, "https://example.org", seriesFiles, at("2026-11-04T12:00"))
	course, _ := env.Load("/events/course")
	var ld map[string]any
	if err := json.Unmarshal([]byte(env.EventLD(course)), &ld); err != nil {
		t.Fatal(err)
	}
	schedule, _ := ld["eventSchedule"].(map[string]any)
	if ld["startDate"] != "2026-11-10T19:00:00+01:00" || schedule["repeatFrequency"] != "P1W" ||
		schedule["startTime"] != "19:00:00" || schedule["endTime"] != "21:00:00" || schedule["endDate"] != "2026-12-31" ||
		schedule["scheduleTimezone"] != "Europe/Berlin" || len(schedule["byDay"].([]any)) != 1 ||
		len(schedule["exceptDate"].([]any)) != 1 {
		t.Errorf("ld: %v", ld)
	}
	list, _ := env.Load("/events")
	if got := env.Webcal(list); got != "webcal://example.org/events.ics" {
		t.Errorf("webcal %q", got)
	}
	if got := icsEnv(t, "", seriesFiles, at("2026-11-04T12:00")).Webcal(list); got != "" {
		t.Errorf("without base_url: %q", got)
	}
}

// allDay is the first date of an event all day on 7 November 2026.
func allDay(t *testing.T) model.Span {
	t.Helper()
	return mustRule(t, "{every: day}").First
}

// changedFiles: a café on the first Saturday of every month at 10:00, whose date in December is cancelled, the one in
// February a week later, the one in March in the afternoon.
var changedFiles = map[string][]byte{
	"/sites/demo/events/index.yaml": []byte("type: event-list\ntitle: Overview\n"),
	"/sites/demo/events/cafe.yaml": []byte("type: event\ntitle: Café\nfields:\n  start: \"2026-10-03T10:00\"\n" +
		"  end: \"2026-10-03T13:00\"\n  repeat:\n    every: month\n    monthly: weekday\n    changes:\n" +
		"      - {date: 2026-12-05, cancelled: true}\n      - {date: 2027-02-06, to: 2027-02-13}\n" +
		"      - {date: 2027-03-06, to: \"2027-03-06T14:00\"}\n"),
}

// A list and the page show a cancelled date as cancelled and a moved one at its new time, each marked; a calendar
// leaves out the cancelled one and carries the moved one as an instance of its own; search engines read both.
func TestChangedDatesOfASeries(t *testing.T) {
	env := testEnv(t, changedFiles, at("2026-11-20T12:00"), 1)
	list, err := env.Events(map[string]any{"source": "/events", "per_page": 4})
	if err != nil {
		t.Fatal(err)
	}
	if got := dates(list); got != "Café 12-05 10:00, Café 01-02 10:00, Café 02-13 10:00, Café 03-06 14:00" {
		t.Fatalf("list: %s", got)
	}
	notes := func(lang string) string {
		env.Lang = lang
		var out []string
		for _, item := range list.Items {
			out = append(out, string(env.DateNote(item.Model)))
		}
		return strings.Join(out, " | ")
	}
	if got := notes("en"); got != `<span class="date-note cancelled">Cancelled</span> |  | `+
		`<span class="date-note moved">Moved from <time datetime="2027-02-06T10:00:00+01:00">Sat, 6 February 2027`+
		`</time></span> | <span class="date-note moved">Moved from <time datetime="2027-03-06T10:00:00+01:00">10 am`+
		`</time></span>` {
		t.Errorf("en: %s", got)
	}
	if got := notes("de"); !strings.Contains(got, ">Fällt aus<") ||
		!strings.Contains(got, "Verlegt vom <time datetime=\"2027-02-06T10:00:00+01:00\">Sa., 6. Februar 2027</time>") ||
		!strings.Contains(got, "Verlegt von <time datetime=\"2027-03-06T10:00:00+01:00\">10:00 Uhr</time>") {
		t.Errorf("de: %s", got)
	}
	if !list.Items[0].Cancelled || !list.Items[2].Was.Equal(at("2027-02-06T10:00")) {
		t.Errorf("events: %+v", list.Items[0])
	}

	// the page: the cancelled date that comes now at the top, the others below
	cafe, _ := env.Load("/events/cafe")
	env.Lang = "en"
	if top := env.Date(cafe); top.Fields["start"] != "2026-12-05T10:00:00" || env.DateNote(top) == "" {
		t.Errorf("top: %v", top.Fields)
	}
	if next := env.Dates(cafe, 3); len(next) != 3 || next[1].Model.Fields["start"] != "2027-02-13T10:00:00" ||
		env.DateNote(next[1]) == "" || env.DateNote(next[0]) != "" {
		t.Errorf("dates: %v", next)
	}
	if env.DateNote(cafe) != "" {
		t.Error("the event itself is no changed date")
	}

	ics := icsEnv(t, "https://example.org", changedFiles, at("2026-11-20T12:00"))
	out, err := ICalHandler{}.Handle(ics, "ics", cafe)
	if err != nil {
		t.Fatal(err)
	}
	lines := unfold(t, out.Body)
	for _, want := range []string{
		"EXDATE;TZID=Europe/Berlin:20261205T100000",
		"RECURRENCE-ID;TZID=Europe/Berlin:20270206T100000", "DTSTART;TZID=Europe/Berlin:20270213T100000",
		"DTEND;TZID=Europe/Berlin:20270213T130000",
		"RECURRENCE-ID;TZID=Europe/Berlin:20270306T100000", "DTSTART;TZID=Europe/Berlin:20270306T140000",
	} {
		if !has(lines, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(lines, "\n"))
		}
	}
	if n := strings.Count(string(out.Body), "BEGIN:VEVENT"); n != 3 {
		t.Errorf("%d entries, want the series and its two moved dates", n)
	}

	ld := func(now string) map[string]any {
		var data map[string]any
		if err := json.Unmarshal([]byte(icsEnv(t, "https://example.org", changedFiles, at(now)).EventLD(cafe)),
			&data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	if got := ld("2026-11-20T12:00"); got["eventStatus"] != "https://schema.org/EventCancelled" {
		t.Errorf("cancelled: %v", got)
	}
	moved := ld("2027-02-10T12:00")
	schedule, _ := moved["eventSchedule"].(map[string]any)
	except, _ := json.Marshal(schedule["exceptDate"])
	if moved["eventStatus"] != "https://schema.org/EventRescheduled" ||
		moved["startDate"] != "2027-02-13T10:00:00+01:00" || moved["previousStartDate"] != "2027-02-06T10:00:00+01:00" ||
		string(except) != `["2026-12-05","2027-02-06T10:00:00+01:00","2027-03-06T10:00:00+01:00"]` {
		t.Errorf("moved: %v", moved)
	}
}

// A note on a date stands beside it, after what a change made of it, and a calendar carries it in the description of
// an entry of its own for that date; a note on a day that is no date of the series is shown nowhere.
func TestNotesOnDatesOfASeries(t *testing.T) {
	files := maps.Clone(changedFiles)
	files["/sites/demo/events/cafe.yaml"] = append(slices.Clone(changedFiles["/sites/demo/events/cafe.yaml"]),
		[]byte("  teaser: Repair it together.\n  date_notes:\n    2026-12-05: The hall is closed.\n"+
			"    2027-04-03: With sign language.\n    2027-04-04: No date.\n")...)
	env := testEnv(t, files, at("2026-11-20T12:00"), 1)
	env.Lang = "en"
	list, err := env.Events(map[string]any{"source": "/events", "per_page": 5})
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, item := range list.Items {
		notes = append(notes, string(env.DateNote(item)))
	}
	if notes[0] != `<span class="date-note cancelled">Cancelled</span>: <span class="date-note-text">The hall is `+
		`closed.</span>` || notes[1] != "" || notes[4] != `<span class="date-note-text">With sign language.</span>` {
		t.Errorf("notes:\n%s", strings.Join(notes, "\n"))
	}

	cafe, _ := env.Load("/events/cafe")
	ics := icsEnv(t, "https://example.org", files, at("2026-11-20T12:00"))
	out, err := ICalHandler{}.Handle(ics, "ics", cafe)
	if err != nil {
		t.Fatal(err)
	}
	lines := unfold(t, out.Body)
	for _, want := range []string{
		"EXDATE;TZID=Europe/Berlin:20261205T100000",
		"RECURRENCE-ID;TZID=Europe/Berlin:20270403T100000", "DTSTART;TZID=Europe/Berlin:20270403T100000",
		`DESCRIPTION:With sign language.\n\nRepair it together.`,
	} {
		if !has(lines, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(lines, "\n"))
		}
	}
	if n := strings.Count(string(out.Body), "BEGIN:VEVENT"); n != 4 {
		t.Errorf("%d entries, want the series, its two moved dates and the one with a note", n)
	}
}
