package siteimport

import (
	"encoding/json"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/theme"
)

// Plan is what an import makes of what it read: the pages, the files, the navigation, and what it did not take.
type Plan struct {
	Pages      []Page
	Files      []*File
	Navigation yaml.MapSlice // the menu of the old site, as the navigation of the site; nil: none
	Notes      []Note
	Skipped    map[string]int // what was not taken at all, counted by why ("comments", "drafts", "post type product")
	Language   string         // the language of the old site, as Camus names it ("de")
	// Languages are the further languages the plan has translations in (in folders named by their codes), in their
	// order: the site has to name them (see the definition of a site, languages).
	Languages []string
}

// Page is a page to write.
type Page struct {
	Path  string        // relative to the site: "posts/hello-world.yaml", "about/index.yaml"
	Kind  string        // article, page, list (the overview of the posts), redirect
	Model yaml.MapSlice // type, title, meta, fields
	From  string        // the old address it comes from
	// Comments are the approved comments of the visitors on it, the oldest first, which the import keeps with the page
	// where the site takes comments (see "Comments" in docs/SITES.md).
	Comments []Comment
	// Content is the text of its file as it is, where the import does not make it from Model (an export of Camus).
	Content func() ([]byte, error)
}

// Type is the type of the page, as its model names it.
func (p Page) Type() string {
	for _, item := range p.Model {
		if item.Key == "type" {
			typ, _ := item.Value.(string)
			return typ
		}
	}
	return ""
}

// Comment is a comment of a visitor on a page of the old site.
type Comment struct {
	ID     string // its ID on the old site, which tells it apart when the same import comes again
	Parent string // the comment it answers there ("": none), in threads of any depth
	At     time.Time
	Name   string
	Email  string // the address its writer gave, where the old site kept one
	Text   string // plain text, its paragraphs apart by an empty line
}

// File is a file to fetch.
type File struct {
	Path string // relative to the site: "media/2024/05/photo.jpg"
	URL  string // its address on the old site, where it is fetched from when the import does not hold it
	// Upload is its name in what was uploaded with the import: its path below wp-content/uploads ("2024/05/photo.jpg")
	// in an archive of WordPress, the hash of its content in an export of TYPO3.
	Upload  string
	Title   string // the title of a document
	Alt     string // the description of an image
	Caption string // its caption
}

// Meta are the metadata of the file for Camus (see files.meta in internal/schema/core.yaml).
func (f *File) Meta() map[string]any {
	out := map[string]any{}
	if f.Alt != "" {
		out["alt"] = f.Alt
	}
	if f.Caption != "" {
		out["caption"] = f.Caption
	}
	if f.Title != "" {
		out["title"] = f.Title
	}
	return out
}

// Note says what of an item was not taken, or not as it was.
type Note struct {
	Item   string `json:"item"`           // "post “Hello world”"
	Link   string `json:"link,omitempty"` // its old address
	Reason string `json:"reason"`
}

// MaxNotes bounds the notes of a plan; the counts of Plan.Skipped hold the rest.
const MaxNotes = 2000

// Notes gathers the notes of a plan: each once, at most MaxNotes, the others counted as "further notes".
type Notes struct {
	List    []Note
	seen    map[string]bool
	skipped map[string]int
}

// NewNotes gathers notes, counting those beyond MaxNotes in skipped.
func NewNotes(skipped map[string]int) *Notes {
	return &Notes{seen: map[string]bool{}, skipped: skipped}
}

// Add notes what of an item was not taken, once.
func (n *Notes) Add(item, link, reason string) {
	key := item + "\x00" + link + "\x00" + reason
	if n.seen[key] {
		return
	}
	n.seen[key] = true
	if len(n.List) >= MaxNotes {
		n.skipped["further notes"]++
		return
	}
	n.List = append(n.List, Note{Item: item, Link: link, Reason: reason})
}

// XMLChars leaves out of what r reads the control characters XML does not allow (all below a space but tab, line feed
// and carriage return): they make the decoder stop, and they say nothing. None of them is part of a character of
// UTF-8 written in several bytes, whose bytes are all 0x80 or above, so they can be left out byte by byte.
func XMLChars(r io.Reader) io.Reader { return xmlChars{r} }

type xmlChars struct{ r io.Reader }

