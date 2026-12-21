package translation

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

func testSite(t *testing.T, languages ...string) *site.Site {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k", Languages: languages}}, false)
	if err != nil {
		t.Fatal(err)
	}
	return reg.Sites()[0]
}

func files(pairs ...string) map[string][]byte {
	out := map[string][]byte{}
	for i := 0; i < len(pairs); i += 2 {
		out["/sites/k"+pairs[i]] = []byte(pairs[i+1])
	}
	return out
}

func build(t *testing.T, s *site.Site, fs map[string][]byte) *Index {
	t.Helper()
	x, err := Build(context.Background(), resource.NewMem(fs), s)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// A translation names its original; the index knows the versions of a page from either side, its folder included.
func TestIndexLinksTheVersionsOfAPage(t *testing.T) {
	s := testSite(t, "de", "en", "fr")
	x := build(t, s, files(
		"/index.yaml", "type: page\ntitle: Start\n",
		"/programm/index.yaml", "type: page\ntitle: Programm\n",
		"/programm/musik/konzert.yaml", "type: event\ntitle: Konzert\n",
		"/programm/2025/lesung.yaml", "type: event\ntitle: Lesung\n",
		"/_navigation.yaml", "type: navigation\ntitle: Navigation\n",
		"/en/index.yaml", "type: page\ntitle: Home\nmeta: {translation_of: ref:/}\n",
		"/en/program/index.yaml", "type: page\ntitle: Program\nmeta: {translation_of: ref:/programm}\n",
		"/en/program/music/concert.yaml", "type: event\ntitle: Concert\nmeta: {translation_of: ref:/programm/musik/konzert}\n",
		"/en/program/2025/_meta/_folder.yaml", "translation_of: ref:/programm/2025\n",
		"/en/_navigation.yaml", "type: navigation\ntitle: Navigation\nmeta: {translation_of: ref:/_navigation}\n",
		"/fr/program/musique/concert.yaml", "type: event\ntitle: Concert\nmeta: {translation_of: ref:/programm/musik/konzert}\n",
	))
	if problems := x.Problems(); len(problems) > 0 {
		t.Fatalf("no problems expected: %v", problems)
	}
	want := map[string]string{
		"de": "/programm/musik/konzert", "en": "/en/program/music/concert", "fr": "/fr/program/musique/concert",
	}
	for _, p := range want {
		if got := x.Versions(p); !reflect.DeepEqual(got, want) {
			t.Errorf("versions of %s: %v, want %v", p, got, want)
		}
	}
	for _, test := range []struct{ path, lang, want string }{
		{"/programm/musik/konzert", "en", "/en/program/music/concert"},
		{"/fr/program/musique/concert", "en", "/en/program/music/concert"}, // through the original
		{"/en/program/music/concert", "de", "/programm/musik/konzert"},
		{"/programm", "en", "/en/program"},
		{"/programm/2025", "en", "/en/program/2025"}, // a folder without an index page, by its metadata
		{"/", "en", "/en"},
		{"/_navigation", "en", "/en/_navigation"},
		{"/en/program", "en", "/en/program"}, // its own language
	} {
		if got, ok := x.Version(test.path, test.lang); !ok || got != test.want {
			t.Errorf("version of %s in %s: %q %v, want %q", test.path, test.lang, got, ok, test.want)
		}
	}
	if got, ok := x.Version("/programm/2025/lesung", "en"); ok {
		t.Errorf("a page without a translation has no version: %q", got)
	}
	if got := x.Original("/en/program/music/concert"); got != "/programm/musik/konzert" {
		t.Errorf("original: %q", got)
	}
	if got := x.File("/en/program"); got != "/sites/k/en/program/index.yaml" {
		t.Errorf("file of a folder page: %q", got)
	}
	if x.Versions("/programm/2025/lesung") != nil {
		t.Error("a page without a translation has no versions")
	}
}

// Rules protect a page by its path: the address of a translation, and of everything below a translated page or folder,
// is that of the original.
func TestAddressIsThePathOfTheOriginal(t *testing.T) {
	s := testSite(t, "de", "en")
	x := build(t, s, files(
		"/intern/index.yaml", "type: page\ntitle: Intern\n",
		"/intern/bericht.yaml", "type: page\ntitle: Bericht\n",
		"/en/internal/index.yaml", "type: page\ntitle: Internal\nmeta: {translation_of: ref:/intern}\n",
		"/en/internal/report.yaml", "type: page\ntitle: Report\nmeta: {translation_of: ref:/intern/bericht}\n",
		"/en/internal/only-english.yaml", "type: page\ntitle: Only in English\n",
		"/en/about.yaml", "type: page\ntitle: About\n",
	))
	for path, want := range map[string]string{
		"/en/internal/report":       "/intern/bericht",
		"/en/internal/only-english": "/intern/only-english", // below a translated folder
		"/en/internal":              "/intern",
		"/en/about":                 "/about", // the folder of the language translates the root
		"/intern/bericht":           "/intern/bericht",
	} {
		if got := x.Address(path); got != want {
			t.Errorf("address of %s: %q, want %q", path, got, want)
		}
	}
	var none *Index
	if none.Address("/a") != "/a" || none.Original("/a") != "/a" || none.Versions("/a") != nil {
		t.Error("the nil index (one language) translates nothing")
	}
}

// Links that cannot be used are left out and reported: nothing there, the own language, a translation instead of the
// original, a second translation into the same language, no reference.
func TestIndexReportsLinksItCannotUse(t *testing.T) {
	s := testSite(t, "de", "en", "fr")
	x := build(t, s, files(
		"/a.yaml", "type: page\ntitle: A\n",
		"/b.yaml", "type: page\ntitle: B\nmeta: {translation_of: ref:/a}\n",
		"/en/a.yaml", "type: page\ntitle: A\nmeta: {translation_of: ref:/a}\n",
		"/en/a-again.yaml", "type: page\ntitle: A again\nmeta: {translation_of: ref:/a}\n",
		"/fr/a.yaml", "type: page\ntitle: A\nmeta: {translation_of: ref:/en/a}\n",
		"/fr/gone.yaml", "type: page\ntitle: Gone\nmeta: {translation_of: ref:/gone}\n",
		"/fr/text.yaml", "type: page\ntitle: Text\nmeta: {translation_of: \"die Seite A\"}\n",
	))
	got := map[string]string{}
	for _, p := range x.Problems() {
		got[strings.TrimPrefix(p.Path, "/sites/k")] = p.Message
		if p.Missing != (p.Path == "/sites/k/fr/gone.yaml") {
			t.Errorf("only a link to nothing is missing: %v", p)
		}
	}
	want := map[string]string{
		"/b.yaml":          "translation_of names /a, a page in its own language (de)",
		"/en/a-again.yaml": "/en/a already translates /a into en",
		"/fr/a.yaml":       "translation_of /en/a is itself a translation: name its original /a",
		"/fr/gone.yaml":    "translation_of names /gone, which does not exist",
		"/fr/text.yaml":    `translation_of must be a reference to a page or folder, like ref:/about (not "die Seite A")`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got %v\nwant %v", got, want)
	}
	if v, _ := x.Version("/a", "en"); v != "/en/a" {
		t.Errorf("the first translation by its path counts: %q", v)
	}
}

// A translation shows the fields that are the same in every language as its original has them.
func TestMergeTakesTheSharedFieldsFromTheOriginal(t *testing.T) {
	original := &model.Model{
		Type: "event", Title: "Konzert",
		Meta:   map[string]any{"date": "2026-11-01", "tags": []any{"Musik"}},
		Fields: map[string]any{"start": "2026-11-01T20:00", "venue": "Saal", "image": "ref:/media/a.jpg"},
	}
	own := &model.Model{
		Type: "event", Title: "Concert",
		Meta:   map[string]any{"translation_of": "ref:/konzert", "tags": []any{"Music"}, "date": "1999-01-01"},
		Fields: map[string]any{"start": "1999-01-01T00:00", "venue": "Hall"},
	}
	merged := Merge(own, original, schema.Sharing{Fields: []string{"start", "image", "end"}, Meta: []string{"date"}})
	if merged.Title != "Concert" || merged.Fields["venue"] != "Hall" || merged.Meta["tags"].([]any)[0] != "Music" {
		t.Errorf("its own words stay: %+v", merged)
	}
	if merged.Fields["start"] != "2026-11-01T20:00" || merged.Fields["image"] != "ref:/media/a.jpg" ||
		merged.Meta["date"] != "2026-11-01" {
		t.Errorf("the shared ones come from the original: %+v", merged)
	}
	if _, ok := merged.Fields["end"]; ok {
		t.Error("a shared field the original has not is not there")
	}
	if own.Fields["start"] != "1999-01-01T00:00" {
		t.Error("the translation itself is left alone")
	}
	if Merge(&model.Model{Type: "page"}, original, schema.Sharing{Fields: []string{"start"}}).Fields != nil {
		t.Error("a translation of another type is shown as it is")
	}
}

// boardSharing is what a translation of a page with a list of members shares: the names and photos of the members,
// and of the links in each entry the addresses; it has the roles and the texts of the links of its own.
var boardSharing = schema.Sharing{Lists: map[string]schema.Entries{
	"members": {Own: []string{"role"}, Lists: map[string]schema.Entries{"links": {Own: []string{"text"}}}},
}}

// A translation shows the entries of a list of its original, in its order and with its photos, with its own texts in
// them by the ids of the entries; a text it does not have yet, and an entry it does not have at all, show the
// original's.
func TestMergeShowsTheEntriesOfTheOriginalWithTheirTexts(t *testing.T) {
	original := &model.Model{Type: "page", Fields: map[string]any{"members": []any{
		map[string]any{"id": "anna", "name": "Anna", "role": "Chair", "photo": "ref:/media/anna.jpg",
			"links": []any{map[string]any{"id": "home", "url": "https://anna.example", "text": "Homepage"}}},
		map[string]any{"id": "bene", "name": "Ben", "role": "Treasurer"},
		map[string]any{"id": "carl", "name": "Carl", "role": "Secretary"},
	}}}
	own := &model.Model{Type: "page", Fields: map[string]any{"members": []any{
		map[string]any{"id": "bene", "role": "Kassenwart", "name": "Benedikt", "photo": "ref:/media/other.jpg"},
		map[string]any{"id": "anna", "role": "Vorsitzende",
			"links": []any{map[string]any{"id": "home", "text": "Startseite", "url": "https://other.example"}}},
		map[string]any{"id": "gone", "role": "Ehemalig"},
	}}}
	merged := Merge(own, original, boardSharing).Fields["members"].([]any)
	if len(merged) != 3 {
		t.Fatalf("the entries of the original: %v", merged)
	}
	anna, ben, carl := merged[0].(map[string]any), merged[1].(map[string]any), merged[2].(map[string]any)
	if anna["id"] != "anna" || anna["role"] != "Vorsitzende" || anna["photo"] != "ref:/media/anna.jpg" {
		t.Errorf("in the order of the original, with its photo and the translated role: %v", anna)
	}
	if link := anna["links"].([]any)[0].(map[string]any); link["text"] != "Startseite" ||
		link["url"] != "https://anna.example" {
		t.Errorf("a list in an entry is merged the same way: %v", link)
	}
	if ben["name"] != "Ben" || ben["role"] != "Kassenwart" {
		t.Errorf("a field the translation shares comes from the original: %v", ben)
	}
	if carl["role"] != "Secretary" {
		t.Errorf("an entry the translation does not have shows the original's texts: %v", carl)
	}
	if missing := boardSharing.Lists["members"].Missing(own.Fields["members"], original.Fields["members"]); missing != 1 {
		t.Errorf("one entry is not translated yet: %d", missing)
	}
}

// The words of an original are the texts of its entries: a new photo does not make a translation outdated, a changed
// role or a new entry does.
func TestBaseSumsUpTheTextsOfTheEntries(t *testing.T) {
	page := func(photo, role string, more ...any) *model.Model {
		members := append([]any{map[string]any{"id": "anna", "name": "Anna", "role": role, "photo": photo}}, more...)
		return &model.Model{Type: "page", Title: "Board", Fields: map[string]any{"members": members}}
	}
	base := Base(page("ref:/media/a.jpg", "Chair"), boardSharing)
	if Base(page("ref:/media/b.jpg", "Chair"), boardSharing) != base {
		t.Error("a photo is the same in every language")
	}
	if Base(page("ref:/media/a.jpg", "Chairwoman"), boardSharing) == base {
		t.Error("a role is a text")
	}
	if Base(page("ref:/media/a.jpg", "Chair", map[string]any{"id": "bene", "role": "Treasurer"}), boardSharing) == base {
		t.Error("a new entry brings texts to translate")
	}
}

// The cache builds the index of the working tree again when a model changes, that of a release once.
func TestCacheBuildsAgainWhenAModelChanges(t *testing.T) {
	contentSite := testSite(t, "de", "en")
	mem := resource.NewMem(files(
		"/a.yaml", "type: page\ntitle: A\n",
		"/en/a.yaml", "type: page\ntitle: A\n",
	))
	cache := &Cache{}
	ctx := context.Background()
	x, err := cache.Index(ctx, mem, contentSite)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := x.Version("/a", "en"); ok {
		t.Fatal("not linked yet")
	}
	if again, _ := cache.Index(ctx, mem, contentSite); again != x {
		t.Error("nothing changed: the same index")
	}
	if err := mem.Put(ctx, "/sites/k/en/a.yaml", []byte("type: page\ntitle: A\nmeta: {translation_of: ref:/a}\n")); err != nil {
		t.Fatal(err)
	}
	x, err = cache.Index(ctx, mem, contentSite)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := x.Version("/a", "en"); !ok || v != "/en/a" {
		t.Errorf("linked after the change: %q %v", v, ok)
	}
	if x, _ := cache.Index(ctx, mem, testSite(t)); x != nil {
		t.Error("a site with one language has no index")
	}
}

// The folders of the languages are versions of the root without saying so.
func TestTheFoldersOfTheLanguagesTranslateTheRoot(t *testing.T) {
	s := testSite(t, "de", "en", "fr")
	x := build(t, s, files("/a.yaml", "type: page\ntitle: A\n", "/en/b.yaml", "type: page\ntitle: B\n"))
	if v, ok := x.Version("/", "en"); !ok || v != "/en" || x.Original("/en") != "/" {
		t.Errorf("/en translates /: %q %v %q", v, ok, x.Original("/en"))
	}
	if _, ok := x.Version("/", "fr"); ok {
		t.Error("a language without a folder has no version of the root")
	}
	if v, _ := x.Version("/en", "de"); v != "/" {
		t.Errorf("and back: %q", v)
	}
}
