package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/camus-cms/camus/internal/cache"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/telemetry"
)

// Config controls the image variants (?w=640&fmt=webp, ?w=640&ar=16x9).
type Config struct {
	Disabled bool
	Widths   []int // allowed widths for page images; they are advertised in srcset and used to round requests up
	// ThumbnailWidths are additional widths that may be requested (?w=160) but are never advertised in a srcset and
	// never chosen when a template asks for "about this wide". They exist for small previews, e.g. in the editor's
	// media grid, where downloading a 320 px variant for a 40 px thumbnail would be wasteful.
	ThumbnailWidths []int
	Formats         []string // allowed output formats for an explicit fmt=
	// Ratios are the aspect ratios of crops that may be asked for (?ar=16x9, "16:9" here); nil = not configured, an
	// explicit empty list switches crops off.
	Ratios      []string
	JPEGQuality int
	WebPQuality int // lossy WebP (variants of photos); graphics stay lossless
	AVIFQuality int
	MaxPixels   int64 // larger originals are not converted
	Concurrency int   // conversions at the same time
	MemoryBytes int64 // budget of the memory cache
	Dir         string
	MaxDirBytes int64
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		Widths:          []int{320, 480, 640, 800, 1024, 1280, 1600, 1920},
		ThumbnailWidths: []int{160},
		Formats:         []string{"jpeg", "png", "webp", "avif"},
		Ratios:          []string{"16:9", "16:10", "3:2", "4:3", "1:1"},
		JPEGQuality:     82,
		WebPQuality:     78,
		AVIFQuality:     55,
		MaxPixels:       40_000_000,
		Concurrency:     2,
		MemoryBytes:     128 << 20,
		MaxDirBytes:     2 << 30,
	}
}

func (c Config) withDefaults() Config {
	defaults := DefaultConfig()
	if len(c.Widths) == 0 {
		c.Widths = defaults.Widths
	}
	if c.ThumbnailWidths == nil { // nil = not configured; an explicit empty list switches thumbnails off
		c.ThumbnailWidths = defaults.ThumbnailWidths
	}
	if len(c.Formats) == 0 {
		c.Formats = defaults.Formats
	}
	if c.Ratios == nil {
		c.Ratios = defaults.Ratios
	}
	if c.JPEGQuality <= 0 || c.JPEGQuality > 100 {
		c.JPEGQuality = defaults.JPEGQuality
	}
	if c.WebPQuality <= 0 || c.WebPQuality > 100 {
		c.WebPQuality = defaults.WebPQuality
	}
	if c.AVIFQuality <= 0 || c.AVIFQuality > 100 {
		c.AVIFQuality = defaults.AVIFQuality
	}
	if c.MaxPixels <= 0 {
		c.MaxPixels = defaults.MaxPixels
	}
	if c.Concurrency <= 0 {
		c.Concurrency = defaults.Concurrency
	}
	if c.MemoryBytes <= 0 {
		c.MemoryBytes = defaults.MemoryBytes
	}
	if c.MaxDirBytes <= 0 {
		c.MaxDirBytes = defaults.MaxDirBytes
	}
	return c
}

// encoderVersion goes into every key; changes to encoders/quality
// this invalidates all stored variants.
const encoderVersion = "2"

// Spec describes a variant of an image: its width, its format and maybe its crop.
type Spec struct {
	Width  int    // 0 = the width of the original (of the crop)
	Format string // jpeg | png | webp | avif
	Ratio  Ratio  // zero: not cropped
	// Contain sets the whole image into the ratio instead of cutting it to it, on a blurred copy of itself that fills
	// the rest (see contain); asked for as ?fit=contain.
	Contain bool
	// Focus is where the crop lies (see Focus). It comes from the metadata of the image, never from the address, and
	// only counts for a crop.
	Focus Focus
}

// Cropped reports whether the variant is cut to its ratio, around the focal point.
func (s Spec) Cropped() bool { return !s.Ratio.IsZero() && !s.Contain }

