package render

import (
	"bytes"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Fields shows the fields of a page by their kind, for a type that has no view of its own: the fallback view of a
// theme (default.full) calls it, and so a type an extension defines without a view, or one made in the editorial UI,
// shows what its pages hold in every theme, without a template that names its fields:
//
//	{{.Env.Fields .Model}}                  every field of the type
//	{{.Env.Fields .Model "teaser" "body"}}  every field but those the template shows itself
//
// The fields come in the order of the definition of the type. The short values (a text, a number, a date, a date with
// a time, a time of day, a choice, yes or no, tags, an e-mail address and a phone number, which link to writing and
// calling, a color with a swatch of it) that follow one another are shown together, as facts with their labels; a
// text of several lines as a paragraph, running text as running text, an image as a picture, a link as a button with
// the label of the field, a list of references as their cards, a list of entries as cards or as a table (see
// ShownField.Entries). Each of these groups has a template of its own, field-<group>.gohtml (facts, textarea, blocks,
// image, url, references, list): the theme's, otherwise the built-in theme's, so a theme changes the look of one
// without the others (see FieldData). The areas of content elements are left out
// (a template shows them with Env.Elements), and so are what a visitor has no use for: a folder, a focal point, an
// aspect ratio, the rule of a recurring event and the notes on its dates; and a text named after an image of the type
// with "_alt" (image_alt), which is the description of that image. An empty field is left out, but while the page is
// edited directly, where it is shown with a placeholder so that it can be filled in place. A type without a definition
// has its fields shown by what they hold (see guessedFields).
func (e *Env) Fields(pageModel *model.Model, leaveOut ...string) (template.HTML, error) {
	e.fieldsShown = true
	if pageModel == nil {
		return "", nil
	}
	fields := guessedFields(pageModel)
	if def, ok := e.registry().Type(pageModel.Type); ok {
		fields = def.Fields
	}
	return e.showFields(pageModel, fields, func(field schema.FieldDef) bool {
		return !slices.Contains(leaveOut, field.Name)
	}), nil
}

// AddedFields shows the fields that extensions made in the editorial UI add to the type of a page (a ticket link to an
// event, say: schema.FieldDef.ByKind), by their kind as Fields shows them, since no view of the type knows them. A view
// calls it where they belong:
//
//	{{.Env.AddedFields .Model}}
//
// A view of a page ("full") that calls neither this nor Fields gets them after its content (see addedAfter), so that
// they are on the page in every theme.
func (e *Env) AddedFields(pageModel *model.Model) (template.HTML, error) {
	e.fieldsShown = true
	if pageModel == nil {
		return "", nil
	}
	def, ok := e.registry().Type(pageModel.Type)
	if !ok {
		return "", nil
	}
	return e.showFields(pageModel, def.Fields, func(field schema.FieldDef) bool { return field.ByKind }), nil
}

// addedAfter is what the view of a page that did not show the fields added by extensions made in the editorial UI gets
// after its content: those fields, as AddedFields shows them, in a column as wide as text; nothing where the type has
// none or the view showed them.
func (e *Env) addedAfter(pageModel *model.Model) string {
	if e.fieldsShown {
		return ""
	}
	added, err := e.AddedFields(pageModel)
	if err != nil || strings.TrimSpace(string(added)) == "" {
		return ""
	}
	return `<div class="camus-added-fields" style="max-width:46rem;margin:0 auto 2rem;padding:0 1rem">` +
		string(added) + `</div>`
}

// FieldData is the data of a template field-<group>.gohtml (see Env.Fields): one field, or for the group "facts" the
// short values that follow one another.
type FieldData struct {
	Env      *Env
	Model    *model.Model // the page the field belongs to
	Field    ShownField   // the field (every group but facts)
	Facts    []ShownField // the short values (the group facts)
	Site     *site.Site
	Settings map[string]any
	Config   map[string]any
	Theme    *theme.Manifest
}

// ShownField is a field as Env.Fields shows it, with what its template needs ready: its label in the language of the
// page, its value as text, and its mark for direct editing.
type ShownField struct {
	Name string // its name in the page: "location"
	// Kind is its type in the definition: text, textarea, blocks, date, datetime, time, number, range, select, boolean,
	// tags, email, phone, color, url, image, references, referring (the pages that name this one, shown as references
	// are), list, object, or elements (in an entry or an object only).
	Kind  string
	Label string // its label, translated into the language of the page
	Value any    // its value as the page holds it; nil for an empty field
	// Text is the value as a visitor reads it: a date written out ("24 October 2026"), with its time for a date with a
	// time, a time of day as the language writes it ("7:30 pm"), the label of a choice (those of a choice of several
	// separated by commas), yes or no, tags separated by commas, a number as it is, a link without its scheme, an
	// e-mail address, a phone number and a color (#1d5fa8) as they are.
	Text string
	Time string // for a date, a date with a time and a time of day: the value for <time datetime="…">
	// Fill, for a range, is how far its value lies between its smallest and its largest value, as a width of CSS
	// ("70%"), for a bar beside the number.
	Fill string
	// Href, for a link, is the address it leads to (a page or a file of the site for ref:/…); for an e-mail address
	// and a phone number the link that writes to it or calls it (mailto:…, tel:+4930…). Only an address of the site,
	// of the web, of e-mail or of a phone (see linkable) is one; anything else leaves it empty.
	Href template.URL
	Alt  string // for an image: its description (the field <name>_alt of the page, else that of the medium)
	// Path is its path in the model ("fields.location"), for Env.ListItem on the entries of references; empty for a
	// field "referring", whose entries are in other pages
	Path string
	// Edit marks it for direct editing (see Env.Field), with the placeholder of an empty field; empty outside it.
	Edit  template.HTMLAttr
	Empty bool // the page has no value in it (shown only while editing)
	// Entries, of a list of entries, are its entries, each with its fields as ShownFields. Table: none of its fields
	// is more than a short value or a link, so that the entries fit in the rows of a table, under Columns, the labels
	// of the fields; otherwise they are cards, each with its image and its first text as its heading.
	Entries []ShownEntry
	Table   bool
	Columns []string
	// Nested: the list or the object is in an entry of a list or in an object. HTML is a nested list as the template
	// of lists shows it (field-list.gohtml), for the entry to show, the fields of an object as those of a page are
	// shown, for the template of objects (field-object.gohtml), and content elements as their templates show them
	// (see Env.Elements), for the template of elements (field-elements.gohtml) and the entry; Edit is then the mark of
	// their list (see Env.ElementList).
	Nested bool
	HTML   template.HTML
	// Links, of a list of references, are the pages and files it names, each with its address and its title (the
	// name of a file), where they are there; an entry of a list shows them so rather than as cards.
	Links []ShownLink
}

// ShownLink is a page or a file a list of references names (see ShownField.Links).
type ShownLink struct {
	Href string
	Text string
}

// ShownEntry is an entry of a list of entries as Env.Fields shows it (see ShownField.Entries).
type ShownEntry struct {
	ID   string
	Path string            // its path in the model: "fields.members.2"
	Item template.HTMLAttr // its mark for direct editing (see Env.ListItem); empty outside it
	// Image is the first image of the entry and Title its first text, the picture and the heading of a card; Fields
	// are its other fields, Cells all of them for the row of a table. A field that is empty is left out of Fields,
	// but while the page is edited directly.
	Image  *ShownField
	Title  *ShownField
	Fields []ShownField
	Cells  []ShownField
}

// fieldGroups says which template shows a field of each type; a type it does not name is not shown. The short values
// share the template facts.
var fieldGroups = map[string]string{
	"text": "facts", "number": "facts", "range": "facts", "date": "facts", "datetime": "facts", "time": "facts",
	"select": "facts", "boolean": "facts", "tags": "facts", "email": "facts", "phone": "facts", "color": "facts",
	"textarea": "textarea", "blocks": "blocks", "image": "image", "url": "url", "references": "references",
	"referring": "references", "list": "list", "object": "object", "elements": "elements",
}

// editKinds is the kind of mark for direct editing (see Env.Field) each type of field gets.
var editKinds = map[string]string{
	"text": "text", "textarea": "plain", "blocks": "blocks", "image": "image", "select": "select", "date": "date",
	"datetime": "datetime", "url": "url", "references": "references", "number": "value", "range": "value",
	"boolean": "value",
	"tags":    "value", "list": "list", "time": "value", "email": "value", "phone": "value", "color": "value",
}

// editKindOf is the kind of mark for direct editing a field gets (see editKinds): a choice of several is edited in the
// small form of a value, with a box to tick for each option.
func editKindOf(field schema.FieldDef) string {
	if field.Type == "select" && field.Multiple {
		return "value"
	}
	return editKinds[field.Type]
}

// showFields shows the fields of fields that show says to show (see Env.Fields), each group with its template.
func (e *Env) showFields(
	pageModel *model.Model, fields []schema.FieldDef, show func(schema.FieldDef) bool,
) template.HTML {
	editing := e.Edit && pageModel == e.shownPage
	return e.showValues(pageModel, fields, pageModel.Fields, "fields.", show, editing)
}

// showValues shows the fields of fields that show says to show with their values (those of the page, or of an object
// in it), each group with its template; prefix is the path of values in the model ("fields.", "fields.office.").
func (e *Env) showValues(
	pageModel *model.Model, fields []schema.FieldDef, values map[string]any, prefix string,
	show func(schema.FieldDef) bool, editing bool,
) template.HTML {
	images := map[string]bool{}
	for _, field := range fields {
		if field.Type == "image" {
			images[field.Name] = true
		}
	}
	var out bytes.Buffer
	var facts []ShownField
	flush := func() {
		if len(facts) > 0 {
			out.WriteString(e.fieldGroup(pageModel, "facts", FieldData{Facts: facts}))
			facts = nil
		}
	}
	for _, field := range fields {
		group := fieldGroups[field.Type]
		isAlt := field.Type == "text" && images[strings.TrimSuffix(field.Name, "_alt")] &&
			strings.HasSuffix(field.Name, "_alt")
		// a field whose condition the page does not meet is not shown (see schema.FieldDef.Shown); the areas of
		// content elements of the page the theme shows where its layout says (see Env.Area), those in an object here
		isArea := field.Type == "elements" && prefix == "fields."
		if group == "" || isAlt || isArea || !show(field) || !field.Shown(values) {
			continue
		}
		shown := e.shownValue(pageModel, field, prefix+field.Name, values, editing)
		// the pages that name this one are changed in their own pages, not in this one: none, nothing to edit here
		if shown.Empty && (!editing || field.Type == "referring") {
			continue
		}
		if group == "facts" {
			facts = append(facts, shown)
			continue
		}
		flush()
		out.WriteString(e.fieldGroup(pageModel, group, FieldData{Field: shown}))
	}
	flush()
	return template.HTML(out.String()) //nolint:gosec // G203: the output comes from html/template, already escaped
}

// fieldGroup renders one group of fields with its template; one that fails is left out and logged, as an element is:
// a field must not take the page down.
func (e *Env) fieldGroup(pageModel *model.Model, group string, data FieldData) string {
	tpl := e.Theme.FieldTemplate(group)
	if tpl == nil {
		return ""
	}
	data.Env, data.Model, data.Site, data.Settings = e, pageModel, e.Site, e.Settings
	data.Config, data.Theme = e.Theme.Manifest.Config, e.Theme.Manifest
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		slog.Warn("fields could not be rendered and were left out", "site", e.Site.Name, "page", pageModel.Path,
			"group", group, "err", err)
		return ""
	}
	return buf.String()
}

