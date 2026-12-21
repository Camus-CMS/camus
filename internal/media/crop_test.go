package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestFocusAndRatioAreRead(t *testing.T) {
	for text, want := range map[any]Focus{"40% 30%": {40, 30}, " 0 % 100 % ": {0, 100}, "100% 0%": {100, 0}} {
		if got, ok := ParseFocus(text); !ok || got != want {
			t.Errorf("ParseFocus(%q) = %v %v", text, got, ok)
		}
	}
	for _, odd := range []any{"", "40 30", "40%", "101% 0%", "-1% 5%", "4.5% 3%", 40, nil} {
		if _, ok := ParseFocus(odd); ok {
			t.Errorf("ParseFocus(%v) must fail", odd)
		}
	}
	if FocusOf(nil) != Center || FocusOf(map[string]any{"focus": "broken"}) != Center ||
		FocusOf(map[string]any{"focus": "10% 90%"}) != (Focus{10, 90}) {
		t.Error("FocusOf: the focal point of the metadata, the middle without one")
	}
	if (Focus{40, 30}).String() != "40% 30%" || CropVersion("abc", Focus{40, 30}) != "abc-40-30" ||
		CropVersion("abc", Center) != "abc" || CropVersion("", Focus{1, 2}) != "" {
		t.Error("the focal point in writing and in the version of a crop")
	}
	for text, want := range map[string]Ratio{"16:9": {16, 9}, "16x10": {16, 10}, "1:1": {1, 1}, " 3 / 2 ": {3, 2}} {
		if got, ok := ParseRatio(text); !ok || got != want {
			t.Errorf("ParseRatio(%q) = %v %v", text, got, ok)
		}
	}
	for _, odd := range []string{"", "16", "0:9", "16:0", "a:b", "1000:1"} {
		if _, ok := ParseRatio(odd); ok {
			t.Errorf("ParseRatio(%q) must fail", odd)
		}
	}
}

// An upright image goes whole into a ratio that lies across unless a focal point says where to cut it; one that lies
// across, or a square one, is cut as before; the field whole sets any image whole into any ratio.
func TestAnUprightImageGoesWholeIntoAWideRatio(t *testing.T) {
	poster, photo, square := Size{Width: 600, Height: 800}, Size{Width: 1600, Height: 900}, Size{Width: 500, Height: 500}
	wide, upright, even := Ratio{3, 2}, Ratio{4, 5}, Ratio{1, 1}
	focused, whole := map[string]any{"focus": "50% 20%"}, map[string]any{"whole": true}
	for _, check := range []struct {
		name  string
		meta  map[string]any
		size  Size
		shape Ratio
		want  bool
	}{
		{"a poster in 3:2", nil, poster, wide, true},
		{"a poster with a focal point in 3:2", focused, poster, wide, false},
		{"a poster in 4:5", nil, poster, upright, false},
		{"a poster in 1:1", nil, poster, even, false},
		{"a photo in 3:2", nil, photo, wide, false},
		{"a photo in 4:5", nil, photo, upright, false},
		{"a square image in 3:2", nil, square, wide, false},
		{"a photo asked for whole in 4:5", whole, photo, upright, true},
		{"a poster asked for whole with a focal point", map[string]any{"whole": true, "focus": "50% 20%"}, poster, wide, true},
		{"a poster with a broken focal point in 3:2", map[string]any{"focus": "middle"}, poster, wide, true},
	} {
		if got := WholeIn(check.meta, check.size, check.shape); got != check.want {
			t.Errorf("%s: whole %v, want %v", check.name, got, check.want)
		}
	}
}

