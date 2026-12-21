package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
)

// The editorial UI edits models in a form. So that no field is reordered or
// lost on the way, YAML and JSON go through an ordered intermediate
// representation (yaml.MapSlice, []any, scalars): the order of keys and
// unknown fields are kept. Comments in the YAML text are lost in the process.

// parseOrdered reads YAML into the ordered representation.
func parseOrdered(text string) (any, error) {
	var value any
	if err := yaml.UnmarshalWithOptions([]byte(text), &value, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	return value, nil
}

// hasComments says whether the YAML text holds comments, which writing the data anew would drop (a page saved from
// the form keeps them, see keepFormatting). It asks the lexer, so a "#" inside a block scalar (a Markdown heading) or a
// quoted string is not taken for one.
func hasComments(text string) bool {
	for _, tk := range lexer.Tokenize(text) {
		if tk.Type == token.CommentType {
			return true
		}
	}
	return false
}

// timeLike: dates and times ("2026-10-24", "2026-10-24T20:00", "2026-10-24 20:00:00+02:00").
var timeLike = regexp.MustCompile(`^\d{4}-\d{1,2}-\d{1,2}([T ]\d{1,2}:\d{2}.*)?$`)

// quotedString is written in double quotes.
type quotedString string

func (q quotedString) MarshalYAML() ([]byte, error) { return json.Marshal(string(q)) }

// quoteTimes wraps time values in quotes. The library reads them as text even without, but other tools (and YAML 1.1)
// turn them into timestamps, and a timestamp without a zone is ambiguous.
func quoteTimes(value any) any {
	switch value := value.(type) {
	case yaml.MapSlice:
		out := make(yaml.MapSlice, len(value))
		for i, it := range value {
			out[i] = yaml.MapItem{Key: it.Key, Value: quoteTimes(it.Value)}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, it := range value {
			out[i] = quoteTimes(it)
		}
		return out
	case string:
		if timeLike.MatchString(value) {
			return quotedString(value)
		}
	}
	return value
}

// marshalYAML writes the ordered representation as YAML.
func marshalYAML(value any) ([]byte, error) { return yaml.Marshal(quoteTimes(value)) }

// encodeJSON writes the ordered representation as JSON; objects keep their order
// (encoding/json would sort keys alphabetically).
func encodeJSON(value any) ([]byte, error) {
	var b bytes.Buffer
	if err := writeOrdered(&b, value); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeOrdered(buf *bytes.Buffer, value any) error {
	switch value := value.(type) {
	case yaml.MapSlice:
		buf.WriteByte('{')
		for i, it := range value {
			if i > 0 {
				buf.WriteByte(',')
			}
			k, _ := json.Marshal(fmt.Sprint(it.Key))
			buf.Write(k)
			buf.WriteByte(':')
			if err := writeOrdered(buf, it.Value); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	case []any:
		buf.WriteByte('[')
		for i, it := range value {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeOrdered(buf, it); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any: // e.g. from other sources: the order is not guaranteed here
		return writeOrdered(buf, toMapSlice(value))
	default:
		out, err := json.Marshal(value)
		if err != nil {
			return err
		}
		buf.Write(out)
	}
	return nil
}

func toMapSlice(object map[string]any) yaml.MapSlice {
	keys := make([]string, 0, len(object))
	for k := range object {
		keys = append(keys, k)
	}
	sortStrings(keys)
	ms := make(yaml.MapSlice, 0, len(keys))
	for _, k := range keys {
		ms = append(ms, yaml.MapItem{Key: k, Value: object[k]})
	}
	return ms
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// decodeJSON reads JSON into the ordered representation. Whole numbers stay whole numbers.
func decodeJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return value, nil
}

// decodeValue reads one JSON value from dec. Objects are kept as ordered lists of key/value pairs instead of Go maps
// (which would sort or scramble them), so that the order of keys in a page survives the round trip through the form
// editor.
func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok := tok.(type) {
	case json.Delim:
		if tok == '{' {
			return decodeObject(dec)
		}
		if tok == '[' {
			return decodeArray(dec)
		}
	case json.Number:
		if i, err := strconv.ParseInt(tok.String(), 10, 64); err == nil {
			return i, nil
		}
		return tok.Float64()
	}
	return tok, nil // string, bool, nil
}

// decodeObject reads the rest of an object (after "{") as ordered key/value pairs.
func decodeObject(dec *json.Decoder) (yaml.MapSlice, error) {
	ms := yaml.MapSlice{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		val, err := decodeValue(dec)
		if err != nil {
			return nil, err
		}
		ms = append(ms, yaml.MapItem{Key: kt.(string), Value: val})
	}
	if _, err := dec.Token(); err != nil { // '}'
		return nil, err
	}
	return ms, nil
}

// decodeArray reads the rest of an array (after "[").
func decodeArray(dec *json.Decoder) ([]any, error) {
	arr := []any{}
	for dec.More() {
		val, err := decodeValue(dec)
		if err != nil {
			return nil, err
		}
		arr = append(arr, val)
	}
	if _, err := dec.Token(); err != nil { // ']'
		return nil, err
	}
	return arr, nil
}
