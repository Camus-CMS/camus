package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

// The limits of the queue of a plugin.
const (
	maxWaiting = 10000          // events that wait; one more is dropped (and logged)
	maxFailed  = 100            // events kept that the plugin did not take; the oldest go first
	maxWait    = 24 * time.Hour // how long an event is sent again at most, counted from when it was added
)

// queue keeps the events for one plugin until it has taken them, in the order they came, one file each in the storage
// of the plugins (plugin_data): /<plugin>/waiting/…. An event the plugin refused for good, or did not take within a
// day, goes to /<plugin>/failed/…, where an administrator sends it again or discards it. Without a storage it lives in
// memory alone.
type queue struct {
	store resource.ReadWriter // nil: memory alone
	dir   string              // "/<plugin>"
	log   *slog.Logger

	mu      sync.Mutex
	waiting []*Entry
	failed  []*Entry // the newest last
	seq     int
	wake    chan struct{}
	memory  *cursor // the cursor, without a storage (nil: none)
	// times are the last times of the schedules that came, without a storage (see schedules.go).
	times map[string]scheduleState
	// served is the release every live server serves (see due): an event of it that comes only after that goes at
	// once, because the round that made it may have asked just before they answered.
	served string
}

// Entry is an event in the queue of a plugin.
type Entry struct {
	ID        string       `json:"id"` // the name of its file, without .json
	Event     plugin.Event `json:"event"`
	Since     time.Time    `json:"since"`      // when it was added
	NotBefore time.Time    `json:"not_before"` // it waits until then (see config.PluginDelay)
	// Attempts is how often it was sent and the plugin did not take it, Error what went wrong the last time, Failed
	// when it was given up (an event of /failed).
	Attempts int       `json:"attempts,omitempty"`
	Error    string    `json:"error,omitempty"`
	Failed   time.Time `json:"failed,omitzero"`
}

const (
	waitingDir = "/waiting"
	failedDir  = "/failed"
	cursorFile = "/cursor.json"
)

// fileTime names the files after the time their events were added, so that their names sort in that order.
const fileTime = "20060102T150405.000000000Z"

func newQueue(store resource.ReadWriter, name string, log *slog.Logger) *queue {
	return &queue{store: store, dir: "/" + name, log: log, wake: make(chan struct{}, 1)}
}

func (q *queue) file(sub, id string) string { return q.dir + sub + "/" + id + ".json" }

// load takes up what the storage holds: the events that wait, and those that failed.
func (q *queue) load(ctx context.Context) error {
	if q.store == nil {
		return nil
	}
	waiting, err := q.read(ctx, waitingDir)
	if err != nil {
		return err
	}
	failed, err := q.read(ctx, failedDir)
	if err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting, q.failed = waiting, failed
	return nil
}

func (q *queue) read(ctx context.Context, sub string) ([]*Entry, error) {
	entries, err := q.store.List(ctx, q.dir+sub)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the events of the plugin: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir && strings.HasSuffix(entry.Name, ".json") {
			names = append(names, entry.Name)
		}
	}
	slices.Sort(names)
	var out []*Entry
	for _, name := range names {
		got, err := q.store.Get(ctx, q.dir+sub+"/"+name)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("the events of the plugin: %w", err)
		}
		entry := &Entry{}
		if err := json.Unmarshal(got.Data, entry); err != nil || entry.Event.ID == "" {
			q.log.ErrorContext(ctx, "a file of the events of a plugin holds no event; it is deleted",
				"file", q.dir+sub+"/"+name, "err", err)
			q.remove(ctx, q.dir+sub+"/"+name)
			continue
		}
		entry.ID = strings.TrimSuffix(name, ".json")
		out = append(out, entry)
	}
	return out, nil
}

