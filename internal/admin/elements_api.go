package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// POST /_camus/api/elements changes the lists of content elements of a page: insert, remove, move, or change the
// settings of one element; and what the page takes of an area it inherits (hide, show, inherit). It is what direct
// editing in the page uses for everything that is more than a text value (see PATCH /models for those).
//
// A page has areas of elements (see schema.Registry.Areas): "fields.elements", and every other field of type "elements"
// of its type ("fields.sidebar"); the entries of its lists and its objects can have content elements too
// ("fields.committees.2.more", "fields.office.notes"). A list is addressed by its field path: such a list, or a column
// of a "columns" element in it, "fields.elements.2.columns.0.elements" (element 2, column 0). A move can take an
// element into another list (to_list): from one column into another, out of the columns onto the page, into them, into
// another area, or into the elements of another entry. Every
// element of an area that is inherited (schema.FieldDef.Inherit) gets an id where it has none. hide and show take an
// inherited element (id) out of the page or bring it back; inherit (false) takes nothing from the pages above, or
// (true) everything again; they change the metadata "inherit" (schema.InheritMeta). The page keeps its comments: only
// the text of the entries that change is replaced (see replaceListBlock); comments inside them are lost, and the answer
// says so.

type elementsRequest struct {
	Path    string          `json:"path"`    // resource path of the page
	Version string          `json:"version"` // the version the editor saw (conflict detection)
	List    string          `json:"list"`    // field path of the list to change (see listAddress)
	Op      string          `json:"op"`      // insert | remove | move | set | replace | hide | show | inherit
	Index   int             `json:"index"`   // insert: position; remove/move/set: the element
	ToList  string          `json:"to_list"` // move: the list it goes to, addressed as before the move (default: list)
	To      int             `json:"to"`      // move: its position in that list afterwards
	Element json.RawMessage `json:"element"` // insert: the new element (an object with a "type")
	// insert: new elements instead of one, in their order (a list of such objects): the copy of those of a pattern;
	// replace: those that take the place of the element at Index (a pattern detached from the page)
	Elements json.RawMessage `json:"elements"`
	Values   json.RawMessage `json:"values"` // set: {"limit": 5, "title": null} changes or (null) removes settings
	ID       string          `json:"id"`     // hide, show: the inherited element
	// inherit: false takes nothing from the pages above, true everything again
	Inherit *bool `json:"inherit"`
	Draft   bool  `json:"draft"` // change the user's draft of the page, not the page (see drafts_api.go)
}

func (a *API) registerElements(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/elements", a.need(RoleEditor, a.changeElements))
}

func (a *API) changeElements(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in elementsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	resourcePath, err := resource.Clean(in.Path)
	contentSite := a.sites().ForResource(resourcePath)
	if err != nil || !model.IsModelFile(resourcePath) || contentSite == nil {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml page inside a site"))
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	if in.List == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`"list" names the list of elements to change`))
		return
	}

	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	target, err := a.openTarget(r.Context(), who, resourcePath, in.Draft)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if in.Version != "" && target.version != in.Version {
		a.conflictWith(r.Context(), w, resourcePath, target)
		return
	}
	page, err := orderedPage(target.text)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	registry := a.registryOf(r.Context(), contentSite)
	pageType, _ := mapSliceGet(page, "type").(string)
	from, err := elementListPath(in.List, pageType, registry)
	to := from
	if err == nil && in.ToList != "" {
		to, err = elementListPath(in.ToList, pageType, registry)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.Op == "insert" {
		if retired := retiredInserted(in, registry); retired != "" {
			writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf(
				"the element %q is retired: no new ones are added", retired))
			return
		}
	}

	updated, preserved, err := a.applyElementsRequest(target.text, page, from, to, in, registry)
	var problems structureProblems
	switch {
	case errors.As(err, &problems):
		writeJSON(
			w,
			http.StatusUnprocessableEntity,
			map[string]any{
				"error":    "this change would break the structure of the page",
				"problems": []string(problems),
			},
		)
		return
	case errors.Is(err, errWriteElements):
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	case err != nil:
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	version, drafted, err := a.store(r.Context(), resourcePath, target, updated, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(),
		"elements changed",
		"path", resourcePath,
		"list", in.List,
		"op", in.Op,
		"to_list", in.ToList,
		"preserved", preserved,
		"draft", in.Draft,
		"user", who.User,
	)
	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"path":               resourcePath,
			"version":            version,
			"url":                publicURL(contentSite, resourcePath),
			"yaml":               updated,
			"comments_preserved": preserved,
			"draft":              drafted,
		},
	)
}

