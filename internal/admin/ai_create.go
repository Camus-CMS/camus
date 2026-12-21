package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/ai/help"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/plugin"
)

// The help assistant makes a page of a site that asks for it (ai: [create]) when the editor tells it to (see package
// ai/help, Instruction): POST /_camus/api/ai/help answers such a message, instead of with the lines of an answer, with
//
//	{"sources": []}, {"proposal": {"type", "type_title", "folder", "title", "fields": [{"name", "label", "value",
//	"text"}], "path", "address", "dir", "open", "menu": {"path", "under", "target", "label"}, "exists",
//	"refused"}}, {"done": true}
//
// or, where the model cannot tell what the page is to be, with its question as the answer ({"delta", "asks": true}),
// which the UI marks: the editor's answer comes back with "asked", and goes to the model as well. The proposal is the
// page as the model proposed it, checked against the type of the site it names: the fields of that type it may fill
// (help.Kinds), each value of the kind of its field; the file it goes in, where the pages of its type lie (the index
// page of a folder of its own where theirs are); and the entry of the menu it gets, where the menu names the pages of
// its type one by one. The UI shows it, and creates the page the way a new page is always created (PUT
// /_camus/api/models with "create"), with the rights of the editor; nothing is written before. The UI sends the
// proposal back with the editor's next message ("proposal"): the model changes it as they say. A message that only
// agrees to it ("Ja", help.Consent) is answered with {"create": true}, without the model: the UI creates the page as
// with the button.

// pageProposal is a page the help assistant proposes.
type pageProposal struct {
	Type   string          `json:"type"`
	Folder string          `json:"folder"` // the address of the folder it goes in ("/programm")
	Title  string          `json:"title"`
	Fields []proposedField `json:"fields"` // in the order of its type

	// what the server made of it, for the UI
	TypeTitle string `json:"type_title,omitempty"`
	Path      string `json:"path,omitempty"`    // the file of the page
	Address   string `json:"address,omitempty"` // its address on the site
	// Dir is the folder of the page, which a field with the default "here" names: its own where it is the index page.
	Dir  string        `json:"dir,omitempty"`
	Open []string      `json:"open,omitempty"` // the labels of the fields it leaves to the editor
	Menu *proposedMenu `json:"menu,omitempty"` // the entry of the menu it gets; nil for none
	// Exists: there is a page at its address already (Path is that one); Refused: why the editor may not create it.
	Exists  bool   `json:"exists,omitempty"`
	Refused string `json:"refused,omitempty"`
}

// proposedField is the value of a field of a proposed page.
type proposedField struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Value any    `json:"value"`
	Text  string `json:"text,omitempty"` // a choice as the UI shows it
}

// proposedMenu is the entry of the menu a proposed page gets: in the file Path, below the entry that leads to Target
// (or, without one, is labeled Under), or at the top of the menu where both are "".
type proposedMenu struct {
	Path   string `json:"path"`
	Under  string `json:"under,omitempty"`
	Target string `json:"target,omitempty"`
	Label  string `json:"label"`
}

// What a request for a page gets of the pages of the site, for the manner of their texts: so many, and about so many
// characters together.
const proposalPages, proposalPagesBudget = 3, 4000

// Limits of what a proposed page holds.
const (
	maxProposedTitle = 200
	maxProposedLine  = 300   // a field "text"
	maxProposedText  = 20000 // any other text
	maxProposedTags  = 20
)

// asked is the proposal as the model is told it again.
func (p *pageProposal) asked() *help.Proposal {
	out := &help.Proposal{
		Create: true, Type: p.Type, Folder: p.Folder, Title: p.Title, Fields: map[string]any{},
	}
	for _, field := range p.Fields {
		out.Fields[field.Name] = field.Value
	}
	return out
}

