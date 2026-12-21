package schema

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// The core page types are defined once, in core.yaml; every site has them, and a theme only lists what it changes or
// adds.
func TestTheCoreDefinesTheCoreTypes(t *testing.T) {
	builtin := Core()
	for _, name := range []string{"article", "page", "event", "event-list", "article-list", "redirect"} {
		if def, ok := builtin.Types[name]; !ok || def.Title == "" || len(def.Fields) == 0 {
			t.Errorf("the core defines the type %q: %+v", name, def)
		}
	}
	// the fields of an article are the ones its templates read
	article := map[string]string{}
	for _, f := range builtin.Types["article"].Fields {
		article[f.Name] = f.Type
	}
	for name, kind := range map[string]string{"teaser": "textarea", "image": "image", "image_alt": "text", "body": "blocks"} {
		if article[name] != kind {
			t.Errorf("article.%s should be %s, is %q", name, kind, article[name])
		}
	}
	// a page can hold content elements: its schema says so, and the editor builds the element editor from that
	var hasElements bool
	for _, f := range builtin.Types["page"].Fields {
		hasElements = hasElements || (f.Name == "elements" && f.Type == "elements")
	}
	if !hasElements {
		t.Error("the type page has an elements field")
	}
	// An extension defines types of its own under types, and adds optional fields (and meta fields) to those of others
	// under extend: the pages written for the core keep passing, whichever extensions a site uses. A field that exists
	// or is required is left out and reported.
	ext := &Source{
		Name:  "extension x",
		Types: map[string]TypeDef{"recipe": {Title: "Recipe", Fields: []FieldDef{{Name: "serves", Type: "number", Required: true}}}},
		Extend: map[string]Addition{
			"event":   {Fields: []FieldDef{{Name: "ticket_url", Type: "url"}}, Meta: []FieldDef{{Name: "series", Type: "text"}}},
			"article": {Fields: []FieldDef{{Name: "teaser", Type: "text"}, {Name: "rating", Type: "number", Required: true}}, Meta: []FieldDef{{Name: "date", Type: "text"}}},
		},
	}
	// A type is defined once: one of the core or of another extension defined again is left out and reported, naming
	// both, and so is an addition to a type nobody defines. An extension listed before the one whose type it extends
	// adds to it all the same.
	again := &Source{Name: "extension y", Types: map[string]TypeDef{
		"article": {Title: "My article", Fields: []FieldDef{{Name: "rating", Type: "number"}}},
		"recipe":  {Title: "Cocktail"},
	}}
	nowhere := &Source{Name: "extension z", Extend: map[string]Addition{"cocktail": {Fields: []FieldDef{{Name: "ice", Type: "boolean"}}}}}
	before := &Source{Name: "extension w", Extend: map[string]Addition{"recipe": {Fields: []FieldDef{{Name: "vegan", Type: "boolean"}}}}}
	reg := NewRegistry(Core(), before, ext, again, nowhere)
	merged := reg.Types()
	if ev := merged["event"]; ev.Title != "Event" || ev.Fields[len(ev.Fields)-1].Name != "ticket_url" || ev.Meta[0].Name != "series" || ev.Origin != "core" {
		t.Errorf("optional fields are added to a core type: %+v", ev)
	}
	if merged["article"].Title != "Article" || len(merged["article"].Fields) != 5 || names(reg.Meta("article")) != "date,description,noindex,offline_at,author,tags,comments" {
		t.Errorf("nothing that would change a core type is taken over: %+v", merged["article"])
	}
	if recipe := merged["recipe"]; recipe.Title != "Recipe" || !recipe.Fields[0].Required || recipe.Origin != "extension x" || names(recipe.Fields) != "serves,vegan" {
		t.Errorf("a type of its own is the extension's to define, and others add to it: %+v", recipe)
	}
	problems := strings.Join(reg.Problems(), "\n")
	for _, want := range []string{
		`extension x: type "article" of core: field "teaser" exists already`,
		`extension x: type "article" of core: the added field "rating" cannot be required`,
		`extension x: type "article" of core meta: field "date" exists already`,
		`extension y: type "article" is defined by core already (to add fields to it, name it under extend)`,
		`extension y: type "recipe" is defined by extension x already`,
		`extension z: extend: type "cocktail" is defined by none of the core and the extensions of the site`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in\n%s", want, problems)
		}
	}
	if len(reg.Problems()) != 6 {
		t.Errorf("exactly the six are reported: %v", reg.Problems())
	}
	// the check of a source finds what it cannot mean under extend
	odd := &Source{
		Types: map[string]TypeDef{"recipe": {Title: "Recipe"}},
		Extend: map[string]Addition{
			"recipe":   {Fields: []FieldDef{{Name: "serves", Type: "number"}}},
			"Bad Name": {Fields: []FieldDef{{Name: "x", Type: "text"}}},
			"article":  {},
			"page":     {Fields: []FieldDef{{Name: "y", Type: "nope"}}},
		},
		ExtendElements: map[string]Addition{"text": {Meta: []FieldDef{{Name: "mood", Type: "text"}}}},
	}
	oddProblems := strings.Join(odd.Problems(), "\n")
	for _, want := range []string{
		`extend: type "recipe": it is defined in this file, so its fields belong in its definition`,
		`extend: type "Bad Name": invalid name`,
		`extend: type "article": adds no fields`,
		`extend: type "page" field "y": unknown type "nope"`,
		`extend_elements: element "text": an element has no meta fields`,
	} {
		if !strings.Contains(oddProblems, want) {
			t.Errorf("missing %q in\n%s", want, oddProblems)
		}
	}
	// a shared meta field cannot be defined again either, a new one is added
	shared := NewRegistry(Core(), &Source{Name: "extension y", Meta: []FieldDef{{Name: "date", Type: "text"}, {Name: "mood", Type: "text"}}})
	if names(shared.Meta("page")) != "date,description,noindex,offline_at,mood" || len(shared.Problems()) != 1 || !strings.Contains(shared.Problems()[0], `extension y: shared meta: field "date" exists already`) {
		t.Errorf("shared meta: %s %v", names(shared.Meta("page")), shared.Problems())
	}
	if problems := builtin.Problems(); len(problems) != 0 {
		t.Errorf("core.yaml is valid: %v", problems)
	}
}

