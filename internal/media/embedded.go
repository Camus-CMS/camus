package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strings"
	"unicode/utf8"
)

// Embedded is what a file says about itself in the metadata embedded in it: IPTC-IIM and XMP in a JPEG, XMP and the
// text chunks of a PNG, XMP in a WebP. Cameras, photo agencies and tools such as Lightroom or Photo Mechanic write
// them.
// Where XMP and IIM both say something, XMP counts (it is the newer of the two and always Unicode).
type Embedded struct {
	Alt        string   // IPTC "Alt Text (Accessibility)"
	Caption    string   // IPTC "Description" (IIM "Caption/Abstract")
	Creator    []string // IPTC "Creator" (IIM "By-line")
	Credit     string   // IPTC "Credit Line"
	Copyright  string   // IPTC "Copyright Notice"
	UsageTerms string   // IPTC "Rights Usage Terms"
	Keywords   []string // IPTC "Keywords"
}

// Limits for reading embedded metadata: they lie at the start of a file (a JPEG) or in chunks of their own (PNG,
// WebP), so a file whose metadata are larger than this is no ordinary picture.
const (
	maxMetaSegment = 1 << 20 // one segment or chunk that holds metadata
	maxMetaScan    = 4096    // segments or chunks looked at, at most
)

// ReadEmbedded reads the metadata embedded in a JPEG, PNG or WebP file (by its name). It reads only the parts that hold
// metadata and skips the image data. Other kinds of file, and a file whose structure it does not understand, have
// none; an error means that reader could not be read.
func ReadEmbedded(name string, reader io.ReadSeeker) (Embedded, error) {
	var found metaParts
	var err error
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		err = found.jpeg(reader)
	case ".png":
		err = found.png(reader)
	case ".webp":
		err = found.webp(reader)
	default:
		return Embedded{}, nil
	}
	if errors.Is(err, errNotUnderstood) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil // what was found up to there counts
	}
	return found.merge(), err
}

// ReadEmbeddedBytes is ReadEmbedded for a file in memory (an upload).
func ReadEmbeddedBytes(name string, data []byte) Embedded {
	found, _ := ReadEmbedded(name, bytes.NewReader(data))
	return found
}

// Empty reports whether the file says nothing.
func (e Embedded) Empty() bool {
	return e.Alt == "" && e.Caption == "" && len(e.Creator) == 0 && e.Credit == "" && e.Copyright == "" &&
		e.UsageTerms == "" && len(e.Keywords) == 0
}