// Name names the variant in the tree of the variants of a release (see publish.Release.Variants): its width ("w640",
// "full" for that of the original or of its crop), its crop with the focal point ("16x9-40-30") or the ratio it is
// set into ("4x5-contain"), and the ending of its format, as in "w640-16x9-40-30.avif". The same variant always has the
// same name, whoever asks for it. The placeholder of an image (FormatPlaceholder) is "placeholder.json".
func (s Spec) Name() string {
	if s.Format == FormatPlaceholder {
		return "placeholder.json"
	}
	name := "full"
	if s.Width > 0 {
		name = "w" + strconv.Itoa(s.Width)
	}
	if s.Cropped() {
		name += fmt.Sprintf("-%s-%d-%d", s.Ratio.Param(), s.Focus.X, s.Focus.Y)
	} else if s.Contain {
		name += "-" + s.Ratio.Param() + "-contain"
	}
	return name + "." + extensionOf(s.Format)
}

// extensionOf is the ending of the files of a format.
func extensionOf(format string) string {
	return map[string]string{
		"jpeg": "jpg", "png": "png", "webp": "webp", "avif": "avif", FormatPlaceholder: "json",
	}[format]
}

// Request is an evaluated request for a variant.
type Request struct {
	Spec Spec
	// Negotiated: the format was chosen from the Accept header; the response needs "Vary: Accept".
	Negotiated bool
}

// ErrBadSpec means invalid image parameters (400).
var ErrBadSpec = errors.New("invalid image parameters")

// Variants makes and keeps the variants of images (other widths and formats).
type Variants struct {
	cfg           Config
	widths        []int
	allowedWidths []int // widths + thumbnail widths: everything ?w= accepts
	formats       map[string]bool
	ratios        map[Ratio]Ratio // the allowed ratios in lowest terms → as the configuration writes them
	ratioList     []Ratio         // the allowed ratios in the order of the configuration
	l1            cache.Cache[[]byte]
	sem           chan struct{}
	decoded       *decodedOriginals // the originals decoded for the variants made of them one after another

	mu      sync.Mutex
	flights map[string]*flight

	infoMu sync.Mutex
	infos  map[string]Info
	// file|version that cannot be converted (animated, too large, damaged): the original is served at once
	unsupported map[string]bool

	generated atomic.Int64
}

type flight struct {
	done chan struct{}
	v    *Variant
	err  error
}

// What the conversions tell (see package telemetry): a span for each, how long it took, and how many wait for a slot.
var (
	tracer = otel.Tracer("github.com/camus-cms/camus/internal/media")
	meter  = otel.Meter("github.com/camus-cms/camus/internal/media")

	conversionDuration = telemetry.Must(meter.Float64Histogram("camus.variants.conversion.duration",
		metric.WithUnit("s"),
		metric.WithDescription("How long converting an image into a variant took, by format (its slot not counted)."),
		telemetry.DurationBuckets()))
	conversionsWaiting = telemetry.Must(meter.Int64UpDownCounter("camus.variants.waiting",
		metric.WithUnit("{conversion}"),
		metric.WithDescription("Conversions waiting for a slot (media.variants.concurrency).")))
)

// Variant is a generated (or cache-retrieved) image.
type Variant struct {
	Data        []byte
	ContentType string
	// Original: converting would be a no-op (same format, no shrinking);
	// the caller serves the original file.
	Original bool
	// Converted: made for this request (or for one it waited for), not taken from the memory cache or the directory.
	Converted bool
}