func names(fields []FieldDef) string {
	var out []string
	for _, f := range fields {
		out = append(out, f.Name)
	}
	return strings.Join(out, ",")
}

// The shared metadata (the date, the description for search engines and whether to hide the page from them) is defined
// once in the core; a type adds its own, replaces a shared field, or turns the shared ones off.
func TestMeta(t *testing.T) {
	builtin := NewRegistry(Core())
	if got := names(builtin.Meta("article")); got != "date,description,noindex,offline_at,author,tags,comments" {
		t.Errorf("an article has the shared fields and its own author, tags and comments: %s", got)
	}
	if got := names(builtin.Meta("page")); got != "date,description,noindex,offline_at" {
		t.Errorf("a page has the shared fields: %s", got)
	}
	if got := names(builtin.Meta("something-new")); got != "date,description,noindex,offline_at" {
		t.Errorf("a type nobody defined has the shared fields: %s", got)
	}
	if got := names(builtin.Meta("event")) + names(builtin.Meta("event-list")); got != "" {
		t.Errorf("events have no metadata, their times are in fields: %q", got)
	}
	if got := names(builtin.Meta("redirect")); got != "" {
		t.Errorf("a redirect has no metadata, it is never listed: %q", got)
	}
	// the article replaces the shared date in place (same position) with a date and time, and gives it a default
	article := builtin.Meta("article")
	if article[0].Name != "date" || article[0].Type != "datetime" || article[0].Default != "now" {
		t.Errorf("the date of an article is its own definition: %+v", article[0])
	}
	// a theme adds a shared field, and a type of its own with and without inheritance
	no := false
	theme := &Source{
		Name: "theme",
		Meta: []FieldDef{{Name: "featured", Type: "boolean", Label: "Featured"}},
		Types: map[string]TypeDef{
			"note":  {Title: "Note", Meta: []FieldDef{{Name: "mood", Type: "text"}}},
			"quick": {Title: "Quick", InheritMeta: &no, Meta: []FieldDef{{Name: "mood", Type: "text"}}},
		},
	}
	own := NewRegistry(Core(), theme)
	if got := names(own.Meta("note")); got != "date,description,noindex,offline_at,featured,mood" {
		t.Errorf("shared fields of the core and of the theme, then the type's: %s", got)
	}
	if got := names(own.Meta("quick")); got != "mood" {
		t.Errorf("inherit_meta: false leaves the shared ones out: %s", got)
	}
	if got := names(own.Meta("article")); got != "date,description,noindex,offline_at,featured,author,tags,comments" {
		t.Errorf("core types keep working under a theme with its own shared field: %s", got)
	}
}

