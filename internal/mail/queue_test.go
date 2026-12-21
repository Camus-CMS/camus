package mail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// flaky fails as often as fail says before it takes a message on, and refuses the addresses of refuse for good.
type flaky struct {
	mu     sync.Mutex
	fail   int
	refuse []string
	tries  int
	sent   []string
	loud   int // tries without CallerLogs, in which SMTP would log the failure a second time
}

func (f *flaky) Send(ctx context.Context, msg Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tries++
	if ctx.Value(callerLogs{}) == nil {
		f.loud++
	}
	switch {
	case slices.Contains(f.refuse, msg.To):
		return ErrRefused
	case f.fail > 0:
		f.fail--
		return errors.New("connection refused")
	}
	f.sent = append(f.sent, msg.To)
	return nil
}

func (f *flaky) got() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.sent...), f.tries
}

// The queue sends in order, tries a message again while the mail server fails, and drops one it refuses for good.
func TestAQueueSendsInOrderAndTriesAgain(t *testing.T) {
	sender := &flaky{fail: 2, refuse: []string{"gone@example.org"}}
	queue := &Queue{
		Sender: sender, PerMinute: 60000, retry: 5 * time.Millisecond,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	queue.Add(ctx, Message{To: "ada@example.org"}, Message{To: "gone@example.org"}, Message{To: "bob@example.org"})
	deadline := time.Now().Add(5 * time.Second)
	for queue.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	sent, tries := sender.got()
	if !slices.Equal(sent, []string{"ada@example.org", "bob@example.org"}) || tries != 5 || queue.Len() != 0 {
		t.Fatalf("sent %q in %d tries, %d waiting", sent, tries, queue.Len())
	}
	if sender.loud != 0 { // the queue logs what fails itself, with when it tries again
		t.Errorf("%d tries without CallerLogs", sender.loud)
	}
	// what comes later goes out as well
	queue.Add(ctx, Message{To: "cy@example.org"})
	for queue.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if sent, _ := sender.got(); len(sent) != 3 || sent[2] != "cy@example.org" {
		t.Errorf("later: %q", sent)
	}
}

// A queue holds MaxQueued messages at most.
func TestAQueueIsBounded(t *testing.T) {
	queue := &Queue{Sender: &Outbox{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for range MaxQueued + 5 {
		queue.Add(t.Context(), Message{To: "ada@example.org"})
	}
	if queue.Len() != MaxQueued {
		t.Errorf("%d waiting", queue.Len())
	}
}

// waitFor waits until the queue is empty.
func waitFor(t *testing.T, queue *Queue) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for queue.Len() > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if queue.Len() > 0 {
		t.Fatalf("%d still wait", queue.Len())
	}
}

// files are the names of the files in a storage.
func files(t *testing.T, store resource.ReadWriter) []string {
	t.Helper()
	entries, err := store.List(t.Context(), "/")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name)
	}
	return out
}

