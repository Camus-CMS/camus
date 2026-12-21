package filetext

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The PDFs of these tests are made to lead a reader astray: in circles, into depths without end, or into asking for
// more memory than there is. Each is read in a fraction of a second, and the test fails rather than hangs where one is
// not (see readSoon).

const catalogObject = "<< /Type /Catalog /Pages 2 0 R >>"

// readSoon reads the text of a PDF, and fails the test where that takes longer than ten seconds (the reading goes on
// then, in the background, until the tests end). Each takes far less, with the race detector too.
func readSoon(t *testing.T, label string, data []byte) (string, error) {
	t.Helper()
	return readFormatSoon(t, "pdf", label, data)
}

// readFormatSoon is readSoon for a file of a format.
func readFormatSoon(t *testing.T, format, label string, data []byte) (string, error) {
	t.Helper()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := Read(format, data)
		done <- result{text, err}
	}()
	select {
	case read := <-done:
		return read.text, read.err
	case <-time.After(10 * time.Second):
		t.Errorf("%s: still reading after ten seconds", label)
		return "", nil
	}
}

// pdfWithTrailer is pdfOf with more in its trailer; SELF in it stands for where the table of objects begins.
func pdfWithTrailer(more string, objects ...string) []byte {
	data := pdfOf(objects...)
	table := bytes.LastIndex(data, []byte("xref\n"))
	return bytes.Replace(data, []byte("/Root 1 0 R >>"),
		[]byte("/Root 1 0 R "+strings.ReplaceAll(more, "SELF", fmt.Sprint(table))+" >>"), 1)
}

