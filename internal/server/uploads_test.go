package server_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Stage 2 of docs/DAM.md: uploads lose their location, duplicates are named (or refused), the quota holds, an archive
// is unpacked into a folder, fields are set for many files at once, and a site can require descriptions of its images.

// jpegWithGPS returns a small JPEG whose EXIF data hold a GPS latitude (three rationals outside the entry).
func jpegWithGPS(t *testing.T) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	order := binary.LittleEndian
	var tiff bytes.Buffer
	tiff.WriteString("II")
	for _, value := range []any{
		uint16(42), uint32(8), // IFD0 at 8
		uint16(1), uint16(0x8825), uint16(4), uint32(1), uint32(26), uint32(0), // its one entry: the GPS IFD at 26
		uint16(1), uint16(2), uint16(5), uint32(3), uint32(44), uint32(0), // the latitude: 3 rationals at 44
		[]uint32{52, 1, 7, 1, 1234, 100},
	} {
		if err := binary.Write(&tiff, order, value); err != nil {
			t.Fatal(err)
		}
	}
	segment := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(segment)+2))
	out = append(out, segment...)
	return append(out, encoded.Bytes()[2:]...)
}

func uploadTo(t *testing.T, h http.Handler, site, rel string, data []byte, query string) (int, map[string]any) {
	t.Helper()
	w := do(h, "PUT", "/_camus/api/sites/"+site+"/media"+rel+query, string(data), asEditor)
	return w.Code, jsonBody(t, w)
}

func TestUploadsLoseTheirLocationAndNameTheirTwins(t *testing.T) {
	env := librarySite(t)
	editorial := env.handler("editorial")
	photo := jpegWithGPS(t)

	code, res := uploadTo(t, editorial, "demo", "/media/photo.jpg", photo, "")
	if code != 201 || res["location_removed"] != true || len(list(res["duplicates"])) != 0 {
		t.Fatalf("upload: %d %v", code, res)
	}
	stored := []byte(env.read("sites/demo/media/photo.jpg"))
	if len(stored) != len(photo) || bytes.Equal(stored, photo) || bytes.Contains(stored, []byte{52, 0, 0, 0, 1, 0, 0, 0, 7}) {
		t.Error("the latitude is still in the stored file")
	}
	if _, err := jpeg.Decode(bytes.NewReader(stored)); err != nil {
		t.Errorf("the picture stays a picture: %v", err)
	}

	// The same picture again, elsewhere: its twin is named (after the location went, both are the same).
	code, res = uploadTo(t, editorial, "demo", "/media/copy.jpg", photo, "")
	if dups := list(res["duplicates"]); code != 201 || len(dups) != 1 || dups[0].(map[string]any)["ref"] != "ref:/media/photo.jpg" {
		t.Errorf("a twin: %d %v", code, res)
	}
	if media := mediaByPath(t, editorial); !reflect.DeepEqual(media["/media/photo.jpg"]["twins"], []any{"ref:/media/copy.jpg"}) || media["/news/img/pic.png"]["twins"] == nil {
		t.Errorf("the media list names the twins: %v", media["/media/photo.jpg"])
	}
	// Refused: nothing is written, and the answer names the twins.
	code, res = uploadTo(t, editorial, "demo", "/media/one-more.jpg", photo, "?duplicates=refuse")
	if code != 409 || len(list(res["duplicates"])) != 2 || fileExists(env, "sites/demo/media/one-more.jpg") {
		t.Errorf("refused: %d %v", code, res)
	}
	// Uploading a file anew under its own name is no twin of itself.
	if code, res = uploadTo(t, editorial, "demo", "/media/photo.jpg", photo, "?duplicates=refuse"); code != 409 || len(list(res["duplicates"])) != 1 {
		t.Errorf("the same name: %d %v", code, res)
	}
	// A twin in the library counts for a site, and the twins in the sites for the library.
	logo := []byte(env.read("library/media/logo.png"))
	if code, res = uploadTo(t, editorial, "blog", "/media/logo-copy.png", logo, "?duplicates=refuse"); code != 409 || !strings.Contains(fmtJSON(res["duplicates"]), `"ref":"lib:/media/logo.png"`) {
		t.Errorf("the library's: %d %v", code, res)
	}
	if code, res = uploadTo(t, editorial, "library", "/media/photo.jpg", photo, ""); code != 201 || !strings.Contains(fmtJSON(res["duplicates"]), `"site":"demo"`) {
		t.Errorf("the sites': %d %v", code, res)
	}
}

