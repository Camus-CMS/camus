package publish_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// A blob that a crash left damaged (cut short, or empty) must not stay damaged for good: reading it is an error instead
// of wrong content, and publishing the same content again writes it anew.
func TestDamagedBlobsAreNoticedAndRepaired(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("type: page\ntitle: Hello\n")
	hash, err := store.PutBlob(ctx, content)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "blobs", hash[:2], hash)
	for name, damage := range map[string][]byte{"empty": nil, "cut short": content[:7], "changed": []byte("type: page\ntitle: Hellx\n")} {
		if err := os.WriteFile(file, damage, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := store.GetBlob(ctx, hash); err == nil || !strings.Contains(err.Error(), "corrupt") {
			t.Errorf("%s: reading a damaged blob must fail, got %q, %v", name, got, err)
		}
		if _, err := store.PutBlob(ctx, content); err != nil {
			t.Fatal(err)
		}
		got, err := store.GetBlob(ctx, hash)
		if name != "changed" && (err != nil || string(got) != string(content)) {
			t.Errorf("%s: publishing the content again repairs the blob: %q, %v", name, got, err)
		}
	}
}

// The activation log survives a line that a crash cut short: the history stays readable (and with it the GC and the
// audit server), and the next activation is a line of its own.
func TestActivationLogSurvivesALineCutShort(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2"} {
		if err := store.PutRelease(ctx, &publish.Release{ID: id, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Activate(ctx, publish.Activation{ReleaseID: "r1", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "activations.jsonl")
	f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"release_id":"r9","at":"2026-10`) // the crash: no end, no line break
	f.Close()
	if err := store.Activate(ctx, publish.Activation{ReleaseID: "r2", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	history, err := store.History(ctx)
	if err != nil {
		t.Fatalf("the history stays readable: %v", err)
	}
	if len(history) != 2 || history[0].ReleaseID != "r1" || history[1].ReleaseID != "r2" {
		t.Errorf("both real activations, without the broken line: %+v", history)
	}
	if active, err := store.Active(ctx); err != nil || active.ReleaseID != "r2" {
		t.Errorf("active: %+v, %v", active, err)
	}
	// No temporary files are left beside ACTIVE.
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			t.Errorf("left behind: %s", entry.Name())
		}
	}
}

// When ACTIVE cannot be written, nothing is recorded either: the log never names an activation that did not happen.
func TestFailedActivationIsNotRecorded(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	ctx := context.Background()
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2"} {
		if err := store.PutRelease(ctx, &publish.Release{ID: id, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Activate(ctx, publish.Activation{ReleaseID: "r1", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// The log can still be appended to, but no new file can be made beside ACTIVE.
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) // before t.TempDir removes it, should a check fail
	if err := store.Activate(ctx, publish.Activation{ReleaseID: "r2", At: time.Now()}); err == nil {
		t.Fatal("the activation must fail")
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if history, _ := store.History(ctx); len(history) != 1 || history[0].ReleaseID != "r1" {
		t.Errorf("only what happened is recorded: %+v", history)
	}
	if active, err := store.Active(ctx); err != nil || active.ReleaseID != "r1" {
		t.Errorf("r1 stays active: %+v, %v", active, err)
	}
}

// A large file goes into the store as a stream, under the same hash as PutBlob gives it, and a second time it is a
// dedup hit.
func TestBlobsAsAStream(t *testing.T) {
	ctx := context.Background()
	store, err := publish.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	content := []byte(strings.Repeat("Video ", 100000))
	streamed, err := store.PutBlobStream(ctx, strings.NewReader(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	if hash, _ := store.PutBlob(ctx, content); hash != streamed {
		t.Errorf("the same hash: %s != %s", hash, streamed)
	}
	if again, err := store.PutBlobStream(ctx, strings.NewReader(string(content))); err != nil || again != streamed {
		t.Errorf("again: %s %v", again, err)
	}
	if got, err := store.GetBlob(ctx, streamed); err != nil || string(got) != string(content) {
		t.Errorf("read back: %v", err)
	}
}

// A blob that is streamed is checked against its name as well, once for each state of its file: one changed in place,
// even with its size and time kept, is an error, not media with wrong content.
func TestAStreamedBlobIsCheckedForEachStateOfItsFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte(strings.Repeat("Video ", 100000))
	hash, err := store.PutBlobStream(ctx, strings.NewReader(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	read := func() (string, error) {
		reader, _, err := store.OpenBlob(ctx, hash)
		if err != nil {
			return "", err
		}
		defer reader.Close()
		data, err := io.ReadAll(reader)
		return string(data), err
	}
	if got, err := read(); err != nil || got != string(content) {
		t.Fatalf("the blob: %v", err)
	}
	file := filepath.Join(dir, "blobs", hash[:2], hash)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := []byte(strings.Replace(string(content), "Video", "Audio", 1))
	time.Sleep(10 * time.Millisecond) // a time of its own for the change
	if err := os.WriteFile(file, changed, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got, err := read(); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Errorf("a blob changed in place is streamed: %.20q %v", got, err)
	}
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := read(); err != nil || got != string(content) {
		t.Errorf("the blob as it was: %v", err)
	}
}
