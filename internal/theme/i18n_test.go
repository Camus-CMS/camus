package theme

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/schema"
)

// The texts of the core (titles, descriptions, labels, help texts and labels of options of its types, elements and
// metadata) and of the built-in theme (descriptions of its settings, and the placeholders its templates give to
// Env.Field: those templates are the views of the core for every theme) are written in English. The core translates its
// own texts, the placeholders and the settings of the built-in theme in site.yaml of the language packs. Every text needs a
// German entry, and no entry may be left over.
func TestTheCoreAndTheBuiltinThemeAreTranslatedIntoGerman(t *testing.T) {
	core, builtin := schema.Core(), mustBuiltin(t).Manifest
	coreTexts, themeTexts := map[string]string{}, map[string]string{} // text → where it is
	add := func(into map[string]string, where, text string) {
		if text != "" {
			into[text] = where
		}
	}
	// the fields of the entries of a list too, which the editor translates as well (localizeFields in js/i18n.js)
	var fields func(where string, defs []schema.FieldDef)
	fields = func(where string, defs []schema.FieldDef) {
		for _, field := range defs {
			add(coreTexts, where+"."+field.Name, field.Label)
			add(coreTexts, where+"."+field.Name, field.Help)
			add(coreTexts, where+"."+field.Name, field.Placeholder)
			for option, label := range field.Labels {
				add(coreTexts, where+"."+field.Name+"."+option, label)
			}
			fields(where+"."+field.Name, field.Fields)
		}
	}
	fields("meta", core.Meta)
	fields("files.meta", core.Files.Meta)
	fields("folders.meta", core.Folders.Meta)
	fields("element_display", core.ElementDisplay.Fields)
	for _, group := range core.ElementDisplay.Groups {
		add(coreTexts, "element_display.groups", group.Label)
	}
	for _, category := range core.ElementCategories {
		add(coreTexts, "element_categories", category.Label)
	}
	for section, defs := range map[string]map[string]schema.TypeDef{"types": core.Types, "elements": core.Elements} {
		for name, def := range defs {
			add(coreTexts, section+"."+name, def.Title)
			add(coreTexts, section+"."+name, def.Description)
			fields(section+"."+name, def.Fields)
			fields(section+"."+name+".meta", def.Meta)
			for _, group := range slices.Concat(def.Groups, def.MetaGroups) {
				add(coreTexts, section+"."+name+".groups", group.Label)
				add(coreTexts, section+"."+name+".groups", group.Help)
			}
		}
	}
	for name, s := range builtin.Settings {
		add(themeTexts, "settings."+name, s.Description)
		for _, pair := range s.Contrast {
			add(themeTexts, "settings."+name+".contrast", pair.Use)
		}
	}
	err := fs.WalkDir(builtinFS, "builtin", func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(filePath, ".gohtml") {
			return err
		}
		src, _ := fs.ReadFile(builtinFS, filePath)
		for _, text := range templateTexts(string(src)) {
			add(coreTexts, filePath, text)
		}
		return nil
	})
	// the texts the core shows visitors itself (the built-in not-found page, the search form, what a preview link says,
	// the question of the script of the statistics), and the titles of the redirects it makes
	goFiles, _ := filepath.Glob("../render/*.go")
	for _, dir := range []string{"../server", "../analytics", "../admin"} {
		more, _ := filepath.Glob(dir + "/*.go")
		goFiles = append(goFiles, more...)
	}
	for _, goFile := range goFiles {
		src, _ := os.ReadFile(goFile)
		for _, match := range coreText.FindAllStringSubmatch(string(src), -1) {
			add(coreTexts, goFile, match[1])
		}
	}
	if err != nil || len(coreTexts) < 60 || len(themeTexts) != 5 {
		t.Fatalf("found %d texts of the core and %d of the theme: %v", len(coreTexts), len(themeTexts), err)
	}
	for _, tc := range []struct {
		file  string
		texts map[string]string
		de    map[string]string
	}{{"site.yaml", coreTexts, germanCore()}, {"site.yaml (the built-in theme)", themeTexts, germanCore()}} {
		for text, where := range tc.texts {
			if tc.de[text] == "" {
				t.Errorf("%s: %q has no German translation in %s", where, text, tc.file)
			}
		}
	}
	for text := range germanCore() {
		if _, ok := coreTexts[text]; !ok && themeTexts[text] == "" {
			t.Errorf("site.yaml: %q is not used any more", text)
		}
	}
	if len(builtin.Translations) > 0 {
		t.Errorf("the built-in theme translates its settings in site.yaml, not in theme.yaml: %v", builtin.Translations)
	}
}

// germanCore are the German texts of the core on the sites (site.yaml), each for any number; a text with forms counts
// for its English text for one as well (see templateTexts).
func germanCore() map[string]string {
	out := map[string]string{}
	for text, translated := range langpack.Builtin().Pack("de").Texts[langpack.Site] {
		out[text] = translated.String()
		if one := countOne[text]; one != "" && translated.Forms["one"] != "" {
			out[one] = translated.Forms["one"]
		}
	}
	return out
}