// shownValue prepares the field of the values of the page, of an entry of a list or of an object in it (values) at
// fieldPath.
func (e *Env) shownValue(
	pageModel *model.Model, field schema.FieldDef, fieldPath string, values map[string]any, editing bool,
) ShownField {
	value := values[field.Name]
	if field.Type == "referring" {
		value = e.referringRefs(pageModel, field)
	}
	label := field.Label
	if label == "" {
		label = field.Name
	}
	shown := ShownField{
		Name: field.Name, Kind: field.Type, Label: e.T(label), Value: value, Path: fieldPath,
		Empty: isEmptyValue(value),
	}
	if shown.Empty {
		shown.Value = nil
	} else {
		e.describeValue(field, values, &shown)
	}
	switch {
	case field.Type == "object":
		// an object carries no mark of its own: its fields do (see shownObject)
		e.shownObject(pageModel, field, &shown, editing)
	case field.Type == "elements":
		// the elements carry marks of their own, their list that of a list of elements (see shownElements)
		e.shownElements(pageModel, &shown, editing)
	case field.Type == "referring":
		// no mark, nor for its entries (no path for Env.ListItem): the references are in the pages that name this
		// one, which the form of the page changes
		shown.Path = ""
	case editing:
		// a fact stands beside its label, so its placeholder only says that something goes there; the others say
		// what, in the language of the editorial UI (see translatePlaceholders in inline/core.js); a placeholder of
		// the field's own is said as it is, translated as a text of its type
		placeholder := label + " …"
		switch {
		case field.Placeholder != "":
			placeholder = field.Placeholder
		case fieldGroups[field.Type] == "facts":
			placeholder = "…"
		}
		shown.Edit = e.Field(shown.Path, editKindOf(field), placeholder)
	case e.marks && pageModel == e.shownPage:
		shown.Edit = e.Field(shown.Path, editKindOf(field))
	}
	if field.Type == "list" {
		e.shownEntries(pageModel, field, &shown, editing)
	}
	return shown
}

