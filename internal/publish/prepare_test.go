package publish_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// fakePages stands in for the renderer: every JPEG of a site is shown 64 px wide, as JPEG and as WebP. Until gate is
// closed it waits (a preparation that takes long); it notes which sites it rendered.
type fakePages struct {
	mu       sync.Mutex
	gate     chan struct{}
	rendered []string
	// placeholders: the pages show the placeholders of their photos too (see media.FormatPlaceholder)
	placeholders bool
	covered      map[string]bool // site → whether Collect was told its home page is covered
}

func (f *fakePages) Collect(
	ctx context.Context, src resource.Driver, contentSite *site.Site, _ time.Time,
	covered func(resourcePath string) bool, use func(full, version string, spec media.Spec),
) (int, error) {
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	f.mu.Lock()
	f.rendered = append(f.rendered, contentSite.Name)
	if f.covered == nil {
		f.covered = map[string]bool{}
	}
	f.covered[contentSite.Name] = covered != nil && covered(contentSite.Root+"/index.yaml")
	f.mu.Unlock()
	pages := 0
	err := resource.WalkFiles(ctx, src, contentSite.Root, func(full string) error {
		if !strings.HasSuffix(full, ".jpg") {
			return nil
		}
		version, err := src.(resource.Versioned).Version(ctx, full)
		if err != nil {
			return err
		}
		use(full, version, media.Spec{Width: 64, Format: "jpeg"})
		use(full, version, media.Spec{Width: 64, Format: "webp"})
		if f.placeholders {
			use(full, version, media.Spec{Format: media.FormatPlaceholder})
		}
		pages++
		return nil
	})
	return pages, err
}

// coverage returns, by site, whether Collect was told since it was last asked that the home page is covered.
func (f *fakePages) coverage() map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.covered
	f.covered = nil
	return out
}

func (f *fakePages) sites() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.rendered)
	f.rendered = nil
	slices.Sort(out)
	return out
}

