package yamlmerge

import (
	"slices"
	"strconv"
	"strings"
)

// Both decides a passage of a text (see Passage): it keeps our lines, and theirs after them.
const Both Choice = "both"

// Passage is a part of a text of more than one line that both sides changed, as the merge cuts it line by line
// (diff3): lines both sides keep, or that only one of them changed, or that both changed in the same way, are merged
// into Text; lines both changed in different ways are a conflict, with the lines of each side (empty where it has
// none there).
type Passage struct {
	Text               string
	Conflict           bool
	Base, Ours, Theirs string
}

// PassagePath names the n-th passage in conflict (from 1) of the text at path, for its choice: a path below a text,
// which names no value.
func PassagePath(path string, n int) string { return path + "/#" + strconv.Itoa(n) }

// Decided says whether choices decide the conflict: a choice of its path, or, for a text with passages, one of each
// passage in conflict (Both, too).
func (c Conflict) Decided(choices map[string]Choice) bool {
	if whole := choices[c.Path]; whole == Ours || whole == Theirs {
		return true
	}
	number := 0
	for _, passage := range c.Passages {
		if passage.Conflict {
			number++
			if choice := choices[PassagePath(c.Path, number)]; choice != Ours && choice != Theirs && choice != Both {
				return false
			}
		}
	}
	return number > 0
}

// chosen is the value the choices give the conflict: of a text with passages, each passage as its choice says, or
// as the choice of the whole text says, else ours.
func (c Conflict) chosen(choices map[string]Choice) Value {
	if c.Passages == nil {
		if choices[c.Path] == Theirs {
			return c.Theirs
		}
		return c.Ours
	}
	var text strings.Builder
	number := 0
	for _, passage := range c.Passages {
		if !passage.Conflict {
			text.WriteString(passage.Text)
			continue
		}
		number++
		choice := choices[PassagePath(c.Path, number)]
		if choice == "" {
			choice = choices[c.Path]
		}
		switch choice {
		case Theirs:
			text.WriteString(passage.Theirs)
		case Both:
			text.WriteString(passage.Ours)
			if passage.Ours != "" && !strings.HasSuffix(passage.Ours, "\n") && passage.Theirs != "" {
				text.WriteString("\n")
			}
			text.WriteString(passage.Theirs)
		default:
			text.WriteString(passage.Ours)
		}
	}
	return Of(text.String())
}

// passages merges three versions of a text line by line, if they are texts of which one has more than one line.
func passages(base, ours, theirs Value) ([]Passage, bool) {
	baseText, okBase := base.Data.(string)
	oursText, okOurs := ours.Data.(string)
	theirsText, okTheirs := theirs.Data.(string)
	if !base.Exists || !ours.Exists || !theirs.Exists || !okBase || !okOurs || !okTheirs {
		return nil, false
	}
	baseLines, oursLines, theirsLines := lines(baseText), lines(oursText), lines(theirsText)
	if len(baseLines) < 2 && len(oursLines) < 2 && len(theirsLines) < 2 {
		return nil, false
	}
	return diff3(baseLines, oursLines, theirsLines), true
}

// lines cuts a text into its lines, each with the line break that ends it.
func lines(text string) []string {
	cut := strings.SplitAfter(text, "\n")
	if cut[len(cut)-1] == "" {
		cut = cut[:len(cut)-1]
	}
	return cut
}

// diff3 merges the lines of two versions changed apart from base: between the lines of the base both keep, a part
// that only one side changed is taken from it, and one both changed in different ways is a conflict.
func diff3(base, ours, theirs []string) []Passage {
	inOurs, inTheirs := matches(base, ours), matches(base, theirs)
	var out []Passage
	add := func(passage Passage) {
		if !passage.Conflict && passage.Text == "" {
			return
		}
		if last := len(out) - 1; !passage.Conflict && last >= 0 && !out[last].Conflict {
			out[last].Text += passage.Text
			return
		}
		out = append(out, passage)
	}
	atBase, atOurs, atTheirs := 0, 0, 0
	for {
		next := atBase
		for next < len(base) && (inOurs[next] < 0 || inTheirs[next] < 0) {
			next++
		}
		endOurs, endTheirs := len(ours), len(theirs)
		if next < len(base) {
			endOurs, endTheirs = inOurs[next], inTheirs[next]
		}
		add(part3(base[atBase:next], ours[atOurs:endOurs], theirs[atTheirs:endTheirs]))
		if next == len(base) {
			return out
		}
		add(Passage{Text: base[next]})
		atBase, atOurs, atTheirs = next+1, endOurs+1, endTheirs+1
	}
}

// part3 merges a part between lines both sides keep.
func part3(base, ours, theirs []string) Passage {
	switch {
	case slices.Equal(ours, base), slices.Equal(ours, theirs):
		return Passage{Text: strings.Join(theirs, "")}
	case slices.Equal(theirs, base):
		return Passage{Text: strings.Join(ours, "")}
	}
	return Passage{
		Conflict: true,
		Base:     strings.Join(base, ""), Ours: strings.Join(ours, ""), Theirs: strings.Join(theirs, ""),
	}
}

// maxCells limits the table matches compares lines of two texts with, apart from what they start and end with alike.
const maxCells = 1 << 20

// matches pairs the lines of from and to that a longest common subsequence of them keeps: the index in to of each line
// of from, or -1. Where what lies between their common start and end is too long to compare, it pairs none of it.
func matches(from, to []string) []int {
	matched := make([]int, len(from))
	for k := range matched {
		matched[k] = -1
	}
	start := 0
	for start < len(from) && start < len(to) && from[start] == to[start] {
		matched[start] = start
		start++
	}
	endFrom, endTo := len(from), len(to)
	for endFrom > start && endTo > start && from[endFrom-1] == to[endTo-1] {
		endFrom--
		endTo--
		matched[endFrom] = endTo
	}
	rows, cols := endFrom-start, endTo-start
	if rows == 0 || cols == 0 || rows*cols > maxCells {
		return matched
	}
	// longest[row*width+col] is the length of the longest common subsequence of from[start+row:endFrom] and
	// to[start+col:endTo]
	width := cols + 1
	longest := make([]int32, (rows+1)*width)
	for row := rows - 1; row >= 0; row-- {
		for col := cols - 1; col >= 0; col-- {
			if from[start+row] == to[start+col] {
				longest[row*width+col] = longest[(row+1)*width+col+1] + 1
			} else {
				longest[row*width+col] = max(longest[(row+1)*width+col], longest[row*width+col+1])
			}
		}
	}
	for row, col := 0, 0; row < rows && col < cols; {
		switch {
		case from[start+row] == to[start+col]:
			matched[start+row] = start + col
			row++
			col++
		case longest[(row+1)*width+col] >= longest[row*width+col+1]:
			row++
		default:
			col++
		}
	}
	return matched
}
