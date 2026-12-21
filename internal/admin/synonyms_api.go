package admin

import (
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// The words the search of a site takes for one another (see search.Synonyms) are part of its settings (_site.yaml,
// fields.synonyms): like every change, they count on the live site once they are published, and in the preview at once.
//
//	GET /_camus/api/sites/{site}/synonyms    {"site", "languages", "synonyms": {"de": ["Auto, PKW", …]}, "version",
//	                                         "problems": [...], "changes"}: the rules of each language as written, the
//	                                         lines that are no rule, whether the user may change them
//	PUT /_camus/api/sites/{site}/synonyms    {"synonyms": {…}, "version", "force"}: the rules of every language (role
//	                                         publisher of the site); a line that is no rule is a 422 with the
//	                                         problems, a version that is no longer the one of the settings a 409

// siteLanguages are the languages of a site, the default first.
func siteLanguages(contentSite *site.Site) []string {
	if len(contentSite.Languages) == 0 {
		return []string{contentSite.Language()}
	}
	return contentSite.Languages
}

func (a *API) getSynonyms(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	_, problems := search.ParseSynonyms(cfg.Synonyms)
	out := map[string]any{
		"site":      contentSite.Name,
		"languages": siteLanguages(contentSite),
		"synonyms":  nonNilLists(cfg.Synonyms),
		"problems":  nonNil(problems),
		"version":   "",
		"changes":   contentSite.Publishes(who),
	}
	if stat, err := resource.StatOf(r.Context(), a.Guarded, theme.SiteFilePath(contentSite)); err == nil {
		out["version"] = stat.Version
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putSynonyms(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.publishedSite(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		Synonyms map[string][]string `json:"synonyms"`
		Version  string              `json:"version"` // of _site.yaml, as read; "" for a site without one
		Force    bool                `json:"force"`   // over a newer version (after the user was asked)
	}
	if !readBody(w, r, &in) {
		return
	}
	languages := siteLanguages(contentSite)
	lists := map[string][]string{}
	var problems []search.SynonymProblem
	for lang, lines := range in.Synonyms {
		if !slices.Contains(languages, lang) {
			problems = append(problems, search.NewSynonymProblem(lang, 0, "", search.ProblemLanguage))
			continue
		}
		var kept []string
		for _, line := range lines {
			if text := strings.TrimSpace(line); text != "" {
				kept = append(kept, text)
			}
		}
		lists[lang] = kept
	}
	if _, wrong := search.ParseSynonyms(in.Synonyms); len(wrong) > 0 || len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "lines that are no rule", "problems": append(problems, wrong...),
		})
		return
	}
	resourcePath := theme.SiteFilePath(contentSite)
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if !in.Force && a.refuseStaleSiteConfig(w, r, in.Version, resourcePath) {
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	cfg.SetSynonyms(lists)
	if err := a.writeSiteConfig(r.Context(), contentSite, cfg); err != nil {
		a.fail(w, r, err)
		return
	}
	rules := 0
	for _, lines := range cfg.Synonyms {
		rules += len(lines)
	}
	a.Log.InfoContext(r.Context(), "synonyms of the search changed", "site", contentSite.Name, "lines", rules,
		"user", who.User)
	out := map[string]any{"site": contentSite.Name, "synonyms": nonNilLists(cfg.Synonyms), "version": ""}
	if stat, err := resource.StatOf(r.Context(), a.Guarded, resourcePath); err == nil {
		out["version"] = stat.Version
	}
	writeJSON(w, http.StatusOK, out)
}

// nonNilLists is lists, or an empty map for none (JSON {}, not null).
func nonNilLists(lists map[string][]string) map[string][]string {
	if lists == nil {
		return map[string][]string{}
	}
	return lists
}