func TestTheQuotaOfASite(t *testing.T) {
	env := librarySite(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nquota: 3KB\n")
	editorial := env.handler("editorial")
	storage := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/storage", asEditor))
	used := int64(storage["used"].(float64))
	if storage["quota"] != float64(3000) || used == 0 {
		t.Fatalf("storage: %v", storage)
	}
	code, res := uploadTo(t, editorial, "demo", "/media/gross.txt", bytes.Repeat([]byte("x"), int(3000-used)+1), "")
	if code != 507 || !strings.Contains(res["error"].(string), "quota of demo is used up") || fileExists(env, "sites/demo/media/gross.txt") {
		t.Errorf("over the quota: %d %v", code, res)
	}
	if code, res = uploadTo(t, editorial, "demo", "/media/small.txt", bytes.Repeat([]byte("x"), int(3000-used)), ""); code != 201 {
		t.Errorf("up to the quota: %d %v", code, res)
	}
	if storage := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/blog/storage", asEditor)); storage["quota"] != float64(0) {
		t.Errorf("no quota for the blog: %v", storage)
	}
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nquota: plenty\n")
	if w := do(editorial, "GET", "/_camus/api/site-store", asAdmin); !strings.Contains(w.Body.String(), `invalid quota \"plenty\"`) {
		t.Errorf("an invalid quota: %s", w.Body)
	}
}

func TestAnArchiveIsUnpackedIntoAFolder(t *testing.T) {
	env := librarySite(t)
	editorial := env.handler("editorial")
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for name, data := range map[string][]byte{
		"Festival/Bühne 1.JPG":   jpegWithXMP(t, damXMP),
		"Festival/Program.TXT":   []byte("Program"),
		"script.js":              []byte("alert(1)"),
		"__MACOSX/Festival/._x":  []byte("x"),
		"../../escape.txt":       []byte("upward"),
		"Festival/.hidden.txt":   []byte("x"),
		"Festival/disguised.png": []byte("<html><script>x</script>"),
		"Festival/copy-logo.png": []byte(env.read("library/media/logo.png")),
	} {
		f, _ := zw.Create(name)
		_, _ = f.Write(data)
	}
	_ = zw.Close()
	w := do(editorial, "POST", "/_camus/api/sites/demo/unpack/media/archive?duplicates=refuse", archive.String(), asEditor)
	res := jsonBody(t, w)
	var paths []string
	for _, u := range list(res["uploaded"]) {
		paths = append(paths, u.(map[string]any)["path"].(string))
	}
	if w.Code != 201 || !sameSet(paths, []string{"/media/archive/escape.txt", "/media/archive/festival/buehne-1.jpg", "/media/archive/festival/program.txt"}) {
		t.Fatalf("unpacked: %d %v", w.Code, res)
	}
	if !strings.Contains(env.read("sites/demo/media/archive/festival/_meta/buehne-1.jpg.yaml"), "Five musicians") {
		t.Error("what the picture says is taken over")
	}
	skipped := fmtJSON(res["skipped"])
	for _, want := range []string{"script.js", ".hidden.txt", "disguised.png", "copy-logo.png"} {
		if !strings.Contains(skipped, want) {
			t.Errorf("not skipped: %s in %s", want, skipped)
		}
	}
	if strings.Contains(skipped, "MACOSX") {
		t.Errorf("the resource forks of macOS are no files: %s", skipped)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/unpack/media", "no zip", asEditor); w.Code != 422 {
		t.Errorf("no archive: %d", w.Code)
	}
}

func sameSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]int{}
	for _, x := range got {
		seen[x]++
	}
	for _, x := range want {
		seen[x]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

func TestFieldsForManyFilesAtOnce(t *testing.T) {
	env := librarySite(t)
	env.write("sites/demo/media/plan.pdf", "%PDF-1.4\n")
	editorial := env.handler("editorial")
	change := func(body string) (int, map[string]any) {
		w := do(editorial, "POST", "/_camus/api/sites/demo/meta", body, asEditor)
		return w.Code, jsonBody(t, w)
	}
	code, res := change(`{"paths":["/news/img/pic.png","/media/plan.pdf"],"set":{"credit":"Photo: Anna","alt":"A picture","expires":"2030-01-01"}}`)
	if code != 200 || len(res["changed"].(map[string]any)) != 2 {
		t.Fatalf("set: %d %v", code, res)
	}
	if env.read("sites/demo/news/img/_meta/pic.png.yaml") != "alt: A picture\ncredit: \"Photo: Anna\"\nexpires: \"2030-01-01\"\n" {
		t.Errorf("the picture: %q", env.read("sites/demo/news/img/_meta/pic.png.yaml"))
	}
	if strings.Contains(env.read("sites/demo/media/_meta/plan.pdf.yaml"), "alt") {
		t.Error("a PDF has no image description")
	}
	if code, res = change(`{"paths":["/news/img/pic.png"],"unset":["expires"]}`); code != 200 || strings.Contains(env.read("sites/demo/news/img/_meta/pic.png.yaml"), "expires") {
		t.Errorf("unset: %d %v", code, res)
	}
	for body, want := range map[string]int{
		`{"paths":["/news/img/pic.png"],"set":{"tags":["x"]}}`:     400,
		`{"paths":["/news/img/pic.png"],"set":{"color":"red"}}`:    400,
		`{"paths":["/news/img/pic.png"],"set":{"expires":"soon"}}`: 422,
		`{"paths":["/news/img"],"set":{"credit":"x"}}`:             400,
		`{"paths":[],"set":{"credit":"x"}}`:                        400,
		`{"paths":["/news/img/pic.png","/no/such.png"],"set":{}}`:  400,
	} {
		if code, res := change(body); code != want {
			t.Errorf("%s: want %d, got %d %v", body, want, code, res)
		}
	}
	if code, res := change(`{"paths":["/media/logo.png"],"set":{"credit":"x"}}`); code != 404 {
		t.Errorf("a file of the library is none of the site: %d %v", code, res)
	}
}

// A site that requires accessibility refuses a release that adds or changes a page with an error in its content: an
// image without a description, a table without a header. A warning (a link that says "here") holds nothing up, and neither
// do the pages that do not change.
func TestASiteCanRequireAccessibility(t *testing.T) {
	env := librarySite(t)
	editorial := env.handler("editorial")
	publish(t, editorial, "before") // the old pages with undescribed images are live
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\naccessibility: required\n")

	// An unchanged page with an undescribed image holds nothing up, nor does a link that says "here".
	env.write("sites/demo/new.yaml", "type: page\ntitle: New\nfields:\n  body: Sign up [here](ref:/news).\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asEditor); w.Code != 201 {
		t.Fatalf("nothing changed but a warning: %d %s", w.Code, w.Body)
	}
	// A changed page with images without a description and a table without a header is refused, also in the dry run
	// and in a partial publish.
	env.write("sites/demo/new.yaml", `type: page
title: New
fields:
  body: |
    | Day | Band |
    | Friday | The Lindens |
  image: ref:/news/img/pic.png
  elements:
    - {type: image, image: "lib:/media/free.png"}
    - {type: image, image: "lib:/media/logo.png"}
`)
	for _, body := range []string{`{"dry_run":true}`, `{}`, `{"paths":["/sites/demo/new.yaml"]}`} {
		w := do(editorial, "POST", "/_camus/api/publish", body, asEditor)
		var refused struct {
			Error         string
			Accessibility []struct {
				Path     string
				Errors   int
				Findings []struct{ Rule, Text, Field string }
			}
		}
		if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &refused) != nil || len(refused.Accessibility) != 1 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		page := refused.Accessibility[0]
		var found []string
		for _, finding := range page.Findings {
			found = append(found, finding.Rule+" "+finding.Text+" "+finding.Field)
		}
		want := []string{
			"image-description /news/img/pic.png fields.image",
			"image-description lib:/media/free.png fields.elements.0.image",
			"table-headers  fields.body",
		}
		if page.Path != "/sites/demo/new.yaml" || page.Errors != 3 || !reflect.DeepEqual(found, want) ||
			!strings.Contains(refused.Error, "1 page(s) with barriers for people with disabilities") {
			t.Errorf("%s: %+v\n got %v\nwant %v", body, refused, found, want)
		}
	}
	// Described on the page or in the media, and the table with its header, it goes.
	env.write("sites/demo/new.yaml", `type: page
title: New
fields:
  body: |
    | Day | Band |
    |---|---|
    | Friday | The Lindens |
  image: ref:/news/img/pic.png
  image_alt: A red square
  elements:
    - {type: image, image: "lib:/media/free.png"}
`)
	env.write("library/media/_meta/free.png.yaml", "decorative: true\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asEditor); w.Code != 201 {
		t.Errorf("fixed: %d %s", w.Code, w.Body)
	}
}
