package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
)

// versioned is a source in memory that knows the versions of its files, as a release does.
type versioned struct{ *resource.Mem }

func (v versioned) Version(ctx context.Context, resourcePath string) (string, error) {
	loaded, err := v.Get(ctx, resourcePath)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(loaded.Data)
	return hex.EncodeToString(sum[:8]), nil
}

func encoded(t *testing.T, w, h int, asPNG bool) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			canvas.Set(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	var out bytes.Buffer
	if asPNG {
		_ = png.Encode(&out, canvas)
	} else {
		_ = jpeg.Encode(&out, canvas, nil)
	}
	return out.Bytes()
}

// Pictures in a ratio are cropped around the focal point of the image, whose address carries it; the focal point is
// the object-position of the image, and every variant the render names is announced to whoever collects them.
func TestPicturesInARatio(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/photo.jpg":            encoded(t, 1600, 900, false),
		"/sites/demo/media/_meta/photo.jpg.yaml": []byte("focus: 20% 50%\n"),
		"/sites/demo/media/plan.png":             encoded(t, 500, 500, true),
	}
	env := testEnv(t, files, time.Now(), 1)
	env.Source = versioned{resource.NewMem(files)}
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	version, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/photo.jpg")
	var used, graphic []media.Spec
	env.useVariant = func(full, v string, spec media.Spec) {
		switch {
		case full == "/sites/demo/media/photo.jpg" && v == version:
			used = append(used, spec)
		case full == "/sites/demo/media/plan.png":
			graphic = append(graphic, spec)
		}
	}

	square := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio": "1:1", "width": 640}))
	for _, want := range []string{
		`<picture><source type="image/avif" srcset="/media/photo.jpg?w=320&amp;ar=1x1&amp;fmt=avif&amp;v=` + version + `-20-50 320w,`,
		`<source type="image/webp" srcset="/media/photo.jpg?w=320&amp;ar=1x1&amp;fmt=webp&amp;v=` + version + `-20-50 320w,`,
		`<img src="/media/photo.jpg?w=640&amp;ar=1x1&amp;v=` + version + `-20-50"`,
		` 800w"`, `width="900" height="900"`, `style="object-position: 20% 50%"`,
	} {
		if !strings.Contains(square, want) {
			t.Errorf("a square picture lacks %q: %s", want, square)
		}
	}
	if strings.Contains(square, "1024w") {
		t.Errorf("the srcset of a crop ends at its width (900 px): %s", square)
	}
	if len(used) != 3*4+1 { // AVIF, WebP and JPEG at 320, 480, 640 and 800 px, and the src
		t.Errorf("the render names %d variants: %v", len(used), used)
	}
	if want := (media.Spec{Width: 320, Format: "avif", Ratio: media.Ratio{W: 1, H: 1}, Focus: media.Focus{X: 20, Y: 50}}); !slices.Contains(used, want) {
		t.Errorf("a crop is named around its focal point: %+v", used)
	}
	// An address without a format names each one a browser may get: a graphic as WebP, or as PNG without WebP.
	_ = env.ImageURL("ref:/media/plan.png", 320)
	if !slices.Contains(graphic, media.Spec{Width: 320, Format: "webp"}) || !slices.Contains(graphic, media.Spec{Width: 320, Format: "png"}) {
		t.Errorf("both formats of an address without one: %+v", graphic)
	}

	whole := string(env.Picture("ref:/media/photo.jpg", nil))
	if strings.Contains(whole, "ar=") || strings.Contains(whole, "-20-50") || !strings.Contains(whole, `width="1600" height="900"`) ||
		!strings.Contains(whole, ` 1600w"`) || !strings.Contains(whole, `style="object-position: 20% 50%"`) {
		t.Errorf("without a ratio the whole image, with its focal point for CSS: %s", whole)
	}
	for _, ratio := range []string{"16:9", "7:3"} { // the ratio the image has, and one that is not allowed
		if got := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio": ratio})); got != whole {
			t.Errorf("ratio %s leaves the image whole: %s", ratio, got)
		}
	}
	if got := env.ImageURL("ref:/media/photo.jpg", 300, "4:3"); got != "/media/photo.jpg?w=320&ar=4x3&v="+version+"-20-50" {
		t.Errorf("ImageURL in a ratio: %s", got)
	}
	if size := env.ImageSize("ref:/media/photo.jpg", "4:3"); size == nil || *size != (media.Size{Width: 1200, Height: 900}) {
		t.Errorf("ImageSize in a ratio: %v", size)
	}

	// A graphic gets lossless WebP and no AVIF; an image without a focal point has its middle and no style.
	plan := string(env.Picture("ref:/media/plan.png", map[string]any{"ratio": "16:9"}))
	if strings.Contains(plan, "image/avif") || !strings.Contains(plan, `<source type="image/webp" srcset="/media/plan.png?w=320&amp;ar=16x9&amp;fmt=webp&amp;v=`) ||
		strings.Contains(plan, "object-position") || !strings.Contains(plan, `width="500" height="281"`) {
		t.Errorf("a graphic in 16:9: %s", plan)
	}
	if env.FocusPosition("ref:/media/plan.png") != "50% 50%" ||
		env.FocusPosition("ref:/media/photo.jpg") != "20% 50%" || env.FocusPosition("ref:/media/missing.jpg") != "" {
		t.Error("FocusPosition")
	}
}

