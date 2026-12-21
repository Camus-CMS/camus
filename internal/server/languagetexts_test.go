package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Volunteers translate Camus in the editorial UI: whoever has the role translator-<code> translates that language, and
// nothing else; the role translator every language. A text is checked as a pack is, saved into the pack of the language
// in the working tree, and spoken by the editorial server at once; a text somebody else changed meanwhile is refused.
func TestVolunteersTranslateCamusInTheEditorialUI(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	asLea, asTom := as("lea", "translator-fr"), as("tom", "translator")
	put := func(address, body string, who func(*http.Request)) (int, map[string]any) {
		w := do(editorial, "PUT", "/_camus/api/languages/"+address, body, who)
		var answer map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &answer)
		return w.Code, answer
	}

	me := do(editorial, "GET", "/_camus/api/me", asLea).Body.String()
	if !strings.Contains(me, `"translates":{"all":false,"languages":["fr"]}`) || !strings.Contains(me, `"editor":false`) {
		t.Errorf("/me names the languages: %s", me)
	}
	if me := do(editorial, "GET", "/_camus/api/me", asEditor).Body.String(); !strings.Contains(me, `"translates":null`) {
		t.Errorf("an editor translates nothing: %s", me)
	}
	for _, refused := range []struct {
		what, address string
		who           func(*http.Request)
		status        int
	}{
		{"another language", "/_camus/api/languages/es/texts", asLea, 403},
		{"English, the source", "/_camus/api/languages/en/texts", asTom, 400},
		{"no code", "/_camus/api/languages/French/texts", asTom, 400},
		{"an editor without the role", "/_camus/api/languages/fr/texts", asEditor, 403},
		{"the pages", "/_camus/api/changes", asLea, 403},
		{"no part", "/_camus/api/languages/fr/texts?part=other", asLea, 400},
	} {
		if w := do(editorial, "GET", refused.address, refused.who); w.Code != refused.status {
			t.Errorf("%s: want %d, got %d %s", refused.what, refused.status, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/languages", asLea); w.Code != 200 {
		t.Errorf("a translator sees the languages: %d", w.Code)
	}

	// A language that is not built in gets its name first.
	change := `{"key":"Changes","text":"Modifications","was":null}`
	if status, answer := put("fr/texts/editorial", change, asLea); status != 409 || answer["code"] != "no_pack" {
		t.Errorf("a text before the pack: %d %v", status, answer)
	}
	if status, _ := put("fr/info", `{"name":""}`, asLea); status != 422 {
		t.Errorf("a pack without a name: %d", status)
	}
	if status, answer := put("fr/info", `{"name":"Français","code":"es","author":"Volunteers"}`, asLea); status != 201 ||
		answer["code"] != "fr" {
		t.Fatalf("the pack is started: %d %v", status, answer)
	}
	if manifest := env.read("languages/fr/language.yaml"); !strings.Contains(manifest, `name: "Français"`) {
		t.Errorf("language.yaml: %s", manifest)
	}
	status, answer := put("fr/texts/editorial", change, asLea)
	if status != 200 || answer["text"] != "Modifications" || answer["translated"] != 1.0 {
		t.Fatalf("a text saved: %d %v", status, answer)
	}
	if status, answer := put("fr/texts/editorial", change, asLea); status != 409 || answer["text"] != "Modifications" {
		t.Errorf("a text changed meanwhile: %d %v", status, answer)
	}
	for what, refused := range map[string]string{
		"a placeholder lost":  `{"key":"“{name}” already exists.","text":"Existe déjà."}`,
		"no text of Camus":    `{"key":"Not a text of Camus","text":"x"}`,
		"forms without other": `{"key":"{n} files","text":{"one":"{n} fichier"}}`,
	} {
		if status, answer := put("fr/texts/editorial", refused, asLea); status != 422 {
			t.Errorf("%s: %d %v", what, status, answer)
		}
	}
	if status, _ := put("fr/texts/editors", `{"key":"what","text":"modifications"}`, asLea); status != 200 {
		t.Errorf("a part by key: %d", status)
	}
	if file := env.read("languages/fr/editors.yaml"); !strings.Contains(file, `"what": "modifications"`) {
		t.Errorf("editors.yaml: %s", file)
	}

	texts := do(editorial, "GET", "/_camus/api/languages/fr/texts?reference=de", asLea).Body.String()
	for _, want := range []string{
		`"dir":"ltr"`, `"forms":["one","other"]`, `"editorial":[1,`, `"editors":[1,`,
		`{"key":"Changes","reference":"Änderungen","text":"Modifications"}`,
	} {
		if !strings.Contains(texts, want) {
			t.Errorf("the texts lack %s: %.400s", want, texts)
		}
	}
	script := do(editorial, "GET", "/_camus/ui/lang.js", asEditor, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "camus_lang", Value: "fr"})
	}).Body.String()
	if !strings.Contains(script, `"Changes":"Modifications"`) {
		t.Errorf("the editorial server speaks the text at once: %.300s", script)
	}

	// A built-in language gets a pack of its own with its first text.
	if status, answer := put("de/texts/editorial", `{"key":"Changes","text":"Änderungen!","was":"Änderungen"}`,
		asTom); status != 200 {
		t.Fatalf("a built-in language: %d %v", status, answer)
	}
	if manifest := env.read("languages/de/language.yaml"); !strings.Contains(manifest, `name: "Deutsch"`) {
		t.Errorf("language.yaml of a built-in language: %s", manifest)
	}

	// The formats go as a whole, complete or not at all.
	var formats struct {
		YAML string `json:"yaml"`
		Own  bool   `json:"own"`
	}
	if err := json.Unmarshal(do(editorial, "GET", "/_camus/api/languages/fr/formats", asLea).Body.Bytes(),
		&formats); err != nil || formats.Own || !strings.HasPrefix(formats.YAML, "# As English writes them") {
		t.Fatalf("the formats to start from: %v %+v", err, formats)
	}
	if status, answer := put("fr/formats", `{"yaml":"weekdays: [dim]\n"}`, asLea); status != 422 ||
		answer["problems"] == nil {
		t.Errorf("formats not complete: %d %v", status, answer)
	}
	body, _ := json.Marshal(map[string]string{"yaml": strings.Replace(formats.YAML, "January", "janvier", 1)})
	if status, answer := put("fr/formats", string(body), asLea); status != 200 || answer["own"] != true {
		t.Errorf("formats saved: %d %v", status, answer)
	}
	if file := env.read("languages/fr/formats.yaml"); !strings.Contains(file, "janvier") {
		t.Errorf("formats.yaml: %.200s", file)
	}
	if changes := do(editorial, "GET", "/_camus/api/changes", asEditor).Body.String(); !strings.Contains(changes,
		`"scope":"language:fr"`) {
		t.Errorf("the changes name the pack: %.300s", changes)
	}
}