// proposePage answers a message that may tell the help assistant to make a page (see help.Instruction), or answers the
// page it proposed or its question about it: with the page it proposes, its question, or, where the message only
// agrees to the proposed page, "create". false: the model found no page to make in it, and it is answered as a
// question.
func (a *API) proposePage(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, contentSite *site.Site, in helpRequest,
	question help.Question,
) bool {
	if in.Proposal != nil && !in.Proposal.Exists && in.Proposal.Refused == "" && help.Consent(question.Text) {
		writeLines(w, map[string]bool{"create": true}) // the UI creates it, as with the button
		return true
	}
	ctx := r.Context()
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		a.fail(w, r, err)
		return true
	}
	known, err := a.knowledgeOf(ctx, contentSite, question.Lang)
	if err != nil {
		a.fail(w, r, err)
		return true
	}
	reg := setup.Registry
	question.Site = &help.Site{
		Map: known.Map, Pages: known.Pages.Search(help.Query(question), proposalPages, proposalPagesBudget),
	}
	draft := help.Draft{
		Question: question, Types: pageTypes(reg, known, question.Lang),
		Language: contentSite.Language(),
	}
	if in.Proposal != nil {
		draft.Pending = in.Proposal.asked()
	}
	draft.Asked = in.Asked
	a.allowLong(w, 2) // and the answer to a question, where it is none
	use := ai.Use{User: who.User, Function: ai.Create, Site: contentSite.Name, Path: in.Where.Path}
	resp, err := a.AI.Complete(ctx, use, plugin.AIRequest{Messages: help.DraftMessages(draft), JSON: true})
	if err != nil {
		a.failAI(w, r, err)
		return true
	}
	proposed, err := help.ParseProposal(resp.Text)
	if err != nil {
		a.failAI(w, r, err)
		return true
	}
	var answer any
	switch {
	case proposed.Create:
		page, ask, err := a.checkProposal(ctx, who, contentSite, reg, known, proposed, in.Lang, question.Lang)
		if err != nil {
			a.fail(w, r, err)
			return true
		}
		answer = map[string]any{"proposal": page}
		if page == nil {
			answer = asking(ask)
		}
	case proposed.Ask != "":
		answer = asking(proposed.Ask)
	default:
		return false
	}
	writeLines(w, map[string]any{"sources": []help.Section{}}, answer)
	return true
}

// asking is the answer that asks the editor about the page they want: the UI sends their answer back with "asked".
func asking(question string) map[string]any { return map[string]any{"delta": question, "asks": true} }

// writeLines answers with these lines of the help assistant, and the line that says it is done.
func writeLines(w http.ResponseWriter, lines ...any) {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	encoder := json.NewEncoder(w)
	for _, line := range append(lines, map[string]bool{"done": true}) {
		if err := encoder.Encode(line); err != nil {
			return
		}
	}
}

// pageTypes are the types of page of a site as the model is told them, with the fields it may fill.
func pageTypes(reg *schema.Registry, known *siteKnowledge, lang string) []help.PageType {
	var out []help.PageType
	for _, name := range reg.TypeNames() {
		def, _ := reg.Type(name)
		typ := help.PageType{
			Name: name, Title: reg.Translate(lang, def.Title),
			Description: reg.Translate(lang, def.Description), Where: known.Kinds[name].Where,
		}
		for _, field := range fillable(def) {
			pageField := help.PageField{
				Name: field.Name, Label: reg.Translate(lang, field.Label), Kind: field.Type,
				Help: reg.Translate(lang, field.Help),
			}
			for _, option := range field.Options {
				choice := option
				if label := field.Labels[option]; label != "" {
					choice += " (" + reg.Translate(lang, label) + ")"
				}
				pageField.Choices = append(pageField.Choices, choice)
			}
			typ.Fields = append(typ.Fields, pageField)
		}
		out = append(out, typ)
	}
	return out
}

// fillable are the fields of a type the model may fill: those of a kind it can write (help.Kinds), less those that
// belong to an image of the page ("image_alt" to "image"), which a new page has none of.
func fillable(def schema.TypeDef) []schema.FieldDef {
	var images []string
	for _, field := range def.Fields {
		if field.Type == "image" {
			images = append(images, field.Name+"_")
		}
	}
	var out []schema.FieldDef
	for _, field := range def.Fields {
		if _, ok := help.Kinds()[field.Type]; !ok ||
			slices.ContainsFunc(images, func(prefix string) bool { return strings.HasPrefix(field.Name, prefix) }) {
			continue
		}
		out = append(out, field)
	}
	return out
}

// typeAsked finds the type the model named: by its name, or by its title as the UI shows it in one of the languages.
func typeAsked(reg *schema.Registry, asked string, langs ...string) (string, schema.TypeDef, bool) {
	asked = strings.TrimSpace(asked)
	if def, ok := reg.Type(strings.ToLower(asked)); ok {
		return strings.ToLower(asked), def, true
	}
	for _, name := range reg.TypeNames() {
		def, _ := reg.Type(name)
		for _, lang := range langs {
			if strings.EqualFold(reg.Translate(lang, def.Title), asked) {
				return name, def, true
			}
		}
	}
	return "", schema.TypeDef{}, false
}

// whichType asks the editor which type of page it is to be, in the language of their message.
var whichType = map[string]string{
	"de": "Welche Art von Seite soll es werden? Die Site hat: %s.",
	"en": "Which type of page should it be? The site has: %s.",
}

// askType is the question which type of page it is to be, with the types of the site, in lang.
func askType(reg *schema.Registry, lang string) string {
	var titles []string
	for _, name := range reg.TypeNames() {
		def, _ := reg.Type(name)
		titles = append(titles, reg.Translate(lang, def.Title))
	}
	ask := whichType[lang]
	if ask == "" {
		ask = whichType["en"]
	}
	return fmt.Sprintf(ask, strings.Join(titles, ", "))
}

