package schema

// The layout of the form of a type, and the rules a text keeps beyond its kind: groups of fields shown as tabs
// (TypeDef.Groups, FieldDef.Group), how wide a field is beside the others (FieldDef.Width), fields that show only while
// others have certain values (FieldDef.When, Condition), what an empty input shows (FieldDef.Placeholder), and the
// length and the form of a text (FieldDef.MinLength, MaxLength, Pattern). The source checks how each is written
// (layoutProblems), the Registry what they name once the sources are merged (Registry.layoutProblems), and a page is
// checked by them where its fields are (checkText, Shown).

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
)

// GroupDef is a group of the fields of a type, a tab of its form (see TypeDef.Groups): Name is what its fields name
// (FieldDef.Group), Label the name of the tab, Help a text above its fields.
type GroupDef struct {
	Name  string `yaml:"name"  json:"name"`
	Label string `yaml:"label" json:"label,omitempty"`
	Help  string `yaml:"help"  json:"help,omitempty"`
}

// Values are values of a condition (see Condition), each as text: a choice as its value, a yes or no as true or
// false, a number as it is written. In YAML and JSON one value, or a list of them.
type Values []string

// UnmarshalYAML reads one value or a list of them.
func (v *Values) UnmarshalYAML(data []byte) error {
	var value any
	if err := yaml.Unmarshal(data, &value); err != nil {
		return err
	}
	read, err := valuesOf(value)
	*v = read
	return err
}

// UnmarshalJSON reads one value or a list of them.
func (v *Values) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	read, err := valuesOf(value)
	*v = read
	return err
}

// valuesOf reads Values from what YAML or JSON gave: a value, or a list of values, none of them a list or a map.
func valuesOf(value any) (Values, error) {
	list, isList := value.([]any)
	if !isList {
		list = []any{value}
	}
	out := Values{}
	for _, item := range list {
		switch item.(type) {
		case []any, map[string]any, yaml.MapSlice:
			return nil, errors.New("a condition names a value or a list of values")
		}
		out = append(out, valueText(item))
	}
	return out, nil
}

// valueText is a value of a field as a condition compares it: nothing as "", a yes or no as true or false, a number
// as it is written without a needless point (3, not 3.0), a text as it is.
func valueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	}
	if number, ok := numberOf(value); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

// Condition is what a field named by a condition (FieldDef.When) is to have for the field to show: one of the values
// Is, none of the values Not, a number more than More and less than Less; what is set must all hold. In YAML a value or
// a list of them is Is ({kind: [concert, reading]}); a mapping says is, not, more and less ({kind: {not: concert}},
// {seats: {more: 0, less: 10}}). Not "" is filled in, Is "" empty.
type Condition struct {
	Is   Values `yaml:"is,omitempty"   json:"is,omitempty"`
	Not  Values `yaml:"not,omitempty"  json:"not,omitempty"`
	More string `yaml:"more,omitempty" json:"more,omitempty"`
	Less string `yaml:"less,omitempty" json:"less,omitempty"`
}

// UnmarshalYAML reads a value, a list of them, or a mapping of is, not, more and less.
func (c *Condition) UnmarshalYAML(data []byte) error {
	var value any
	if err := yaml.Unmarshal(data, &value); err != nil {
		return err
	}
	read, err := conditionOf(value)
	*c = read
	return err
}

// UnmarshalJSON reads a value, a list of them, or an object of is, not, more and less, as the editorial UI sends it.
func (c *Condition) UnmarshalJSON(data []byte) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	read, err := conditionOf(value)
	*c = read
	return err
}

// conditionOf reads a Condition from what YAML or JSON gave.
func conditionOf(value any) (Condition, error) {
	rules, isMap := value.(map[string]any)
	if !isMap {
		is, err := valuesOf(value)
		return Condition{Is: is}, err
	}
	var condition Condition
	for _, key := range sortedKeys(rules) {
		var err error
		switch key {
		case "is":
			condition.Is, err = valuesOf(rules[key])
		case "not":
			condition.Not, err = valuesOf(rules[key])
		case "more", "less":
			var bound Values
			if bound, err = valuesOf(rules[key]); err == nil && len(bound) != 1 {
				err = fmt.Errorf("%s names one number", key)
			}
			if err == nil && key == "more" {
				condition.More = strings.TrimSpace(bound[0])
			} else if err == nil {
				condition.Less = strings.TrimSpace(bound[0])
			}
		default:
			err = fmt.Errorf("a condition says is, not, more or less, not %q", key)
		}
		if err != nil {
			return condition, err
		}
	}
	return condition, nil
}

