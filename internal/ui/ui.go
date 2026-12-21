// Package ui serves the editorial UI: static HTML/CSS/JS without a build step
// and without dependencies, embedded into the binary. It talks exclusively to the admin API.
package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
)

//go:embed web
var embedded embed.FS

// Strict content security policy: only own scripts and styles (no inline code), frames only
// from the same origin (page preview).
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; " +
	"connect-src 'self'; frame-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'"

var types = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
	".png":  "image/png",
	".json": "application/json",
	".txt":  "text/plain; charset=utf-8",
	".ico":  "image/x-icon",
}

// Handler serves /_camus/ui/… for users with the role "editor". languages are the language packs of the UI (those of
// the working tree, see langpack.For); nil: the built-in ones.
func Handler(policy *authz.Policy, languages func() *langpack.Set) http.Handler {
	if languages == nil {
		languages = langpack.Builtin
	}
	files, _ := fs.Sub(embedded, "web")
	var mu sync.Mutex
	etags := map[string]string{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pr := policy.Authenticate(r)
		if pr == nil {
			if target, ok := policy.LoginRedirect(r); ok {
				http.Redirect(w, r, target, http.StatusFound) //nolint:gosec // G710: the login page of the policy
				return
			}
			http.Error(w, authz.ErrUnauthenticated.Error(), http.StatusUnauthorized)
			return
		}
		// The UI (JS/CSS) is not secret and goes to every signed-in account: even somebody who has to change the
		// password or has no role yet needs it (password change, notice, logout). What a person may do is checked by
		// every API request.
		name := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, "/_camus/ui")), "/")
		if name == "" {
			name = "index.html"
		}
		var data []byte
		var err error
		key := name
		if name == "lang.js" { // the texts in the language the browser chose (see js/i18n.js)
			packs := languages()
			lang := packs.Chosen(r)
			data = packs.Script(lang, langpack.Editorial)
			checksum := sha256.Sum256(data) // an installed pack changes the texts of a language
			key = name + " " + lang + " " + hex.EncodeToString(checksum[:8])
			w.Header().Set("Vary", "Cookie")
		} else if data, err = readFile(files, name); err != nil {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		etag, ok := etags[key]
		if !ok {
			checksum := sha256.Sum256(data)
			etag = `"` + hex.EncodeToString(checksum[:8]) + `"`
			etags[key] = etag
		}
		mu.Unlock()
		headers := w.Header()
		headers.Set("Content-Type", types[path.Ext(name)])
		headers.Set("Content-Security-Policy", csp)
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("Referrer-Policy", "same-origin")
		headers.Set("Cache-Control", "no-cache") // always revalidate, usually a 304 thanks to the ETag
		headers.Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(data) //nolint:gosec // G705: a file of the UI, embedded in the program
	})
}
