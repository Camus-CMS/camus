package media

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return b.Bytes()
}

func TestPolicy(t *testing.T) {
	policy := NewPolicy(nil)
	for name, want := range map[string]bool{
		"/a/logo.png": true, "/a/LOGO.PNG": true, "/clip.mp4": true, "/phone.MOV": true, "/doc.pdf": true,
		"/bylaws.docx": true, "/talk.pptx": true, "/minutes.odt": true, "/slides.odp": true,
		"/page.html": false, "/app.js": false, "/news/a.yaml": false, "/noext": false, "/feed.xml": false,
		"/macros.docm": false, "/old.doc": false,
	} {
		if got := policy.Allowed(name); got != want {
			t.Errorf("Allowed(%s) = %v, want %v", name, got, want)
		}
	}
	if KindOf("/phone.mov") != KindVideo {
		t.Error("a MOV is a video: the video element and its captions take it")
	}
	if q := NewPolicy([]string{".PNG", "jpg"}); !q.Allowed("/x.png") || !q.Allowed("/x.jpg") || q.Allowed("/x.gif") {
		t.Error("custom list: leading dot and case must not matter, others stay blocked")
	}
}

func TestContentType(t *testing.T) {
	for name, want := range map[string]string{
		"a.png": "image/png", "a.SVG": "image/svg+xml", "a.mp4": "video/mp4", "a.pdf": "application/pdf",
		// on every system: a server without /etc/mime.types knows no type for a MOV
		"a.mov":   "video/quicktime",
		"a.woff2": "font/woff2", "a.unknown": "application/octet-stream", "a.vtt": "text/vtt; charset=utf-8",
		"a.docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"a.odp":  "application/vnd.oasis.opendocument.presentation",
		// as text on every system: Debian names application/yaml in /etc/mime.types, macOS nothing
		"_folder.yaml": "text/plain; charset=utf-8", "a.YML": "text/plain; charset=utf-8",
	} {
		if got := ContentType(name); got != want {
			t.Errorf("ContentType(%s) = %q, want %q", name, got, want)
		}
	}
}

func TestCheckUpload(t *testing.T) {
	ok := map[string][]byte{
		"a.png":  tinyPNG(),
		"a.svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>`),
		"a.txt":  []byte("hello"),
		"a.mp4":  bytes.Repeat([]byte{0, 1, 2, 3}, 50),
		"a.pdf":  []byte("%PDF-1.4\n%…"),
		"a.jpeg": {0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F'},
		"a.docx": []byte("PK\x03\x04\x14\x00\x06\x00"),
		"a.vtt":  []byte("WEBVTT\n\n00:00.000 --> 00:02.000\nHello\n"),
		"b.vtt":  []byte("\xef\xbb\xbfWEBVTT - captions\n"),
	}
	for name, data := range ok {
		if err := CheckUpload(name, data); err != nil {
			t.Errorf("%s should pass: %v", name, err)
		}
	}
	bad := map[string][]byte{
		"html as png":      nil, // set below
		"png bytes as jpg": tinyPNG(),
		"svg with script":  []byte(`<svg><script>alert(1)</script></svg>`),
		"svg with handler": []byte(`<svg onload="x()"></svg>`),
		"svg with js url":  []byte(`<svg><a href="javascript:x()"/></svg>`),
		"not an svg":       []byte("just text"),
		"html as txt":      []byte("<!DOCTYPE html><html><body>x</body></html>"),
		"text as docx":     []byte("not an archive"),
		"text as vtt":      []byte("1\n00:00:00,000 --> 00:00:02,000\nHello\n"),
		"html as vtt":      []byte("<!DOCTYPE html><html><body>x</body></html>"),
	}
	names := map[string]string{
		"html as png": "a.png", "png bytes as jpg": "a.jpg", "svg with script": "a.svg", "svg with handler": "a.svg",
		"svg with js url": "a.svg", "not an svg": "a.svg", "html as txt": "a.txt", "text as docx": "a.docx",
		"text as vtt": "a.vtt", "html as vtt": "a.vtt",
	}
	bad["html as png"] = []byte("<html><script>alert(1)</script></html>")
	for label, data := range bad {
		if err := CheckUpload(names[label], data); err == nil {
			t.Errorf("%s must be rejected", label)
		}
	}
	if err := CheckUpload("a.svg", []byte(strings.Repeat(" ", 600)+"<svg></svg>")); err != nil {
		t.Errorf("svg with a long preamble: %v", err)
	}
}

// The captions of a video are the WebVTT files named after it with a language, or without one; not those of another
// video whose name begins the same, and none of a file that is no video.
func TestTheCaptionsOfAVideo(t *testing.T) {
	for _, tc := range []struct {
		video, name, suffix string
		ok                  bool
	}{
		{"talk.mp4", "talk.en.vtt", ".en.vtt", true},
		{"talk.mp4", "talk.pt-BR.VTT", ".pt-BR.VTT", true},
		{"talk.mp4", "talk.vtt", ".vtt", true},
		{"talk.webm", "talk.de.vtt", ".de.vtt", true},
		{"talk.mp4", "talks.en.vtt", "", false},
		{"talk.mp4", "talk.notes.en.vtt", "", false},
		{"talk.mp4", "talk.en.txt", "", false},
		{"talk.mp4", "talk.mp4", "", false},
		{"talk.pdf", "talk.en.vtt", "", false},
		{"talk.vtt.mp4", "talk.vtt", "", false},
	} {
		suffix, ok := CaptionSuffix(tc.video, tc.name)
		if suffix != tc.suffix || ok != tc.ok {
			t.Errorf("CaptionSuffix(%s, %s) = %q, %v; want %q, %v", tc.video, tc.name, suffix, ok, tc.suffix, tc.ok)
		}
	}
	if CaptionLanguage(".en.vtt") != "en" || CaptionLanguage(".vtt") != "" {
		t.Error("CaptionLanguage")
	}
}