// Meta turns what the file says into values of the metadata fields of a file in Camus (see files.meta in the core
// schema): alt, caption, credit (the credit line, else the creators), license (the copyright notice and the terms of
// use) and tags. Only those it has a value for.
func (e Embedded) Meta() map[string]any {
	out := map[string]any{}
	set := func(name, value string) {
		if value != "" {
			out[name] = value
		}
	}
	set("alt", oneLine(e.Alt))
	set("caption", oneLine(e.Caption))
	credit := oneLine(e.Credit)
	if credit == "" {
		credit = oneLine(strings.Join(e.Creator, ", "))
	}
	set("credit", credit)
	var rights []string
	for _, part := range []string{e.Copyright, e.UsageTerms} {
		part = strings.TrimSpace(part)
		if part != "" && !containsFold(rights, part) {
			rights = append(rights, part)
		}
	}
	set("license", strings.Join(rights, "\n"))
	var tags []any
	seen := map[string]bool{}
	for _, keyword := range e.Keywords {
		keyword = oneLine(keyword)
		if keyword != "" && !seen[strings.ToLower(keyword)] {
			seen[strings.ToLower(keyword)] = true
			tags = append(tags, keyword)
		}
	}
	if len(tags) > 0 {
		out["tags"] = tags
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

var errNotUnderstood = errors.New("structure not understood")

// metaParts collects what each kind of embedded metadata says, to be merged by precedence.
type metaParts struct {
	xmp, iim, text Embedded
	unpacked       int // the bytes the compressed text chunks of a PNG unpacked to (see inflate)
}

// merge takes each value from XMP, else from IIM, else from the text chunks of a PNG.
func (m *metaParts) merge() Embedded {
	pick := func(get func(Embedded) string) string {
		for _, source := range []Embedded{m.xmp, m.iim, m.text} {
			if value := strings.TrimSpace(get(source)); value != "" {
				return value
			}
		}
		return ""
	}
	pickList := func(get func(Embedded) []string) []string {
		for _, source := range []Embedded{m.xmp, m.iim, m.text} {
			if list := get(source); len(list) > 0 {
				return list
			}
		}
		return nil
	}
	return Embedded{
		Alt:        pick(func(e Embedded) string { return e.Alt }),
		Caption:    pick(func(e Embedded) string { return e.Caption }),
		Creator:    pickList(func(e Embedded) []string { return e.Creator }),
		Credit:     pick(func(e Embedded) string { return e.Credit }),
		Copyright:  pick(func(e Embedded) string { return e.Copyright }),
		UsageTerms: pick(func(e Embedded) string { return e.UsageTerms }),
		Keywords:   pickList(func(e Embedded) []string { return e.Keywords }),
	}
}

// readPart reads n bytes of metadata, or skips them when there are too many.
func readPart(reader io.ReadSeeker, n int64) ([]byte, error) {
	if n > maxMetaSegment {
		_, err := reader.Seek(n, io.SeekCurrent)
		return nil, err
	}
	buf := make([]byte, n)
	_, err := io.ReadFull(reader, buf)
	return buf, err
}

// ---- JPEG -----------------------------------------------------------------------

const (
	xmpSignature       = "http://ns.adobe.com/xap/1.0/\x00"
	photoshopSignature = "Photoshop 3.0\x00"
)

// jpeg reads the segments of a JPEG up to the image data: XMP in APP1, IPTC-IIM in APP13 (Photoshop's resource 0x0404).
func (m *metaParts) jpeg(reader io.ReadSeeker) error {
	var head [2]byte
	if _, err := io.ReadFull(reader, head[:]); err != nil {
		return err
	}
	if head != [2]byte{0xFF, 0xD8} {
		return errNotUnderstood
	}
	for range maxMetaScan {
		code, length, err := jpegMarker(reader)
		switch {
		case err != nil:
			return err
		case code == 0xDA || code == 0xD9: // image data or end: no metadata after this
			return nil
		case length == 0: // a marker without a length
			continue
		case code != 0xE1 && code != 0xED:
			if _, err := reader.Seek(length, io.SeekCurrent); err != nil {
				return err
			}
			continue
		}
		segment, err := readPart(reader, length)
		if err != nil {
			return err
		}
		switch {
		case code == 0xE1 && bytes.HasPrefix(segment, []byte(xmpSignature)):
			m.xmp = parseXMP(segment[len(xmpSignature):])
		case code == 0xED && bytes.HasPrefix(segment, []byte(photoshopSignature)):
			if iim := photoshopIIM(segment[len(photoshopSignature):]); iim != nil {
				m.iim = parseIIM(iim)
			}
		}
	}
	return nil
}

// jpegMarker reads the next marker of a JPEG and the length of the segment after it (0 for a marker without one: the
// start or end of the image, a restart marker).
func jpegMarker(reader io.Reader) (code byte, length int64, err error) {
	var marker [2]byte
	if _, err := io.ReadFull(reader, marker[:]); err != nil {
		return 0, 0, err
	}
	if marker[0] != 0xFF {
		return 0, 0, errNotUnderstood
	}
	for marker[1] == 0xFF { // fill bytes
		if _, err := io.ReadFull(reader, marker[1:]); err != nil {
			return 0, 0, err
		}
	}
	code = marker[1]
	if code >= 0xD0 && code <= 0xD9 || code == 0x01 {
		return code, 0, nil
	}
	var size [2]byte
	if _, err := io.ReadFull(reader, size[:]); err != nil {
		return 0, 0, err
	}
	length = int64(binary.BigEndian.Uint16(size[:])) - 2
	if length < 0 {
		return 0, 0, errNotUnderstood
	}
	return code, length, nil
}

// photoshopIIM finds the IPTC-IIM data among Photoshop's image resources ("8BIM" blocks), nil if there are none.
func photoshopIIM(data []byte) []byte {
	for len(data) >= 12 && string(data[:4]) == "8BIM" {
		id := binary.BigEndian.Uint16(data[4:6])
		nameLength := int(data[6])
		offset := 7 + nameLength
		if offset%2 == 1 { // the name (with its length byte) is padded to an even length
			offset++
		}
		if offset+4 > len(data) {
			return nil
		}
		size := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		start := offset + 4
		if size < 0 || start+size > len(data) {
			return nil
		}
		if id == 0x0404 {
			return data[start : start+size]
		}
		next := start + size
		if next%2 == 1 {
			next++
		}
		if next > len(data) {
			return nil
		}
		data = data[next:]
	}
	return nil
}

// parseIIM reads the datasets of IPTC-IIM that Camus uses (record 2), in UTF-8 when record 1 says so (or when they are
// valid UTF-8 anyway), else as ISO 8859-1.
func parseIIM(data []byte) Embedded {
	var out Embedded
	utf8Declared := false
	type dataset struct {
		number byte
		value  []byte
	}
	var found []dataset
	for len(data) >= 5 && data[0] == 0x1C {
		record, number := data[1], data[2]
		size := int(binary.BigEndian.Uint16(data[3:5]))
		if size&0x8000 != 0 { // an extended dataset: not one of those read here
			return out
		}
		if 5+size > len(data) {
			break
		}
		value := data[5 : 5+size]
		switch {
		case record == 1 && number == 90:
			utf8Declared = bytes.Equal(value, []byte("\x1b%G"))
		case record == 2:
			found = append(found, dataset{number, value})
		}
		data = data[5+size:]
	}
	text := func(b []byte) string {
		if utf8Declared || utf8.Valid(b) {
			return strings.ToValidUTF8(string(b), "")
		}
		return latin1(b)
	}
	for _, ds := range found {
		value := strings.TrimSpace(text(ds.value))
		if value == "" {
			continue
		}
		switch ds.number {
		case 120:
			out.Caption = value
		case 80:
			out.Creator = append(out.Creator, value)
		case 110:
			out.Credit = value
		case 116:
			out.Copyright = value
		case 25:
			out.Keywords = append(out.Keywords, value)
		}
	}
	return out
}

func latin1(b []byte) string {
	runes := make([]rune, len(b))
	for i, c := range b {
		runes[i] = rune(c)
	}
	return string(runes)
}

// ---- PNG ------------------------------------------------------------------------

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// png reads the text chunks of a PNG: XMP in an iTXt chunk "XML:com.adobe.xmp", and the standard keywords Description,
// Author and Copyright in tEXt, zTXt and iTXt chunks. The image data are skipped.
func (m *metaParts) png(reader io.ReadSeeker) error {
	signature := make([]byte, len(pngSignature))
	if _, err := io.ReadFull(reader, signature); err != nil {
		return err
	}
	if !bytes.Equal(signature, pngSignature) {
		return errNotUnderstood
	}
	for range maxMetaScan {
		var header [8]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return err
		}
		length := int64(binary.BigEndian.Uint32(header[:4]))
		kind := string(header[4:8])
		if kind == "IEND" {
			return nil
		}
		if kind != "tEXt" && kind != "zTXt" && kind != "iTXt" {
			if _, err := reader.Seek(length+4, io.SeekCurrent); err != nil { // data and CRC
				return err
			}
			continue
		}
		chunk, err := readPart(reader, length)
		if err != nil {
			return err
		}
		if _, err := reader.Seek(4, io.SeekCurrent); err != nil { // the CRC
			return err
		}
		if chunk != nil {
			m.pngText(kind, chunk)
		}
	}
	return nil
}

// pngText takes in one text chunk.
func (m *metaParts) pngText(kind string, chunk []byte) {
	keyword, rest, ok := bytes.Cut(chunk, []byte{0})
	if !ok {
		return
	}
	var text string
	switch kind {
	case "tEXt":
		text = latin1(rest)
	case "zTXt":
		if len(rest) < 1 || rest[0] != 0 {
			return
		}
		inflated, ok := m.inflate(rest[1:])
		if !ok {
			return
		}
		text = latin1(inflated)
	case "iTXt":
		if len(rest) < 2 {
			return
		}
		compressed, method := rest[0], rest[1]
		_, rest, ok = bytes.Cut(rest[2:], []byte{0}) // the language
		if !ok {
			return
		}
		_, rest, ok = bytes.Cut(rest, []byte{0}) // the translated keyword
		if !ok {
			return
		}
		if compressed == 1 {
			if method != 0 {
				return
			}
			if rest, ok = m.inflate(rest); !ok {
				return
			}
		}
		if !utf8.Valid(rest) {
			return
		}
		text = string(rest)
	}
	switch string(keyword) {
	case "XML:com.adobe.xmp":
		m.xmp = parseXMP([]byte(text))
	case "Description":
		m.text.Caption = strings.TrimSpace(text)
	case "Author":
		if author := strings.TrimSpace(text); author != "" {
			m.text.Creator = []string{author}
		}
	case "Copyright":
		m.text.Copyright = strings.TrimSpace(text)
	}
}

// inflate unpacks zlib data up to the limit of a metadata segment, for all compressed chunks of a file together (a
// "bomb" ends there): a PNG may hold 4096 of them, and each unpacked to 1 MB and parsed as XMP before, 4 GB of work
// from 4 MB, while the upload held every save of the editorial server. A chunk after the limit is not read.
func (m *metaParts) inflate(data []byte) ([]byte, bool) {
	left := maxMetaSegment - m.unpacked
	if left <= 0 {
		return nil, false
	}
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, int64(left)))
	m.unpacked += len(out)
	return out, err == nil
}

