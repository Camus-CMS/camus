package server_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	releases "github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/server"
)

// keySealer seals with a key: a seal names the activation and the trees of its release.
type keySealer struct{ key string }

func (s keySealer) seal(activation releases.Activation, release *releases.Release) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		s.key, activation.ReleaseID, activation.At.UTC().Format(time.RFC3339Nano), release.Root, release.Variants,
		release.Search, release.HTML,
	}, "|")))
	return hex.EncodeToString(sum[:])
}

func (s keySealer) Seal(_ context.Context, activation releases.Activation, release *releases.Release) (string, error) {
	return s.seal(activation, release), nil
}

func (s keySealer) Check(_ context.Context, activation releases.Activation, release *releases.Release) error {
	if activation.Seal != s.seal(activation, release) {
		return errors.New("the seal does not fit")
	}
	return nil
}

// sealWith makes the servers built from now on seal with key.
func sealWith(t *testing.T, key string) {
	server.UseSealer(t, func(context.Context, *config.Config, audit.Recorder) (releases.Sealer, error) {
		return keySealer{key}, nil
	})
}

// With a sealer, the editorial server seals every activation, and a live server switches only to one whose seal fits
// it and its release, never back to an earlier one: whoever can write the release store but has not the key makes no
// other release live, nor changes the one that is.
func TestTheLiveServersServeOnlySealedReleases(t *testing.T) {
	sealWith(t, "key")
	env := newEnv(t)
	version := func(n int) {
		t.Helper()
		env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, fmt.Sprintf("Version %d", n)))
		if err := env.publishAll(); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(live, want string) func() bool {
		return func() bool { return strings.Contains(textOf(do(env.handler(live), "GET", "/")), want) }
	}
	version(1)
	store, err := releases.NewFSStore(env.releases)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Active(t.Context())
	if err != nil || first.Seal == "" {
		t.Fatalf("the activation is not sealed: %+v %v", first, err)
	}
	live := env.handler("live")
	serves := func(want string) func() bool {
		return func() bool { return strings.Contains(textOf(do(live, "GET", "/")), want) }
	}
	eventually(t, "the live server serves the release", serves("Version 1"))

	sealWith(t, "another key") // an editorial server with another key
	version(2)
	time.Sleep(200 * time.Millisecond) // ten looks of the live server
	if !serves("Version 1")() {
		t.Fatalf("a release sealed with another key is served: %s", textOf(do(live, "GET", "/")))
	}

	// an editorial server with the key builds on no release whose seal does not check, until one that does is live again
	sealWith(t, "key")
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 3"))
	if w := do(env.handler("editorial"), "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 409 {
		t.Errorf("a publish on a release sealed with another key: %d %s", w.Code, w.Body)
	}
	rollback := "/_camus/api/releases/" + first.ReleaseID + "/activate"
	if w := do(env.handler("editorial"), "POST", rollback, `{}`, asAdmin); w.Code != 200 {
		t.Fatalf("the first release made live again: %d %s", w.Code, w.Body)
	}
	version(3)
	eventually(t, "the live server serves the next release", serves("Version 3"))
	third, err := store.Active(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	line, err := json.Marshal(first) // the first activation put back
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.releases, "ACTIVE"), line, 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !serves("Version 3")() {
		t.Fatalf("an earlier activation put back is served: %s", textOf(do(live, "GET", "/")))
	}
	// one that starts now serves nothing yet: the last activation of the history stands in for it
	started := env.handler("live")
	if !strings.Contains(textOf(do(started, "GET", "/")), "Version 3") ||
		do(started, "GET", "/-/readyz").Code != 200 {
		t.Fatalf("a live server that starts serves an earlier activation put back: %s",
			textOf(do(started, "GET", "/")))
	}

	// the release that is live changed in the store: another one's trees under its name
	release, err := store.GetRelease(t.Context(), third.ReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.GetRelease(t.Context(), first.ReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	release.Root, release.HTML = other.Root, other.HTML
	data, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.releases, "releases", release.ID+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	line, err = json.Marshal(third)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.releases, "ACTIVE"), line, 0o644); err != nil {
		t.Fatal(err)
	}
	if shows("live", "Version 1")() || do(env.handler("live"), "GET", "/-/readyz").Code == 200 {
		t.Error("a live server that starts serves a release changed in the store")
	}
}

