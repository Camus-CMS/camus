package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"

	"github.com/camus-cms/camus/internal/media"
)

// Stage 3 of the DAM (docs/DAM.md): crops in fixed aspect ratios around the focal point of an image, lossy formats for
// photos, and the variants a release takes along, made before it goes live.

// photo returns a JPEG of w×h whose left half is red and whose right half is blue.
func photo(t *testing.T, w, h int) string {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				canvas.Set(x, y, color.RGBA{R: 230, A: 255})
			} else {
				canvas.Set(x, y, color.RGBA{B: 230, A: 255})
			}
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// redOrBlue says which half of photo the middle of a delivered image shows.
func redOrBlue(t *testing.T, data []byte) string {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	r, _, bl, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	switch {
	case r>>8 > 180 && bl>>8 < 60:
		return "red"
	case bl>>8 > 180 && r>>8 < 60:
		return "blue"
	}
	return "mixed"
}

func TestCropsLieAroundTheFocalPointAndFollowIt(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/media/photo.jpg", photo(t, 800, 400))
	env.write("sites/demo/media/_meta/photo.jpg.yaml", "focus: 10% 50%\n")
	editorial := env.handler("editorial")
	first := publish(t, editorial, "Fokus links")
	live := env.handler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == first
	})
	version := regexp.MustCompile(`^"(.+)"$`).FindStringSubmatch(do(live, "GET", "/media/photo.jpg").Header().Get("ETag"))[1]

	square := "/media/photo.jpg?w=320&ar=1x1&v=" + version + "-10-50"
	w := do(live, "GET", square)
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || cfg.Width != 320 || cfg.Height != 320 {
		t.Fatalf("a square of 320 px: %d %q %v", w.Code, w.Header().Get("Content-Type"), cfg)
	}
	if side := redOrBlue(t, w.Body.Bytes()); side != "red" {
		t.Errorf("a focal point on the left keeps the left: %s", side)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("the address of the crop names its focal point, so it may be kept: %q", w.Header().Get("Cache-Control"))
	}
	etag := w.Header().Get("ETag")
	if again := do(live, "GET", square, func(r *http.Request) { r.Header.Set("If-None-Match", etag) }); again.Code != 304 {
		t.Errorf("a conditional request for the crop: %d", again.Code)
	}
	if stale := do(live, "GET", "/media/photo.jpg?w=320&ar=1x1&v="+version); stale.Code != 200 ||
		strings.Contains(stale.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("an address with another focal point is served, but not kept for good: %q", stale.Header().Get("Cache-Control"))
	}
	for _, odd := range []string{"ar=5x4", "ar=1:1", "w=321&ar=1x1"} {
		if w := do(live, "GET", "/media/photo.jpg?"+odd); w.Code != 400 {
			t.Errorf("%s: %d", odd, w.Code)
		}
	}
	if w := do(live, "GET", "/media/photo.jpg?w=320&fmt=avif"); w.Code != 200 || w.Header().Get("Content-Type") != "image/avif" {
		t.Errorf("a photo as AVIF: %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	// The editor moves the focal point to the right: the crop follows, under another address and another ETag.
	env.write("sites/demo/media/_meta/photo.jpg.yaml", "focus: 90% 50%\n")
	second := publish(t, editorial, "Fokus rechts")
	eventually(t, "live serves the new release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == second
	})
	moved := do(live, "GET", "/media/photo.jpg?w=320&ar=1x1&v="+version+"-90-50")
	if side := redOrBlue(t, moved.Body.Bytes()); moved.Code != 200 || side != "blue" || moved.Header().Get("ETag") == etag {
		t.Errorf("the crop follows the focal point: %d %s %q", moved.Code, side, moved.Header().Get("ETag"))
	}
}

