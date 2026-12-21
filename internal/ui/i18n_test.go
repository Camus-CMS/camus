package ui

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
)

// The texts of the UI are written in English and go through t(), tn() or tf() (js/i18n.js); editorial.yaml of the
// German language pack holds their translations. Every text of the code needs an entry there, a text for a count (tn)
// its forms under the English text for the others, and no entry may be left over; langpack.Load checks that a
// translation keeps the placeholders of its text. The extraction reads string literals, so the texts must be literals:
// t(variable) would hide a text from this test.
func TestEveryTextOfTheUIHasAGermanEntry(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	catalog := langpack.Builtin().Pack("de").Texts[langpack.Editorial]

	literal := `'((?:[^'\\]|\\.)*)'`
	calls := []*regexp.Regexp{
		regexp.MustCompile(`\bt[f]?\(\s*` + literal),                            // t('…'), tf('…')
		regexp.MustCompile(`\btn\([^'"]*?,\s*` + literal + `\s*,\s*` + literal), // tn(n, '…', '…')
	}
	dynamic := regexp.MustCompile(`\bt[fn]?\(\s*[^'\s)]`)     // a call whose text is not a literal
	used, counted := map[string]string{}, map[string]string{} // text → where; for a count: the text for the others
	err := fs.WalkDir(files, ".", func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(filePath, ".js") {
			return err
		}
		b, _ := fs.ReadFile(files, filePath)
		var code []string // the source without lines that are only comments (they show how t() is used)
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") {
				code = append(code, line)
			}
		}
		src := strings.Join(code, "\n")
		unquote := func(text string) string { return strings.ReplaceAll(strings.ReplaceAll(text, `\'`, `'`), `\\`, `\`) }
		for _, m := range calls[0].FindAllStringSubmatch(src, -1) {
			used[unquote(m[1])] = filePath
		}
		for _, m := range calls[1].FindAllStringSubmatch(src, -1) {
			counted[unquote(m[2])] = filePath
			if strings.TrimSpace(m[1]) != m[1] || strings.TrimSpace(m[2]) != m[2] {
				t.Errorf("%s: %q: spaces around a text belong to the code, not to the text", filePath, m[2])
			}
		}
		if filePath != "js/i18n.js" { // the core passes texts on to t()
			for _, loc := range dynamic.FindAllStringIndex(src, -1) {
				if !strings.HasPrefix(src[loc[0]:], "tn(") { // tn's first argument is the number
					t.Errorf("%s: t() needs the text as a literal: %.60q", filePath, src[loc[0]:])
				}
			}
		}
		return nil
	})
	if err != nil || len(used) < 500 {
		t.Fatalf("found %d texts: %v", len(used), err)
	}
	for text, where := range used {
		switch _, ok := catalog[text]; {
		case !ok:
			t.Errorf("%s: %q has no German entry in editorial.yaml", where, text)
		case strings.TrimSpace(text) != text:
			t.Errorf("%s: %q: spaces around a text belong to the code, not to the text", where, text)
		}
	}
	for text, where := range counted {
		if forms := catalog[text].Forms; forms["one"] == "" || forms["other"] == "" {
			t.Errorf("%s: %q, a text for a count, has no German forms for one and other in editorial.yaml", where, text)
		}
	}
	for text := range catalog {
		if _, ok := used[text]; !ok && counted[text] == "" {
			t.Errorf("editorial.yaml: %q is not used any more", text)
		}
	}
}

// Since the UI is translated, German texts in the code are leftovers that would show in every language.
func TestTheCodeHoldsNoGermanTexts(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	german := regexp.MustCompile(`[äöüÄÖÜß„]`)
	umlautToLetters := regexp.MustCompile(`\.replace\(/[äöüß]/g, '(?:ae|oe|ue|ss)'\)`) // slug() turns umlauts into letters
	_ = fs.WalkDir(files, ".", func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(filePath, ".js") || strings.HasSuffix(filePath, ".html")) {
			return err
		}
		b, _ := fs.ReadFile(files, filePath)
		for i, line := range strings.Split(string(b), "\n") {
			code := line
			if j := strings.Index(code, "//"); j >= 0 && !strings.Contains(code[:j], "'") {
				code = code[:j] // a comment
			}
			if german.MatchString(umlautToLetters.ReplaceAllString(code, "")) {
				t.Errorf("%s:%d: German text: %s", filePath, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
}
