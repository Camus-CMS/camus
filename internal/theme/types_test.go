package theme_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/theme"
)

// concertTypes is the types.yaml of an extension with a type of every field kind.
const concertTypes = `types:
  concert:
    title: Concert
    fields:
      - {name: start, label: Begins, type: datetime, required: true}
      - {name: end, label: Ends, type: datetime, not_before: start}
      - {name: location, label: Venue, type: text, required: true}
      - {name: ticket_url, label: Ticket link, type: url}
      - {name: category, type: select, options: [concert, reading], labels: {concert: Concert}}
      - {name: seats, type: number}
      - {name: sold_out, type: boolean}
      - {name: image, type: image}
      - {name: day, type: date}
`

func source(t *testing.T, y string) *schema.Source {
	t.Helper()
	s, err := schema.ParseSource("extension x", []byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ev(fields string) *model.Model { return page("concert", fields) }

func page(typ, fields string) *model.Model {
	m, err := model.Parse("/sites/b/events/x.yaml", []byte("type: "+typ+"\ntitle: X\nfields:\n"+fields))
	if err != nil {
		panic(err)
	}
	return m
}

func TestTypeSchemaProblems(t *testing.T) {
	if probs := source(t, concertTypes).Problems(); len(probs) != 0 {
		t.Fatalf("the example is valid: %v", probs)
	}
	for name, tc := range map[string]struct{ y, want string }{
		"unknown field type":    {"types:\n  e:\n    fields:\n      - {name: a, type: tint}", `unknown type "tint"`},
		"select needs options":  {"types:\n  e:\n    fields:\n      - {name: a, type: select}", "needs options"},
		"duplicate":             {"types:\n  e:\n    fields:\n      - {name: a, type: text}\n      - {name: a, type: text}", "defined twice"},
		"bad field name":        {"types:\n  e:\n    fields:\n      - {name: 'a b', type: text}", "invalid field name"},
		"bad type name":         {"types:\n  Event!:\n    fields: []", "invalid name"},
		"not_before unknown":    {"types:\n  e:\n    fields:\n      - {name: end, type: datetime, not_before: start}", "not_before"},
		"not_before wrong kind": {"types:\n  e:\n    fields:\n      - {name: start, type: text}\n      - {name: end, type: datetime, not_before: start}", "not_before"},
		"bad default":           {"types:\n  e:\n    fields:\n      - {name: a, type: select, options: [x, y], default: z}", "invalid default"},
		"bad datetime default":  {"types:\n  e:\n    fields:\n      - {name: a, type: datetime, default: soon}", "invalid default"},
	} {
		probs := source(t, tc.y).Problems()
		if len(probs) != 1 || !strings.Contains(probs[0], tc.want) {
			t.Errorf("%s: want one problem containing %q, got %v", name, tc.want, probs)
		}
	}
}

func TestCheckModel(t *testing.T) {
	registry := schema.NewRegistry(schema.Core(), source(t, concertTypes))
	berlin, _ := time.LoadLocation("Europe/Berlin")
	ok := "  start: \"2026-10-24T20:00\"\n  location: Hall\n"
	for name, tc := range map[string]struct {
		fields string
		want   []string // parts of expected messages (empty: valid)
	}{
		"valid":                 {ok, nil},
		"valid with everything": {ok + "  end: \"2026-10-24T23:00\"\n  ticket_url: https://tickets.example/x\n  category: concert\n  seats: 120\n  sold_out: false\n  image: ref:/media/a.jpg\n  day: \"2026-10-24\"\n", nil},
		"all day, date only":    {"  start: \"2026-10-24\"\n  end: \"2026-10-26\"\n  location: Hall\n", nil},
		// an end date applies until the end of the day
		"end the same day (date)": {"  start: \"2026-10-24T20:00\"\n  end: \"2026-10-24\"\n  location: Hall\n", nil},
		"internal link":           {ok + "  ticket_url: ref:/tickets\n", nil},
		"unknown fields are fine": {ok + "  extra: anything\n  one_more: [1, 2]\n", nil},
		"missing start":           {"  location: Hall\n", []string{`"Begins" is required`}},
		"missing both":            {"", []string{`"Begins" is required`, `"Venue" is required`}},
		"blank counts as missing": {"  start: \"  \"\n  location: Hall\n", []string{`"Begins" is required`}},
		"invalid start":           {"  start: soon\n  location: Hall\n", []string{`"Begins" must be a date and time`}},
		"end before start":        {ok + "  end: \"2026-10-24T18:00\"\n", []string{`"Ends" must not be before "Begins"`}},
		"end a day earlier":       {ok + "  end: \"2026-10-23\"\n", []string{`"Ends" must not be before "Begins"`}},
		"bad url":                 {ok + "  ticket_url: tickets.example/x\n", []string{`"Ticket link" must be a link`}},
		"javascript url":          {ok + "  ticket_url: \"javascript:alert(1)\"\n", []string{`must be a link`}},
		"select outside options":  {ok + "  category: party\n", []string{`"category" must be one of concert, reading`}},
		"number as text":          {ok + "  seats: many\n", []string{`"seats" must be a number`}},
		"boolean as text":         {ok + "  sold_out: yes\n", []string{`"sold_out" must be true or false`}},
		"image not a reference":   {ok + "  image: picture.jpg\n", []string{`"image" must be a reference`}},
		"date with a time":        {ok + "  day: \"2026-10-24T20:00\"\n", []string{`"day" must be a date`}},
	} {
		got := registry.CheckModel(ev(tc.fields), berlin)
		if len(got) != len(tc.want) {
			t.Errorf("%s: want %v, got %v", name, tc.want, got)
			continue
		}
		for i, w := range tc.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: problem %d = %q, want %q", name, i, got[i], w)
			}
		}
	}
	// Types without a schema are left alone.
	other, _ := model.Parse("/x.yaml", []byte("type: something-else\ntitle: A\nfields: {start: soon}\n"))
	if got := registry.CheckModel(other, berlin); got != nil {
		t.Errorf("a type without a schema is not checked: %v", got)
	}
	// Without any extension a site still has the core types, and with them their checks.
	if got := schema.NewRegistry(schema.Core()).CheckModel(page("event", ""), berlin); len(got) != 2 {
		t.Errorf("the core types are checked: %v", got)
	}
}