// shownObject prepares an object (see schema/object.go): its fields shown as those of the page are, in HTML, which an
// object in an entry of a list or in another object (Nested) shows below its label.
func (e *Env) shownObject(pageModel *model.Model, field schema.FieldDef, shown *ShownField, editing bool) {
	values, _ := shown.Value.(map[string]any)
	all := func(schema.FieldDef) bool { return true }
	shown.Nested = strings.Count(shown.Path, ".") > 1
	shown.HTML = e.showValues(pageModel, field.Fields, values, shown.Path+".", all, editing)
}

// shownElements prepares content elements in an entry of a list or in an object: their HTML as Env.Elements renders
// them, each with its path in the page for the editing marks, and the mark of their list (see Env.ElementList), with
// which the editor adds elements to it. Those of another page than the one being edited, which a card shows, say,
// carry no marks, nor do those of the original a translation shows where it has none of its own yet (see
// ownElementPath): neither they nor their fields are in its file.
func (e *Env) shownElements(pageModel *model.Model, shown *ShownField, editing bool) {
	shown.Nested = true
	env := e
	if _, own := e.ownElementPath(shown.Path); pageModel != e.shownPage || !own {
		plain := *e
		plain.Edit, plain.marks = false, false
		env = &plain
	}
	shown.HTML, _ = env.Elements(shown.Value, shown.Path) // Elements reports no error: a broken element is left out
	if editing && env == e {
		shown.Edit = e.ElementList(shown.Path)
	}
}

