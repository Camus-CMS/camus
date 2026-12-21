package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/webp"

	"github.com/camus-cms/camus/internal/resource"
)

func testConfig() Config {
	c := DefaultConfig()
	c.Widths = []int{16, 32, 64, 100, 200}
	return c
}

func newVariants(t *testing.T, mod func(*Config)) *Variants {
	t.Helper()
	c := testConfig()
	if mod != nil {
		mod(&c)
	}
	v, err := NewVariants(c)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func jpegImage(w, h int, fill func(x, y int) color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, fill(x, y))
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 95})
	return b.Bytes()
}

func pngImage(w, h int, fill func(x, y int) color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, fill(x, y))
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// withEXIF inserts an APP1 segment with Orientation after the SOI marker of a JPEG file.
func withEXIF(jpg []byte, orientation uint16) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(tiff[18:], orientation)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func memSource(files map[string][]byte) resource.Driver { return resource.NewMem(files) }

func decodeSize(t *testing.T, data []byte) (image.Config, string) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("result is not a decodable image: %v", err)
	}
	return cfg, format
}

func TestParse(t *testing.T) {
	variants := newVariants(t, nil)
	query := func(s string) url.Values { x, _ := url.ParseQuery(s); return x }
	type want struct {
		wanted    bool
		spec      Spec
		negotiate bool
		bad       bool
	}
	for _, tc := range []struct {
		name, query, path, accept string
		want                      want
	}{
		{"nothing", "", "/a.jpg", "", want{}},
		{"only v and release are ignored", "v=abc&release=r1", "/a.jpg", "", want{}},
		{"width", "w=64", "/a.jpg", "", want{wanted: true, spec: Spec{Width: 64, Format: "jpeg"}}},
		{"png without webp support", "w=64", "/a.png", "image/png", want{wanted: true, spec: Spec{Width: 64, Format: "png"}, negotiate: true}},
		{"png with webp support", "w=64", "/a.png", "image/avif,image/webp,*/*", want{wanted: true, spec: Spec{Width: 64, Format: "webp"}, negotiate: true}},
		{"jpeg stays jpeg even with webp", "w=64", "/a.jpg", "image/webp", want{wanted: true, spec: Spec{Width: 64, Format: "jpeg"}}},
		{"explicit format", "w=32&fmt=webp", "/a.jpg", "", want{wanted: true, spec: Spec{Width: 32, Format: "webp"}}},
		{"jpg alias", "w=32&fmt=JPG", "/a.png", "", want{wanted: true, spec: Spec{Width: 32, Format: "jpeg"}}},
		{"format only, same as source: original", "fmt=jpeg", "/a.jpg", "", want{}},
		{"format only, conversion", "fmt=webp", "/a.png", "", want{wanted: true, spec: Spec{Width: 0, Format: "webp"}}},
		{"width not in the whitelist", "w=65", "/a.jpg", "", want{bad: true}},
		{"width zero", "w=0", "/a.jpg", "", want{bad: true}},
		{"huge width", "w=99999", "/a.jpg", "", want{bad: true}},
		{"not a number", "w=abc", "/a.jpg", "", want{bad: true}},
		{"unknown format", "w=64&fmt=gif", "/a.jpg", "", want{bad: true}},
		{"svg ignores everything", "w=65&fmt=zzz", "/a.svg", "", want{}},
		{"video ignores everything", "w=64", "/a.mp4", "", want{}},
	} {
		req, wanted, err := variants.Parse(query(tc.query), tc.path, tc.accept)
		if (err != nil) != tc.want.bad || (err != nil && !errors.Is(err, ErrBadSpec)) {
			t.Errorf("%s: err = %v, want bad=%v", tc.name, err, tc.want.bad)
			continue
		}
		if wanted != tc.want.wanted || (wanted && (req.Spec != tc.want.spec || req.Negotiated != tc.want.negotiate)) {
			t.Errorf("%s: got wanted=%v %+v, want %+v", tc.name, wanted, req, tc.want)
		}
	}
	// Formats can be switched off.
	nov := newVariants(t, func(c *Config) { c.Formats = []string{"jpeg", "png"} })
	if _, _, err := nov.Parse(query("w=16&fmt=webp"), "/a.png", ""); !errors.Is(err, ErrBadSpec) {
		t.Errorf("webp disabled: %v", err)
	}
	if req, _, _ := nov.Parse(query("w=16"), "/a.png", "image/webp"); req.Spec.Format != "png" || req.Negotiated {
		t.Errorf("without webp, png stays png and nothing is negotiated: %+v", req)
	}
	if variants.SnapWidth(40) != 64 || variants.SnapWidth(64) != 64 || variants.SnapWidth(5) != 16 || variants.SnapWidth(5000) != 200 {
		t.Error("SnapWidth: smallest allowed width >= requested, else the largest")
	}
}

