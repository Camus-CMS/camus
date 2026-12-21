package admin

import (
	"errors"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/yamlmerge"
)

// Merging two versions of a page, or of the metadata of a file, that were changed apart from the same one (package
// yamlmerge): a conflict of a workspace (workspace_merge.go), a draft over what was saved since it began
// (drafts_merge.go). The proposal names what comes from the other version, the texts put together line by line, and
// the fields both changed, for a choice each (or one per passage of a text both changed in different lines); the
// merge is written in the formatting of our version where it can.

var (
	// errNotMergeable: the two versions cannot be merged field by field.
	errNotMergeable = errors.New("only a page or metadata that both versions have can be merged field by field")
	// errMergeChoices: a field, or a passage of a text, both sides changed has no choice.
	errMergeChoices = errors.New("choose a version for every field, and every passage of a text, that both changed")
)

// mergeVersions merges ours and theirs, both changed apart from base (nil where it is not known), by the choices.
func mergeVersions(base, ours, theirs []byte, choices map[string]yamlmerge.Choice) (yamlmerge.Result, error) {
	if ours == nil || theirs == nil {
		return yamlmerge.Result{}, errNotMergeable
	}
	oursDoc, err := yamlmerge.Parse(ours)
	if err != nil {
		return yamlmerge.Result{}, errNotMergeable
	}
	theirsDoc, err := yamlmerge.Parse(theirs)
	if err != nil {
		return yamlmerge.Result{}, errNotMergeable
	}
	var baseDoc yaml.MapSlice
	if base != nil {
		baseDoc, _ = yamlmerge.Parse(base) // what cannot be read counts as not known
	}
	return yamlmerge.Merge(baseDoc, oursDoc, theirsDoc, choices), nil
}

// decided refuses a merge whose choices leave a conflict open (errMergeChoices).
func decided(result yamlmerge.Result, choices map[string]yamlmerge.Choice) error {
	for _, conflict := range result.Conflicts {
		if !conflict.Decided(choices) {
			return errMergeChoices
		}
	}
	return nil
}

// mergedText writes the merge in the formatting of ours where it can, else as a whole (as saving from the form does
// then).
func mergedText(ours []byte, result yamlmerge.Result) ([]byte, error) {
	if text, err := keepFormatting(string(ours), result.Merged); err == nil {
		return []byte(text), nil
	}
	return marshalYAML(result.Merged)
}

// mergeSide is a field as one side has it, for the UI: a text as it is, any other value as YAML.
type mergeSide struct {
	Exists bool   `json:"exists"`
	Text   string `json:"text,omitempty"`
}

func sideOf(value yamlmerge.Value) mergeSide {
	if !value.Exists {
		return mergeSide{}
	}
	if text, ok := value.Data.(string); ok {
		return mergeSide{Exists: true, Text: text}
	}
	written, err := marshalYAML(value.Data)
	if err != nil {
		return mergeSide{Exists: true}
	}
	return mergeSide{Exists: true, Text: strings.TrimSpace(string(written))}
}

// mergeField is a field of a merge: its path (see yamlmerge.Conflict) and a name for people.
type mergeField struct {
	Path  string `json:"path"`
	Field string `json:"field"`
}

// mergeFieldName names the field at a path for people: its keys after "fields", an entry of a list by its id or its
// place.
func mergeFieldName(path string) string {
	segments := yamlmerge.Segments(path)
	if len(segments) > 1 && segments[0] == "fields" {
		segments = segments[1:]
	}
	for k, segment := range segments {
		if id, ok := strings.CutPrefix(segment, "id="); ok {
			segments[k] = id
		} else if index, err := strconv.Atoi(segment); err == nil {
			segments[k] = "#" + strconv.Itoa(index+1)
		}
	}
	return strings.Join(segments, " › ")
}

// mergeFields names the fields at paths.
func mergeFields(paths []string) []mergeField {
	out := make([]mergeField, 0, len(paths))
	for _, p := range paths {
		out = append(out, mergeField{Path: p, Field: mergeFieldName(p)})
	}
	return out
}

// mergePassage is a passage of a text both changed: lines that merge (text), or lines both changed in different ways,
// with the key of their choice and the lines of each side.
type mergePassage struct {
	Text   string `json:"text,omitempty"`
	Key    string `json:"key,omitempty"`
	Base   string `json:"base,omitempty"`
	Ours   string `json:"ours,omitempty"`
	Theirs string `json:"theirs,omitempty"`
}

// mergeConflict is a field both changed in different ways, with what it was before and the two versions now; a text
// of more than one line in its passages.
type mergeConflict struct {
	mergeField
	Base     mergeSide      `json:"base"`
	Ours     mergeSide      `json:"ours"`
	Theirs   mergeSide      `json:"theirs"`
	Passages []mergePassage `json:"passages,omitempty"`
}

// proposalOf describes a merge for the UI: "conflicts", what is "taken" from the other version, and the texts
// "combined" line by line.
func proposalOf(result yamlmerge.Result) map[string]any {
	conflicts := make([]mergeConflict, 0, len(result.Conflicts))
	for _, conflict := range result.Conflicts {
		item := mergeConflict{
			mergeField: mergeField{Path: conflict.Path, Field: mergeFieldName(conflict.Path)},
			Base:       sideOf(conflict.Base), Ours: sideOf(conflict.Ours), Theirs: sideOf(conflict.Theirs),
		}
		number := 0
		for _, cut := range conflict.Passages {
			if !cut.Conflict {
				item.Passages = append(item.Passages, mergePassage{Text: cut.Text})
				continue
			}
			number++
			item.Passages = append(item.Passages, mergePassage{
				Key: yamlmerge.PassagePath(conflict.Path, number), Base: cut.Base, Ours: cut.Ours, Theirs: cut.Theirs,
			})
		}
		conflicts = append(conflicts, item)
	}
	return map[string]any{
		"conflicts": conflicts, "taken": mergeFields(result.Taken), "combined": mergeFields(result.Combined),
	}
}