// NewVariants creates the variants service with the configuration cfg (empty settings get their defaults).
func NewVariants(cfg Config) (*Variants, error) {
	cfg = cfg.withDefaults()
	variants := &Variants{
		cfg:     cfg,
		formats: map[string]bool{},
		l1:      cache.NewBytes("variants", cfg.MemoryBytes),
		sem:     make(chan struct{}, cfg.Concurrency),
		decoded: newDecodedOriginals(cfg.Concurrency, decodedIdle),
		flights: map[string]*flight{},
		infos:   map[string]Info{},
		ratios:  map[Ratio]Ratio{},

		unsupported: map[string]bool{},
	}
	variants.widths = append([]int(nil), cfg.Widths...)
	sort.Ints(variants.widths)
	// The whitelist for explicit ?w= requests is the union of both lists (sorted, without duplicates).
	variants.allowedWidths = mergeWidths(cfg.Widths, cfg.ThumbnailWidths)
	for _, format := range cfg.Formats {
		format = strings.ToLower(format)
		if format == "jpg" {
			format = "jpeg"
		}
		if format != "jpeg" && format != "png" && format != "webp" && format != "avif" {
			return nil, fmt.Errorf("variants: unknown format %q (jpeg|png|webp|avif)", format)
		}
		variants.formats[format] = true
	}
	for _, text := range cfg.Ratios {
		ratio, ok := ParseRatio(text)
		if !ok || ratio.W > 20*ratio.H || ratio.H > 20*ratio.W {
			return nil, fmt.Errorf("variants: aspect ratio %q is not one like 16:9", text)
		}
		if _, known := variants.ratios[ratio.reduced()]; !known {
			variants.ratios[ratio.reduced()] = ratio
			variants.ratioList = append(variants.ratioList, ratio)
		}
	}
	for _, always := range []Ratio{ShareRatio, PostTall} { // allowed, but not offered in the lists of the UI
		if _, known := variants.ratios[always.reduced()]; !known && len(variants.ratios) > 0 {
			variants.ratios[always.reduced()] = always
		}
	}
	for _, w := range variants.allowedWidths {
		if w < 16 || w > 8192 {
			return nil, fmt.Errorf("variants: width %d out of range (16–8192)", w)
		}
	}
	if cfg.Dir != "" {
		if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
			return nil, err
		}
	}
	return variants, nil
}

// Enabled reports whether variants are made. It is nil-safe, so callers without a variants service keep working.
func (v *Variants) Enabled() bool { return v != nil && !v.cfg.Disabled }

// Widths returns the widths advertised in srcset lists (not the thumbnail widths).
func (v *Variants) Widths() []int { return v.widths }

// AllowedWidths returns every width that may be requested with ?w=, thumbnail widths included.
func (v *Variants) AllowedWidths() []int { return v.allowedWidths }

// Ratios returns the allowed aspect ratios of crops ("16:9") in the order of the configuration; none while variants
// are switched off.
func (v *Variants) Ratios() []string {
	list := []string{}
	if !v.Enabled() {
		return list
	}
	for _, ratio := range v.ratioList {
		list = append(list, ratio.String())
	}
	return list
}

// Ratio returns the aspect ratio of a crop a template asks for ("16:9"), if it is one of the allowed ones, as the
// configuration writes it (a template asking for 8:5 gets the allowed 16:10).
func (v *Variants) Ratio(text string) (Ratio, bool) {
	ratio, ok := ParseRatio(text)
	if !ok {
		return Ratio{}, false
	}
	allowed, ok := v.ratios[ratio.reduced()]
	return allowed, ok
}

// mergeWidths returns the sorted union of two width lists.
func mergeWidths(lists ...[]int) []int {
	seen := map[int]bool{}
	var merged []int
	for _, list := range lists {
		for _, width := range list {
			if !seen[width] {
				seen[width] = true
				merged = append(merged, width)
			}
		}
	}
	sort.Ints(merged)
	return merged
}

// Generated counts actual conversions (tests, metrics).
func (v *Variants) Generated() int64 { return v.generated.Load() }

// Concurrency is how many conversions run at the same time at most.
func (v *Variants) Concurrency() int { return v.cfg.Concurrency }

