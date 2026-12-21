package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/ai/help"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// What the help assistant knows of a site that asks for it (ai: [help], see ai_help.go): how the site is laid out, in
// words (the types of pages its theme and extensions bring, its folders and pages, its menu), and an index of its pages
// and its settings, to find those that fit a question. Both are made from the working tree, which every editor may
// read; the drafts belong to whoever writes them and stay out. They are made again when a file of the site changes, or
// the definitions of its theme and extensions do.

// siteKnowledge is what the help assistant knows of a site, in a language.
type siteKnowledge struct {
	Map string
	// Outline is the map without the folders and pages of the site, for an assistant whose tools list and read them
	// (ai.Tools): its model reads the prompt again in every round of them, and on a machine of one's own that takes
	// a second per hundred tokens or so. It names the file of the menu, which the assistant changes itself.
	Outline string
	Types   []help.Type // the types of page of its theme and extensions, for help.HandbookTerms
	Pages   *help.Index
	// What a page the assistant makes needs (see ai_create.go): where the pages of each type lie, by the name of the
	// type; the addresses of the folders of the site ("/" among them); and the file of its menu ("" for none).
	Kinds    map[string]kindKnowledge
	Folders  map[string]bool
	MenuFile string
	Menu     []menuEntry // the entries of the menu, to tell whether it names a page (see mcpCall.menuHint)
}

// kindKnowledge is where the pages of a type lie.
type kindKnowledge struct {
	Where   string   // in words (see whereOf)
	Parents []string // the folders they lie in, or (Folders) the folders their own folders lie in: "/programm"
	Folders bool     // each is the index page of a folder of its own
	// InMenu: the menu names them one by one, under the entry Under (nil: at its top).
	InMenu bool
	Under  *menuEntry
}

// siteKnowledgeCache keeps what is known of each site, by language.
type siteKnowledgeCache struct {
	mu      sync.Mutex
	entries map[string]knownSite // site, root and language → what is known
}

type knownSite struct {
	stamp     string
	knowledge *siteKnowledge
}

// Limits of what the map of a site holds.
const (
	maxMap       = 6000 // characters; what is beyond is cut off
	maxListed    = 8    // pages of a folder named one by one; more are counted by their types
	maxGrouped   = 5    // names of folders without an index page shown in a line that counts their pages
	maxTypeField = 14   // fields named for a type
)

// knowledgeOf is what the help assistant knows of a site, in the language of the answer.
func (a *API) knowledgeOf(ctx context.Context, contentSite *site.Site, lang string) (*siteKnowledge, error) {
	setup, cfg, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	files, err := siteFiles(ctx, a.Guarded, contentSite.Root)
	if err != nil {
		return nil, err
	}
	stamp, err := knowledgeStamp(ctx, a.Guarded, setup, cfg, lang, files)
	if err != nil {
		return nil, err
	}
	key := strings.Join(
		[]string{contentSite.Name, contentSite.Root, strings.Join(contentSite.Languages, ","), lang}, "|")
	if stamp != "" {
		a.knowledge.mu.Lock()
		hit, ok := a.knowledge.entries[key]
		a.knowledge.mu.Unlock()
		if ok && hit.stamp == stamp {
			return hit.knowledge, nil
		}
	}
	knowledge, err := buildKnowledge(ctx, a.Guarded, contentSite, setup, cfg, lang, files)
	if err != nil || stamp == "" {
		return knowledge, err
	}
	a.knowledge.mu.Lock()
	if a.knowledge.entries == nil {
		a.knowledge.entries = map[string]knownSite{}
	}
	a.knowledge.entries[key] = knownSite{stamp: stamp, knowledge: knowledge}
	a.knowledge.mu.Unlock()
	return knowledge, nil
}

// siteFiles are the files of a site, sorted: without those whose names start with "." and without the metadata of
// files and folders (in the folders "_meta").
func siteFiles(ctx context.Context, src resource.Driver, dir string) ([]string, error) {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		full := path.Join(dir, entry.Name)
		switch {
		case strings.HasPrefix(entry.Name, "."), entry.IsDir && entry.Name == model.MetaDir:
		case entry.IsDir:
			below, err := siteFiles(ctx, src, full)
			if err != nil {
				return nil, err
			}
			out = append(out, below...)
		default:
			out = append(out, full)
		}
	}
	sort.Strings(out)
	return out, nil
}

