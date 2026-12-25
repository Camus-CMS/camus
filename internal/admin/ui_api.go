package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Endpoints that the editorial UI needs in addition (all usable with curl as well).

func (a *API) registerUI(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/me", a.me)
	mux.HandleFunc("GET /_camus/api/sites", a.need(roleSites, a.sitesList))
	mux.HandleFunc("GET /_camus/api/models/{path...}", a.need(RoleEditor, a.getModel))
	mux.HandleFunc("PUT /_camus/api/models/{path...}", a.need(RoleEditor, a.putModel))
	mux.HandleFunc("PATCH /_camus/api/models/{path...}", a.need(RoleEditor, a.patchModel))
	mux.HandleFunc("POST /_camus/api/convert", a.needDecider(a.convert))
	mux.HandleFunc("GET /_camus/api/sites/{site}/pages", a.need(RoleEditor, a.pagesList))
	mux.HandleFunc("GET /_camus/api/sites/{site}/folders", a.need(RoleEditor, a.foldersList))
	mux.HandleFunc("GET /_camus/api/sites/{site}/media", a.need(RoleEditor, a.mediaList))
	mux.HandleFunc("GET /_camus/api/library", a.need(RoleEditor, a.libraryInfo))
	a.registerTranslations(mux)
}

// libraryInfo describes the library for the UI as sitesList describes a site, as far as it applies (name, root, the
// fields of the metadata of its files and folders); 404 while there is none. Its files are addressed through the
// endpoints of a site with the name "library": /_camus/api/sites/library/media, …/meta/{path}, …/folders.
func (a *API) libraryInfo(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	if !a.Library {
		writeErr(w, http.StatusNotFound, errors.New("there is no library: the virtual file system does not mount "+
			site.LibraryDir))
		return
	}
	library := a.sites().Library()
	setup, _, _, err := theme.LoadSetup(r.Context(), a.Guarded, library)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	reg := setup.Registry
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         library.Name,
		"root":         library.Root,
		"library":      true,
		"path":         site.LibraryPath, // where every site delivers its files
		"file_meta":    reg.FileMeta(),
		"folder_meta":  reg.FolderMeta(),
		"ratios":       a.ratios(),
		"translations": reg.Translations(),
		"ai":           a.aiFunctions(library),
	})
}

// ratios are the aspect ratios of the crops of images, never nil (an empty list: no crops).
func (a *API) ratios() []string {
	if a.Ratios == nil {
		return []string{}
	}
	return a.Ratios
}

// ---- CSRF ---------------------------------------------------------------------------------

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// sameOrigin protects writing requests against cross-site request forgery (see auth.SameOrigin).
func (a *API) sameOrigin(r *http.Request) bool { return auth.SameOrigin(r, a.TrustForwardedHost) }

// ---- Identity and sites ----------------------------------------------------------------

// me describes the signed-in user. It needs no role (an account without permissions, or one that has to change its
// password, must still be able to find out who it is and what is missing).
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	who := a.Policy.Authenticate(r)
	if who == nil {
		writeErr(w, http.StatusUnauthorized, authz.ErrUnauthenticated)
		return
	}
	a.seen(r.Context(), who)
	roles, groups := who.Roles, who.Groups
	if roles == nil {
		roles = []string{}
	}
	if groups == nil {
		groups = []string{}
	}
	name := who.Name
	if name == "" {
		name = who.User
	}
	// An account of the built-in user management: whether it has a password (that it can change here), and the way it
	// signed in.
	password, signIn := false, map[string]string(nil)
	if a.Auth != nil && who.Source == "local" {
		if user, ok := a.Auth.Store.Get(who.User); ok {
			password = user.HasPassword()
		}
		if info, ok := a.Auth.ProviderInfo(who.Via); ok {
			signIn = map[string]string{"provider": info.Name, "title": info.Title}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":                 who.User,
		"name":                 name,
		"roles":                roles,
		"groups":               groups,
		"source":               who.Source,
		"admin":                who.Has(RoleAdmin),
		"publisher":            who.Has(RolePublisher),
		"editor":               who.Has(RoleEditor),
		"must_change_password": who.MustChangePassword,
		// account of the built-in user management
		"local":         who.Source == "local",
		"password":      password,          // the account has a password (it can be changed here)
		"sign_in":       signIn,            // the provider the session was signed in through: name and title
		"users_managed": a.Auth != nil,     // the user management is active
		"visitors":      a.Visitors != nil, // there are accounts of visitors (visitors_api.go)
		// the services visitors may sign in through, which a site offers by its definition: name and title
		"visitor_services": a.visitorServices(),
		"analytics":        a.Analytics.Reader != nil, // the live servers count the visits (analytics_api.go)
		"plugins":          a.Plugins != nil,          // the server has plugins (plugins_api.go)
		// articles may go out whole to the subscribers of their overview: how many minutes after they went live; null
		// where none do (newsletter_api.go)
		"newsletters": a.newsletterStatus(),
		// the server installs extensions and themes from catalogs, for administrators (catalog_api.go)
		"catalog":  a.Catalog != nil && who.Has(RoleAdmin),
		"saves":    a.Saves != nil,         // the history of a page shows its saves (history_api.go)
		"settings": a.userSettings(r, who), // what the user chose for the UI (the color scheme)
		// how many days a preview link lasts at most; 0: there are none (see previewlinks_api.go)
		"preview_link_days": a.previewLinkDays(),
		// how many days the trash keeps what is deleted; 0: there is none, and it is gone at once (see trash_api.go)
		"trash_days": a.trashDays(),
		// the four-eyes approval: whether publishing needs one (where the user works), and whether the user may publish
		// in an emergency
		"approval": a.approvalStatus(r.Context(), who),
		// whether the user decides about requests also without the role editor (see Decides): without it, the UI shows
		// them only the approvals
		"decides": a.Decides(who),
		// the languages the user may translate Camus into: all, or those by their codes; null for none (see
		// languagetexts_api.go). Without the role editor, the UI shows them only the translation.
		"translates": translationStatus(who),
		// whether the user has the role moderator (see comments_api.go): without the role editor, the UI shows them
		// only the comments of the visitors
		"moderates": who.Has(RoleModerator) && !who.Has(RoleAdmin),
		// the AI service, if there is one: its model, and whether it can look at images (see ai_api.go)
		"ai": a.aiStatus(),
		// the workspaces the user may work in, and the one they work in (see workspaces_api.go); null without any
		"workspaces": a.workspaceStatus(r.Context(), who),
		// the e-mails of the editorial server: null when it sends none, else the address of the account ("" without
		// one, or for a way of signing in Camus knows no addresses of; see notify.go), and those collected for the
		// e-mail a day (see digest.go)
		"mail": a.mailStatus(r.Context(), who),
		// what the additions of a program built on Core say of the user, by their names (see additions.go); null
		// without any
		"additions": a.additionsStatus(r.Context(), who),
	})
}