// Profile names everything in the configuration that decides which variants the pages ask for and what they look
// like: the encoders and their qualities, the widths, the formats, the ratios and the pixel limit. A release keeps the
// profile its variants were made with (see publish.Release.VariantProfile); one with another profile cannot take them
// over.
func (v *Variants) Profile() string {
	ratios := make([]string, 0, len(v.ratioList))
	for _, ratio := range v.ratioList {
		ratios = append(ratios, ratio.String())
	}
	formats := make([]string, 0, len(v.formats))
	for format := range v.formats {
		formats = append(formats, format)
	}
	sort.Strings(formats)
	text := fmt.Sprintf("%s|%d|%d|%d|%v|%v|%s|%s|%d", encoderVersion,
		v.cfg.JPEGQuality, v.cfg.WebPQuality, v.cfg.AVIFQuality, v.widths, v.allowedWidths,
		strings.Join(formats, ","), strings.Join(ratios, ","), v.cfg.MaxPixels)
	checksum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(checksum[:6])
}

// ---- Parameter ------------------------------------------------------------------------

func sourceFormat(resourcePath string) (string, bool) {
	switch strings.ToLower(path.Ext(resourcePath)) {
	case ".jpg", ".jpeg":
		return "jpeg", true
	case ".png":
		return "png", true
	case ".gif":
		return "gif", true
	case ".webp":
		return "webp", true
	}
	return "", false
}

// IsRaster reports whether there are variants for this file at all.
func IsRaster(resourcePath string) bool { _, ok := sourceFormat(resourcePath); return ok }

func acceptsWebP(accept string) bool {
	return strings.Contains(strings.ToLower(accept), "image/webp")
}

// AutoFormats are the formats a variant of the file without fmt= can have: for a browser that takes WebP, and for one
// that does not, when that makes a difference (see autoFormat).
func (v *Variants) AutoFormats(resourcePath string) []string {
	src, _ := sourceFormat(resourcePath)
	withWebP, _ := v.autoFormat(src, true)
	without, _ := v.autoFormat(src, false)
	if without == withWebP {
		return []string{withWebP}
	}
	return []string{withWebP, without}
}

// autoFormat chooses the output format without an explicit request: JPEG stays JPEG;
// lossless sources (PNG, GIF, WebP) are delivered as WebP when the browser
// accepts it. Lossless WebP is much smaller than PNG for graphics, but larger than JPEG
// for photos, which is why no JPEG becomes WebP.
func (v *Variants) autoFormat(src string, webp bool) (format string, negotiated bool) {
	if src == "jpeg" {
		return "jpeg", false
	}
	return map[bool]string{true: "webp", false: "png"}[webp && v.formats["webp"]], v.formats["webp"]
}

// Helps reports whether an offer of the format (<source type="image/avif">) is worthwhile for the image described by
// info: AVIF for photos (lossy originals), much smaller than JPEG; WebP for everything but WebP itself, lossy for
// photos and lossless for graphics, smaller than JPEG and PNG.
func (v *Variants) Helps(format string, info Info) bool {
	switch format {
	case "avif":
		return v.formats["avif"] && info.Lossy
	case "webp":
		return v.formats["webp"] && info.Format != "webp"
	}
	return false
}

