package server_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// Saving from the form changes only what the editor changed: a list in brackets, a block of text and the comments of
// the page stay as they are. A page that cannot be changed in place is written anew, and the answer says so.
func TestSavingFromTheFormKeepsTheRestOfThePage(t *testing.T) {
	env := newEnv(t)
	const page = "# kept by hand\ntype: article\ntitle: \"Old\"   # title\nmeta:\n  tags: [Security, Operations]\n" +
		"fields:\n  body: |\n    Line one.\n\n    Line two.\n"
	env.write("sites/demo/news/f.yaml", page)
	env.write("sites/demo/news/g.yaml", "{type: page, title: Old}\n")
	editorial := env.handler("editorial")

	save := func(rel string) map[string]any {
		t.Helper()
		var doc struct {
			Data    json.RawMessage
			Version string
		}
		decodeJSON(t, do(editorial, "GET", "/_camus/api/models/"+rel, asEditor), &doc)
		data := strings.Replace(string(doc.Data), `"title":"Old"`, `"title":"New"`, 1)
		w := do(editorial, "PUT", "/_camus/api/models/"+rel, `{"version":"`+doc.Version+`","data":`+data+`}`, asEditor)
		if w.Code != 200 {
			t.Fatalf("save %s: %d %s", rel, w.Code, w.Body)
		}
		var answer map[string]any
		decodeJSON(t, w, &answer)
		return answer
	}

	if answer := save("sites/demo/news/f.yaml"); answer["rewritten"] != false {
		t.Errorf("changed in place: %v", answer)
	}
	if got, want := env.read("sites/demo/news/f.yaml"), strings.Replace(page, `"Old"`, "New", 1); got != want {
		t.Errorf("only the title changes:\n%s\nwant\n%s", got, want)
	}
	if answer := save("sites/demo/news/g.yaml"); answer["rewritten"] != true {
		t.Errorf("a page in braces is written anew: %v", answer)
	}
	if got := env.read("sites/demo/news/g.yaml"); got != "type: page\ntitle: New\n" {
		t.Errorf("written anew: %q", got)
	}
}
