package server_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/render"
)

// A publish renders the pages as visitors who have not signed in get them, in each state until the end of its horizon:
// the live site sends those bytes, naming the version and its hash; the audit server shows the version that held at a
// time; the editorial server renders every page.
func TestTheLiveSiteSendsThePagesAsTheReleaseKeepsThem(t *testing.T) {
	env := newEnv(t)
	now := time.Now().Truncate(time.Second)
	env.write("sites/demo/events/soon.yaml", eventYAML("Over soon", now.Add(-time.Hour), now.Add(2*time.Hour)))
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })
	w := do(live, "GET", "/events", browser)
	asked := time.Now()
	from, until, err := render.ParseHTMLVersionName(w.Header().Get("X-Camus-HTML"))
	sum := sha256.Sum256(w.Body.Bytes())
	// the version begins with the publish, which may fall into a later second than now on a busy machine
	if err != nil || from.Before(now) || from.After(asked) || !until.Equal(now.Add(2*time.Hour).UTC()) ||
		w.Header().Get("X-Camus-HTML-SHA256") != hex.EncodeToString(sum[:]) || !strings.Contains(textOf(w), "Over soon") {
		t.Fatalf("the overview as the release keeps it: %v %v\n%s", w.Header(), err, textOf(w))
	}
	if w := do(env.handler("editorial"), "GET", "/events", asEditor); w.Code != 200 || w.Header().Get("X-Camus-HTML") != "" {
		t.Errorf("the editorial server renders the page: %d %v", w.Code, w.Header())
	}
	audit := env.handler("audit")
	later := do(audit, "GET", "/events?at="+url.QueryEscape(now.Add(3*time.Hour).Format(time.RFC3339)), asEditor)
	if later.Code != 200 || later.Header().Get("X-Camus-HTML") == w.Header().Get("X-Camus-HTML") ||
		strings.Contains(textOf(later), "Over soon") || !strings.Contains(textOf(later), "Events") {
		t.Errorf("the audit server after the end of the event: %d %v\n%s", later.Code, later.Header(), textOf(later))
	}
	then := do(audit, "GET", "/events?at="+url.QueryEscape(now.Add(time.Minute).Format(time.RFC3339)), asEditor)
	if then.Body.String() != w.Body.String() || then.Header().Get("X-Camus-HTML") != w.Header().Get("X-Camus-HTML") {
		t.Errorf("the audit server while it runs: %v\n%s", then.Header(), textOf(then))
	}
}

// Without the HTML in the releases (publish.html.enabled: false) the live servers render every page, as before.
func TestWithoutTheHTMLTheLiveSiteRendersEveryPage(t *testing.T) {
	env := newEnv(t)
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), "wait: 2m}") {
		t.Fatal("the configuration has no publish section to extend")
	}
	cfg = []byte(strings.Replace(string(cfg), "wait: 2m}", "wait: 2m, html: {enabled: false}}", 1))
	if err := os.WriteFile(env.cfgPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })
	if w := do(live, "GET", "/", browser); !strings.Contains(w.Body.String(), "Version 1") || w.Header().Get("X-Camus-HTML") != "" {
		t.Errorf("the live site renders the page: %v\n%s", w.Header(), w.Body)
	}
}
