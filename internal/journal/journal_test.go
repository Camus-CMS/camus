package journal_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/resource"
)

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// record adds changes of /a.yaml: each step is the user and the content after it, from the content before.
func record(t *testing.T, j *journal.Journal, from string, steps ...[2]string) {
	t.Helper()
	before := from
	for _, step := range steps {
		entry := journal.Entry{At: time.Now().UTC(), User: step[0], Before: before, After: step[1]}
		if err := j.Append(context.Background(), "/a.yaml", entry); err != nil {
			t.Fatal(err)
		}
		before = step[1]
	}
}

func authors(t *testing.T, j *journal.Journal, before, after string) ([]string, bool) {
	t.Helper()
	users, complete, err := j.Authors(context.Background(), "/a.yaml", before, after, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return users, complete
}

func TestAuthorsFollowTheChainOfHashes(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"anna", "v1"}, [2]string{"bert", "v2"}, [2]string{"anna", "v3"})
	if users, complete := authors(t, j, "base", "v3"); !complete || !reflect.DeepEqual(users, []string{"anna", "bert"}) {
		t.Fatalf("every writer since the base: %v %v", users, complete)
	}
	if users, complete := authors(t, j, "v2", "v3"); !complete || !reflect.DeepEqual(users, []string{"anna"}) {
		t.Fatalf("only since v2 (what is live already does not count): %v %v", users, complete)
	}
	if users, complete := authors(t, j, "", "v3"); complete || !reflect.DeepEqual(users, []string{"anna", "bert"}) {
		t.Fatalf("a base older than the journal: the authors that are known, not complete: %v %v", users, complete)
	}
}

func TestAChangeThatWasUndoneDoesNotCount(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"bert", "v1"}, [2]string{"bert", "base"}, [2]string{"anna", "v2"})
	if users, complete := authors(t, j, "base", "v2"); !complete || !reflect.DeepEqual(users, []string{"anna"}) {
		t.Fatalf("bert took his change back: %v %v", users, complete)
	}
}

func TestAChangeFromOutsideBreaksTheChain(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"anna", "v1"})
	record(t, j, "v1-changed-on-disk", [2]string{"bert", "v2"})
	if users, complete := authors(t, j, "base", "v2"); complete || !reflect.DeepEqual(users, []string{"bert"}) {
		t.Fatalf("between v1 and bert's change somebody wrote outside of Camus: %v %v", users, complete)
	}
	if users, complete := authors(t, j, "base", "never-written"); complete || len(users) != 0 {
		t.Fatalf("content nobody wrote in Camus: %v %v", users, complete)
	}
}

func TestAWriteWithoutAUserIsNotComplete(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"", "v1"}, [2]string{"anna", "v2"})
	if users, complete := authors(t, j, "base", "v2"); complete || !reflect.DeepEqual(users, []string{"anna"}) {
		t.Fatalf("one change has no user: %v %v", users, complete)
	}
}

func TestAMergeNamesThoseWhoseWorkItBringsIn(t *testing.T) {
	ctx := context.Background()
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"anna", "v1"})
	merged := journal.Entry{At: time.Now().UTC(), User: "bert", Before: "v1", After: "m", With: []string{"carl", "dora"}}
	if err := j.Append(ctx, "/a.yaml", merged); err != nil {
		t.Fatal(err)
	}
	if users, complete := authors(t, j, "base", "m"); !complete || !reflect.DeepEqual(users, []string{"anna", "bert", "carl", "dora"}) {
		t.Fatalf("authors of the merge: %v %v", users, complete)
	}
	unknown := journal.Entry{At: time.Now().UTC(), User: "bert", Before: "m", After: "n", With: []string{"carl", ""}}
	if err := j.Append(ctx, "/a.yaml", unknown); err != nil {
		t.Fatal(err)
	}
	if users, complete := authors(t, j, "m", "n"); complete || !reflect.DeepEqual(users, []string{"bert", "carl"}) {
		t.Fatalf("work brought in whose authors are not all known: %v %v", users, complete)
	}
}

