package langpack

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// A pack is read as Camus reads an installed one: what is wrong with a text is a problem, and the text is left out; the
// others count.
func TestAPackKeepsThePlaceholdersAndTheKeysOfCamus(t *testing.T) {
	pack, err := Load(fstest.MapFS{
		"language.yaml": {Data: []byte("code: fr\nname: Français\nversion: 1.0.0\n")},
		"editorial.yaml": {Data: []byte(`
"Delete “{name}”?": "Supprimer « {name} » ?"
"Delete {n} files?": "Supprimer les fichiers ?"
"{n} files": {"one": "{n} fichier", "other": "{n} fichiers"}
"One file": {"one": "Un fichier"}
"Folder": {"one": "Dossier", "lots": "Dossiers", "other": "Dossiers"}
"Untranslated": ""
"Empty forms": {"one": "", "other": ""}
true: "vrai"
`)},
		"visitors.yaml": {Data: []byte(`
"signin.title": "Se connecter"
"signin.unknown": "Inconnu"
"enter.intro": "Se connecter au compte ?"
`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	texts := pack.Texts[Editorial]
	if texts["Delete “{name}”?"].Plain != "Supprimer « {name} » ?" || texts["{n} files"].For("fr", 0) != "{n} fichier" {
		t.Errorf("the texts: %v", texts)
	}
	for _, dropped := range []string{"Delete {n} files?", "One file", "Folder", "Untranslated", "Empty forms"} {
		if _, ok := texts[dropped]; ok {
			t.Errorf("%q is kept", dropped)
		}
	}
	if pack.Texts[Visitors]["signin.title"].Plain != "Se connecter" || len(pack.Texts[Visitors]) != 1 {
		t.Errorf("the texts of the visitors: %v", pack.Texts[Visitors])
	}
	problems := strings.Join(pack.Problems, "\n")
	for _, want := range []string{
		`editorial.yaml: "Delete {n} files?": the translation has the placeholders [], the text [{n}]`,
		`editorial.yaml: "One file": the forms need one for "other"`,
		`editorial.yaml: "Folder": "lots" is no form`,
		"editorial.yaml: true: a text must be in quotes",
		`visitors.yaml: "signin.unknown" is no text of Camus`,
		`visitors.yaml: "enter.intro": the translation has the placeholders [], the text [{email}]`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("no problem %q in\n%s", want, problems)
		}
	}
	if pack.Formats != nil {
		t.Errorf("formats without formats.yaml: %v", pack.Formats)
	}

	for manifest, want := range map[string]string{
		"name: Français\n":                       "code",
		"code: French\nname: Français\n":         "is no language code",
		"code: fr\n":                             "the name of the language is missing",
		"code: fr\nname: Français\nversion: 1\n": "version",
		"code: fr\nname: F\nhomepage: ftp://x\n": "homepage",
		"code: fr\nname: F\nwhat: ever\n":        "unknown field",
	} {
		if _, err := Load(fstest.MapFS{"language.yaml": {Data: []byte(manifest)}}); err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", manifest, err)
		}
	}
}

// The forms of a text go by the plural rules of CLDR: those of the language, a single number before them.
func TestTheFormsGoByThePluralRulesOfTheLanguage(t *testing.T) {
	for _, tc := range []struct {
		lang string
		n    int
		want string
	}{
		{"en", 0, "other"},
		{"en", 1, "one"},
		{"de", 1, "one"},
		{"fr", 0, "one"},
		{"fr", 2, "other"},
		{"pl", 1, "one"},
		{"pl", 3, "few"},
		{"pl", 5, "many"},
		{"pl", 22, "few"},
		{"ru", 21, "one"},
		{"ar", 0, "zero"},
		{"ar", 2, "two"},
		{"ja", 1, "other"},
		{"xx", 1, "one"},
	} {
		if got := Category(tc.lang, tc.n); got != tc.want {
			t.Errorf("Category(%s, %d) = %s, want %s", tc.lang, tc.n, got, tc.want)
		}
	}
	every := Text{Forms: map[string]string{
		"=1": "Ежедневно", "one": "Каждый {n} день", "few": "Каждые {n} дня",
		"other": "Каждые {n} дней",
	}}
	for n, want := range map[int]string{1: "Ежедневно", 21: "Каждый {n} день", 3: "Каждые {n} дня", 5: "Каждые {n} дней"} {
		if got := every.For("ru", n); got != want {
			t.Errorf("For(ru, %d) = %s", n, got)
		}
	}
	if got := slices.Collect(slices.Values(categories("pl"))); !slices.Equal(got, []string{"one", "few", "many", "other"}) {
		t.Errorf("the categories of Polish: %v", got)
	}
}

// A pack for a language of the set overlays it text by text; one for a region (de-CH) has the texts it lacks from its
// base language, then English. Formats come from the first that has them.
func TestAPackOverlaysTheLanguageItIsFor(t *testing.T) {
	du := mustLoad(t, fstest.MapFS{
		"language.yaml": {Data: []byte("code: de\nname: Deutsch (du)\n")},
		"visitors.yaml": {Data: []byte(`"signin.intro": "Melde dich mit deiner E-Mail-Adresse und deinem Passwort an."` + "\n")},
	})
	swiss := mustLoad(t, fstest.MapFS{
		"language.yaml": {Data: []byte("code: de-CH\nname: Deutsch (Schweiz)\n")},
		"site.yaml":     {Data: []byte(`"Tags": "Stichwörter"` + "\n")},
	})
	set := NewSet(Builtin().Pack("de"), du, swiss)
	if got := set.String("de", Visitors, "signin.intro"); !strings.HasPrefix(got, "Melde dich") {
		t.Errorf("the overlaid text: %s", got)
	}
	if got := set.String("de", Visitors, "signin.title"); got != "Anmelden" {
		t.Errorf("a text the overlay lacks: %s", got)
	}
	if got := set.String("de-CH", Site, "Tags"); got != "Stichwörter" {
		t.Errorf("the text of the region: %s", got)
	}
	if got := set.String("de-CH", Site, "Author"); got != "Autor oder Autorin" {
		t.Errorf("a text of the base language: %s", got)
	}
	if got := set.String("de-AT", Visitors, "signin.title"); got != "Anmelden" || set.Resolve("de-AT") != "de" {
		t.Errorf("a region without a pack: %s, %s", got, set.Resolve("de-AT"))
	}
	if got := set.String("fr", Visitors, "signin.title"); got != "Sign in" || set.Resolve("fr") != "en" {
		t.Errorf("a language without a pack: %s", got)
	}
	if got := set.String("fr", Site, "Tags"); got != "Tags" {
		t.Errorf("a text by English text without a pack: %s", got)
	}
	if got := set.Plural("fr", Editors, "digest.subj", 0); !strings.Contains(got, "{n} messages") {
		t.Errorf("an English text goes by the English rules: %s", got)
	}
	if set.Formats("de-CH") != Builtin().Formats("de") || set.Formats("fr") != Builtin().Formats("en") {
		t.Error("the formats of a region and of a language without a pack")
	}
	if got := set.Languages(); len(got) != 3 || got[0].Code != "en" || got[1] != (Language{"de", "Deutsch (du)"}) {
		t.Errorf("the languages: %v", got)
	}
	if source := set.Source(); source.Translations["de-CH"]["Tags"] != "Stichwörter" ||
		source.Plurals["de"]["{n} pages found for “{q}”."]["one"] == "" {
		t.Errorf("the source of the sites: %v", source.Translations["de-CH"])
	}
}

// The built-in German pack writes dates as Camus always did; English as well.
func TestTheFormatsOfTheBuiltinLanguages(t *testing.T) {
	de, en := Builtin().Formats("de"), Builtin().Formats("en")
	at := time.Date(2026, 10, 3, 20, 0, 0, 0, time.UTC)
	for got, want := range map[string]string{
		de.Date("full", at):                             "Sa., 3. Oktober 2026",
		de.Date("medium", at):                           "3.10.2026",
		de.Date("short", at):                            "03.10.2026",
		de.TimeSpan(at, at.Add(150*time.Minute)):        "20:00–22:30 Uhr",
		en.Date("full", at):                             "Sat, 3 October 2026",
		en.Date("medium", at):                           "3 Oct 2026",
		en.TimeAt(at.Add(30 * time.Minute)):             "8:30 pm",
		en.TimeSpan(at.Add(-9*time.Hour), at):           "11 am–8 pm",
		en.TimeSpan(at, at.Add(150*time.Minute)):        "8–10:30 pm",
		en.Join([]string{"a", "b", "c"}):                "a, b and c",
		en.OrdinalOf(1) + en.OrdinalOf(12):              "1st12th",
		en.OrdinalOf(23) + en.OrdinalOf(111):            "23rd111th",
		en.Number("1.5 MB") + " " + de.Number("1.5 MB"): "1.5 MB 1,5 MB",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	rule := Rule{Every: "month", Interval: 1, Nth: -1, Days: []time.Weekday{time.Friday}, Count: 4}
	if got := de.Repeat(rule) + " / " + en.Repeat(rule); got != "Jeden Monat am letzten Freitag, 4-mal / Every month on the last Friday, 4 times" {
		t.Errorf("the rule: %s", got)
	}

	// formats.yaml of a pack is complete, its patterns have their placeholders, else English applies
	_, problems := readFormats([]byte("full: \"{weekday}, {hour}\"\nweekdays: [a, b]\n"))
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"weekdays needs 7 names", "full: {hour} is no placeholder of it", "long is missing"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no problem %q in\n%s", want, joined)
		}
	}
}

// The template of a pack has every text of Camus, the translations a pack has already, and forms for the plural
// categories of the language; read back, it is a pack.
func TestTheTemplateOfAPack(t *testing.T) {
	files := unzip(t, mustTemplate(t, "de"))
	pack := mustLoad(t, files)
	if len(pack.Problems) > 0 || pack.Info.Name != "Deutsch" {
		t.Fatalf("the German template: %v %v", pack.Info, pack.Problems)
	}
	if coverage := CoverageOf(pack); coverage.Translated() != coverage.Total() || coverage.Total() < 3000 {
		t.Errorf("the German template: %d of %d", coverage.Translated(), coverage.Total())
	}

	files = unzip(t, mustTemplate(t, "pl"))
	editorial := string(files["editorial.yaml"].Data)
	if !strings.Contains(editorial, "# de: \"„{name}“ gibt es schon.\"\n\"“{name}” already exists.\": \"\"\n") ||
		!strings.Contains(editorial, `"{n} files": {"one": "", "few": "", "many": "", "other": ""}`) {
		t.Errorf("editorial.yaml of the Polish template:\n%.600s", editorial)
	}
	if visitors := string(files["visitors.yaml"].Data); !strings.Contains(visitors, "# en: \"Sign in\"\n# de: \"Anmelden\"\n\"signin.title\": \"\"\n") {
		t.Errorf("visitors.yaml of the Polish template:\n%.400s", visitors)
	}
	if _, err := Load(files); err == nil || !strings.Contains(err.Error(), "name of the language is missing") {
		t.Errorf("the name is to be filled in: %v", err)
	}
	files["language.yaml"].Data = []byte("code: pl\nname: Polski\n")
	pack = mustLoad(t, files)
	if coverage := CoverageOf(pack); len(pack.Problems) > 0 || coverage.Translated() != 0 || pack.Formats == nil {
		t.Errorf("the empty Polish template: %d translated, %v", coverage.Translated(), pack.Problems)
	}
	if _, err := Builtin().Template("Polish"); err == nil {
		t.Error("a template for no language code")
	}
}

// The pages of the editorial server get their texts in the language the browser chose, where the set has it.
func TestTheScriptOfTheChosenLanguage(t *testing.T) {
	set := Builtin()
	r := httptest.NewRequest("GET", "/_camus/ui/lang.js", nil)
	if set.Chosen(r) != "en" {
		t.Error("without a choice")
	}
	r.AddCookie(&http.Cookie{Name: Cookie, Value: "de"})
	script := string(set.Script(set.Chosen(r), Editorial))
	if !strings.HasPrefix(script, `window.CamusLanguage = {"dir":"ltr","lang":"de","languages":{"de":"Deutsch","en":"English"},"order":["en","de"],"texts":{`) ||
		!strings.Contains(script, `"{n} files":{"one":"{n} Datei","other":"{n} Dateien"}`) {
		t.Errorf("the script: %.300s", script)
	}
	r = httptest.NewRequest("GET", "/_camus/ui/lang.js", nil)
	r.AddCookie(&http.Cookie{Name: Cookie, Value: "fr"})
	if set.Chosen(r) != "en" {
		t.Error("a language the set does not have")
	}

	arabic := mustLoad(t, fstest.MapFS{"language.yaml": {Data: []byte("code: ar\nname: العربية\n")}})
	script = string(NewSet(arabic).Script("ar", Editorial))
	if !strings.HasPrefix(script, `window.CamusLanguage = {"dir":"rtl","lang":"ar",`) {
		t.Errorf("a language written from right to left: %.100s", script)
	}
}

// A language whose script goes from right to left is written so; every other one from left to right, a code that is
// none included.
func TestTheDirectionOfALanguage(t *testing.T) {
	for _, lang := range []string{"ar", "ar-EG", "he", "fa", "ur", "yi", "ps", "ckb", "dv", "syr"} {
		if Direction(lang) != "rtl" {
			t.Errorf("%s: want rtl, got %s", lang, Direction(lang))
		}
	}
	for _, lang := range []string{"en", "de", "pt-BR", "ku", "az", "pa", "zh", "ja", "", "not a code"} {
		if Direction(lang) != "ltr" {
			t.Errorf("%q: want ltr, got %s", lang, Direction(lang))
		}
	}
}

func mustLoad(t *testing.T, files fstest.MapFS) *Pack {
	t.Helper()
	pack, err := Load(files)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func mustTemplate(t *testing.T, code string) []byte {
	t.Helper()
	data, err := Builtin().Template(code)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// unzip reads the folder of a template into files.
func unzip(t *testing.T, data []byte) fstest.MapFS {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, file := range archive.File {
		_, name, _ := strings.Cut(file.Name, "/")
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(r)
		_ = r.Close()
		files[name] = &fstest.MapFile{Data: content}
	}
	return files
}
