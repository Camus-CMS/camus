package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/trash"
)

// The site store (see package site) is where the sites are defined, one file per site. Administrators manage it here:
// they create a site, change its hosts, its time zone, its public address and whether it is the default site, take it
// off the net (disabled), rename it and delete it. Every change is a change of the working tree like any other: the
// editorial server applies it at once, the live servers with the next publish (the site store is part of every release,
// and publishing a site takes its definition along). The files may be written from outside as well (an operator, a
// script): the editorial server notices (site.Watcher), and a file that cannot be used is listed here with its problem.
//
//	GET  /_camus/api/site-store                 every site of the store (those that cannot be used too), and
//	                                            whether it is live as it is
//	POST /_camus/api/site-store                 create one: {"name", "hosts", "default", "timezone", "base_url",
//	                                            "disabled", "theme", "title"}
//	PUT  /_camus/api/site-store/{name}          change it: {"title", "hosts", "default", "timezone", "base_url",
//	                                            "language_hosts", "fallbacks", "disabled", "managers", "editors",
//	                                            "version"}
//	POST /_camus/api/site-store/{name}/rename   {"name", "dry_run"}: a folder /sites/<name> moves along
//	POST /_camus/api/site-store/{name}/delete   {"dry_run", "keep_content"}: the definition, and the folder with
//	                                            everything in it

func (a *API) registerSiteStore(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/site-store", a.needTree(RoleAdmin, a.listSiteStore))
	mux.HandleFunc("POST /_camus/api/site-store", a.needTree(RoleAdmin, a.createSite))
	mux.HandleFunc("PUT /_camus/api/site-store/{name}", a.needTree(RoleAdmin, a.updateSite))
	mux.HandleFunc("POST /_camus/api/site-store/{name}/rename", a.needTree(RoleAdmin, a.renameSite))
	mux.HandleFunc("POST /_camus/api/site-store/{name}/delete", a.needTree(RoleAdmin, a.deleteSite))
}

// storedSite is a site of the store as the list shows it.
type storedSite struct {
	Name string `json:"name"`
	Path string `json:"path"` // its file, /site-store/<name>.yaml
	// the version of the file, for a change ("" for a site that is only live)
	Version    string           `json:"version,omitempty"`
	Definition *site.Definition `json:"definition"` // nil when the file cannot be read (see Problems)
	Root       string           `json:"root"`       // the folder of its content
	RootExists bool             `json:"root_exists"`
	Theme      string           `json:"theme,omitempty"` // the theme its settings choose
	// Live compares the definition with the active release: "same", "new" (not live yet), "changed", "deleted" (gone
	// from the working tree, still live until the next publish), or "" when nothing is live at all.
	Live     string   `json:"live"`
	Problems []string `json:"problems"` // what keeps the site (or a part of it, such as a host) from being served
	// MissingPacks: the languages of its content that Camus has no language pack for (see missingPacks).
	MissingPacks []string `json:"missing_packs,omitempty"`
}

// liveDefinitions returns the definitions in the active release (nil when nothing is live).
func (a *API) liveDefinitions(ctx context.Context) (map[string]site.Entry, error) {
	live, err := a.Publisher.ActiveDriver(ctx)
	if err != nil || live == nil {
		return nil, err
	}
	entries, err := site.ReadStore(ctx, live)
	if err != nil {
		return nil, err
	}
	out := map[string]site.Entry{}
	for _, e := range entries {
		out[e.Name] = e
	}
	return out, nil
}

// liveStatus compares a definition of the working tree with the one in the active release.
func liveStatus(current *site.Definition, live map[string]site.Entry, name string) string {
	if live == nil {
		return ""
	}
	before, ok := live[name]
	switch {
	case !ok:
		return "new"
	case current == nil || before.Definition == nil:
		return "changed"
	}
	now, _ := current.Marshal()
	then, _ := before.Definition.Marshal()
	if string(now) == string(then) {
		return "same"
	}
	return "changed"
}

func rootOf(name string, d *site.Definition) string {
	if d != nil && d.Root != "" {
		return d.Root
	}
	return site.DefaultRoot(name)
}

