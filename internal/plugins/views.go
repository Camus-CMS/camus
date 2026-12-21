package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/camus-cms/camus/plugin"
)

// The views of the plugins (see plugin/views.go): pages of their own in the editorial UI, and cards on the dashboard,
// which a plugin describes as data. Camus asks the plugin whenever somebody opens one and hands the UI only what it
// can draw safely: the kinds of blocks it knows, within the limits of the protocol, links to the views the person may
// open, to pages of the site they may see (by their resource paths, for the editor) or out with https or http, and the
// buttons and forms of the actions they may start. The rest it leaves out, so that a plugin that errs, or one that
// tries more, shows no more than that.

// viewName is the name of a view.
var viewName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// paramName is the name of a parameter of a link to a view.
var paramName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// maxURL is the length of the longest address a link may lead to.
const maxURL = 2000

// checkViews checks the views of a manifest: a name each, a label, a role the server knows, and no more than
// plugin.MaxViews.
func checkViews(views []plugin.View) error {
	if len(views) > plugin.MaxViews {
		return fmt.Errorf("more than %d views", plugin.MaxViews)
	}
	seen := map[string]bool{}
	for _, view := range views {
		if !viewName.MatchString(view.Name) || seen[view.Name] {
			return fmt.Errorf("the view %q: no name of small letters, digits, _ and -, or one of another view",
				view.Name)
		}
		seen[view.Name] = true
		if view.Label == "" {
			return fmt.Errorf("the view %q has no label", view.Name)
		}
		switch view.Role {
		case "", plugin.RoleEditor, plugin.RolePublisher, plugin.RoleAdmin:
		default:
			return fmt.Errorf("the view %q: the role %q is none the server knows", view.Name, view.Role)
		}
	}
	return nil
}

// View is the view of the plugin with that name, as far as its rights cover it.
func (p *Plugin) View(name string) (plugin.View, bool) {
	manifest, ok := p.Manifest()
	if !ok {
		return plugin.View{}, false
	}
	i := slices.IndexFunc(manifest.Views, func(v plugin.View) bool { return v.Name == name })
	if i < 0 {
		return plugin.View{}, false
	}
	return manifest.Views[i], true
}

// Viewer is what the person who opens a view may reach from it: the other views of the plugin (MayView), its actions
// (MayRun), and the pages of the site, by their addresses (Page: the resource path of the page at an address, false
// where there is none they may see).
type Viewer struct {
	MayView func(plugin.View) bool
	MayRun  func(plugin.Action) bool
	Page    func(address string) (string, bool)
}

// Show asks the plugin for the view of req (its card, where req.Card), and answers what of it the viewer can be shown
// (see the top of this file): a link to a page leads to its resource path in the working tree.
func (p *Plugin) Show(ctx context.Context, req plugin.ViewRequest, viewer Viewer) (plugin.ViewResult, error) {
	manifest, ok := p.Manifest()
	if !ok {
		return plugin.ViewResult{}, fmt.Errorf("the plugin %s has not told what it is yet", p.Name)
	}
	var result plugin.ViewResult
	err := p.client.call(ctx, http.MethodPost, plugin.PathViews+req.View, "application/json", req, &result)
	var ce *callError
	if err != nil && !errors.As(err, &ce) {
		p.note(err) // it could not be reached
	}
	if err != nil {
		return plugin.ViewResult{}, err
	}
	cleaner := viewCleaner{manifest: manifest, viewer: viewer, card: req.Card}
	return cleaner.result(result), nil
}

// viewCleaner makes of what a plugin answered for a view what the viewer can be shown.
type viewCleaner struct {
	manifest *plugin.Manifest
	viewer   Viewer
	card     bool // a card: fewer blocks, shorter lists, no forms
}

func (c viewCleaner) result(in plugin.ViewResult) plugin.ViewResult {
	out := plugin.ViewResult{Count: max(in.Count, 0), Alert: in.Alert}
	limit := plugin.MaxBlocks
	if c.card {
		limit = plugin.MaxCardBlocks
	}
	for _, block := range in.Blocks {
		if len(out.Blocks) == limit {
			break
		}
		if kept, ok := c.block(block); ok {
			out.Blocks = append(out.Blocks, kept)
		}
	}
	return out
}