// urlPrefix is what a link begins with that a visitor need not read: "https://", "mailto:", "tel:", "ref:".
var urlPrefix = regexp.MustCompile(`^(https?://(www\.)?|mailto:|tel:|ref:)`)

// shownEntries prepares the entries of a list of entries (see ShownField.Entries), and in an entry of a list the HTML
// of the list with the template of lists, a list nested in an entry being shown there.
func (e *Env) shownEntries(pageModel *model.Model, field schema.FieldDef, shown *ShownField, editing bool) {
	shown.Table = true
	for _, entryField := range field.Fields {
		shown.Table = shown.Table && (fieldGroups[entryField.Type] == "facts" || entryField.Type == "url")
		label := entryField.Label
		if label == "" {
			label = entryField.Name
		}
		shown.Columns = append(shown.Columns, e.T(label))
	}
	items, _ := shown.Value.([]any)
	for i, item := range items {
		values, _ := item.(map[string]any)
		entry := ShownEntry{Path: shown.Path + "." + strconv.Itoa(i)}
		entry.ID, _ = values["id"].(string)
		if editing || e.marks && pageModel == e.shownPage {
			entry.Item = e.ListItem(shown.Path, i)
		}
		for _, entryField := range field.Fields {
			if !entryField.Shown(values) { // an empty cell, so that the columns of a table stay in place
				entry.Cells = append(entry.Cells, ShownField{Name: entryField.Name, Kind: entryField.Type, Empty: true})
				continue
			}
			value := e.shownValue(pageModel, entryField, entry.Path+"."+entryField.Name, values, editing)
			entry.Cells = append(entry.Cells, value)
			switch {
			case value.Empty && !editing:
			case entryField.Type == "image" && entry.Image == nil:
				entry.Image = &value
			case entryField.Type == "text" && entry.Title == nil:
				entry.Title = &value
			default:
				entry.Fields = append(entry.Fields, value)
			}
		}
		shown.Entries = append(shown.Entries, entry)
	}
	if shown.Nested = strings.Count(shown.Path, ".") > 1; shown.Nested {
		shown.HTML = template.HTML(e.fieldGroup(pageModel, "list", FieldData{Field: *shown})) //nolint:gosec // G203
	}
}

