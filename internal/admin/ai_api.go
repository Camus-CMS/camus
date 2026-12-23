package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/plugin"
)

// The AI assistance (see package ai): what the editorial UI asks the AI service for, each only for a site that uses it
// for that (site.Site.AI, for the library the configuration) while the configuration names a service.
//
//	POST /_camus/api/ai/pretranslate  {"path", "only"}  translate the texts of a translation in advance, into the
//	     user's draft of it: all the texts of its original ("only": "all"), or those that changed since the
//	     translation followed it ("changed") → the draft as saving a page answers it, with "translated" (how many
//	     texts) and "untranslated" (those the service gave no usable translation of: {"field", "reason"})
//	POST /_camus/api/ai/translate  {"path", "text", "lang"}  translate one text, written in the language "lang", into
//	     the language of the page: the description of an image in the small form of the page, from that of its
//	     original or of the media → {"text"}
//	POST /_camus/api/ai/write  {"path", "action", "field", "text", "page", "instructions"}  write or revise the text
//	     of a field (see ai.WriteRequest) → {"text"}
//	POST /_camus/api/sites/{site}/ai/describe/{path...}  {"langs", "context", "history"}  suggest a description of an
//	     image (a raster image, or an SVG from its code) in each of the languages → {"descriptions": {language:
//	     text}}; "history" holds the suggestions so far
//	     ([{"descriptions", "instructions"}]: as the editor left each, and what to change in it)
//	POST /_camus/api/sites/{site}/ai/focus/{path...}  {"lang"}  suggest the focal point of an image, and name what is
//	     there in the language → {"focus": "40% 30%", "subject"}; the details of the image offer it from then on (see
//	     focusSuggestions)
//	POST /_camus/api/ai/suggest  {"path", "channel", "field", "page"}  suggest the value of a field of a channel (the
//	     plugin) for the page, from its texts ("page", its title first) → {"value"} ("" where they say nothing that
//	     fits); only for a field the plugin says what to suggest for (plugin.Field.Suggest)
//	POST /_camus/api/ai/sheet  {"path", "channel", "entry", "action", "instructions"}  write the text to enter for an
//	     entry (its index) of the sheet the channel noted on the page (see ai.SheetRequest; "action" one of
//	     ai.SheetActions, ai.SheetWrite for an entry that asks for a text) → {"text", "value"}: "value" is the value
//	     of the entry it was written for, which keeping it names (see reviseSheet)
//	POST /_camus/api/ai/release-note  {"sites", "paths", "with_files", "lang"}  write the note of a release from what
//	     it would change (see ai_note.go) → {"text"}
//
// The channels of a site that uses the service for them (ai: [channels]) have it write the texts of their sheets that
// an entry asks for, and those that are longer than the form takes shorter, when they note a page (see ChannelWrite).
//
// None of them changes what is saved: a translation goes into a draft, which the editor checks and saves; a text, a
// description and a focal point go into the form, which the editor saves.

func (a *API) registerAI(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/ai/pretranslate", a.need(RoleEditor, a.pretranslate))
	mux.HandleFunc("POST /_camus/api/ai/translate", a.need(RoleEditor, a.aiTranslate))
	mux.HandleFunc("POST /_camus/api/ai/write", a.need(RoleEditor, a.aiWrite))
	mux.HandleFunc("POST /_camus/api/sites/{site}/ai/describe/{path...}", a.need(RoleEditor, a.aiDescribe))
	mux.HandleFunc("POST /_camus/api/sites/{site}/ai/focus/{path...}", a.need(RoleEditor, a.aiFocus))
	mux.HandleFunc("POST /_camus/api/ai/help", a.need(RoleEditor, a.aiHelp))
	mux.HandleFunc("POST /_camus/api/ai/suggest", a.need(RoleEditor, a.aiSuggest))
	mux.HandleFunc("POST /_camus/api/ai/sheet", a.need(RoleEditor, a.aiSheet))
	mux.HandleFunc("POST /_camus/api/ai/release-note", a.need(RoleEditor, a.aiReleaseNote))
}

var (
	errNoAI          = errors.New("the site does not use the AI service for this")
	errNoTranslation = errors.New("the page is no translation of another page")
	errOtherType     = errors.New("the page has another type than its original")
	// errBaseUnknown: the translation says which state of its original it follows, but no release holds that state (or
	// it says none): which texts changed since, nobody can tell.
	errBaseUnknown      = errors.New("which texts of the original changed is not known; translate all of them")
	errChangedMeanwhile = errors.New("the page was changed while it was being translated")
)

// aiStatus is what the UI learns about the AI service: nil when there is none.
func (a *API) aiStatus() map[string]any {
	if a.AI == nil {
		return nil
	}
	info := a.AI.Info()
	return map[string]any{"model": info.Model, "models": a.AI.Models(), "vision": info.Vision, "help": a.AIHelp}
}

