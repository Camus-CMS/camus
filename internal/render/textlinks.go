package render

import (
	"bytes"
	"html"
	"path"
	"regexp"
	"strings"

	"github.com/camus-cms/camus/internal/model"
)

// A link written into running text ([text](target), see the template function inline) comes out of a template as
// <a href="target" … data-camus-link>text</a>. Its text holds no other link, so the first </a> after it ends it.
var textLink = regexp.MustCompile(`(?s)<a href="([^"]*)"([^>]*) data-camus-link>(.*?)</a>`)

// resolveTextLinks finishes the links of running text in a rendered page: a reference (ref:/page, ref:/page#anchor)
// becomes the address of the page, as Env.URL gives it (in the preview under its prefix, in audit mode with the
// release), a reference to a file of the site or of the library (ref:/media/flyer.pdf, lib:/media/satzung.pdf) the
// address of the file, as Env.MediaURL gives it; a link to something that is not there (or a file that may no longer be
// shown) keeps only its text, as a template leaves out such a link. While the
// page is edited directly, every link also keeps its target in data-camus-href, so that the editor writes it back as it
// was (a link to a missing page stays, marked data-camus-broken; one into a hidden part of the site the one who asks
// does not see, marked data-camus-unseen, see SetUnseen). Templates cannot write the marker themselves:
// html/template escapes text, and it does not let "ref:" through as an address.
func (e *Env) resolveTextLinks(page []byte) []byte {
	if !bytes.Contains(page, []byte(" data-camus-link>")) {
		return page
	}
	return textLink.ReplaceAllFunc(page, func(match []byte) []byte {
		m := textLink.FindSubmatch(match)
		target, attrs, text := html.UnescapeString(string(m[1])), string(m[2]), string(m[3])
		href := target
		switch {
		case strings.HasPrefix(target, "ref:"):
			if href = e.URL(target); href == "" {
				href = e.MediaURL(target)
			}
		case strings.HasPrefix(target, model.LibPrefix):
			href = e.MediaURL(target)
		}
		var out strings.Builder
		switch {
		case href == "" && !e.Edit:
			return []byte(text)
		case href == "" && e.unseenRef(target):
			out.WriteString(`<a data-camus-unseen`)
		case href == "":
			out.WriteString(`<a data-camus-broken`)
		default:
			out.WriteString(`<a href="` + html.EscapeString(href) + `"`)
		}
		out.WriteString(attrs)
		if e.Edit {
			out.WriteString(` data-camus-href="` + html.EscapeString(target) + `"`)
		}
		out.WriteString(">" + text + "</a>")
		return []byte(out.String())
	})
}

// unseenRef says whether a reference leads into a hidden part of the site the one who asks does not see (see
// SetUnseen).
func (e *Env) unseenRef(target string) bool {
	if e.viewer.unseen == nil {
		return false
	}
	contentPath, ok := model.ParseRef(target)
	contentPath, _, _ = strings.Cut(contentPath, "#")
	contentPath, _, _ = strings.Cut(contentPath, "?")
	return ok && e.unseen(path.Join(e.Site.Root, contentPath))
}
