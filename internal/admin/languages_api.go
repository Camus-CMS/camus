package admin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Language packs (see package langpack) bring Camus in further languages: English and German are built in, others are
// folders under /languages in the working tree (like extensions), uploaded as a ZIP or installed from a catalog. The
// editorial server takes them at once; the live sites with the next publish. These endpoints list them, take an upload,
// remove one, and hand out the template to translate Camus into a language.

func (a *API) registerLanguages(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/languages", a.need(roleLanguages, a.listLanguages))
	mux.HandleFunc("GET /_camus/api/languages/{code}/template", a.need(roleLanguages, a.languageTemplate))
	mux.HandleFunc("PUT /_camus/api/languages/{code}", a.needTree(RoleAdmin, a.uploadLanguage))
	mux.HandleFunc("DELETE /_camus/api/languages/{code}", a.needTree(RoleAdmin, a.removeLanguage))
}

type languageInfo struct {
	Code        string `json:"code"`
	Name        string `json:"name,omitempty"` // in the language itself
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	theme.PackageFields
	// Builtin: Camus has the language built in; Installed: a pack of /languages has it (over the built-in one, where
	// both); Source: English, in which Camus is written.
	Builtin   bool `json:"builtin,omitempty"`
	Installed bool `json:"installed,omitempty"`
	Source    bool `json:"source,omitempty"`
	// Translated and Total: how many of the texts of Camus the language has, and how many there are (see
	// langpack.Coverage); Parts the same per file of a pack.
	Translated int               `json:"translated"`
	Total      int               `json:"total"`
	Parts      map[string][2]int `json:"parts,omitempty"`
	Formats    bool              `json:"formats"`            // it writes dates and numbers its own way
	Problems   []string          `json:"problems,omitempty"` // what of the installed pack was left out
	Error      string            `json:"error,omitempty"`    // why the installed pack cannot be read
	Origin     *packageOrigin    `json:"origin,omitempty"`   // the catalog it came from; none for one by hand
}

// listLanguages: GET /languages, the languages Camus has in the working tree, English and German first, with how much
// each translates.
func (a *API) listLanguages(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	folders, err := langpack.Installed(r.Context(), a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	builtin := langpack.Builtin()
	packs := []*langpack.Pack{builtin.Pack("de")}
	for _, folder := range folders {
		if folder.Pack != nil {
			packs = append(packs, folder.Pack)
		}
	}
	set := langpack.NewSet(packs...)
	out := []languageInfo{}
	byCode := map[string]int{}
	add := func(info languageInfo) *languageInfo {
		if i, ok := byCode[info.Code]; ok {
			return &out[i]
		}
		byCode[info.Code] = len(out)
		out = append(out, info)
		return &out[len(out)-1]
	}
	for _, language := range builtin.Languages() {
		add(languageInfo{Code: language.Code, Builtin: true, Source: language.Code == "en"})
	}
	for _, folder := range folders {
		info := add(languageInfo{Code: folder.Name})
		info.Installed = true
		if info.Origin, err = a.origin(r.Context(), theme.KindLanguage, folder.Name); err != nil {
			a.fail(w, r, err)
			return
		}
		if folder.Err != nil {
			info.Error = folder.Err.Error()
			continue
		}
		pack := folder.Pack
		info.Version, info.Description, info.Author = pack.Info.Version, pack.Info.Description, pack.Info.Author
		info.PackageFields = theme.PackageFields{
			License: pack.Info.License, Homepage: pack.Info.Homepage, Camus: pack.Info.Camus,
		}
		info.Problems = pack.Problems
	}
	for i := range out {
		info := &out[i]
		pack := set.Pack(info.Code)
		if pack == nil { // a pack that cannot be read
			continue
		}
		info.Name, info.Formats = pack.Info.Name, pack.Formats != nil
		if info.Source {
			continue
		}
		coverage := langpack.CoverageOf(pack)
		info.Translated, info.Total, info.Parts = coverage.Translated(), coverage.Total(), map[string][2]int{}
		for part, counts := range coverage {
			info.Parts[string(part)] = counts
		}
	}
	slices.SortStableFunc(out, func(one, other languageInfo) int {
		switch {
		case one.Builtin != other.Builtin:
			if one.Builtin {
				return -1
			}
			return 1
		case one.Builtin:
			return 0 // English, then German
		}
		return strings.Compare(one.Code, other.Code)
	})
	writeJSON(w, http.StatusOK, out)
}

// languageTemplate: GET /languages/{code}/template is the template of a pack for the language (see
// langpack.Set.Template), with the translations the working tree has for it.
func (a *API) languageTemplate(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	code := r.PathValue("code")
	if !langpack.ValidCode(code) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid language code (like fr or pt-BR)"))
		return
	}
	data, err := a.languages().Template(code)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	headers := w.Header()
	headers.Set("Content-Type", "application/zip")
	headers.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.zip"`, code))
	headers.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data) //nolint:gosec // G705: a ZIP to download, which nosniff keeps from being read as HTML
}