// With a sealer, the editorial server builds a release only on what the live servers serve: whoever can write the
// release store but has not the key changes the release that is live there, or puts an earlier one back, and the next
// publish takes none of it into the release it seals, neither the content of the sites it leaves as they are nor the
// HTML it carries over.
func TestTheEditorialServerBuildsOnlyOnWhatTheLiveServersServe(t *testing.T) {
	sealWith(t, "key")
	env := newEnv(t)
	ctx := t.Context()
	store, err := releases.NewFSStore(env.releases)
	if err != nil {
		t.Fatal(err)
	}
	active := func() *releases.Activation {
		t.Helper()
		activation, err := store.Active(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return activation
	}
	editorial := env.handler("editorial")
	publish := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		before, _ := store.Active(ctx)
		w := do(editorial, "POST", "/_camus/api/publish", body, asAdmin)
		if w.Code == 201 {
			eventually(t, "the release goes live", func() bool {
				after, err := store.Active(ctx)
				return err == nil && (before == nil || !after.Is(before))
			})
		}
		return w
	}
	pastCamus := func(name string, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(env.releases, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if w := publish(`{}`); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	first := active()
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"))
	if w := publish(`{}`); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	second := active()
	env.write("sites/blog/index.yaml", "type: page\ntitle: The news of the blog\n")

	// the release that is live changed in the store: the first one's trees under its name
	intact, err := store.GetRelease(ctx, second.ReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	earlier, err := store.GetRelease(ctx, first.ReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	changed := *intact
	changed.Root, changed.HTML, changed.Search, changed.Variants = earlier.Root, earlier.HTML, earlier.Search,
		earlier.Variants
	changed.HTMLUntil = time.Time{}
	pastCamus("releases/"+second.ReleaseID+".json", &changed)
	if w := publish(`{"sites":["blog"]}`); w.Code != 409 || !strings.Contains(w.Body.String(), "seal") {
		t.Errorf("a publish on a release changed in the store: %d %s", w.Code, w.Body)
	}
	if now := active(); !now.Is(second) {
		t.Errorf("a release went live on the one changed in the store: %s", now.ReleaseID)
	}
	pastCamus("releases/"+second.ReleaseID+".json", intact)

	// the first activation put back: a publish builds on the second one, which the live servers serve on
	pastCamus("ACTIVE", first)
	if w := publish(`{"sites":["blog"]}`); w.Code != 201 {
		t.Fatalf("a publish on an activation put back: %d %s", w.Code, w.Body)
	}
	third := active()
	demo := do(editorial, "GET", "/_camus/api/releases/"+third.ReleaseID+"/files/sites/demo/index.yaml", asAdmin)
	if !strings.Contains(demo.Body.String(), "Version 2") {
		t.Errorf("the release is built on the activation put back: %s", demo.Body)
	}
	release, err := store.GetRelease(ctx, third.ReleaseID)
	if err != nil || release.Parent != second.ReleaseID {
		t.Errorf("the release is built on %+v: %v", release, err)
	}
	live := env.handler("live")
	eventually(t, "the live server shows the second version", func() bool {
		return strings.Contains(textOf(do(live, "GET", "/")), "Version 2")
	})
}

// The plugins hear of no earlier activation put back: neither while the editorial server runs, nor when it starts anew
// and has taken nothing yet, where the last activation of the history stands in for it. A plugin would tell the world
// that the release before is live again otherwise: its CDN, its job board.
func TestPluginsHearOfNoActivationPutBack(t *testing.T) {
	sealWith(t, "key")
	tp := &testPlugin{}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions]}}\n"+
		"plugin_data: {dir: %s}\n", tp.serve(t, ""), t.TempDir()))
	editorial := env.handler("editorial")
	version := func(number int) {
		t.Helper()
		env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, fmt.Sprintf("Version %d", number)))
		if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
		eventually(t, fmt.Sprintf("the event of version %d", number), func() bool { return len(tp.received()) == number })
	}
	version(1)
	store, err := releases.NewFSStore(env.releases)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Active(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	version(2)

	line, err := json.Marshal(first) // the first activation put back
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.releases, "ACTIVE"), line, 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // ten looks of the editorial server
	if got := len(tp.received()); got != 2 {
		t.Fatalf("the plugin heard of an activation put back: %d events", got)
	}
	env.handler("editorial") // one that starts anew
	time.Sleep(200 * time.Millisecond)
	if got := len(tp.received()); got != 2 {
		t.Fatalf("the plugin heard of an activation put back from an editorial server that started: %d events", got)
	}
}