func TestMetaIsCheckedWhenPublishing(t *testing.T) {
	m := NewRegistry(Core())
	check := func(typ string, meta map[string]any) []string {
		return m.CheckModel(&model.Model{Type: typ, Title: "T", Meta: meta}, time.UTC)
	}
	if got := check("article", map[string]any{"date": "2026-10-11", "author": "Ada", "tags": []any{"a", "b"}}); len(got) != 0 {
		t.Errorf("a valid article: %v", got)
	}
	if got := check("article", nil); len(got) != 0 {
		t.Errorf("metadata is optional: %v", got)
	}
	for _, date := range []string{"2026-09-01T10:00", "2026-09-01"} {
		if got := check("article", map[string]any{"date": date}); len(got) != 0 {
			t.Errorf("an article appears at a time of day, or on a day: %s: %v", date, got)
		}
	}
	for name, tc := range map[string]struct {
		typ  string
		meta map[string]any
		want string
	}{
		"date without zeros": {"page", map[string]any{"date": "2026-9-1"}, `meta "Date" must be a date like 2026-10-24`},
		"date with a time":   {"page", map[string]any{"date": "2026-09-01T10:00"}, "without a time"},
		"article at 25:00":   {"article", map[string]any{"date": "2026-09-01T25:00"}, `meta "Date" must be a date and time like 2026-10-24T20:00`},
		"date that is text":  {"page", map[string]any{"date": "yesterday"}, "must be a date"},
		"author is a list":   {"article", map[string]any{"author": []any{"a"}}, `meta "Author" must be text`},
		"tags is a string":   {"article", map[string]any{"tags": "a, b"}, `meta "Tags" must be a list of short texts`},
		"empty tag":          {"article", map[string]any{"tags": []any{"a", " "}}, "short texts"},
		"tag is a number":    {"article", map[string]any{"tags": []any{1}}, "short texts"},
		"tag too long":       {"article", map[string]any{"tags": []any{strings.Repeat("x", 81)}}, "up to 80 characters"},
		"too many tags":      {"article", map[string]any{"tags": make([]any, 51)}, "at most 50"},
	} {
		got := strings.Join(check(tc.typ, tc.meta), "\n")
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in %q", name, tc.want, got)
		}
	}
	// an event has no metadata in its schema, so nothing in meta is checked
	for _, p := range check("event", map[string]any{"date": "sometime"}) {
		if strings.Contains(p, "meta") {
			t.Errorf("events do not check meta: %s", p)
		}
	}
	// a theme can make a meta field required
	own := NewRegistry(Core(), &Source{Types: map[string]TypeDef{"note": {Meta: []FieldDef{{Name: "author", Type: "text", Label: "Written by", Required: true}}}}})
	if got := own.CheckModel(&model.Model{Type: "note", Title: "T"}, time.UTC); len(got) != 1 || got[0] != `meta "Written by" is required` {
		t.Errorf("required meta: %v", got)
	}
}