func TestTheCropIsTheLargestPartAndKeepsTheFocalPoint(t *testing.T) {
	landscape, portrait := Size{1600, 900}, Size{900, 1600}
	for _, tc := range []struct {
		ratio Ratio
		size  Size
		want  Size
	}{
		{Ratio{1, 1}, landscape, Size{900, 900}},
		{Ratio{16, 9}, landscape, landscape},
		{Ratio{4, 3}, landscape, Size{1200, 900}},
		{Ratio{16, 9}, portrait, Size{900, 506}},
		{Ratio{3, 4}, portrait, Size{900, 1200}},
		{Ratio{}, landscape, landscape},
	} {
		if got := tc.ratio.Crop(tc.size); got != tc.want {
			t.Errorf("%v of %v = %v, want %v", tc.ratio, tc.size, got, tc.want)
		}
	}
	crop := Size{900, 900}
	for focus, want := range map[Focus]image.Rectangle{
		Center:        image.Rect(350, 0, 1250, 900),
		{0, 0}:        image.Rect(0, 0, 900, 900),
		{100, 50}:     image.Rect(700, 0, 1600, 900),
		{25, 90}:      image.Rect(175, 0, 1075, 900), // a quarter of what is cut away lies left of the crop
		{Y: 100}:      image.Rect(0, 0, 900, 900),
		{X: 90, Y: 0}: image.Rect(630, 0, 1530, 900),
	} {
		got := cropRect(landscape, crop, focus)
		if got != want {
			t.Errorf("crop around %v = %v, want %v", focus, got, want)
		}
		// the focal point is always inside the crop
		x, y := landscape.Width*focus.X/100, landscape.Height*focus.Y/100
		if !image.Pt(min(x, landscape.Width-1), min(y, landscape.Height-1)).In(got) {
			t.Errorf("the focal point %v is not inside its crop %v", focus, got)
		}
	}
}

// sensorRect must name exactly the stored pixels that the EXIF orientation shows in a part of the displayed image.
func TestTheCropOfARotatedPhotoIsCutFromTheRightPixels(t *testing.T) {
	const width, height = 7, 5
	stored := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			stored.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 0, 255}) // every pixel knows where it is stored
		}
	}
	for orientation := 1; orientation <= 8; orientation++ {
		shown := orientImage(stored, orientation)
		part := image.Rect(1, 2, shown.Bounds().Dx()-1, shown.Bounds().Dy()-1)
		want := map[[2]uint8]bool{}
		for y := part.Min.Y; y < part.Max.Y; y++ {
			for x := part.Min.X; x < part.Max.X; x++ {
				c := shown.NRGBAAt(x, y)
				want[[2]uint8{c.R, c.G}] = true
			}
		}
		got := map[[2]uint8]bool{}
		sensorPart := sensorRect(part, orientation, width, height)
		for y := sensorPart.Min.Y; y < sensorPart.Max.Y; y++ {
			for x := sensorPart.Min.X; x < sensorPart.Max.X; x++ {
				got[[2]uint8{uint8(x), uint8(y)}] = true
			}
		}
		if len(got) != len(want) || len(got) != part.Dx()*part.Dy() {
			t.Errorf("orientation %d: %v holds %d pixels, want %d", orientation, sensorPart, len(got), len(want))
			continue
		}
		for p := range want {
			if !got[p] {
				t.Errorf("orientation %d: %v misses the stored pixel %v", orientation, sensorPart, p)
				break
			}
		}
	}
}

func TestCropsAreAskedForInTheAllowedRatiosOnly(t *testing.T) {
	variants := newVariants(t, func(c *Config) { c.Ratios = []string{"16:9", "16:10", "1:1"} })
	parse := func(query, file string) (Request, bool, error) {
		q, _ := url.ParseQuery(query)
		return variants.Parse(q, file, "")
	}
	if req, wanted, err := parse("w=64&ar=16x9", "/a.jpg"); err != nil || !wanted ||
		req.Spec != (Spec{Width: 64, Format: "jpeg", Ratio: Ratio{16, 9}, Focus: Center}) {
		t.Errorf("a crop: %+v %v %v", req, wanted, err)
	}
	if req, wanted, err := parse("ar=1x1", "/a.jpg"); err != nil || !wanted || req.Spec.Ratio != (Ratio{1, 1}) {
		t.Errorf("a crop at its full width, in the format of the original, is a variant: %+v %v %v", req, wanted, err)
	}
	for _, odd := range []string{"ar=4x3", "ar=16:9", "ar=8x5", "ar=wide"} {
		if _, _, err := parse(odd, "/a.jpg"); err == nil || !strings.Contains(err.Error(), "16x9, 16x10, 1x1") {
			t.Errorf("%s must be refused, naming the allowed ratios: %v", odd, err)
		}
	}
	if _, wanted, err := parse("ar=16x9", "/a.svg"); wanted || err != nil {
		t.Error("an SVG has no crops")
	}
	if r, ok := variants.Ratio("8:5"); !ok || r != (Ratio{16, 10}) {
		t.Errorf("a template asking for 8:5 gets the allowed 16:10: %v %v", r, ok)
	}
	if strings.Join(variants.Ratios(), ",") != "16:9,16:10,1:1" {
		t.Errorf("the ratios in the order of the configuration: %v", variants.Ratios())
	}
	if _, err := NewVariants(Config{Ratios: []string{"wide"}}); err == nil {
		t.Error("an unknown ratio is an error of the configuration")
	}
	if off := newVariants(t, func(c *Config) { c.Ratios = []string{} }); len(off.Ratios()) != 0 {
		t.Error("an empty list switches crops off")
	}
	// The focal point changes the key of a crop, never that of a variant without one.
	crop := Spec{Width: 64, Format: "jpeg", Ratio: Ratio{1, 1}, Focus: Center}
	moved := crop
	moved.Focus = Focus{10, 10}
	if variants.ETag("/a.jpg", "v1", crop) == variants.ETag("/a.jpg", "v1", moved) {
		t.Error("a crop around another focal point is another variant")
	}
	whole := Spec{Width: 64, Format: "jpeg"}
	elsewhere := whole
	elsewhere.Focus = Focus{10, 10}
	if variants.ETag("/a.jpg", "v1", whole) != variants.ETag("/a.jpg", "v1", elsewhere) {
		t.Error("without a crop the focal point does not matter")
	}
}