func TestLaterChangesDoNotCount(t *testing.T) {
	ctx := context.Background()
	j := journal.New(resource.NewMem(nil))
	record(t, j, "base", [2]string{"anna", "v1"})
	until := time.Now()
	time.Sleep(2 * time.Millisecond)
	record(t, j, "v1", [2]string{"bert", "v2"}, [2]string{"carl", "v1"})
	users, complete, err := j.Authors(ctx, "/a.yaml", "base", "v1", until)
	if err != nil || !complete || !reflect.DeepEqual(users, []string{"anna"}) {
		t.Fatalf("bert and carl changed it after the release was made: %v %v %v", users, complete, err)
	}
}

func TestTheJournalKeepsTheNewestEntries(t *testing.T) {
	ctx := context.Background()
	j := journal.New(resource.NewMem(nil))
	before := "v0"
	for i := 1; i <= 1005; i++ {
		after := "v" + string(rune('a'+i%26)) + time.Duration(i).String()
		entry := journal.Entry{At: time.Now(), User: "anna", Before: before, After: after}
		if err := j.Append(ctx, "/a.yaml", entry); err != nil {
			t.Fatal(err)
		}
		before = after
	}
	entries, err := j.Entries(ctx, "/a.yaml")
	if err != nil || len(entries) != 1000 || entries[len(entries)-1].After != before {
		t.Fatalf("the newest 1000: %d %v", len(entries), err)
	}
}

// newWriter is a working tree in memory whose changes go into j.
func newWriter(t *testing.T, j *journal.Journal, files map[string][]byte) *journal.Writer {
	t.Helper()
	vfs := resource.NewVFS()
	if err := vfs.Mount("/", resource.NewMem(files)); err != nil {
		t.Fatal(err)
	}
	return &journal.Writer{
		RW:      vfs,
		Journal: j,
		Hash: func(ctx context.Context, src resource.Driver, p string) (string, error) {
			loaded, err := src.Get(ctx, p)
			if err != nil {
				return "", err
			}
			return hashOf(string(loaded.Data)), nil
		},
		User: authz.UserFrom,
	}
}

func TestTheWriterRecordsEveryChangeWithItsUser(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	ctx := authz.WithPrincipal(context.Background(), &authz.Principal{User: "anna"})
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil { // the same content: nothing changes
		t.Fatal(err)
	}
	if err := writer.Put(ctx, "/new.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Delete(authz.WithPrincipal(ctx, &authz.Principal{User: "bert"}), "/a.yaml"); err != nil {
		t.Fatal(err)
	}
	entries, err := j.Entries(ctx, "/a.yaml")
	if err != nil || len(entries) != 2 {
		t.Fatalf("a change and a deletion: %+v %v", entries, err)
	}
	if e := entries[0]; e.User != "anna" || e.Before != hashOf("one") || e.After != hashOf("two") {
		t.Fatalf("the change: %+v", e)
	}
	if e := entries[1]; e.User != "bert" || e.Before != hashOf("two") || e.After != "" {
		t.Fatalf("the deletion: %+v", e)
	}
	if created, _ := j.Entries(ctx, "/new.yaml"); len(created) != 1 || created[0].Before != "" {
		t.Fatalf("a new file comes from nothing: %+v", created)
	}
}

// readOnly is a storage that cannot be written.
type readOnly struct{ resource.ReadWriter }

func (readOnly) Put(context.Context, string, []byte) error { return resource.ErrReadOnly }

func TestAChangeThatCannotBeRecordedIsNotMade(t *testing.T) {
	j := journal.New(readOnly{resource.NewMem(nil)})
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	if err := writer.Put(context.Background(), "/a.yaml", []byte("two")); !errors.Is(err, resource.ErrReadOnly) {
		t.Fatalf("want the journal's error, got %v", err)
	}
	if loaded, _ := writer.Get(context.Background(), "/a.yaml"); string(loaded.Data) != "one" {
		t.Fatalf("the file must stay as it was: %q", loaded.Data)
	}
}