// structureProblems are what CheckElementStructure finds in a list after a change.
type structureProblems []string

func (p structureProblems) Error() string { return strings.Join(p, "; ") }

// errWriteElements: the new lists cannot be written into the page.
var errWriteElements = errors.New("the elements cannot be changed")

// applyElementsRequest makes the change in the text of the page: the lists of elements, or (hide, show, inherit) what
// the page takes of an area it inherits.
func (a *API) applyElementsRequest(
	text string,
	page yaml.MapSlice,
	from, to listAddress,
	in elementsRequest,
	registry *schema.Registry,
) (string, bool, error) {
	switch in.Op {
	case "hide", "show", "inherit":
		if !from.def.Inherit || len(from.within) > 0 {
			return "", false, fmt.Errorf("the area %q is not inherited", from.field)
		}
		return changeInherit(text, page, from.field, in)
	}
	values, err := changedLists(page, from, to, in)
	if err != nil {
		return "", false, err
	}
	// Structure only: the settings of a new element may still be empty while the page is being edited; publishing
	// checks them.
	for _, address := range []listAddress{from, to} {
		list, _ := elementsAt(values[address.field], address.within)
		problems := schema.CheckElementStructure(genericOf(list), registry.ElementsOf(address.def))
		if len(problems) > 0 {
			return "", false, structureProblems(problems)
		}
	}
	updated, preserved, err := writeAreas(text, page, values)
	if err != nil {
		return "", false, fmt.Errorf("%w: %w", errWriteElements, err)
	}
	return updated, preserved, nil
}

// orderedPage reads the text of a page into its ordered representation.
func orderedPage(text string) (yaml.MapSlice, error) {
	root, err := parseOrdered(text)
	if err != nil {
		return nil, fmt.Errorf("the page cannot be read: %w", err)
	}
	page, ok := root.(yaml.MapSlice)
	if !ok {
		return nil, errors.New("the page is not a mapping")
	}
	return page, nil
}

// listAddress is where a list of elements is: the field of the page it is in (an area such as "elements" or
// "sidebar", or a list of entries or an object with content elements in them), the way from the value of that field
// to the list of the field of type elements (def) that holds it (the index of an entry and the name of a field of it,
// the name of a field of an object, ...; empty for an area), and the way from that list down to the list it names
// (element index, "columns", column index, "elements", ...; empty for that list itself).
type listAddress struct {
	field  string
	within []string
	def    schema.FieldDef
	rest   []string
}

// elementListPath reads the field path of a list of elements of a page of the type pageType: "fields.<area>", a list
// of elements in an entry of a list or in an object ("fields.committees.2.more"), or a list below one of them.
func elementListPath(list, pageType string, registry *schema.Registry) (listAddress, error) {
	path, err := splitPath(list)
	if err != nil || len(path) < 2 || path[0] != "fields" {
		return listAddress{}, fmt.Errorf("%q is not a list of elements", list)
	}
	for _, area := range registry.Areas(pageType) {
		if area.Name == path[1] {
			return listAddress{field: path[1], def: area, rest: path[2:]}, nil
		}
	}
	none := fmt.Errorf("a page of type %q has no list of content elements at %q", pageType, list)
	def, _ := registry.Type(pageType)
	fields := def.Fields
	for at := 1; at < len(path); {
		index := slices.IndexFunc(fields, func(field schema.FieldDef) bool { return field.Name == path[at] })
		if index < 0 {
			return listAddress{}, none
		}
		switch field := fields[index]; {
		case field.Type == "elements" && at > 1:
			return listAddress{field: path[1], within: path[2 : at+1], def: field, rest: path[at+1:]}, nil
		case field.Type == "object":
			fields, at = field.Fields, at+1
		case field.Type == "list" && at+1 < len(path) && isIndex(path[at+1]):
			fields, at = field.Fields, at+2
		default:
			return listAddress{}, none
		}
	}
	return listAddress{}, none
}

