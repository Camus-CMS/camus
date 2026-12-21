package task

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

func stores(t *testing.T) map[string]*Store {
	fs, err := resource.NewFS(filepath.Join(t.TempDir(), "tasks"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*Store{"mem": NewStore(resource.NewMem(nil)), "fs": NewStore(fs)}
}

func ptr(s string) *string { return &s }

func TestATaskIsCreatedChangedCommentedAndDeleted(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		created, err := store.Create(ctx, "anna", Change{
			Title:   ptr("  Picture for the concert page  "),
			Subject: ptr("/sites/demo/concert.yaml"),
			Role:    ptr("editor"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if created.Title != "Picture for the concert page" || created.State != StateOpen || created.Creator != "anna" ||
			created.Role != "editor" || len(created.Log) != 1 || created.Log[0].Kind != KindCreated {
			t.Fatalf("%s: a new task is open, with what it was given and one entry: %+v", name, created)
		}
		got, err := store.Get(ctx, created.ID)
		if err != nil || got.Title != created.Title || got.Subject != "/sites/demo/concert.yaml" {
			t.Fatalf("%s: the task comes back as it was stored: %+v %v", name, got, err)
		}
		// Ben takes it over: a person takes it from the role.
		got, err = store.Update(ctx, created.ID, "ben", Change{Assignee: ptr("ben"), State: ptr(StateDoing)})
		if err != nil || got.Assignee != "ben" || got.Role != "" || got.State != StateDoing {
			t.Fatalf("%s: taken over: %+v %v", name, got, err)
		}
		kinds := []string{}
		for _, e := range got.Log {
			kinds = append(kinds, e.Kind+"="+e.Text+"@"+e.User)
		}
		if strings.Join(kinds, " ") != "created=@anna state=doing@ben role=@ben assignee=ben@ben" {
			t.Errorf("%s: the log says who changed what: %v", name, kinds)
		}
		before := got.Updated
		if again, err := store.Update(ctx, created.ID, "ben", Change{Assignee: ptr("ben")}); err != nil ||
			len(again.Log) != len(got.Log) || !again.Updated.Equal(before) {
			t.Errorf("%s: a change that changes nothing is no change: %+v %v", name, again, err)
		}
		got, err = store.Comment(ctx, created.ID, "ben", "  The photo comes on Monday  ")
		if err != nil {
			t.Fatal(err)
		}
		last := got.Log[len(got.Log)-1]
		if last.ID == "" || last != (Entry{ID: last.ID, User: "ben", At: got.Updated, Kind: KindComment, Text: "The photo comes on Monday"}) {
			t.Fatalf("%s: a comment, with an id of its own: %+v %v", name, got.Log, err)
		}
		got, err = store.Update(ctx, created.ID, "ben", Change{Text: ptr("a long text"), State: ptr(StateDone)})
		if err != nil || got.Text != "a long text" || got.Log[len(got.Log)-2].Text != "" || got.Closed().IsZero() {
			t.Fatalf("%s: a change of the text keeps no copy of it in the log; done has a time: %+v %v", name, got, err)
		}
		if err := store.Delete(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: a deleted task is gone: %v", name, err)
		}
		if err := store.Delete(ctx, created.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: deleting it again: %v", name, err)
		}
	}
}

func TestWhatATaskMayHold(t *testing.T) {
	ctx := context.Background()
	store := NewStore(resource.NewMem(nil))
	for what, change := range map[string]Change{
		"no title":            {},
		"an empty title":      {Title: ptr("  ")},
		"a long title":        {Title: ptr(strings.Repeat("x", MaxTitle+1))},
		"a long text":         {Title: ptr("x"), Text: ptr(strings.Repeat("x", MaxText+1))},
		"an unknown state":    {Title: ptr("x"), State: ptr("waiting")},
		"no day":              {Title: ptr("x"), Due: ptr("tomorrow")},
		"no day of the year":  {Title: ptr("x"), Due: ptr("2026-02-30")},
		"a relative subject":  {Title: ptr("x"), Subject: ptr("sites/demo/a.yaml")},
		"a person and a role": {Title: ptr("x"), Assignee: ptr("anna"), Role: ptr("editor")},
		"spaces in a name":    {Title: ptr("x"), Assignee: ptr(" anna")},
	} {
		if _, err := store.Create(ctx, "anna", change); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", what, err)
		}
	}
	created, err := store.Create(ctx, "anna", Change{Title: ptr("x"), Due: ptr("2026-11-30")})
	if err != nil || created.Due != "2026-11-30" {
		t.Fatalf("a due date: %+v %v", created, err)
	}
	if _, err := store.Comment(ctx, created.ID, "anna", " "); !errors.Is(err, ErrInvalid) {
		t.Errorf("an empty comment: %v", err)
	}
	for _, id := range []string{"../x", "", "ABCDEF0123456789", created.ID + "0"} {
		if _, err := store.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q is no task: %v", id, err)
		}
		if _, err := store.Update(ctx, id, "anna", Change{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q cannot be changed: %v", id, err)
		}
	}
}

func TestATaskIsForAPersonOrForTheirRole(t *testing.T) {
	has := func(roles ...string) func(string) bool {
		return func(role string) bool {
			for _, r := range roles {
				if r == role {
					return true
				}
			}
			return false
		}
	}
	for what, tc := range map[string]struct {
		task Task
		want bool
	}{
		"assigned to anna":            {Task{Assignee: "anna", State: StateOpen}, true},
		"assigned to ben":             {Task{Assignee: "ben", State: StateOpen}, false},
		"for her role":                {Task{Role: "editor", State: StateDoing}, true},
		"for another role":            {Task{Role: "publisher", State: StateOpen}, false},
		"for nobody in particular":    {Task{State: StateOpen}, false},
		"done":                        {Task{Assignee: "anna", State: StateDone}, false},
		"created by anna, for nobody": {Task{Creator: "anna", State: StateOpen}, false},
	} {
		if got := tc.task.IsMine("anna", has("editor")); got != tc.want {
			t.Errorf("%s: %v", what, got)
		}
	}
}

func TestTasksMoveWithWhatTheyAreAbout(t *testing.T) {
	ctx := context.Background()
	store := NewStore(resource.NewMem(nil))
	subjects := []string{
		"/sites/demo/news",
		"/sites/demo/news/a.yaml",
		"/sites/demo/news/2026/b.yaml",
		"/sites/demo/newsletter.yaml",
		"/sites/demo/about.yaml",
		"",
	}
	ids := map[string]string{}
	for _, subject := range subjects {
		created, err := store.Create(ctx, "anna", Change{Title: ptr("x"), Subject: ptr(subject)})
		if err != nil {
			t.Fatal(err)
		}
		ids[created.ID] = subject
	}
	n, err := store.MoveSubjects(ctx, "ben", "/sites/demo/news", "/sites/demo/aktuelles")
	if err != nil || n != 3 {
		t.Fatalf("the folder and what is in it: %d %v", n, err)
	}
	if n, err := store.MoveSubjects(ctx, "ben", "/sites/demo/about.yaml", "/sites/demo/ueber-uns.yaml"); err != nil || n != 1 {
		t.Fatalf("a page: %d %v", n, err)
	}
	want := map[string]string{
		"/sites/demo/news":             "/sites/demo/aktuelles",
		"/sites/demo/news/a.yaml":      "/sites/demo/aktuelles/a.yaml",
		"/sites/demo/news/2026/b.yaml": "/sites/demo/aktuelles/2026/b.yaml",
		"/sites/demo/newsletter.yaml":  "/sites/demo/newsletter.yaml", // only begins like the folder
		"/sites/demo/about.yaml":       "/sites/demo/ueber-uns.yaml",
		"":                             "",
	}
	for id, subject := range ids {
		got, err := store.Get(ctx, id)
		if err != nil || got.Subject != want[subject] {
			t.Errorf("%q: now %q %v", subject, got.Subject, err)
			continue
		}
		if moved := got.Subject != subject; moved != (got.Log[len(got.Log)-1].Kind == "subject") {
			t.Errorf("%q: a move is in the log: %+v", subject, got.Log)
		}
	}
}

func TestTheLogKeepsTheCreationAndTheNewestEntries(t *testing.T) {
	ctx := context.Background()
	store := NewStore(resource.NewMem(nil))
	clock := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	store.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	created, err := store.Create(ctx, "anna", Change{Title: ptr("x")})
	if err != nil {
		t.Fatal(err)
	}
	var got *Task
	for i := 0; i < MaxEntries+10; i++ {
		if got, err = store.Comment(ctx, created.ID, "anna", "c"); err != nil {
			t.Fatal(err)
		}
	}
	if len(got.Log) != MaxEntries || got.Log[0].Kind != KindCreated || !got.Log[len(got.Log)-1].At.Equal(clock) {
		t.Errorf("%d entries, first %+v", len(got.Log), got.Log[0])
	}
	list, err := store.List(ctx, nil)
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Errorf("list: %v %v", list, err)
	}
}

func TestATaskMadeOfAHintIsDoneByItselfUnlessSomebodyTookItOver(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if _, err := store.Create(ctx, "anna", Change{Title: ptr("Beschreiben"), Hint: ptr("undescribed")}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: a hint is about something: %v", name, err)
		}
		if _, err := store.Create(ctx, "anna", Change{Title: ptr("x"), Subject: ptr("/sites/demo/a.jpg"), Hint: ptr(" undescribed")}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: no spaces around the name of a hint: %v", name, err)
		}
		made := func(subject, hint string) *Task {
			created, err := store.Create(ctx, "anna", Change{Title: ptr("Beschreiben"), Subject: ptr(subject), Hint: ptr(hint)})
			if err != nil {
				t.Fatal(err)
			}
			return created
		}
		first := made("/sites/demo/a.jpg", "undescribed")
		if first.Hint != "undescribed" || len(first.Log) != 1 {
			t.Fatalf("%s: the task names its hint, the log only its creation: %+v", name, first)
		}
		if _, err := store.Update(ctx, first.ID, "anna", Change{Hint: ptr("rights")}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: the hint is set when the task is created: %v", name, err)
		}
		resolved, err := store.Resolve(ctx, first.ID)
		if err != nil || resolved.State != StateDone || resolved.Log[len(resolved.Log)-1].Kind != KindResolved ||
			resolved.Log[len(resolved.Log)-1].User != "" || resolved.Closed().IsZero() {
			t.Fatalf("%s: done by itself, as the log says: %+v %v", name, resolved, err)
		}
		again, _ := store.Resolve(ctx, first.ID)
		if len(again.Log) != len(resolved.Log) {
			t.Fatalf("%s: done once: %+v", name, again.Log)
		}
		// Opened again by somebody, it is a task of its own: done only by hand.
		reopened, err := store.Update(ctx, first.ID, "ben", Change{State: ptr(StateOpen)})
		if err != nil || reopened.Hint != "" || reopened.State != StateOpen {
			t.Fatalf("%s: opened again: %+v %v", name, reopened, err)
		}
		if still, _ := store.Resolve(ctx, first.ID); still.State != StateOpen {
			t.Fatalf("%s: no longer done by itself: %+v", name, still)
		}
		// Another subject: the same.
		second := made("/sites/demo/b.jpg", "undescribed")
		moved, err := store.Update(ctx, second.ID, "ben", Change{Subject: ptr("/sites/demo/c.jpg")})
		if err != nil || moved.Hint != "" {
			t.Fatalf("%s: another subject: %+v %v", name, moved, err)
		}
		// A move of what it is about takes the hint along.
		third := made("/sites/demo/media/d.jpg", "undescribed")
		if _, err := store.MoveSubjects(ctx, "ben", "/sites/demo/media", "/sites/demo/bilder"); err != nil {
			t.Fatal(err)
		}
		if got, _ := store.Get(ctx, third.ID); got.Subject != "/sites/demo/bilder/d.jpg" || got.Hint != "undescribed" {
			t.Fatalf("%s: moved with its hint: %+v", name, got)
		}
	}
}

func TestHintsFoundNotNeededAreKeptAndMoveAlong(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if list, err := store.Dismissed(ctx); err != nil || len(list) != 0 {
			t.Fatalf("%s: none to begin with: %v %v", name, list, err)
		}
		if _, err := store.Dismiss(ctx, "anna", "imprint.yaml", "untranslated:en"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: a resource path: %v", name, err)
		}
		first, err := store.Dismiss(ctx, "anna", "/sites/demo/imprint.yaml", "untranslated:en")
		if err != nil || first.User != "anna" || first.At.IsZero() {
			t.Fatalf("%s: dismissed: %+v %v", name, first, err)
		}
		if again, _ := store.Dismiss(ctx, "ben", "/sites/demo/imprint.yaml", "untranslated:en"); again.User != "anna" {
			t.Fatalf("%s: once: %+v", name, again)
		}
		if _, err := store.Dismiss(ctx, "ben", "/sites/demo/internal/a.yaml", "untranslated:en"); err != nil {
			t.Fatal(err)
		}
		if _, err := store.MoveSubjects(ctx, "ben", "/sites/demo/internal", "/sites/demo/members"); err != nil {
			t.Fatal(err)
		}
		list, _ := store.Dismissed(ctx)
		if len(list) != 2 || list[1].Subject != "/sites/demo/members/a.yaml" {
			t.Fatalf("%s: moved along: %+v", name, list)
		}
		if tasks, _ := store.List(ctx, nil); len(tasks) != 0 {
			t.Fatalf("%s: they are no tasks: %+v", name, tasks)
		}
		if err := store.Restore(ctx, "/sites/demo/imprint.yaml", "untranslated:en"); err != nil {
			t.Fatal(err)
		}
		if err := store.Restore(ctx, "/sites/demo/imprint.yaml", "untranslated:en"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: restored once: %v", name, err)
		}
		if err := store.Restore(ctx, "/sites/demo/members/a.yaml", "untranslated:en"); err != nil {
			t.Fatal(err)
		}
		if list, _ := store.Dismissed(ctx); len(list) != 0 {
			t.Fatalf("%s: none left: %+v", name, list)
		}
	}
}

