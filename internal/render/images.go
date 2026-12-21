package render

import (
	"context"
	"html"
	"html/template"
	"io"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
)

// Image helpers for templates. They all return "" or nil if the image is missing or
// no variants are possible (SVG, PDF, variants switched off); then
// the original applies, and templates simply leave out optional parts.
//
// Most of them take an aspect ratio as a last, optional argument ("16:9", one of media.variants.ratios): the image is
// then cropped to it around its focal point (the field focus of its metadata, see media.Focus), or set whole into it on
// a blurred copy of itself when its metadata ask for that (the field whole) or it stands upright in a ratio that lies
// across and has no focal point (see media.WholeIn). A ratio that is not allowed, or that the image has already, leaves
// the image as it is.

// picked is an image a template asks for: where it lies, what it is, and the part of it that is shown.
type picked struct {
	cp, full, version string
	info              media.Info
	ratio             media.Ratio // zero: the whole image
	contain           bool        // the whole image set into the ratio, not cut to it (see media.Spec.Contain)
	focus             media.Focus
	size              media.Size // the size at full size: the crop, the whole image, or the area it is set into
}

// pick resolves an image of a template with the aspect ratio it is asked for in (ratio: none or one). ok=false: no
// variants for it (missing, no raster image, variants off); the original applies.
func (e *Env) pick(target any, ratio []string) (picked, bool) {
	cp, full, ok := e.mediaRef(target)
	vs := e.r.variants
	if !ok || !vs.Enabled() || !media.IsRaster(cp) {
		return picked{}, false
	}
	version := e.mediaVersion(full)
	imageInfo, err := vs.Info(e.Ctx, e.Source, full, version)
	if err != nil {
		return picked{}, false
	}
	meta := e.fileMeta(full)
	image := picked{
		cp: cp, full: full, version: version, info: imageInfo, focus: media.FocusOf(meta), size: imageInfo.Size,
	}
	if len(ratio) > 0 {
		if shape, allowed := vs.Ratio(ratio[0]); allowed {
			if media.WholeIn(meta, imageInfo.Size, shape) {
				if frame := shape.Contain(imageInfo.Size); frame != imageInfo.Size {
					image.ratio, image.contain, image.size = shape, true, frame
				}
			} else if crop := shape.Crop(imageInfo.Size); crop != imageInfo.Size {
				image.ratio, image.size = shape, crop
			}
		}
	}
	return image, true
}

// variantURL is the address of the variant of image with the width width (0: that of image.size) in the format format
// ("" chooses it by the browser). A render that collects the variants (see Renderer.Collect) announces it, for an
// address without a format in every format a browser may get.
func (e *Env) variantURL(image picked, width int, format string) string {
	var widthParam, ratioParam, fitParam, formatParam, value string
	if width > 0 {
		widthParam = "w=" + strconv.Itoa(width)
	}
	spec := media.Spec{Width: width, Format: format, Ratio: image.ratio, Contain: image.contain}
	version := image.version
	if !image.ratio.IsZero() {
		ratioParam = "ar=" + image.ratio.Param()
	}
	if spec.Cropped() {
		spec.Focus = image.focus
		version = media.CropVersion(image.version, image.focus)
	} else if spec.Contain {
		fitParam = "fit=contain"
	}
	if format != "" {
		formatParam = "fmt=" + format
	}
	if version != "" {
		value = "v=" + version
	}
	if e.useVariant != nil {
		formats := []string{format}
		if format == "" {
			formats = e.r.variants.AutoFormats(image.cp)
		}
		for _, spec.Format = range formats {
			e.useVariant(image.full, image.version, spec)
		}
	}
	return e.fileAddress(image.cp) + e.mediaQuery(widthParam, ratioParam, fitParam, formatParam, value)
}

// variantHolder is a source that holds image variants: a release (see publish.ReleaseDriver.OpenVariant).
type variantHolder interface {
	OpenVariant(ctx context.Context, siteName, resourcePath, version, name string) (*resource.File, error)
}

// Placeholder is what a page shows for an image while it loads (see media.Placeholder): its average color and a tiny
// copy of it, for a background stretched to the size of the image; nil where there is none (no raster image, variants
// off). For a template that writes its own markup; Picture puts it in with the option placeholder.
func (e *Env) Placeholder(target any) *media.Placeholder {
	image, ok := e.pick(target, nil)
	if !ok {
		return nil
	}
	return e.placeholderOf(image)
}

