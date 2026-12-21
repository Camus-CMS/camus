package filetext

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/ledongthuc/pdf"
)

// How a PDF draws its text, as far as its words need it. Its content says where a piece of text begins (the text
// matrix, in the space the current transformation makes); how wide the piece is, its font says. So a piece that begins
// where the one before ended continues its word (Chrome draws every letter on its own), one that begins a gap further
// on is a word of its own, and one that begins higher or lower begins a new line. A font that does not say how wide its
// letters are (the 14 standard fonts may not) parts a piece from the one before wherever the text was moved between
// them, or a gap of TJ is wider than a fifth of the font.
const (
	sameLine     = 0.5  // of the font size: the height within which two pieces stand on one line
	wordGap      = 0.15 // of the font size: the gap between two pieces that parts two words
	spaceGap     = -200 // thousandths of the font size: a gap of TJ that parts two words, for a font without widths
	maxFormDepth = 4    // forms (XObjects) drawn within forms that are read
	maxForms     = 1000 // forms a page draws that are read: a form that draws itself k times would else be read k⁴
	maxWidths    = 1 << 20
)

// The widths of the fonts of a PDF are what its text needs most memory for, a map from code to width. A font is read
// once a file (by the object it stands in and its name), only for the codes it can show (two bytes of a composite
// font, one of the others), and a file reads maxWidths widths at most, an entry of /W one more, and an array in it as
// many as it is long: a font read after that says no widths, as if it had none. Before, a /W of a few bytes,
// "[0 65535 500 65536 131071 500 …]", or one whose pairs all named one long array, made a map of hundreds of megabytes.

// pdfFile is what a PDF keeps while it is read: its fonts read, how many more widths it may read, and until when it
// is read (see readTime), with the operators followed since the time was looked at last.
type pdfFile struct {
	fonts     map[fontRef]*pdfFont
	widths    int
	until     time.Time
	operators int
}

// timeUp ends reading where the time is up (see readTime), every 1024 operators: a stream packed a thousand times
// unpacks megabytes of operators between two reads of the file, where timedFile looks at it.
func (f *pdfFile) timeUp() {
	if f.operators++; f.operators%1024 == 0 && time.Now().After(f.until) {
		panic(ErrTimeUp)
	}
}

// fontRef names a font of a PDF: the object it stands in, and its name in the resources.
type fontRef struct {
	id         uint32
	generation uint16
	name       string
}

// readPDF reads the text of a PDF, page by page, until a time (see readTime): the file refuses to be read after it.
func readPDF(data []byte, until time.Time) (text string, err error) {
	out := &textBuilder{}
	defer func() {
		if x := recover(); x != nil { // the reader panics where a file is broken, or may no longer be read
			text, err = "", fmt.Errorf("PDF: %v", x)
			if time.Now().After(until) {
				text, err = out.String(), ErrTimeUp
			}
		}
	}()
	reader, err := pdf.NewReader(timedFile{bytes.NewReader(data), until}, int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("PDF: %w", err)
	}
	file := &pdfFile{fonts: map[fontRef]*pdfFont{}, widths: maxWidths, until: until}
	for number := 1; number <= reader.NumPage() && !out.full(); number++ {
		page := reader.Page(number)
		if page.V.IsNull() {
			continue
		}
		drawing := &pdfDrawing{out: out, file: file}
		drawing.interpret(page.V.Key("Contents"), page.Resources(), identity, 0)
		out.newline()
	}
	return out.String(), nil
}

// timedFile is a file that may be read until a time. All that the reader of PDF reads goes through ReadAt, an object
// it looks up as a stream it unpacks, so whatever keeps it busy reads, and is stopped there.
type timedFile struct {
	io.ReaderAt
	until time.Time
}

func (f timedFile) ReadAt(data []byte, offset int64) (int, error) {
	if time.Now().After(f.until) {
		return 0, ErrTimeUp
	}
	return f.ReaderAt.ReadAt(data, offset)
}

