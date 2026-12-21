package server_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A language pack is uploaded as a ZIP: the editorial server speaks it at once (its UI, the choice of an editor's
// language, the template to translate it further); it goes into the release with the next publish, and the live site in
// that language shows its texts from then on. Removed, it is gone from the editorial server at once.
func TestALanguagePackIsUploadedAndGoesLiveWithThePublish(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [fr]\n")
	editorial := env.handler("editorial")
	french := map[string]string{
		"fr/language.yaml":  "code: fr\nname: Français\nversion: 1.0.0\nlicense: CC-BY-4.0\n",
		"fr/editorial.yaml": "\"Changes\": \"Modifications\"\n\"Delete “{name}”?\": \"Supprimer ?\"\n",
		"fr/site.yaml":      "\"Page not found\": \"Page introuvable\"\n\"To the home page\": \"Vers l’accueil\"\n",
	}
	with := func(path, content string) string {
		files := map[string]string{}
		for p, c := range french {
			files[p] = c
		}
		files[path] = content
		return zipOf(files)
	}
	upload := func(code, body string, as opt) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/languages/"+code, body, as)
	}
	settings := func(lang string) int {
		return do(editorial, "PATCH", "/_camus/api/me/settings", `{"language":"`+lang+`"}`, asEditor).Code
	}
	chosen := func(lang string) opt {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_lang", Value: lang}) }
	}

	if code := settings("fr"); code != 422 {
		t.Errorf("a language without a pack: %d", code)
	}
	if w := upload("fr", zipOf(french), asEditor); w.Code != 403 {
		t.Errorf("the upload needs the role admin: %d", w.Code)
	}
	for problem, refused := range map[string]struct {
		code, body string
		status     int
	}{
		"no language code":    {"French", zipOf(french), 400},
		"another language":    {"es", zipOf(french), 422},
		"a file of no pack":   {"fr", with("fr/script.js", "alert(1)"), 422},
		"no language.yaml":    {"fr", zipOf(map[string]string{"fr/site.yaml": "\"Tags\": \"Mots-clés\"\n"}), 422},
		"not a zip":           {"fr", "no zip", 422},
		"no name of its own":  {"fr", with("fr/language.yaml", "code: fr\n"), 422},
		"a field Camus lacks": {"fr", with("fr/language.yaml", "code: fr\nname: Français\nscript: x.js\n"), 422},
	} {
		if w := upload(refused.code, refused.body, asAdmin); w.Code != refused.status {
			t.Errorf("%s: want %d, got %d %s", problem, refused.status, w.Code, w.Body)
		}
	}
	w := upload("fr", zipOf(french), asAdmin)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"name":"Français"`) ||
		!strings.Contains(w.Body.String(), `"translated":3`) ||
		!strings.Contains(w.Body.String(), `the translation has the placeholders [], the text [{name}]`) {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	list := do(editorial, "GET", "/_camus/api/languages", asEditor).Body.String()
	for _, want := range []string{
		`{"code":"en","name":"English","builtin":true,"source":true,`,
		`{"code":"de","name":"Deutsch","builtin":true,"translated":`,
		`{"code":"fr","name":"Français","version":"1.0.0","license":"CC-BY-4.0","installed":true,"translated":3,`,
		`"formats":false,"problems":["editorial.yaml: `,
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %s: %s", want, list)
		}
	}

	// the editorial server speaks it at once
	script := do(editorial, "GET", "/_camus/ui/lang.js", asEditor, chosen("fr")).Body.String()
	for _, want := range []string{`"lang":"fr"`, `"fr":"Français"`, `"Changes":"Modifications"`} {
		if !strings.Contains(script, want) {
			t.Errorf("lang.js lacks %s: %.300s", want, script)
		}
	}
	if code := settings("fr"); code != 200 {
		t.Errorf("an editor chooses the language of the pack: %d", code)
	}
	w = do(editorial, "GET", "/_camus/api/languages/fr/template", asEditor)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("the template: %d %v", w.Code, w.Header())
	}
	if editorialFile := unzipped(t, w.Body.Bytes())["fr/editorial.yaml"]; !strings.Contains(editorialFile,
		"# de: \"Änderungen\"\n\"Changes\": \"Modifications\"\n") {
		t.Errorf("the template lacks the translations of the pack: %.500s", editorialFile)
	}
	if !strings.Contains(do(editorial, "GET", "/_camus/api/changes", asEditor).Body.String(), `"scope":"language:fr"`) {
		t.Error("the changes name the language pack")
	}

	// the live site of the language, with the next publish
	publish(t, editorial, "French")
	live := env.handler("live")
	eventually(t, "the not-found page in French", func() bool {
		return strings.Contains(do(live, "GET", "/missing", browser).Body.String(), "Page introuvable")
	})

	if w := do(editorial, "DELETE", "/_camus/api/languages/de", asAdmin); w.Code != 404 {
		t.Errorf("a built-in language is no pack to remove: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/languages/fr", asAdmin); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if list := do(editorial, "GET", "/_camus/api/languages", asEditor).Body.String(); strings.Contains(list, `"fr"`) {
		t.Errorf("the pack is gone: %s", list)
	}
	if script := do(editorial, "GET", "/_camus/ui/lang.js", asEditor, chosen("fr")).Body.String(); !strings.Contains(script, `"lang":"en"`) {
		t.Errorf("without the pack, the UI speaks English: %.100s", script)
	}
}

// unzipped are the files of a ZIP.
func unzipped(t *testing.T, data []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(reader)
		_ = reader.Close()
		out[entry.Name] = string(content)
	}
	return out
}

// A language of a site that Camus has no pack for is a hint about the site (English needs none, a region has its base
// language's), named in the list of the sites and in the dry run of a publish that goes to the site; set aside, it
// stays aside, and with the pack it is gone.
func TestALanguageWithoutAPackIsAHint(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, fr, de-CH, pt-BR]\n")
	editorial := env.handler("editorial")
	publish(t, editorial, "first")
	env.write("sites/demo/new.yaml", "type: page\ntitle: New\n")
	packHints := func() (string, string) {
		hints, dismissed := hintsOf(t, editorial, "?site=demo")
		var open, aside []string
		for _, hint := range hints {
			if hint.Kind == "pack" {
				open = append(open, hint.Key+" "+hint.Subject+" "+hint.SubjectInfo.Kind)
			}
		}
		for _, hint := range dismissed {
			aside = append(aside, hint.Key)
		}
		return strings.Join(open, ", "), strings.Join(aside, ", ")
	}

	if open, _ := packHints(); open != "pack:fr /sites/demo site, pack:pt-BR /sites/demo site" {
		t.Errorf("the hints: %s", open)
	}
	if list := do(editorial, "GET", "/_camus/api/site-store", asAdmin).Body.String(); !strings.Contains(list,
		`"missing_packs":["fr","pt-BR"]`) {
		t.Errorf("the list of the sites: %s", list)
	}
	dry := do(editorial, "POST", "/_camus/api/publish", `{"sites":["demo"],"dry_run":true}`, asEditor).Body.String()
	if !strings.Contains(dry, `"missing_packs":[{"site":"demo","languages":["fr","pt-BR"]}]`) {
		t.Errorf("the dry run: %.300s", dry)
	}
	if dry := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"dry_run":true}`, asEditor).Body.String(); !strings.Contains(dry, `"missing_packs":[{"site":"demo"`) {
		t.Errorf("the dry run of a request: %.300s", dry)
	}

	if w := do(editorial, "POST", "/_camus/api/hints/dismiss", `{"subject":"/sites/demo","hint":"pack:pt-BR"}`, asEditor); w.Code != 200 {
		t.Fatalf("set aside: %d %s", w.Code, w.Body)
	}
	if open, aside := packHints(); open != "pack:fr /sites/demo site" || aside != "pack:pt-BR" {
		t.Errorf("set aside: %s | %s", open, aside)
	}
	french := zipOf(map[string]string{"fr/language.yaml": "code: fr\nname: Français\n"})
	if w := do(editorial, "PUT", "/_camus/api/languages/fr", french, asAdmin); w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if open, _ := packHints(); open != "" {
		t.Errorf("with the pack: %s", open)
	}
	if list := do(editorial, "GET", "/_camus/api/site-store", asAdmin).Body.String(); !strings.Contains(list,
		`"missing_packs":["pt-BR"]`) {
		t.Errorf("the list of the sites with the pack: %s", list)
	}
	// the pack goes to every site: the dry run of publishing it names the sites still lacking one
	dry = do(editorial, "POST", "/_camus/api/publish", `{"paths":["/languages/fr"],"dry_run":true}`, asEditor).Body.String()
	if !strings.Contains(dry, `"missing_packs":[{"site":"demo","languages":["pt-BR"]}]`) {
		t.Errorf("the dry run of the pack: %.300s", dry)
	}
}