// uploadLanguage: PUT /languages/{code} with the ZIP of a pack as the body (its folder may be at the top, as the
// template has it). The pack must be for the language code; what is wrong with some of its texts leaves only those out
// and is answered as its problems. /languages/<code> in the working tree is replaced.
func (a *API) uploadLanguage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !langpack.ValidCode(code) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid language code (like fr or pt-BR)"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, catalog.MaxPackageSize))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	_, files, err := theme.ReadZip(data, theme.DefaultZipLimits, theme.KindLanguage)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pkg, err := theme.LoadPackage(r.Context(), theme.KindLanguage, code, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.replaceDir(r.Context(), theme.KindLanguage.Dir(code), files); err != nil {
		a.fail(w, r, err)
		return
	}
	langpack.Forget()
	coverage := langpack.CoverageOf(pkg.Language)
	a.Log.InfoContext(r.Context(), "language pack uploaded", "language", code, "version", pkg.Version,
		"translated", coverage.Translated(), "problems", len(pkg.Language.Problems), "user", who.User)
	writeJSON(w, http.StatusCreated, map[string]any{
		"code": code, "name": pkg.Title, "version": pkg.Version, "files": len(files),
		"translated": coverage.Translated(), "total": coverage.Total(), "problems": nonNil(pkg.Language.Problems),
	})
}

// missingPacks are the languages of the content of a site (those it names, or the default language) that Camus has no
// pack for, neither its own nor one of its base language (see langpack.Set.Resolve): what Camus shows its visitors in
// them (search, forms, accounts, the page not found, dates) and the e-mails it sends them are in English. English
// needs none.
func missingPacks(set *langpack.Set, languages []string) []string {
	if len(languages) == 0 {
		languages = []string{site.DefaultLanguage}
	}
	out := []string{}
	for _, lang := range languages {
		base, _, _ := strings.Cut(lang, "-")
		if base != "en" && set.Resolve(lang) == "en" && !slices.Contains(out, lang) {
			out = append(out, lang)
		}
	}
	return out
}

// sitePacks names a site whose languages lack a pack (see missingPacks).
type sitePacks struct {
	Site      string   `json:"site"`
	Languages []string `json:"languages"`
}

// packsOfPublish are the sites a publish of diff goes to whose languages lack a pack in the working tree: those it
// changes, or every site where it changes a language pack. The dry run names them, so that whoever publishes knows
// that visitors see the texts of Camus in English there; it does not keep anybody from publishing.
func (a *API) packsOfPublish(who *authz.Principal, diff *publish.Diff) []sitePacks {
	out := []sitePacks{}
	if diff == nil {
		return out
	}
	every, names := false, map[string]bool{}
	for _, group := range diff.Groups {
		if name, ok := strings.CutPrefix(group.Scope, "site:"); ok {
			names[name] = true
		} else if strings.HasPrefix(group.Scope, "language:") {
			every = true
		}
	}
	set := a.languages()
	for _, contentSite := range a.admittedSites(who) {
		if contentSite.IsLibrary() || !every && !names[contentSite.Name] {
			continue
		}
		if missing := missingPacks(set, contentSite.Languages); len(missing) > 0 {
			out = append(out, sitePacks{Site: contentSite.Name, Languages: missing})
		}
	}
	return out
}

// removeLanguage: DELETE /languages/{code} removes the installed pack from the working tree; what it translated shows
// in English again, or as the built-in pack has it.
func (a *API) removeLanguage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	code := r.PathValue("code")
	if !langpack.ValidCode(code) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid language code (like fr or pt-BR)"))
		return
	}
	a.removePackage(w, r, who, theme.KindLanguage, code, nil)
}