// isIndex says whether a step of a field path is the position of an entry of a list.
func isIndex(step string) bool {
	n, err := strconv.Atoi(step)
	return err == nil && n >= 0 && strconv.Itoa(n) == step
}

// changedLists applies the request to the lists of elements it names and returns the new values of the fields of the
// page they are in: one list, or two for a move from one into another (in another area, another entry). The elements
// of an area that is inherited get an id where they have none.
func changedLists(page yaml.MapSlice, from, to listAddress, in elementsRequest) (map[string]any, error) {
	fields, _ := mapSliceGet(page, "fields").(yaml.MapSlice)
	values := map[string]any{}
	change := func(at listAddress, apply func([]any) ([]any, error)) error {
		current, changed := values[at.field]
		if !changed {
			current = mapSliceGet(fields, at.field)
		}
		list, err := elementsAt(current, at.within)
		if err != nil {
			return err
		}
		if list, err = apply(list); err != nil {
			return err
		}
		if at.def.Inherit && len(at.within) == 0 {
			list = withIDs(list)
		}
		values[at.field], err = withElementsAt(current, at.within, list)
		return err
	}
	if from.field == to.field && slices.Equal(from.within, to.within) {
		err := change(from, func(list []any) ([]any, error) { return changedElements(list, from.rest, to.rest, in) })
		return values, err
	}
	if in.Op != "move" {
		return nil, errors.New(`only a move has a "to_list" in another list`)
	}
	var moved any
	err := change(from, func(list []any) ([]any, error) {
		return applyAtList(list, from.rest, func(list []any) ([]any, error) {
			if in.Index >= 0 && in.Index < len(list) {
				moved = list[in.Index]
			}
			return removeElement(in.Index)(list)
		})
	})
	if err != nil {
		return nil, err
	}
	err = change(to, func(list []any) ([]any, error) {
		return applyAtList(list, to.rest, func(list []any) ([]any, error) {
			if in.To < 0 || in.To > len(list) {
				return nil, fmt.Errorf("cannot move element %d to %d in a list of %d", in.Index, in.To, len(list))
			}
			return append(list[:in.To:in.To], append([]any{moved}, list[in.To:]...)...), nil
		})
	})
	return values, err
}

// elementsAt is the list of elements at the way within from the value of a field of the page (see listAddress): the
// value itself for an area, empty where the entry or the object has none yet.
func elementsAt(value any, within []string) ([]any, error) {
	node := value
	for _, step := range within {
		switch typed := node.(type) {
		case yaml.MapSlice:
			node = mapSliceGet(typed, step)
		case []any:
			index, err := strconv.Atoi(step)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, fmt.Errorf("there is no entry %s", step)
			}
			node = typed[index]
		case nil:
			node = nil
		default:
			return nil, fmt.Errorf("%q leads to no list of elements", strings.Join(within, "."))
		}
	}
	switch list := node.(type) {
	case []any:
		return list, nil
	case nil:
		return nil, nil
	}
	return nil, fmt.Errorf("%q is not a list of elements", strings.Join(within, "."))
}

// withElementsAt is the value of a field of the page with list at the way within (see elementsAt); an object the page
// does not have yet begins empty.
func withElementsAt(value any, within []string, list []any) (any, error) {
	if len(within) == 0 {
		return list, nil
	}
	if value == nil {
		value = yaml.MapSlice{}
	}
	changed, ok := setPath(value, within, list)
	if !ok {
		return nil, fmt.Errorf("%q leads to no list of elements", strings.Join(within, "."))
	}
	return changed, nil
}

