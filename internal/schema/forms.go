package schema

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The conditions of the fields of a form page (the page type "form", see "Forms" in docs/SITES.md): a field of the form
// (an element form-input, form-choice, form-consent or form-file in the area "inputs") shows only while another field
// of the same form, an input or a choice, has a value that meets it. Its settings say so: when_field is the label of
// the other field, when_is how its value is compared (FormComparisons) and when_values the values, one per line. The
// live server leaves out a field that does not show (package visitor), the page hides it while the visitor fills the
// form in (render.FormField.Condition, visitor/web/form.js), and publishing names a condition that cannot work
// (FormConditionProblems); all find the field and compare by the same rules.

// FormComparisons are the ways a condition compares the value of the field it names (when_is): one of the values
// (the default; with none, anything filled in), none of them, filled in, empty, more or less than a number or a date.
var FormComparisons = []string{"one-of", "none-of", "filled", "empty", "more", "less"}

// FormCondition is when a field of a form shows: while the field at Field, by its position in the area, shows and its
// value meets Is with Values (see FormComparisons). Field is -1 for a field without a condition, or with one that
// names no field of the form, which always shows.
type FormCondition struct {
	Field  int
	Is     string
	Values []string
}

// formTargets are the elements whose label a condition can name: those that take a value of their own.
var formTargets = []string{"form-input", "form-choice"}

func formText(element map[string]any, name string) string {
	value, _ := element[name].(string)
	return strings.TrimSpace(value)
}

// formElements are the elements of the area "inputs" as mappings, nil for what is none.
func formElements(inputs any) []map[string]any {
	items, _ := inputs.([]any)
	elements := make([]map[string]any, len(items))
	for i, item := range items {
		elements[i], _ = item.(map[string]any)
	}
	return elements
}

// formTarget is the position of the field a condition names by its label: the first input or choice with it, the
// field itself left aside; -1 for none.
func formTarget(elements []map[string]any, own int, label string) int {
	for i, other := range elements {
		if i != own && other != nil && slices.Contains(formTargets, formText(other, "type")) &&
			formText(other, "label") == label {
			return i
		}
	}
	return -1
}

// FormConditions are the conditions of the elements of the area "inputs" of a form page, by their positions.
func FormConditions(inputs any) []FormCondition {
	elements := formElements(inputs)
	conditions := make([]FormCondition, len(elements))
	for i, element := range elements {
		conditions[i].Field = -1
		label := formText(element, "when_field")
		if element == nil || label == "" {
			continue
		}
		if target := formTarget(elements, i, label); target >= 0 {
			conditions[i] = FormCondition{
				Field:  target,
				Is:     cmp.Or(formText(element, "when_is"), "one-of"),
				Values: Lines(element["when_values"]),
			}
		}
	}
	return conditions
}

// Holds says whether the values of the field a condition names (none for an empty field: a text as typed, trimmed,
// the options chosen of a choice) meet it. Texts compare without regard to upper and lower case; more and less compare
// numbers, or dates written 2026-12-24, with the first of Values.
func (c FormCondition) Holds(values []string) bool {
	matches := func(value string) bool {
		return slices.ContainsFunc(c.Values, func(want string) bool { return strings.EqualFold(want, value) })
	}
	switch c.Is {
	case "filled":
		return len(values) > 0
	case "empty":
		return len(values) == 0
	case "none-of":
		return !slices.ContainsFunc(values, matches)
	case "more", "less":
		if len(c.Values) == 0 {
			return false
		}
		return slices.ContainsFunc(values, func(value string) bool {
			order, ok := compareFormValues(value, c.Values[0])
			return ok && (c.Is == "more" && order > 0 || c.Is == "less" && order < 0)
		})
	default: // one-of
		if len(c.Values) == 0 {
			return len(values) > 0
		}
		return slices.ContainsFunc(values, matches)
	}
}

var formDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// formNumber is a number as visitors and editors write it: 12, -3, 2.5 or 2,5.
func formNumber(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, ".") {
		text = strings.Replace(text, ",", ".", 1)
	}
	number, err := strconv.ParseFloat(text, 64)
	return number, err == nil
}

// compareFormValues orders a value against a bound: as numbers where both are, else as dates where both are; ok is
// false where they cannot be compared.
func compareFormValues(value, bound string) (order int, ok bool) {
	if x, isNumber := formNumber(value); isNumber {
		if y, boundIsNumber := formNumber(bound); boundIsNumber {
			switch {
			case x > y:
				return 1, true
			case x < y:
				return -1, true
			}
			return 0, true
		}
	}
	value, bound = strings.TrimSpace(value), strings.TrimSpace(bound)
	if formDate.MatchString(value) && formDate.MatchString(bound) {
		return strings.Compare(value, bound), true
	}
	return 0, false
}

// FormShown says which fields of a form show, by their conditions and the values of each field (values gives those of
// the field at a position): a field with a condition while the field it names shows and its values meet it. A chain
// of conditions that leads back to where it began never holds.
func FormShown(conditions []FormCondition, values func(int) []string) []bool {
	shown := make([]bool, len(conditions))
	const (
		open = iota
		deciding
		decided
	)
	state := make([]int, len(conditions))
	var decide func(i int) bool
	decide = func(i int) bool {
		switch state[i] {
		case decided:
			return shown[i]
		case deciding:
			return false
		}
		state[i] = deciding
		holds := true
		if condition := conditions[i]; condition.Field >= 0 && condition.Field < len(conditions) {
			holds = condition.Holds(values(condition.Field)) && decide(condition.Field)
		}
		shown[i], state[i] = holds, decided
		return holds
	}
	for i := range conditions {
		decide(i)
	}
	return shown
}

