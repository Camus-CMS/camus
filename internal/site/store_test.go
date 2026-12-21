package site

import (
	"context"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
)

func TestLoadReadsTheSiteStore(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(map[string][]byte{
		"/site-store/blog.yaml":   []byte("hosts: [Blog.example.org, \"*.blog.example.org\"]\ntimezone: Europe/Berlin\n"),
		"/site-store/demo.yaml":   []byte("hosts: [demo.example.org]\ndefault: true\nroot: /sites/start\n"),
		"/site-store/empty.yaml":  []byte(""),
		"/site-store/old.yml":     []byte("hosts: [old.example.org]\n"),
		"/site-store/Big.yaml":    []byte("hosts: [big.example.org]\n"),
		"/site-store/typo.yaml":   []byte("host: [typo.example.org]\n"),
		"/site-store/second.yaml": []byte("hosts: [blog.example.org, second.example.org, \"a b\"]\ndefault: true\n"),
		"/site-store/README.md":   []byte("not a site"),
		"/site-store/..data/x":    []byte("a mounted ConfigMap"),
		"/sites/blog/index.yaml":  []byte("type: page\ntitle: Blog\n"),
		"/sites/start/index.yaml": []byte("type: page\ntitle: Start\n"),
	})
	reg, err := Load(ctx, store, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range reg.Sites() {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, ","); got != "demo,blog,empty,second" {
		t.Errorf("the default site first, then by name; the unusable ones left out: %s", got)
	}
	demo, blog, second := reg.Site("demo"), reg.Site("blog"), reg.Site("second")
	if demo.Root != "/sites/start" || !demo.Default || blog.Root != "/sites/blog" || blog.Location().String() != "Europe/Berlin" || reg.Site("empty").Root != "/sites/empty" {
		t.Errorf("sites: %+v %+v", demo, blog)
	}
	if second.Default || strings.Join(second.Hosts, ",") != "second.example.org" {
		t.Errorf("the later site loses the host and the default: %+v", second)
	}
	var problems []string
	for _, p := range reg.Problems() {
		problems = append(problems, p.String())
	}
	for _, want := range []string{
		"site old: /site-store/old.yml is not read", `site Big: invalid name "Big"`, "site typo: /site-store/typo.yaml:",
		"site second: the host blog.example.org belongs to the site blog already", `site second: invalid host "a b"`, "site second: only one default site is possible, and it is demo",
	} {
		if !strings.Contains(strings.Join(problems, "\n"), want) {
			t.Errorf("problem %q is missing in %q", want, problems)
		}
	}
	if len(problems) != 6 {
		t.Errorf("six problems: %q", problems)
	}
	if r, err := Load(ctx, resource.NewMem(nil), false); err != nil || len(r.Sites()) != 0 || len(r.Problems()) != 0 {
		t.Errorf("no store, no sites: %v %v", r, err)
	}
}

func TestADefinitionIsWrittenWithoutItsDefaults(t *testing.T) {
	d := DefinitionOf(&Site{Name: "blog", Hosts: []string{"blog.example.org"}, Root: "/sites/blog", Timezone: "Europe/Berlin"})
	data, err := d.Marshal()
	if err != nil || string(data) != "hosts: [blog.example.org]\ntimezone: Europe/Berlin\n" {
		t.Errorf("%q %v", data, err)
	}
	if d := DefinitionOf(&Site{Name: "blog", Root: "/sites/anders"}); d.Root != "/sites/anders" {
		t.Errorf("a root elsewhere is named: %+v", d)
	}
	back, err := ParseDefinition(data)
	if err != nil || back.Site("blog").Root != "/sites/blog" {
		t.Errorf("read back: %+v %v", back, err)
	}
	if NameOf("/site-store/blog.yaml") != "blog" || NameOf("/site-store/x/blog.yaml") != "" || NameOf("/sites/blog.yaml") != "" {
		t.Error("NameOf")
	}
	for host, want := range map[string]bool{
		"blog.example.org": true, "*.example.org": true, "localhost": true, "127.0.0.1": true, "::1": true, "xn--bcher-kva.example": true,
		"": false, "blog.example.org:8080": false, "a b": false, "-x.example": false, "*": false, "*.": false, "bücher.example": false,
	} {
		if ValidHost(host) != want {
			t.Errorf("ValidHost(%q) != %v", host, want)
		}
	}
	if _, err := NewRegistry([]Site{{Name: "x", Root: "/etc"}}, false); err == nil || !strings.Contains(err.Error(), "a folder under /sites") {
		t.Errorf("a root outside /sites: %v", err)
	}
}

func TestTheWatcherNoticesChangesFromOutside(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(map[string][]byte{"/site-store/a.yaml": []byte("hosts: [a.test]\n")})
	watcher, err := NewWatcher(ctx, store, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := watcher.Registry()
	if before.Site("a") == nil {
		t.Fatal("a")
	}
	if err := watcher.Reload(ctx); err != nil || watcher.Registry() != before {
		t.Error("an unchanged store is not read again")
	}
	_ = store.Put(ctx, "/site-store/b.yaml", []byte("hosts: [b.test]\n"))
	_ = watcher.Reload(ctx)
	if watcher.Registry().Site("b") == nil {
		t.Error("a new file is noticed")
	}
	_ = store.Put(ctx, "/site-store/a.yaml", []byte("hosts: [a.test]\ndisabled: true\n"))
	_ = watcher.Reload(ctx)
	if !watcher.Registry().Site("a").Disabled {
		t.Error("a changed file is noticed")
	}
	_ = store.Delete(ctx, "/site-store/b.yaml")
	_ = watcher.Reload(ctx)
	if watcher.Registry().Site("b") != nil {
		t.Error("a removed file is noticed")
	}
}
