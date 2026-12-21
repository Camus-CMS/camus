package server_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// Links with a text of their own in running text: a reference becomes the address of the page (with its anchor), a link
// to a page that is gone keeps its text only, a link for a new window gets target and rel, and a block with an anchor
// gets its id. While editing, every link keeps its target for the editor. The link check knows links to pages and to
// anchors: publishing waits until they work.
func TestLinksInRunningTextAreResolvedAndChecked(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n  body: |\n"+
		"    ## Top {#top}\n\n"+
		"    See [Article **B**](ref:/news/b#middle), [gone](ref:/news/missing), [Tickets](https://tickets.example/t?a=1&b=2){target=_blank} and [to the top](#top).\n\n"+
		"    A sentence with a mark {#sentence}\n\n"+
		"    [wrong](javascript:alert(1)) and \\[no](#link) stay text, like [this](#missing).\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  body: \"Text {#middle}\"\n")
	editorial := env.handler("editorial")

	plain := do(editorial, "GET", "/news/a?camus-view=plain", asEditor).Body.String()
	for _, want := range []string{
		`<h2 id="top">Top</h2>`,
		`See <a href="/news/b#middle">Article <strong>B</strong></a>, gone, <a href="https://tickets.example/t?a=1&amp;b=2" target="_blank" rel="noopener">Tickets</a> and <a href="#top">to the top</a>.`,
		`<p id="sentence">A sentence with a mark</p>`,
		`[wrong](javascript:alert(1)) and [no](#link) stay text, like <a href="#missing">this</a>.`,
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the page misses %s:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "data-camus") {
		t.Errorf("outside editing no marker is left:\n%s", plain)
	}

	edit := do(editorial, "GET", "/news/a", asEditor).Body.String()
	for _, want := range []string{
		`<a href="/news/b#middle" data-camus-href="ref:/news/b#middle">Article <strong>B</strong></a>`,
		`<a data-camus-broken data-camus-href="ref:/news/missing">gone</a>`,
		`<a href="https://tickets.example/t?a=1&amp;b=2" target="_blank" rel="noopener" data-camus-href="https://tickets.example/t?a=1&amp;b=2">Tickets</a>`,
	} {
		if !strings.Contains(edit, want) {
			t.Errorf("while editing the page misses %s:\n%s", want, edit)
		}
	}

	var rep struct{ Broken []struct{ From, Ref string } }
	if err := json.Unmarshal(do(editorial, "GET", "/_camus/api/linkcheck", asEditor).Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, b := range rep.Broken {
		got = append(got, b.From+" → "+b.Ref)
	}
	if want := "/sites/demo/news/a.yaml → #missing, /sites/demo/news/a.yaml → /news/missing"; strings.Join(got, ", ") != want {
		t.Errorf("broken links: %v, want %s", got, want)
	}
	if err := env.publishAll(); err == nil {
		t.Error("publishing must wait for the broken links")
	}

	// fixed (the anchor of the other page renamed breaks the link to it), then live
	env.write("sites/demo/news/a.yaml", strings.Replace(strings.Replace(env.read("sites/demo/news/a.yaml"), "ref:/news/missing", "ref:/news/b", 1), "(#missing)", "(#sentence)", 1))
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  body: \"Text {#bottom}\"\n")
	if err := json.Unmarshal(do(editorial, "GET", "/_camus/api/linkcheck", asEditor).Body.Bytes(), &rep); err != nil || len(rep.Broken) != 1 || rep.Broken[0].Ref != "/news/b#middle" {
		t.Errorf("a link to an anchor that is gone is broken: %+v %v", rep.Broken, err)
	}
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  body: \"Text {#middle}\"\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := do(env.handler("live"), "GET", "/news/a").Body.String()
	if !strings.Contains(live, `<a href="/news/b#middle">Article <strong>B</strong></a>, <a href="/news/b">gone</a>,`) || strings.Contains(live, "data-camus") {
		t.Errorf("live:\n%s", live)
	}

	// A page that running text links to cannot be deleted, and moving it updates the links, anchors and all.
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/b.yaml", asEditor); w.Code != 409 {
		t.Errorf("deleting a page that running text links to: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/demo/news/b.yaml","target":"/sites/demo/news/c.yaml"}`, asEditor); w.Code != 200 {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	if body := env.read("sites/demo/news/a.yaml"); !strings.Contains(body, "[Article **B**](ref:/news/c#middle), [gone](ref:/news/c),") {
		t.Errorf("the links follow the page:\n%s", body)
	}
}