// visitorServices are the services of the configuration visitors may sign in through (visitors.providers).
func (a *API) visitorServices() []map[string]string {
	out := []map[string]string{}
	if a.Visitors == nil {
		return out
	}
	for _, info := range a.Visitors.Providers() {
		out = append(out, map[string]string{"name": info.Name, "title": info.Title})
	}
	return out
}

// mailStatus says whether the server sends e-mails to its people, and to which address of who's: that of their
// account, or the one the gateway names; how many e-mails wait to go out together (collected), when (next), and the
// time zone of the time they chose (zone).
func (a *API) mailStatus(ctx context.Context, who *authz.Principal) map[string]any {
	if a.Mail == nil {
		return nil
	}
	address := ""
	switch who.Source {
	case "local":
		if a.Auth != nil {
			if account, ok := a.Auth.Store.Get(who.User); ok && !account.Disabled {
				address = account.Email
			}
		}
	case "header":
		address = who.Email
	}
	status := map[string]any{"address": address}
	waiting, next, zone := a.collectedStatus(ctx, who.User)
	status["collected"], status["zone"] = waiting, zone
	if waiting > 0 {
		status["next"] = next.UTC().Format(time.RFC3339)
	}
	return status
}

type siteInfo struct {
	Name string `json:"name"`
	// Title: what the site is called, the title of its definition, else settings.site_title of its theme, else its
	// name (see theme.SiteConfig.Title)
	Title    string   `json:"title"`
	Root     string   `json:"root"`
	Hosts    []string `json:"hosts"`
	Default  bool     `json:"default"`
	Disabled bool     `json:"disabled"` // off the net (see site.Site)
	BaseURL  string   `json:"base_url,omitempty"`
	Theme    string   `json:"theme"`
	// Extensions: the extensions the site uses, in the order they apply (those _site.yaml lists, then the one its theme
	// comes with).
	Extensions []string `json:"extensions"`
	// Types: the page types a new page can have: those of the schema (the core and the extensions) and those the theme
	// or an extension has a view for without describing them, plus "redirect".
	Types []string `json:"types"`
	// Schemas: fields per page type (kind, required, help texts): the editor builds its input fields from them.
	Schemas map[string]schema.TypeDef `json:"schemas"`
	// Elements: the content elements the editor may put on a page (text, post list, columns, ...) with their settings,
	// ElementCategories the categories under which the dialog that adds one shows them, and ColumnLayouts the
	// arrangements the container "columns" offers. All are the core's and what the extensions of the site add.
	Elements          map[string]schema.TypeDef `json:"elements"`
	ElementCategories []schema.GroupDef         `json:"element_categories"`
	ColumnLayouts     []string                  `json:"column_layouts"`
	// Styles: the styles of blocks and of spans of running text the theme of the site gives a look, those of the core
	// included (see theme.Styles); the editor offers them.
	Styles theme.StyleSet `json:"styles"`
	// Meta: the fields of the "meta" section that a page has when its type has no schema of its own (the shared ones).
	// For a type with a schema the schema's "meta" is already the effective list (shared fields and the type's own).
	// MetaGroups are the tabs of their form (see schema.Registry.MetaGroups); a schema has "meta_groups" likewise.
	Meta       []schema.FieldDef `json:"meta"`
	MetaGroups []schema.GroupDef `json:"meta_groups,omitempty"`
	// FileMeta and FolderMeta: the fields of the metadata of a file and of a folder (see meta_api.go).
	FileMeta   []schema.FieldDef `json:"file_meta"`
	FolderMeta []schema.FieldDef `json:"folder_meta"`
	// Ratios: the aspect ratios of the crops of images (media.variants.ratios), for the preview of a focal point.
	Ratios []string `json:"ratios"`
	// Translations: the texts above (titles, labels, help texts) in further languages, language → text → translation
	// (see schema.Source).
	Translations map[string]map[string]string `json:"translations"`
	Timezone     string                       `json:"timezone"`
	// Languages: the languages of the content, the default first (see site.Site.Languages); one for a site that names
	// none.
	Languages []string `json:"languages"`
	// AI: the functions of the AI assistance the site can use now (see ai_api.go): those its definition asks for, as
	// far as the configuration has a service that can do them.
	AI []string `json:"ai"`
	// Plugins: the plugins of the server the site uses (see view-plugins.js); Channels: those of them that are channels
	// (see channels.js), which told their manifest.
	Plugins  []string `json:"plugins"`
	Channels []string `json:"channels"`
	// NotFoundPage is the page the site shows for an address it does not have while it has no render.NotFoundFile:
	// the editor starts its own from it.
	NotFoundPage map[string]any `json:"not_found_page"`
	ThemeError   string         `json:"theme_error,omitempty"`
	// Restricted: the site has people of its own (see site.Site.Managers); Publishes: who asks publishes it (see
	// site.Site.Publishes); MayChangePeople: they name its editors (see mayChangePeople).
	Restricted      bool `json:"restricted"`
	Publishes       bool `json:"publishes"`
	MayChangePeople bool `json:"may_change_people"`
	// Comments: the site takes comments of its visitors (see site.Comments and view-comments.js); Moderates: who asks
	// moderates them (see site.Site.Moderates).
	Comments  bool `json:"comments"`
	Moderates bool `json:"moderates"`
	// Changes: who asks changes what lies in the site outside every part with people of its own (see
	// site.Site.Changes); Parts: those parts (folders, pages and files), with what who asks may do in each.
	Changes bool       `json:"changes"`
	Parts   []partInfo `json:"parts"`
	// Problems: extensions that are missing or broken, and definitions of extensions that do not agree (publishing
	// refuses the site).
	Problems []string `json:"problems,omitempty"`
}

// partInfo is a part of a site with people of its own (see site.Site.Parts), relative to its root: whether who asks
// changes and publishes what lies there, and names its people (see mayChangePartPeople).
type partInfo struct {
	Path            string `json:"path"`
	Changes         bool   `json:"changes"`
	Publishes       bool   `json:"publishes"`
	MayChangePeople bool   `json:"may_change_people"`
	Hidden          bool   `json:"hidden,omitempty"` // see site.PartPeople.Hidden
}

// partsOf are the parts of a site with people of their own, as who sees them (see partInfo); those hidden from them
// not at all (see site.Site.Sees).
func partsOf(contentSite *site.Site, who *authz.Principal) []partInfo {
	out := []partInfo{}
	for _, part := range contentSite.PartPaths() {
		inside := path.Join(contentSite.Root, part)
		if !contentSite.Sees(who, inside) {
			continue
		}
		info := partInfo{
			Path:      part,
			Changes:   contentSite.Changes(who, inside),
			Publishes: contentSite.PublishesAt(who, inside),
			Hidden:    contentSite.Parts[part].Hidden,
		}
		info.MayChangePeople, _ = mayChangePartPeople(contentSite, who, part)
		out = append(out, info)
	}
	return out
}

