package model

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Expiry returns when a file may no longer be shown, by the field "expires" of its metadata: a date counts up to and
// including that day in the time zone loc (the file stops at the start of the next day), a point in time counts up to
// that point. ok=false: the metadata set no expiry (or one that cannot be read, which the check at publish time
// reports).
func Expiry(values map[string]any, loc *time.Location) (time.Time, bool) {
	raw, has := values["expires"]
	if !has || raw == nil || raw == "" {
		return time.Time{}, false
	}
	at, dateOnly, ok := ParseTime(raw, loc)
	if !ok {
		return time.Time{}, false
	}
	if dateOnly {
		y, m, d := at.Date()
		at = time.Date(y, m, d+1, 0, 0, 0, 0, at.Location())
	}
	return at, true
}

// MediaUse is a field of a model whose whole value is a reference to a file ("image: ref:/media/stage.jpg"), with the
// description the model gives the file beside it ("" when it gives none).
type MediaUse struct {
	Ref string // the referenced path, site-relative ("/media/stage.jpg"), or in the library
	// Library: the reference points into the library ("lib:/media/logo.svg"; see site.LibraryDir).
	Library bool
	Alt     string
	// Field is where the model holds it, as the editor names a field: "fields.image", "fields.elements.2.image",
	// "fields.gallery.0".
	Field string
}

// MediaUses returns the fields of a model (its fields, not its metadata) whose value is a reference on its own, each
// with the description beside it: "<field>_alt" beside "<field>" (image and image_alt, photo and photo_alt), and also
// "alt" beside "image" (an image element). A reference in an entry of a list has no description beside it. References
// inside running text (links) are not uses of this kind. Sorted by reference, those into the library last.
func (m *Model) MediaUses() []MediaUse {
	var out []MediaUse
	collectUses(m.Fields, "fields", &out)
	sort.SliceStable(out, func(i, j int) bool { // those of the site first, then those of the library
		if out[i].Library != out[j].Library {
			return !out[i].Library
		}
		if out[i].Ref != out[j].Ref {
			return out[i].Ref < out[j].Ref
		}
		return out[i].Field < out[j].Field
	})
	return out
}

// collectUses adds the uses in value, which the model holds at fieldPath.
func collectUses(value any, fieldPath string, out *[]MediaUse) {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if ref, library, ok := wholeRef(item); ok {
				alt := altBeside(key, func(k string) any { return value[k] })
				*out = append(*out, MediaUse{Ref: ref, Library: library, Alt: alt, Field: fieldPath + "." + key})
				continue
			}
			collectUses(item, fieldPath+"."+key, out)
		}
	case map[any]any:
		for key, item := range value {
			name, _ := key.(string)
			if ref, library, ok := wholeRef(item); ok && name != "" {
				alt := altBeside(name, func(k string) any { return value[k] })
				*out = append(*out, MediaUse{Ref: ref, Library: library, Alt: alt, Field: fieldPath + "." + name})
				continue
			}
			collectUses(item, fieldPath+"."+name, out)
		}
	case []any:
		for index, item := range value {
			itemPath := fieldPath + "." + strconv.Itoa(index)
			if ref, library, ok := wholeRef(item); ok {
				*out = append(*out, MediaUse{Ref: ref, Library: library, Field: itemPath})
				continue
			}
			collectUses(item, itemPath, out)
		}
	}
}

// wholeRef reports whether a value is a reference and nothing else ("ref:/media/a.jpg", or "lib:/media/a.jpg" into the
// library), and returns its path.
func wholeRef(value any) (ref string, library, ok bool) {
	text, isText := value.(string)
	text = strings.TrimSpace(text)
	if !isText || strings.ContainsAny(text, " \t\n") {
		return "", false, false
	}
	switch {
	case strings.HasPrefix(text, "ref:/"):
		ref, _, _ = strings.Cut(strings.TrimPrefix(text, "ref:"), "#")
		return ref, false, true
	case strings.HasPrefix(text, LibPrefix+"/"):
		ref, _, _ = strings.Cut(strings.TrimPrefix(text, LibPrefix), "#")
		return ref, true, true
	}
	return "", false, false
}

// altBeside returns the description a map gives the reference under key: "<key>_alt", or for "image" also "alt".
func altBeside(key string, get func(string) any) string {
	names := []string{key + "_alt"}
	if key == "image" {
		names = append(names, "alt")
	}
	for _, name := range names {
		if text, ok := get(name).(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