func TestAReleaseCarriesTheVariantsOfItsPages(t *testing.T) {
	env := newEnv(t)
	config, _ := os.ReadFile(env.cfgPath)
	// The live server delivers only what the release holds: a variant it lacks would come as the original JPEG.
	config = bytes.Replace(config, []byte("media: {max_upload_bytes: 4096}"),
		[]byte("media: {max_upload_bytes: 4096, variants: {release_only: true}}"), 1)
	if err := os.WriteFile(env.cfgPath, config, 0o644); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/old.jpg", photo(t, 700, 400))
	env.write("sites/demo/old.yaml", "type: page\ntitle: Old\nfields:\n  elements:\n    - {type: image, image: ref:/media/old.jpg}\n")
	editorial := env.handler("editorial")
	first := publish(t, editorial, "an old picture")
	live := env.handler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == first
	})

	// Every address the page names is a variant of the release: the widths of its srcset (320, 480 and 640 px of 700)
	// in the formats of its <picture> (AVIF, WebP, JPEG).
	delivered := func(page, picture string) []string {
		t.Helper()
		var types []string
		body := do(live, "GET", page).Body.String()
		for _, address := range regexp.MustCompile(`/media/`+picture+`\?[^" ]+`).FindAllString(body, -1) {
			address = strings.ReplaceAll(address, "&amp;", "&")
			if !strings.Contains(address, "w=") && !strings.Contains(address, "fmt=") {
				continue // the original itself (a link to the whole picture)
			}
			w := do(live, "GET", address)
			want := map[string]string{"avif": "image/avif", "webp": "image/webp", "": "image/jpeg"}[regexp.MustCompile(`fmt=(\w*)`).FindStringSubmatch(address + "&fmt=")[1]]
			if w.Code != 200 || w.Header().Get("Content-Type") != want {
				t.Errorf("%s: %d %s, want %s", address, w.Code, w.Header().Get("Content-Type"), want)
			}
			if img, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err == nil && img.Width == 700 {
				t.Errorf("%s is the original", address)
			}
			types = append(types, w.Header().Get("Content-Type"))
		}
		return types
	}
	if got := delivered("/old", "old.jpg"); len(got) < 9 {
		t.Fatalf("the variants of the picture: %v", got)
	}
	// While it loads, the picture shows its placeholder (the built-in theme asks for it), which the release holds.
	if body := do(live, "GET", "/old").Body.String(); !regexp.MustCompile(
		`<img [^>]*style="background: #[0-9a-f]{6} url\(data:image/webp;base64,[^)]+\) 50% 50% / cover no-repeat"`,
	).MatchString(body) {
		t.Errorf("the placeholder of the picture:\n%s", body)
	}
	// One no page shows is not in the release: the live server serves the original instead of converting it.
	if w := do(live, "GET", "/media/old.jpg?w=160&fmt=webp"); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("a variant the release lacks: %d %s", w.Code, w.Header().Get("Content-Type"))
	}

	// A new picture on a new page: the next release holds its variants too, and those of the old one still.
	env.write("sites/demo/media/new.jpg", photo(t, 700, 400))
	env.write("sites/demo/new.yaml", "type: page\ntitle: New\nfields:\n  elements:\n    - {type: image, image: ref:/media/new.jpg}\n")
	second := publish(t, editorial, "a new picture")
	eventually(t, "live switches", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == second
	})
	if got := delivered("/new", "new.jpg"); len(got) < 9 {
		t.Fatalf("the variants of the new picture: %v", got)
	}
	delivered("/old", "old.jpg")
}

