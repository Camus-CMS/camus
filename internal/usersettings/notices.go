package usersettings

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"time"
)

// What the editorial server has to tell somebody until they have seen it: that somebody else saved a page over changes
// of theirs (NoticeOverwritten), with what of them is lost. The notices are kept beside the settings of the user they
// are for, the newest last, at most maxNotices of them and none older than noticesFor; the user dismisses each.

// NoticeOverwritten is the kind of notice that somebody saved a page over changes of the user without having seen
// them, or kept the other version of them in a merge.
const NoticeOverwritten = "overwritten"

const (
	maxNotices = 50
	noticesFor = 30 * 24 * time.Hour
)

// Notice is something to tell a user.
type Notice struct {
	ID   string    `json:"id"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	// By: who did it (a user name).
	By string `json:"by"`
	// Path: the page; Workspace: where ("": the working tree); Title: its title then.
	Path      string `json:"path"`
	Workspace string `json:"workspace,omitempty"`
	Title     string `json:"title,omitempty"`
	// Fields: what of the user's changes is lost, as paths (see yamlmerge.Lost); none where that is not known.
	Fields []string `json:"fields,omitempty"`
	// Merged: the page was merged, and the one who merged kept their own version of these fields.
	Merged bool `json:"merged,omitempty"`
	// State: the SHA-256 (hex) of the page as the user's changes had left it, so that it can be shown again where the
	// history keeps it (see journal.Saves).
	State string `json:"state,omitempty"`
}

// Notices returns what is to be told to a user, the newest last.
func (s *Store) Notices(ctx context.Context, user string) ([]Notice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	return current(st.Notices, time.Now()), err
}

// AddNotice adds something to tell a user and returns it with its id and time. The oldest go when there are too many.
func (s *Store) AddNotice(ctx context.Context, user string, notice Notice) (Notice, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return Notice{}, err
	}
	notice.ID = hex.EncodeToString(buf)
	if notice.At.IsZero() {
		notice.At = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return Notice{}, err
	}
	st.Notices = append(current(st.Notices, time.Now()), notice)
	if len(st.Notices) > maxNotices {
		st.Notices = st.Notices[len(st.Notices)-maxNotices:]
	}
	return notice, s.write(ctx, st)
}

// DismissNotices forgets what a user has seen, by its ids; it returns how many of them were there.
func (s *Store) DismissNotices(ctx context.Context, user string, ids []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return 0, err
	}
	kept := current(st.Notices, time.Now())
	before := len(kept)
	st.Notices = slices.DeleteFunc(kept, func(n Notice) bool { return slices.Contains(ids, n.ID) })
	gone := before - len(st.Notices)
	if gone == 0 {
		return 0, nil
	}
	return gone, s.write(ctx, st)
}

// current leaves out the notices that are too old.
func current(notices []Notice, now time.Time) []Notice {
	return slices.DeleteFunc(slices.Clone(notices), func(n Notice) bool { return now.Sub(n.At) > noticesFor })
}
