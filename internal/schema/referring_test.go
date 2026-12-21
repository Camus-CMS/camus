package schema

import (
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// A field "referring" names a field of references of another type that may name pages of its own type; the Registry
// finds that field for it. The venue of the core has the events whose venue page it is.
func TestAFieldReferringNamesTheReferencesItIsTheOtherEndOf(t *testing.T) {
	ext := &Source{Name: "extension conf", Types: map[string]TypeDef{
		"talk": {Fields: []FieldDef{
			{Name: "speakers", Label: "Speakers", Type: "references", Only: "page", Types: []string{"speaker"}},
			{Name: "slides", Type: "references", Only: "media"},
			{Name: "related", Type: "references", Only: "page", Types: []string{"talk"}},
			{Name: "title_note", Type: "text"},
		}},
		"speaker": {Fields: []FieldDef{{Name: "sessions", Label: "Sessions", Type: "referring", Of: "talk.speakers"}}},
	}}
	reg := NewRegistry(Core(), ext)
	if problems := append(ext.Problems(), reg.Problems()...); len(problems) != 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	field, of, ok := reg.Referred("speaker", "sessions")
	if !ok || field.Name != "speakers" || field.Label != "Speakers" || len(of.Fields) != 4 {
		t.Errorf("the speakers of a talk: %+v %+v %v", field, of, ok)
	}
	if field, _, ok := reg.Referred("venue", "events"); !ok || field.Name != "venue" || field.Fill != "location" {
		t.Errorf("the venue page of an event: %+v %v", field, ok)
	}
	for _, none := range [][2]string{{"speaker", "nothing"}, {"talk", "speakers"}, {"nobody", "sessions"}} {
		if _, _, ok := reg.Referred(none[0], none[1]); ok {
			t.Errorf("%v is no field referring", none)
		}
	}
	// what a page of the type says under its name is no value, and no problem
	page := &model.Model{Type: "speaker", Title: "Ada", Fields: map[string]any{"sessions": []any{3, "x"}}}
	if problems := reg.CheckModel(page, time.UTC); len(problems) != 0 {
		t.Errorf("a value is ignored: %v", problems)
	}
	if shared := reg.Shared("speaker").Fields; len(shared) != 1 || shared[0] != "sessions" {
		t.Errorf("a translation shares the pages that name its original: %v", shared)
	}
}

// What "of" names is checked: a type of the site, its field of references of pages that may be of the type; only a
// field of a page type has the other end, and it has nothing a field with a value has.
func TestAFieldReferringIsChecked(t *testing.T) {
	ptr := func(n float64) *float64 { return &n }
	yes := true
	talk := TypeDef{Fields: []FieldDef{
		{Name: "speakers", Type: "references", Only: "page", Types: []string{"speaker"}},
		{Name: "slides", Type: "references", Only: "media"},
		{Name: "note", Type: "text"},
	}}
	for name, tc := range map[string]struct {
		field FieldDef
		want  string
	}{
		"no of":           {FieldDef{Name: "x", Type: "referring"}, "of must name a type and its field"},
		"no field":        {FieldDef{Name: "x", Type: "referring", Of: "talk"}, "of must name a type and its field"},
		"unknown type":    {FieldDef{Name: "x", Type: "referring", Of: "lecture.speakers"}, `the type "lecture", which`},
		"unknown field":   {FieldDef{Name: "x", Type: "referring", Of: "talk.hosts"}, `which it does not have`},
		"a text":          {FieldDef{Name: "x", Type: "referring", Of: "talk.note"}, "no field of type references of"},
		"files":           {FieldDef{Name: "x", Type: "referring", Of: "talk.slides"}, "no field of type references of"},
		"another type":    {FieldDef{Name: "x", Type: "referring", Of: "talk.speakers"}, `may not be of the type "host"`},
		"required":        {FieldDef{Name: "x", Type: "referring", Of: "talk.speakers", Required: true}, "no value of"},
		"max":             {FieldDef{Name: "x", Type: "referring", Of: "talk.speakers", Max: ptr(2)}, "no value of"},
		"translated":      {FieldDef{Name: "x", Type: "referring", Of: "talk.speakers", Translate: &yes}, "no value"},
		"of on some text": {FieldDef{Name: "x", Type: "text", Of: "talk.speakers"}, "only a field of type referring"},
	} {
		typeName := "host"
		if name == "required" || name == "max" || name == "translated" {
			typeName = "speaker"
		}
		ext := &Source{Name: "extension conf", Types: map[string]TypeDef{"talk": talk,
			typeName: {Fields: []FieldDef{tc.field}}}}
		problems := strings.Join(append(ext.Problems(), NewRegistry(Core(), ext).Problems()...), "\n")
		if !strings.Contains(problems, tc.want) {
			t.Errorf("%s: want %q in %q", name, tc.want, problems)
		}
	}
	referring := FieldDef{Name: "sessions", Type: "referring", Of: "talk.speakers"}
	for name, ext := range map[string]*Source{
		"in an element": {Elements: map[string]TypeDef{"box": {Fields: []FieldDef{referring}}}},
		"in the meta":   {Types: map[string]TypeDef{"speaker": {Meta: []FieldDef{referring}}}},
		"of files":      {Files: MetaSection{Meta: []FieldDef{referring}}},
		"in a list": {Types: map[string]TypeDef{"speaker": {Fields: []FieldDef{
			{Name: "rows", Type: "list", Fields: []FieldDef{referring}},
		}}}},
	} {
		ext.Name = "extension conf"
		if problems := strings.Join(ext.Problems(), "\n"); !strings.Contains(problems, "referring") {
			t.Errorf("%s: %q", name, problems)
		}
	}
}