// A field "references" is a list of pages and files. The core has the kind, an extension the fields: the related pages
// of an article, say, with their label and how many there may be. A translation shows them as its original has them (a
// reference leads to the version in the language of the page anyway).
func TestAnExtensionAddsAListOfReferences(t *testing.T) {
	ptr := func(n float64) *float64 { return &n }
	ext := &Source{Name: "extension x", Extend: map[string]Addition{
		"article": {Fields: []FieldDef{
			{Name: "related", Label: "Read on", Type: "references", Only: "page", Max: ptr(3)},
			{Name: "gallery", Label: "Gallery", Type: "references", Only: "media", Min: ptr(2)},
			{Name: "sources", Label: "Sources", Type: "references"},
		}},
	}}
	reg := NewRegistry(Core(), ext)
	if problems := append(ext.Problems(), reg.Problems()...); len(problems) != 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	if fields := reg.Shared("article").Fields; !slices.Contains(fields, "related") || !slices.Contains(fields, "gallery") {
		t.Errorf("a translation shows the references of its original: %v", fields)
	}
	check := func(field string, value any) string {
		fields := map[string]any{field: value}
		return strings.Join(reg.CheckModel(&model.Model{Type: "article", Title: "T", Fields: fields}, time.UTC), "\n")
	}
	for name, tc := range map[string]struct {
		field string
		value any
	}{
		"pages":                  {"related", []any{"ref:/posts/a", "ref:/about#team"}},
		"as many as allowed":     {"related", []any{"ref:/a", "ref:/b", "ref:/c"}},
		"an empty list":          {"related", []any{}},
		"files of site and lib":  {"gallery", []any{"ref:/media/a.jpg", "lib:/media/b.png"}},
		"pages and files":        {"sources", []any{"ref:/posts/a", "ref:/media/a.pdf", "lib:/media/b.pdf"}},
		"no minimum while empty": {"gallery", []any{}},
	} {
		if got := check(tc.field, tc.value); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
	for name, tc := range map[string]struct {
		field string
		value any
		want  string
	}{
		"a single reference": {"related", "ref:/posts/a", `"Read on" must be a list of references`},
		"a web address":      {"sources", []any{"https://example.org"}, "must be a list of references to pages or files"},
		"not a text":         {"sources", []any{3}, "must be a list of references to pages or files"},
		"a file for a page":  {"related", []any{"ref:/media/a.jpg"}, "may only name pages (like ref:/posts/hello), not ref:/media/a.jpg"},
		"a library file":     {"related", []any{"lib:/media/a.jpg"}, "may only name pages"},
		"a page for a file":  {"gallery", []any{"ref:/posts/a", "ref:/media/a.jpg"}, "may only name files (like ref:/media/photo.jpg), not ref:/posts/a"},
		"more than max":      {"related", []any{"ref:/a", "ref:/b", "ref:/c", "ref:/d"}, "may have at most 3 entries"},
		"fewer than min":     {"gallery", []any{"ref:/media/a.jpg"}, "must have at least 2 entries"},
		"more than ever":     {"sources", make([]any, 101), "may have at most 100 entries"},
		"twice":              {"sources", []any{"ref:/a", "ref:/b", "ref:/a"}, "names ref:/a twice"},
	} {
		if got := check(tc.field, tc.value); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in %q", name, tc.want, got)
		}
	}
	required := NewRegistry(Core(), &Source{Types: map[string]TypeDef{
		"note": {Fields: []FieldDef{{Name: "see", Label: "See", Type: "references", Required: true}}},
	}})
	if got := required.CheckModel(&model.Model{Type: "note", Title: "T", Fields: map[string]any{"see": []any{}}}, time.UTC); len(got) != 1 || got[0] != `"See" is required` {
		t.Errorf("a required list needs an entry: %v", got)
	}
}

// What a field suggests is checked with its definition: names for a field of text, of fields with the field that
// holds their type; barriers for a field of blocks.
func TestWhatAFieldSuggestsIsChecked(t *testing.T) {
	ext := &Source{Name: "extension x", Elements: map[string]TypeDef{
		"listing": {Fields: []FieldDef{
			{Name: "kind", Type: "text", Suggest: "types"},
			{Name: "order", Type: "text", Suggest: "fields:kind"},
			{Name: "ending", Type: "text", Suggest: "date-fields"},
			{Name: "a", Type: "select", Options: []string{"x"}, Suggest: "types"},
			{Name: "b", Type: "text", Suggest: "pages"},
			{Name: "c", Type: "text", Suggest: "fields:order"},
			{Name: "d", Type: "text", Suggest: "types:kind"},
			{Name: "issues", Type: "blocks", Suggest: "barriers"},
			{Name: "e", Type: "textarea", Suggest: "barriers"},
			{Name: "f", Type: "blocks", Suggest: "types"},
		}},
	}}
	problems := strings.Join(ext.Problems(), "\n")
	for _, want := range []string{
		`field "a": only a field of type text has "suggest"`,
		`field "b": suggest must be types, fields, date-fields or form-fields, got "pages"`,
		`field "c": suggest names a field that suggests types after the colon, got "order"`,
		`field "d": suggest must be types, fields, date-fields or form-fields, got "types:kind"`,
		`field "e": only a field of type blocks suggests barriers`,
		`field "f": only a field of type text has "suggest"`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("want %q in:\n%s", want, problems)
		}
	}
	for _, fine := range []string{`field "kind"`, `field "order"`, `field "ending"`, `field "issues"`} {
		if strings.Contains(problems, fine) {
			t.Errorf("a field that suggests rightly has a problem: %s\n%s", fine, problems)
		}
	}
}

