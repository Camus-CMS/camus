package workers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/workers"
)

const token = "a token for the work"

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// pictures stands in for the renderer: every JPEG of a site is shown 64 and 96 px wide, as JPEG and as WebP.
type pictures struct{}

func (pictures) Collect(
	ctx context.Context, src resource.Driver, contentSite *site.Site, _ time.Time,
	_ func(resourcePath string) bool, use func(full, version string, spec media.Spec),
) (int, error) {
	pages := 0
	err := resource.WalkFiles(ctx, src, contentSite.Root, func(full string) error {
		if !strings.HasSuffix(full, ".jpg") {
			return nil
		}
		version, err := src.(resource.Versioned).Version(ctx, full)
		if err != nil {
			return err
		}
		for _, width := range []int{64, 96} {
			use(full, version, media.Spec{Width: width, Format: "jpeg"})
			use(full, version, media.Spec{Width: width, Format: "webp"})
		}
		pages++
		return nil
	})
	return pages, err
}

// photos is a working tree of a site with count photos, each of another shade: 4·count variants.
func photos(t *testing.T, count int) (*resource.Mem, site.Provider) {
	t.Helper()
	files := map[string][]byte{
		"/site-store/demo.yaml":  []byte("hosts: [demo.test]\ndefault: true\n"),
		"/sites/demo/index.yaml": []byte("type: page\ntitle: Demo\n"),
	}
	for i := range count {
		canvas := image.NewRGBA(image.Rect(0, 0, 200, 100))
		for y := range 100 {
			for x := range 200 {
				canvas.Set(x, y, color.RGBA{R: uint8(i * 9), G: uint8(x), B: 160, A: 255})
			}
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, canvas, nil); err != nil {
			t.Fatal(err)
		}
		files["/sites/demo/media/p"+strconv.Itoa(i)+".jpg"] = out.Bytes()
	}
	reg, err := site.NewRegistry([]site.Site{{
		Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo",
		Default: true,
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	return resource.NewMem(files), reg
}

// store opens the release store in dir, as each process does that shares it.
func store(t *testing.T, dir string) publish.Store {
	t.Helper()
	opened, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

func variants(t *testing.T, cfg media.Config) *media.Variants {
	t.Helper()
	made, err := media.NewVariants(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// replica is a replica standing by on the release store in dir, with variants configured as cfg.
func replica(t *testing.T, name, dir string, cfg media.Config) (*httptest.Server, *media.Variants) {
	t.Helper()
	made := variants(t, cfg)
	server := httptest.NewServer(workers.Handler(token, &workers.Worker{
		Store: store(t, dir), Variants: made, Replica: name, Log: quiet,
	}))
	t.Cleanup(server.Close)
	return server, made
}

// publishWith publishes src to the store in dir with a publisher whose variants are made, and by workers where it has
// them; it returns the release and the variants of the publisher.
func publishWith(
	t *testing.T, dir string, src *resource.Mem, sites site.Provider, joined publish.VariantWorkers,
) (*publish.Release, *media.Variants) {
	t.Helper()
	pub := &publish.Publisher{Store: store(t, dir), Sites: sites, Pages: pictures{}, Variants: variants(t, media.Config{})}
	if joined != nil {
		pub.Workers = joined
	}
	release, err := pub.Publish(context.Background(), src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	return release, pub.Variants
}

// headless is a pool of the name of a headless Service, which stands for the addresses of routes, and for one more,
// where nobody listens (the leader itself).
func headless(routes map[string]string) *workers.Pool {
	return &workers.Pool{
		Servers: []*url.URL{{Scheme: "http", Host: "camus-editorial-workers:8082"}}, Token: token, Log: quiet,
		Lookup: func(context.Context, string) ([]string, error) {
			return []string{"10.0.0.3", "10.0.0.1", "10.0.0.2"}, nil
		},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			target, ok := routes[address]
			if !ok {
				return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
			}
			return (&net.Dialer{}).DialContext(ctx, network, target)
		},
	}
}

// The replicas standing by make variants for the leader, in the release store they share: the release holds the same
// variants as one the leader made alone, each made once, some of them by the replicas.
func TestReplicasStandingByMakeTheVariantsTheLeaderWouldMake(t *testing.T) {
	src, sites := photos(t, 12)
	alone, _ := publishWith(t, t.TempDir(), src, sites, nil)

	dir := t.TempDir()
	first, firstVariants := replica(t, "camus-editorial-1", dir, media.Config{})
	second, secondVariants := replica(t, "camus-editorial-2", dir, media.Config{})
	pool := headless(map[string]string{
		"10.0.0.1:8082": first.Listener.Addr().String(), "10.0.0.2:8082": second.Listener.Addr().String(),
	})
	release, leader := publishWith(t, dir, src, sites, pool)
	if release.Variants == "" || release.Variants != alone.Variants {
		t.Fatalf("the variants of the release: %q, made alone %q", release.Variants, alone.Variants)
	}
	byReplicas := firstVariants.Generated() + secondVariants.Generated()
	if total := leader.Generated() + byReplicas; total != 48 || byReplicas == 0 {
		t.Errorf("each made once, some by the replicas: leader %d, replicas %d, %d", leader.Generated(),
			firstVariants.Generated(), secondVariants.Generated())
	}
}

// A replica that fails leaves what it was given to the leader, which makes it, and gives it nothing more.
func TestAReplicaThatFailsLeavesItsVariantsToTheLeader(t *testing.T) {
	src, sites := photos(t, 6)
	alone, _ := publishWith(t, t.TempDir(), src, sites, nil)
	profile := variants(t, media.Config{}).Profile()
	var posts atomic.Int32
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(workers.Status{Replica: "broken", Profile: profile, Slots: 1})
			return
		}
		posts.Add(1)
		http.Error(w, "the disk is full", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	address, _ := url.Parse(broken.URL)
	release, leader := publishWith(t, t.TempDir(), src, sites,
		&workers.Pool{Servers: []*url.URL{address}, Token: token, Log: quiet})
	if release.Variants != alone.Variants || leader.Generated() != 24 || posts.Load() != 1 {
		t.Errorf("the leader made them all, the replica was asked once: %q %q, %d, %d", release.Variants,
			alone.Variants, leader.Generated(), posts.Load())
	}
}

// Only a replica with the token, whose variants are configured as those of the leader, works for it; each once, however
// many addresses lead to it.
func TestOnlyAReplicaConfiguredAsTheLeaderWorksForIt(t *testing.T) {
	dir := t.TempDir()
	alike, _ := replica(t, "camus-editorial-1", dir, media.Config{Concurrency: 3})
	other, _ := replica(t, "camus-editorial-2", dir, media.Config{JPEGQuality: 60})
	profile := variants(t, media.Config{}).Profile()
	pool := headless(map[string]string{
		"10.0.0.1:8082": alike.Listener.Addr().String(), "10.0.0.2:8082": other.Listener.Addr().String(),
	})
	joined := pool.Join(context.Background(), profile)
	if len(joined) != 1 || joined[0].Name() != "camus-editorial-1" || joined[0].Slots() != 3 {
		t.Fatalf("the replica configured alike: %+v", joined)
	}
	twice := pool
	twice.Servers = append(twice.Servers, &url.URL{Scheme: "http", Host: "camus-editorial-workers:8082"})
	if again := twice.Join(context.Background(), profile); len(again) != 1 {
		t.Errorf("each replica once: %d", len(again))
	}
	wrong := headless(map[string]string{"10.0.0.1:8082": alike.Listener.Addr().String()})
	wrong.Token = "another"
	if got := wrong.Join(context.Background(), profile); len(got) != 0 {
		t.Errorf("without the token nobody works: %d", len(got))
	}

	ask := func(method, auth, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(context.Background(), method, alike.URL+workers.Path,
			strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}
	if code, _ := ask(http.MethodGet, "", ""); code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", code)
	}
	if code, body := ask(http.MethodPost, token, `{"root":"abc","path":"/sites/demo/a.jpg","profile":"other"}`); code !=
		http.StatusConflict || !strings.Contains(body, "configured otherwise") {
		t.Errorf("a job of a leader configured otherwise: %d %s", code, body)
	}
	if code, _ := ask(http.MethodPost, token, `{"path":"/sites/demo/a.jpg"}`); code != http.StatusBadRequest {
		t.Errorf("a job without a release: %d", code)
	}
}

// A variant goes over the wire as it is: its width, format, crop, fit and focal point.
func TestAVariantGoesOverTheWireWhole(t *testing.T) {
	for _, spec := range []media.Spec{
		{Width: 640, Format: "avif", Ratio: media.Ratio{W: 16, H: 9}, Focus: media.Focus{X: 40, Y: 30}},
		{Format: "webp", Ratio: media.Ratio{W: 1, H: 1}, Contain: true},
		{Width: 320, Format: "jpeg"},
	} {
		data, err := json.Marshal(workers.SpecOf(spec))
		if err != nil {
			t.Fatal(err)
		}
		var back workers.Spec
		if err := json.Unmarshal(data, &back); err != nil || back.Media() != spec || back.Media().Name() != spec.Name() {
			t.Errorf("%s: %s → %+v %v", spec.Name(), data, back.Media(), err)
		}
	}
}

// A replica whose store fails says so: the leader makes that variant itself.
func TestAReplicaSaysWhenItCannotStoreAVariant(t *testing.T) {
	src, sites := photos(t, 1)
	dir := t.TempDir()
	release, _ := publishWith(t, dir, src, sites, nil)
	server := httptest.NewServer(workers.Handler(token, &workers.Worker{
		Store: failingStore{store(t, dir)}, Variants: variants(t, media.Config{}), Replica: "voll", Log: quiet,
	}))
	t.Cleanup(server.Close)
	address, _ := url.Parse(server.URL)
	pool := &workers.Pool{Servers: []*url.URL{address}, Token: token, Log: quiet}
	joined := pool.Join(context.Background(), variants(t, media.Config{}).Profile())
	if len(joined) != 1 {
		t.Fatalf("the replica: %d", len(joined))
	}
	version, err := publish.ReleaseDriverOf(store(t, dir), release, nil).Version(context.Background(),
		"/sites/demo/media/p0.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, err = joined[0].Make(context.Background(), release.Root, "/sites/demo/media/p0.jpg", version,
		media.Spec{Width: 64, Format: "jpeg"})
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "no room") {
		t.Errorf("the replica cannot store it: %v", err)
	}
	made, err := joined[0].Make(context.Background(), release.Root, "/sites/demo/media/missing.jpg", version,
		media.Spec{Width: 64, Format: "jpeg"})
	if err != nil || made.Blob != "" {
		t.Errorf("a file that is not there: the original is served: %+v %v", made, err)
	}
}

// failingStore is a release store that keeps no blob.
type failingStore struct{ publish.Store }

func (failingStore) PutBlob(context.Context, []byte) (string, error) {
	return "", errors.New("no room")
}