func (a *API) sitesList(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	out := []siteInfo{}
	for _, contentSite := range a.admittedSites(who) {
		si := siteInfo{
			Name:          contentSite.Name,
			Root:          contentSite.Root,
			Hosts:         contentSite.Hosts,
			Default:       contentSite.Default,
			Disabled:      contentSite.Disabled,
			BaseURL:       contentSite.BaseURL,
			Extensions:    []string{},
			Schemas:       map[string]schema.TypeDef{},
			ColumnLayouts: schema.ColumnLayouts,
			Timezone:      contentSite.Location().String(),
			Ratios:        a.ratios(),
			Languages:     []string{contentSite.Language()},
			AI:            a.aiFunctions(contentSite),
			Plugins:       a.pluginsOf(contentSite),
			Channels:      a.channelNames(contentSite),
			Restricted:    contentSite.Restricted(),
			Publishes:     contentSite.Publishes(who),
			Comments:      contentSite.Comments != nil,
			Moderates:     contentSite.Moderates(who),
			Changes:       contentSite.Changes(who, contentSite.Root),
			Parts:         partsOf(contentSite, who),
		}
		si.MayChangePeople, _ = mayChangePeople(contentSite, who)
		if contentSite.Multilingual() {
			si.Languages = append([]string{}, contentSite.Languages...)
		}
		builtIn := render.NotFoundPage(a.languages(), contentSite, render.NotFoundFileOf(contentSite))
		si.NotFoundPage = map[string]any{"type": builtIn.Type, "title": builtIn.Title, "fields": builtIn.Fields}
		// The core types and elements, and those of the listed extensions, exist even when the site's theme cannot be
		// loaded.
		setup, cfg, themeErr, err := theme.LoadSetup(r.Context(), a.Guarded, contentSite)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if themeErr != nil {
			si.ThemeError = themeErr.Error()
		}
		si.Theme, si.Problems, si.Title = cfg.ThemeName(), setup.Problems, cfg.Title(contentSite)
		var views []string
		if setup.Theme != nil {
			views = setup.Theme.Types()
		}
		si.Styles = setup.Theme.Styles()
		for _, x := range setup.Extensions {
			si.Extensions = append(si.Extensions, x.Name)
			views = append(views, x.Types()...)
		}
		reg := setup.Registry
		si.Types = typeChoice(reg.TypeNames(), views)
		for n, td := range reg.Types() {
			td.Meta, td.MetaGroups = reg.Meta(n), reg.MetaGroups(n)
			si.Schemas[n] = td
		}
		si.Meta, si.MetaGroups = reg.Meta(""), reg.MetaGroups("")
		si.FileMeta, si.FolderMeta = reg.FileMeta(), reg.FolderMeta()
		si.Elements, si.ElementCategories = reg.Elements(), reg.ElementCategories()
		si.Translations = reg.Translations()
		if si.Hosts == nil {
			si.Hosts = []string{}
		}
		out = append(out, si)
	}
	writeJSON(w, http.StatusOK, out)
}

// typeChoice returns the page types a new page can have: those with a schema and those the theme or an extension has a
// view for, plus "redirect", sorted and without repeats. A type is offered whether or not the theme has a view of its
// own for it (one without is shown with default.full).
func typeChoice(described, views []string) []string {
	seen := map[string]bool{"redirect": true}
	out := []string{"redirect"}
	for _, name := range append(append([]string{}, described...), views...) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// ---- Models --------------------------------------------------------------------------------

func (a *API) modelPath(w http.ResponseWriter, r *http.Request) (string, *site.Site, bool) {
	resourcePath, err := resource.Clean(r.PathValue("path"))
	if err != nil || !model.IsModelFile(resourcePath) {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml model"))
		return "", nil, false
	}
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil {
		writeErr(w, http.StatusBadRequest, errors.New("path is not inside a site"))
		return "", nil, false
	}
	who := authz.PrincipalFrom(r.Context())
	if !contentSite.Admits(who) {
		a.fail(w, r, errUnknownSite)
		return "", nil, false
	}
	if !contentSite.Sees(who, resourcePath) { // its history, its saves and the releases are read past Guarded
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, resourcePath))
		return "", nil, false
	}
	return resourcePath, contentSite, true
}

// publicURL: the public address of a model; "" for non-public ones (_/.-paths).
func publicURL(contentSite *site.Site, resourcePath string) string {
	pub, ok := contentSite.PublicPath(resourcePath)
	if !ok || strings.Contains(pub+"/", "/_") || strings.Contains(pub+"/", "/.") {
		return ""
	}
	return pub
}

// recordAddress is the address of a page in a folder whose name starts with "_" (a record, see model.IsRecord), which
// references name it by; "" for any other page.
func recordAddress(contentSite *site.Site, resourcePath string) string {
	rel, ok := contentSite.Rel(resourcePath)
	if !ok || !model.IsRecord(rel) {
		return ""
	}
	pub, _ := contentSite.PublicPath(resourcePath)
	return pub
}

type modelDoc struct {
	Path       string          `json:"path"`
	Site       string          `json:"site"`
	Version    string          `json:"version"`
	URL        string          `json:"url,omitempty"`
	Hidden     bool            `json:"hidden"`
	Type       string          `json:"type,omitempty"`
	Title      string          `json:"title,omitempty"`
	YAML       string          `json:"yaml"`
	Data       json.RawMessage `json:"data,omitempty"`
	ParseError string          `json:"parse_error,omitempty"`
	// HasComments: the YAML holds comments, which saving from the form drops.
	HasComments bool `json:"has_comments,omitempty"`
	// Draft: this is the user's draft of the page (asked for with ?draft=1), not the page; Stale: the page was saved
	// since the draft began, so saving the draft would replace that. HasDraft: the user keeps a draft of the page that
	// is not saved yet (see drafts_api.go).
	Draft    bool `json:"draft,omitempty"`
	Stale    bool `json:"stale,omitempty"`
	HasDraft bool `json:"has_draft,omitempty"`
	// Undo, Redo (with ?draft=1): how many changes of the draft can be undone and done again (see draft.Steps).
	Undo int `json:"undo,omitempty"`
	Redo int `json:"redo,omitempty"`
	// Origin: for the draft, the page as it was when the draft began (what somebody who saved since changed is
	// compared from).
	Origin string `json:"origin,omitempty"`
	// Release: the page as this release holds it (see history_api.go), not as it is in the working tree. State: the
	// page as it was saved with the content of this SHA-256.
	Release string `json:"release,omitempty"`
	State   string `json:"state,omitempty"`
	// Translation: the language versions of the page, on a site with more than one language (translations_api.go).
	Translation *translationInfo `json:"translation,omitempty"`
	// Folders: the folders the page lies in below the root of its site, from the top down, each with the title of its
	// page, so that the editor names the way back to the folder as the content list does.
	Folders []folderTitle `json:"folders,omitempty"`
}