// withIDs gives every element of the list an id of its own (see schema.ElementIDPattern), right after its type, where
// it has none or one another element before it has already.
func withIDs(list []any) []any {
	taken := map[string]bool{}
	for _, item := range list {
		if element, ok := item.(yaml.MapSlice); ok {
			if id, ok := mapSliceGet(element, "id").(string); ok {
				taken[id] = true
			}
		}
	}
	seen := map[string]bool{}
	out := make([]any, len(list))
	for i, item := range list {
		out[i] = item
		element, ok := item.(yaml.MapSlice)
		if !ok {
			continue
		}
		id, _ := mapSliceGet(element, "id").(string)
		if !schema.ElementIDPattern.MatchString(id) || seen[id] {
			id = schema.NewElementID(taken)
			taken[id] = true
			out[i] = idSecond(mapSliceSet(mapSliceDelete(element, "id"), "id", id))
		}
		seen[id] = true
	}
	return out
}

// idSecond puts the id of an element right after its type.
func idSecond(element yaml.MapSlice) yaml.MapSlice {
	id := mapSliceGet(element, "id")
	rest := mapSliceDelete(typeFirst(element), "id")
	if len(rest) == 0 || rest[0].Key != "type" {
		return append(yaml.MapSlice{{Key: "id", Value: id}}, rest...)
	}
	return append(yaml.MapSlice{rest[0], {Key: "id", Value: id}}, rest[1:]...)
}

// writeAreas writes the new values of the fields with the lists of elements into the text of the page, keeping
// everything else as it is. A file with an unusual layout is written again from its data instead: then its comments
// are lost, and preserved says so.
func writeAreas(text string, page yaml.MapSlice, values map[string]any) (string, bool, error) {
	updated := text
	for _, name := range slices.Sorted(maps.Keys(values)) {
		var err error
		updated, err = replaceListBlock(updated, "fields", name, values[name])
		if errors.Is(err, ErrPatchUnsafe) {
			fields, _ := mapSliceGet(page, "fields").(yaml.MapSlice)
			for _, name := range slices.Sorted(maps.Keys(values)) {
				fields = mapSliceSet(fields, name, values[name])
			}
			data, err := marshalYAML(mapSliceSet(page, "fields", fields))
			return string(data), false, err
		}
		if err != nil {
			return "", false, err
		}
	}
	return updated, true, nil
}

// changeInherit changes what the page takes of the area it inherits (the metadata "inherit"): hide or show an inherited
// element, take nothing (inherit false) or everything again (inherit true, which also forgets what was hidden).
func changeInherit(text string, page yaml.MapSlice, area string, in elementsRequest) (string, bool, error) {
	meta, _ := mapSliceGet(page, "meta").(yaml.MapSlice)
	settings, _ := mapSliceGet(meta, schema.InheritMeta).(yaml.MapSlice)
	next, err := nextInherit(mapSliceGet(settings, area), in)
	if err != nil {
		return "", false, err
	}
	if next == nil {
		settings = mapSliceDelete(settings, area)
	} else {
		settings = mapSliceSet(settings, area, next)
	}
	segs := []string{"meta", schema.InheritMeta}
	if len(settings) == 0 {
		out, err := removeYAML(text, segs)
		if errors.Is(err, ErrPatchUnsafe) {
			out, err = rewriteRemoval(text, segs)
			return out, out == text, err
		}
		return out, true, err
	}
	out, err := replaceListBlock(text, "meta", schema.InheritMeta, settings)
	if errors.Is(err, ErrPatchUnsafe) {
		out, err = rewriteYAML(text, segs, settings)
		return out, false, err
	}
	return out, true, err
}

// nextInherit is the setting of an area after the request, from the current one: nil (everything inherited), false
// (nothing) or {hide: [ids]}.
func nextInherit(current any, in elementsRequest) (any, error) {
	if current == false && in.Op != "inherit" {
		return nil, errors.New("the page takes nothing of this area from the pages above")
	}
	if in.Op == "inherit" {
		if in.Inherit == nil {
			return nil, errors.New(`"inherit" must be true or false`)
		}
		if *in.Inherit {
			return nil, nil
		}
		return false, nil
	}
	if !schema.ElementIDPattern.MatchString(in.ID) {
		return nil, errors.New(`"id" must be the id of an inherited element`)
	}
	var hidden []any
	if setting, ok := current.(yaml.MapSlice); ok {
		hidden, _ = mapSliceGet(setting, "hide").([]any)
	}
	kept := []any{}
	for _, id := range hidden {
		if id != in.ID {
			kept = append(kept, id)
		}
	}
	if in.Op == "hide" {
		kept = append(kept, in.ID)
	}
	if len(kept) == 0 {
		return nil, nil
	}
	return yaml.MapSlice{{Key: "hide", Value: kept}}, nil
}

