package theme_test

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/theme"
)

// FuzzReadZip reads what may be uploaded as the ZIP of a package, and loads it as a trial. Whatever it is, it is
// refused as invalid, or its files lie inside the package and within the limits; loading them refuses them as
// invalid, or gives the package.
func FuzzReadZip(f *testing.F) {
	lim := theme.ZipLimits{MaxFiles: 50, MaxTotal: 1 << 20, MaxFile: 256 << 10}
	kinds := []theme.Kind{"", theme.KindTheme, theme.KindExtension}
	f.Add(makeZip(nil, map[string]string{
		"paper-main/theme.yaml": okManifest, "paper-main/templates/default.full.gohtml": "{{ .Model.Title }}",
		"paper-main/.git/config": "hidden", "__MACOSX/paper-main/._theme.yaml": "resource fork",
	}, nil), uint8(1))
	f.Add(makeZip(nil, map[string]string{
		"extension.yaml": "title: Club\nversion: 1.2.0\nlicense: MIT\nicon: icon.svg\n", "icon.svg": "<svg/>",
		"themes/green/theme.yaml": okManifest, "themes/green/templates/default.full.gohtml": "{{ if }}",
	}, nil), uint8(0))
	f.Add(makeZip(nil, map[string]string{"../evil": "x", "theme.yaml": okManifest}, nil), uint8(1))
	f.Fuzz(func(t *testing.T, data []byte, asked uint8) {
		kind, files, err := theme.ReadZip(data, lim, kinds[int(asked)%len(kinds)])
		if err != nil {
			if !errors.Is(err, theme.ErrInvalid) {
				t.Fatalf("refused otherwise than as invalid: %v", err)
			}
			return
		}
		var total int64
		for name, content := range files {
			if name != path.Clean(name) || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") ||
				strings.ContainsAny(name, "\\\x00") || int64(len(content)) > lim.MaxFile {
				t.Fatalf("a file %q of %d bytes", name, len(content))
			}
			total += int64(len(content))
		}
		if len(files) > lim.MaxFiles || total > lim.MaxTotal {
			t.Fatalf("%d files of %d bytes", len(files), total)
		}
		_, err = theme.LoadPackage(context.Background(), kind, "fuzz", files)
		if err != nil && !errors.Is(err, theme.ErrInvalid) {
			t.Fatalf("loaded, refused otherwise than as invalid: %v", err)
		}
	})
}
