package media

import (
	"bytes"
	"image"
	"runtime"
	"testing"

	"github.com/gen2brain/avif"
)

// The AVIF encoder keeps the memory of its WebAssembly module outside the heap of Go (see third_party/README.md):
// encoding a photo allocates little more than the photo. In the heap, the module's memory grew in many steps, each a
// new slice and a copy, and one encoding allocated a hundred megabytes.
func TestAVIFEncodingKeepsItsMemoryOutOfTheHeap(t *testing.T) {
	if avif.Dynamic() == nil {
		t.Skip("the libavif of the system encodes")
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("the memory of the module is mapped from the system on Linux and macOS only")
	}
	img := testPhoto(1280, 853)
	quality := Quality{JPEG: 82, WebP: 78, AVIF: 55}
	if _, err := encode(img, "avif", true, quality); err != nil { // the module is compiled once, at the first
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	data, err := encode(img, "avif", true, quality)
	runtime.ReadMemStats(&after)
	if err != nil || len(data) == 0 {
		t.Fatalf("%d bytes, %v", len(data), err)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("encoding %dx%d as AVIF allocated %d MB of the heap", 1280, 853, allocated>>20)
	if limit := uint64(len(img.Pix)) * 4; allocated > limit {
		t.Errorf("encoding allocated %d MB of the heap, more than %d MB", allocated>>20, limit>>20)
	}
}

// An AVIF decodes to pixels of its own: the decoder copies them out of the memory of its module, which goes back to the
// system when the module is closed, before the image is read.
func TestAnAVIFDecodesToPixelsOfItsOwn(t *testing.T) {
	if avif.Dynamic() == nil {
		t.Skip("the libavif of the system decodes")
	}
	img := testPhoto(320, 200)
	data, err := encode(img, "avif", false, Quality{JPEG: 82, WebP: 78, AVIF: 90})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decode(bytes.NewReader(data), "avif")
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	bright := 0
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ { // reading pixels the module had freed ended the program with a fault
			if red, _, _, _ := decoded.At(x, y).RGBA(); red > 0x8000 {
				bright++
			}
		}
	}
	if bright == 0 {
		t.Error("the decoded image has no bright pixel")
	}
}

// testPhoto is an image with the detail of a photo: smooth gradients and some noise, which an encoder has to work for.
func testPhoto(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	seed := uint32(1)
	for i := 0; i < len(img.Pix); i += 4 {
		seed = seed*1664525 + 1013904223
		x, y := (i/4)%width, (i/4)/width
		img.Pix[i] = uint8(x*255/width) ^ uint8(seed>>28)
		img.Pix[i+1] = uint8(y*255/height) ^ uint8(seed>>26)
		img.Pix[i+2] = uint8((x+y)/7) ^ uint8(seed>>29)
		img.Pix[i+3] = 255
	}
	return img
}
