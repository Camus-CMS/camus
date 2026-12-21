package filetext

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// pdfOf makes a PDF of objects, numbered from 1 in their order (the first the catalog), with its table of them.
func pdfOf(objects ...string) []byte {
	var file bytes.Buffer
	file.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	table := file.Len()
	fmt.Fprintf(&file, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&file, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&file, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
	return file.Bytes()
}

func stream(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

// A page of two fonts: Helvetica, which does not say how wide its letters are, and a Type3 font of codes of its own,
// with widths, whose text only its ToUnicode map tells (as Chrome writes them).
var page = pdfOf(
	"<< /Type /Catalog /Pages 2 0 R >>",
	"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
	"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R /F2 6 0 R >> >> "+
		"/Contents 4 0 R >>",
	stream(`BT
/F1 12 Tf
72 760 Td
(Die Mitglieder-) Tj
0 -14 Td
[(versammlung) -300 (beginnt im Ver) -20 (ein.)] TJ
/F2 12 Tf
0 -14 Td
<01> Tj
7.2 0 Td
<02> Tj
6 0 Td
<030405> Tj
40 0 Td
<0405> Tj
ET`),
	"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	"<< /Type /Font /Subtype /Type3 /FontBBox [0 0 1000 1000] /FontMatrix [0.001 0 0 0.001 0 0] /CharProcs << >> "+
		"/Encoding << /Type /Encoding /Differences [1 /g1 /g2 /g3 /g4 /g5] >> /FirstChar 1 /LastChar 5 "+
		"/Widths [600 500 500 500 500] /Resources << >> /ToUnicode 7 0 R >>",
	stream(`/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CMapName /Test def
/CMapType 2 def
1 begincodespacerange
<00> <FF>
endcodespacerange
5 beginbfchar
<01> <00DC>
<02> <0062>
<03> <0075>
<04> <006E>
<05> <0067>
endbfchar
endcmap
CMapName currentdict /CMap defineresource pop
end
end`),
)

// The text of a PDF comes line by line, a word cut at the end of a line joined again, and its words parted where a
// gap parts them, not where every letter is drawn on its own. A Type3 font with an encoding of its own speaks through
// its ToUnicode map (a change of the copy in third_party/pdf).
func TestTheTextOfAPDF(t *testing.T) {
	text, err := Read(Format("Program.PDF"), page)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Die Mitgliederversammlung beginnt im Verein.\nÜbung ng"; text != want {
		t.Errorf("the text:\n%q\nwant\n%q", text, want)
	}
}

// A PDF from Chrome (the handbook) reads as it is written. The handbook is long: under the race detector, beside the
// tests of the other packages or on a slow runner of the CI, it may take longer than a file may (readTime), which
// TestTheTextOfAFileIsReadForAFewSecondsAtMost tests; here the time is lifted, as what is read is the point.
func TestThePDFOfAChromeReads(t *testing.T) {
	before := readTime
	readTime = time.Minute
	t.Cleanup(func() { readTime = before })

	data, err := os.ReadFile("../../docs/HANDBOOK.de.pdf")
	if err != nil {
		t.Fatal(err)
	}
	text, err := Read("pdf", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Redaktionshandbuch", "1. Das Wichtigste in Kürze", "Inhalte in mehreren Sprachen"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in the text", want)
		}
	}
	if strings.Contains(text, "R e d a k") || strings.Contains(text, "überset-") {
		t.Errorf("letters apart or a word cut: %.500s", text)
	}
}

