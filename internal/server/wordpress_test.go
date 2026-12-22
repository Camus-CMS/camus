package server_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The import from WordPress through the editorial API: the files come from an archive or from the old site, the pages
// are written with links to them, the navigation and the list of posts on the home page follow, and an import that
// is repeated takes only what is still missing.

// wordpressExport is a small export of WordPress whose old site is at %[1]s: a post with a cover image, an image that
// the old site lost, a page and a menu.
const wordpressExport = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/"
	xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<title>Garden Club</title>
	<link>%[1]s</link>
	<language>en-US</language>
	<wp:wxr_version>1.2</wp:wxr_version>
	<item>
		<title>Ripe tomatoes</title>
		<wp:post_id>10</wp:post_id>
		<wp:status>inherit</wp:status>
		<wp:post_parent>1</wp:post_parent>
		<wp:post_type>attachment</wp:post_type>
		<excerpt:encoded><![CDATA[Our first harvest]]></excerpt:encoded>
		<wp:attachment_url>%[1]s/wp-content/uploads/2024/05/tomatoes.jpg</wp:attachment_url>
		<wp:postmeta><wp:meta_key>_wp_attachment_image_alt</wp:meta_key><wp:meta_value>Red tomatoes on the vine</wp:meta_value></wp:postmeta>
	</item>
	<item>
		<title>Lost</title>
		<wp:post_id>11</wp:post_id>
		<wp:status>inherit</wp:status>
		<wp:post_type>attachment</wp:post_type>
		<wp:attachment_url>%[1]s/wp-content/uploads/2024/05/lost.jpg</wp:attachment_url>
	</item>
	<item>
		<title>Hello world</title>
		<link>%[1]s/2024/05/hello-world/</link>
		<wp:post_id>1</wp:post_id>
		<wp:post_date>2024-05-12 14:30:00</wp:post_date>
		<wp:post_name>hello-world</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>post</wp:post_type>
		<category domain="post_tag" nicename="tomatoes"><![CDATA[Tomatoes]]></category>
		<content:encoded><![CDATA[<!-- wp:paragraph --><p>Read <a href="%[1]s/about/">about us</a>.</p><!-- /wp:paragraph -->
<!-- wp:image {"id":11} --><figure class="wp-block-image"><img src="%[1]s/wp-content/uploads/2024/05/lost.jpg" alt="Gone" class="wp-image-11"/></figure><!-- /wp:image -->]]></content:encoded>
		<wp:postmeta><wp:meta_key>_thumbnail_id</wp:meta_key><wp:meta_value>10</wp:meta_value></wp:postmeta>
	</item>
	<item>
		<title>About us</title>
		<link>%[1]s/about/</link>
		<wp:post_id>20</wp:post_id>
		<wp:post_name>about</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>page</wp:post_type>
		<content:encoded><![CDATA[<p>We grow things.</p>]]></content:encoded>
	</item>
	<item>
		<title>About</title>
		<wp:post_id>40</wp:post_id>
		<wp:status>publish</wp:status>
		<wp:post_type>nav_menu_item</wp:post_type>
		<category domain="nav_menu" nicename="main"><![CDATA[Main]]></category>
		<wp:postmeta><wp:meta_key>_menu_item_type</wp:meta_key><wp:meta_value>post_type</wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key>_menu_item_object_id</wp:meta_key><wp:meta_value>20</wp:meta_value></wp:postmeta>
	</item>