// What a field "references" can be told is checked with its definition.
func TestTheDefinitionOfAListOfReferencesIsChecked(t *testing.T) {
	ptr := func(n float64) *float64 { return &n }
	ext := &Source{Name: "extension x", Types: map[string]TypeDef{
		"note": {Fields: []FieldDef{
			{Name: "a", Type: "references", Only: "pages"},
			{Name: "b", Type: "references", Max: ptr(2.5)},
			{Name: "c", Type: "references", Min: ptr(-1)},
			{Name: "d", Type: "references", Max: ptr(0)},
			{Name: "e", Type: "references", Min: ptr(3), Max: ptr(2)},
			{Name: "f", Type: "references", Max: ptr(101)},
			{Name: "g", Type: "url", Only: "page"},
			{Name: "h", Type: "references", Only: "media", Types: []string{"note"}},
			{Name: "i", Type: "url", Types: []string{"note"}},
			{Name: "j", Type: "references", Types: []string{""}},
		}},
	}}
	problems := strings.Join(ext.Problems(), "\n")
	for _, want := range []string{
		`field "a": only must be page or media, got "pages"`,
		`field "b": min and max are numbers of entries, whole and at most 100`,
		`field "c": min and max are numbers of entries`,
		`field "d": min and max are numbers of entries`,
		`field "e": min is more than max`,
		`field "f": min and max are numbers of entries`,
		`field "g": only a field of type references has "only"`,
		`field "h": types limits the pages, which only: media leaves out`,
		`field "i": only a field of type references or elements has "types"`,
		`field "j": types names a type without a name`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("want %q in:\n%s", want, problems)
		}
	}

	// the types it names are defined by some source of the site, or its pickers would offer nothing
	registry := NewRegistry(Core(), &Source{Name: "extension x", Types: map[string]TypeDef{
		"office": {},
		"service": {Fields: []FieldDef{
			{Name: "offices", Type: "references", Only: "page", Types: []string{"office", "article"}},
			{Name: "contacts", Type: "references", Types: []string{"contact"}},
		}},
	}})
	if got := registry.Problems(); len(got) != 1 || got[0] != `extension x: type "service": field "contacts": types names `+
		`"contact", which is defined by none of the core and the extensions of the site` {
		t.Errorf("an unknown type in types: %q", got)
	}
}

// A type can be an overview with a feed of the pages of other types; an element cannot, and the feed names types some
// source of the site defines.
func TestTheFeedOfATypeIsChecked(t *testing.T) {
	ext := &Source{
		Name: "extension x",
		Types: map[string]TypeDef{
			"podcast": {Feed: &FeedDef{Types: []string{"episode"}}},
			"episode": {},
			"empty":   {Feed: &FeedDef{}},
			"unnamed": {Feed: &FeedDef{Types: []string{""}}},
		},
		Elements: map[string]TypeDef{"latest": {Feed: &FeedDef{Types: []string{"episode"}}}},
	}
	if got, want := ext.Problems(), []string{
		`type "empty": its feed names no types to list`,
		`type "unnamed": its feed names a type without a name`,
		`element "latest": only a type has a feed`,
	}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	registry := NewRegistry(Core(), &Source{Name: "extension x", Types: map[string]TypeDef{
		"podcast": {Feed: &FeedDef{Types: []string{"episode", "article"}}},
		"show":    {Feed: &FeedDef{Types: []string{"broadcast"}}},
		"episode": {},
	}})
	if got := registry.Problems(); len(got) != 1 || got[0] != `extension x: type "show": its feed lists "broadcast", `+
		`which is defined by none of the core and the extensions of the site` {
		t.Errorf("an unknown type in a feed: %q", got)
	}
}

