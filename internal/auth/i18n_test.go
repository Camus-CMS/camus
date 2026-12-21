package auth

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
)

// The sign-in pages are written in English and translated by web/i18n.js, with the texts of signin.yaml of the language
// packs. Every text of the pages and their scripts, and every message the server gives them, needs a German entry
// there, and no entry may be left over (its placeholders langpack.Load checks).
func TestEveryTextOfTheSignInPagesHasAGermanEntry(t *testing.T) {
	read := func(name string) string {
		b, err := fs.ReadFile(embedded, "web/"+name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	catalog := langpack.Builtin().Pack("de").Texts[langpack.SignIn]

	used := map[string]string{} // text → where it comes from
	for _, page := range []string{"login.html", "setup.html", "connect.html"} {
		for _, m := range regexp.MustCompile(`<title>([^<]*)</title>|data-i18n>([^<]*)<`).FindAllStringSubmatch(read(page), -1) {
			used[strings.Join(strings.Fields(m[1]+m[2]), " ")] = page // as i18n.js reads it, with single spaces
		}
	}
	// t( and its text may stand on two lines, where Prettier breaks a long call
	for _, script := range []string{"i18n.js", "login.js", "setup.js", "connect.js"} {
		for _, m := range regexp.MustCompile(`\bt\(\s*'((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(read(script), -1) {
			used[strings.ReplaceAll(m[1], `\'`, `'`)] = script
		}
	}
	// The messages of the server: the sentences in handlers.go, local.go, passkey.go, reset.go, through.go and oauth.go
	// (without the ones made with Sprintf, which i18n.js matches by pattern) and the reasons why user data is invalid
	// (store.go).
	for file, re := range map[string]*regexp.Regexp{
		"handlers.go": regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"local.go":    regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"passkey.go":  regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"reset.go":    regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"through.go":  regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"oauth.go":    regexp.MustCompile(`"([A-Z][^"%]*\.)"`),
		"store.go":    regexp.MustCompile(`fmt\.Errorf\(\s*"%w: ([^"%]+)",\s*ErrInvalid,?\s*\)`),
	} {
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(code), -1) {
			used[m[1]] = file
		}
	}
	if len(used) < 40 {
		t.Fatalf("found only %d texts: %v", len(used), used)
	}

	for text, where := range used {
		if _, ok := catalog[text]; !ok {
			t.Errorf("%s: %q has no German entry in signin.yaml", where, text)
		}
	}
	for text := range catalog {
		if _, ok := used[text]; !ok {
			t.Errorf("signin.yaml: %q is not used any more", text)
		}
	}
}