// registryOf returns the definitions that apply to a site: the core and its extensions (also when the theme cannot be
// loaded), or the core alone when the store fails.
func (a *API) registryOf(ctx context.Context, contentSite *site.Site) *schema.Registry {
	if setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite); err == nil {
		return setup.Registry
	}
	return schema.NewRegistry(schema.Core(), a.languages().Source())
}

// changedElements applies the request to the top list of the page and returns the new top list. from and to are the
// paths of the list it names and of the list a move goes to, below "fields.elements".
func changedElements(top []any, from, to []string, in elementsRequest) ([]any, error) {
	if in.Op == "move" && !slices.Equal(from, to) {
		return moveBetweenLists(top, from, in.Index, to, in.To)
	}
	change, err := elementChange(in)
	if err != nil {
		return nil, err
	}
	return applyAtList(top, from, change)
}

// elementChange turns the request into a function that changes one list of elements.
func elementChange(in elementsRequest) (func([]any) ([]any, error), error) {
	switch in.Op {
	case "insert":
		return insertElement(in)
	case "remove":
		return removeElement(in.Index), nil
	case "move":
		return moveElement(in.Index, in.To), nil
	case "set":
		return setElement(in)
	case "replace":
		return replaceElement(in)
	}
	return nil, errors.New(`"op" must be insert, remove, move, set, replace, hide, show or inherit`)
}

// replaceElement puts the elements of in.Elements in the place of the element at in.Index, in their order: the element
// "pattern" detached from its pattern becomes a copy of the elements of the pattern, which the page changes alone.
func replaceElement(in elementsRequest) (func([]any) ([]any, error), error) {
	insert, err := insertElement(elementsRequest{Index: in.Index + 1, Elements: in.Elements})
	if err != nil || len(in.Elements) == 0 {
		return nil, errors.New(`"elements" must be a list of objects with a "type"`)
	}
	return func(list []any) ([]any, error) {
		if in.Index < 0 || in.Index >= len(list) {
			return nil, fmt.Errorf("there is no element %d", in.Index)
		}
		list, err := insert(list)
		if err != nil {
			return nil, err
		}
		return removeElement(in.Index)(list)
	}, nil
}

// retiredInserted is the type of an element the request inserts that is retired (see schema.TypeDef.Retired): no new
// ones are added, those on the pages stay. "" for none.
func retiredInserted(in elementsRequest, registry *schema.Registry) string {
	inserted := []json.RawMessage{in.Element}
	var list []json.RawMessage
	if len(in.Elements) > 0 && json.Unmarshal(in.Elements, &list) == nil {
		inserted = list
	}
	elements := registry.Elements()
	for _, raw := range inserted {
		var element struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &element) == nil && elements[element.Type].Retired {
			return element.Type
		}
	}
	return ""
}

// insertElement inserts in.Element at in.Index, or the elements of in.Elements there, in their order.
func insertElement(in elementsRequest) (func([]any) ([]any, error), error) {
	value, err := decodeJSON(in.Element)
	elements := []any{value}
	if len(in.Elements) > 0 {
		value, err = decodeJSON(in.Elements)
		elements, _ = value.([]any)
	}
	var inserted []any
	for _, item := range elements {
		if element, ok := item.(yaml.MapSlice); ok && err == nil {
			inserted = append(inserted, syncColumnsOrdered(typeFirst(element)))
		}
	}
	if len(inserted) == 0 || len(inserted) != len(elements) {
		return nil, errors.New(`"element" must be an object with a "type", "elements" a list of them`)
	}
	return func(list []any) ([]any, error) {
		if in.Index < 0 || in.Index > len(list) {
			return nil, fmt.Errorf("index %d is outside the list (0 to %d)", in.Index, len(list))
		}
		return append(list[:in.Index:in.Index], append(inserted, list[in.Index:]...)...), nil
	}, nil
}