// Parse evaluates ?w=, ?fmt=, ?ar= and ?fit=. wanted=false: no variant asked for (or it would be pointless),
// the original is served. Unknown parameters (v, release, …) are ignored. The focal point of a crop is not in the
// address; the caller takes it from the metadata of the image (Spec.Focus).
func (v *Variants) Parse(q url.Values, resourcePath, accept string) (req Request, wanted bool, err error) {
	ws, fs, ar, fit := q.Get("w"), strings.ToLower(q.Get("fmt")), q.Get("ar"), q.Get("fit")
	if ws == "" && fs == "" && ar == "" && fit == "" {
		return Request{}, false, nil
	}
	src, raster := sourceFormat(resourcePath)
	if !raster {
		return Request{}, false, nil // SVG, PDF, video …: parameters have no effect
	}
	var spec Spec
	if ws != "" {
		n, e := strconv.Atoi(ws)
		position := sort.SearchInts(v.allowedWidths, n)
		if e != nil || position == len(v.allowedWidths) || v.allowedWidths[position] != n {
			return Request{}, false, fmt.Errorf("%w: w must be one of %v", ErrBadSpec, v.allowedWidths)
		}
		spec.Width = n
	}
	if ar != "" {
		ratio, ok := v.Ratio(ar)
		if !ok || ar != ratio.Param() { // one address per variant: as the configuration writes the ratio
			return Request{}, false, fmt.Errorf(
				"%w: ar must be one of %s", ErrBadSpec, strings.Join(v.ratioParams(), ", "))
		}
		spec.Ratio, spec.Focus = ratio, Center
	}
	switch {
	case fit == "contain" && !spec.Ratio.IsZero():
		spec.Contain, spec.Focus = true, Focus{}
	case fit != "":
		return Request{}, false, fmt.Errorf("%w: fit must be contain, with ar", ErrBadSpec)
	}
	switch fs {
	case "", "auto":
		spec.Format, req.Negotiated = v.autoFormat(src, acceptsWebP(accept))
	case "jpg", "jpeg", "png", "webp", "avif":
		if fs == "jpg" {
			fs = "jpeg"
		}
		if !v.formats[fs] {
			return Request{}, false, fmt.Errorf("%w: fmt %q is not enabled", ErrBadSpec, fs)
		}
		spec.Format = fs
	default:
		return Request{}, false, fmt.Errorf("%w: fmt must be auto, jpeg, png, webp or avif", ErrBadSpec)
	}
	if spec.Width == 0 && spec.Format == src && spec.Ratio.IsZero() {
		return Request{}, false, nil // without shrinking or cropping, same format: original
	}
	req.Spec = spec
	return req, true, nil
}

// ratioParams lists the allowed aspect ratios as the address writes them (16x9).
func (v *Variants) ratioParams() []string {
	var list []string
	for _, ratio := range v.ratioList {
		list = append(list, ratio.Param())
	}
	return list
}

// SnapWidth chooses the smallest allowed width ≥ w (otherwise the largest).
func (v *Variants) SnapWidth(w int) int {
	i := sort.SearchInts(v.widths, w)
	if i == len(v.widths) {
		return v.widths[len(v.widths)-1]
	}
	return v.widths[i]
}

func (v *Variants) key(resourcePath, version string, spec Spec) string {
	crop := ""
	switch { // the focal point only matters for a crop
	case spec.Cropped():
		crop = spec.Ratio.Param() + "@" + spec.Focus.String()
	case spec.Contain:
		crop = spec.Ratio.Param() + "@contain"
	}
	checksum := sha256.Sum256(
		[]byte(
			strings.Join(
				[]string{
					encoderVersion,
					strconv.Itoa(v.cfg.JPEGQuality),
					strconv.Itoa(v.cfg.WebPQuality),
					strconv.Itoa(v.cfg.AVIFQuality),
					resourcePath,
					version,
					strconv.Itoa(spec.Width),
					spec.Format,
					crop,
				},
				"|",
			),
		),
	)
	return hex.EncodeToString(checksum[:16])
}

// ETag of the variant without generating it: this is how conditional requests (304)
// can be answered. ver is the version of the original (content hash for releases).
func (v *Variants) ETag(resourcePath, version string, s Spec) string {
	return `"` + v.key(resourcePath, version, s)[:24] + `"`
}

// ---- Info ------------------------------------------------------------------------------

