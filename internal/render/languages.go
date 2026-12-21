package render

import (
	"errors"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// The languages of a site (see site.Site.Languages and package translation). A render is in the language of its page
// (Env.Lang). A reference names a page, not one of its versions: wherever a page leads to another one (a link, a
// teaser, a list of the pages of a folder, the navigation the theme finds at /_navigation), it leads to the version in
// its own language, and to the page as it is where that has none. A list shows only pages in the language of the page
// it is on.
//
// A language may fall back to others (see site.Site.Fallbacks): then a reference leads to the version in the first
// language of its chain that has one, a list shows the pages of the folder that have no version in the language in the
// first language of the chain that has one (see gather), at their own address and in their own language, and a page
// shows a field it has no value of as the next version along the chain that has one shows it (see display).

// translationState is what the renders of one request know about the languages of the site, shared with the embedded
// views: the index of the versions (read the first time it is needed, see SetTranslations), and the definitions that
// say which fields a translation shares with its original.
type translationState struct {
	once     sync.Once
	index    *translation.Index
	set      bool
	registry *schema.Registry
}

// SetTranslations gives the render the index of the versions of the pages of its site, which the pipeline has read
// already; without it the render reads it itself when it first needs it.
func (e *Env) SetTranslations(index *translation.Index) {
	if e.tr == nil {
		e.tr = &translationState{}
	}
	e.tr.index, e.tr.set = index, true
}

// translations is the index of the versions of the pages of the site; nil for a site with one language. One that cannot
// be read is logged, and the render goes on as if no page had a translation.
func (e *Env) translations() *translation.Index {
	if !e.Site.Multilingual() || e.tr == nil {
		return nil
	}
	e.tr.once.Do(func() {
		if e.tr.set {
			return
		}
		index, err := e.r.Translations.Index(e.Ctx, e.Source, e.Site)
		if err != nil {
			slog.Warn("the translations of the site cannot be read", "site", e.Site.Name, "err", err)
		}
		e.tr.index = index
	})
	return e.tr.index
}

// SetPage makes pageModel the page being rendered: the render is in its language (with the settings of the site in it),
// and a translation shows the fields it shares with its original as the original has them, which direct editing leaves
// alone. It returns the page as it is shown.
func (e *Env) SetPage(pageModel *model.Model) *model.Model {
	if rel, ok := e.Site.Rel(pageModel.Path); ok {
		e.Lang = e.Site.LanguageOf(rel)
	}
	e.Settings = e.settingsIn(e.Lang)
	shown := e.display(pageModel)
	e.shared, e.entryLists, e.fallbacks, e.ownPage = shown.shared, shown.lists, shown.fallbacks, pageModel
	e.shownPage = shown.page
	return shown.page
}

// lookedUp notes that the render looked up the versions of the page at the content path, for the cache tags of what it
// makes (see package cachetag): a version added or taken away elsewhere changes what it shows.
func (e *Env) lookedUp(index *translation.Index, contentPath string) {
	if reads := cachetag.ReadsOf(e.Source); reads != nil {
		reads.Versions(e.Site.Name, index.Original(contentPath))
	}
}

// version is the content path of the version of a page or folder in the language of the render, or else in the first
// language it falls back to that has one (see chain): the path itself when it is in that language, or when it has no
// version in any of them.
func (e *Env) version(contentPath string) string {
	if e.translations() == nil || !strings.HasPrefix(contentPath, "/") {
		return contentPath
	}
	for _, lang := range e.chain() {
		if version, ok := e.versionIn(path.Clean(contentPath), lang); ok {
			return version
		}
	}
	return contentPath
}

// versionIn is the content path of the version of a page or folder in lang, and whether it has one: the path itself
// where it lies in lang.
func (e *Env) versionIn(contentPath, lang string) (string, bool) {
	index := e.translations()
	if index == nil {
		return contentPath, e.Site.LanguageOf(contentPath) == lang
	}
	e.lookedUp(index, contentPath)
	return index.Version(contentPath, lang)
}

// chain is the language of the render and the languages it falls back to, in order (see site.Site.Fallbacks).
func (e *Env) chain() []string { return e.Site.Chain(e.language()) }

// gather is what a list in the language of the render shows of the folder at a content path: the pages read finds in
// the version of the folder in that language, and, where the language falls back to others, those it finds in the
// versions of the folder in them that have no version in a language before theirs in the chain (see firstIn). Each is
// shown at its own address and in its own language. read reads the pages of one folder (a content path) into out; a
// folder without a version in any language of the chain has none.
func (e *Env) gather(contentPath string, read func(folder string, out *[]*model.Model) error) ([]*model.Model, error) {
	contentPath = path.Clean("/" + contentPath)
	chain := e.chain()
	var out []*model.Model
	var done []string
	for at, lang := range chain {
		folder, ok := e.versionIn(contentPath, lang)
		if !ok || slices.Contains(done, folder) {
			continue
		}
		done = append(done, folder)
		var found []*model.Model
		if err := read(folder, &found); err != nil {
			return nil, err
		}
		for _, page := range found {
			if at == 0 || e.firstIn(page, chain[:at]) {
				out = append(out, page)
			}
		}
	}
	return out, nil
}

// firstIn says whether a list shows a page in a language it falls back to: whether the page has no version in any of
// the languages before (that of the list, and those it falls back to first). One that has, also a version not shown
// now (off the net, or kept from the one who asks), stands for it, so a list never shows one page twice, and never the
// original of a translation that is not out yet.
func (e *Env) firstIn(page *model.Model, before []string) bool {
	publicPath, ok := e.Site.PublicPath(page.Path)
	if !ok {
		return false
	}
	for _, lang := range before {
		if _, has := e.versionIn(publicPath, lang); has {
			return false
		}
	}
	return true
}

// settingsIn are the settings of the site for a page in lang (see theme.Resolved.SettingsIn): a text the site keeps at
// the theme's default comes translated as T translates. An env made without a resolved theme keeps its Settings.
func (e *Env) settingsIn(lang string) map[string]any {
	if e.resolved == nil {
		return e.Settings
	}
	return e.resolved.SettingsIn(lang, func(lang, text string) string { return e.registry().Translate(lang, text) })
}

// language is the language of the render (Lang; the default language of the site while none is set).
func (e *Env) language() string {
	if e.Lang == "" {
		return e.Site.Language()
	}
	return e.Lang
}

// Home is the public path of the home page in the language of the render: "/" for the default language, the version
// of the home page in another one ("/en"). Everything of the language lies below it, so a navigation marks it as
// current on itself only:
//
//	{{if or (eq $path $cur) (and (ne $path $.Env.Home) (hasprefix $cur (printf "%s/" $path)))}}
func (e *Env) Home() string { return e.version("/") }

// langOf is the language of a page of the site where it is another than that of the render; "" where it is the same,
// and on a site with one language.
func (e *Env) langOf(pageModel *model.Model) string {
	if !e.Site.Multilingual() || pageModel == nil {
		return ""
	}
	rel, ok := e.Site.Rel(pageModel.Path)
	if lang := e.Site.LanguageOf(rel); ok && lang != e.language() {
		return lang
	}
	return ""
}

// LangAttr is the attribute lang of a page a template lists itself, without a view of its own (see Render), where its
// language is another than that of the page around it (WCAG 3.1.2): a list in a language that falls back to others
// shows the pages it has no version of in theirs (see site.Site.Fallbacks). Nothing else:
//
//	{{range .Env.Children "/news" 5}}<li{{$.Env.LangAttr .}}><a href="{{$.Env.URL .}}">{{.Title}}</a></li>{{end}}
func (e *Env) LangAttr(target any) template.HTMLAttr {
	pageModel, err := e.resolve(target)
	if err != nil {
		return ""
	}
	if lang := e.langOf(pageModel); lang != "" {
		return template.HTMLAttr(` lang="` + html.EscapeString(lang) + `"`) //nolint:gosec // G203: escaped
	}
	return ""
}

// langAttribute finds an attribute lang in a start tag.
var langAttribute = regexp.MustCompile(`(?i)\slang\s*=`)

// withLang gives the first element of the output of an embedded view the attribute lang, unless it has one: the
// language of its page where that is another than the one around it (see Render). A view that writes several elements
// side by side should wrap them in one.
func withLang(body, lang string) string {
	for at := 0; at < len(body); {
		start := strings.IndexByte(body[at:], '<')
		if start < 0 {
			return body
		}
		start += at
		end := start + 1
		for end < len(body) && (isASCIILetter(body[end]) || end > start+1 && (body[end] == '-' ||
			body[end] >= '0' && body[end] <= '9')) {
			end++
		}
		if end == start+1 { // a comment, a closing tag, or a lone "<" in the text
			at = start + 1
			continue
		}
		closing := strings.IndexByte(body[end:], '>')
		if closing >= 0 && langAttribute.MatchString(body[end:end+closing]) {
			return body
		}
		return body[:end] + ` lang="` + html.EscapeString(lang) + `"` + body[end:]
	}
	return body
}

// isASCIILetter says whether a byte is a letter of the alphabet, as a tag name begins with one.
func isASCIILetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// shownModel is a model as a page shows it (see display): the model; the field paths ("fields.start", "meta.date") that
// come from another version, which direct editing leaves alone; the lists of entries that come from the original with
// the texts of the translation in them (see schema.Entries); and the values that come from a version in a language it
// falls back to, by their field paths ("title", "fields.summary"), with that language.
type shownModel struct {
	page      *model.Model
	shared    map[string]bool
	lists     map[string]schema.Entries
	fallbacks map[string]string
}

// shown is a model as a page or a list shows it (see display).
func (e *Env) shown(pageModel *model.Model) *model.Model { return e.display(pageModel).page }

// display is a model as a page shows it: a translation with the fields it shares with its original as the original has
// them (see translation.Merge), and, where its language falls back to others (see site.Site.Fallbacks), with the title
// and the fields it has no value of (see isEmptyValue) as the first version along the chain that has one has them. A
// text that comes so stays editable in the page, where what is typed is the translation; a list or an object comes
// whole and is changed in the form.
func (e *Env) display(pageModel *model.Model) shownModel {
	shown := shownModel{page: pageModel}
	index := e.translations()
	if index == nil {
		return shown
	}
	contentPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok {
		return shown
	}
	e.lookedUp(index, contentPath)
	if file := index.File(index.Original(contentPath)); file != "" && file != pageModel.Path {
		if original := e.versionModel(file, pageModel.Type); original != nil {
			sharing := e.registry().Shared(pageModel.Type)
			shown.shared = make(map[string]bool, len(sharing.Fields)+len(sharing.Meta))
			for _, name := range sharing.Fields {
				shown.shared["fields."+name] = true
			}
			for _, name := range sharing.Meta {
				shown.shared["meta."+name] = true
			}
			shown.page, shown.lists = translation.Merge(pageModel, original, sharing), sharing.Lists
		}
	}
	e.fallBack(&shown, index, contentPath)
	return shown
}

// fallBack fills in what a version lacks from the versions in the languages its own falls back to, one after another:
// its title, and every field it has no value of that the page does not take from its original anyway.
func (e *Env) fallBack(shown *shownModel, index *translation.Index, contentPath string) {
	chain := e.Site.Chain(e.Site.LanguageOf(contentPath))
	var filled *model.Model // a copy of the page with fields of its own, once something is filled in
	for _, lang := range chain[1:] {
		version, ok := index.Version(contentPath, lang)
		if !ok || version == contentPath || index.File(version) == "" {
			continue
		}
		other := e.versionModel(index.File(version), shown.page.Type)
		if other == nil {
			continue
		}
		fill := func() *model.Model {
			if filled == nil {
				copied := *shown.page
				copied.Fields = maps.Clone(copied.Fields)
				if copied.Fields == nil {
					copied.Fields = map[string]any{}
				}
				filled = &copied
			}
			return filled
		}
		if strings.TrimSpace(shown.page.Title) == "" && strings.TrimSpace(other.Title) != "" {
			fill().Title = other.Title
			shown.fallenBack("title", lang, false)
		}
		for _, name := range slices.Sorted(maps.Keys(other.Fields)) {
			value := other.Fields[name]
			_, isList := shown.lists[name]
			if isList || shown.shared["fields."+name] || isEmptyValue(value) || !isEmptyValue(shown.page.Fields[name]) {
				continue
			}
			fill().Fields[name] = value
			_, isText := value.(string)
			shown.fallenBack("fields."+name, lang, !isText)
		}
		if filled != nil {
			shown.page = filled
		}
	}
}

// fallenBack notes that the value at a field path comes from the version in lang; one that is no text, a list or an
// object, is not edited in the page (see shownModel.shared).
func (s *shownModel) fallenBack(fieldPath, lang string, whole bool) {
	if s.fallbacks == nil {
		s.fallbacks = map[string]string{}
	}
	s.fallbacks[fieldPath] = lang
	if whole {
		if s.shared == nil {
			s.shared = map[string]bool{}
		}
		s.shared[fieldPath] = true
	}
}

// versionModel is the model of another version of a page (its resource path), if it is of the same type and can be
// read; nil else.
func (e *Env) versionModel(resourcePath, typ string) *model.Model {
	loaded, err := e.Source.Get(e.Ctx, resourcePath)
	if err != nil {
		if !errors.Is(err, resource.ErrNotFound) {
			slog.Warn("a version of a page cannot be read", "site", e.Site.Name, "path", resourcePath, "err", err)
		}
		return nil
	}
	other, err := e.parse(loaded)
	if err != nil || other.Type != typ {
		return nil
	}
	return other
}

// registry holds the definitions of the site: those of the core and of its extensions, and the translations of its
// theme.
func (e *Env) registry() *schema.Registry {
	if e.tr == nil {
		e.tr = &translationState{}
	}
	if e.tr.registry == nil {
		e.tr.registry = schema.NewRegistry(theme.TextSources(e.packs().Source(), e.Theme, e.Extensions)...)
	}
	return e.tr.registry
}

// T is a text the theme shows visitors, in the language of the page: the text as written (in English), or its
// translation from the translations of the theme, the extensions and the core (theme.yaml, types.yaml, core.yaml:
// translations.<language>). A placeholder in braces takes the value that follows its name:
//
//	{{.Env.T "Read more"}}   {{.Env.T "{n} min read" "n" (readingtime .Model.Fields.body)}}
func (e *Env) T(text string, args ...any) string {
	return fillArgs(e.registry().Translate(e.language(), text), args)
}

// fillArgs fills the placeholders of a text in from pairs of a name and a value.
func fillArgs(text string, args []any) string {
	for i := 0; i+1 < len(args); i += 2 {
		text = strings.ReplaceAll(text, "{"+fmt.Sprint(args[i])+"}", fmt.Sprint(args[i+1]))
	}
	return text
}

// Tn is T for a count: the text for one (one) or for any other number (other), with the count in {n}. Where a language
// pack gives the translation forms for the plural categories of its language (see langpack.Text), they apply:
//
//	{{.Env.Tn $p.Total "{n} event" "{n} events"}}
func (e *Env) Tn(n any, one, other string, args ...any) string {
	lang, count, args := e.language(), toCount(n), append([]any{"n", n}, args...)
	if forms := e.registry().Plural(lang, other); forms != nil {
		return fillArgs(langpack.Text{Forms: forms}.For(lang, count), args)
	}
	text := other
	if count == 1 {
		text = one
	}
	return e.T(text, args...)
}

// toCount reads a count from a template (an int of any size, or a number in a string); 0 for anything else.
func toCount(value any) int {
	switch count := value.(type) {
	case int:
		return count
	case int64:
		return int(count)
	case uint64:
		return int(min(count, math.MaxInt))
	case float64:
		return int(count)
	}
	var n int
	if _, err := fmt.Sscan(fmt.Sprint(value), &n); err == nil {
		return n
	}
	return 0
}

// isShared says whether a field path of the page being rendered comes from its original (see SetPage).
func (e *Env) isShared(fieldPath string) bool {
	_, own := e.ownPath(fieldPath)
	return !own
}

// ownPath is where a field path of the page being rendered lies in its own file, and whether it lies there at all: in
// a translation not what it shares with its original (see SetPage). In a list of entries the translation has the texts
// of, by the ids of the entries (see schema.Entries), the entry of the shown page at a position may be at another one
// in the translation, or not there yet; which entries there are is the original's, and so is every other value of an
// entry: "fields.members.2.role" may be "fields.members.0.role" of the translation.
func (e *Env) ownPath(fieldPath string) (string, bool) {
	parts := strings.Split(fieldPath, ".")
	if len(parts) < 2 || e.shared[parts[0]+"."+parts[1]] {
		return fieldPath, len(parts) < 2
	}
	own, isList := e.entryLists[parts[1]]
	if parts[0] != "fields" || !isList || e.shownPage == nil || e.ownPage == nil {
		return fieldPath, true
	}
	shown, mine := e.shownPage.Fields[parts[1]], e.ownPage.Fields[parts[1]]
	for at := 2; ; at += 2 {
		if at+1 >= len(parts) { // the list, or an entry, itself: which entries there are is the original's
			return fieldPath, false
		}
		index, err := strconv.Atoi(parts[at])
		shownItems, _ := shown.([]any)
		if err != nil || index < 0 || index >= len(shownItems) {
			return fieldPath, false
		}
		entry, _ := shownItems[index].(map[string]any)
		id, _ := entry["id"].(string)
		mineItems, _ := mine.([]any)
		place := slices.IndexFunc(mineItems, func(item any) bool {
			theirs, _ := item.(map[string]any)
			return id != "" && theirs["id"] == id
		})
		if place < 0 {
			return fieldPath, false // a text the translation does not have yet: the form adds it
		}
		parts[at] = strconv.Itoa(place)
		name := parts[at+1]
		if slices.Contains(own.Own, name) {
			return strings.Join(parts, "."), true
		}
		nested, isNested := own.Lists[name]
		if !isNested {
			return fieldPath, false
		}
		ownEntry, _ := mineItems[place].(map[string]any)
		own, shown, mine = nested, entry[name], ownEntry[name]
	}
}

// Language is one language of the site as a language switcher shows it (see Env.Languages).
type Language struct {
	Lang    string // its code, e.g. en
	URL     string // the version of the page in it, or else the home page of the language; "" when there is neither
	Page    bool   // URL is the version of the page itself
	Current bool   // the language of the page being rendered
}

// Languages are the languages of the site for a language switcher, in their order: for each one the version of the
// page in it, or else its home page. nil for a site with one language. In the layout:
//
//	{{with .Env.Languages .Model}}<nav>{{range .}}{{if .Current}}<b>{{upper .Lang}}</b>{{else if .URL}}
//	  <a href="{{.URL}}" hreflang="{{.Lang}}" lang="{{.Lang}}">{{upper .Lang}}</a>{{end}}{{end}}</nav>{{end}}
func (e *Env) Languages(target any) []Language {
	if !e.Site.Multilingual() {
		return nil
	}
	index := e.translations()
	var versions map[string]string
	if pageModel, err := e.resolve(target); err == nil && !e.NotFound {
		if publicPath, ok := e.Site.PublicPath(pageModel.Path); ok {
			e.lookedUp(index, publicPath)
			versions = index.Versions(publicPath)
		}
	}
	out := make([]Language, 0, len(e.Site.Languages))
	for _, lang := range e.Site.Languages {
		entry := Language{Lang: lang, Current: lang == e.language()}
		if version, ok := versions[lang]; ok {
			entry.URL, entry.Page = e.href(version), true
		} else if home := e.home(index, lang); home != "" {
			entry.URL = e.href(home)
		}
		out = append(out, entry)
	}
	return out
}

// home is the content path of the home page of a language: the version of the home page in it, or else the index page
// of its folder; "" when it has neither.
func (e *Env) home(index *translation.Index, lang string) string {
	e.lookedUp(index, "/")
	if version, ok := index.Version("/", lang); ok && index.File(version) != "" {
		return version
	}
	root := e.Site.LanguageRoot(lang)
	if exists, err := e.Source.Exists(e.Ctx, path.Join(e.Site.Root, root, "index.yaml")); err == nil && exists {
		return root
	}
	return ""
}

// alternates are the absolute addresses of the versions of a page by language, for search engines (see Head and the
// sitemap); nil when it has none in another language or the site has no base_url.
func (e *Env) alternates(publicPath string) map[string]string {
	index := e.translations()
	if index != nil {
		e.lookedUp(index, publicPath)
	}
	versions := index.Versions(publicPath)
	if versions == nil || e.Site.BaseURL == "" {
		return nil
	}
	out := make(map[string]string, len(versions))
	for lang, version := range versions {
		out[lang] = e.absPath(version)
	}
	return out
}
