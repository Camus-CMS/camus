package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
)

// What the API tells the audit (see package audit): every writing request is an action of its own. Before it runs, its
// start is recorded (audit.ActionRequestStart: the route and its values, who makes it); what it changes on the way is
// recorded where it is changed (the journal, the release store, the user management), naming the request; after it,
// its end (ActionRequestEnd: the status of the answer). A request whose start cannot be recorded does not run. A
// writing request that is refused before it runs (no session, a missing role, a foreign origin) is recorded as a start
// with the result audit.ResultDenied.

// actor is who makes the request r as the audit names them; who is nil for nobody signed in.
func (a *API) actor(r *http.Request, who *authz.Principal) audit.Actor {
	actor := audit.Actor{IP: auth.ClientIP(r, a.TrustForwardedHost)}
	if who != nil {
		actor.User, actor.Roles, actor.Session, actor.Token = who.User, who.Roles, who.Session, who.Token
		actor.MFA, actor.Methods, actor.Level = who.Factors.MFA, who.Factors.Methods, who.Factors.Level
		actor.Via = who.Source // a gateway (header) or the development user (dev)
		if who.Via != "" {
			actor.Via = who.Via // how the session of an account of Camus was signed in
		}
	}
	if forAssistant(r.Context()) { // a request of a tool of the help assistant (see ai_tools.go)
		actor.Agent = audit.AgentMerope
	}
	return actor
}

// route names the route of r and the values of its pattern ("site", "path", …), as the target of its events.
func route(r *http.Request) map[string]string {
	target := map[string]string{"route": r.Pattern}
	if target["route"] == "" {
		target["route"] = r.Method + " " + r.URL.Path
	}
	for rest := r.Pattern; ; {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}
		closing := strings.IndexByte(rest[open:], '}')
		if closing < 0 {
			break
		}
		name := strings.TrimSuffix(rest[open+1:open+closing], "...")
		rest = rest[open+closing+1:]
		if name == "$" {
			continue
		}
		if value := r.PathValue(name); value != "" {
			target[name] = value
		}
	}
	return target
}

// deniedReason says in a word why authz refused a request.
func deniedReason(err error) string {
	switch {
	case errors.Is(err, authz.ErrUnauthenticated):
		return "unauthenticated"
	case errors.Is(err, authz.ErrPasswordChange):
		return "password_change_required"
	case errors.Is(err, authz.ErrReadOnly):
		return "read_only"
	default:
		return "forbidden"
	}
}

// denied records a writing request that is refused before it runs; who is nil for nobody signed in. It does not run, so
// an event that cannot be recorded only goes into the log.
func (a *API) denied(r *http.Request, who *authz.Principal, reason string) {
	event := audit.Event{
		Action: audit.ActionRequestStart, Actor: a.actor(r, who), Target: route(r), Result: audit.ResultDenied,
		Request: audit.NewID(), Details: map[string]any{"reason": reason},
	}
	if err := audit.Record(r.Context(), a.Audit, event); err != nil && a.Log != nil {
		a.Log.ErrorContext(r.Context(), "audit: a refused request could not be recorded", "err", err)
	}
}

// startRequest records the start of the writing request r of who, and returns it with a context that names the request
// and who makes it, and what records its end with the status of its answer. When the start cannot be recorded, the
// request is not to run.
func (a *API) startRequest(r *http.Request, who *authz.Principal) (*http.Request, func(status int), error) {
	ctx := audit.WithRequest(audit.WithActor(r.Context(), a.actor(r, who)), audit.NewID())
	if err := audit.Record(ctx, a.Audit, audit.Event{Action: audit.ActionRequestStart, Target: route(r)}); err != nil {
		if a.Log != nil {
			a.Log.ErrorContext(ctx, "audit: the request could not be recorded, so it does not run", "err", err)
		}
		return nil, nil, fmt.Errorf("audit: %w", err)
	}
	end := func(status int) {
		result := audit.ResultOK
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			result = audit.ResultDenied
		case status >= http.StatusBadRequest:
			result = audit.ResultFailed
		}
		event := audit.Event{
			Action: audit.ActionRequestEnd, Result: result, Details: map[string]any{"status": strconv.Itoa(status)},
		}
		if err := audit.Record(ctx, a.Audit, event); err != nil && a.Log != nil {
			a.Log.ErrorContext(ctx, "audit: the end of a request could not be recorded", "status", status, "err", err)
		}
	}
	return r.WithContext(ctx), end, nil
}

// statusWriter remembers the status of the answer it writes.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Flush passes a flush on (an answer that streams).
func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer beneath (deadlines of long uploads).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Status is the status of the answer; 200 when nothing was written.
func (w *statusWriter) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