// Info returns format and display dimensions (after EXIF rotation), cached per file and version.
func (v *Variants) Info(ctx context.Context, src resource.Driver, resourcePath, version string) (Info, error) {
	if !IsRaster(resourcePath) {
		return Info{}, ErrUnsupported
	}
	ck := resourcePath + "|" + version
	if version != "" {
		v.infoMu.Lock()
		in, ok := v.infos[ck]
		v.infoMu.Unlock()
		if ok {
			return in, nil
		}
	}
	f, err := resource.Open(ctx, src, resourcePath)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	imageInfo, err := readInfo(f)
	if err != nil {
		return Info{}, err
	}
	if version != "" {
		v.infoMu.Lock()
		if len(v.infos) >= 4096 {
			v.infos = map[string]Info{}
		}
		v.infos[ck] = imageInfo
		v.infoMu.Unlock()
	}
	return imageInfo, nil
}

// ---- Making variants --------------------------------------------------------------------

// Get returns the variant from the memory cache, the directory, or freshly generated.
// Several simultaneous requests for the same variant compute it only once.
// ErrUnsupported (also wrapped) means: serve the original.
func (v *Variants) Get(
	ctx context.Context,
	src resource.Driver,
	resourcePath, version string,
	spec Spec,
) (*Variant, error) {
	return v.get(ctx, src, resourcePath, version, spec, true)
}

// Make returns the variant as Get does, for a release (see publish.MakeVariant): what it reads from the directory or
// converts stays out of the memory cache. A publish makes thousands of variants, each kept by the release; in the
// memory cache they would only push out the variants the preview of the editors asks for again and again.
func (v *Variants) Make(
	ctx context.Context,
	src resource.Driver,
	resourcePath, version string,
	spec Spec,
) (*Variant, error) {
	return v.get(ctx, src, resourcePath, version, spec, false)
}

