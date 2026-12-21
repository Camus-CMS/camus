package render

import (
	"fmt"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/resource"
)

// FileInfo describes a media file for a link to download it, which should say what it leads to: its name, its kind and
// its size.
type FileInfo struct {
	Name  string // the name of the file, "anmeldung.pdf"
	Kind  string // its extension as it is spoken of, "PDF"; "" for a file without one
	Size  string // its size in the language of the page, "24 KB", "1,2 MB"
	Bytes int64
}

// File describes a media file of the site ("ref:/media/forms/anmeldung.pdf") for a link to download it; nil when the
// file is missing or may no longer be shown:
//
//	{{with .Env.File $ref}}<a href="{{$.Env.MediaURL $ref}}" download>{{.Name}} ({{.Kind}}, {{.Size}})</a>{{end}}
func (e *Env) File(target any) *FileInfo {
	cp, full, ok := e.mediaRef(target)
	if !ok {
		return nil
	}
	stat, err := resource.StatOf(e.Ctx, e.Source, full)
	if err != nil {
		return nil
	}
	name := path.Base(cp)
	return &FileInfo{
		Name:  name,
		Kind:  strings.ToUpper(strings.TrimPrefix(path.Ext(name), ".")),
		Size:  e.formats().Number(fileSize(stat.Size)),
		Bytes: stat.Size,
	}
}

// fileSize writes a size as people read it: in bytes, in whole kilobytes (rounded up: a small file is not "0 KB") or in
// megabytes with one decimal, with a decimal point (see langpack.Formats.Number).
func fileSize(bytes int64) string {
	const kilo, mega = 1024, 1024 * 1024
	switch {
	case bytes < kilo:
		return fmt.Sprintf("%d B", bytes)
	case bytes < mega:
		return fmt.Sprintf("%d KB", (bytes+kilo-1)/kilo)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/mega)
}
