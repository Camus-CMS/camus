package admin

// Redirects for the addresses visitors asked for in vain (see the statistics, analytics_api.go): a page of the type
// redirect at the address, which sends on to a page of the site or a web address, or says that what was there is
// gone for good (status 410), with every address below it too where asked (fields.below, see render.RedirectType).
// It is a page as every other: the link check, publishing, the history and the trash take it as they take a page.
//
//	POST /_camus/api/sites/{site}/redirects   {address, target, status, below}   → 201 {path, address}

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
)

func (a *API) registerRedirects(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/sites/{site}/redirects", a.need(RoleEditor, a.createRedirect))
}

// redirectRequest is a redirect to make: the address it is at (as the statistics name it), where it sends to (a page
// of the site, ref:/… or its address /…, or a web address; none for 410), its status (301 unless said otherwise) and
// whether every address below it is sent on as well.
type redirectRequest struct {
	Address string `json:"address"`
	Target  string `json:"target"`
	Status  int    `json:"status"`
	Below   bool   `json:"below"`
}

// The statuses a redirect page has: moved for good or for now, and gone.
var redirectStatuses = map[int]bool{
	http.StatusMovedPermanently: true, http.StatusFound: true, http.StatusTemporaryRedirect: true,
	http.StatusPermanentRedirect: true, http.StatusGone: true,
}

// Errors of a redirect to make.
var (
	errRedirectAddress = errors.New("address: an address of the site, such as /old/page, not one of its own files " +
		"(_ or .), nor the view of one (.json)")
	errRedirectTarget = errors.New("target: a page of the site (ref:/… or /…) or a web address (https://…)")
	errRedirectStatus = errors.New("status: 301, 302, 307, 308 or 410")
)

func (a *API) createRedirect(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var body redirectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	address, ok := redirectAddress(body.Address)
	if !ok {
		writeErr(w, http.StatusBadRequest, errRedirectAddress)
		return
	}
	if body.Status == 0 {
		body.Status = http.StatusMovedPermanently
	}
	if !redirectStatuses[body.Status] {
		writeErr(w, http.StatusBadRequest, errRedirectStatus)
		return
	}
	target := ""
	if body.Status != http.StatusGone {
		if target, ok = redirectTarget(body.Target); !ok {
			writeErr(w, http.StatusBadRequest, errRedirectTarget)
			return
		}
	}
	ctx := r.Context()
	for _, candidate := range contentSite.Candidates(address) {
		taken, err := a.Guarded.Exists(ctx, candidate)
		if err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.fail(w, r, err)
			return
		}
		if taken {
			writeErr(w, http.StatusConflict, fmt.Errorf("a page is at %s already: %s", address, candidate))
			return
		}
	}
	resourcePath := path.Join(contentSite.Root, address) + ".yaml"
	if err := a.mayWrite(ctx, who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	// the title is in the language of the pages there, as that of the redirect a move leaves (see redirectPage)
	lang := contentSite.LanguageOf(address)
	title := a.languages().String(lang, langpack.Site, "Redirect from {address}")
	if body.Status == http.StatusGone {
		title = a.languages().String(lang, langpack.Site, "Gone: {address}")
	}
	title = fillParams(title, map[string]string{"address": address})
	if err := a.Guarded.Put(ctx, resourcePath, redirectModel(title, target, body.Status, body.Below)); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "redirect made", "path", resourcePath, "status", body.Status, "user", who.User)
	writeJSON(w, http.StatusCreated, map[string]string{"path": resourcePath, "address": address})
}

// redirectAddress is the address of a page that a redirect at an address the statistics name gets: cleaned, without
// the ending .html, which names the page itself; false for the root, for one of the files of the site or a hidden
// one (a part that begins with _ or .), and for the view of a page (.json, .ics, .rss, .js).
func redirectAddress(given string) (string, bool) {
	address := path.Clean("/" + strings.TrimSpace(given))
	address = strings.TrimSuffix(address, ".html")
	if address == "/" || address == "." || model.IsModelFile(address) || render.IsSiteFile(path.Base(address)) {
		return "", false
	}
	for _, part := range strings.Split(address[1:], "/") {
		if part == "" || strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return "", false
		}
	}
	switch path.Ext(address) {
	case ".json", ".ics", ".rss", ".js":
		return "", false
	}
	return address, true
}

// redirectTarget is the target of a redirect as the page writes it: ref:/… for a page of the site (an address /…
// becomes one), a web address as it is.
func redirectTarget(given string) (string, bool) {
	target := strings.TrimSpace(given)
	switch {
	case strings.HasPrefix(target, "ref:/"), strings.HasPrefix(target, "https://"),
		strings.HasPrefix(target, "http://"):
		return target, !strings.ContainsAny(target, " \n\t")
	case strings.HasPrefix(target, "/"):
		return "ref:" + path.Clean(target), true
	}
	return "", false
}

// redirectModel is the page of a redirect: to target with status, or gone (410, without a target); below: for every
// address below its own as well.
func redirectModel(title, target string, status int, below bool) []byte {
	quoted := func(text string) string { // a string in YAML, which reads one of JSON
		out, _ := json.Marshal(text)
		return string(out)
	}
	page := fmt.Sprintf("type: %s\ntitle: %s\nfields:\n", render.RedirectType, quoted(title))
	if target != "" {
		page += "  target: " + quoted(target) + "\n"
	}
	page += fmt.Sprintf("  status: %d\n", status)
	if below {
		page += "  below: true\n"
	}
	return []byte(page)
}
