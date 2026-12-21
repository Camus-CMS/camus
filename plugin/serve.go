package plugin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Plugin is a plugin written with this package: its manifest and what it does on an event and an action.
type Plugin struct {
	Manifest Manifest
	// OnEvent is called for every event of a kind the manifest names. An error makes Camus send the event again later,
	// unless it is Permanent.
	OnEvent func(ctx context.Context, event Event) error
	// OnPage, when set, is called for the events of pages (see IsPageEvent) instead of OnEvent, with their data; what
	// it answers changes what Camus keeps of the page (see EventReply).
	OnPage func(ctx context.Context, event Event, page PageEvent) (EventReply, error)
	// OnComment, when set, is called for the events of comments (see IsCommentEvent) instead of OnEvent, with their
	// data; to EventCommentPosted it may answer a Verdict (see EventReply).
	OnComment func(ctx context.Context, event Event, comment CommentEvent) (EventReply, error)
	// Actions do the actions of the manifest, by their ID.
	Actions map[string]func(ctx context.Context, req ActionRequest) (ActionResult, error)
	// Views answer the views of the manifest, by their name, and their cards (ViewRequest.Card; see views.go). An
	// error shows the person what it says.
	Views map[string]func(ctx context.Context, req ViewRequest) (ViewResult, error)
	// Functions answer the functions of the manifest, by their name. An error gives the template nothing, or the last
	// answer while it may still stand in (see Function.Stale).
	Functions map[string]func(ctx context.Context, req FunctionRequest) (FunctionResult, error)
	// OnRoute answers the requests of visitors to the routes of the manifest. An error answers 503 (422 where it is
	// Permanent), with no more than "the plugin failed" for the visitor.
	OnRoute func(ctx context.Context, req RouteRequest) (RouteResponse, error)
	// AIComplete answers a request of the AI service, for a plugin that is its provider (Manifest.AI; see ai.go). An
	// error answers 503, 422 where it is Permanent (a request the model cannot answer as it is).
	AIComplete func(ctx context.Context, req AIRequest) (AIResponse, error)
	// Checks answer the checks of the manifest, by their name (see Check). An error holds the release, as a plugin
	// that does not answer does.
	Checks map[string]func(ctx context.Context, req CheckRequest) (CheckResult, error)
	// Schedules do what the schedules of the manifest are for, by their name, at their times (see EventSchedule). An
	// error makes Camus send the event again later, unless it is Permanent. OnEvent hears of the times of the others.
	Schedules map[string]func(ctx context.Context, event ScheduleEvent) error
	// AIStream answers a request like AIComplete, handing the text to emit piece by piece as the model writes it: the
	// pieces together are the text, which the response it returns need not hold again. An error of emit ends the
	// answer. nil: AIComplete answers, its text as one piece.
	AIStream func(ctx context.Context, req AIRequest, emit func(delta string) error) (AIResponse, error)
	// Log is where the plugin logs (default: JSON on stderr, which the server takes into its log when it started the
	// plugin).
	Log *slog.Logger
}

// Permanent marks err as an error that will not go away when the same event or action comes again (a setting is
// missing, the data cannot be used): Camus does not send it again.
func Permanent(err error) error { return permanent{err} }

type permanent struct{ error }

func (p permanent) Unwrap() error { return p.error }

// IsPermanent says whether err was marked with Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}

// Decode reads the data of an event into v (ReleaseLive for EventReleaseLive, …).
func (e Event) Decode(v any) error {
	if err := json.Unmarshal(e.Data, v); err != nil {
		return Permanent(fmt.Errorf("the data of the event %s: %w", e.Type, err))
	}
	return nil
}

