package usersettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Collected is an e-mail of the editorial server that waits to go out with the others of a day, as it was written for
// the user: its kind, subject and text (without the line at its end every e-mail has), and when it came.
type Collected struct {
	Kind    string    `json:"kind"`
	Subject string    `json:"subject"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
}

// MaxCollected is how many e-mails wait for a user at most; beyond it the oldest go, so that a file of the settings
// stays small while nothing sends the collected ones (e-mail switched off).
const MaxCollected = 200

// Collect keeps an e-mail for a user until the collected ones go out together (see Collected and Taken).
func (s *Store) Collect(ctx context.Context, user string, mail Collected) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return err
	}
	st.Collected = append(st.Collected, mail)
	if extra := len(st.Collected) - MaxCollected; extra > 0 {
		st.Collected = st.Collected[extra:]
	}
	return s.write(ctx, st)
}

// Collected returns the e-mails that wait for a user, the oldest first, with their settings.
func (s *Store) Collected(ctx context.Context, user string) ([]Collected, Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	return st.Collected, st.Settings, err
}

// Taken forgets the first count e-mails that wait for a user: they went out (what came since stays).
func (s *Store) Taken(ctx context.Context, user string, count int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil || count <= 0 {
		return err
	}
	st.Collected = st.Collected[min(count, len(st.Collected)):]
	return s.write(ctx, st)
}

// Collecting returns the users for whom e-mails wait (see Collect), read from every file: what the editorial server
// looks at when it starts.
func (s *Store) Collecting(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.rw.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		loaded, err := s.rw.Get(ctx, "/"+entry.Name)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var st stored
		if json.Unmarshal(loaded.Data, &st) != nil || len(st.Collected) == 0 || "/"+entry.Name != file(st.User) {
			continue
		}
		out = append(out, st.User)
	}
	return out, nil
}

// Next is when the e-mails collected since a time go out: the first DigestAt after it, in DigestZone, or in zone where
// the user named none.
func (s Settings) Next(since time.Time, zone *time.Location) time.Time {
	if s.DigestZone != "" {
		if loc, err := time.LoadLocation(s.DigestZone); err == nil {
			zone = loc
		}
	}
	at := s.DigestAt
	if !digestAt.MatchString(at) {
		at = DefaultDigestAt
	}
	clock, _ := time.Parse("15:04", at)
	local := since.In(zone)
	next := time.Date(local.Year(), local.Month(), local.Day(), clock.Hour(), clock.Minute(), 0, 0, zone)
	if !next.After(since) {
		next = time.Date(local.Year(), local.Month(), local.Day()+1, clock.Hour(), clock.Minute(), 0, 0, zone)
	}
	return next
}