func (a *API) describeStored(
	ctx context.Context,
	entry site.Entry,
	live map[string]site.Entry,
	problems map[string][]string,
) storedSite {
	out := storedSite{
		Name: entry.Name, Path: entry.Path, Version: entry.Version, Definition: entry.Definition,
		Root: rootOf(entry.Name, entry.Definition),
		Live: liveStatus(entry.Definition, live, entry.Name), Problems: nonNil(problems[entry.Name]),
	}
	if _, err := a.Guarded.List(ctx, out.Root); err == nil {
		out.RootExists = true
	}
	if entry.Definition != nil {
		out.MissingPacks = missingPacks(a.languages(), entry.Definition.Languages)
	}
	if contentSite := a.sites().Site(entry.Name); contentSite != nil {
		if cfg, err := theme.LoadSiteConfig(ctx, a.Guarded, contentSite); err == nil {
			out.Theme = cfg.ThemeName()
		}
	}
	return out
}

// problemsBySite sorts the problems of the sites of the working tree by the site they concern.
func (a *API) problemsBySite() map[string][]string {
	out := map[string][]string{}
	for _, p := range a.sites().Problems() {
		out[p.Site] = append(out[p.Site], p.Message)
	}
	return out
}

func (a *API) listSiteStore(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	ctx := r.Context()
	if err := a.Sites.Reload(ctx); err != nil { // what was written from outside a moment ago
		a.fail(w, r, err)
		return
	}
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	live, err := a.liveDefinitions(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	problems := a.problemsBySite()
	out := []storedSite{}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Name] = true
		out = append(out, a.describeStored(ctx, e, live, problems))
	}
	var gone []string
	for name := range live {
		if !seen[name] {
			gone = append(gone, name)
		}
	}
	sort.Strings(gone)
	for _, name := range gone {
		entry := live[name]
		out = append(
			out,
			storedSite{
				Name:       name,
				Path:       entry.Path,
				Definition: entry.Definition,
				Root:       rootOf(name, entry.Definition),
				Live:       "deleted",
				Problems:   []string{},
			},
		)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": out, "published": live != nil})
}

// hiddenByFunctions names a page or file of the site that the prefix of its functions in def would hide on its hosts
// (see site.Site.FunctionFolders), "" for none.
func (a *API) hiddenByFunctions(ctx context.Context, name string, def *site.Definition) string {
	contentSite := def.Site(name)
	for _, folder := range (&contentSite).FunctionFolders() {
		if entries, err := a.Guarded.List(ctx, contentSite.Root+folder); err == nil && len(entries) > 0 {
			return folder + "/" + entries[0].Name
		}
	}
	return ""
}

// siteRequest is what the dialogs of the UI send for a site.
type siteRequest struct {
	Name     string   `json:"name"` // creating only
	Hosts    []string `json:"hosts"`
	Default  bool     `json:"default"`
	Timezone string   `json:"timezone"`
	BaseURL  string   `json:"base_url"`
	Disabled bool     `json:"disabled"`
	Quota    string   `json:"quota"` // how much its media may take ("5GB"; "" the default of the configuration)
	// LanguageHosts: the further languages with hosts of their own (see site.Site.LanguageHosts); a language without
	// hosts and address has none
	LanguageHosts map[string]site.LanguageHost `json:"language_hosts"`
	// Fallbacks: for a language, the languages it falls back to, in order (see site.Site.Fallbacks); nil keeps those
	// the file names, {} takes them all away
	Fallbacks map[string][]string `json:"fallbacks"`
	// Accessibility: what the check of accessibility does for the site, tell or require (see site.Site.Accessibility)
	Accessibility string `json:"accessibility"`
	// Languages: the languages of the content, the default first (see site.Site.Languages)
	Languages []string `json:"languages"`
	// AI: the functions of the AI assistance the site uses (see site.Site.AI)
	AI []string `json:"ai"`
	// Plugins: the plugins the site uses, with its settings for each (see site.Site.Plugins); nil keeps those the file
	// names
	Plugins site.Plugins `json:"plugins"`
	// ExpectTranslations: the folders whose pages should be in every language (see site.Site.ExpectTranslations)
	ExpectTranslations []string `json:"expect_translations"`
	// Registration: how visitors get an account (see site.Site.Registration), RegistrationNotify who is told of it
	Registration       string   `json:"registration"`
	RegistrationNotify []string `json:"registration_notify"`
	// SignIn: the services visitors sign in through besides their password (see site.Site.SignIn)
	SignIn []string `json:"sign_in"`
	// FunctionsPrefix: where the live server has its functions on the hosts of the site (see
	// site.Site.FunctionsPrefix; "" the default, /-/); nil keeps what the file names
	FunctionsPrefix *string `json:"functions_prefix"`
	// BlockAICrawlers: its robots.txt asks the crawlers that collect for AI models to stay away (see
	// site.Site.BlockAICrawlers)
	BlockAICrawlers bool `json:"block_ai_crawlers"`
	// Comments: the settings of the comments of the visitors (see site.Site.Comments); settings without types switch
	// them off; nil keeps what the file names
	Comments *site.Comments `json:"comments"`
	// creating only: the theme of the new site (its _site.yaml); "" the built-in one
	Theme string `json:"theme"`
	// Title: what the editorial UI calls the site (see site.Site.Title); creating, also the title of its home page,
	// the name by default
	Title string `json:"title"`
	// changing only: the version of the file the change is based on ("" does not check)
	Version string `json:"version"`
	// Managers and Editors: the people of the site (see site.Site.Managers); nil keeps those the file names
	Managers *authz.People `json:"managers"`
	Editors  *authz.People `json:"editors"`
}