func TestResizeKeepsAspectAndNeverUpscales(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	src := memSource(map[string][]byte{"/a.jpg": jpegImage(400, 300, func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 90, 255} })})
	for _, tc := range []struct{ w, wantW, wantH int }{{100, 100, 75}, {32, 32, 24}, {16, 16, 12}} {
		got, err := variants.Get(ctx, src, "/a.jpg", "v1", Spec{Width: tc.w, Format: "jpeg"})
		if err != nil || got.Original {
			t.Fatalf("w=%d: %v %+v", tc.w, err, got)
		}
		cfg, format := decodeSize(t, got.Data)
		if cfg.Width != tc.wantW || cfg.Height != tc.wantH || format != "jpeg" || got.ContentType != "image/jpeg" {
			t.Errorf("w=%d: got %dx%d %s", tc.w, cfg.Width, cfg.Height, format)
		}
	}
	// Wider than the original: no upscaling. In the same format that is a no-op ("original") …
	small := memSource(map[string][]byte{"/s.jpg": jpegImage(50, 40, func(_, _ int) color.Color { return color.White })})
	if got, err := variants.Get(ctx, small, "/s.jpg", "v1", Spec{Width: 200, Format: "jpeg"}); err != nil || !got.Original {
		t.Errorf("same format and no downscale must yield the original: %v %+v", err, got)
	}
	// … with a change of format it stays at the original size.
	p := memSource(map[string][]byte{"/s.png": pngImage(50, 40, func(_, _ int) color.NRGBA { return color.NRGBA{200, 0, 0, 255} })})
	got, err := variants.Get(ctx, p, "/s.png", "v1", Spec{Width: 200, Format: "webp"})
	if err != nil || got.Original {
		t.Fatal(err)
	}
	if cfg, format := decodeSize(t, got.Data); format != "webp" || cfg.Width != 50 || cfg.Height != 40 {
		t.Errorf("png->webp keeps the size: %dx%d %s", cfg.Width, cfg.Height, format)
	}
}