// With a store, what waits when the server stops is sent after its restart, in its order and ahead of what came since;
// what was sent is gone from the store, and a file that holds no message is deleted.
func TestAQueueWithAStoreKeepsWhatWaitsAcrossARestart(t *testing.T) {
	store := resource.NewMem(map[string][]byte{"/kaputt.json": []byte("{")})
	logs := slog.New(slog.NewTextHandler(io.Discard, nil))
	down := &flaky{fail: 1000}
	before := &Queue{Sender: down, PerMinute: 60000, retry: time.Hour, Log: logs, Store: store}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { before.Run(ctx); close(done) }()
	before.Add(ctx, Message{
		To: "ada@example.org", Subject: "One", Text: "Hello", Kind: "request",
		Header: [][2]string{{"List-Id", "camus"}},
		Files:  []File{{Name: "cv.pdf", Type: "application/pdf", Data: []byte("%PDF-1.7 …")}},
	}, Message{To: "bob@example.org", Subject: "Two"})
	before.Add(ctx, Message{To: "cy@example.org", Subject: "Three"})
	deadline := time.Now().Add(5 * time.Second)
	for _, tries := down.got(); tries == 0 && time.Now().Before(deadline); _, tries = down.got() {
		time.Sleep(time.Millisecond)
	}
	stop() // the server stops while the mail server is down
	<-done
	if got := files(t, store); len(got) != 4 {
		t.Fatalf("three e-mails and the broken file wait: %q", got)
	}

	sender := &Outbox{}
	after := &Queue{Sender: sender, PerMinute: 60000, Log: logs, Store: store}
	after.Add(t.Context(), Message{To: "dora@example.org", Subject: "Four"}) // added before Load: it goes last
	if err := after.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, stop = context.WithCancel(t.Context())
	done = make(chan struct{})
	go func() { after.Run(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	waitFor(t, after)
	var subjects []string
	for _, msg := range sender.Sent() {
		subjects = append(subjects, msg.Subject)
	}
	if !slices.Equal(subjects, []string{"One", "Two", "Three", "Four"}) {
		t.Fatalf("sent %q", subjects)
	}
	if first := sender.Sent()[0]; first.To != "ada@example.org" || first.Text != "Hello" || first.Kind != "request" ||
		!slices.Equal(first.Header, [][2]string{{"List-Id", "camus"}}) || len(first.Files) != 1 ||
		first.Files[0].Name != "cv.pdf" || string(first.Files[0].Data) != "%PDF-1.7 …" {
		t.Errorf("the first, as it was added: %+v", first)
	}
	if got := files(t, store); len(got) != 0 {
		t.Errorf("the store is empty: %q", got)
	}
}

// A message counts its day from when it was added, across restarts.
func TestAMessageThatWaitedADayIsDroppedAfterARestart(t *testing.T) {
	old := `{"to": "ada@example.org", "subject": "Alt", "since": "` +
		time.Now().Add(-maxWait-time.Hour).UTC().Format(time.RFC3339) + `"}`
	store := resource.NewMem(map[string][]byte{"/20260101T000000.000000000Z-000001.json": []byte(old)})
	sender := &Outbox{}
	queue := &Queue{Sender: sender, PerMinute: 60000, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store}
	if err := queue.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	waitFor(t, queue)
	if len(sender.Sent()) != 0 || len(files(t, store)) != 0 {
		t.Errorf("sent %+v, left %q", sender.Sent(), files(t, store))
	}
}

// composing takes a message on as the SMTP sender does once it wrote it for the mail server (see compose), and keeps
// what it wrote.
type composing struct {
	mu      sync.Mutex
	written []string
}

func (c *composing) Send(_ context.Context, msg Message) error {
	_, data, err := compose(&mail.Address{Address: "noreply@example.org"}, msg, time.Now())
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.written = append(c.written, string(data))
	return nil
}

// A message that cannot be written as a mail holds back none that come after it: a line break in a subject, which a
// title of an editor may bring, goes as a space, and a message that cannot be sent at all is dropped at once.
func TestAMessageThatCannotBeSentHoldsBackNoOther(t *testing.T) {
	sender := &composing{}
	queue := &Queue{Sender: sender, PerMinute: 60000, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	queue.Add(ctx,
		Message{To: "ada@example.org", Subject: "Task: Call\r\nthe printer", Text: "Hello"},
		Message{To: "bob@example.org\nBcc: all@example.org", Subject: "Hello", Text: "Hello"},
		Message{To: "cy@example.org", Subject: "Reset your password", Text: "Hello"},
	)
	waitFor(t, queue)
	sender.mu.Lock()
	defer sender.mu.Unlock()
	if len(sender.written) != 2 || !strings.Contains(sender.written[0], "\r\nSubject: Task: Call the printer\r\n") ||
		!strings.Contains(sender.written[1], "\r\nSubject: Reset your password\r\n") {
		t.Errorf("sent: %q", sender.written)
	}
}