// describeValue fills in what a visitor reads of a value that is not empty: its text, its time, its address, the
// description of its image (the value of the field named after it with "_alt" beside it in values).
func (e *Env) describeValue(field schema.FieldDef, values map[string]any, shown *ShownField) {
	value := shown.Value
	switch field.Type {
	case "date":
		shown.Text, shown.Time = e.Fmt("long", value), e.Fmt("iso", value)
	case "datetime":
		shown.Text, shown.Time = e.Fmt("long", value), e.Fmt("iso", value)
		if clock := e.Fmt("clock", value); clock != "" {
			shown.Text += ", " + clock
		}
	case "select":
		shown.Text = e.choiceText(field, value)
	case "time":
		shown.Text, shown.Time = e.Fmt("clock", value), strings.TrimSpace(fmt.Sprint(value))
	case "email":
		shown.Text = strings.TrimSpace(fmt.Sprint(value))
		shown.Href = linkable("mailto:" + shown.Text)
	case "phone":
		shown.Text = strings.TrimSpace(fmt.Sprint(value))
		shown.Href = linkable("tel:" + dialed(shown.Text))
	case "boolean":
		shown.Text = e.T("No")
		if value == true {
			shown.Text = e.T("Yes")
		}
	case "tags":
		shown.Text = tagsText(value)
	case "number":
		shown.Text = numberText(value)
	case "range":
		shown.Text = numberText(value)
		if fraction, ok := field.Fraction(value); ok {
			shown.Fill = strconv.FormatFloat(math.Round(fraction*1000)/10, 'f', -1, 64) + "%"
		}
	case "url":
		target := strings.TrimSpace(fmt.Sprint(value))
		shown.Text = strings.TrimSuffix(urlPrefix.ReplaceAllString(target, ""), "/")
		if strings.HasPrefix(target, "ref:") {
			target = e.URL(target)
			if target == "" {
				target = e.MediaURL(fmt.Sprint(value))
			}
		}
		shown.Href = linkable(target)
	case "image":
		shown.Alt = e.AltText(value, values[field.Name+"_alt"])
	case "references", "referring":
		shown.Links = e.links(value)
	case "list", "object", "elements":
	default:
		shown.Text = fmt.Sprint(value)
	}
}

// choiceText is a choice as a visitor reads it: the label of its option in the language of the page, or the option
// where it has none; those of a choice of several separated by commas.
func (e *Env) choiceText(field schema.FieldDef, value any) string {
	chosen, several := value.([]any)
	if !several {
		chosen = []any{value}
	}
	texts := make([]string, 0, len(chosen))
	for _, item := range chosen {
		text := fmt.Sprint(item)
		if label, ok := field.Labels[text]; ok && label != "" {
			text = e.T(label)
		}
		texts = append(texts, text)
	}
	return strings.Join(texts, ", ")
}

// linkable is an address a link of a field may lead to, for the template as it is: one of the site (beginning with
// "/"), of the web, of e-mail or of a phone. html/template would refuse a tel: link of its own; an address of any
// other scheme (javascript:, data:) gives none, which a check at publish refuses anyway (schema.checkURL).
func linkable(address string) template.URL {
	scheme, _, hasScheme := strings.Cut(address, ":")
	switch {
	case strings.HasPrefix(address, "/") && !strings.HasPrefix(address, "//"),
		hasScheme && slices.Contains([]string{"http", "https", "mailto", "tel"}, strings.ToLower(scheme)) &&
			!strings.ContainsAny(address, " \t\n\"'<>"):
		return template.URL(address) //nolint:gosec // G203: only the schemes above, without spaces or quotes
	}
	return ""
}

// dialed is a phone number as a link dials it (tel:): its digits, with the + it begins with. A number with the code
// of its country leaves out the (0) that is dialed within the country only: +49 (0)30 is dialed +4930.
func dialed(number string) string {
	if strings.HasPrefix(number, "+") {
		number = strings.ReplaceAll(number, "(0)", "")
	}
	var out strings.Builder
	for i, char := range number {
		if char >= '0' && char <= '9' || char == '+' && i == 0 {
			out.WriteRune(char)
		}
	}
	return out.String()
}

// LinkOf is the address a link of a content element leads to, for the value of a field of type url: a page or a file
// of the site (ref:/…, "" where it is not there), a web address, mailto:… or tel:…; "" for anything else. The template
// writes <a href="{{.Env.LinkOf .Element.link}}">.
func (e *Env) LinkOf(value any) template.URL {
	target := strings.TrimSpace(fmt.Sprint(value))
	if value == nil || target == "" {
		return ""
	}
	if strings.HasPrefix(target, "ref:") {
		if page := e.URL(target); page != "" {
			return linkable(page)
		}
		return linkable(e.MediaURL(target))
	}
	return linkable(target)
}

