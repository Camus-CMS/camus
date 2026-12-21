package theme_test

import (
	"context"
	"slices"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/theme"
)

// switchList is a theme.Switch of the versions it names, as "kind/name@version catalog".
type switchList map[string]bool

func (list switchList) Off(kind theme.Kind, name, version, catalogName string) bool {
	return list[string(kind)+"/"+name+"@"+version+" "+catalogName]
}

func (list switchList) Generation() string {
	if len(list) == 0 {
		return ""
	}
	return "on"
}

// A site that uses a version its catalog switched off is served without it: the built-in theme, with the settings of
// the site it knows, for a theme (one an extension brings with it too), no extension for an extension. Only the version from that catalog
// counts, never one installed by hand; strict mode is no reason to fail, and the HTML a release keeps is rendered with
// what the site uses all the same.
func TestASiteIsServedWithoutWhatItsCatalogSwitchedOff(t *testing.T) {
	ctx := context.Background()
	files := club(map[string]string{
		"/sites/a/_site.yaml":           "type: site\nfields:\n  theme: green\n",
		"/sites/b/_site.yaml":           "type: site\nfields:\n  theme: t\n  extensions: [club]\n  settings: {mode: b}\n",
		"/themes/t/package.yaml":        "catalog: shop\nversion: 1.0.0\n",
		"/extensions/club/package.yaml": "catalog: shop\nversion: 1.0.0\n",
	})
	src := resource.NewMem(files)
	reg := registry(t)
	greenSite, blogSite := reg.Sites()[0], reg.Sites()[1]
	manager, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	manager.Strict = true
	resolve := func(ctx context.Context, sw theme.Switch, contentSite string) *theme.Resolved {
		t.Helper()
		manager.Switch = sw
		named := greenSite
		if contentSite == "b" {
			named = blogSite
		}
		resolved, err := manager.Resolve(ctx, src, named)
		if err != nil {
			t.Fatalf("site %s: %v", contentSite, err)
		}
		return resolved
	}
	extensions := func(resolved *theme.Resolved) []string {
		var names []string
		for _, ext := range resolved.Extensions {
			names = append(names, ext.Name)
		}
		return names
	}

	plain := resolve(ctx, nil, "b")
	if plain.Theme.Name != "t" || !slices.Contains(extensions(plain), "club") || plain.SwitchedOff != nil {
		t.Fatalf("nothing switched off: %s %v %v", plain.Theme.Name, extensions(plain), plain.SwitchedOff)
	}

	themeOff := switchList{"theme/t@1.0.0 shop": true}
	resolved := resolve(ctx, themeOff, "b")
	if resolved.Theme.Name != theme.Builtin || !slices.Equal(resolved.SwitchedOff, []string{"theme t"}) {
		t.Errorf("the theme switched off: %s %v", resolved.Theme.Name, resolved.SwitchedOff)
	}
	if _, set := resolved.Settings["mode"]; set {
		t.Errorf("the settings of the theme switched off must not reach the built-in one: %v", resolved.Settings)
	}
	if !slices.Contains(extensions(resolved), "club") {
		t.Errorf("an extension not switched off stays: %v", extensions(resolved))
	}
	for _, other := range []switchList{{"theme/t@2.0.0 shop": true}, {"theme/t@1.0.0 elsewhere": true}} {
		if resolved := resolve(ctx, other, "b"); resolved.Theme.Name != "t" {
			t.Errorf("another version or catalog switched off (%v) must leave the theme: %s", other, resolved.Theme.Name)
		}
	}
	if resolved := resolve(theme.Unswitched(ctx), themeOff, "b"); resolved.Theme.Name != "t" {
		t.Errorf("the HTML a release keeps is rendered with the theme: %s", resolved.Theme.Name)
	}

	extensionOff := switchList{"extension/club@1.0.0 shop": true}
	resolved = resolve(ctx, extensionOff, "b")
	if resolved.Theme.Name != "t" || slices.Contains(extensions(resolved), "club") ||
		!slices.Equal(resolved.SwitchedOff, []string{"extension club"}) {
		t.Errorf("the extension switched off: %s %v %v", resolved.Theme.Name, extensions(resolved), resolved.SwitchedOff)
	}
	if resolved := resolve(ctx, extensionOff, "a"); resolved.Theme.Name != theme.Builtin ||
		!slices.Contains(resolved.SwitchedOff, "theme green") {
		t.Errorf("the theme of an extension switched off: %s %v", resolved.Theme.Name, resolved.SwitchedOff)
	}

	// A version installed by hand has no catalog that could switch it off.
	_ = src.Delete(ctx, "/themes/t/package.yaml")
	if resolved := resolve(ctx, themeOff, "b"); resolved.Theme.Name != "t" {
		t.Errorf("a theme installed by hand stays: %s", resolved.Theme.Name)
	}
}
