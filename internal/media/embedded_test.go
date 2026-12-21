package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const testXMP = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:dc="http://purl.org/dc/elements/1.1/"
    xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
    xmlns:xmpRights="http://ns.adobe.com/xap/1.0/rights/"
    xmlns:Iptc4xmpCore="http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/"
    photoshop:Credit="Photo: Anna Berg / Arts Club">
   <dc:description><rdf:Alt>
     <rdf:li xml:lang="de">Die Bühne beim Sommerfest</rdf:li>
     <rdf:li xml:lang="x-default">The stage at the summer party</rdf:li>
   </rdf:Alt></dc:description>
   <dc:creator><rdf:Seq><rdf:li>Anna Berg</rdf:li></rdf:Seq></dc:creator>
   <dc:rights><rdf:Alt><rdf:li xml:lang="x-default">© 2026 Anna Berg</rdf:li></rdf:Alt></dc:rights>
   <xmpRights:UsageTerms><rdf:Alt><rdf:li xml:lang="x-default">Only for the website of the club</rdf:li></rdf:Alt></xmpRights:UsageTerms>
   <Iptc4xmpCore:AltTextAccessibility><rdf:Alt><rdf:li xml:lang="x-default">Five musicians on a stage in the evening light</rdf:li></rdf:Alt></Iptc4xmpCore:AltTextAccessibility>
   <dc:subject><rdf:Bag><rdf:li>summer party</rdf:li><rdf:li>stage</rdf:li></rdf:Bag></dc:subject>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`

func jpegSegment(marker byte, payload []byte) []byte {
	out := []byte{0xFF, marker, 0, 0}
	binary.BigEndian.PutUint16(out[2:], uint16(len(payload)+2))
	return append(out, payload...)
}

func iimDataset(record, number byte, value string) []byte {
	out := []byte{0x1C, record, number, 0, 0}
	binary.BigEndian.PutUint16(out[3:], uint16(len(value)))
	return append(out, value...)
}

// photoshopBlock wraps IIM data as Photoshop's resource 0x0404, after another resource that has to be skipped.
func photoshopBlock(iim []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString(photoshopSignature)
	// another resource first: id 0x03ED, an empty name (padded), three bytes of data (padded)
	buf.WriteString("8BIM")
	buf.Write([]byte{0x03, 0xED, 0, 0, 0, 0, 0, 3, 'a', 'b', 'c', 0})
	buf.WriteString("8BIM")
	buf.Write([]byte{0x04, 0x04, 0, 0})
	size := make([]byte, 4)
	binary.BigEndian.PutUint32(size, uint32(len(iim)))
	buf.Write(size)
	buf.Write(iim)
	if len(iim)%2 == 1 {
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

func testJPEG(xmp string, iim []byte) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8})
	buf.Write(jpegSegment(0xE0, []byte("JFIF\x00\x01\x02\x00\x00\x01\x00\x01\x00\x00")))
	if xmp != "" {
		buf.Write(jpegSegment(0xE1, append([]byte(xmpSignature), xmp...)))
	}
	if iim != nil {
		buf.Write(jpegSegment(0xED, photoshopBlock(iim)))
	}
	buf.Write(jpegSegment(0xDB, make([]byte, 64)))
	buf.Write(jpegSegment(0xDA, []byte{1, 2, 3}))
	buf.Write([]byte{0x12, 0x34, 0xFF, 0x00, 0x56, 0xFF, 0xD9})
	return buf.Bytes()
}

func pngChunk(kind string, data []byte) []byte {
	out := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(out, uint32(len(data)))
	copy(out[4:], kind)
	out = append(out, data...)
	return append(out, 0, 0, 0, 0) // the CRC is not checked
}

func TestReadEmbeddedJPEG(t *testing.T) {
	iim := bytes.Join([][]byte{
		iimDataset(1, 90, "\x1b%G"),
		iimDataset(2, 120, "Another description"),
		iimDataset(2, 80, "Anna Berg"),
		iimDataset(2, 110, "IIM-Credit"),
		iimDataset(2, 25, "Party"),
	}, nil)
	got := ReadEmbeddedBytes("stage.jpg", testJPEG(testXMP, iim))
	want := Embedded{
		Alt:        "Five musicians on a stage in the evening light",
		Caption:    "The stage at the summer party", // x-default before the other languages, XMP before IIM
		Creator:    []string{"Anna Berg"},
		Credit:     "Photo: Anna Berg / Arts Club", // an attribute of rdf:Description
		Copyright:  "© 2026 Anna Berg",
		UsageTerms: "Only for the website of the club",
		Keywords:   []string{"summer party", "stage"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	meta := got.Meta()
	wantMeta := map[string]any{
		"alt":     "Five musicians on a stage in the evening light",
		"caption": "The stage at the summer party",
		"credit":  "Photo: Anna Berg / Arts Club",
		"license": "© 2026 Anna Berg\nOnly for the website of the club",
		"tags":    []any{"summer party", "stage"},
	}
	if !reflect.DeepEqual(meta, wantMeta) {
		t.Fatalf("meta: got %#v\nwant %#v", meta, wantMeta)
	}
}

func TestReadEmbeddedIIMOnly(t *testing.T) {
	iim := bytes.Join([][]byte{
		iimDataset(2, 5, "Object name"),
		iimDataset(2, 120, "Gro\xdfe B\xfchne"), // ISO 8859-1: not valid UTF-8, no character set declared
		iimDataset(2, 80, "Anna Berg"),
		iimDataset(2, 80, "Ben Kurz"),
		iimDataset(2, 116, "(c) Club"),
		iimDataset(2, 25, "Party"),
		iimDataset(2, 25, "party"),
		iimDataset(2, 25, "Evening"),
	}, nil)
	got := ReadEmbeddedBytes("x.JPEG", testJPEG("", iim))
	if got.Caption != "Große Bühne" {
		t.Errorf("caption %q", got.Caption)
	}
	meta := got.Meta()
	if meta["credit"] != "Anna Berg, Ben Kurz" { // no credit line: the creators
		t.Errorf("credit %q", meta["credit"])
	}
	if meta["license"] != "(c) Club" {
		t.Errorf("license %q", meta["license"])
	}
	if !reflect.DeepEqual(meta["tags"], []any{"Party", "Evening"}) { // repeats that differ in case count once
		t.Errorf("tags %#v", meta["tags"])
	}
	if _, ok := meta["alt"]; ok {
		t.Errorf("alt without a value: %#v", meta)
	}
}

func TestReadEmbeddedPNG(t *testing.T) {
	var itxt bytes.Buffer
	itxt.WriteString("XML:com.adobe.xmp\x00")
	itxt.Write([]byte{1, 0}) // compressed with zlib
	itxt.WriteString("\x00\x00")
	zw := zlib.NewWriter(&itxt)
	_, _ = zw.Write([]byte(testXMP))
	_ = zw.Close()
	var buf bytes.Buffer
	buf.Write(pngSignature)
	buf.Write(pngChunk("IHDR", make([]byte, 13)))
	buf.Write(pngChunk("IDAT", make([]byte, 5000)))
	buf.Write(pngChunk("tEXt", []byte("Author\x00Someone Else")))
	buf.Write(pngChunk("iTXt", itxt.Bytes())) // after the image data, as PNG allows
	buf.Write(pngChunk("IEND", nil))
	got := ReadEmbeddedBytes("a.png", buf.Bytes())
	if got.Alt != "Five musicians on a stage in the evening light" || got.Credit != "Photo: Anna Berg / Arts Club" {
		t.Fatalf("got %+v", got)
	}
	if !reflect.DeepEqual(got.Creator, []string{"Anna Berg"}) { // XMP counts before the text chunk
		t.Errorf("creator %v", got.Creator)
	}

	// Only the standard keywords, as tEXt and zTXt.
	var deflated bytes.Buffer
	deflated.WriteString("Description\x00\x00")
	zw = zlib.NewWriter(&deflated)
	_, _ = zw.Write([]byte("A poster"))
	_ = zw.Close()
	buf.Reset()
	buf.Write(pngSignature)
	buf.Write(pngChunk("tEXt", []byte("Copyright\x00\xa9 Club")))
	buf.Write(pngChunk("zTXt", deflated.Bytes()))
	buf.Write(pngChunk("IEND", nil))
	got = ReadEmbeddedBytes("poster.png", buf.Bytes())
	if got.Caption != "A poster" || got.Copyright != "© Club" {
		t.Errorf("text chunks: %+v", got)
	}
}

func TestReadEmbeddedWebP(t *testing.T) {
	var buf bytes.Buffer
	chunk := func(kind string, data []byte) {
		header := make([]byte, 8)
		copy(header, kind)
		binary.LittleEndian.PutUint32(header[4:], uint32(len(data)))
		buf.Write(header)
		buf.Write(data)
		if len(data)%2 == 1 {
			buf.WriteByte(0)
		}
	}
	buf.WriteString("RIFF\x00\x00\x00\x00WEBP")
	chunk("VP8X", make([]byte, 10))
	chunk("VP8 ", make([]byte, 333))
	chunk("XMP ", []byte(testXMP))
	got := ReadEmbeddedBytes("a.webp", buf.Bytes())
	if got.Caption != "The stage at the summer party" || len(got.Keywords) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestReadEmbeddedNothing(t *testing.T) {
	for name, data := range map[string][]byte{
		"plain.jpg":   testJPEG("", nil),
		"broken.jpg":  []byte("not a jpeg at all"),
		"cut.jpg":     testJPEG(testXMP, nil)[:40], // cut off inside the XMP segment
		"doc.pdf":     []byte("%PDF-1.7 " + testXMP),
		"broken.png":  []byte("\x89PNG\r\n\x1a\n\x00\x00"),
		"empty.webp":  nil,
		"bad-xmp.jpg": testJPEG("<x:xmpmeta><unclosed", nil),
	} {
		if got := ReadEmbeddedBytes(name, data); !got.Empty() {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if (Embedded{}).Meta() == nil || len((Embedded{}).Meta()) != 0 {
		t.Error("no values: an empty map")
	}
}

// The compressed text chunks of a PNG unpack to 1 MB together at most: a chunk after that is not read. A PNG of 100
// chunks, each 1 MB of XMP packed into a kilobyte, unpacked and parsed 100 MB before, 4096 of them 4 GB, while the
// upload held every save of the editorial server. What comes before the limit is read as before.
func TestThePackedTextOfAPNGUnpacksToAMegabyteAtMost(t *testing.T) {
	var bomb bytes.Buffer
	bomb.WriteString("XML:com.adobe.xmp\x00\x01\x00\x00\x00")
	zw := zlib.NewWriter(&bomb)
	_, _ = zw.Write([]byte("<x:xmpmeta xmlns:x='adobe:ns:meta/'>" + strings.Repeat("<a/>", 1<<18) + "</x:xmpmeta>"))
	_ = zw.Close()
	var deflated bytes.Buffer
	deflated.WriteString("Description\x00\x00")
	zw = zlib.NewWriter(&deflated)
	_, _ = zw.Write([]byte("A poster"))
	_ = zw.Close()
	var buf bytes.Buffer
	buf.Write(pngSignature)
	buf.Write(pngChunk("zTXt", deflated.Bytes()))
	for range 100 {
		buf.Write(pngChunk("iTXt", bomb.Bytes()))
	}
	buf.Write(pngChunk("IEND", nil))

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got := ReadEmbeddedBytes("bomb.png", buf.Bytes())
	runtime.ReadMemStats(&after)
	// One megabyte of XMP, parsed, allocates about 90.
	if megabytes := (after.TotalAlloc - before.TotalAlloc) >> 20; megabytes > 200 {
		t.Errorf("%d KB of PNG allocated %d MB", buf.Len()>>10, megabytes)
	}
	if got.Caption != "A poster" {
		t.Errorf("caption %q", got.Caption)
	}
}