// YAML is the condition as types.yaml writes it: Is alone as a value or a list, else a mapping of what is set. Each
// value is text, so that it reads back as it was written; a bound of more or less is a number.
func (c Condition) YAML() any {
	plain := func(values Values) any {
		if len(values) == 1 {
			return values[0]
		}
		return []string(values)
	}
	if len(c.Not) == 0 && c.More == "" && c.Less == "" {
		return plain(c.Is)
	}
	out := yaml.MapSlice{}
	add := func(key string, value any, set bool) {
		if set {
			out = append(out, yaml.MapItem{Key: key, Value: value})
		}
	}
	add("is", plain(c.Is), len(c.Is) > 0)
	add("not", plain(c.Not), len(c.Not) > 0)
	bound := func(text string) any {
		number, ok := numberOf(text)
		switch {
		case !ok:
			return text
		case number == math.Trunc(number) && math.Abs(number) < 1e15:
			return int64(number) // 10, not 10.0
		}
		return number
	}
	add("more", bound(c.More), c.More != "")
	add("less", bound(c.Less), c.Less != "")
	return out
}

// Empty says whether the condition names nothing a field is to have.
func (c Condition) Empty() bool {
	return len(c.Is) == 0 && len(c.Not) == 0 && c.More == "" && c.Less == ""
}

// onlyFilled says whether the condition asks no more than whether the field is filled in ({not: ""}) or empty (""),
// which a field of any kind answers.
func (c Condition) onlyFilled() bool {
	someValue := func(value string) bool { return value != "" }
	return c.More == "" && c.Less == "" && !slices.ContainsFunc(slices.Concat(c.Is, c.Not), someValue)
}

// Holds says whether the value of a field meets the condition. A field without a value counts as "" and as false, so
// that a condition on a yes or no that was never ticked holds for false, and is neither more nor less than anything.
// A choice of several (FieldDef.Multiple) has one of the values when one of the options chosen is among them, and none
// when none is.
func (c Condition) Holds(value any) bool {
	if isEmpty(value) {
		nothing := func(values Values) bool { return slices.Contains(values, "") || slices.Contains(values, "false") }
		return (len(c.Is) == 0 || nothing(c.Is)) && !nothing(c.Not) && c.More == "" && c.Less == ""
	}
	chosen, several := value.([]any)
	if !several {
		chosen = []any{value}
	}
	among := func(values Values) bool {
		return slices.ContainsFunc(chosen, func(item any) bool { return slices.Contains(values, valueText(item)) })
	}
	beyond := func(bound string, more bool) bool {
		limit, isNumber := numberOf(bound)
		return isNumber && slices.ContainsFunc(chosen, func(item any) bool {
			number, ok := numberOf(item)
			return ok && (more && number > limit || !more && number < limit)
		})
	}
	return (len(c.Is) == 0 || among(c.Is)) && !among(c.Not) && (c.More == "" || beyond(c.More, true)) &&
		(c.Less == "" || beyond(c.Less, false))
}

// Shown says whether a field shows with the values of the fields beside it (those of a page, or of an entry of a
// list): always without a condition, else when the value of each field the condition names meets what it names there
// (Condition.Holds). A field that does not show is not checked, the form hides its input, and Env.Fields leaves it
// out; its value stays.
func (f FieldDef) Shown(values map[string]any) bool {
	for name, condition := range f.When {
		if !condition.Holds(values[name]) {
			return false
		}
	}
	return true
}

// Widths are those a field can have beside the others in the form (FieldDef.Width), as parts of its width.
var Widths = []string{"1/1", "1/2", "1/3", "2/3", "1/4", "3/4"}

// Limits of what a field says of its text.
const (
	maxTextLength   = 100000
	maxPatternBytes = 500
)

// placeholderKinds are the kinds of field whose input shows a placeholder while it is empty.
var placeholderKinds = map[string]bool{
	"text": true, "textarea": true, "url": true, "number": true, "email": true, "phone": true,
}

// lengthKinds are the kinds of field that can ask for a length of their text; only a line of text has a pattern.
var lengthKinds = map[string]bool{"text": true, "textarea": true}

