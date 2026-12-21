package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// fullManifest asks for every right there is: a job board that follows the job offers, takes the entries of forms,
// offers actions, a function and a route.
func fullManifest() plugin.Manifest {
	return plugin.Manifest{
		API: plugin.APIVersion, ID: "board", Version: "1.0", Title: "Board",
		Events: []plugin.Subscription{
			{Type: plugin.EventReleaseLive}, {Type: plugin.EventFormEntry},
			{Type: plugin.EventPagePublished, PageTypes: []string{"job"}},
			{Type: plugin.EventPageWithdrawn, PageTypes: []string{"job", "event"}},
		},
		Actions: []plugin.Action{
			{ID: "post", Context: plugin.ContextPage, Label: "Post", Role: plugin.RoleEditor},
			{ID: "purge", Context: plugin.ContextSite, Label: "Purge"},
		},
		Functions: []plugin.Function{{Name: "open"}},
		Routes:    []plugin.Route{{Path: "/apply"}},
	}
}

// channelManifest is a ticket shop: a channel with a feed and the availability of the tickets, and a function besides.
func channelManifest() plugin.Manifest {
	return plugin.Manifest{
		API: plugin.APIVersion, ID: "shop", Version: "1.0", Title: "Shop",
		Events:    []plugin.Subscription{{Type: plugin.EventPagePublished}, {Type: plugin.EventPageChanged}},
		Channel:   &plugin.Channel{PageTypes: []string{"event"}, Feed: true, Availability: "seats"},
		Functions: []plugin.Function{{Name: "seats"}, {Name: "prices"}},
	}
}

func TestTheRightsAManifestAsksFor(t *testing.T) {
	full := fullManifest()
	if got, want := full.Rights(), []plugin.Right{
		{Name: plugin.RightRelease}, {Name: plugin.RightPages, Scope: []string{"event", "job"}},
		{Name: plugin.RightForms}, {Name: plugin.RightActions, Scope: []string{"editor", "publisher"}},
		{Name: plugin.RightFunctions}, {Name: plugin.RightRoutes},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("a job board: %+v", got)
	}
	full.Events = append(full.Events, plugin.Subscription{Type: plugin.EventPageChanged})
	if pages, _ := granted(full.Rights(), plugin.RightPages); pages.Scope != nil {
		t.Errorf("a subscription without types asks for every type: %+v", pages)
	}

	shop := channelManifest()
	if got, want := shop.Rights(), []plugin.Right{
		{Name: plugin.RightChannel, Scope: []string{"availability", "feed"}}, {Name: plugin.RightFunctions},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("a ticket shop: the events of its pages come with the channel: %+v", got)
	}
	shop.Functions = shop.Functions[:1]
	if got := shop.Rights(); len(got) != 1 || got[0].Name != plugin.RightChannel {
		t.Errorf("the function of the availability comes with the channel: %+v", got)
	}
	if got := (&plugin.Manifest{API: plugin.APIVersion, ID: "x", Title: "X"}).Rights(); got != nil {
		t.Errorf("a plugin that does nothing asks for nothing: %+v", got)
	}
}

func TestARightCoversWhatItWasGrantedFor(t *testing.T) {
	pages := func(types ...string) plugin.Right { return plugin.Right{Name: plugin.RightPages, Scope: types} }
	roles := func(roles ...string) plugin.Right { return plugin.Right{Name: plugin.RightActions, Scope: roles} }
	for _, test := range []struct {
		name           string
		granted, asked plugin.Right
		covers         bool
	}{
		{"the same types", pages("job"), pages("job"), true},
		{"fewer types", pages("event", "job"), pages("job"), true},
		{"a type more", pages("job"), pages("event", "job"), false},
		{"every type granted", pages(), pages("job"), true},
		{"every type asked", pages("job"), pages(), false},
		{"a role more", roles("publisher"), roles("editor", "publisher"), false},
		{"another right", pages(), roles(), false},
		{"the configuration", fullRight(plugin.RightActions), roles("admin", "editor"), true},
	} {
		if covers(test.granted, test.asked) != test.covers {
			t.Errorf("%s: %v", test.name, !test.covers)
		}
	}
}

