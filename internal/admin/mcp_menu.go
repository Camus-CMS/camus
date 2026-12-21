package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/site"
)

// The tools of the MCP server for the menu of a site (see mcp_tools.go): the page /_navigation of the type navigation
// that the themes show as the navigation, in the folder of each language, whose field items lists the entries, each
// with a label, a url and maybe the entries below it (children).
//
//	read_menu    GET /models/{menu}?draft=1   the entries, as a tree
//	change_menu  PUT /models/{menu}           entries added, removed, moved and renamed, into the draft by default
//
// change_menu writes the page whole from its ordered data, which keeps the order of the keys of every entry and every
// key it does not know, but not the comments of the file (as the form, see keepFormatting).

// mcpMenuEntry is an entry of the menu as read_menu shows it.
type mcpMenuEntry struct {
	Label    string         `json:"label"`
	URL      string         `json:"url"`
	Children []mcpMenuEntry `json:"children,omitempty"`
}

type mcpMenuInput struct {
	Site     string `json:"site"               jsonschema:"the name of the site"`
	Language string `json:"language,omitempty" jsonschema:"the menu in another language of the site"`
}

// mcpMenu is the menu of a site as read_menu shows it.
type mcpMenu struct {
	Path    string         `json:"path"`
	Version string         `json:"version"` // pass it to change_menu
	Shows   string         `json:"shows"`   // "draft" (yours) or "page"
	Entries []mcpMenuEntry `json:"entries"`
	Note    string         `json:"note,omitempty"`
}

// mcpOtherMenu says how the menu of a further language names the pages.
const mcpOtherMenu = "This is the menu of a further language: its entries name the pages by the addresses of the " +
	"first language (ref:/news), and lead to their versions in this one."

// menuFile is the file of the menu of the site in the language ("": its first).
func (c *mcpCall) menuFile(siteName, language string) (string, *site.Site, error) {
	if _, err := c.site(siteName); err != nil {
		return "", nil, err
	}
	contentSite := c.api.sites().Site(siteName)
	if contentSite == nil {
		return "", nil, errors.New("there is no site " + siteName)
	}
	if language != "" && language != contentSite.Language() && !contentSite.IsLanguageFolder(language) {
		return "", nil, fmt.Errorf("the site %q has no language %q", siteName, language)
	}
	return path.Join(contentSite.Root, contentSite.LanguageRoot(language), "_navigation.yaml"), contentSite, nil
}

// menuPage reads the menu of the site in the language: the page, or the draft of who asks; and whether it is the menu
// of a further language.
func (c *mcpCall) menuPage(siteName, language string) (modelDoc, bool, error) {
	file, contentSite, err := c.menuFile(siteName, language)
	if err != nil {
		return modelDoc{}, false, err
	}
	var doc modelDoc
	err = c.json(http.MethodGet, modelURL(file, url.Values{"draft": {"1"}}), nil, &doc)
	var refusal *mcpRefusal
	if errors.As(err, &refusal) && refusal.status == http.StatusNotFound {
		err = fmt.Errorf("the site %q has no menu at %s, where its theme looks for one: create_page makes it, a "+
			"page of the type navigation whose field items lists the entries", siteName, file)
	}
	return doc, language != "" && language != contentSite.Language(), err
}

func (c *mcpCall) readMenu(_ context.Context, in mcpMenuInput) (any, error) {
	doc, further, err := c.menuPage(in.Site, in.Language)
	if err != nil {
		return nil, err
	}
	items, _, err := menuItems(doc.YAML)
	if err != nil {
		return nil, err
	}
	out := mcpMenu{Path: doc.Path, Version: doc.Version, Shows: "page", Entries: menuEntries(items)}
	if doc.Draft {
		out.Shows = "draft"
	}
	if further {
		out.Note = mcpOtherMenu
	}
	return out, nil
}

// menuItems are the entries of the menu page of the text (its field items), and the page as ordered data.
func menuItems(text string) ([]any, yaml.MapSlice, error) {
	page, err := orderedPage(text)
	if err != nil {
		return nil, nil, err
	}
	fields, _ := orderedValue(page, "fields").(yaml.MapSlice)
	items, _ := orderedValue(fields, "items").([]any)
	return items, page, nil
}

// menuEntries are the entries of a list of the menu, as read_menu shows them.
func menuEntries(items []any) []mcpMenuEntry {
	out := []mcpMenuEntry{}
	for _, item := range items {
		entry, _ := item.(yaml.MapSlice)
		label, _ := orderedValue(entry, "label").(string)
		target, _ := orderedValue(entry, "url").(string)
		children, _ := orderedValue(entry, "children").([]any)
		shown := mcpMenuEntry{Label: label, URL: target}
		if len(children) > 0 {
			shown.Children = menuEntries(children)
		}
		out = append(out, shown)
	}
	return out
}

