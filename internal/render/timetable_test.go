package render

import (
	"fmt"
	"strings"
	"testing"
)

func session(title, start, end, place string) []byte {
	yaml := fmt.Sprintf("type: event\ntitle: %s\nfields:\n  start: %q\n", title, start)
	if end != "" {
		yaml += fmt.Sprintf("  end: %q\n", end)
	}
	if place != "" {
		yaml += fmt.Sprintf("  location: %q\n", place)
	}
	return []byte(yaml)
}

// A grid of one item: "Title row/rowEnd col/colEnd", with "wide" when it takes all places.
func cell(item *TimetableItem) string {
	s := fmt.Sprintf("%s %d/%d %d/%d", item.Model.Title, item.Row, item.RowEnd, item.Column, item.ColumnEnd)
	if item.Wide {
		s += " wide"
	}
	return s
}

// The program of two days: a keynote and the breaks alone take the whole width, talks at the same time stand in the
// columns of their rooms, in the order asked for, a workshop spans two rows of talks, a talk without an end takes its
// row, and an event of the whole day stands apart on each of its days.
func TestTimetableHasDaysPlacesAndTimes(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/program/index.yaml":         []byte("type: page\ntitle: Program\n"),
		"/sites/demo/program/day1/keynote.yaml":  session("Keynote", "2027-03-17T09:30", "2027-03-17T10:15", "Main Hall"),
		"/sites/demo/program/day1/break.yaml":    session("Break", "2027-03-17T10:15", "2027-03-17T10:45", ""),
		"/sites/demo/program/day1/a.yaml":        session("Alpha", "2027-03-17T10:45", "2027-03-17T11:30", "Main Hall"),
		"/sites/demo/program/day1/b.yaml":        session("Beta", "2027-03-17T10:45", "2027-03-17T11:30", "Maple Room"),
		"/sites/demo/program/day1/c.yaml":        session("Gamma", "2027-03-17T10:45", "2027-03-17T11:30", "Linden Hall"),
		"/sites/demo/program/day1/workshop.yaml": session("Workshop", "2027-03-17T11:30", "2027-03-17T13:00", "Maple Room"),
		"/sites/demo/program/day1/d.yaml":        session("Delta", "2027-03-17T11:30", "2027-03-17T12:15", "Main Hall"),
		"/sites/demo/program/day1/e.yaml":        session("Epsilon", "2027-03-17T12:15", "", "Main Hall"),
		"/sites/demo/program/day2/closing.yaml":  session("Closing", "2027-03-18T15:00", "2027-03-18T15:45", "Main Hall"),
		"/sites/demo/program/day2/no-room.yaml":  session("Without a room", "2027-03-18T14:00", "2027-03-18T15:00", ""),
		"/sites/demo/program/day2/room.yaml":     session("With a room", "2027-03-18T14:00", "2027-03-18T15:00", "Linden Hall"),
		"/sites/demo/program/exhibition.yaml":    session("Exhibition", "2027-03-17", "2027-03-18", "Foyer"),
		"/sites/demo/program/broken.yaml":        session("Broken", "soon", "", ""),
		"/sites/demo/program/article.yaml":       []byte("type: article\ntitle: No event\nfields:\n  start: \"2027-03-17T10:00\"\n"),
		"/sites/demo/elsewhere/stray.yaml":       session("Elsewhere", "2027-03-17T10:45", "2027-03-17T11:30", "Main Hall"),
	}
	env := testEnv(t, files, at("2027-03-17T10:50"), 1)
	tt, err := env.Timetable(map[string]any{"source": "/program", "places": "Main Hall\nLinden Hall\n\nMaple Room\nGarden"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tt.Days) != 2 || tt.Skipped != 1 {
		t.Fatalf("days %d, skipped %d", len(tt.Days), tt.Skipped)
	}
	first := tt.Days[0]
	if got := first.Date.Format("2006-01-02 15:04 MST"); got != "2027-03-17 00:00 CET" {
		t.Errorf("the day: %s", got)
	}
	var places, times, cells []string
	for _, p := range first.Places {
		places = append(places, fmt.Sprintf("%s %d", p.Name, p.Column))
	}
	for _, tm := range first.Times {
		times = append(times, fmt.Sprintf("%s %d", tm.Time.Format("15:04"), tm.Row))
	}
	for _, item := range first.Items {
		cells = append(cells, cell(item))
	}
	// the rooms in the order asked for (a room without an event of the day is no column); the times of every start and end
	if got := strings.Join(places, ", "); got != "Main Hall 2, Linden Hall 3, Maple Room 4" {
		t.Errorf("places: %s", got)
	}
	if got := strings.Join(times, ", "); got != "09:30 2, 10:15 3, 10:45 4, 11:30 5, 12:15 6, 13:00 7" {
		t.Errorf("times: %s", got)
	}
	want := []string{
		"Keynote 2/3 2/5 wide", "Break 3/4 2/5 wide",
		"Alpha 4/5 2/3", "Gamma 4/5 3/4", "Beta 4/5 4/5",
		"Delta 5/6 2/3", "Workshop 5/7 4/5",
		"Epsilon 6/7 2/3", // no end: until the next time; the workshop still runs, so it keeps its room
	}
	if got := strings.Join(cells, " | "); got != strings.Join(want, " | ") {
		t.Errorf("cells:\n%s\nwant\n%s", got, strings.Join(want, " | "))
	}
	if len(first.AllDay) != 1 || first.AllDay[0].Model.Title != "Exhibition" || len(tt.Days[1].AllDay) != 1 {
		t.Errorf("the exhibition of the whole day stands apart on both of its days: %v %v", first.AllDay, tt.Days[1].AllDay)
	}
	// the state at the time of rendering, as with Events: the talks of 10:45 are running
	if first.Items[2].State != "running" || first.Items[0].State != "past" || first.Items[5].State != "upcoming" {
		t.Errorf("states: %s %s %s", first.Items[2].State, first.Items[0].State, first.Items[5].State)
	}

	// The second day: an event without a place that runs beside another gets a column without a name, last; the
	// closing runs alone.
	second := tt.Days[1]
	places, cells = nil, nil
	for _, p := range second.Places {
		places = append(places, fmt.Sprintf("%q %d", p.Name, p.Column))
	}
	for _, item := range second.Items {
		cells = append(cells, cell(item))
	}
	if got := strings.Join(places, ", "); got != `"Linden Hall" 2, "" 3` {
		t.Errorf("places of the second day: %s", got)
	}
	if got := strings.Join(cells, " | "); got != "With a room 2/3 2/3 | Without a room 2/3 3/4 | Closing 3/4 2/4 wide" {
		t.Errorf("cells of the second day: %s", got)
	}

	// Without places asked for, the order of the first event; a missing folder is an empty timetable.
	tt, _ = testEnv(t, files, at("2027-03-17T10:50"), 1).Timetable(map[string]any{"source": "/program"})
	places = nil
	for _, p := range tt.Days[0].Places {
		places = append(places, p.Name)
	}
	if got := strings.Join(places, ", "); got != "Main Hall, Maple Room, Linden Hall" {
		t.Errorf("places by their first event: %s", got)
	}
	if tt, err := testEnv(t, files, at("2027-03-17T10:50"), 1).Timetable(map[string]any{"source": "/missing"}); err != nil || len(tt.Days) != 0 {
		t.Errorf("a missing folder: %+v %v", tt, err)
	}
}