// knowledgeStamp sums up what the knowledge of a site is made from: the definitions of its setup, its files and the
// versions of its pages. "" for a store without versions, whose knowledge is made every time.
func knowledgeStamp(
	ctx context.Context, src resource.Driver, setup *theme.Setup, cfg *theme.SiteConfig, lang string, files []string,
) (string, error) {
	reg := setup.Registry
	var settings any
	if setup.Theme != nil {
		settings = setup.Theme.Manifest.Settings
	}
	definitions, err := json.Marshal(
		[]any{reg.Types(), reg.Elements(), reg.Translations()[lang], settings, cfg.ThemeName()})
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	sum.Write(definitions)
	for _, file := range files {
		fmt.Fprintln(sum, file)
		if !model.IsModelFile(file) {
			continue
		}
		stat, err := resource.StatOf(ctx, src, file)
		switch {
		case errors.Is(err, resource.ErrNotFound): // removed meanwhile
			continue
		case err != nil:
			return "", err
		case stat.Version == "":
			return "", nil
		}
		fmt.Fprintln(sum, stat.Version)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// mapFolder is a folder of a site for its map.
type mapFolder struct {
	name    string
	address string // "/programm/musik"
	index   *mapPage
	pages   []*mapPage
	folders []*mapFolder
	files   int // that are no pages: images, documents
}

type mapPage struct {
	address, typ, title string
	typeName            string
	folder              *mapFolder // the folder it lies in, or whose index page it is
}

// knowledgeBuilder makes the knowledge of a site from its files.
type knowledgeBuilder struct {
	site     *site.Site
	setup    *theme.Setup
	reg      *schema.Registry
	lang     string
	root     *mapFolder
	menu     []menuEntry
	menuFile string
	pages    []help.Page
}

func buildKnowledge(
	ctx context.Context, src resource.Driver, contentSite *site.Site, setup *theme.Setup, cfg *theme.SiteConfig,
	lang string, files []string,
) (*siteKnowledge, error) {
	builder := &knowledgeBuilder{
		site: contentSite, setup: setup, reg: setup.Registry, lang: lang, root: &mapFolder{address: "/"},
	}
	for _, file := range files {
		relative, ok := contentSite.Rel(file)
		if !ok {
			continue
		}
		folder := builder.folder(path.Dir(relative))
		if !model.IsModelFile(file) {
			folder.files++
			continue
		}
		loaded, err := src.Get(ctx, file)
		if errors.Is(err, resource.ErrNotFound) { // removed meanwhile
			continue
		}
		if err != nil {
			return nil, err
		}
		builder.add(file, relative, folder, loaded.Data)
	}
	builder.addSettings(contentSite, cfg)
	return &siteKnowledge{
		Map: builder.describe(cfg, true), Outline: builder.describe(cfg, false), Types: builder.types(),
		Pages: help.Pages(builder.pages...),
		Kinds: builder.kinds(), Folders: builder.folders(), MenuFile: builder.menuFile, Menu: builder.menu,
	}, nil
}

// folder is the folder of the map at a path relative to the root of the site, made where it is not there yet.
func (b *knowledgeBuilder) folder(dir string) *mapFolder {
	current := b.root
	for _, name := range strings.Split(strings.Trim(dir, "/"), "/") {
		if name == "" || name == "." {
			continue
		}
		i := slices.IndexFunc(current.folders, func(f *mapFolder) bool { return f.name == name })
		if i < 0 {
			current.folders = append(current.folders, &mapFolder{name: name, address: path.Join(current.address, name)})
			i = len(current.folders) - 1
		}
		current = current.folders[i]
	}
	return current
}

// typeTitle is the title of a type of page as the UI shows it.
func (b *knowledgeBuilder) typeTitle(name string) string {
	if def, ok := b.reg.Type(name); ok && def.Title != "" {
		return b.reg.Translate(b.lang, def.Title)
	}
	return name
}

// add takes a page into the map and the index; a file whose name starts with "_" (the menu, the footer, the page for
// an address that does not exist) only into the index, and the menu of the site into the map as well. A page that
// cannot be read is left out.
func (b *knowledgeBuilder) add(file, relative string, folder *mapFolder, data []byte) {
	name := path.Base(relative)
	if relative == "/_site.yaml" {
		return // the settings, see addSettings
	}
	pageModel, err := model.Parse(file, data)
	if err != nil {
		return
	}
	value, err := parseOrdered(string(data))
	if err != nil {
		return
	}
	root, _ := value.(yaml.MapSlice)
	typeTitle := b.typeTitle(pageModel.Type)
	text := b.pageText(pageModel, root)
	if strings.HasPrefix(name, "_") {
		if relative == "/_navigation.yaml" {
			b.menu, b.menuFile = menuOf(pageModel.Fields["items"]), file
		}
		b.pages = append(b.pages, help.Page{
			Path:  file,
			Title: pageModel.Title + " (" + name + ")",
			Head:  fmt.Sprintf("The file %s of the site, of the type %s: %s", relative, typeTitle, pageModel.Title),
			Text:  text,
		})
		return
	}
	address, _ := b.site.PublicPath(file)
	page := &mapPage{address: address, typ: typeTitle, title: pageModel.Title, typeName: pageModel.Type, folder: folder}
	if strings.TrimSuffix(name, path.Ext(name)) == "index" {
		folder.index = page
	} else {
		folder.pages = append(folder.pages, page)
	}
	b.pages = append(b.pages, help.Page{
		Path:  file,
		Title: pageModel.Title + " (" + address + ")",
		Head:  fmt.Sprintf("Page %s, of the type %s: %s", address, typeTitle, pageModel.Title),
		Text:  text,
	})
}

// pageText is what a page says: its texts, each after the label of its field, the dates, choices and addresses of its
// fields, and the content elements it is built of with their texts.
func (b *knowledgeBuilder) pageText(pageModel *model.Model, root yaml.MapSlice) string {
	var lines []string
	def, _ := b.reg.Type(pageModel.Type)
	known := map[string]bool{}
	for _, field := range def.Fields {
		known[field.Name] = true
		if value, ok := lookup(root, []any{"fields", field.Name}); ok {
			lines = append(lines, b.fieldLines(field, value)...)
		}
	}
	// fields outside the definition: every text in them (the entries of a menu)
	fields, _ := lookup(root, []any{"fields"})
	items, _ := fields.(yaml.MapSlice)
	for _, item := range items {
		name, _ := item.Key.(string)
		if known[name] {
			continue
		}
		var texts []string
		stringsIn(item.Value, func(text string) {
			if text = strings.TrimSpace(text); text != "" {
				texts = append(texts, strings.TrimPrefix(text, "ref:"))
			}
		})
		if len(texts) > 0 {
			lines = append(lines, name+": "+strings.Join(texts, " · "))
		}
	}
	for _, field := range b.reg.Meta(pageModel.Type) {
		if value, ok := lookup(root, []any{"meta", field.Name}); ok {
			lines = append(lines, b.fieldLines(field, value)...)
		}
	}
	return strings.Join(lines, "\n")
}

// fieldLines are what a field of a page says, after its label.
func (b *knowledgeBuilder) fieldLines(field schema.FieldDef, value any) []string {
	label := field.Name
	if field.Label != "" {
		label = b.reg.Translate(b.lang, field.Label)
	}
	switch field.Type {
	case "text", "textarea", "blocks", "tags":
		var texts []string
		for _, text := range textsIn(value, field, b.reg.Elements()) {
			texts = append(texts, strings.TrimSpace(text.text))
		}
		if len(texts) == 0 {
			return nil
		}
		return []string{label + ": " + strings.Join(texts, ", ")}
	case "date-notes":
		var notes []string
		for _, text := range textsIn(value, field, nil) {
			notes = append(notes, fmt.Sprint(text.at[len(text.at)-1])+": "+strings.TrimSpace(text.text))
		}
		if len(notes) == 0 {
			return nil
		}
		return []string{label + ": " + strings.Join(notes, " · ")}
	case "elements":
		list, _ := value.([]any)
		var lines []string
		for _, item := range list {
			lines = append(lines, b.elementLine(item))
		}
		return lines
	case "list": // an entry in a line: what its fields say
		list, _ := value.([]any)
		var lines []string
		for _, item := range list {
			var parts []string
			for _, entryField := range field.Fields {
				if value, ok := lookup(item, []any{entryField.Name}); ok {
					parts = append(parts, b.fieldLines(entryField, value)...)
				}
			}
			if len(parts) > 0 {
				lines = append(lines, label+": "+strings.Join(parts, "; "))
			}
		}
		return lines
	case "object": // in a line, as an entry: what its fields say
		var parts []string
		for _, inner := range field.Fields {
			if value, ok := lookup(value, []any{inner.Name}); ok {
				parts = append(parts, b.fieldLines(inner, value)...)
			}
		}
		if len(parts) == 0 {
			return nil
		}
		return []string{label + ": " + strings.Join(parts, "; ")}
	case "select":
		choice := scalarText(value)
		if shown := field.Labels[choice]; shown != "" {
			choice = b.reg.Translate(b.lang, shown)
		}
		if choice == "" {
			return nil
		}
		return []string{label + ": " + choice}
	case "boolean":
		if yes, _ := value.(bool); yes {
			return []string{label + ": ✓"}
		}
	case "date", "datetime", "url", "directory", "number", "range":
		if text := scalarText(value); text != "" {
			return []string{label + ": " + strings.TrimPrefix(text, "ref:")}
		}
	}
	return nil // an image, a focal point: nothing to read
}

// elementLine is a content element of a page in a line: its title, the folders it shows, and its texts.
func (b *knowledgeBuilder) elementLine(item any) string {
	typeName, _ := lookup(item, []any{"type"})
	name, _ := typeName.(string)
	def := b.reg.Elements()[name]
	title := name
	if def.Title != "" {
		title = b.reg.Translate(b.lang, def.Title)
	}
	line := "Content element " + title
	for _, field := range def.Fields {
		if field.Type != "directory" {
			continue
		}
		if value, ok := lookup(item, []any{field.Name}); ok && scalarText(value) != "" {
			line += " (" + b.reg.Translate(b.lang, field.Label) + ": " + scalarText(value) + ")"
		}
	}
	var texts []string
	for _, text := range textsIn([]any{item}, schema.FieldDef{Type: "elements"}, b.reg.Elements()) {
		texts = append(texts, strings.TrimSpace(text.text))
	}
	if len(texts) > 0 {
		line += ": " + strings.Join(texts, " · ")
	}
	return line
}

// stringsIn calls fn with every string in an ordered value (see parseOrdered), in their order.
func stringsIn(value any, fn func(string)) {
	switch value := value.(type) {
	case string:
		fn(value)
	case yaml.MapSlice:
		for _, item := range value {
			stringsIn(item.Value, fn)
		}
	case []any:
		for _, x := range value {
			stringsIn(x, fn)
		}
	}
}

// scalarText is a value that is no mapping and no list, as text; "" for any other.
func scalarText(value any) string {
	switch value.(type) {
	case nil, yaml.MapSlice, []any, map[string]any:
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

// settingsTitles name the settings of a site in the languages of the help assistant.
var settingsTitles = map[string]string{"de": "Einstellungen der Site", "en": "Settings of the site"}

// addSettings takes the settings of the site into the index: those of its theme that hold a text, a choice, a color or
// a number, each after its description.
func (b *knowledgeBuilder) addSettings(contentSite *site.Site, cfg *theme.SiteConfig) {
	if b.setup.Theme == nil {
		return
	}
	defs := b.setup.Theme.Manifest.Settings
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		def := defs[name]
		value := scalarText(cfg.Settings[name])
		if value == "" || def.Type == "image" {
			continue
		}
		line := name
		if def.Description != "" {
			line += " (" + b.reg.Translate(b.lang, def.Description) + ")"
		}
		lines = append(lines, line+": "+strings.TrimPrefix(value, "ref:"))
	}
	if len(lines) == 0 {
		return
	}
	title := settingsTitles[b.lang]
	b.pages = append(b.pages, help.Page{
		Title: title,
		Head:  fmt.Sprintf("%s (%s), of the theme %s", title, contentSite.Name, b.setup.Theme.Manifest.Title),
		Text:  strings.Join(lines, "\n"),
	})
}

// menuEntry is an entry of the menu of a site: its label, where it leads (an address of the site without "ref:", or a
// web address) and the entries below it.
type menuEntry struct {
	label, target string
	children      []menuEntry
}

// menuOf reads the entries of a menu (the field items of a page of the type navigation).
func menuOf(items any) []menuEntry {
	list, _ := items.([]any)
	var out []menuEntry
	for _, item := range list {
		fields, _ := item.(map[string]any)
		entry := menuEntry{children: menuOf(fields["children"])}
		entry.label, _ = fields["label"].(string)
		target, _ := fields["url"].(string)
		entry.target = strings.TrimPrefix(target, "ref:")
		out = append(out, entry)
	}
	return out
}

// menuLines are the entries of a menu, one a line, those below an entry indented below it.
func menuLines(entries []menuEntry, indent string) []string {
	var out []string
	for _, entry := range entries {
		line := indent + "- " + entry.label
		if entry.target != "" {
			line += " → " + entry.target
		}
		out = append(out, line)
		out = append(out, menuLines(entry.children, indent+"  ")...)
	}
	return out
}

// menuPlace says whether the menu names the pages of a type one by one (two of them at least), and under which entry
// it names the first of them (nil: at its top).
func (b *knowledgeBuilder) menuPlace(typeName string) (under *menuEntry, named bool) {
	pages, _ := contents(b.root)
	addresses := map[string]bool{}
	for _, page := range pages {
		if page.typeName == typeName {
			addresses[page.address] = true
		}
	}
	count, found := 0, false
	var visit func(entries []menuEntry, parent *menuEntry)
	visit = func(entries []menuEntry, parent *menuEntry) {
		for i := range entries {
			if addresses[entries[i].target] {
				count++
				if !found {
					under, found = parent, true
				}
			}
			visit(entries[i].children, &entries[i])
		}
	}
	visit(b.menu, nil)
	if count < 2 {
		return nil, false
	}
	return under, true
}

// menuNote says, of a type whose pages the menu names one by one, under which entry it names them, and that a new one
// does not come into the menu by itself: an editor adds it there by hand, an assistant with tools adds it itself
// (tools); "" for any other type.
func (b *knowledgeBuilder) menuNote(typeName string, tools bool) string {
	under, named := b.menuPlace(typeName)
	if !named {
		return ""
	}
	where := "The menu names them one by one"
	if under != nil && under.label != "" {
		where += fmt.Sprintf(", under %q", under.label)
	}
	if tools {
		return where + ": a new one does not come into the menu by itself; when you create one, add it there as well."
	}
	return where + ": a new one does not come into the menu by itself, it is added there by hand (☰ Navigation)."
}

// inMenu says whether an entry of the menu, or one below it, leads to the address of the site.
func inMenu(entries []menuEntry, address string) bool {
	for _, entry := range entries {
		if entry.target == address || inMenu(entry.children, address) {
			return true
		}
	}
	return false
}

// kinds are where the pages of each type of the site lie (see kindKnowledge).
func (b *knowledgeBuilder) kinds() map[string]kindKnowledge {
	out := map[string]kindKnowledge{}
	for _, name := range b.reg.TypeNames() {
		places, folders := b.placesOf(name)
		kind := kindKnowledge{Where: b.whereOf(name), Folders: folders}
		for _, place := range places {
			parent := strings.TrimSuffix(place, "/")
			switch {
			case strings.HasPrefix(place, "/ ("), parent == "": // the start page, or a page in the root
				parent = "/"
			case folders:
				parent = path.Dir(parent)
			}
			if !slices.Contains(kind.Parents, parent) {
				kind.Parents = append(kind.Parents, parent)
			}
		}
		kind.Under, kind.InMenu = b.menuPlace(name)
		out[name] = kind
	}
	return out
}

// folders are the addresses of the folders of the site, "/" among them.
func (b *knowledgeBuilder) folders() map[string]bool {
	out := map[string]bool{}
	var visit func(folder *mapFolder)
	visit = func(folder *mapFolder) {
		out[folder.address] = true
		for _, sub := range folder.folders {
			visit(sub)
		}
	}
	visit(b.root)
	return out
}

// types are the types of page the theme and the extensions of the site bring, as the UI shows them.
func (b *knowledgeBuilder) types() []help.Type {
	var out []help.Type
	for _, name := range b.reg.TypeNames() {
		if _, isCore := schema.Core().Types[name]; !isCore {
			_, folders := b.placesOf(name)
			out = append(out, help.Type{Title: b.typeTitle(name), Folders: folders})
		}
	}
	return out
}

// placesOf says where the pages of a type lie: in which folders, or (folders) which folders they are the index pages
// of; nil for a type no page has.
func (b *knowledgeBuilder) placesOf(typeName string) (places []string, folders bool) {
	pages, _ := contents(b.root)
	folders = true
	for _, page := range pages {
		if page.typeName != typeName {
			continue
		}
		place := page.folder.address + "/"
		switch {
		case page.folder == b.root && page.folder.index == page:
			place, folders = "/ (the start page of the site)", false
		case page.folder == b.root:
			place = "/"
		}
		if page.folder.index != page {
			folders = false
		}
		if !slices.Contains(places, place) {
			places = append(places, place)
		}
	}
	return places, folders && len(places) > 0
}

// whereOf says in words where the pages of a type lie: "Each is the index page of a folder of its own:
// /program/music/, /program/literature/ (in /program/)", "Its pages lie in /about-us/board/".
func (b *knowledgeBuilder) whereOf(typeName string) string {
	places, folders := b.placesOf(typeName)
	if len(places) == 0 {
		return "No page has it yet."
	}
	sort.Strings(places)
	listed := places
	if len(listed) > maxGrouped {
		listed = append(slices.Clone(listed[:maxGrouped]), "…")
	}
	if !folders {
		return "Its pages lie in " + strings.Join(listed, ", ") + "."
	}
	text := "Each is the index page of a folder of its own: " + strings.Join(listed, ", ")
	parents := map[string]bool{}
	for _, place := range places {
		parents[path.Dir(strings.TrimSuffix(place, "/"))] = true
	}
	if len(parents) == 1 {
		for parent := range parents {
			text += " (all in " + strings.TrimSuffix(parent, "/") + "/)"
		}
	}
	return text + "."
}

// describe is the map of the site: what it is, the types of page and the content elements its theme and extensions
// bring (and the fields they add to those of the core, which the handbook describes), its folders and pages (where
// pages is true), its menu. Without the pages it is the outline for an assistant with tools, which reads the pages
// itself and changes the menu itself: it is told the file of the menu and how its entries are written.
func (b *knowledgeBuilder) describe(cfg *theme.SiteConfig, pages bool) string {
	var out strings.Builder
	fmt.Fprintf(&out, "The site %s, in %s", b.site.Name, ai.LanguageName(b.site.Language()))
	if title := scalarText(cfg.Settings["site_title"]); title != "" {
		fmt.Fprintf(&out, ", titled %q", title)
	}
	if b.setup.Theme != nil {
		fmt.Fprintf(&out, "; its theme: %s", b.setup.Theme.Manifest.Title)
	}
	out.WriteString(".\n")
	for _, x := range b.setup.Extensions {
		fmt.Fprintf(&out, "Its extension %s: %s\n", x.Manifest.Title, b.reg.Translate(b.lang, x.Manifest.Description))
	}

	core := schema.Core()
	var types, added, elements []string
	for _, name := range b.reg.TypeNames() {
		def, _ := b.reg.Type(name)
		coreDef, isCore := core.Types[name]
		if !isCore {
			line := "- " + b.typeTitle(name)
			if def.Description != "" {
				line += ": " + b.reg.Translate(b.lang, def.Description)
			}
			if labels := b.labels(def.Fields, nil); labels != "" {
				line += " Fields: " + labels + "."
			}
			line += " " + b.whereOf(name)
			if note := b.menuNote(name, !pages); note != "" {
				line += " " + note
			}
			types = append(types, line)
			continue
		}
		if labels := b.labels(def.Fields, coreDef.Fields); labels != "" {
			added = append(added, "- "+b.typeTitle(name)+": "+labels)
		}
	}
	defs := b.reg.Elements()
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		def := defs[name]
		if _, isCore := core.Elements[name]; isCore {
			continue
		}
		line := "- " + b.reg.Translate(b.lang, def.Title)
		if def.Description != "" {
			line += ": " + b.reg.Translate(b.lang, def.Description)
		}
		elements = append(elements, line)
	}
	section := func(heading string, lines []string) {
		if len(lines) > 0 {
			out.WriteString("\n" + heading + "\n" + strings.Join(lines, "\n") + "\n")
		}
	}
	section("Types of page of its theme and extensions (the handbook describes the others):", types)
	section("Fields they add to the types the handbook describes:", added)
	section("Content elements of its theme and extensions:", elements)

	if pages {
		var tree []string
		b.folderLines(b.root, "", &tree)
		section("Its folders and pages (address — type: title):", tree)
	}
	menuHeading := "Its menu (the navigation):"
	if !pages && b.menuFile != "" {
		menuHeading = fmt.Sprintf("Its menu (the navigation), the file %s: its field items is the list of the "+
			"entries, each with a label, a url (ref: and the address of a page: ref:/about) and maybe the list of "+
			"the entries below it (children):", b.menuFile)
	}
	section(menuHeading, menuLines(b.menu, ""))

	text := out.String()
	if len(text) > maxMap {
		cut := strings.LastIndex(text[:maxMap], "\n")
		text = text[:max(cut, 0)] + "\n…"
	}
	return text
}

// labels are the labels of the fields that are not among those of base, as the UI shows them, separated by commas.
func (b *knowledgeBuilder) labels(fields, base []schema.FieldDef) string {
	var out []string
	for _, field := range fields {
		if slices.ContainsFunc(base, func(f schema.FieldDef) bool { return f.Name == field.Name }) {
			continue
		}
		label := field.Name
		if field.Label != "" {
			label = b.reg.Translate(b.lang, field.Label)
		}
		out = append(out, label)
	}
	if len(out) > maxTypeField {
		out = append(out[:maxTypeField], "…")
	}
	return strings.Join(out, ", ")
}

// folderLines writes a folder into the map: its address with the type and title of its index page, its pages (or how
// many of each type it has, where they are many), the folders with an index page somewhere in them one by one, and the
// others together in a line that counts what is in them (the folders of the years of a program). The folder of a
// further language is only counted.
func (b *knowledgeBuilder) folderLines(folder *mapFolder, indent string, out *[]string) {
	line := indent + folder.address
	if folder != b.root {
		line += "/"
	}
	if folder.index != nil {
		line += " — " + folder.index.typ + ": " + folder.index.title
	}
	if folder.index == nil && len(folder.pages) == 0 && len(folder.folders) == 0 {
		line += " (" + counted(nil, folder.files) + ")"
	}
	*out = append(*out, line)
	inner := indent + "  "
	if len(folder.pages) > maxListed {
		*out = append(*out, inner+counted(folder.pages, 0))
	} else {
		for _, page := range folder.pages {
			*out = append(*out, inner+page.address+" — "+page.typ+": "+page.title)
		}
	}
	var plain []*mapFolder
	for _, sub := range folder.folders {
		switch {
		case folder == b.root && b.site.IsLanguageFolder(sub.name):
			pages, _ := contents(sub)
			*out = append(*out, fmt.Sprintf("%s%s/ — the pages in %s: %d pages", inner, sub.address,
				ai.LanguageName(sub.name), len(pages)))
		case hasIndex(sub):
			b.folderLines(sub, inner, out)
		default:
			plain = append(plain, sub)
		}
	}
	if len(plain) == 0 {
		return
	}
	var names []string
	var pages []*mapPage
	files, folders := 0, 0
	for _, sub := range plain {
		if len(names) < maxGrouped {
			names = append(names, sub.name+"/")
		}
		inside, n := contents(sub)
		pages, files, folders = append(pages, inside...), files+n, folders+1
	}
	if len(plain) > maxGrouped {
		names = append(names, "…")
	}
	where := strings.Join(names, ", ")
	if folders > 1 {
		where += fmt.Sprintf(" (%d folders)", folders)
	}
	*out = append(*out, inner+where+": "+counted(pages, files))
}

// hasIndex says whether a folder or one of the folders in it has an index page.
func hasIndex(folder *mapFolder) bool {
	return folder.index != nil || slices.ContainsFunc(folder.folders, hasIndex)
}

// contents are the pages in a folder and the folders in it, and how many other files.
func contents(folder *mapFolder) ([]*mapPage, int) {
	pages := slices.Clone(folder.pages)
	if folder.index != nil {
		pages = append(pages, folder.index)
	}
	files := folder.files
	for _, sub := range folder.folders {
		inside, n := contents(sub)
		pages, files = append(pages, inside...), files+n
	}
	return pages, files
}

// counted says how many pages there are of each type, the most first, and how many other files: "85 pages: 80
// Veranstaltung, 5 Artikel; 3 files", "413 files, no pages".
func counted(pages []*mapPage, files int) string {
	byType := map[string]int{}
	for _, page := range pages {
		byType[page.typ]++
	}
	kinds := slices.Sorted(maps.Keys(byType))
	sort.SliceStable(kinds, func(i, j int) bool { return byType[kinds[i]] > byType[kinds[j]] })
	var parts []string
	for _, kind := range kinds {
		parts = append(parts, fmt.Sprintf("%d %s", byType[kind], kind))
	}
	if len(pages) == 0 {
		return fmt.Sprintf("%d files, no pages", files)
	}
	text := fmt.Sprintf("%d pages: %s", len(pages), strings.Join(parts, ", "))
	if files > 0 {
		text += fmt.Sprintf("; %d files", files)
	}
	return text
}
