package cachetag

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"testing"
)

// hashedHex is the first 12 hex digits of the SHA-256 of name, as a tag of Camus has them.
func hashedHex(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])[:12]
}

func TestTagsAreShortAndTheSameEverywhere(t *testing.T) {
	tag := regexp.MustCompile(`^camus-[0-9a-f]{12}$`)
	for _, got := range []string{File("/sites/demo/index.yaml"), Dir("/sites/demo"), Versions("demo", "/about")} {
		if !tag.MatchString(got) {
			t.Errorf("tag %q", got)
		}
	}
	if File("/sites/demo/x") == Dir("/sites/demo/x") || File("/sites/demo/x") == File("/sites/demo/y") {
		t.Error("a file and a folder of the same path, and two files, have different tags")
	}
	if File("/sites/demo/x") != "camus-"+hashedHex("f:/sites/demo/x") {
		t.Error("the tag of a file is the hash of what it names")
	}
	if Site("demo") != "camus-site-demo" || Every("demo") != "camus-site-demo-every" {
		t.Errorf("site: %s %s", Site("demo"), Every("demo"))
	}
	want := []string{File("/sites/demo/news/a.yaml"), Dir("/sites/demo/news")}
	slices.Sort(want)
	if got := Changed("/sites/demo/news/a.yaml", "/sites/demo/news/a.yaml"); !slices.Equal(got, want) {
		t.Errorf("changed: %v, want %v", got, want)
	}
}

func TestReadsNameWhatWasRead(t *testing.T) {
	var none *Reads
	none.File("/x") // a nil Reads notes nothing
	if got := none.Tags("demo", 8); !slices.Equal(got, []string{"camus-site-demo"}) {
		t.Fatalf("nothing read: %v", got)
	}

	reads := &Reads{}
	reads.File("/sites/demo/index.yaml")
	reads.File("/sites/demo/index.yaml")
	reads.File("/themes/aurora/page.gohtml") // a theme is not named: its change empties the site
	reads.Dir("/sites/demo/news")
	reads.Versions("demo", "/")
	got := reads.Tags("demo", 8)
	want := []string{File("/sites/demo/index.yaml"), Dir("/sites/demo/news"), Versions("demo", "/")}
	slices.Sort(want)
	if got[0] != "camus-site-demo" || !slices.Equal(got[1:], want) {
		t.Fatalf("tags: %v, want %v", got, want)
	}
}

func TestReadsFoldFilesIntoTheirFolders(t *testing.T) {
	reads := &Reads{}
	for _, file := range []string{"a", "b", "c", "d"} {
		reads.File("/sites/demo/news/" + file + ".yaml")
	}
	reads.File("/sites/demo/index.yaml")
	reads.File("/sites/demo/events/x.yaml")
	reads.File("/sites/demo/events/y.yaml")

	// room for all of them
	if got := reads.Tags("demo", 8); len(got) != 8 || !slices.Contains(got, File("/sites/demo/news/a.yaml")) {
		t.Fatalf("all: %v", got)
	}
	// the fullest folder first: the four articles become their folder
	got := reads.Tags("demo", 5)
	want := []string{
		Dir("/sites/demo/news"), File("/sites/demo/index.yaml"), File("/sites/demo/events/x.yaml"),
		File("/sites/demo/events/y.yaml"),
	}
	slices.Sort(want)
	if !slices.Equal(got[1:], want) {
		t.Fatalf("folded: %v, want %v", got, want)
	}
	// two folders folded
	got = reads.Tags("demo", 4)
	want = []string{Dir("/sites/demo/news"), Dir("/sites/demo/events"), File("/sites/demo/index.yaml")}
	slices.Sort(want)
	if !slices.Equal(got[1:], want) {
		t.Fatalf("folded twice: %v, want %v", got, want)
	}
	// too little room even so: every change of the site
	if got := reads.Tags("demo", 3); !slices.Equal(got, []string{Site("demo"), Every("demo")}) {
		t.Fatalf("too much: %v", got)
	}
}

func TestReadsOfOtherSources(t *testing.T) {
	if ReadsOf(nil) != nil || Unrecorded(nil) != nil {
		t.Fatal("a source that notes nothing")
	}
}
