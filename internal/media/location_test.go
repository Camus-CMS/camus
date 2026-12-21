package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exifWithGPS is EXIF data (little-endian TIFF) with an orientation in IFD0 and a GPS IFD holding a latitude (three
// RATIONALs, stored outside the entry) and its reference ("N").
func exifWithGPS() []byte {
	order := binary.LittleEndian
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8)) // IFD0 at 8
	// IFD0: 2 entries → 2 + 24 + 4 = 30 bytes, ends at 38
	_ = binary.Write(&tiff, order, uint16(2))
	writeEntry := func(tag, typ uint16, count, value uint32) {
		_ = binary.Write(&tiff, order, tag)
		_ = binary.Write(&tiff, order, typ)
		_ = binary.Write(&tiff, order, count)
		_ = binary.Write(&tiff, order, value)
	}
	writeEntry(0x0112, 3, 1, 1)  // orientation 1
	writeEntry(0x8825, 4, 1, 38) // GPS IFD at 38
	_ = binary.Write(&tiff, order, uint32(0))
	// GPS IFD at 38: 2 entries → 2 + 24 + 4 = 30 bytes, values at 68
	_ = binary.Write(&tiff, order, uint16(2))
	writeEntry(0x0001, 2, 2, uint32('N'))     // LatitudeRef "N\0" (in the entry)
	writeEntry(0x0002, 5, 3, 68)              // Latitude: 3 rationals at 68
	_ = binary.Write(&tiff, order, uint32(0)) // next IFD
	for _, v := range []uint32{52, 1, 7, 1, 1234, 100} {
		_ = binary.Write(&tiff, order, v)
	}
	return tiff.Bytes()
}

const gpsXMP = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:exif="http://ns.adobe.com/exif/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/"
 exif:GPSLatitude="52,7.34N" exif:GPSLongitude='7,59.1E'>