// definition is the definition the request describes, with the root it keeps ("" the default one). Hosts are written in
// lower case, once each.
func (in *siteRequest) definition(root string) *site.Definition {
	def := &site.Definition{
		Title:    strings.TrimSpace(in.Title),
		Default:  in.Default,
		Timezone: strings.TrimSpace(in.Timezone),
		BaseURL:  strings.TrimSpace(in.BaseURL),
		Disabled: in.Disabled,
		Quota:    strings.TrimSpace(in.Quota),

		Accessibility: strings.TrimSpace(in.Accessibility),
		Root:          root,
		Registration:  strings.TrimSpace(in.Registration),

		BlockAICrawlers: in.BlockAICrawlers,
	}
	if in.Comments != nil && len(in.Comments.Types) > 0 {
		def.Comments = in.Comments.Clone()
		def.Comments.Rules = strings.TrimSpace(def.Comments.Rules)
	}
	if in.FunctionsPrefix != nil {
		def.FunctionsPrefix = strings.TrimSpace(*in.FunctionsPrefix)
	}
	for _, address := range in.RegistrationNotify {
		address = strings.TrimSpace(address)
		same := func(known string) bool { return strings.EqualFold(known, address) }
		if address != "" && !slices.ContainsFunc(def.RegistrationNotify, same) {
			def.RegistrationNotify = append(def.RegistrationNotify, address)
		}
	}
	for _, name := range in.SignIn {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(def.SignIn, name) {
			def.SignIn = append(def.SignIn, name)
		}
	}
	for _, lang := range in.Languages {
		if lang = strings.TrimSpace(lang); lang != "" {
			def.Languages = append(def.Languages, lang)
		}
	}
	for _, function := range in.AI {
		if !slices.Contains(def.AI, function) {
			def.AI = append(def.AI, function)
		}
	}
	for name, settings := range in.Plugins {
		if def.Plugins == nil {
			def.Plugins = site.Plugins{}
		}
		kept := map[string]string{}
		for key, value := range settings {
			if value = strings.TrimSpace(value); value != "" {
				kept[key] = value
			}
		}
		def.Plugins[name] = kept
	}
	for _, folder := range in.ExpectTranslations {
		if folder = strings.TrimSpace(folder); strings.HasPrefix(folder, "/") {
			folder = path.Clean(folder) // "/events/" is "/events"
		}
		if folder != "" {
			def.ExpectTranslations = append(def.ExpectTranslations, folder)
		}
	}
	def.Hosts = cleanHosts(in.Hosts)
	for lang, address := range in.LanguageHosts {
		hosts, baseURL := cleanHosts(address.Hosts), strings.TrimSpace(address.BaseURL)
		if len(hosts) == 0 && baseURL == "" {
			continue
		}
		if def.LanguageHosts == nil {
			def.LanguageHosts = map[string]site.LanguageHost{}
		}
		def.LanguageHosts[strings.TrimSpace(lang)] = site.LanguageHost{Hosts: hosts, BaseURL: baseURL}
	}
	for lang, chain := range in.Fallbacks {
		var kept []string
		for _, other := range chain {
			if other = strings.TrimSpace(other); other != "" {
				kept = append(kept, other)
			}
		}
		if len(kept) == 0 {
			continue
		}
		if def.Fallbacks == nil {
			def.Fallbacks = map[string][]string{}
		}
		def.Fallbacks[strings.TrimSpace(lang)] = kept
	}
	if in.Managers != nil {
		def.Managers = in.Managers.Clean()
	}
	if in.Editors != nil {
		def.Editors = in.Editors.Clean()
	}
	return def
}

