package server_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

type hintAnswer struct {
	Kind     string `json:"kind"`
	Key      string `json:"key"`
	Subject  string `json:"subject"`
	Lang     string `json:"lang"`
	Original string `json:"original"`
	Ref      string `json:"ref"`
	Error    string `json:"error"`
	Expired  bool   `json:"expired"`
	// of a link to what goes off the net
	OfflineAt   string `json:"offline_at"`
	OfflineFrom string `json:"offline_from"`
	Offline     bool   `json:"offline"`
	Task        *struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"task"`
	Dismissed *struct {
		User string `json:"user"`
	} `json:"dismissed"`
	SubjectInfo *struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
	} `json:"subject_info"`
}

func hintsOf(t *testing.T, h http.Handler, query string) (hints, dismissed []hintAnswer) {
	t.Helper()
	var out struct{ Hints, Dismissed []hintAnswer }
	w := do(h, "GET", "/_camus/api/hints"+query, asEditor)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("hints%s: %d %s", query, w.Code, w.Body)
	}
	return out.Hints, out.Dismissed
}

// keys lists the hints as "kind key subject", in the order the API gives them.
func keys(hints []hintAnswer) string {
	out := make([]string, 0, len(hints))
	for _, h := range hints {
		out = append(out, h.Key+" "+h.Subject)
	}
	return strings.Join(out, "\n")
}

// A site in two languages whose news should be in English as well: the hints name what is lacking, the most urgent
// first: a broken link, a page that cannot be read, rights that expired, an image without a description, a translation
// whose original changed, a page that lacks its English version.
func TestHintsSayWhatIsLacking(t *testing.T) {
	env := newEnv(t)
	png, _ := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nexpect_translations: [/news]\n")
	env.write("sites/demo/news/img/pic.png", string(png))
	env.write("sites/demo/news/img/old.png", string(png))
	env.write("sites/demo/news/img/_meta/old.png.yaml", "alt: Old\nexpires: 2020-01-31\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  image: ref:/news/img/pic.png\n")
	env.write("sites/demo/en/news/a.yaml",
		"type: article\ntitle: Article A\nmeta: {translation_of: ref:/news/a, translation_base: before}\n")
	env.write("sites/demo/broken.yaml", "type: page\ntitle: Broken\nfields:\n  related: [\"ref:/missing\"]\n")
	env.write("sites/demo/unreadable.yaml", "type: [\n")
	editorial := env.handler("editorial")

	hints, dismissed := hintsOf(t, editorial, "?site=demo")
	want := strings.Join([]string{
		"broken:/missing /sites/demo/broken.yaml",
		"invalid /sites/demo/unreadable.yaml",
		"rights /sites/demo/news/img/old.png",
		"undescribed /sites/demo/news/img/pic.png",
		"outdated /sites/demo/en/news/a.yaml",
		"untranslated:en /sites/demo/news/b.yaml",
	}, "\n")
	if keys(hints) != want || len(dismissed) != 0 {
		t.Fatalf("the hints:\n%s\nwant:\n%s", keys(hints), want)
	}
	byKind := map[string]hintAnswer{}
	for _, h := range hints {
		byKind[h.Kind] = h
	}
	if h := byKind["outdated"]; h.Original != "/sites/demo/news/a.yaml" || h.Lang != "en" {
		t.Errorf("an outdated translation names its original: %+v", h)
	}
	if h := byKind["untranslated"]; h.Lang != "en" || h.SubjectInfo == nil || h.SubjectInfo.Title != "Article B" {
		t.Errorf("a missing translation, with the title of the page: %+v", h)
	}
	if h := byKind["rights"]; !h.Expired {
		t.Errorf("the rights expired: %+v", h)
	}
	if h := byKind["broken"]; h.Ref != "/missing" {
		t.Errorf("the broken reference: %+v", h)
	}
	if h := byKind["invalid"]; h.Error == "" {
		t.Errorf("why the page cannot be read: %+v", h)
	}
	if all, _ := hintsOf(t, editorial, ""); len(all) != len(hints) {
		t.Errorf("every site: %s", keys(all))
	}
	if w := do(editorial, "GET", "/_camus/api/hints?site=nope", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("no such site: %d", w.Code)
	}

	// A task made of a hint; it is done by itself once the image has a description.
	task := taskOf(t, do(editorial, "POST", "/_camus/api/tasks",
		`{"title":"Describe the image","subject":"/sites/demo/news/img/pic.png","hint":"undescribed","role":"editor"}`,
		asEditor), 201)
	if task.Hint != "undescribed" {
		t.Fatalf("made of the hint: %+v", task)
	}
	if w := do(editorial, "POST", "/_camus/api/tasks",
		`{"title":"x","subject":"/sites/demo/news/a.yaml","hint":"undescribed"}`, asEditor); w.Code != http.StatusConflict {
		t.Errorf("a hint that does not hold: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/tasks",
		`{"title":"x","subject":"/sites/demo/news/a.yaml","hint":"nonsense"}`, asEditor); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("no such hint: %d %s", w.Code, w.Body)
	}
	hints, _ = hintsOf(t, editorial, "?site=demo")
	for _, h := range hints {
		if (h.Kind == "undescribed") != (h.Task != nil && h.Task.ID == task.ID) {
			t.Errorf("the hint names its task, no other does: %+v", h)
		}
	}
	if open := tasksOf(t, editorial, "?state=open", asEditor); len(open) != 1 {
		t.Fatalf("open while the image lacks a description: %s", titles(open))
	}
	env.write("sites/demo/news/img/_meta/pic.png.yaml", "alt: A square\n")
	open := tasksOf(t, editorial, "?state=open", asEditor)
	done := tasksOf(t, editorial, "?state=done", asEditor)
	if len(open) != 0 || len(done) != 1 || done[0].Log[len(done[0].Log)-1].Kind != "resolved" {
		t.Fatalf("done by itself: open %s, done %+v", titles(open), done)
	}

	// A missing translation that is not needed.
	dismiss := func(body string) int {
		return do(editorial, "POST", "/_camus/api/hints/dismiss", body, asEditor).Code
	}
	if code := dismiss(`{"subject":"/sites/demo/news/img/old.png","hint":"rights"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("only a missing translation can be not needed: %d", code)
	}
	if code := dismiss(`{"subject":"/sites/demo/news/a.yaml","hint":"untranslated:en"}`); code != http.StatusConflict {
		t.Errorf("a page that has its translation: %d", code)
	}
	if code := dismiss(`{"subject":"/sites/demo/news/b.yaml","hint":"untranslated:en"}`); code != http.StatusOK {
		t.Fatalf("dismissed: %d", code)
	}
	hints, dismissed = hintsOf(t, editorial, "?site=demo")
	if len(dismissed) != 1 || dismissed[0].Key != "untranslated:en" || dismissed[0].Dismissed == nil ||
		dismissed[0].Dismissed.User != editor || strings.Contains(keys(hints), "untranslated") {
		t.Fatalf("set apart: %s / %+v", keys(hints), dismissed)
	}
	restore := func() int {
		return do(editorial, "POST", "/_camus/api/hints/restore",
			`{"subject":"/sites/demo/news/b.yaml","hint":"untranslated:en"}`, asEditor).Code
	}
	if code := restore(); code != http.StatusNoContent {
		t.Fatalf("needed after all: %d", code)
	}
	if code := restore(); code != http.StatusNotFound {
		t.Errorf("restored once: %d", code)
	}
	if hints, _ = hintsOf(t, editorial, "?site=demo"); !strings.Contains(keys(hints), "untranslated:en /sites/demo/news/b.yaml") {
		t.Errorf("back among the hints: %s", keys(hints))
	}
}

