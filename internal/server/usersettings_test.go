package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// Every signed-in person chooses the color scheme of the UI for themselves: /me returns it, PATCH /me/settings changes
// it, and it is kept on the server, whatever way they signed in (here: a gateway, whose users have no account of the
// built-in login).
func TestEveryUserChoosesTheColorSchemeOfTheUIForThemselves(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	theme := func(opts ...any) string {
		var me struct {
			Settings struct {
				Theme string `json:"theme"`
			} `json:"settings"`
		}
		w := do(editorial, "GET", "/_camus/api/me", opts...)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &me) != nil {
			t.Fatalf("/me: %d %s", w.Code, w.Body)
		}
		return me.Settings.Theme
	}
	if got := theme(asEditor); got != "system" {
		t.Fatalf("nobody chose anything yet: the system setting, got %q", got)
	}
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"theme":"dark"}`, asEditor); w.Code != 200 || theme(asEditor) != "dark" {
		t.Fatalf("choosing dark: %d %s", w.Code, w.Body)
	}
	if got := theme(asAdmin); got != "system" {
		t.Errorf("another user keeps their own choice, got %q", got)
	}
	if got := theme(asEditor); got != "dark" {
		t.Errorf("the choice is kept, got %q", got)
	}
	if env.handler("editorial"); theme(asEditor) != "dark" {
		t.Errorf("also by the next server")
	}
	for body, status := range map[string]int{
		`{"theme":"sepia"}`: http.StatusUnprocessableEntity, // a scheme the UI does not know
		`{"color":"dark"}`:  http.StatusBadRequest,          // a setting this server does not know
		`not json`:          http.StatusBadRequest,
	} {
		if w := do(editorial, "PATCH", "/_camus/api/me/settings", body, asEditor); w.Code != status {
			t.Errorf("%s: want %d, got %d %s", body, status, w.Code, w.Body)
		}
	}
	if got := theme(asEditor); got != "dark" {
		t.Errorf("refused changes change nothing, got %q", got)
	}
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"theme":"light"}`); w.Code != http.StatusUnauthorized {
		t.Errorf("not signed in: %d", w.Code)
	}
	// The language and the start: a site of the configuration and an area every editor has.
	var settings map[string]any
	w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"language":"de","start_site":"blog","start_view":"content"}`, asEditor)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &settings) != nil ||
		settings["language"] != "de" || settings["start_site"] != "blog" || settings["start_view"] != "content" || settings["theme"] != "dark" || settings["keep_drafts"] != false {
		t.Fatalf("language and start: %d %s", w.Code, w.Body)
	}
	// Leaving an editor asks what becomes of the draft, unless the user always keeps drafts.
	w = do(editorial, "PATCH", "/_camus/api/me/settings", `{"keep_drafts":true}`, asEditor)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &settings) != nil || settings["keep_drafts"] != true || settings["start_view"] != "content" {
		t.Fatalf("always keep drafts: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"keep_drafts":"ja"}`, asEditor); w.Code != http.StatusBadRequest {
		t.Errorf("keep_drafts is true or false: %d %s", w.Code, w.Body)
	}
	for body, status := range map[string]int{
		`{"start_site":"shop"}`:  http.StatusUnprocessableEntity, // not a site of this server
		`{"start_view":"users"}`: http.StatusUnprocessableEntity, // only for administrators
		`{"language":"fr"}`:      http.StatusUnprocessableEntity,
	} {
		if w := do(editorial, "PATCH", "/_camus/api/me/settings", body, asEditor); w.Code != status {
			t.Errorf("%s: want %d, got %d %s", body, status, w.Code, w.Body)
		}
	}
	crossSite := func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"theme":"light"}`, asEditor, crossSite); w.Code != http.StatusForbidden || theme(asEditor) != "dark" {
		t.Errorf("another site cannot change it for the user: %d", w.Code)
	}
}
