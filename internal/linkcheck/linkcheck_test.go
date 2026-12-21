package linkcheck_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func setup(t *testing.T, files map[string]string) (*linkcheck.Guard, *site.Registry, *resource.Mem) {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	m := resource.NewMem(nil)
	for p, c := range files {
		_ = m.Put(context.Background(), p, []byte(c))
	}
	return &linkcheck.Guard{RW: m, Sites: reg}, reg, m
}

func TestMediaReferences(t *testing.T) {
	ctx := context.Background()
	guard, reg, mem := setup(t, map[string]string{
		"/sites/demo/index.yaml":       "type: page\ntitle: A\nfields: {image: 'ref:/media/logo.png', body: 'File ref:/media/empty.pdf.'}\n",
		"/sites/demo/media/logo.png":   "png",
		"/sites/demo/media/other.png":  "png",
		"/sites/demo/media/sub/x.yaml": "type: page\ntitle: Model in the media folder\n",
	})
	rep, err := linkcheck.Check(ctx, mem, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Broken) != 1 || rep.Broken[0].Ref != "/media/empty.pdf" {
		t.Fatalf("only the missing file must be reported: %+v", rep.Broken)
	}

	// A referenced file is protected, an unreferenced one is not.
	var re *linkcheck.ReferencedError
	if err := guard.Delete(ctx, "/sites/demo/media/logo.png"); !errors.As(err, &re) || re.From[0] != "/sites/demo/index.yaml" {
		t.Errorf("referenced media must not be deletable: %v", err)
	}
	if err := guard.Delete(ctx, "/sites/demo/media/other.png"); err != nil {
		t.Errorf("unreferenced media can be deleted: %v", err)
	}
	// Directories and models as a media target do not count.
	_ = mem.Put(ctx, "/sites/demo/index.yaml", []byte("type: page\ntitle: A\nfields: {a: 'ref:/media', b: 'ref:/media/sub/x.yaml'}\n"))
	rep, _ = linkcheck.Check(ctx, mem, reg)
	if len(rep.Broken) != 2 {
		t.Errorf("a directory or a raw model file is no valid media reference: %+v", rep.Broken)
	}
}

// Links names each reference of a site that leads somewhere there, with what it leads to: a page, its folder page, a
// file; not one that leads nowhere, nor one into the library or of another site.
func TestLinksLeadSomewhere(t *testing.T) {
	ctx := context.Background()
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Root: "/sites/demo", Default: true}, {Name: "blog", Root: "/sites/blog"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	mem := resource.NewMem(nil)
	for resourcePath, content := range map[string]string{
		"/sites/demo/index.yaml": "type: page\ntitle: Start\nfields: {body: 'See [Festival](ref:/festival) and " +
			"[Poster](ref:/festival/poster.pdf), [gone](ref:/gone), lib:/logo.svg, [Start](ref:/)'}\n",
		"/sites/demo/festival/index.yaml":            "type: page\ntitle: Festival\n",
		"/sites/demo/festival/poster.pdf":            "%PDF",
		"/sites/demo/festival/_meta/poster.pdf.yaml": "credit: 'ref:/'\n",
		"/sites/blog/index.yaml":                     "type: page\ntitle: Blog\nfields: {body: 'ref:/festival'}\n",
		"/library/logo.svg":                          "<svg/>",
	} {
		_ = mem.Put(ctx, resourcePath, []byte(content))
	}
	index, err := linkcheck.BuildIndex(ctx, mem, reg)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, link := range index.Links(reg.Site("demo")) {
		got = append(got, link.From+" "+link.Ref+" → "+link.To)
	}
	want := []string{
		"/sites/demo/festival/_meta/poster.pdf.yaml / → /sites/demo/index.yaml",
		"/sites/demo/index.yaml /festival → /sites/demo/festival/index.yaml",
		"/sites/demo/index.yaml /festival/poster.pdf → /sites/demo/festival/poster.pdf",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the links of the site:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
