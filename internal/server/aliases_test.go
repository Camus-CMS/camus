package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A page of a few hundred bytes whose aliases, written out, make a million references (a "billion laughs").
func aliasBombPage() string {
	var doc strings.Builder
	doc.WriteString("type: page\ntitle: Bomb\nfields:\n  a0: &a0 \"ref:/media/a.jpg\"\n")
	for i := 1; i <= 6; i++ {
		items := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 10), ", ")
		fmt.Fprintf(&doc, "  a%d: &a%d [%s]\n", i, i, items)
	}
	return doc.String()
}

// An editor cannot have the editorial server write out a document whose aliases make it huge: saving such a page is
// refused, and the form gets no data of it to show, but what is wrong.
func TestTheEditorialServerRefusesADocumentOfAliasesWrittenOut(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	bomb := aliasBombPage()
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/bomb.yaml", bomb, asEditor); w.Code < 400 ||
		w.Code >= 500 {
		t.Errorf("saved: %d %s", w.Code, w.Body)
	}
	body, _ := json.Marshal(map[string]string{"yaml": bomb})
	var conv struct {
		Data       json.RawMessage `json:"data"`
		ParseError string          `json:"parse_error"`
	}
	w := do(editorial, "POST", "/_camus/api/convert", string(body), asEditor)
	if decodeJSON(t, w, &conv); w.Code != http.StatusOK || conv.ParseError == "" || len(conv.Data) > 0 {
		t.Errorf("converted: %d, %d bytes of data, %q", w.Code, len(conv.Data), conv.ParseError)
	}
}