// lines is how many items of a list, or rows of a table, are shown.
func (c viewCleaner) lines() int {
	if c.card {
		return plugin.MaxCardLines
	}
	return plugin.MaxLines
}

// block is what of a block can be shown; false where nothing.
func (c viewCleaner) block(in plugin.Block) (plugin.Block, bool) {
	out := plugin.Block{Kind: in.Kind}
	switch in.Kind {
	case plugin.BlockHeading:
		out.Text = shortText(in.Text)
		return out, out.Text != ""
	case plugin.BlockText:
		out.Text = longText(in.Text)
		return out, out.Text != ""
	case plugin.BlockNotice:
		out.Text, out.Tone = longText(in.Text), tone(in.Tone)
		return out, out.Text != ""
	case plugin.BlockFigures:
		for _, figure := range first(in.Figures, plugin.MaxFigures) {
			kept := plugin.Figure{
				Label: shortText(figure.Label), Value: shortText(figure.Value), Detail: shortText(figure.Detail),
			}
			if kept.Label != "" && kept.Value != "" {
				out.Figures = append(out.Figures, kept)
			}
		}
		return out, len(out.Figures) > 0
	case plugin.BlockList:
		for _, item := range first(in.Items, c.lines()) {
			kept := plugin.Item{
				Text: shortText(item.Text), Detail: shortText(item.Detail), Chip: shortText(item.Chip),
				Link: c.target(item.Link), Buttons: c.buttons(item.Buttons),
			}
			if kept.Text != "" {
				out.Items = append(out.Items, kept)
			}
		}
		return out, len(out.Items) > 0
	case plugin.BlockTable:
		return c.table(in)
	case plugin.BlockLinks:
		for _, link := range first(in.Links, plugin.MaxLinks) {
			text, target := shortText(link.Text), c.target(&link.Target)
			if text != "" && target != nil {
				out.Links = append(out.Links, plugin.Link{Text: text, Target: *target})
			}
		}
		return out, len(out.Links) > 0
	case plugin.BlockButtons:
		out.Buttons = c.buttons(in.Buttons)
		return out, len(out.Buttons) > 0
	case plugin.BlockForm:
		action, ok := c.action(in.Action)
		if !ok || c.card {
			return plugin.Block{}, false
		}
		out.Action, out.Values = action.ID, values(action, in.Values)
		return out, true
	}
	return plugin.Block{}, false
}

// table is what of a table can be shown: its columns, each with a heading (none: no table), and its rows, a cell for
// each column.
func (c viewCleaner) table(in plugin.Block) (plugin.Block, bool) {
	out := plugin.Block{Kind: in.Kind}
	for _, column := range first(in.Columns, plugin.MaxColumns) {
		out.Columns = append(out.Columns, shortText(column))
	}
	if len(out.Columns) == 0 {
		return plugin.Block{}, false
	}
	for _, row := range first(in.Rows, c.lines()) {
		kept := plugin.Row{Cells: make([]plugin.Cell, len(out.Columns)), Buttons: c.buttons(row.Buttons)}
		for i, cell := range first(row.Cells, len(out.Columns)) {
			kept.Cells[i] = plugin.Cell{Text: shortText(cell.Text), Link: c.target(cell.Link)}
		}
		out.Rows = append(out.Rows, kept)
	}
	return out, true
}

