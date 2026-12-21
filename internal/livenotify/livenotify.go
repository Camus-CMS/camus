// Package livenotify lets the editorial server tell the live servers that another release went live (see
// config.LiveNotify): a live server hears on a port of its own (Handler, Listen), the editorial server tells every one
// (Notifier). A notice only says "look now": the live server reads which release is live from the release store, as it
// does when requests come (at most every live.poll_interval), and answers with the release it serves then. A notice
// that is forged or old can therefore make it serve nothing but what is live, and one it missed it makes up for at its
// next look.
package livenotify

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// Path is where a live server hears of a release: POST looks for it, GET says which one it serves.
const Path = "/v1/release"

// Answer is what a live server answers: the release it serves, and which replica it is.
type Answer struct {
	Release string `json:"release"` // "" while nothing is live
	Replica string `json:"replica,omitempty"`
}

// Live is the live server as a notice reaches it.
type Live struct {
	// Look reads which release is live from the store and serves it, if it serves another one; it returns the
	// release it serves then.
	Look func(ctx context.Context) string
	// Serving is the release it serves.
	Serving func() string
	// Replica names it (its host name, the name of the pod).
	Replica string
}

// Handler is the port of a live server: every request carries the token (Authorization: Bearer).
func Handler(token string, live Live) http.Handler {
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, release string) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(Answer{Release: release, Replica: live.Replica})
	}
	mux.HandleFunc("POST "+Path, func(w http.ResponseWriter, r *http.Request) {
		answer(w, live.Look(r.Context()))
	})
	mux.HandleFunc("GET "+Path, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, live.Serving())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" || subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			http.Error(w, "the token of the notices is missing or wrong", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Listen serves handler at listen until ctx ends, over TLS with secure (nil: without); addr is where it listens (with
// the port given, for ":0").
func Listen(ctx context.Context, listen string, secure *tls.Config, handler http.Handler, log *slog.Logger) (
	net.Addr, error,
) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listen)
	if err != nil {
		return nil, err
	}
	if secure != nil {
		listener = tls.NewListener(listener, secure)
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: time.Minute, IdleTimeout: time.Minute,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("live.notify: the port of the notices", "err", err)
		}
	}()
	go func() { //nolint:gosec // G118: ctx has ended: the shutdown gets a time of its own
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(stop)
	}()
	return listener.Addr(), nil
}
