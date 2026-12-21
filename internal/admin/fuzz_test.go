package admin

import (
	"regexp"
	"strings"
	"testing"
)

// safePath is what safeArchivePath makes of a name: segments of lower-case letters, digits, ".", "_" and "-".
var safePath = regexp.MustCompile(`^([a-z0-9._-]+(/[a-z0-9._-]+)*)?$`)

// FuzzSafeArchivePath makes the path of a file in an uploaded archive safe. Whatever the name is, the path is one of
// safe segments, none of them "." or "..", and stays as it is when made safe again.
func FuzzSafeArchivePath(f *testing.F) {
	for _, name := range []string{
		"Fotos/Bühne 2026/IMG_0001.JPG", `..\..\etc\passwd`, "/abs/./x/../y", "a//b/", "-..-/x", "\xff\xfe.png",
	} {
		f.Add(name)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got := safeArchivePath(name)
		if !safePath.MatchString(got) || safeArchivePath(got) != got {
			t.Fatalf("%q: %q", name, got)
		}
		for _, segment := range strings.Split(got, "/") {
			if segment == "." || segment == ".." {
				t.Fatalf("%q: %q", name, got)
			}
		}
	})
}
