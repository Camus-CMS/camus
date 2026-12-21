package mailhtml

import (
	"html/template"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Signature is the line that parts an e-mail from its footer (RFC 3676: "-- " on a line of its own).
const Signature = "-- "

// Links names the links of an e-mail by what they do: on a line of their own they are a button with that label (in
// the footer a link with it as its text).
type Links map[string]string

// FromText makes the HTML of a plain-text e-mail: body the paragraphs above the line "-- ", footer those below it. A
// paragraph that is only a link links names becomes a button with its label; any other address in the text becomes a
// link, with its label as its text where it stands on a line of its own and links names it. A paragraph that is a key
// of blocks stands as blocks has it, already HTML (the entries of an announcement, say).
func FromText(text string, links Links, blocks map[string]template.HTML) (body, footer template.HTML) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	above, below, _ := strings.Cut(text, "\n"+Signature+"\n")
	return paragraphs(above, links, blocks, false), paragraphs(below, links, blocks, true)
}

func paragraphs(text string, links Links, blocks map[string]template.HTML, footer bool) template.HTML {
	var out strings.Builder
	for _, paragraph := range strings.Split(strings.TrimSpace(text), "\n\n") {
		paragraph = strings.Trim(paragraph, "\n")
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		if block, ok := blocks[strings.TrimSpace(paragraph)]; ok {
			out.WriteString(string(block) + "\n")
			continue
		}
		if label, ok := links[strings.TrimSpace(paragraph)]; ok && !footer {
			out.WriteString(Button(strings.TrimSpace(paragraph), label) + "\n")
			continue
		}
		lines := strings.Split(paragraph, "\n")
		for i, line := range lines {
			if label, ok := links[strings.TrimSpace(line)]; ok {
				lines[i] = link(strings.TrimSpace(line), label)
			} else {
				lines[i] = linkify(line)
			}
		}
		out.WriteString("<p>" + strings.Join(lines, "<br>\n") + "</p>\n")
	}
	return template.HTML(out.String()) //nolint:gosec // G203: escaped above, piece by piece
}

// Button is a link as a button, a table so that Outlook gives it its padding and color.
func Button(address, label string) string {
	return `<table role="presentation" class="button" cellpadding="0" cellspacing="0" border="0"><tr><td>` +
		link(address, label) + `</td></tr></table>`
}

func link(address, label string) string {
	return `<a href="` + template.HTMLEscapeString(address) + `">` + template.HTMLEscapeString(label) + `</a>`
}

// address is a web address in a text; a mark at its end (a full stop, a closing bracket without an opening one) is
// the text's.
var address = regexp.MustCompile(`https?://[^\s<>"“”„«»]+`)

// linkify escapes a line and makes its web addresses links.
func linkify(line string) string {
	var out strings.Builder
	last := 0
	for _, found := range address.FindAllStringIndex(line, -1) {
		start, end := found[0], found[1]
		for end > start {
			mark, size := utf8.DecodeLastRuneInString(line[start:end])
			if !strings.ContainsRune(".,;:!?'’", mark) {
				break
			}
			end -= size
		}
		if line[end-1] == ')' && strings.Count(line[start:end], "(") < strings.Count(line[start:end], ")") {
			end--
		}
		out.WriteString(template.HTMLEscapeString(line[last:start]))
		out.WriteString(link(line[start:end], line[start:end]))
		last = end
	}
	out.WriteString(template.HTMLEscapeString(line[last:]))
	return out.String()
}
