package server_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// jpegWithOrientation returns a JPEG whose pixels are width x height as stored and which carries an EXIF orientation
// tag. Orientation 6 means "rotate 90° clockwise to display", so a stored 900x1600 portrait is displayed as 1600x900
// landscape.
func jpegWithOrientation(t *testing.T, width, height int, orientation uint16) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.Set(x, y, color.RGBA{R: uint8(x * 255 / width), G: uint8(y * 255 / height), B: 160, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, canvas, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	// A minimal little-endian TIFF block with a single entry: tag 0x0112 (Orientation), type SHORT, count 1.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(tiff[18:], orientation)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	withExif := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	withExif = binary.BigEndian.AppendUint16(withExif, uint16(len(segment)+2))
	withExif = append(withExif, segment...)
	return append(withExif, encoded.Bytes()[2:]...) // everything after the JPEG start marker
}