// ---- WebP -----------------------------------------------------------------------

// webp reads the chunks of a WebP (a RIFF file) for the chunk "XMP ".
func (m *metaParts) webp(reader io.ReadSeeker) error {
	var header [12]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return err
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WEBP" {
		return errNotUnderstood
	}
	for range maxMetaScan {
		var chunkHeader [8]byte
		if _, err := io.ReadFull(reader, chunkHeader[:]); err != nil {
			return err
		}
		size := int64(binary.LittleEndian.Uint32(chunkHeader[4:]))
		padded := size + size%2
		if string(chunkHeader[:4]) != "XMP " {
			if _, err := reader.Seek(padded, io.SeekCurrent); err != nil {
				return err
			}
			continue
		}
		chunk, err := readPart(reader, size)
		if err != nil {
			return err
		}
		if chunk != nil {
			m.xmp = parseXMP(chunk)
		}
		return nil
	}
	return nil
}

// ---- XMP ------------------------------------------------------------------------

// The namespaces of the XMP properties Camus reads.
const (
	nsRDF       = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	nsDC        = "http://purl.org/dc/elements/1.1/"
	nsPhotoshop = "http://ns.adobe.com/photoshop/1.0/"
	nsRights    = "http://ns.adobe.com/xap/1.0/rights/"
	nsIPTCCore  = "http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/"
	nsXML       = "http://www.w3.org/XML/1998/namespace"
)