func TestMetaDefinitionsAreChecked(t *testing.T) {
	bad := &Source{
		Meta: []FieldDef{
			{Name: "a b", Type: "text"},
			{Name: "ok", Type: "nope"},
			{Name: "date", Type: "date", Default: "today"},
			{Name: "when", Type: "text", Default: "today"},
			{Name: "d2", Type: "date", Default: "yesterday"},
			{Name: "at", Type: "datetime", Default: "now"},
			{Name: "d3", Type: "date", Default: "now"},
		},
		Types: map[string]TypeDef{"x": {Meta: []FieldDef{{Name: "t", Type: "tags", Default: "a"}, {Name: "t", Type: "text"}}}},
	}
	joined := strings.Join(bad.Problems(), "\n")
	for _, want := range []string{
		`shared meta: invalid field name "a b"`, `shared meta field "ok": unknown type "nope"`, `shared meta field "d2": invalid default`,
		`shared meta field "d3": invalid default`, // "now" has a time, which a date has not
		`type "x" meta field "t": invalid default`, `type "x" meta field "t": defined twice`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{`field "date"`, `field "when"`, `field "at"`} {
		// "today" is fine for a date, "now" for a date with a time, and either is just a text for a text
		if strings.Contains(joined, unwanted) {
			t.Errorf("%s must not be a problem:\n%s", unwanted, joined)
		}
	}
	if problems := Core().Problems(); len(problems) != 0 {
		t.Errorf("core.yaml is valid: %v", problems)
	}
}

// "here" as the default of a folder field means the folder a new page is created in (the editor fills it in); for any
// other kind it is checked like every default.
func TestTheDefaultHereIsTheFolderOfANewPage(t *testing.T) {
	ok := &Source{Types: map[string]TypeDef{"list": {Fields: []FieldDef{{Name: "source", Type: "directory", Default: "here"}}}}}
	if problems := ok.Problems(); len(problems) != 0 {
		t.Errorf("here for a folder: %v", problems)
	}
	bad := &Source{Types: map[string]TypeDef{"x": {Fields: []FieldDef{{Name: "day", Type: "date", Default: "here"}, {Name: "folder", Type: "directory", Default: "posts"}}}}}
	joined := strings.Join(bad.Problems(), "\n")
	for _, want := range []string{`field "day": invalid default`, `field "folder": invalid default`} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
	// the core article overview shows the folder it is created in
	list, _ := NewRegistry(Core()).Type("article-list")
	if list.Fields[1].Name != "source" || list.Fields[1].Default != "here" {
		t.Errorf("list.source: %+v", list.Fields[1])
	}
}

// Files and folders have metadata of their own (files.meta, folders.meta): the core gives files a title (documents), a
// description, a caption, a credit, rights and an expiry besides the tags, and folders tags; an extension adds optional fields the
// same way as to the shared meta of the pages, and the values are checked like those of a page.
func TestTheMetadataOfFilesAndFolders(t *testing.T) {
	src, err := ParseSource("extension z", []byte(`
files:
  meta:
    - {name: photographer, label: Photographer, type: text, kinds: [image, video]}
    - {name: tags, type: text}
    - {name: rights, type: text, required: true}
folders:
  meta:
    - {name: owner, type: text}
`))
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(Core(), src)
	core := "title,alt,decorative,caption,focus,whole,credit,license,expires,source,tags"
	if names(reg.FileMeta()) != core+",photographer" || names(reg.FolderMeta()) != "tags,offline_at,owner" {
		t.Errorf("files %s, folders %s", names(reg.FileMeta()), names(reg.FolderMeta()))
	}
	problems := strings.Join(reg.Problems(), "\n")
	for _, want := range []string{`extension z: files meta: field "tags" exists already`, `extension z: files meta: the added field "rights" cannot be required`} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in\n%s", want, problems)
		}
	}
	if got := reg.CheckMeta(map[string]any{"tags": []any{"Fest", 3}, "credit": "Anna", "other": 1}, false, time.UTC); len(got) != 1 || !strings.Contains(got[0], `"Tags" must be a list of short texts`) {
		t.Errorf("file meta: %v", got)
	}
	if got := reg.CheckMeta(map[string]any{"expires": "soon", "decorative": "yes"}, false, time.UTC); len(got) != 2 {
		t.Errorf("an expiry must be a date, decoration yes or no: %v", got)
	}
	// The focal point is a point of the image in percent from the left and from the top.
	if got := reg.CheckMeta(map[string]any{"focus": "40% 30%"}, false, time.UTC); len(got) != 0 {
		t.Errorf("a focal point: %v", got)
	}
	for _, odd := range []any{"40 30", "140% 30%", "top left", 40} {
		if got := reg.CheckMeta(map[string]any{"focus": odd}, false, time.UTC); len(got) != 1 ||
			!strings.Contains(got[0], "must be a point of the image") {
			t.Errorf("focus %v: %v", odd, got)
		}
	}
	// A field can be limited to kinds of file.
	for _, field := range reg.FileMeta() {
		switch field.Name {
		case "alt", "decorative", "caption", "focus", "whole", "source":
			if !field.For("image") || field.For("document") {
				t.Errorf("%s is for images only: %v", field.Name, field.Kinds)
			}
		case "photographer":
			if !field.For("video") || field.For("audio") {
				t.Errorf("photographer: %v", field.Kinds)
			}
		default:
			if !field.For("document") {
				t.Errorf("%s is for every file", field.Name)
			}
		}
	}
	odd := &Source{Files: MetaSection{Meta: []FieldDef{{Name: "x", Type: "text", Kinds: []string{"picture"}}}}}
	if got := strings.Join(odd.Problems(), "\n"); !strings.Contains(got, `unknown kind of file "picture"`) {
		t.Errorf("an unknown kind: %s", got)
	}
	if got := reg.CheckMeta(map[string]any{"tags": "Fest"}, true, time.UTC); len(got) != 1 {
		t.Errorf("folder meta: %v", got)
	}
	if got := reg.CheckMeta(map[string]any{"tags": []any{"Fest"}}, true, time.UTC); len(got) != 0 {
		t.Errorf("valid folder meta: %v", got)
	}
	if _, err := ParseSource("x", []byte("files:\n  image:\n    meta: []\n")); err == nil {
		t.Error("files knows only meta")
	}
}

