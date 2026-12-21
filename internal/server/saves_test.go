package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/config"
)

// keepers are the audits that keep the content of every save, by the directory of the journal of the configuration
// whose servers they hear (see env.keepSaves); every other server has the plain audit of Camus, which writes the events
// into its log.
var keepers sync.Map

func init() {
	audit.Register(func(_ context.Context, cfg *config.Config, log *slog.Logger) (audit.Recorder, error) {
		if keeper, ok := keepers.Load(cfg.Journal.Dir); ok {
			return keeper.(*audittest.Keeper), nil
		}
		return audit.Log{Logger: log}, nil
	})
}

// keepSaves makes the audit of the servers of e keep the content of every save, in memory.
func (e *env) keepSaves() *audittest.Keeper {
	e.t.Helper()
	cfg, err := config.Load(e.cfgPath, "editorial")
	if err != nil {
		e.t.Fatal(err)
	}
	keeper := &audittest.Keeper{}
	keepers.Store(cfg.Journal.Dir, keeper)
	e.t.Cleanup(func() { keepers.Delete(cfg.Journal.Dir) })
	return keeper
}

type savesAnswer struct {
	Versions []struct{ Release string }
	Saves    []struct {
		SavedAt           time.Time `json:"saved_at"`
		User, Kind, State string
	}
}

// saveAs saves the page at p with content as who, and returns the SHA-256 of the content.
func saveAs(t *testing.T, editorial http.Handler, p, content string, who func(*http.Request)) string {
	t.Helper()
	if w := do(editorial, "PUT", "/_camus/api/resources/"+p, content, who); w.Code >= 300 {
		t.Fatalf("save %s: %d %s", p, w.Code, w.Body)
	}
	return saveSum(content)
}

// saveSum is the SHA-256 (hex) of content.
func saveSum(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// Where the audit keeps the content of every save, the history of a page lists its saves beside the releases, newest
// first, with who saved them; each can be read again and shown in the preview among the pages as they are, but only
// as a save of that page, and never to edit.
func TestTheHistoryOfAPageListsItsSaves(t *testing.T) {
	env := newEnv(t)
	env.keepSaves()
	editorial := env.handler("editorial")
	const page = "sites/demo/news/h.yaml"
	save := func(title string) string {
		return saveAs(t, editorial, page, "type: page\ntitle: "+title+"\n", asEditor)
	}
	first := save("First version")
	release := publishEverything(t, editorial)
	second := save("Second version")
	third := save("Third version")

	var history savesAnswer
	decodeJSON(t, do(editorial, "GET", "/_camus/api/history/"+page, asEditor), &history)
	if len(history.Versions) != 1 || history.Versions[0].Release != release || len(history.Saves) != 3 {
		t.Fatalf("the release and the saves: %+v", history)
	}
	for i, want := range []struct{ kind, state string }{{"modified", third}, {"modified", second}, {"added", first}} {
		got := history.Saves[i]
		if got.Kind != want.kind || got.State != want.state || got.User != editor || got.SavedAt.IsZero() {
			t.Errorf("save %d: %+v, want %+v", i, got, want)
		}
	}
	if !history.Saves[0].SavedAt.After(history.Saves[2].SavedAt) {
		t.Errorf("the newest first: %+v", history.Saves)
	}

	var doc struct{ State, Title, YAML string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/saves/"+second+"/models/"+page, asEditor), &doc)
	if doc.State != second || doc.Title != "Second version" || doc.YAML != "type: page\ntitle: Second version\n" {
		t.Errorf("the page as it was saved: %+v", doc)
	}
	// only a save of this page: not one of another page, nor a content never saved
	elsewhere := saveAs(t, editorial, "sites/demo/news/a.yaml", "type: article\ntitle: Elsewhere\n", asEditor)
	for _, sum := range []string{elsewhere, strings.Repeat("0", 64), "nothing"} {
		if w := do(editorial, "GET", "/_camus/api/saves/"+sum+"/models/"+page, asEditor); w.Code != 404 {
			t.Errorf("%s: %d %s", sum, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/saves/"+second+"/models/"+page); w.Code != 401 {
		t.Errorf("a save needs the editor role: %d", w.Code)
	}

	// the preview shows the page as it was saved, among the pages as they are, and never to edit
	for _, target := range []string{
		"/_camus/preview/demo/news/h?camus-view=plain&camus-state=" + second,
		"/_camus/preview/demo/news/h?camus-state=" + second, // also where the page would be edited
	} {
		w := do(editorial, "GET", target, asEditor)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Second version") || strings.Contains(body, "Third version") {
			t.Errorf("%s: %d %s", target, w.Code, body)
		}
		if strings.Contains(body, "data-camus-field") || strings.Contains(body, "inline.js") {
			t.Errorf("%s: a saved state is not edited: %s", target, body)
		}
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/news/h?camus-state="+elsewhere, asEditor); w.Code != 404 {
		t.Errorf("a content saved elsewhere: %d", w.Code)
	}

	var me struct{ Saves bool }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &me)
	if !me.Saves {
		t.Error("the UI hears that the history shows the saves")
	}
}

// The saves in a workspace are those of the workspace: its members see them, and nobody outside reads them.
func TestTheSavesInAWorkspaceAreItsOwn(t *testing.T) {
	env := newEnv(t)
	env.keepSaves()
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "title": "News", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("nina enters it: %d %s", w.Code, w.Body)
	}
	const page = "sites/demo/news/a.yaml"
	inside := saveAs(t, editorial, page, "type: article\ntitle: Im Workspace\n", asNina)
	outside := saveAs(t, editorial, page, "type: article\ntitle: In the working tree\n", asAnna)

	saves := func(who func(*http.Request)) []string {
		var history savesAnswer
		decodeJSON(t, do(editorial, "GET", "/_camus/api/history/"+page, who), &history)
		var states []string
		for _, save := range history.Saves {
			states = append(states, save.State)
		}
		return states
	}
	if got := saves(asNina); len(got) != 1 || got[0] != inside {
		t.Errorf("nina sees the save of the workspace: %v", got)
	}
	if got := saves(asAnna); len(got) != 1 || got[0] != outside {
		t.Errorf("anna sees the save of the working tree: %v", got)
	}
	if w := do(editorial, "GET", "/_camus/api/saves/"+inside+"/models/"+page, asAnna); w.Code != 404 {
		t.Errorf("anna reads the save of the workspace: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/saves/"+inside+"/models/"+page, asNina); w.Code != 200 {
		t.Errorf("nina reads it: %d %s", w.Code, w.Body)
	}
}

// Without an audit that keeps the contents, the history of a page shows its releases only, and no save is read.
func TestWithoutKeptContentsTheHistoryHasNoSaves(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const page = "sites/demo/news/h.yaml"
	sum := saveAs(t, editorial, page, "type: page\ntitle: First version\n", asEditor)
	w := do(editorial, "GET", "/_camus/api/history/"+page, asEditor)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"saves":[]`) {
		t.Errorf("no saves: %d %s", w.Code, w.Body)
	}
	for _, target := range []string{
		"/_camus/api/saves/" + sum + "/models/" + page,
		"/_camus/preview/demo/news/h?camus-view=plain&camus-state=" + sum,
	} {
		if w := do(editorial, "GET", target, asEditor); w.Code != 404 {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
	var me struct{ Saves bool }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &me)
	if me.Saves {
		t.Error("the history shows no saves")
	}
}