// zipOf makes an archive of parts (name, content, …).
func zipOf(t *testing.T, parts ...string) []byte {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	for i := 0; i+1 < len(parts); i += 2 {
		w, err := archive.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// Word, PowerPoint and OpenDocument give the text of their paragraphs, a line each: not what tracked changes deleted,
// not the comments; the slides in their order.
func TestTheTextOfOfficeDocuments(t *testing.T) {
	const wordML = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	const drawingML = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	const odf = `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" ` +
		`xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"`
	for _, document := range []struct {
		name string
		data []byte
		want string
	}{
		{
			"Statutes.docx", zipOf(t,
				"word/document.xml", `<w:document `+wordML+`><w:body>`+
					`<w:p><w:r><w:t>Statutes</w:t></w:r><w:r><w:t xml:space="preserve"> of the club</w:t></w:r></w:p>`+
					`<w:p><w:r><w:t>Fee:</w:t><w:tab/><w:t>12 euros</w:t><w:delText>10 euros</w:delText></w:r></w:p>`+
					`</w:body></w:document>`,
				"word/footnotes.xml", `<w:footnotes `+wordML+`><w:footnote><w:p><w:r><w:t>From 2027.</w:t></w:r></w:p>`+
					`</w:footnote></w:footnotes>`,
				"word/comments.xml", `<w:comments `+wordML+`><w:comment><w:p><w:r><w:t>Too high?</w:t></w:r></w:p>`+
					`</w:comment></w:comments>`),
			"Statutes of the club\nFee: 12 euros\nFrom 2027.",
		},
		{
			"Talk.pptx", zipOf(t,
				"ppt/slides/slide10.xml", `<p:sld xmlns:p="p" `+drawingML+`><a:p><a:r><a:t>Thanks</a:t></a:r></a:p></p:sld>`,
				"ppt/slides/slide2.xml", `<p:sld xmlns:p="p" `+drawingML+`><a:p><a:r><a:t>The plan</a:t></a:r></a:p></p:sld>`,
				"ppt/notesSlides/notesSlide2.xml", `<p:notes xmlns:p="p" `+drawingML+`><a:p><a:t>quietly</a:t></a:p></p:notes>`),
			"The plan\nThanks",
		},
		{
			"Minutes.odt", zipOf(t,
				"content.xml", `<office:document-content `+odf+`><office:body><office:text>`+
					`<text:h>Minutes</text:h>`+
					`<text:p>Present:<text:s/>nine`+
					`<office:annotation><text:p>who was missing?</text:p></office:annotation>`+
					`<text:line-break/>Decided: everything</text:p>`+
					`</office:text></office:body></office:document-content>`),
			"Minutes\nPresent: nine\nDecided: everything",
		},
	} {
		text, err := Read(Format(document.name), document.data)
		if err != nil || text != document.want {
			t.Errorf("%s: %q (%v), want %q", document.name, text, err, document.want)
		}
	}
}

// A broken file has no text, and says why; a file of another format is none to read; a long one is cut at a word.
func TestWhatIsNotRead(t *testing.T) {
	for _, broken := range []struct{ format, data string }{
		{"pdf", "%PDF-1.4\nnothing else"},
		{"pdf", string(page[:len(page)/2])},
		{"docx", "PK not really"},
		{"odt", string(zipOf(t, "mimetype", "application/vnd.oasis.opendocument.text"))},
	} {
		if text, err := Read(broken.format, []byte(broken.data)); err == nil || text != "" {
			t.Errorf("%s %.20q: %q, no error", broken.format, broken.data, text)
		}
	}
	for _, name := range []string{"picture.jpg", "note.txt", "pdf", "archive.zip"} {
		if Format(name) != "" {
			t.Errorf("%s: format %q", name, Format(name))
		}
	}
	if _, err := Read("pdf", make([]byte, MaxSize+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a file too large: %v", err)
	}
	long := strings.Repeat("Representatives ", MaxText/10)
	text, err := Read("docx", zipOf(t, "word/document.xml", `<w:document xmlns:w="w"><w:p><w:t>`+long+
		`</w:t></w:p></w:document>`))
	if err != nil || len(text) > MaxText || !strings.HasSuffix(text, "Representatives") {
		t.Errorf("a long text: %d bytes, ends %q (%v)", len(text), text[max(0, len(text)-30):], err)
	}
}
