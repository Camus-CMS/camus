package admin

import (
	"encoding/csv"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
)

// The entries of the form pages of a site (see visitor/formpage.go): the form pages that have entries, the entries of
// each, the newest first, as CSV too, the files sent with an entry, and deleting them, one or all of a page.
// Publishers, as with the visitors: what visitors send is personal data. A form page in a hidden part of the site who
// asks does not see (see site.Site.SeesAddress) is not there for them, nor are its entries.
//
//	GET    /_camus/api/sites/{site}/forms                      the form pages with entries
//	GET    /_camus/api/sites/{site}/forms/entries?page=        the entries of one; with &format=csv as CSV
//	GET    /_camus/api/sites/{site}/forms/file?page=&id=&n=    the file number n of an entry, to download
//	DELETE /_camus/api/sites/{site}/forms/entries?page=[&id=]  an entry, without id every one of the page

func (a *API) registerForms(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/forms", a.needVisitors(a.listForms))
	mux.HandleFunc("GET /_camus/api/sites/{site}/forms/entries", a.needVisitors(a.listFormEntries))
	mux.HandleFunc("GET /_camus/api/sites/{site}/forms/file", a.needVisitors(a.formFile))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/forms/entries", a.needVisitors(a.deleteFormEntries))
}

func (a *API) listForms(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	forms, err := a.Visitors.Forms(r.Context(), contentSite)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	unseen := func(form visitor.FormInfo) bool { return !contentSite.SeesAddress(who, form.Page) }
	forms = slices.DeleteFunc(forms, unseen)
	if forms == nil {
		forms = []visitor.FormInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"forms": forms})
}

// errNoFormPage: the entries are those of a form page.
var errNoFormPage = errors.New("the entries of which form page (?page=/address)")

// formPageOf reads the address of the form page a request is about (?page=), and answers where it cannot be served:
// 400 for no address, 404 for one in a hidden part of the site who does not see.
func formPageOf(w http.ResponseWriter, r *http.Request, who *authz.Principal, contentSite *site.Site) (string, bool) {
	page := r.URL.Query().Get("page")
	switch {
	case !strings.HasPrefix(page, "/"):
		writeErr(w, http.StatusBadRequest, errNoFormPage)
		return "", false
	case !contentSite.SeesAddress(who, page):
		writeErr(w, http.StatusNotFound, resource.ErrNotFound)
		return "", false
	}
	return page, true
}

func (a *API) listFormEntries(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	page, ok := formPageOf(w, r, who, contentSite)
	if !ok {
		return
	}
	entries, err := a.Visitors.FormEntries(r.Context(), contentSite, page)
	if err != nil {
		visitorError(w, err)
		return
	}
	if entries == nil {
		entries = []visitor.FormEntry{}
	}
	if r.URL.Query().Get("format") == "csv" {
		writeEntriesCSV(w, contentSite.Name, page, entries)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// formFile answers with a file sent with an entry, as a download that the browser neither shows nor runs: a visitor
// sent it, and what it holds is not known.
func (a *API) formFile(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	query := r.URL.Query()
	number, err := strconv.Atoi(query.Get("n"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errNoFormPage)
		return
	}
	page, ok := formPageOf(w, r, who, contentSite)
	if !ok {
		return
	}
	file, data, err := a.Visitors.FormFile(r.Context(), contentSite, page, query.Get("id"), number)
	switch {
	case errors.Is(err, visitor.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "The file is not there (any more).")
		return
	case err != nil:
		visitorError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data) //nolint:gosec // G705: a download (attachment, octet-stream, sandbox), never shown as a page
}

func (a *API) deleteFormEntries(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	page, ok := formPageOf(w, r, who, contentSite)
	if !ok {
		return
	}
	query := r.URL.Query()
	err := a.Visitors.DeleteFormEntries(r.Context(), who.User, contentSite, page, query.Get("id"))
	switch {
	case errors.Is(err, visitor.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "The entry is not there (any more).")
	case err != nil:
		visitorError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// writeEntriesCSV answers with the entries of a form page as CSV, the oldest first: a column for the time and one for
// each label, in the order the fields had in the newest entry that had them (a form changes, its old entries keep
// their fields), the language last. As with the statistics: a byte order mark, and no cell begins as a formula.
func writeEntriesCSV(w http.ResponseWriter, siteName, page string, entries []visitor.FormEntry) {
	var labels []string
	for _, entry := range entries { // the newest first
		at := 0
		for _, field := range entry.Fields {
			if i := slices.Index(labels, field.Label); i >= 0 {
				at = i + 1
				continue
			}
			labels = slices.Insert(labels, at, field.Label)
			at++
		}
	}
	slug := strings.Trim(strings.ReplaceAll(page, "/", "-"), "-")
	if slug == "" {
		slug = "home"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "form-"+siteName+"-"+slug+".csv"))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte{0xef, 0xbb, 0xbf}) // the byte order mark of UTF-8
	out := csv.NewWriter(w)
	heads := append([]string{"time"}, labels...)
	_ = out.Write(append(heads, "language"))
	for _, entry := range slices.Backward(entries) {
		row := make([]string, len(heads)+1)
		row[0] = entry.At.UTC().Format(time.RFC3339)
		for _, field := range entry.Fields {
			if i := slices.Index(labels, field.Label); i >= 0 {
				row[i+1] = safeCell(field.Value)
			}
		}
		row[len(heads)] = entry.Lang
		_ = out.Write(row)
	}
	out.Flush()
}
