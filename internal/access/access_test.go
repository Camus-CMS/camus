package access

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func testRegistry(t *testing.T) *site.Registry {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func files(pairs ...string) map[string][]byte {
	out := map[string][]byte{}
	for i := 0; i < len(pairs); i += 2 {
		out["/sites/k"+pairs[i]] = []byte(pairs[i+1])
	}
	return out
}

func build(t *testing.T, fs map[string][]byte) *Index {
	t.Helper()
	x, err := Build(context.Background(), resource.NewMem(fs), testRegistry(t).Sites()[0])
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The example of the package documentation: a protected folder with a public exception, a stricter folder in it, a
// protected file, and a folder page.
func documented() map[string][]byte {
	return files(
		"/index.yaml", "type: page\ntitle: Start\n",
		"/news.yaml", "type: page\ntitle: News\n",
		"/internal/index.yaml", "type: page\ntitle: Internal\n",
		"/internal/_meta/_folder.yaml", "access: [authenticated]\n",
		"/internal/minutes.yaml", "type: page\ntitle: Minutes\n",
		"/internal/notices.yaml", "type: page\ntitle: Notices\nmeta: {access: [public]}\n",
		"/internal/plan.pdf", "%PDF",
		"/internal/_meta/plan.pdf.yaml", "access: [finance]\n",
		"/internal/management/_meta/_folder.yaml", "access: [management]\n",
		"/internal/management/meeting.yaml", "type: page\ntitle: Meeting\n",
		"/media/logo.png", "png",
		"/_navigation.yaml", "type: navigation\ntitle: Navigation\nmeta: {access: [nobody]}\n",
	)
}

func TestNearestSettingDecides(t *testing.T) {
	x := build(t, documented())
	cases := map[string]Decision{
		"/":                            {},
		"/news":                        {},
		"/media/logo.png":              {},
		"/internal":                    {Who: Who{Authenticated}, From: "/internal", Kind: KindFolder},
		"/internal/minutes":            {Who: Who{Authenticated}, From: "/internal", Kind: KindFolder},
		"/internal/missing/x":          {Who: Who{Authenticated}, From: "/internal", Kind: KindFolder},
		"/internal/notices":            {Who: Who{Public}, From: "/internal/notices", Kind: KindPage},
		"/internal/plan.pdf":           {Who: Who{"finance"}, From: "/internal/plan.pdf", Kind: KindFile},
		"/internal/management":         {Who: Who{"management"}, From: "/internal/management", Kind: KindFolder},
		"/internal/management/meeting": {Who: Who{"management"}, From: "/internal/management", Kind: KindFolder},
		"/internalx":                   {},
	}
	for address, want := range cases {
		if got := x.Of(address); !reflect.DeepEqual(got, want) {
			t.Errorf("Of(%s) = %+v, want %+v", address, got, want)
		}
	}
	if problems := x.Problems(); len(problems) > 0 {
		t.Errorf("hidden files hold no settings, so nothing to report: %v", problems)
	}
	if got := x.Roles(); !reflect.DeepEqual(got, []string{"finance", "management"}) {
		t.Errorf("Roles() = %v", got)
	}
}

// The site settings protect the whole site; a page of the same name as a folder lies beside it, not in it.
func TestSiteSettingsAndShadowedFolderPages(t *testing.T) {
	x := build(t, files(
		"/_site.yaml", "type: site\ntitle: k\nmeta: {access: [authenticated]}\nfields: {theme: default}\n",
		"/index.yaml", "type: page\ntitle: Start\n",
		"/open/_meta/_folder.yaml", "access: [public]\n",
		"/open.yaml", "type: page\ntitle: Open (served)\n",
		"/open/index.yaml", "type: page\ntitle: Open (shadowed)\n",
		"/open/info.yaml", "type: page\ntitle: Info\n",
	))
	if got := x.Of("/"); got.Kind != KindSite || got.Who.IsPublic() {
		t.Errorf("Of(/) = %+v, want the setting of the site", got)
	}
	if got := x.Of("/open"); got.Kind != KindSite {
		t.Errorf("Of(/open) = %+v: open.yaml lies in the root, not in the folder open", got)
	}
	if got := x.Of("/open/info"); !got.Who.IsPublic() || got.From != "/open" {
		t.Errorf("Of(/open/info) = %+v, want the exception of the folder", got)
	}
}

// A setting that cannot be read leaves what it is about to administrators, and says why.
func TestUnreadableSettingsProtect(t *testing.T) {
	x := build(t, files(
		"/a/_meta/_folder.yaml", "access: authenticated\n",
		"/a/b.yaml", "type: page\ntitle: B\n",
		"/c/_meta/_folder.yaml", "access: [public, management]\n",
		"/d/_meta/_folder.yaml", "{{{ not yaml",
		"/d/e.yaml", "type: page\ntitle: E\n",
	))
	for _, address := range []string{"/a/b", "/c", "/d/e"} {
		if got := x.Of(address).Who; !got.Equal(nobody) {
			t.Errorf("Of(%s) = %v, want administrators only", address, got)
		}
	}
	problems := x.Problems()
	if len(problems) != 2 || !strings.Contains(problems[0].Message, "must be a list") ||
		!strings.Contains(problems[1].Message, "stand alone") {
		t.Errorf("problems = %+v", problems)
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		value any
		want  Who
		err   string
	}{
		{nil, nil, ""},
		{[]any{}, nil, ""},
		{[]any{" management ", "finance", "management"}, Who{"management", "finance"}, ""},
		{[]any{"public"}, Who{Public}, ""},
		{"authenticated", nil, "must be a list"},
		{[]any{"*"}, nil, "instead of *"},
		{[]any{""}, nil, "not the name of a role"},
		{[]any{"a,b"}, nil, "not the name of a role"},
		{[]any{3}, nil, "not the name of a role"},
		{[]any{"authenticated", "finance"}, nil, "stand alone"},
	}
	for _, tc := range cases {
		got, err := Parse(tc.value)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("Parse(%#v) error = %v, want %q", tc.value, err, tc.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Parse(%#v) = %#v, %v; want %#v", tc.value, got, err, tc.want)
		}
	}
}

func TestAllowsAndWithin(t *testing.T) {
	member := &authz.Principal{User: "m", Roles: []string{"member"}}
	board := &authz.Principal{User: "b", Roles: []string{"management"}}
	admin := &authz.Principal{User: "a", Roles: []string{"admin"}}
	pending := &authz.Principal{User: "p", Roles: []string{"management"}, MustChangePassword: true}
	cases := []struct {
		who  Who
		p    *authz.Principal
		want bool
	}{
		{nil, nil, true},
		{Who{Public}, nil, true},
		{Who{Authenticated}, nil, false},
		{Who{Authenticated}, member, true},
		{Who{Authenticated}, pending, false},
		{Who{"management"}, member, false},
		{Who{"management"}, board, true},
		{Who{"management"}, admin, true},
		{Who{"management"}, pending, false},
	}
	for _, tc := range cases {
		if got := tc.who.Allows(tc.p); got != tc.want {
			t.Errorf("%v.Allows(%v) = %v, want %v", tc.who, tc.p, got, tc.want)
		}
	}
	within := []struct {
		w, other Who
		want     bool
	}{
		{Who{Authenticated}, nil, true},
		{nil, Who{Authenticated}, false},
		{Who{"management"}, Who{Authenticated}, true},
		{Who{Authenticated}, Who{"management"}, false},
		{Who{"management"}, Who{"management", "finance"}, true},
		{Who{"management", "finance"}, Who{"management"}, false},
		{Who{Public}, nil, true},
	}
	for _, tc := range within {
		if got := tc.w.Within(tc.other); got != tc.want {
			t.Errorf("%v.Within(%v) = %v, want %v", tc.w, tc.other, got, tc.want)
		}
	}
}

// Moving a page out of a protected folder makes it public; the folder moving with its metadata stays protected.
func TestMovedAndCompare(t *testing.T) {
	x := build(t, documented())
	out := x.Moved(x, map[string]string{"/sites/k/internal/minutes.yaml": "/sites/k/minutes.yaml"}, false)
	if got := out.Of("/minutes"); !got.Who.IsPublic() {
		t.Errorf("moved out: %+v, want public", got)
	}
	if out.Has("/internal/minutes") {
		t.Error("a move leaves nothing behind")
	}
	renamed := x.Moved(x, map[string]string{
		"/sites/k/internal/_meta/_folder.yaml": "/sites/k/club/_meta/_folder.yaml",
		"/sites/k/internal/minutes.yaml":       "/sites/k/club/minutes.yaml",
	}, false)
	if got := renamed.Of("/club/minutes"); !got.Who.Equal(Who{Authenticated}) {
		t.Errorf("renamed folder: %+v, want its setting along", got)
	}
	copied := x.Moved(x, map[string]string{
		"/sites/k/internal/plan.pdf":            "/sites/k/media/plan.pdf",
		"/sites/k/internal/_meta/plan.pdf.yaml": "/sites/k/media/_meta/plan.pdf.yaml",
	}, true)
	if got := copied.Of("/media/plan.pdf"); !got.Who.Equal(Who{"finance"}) || !copied.Has("/internal/plan.pdf") {
		t.Errorf("copied with its metadata: %+v", got)
	}

	changes := Compare(x, out, map[string]string{"/minutes": "/internal/minutes"})
	want := []Change{{
		Path: "/minutes", From: "/internal/minutes", Before: Who{Authenticated}, After: Who{Public},
		Looser: true,
	}}
	if !reflect.DeepEqual(changes, want) {
		t.Errorf("Compare = %+v, want %+v", changes, want)
	}
	open := build(t, files(
		"/internal/index.yaml", "type: page\ntitle: Internal\n",
		"/internal/minutes.yaml", "type: page\ntitle: Minutes\n",
		"/internal/management/_meta/_folder.yaml", "access: [management]\n",
		"/internal/management/meeting.yaml", "type: page\ntitle: Meeting\n",
	))
	got := Compare(x, open, nil)
	if len(got) != 2 || got[0].Path != "/internal" || !got[0].Looser || got[1].Path != "/internal/minutes" {
		t.Errorf("Compare after the folder lost its setting = %+v", got)
	}
}

type fixedSites struct{ reg *site.Registry }

func (f fixedSites) Registry() *site.Registry { return f.reg }

func TestGuard(t *testing.T) {
	ctx := context.Background()
	src := resource.NewMem(documented())
	may := false
	guard := &Guard{Src: src, Sites: fixedSites{testRegistry(t)}, May: func(context.Context, *site.Site) bool { return may }}
	check := func(p, data string, deleting bool) error {
		return guard.Check(ctx, "/sites/k"+p, []byte(data), deleting)
	}
	allowed := []struct {
		path, data string
		deleting   bool
	}{
		{"/news.yaml", "type: page\ntitle: New\n", false},             // no setting before or after
		{"/internal/minutes.yaml", "type: page\ntitle: New\n", false}, // inherits, as before
		{"/internal/notices.yaml", "type: page\ntitle: A\nmeta: {access: [public]}\n", false},
		{"/internal/_meta/_folder.yaml", "access: [authenticated]\ntags: [x]\n", false},
		{"/internal/notices.yaml", "", true}, // a page takes its setting along
		{"/media/logo.png", "other", false},  // no metadata
	}
	for _, tc := range allowed {
		if err := check(tc.path, tc.data, tc.deleting); err != nil {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
	refused := []struct {
		path, data string
		deleting   bool
	}{
		{"/news.yaml", "type: page\ntitle: A\nmeta: {access: [authenticated]}\n", false},
		{"/internal/notices.yaml", "type: page\ntitle: A\n", false},
		{"/internal/_meta/_folder.yaml", "tags: [x]\n", false},
		{"/internal/_meta/_folder.yaml", "", true},  // the folder stays
		{"/internal/_meta/plan.pdf.yaml", "", true}, // the file stays
		{"/new.yaml", "type: page\ntitle: N\nmeta: {access: [management]}\n", false},
	}
	for _, tc := range refused {
		if err := check(tc.path, tc.data, tc.deleting); !errors.Is(err, ErrNeedsPublisher) {
			t.Errorf("%s: %v, want ErrNeedsPublisher", tc.path, err)
		}
	}
	if err := check("/news.yaml", "type: page\ntitle: A\nmeta: {access: authenticated}\n", false); !errors.Is(
		err, ErrInvalid) {
		t.Errorf("an unreadable setting: %v, want ErrInvalid", err)
	}
	if err := guard.Check(Carry(ctx), "/sites/k/new.yaml", []byte("type: page\ntitle: N\nmeta: {access: [x]}\n"),
		false); err != nil {
		t.Errorf("carried: %v", err)
	}
	may = true
	for _, tc := range refused {
		if err := check(tc.path, tc.data, tc.deleting); err != nil {
			t.Errorf("a publisher: %s: %v", tc.path, err)
		}
	}
}

func TestFolderMetaLast(t *testing.T) {
	got := FolderMetaLast([]string{
		"/s/a/_meta/_folder.yaml", "/s/a/B/_meta/_folder.yaml", "/s/a/B/x.yaml", "/s/a/_meta/y.png.yaml", "/s/a/y.png",
	})
	want := []string{
		"/s/a/B/x.yaml", "/s/a/_meta/y.png.yaml", "/s/a/y.png", "/s/a/B/_meta/_folder.yaml", "/s/a/_meta/_folder.yaml",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FolderMetaLast = %v", got)
	}
}

func TestCacheBuildsAgainOnlyWhenSomethingChanged(t *testing.T) {
	ctx := context.Background()
	fs := documented()
	src := resource.NewMem(fs)
	contentSite := testRegistry(t).Sites()[0]
	var cache Cache
	first, err := cache.Index(ctx, src, contentSite)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := cache.Index(ctx, src, contentSite)
	if again != first {
		t.Error("nothing changed: the same index")
	}
	if err := src.Put(ctx, "/sites/k/internal/_meta/_folder.yaml", []byte("access: [management]\n")); err != nil {
		t.Fatal(err)
	}
	changed, _ := cache.Index(ctx, src, contentSite)
	if got := changed.Of("/internal/minutes").Who; !got.Equal(Who{"management"}) {
		t.Errorf("after the change: %v", got)
	}
}

// The index knows from when a page is off the net (meta.offline_at), read in the time zone of the site, and the next
// such time after a moment.
func TestTheIndexKnowsWhenAPageGoesOffline(t *testing.T) {
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(reg.Site("demo"))
	builder.Add("/sites/demo/a.yaml", []byte("type: page\ntitle: A\nmeta: {offline_at: \"2026-12-24T18:00\"}\n"))
	builder.Add("/sites/demo/b.yaml", []byte("type: page\ntitle: B\nmeta: {offline_at: 2027-01-10}\n"))
	builder.Add("/sites/demo/c.yaml", []byte("type: page\ntitle: C\n"))
	index := builder.Index()

	christmas := time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC) // 18:00 in Berlin
	january := time.Date(2027, 1, 9, 23, 0, 0, 0, time.UTC)     // the start of the day in Berlin
	if got := index.Offline("/a"); !got.Equal(christmas) {
		t.Errorf("a time without an offset is read in the time zone of the site: %v", got)
	}
	if got := index.Offline("/b"); !got.Equal(january) {
		t.Errorf("a date alone is the start of its day: %v", got)
	}
	if !index.Offline("/c").IsZero() || !index.Offline("/nothing").IsZero() || !(*Index)(nil).Offline("/a").IsZero() {
		t.Error("a page without a time stays, and so does an address without a page")
	}
	if got := index.NextOffline(christmas.Add(-time.Hour)); !got.Equal(christmas) {
		t.Errorf("the next time: %v", got)
	}
	if got := index.NextOffline(christmas); !got.Equal(january) {
		t.Errorf("the next time after the first: %v", got)
	}
	if !index.NextOffline(january).IsZero() {
		t.Error("no time after the last")
	}
}

// The time of a folder (offline_at in its metadata) takes every page and file in it and in the folders below off the
// net, its index page too; a page or a folder below with an earlier time of its own goes earlier.
func TestAFolderTakesItsPagesAndFilesOffline(t *testing.T) {
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(reg.Site("demo"))
	builder.Add("/sites/demo/fair/_meta/_folder.yaml", []byte("offline_at: \"2027-01-10T00:00:00Z\"\n"))
	builder.Add("/sites/demo/fair/index.yaml", []byte("type: page\ntitle: Fair\n"))
	builder.Add("/sites/demo/fair/program.yaml", []byte("type: page\ntitle: Program\n"))
	builder.Add("/sites/demo/fair/raffle.yaml",
		[]byte("type: page\ntitle: Raffle\nmeta: {offline_at: \"2027-01-05T00:00:00Z\"}\n"))
	builder.Add("/sites/demo/fair/helpers/_meta/_folder.yaml", []byte("offline_at: \"2027-01-03T00:00:00Z\"\n"))
	builder.Add("/sites/demo/fair/helpers/list.yaml", []byte("type: page\ntitle: List\n"))
	builder.Add("/sites/demo/fair/pictures/photo.yaml", []byte("type: page\ntitle: Photo\n"))
	builder.Add("/sites/demo/start.yaml", []byte("type: page\ntitle: Start\n"))
	builder.Add("/sites/demo/fair/poster.pdf", []byte("%PDF"))
	builder.Add("/sites/demo/fair/helpers/plan.pdf", []byte("%PDF"))
	builder.Add("/sites/demo/flyer.pdf", []byte("%PDF"))
	index := builder.Index()

	folder := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	own := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	below := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	for address, want := range map[string]time.Time{
		"/fair": folder, "/fair/program": folder, "/fair/pictures/photo": folder, "/fair/raffle": own,
		"/fair/helpers/list": below, "/start": {}, "/fair/nothing": {},
		// the files go with their folders
		"/fair/poster.pdf": folder, "/fair/helpers/plan.pdf": below, "/flyer.pdf": {}, "/fair/nothing.pdf": {},
	} {
		if got := index.Offline(address); !got.Equal(want) {
			t.Errorf("%s: %v, want %v", address, got, want)
		}
	}
	if at, from := index.OfflineOf("/fair/program", false); !at.Equal(folder) || from != "/fair" {
		t.Errorf("the folder sets the time of a page in it: %v from %q", at, from)
	}
	if at, from := index.OfflineOf("/fair/helpers/plan.pdf", false); !at.Equal(below) || from != "/fair/helpers" {
		t.Errorf("the folder sets the time of a file in it: %v from %q", at, from)
	}
	if at, from := index.OfflineOf("/fair/raffle", false); !at.Equal(own) || from != "" {
		t.Errorf("the page sets its own earlier time: %v from %q", at, from)
	}
	if at, from := index.OfflineOf("/fair", false); !at.Equal(folder) || from != "/fair" {
		t.Errorf("the index page has the time of its folder: %v from %q", at, from)
	}
	if at, from := index.OfflineOf("/fair/pictures", true); !at.Equal(folder) || from != "/fair" {
		t.Errorf("a folder without an index page has the time of the folder it lies in: %v from %q", at, from)
	}
	if at, _ := index.OfflineOf("/", true); !at.IsZero() {
		t.Errorf("the root: %v", at)
	}
	if got := index.NextOffline(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); !got.Equal(below) {
		t.Errorf("the next time counts the folders: %v", got)
	}
}

// The time of the site (meta.offline_at of the site settings) takes every page and file of the site off the net, as
// the folder "/"; a folder or a page with an earlier time of its own goes earlier.
func TestTheSiteTakesEverythingOffline(t *testing.T) {
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(reg.Site("demo"))
	builder.Add("/sites/demo/_site.yaml",
		[]byte("type: site\ntitle: Demo\nmeta: {offline_at: \"2027-01-10T18:00\"}\nfields: {theme: paper}\n"))
	builder.Add("/sites/demo/index.yaml", []byte("type: page\ntitle: Start\n"))
	builder.Add("/sites/demo/news/a.yaml", []byte("type: page\ntitle: A\n"))
	builder.Add("/sites/demo/fair/_meta/_folder.yaml", []byte("offline_at: \"2027-01-03T00:00:00Z\"\n"))
	builder.Add("/sites/demo/fair/program.yaml", []byte("type: page\ntitle: Program\n"))
	builder.Add("/sites/demo/flyer.pdf", []byte("%PDF"))
	index := builder.Index()

	berlin, _ := time.LoadLocation("Europe/Berlin")
	whole := time.Date(2027, 1, 10, 18, 0, 0, 0, berlin)
	folder := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	for address, want := range map[string]string{
		"/": "/", "/news/a": "/", "/flyer.pdf": "/", "/fair/program": "/fair",
	} {
		at, from := index.OfflineOf(address, false)
		if wantAt := map[bool]time.Time{true: folder, false: whole}[want == "/fair"]; !at.Equal(wantAt) || from != want {
			t.Errorf("%s: %v from %q, want %v from %q", address, at, from, wantAt, want)
		}
	}
	if !index.Offline("/nothing").IsZero() {
		t.Error("an address without a page or file has no time")
	}
	if at, from := index.OfflineOf("/", true); !at.Equal(whole) || from != "/" {
		t.Errorf("the root as a folder: %v from %q", at, from)
	}
	if got := index.FolderTimes(); len(got) != 2 || !got["/"].Equal(whole) {
		t.Errorf("the times of the folders name the site as /: %v", got)
	}
	if got := index.NextOffline(folder); !got.Equal(whole) {
		t.Errorf("the next time counts the site: %v", got)
	}
}

// Times lists the times the pages, the folders and the site say themselves, the earliest first: not those a page takes
// from its folder, and of a page and a folder page of the same name only that of the page that is served.
func TestTheIndexListsItsTimes(t *testing.T) {
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(reg.Site("demo"))
	builder.Add("/sites/demo/_site.yaml",
		[]byte("type: site\ntitle: Demo\nmeta: {offline_at: \"2027-03-01T00:00:00Z\"}\nfields: {theme: paper}\n"))
	builder.Add("/sites/demo/fair/_meta/_folder.yaml", []byte("offline_at: \"2027-01-10T00:00:00Z\"\n"))
	builder.Add("/sites/demo/fair/program.yaml", []byte("type: page\ntitle: Program\n"))
	builder.Add("/sites/demo/fair/raffle.yaml",
		[]byte("type: page\ntitle: Raffle\nmeta: {offline_at: \"2027-01-05T00:00:00Z\"}\n"))
	builder.Add("/sites/demo/b.yaml", []byte("type: page\ntitle: B\nmeta: {offline_at: \"2027-02-01T00:00:00Z\"}\n"))
	builder.Add("/sites/demo/b/index.yaml",
		[]byte("type: page\ntitle: Shadowed\nmeta: {offline_at: \"2027-01-01T00:00:00Z\"}\n"))
	var got []string
	for _, listed := range builder.Index().Times() {
		got = append(got, listed.At.Format("2006-01-02")+" "+listed.Kind+" "+listed.Address+" "+listed.File)
	}
	want := []string{
		"2027-01-05 page /fair/raffle /sites/demo/fair/raffle.yaml",
		"2027-01-10 folder /fair /sites/demo/fair/_meta/_folder.yaml",
		"2027-02-01 page /b /sites/demo/b.yaml",
		"2027-03-01 site / /sites/demo/_site.yaml",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the times:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if (*Index)(nil).Times() != nil {
		t.Error("a nil index has no times")
	}
}
