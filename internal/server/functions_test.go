package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A site names a path of its own for the functions of the live server: they answer there on its hosts, a protected
// page sends a visitor there, and /-/ is a folder of its content like any other. A host that names no site has the
// probes below /-/ whatever the default site names, another site keeps /-/, and nothing of the live server lies below
// /_camus/.
func TestTheFunctionsOfASiteLieBelowThePathItNames(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@blog.test, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test]\n")
	env.write("site-store/blog.yaml", "hosts: [blog.test]\ndefault: true\nfunctions_prefix: /_site/\n")
	env.write("sites/blog/-/notes.yaml", "type: page\ntitle: Notes on dashes\n")
	env.write("sites/blog/members/index.yaml", "type: page\ntitle: Members only\n")
	env.write("sites/blog/members/_meta/_folder.yaml", "access: [member]\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	blog := func(r *http.Request) { r.Host = "blog.test"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", blog).Header().Get("X-Camus-Release") != "" })

	if w := do(live, "GET", "/_site/account/", blog); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `action="/_site/account/"`) {
		t.Errorf("the account forms below the path of the site: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/members/", blog); w.Code != http.StatusFound ||
		!strings.HasPrefix(w.Header().Get("Location"), "/_site/account/?next=") {
		t.Errorf("a protected page sends a visitor below the path of the site: %d %v", w.Code, w.Header())
	}
	if w := do(live, "GET", "/-/notes", blog); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Notes on dashes") {
		t.Errorf("/-/ is a folder of the site: %d\n%s", w.Code, w.Body)
	}
	for _, address := range []string{"/-/account/", "/-/readyz"} {
		if w := do(live, "GET", address, blog); w.Code != http.StatusNotFound {
			t.Errorf("%s on the site with a path of its own: %d", address, w.Code)
		}
	}
	if w := do(live, "GET", "/_site/readyz", blog); w.Code != http.StatusOK {
		t.Errorf("the probe below the path of the site: %d", w.Code)
	}
	if w := do(live, "GET", "/-/account/", host("demo.test")); w.Code != http.StatusOK {
		t.Errorf("another site keeps /-/: %d", w.Code)
	}
	for _, probe := range []string{"/-/readyz", "/-/healthz"} { // Kubernetes asks for the address of the pod
		if w := do(live, "GET", probe, host("10.0.0.7")); w.Code != http.StatusOK {
			t.Errorf("%s on an address: %d", probe, w.Code)
		}
	}
	for _, old := range []string{"/_camus/readyz", "/_camus/healthz", "/_camus/account/", "/_camus/subscribe"} {
		if w := do(live, "GET", old, host("demo.test")); w.Code != http.StatusNotFound {
			t.Errorf("%s on the live server: %d", old, w.Code)
		}
	}
}

// The editorial server keeps the folder of the functions free: it refuses a new page there, changes one that lies
// there already, and refuses a path of the functions whose folder holds content.
func TestTheEditorialServerKeepsThePathOfTheFunctionsFree(t *testing.T) {
	env := newEnv(t)
	env.write("sites/blog/visitors/old.yaml", "type: page\ntitle: Older than the path\n")
	env.write("sites/blog/-/kept.yaml", "type: page\ntitle: Kept\n")
	editorial := env.handler("editorial")

	w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/-/new.yaml", "type: page\ntitle: New\n", asAdmin)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"behind_functions"`) {
		t.Errorf("a new page below /-/: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "PUT", "/_camus/api/resources/sites/blog/-/kept.yaml", "type: page\ntitle: Kept, changed\n", asAdmin)
	if w.Code >= 300 {
		t.Errorf("a page that lies there already is changed: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/minus/new.yaml", "type: page\ntitle: New\n", asAdmin); w.Code >= 300 {
		t.Errorf("a page elsewhere: %d %s", w.Code, w.Body)
	}

	w = do(editorial, "PUT", "/_camus/api/site-store/blog", `{"hosts":["blog.test"],"functions_prefix":"/visitors/"}`, asAdmin)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"behind_functions"`) ||
		!strings.Contains(w.Body.String(), "/visitors") {
		t.Errorf("a path of the functions that would hide content: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "PUT", "/_camus/api/site-store/blog", `{"hosts":["blog.test"],"functions_prefix":"/_site/"}`, asAdmin)
	if w.Code != http.StatusOK || !strings.Contains(env.read("site-store/blog.yaml"), "functions_prefix: /_site/") {
		t.Fatalf("a free path of the functions: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "PUT", "/_camus/api/resources/sites/blog/_site/new.yaml", "type: page\ntitle: New\n", asAdmin)
	if w.Code != http.StatusConflict {
		t.Errorf("a new page below the path the site names: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/-/new.yaml", "type: page\ntitle: New\n", asAdmin); w.Code >= 300 {
		t.Errorf("/-/ is free on a site with a path of its own: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "PUT", "/_camus/api/site-store/blog", `{"hosts":["blog.test"],"functions_prefix":"/-/"}`, asAdmin)
	if w.Code != http.StatusConflict {
		t.Errorf("back to /-/, where content lies now: %d %s", w.Code, w.Body)
	}
}