// aiFunctions are the functions of the AI assistance a site (or the library) can use now: those it asks for that the
// service can do. Never nil.
func (a *API) aiFunctions(contentSite *site.Site) []string {
	out := []string{}
	if a.AI == nil || contentSite == nil {
		return out
	}
	wanted := contentSite.AI
	if contentSite.IsLibrary() {
		wanted = a.LibraryAI
	}
	for _, function := range wanted {
		if !slices.Contains(ai.Seeing, function) || a.AI.InfoOf(function).Vision {
			out = append(out, function)
		}
	}
	return out
}

// allowLong lets the answer to a request that makes requests to the AI service take as long as they may (the server
// writes every other answer within a few seconds).
func (a *API) allowLong(w http.ResponseWriter, requests int) {
	deadline := time.Now().Add(time.Duration(max(1, requests))*a.AI.Timeout() + time.Minute)
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
}

// aiCall reads the body of a request and checks that the site of the page at the path it names uses the AI service
// for function; it returns the page and its site, or answers itself.
func (a *API) aiCall(w http.ResponseWriter, r *http.Request, in any, pagePath func() string, function string) (
	string, *site.Site, bool,
) {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return "", nil, false
	}
	resourcePath, err := resource.Clean(pagePath())
	contentSite := a.sites().ForResource(resourcePath)
	if err != nil || !model.IsModelFile(resourcePath) || contentSite == nil {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml page inside a site"))
		return "", nil, false
	}
	if !slices.Contains(a.aiFunctions(contentSite), function) {
		writeErr(w, http.StatusForbidden, errNoAI)
		return "", nil, false
	}
	return resourcePath, contentSite, true
}

// failAI answers a request to the AI service that failed.
func (a *API) failAI(w http.ResponseWriter, r *http.Request, err error) {
	var serviceErr *ai.ServiceError
	switch {
	case errors.Is(err, ai.ErrLimit):
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, ai.ErrNoVision), errors.Is(err, ai.ErrNothingToWrite), errors.Is(err, errNoTranslation),
		errors.Is(err, errOtherType):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, ai.ErrUnknownAction):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, errBaseUnknown):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "base_unknown"})
	case errors.Is(err, errChangedMeanwhile):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "conflict": "changed"})
	case errors.As(err, &serviceErr):
		writeErr(w, http.StatusBadGateway, err)
	default:
		a.fail(w, r, err)
	}
}

// ---- Translating in advance --------------------------------------------------------------------------------------

type pretranslateRequest struct {
	Path string `json:"path"`
	Only string `json:"only"` // all | changed
}

type untranslatedText struct {
	Field  string `json:"field"` // where the text is: "title", "fields.body", "fields.elements.2.title"
	Reason string `json:"reason"`
}

func (a *API) pretranslate(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in pretranslateRequest
	resourcePath, contentSite, ok := a.aiCall(w, r, &in, func() string { return in.Path }, ai.Translate)
	if !ok {
		return
	}
	if in.Only != "all" && in.Only != "changed" {
		writeErr(w, http.StatusBadRequest, errors.New(`"only" must be "all" or "changed"`))
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	if a.Drafts == nil || who.User == "" {
		writeErr(w, http.StatusNotImplemented, errNoDrafts)
		return
	}
	ctx := r.Context()
	job, err := a.planPretranslation(ctx, who, contentSite, resourcePath, in.Only == "changed")
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	untranslated := []untranslatedText{}
	if len(job.texts) > 0 {
		sources := make([]string, len(job.texts))
		for i, text := range job.texts {
			sources[i] = text.text
		}
		a.allowLong(w, ai.Parts(sources))
		use := ai.Use{User: who.User, Function: ai.Translate, Site: contentSite.Name, Path: resourcePath}
		translated, missing, err := a.AI.TranslateTexts(ctx, use, job.from, job.to, sources)
		if err != nil {
			a.failAI(w, r, err)
			return
		}
		for i, text := range job.texts {
			job.root = setIn(job.root, text.at, translated[i]).(yaml.MapSlice)
		}
		for _, m := range missing {
			at := job.texts[m.Index].at
			untranslated = append(untranslated, untranslatedText{Field: fieldName(at), Reason: m.Reason})
		}
	}
	version, drafted, text, err := a.storePretranslation(ctx, who, resourcePath, job)
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "pretranslated", "path", resourcePath, "only", in.Only, "texts", len(job.texts),
		"untranslated", len(untranslated), "user", who.User)
	answer := savedModel(contentSite, resourcePath, version, text)
	answer["draft"], answer["untranslated"] = drafted, untranslated
	answer["translated"] = len(job.texts) - len(untranslated)
	writeJSON(w, http.StatusOK, answer)
}

// pretranslation is a translation in the making: what it is to become, and the texts of the original that still go to
// the AI service, each with the place in it where its translation goes.
type pretranslation struct {
	version  string        // of what the editor edits (the draft, or the page), when the texts were taken
	root     yaml.MapSlice // the translation as it will be (ordered, see parseOrdered)
	from, to string        // the languages
	elements map[string]schema.TypeDef
	texts    []pageText
}

// pageText is a text in a page: where it is (keys of mappings and indexes of lists), and what it says.
type pageText struct {
	at   []any
	text string
}

