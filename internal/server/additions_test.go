package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/camus-cms/camus/internal/admin"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/site"
)

// notesRuns counts how often the work of the addition of these tests began.
var notesRuns atomic.Int32

// The addition of these tests, as a program of its own would bring one (see server.RegisterAddition): with the section
// test_addition, notes that whoever is signed in reads and writes, kept where the section says; the editors of a site,
// which an administrator sets through ChangeSite; and an e-mail to a person.
func init() {
	config.RegisterSection("test_addition")
	server.RegisterAddition(func(ctx context.Context, cfg *config.Config, api *admin.API,
		private server.PrivateStorage,
	) (*admin.Addition, error) {
		var settings struct {
			Store config.Mount `yaml:"store"`
		}
		if err := cfg.Section("test_addition", &settings); err != nil || settings.Store.Dir == "" {
			return nil, err
		}
		settings.Store.DefaultDir("./data/notes")
		store, err := private(ctx, "test_addition.store", settings.Store)
		if err != nil {
			return nil, err
		}
		return &admin.Addition{
			Name: "notes",
			Routes: []admin.Route{
				{Pattern: "GET /_camus/api/notes", Handle: func(w http.ResponseWriter, r *http.Request,
					who *authz.Principal,
				) {
					note := ""
					if found, err := store.Get(r.Context(), "/note.txt"); err == nil {
						note = string(found.Data)
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]string{"user": who.User, "note": note})
				}},
				{Pattern: "PUT /_camus/api/notes", Handle: func(w http.ResponseWriter, r *http.Request,
					_ *authz.Principal,
				) {
					data, _ := io.ReadAll(r.Body)
					if err := store.Put(r.Context(), "/note.txt", data); err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				}},
				{Pattern: "POST /_camus/api/notes/editors/{site}", Role: admin.RoleAdmin, Handle: func(
					w http.ResponseWriter, r *http.Request, _ *authz.Principal,
				) {
					data, _ := io.ReadAll(r.Body)
					err := api.ChangeSite(r.Context(), r.PathValue("site"), func(definition *site.Definition) {
						definition.Editors.Users = strings.Fields(string(data))
						if r.URL.Query().Get("host") != "" {
							definition.Hosts = []string{r.URL.Query().Get("host")}
						}
					})
					var problems *admin.ErrSiteProblems
					switch {
					case errors.As(err, &problems):
						http.Error(w, err.Error(), http.StatusUnprocessableEntity)
					case errors.Is(err, resource.ErrNotFound):
						http.Error(w, err.Error(), http.StatusNotFound)
					case err != nil:
						http.Error(w, err.Error(), http.StatusInternalServerError)
					default:
						w.WriteHeader(http.StatusNoContent)
					}
				}},
				{Pattern: "POST /_camus/api/notes/tell/{user}", Role: admin.RoleAdmin, Handle: func(
					w http.ResponseWriter, r *http.Request, _ *authz.Principal,
				) {
					err := api.Tell(r.Context(), r.PathValue("user"), "note", func(lang string) (string, string) {
						return "A note (" + lang + ")", "Read the note."
					})
					if err != nil {
						http.Error(w, err.Error(), http.StatusConflict)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				}},
			},
			Me: func(_ context.Context, who *authz.Principal) any {
				return map[string]bool{"writes": slices.Contains(who.Roles, "editor")}
			},
			Run: func(_ context.Context) { notesRuns.Add(1) },
		}, nil
	})
}

