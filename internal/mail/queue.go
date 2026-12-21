package mail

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

	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/resource"
)

// MaxQueued is how many messages a Queue holds at most; what comes beyond them is dropped (and logged).
const MaxQueued = 1000

// maxWait is how long a message waits in a Queue at most, while the mail server fails; then it is dropped.
const maxWait = 24 * time.Hour

// Queue sends messages in the background, one after the other and at most PerMinute (default 60) a minute: the e-mails
// that the people of the editorial server get (see admin/notify.go), so that whoever causes one does not wait for the
// mail server. When the mail server fails, the queue waits and tries the same message again, a minute later and then
// longer apart (at most an hour); a message the mail server refuses for good is dropped, and so is one not sent within
// a day (counted from when it was added, across restarts).
//
// With a Store the queue keeps each message there until it is sent or dropped, one JSON file each, and takes up what
// waited when the server stopped (Load): a restart loses nothing, though a message that was being sent when the server
// stopped, or whose file could not be deleted, may go out twice. Without one it lives in memory alone.
type Queue struct {
	Sender    Sender
	PerMinute int
	Log       *slog.Logger
	// Alarm lets something outside wake the queue (see package alarm): it sends what waits at once. nil: nothing
	// does.
	Alarm *alarm.Clock
	// Store: where the waiting messages are kept (a storage of its own; see Load); nil keeps them in memory alone.
	Store resource.ReadWriter

	mu      sync.Mutex
	waiting []queued
	seq     int // counts the files written, which keeps the order of messages added in the same instant
	wake    chan struct{}
	retry   time.Duration // the first wait after a failure (default a minute; the tests shorten it)
}

type queued struct {
	msg   Message
	since time.Time
	file  string // its file in the Store ("": none)
}

// stored is the file of a waiting message.
type stored struct {
	To      string      `json:"to"`
	Subject string      `json:"subject"`
	Text    string      `json:"text"`
	HTML    string      `json:"html,omitempty"`
	Header  [][2]string `json:"header,omitempty"`
	Kind    string      `json:"kind"`
	Since   time.Time   `json:"since"`
	Files   []File      `json:"files,omitempty"`
}

// fileTime names the files of the messages after the time they were added, so that their names sort in that order.
const fileTime = "20060102T150405.000000000Z"

// Add puts messages at the end of the queue, and into its Store. A message the Store does not take is kept in memory
// alone (and logged).
func (q *Queue) Add(ctx context.Context, msgs ...Message) {
	for _, msg := range msgs {
		q.mu.Lock()
		full := len(q.waiting) >= MaxQueued
		q.seq++
		item := queued{msg: msg, since: time.Now().UTC()}
		if q.Store != nil {
			item.file = fmt.Sprintf("/%s-%06d.json", item.since.Format(fileTime), q.seq%1000000)
		}
		q.mu.Unlock()
		if full {
			q.Log.ErrorContext(ctx, "an e-mail was dropped: too many wait to be sent", "kind", msg.Kind, "to", msg.To)
			continue
		}
		if item.file != "" {
			if err := q.write(ctx, item); err != nil {
				q.Log.ErrorContext(ctx, "an e-mail waits in memory alone: it could not be kept in the queue",
					"kind", msg.Kind, "to", msg.To, "err", err)
				item.file = ""
			}
		}
		q.mu.Lock()
		q.waiting = append(q.waiting, item)
		q.mu.Unlock()
	}
	q.mu.Lock()
	wake := q.signal()
	q.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (q *Queue) write(ctx context.Context, item queued) error {
	data, err := json.Marshal(stored{
		To: item.msg.To, Subject: item.msg.Subject, Text: item.msg.Text, HTML: item.msg.HTML, Header: item.msg.Header,
		Kind: item.msg.Kind, Since: item.since, Files: item.msg.Files,
	})
	if err != nil {
		return err
	}
	return q.Store.Put(ctx, item.file, data)
}

// Load takes up the messages that waited in the Store when the server stopped, in the order they were added and ahead
// of those added since. A file that holds no message is deleted (and logged). Call it before Run.
func (q *Queue) Load(ctx context.Context) error {
	if q.Store == nil {
		return nil
	}
	entries, err := q.Store.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("the mail queue: %w", err)
	}
	q.mu.Lock()
	waiting := map[string]bool{} // added already, since the server started
	for _, item := range q.waiting {
		waiting[item.file] = true
	}
	q.mu.Unlock()
	var names []string
	for _, entry := range entries {
		if name := "/" + entry.Name; !entry.IsDir && strings.HasSuffix(name, ".json") && !waiting[name] {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var loaded []queued
	for _, name := range names {
		got, err := q.Store.Get(ctx, name)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("the mail queue: %w", err)
		}
		var st stored
		if err := json.Unmarshal(got.Data, &st); err != nil || st.To == "" {
			q.Log.ErrorContext(ctx, "a file of the mail queue holds no e-mail; it is deleted", "file", name, "err", err)
			q.remove(ctx, name)
			continue
		}
		loaded = append(loaded, queued{
			msg: Message{
				To: st.To, Subject: st.Subject, Text: st.Text, HTML: st.HTML, Header: st.Header, Kind: st.Kind,
				Files: st.Files,
			},
			since: st.Since, file: name,
		})
	}
	if len(loaded) > 0 {
		q.Log.InfoContext(ctx, "e-mails that waited when the server stopped are sent", "count", len(loaded))
	}
	q.mu.Lock()
	q.waiting = append(loaded, q.waiting...)
	q.mu.Unlock()
	return nil
}

// Len is how many messages wait.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.waiting)
}