func TestTransparencyAndFormats(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	pngSrc := memSource(map[string][]byte{"/t.png": pngImage(64, 64, func(x, _ int) color.NRGBA {
		if x < 32 {
			return color.NRGBA{255, 0, 0, 0} // transparent
		}
		return color.NRGBA{0, 0, 255, 255}
	})})
	alphaAt := func(data []byte, format string, x, y int) uint8 {
		var img image.Image
		var err error
		switch format {
		case "png":
			img, err = png.Decode(bytes.NewReader(data))
		case "webp":
			img, err = webp.Decode(bytes.NewReader(data))
		}
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, a := img.At(x, y).RGBA()
		return uint8(a >> 8)
	}
	for _, format := range []string{"png", "webp"} {
		got, err := variants.Get(ctx, pngSrc, "/t.png", "v1", Spec{Width: 32, Format: format})
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if a := alphaAt(got.Data, format, 4, 16); a > 8 {
			t.Errorf("%s: transparent area must stay transparent, alpha=%d", format, a)
		}
		if a := alphaAt(got.Data, format, 28, 16); a < 247 {
			t.Errorf("%s: opaque area must stay opaque, alpha=%d", format, a)
		}
	}
	// JPEG has no transparency: it is laid onto white, not black.
	got, err := variants.Get(ctx, pngSrc, "/t.png", "v1", Spec{Width: 32, Format: "jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(got.Data))
	if r, g, b, _ := img.At(4, 16).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("transparent area must be white in JPEG, got %d,%d,%d", r>>8, g>>8, b>>8)
	}
	// The result contains no EXIF data (e.g. GPS positions).
	jpgWithExif := withEXIF(jpegImage(64, 64, func(_, _ int) color.Color { return color.Black }), 1)
	got, err = variants.Get(ctx, memSource(map[string][]byte{"/e.jpg": jpgWithExif}), "/e.jpg", "v1", Spec{Width: 32, Format: "jpeg"})
	if err != nil || bytes.Contains(got.Data, []byte("Exif")) {
		t.Errorf("variants must not carry EXIF: %v", err)
	}
}

// For every EXIF orientation: where do the top left and top right corner of the original end up?
func TestOrientImageAllEightCases(t *testing.T) {
	const width, height = 3, 2
	src := image.NewNRGBA(image.Rect(0, 0, width, height))
	tl, tr, bl, br := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 255, 0, 255}, color.NRGBA{0, 0, 255, 255}, color.NRGBA{255, 255, 0, 255}
	src.SetNRGBA(0, 0, tl)
	src.SetNRGBA(width-1, 0, tr)
	src.SetNRGBA(0, height-1, bl)
	src.SetNRGBA(width-1, height-1, br)
	// Expected position (as a corner of the display) of the original corners top left / top right.
	corner := map[int][2]string{
		1: {"tl", "tr"}, 2: {"tr", "tl"}, 3: {"br", "bl"}, 4: {"bl", "br"},
		5: {"tl", "bl"}, 6: {"tr", "br"}, 7: {"br", "tr"}, 8: {"bl", "tl"},
	}
	for orientation := 1; orientation <= 8; orientation++ {
		out := orientImage(src, orientation)
		ow, oh := out.Bounds().Dx(), out.Bounds().Dy()
		if (orientation >= 5) != (ow == height && oh == width) || (orientation < 5 && (ow != width || oh != height)) {
			t.Errorf("orientation %d: unexpected size %dx%d", orientation, ow, oh)
			continue
		}
		at := map[string]color.NRGBA{"tl": out.NRGBAAt(0, 0), "tr": out.NRGBAAt(ow-1, 0), "bl": out.NRGBAAt(0, oh-1), "br": out.NRGBAAt(ow-1, oh-1)}
		if at[corner[orientation][0]] != tl || at[corner[orientation][1]] != tr {
			t.Errorf("orientation %d: original top-left should be at %s and top-right at %s; corners=%v", orientation, corner[orientation][0], corner[orientation][1], at)
		}
	}
}