// cleanHosts are hosts as a definition keeps them: in lower case, once each, without empty ones.
func cleanHosts(in []string) []string {
	var out []string
	for _, host := range in {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" && !slices.Contains(out, host) {
			out = append(out, host)
		}
	}
	return out
}

func decodeSiteRequest(w http.ResponseWriter, r *http.Request, in any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// storeEntry returns the file of the site name in the working tree, or nil.
func storeEntry(entries []site.Entry, name string) *site.Entry {
	for i := range entries {
		if entries[i].Name == name {
			return &entries[i]
		}
	}
	return nil
}

// planStore works out a change of the site store: changes maps a name to its new definition (nil: the site goes).
// Making a site the default site takes that from the one that had it, so the changes may grow by that site. The answer
// is the changes to write and the problems the change would bring; those the store has already (a file written from
// outside) are not this change's to answer for.
// storeProblems are what keeps the sites of a site store (or a part of one, such as a host) from being served.
func storeProblems(entries []site.Entry) []site.Problem {
	sites, problems := site.Sites(entries)
	return append(problems, site.Build(sites, false).Problems()...)
}

func planStore(
	entries []site.Entry,
	changes map[string]*site.Definition,
) (map[string]*site.Definition, []site.Problem) {
	makesDefault := false
	for _, d := range changes {
		makesDefault = makesDefault || (d != nil && d.Default)
	}
	if makesDefault {
		for _, e := range entries {
			if _, changing := changes[e.Name]; !changing && e.Definition != nil && e.Definition.Default {
				cleared := *e.Definition
				cleared.Default = false
				changes[e.Name] = &cleared
			}
		}
	}
	before := map[string]bool{}
	for _, p := range storeProblems(entries) {
		before[p.String()] = true
	}
	var after []site.Entry
	for _, entry := range entries {
		if d, changing := changes[entry.Name]; changing {
			if d == nil {
				continue
			}
			entry.Definition, entry.Problem = d, ""
		}
		after = append(after, entry)
	}
	for name, d := range changes {
		if d != nil && storeEntry(entries, name) == nil {
			after = append(after, site.Entry{Name: name, Path: site.DefinitionPath(name), Definition: d})
		}
	}
	sort.Slice(after, func(i, j int) bool { return after[i].Name < after[j].Name })
	var fresh []site.Problem
	for _, p := range storeProblems(after) {
		if !before[p.String()] {
			fresh = append(fresh, p)
		}
	}
	return changes, fresh
}

// writeStore writes the planned changes and reads the site store again.
func (a *API) writeStore(ctx context.Context, changes map[string]*site.Definition) error {
	names := make([]string, 0, len(changes))
	for name := range changes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		changed := changes[name]
		if changed == nil {
			err := a.Guarded.Delete(ctx, site.DefinitionPath(name))
			if err != nil && !errors.Is(err, resource.ErrNotFound) {
				return err
			}
			continue
		}
		data, err := changed.Marshal()
		if err != nil {
			return err
		}
		if err := a.Guarded.Put(ctx, site.DefinitionPath(name), data); err != nil {
			return err
		}
	}
	return a.Sites.Reload(ctx)
}

func writeSiteProblems(w http.ResponseWriter, problems []site.Problem) {
	messages := make([]string, 0, len(problems))
	for _, p := range problems {
		messages = append(messages, p.String())
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": messages[0], "site_problems": messages})
}

// createSite: POST {"name", …}. A folder /sites/<name> that holds nothing yet gets a home page (and the chosen theme in
// its settings); a folder that holds content already becomes the content of the new site as it is ("adopted").
func (a *API) createSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	var in siteRequest
	if !decodeSiteRequest(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if problem := site.NameProblem(name); problem != "" {
		writeErr(w, http.StatusBadRequest, errors.New(problem))
		return
	}
	if in.Theme != "" {
		if _, err := theme.LoadByName(ctx, a.Guarded, in.Theme); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if storeEntry(entries, name) != nil {
		writeErr(w, http.StatusConflict, fmt.Errorf("the site %s exists already", name))
		return
	}
	changes, problems := planStore(entries, map[string]*site.Definition{name: in.definition("")})
	if len(problems) > 0 {
		writeSiteProblems(w, problems)
		return
	}
	if err := a.writeStore(ctx, changes); err != nil {
		a.fail(w, r, err)
		return
	}
	contentSite := a.sites().Site(name)
	if contentSite == nil {
		a.fail(w, r, fmt.Errorf("the site %s was written but is not read back", name))
		return
	}
	adopted, err := a.scaffold(ctx, contentSite, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "site created", "site", name, "hosts", contentSite.Hosts, "adopted", adopted,
		"user", who.User)
	entries, _ = site.ReadStore(ctx, a.Guarded)
	live, _ := a.liveDefinitions(ctx)
	out := a.describeStored(ctx, *storeEntry(entries, name), live, a.problemsBySite())
	writeJSON(w, http.StatusCreated, map[string]any{"site": out, "adopted": adopted})
}

// scaffold gives a new site a home page, and its theme in its settings, unless its folder holds files already: then
// they are its content.
func (a *API) scaffold(ctx context.Context, contentSite *site.Site, in siteRequest) (adopted bool, err error) {
	found := errors.New("found")
	err = resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(string) error { return found })
	if errors.Is(err, found) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = contentSite.Name
	}
	home, err := yaml.Marshal(&model.Model{Type: "page", Title: title})
	if err != nil {
		return false, err
	}
	if err := a.Guarded.Put(ctx, path.Join(contentSite.Root, "index.yaml"), home); err != nil {
		return false, err
	}
	if in.Theme != "" {
		if err := a.writeSiteConfig(ctx, contentSite, &theme.SiteConfig{Theme: in.Theme}); err != nil {
			return false, err
		}
	}
	return false, nil
}