// folderTitle is a folder with the title of its page ("" where it has none).
type folderTitle struct {
	Path  string `json:"path"` // site-relative: "/program/music"
	Title string `json:"title,omitempty"`
}

// foldersOf are the folders the page at the path lies in, below the root of the site, each with the title of its page.
func (a *API) foldersOf(ctx context.Context, contentSite *site.Site, resourcePath string) []folderTitle {
	relativePath, ok := contentSite.Rel(path.Dir(resourcePath))
	if !ok {
		return nil
	}
	var out []folderTitle
	folder := ""
	for _, name := range strings.Split(strings.Trim(relativePath, "/"), "/") {
		if name == "" {
			continue
		}
		folder += "/" + name
		title := pageTitle(ctx, a.Guarded, path.Join(contentSite.Root, folder, "index.yaml"))
		out = append(out, folderTitle{Path: folder, Title: title})
	}
	return out
}

func (a *API) getModel(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	loaded, err := a.Guarded.Get(r.Context(), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	doc := modelDoc{Path: resourcePath, Site: contentSite.Name, YAML: string(loaded.Data), Version: loaded.Version}
	if s, err := resource.StatOf(r.Context(), a.Guarded, resourcePath); err == nil {
		doc.Version = s.Version
	}
	if a.Drafts != nil && who.User != "" {
		draft, err := a.Drafts.Get(r.Context(), who.User, resourcePath)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		switch {
		// what the page shows its editor, and what the form edits
		case draft != nil && r.URL.Query().Get("draft") == "1":
			doc.YAML, doc.Version, doc.Draft, doc.Stale = draft.Data, draft.Version(), true, draft.Base != doc.Version
			doc.Origin = draft.Origin
		case draft != nil:
			doc.HasDraft = true
		}
		if r.URL.Query().Get("draft") == "1" {
			steps, err := a.Drafts.StepsOf(r.Context(), who.User, resourcePath)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			doc.Undo, doc.Redo = len(steps.Undo), len(steps.Redo)
		}
	}
	doc.URL = publicURL(contentSite, resourcePath)
	doc.Hidden = doc.URL == ""
	doc.Folders = a.foldersOf(r.Context(), contentSite, resourcePath)
	doc.parse()
	pageModel, _ := model.Parse(resourcePath, []byte(doc.YAML))
	if doc.Translation, err = a.translationInfoOf(r.Context(), contentSite, resourcePath, pageModel); err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// parse fills in what the YAML of the document says: the ordered data for the form (or why it does not parse), the
// type and the title, and whether it holds comments.
func (doc *modelDoc) parse() {
	doc.HasComments = hasComments(doc.YAML)
	if value, err := parseOrdered(doc.YAML); err != nil {
		doc.ParseError = err.Error()
	} else if js, err := encodeJSON(value); err == nil {
		doc.Data = js
	}
	if pageModel, err := model.Parse(doc.Path, []byte(doc.YAML)); err == nil {
		doc.Type, doc.Title = pageModel.Type, pageModel.Title
	}
}

type putModelRequest struct {
	YAML    *string         `json:"yaml"`
	Data    json.RawMessage `json:"data"`
	Version string          `json:"version"` // version the edit is based on (conflict detection)
	Create  bool            `json:"create"`  // only create, never overwrite
	// the user's draft of the page becomes this, not the page (see drafts_api.go)
	Draft bool `json:"draft"`
	// Origin: the page the changes began from, where they begin a draft over a version of the page the editor has not
	// seen (sent without "version": "Keep my version"). Saving the draft tells whoever saved that version what of it
	// is lost (see overwritten.go).
	Origin *string `json:"origin"`
}

// putModel saves a model from YAML text or (in the form) from ordered JSON, or with "draft" puts it into the user's
// draft of the page. With "version" it checks that nobody else changed the file (or the draft) since it was loaded
// (409).
func (a *API) putModel(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	var in putModelRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	data, err := in.page()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.Draft && in.Create {
		writeErr(w, http.StatusBadRequest, errors.New("a page that does not exist yet has no draft"))
		return
	}

	ctx := r.Context()
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if in.Draft {
		target, err := a.openTarget(ctx, who, resourcePath, true)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if in.Version != "" && target.version != in.Version {
			a.conflictWith(r.Context(), w, resourcePath, target)
			return
		}
		if in.Origin != nil && target.fresh {
			if _, err := model.Parse(resourcePath, []byte(*in.Origin)); err != nil {
				writeErr(w, http.StatusBadRequest, fmt.Errorf(`"origin" is no page: %w`, err))
				return
			}
			target.draft.Origin = *in.Origin
		}
		text, rewritten, err := in.text(target.text, data)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return
		}
		text = a.withEntryIDs(ctx, contentSite, text)
		version, drafted, err := a.store(ctx, resourcePath, target, text, data != nil)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		a.Log.InfoContext(r.Context(), "model drafted", "path", resourcePath, "draft", drafted, "rewritten", rewritten,
			"user", who.User)
		answer := savedModel(contentSite, resourcePath, version, text)
		answer["draft"], answer["rewritten"] = drafted, rewritten
		writeJSON(w, http.StatusOK, answer)
		return
	}
	if a.refuseOverwrite(w, r, in, resourcePath) {
		return
	}
	current := ""
	if loaded, err := a.Guarded.Get(ctx, resourcePath); err == nil {
		current = string(loaded.Data)
	}
	text, rewritten, err := in.text(current, data)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	if in.Create {
		if retired := a.retiredType(ctx, contentSite, resourcePath, text); retired != "" {
			writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf(
				"the type %q is retired: no new pages are made of it", retired))
			return
		}
	}
	text = a.withEntryIDs(ctx, contentSite, text)
	if err := a.Guarded.Put(ctx, resourcePath, []byte(text)); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "model saved", "path", resourcePath, "rewritten", rewritten, "user", who.User)
	answer := savedModel(contentSite, resourcePath, a.versionOf(ctx, resourcePath), text)
	answer["rewritten"] = rewritten
	writeJSON(w, http.StatusOK, answer)
}

// retiredType is the type of a page (its text) where that is retired (see schema.TypeDef.Retired): no new pages are
// made of it. "" for any other.
func (a *API) retiredType(ctx context.Context, contentSite *site.Site, resourcePath, text string) string {
	pageModel, err := model.Parse(resourcePath, []byte(text))
	if err != nil {
		return ""
	}
	if def, ok := a.registryOf(ctx, contentSite).Type(pageModel.Type); ok && def.Retired {
		return pageModel.Type
	}
	return ""
}

// page checks that the request sends exactly one of "yaml" and "data" and returns the page that "data" holds (the
// ordered JSON of an object), nil for YAML text.
func (in putModelRequest) page() (yaml.MapSlice, error) {
	if (in.YAML == nil) == (len(in.Data) == 0) {
		return nil, errors.New(`send exactly one of "yaml" or "data"`)
	}
	if in.YAML != nil {
		return nil, nil
	}
	value, err := decodeJSON(in.Data)
	if err != nil {
		return nil, err
	}
	object, isObj := value.(yaml.MapSlice)
	if !isObj {
		return nil, errors.New(`"data" must be an object`)
	}
	return object, nil
}