func TestEXIFOrientationEndToEnd(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	// 100x50: left half red, right half blue; orientation 6 = 90° clockwise → display 50x100, red on top, blue at the
	// bottom.
	raw := jpegImage(100, 50, func(x, _ int) color.Color {
		if x < 50 {
			return color.RGBA{255, 0, 0, 255}
		}
		return color.RGBA{0, 0, 255, 255}
	})
	src := memSource(map[string][]byte{"/photo.jpg": withEXIF(raw, 6)})

	in, err := variants.Info(ctx, src, "/photo.jpg", "v1")
	if err != nil || in.Width != 50 || in.Height != 100 || in.Orientation != 6 || in.Format != "jpeg" {
		t.Fatalf("Info must report the displayed size: %+v %v", in, err)
	}
	got, err := variants.Get(ctx, src, "/photo.jpg", "v1", Spec{Width: 32, Format: "jpeg"})
	if err != nil || got.Original {
		t.Fatalf("a rotated photo is never delivered as the original: %v", err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(got.Data))
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 64 {
		t.Fatalf("display width 32 expected, got %v", b)
	}
	top, _ := img.At(16, 8).(color.YCbCr), 0
	_ = top
	r1, _, b1, _ := img.At(16, 8).RGBA()
	r2, _, b2, _ := img.At(16, 56).RGBA()
	if !(r1>>8 > 200 && b1>>8 < 60) || !(b2>>8 > 200 && r2>>8 < 60) {
		t.Errorf("top must be red and bottom blue after the rotation: top=(%d,%d) bottom=(%d,%d)", r1>>8, b1>>8, r2>>8, b2>>8)
	}
	// Without EXIF it stays landscape.
	plain := memSource(map[string][]byte{"/p.jpg": raw})
	if in, _ := variants.Info(ctx, plain, "/p.jpg", "v1"); in.Width != 100 || in.Height != 50 {
		t.Errorf("without EXIF: %+v", in)
	}
}

func TestLimitsAndUnsupported(t *testing.T) {
	ctx := context.Background()
	v := newVariants(t, func(c *Config) { c.MaxPixels = 1000 })
	big := memSource(map[string][]byte{"/big.jpg": jpegImage(100, 100, func(_, _ int) color.Color { return color.White })})
	if _, err := v.Get(ctx, big, "/big.jpg", "v1", Spec{Width: 32, Format: "jpeg"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("pixel limit: %v", err)
	}
	if v.Generated() != 0 {
		t.Error("nothing may be decoded beyond the limit")
	}
	v2 := newVariants(t, nil)
	var anim bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	_ = gif.EncodeAll(&anim, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}})
	still := bytes.Buffer{}
	_ = gif.Encode(&still, frame, nil)
	src := memSource(map[string][]byte{
		"/anim.gif": anim.Bytes(), "/still.gif": still.Bytes(),
		"/broken.jpg": []byte("\xff\xd8\xff\xe0 broken"), "/text.png": []byte("no picture"),
	})
	for _, p := range []string{"/anim.gif", "/broken.jpg", "/text.png"} {
		if _, err := v2.Get(ctx, src, p, "v1", Spec{Width: 16, Format: "png"}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: want ErrUnsupported, got %v", p, err)
		}
	}
	got, err := v2.Get(ctx, src, "/still.gif", "v1", Spec{Width: 16, Format: "png"})
	if err != nil {
		t.Fatalf("single-frame gif: %v", err)
	}
	if cfg, format := decodeSize(t, got.Data); format != "png" || cfg.Width != 16 {
		t.Errorf("still gif: %dx%d %s", cfg.Width, cfg.Height, format)
	}
	if _, err := v2.Info(ctx, src, "/missing.png", ""); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("missing file: %v", err)
	}
	if _, err := v2.Info(ctx, src, "/anim.svg", ""); !errors.Is(err, ErrUnsupported) {
		t.Errorf("svg has no raster info: %v", err)
	}
}

func TestSingleflightAndCaching(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	src := memSource(map[string][]byte{"/a.jpg": jpegImage(300, 200, func(x, y int) color.Color { return color.RGBA{uint8(x), uint8(y), 0, 255} })})
	var wg sync.WaitGroup
	results := make([][]byte, 12)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := variants.Get(ctx, src, "/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"})
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = got.Data
		}()
	}
	wg.Wait()
	if variants.Generated() != 1 {
		t.Errorf("12 simultaneous requests must compute once, computed %d times", variants.Generated())
	}
	for i := range results {
		if !bytes.Equal(results[0], results[i]) {
			t.Fatal("all callers must get the same bytes")
		}
	}
	// A different original (version) or a different specification is a different variant.
	_, _ = variants.Get(ctx, src, "/a.jpg", "v2", Spec{Width: 100, Format: "jpeg"})
	_, _ = variants.Get(ctx, src, "/a.jpg", "v1", Spec{Width: 64, Format: "jpeg"})
	_, _ = variants.Get(ctx, src, "/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"}) // a hit
	if variants.Generated() != 3 {
		t.Errorf("want 3 computations (v1/100, v2/100, v1/64), got %d", variants.Generated())
	}
	// Without a version (the editorial working tree) the source supplies it when opening.
	if _, err := variants.Get(ctx, src, "/a.jpg", "", Spec{Width: 16, Format: "jpeg"}); err != nil || variants.Generated() != 4 {
		t.Errorf("empty version: %v %d", err, variants.Generated())
	}
	// The ETag depends on version and specification, not on the time.
	e := variants.ETag("/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"})
	if e != variants.ETag("/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"}) || e == variants.ETag("/a.jpg", "v2", Spec{Width: 100, Format: "jpeg"}) ||
		e == variants.ETag("/a.jpg", "v1", Spec{Width: 64, Format: "jpeg"}) || e == variants.ETag("/a.jpg", "v1", Spec{Width: 100, Format: "webp"}) || e[0] != '"' {
		t.Errorf("etag: %s", e)
	}
}

func TestPersistentDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := memSource(map[string][]byte{
		"/a.jpg": jpegImage(300, 200, func(x, _ int) color.Color { return color.RGBA{uint8(x), 10, 0, 255} }),
		"/b.jpg": jpegImage(300, 200, func(_, y int) color.Color { return color.RGBA{10, uint8(y), 0, 255} }),
	})
	v1 := newVariants(t, func(c *Config) { c.Dir = dir })
	first, err := v1.Get(ctx, src, "/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	// A new process, the same directory: no recomputation.
	v2 := newVariants(t, func(c *Config) { c.Dir = dir })
	second, err := v2.Get(ctx, src, "/a.jpg", "v1", Spec{Width: 100, Format: "jpeg"})
	if err != nil || v2.Generated() != 0 || !bytes.Equal(first.Data, second.Data) {
		t.Errorf("must be served from the directory: generated=%d err=%v", v2.Generated(), err)
	}
	// Cleanup: get below the budget, oldest first.
	_, _ = v1.Get(ctx, src, "/b.jpg", "v1", Spec{Width: 100, Format: "jpeg"})
	files, _ := filepath.Glob(filepath.Join(dir, "*", "*.jpg"))
	if len(files) != 2 {
		t.Fatalf("2 files expected, got %v", files)
	}
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(files[0], old, old)
	s0, _ := os.Stat(files[0])
	s1, _ := os.Stat(files[1])
	// Just over the budget: after the oldest file was removed (target: 90 % of the budget) the younger one remains.
	v3 := newVariants(t, func(c *Config) { c.Dir = dir; c.MaxDirBytes = s0.Size() + s1.Size() - 1 })
	n, err := v3.Trim()
	left, _ := filepath.Glob(filepath.Join(dir, "*", "*.jpg"))
	if err != nil || n != 1 || len(left) != 1 || left[0] == files[0] {
		t.Errorf("trim must remove the oldest file: removed=%d left=%v err=%v", n, left, err)
	}
}

// Thumbnail widths may be requested with ?w= but are never advertised: they must not leak into srcset lists or into the
// rounding of "about this wide" requests, otherwise every page image would suddenly offer a tiny candidate.
func TestThumbnailWidths(t *testing.T) {
	query := func(s string) url.Values { values, _ := url.ParseQuery(s); return values }

	// Default: 160 is accepted for explicit requests, but is not an srcset width. (The shared test config uses tiny
	// page widths, so the production defaults are restored here.)
	productionWidths := func(c *Config) { c.Widths = DefaultConfig().Widths }
	variants := newVariants(t, productionWidths)
	if request, wanted, err := variants.Parse(query("w=160"), "/media/photo.jpg", ""); err != nil || !wanted || request.Spec.Width != 160 {
		t.Errorf("w=160 must be accepted by default: %+v wanted=%v err=%v", request, wanted, err)
	}
	if got := variants.AllowedWidths(); got[0] != 160 || len(got) != 9 {
		t.Errorf("allowed = thumbnail widths + page widths, sorted: %v", got)
	}
	if got := variants.Widths(); got[0] != 320 || len(got) != 8 {
		t.Errorf("the srcset widths stay as they were: %v", got)
	}
	if got := variants.SnapWidth(100); got != 320 {
		t.Errorf("a template asking for ~100px still gets a page width, not the thumbnail: %d", got)
	}
	// Widths in between are still refused, and the error lists everything that is allowed.
	_, _, err := variants.Parse(query("w=200"), "/media/photo.jpg", "")
	if err == nil || !strings.Contains(err.Error(), "160 320 480") {
		t.Errorf("w=200 must be refused with the full list: %v", err)
	}

	// Configurable, and an explicit empty list switches thumbnails off.
	custom := newVariants(t, func(c *Config) { productionWidths(c); c.ThumbnailWidths = []int{48, 128} })
	for _, width := range []string{"48", "128"} {
		if _, wanted, err := custom.Parse(query("w="+width), "/media/photo.jpg", ""); err != nil || !wanted {
			t.Errorf("custom thumbnail width %s: %v", width, err)
		}
	}
	if _, _, err := custom.Parse(query("w=160"), "/media/photo.jpg", ""); err == nil {
		t.Error("the default 160 is replaced by the configured list")
	}
	off := newVariants(t, func(c *Config) { productionWidths(c); c.ThumbnailWidths = []int{} })
	if _, _, err := off.Parse(query("w=160"), "/media/photo.jpg", ""); err == nil {
		t.Error("an explicit empty list disables thumbnails")
	}
	if _, err := NewVariants(Config{ThumbnailWidths: []int{4}}); err == nil {
		t.Error("thumbnail widths are range-checked like every other width")
	}
}