// add puts an event at the end of the queue, and into the storage. An event the storage does not take waits in memory
// alone (and is logged).
func (q *queue) add(ctx context.Context, event plugin.Event, notBefore time.Time) {
	now := time.Now().UTC()
	q.mu.Lock()
	if slices.ContainsFunc(q.waiting, func(e *Entry) bool { return e.Event.ID == event.ID }) {
		q.mu.Unlock()
		return // it waits already (the round that added it could not note that it did)
	}
	if len(q.waiting) >= maxWaiting {
		q.mu.Unlock()
		q.log.ErrorContext(ctx, "an event for a plugin was dropped: too many wait", "plugin", q.name(),
			"event", event.ID)
		return
	}
	q.seq++
	if q.servedLocked(event) {
		notBefore = now
	}
	entry := &Entry{
		ID:    fmt.Sprintf("%s-%06d", now.Format(fileTime), q.seq%1000000),
		Event: event, Since: now, NotBefore: notBefore.UTC(),
	}
	q.mu.Unlock()
	if err := q.write(ctx, waitingDir, entry); err != nil {
		q.log.ErrorContext(ctx, "an event for a plugin waits in memory alone: it could not be kept",
			"plugin", q.name(), "event", event.ID, "err", err)
	}
	q.mu.Lock()
	late := entry.NotBefore.After(now) && q.servedLocked(event) // the live servers answered while it was written
	if late {
		fresh := *entry
		fresh.NotBefore = time.Now().UTC()
		entry = &fresh
	}
	q.waiting = append(q.waiting, entry)
	q.mu.Unlock()
	if late {
		if err := q.write(ctx, waitingDir, entry); err != nil {
			q.log.WarnContext(ctx, "an event for a plugin goes now, but its file still says later",
				"plugin", q.name(), "event", event.ID, "err", err)
		}
	}
	q.signal()
}

// servedLocked says whether event belongs to the release every live server serves. q.mu is held.
func (q *queue) servedLocked(event plugin.Event) bool {
	return q.served != "" && strings.HasPrefix(event.ID, q.served+"@")
}

// due lets the events of the release go that wait until later: every live server serves it now. A waiting event is
// replaced by a copy that goes now, so that the delivery, which may hold the old one, reads nothing that changes; one
// added later goes at once (see add).
func (q *queue) due(ctx context.Context, release string) {
	now := time.Now().UTC()
	var changed []Entry
	q.mu.Lock()
	q.served = release
	for i, entry := range q.waiting {
		if strings.HasPrefix(entry.Event.ID, release+"@") && entry.NotBefore.After(now) {
			fresh := *entry
			fresh.NotBefore = now
			q.waiting[i] = &fresh
			changed = append(changed, fresh)
		}
	}
	q.mu.Unlock()
	for i := range changed {
		if err := q.write(ctx, waitingDir, &changed[i]); err != nil {
			q.log.WarnContext(ctx, "an event for a plugin goes now, but its file still says later",
				"plugin", q.name(), "event", changed[i].Event.ID, "err", err)
		}
	}
	if len(changed) > 0 {
		q.signal()
	}
}

func (q *queue) name() string { return strings.TrimPrefix(q.dir, "/") }

func (q *queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) write(ctx context.Context, sub string, entry *Entry) error {
	if q.store == nil {
		return nil
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return q.store.Put(ctx, q.file(sub, entry.ID), data)
}

func (q *queue) remove(ctx context.Context, file string) {
	if q.store == nil {
		return
	}
	if err := q.store.Delete(context.WithoutCancel(ctx), file); err != nil && !errors.Is(err, resource.ErrNotFound) {
		q.log.ErrorContext(ctx, "a file of the events of a plugin could not be deleted; its event may go out again "+
			"after a restart", "file", file, "err", err)
	}
}

// first is the event that goes next.
func (q *queue) first() (*Entry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) == 0 {
		return nil, false
	}
	return q.waiting[0], true
}

// done takes the first event from the queue: the plugin took it.
func (q *queue) done(ctx context.Context, entry *Entry) {
	q.mu.Lock()
	q.waiting = slices.DeleteFunc(q.waiting, func(e *Entry) bool { return e == entry })
	q.mu.Unlock()
	q.remove(ctx, q.file(waitingDir, entry.ID))
}

// tried notes that the plugin did not take the event this time.
func (q *queue) tried(entry *Entry, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry.Attempts++
	entry.Error = truncate(err.Error(), 500)
}