// text returns the page as YAML text: "yaml" as it is, or data written into current, the text the page has now (""
// for a new one). Only what changed is written, so comments and the formatting of everything else stay (see
// keepFormatting). rewritten says that this could not be done safely, and the data was written as a whole page.
func (in putModelRequest) text(current string, data yaml.MapSlice) (string, bool, error) {
	if data == nil {
		return *in.YAML, false, nil
	}
	if current != "" {
		if kept, err := keepFormatting(current, data); err == nil {
			return kept, false, nil
		}
	}
	out, err := marshalYAML(data)
	return string(out), current != "", err
}

// refuseOverwrite answers with a conflict, and says so, when saving would overwrite what it must not: an existing page
// when only creating, or a page that someone else deleted or changed since the version the edit is based on.
func (a *API) refuseOverwrite(
	w http.ResponseWriter,
	r *http.Request,
	in putModelRequest,
	resourcePath string,
) bool {
	ctx := r.Context()
	cur, err := resource.StatOf(ctx, a.Guarded, resourcePath)
	exists := err == nil
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		a.fail(w, r, err)
		return true
	}
	conflict := func(message, kind string) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": message, "conflict": kind})
	}
	switch {
	case in.Create && exists:
		conflict("a page with this name already exists", "exists")
	case in.Version != "" && !exists:
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    "the page was deleted in the meantime",
			"conflict": "deleted",
			"by":       a.lastChange(ctx, resourcePath, nil),
		})
	case in.Version != "" && cur.Version != in.Version:
		a.changedMeanwhile(w, r, resourcePath, cur.Version)
	default:
		return false
	}
	return true
}

// changedMeanwhile answers a save of a page that somebody else saved since the version the edit is based on: with the
// version and the text as it is now, and who saved it.
func (a *API) changedMeanwhile(w http.ResponseWriter, r *http.Request, resourcePath, version string) {
	body := map[string]any{
		"error":    "the page was changed by someone else in the meantime",
		"conflict": "changed",
		"version":  version,
	}
	if existing, _ := a.Guarded.Get(r.Context(), resourcePath); existing != nil {
		body["yaml"] = string(existing.Data)
		body["by"] = a.lastChange(r.Context(), resourcePath, existing.Data)
	}
	writeJSON(w, http.StatusConflict, body)
}

// savedModel is the answer to saving a page: where it is, its version and its text now.
func savedModel(contentSite *site.Site, resourcePath, version, text string) map[string]any {
	return map[string]any{
		"path":         resourcePath,
		"version":      version,
		"url":          publicURL(contentSite, resourcePath),
		"yaml":         text,
		"has_comments": hasComments(text),
	}
}

