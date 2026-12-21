// Package audittest is a Recorder for tests: it keeps the events in memory, and can be made to refuse them.
package audittest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/resource"
)

// ErrRefused is what a Recorder returns while it fails (see Fail).
var ErrRefused = errors.New("audittest: the recorder refuses the event")

// Recorder keeps the events it is given, the oldest first.
type Recorder struct {
	mu     sync.Mutex
	events []audit.Event
	fail   func(audit.Event) bool
}

// Record keeps the event, or refuses it while Fail says so.
func (r *Recorder) Record(_ context.Context, event audit.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil && r.fail(event) {
		return ErrRefused
	}
	r.events = append(r.events, event)
	return nil
}

// Fail makes the recorder refuse the events of which refuse says so (nil: none).
func (r *Recorder) Fail(refuse func(audit.Event) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = refuse
}

// Events returns the events kept so far.
func (r *Recorder) Events() []audit.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// Actions returns the actions of the events kept so far.
func (r *Recorder) Actions() []string {
	var actions []string
	for _, event := range r.Events() {
		actions = append(actions, event.Action)
	}
	return actions
}

// Find returns the events of the action.
func (r *Recorder) Find(action string) []audit.Event {
	var found []audit.Event
	for _, event := range r.Events() {
		if event.Action == action {
			found = append(found, event)
		}
	}
	return found
}

// Reset forgets the events kept so far.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = nil
}

// Keeper is a Recorder that keeps the content of what is written as well (audit.ContentKeeper), in memory.
type Keeper struct {
	Recorder
	// Off makes it keep no content (KeepsContent), like a recorder configured so.
	Off bool

	mu       sync.Mutex
	contents map[string][]byte
	refuse   bool
}

// KeepsContent reports whether it keeps content: unless it is Off.
func (k *Keeper) KeepsContent() bool { return !k.Off }

// Keep keeps the content under its sum, or refuses it: where it has another sum, or while RefuseContent says so.
func (k *Keeper) Keep(_ context.Context, sum string, content io.Reader) error {
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.refuse {
		return ErrRefused
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
		return fmt.Errorf("audittest: the content has another sum than %s", sum)
	}
	if k.contents == nil {
		k.contents = map[string][]byte{}
	}
	k.contents[sum] = data
	return nil
}

// Kept opens the content kept under sum.
func (k *Keeper) Kept(_ context.Context, sum string) (io.ReadCloser, error) {
	data, ok := k.Content(sum)
	if !ok {
		return nil, resource.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// RefuseContent makes it refuse the content it is given (false: keep it again).
func (k *Keeper) RefuseContent(refuse bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.refuse = refuse
}

// Content returns the content kept under sum, and whether there is one.
func (k *Keeper) Content(sum string) ([]byte, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	data, ok := k.contents[sum]
	return data, ok
}

// Contents returns how many contents it keeps.
func (k *Keeper) Contents() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.contents)
}
