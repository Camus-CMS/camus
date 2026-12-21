// Package model defines the content model. A resource file (YAML)
// contains exactly one model; how it is displayed is decided only by the
// pipeline (Dispatcher: view, Render: handler).
package model

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

// ErrInvalid marks models that cannot be read (broken YAML, missing type).
var ErrInvalid = errors.New("invalid model")

// Model is a page or another piece of content, as a YAML file holds it.
type Model struct {
	Path   string         `yaml:"-"                json:"path"`
	Type   string         `yaml:"type"             json:"type"`
	Title  string         `yaml:"title"            json:"title"`
	Meta   map[string]any `yaml:"meta,omitempty"   json:"meta,omitempty"`
	Fields map[string]any `yaml:"fields,omitempty" json:"fields,omitempty"`
	// Series is set on one date of a recurring event (see Repeat), as a list shows it: a copy of the event with the
	// start and the end of that date in its fields, and Series the event itself; Occurrence is then that date, with
	// what a change made of it (Span.Cancelled, Span.Was). nil for a model read from a file.
	Series     *Model `yaml:"-" json:"-"`
	Occurrence *Span  `yaml:"-" json:"-"`
}

// Parse reads the model at path from data; a model that cannot be read is ErrInvalid.
func Parse(path string, data []byte) (*Model, error) {
	var pageModel Model
	if err := yaml.Unmarshal(data, &pageModel); err != nil {
		return nil, fmt.Errorf("%w: parse %s: %w", ErrInvalid, path, err)
	}
	if pageModel.Type == "" {
		return nil, fmt.Errorf("%w: %s: field \"type\" is required", ErrInvalid, path)
	}
	pageModel.Path = path
	return &pageModel, nil
}

// IsModelFile says whether a path is treated as a model (YAML). The metadata of a file or folder are YAML too, but no
// model (see IsMetaFile).
func IsModelFile(resourcePath string) bool {
	return isYAML(resourcePath) && !IsMetaFile(resourcePath)
}

// IsRecord says whether a page lies, at its path in the site (rel, "/_venues/hall.yaml"), in a folder whose name
// starts with "_": a record, data for the pages that name it in a reference, which is never delivered itself. A file
// whose own name starts with "_" (the settings of the site, its navigation) is none, nor the metadata in "_meta", nor
// anything under a name that starts with "." (never published).
func IsRecord(rel string) bool {
	dir, name := path.Split(rel)
	if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
		return false
	}
	record := false
	for _, segment := range strings.Split(dir, "/") {
		switch {
		case strings.HasPrefix(segment, ".") || segment == MetaDir:
			return false
		case strings.HasPrefix(segment, "_"):
			record = true
		}
	}
	return record
}

// Internal references are written as "ref:/path/to/model" inside any string values
// (fields, meta, running text). Paths are site-relative content paths.
var refRe = regexp.MustCompile(`ref:(/[A-Za-z0-9_\-./~%]*)`)

// References into the library (see site.LibraryDir), which every site can use, are written as "lib:/media/logo.svg":
// paths relative to the library.
var libRe = regexp.MustCompile(`\blib:(/[A-Za-z0-9_\-./~%]*)`)

// LibPrefix starts a reference into the library.
const LibPrefix = "lib:"

// TranslationField is the field of the metadata of a page (and of a folder) that names the original it translates, as
// a reference (see package translation).
const TranslationField = "translation_of"

// IsTranslation says whether the page names an original it translates. It shows the fields it shares with it as the
// original has them, so they are not its own to check.
func (m *Model) IsTranslation() bool {
	link, _ := m.Meta[TranslationField].(string)
	return strings.TrimSpace(link) != ""
}

// ParseRef splits "ref:/news/x", or a plain content path "/news/x", into the path.
func ParseRef(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimPrefix(ref, "ref:")
	if !strings.HasPrefix(ref, "/") {
		return "", false
	}
	return ref, true
}

// ParseLibRef splits a reference into the library ("lib:/media/logo.svg") into its path in the library.
func ParseLibRef(ref string) (string, bool) {
	ref, ok := strings.CutPrefix(strings.TrimSpace(ref), LibPrefix)
	if !ok || !strings.HasPrefix(ref, "/") {
		return "", false
	}
	return ref, true
}

// ReplaceRefs rewrites every "ref:/path" in text. For each reference found, replace receives the referenced content
// path (a trailing dot, as in a sentence ending in "ref:/news/a.", is not part of it) and returns the new path, or
// false to leave the reference alone. It returns the new text and the number of references that were replaced. It uses
// the same pattern as Refs, so everything the link check sees as a reference can be rewritten, and nothing else.
func ReplaceRefs(text string, replace func(contentPath string) (string, bool)) (string, int) {
	return replaceWith(refRe, "ref:", text, replace)
}

// ReplaceLibRefs rewrites every reference into the library ("lib:/path") in text, as ReplaceRefs does with "ref:/path".
func ReplaceLibRefs(text string, replace func(libraryPath string) (string, bool)) (string, int) {
	return replaceWith(libRe, LibPrefix, text, replace)
}

func replaceWith(pattern *regexp.Regexp, prefix, text string, replace func(string) (string, bool)) (string, int) {
	replaced := 0
	out := pattern.ReplaceAllStringFunc(text, func(match string) string {
		referenced := pattern.FindStringSubmatch(match)[1]
		contentPath := strings.TrimRight(referenced, ".")
		trailingDots := referenced[len(contentPath):]
		if contentPath == "" {
			contentPath = "/"
		}
		newPath, ok := replace(contentPath)
		if !ok {
			return match
		}
		replaced++
		return prefix + newPath + trailingDots
	})
	return out, replaced
}

// Refs returns all internal references of the model (deduplicated, sorted).
func (m *Model) Refs() []string { return m.collect(refRe) }

// LibRefs returns all references of the model into the library (paths in the library, deduplicated, sorted).
func (m *Model) LibRefs() []string { return m.collect(libRe) }

func (m *Model) collect(pattern *regexp.Regexp) []string {
	set := map[string]struct{}{}
	collect := func(s string) {
		for _, sm := range pattern.FindAllStringSubmatch(s, -1) {
			r := strings.TrimRight(sm[1], ".")
			if r == "" {
				r = "/"
			}
			set[r] = struct{}{}
		}
	}
	collect(m.Title)
	walkStrings(m.Meta, collect)
	walkStrings(m.Fields, collect)
	out := make([]string, 0, len(set))
	for r := range set {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// WalkStrings calls fn with every string in a value of a model (its fields, its metadata), however deeply it is nested.
func WalkStrings(value any, fn func(string)) { walkStrings(value, fn) }

func walkStrings(value any, fn func(string)) {
	switch value := value.(type) {
	case string:
		fn(value)
	case map[string]any:
		for _, x := range value {
			walkStrings(x, fn)
		}
	case map[any]any:
		for _, x := range value {
			walkStrings(x, fn)
		}
	case []any:
		for _, x := range value {
			walkStrings(x, fn)
		}
	}
}
