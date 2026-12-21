package filetext

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// The files of Word and PowerPoint (Office Open XML) and of OpenDocument are ZIP archives with the text in XML: Word in
// word/document.xml (and its footnotes and endnotes), PowerPoint in a ppt/slides/slide<n>.xml per slide, OpenDocument
// in content.xml. Their headers, footers, comments and the notes of a speaker are not read: the first repeat themselves
// on every page, the others are not part of what the document shows.

// maxPart bounds what is unpacked of a part of an archive (a small file that would unpack to gigabytes).
const maxPart = 4 * MaxSize

// slidePart is the part of a slide of PowerPoint, with its number.
var slidePart = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

// readWord reads the text of a Word document (.docx): its paragraphs, then its footnotes and endnotes.
func readWord(data []byte, until time.Time) (string, error) {
	return readParts(data, until, func(names []string) []string {
		return slices.DeleteFunc([]string{"word/document.xml", "word/footnotes.xml", "word/endnotes.xml"},
			func(name string) bool { return !slices.Contains(names, name) })
	}, officeText)
}

// readPowerPoint reads the text of a PowerPoint presentation (.pptx): its slides in their order.
func readPowerPoint(data []byte, until time.Time) (string, error) {
	return readParts(data, until, func(names []string) []string {
		var slides []string
		for _, name := range names {
			if slidePart.MatchString(name) {
				slides = append(slides, name)
			}
		}
		slices.SortFunc(slides, func(one, other string) int {
			return cmp.Compare(slideNumber(one), slideNumber(other))
		})
		return slides
	}, officeText)
}

func slideNumber(name string) int {
	number, _ := strconv.Atoi(slidePart.FindStringSubmatch(name)[1])
	return number
}

// readOpenDocument reads the text of an OpenDocument text or presentation (.odt, .odp).
func readOpenDocument(data []byte, until time.Time) (string, error) {
	return readParts(data, until, func(names []string) []string {
		if slices.Contains(names, "content.xml") {
			return []string{"content.xml"}
		}
		return nil
	}, openDocumentText)
}

// readParts reads the text of the parts of an archive that choose names, each with read, until a time (see readTime):
// then what was read until then, with ErrTimeUp.
func readParts(
	data []byte, until time.Time, choose func(names []string) []string, read func(*xml.Decoder, *textBuilder) error,
) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("not a document of its kind: %w", err)
	}
	files := map[string]*zip.File{}
	var names []string
	for _, file := range archive.File {
		files[file.Name] = file
		names = append(names, file.Name)
	}
	parts := choose(names)
	if len(parts) == 0 {
		return "", errors.New("not a document of its kind: it holds no text")
	}
	out := &textBuilder{until: until}
	for _, name := range parts {
		if out.full() {
			break
		}
		err := readPart(files[name], out, read)
		if errors.Is(err, ErrTimeUp) {
			return out.String(), ErrTimeUp
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
	}
	return out.String(), nil
}

func readPart(file *zip.File, out *textBuilder, read func(*xml.Decoder, *textBuilder) error) error {
	part, err := file.Open()
	if err != nil {
		return err
	}
	defer part.Close()
	return read(xml.NewDecoder(io.LimitReader(part, maxPart)), out)
}

// officeText reads the text of a part of Office Open XML: what its elements t hold (w:t of Word, a:t of DrawingML, and
// m:t of formulas; not w:delText, a deletion of tracked changes), with a line per paragraph (p), a space per tab and a
// line per break.
func officeText(decoder *xml.Decoder, out *textBuilder) error {
	inText := 0
	return tokens(decoder, out, func(token xml.Token) {
		switch token := token.(type) {
		case xml.StartElement:
			switch token.Name.Local {
			case "t":
				inText++
			case "tab":
				out.space()
			case "br", "cr":
				out.newline()
			}
		case xml.EndElement:
			switch token.Name.Local {
			case "t":
				inText--
			case "p":
				out.newline()
			}
		case xml.CharData:
			if inText > 0 {
				out.write(string(token))
			}
		}
	})
}

// The namespaces of OpenDocument whose elements hold text, or are left out.
const (
	odfText   = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
	odfOffice = "urn:oasis:names:tc:opendocument:xmlns:office:1.0"
)

// openDocumentText reads the text of the content of an OpenDocument: what its paragraphs and headings hold (text:p,
// text:h), a line each, with text:s a space, text:tab a space and text:line-break a line; not its comments
// (office:annotation).
func openDocumentText(decoder *xml.Decoder, out *textBuilder) error {
	inText, inComment := 0, 0
	return tokens(decoder, out, func(token xml.Token) {
		switch token := token.(type) {
		case xml.StartElement:
			switch token.Name {
			case xml.Name{Space: odfText, Local: "p"}, xml.Name{Space: odfText, Local: "h"}:
				inText++
			case xml.Name{Space: odfText, Local: "s"}, xml.Name{Space: odfText, Local: "tab"}:
				out.space()
			case xml.Name{Space: odfText, Local: "line-break"}:
				out.newline()
			case xml.Name{Space: odfOffice, Local: "annotation"}:
				inComment++
			}
		case xml.EndElement:
			switch token.Name {
			case xml.Name{Space: odfText, Local: "p"}, xml.Name{Space: odfText, Local: "h"}:
				inText--
				out.newline()
			case xml.Name{Space: odfOffice, Local: "annotation"}:
				inComment--
			}
		case xml.CharData:
			if inText > 0 && inComment == 0 {
				out.write(string(token))
			}
		}
	})
}

// tokens hands every token of a part to take, until it ends, the text is full or the time is up (ErrTimeUp).
func tokens(decoder *xml.Decoder, out *textBuilder, take func(xml.Token)) error {
	for count := 0; !out.full(); count++ {
		if count%256 == 0 && time.Now().After(out.until) {
			return ErrTimeUp
		}
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		take(token)
	}
	return nil
}