func (x xmlChars) Read(buffer []byte) (int, error) {
	n, err := x.r.Read(buffer)
	kept := 0
	for _, b := range buffer[:n] {
		if b >= 0x20 || b == '\t' || b == '\n' || b == '\r' {
			buffer[kept] = b
			kept++
		}
	}
	return kept, err
}

// QuotedTime is a time written in quotes: YAML 1.1 and other tools would read it as a timestamp, which a time of
// Camus without a zone is not.
type QuotedTime string

func (q QuotedTime) MarshalYAML() ([]byte, error) { return json.Marshal(string(q)) }

// YAML is the page as the text of its file: a text of several lines as a block, readable as it is written.
func (page Page) YAML() ([]byte, error) {
	if page.Content != nil {
		return page.Content()
	}
	return yaml.MarshalWithOptions(page.Model, yaml.UseLiteralStyleIfMultiline(true))
}

// NavigationYAML is the navigation as the text of its file.
func (plan *Plan) NavigationYAML() ([]byte, error) {
	return yaml.MarshalWithOptions(plan.Navigation, yaml.UseLiteralStyleIfMultiline(true))
}

// ---- Names and texts ----------------------------------------------------------------------------------------------

// SafeName makes a name safe for an address of Camus, as the editorial UI makes the name of a page or an upload:
// lower case, umlauts and ß written out, other letters without their accents, anything else a "-".
func SafeName(name string) string {
	replacer := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "æ", "ae", "ø", "oe", "å", "aa")
	name = replacer.Replace(strings.ToLower(strings.TrimSpace(name)))
	var out strings.Builder
	hyphen := false
	for _, r := range foldAccents(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			out.WriteRune(r)
			hyphen = false
		case !hyphen && out.Len() > 0:
			out.WriteByte('-')
			hyphen = true
		}
	}
	safe := strings.Trim(out.String(), "-.")
	if len(safe) > 80 {
		ext := path.Ext(safe)
		safe = strings.TrimRight(safe[:80-len(ext)], "-.") + ext
	}
	return safe
}

// TextOnly is a text without its HTML and its entities: titles and excerpts may hold both.
func TextOnly(text string) string {
	if !strings.ContainsAny(text, "<&") {
		return strings.TrimSpace(collapse(text))
	}
	return strings.TrimSpace(collapse(htmlText(text)))
}

// BareHost is a host as notes and comparisons name it: lower case, without its port and without "www.".
func BareHost(host string) string {
	host = strings.ToLower(host)
	if h, _, ok := strings.Cut(host, ":"); ok {
		host = h
	}
	return strings.TrimPrefix(host, "www.")
}

// ofHost names the host of an address for a note, " of example.com" (without "www."); "" where the address names
// none (it is empty, or broken).
func ofHost(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Host == "" {
		return ""
	}
	return " of " + BareHost(parsed.Host)
}

// Linkable is an address as running text takes one as the target of a link (see theme.LinkTarget): spaces, quotes
// and brackets written with %, "" if it still is none.
func Linkable(address string) string {
	replacer := strings.NewReplacer(" ", "%20", `"`, "%22", "<", "%3C", ">", "%3E", "[", "%5B", "]", "%5D",
		"(", "%28", ")", "%29", "'", "%27")
	address = replacer.Replace(address)
	if !theme.LinkTarget.MatchString(address) {
		return ""
	}
	return address
}

// IsMediaFile says whether a path of the old site is that of a file Camus keeps as a medium: an image, a video, an
// audio or a document.
func IsMediaFile(filePath string) bool {
	return mediaExtensions[strings.ToLower(strings.TrimPrefix(path.Ext(filePath), "."))]
}

var mediaExtensions = map[string]bool{
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "avif": true, "svg": true, "heic": true,
	"mp4": true, "m4v": true, "webm": true, "mov": true, "mp3": true, "m4a": true, "ogg": true, "wav": true,
	"pdf": true, "doc": true, "docx": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true, "odt": true,
	"ods": true, "odp": true, "txt": true, "csv": true, "zip": true, "rtf": true, "epub": true,
}

// IsImage says whether a path is that of an image.
func IsImage(filePath string) bool {
	switch strings.ToLower(strings.TrimPrefix(path.Ext(filePath), ".")) {
	case "jpg", "jpeg", "png", "gif", "webp", "avif", "svg", "heic":
		return true
	}
	return false
}

// IsVideo says whether a path is that of a video.
func IsVideo(filePath string) bool {
	switch strings.ToLower(strings.TrimPrefix(path.Ext(filePath), ".")) {
	case "mp4", "m4v", "webm", "mov":
		return true
	}
	return false
}

