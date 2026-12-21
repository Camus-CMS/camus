package server_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func asMember(r *http.Request) {
	r.Header.Set("X-Auth-Request-User", "mia")
	r.Header.Set("X-Auth-Request-Groups", "member")
}

func asBoard(r *http.Request) {
	r.Header.Set("X-Auth-Request-User", "bert")
	r.Header.Set("X-Auth-Request-Groups", "board")
}

// A protected area of a site, as the metadata set it up: a folder for everybody signed in with a public exception and
// a stricter folder in it, a protected file, and the live server keeping to it.
func protectedSite(t *testing.T) *env {
	t.Helper()
	env := newEnv(t)
	env.write("sites/demo/intern/index.yaml", "type: page\ntitle: Internal\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [authenticated]\n")
	env.write("sites/demo/intern/minutes.yaml", "type: page\ntitle: Minutes\nfields: {body: secret}\n")
	env.write("sites/demo/intern/notice.yaml", "type: page\ntitle: Notice\nmeta: {access: [public]}\n")
	env.write("sites/demo/intern/plan.pdf", "%PDF-1.4\n")
	env.write("sites/demo/intern/_meta/plan.pdf.yaml", "access: [treasury]\n")
	env.write("sites/demo/intern/board/_meta/_folder.yaml", "access: [board]\n")
	env.write("sites/demo/intern/board/meeting.yaml", "type: page\ntitle: Meeting\n")
	return env
}

func TestTheLiveServerKeepsToTheAccessOfThePages(t *testing.T) {
	env := protectedSite(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	cases := []struct {
		path string
		who  opt
		want int
	}{
		{"/news/a", nil, http.StatusOK},
		{"/intern", nil, http.StatusUnauthorized},
		{"/intern/minutes", nil, http.StatusUnauthorized},
		{"/intern/minutes.json", nil, http.StatusUnauthorized},
		{"/intern/missing", nil, http.StatusUnauthorized}, // says nothing about what is there
		{"/intern/notice", nil, http.StatusOK},
		{"/intern/minutes", asMember, http.StatusOK},
		{"/intern/plan.pdf", asMember, http.StatusForbidden},
		{"/intern/board/meeting", asMember, http.StatusForbidden},
		{"/intern/board/meeting", asBoard, http.StatusOK},
		{"/intern/board/meeting", asAdmin, http.StatusOK},
	}
	for _, tc := range cases {
		w := do(live, "GET", tc.path)
		if tc.who != nil {
			w = do(live, "GET", tc.path, tc.who)
		}
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.path, w.Code, tc.want)
		}
		if w.Code == http.StatusOK && tc.who != nil && !strings.HasPrefix(w.Header().Get("Cache-Control"), "private") {
			t.Errorf("%s is protected and must not be cached for everybody: %q", tc.path, w.Header().Get("Cache-Control"))
		}
	}

	// the whole site, in its settings
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nmeta: {access: [authenticated]}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the site is protected", func() bool { return do(live, "GET", "/news/a").Code == 401 })
	if w := do(live, "GET", "/news/a", asMember); w.Code != http.StatusOK {
		t.Errorf("signed in: %d", w.Code)
	}
	if w := do(live, "GET", "/intern/notice"); w.Code != http.StatusOK {
		t.Errorf("an exception stays one: %d", w.Code)
	}
}