// planPretranslation takes the texts of the original of the translation at resourcePath that are to be translated:
// all of them, or (changed) those that changed since the translation followed the original. The translation is what
// the user edits: the draft, or the page.
func (a *API) planPretranslation(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, resourcePath string, changed bool,
) (*pretranslation, error) {
	a.modelMu.Lock()
	target, err := a.openTarget(ctx, who, resourcePath, true)
	a.modelMu.Unlock()
	if err != nil {
		return nil, err
	}
	pageModel, err := model.Parse(resourcePath, []byte(target.text))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", linkcheck.ErrInvalidModel, err)
	}
	contentPath, _ := contentSite.PublicPath(resourcePath)
	index, err := a.translationsOf(ctx, contentSite)
	if err != nil {
		return nil, err
	}
	originalPath := index.Original(contentPath)
	originalFile := index.File(originalPath)
	if originalPath == contentPath || originalFile == "" {
		return nil, errNoTranslation
	}
	loaded, err := a.Guarded.Get(ctx, originalFile)
	if err != nil {
		return nil, err
	}
	originalModel, err := model.Parse(originalFile, loaded.Data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", linkcheck.ErrInvalidModel, err)
	}
	if originalModel.Type != pageModel.Type {
		return nil, errOtherType
	}
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	reg := setup.Registry
	sharing := reg.Shared(pageModel.Type)
	original, _ := orderedRoot(string(loaded.Data))
	root, err := orderedRoot(target.text)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", linkcheck.ErrInvalidModel, err)
	}
	var before yaml.MapSlice
	if changed {
		followed, _ := pageModel.Meta[translation.BaseField].(string)
		if followed != "" {
			before = a.originalThen(ctx, originalFile, followed, sharing)
		}
		if before == nil {
			return nil, errBaseUnknown
		}
	}
	job := &pretranslation{
		version: target.version, root: root, elements: reg.Elements(),
		from: contentSite.LanguageOf(originalPath), to: contentSite.LanguageOf(contentPath),
	}
	for _, part := range translatedUnits(reg, pageModel.Type, original, before) {
		job.take(part, original, before)
	}
	job.root = setIn(job.root, []any{"meta", translation.BaseField},
		translation.Base(originalModel, sharing)).(yaml.MapSlice)
	return job, nil
}

// storePretranslation writes the translation into the user's draft, unless the draft (or the page) changed since its
// texts were taken. It returns the version of the draft, whether there is one (a translation that is the page is
// none) and its text.
func (a *API) storePretranslation(
	ctx context.Context, who *authz.Principal, resourcePath string, job *pretranslation,
) (string, bool, string, error) {
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	target, err := a.openTarget(ctx, who, resourcePath, true)
	if err != nil {
		return "", false, "", err
	}
	if target.version != job.version {
		return "", false, "", errChangedMeanwhile
	}
	text, err := keepFormatting(target.text, job.root)
	if err != nil {
		out, err := marshalYAML(job.root)
		if err != nil {
			return "", false, "", err
		}
		text = string(out)
	}
	version, drafted, err := a.store(ctx, resourcePath, target, text, true)
	return version, drafted, text, err
}

// unit is a value of a page that a translation has of its own: the title, a field, a meta field. field is its
// definition (none, of no type, for a field outside the definition of the type); entries, for a list of entries, what
// the translation has of its own in them (see schema.Entries).
type unit struct {
	at      []any
	field   schema.FieldDef
	entries *schema.Entries
}

// translatedUnits are the values of a page of a type that a translation has of its own: the title, the fields and
// meta fields that are not the same in every language (see schema.FieldDef.Translated), and the fields outside the
// definition that one of the versions of the original has (they are the translation's own as well).
func translatedUnits(reg *schema.Registry, typeName string, originals ...yaml.MapSlice) []unit {
	units := []unit{{at: []any{"title"}, field: schema.FieldDef{Type: "text"}}}
	sharing := reg.Shared(typeName)
	for _, f := range reg.Meta(typeName) {
		if !slices.Contains(sharing.Meta, f.Name) && f.Name != translation.Field && f.Name != translation.BaseField {
			units = append(units, unit{at: []any{"meta", f.Name}, field: f})
		}
	}
	def, _ := reg.Type(typeName)
	known := map[string]bool{}
	for _, field := range def.Fields {
		known[field.Name] = true
		if slices.Contains(sharing.Fields, field.Name) {
			continue
		}
		part := unit{at: []any{"fields", field.Name}, field: field}
		if entries, isList := sharing.Lists[field.Name]; isList {
			part.entries = &entries
		}
		units = append(units, part)
	}
	for _, original := range originals {
		fields, _ := lookup(original, []any{"fields"})
		items, _ := fields.(yaml.MapSlice)
		for _, item := range items {
			if name, _ := item.Key.(string); name != "" && !known[name] {
				known[name] = true
				units = append(units, unit{at: []any{"fields", name}})
			}
		}
	}
	return units
}