// MailLink is the link that writes an e-mail to an address (mailto:), "" for none.
func (e *Env) MailLink(address any) template.URL {
	text := strings.TrimSpace(fmt.Sprint(address))
	if address == nil || !strings.Contains(text, "@") {
		return ""
	}
	return linkable("mailto:" + text)
}

// PhoneLink is the link that dials a phone number (tel:, its digits), "" for one without digits.
func (e *Env) PhoneLink(number any) template.URL {
	digits := dialed(strings.TrimSpace(fmt.Sprint(number)))
	if number == nil || strings.Trim(digits, "+") == "" {
		return ""
	}
	return linkable("tel:" + digits)
}

// links are the pages and files a list of references names that are there, as links (see ShownField.Links).
func (e *Env) links(value any) []ShownLink {
	refs, _ := value.([]any)
	var out []ShownLink
	for _, item := range refs {
		ref, _ := item.(string)
		if href := e.URL(ref); href != "" {
			title := path.Base(strings.TrimPrefix(ref, "ref:"))
			if pageModel, err := e.resolve(ref); err == nil && pageModel.Title != "" {
				title = pageModel.Title
			}
			out = append(out, ShownLink{Href: href, Text: title})
		} else if href := e.MediaURL(ref); href != "" {
			out = append(out, ShownLink{Href: href, Text: path.Base(href)})
		}
	}
	return out
}

// guessedFields describes the fields of a page whose type has no definition by what they hold, so that Env.Fields shows
// them all the same: running text in body, a text of several lines (and the short description, teaser), an image
// (image, or a file of the media), a link, yes or no, a number, tags, a short text. They come in the order a page
// usually has them: the short description and the image first, the text last, the others by name between them; what is
// none of these (a list of content elements, a map) is left out.
func guessedFields(pageModel *model.Model) []schema.FieldDef {
	var fields []schema.FieldDef
	for name, value := range pageModel.Fields {
		if kind := guessedKind(name, value); kind != "" {
			fields = append(fields, schema.FieldDef{Name: name, Type: kind})
		}
	}
	rank := map[string]int{"teaser": 0, "image": 1, "body": 3}
	rankOf := func(name string) int {
		if place, ok := rank[name]; ok {
			return place
		}
		return 2
	}
	slices.SortFunc(fields, func(a, b schema.FieldDef) int {
		if byRank := rankOf(a.Name) - rankOf(b.Name); byRank != 0 {
			return byRank
		}
		return strings.Compare(a.Name, b.Name)
	})
	return fields
}

// guessedKind is the type of field a value of a page without a definition looks like (see guessedFields); "" for one
// that is none of them.
func guessedKind(name string, value any) string {
	switch typed := value.(type) {
	case bool:
		return "boolean"
	case int, int64, uint64, float64:
		return "number"
	case string:
		text := strings.TrimSpace(typed)
		switch {
		case name == "body":
			return "blocks"
		case name == "image" || strings.HasPrefix(text, "ref:/media/") || strings.HasPrefix(text, "lib:/media/"):
			return "image"
		case name == "teaser" || strings.Contains(text, "\n"):
			return "textarea"
		case strings.HasPrefix(text, "https://") || strings.HasPrefix(text, "http://") ||
			strings.HasPrefix(text, "mailto:") || strings.HasPrefix(text, "tel:") || strings.HasPrefix(text, "ref:/"):
			return "url"
		}
		return "text"
	case []any:
		for _, entry := range typed {
			if _, isText := entry.(string); !isText {
				return ""
			}
		}
		return "tags"
	}
	return ""
}

// tagsText writes tags separated by commas: a list as tags are written, or a text as a page may have it (a value of a
// type without a definition).
func tagsText(value any) string {
	list, ok := value.([]any)
	if !ok {
		return fmt.Sprint(value)
	}
	tags := make([]string, 0, len(list))
	for _, tag := range list {
		if text := strings.TrimSpace(fmt.Sprint(tag)); text != "" {
			tags = append(tags, text)
		}
	}
	return strings.Join(tags, ", ")
}

// numberText writes a number without the zeros a float of YAML would give it (3 rather than 3.000000).
func numberText(value any) string {
	if number, ok := value.(float64); ok {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

// isEmptyValue reports whether a field holds nothing to show: no value, an empty text or an empty list. A boolean
// false and a number 0 are values.
func isEmptyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any: // an object none of whose fields has a value
		for _, inner := range typed {
			if !isEmptyValue(inner) {
				return false
			}
		}
		return true
	}
	return false
}
