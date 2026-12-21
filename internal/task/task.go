// Package task keeps the tasks of the editorial team: what somebody is to do, about a page, a media file, a folder or a
// whole site, or about nothing in particular ("have the imprint checked"). A task has a title and a text, a state
// (open, in progress, done), maybe a due date, and somebody it is for: a person, or anybody with a role. Its log
// records who wrote which comment and who changed what, the newest last.
//
// The tasks live in a store of their own (configured like a mount, but not mounted into the virtual file system), one
// JSON file each: they are work on the content, not content, so they are never published and no release holds them.
// What a task is about is a resource path; this package only keeps it, the API checks it and keeps it up to date when
// a page, a folder or a site moves (see MoveSubjects).
//
// A task can be made of a hint (what Camus finds lacking, such as an image without a description; the API works the
// hints out, see admin/hints_api.go): it names the hint (Hint), and is done by itself once the hint no longer holds
// (Resolve). The hints that the editors find not needed are kept here as well (Dismiss), since they are work on the
// content too, not content.
//
// A comment on a field of a page, or on a passage of its text, is a task with an anchor (see anchor.go): the editor
// shows it at that place, and it is resolved when it is done. The anchor can be moved to another place in the page.
//
// Every comment in the log has an id of its own, by which who wrote it changes it, and who wrote it or an administrator
// deletes it: a deleted comment keeps its place in the log without its text, so that the replies after it still read in
// their order.
package task

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/resource"
)

// The states of a task.
const (
	StateOpen  = "open"
	StateDoing = "doing" // somebody works on it
	StateDone  = "done"
)

// States are the states of a task, in the order they usually follow each other.
var States = []string{StateOpen, StateDoing, StateDone}

// The kinds of entries in the log of a task besides a change of one of its fields (which carries the field's name).
const (
	KindComment = "comment"
	KindCreated = "created"
	// KindResolved: Camus marked the task done, since the hint it was made of no longer holds (see Resolve).
	KindResolved = "resolved"
	// KindAnchor: the comment was moved to another place in its page; the entry's text is the label of its field.
	KindAnchor = "anchor"
)

// Limits of what a task holds, so that a store of tasks stays small.
const (
	MaxTitle   = 200   // characters
	MaxText    = 20000 // characters, also of a comment
	MaxEntries = 500   // entries in the log: the oldest go first (the first one, the creation, stays)
	MaxHint    = 1000  // characters of the name of a hint
)

var (
	// ErrNotFound means there is no task of that id.
	ErrNotFound = errors.New("task not found")
	// ErrInvalid means a task, a change or a comment has a value that is not allowed (the error says which).
	ErrInvalid = errors.New("invalid task")
	// ErrNoComment means the task has no comment of that id (or it is deleted).
	ErrNoComment = errors.New("comment not found")
	// ErrNotYours means somebody tried to change or delete a comment that another person wrote (the error says who
	// may).
	ErrNotYours = errors.New("the comment is somebody else's")
)

