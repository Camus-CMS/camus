package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// The other end of references (see schema/referring.go): the pages that name a page in a field of references, which a
// field "referring" of its type shows, and which the editor of the page changes there.
//
//	GET  /_camus/api/referring?path=&field=                    the pages that name the page that who sees
//	POST /_camus/api/referring {"path", "field", "add"|"remove"}  another page names it in that field, or no longer
//
// The references stay where they are written, in the pages that name the other: adding and removing change those
// pages and save them at once, with the rights to write them, as a move that updates the references does; their
// drafts merge with it as with any other save. The page itself is not changed. A translation shares the pages that
// name its original, as it shares its references: it shows them, and changes none.

// registerReferring adds the routes of the other end of references.
func (a *API) registerReferring(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/referring", a.need(RoleEditor, a.referringList))
	mux.HandleFunc("POST /_camus/api/referring", a.need(RoleEditor, a.changeReferring))
}

// referringOfType is the field of references a field "referring" is the other end of, as the editor shows it.
type referringOfType struct {
	Type      string   `json:"type"`       // the type of the pages that name it: "session"
	TypeTitle string   `json:"type_title"` // its title: "Session"
	Field     string   `json:"field"`      // their field: "speakers"
	Label     string   `json:"label"`      // its label: "Speakers"
	Max       *float64 `json:"max,omitempty"`
	Required  bool     `json:"required,omitempty"`
}