// convert converts between YAML text and ordered JSON without saving anything
// (switching between the form and YAML in the editor).
func (a *API) convert(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	var in struct {
		YAML *string         `json:"yaml"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	switch {
	case in.YAML != nil:
		value, err := parseOrdered(*in.YAML)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"parse_error": err.Error()})
			return
		}
		js, _ := encodeJSON(value)
		writeJSON(w, http.StatusOK, map[string]any{"data": json.RawMessage(js), "has_comments": hasComments(*in.YAML)})
	case len(in.Data) > 0:
		v, err := decodeJSON(in.Data)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		out, err := marshalYAML(v)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"yaml": string(out)})
	default:
		writeErr(w, http.StatusBadRequest, errors.New(`send "yaml" or "data"`))
	}
}

// ---- Lists for selection dialogs ---------------------------------------------------------

type pageItem struct {
	Path  string `json:"path"`  // the path of the resource
	Rel   string `json:"rel"`   // path relative to the site root
	Type  string `json:"type"`  // type of the model
	Title string `json:"title"` // its title
	URL   string `json:"url"`   // public path (the target for ref:)
	// Record: the page lies in a folder whose name starts with "_": data for the pages that name it in a reference (see
	// model.IsRecord), with an address for ref: but no page of its own. The picker offers it to reference fields only.
	Record bool `json:"record,omitempty"`
	// Date: the day or the minute the page is about (see model.DateOf), in the time zone of the site: "2027-06-12" or
	// "2027-06-12T19:00", for a translation without one of its own that of its original; the content list shows it and
	// sorts by it.
	Date string `json:"date,omitempty"`
	// Upcoming: how many of its dates a list of upcoming events counts (see render.UpcomingDates), for a translation
	// without a start of its own those of its original; Color: the color its type gives it (schema.TypeDef.PageColor),
	// for a translation that of its original where that has one. The content list shows a folder with both of its page.
	Upcoming int    `json:"upcoming,omitempty"`
	Color    string `json:"color,omitempty"`
	// OfflineAt: from when the live site no longer shows the page (meta.offline_at, RFC 3339; see model.OfflineField,
	// or that of a folder it lies in, OfflineFrom), for a translation also the time of its original, whichever comes
	// first; Offline: that time has come.
	OfflineAt   string `json:"offline_at,omitempty"`
	OfflineFrom string `json:"offline_from,omitempty"`
	Offline     bool   `json:"offline,omitempty"`
}

// pageDate is the date of a page as pageItem.Date gives it ("" for none).
func pageDate(pageModel *model.Model, loc *time.Location) string {
	when, dateOnly, ok := pageModel.DateOf(loc)
	switch {
	case !ok:
		return ""
	case dateOnly:
		return when.Format(time.DateOnly)
	default:
		return when.Format("2006-01-02T15:04")
	}
}

// pagesList: all public pages of a site (for the link dialog: "ref:<url>").
func (a *API) pagesList(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	out := []pageItem{}
	originals := map[int]string{} // a translation in out → the address of its original
	registry, loc, now := a.registryOf(r.Context(), contentSite), contentSite.Location(), time.Now()
	err := resource.WalkFiles(r.Context(), a.Guarded, contentSite.Root, func(resourcePath string) error {
		if !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != contentSite || len(out) >= 5000 {
			return nil
		}
		pageURL, record := publicURL(contentSite, resourcePath), false
		if pageURL == "" {
			pageURL, record = recordAddress(contentSite, resourcePath), true
		}
		if pageURL == "" {
			return nil
		}
		loaded, err := a.Guarded.Get(r.Context(), resourcePath)
		if err != nil {
			return nil
		}
		pageModel, err := model.Parse(resourcePath, loaded.Data)
		if err != nil {
			return nil
		}
		relativePath, _ := contentSite.Rel(resourcePath)
		if original, ok := model.ParseRef(fmt.Sprint(pageModel.Meta[model.TranslationField])); ok {
			originals[len(out)] = original
		}
		item := pageItem{
			Path: resourcePath, Rel: relativePath, Type: pageModel.Type, Title: pageModel.Title, URL: pageURL,
			Record: record, Date: pageDate(pageModel, loc), Upcoming: render.UpcomingDates(pageModel, loc, now),
		}
		if def, ok := registry.Type(pageModel.Type); ok {
			item.Color = def.PageColor(pageModel.Fields)
		}
		out = append(out, item)
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	index, err := a.accessIndex(r.Context(), contentSite) // from when the pages are off the net
	if err != nil {
		a.fail(w, r, err)
		return
	}
	byAddress := map[string]pageItem{} // for a translation, which takes date, dates and color from its original
	for _, item := range out {
		byAddress[item.URL] = item
	}
	for i := range out {
		if original, ok := originals[i]; ok {
			if out[i].Date == "" {
				out[i].Date, out[i].Upcoming = byAddress[original].Date, byAddress[original].Upcoming
			}
			if color := byAddress[original].Color; color != "" {
				out[i].Color = color
			}
		}
		at, from := index.OfflineOf(out[i].URL, false)
		if original, ok := originals[i]; ok { // a translation goes with its original
			if then, by := index.OfflineOf(original, false); !then.IsZero() && (at.IsZero() || then.Before(at)) {
				at, from = then, by
			}
		}
		if !at.IsZero() {
			out[i].OfflineAt, out[i].OfflineFrom, out[i].Offline = at.Format(time.RFC3339), from, !now.Before(at)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	writeJSON(w, http.StatusOK, out)
}

// folderItem is a folder of a site, with what lies directly in it.
type folderItem struct {
	Path string `json:"path"` // site-relative, e.g. "/posts" ("/" for the root)
	// how many pages lie directly in it (the folder page index.yaml does not count)
	Pages int            `json:"pages"`
	Media int            `json:"media"`          // how many media files lie directly in it
	Meta  map[string]any `json:"meta,omitempty"` // the metadata of the folder itself (see meta_api.go)
}

// maxListedFolders bounds the folder list of a site.
const maxListedFolders = 1000

// foldersList: every folder of a site, empty ones too. The folder picker of the list elements ("article-list",
// "event-list") offers the ones that hold pages, the media view offers all of them as the target of an upload. Hidden
// folders ("_shared", ".git") are left out, and so is a site that lies inside this one.
func (a *API) foldersList(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	lister := &folderLister{api: a, site: contentSite, out: []folderItem{}}
	if err := lister.walk(r.Context(), contentSite.Root); err != nil {
		a.fail(w, r, err)
		return
	}
	out := lister.out
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	writeJSON(w, http.StatusOK, out)
}

// folderLister collects the folders of a site for foldersList.
type folderLister struct {
	api  *API
	site *site.Site
	out  []folderItem
}

// walk lists dir and the folders below it, each with its metadata and the number of its pages and media.
func (l *folderLister) walk(ctx context.Context, dir string) error {
	relativePath, ok := l.site.Rel(dir)
	if !ok || len(l.out) >= maxListedFolders || l.api.sites().ForResource(dir) != l.site {
		return nil
	}
	entries, err := l.api.Guarded.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	index := len(l.out)
	l.out = append(l.out, folderItem{Path: relativePath})
	for _, entry := range entries {
		if err := l.take(ctx, dir, index, entry); err != nil {
			return err
		}
	}
	return nil
}

// take counts an entry of dir in the item of dir (out[index]): the metadata of the folder, a page, a medium, or a
// folder below, which it walks. Hidden and internal entries ("_shared", ".git") are left out.
func (l *folderLister) take(ctx context.Context, dir string, index int, entry resource.Entry) error {
	if entry.IsDir && entry.Name == model.MetaDir && dir != l.site.Root {
		l.out[index].Meta = l.api.metaAt(ctx, model.FolderMetaFileOf(dir))
	}
	if strings.HasPrefix(entry.Name, ".") || strings.HasPrefix(entry.Name, "_") {
		return nil
	}
	resourcePath := path.Join(dir, entry.Name)
	switch {
	case entry.IsDir:
		return l.walk(ctx, resourcePath)
	case model.IsModelFile(resourcePath):
		if entry.Name != "index.yaml" && entry.Name != "index.yml" {
			l.out[index].Pages++
		}
	case l.api.Media.Allowed(resourcePath):
		l.out[index].Media++
	}
	return nil
}

type mediaItem struct {
	Path       string         `json:"path"`     // site-relative, which is how it is used with ref:
	Resource   string         `json:"resource"` // resource path
	Size       int64          `json:"size"`
	Kind       string         `json:"kind"` // image | video | audio | document
	Raster     bool           `json:"raster"`
	Meta       map[string]any `json:"meta,omitempty"` // its metadata (see meta_api.go)
	mediaState                // where it is used, what it lacks, when its rights end (see media_api.go)
	// Derived: the images of the site cut out of this one in the image editor (whose source it is).
	Derived []string `json:"derived,omitempty"`
}

// metaAt reads the metadata at metaPath; nil when there are none (or they cannot be read).
func (a *API) metaAt(ctx context.Context, metaPath string) map[string]any {
	loaded, err := a.Guarded.Get(ctx, metaPath)
	if err != nil {
		return nil
	}
	values, err := model.ParseMeta(metaPath, loaded.Data)
	if err != nil || len(values) == 0 {
		return nil
	}
	return values
}

// mediaList: all served media files of a site, with their metadata, where they are used and what they lack.
func (a *API) mediaList(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	items, err := a.mediaItems(r.Context(), contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// libraryUses takes in the pages of every site, which tell where the files of the library are used, and returns the
// time zone their rights end in: that of the site that shows a file; the list takes that of the first site.
func (a *API) libraryUses(ctx context.Context, usage *mediaUsage) (*time.Location, error) {
	for _, other := range a.sites().Sites() {
		if err := usage.addPages(ctx, a.Guarded, a.sites(), other); err != nil {
			return nil, err
		}
	}
	if sites := a.sites().Sites(); len(sites) > 0 {
		return sites[0].Location(), nil
	}
	return time.UTC, nil
}

// mediaItems walks a site once: its media files (at most 10,000), their metadata, and its pages for where the files
// are used. For the library, the pages of every site tell where its files are used. Sorted by path.
func (a *API) mediaItems(ctx context.Context, contentSite *site.Site) ([]mediaItem, error) {
	out := []mediaItem{}
	metas := map[string]map[string]any{} // file → its metadata
	usage := newMediaUsage()
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
		if a.sites().ForResource(resourcePath) != contentSite {
			return nil
		}
		if subject, folder, ok := model.MetaSubject(resourcePath); ok && !folder {
			if values := a.metaAt(ctx, resourcePath); values != nil {
				metas[subject] = values
			}
			return nil
		}
		if model.IsModelFile(resourcePath) {
			usage.addPage(ctx, a.Guarded, contentSite, resourcePath)
			return nil
		}
		relativePath, ok := contentSite.Rel(resourcePath)
		if !ok || !a.Media.Allowed(resourcePath) || hiddenOrInternal(relativePath) || len(out) >= 10000 {
			return nil
		}
		var size int64
		if s, err := resource.StatOf(ctx, a.Guarded, resourcePath); err == nil {
			size = s.Size
		}
		out = append(out, mediaItem{
			Path:     relativePath,
			Resource: resourcePath,
			Size:     size,
			Kind:     media.KindOf(resourcePath),
			Raster:   media.IsRaster(resourcePath),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	loc := contentSite.Location()
	if contentSite.IsLibrary() {
		if loc, err = a.libraryUses(ctx, usage); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	for index := range out {
		item := &out[index]
		item.Meta = metas[item.Resource]
		item.mediaState = usage.state(item.Resource, item.Meta, now, loc)
	}
	if err := a.findTwins(ctx, contentSite, out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	findDerived(contentSite, out)
	return out, nil
}

// findDerived names on every image the images of the list whose source (model.SourceField) it is.
func findDerived(contentSite *site.Site, items []mediaItem) {
	byRef := map[string]int{}
	for index, item := range items {
		byRef[refOf(contentSite, item.Path)] = index
	}
	for _, item := range items {
		if source, ok := item.Meta[model.SourceField].(string); ok {
			if index, found := byRef[source]; found {
				items[index].Derived = append(items[index].Derived, item.Path)
			}
		}
	}
}

type patchRequest struct {
	Version string        `json:"version"` // version the edit is based on (conflict detection)
	Draft   bool          `json:"draft"`   // change the user's draft of the page, not the page (see drafts_api.go)
	Set     []patchChange `json:"set"`
	// Was: the values of the fields of "set" the changes began from, where they begin a draft over a version of the
	// page the editor has not seen (sent without "version"): the page with them is what the draft began from (see
	// putModelRequest.Origin).
	Was []patchChange `json:"was"`
}

// patchChange is one change of PATCH /models: a value, a list or the removal of a field.
type patchChange struct {
	Path string `json:"path"` // z.B. "title", "fields.body", "fields.list.1.label"
	// Value sets a text, or a number or true or false (a field of the kind number or boolean shown in the page), or a
	// mapping of such values, lists and mappings (the rule of a recurring event, its notes on dates), or a list of
	// mappings (the entries of a list of entries, at most maxPatchList) for a field of the page or of its metadata.
	Value any `json:"value"`
	// List sets a list of texts instead (a list of references: "fields.related", "fields.elements.0.images"): only for
	// a field of the page or of its metadata, or of one of its elements, at most maxPatchList entries.
	List *[]string `json:"list"`
	// Remove leaves the field out instead (an optional field that was emptied, as the form does): only for a field of
	// the page or of its metadata ("fields.deadline", "meta.date"), never for the title or the type.
	Remove bool `json:"remove"`
}

// valid says whether the change names a path of the page (its title or type, a field of it or of its metadata) and
// exactly one of value, list and removal, each where it is allowed.
func (c patchChange) valid(segs []string) bool {
	kinds := 0
	for _, given := range []bool{c.Value != nil, c.List != nil, c.Remove} { // a value of null is none
		if given {
			kinds++
		}
	}
	switch {
	case kinds != 1:
		return false
	case c.Remove:
		return removable(segs)
	case c.List != nil: // of the page, or of an element ("fields.elements.0.images")
		return removable(segs) && len(*c.List) <= maxPatchList
	}
	switch c.Value.(type) {
	case string: // a key beside them would be no part of the page: "teaser" for "fields.teaser"
		return len(segs) == 1 && (segs[0] == "title" || segs[0] == "type") ||
			len(segs) > 1 && (segs[0] == "fields" || segs[0] == "meta")
	case json.Number, bool, yaml.MapSlice:
		return removable(segs)
	case []any:
		return removable(segs) && entryList(c.Value.([]any))
	}
	return false
}

// entryList says whether a list given as a value is the entries of a list of entries: mappings, at least one (no
// entries is a removal) and no more than a list may hold. A list of other values is no value of a page.
func entryList(items []any) bool {
	if len(items) == 0 || len(items) > maxPatchList {
		return false
	}
	for _, item := range items {
		if _, isMapping := item.(yaml.MapSlice); !isMapping {
			return false
		}
	}
	return true
}

// UnmarshalJSON reads a change; a mapping as its value keeps the order of its keys, as the page sends them, and a
// number is kept as it is written.
func (c *patchChange) UnmarshalJSON(data []byte) error {
	var in struct {
		Path   string          `json:"path"`
		Value  json.RawMessage `json:"value"`
		List   *[]string       `json:"list"`
		Remove bool            `json:"remove"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	c.Path, c.List, c.Remove, c.Value = in.Path, in.List, in.Remove, nil
	value := bytes.TrimSpace(in.Value)
	switch {
	case len(value) == 0 || string(value) == "null":
		return nil
	case value[0] == '{' || value[0] == '[': // JSON is YAML
		return yaml.UnmarshalWithOptions(value, &c.Value, yaml.UseOrderedMap())
	}
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	return dec.Decode(&c.Value)
}

// apply makes the change in text: in place where it can, otherwise by writing the data again (kept says which).
func (c patchChange) apply(text string, segs []string) (out string, kept bool, err error) {
	switch {
	case c.List != nil:
		list := make([]any, len(*c.List))
		for i, item := range *c.List {
			list[i] = item
		}
		if len(segs) == 2 {
			out, err = replaceListBlock(text, segs[0], segs[1], list)
		} else {
			out, err = setEntry(text, segs, list) // a list of an element: in place, checked against the data
		}
		if errors.Is(err, ErrPatchUnsafe) {
			out, err = rewriteYAML(text, segs, list)
			return out, false, err
		}
	case c.Remove:
		out, err = removeYAML(text, segs)
		if errors.Is(err, ErrPatchUnsafe) {
			out, err = rewriteRemoval(text, segs)
			return out, out == text, err
		}
	default:
		return c.applyValue(text, segs)
	}
	return out, true, err
}

// applyValue sets the value: a text with patchYAML (see keepLineEnd), a number or true or false on the line of its
// entry (as the form writes them); where neither can, by writing the data again.
func (c patchChange) applyValue(text string, segs []string) (out string, kept bool, err error) {
	value := c.Value
	if number, ok := value.(json.Number); ok {
		value = numberOf(number) // a whole number stays one: 3, not 3.0
	}
	if str, ok := value.(string); ok {
		str = keepLineEnd(text, segs, str)
		value = str
		out, err = patchYAML(text, segs, str)
	} else {
		out, err = setEntry(text, segs, value)
	}
	if errors.Is(err, ErrPatchUnsafe) {
		out, err = rewriteYAML(text, segs, value)
		return out, false, err
	}
	return out, true, err
}

// maxPatchList is the most entries a list set by PATCH /models may have (as many as a list of references may hold).
const maxPatchList = 100

// patchModel changes single values of a page (direct editing: a text, a number, true or false), and lists of texts (a
// list of references). The file is not rewritten: only the text range of the values (the lines of a list) is replaced,
// comments and formatting stay. If a value cannot be changed safely this way (e.g. in {…} notation), the file is
// rewritten; "comments_preserved" says whether that was necessary.
func (a *API) patchModel(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	var in patchRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.UseNumber() // a number as it is written
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Set) == 0 || len(in.Set) > 50 {
		writeErr(w, http.StatusBadRequest, errors.New(`"set" needs between 1 and 50 entries`))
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
	if target.fresh && len(in.Was) > 0 && len(in.Was) <= len(in.Set) {
		target.draft.Origin = applyChanges(target.text, in.Was, target.draft.Origin)
	}
	text, preserved := target.text, true
	for _, change := range in.Set {
		segs, err := splitPath(change.Path)
		if err != nil || !change.valid(segs) {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid entry %q", change.Path))
			return
		}
		out, kept, err := change.apply(text, segs)
		preserved = preserved && kept
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf("%s cannot be set: %w", change.Path, err))
			return
		}
		text = out
	}
	text = a.withEntryIDs(r.Context(), contentSite, text)
	version, drafted, err := a.store(r.Context(), resourcePath, target, text, false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(),
		"model patched",
		"path", resourcePath,
		"fields", len(in.Set),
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
			"yaml":               text,
			"comments_preserved": preserved,
			"draft":              drafted,
		},
	)
}

