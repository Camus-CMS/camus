package objectstore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
	"github.com/camus-cms/camus/internal/resource"
)

// counted is a bucket that counts what is read of it (Get, Open) and how often it is listed (Walk), and whose next Walk
// runs hook between reading the listing and handing it on: as a write the listing did not see any more.
type counted struct {
	objectstore.Remote
	mu    sync.Mutex
	reads int
	walks int
	hook  func()
}

func (c *counted) count() {
	c.mu.Lock()
	c.reads++
	c.mu.Unlock()
}

func (c *counted) read() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

func (c *counted) Get(ctx context.Context, key string) (*objectstore.Object, error) {
	c.count()
	return c.Remote.Get(ctx, key)
}

func (c *counted) Open(ctx context.Context, key string) (objectstore.Reader, error) {
	c.count()
	return c.Remote.Open(ctx, key)
}

func (c *counted) walked() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.walks
}

func (c *counted) Walk(ctx context.Context, dir string, fn func(string, objectstore.Info) error) error {
	c.mu.Lock()
	c.walks++
	c.mu.Unlock()
	type listedObject struct {
		key  string
		info objectstore.Info
	}
	var listed []listedObject
	err := c.Remote.Walk(ctx, dir, func(key string, info objectstore.Info) error {
		listed = append(listed, listedObject{key, info})
		return nil
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	hook := c.hook
	c.hook = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	for _, object := range listed {
		if err := fn(object.key, object.info); err != nil {
			return err
		}
	}
	return nil
}

// treeBuckets are the fake buckets (one of them below a prefix) and those of the services the environment names (see
// services), each counted.
func treeBuckets(t *testing.T) map[string]*counted {
	out := map[string]*counted{}
	for kind, fake := range fakes(t, 5) {
		out[kind] = &counted{Remote: fake.bucket}
	}
	out["s3 below a prefix"] = &counted{Remote: s3test.New(t).Client(t, 5).Bucket("camus", "work/tree")}
	for kind, bucket := range services(t, 5<<20) {
		out[kind] = &counted{Remote: bucket}
	}
	return out
}

func putObject(t *testing.T, bucket objectstore.Remote, key, content string) {
	t.Helper()
	if err := bucket.Put(t.Context(), key, []byte(content)); err != nil {
		t.Fatal(err)
	}
}

func openTree(t *testing.T, bucket objectstore.Remote) *objectstore.Tree {
	t.Helper()
	tree, err := objectstore.OpenTree(t.Context(), bucket, objectstore.TreeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func listing(t *testing.T, tree *objectstore.Tree, dir string) string {
	t.Helper()
	entries, err := tree.List(t.Context(), dir)
	if err != nil {
		return err.Error()
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name
		if entry.IsDir {
			name += "/"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func content(t *testing.T, tree *objectstore.Tree, resourcePath string) string {
	t.Helper()
	read, err := tree.Get(t.Context(), resourcePath)
	if err != nil {
		return err.Error()
	}
	return string(read.Data)
}

func sha(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// A tree lists the bucket once and reads its models into memory: lists, stats and reads of models cost no request
// after that, and its own folder is no content.
func TestATreeAnswersFromItsListing(t *testing.T) {
	for kind, bucket := range treeBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			putObject(t, bucket, "sites/demo/index.yaml", "title: Home")
			putObject(t, bucket, "sites/demo/img/photo.jpg", "a photo, large enough")
			putObject(t, bucket, "site-store/demo.yaml", "name: demo")
			putObject(t, bucket, ".camus/hashes.json", "{}")
			tree := openTree(t, bucket)
			reads := bucket.read()
			if got := listing(t, tree, "/"); got != "site-store/ sites/" {
				t.Fatalf("top: %s", got)
			}
			if got := listing(t, tree, "/sites/demo"); got != "img/ index.yaml" {
				t.Fatalf("site: %s", got)
			}
			for _, dir := range []string{"/sites/none", "/.camus", "/sites/demo/index.yaml"} {
				if _, err := tree.List(ctx, dir); !errors.Is(err, resource.ErrNotFound) {
					t.Fatalf("listed %s: %v", dir, err)
				}
			}
			for resourcePath, want := range map[string]bool{
				"/sites/demo/index.yaml": true, "/sites/demo": false, "/.camus/hashes.json": false, "/none.yaml": false,
			} {
				if there, err := tree.Exists(ctx, resourcePath); err != nil || there != want {
					t.Fatalf("exists %s: %v %v", resourcePath, there, err)
				}
			}
			stat, err := tree.Stat(ctx, "/sites/demo/img/photo.jpg")
			if err != nil || stat.Size != 21 || stat.Version == "" || stat.ModTime.IsZero() {
				t.Fatalf("stat: %+v %v", stat, err)
			}
			if got := content(t, tree, "/sites/demo/index.yaml"); got != "title: Home" {
				t.Fatalf("model: %s", got)
			}
			if bucket.read() != reads {
				t.Fatalf("read %d objects for what memory holds", bucket.read()-reads)
			}
			if got := content(t, tree, "/sites/demo/img/photo.jpg"); got != "a photo, large enough" {
				t.Fatalf("photo: %s", got)
			}
			file, err := tree.Open(ctx, "/sites/demo/img/photo.jpg")
			if err != nil || file.Size != 21 {
				t.Fatalf("open: %+v %v", file, err)
			}
			file.Close()
			if bucket.read() != reads+1 {
				t.Fatalf("read %d objects for a small file read twice", bucket.read()-reads)
			}
			if _, err := tree.Get(ctx, "/.camus/hashes.json"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("read the tree's own: %v", err)
			}
		})
	}
}

// A tree writes over the version it knows only: what changed beside it fails once with resource.ErrChanged, and is
// known as it is afterwards. A folder lasts as long as a file in it.
func TestATreeWritesOverWhatItKnows(t *testing.T) {
	for kind, bucket := range treeBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			tree := openTree(t, bucket)
			if err := tree.Put(ctx, "/a/page.yaml", []byte("one")); err != nil {
				t.Fatal(err)
			}
			if got := listing(t, tree, "/a"); got != "page.yaml" || content(t, tree, "/a/page.yaml") != "one" {
				t.Fatalf("written: %s", got)
			}
			putObject(t, bucket, "a/page.yaml", "beside")
			if err := tree.Put(ctx, "/a/page.yaml", []byte("two")); !errors.Is(err, resource.ErrChanged) {
				t.Fatalf("over what changed beside: %v", err)
			}
			if got := content(t, tree, "/a/page.yaml"); got != "beside" {
				t.Fatalf("after the conflict: %s", got)
			}
			if err := tree.Put(ctx, "/a/page.yaml", []byte("two")); err != nil {
				t.Fatal(err)
			}
			if object, err := bucket.Remote.Get(ctx, "a/page.yaml"); err != nil || string(object.Data) != "two" {
				t.Fatalf("in the bucket: %+v %v", object, err)
			}

			putObject(t, bucket, "a/new.yaml", "beside")
			if there, _ := tree.Exists(ctx, "/a/new.yaml"); there {
				t.Fatal("knows what it did not list")
			}
			if err := tree.Put(ctx, "/a/new.yaml", []byte("mine")); !errors.Is(err, resource.ErrChanged) {
				t.Fatalf("over what came beside: %v", err)
			}
			if there, _ := tree.Exists(ctx, "/a/new.yaml"); !there {
				t.Fatal("does not know what it found")
			}
			if err := tree.Put(ctx, "/a/new.yaml", []byte("mine")); err != nil {
				t.Fatal(err)
			}
			if err := tree.Put(ctx, "/.camus/x.json", []byte("{}")); !errors.Is(err, resource.ErrInvalidPath) {
				t.Fatalf("wrote the tree's own: %v", err)
			}

			if err := tree.Delete(ctx, "/a/page.yaml"); err != nil {
				t.Fatal(err)
			}
			if got := listing(t, tree, "/a"); got != "new.yaml" {
				t.Fatalf("after a deletion: %s", got)
			}
			if err := tree.Delete(ctx, "/a/new.yaml"); err != nil {
				t.Fatal(err)
			}
			if _, err := tree.List(ctx, "/a"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("an empty folder: %v", err)
			}
			if got := listing(t, tree, "/"); got != "" {
				t.Fatalf("top: %s", got)
			}
			if err := tree.Delete(ctx, "/a/page.yaml"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("deleted twice: %v", err)
			}
			putObject(t, bucket, "b/beside.yaml", "x")
			if err := tree.Delete(ctx, "/b/beside.yaml"); err != nil {
				t.Fatal(err)
			}
			if _, err := bucket.Remote.Head(ctx, "b/beside.yaml"); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("left in the bucket: %v", err)
			}
		})
	}
}

// A file and a folder of the same name (a bucket may hold both) are both there; the name stays while either is.
func TestAFileAndAFolderOfOneName(t *testing.T) {
	ctx := t.Context()
	bucket := &counted{Remote: s3test.New(t).Client(t, 5).Bucket("camus", "")}
	putObject(t, bucket, "a", "file")
	putObject(t, bucket, "a/b.yaml", "in the folder")
	tree := openTree(t, bucket)
	if got := listing(t, tree, "/"); got != "a/" {
		t.Fatalf("top: %s", got)
	}
	if err := tree.Delete(ctx, "/a/b.yaml"); err != nil {
		t.Fatal(err)
	}
	if got := listing(t, tree, "/"); got != "a" || content(t, tree, "/a") != "file" {
		t.Fatalf("the file left: %s", got)
	}
	if err := tree.Put(ctx, "/a/c.yaml", []byte("again")); err != nil {
		t.Fatal(err)
	}
	if err := tree.Delete(ctx, "/a"); err != nil {
		t.Fatal(err)
	}
	if got := listing(t, tree, "/"); got != "a/" {
		t.Fatalf("the folder left: %s", got)
	}
}

// What was written or deleted beside the tree shows once it lists the bucket anew; a changed model is read again then.
func TestATreeSeesWhatChangedBesideItOnRefresh(t *testing.T) {
	for kind, bucket := range treeBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			putObject(t, bucket, "a/one.yaml", "one")
			putObject(t, bucket, "a/two.yaml", "two")
			tree := openTree(t, bucket)
			putObject(t, bucket, "a/one.yaml", "one again")
			if err := bucket.Delete(ctx, "a/two.yaml"); err != nil {
				t.Fatal(err)
			}
			putObject(t, bucket, "b/three.yaml", "three")
			if got := listing(t, tree, "/"); got != "a/" {
				t.Fatalf("before: %s", got)
			}
			if err := tree.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			reads := bucket.read()
			if got := listing(t, tree, "/") + " " + listing(t, tree, "/a"); got != "a/ b/ one.yaml" {
				t.Fatalf("after: %s", got)
			}
			if got := content(t, tree, "/a/one.yaml"); got != "one again" || bucket.read() != reads {
				t.Fatalf("changed model: %s, %d reads", got, bucket.read()-reads)
			}
			if got := content(t, tree, "/a/two.yaml"); !strings.Contains(got, "not found") {
				t.Fatalf("deleted beside: %s", got)
			}
		})
	}
}

