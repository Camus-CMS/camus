package server_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	asLegalLena = as("lena", "editor") // manages the folder /legal of the demo site
	asLegalLuis = as("luis", "editor") // edits it
)

// partEnv: the demo site is open and has a folder /legal with people of its own: lena manages it, luis edits it.
// paul publishes, otto edits. Everything is live.
func partEnv(t *testing.T) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("sites/demo/legal/index.yaml", "type: page\ntitle: Legal\n")
	env.write("sites/demo/old.yaml", "type: page\ntitle: Old\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\n"+
		"parts:\n  /legal: {managers: {users: [lena]}, editors: {users: [luis]}}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	return env, env.handler("editorial")
}

type partFlags struct {
	Changes bool `json:"changes"`
	Parts   []struct {
		Path            string `json:"path"`
		Changes         bool   `json:"changes"`
		Publishes       bool   `json:"publishes"`
		MayChangePeople bool   `json:"may_change_people"`
	} `json:"parts"`
}

func demoParts(t *testing.T, editorial http.Handler, who func(*http.Request)) partFlags {
	t.Helper()
	var sites []struct {
		Name string
		partFlags
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", who), &sites)
	for _, s := range sites {
		if s.Name == "demo" {
			return s.partFlags
		}
	}
	t.Fatal("no demo site")
	return partFlags{}
}

func TestAFolderWithPeopleOfItsOwnIsChangedByThemAlone(t *testing.T) {
	env, editorial := partEnv(t)
	asOtto := as("otto", "editor")

	for _, refused := range []struct {
		method, target, body string
	}{
		{"PUT", "/_camus/api/resources/sites/demo/legal/index.yaml", "type: page\ntitle: Otto\n"},
		{"PUT", "/_camus/api/resources/sites/demo/legal/new.yaml", "type: page\ntitle: Otto\n"},
		{"DELETE", "/_camus/api/resources/sites/demo/legal/index.yaml", ""},
		{"PUT", "/_camus/api/resources/sites/demo/LEGAL/new.yaml", "type: page\ntitle: Otto\n"},
		{
			"PATCH", "/_camus/api/models/sites/demo/legal/index.yaml",
			`{"draft":true,"changes":[{"path":"title","value":"Otto"}]}`,
		},
	} {
		w := do(editorial, refused.method, refused.target, refused.body, asOtto)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "only the people of its part change this") {
			t.Errorf("otto %s %s: %d %s", refused.method, refused.target, w.Code, w.Body)
		}
	}
	if data, err := os.ReadFile(filepath.Join(env.content, "sites/demo/legal/index.yaml")); err != nil ||
		!strings.Contains(string(data), "title: Legal") {
		t.Errorf("the page of the folder: %v %s", err, data)
	}
	if w := do(editorial, "GET", "/_camus/api/models/sites/demo/legal/index.yaml", asOtto); w.Code != 200 {
		t.Errorf("otto reads the page of the folder: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/b.yaml", "type: page\ntitle: B\n", asOtto); w.Code/100 != 2 {
		t.Errorf("otto writes outside the folder: %d %s", w.Code, w.Body)
	}
	for who, name := range map[string]func(*http.Request){"luis": asLegalLuis, "lena": asLegalLena, "admin": asAdmin} {
		if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/legal/"+who+".yaml", "type: page\ntitle: X\n", name); w.Code/100 != 2 {
			t.Errorf("%s writes into the folder: %d %s", who, w.Code, w.Body)
		}
	}

	// what each may do there, for the UI
	for who, want := range map[string][3]bool{ // changes, publishes, names its people
		"otto": {false, false, false}, "luis": {true, false, false}, "lena": {true, true, true},
	} {
		flags := demoParts(t, editorial, as(who, "editor"))
		if !flags.Changes || len(flags.Parts) != 1 || flags.Parts[0].Path != "/legal" {
			t.Fatalf("%s: %+v", who, flags)
		}
		folder := flags.Parts[0]
		if got := [3]bool{folder.Changes, folder.Publishes, folder.MayChangePeople}; got != want {
			t.Errorf("%s in /legal: %v, want %v", who, got, want)
		}
	}
}