// A translation has the texts of its own; the fields that are the same in every language it shows as its original has
// them, so they are checked there, not in the translation.
func TestATranslationIsCheckedForItsOwnFieldsOnly(t *testing.T) {
	registry := NewRegistry(Core())
	eventSharing := registry.Shared("event")
	shared, sharedMeta := eventSharing.Fields, eventSharing.Meta
	if !slices.Contains(shared, "start") || slices.Contains(shared, "location") || slices.Contains(sharedMeta, "noindex") {
		t.Errorf("an event shares its times, not its texts, and noindex is per language: %v %v", shared, sharedMeta)
	}
	articleSharing := registry.Shared("article")
	if fields, meta := articleSharing.Fields, articleSharing.Meta; !slices.Contains(fields, "image") ||
		!slices.Contains(meta, "date") || slices.Contains(fields, "body") || slices.Contains(meta, "author") {
		t.Errorf("an article shares its image and date: %v %v", fields, meta)
	}
	event := &model.Model{
		Type: "event", Title: "Concert", Meta: map[string]any{"translation_of": "ref:/konzert"},
		Fields: map[string]any{"location": []any{"no text"}},
	}
	got := registry.CheckModel(event, time.UTC)
	if len(got) != 1 || !strings.Contains(got[0], `"Venue" must be text`) {
		t.Errorf("the start comes from the original, the venue is its own: %v", got)
	}
	event.Meta = nil
	if got := strings.Join(registry.CheckModel(event, time.UTC), "\n"); !strings.Contains(got, `"Start" is required`) {
		t.Errorf("an original needs its start: %v", got)
	}
}

