package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/theme"
)

// Switched off: a version of a package that its catalog withdrew with a signed switch-off (Withdrawal.SwitchOff), for
// code that does harm where it runs. The editorial server notes every switch-off of the catalogs it is configured with
// when it looks at them, and the list lies beside the releases (SwitchedOffKey), where every server reads it anew
// while it serves, every few seconds at most (SwitchOffWatch), and serves a site that uses such a version without it
// (see theme.Switch): within seconds, whatever release it serves, and a rollback does not bring it back. An entry
// names the version, so a release that still has it stays covered after the working tree was updated. It holds until
// the catalog, read again, no longer switches the version off, or an administrator switches it on all the same, with
// a reason (SwitchedOn).

// SwitchedOffKey is the key of the list in the store of the releases.
const SwitchedOffKey = "catalog-switched-off.json"

// switchOffInterval is how often a server reads the list anew at most where its watch names no interval.
const switchOffInterval = 10 * time.Second

// How long a use of the list waits for it to be read anew: one after twice the interval without a read, or
// switchOffIdle at most, waits switchOffWait at most, as a request of a live server waits for its release (see
// server.ActiveSource), so that a server that rested serves nothing switched off meanwhile.
const (
	switchOffIdle = time.Minute
	switchOffWait = 3 * time.Second
)

// SwitchedOff is a version of a package that its catalog switched off.
type SwitchedOff struct {
	Kind      theme.Kind  `json:"kind"`
	Name      string      `json:"name"`
	Version   string      `json:"version"`
	Catalog   string      `json:"catalog"`
	Source    string      `json:"source"` // the address of the source that said so
	Reason    string      `json:"reason"`
	Withdrawn string      `json:"withdrawn"` // when the catalog withdrew it, as it signed it
	Since     string      `json:"since"`     // when this installation switched it off, RFC 3339 in UTC
	On        *SwitchedOn `json:"on,omitempty"`
}

// SwitchedOn is an administrator's decision to use a version its catalog switched off all the same.
type SwitchedOn struct {
	By     string `json:"by"`
	At     string `json:"at"` // RFC 3339 in UTC
	Reason string `json:"reason"`
}

// Off says whether the package is out of service: switched off and not switched on again.
func (s *SwitchedOff) Off() bool { return s != nil && s.On == nil }

// Key names the version of the package of the entry, with its catalog.
func (s *SwitchedOff) Key() string {
	return string(s.Kind) + "/" + s.Name + "@" + s.Version + " " + s.Catalog
}

// SwitchOffs is the list as it is kept.
type SwitchOffs []SwitchedOff

// Find is the entry of the version of the package of the kind and name from the catalog; nil where it has none.
func (list SwitchOffs) Find(kind theme.Kind, name, version, catalogName string) *SwitchedOff {
	for i := range list {
		entry := &list[i]
		if entry.Kind == kind && entry.Name == name && entry.Version == version && entry.Catalog == catalogName {
			return entry
		}
	}
	return nil
}

// sorted is the list by its keys, so that the same list writes the same bytes.
func (list SwitchOffs) sorted() SwitchOffs {
	out := slices.Clone(list)
	slices.SortFunc(out, func(x, y SwitchedOff) int { return strings.Compare(x.Key(), y.Key()) })
	return out
}

// ReadSwitchOffs reads the list from the store of the releases, with its version ("" where there is none).
func ReadSwitchOffs(ctx context.Context, store objectstore.Bucket) (SwitchOffs, string, error) {
	object, err := store.Get(ctx, SwitchedOffKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return SwitchOffs{}, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("the versions switched off: %w", err)
	}
	var list SwitchOffs
	if err := json.Unmarshal(object.Data, &list); err != nil {
		return nil, "", fmt.Errorf("the versions switched off: %w", err)
	}
	return list, object.Version, nil
}

// WriteSwitchOffs writes the list into the store of the releases.
func WriteSwitchOffs(ctx context.Context, store objectstore.Bucket, list SwitchOffs) error {
	data, err := json.MarshalIndent(list.sorted(), "", "  ")
	if err != nil {
		return err
	}
	if err := store.Put(ctx, SwitchedOffKey, append(data, '\n')); err != nil {
		return fmt.Errorf("the versions switched off: %w", err)
	}
	return nil
}

