package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/alarm"
)

// WakePath is where something outside wakes the editorial server (editorial.wake): a timer of a platform that stops a
// server nobody uses, Cloud Scheduler say, which calls it every few minutes. The request starts the server where it was
// stopped, rings the loops that work at times (see package alarm) and lasts until each has done what was due, so that
// a platform that gives a server its CPU only while it answers lets it finish; the answer says when the next work is
// due.
const WakePath = "/_camus/wake"

// wakeLimit is how long a wake waits for the loops at most; what takes longer goes on behind the answer, which says so.
const wakeLimit = 2 * time.Minute

// wakeAnswer is what a wake answers: when the next work is due (none: nothing waits for a time), whether every loop
// was done in time, and each loop with its next time.
type wakeAnswer struct {
	Next  *time.Time  `json:"next"`
	Done  bool        `json:"done"`
	Loops []alarm.Due `json:"loops"`
}

// registerWake answers at WakePath where editorial.wake names a token that is set; without one nothing can wake the
// server, and the path is not there.
func (b *builder) registerWake() error {
	token, err := b.cfg.WakeToken()
	if err != nil || token == "" {
		return err
	}
	clock, log := b.alarm, b.log
	b.mux.HandleFunc("POST "+WakePath, func(w http.ResponseWriter, r *http.Request) {
		given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			http.Error(w, "the token of the wake is missing or wrong", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), wakeLimit)
		defer cancel()
		began := time.Now()
		dues, err := clock.Ring(ctx)
		answer := wakeAnswer{Done: err == nil, Loops: dues}
		if next := alarm.Next(dues); !next.IsZero() {
			answer.Next = &next
		}
		log.InfoContext(r.Context(), "woken", "took", time.Since(began).Round(time.Millisecond), "done", answer.Done,
			"next", answer.Next)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(answer)
	})
	log.Info("something outside may wake the editorial server", "path", WakePath)
	return nil
}