// Task is one task.
type Task struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Subject is the resource path of what the task is about (a page, a file, a folder, the root of a site or of the
	// library); "" when it is about nothing in particular.
	Subject string `json:"subject"`
	// Anchor is the place in the page (the subject) that the task is on, for a comment on a field or a passage of its
	// text; nil for a task about the whole of its subject. It is set when the task is created, and dropped when
	// somebody gives the task another subject (a move of the page takes it along).
	Anchor *Anchor `json:"anchor,omitempty"`
	State  string  `json:"state"`
	// Assignee is the person the task is for (a user name), Role the role whose people it is for; at most one of them.
	// Neither: nobody in particular.
	Assignee string `json:"assignee"`
	Role     string `json:"role"`
	// Due is the day it is to be done by (YYYY-MM-DD); "" for none.
	Due string `json:"due"`
	// Hint names the hint about the subject the task was made of ("undescribed", "untranslated:en"; see
	// admin/hints_api.go); "" for a task of its own. It is set when the task is created, and dropped when somebody
	// gives the task another subject or opens it again after it was done.
	Hint    string    `json:"hint,omitempty"`
	Creator string    `json:"creator"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Log     []Entry   `json:"log"`
}

// Entry is a line of the log of a task: a comment, or a change of one of its fields.
type Entry struct {
	// ID tells a comment from the others (see EditComment, DeleteComment); "" for the other entries.
	ID   string    `json:"id,omitempty"`
	User string    `json:"user"`
	At   time.Time `json:"at"`
	// Kind is KindComment, KindCreated, KindResolved or the name of the field that changed: "title", "text", "subject",
	// "state", "assignee", "role", "due" or "anchor" (KindAnchor).
	Kind string `json:"kind"`
	// Text is the comment, or the new value of the field ("" where it was removed). A change of the text keeps no copy
	// of it.
	Text string `json:"text,omitempty"`
	// Edited is when a comment was changed last, or deleted; zero while it is as it was written.
	Edited time.Time `json:"edited,omitzero"`
	// Deleted: the comment is deleted. Its text is gone; the entry stays, so that the replies after it read in order.
	Deleted bool `json:"deleted,omitempty"`
}

// Change sets fields of a task: what is nil stays as it is ("" removes a value). Setting an assignee takes the task
// from a role and the other way round. Hint is for creating a task only; Anchor puts the task on a place in its page,
// when it is created or later (a comment moved to other words).
type Change struct {
	Title    *string `json:"title"`
	Text     *string `json:"text"`
	Subject  *string `json:"subject"`
	State    *string `json:"state"`
	Assignee *string `json:"assignee"`
	Role     *string `json:"role"`
	Due      *string `json:"due"`
	Hint     *string `json:"hint"`
	Anchor   *Anchor `json:"anchor"`
}

// IsMine says whether the task is for the user: assigned to them, or to a role they have (has tells), while it is not
// done.
func (t *Task) IsMine(user string, has func(role string) bool) bool {
	if t.State == StateDone {
		return false
	}
	if t.Assignee != "" {
		return t.Assignee == user
	}
	return t.Role != "" && has(t.Role)
}

// Closed is when the task was done last ("zero" while it is not done).
func (t *Task) Closed() time.Time {
	if t.State != StateDone {
		return time.Time{}
	}
	for i := len(t.Log) - 1; i >= 0; i-- {
		if t.Log[i].Kind == "state" || t.Log[i].Kind == KindResolved {
			return t.Log[i].At
		}
	}
	return t.Updated
}

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// validate checks the values a change sets.
func (c Change) validate() error {
	if c.Title != nil {
		title := strings.TrimSpace(*c.Title)
		if title == "" {
			return fmt.Errorf("%w: a task needs a title", ErrInvalid)
		}
		if utf8.RuneCountInString(title) > MaxTitle {
			return fmt.Errorf("%w: the title is longer than %d characters", ErrInvalid, MaxTitle)
		}
	}
	if c.Text != nil && utf8.RuneCountInString(*c.Text) > MaxText {
		return fmt.Errorf("%w: the text is longer than %d characters", ErrInvalid, MaxText)
	}
	if c.State != nil && !oneOf(*c.State, States...) {
		return fmt.Errorf("%w: the state is %s, not %q", ErrInvalid, strings.Join(States, ", "), *c.State)
	}
	if c.Due != nil && *c.Due != "" {
		if _, err := time.Parse(time.DateOnly, *c.Due); err != nil || !datePattern.MatchString(*c.Due) {
			return fmt.Errorf("%w: the due date is a day like 2026-11-30, not %q", ErrInvalid, *c.Due)
		}
	}
	if c.Subject != nil && *c.Subject != "" && !strings.HasPrefix(*c.Subject, "/") {
		return fmt.Errorf("%w: the subject is a resource path, not %q", ErrInvalid, *c.Subject)
	}
	if c.Assignee != nil && c.Role != nil && *c.Assignee != "" && *c.Role != "" {
		return fmt.Errorf("%w: a task is for a person or for a role, not both", ErrInvalid)
	}
	for _, name := range []*string{c.Assignee, c.Role} {
		if name != nil && (strings.TrimSpace(*name) != *name || utf8.RuneCountInString(*name) > MaxTitle) {
			return fmt.Errorf("%w: %q is no name", ErrInvalid, *name)
		}
	}
	if c.Hint != nil {
		if err := checkHint(*c.Hint); err != nil {
			return err
		}
	}
	if c.Anchor != nil {
		return c.Anchor.validate()
	}
	return nil
}

// checkHint makes sure that hint can name a hint: not empty, without spaces around it, and not too long.
func checkHint(hint string) error {
	if hint == "" || strings.TrimSpace(hint) != hint || utf8.RuneCountInString(hint) > MaxHint {
		return fmt.Errorf("%w: %q names no hint", ErrInvalid, hint)
	}
	return nil
}

func oneOf(value string, allowed ...string) bool {
	for _, a := range allowed {
		if value == a {
			return true
		}
	}
	return false
}

// apply makes the change to the task and logs what it changed, as done by user at the time now. It says whether
// anything changed.
func (t *Task) apply(change Change, user string, now time.Time) bool {
	changed := false
	set := func(kind string, field *string, value *string, logged bool) {
		if value == nil || *field == *value {
			return
		}
		*field = *value
		entry := Entry{User: user, At: now, Kind: kind}
		if logged {
			entry.Text = *value
		}
		t.Log = append(t.Log, entry)
		changed = true
	}
	if change.Title != nil {
		title := strings.TrimSpace(*change.Title)
		set("title", &t.Title, &title, true)
	}
	set("text", &t.Text, change.Text, false)
	set("subject", &t.Subject, change.Subject, true)
	set("state", &t.State, change.State, true)
	// a person takes the task from a role, a role from a person
	if change.Assignee != nil && *change.Assignee != "" && t.Role != "" {
		set("role", &t.Role, new(string), true)
	}
	if change.Role != nil && *change.Role != "" && t.Assignee != "" {
		set("assignee", &t.Assignee, new(string), true)
	}
	set("assignee", &t.Assignee, change.Assignee, true)
	set("role", &t.Role, change.Role, true)
	set("due", &t.Due, change.Due, true)
	return changed
}

// trim drops the oldest entries of the log but the first beyond MaxEntries.
func (t *Task) trim() {
	if len(t.Log) > MaxEntries {
		t.Log = append(t.Log[:1:1], t.Log[len(t.Log)-MaxEntries+1:]...)
	}
}

// Store keeps the tasks, one JSON file each at the top of its storage (a directory, memory or a table: the drivers of
// the mounts).
type Store struct {
	rw  resource.ReadWriter
	mu  sync.Mutex
	now func() time.Time
}

// NewStore keeps the tasks in rw.
func NewStore(rw resource.ReadWriter) *Store {
	return &Store{rw: rw, now: func() time.Time { return time.Now().UTC() }}
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// file names the file of a task.
func file(id string) string { return "/" + id + ".json" }

// Create makes a new task of user with the values of change: a title is needed, which a comment on a place in a page
// may take from its text (see TitleOf); it is open unless change says otherwise.
func (s *Store) Create(ctx context.Context, user string, change Change) (*Task, error) {
	if change.Title == nil && change.Anchor != nil {
		if change.Text == nil || strings.TrimSpace(*change.Text) == "" {
			return nil, fmt.Errorf("%w: a comment needs its text", ErrInvalid)
		}
		title := TitleOf(*change.Text)
		change.Title = &title
	}
	if change.Title == nil {
		return nil, fmt.Errorf("%w: a task needs a title", ErrInvalid)
	}
	if err := change.validate(); err != nil {
		return nil, err
	}
	if change.Hint != nil && (change.Subject == nil || *change.Subject == "") {
		return nil, fmt.Errorf("%w: a task made of a hint is about what the hint is about", ErrInvalid)
	}
	if change.Anchor != nil && (change.Subject == nil || *change.Subject == "") {
		return nil, fmt.Errorf("%w: a task on a place in a page is about that page", ErrInvalid)
	}
	now := s.now()
	task := &Task{
		ID:      newID(8),
		State:   StateOpen,
		Creator: user,
		Created: now,
		Updated: now,
	}
	task.apply(change, user, now)
	if change.Hint != nil {
		task.Hint = *change.Hint
	}
	if change.Anchor != nil {
		anchor := *change.Anchor
		task.Anchor = &anchor
	}
	task.Log = []Entry{{User: user, At: now, Kind: KindCreated}} // the values it starts with are no changes
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(ctx, task); err != nil {
		return nil, err
	}
	return task, nil
}

// Get returns the task of that id (ErrNotFound when there is none).
func (s *Store) Get(ctx context.Context, id string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(ctx, id)
}

// Update changes a task as user and returns it as it is now. A change that changes nothing leaves it as it was. A task
// made of a hint becomes one of its own when it gets another subject, or is opened again after it was done: what it is
// about now is somebody's decision, no longer the hint's. A task on a place in a page is about the whole of what it
// gets as another subject, unless the change puts it on a place there too. The title a comment took from its text
// follows a change of the text.
func (s *Store) Update(ctx context.Context, id, user string, change Change) (*Task, error) {
	if err := change.validate(); err != nil {
		return nil, err
	}
	if change.Hint != nil {
		return nil, fmt.Errorf("%w: a task is made of a hint when it is created", ErrInvalid)
	}
	var failed error
	updated, err := s.modify(ctx, id, func(current *Task, now time.Time) bool {
		reopened := change.State != nil && *change.State != StateDone && current.State == StateDone
		subject := current.Subject
		// the title a comment took from its text follows the text, unless it has a title of its own
		titled := current.Title != TitleOf(current.Text)
		if current.Anchor != nil && change.Text != nil && change.Title == nil && !titled {
			if title := TitleOf(*change.Text); title != "" {
				change.Title = &title
			}
		}
		changed := current.apply(change, user, now)
		if reopened || current.Subject != subject {
			current.Hint = ""
		}
		if current.Subject != subject {
			current.Anchor = nil
		}
		if change.Anchor != nil {
			if current.Subject == "" {
				failed = fmt.Errorf("%w: a task on a place in a page is about that page", ErrInvalid)
				return false
			}
			if current.Anchor == nil || *current.Anchor != *change.Anchor {
				anchor := *change.Anchor
				current.Anchor = &anchor
				current.Log = append(current.Log, Entry{User: user, At: now, Kind: KindAnchor, Text: anchor.Label})
				changed = true
			}
		}
		return changed
	})
	if failed != nil {
		return nil, failed
	}
	return updated, err
}

// Resolve marks a task made of a hint done, since the hint no longer holds; the log says that Camus did it. A task that
// is done already, or made of no hint, stays as it is.
func (s *Store) Resolve(ctx context.Context, id string) (*Task, error) {
	return s.modify(ctx, id, func(t *Task, now time.Time) bool {
		if t.Hint == "" || t.State == StateDone {
			return false
		}
		t.State = StateDone
		t.Log = append(t.Log, Entry{At: now, Kind: KindResolved})
		return true
	})
}

// Comment adds a comment of user to a task and returns the task.
func (s *Store) Comment(ctx context.Context, id, user, text string) (*Task, error) {
	text, err := commentText(text)
	if err != nil {
		return nil, err
	}
	return s.modify(ctx, id, func(t *Task, now time.Time) bool {
		t.Log = append(t.Log, Entry{ID: newID(6), User: user, At: now, Kind: KindComment, Text: text})
		return true
	})
}

// EditComment gives the comment of a task (commentID) a new text and returns the task. Only who wrote it may
// (ErrNotYours).
func (s *Store) EditComment(ctx context.Context, id, commentID, user, text string) (*Task, error) {
	text, err := commentText(text)
	if err != nil {
		return nil, err
	}
	return s.modifyComment(ctx, id, commentID, func(entry *Entry, now time.Time) (bool, error) {
		if entry.User != user {
			return false, fmt.Errorf("%w: only who wrote a comment may change it", ErrNotYours)
		}
		if entry.Text == text {
			return false, nil
		}
		entry.Text, entry.Edited = text, now
		return true, nil
	})
}

// DeleteComment deletes the comment of a task (commentID) and returns the task: its text goes, its entry stays, marked
// deleted. Who wrote it may, and anybody where anybody says so (an administrator); else ErrNotYours.
func (s *Store) DeleteComment(ctx context.Context, id, commentID, user string, anybody bool) (*Task, error) {
	return s.modifyComment(ctx, id, commentID, func(entry *Entry, now time.Time) (bool, error) {
		if entry.User != user && !anybody {
			return false, fmt.Errorf("%w: only who wrote a comment, or an administrator, may delete it", ErrNotYours)
		}
		entry.Text, entry.Edited, entry.Deleted = "", now, true
		return true, nil
	})
}

// modifyComment lets fn change the comment of a task (commentID) that is not deleted (ErrNoComment where there is
// none), and writes the task when fn says it changed.
func (s *Store) modifyComment(ctx context.Context, id, commentID string,
	fn func(*Entry, time.Time) (bool, error),
) (*Task, error) {
	var failed error
	modified, err := s.modify(ctx, id, func(t *Task, now time.Time) bool {
		for i := range t.Log {
			entry := &t.Log[i]
			if commentID != "" && entry.ID == commentID && entry.Kind == KindComment && !entry.Deleted {
				var changed bool
				changed, failed = fn(entry, now)
				return changed
			}
		}
		failed = fmt.Errorf("%w: %q", ErrNoComment, commentID)
		return false
	})
	if failed != nil {
		return nil, failed
	}
	return modified, err
}

// commentText is the text of a comment without the spaces around it; an error where it is empty or too long.
func commentText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("%w: the comment is empty", ErrInvalid)
	}
	if utf8.RuneCountInString(text) > MaxText {
		return "", fmt.Errorf("%w: the comment is longer than %d characters", ErrInvalid, MaxText)
	}
	return text, nil
}

// newID is a new id of so many random bytes, as hexadecimal digits.
func newID(size int) string {
	random := make([]byte, size)
	_, _ = rand.Read(random) // never fails: it crashes the program where the system has no randomness to give
	return hex.EncodeToString(random)
}

// modify reads a task, lets fn change it and writes it when fn says it changed.
func (s *Store) modify(ctx context.Context, id string, fn func(*Task, time.Time) bool) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.read(ctx, id)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !fn(task, now) {
		return task, nil
	}
	task.Updated = now
	task.trim()
	if err := s.write(ctx, task); err != nil {
		return nil, err
	}
	return task, nil
}

// Delete removes a task (ErrNotFound when there is none).
func (s *Store) Delete(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.rw.Delete(ctx, file(id))
	if errors.Is(err, resource.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// List returns the tasks that match (every task for nil), the newest first.
func (s *Store) List(ctx context.Context, match func(*Task) bool) ([]*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Task
	err := s.each(ctx, func(t *Task) error {
		if match == nil || match(t) {
			out = append(out, t)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, err
}

// MoveSubjects gives the tasks about from, or about something below it, the same subject at to (a page, a folder or a
// site moved there), logged as a change by user; the hints found not needed go along. It says how many tasks it moved.
func (s *Store) MoveSubjects(ctx context.Context, user, from, to string) (int, error) {
	if from == "" || from == to {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.moveDismissals(ctx, from, to); err != nil {
		return 0, err
	}
	moved := 0
	err := s.each(ctx, func(task *Task) error {
		target, ok := movedTo(task.Subject, from, to)
		if !ok {
			return nil
		}
		now := s.now()
		task.apply(Change{Subject: &target}, user, now)
		task.Updated = now
		task.trim()
		if err := s.write(ctx, task); err != nil {
			return err
		}
		moved++
		return nil
	})
	return moved, err
}

// each calls fn with every task in the store; what is not a task is left out. The caller holds mu.
func (s *Store) each(ctx context.Context, fn func(*Task) error) error {
	entries, err := s.rw.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name, ".json")
		if entry.IsDir || !ok || !idPattern.MatchString(id) {
			continue
		}
		task, err := s.read(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := fn(task); err != nil {
			return err
		}
	}
	return nil
}

// write stores a task as it is. The caller holds mu.
func (s *Store) write(ctx context.Context, t *Task) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, file(t.ID), b)
}

// read returns the task of an id: ErrNotFound when there is none, or what is stored under its name is no task. The
// caller holds mu.
func (s *Store) read(ctx context.Context, id string) (*Task, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	loaded, err := s.rw.Get(ctx, file(id))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var task Task
	if json.Unmarshal(loaded.Data, &task) != nil || task.ID != id {
		return nil, ErrNotFound
	}
	if task.Log == nil {
		task.Log = []Entry{}
	}
	return &task, nil
}
