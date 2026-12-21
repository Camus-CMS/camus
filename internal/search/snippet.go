package search

import (
	"strings"
)

// How long a passage is: about as many words as a search result shows in two or three lines.
const (
	snippetWords   = 28
	snippetContext = 6       // words before the first one found
	snippetScan    = 1 << 15 // words of a page looked through for the passage, at most
)

// mark returns text with the words whose terms are in matched marked.
func mark(text, lang string, matched map[string]bool) Marked {
	var out Marked
	last := 0
	words(text, func(word string, from, to int) {
		if matched[term(word, lang)] {
			out = appendPart(out, text[last:from], false)
			out = appendPart(out, text[from:to], true)
			last = to
		}
	})
	return appendPart(out, text[last:], false)
}

// appendPart adds a piece to a marked text, joining it to the one before when both are marked alike.
func appendPart(out Marked, text string, hit bool) Marked {
	if text == "" {
		return out
	}
	if n := len(out); n > 0 && out[n-1].Hit == hit {
		out[n-1].Text += text
		return out
	}
	return append(out, Part{Text: text, Hit: hit})
}

// span is a word of a text: where it stands, and whether it is one the search found (its term, else "").
type span struct {
	from, to int
	found    string
}

// snippet returns the passage of a document that holds the most of the words found, with them marked: of its running
// text, else of its description; the beginning of either where neither holds any.
func snippet(doc *Document, matched map[string]bool) Marked {
	for _, text := range []string{doc.Text, doc.Description} {
		if passage := passageOf(text, doc.Lang, matched); passage != nil {
			return passage
		}
	}
	if doc.Description != "" {
		return excerpt(doc.Description, nil, 0, false)
	}
	var spans []span
	words(doc.Text, func(_ string, from, to int) {
		if len(spans) <= snippetWords {
			spans = append(spans, span{from: from, to: to})
		}
	})
	return excerpt(doc.Text, spans, 0, false)
}

// passageOf returns the passage of text that holds the most of the words found (see snippet); nil where it holds none.
func passageOf(text, lang string, matched map[string]bool) Marked {
	var spans []span
	foundAny := false
	words(text, func(word string, from, to int) {
		if len(spans) >= snippetScan {
			return
		}
		s := span{from: from, to: to}
		if t := term(word, lang); matched[t] {
			s.found, foundAny = t, true
		}
		spans = append(spans, s)
	})
	if !foundAny {
		return nil
	}
	best, bestCount := 0, -1
	for i, s := range spans {
		if s.found == "" {
			continue
		}
		start := max(0, i-snippetContext)
		distinct := map[string]bool{}
		for _, other := range spans[start:min(start+snippetWords, len(spans))] {
			if other.found != "" {
				distinct[other.found] = true
			}
		}
		if len(distinct) > bestCount {
			best, bestCount = start, len(distinct)
		}
	}
	return excerpt(text, spans, best, true)
}

// excerpt returns the words of text from the one at start on, as many as a passage has, with "…" where text goes on
// before or after them; marking: mark the words found. Without spans it is text as a whole, shortened.
func excerpt(text string, spans []span, start int, marking bool) Marked {
	if spans == nil {
		words(text, func(_ string, from, to int) { spans = append(spans, span{from: from, to: to}) })
	}
	if len(spans) == 0 {
		return nil
	}
	end := min(start+snippetWords, len(spans))
	var out Marked
	if start > 0 {
		out = appendPart(out, "… ", false)
	}
	last := spans[start].from
	for _, s := range spans[start:end] {
		if marking && s.found != "" {
			out = appendPart(out, flat(text[last:s.from]), false)
			out = appendPart(out, text[s.from:s.to], true)
			last = s.to
		}
	}
	if end < len(spans) {
		out = appendPart(out, flat(text[last:spans[end-1].to]), false)
		return appendPart(out, " …", false)
	}
	return appendPart(out, strings.TrimRight(flat(text[last:]), " "), false) // the text to its end, with its full stop
}

// flat writes the line breaks and runs of spaces of a piece of text as single spaces.
func flat(text string) string {
	if !strings.ContainsAny(text, "\n\t\r") && !strings.Contains(text, "  ") {
		return text
	}
	var out strings.Builder
	space := false
	for _, letter := range text {
		if letter == ' ' || letter == '\n' || letter == '\t' || letter == '\r' {
			space = true
			continue
		}
		if space {
			out.WriteByte(' ')
			space = false
		}
		out.WriteRune(letter)
	}
	if space {
		out.WriteByte(' ')
	}
	return out.String()
}