func photoBytes(t *testing.T, shade uint8) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			canvas.Set(x, y, color.RGBA{R: shade, G: 80, B: 160, A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// variantSetup is a publisher of two sites with a photo each, which makes the variants of its releases.
type variantSetup struct {
	t     *testing.T
	pub   *publish.Publisher
	src   *resource.Mem
	dir   string
	pages *fakePages
}

func newVariantSetup(t *testing.T) *variantSetup {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo", Default: true},
		{Name: "blog", Hosts: []string{"blog.test"}, Root: "/sites/blog"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	src := resource.NewMem(map[string][]byte{
		"/site-store/demo.yaml":       []byte("hosts: [demo.test]\ndefault: true\n"),
		"/site-store/blog.yaml":       []byte("hosts: [blog.test]\n"),
		"/sites/demo/index.yaml":      page("Demo"),
		"/sites/demo/media/a.jpg":     photoBytes(t, 200),
		"/sites/blog/index.yaml":      page("Blog"),
		"/sites/blog/media/b.jpg":     photoBytes(t, 40),
		"/sites/blog/media/notes.txt": []byte("no picture"),
	})
	pages := &fakePages{}
	return &variantSetup{t: t, pub: newPublisher(t, store, reg, pages), src: src, dir: dir, pages: pages}
}

// newPublisher is a publisher on store that makes variants with a variants service of its own.
func newPublisher(t *testing.T, store publish.Store, sites site.Provider, pages publish.ImagePages) *publish.Publisher {
	t.Helper()
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return &publish.Publisher{Store: store, Sites: sites, Pages: pages, Variants: variants}
}

func (s *variantSetup) publish(options publish.Options) *publish.Release {
	s.t.Helper()
	options.Author, options.Activate = "t", true
	release, err := s.pub.Publish(context.Background(), s.src, options)
	if err != nil {
		s.t.Fatal(err)
	}
	return release
}

// variant reads a variant of a release; nil if it holds none of that name.
func (s *variantSetup) variant(release *publish.Release, siteName, full, name string) []byte {
	s.t.Helper()
	ctx := context.Background()
	driver, err := publish.NewReleaseDriver(ctx, s.pub.Store, release.ID, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	version, err := driver.Version(ctx, full)
	if err != nil {
		s.t.Fatal(err)
	}
	file, err := driver.OpenVariant(ctx, siteName, full, version, name)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		s.t.Fatal(err)
	}
	return data
}

func TestAReleaseTakesTheVariantsOfItsPagesAlong(t *testing.T) {
	env := newVariantSetup(t)
	first := env.publish(publish.Options{})
	if first.Variants == "" || first.VariantProfile != env.pub.Variants.Profile() {
		t.Fatalf("the release holds its variants: %+v", first)
	}
	data := env.variant(first, "demo", "/sites/demo/media/a.jpg", "w64.jpg")
	if img, err := jpeg.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dx() != 64 {
		t.Fatalf("the variant is the picture 64 px wide: %v", err)
	}
	if env.variant(first, "blog", "/sites/blog/media/b.jpg", "w64.webp") == nil {
		t.Error("every site has the variants of its pages")
	}
	if env.variant(first, "demo", "/sites/demo/media/a.jpg", "w320.jpg") != nil {
		t.Error("a variant no page shows is not made")
	}
	if got := env.pages.sites(); !slices.Equal(got, []string{"blog", "demo"}) {
		t.Errorf("the first release renders every site: %v", got)
	}

	// A new publisher, with nothing in its memory: a change of the blog renders the blog alone, the demo keeps its
	// variants, and what the release before holds is taken over, not made again.
	env.pub = newPublisher(t, env.pub.Store, env.pub.Sites, env.pages)
	if err := env.src.Put(context.Background(), "/sites/blog/index.yaml", page("Blog, new")); err != nil {
		t.Fatal(err)
	}
	second := env.publish(publish.Options{})
	if got := env.pages.sites(); !slices.Equal(got, []string{"blog"}) {
		t.Errorf("only the site that changed is rendered: %v", got)
	}
	if env.pub.Variants.Generated() != 0 {
		t.Errorf("nothing is made again: %d", env.pub.Variants.Generated())
	}
	if !bytes.Equal(env.variant(second, "demo", "/sites/demo/media/a.jpg", "w64.jpg"), data) {
		t.Error("the demo keeps its variants")
	}

	// A new photo is made anew; the variants of the old one are of its version only.
	if err := env.src.Put(context.Background(), "/sites/blog/media/b.jpg", photoBytes(t, 120)); err != nil {
		t.Fatal(err)
	}
	third := env.publish(publish.Options{})
	if env.pub.Variants.Generated() != 2 || env.variant(third, "blog", "/sites/blog/media/b.jpg", "w64.jpg") == nil {
		t.Errorf("the changed photo is made anew: %d", env.pub.Variants.Generated())
	}
	_ = env.pages.sites()

	// Another configuration of the variants takes nothing over: every site is rendered and made anew.
	variants, err := media.NewVariants(media.Config{JPEGQuality: 60})
	if err != nil {
		t.Fatal(err)
	}
	env.pub.Variants = variants
	if err := env.src.Put(context.Background(), "/sites/blog/index.yaml", page("Blog, once more")); err != nil {
		t.Fatal(err)
	}
	fourth := env.publish(publish.Options{})
	if got := env.pages.sites(); !slices.Equal(got, []string{"blog", "demo"}) || variants.Generated() != 4 ||
		fourth.VariantProfile != variants.Profile() {
		t.Errorf("another profile makes everything anew: %v, %d", got, variants.Generated())
	}
}

// The placeholders of the images its pages show are part of a release beside their variants, so that a live server,
// which converts nothing, has them.
func TestAReleaseHoldsThePlaceholdersOfItsImages(t *testing.T) {
	env := newVariantSetup(t)
	env.pages.placeholders = true
	release := env.publish(publish.Options{})
	data := env.variant(release, "demo", "/sites/demo/media/a.jpg", "placeholder.json")
	placeholder, err := media.ParsePlaceholder(data)
	if err != nil || !placeholder.Opaque || len(placeholder.Color) != 7 ||
		!strings.HasPrefix(placeholder.Image, "data:image/webp;base64,") {
		t.Errorf("the placeholder of the photo: %+v %v (%s)", placeholder, err, data)
	}
}

// untilPreparing waits until the preparation id runs: Begin only queues it, the worker takes it up in the background.
func untilPreparing(t *testing.T, pub *publish.Publisher, id string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if status, _ := pub.Preparation(id); status.State == publish.StatePreparing {
			return
		}
	}
	t.Fatalf("the preparation %s does not start", id)
}

func TestPreparationsRunOneAfterAnotherAndBuildOnEachOther(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	start := env.publish(publish.Options{})
	env.pages.gate = make(chan struct{})

	if err := env.src.Put(ctx, "/sites/demo/index.yaml", page("Demo two")); err != nil {
		t.Fatal(err)
	}
	first, err := env.pub.Begin(ctx, env.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.src.Put(ctx, "/sites/blog/index.yaml", page("Blog two")); err != nil {
		t.Fatal(err)
	}
	second, err := env.pub.Begin(ctx, env.src, publish.Options{Author: "t", Activate: true, Paths: []string{"/sites/blog/index.yaml"}})
	if err != nil {
		t.Fatal(err)
	}
	if second.Parent != first.ID {
		t.Errorf("the second publish builds on the first: %s, not %s", second.Parent, first.ID)
	}
	untilPreparing(t, env.pub, first.ID)
	states := slices.DeleteFunc(env.pub.Preparations(), func(p publish.PreparationStatus) bool { return p.State == publish.StateDone })
	if len(states) != 2 || states[0].State != publish.StatePreparing || states[1].State != publish.StateWaiting {
		t.Errorf("one runs, the other waits: %+v", states)
	}
	if activation, _ := env.pub.Store.Active(ctx); activation.ReleaseID != start.ID {
		t.Error("nothing goes live while it is being prepared")
	}

	close(env.pages.gate)
	if _, err := env.pub.Wait(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	history, _ := env.pub.Store.History(ctx)
	if len(history) != 3 || history[1].ReleaseID != first.ID || history[2].ReleaseID != second.ID {
		t.Fatalf("they go live in their order: %+v", history)
	}
	live, _ := publish.NewReleaseDriver(ctx, env.pub.Store, second.ID, nil)
	for resourcePath, title := range map[string]string{"/sites/demo/index.yaml": "Demo two", "/sites/blog/index.yaml": "Blog two"} {
		if got, err := live.Get(ctx, resourcePath); err != nil || !strings.Contains(string(got.Data), title) {
			t.Errorf("%s: the partial publish lays its path onto the first one", resourcePath)
		}
	}
	if status, ok := env.pub.Preparation(second.ID); !ok || status.State != publish.StateDone {
		t.Errorf("done: %+v", status)
	}
}

func TestAPreparationGoesLiveOnlyOntoWhatItWasBuiltOn(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	older := env.publish(publish.Options{})
	if err := env.src.Put(ctx, "/sites/demo/index.yaml", page("Demo two")); err != nil {
		t.Fatal(err)
	}
	newer := env.publish(publish.Options{})
	env.pages.gate = make(chan struct{})
	if err := env.src.Put(ctx, "/sites/demo/index.yaml", page("Demo three")); err != nil {
		t.Fatal(err)
	}
	pending, err := env.pub.Begin(ctx, env.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.pub.Activate(ctx, older.ID, "t", "rollback"); err != nil { // meanwhile somebody rolls back
		t.Fatal(err)
	}
	close(env.pages.gate)
	if _, err := env.pub.Wait(ctx, pending.ID); !errors.Is(err, publish.ErrConflict) {
		t.Fatalf("it was built on %s, which is not live any more: %v", newer.ID, err)
	}
	if activation, _ := env.pub.Store.Active(ctx); activation.ReleaseID != older.ID {
		t.Error("the rollback stays live")
	}
	if status, _ := env.pub.Preparation(pending.ID); status.State != publish.StateFailed || status.Error == "" {
		t.Errorf("it says why it failed: %+v", status)
	}
	if preparations, _ := env.pub.Store.Preparations(ctx); len(preparations) != 0 {
		t.Errorf("a failed preparation leaves nothing behind: %+v", preparations)
	}
}

func TestTheChangesSayWhatAReleaseBeingPreparedTakesLive(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	env.publish(publish.Options{})
	env.pages.gate = make(chan struct{})
	put := func(resourcePath string, data []byte) {
		t.Helper()
		if err := env.src.Put(ctx, resourcePath, data); err != nil {
			t.Fatal(err)
		}
	}
	put("/sites/demo/index.yaml", page("Demo two"))
	put("/sites/blog/media/notes.txt", []byte("published"))
	first, err := env.pub.Begin(ctx, env.src, publish.Options{
		Author: "t", Activate: true, Paths: []string{"/sites/demo/index.yaml", "/sites/blog/media/notes.txt"},
	})
	if err != nil {
		t.Fatal(err)
	}
	untilPreparing(t, env.pub, first.ID)
	put("/sites/blog/media/notes.txt", []byte("changed since")) // published, and changed again
	put("/sites/blog/index.yaml", page("Blog two"))             // not published

	diff, err := env.pub.Diff(ctx, env.src, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]any{ // the release that takes it live, and whether it changed since
		"/sites/demo/index.yaml":      {first.ID, false},
		"/sites/blog/media/notes.txt": {first.ID, true},
		"/sites/blog/index.yaml":      {"", false},
	}
	if len(diff.Changes) != len(want) {
		t.Fatalf("every change is still one against the live state: %+v", diff.Changes)
	}
	for _, change := range diff.Changes {
		if got := [2]any{change.Preparing, change.PreparingChanged}; got != want[change.Path] {
			t.Errorf("%s: %v, not %v", change.Path, got, want[change.Path])
		}
	}
	if diff.Total.GoingLive != 1 {
		t.Errorf("one goes live as it is: %+v", diff.Total)
	}
	for _, group := range diff.Groups {
		if wantGoing := map[string]int{"site:demo": 1, "site:blog": 0}[group.Scope]; group.GoingLive != wantGoing {
			t.Errorf("%s: %d going live, not %d", group.Scope, group.GoingLive, wantGoing)
		}
	}

	// the check before publishing builds on the release being prepared, as publishing does: it shows what comes in
	// addition
	preview, err := env.pub.Preview(ctx, env.src, publish.Options{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Base != first.ID || preview.Total.Total() != 2 {
		t.Errorf("against %s: %+v", preview.Base, preview.Changes)
	}

	close(env.pages.gate)
	if _, err := env.pub.Wait(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if diff, err = env.pub.Diff(ctx, env.src, "", 0); err != nil {
		t.Fatal(err)
	}
	if len(diff.Changes) != 2 || diff.Total.GoingLive != 0 {
		t.Errorf("once it is live, what it took live is no change any more: %+v", diff.Changes)
	}
	for _, change := range diff.Changes {
		if change.Preparing != "" {
			t.Errorf("%s: nothing is being prepared any more", change.Path)
		}
	}
}

func TestWhatIsBeingPreparedIsNotPublishedASecondTime(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	env.publish(publish.Options{})
	env.pages.gate = make(chan struct{})
	if err := env.src.Put(ctx, "/sites/demo/index.yaml", page("Demo two")); err != nil {
		t.Fatal(err)
	}
	first, err := env.pub.Begin(ctx, env.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, options := range map[string]publish.Options{
		"everything": {},
		"the site":   {Sites: []string{"demo"}},
		"the page":   {Paths: []string{"/sites/demo/index.yaml"}},
	} {
		if _, err := env.pub.Preview(ctx, env.src, options, 0); !errors.Is(err, publish.ErrBeingPrepared) {
			t.Errorf("the check of %s: %v", name, err)
		}
		options.Author, options.Activate = "t", true
		if _, err := env.pub.Begin(ctx, env.src, options); !errors.Is(err, publish.ErrBeingPrepared) {
			t.Errorf("a second publish of %s: %v", name, err)
		}
	}
	states := slices.DeleteFunc(env.pub.Preparations(), func(p publish.PreparationStatus) bool { return p.State == publish.StateDone })
	if len(states) != 1 || states[0].ID != first.ID {
		t.Errorf("only the first is being prepared: %+v", states)
	}

	close(env.pages.gate)
	if _, err := env.pub.Wait(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	env.publish(publish.Options{}) // once it is live, the live state may be published anew
	if history, _ := env.pub.Store.History(ctx); len(history) != 3 {
		t.Errorf("the start, the publish, and the one anew: %+v", history)
	}
}

func TestPreparationsAreTakenUpAfterARestart(t *testing.T) {
	env := newVariantSetup(t)
	ctx, stop := context.WithCancel(context.Background())
	env.pages.gate = make(chan struct{})
	if err := env.pub.Start(ctx); err != nil {
		t.Fatal(err)
	}
	release, err := env.pub.Begin(context.Background(), env.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	untilPreparing(t, env.pub, release.ID)
	stop() // the server stops while the release is being prepared
	if preparations, _ := env.pub.Store.Preparations(context.Background()); len(preparations) != 1 {
		t.Fatalf("the preparation stays in the store: %+v", preparations)
	}

	pages := &fakePages{}
	again := newPublisher(t, env.pub.Store, env.pub.Sites, pages)
	if err := again.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := again.Wait(context.Background(), release.ID); err != nil {
		t.Fatal(err)
	}
	if activation, _ := again.Store.Active(context.Background()); activation == nil || activation.ReleaseID != release.ID {
		t.Error("the next start finishes it and makes it live")
	}
	if got, err := again.Store.GetRelease(context.Background(), release.ID); err != nil || got.Variants == "" {
		t.Errorf("with its variants: %+v %v", got, err)
	}
}

func TestTheGarbageCollectionKeepsWhatIsBeingPrepared(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	env.pages.gate = make(chan struct{})
	release, err := env.pub.Begin(ctx, env.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	backdateObjects(t, env.dir)
	if _, err := publish.GC(ctx, env.pub.Store, publish.GCOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := complete(ctx, env.pub.Store, release.Root); err != nil {
		t.Fatalf("the content of a release being prepared stays: %v", err)
	}
	close(env.pages.gate)
	if _, err := env.pub.Wait(ctx, release.ID); err != nil {
		t.Fatal(err)
	}
	backdateObjects(t, env.dir)
	if _, err := publish.GC(ctx, env.pub.Store, publish.GCOptions{}); err != nil {
		t.Fatal(err)
	}
	live, _ := env.pub.Store.GetRelease(ctx, release.ID)
	if err := complete(ctx, env.pub.Store, live.Variants); err != nil {
		t.Fatalf("the variants of a release stay with it: %v", err)
	}
}

func TestASubmissionIsApprovedOnceItsReleaseIsPrepared(t *testing.T) {
	env := newApprovalSetup(t)
	pages := &fakePages{gate: make(chan struct{})}
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	env.pub.Pages, env.pub.Variants = pages, variants
	if err := env.disk.Put(context.Background(), "/site-store/demo.yaml", []byte("hosts: [demo.test]\ndefault: true\n")); err != nil {
		t.Fatal(err)
	}
	env.write("anna", "/sites/demo/index.yaml", "New")
	request, err := env.pub.BeginSubmit(as("anna"), env.work, publish.Options{Author: "anna", Message: "m"}, publish.SubmitRules{})
	if err != nil {
		t.Fatal(err)
	}
	if !request.Preparing || request.State != publish.StatePending {
		t.Errorf("the request is there at once, its release is being prepared: %+v", request)
	}
	if _, err := env.pub.BeginApprove(context.Background(), request.ID, "bert", "", publish.When{}, publish.Needs{}); !errors.Is(err, publish.ErrPreparing) {
		t.Errorf("nobody approves what is not prepared yet: %v", err)
	}
	close(pages.gate)
	if _, err := env.pub.Wait(context.Background(), request.ID); err != nil {
		t.Fatal(err)
	}
	live, err := env.pub.Approve(context.Background(), request.ID, "bert", "good")
	if err != nil {
		t.Fatal(err)
	}
	if env.live().ID != live.ID {
		t.Error("approved, it is live")
	}
	if decided, _ := env.pub.Request(context.Background(), request.ID); decided.State != publish.StateApproved {
		t.Errorf("and recorded: %+v", decided)
	}
}

// The objects of an emergency are those of the live release and the working tree: it does not wait for variants.
func TestAnEmergencyTakesTheVariantsOfTheLiveRelease(t *testing.T) {
	env := newVariantSetup(t)
	ctx := context.Background()
	live := env.publish(publish.Options{})
	env.pages.gate = make(chan struct{}) // nothing is rendered for it
	if err := env.src.Put(ctx, "/sites/demo/index.yaml", page("Emergency")); err != nil {
		t.Fatal(err)
	}
	emergency, err := env.pub.Publish(ctx, env.src, publish.Options{Author: "t", Activate: true, Emergency: "wrong interest rate"})
	if err != nil {
		t.Fatal(err)
	}
	if activation, _ := env.pub.Store.Active(ctx); activation.ReleaseID != emergency.ID || !activation.Emergency {
		t.Fatalf("it is live at once: %+v", activation)
	}
	if emergency.Variants != live.Variants {
		t.Error("with the variants of the release before")
	}
	close(env.pages.gate)
}

func TestThePreparationsFolderIsMadeWhenNeeded(t *testing.T) {
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "preparing")); !os.IsNotExist(err) {
		t.Error("a store opened read-only (live) needs no folder for preparations")
	}
	if preparations, err := store.Preparations(context.Background()); err != nil || len(preparations) != 0 {
		t.Errorf("none: %v %v", preparations, err)
	}
}

// The variants of a release render only what the renders of its HTML did not cover. A site whose HTML the release
// keeps from the one before was not rendered: where its variants must be made anew, it is rendered whole.
func TestTheVariantsRenderWhatTheHTMLDidNotCover(t *testing.T) {
	env := newVariantSetup(t)
	env.pub.HTML, env.pub.HTMLHorizon = &fakeHTML{profile: "v1", covers: true}, 24*time.Hour
	env.publish(publish.Options{})
	if got := env.pages.coverage(); !maps.Equal(got, map[string]bool{"demo": true, "blog": true}) {
		t.Errorf("the first release: %v", got)
	}

	// other variants: those of both sites anew, but only the HTML of the changed blog
	variants, err := media.NewVariants(media.Config{JPEGQuality: 70})
	if err != nil {
		t.Fatal(err)
	}
	env.pub.Variants = variants
	if err := env.src.Put(context.Background(), "/sites/blog/index.yaml", page("Blog, new")); err != nil {
		t.Fatal(err)
	}
	env.publish(publish.Options{})
	if got := env.pages.coverage(); !maps.Equal(got, map[string]bool{"demo": false, "blog": true}) {
		t.Errorf("the second release: %v", got)
	}
}