</channel>
</rss>
`

// smallJPEG is a picture small enough for the uploads of the tests (4 KB).
func smallJPEG(t *testing.T) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// oldSite serves the uploads of the old site of WordPress: the tomatoes, not the lost picture.
func oldSite(t *testing.T, photo []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/wp-content/uploads/2024/05/tomatoes.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(photo)
	}))
	t.Cleanup(server.Close)
	return server
}

// allowPrivateAddresses lets the import fetch from the old site of a test, which is on this computer.
func allowPrivateAddresses(testEnv *env) {
	testEnv.t.Helper()
	cfg, err := os.ReadFile(testEnv.cfgPath)
	if err != nil {
		testEnv.t.Fatal(err)
	}
	changed := strings.Replace(string(cfg), "media: {max_upload_bytes: 4096}",
		"media: {max_upload_bytes: 4096, import_private_addresses: true}", 1)
	if err := os.WriteFile(testEnv.cfgPath, []byte(changed), 0o644); err != nil {
		testEnv.t.Fatal(err)
	}
}

// importWordPress sends an export to the import of a site and returns the report at the end of the answer, and every
// line before it.
func importWordPress(
	t *testing.T,
	handler http.Handler,
	site, query, body string,
	opts ...func(*http.Request),
) (map[string]any, []map[string]any) {
	t.Helper()
	return importFrom(t, handler, "/_camus/api/sites/"+site+"/import/wordpress"+query, body, opts...)
}

// importFrom sends an export to the import at target (that of WordPress or of TYPO3) and returns the report at the
// end of the answer, and every line before it.
func importFrom(
	t *testing.T,
	handler http.Handler,
	target, body string,
	opts ...func(*http.Request),
) (map[string]any, []map[string]any) {
	t.Helper()
	args := []any{body, asEditor}
	for _, option := range opts {
		args = append(args, option)
	}
	w := do(handler, "POST", target, args...)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	var lines []map[string]any
	var report map[string]any
	for _, text := range strings.Split(strings.TrimSpace(w.Body.String()), "\n") {
		var line map[string]any
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("a line of the answer: %q", text)
		}
		if line["error"] != nil {
			t.Fatalf("the import stopped: %v", line["error"])
		}
		if found, ok := line["report"].(map[string]any); ok {
			report = found
		}
		lines = append(lines, line)
	}
	if report == nil || lines[len(lines)-1]["done"] != true {
		t.Fatalf("no report at the end: %s", w.Body)
	}
	return report, lines
}

func TestASiteIsImportedFromWordPress(t *testing.T) {
	env := newEnv(t)
	allowPrivateAddresses(env)
	old := oldSite(t, smallJPEG(t))
	editorial := env.handler("editorial")
	export := fmt.Sprintf(wordpressExport, old.URL)

	report, lines := importWordPress(t, editorial, "blog", "", export)
	if report["pages"] != float64(3) || report["redirects"] != float64(1) || report["files"] != float64(1) ||
		report["navigation"] != true || report["home"] != true || report["language"] != "en" {
		t.Fatalf("report: %v", report)
	}
	if missing := fmtJSON(report["missing"]); !strings.Contains(missing, `"path":"media/2024/05/lost.jpg"`) ||
		!strings.Contains(missing, "404") {
		t.Errorf("the lost picture is named: %s", missing)
	}
	if !strings.Contains(fmtJSON(lines), `{"done":2,"step":"files","total":2}`) {
		t.Errorf("the progress: %v", lines)
	}
	post := env.read("sites/blog/posts/hello-world.yaml")
	for _, want := range []string{"type: article", "image: ref:/media/2024/05/tomatoes.jpg", "ref:/about", "Tomatoes"} {
		if !strings.Contains(post, want) {
			t.Errorf("the post lacks %q:\n%s", want, post)
		}
	}
	if strings.Contains(post, "ref:/media/2024/05/lost.jpg") || !strings.Contains(post, "[Gone](http") {
		t.Errorf("a picture that could not be fetched is a link to its old address:\n%s", post)
	}
	meta := env.read("sites/blog/media/2024/05/_meta/tomatoes.jpg.yaml")
	if !strings.Contains(meta, "alt: Red tomatoes on the vine") || !strings.Contains(meta, "caption: Our first harvest") {
		t.Errorf("the descriptions from WordPress: %q", meta)
	}
	if redirect := env.read("sites/blog/2024/05/hello-world.yaml"); !strings.Contains(redirect, "type: redirect") ||
		!strings.Contains(redirect, "ref:/posts/hello-world") {
		t.Errorf("the old address leads to the post: %s", redirect)
	}
	if home := env.read("sites/blog/index.yaml"); !strings.Contains(home, "title: Blog") ||
		!strings.Contains(home, "type: article-list") || !strings.Contains(home, "source: /posts") {
		t.Errorf("the home page lists the posts: %s", home)
	}
	if navigation := env.read("sites/blog/_navigation.yaml"); !strings.Contains(navigation, "ref:/about") {
		t.Errorf("the menu: %s", navigation)
	}

	// Again, after an editor changed the post: what is there stays, nothing is written twice.
	env.write("sites/blog/posts/hello-world.yaml", "type: article\ntitle: Changed\n")
	report, _ = importWordPress(t, editorial, "blog", "", export)
	if report["pages"] != float64(0) || report["files"] != float64(0) || report["navigation"] != false ||
		report["home"] != false || !strings.Contains(fmtJSON(report["there"]), "posts/hello-world.yaml") ||
		!strings.Contains(fmtJSON(report["there"]), "media/2024/05/tomatoes.jpg") {
		t.Errorf("a repeated import: %v", report)
	}
	if env.read("sites/blog/posts/hello-world.yaml") != "type: article\ntitle: Changed\n" {
		t.Error("the changed post was overwritten")
	}
}

func TestAnArchiveBringsTheFilesOfTheExport(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for name, data := range map[string][]byte{
		// the old site is gone: no file is fetched from it
		"garden/export.xml": []byte(fmt.Sprintf(wordpressExport, "http://127.0.0.1:1")),
		"garden/wp-content/uploads/2024/05/tomatoes.jpg":         smallJPEG(t),
		"garden/wp-content/uploads/2024/05/tomatoes-150x150.jpg": smallJPEG(t),
	} {
		f, _ := zw.Create(name)
		_, _ = f.Write(data)
	}
	_ = zw.Close()

	report, _ := importWordPress(t, editorial, "blog", "?dry_run=true&posts=news/archive", archive.String())
	if report["dry_run"] != true || report["pages"] != float64(3) || report["files"] != float64(2) ||
		fileExists(env, "sites/blog/news/archive/hello-world.yaml") || fileExists(env, "sites/blog/media") {
		t.Fatalf("a dry run writes nothing: %v", report)
	}
	report, _ = importWordPress(t, editorial, "blog", "?posts=news/archive", archive.String())
	if report["files"] != float64(1) || !strings.Contains(fmtJSON(report["missing"]), "lost.jpg") {
		t.Errorf("the file comes from the archive, without asking the old site: %v", report)
	}
	if !fileExists(env, "sites/blog/media/2024/05/tomatoes.jpg") ||
		!strings.Contains(env.read("sites/blog/news/archive/hello-world.yaml"), "ref:/media/2024/05/tomatoes.jpg") {
		t.Error("the picture of the archive is on the post")
	}
	if fileExists(env, "sites/blog/media/2024/05/tomatoes-150x150.jpg") {
		t.Error("the sizes WordPress made of a picture stay in the archive")
	}
	if home := env.read("sites/blog/index.yaml"); !strings.Contains(home, "source: /news/archive") {
		t.Errorf("the home page lists the posts of their folder: %s", home)
	}
}

// wordpressFiles is an export of WordPress whose post at %[1]s shows a video of a phone (MOV), a photo of an iPhone
// (HEIC) and offers an e-book (EPUB), a type Camus does not take.
const wordpressFiles = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<title>Garden Club</title>
	<link>%[1]s</link>
	<wp:wxr_version>1.2</wp:wxr_version>
	<item>
		<title>Summer</title>
		<link>%[1]s/summer/</link>
		<wp:post_id>1</wp:post_id>
		<wp:post_name>summer</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>post</wp:post_type>
		<content:encoded><![CDATA[<!-- wp:video --><figure class="wp-block-video"><video src="%[1]s/wp-content/uploads/2024/06/clip.mov"></video></figure><!-- /wp:video -->
<!-- wp:image --><figure class="wp-block-image"><img src="%[1]s/wp-content/uploads/2024/06/IMG_0001.HEIC" alt="Sunflowers"/></figure><!-- /wp:image -->
<!-- wp:file --><div class="wp-block-file"><a href="%[1]s/wp-content/uploads/2024/06/book.epub">The garden book</a></div><!-- /wp:file -->]]></content:encoded>
	</item>
</channel>
</rss>
`

