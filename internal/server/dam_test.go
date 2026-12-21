package server_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The media as a small digital asset management (docs/DAM.md, stage 1): what a file says about itself fills its
// metadata, the description, caption and credit of a medium apply where a page says nothing, a file whose rights
// expired leaves the site by itself, and the media list says where each file is used and what it lacks.

const damXMP = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/"
 xmlns:Iptc4xmpCore="http://iptc.org/std/Iptc4xmpCore/1.0/xmlns/" photoshop:Credit="Photo: Anna Berg">
<dc:description><rdf:Alt><rdf:li xml:lang="x-default">Stage at the summer festival</rdf:li></rdf:Alt></dc:description>
<dc:rights><rdf:Alt><rdf:li xml:lang="x-default">© 2026 Anna Berg</rdf:li></rdf:Alt></dc:rights>
<Iptc4xmpCore:AltTextAccessibility><rdf:Alt><rdf:li xml:lang="x-default">Five musicians on a stage</rdf:li></rdf:Alt></Iptc4xmpCore:AltTextAccessibility>
<dc:subject><rdf:Bag><rdf:li>Summer festival</rdf:li><rdf:li>Stage</rdf:li></rdf:Bag></dc:subject>
</rdf:Description></rdf:RDF></x:xmpmeta>`

// jpegWithXMP returns a small JPEG that carries an XMP packet.
func jpegWithXMP(t *testing.T, xmp string) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := range 6 {
		for x := range 8 {
			canvas.Set(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 40), B: 120, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, canvas, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatal(err)
	}
	segment := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), xmp...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(segment)+2))
	out = append(out, segment...)
	return append(out, encoded.Bytes()[2:]...)
}

// An upload takes over what the file says into the empty fields of its metadata, never over what somebody entered;
// the dialog gets it as "embedded", and files that are there already get it on request.
func TestAnUploadTakesOverWhatTheFileSays(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	picture := jpegWithXMP(t, damXMP)

	w := do(editorial, "PUT", "/_camus/api/sites/demo/media/media/stage.jpg", string(picture), asEditor)
	res := jsonBody(t, w)
	if w.Code != 201 || !reflect.DeepEqual(res["imported"], []any{"alt", "caption", "credit", "license", "tags"}) {
		t.Fatalf("upload: %d %v", w.Code, res)
	}
	meta, _ := res["meta"].(map[string]any)
	if meta["alt"] != "Five musicians on a stage" || meta["credit"] != "Photo: Anna Berg" || meta["license"] != "© 2026 Anna Berg" {
		t.Errorf("the metadata after the upload: %v", meta)
	}
	if saved := env.read("sites/demo/media/_meta/stage.jpg.yaml"); !strings.HasPrefix(saved, "alt: Five musicians on a stage\ncaption: Stage at the summer festival\ncredit:") {
		t.Errorf("in the order of the schema: %q", saved)
	}

	// What somebody entered stays; tags are added to those there are.
	version := versionOf(t, editorial, "/media/stage.jpg")
	if code, res := metaCall(t, editorial, "/media/stage.jpg", map[string]any{"meta": map[string]any{"alt": "Own description", "tags": []any{"Own"}}, "version": version}); code != 200 {
		t.Fatalf("write: %d %v", code, res)
	}
	w = do(editorial, "PUT", "/_camus/api/sites/demo/media/media/stage.jpg", string(picture), asEditor)
	res = jsonBody(t, w)
	meta, _ = res["meta"].(map[string]any)
	if w.Code != 201 || !reflect.DeepEqual(res["imported"], []any{"caption", "credit", "license", "tags"}) || meta["alt"] != "Own description" || !reflect.DeepEqual(tagsOf(meta), []string{"Own", "Summer festival", "Stage"}) {
		t.Errorf("upload again: %d %v", w.Code, res)
	}
	code, got := metaCall(t, editorial, "/media/stage.jpg", nil)
	embedded, _ := got["embedded"].(map[string]any)
	if code != 200 || embedded["alt"] != "Five musicians on a stage" || embedded["caption"] != "Stage at the summer festival" {
		t.Errorf("the dialog gets what the file says: %d %v", code, got)
	}

	// A file that says nothing, and one of a kind without these fields.
	if res := jsonBody(t, do(editorial, "PUT", "/_camus/api/sites/demo/media/media/flyer.pdf", "%PDF-1.4\n", asEditor)); len(list(res["imported"])) != 0 || fileExists(env, "sites/demo/media/_meta/flyer.pdf.yaml") {
		t.Errorf("a PDF: %v", res)
	}
	if code, got := metaCall(t, editorial, "/media/flyer.pdf", nil); code != 200 || len(got["embedded"].(map[string]any)) != 0 {
		t.Errorf("a PDF says nothing: %v", got)
	}
	if code, got := metaCall(t, editorial, "/media", nil); code != 200 || got["embedded"] != nil {
		t.Errorf("a folder has nothing embedded: %v", got)
	}

	// Files that are there already, many at once.
	env.write("sites/demo/media/old.jpg", string(picture))
	take := func(body string) (int, map[string]any) {
		w := do(editorial, "POST", "/_camus/api/sites/demo/embedded", body, asEditor)
		return w.Code, jsonBody(t, w)
	}
	code, res = take(`{"paths":["/media/old.jpg","/media/flyer.pdf","/media/stage.jpg"]}`)
	changed, _ := res["changed"].(map[string]any)
	if code != 200 || len(changed) != 1 || changed["/media/old.jpg"].(map[string]any)["credit"] != "Photo: Anna Berg" {
		t.Errorf("take over: %d %v", code, res)
	}
	if code, res = take(`{"paths":["/media/old.jpg"]}`); code != 200 || len(res["changed"].(map[string]any)) != 0 {
		t.Errorf("nothing left to take over: %d %v", code, res)
	}
	if code, res = take(`{"paths":["/media"]}`); code != 400 {
		t.Errorf("a folder: %d %v", code, res)
	}
	if code, res = take(`{"paths":[]}`); code != 400 {
		t.Errorf("no paths: %d %v", code, res)
	}
}

// The description, the caption and the credit of a medium apply where a page says nothing of its own; an image marked
// as decoration gets an empty alt text, and so does a card.
func TestTheMediumDescribesItsImage(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/news/img/_meta/pic.png.yaml", "alt: A red square\ncaption: The square in detail\ncredit: \"Photo: Anna Berg\"\n")
	env.write("sites/demo/news/img/decor.png", env.read("sites/demo/news/img/pic.png"))
	env.write("sites/demo/news/img/_meta/decor.png.yaml", "alt: Not read\ndecorative: true\n")
	env.write("sites/demo/gallery.yaml", `type: page