func TestACropLiesAroundTheFocalPoint(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	// 200x100: the left quarter red, the right quarter blue, green between.
	wide := pngImage(200, 100, func(x, _ int) color.NRGBA {
		switch {
		case x < 50:
			return color.NRGBA{255, 0, 0, 255}
		case x >= 150:
			return color.NRGBA{0, 0, 255, 255}
		}
		return color.NRGBA{0, 255, 0, 255}
	})
	src := memSource(map[string][]byte{"/wide.png": wide})
	colorAt := func(focus Focus, x, y int) color.NRGBA {
		t.Helper()
		got, err := variants.Get(ctx, src, "/wide.png", "v1", Spec{Width: 64, Format: "png", Ratio: Ratio{1, 1}, Focus: focus})
		if err != nil || got.Original {
			t.Fatalf("crop around %v: %v", focus, err)
		}
		img, err := png.Decode(bytes.NewReader(got.Data))
		if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
			t.Fatalf("a square of 64 px expected: %v %v", img.Bounds(), err)
		}
		return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	}
	if c := colorAt(Focus{0, 50}, 8, 32); c.R < 250 || c.G > 5 {
		t.Errorf("a focal point on the left keeps the left edge: %v", c)
	}
	if c := colorAt(Focus{100, 50}, 56, 32); c.B < 250 || c.G > 5 {
		t.Errorf("a focal point on the right keeps the right edge: %v", c)
	}
	if c := colorAt(Center, 32, 32); c.G < 250 {
		t.Errorf("without a focal point the middle: %v", c)
	}
	if left, right := colorAt(Center, 4, 32), colorAt(Center, 60, 32); left.R > 5 || right.B > 5 {
		t.Errorf("the middle square of 100 px holds neither edge: %v %v", left, right)
	}
	// 16:9 of a 200x100 image at 64 px is 64x36.
	got, _ := variants.Get(ctx, src, "/wide.png", "v1", Spec{Width: 64, Format: "png", Ratio: Ratio{16, 9}, Focus: Center})
	if cfg, err := png.DecodeConfig(bytes.NewReader(got.Data)); err != nil || cfg.Width != 64 || cfg.Height != 36 {
		t.Errorf("16:9 at 64 px: %v %v", cfg, err)
	}
	// A crop that is the whole image is the original.
	square := memSource(map[string][]byte{"/sq.png": pngImage(64, 64, func(_, _ int) color.NRGBA { return color.NRGBA{A: 255} })})
	if got, err := variants.Get(ctx, square, "/sq.png", "v1", Spec{Format: "png", Ratio: Ratio{1, 1}, Focus: Focus{9, 9}}); err != nil ||
		!got.Original {
		t.Errorf("a square cropped to a square is the original: %v", err)
	}
}

