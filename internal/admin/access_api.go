package admin

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Who may see the pages and files of a site on the live server, their metadata say (see package access): the field
// "access" of a page, of a file or folder (in its _meta), and of the site settings for the whole site. A page, a file
// and a folder carry theirs through the endpoints that write their metadata; only a publisher may change one (the
// working tree refuses it from anybody else, see access.Guard).
//
//	GET /_camus/api/sites/{site}/access                 every setting of the site and the problems, the roles they
//	                                                    name, the times of the folders from which their pages are
//	                                                    off the net, and whether the user may change them
//	GET /_camus/api/sites/{site}/access?path=/a/b       who may see a page, file (or with folder=true a folder): its
//	                                                    own setting, what holds without it, what the original of a
//	                                                    translation says, and the roles the settings name
//	PUT /_camus/api/sites/{site}/access                 {"access": [...] | null}: the setting of the whole site
//	                                                    (role publisher)
//
// From when the live site no longer shows a page, or the pages and files of a folder, the same metadata say
// (offline_at, see access.Index.OfflineOf); for the whole site, those of its settings, which only a publisher changes:
//
//	GET /_camus/api/sites/{site}/offline                {"offline_at": "2027-01-10T18:00"}: as written ("" for none)
//	PUT /_camus/api/sites/{site}/offline                {"offline_at": "2027-01-10T18:00" | null}: from when the live
//	                                                    site shows none of the pages and files of the site, a date
//	                                                    alone from the start of that day, in the time zone of the site
//	                                                    unless it names one (role publisher)
func (a *API) registerAccess(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/access", a.need(RoleEditor, a.getAccess))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/access", a.need(RoleEditor, a.putSiteAccess))
	mux.HandleFunc("GET /_camus/api/sites/{site}/offline", a.need(RoleEditor, a.getSiteOffline))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/offline", a.need(RoleEditor, a.putSiteOffline))
}

// accessIndex is the index of who may see the pages and files of a site in the working tree.
func (a *API) accessIndex(ctx context.Context, contentSite *site.Site) (*access.Index, error) {
	return a.Access.Index(ctx, a.Guarded, contentSite)
}

// addressAccess is who may see one address (see getAccess).
type addressAccess struct {
	Path string `json:"path"`
	// Own is the setting of the page, file or folder itself (nil: none); Above what holds without it.
	Own   access.Who      `json:"own"`
	Above access.Decision `json:"above"`
	// Original is what protects the original of a translation as well, at its address OriginalPath; nil when it is
	// no translation or its original is public.
	Original     *access.Decision `json:"original,omitempty"`
	OriginalPath string           `json:"original_path,omitempty"`
	Roles        []string         `json:"roles"` // the roles the settings of the site name (to offer them)
	// OfflineAt is from when the live site no longer shows the page or file at the address, or with folder the pages
	// and files of the folder (RFC 3339, see access.Index.OfflineOf); OfflineFrom the folder whose time it is ("" for
	// that of the page itself), Offline whether the time has come.
	OfflineAt   string `json:"offline_at,omitempty"`
	OfflineFrom string `json:"offline_from,omitempty"`
	Offline     bool   `json:"offline,omitempty"`
}

func (a *API) getAccess(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	ctx := r.Context()
	index, err := a.accessIndex(ctx, contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if address := r.URL.Query().Get("path"); address != "" {
		answer, err := a.addressAccess(ctx, contentSite, index, path.Clean("/"+address),
			r.URL.Query().Get("folder") == "true")
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, answer)
		return
	}
	offline := map[string]string{} // the resource path of a folder → from when its pages and files are off the net
	for folder, at := range index.FolderTimes() {
		offline[path.Join(contentSite.Root, folder)] = at.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":   index.Settings(),
		"problems":   index.Problems(),
		"roles":      index.Roles(),
		"offline":    offline,
		"may_change": contentSite.Publishes(who),
	})
}

func (a *API) addressAccess(
	ctx context.Context, contentSite *site.Site, index *access.Index, address string, folder bool,
) (*addressAccess, error) {
	answer := &addressAccess{Path: address, Roles: index.Roles()}
	answer.Own, answer.Above = index.Own(address, folder), index.Above(address, folder)
	if at, from := index.OfflineOf(address, folder); !at.IsZero() {
		answer.OfflineAt, answer.OfflineFrom, answer.Offline = at.Format(time.RFC3339), from, !time.Now().Before(at)
	}
	translations, err := a.translations.Index(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	if original := translations.Address(address); original != address {
		if decision := index.Of(original); !decision.Who.IsPublic() {
			answer.Original, answer.OriginalPath = &decision, original
		}
	}
	return answer, nil
}

// putSiteAccess sets who may see the whole site: meta.access of its settings (_site.yaml); null takes it away.
func (a *API) putSiteAccess(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.publishedSite(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		Access any `json:"access"`
	}
	if !readBody(w, r, &in) {
		return
	}
	setting, err := access.Parse(in.Access)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	var value any
	if setting != nil {
		value = []string(setting)
	}
	if !a.setSiteMeta(w, r, contentSite, access.Field, value) {
		return
	}
	a.Log.InfoContext(r.Context(), "access of the site changed", "site", contentSite.Name, "access", setting.String(),
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"site": contentSite.Name, "access": setting})
}