// countingSource counts how often a file is read.
type countingSource struct {
	resource.Driver
	reads atomic.Int32
}

func (c *countingSource) Get(ctx context.Context, p string) (*resource.Resource, error) {
	c.reads.Add(1)
	return c.Driver.Get(ctx, p)
}

// gifFrames finds out whether a GIF is animated by walking its blocks, without decoding the frames: also through
// extensions (loop, graphic control, comment) and local color tables.
func TestGIFFramesAreCountedWithoutDecoding(t *testing.T) {
	small := color.Palette{color.Black, color.White}
	other := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.White}
	frame := func(p color.Palette) *image.Paletted { return image.NewPaletted(image.Rect(0, 0, 40, 30), p) }
	encode := func(g *gif.GIF) []byte {
		var buf bytes.Buffer
		if err := gif.EncodeAll(&buf, g); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	var still bytes.Buffer
	if err := gif.Encode(&still, frame(small), nil); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		data []byte
		want int
	}{
		"single frame":                {still.Bytes(), 1},
		"single frame with delay":     {encode(&gif.GIF{Image: []*image.Paletted{frame(small)}, Delay: []int{10}}), 1},
		"animation":                   {encode(&gif.GIF{Image: []*image.Paletted{frame(small), frame(small), frame(small)}, Delay: []int{5, 5, 5}}), 2},
		"animation, own color tables": {encode(&gif.GIF{Image: []*image.Paletted{frame(small), frame(other)}, Delay: []int{5, 5}, Config: image.Config{ColorModel: small, Width: 40, Height: 30}}), 2},
	}
	for name, tc := range cases {
		got, err := gifFrames(bytes.NewReader(tc.data), 2)
		if err != nil || got != tc.want {
			t.Errorf("%s: %d frames, %v; want %d", name, got, err, tc.want)
		}
	}
	// A comment extension before the image, written by hand: header, screen descriptor with a 2-color table, comment,
	// image, trailer.
	handmade := append([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff"), []byte("\x21\xfe\x05hello\x00")...)
	handmade = append(handmade, []byte("\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02\x44\x01\x00\x3b")...)
	if got, err := gifFrames(bytes.NewReader(handmade), 2); err != nil || got != 1 {
		t.Errorf("comment before the image: %d, %v", got, err)
	}
	for name, data := range map[string][]byte{"empty": nil, "not a gif": []byte("PNG\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), "cut short": still.Bytes()[:20]} {
		if _, err := gifFrames(bytes.NewReader(data), 2); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// A file that cannot be converted is examined once per version; later requests serve the original without reading it
// again.
func TestUnsupportedFilesAreRemembered(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	var anim bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	_ = gif.EncodeAll(&anim, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}})
	src := &countingSource{Driver: memSource(map[string][]byte{"/anim.gif": anim.Bytes()})}
	for _, width := range []int{16, 32, 16, 64} {
		if _, err := variants.Get(ctx, src, "/anim.gif", "v1", Spec{Width: width, Format: "png"}); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("w=%d: want ErrUnsupported, got %v", width, err)
		}
	}
	if n := src.reads.Load(); n != 1 {
		t.Errorf("the animation is read once, not %d times", n)
	}
	// Another version of the file is a new file: it is examined again.
	if _, err := variants.Get(ctx, src, "/anim.gif", "v2", Spec{Width: 16, Format: "png"}); !errors.Is(err, ErrUnsupported) || src.reads.Load() != 2 {
		t.Errorf("a new version is examined: %v, %d reads", err, src.reads.Load())
	}
}