// Handler answers the requests of Camus for p (see the package documentation). A request without token, where token
// is not empty, is refused.
func (p *Plugin) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+PathHealth, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET "+PathManifest, func(w http.ResponseWriter, _ *http.Request) {
		manifest := p.Manifest
		if manifest.API == "" {
			manifest.API = APIVersion
		}
		writeJSON(w, http.StatusOK, manifest)
	})
	mux.HandleFunc("POST "+PathEvents, p.event)
	mux.HandleFunc("POST "+PathActions+"{id}", func(w http.ResponseWriter, r *http.Request) {
		do := p.Actions[r.PathValue("id")]
		if do == nil {
			writeError(w, http.StatusNotFound, fmt.Errorf("the plugin has no action %q", r.PathValue("id")))
			return
		}
		var req ActionRequest
		if err := readJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		result, err := do(r.Context(), req)
		if err != nil {
			p.log().ErrorContext(r.Context(), "an action failed", "action", req.Action, "site", req.Site.Name,
				"err", err)
			writeError(w, failure(err), err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST "+PathFunctions+"{name}", p.function)
	mux.HandleFunc("POST "+PathRoutes, p.route)
	mux.HandleFunc("POST "+PathChecks+"{name}", p.check)
	mux.HandleFunc("POST "+PathViews+"{name}", p.view)
	mux.HandleFunc("POST "+PathAIComplete, p.aiComplete)
	mux.HandleFunc("POST "+PathAIStream, p.aiStream)
	if token == "" {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeError(w, http.StatusUnauthorized, errors.New("the token is missing or wrong"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// event answers an event: OnPage takes those of pages, OnComment those of comments, OnEvent the others.
func (p *Plugin) event(w http.ResponseWriter, r *http.Request) {
	var event Event
	if err := readJSON(r, &event); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	failed := func(err error) {
		p.log().ErrorContext(r.Context(), "an event failed", "type", event.Type, "id", event.ID, "err", err,
			"permanent", IsPermanent(err))
		writeError(w, failure(err), err)
	}
	if do := p.Schedules[scheduleOf(event)]; event.Type == EventSchedule && do != nil {
		var due ScheduleEvent
		if err := event.Decode(&due); err != nil {
			failed(err)
			return
		}
		if err := do(r.Context(), due); err != nil {
			failed(err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if IsPageEvent(event.Type) && p.OnPage != nil {
		var page PageEvent
		if err := event.Decode(&page); err != nil {
			failed(err)
			return
		}
		reply, err := p.OnPage(r.Context(), event, page)
		if err != nil {
			failed(err)
			return
		}
		writeJSON(w, http.StatusOK, reply)
		return
	}
	if IsCommentEvent(event.Type) && p.OnComment != nil {
		var comment CommentEvent
		if err := event.Decode(&comment); err != nil {
			failed(err)
			return
		}
		reply, err := p.OnComment(r.Context(), event, comment)
		if err != nil {
			failed(err)
			return
		}
		writeJSON(w, http.StatusOK, reply)
		return
	}
	if p.OnEvent != nil {
		if err := p.OnEvent(r.Context(), event); err != nil {
			failed(err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// scheduleOf is the name of the schedule of an event of a schedule ("" for another event, or one it cannot tell).
func scheduleOf(event Event) string {
	if event.Type != EventSchedule {
		return ""
	}
	var data struct {
		Schedule string `json:"schedule"`
	}
	_ = json.Unmarshal(event.Data, &data)
	return data.Schedule
}

// check answers a check of pages before they go live.
func (p *Plugin) check(w http.ResponseWriter, r *http.Request) {
	do := p.Checks[r.PathValue("name")]
	if do == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("the plugin has no check %q", r.PathValue("name")))
		return
	}
	var req CheckRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := do(r.Context(), req)
	if err != nil {
		p.log().ErrorContext(r.Context(), "a check failed", "check", req.Check, "site", req.Site.Name, "err", err)
		writeError(w, failure(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// view answers for a view, or its card.
func (p *Plugin) view(w http.ResponseWriter, r *http.Request) {
	do := p.Views[r.PathValue("name")]
	if do == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("the plugin has no view %q", r.PathValue("name")))
		return
	}
	var req ViewRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := do(r.Context(), req)
	if err != nil {
		p.log().ErrorContext(r.Context(), "a view failed", "view", req.View, "site", req.Site.Name, "err", err)
		writeError(w, failure(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// function answers a call of a function from a template.
func (p *Plugin) function(w http.ResponseWriter, r *http.Request) {
	do := p.Functions[r.PathValue("name")]
	if do == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("the plugin has no function %q", r.PathValue("name")))
		return
	}
	var req FunctionRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := do(r.Context(), req)
	if err != nil {
		p.log().ErrorContext(r.Context(), "a function failed", "function", req.Function, "site", req.Site.Name,
			"err", err)
		writeError(w, failure(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// route answers the request of a visitor.
func (p *Plugin) route(w http.ResponseWriter, r *http.Request) {
	if p.OnRoute == nil {
		writeError(w, http.StatusNotFound, errors.New("the plugin answers no requests of visitors"))
		return
	}
	var req RouteRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := p.OnRoute(r.Context(), req)
	if err != nil {
		p.log().ErrorContext(r.Context(), "a request of a visitor failed", "method", req.Method, "path", req.Path,
			"site", req.Site.Name, "err", err)
		writeError(w, failure(err), err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// Resolve makes a value of a field of a page of the site a whole address: a reference "ref:/path" becomes the address
// of that page or file on the live site (see URL); anything else, such as "https://…" or "mailto:…", stays as it is.
func (s Site) Resolve(value string) string {
	target, ok := strings.CutPrefix(strings.TrimSpace(value), "ref:")
	if !ok || !strings.HasPrefix(target, "/") {
		return value
	}
	return s.URL(target)
}

// URL is the address of a page or file of the site (its path, "/en/about") on the live site: at the public address of
// the site, or at that of its language, without the folder, where the language has hosts of its own (see
// LanguageHosts); the path alone where the site has no public address.
func (s Site) URL(sitePath string) string {
	lang, rest := s.Served(sitePath)
	if lang != "" {
		return strings.TrimRight(s.LanguageHosts[lang].BaseURL, "/") + rest
	}
	return strings.TrimRight(s.BaseURL, "/") + sitePath
}

// Served says on whose hosts a path of the site is: on those of a further language with hosts of its own (see
// LanguageHosts), at the path without its folder; else lang is "" and the path stays as it is.
func (s Site) Served(sitePath string) (lang, address string) {
	inner, absolute := strings.CutPrefix(sitePath, "/")
	end := strings.IndexAny(inner, "/?#")
	if end < 0 {
		end = len(inner)
	}
	if _, own := s.LanguageHosts[inner[:end]]; own && absolute {
		return inner[:end], "/" + strings.TrimPrefix(inner[end:], "/")
	}
	return "", sitePath
}

// Text is the field of the page as a text: "" where the page does not have it, a number or a yes/no as written.
func (p Page) Text(field string) string { return asText(p.Fields[field]) }

// Arg is the argument of the call as a text: "" where the template did not give it, a number or a yes/no as written.
func (r FunctionRequest) Arg(name string) string { return asText(r.Args[name]) }

func asText(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return value
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

// failure is the status of an answer that failed with err: 422 for a permanent error, 503 for one that may go away.
func failure(err error) int {
	if IsPermanent(err) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusServiceUnavailable
}

func (p *Plugin) log() *slog.Logger {
	if p.Log == nil {
		p.Log = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	return p.Log
}

// maxBody is the largest request a plugin reads.
const maxBody = 16 << 20

func readJSON(r *http.Request, into any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return errors.New("the request is too large")
	}
	return json.Unmarshal(body, into)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, ErrorBody{Error: err.Error()})
}

// Serve runs p until the process gets SIGTERM or SIGINT, listening where CAMUS_PLUGIN_LISTEN says (default ":8080")
// and asking for the token in CAMUS_PLUGIN_TOKEN, if there is one. A plugin that a server of Camus started itself
// also ends when the server is gone. The main function of a plugin calls it:
//
//	func main() {
//		plugin.Serve(&plugin.Plugin{Manifest: manifest, OnEvent: onEvent})
//	}
func Serve(p *Plugin) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := ServeContext(ctx, p, os.Getenv(EnvListen), os.Getenv(EnvToken)); err != nil {
		p.log().Error("the plugin ends", "err", err)
		os.Exit(1)
	}
}

// ShutdownGrace is how long ServeContext waits, once ctx ends, for the requests under way to be answered. It stays
// below the five seconds a server of Camus gives a plugin it started between SIGTERM and SIGKILL, so that a plugin
// ends by itself, removes its socket and logs that it ended.
const ShutdownGrace = 4 * time.Second

// ServeContext runs p at listen (see EnvListen; "" is ":8080") until ctx ends.
func ServeContext(ctx context.Context, served *Plugin, listen, token string) error {
	if listen == "" {
		listen = ":8080"
	}
	network, address := "tcp", listen
	if socket, ok := strings.CutPrefix(listen, "unix:"); ok {
		network, address = "unix", socket
		_ = os.Remove(socket) //nolint:gosec // G703: the socket the server names; what a plugin that ended left
	}
	listener, err := net.Listen(network, address)
	if err != nil {
		return err
	}
	if network == "unix" {
		defer func() { _ = os.Remove(address) }() //nolint:gosec // G703: the socket the server names
	}
	if parent := os.Getenv(envParent); parent != "" {
		go watchParent(ctx, parent, served.log())
	}
	server := &http.Server{Handler: served.Handler(token), ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	served.log().Info("the plugin listens", "id", served.Manifest.ID, "version", served.Manifest.Version, "at", listen)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), ShutdownGrace)
	defer cancel()
	return server.Shutdown(shutdown)
}

// envParent names the process of the server of Camus that started the plugin (exec): the plugin ends once its parent
// is another one, the server having ended without telling it (killed, crashed).
const envParent = "CAMUS_PLUGIN_PARENT"

func watchParent(ctx context.Context, parent string, log *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if fmt.Sprint(os.Getppid()) != parent {
				log.Info("the server that started the plugin is gone; the plugin ends")
				os.Exit(0)
			}
		}
	}
}