// updateSite: PUT {"hosts", …, "version"} replaces the definition (its root stays). A stale version is a 409.
func (a *API) updateSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	name := r.PathValue("name")
	var in siteRequest
	if !decodeSiteRequest(w, r, &in) {
		return
	}
	if a.refuseWithWorkspaces(w, r, name) {
		return
	}
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entry := storeEntry(entries, name)
	if entry == nil {
		writeErr(w, http.StatusNotFound, errors.New("unknown site "+name))
		return
	}
	if in.Version != "" && in.Version != entry.Version {
		writeJSON(
			w,
			http.StatusConflict,
			map[string]any{
				"error":    "the site was changed by someone else in the meantime",
				"conflict": "changed",
				"version":  entry.Version,
			},
		)
		return
	}
	root := ""
	if entry.Definition != nil {
		root = entry.Definition.Root
	}
	def := in.definition(root)
	if entry.Definition != nil && in.Managers == nil {
		def.Managers = entry.Definition.Managers
	}
	if entry.Definition != nil && in.Editors == nil {
		def.Editors = entry.Definition.Editors
	}
	if entry.Definition != nil && in.Plugins == nil {
		def.Plugins = entry.Definition.Plugins
	}
	if entry.Definition != nil && in.FunctionsPrefix == nil {
		def.FunctionsPrefix = entry.Definition.FunctionsPrefix
	}
	if entry.Definition != nil && in.Fallbacks == nil {
		def.Fallbacks = entry.Definition.Fallbacks
	}
	if entry.Definition != nil && in.Comments == nil {
		def.Comments = entry.Definition.Comments
	}
	if entry.Definition != nil { // set in the statistics (see analytics_api.go) and per part (partpeople_api.go)
		def.Goals = entry.Definition.Goals
		def.AnalyticsScript = entry.Definition.AnalyticsScript
		def.AnalyticsConsent = entry.Definition.AnalyticsConsent
		def.Parts = entry.Definition.Parts
	}
	if entry.Definition != nil && def.FunctionsPrefix != entry.Definition.FunctionsPrefix {
		if hidden := a.hiddenByFunctions(ctx, name, def); hidden != "" {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": fmt.Sprintf("functions_prefix %s would hide %s: move it elsewhere first",
					cmp.Or(def.FunctionsPrefix, site.DefaultFunctionsPrefix), hidden),
				"code": "behind_functions",
			})
			return
		}
	}
	changes, problems := planStore(entries, map[string]*site.Definition{name: def})
	if len(problems) > 0 {
		writeSiteProblems(w, problems)
		return
	}
	if err := a.writeStore(ctx, changes); err != nil {
		a.fail(w, r, err)
		return
	}
	changed := changes[name]
	a.Log.InfoContext(r.Context(),
		"site changed",
		"site", name,
		"hosts", changed.Hosts,
		"default", changed.Default,
		"disabled", changed.Disabled,
		"user", who.User,
	)
	entries, _ = site.ReadStore(ctx, a.Guarded)
	live, _ := a.liveDefinitions(ctx)
	writeJSON(
		w,
		http.StatusOK,
		map[string]any{"site": a.describeStored(ctx, *storeEntry(entries, name), live, a.problemsBySite())},
	)
}