// The picture of a shared link is the page's own image in the shape services show, around its focal point, with its
// size; the fallback of the theme stays whole.
func TestTheSharedPictureIsCutToItsShape(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/photo.jpg":            encoded(t, 1600, 900, false),
		"/sites/demo/media/_meta/photo.jpg.yaml": []byte("focus: 20% 50%\n"),
		"/sites/demo/media/logo.png":             encoded(t, 400, 400, true),
	}
	env := seoEnv(t, files, "https://example.org")
	env.Source = versioned{resource.NewMem(files)}
	variants, err := media.NewVariants(media.Config{Ratios: []string{"16:9"}})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	version, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/photo.jpg")
	head := string(env.Head(page(t, "/sites/demo/a.yaml", "type: article\ntitle: A\nfields:\n  image: ref:/media/photo.jpg\n"), nil))
	for _, want := range []string{
		`<meta property="og:image" content="https://example.org/media/photo.jpg?w=1280&amp;ar=40x21&amp;v=` + version + `-20-50">`,
		`<meta property="og:image:width" content="1280">`,
		`<meta property="og:image:height" content="672">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("the head lacks %q:\n%s", want, head)
		}
	}
	head = string(env.Head(page(t, "/sites/demo/b.yaml", "type: page\ntitle: B\n"), map[string]any{"image": "ref:/media/logo.png"}))
	if !strings.Contains(head, `content="https://example.org/media/logo.png?v=`) || strings.Contains(head, "ar=") ||
		!strings.Contains(head, `<meta property="og:image:width" content="400">`) {
		t.Errorf("the logo of the theme stays whole:\n%s", head)
	}
	// With crops switched off, the picture stays whole too.
	off, _ := media.NewVariants(media.Config{Ratios: []string{}})
	env.r = New(nil, nil, off)
	if head := string(env.Head(page(t, "/sites/demo/a.yaml", "type: article\ntitle: A\nfields:\n  image: ref:/media/photo.jpg\n"), nil)); strings.Contains(head, "ar=") {
		t.Errorf("no crops, no crop for a shared link:\n%s", head)
	}
}

// On narrow screens a picture may show another crop: its own <source>s, with the media query and their size, before
// the others.
func TestAPictureMayShowAnotherCropOnNarrowScreens(t *testing.T) {
	files := map[string][]byte{"/sites/demo/media/photo.jpg": encoded(t, 1600, 900, false)}
	env := testEnv(t, files, time.Now(), 1)
	env.Source = versioned{resource.NewMem(files)}
	variants, err := media.NewVariants(media.Config{Ratios: []string{"16:9", "1:1", "4:3"}})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	picture := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio": "4:3", "ratio_narrow": "1:1"}))
	narrowAVIF := strings.Index(picture, `<source media="(max-width: 40rem)" type="image/avif" srcset="/media/photo.jpg?w=320&amp;ar=1x1&amp;fmt=avif`)
	narrowJPEG := strings.Index(picture, `<source media="(max-width: 40rem)" srcset="/media/photo.jpg?w=320&amp;ar=1x1&amp;v=`)
	wideAVIF := strings.Index(picture, `<source type="image/avif" srcset="/media/photo.jpg?w=320&amp;ar=4x3&amp;fmt=avif`)
	if narrowAVIF < 0 || narrowJPEG < narrowAVIF || wideAVIF < narrowJPEG ||
		!strings.Contains(picture, `width="900" height="900">`) || !strings.Contains(picture, `width="1200" height="900" `) {
		t.Errorf("the square for narrow screens first, then 4:3:\n%s", picture)
	}
	if got := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio": "1:1", "ratio_narrow": "1:1", "narrow": "(max-width: 30rem)"})); strings.Contains(got, "media=") {
		t.Errorf("the same crop twice is no other: %s", got)
	}
	if got := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio_narrow": "7:2"})); strings.Contains(got, "media=") {
		t.Errorf("a ratio that is not allowed gives nothing of its own: %s", got)
	}
	if got := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio_narrow": "1:1", "narrow": "(max-width: 30rem)"})); !strings.Contains(got, `media="(max-width: 30rem)"`) {
		t.Errorf("a media query of its own: %s", got)
	}
}