// removeElement removes the element at index.
func removeElement(index int) func([]any) ([]any, error) {
	return func(list []any) ([]any, error) {
		if index < 0 || index >= len(list) {
			return nil, fmt.Errorf("there is no element %d", index)
		}
		return append(list[:index:index], list[index+1:]...), nil
	}
}

// moveElement moves the element at index to the place to.
func moveElement(index, to int) func([]any) ([]any, error) {
	return func(list []any) ([]any, error) {
		if index < 0 || index >= len(list) || to < 0 || to >= len(list) {
			return nil, fmt.Errorf("cannot move element %d to %d in a list of %d", index, to, len(list))
		}
		moved := list[index]
		rest := append(list[:index:index], list[index+1:]...)
		return append(rest[:to:to], append([]any{moved}, rest[to:]...)...), nil
	}
}

// moveBetweenLists takes the element at index out of the list from and puts it into the list to, where it gets the
// position at. Both lists are addressed as they are before the move: when to lies inside a later element of from, that
// element moves up by one once the moved one has left, and so does the address. An element cannot move into itself.
func moveBetweenLists(top []any, from []string, index int, to []string, at int) ([]any, error) {
	var moved any
	top, err := applyAtList(top, from, func(list []any) ([]any, error) {
		if index >= 0 && index < len(list) {
			moved = list[index]
		}
		return removeElement(index)(list)
	})
	if err != nil {
		return nil, err
	}
	if len(to) > len(from) && slices.Equal(to[:len(from)], from) {
		if inside, err := strconv.Atoi(to[len(from)]); err == nil {
			switch {
			case inside == index:
				return nil, errors.New("an element cannot move into itself")
			case inside > index:
				to = slices.Clone(to)
				to[len(from)] = strconv.Itoa(inside - 1)
			}
		}
	}
	return applyAtList(top, to, func(list []any) ([]any, error) {
		if at < 0 || at > len(list) {
			return nil, fmt.Errorf("cannot move element %d to %d in a list of %d", index, at, len(list))
		}
		return append(list[:at:at], append([]any{moved}, list[at:]...)...), nil
	})
}

// setElement changes settings of the element at in.Index: in.Values sets them, or removes those that are null.
func setElement(in elementsRequest) (func([]any) ([]any, error), error) {
	values, err := decodeJSON(in.Values)
	settings, ok := values.(yaml.MapSlice)
	if err != nil || !ok || len(settings) == 0 {
		return nil, errors.New(`"values" must be an object with at least one setting`)
	}
	return func(list []any) ([]any, error) {
		if in.Index < 0 || in.Index >= len(list) {
			return nil, fmt.Errorf("there is no element %d", in.Index)
		}
		element, ok := list[in.Index].(yaml.MapSlice)
		if !ok {
			return nil, fmt.Errorf("element %d is not an object", in.Index)
		}
		element, err := applySettings(element, settings)
		if err != nil {
			return nil, err
		}
		changed := append([]any{}, list...)
		changed[in.Index] = syncColumnsOrdered(element)
		return changed, nil
	}, nil
}

// applySettings sets the settings of an element, and removes those whose value is null. The type cannot change.
func applySettings(element, settings yaml.MapSlice) (yaml.MapSlice, error) {
	for _, pair := range settings {
		key, _ := pair.Key.(string)
		if key == "" || key == "type" {
			return nil, errors.New("the type of an element cannot be changed")
		}
		if pair.Value == nil {
			element = mapSliceDelete(element, key)
		} else {
			element = mapSliceSet(element, key, pair.Value)
		}
	}
	return element, nil
}

