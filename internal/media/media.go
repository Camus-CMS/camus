// Package media is the policy for served files (an allowlist), their content types and the check of uploaded
// content.
package media

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// DefaultExtensions are the file extensions served by default, deliberately without HTML/JS/XML. Fonts and scripts
// belong into the theme as assets, not into the content. The documents of Word, PowerPoint and OpenDocument are there
// without macros (not .docm, .pptm), and without the old formats of Office (.doc, .ppt), which run them.
var DefaultExtensions = []string{
	"png", "jpg", "jpeg", "gif", "webp", "avif", "svg", "ico",
	"mp4", "webm", "mov", "mp3", "ogg", "wav", "m4a",
	"pdf", "txt", "csv", "docx", "pptx", "odt", "odp",
	"vtt", // the captions of a video (see render.Env.Captions)
}

var types = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".txt":   "text/plain; charset=utf-8",
	".csv":   "text/csv; charset=utf-8",
	".vtt":   "text/vtt; charset=utf-8",
	".pdf":   "application/pdf",
	".docx":  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pptx":  "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":   "application/vnd.oasis.opendocument.text",
	".odp":   "application/vnd.oasis.opendocument.presentation",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".mov":   "video/quicktime", // a video of a phone or a camera: Safari plays it, other browsers only with H.264
	".mp3":   "audio/mpeg",
	".ogg":   "audio/ogg",
	".wav":   "audio/wav",
	".m4a":   "audio/mp4",

	// The content of Camus, shown as text: a browser does not show application/yaml, which a system may name
	".yaml": "text/plain; charset=utf-8",
	".yml":  "text/plain; charset=utf-8",
}

// The kinds of media file, as the editorial UI groups them and as a metadata field can be limited to them (see
// schema.FieldDef.Kinds).
const (
	KindImage    = "image"
	KindVideo    = "video"
	KindAudio    = "audio"
	KindDocument = "document"
)

// Kinds are the kinds of media file.
var Kinds = []string{KindImage, KindVideo, KindAudio, KindDocument}

var kinds = map[string]string{
	".png": KindImage, ".jpg": KindImage, ".jpeg": KindImage, ".gif": KindImage, ".webp": KindImage, ".avif": KindImage,
	".svg": KindImage, ".ico": KindImage,
	".mp4": KindVideo, ".webm": KindVideo, ".mov": KindVideo,
	".mp3": KindAudio, ".ogg": KindAudio, ".wav": KindAudio, ".m4a": KindAudio,
}

// KindOf returns the kind of a media file by its extension: image, video, audio, or document for everything else (a
// PDF, a text).
func KindOf(name string) string {
	if kind, ok := kinds[strings.ToLower(path.Ext(name))]; ok {
		return kind
	}
	return KindDocument
}

// ContentType by file extension, from the table of Camus first, then from that of the system (whose tables differ:
// a type Camus relies on belongs in its own); unknown = application/octet-stream.
func ContentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := types[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

// Policy says which files may be served: those with an allowed extension.
type Policy struct{ allowed map[string]bool }

// NewPolicy allows the extensions exts (DefaultExtensions if there are none).
func NewPolicy(exts []string) *Policy {
	if len(exts) == 0 {
		exts = DefaultExtensions
	}
	p := &Policy{allowed: map[string]bool{}}
	for _, e := range exts {
		p.allowed["."+strings.ToLower(strings.TrimPrefix(e, "."))] = true
	}
	return p
}

// Allowed reports whether a file with this name may be served.
func (p *Policy) Allowed(name string) bool {
	return p.allowed[strings.ToLower(path.Ext(name))]
}

// Expected types as http.DetectContentType reports them. Extensions without an entry
// are only checked for "is not HTML".
var expected = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".pdf": "application/pdf", ".ico": "image/x-icon",
	// The documents of Office and OpenDocument are ZIP archives.
	".docx": "application/zip", ".pptx": "application/zip", ".odt": "application/zip", ".odp": "application/zip",
}

var svgUnsafe = regexp.MustCompile(`(?i)<script|javascript:|<foreignObject|\son[a-z]+\s*=`)

// maxSVG bounds an uploaded SVG: it is checked as a whole for scripts, and no drawing of a website is larger.
const maxSVG = 10 << 20

// CheckUpload checks uploaded content against the file extension. That prevents
// disguised files (e.g. HTML as .png) and active SVGs. SVG is additionally served
// with the CSP "sandbox" (see the dispatcher).
func CheckUpload(name string, data []byte) error {
	return CheckUploadFile(name, bytes.NewReader(data), int64(len(data)))
}

// CheckUploadFile is CheckUpload for content of the given size in a file (an upload waiting on the disk): it reads the
// start of it, and an SVG as a whole.
func CheckUploadFile(name string, file io.ReaderAt, size int64) error {
	ext := strings.ToLower(path.Ext(name))
	head := make([]byte, min(size, 512))
	if _, err := file.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	sniffed := http.DetectContentType(head)
	if strings.HasPrefix(sniffed, "text/html") {
		return fmt.Errorf("content looks like HTML, which is not accepted as %s", ext)
	}
	if ext == ".svg" {
		if size > maxSVG {
			return fmt.Errorf("an SVG of more than %s is not accepted", FormatSize(maxSVG))
		}
		data := make([]byte, size)
		if _, err := file.ReadAt(data, 0); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if !strings.Contains(strings.ToLower(string(data)), "<svg") {
			return fmt.Errorf("content is not an SVG document")
		}
		if svgUnsafe.Match(data) {
			return fmt.Errorf("SVG contains scripts or event handlers")
		}
		return nil
	}
	if ext == ".vtt" && !bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), []byte("WEBVTT")) {
		return fmt.Errorf("content is not a WebVTT file (it begins with WEBVTT)")
	}
	if want, ok := expected[ext]; ok && sniffed != want &&
		!(want == "image/x-icon" && sniffed == "image/vnd.microsoft.icon") {
		return fmt.Errorf("content (%s) does not match the file extension %s", sniffed, ext)
	}
	return nil
}