func TestAPluginGetsWhatItsRightsCover(t *testing.T) {
	full := fullManifest()
	if shown := restrict(&full, nil); len(shown.Events) != 0 || shown.Actions != nil || shown.Functions != nil ||
		shown.Routes != nil || shown.Title != "Board" {
		t.Errorf("without rights, nothing but what it is: %+v", shown)
	}
	shown := restrict(&full, []plugin.Right{
		{Name: plugin.RightPages, Scope: []string{"job"}}, {Name: plugin.RightActions, Scope: []string{"publisher"}},
		{Name: plugin.RightRoutes},
	})
	if got, want := shown.Events, []plugin.Subscription{
		{Type: plugin.EventPagePublished, PageTypes: []string{"job"}},
		{Type: plugin.EventPageWithdrawn, PageTypes: []string{"job"}},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("the pages of the types granted: %+v", got)
	}
	if len(shown.Actions) != 1 || shown.Actions[0].ID != "purge" || shown.Functions != nil || len(shown.Routes) != 1 {
		t.Errorf("the actions of the roles granted, the routes: %+v", shown)
	}
	if len(full.Actions) != 2 || len(full.Events) != 4 {
		t.Error("what it told is kept as it was")
	}

	shop := channelManifest()
	shown = restrict(&shop, []plugin.Right{{Name: plugin.RightChannel, Scope: []string{"availability"}}})
	if shown.Channel == nil || shown.Channel.Feed || shown.Channel.Availability != "seats" || len(shown.Events) != 2 ||
		len(shown.Functions) != 1 || shown.Functions[0].Name != "seats" {
		t.Errorf("a channel without its feed, with its availability: %+v %+v", shown, shown.Channel)
	}
	shown = restrict(&shop, []plugin.Right{{Name: plugin.RightFunctions}})
	if shown.Channel != nil || len(shown.Events) != 0 || len(shown.Functions) != 1 || shown.Functions[0].Name != "prices" {
		t.Errorf("functions without the channel: %+v", shown)
	}
}

// fakePlugin answers like a plugin with the manifest it is told to tell, and keeps the IDs of the events it got.
type fakePlugin struct {
	mu       sync.Mutex
	manifest plugin.Manifest
	events   []string
}

func (f *fakePlugin) tell(manifest plugin.Manifest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.manifest = manifest
}

func (f *fakePlugin) heard() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

func (f *fakePlugin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case plugin.PathManifest:
		_ = json.NewEncoder(w).Encode(f.manifest)
	case plugin.PathEvents:
		var event plugin.Event
		_ = json.NewDecoder(r.Body).Decode(&event)
		f.events = append(f.events, event.ID)
		_, _ = w.Write([]byte("{}"))
	case plugin.PathRoutes:
		_, _ = w.Write([]byte(`{"status": 200, "body": "aGk="}`))
	default:
		_, _ = w.Write([]byte(`{"value": "open"}`))
	}
}

// rightsHost is a host of the fake plugin "board", which the configuration grants configured, its grants in rights
// (nil: nowhere) and its events in memory; ready, it told its manifest, unless it has none to tell.
func rightsHost(t *testing.T, fake *fakePlugin, rights objectstore.Bucket, configured ...string) (*Host, *Plugin) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	host, err := New(map[string]config.Plugin{"board": {URL: server.URL, Rights: configured}}, resource.NewMem(nil),
		quiet)
	if err != nil {
		t.Fatal(err)
	}
	host.Rights = rights
	if err := host.LoadRights(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fake.manifest.ID != "" { // one without tells a manifest Camus cannot work with
		host.Ready(context.Background(), 5*time.Second)
	}
	return host, host.Plugin("board")
}

// subscribed are the types of the events the plugin hears of, with their types of pages.
func subscribed(plug *Plugin) []string {
	manifest, _ := plug.Manifest()
	var out []string
	for _, sub := range manifest.Events {
		out = append(out, sub.Type+":"+strings.Join(sub.PageTypes, ","))
	}
	return out
}