// applyAtList walks from the top list down the path (element index, "columns", column index, "elements", ...) and
// applies change to the list it ends at; it returns the new top list. An empty path means the top list itself.
func applyAtList(list []any, path []string, change func([]any) ([]any, error)) ([]any, error) {
	if len(path) == 0 {
		return change(list)
	}
	if len(path) < 4 || path[1] != "columns" || path[3] != "elements" {
		return nil, fmt.Errorf("%q is not a list of elements", strings.Join(path, "."))
	}
	elementIndex, err1 := strconv.Atoi(path[0])
	columnIndex, err2 := strconv.Atoi(path[2])
	if err1 != nil || err2 != nil || elementIndex < 0 || elementIndex >= len(list) {
		return nil, fmt.Errorf("there is no element %q", path[0])
	}
	element, ok := list[elementIndex].(yaml.MapSlice)
	if !ok {
		return nil, fmt.Errorf("element %d is not an object", elementIndex)
	}
	columns, _ := mapSliceGet(element, "columns").([]any)
	if columnIndex < 0 || columnIndex >= len(columns) {
		return nil, fmt.Errorf("element %d has no column %d", elementIndex, columnIndex)
	}
	column, ok := columns[columnIndex].(yaml.MapSlice)
	if !ok {
		return nil, fmt.Errorf("column %d is not an object", columnIndex)
	}
	inner, _ := mapSliceGet(column, "elements").([]any)
	changed, err := applyAtList(inner, path[4:], change)
	if err != nil {
		return nil, err
	}
	newColumns := append([]any{}, columns...)
	newColumns[columnIndex] = mapSliceSet(column, "elements", changed)
	newList := append([]any{}, list...)
	newList[elementIndex] = mapSliceSet(element, "columns", newColumns)
	return newList, nil
}

// typeFirst moves the "type" key to the front, where everybody expects it in a page.
func typeFirst(element yaml.MapSlice) yaml.MapSlice {
	typ := mapSliceGet(element, "type")
	if typ == nil {
		return element
	}
	return append(yaml.MapSlice{{Key: "type", Value: typ}}, mapSliceDelete(element, "type")...)
}

// syncColumnsOrdered makes the columns of a "columns" element match its layout: missing ones are added (empty), and
// when there are fewer in the new layout the surplus elements move into the last remaining column, so a change of
// layout never loses content. Other elements are returned unchanged.
func syncColumnsOrdered(element yaml.MapSlice) yaml.MapSlice {
	if typ, _ := mapSliceGet(element, "type").(string); typ != "columns" {
		return element
	}
	layout, _ := mapSliceGet(element, "layout").(string)
	want := len(schema.ColumnWeights(layout))
	stored, _ := mapSliceGet(element, "columns").([]any)
	columns := make([]yaml.MapSlice, 0, want)
	for _, raw := range stored {
		column, ok := raw.(yaml.MapSlice)
		if !ok {
			column = yaml.MapSlice{{Key: "elements", Value: []any{}}}
		}
		columns = append(columns, column)
	}
	for len(columns) < want {
		columns = append(columns, yaml.MapSlice{{Key: "elements", Value: []any{}}})
	}
	for len(columns) > want {
		surplus, _ := mapSliceGet(columns[len(columns)-1], "elements").([]any)
		columns = columns[:len(columns)-1]
		last := columns[len(columns)-1]
		existing, _ := mapSliceGet(last, "elements").([]any)
		columns[len(columns)-1] = mapSliceSet(last, "elements", append(append([]any{}, existing...), surplus...))
	}
	out := make([]any, len(columns))
	for i, column := range columns {
		out[i] = column
	}
	return mapSliceSet(element, "columns", out)
}

// genericOf turns the ordered representation into plain maps and lists, which is what the checks in package theme read.
func genericOf(value any) any {
	data, err := marshalYAML(value)
	if err != nil {
		return nil
	}
	var out any
	if yaml.Unmarshal(data, &out) != nil {
		return nil
	}
	return out
}

// ---- small helpers for yaml.MapSlice (an ordered mapping) --------------------------------------------

func mapSliceGet(m yaml.MapSlice, key string) any {
	for _, item := range m {
		if item.Key == key {
			return item.Value
		}
	}
	return nil
}

// mapSliceSet returns m with key set to value: replaced in place if present (keeping the order), otherwise appended.
func mapSliceSet(m yaml.MapSlice, key string, value any) yaml.MapSlice {
	out := append(yaml.MapSlice{}, m...)
	for i, item := range out {
		if item.Key == key {
			out[i].Value = value
			return out
		}
	}
	return append(out, yaml.MapItem{Key: key, Value: value})
}

func mapSliceDelete(m yaml.MapSlice, key string) yaml.MapSlice {
	out := make(yaml.MapSlice, 0, len(m))
	for _, item := range m {
		if item.Key != key {
			out = append(out, item)
		}
	}
	return out
}
