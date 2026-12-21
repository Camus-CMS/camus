package media

import (
	"path"
	"regexp"
	"strings"
)

// The captions of a video are WebVTT files beside it, named after it with their language (see render.Env.Captions):
// talk.en.vtt and talk.vtt belong to talk.mp4. Moving or copying the video takes them along (see the relocation of
// package admin), renamed after it.

// captionExt is the extension of a file of captions.
const captionExt = ".vtt"

// captionLang is the language between the name of a video and ".vtt": a tag such as en, de or pt-BR.
var captionLang = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

// CaptionSuffix says whether the file named name is a file of the captions of the video named video, both in one
// folder: it returns what follows the name of the video without its extension, ".en.vtt", or ".vtt" for the captions
// in the language of the site; ok is false for any other file, and for a video that is none.
func CaptionSuffix(video, name string) (suffix string, ok bool) {
	if KindOf(video) != KindVideo || !strings.EqualFold(path.Ext(name), captionExt) {
		return "", false
	}
	rest, found := strings.CutPrefix(name, strings.TrimSuffix(video, path.Ext(video)))
	if !found || len(rest) < len(captionExt) {
		return "", false
	}
	if lang := rest[:len(rest)-len(captionExt)]; lang != "" &&
		(!strings.HasPrefix(lang, ".") || !captionLang.MatchString(lang[1:])) {
		return "", false
	}
	return rest, true
}

// CaptionLanguage is the language a suffix of CaptionSuffix names: "en" for ".en.vtt", "" for ".vtt".
func CaptionLanguage(suffix string) string {
	return strings.TrimPrefix(suffix[:len(suffix)-len(captionExt)], ".")
}
