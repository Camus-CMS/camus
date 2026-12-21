package render

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// The metadata of media files in templates (see files.meta in the core schema and docs/DAM.md): what an image is
// described with, its caption and its credit apply wherever a page says nothing of its own, and a file whose rights
// expired (expires) is left out like a missing one.

// FileMeta reads the metadata of the media file at the resource path full (they lie beside it, see model.MetaFileOf);
// nil when it has none or they cannot be read.
func FileMeta(ctx context.Context, src resource.Driver, full string) map[string]any {
	loaded, err := src.Get(ctx, model.MetaFileOf(full))
	if err != nil {
		return nil
	}
	values, err := model.ParseMeta(model.MetaFileOf(full), loaded.Data)
	if err != nil || len(values) == 0 {
		return nil
	}
	return values
}

// mediaMemo remembers the metadata of the media files one render looked at, so that a picture asked for its address,
// its sizes and its description reads them once. Shared with the embedded views of the render.
type mediaMemo struct {
	mu   sync.Mutex
	meta map[string]map[string]any
}

// fileMeta returns the metadata of the media file at the resource path full (nil: none).
func (e *Env) fileMeta(full string) map[string]any {
	memo := e.mediaMemo
	if memo == nil {
		return FileMeta(e.Ctx, e.Source, full)
	}
	memo.mu.Lock()
	values, known := memo.meta[full]
	memo.mu.Unlock()
	if known {
		return values
	}
	values = FileMeta(e.Ctx, e.Source, full)
	memo.mu.Lock()
	if memo.meta == nil {
		memo.meta = map[string]map[string]any{}
	}
	memo.meta[full] = values
	memo.mu.Unlock()
	return values
}

// usable says whether the media file at full may be shown at the time of the render: not once its rights expired
// (model.Expiry). Until then the page is valid only up to that point, so that a cached page loses the file in time.
func (e *Env) usable(full string) bool {
	until, ok := model.Expiry(e.fileMeta(full), e.Site.Location())
	if !ok {
		return true
	}
	if !e.clock().Before(until) {
		return false
	}
	e.bound(until)
	return true
}

// MediaMeta returns the metadata of a media file of the site ("ref:/media/stage.jpg"): alt, decorative, caption,
// credit, license, expires, tags and whatever a theme adds, its texts in the language of the page where it has them
// (model.MetaTranslations). Empty when it has none, when the file is missing or when it may no longer be shown.
func (e *Env) MediaMeta(target any) map[string]any {
	out := map[string]any{}
	_, full, ok := e.mediaRef(target)
	if !ok {
		return out
	}
	values := e.fileMeta(full)
	for name, value := range values {
		if name != model.MetaTranslations {
			out[name] = value
		}
	}
	for name, value := range model.MetaIn(values, e.language()) {
		out[name] = value
	}
	return out
}

// textOf turns a value of a field into a trimmed text ("" for nothing).
func textOf(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

// AltText returns the description of an image for its alt attribute: own (what the page gives it, e.g. image_alt) when
// it is not empty, else the description of the medium; "" when there is neither, or when the medium is marked as
// decoration.
func (e *Env) AltText(target, own any) string {
	if text := textOf(own); text != "" {
		return text
	}
	values := e.MediaMeta(target)
	if values["decorative"] == true {
		return ""
	}
	return textOf(values["alt"])
}

// Caption returns the caption of an image: own (the page's) when it is not empty, else the caption of the medium.
func (e *Env) Caption(target, own any) string {
	if text := textOf(own); text != "" {
		return text
	}
	return textOf(e.MediaMeta(target)["caption"])
}

// Credit returns how the maker of a media file is to be named ("Photo: Anna Berg"), "" when the medium says nothing.
func (e *Env) Credit(target any) string { return textOf(e.MediaMeta(target)["credit"]) }