// siteContent is what lies in the folder of a site.
type siteContent struct {
	Files      []string `json:"files"` // the first ones, see maxListedFiles
	TotalFiles int      `json:"total_files"`
	Pages      int      `json:"pages"`
	Media      int      `json:"media"`
	Drafts     int      `json:"drafts"`
	files      []string
}

func (a *API) contentOf(ctx context.Context, root string) (*siteContent, error) {
	out := &siteContent{Files: []string{}}
	err := resource.WalkFiles(ctx, a.Raw, root, func(file string) error {
		out.files = append(out.files, file)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out.files)
	out.TotalFiles = len(out.files)
	for _, file := range out.files {
		switch {
		case model.IsMetaFile(file): // the metadata go with what they describe
		case model.IsModelFile(file) && !hiddenSegment(file):
			out.Pages++
		default:
			out.Media++
		}
	}
	out.Files = out.files
	if len(out.Files) > maxListedFiles {
		out.Files = out.Files[:maxListedFiles]
	}
	if a.Drafts != nil {
		drafts, err := a.Drafts.List(ctx, func(d *draft.Draft) bool { return strings.HasPrefix(d.Path, root+"/") })
		if err != nil {
			return nil, err
		}
		out.Drafts = len(drafts)
	}
	return out, nil
}

// renameSite: POST {"name", "dry_run"} gives a site another name. Its folder moves along when it is the default one
// (/sites/<old> → /sites/<new>), and with it the drafts of its pages and the tasks about it; a folder elsewhere (a root
// named in the definition) stays where it is. References within a site are relative to its root, so none has to change.
// The live servers keep the old name until the next publish.
func (a *API) renameSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	from := r.PathValue("name")
	var in struct {
		Name   string `json:"name"`
		DryRun bool   `json:"dry_run"`
	}
	if !decodeSiteRequest(w, r, &in) {
		return
	}
	to := strings.TrimSpace(in.Name)
	if problem := site.NameProblem(to); problem != "" {
		writeErr(w, http.StatusBadRequest, errors.New(problem))
		return
	}
	if a.refuseWithWorkspaces(w, r, from) {
		return
	}
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entry := storeEntry(entries, from)
	if refuseRename(w, entries, from, to) {
		return
	}
	renamed := *entry.Definition
	oldRoot := rootOf(from, entry.Definition)
	newRoot, moves := oldRoot, oldRoot == site.DefaultRoot(from)
	if moves {
		newRoot, renamed.Root = site.DefaultRoot(to), ""
		if _, err := a.Raw.List(ctx, newRoot); err == nil {
			writeErr(
				w,
				http.StatusConflict,
				fmt.Errorf("the folder %s exists already; move it away or choose another name", newRoot),
			)
			return
		}
	} else {
		renamed.Root = oldRoot
	}
	changes, problems := planStore(entries, map[string]*site.Definition{from: nil, to: &renamed})
	if len(problems) > 0 {
		writeSiteProblems(w, problems)
		return
	}
	plan := map[string]any{"from": from, "to": to, "root": oldRoot, "new_root": newRoot, "moves_folder": moves}
	var content *siteContent
	if moves {
		if content, err = a.contentOf(ctx, oldRoot); err != nil {
			a.fail(w, r, err)
			return
		}
		plan["content"] = content
	}
	if in.DryRun {
		plan["dry_run"] = true
		writeJSON(w, http.StatusOK, plan)
		return
	}

	// First a copy of the folder, so that a failure leaves the site as it was; then the definition; then the drafts;
	// the old folder last.
	if moves {
		if err := a.copySiteFolder(ctx, content, oldRoot, newRoot); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if err := a.writeStore(ctx, changes); err != nil {
		a.fail(w, r, err)
		return
	}
	if moves {
		a.moveSiteDrafts(ctx, oldRoot, newRoot)
		a.moveTasks(ctx, who.User, oldRoot, newRoot)
		a.movePreviewLinks(ctx, from, to, oldRoot, newRoot)
		a.removeSiteFolder(ctx, content, oldRoot, "a file of the renamed site stays in its old folder")
	} else {
		a.movePreviewLinks(ctx, from, to, "", "") // the links of the site go with its name
	}
	a.Log.InfoContext(r.Context(), "site renamed", "from", from, "to", to, "root", newRoot, "user", who.User)
	writeJSON(w, http.StatusOK, plan)
}

// refuseRename answers, and says so, when the site from cannot take the name to: it is unknown, its definition cannot
// be read, it has that name already, or another site has it.
func refuseRename(w http.ResponseWriter, entries []site.Entry, from, to string) bool {
	entry := storeEntry(entries, from)
	switch {
	case entry == nil:
		writeErr(w, http.StatusNotFound, errors.New("unknown site "+from))
	case entry.Definition == nil:
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Errorf("the definition of %s cannot be read (%s); correct it first", from, entry.Problem))
	case to == from:
		writeErr(w, http.StatusBadRequest, errors.New("the site has this name already"))
	case storeEntry(entries, to) != nil:
		writeErr(w, http.StatusConflict, fmt.Errorf("the site %s exists already", to))
	default:
		return false
	}
	return true
}