// placeholderOf is the placeholder of the image picked, or nil: the one the release holds, else one the variants
// service makes, except in a release on a live server, which converts nothing. A render that collects the variants
// announces it, so that the release gets it as well (see publish/variants.go).
func (e *Env) placeholderOf(image picked) *media.Placeholder {
	spec := media.Spec{Format: media.FormatPlaceholder}
	if e.useVariant != nil {
		e.useVariant(image.full, image.version, spec)
	}
	if held, ok := e.Source.(variantHolder); ok && image.version != "" && e.Site != nil {
		if file, err := held.OpenVariant(e.Ctx, e.Site.Name, image.full, image.version, spec.Name()); err == nil {
			data, err := io.ReadAll(file)
			_ = file.Close()
			if placeholder, parseErr := media.ParsePlaceholder(data); err == nil && parseErr == nil {
				return placeholder
			}
		}
	}
	// a release that does not hold it: one before placeholders, or one a publisher is still making (who collects)
	if released, ok := e.Source.(resource.Revisioned); ok && released.Revision() != "" && e.useVariant == nil {
		return nil
	}
	made, err := e.r.variants.Get(e.Ctx, e.Source, image.full, image.version, spec)
	if err != nil || made.Original {
		return nil
	}
	placeholder, err := media.ParsePlaceholder(made.Data)
	if err != nil {
		return nil
	}
	return placeholder
}

func normalizeFormat(format string) string {
	switch strings.ToLower(format) {
	case "", "auto":
		return ""
	case "jpg":
		return "jpeg"
	}
	return strings.ToLower(format)
}

// ImageURL returns the URL of a variant with (at least) the width width, in the automatically chosen
// format. The width is rounded up to the next allowed one; if the original (its crop) is
// not wider, it stays with the original (no upscaling).
func (e *Env) ImageURL(target any, width int, ratio ...string) string {
	return e.ImageURLFmt(target, width, "", ratio...)
}

// ImageURLFmt like ImageURL, with an explicit format ("jpeg", "png", "webp", "avif" or "").
func (e *Env) ImageURLFmt(target any, width int, format string, ratio ...string) string {
	p, ok := e.pick(target, ratio)
	if !ok {
		return e.MediaURL(target)
	}
	return e.sizedURL(target, p, width, normalizeFormat(format))
}

// sizedURL is the address of an image picked with (at least) the width width, rounded up to an allowed one but never
// wider than it, in the format format: the address of the original when that is the same.
func (e *Env) sizedURL(target any, image picked, width int, format string) string {
	snapped := e.r.variants.SnapWidth(width)
	if snapped >= image.size.Width {
		snapped = 0
	}
	if snapped == 0 && format == "" && image.ratio.IsZero() {
		return e.MediaURL(target)
	}
	return e.variantURL(image, snapped, format)
}

// SrcSet returns the value for a srcset attribute: all allowed widths up to the
// width of the original (of its crop). format "avif" or "webp" only returns something if the format brings
// an advantage for this file (see media.Variants.Helps: AVIF for photos, WebP for all but WebP); otherwise "" and the
// template leaves out the <source>.
func (e *Env) SrcSet(target any, format string, ratio ...string) string {
	image, ok := e.pick(target, ratio)
	if !ok {
		return ""
	}
	vs := e.r.variants
	format = normalizeFormat(format)
	if (format == "webp" || format == "avif") && !vs.Helps(format, image.info) {
		return ""
	}
	var parts []string
	for _, w := range vs.Widths() {
		if w <= image.size.Width {
			parts = append(parts, e.variantURL(image, w, format)+" "+strconv.Itoa(w)+"w")
		}
	}
	if len(parts) == 0 { // smaller than the smallest allowed width
		parts = append(parts, e.variantURL(image, 0, format)+" "+strconv.Itoa(image.size.Width)+"w")
	}
	return strings.Join(parts, ", ")
}

// ImageSize returns the dimensions of the original as displayed (after EXIF rotation), or of its crop; nil if unknown.
// With them width/height attributes can be set, which avoids layout shifts.
func (e *Env) ImageSize(target any, ratio ...string) *media.Size {
	p, ok := e.pick(target, ratio)
	if !ok {
		return nil
	}
	return &p.size
}

// FocusPosition returns the focal point of an image as CSS object-position takes it ("40% 30%"; "50% 50%" for an
// image without one), for a theme that crops an image in CSS (object-fit: cover); "" when the file is missing.
func (e *Env) FocusPosition(target any) string {
	_, full, ok := e.mediaRef(target)
	if !ok {
		return ""
	}
	return media.FocusOf(e.fileMeta(full)).String()
}

func optString(opts map[string]any, key, defaultValue string) string {
	if s, ok := opts[key].(string); ok && s != "" {
		return s
	}
	return defaultValue
}

// pictureSources are the formats a <picture> offers before its <img>, the best first.
var pictureSources = []string{"avif", "webp"}

// narrowScreens is where a picture shows its ratio_narrow (see Picture): phones.
const narrowScreens = "(max-width: 40rem)"

// writeSource writes a <source> of a <picture>: for the screens of the media query ("": all), in the format ("": that
// of the <img>), with the size of what it shows.
func writeSource(out *strings.Builder, query, format, srcset, sizes string, size *media.Size) {
	esc := html.EscapeString
	out.WriteString(`<source`)
	if query != "" {
		out.WriteString(` media="` + esc(query) + `"`)
	}
	if format != "" {
		out.WriteString(` type="` + media.ContentTypeFor(format) + `"`)
	}
	out.WriteString(` srcset="` + esc(srcset) + `" sizes="` + esc(sizes) + `"`)
	if size != nil && query != "" { // the <img> says the size of the others
		out.WriteString(` width="` + strconv.Itoa(size.Width) + `" height="` + strconv.Itoa(size.Height) + `"`)
	}
	out.WriteString(`>`)
}