func TestTheWriterTellsTheAuditOfEveryChange(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	rec := &audittest.Recorder{}
	writer.Audit, writer.Workspace = rec, "spring"
	ctx := audit.WithRequest(context.Background(), "r-1")
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil { // the same content: no event
		t.Fatal(err)
	}
	if err := writer.Delete(ctx, "/a.yaml"); err != nil {
		t.Fatal(err)
	}
	events := rec.Events()
	if len(events) != 2 {
		t.Fatalf("events: %+v", events)
	}
	write, deletion := events[0], events[1]
	if write.Action != audit.ActionContentWrite || write.Target["path"] != "/a.yaml" ||
		write.Target["workspace"] != "spring" || write.Before != "sha256:"+hashOf("one") ||
		write.After != "sha256:"+hashOf("two") || write.Request != "r-1" || write.Details["size"] != 3 {
		t.Fatalf("the write: %+v", write)
	}
	if deletion.Action != audit.ActionContentDelete || deletion.Before != "sha256:"+hashOf("two") ||
		deletion.After != "" {
		t.Fatalf("the deletion: %+v", deletion)
	}
}

func TestAChangeTheAuditRefusesIsNotMade(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	rec := &audittest.Recorder{}
	rec.Fail(func(audit.Event) bool { return true })
	writer.Audit = rec
	if err := writer.Put(context.Background(), "/a.yaml", []byte("two")); !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the recorder's error, got %v", err)
	}
	if err := writer.Delete(context.Background(), "/a.yaml"); !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the recorder's error, got %v", err)
	}
	if loaded, _ := writer.Get(context.Background(), "/a.yaml"); string(loaded.Data) != "one" {
		t.Fatalf("the file must stay as it was: %q", loaded.Data)
	}
}

func TestTheAuditKeepsTheContentBeforeTheWriteIsRecorded(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	keeper := &audittest.Keeper{}
	keeper.Fail(func(event audit.Event) bool { // the content must be kept when the write is recorded
		if _, kept := keeper.Content(strings.TrimPrefix(event.After, "sha256:")); event.After != "" && !kept {
			t.Errorf("%s recorded before its content was kept", event.After)
		}
		return false
	})
	writer.Audit = keeper
	ctx := context.Background()
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); err != nil { // the same content: nothing more to keep
		t.Fatal(err)
	}
	if err := writer.Delete(ctx, "/a.yaml"); err != nil { // a deletion has no content
		t.Fatal(err)
	}
	if kept, ok := keeper.Content(hashOf("two")); !ok || string(kept) != "two" || keeper.Contents() != 1 {
		t.Fatalf("the content of the write: %q %v, %d in all", kept, ok, keeper.Contents())
	}
	if actions := keeper.Actions(); !reflect.DeepEqual(actions, []string{"content.write", "content.delete"}) {
		t.Fatalf("events: %v", actions)
	}
}

func TestAStreamIsWrittenFromWhatTheAuditKept(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, nil)
	keeper := &audittest.Keeper{}
	writer.Audit = keeper
	ctx := context.Background()
	// the stream can be read once, and the audit reads it: the file comes from what it kept
	if err := writer.PutStream(ctx, "/film.mp4", strings.NewReader("a film"), hashOf("a film")); err != nil {
		t.Fatal(err)
	}
	if loaded, err := writer.Get(ctx, "/film.mp4"); err != nil || string(loaded.Data) != "a film" {
		t.Fatalf("the file: %v %v", loaded, err)
	}
	if kept, _ := keeper.Content(hashOf("a film")); string(kept) != "a film" {
		t.Fatalf("the content kept: %q", kept)
	}
	// a stream with another content than its sum names is not kept, recorded or written
	if err := writer.PutStream(ctx, "/other.mp4", strings.NewReader("another"), hashOf("a film")); err == nil {
		t.Fatal("a stream with another sum must be refused")
	}
	if _, err := writer.Get(ctx, "/other.mp4"); !errors.Is(err, resource.ErrNotFound) {
		t.Fatalf("the file must not be written: %v", err)
	}
	if entries, _ := j.Entries(ctx, "/other.mp4"); len(entries) != 0 || len(keeper.Events()) != 1 {
		t.Fatalf("nothing recorded: %+v, %d events", entries, len(keeper.Events()))
	}
}