// copySiteFolder copies the files of a site from oldRoot to newRoot. If one cannot be copied, it removes the copies
// again, so the site stays as it was.
func (a *API) copySiteFolder(ctx context.Context, content *siteContent, oldRoot, newRoot string) error {
	var copied []string
	for _, file := range content.files {
		target := newRoot + strings.TrimPrefix(file, oldRoot)
		loaded, err := a.Raw.Get(ctx, file)
		if err == nil {
			err = a.Raw.Put(ctx, target, loaded.Data)
		}
		if err != nil {
			for _, done := range copied {
				_ = a.Raw.Delete(ctx, done)
			}
			a.pruneDirs(ctx, newRoot)
			return fmt.Errorf("copy %s: %w", file, err)
		}
		copied = append(copied, target)
	}
	return nil
}

// removeSiteFolder deletes the files of a site and what is left of its folder. A file that cannot be deleted stays
// (logged with warning): the site is gone either way.
func (a *API) removeSiteFolder(ctx context.Context, content *siteContent, root, warning string) {
	for _, file := range content.files {
		if err := a.Raw.Delete(ctx, file); err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.Log.WarnContext(ctx, warning, "path", file, "err", err)
		}
	}
	a.pruneDirs(ctx, root)
}

// moveSiteDrafts gives the drafts of the pages under oldRoot to the same pages under newRoot. A draft that stood on the
// page as it was stands on its copy (the copy has another version, but the same content).
func (a *API) moveSiteDrafts(ctx context.Context, oldRoot, newRoot string) {
	if a.Drafts == nil {
		return
	}
	drafts, err := a.Drafts.List(ctx, func(d *draft.Draft) bool { return strings.HasPrefix(d.Path, oldRoot+"/") })
	if err != nil {
		a.Log.ErrorContext(ctx, "moving the drafts of a renamed site failed", "err", err)
		return
	}
	for _, draft := range drafts {
		target := newRoot + strings.TrimPrefix(draft.Path, oldRoot)
		base := draft.Base
		if base == a.versionOf(ctx, draft.Path) {
			base = a.versionOf(ctx, target)
		}
		if err := a.Drafts.Move(ctx, draft, target, base); err != nil {
			a.Log.ErrorContext(ctx,
				"moving a draft along with its site failed",
				"from", draft.Path,
				"to", target,
				"user", draft.User,
				"err", err,
			)
		}
	}
}

// pruneDirs removes what is left of a folder that was emptied (empty directories), where the storage has real
// directories.
func (a *API) pruneDirs(ctx context.Context, dir string) {
	if pruner, ok := a.Raw.(resource.DirPruner); ok {
		if err := pruner.PruneEmptyDirs(ctx, dir); err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.Log.WarnContext(ctx, "empty folders stay", "path", dir, "err", err)
		}
	}
}

