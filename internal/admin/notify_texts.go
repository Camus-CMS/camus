package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
)

// notifyText is a text of the e-mails of the editorial server (editors.yaml of the language packs) in the language
// lang (English for one without), with the placeholders of params filled in. The texts name the place in the UI;
// {link} is a line with its address there, or nothing without editorial.url. A request is "{whose}" as the object of a
// sentence and "{Whose}" as its subject, which German tells apart.
func (a *API) notifyText(lang, key string, params map[string]string) string {
	return fillParams(a.languages().String(lang, langpack.Editors, key), params)
}

// notifyPlural is notifyText for a number, which the text has in {n}.
func (a *API) notifyPlural(lang, key string, count int, params map[string]string) string {
	text := a.languages().Plural(lang, langpack.Editors, key, count)
	return fillParams(strings.ReplaceAll(text, "{n}", strconv.Itoa(count)), params)
}

// languages are the language packs of the working tree (see API.Languages).
func (a *API) languages() *langpack.Set {
	if a.Languages == nil {
		return langpack.Builtin()
	}
	return a.Languages()
}

func fillParams(text string, params map[string]string) string {
	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", value)
	}
	return text
}

// notifyTime writes a time in lang, in the time zone loc, with the name of the zone.
func (a *API) notifyTime(lang string, at time.Time, loc *time.Location) string {
	formats, at := a.languages().Formats(lang), at.In(loc)
	return formats.DayAndTime(formats.Date("medium", at), formats.Time(at)) + " " + at.Format("MST")
}

func capitalize(text string) string {
	for i, r := range text {
		return strings.ToUpper(string(r)) + text[i+len(string(r)):]
	}
	return text
}