// The areas of content elements of a type: its fields of type "elements", and "elements", which every page has. An area
// that is inherited needs an id on every element; what a page takes of it is checked in its metadata "inherit".
func TestAreasAndWhatAPageTakesOfThem(t *testing.T) {
	ext := &Source{Name: "extension x", Types: map[string]TypeDef{
		"landing": {Fields: []FieldDef{
			{Name: "body", Type: "blocks"},
			{Name: "sidebar", Label: "Margin column", Type: "elements", Inherit: true},
			{Name: "bottom", Type: "elements"},
		}},
	}}
	reg := NewRegistry(Core(), ext)
	if problems := append(ext.Problems(), reg.Problems()...); len(problems) != 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	names := func(fields []FieldDef) string {
		var out []string
		for _, f := range fields {
			out = append(out, f.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(reg.Areas("landing")); got != "sidebar,bottom,elements" {
		t.Errorf("the areas of a type: %s", got)
	}
	if got := names(reg.Areas("unknown")); got != "elements" {
		t.Errorf("a type without a definition has the elements: %s", got)
	}
	check := func(fields, meta map[string]any) string {
		return strings.Join(reg.CheckModel(&model.Model{Type: "landing", Title: "T", Fields: fields, Meta: meta}, time.UTC), "\n")
	}
	text := func(id string) map[string]any {
		element := map[string]any{"type": "text", "body": "x"}
		if id != "" {
			element["id"] = id
		}
		return element
	}
	if got := check(map[string]any{"sidebar": []any{text("aaaa1"), text("bbbb2")}, "bottom": []any{text("")}}, map[string]any{
		"inherit": map[string]any{"sidebar": map[string]any{"hide": []any{"cccc3"}}},
	}); got != "" {
		t.Errorf("valid: %s", got)
	}
	for name, tc := range map[string]struct {
		fields, meta map[string]any
		want         string
	}{
		"no id":           {map[string]any{"sidebar": []any{text("")}}, nil, "sidebar[0]: needs an id"},
		"twice":           {map[string]any{"sidebar": []any{text("aaaa1"), text("aaaa1")}}, nil, `sidebar[1]: the id "aaaa1" is there twice`},
		"broken element":  {map[string]any{"bottom": []any{map[string]any{"type": "nope"}}}, nil, "bottom[0]: unknown element type"},
		"inherit a list":  {nil, map[string]any{"inherit": []any{"sidebar"}}, `meta "inherit" must name areas`},
		"inherit true":    {nil, map[string]any{"inherit": map[string]any{"sidebar": true}}, "true is the default"},
		"hide not a list": {nil, map[string]any{"inherit": map[string]any{"sidebar": map[string]any{"hide": "aaaa1"}}}, "must be {hide: [id, …]}"},
		"hide no id":      {nil, map[string]any{"inherit": map[string]any{"sidebar": map[string]any{"hide": []any{"A!"}}}}, "hide must list ids"},
		"not inherited":   {nil, map[string]any{"inherit": map[string]any{"bottom": false}}, `"bottom": the type has no area of that name that is inherited`},
	} {
		if got := check(tc.fields, tc.meta); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in %q", name, tc.want, got)
		}
	}
	bad := &Source{Types: map[string]TypeDef{"x": {Fields: []FieldDef{{Name: "t", Type: "text", Inherit: true}}}}}
	if !strings.Contains(strings.Join(bad.Problems(), "\n"), "only a field of type elements (an area) can be inherited") {
		t.Errorf("inherit is for areas only: %v", bad.Problems())
	}
	if id := NewElementID(map[string]bool{}); !ElementIDPattern.MatchString(id) {
		t.Errorf("a new id: %q", id)
	}
}

// The fields of a form are elements only the area of a form page holds (named_only, and the types of the area): no
// other area offers them, and that area holds nothing else.
func TestTheFieldsOfAFormAreOnlyInTheAreaOfAForm(t *testing.T) {
	reg := NewRegistry(Core())
	check := func(typ, area string, element map[string]any) []string {
		return reg.CheckModel(&model.Model{Type: typ, Title: "T", Fields: map[string]any{
			area: []any{element}, "to": "office@example.org",
		}}, time.UTC)
	}
	input := map[string]any{"type": "form-input", "label": "Name"}
	if got := check("form", "inputs", input); len(got) != 0 {
		t.Errorf("a field in a form: %v", got)
	}
	if got := check("form", "inputs", map[string]any{"type": "form-choice", "label": "Day", "options": "Fri\nSat"}); len(got) != 0 {
		t.Errorf("a choice in a form: %v", got)
	}
	if got := strings.Join(check("page", "elements", input), "\n"); !strings.Contains(got, "form-input") {
		t.Errorf("a field of a form on a page: %q", got)
	}
	if got := strings.Join(check("form", "inputs", map[string]any{"type": "text", "body": "Hi"}), "\n"); !strings.Contains(got, "text") {
		t.Errorf("a text among the fields of a form: %q", got)
	}
	areas := reg.Areas("form") // the fields, and the area every page has
	if len(areas) != 2 || areas[0].Name != "inputs" || areas[1].Name != "elements" {
		t.Fatalf("the areas of a form: %+v", areas)
	}
	offered := reg.ElementsOf(areas[0])
	if len(offered) != 5 || !offered["form-consent"].NamedOnly || !offered["form-step"].NamedOnly ||
		!offered["form-file"].NamedOnly {
		t.Errorf("the elements of the area of a form: %v", offered)
	}
	everywhere := reg.ElementsOf(FieldDef{Name: "elements", Type: "elements"})
	if _, has := everywhere["form-input"]; has || everywhere["text"].Title == "" {
		t.Errorf("an area that names no elements offers: %v", everywhere)
	}
}