// xmlNode is an element of an XMP packet, with its attributes, its text and its children.
type xmlNode struct {
	name     xml.Name
	attrs    []xml.Attr
	text     strings.Builder
	children []*xmlNode
}

// parseXMP reads the properties Camus uses from an XMP packet. A property may be written as an attribute of
// rdf:Description or as an element; its value as text, or as an rdf:Alt (one text per language: the default
// language, else the first), rdf:Seq or rdf:Bag (a list) of rdf:li.
func parseXMP(packet []byte) Embedded {
	root := parseXML(packet)
	var out Embedded
	var visit func(node *xmlNode)
	visit = func(node *xmlNode) {
		if node.name.Space == nsRDF && node.name.Local == "Description" {
			for _, a := range node.attrs {
				out.takeXMP(a.Name, []string{a.Value})
			}
			for _, child := range node.children {
				out.takeXMP(child.name, xmpValues(child))
			}
		}
		for _, child := range node.children {
			visit(child)
		}
	}
	visit(root)
	return out
}

// parseXML builds the tree of elements of a document; what cannot be parsed ends it there.
func parseXML(data []byte) *xmlNode {
	root := &xmlNode{}
	stack := []*xmlNode{root}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	for {
		token, err := decoder.Token()
		if err != nil {
			return root
		}
		top := stack[len(stack)-1]
		switch x := token.(type) {
		case xml.StartElement:
			if len(stack) > 64 { // no XMP packet is this deep
				return root
			}
			n := &xmlNode{name: x.Name, attrs: x.Attr}
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if top.text.Len() < maxMetaSegment {
				top.text.Write(x)
			}
		}
	}
}

// xmpValues returns the values of a property element: its text, or the entries of its rdf:Alt (the default language
// first), rdf:Seq or rdf:Bag.
func xmpValues(node *xmlNode) []string {
	for _, container := range node.children {
		if container.name.Space != nsRDF {
			continue
		}
		switch container.name.Local {
		case "Alt", "Seq", "Bag":
			var values []string
			for _, li := range container.children {
				if li.name.Space != nsRDF || li.name.Local != "li" {
					continue
				}
				value := strings.TrimSpace(li.text.String())
				if value == "" {
					continue
				}
				if container.name.Local == "Alt" && attr(li, nsXML, "lang") == "x-default" {
					values = append([]string{value}, values...)
				} else {
					values = append(values, value)
				}
			}
			return values
		}
	}
	if value := strings.TrimSpace(node.text.String()); value != "" {
		return []string{value}
	}
	return nil
}

func attr(n *xmlNode, space, local string) string {
	for _, a := range n.attrs {
		if a.Name.Space == space && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// takeXMP takes in the values of one XMP property, if it is one Camus uses.
func (e *Embedded) takeXMP(name xml.Name, values []string) {
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return
	}
	first := strings.TrimSpace(values[0])
	switch name.Space + name.Local {
	case nsIPTCCore + "AltTextAccessibility":
		e.Alt = first
	case nsDC + "description":
		e.Caption = first
	case nsDC + "creator":
		e.Creator = values
	case nsPhotoshop + "Credit":
		e.Credit = first
	case nsDC + "rights":
		e.Copyright = first
	case nsRights + "UsageTerms":
		e.UsageTerms = first
	case nsDC + "subject":
		e.Keywords = values
	}
}
