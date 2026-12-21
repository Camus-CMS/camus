package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestAnImageIsEditedIntoANewOne(t *testing.T) {
	// 200x100: the left half red, the right half blue.
	halves := pngImage(200, 100, func(x, _ int) color.NRGBA {
		if x < 100 {
			return color.NRGBA{255, 0, 0, 255}
		}
		return color.NRGBA{0, 0, 255, 255}
	})
	edit := func(e Edit) ([]byte, Info, error) { return ApplyEdit(bytes.NewReader(halves), e, 1<<30) }

	// The right half, shrunk to half its size, stays a PNG.
	data, info, err := edit(Edit{Crop: image.Rect(100, 0, 200, 100), Width: 50, Height: 50})
	if err != nil || info.Format != "png" || info.Width != 50 || info.Height != 50 {
		t.Fatalf("the right half: %+v %v", info, err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 50 || img.Bounds().Dy() != 50 {
		t.Fatalf("a PNG of 50 × 50: %v %v", img.Bounds(), err)
	}
	if c := color.NRGBAModel.Convert(img.At(25, 25)).(color.NRGBA); c.B < 250 || c.R > 5 {
		t.Errorf("the right half is blue: %v", c)
	}
	// Another format; JPEG is lossy, WebP of a graphic stays lossless.
	if data, info, err := edit(Edit{Crop: image.Rect(0, 0, 100, 100), Width: 100, Height: 100, Format: "jpeg"}); err != nil ||
		info.Format != "jpeg" || !info.Lossy || !bytes.HasPrefix(data, []byte{0xFF, 0xD8}) {
		t.Errorf("as JPEG: %+v %v", info, err)
	}
	if data, info, err := edit(Edit{Crop: image.Rect(0, 0, 100, 100), Width: 40, Height: 40, Format: "webp"}); err != nil ||
		info.Lossy || string(data[12:16]) != "VP8L" {
		t.Errorf("a graphic as WebP stays lossless: %+v %v", info, err)
	}
	// A size like 1200 × 630 needs a pixel of leeway: 199 × 99 of a part of 200 × 100 keeps its proportions.
	if _, _, err := edit(Edit{Crop: image.Rect(0, 0, 200, 100), Width: 199, Height: 99}); err != nil {
		t.Errorf("a pixel of rounding: %v", err)
	}
	for what, odd := range map[string]Edit{
		"outside":      {Crop: image.Rect(150, 0, 250, 100), Width: 50, Height: 50},
		"empty":        {Crop: image.Rect(10, 10, 10, 50), Width: 1, Height: 1},
		"enlarged":     {Crop: image.Rect(0, 0, 100, 100), Width: 200, Height: 200},
		"out of shape": {Crop: image.Rect(0, 0, 100, 100), Width: 100, Height: 50},
		"no size":      {Crop: image.Rect(0, 0, 100, 100)},
		"not offered":  {Crop: image.Rect(0, 0, 100, 100), Width: 10, Height: 10, Format: "avif"},
	} {
		if _, _, err := edit(odd); !errors.Is(err, ErrBadEdit) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, _, err := ApplyEdit(bytes.NewReader(halves), Edit{Crop: image.Rect(0, 0, 10, 10), Width: 10, Height: 10}, 100); !errors.Is(err, ErrUnsupported) {
		t.Errorf("larger than the pixel limit: %v", err)
	}
}

// The part is given in the image as it is displayed: a photo stored on its side is cut where the editor saw it.
func TestTheEditOfARotatedPhoto(t *testing.T) {
	// Stored 160x80, left half red, right half blue; orientation 6 shows it 80x160, red on top, blue at the bottom.
	raw := jpegImage(160, 80, func(x, _ int) color.Color {
		if x < 80 {
			return color.RGBA{255, 0, 0, 255}
		}
		return color.RGBA{0, 0, 255, 255}
	})
	data, info, err := ApplyEdit(bytes.NewReader(withEXIF(raw, 6)), Edit{Crop: image.Rect(0, 80, 80, 160), Width: 40, Height: 40}, 1<<30)
	if err != nil || info.Width != 40 || info.Height != 40 || info.Orientation != 1 {
		t.Fatalf("the lower half as displayed: %+v %v", info, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 40 {
		t.Fatalf("%v %v", img.Bounds(), err)
	}
	if r, _, b, _ := img.At(20, 20).RGBA(); b>>8 < 200 || r>>8 > 60 {
		t.Errorf("the lower half of the displayed photo is blue: r=%d b=%d", r>>8, b>>8)
	}
	if EditFormat(Info{Format: "gif"}, "") != "png" || EditFormat(Info{Format: "jpeg"}, "") != "jpeg" ||
		EditFormat(Info{Format: "png"}, "jpg") != "jpeg" || EditFormat(Info{Format: "png"}, "tiff") != "" {
		t.Error("EditFormat")
	}
}

// A turn after the EXIF orientation is one orientation: turning the displayed image gives what the composed
// orientation makes of the stored one, for all eight of each.
func TestTurnsComposeWithTheEXIFOrientation(t *testing.T) {
	const w, h = 5, 3
	stored := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			stored.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	for exif := 1; exif <= 8; exif++ {
		for _, rotate := range []int{0, 90, 180, 270, -90} {
			for _, mirror := range []bool{false, true} {
				turn, ok := TurnOrientation(rotate, mirror)
				if !ok {
					t.Fatalf("%d° is a quarter turn", rotate)
				}
				want := orientImage(orientImage(stored, exif), turn)
				got := orientImage(stored, then(exif, turn))
				if !bytes.Equal(want.Pix, got.Pix) || want.Bounds() != got.Bounds() {
					t.Errorf("EXIF %d, then %d° mirrored=%v: not the same image", exif, rotate, mirror)
				}
			}
		}
	}
	if _, ok := TurnOrientation(45, false); ok {
		t.Error("45° is no quarter turn")
	}
	if code, _ := TurnOrientation(90, false); code != 6 {
		t.Errorf("a quarter turn clockwise is orientation 6, not %d", code)
	}
	// A point on the left edge lies on the top edge after a quarter turn clockwise, and on the right one mirrored.
	if p := TurnPoint(Focus{0, 50}, 6); p != (Focus{50, 0}) {
		t.Errorf("turned: %v", p)
	}
	if code, _ := TurnOrientation(0, true); TurnPoint(Focus{10, 20}, code) != (Focus{90, 20}) {
		t.Error("mirrored")
	}
}

func TestATurnedEdit(t *testing.T) {
	// 200x100: the left half red, the right half blue. A quarter turn clockwise puts red on top: 100 × 200.
	halves := pngImage(200, 100, func(x, _ int) color.NRGBA {
		if x < 100 {
			return color.NRGBA{255, 0, 0, 255}
		}
		return color.NRGBA{0, 0, 255, 255}
	})
	data, info, err := ApplyEdit(bytes.NewReader(halves),
		Edit{Rotate: 90, Crop: image.Rect(0, 0, 100, 100), Width: 50, Height: 50}, 1<<30)
	if err != nil || info.Width != 50 {
		t.Fatalf("%+v %v", info, err)
	}
	img, _ := png.Decode(bytes.NewReader(data))
	if c := color.NRGBAModel.Convert(img.At(25, 25)).(color.NRGBA); c.R < 250 {
		t.Errorf("the top of the turned image is red: %v", c)
	}
	if _, _, err := ApplyEdit(bytes.NewReader(halves),
		Edit{Rotate: 90, Crop: image.Rect(0, 0, 200, 100), Width: 200, Height: 100}, 1<<30); !errors.Is(err, ErrBadEdit) {
		t.Errorf("turned, the image is 100 wide: %v", err)
	}
	if _, _, err := ApplyEdit(bytes.NewReader(halves), Edit{Rotate: 45, Crop: image.Rect(0, 0, 10, 10), Width: 10, Height: 10}, 1<<30); !errors.Is(err, ErrBadEdit) {
		t.Errorf("45°: %v", err)
	}
}
