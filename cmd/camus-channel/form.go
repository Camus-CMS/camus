package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/plugin"
)

// A form: a place that takes pages through a form on its website alone. For each page sent to it the plugin makes the
// sheet of the form (see plugin.Note.Sheet), and notes how it stands: to enter, entered, changed since it was entered
// (the changed fields marked), failed where a field the form needs has no value. What was entered it keeps in the note
// as the fingerprints of the fields (Data "entered"), so that a later change of the page is told from one that changes
// nothing the form holds.

// sheetData is what the template of a field of the sheet sees: the page as Camus sends it (.Page.Title, .Page.Link,
// .Page.Fields.teaser), what schema.org says of it (.LD.startDate, .LD.location.name), the values of the fields of the
// channel (.Channel.category) and the site (.Site.Title).
type sheetData struct {
	Page    plugin.Page
	LD      map[string]any
	Channel map[string]string
	Site    plugin.Site
}

// funcs are the functions the templates of a sheet call:
//
//	get .LD "location.address.postalCode"   the value at a path of keys, "" where there is none
//	date "02.01.2006" .LD.startDate          a date or time of schema.org (2026-05-09T20:00) in a layout of Go
//	plain .Page.Fields.body                  Markdown as plain text: no marks, links as their text
//	cut 200 .LD.description                  at most so many characters, shortened at a word, with "…"
//	join ", " .Page.Fields.tags              the values of a list, joined
//	default "free" .Page.Fields.price        the second, or the first where it is empty
//	match `\d{5}` .x                         the first match of a regular expression (of Go), or of its first group
//	                                         where it has one; "" for none
//	replace `\s+\d.*$` "" .x                 every match of a regular expression replaced ($1 for its first group)
//	json .Page.Title                         the value as JSON, null for none (for the body of a request of an api)
//	slug 50 .Page.URL                        a name of small letters, digits and "-", at most so many characters
//	                                         (a longer one ends in a part of its hash, so that it stays its own)
//	path .Channel.event                      the value as a part of an address, its "/" and "?" escaped
//	pluck "available" .Answer.results        the value at a key (a path of keys) of each object of a list
//	where "closed" false .Answer.results     the objects of a list whose value at a key is the one given
//	total (pluck "left" .x)                  the sum of the numbers of a list; "" where one of them is none
//	any (pluck "available" .x)               whether one of the values of a list is true, a number not 0 or a text
var funcs = template.FuncMap{
	"get":     getPath,
	"date":    formatDate,
	"plain":   plainText,
	"cut":     func(n int, value any) string { return cut(asText(value), n) },
	"join":    join,
	"default": func(fallback, value any) any { return defaultOf(fallback, value) },
	"match":   match,
	"replace": replace,
	"json":    asJSON,
	"slug":    slugOf,
	"path":    func(value any) string { return url.PathEscape(asText(value)) },
	"pluck":   pluck,
	"where":   where,
	"total":   total,
	"any":     anyOf,
}

// patterns are the regular expressions of the templates, compiled once.
var patterns sync.Map

// pattern is the regular expression; an error makes the value of the field one that could not be made.
func pattern(expr string) (*regexp.Regexp, error) {
	if known, ok := patterns.Load(expr); ok {
		return known.(*regexp.Regexp), nil //nolint:forcetypeassert // the map holds nothing else
	}
	compiled, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}
	patterns.Store(expr, compiled)
	return compiled, nil
}

// match is the first match of expr in the value, or of its first group where it has one; "" for none.
func match(expr string, value any) (string, error) {
	re, err := pattern(expr)
	if err != nil {
		return "", err
	}
	found := re.FindStringSubmatch(asText(value))
	switch {
	case found == nil:
		return "", nil
	case len(found) > 1:
		return strings.TrimSpace(found[1]), nil
	}
	return strings.TrimSpace(found[0]), nil
}

// replace is the value with every match of expr replaced by with ($1 for the first group).
func replace(expr, with string, value any) (string, error) {
	re, err := pattern(expr)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(re.ReplaceAllString(asText(value), with)), nil
}

// getPath is the value at the path of keys ("location.address.postalCode") in a value of JSON, as a text; "" where
// there is none.
func getPath(value any, keys string) string {
	for key := range strings.SplitSeq(keys, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return ""
		}
		value = object[key]
	}
	return asText(value)
}

// asText is a value of JSON as a text: a number as it is written, a list joined by ", ", nothing as "".
func asText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case []any:
		return join(", ", typed)
	case map[string]any:
		return ""
	}
	return fmt.Sprint(value)
}

// join is the values of a list as texts, joined by sep.
func join(sep string, value any) string {
	var parts []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if text := asText(item); text != "" {
				parts = append(parts, text)
			}
		}
	case []string:
		parts = typed
	default:
		return asText(value)
	}
	return strings.Join(parts, sep)
}

