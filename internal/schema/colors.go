package schema

// The colors of a choice: a field "select" may say which color each of its options stands for (FieldDef.Colors), where
// the option chosen is the color a theme gives the page, so that the editorial UI shows the page, and the folder whose
// page it is, in that color. How a source writes them is checked with the fields (colorsProblems); PageColor reads the
// color of a page.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// hexColorRe is a color as the editorial UI takes it: #rgb or #rrggbb.
var hexColorRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// colorsProblems checks the colors of the options of a field: a choice of one option has them, each for one of its
// options, each a color the UI can set (#rgb or #rrggbb, nothing it could read as more).
func colorsProblems(where string, field FieldDef) []string {
	if len(field.Colors) == 0 {
		return nil
	}
	if field.Type != "select" || field.Multiple {
		return []string{where + ": only a field of type select of one option has colors"}
	}
	var out []string
	for _, option := range slices.Sorted(maps.Keys(field.Colors)) {
		switch color := field.Colors[option]; {
		case !slices.Contains(field.Options, option):
			out = append(out, fmt.Sprintf("%s: colors names %q, which is not one of its options", where, option))
		case !hexColorRe.MatchString(color):
			out = append(out, fmt.Sprintf("%s: the color of %q is to be #rgb or #rrggbb, got %q", where, option, color))
		}
	}
	return out
}

// PageColor is the color of a page of the type with the fields: that of the option chosen in the first of its fields
// whose options have colors, of its default where the page chose none; "" where the type has no such field, or the
// option no color.
func (td TypeDef) PageColor(fields map[string]any) string {
	for _, field := range td.Fields {
		if len(field.Colors) == 0 {
			continue
		}
		value := fields[field.Name]
		if value == nil || value == "" {
			value = field.Default
		}
		if value == nil {
			return ""
		}
		return field.Colors[fmt.Sprint(value)]
	}
	return ""
}