// orderedValue is the value of the key in an ordered mapping; nil without it.
func orderedValue(mapping yaml.MapSlice, key string) any {
	for _, item := range mapping {
		if name, ok := item.Key.(string); ok && name == key {
			return item.Value
		}
	}
	return nil
}

// withOrderedValue is the ordered mapping with the value of the key set: in its place, or at its end.
func withOrderedValue(mapping yaml.MapSlice, key string, value any) yaml.MapSlice {
	for i, item := range mapping {
		if name, ok := item.Key.(string); ok && name == key {
			out := slices.Clone(mapping)
			out[i].Value = value
			return out
		}
	}
	return append(slices.Clone(mapping), yaml.MapItem{Key: key, Value: value})
}

// ---- Changing the menu --------------------------------------------------------------------------------------------

// mcpMenuChange is a change of change_menu. An entry is named by where it leads.
type mcpMenuChange struct {
	Action string `json:"action"           jsonschema:"add, remove, move or rename"`
	URL    string `json:"url"              jsonschema:"the entry, by where it leads: ref:/news (add: the new one)"`
	Label  string `json:"label,omitempty"  jsonschema:"add and rename: the text of the entry"`
	Under  string `json:"under,omitempty"  jsonschema:"add and move: the url of the entry it goes below (else the top)"`
	Before string `json:"before,omitempty" jsonschema:"add and move: the url of the entry it goes before (else last)"`
}

type mcpMenuChangeInput struct {
	Site     string          `json:"site"               jsonschema:"the name of the site"`
	Language string          `json:"language,omitempty" jsonschema:"the menu in another language of the site"`
	Changes  []mcpMenuChange `json:"changes"            jsonschema:"what changes, in order"`
	Version  string          `json:"version"            jsonschema:"the version read_menu returned"`
	Draft    *bool           `json:"draft,omitempty"    jsonschema:"into your draft (default); false: save the menu"`
}

func (c *mcpCall) changeMenu(_ context.Context, in mcpMenuChangeInput) (any, error) {
	if len(in.Changes) == 0 {
		return nil, errors.New("say what changes in the menu: changes")
	}
	doc, _, err := c.menuPage(in.Site, in.Language)
	if err != nil {
		return nil, err
	}
	items, page, err := menuItems(doc.YAML)
	if err != nil {
		return nil, err
	}
	for i, change := range in.Changes {
		if items, err = changedMenu(items, change); err != nil {
			return nil, fmt.Errorf("change %d (%s %s): %w", i+1, change.Action, change.URL, err)
		}
	}
	fields, _ := orderedValue(page, "fields").(yaml.MapSlice)
	page = withOrderedValue(page, "fields", withOrderedValue(fields, "items", items))
	text, err := marshalYAML(page)
	if err != nil {
		return nil, err
	}
	version := in.Version
	if version == "" {
		version = doc.Version
	}
	var answer map[string]any
	body := map[string]any{"yaml": string(text), "version": version, "draft": draftOf(in.Draft)}
	if err := c.json(http.MethodPut, modelURL(doc.Path, nil), body, &answer); err != nil {
		return nil, err
	}
	return map[string]any{"saved": c.saved(answer), "entries": menuEntries(items)}, nil
}

// menuTarget is where an entry leads as the menu writes it: the address of a page of the site as ref:/address (an
// address alone is taken for one), a web address as it is.
func menuTarget(given string) string {
	given = strings.TrimSpace(given)
	address, ref := strings.CutPrefix(given, "ref:")
	if !ref && !strings.HasPrefix(given, "/") {
		return given
	}
	if address != "/" {
		address = strings.TrimSuffix(address, "/")
	}
	return "ref:" + address
}

