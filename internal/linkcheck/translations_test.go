package linkcheck_test

import (
	"context"
	"errors"
	"testing"

	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The original of a translation is a reference like any other: it must exist (a folder without an index page will do
// for a folder), it cannot be deleted while a translation names it, and a link the index cannot use is reported.
func TestTheOriginalOfATranslation(t *testing.T) {
	ctx := context.Background()
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Root: "/sites/demo", Default: true, Languages: []string{"de", "en"}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	mem := resource.NewMem(nil)
	for resourcePath, content := range map[string]string{
		"/sites/demo/programm/2025/lesung.yaml":          "type: page\ntitle: Lesung\n",
		"/sites/demo/en/program/2025/_meta/_folder.yaml": "translation_of: ref:/programm/2025\n",
		"/sites/demo/en/program/2025/reading.yaml":       "type: page\ntitle: Reading\nmeta: {translation_of: ref:/programm/2025/lesung}\n",
		"/sites/demo/en/twice.yaml":                      "type: page\ntitle: Twice\nmeta: {translation_of: ref:/programm/2025/lesung}\n",
		"/sites/demo/en/gone.yaml":                       "type: page\ntitle: Gone\nmeta: {translation_of: ref:/gone}\n",
	} {
		_ = mem.Put(ctx, resourcePath, []byte(content))
	}
	rep, err := linkcheck.Check(ctx, mem, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Broken) != 1 || rep.Broken[0].Ref != "/gone" {
		t.Errorf("only the original that is not there is broken: %+v", rep.Broken)
	}
	if len(rep.Translations) != 1 || rep.Translations[0].Path != "/sites/demo/en/twice.yaml" || rep.OK() {
		t.Errorf("the second translation into English is reported once: %+v", rep.Translations)
	}
	guard := &linkcheck.Guard{RW: mem, Sites: reg}
	if err := guard.Delete(ctx, "/sites/demo/programm/2025/lesung.yaml"); !errors.Is(err, linkcheck.ErrReferenced) {
		t.Errorf("an original cannot be deleted while a translation names it: %v", err)
	}
}