// Picture produces a complete, responsive image: <picture> with an AVIF and a WebP <source> (only where
// they help), <img> with src, srcset, sizes, width/height, loading and decoding. Options
// (dict): alt (the page's own description; empty: the medium's, see AltText), decorative (true: the image only
// decorates what stands beside it, as on a card with its title, and gets alt=""), ratio (an aspect ratio such as
// "16:9": the image is cropped to it around its focal point), ratio_narrow (another one for narrow screens, phones up
// to 40rem, or those of the option narrow, a media query), class, sizes (default "100vw"), width
// (width for src, default 960), loading (lazy|eager), fetchpriority (high|low|auto), placeholder (true: an image that
// lets nothing through has its placeholder as its background while it loads, see Placeholder). An image with a focal
// point gets it as object-position, so that a crop in CSS (object-fit: cover) keeps it in view too. For SVG & co. a
// plain <img> is produced. If the file is missing (or may no longer be shown), "" comes back.
func (e *Env) Picture(target any, opts map[string]any) template.HTML {
	width := toInt(opts["width"])
	if width <= 0 {
		width = 960
	}
	ratio := optString(opts, "ratio", "")
	src := e.ImageURL(target, width, ratio)
	if src == "" {
		return ""
	}
	esc := html.EscapeString
	sizes := optString(opts, "sizes", "100vw")
	srcset := e.SrcSet(target, "", ratio)

	var sources strings.Builder
	if narrow := optString(opts, "ratio_narrow", ""); narrow != "" {
		e.narrowSources(&sources, target, ratio, narrow, optString(opts, "narrow", narrowScreens), sizes)
	}
	for _, format := range pictureSources {
		if set := e.SrcSet(target, format, ratio); set != "" {
			writeSource(&sources, "", format, set, sizes, nil)
		}
	}
	var out strings.Builder
	if sources.Len() > 0 {
		out.WriteString(`<picture>` + sources.String())
	}
	out.WriteString(`<img`)
	if c := optString(opts, "class", ""); c != "" {
		out.WriteString(` class="` + esc(c) + `"`)
	}
	out.WriteString(` src="` + esc(src) + `"`)
	if srcset != "" {
		out.WriteString(` srcset="` + esc(srcset) + `" sizes="` + esc(sizes) + `"`)
	}
	if sz := e.ImageSize(target, ratio); sz != nil {
		out.WriteString(` width="` + strconv.Itoa(sz.Width) + `" height="` + strconv.Itoa(sz.Height) + `"`)
	}
	if style := e.pictureStyle(target, ratio, opts["placeholder"] == true); style != "" {
		out.WriteString(` style="` + esc(style) + `"`)
	}
	alt := ""
	if opts["decorative"] != true {
		alt = e.AltText(target, opts["alt"])
	}
	out.WriteString(` alt="` + esc(alt) + `"`)
	loading := optString(opts, "loading", "lazy")
	if loading != "eager" {
		loading = "lazy"
	}
	out.WriteString(` loading="` + loading + `" decoding="async"`)
	switch fp := optString(opts, "fetchpriority", ""); fp {
	case "high", "low", "auto":
		out.WriteString(` fetchpriority="` + fp + `"`)
	}
	out.WriteString(`>`)
	if sources.Len() > 0 {
		out.WriteString(`</picture>`)
	}
	return template.HTML(out.String()) //nolint:gosec // G203: assembled from escaped parts
}

// pictureStyle is the style of the <img> of a Picture: the focal point of the image as object-position, and, with
// placeholder, its placeholder as background, where it lets nothing through, at the same place.
func (e *Env) pictureStyle(target any, ratio string, placeholder bool) string {
	var style []string
	focus := e.FocusPosition(target)
	if focus != "" && focus != media.Center.String() {
		style = append(style, "object-position: "+focus)
	} else {
		focus = media.Center.String()
	}
	if image, ok := e.pick(target, []string{ratio}); ok && placeholder {
		if shown := e.placeholderOf(image); shown != nil && shown.Opaque {
			style = append(style, "background: "+shown.Color+" url("+shown.Image+") "+focus+" / cover no-repeat")
		}
	}
	return strings.Join(style, "; ")
}

// narrowSources writes the <source>s of a picture for narrow screens (query), cropped to the ratio narrow: in every
// format a <picture> offers, and in that of its <img>. Nothing when narrow is not allowed or gives what ratio gives.
func (e *Env) narrowSources(out *strings.Builder, target any, ratio, narrow, query, sizes string) {
	wide, _ := e.pick(target, []string{ratio})
	slim, ok := e.pick(target, []string{narrow})
	if !ok || slim.ratio.IsZero() || slim.ratio == wide.ratio {
		return
	}
	size := &slim.size
	for _, format := range pictureSources {
		if set := e.SrcSet(target, format, narrow); set != "" {
			writeSource(out, query, format, set, sizes, size)
		}
	}
	if set := e.SrcSet(target, "", narrow); set != "" {
		writeSource(out, query, "", set, sizes, size)
	}
}