// The texts a template has: the placeholders it gives to Env.Field, and the texts it shows visitors through Env.T and
// Env.Tn (written as literals, so that they can be found).
var (
	placeholderText = regexp.MustCompile(`\.Env\.Field (?:"[^"]*"|\(printf [^)]*\)) "[^"]*" "([^"]+)"`)
	visitorText     = regexp.MustCompile(`\.T "([^"]+)"`)
	countText       = regexp.MustCompile(`\.Tn \S+ "([^"]+)" "([^"]+)"`)
	coreText        = regexp.MustCompile(`(?:langpack\.Site,\s*|o\.text\(|e\.T\()"([^"]+)"`)
)

func templateTexts(src string) []string {
	var out []string
	for _, match := range placeholderText.FindAllStringSubmatch(src, -1) {
		out = append(out, match[1])
	}
	for _, match := range visitorText.FindAllStringSubmatch(src, -1) {
		out = append(out, match[1])
	}
	for _, match := range countText.FindAllStringSubmatch(src, -1) {
		out = append(out, match[1], match[2])
		countOne[match[2]] = match[1]
	}
	return out
}

// countOne is the English text for one of a text for a count (Env.Tn), by that for the others: a language pack gives
// both as the forms of the second.
var countOne = map[string]string{}

// The shipped themes beside the built-in one (those of the extensions, and themes/paper) are translated like it: every
// description of a setting and every text of their templates has a German entry (their own, or the same text in the
// translations of their extension or of the core), and no entry of their own is left over.
func TestTheShippedThemesAreTranslatedIntoGerman(t *testing.T) {
	coreLabels := map[string]bool{} // the texts of the definitions of the core, which the editorial UI shows
	builtinCore := schema.Core()
	var fields func(defs []schema.FieldDef)
	fields = func(defs []schema.FieldDef) {
		for _, field := range defs {
			coreLabels[field.Label], coreLabels[field.Help], coreLabels[field.Placeholder] = true, true, true
			for _, label := range field.Labels {
				coreLabels[label] = true
			}
			fields(field.Fields)
		}
	}
	fields(builtinCore.Meta)
	fields(builtinCore.Files.Meta)
	fields(builtinCore.Folders.Meta)
	for _, defs := range []map[string]schema.TypeDef{builtinCore.Types, builtinCore.Elements} {
		for _, def := range defs {
			coreLabels[def.Title], coreLabels[def.Description] = true, true
			fields(def.Fields)
			fields(def.Meta)
		}
	}
	dirs, _ := filepath.Glob("../../extensions/*/themes/*")
	dirs = append(dirs, "../../themes/paper")
	core := germanCore()
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, "theme.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := ParseManifest(data)
		if err != nil {
			t.Fatal(err)
		}
		others := map[string]string{} // the translations of the extension the theme belongs to
		if extension, err := os.ReadFile(filepath.Join(dir, "..", "..", "types.yaml")); err == nil {
			source, err := schema.ParseSource(dir, extension)
			if err != nil {
				t.Fatal(err)
			}
			others = source.Translations["de"]
		}
		texts := map[string]string{}
		if manifest.Description != "" {
			texts[manifest.Description] = "theme.yaml"
		}
		for name, setting := range manifest.Settings {
			if setting.Description != "" {
				texts[setting.Description] = "settings." + name
			}
			// what a color stands with, which the settings name beside its contrast
			for _, pair := range setting.Contrast {
				if pair.Use != "" {
					texts[pair.Use] = "settings." + name + ".contrast"
				}
			}
			// the default of a text setting, which a German page shows in German (see Resolved.SettingsIn)
			if text, isText := setting.Default.(string); isText && setting.Type == "text" && text != "" {
				texts[text] = "settings." + name + ".default"
			}
		}
		_ = filepath.WalkDir(filepath.Join(dir, "templates"), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".gohtml") {
				src, _ := os.ReadFile(p)
				for _, text := range templateTexts(string(src)) {
					texts[text] = p
				}
			}
			return nil
		})
		own := manifest.Translations["de"]
		for text, where := range texts {
			if own[text] == "" && others[text] == "" && core[text] == "" {
				t.Errorf("%s: %s: %q has no German translation", dir, where, text)
			}
		}
		// An entry of the theme replaces that of the core for the whole site, in the editorial UI as well: it must not give
		// a label of the core another wording (the theme then needs a text of its own).
		for text, translated := range own {
			if core[text] != "" && core[text] != translated && coreLabels[text] {
				t.Errorf("%s, translations.de: %q replaces the core's %q with %q", dir, text, core[text], translated)
			}
		}
		for text := range own {
			if _, ok := texts[text]; !ok {
				t.Errorf("%s, translations.de: %q is not used", dir, text)
			}
		}
	}
}