// take plans what becomes of a unit of the translation. Without before, it becomes the unit of the original, its texts
// to be translated. With before (the original as the translation followed it), only a unit that changed since: when
// neither the original nor the translation changed its structure (the elements, the settings of the elements, the
// number of tags), only the texts that changed are translated anew; otherwise the whole unit is. Of a list of entries
// a translation has the ids and the texts only (see textsOfEntries).
func (job *pretranslation) take(part unit, original, before yaml.MapSlice) {
	texts := func(value any) any {
		if part.entries == nil {
			return value
		}
		return textsOfEntries(value, *part.entries)
	}
	current, has := lookup(original, part.at)
	current = texts(current)
	if before != nil {
		old, had := lookup(before, part.at)
		old = texts(old)
		if had == has && reflect.DeepEqual(old, current) {
			return
		}
		own, hasOwn := lookup(job.root, part.at)
		if has && had && hasOwn && job.sameShape(old, own, part.field) && job.sameShape(old, current, part.field) {
			oldTexts := textsIn(old, part.field, job.elements)
			for i, text := range textsIn(current, part.field, job.elements) {
				if text.text != oldTexts[i].text {
					job.texts = append(job.texts, pageText{at: join(part.at, text.at), text: text.text})
				}
			}
			return
		}
	}
	if !has {
		job.root = removeIn(job.root, part.at)
		return
	}
	value := deepCopy(current)
	job.root = setIn(job.root, part.at, value).(yaml.MapSlice)
	for _, text := range textsIn(value, part.field, job.elements) {
		job.texts = append(job.texts, pageText{at: join(part.at, text.at), text: text.text})
	}
}

// sameShape says whether two values of a field differ in their texts at most.
func (job *pretranslation) sameShape(one, other any, field schema.FieldDef) bool {
	blank := func(value any) any {
		holder := yaml.MapSlice{{Key: "v", Value: deepCopy(value)}}
		for _, text := range textsIn(value, field, job.elements) {
			holder = setIn(holder, join([]any{"v"}, text.at), "").(yaml.MapSlice)
		}
		return holder[0].Value
	}
	return reflect.DeepEqual(blank(one), blank(other))
}

// textsIn are the texts in a value of a field that a translation translates: a text of type text, textarea or blocks
// (or of a field outside the definition), each tag, each note on a date (date-notes, in the order they are written),
// and the texts of content elements, of the entries of a list and of an object by the definitions of their fields (see
// schema.FieldDef.Translated), those inside columns and in the lists of the entries among them. Empty texts are none.
func textsIn(value any, field schema.FieldDef, elements map[string]schema.TypeDef) []pageText {
	walker := &textWalker{elements: elements}
	walker.value(value, field, nil)
	return walker.out
}

// textWalker collects the texts of textsIn.
type textWalker struct {
	elements map[string]schema.TypeDef
	out      []pageText
}

func (tw *textWalker) value(value any, field schema.FieldDef, at []any) {
	text := schema.FieldDef{Type: "text"}
	switch field.Type {
	case "text", "textarea", "blocks", "":
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			tw.out = append(tw.out, pageText{at: at, text: text})
		}
	case "tags":
		list, _ := value.([]any)
		for i, tag := range list {
			tw.value(tag, text, join(at, []any{i}))
		}
	case "date-notes":
		notes, _ := value.(yaml.MapSlice)
		for _, note := range notes {
			if day, ok := note.Key.(string); ok {
				tw.value(note.Value, text, join(at, []any{day}))
			}
		}
	case "elements":
		list, _ := value.([]any)
		for i, item := range list {
			tw.element(item, join(at, []any{i}))
		}
	case "list":
		list, _ := value.([]any)
		for i, item := range list {
			for _, entryField := range field.Fields {
				if value, ok := lookup(item, []any{entryField.Name}); ok && entryField.Translated() {
					tw.value(value, entryField, join(at, []any{i, entryField.Name}))
				}
			}
		}
	case "object":
		for _, inner := range field.Fields {
			if value, ok := lookup(value, []any{inner.Name}); ok && inner.Translated() {
				tw.value(value, inner, join(at, []any{inner.Name}))
			}
		}
	}
}

// element collects the texts of a content element: those of its fields, and those of the elements in its columns.
func (tw *textWalker) element(item any, at []any) {
	typeName, _ := lookup(item, []any{"type"})
	name, _ := typeName.(string)
	def := tw.elements[name]
	for _, f := range def.Fields {
		if value, ok := lookup(item, []any{f.Name}); ok && f.Translated() {
			tw.value(value, f, join(at, []any{f.Name}))
		}
	}
	if !def.Container {
		return
	}
	columns, _ := lookup(item, []any{"columns"})
	list, _ := columns.([]any)
	for j := range list {
		if value, ok := lookup(list[j], []any{"elements"}); ok {
			tw.value(value, schema.FieldDef{Type: "elements"}, join(at, []any{"columns", j, "elements"}))
		}
	}
}