func (q *Queue) observe(_ context.Context, observer metric.Observer) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	age := 0.0
	if len(q.waiting) > 0 { // the oldest first: Load puts what waited before those added since
		age = max(time.Since(q.waiting[0].since).Seconds(), 0)
	}
	observer.ObserveInt64(queuedCount, int64(len(q.waiting)))
	observer.ObserveFloat64(queuedAge, age)
	return nil
}

func (q *Queue) signal() chan struct{} {
	if q.wake == nil {
		q.wake = make(chan struct{}, 1)
	}
	return q.wake
}

func (q *Queue) first() (queued, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) == 0 {
		return queued{}, false
	}
	return q.waiting[0], true
}

// drop takes the first message from the queue and its file from the Store.
func (q *Queue) drop(ctx context.Context) {
	q.mu.Lock()
	item := q.waiting[0]
	q.waiting = q.waiting[1:]
	q.mu.Unlock()
	if item.file != "" {
		q.remove(context.WithoutCancel(ctx), item.file)
	}
}

func (q *Queue) remove(ctx context.Context, file string) {
	if err := q.Store.Delete(ctx, file); err != nil && !errors.Is(err, resource.ErrNotFound) {
		q.Log.ErrorContext(ctx, "a file of the mail queue could not be deleted; its e-mail may go out again after "+
			"a restart", "file", file, "err", err)
	}
}

// Run sends what the queue holds until ctx ends. Meanwhile it tells how many messages wait, and since when the oldest
// (camus.mail.queued, camus.mail.age).
func (q *Queue) Run(ctx context.Context) {
	q.mu.Lock()
	wake := q.signal()
	q.mu.Unlock()
	if registration, err := meter.RegisterCallback(q.observe, queuedCount, queuedAge); err != nil {
		q.Log.WarnContext(ctx, "opentelemetry", "err", err)
	} else {
		defer func() { _ = registration.Unregister() }()
	}
	perMinute := q.PerMinute
	if perMinute <= 0 {
		perMinute = 60
	}
	retry := q.retry
	if retry <= 0 {
		retry = time.Minute
	}
	failures := 0
	loop := q.Alarm.Loop("e-mails")
	defer loop.Stop()
	for {
		next, ok := q.first()
		if !ok {
			if !loop.Sleep(ctx, alarm.Forever, time.Time{}, wake) {
				return
			}
			continue
		}
		if time.Since(next.since) > maxWait {
			q.Log.ErrorContext(ctx, "an e-mail was dropped: it could not be sent for a day", "kind", next.msg.Kind,
				"to", next.msg.To)
			q.drop(ctx)
			continue
		}
		pause := time.Minute / time.Duration(perMinute)
		switch err := q.Sender.Send(CallerLogs(ctx), next.msg); {
		case err == nil:
			q.drop(ctx)
			failures = 0
		case errors.Is(err, ErrRefused):
			q.Log.WarnContext(ctx, "an e-mail was refused by the mail server", "kind", next.msg.Kind, "to", next.msg.To,
				"err", err)
			q.drop(ctx)
			failures = 0
		case errors.Is(err, ErrMalformed): // it would hold back every message after it, for a day
			q.Log.ErrorContext(ctx, "an e-mail was dropped: it cannot be written as a mail", "kind", next.msg.Kind,
				"err", err)
			q.drop(ctx)
			failures = 0
		case ctx.Err() != nil:
			return
		default:
			failures++
			pause = min(retry<<min(failures-1, 6), time.Hour)
			q.Log.WarnContext(ctx, "an e-mail could not be sent; it is tried again", "kind", next.msg.Kind,
				"to", next.msg.To, "in", pause, "err", err)
			// the round ends: the next try is due, and a wake tries at once
			if !loop.Sleep(ctx, pause, time.Now().Add(pause), nil) {
				return
			}
			continue
		}
		select { // what the mail server takes per minute
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}