// A video of a phone (MOV) comes along; a photo in HEIC becomes the JPEG an upload makes of it, and the post shows
// that one; a file of a type Camus does not take is named by the check already, is not fetched, and the post links
// to its old address.
func TestTheTypesOfTheFilesOfAnImport(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	archive := zipOf(map[string]string{
		"export.xml":                               fmt.Sprintf(wordpressFiles, "http://127.0.0.1:1"),
		"wp-content/uploads/2024/06/clip.mov":      "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  ",
		"wp-content/uploads/2024/06/IMG_0001.HEIC": string(heicPhoto(t)),
		"wp-content/uploads/2024/06/book.epub":     "PK an e-book",
	})
	notAllowed := func(report map[string]any) bool {
		missing := fmtJSON(report["missing"])
		return strings.Contains(missing, `"path":"media/2024/06/book.epub"`) &&
			strings.Contains(missing, "its type .epub is not allowed here")
	}

	report, _ := importWordPress(t, editorial, "blog", "?dry_run=true", archive)
	if report["files"] != float64(2) || !notAllowed(report) {
		t.Errorf("the check: %v", report)
	}
	report, _ = importWordPress(t, editorial, "blog", "", archive)
	if report["files"] != float64(2) || !notAllowed(report) {
		t.Errorf("the import: %v", report)
	}
	if !fileExists(env, "sites/blog/media/2024/06/clip.mov") {
		t.Error("the video of the phone is not there")
	}
	photo := []byte(env.read("sites/blog/media/2024/06/img_0001.jpg"))
	if _, format, err := image.DecodeConfig(bytes.NewReader(photo)); err != nil || format != "jpeg" ||
		fileExists(env, "sites/blog/media/2024/06/img_0001.heic") {
		t.Errorf("the HEIC is stored as a JPEG alone: %s %v", format, err)
	}
	post := env.read("sites/blog/posts/summer.yaml")
	for _, want := range []string{
		"ref:/media/2024/06/clip.mov", "ref:/media/2024/06/img_0001.jpg",
		"(http://127.0.0.1:1/wp-content/uploads/2024/06/book.epub)",
	} {
		if !strings.Contains(post, want) {
			t.Errorf("the post lacks %q:\n%s", want, post)
		}
	}
}