// orderedRoot reads a page into the ordered representation (see parseOrdered).
func orderedRoot(text string) (yaml.MapSlice, error) {
	value, err := parseOrdered(text)
	if err != nil {
		return nil, err
	}
	root, ok := value.(yaml.MapSlice)
	if !ok {
		return nil, errors.New("the page is no mapping")
	}
	return root, nil
}

// fieldName names where a text is for a person: "fields.elements.2.title".
func fieldName(at []any) string {
	parts := make([]string, len(at))
	for i, step := range at {
		parts[i] = fmt.Sprint(step)
	}
	return strings.Join(parts, ".")
}

func join(a, b []any) []any { return append(slices.Clone(a), b...) }

// lookup is the value under at in an ordered value: keys of mappings, indexes of lists.
func lookup(value any, at []any) (any, bool) {
	for _, step := range at {
		switch node := value.(type) {
		case yaml.MapSlice:
			key, _ := step.(string)
			i := slices.IndexFunc(node, func(item yaml.MapItem) bool { return item.Key == key })
			if i < 0 {
				return nil, false
			}
			value = node[i].Value
		case []any:
			i, ok := step.(int)
			if !ok || i < 0 || i >= len(node) {
				return nil, false
			}
			value = node[i]
		default:
			return nil, false
		}
	}
	return value, true
}

// setIn returns value with entry under at; a mapping on the way that is missing is added (at the end of its own).
func setIn(value any, at []any, entry any) any {
	if len(at) == 0 {
		return entry
	}
	switch node := value.(type) {
	case yaml.MapSlice:
		key, _ := at[0].(string)
		if i := slices.IndexFunc(node, func(item yaml.MapItem) bool { return item.Key == key }); i >= 0 {
			node[i].Value = setIn(node[i].Value, at[1:], entry)
			return node
		}
		return append(node, yaml.MapItem{Key: key, Value: setIn(nil, at[1:], entry)})
	case []any:
		if i, ok := at[0].(int); ok && i >= 0 && i < len(node) {
			node[i] = setIn(node[i], at[1:], entry)
		}
		return node
	case nil:
		if key, ok := at[0].(string); ok {
			return yaml.MapSlice{{Key: key, Value: setIn(nil, at[1:], entry)}}
		}
	}
	return value
}

// removeIn returns root without the entry under at.
func removeIn(root yaml.MapSlice, at []any) yaml.MapSlice {
	parent, ok := lookup(root, at[:len(at)-1])
	items, isMap := parent.(yaml.MapSlice)
	if !ok || !isMap {
		return root
	}
	key := at[len(at)-1]
	items = slices.DeleteFunc(slices.Clone(items), func(item yaml.MapItem) bool { return item.Key == key })
	if len(at) == 1 {
		return items
	}
	return setIn(root, at[:len(at)-1], items).(yaml.MapSlice)
}

// deepCopy copies the mappings and lists of an ordered value.
func deepCopy(value any) any {
	switch node := value.(type) {
	case yaml.MapSlice:
		out := make(yaml.MapSlice, len(node))
		for i, item := range node {
			out[i] = yaml.MapItem{Key: item.Key, Value: deepCopy(item.Value)}
		}
		return out
	case []any:
		out := make([]any, len(node))
		for i, item := range node {
			out[i] = deepCopy(item)
		}
		return out
	}
	return value
}

// ---- Translating one text ----------------------------------------------------------------------------------------

type aiTranslateRequest struct {
	Path string `json:"path"` // the page the text is for (it need not exist yet)
	Text string `json:"text"`
	Lang string `json:"lang"` // the language the text is written in
}

var (
	errNoLanguage   = errors.New(`"lang" must be the code of the language the text is written in`)
	errSameLanguage = errors.New("the text is in the language of the page already")
)

// aiTranslate translates one text into the language of the page at the path. The text comes from the form, which shows
// it (the description of an image as the original or the media have it), so nothing is read here that the editor does
// not see.
func (a *API) aiTranslate(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in aiTranslateRequest
	resourcePath, contentSite, ok := a.aiCall(w, r, &in, func() string { return in.Path }, ai.Translate)
	if !ok {
		return
	}
	contentPath, _ := contentSite.PublicPath(resourcePath)
	target := contentSite.LanguageOf(contentPath)
	texts := []string{strings.TrimSpace(in.Text)}
	switch {
	case len(in.Text) > maxWriteText:
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("the text is too long"))
		return
	case texts[0] == "":
		a.failAI(w, r, ai.ErrNothingToWrite)
		return
	case !languageCodeShape.MatchString(in.Lang):
		writeErr(w, http.StatusBadRequest, errNoLanguage)
		return
	case in.Lang == target:
		writeErr(w, http.StatusBadRequest, errSameLanguage)
		return
	}
	a.allowLong(w, ai.Parts(texts))
	translated, missing, err := a.AI.TranslateTexts(r.Context(),
		ai.Use{User: who.User, Function: ai.Translate, Site: contentSite.Name, Path: resourcePath},
		in.Lang, target, texts)
	if err == nil && len(missing) > 0 {
		err = &ai.ServiceError{Err: errors.New(missing[0].Reason)}
	}
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": translated[0]})
}

