package admin

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func plain(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("parse: %v\n%s", err, text)
	}
	return v
}

func TestOrderedRoundtripKeepsOrderAndUnknownFields(t *testing.T) {
	src := "type: article\ntitle: Hello\nextra: is kept\nmeta:\n  date: \"2026-10-01\"\n  tags: [b, a]\nfields:\n  zebra: 1\n  alpha: true\n  quote: |\n    Line one\n\n    Line two\n  link: ref:/x/y\n  number: 3.5\n  nested:\n    z: 1\n    a: [1, 2]\n  empty: null\n"
	v, err := parseOrdered(src)
	if err != nil {
		t.Fatal(err)
	}
	js, err := encodeJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	// The order of keys is preserved in the JSON (zebra before alpha, z before a).
	for _, pair := range [][2]string{{`"type"`, `"title"`}, {`"title"`, `"extra"`}, {`"extra"`, `"meta"`}, {`"zebra"`, `"alpha"`}, {`"z":1`, `"a":[`}} {
		if strings.Index(string(js), pair[0]) > strings.Index(string(js), pair[1]) || !strings.Contains(string(js), pair[0]) {
			t.Errorf("order %v not kept in %s", pair, js)
		}
	}
	back, err := decodeJSON(js)
	if err != nil {
		t.Fatal(err)
	}
	out, err := marshalYAML(back)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plain(t, src), plain(t, string(out))) {
		t.Errorf("YAML → JSON → YAML must keep the data:\n%s\n--- vs ---\n%s", src, out)
	}
	if strings.Index(string(out), "zebra") > strings.Index(string(out), "alpha") || !strings.Contains(string(out), "extra") {
		t.Errorf("key order and unknown fields must survive in the YAML too:\n%s", out)
	}
}

// Every model that ships with Camus survives the conversion without losing data.
func TestEveryShippedModelSurvivesTheRoundtrip(t *testing.T) {
	count := 0
	err := filepath.WalkDir("../../content", func(filePath string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(filePath, ".yaml") {
			return err
		}
		data, _ := os.ReadFile(filePath)
		v, err := parseOrdered(string(data))
		if err != nil {
			t.Errorf("%s: %v", filePath, err)
			return nil
		}
		js, err := encodeJSON(v)
		if err != nil {
			t.Errorf("%s: %v", filePath, err)
			return nil
		}
		back, err := decodeJSON(js)
		if err != nil {
			t.Errorf("%s: %v", filePath, err)
			return nil
		}
		out, err := marshalYAML(back)
		if err != nil {
			t.Errorf("%s: %v", filePath, err)
			return nil
		}
		if !reflect.DeepEqual(plain(t, string(data)), plain(t, string(out))) {
			t.Errorf("%s changed its meaning through YAML→JSON→YAML:\n%s", filePath, out)
		}
		count++
		return nil
	})
	if err != nil || count < 15 {
		t.Fatalf("expected the demo models to be found (%d): %v", count, err)
	}
}

func TestDecodeJSONTypesAndErrors(t *testing.T) {
	decoded, err := decodeJSON([]byte(`{"a":1,"b":1.5,"c":"x","d":[true,null,{"e":2}],"big":12345678901234}`))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := marshalYAML(decoded)
	got := plain(t, string(out)).(map[string]any)
	if got["a"] != uint64(1) || got["b"] != 1.5 || got["c"] != "x" || got["big"] != uint64(12345678901234) {
		t.Errorf("numbers must stay numbers (and integers integers): %v", got)
	}
	for _, bad := range []string{`{"a":`, `{"a":1} extra`, ``, `[1,`} {
		if _, err := decodeJSON([]byte(bad)); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	// Strings that look like other types stay strings.
	decoded, _ = decodeJSON([]byte(`{"s":["true","123","2026-10-01","null","~","yes"]}`))
	out, _ = marshalYAML(decoded)
	if !reflect.DeepEqual(plain(t, string(out)).(map[string]any)["s"], []any{"true", "123", "2026-10-01", "null", "~", "yes"}) {
		t.Errorf("look-alike strings must stay strings:\n%s", out)
	}
}

// Time values are always quoted when rewritten (text stays text, with no ambiguity as a timestamp).
func TestMarshalQuotesTimes(t *testing.T) {
	src := "fields:\n  start: \"2026-11-08T19:30\"\n  end: \"2026-11-08 21:00:00+01:00\"\n  day: \"2026-11-08\"\n  list: [\"2026-01-02\", plain]\n  note: no date 2026-11-08\n"
	v, err := parseOrdered(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := marshalYAML(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`start: "2026-11-08T19:30"`, `end: "2026-11-08 21:00:00+01:00"`, `day: "2026-11-08"`, `"2026-01-02"`, `note: no date 2026-11-08`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if !reflect.DeepEqual(plain(t, src), plain(t, string(out))) {
		t.Errorf("quoting must not change the data:\n%s", out)
	}
}

// Only real comments count: a Markdown heading in a block scalar or a "#" in a string is text.
func TestHasComments(t *testing.T) {
	for src, want := range map[string]bool{
		"title: Start\n":                                          false,
		"# a comment\ntitle: Start\n":                             true,
		"title: Start # trailing\n":                               true,
		"fields:\n  body: |\n    # Heading\n\n    Text\n":         false,
		"fields:\n  body: >-\n    ## Heading\n    Text\n":         false,
		"fields:\n  body: |\n    # Heading\n  # a comment\n":      true,
		"title: \"C # sharp\"\nnote: 'a # b'\nlang: C#\n":         false,
		"tags: [a, b] # list\n":                                   true,
		"fields:\n  body: |\n    # Heading\n\n  more: x # real\n": true,
	} {
		if got := hasComments(src); got != want {
			t.Errorf("hasComments(%q) = %v, want %v", src, got, want)
		}
	}
}
