package server_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// The extension Talks in three versions: in 2.0.0 the room of a talk is its hall, the photo of a speaker card its
// image, its account is gone, its size "big" is "large" and it has a layout it needs; 3.0.0 requires a note on a talk,
// which no change fills.
const (
	talksV1 = "types:\n  talk:\n    title: Talk\n    fields:\n      - {name: room, label: Room, type: text}\n" +
		"elements:\n  speaker-card:\n    title: Speaker card\n    fields:\n" +
		"      - {name: name, label: Name, type: text}\n      - {name: photo, label: Photo, type: text}\n" +
		"      - {name: twitter, label: Account, type: text}\n" +
		"      - {name: size, label: Size, type: select, options: [small, big]}\n"
	talksV2 = "types:\n  talk:\n    title: Talk\n    fields:\n      - {name: hall, label: Hall, type: text}\n" +
		"    changes:\n      - {since: 2.0.0, rename: {room: hall}}\n" +
		"elements:\n  speaker-card:\n    title: Speaker card\n    fields:\n" +
		"      - {name: name, label: Name, type: text}\n      - {name: image, label: Image, type: text}\n" +
		"      - {name: size, label: Size, type: select, options: [small, large]}\n" +
		"      - {name: layout, label: Layout, type: select, required: true, options: [cards, list]}\n" +
		"    changes:\n      - {since: 2.0.0, rename: {photo: image}, remove: [twitter], values: {size: {big: large}}," +
		" fill: {layout: cards}}\n"
	openingTalk = "type: talk\ntitle: Opening\nfields:\n  room: Hall A # the big one\n  elements:\n" +
		"    - {type: speaker-card, name: Ada, photo: ada.jpg, twitter: \"@ada\", size: big}\n"
)

// talksV3 is 2.0.0 with a note that a talk requires.
var talksV3 = strings.Replace(talksV2, "type: text}\n    changes:",
	"type: text}\n      - {name: note, label: Note, type: text, required: true}\n    changes:", 1)

func talksZip(version, types string) string {
	return zipOf(map[string]string{
		"talks/extension.yaml": "title: Talks\nversion: " + version + "\n",
		"talks/types.yaml":     types,
	})
}

