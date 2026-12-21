package auth

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/langpack"
)

//go:embed web
var embedded embed.FS

// Strict CSP as for the editorial UI (no inline code); the login pages also must not be embedded anywhere.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

const defaultAfterLogin = "/_camus/ui/"

// LoginPath is the address of the login page.
const LoginPath = "/_camus/login"

// Register attaches the login pages and endpoints, those of every provider too (editorial and audit server only).
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+LoginPath, s.page("login.html"))
	mux.HandleFunc("GET /_camus/setup", s.page("setup.html"))
	mux.HandleFunc("GET /_camus/auth/assets/{name}", s.asset)
	mux.HandleFunc("GET /_camus/auth/info", s.info)
	mux.HandleFunc("POST /_camus/auth/logout", s.guarded(s.logout))
	mux.HandleFunc("POST /_camus/auth/setup", s.guarded(s.setup))
	mux.HandleFunc("GET /_camus/auth/sessions", s.listSessions)
	mux.HandleFunc("POST /_camus/auth/sessions/end", s.guarded(s.endSessions))
	mux.HandleFunc("GET /_camus/auth/tokens", s.listTokens)
	mux.HandleFunc("POST /_camus/auth/tokens", s.guarded(s.createToken))
	mux.HandleFunc("DELETE /_camus/auth/tokens/{id}", s.guarded(s.revokeToken))
	mux.HandleFunc("POST /_camus/auth/through/check", s.guarded(s.checkThrough))
	mux.HandleFunc("POST /_camus/auth/through", s.guarded(s.through))
	for _, p := range s.providers {
		p.Register(mux)
	}
}

var types = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
	".png":  "image/png",
}

func secureHeaders(w http.ResponseWriter, name string) {
	headers := w.Header()
	headers.Set("Content-Type", types[name[strings.LastIndex(name, "."):]])
	headers.Set("Content-Security-Policy", csp)
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "no-store")
	headers.Set("X-Frame-Options", "DENY")
}

func (s *Service) serve(w http.ResponseWriter, name string) {
	data, err := fs.ReadFile(embedded, "web/"+name)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	secureHeaders(w, name)
	_, _ = w.Write(data)
}

func (s *Service) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { s.serve(w, name) }
}

func (s *Service) asset(w http.ResponseWriter, r *http.Request) {
	switch name := r.PathValue("name"); name {
	case "login.js", "setup.js", "connect.js", "i18n.js", "theme.js", "auth.css",
		"favicon.svg", "favicon.png", "apple-touch-icon.png":
		s.serve(w, name)
	case "lang.js": // the texts of the pages in the language the browser chose (see web/i18n.js)
		packs := s.languages()
		secureHeaders(w, name)
		_, _ = w.Write(packs.Script(packs.Chosen(r), langpack.SignIn))
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// guarded checks origin and size before the handler runs.
func (s *Service) guarded(next http.HandlerFunc) http.HandlerFunc { return s.guardedUpTo(16<<10, next) }

// guardedUpTo is guarded for a body of up to limit bytes.
func (s *Service) guardedUpTo(limit int64, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !SameOrigin(r, s.trustForwarded) {
			fail(w, http.StatusForbidden, "Request from a foreign origin refused.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next(w, r.WithContext(audit.WithRequest(r.Context(), audit.NewID())))
	}
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	if err := json.NewDecoder(r.Body).Decode(value); err != nil {
		fail(w, http.StatusBadRequest, "The request is incomplete.")
		return false
	}
	return true
}

func throttled(w http.ResponseWriter, err error) bool {
	var th *ThrottledError
	if !errors.As(err, &th) {
		return false
	}
	secs := int(th.RetryAfter.Seconds()) + 1
	minutes, unit := (secs+59)/60, "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error":       fmt.Sprintf("Too many attempts. Please try again in %d %s.", minutes, unit),
		"retry_after": secs,
	})
	return true
}

// PasswordMessage turns a password or name error into a message people can understand. Like every message of the API it
// is English; the editorial UI shows it in the language of the editor.
func PasswordMessage(err error) string {
	msg := err.Error()
	for part, text := range map[string]string{
		"at least":               "The password needs at least 10 characters.",
		"at most":                "The password is too long (at most 256 bytes).",
		"must not equal":         "The password must not be the same as the username.",
		"too common":             "The password is too common. Please choose something of your own.",
		"one repeated character": "A single repeated character is too simple.",
		"must differ":            "The new password must differ from the old one.",
		"invalid characters":     "The password contains invalid characters.",
	} {
		if strings.Contains(msg, part) {
			return text
		}
	}
	return "The password does not meet the rules."
}

func userError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrWeakPassword):
		fail(w, http.StatusUnprocessableEntity, PasswordMessage(err))
	case errors.Is(err, ErrExists):
		fail(w, http.StatusConflict, "This username is already taken.")
	case errors.Is(err, ErrInvalid):
		msg := err.Error()
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		fail(w, http.StatusUnprocessableEntity, msg)
	default:
		fail(w, http.StatusInternalServerError, "That did not work.")
	}
}