// fail takes the first event from the queue to the failed ones.
func (q *queue) fail(ctx context.Context, entry *Entry, err error) {
	q.mu.Lock()
	q.waiting = slices.DeleteFunc(q.waiting, func(e *Entry) bool { return e == entry })
	entry.Error, entry.Failed = truncate(err.Error(), 500), time.Now().UTC()
	q.failed = append(q.failed, entry)
	var dropped []*Entry
	if len(q.failed) > maxFailed {
		dropped = slices.Clone(q.failed[:len(q.failed)-maxFailed])
		q.failed = slices.Clone(q.failed[len(q.failed)-maxFailed:])
	}
	q.mu.Unlock()
	if werr := q.write(ctx, failedDir, entry); werr != nil {
		q.log.ErrorContext(ctx, "a failed event of a plugin is kept in memory alone", "plugin", q.name(),
			"event", entry.Event.ID, "err", werr)
	}
	q.remove(ctx, q.file(waitingDir, entry.ID))
	for _, old := range dropped {
		q.remove(ctx, q.file(failedDir, old.ID))
	}
}

// ErrNoEntry is the error of a failed event that is not there.
var ErrNoEntry = errors.New("there is no such event")

// retry puts a failed event at the end of the queue again, to be sent at once.
func (q *queue) retry(ctx context.Context, id string) error {
	q.mu.Lock()
	i := slices.IndexFunc(q.failed, func(e *Entry) bool { return e.ID == id })
	if i < 0 {
		q.mu.Unlock()
		return ErrNoEntry
	}
	entry := q.failed[i]
	q.failed = slices.Delete(q.failed, i, i+1)
	q.mu.Unlock()
	q.remove(ctx, q.file(failedDir, entry.ID))
	q.add(ctx, entry.Event, time.Time{})
	return nil
}

// discard deletes a failed event.
func (q *queue) discard(ctx context.Context, id string) error {
	q.mu.Lock()
	i := slices.IndexFunc(q.failed, func(e *Entry) bool { return e.ID == id })
	if i < 0 {
		q.mu.Unlock()
		return ErrNoEntry
	}
	entry := q.failed[i]
	q.failed = slices.Delete(q.failed, i, i+1)
	q.mu.Unlock()
	q.remove(ctx, q.file(failedDir, entry.ID))
	return nil
}

// entries are copies of the events that wait and of those that failed (the newest first).
func (q *queue) entries() (waiting, failed []Entry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	waiting = make([]Entry, 0, len(q.waiting))
	for _, e := range q.waiting {
		waiting = append(waiting, *e)
	}
	failed = make([]Entry, 0, len(q.failed))
	for i := len(q.failed) - 1; i >= 0; i-- {
		failed = append(failed, *q.failed[i])
	}
	return waiting, failed
}

// counts are how many events wait and how many failed.
func (q *queue) counts() (waiting, failed int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.waiting), len(q.failed)
}

// cursor is how far a plugin has heard of the releases: the last one that went live it got the events of ("": none
// was live then), and the moment it looked last: the pages that went off the net at their time up to then it heard of
// (zero: none).
type cursor struct {
	Release string    `json:"release"`
	At      time.Time `json:"at,omitzero"` // when that one went live
	Seen    time.Time `json:"seen,omitzero"`
}

// cursor reads where the plugin stands; ok is false when it never looked.
func (q *queue) cursor(ctx context.Context) (cursor, bool, error) {
	if q.store == nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.memory == nil {
			return cursor{}, false, nil
		}
		return *q.memory, true, nil
	}
	got, err := q.store.Get(ctx, q.dir+cursorFile)
	if errors.Is(err, resource.ErrNotFound) {
		return cursor{}, false, nil
	}
	if err != nil {
		return cursor{}, false, err
	}
	var heard cursor
	if err := json.Unmarshal(got.Data, &heard); err != nil {
		return cursor{}, false, fmt.Errorf("%s: %w", q.dir+cursorFile, err)
	}
	return heard, true, nil
}

func (q *queue) setCursor(ctx context.Context, heard cursor) error {
	if q.store == nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.memory = &heard
		return nil
	}
	data, err := json.Marshal(heard)
	if err != nil {
		return err
	}
	return q.store.Put(ctx, q.dir+cursorFile, data)
}