func TestTheImportFetchesFromTheInternetAlone(t *testing.T) {
	env := newEnv(t)
	old := oldSite(t, smallJPEG(t))
	editorial := env.handler("editorial")
	report, _ := importWordPress(t, editorial, "blog", "", fmt.Sprintf(wordpressExport, old.URL))
	if missing := fmtJSON(report["missing"]); report["files"] != float64(0) ||
		!strings.Contains(missing, "no address on the internet") {
		t.Errorf("an old site on this computer is not asked: %v", report)
	}
	if post := env.read("sites/blog/posts/hello-world.yaml"); strings.Contains(post, "image:") {
		t.Errorf("the post has no cover image: %s", post)
	}
}

func TestWhatIsNoExportIsRefused(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	for body, want := range map[string]string{
		"no export":                      "no export of WordPress",
		`<rss><channel></channel></rss>`: "no export of WordPress",
	} {
		if w := do(editorial, "POST", "/_camus/api/sites/blog/import/wordpress", body, asEditor); w.Code != 422 ||
			!strings.Contains(w.Body.String(), want) {
			t.Errorf("%q: %d %s", body, w.Code, w.Body)
		}
	}
	for _, query := range []string{"?posts=/", "?media=_hidden", "?posts=a/.git"} {
		w := do(editorial, "POST", "/_camus/api/sites/blog/import/wordpress"+query, "x", asEditor)
		if w.Code != 400 {
			t.Errorf("%s: %d %s", query, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/sites/nowhere/import/wordpress", "x", asEditor); w.Code != 404 {
		t.Errorf("an unknown site: %d", w.Code)
	}
}

// onlineSite is a site of WordPress that is online: its home page, its REST API with one post and its medium, and the
// file of the medium.
func onlineSite(t *testing.T, photo []byte) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(value any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(value)
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Link", "<"+server.URL+"/wp-json/>; rel=\"https://api.w.org/\"")
			_, _ = w.Write([]byte(`<!doctype html><html lang="en-US"><title>Garden Club</title></html>`))
		case "/wp-json/":
			answer(map[string]any{"name": "Garden Club", "home": server.URL, "namespaces": []string{"wp/v2"}})
		case "/wp-json/wp/v2/posts":
			answer([]any{map[string]any{"id": 1, "date": "2024-05-12T14:30:00", "slug": "hello-world",
				"status": "publish", "type": "post", "link": server.URL + "/2024/05/hello-world/", "featured_media": 10,
				"title":   map[string]any{"rendered": "Hello world"},
				"content": map[string]any{"rendered": "<p>We grow tomatoes.</p>"},
				"excerpt": map[string]any{"rendered": "<p>We grow tomatoes.</p>"}}})
		case "/wp-json/wp/v2/media":
			answer([]any{map[string]any{"id": 10, "slug": "tomatoes", "status": "inherit", "type": "attachment",
				"title": map[string]any{"rendered": "Tomatoes"}, "alt_text": "Red tomatoes on the vine",
				"source_url": server.URL + "/wp-content/uploads/2024/05/tomatoes.jpg"}})
		case "/wp-content/uploads/2024/05/tomatoes.jpg":
			_, _ = w.Write(photo)
		case "/wp-json/wp/v2/pages", "/wp-json/wp/v2/users", "/wp-json/wp/v2/categories", "/wp-json/wp/v2/tags",
			"/wp-json/wp/v2/comments":
			answer([]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestASiteOnlineIsImportedThroughItsRESTAPI(t *testing.T) {
	env := newEnv(t)
	allowPrivateAddresses(env)
	online := onlineSite(t, smallJPEG(t))
	editorial := env.handler("editorial")
	body := `{"address": "` + online.URL + `"}`
	report, lines := importWordPress(t, editorial, "blog", "", body, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json")
	})
	if report["pages"] != float64(2) || report["files"] != float64(1) || report["language"] != "en" {
		t.Fatalf("report: %v", report)
	}
	if !strings.Contains(fmtJSON(lines), `{"count":1,"kind":"posts","step":"read"}`) {
		t.Errorf("the progress of reading: %v", lines)
	}
	if post := env.read("sites/blog/posts/hello-world.yaml"); !strings.Contains(post, "image: ref:/media/2024/05/tomatoes.jpg") ||
		strings.Contains(post, "teaser") {
		t.Errorf("the post: %s", post)
	}
	if meta := env.read("sites/blog/media/2024/05/_meta/tomatoes.jpg.yaml"); !strings.Contains(meta, "Red tomatoes") {
		t.Errorf("the description of the medium: %s", meta)
	}

	// A site where no WordPress answers: the stream says so.
	w := do(editorial, "POST", "/_camus/api/sites/blog/import/wordpress", `{"address": "`+online.URL+`/shop"}`,
		asEditor, func(r *http.Request) { r.Header.Set("Content-Type", "application/json") })
	if !strings.Contains(w.Body.String(), `"error":"no REST API of WordPress answers`) {
		t.Errorf("no WordPress: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/blog/import/wordpress", `{}`, asEditor,
		func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }); w.Code != 400 {
		t.Errorf("no address: %d %s", w.Code, w.Body)
	}
}

// The exports in an archive unpack to no more together than one sent alone may be large: ten uploads, 40 KB in the
// tests. A ZIP of a few kilobytes may hold gigabytes, and an export is read into memory whole. The pages of an export
// of Camus count together as well, though each may be 16 MB: else thousands of them would fill the store.
func TestTheExportsOfAnArchiveAreNoLargerThanOneSentAlone(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	padded := strings.Replace(fmt.Sprintf(wordpressExport, "http://127.0.0.1:1"), "</channel>",
		"<!-- "+strings.Repeat("padding ", 3_500)+"--></channel>", 1)
	report, _ := importWordPress(t, editorial, "blog", "?dry_run=true", zipOf(map[string]string{"part-1.xml": padded}))
	if report["pages"] != float64(3) {
		t.Errorf("one part of 30 KB: %v", report)
	}

	manifest := "format: camus-site-export/1\nsite: garden\nexported: 2026-12-22T08:00:00Z\n"
	paddedPage := "type: page\ntitle: Padded\n# " + strings.Repeat("padding ", 1_800) + "\n"
	w := do(editorial, "POST", "/_camus/api/sites/blog/import/camus?dry_run=true",
		zipOf(map[string]string{"camus-export.yaml": manifest, "site/padded.yaml": paddedPage}), asEditor)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pages":1`) {
		t.Errorf("one page of 15 KB of an export of Camus: %d %s", w.Code, w.Body)
	}

	photo := smallJPEG(t)
	for system, archive := range map[string]string{
		"wordpress": zipOf(map[string]string{"part-1.xml": padded, "part-2.xml": padded}),
		"camus": zipOf(map[string]string{
			"camus-export.yaml": manifest,
			"site/one.yaml":     paddedPage, "site/two.yaml": paddedPage, "site/three.yaml": paddedPage,
		}),
		"typo3": zipOf(map[string]string{
			"garden.xml": typo3Export(photo, false),
			"config/sites/garden/config.yaml": fmt.Sprintf(typo3Config, "http://127.0.0.1:1") +
				"# " + strings.Repeat("padding ", 5_000) + "\n",
		}),
	} {
		w := do(editorial, "POST", "/_camus/api/sites/blog/import/"+system+"?dry_run=true", archive, asEditor)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "the exports in the archive unpack to more than") {
			t.Errorf("%s: %d %s", system, w.Code, w.Body)
		}
	}
}

