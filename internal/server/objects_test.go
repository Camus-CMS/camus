package server_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// clubTypes is a type "club" as the type editor sends it: a name, and an object "office" with a street, a town and a
// list of rooms in it.
const clubTypes = `{"types": {"club": {"title": "Club", "fields": [
  {"name": "name", "label": "Name", "type": "text"},
  {"name": "office", "label": "Office", "type": "object", "fields": [
    {"name": "street", "label": "Street", "type": "text", "required": true},
    {"name": "town", "label": "Town", "type": "text", "translate": false},
    {"name": "rooms", "label": "Rooms", "type": "list", "fields": [
      {"name": "name", "label": "Room", "type": "text"}]}]}]}}, "version": ""}`

const clubYAML = `# Made in the editorial UI (Extensions → Types), which writes this file anew on every change.
types:
  club:
    title: Club
    fields:
      - {name: name, label: Name, type: text}
      - name: office
        label: Office
        type: object
        fields:
          - {name: street, label: Street, type: text, required: true}
          - {name: town, label: Town, type: text, translate: false}
          - name: rooms
            label: Rooms
            type: list
            fields:
              - {name: name, label: Room, type: text}
`

// An administrator makes a type with an object in the type editor: the file of the extension writes it with its fields
// below it. A page holds the object as a mapping: a list in it gets the ids of its entries on saving, a field of it is
// set by its path, as the page does, and publishing checks its fields.
func TestATypeHasAnObjectOfFieldsThatBelongTogether(t *testing.T) {
	site := newEnv(t)
	editorial := site.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/extensions", `{"name": "club", "title": "Club", "sites": ["demo"]}`,
		asAdmin); w.Code != 201 {
		t.Fatalf("make the extension: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/extensions/club/types", clubTypes, asAdmin); w.Code != 200 {
		t.Fatalf("save the types: %d %s", w.Code, w.Body)
	}
	if got := site.read("extensions/club/types.yaml"); got != clubYAML {
		t.Errorf("types.yaml:\n%s\nwant:\n%s", got, clubYAML)
	}

	page := "type: club\ntitle: Club\nfields:\n  name: Lindenhain Club\n  office:\n    street: 12 Linden Road\n" +
		"    rooms:\n      - name: Great hall\n"
	body, _ := json.Marshal(map[string]any{"yaml": page})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/club.yaml", string(body), asEditor); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	got := site.read("sites/demo/club.yaml")
	if !regexp.MustCompile(`\n    rooms:\n      - id: [a-z][a-z0-9]{3,15}\n        name: Great hall\n`).MatchString(got) ||
		!strings.Contains(got, "  office:\n    street: 12 Linden Road\n") {
		t.Errorf("the entry of the list in the object gets an id, the rest stays:\n%s", got)
	}

	patch := `{"set": [{"path": "fields.office.town", "value": "Lindenhain"}]}`
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/club.yaml", patch, asEditor); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if got := site.read("sites/demo/club.yaml"); !strings.Contains(got, "    town: Lindenhain\n") {
		t.Errorf("the town set in the object:\n%s", got)
	}
	if err := site.publishAll(); err != nil {
		t.Errorf("publishable: %v", err)
	}

	patch = `{"set": [{"path": "fields.office.street", "value": ""}]}`
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/club.yaml", patch, asEditor); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if err := site.publishAll(); err == nil || !strings.Contains(err.Error(), `\"Office\": \"Street\" is required`) {
		t.Errorf("publishing names the field of the object that is missing: %v", err)
	}
}
