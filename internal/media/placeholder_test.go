package media

import (
	"context"
	"encoding/base64"
	"fmt"
	"image/color"
	"net/url"
	"strings"
	"testing"
)

// The placeholder of an image is its average color and a copy a few pixels wide, in the shape of the image as shown
// (turned by its EXIF orientation), kept like a variant; one that lets something through says so, and no address of a
// variant asks for it.
func TestThePlaceholderOfAnImage(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	halves := func(x, _ int) color.Color { // red on the left, blue on the right
		if x < 40 {
			return color.RGBA{R: 255, A: 255}
		}
		return color.RGBA{B: 255, A: 255}
	}
	src := memSource(map[string][]byte{
		"/m/wide.jpg":   jpegImage(80, 20, halves),
		"/m/turned.jpg": withEXIF(jpegImage(80, 20, halves), 6), // shown 20 × 80
		"/m/clear.png": pngImage(30, 30, func(x, _ int) color.NRGBA {
			if x < 15 {
				return color.NRGBA{G: 200, A: 255}
			}
			return color.NRGBA{}
		}),
	})
	spec := Spec{Format: FormatPlaceholder}
	if spec.Name() != "placeholder.json" {
		t.Errorf("its name in a release: %s", spec.Name())
	}
	read := func(resourcePath string) *Placeholder {
		t.Helper()
		made, err := variants.Get(ctx, src, resourcePath, "", spec)
		if err != nil || made.ContentType != "application/json" {
			t.Fatalf("%s: %v %+v", resourcePath, err, made)
		}
		placeholder, err := ParsePlaceholder(made.Data)
		if err != nil {
			t.Fatal(err)
		}
		prefix := "data:image/webp;base64,"
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(placeholder.Image, prefix))
		if !strings.HasPrefix(placeholder.Image, prefix) || err != nil || len(placeholder.Image) > 600 {
			t.Fatalf("%s: the tiny copy %q", resourcePath, placeholder.Image)
		}
		size, format := decodeSize(t, data)
		t.Logf("%s: %+v, %d×%d %s", resourcePath, placeholder, size.Width, size.Height, format)
		return placeholder
	}

	wide := read("/m/wide.jpg")
	if !wide.Opaque || !purplish(t, wide.Color) {
		t.Errorf("the average of red and blue: %+v", wide)
	}
	cfg, _ := decodeSize(t, tinyOf(t, wide))
	if cfg.Width != 12 || cfg.Height != 3 {
		t.Errorf("a copy 12 pixels wide in the shape of the image: %d×%d", cfg.Width, cfg.Height)
	}
	if cfg, _ := decodeSize(t, tinyOf(t, read("/m/turned.jpg"))); cfg.Width != 3 || cfg.Height != 12 {
		t.Errorf("turned as shown: %d×%d", cfg.Width, cfg.Height)
	}
	if clear := read("/m/clear.png"); clear.Opaque || clear.Color != "#00c800" {
		t.Errorf("half of it lets everything through: %+v", clear)
	}
	again, err := variants.Get(ctx, src, "/m/wide.jpg", "", spec)
	if err != nil || again.Converted {
		t.Errorf("made once, then kept: %v %+v", err, again)
	}
	if _, wanted, err := variants.Parse(url.Values{"fmt": {FormatPlaceholder}}, "/m/wide.jpg", ""); wanted && err == nil {
		t.Error("no address asks for the placeholder")
	}
}

// tinyOf is the tiny copy of a placeholder, as an image.
func tinyOf(t *testing.T, placeholder *Placeholder) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(placeholder.Image, "data:image/webp;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// purplish says whether a color #rrggbb is about half red and half blue.
func purplish(t *testing.T, hex string) bool {
	t.Helper()
	var r, g, b int
	if n, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); n != 3 || err != nil {
		t.Fatalf("%q: %v", hex, err)
	}
	near := func(value, want int) bool { return value > want-40 && value < want+40 }
	return near(r, 128) && g < 40 && near(b, 128)
}