<exif:GPSAltitude>12/1</exif:GPSAltitude><exif:GPSMapDatum/>
<dc:description><rdf:Alt><rdf:li xml:lang="x-default">The stage</rdf:li></rdf:Alt></dc:description>
</rdf:Description></rdf:RDF></x:xmpmeta>`

func stripFile(t *testing.T, name string, data []byte) ([]byte, bool) {
	t.Helper()
	filePath := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(filePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filePath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	removed, err := StripLocation(name, file, int64(len(data)))
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(filePath)
	if len(out) != len(data) {
		t.Fatalf("the length changed: %d → %d", len(data), len(out))
	}
	return out, removed
}

// locationJPEG is a JPEG with a location in its EXIF and its XMP.
func locationJPEG() []byte {
	canvas := image.NewRGBA(image.Rect(0, 0, 4, 4))
	canvas.Set(1, 1, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	_ = jpeg.Encode(&encoded, canvas, nil)
	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8})
	jpg.Write(jpegSegment(0xE1, append([]byte("Exif\x00\x00"), exifWithGPS()...)))
	jpg.Write(jpegSegment(0xE1, append([]byte(xmpSignature), gpsXMP...)))
	jpg.Write(encoded.Bytes()[2:])
	return jpg.Bytes()
}

// locationPNG is a PNG with a location in its chunks eXIf and iTXt, with their checksums.
func locationPNG() []byte {
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, image.NewGray(image.Rect(0, 0, 2, 2)))
	chunkWithCRC := func(kind string, data []byte) []byte {
		out := make([]byte, 8, 12+len(data))
		binary.BigEndian.PutUint32(out, uint32(len(data)))
		copy(out[4:], kind)
		out = append(out, data...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
	}
	iend := bytes.LastIndex(encoded.Bytes(), []byte("IEND")) - 4
	var pngData bytes.Buffer
	pngData.Write(encoded.Bytes()[:iend])
	pngData.Write(chunkWithCRC("eXIf", exifWithGPS()))
	pngData.Write(chunkWithCRC("iTXt", append([]byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"), gpsXMP...)))
	pngData.Write(encoded.Bytes()[iend:])
	return pngData.Bytes()
}

// locationWebP is a WebP with a location in its chunks EXIF and XMP.
func locationWebP() []byte {
	var webp bytes.Buffer
	chunk := func(kind string, data []byte) {
		webp.WriteString(kind)
		_ = binary.Write(&webp, binary.LittleEndian, uint32(len(data)))
		webp.Write(data)
		if len(data)%2 == 1 {
			webp.WriteByte(0)
		}
	}
	webp.WriteString("RIFF\x00\x00\x00\x00WEBP")
	chunk("VP8 ", make([]byte, 21))
	chunk("EXIF", exifWithGPS())
	chunk("XMP ", []byte(gpsXMP))
	return webp.Bytes()
}

func TestStripLocationFromAJPEG(t *testing.T) {
	out, removed := stripFile(t, "photo.jpg", locationJPEG())
	if !removed {
		t.Fatal("there was a location")
	}
	if bytes.Contains(out, []byte("GPSLatitude")) || bytes.Contains(out, []byte("52,7.34N")) || bytes.Contains(out, []byte("GPSAltitude")) {
		t.Error("the GPS properties of the XMP are still there")
	}
	tiff := out[bytes.Index(out, []byte("Exif\x00\x00"))+6:]
	if count := binary.LittleEndian.Uint16(tiff[38:]); count != 0 {
		t.Errorf("the GPS IFD counts %d entries", count)
	}
	if !bytes.Equal(tiff[68:68+24], make([]byte, 24)) {
		t.Error("the latitude is still in the file")
	}
	if binary.LittleEndian.Uint16(tiff[10:]) != 0x0112 {
		t.Error("the rest of IFD0 stays")
	}
	if got := ReadEmbeddedBytes("photo.jpg", out); got.Caption != "The stage" {
		t.Errorf("the rest of the XMP stays readable: %+v", got)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Errorf("the picture stays a picture: %v", err)
	}
	if _, removed := stripFile(t, "photo.jpg", out); removed {
		t.Error("a second time there is nothing left")
	}
}

func TestStripLocationFromAPNGAndAWebP(t *testing.T) {
	out, removed := stripFile(t, "graphic.png", locationPNG())
	if !removed || bytes.Contains(out, []byte("GPSLatitude")) {
		t.Fatalf("png: %v", removed)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Errorf("the checksums of the changed chunks are right: %v", err)
	}

	out, removed = stripFile(t, "picture.webp", locationWebP())
	if !removed || bytes.Contains(out, []byte("GPSLongitude")) || !strings.Contains(string(out), "The stage") {
		t.Errorf("webp: %v", removed)
	}
}

func TestStripLocationLeavesTheRestAlone(t *testing.T) {
	for name, data := range map[string][]byte{
		"without.jpg": testJPEG(testXMP, nil),
		"broken.jpg":  []byte("not a jpeg"),
		"doc.pdf":     []byte("%PDF-1.4 exif:GPSLatitude=\"1\""),
	} {
		out, removed := stripFile(t, name, data)
		if removed || !bytes.Equal(out, data) {
			t.Errorf("%s changed", name)
		}
	}
}

func TestParseSize(t *testing.T) {
	for text, want := range map[string]int64{
		"": 0, "1048576": 1 << 20, "500MB": 500e6, "5 GB": 5e9, "1.5GiB": 3 << 29, "2kib": 2048,
	} {
		if got, err := ParseSize(text); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"5 Gigabyte", "-1MB", "MB", "1e400GB"} {
		if _, err := ParseSize(text); err == nil {
			t.Errorf("%q is no size", text)
		}
	}
	if FormatSize(1_234_567) != "1.2 MB" || FormatSize(512) != "512 B" || FormatSize(5e9) != "5.0 GB" {
		t.Error("FormatSize")
	}
}