func TestTheCropOfARotatedPhoto(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	// Stored 160x80, left half red, right half blue; orientation 6 shows it 80x160, red on top, blue at the bottom.
	raw := jpegImage(160, 80, func(x, _ int) color.Color {
		if x < 80 {
			return color.RGBA{255, 0, 0, 255}
		}
		return color.RGBA{0, 0, 255, 255}
	})
	src := memSource(map[string][]byte{"/tall.jpg": withEXIF(raw, 6)})
	for focus, red := range map[Focus]bool{{50, 0}: true, {50, 100}: false} {
		got, err := variants.Get(ctx, src, "/tall.jpg", "v1", Spec{Format: "jpeg", Ratio: Ratio{1, 1}, Focus: focus})
		if err != nil || got.Original {
			t.Fatalf("crop around %v: %v", focus, err)
		}
		img, _ := jpeg.Decode(bytes.NewReader(got.Data))
		if b := img.Bounds(); b.Dx() != 80 || b.Dy() != 80 {
			t.Fatalf("the square of a photo 80 px wide as displayed: %v", b)
		}
		r, _, b, _ := img.At(40, 40).RGBA()
		if red != (r>>8 > 200 && b>>8 < 60) || !red && !(b>>8 > 200 && r>>8 < 60) {
			t.Errorf("focal point %v: red=%v expected, got r=%d b=%d", focus, red, r>>8, b>>8)
		}
	}
}

func TestPhotosBecomeLossyAVIFAndWebPAndGraphicsStayLossless(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, nil)
	photo := jpegImage(120, 80, func(x, y int) color.Color { return color.RGBA{uint8(x * 2), uint8(y * 3), 90, 255} })
	graphic := pngImage(120, 80, func(x, _ int) color.NRGBA { return color.NRGBA{uint8(x), 0, 0, 255} })
	src := memSource(map[string][]byte{"/photo.jpg": photo, "/plan.png": graphic})
	get := func(file, format string) []byte {
		t.Helper()
		got, err := variants.Get(ctx, src, file, "v1", Spec{Width: 64, Format: format})
		if err != nil || got.Original || got.ContentType != ContentTypeFor(format) {
			t.Fatalf("%s as %s: %+v %v", file, format, got, err)
		}
		return got.Data
	}
	if avif := get("/photo.jpg", "avif"); !bytes.Contains(avif[:32], []byte("ftypavif")) {
		t.Errorf("an AVIF file expected: % x", avif[:16])
	}
	if webp := get("/photo.jpg", "webp"); string(webp[12:16]) != "VP8 " {
		t.Errorf("a photo becomes lossy WebP: %q", webp[12:16])
	}
	if webp := get("/plan.png", "webp"); string(webp[12:16]) != "VP8L" {
		t.Errorf("a graphic stays lossless as WebP: %q", webp[12:16])
	}
	// A lossy WebP original counts as a photo, a lossless one as a graphic.
	lossy := memSource(map[string][]byte{"/l.webp": get("/photo.jpg", "webp"), "/g.webp": get("/plan.png", "webp")})
	if info, err := variants.Info(ctx, lossy, "/l.webp", "v1"); err != nil || !info.Lossy {
		t.Errorf("lossy WebP: %+v %v", info, err)
	}
	if info, err := variants.Info(ctx, lossy, "/g.webp", "v1"); err != nil || info.Lossy {
		t.Errorf("lossless WebP: %+v %v", info, err)
	}
	// What a <picture> offers: AVIF for photos only, WebP for all but WebP itself.
	jpg, _ := variants.Info(ctx, src, "/photo.jpg", "v1")
	pngInfo, _ := variants.Info(ctx, src, "/plan.png", "v1")
	webpInfo, _ := variants.Info(ctx, lossy, "/l.webp", "v1")
	if !variants.Helps("avif", jpg) || variants.Helps("avif", pngInfo) || !variants.Helps("webp", jpg) ||
		!variants.Helps("webp", pngInfo) || variants.Helps("webp", webpInfo) || variants.Helps("jpeg", jpg) {
		t.Error("Helps")
	}
	noAVIF := newVariants(t, func(c *Config) { c.Formats = []string{"jpeg", "png", "webp"} })
	if noAVIF.Helps("avif", jpg) {
		t.Error("a format that is not enabled helps nobody")
	}
	q, _ := url.ParseQuery("w=64&fmt=avif")
	if _, _, err := noAVIF.Parse(q, "/photo.jpg", ""); err == nil {
		t.Error("fmt=avif is refused where it is not enabled")
	}
}