// defaultOf is value, or fallback where value is empty.
func defaultOf(fallback, value any) any {
	if strings.TrimSpace(asText(value)) == "" {
		return fallback
	}
	return value
}

// formatDate writes a date or time of schema.org in a layout of Go ("02.01.2006", "15:04"), in the offset it was
// written with; "" for none, the value as it is where it is none.
func formatDate(layout string, value any) string {
	text := strings.TrimSpace(asText(value))
	if text == "" {
		return ""
	}
	for _, form := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.Parse(form, text); err == nil {
			return t.Format(layout)
		}
	}
	return text
}

var (
	markLink    = regexp.MustCompile(`!?\[([^\]]*)\](?:\([^)]*\)(?:\{[^{}\n]*\})?|\{\.[^{}\n]*\})`)
	markAttrs   = regexp.MustCompile(`(?m)\s*\{[#.][A-Za-z0-9_-]+(?:\s+[#.][A-Za-z0-9_-]+)?\}$`)
	markHeading = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	markQuote   = regexp.MustCompile(`(?m)^>\s?`)
	markEmph    = regexp.MustCompile(`(\*\*|__|\*|_|~~|==|` + "`" + `)`)
	markSup     = regexp.MustCompile(`\^([^\s^]+)\^`)
	markSub     = regexp.MustCompile(`(^|[^~])~([^\s~]+)~`)
	markBreak   = regexp.MustCompile(`\\\n`)
	blankLines  = regexp.MustCompile(`\n{3,}`)
)