// After an update of Camus the live state is published anew, without changes: the new release takes along what the
// new version makes of it. Here the release before holds no variants (made by a version that did not make them).
func TestPublishingTheLiveStateAnewMakesItsVariants(t *testing.T) {
	env := newEnv(t)
	config, _ := os.ReadFile(env.cfgPath)
	without := bytes.Replace(config, []byte("wait: 2m"), []byte("wait: 2m, variants: false"), 1)
	withVariants := bytes.Replace(config, []byte("media: {max_upload_bytes: 4096}"),
		[]byte("media: {max_upload_bytes: 4096, variants: {release_only: true}}"), 1)
	if err := os.WriteFile(env.cfgPath, without, 0o644); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/picture.jpg", photo(t, 700, 400))
	env.write("sites/demo/picture.yaml", "type: page\ntitle: Picture\nfields:\n  elements:\n    - {type: image, image: ref:/media/picture.jpg}\n")
	old := publish(t, env.handler("editorial"), "without variants")

	if err := os.WriteFile(env.cfgPath, withVariants, 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	var changes struct {
		Total struct{ Added, Modified, Deleted int } `json:"total"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asEditor), &changes)
	if changes.Total.Added+changes.Total.Modified+changes.Total.Deleted != 0 {
		t.Fatalf("nothing changed: %+v", changes.Total)
	}
	anew := publish(t, editorial, "published anew")
	if anew == old {
		t.Fatal("publishing anew makes a new release")
	}
	live := env.handler("live")
	eventually(t, "live serves it", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") == anew })
	body := do(live, "GET", "/picture").Body.String()
	address := regexp.MustCompile(`/media/picture\.jpg\?w=320&amp;fmt=avif[^" ]*`).FindString(body)
	if address == "" {
		t.Fatalf("the page names an AVIF variant: %s", body)
	}
	if w := do(live, "GET", strings.ReplaceAll(address, "&amp;", "&")); w.Header().Get("Content-Type") != "image/avif" {
		t.Errorf("the new release holds the variant: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestAPublishThatTakesLongerGoesOnInTheBackground(t *testing.T) {
	env := newEnv(t)
	config, _ := os.ReadFile(env.cfgPath)
	config = bytes.Replace(config, []byte("wait: 2m"), []byte("wait: 1ns"), 1) // nothing is made that fast
	if err := os.WriteFile(env.cfgPath, config, 0o644); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/media/picture.jpg", photo(t, 700, 400))
	env.write("sites/demo/picture.yaml", "type: page\ntitle: Picture\nfields:\n  elements:\n    - {type: image, image: ref:/media/picture.jpg}\n")
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/publish", `{"message":"with a picture"}`, asEditor)
	var out struct {
		ID        string `json:"id"`
		Preparing bool   `json:"preparing"`
		Activate  bool   `json:"activate"`
		Activated bool   `json:"activated"`
	}
	decodeJSON(t, w, &out)
	if w.Code != 202 || !out.Preparing || !out.Activate || out.Activated {
		t.Fatalf("the publish answers while its release is being prepared: %d %s", w.Code, w.Body)
	}
	var state struct {
		State    string `json:"state"`
		Progress struct {
			Phase string `json:"phase"`
			Done  int    `json:"done"`
			Total int    `json:"total"`
		} `json:"progress"`
	}
	eventuallyWithin(t, 2*time.Minute, "the preparation is done", func() bool {
		decodeJSON(t, do(editorial, "GET", "/_camus/api/preparations/"+out.ID, asEditor), &state)
		return state.State == "done"
	})
	// the image variants are the long part, and come last
	if state.Progress.Phase != "images" || state.Progress.Done == 0 {
		t.Errorf("it says how far it came: %+v", state.Progress)
	}
	live := env.handler("live")
	eventually(t, "live serves it", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") == out.ID })
	var list []struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preparations", asEditor), &list)
	if len(list) != 1 || list[0].ID != out.ID || list[0].State != "done" {
		t.Errorf("the list of preparations: %+v", list)
	}
	if w := do(editorial, "GET", "/_camus/api/preparations/nothing", asEditor); w.Code != 404 {
		t.Errorf("an unknown preparation: %d", w.Code)
	}
}

func TestARequestIsApprovedOnceItsReleaseIsPrepared(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	config, _ := os.ReadFile(env.cfgPath)
	config = bytes.Replace(config, []byte("wait: 2m"), []byte("wait: 1ns"), 1)
	if err := os.WriteFile(env.cfgPath, config, 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	env.write("sites/demo/media/picture.jpg", photo(t, 700, 400))
	env.write("sites/demo/picture.yaml", "type: page\ntitle: Picture\nfields:\n  elements:\n    - {type: image, image: ref:/media/picture.jpg}\n")
	w := do(editorial, "POST", "/_camus/api/approvals", `{"message":"with a picture"}`, asAnna)
	var request struct {
		ID         string `json:"id"`
		Preparing  bool   `json:"preparing"`
		MayApprove bool   `json:"may_approve"`
	}
	decodeJSON(t, w, &request)
	if w.Code != 202 || !request.Preparing {
		t.Fatalf("the request is there while its release is being prepared: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/approve", `{}`, asBert); w.Code != 409 {
		t.Errorf("nobody approves it before it is prepared: %d %s", w.Code, w.Body)
	}
	eventuallyWithin(t, 2*time.Minute, "it can be approved", func() bool {
		open := approvalsOf(t, editorial, asBert).Open
		return len(open) == 1 && open[0].MayApprove
	})
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/approve", `{}`, asBert); w.Code != 200 && w.Code != 202 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	eventually(t, "live serves it", func() bool { return do(live, "GET", "/picture").Code == 200 })
}

// The image editor: a part of an image, shrunk, becomes a new image beside it, with the metadata of the original and
// its focal point where it lies in the part; the original stays as it is.
func TestAnImageIsEditedIntoANewOne(t *testing.T) {
	env := newEnv(t)
	original := photo(t, 800, 400)
	env.write("sites/demo/media/photo.jpg", original)
	env.write("sites/demo/media/_meta/photo.jpg.yaml", "alt: Two halves\ncredit: 'Photo: Anna'\nfocus: 75% 50%\ntags: [Red, Blue]\n")
	env.write("sites/demo/media/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`)
	editorial := env.handler("editorial")
	const at = "/_camus/api/sites/demo/image/media/photo.jpg"

	if w := do(editorial, "GET", at); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	info := jsonBody(t, do(editorial, "GET", at, asEditor))
	if info["width"] != 800.0 || info["height"] != 400.0 || info["format"] != "jpeg" || info["lossy"] != true {
		t.Errorf("what the editor sees: %v", info)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/image/media/logo.svg", asEditor); w.Code != 422 {
		t.Errorf("an SVG is no raster image: %d", w.Code)
	}

	// The right half, shrunk to 200 × 200: blue, described like the original, the focal point in its middle.
	w := do(editorial, "POST", at, `{"crop": {"x": 400, "y": 0, "width": 400, "height": 400}, "width": 200, "height": 200,
		"target": "/media/photo-blue.jpg"}`, asEditor)
	made := jsonBody(t, w)
	if w.Code != 201 || made["path"] != "/media/photo-blue.jpg" || made["ref"] != "ref:/media/photo-blue.jpg" ||
		made["width"] != 200.0 || made["format"] != "jpeg" {
		t.Fatalf("a new image: %d %v", w.Code, made)
	}
	created := []byte(env.read("sites/demo/media/photo-blue.jpg"))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(created)); err != nil || cfg.Width != 200 || cfg.Height != 200 {
		t.Errorf("200 × 200: %v %v", cfg, err)
	}
	if side := redOrBlue(t, created); side != "blue" {
		t.Errorf("the right half: %s", side)
	}
	if meta := env.read("sites/demo/media/_meta/photo-blue.jpg.yaml"); !strings.Contains(meta, "alt: Two halves") ||
		!strings.Contains(meta, "Photo: Anna") || !strings.Contains(meta, "focus: 50% 50%") || !strings.Contains(meta, "Blue") {
		t.Errorf("the metadata of the original, the focal point moved along:\n%s", meta)
	}
	if env.read("sites/demo/media/photo.jpg") != original {
		t.Error("the original stays as it is")
	}

	// The left half holds no focal point; as a PNG it ends in .png.
	w = do(editorial, "POST", at, `{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100,
		"format": "png", "target": "/media/photo-red.png"}`, asEditor)
	if w.Code != 201 || redOrBlue(t, []byte(env.read("sites/demo/media/photo-red.png"))) != "red" {
		t.Fatalf("the left half as PNG: %d %s", w.Code, w.Body)
	}
	if meta := env.read("sites/demo/media/_meta/photo-red.png.yaml"); strings.Contains(meta, "focus") || !strings.Contains(meta, "alt:") {
		t.Errorf("a focal point outside the part stays behind:\n%s", meta)
	}

	for body, want := range map[string]int{
		// a file that is there already
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/media/photo-blue.jpg"}`: 409,
		// the ending does not fit the format
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/media/new.png"}`: 400,
		// enlarged, out of shape, outside the image
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 500, "height": 500, "target": "/media/a.jpg"}`:   422,
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 300, "height": 100, "target": "/media/b.jpg"}`:   422,
		`{"crop": {"x": 600, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/media/c.jpg"}`: 422,
		// hidden, or not a medium
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/media/_x.jpg"}`: 400,
		`{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/page.yaml"}`:    400,
	} {
		if w := do(editorial, "POST", at, body, asEditor); w.Code != want {
			t.Errorf("%s: %d, want %d (%s)", body, w.Code, want, w.Body)
		}
	}
	if w := do(editorial, "POST", at, `{"crop": {"x": 0, "y": 0, "width": 400, "height": 400}, "width": 100, "height": 100, "target": "/media/photo-blue.jpg"}`, asEditor); jsonBody(t, w)["exists"] != true {
		t.Error("a conflict says that the file is there")
	}

	// The new image is a medium like any other: listed, and published with the next release.
	list := do(editorial, "GET", "/_camus/api/sites/demo/media", asEditor).Body.String()
	if !strings.Contains(list, `"path":"/media/photo-blue.jpg"`) {
		t.Errorf("the media list names the new image: %.400s", list)
	}
	publish(t, editorial, "new pictures")
}

// Turned a quarter clockwise, the photo (red on the left) has red on top; the focal point turns along.
func TestAnImageIsTurnedIntoANewOne(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/media/photo.jpg", photo(t, 800, 400))
	env.write("sites/demo/media/_meta/photo.jpg.yaml", "focus: 75% 50%\n")
	editorial := env.handler("editorial")
	const at = "/_camus/api/sites/demo/image/media/photo.jpg"
	w := do(editorial, "POST", at, `{"rotate": 90, "crop": {"x": 0, "y": 0, "width": 400, "height": 400},
		"width": 200, "height": 200, "target": "/media/top.jpg"}`, asEditor)
	if w.Code != 201 || redOrBlue(t, []byte(env.read("sites/demo/media/top.jpg"))) != "red" {
		t.Fatalf("the top of the turned photo: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", at, `{"rotate": 90, "crop": {"x": 0, "y": 400, "width": 400, "height": 400},
		"width": 200, "height": 200, "target": "/media/bottom.jpg"}`, asEditor)
	if w.Code != 201 || redOrBlue(t, []byte(env.read("sites/demo/media/bottom.jpg"))) != "blue" {
		t.Fatalf("the bottom of the turned photo: %d %s", w.Code, w.Body)
	}
	// 75% from the left lies 75% from the top once turned: in the lower part, at its middle.
	if meta := env.read("sites/demo/media/_meta/bottom.jpg.yaml"); !strings.Contains(meta, "focus: 50% 50%") {
		t.Errorf("the focal point turned along:\n%s", meta)
	}
	if meta := env.read("sites/demo/media/_meta/top.jpg.yaml"); meta != "source: ref:/media/photo.jpg\n" {
		t.Errorf("no focal point in the upper part, only where it comes from: %s", meta)
	}
	if w := do(editorial, "POST", at, `{"rotate": 45, "crop": {"x": 0, "y": 0, "width": 100, "height": 100},
		"width": 100, "height": 100, "target": "/media/askew.jpg"}`, asEditor); w.Code != 422 {
		t.Errorf("45°: %d", w.Code)
	}
}

// Replaced, the image itself is the edited one: same name, its metadata kept, the focal point moved along; in its own
// format only, and never a GIF.
func TestAnImageIsReplacedByItsEdit(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/media/photo.jpg", photo(t, 800, 400))
	env.write("sites/demo/media/_meta/photo.jpg.yaml", "alt: Blue\nfocus: 75% 50%\n")
	var still bytes.Buffer
	_ = gif.Encode(&still, image.NewPaletted(image.Rect(0, 0, 8, 8), color.Palette{color.Black, color.White}), nil)
	env.write("sites/demo/media/anim.gif", still.String())
	editorial := env.handler("editorial")
	const at = "/_camus/api/sites/demo/image/media/photo.jpg"

	w := do(editorial, "POST", at, `{"replace": true, "crop": {"x": 400, "y": 0, "width": 400, "height": 400},
		"width": 300, "height": 300}`, asEditor)
	made := jsonBody(t, w)
	if w.Code != 201 || made["path"] != "/media/photo.jpg" || made["replaced"] != true {
		t.Fatalf("replaced: %d %v", w.Code, made)
	}
	replaced := []byte(env.read("sites/demo/media/photo.jpg"))
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(replaced)); err != nil || cfg.Width != 300 || redOrBlue(t, replaced) != "blue" {
		t.Errorf("the right half in its place: %v %v", cfg, err)
	}
	if meta := env.read("sites/demo/media/_meta/photo.jpg.yaml"); !strings.Contains(meta, "alt: Blue") || !strings.Contains(meta, "focus: 50% 50%") {
		t.Errorf("its metadata, the focal point moved into the part:\n%s", meta)
	}
	for body, want := range map[string]int{
		`{"replace": true, "format": "png", "crop": {"x": 0, "y": 0, "width": 100, "height": 100}, "width": 100, "height": 100}`: 400,
	} {
		if w := do(editorial, "POST", at, body, asEditor); w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/image/media/anim.gif", `{"replace": true,
		"crop": {"x": 0, "y": 0, "width": 8, "height": 8}, "width": 8, "height": 8}`, asEditor); w.Code != 400 ||
		!strings.Contains(w.Body.String(), "GIF") {
		t.Errorf("a GIF is not replaced: %d %s", w.Code, w.Body)
	}
}

// A new image remembers where it comes from; the original lists it, and can still be deleted, and moving it takes the
// note along.
func TestAnEditedImageRemembersItsSource(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/media/photo.jpg", photo(t, 800, 400))
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/sites/demo/image/media/photo.jpg", `{"crop": {"x": 0, "y": 0, "width": 400,
		"height": 400}, "width": 100, "height": 100, "target": "/media/part.jpg"}`, asEditor)
	if w.Code != 201 || jsonBody(t, w)["meta"].(map[string]any)["source"] != "ref:/media/photo.jpg" {
		t.Fatalf("the new image names its source: %d %s", w.Code, w.Body)
	}
	var list []map[string]any
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites/demo/media", asEditor).Body.Bytes(), &list)
	for _, item := range list {
		if item["path"] == "/media/photo.jpg" && fmt.Sprint(item["derived"]) != "[/media/part.jpg]" {
			t.Errorf("the original lists what was cut out of it: %v", item["derived"])
		}
	}
	// Moved, the original takes the note along; it is no use of it, so it can be deleted.
	if code, body := moveFiles(t, editorial, `{"source": "/sites/demo/media/photo.jpg", "target": "/sites/demo/pictures/photo.jpg"}`); code != 200 {
		t.Fatalf("move: %d %v", code, body)
	}
	if meta := env.read("sites/demo/media/_meta/part.jpg.yaml"); !strings.Contains(meta,
		"source: ref:/pictures/photo.jpg") {
		t.Errorf("the source moved along:\n%s", meta)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/pictures/photo.jpg", asEditor); w.Code != 200 {
		t.Errorf("the original can be deleted: %d %s", w.Code, w.Body)
	}
	publish(t, editorial, "without the original")
}

// The image element of the built-in theme cuts its image as the page asks, on narrow screens as well.
func TestTheImageElementCutsItsImageAsThePageAsks(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/media/photo.jpg", photo(t, 800, 400))
	env.write("sites/demo/picture.yaml", "type: page\ntitle: Picture\nfields:\n  elements:\n"+
		"    - {type: image, image: ref:/media/photo.jpg, ratio: \"4:3\", ratio_narrow: \"1:1\"}\n")
	editorial := env.handler("editorial")
	page := do(editorial, "GET", "/picture", asEditor).Body.String()
	if !strings.Contains(page, `<source media="(max-width: 40rem)" type="image/avif" srcset="/media/photo.jpg?w=320&amp;ar=1x1&amp;fmt=avif`) ||
		!strings.Contains(page, `srcset="/media/photo.jpg?w=320&amp;ar=4x3&amp;fmt=avif`) || !strings.Contains(page, `width="533" height="400"`) {
		t.Errorf("4:3, and square on narrow screens:\n%.3000s", page)
	}
	publish(t, editorial, "a cropped picture")
	env.write("sites/demo/picture.yaml", "type: page\ntitle: Picture\nfields:\n  elements:\n    - {type: image, image: ref:/media/photo.jpg, ratio: sideways}\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"broken"}`, asEditor); w.Code == 201 {
		t.Error("a ratio that is none is refused at publish")
	}
}

// The details of an image and the image editor get the focal point Camus suggests; it is not taken over by itself.
func TestAFocalPointIsSuggested(t *testing.T) {
	env := newEnv(t)
	// gray, with a busy colorful patch low on the left
	canvas := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			switch {
			case x >= 60 && x < 140 && y >= 180 && y < 260 && (x/8+y/8)%2 == 0:
				canvas.Set(x, y, color.RGBA{R: 220, G: 30, B: 40, A: 255})
			case x >= 60 && x < 140 && y >= 180 && y < 260:
				canvas.Set(x, y, color.RGBA{R: 30, G: 60, B: 220, A: 255})
			default:
				canvas.Set(x, y, color.RGBA{R: 128, G: 128, B: 128, A: 255})
			}
		}
	}
	var encoded bytes.Buffer
	_ = jpeg.Encode(&encoded, canvas, &jpeg.Options{Quality: 92})
	env.write("sites/demo/media/wall.jpg", encoded.String())
	editorial := env.handler("editorial")
	meta := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/meta/media/wall.jpg", asEditor))
	suggested, _ := meta["suggested"].(map[string]any)
	focus, ok := media.ParseFocus(suggested["focus"])
	if !ok || focus.X > 40 || focus.Y < 55 {
		t.Errorf("a focal point low on the left is suggested: %v", meta["suggested"])
	}
	if len(meta["meta"].(map[string]any)) != 0 {
		t.Errorf("nothing is taken over by itself: %v", meta["meta"])
	}
	info := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/image/media/wall.jpg", asEditor))
	if info["suggested_focus"] != suggested["focus"] {
		t.Errorf("the editor gets the same suggestion: %v", info)
	}
}

// heicPhoto returns a small HEIC whose left half is red and whose right half is blue, as an iPhone stores a photo.
func heicPhoto(t *testing.T) []byte {
	t.Helper()
	canvas := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			if x < 32 {
				canvas.SetNRGBA(x, y, color.NRGBA{R: 230, A: 255})
			} else {
				canvas.SetNRGBA(x, y, color.NRGBA{B: 230, A: 255})
			}
		}
	}
	var out bytes.Buffer
	if err := heic.Encode(&out, canvas, heic.EncodeOptions{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// An iPhone photo (HEIC) becomes a JPEG at upload, alone or in an archive; switched off, it is refused.
func TestAHEICUploadBecomesAJPEG(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	photo := heicPhoto(t)
	w := do(editorial, "PUT", "/_camus/api/sites/demo/media/media/img-1234.heic", string(photo), asEditor)
	res := jsonBody(t, w)
	if w.Code != 201 || res["path"] != "/media/img-1234.jpg" || res["converted"] != "heic" {
		t.Fatalf("a HEIC becomes a JPEG: %d %v", w.Code, res)
	}
	stored := []byte(env.read("sites/demo/media/img-1234.jpg"))
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(stored)); err != nil || format != "jpeg" || cfg.Width != 64 {
		t.Errorf("stored as a JPEG of 64 px: %v %s %v", cfg, format, err)
	}
	if fileExists(env, "sites/demo/media/img-1234.heic") {
		t.Error("no HEIC is kept")
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/media/media/broken.heic", "no heic at all", asEditor); w.Code != 422 ||
		!strings.Contains(w.Body.String(), "HEIC") {
		t.Errorf("a HEIC that cannot be read: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/sites/demo/unpack/media/vacation", zipOf(map[string]string{"IMG_0001.HEIC": string(photo)}), asEditor)
	if uploaded := list(jsonBody(t, w)["uploaded"]); w.Code != 201 || len(uploaded) != 1 ||
		uploaded[0].(map[string]any)["path"] != "/media/vacation/img_0001.jpg" {
		t.Errorf("a HEIC in an archive: %d %s", w.Code, w.Body)
	}

	config, _ := os.ReadFile(env.cfgPath)
	_ = os.WriteFile(env.cfgPath, bytes.Replace(config, []byte("media: {max_upload_bytes: 4096}"),
		[]byte("media: {max_upload_bytes: 4096, convert_heic: false}"), 1), 0o644)
	if w := do(env.handler("editorial"), "PUT", "/_camus/api/sites/demo/media/media/off.heic", string(photo), asEditor); w.Code != 400 {
		t.Errorf("switched off, a HEIC is a type that is not allowed: %d %s", w.Code, w.Body)
	}
}