func TestAWriteWhoseContentTheAuditCannotKeepIsNotMade(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	keeper := &audittest.Keeper{}
	keeper.RefuseContent(true)
	writer.Audit = keeper
	ctx := context.Background()
	if err := writer.Put(ctx, "/a.yaml", []byte("two")); !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the keeper's error, got %v", err)
	}
	err := writer.PutStream(ctx, "/b.yaml", strings.NewReader("b"), hashOf("b"))
	if !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the keeper's error, got %v", err)
	}
	if loaded, _ := writer.Get(ctx, "/a.yaml"); string(loaded.Data) != "one" {
		t.Fatalf("the file must stay as it was: %q", loaded.Data)
	}
	if entries, _ := j.Entries(ctx, "/a.yaml"); len(entries) != 0 || len(keeper.Events()) != 0 {
		t.Fatalf("nothing recorded: %+v, %d events", entries, len(keeper.Events()))
	}
	if err := writer.Delete(ctx, "/a.yaml"); err != nil { // a deletion keeps nothing
		t.Fatal(err)
	}
}

func TestAnAuditThatKeepsNoContentIsGivenNone(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, nil)
	keeper := &audittest.Keeper{Off: true}
	keeper.RefuseContent(true) // were it asked, the write would fail
	writer.Audit = keeper
	ctx := context.Background()
	if err := writer.Put(ctx, "/a.yaml", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := writer.PutStream(ctx, "/film.mp4", strings.NewReader("a film"), hashOf("a film")); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := writer.Get(ctx, "/film.mp4"); string(loaded.Data) != "a film" || keeper.Contents() != 0 {
		t.Fatalf("the file %q, %d contents kept", loaded.Data, keeper.Contents())
	}
}

// tampered keeps contents like audittest.Keeper, but reads them back changed.
type tampered struct{ *audittest.Keeper }

func (tampered) Kept(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("changed")), nil
}