// target is where a link may lead; nil where nowhere the viewer may go: an address that is not of https or http, a
// view of the plugin they may not open, a page of the site they may not see.
func (c viewCleaner) target(in *plugin.Target) *plugin.Target {
	if in == nil {
		return nil
	}
	named := 0
	for _, part := range []string{in.URL, in.View, in.Page} {
		if part != "" {
			named++
		}
	}
	if named != 1 {
		return nil
	}
	switch {
	case in.URL != "":
		address, err := url.Parse(in.URL)
		if err != nil || len(in.URL) > maxURL || (address.Scheme != "https" && address.Scheme != "http") ||
			address.Host == "" || address.User != nil {
			return nil
		}
		return &plugin.Target{URL: address.String()}
	case in.View != "":
		i := slices.IndexFunc(c.manifest.Views, func(v plugin.View) bool { return v.Name == in.View })
		if i < 0 || (c.viewer.MayView != nil && !c.viewer.MayView(c.manifest.Views[i])) {
			return nil
		}
		return &plugin.Target{View: in.View, Params: params(in.Params)}
	}
	if !strings.HasPrefix(in.Page, "/") || strings.HasPrefix(in.Page, "//") || len(in.Page) > maxURL ||
		strings.ContainsAny(in.Page, "\\?#") || c.viewer.Page == nil {
		return nil
	}
	resourcePath, ok := c.viewer.Page(in.Page)
	if !ok {
		return nil
	}
	return &plugin.Target{Page: resourcePath}
}

// buttons are those of the actions the viewer may start.
func (c viewCleaner) buttons(in []plugin.Button) []plugin.Button {
	var out []plugin.Button
	for _, button := range first(in, plugin.MaxButtons) {
		if action, ok := c.action(button.Action); ok {
			out = append(out, plugin.Button{
				Text: shortText(button.Text), Action: action.ID, Params: values(action, button.Params),
			})
		}
	}
	return out
}

// action is the action of the plugin with that ID, of a site or of the views, where the viewer may start it.
func (c viewCleaner) action(id string) (plugin.Action, bool) {
	i := slices.IndexFunc(c.manifest.Actions, func(a plugin.Action) bool {
		return a.ID == id && (a.Context == plugin.ContextSite || a.Context == plugin.ContextView)
	})
	if i < 0 {
		return plugin.Action{}, false
	}
	action := c.manifest.Actions[i]
	if c.viewer.MayRun != nil && !c.viewer.MayRun(action) {
		return plugin.Action{}, false
	}
	return action, true
}

// values are the given values of the fields of the action, those of no field left out.
func values(action plugin.Action, given map[string]string) map[string]string {
	var out map[string]string
	for _, field := range action.Params {
		value, ok := given[field.Name]
		if !ok {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[field.Name] = cut(value, plugin.MaxText)
	}
	return out
}

// params are the parameters of a link to a view: at most plugin.MaxParams, by names of letters, digits, _ and -, each
// value cut to plugin.MaxParamValue.
func params(given map[string]string) map[string]string {
	var out map[string]string
	for _, name := range slices.Sorted(maps.Keys(given)) {
		if len(out) == plugin.MaxParams {
			break
		}
		if !paramName.MatchString(name) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = cut(given[name], plugin.MaxParamValue)
	}
	return out
}

// ViewParams are the parameters of the address of a view, as the plugin gets them (ViewRequest.Params): the first
// value of each name that may be one, at most plugin.MaxParams.
func ViewParams(query url.Values) map[string]string {
	given := map[string]string{}
	for name, list := range query {
		if len(list) > 0 {
			given[name] = list[0]
		}
	}
	return params(given)
}

// tone is the tone of a notice: one the protocol knows, plugin.ToneInfo for another.
func tone(given string) string {
	switch given {
	case plugin.ToneSuccess, plugin.ToneWarning, plugin.ToneError:
		return given
	}
	return plugin.ToneInfo
}

// shortText is a text of a line: its spaces collapsed, at most plugin.MaxShortText characters.
func shortText(text string) string {
	return cut(strings.Join(strings.Fields(text), " "), plugin.MaxShortText)
}

// longText is a text of paragraphs: its lines kept, without spaces at either end, at most plugin.MaxText characters.
func longText(text string) string {
	return cut(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), plugin.MaxText)
}

// cut is text cut to at most limit characters, with an ellipsis where it was cut.
func cut(text string, limit int) string {
	text = strings.ToValidUTF8(text, "�")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

// first are the first n of list at most.
func first[T any](list []T, n int) []T {
	return list[:min(len(list), n)]
}