// An update of an extension says what it does to the pages of the sites that use it and asks first; then it brings
// them and their drafts into the shape of the new version, where they stand. A page that comes in an older shape later
// is a hint, which an editor clears; an update that leaves pages failing at publishing says which.
func TestAnUpdateOfAnExtensionMigratesThePagesOfItsSites(t *testing.T) {
	env := newEnv(t)
	env.write("extensions/talks/extension.yaml", "title: Talks\nversion: 1.0.0\n")
	env.write("extensions/talks/types.yaml", talksV1)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [talks]\n")
	env.write("sites/demo/talks/opening.yaml", openingTalk)
	editorial := env.handler("editorial")
	upload := func(body, query string) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/extensions/talks"+query, body, asAdmin)
	}

	// an editor has a draft of the page, begun from it as it is now
	info := editInfoOf(t, do(editorial, "GET", "/talks/opening", asEditor).Body.String())
	code, res := elementsCall(t, editorial, map[string]any{
		"path": "/sites/demo/talks/opening.yaml", "list": "fields.elements", "op": "insert", "index": 1,
		"draft": true, "version": info.Version, "element": map[string]any{"type": "text", "body": "From the draft"},
	})
	if code != 200 || res["draft"] != true {
		t.Fatalf("a draft: %d %v", code, res)
	}

	var refusal struct {
		Code    string
		Reasons []string
	}
	answer := upload(talksZip("2.0.0", talksV2), "")
	if answer.Code != 409 || json.NewDecoder(answer.Body).Decode(&refusal) != nil || refusal.Code != "confirm" ||
		len(refusal.Reasons) != 1 || !strings.HasPrefix(refusal.Reasons[0],
		"1 page changes into the shape of this version, as its changes say: /sites/demo/talks/opening.yaml") {
		t.Fatalf("the update asks first: %d %+v", answer.Code, refusal)
	}
	if env.read("sites/demo/talks/opening.yaml") != openingTalk || !strings.Contains(
		env.read("extensions/talks/types.yaml"), "room") {
		t.Fatal("nothing changed before it was confirmed")
	}
	w := do(editorial, "PUT", "/_camus/api/extensions/talks?confirm=true", talksZip("2.0.0", talksV2), asAdmin)
	var done struct {
		Migrated struct{ Pages, Drafts int }
	}
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &done) != nil || done.Migrated.Pages != 1 ||
		done.Migrated.Drafts != 1 {
		t.Fatalf("the update: %d %s", w.Code, w.Body)
	}
	want := "type: talk\ntitle: Opening\nfields:\n  hall: Hall A # the big one\n  elements:\n" +
		"    - {type: speaker-card, name: Ada, image: ada.jpg, size: large, layout: cards}\n"
	if got := env.read("sites/demo/talks/opening.yaml"); got != want {
		t.Errorf("the page migrated:\n%s\nwant:\n%s", got, want)
	}
	// the draft, migrated as well, is saved without a conflict, with what it added
	if code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/talks/opening.yaml"}); code != 200 {
		t.Fatalf("saving the draft: %d %v", code, res)
	}
	if got := env.read("sites/demo/talks/opening.yaml"); !strings.Contains(got, "From the draft") ||
		!strings.Contains(got, "hall: Hall A") || strings.Contains(got, "room") || strings.Contains(got, "twitter") {
		t.Errorf("the draft saved:\n%s", got)
	}

	// the same version again is compatible with the pages: it asks nothing
	if answer := upload(talksZip("2.0.0", talksV2), ""); answer.Code != 201 {
		t.Errorf("a compatible update: %d", answer.Code)
	}

	// a page in the older shape that comes later is a hint, until an editor migrates it
	env.write("sites/demo/talks/closing.yaml", "type: talk\ntitle: Closing\nfields:\n  room: Hall B\n")
	older := func() []map[string]any {
		var listed struct{ Hints []map[string]any }
		decodeJSON(t, do(editorial, "GET", "/_camus/api/hints?site=demo", asEditor), &listed)
		var out []map[string]any
		for _, hint := range listed.Hints {
			if hint["kind"] == "older" {
				out = append(out, hint)
			}
		}
		return out
	}
	if hints := older(); len(hints) != 1 || hints[0]["subject"] != "/sites/demo/talks/closing.yaml" ||
		!strings.Contains(toJSON(hints[0]["edits"]), `"change":"rename","field":"room"`) {
		t.Fatalf("the hint: %v", hints)
	}
	w = do(editorial, "POST", "/_camus/api/migrate", `{"path": "/sites/demo/talks/closing.yaml"}`, asEditor)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"changed":true`) ||
		env.read("sites/demo/talks/closing.yaml") != "type: talk\ntitle: Closing\nfields:\n  hall: Hall B\n" {
		t.Fatalf("migrating the page: %d %s", w.Code, w.Body)
	}
	if hints := older(); len(hints) != 0 {
		t.Errorf("the hint is gone: %v", hints)
	}
	if w := do(editorial, "POST", "/_camus/api/migrate", `{"path": "/sites/demo/talks/none.yaml"}`, asEditor); w.Code != 404 {
		t.Errorf("a page that is not there: %d", w.Code)
	}

	// an update that leaves pages failing at publishing says which
	answer = upload(talksZip("3.0.0", talksV3), "")
	if answer.Code != 409 || json.NewDecoder(answer.Body).Decode(&refusal) != nil || len(refusal.Reasons) != 1 ||
		!strings.HasPrefix(refusal.Reasons[0], "2 pages would fail at publishing until changed: ") ||
		!strings.Contains(refusal.Reasons[0], `"Note" is required`) {
		t.Fatalf("a breaking update: %d %+v", answer.Code, refusal)
	}
}

func toJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// A retired type makes no new pages and a retired element is added no more; the pages that have one keep it, and are
// saved as before.
func TestARetiredTypeOrElementMakesNoNewOnes(t *testing.T) {
	env := newEnv(t)
	env.write("extensions/talks/extension.yaml", "title: Talks\nversion: 2.0.0\n")
	env.write("extensions/talks/types.yaml", strings.Replace(strings.Replace(talksV2,
		"  talk:\n    title: Talk\n", "  talk:\n    title: Talk\n    retired: true\n", 1),
		"  speaker-card:\n    title: Speaker card\n", "  speaker-card:\n    title: Speaker card\n    retired: true\n", 1))
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [talks]\n")
	env.write("sites/demo/talks/opening.yaml", "type: talk\ntitle: Opening\nfields:\n  hall: A\n  elements:\n"+
		"    - {type: speaker-card, name: Ada, layout: cards}\n")
	editorial := env.handler("editorial")

	create := `{"create": true, "yaml": "type: talk\ntitle: Closing\n"}`
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/talks/closing.yaml", create, asEditor); w.Code != 422 ||
		!strings.Contains(w.Body.String(), `the type \"talk\" is retired`) {
		t.Errorf("a new page of a retired type: %d %s", w.Code, w.Body)
	}
	info := editInfoOf(t, do(editorial, "GET", "/talks/opening", asEditor).Body.String())
	insert := func(element string) (int, map[string]any) {
		return elementsCall(t, editorial, map[string]any{
			"path": "/sites/demo/talks/opening.yaml", "list": "fields.elements", "op": "insert", "index": 1,
			"version": info.Version, "element": map[string]any{"type": element, "name": "Bo", "body": "Hello"},
		})
	}
	if code, res := insert("speaker-card"); code != 422 || !strings.Contains(toJSON(res), "is retired") {
		t.Errorf("a new retired element: %d %v", code, res)
	}
	if code, res := insert("text"); code != 200 {
		t.Errorf("an element that is not retired, beside a retired one: %d %v", code, res)
	}
	saved := `{"yaml": "type: talk\ntitle: Opening again\nfields:\n  hall: B\n"}`
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/talks/opening.yaml", saved, asEditor); w.Code != 200 {
		t.Errorf("a page of a retired type is saved as before: %d %s", w.Code, w.Body)
	}
}