// In the page itself, a page of a part with people of its own is editable for them alone; everybody else sees it
// without editing, and the edit info says why (render.EditInfo.Locked).
func TestAPageOfAPartIsEditableInThePageForItsPeopleAlone(t *testing.T) {
	_, editorial := partEnv(t)
	asOtto := as("otto", "editor")
	for _, visit := range []struct {
		who    string
		as     func(*http.Request)
		page   string
		locked bool
	}{
		{"otto", asOtto, "/legal", true},
		{"luis", asLegalLuis, "/legal", false},
		{"admin", asAdmin, "/legal", false},
		{"otto", asOtto, "/old", false},
	} {
		body := do(editorial, "GET", visit.page, visit.as).Body.String()
		info := editInfoOf(t, body)
		if info.Locked != visit.locked || strings.Contains(body, "data-camus-field") == visit.locked {
			t.Errorf("%s on %s: locked %v, editable %v", visit.who, visit.page, info.Locked,
				strings.Contains(body, "data-camus-field"))
		}
	}
}

func TestPublishingASiteLeavesOutThePartsOfOthers(t *testing.T) {
	env, editorial := partEnv(t)
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/legal").Code == 200 && do(live, "GET", "/old").Code == 200 })

	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/legal/index.yaml", "type: page\ntitle: Legal new\n", asLegalLuis); w.Code/100 != 2 {
		t.Fatalf("luis saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo new\n", asPaul); w.Code/100 != 2 {
		t.Fatalf("paul saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/old.yaml", asPaul); w.Code/100 != 2 {
		t.Fatalf("paul deletes: %d %s", w.Code, w.Body)
	}

	// paul publishes the site: all of it but /legal, his deletion with it
	for _, refused := range []string{`{"paths":["/sites/demo/legal"]}`, `{"paths":["/sites/demo/legal/index.yaml"]}`} {
		if w := do(editorial, "POST", "/_camus/api/publish", refused, asPaul); w.Code != 403 {
			t.Errorf("paul publishes %s: %d %s", refused, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["demo"],"message":"demo"}`, asPaul); w.Code != 201 {
		t.Fatalf("paul publishes the demo site: %d %s", w.Code, w.Body)
	}
	eventually(t, "the demo site live", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Demo new") })
	if w := do(live, "GET", "/old"); w.Code != 404 {
		t.Errorf("the deleted page is live: %d", w.Code)
	}
	if body := do(live, "GET", "/legal").Body.String(); strings.Contains(body, "Legal new") {
		t.Error("paul published /legal")
	}

	// lena publishes her folder, and nothing else
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["demo"]}`, asLegalLena); w.Code != 403 {
		t.Errorf("lena publishes the demo site: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/demo/legal"],"message":"legal"}`, asLegalLena); w.Code != 201 {
		t.Fatalf("lena publishes /legal: %d %s", w.Code, w.Body)
	}
	eventually(t, "/legal live", func() bool { return strings.Contains(do(live, "GET", "/legal").Body.String(), "Legal new") })

	// publishing everything leaves the folder to its managers as well
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/legal/index.yaml", "type: page\ntitle: Legal newer\n", asLegalLuis); w.Code/100 != 2 {
		t.Fatalf("luis saves again: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo newer\n", asPaul); w.Code/100 != 2 {
		t.Fatalf("paul saves again: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"everything"}`, asPaul); w.Code != 201 {
		t.Fatalf("paul publishes everything: %d %s", w.Code, w.Body)
	}
	eventually(t, "the demo site live again", func() bool {
		return strings.Contains(do(live, "GET", "/").Body.String(), "Demo newer")
	})
	if strings.Contains(do(live, "GET", "/legal").Body.String(), "Legal newer") {
		t.Error("publishing everything published /legal")
	}
}

func TestTheManagersOfAFolderNameItsEditors(t *testing.T) {
	_, editorial := partEnv(t)
	asNora := as("nora", "editor")
	var people struct {
		Path              string
		Managers, Editors struct{ Users []string }
		Version           string
		ManagersFlag      bool `json:"may_change_managers"`
		EditorsFlag       bool `json:"may_change_editors"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/part-people?path=/Legal/", asLegalLena), &people)
	if people.Path != "/legal" || !people.EditorsFlag || people.ManagersFlag || people.Editors.Users[0] != "luis" ||
		people.Managers.Users[0] != "lena" {
		t.Fatalf("what lena may change: %+v", people)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/legal/nora.yaml", "type: page\ntitle: N\n", asNora); w.Code != 403 {
		t.Fatalf("nora writes before being named: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", `{"path":"/legal","editors":{"users":["luis","nora"]},"version":"`+people.Version+`"}`, asLegalLena); w.Code != 200 {
		t.Fatalf("lena names nora: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/legal/nora.yaml", "type: page\ntitle: N\n", asNora); w.Code/100 != 2 {
		t.Errorf("nora writes once named: %d %s", w.Code, w.Body)
	}
	for _, refused := range []struct {
		body string
		who  func(*http.Request)
		code int
	}{
		{`{"path":"/legal","editors":{"users":["luis"]},"version":"` + people.Version + `"}`, asLegalLena, 409},
		{`{"path":"/legal","managers":{"users":["lena","nora"]}}`, asLegalLena, 403},
		{`{"path":"/legal","editors":{"users":["luis"]}}`, asLegalLuis, 403},
		{`{"path":"/news","editors":{"users":["paul"]}}`, asPaul, 403}, // an open site: only an administrator
		{`{"path":"/news","editors":{"users":["paul"]}}`, asLegalLena, 403},
		{`{"path":"/","editors":{"users":["paul"]}}`, asAdmin, 400},
		{`{"path":"/news/../legal","editors":{"users":["paul"]}}`, asAdmin, 400},
	} {
		if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", refused.body, refused.who); w.Code != refused.code {
			t.Errorf("%s: %d %s", refused.body, w.Code, w.Body)
		}
	}

	// an administrator gives /news people of its own, and takes them away again
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", `{"path":"/news","editors":{"users":["otto"]}}`, asAdmin); w.Code != 200 {
		t.Fatalf("the administrator names the editors of /news: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: page\ntitle: A\n", asPaul); w.Code != 403 {
		t.Errorf("paul writes into /news: %d %s", w.Code, w.Body)
	}
	// saving the site keeps its parts
	if w := do(editorial, "PUT", "/_camus/api/site-store/demo", `{"hosts":["demo.test"],"default":true,"timezone":"Europe/Berlin"}`, asAdmin); w.Code != 200 {
		t.Fatalf("the administrator saves the site: %d %s", w.Code, w.Body)
	}
	if got := demoParts(t, editorial, asAdmin); len(got.Parts) != 2 {
		t.Errorf("the parts after saving the site: %+v", got)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", `{"path":"/news","editors":{"users":[]}}`, asAdmin); w.Code != 200 {
		t.Fatalf("the administrator empties /news: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: page\ntitle: A\n", asPaul); w.Code/100 != 2 {
		t.Errorf("paul writes into /news again: %d %s", w.Code, w.Body)
	}
	if got := demoParts(t, editorial, asAdmin); len(got.Parts) != 1 || got.Parts[0].Path != "/legal" {
		t.Errorf("the parts: %+v", got)
	}
}

// A page and a file with people of their own: only they change them, the metadata of the file too. A part that moves
// takes its people along, also a folder with the parts in it; one that is deleted keeps them, so that only they put
// something there again. Inside a workspace, a part does not move: its people are in the definition of the site.
func TestAPageOrAFileWithPeopleOfItsOwnTakesThemAlong(t *testing.T) {
	env, editorial := partEnv(t)
	asOtto := as("otto", "editor")
	env.write("sites/demo/media/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	for _, named := range []string{
		`{"path":"/old.yaml","editors":{"users":["luis"]}}`,
		`{"path":"/media/logo.svg","managers":{"users":["lena"]}}`,
	} {
		if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", named, asAdmin); w.Code != 200 {
			t.Fatalf("the administrator names %s: %d %s", named, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people",
		`{"path":"/media/_meta/logo.svg.yaml","editors":{"users":["luis"]}}`, asAdmin); w.Code != 400 {
		t.Errorf("people for the metadata of a file: %d %s", w.Code, w.Body)
	}
	writes := func(who func(*http.Request), method, target, body string) int {
		t.Helper()
		return do(editorial, method, target, body, who).Code
	}
	page := "/_camus/api/resources/sites/demo/old.yaml"
	if code := writes(asOtto, "PUT", page, "type: page\ntitle: Otto\n"); code != 403 {
		t.Errorf("otto changes the page: %d", code)
	}
	if code := writes(asLegalLuis, "PUT", page, "type: page\ntitle: Luis\n"); code/100 != 2 {
		t.Errorf("luis changes the page: %d", code)
	}
	meta := "/_camus/api/sites/demo/meta/media/logo.svg"
	if code := writes(asOtto, "PUT", meta, `{"meta":{"alt":"Otto"}}`); code != 403 {
		t.Errorf("otto describes the logo: %d", code)
	}
	if code := writes(asLegalLena, "PUT", meta, `{"meta":{"alt":"The logo"}}`); code/100 != 2 {
		t.Errorf("lena describes the logo: %d", code)
	}
	if code := writes(asOtto, "PUT", "/_camus/api/resources/sites/demo/news/b.yaml", "type: page\ntitle: B\n"); code/100 != 2 {
		t.Errorf("otto writes beside them: %d", code)
	}
	parts := func() string {
		t.Helper()
		var paths []string
		for _, part := range demoParts(t, editorial, asOtto).Parts {
			paths = append(paths, fmt.Sprintf("%s:%v", part.Path, part.Changes))
		}
		return strings.Join(paths, " ")
	}
	if got := parts(); got != "/legal:false /media/logo.svg:false /old.yaml:false" {
		t.Errorf("the parts for otto: %s", got)
	}

	// inside a workspace, a part stays where it is
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "all", "title": "All", "site": "demo", "paths": ["/"], "roles": ["editor"]}`, asAdmin); w.Code != 201 {
		t.Fatalf("the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "all"}`, asLegalLena); w.Code != 200 {
		t.Fatalf("lena enters the workspace: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/legal","target":"/sites/demo/law"}`,
		asLegalLena)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "move it in the working tree") {
		t.Errorf("lena moves /legal inside the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/files/move",
		`{"source":"/sites/demo/legal/index.yaml","target":"/sites/demo/legal/start.yaml","dry_run":true}`, asLegalLena); w.Code != 200 {
		t.Errorf("lena moves a page within /legal inside the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": ""}`, asLegalLena); w.Code != 200 {
		t.Fatalf("lena leaves the workspace: %d %s", w.Code, w.Body)
	}

	// moving: the page, and the folder /legal with a page of its own in it
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people",
		`{"path":"/legal/index.yaml","editors":{"users":["otto"]}}`, asLegalLena); w.Code != 200 {
		t.Fatalf("lena names otto for the page of /legal: %d %s", w.Code, w.Body)
	}
	for _, move := range []struct {
		body string
		who  func(*http.Request)
	}{
		{`{"source":"/sites/demo/old.yaml","target":"/sites/demo/older.yaml"}`, asLegalLuis},
		{`{"source":"/sites/demo/legal","target":"/sites/demo/law"}`, asLegalLena},
	} {
		if w := do(editorial, "POST", "/_camus/api/files/move", move.body, move.who); w.Code != 200 {
			t.Fatalf("%s: %d %s", move.body, w.Code, w.Body)
		}
	}
	if got := parts(); got != "/law:false /law/index.yaml:true /media/logo.svg:false /older.yaml:false" {
		t.Errorf("the parts after the moves: %s", got)
	}
	if !strings.Contains(env.read("site-store/demo.yaml"), "/law/index.yaml:") {
		t.Errorf("the definition:\n%s", env.read("site-store/demo.yaml"))
	}
	for target, want := range map[string]int{
		"/_camus/api/resources/sites/demo/older.yaml":     403, // the page that moved
		"/_camus/api/resources/sites/demo/old.yaml":       204, // its old place is free
		"/_camus/api/resources/sites/demo/law/new.yaml":   403,
		"/_camus/api/resources/sites/demo/law/index.yaml": 204, // otto is its editor
	} {
		if code := writes(asOtto, "PUT", target, "type: page\ntitle: Otto\n"); code != want {
			t.Errorf("otto writes %s: %d, want %d", target, code, want)
		}
	}

	// deleting keeps the people of the place
	if code := writes(asLegalLuis, "DELETE", "/_camus/api/resources/sites/demo/older.yaml", ""); code/100 != 2 {
		t.Fatalf("luis deletes the page: %d", code)
	}
	if code := writes(asOtto, "PUT", "/_camus/api/resources/sites/demo/older.yaml", "type: page\ntitle: Otto\n"); code != 403 {
		t.Errorf("otto puts a page where the deleted one was: %d", code)
	}
}