// checkProposal checks the page the model proposed (see pageProposal), and finds where it goes; nil and the question
// to the editor where it names no type of the site, or no title that makes a name. Labels are in uiLang.
func (a *API) checkProposal(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, reg *schema.Registry, known *siteKnowledge,
	proposed *help.Proposal, uiLang, lang string,
) (*pageProposal, string, error) {
	name, def, ok := typeAsked(reg, proposed.Type, lang, uiLang, "en")
	title := oneLine(proposed.Title, maxProposedTitle)
	slug := pageSlug(title)
	if !ok || slug == "" {
		return nil, askType(reg, lang), nil
	}
	kind := known.Kinds[name]
	page := &pageProposal{
		Type: name, TypeTitle: reg.Translate(uiLang, def.Title), Title: title,
		Fields: []proposedField{},
	}
	page.place(contentSite, known, kind, proposed.Folder, slug)
	for _, candidate := range contentSite.Candidates(page.Address) {
		_, err := resource.StatOf(ctx, a.Guarded, candidate)
		if err == nil {
			page.Exists, page.Path = true, candidate
			break
		}
		if !errors.Is(err, resource.ErrNotFound) {
			return nil, "", err
		}
	}
	if err := a.mayWrite(ctx, who, page.Path); err != nil {
		page.Refused = err.Error()
	}
	page.fill(reg, def, proposed.Fields, uiLang)
	if kind.InMenu && known.MenuFile != "" && !page.Exists &&
		contentSite.LanguageOf(page.Folder) == contentSite.Language() {
		page.Menu = &proposedMenu{Path: known.MenuFile, Label: title}
		if kind.Under != nil {
			page.Menu.Under, page.Menu.Target = kind.Under.label, kind.Under.target
		}
	}
	return page, "", nil
}

// place puts the page in the folder the model named, where the site has it, else where the pages of its type lie (the
// root where they lie in more than one): in a file named slug, or the index page of a folder of that name where those
// pages are.
func (p *pageProposal) place(contentSite *site.Site, known *siteKnowledge, kind kindKnowledge, asked, slug string) {
	folder := "/" + strings.Trim(path.Clean("/"+strings.TrimSpace(asked)), "/")
	// the model may name the folder of its own of a page that is the index page of one
	if kind.Folders && path.Base(folder) == slug {
		folder = path.Dir(folder)
	}
	if !known.Folders[folder] {
		folder = "/"
		if len(kind.Parents) == 1 {
			folder = kind.Parents[0]
		}
	}
	p.Folder, p.Address = folder, path.Join(folder, slug)
	p.Dir, p.Path = folder, path.Join(contentSite.Root, p.Address+".yaml")
	if kind.Folders {
		p.Dir, p.Path = p.Address, path.Join(contentSite.Root, p.Address, "index.yaml")
	}
}

// fill takes the values the model gave the fields of the type it may fill, as they take them, and names the fields it
// leaves to the editor (those without a value or a default).
func (p *pageProposal) fill(reg *schema.Registry, def schema.TypeDef, values map[string]any, lang string) {
	given := map[string]bool{}
	for _, field := range fillable(def) {
		value, text, ok := fieldValue(reg, lang, field, values[field.Name])
		if !ok {
			continue
		}
		given[field.Name] = true
		p.Fields = append(p.Fields, proposedField{
			Name: field.Name, Label: reg.Translate(lang, field.Label),
			Value: value, Text: text,
		})
	}
	for _, field := range def.Fields {
		if !given[field.Name] && field.Default == nil && field.Type != "focus" && field.Type != "ratio" &&
			field.Type != "repeat" { // most events do not recur
			label := field.Label
			if label == "" {
				label = field.Name
			}
			p.Open = append(p.Open, reg.Translate(lang, label))
		}
	}
}

