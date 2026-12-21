package server_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// referringEnv: the demo site has two venues, the town hall and the library, and events that name them as their venue
// page: the concert the town hall, the reading the library, the dance none; a meeting in the hidden part /events/secret
// the town hall too, and a party in the part /events/club, which only luis edits. The town hall has a German
// translation. The extension Conference of the test brings talks with up to two speakers, one at least, and speakers
// with the field sessions, the other end of them.
func referringEnv(t *testing.T) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n"+
		"parts:\n  /events/secret: {editors: {users: [luis]}, hidden: true}\n"+
		"  /events/club: {editors: {users: [luis]}}\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [conf]\n")
	env.write("extensions/conf/extension.yaml", "title: Conf\nversion: 1.0.0\ndescription: Talks.\n")
	env.write("extensions/conf/types.yaml", `types:
  talk:
    title: Talk
    fields:
      - {name: speakers, label: Speakers, type: references, only: page, types: [speaker], min: 1, max: 2, required: true}
  speaker:
    title: Speaker
    fields:
      - {name: role, label: Role, type: text}
      - {name: sessions, label: Sessions, type: referring, of: talk.speakers}
`)
	env.write("sites/demo/venues/hall.yaml", "type: venue\ntitle: Town hall\nfields:\n  locality: Lindenhain\n")
	env.write("sites/demo/venues/library.yaml", "type: venue\ntitle: Library\nfields:\n  locality: Lindenhain\n")
	env.write("sites/demo/de/venues/hall.yaml",
		"type: venue\ntitle: Rathaus\nmeta: {translation_of: ref:/venues/hall}\nfields:\n  locality: Lindenhain\n")
	event := func(title, more string) string {
		return "type: event\ntitle: " + title + "\nfields:\n  start: 2027-07-12T19:00\n" + more
	}
	env.write("sites/demo/events/concert.yaml", event("Summer concert",
		"  venue: [ref:/venues/hall]\n  location: Town hall\n"))
	env.write("sites/demo/events/reading.yaml", event("Reading",
		"  venue: [ref:/venues/library]\n  location: Reading room\n"))
	env.write("sites/demo/events/dance.yaml", event("Dance", ""))
	env.write("sites/demo/events/secret/meeting.yaml", event("Meeting", "  venue: [ref:/venues/hall]\n"))
	env.write("sites/demo/events/club/party.yaml", event("Party", ""))
	env.write("sites/demo/speakers/ada.yaml", "type: speaker\ntitle: Ada\n")
	env.write("sites/demo/speakers/bo.yaml", "type: speaker\ntitle: Bo\n")
	env.write("sites/demo/speakers/cy.yaml", "type: speaker\ntitle: Cy\n")
	env.write("sites/demo/talks/one.yaml", "type: talk\ntitle: Talk one\nfields:\n  speakers: [ref:/speakers/ada]\n")
	env.write("sites/demo/talks/two.yaml",
		"type: talk\ntitle: Talk two\nfields:\n  speakers: [ref:/speakers/bo, ref:/speakers/cy]\n")
	return env, env.handler("editorial")
}

// referringAnswer is what the API says of the other end of a field.
type referringAnswer struct {
	Of struct {
		Type, Field, Label string
		Max                *float64
	}
	Pages    []struct{ Path, URL, Title string }
	Original string
	Changed  bool
	Page     *struct{ Path, Title string }
	Replaced *struct{ Path, Title string }
}

func (answer referringAnswer) titles() string {
	var out []string
	for _, page := range answer.Pages {
		out = append(out, page.Title)
	}
	return strings.Join(out, ", ")
}

// referring asks for the other end of the field of a page, or changes it (body); it returns the code and the answer.
func referring(
	t *testing.T, editorial http.Handler, page, field, body string, as ...any,
) (int, referringAnswer, string) {
	t.Helper()
	method, target := "GET", "/_camus/api/referring?path="+page+"&field="+field
	args := as
	if body != "" {
		method, target = "POST", "/_camus/api/referring"
		args = append([]any{`{"path":"` + page + `","field":"` + field + `",` + body + `}`}, as...)
	}
	w := do(editorial, method, target, args...)
	var answer referringAnswer
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, answer, w.Body.String()
}