// A site in two languages that expects no translations has no hints about missing ones.
func TestHintsOfTranslationsOnlyWhereTheSiteExpectsThem(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	editorial := env.handler("editorial")
	hints, _ := hintsOf(t, editorial, "?site=demo")
	kinds := []string{}
	for _, h := range hints {
		kinds = append(kinds, h.Kind)
	}
	sort.Strings(kinds)
	if strings.Contains(strings.Join(kinds, ","), "untranslated") {
		t.Errorf("no translations expected: %v", kinds)
	}
}

// A link to a page or file that goes off the net at a time, or went, is a hint about the page that holds it, as long as
// that page stays longer: from then the link keeps only its text and an image is gone. A page of the same folder, or
// one that goes earlier, gets none; a translation goes with its original; the navigation stays as long as the site. A
// task made of such a hint is done once the link is gone.
func TestHintsNameLinksToWhatGoesOffTheNet(t *testing.T) {
	env := newEnv(t)
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	png, _ := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/festival/_meta/_folder.yaml", "offline_at: \""+soon.Format(time.RFC3339)+"\"\n")
	env.write("sites/demo/festival/index.yaml", "type: page\ntitle: Festival\n")
	env.write("sites/demo/festival/poster.png", string(png))
	env.write("sites/demo/festival/program.yaml",
		"type: page\ntitle: Program\nfields: {body: '[Festival](ref:/festival)'}\n")
	env.write("sites/demo/ended.yaml", "type: page\ntitle: Ended\nmeta: {offline_at: \"2020-01-31T12:00\"}\n")
	links := "type: page\ntitle: Links\nfields:\n  image: ref:/festival/poster.png\n" +
		"  body: '[Festival](ref:/festival), [Ended](ref:/ended), [A](ref:/news/a)'\n"
	env.write("sites/demo/links.yaml", links)
	env.write("sites/demo/brief.yaml", "type: page\ntitle: Brief\nmeta: {offline_at: \""+
		soon.Add(-time.Hour).Format(time.RFC3339)+"\"}\nfields: {body: '[Festival](ref:/festival)'}\n")
	env.write("sites/demo/en/festival/index.yaml", "type: page\ntitle: Party\nmeta: {translation_of: ref:/festival}\n")
	env.write("sites/demo/en/links.yaml", "type: page\ntitle: Links\nfields: {body: '[Party](ref:/en/festival)'}\n")
	env.write("sites/demo/_navigation.yaml", "type: navigation\ntitle: Navigation\nfields:\n  items:\n"+
		"    - {label: Ended, url: ref:/ended}\n")
	editorial := env.handler("editorial")

	offline := func() []hintAnswer {
		all, _ := hintsOf(t, editorial, "?site=demo")
		out := []hintAnswer{}
		for _, h := range all {
			if h.Kind == "offline" {
				out = append(out, h)
			}
		}
		return out
	}
	hints := offline()
	want := strings.Join([]string{
		"offline:/ended /sites/demo/_navigation.yaml",
		"offline:/en/festival /sites/demo/en/links.yaml",
		"offline:/ended /sites/demo/links.yaml",
		"offline:/festival /sites/demo/links.yaml",
		"offline:/festival/poster.png /sites/demo/links.yaml",
	}, "\n")
	if keys(hints) != want {
		t.Fatalf("the links to what goes off the net:\n%s\nwant:\n%s", keys(hints), want)
	}
	for _, hint := range hints {
		switch hint.Ref {
		case "/ended":
			if !hint.Offline || hint.OfflineFrom != "" || !strings.HasPrefix(hint.OfflineAt, "2020-01-31T") {
				t.Errorf("a page that is off the net already: %+v", hint)
			}
		default:
			if hint.Offline || hint.OfflineFrom != "/festival" || hint.OfflineAt != soon.Format(time.RFC3339) {
				t.Errorf("what goes with its folder in two days: %+v", hint)
			}
		}
	}

	task := taskOf(t, do(editorial, "POST", "/_camus/api/tasks",
		`{"title":"Replace the link","subject":"/sites/demo/links.yaml","hint":"offline:/festival","role":"editor"}`,
		asEditor), 201)
	env.write("sites/demo/links.yaml", strings.Replace(links, "[Festival](ref:/festival), ", "", 1))
	if keys(offline()) == want {
		t.Error("the hint goes with the link")
	}
	done := tasksOf(t, editorial, "?state=done", asEditor)
	if len(done) != 1 || done[0].ID != task.ID {
		t.Errorf("the task is done by itself: %+v", done)
	}
}