// referringPage is a page that names the page.
type referringPage struct {
	Path  string `json:"path"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// referringAnswer is the other end of a field of references for a page.
type referringAnswer struct {
	Field string          `json:"field"`
	Of    referringOfType `json:"of"`
	Pages []referringPage `json:"pages"`
	// Original, for a translation: the original, whose pages these are; the translation changes none.
	Original string `json:"original,omitempty"`
	// After a change: Page is the page it was about (the original of a translation chosen), Changed whether it
	// changed; Replaced the page it named before in a field of one reference, which it names this one instead of.
	Page     *referringPage `json:"page,omitempty"`
	Changed  bool           `json:"changed,omitempty"`
	Replaced *referringPage `json:"replaced,omitempty"`
}

// referringCall is what a request about the other end of a field names, made sure of.
type referringCall struct {
	site    *site.Site
	page    string // the page, the original for a translation
	address string // its address, as a reference names it: "/speakers/ada"
	field   string // the field "referring" of its type
	ofType  string
	of      schema.TypeDef
	ref     schema.FieldDef // the field of references of the pages of ofType
	// original: the page asked about is a translation of page
	original bool
}

// openReferring makes sure of the page and its field: a page of a site who sees, of a type with a field "referring"
// of the name. It answers the request where it is not, and then returns false.
func (a *API) openReferring(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, pagePath, field string,
) (*referringCall, bool) {
	ctx := r.Context()
	resourcePath, err := resource.Clean(pagePath)
	if err != nil || !model.IsModelFile(resourcePath) {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml page"))
		return nil, false
	}
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil || !contentSite.Admits(who) || !contentSite.Sees(who, resourcePath) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, resourcePath))
		return nil, false
	}
	pageModel, err := a.loadModel(ctx, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return nil, false
	}
	call := &referringCall{site: contentSite, page: resourcePath, field: field}
	if original, ok := model.ParseRef(fmt.Sprint(pageModel.Meta[model.TranslationField])); ok {
		found, ok := a.namedPage(ctx, contentSite, "ref:"+original)
		if !ok {
			a.fail(w, r, fmt.Errorf("%w: the original %s of the translation", resource.ErrNotFound, original))
			return nil, false
		}
		call.page, call.original = found, true
	}
	registry := a.registryOf(ctx, contentSite)
	ref, of, ok := registry.Referred(pageModel.Type, field)
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the type %q has no field %q of type referring that names a "+
			"field of references", pageModel.Type, field))
		return nil, false
	}
	call.ofType, call.of, call.ref = ofTypeOf(registry, pageModel.Type, field), of, ref
	if call.address = publicURL(contentSite, call.page); call.address == "" {
		call.address = recordAddress(contentSite, call.page)
	}
	if call.address == "" {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("the page has no address another page could name"))
		return nil, false
	}
	return call, true
}

// ofTypeOf is the type the field "referring" of a type names in its "of" (one Registry.Referred found).
func ofTypeOf(registry *schema.Registry, typeName, field string) string {
	def, _ := registry.Type(typeName)
	i := slices.IndexFunc(def.Fields, func(f schema.FieldDef) bool { return f.Name == field })
	if i < 0 {
		return ""
	}
	ofType, _ := def.Fields[i].OfField()
	return ofType
}

// loadModel reads a page as who may read it.
func (a *API) loadModel(ctx context.Context, resourcePath string) (*model.Model, error) {
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	return model.Parse(resourcePath, loaded.Data)
}

// namedPage is the page of the site a reference ("ref:/speakers/ada") or a path of the store names, where there is one.
func (a *API) namedPage(ctx context.Context, contentSite *site.Site, named string) (string, bool) {
	if address, ok := model.ParseRef(named); ok && strings.HasPrefix(named, "ref:") {
		for _, candidate := range contentSite.Candidates(address) {
			if exists, err := a.Guarded.Exists(ctx, candidate); err == nil && exists {
				return candidate, true
			}
		}
		return "", false
	}
	resourcePath, err := resource.Clean(named)
	if err != nil || !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != contentSite {
		return "", false
	}
	exists, err := a.Guarded.Exists(ctx, resourcePath)
	return resourcePath, err == nil && exists
}

// names says whether a reference names the page of the call.
func (call *referringCall) names(ref string) bool {
	address, ok := model.ParseRef(ref)
	return ok && strings.HasPrefix(strings.TrimSpace(ref), "ref:") &&
		slices.Contains(call.site.Candidates(address), call.page)
}

// referencesIn are the references of a field as a page holds them: a list, or a single one.
func referencesIn(value any) []string {
	switch value := value.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{value}
	case []any:
		var out []string
		for _, item := range value {
			if ref, ok := item.(string); ok {
				out = append(out, ref)
			}
		}
		return out
	}
	return nil
}

// maxReferringPages bounds the pages of a site looked through for those that name a page, as the list of its pages.
const maxReferringPages = 5000

// referringAnswer gathers the pages of the type that name the page in their field, by their titles. Those in a hidden
// part who does not see are not there for them, as everywhere, not even as a number: the store leaves them out, and so
// does Sees. Translations hold no references of their own (they share those of their originals) and are left out.
func (a *API) referringAnswer(
	ctx context.Context, who *authz.Principal, call *referringCall,
) (*referringAnswer, error) {
	answer := &referringAnswer{
		Field: call.field,
		Of: referringOfType{
			Type: call.ofType, TypeTitle: call.of.Title, Field: call.ref.Name, Label: call.ref.Label,
			Max: call.ref.Max, Required: call.ref.Required,
		},
		Pages: []referringPage{},
	}
	if call.original {
		answer.Original = call.page
	}
	looked := 0
	err := resource.WalkFiles(ctx, a.Guarded, call.site.Root, func(resourcePath string) error {
		if !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != call.site ||
			looked >= maxReferringPages {
			return nil
		}
		looked++
		pageModel, err := a.loadModel(ctx, resourcePath)
		if err != nil || pageModel.Type != call.ofType || pageModel.Meta[model.TranslationField] != nil ||
			!slices.ContainsFunc(referencesIn(pageModel.Fields[call.ref.Name]), call.names) {
			return nil //nolint:nilerr // a page that cannot be read names nothing
		}
		if !call.site.Sees(who, resourcePath) {
			return nil
		}
		address := publicURL(call.site, resourcePath)
		if address == "" {
			address = recordAddress(call.site, resourcePath)
		}
		answer.Pages = append(answer.Pages, referringPage{Path: resourcePath, URL: address, Title: pageModel.Title})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(answer.Pages, func(i, j int) bool {
		left, right := strings.ToLower(answer.Pages[i].Title), strings.ToLower(answer.Pages[j].Title)
		if left != right {
			return left < right
		}
		return answer.Pages[i].Path < answer.Pages[j].Path
	})
	return answer, nil
}

// referringList answers the pages that name a page in the field its field "referring" is the other end of.
func (a *API) referringList(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	call, ok := a.openReferring(w, r, who, r.URL.Query().Get("path"), r.URL.Query().Get("field"))
	if !ok {
		return
	}
	answer, err := a.referringAnswer(r.Context(), who, call)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// referringRequest changes the other end of a field: another page names the page (add) or no longer (remove), as a
// reference ("ref:/program/opening") or a path of the store.
type referringRequest struct {
	Path   string `json:"path"`
	Field  string `json:"field"`
	Add    string `json:"add"`
	Remove string `json:"remove"`
}

// changeReferring has a page name the page in its field of references, or no longer, and saves it.
func (a *API) changeReferring(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in referringRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if (in.Add == "") == (in.Remove == "") {
		writeErr(w, http.StatusBadRequest, errors.New(`name one page, under "add" or under "remove"`))
		return
	}
	call, ok := a.openReferring(w, r, who, in.Path, in.Field)
	if !ok {
		return
	}
	if call.original {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    "a translation shares the pages that name its original: change them in the original",
			"conflict": "translation", "original": call.page,
		})
		return
	}
	ctx := r.Context()
	other, found := a.namedPage(ctx, call.site, in.Add+in.Remove)
	if found {
		other, found = a.originalOf(ctx, call.site, other)
	}
	if !found || !call.site.Sees(who, other) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, in.Add+in.Remove))
		return
	}
	if err := a.mayWrite(ctx, who, other); err != nil {
		a.fail(w, r, err)
		return
	}
	a.modelMu.Lock()
	replaced, changed, err := a.renameIn(ctx, who, call, other, in.Add != "")
	a.modelMu.Unlock()
	if refusal := (*referencesRefusal)(nil); errors.As(err, &refusal) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": refusal.Error(), "refused": refusal.Why, "page": refusal.Page, "count": refusal.Count,
		})
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if changed {
		a.Log.InfoContext(ctx, "references changed from their other end",
			"page", call.page, "field", call.field, "in", other, "added", in.Add != "", "user", who.User)
	}
	answer, err := a.referringAnswer(ctx, who, call)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	answer.Changed, answer.Page = changed, a.referringPageAt(ctx, call.site, other)
	if replaced != "" {
		answer.Replaced = a.referringPageAt(ctx, call.site, replaced)
	}
	writeJSON(w, http.StatusOK, answer)
}

// referringPageAt is a page as the answer names it, by its path, its address and its title.
func (a *API) referringPageAt(ctx context.Context, contentSite *site.Site, resourcePath string) *referringPage {
	page := &referringPage{Path: resourcePath, URL: publicURL(contentSite, resourcePath)}
	if page.URL == "" {
		page.URL = recordAddress(contentSite, resourcePath)
	}
	if pageModel, err := a.loadModel(ctx, resourcePath); err == nil {
		page.Title = pageModel.Title
	}
	return page
}

// originalOf is the page whose references a page holds: its original where it is a translation, which shares them
// (the picker offers translations too), else the page itself; false where the original is not there.
func (a *API) originalOf(ctx context.Context, contentSite *site.Site, resourcePath string) (string, bool) {
	pageModel, err := a.loadModel(ctx, resourcePath)
	if err != nil || pageModel.Meta[model.TranslationField] == nil {
		return resourcePath, true
	}
	original, ok := model.ParseRef(fmt.Sprint(pageModel.Meta[model.TranslationField]))
	if !ok {
		return resourcePath, true
	}
	return a.namedPage(ctx, contentSite, "ref:"+original)
}

// titleOf is the title of a page, or its path where it has none.
func titleOf(pageModel *model.Model, resourcePath string) string {
	if pageModel.Title != "" {
		return pageModel.Title
	}
	return resourcePath
}

// referencesRefusal is a change of the references of a page that its field does not allow: Why says what (the page
// is of another type, the field names as many pages as it may, it needs a page, it needs Count pages at least), Page
// is the title of the page. The editor words it in the language of the UI, with the label of the field in it.
type referencesRefusal struct {
	Why   string // "type", "full", "needed" or "fewer"
	Page  string
	Label string // the label of the field, for the message in English
	Count float64
}

func (e *referencesRefusal) Error() string {
	switch e.Why {
	case "type":
		return fmt.Sprintf("“%s” is no page of the type of “%s”", e.Page, e.Label)
	case "full":
		return fmt.Sprintf("“%s” of “%s” names as many pages as it may", e.Label, e.Page)
	case "needed":
		return fmt.Sprintf("“%s” of “%s” needs a page", e.Label, e.Page)
	}
	return fmt.Sprintf("“%s” of “%s” needs %v pages at least", e.Label, e.Page, e.Count)
}

// renameIn has the page other name the page of the call in its field of references (add), or no longer, and saves it.
// It returns the page that other named before in a field of one reference, which it names no longer, and whether
// other changed. The caller holds modelMu.
func (a *API) renameIn(
	ctx context.Context, who *authz.Principal, call *referringCall, other string, add bool,
) (replaced string, changed bool, err error) {
	target, err := a.openTarget(ctx, who, other, false)
	if err != nil {
		return "", false, err
	}
	pageModel, err := model.Parse(other, []byte(target.text))
	if err != nil {
		return "", false, err
	}
	label := call.ref.Label
	if label == "" {
		label = call.ref.Name
	}
	refusal := &referencesRefusal{Page: titleOf(pageModel, other), Label: label}
	if pageModel.Type != call.ofType || pageModel.Meta[model.TranslationField] != nil {
		refusal.Why = "type"
		return "", false, refusal
	}
	refs := referencesIn(pageModel.Fields[call.ref.Name])
	has := slices.ContainsFunc(refs, call.names)
	switch {
	case add == has:
		return "", false, nil
	case add && call.ref.Max != nil && *call.ref.Max == 1 && len(refs) > 0:
		if before, ok := a.namedPage(ctx, call.site, refs[0]); ok {
			replaced = before
		}
		refs = []string{"ref:" + call.address}
	case add && call.ref.Max != nil && float64(len(refs)) >= *call.ref.Max:
		refusal.Why = "full"
		return "", false, refusal
	case add:
		refs = append(refs, "ref:"+call.address)
	default:
		refs = slices.DeleteFunc(refs, call.names)
		switch {
		case len(refs) == 0 && call.ref.Required:
			refusal.Why = "needed"
			return "", false, refusal
		case len(refs) > 0 && call.ref.Min != nil && float64(len(refs)) < *call.ref.Min:
			refusal.Why, refusal.Count = "fewer", *call.ref.Min
			return "", false, refusal
		}
	}
	change := patchChange{Path: "fields." + call.ref.Name, List: &refs}
	if len(refs) == 0 {
		change = patchChange{Path: change.Path, Remove: true}
	}
	text, _, err := change.apply(target.text, []string{"fields", call.ref.Name})
	if err != nil {
		return "", false, err
	}
	if text, err = a.fillIn(ctx, call, pageModel, text, add); err != nil {
		return "", false, err
	}
	text = a.withEntryIDs(ctx, call.site, text)
	if _, _, err := a.store(ctx, other, target, text, false); err != nil {
		return "", false, err
	}
	return replaced, true, nil
}

// fillIn gives the field the field of references names in "fill" the title of the page it names now, where it is empty,
// as the form does when the page is chosen there: an event takes the name of its venue.
func (a *API) fillIn(ctx context.Context, call *referringCall, pageModel *model.Model, text string, add bool) (
	string, error,
) {
	if !add || call.ref.Fill == "" || strings.TrimSpace(fmt.Sprint(pageModel.Fields[call.ref.Fill])) != "" &&
		pageModel.Fields[call.ref.Fill] != nil {
		return text, nil
	}
	named, err := a.loadModel(ctx, call.page)
	if err != nil || named.Title == "" {
		return text, nil //nolint:nilerr // without the title there is nothing to fill in
	}
	filled, _, err := patchChange{Path: "fields." + call.ref.Fill, Value: named.Title}.
		apply(text, []string{"fields", call.ref.Fill})
	return filled, err
}