// A venue shows the events whose venue page it is, by their titles, but for those in a part one does not see;
// adding one there makes it the venue page of the event, in the event, which takes the name of the venue where it has
// none, and what named another venue names this one instead; removing one leaves the event without one. A translation
// shares the events of its original and changes none.
func TestTheEventsOfAVenueAreChangedFromTheVenue(t *testing.T) {
	env, ed := referringEnv(t)
	hall := "/sites/demo/venues/hall.yaml"

	asOtto := as("otto", "editor")
	code, answer, body := referring(t, ed, hall, "events", "", asOtto)
	if code != http.StatusOK || answer.titles() != "Summer concert" ||
		answer.Of.Type != "event" || answer.Of.Field != "venue" || answer.Of.Label != "Venue page" ||
		answer.Of.Max == nil || *answer.Of.Max != 1 || answer.Pages[0].URL != "/events/concert" {
		t.Fatalf("the events of the town hall: %d %s", code, body)
	}
	if code, answer, body := referring(t, ed, hall, "events", "", as("luis", "editor")); code != http.StatusOK ||
		answer.titles() != "Meeting, Summer concert" {
		t.Errorf("luis sees the meeting too: %d %s", code, body)
	}

	// the dance takes the town hall, and its name
	code, answer, body = referring(t, ed, hall, "events", `"add":"ref:/events/dance"`, asEditor)
	if code != http.StatusOK || !answer.Changed || answer.titles() != "Dance, Summer concert" {
		t.Fatalf("adding the dance: %d %s", code, body)
	}
	namesHall := regexp.MustCompile(`venue:\W+ref:/venues/hall\W`)
	if dance := env.read("sites/demo/events/dance.yaml"); !namesHall.MatchString(dance) ||
		!strings.Contains(dance, "location: Town hall") {
		t.Errorf("the dance:\n%s", dance)
	}
	// the reading moves from the library, and keeps the name it has
	code, answer, body = referring(t, ed, hall, "events", `"add":"/sites/demo/events/reading.yaml"`, asEditor)
	if code != http.StatusOK || answer.titles() != "Dance, Reading, Summer concert" || answer.Replaced == nil ||
		answer.Replaced.Title != "Library" {
		t.Fatalf("adding the reading: %d %s", code, body)
	}
	if reading := env.read("sites/demo/events/reading.yaml"); !namesHall.MatchString(reading) ||
		strings.Contains(reading, "library") || !strings.Contains(reading, "location: Reading room") {
		t.Errorf("the reading:\n%s", reading)
	}
	if code, answer, _ := referring(t, ed, "/sites/demo/venues/library.yaml", "events", "", asEditor); code != 200 ||
		answer.titles() != "" {
		t.Errorf("the library has no events left: %+v", answer)
	}
	// the German concert is the concert, which names the town hall already
	env.write("sites/demo/de/events/concert.yaml",
		"type: event\ntitle: Sommerkonzert\nmeta: {translation_of: ref:/events/concert}\nfields:\n  start: 2027-07-12T19:00\n")
	code, answer, body = referring(t, ed, hall, "events", `"add":"ref:/de/events/concert"`, asEditor)
	if code != http.StatusOK || answer.Changed || answer.Page == nil || answer.Page.Title != "Summer concert" {
		t.Errorf("adding the German concert: %d %s", code, body)
	}
	// the concert leaves; leaving again changes nothing
	code, answer, body = referring(t, ed, hall, "events", `"remove":"/sites/demo/events/concert.yaml"`, asEditor)
	if code != http.StatusOK || !answer.Changed || answer.titles() != "Dance, Reading" {
		t.Fatalf("removing the concert: %d %s", code, body)
	}
	if concert := env.read("sites/demo/events/concert.yaml"); strings.Contains(concert, "venue") ||
		!strings.Contains(concert, "location: Town hall") {
		t.Errorf("the concert:\n%s", concert)
	}
	if code, answer, body := referring(t, ed, hall, "events", `"remove":"ref:/events/concert"`, asEditor); code != 200 ||
		answer.Changed {
		t.Errorf("removing it again: %d %s", code, body)
	}

	// what may not be written, seen or named is refused
	for _, refused := range []struct {
		what, body string
		as         any
		code       int
	}{
		{"the party in the part of luis", `"add":"ref:/events/club/party"`, asOtto, 403},
		{"the meeting nobody but luis sees", `"add":"ref:/events/secret/meeting"`, asOtto, 404},
		{"a page that is not there", `"add":"ref:/events/gone"`, asEditor, 404},
		{"a page of another type", `"add":"ref:/venues/library"`, asEditor, 422},
		{"two pages at once", `"add":"ref:/events/dance","remove":"ref:/events/reading"`, asEditor, 400},
	} {
		if code, _, body := referring(t, ed, hall, "events", refused.body, refused.as); code != refused.code {
			t.Errorf("%s: %d %s", refused.what, code, body)
		}
	}
	if code, _, body := referring(t, ed, hall, "nothing", "", asEditor); code != 404 {
		t.Errorf("a field the venue does not have: %d %s", code, body)
	}

	// the German town hall shows the events of the town hall, and changes none
	german := "/sites/demo/de/venues/hall.yaml"
	if code, answer, body := referring(t, ed, german, "events", "", asEditor); code != 200 ||
		answer.titles() != "Dance, Reading" || answer.Original != hall {
		t.Errorf("the events of the German town hall: %d %s", code, body)
	}
	if code, _, body := referring(t, ed, german, "events", `"add":"ref:/events/concert"`, asEditor); code != 409 ||
		!strings.Contains(body, `"conflict":"translation"`) {
		t.Errorf("adding to the translation: %d %s", code, body)
	}
}