// What the tree writes or deletes while it lists the bucket stays as it made it, though the listing began before.
func TestWritesWhileATreeListsStay(t *testing.T) {
	for kind, bucket := range treeBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			putObject(t, bucket, "a/old.yaml", "old")
			putObject(t, bucket, "a/kept.yaml", "kept")
			tree := openTree(t, bucket)
			bucket.hook = func() {
				for _, err := range []error{
					tree.Put(ctx, "/a/new.yaml", []byte("new")),
					tree.Delete(ctx, "/a/old.yaml"),
					tree.Put(ctx, "/a/kept.yaml", []byte("changed")),
				} {
					if err != nil {
						t.Error(err)
					}
				}
			}
			if err := tree.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			if got := listing(t, tree, "/a"); got != "kept.yaml new.yaml" {
				t.Fatalf("listed: %s", got)
			}
			if got := content(t, tree, "/a/kept.yaml"); got != "changed" {
				t.Fatalf("kept: %s", got)
			}
			if err := tree.Put(ctx, "/a/kept.yaml", []byte("once more")); err != nil {
				t.Fatalf("over its own write: %v", err)
			}
		})
	}
}

// The tree knows the hash of what it wrote, and of every other file once read; a tree opened anew takes those of all but
// the models (which it reads anyway) from the hash list, without reading the files.
func TestATreeKeepsTheHashes(t *testing.T) {
	for kind, bucket := range treeBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			clip := strings.Repeat("0123456789", 10)
			putObject(t, bucket, "page.yaml", "title: Page")
			tree := openTree(t, bucket)
			if err := tree.PutStream(ctx, "/media/clip.mp4", strings.NewReader(clip), "not trusted"); err != nil {
				t.Fatal(err)
			}
			putObject(t, bucket, "media/beside.png", "a picture")
			if err := tree.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			reads := bucket.read()
			hashOf := func(tree *objectstore.Tree, resourcePath string) string {
				t.Helper()
				hash, known, err := tree.ContentHash(ctx, resourcePath)
				if err != nil || !known {
					t.Fatalf("hash of %s: %v %v", resourcePath, known, err)
				}
				return hash
			}
			if hashOf(tree, "/media/clip.mp4") != sha(clip) || bucket.read() != reads {
				t.Fatalf("hash of what it wrote, %d reads", bucket.read()-reads)
			}
			if hashOf(tree, "/media/beside.png") != sha("a picture") || bucket.read() != reads+1 {
				t.Fatalf("hash of what came beside, %d reads", bucket.read()-reads)
			}
			if _, _, err := tree.ContentHash(ctx, "/media/none.png"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("hash of nothing: %v", err)
			}
			if err := tree.FlushHashes(ctx); err != nil {
				t.Fatal(err)
			}
			listed, err := bucket.Remote.Get(ctx, ".camus/hashes.json")
			if err != nil {
				t.Fatal(err)
			}
			var hashes map[string]json.RawMessage
			if err := json.Unmarshal(listed.Data, &hashes); err != nil || len(hashes) != 2 ||
				hashes["media/clip.mp4"] == nil || hashes["page.yaml"] != nil {
				t.Fatalf("the hash list: %s %v", listed.Data, err)
			}

			again := openTree(t, bucket)
			reads = bucket.read()
			if hashOf(again, "/media/clip.mp4") != sha(clip) || hashOf(again, "/media/beside.png") != sha("a picture") ||
				hashOf(again, "/page.yaml") != sha("title: Page") || bucket.read() != reads {
				t.Fatalf("hashes of a tree opened anew, %d reads", bucket.read()-reads)
			}
		})
	}
}