title: Gallery
fields:
  image: ref:/news/img/pic.png
  elements:
    - {type: image, image: ref:/news/img/pic.png}
    - {type: image, image: ref:/news/img/pic.png, alt: Own description, caption: Own caption}
    - {type: image, image: ref:/news/img/decor.png}
`)
	editorial := env.handler("editorial")
	body := do(editorial, "GET", "/gallery", asEditor).Body.String()
	alts := regexp.MustCompile(`<img[^>]*alt="([^"]*)"`).FindAllStringSubmatch(body, -1)
	var got []string
	for _, m := range alts {
		got = append(got, m[1])
	}
	want := []string{"A red square", "A red square", "Own description", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("alt texts: %q\n%s", got, body)
	}
	for _, part := range []string{
		`<p class="credit">Photo: Anna Berg</p>`,
		`<figcaption>The square in detail <span class="credit">Photo: Anna Berg</span></figcaption>`,
		`<figcaption>Own caption <span class="credit">Photo: Anna Berg</span></figcaption>`,
	} {
		if !strings.Contains(body, part) {
			t.Errorf("missing %s in\n%s", part, body)
		}
	}
	if strings.Contains(body, "Not read") {
		t.Error("a decoration has no description")
	}
}

// From the day after "expires" a file leaves the site by itself: the pages leave it out, the live server answers 410,
// and until then nothing caches it, or a page with it, beyond that point. Editors still see it.
func TestExpiredMediaLeaveTheSite(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/news/img/old.png", env.read("sites/demo/news/img/pic.png"))
	env.write("sites/demo/news/img/_meta/old.png.yaml", "expires: 2020-01-31\n")
	soon := time.Now().UTC().Add(48 * time.Hour).Format("2006-01-02") // usable up to and including that day
	env.write("sites/demo/news/img/_meta/pic.png.yaml", "expires: "+soon+"\n")
	env.write("sites/demo/pictures.yaml", "type: page\ntitle: Pictures\nfields:\n  image: ref:/news/img/old.png\n  elements:\n    - {type: image, image: ref:/news/img/pic.png}\n")
	editorial := env.handler("editorial")
	release := publish(t, editorial, "with expiry")
	live := env.handler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == release
	})

	page := do(live, "GET", "/pictures")
	if page.Code != 200 || strings.Contains(page.Body.String(), "old.png") || !strings.Contains(page.Body.String(), "pic.png") {
		t.Errorf("the page leaves out what expired: %d %s", page.Code, page.Body)
	}
	if w := do(live, "GET", "/news/img/old.png"); w.Code != 410 {
		t.Errorf("expired, live: %d", w.Code)
	}
	if w := do(live, "GET", "/news/img/old.png?w=320"); w.Code != 410 {
		t.Errorf("expired, a variant: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/news/img/old.png", asEditor); w.Code != 200 {
		t.Errorf("editors still see it: %d", w.Code)
	}
	w := do(live, "GET", "/news/img/pic.png")
	maxAge := regexp.MustCompile(`max-age=(\d+)`).FindStringSubmatch(w.Header().Get("Cache-Control"))
	if w.Code != 200 || maxAge == nil || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("not expired yet: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if seconds, _ := strconv.Atoi(maxAge[1]); seconds <= 0 || seconds > 3*24*3600 {
		t.Errorf("cacheable only until the expiry: %s", maxAge[1])
	}
}