// A poster whose metadata ask for it whole is set into every ratio a template asks for, on a blurred copy of itself,
// instead of being cut to it; so is the picture of a shared link. Its focal point plays no part.
func TestAPosterIsShownWholeInEveryRatio(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/poster.jpg":            encoded(t, 500, 1000, false),
		"/sites/demo/media/_meta/poster.jpg.yaml": []byte("focus: 20% 10%\nwhole: true\n"),
	}
	env := seoEnv(t, files, "https://example.org")
	env.Source = versioned{resource.NewMem(files)}
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	version, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/poster.jpg")
	var used []media.Spec
	env.useVariant = func(_, _ string, spec media.Spec) { used = append(used, spec) }

	card := string(env.Picture("ref:/media/poster.jpg", map[string]any{"ratio": "16:9", "width": 640}))
	for _, want := range []string{`<img src="/media/poster.jpg?w=640&amp;ar=16x9&amp;fit=contain&amp;v=` + version + `"`, `width="1778" height="1000"`} {
		if !strings.Contains(card, want) {
			t.Errorf("the poster in 16:9 lacks %q: %s", want, card)
		}
	}
	if !slices.Contains(used, media.Spec{Width: 640, Format: "jpeg", Ratio: media.Ratio{W: 16, H: 9}, Contain: true}) {
		t.Errorf("a publish makes the poster set into 16:9: %+v", used)
	}
	if got := env.ImageURL("ref:/media/poster.jpg", 300, "1:1"); got != "/media/poster.jpg?w=320&ar=1x1&fit=contain&v="+version {
		t.Errorf("ImageURL in a ratio: %s", got)
	}
	head := string(env.Head(page(t, "/sites/demo/a.yaml", "type: article\ntitle: A\nfields:\n  image: ref:/media/poster.jpg\n"), nil))
	for _, want := range []string{
		`<meta property="og:image" content="https://example.org/media/poster.jpg?w=1280&amp;ar=40x21&amp;fit=contain&amp;v=` + version + `">`,
		`<meta property="og:image:width" content="1280">`,
		`<meta property="og:image:height" content="672">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("the shared link shows the whole poster, %q lacks:\n%s", want, head)
		}
	}
}

// An upright image without a focal point is set whole into a ratio that lies across, as a poster asked for whole is,
// and so is the picture of a shared link; with a focal point, and in an upright ratio, it is cut as any image.
func TestAnUprightImageIsShownWholeInAWideFrame(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/media/flyer.jpg":               encoded(t, 600, 800, false),
		"/sites/demo/media/portrait.jpg":            encoded(t, 600, 800, false),
		"/sites/demo/media/_meta/portrait.jpg.yaml": []byte("focus: 50% 20%\n"),
	}
	env := seoEnv(t, files, "https://example.org")
	env.Source = versioned{resource.NewMem(files)}
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	flyer, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/flyer.jpg")
	portrait, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/portrait.jpg")

	row := string(env.Picture("ref:/media/flyer.jpg", map[string]any{"ratio": "3:2", "width": 320}))
	for _, want := range []string{`<img src="/media/flyer.jpg?w=320&amp;ar=3x2&amp;fit=contain&amp;v=` + flyer + `"`, `width="1200" height="800"`} {
		if !strings.Contains(row, want) {
			t.Errorf("the flyer in 3:2 lacks %q: %s", want, row)
		}
	}
	if got := env.ImageURL("ref:/media/flyer.jpg", 320, "4:5"); got != "/media/flyer.jpg?w=320&ar=4x5&v="+flyer {
		t.Errorf("in an upright ratio the flyer is cut: %s", got)
	}
	if got := env.ImageURL("ref:/media/flyer.jpg", 320, "1:1"); got != "/media/flyer.jpg?w=320&ar=1x1&v="+flyer {
		t.Errorf("in a square the flyer is cut: %s", got)
	}
	if got := env.ImageURL("ref:/media/portrait.jpg", 320, "3:2"); got != "/media/portrait.jpg?w=320&ar=3x2&v="+portrait+"-50-20" {
		t.Errorf("a focal point says where to cut the portrait: %s", got)
	}
	head := string(env.Head(page(t, "/sites/demo/a.yaml", "type: article\ntitle: A\nfields:\n  image: ref:/media/flyer.jpg\n"), nil))
	if want := `<meta property="og:image" content="https://example.org/media/flyer.jpg?w=1280&amp;ar=40x21&amp;fit=contain&amp;v=` + flyer + `">`; !strings.Contains(head, want) {
		t.Errorf("the shared link shows the whole flyer, %q lacks:\n%s", want, head)
	}
}

// releasedVariants is a release in memory: it has a revision and holds the variants of its pages, as its tree of
// variants does (see publish.ReleaseDriver.OpenVariant), by site, path, version and name.
type releasedVariants struct {
	versioned
	held map[string][]byte
}

func (r releasedVariants) Revision() string { return "r1" }

func (r releasedVariants) OpenVariant(
	_ context.Context, siteName, resourcePath, version, name string,
) (*resource.File, error) {
	data, ok := r.held[siteName+resourcePath+"/"+version+"/"+name]
	if !ok {
		return nil, resource.ErrNotFound
	}
	return &resource.File{ReadSeeker: bytes.NewReader(data), Size: int64(len(data))}, nil
}

// With the option placeholder, a picture that lets nothing through has its placeholder (its average color and a tiny
// copy of it) as its background while it loads, at its focal point, and whoever collects the variants hears of it; one
// that lets something through has none. A release has the placeholders it holds, and makes none.
func TestAPictureCanHaveItsPlaceholderAsItsBackground(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	var clear bytes.Buffer
	_ = png.Encode(&clear, transparent)
	files := map[string][]byte{
		"/sites/demo/media/photo.jpg":            encoded(t, 1600, 900, false),
		"/sites/demo/media/_meta/photo.jpg.yaml": []byte("focus: 20% 50%\n"),
		"/sites/demo/media/logo.png":             clear.Bytes(),
	}
	env := testEnv(t, files, time.Now(), 1)
	source := versioned{resource.NewMem(files)}
	env.Source = source
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	env.r = New(nil, nil, variants)
	env.mediaMemo = &mediaMemo{}
	var placeholders []string
	env.useVariant = func(full, _ string, spec media.Spec) {
		if spec.Format == media.FormatPlaceholder {
			placeholders = append(placeholders, full)
		}
	}
	photo := string(env.Picture("ref:/media/photo.jpg", map[string]any{"ratio": "16:9", "placeholder": true}))
	background := regexp.MustCompile(`style="object-position: 20% 50%; background: (#[0-9a-f]{6}) ` +
		`url\(data:image/webp;base64,[A-Za-z0-9+/=]+\) 20% 50% / cover no-repeat"`)
	if !background.MatchString(photo) {
		t.Errorf("the photo:\n%s", photo)
	}
	if !slices.Equal(placeholders, []string{"/sites/demo/media/photo.jpg"}) {
		t.Errorf("announced: %v", placeholders)
	}
	if logo := string(env.Picture("ref:/media/logo.png", map[string]any{"placeholder": true})); strings.Contains(logo,
		"background") {
		t.Errorf("a picture that lets something through has no placeholder:\n%s", logo)
	}
	if plain := string(env.Picture("ref:/media/photo.jpg", nil)); strings.Contains(plain, "background") {
		t.Errorf("without the option there is none:\n%s", plain)
	}
	if shown := env.Placeholder("ref:/media/photo.jpg"); shown == nil || !shown.Opaque {
		t.Errorf("for a template of its own: %+v", shown)
	}

	// a release: what it holds, and nothing it does not hold
	version, _ := source.Version(env.Ctx, "/sites/demo/media/photo.jpg")
	env.useVariant = nil
	env.Source = releasedVariants{versioned: source, held: map[string][]byte{
		"demo/sites/demo/media/photo.jpg/" + version + "/placeholder.json": []byte(
			`{"color":"#123456","image":"data:image/webp;base64,AAAA","opaque":true}`),
	}}
	env.mediaMemo = &mediaMemo{}
	if released := string(env.Picture("ref:/media/photo.jpg", map[string]any{"placeholder": true})); !strings.Contains(
		released, "background: #123456 url(data:image/webp;base64,AAAA) 20% 50% / cover no-repeat") {
		t.Errorf("the placeholder the release holds:\n%s", released)
	}
	delete(env.Source.(releasedVariants).held, "demo/sites/demo/media/photo.jpg/"+version+"/placeholder.json")
	before := variants.Generated()
	if shown := env.Placeholder("ref:/media/photo.jpg"); shown != nil || variants.Generated() != before {
		t.Errorf("a release that does not hold it makes none: %+v", shown)
	}
}
