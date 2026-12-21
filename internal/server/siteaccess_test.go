package server_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	asPaul  = as("paul", "editor,publisher") // publishes, but has no part in the blog
	asBerta = as("berta", "editor")          // an editor of the blog
)

// siteAccessEnv: the blog has people of its own (mara manages it, berta edits it), the demo site is open to every
// editor and is called "The Demo Magazine". Everything is live.
func siteAccessEnv(t *testing.T) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nmanagers: {users: [mara]}\neditors: {users: [berta]}\n")
	env.write("site-store/demo.yaml", "title: The Demo Magazine\nhosts: [demo.test]\ndefault: true\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	return env, env.handler("editorial")
}

func siteNames(t *testing.T, editorial http.Handler, who func(*http.Request)) map[string]string {
	t.Helper()
	var sites []struct{ Name, Title string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", who), &sites)
	out := map[string]string{}
	for _, s := range sites {
		out[s.Name] = s.Title
	}
	return out
}

func TestASiteWithPeopleOfItsOwnIsOutOfSightOfEverybodyElse(t *testing.T) {
	env, editorial := siteAccessEnv(t)

	// the selector: a site is called by its title; the blog is there for its people and the administrators
	if got := siteNames(t, editorial, asPaul); len(got) != 1 || got["demo"] != "The Demo Magazine" {
		t.Errorf("paul's sites: %v", got)
	}
	if got := siteNames(t, editorial, asBerta); len(got) != 2 || got["blog"] != "blog" {
		t.Errorf("berta's sites: %v", got)
	}
	if got := siteNames(t, editorial, as("mara", "editor")); len(got) != 2 {
		t.Errorf("mara's sites: %v", got)
	}
	if got := siteNames(t, editorial, asAdmin); len(got) != 2 {
		t.Errorf("the administrator's sites: %v", got)
	}

	// its files, its pages and its definition are not there for paul
	for _, target := range []string{
		"/_camus/api/resources/sites/blog/index.yaml",
		"/_camus/api/models/sites/blog/index.yaml",
		"/_camus/api/resources/site-store/blog.yaml",
		"/_camus/api/history/sites/blog/index.yaml",
		"/_camus/api/sites/blog/pages",
		"/_camus/api/sites/blog/theme",
	} {
		if w := do(editorial, "GET", target, asPaul); w.Code != 404 {
			t.Errorf("paul reads %s: %d %s", target, w.Code, w.Body)
		}
		if w := do(editorial, "GET", target, asBerta); w.Code != 200 {
			t.Errorf("berta reads %s: %d %s", target, w.Code, w.Body)
		}
	}
	// nor in another spelling, which a disk that ignores case would reach (see resource.FS)
	for _, target := range []string{
		"/_camus/api/resources/sites/BLOG/index.yaml",
		"/_camus/api/resources/sites/Blog/",
		"/_camus/api/resources/site-store/BLOG.yaml",
		"/_camus/api/resources/site-store/blog.YAML",
	} {
		if w := do(editorial, "GET", target, asPaul); w.Code != 404 {
			t.Errorf("paul reads %s: %d %s", target, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/resources/sites/", asPaul); w.Code != 200 || strings.Contains(w.Body.String(), "blog") {
		t.Errorf("the folder of the sites lists the blog for paul: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New\n", asPaul); w.Code != 404 {
		t.Errorf("paul writes into the blog: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/blog/new.yaml")); err == nil {
		t.Error("the refused page was written")
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/blog/index.yaml", asPaul); w.Code != 404 {
		t.Errorf("paul deletes in the blog: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New\n", asBerta); w.Code/100 != 2 {
		t.Errorf("berta writes into the blog: %d %s", w.Code, w.Body)
	}

	// nor are its pages on the editorial server, by its host, in the preview or in a release
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asPaul), &rels)
	id := rels[0].ID
	for _, target := range []string{"/", "/_camus/preview/blog/", "/_camus/preview-release/" + id + "/blog/"} {
		if w := do(editorial, "GET", target, asPaul, host("blog.test")); w.Code != 404 {
			t.Errorf("paul sees %s: %d", target, w.Code)
		}
		if w := do(editorial, "GET", target, asBerta, host("blog.test")); w.Code != 200 || !strings.Contains(w.Body.String(), "Blog") {
			t.Errorf("berta sees %s: %d", target, w.Code)
		}
	}
	if w := do(editorial, "GET", "/_camus/open/blog/", asPaul); w.Code != 404 {
		t.Errorf("paul opens the blog: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/open/blog/", asBerta); w.Code != http.StatusSeeOther {
		t.Errorf("berta opens the blog: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/releases/"+id+"/tree?path=/sites/blog", asPaul); w.Code != 404 {
		t.Errorf("paul looks into the blog of a release: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/releases/"+id+"/tree?path=/sites", asPaul); w.Code != 200 || strings.Contains(w.Body.String(), `"blog"`) {
		t.Errorf("the sites of a release list the blog for paul: %d %s", w.Code, w.Body)
	}
	for _, file := range []string{"sites/blog/index.yaml", "site-store/blog.yaml"} {
		target := "/_camus/api/releases/" + id + "/files/" + file
		if w := do(editorial, "GET", target, asPaul); w.Code != 404 {
			t.Errorf("paul reads %s of a release: %d", file, w.Code)
		}
		if w := do(editorial, "GET", target, asBerta); w.Code != 200 {
			t.Errorf("berta reads %s of a release: %d %s", file, w.Code, w.Body)
		}
	}
	// a release makes every site live as it holds it, and the working tree is all of them: not for paul
	if w := do(editorial, "POST", "/_camus/api/releases/"+id+"/activate", `{}`, asPaul); w.Code != 403 {
		t.Errorf("paul activates a release: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/releases/"+id+"/checkout", `{}`, asPaul); w.Code != 403 {
		t.Errorf("paul checks a release out: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"start_site":"blog"}`, asPaul); w.Code/100 == 2 {
		t.Errorf("paul starts in the blog: %d %s", w.Code, w.Body)
	}
}

// A checkout writes every site as the release holds it, and the site definitions with them: only who publishes all
// sites may do it, and it changes no file that only an administrator may change unless an administrator does it.
func TestACheckoutChangesNothingTheEditorMayNotChange(t *testing.T) {
	env := newEnv(t)
	original := "hosts: [demo.test]\ndefault: true\n"
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nmanagers: {users: [anna]}\neditors: {users: [petra]}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	// since then the definition of the demo site was renamed, the home page changed, and the site store took a file
	env.write("site-store/demo.yaml", "title: The Renamed Magazine\n"+original)
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"))
	env.write("site-store/notes.txt", "kept by the administrator")
	editorial := env.handler("editorial")
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asAdmin), &rels)
	checkout := "/_camus/api/releases/" + rels[0].ID + "/checkout"
	unchanged := func(step string) {
		t.Helper()
		if !strings.Contains(env.read("sites/demo/index.yaml"), "Version 2") {
			t.Errorf("%s: the refused checkout wrote the home page", step)
		}
	}

	// petra sees the blog as one of its editors but does not publish it
	if w := do(editorial, "POST", checkout, "", as("petra", "editor,publisher")); w.Code != 403 {
		t.Errorf("petra checks a release out: %d %s", w.Code, w.Body)
	}
	unchanged("petra")
	// anna publishes every site, but only an administrator changes a site definition
	w := do(editorial, "POST", checkout, "", asEditor)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "/site-store/demo.yaml") ||
		strings.Contains(w.Body.String(), "notes.txt") {
		t.Errorf("anna checks out a release with another site definition: %d %s", w.Code, w.Body)
	}
	unchanged("the site definition")
	if !strings.Contains(env.read("site-store/demo.yaml"), "Renamed") {
		t.Error("the refused checkout wrote the site definition")
	}

	// where the release holds the definition as the working tree does, she checks it out, and what the release does
	// not hold stays
	env.write("site-store/demo.yaml", original)
	if w := do(editorial, "POST", checkout, "", asEditor); w.Code != 200 {
		t.Fatalf("anna checks out a release that differs in a page: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(env.read("sites/demo/index.yaml"), "Version 1") || env.read("site-store/notes.txt") == "" {
		t.Errorf("the checkout: %q", env.read("sites/demo/index.yaml"))
	}
	// removing what the release does not hold would remove a file of the site store
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"))
	if w := do(editorial, "POST", checkout+"?prune=true", "", asEditor); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "/site-store/notes.txt") {
		t.Errorf("anna prunes a file of the site store: %d %s", w.Code, w.Body)
	}
	unchanged("the pruned file")

	// an administrator does all of it
	env.write("site-store/demo.yaml", "title: The Renamed Magazine\n"+original)
	if w := do(editorial, "POST", checkout+"?prune=true", "", asAdmin); w.Code != 200 {
		t.Fatalf("the administrator checks out: %d %s", w.Code, w.Body)
	}
	if env.read("site-store/demo.yaml") != original || !strings.Contains(env.read("sites/demo/index.yaml"), "Version 1") {
		t.Errorf("the administrator's checkout: %q", env.read("site-store/demo.yaml"))
	}
	if _, err := os.Stat(filepath.Join(env.content, "site-store/notes.txt")); !os.IsNotExist(err) {
		t.Errorf("the pruned file is still there: %v", err)
	}
}

func TestPublishingEverythingLeavesOutTheSitesOneDoesNotSee(t *testing.T) {
	env, editorial := siteAccessEnv(t)
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", host("blog.test")).Code == 200 })

	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asBerta); w.Code/100 != 2 {
		t.Fatalf("berta saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo new\n", asPaul); w.Code/100 != 2 {
		t.Fatalf("paul saves: %d %s", w.Code, w.Body)
	}

	scopes := func(who func(*http.Request)) []string {
		changes, w := getChanges(t, editorial, "/_camus/api/changes", who)
		if w.Code != 200 {
			t.Fatalf("changes: %d %s", w.Code, w.Body)
		}
		var out []string
		for _, g := range changes.Groups {
			out = append(out, g.Scope)
		}
		for _, c := range changes.Changes {
			if strings.HasPrefix(c.Path, "/sites/blog/") && !slices.Contains(out, "blog page") {
				out = append(out, "blog page")
			}
		}
		return out
	}
	if got := scopes(asPaul); slices.Contains(got, "site:blog") || slices.Contains(got, "blog page") || !slices.Contains(got, "site:demo") {
		t.Errorf("the changes paul sees: %v", got)
	}
	if got := scopes(asBerta); !slices.Contains(got, "site:blog") || !slices.Contains(got, "blog page") {
		t.Errorf("the changes berta sees: %v", got)
	}

	// "publish everything" by paul publishes the demo site; the blog stays as it is live
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"everything"}`, asPaul); w.Code != 201 {
		t.Fatalf("paul publishes: %d %s", w.Code, w.Body)
	}
	eventually(t, "the demo site live", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Demo new") })
	if body := do(live, "GET", "/", host("blog.test")).Body.String(); strings.Contains(body, "Blog new") || !strings.Contains(body, "Blog") {
		t.Errorf("the blog went live by paul: %s", body)
	}
	if got := scopes(asAdmin); !slices.Contains(got, "site:blog") || slices.Contains(got, "site:demo") {
		t.Errorf("what is left to publish: %v", got)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["blog"]}`, asPaul); w.Code != 404 {
		t.Errorf("paul publishes the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/blog/index.yaml"]}`, asPaul); w.Code != 404 {
		t.Errorf("paul publishes a page of the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"blog"}`, asAdmin); w.Code != 201 {
		t.Fatalf("the administrator publishes: %d %s", w.Code, w.Body)
	}
	eventually(t, "the blog live", func() bool {
		return strings.Contains(do(live, "GET", "/", host("blog.test")).Body.String(), "Blog new")
	})
}

func TestTasksAndWorkspacesOfASiteStayWithItsPeople(t *testing.T) {
	_, editorial := siteAccessEnv(t)

	task := taskOf(t, do(editorial, "POST", "/_camus/api/tasks", `{"title":"Tidy up the blog","subject":"/sites/blog/index.yaml"}`, asBerta), 201)
	for _, listed := range tasksOf(t, editorial, "", asPaul) {
		if listed.ID == task.ID {
			t.Error("paul sees the task of the blog")
		}
	}
	if w := do(editorial, "GET", "/_camus/api/tasks/"+task.ID, asPaul); w.Code != 404 {
		t.Errorf("paul reads the task: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/tasks/"+task.ID, asPaul); w.Code != 404 {
		t.Errorf("paul deletes the task: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/tasks", `{"title":"Fremd","subject":"/sites/blog/index.yaml"}`, asPaul); w.Code/100 == 2 {
		t.Errorf("paul makes a task in the blog: %d %s", w.Code, w.Body)
	}

	if w := do(editorial, "POST", "/_camus/api/workspaces", `{"name":"blogteam","site":"blog","paths":["/"],"roles":["editor"]}`, asAdmin); w.Code != 201 {
		t.Fatalf("workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/workspaces", asPaul); strings.Contains(w.Body.String(), "blogteam") {
		t.Errorf("paul sees the workspace of the blog: %s", w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name":"blogteam"}`, asPaul); w.Code/100 == 2 {
		t.Errorf("paul enters it: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces", `{"name":"fremd","site":"blog","paths":["/"],"roles":["editor"]}`, asPaul); w.Code/100 == 2 {
		t.Errorf("paul makes a workspace in the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name":"blogteam"}`, asBerta); w.Code != 200 {
		t.Errorf("berta enters it: %d %s", w.Code, w.Body)
	}
}

func TestTheApprovalRequestsOfASiteStayWithItsPeople(t *testing.T) {
	env, _ := siteAccessEnv(t)
	env.configure("approval: {required: true}\n")
	editorial := env.handler("editorial")

	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asBerta); w.Code/100 != 2 {
		t.Fatalf("berta saves: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"],"message":"new blog"}`, asBerta)
	if w.Code != 201 {
		t.Fatalf("berta asks: %d %s", w.Code, w.Body)
	}
	var asked struct{ ID string }
	decodeJSON(t, w, &asked)

	if list := approvalsOf(t, editorial, asPaul); len(list.Open) != 0 {
		t.Errorf("paul sees the request of the blog: %+v", list)
	}
	if list := approvalsOf(t, editorial, asAdmin); len(list.Open) != 1 {
		t.Errorf("the administrator sees it: %+v", list)
	}
	if w := do(editorial, "GET", "/_camus/api/approvals/"+asked.ID, asPaul); w.Code != 404 {
		t.Errorf("paul looks at it: %d %s", w.Code, w.Body)
	}
	for _, action := range []string{"approve", "reject"} {
		if w := do(editorial, "POST", "/_camus/api/approvals/"+asked.ID+"/"+action, `{"note":"fremd"}`, asPaul); w.Code != 404 {
			t.Errorf("paul may %s it: %d %s", action, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asPaul); w.Code != 404 {
		t.Errorf("paul asks for the blog: %d %s", w.Code, w.Body)
	}
	// paul's request of everything holds the demo site alone: the blog stays out of it
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo new\n", asPaul); w.Code/100 != 2 {
		t.Fatalf("paul saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"dry_run":true}`, asPaul); w.Code != 200 ||
		strings.Contains(w.Body.String(), "/sites/blog/") || !strings.Contains(w.Body.String(), "/sites/demo/index.yaml") {
		t.Errorf("paul's request of everything: %d %s", w.Code, w.Body)
	}
}

var (
	asMara = as("mara", "editor")           // a manager of the blog
	asOtto = as("otto", "editor,publisher") // publishes, and works in the blog as one of its editors
)

type siteFlags struct {
	Publishes       bool `json:"publishes"`
	Restricted      bool `json:"restricted"`
	MayChangePeople bool `json:"may_change_people"`
}

func flagsOf(t *testing.T, editorial http.Handler, who func(*http.Request)) map[string]siteFlags {
	t.Helper()
	var sites []struct {
		Name string
		siteFlags
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", who), &sites)
	out := map[string]siteFlags{}
	for _, s := range sites {
		out[s.Name] = s.siteFlags
	}
	return out
}

// managersOttoEnv: siteAccessEnv, with otto among the editors of the blog.
func managersOttoEnv(t *testing.T) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nmanagers: {users: [mara]}\neditors: {users: [berta, otto]}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	return env, env.handler("editorial")
}

func TestTheManagersOfASitePublishIt(t *testing.T) {
	env, editorial := managersOttoEnv(t)
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", host("blog.test")).Code == 200 })

	if got := flagsOf(t, editorial, asMara); !got["blog"].Publishes || !got["blog"].Restricted || got["demo"].Publishes {
		t.Errorf("mara publishes the blog, not the demo site: %+v", got)
	}
	if got := flagsOf(t, editorial, asOtto); got["blog"].Publishes || !got["demo"].Publishes {
		t.Errorf("otto, a publisher, publishes the demo site, not the blog: %+v", got)
	}

	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asBerta); w.Code/100 != 2 {
		t.Fatalf("berta saves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo new\n", asOtto); w.Code/100 != 2 {
		t.Fatalf("otto saves: %d %s", w.Code, w.Body)
	}
	for _, refused := range []struct {
		body string
		who  func(*http.Request)
	}{
		{`{"sites":["blog"]}`, asOtto},
		{`{"paths":["/sites/blog/index.yaml"]}`, asOtto},
		{`{"sites":["demo"]}`, asMara},
		{`{"paths":["/library"]}`, asMara},
		{`{"sites":["blog"]}`, asBerta},
	} {
		if w := do(editorial, "POST", "/_camus/api/publish", refused.body, refused.who); w.Code != 403 {
			t.Errorf("publish %s: %d %s", refused.body, w.Code, w.Body)
		}
	}
	// "publish everything" by otto leaves out the blog he sees but does not publish; by mara, all but the blog
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"everything by otto"}`, asOtto); w.Code != 201 {
		t.Fatalf("otto publishes: %d %s", w.Code, w.Body)
	}
	eventually(t, "the demo site live", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Demo new") })
	if strings.Contains(do(live, "GET", "/", host("blog.test")).Body.String(), "Blog new") {
		t.Error("otto published the blog")
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Demo newer\n", asOtto); w.Code/100 != 2 {
		t.Fatalf("otto saves again: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"everything by mara"}`, asMara); w.Code != 201 {
		t.Fatalf("mara publishes: %d %s", w.Code, w.Body)
	}
	eventually(t, "the blog live", func() bool {
		return strings.Contains(do(live, "GET", "/", host("blog.test")).Body.String(), "Blog new")
	})
	if strings.Contains(do(live, "GET", "/").Body.String(), "Demo newer") {
		t.Error("mara published the demo site")
	}

	// who sees the pages of the blog, its settings, its visitors: its managers
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/access", `{"access":["authenticated"]}`, asOtto); w.Code != 403 {
		t.Errorf("otto protects the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/access", `{"access":["authenticated"]}`, asMara); w.Code != 200 {
		t.Errorf("mara protects the blog: %d %s", w.Code, w.Body)
	}
	for who, want := range map[string]bool{"mara": true, "otto": false} {
		var got struct {
			MayChange bool `json:"may_change"`
		}
		decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/blog/access", as(who, "editor,publisher")), &got)
		if got.MayChange != want {
			t.Errorf("%s may change who sees the blog: %v", who, got.MayChange)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme/settings", `{"settings":{}}`, asOtto); w.Code != 403 {
		t.Errorf("otto sets the settings of the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/theme/settings", `{"settings":{}}`, asMara); w.Code != 403 {
		t.Errorf("mara sets the settings of the demo site: %d %s", w.Code, w.Body)
	}

	// workspaces: who publishes a site sets them up
	if w := do(editorial, "POST", "/_camus/api/workspaces", `{"name":"ottos","site":"blog","paths":["/"],"users":["otto"]}`, asOtto); w.Code != 403 {
		t.Errorf("otto sets up a workspace of the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces", `{"name":"maras","site":"blog","paths":["/"],"users":["berta"]}`, asMara); w.Code != 201 {
		t.Errorf("mara sets up a workspace of the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/workspaces", asOtto); strings.Contains(w.Body.String(), `"maras"`) {
		t.Errorf("otto, an editor of the blog but no member, looks into its workspace: %s", w.Body)
	}

	// a release makes every site live: not for who does not publish all of them
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asOtto), &rels)
	if w := do(editorial, "POST", "/_camus/api/releases/"+rels[len(rels)-1].ID+"/activate", `{}`, asOtto); w.Code != 403 {
		t.Errorf("otto activates a release: %d %s", w.Code, w.Body)
	}
}

func TestTheManagersOfASiteNameItsEditors(t *testing.T) {
	_, editorial := managersOttoEnv(t)
	var people struct {
		Managers, Editors struct{ Users []string }
		Version           string
		ManagersFlag      bool `json:"may_change_managers"`
		EditorsFlag       bool `json:"may_change_editors"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/blog/people", asMara), &people)
	if !people.EditorsFlag || people.ManagersFlag || len(people.Editors.Users) != 2 || people.Managers.Users[0] != "mara" {
		t.Fatalf("what mara may change: %+v", people)
	}
	if got := flagsOf(t, editorial, asMara); !got["blog"].MayChangePeople || got["demo"].MayChangePeople {
		t.Errorf("mara names the editors of the blog alone: %+v", got)
	}
	nora := as("nora", "editor")
	if _, ok := siteNames(t, editorial, nora)["blog"]; ok {
		t.Fatal("nora sees the blog before being named")
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"editors":{"users":["berta","nora"]},"version":"`+people.Version+`"}`, asMara); w.Code != 200 {
		t.Fatalf("mara names nora: %d %s", w.Code, w.Body)
	}
	if _, ok := siteNames(t, editorial, nora)["blog"]; !ok {
		t.Error("nora does not see the blog")
	}
	if _, ok := siteNames(t, editorial, asOtto)["blog"]; ok {
		t.Error("otto still sees the blog")
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"editors":{"users":["berta"]},"version":"`+people.Version+`"}`, asMara); w.Code != 409 {
		t.Errorf("a stale version: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"managers":{"users":["mara","nora"]}}`, asMara); w.Code != 403 {
		t.Errorf("mara names managers: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"editors":{"users":["berta"]}}`, asBerta); w.Code != 403 {
		t.Errorf("berta names editors: %d %s", w.Code, w.Body)
	}
	// an open site has no managers: only an administrator gives it people
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/people", `{"editors":{"users":["otto"]}}`, asOtto); w.Code != 403 {
		t.Errorf("otto closes the demo site: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"managers":{"users":["nora"]},"editors":{"users":[]}}`, asAdmin); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"managers":{"users":["nora"]`) {
		t.Errorf("the administrator names the managers: %d %s", w.Code, w.Body)
	}
	if _, ok := siteNames(t, editorial, asMara)["blog"]; ok {
		t.Error("mara still sees the blog")
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/people", `{"managers":{"users":[]}}`, asAdmin); w.Code != 200 {
		t.Errorf("the administrator opens the blog: %d %s", w.Code, w.Body)
	}
	if _, ok := siteNames(t, editorial, asPaul)["blog"]; !ok {
		t.Error("the open blog is there for everybody")
	}
}

func TestTheManagersOfASiteDecideAboutItsRequests(t *testing.T) {
	env, _ := managersOttoEnv(t)
	env.configure("approval: {required: true}\n")
	editorial := env.handler("editorial")

	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asBerta); w.Code/100 != 2 {
		t.Fatalf("berta saves: %d %s", w.Code, w.Body)
	}
	// berta submits everything she changed: the blog alone, so that mara decides
	w := do(editorial, "POST", "/_camus/api/approvals", `{"message":"everything"}`, asBerta)
	if w.Code != 201 {
		t.Fatalf("berta asks: %d %s", w.Code, w.Body)
	}
	var asked struct{ ID string }
	decodeJSON(t, w, &asked)
	if list := approvalsOf(t, editorial, asMara); len(list.Open) != 1 || !list.Open[0].MayApprove {
		t.Fatalf("mara may approve: %+v", list)
	}
	if list := approvalsOf(t, editorial, asOtto); len(list.Open) != 1 || list.Open[0].MayApprove {
		t.Errorf("otto, an editor of the blog, may not: %+v", list)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+asked.ID+"/approve", "", asOtto); w.Code != 403 {
		t.Errorf("otto approves: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+asked.ID+"/approve", "", asMara); w.Code != 200 {
		t.Errorf("mara approves: %d %s", w.Code, w.Body)
	}
}

// What is published of the blog stays with those who see it: paul learns nothing of a release of it, of its going live
// or of its being prepared, while a release of everything is his as well. A waiting request he does not see that holds
// some of his changes, the checks before publishing and submitting name by its time alone.
func TestWhatIsPublishedOfASiteStaysWithWhoSeesIt(t *testing.T) {
	env, editorial := siteAccessEnv(t)
	asMara := as("mara", "editor")
	env.write("sites/blog/index.yaml", "type: page\ntitle: Blog changed\n")
	w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["blog"],"message":"Blog: the secret merger"}`, asMara)
	if w.Code != 201 {
		t.Fatalf("mara publishes the blog: %d %s", w.Code, w.Body)
	}
	var blogRelease struct{ ID string }
	decodeJSON(t, w, &blogRelease)

	// the administrator schedules changes of both sites
	env.write("sites/blog/index.yaml", "type: page\ntitle: Blog changed again\n")
	env.write("sites/demo/index.yaml", "type: page\ntitle: Demo changed\n")
	at := time.Now().Add(48 * time.Hour).Truncate(time.Second).Format(time.RFC3339)
	w = do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/demo/index.yaml","/sites/blog/index.yaml"],`+
		`"message":"Admin: the plan for the blog","live_at":"`+at+`"}`, asAdmin)
	if w.Code != 201 {
		t.Fatalf("the administrator schedules: %d %s", w.Code, w.Body)
	}

	// paul publishes everything he sees
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\n")
	for _, check := range []string{"/_camus/api/publish", "/_camus/api/approvals"} {
		w := do(editorial, "POST", check, `{"dry_run":true}`, asPaul)
		if body := w.Body.String(); w.Code != 200 || strings.Contains(body, "the plan for the blog") ||
			strings.Contains(body, `"by":"root"`) || !strings.Contains(body, `"unseen":true`) {
			t.Errorf("the check of %s names the request paul does not see by its time alone: %d %s", check, w.Code, body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin); !strings.Contains(w.Body.String(), "the plan for the blog") {
		t.Errorf("the administrator sees the request in the check: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"Paul: everything"}`, asPaul); w.Code != 201 {
		t.Fatalf("paul publishes: %d %s", w.Code, w.Body)
	}

	for _, list := range []string{"/_camus/api/releases", "/_camus/api/activations", "/_camus/api/preparations"} {
		w := do(editorial, "GET", list, asPaul)
		if body := w.Body.String(); w.Code != 200 || strings.Contains(body, "secret merger") ||
			strings.Contains(body, blogRelease.ID) || strings.Contains(body, "the plan for the blog") ||
			strings.Contains(body, "/sites/blog") || !strings.Contains(body, "Paul: everything") && list != "/_camus/api/activations" {
			t.Errorf("%s for paul: %d %s", list, w.Code, body)
		}
		if w := do(editorial, "GET", list, asAdmin); !strings.Contains(w.Body.String(), blogRelease.ID) {
			t.Errorf("%s for the administrator: %d %s", list, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/preparations/"+blogRelease.ID, asPaul); w.Code != 404 {
		t.Errorf("paul asks for the preparation of the blog: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/preparations/"+blogRelease.ID, asMara); w.Code != 200 {
		t.Errorf("mara asks for the preparation of the blog: %d %s", w.Code, w.Body)
	}
}