// A tree lists the bucket anew only when a request comes and the last listing is Rescan old: while nobody works it
// lists nothing, as a bucket bills every listing. A standby that keeps it ready lists it every Rescan.
func TestATreeListsAnewWhenRequestsCome(t *testing.T) {
	bucket := &counted{Remote: s3test.New(t).Client(t, 5).Bucket("camus", "tree")}
	putObject(t, bucket, "a/one.yaml", "one")
	options := objectstore.TreeOptions{Rescan: 200 * time.Millisecond}
	tree, err := objectstore.OpenTree(t.Context(), bucket, options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go tree.Run(ctx)
	putObject(t, bucket, "a/two.yaml", "two") // beside the tree
	walks := bucket.walked()
	time.Sleep(time.Second) // five times Rescan
	if got := bucket.walked() - walks; got != 0 {
		t.Errorf("listed %d times while no request came", got)
	}
	tree.LookIfDue()
	for deadline := time.Now().Add(5 * time.Second); listing(t, tree, "/a") != "one.yaml two.yaml"; {
		if time.Now().After(deadline) {
			t.Fatalf("a request does not list the tree anew: %s", listing(t, tree, "/a"))
		}
		time.Sleep(10 * time.Millisecond)
	}
	walks = bucket.walked()
	tree.LookIfDue()
	time.Sleep(50 * time.Millisecond)
	if got := bucket.walked() - walks; got != 0 {
		t.Errorf("a request within Rescan of the last listing lists it %d times more", got)
	}

	standby, err := objectstore.OpenTree(t.Context(), bucket, options)
	if err != nil {
		t.Fatal(err)
	}
	go standby.KeepReady(ctx)
	putObject(t, bucket, "a/three.yaml", "three")
	for deadline := time.Now().Add(5 * time.Second); listing(t, standby, "/a") != "one.yaml three.yaml two.yaml"; {
		if time.Now().After(deadline) {
			t.Fatalf("a standby does not keep its tree: %s", listing(t, standby, "/a"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