func TestAVariantHasOneNameAndTheProfileFollowsTheConfiguration(t *testing.T) {
	names := map[Spec]string{
		{Width: 640, Format: "avif"}: "w640.avif",
		{Width: 0, Format: "webp"}:   "full.webp",
		{Width: 320, Format: "jpeg", Ratio: Ratio{16, 9}, Focus: Focus{40, 30}}: "w320-16x9-40-30.jpg",
		{Width: 0, Format: "png", Ratio: Ratio{1, 1}, Focus: Center}:            "full-1x1-50-50.png",
	}
	for spec, want := range names {
		if got := spec.Name(); got != want {
			t.Errorf("%+v: %q, want %q", spec, got, want)
		}
	}
	variants := newVariants(t, nil)
	if got := variants.AutoFormats("/a.jpg"); !slices.Equal(got, []string{"jpeg"}) {
		t.Errorf("a JPEG stays a JPEG for every browser: %v", got)
	}
	if got := variants.AutoFormats("/a.png"); !slices.Equal(got, []string{"webp", "png"}) {
		t.Errorf("a PNG becomes WebP, or stays PNG for a browser without it: %v", got)
	}
	same := newVariants(t, nil)
	other := newVariants(t, func(c *Config) { c.Widths = []int{320, 640} })
	if variants.Profile() != same.Profile() || variants.Profile() == other.Profile() {
		t.Error("the profile is that of the configuration")
	}
}

func TestAPictureForAPostTakesAShapeEveryServiceTakes(t *testing.T) {
	for size, want := range map[Size]Ratio{
		{800, 1000}: {}, {1000, 1000}: {}, {1600, 900}: {}, {1280, 672}: {}, // 4:5 to 40:21 stay
		{799, 1000}: PostTall, {1000, 2000}: PostTall, {1281, 672}: PostWide, {3000, 1000}: PostWide,
	} {
		if got := PostRatio(size); got != want {
			t.Errorf("PostRatio(%v) = %v, want %v", size, got, want)
		}
	}
	for _, tc := range []struct {
		ratio      Ratio
		size, want Size
	}{
		{Ratio{4, 5}, Size{1000, 2000}, Size{1600, 2000}}, // too narrow: the height stays
		{Ratio{40, 21}, Size{300, 100}, Size{300, 158}},   // too wide: the width stays
		{Ratio{1, 1}, Size{64, 64}, Size{64, 64}},         // already in the ratio
	} {
		if got := tc.ratio.Contain(tc.size); got != tc.want {
			t.Errorf("%v.Contain(%v) = %v, want %v", tc.ratio, tc.size, got, tc.want)
		}
	}
}