// At publish time the check prevents an event without a valid start from going live.
func TestCheckReportsInvalidModelsWithTheirPath(t *testing.T) {
	ctx := context.Background()
	reg := registry(t)
	files := themeFiles(map[string]string{
		"/themes/t/theme.yaml":        "title: T\nversion: 1.0.0\n",
		"/sites/b/events/good.yaml":   "type: event\ntitle: Good\nfields:\n  start: \"2026-11-01T20:00\"\n  location: Hall\n",
		"/sites/b/events/broken.yaml": "type: event\ntitle: Broken\nfields:\n  start: soon\n",
		"/sites/b/info.yaml":          "type: page\ntitle: No event\n",
		"/sites/a/events/other.yaml":  "type: article\ntitle: Site a uses the built-in theme, whose schema knows only events\n",
	})
	probs, err := theme.Check(ctx, resource.NewMem(files), reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 2 {
		t.Fatalf("two problems for the broken event: %+v", probs)
	}
	for _, p := range probs {
		if p.Site != "b" || p.Path != "/sites/b/events/broken.yaml" || !strings.HasPrefix(p.Message, "/sites/b/events/broken.yaml: ") {
			t.Errorf("problem: %+v", p)
		}
	}
	// A theme that defines types is refused: the error says where they belong.
	if _, err := theme.Load(ctx, resource.NewMem(themeFiles(map[string]string{"/themes/t/theme.yaml": "title: T\nversion: 1\ntypes:\n  e:\n    fields:\n      - {name: a, type: text}\n"})), "/themes/t", "t"); err == nil || !strings.Contains(err.Error(), "belong to an extension") {
		t.Errorf("types in a theme must reject it: %v", err)
	}
	// So is one with categories of elements, which an extension brings with its elements.
	categoriesYAML := "title: T\nversion: 1\nelement_categories:\n  - {name: shop, label: Shop}\n"
	categoriesTheme := resource.NewMem(themeFiles(map[string]string{"/themes/t/theme.yaml": categoriesYAML}))
	_, loadErr := theme.Load(ctx, categoriesTheme, "/themes/t", "t")
	if loadErr == nil || !strings.Contains(loadErr.Error(), "belong to an extension") {
		t.Errorf("element categories in a theme must reject it: %v", loadErr)
	}
}

func TestTheCoreDescribesTheEventTypesAndTheBuiltinThemeShowsThem(t *testing.T) {
	builtin, err := theme.BuiltinTheme()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"event", "event-list"} {
		td, ok := schema.Core().Types[name]
		if !ok || len(td.Fields) == 0 {
			t.Errorf("the core describes %q", name)
		}
		if builtin.Template(name, "full") == nil {
			t.Errorf("the built-in theme has a full view for %q", name)
		}
	}
	if probs := builtin.Manifest.Problems(); len(probs) != 0 {
		t.Errorf("the built-in manifest is valid: %v", probs)
	}
}