// layoutProblems checks how a field writes its layout and the rules of its text: a width the form knows, a
// placeholder, lengths and a pattern only for the kinds that have them, and conditions that name other fields by a
// valid name with at least one value, and the tabs of the entries of a list. Whether the group and the fields named
// are there is for the Registry to say, once the fields a source adds to the types of others are in.
func layoutProblems(where string, field FieldDef) []string {
	var out []string
	if field.Width != "" && !slices.Contains(Widths, field.Width) {
		out = append(out, fmt.Sprintf("%s: width must be one of %s, got %q", where, strings.Join(Widths, ", "),
			field.Width))
	}
	if len(field.Groups) > 0 && field.Type != "list" {
		out = append(out, where+": only a field of type list has groups (the tabs of the form of an entry)")
	}
	out = append(out, groupListProblems(where, field.Groups)...)
	if field.Placeholder != "" && !placeholderKinds[field.Type] {
		out = append(out, where+": only a field of type text, textarea, url, email, phone or number has a placeholder")
	}
	out = append(out, textRuleProblems(where, field)...)
	for _, name := range sortedKeys(field.When) {
		condition := field.When[name]
		more, moreOK := numberOf(condition.More)
		less, lessOK := numberOf(condition.Less)
		switch {
		case !fieldNameRe.MatchString(name):
			out = append(out, fmt.Sprintf("%s: when names an invalid field name %q", where, name))
		case name == field.Name:
			out = append(out, where+": when names the field itself")
		case condition.Empty():
			out = append(out, fmt.Sprintf("%s: when names no value of %q", where, name))
		case condition.More != "" && !moreOK, condition.Less != "" && !lessOK:
			out = append(out, fmt.Sprintf("%s: when compares %q with more and less, which need a number", where, name))
		case condition.More != "" && condition.Less != "" && more >= less:
			out = append(out, fmt.Sprintf("%s: when asks %q to be more than %s and less than %s, which never holds",
				where, name, condition.More, condition.Less))
		}
	}
	return out
}

// textRuleProblems checks the length and the pattern a field asks of its text.
func textRuleProblems(where string, field FieldDef) []string {
	var out []string
	if (field.MinLength != nil || field.MaxLength != nil) && !lengthKinds[field.Type] {
		out = append(out, where+": only a field of type text or textarea has min_length and max_length")
	}
	switch {
	case field.MinLength != nil && (*field.MinLength < 0 || *field.MinLength > maxTextLength),
		field.MaxLength != nil && (*field.MaxLength < 1 || *field.MaxLength > maxTextLength):
		out = append(out, fmt.Sprintf("%s: min_length and max_length are numbers of characters, at most %d", where,
			maxTextLength))
	case field.MinLength != nil && field.MaxLength != nil && *field.MinLength > *field.MaxLength:
		out = append(out, where+": min_length is more than max_length")
	}
	if field.Pattern == "" {
		return out
	}
	if field.Type != "text" {
		out = append(out, where+": only a field of type text has a pattern")
	} else if _, err := patternOf(field.Pattern); err != nil {
		out = append(out, fmt.Sprintf("%s: pattern: %v", where, err))
	}
	return out
}

// patternOf is the regular expression of a pattern, which the whole text is to match (as the attribute pattern of
// HTML has it). It is the syntax of Go (RE2), which the editor reads as JavaScript as well where it can.
func patternOf(pattern string) (*regexp.Regexp, error) {
	if len(pattern) > maxPatternBytes {
		return nil, fmt.Errorf("longer than %d characters", maxPatternBytes)
	}
	re, err := regexp.Compile(`^(?:` + pattern + `)$`)
	if err != nil {
		var problem *syntax.Error
		if errors.As(err, &problem) {
			return nil, fmt.Errorf("%s: %q", problem.Code, problem.Expr)
		}
		return nil, err
	}
	return re, nil
}

// checkText checks a text against the length and the pattern its field asks for: characters are counted without the
// spaces around the text.
func checkText(field FieldDef, text string) error {
	length := utf8.RuneCountInString(strings.TrimSpace(text))
	switch {
	case field.MinLength != nil && length < *field.MinLength:
		return fmt.Errorf("must have at least %d characters, has %d", *field.MinLength, length)
	case field.MaxLength != nil && length > *field.MaxLength:
		return fmt.Errorf("may have at most %d characters, has %d", *field.MaxLength, length)
	}
	if field.Pattern != "" {
		if re, err := patternOf(field.Pattern); err == nil && !re.MatchString(text) {
			return errors.New("does not have the form the field asks for")
		}
	}
	return nil
}

// groupsProblems checks the groups of a definition (kind "type" or "element", "type meta" or "element meta" for those
// of its metadata): only a type has them, each with a valid name of its own and a label.
func groupsProblems(kind, name string, groups []GroupDef) []string {
	if len(groups) == 0 {
		return nil
	}
	if !strings.HasPrefix(kind, "type") {
		return []string{fmt.Sprintf("%s %q: only a type has groups", kind, name)}
	}
	return groupListProblems(fmt.Sprintf("%s %q", kind, name), groups)
}