// matrix is an affine transformation of PDF: [a b c d e f].
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// times returns m followed by n.
func (m matrix) times(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// translate returns the matrix that moves by (x, y).
func translate(x, y float64) matrix { return matrix{1, 0, 0, 1, x, y} }

// matrixOf reads a matrix from six numbers.
func matrixOf(args []pdf.Value) (matrix, bool) {
	if len(args) != len(matrix{}) {
		return identity, false
	}
	var m matrix
	for i, arg := range args {
		m[i] = arg.Float64()
	}
	return m, true
}

// pdfFont is what the text of a font needs: how its codes become text, and how wide each is.
type pdfFont struct {
	enc     pdf.TextEncoding
	twoByte bool                // a composite font (Type0): two bytes a code
	widths  map[int]float64     // by code, in text space per unit of font size
	missing float64             // the width of a code it does not name
	known   bool                // the font says how wide its letters are
	decode  func(string) string // enc.Decode
}

// font returns the font of a name in resources, read once a file; nil where there is none.
func (f *pdfFile) font(resources pdf.Value, name string) *pdfFont {
	value := resources.Key("Font").Key(name)
	if value.IsNull() {
		return nil
	}
	id, generation := value.Ref()
	ref := fontRef{id: id, generation: generation, name: name}
	if font, read := f.fonts[ref]; read {
		return font
	}
	font := f.fontOf(value)
	f.fonts[ref] = font
	return font
}

// fontOf reads a font of a page.
func (f *pdfFile) fontOf(value pdf.Value) *pdfFont {
	font := pdf.Font{V: value}
	result := &pdfFont{enc: font.Encoder(), widths: map[int]float64{}}
	result.decode = result.enc.Decode
	switch value.Key("Subtype").Name() {
	case "Type0":
		result.twoByte = true
		descendant := value.Key("DescendantFonts").Index(0)
		result.missing, result.known = 1, true
		if dw := descendant.Key("DW"); !dw.IsNull() {
			result.missing = dw.Float64() / 1000
		}
		widths := descendant.Key("W") // [c [w1 w2 …]] or [first last w]
		const lastCode = 1<<16 - 1
		for i := 0; i < widths.Len(); {
			first := widths.Index(i).Int64()
			if next := widths.Index(i + 1); next.Kind() == pdf.Array {
				last := first + int64(next.Len()) - 1
				if !f.setWidths(result, first, last, lastCode, next.Len(), func(code int64) float64 {
					return next.Index(int(code-first)).Float64() / 1000
				}) {
					break
				}
				i += 2
				continue
			}
			last, width := widths.Index(i+1).Int64(), widths.Index(i+2).Float64()/1000
			if !f.setWidths(result, first, last, lastCode, 1, func(int64) float64 { return width }) {
				break
			}
			i += 3
		}
	default:
		scale := 1.0 / 1000
		if value.Key("Subtype").Name() == "Type3" {
			scale = value.Key("FontMatrix").Index(0).Float64()
		}
		widths := value.Key("Widths")
		first := value.Key("FirstChar").Int64()
		result.known = widths.Len() > 0 && f.setWidths(result, first, first+int64(widths.Len())-1, 1<<8-1,
			widths.Len(), func(code int64) float64 { return widths.Index(int(code-first)).Float64() * scale })
		result.missing = value.Key("FontDescriptor").Key("MissingWidth").Float64() * scale
	}
	return result
}

// setWidths gives the codes of a font from first to last the width width says, those a font of its kind can show (up
// to lastCode), for cost and a width each of the widths the file may read (see maxWidths); false, and the font says no
// widths, where it may read no more.
func (f *pdfFile) setWidths(font *pdfFont, first, last, lastCode int64, cost int, width func(code int64) float64) bool {
	if f.widths -= cost; f.widths < 0 {
		font.known = false
		return false
	}
	for code := max(first, 0); code <= min(last, lastCode); code++ {
		if f.widths--; f.widths < 0 {
			font.known = false
			return false
		}
		font.widths[int(code)] = width(code)
	}
	return true
}

// codes calls fn with every code of raw, and whether it is the single byte 32 (to which the word spacing applies).
func (f *pdfFont) codes(raw string, fn func(code int, space bool)) {
	if f.twoByte {
		for i := 0; i+1 < len(raw); i += 2 {
			fn(int(raw[i])<<8|int(raw[i+1]), false)
		}
		return
	}
	for i := range len(raw) {
		fn(int(raw[i]), raw[i] == ' ')
	}
}

// width is how wide a code is, per unit of font size.
func (f *pdfFont) width(code int) float64 {
	if width, ok := f.widths[code]; ok {
		return width
	}
	return f.missing
}

// textState is what Tc, Tw, Tz, TL and Tf set.
type textState struct {
	font                             *pdfFont
	size, charSpace, wordSpace, lead float64
	scale                            float64 // horizontal scaling (Tz), 1 for 100 %
}

// pdfDrawing follows the text a content stream draws.
type pdfDrawing struct {
	out     *textBuilder
	shown   bool    // text was drawn on the page
	lastY   float64 // where the text drawn last stands on the page
	lastEnd float64 // where it ended, if its font said how wide it was
	known   bool    // lastEnd is known
	moved   bool    // the text was moved since it was drawn last (for a font without widths)
	forms   int     // forms drawn so far (see maxForms)
	file    *pdfFile
}

// interpret follows a content stream (of a page, or of a form it draws) with its resources and the transformation it
// begins with.
func (d *pdfDrawing) interpret(contents, resources pdf.Value, ctm matrix, depth int) {
	if contents.IsNull() {
		return
	}
	stream := &contentStream{
		drawing: d, resources: resources, fonts: map[string]*pdfFont{}, depth: depth,
		state: textState{scale: 1}, ctm: ctm, textMatrix: identity, lineMatrix: identity,
	}
	pdf.Interpret(contents, func(stk *pdf.Stack, op string) {
		args := make([]pdf.Value, stk.Len())
		for i := len(args) - 1; i >= 0; i-- {
			args[i] = stk.Pop()
		}
		stream.do(op, args)
	})
}

// contentStream is where a content stream stands while it is followed: its graphics and text state.
type contentStream struct {
	drawing    *pdfDrawing
	resources  pdf.Value
	fonts      map[string]*pdfFont // read so far, by name; nil for one that is not there
	depth      int                 // of forms within forms
	state      textState
	ctm        matrix   // the current transformation
	stack      []matrix // what q kept for Q
	textMatrix matrix
	lineMatrix matrix
}

// do follows an operator with its operands.
func (s *contentStream) do(op string, args []pdf.Value) {
	s.drawing.file.timeUp()
	switch op {
	case "q", "Q", "cm":
		s.graphics(op, args)
	case "BT", "Td", "TD", "Tm", "T*":
		s.position(op, args)
	case "Tf", "Tc", "Tw", "Tz", "TL":
		s.setText(op, args)
	case "'", "\"", "Tj", "TJ":
		s.showText(op, args)
	case "Do":
		if len(args) == 1 && s.depth < maxFormDepth {
			s.drawing.form(s.resources, args[0].Name(), s.ctm, s.depth)
		}
	}
}

// number returns operand i as a number, 0 where there is none.
func number(args []pdf.Value, i int) float64 {
	if i < len(args) {
		return args[i].Float64()
	}
	return 0
}

// graphics follows q, Q and cm.
func (s *contentStream) graphics(op string, args []pdf.Value) {
	switch op {
	case "q":
		s.stack = append(s.stack, s.ctm)
	case "Q":
		if n := len(s.stack); n > 0 {
			s.ctm, s.stack = s.stack[n-1], s.stack[:n-1]
		}
	case "cm":
		if m, ok := matrixOf(args); ok {
			s.ctm = m.times(s.ctm)
		}
	}
}

// moveTo begins a line at m.
func (s *contentStream) moveTo(m matrix) {
	s.textMatrix, s.lineMatrix = m, m
	s.drawing.moved = true
}

// nextLine begins a line moved by (tx, ty) from the beginning of the one before.
func (s *contentStream) nextLine(tx, ty float64) { s.moveTo(translate(tx, ty).times(s.lineMatrix)) }

// position follows BT, Td, TD, Tm and T*.
func (s *contentStream) position(op string, args []pdf.Value) {
	switch op {
	case "BT":
		s.moveTo(identity)
	case "Td", "TD":
		if op == "TD" {
			s.state.lead = -number(args, 1)
		}
		s.nextLine(number(args, 0), number(args, 1))
	case "Tm":
		if m, ok := matrixOf(args); ok {
			s.moveTo(m)
		}
	case "T*":
		s.nextLine(0, -s.state.lead)
	}
}

// setText follows Tf, Tc, Tw, Tz and TL.
func (s *contentStream) setText(op string, args []pdf.Value) {
	switch op {
	case "Tf":
		if len(args) == 2 {
			name := args[0].Name()
			if _, read := s.fonts[name]; !read {
				s.fonts[name] = s.drawing.file.font(s.resources, name)
			}
			s.state.font, s.state.size = s.fonts[name], number(args, 1)
		}
	case "Tc":
		s.state.charSpace = number(args, 0)
	case "Tw":
		s.state.wordSpace = number(args, 0)
	case "Tz":
		s.state.scale = number(args, 0) / 100
	case "TL":
		s.state.lead = number(args, 0)
	}
}

// showText follows ', ", Tj and TJ.
func (s *contentStream) showText(op string, args []pdf.Value) {
	switch op {
	case "'", "\"":
		if op == "\"" {
			s.state.wordSpace, s.state.charSpace = number(args, 0), number(args, 1)
		}
		s.nextLine(0, -s.state.lead)
		if len(args) > 0 {
			s.show(args[len(args)-1].RawString())
		}
	case "Tj":
		if len(args) == 1 {
			s.show(args[0].RawString())
		}
	case "TJ":
		if len(args) == 1 {
			s.showArray(args[0])
		}
	}
}

// showArray shows the pieces of TJ: strings, and the gaps between them (in thousandths of the font size, a negative
// one wider).
func (s *contentStream) showArray(array pdf.Value) {
	for i := range array.Len() {
		switch item := array.Index(i); item.Kind() {
		case pdf.String:
			s.show(item.RawString())
		case pdf.Integer, pdf.Real:
			s.textMatrix = translate(-item.Float64()/1000*s.state.size*s.state.scale, 0).times(s.textMatrix)
			s.drawing.moved = s.drawing.moved || item.Float64() <= spaceGap
		default:
		}
	}
}

// show draws a string where the text matrix stands, and moves it on by the width of the string.
func (s *contentStream) show(raw string) {
	font := s.state.font
	if font == nil {
		return
	}
	s.drawing.text(font.decode(raw), s.textMatrix.times(s.ctm), s.state)
	advance := 0.0
	font.codes(raw, func(code int, space bool) {
		advance += font.width(code)*s.state.size + s.state.charSpace
		if space {
			advance += s.state.wordSpace
		}
	})
	s.textMatrix = translate(advance*s.state.scale, 0).times(s.textMatrix)
	s.drawing.lastEnd = s.textMatrix.times(s.ctm)[4]
}

// form follows a form (an XObject) the stream draws by its name in the resources.
func (d *pdfDrawing) form(resources pdf.Value, name string, ctm matrix, depth int) {
	if d.forms >= maxForms {
		return
	}
	form := resources.Key("XObject").Key(name)
	if form.Key("Subtype").Name() != "Form" {
		return
	}
	d.forms++
	inner := form.Key("Resources")
	if inner.IsNull() {
		inner = resources
	}
	values := form.Key("Matrix")
	numbers := make([]pdf.Value, values.Len())
	for i := range numbers {
		numbers[i] = values.Index(i)
	}
	if m, ok := matrixOf(numbers); ok {
		ctm = m.times(ctm)
	}
	d.interpret(form, inner, ctm, depth+1)
}

// text adds text drawn where at (the text matrix on the page) puts it: on a line of its own if that is not the line of
// the text before, else parted from it by a space where a gap parts them.
func (d *pdfDrawing) text(text string, at matrix, state textState) {
	if text == "" {
		return
	}
	size := state.size * math.Hypot(at[2], at[3])
	x, y := at[4], at[5]
	switch {
	case !d.shown:
	case math.Abs(y-d.lastY) > max(sameLine*size, 1):
		d.out.newline()
	case d.known && state.font.known:
		if gap := x - d.lastEnd; gap > wordGap*size || gap < -size {
			d.out.space()
		}
	case d.moved:
		d.out.space()
	}
	d.out.write(text)
	d.shown, d.lastY, d.known, d.moved = true, y, state.font.known, false
}