func TestACommentIsChangedByWhoWroteItAndDeletedByThemOrAnAdministrator(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		created, err := store.Create(ctx, "anna", Change{Title: ptr("Picture for the concert page")})
		if err != nil {
			t.Fatal(err)
		}
		for _, words := range []string{"The photo comes on Monday", "Thanks", "On Tuesday, it seems"} {
			if _, err := store.Comment(ctx, created.ID, "ben", words); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := store.Get(ctx, created.ID)
		first, second, third := got.Log[1], got.Log[2], got.Log[3]
		if first.ID == second.ID || second.ID == third.ID {
			t.Fatalf("%s: every comment has an id of its own: %+v", name, got.Log)
		}

		// ben changes his comment; anna may not
		if _, err := store.EditComment(ctx, created.ID, first.ID, "anna", "Monday"); !errors.Is(err, ErrNotYours) {
			t.Errorf("%s: anna changes ben's comment: %v", name, err)
		}
		got, err = store.EditComment(ctx, created.ID, first.ID, "ben", "  The photo comes on Wednesday ")
		if err != nil || got.Log[1].Text != "The photo comes on Wednesday" || !got.Log[1].Edited.Equal(got.Updated) ||
			!got.Log[1].At.Equal(first.At) || len(got.Log) != 4 {
			t.Errorf("%s: changed in its place, with the time of the change: %+v %v", name, got.Log, err)
		}
		if _, err := store.EditComment(ctx, created.ID, first.ID, "ben", " "); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: a comment changed to nothing: %v", name, err)
		}

		// anna may not delete it; ben, and an administrator, may
		if _, err := store.DeleteComment(ctx, created.ID, second.ID, "anna", false); !errors.Is(err, ErrNotYours) {
			t.Errorf("%s: anna deletes ben's comment: %v", name, err)
		}
		got, err = store.DeleteComment(ctx, created.ID, second.ID, "ben", false)
		if err != nil || !got.Log[2].Deleted || got.Log[2].Text != "" || got.Log[2].ID != second.ID || len(got.Log) != 4 {
			t.Errorf("%s: deleted, its entry stays without its text: %+v %v", name, got.Log, err)
		}
		if _, err := store.DeleteComment(ctx, created.ID, third.ID, "anna", true); err != nil {
			t.Errorf("%s: an administrator deletes any comment: %v", name, err)
		}

		// what is no comment, or deleted, cannot be changed
		for _, id := range []string{second.ID, "", "nothing"} {
			if _, err := store.EditComment(ctx, created.ID, id, "ben", "Hello"); !errors.Is(err, ErrNoComment) {
				t.Errorf("%s: changing the comment %q: %v", name, id, err)
			}
			if _, err := store.DeleteComment(ctx, created.ID, id, "ben", true); !errors.Is(err, ErrNoComment) {
				t.Errorf("%s: deleting the comment %q: %v", name, id, err)
			}
		}
		if _, err := store.EditComment(ctx, "0123456789abcdef", first.ID, "ben", "Hello"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: a comment of no task: %v", name, err)
		}
	}
}