// ---- Writing and revising ----------------------------------------------------------------------------------------

type aiWriteRequest struct {
	Path         string `json:"path"` // the page the text is for (it need not exist yet)
	Action       string `json:"action"`
	Field        string `json:"field"` // line | plain | markdown
	Text         string `json:"text"`
	Page         string `json:"page"`
	Instructions string `json:"instructions"`
}

// maxWriteText is the longest text the form sends to be written or revised (characters).
const maxWriteText = 100_000

func (a *API) aiWrite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in aiWriteRequest
	resourcePath, contentSite, ok := a.aiCall(w, r, &in, func() string { return in.Path }, ai.Write)
	if !ok {
		return
	}
	if len(in.Text)+len(in.Page)+len(in.Instructions) > maxWriteText {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("the text is too long"))
		return
	}
	contentPath, _ := contentSite.PublicPath(resourcePath)
	a.allowLong(w, 1)
	text, err := a.AI.WriteText(r.Context(),
		ai.Use{User: who.User, Function: ai.Write, Site: contentSite.Name, Path: resourcePath},
		ai.WriteRequest{
			Action: in.Action, Field: in.Field, Lang: contentSite.LanguageOf(contentPath),
			Text: in.Text, Page: in.Page, Instructions: in.Instructions,
		})
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// ---- The fields of the channels ----------------------------------------------------------------------------------

type aiSuggestRequest struct {
	Path    string `json:"path"`    // the page
	Channel string `json:"channel"` // the plugin
	Field   string `json:"field"`
	Page    string `json:"page"` // the texts of the page as the form has them, its title first
}

var errNoSuggestion = errors.New("the channel suggests nothing for the field")

func (a *API) aiSuggest(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in aiSuggestRequest
	resourcePath, contentSite, ok := a.aiCall(w, r, &in, func() string { return in.Path }, ai.Channels)
	if !ok {
		return
	}
	if len(in.Page) > maxWriteText {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("the text is too long"))
		return
	}
	var field *plugin.Field
	var channelTitle string
	for _, channel := range a.channelsOf(contentSite) {
		if channel.plug.Name != in.Channel {
			continue
		}
		channelTitle = channel.manifest.Title
		for i, f := range channel.manifest.Channel.Fields {
			if f.Name == in.Field && f.Suggest != "" {
				field = &channel.manifest.Channel.Fields[i]
			}
		}
	}
	if field == nil {
		writeErr(w, http.StatusNotFound, errNoSuggestion)
		return
	}
	options := field.Options
	if field.Type == plugin.FieldBoolean {
		options = []string{"true", "false"}
	} else if field.Type != plugin.FieldSelect {
		options = nil
	}
	contentPath, _ := contentSite.PublicPath(resourcePath)
	a.allowLong(w, 1)
	value, err := a.AI.SuggestValue(r.Context(),
		ai.Use{User: who.User, Function: ai.Channels, Site: contentSite.Name, Path: resourcePath},
		ai.SuggestRequest{
			Channel: channelTitle, Label: field.Label, Help: field.Help, Suggest: field.Suggest, Options: options,
			Lang: contentSite.LanguageOf(contentPath), Page: in.Page,
		})
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"value": value})
}

// ChannelWrite has the AI service write the text to enter for an entry of the sheet of a channel (see
// plugins.Host.Write): "" where the site does not use it for its channels. by is who made the release live, whose
// daily requests it counts against.
func (a *API) ChannelWrite(
	ctx context.Context, siteName, address, by, channel string, entry plugin.SheetEntry,
) (string, error) {
	contentSite := a.sites().Site(siteName)
	if !slices.Contains(a.aiFunctions(contentSite), ai.Channels) {
		return "", nil
	}
	use := ai.Use{User: by, Function: ai.Channels, Site: siteName, Path: address}
	if entry.Write == "" {
		return a.AI.ShortenText(ctx, use, entry.Value, entry.Max)
	}
	return a.AI.WriteSheetText(ctx, use, ai.SheetRequest{
		Action: ai.SheetWrite, Channel: channel, Label: entry.Label, Text: entry.Value, Instructions: entry.Write,
		Limit: entry.Max, Lang: contentSite.LanguageOf(address),
	})
}

type aiSheetRequest struct {
	Path         string `json:"path"`    // the page
	Channel      string `json:"channel"` // the plugin
	Entry        int    `json:"entry"`   // the index of the entry of the sheet
	Action       string `json:"action"`
	Instructions string `json:"instructions"`
}

var errNoSheetEntry = errors.New("the channel noted no such text on the page: open the sheet again")