// commentedExport is an export of WordPress whose post and page have comments of their visitors: a thread of two
// levels and a pingback on the post, one on the page.
const commentedExport = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<title>Garden Club</title>
	<link>https://garden.example</link>
	<language>en-US</language>
	<wp:wxr_version>1.2</wp:wxr_version>
	<item>
		<title>Hello world</title>
		<link>https://garden.example/2024/05/hello-world/</link>
		<wp:post_id>1</wp:post_id>
		<wp:post_date>2024-05-12 14:30:00</wp:post_date>
		<wp:post_name>hello-world</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>post</wp:post_type>
		<content:encoded><![CDATA[<p>Welcome.</p>]]></content:encoded>
		<wp:comment><wp:comment_id>7</wp:comment_id><wp:comment_author><![CDATA[Ada]]></wp:comment_author>
			<wp:comment_author_email>ada@example.org</wp:comment_author_email>
			<wp:comment_date_gmt>2024-05-12 15:00:00</wp:comment_date_gmt>
			<wp:comment_content><![CDATA[<p>Lovely!</p><p>Seeds?</p>]]></wp:comment_content>
			<wp:comment_approved>1</wp:comment_approved><wp:comment_parent>0</wp:comment_parent></wp:comment>
		<wp:comment><wp:comment_id>8</wp:comment_id><wp:comment_author><![CDATA[Anna]]></wp:comment_author>
			<wp:comment_date_gmt>2024-05-12 16:00:00</wp:comment_date_gmt>
			<wp:comment_content><![CDATA[In June.]]></wp:comment_content>
			<wp:comment_approved>1</wp:comment_approved><wp:comment_parent>7</wp:comment_parent></wp:comment>
		<wp:comment><wp:comment_id>9</wp:comment_id><wp:comment_author><![CDATA[Elsewhere]]></wp:comment_author>
			<wp:comment_content><![CDATA[A link.]]></wp:comment_content><wp:comment_type>pingback</wp:comment_type>
			<wp:comment_approved>1</wp:comment_approved></wp:comment>
	</item>
	<item>
		<title>About us</title>
		<link>https://garden.example/about/</link>
		<wp:post_id>20</wp:post_id>
		<wp:post_name>about</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>page</wp:post_type>
		<content:encoded><![CDATA[<p>We grow things.</p>]]></content:encoded>
		<wp:comment><wp:comment_id>10</wp:comment_id><wp:comment_author><![CDATA[Ben]]></wp:comment_author>
			<wp:comment_content><![CDATA[Nice page.]]></wp:comment_content>
			<wp:comment_approved>1</wp:comment_approved></wp:comment>
	</item>