func TestAnAdministratorGrantsTheRightsOneAtATime(t *testing.T) {
	ctx := context.Background()
	fake := &fakePlugin{manifest: fullManifest()}
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	host, plug := rightsHost(t, fake, store)
	if missing := plug.Missing(); !slices.Equal(missing, []string{"release", "pages", "forms", "actions", "functions",
		"routes"}) {
		t.Fatalf("it asks for all of them: %v", missing)
	}
	if manifest, _ := plug.Manifest(); len(manifest.Events)+len(manifest.Actions)+len(manifest.Routes) != 0 {
		t.Fatalf("and has none: %+v", manifest)
	}
	grant, err := host.Grant(ctx, plug, plugin.RightPages, "ada")
	if err != nil || grant.By != "ada" || grant.Version != "1.0" || !slices.Equal(grant.Scope, []string{"event", "job"}) {
		t.Fatalf("grant: %+v %v", grant, err)
	}
	if got := subscribed(plug); !slices.Equal(got, []string{"camus.page.published:job",
		"camus.page.withdrawn:job,event"}) {
		t.Fatalf("the pages, at once: %v", got)
	}

	// Updated, it asks for the pages of another type: it keeps what it had until that is granted as well.
	wider := fullManifest()
	wider.Version = "1.1"
	wider.Events[2].PageTypes = []string{"job", "news"}
	fake.tell(wider)
	if err := plug.check(ctx); err != nil {
		t.Fatal(err)
	}
	if got := subscribed(plug); !slices.Equal(got, []string{"camus.page.published:job",
		"camus.page.withdrawn:job,event"}) {
		t.Errorf("what was granted: %v", got)
	}
	states := plug.RightStates()
	if pages := states[1]; pages.Name != plugin.RightPages || pages.Covered ||
		!slices.Equal(pages.Asked.Scope, []string{"event", "job", "news"}) {
		t.Errorf("the pages asked for anew: %+v", pages)
	}
	if _, err := host.Grant(ctx, plug, plugin.RightPages, "ada"); err != nil {
		t.Fatal(err)
	}
	if got := subscribed(plug); !slices.Equal(got, []string{"camus.page.published:job,news",
		"camus.page.withdrawn:job,event"}) {
		t.Errorf("granted anew: %v", got)
	}

	// Another server reads them where they lie; another plugin under the same name has none of them.
	other, otherPlug := rightsHost(t, fake, store)
	if got := subscribed(otherPlug); len(got) != 2 {
		t.Errorf("another server: %v", got)
	}
	if err := host.Withdraw(ctx, plug, plugin.RightPages); err != nil {
		t.Fatal(err)
	}
	if err := other.LoadRights(ctx); err != nil || len(subscribed(otherPlug)) != 0 {
		t.Errorf("withdrawn there too: %v %v", subscribed(otherPlug), err)
	}
	if _, err := host.Grant(ctx, plug, plugin.RightRelease, "ada"); err != nil {
		t.Fatal(err)
	}
	impostor := fullManifest()
	impostor.ID = "impostor"
	fake.tell(impostor)
	if err := plug.check(ctx); err != nil {
		t.Fatal(err)
	}
	if len(subscribed(plug)) != 0 {
		t.Errorf("another plugin: %v", subscribed(plug))
	}

	if _, err := host.Grant(ctx, plug, "anything", "ada"); !errors.Is(err, ErrNotAsked) {
		t.Errorf("a right it does not ask for: %v", err)
	}
}

func TestTheConfigurationGrantsRightsAhead(t *testing.T) {
	ctx := context.Background()
	host, plug := rightsHost(t, &fakePlugin{manifest: fullManifest()}, nil, plugin.RightActions, plugin.RightRoutes)
	if manifest, _ := plug.Manifest(); len(manifest.Actions) != 2 || len(manifest.Routes) != 1 {
		t.Errorf("every role: %+v", manifest)
	}
	if err := host.Withdraw(ctx, plug, plugin.RightActions); !errors.Is(err, ErrConfigured) {
		t.Errorf("withdrawn: %v", err)
	}
	state := plug.RightStates()[3]
	if state.Name != plugin.RightActions || !state.Configured || !state.Covered || state.Granted.By != "" {
		t.Errorf("as the UI shows it: %+v", state)
	}

	waiting, _ := rightsHost(t, &fakePlugin{}, nil)
	if _, err := waiting.Grant(ctx, waiting.Plugin("board"), plugin.RightRelease, "ada"); !errors.Is(err, ErrNotReady) {
		t.Errorf("before it told what it is: %v", err)
	}
}