func (a *API) aiSheet(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in aiSheetRequest
	resourcePath, contentSite, ok := a.aiCall(w, r, &in, func() string { return in.Path }, ai.Channels)
	if !ok {
		return
	}
	if !a.admits(who, resourcePath) {
		writeErr(w, http.StatusNotFound, errors.New("there is no page "+resourcePath))
		return
	}
	if len(in.Instructions) > maxDescribeInstructions {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("the instructions are too long"))
		return
	}
	var channel *channelPlugin
	for _, c := range a.channelsOf(contentSite) {
		if c.plug.Name == in.Channel {
			channel = &c
			break
		}
	}
	address, _ := contentSite.PublicPath(resourcePath)
	var note *plugin.Note
	if channel != nil && address != "" {
		var err error
		if note, err = channel.plug.NoteOn(r.Context(), contentSite.Name, address); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if note == nil || in.Entry < 0 || in.Entry >= len(note.Sheet) || note.Sheet[in.Entry].Kind == plugin.SheetFile {
		writeErr(w, http.StatusNotFound, errNoSheetEntry)
		return
	}
	entry := note.Sheet[in.Entry]
	req := ai.SheetRequest{
		Action: in.Action, Channel: channel.manifest.Title, Label: entry.Label, Text: entry.Revised,
		Instructions: in.Instructions, Limit: entry.Max, Lang: contentSite.LanguageOf(address),
	}
	switch {
	case in.Action == ai.SheetWrite && entry.Write == "":
		writeErr(w, http.StatusBadRequest, errors.New("the channel asks for no text of its own in the field"))
		return
	case in.Action == ai.SheetWrite:
		req.Text, req.Instructions = entry.Value, entry.Write
	case req.Text == "" && entry.Text != "":
		req.Text = entry.Text
	case req.Text == "":
		req.Text = entry.Value
	}
	a.allowLong(w, 1)
	text, err := a.AI.WriteSheetText(r.Context(),
		ai.Use{User: who.User, Function: ai.Channels, Site: contentSite.Name, Path: resourcePath}, req)
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text, "value": entry.Value})
}

// ---- Describing images -------------------------------------------------------------------------------------------

type aiDescribeRequest struct {
	Langs []string `json:"langs"` // default: the language of the site
	// Context: what the editor knows about the image (its caption, who made it); the name of the file goes with it
	Context string `json:"context"`
	// History: the descriptions suggested so far, each as the editor left it, with what the editor asked to be changed
	// in it (see ai.DescribeTurn)
	History []struct {
		Descriptions map[string]string `json:"descriptions"`
		Instructions string            `json:"instructions"`
	} `json:"history"`
}

// The conversation about the description of an image: how many changes the editor may ask for in a row, and how long
// each may be.
const (
	maxDescribeTurns        = 10
	maxDescribeInstructions = 2000
)

var errBadTurn = errors.New("every turn of the history needs descriptions and instructions (at most 2,000 characters)")

// previewSize is the longest side of an image as the AI service is shown it: enough to see what it shows, and quick to
// send and look at.
const previewSize = 1024

func (a *API) aiDescribe(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite, rel, full, ok := a.imageOf(w, r, true)
	if !ok {
		return
	}
	if !slices.Contains(a.aiFunctions(contentSite), ai.Describe) {
		writeErr(w, http.StatusForbidden, errNoAI)
		return
	}
	var in aiDescribeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	langs, err := describedLanguages(contentSite, in.Langs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(in.History) > maxDescribeTurns {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at most %d changes can be asked for in a row", maxDescribeTurns))
		return
	}
	turns := make([]ai.DescribeTurn, 0, len(in.History))
	for _, turn := range in.History {
		instructions := strings.TrimSpace(turn.Instructions)
		if instructions == "" || len([]rune(instructions)) > maxDescribeInstructions || len(turn.Descriptions) == 0 {
			writeErr(w, http.StatusBadRequest, errBadTurn)
			return
		}
		turns = append(turns, ai.DescribeTurn{Descriptions: turn.Descriptions, Instructions: instructions})
	}
	asked := ai.DescribeRequest{Langs: langs, Turns: turns}
	if isDrawing(rel) {
		asked.Drawing, err = a.drawingOf(r.Context(), full)
	} else {
		asked.Image, err = a.pictureOf(r.Context(), full)
	}
	if err != nil {
		a.failMedia(w, r, err)
		return
	}
	known := "the name of the file: " + path.Base(rel)
	if context := strings.TrimSpace(in.Context); context != "" {
		known += "; " + context
	}
	a.allowLong(w, 1)
	asked.Context = known
	descriptions, err := a.AI.DescribeImage(r.Context(),
		ai.Use{User: who.User, Function: ai.Describe, Site: contentSite.Name, Path: full}, asked)
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"descriptions": descriptions})
}

// pictureOf is a raster image as the AI service is shown it (see previewOf).
func (a *API) pictureOf(ctx context.Context, full string) (plugin.AIImage, error) {
	file, info, err := a.openInfo(ctx, full)
	if err != nil {
		return plugin.AIImage{}, err
	}
	defer file.Close()
	return previewOf(file, info, a.maxPixels())
}

// The code of an SVG as the AI service reads it: a drawing larger than maxDrawingFile is not read at all, and what
// is left of one after drawingOf shortened it is cut at maxDrawingText characters.
const (
	maxDrawingFile = 8 << 20
	maxDrawingText = 40000
	longValue      = 120 // an attribute longer than that is shortened to its start
	longValueKept  = 40
)

