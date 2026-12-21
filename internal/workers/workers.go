// Package workers lets the replicas of the editorial server that stand by work for the one that leads (see
// config.Workers): they make the image variants of the releases it prepares, the longest part of a publish. A replica
// standing by takes work on a port of its own (Handler, Serve); the leader finds those that answer (Pool) and hands
// each variant to one of them or makes it itself (see publish.VariantWorkers).
//
// A variant is made from what the release store holds: the leader names the root tree of the release, which it wrote
// before, the file, its version and the variant; the replica reads the file from the store, converts it and keeps the
// variant there as a blob, named by its hash, and answers with the hash. What it does is the same, whoever does it, so
// a variant made twice does no harm, and one a replica fails to make the leader makes. The leader writes the release,
// as before: a replica writes nothing but blobs, which no release holds until the leader writes it, and which the
// garbage collection leaves alone while they are young (publish.GCOptions.Grace).
package workers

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

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/publish"
)

// Path is where a replica takes work: GET says what it works with (Status), POST makes a variant (Job).
const Path = "/v1/variants"

// Status is what a replica says of itself: its name, the configuration of its variants (media.Variants.Profile), which
// must be that of the leader, and how many it makes at a time.
type Status struct {
	Replica string `json:"replica"`
	Profile string `json:"profile"`
	Slots   int    `json:"slots"`
}

// Job is a variant to make: of the file at Path in Version, as the release whose root tree is Root holds it, for a
// leader whose variants have the configuration Profile.
type Job struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Version string `json:"version"`
	Spec    Spec   `json:"spec"`
	Profile string `json:"profile"`
}

// Spec is a media.Spec on the wire.
type Spec struct {
	Width   int    `json:"width,omitempty"`
	Format  string `json:"format"`
	Ratio   [2]int `json:"ratio,omitzero"` // width and height; zero: not cropped
	Contain bool   `json:"contain,omitempty"`
	Focus   [2]int `json:"focus,omitzero"` // from the left and from the top, 0–100
}

// SpecOf is spec on the wire.
func SpecOf(spec media.Spec) Spec {
	return Spec{
		Width: spec.Width, Format: spec.Format, Ratio: [2]int{spec.Ratio.W, spec.Ratio.H}, Contain: spec.Contain,
		Focus: [2]int{spec.Focus.X, spec.Focus.Y},
	}
}

// Media is the media.Spec it stands for.
func (s Spec) Media() media.Spec {
	return media.Spec{
		Width: s.Width, Format: s.Format, Ratio: media.Ratio{W: s.Ratio[0], H: s.Ratio[1]}, Contain: s.Contain,
		Focus: media.Focus{X: s.Focus[0], Y: s.Focus[1]},
	}
}

// Worker is what a replica standing by works with: the release store it shares with the leader, and its image
// variants, configured as those of the leader.
type Worker struct {
	Store    publish.Store
	Variants *media.Variants
	// Replica names it (its host name, the name of the pod).
	Replica string
	// Log hears of the variants that cannot be stored.
	Log *slog.Logger
}

// maxJob is how large a job may be.
const maxJob = 64 << 10

// Handler is the port of a replica standing by: every request carries the token (Authorization: Bearer).
func Handler(token string, worker *Worker) http.Handler {
	cache := publish.NewTreeCache(0) // the trees of the releases, read again for every variant otherwise
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("GET "+Path, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, Status{
			Replica: worker.Replica, Profile: worker.Variants.Profile(), Slots: worker.Variants.Concurrency(),
		})
	})
	mux.HandleFunc("POST "+Path, func(w http.ResponseWriter, r *http.Request) {
		var job Job
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJob)).Decode(&job); err != nil ||
			job.Root == "" || job.Path == "" {
			http.Error(w, "a job names the root of a release and a file", http.StatusBadRequest)
			return
		}
		if job.Profile != worker.Variants.Profile() {
			http.Error(w, "the variants of this replica are configured otherwise (media.variants)", http.StatusConflict)
			return
		}
		src := publish.ReleaseDriverOf(worker.Store, &publish.Release{Root: job.Root}, cache)
		made, err := publish.MakeVariant(r.Context(), worker.Store, worker.Variants, src, job.Path, job.Version,
			job.Spec.Media())
		if err != nil {
			if r.Context().Err() == nil {
				worker.Log.WarnContext(r.Context(), "a variant for the leader could not be stored", "path", job.Path,
					"err", err)
			}
			http.Error(w, "the variant could not be stored: "+err.Error(), http.StatusInternalServerError)
			return
		}
		answer(w, http.StatusOK, made)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" || subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			http.Error(w, "the token of the work is missing or wrong", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// Serve serves handler at listen, over TLS with secure (nil: without), until ctx ends, and then closes the port at
// once, with the variants under way: the leader they were for is gone, or makes them itself. addr is where it listens
// (with the port given, for ":0").
func Serve(ctx context.Context, listen string, secure *tls.Config, handler http.Handler, log *slog.Logger) (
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
		WriteTimeout: 10 * time.Minute, IdleTimeout: time.Minute,
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("editorial.workers: the port of the work", "err", err)
		}
	}()
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	return listener.Addr(), nil
}
