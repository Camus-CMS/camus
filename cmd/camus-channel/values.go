package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

// asJSON is a value as JSON; null for none.
func asJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}

// slugOf is a name of small letters, digits and "-" made of the value, of at most most characters: a longer one is cut,
// and ends in the first characters of the hash of the whole name, so that two long names stay two.
func slugOf(most int, value any) string {
	var out strings.Builder
	dash := false
	for _, char := range strings.ToLower(asText(value)) {
		switch {
		case char >= 'a' && char <= 'z' || char >= '0' && char <= '9':
			if dash && out.Len() > 0 {
				out.WriteByte('-')
			}
			out.WriteRune(char)
			dash = false
		default:
			if umlaut, ok := umlauts[char]; ok {
				if dash && out.Len() > 0 {
					out.WriteByte('-')
				}
				out.WriteString(umlaut)
				dash = false
				continue
			}
			dash = true
		}
	}
	slug := out.String()
	if most <= 0 || len(slug) <= most {
		return slug
	}
	sum := sha256.Sum256([]byte(slug))
	hash := hex.EncodeToString(sum[:])[:6]
	if most <= len(hash)+1 {
		return hash[:most]
	}
	return strings.TrimRight(slug[:most-len(hash)-1], "-") + "-" + hash
}

// umlauts are letters a slug writes in the letters of ASCII.
var umlauts = map[rune]string{
	'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss", 'à': "a", 'á': "a", 'â': "a", 'å': "a", 'ç': "c", 'è': "e",
	'é': "e", 'ê': "e", 'ë': "e", 'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ñ': "n", 'ò': "o", 'ó': "o", 'ô': "o",
	'ø': "o", 'ù': "u", 'ú': "u", 'û': "u", 'ý': "y", 'ÿ': "y", 'æ': "ae", 'œ': "oe",
}

// valuePath is the value at a path of keys ("a.b") in a value of JSON; nil where there is none.
func valuePath(value any, keys string) any {
	for key := range strings.SplitSeq(keys, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}
	return value
}

// pluck is the value at the path of keys of each object of a list.
func pluck(keys string, list any) []any {
	items, _ := list.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, valuePath(item, keys))
	}
	return out
}

// where are the objects of a list whose value at the path of keys is want, compared as texts.
func where(keys string, want, list any) []any {
	items, _ := list.([]any)
	out := []any{}
	for _, item := range items {
		if asText(valuePath(item, keys)) == asText(want) {
			out = append(out, item)
		}
	}
	return out
}

// total is the sum of the numbers of a list, written as a number; "" where one of them is no number (null, as a
// quota without limit has it) or the list is empty.
func total(list any) string {
	items, _ := list.([]any)
	if len(items) == 0 {
		return ""
	}
	sum := 0.0
	for _, item := range items {
		switch number := item.(type) {
		case float64:
			sum += number
		case int:
			sum += float64(number)
		case string:
			parsed, err := strconv.ParseFloat(number, 64)
			if err != nil {
				return ""
			}
			sum += parsed
		default:
			return ""
		}
	}
	return strconv.FormatFloat(sum, 'f', -1, 64)
}

// anyOf says whether one of the values of a list is true: true, a number other than 0, a text other than "" and
// "false".
func anyOf(list any) bool {
	items, _ := list.([]any)
	for _, item := range items {
		switch value := item.(type) {
		case bool:
			if value {
				return true
			}
		case float64:
			if value != 0 {
				return true
			}
		case string:
			if value != "" && value != "false" {
				return true
			}
		case map[string]any, []any:
			return true
		}
	}
	return false
}