func TestTheSavesAreTheStatesWhoseContentTheAuditKept(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	keeper := &audittest.Keeper{Off: true}
	writer.Audit = keeper
	anna := authz.WithPrincipal(context.Background(), &authz.Principal{User: "anna"})
	if err := writer.Put(anna, "/a.yaml", []byte("two")); err != nil { // before the audit keeps contents
		t.Fatal(err)
	}
	keeper.Off = false
	if err := writer.Put(anna, "/a.yaml", []byte("three")); err != nil {
		t.Fatal(err)
	}
	bert := authz.WithPrincipal(context.Background(), &authz.Principal{User: "bert"})
	if err := writer.Put(bert, "/a.yaml", []byte("four")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Put(bert, "/b.yaml", []byte("elsewhere")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Delete(bert, "/a.yaml"); err != nil {
		t.Fatal(err)
	}
	entries, _ := j.Entries(anna, "/a.yaml")
	if len(entries) != 4 || entries[0].Kept || !entries[1].Kept || !entries[2].Kept || entries[3].Kept {
		t.Fatalf("the journal notes which contents the audit kept: %+v", entries)
	}

	saves := journal.NewSaves(keeper, func(context.Context) *journal.Journal { return j })
	got, err := saves.Of(anna, "a.yaml")
	if err != nil || len(got) != 2 || got[0].User != "anna" || got[0].After != hashOf("three") ||
		got[1].User != "bert" || got[1].After != hashOf("four") {
		t.Fatalf("the saves whose content is kept, the oldest first: %+v %v", got, err)
	}
	if data, err := saves.Read(anna, "/a.yaml", hashOf("three")); err != nil || string(data) != "three" {
		t.Fatalf("a save: %q %v", data, err)
	}
	for _, sum := range []string{hashOf("two"), hashOf("elsewhere"), hashOf("never")} {
		if _, err := saves.Read(anna, "/a.yaml", sum); !errors.Is(err, resource.ErrNotFound) {
			t.Errorf("only a kept save of the file is read: %v", err)
		}
	}
	changed := journal.NewSaves(tampered{keeper}, func(context.Context) *journal.Journal { return j })
	if _, err := changed.Read(anna, "/a.yaml", hashOf("four")); err == nil || errors.Is(err, resource.ErrNotFound) {
		t.Fatalf("a content changed where the audit keeps it is refused: %v", err)
	}
}

func TestWithoutAnAuditThatKeepsContentsThereAreNoSaves(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	of := func(context.Context) *journal.Journal { return j }
	for _, rec := range []audit.Recorder{nil, &audittest.Recorder{}, &audittest.Keeper{Off: true}} {
		saves := journal.NewSaves(rec, of)
		if saves != nil {
			t.Fatalf("%T: no saves", rec)
		}
		if got, err := saves.Of(context.Background(), "/a.yaml"); got != nil || err != nil {
			t.Fatalf("none: %v %v", got, err)
		}
		if _, err := saves.Read(context.Background(), "/a.yaml", hashOf("a")); !errors.Is(err, resource.ErrNotFound) {
			t.Fatalf("nothing to read: %v", err)
		}
	}
}

func TestAWriteCarriesTheEntriesOfItsHistory(t *testing.T) {
	j := journal.New(resource.NewMem(nil))
	writer := newWriter(t, j, map[string][]byte{"/a.yaml": []byte("one")})
	keeper := &audittest.Keeper{}
	writer.Audit = keeper
	writer.Check = func(context.Context, string, []byte, bool) error { return errors.New("asked before") }
	nina := authz.WithPrincipal(context.Background(), &authz.Principal{User: "nina"})
	anna := audit.WithActor(nina, audit.Actor{User: "anna"})
	// anna takes what bert and carl wrote elsewhere
	history := []journal.Entry{
		{At: time.Now(), User: "bert", Before: hashOf("one"), After: hashOf("two")},
		{At: time.Now(), User: "carl", Before: hashOf("two"), After: hashOf("three")},
	}
	if err := writer.Carrying(history...).Put(anna, "/a.yaml", []byte("three")); err != nil {
		t.Fatal(err)
	}
	entries, _ := j.Entries(anna, "/a.yaml")
	if len(entries) != 2 || entries[0].User != "bert" || entries[0].Kept || entries[1].User != "carl" ||
		!entries[1].Kept {
		t.Fatalf("the journal records the history it carries, and what the audit kept: %+v", entries)
	}
	if kept, _ := keeper.Content(hashOf("three")); string(kept) != "three" {
		t.Fatalf("the audit keeps the content: %q", kept)
	}
	records := keeper.Find(audit.ActionJournalRecord)
	if len(records) != 2 || records[0].Details["user"] != "bert" || records[1].Details["user"] != "carl" ||
		records[1].After != audit.SHA256(hashOf("three")) || records[1].Actor.User != "anna" {
		t.Fatalf("the audit hears of each entry carried, from whoever takes it: %+v", records)
	}
	writes := keeper.Find(audit.ActionContentWrite)
	if len(writes) != 1 || writes[0].Actor.User != "anna" || writes[0].Before != audit.SHA256(hashOf("one")) ||
		writes[0].After != audit.SHA256(hashOf("three")) {
		t.Fatalf("the audit hears of the write, by whoever makes it: %+v", writes)
	}
	// without a history the journal records nothing: the change shows there as one from outside
	if err := writer.Carrying().Delete(anna, "/a.yaml"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := j.Entries(anna, "/a.yaml"); len(entries) != 2 {
		t.Fatalf("nothing made up: %+v", entries)
	}
	if deletes := keeper.Find(audit.ActionContentDelete); len(deletes) != 1 {
		t.Fatalf("the audit hears of the deletion: %+v", deletes)
	}
	// the writer itself still asks its check
	if err := writer.Put(anna, "/b.yaml", []byte("b")); err == nil {
		t.Fatal("the check is asked")
	}
}

// vouching is an audit that vouches for the changes it heard of: a write by its actor, or an entry the journal noted.
type vouching struct{ audittest.Recorder }

func (v *vouching) Vouches(_ context.Context, workspace, resourcePath string, entry journal.Entry) (bool, error) {
	for _, event := range v.Events() {
		user := event.Actor.User
		if event.Action == audit.ActionJournalRecord {
			user, _ = event.Details["user"].(string)
		}
		if event.Target["path"] == resourcePath && event.Target["workspace"] == workspace && user == entry.User &&
			event.Before == audit.SHA256(entry.Before) && event.After == audit.SHA256(entry.After) {
			return true, nil
		}
	}
	return false, nil
}

// An entry written into the storage of the journal past its Writers, which the audit does not vouch for, counts for
// nothing: it tells no author, and the chain passes over it.
func TestAnEntryTheAuditDoesNotVouchForTellsNoAuthor(t *testing.T) {
	witness := &vouching{}
	j := journal.New(resource.NewMem(nil)).Witnessed(witness, "")
	writer := newWriter(t, j, nil)
	writer.Audit = witness
	writer.User = authz.UserFrom
	write := func(user, content string) {
		ctx := audit.WithActor(authz.WithPrincipal(context.Background(), &authz.Principal{User: user}),
			audit.Actor{User: user})
		if err := writer.Put(ctx, "/a.yaml", []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write("anna", "one")
	write("bert", "two")
	ctx := context.Background()
	// carl is made the author of what bert wrote, past the Writer
	forged := journal.Entry{At: time.Now(), User: "carl", Before: hashOf("one"), After: hashOf("two")}
	if err := j.Append(ctx, "/a.yaml", forged); err != nil {
		t.Fatal(err)
	}
	users, complete, err := j.Authors(ctx, "/a.yaml", "", hashOf("two"), time.Now())
	if err != nil || !complete || !slices.Equal(users, []string{"anna", "bert"}) {
		t.Fatalf("the authors the audit vouches for: %v %v %v", users, complete, err)
	}
	// an entry that alone tells who wrote a change: none
	alone := journal.Entry{At: time.Now(), User: "carl", Before: hashOf("two"), After: hashOf("three")}
	if err := j.Append(ctx, "/a.yaml", alone); err != nil {
		t.Fatal(err)
	}
	if users, complete, _ := j.Authors(ctx, "/a.yaml", hashOf("two"), hashOf("three"), time.Now()); complete ||
		len(users) != 0 {
		t.Fatalf("no author can be told: %v %v", users, complete)
	}
	// what the Writer notes, the audit hears of and vouches for
	noted := journal.Entry{At: time.Now(), User: "dora", Before: hashOf("two"), After: hashOf("three")}
	if err := writer.Note(audit.WithActor(ctx, audit.Actor{User: "emil"}), "a.yaml", noted); err != nil {
		t.Fatal(err)
	}
	if records := witness.Find(audit.ActionJournalRecord); len(records) != 1 || records[0].Actor.User != "emil" ||
		records[0].Details["user"] != "dora" || records[0].Target["path"] != "/a.yaml" {
		t.Fatalf("the audit hears of the entry, from whoever notes it: %+v", records)
	}
	if users, complete, _ := j.Authors(ctx, "/a.yaml", hashOf("two"), hashOf("three"), time.Now()); !complete ||
		!slices.Equal(users, []string{"dora"}) {
		t.Fatalf("the noted entry tells its author: %v %v", users, complete)
	}
}
