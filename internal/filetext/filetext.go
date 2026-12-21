// Package filetext reads the text of the documents a site offers as files, for its search (see package search): PDF,
// Word (.docx), PowerPoint (.pptx) and OpenDocument text and presentations (.odt, .odp). Of a PDF it reads what its
// pages draw, line by line; of the others the text of their paragraphs, a paragraph per line. A file it cannot read (a
// scan without text, a PDF with a password, a broken one) has no text: the search finds it by its title alone.
package filetext

import (
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The limits of reading: a larger file is not read (its title is found all the same), and of a long one only the
// beginning is kept, about 100 pages of text.
const (
	MaxSize = 64 << 20
	MaxText = 256 << 10
)

// readTime bounds how long the text of a file is read: what was read until then is its text. The search of the
// editorial server reads a file while it holds the search of its site, and a publish while every other one waits, so a
// file made to keep its reader busy (a PDF that leads in circles, a stream packed a thousand times) is not to keep it
// longer. A file of any sense is read in a second or so. A variable, for the tests.
var readTime = 5 * time.Second

// ErrTooLarge says a file is larger than MaxSize.
var ErrTooLarge = errors.New("the file is too large to read its text")

// ErrTimeUp says that reading the text of a file took longer than it may (see readTime): the text that comes with it
// is what was read until then.
var ErrTimeUp = errors.New("reading the text of the file took too long: the rest is left out")

// readers are the formats read, by their ending; until is when reading is to end (see readTime).
var readers = map[string]func(data []byte, until time.Time) (string, error){
	"pdf":  readPDF,
	"docx": readWord,
	"pptx": readPowerPoint,
	"odt":  readOpenDocument,
	"odp":  readOpenDocument,
}

// Format returns the format of a file whose text can be read, by its ending ("pdf", "docx", …); "" for any other.
func Format(name string) string {
	format := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if readers[format] == nil {
		return ""
	}
	return format
}

// Read returns the text of a file of a format (see Format): a line per line of a PDF or per paragraph, without empty
// ones, at most MaxText bytes (cut at a whole word). Where reading takes longer than it may, it returns what was read
// until then, with ErrTimeUp.
func Read(format string, data []byte) (string, error) {
	read := readers[format]
	switch {
	case read == nil:
		return "", errors.New("no text can be read from a file of the format " + format)
	case len(data) > MaxSize:
		return "", ErrTooLarge
	}
	return read(data, time.Now().Add(readTime))
}

// textBuilder collects the text of a file: words, the spaces between them and the ends of lines, up to MaxText.
type textBuilder struct {
	lines []string
	line  strings.Builder
	size  int
	until time.Time // when reading is to end (see readTime), where the reader asks the builder
}

// full says whether the text holds as much as is kept.
func (b *textBuilder) full() bool { return b.size >= MaxText }

// write adds text to the line (a tab or a line break in it counts as a space).
func (b *textBuilder) write(text string) {
	if b.full() {
		return
	}
	for _, char := range text {
		if char == utf8.RuneError || unicode.IsControl(char) && !unicode.IsSpace(char) {
			continue
		}
		if unicode.IsSpace(char) {
			b.space()
			continue
		}
		b.line.WriteRune(char)
		b.size += utf8.RuneLen(char)
	}
}

// space separates the next word from the one before, if anything stands before it on the line.
func (b *textBuilder) space() {
	if s := b.line.String(); s != "" && !strings.HasSuffix(s, " ") {
		b.line.WriteByte(' ')
		b.size++
	}
}

// newline ends the line.
func (b *textBuilder) newline() {
	if text := strings.TrimSpace(b.line.String()); text != "" {
		b.lines = append(b.lines, text)
	}
	b.line.Reset()
}

// String returns the text: the lines with a word cut by a hyphen at the end of one joined again with the rest of it on
// the next ("Mitglieder-" "versammlung"), cut after the last whole word within MaxText.
func (b *textBuilder) String() string {
	b.newline()
	var out []string
	for _, line := range b.lines {
		if n := len(out); n > 0 && hyphenated(out[n-1], line) {
			out[n-1] = strings.TrimRight(out[n-1], hyphens) + line
			continue
		}
		if n := len(out); n > 0 && isHyphen(line) {
			out[n-1] += line // the hyphen alone on a line: what follows decides
			continue
		}
		out = append(out, line)
	}
	text := strings.Join(out, "\n")
	if len(text) > MaxText {
		text = text[:MaxText]
		if cut := strings.LastIndexAny(text, " \n"); cut > 0 {
			text = text[:cut]
		}
		text = strings.ToValidUTF8(text, "")
	}
	return text
}

// hyphens are the characters that cut a word at the end of a line: the hyphen-minus, the hyphen, the soft hyphen.
const hyphens = "-\u2010\u00ad"

// isHyphen says whether a line is a hyphen alone.
func isHyphen(line string) bool {
	return utf8.RuneCountInString(line) == 1 && strings.ContainsAny(line, hyphens)
}

// hyphenated says whether a line ends with a word cut by a hyphen whose rest begins the next one: a letter before the
// hyphen, a small letter after it.
func hyphenated(line, next string) bool {
	trimmed := strings.TrimRight(line, hyphens)
	if utf8.RuneCountInString(line[len(trimmed):]) != 1 {
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(trimmed)
	after, _ := utf8.DecodeRuneInString(next)
	return unicode.IsLetter(before) && unicode.IsLower(after)
}
