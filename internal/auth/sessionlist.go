package auth

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
)

// The sessions of the editorial server are known to it, beside the cookie that carries them: a cookie whose session is
// not in the list signs nobody in, however valid its seal. So a single session can be ended, one ends after a time
// without a request (Config.SessionIdle), and an account sees where it is signed in. The list lies in sessions.json
// beside the user file, written atomically under a lock file as the user file is; it holds no secret (the cookie is
// not in it, only its SessionID).

// seenStep: the last request of a session is written down to the minute, so that a session that is in use writes the
// list at most once a minute.
const seenStep = time.Minute

// maxAgent: how much of the User-Agent a session keeps.
const maxAgent = 256

// Session is a session as the server keeps it.
type Session struct {
	ID      string    `json:"id"`   // SessionID of its cookie
	User    string    `json:"user"` // the ID of the account
	Epoch   int       `json:"epoch"`
	Via     string    `json:"via"` // password, passkey or the name of a provider
	MFA     bool      `json:"mfa,omitempty"`
	Methods []string  `json:"methods,omitempty"`
	Level   string    `json:"level,omitempty"`
	Started time.Time `json:"started"`
	Expires time.Time `json:"expires"`
	// Seen: the last request (to the minute), from SeenIP.
	Seen   time.Time `json:"seen"`
	SeenIP string    `json:"seen_ip"`
	IP     string    `json:"ip"`    // of the sign-in
	Agent  string    `json:"agent"` // the browser of the sign-in, as its User-Agent names it
}

// Factors returns how the person of the session proved who they are.
func (s Session) Factors() authz.Factors {
	return authz.Factors{Methods: s.Methods, Level: s.Level, MFA: s.MFA}
}

// sessionList is the list of the sessions in its file (see storefile.go).
type sessionList struct {
	mu       sync.Mutex
	file     *storeFile
	sessions []Session
}

type sessionFile struct {
	Version  int       `json:"version"`
	Sessions []Session `json:"sessions"`
}

// sessionsKey is the name of the file of the sessions.
const sessionsKey = "sessions.json"

func openSessionList(file *storeFile) (*sessionList, error) {
	list := &sessionList{file: file}
	list.mu.Lock()
	defer list.mu.Unlock()
	if err := list.load(); err != nil {
		return nil, err
	}
	return list, nil
}

// load reads the file afresh (mu must be held).
func (l *sessionList) load() error {
	data, err := l.file.read()
	if err != nil {
		return err
	}
	return l.parse(data)
}

func (l *sessionList) parse(data []byte) error {
	if data == nil {
		l.sessions = nil
		return nil
	}
	var file sessionFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("%s: %w", l.file, err)
	}
	l.sessions = file.Sessions
	return nil
}

// refresh reads the file again if another process wrote it since (mu must be held).
func (l *sessionList) refresh() {
	if data, changed := l.file.changed(); changed && l.parse(data) != nil {
		l.file.forget() // the last good list stays, and the file is read again the next time
	}
}

// get returns the session of the ID.
func (l *sessionList) get(id string) (Session, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	for _, session := range l.sessions {
		if session.ID == id {
			return session, true
		}
	}
	return Session{}, false
}

// of returns the sessions of the account (its ID), the one begun last first.
func (l *sessionList) of(user string) []Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	var out []Session
	for _, session := range l.sessions {
		if session.User == user {
			out = append(out, session)
		}
	}
	slices.Reverse(out) // of two begun in the same second, the one added last
	slices.SortStableFunc(out, func(a, b Session) int { return b.Started.Compare(a.Started) })
	return out
}

// all returns every session.
func (l *sessionList) all() []Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refresh()
	return slices.Clone(l.sessions)
}

// add puts a session into the list.
func (l *sessionList) add(session Session) error {
	return l.mutate(func(sessions []Session) []Session {
		return append(slices.DeleteFunc(sessions, func(s Session) bool { return s.ID == session.ID }), session)
	})
}

// seen notes a request of the session at now from ip, if the last one it noted is a minute old or more.
func (l *sessionList) seen(session Session, now time.Time, ip string) error {
	if now.Sub(session.Seen) < seenStep {
		return nil
	}
	return l.mutate(func(sessions []Session) []Session {
		for i := range sessions {
			if sessions[i].ID == session.ID {
				sessions[i].Seen, sessions[i].SeenIP = now.Truncate(time.Second), ip
			}
		}
		return sessions
	})
}

// remove takes the sessions out of the list for which drop says so, and returns them. Where drop says so of none in
// the list as read last (read anew where another process wrote it since), it takes no lock and writes nothing: the
// sweep every minute (see Service.Run) costs a bucket no write while no session ends.
func (l *sessionList) remove(drop func(Session) bool) ([]Session, error) {
	l.mu.Lock()
	l.refresh()
	due := slices.ContainsFunc(l.sessions, drop)
	l.mu.Unlock()
	if !due {
		return nil, nil
	}
	var removed []Session
	err := l.mutate(func(sessions []Session) []Session {
		removed = nil
		return slices.DeleteFunc(sessions, func(s Session) bool {
			if drop(s) {
				removed = append(removed, s)
				return true
			}
			return false
		})
	})
	if err != nil {
		return nil, err
	}
	return removed, nil
}

// mutate reads the list afresh under its lock, changes it with fn and writes it whole.
func (l *sessionList) mutate(fn func([]Session) []Session) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	unlock, err := l.file.lock("the list of the sessions")
	if err != nil {
		return err
	}
	defer unlock()
	if err := l.load(); err != nil {
		return err
	}
	sessions := fn(slices.Clone(l.sessions))
	data, err := json.MarshalIndent(sessionFile{Version: 1, Sessions: sessions}, "", "  ")
	if err != nil {
		return err
	}
	if err := l.file.write(data); err != nil {
		return err
	}
	return l.load()
}
