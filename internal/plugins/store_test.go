package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

// ticketsManifest is a plugin that keeps the orders of tickets in its store, by their state and their seats.
func ticketsManifest() plugin.Manifest {
	return plugin.Manifest{
		API: plugin.APIVersion, ID: "example.tickets", Version: "1.0", Title: "Tickets",
		Store: &plugin.Store{Collections: []plugin.Collection{
			{Name: "orders", Indexes: []string{"status", "seats"}},
		}},
	}
}

// storeHost runs the plugin "tickets" at an address with the token "secret-token", which the configuration grants
// rights, its data in files, and returns the store the plugin reaches through the API of Camus.
func storeHost(t *testing.T, files resource.ReadWriter, rights ...string) (*Host, *plugin.StoreClient) {
	t.Helper()
	t.Setenv("TICKETS_TOKEN", "secret-token")
	served := &plugin.Plugin{Manifest: ticketsManifest()}
	pluginServer := httptest.NewServer(served.Handler("secret-token"))
	t.Cleanup(pluginServer.Close)
	host, err := New(map[string]config.Plugin{"tickets": {
		URL: pluginServer.URL, TokenEnv: "TICKETS_TOKEN", Rights: rights,
	}}, files, quiet)
	if err != nil {
		t.Fatal(err)
	}
	host.Ready(context.Background(), 5*time.Second)
	camus := httptest.NewServer(host.API())
	t.Cleanup(camus.Close)
	store, err := plugin.StoreAt(camus.URL+APIPath+"tickets", "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	return host, store
}

type order struct {
	Status string `json:"status,omitempty"`
	Seats  int    `json:"seats"`
	Name   string `json:"name,omitempty"`
}

// keys are the keys of the documents.
func keys(docs []plugin.Document) []string {
	var out []string
	for _, doc := range docs {
		out = append(out, doc.Key)
	}
	return out
}

func TestAPluginKeepsDocumentsInItsStore(t *testing.T) {
	ctx := context.Background()
	files := resource.NewMem(nil)
	_, store := storeHost(t, files, plugin.RightStore)

	first, err := store.Create(ctx, "orders", "a", order{Status: "open", Seats: 2, Name: "Ada"})
	if err != nil || first.Version != 1 || first.Key != "a" {
		t.Fatalf("create: %+v %v", first, err)
	}
	if _, err := store.Create(ctx, "orders", "a", order{Seats: 9}); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("create where there is one: %v", err)
	}
	for key, value := range map[string]order{
		"b": {Status: "open", Seats: 5}, "c": {Status: "closed", Seats: 1}, "d/2026": {Seats: 3},
	} {
		if _, err := store.Put(ctx, "orders", key, value); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	got, err := store.Get(ctx, "orders", "a")
	var read order
	if err != nil || json.Unmarshal(got.Data, &read) != nil || read.Name != "Ada" || got.Version != 1 {
		t.Fatalf("get: %+v %v", got, err)
	}

	// A change on condition: the version read, or none.
	changed, err := store.PutIf(ctx, "orders", "a", order{Status: "open", Seats: 4}, 1)
	if err != nil || changed.Version != 2 {
		t.Fatalf("a change of the version read: %+v %v", changed, err)
	}
	if _, err := store.PutIf(ctx, "orders", "a", order{Seats: 7}, 1); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("a change of a version gone by: %v", err)
	}
	if _, err := store.PutIf(ctx, "orders", "nobody", order{Seats: 7}, 1); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("a change of a document that is not there: %v", err)
	}

	// By the indexes: the open orders, the most seats first; all of them by their seats, one at a time.
	open, err := store.Query(ctx, "orders", plugin.Query{
		Where: []plugin.Condition{{Field: "status", Op: plugin.OpEq, Value: "open"}}, Order: "-seats",
	})
	if err != nil || !slices.Equal(keys(open.Documents), []string{"b", "a"}) || open.Cursor != "" {
		t.Fatalf("the open orders: %v %v", open, err)
	}
	var paged []string
	query := plugin.Query{Order: "seats", Limit: 1}
	for range 10 {
		page, err := store.Query(ctx, "orders", query)
		if err != nil {
			t.Fatal(err)
		}
		paged = append(paged, keys(page.Documents)...)
		if page.Cursor == "" {
			break
		}
		query.Cursor = page.Cursor
	}
	if !slices.Equal(paged, []string{"c", "d/2026", "a", "b"}) {
		t.Fatalf("page by page: %v", paged)
	}
	some, err := store.Query(ctx, "orders", plugin.Query{
		Where: []plugin.Condition{
			{Field: "seats", Op: plugin.OpGte, Value: 2},
			{Field: "status", Op: plugin.OpNe, Value: "closed"},
		},
		KeyPrefix: "d/",
	})
	if err != nil || !slices.Equal(keys(some.Documents), []string{"d/2026"}) {
		t.Fatalf("by the start of the key, without a state: %v %v", some, err)
	}
	if _, err := store.Query(ctx, "orders", plugin.Query{
		Where: []plugin.Condition{{Field: "name", Op: plugin.OpEq, Value: "Ada"}},
	}); err == nil || !strings.Contains(err.Error(), "no index") {
		t.Fatalf("a field that is no index: %v", err)
	}
	if _, err := store.Put(ctx, "orders", "e", []string{"no", "object"}); err == nil ||
		!strings.Contains(err.Error(), "400") {
		t.Fatalf("data that is no object: %v", err)
	}
	if _, err := store.Get(ctx, "letters", "a"); err == nil || errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("a collection the manifest does not name: %v", err)
	}

	// Removed, on condition or not.
	if err := store.Delete(ctx, "orders", "a", 1); !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("remove a version gone by: %v", err)
	}
	if err := store.Delete(ctx, "orders", "c", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "orders", "c"); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("removed: %v", err)
	}

	// The store outlasts the server: another one on the same storage reads it.
	_, again := storeHost(t, files, plugin.RightStore)
	if got, err := again.Get(ctx, "orders", "d/2026"); err != nil || got.Version != 1 {
		t.Fatalf("after a restart: %+v %v", got, err)
	}
	if all, _ := again.Query(ctx, "orders", plugin.Query{}); !slices.Equal(keys(all.Documents),
		[]string{"a", "b", "d/2026"}) {
		t.Fatalf("all of them after a restart: %v", keys(all.Documents))
	}
}