// Folders puts a page that has pages below it into the folder of its address, as its index.yaml.
func Folders(pages []Page) {
	parents := map[string]bool{}
	for _, page := range pages {
		for dir := path.Dir(page.Path); dir != "." && dir != "/"; dir = path.Dir(dir) {
			parents[strings.ToLower(dir)] = true
		}
	}
	for i := range pages {
		if strings.HasSuffix(pages[i].Path, "/index.yaml") || pages[i].Path == "index.yaml" {
			continue
		}
		bare := strings.TrimSuffix(pages[i].Path, ".yaml")
		if parents[strings.ToLower(bare)] {
			pages[i].Path = bare + "/index.yaml"
		}
	}
}

// FileTitle is the name of the file at an address, as a link to it shows it.
func FileTitle(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || path.Base(parsed.Path) == "/" || path.Base(parsed.Path) == "." {
		return address
	}
	name, err := url.PathUnescape(path.Base(parsed.Path))
	if err != nil {
		name = path.Base(parsed.Path)
	}
	return name
}

// ---- Anchors ------------------------------------------------------------------------------------------------------

// MendAnchors finds the links to anchors that their pages do not have, which publishing refuses (see package
// linkcheck): an id of the old site becomes an anchor only on a heading or a paragraph (see converter.heading and
// blockAttrs), so a link to a footnote of WordPress, an item of a list, finds none. For each page that has such links
// (by its index) it says what they lead to instead: a link to a place in its own page to nothing (it becomes its
// text), one to a place in another page of the plan to that page. The import converts these pages anew with that, its
// Site answering Target so.
func MendAnchors(pages []Page) map[int]map[string]string {
	anchors := map[string]map[string]bool{}
	for _, page := range pages {
		names := map[string]bool{}
		walkTexts(page.Model, func(text string) {
			for _, name := range theme.Anchors(text) {
				names[name] = true
			}
		})
		anchors[page.Path] = names
	}
	out := map[int]map[string]string{}
	for i, page := range pages {
		mended := map[string]string{}
		walkTexts(page.Model, func(text string) {
			targets := theme.LinkTargets(text)
			if value := strings.TrimSpace(text); strings.HasPrefix(value, "ref:/") { // a link field
				targets = append(targets, value)
			}
			for _, target := range targets {
				ref, name, ok := strings.Cut(target, "#")
				if !ok || name == "" {
					continue
				}
				onPage := page.Path
				if ref != "" {
					onPage = pageOf(ref, anchors)
				}
				if onPage != "" && !anchors[onPage][name] {
					mended[target] = ref
				}
			}
		})
		if len(mended) > 0 {
			out[i] = mended
		}
	}
	return out
}

// Mending notes are the reasons of the notes of a page whose links MendAnchors mended (the UI translates them).
const (
	MendedInPage  = "a link to a place in the page became its text: there is no anchor there"
	MendedInOther = "a link to a place in another page leads to that page: there is no anchor there"
)

// MendedNotes are the notes of a page whose links to anchors were mended (see MendAnchors).
func MendedNotes(mended map[string]string) []string {
	inPage, inOther := false, false
	for _, ref := range mended {
		inPage, inOther = inPage || ref == "", inOther || ref != ""
	}
	var out []string
	if inPage {
		out = append(out, MendedInPage)
	}
	if inOther {
		out = append(out, MendedInOther)
	}
	return out
}

// pageOf is the path of the page of the plan a reference leads to ("ref:/posts/hello" → "posts/hello.yaml" or
// "posts/hello/index.yaml"), "" for one outside it.
func pageOf(ref string, pages map[string]map[string]bool) string {
	bare, ok := strings.CutPrefix(ref, "ref:/")
	if !ok {
		return ""
	}
	for _, candidate := range []string{bare + ".yaml", path.Join(bare, "index.yaml")} {
		if _, ok := pages[candidate]; ok && candidate != ".yaml" {
			return candidate
		}
	}
	return ""
}

// walkTexts calls fn for every text in the model of a page.
func walkTexts(value any, fn func(string)) {
	switch typed := value.(type) {
	case string:
		fn(typed)
	case yaml.MapSlice:
		for _, item := range typed {
			walkTexts(item.Value, fn)
		}
	case []any:
		for _, item := range typed {
			walkTexts(item, fn)
		}
	}
}
