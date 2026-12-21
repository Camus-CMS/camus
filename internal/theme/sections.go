package theme

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Template functions for texts that are more than running text: the headings of a text as the contents of a page, the
// rows of a table and the lines of a list written as text.

// anchored TEXT: the blocks of running text (see blocks), with an anchor for every heading that has none of its own,
// made from its text as the editor makes the name of an anchor ("Über uns" → "ueber-uns"), and a number added where
// a name is taken already in the text ("beispiel-2"). A theme that lists the headings of a page as its contents, or
// links to every heading, renders the text with it instead of blocks; the anchors of the text itself (those a link
// can name, see Anchors) stay those written into it. Such an anchor is marked (Auto), and the element that gets it says
// so with the attribute data-camus-auto-id, which keeps the editor from writing it into the text.
func anchored(value any) []Block {
	out := blocks(value)
	taken := map[string]bool{}
	for _, b := range out {
		if b.ID != "" {
			taken[b.ID] = true
		}
	}
	for i, block := range out {
		if block.ID != "" || block.Kind != "h2" && block.Kind != "h3" {
			continue
		}
		base := anchorName(PlainText(block.Text))
		name := base
		for n := 2; taken[name]; n++ {
			name = base + "-" + strconv.Itoa(n)
		}
		taken[name] = true
		out[i].ID, out[i].Auto = name, true
	}
	return out
}

// foldAccents takes the accents off letters ("é" → "e"); the umlauts of German are spelled out before (see anchorName).
// A transformer of its own for every text: one keeps state, and pages are rendered side by side.
func foldAccents() transform.Transformer {
	return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

// anchorName is the name of an anchor for a text, by the rule of the editor (js/markup.js): small letters, the umlauts
// and ß spelled out, accents dropped, everything else a "-" between the words, at most 40 characters; "anchor" for a
// text without a letter or digit.
func anchorName(text string) string {
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	text = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(text)
	if folded, _, err := transform.String(foldAccents(), text); err == nil {
		text = folded
	}
	var words strings.Builder
	dash := false
	for _, r := range text {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && words.Len() > 0 {
				words.WriteByte('-')
			}
			words.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	name := words.String()
	if len(name) > 40 {
		name = strings.TrimRight(name[:40], "-")
	}
	if name == "" {
		return "anchor"
	}
	return name
}

// lines TEXT: the lines of a text, each trimmed, without the blank ones: the steps of a list written one per line, say.
func lines(value any) []string {
	s, _ := value.(string)
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
