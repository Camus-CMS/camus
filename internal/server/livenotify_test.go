package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/certs/certstest"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// setLive replaces the section live of the configuration of env.
func setLive(t *testing.T, env *env, section string) {
	t.Helper()
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^live: \{.*\}$`)
	if !line.Match(cfg) {
		t.Fatal("the configuration has no live section to replace")
	}
	if err := os.WriteFile(env.cfgPath, line.ReplaceAll(cfg, []byte("live: "+section)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A command, camus user say, loads the configuration of a server without its secrets; a server that would use the
// token of the notices or of a plugin does not start without it.
func TestAServerDoesNotStartWithoutItsTokens(t *testing.T) {
	start := func(env *env, mode string) error {
		t.Helper()
		cfg, err := config.Load(env.cfgPath, mode)
		if err != nil {
			t.Fatalf("%s: the configuration does not load without the token: %v", mode, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		started, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			cancel()
			return err
		}
		t.Cleanup(func() { stop(cancel, started) })
		return nil
	}
	for _, test := range []struct{ what, mode, live, extra, want string }{
		{
			"a live server that hears", "live", `{notify: {listen: "127.0.0.1:0", token_env: CAMUS_TEST_UNSET}}`, "",
			"live.notify.token_env: the environment variable CAMUS_TEST_UNSET is empty or not set",
		},
		{
			"the editorial server that tells", "editorial",
			`{notify: {servers: ["http://127.0.0.1:1"], token_env: CAMUS_TEST_UNSET}}`, "",
			"live.notify.token_env: the environment variable CAMUS_TEST_UNSET is empty or not set",
		},
		{
			"the editorial server with a plugin", "editorial", "", "plugins: {cdn: {url: \"http://127.0.0.1:1\", " +
				"rights: [release, actions], token_env: CAMUS_TEST_UNSET}}\nplugin_data: {dir: %s}\n",
			"plugins.cdn: token_env: the environment variable CAMUS_TEST_UNSET is empty or not set",
		},
	} {
		env := newEnv(t)
		if test.live != "" {
			setLive(t, env, test.live)
		}
		if test.extra != "" {
			env.configure(fmt.Sprintf(test.extra, t.TempDir()))
		}
		if err := start(env, test.mode); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.what, err)
		}
	}
}

// The live server looks for a new release once an hour only, and serves every one that goes live at once all the
// same: the editorial server tells it, a rollback too. The plugins hear of a release as soon as it serves it, and the
// releases say so.
func TestTheEditorialServerTellsTheLiveServers(t *testing.T) {
	tp := &testPlugin{}
	t.Setenv("CAMUS_TEST_CDN_TOKEN", "s3cret")
	t.Setenv("CAMUS_TEST_NOTIFY", "n0tice")
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	setLive(t, env, `{poll_interval: 1h, notify: {listen: "127.0.0.1:0", token_env: CAMUS_TEST_NOTIFY}}`)
	live, ok := env.handler("live").(*server.Server)
	if !ok || live.Notices() == nil {
		t.Fatal("the live server hears of nothing")
	}
	setLive(t, env, fmt.Sprintf(`{poll_interval: 1h, notify: {servers: ["http://%s"], token_env: CAMUS_TEST_NOTIFY}}`,
		live.Notices()))
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions], token_env: CAMUS_TEST_CDN_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n",
		tp.serve(t, "s3cret"), t.TempDir()))
	ed := env.handler("editorial")

	serving := func() string { return do(live, "GET", "/").Header().Get("X-Camus-Release") }
	publish := func() string {
		t.Helper()
		w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin)
		var release struct{ ID string }
		if err := json.Unmarshal(w.Body.Bytes(), &release); err != nil || w.Code != 201 || release.ID == "" {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
		return release.ID
	}
	first := publish()
	eventually(t, "the live server serves the first release", func() bool { return serving() == first })
	// the plugin hears of it at once, not three times the hour later
	eventually(t, "the event of the first release", func() bool { return len(tp.received()) == 1 })

	type liveServers struct {
		Configured bool   `json:"configured"`
		Release    string `json:"release"`
		Served     bool   `json:"served"`
		Servers    []struct {
			Address, Release, Replica, Error string
		} `json:"servers"`
	}
	told := func() liveServers {
		var got liveServers
		decodeJSON(t, do(ed, "GET", "/_camus/api/live-servers", asEditor), &got)
		return got
	}
	got := told()
	if !got.Configured || !got.Served || got.Release != first || len(got.Servers) != 1 ||
		got.Servers[0].Release != first || got.Servers[0].Address != live.Notices().String() ||
		got.Servers[0].Replica == "" {
		t.Fatalf("the live servers: %+v", got)
	}

	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A, new\n")
	second := publish()
	eventually(t, "the live server serves the second release", func() bool { return serving() == second })
	eventually(t, "the event of the second release", func() bool { return len(tp.received()) == 2 })

	// a rollback goes to the live servers too
	if w := do(ed, "POST", "/_camus/api/releases/"+first+"/activate", `{}`, asAdmin); w.Code != 200 {
		t.Fatalf("rollback: %d %s", w.Code, w.Body)
	}
	eventually(t, "the live server serves the first release again", func() bool { return serving() == first })
	eventually(t, "the editorial server knows", func() bool { return told().Release == first && told().Served })
	// and the plugin hears of the rollback at once as well, not at the next look of the editorial server
	eventually(t, "the event of the rollback", func() bool { return len(tp.received()) == 3 })
}

// Over mutual TLS as well: the live server hears only an editorial server that shows a certificate of its CA, and the
// editorial server trusts the certificate of the live server of that CA alone.
func TestTheEditorialServerTellsTheLiveServersOverMutualTLS(t *testing.T) {
	t.Setenv("CAMUS_TEST_NOTIFY", "n0tice")
	dir, ca := t.TempDir(), certstest.NewCA(t, "Camus Test CA")
	caFile := ca.File(t, dir)
	liveCert, liveKey := ca.Issue(t, dir, "127.0.0.1")
	editorialCert, editorialKey := ca.Issue(t, dir, "camus-editorial")
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\n")
	setLive(t, env, fmt.Sprintf(`{poll_interval: 1h, notify: {listen: "127.0.0.1:0", token_env: CAMUS_TEST_NOTIFY, `+
		`tls: {cert: %q, key: %q, ca: %q}}}`, liveCert, liveKey, caFile))
	live, ok := env.handler("live").(*server.Server)
	if !ok || live.Notices() == nil {
		t.Fatal("the live server hears of nothing")
	}
	setLive(t, env, fmt.Sprintf(`{poll_interval: 1h, notify: {servers: ["https://%s"], token_env: CAMUS_TEST_NOTIFY, `+
		`tls: {cert: %q, key: %q, ca: %q}}}`, live.Notices(), editorialCert, editorialKey, caFile))
	ed := env.handler("editorial")

	w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin)
	var release struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &release); err != nil || w.Code != 201 || release.ID == "" {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the live server serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == release.ID
	})
	var told struct {
		Served  bool `json:"served"`
		Servers []struct{ Release, Error string }
	}
	eventually(t, "the editorial server knows", func() bool {
		decodeJSON(t, do(ed, "GET", "/_camus/api/live-servers", asEditor), &told)
		return told.Served
	})
	if len(told.Servers) != 1 || told.Servers[0].Release != release.ID || told.Servers[0].Error != "" {
		t.Fatalf("the live servers: %+v", told)
	}
}

// Without live.notify.servers the editorial server tells nobody, and says so.
func TestTheLiveServersLookThemselvesWithoutNotices(t *testing.T) {
	env := newEnv(t)
	var got struct {
		Configured bool `json:"configured"`
	}
	decodeJSON(t, do(env.handler("editorial"), "GET", "/_camus/api/live-servers", asEditor), &got)
	if got.Configured {
		t.Fatal("configured without servers")
	}
}