func TestAnImageIsSetWholeIntoARatioOnABlurredCopyOfItself(t *testing.T) {
	ctx := context.Background()
	variants := newVariants(t, func(c *Config) { c.Ratios = []string{"16:9"} })
	parse := func(query string) (Request, bool, error) {
		q, _ := url.ParseQuery(query)
		return variants.Parse(q, "/a.jpg", "")
	}
	if req, wanted, err := parse("w=64&ar=4x5&fit=contain"); err != nil || !wanted ||
		req.Spec != (Spec{Width: 64, Format: "jpeg", Ratio: PostTall, Contain: true}) {
		t.Errorf("4:5 is always allowed, and the image is set into it: %+v %v %v", req, wanted, err)
	}
	for _, odd := range []string{"fit=contain", "w=64&fit=contain", "ar=16x9&fit=cover"} {
		if _, _, err := parse(odd); err == nil || !strings.Contains(err.Error(), "fit must be contain, with ar") {
			t.Errorf("%s must be refused: %v", odd, err)
		}
	}
	contained := Spec{Width: 64, Format: "jpeg", Ratio: PostTall, Contain: true}
	elsewhere := contained
	elsewhere.Focus = Focus{10, 10}
	cropped := contained
	cropped.Contain = false
	if contained.Cropped() || !cropped.Cropped() || contained.Name() != "w64-4x5-contain.jpg" ||
		variants.ETag("/a.jpg", "v1", contained) != variants.ETag("/a.jpg", "v1", elsewhere) ||
		variants.ETag("/a.jpg", "v1", contained) == variants.ETag("/a.jpg", "v1", cropped) {
		t.Error("an image set into a ratio is another variant than its crop, whatever its focal point")
	}

	// A poster 100x300: blue at the top, green at the bottom, red between.
	poster := pngImage(100, 300, func(_, y int) color.NRGBA {
		switch {
		case y < 30:
			return color.NRGBA{0, 0, 255, 255}
		case y >= 270:
			return color.NRGBA{0, 255, 0, 255}
		}
		return color.NRGBA{255, 0, 0, 255}
	})
	src := memSource(map[string][]byte{"/plakat.png": poster})
	got, err := variants.Get(ctx, src, "/plakat.png", "v1", Spec{Width: 64, Format: "png", Ratio: PostTall, Contain: true})
	if err != nil || got.Original {
		t.Fatalf("the poster in 4:5: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(got.Data))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 80 {
		t.Fatalf("64x80 expected: %v %v", img.Bounds(), err)
	}
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
	if top, bottom := at(32, 2), at(32, 77); top.B < 250 || top.R > 5 || bottom.G < 250 || bottom.R > 5 {
		t.Errorf("the poster keeps its top and its bottom: %v %v", top, bottom)
	}
	if side := at(3, 40); side.R < 180 || side.R > 225 || side.G > 30 || side.B > 30 {
		t.Errorf("beside it its middle, blurred and a little darker: %v", side)
	}

	// Too wide for 40:21: the width stays, and the picture grows in height.
	wide := memSource(map[string][]byte{"/band.png": pngImage(300, 100, func(_, _ int) color.NRGBA { return color.NRGBA{A: 255} })})
	got, err = variants.Get(ctx, wide, "/band.png", "v1", Spec{Format: "png", Ratio: PostWide, Contain: true})
	if cfg, _ := png.DecodeConfig(bytes.NewReader(got.Data)); err != nil || cfg.Width != 300 || cfg.Height != 158 {
		t.Errorf("a band in 40:21: %v %v", cfg, err)
	}
	// An image that has the ratio already is the original.
	square := memSource(map[string][]byte{"/sq.png": pngImage(64, 64, func(_, _ int) color.NRGBA { return color.NRGBA{A: 255} })})
	if got, err := variants.Get(ctx, square, "/sq.png", "v1", Spec{Format: "png", Ratio: Ratio{1, 1}, Contain: true}); err != nil ||
		!got.Original {
		t.Errorf("a square set into a square is the original: %v", err)
	}
}

func TestARotatedPhotoIsSetIntoARatioAsItIsDisplayed(t *testing.T) {
	variants := newVariants(t, nil)
	// Stored 160x80, left half red, right half blue; orientation 6 shows it 80x160, red on top, blue at the bottom.
	raw := jpegImage(160, 80, func(x, _ int) color.Color {
		if x < 80 {
			return color.RGBA{255, 0, 0, 255}
		}
		return color.RGBA{0, 0, 255, 255}
	})
	src := memSource(map[string][]byte{"/tall.jpg": withEXIF(raw, 6)})
	got, err := variants.Get(context.Background(), src, "/tall.jpg", "v1", Spec{Format: "jpeg", Ratio: PostTall, Contain: true})
	if err != nil || got.Original {
		t.Fatalf("set into 4:5: %v", err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(got.Data))
	if b := img.Bounds(); b.Dx() != 128 || b.Dy() != 160 {
		t.Fatalf("80x160 as displayed, set into 128x160: %v", b)
	}
	top, _, _, _ := img.At(64, 20).RGBA()
	_, _, bottom, _ := img.At(64, 140).RGBA()
	if top>>8 < 200 || bottom>>8 < 200 {
		t.Errorf("red on top, blue at the bottom: %d %d", top>>8, bottom>>8)
	}
}

// A variant never has more pixels than the limit of the originals: an image set into a ratio far from its own grows by
// the free space beside it, and a variant without a width is the frame as large as the image needs; such a variant
// comes smaller, in the same ratio.
func TestAnImageSetIntoARatioStaysWithinThePixelLimit(t *testing.T) {
	ctx := context.Background()
	const limit = 20000
	variants := newVariants(t, func(c *Config) { c.MaxPixels = limit })
	strip := memSource(map[string][]byte{"/strip.png": pngImage(20, 500, func(_, _ int) color.NRGBA {
		return color.NRGBA{R: 255, A: 255}
	})})
	for _, spec := range []Spec{
		{Format: "png", Ratio: PostWide, Contain: true},
		{Width: 4000, Format: "png", Ratio: PostWide, Contain: true},
		{Format: "png", Ratio: PostTall, Contain: true},
	} {
		got, err := variants.Get(ctx, strip, "/strip.png", "v1", spec)
		if err != nil {
			t.Fatalf("%s: %v", spec.Name(), err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(got.Data))
		if err != nil || cfg.Width*cfg.Height > limit || cfg.Width == 0 ||
			math.Abs(float64(cfg.Width)/float64(cfg.Height)-float64(spec.Ratio.W)/float64(spec.Ratio.H)) > 0.05 {
			t.Errorf("%s: %dx%d (%d pixels) %v", spec.Name(), cfg.Width, cfg.Height, cfg.Width*cfg.Height, err)
		}
	}
}
