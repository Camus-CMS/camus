package theme

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
)

func mustBuiltin(t *testing.T) *Theme {
	t.Helper()
	builtin, err := BuiltinTheme()
	if err != nil {
		t.Fatal(err)
	}
	return builtin
}

// Every core element and every core type that shows something has a view in the built-in theme, which every theme falls
// back on. A redirect shows nothing, and a pattern is shown in the pages that show it (the element "pattern"), never as
// a page of its own.
func TestTheBuiltinThemeShowsTheCore(t *testing.T) {
	builtin := mustBuiltin(t)
	for name := range schema.Core().Elements {
		if builtin.ElementTemplate(name) == nil {
			t.Errorf("core element %q has no template", name)
		}
	}
	for name := range schema.Core().Types {
		if name != "redirect" && name != schema.PatternType && builtin.tpl.Lookup(name+".full.gohtml") == nil {
			t.Errorf("core type %q has no full view", name)
		}
	}
	if problems := builtin.Manifest.Problems(); len(problems) != 0 {
		t.Errorf("the built-in manifest must be valid: %v", problems)
	}
	if len(builtin.Manifest.Types)+len(builtin.Manifest.Elements)+len(builtin.Manifest.Meta) != 0 {
		t.Error("the built-in theme defines no types, elements or metadata: they are the core's")
	}
}

// Aurora is an extension: its types.yaml adds the type of its home page to the core, and to the article and the page the
// pages they show as cards at their end (a list of references); its theme (themes/aurora) defines none.
func TestAuroraIsAnExtensionWithItsOwnHomeType(t *testing.T) {
	dir, err := resource.NewFS("../../extensions")
	if err != nil {
		t.Fatal(err)
	}
	vfs := resource.NewVFS()
	if err := vfs.Mount(ExtensionsDir, dir); err != nil {
		t.Fatal(err)
	}
	x, err := LoadExtension(context.Background(), vfs, "aurora")
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Join(sortedKeys(x.Source.Types), ",") + " + " + strings.Join(sortedKeys(x.Source.Extend), ",")
	if names != "home + article,page" || len(x.Themes) != 1 || x.Themes[0] != "aurora" {
		t.Errorf("Aurora brings the type home, fields of article and page, and the theme aurora: %v %v", names, x.Themes)
	}
	reg := schema.NewRegistry(schema.Core(), x.Source)
	if problems := append(x.Source.Problems(), reg.Problems()...); len(problems) != 0 {
		t.Errorf("Aurora agrees with the core: %v", problems)
	}
	field := func(def schema.TypeDef, name string) schema.FieldDef {
		for _, f := range def.Fields {
			if f.Name == name {
				return f
			}
		}
		return schema.FieldDef{}
	}
	for _, name := range []string{"article", "page"} {
		def, _ := reg.Type(name)
		if related := field(def, "related"); related.Type != "references" || related.Only != "page" || def.Origin != "core" {
			t.Errorf("Aurora adds the related pages to the core type %s: %+v", name, related)
		}
	}
	for _, name := range []string{"article", "page", "event", "event-list", "article-list", "redirect", "home"} {
		if _, ok := reg.Type(name); !ok {
			t.Errorf("a site with Aurora has the type %q", name)
		}
	}
	data, err := os.ReadFile("../../extensions/aurora/themes/aurora/theme.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(data)
	if err != nil || len(m.Problems()) != 0 || len(m.Types) != 0 {
		t.Errorf("the theme itself defines no types: %v %v", err, m.Problems())
	}
}

// Every element of the shipped extensions is in one of the categories of the core, under which the dialog that adds an
// element shows it, and each extension agrees with the core.
func TestEveryElementOfTheShippedExtensionsIsInACategory(t *testing.T) {
	dir, err := resource.NewFS("../../extensions")
	if err != nil {
		t.Fatal(err)
	}
	vfs := resource.NewVFS()
	if err := vfs.Mount(ExtensionsDir, dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("../../extensions")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		x, err := LoadExtension(context.Background(), vfs, entry.Name())
		if err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		reg := schema.NewRegistry(schema.Core(), x.Source)
		if problems := append(x.Source.Problems(), reg.Problems()...); len(problems) != 0 {
			t.Errorf("%s agrees with the core: %v", entry.Name(), problems)
		}
		for name, def := range x.Source.Elements {
			if def.Category == "" {
				t.Errorf("%s: the element %q is in no category", entry.Name(), name)
			}
		}
	}
}