// FormConditionProblems are what keeps the conditions of the fields of a form from working, for the check of a page
// (where is the name of the area): a field it names that the form does not have (renamed, say), an option a choice
// does not offer, a bound of more or less that is no number or date, none of without values, and conditions that lead
// back to where they began.
func FormConditionProblems(inputs any, where string) []string {
	elements := formElements(inputs)
	conditions := FormConditions(inputs)
	var out []string
	for i, element := range elements {
		label := formText(element, "when_field")
		if element == nil || label == "" {
			continue
		}
		condition := conditions[i]
		problem := ""
		switch target := condition.Field; {
		case target < 0:
			problem = fmt.Sprintf("shows only by the field %q, which the form does not have", label)
		case condition.Is == "more" || condition.Is == "less":
			if len(condition.Values) == 0 || !comparable(condition.Values[0]) {
				problem = "more than and less than need a number or a date like 2026-12-24"
			}
		case condition.Is == "none-of" && len(condition.Values) == 0:
			problem = "none of needs the values it excludes"
		case condition.Is == "one-of" || condition.Is == "none-of":
			if formText(elements[target], "type") == "form-choice" {
				options := Lines(elements[target]["options"])
				for _, value := range condition.Values {
					if !slices.ContainsFunc(options, func(o string) bool { return strings.EqualFold(o, value) }) {
						problem = fmt.Sprintf("%q has no option %q", label, value)
						break
					}
				}
			}
		}
		if problem == "" && leadsBack(conditions, i) {
			problem = "its condition leads back to itself"
		}
		if problem != "" {
			out = append(out, fmt.Sprintf("%s[%d]: %s", where, i, problem))
		}
	}
	return out
}

// FormConfirmProblems are what keeps a form that asks the address of an entry to confirm it (the field confirm of the
// page, fields) from working, for the check of the page: it has no field for an e-mail address in the area where (the
// link that confirms an entry goes to the first one). An area without fields of a form has none.
func FormConfirmProblems(fields map[string]any, where string) []string {
	if fields["confirm"] != true {
		return nil
	}
	hasFields := false
	for _, element := range formElements(fields[where]) {
		switch formText(element, "type") {
		case "form-input":
			if formText(element, "kind") == "email" {
				return nil
			}
			hasFields = true
		case "form-choice", "form-consent", "form-file":
			hasFields = true
		}
	}
	if !hasFields {
		return nil
	}
	return []string{where + ": the address of an entry is to be confirmed, but the form has no field for an e-mail " +
		"address, where the link goes"}
}

// A field of a form for files (an element form-file): its setting accept names the kinds of files it takes (a key of
// FormFileKinds, by default the first), max_size the most megabytes a file may have (1 to FormFileLargest, by default
// 5), multiple whether it takes several (at most FormFileMost). The live server checks the files by these (package
// visitor), and the page names them below the field (render.FormField).

// FormFileKinds are the kinds of files a field takes, each with the endings of the names of its files: documents of an
// office, images, or both. What runs (programs, scripts, pages) is never among them.
var FormFileKinds = map[string][]string{
	"documents-images": slices.Concat(formDocuments, formImages),
	"documents":        formDocuments,
	"pdf":              {".pdf"},
	"images":           formImages,
}

var (
	formDocuments = []string{".pdf", ".doc", ".docx", ".odt", ".rtf", ".txt"}
	formImages    = []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic"}
)

// The most files a field takes, and the most megabytes a file may have.
const (
	FormFileMost    = 5
	FormFileLargest = 10
	formFileSize    = 5
)

// FormFile is what a field for files takes.
type FormFile struct {
	Kind     string   // a key of FormFileKinds
	Endings  []string // of the names of the files
	MaxBytes int64    // a file
	Most     int      // files
}

// FormFileOf is what the element of a field for files takes, by its settings.
func FormFileOf(element map[string]any) FormFile {
	kind := formText(element, "accept")
	if _, ok := FormFileKinds[kind]; !ok {
		kind = "documents-images"
	}
	size := float64(formFileSize)
	switch given := element["max_size"].(type) {
	case int:
		size = float64(given)
	case float64:
		size = given
	}
	size = min(max(size, 1), FormFileLargest)
	most := 1
	if element["multiple"] == true {
		most = FormFileMost
	}
	return FormFile{Kind: kind, Endings: FormFileKinds[kind], MaxBytes: int64(size * (1 << 20)), Most: most}
}

// Megabytes is the most a file may have, in megabytes, as a page names it (5, 2.5).
func (f FormFile) Megabytes() string {
	return strconv.FormatFloat(float64(f.MaxBytes)/(1<<20), 'f', -1, 64)
}

// comparable says whether a bound of more or less is a number or a date.
func comparable(bound string) bool {
	_, isNumber := formNumber(bound)
	return isNumber || formDate.MatchString(strings.TrimSpace(bound))
}

// leadsBack says whether the chain of conditions from the field at start comes back to it.
func leadsBack(conditions []FormCondition, start int) bool {
	at := conditions[start].Field
	for steps := 0; at >= 0 && at < len(conditions) && steps <= len(conditions); steps++ {
		if at == start {
			return true
		}
		at = conditions[at].Field
	}
	return false
}