// plainText is Markdown (and the notation of Camus) as plain text: links, images and spans with a style as their text,
// no headings, quotes or emphasis, no anchors or styles of blocks ("{#name .style}" at the end of a line), superscript
// and subscript as their text (m^2^ → m2), a line break ("\" at the end of a line) as one, a row of a table as its
// cells (see tableRows).
func plainText(value any) string {
	text := tableRows(asText(value))
	text = markLink.ReplaceAllString(text, "$1")
	text = markAttrs.ReplaceAllString(text, "")
	text = markHeading.ReplaceAllString(text, "")
	text = markQuote.ReplaceAllString(text, "")
	text = markBreak.ReplaceAllString(text, "\n")
	text = markSup.ReplaceAllString(text, "$1")
	text = markSub.ReplaceAllString(text, "$1$2")
	text = markEmph.ReplaceAllString(text, "")
	text = blankLines.ReplaceAllString(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n")
	return strings.TrimSpace(text)
}

// tableRows: the rows of the tables in the text ("| a | b |") as their cells, separated by " · ", without the rows of
// dashes ("|---|:-:|"); "\|" is a "|" in a cell.
func tableRows(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	for _, line := range lines {
		row := strings.TrimSpace(line)
		if !strings.HasPrefix(row, "|") {
			out = append(out, line)
			continue
		}
		row = strings.TrimSuffix(strings.TrimPrefix(strings.ReplaceAll(row, `\|`, "\x00"), "|"), "|")
		cells := strings.Split(row, "|")
		dashes := true
		for i, cell := range cells {
			cells[i] = strings.ReplaceAll(strings.TrimSpace(cell), "\x00", "|")
			dashes = dashes && cells[i] != "" && strings.Trim(cells[i], "-:") == "" && strings.Contains(cells[i], "-")
		}
		if !dashes {
			out = append(out, strings.Join(cells, " · "))
		}
	}
	return strings.Join(out, "\n")
}

// cut is text of at most n characters: a longer one shortened at the last space before, with "…".
func cut(text string, n int) string {
	if n <= 0 || utf8.RuneCountInString(text) <= n {
		return text
	}
	runes := []rune(text)[:max(n-1, 0)]
	if i := strings.LastIndexAny(string(runes), " \n\t"); i > len(string(runes))/2 {
		return strings.TrimRight(string(runes)[:i], " \n\t,;:.-") + "…"
	}
	return strings.TrimRight(string(runes), " \n\t") + "…"
}

// buildSheet is the sheet of the form for the page: each field with its value, the most characters the form takes
// (Camus shortens a longer value) and what is wrong with it; missing says whether a field the form needs has none.
func (p *Profile) buildSheet(data sheetData) (sheet []plugin.SheetEntry, missing bool) {
	for _, field := range p.Sheet {
		entry := plugin.SheetEntry{
			Label: field.Label, Kind: field.Kind, Help: field.Help, Max: field.Max, Write: field.Write,
		}
		if entry.Kind == plugin.SheetText {
			entry.Kind = ""
		}
		var out strings.Builder
		if err := field.template.Execute(&out, data); err != nil {
			entry.Problem = probBroken
		} else {
			entry.Value = strings.TrimSpace(strings.ReplaceAll(out.String(), "<no value>", ""))
		}
		if mapped, ok := field.Map[entry.Value]; ok {
			entry.Value = mapped
		}
		switch {
		case entry.Problem != "":
		case entry.Value == "" && field.Required:
			entry.Problem, missing = probMissing, true
		case entry.Value != "" && len(field.Choices) > 0 && !slices.Contains(field.Choices, entry.Value):
			entry.Problem = probNotFound
		}
		sheet = append(sheet, entry)
	}
	return sheet, missing
}

// fingerprint is what tells a value of a field of the sheet from another: the first bytes of the hash of its label
// and its value.
func fingerprint(entry plugin.SheetEntry) string {
	sum := sha256.Sum256([]byte(entry.Label + "\x00" + entry.Value))
	return hex.EncodeToString(sum[:6])
}

// fingerprints are those of the fields of a sheet, as a note keeps them.
func fingerprints(sheet []plugin.SheetEntry) string {
	var out []string
	for _, entry := range sheet {
		out = append(out, fingerprint(entry))
	}
	return strings.Join(out, ",")
}

// form is a channel that is a form.
type form struct {
	profile *Profile
}

// onPage makes the sheet of a page that is sent or changed, and asks to take out one that is withdrawn after it was
// entered (one that never was is forgotten).
func (f *form) onPage(_ context.Context, event plugin.Event, data plugin.PageEvent) (plugin.EventReply, error) {
	note := data.Page.Note
	entered := ""
	if note != nil {
		entered = note.Data["entered"]
	}
	if event.Type == plugin.EventPageWithdrawn {
		if entered == "" {
			return plugin.EventReply{Forget: true}, nil
		}
		return plugin.EventReply{Note: &plugin.Note{
			State: plugin.StateTodo, Text: noteGone, Link: f.profile.Form, Data: map[string]string{"entered": entered},
			Actions: []string{actionTakenOut},
		}}, nil
	}
	sheet, missing := f.profile.buildSheet(sheetData{
		Page: data.Page, LD: data.Page.JSONLD, Channel: data.Page.Channel, Site: data.Site,
	})
	return plugin.EventReply{Note: f.noteOf(sheet, missing, entered)}, nil
}

// noteOf is the note of a page with its sheet: how it stands, by what was entered (the fingerprints, "" for nothing),
// and the actions that fit: Entered while there is something to enter, Taken out once something was entered.
func (f *form) noteOf(sheet []plugin.SheetEntry, missing bool, entered string) *plugin.Note {
	note := &plugin.Note{Link: f.profile.Form, Sheet: sheet}
	if entered != "" {
		note.Data = map[string]string{"entered": entered}
	}
	was := strings.Split(entered, ",")
	changed := false
	if entered != "" {
		for i := range note.Sheet {
			if !slices.Contains(was, fingerprint(note.Sheet[i])) {
				note.Sheet[i].Changed, changed = true, true
			}
		}
	}
	switch {
	case missing:
		note.State, note.Text = plugin.StateFailed, noteMissing
	case entered == "":
		note.State, note.Text = plugin.StateTodo, noteEnter
		note.Actions = []string{actionEntered}
	case changed:
		note.State, note.Text = plugin.StateTodo, noteChanged
		note.Actions = []string{actionEntered}
	default:
		note.State, note.Text = plugin.StateDone, noteEntered
	}
	if entered != "" {
		note.Actions = append(note.Actions, actionTakenOut)
	}
	return note
}

// entered says that what the sheet of the page holds is entered in the form.
func (f *form) entered(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	if req.Page == nil {
		return plugin.ActionResult{}, errNoPage
	}
	if !req.Page.Live {
		return plugin.ActionResult{Message: msgNotLive}, nil
	}
	note := req.Page.Note
	if note == nil || len(note.Sheet) == 0 {
		return plugin.ActionResult{Message: msgNoSheet}, nil
	}
	sheet := slices.Clone(note.Sheet)
	for i := range sheet {
		sheet[i].Changed = false
	}
	missing := slices.ContainsFunc(sheet, func(e plugin.SheetEntry) bool { return e.Problem == probMissing })
	return plugin.ActionResult{Message: msgEntered, Note: f.noteOf(sheet, missing, fingerprints(sheet))}, nil
}

// takenOut says that the page is taken out there: the note goes, until the page is sent again.
func (f *form) takenOut(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	if req.Page == nil {
		return plugin.ActionResult{}, errNoPage
	}
	return plugin.ActionResult{Message: msgTakenOut, Forget: true}, nil
}