// deleteSite: POST {"dry_run", "keep_content"} deletes a site: its definition and the folder of its content with
// everything in it (and the drafts of its pages). With keep_content only the definition goes: the folder stays, a site
// no more. A folder that holds the root of another site, or a git repository, is not deleted from here. What goes waits
// in the trash ("trash"), as a page does, unless it is larger than the trash ("too_large_for_trash", which the dry run
// says beforehand). What was live stays live until the next publish, and a release brings it back (Restore).
func (a *API) deleteSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	name := r.PathValue("name")
	var in struct {
		DryRun      bool `json:"dry_run"`
		KeepContent bool `json:"keep_content"`
	}
	if !decodeSiteRequest(w, r, &in) {
		return
	}
	if a.refuseWithWorkspaces(w, r, name) {
		return
	}
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entry := storeEntry(entries, name)
	if entry == nil {
		writeErr(w, http.StatusNotFound, errors.New("unknown site "+name))
		return
	}
	if entry.Definition == nil && !in.KeepContent {
		writeErr(
			w,
			http.StatusUnprocessableEntity,
			fmt.Errorf(
				"the definition of %s cannot be read, so its folder is not known for certain; "+
					"correct it first, or delete the definition alone (keep_content)",
				name,
			),
		)
		return
	}
	root := rootOf(name, entry.Definition)
	plan := map[string]any{"site": name, "root": root, "keep_content": in.KeepContent, "blocked": []string{}}
	var content *siteContent
	if !in.KeepContent {
		if content, err = a.contentOf(ctx, root); err != nil {
			a.fail(w, r, err)
			return
		}
		plan["content"] = content
		blocked := a.blockedDeletion(name, root, content)
		if len(blocked) > 0 {
			plan["blocked"] = blocked
		}
		if len(blocked) > 0 && !in.DryRun {
			plan["error"] = blocked[0]
			writeJSON(w, http.StatusConflict, plan)
			return
		}
	}
	// The definition goes first, then the content, the settings of its folders last (see access.FolderMetaLast).
	files := []string{entry.Path}
	if content != nil {
		content.files = access.FolderMetaLast(content.files)
		files = append(files, content.files...)
	}
	if in.DryRun {
		plan["dry_run"] = true
		if a.Trash != nil {
			fits, err := a.Trash.Fits(ctx, a.Raw, files)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			plan["too_large_for_trash"] = !fits
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	item := trash.Item{Kind: trash.KindSite, Path: root, Site: name}
	if entry.Definition != nil {
		item.Title = entry.Definition.Title
	}
	kept, err := a.toTrash(ctx, who, item, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if kept.ID != "" {
		plan["trash"] = kept.ID
	}
	plan["too_large_for_trash"] = kept.TooLarge
	if err := a.writeStore(ctx, map[string]*site.Definition{name: nil}); err != nil {
		a.untrash(ctx, kept)
		a.fail(w, r, err)
		return
	}
	if !in.KeepContent {
		a.removeSiteFolder(ctx, content, root, "a file of the deleted site stays")
		if a.Drafts != nil {
			outside := func(d *draft.Draft) bool { return !strings.HasPrefix(d.Path, root+"/") }
			if _, err := a.Drafts.Prune(ctx, outside); err != nil {
				a.Log.ErrorContext(r.Context(), "dropping the drafts of a deleted site failed", "err", err)
			}
		}
	}
	a.Log.InfoContext(r.Context(), "site deleted", "site", name, "root", root, "keep_content", in.KeepContent,
		"user", who.User)
	writeJSON(w, http.StatusOK, plan)
}

// blockedDeletion says why the folder of a site may not be deleted from here: it holds the root of another site, or a
// git repository.
func (a *API) blockedDeletion(name, root string, content *siteContent) []string {
	var blocked []string
	for _, other := range a.sites().Sites() {
		if other.Name != name && strings.HasPrefix(other.Root+"/", root+"/") {
			blocked = append(blocked, fmt.Sprintf("the folder %s holds the site %s (%s)", root, other.Name, other.Root))
		}
	}
	for _, file := range content.files {
		if strings.Contains(file+"/", "/.git/") {
			return append(blocked, file+": a git repository inside the folder is not deleted from here")
		}
	}
	return blocked
}

// workspacesOn are the titles of the workspaces that work on a site.
func (a *API) workspacesOn(ctx context.Context, name string) ([]string, error) {
	if a.Workspaces == nil {
		return nil, nil
	}
	spaces, err := a.Workspaces.List(ctx)
	if err != nil {
		return nil, err
	}
	var titles []string
	for _, space := range spaces {
		if space.Site == name {
			titles = append(titles, space.Title)
		}
	}
	return titles, nil
}

// refuseWithWorkspaces refuses to rename or delete a site that workspaces work on (409): their changes lie at the
// paths of the site as it is. It says whether it did.
func (a *API) refuseWithWorkspaces(w http.ResponseWriter, r *http.Request, name string) bool {
	titles, err := a.workspacesOn(r.Context(), name)
	if err != nil {
		a.fail(w, r, err)
		return true
	}
	if len(titles) == 0 {
		return false
	}
	writeJSON(w, http.StatusConflict, map[string]any{
		"error":      "workspaces work on this site; publish or discard their changes and delete them first",
		"code":       "site_has_workspaces",
		"workspaces": titles,
	})
	return true
}
