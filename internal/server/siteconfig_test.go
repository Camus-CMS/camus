package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// The settings of a site are saved as a whole, from the form editor: the settings need the role publisher, the theme
// and the extensions the role admin; the version guards against overwriting someone else's change; and the theme's
// description comes with its settings.
func TestTheSettingsOfASiteAreSavedAsAWhole(t *testing.T) {
	env := newEnv(t)
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1.0.0\nsettings:\n  tagline: {type: text, default: Hello, description: Subtitle}\n")
	env.write("themes/mini/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("extensions/club/extension.yaml", "title: Club\nversion: 1.0.0\n")
	env.write("extensions/club/types.yaml", "types:\n  job:\n    title: Job\n")
	editorial := env.handler("editorial")
	onlyEditor := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "eva")
		r.Header.Set("X-Auth-Request-Groups", "editor")
	}
	put := func(body string, as func(*http.Request)) map[string]any {
		t.Helper()
		w := do(editorial, "PUT", "/_camus/api/sites/demo/config", body, as)
		out := map[string]any{"status": float64(w.Code)}
		decodeJSON(t, w, &out)
		out["status"] = float64(w.Code)
		return out
	}

	// The demo site has no _site.yaml yet: a save with the version "" creates it.
	if got := put(`{"settings":{"accent_color":"#0a6e4f"},"version":""}`, onlyEditor); got["status"] != float64(403) {
		t.Errorf("an editor cannot change settings: %v", got)
	}
	got := put(`{"theme":"camus-default","settings":{"accent_color":"#0a6e4f"},"version":""}`, asEditor)
	if got["status"] != float64(200) || !strings.Contains(env.read("sites/demo/_site.yaml"), `accent_color: '#0a6e4f'`) && !strings.Contains(env.read("sites/demo/_site.yaml"), `accent_color: "#0a6e4f"`) {
		t.Fatalf("a publisher saves the settings: %v\n%s", got, env.read("sites/demo/_site.yaml"))
	}
	version, _ := got["version"].(string)
	if data, _ := got["data"].(map[string]any); data["type"] != "site" || version == "" {
		t.Errorf("the answer carries the new version and the data for the form: %v", got)
	}
	if got := put(`{"settings":{},"version":"outdated"}`, asEditor); got["status"] != float64(409) || got["conflict"] != "changed" {
		t.Errorf("a stale version: %v", got)
	}
	if got := put(`{"settings":{"accent_color":"rot"},"version":"`+version+`"}`, asEditor); got["status"] != float64(422) || !strings.Contains(strings.Join(toStrings(got["problems"]), " "), "accent_color") {
		t.Errorf("an invalid setting: %v", got)
	}
	for _, body := range []string{`{"theme":"mini","settings":{},"version":"` + version + `"}`, `{"extensions":["club"],"settings":{"accent_color":"#0a6e4f"},"version":"` + version + `"}`} {
		if got := put(body, asEditor); got["status"] != float64(403) {
			t.Errorf("only an administrator changes the theme or the extensions: %s %v", body, got)
		}
	}
	// An administrator switches the theme: the settings the new theme does not know are dropped and named.
	got = put(`{"theme":"mini","settings":{"accent_color":"#0a6e4f","tagline":"Hi there"},"version":"`+version+`"}`, asAdmin)
	if got["status"] != float64(200) || strings.Join(toStrings(got["dropped_settings"]), ",") != "accent_color" {
		t.Fatalf("switching the theme: %v", got)
	}
	if file := env.read("sites/demo/_site.yaml"); !strings.Contains(file, "theme: mini") || !strings.Contains(file, "tagline: Hi there") || strings.Contains(file, "accent_color") {
		t.Errorf("the new file: %s", file)
	}
	version, _ = got["version"].(string)
	if got := put(`{"extensions":["missing"],"settings":{},"version":"`+version+`"}`, asAdmin); got["status"] != float64(422) {
		t.Errorf("an extension that is not installed: %v", got)
	}
	got = put(`{"extensions":["club"],"settings":{"tagline":"Hi there"},"version":"`+version+`"}`, asAdmin)
	if got["status"] != float64(200) || !strings.Contains(env.read("sites/demo/_site.yaml"), "extensions:\n  - club") {
		t.Errorf("choosing an extension: %v\n%s", got, env.read("sites/demo/_site.yaml"))
	}
	// The description of a theme, for the form when another one is chosen.
	var info struct {
		Title          string
		SettingsSchema map[string]struct{ Type, Default, Description string } `json:"settings_schema"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/themes/mini", asEditor), &info)
	if info.Title != "Mini" || info.SettingsSchema["tagline"].Default != "Hello" {
		t.Errorf("theme: %+v", info)
	}
	if w := do(editorial, "GET", "/_camus/api/themes/missing", asEditor); w.Code != 404 {
		t.Errorf("an unknown theme: %d", w.Code)
	}
}