</channel>
</rss>
`

// The import from WordPress takes the approved comments of the posts along where the site takes comments on their
// type, and the live site shows them, as JSON too; a check counts them, an import that comes again takes none twice.
func TestTheImportTakesTheCommentsOfWordPress(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@blog.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/blog.yaml", "hosts: [blog.test, blog.example]\nbase_url: https://blog.example\n"+
		"comments: {types: [article]}\n")
	editorial := env.handler("editorial")

	report, _ := importWordPress(t, editorial, "blog", "?dry_run=true", commentedExport)
	if report["comments"] != float64(2) {
		t.Errorf("a check: %v", report)
	}
	report, _ = importWordPress(t, editorial, "blog", "", commentedExport)
	skipped, _ := report["skipped"].(map[string]any)
	if report["comments"] != float64(2) || skipped["comments where the site takes none"] != float64(1) ||
		skipped["pingbacks and trackbacks"] != float64(1) {
		t.Fatalf("the import: %v", report)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	visitor := func(r *http.Request) { r.Host = "blog.example" }
	var shown struct {
		Count    int `json:"count"`
		Comments []struct {
			Name, Text string
			Replies    []struct{ Name, Text string }
		} `json:"comments"`
	}
	eventually(t, "the comments as JSON", func() bool {
		w := do(live, "GET", "/-/comments.json?page=%2Fposts%2Fhello-world", visitor)
		return w.Code == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &shown) == nil && shown.Count == 2
	})
	if len(shown.Comments) != 1 || shown.Comments[0].Name != "Ada" || shown.Comments[0].Text != "Lovely!\n\nSeeds?" ||
		len(shown.Comments[0].Replies) != 1 || shown.Comments[0].Replies[0].Text != "In June." {
		t.Errorf("the comments: %+v", shown)
	}
	if page := do(live, "GET", "/posts/hello-world", visitor).Body.String(); !strings.Contains(page, "In June.") ||
		strings.Contains(page, "ada@example.org") {
		t.Errorf("the post shows its comments, without the addresses:\n%s", page)
	}

	listed := do(editorial, "GET", "/_camus/api/sites/blog/comments?state=shown", asAdmin).Body.String()
	if !strings.Contains(listed, `"decided_by":"import"`) || !strings.Contains(listed, "ada@example.org") {
		t.Errorf("the moderators see the imported comments with their addresses: %s", listed)
	}
	if report, _ := importWordPress(t, editorial, "blog", "", commentedExport); report["comments"] != float64(0) {
		t.Errorf("again: %v", report)
	}
}

// An editor who does not moderate the comments of the site may import an export they wrote themselves: its comments
// wait for those who moderate, and its writers are not approved, so that the import is no way past the moderation.
func TestTheCommentsOfAnImportByAnEditorWhoDoesNotModerateWait(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@blog.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/blog.yaml", "hosts: [blog.test, blog.example]\nbase_url: https://blog.example\n"+
		"comments: {types: [article], moderation: first}\n")
	editorial := env.handler("editorial")
	asEditorOnly := as("emil", "editor")

	report, _ := importWordPress(t, editorial, "blog", "?dry_run=true", commentedExport, asEditorOnly)
	if report["comments"] != float64(2) || report["comments_waiting"] != float64(2) {
		t.Errorf("a check: %v", report)
	}
	report, _ = importWordPress(t, editorial, "blog", "", commentedExport, asEditorOnly)
	if report["comments"] != float64(2) || report["comments_waiting"] != float64(2) {
		t.Fatalf("the import: %v", report)
	}
	if shown := do(editorial, "GET", "/_camus/api/sites/blog/comments?state=shown", asAdmin).Body.String(); strings.
		Contains(shown, "Lovely!") {
		t.Errorf("the imported comments show: %s", shown)
	}
	waiting := do(editorial, "GET", "/_camus/api/sites/blog/comments?state=waiting", asAdmin).Body.String()
	if !strings.Contains(waiting, "Lovely!") || !strings.Contains(waiting, "In June.") ||
		strings.Contains(waiting, `"decided_by":"import"`) {
		t.Errorf("the imported comments do not wait for a moderator: %s", waiting)
	}
}
