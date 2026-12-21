package langpack

import (
	"context"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
)

// The packs of a store are the folders of /languages, each named by the code of its pack; For lays them over the
// built-in ones, leaves out what cannot be read, and sees a change at once after Forget.
func TestTheInstalledPacksOfAStore(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(nil)
	if For(ctx, store) != Builtin() {
		t.Error("a store without packs has the built-in ones")
	}
	put := func(file, content string) {
		t.Helper()
		if err := store.Put(ctx, Dir+"/"+file, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	put("fr/language.yaml", "code: fr\nname: Français\n")
	put("fr/site.yaml", "\"Page not found\": \"Page introuvable\"\n")
	put("de/language.yaml", "code: de\nname: Deutsch\n")
	put("de/site.yaml", "\"Page not found\": \"Nicht da\"\n")
	put("es/language.yaml", "code: it\nname: Italiano\n")
	put("pl/site.yaml", "\"Page not found\": \"Nie znaleziono\"\n")
	Forget()

	folders, err := Installed(ctx, store)
	if err != nil || len(folders) != 4 {
		t.Fatalf("installed: %v %v", folders, err)
	}
	for _, folder := range folders {
		switch folder.Name {
		case "de", "fr":
			if folder.Pack == nil || folder.Err != nil {
				t.Errorf("%s: %v", folder.Name, folder.Err)
			}
		case "es":
			if folder.Err == nil || !strings.Contains(folder.Err.Error(), `the pack of "it" is in the folder "es"`) {
				t.Errorf("es: %v", folder.Err)
			}
		case "pl":
			if folder.Err == nil {
				t.Error("pl has no language.yaml")
			}
		}
	}

	set := For(ctx, store)
	if set.String("fr", Site, "Page not found") != "Page introuvable" {
		t.Errorf("fr: %q", set.String("fr", Site, "Page not found"))
	}
	if set.String("de", Site, "Page not found") != "Nicht da" || set.String("de", Site, "Tags") != "Schlagwörter" {
		t.Errorf("a pack for German lies over the built-in one: %q %q", set.String("de", Site, "Page not found"),
			set.String("de", Site, "Tags"))
	}
	if set.Pack("it") != nil || set.Pack("es") != nil || set.Pack("pl") != nil {
		t.Error("the packs that cannot be read are left out")
	}
	if For(ctx, store) != set {
		t.Error("the set is kept while the store is the same")
	}

	if err := store.Delete(ctx, Dir+"/fr/language.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, Dir+"/fr/site.yaml"); err != nil {
		t.Fatal(err)
	}
	if For(ctx, store).Pack("fr") == nil {
		t.Error("a change shows only after a moment")
	}
	Forget()
	if For(ctx, store).Pack("fr") != nil {
		t.Error("after Forget, the removed pack is gone")
	}
}

// An upload holds the files of a pack only: data, no script or template.
func TestAnUploadedPackHoldsItsFilesOnly(t *testing.T) {
	files := map[string][]byte{
		"language.yaml": []byte("code: fr\nname: Français\n"),
		"site.yaml":     []byte("\"Page not found\": \"Page introuvable\"\n"),
		"README.md":     []byte("# Français\n"),
		"LICENSE":       []byte("CC-BY-4.0\n"),
	}
	pack, err := LoadFiles(files)
	if err != nil || pack.Info.Code != "fr" || len(pack.Texts[Site]) != 1 {
		t.Fatalf("the pack: %v %v", pack, err)
	}
	files["theme/page.html"] = []byte("{{ . }}")
	if _, err := LoadFiles(files); err == nil || !strings.Contains(err.Error(), "theme/page.html: a language pack holds only") {
		t.Errorf("a file of no pack: %v", err)
	}
	for code, valid := range map[string]bool{"fr": true, "pt-BR": true, "gsw": true, "French": false, "pt-br": false, "": false} {
		if ValidCode(code) != valid {
			t.Errorf("ValidCode(%q) = %v", code, !valid)
		}
	}
}