// applyChanges returns text with the changes, or otherwise where one of them does not apply.
func applyChanges(text string, changes []patchChange, otherwise string) string {
	for _, change := range changes {
		segs, err := splitPath(change.Path)
		if err != nil || !change.valid(segs) {
			return otherwise
		}
		if text, _, err = change.apply(text, segs); err != nil {
			return otherwise
		}
	}
	return text
}

// removable: a field of the page or of its metadata, under its name ("fields.deadline", "fields.elements.2.title"), not
// a list item.
func removable(segs []string) bool {
	if len(segs) < 2 || segs[0] != "fields" && segs[0] != "meta" {
		return false
	}
	_, err := strconv.Atoi(segs[len(segs)-1])
	return err != nil
}

const restoreListCap = 500

func capList(l []string) []string {
	if len(l) > restoreListCap {
		return l[:restoreListCap]
	}
	return l
}

// restore brings a file or folder from a release back into the working tree, without bringing back the whole
// release. Default: what is missing is restored, what differs stays untouched;
// with "overwrite" what differs is overwritten too. "dry_run" only plans. Before the first write
// the permission and validity of all files are checked: if one fails, nothing is written.
func (a *API) restore(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Path      string `json:"path"`
		Overwrite bool   `json:"overwrite"`
		DryRun    bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Path == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`"path" is required`))
		return
	}
	if !a.admits(who, in.Path) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, in.Path))
		return
	}
	if a.refuseConcealed(w, who, in.Path) {
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	options := publish.RestoreOptions{
		Overwrite: in.Overwrite,
		DryRun:    in.DryRun,
		// Theme files run in the editorial origin and the site settings choose the theme: see mayWrite.
		Check:           func(p string) error { return a.mayWrite(r.Context(), who, p) },
		NeedsValidation: func(p string) bool { return model.IsModelFile(p) && a.sites().ForResource(p) != nil },
		Validate: func(resourcePath string, data []byte) error {
			_, err := model.Parse(resourcePath, data)
			return err
		},
	}
	res, err := a.Publisher.Restore(r.Context(), r.PathValue("id"), in.Path, a.Guarded, options)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// A file comes back with its metadata, if the release has them (a folder holds those of everything in it anyway).
	cleaned, cleanErr := resource.Clean(in.Path)
	isFile := cleanErr == nil && !model.IsModelFile(cleaned) && !model.IsMetaFile(cleaned)
	if isFile && a.sites().ForResource(cleaned) != nil {
		companion, err := a.Publisher.Restore(
			r.Context(),
			r.PathValue("id"),
			model.MetaFileOf(cleaned),
			a.Guarded,
			options,
		)
		switch {
		case err == nil:
			res.Files += companion.Files
			res.Same += companion.Same
			res.Restore = append(res.Restore, companion.Restore...)
			res.Overwrite = append(res.Overwrite, companion.Overwrite...)
			res.Skipped = append(res.Skipped, companion.Skipped...)
		case !errors.Is(err, publish.ErrNotInRelease) && !errors.Is(err, resource.ErrNotFound):
			a.fail(w, r, err)
			return
		}
	}
	if !in.DryRun {
		a.Log.InfoContext(r.Context(),
			"restored from release",
			"release", res.Release,
			"path", res.Path,
			"restored", len(res.Restore),
			"overwritten", len(res.Overwrite),
			"user", who.User,
		)
	}
	// Requests that wait for an approval and change the path: restoring it changes the working tree, not them. The dry
	// run names them, so that whoever restores can withdraw their own.
	pending := []map[string]any{}
	if in.DryRun && cleanErr == nil {
		requests, err := a.Publisher.PendingChanging(r.Context(), cleaned)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for _, request := range requests {
			pending = append(pending, map[string]any{
				"id": request.ID, "by": request.By, "message": request.Message,
				"may_withdraw": request.By == who.User || who.Has(RoleAdmin),
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pending":   pending,
		"release":   res.Release,
		"path":      res.Path,
		"dry_run":   res.DryRun,
		"files":     res.Files,
		"same":      res.Same,
		"restore":   capList(res.Restore),
		"overwrite": capList(res.Overwrite),
		"skipped":   capList(res.Skipped),
		"counts": map[string]int{
			"restore":   len(res.Restore),
			"overwrite": len(res.Overwrite),
			"skipped":   len(res.Skipped),
		},
		"truncated": len(res.Restore) > restoreListCap || len(res.Overwrite) > restoreListCap ||
			len(res.Skipped) > restoreListCap,
	})
}

// releaseTree shows the content of a folder in the release and compares it with the working tree
// (missing / differs / equal): the basis for restoring something selectively.
func (a *API) releaseTree(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	dir := r.URL.Query().Get("path")
	if dir == "" {
		dir = "/"
	}
	if !a.admits(who, dir) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, dir))
		return
	}
	// every site, or what who may not see would look missing; what lies in such a site is left out below
	entries, err := a.Publisher.BrowseRelease(site.WithAllSites(r.Context()), r.PathValue("id"), dir, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entries = slices.DeleteFunc(entries, func(entry publish.BrowseEntry) bool {
		return !a.admits(who, path.Join(dir, entry.Name))
	})
	writeJSON(w, http.StatusOK, map[string]any{"release": r.PathValue("id"), "path": dir, "entries": entries})
}