// groupListProblems checks a list of groups (where says whose): each with a valid name of its own and a label.
func groupListProblems(where string, groups []GroupDef) []string {
	var out []string
	seen := map[string]bool{}
	for _, group := range groups {
		at := fmt.Sprintf("%s group %q", where, group.Name)
		switch {
		case !fieldNameRe.MatchString(group.Name):
			out = append(out, fmt.Sprintf("%s: invalid group name %q", where, group.Name))
		case seen[group.Name]:
			out = append(out, at+": defined twice")
		case strings.TrimSpace(group.Label) == "":
			out = append(out, at+": a group needs a label")
		}
		seen[group.Name] = true
	}
	return out
}

// layoutProblems names what the layout of the merged definitions names that is not there: a group none of the groups
// beside the field defines (of the type, of its metadata, of the list the entry is in), a condition on a field that is
// not beside the field (among the fields of the page, of its metadata or of the entry of a list), on a list, an area
// of elements or the field itself, or on a value a choice does not offer; and a group of the metadata of a type with
// the name of one of the shared metadata.
func (r *Registry) layoutProblems() []string {
	var out []string
	var check func(where, whose string, fields, besides []FieldDef, groups []GroupDef)
	check = func(where, whose string, fields, besides []FieldDef, groups []GroupDef) {
		beside := map[string]FieldDef{}
		for _, field := range besides {
			beside[field.Name] = field
		}
		for _, field := range fields {
			at := fmt.Sprintf("%s: field %q", where, field.Name)
			inGroup := func(group GroupDef) bool { return group.Name == field.Group }
			if field.Group != "" && !slices.ContainsFunc(groups, inGroup) {
				out = append(out, fmt.Sprintf("%s: group %q is none of the groups of %s", at, field.Group, whose))
			}
			for _, name := range sortedKeys(field.When) {
				out = append(out, conditionProblems(at, name, field.When[name], beside, name == field.Name)...)
			}
			if field.HasFields() {
				check(fmt.Sprintf("%s: %s %q", where, field.Type, field.Name), "the "+field.Type, field.Fields,
					field.Fields, field.Groups)
			}
		}
	}
	// the metadata of a type is its own and the shared, which are checked once
	for _, name := range sortedKeys(r.types) {
		def := r.types[name]
		where := fmt.Sprintf("%s: type %q", def.Origin, name)
		check(where, "the type", def.Fields, def.Fields, def.Groups)
		check(where+" meta", "the metadata", def.Meta, r.Meta(name), r.MetaGroups(name))
		for _, group := range def.MetaGroups {
			if slices.ContainsFunc(r.metaGroups, func(shared GroupDef) bool { return shared.Name == group.Name }) {
				out = append(out, fmt.Sprintf("%s: meta group %q is a group of the shared metadata already", where,
					group.Name))
			}
		}
	}
	for _, name := range sortedKeys(r.elements) {
		def := r.elements[name]
		check(fmt.Sprintf("%s: element %q", def.Origin, name), "the element", def.Fields, def.Fields, def.Groups)
	}
	check("shared meta", "the metadata", r.meta, r.meta, r.metaGroups)
	return out
}

// conditionKinds are the kinds of field a condition can compare (a choice of several with each of its options, a range
// as a number); of a field of another kind, an image or the rule of a recurring event say, it asks only whether it is
// filled in or empty (Condition.onlyFilled).
var conditionKinds = map[string]bool{"text": true, "select": true, "boolean": true, "number": true, "range": true}

// conditionProblems names what a condition on the field name (at says where) names that is not there: no field of
// that name beside the field (the field itself is named by the check of its definition), a field of a kind a condition
// cannot name, more or less than on what is no number, or a value a choice does not offer.
func conditionProblems(at, name string, condition Condition, beside map[string]FieldDef, itself bool) []string {
	other, ok := beside[name]
	switch {
	case itself:
		return nil
	case !ok:
		return []string{fmt.Sprintf("%s: when names %q, which is no field beside it", at, name)}
	case !conditionKinds[other.Type] && !condition.onlyFilled():
		return []string{fmt.Sprintf("%s: when names %q, a field of type %s (a condition is on text, a choice, yes or "+
			"no, or a number; on another kind only whether it is filled in or empty)", at, name, other.Type)}
	case (condition.More != "" || condition.Less != "") && !numberKinds[other.Type]:
		return []string{fmt.Sprintf("%s: when compares %q, a field of type %s, with more or less (only a number is)",
			at, name, other.Type)}
	case other.Type != "select":
		return nil
	}
	var out []string
	for _, value := range slices.Concat(condition.Is, condition.Not) {
		if value != "" && !slices.Contains(other.Options, value) {
			out = append(out, fmt.Sprintf("%s: when names %q, which %q does not offer", at, value, name))
		}
	}
	return out
}
