package model

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

// Metadata of files and folders. A page carries its metadata itself, in its section "meta". A media file (an image, a
// PDF, ...) or a folder cannot, so its metadata lie beside it in a folder "_meta", one file for each:
//
//	/media/sommerfest/buehne.jpg                    the file
//	/media/sommerfest/_meta/buehne.jpg.yaml         its metadata
//	/media/sommerfest/_meta/_folder.yaml            the metadata of the folder /media/sommerfest itself
//
// Such a file holds only the values ("tags: [Sommerfest, Bühne]"); which fields there are, the schema says (files.meta
// and folders.meta). One file for each means that a file and its metadata are published, restored, copied and moved
// together, and that two people working on neighboring files never get into each other's way. A folder carries its own
// metadata along when it moves. Like everything whose name starts with "_", the folder "_meta" is never served and
// never listed as content. A page has no entry there: its metadata are in the page.
const (
	MetaDir        = "_meta"
	FolderMetaFile = "_folder.yaml"
)

func isYAML(resourcePath string) bool {
	return strings.HasSuffix(resourcePath, ".yaml") || strings.HasSuffix(resourcePath, ".yml")
}

// IsMetaFile says whether a path holds the metadata of a file or a folder (a YAML file directly inside a folder
// "_meta").
func IsMetaFile(resourcePath string) bool {
	return isYAML(resourcePath) && path.Base(path.Dir(resourcePath)) == MetaDir
}

// InMeta says whether a path is a folder "_meta" or lies in one, in any spelling, which only refuses more: the metadata
// there change only with what they describe.
func InMeta(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.EqualFold(segment, MetaDir) {
			return true
		}
	}
	return false
}

// MetaFileOf returns where the metadata of the file at resourcePath lie.
func MetaFileOf(resourcePath string) string {
	return path.Join(path.Dir(resourcePath), MetaDir, path.Base(resourcePath)+".yaml")
}

// FolderMetaFileOf returns where the metadata of the folder dir itself lie.
func FolderMetaFileOf(dir string) string {
	return path.Join(dir, MetaDir, FolderMetaFile)
}

// MetaTranslations is the field of the metadata of a file that holds its texts in other languages: language → field →
// text. A page in such a language shows them instead (a description, a caption, a credit):
//
//	alt: Die Bühne im Sommer
//	translations:
//	  en: {alt: The stage in summer}
const MetaTranslations = "translations"

// MetaIn returns the texts of the metadata values in the language lang (see MetaTranslations): field → text, without
// the empty ones; nil when it has none in it.
func MetaIn(values map[string]any, lang string) map[string]any {
	var byLang map[string]any
	switch translations := values[MetaTranslations].(type) {
	case map[string]any:
		byLang, _ = asStringMap(translations[lang])
	case map[any]any:
		byLang, _ = asStringMap(translations[lang])
	}
	var out map[string]any
	for name, value := range byLang {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			if out == nil {
				out = map[string]any{}
			}
			out[name] = text
		}
	}
	return out
}

func asStringMap(value any) (map[string]any, bool) {
	switch value := value.(type) {
	case map[string]any:
		return value, true
	case map[any]any:
		out := make(map[string]any, len(value))
		for k, v := range value {
			out[fmt.Sprint(k)] = v
		}
		return out, true
	}
	return nil, false
}

// MetaSubject returns what the metadata file at metaPath describes: a file, or (folder=true) the folder around "_meta".
// ok=false: metaPath is no metadata file.
func MetaSubject(metaPath string) (subject string, folder, ok bool) {
	if !IsMetaFile(metaPath) {
		return "", false, false
	}
	dir := path.Dir(path.Dir(metaPath))
	name := path.Base(metaPath)
	if name == FolderMetaFile {
		return dir, true, true
	}
	return path.Join(dir, strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml")), false, true
}

// ParseMeta reads a metadata file: the values by name. An empty file holds no values.
func ParseMeta(resourcePath string, data []byte) (map[string]any, error) {
	var values map[string]any
	if err := yaml.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("%w: parse %s: %w", ErrInvalid, resourcePath, err)
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, nil
}

// SourceField is the field of the metadata of an image that names the image it was made from (in the image editor). It
// is a note of where the image comes from, not a use of the other one: it holds no reference the link check counts, so
// the original can still be deleted. Moving the original rewrites it like any reference.
const SourceField = "source"

// MetaRefs returns the internal references in metadata (deduplicated, sorted), like Model.Refs, without the source of
// an image (SourceField).
func MetaRefs(values map[string]any) []string {
	return (&Model{Meta: withoutSource(values)}).Refs()
}

// MetaLibRefs returns the references into the library in metadata, like Model.LibRefs, without the source of an image.
func MetaLibRefs(values map[string]any) []string {
	return (&Model{Meta: withoutSource(values)}).LibRefs()
}

func withoutSource(values map[string]any) map[string]any {
	if _, ok := values[SourceField]; !ok {
		return values
	}
	rest := make(map[string]any, len(values))
	for key, value := range values {
		if key != SourceField {
			rest[key] = value
		}
	}
	return rest
}

// Tags returns the list of tags in metadata (a page's "meta" or the metadata of a file or folder): the entries of
// "tags" that are text, trimmed, without empty ones and without repeats that differ only in case (the first spelling
// stays).
func Tags(values map[string]any) []string {
	list, _ := values["tags"].([]any)
	return NormalizeTags(list)
}

// NormalizeTags trims the tags, leaves out empty ones and anything that is not text, and keeps the first of several
// that differ only in case.
func NormalizeTags(list []any) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, item := range list {
		tag, ok := item.(string)
		tag = strings.TrimSpace(tag)
		if !ok || tag == "" || seen[strings.ToLower(tag)] {
			continue
		}
		seen[strings.ToLower(tag)] = true
		out = append(out, tag)
	}
	return out
}

// SortTags sorts tags alphabetically without regard to case.
func SortTags(tags []string) {
	sort.SliceStable(tags, func(i, j int) bool { return strings.ToLower(tags[i]) < strings.ToLower(tags[j]) })
}
