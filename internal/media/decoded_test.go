package media

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"
)

// The variants of an original, made one after another as a publish makes them, decode it once; another version of the
// file is decoded anew.
func TestTheVariantsOfAnOriginalDecodeItOnce(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	photo := jpegImage(400, 300, func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 90, 255} })
	src := memSource(map[string][]byte{"/photo.jpg": photo})
	for _, spec := range []Spec{
		{Width: 16, Format: "jpeg"}, {Width: 32, Format: "jpeg"}, {Width: 64, Format: "webp"},
		{Width: 100, Format: "jpeg", Ratio: Ratio{1, 1}}, {Format: FormatPlaceholder},
	} {
		if _, err := variants.Make(ctx, src, "/photo.jpg", "v1", spec); err != nil {
			t.Fatalf("%+v: %v", spec, err)
		}
	}
	if decodes := variants.decoded.decodes.Load(); decodes != 1 {
		t.Errorf("five variants of one original decoded it %d times, want once", decodes)
	}
	if _, err := variants.Make(ctx, src, "/photo.jpg", "v2", Spec{Width: 16, Format: "jpeg"}); err != nil {
		t.Fatal(err)
	}
	if decodes := variants.decoded.decodes.Load(); decodes != 2 {
		t.Errorf("another version must be decoded anew: %d decodes, want 2", decodes)
	}
}

// The decoded originals: as many as allowed, the one used longest ago going first, none after they were not used for a
// while; an error is not kept; conversions of the same original at the same time decode it once.
func TestDecodedOriginals(t *testing.T) {
	decoded := newDecodedOriginals(1, 30*time.Millisecond)
	picture := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	decodePicture := func() (image.Image, error) { return picture, nil }
	for _, key := range []string{"a|1", "a|1", "b|1", "b|1"} {
		if img, err := decoded.get(key, decodePicture); err != nil || img != picture {
			t.Fatalf("%s: %v %v", key, img, err)
		}
	}
	if decoded.decodes.Load() != 2 || decoded.kept() != 1 {
		t.Errorf("decodes %d, kept %d; want 2 and 1 (a went for b)", decoded.decodes.Load(), decoded.kept())
	}
	time.Sleep(150 * time.Millisecond)
	if decoded.kept() != 0 {
		t.Errorf("an original not used for a while must be let go: %d kept", decoded.kept())
	}

	broken := errors.New("broken")
	for range 2 {
		if _, err := decoded.get("c|1", func() (image.Image, error) { return nil, broken }); !errors.Is(err, broken) {
			t.Fatalf("err = %v", err)
		}
	}
	if decoded.decodes.Load() != 4 {
		t.Errorf("an original that failed must be decoded again: %d decodes, want 4", decoded.decodes.Load())
	}

	together := newDecodedOriginals(2, time.Minute)
	release := make(chan struct{})
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			_, _ = together.get("d|1", func() (image.Image, error) { <-release; return picture, nil })
		})
	}
	for together.kept() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // the second conversion comes and waits for the first
	close(release)
	group.Wait()
	if together.decodes.Load() != 1 {
		t.Errorf("two conversions of one original at the same time decoded it %d times", together.decodes.Load())
	}
	if _, err := newDecodedOriginals(1, time.Minute).get("", decodePicture); err != nil {
		t.Error(err)
	}
}

// A variant made for a release stays out of the memory cache, also when it is read from the directory; one asked for
// with Get goes into it.
func TestMakeKeepsVariantsOutOfTheMemoryCache(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, func(c *Config) { c.Dir = t.TempDir() })
	photo := jpegImage(200, 100, func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 30, 255} })
	src := memSource(map[string][]byte{"/photo.jpg": photo})
	made := Spec{Width: 64, Format: "jpeg"}
	if _, err := variants.Make(ctx, src, "/photo.jpg", "v1", made); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := variants.l1.Get(ctx, variants.key("/photo.jpg", "v1", made)); ok {
		t.Error("a variant made for a release must stay out of the memory cache")
	}
	again, err := variants.Make(ctx, src, "/photo.jpg", "v1", made) // from the directory
	if err != nil || again.Converted {
		t.Fatalf("the variant must come from the directory: %+v %v", again, err)
	}
	if _, ok, _ := variants.l1.Get(ctx, variants.key("/photo.jpg", "v1", made)); ok {
		t.Error("a variant read from the directory for a release must stay out of the memory cache")
	}
	asked := Spec{Width: 32, Format: "jpeg"}
	if _, err := variants.Get(ctx, src, "/photo.jpg", "v1", asked); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := variants.l1.Get(ctx, variants.key("/photo.jpg", "v1", asked)); !ok {
		t.Error("a variant asked for with Get must go into the memory cache")
	}
}

// A variant holds no more memory than its bytes: the buffer it was encoded into grew to more.
func TestEncodedVariantsHoldTheirSize(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	for _, format := range []string{"jpeg", "png", "webp"} {
		data, err := encode(img, format, true, Quality{JPEG: 82, WebP: 78, AVIF: 55})
		if err != nil {
			t.Fatal(err)
		}
		if spare := cap(data) - len(data); spare > len(data)/8+8192 {
			t.Errorf("%s: %d bytes held for %d", format, cap(data), len(data))
		}
	}
}