// A speaker is added to a talk at the end of its speakers, as many as it may have, and removed where it keeps one at
// least; a page of a type without the speakers shows them by their kind, as references.
func TestASpeakerIsAddedToTalksAsTheirFieldAllows(t *testing.T) {
	env, ed := referringEnv(t)
	ada := "/sites/demo/speakers/ada.yaml"

	if code, answer, body := referring(t, ed, ada, "sessions", `"add":"ref:/talks/two"`, asEditor); code != 422 ||
		!strings.Contains(body, `"page":"Talk two","refused":"full"`) || answer.Changed {
		t.Errorf("a talk with two speakers already: %d %s", code, body)
	}
	if code, _, body := referring(t, ed, ada, "sessions", `"remove":"ref:/talks/one"`, asEditor); code != 422 ||
		!strings.Contains(body, `"page":"Talk one","refused":"needed"`) {
		t.Errorf("the only speaker of a talk: %d %s", code, body)
	}
	if code, _, body := referring(t, ed, "/sites/demo/speakers/bo.yaml", "sessions", `"add":"ref:/talks/one"`,
		asEditor); code != 200 {
		t.Fatalf("bo speaks in talk one too: %d %s", code, body)
	}
	if one := env.read("sites/demo/talks/one.yaml"); !regexp.MustCompile(`ref:/speakers/ada\W+ref:/speakers/bo`).
		MatchString(one) {
		t.Errorf("talk one, bo after ada:\n%s", one)
	}
	if code, answer, body := referring(t, ed, ada, "sessions", `"remove":"ref:/talks/one"`, asEditor); code != 200 ||
		answer.titles() != "" {
		t.Errorf("ada leaves talk one, which keeps bo: %d %s", code, body)
	}

	// the page of bo lists his talks as the references of a field are shown
	w := do(ed, "GET", "/speakers/bo", asEditor)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Sessions") ||
		!strings.Contains(w.Body.String(), "Talk one") || !strings.Contains(w.Body.String(), "Talk two") {
		t.Errorf("the page of bo: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "GET", "/speakers/ada", asEditor); strings.Contains(w.Body.String(), "Sessions") {
		t.Errorf("the page of ada, who has no talks left: %s", w.Body)
	}
}