func TestTheStoreAnswersOnlyThePluginWithItsRight(t *testing.T) {
	ctx := context.Background()
	host, _ := storeHost(t, resource.NewMem(nil)) // no right to a store
	camus := httptest.NewServer(host.API())
	defer camus.Close()

	stranger, _ := plugin.StoreAt(camus.URL+APIPath+"tickets", "a-guess")
	if _, err := stranger.Get(ctx, "orders", "a"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("another token: %v", err)
	}
	unknown, _ := plugin.StoreAt(camus.URL+APIPath+"nobody", "secret-token")
	if _, err := unknown.Put(ctx, "orders", "a", order{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a plugin that is not there: %v", err)
	}
	owner, _ := plugin.StoreAt(camus.URL+APIPath+"tickets", "secret-token")
	if _, err := owner.Put(ctx, "orders", "a", order{}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("without the right: %v", err)
	}

	// A live server gives the plugins no API: it keeps none of their data.
	live, err := New(map[string]config.Plugin{"tickets": {URL: camus.URL}}, nil, quiet)
	if err != nil || live.API() != nil {
		t.Fatalf("a live server serves the API: %v", err)
	}
}

func TestACollectionIsFull(t *testing.T) {
	ctx := context.Background()
	kept := newStore(resource.NewMem(nil), "tickets")
	named := plugin.Collection{Name: "orders"}
	large := `{"text":"` + strings.Repeat("x", plugin.MaxDocument) + `"}`
	if _, _, err := kept.put(ctx, named, "a", []byte(large), condition{}); !errors.Is(err, errBadDocument) {
		t.Fatalf("a document too large: %v", err)
	}
	near := `{"text":"` + strings.Repeat("x", plugin.MaxDocument-20) + `"}`
	var err error
	for i := 0; err == nil; i++ {
		_, _, err = kept.put(ctx, named, fmt.Sprint(i), []byte(near), condition{})
	}
	if !errors.Is(err, errStoreFull) {
		t.Fatalf("more than a collection takes: %v", err)
	}
}

func TestAStartedPluginFindsTheAPIInItsEnvironment(t *testing.T) {
	host, err := New(map[string]config.Plugin{"tickets": {Exec: "/bin/sh"}}, resource.NewMem(nil), quiet)
	if err != nil {
		t.Fatal(err)
	}
	proc := host.Plugin("tickets").proc
	if !strings.HasSuffix(proc.api, "/camus.sock") || !strings.HasPrefix(proc.api, proc.dir) {
		t.Fatalf("the socket of the API: %q in %q", proc.api, proc.dir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serve, err := host.Plugin("tickets").serveAPI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go serve()
	store, err := plugin.StoreAt("unix:"+proc.api, proc.token)
	if err != nil {
		t.Fatal(err)
	}
	// the plugin has told no manifest: the API answers, and says so
	if _, err := store.Get(ctx, "orders", "a"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("through the socket: %v", err)
	}
	live, err := New(map[string]config.Plugin{"tickets": {Exec: "/bin/sh"}}, nil, quiet)
	if err != nil || live.Plugin("tickets").proc.api != "" {
		t.Fatalf("a live server names an API: %v", err)
	}
}