// setSiteMeta sets one field of the metadata of the site settings (_site.yaml), or with nil takes it away. It reports
// whether it did; if not, it has answered.
func (a *API) setSiteMeta(
	w http.ResponseWriter, r *http.Request, contentSite *site.Site, field string, value any,
) bool {
	ctx := r.Context()
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	cfg, err := theme.LoadSiteConfig(ctx, a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return false
	}
	meta := maps.Clone(cfg.Meta)
	if meta == nil {
		meta = map[string]any{}
	}
	if value == nil {
		delete(meta, field)
	} else {
		meta[field] = value
	}
	cfg.Meta = meta
	if len(meta) == 0 {
		cfg.Meta = nil
	}
	if err := a.writeSiteConfig(ctx, contentSite, cfg); err != nil {
		a.fail(w, r, err)
		return false
	}
	return true
}

// getSiteOffline answers from when the live site shows none of the pages and files of the site, as the site settings
// say it (meta.offline_at), for the editor of the time; "" for none.
func (a *API) getSiteOffline(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	written := ""
	switch value := cfg.Meta[model.OfflineField].(type) {
	case nil:
	case string:
		written = value
	case time.Time: // YAML reads a time with a zone as one
		written = value.Format(time.RFC3339)
	default:
		written = fmt.Sprint(value)
	}
	writeJSON(w, http.StatusOK, map[string]any{"site": contentSite.Name, "offline_at": written})
}

// putSiteOffline sets from when the live site shows none of the pages and files of the site: meta.offline_at of its
// settings (_site.yaml), as offline_at does for a folder; null or "" takes it away. Like every change, the time counts
// once it is published.
func (a *API) putSiteOffline(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.publishedSite(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		OfflineAt *string `json:"offline_at"`
	}
	if !readBody(w, r, &in) {
		return
	}
	var value any
	if in.OfflineAt != nil && strings.TrimSpace(*in.OfflineAt) != "" {
		text := strings.TrimSpace(*in.OfflineAt)
		if _, _, ok := model.ParseTime(text, contentSite.Location()); !ok {
			writeErr(w, http.StatusUnprocessableEntity,
				fmt.Errorf("%s: %q is no date or time, like 2027-01-10 or 2027-01-10T18:00", model.OfflineField, text))
			return
		}
		value = text
	}
	if !a.setSiteMeta(w, r, contentSite, model.OfflineField, value) {
		return
	}
	a.Log.InfoContext(r.Context(), "offline time of the site changed", "site", contentSite.Name, "offline_at", value,
		"user", who.User)
	written, _ := value.(string)
	writeJSON(w, http.StatusOK, map[string]any{"site": contentSite.Name, "offline_at": written})
}

// relocationAccess finds what a move or a copy would show to more people than now: each page and file of the plan
// that is protected where it is and less so where it goes. Who publishes the site it goes to is told (warnings);
// anybody else may not do it (conflicts).
func (a *API) relocationAccess(ctx context.Context, plan *relocationPlan, who *authz.Principal) error {
	type sitePair struct{ from, to *site.Site }
	pairs := map[sitePair]map[string]string{}
	for _, file := range plan.Files {
		from, to := a.sites().ForResource(file.From), a.sites().ForResource(file.To)
		if from == nil || to == nil || from.IsLibrary() || to.IsLibrary() {
			continue
		}
		key := sitePair{from, to}
		if pairs[key] == nil {
			pairs[key] = map[string]string{}
		}
		pairs[key][file.From] = file.To
	}
	keys := make([]sitePair, 0, len(pairs))
	for key := range pairs {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].from.Name+"|"+keys[i].to.Name < keys[j].from.Name+"|"+keys[j].to.Name
	})
	for _, key := range keys {
		var looser []string
		publisher := key.to.Publishes(who) // who publishes the site it lands in decides who sees it there
		before, err := a.accessIndex(ctx, key.from)
		if err != nil {
			return err
		}
		target := before
		if key.to != key.from {
			if target, err = a.accessIndex(ctx, key.to); err != nil {
				return err
			}
		}
		after := target.Moved(before, pairs[key], !plan.request.Move)
		for _, file := range plan.Files {
			if pairs[key][file.From] != file.To || model.IsMetaFile(file.From) {
				continue
			}
			if message := looserAt(key.from, key.to, before, after, file, publisher); message != "" {
				looser = append(looser, message)
			}
		}
		if publisher {
			plan.Warnings = append(plan.Warnings, looser...)
		} else {
			plan.Conflicts = append(plan.Conflicts, looser...)
		}
	}
	return nil
}

// looserAt says how a page or file of a move or a copy from the site from to the site to would be visible to more
// people where it goes than where it is ("" when it would not): before are the settings of access of from, after those
// of to once it is done.
func looserAt(from, to *site.Site, before, after *access.Index, file plannedFile, publisher bool) string {
	was, wasOK := addressOf(from, file.From)
	now, nowOK := addressOf(to, file.To)
	if !wasOK || !nowOK {
		return ""
	}
	if then, next := before.Of(was).Who, after.Of(now).Who; !next.Within(then) {
		return accessMessage(publisher, now, next, then)
	}
	return ""
}

// addressOf is the address of a page or file of a site.
func addressOf(contentSite *site.Site, resourcePath string) (string, bool) {
	if model.IsModelFile(resourcePath) {
		return contentSite.PublicPath(resourcePath)
	}
	return contentSite.Rel(resourcePath)
}

// accessMessage says that a page or file would be visible to more people (the UI knows the wording).
func accessMessage(publisher bool, address string, now, then access.Who) string {
	if publisher {
		return fmt.Sprintf("%s will be visible to %s (now: %s)", address, now, then)
	}
	return fmt.Sprintf("only a publisher may make %s visible to %s (now: %s)", address, now, then)
}
