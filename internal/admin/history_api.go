package admin

import (
	"bytes"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
)

// The history of a page (see publish.HistoryOf): the releases in which it came, changed or went, and the page as one
// of them holds it; where the audit keeps the content of every save, the saves as well (see journal.Saves), and the
// page as each saved it. The UI compares two of these states, or one of them with the working tree. Any other file as
// a release holds it is what the review of a request shows of the files it changes besides pages.

func (a *API) registerHistory(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/history/{path...}", a.need(RoleEditor, a.history))
	mux.HandleFunc("GET /_camus/api/saves/{sum}/models/{path...}", a.need(RoleEditor, a.stateModel))
	mux.HandleFunc("GET /_camus/api/releases/{id}/models/{path...}", a.needDecider(a.releaseModel))
	mux.HandleFunc("GET /_camus/api/releases/{id}/files/{path...}", a.needDecider(a.releaseFile))
}

// pageHistory is the history of a page with its saves, newest first: those of the working tree, or of the workspace
// the request works in, whose content the audit keeps (none where it keeps no content).
type pageHistory struct {
	*publish.FileHistory
	Saves []savedState `json:"saves"`
}

// savedState is a save of a page.
type savedState struct {
	SavedAt time.Time `json:"saved_at"`
	User    string    `json:"user,omitempty"`
	Kind    string    `json:"kind"`  // added | modified
	State   string    `json:"state"` // the SHA-256 of what it saved (see stateModel)
}

// history: the versions of a page and its saves, each newest first and at most ?limit=, and how the page in the
// working tree relates to the live one.
func (a *API) history(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	resourcePath, _, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	limit := queryLimit(r)
	history, err := a.Publisher.HistoryOf(r.Context(), a.Guarded, resourcePath, limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	saves, err := a.Saves.Of(r.Context(), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	answer := pageHistory{FileHistory: history, Saves: []savedState{}}
	for _, save := range slices.Backward(saves) {
		if len(answer.Saves) == limit {
			answer.Truncated = true
			break
		}
		kind := "modified"
		if save.Before == "" {
			kind = "added"
		}
		state := savedState{SavedAt: save.At, User: save.User, Kind: kind, State: save.After}
		answer.Saves = append(answer.Saves, state)
	}
	writeJSON(w, http.StatusOK, answer)
}

// stateModel: a page as it was saved with the content of the SHA-256 {sum}, in the form of GET /models (YAML, ordered
// data, type and title), where the journal names that save of it and the audit keeps its content.
func (a *API) stateModel(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	sum := r.PathValue("sum")
	data, err := a.Saves.Read(r.Context(), resourcePath, sum)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	doc := modelDoc{Path: resourcePath, Site: contentSite.Name, YAML: string(data), Version: sum, State: sum}
	doc.URL = publicURL(contentSite, resourcePath)
	doc.Hidden = doc.URL == ""
	doc.parse()
	writeJSON(w, http.StatusOK, doc)
}

// releaseModel: a page as a release holds it, in the form of GET /models (YAML, ordered data, type and title).
func (a *API) releaseModel(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	loaded, err := a.Publisher.FileIn(r.Context(), id, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	doc := modelDoc{
		Path: resourcePath, Site: contentSite.Name, YAML: string(loaded.Data), Version: loaded.Version, Release: id,
	}
	doc.URL = publicURL(contentSite, resourcePath)
	doc.Hidden = doc.URL == ""
	doc.parse()
	writeJSON(w, http.StatusOK, doc)
}

// releaseFile: a file as a release holds it, as it is. It is served as inert: nothing in it runs in the editorial UI,
// not even the script of a drawing (SVG). A file without a type of its own that is text is served as text.
func (a *API) releaseFile(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, err := resource.Clean(r.PathValue("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !a.admits(who, resourcePath) {
		a.fail(w, r, errUnknownSite)
		return
	}
	if a.refuseDefinition(w, who, resourcePath) {
		return
	}
	loaded, err := a.Publisher.FileIn(r.Context(), r.PathValue("id"), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	contentType := media.ContentType(resourcePath)
	if contentType == "application/octet-stream" && utf8.Valid(loaded.Data) && !bytes.ContainsRune(loaded.Data, 0) {
		contentType = "text/plain; charset=utf-8"
	}
	headers := w.Header()
	headers.Set("Content-Type", contentType)
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	// a file in a release does not change: the browser keeps it while the review goes back and forth
	headers.Set("Cache-Control", "private, max-age=3600")
	headers.Set("ETag", `"`+loaded.Version+`"`)
	_, _ = w.Write(loaded.Data) //nolint:gosec // G705: its type, nosniff and a sandbox
}