// A theme's translations overlay those of the core entry by entry; language codes are checked.
func TestTranslationsOfAThemeOverlayThoseOfTheCore(t *testing.T) {
	m, err := ParseManifest([]byte("version: 1.0.0\ntranslations:\n  de: {Event: Termin, Own text: Eigener Text}\n  fr: {Event: Événement}\n"))
	if err != nil || len(m.Problems()) != 0 {
		t.Fatalf("%v %v", err, m.Problems())
	}
	got := schema.NewRegistry(schema.Core(), langpack.Builtin().Source(), m.Source("theme")).Translations()
	if got["de"]["Event"] != "Termin" || got["de"]["Own text"] != "Eigener Text" || got["de"]["Start"] != "Beginn" || got["fr"]["Event"] != "Événement" {
		t.Errorf("translations: %v", got)
	}
	bad, _ := ParseManifest([]byte("version: 1.0.0\ntranslations:\n  German: {Event: Termin}\n"))
	if problems := strings.Join(bad.Problems(), "\n"); !strings.Contains(problems, `"German" is not a language code`) {
		t.Errorf("problems: %s", problems)
	}
}

// The shipped extensions are translated like the core: every text of their types.yaml (labels, help texts, the
// placeholders of inputs, the tabs of a form) and every placeholder of their templates has a German entry (in the
// extension's own translations, or the same text in the core's), and no entry of the extension is left over.
func TestTheShippedExtensionsAreTranslatedIntoGerman(t *testing.T) {
	dirs, err := os.ReadDir("../../extensions")
	if err != nil || len(dirs) < 2 {
		t.Fatalf("extensions: %v %v", dirs, err)
	}
	core := germanCore()
	for _, dir := range dirs {
		root := filepath.Join("../../extensions", dir.Name())
		texts := map[string]string{}
		if data, err := os.ReadFile(filepath.Join(root, "types.yaml")); err == nil {
			source, err := schema.ParseSource(dir.Name(), data)
			if err != nil {
				t.Fatal(err)
			}
			groupTexts := func(where string, groups []schema.GroupDef) {
				for _, group := range groups {
					texts[group.Label], texts[group.Help] = where+"."+group.Name, where+"."+group.Name
				}
			}
			var fieldTexts func(where string, fields []schema.FieldDef)
			fieldTexts = func(where string, fields []schema.FieldDef) {
				for _, field := range fields {
					at := where + "." + field.Name
					texts[field.Label], texts[field.Help], texts[field.Placeholder] = at, at, at
					for option, label := range field.Labels {
						texts[label] = at + "." + option
					}
					groupTexts(at, field.Groups) // the tabs of the form of an entry of a list
					fieldTexts(at, field.Fields) // the fields of the entries of a list and of an object
				}
			}
			for section, defs := range map[string]map[string]schema.TypeDef{"types": source.Types, "elements": source.Elements} {
				for name, def := range defs {
					for _, text := range []string{def.Title, def.Description} {
						texts[text] = section + "." + name
					}
					groupTexts(section+"."+name, def.Groups) // the tabs of its form, and of its metadata
					groupTexts(section+"."+name+" meta", def.MetaGroups)
					fieldTexts(section+"."+name, append(append([]schema.FieldDef{}, def.Fields...), def.Meta...))
				}
			}
			groupTexts("element_categories", source.ElementCategories)
			for section, additions := range map[string]map[string]schema.Addition{
				"extend": source.Extend, "extend_elements": source.ExtendElements,
			} {
				for name, addition := range additions {
					groupTexts(section+"."+name, addition.Groups)
					groupTexts(section+"."+name+" meta", addition.MetaGroups)
					fieldTexts(section+"."+name, append(append([]schema.FieldDef{}, addition.Fields...), addition.Meta...))
				}
			}
			if data, err := os.ReadFile(filepath.Join(root, "extension.yaml")); err == nil {
				var m ExtensionManifest
				if err := yaml.Unmarshal(data, &m); err != nil {
					t.Fatal(err)
				}
				texts[m.Description] = "extension.yaml" // the title is a name and stays as written
			}
			delete(texts, "")
			own := source.Translations["de"]
			_ = filepath.WalkDir(filepath.Join(root, "templates"), func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.HasSuffix(p, ".gohtml") {
					src, _ := os.ReadFile(p)
					for _, text := range templateTexts(string(src)) {
						texts[text] = p
					}
				}
				return nil
			})
			for text, where := range texts {
				if own[text] == "" && core[text] == "" {
					t.Errorf("%s: %s: %q has no German translation", dir.Name(), where, text)
				}
			}
			for text := range own {
				if _, ok := texts[text]; !ok {
					t.Errorf("%s, translations.de: %q is not used", dir.Name(), text)
				}
			}
		}
	}
}
