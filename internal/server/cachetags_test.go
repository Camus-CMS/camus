package server_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/config"
)

// withCacheTags makes the live servers of env name the cache tags of their responses.
func withCacheTags(t *testing.T, env *env, cacheTags string) {
	t.Helper()
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	live := "live: {poll_interval: 20ms}"
	if !strings.Contains(string(cfg), live) {
		t.Fatal("the configuration has no live section to extend")
	}
	cfg = []byte(strings.Replace(string(cfg), live, "live: {poll_interval: 20ms, cache_tags: "+cacheTags+"}", 1))
	if err := os.WriteFile(env.cfgPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLiveResponsesNameTheirCacheTags(t *testing.T) {
	tp := &testPlugin{}
	t.Setenv("CAMUS_TEST_CDN_TOKEN", "s3cret")
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	env.write("sites/demo/files/plan.txt", "the plan\n")
	withCacheTags(t, env, "{header: Cache-Tag}")
	live := env.handler("live") // before the plugins, which only the editorial server has
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions], token_env: CAMUS_TEST_CDN_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n",
		tp.serve(t, "s3cret"), t.TempDir()))
	ed := env.handler("editorial")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	tagsOf := func(target string, code int) []string {
		t.Helper()
		w := do(live, "GET", target, browser)
		if w.Code != code {
			t.Fatalf("GET %s: %d %s", target, w.Code, w.Body)
		}
		header := w.Header().Get("Cache-Tag")
		tags := strings.Split(header, ",")
		if header == "" || tags[0] != cachetag.Site("demo") {
			t.Fatalf("GET %s: the tags %q do not start with the tag of the site", target, header)
		}
		return tags
	}
	// the home page shows its own file and the page it relates to; the same once it is cached
	home := tagsOf("/", 200)
	for _, want := range []string{cachetag.File("/sites/demo/index.yaml"), cachetag.File("/sites/demo/news/a.yaml")} {
		if !slices.Contains(home, want) {
			t.Fatalf("the home page: %v lacks %s", home, want)
		}
	}
	if again := tagsOf("/", 200); !slices.Equal(again, home) {
		t.Fatalf("the cached home page: %v, before %v", again, home)
	}
	if article := tagsOf("/news/a", 200); !slices.Contains(article, cachetag.File("/sites/demo/news/a.yaml")) {
		t.Fatalf("the article: %v", article)
	}
	// the not-found page of a page that is not there yet, and a file
	if missing := tagsOf("/news/b", 404); !slices.Contains(missing, cachetag.File("/sites/demo/news/b.yaml")) {
		t.Fatalf("a missing page: %v", missing)
	}
	file := tagsOf("/files/plan.txt", 200)
	if !slices.Contains(file, cachetag.File("/sites/demo/files/plan.txt")) {
		t.Fatalf("a file: %v", file)
	}
	// the editorial server names none
	if w := do(ed, "GET", "/", asAdmin); w.Header().Get("Cache-Tag") != "" {
		t.Fatalf("the editorial server names tags: %q", w.Header().Get("Cache-Tag"))
	}

	// The article changes and a new one comes: the event names their tags, and so the home page, which shows the
	// article, the article and the missing page are emptied; the file is not.
	eventually(t, "the event of the first release", func() bool { return len(tp.received()) == 1 })
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A, new\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\n")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event of the second release", func() bool { return len(tp.received()) == 2 })
	changed := releaseLive(t, tp.received()[1]).Sites[0]
	if changed.Tag != cachetag.Site("demo") || slices.Contains(changed.Tags, changed.Tag) {
		t.Fatalf("all of the site: %+v", changed)
	}
	for _, want := range []string{
		cachetag.File("/sites/demo/news/a.yaml"), cachetag.File("/sites/demo/news/b.yaml"),
		cachetag.Dir("/sites/demo/news"), cachetag.Every("demo"),
	} {
		if !slices.Contains(changed.Tags, want) {
			t.Fatalf("the event: %v lacks %s", changed.Tags, want)
		}
	}
	if slices.Contains(changed.Tags, cachetag.File("/sites/demo/files/plan.txt")) {
		t.Fatalf("the event empties the file: %v", changed.Tags)
	}
}

func TestCacheTagsAreChecked(t *testing.T) {
	env := newEnv(t)
	withCacheTags(t, env, "{header: \"Cache Tag\"}")
	if _, err := config.Load(env.cfgPath, "live"); err == nil || !strings.Contains(err.Error(), "cache_tags") {
		t.Fatalf("a header with a space: %v", err)
	}
}

// A page in another language that comes empties the pages that show the versions of its original: their language
// switchers name it now; and as the folder of the language comes with it, those that show the versions of the home page.
func TestATranslationEmptiesThePagesOfItsOriginal(t *testing.T) {
	tp := &testPlugin{}
	t.Setenv("CAMUS_TEST_CDN_TOKEN", "s3cret")
	env := newEnv(t)
	env.write("site-store/demo.yaml",
		"hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\nplugins: {cdn: {zone: z1}}\n")
	withCacheTags(t, env, "{header: Surrogate-Key}")
	live := env.handler("live")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions], token_env: CAMUS_TEST_CDN_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n",
		tp.serve(t, "s3cret"), t.TempDir()))
	ed := env.handler("editorial")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })
	article := strings.Split(do(live, "GET", "/news/a").Header().Get("Surrogate-Key"), " ")
	if !slices.Contains(article, cachetag.Versions("demo", "/news/a")) {
		t.Fatalf("the article does not name its versions: %v", article)
	}

	eventually(t, "the event of the first release", func() bool { return len(tp.received()) == 1 })
	env.write("sites/demo/en/news/a.yaml", "type: article\ntitle: Article A\nmeta: {translation_of: ref:/news/a}\n")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event of the second release", func() bool { return len(tp.received()) == 2 })
	changed := releaseLive(t, tp.received()[1]).Sites[0]
	for _, want := range []string{cachetag.Versions("demo", "/news/a"), cachetag.Versions("demo", "/")} {
		if !slices.Contains(changed.Tags, want) {
			t.Fatalf("the event: %v lacks %s", changed.Tags, want)
		}
	}
}
