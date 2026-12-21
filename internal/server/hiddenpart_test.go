package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var asReader = as("rita", "editor") // reads the hidden folder /team/salaries of the demo site

// hiddenEnv: the demo site has a folder /team/salaries hidden from everybody but its people: lena manages it, luis
// edits it, rita reads it. A page in it refers to /contact, which everybody sees. paul publishes, otto edits.
// Everything is live; extra goes into the configuration before the editorial server starts.
func hiddenEnv(t *testing.T, extra string) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("sites/demo/team/index.yaml", "type: page\ntitle: Team\nfields:\n  body: \"See [the salaries](ref:/team/salaries).\"\n")
	env.write("sites/demo/team/salaries/index.yaml",
		"type: page\ntitle: Salaries\nfields:\n  body: The salary bands of 2026.\n  next: ref:/contact\n")
	env.write("sites/demo/contact.yaml", "type: page\ntitle: Contact\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\n"+
		"parts:\n  /team/salaries:\n    managers: {users: [lena]}\n    editors: {users: [luis]}\n"+
		"    readers: {users: [rita]}\n    hidden: true\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	if extra != "" {
		cfg, err := os.ReadFile(env.cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(env.cfgPath, append(cfg, []byte(extra)...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return env, env.handler("editorial")
}

func TestAHiddenPartIsNotThereForEverybodyElse(t *testing.T) {
	env, editorial := hiddenEnv(t, "")
	asOtto := as("otto", "editor")
	page := "sites/demo/team/salaries/index.yaml"

	// for otto and paul it is not there; its name is not free either
	for who, as := range map[string]func(*http.Request){"otto": asOtto, "paul": asPaul} {
		for _, target := range []string{
			"/_camus/api/resources/" + page,
			"/_camus/api/models/" + page,
			"/_camus/api/history/" + page,
			"/_camus/api/sites/demo/part-people?path=/team/salaries",
		} {
			if w := do(editorial, "GET", target, as); w.Code != 404 {
				t.Errorf("%s reads %s: %d %s", who, target, w.Code, w.Body)
			}
		}
		if w := do(editorial, "GET", "/team/salaries", as); w.Code != 404 {
			t.Errorf("%s sees the page: %d", who, w.Code)
		}
		if w := do(editorial, "GET", "/_camus/api/resources/sites/demo/team/", as); w.Code != 200 ||
			strings.Contains(w.Body.String(), "salaries") {
			t.Errorf("the folder lists the hidden one for %s: %d %s", who, w.Code, w.Body)
		}
	}
	for _, refused := range []struct {
		method, target string
		code           int
	}{
		{"PUT", "/_camus/api/resources/sites/demo/team/salaries/2027.yaml", 409},
		{"PUT", "/_camus/api/resources/sites/demo/team/SALARIES/2027.yaml", 409},
		{"DELETE", "/_camus/api/resources/" + page, 404},
	} {
		w := do(editorial, refused.method, refused.target, "type: page\ntitle: Otto\n", asOtto)
		if w.Code != refused.code || refused.code == 409 && !strings.Contains(w.Body.String(), "not free") {
			t.Errorf("otto %s %s: %d %s", refused.method, refused.target, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/team/salaries/2027.yaml")); err == nil {
		t.Error("the refused page was written")
	}

	// rita reads it, without changing it; luis, lena and the administrator change it
	if w := do(editorial, "GET", "/_camus/api/models/"+page, asReader); w.Code != 200 {
		t.Errorf("rita reads the page: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/"+page, "type: page\ntitle: Rita\n", asReader); w.Code != 403 {
		t.Errorf("rita changes the page: %d %s", w.Code, w.Body)
	}
	for who, as := range map[string]func(*http.Request){"luis": asLegalLuis, "lena": asLegalLena, "admin": asAdmin} {
		target := "/_camus/api/resources/sites/demo/team/salaries/" + who + ".yaml"
		if w := do(editorial, "PUT", target, "type: page\ntitle: X\n", as); w.Code/100 != 2 {
			t.Errorf("%s writes into the hidden folder: %d %s", who, w.Code, w.Body)
		}
	}

	// the parts of the site: otto does not hear of it, rita does
	for who, want := range map[string]int{"otto": 0, "rita": 1, "lena": 1} {
		if got := demoParts(t, editorial, as(who, "editor")); len(got.Parts) != want {
			t.Errorf("the parts for %s: %+v", who, got)
		}
	}
	var people struct {
		Readers struct{ Users []string }
		Hidden  bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/part-people?path=/team/salaries", asLegalLena), &people)
	if !people.Hidden || len(people.Readers.Users) != 1 || people.Readers.Users[0] != "rita" {
		t.Errorf("the people of the hidden folder: %+v", people)
	}

	// the definition of the site names it: only who sees all of the site reads it
	if w := do(editorial, "GET", "/_camus/api/resources/site-store/demo.yaml", asOtto); w.Code != 403 {
		t.Errorf("otto reads the definition: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/resources/site-store/demo.yaml", asAdmin); w.Code != 200 {
		t.Errorf("the administrator reads the definition: %d %s", w.Code, w.Body)
	}

	// the preview of a page says that it leaves out what otto does not see
	if info := editInfoOf(t, do(editorial, "GET", "/team", asOtto).Body.String()); !info.Partial {
		t.Errorf("the preview for otto: %+v", info)
	}
	if info := editInfoOf(t, do(editorial, "GET", "/team", asReader).Body.String()); info.Partial {
		t.Errorf("the preview for rita: %+v", info)
	}
	// a link to it in the text of a page: otto learns neither its title nor its address, only that it is there
	if body := do(editorial, "GET", "/team", asOtto).Body.String(); strings.Contains(body, "Salaries") ||
		!strings.Contains(body, `<a data-camus-unseen data-camus-href="ref:/team/salaries">the salaries</a>`) {
		t.Errorf("the link for otto:\n%s", body)
	}
	if body := do(editorial, "GET", "/team", asReader).Body.String(); !strings.Contains(body, `<a href="/team/salaries"`) {
		t.Errorf("the link for rita:\n%s", body)
	}

	// references to it: which of them otto does not see
	var unseen struct{ Unseen []string }
	decodeJSON(t, do(editorial, "POST", "/_camus/api/sites/demo/unseen",
		`{"refs":["ref:/team/salaries","ref:/team/salaries/#top","ref:/team","/contact"]}`, asOtto), &unseen)
	if strings.Join(unseen.Unseen, " ") != "ref:/team/salaries ref:/team/salaries/#top" {
		t.Errorf("the references otto does not see: %v", unseen.Unseen)
	}
	decodeJSON(t, do(editorial, "POST", "/_camus/api/sites/demo/unseen", `{"refs":["ref:/team/salaries"]}`, asReader), &unseen)
	if len(unseen.Unseen) != 0 {
		t.Errorf("the references rita does not see: %v", unseen.Unseen)
	}
}

// What works on all of a folder that holds a hidden part, or on what such a part refers to, sees all of it or is
// refused; what it reports leaves the hidden pages out.
func TestWhatOttoDoesNotSeeKeepsHimFromWorkingOnAllOfIt(t *testing.T) {
	_, editorial := hiddenEnv(t, "")
	asOtto := as("otto", "editor")

	// the folder around it: otto neither deletes nor moves it
	for _, call := range []struct{ route, body string }{
		{"folders/delete", `{"path":"/sites/demo/team"}`},
		{"files/delete", `{"paths":["/sites/demo/contact.yaml","/sites/demo/team"]}`},
		{"files/move", `{"source":"/sites/demo/team","target":"/sites/demo/crew"}`},
	} {
		w := do(editorial, "POST", "/_camus/api/"+call.route, call.body, asOtto)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "holds parts you do not see") {
			t.Errorf("otto %s: %d %s", call.route, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/team","target":"/sites/demo/crew","dry_run":true}`, asAdmin); w.Code != 200 {
		t.Errorf("the administrator moves it: %d %s", w.Code, w.Body)
	}

	// a page it refers to: otto learns how many pages he does not see refer to it, not which
	w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/contact.yaml", asOtto)
	body := jsonBody(t, w)
	if w.Code != 409 || len(list(body["referenced_by"])) != 0 || body["referenced_unseen"] != float64(1) ||
		strings.Contains(w.Body.String(), "salaries") {
		t.Errorf("otto deletes /contact: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/contact.yaml","target":"/sites/demo/reach.yaml","dry_run":true}`, asOtto)
	if !strings.Contains(w.Body.String(), "1 page(s) you do not see refer to this") || strings.Contains(w.Body.String(), "salaries") {
		t.Errorf("otto moves /contact: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/contact.yaml","target":"/sites/demo/reach.yaml","dry_run":true}`, asReader)
	if w.Code != 200 || strings.Contains(w.Body.String(), "you do not see") {
		t.Errorf("rita moves /contact: %d %s", w.Code, w.Body)
	}
}

// The changes not published yet, the search and the requests: what lies in the hidden part is left out for
// everybody else, and counted where it would change the sum.
func TestTheChangesAndTheSearchLeaveTheHiddenPartOut(t *testing.T) {
	env, editorial := hiddenEnv(t, "approval: {required: true}\n")
	asOtto := as("otto", "editor")
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/team/salaries/index.yaml",
		"type: page\ntitle: Salaries\nfields:\n  body: The salary bands of 2027.\n  next: ref:/contact\n", asLegalLuis); w.Code/100 != 2 {
		t.Fatalf("luis saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/contact.yaml", "type: page\ntitle: Contact us\n", asOtto); w.Code/100 != 2 {
		t.Fatalf("otto saves: %d %s", w.Code, w.Body)
	}

	var diff struct {
		Unseen  int `json:"unseen"`
		Changes []struct{ Path string }
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asOtto), &diff)
	if diff.Unseen != 1 || len(diff.Changes) != 1 || diff.Changes[0].Path != "/sites/demo/contact.yaml" {
		t.Errorf("the changes for otto: %+v", diff)
	}
	diff.Unseen, diff.Changes = 0, nil
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asReader), &diff)
	if diff.Unseen != 0 || len(diff.Changes) != 2 {
		t.Errorf("the changes for rita: %+v", diff)
	}

	var found struct {
		Hits []struct{ Path string }
	}
	eventually(t, "rita finds the hidden page", func() bool {
		decodeJSON(t, do(editorial, "GET", "/_camus/api/search?q=bands", asReader), &found)
		return len(found.Hits) == 1
	})
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search?q=bands", asOtto), &found)
	if len(found.Hits) != 0 {
		t.Errorf("otto finds %+v", found.Hits)
	}

	// a request for the whole site: anna sees it without the hidden page, and does not decide it
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"message":"all"}`, asLegalLena)
	if w.Code != 201 {
		t.Fatalf("lena asks: %d %s", w.Code, w.Body)
	}
	if list := approvalsOf(t, editorial, asAnna); len(list.Open) != 1 || list.Open[0].MayApprove ||
		list.Open[0].Refusal != "unseen" {
		t.Errorf("the requests for anna: %+v", list)
	}
	if list := approvalsOf(t, editorial, asAdmin); len(list.Open) != 1 || !list.Open[0].MayApprove {
		t.Errorf("the requests for the administrator: %+v", list)
	}
	id := approvalsOf(t, editorial, asAdmin).Open[0].ID
	if w := do(editorial, "POST", "/_camus/api/approvals/"+id+"/approve", `{"note":"ok"}`, asAnna); w.Code != 403 {
		t.Errorf("anna approves: %d %s", w.Code, w.Body)
	}
	var changes struct {
		Unseen  int `json:"unseen"`
		Changes []struct{ Path string }
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases/"+id+"/changes", asAnna), &changes)
	if changes.Unseen != 1 || len(changes.Changes) != 1 {
		t.Errorf("the changes of the request for anna: %+v", changes)
	}
	for who, want := range map[string]int{"anna": 404, "admin": 200} {
		as := map[string]func(*http.Request){"anna": asAnna, "admin": asAdmin}[who]
		if w := do(editorial, "GET", "/_camus/preview-release/"+id+"/demo/team/salaries", as); w.Code != want {
			t.Errorf("%s previews the hidden page of the request: %d, want %d", who, w.Code, want)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+id+"/approve", `{"note":"ok"}`, asAdmin); w.Code != 200 {
		t.Fatalf("the administrator approves: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	eventually(t, "the hidden page is live", func() bool {
		return strings.Contains(do(live, "GET", "/team/salaries").Body.String(), "2027")
	})
}

// A preview link shows no more than its maker sees: otto, who does not see the hidden folder, may not link the folder
// around it; rita, who reads it, may, and her link shows it as long as she reads it. Once she no longer does, the link
// leaves it out as well, while it still shows the rest of the folder.
func TestAPreviewLinkShowsNoMoreThanItsMakerSees(t *testing.T) {
	_, editorial := hiddenEnv(t, "")
	team := `{"paths": ["/sites/demo/team"], "days": 1}`
	w := do(editorial, "POST", "/_camus/api/preview-links", team, as("otto", "editor"))
	if w.Code != 403 || !strings.Contains(w.Body.String(), "holds parts you do not see") {
		t.Errorf("otto links the folder around it: %d %s", w.Code, w.Body)
	}

	link := makeLink(t, editorial, team, asReader)
	salaries := link.Base() + "/team/salaries"
	if w := do(editorial, "GET", salaries, browser); w.Code != 200 || !strings.Contains(w.Body.String(), "salary bands") {
		t.Fatalf("the link of rita: %d %s", w.Code, w.Body)
	}
	readers := `{"path":"/team/salaries","readers":{"users":[]}}`
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/part-people", readers, asAdmin); w.Code != 200 {
		t.Fatalf("rita no longer reads it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", salaries, browser); w.Code != 404 || strings.Contains(w.Body.String(), "salary bands") {
		t.Errorf("the link still shows the hidden folder: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", link.Base()+"/team", browser); w.Code != 200 || !strings.Contains(w.Body.String(), "Team") {
		t.Errorf("the rest of the folder: %d %s", w.Code, w.Body)
	}
}

// A workspace of the whole site: what luis changed in the hidden folder is not there for otto, who works in the
// workspace too. He neither sees it among its changes, nor its texts in a merge, nor settles, merges, takes or
// discards it; what would take in all of the workspace, or a folder around it, he may not do.
func TestWhatOttoDoesNotSeeOfAWorkspaceIsNotThereForHim(t *testing.T) {
	env, editorial := hiddenEnv(t, "")
	asLuis, asOtto := as("luis", "editor"), as("otto", "editor")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "all", "title": "All", "site": "demo", "paths": ["/"], "roles": ["editor"]}`, asAdmin); w.Code != 201 {
		t.Fatalf("the workspace: %d %s", w.Code, w.Body)
	}
	for who, as := range map[string]func(*http.Request){"luis": asLuis, "otto": asOtto} {
		if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "all"}`, as); w.Code != 200 {
			t.Fatalf("%s enters the workspace: %d %s", who, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/team/salaries/index.yaml",
		"type: page\ntitle: Salaries\nfields:\n  body: The secret salary bands of 2027.\n  next: ref:/contact\n", asLuis); w.Code/100 != 2 {
		t.Fatalf("luis saves in the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/contact.yaml", "type: page\ntitle: Contact us\n", asOtto); w.Code/100 != 2 {
		t.Fatalf("otto saves in the workspace: %d %s", w.Code, w.Body)
	}
	// the working tree changes the page as well: a conflict to merge
	env.write("sites/demo/team/salaries/index.yaml",
		"type: page\ntitle: Salaries\nfields:\n  body: The salary bands of 2026, revised.\n  next: ref:/contact\n")

	w := do(editorial, "GET", "/_camus/api/workspaces/all/changes", asOtto)
	var changes struct {
		Changes []struct{ Path string }
		Unseen  int `json:"unseen"`
	}
	decodeJSON(t, w, &changes)
	if len(changes.Changes) != 1 || changes.Changes[0].Path != "/sites/demo/contact.yaml" || changes.Unseen != 1 ||
		strings.Contains(w.Body.String(), "salaries") {
		t.Errorf("the changes of the workspace for otto: %s", w.Body)
	}
	if changes := changesOfWorkspace(t, editorial, "all", asLuis); len(changes.Changes) != 2 {
		t.Errorf("the changes of the workspace for luis: %+v", changes)
	}

	salaries := "/sites/demo/team/salaries/index.yaml"
	proposal := "/_camus/api/workspaces/all/merge?path=" + salaries + "&with=tree"
	if w := do(editorial, "GET", proposal, asOtto); w.Code != 404 || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("otto asks how the hidden page merges: %d %s", w.Code, w.Body)
	}
	var state struct{ State string }
	decodeJSON(t, do(editorial, "GET", proposal, asLuis), &state)
	if state.State == "" {
		t.Fatal("luis sees how it merges")
	}
	for _, call := range []struct {
		route, body string
		want        int
	}{
		{"merge", `{"path":"` + salaries + `","with":"tree","state":"` + state.State + `","choices":{"/fields/body":"ours"}}`, 404},
		{"resolve", `{"path":"` + salaries + `","keep":false}`, 404},
		{"discard", `{"paths":["` + salaries + `"]}`, 404},
		{"take", `{"paths":["/sites/demo/team/salaries"]}`, 404},
		{"discard", `{"paths":["/sites/demo/team"]}`, 403},
		{"discard", `{}`, 403},
		{"take", `{}`, 403},
	} {
		if w := do(editorial, "POST", "/_camus/api/workspaces/all/"+call.route, call.body, asOtto); w.Code != call.want ||
			strings.Contains(w.Body.String(), "secret") {
			t.Errorf("otto %s %s: %d %s, want %d", call.route, call.body, w.Code, w.Body, call.want)
		}
	}
	if body := resourceOf(t, editorial, salaries, asLuis); !strings.Contains(body, "secret salary bands of 2027") {
		t.Errorf("luis's change is still there: %s", body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/all/discard", `{"paths":["/sites/demo/contact.yaml"]}`, asOtto); w.Code != 200 {
		t.Errorf("otto discards his own change: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/all/take", `{"overwrite":true}`, asLuis); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"taken":1`) {
		t.Errorf("luis, who sees all of it, takes it: %d %s", w.Code, w.Body)
	}
}

// A partial publish that takes in the hidden folder: otto sees it without the hidden path, which it counts; one of
// the hidden folder alone he does not see.
func TestTheReleasesLeaveTheHiddenPartOut(t *testing.T) {
	env, editorial := hiddenEnv(t, "")
	asOtto := as("otto", "editor")
	env.write("sites/demo/contact.yaml", "type: page\ntitle: Contact us\n")
	env.write("sites/demo/team/salaries/index.yaml", "type: page\ntitle: Salaries\nfields:\n  body: The bands of 2027.\n")
	if w := do(editorial, "POST", "/_camus/api/publish",
		`{"paths":["/sites/demo/contact.yaml","/sites/demo/team/salaries"],"message":"Both"}`, asAdmin); w.Code != 201 {
		t.Fatalf("the administrator publishes both: %d %s", w.Code, w.Body)
	}
	env.write("sites/demo/team/salaries/index.yaml", "type: page\ntitle: Salaries\nfields:\n  body: The bands of 2028.\n")
	if w := do(editorial, "POST", "/_camus/api/publish",
		`{"paths":["/sites/demo/team/salaries"],"message":"The salaries alone"}`, asAdmin); w.Code != 201 {
		t.Fatalf("the administrator publishes the salaries: %d %s", w.Code, w.Body)
	}
	var releases []struct {
		Message string
		Paths   []string
		Unseen  int
	}
	w := do(editorial, "GET", "/_camus/api/releases", asOtto)
	decodeJSON(t, w, &releases)
	if strings.Contains(w.Body.String(), "salaries") || len(releases) < 2 || releases[0].Message != "Both" ||
		!slices.Equal(releases[0].Paths, []string{"/sites/demo/contact.yaml"}) || releases[0].Unseen != 1 {
		t.Errorf("the releases for otto: %s", w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/releases", asReader); !strings.Contains(w.Body.String(), "The salaries alone") {
		t.Errorf("the releases for rita: %s", w.Body)
	}
}

// The entries of a form page in the hidden folder: paul, who publishes the site but does not see the folder, finds
// neither the page among the forms nor its entries, its files or a way to delete them.
func TestTheEntriesOfAFormInTheHiddenPartAreNotThereForPaul(t *testing.T) {
	port, _ := mailServer(t)
	env, editorial := hiddenEnv(t, fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.test, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("sites/demo/team/salaries/apply.yaml", "type: form\ntitle: Apply\nfields:\n  keep: 30\n  inputs:\n"+
		"    - {type: form-input, label: Name, required: true}\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.test"; r.Header.Set("Accept", "text/html") }
	eventually(t, "the form is live", func() bool { return do(live, "GET", "/team/salaries/apply", browser).Code == 200 })
	body := do(live, "GET", "/team/salaries/apply", browser).Body.String()
	stamp, nonce := solveForm(t, body)
	layout := layoutOf(t, body)
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "layout": {layout}, "form-id": {"form"}, "field-0": {"Ada Lovelace"},
	}
	if w := do(live, "POST", "/team/salaries/apply", form.Encode(), asForm, browser); w.Code != 200 {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}

	entries := "/_camus/api/sites/demo/forms/entries?page=/team/salaries/apply"
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms", asPaul); w.Code != 200 || strings.Contains(w.Body.String(), "apply") {
		t.Errorf("the forms for paul: %d %s", w.Code, w.Body)
	}
	for _, call := range []struct{ method, target string }{
		{"GET", entries},
		{"GET", entries + "&format=csv"},
		{"GET", "/_camus/api/sites/demo/forms/file?page=/team/salaries/apply&id=x&n=0"},
		{"DELETE", entries},
	} {
		if w := do(editorial, call.method, call.target, asPaul); w.Code != 404 || strings.Contains(w.Body.String(), "Ada") {
			t.Errorf("paul %s %s: %d %s", call.method, call.target, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", entries, asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), "Ada Lovelace") {
		t.Errorf("the entries for the administrator: %d %s", w.Code, w.Body)
	}
}