// What the live servers do for a plugin, its routes and its functions, they do only with its rights.
func TestTheLiveServersAnswerOnlyWithTheRights(t *testing.T) {
	ctx := context.Background()
	host, plug := rightsHost(t, &fakePlugin{manifest: fullManifest()}, nil)
	board := &site.Site{Name: "demo", Plugins: site.Plugins{"board": {}}}
	routes := host.Routes(func(*http.Request) *site.Site { return board })
	ask := func() int {
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/plugins/board/apply", nil))
		return w.Code
	}
	if code := ask(); code != http.StatusNotFound {
		t.Errorf("a route without the right: %d", code)
	}
	if value, _ := host.Call(ctx, board, "board", "open", "en", nil); value != nil {
		t.Errorf("a function without the right: %v", value)
	}
	for _, name := range []string{plugin.RightRoutes, plugin.RightFunctions} {
		if _, err := host.Grant(ctx, plug, name, "ada"); err != nil {
			t.Fatal(err)
		}
	}
	if code := ask(); code != http.StatusOK {
		t.Errorf("a route with the right: %d", code)
	}
	if value, _ := host.Call(ctx, board, "board", "open", "en", nil); value != "open" {
		t.Errorf("a function with the right: %v", value)
	}
}

// An event that waited while its right was withdrawn does not go out: it is among the failed ones, to be sent again
// once the right is granted again.
func TestAnEventGoesOnlyWithItsRight(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &fakePlugin{manifest: fullManifest()}
	host, plug := rightsHost(t, fake, nil, plugin.RightForms)
	host.retry = 10 * time.Millisecond
	if _, err := host.Grant(ctx, plug, plugin.RightRelease, "ada"); err != nil {
		t.Fatal(err)
	}
	if err := host.Withdraw(ctx, plug, plugin.RightRelease); err != nil {
		t.Fatal(err)
	}
	plug.Add(ctx, plugin.Event{ID: "r-1", Type: plugin.EventReleaseLive}, time.Time{})
	plug.Add(ctx, plugin.Event{ID: "form:demo:1", Type: plugin.EventFormEntry}, time.Time{})
	go host.deliver(ctx, plug)
	eventually(t, "the entry of the form", func() bool { return slices.Equal(fake.heard(), []string{"form:demo:1"}) })
	if _, failed := plug.Events(); len(failed) != 1 || failed[0].Event.ID != "r-1" ||
		failed[0].Error != errNotGranted.Error() {
		t.Fatalf("failed: %+v", failed)
	}
}

func TestChecksSchedulesAndAStoreAreRightsOfTheirOwn(t *testing.T) {
	manifest := plugin.Manifest{
		Checks: []plugin.Check{
			{Name: "claims", Label: "Claims", PageTypes: []string{"article"}},
			{Name: "links", Label: "Links", PageTypes: []string{"event", "article"}},
		},
		Schedules: []plugin.Schedule{{Name: "nightly", Cron: "@daily"}},
		Store:     &plugin.Store{Collections: []plugin.Collection{{Name: "seen"}}},
	}
	want := []plugin.Right{
		{Name: plugin.RightChecks, Scope: []string{"article", "event"}},
		{Name: plugin.RightSchedules}, {Name: plugin.RightStore},
	}
	if got := manifest.Rights(); !reflect.DeepEqual(got, want) {
		t.Fatalf("asked: %+v", got)
	}
	everything := manifest
	everything.Checks = append(slices.Clone(manifest.Checks), plugin.Check{Name: "all", Label: "All"})
	if got := everything.Rights(); got[0].Scope != nil {
		t.Fatalf("a check of every type asks for every type: %+v", got[0])
	}

	// Granted the checks of the articles alone: the check of the links sees the articles, the rest is gone.
	shown := restrict(&manifest, []plugin.Right{{Name: plugin.RightChecks, Scope: []string{"article"}}})
	if len(shown.Checks) != 2 || !slices.Equal(shown.Checks[1].PageTypes, []string{"article"}) ||
		shown.Schedules != nil || shown.Store != nil {
		t.Fatalf("restricted: %+v", shown)
	}
	if !covers(plugin.Right{Name: plugin.RightChecks}, want[0]) ||
		covers(plugin.Right{Name: plugin.RightChecks, Scope: []string{"article"}}, want[0]) {
		t.Fatal("what a grant of the checks covers")
	}
	all := restrict(&manifest, []plugin.Right{fullRight(plugin.RightChecks), fullRight(plugin.RightSchedules),
		fullRight(plugin.RightStore)})
	if len(all.Checks) != 2 || len(all.Schedules) != 1 || all.Store == nil {
		t.Fatalf("all of it: %+v", all)
	}
}
