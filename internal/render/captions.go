package render

import (
	"path"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/camus-cms/camus/internal/media"
)

// The captions of a video are WebVTT files beside it, named after it with their language: talk.mp4 has talk.en.vtt and
// talk.de.vtt, and talk.vtt is in the language of the site. Nothing has to name them: uploaded beside the video, they
// belong to it wherever it is shown, as the file of the video goes with its folder. The element video gives them to the
// player as tracks of kind captions, the one in the language of the page shown at first; the check of accessibility
// warns of a video without any (WCAG 2.1, 1.2.2).

// Caption is a file of captions of a video, as the <track> of the player names it.
type Caption struct {
	URL     string // its address
	Lang    string // its language, e.g. en
	Label   string // the name of its language in that language ("Deutsch"), as players offer it
	Default bool   // in the language of the page: shown at first
}

// Captions are the captions of the video a reference names (ref:/media/talk.mp4, lib:/…), that in the language of the
// page first, then in the order of the languages of the site, then by their code; nil for none. In a template:
//
//	{{range .Env.Captions .Element.video}}<track kind="captions" src="{{.URL}}" srclang="{{.Lang}}"
//	  label="{{.Label}}"{{if .Default}} default{{end}}>{{end}}
func (e *Env) Captions(video any) []Caption {
	ref, isText := video.(string)
	_, full, ok := e.mediaRef(video)
	if !isText || !ok {
		return nil
	}
	cut := strings.LastIndex(ref, "/") + 1
	refDir, name := ref[:cut], ref[cut:]
	entries, err := e.Source.List(e.Ctx, path.Dir(full))
	if err != nil {
		return nil
	}
	var out []Caption
	for _, entry := range entries {
		suffix, ok := media.CaptionSuffix(name, entry.Name)
		if !ok || entry.IsDir {
			continue
		}
		lang := media.CaptionLanguage(suffix)
		if lang == "" {
			lang = e.Site.Language()
		}
		if _, err := language.Parse(lang); err != nil {
			continue
		}
		address := e.MediaURL(refDir + entry.Name)
		if address == "" {
			continue
		}
		out = append(out, Caption{URL: address, Lang: lang, Label: languageLabel(lang), Default: lang == e.language()})
	}
	rank := func(caption Caption) int {
		if caption.Default {
			return -1
		}
		if i := slices.Index(e.Site.Languages, caption.Lang); i >= 0 {
			return i
		}
		return len(e.Site.Languages)
	}
	slices.SortStableFunc(out, func(x, y Caption) int {
		if order := rank(x) - rank(y); order != 0 {
			return order
		}
		return strings.Compare(x.Lang, y.Lang)
	})
	return out
}

// languageLabel is the name of a language in itself ("Deutsch", "français"), its code where there is none.
func languageLabel(lang string) string {
	tag, err := language.Parse(lang)
	if err != nil {
		return lang
	}
	if name := display.Self.Name(tag); name != "" {
		return name
	}
	return lang
}
