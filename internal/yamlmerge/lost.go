package yamlmerge

import (
	"strings"

	"github.com/goccy/go-yaml"
)

// Lost lists what of the changes theirs made apart from base the version final does not keep, as paths (see
// Conflict.Path): the values final holds otherwise than theirs where they changed them, and the texts of more than one
// line in which final lacks lines they wrote or still has lines they removed. It tells what a version saved over
// theirs, or merged with it, loses of their work. Without a base (nil), every value theirs holds otherwise than final
// counts.
func Lost(base, theirs, final yaml.MapSlice) []string {
	baseValue := Value{}
	if base != nil {
		baseValue = Of(base)
	}
	var out []string
	lost(&out, newSameness(), "", baseValue, Of(theirs), Of(final))
	return out
}

// lost adds the path of a value theirs changed from base that final does not keep, part by part where theirs and final
// are mappings or lists that merge part by part (as deep as Merge goes, see maxMergeDepth).
func lost(out *[]string, values *sameness, path string, base, theirs, final Value) {
	if values.same(base, theirs) || values.same(theirs, final) {
		return // they did not change it, or final keeps their change
	}
	if theirs.Exists && final.Exists && depthOf(path) < maxMergeDepth {
		if parts, ok := pair(theirs.Data, final.Data); ok { // in the order of final
			childOf := children(base)
			for _, part := range parts {
				lost(out, values, path+"/"+part.segment, childOf(part.segment), part.before, part.after)
			}
			return
		}
		if kept, ok := linesKept(base, theirs, final); ok && kept {
			return
		}
	}
	*out = append(*out, path)
}

// unescape reads a key from a segment of a path (see escape).
func unescape(segment string) string { return unescaping.Replace(segment) }

var unescaping = strings.NewReplacer("~1", "/", "~0", "~")

// linesKept says, for texts of which one has more than one line (ok), whether final keeps the lines theirs changed
// from base: has every line they wrote, and none they removed.
func linesKept(base, theirs, final Value) (kept, ok bool) {
	baseText, okBase := base.Data.(string)
	theirsText, okTheirs := theirs.Data.(string)
	finalText, okFinal := final.Data.(string)
	if !base.Exists || !okBase || !okTheirs || !okFinal {
		return false, false
	}
	baseLines, theirsLines, finalLines := lines(baseText), lines(theirsText), lines(finalText)
	if len(baseLines) < 2 && len(theirsLines) < 2 && len(finalLines) < 2 {
		return false, false
	}
	fromBase, inFinal := matches(theirsLines, baseLines), matches(theirsLines, finalLines)
	for k := range theirsLines {
		if fromBase[k] < 0 && inFinal[k] < 0 {
			return false, true // a line they wrote
		}
	}
	stayed, stays := matches(baseLines, theirsLines), matches(baseLines, finalLines)
	for k := range baseLines {
		if stayed[k] < 0 && stays[k] >= 0 {
			return false, true // a line they removed
		}
	}
	return true, true
}
