package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Dismissal is a hint the editors find not needed (see Store.Dismiss): what it is about, which hint, who said so and
// when.
type Dismissal struct {
	Subject string    `json:"subject"`
	Hint    string    `json:"hint"`
	User    string    `json:"user"`
	At      time.Time `json:"at"`
}

// dismissedFile holds the dismissals, all of them in one file: there are few, and they are always read together.
const dismissedFile = "/dismissed.json"

// Dismissed returns the hints found not needed, the oldest first.
func (s *Store) Dismissed(ctx context.Context) ([]Dismissal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readDismissed(ctx)
}

// Dismiss records that user finds the hint about subject (a resource path) not needed, and returns the record. A hint
// dismissed already stays as it was.
func (s *Store) Dismiss(ctx context.Context, user, subject, hint string) (Dismissal, error) {
	if !strings.HasPrefix(subject, "/") {
		return Dismissal{}, fmt.Errorf("%w: the subject is a resource path, not %q", ErrInvalid, subject)
	}
	if err := checkHint(hint); err != nil {
		return Dismissal{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readDismissed(ctx)
	if err != nil {
		return Dismissal{}, err
	}
	for _, d := range list {
		if d.Subject == subject && d.Hint == hint {
			return d, nil
		}
	}
	d := Dismissal{Subject: subject, Hint: hint, User: user, At: s.now()}
	return d, s.writeDismissed(ctx, append(list, d))
}

// Restore takes back that the hint about subject is not needed (ErrNotFound when nobody said so).
func (s *Store) Restore(ctx context.Context, subject, hint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readDismissed(ctx)
	if err != nil {
		return err
	}
	for i, d := range list {
		if d.Subject == subject && d.Hint == hint {
			return s.writeDismissed(ctx, append(list[:i:i], list[i+1:]...))
		}
	}
	return fmt.Errorf("%w: the hint is not dismissed", ErrNotFound)
}

// moveDismissals gives the dismissals about from, or about something below it, the same subject at to (see
// MoveSubjects). The caller holds mu.
func (s *Store) moveDismissals(ctx context.Context, from, to string) error {
	list, err := s.readDismissed(ctx)
	if err != nil || len(list) == 0 {
		return err
	}
	moved := false
	for i, d := range list {
		if target, ok := movedTo(d.Subject, from, to); ok {
			list[i].Subject = target
			moved = true
		}
	}
	if !moved {
		return nil
	}
	return s.writeDismissed(ctx, list)
}

// movedTo is where subject is once from moved to to, and whether the move took it along: it is from, or lies below it.
func movedTo(subject, from, to string) (string, bool) {
	switch {
	case subject == from:
		return to, true
	case strings.HasPrefix(subject, strings.TrimSuffix(from, "/")+"/"):
		return strings.TrimSuffix(to, "/") + strings.TrimPrefix(subject, strings.TrimSuffix(from, "/")), true
	}
	return "", false
}

// readDismissed reads the dismissals; none while the file is not there. The caller holds mu.
func (s *Store) readDismissed(ctx context.Context) ([]Dismissal, error) {
	loaded, err := s.rw.Get(ctx, dismissedFile)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Dismissal
	if err := json.Unmarshal(loaded.Data, &list); err != nil {
		return nil, fmt.Errorf("the hints found not needed cannot be read (%s): %w", dismissedFile, err)
	}
	return list, nil
}

// writeDismissed stores the dismissals; without any, the file goes. The caller holds mu.
func (s *Store) writeDismissed(ctx context.Context, list []Dismissal) error {
	if len(list) == 0 {
		if err := s.rw.Delete(ctx, dismissedFile); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, dismissedFile, b)
}