// longAttribute is an attribute of an element in SVG with a value of more than longValue characters: the coordinates
// of a path, the points of a polygon, an image embedded as a data: address.
var longAttribute = regexp.MustCompile(`"[^"]{` + strconv.Itoa(longValue) + `,}"|'[^']{` + strconv.Itoa(longValue) +
	`,}'`)

// isDrawing says whether the file at rel is an SVG.
func isDrawing(rel string) bool { return strings.EqualFold(path.Ext(rel), ".svg") }

// drawingOf is the code of the SVG at full as the AI service reads it, to describe it. A model reads what a drawing
// shows from its elements, their colors and texts, not from thousands of coordinates, which only cost tokens: long
// values are shortened to their start, and the whole is cut where it is still too long.
func (a *API) drawingOf(ctx context.Context, full string) (string, error) {
	file, err := resource.Open(ctx, a.Raw, full)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxDrawingFile+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxDrawingFile {
		return "", fmt.Errorf("%w: the SVG is larger than %s, too large to read", media.ErrUnsupported,
			media.FormatSize(maxDrawingFile))
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%w: the SVG is no text", media.ErrUnsupported)
	}
	code := longAttribute.ReplaceAllStringFunc(string(data), func(value string) string {
		inner := []rune(value[1 : len(value)-1])
		return value[:1] + string(inner[:min(len(inner), longValueKept)]) + "…" + value[len(value)-1:]
	})
	if runes := []rune(code); len(runes) > maxDrawingText {
		code = string(runes[:maxDrawingText]) + "\n… (the rest of the code is left out)"
	}
	return code, nil
}

// ---- The focal point of an image ---------------------------------------------------------------------------------

// aiFocus asks the AI service for the focal point of an image, once for each version of it: the answer is remembered
// and offered from then on (see focusSuggestions).
func (a *API) aiFocus(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite, _, full, ok := a.rasterImage(w, r)
	if !ok {
		return
	}
	if !slices.Contains(a.aiFunctions(contentSite), ai.Focus) {
		writeErr(w, http.StatusForbidden, errNoAI)
		return
	}
	var in struct {
		Lang string `json:"lang"` // the language of the UI, which the subject is named in
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || len(in.Lang) > 8 {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	file, info, err := a.openInfo(r.Context(), full)
	if err != nil {
		a.failMedia(w, r, err)
		return
	}
	version := file.Version
	answer := func(suggestion focusSuggestion) {
		writeJSON(w, http.StatusOK, map[string]any{"focus": suggestion.Focus.String(), "subject": suggestion.Subject})
	}
	if seen, ok := a.suggestions.get(byAI, full, version); ok {
		file.Close()
		answer(seen)
		return
	}
	picture, err := previewOf(file, info, a.maxPixels())
	file.Close()
	if err != nil {
		a.failMedia(w, r, err)
		return
	}
	a.allowLong(w, 1)
	found, err := a.AI.SuggestFocus(r.Context(),
		ai.Use{User: who.User, Function: ai.Focus, Site: contentSite.Name, Path: full},
		ai.FocusRequest{Image: picture, Lang: in.Lang})
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	suggestion := focusSuggestion{Focus: media.Focus{X: found.X, Y: found.Y}, By: byAI, Subject: found.Subject}
	a.suggestions.put(full, version, suggestion)
	answer(suggestion)
}

// failMedia answers a request about an image that cannot be read or made smaller.
func (a *API) failMedia(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, media.ErrUnsupported) {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	a.fail(w, r, err)
}

// describedLanguages are the languages a description is asked for in: those of the site (any for the library, which
// every site uses), the default language of the site when the request names none.
func describedLanguages(contentSite *site.Site, langs []string) ([]string, error) {
	if len(langs) == 0 {
		return []string{contentSite.Language()}, nil
	}
	for _, lang := range langs {
		known := lang == contentSite.Language() || slices.Contains(contentSite.Languages, lang)
		if !contentSite.IsLibrary() && !known || len(lang) > 8 {
			return nil, fmt.Errorf("the site has no language %q", lang)
		}
	}
	return langs, nil
}

// previewOf is the image in file as the AI service is shown it: a JPEG no larger than previewSize on either side.
func previewOf(file io.ReadSeeker, info media.Info, maxPixels int64) (plugin.AIImage, error) {
	scale := math.Min(1, float64(previewSize)/float64(max(info.Width, info.Height)))
	edit := media.Edit{
		Crop:   image.Rect(0, 0, info.Width, info.Height),
		Width:  max(1, int(math.Round(float64(info.Width)*scale))),
		Height: max(1, int(math.Round(float64(info.Height)*scale))),
		Format: "jpeg",
	}
	data, _, err := media.ApplyEdit(file, edit, maxPixels)
	if err != nil {
		return plugin.AIImage{}, err
	}
	return plugin.AIImage{MIME: "image/jpeg", Data: data}, nil
}
