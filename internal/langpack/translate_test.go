package langpack

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// A translator sees every text of Camus in a part, in the order of the template, with the translation the language has,
// what the language beside it has, and whether it takes a form for each plural category.
func TestTheEntriesToTranslate(t *testing.T) {
	french := mustLoad(t, fstest.MapFS{
		"language.yaml":  {Data: []byte("code: fr\nname: Français\n")},
		"editorial.yaml": {Data: []byte(`"Changes": "Modifications"` + "\n")},
	})
	set := NewSet(Builtin().Pack("de"), french)
	entries := set.Entries("fr", Editorial, "de")
	if len(entries) != len(camusTexts(Editorial)) {
		t.Fatalf("%d entries, %d texts", len(entries), len(camusTexts(Editorial)))
	}
	byKey := map[string]Entry{}
	for _, entry := range entries {
		byKey[entry.Key] = entry
	}
	if changes := byKey["Changes"]; changes.Text != "Modifications" || changes.Reference != "Änderungen" ||
		changes.Plural {
		t.Errorf("Changes: %+v", changes)
	}
	if files := byKey["{n} files"]; !files.Plural || files.Text != nil {
		t.Errorf("a text with a number has forms, and none yet: %+v", files)
	}
	if beside := set.Entries("fr", Editorial, ""); beside[0].Reference != nil {
		t.Errorf("without a language beside it: %+v", beside[0])
	}
	keyed := set.Entries("fr", Editors, "de")
	if keyed[0].Key != "what" || keyed[0].English != "changes" || keyed[0].Reference == nil {
		t.Errorf("a part by key names the English text: %+v", keyed[0])
	}
	if !slices.Equal(Forms("ru"), []string{"one", "few", "many", "other"}) ||
		!slices.Equal(Forms("ja"), []string{"other"}) {
		t.Errorf("the forms: %v %v", Forms("ru"), Forms("ja"))
	}
}