// pdfWithStreams makes a PDF of objects by their numbers whose table of objects is a stream (PDF 1.5), of rows made
// from where the objects begin: {1, offset, 0} for an object of its own, {2, stream, index} for one in an object
// stream.
func pdfWithStreams(objects map[int]string, rows func(offsets map[int]int) [][3]int) []byte {
	var file bytes.Buffer
	file.WriteString("%PDF-1.5\n")
	offsets := map[int]int{}
	numbers := make([]int, 0, len(objects))
	for number := range objects {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	for _, number := range numbers {
		offsets[number] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", number, objects[number])
	}
	var table bytes.Buffer
	entries := rows(offsets)
	for _, row := range entries {
		table.WriteByte(byte(row[0]))
		_ = binary.Write(&table, binary.BigEndian, uint32(row[1]))
		_ = binary.Write(&table, binary.BigEndian, uint16(row[2]))
	}
	at := file.Len()
	fmt.Fprintf(&file, "99 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Root 1 0 R /Length %d >>\nstream\n",
		len(entries), table.Len())
	file.Write(table.Bytes())
	fmt.Fprintf(&file, "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n", at)
	return file.Bytes()
}

// objectStream is an object stream (ObjStm) of n objects, with more in its dictionary, whose list of objects data
// begins with an object of four characters ("9 0 ").
func objectStream(n, more, data string) string {
	return fmt.Sprintf("<< /Type /ObjStm /N %s /First 4 %s /Length %d >>\nstream\n%s\nendstream", n, more, len(data),
		data)
}

// The catalog (object 1) in the object stream 5.
func catalogInStream5(offsets map[int]int) [][3]int {
	return [][3]int{{0, 0, 65535}, {2, 5, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {1, offsets[5], 0}}
}

// A PDF whose structure leads in circles, or deeper and deeper, is read to its end all the same: what names itself (a
// table of objects its own predecessor, a node of the tree of pages its own child, a page its own parent, an object
// stream its own extension or its own container) is followed once, a list of objects ends with its stream, and a file
// has no more pages than objects. Before, each of these was read without end, and the last one ended the program.
func TestAPDFThatLeadsInCirclesIsReadToItsEnd(t *testing.T) {
	cases := map[string][]byte{
		"a /Prev of the table itself": pdfWithTrailer("/Prev SELF", catalogObject,
			"<< /Type /Pages /Kids [] /Count 0 >>"),
		"a node of pages among its own /Kids": pdfOf(catalogObject, "<< /Type /Pages /Kids [2 0 R] /Count 1 >>"),
		"a /Count of 10^12": pdfOf(catalogObject, "<< /Type /Pages /Kids [3 0 R] /Count 1000000000000 >>",
			"<< /Type /Page /Parent 2 0 R >>"),
		"a page its own /Parent": pdfOf(catalogObject, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 3 0 R /Contents 4 0 R >>", stream("BT ET")),
		"an object stream its own /Extends": pdfWithStreams(map[int]string{
			5: objectStream("1", "/Extends 5 0 R", "9 0 << >>"),
		}, catalogInStream5),
		"an object stream of 10^12 objects": pdfWithStreams(map[int]string{
			5: objectStream("1000000000000", "", "9 0 << >>"),
		}, catalogInStream5),
		"an object in itself": pdfWithStreams(map[int]string{}, func(map[int]int) [][3]int {
			return [][3]int{{0, 0, 65535}, {2, 1, 0}}
		}),
		"an object stream whose /N is in itself": pdfWithStreams(map[int]string{
			5: objectStream("7 0 R", "", "9 0 << >>"),
		}, func(offsets map[int]int) [][3]int {
			return [][3]int{{0, 0, 65535}, {2, 5, 0}, {0, 0, 0}, {0, 0, 0}, {0, 0, 0}, {1, offsets[5], 0}, {0, 0, 0},
				{2, 5, 1}}
		}),
	}
	for label, data := range cases {
		_, _ = readSoon(t, label, data) // that it ends is what counts
	}

	// The pages of a tree that names itself further down are read, as far as they are there.
	text, err := readSoon(t, "pages before a circle", pdfOf(catalogObject,
		"<< /Type /Pages /Kids [3 0 R 2 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		stream("BT /F1 12 Tf 72 700 Td (Still read) Tj ET"),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
	if err != nil || text != "Still read" {
		t.Errorf("pages before a circle: %q, %v", text, err)
	}
}

// A form that draws itself is read a thousand times on a page at most, not k⁴ times (k the times it draws itself, four
// the depth of forms that is read).
func TestAFormThatDrawsItselfIsReadAFewTimes(t *testing.T) {
	draws := strings.Repeat("/X Do\n", 300)
	form := fmt.Sprintf("<< /Type /XObject /Subtype /Form /Resources << /XObject << /X 5 0 R >> >> /Length %d >>\n"+
		"stream\n%s\nendstream", len(draws), draws)
	_, _ = readSoon(t, "a form that draws itself", pdfOf(catalogObject, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /XObject << /X 5 0 R >> >> /Contents 4 0 R >>",
		stream("/X Do"), form))
}

// allocatedBy reads a PDF (see readSoon), and says how many megabytes that allocated.
func allocatedBy(t *testing.T, label string, data []byte) uint64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, _ = readSoon(t, label, data) // what it reads, and whether it can, is not what counts here
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) >> 20
}

// packed is a stream of content packed with Flate.
func packed(content string) string {
	var data bytes.Buffer
	writer := zlib.NewWriter(&data)
	_, _ = writer.Write([]byte(content))
	_ = writer.Close()
	return fmt.Sprintf("<< /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", data.Len(), data.String())
}

// pageOf is a PDF of a page of content, with its resources and more objects from 5 on.
func pageOf(resources, content string, more ...string) []byte {
	return pdfOf(append([]string{catalogObject, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources " + resources + " /Contents 4 0 R >>", content}, more...)...)
}

// A PDF of a few bytes asks for no more memory than its text needs, whatever its numbers say: a table of objects that
// begins at 8,000,000 or says it has as many, a row of it of 200 MB, a predictor of 100,000,000 columns, a map of
// codes of 4,000,000 entries, the widths of a font in ranges beyond its codes or in pairs that name one long array, a
// stream of operands without an operator, a string or an array of tens of megabytes packed into a few kilobytes. Each
// asked for hundreds of megabytes before, a few of the bytes it says more for terabytes; now for a few dozen, the
// memory it takes to read up to the limits.
func TestAPDFAsksForLittleMemory(t *testing.T) {
	empty := []string{catalogObject, "<< /Type /Pages /Kids [] /Count 0 >>"}
	inTable := func(offsets map[int]int) [][3]int {
		return [][3]int{{0, 0, 65535}, {1, offsets[1], 0}, {1, offsets[2], 0}}
	}
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>"
	type0 := "<< /Type /Font /Subtype /Type0 /BaseFont /X /Encoding /Identity-H /DescendantFonts [6 0 R] >>"
	var ranges, pairs strings.Builder
	for i := range 100 {
		fmt.Fprintf(&ranges, "%d %d 500 ", i<<16, i<<16+65535)
	}
	for i := range 400 {
		fmt.Fprintf(&pairs, "%d 7 0 R ", i*10000)
	}
	cases := map[string][]byte{
		"a table of objects from 8,000,000": bytes.Replace(pdfOf(empty...), []byte("xref\n0 3\n"),
			[]byte("xref\n8000000 1\n0000000000 00000 f \n0 3\n"), 1),
		"a table of 8,000,000 objects": bytes.Replace(pdfWithStreams(map[int]string{1: empty[0], 2: empty[1]}, inTable),
			[]byte("/Size 3"), []byte("/Size 8000000"), 1),
		"a row of the table of 200 MB": bytes.Replace(pdfWithStreams(map[int]string{1: empty[0], 2: empty[1]}, inTable),
			[]byte("/W [1 4 2]"), []byte("/W [1 200000000 2]"), 1),
		"a predictor of 100,000,000 columns": pageOf("<< >>", strings.Replace(packed("BT ET"), "/Filter",
			"/DecodeParms << /Predictor 12 /Columns 100000000 >> /Filter", 1)),
		"4,000,000 beginbfchar": pageOf("<< /Font << /F1 5 0 R >> >>", stream("BT /F1 12 Tf (a) Tj ET"), font,
			stream("begincmap 4000000 beginbfchar endbfchar endcmap")),
		"4,000,000 beginbfrange": pageOf("<< /Font << /F1 5 0 R >> >>", stream("BT /F1 12 Tf (a) Tj ET"), font,
			stream("begincmap 4000000 beginbfrange endbfrange endcmap")),
		"/W of 100 ranges": pageOf("<< /Font << /F1 5 0 R >> >>", stream("BT /F1 12 Tf <0001> Tj ET"), type0,
			"<< /Type /Font /Subtype /CIDFontType2 /W ["+ranges.String()+"] >>"),
		"/W of 400 pairs of one array of 10,000": pageOf("<< /Font << /F1 5 0 R >> >>",
			stream("BT /F1 12 Tf <0001> Tj ET"), type0, "<< /Type /Font /Subtype /CIDFontType2 /W ["+pairs.String()+"] >>",
			"["+strings.Repeat("500 ", 10000)+"]"),
		"5,000,000 operands":            pageOf("<< >>", packed(strings.Repeat("1 ", 5_000_000))),
		"a string of 100 MB":            pageOf("<< >>", packed("BT ("+strings.Repeat("a", 100<<20)+") Tj ET")),
		"an array of 5,000,000 numbers": pageOf("<< >>", packed("BT ["+strings.Repeat("1 ", 5_000_000)+"] TJ ET")),
	}
	for label, data := range cases {
		if megabytes := allocatedBy(t, label, data); megabytes > 100 {
			t.Errorf("%s: %d bytes of PDF allocated %d MB", label, len(data), megabytes)
		}
	}
}

// A font that every page uses is read once, its widths with it: forty pages of a font whose widths are 65,536 (as a
// font of Chinese may have) read 65,536 widths, not forty times as many, and the last page knows them as the first.
func TestAFontIsReadOnceAFile(t *testing.T) {
	const pages = 40
	objects := []string{catalogObject, "", "<< /Type /Font /Subtype /Type0 /BaseFont /X /Encoding /Identity-H " +
		"/DescendantFonts [4 0 R] /ToUnicode 5 0 R >>", "<< /Type /Font /Subtype /CIDFontType2 /W [0 65535 500] >>",
		stream("1 begincodespacerange <0000> <FFFF> endcodespacerange 2 beginbfchar <0001> <0061> <0002> <0062> " +
			"endbfchar"), stream("BT /F1 10 Tf 72 700 Td <0001> Tj 5 0 Td <0002> Tj ET")}
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", len(objects)+1+i)
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), pages)
	for range pages {
		objects = append(objects, "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents 6 0 R >>")
	}
	text, err := readSoon(t, "forty pages of one font", pdfOf(objects...))
	if err != nil || text != strings.TrimSuffix(strings.Repeat("ab\n", pages), "\n") {
		t.Errorf("forty pages of one font: %q, %v", text, err)
	}
}

// The text of a file is read for a few seconds at most (readTime): what was read until then is its text. A PDF whose
// second page draws 50 million operators (100 MB, packed into 100 KB), and a Word document of 20 million elements, give
// the text of their beginning, with ErrTimeUp. Before, either kept the search of its site, or every publish, waiting
// for as long as it took, and a file made for it longer than any.
func TestTheTextOfAFileIsReadForAFewSecondsAtMost(t *testing.T) {
	before := readTime
	readTime = 200 * time.Millisecond
	t.Cleanup(func() { readTime = before })

	text, err := readSoon(t, "a PDF of 50 million operators", pdfOf(catalogObject,
		"<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 7 0 R >> >> /Contents 4 0 R >>",
		stream("BT /F1 12 Tf 72 700 Td (First page) Tj ET"),
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>", packed(strings.Repeat("q Q ", 25_000_000)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
	if text != "First page" || !errors.Is(err, ErrTimeUp) {
		t.Errorf("a PDF of 50 million operators: %q, %v", text, err)
	}

	text, err = readFormatSoon(t, "docx", "a Word document of 20 million elements", zipOf(t, "word/document.xml",
		`<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>First paragraph</w:t></w:r></w:p>`+
			strings.Repeat("<w:p/>", 10_000_000)+`</w:body></w:document>`))
	if text != "First paragraph" || !errors.Is(err, ErrTimeUp) {
		t.Errorf("a Word document of 20 million elements: %q, %v", text, err)
	}
}