// get is Get, and Make where remember is false.
func (v *Variants) get(
	ctx context.Context,
	src resource.Driver,
	resourcePath, version string,
	spec Spec,
	remember bool,
) (*Variant, error) {
	if version == "" { // Source without a cheap version (the editorial working tree): read from the opened file
		f, err := resource.Open(ctx, src, resourcePath)
		if err != nil {
			return nil, err
		}
		version = f.Version
		f.Close()
	}
	// A file that cannot be converted is remembered (per version): otherwise every request with ?w= would open, examine
	// and maybe scan it again, and take a conversion slot to find out the same thing.
	fileKey := resourcePath + "|" + version
	v.infoMu.Lock()
	known := version != "" && v.unsupported[fileKey]
	v.infoMu.Unlock()
	if known {
		return nil, fmt.Errorf("%w: %s (known)", ErrUnsupported, resourcePath)
	}
	key := v.key(resourcePath, version, spec)
	if data, ok := v.lookup(ctx, key, spec.Format, remember); ok {
		return &Variant{Data: data, ContentType: ContentTypeFor(spec.Format)}, nil
	}

	v.mu.Lock()
	if fl, ok := v.flights[key]; ok {
		v.mu.Unlock()
		select {
		case <-fl.done:
			return fl.v, fl.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &flight{done: make(chan struct{})}
	v.flights[key] = fl
	v.mu.Unlock()

	// The work continues independently of the cancellation of one caller, so that waiting callers
	// and the cache benefit.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	decodedKey := ""
	if version != "" {
		decodedKey = fileKey
	}
	fl.v, fl.err = v.generate(wctx, src, resourcePath, decodedKey, key, spec, remember)
	if version != "" && errors.Is(fl.err, ErrUnsupported) {
		v.infoMu.Lock()
		if len(v.unsupported) >= 4096 {
			v.unsupported = map[string]bool{}
		}
		v.unsupported[fileKey] = true
		v.infoMu.Unlock()
	}
	v.mu.Lock()
	delete(v.flights, key)
	v.mu.Unlock()
	close(fl.done)
	return fl.v, fl.err
}

// generate converts the image at resourcePath into the variant s and stores it under key. At most Config.Concurrency
// conversions run at the same time (the others wait for a slot or for their context to end), and the result goes into
// the memory cache where remember says so and, if a directory is configured, onto disk. The original is decoded once
// for the variants made of it one after another (fileKey: its path and version; "": decoded each time).
func (v *Variants) generate(
	ctx context.Context,
	src resource.Driver,
	resourcePath, fileKey, key string,
	spec Spec,
	remember bool,
) (_ *Variant, err error) {
	conversionsWaiting.Add(ctx, 1)
	select {
	case v.sem <- struct{}{}:
		conversionsWaiting.Add(ctx, -1)
		defer func() { <-v.sem }()
	case <-ctx.Done():
		conversionsWaiting.Add(ctx, -1)
		return nil, ctx.Err()
	}
	// Second look: another process/call may have created the entry in the meantime.
	if data, ok := v.lookup(ctx, key, spec.Format, remember); ok {
		return &Variant{Data: data, ContentType: ContentTypeFor(spec.Format)}, nil
	}
	began := time.Now()
	ctx, span := tracer.Start(ctx, "convert image", trace.WithAttributes(
		attribute.String("camus.image.path", resourcePath), attribute.String("camus.image.format", spec.Format),
		attribute.Int("camus.image.width", spec.Width),
	))
	defer func() {
		if err != nil && !errors.Is(err, ErrUnsupported) {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()

	file, err := resource.Open(ctx, src, resourcePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	imageInfo, err := readInfo(file)
	if err != nil {
		return nil, err
	}
	if int64(imageInfo.Width)*int64(imageInfo.Height) > v.cfg.MaxPixels {
		return nil, fmt.Errorf("%w: %dx%d exceeds the pixel limit", ErrUnsupported, imageInfo.Width, imageInfo.Height)
	}
	original := func() (image.Image, error) {
		return v.decoded.get(fileKey, func() (image.Image, error) { return decode(file, imageInfo.Format) })
	}
	if spec.Format == FormatPlaceholder {
		return v.placeholder(ctx, original, imageInfo, key, remember)
	}
	crop := spec.Ratio.Crop(imageInfo.Size) // the part of the image the variant shows
	frame := crop                           // and the size of the variant at full size
	if spec.Contain {
		crop, frame = imageInfo.Size, spec.Ratio.Contain(imageInfo.Size)
	}
	width := spec.Width
	if width == 0 || width > frame.Width {
		width = frame.Width
	}
	whole := frame == imageInfo.Size
	if whole && width == imageInfo.Width && spec.Format == imageInfo.Format && imageInfo.Orientation == 1 {
		return &Variant{Original: true}, nil
	}
	heightFor := func(width int) int {
		if !spec.Ratio.IsZero() && !whole {
			return spec.Ratio.HeightFor(width)
		}
		return max(1, int(float64(frame.Height)*float64(width)/float64(frame.Width)+0.5))
	}
	height := heightFor(width)
	// no variant has more pixels than an original may have: an image set into a ratio far from its own grows by the
	// space beside it, without a width as large as the frame; such a variant comes smaller, in the same ratio
	if pixels := float64(width) * float64(height); pixels > float64(v.cfg.MaxPixels) {
		width = max(1, int(float64(width)*math.Sqrt(float64(v.cfg.MaxPixels)/pixels)))
		for width > 1 && int64(width)*int64(heightFor(width)) > v.cfg.MaxPixels {
			width--
		}
		height = heightFor(width)
	}
	img, err := original()
	if err != nil {
		return nil, err
	}
	var out *image.NRGBA
	if frame != crop {
		out = contain(img, imageInfo.Orientation, imageInfo.Size, width, height)
	} else {
		out = transform(img, imageInfo.Orientation, cropRect(imageInfo.Size, crop, spec.Focus), width, height)
	}
	data, err := encode(out, spec.Format, imageInfo.Lossy, v.quality())
	if err != nil {
		return nil, err
	}
	v.generated.Add(1)
	conversionDuration.Record(ctx, time.Since(began).Seconds(),
		metric.WithAttributes(attribute.String("camus.image.format", spec.Format)))
	v.store(ctx, key, spec.Format, data, remember)
	return &Variant{Data: data, ContentType: ContentTypeFor(spec.Format), Converted: true}, nil
}

// placeholder makes the placeholder of the image that original decodes (see FormatPlaceholder) and keeps it under key,
// in the memory cache too where remember says so.
func (v *Variants) placeholder(
	ctx context.Context, original func() (image.Image, error), imageInfo Info, key string, remember bool,
) (*Variant, error) {
	img, err := original()
	if err != nil {
		return nil, err
	}
	data, err := makePlaceholder(img, imageInfo.Orientation, imageInfo.Size, v.quality())
	if err != nil {
		return nil, err
	}
	v.generated.Add(1)
	v.store(ctx, key, FormatPlaceholder, data, remember)
	return &Variant{Data: data, ContentType: ContentTypeFor(FormatPlaceholder), Converted: true}, nil
}

func (v *Variants) quality() Quality {
	return Quality{JPEG: v.cfg.JPEGQuality, WebP: v.cfg.WebPQuality, AVIF: v.cfg.AVIFQuality}
}

// ---- Storage: memory (L1) and optional directory (L2) -----------------------

func (v *Variants) file(key, format string) string {
	return filepath.Join(v.cfg.Dir, key[:2], key+"."+extensionOf(format))
}

// lookup returns the variant under key from the memory cache or the directory; one read from the directory goes into
// the memory cache where remember says so.
func (v *Variants) lookup(ctx context.Context, key, format string, remember bool) ([]byte, bool) {
	if data, ok, _ := v.l1.Get(ctx, key); ok {
		return data, true
	}
	if v.cfg.Dir == "" {
		return nil, false
	}
	resourcePath := v.file(key, format)
	data, err := os.ReadFile(resourcePath)
	if err != nil {
		return nil, false
	}
	if fileInfo, err := os.Stat(resourcePath); err == nil && time.Since(fileInfo.ModTime()) > time.Hour {
		now := time.Now()
		_ = os.Chtimes(resourcePath, now, now) // access mark for the LRU-style cleanup
	}
	if remember {
		_ = v.l1.Set(ctx, key, data, 0)
	}
	return data, true
}

// store keeps the variant under key: in the memory cache where remember says so, and in the directory.
func (v *Variants) store(ctx context.Context, key, format string, data []byte, remember bool) {
	if remember {
		_ = v.l1.Set(ctx, key, data, 0)
	}
	if v.cfg.Dir == "" {
		return
	}
	resourcePath := v.file(key, format)
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		slog.Warn("variant store", "err", err)
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(resourcePath), ".tmp-*")
	if err != nil {
		slog.Warn("variant store", "err", err)
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if tmp.Close() != nil {
		return
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	if err := os.Rename(tmp.Name(), resourcePath); err != nil {
		slog.Warn("variant store", "err", err)
	}
}

// Trim limits the directory to MaxDirBytes (deleting the oldest files first)
// and returns the number of deleted files.
func (v *Variants) Trim() (int, error) {
	if v.cfg.Dir == "" {
		return 0, nil
	}
	type ent struct {
		path string
		size int64
		mod  time.Time
	}
	var all []ent
	var total int64
	err := filepath.WalkDir(v.cfg.Dir, func(resourcePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".tmp-") {
			return nil
		}
		if info, err := d.Info(); err == nil {
			all = append(all, ent{resourcePath, info.Size(), info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	if err != nil || total <= v.cfg.MaxDirBytes {
		return 0, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.Before(all[j].mod) })
	target, removed := v.cfg.MaxDirBytes*9/10, 0
	for _, e := range all {
		if total <= target {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
			removed++
		}
	}
	return removed, nil
}

// RunJanitor tidies the directory regularly until ctx ends.
func (v *Variants) RunJanitor(ctx context.Context, every time.Duration) {
	if v.cfg.Dir == "" {
		return
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := v.Trim(); err != nil {
				slog.Warn("variant cache cleanup", "err", err)
			} else if n > 0 {
				slog.Info("variant cache trimmed", "removed", n)
			}
		}
	}
}