// A program adds routes to the editorial API: served as Core serves its own, to whoever is signed in where they name no
// role, with what they keep in a storage of their own; what its part of the UI needs to know is in the answer of
// /_camus/api/me, and its work runs while the server does.
func TestAProgramAddsRoutesToTheEditorialAPI(t *testing.T) {
	env := newEnv(t)
	env.configure("test_addition: {store: {dir: " + t.TempDir() + "}}\n")
	before := notesRuns.Load()
	editorial := env.handler("editorial")
	asNora := as("nora", "") // signed in, without a role

	if w := do(editorial, "GET", "/_camus/api/notes"); w.Code != http.StatusUnauthorized {
		t.Errorf("not signed in: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/notes", "from elsewhere", asNora, func(r *http.Request) {
		r.Header.Set("Origin", "https://elsewhere.test")
	}); w.Code != http.StatusForbidden {
		t.Errorf("a write from another origin: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/notes", "Hello", asNora); w.Code != http.StatusNoContent {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	var notes map[string]string
	decodeJSON(t, do(editorial, "GET", "/_camus/api/notes", asNora), &notes)
	if notes["user"] != "nora" || notes["note"] != "Hello" {
		t.Errorf("read: %v", notes)
	}
	var me struct {
		Additions map[string]map[string]bool `json:"additions"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &me)
	if !me.Additions["notes"]["writes"] {
		t.Errorf("me: %+v", me)
	}
	eventually(t, "the work of the addition runs", func() bool { return notesRuns.Load() > before })

	// without its section the program adds nothing
	plain := newEnv(t).handler("editorial")
	if w := do(plain, "GET", "/_camus/api/notes", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("without the section: %d", w.Code)
	}
	decodeJSON(t, do(plain, "GET", "/_camus/api/me", asEditor), &me)
	if me.Additions != nil {
		t.Errorf("me without additions: %+v", me)
	}
}

// An addition changes the definition of a site, checked as every change of the site store is.
func TestAnAdditionChangesTheDefinitionOfASite(t *testing.T) {
	env := newEnv(t)
	env.configure("test_addition: {store: {dir: " + t.TempDir() + "}}\n")
	editorial := env.handler("editorial")

	if w := do(editorial, "POST", "/_camus/api/notes/editors/blog", "otto", asEditor); w.Code != http.StatusForbidden {
		t.Errorf("without the role admin: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/notes/editors/blog", "otto emma", asAdmin); w.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	if stored := env.read("site-store/blog.yaml"); !strings.Contains(stored, "users: [otto, emma]") ||
		!strings.Contains(stored, "blog.test") {
		t.Errorf("the definition:\n%s", stored)
	}
	// the host of another site: refused, and the definition stays
	w := do(editorial, "POST", "/_camus/api/notes/editors/blog?host=demo.test", "paul", asAdmin)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(env.read("site-store/blog.yaml"), "otto") {
		t.Errorf("a change with a problem: %d %s\n%s", w.Code, w.Body, env.read("site-store/blog.yaml"))
	}
	if w := do(editorial, "POST", "/_camus/api/notes/editors/nowhere", "paul", asAdmin); w.Code != http.StatusNotFound {
		t.Errorf("an unknown site: %d", w.Code)
	}
}

// An addition writes to a person in their language, without asking which e-mails they chose.
func TestAnAdditionTellsAPersonByEMail(t *testing.T) {
	editorial, logs, sessions := notifyEnv(t, "test_addition: {store: {dir: "+t.TempDir()+"}}\n")
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"language":"de","mail_off":{"approvals":true,
		"decisions":true,"tasks":true}}`, withSession(sessions["nina"])); w.Code != 200 {
		t.Fatalf("settings: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/notes/tell/nina", withSession(sessions["rosa"])); w.Code != 204 {
		t.Fatalf("tell: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/notes/tell/nobody", withSession(sessions["rosa"])); w.Code != 409 {
		t.Errorf("somebody without an account: %d", w.Code)
	}
	eventually(t, "the e-mail to nina", func() bool {
		mails := mailsTo(mailsOf(logs), "nina@example.org")
		return len(mails) == 1 && mails[0].subject == "A note (de)" &&
			strings.Contains(mails[0].text, "Eine E-Mail der Redaktion.") &&
			!strings.Contains(mails[0].text, "Einstellungen")
	})
}
