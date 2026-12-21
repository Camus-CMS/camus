package plugins

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// The API of Camus for the plugins (see plugin.EnvAPI): what a plugin asks of Camus, where Camus otherwise asks the
// plugin. For now that is its store (see store.go). The editorial server answers it, as the one that keeps the data of
// the plugins: for a program it starts itself, at a socket in the directory of the plugin, which it names in the
// environment of the program; for a sidecar or a service, at APIPath<name>/ of its own address, which the operator of
// the plugin names in its environment. Either way a request carries the token of the plugin, the one Camus sends it,
// so that a plugin reaches its own store alone. A live server answers none: it keeps no data of the plugins.

// APIPath is where the editorial server answers the plugins that run elsewhere: APIPath + the name of the plugin + a
// path of the API.
const APIPath = "/_camus/plugin-api/"

// maxPut is the largest body of a write that is read: the data of a document, before it is made compact.
const maxPut = 2 * plugin.MaxDocument

// API answers the requests of the plugins that run elsewhere to the API of Camus, below APIPath; nil where the server
// gives the plugins none (a live server).
func (h *Host) API() http.Handler {
	if h == nil || !h.servesAPI {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, APIPath), "/")
		plug := h.Plugin(name)
		if plug == nil { // no token holds for it
			writeAPIError(w, http.StatusUnauthorized, errors.New("there is no plugin of that name"))
			return
		}
		http.StripPrefix(strings.TrimSuffix(APIPath, "/")+"/"+name, plug.api()).ServeHTTP(w, r)
	})
}

// api answers the requests of the plugin to the API of Camus, with its token.
func (p *Plugin) api() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+plugin.PathStore+"{collection}/{key...}", p.storeGet)
	mux.HandleFunc("PUT "+plugin.PathStore+"{collection}/{key...}", p.storePut)
	mux.HandleFunc("DELETE "+plugin.PathStore+"{collection}/{key...}", p.storeDelete)
	mux.HandleFunc("POST "+plugin.PathQuery+"{collection}", p.storeQuery)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := p.client.token
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			// a plugin elsewhere without a token: anybody who reaches the server could pass for it
			writeAPIError(w, http.StatusUnauthorized, errors.New("the plugin has no token (token_env, token_file), "+
				"and the API of Camus answers none without"))
			return
		}
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeAPIError(w, http.StatusUnauthorized, errors.New("the token is missing or wrong"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// serveAPI answers the program of the plugin at the socket of its API until ctx ends. The socket is there once it
// returns, before the program starts.
func (p *Plugin) serveAPI(ctx context.Context) (serve func(), err error) {
	_ = os.Remove(p.proc.api) // what a server that was killed left
	listener, err := net.Listen("unix", p.proc.api)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: p.api(), ReadHeaderTimeout: 10 * time.Second}
	return func() {
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shutdown(shutdown)
		}()
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			p.log.Error("the API of Camus for the plugin stopped", "plugin", p.Name, "err", err)
		}
	}, nil
}

// collection is the collection of the store of the plugin named in the request, as far as its right to a store holds;
// false where it answered the plugin why there is none.
func (p *Plugin) collection(w http.ResponseWriter, r *http.Request) (plugin.Collection, bool) {
	manifest, ok := p.Manifest()
	switch {
	case !ok:
		writeAPIError(w, http.StatusServiceUnavailable, errors.New("the server does not know the manifest of the "+
			"plugin yet"))
		return plugin.Collection{}, false
	case manifest.Store == nil:
		writeAPIError(w, http.StatusForbidden, errors.New("the plugin has no right to a store (store), or names none"))
		return plugin.Collection{}, false
	}
	name := r.PathValue("collection")
	for _, named := range manifest.Store.Collections {
		if named.Name == name {
			return named, true
		}
	}
	writeAPIError(w, http.StatusBadRequest, errNoCollection)
	return plugin.Collection{}, false
}

func (p *Plugin) storeGet(w http.ResponseWriter, r *http.Request) {
	named, ok := p.collection(w, r)
	if !ok {
		return
	}
	doc, err := p.store.get(r.Context(), named, r.PathValue("key"))
	if err != nil {
		p.storeFailed(w, r, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(doc.Version, 10)))
	writeAPI(w, http.StatusOK, doc)
}

func (p *Plugin) storePut(w http.ResponseWriter, r *http.Request) {
	named, ok := p.collection(w, r)
	if !ok {
		return
	}
	cond := condition{ifAbsent: strings.TrimSpace(r.Header.Get("If-None-Match")) == "*"}
	if match := r.Header.Get("If-Match"); match != "" {
		if cond.ifVersion, ok = versionOf(match); !ok {
			writeAPIError(w, http.StatusBadRequest, errors.New(`If-Match names no version ("3")`))
			return
		}
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxPut+1))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if len(data) > maxPut {
		writeAPIError(w, http.StatusRequestEntityTooLarge, errors.New("the document is too large"))
		return
	}
	doc, created, err := p.store.put(r.Context(), named, r.PathValue("key"), data, cond)
	if err != nil {
		p.storeFailed(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	w.Header().Set("ETag", strconv.Quote(strconv.FormatInt(doc.Version, 10)))
	writeAPI(w, status, doc)
}

func (p *Plugin) storeDelete(w http.ResponseWriter, r *http.Request) {
	named, ok := p.collection(w, r)
	if !ok {
		return
	}
	var version int64
	if match := r.Header.Get("If-Match"); match != "" {
		if version, ok = versionOf(match); !ok {
			writeAPIError(w, http.StatusBadRequest, errors.New(`If-Match names no version ("3")`))
			return
		}
	}
	if err := p.store.remove(r.Context(), named, r.PathValue("key"), version); err != nil {
		p.storeFailed(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *Plugin) storeQuery(w http.ResponseWriter, r *http.Request) {
	named, ok := p.collection(w, r)
	if !ok {
		return
	}
	var query plugin.Query
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&query); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := p.store.query(r.Context(), named, query)
	if err != nil {
		p.storeFailed(w, r, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

// storeFailed answers a request to the store that failed: with what the plugin did wrong, or, where the storage
// failed, 500 (logged).
func (p *Plugin) storeFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNoDocument):
		writeAPIError(w, http.StatusNotFound, err)
	case errors.Is(err, errPrecondition):
		writeAPIError(w, http.StatusPreconditionFailed, err)
	case errors.Is(err, errBadDocument), errors.Is(err, errBadQuery):
		writeAPIError(w, http.StatusBadRequest, err)
	case errors.Is(err, errStoreFull):
		writeAPIError(w, http.StatusInsufficientStorage, err)
	default:
		p.log.ErrorContext(r.Context(), "the store of a plugin failed", "plugin", p.Name,
			"collection", r.PathValue("collection"), "err", err)
		writeAPIError(w, http.StatusInternalServerError, errors.New("the store failed"))
	}
}

// versionOf reads the version an If-Match names: "3", or 3.
func versionOf(match string) (int64, bool) {
	match = strings.Trim(strings.TrimSpace(match), `"`)
	version, err := strconv.ParseInt(match, 10, 64)
	return version, err == nil && version > 0
}

func writeAPI(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, err error) {
	writeAPI(w, status, plugin.ErrorBody{Error: err.Error()})
}