// fieldValue is the value the model gave a field as the field takes it, and a choice as the UI shows it; false where
// it gave none, or none the field takes.
func fieldValue(reg *schema.Registry, lang string, field schema.FieldDef, raw any) (any, string, bool) {
	text, _ := raw.(string)
	text = strings.TrimSpace(text)
	switch field.Type {
	case "text":
		text = oneLine(text, maxProposedLine)
		return text, "", text != ""
	case "textarea", "blocks":
		text = clipRunes(text, maxProposedText)
		return text, "", text != ""
	case "select":
		if field.Multiple {
			return choicesValue(reg, lang, field, raw)
		}
		return choiceValue(reg, lang, field, text)
	case "email", "phone", "color", "time":
		text = oneLine(text, maxProposedLine)
		return text, "", text != "" && field.CheckValue(text) == nil
	case "tags":
		words := tagsValue(raw)
		return words, "", len(words) > 0
	case "date", "datetime":
		value, ok := timeValue(field.Type, text)
		return value, "", ok
	case "number", "range":
		value, ok := numberValue(field, raw)
		return value, "", ok
	case "boolean":
		yes, ok := raw.(bool)
		return yes, "", ok
	case "url":
		for _, scheme := range []string{"https://", "http://", "mailto:", "tel:", "ref:/"} {
			if strings.HasPrefix(text, scheme) && !strings.ContainsAny(text, " \t\n") && len(text) > len(scheme) {
				return text, "", true
			}
		}
	}
	return nil, "", false
}

// choiceValue is the option of a select the model named, by its value or its label, and its label as the UI shows it.
func choiceValue(reg *schema.Registry, lang string, field schema.FieldDef, text string) (any, string, bool) {
	for _, option := range field.Options {
		label := field.Labels[option]
		switch {
		case label == "" && strings.EqualFold(option, text):
			return option, "", true
		case label != "" && (strings.EqualFold(option, text) || strings.EqualFold(label, text) ||
			strings.EqualFold(reg.Translate(lang, label), text)):
			return option, reg.Translate(lang, label), true
		}
	}
	return nil, "", false
}

// choicesValue are the options of a choice of several the model named, by their values or their labels, as a list in
// the order of the options, and their labels as the UI shows them.
func choicesValue(reg *schema.Registry, lang string, field schema.FieldDef, raw any) (any, string, bool) {
	named := map[string]string{}
	for _, word := range tagsValue(raw) {
		if chosen, label, ok := choiceValue(reg, lang, field, word); ok {
			option, _ := chosen.(string)
			named[option] = cmp.Or(label, option)
		}
	}
	var options []any
	var labels []string
	for _, option := range field.Options {
		if label, ok := named[option]; ok {
			options, labels = append(options, option), append(labels, label)
		}
	}
	return options, strings.Join(labels, ", "), len(options) > 0
}

// tagsValue are the words of a field "tags": a list, or a text of them separated by commas.
func tagsValue(raw any) []string {
	var list []string
	switch raw := raw.(type) {
	case string:
		list = strings.Split(raw, ",")
	case []any:
		for _, item := range raw {
			if word, ok := item.(string); ok {
				list = append(list, word)
			}
		}
	}
	var words []string
	for _, word := range list {
		if word = oneLine(word, 60); word != "" && !slices.Contains(words, word) && len(words) < maxProposedTags {
			words = append(words, word)
		}
	}
	return words
}

// timeValue is a date (kind "date") or a date with a time ("datetime", or a date alone: all day) as the pages write
// them.
func timeValue(kind, text string) (string, bool) {
	if kind == "date" {
		day, err := time.Parse(time.DateOnly, text[:min(len(text), len(time.DateOnly))])
		return day.Format(time.DateOnly), err == nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04", time.DateOnly} {
		if at, err := time.Parse(layout, text); err == nil && layout == time.DateOnly {
			return at.Format(time.DateOnly), true
		} else if err == nil {
			return at.Format("2006-01-02T15:04"), true
		}
	}
	return "", false
}

// numberValue is a number within the bounds of its field: a whole one as an integer.
func numberValue(field schema.FieldDef, raw any) (any, bool) {
	number, ok := raw.(float64)
	if !ok || field.CheckValue(number) != nil { // its bounds, and the steps of a range
		return nil, false
	}
	if number == math.Trunc(number) && math.Abs(number) < 1<<53 {
		return int64(number), true
	}
	return number, true
}

// oneLine is a text in one line, its spaces collapsed, of at most n characters.
func oneLine(text string, n int) string {
	return clipRunes(strings.Join(strings.Fields(text), " "), n)
}

// clipRunes cuts a text to at most n characters.
func clipRunes(text string, n int) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return text
}

// slugLetters are what pageSlug writes for letters a name cannot have.
var slugLetters = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// pageSlug is the name of a page made from its title, as the UI makes it: in lower case, umlauts written out, every
// other sign a hyphen; "" for a title of signs alone.
func pageSlug(title string) string {
	var out strings.Builder
	hyphen := false
	for _, r := range slugLetters.Replace(strings.ToLower(title)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
			hyphen = false
		case !hyphen && out.Len() > 0:
			out.WriteByte('-')
			hyphen = true
		}
	}
	slug := strings.TrimSuffix(out.String(), "-")
	if len(slug) > 60 {
		slug = strings.TrimSuffix(slug[:60], "-")
	}
	if slug == "index" {
		return ""
	}
	return slug
}