// The media list says where every file is used and what it lacks; the notices sum it up.
func TestTheMediaListSaysWhatTheFilesLack(t *testing.T) {
	env := relocationSite(t)
	// pic.png: shown by news/b (image, no image_alt) and linked from the home page (hero)
	env.write("sites/demo/news/img/described.png", env.read("sites/demo/news/img/pic.png"))
	env.write("sites/demo/news/img/own.png", env.read("sites/demo/news/img/pic.png"))
	env.write("sites/demo/news/img/free.png", env.read("sites/demo/news/img/pic.png"))
	env.write("sites/demo/news/img/_meta/described.png.yaml", "alt: Described\nexpires: 2020-01-31\n")
	env.write("sites/demo/news/img/_meta/free.png.yaml", "expires: "+time.Now().Add(10*24*time.Hour).Format("2006-01-02")+"\n")
	env.write("sites/demo/own.yaml", "type: page\ntitle: Own\nfields:\n  image: ref:/news/img/own.png\n  image_alt: Own description\n  more: ref:/news/img/described.png\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  settings:\n    logo: ref:/news/img/free.png\n")
	editorial := env.handler("editorial")

	media := mediaByPath(t, editorial)
	check := func(rel string, usedBy []any, undescribed, expired, expiring bool) {
		t.Helper()
		item := media[rel]
		if !reflect.DeepEqual(item["used_by"], usedBy) || (item["undescribed"] == true) != undescribed ||
			(item["expired"] == true) != expired || (item["expiring"] == true) != expiring {
			t.Errorf("%s: %v", rel, item)
		}
	}
	check("/news/img/pic.png", []any{"/sites/demo/index.yaml", "/sites/demo/news/b.yaml"}, true, false, false)
	check("/news/img/described.png", []any{"/sites/demo/own.yaml"}, false, true, false)
	check("/news/img/own.png", []any{"/sites/demo/own.yaml"}, false, false, false)
	check("/news/img/free.png", []any{"/sites/demo/_site.yaml"}, false, false, true) // the theme describes a logo
	if media["/news/img/described.png"]["expires_at"] != "2020-02-01T00:00:00Z" {
		t.Errorf("expires_at: %v", media["/news/img/described.png"]["expires_at"])
	}

	notices := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/media-notices", asEditor))
	if notices["undescribed"] != float64(1) || notices["expired"] != float64(1) || notices["expiring"] != float64(1) || len(list(notices["files"])) != 3 {
		t.Errorf("notices: %v", notices)
	}

	// Described in the media, the image lacks nothing any more.
	if code, res := metaCall(t, editorial, "/news/img/pic.png", map[string]any{"meta": map[string]any{"decorative": true}, "version": ""}); code != 200 {
		t.Fatalf("decorative: %d %v", code, res)
	}
	if media = mediaByPath(t, editorial); media["/news/img/pic.png"]["undescribed"] == true {
		t.Errorf("decoration needs no description: %v", media["/news/img/pic.png"])
	}
	// "no" is not written
	if code, res := metaCall(t, editorial, "/news/img/own.png", map[string]any{"meta": map[string]any{"decorative": false, "credit": "X"}, "version": ""}); code != 200 || fmt.Sprint(res["meta"]) != "map[credit:X]" {
		t.Errorf("decorative: false: %d %v", code, res)
	}
}