// One text is checked as Load would check it, and SetText writes the file anew around it, in the order of the
// template, with the texts of others kept at the end.
func TestATextIsTranslatedOneByOne(t *testing.T) {
	for _, tc := range []struct {
		name string
		part Part
		key  string
		text Text
		want string
	}{
		{"unknown", Editorial, "No text of Camus", Text{Plain: "x"}, "no text of Camus"},
		{"unknown key", Editors, "no-key", Text{Plain: "x"}, "no text of Camus"},
		{"a placeholder lost", Editorial, "“{name}” already exists.", Text{Plain: "Existe déjà."}, "placeholders"},
		{"no other", Editorial, "{n} files", Text{Forms: map[string]string{"one": "{n} fichier"}}, `"other"`},
		{"no form", Editorial, "{n} files", Text{Forms: map[string]string{"lots": "x", "other": "x"}}, "no form"},
		{"a placeholder of the key", Editors, "from", Text{Plain: " de l’espace"}, "placeholders"},
	} {
		if err := CheckText(tc.part, tc.key, tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if err := CheckText(Editorial, "No text of Camus", Text{}); !errors.Is(err, ErrNoText) {
		t.Errorf("an unknown key, even to take away: %v", err)
	}
	for _, text := range []Text{{}, {Plain: "« {name} » existe déjà."}} {
		if err := CheckText(Editorial, "“{name}” already exists.", text); err != nil {
			t.Errorf("%+v: %v", text, err)
		}
	}
	if err := CheckText(Editorial, "{n} files", Text{Forms: map[string]string{"one": "Un fichier",
		"other": "{n} fichiers"}}); err != nil {
		t.Errorf("a form may leave out the number: %v", err)
	}

	for _, value := range []any{nil, " ", map[string]any{"one": "", "other": " "}} {
		if text, err := TextOf(value); err != nil || !text.Empty() {
			t.Errorf("%v is no text: %+v %v", value, text, err)
		}
	}
	if text, err := TextOf(map[string]any{"one": "", "other": "{n} fichiers"}); err != nil ||
		len(text.Forms) != 1 || text.Forms["other"] != "{n} fichiers" {
		t.Errorf("a blank form is left out: %+v %v", text, err)
	}
	if _, err := TextOf(42); err == nil {
		t.Error("a number is no text")
	}

	// The file follows the order of the template, whichever text is saved first.
	data, err := SetText(nil, Editorial, "Changes", Text{Plain: "Modifications"})
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte(`"A text of an extension": "Un texte d’une extension"`+"\n")...)
	data, err = SetText(data, Editorial, "“{name}” already exists.", Text{Plain: "« {name} » existe déjà."})
	if err != nil {
		t.Fatal(err)
	}
	data, err = SetText(data, Editorial, "{n} files",
		Text{Forms: map[string]string{"one": "{n} fichier", "other": "{n} fichiers"}})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	order := func(key string) int { return slices.Index(camusTexts(Editorial), key) }
	want := []string{
		`"Changes": "Modifications"`,
		`"“{name}” already exists.": "« {name} » existe déjà."`,
		`"{n} files": {"one": "{n} fichier", "other": "{n} fichiers"}`,
	}
	slices.SortFunc(want, func(one, other string) int {
		return order(one[1:strings.Index(one, `":`)]) - order(other[1:strings.Index(other, `":`)])
	})
	want = append([]string{"# editorial.yaml: the English text → its translation."}, want...)
	want = append(want, `"A text of an extension": "Un texte d’une extension"`)
	if !slices.Equal(lines, want) {
		t.Errorf("the file:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	pack := mustLoad(t, fstest.MapFS{
		"language.yaml":  {Data: []byte("code: fr\nname: Français\n")},
		"editorial.yaml": {Data: data},
	})
	if len(pack.Problems) > 0 || pack.Texts[Editorial]["{n} files"].Forms["one"] != "{n} fichier" {
		t.Errorf("Load reads what SetText writes: %v %+v", pack.Problems, pack.Texts[Editorial])
	}
	data, err = SetText(data, Editorial, "Changes", Text{})
	if err != nil || strings.Contains(string(data), "Modifications") {
		t.Errorf("an empty text takes the translation away: %s %v", data, err)
	}
	if _, err := SetText([]byte("{broken"), Editorial, "Changes", Text{Plain: "x"}); err == nil {
		t.Error("a file that is no YAML")
	}
}

// language.yaml and formats.yaml are written and checked as a whole.
func TestTheManifestAndTheFormatsOfATranslation(t *testing.T) {
	if _, err := (Info{Code: "fr"}).YAML(); err == nil || !strings.Contains(err.Error(), "name") {
		t.Errorf("a pack without a name: %v", err)
	}
	data, err := Info{Code: "fr", Name: "Français", Version: "0.1.0", Author: "Volunteers"}.YAML()
	if err != nil {
		t.Fatal(err)
	}
	pack := mustLoad(t, fstest.MapFS{"language.yaml": {Data: data}})
	if pack.Info.Name != "Français" || pack.Info.Author != "Volunteers" {
		t.Errorf("Load reads what YAML writes: %+v", pack.Info)
	}
	english, own, err := Builtin().FormatsOf("fr")
	if err != nil || own || !strings.HasPrefix(string(english), "# As English writes them") {
		t.Errorf("a language without formats starts from those of English: %v %.60s", err, english)
	}
	if problems := CheckFormats(english); len(problems) > 0 {
		t.Errorf("the formats of English: %v", problems)
	}
	german, own, err := Builtin().FormatsOf("de")
	if err != nil || !own || !strings.Contains(string(german), "Januar") || len(CheckFormats(german)) > 0 {
		t.Errorf("a language with formats: %v %v %v", own, err, CheckFormats(german))
	}
	if problems := CheckFormats([]byte("weekdays: [Sun]\n")); len(problems) == 0 {
		t.Error("formats that are not complete")
	}
}