// Only a publisher may change who may see a page, a file or a folder; an editor works on protected pages all the same.
func TestOnlyAPublisherChangesTheAccess(t *testing.T) {
	env := protectedSite(t)
	editorial := env.handler("editorial")
	put := func(path string, meta map[string]any, who opt) (int, map[string]any) {
		var current map[string]any
		decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/meta"+path, asEditor), &current)
		data, _ := json.Marshal(map[string]any{"meta": meta, "version": current["version"]})
		w := do(editorial, "PUT", "/_camus/api/sites/demo/meta"+path, string(data), who)
		return w.Code, jsonBody(t, w)
	}
	if code, res := put("/intern", map[string]any{"tags": []any{"Club"}}, asBen); code != 403 ||
		res["code"] != "access_needs_publisher" {
		t.Errorf("an editor drops the setting of a folder: %d %v", code, res)
	}
	if code, res := put("/intern", map[string]any{"access": []any{"authenticated"}, "tags": []any{"Club"}},
		asBen); code != 200 {
		t.Errorf("an editor tags a protected folder: %d %v", code, res)
	}
	if code, res := put("/news", map[string]any{"access": []any{"member"}}, asBen); code != 403 {
		t.Errorf("an editor protects a folder: %d %v", code, res)
	}
	if code, res := put("/news", map[string]any{"access": "member"}, asEditor); code != 422 {
		t.Errorf("a setting that is no list: %d %v", code, res)
	}
	if code, res := put("/news", map[string]any{"access": []any{"member"}}, asEditor); code != 200 {
		t.Errorf("a publisher protects a folder: %d %v", code, res)
	}

	// a page: the form sends what the page says, the setting included
	var doc map[string]any
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/intern/notice.yaml", asBen), &doc)
	page := doc["data"].(map[string]any)
	page["title"] = "New notice"
	data, _ := json.Marshal(map[string]any{"data": page, "version": doc["version"]})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/intern/notice.yaml", string(data), asBen); w.Code != 200 {
		t.Errorf("an editor edits a page with a setting: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/intern/notice.yaml", asBen), &doc)
	page = doc["data"].(map[string]any)
	delete(page["meta"].(map[string]any), "access")
	data, _ = json.Marshal(map[string]any{"data": page, "version": doc["version"]})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/intern/notice.yaml", string(data), asBen); w.Code != 403 {
		t.Errorf("an editor takes the exception away: %d %s", w.Code, w.Body)
	}

	// the whole site
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/access", `{"access":["authenticated"]}`, asBen); w.Code != 403 {
		t.Errorf("an editor protects the site: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/access", `{"access":["authenticated"]}`, asEditor); w.Code != 200 {
		t.Errorf("a publisher protects the site: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/_site.yaml"); !strings.Contains(got, "access:") {
		t.Errorf("the site settings hold it: %s", got)
	}

	var overview struct {
		Settings []struct {
			Path, Kind string
			Access     []string
		}
		Roles     []string
		MayChange bool `json:"may_change"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/access", asBen), &overview)
	var paths []string
	for _, setting := range overview.Settings {
		paths = append(paths, setting.Kind+" "+setting.Path)
	}
	want := "site /,folder /intern,folder /intern/board,page /intern/notice,file /intern/plan.pdf,folder /news"
	if strings.Join(paths, ",") != want || overview.MayChange || strings.Join(overview.Roles, ",") != "board,member,treasury" {
		t.Errorf("the overview: %v %+v", paths, overview)
	}
	var one map[string]any
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/access?path=/intern/minutes", asBen), &one)
	if above := one["above"].(map[string]any); one["own"] != nil || above["from"] != "/intern" {
		t.Errorf("a page that inherits: %v", one)
	}
}

// What a move or a copy would show to more people: an editor may not do it, a publisher is told.
func TestMovingOutOfAProtectedAreaNeedsAPublisher(t *testing.T) {
	env := protectedSite(t)
	editorial := env.handler("editorial")
	move := `{"source":"/sites/demo/intern/minutes.yaml","target":"/sites/demo/news/minutes.yaml"}`
	w := do(editorial, "POST", "/_camus/api/files/move", move, asBen)
	res := jsonBody(t, w)
	if w.Code != http.StatusConflict || !strings.Contains(strings.Join(strs(res["conflicts"]), " "),
		"only a publisher may make /news/minutes visible to public (now: authenticated)") {
		t.Fatalf("an editor moves a page out: %d %v", w.Code, res)
	}
	copyIn := `{"source":"/sites/demo/news/a.yaml","target":"/sites/demo/intern/a.yaml"}`
	if w := do(editorial, "POST", "/_camus/api/files/copy", copyIn, asBen); w.Code != http.StatusOK {
		t.Errorf("an editor copies a page into the protected area: %d %s", w.Code, w.Body)
	}
	rename := `{"source":"/sites/demo/intern","target":"/sites/demo/club"}`
	if w := do(editorial, "POST", "/_camus/api/files/move", rename, asBen); w.Code != http.StatusOK {
		t.Fatalf("an editor renames the protected folder, which takes its setting along: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(env.read("sites/demo/club/_meta/_folder.yaml"), "authenticated") {
		t.Error("the setting went along")
	}
	move = `{"source":"/sites/demo/club/minutes.yaml","target":"/sites/demo/news/minutes.yaml"}`
	w = do(editorial, "POST", "/_camus/api/files/move", move, asEditor)
	res = jsonBody(t, w)
	if w.Code != http.StatusOK || !strings.Contains(strings.Join(strs(res["warnings"]), " "),
		"/news/minutes will be visible to public (now: authenticated)") {
		t.Errorf("a publisher moves it out and is told: %d %v", w.Code, res)
	}
}

// The settings of access in "_meta" change only with what they describe: whoever moves, copies or deletes them alone,
// or writes them as a file, would take a setting away from a folder that stays, or put one onto another, past the
// check of a publisher; a publisher is refused as well, and changes them in the metadata of the folder.
func TestTheMetadataGoOnlyWithWhatTheyDescribe(t *testing.T) {
	env := protectedSite(t)
	editorial := env.handler("editorial")
	attempts := []struct{ method, path, body string }{
		{"POST", "/_camus/api/files/move",
			`{"source":"/sites/demo/intern/_meta/_folder.yaml","target":"/sites/demo/intern/folder.txt"}`},
		{"POST", "/_camus/api/files/move", `{"source":"/sites/demo/intern/_meta","target":"/sites/demo/news/_meta"}`},
		{"POST", "/_camus/api/files/move", `{"source":"/sites/demo/intern/_META","target":"/sites/demo/news/archive"}`},
		{"POST", "/_camus/api/files/copy",
			`{"source":"/sites/demo/intern/board/_meta","target":"/sites/demo/news/_meta"}`},
		{"POST", "/_camus/api/files/copy",
			`{"source":"/sites/demo/intern/plan.pdf","target":"/sites/demo/news/_meta/plan.pdf"}`},
		{"POST", "/_camus/api/folders/delete", `{"path":"/sites/demo/intern/_meta"}`},
		{"POST", "/_camus/api/files/delete", `{"paths":["/sites/demo/intern/_meta/_folder.yaml"]}`},
		{"POST", "/_camus/api/folders", `{"path":"/sites/demo/news/_meta"}`},
		{"PUT", "/_camus/api/resources/sites/demo/intern/_meta/_folder.yaml", "tags: [Club]\n"},
		{"DELETE", "/_camus/api/resources/sites/demo/intern/_meta/_folder.yaml", ""},
	}
	for _, who := range []opt{asBen, asEditor} {
		for _, attempt := range attempts {
			w := do(editorial, attempt.method, attempt.path, attempt.body, who)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "cannot be written, copied") {
				t.Errorf("%s %s %s: %d %s", attempt.method, attempt.path, attempt.body, w.Code, w.Body)
			}
		}
	}
	if got := env.read("sites/demo/intern/_meta/_folder.yaml"); got != "access: [authenticated]\n" {
		t.Errorf("the setting of the folder: %q", got)
	}
	if got := env.read("sites/demo/intern/board/_meta/_folder.yaml"); got != "access: [board]\n" {
		t.Errorf("the setting of the folder in it: %q", got)
	}

	// nor in another spelling of a page, which a disk that ignores case would take for the page (see resource.FS)
	notice := env.read("sites/demo/intern/notice.yaml")
	for _, spelling := range []string{"notice.YAML", "NOTICE.yaml"} {
		do(editorial, "PUT", "/_camus/api/resources/sites/demo/intern/"+spelling, "type: page\ntitle: Notice\n", asBen)
	}
	if got := env.read("sites/demo/intern/notice.yaml"); got != notice {
		t.Errorf("the exception of a page: %q", got)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/news/_meta")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a setting came onto another folder: %v", err)
	}

	// with what they describe they go along: a file and its metadata, a folder and its own
	move := `{"source":"/sites/demo/intern/plan.pdf","target":"/sites/demo/intern/board/plan.pdf"}`
	if w := do(editorial, "POST", "/_camus/api/files/move", move, asBen); w.Code != http.StatusOK {
		t.Fatalf("an editor moves a file deeper in: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/intern/board/_meta/plan.pdf.yaml"); got != "access: [treasury]\n" {
		t.Errorf("the metadata of the file went along: %q", got)
	}
	board := `{"path":"/sites/demo/intern/board"}`
	if w := do(editorial, "POST", "/_camus/api/folders/delete", board, asBen); w.Code != http.StatusOK {
		t.Errorf("an editor deletes a folder with its setting: %d %s", w.Code, w.Body)
	}
}

// The overview of changes (and so the approval) names what other people may see than on the live site: a folder that
// lost its setting, and a page that moved out of a protected folder.
func TestTheChangesNameWhatOthersMaySee(t *testing.T) {
	env := protectedSite(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	env.write("sites/demo/intern/board/_meta/_folder.yaml", "access: [authenticated]\n")
	move := `{"source":"/sites/demo/intern/minutes.yaml","target":"/sites/demo/news/minutes.yaml"}`
	if w := do(editorial, "POST", "/_camus/api/files/move", move, asEditor); w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	var diff struct {
		Access []struct {
			Site, Path, From string
			Before, After    []string
			Looser           bool
		}
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asEditor), &diff)
	var got []string
	for _, change := range diff.Access {
		got = append(got, change.Site+" "+change.Path+" "+change.From+" "+strings.Join(change.Before, ",")+"→"+
			strings.Join(change.After, ","))
		if !change.Looser {
			t.Errorf("both are looser: %+v", change)
		}
	}
	want := "demo /intern/board/meeting  board→authenticated|" +
		"demo /news/minutes /intern/minutes authenticated→public"
	if strings.Join(got, "|") != want {
		t.Errorf("access changes:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
}

func strs(v any) []string {
	var out []string
	for _, item := range list(v) {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// An overview, its JSON and its feed name a protected article only to whom may open it; what they get is theirs and
// is kept apart from what visitors get.
func TestListsLeaveOutWhatTheVisitorMayNotSee(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: News\nfields:\n  source: /news\n")
	env.write("sites/demo/news/secret.yaml", "type: article\ntitle: Secret article\nmeta: {access: [member]}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news", site).Code == http.StatusOK })

	for _, path := range []string{"/news", "/news.json", "/news.rss"} {
		member := do(live, "GET", path, site, asMember) // first, so that it would be what the cache holds
		if !strings.Contains(member.Body.String(), "Secret article") ||
			member.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s for a member: %q\n%s", path, member.Header().Get("Cache-Control"), member.Body)
		}
		for name, who := range map[string]opt{"a visitor": site, "a member of the board": asBoard} {
			w := do(live, "GET", path, site, who)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Article A") ||
				strings.Contains(w.Body.String(), "Secret article") {
				t.Errorf("%s for %s: %d\n%s", path, name, w.Code, w.Body)
			}
		}
		if w := do(live, "GET", path, site); !strings.HasPrefix(w.Header().Get("Cache-Control"), "public") {
			t.Errorf("%s for a visitor stays public: %q", path, w.Header().Get("Cache-Control"))
		}
	}
}