// The page that shows a timetable is cached only until the next start or end of one of its events.
func TestTimetableValidUntilTheNextChange(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/program/a.yaml": session("Alpha", "2027-03-17T10:45", "2027-03-17T11:30", "Main Hall"),
		"/sites/demo/program/b.yaml": session("Beta", "2027-03-17T11:30", "2027-03-17T12:15", "Main Hall"),
	}
	env := testEnv(t, files, at("2027-03-17T10:50"), 1)
	if _, err := env.Timetable(map[string]any{"source": "/program"}); err != nil {
		t.Fatal(err)
	}
	if until := env.ValidUntil(); !until.Equal(at("2027-03-17T11:30")) {
		t.Errorf("valid until %v", until)
	}
}

// A recurring session is in the timetable on each of its days, in its room beside the others, a cancelled date marked;
// from and to bound its dates.
func TestTimetableHasEveryDateOfASeries(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/program/yoga.yaml": append(session("Yoga", "2027-03-15T08:00", "2027-03-15T09:00", "Garden"),
			[]byte("  repeat: {every: day, count: 5, changes: [{date: 2027-03-17, cancelled: true}]}\n")...),
		"/sites/demo/program/talk.yaml": session("Talk", "2027-03-16T08:30", "2027-03-16T09:30", "Hall"),
		"/sites/demo/program/market.yaml": append(session("Market", "2027-03-15", "", "Yard"),
			[]byte("  repeat: {every: week}\n")...),
	}
	env := testEnv(t, files, at("2027-03-10T12:00"), 1)
	tt, err := env.Timetable(map[string]any{"source": "/program", "to": "2027-03-31"})
	if err != nil {
		t.Fatal(err)
	}
	var days []string
	for _, day := range tt.Days {
		var items []string
		for _, item := range day.Items {
			items = append(items, cell(item))
		}
		for _, item := range day.AllDay {
			items = append(items, item.Model.Title)
		}
		days = append(days, day.Date.Format("01-02")+" "+strings.Join(items, ", "))
	}
	want := "03-15 Yoga 2/3 2/3 wide, Market | 03-16 Yoga 2/4 2/3, Talk 3/5 3/4 | 03-17 Yoga 2/3 2/3 wide | " +
		"03-18 Yoga 2/3 2/3 wide | 03-19 Yoga 2/3 2/3 wide | 03-22 Market | 03-29 Market"
	if got := strings.Join(days, " | "); got != want {
		t.Fatalf("timetable\n%s\nwant\n%s", got, want)
	}
	if cancelled := tt.Days[2].Items[0]; !cancelled.Cancelled || env.DateNote(cancelled) == "" {
		t.Errorf("the cancelled date: %+v", cancelled.Event)
	}
	tt, err = env.Timetable(map[string]any{"source": "/program", "from": "2027-03-18", "to": "2027-03-22"})
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, day := range tt.Days {
		shown = append(shown, day.Date.Format("01-02"))
	}
	if got := strings.Join(shown, " "); got != "03-16 03-18 03-19 03-22" {
		t.Errorf("from and to bound the dates of the series, not the other events: %s", got)
	}
}