// changedMenu is the list of entries with the change made.
func changedMenu(items []any, change mcpMenuChange) ([]any, error) {
	target := menuTarget(change.URL)
	if target == "" || target == "ref:" {
		return nil, errors.New("url is empty: name the entry by where it leads, as ref:/news")
	}
	switch change.Action {
	case "add":
		if change.Label == "" {
			return nil, errors.New("a new entry needs a label")
		}
		if _, found := takeEntry(items, target); found != nil {
			return nil, errors.New("the menu has an entry that leads there already")
		}
		entry := yaml.MapSlice{{Key: "label", Value: change.Label}, {Key: "url", Value: target}}
		return placeEntry(items, entry, change)
	case "remove":
		rest, found := takeEntry(items, target)
		if found == nil {
			return nil, errors.New("no entry of the menu leads there")
		}
		return rest, nil
	case "move":
		rest, found := takeEntry(items, target)
		if found == nil {
			return nil, errors.New("no entry of the menu leads there")
		}
		if change.Under != "" {
			if children, _ := orderedValue(found, "children").([]any); hasEntry(children, menuTarget(change.Under)) {
				return nil, errors.New("an entry cannot go below one of the entries below it")
			}
		}
		return placeEntry(rest, found, change)
	case "rename":
		if change.Label == "" {
			return nil, errors.New("say the new label")
		}
		renamed, ok := renameEntry(items, target, change.Label)
		if !ok {
			return nil, errors.New("no entry of the menu leads there")
		}
		return renamed, nil
	}
	return nil, errors.New("the action is add, remove, move or rename")
}

// entryTarget is where an entry of the menu leads (see menuTarget).
func entryTarget(item any) string {
	entry, _ := item.(yaml.MapSlice)
	target, _ := orderedValue(entry, "url").(string)
	return menuTarget(target)
}

// takeEntry is the list without the first entry that leads to target, anywhere in it, and that entry (with the
// entries below it); nil where none does.
func takeEntry(items []any, target string) ([]any, yaml.MapSlice) {
	for i, item := range items {
		entry, _ := item.(yaml.MapSlice)
		if entryTarget(item) == target {
			return slices.Delete(slices.Clone(items), i, i+1), entry
		}
		children, _ := orderedValue(entry, "children").([]any)
		if rest, found := takeEntry(children, target); found != nil {
			out := slices.Clone(items)
			out[i] = withChildren(entry, rest)
			return out, found
		}
	}
	return items, nil
}

// hasEntry says whether an entry of the list, or one below it, leads to target.
func hasEntry(items []any, target string) bool {
	_, found := takeEntry(items, target)
	return found != nil
}

// withChildren is the entry with the entries below it; without them, it has no children at all.
func withChildren(entry yaml.MapSlice, children []any) yaml.MapSlice {
	if len(children) == 0 {
		return slices.DeleteFunc(slices.Clone(entry), func(item yaml.MapItem) bool { return item.Key == "children" })
	}
	return withOrderedValue(entry, "children", children)
}

// placeEntry is the list with the entry placed as the change says: below the entry change.Under (at the top without
// it), before the entry change.Before (last without it).
func placeEntry(items []any, entry yaml.MapSlice, change mcpMenuChange) ([]any, error) {
	if change.Under == "" {
		return insertBefore(items, entry, change.Before)
	}
	parent := menuTarget(change.Under)
	for i, item := range items {
		current, _ := item.(yaml.MapSlice)
		children, _ := orderedValue(current, "children").([]any)
		if entryTarget(item) == parent {
			placed, err := insertBefore(children, entry, change.Before)
			if err != nil {
				return nil, err
			}
			out := slices.Clone(items)
			out[i] = withChildren(current, placed)
			return out, nil
		}
		if hasEntry(children, parent) {
			placed, err := placeEntry(children, entry, change)
			if err != nil {
				return nil, err
			}
			out := slices.Clone(items)
			out[i] = withChildren(current, placed)
			return out, nil
		}
	}
	return nil, errors.New("no entry of the menu leads to " + parent + " (under)")
}

// insertBefore is the list with the entry before the entry of it that leads to before; last for "".
func insertBefore(items []any, entry yaml.MapSlice, before string) ([]any, error) {
	if before == "" {
		return append(slices.Clone(items), entry), nil
	}
	target := menuTarget(before)
	for i, item := range items {
		if entryTarget(item) == target {
			return slices.Insert(slices.Clone(items), i, any(entry)), nil
		}
	}
	return nil, errors.New("no entry beside it leads to " + target + " (before)")
}

// renameEntry is the list with the label of the first entry that leads to target changed; false where none does.
func renameEntry(items []any, target, label string) ([]any, bool) {
	for i, item := range items {
		entry, _ := item.(yaml.MapSlice)
		if entryTarget(item) == target {
			out := slices.Clone(items)
			out[i] = withOrderedValue(entry, "label", label)
			return out, true
		}
		children, _ := orderedValue(entry, "children").([]any)
		if renamed, ok := renameEntry(children, target, label); ok {
			out := slices.Clone(items)
			out[i] = withChildren(entry, renamed)
			return out, true
		}
	}
	return items, false
}