// info tells the login page and the UI what there is: the user management, whether it still needs its first
// administrator, the ways of signing in, and whether a forgotten password can be set again with a link by e-mail.
func (s *Service) info(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"local":          true,
		"setup_required": s.SetupRequired(),
		"providers":      s.Providers(),
		"password_reset": s.PasswordReset(),
	})
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	s.Logout(r)
	s.Sessions.Clear(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"token"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	user, err := s.CompleteSetup(r, in.Token, in.Username, in.DisplayName, in.Password)
	switch {
	case throttled(w, err):
		return
	case errors.Is(err, ErrSetupDone):
		fail(w, http.StatusConflict, "Setup is already complete. Please sign in.")
		return
	case errors.Is(err, ErrSetupToken):
		fail(w, http.StatusForbidden, "The setup key is wrong. You find the right one in the log of the server.")
		return
	case err != nil:
		userError(w, err)
		return
	}
	switch err := s.startSession(w, r, user, PasswordProvider, passwordOnly(), ""); {
	case errors.Is(err, ErrNoSecondFactor): // the administrator sets up an app at the sign-in
		writeJSON(w, http.StatusOK, map[string]any{"redirect": LoginPath})
		return
	case err != nil:
		failUnrecorded(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"redirect": defaultAfterLogin})
}

// listSessions answers with the sessions of the account that makes the request (see SessionViews).
func (s *Service) listSessions(w http.ResponseWriter, r *http.Request) {
	principal, _ := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return
	}
	views, err := s.SessionViews(principal.User, principal.Session)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": views, "idle": int(s.idle.Seconds())})
}

// endSessions ends a session of the account that makes the request ({"id": …}), or all its others
// ({"others": true}); the one it makes the request in it ends by signing out.
func (s *Service) endSessions(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct {
		ID     string `json:"id"`
		Others bool   `json:"others"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ID == "" && !in.Others || in.ID != "" && in.Others {
		fail(w, http.StatusBadRequest, "Name a session, or all the others.")
		return
	}
	if in.ID == principal.Session {
		fail(w, http.StatusConflict, "You are working in this session: sign out to end it.")
		return
	}
	ended, err := s.EndSessions(r.Context(), principal.User, in.ID, principal.Session)
	switch {
	case errors.Is(err, ErrNoSession):
		fail(w, http.StatusNotFound, "This session has ended already.")
	case err != nil:
		s.log.ErrorContext(r.Context(), "ending sessions failed", "user", principal.User, "err", err)
		fail(w, http.StatusServiceUnavailable, "The sessions cannot be ended right now. Please try again later.")
	default:
		writeJSON(w, http.StatusOK, map[string]int{"ended": ended})
	}
}

// listTokens answers with the API tokens of the account that makes the request, whether it may make new ones, with
// which roles and for how many days at most.
func (s *Service) listTokens(w http.ResponseWriter, r *http.Request) {
	principal, _ := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return
	}
	views, err := s.TokenViews(principal.User)
	if err != nil {
		userError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tokens": views, "enabled": s.tokens, "roles": s.tokenChoices(principal), "sites": s.siteChoices(principal),
		"days": s.TokenDays(),
	})
}

// createToken makes an API token of the account that makes the request ({"name", "roles", "days", "read_only",
// "sites", "password"}) and answers with it, the only time anybody sees it.
func (s *Service) createToken(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct {
		NewToken
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	token, view, err := s.CreateToken(r, principal, in.Password, in.NewToken)
	if err != nil {
		s.tokenRefused(w, r, principal, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "view": view})
}

// revokeToken revokes an API token of the account that makes the request.
func (s *Service) revokeToken(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider{s}.signedIn(w, r)
	if principal == nil {
		return
	}
	err := s.RevokeToken(r.Context(), principal.User, r.PathValue("id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNoToken):
		fail(w, http.StatusNotFound, "There is no such token.")
	default:
		s.log.ErrorContext(r.Context(), "revoking an API token failed", "user", principal.User, "err", err)
		fail(w, http.StatusServiceUnavailable, "The token cannot be revoked right now. Please try again later.")
	}
}