// SwitchOffWatch keeps the list as a server reads it and tells the themes of the server what is switched off (it is a
// theme.Switch). It reads the list anew when it is asked and the last read is older than Interval (see lookIfDue),
// not by a timer: while nobody asks, as while nobody visits, it reads nothing, which a platform that stops what is idle
// needs and which costs nothing in a bucket. Its zero value, or one without a store, switches nothing off.
type SwitchOffWatch struct {
	Store objectstore.Bucket
	Log   *slog.Logger
	// Interval is how often the list is read anew at most; 0: every switchOffInterval.
	Interval time.Duration

	mu         sync.RWMutex
	list       SwitchOffs
	version    string
	generation string // see Generation
	sets       uint64 // how often Set took a list written, so that a read begun before does not replace it

	lastLook atomic.Int64 // when the last read began, in Unix nanoseconds
	lookMu   sync.Mutex
	look     chan struct{} // the read that runs, closed when it ends; nil while none does
	failing  atomic.Bool   // the last read failed, which the log said
}

// take keeps the list read or written, with its version in the store ("" where it is not known). The caller holds mu.
func (w *SwitchOffWatch) take(list SwitchOffs, version string) {
	w.list, w.version = list, version
	var off []string
	for i := range list {
		if list[i].Off() {
			off = append(off, list[i].Key())
		}
	}
	w.generation = ""
	if len(off) > 0 {
		slices.Sort(off)
		sum := sha256.Sum256([]byte(strings.Join(off, "\n")))
		w.generation = hex.EncodeToString(sum[:8])
	}
}

// Load reads the list; where it cannot be read, what was read before holds, and where Set took a list while it read,
// that list holds, being the newer.
func (w *SwitchOffWatch) Load(ctx context.Context) error {
	if w == nil || w.Store == nil {
		return nil
	}
	w.lastLook.Store(time.Now().UnixNano())
	w.mu.RLock()
	sets := w.sets
	w.mu.RUnlock()
	list, version, err := ReadSwitchOffs(ctx, w.Store)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	// a list written meanwhile is newer than the one read
	if w.sets != sets || (version != "" && version == w.version) {
		return nil
	}
	w.take(list, version)
	return nil
}

// Set takes the list as it was written, without waiting for the next read.
func (w *SwitchOffWatch) Set(list SwitchOffs) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sets++
	w.take(list, "")
}

// lookIfDue begins a read of the list in the background where the last one began Interval ago or longer, unless one
// runs already; where it began twice that ago (switchOffIdle at most, or the clock went back), the caller waits for
// it, switchOffWait at most.
func (w *SwitchOffWatch) lookIfDue() {
	if w == nil || w.Store == nil {
		return
	}
	interval := w.Interval
	if interval <= 0 {
		interval = switchOffInterval
	}
	since := time.Duration(time.Now().UnixNano() - w.lastLook.Load())
	if since >= 0 && since < interval {
		return
	}
	looked := w.beginLook()
	if since >= 0 && since < min(2*interval, switchOffIdle) {
		return
	}
	timer := time.NewTimer(switchOffWait)
	defer timer.Stop()
	select {
	case <-looked:
	case <-timer.C:
	}
}

// beginLook begins a read of the list in the background, or returns the one that runs: closed when it has ended. The
// log says once that the list cannot be read, not at every read while the store is away, and once that it can again.
func (w *SwitchOffWatch) beginLook() <-chan struct{} {
	w.lookMu.Lock()
	defer w.lookMu.Unlock()
	if w.look != nil {
		return w.look
	}
	looked := make(chan struct{})
	w.look = looked
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		err := w.Load(ctx)
		wasFailing := w.failing.Swap(err != nil)
		switch {
		case w.Log == nil:
		case err != nil && !wasFailing:
			w.Log.WarnContext(ctx, "the versions switched off cannot be read; the list read before holds", "err", err)
		case err == nil && wasFailing:
			w.Log.InfoContext(ctx, "the versions switched off are read again")
		}
		w.lookMu.Lock()
		w.look = nil
		w.lookMu.Unlock()
		close(looked)
	}()
	return looked
}

// List is the list as read last, read anew first where that is due (see lookIfDue).
func (w *SwitchOffWatch) List() SwitchOffs {
	if w == nil {
		return nil
	}
	w.lookIfDue()
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.list
}

// Off says whether the version of the package of the kind and name, from the catalog, is out of service (see
// theme.Switch).
func (w *SwitchOffWatch) Off(kind theme.Kind, name, version, catalogName string) bool {
	return w.List().Find(kind, name, version, catalogName).Off()
}

// Generation names what is out of service, the same on every server; "" while nothing is (see theme.Switch). The page
// caches ask it at every request, which reads the list anew where that is due (see lookIfDue).
func (w *SwitchOffWatch) Generation() string {
	if w == nil {
		return ""
	}
	w.lookIfDue()
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.generation
}

// The watch is what the themes of a server ask.
var _ theme.Switch = (*SwitchOffWatch)(nil)
