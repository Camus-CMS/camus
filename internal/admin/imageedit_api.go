package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Editing an image (see docs/DAM.md, stage 3): an editor turns an image, cuts out a part of it and shrinks it, and the
// result is saved as a file of its own, with the metadata of the original (its description, credit, rights and expiry
// hold for the part as well; a focal point that lies in the part moves along), or written over the image itself, which
// every page that shows it then shows; the releases keep the old one. It goes live with the next publish, like an
// upload.
//
//	GET  /_camus/api/sites/{site}/image/{path...}   the image as the editor sees it: {"width", "height", "format",
//	                                                "lossy", "suggested_focus"} (see focusSuggestions)
//	POST /_camus/api/sites/{site}/image/{path...}   a new image from it (role "editor"):
//	     {"rotate", "mirror", "crop": {"x", "y", "width", "height"}, "width", "height", "format", "target"}
//	     → 201 {"site", "path", "ref", "width", "height", "format", "bytes", "meta"}; with "replace": true instead of
//	     a target the result is written over the image itself (in its own format), "replaced": true

func (a *API) registerImageEdits(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/image/{path...}", a.need(RoleEditor, a.imageInfo))
	mux.HandleFunc("POST /_camus/api/sites/{site}/image/{path...}", a.need(RoleEditor, a.editImage))
}

// imageEdit is the body of a POST: how the image is turned (degrees clockwise, a multiple of 90, then mirrored left to
// right), the part (in pixels of the image as displayed and turned), the size of the result, its format ("" keeps that
// of the original) and where it goes (site-relative, a file that is not there yet).
type imageEdit struct {
	Rotate int  `json:"rotate"`
	Mirror bool `json:"mirror"`
	Crop   struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"crop"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Format string `json:"format"`
	Target string `json:"target"`
	// Replace writes the result over the image itself instead (Target is not used): in its own format, so that every
	// reference to it shows the new one. The releases keep the old one.
	Replace bool `json:"replace"`
}

// editedImage is what became of an edit.
type editedImage struct {
	Site     string         `json:"site"`
	Path     string         `json:"path"`
	Ref      string         `json:"ref"`
	Width    int            `json:"width"`
	Height   int            `json:"height"`
	Format   string         `json:"format"`
	Bytes    int            `json:"bytes"`
	Meta     map[string]any `json:"meta"`
	Replaced bool           `json:"replaced,omitempty"` // the image itself, not a new one
}

// maxPixels is the largest image that is edited (media.variants.max_pixels).
func (a *API) maxPixels() int64 {
	if a.MaxPixels <= 0 {
		return media.DefaultConfig().MaxPixels
	}
	return a.MaxPixels
}

// rasterImage resolves the image of a request: a raster image of the site (JPEG, PNG, GIF, WebP) that is there.
func (a *API) rasterImage(w http.ResponseWriter, r *http.Request) (contentSite *site.Site, rel, full string, ok bool) {
	return a.imageOf(w, r, false)
}

// imageOf resolves the image of a request: a raster image of the site, or with drawings an SVG as well.
func (a *API) imageOf(w http.ResponseWriter, r *http.Request, drawings bool) (contentSite *site.Site, rel,
	full string, ok bool,
) {
	contentSite = a.filesSiteOf(w, r)
	if contentSite == nil {
		return nil, "", "", false
	}
	rel, err := resource.Clean(r.PathValue("path"))
	if err != nil || rel == "/" || hiddenOrInternal(rel) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid path"))
		return nil, "", "", false
	}
	switch {
	case drawings && !media.IsRaster(rel) && !isDrawing(rel):
		writeErr(w, http.StatusUnprocessableEntity, errors.New("only JPEG, PNG, GIF, WebP and SVG images can be "+
			"described"))
		return nil, "", "", false
	case !drawings && !media.IsRaster(rel):
		writeErr(w, http.StatusUnprocessableEntity, errors.New("only JPEG, PNG, GIF and WebP images can be edited"))
		return nil, "", "", false
	}
	full = path.Join(contentSite.Root, rel)
	if a.sites().ForResource(full) != contentSite {
		writeErr(w, http.StatusBadRequest, errors.New("the path must lie inside the site"))
		return nil, "", "", false
	}
	return contentSite, rel, full, true
}

// openInfo reads what the image at full is, keeping the file open for the caller (who closes it).
func (a *API) openInfo(ctx context.Context, full string) (*resource.File, media.Info, error) {
	file, err := resource.Open(ctx, a.Raw, full)
	if err != nil {
		return nil, media.Info{}, err
	}
	info, err := media.ReadInfo(file)
	if err == nil {
		_, err = file.Seek(0, 0)
	}
	if err != nil {
		file.Close()
		return nil, media.Info{}, err
	}
	return file, info, nil
}

func (a *API) imageInfo(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	_, _, full, ok := a.rasterImage(w, r)
	if !ok {
		return
	}
	file, info, err := a.openInfo(r.Context(), full)
	switch {
	case errors.Is(err, media.ErrUnsupported):
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	file.Close()
	out := map[string]any{"width": info.Width, "height": info.Height, "format": info.Format, "lossy": info.Lossy}
	if suggestion, ok := a.suggestedFocus(r.Context(), full); ok {
		out["suggested_focus"] = suggestion.Focus.String()
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) editImage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite, rel, full, ok := a.rasterImage(w, r)
	if !ok {
		return
	}
	var body imageEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid JSON: %w", err))
		return
	}
	result, err := a.saveEdit(r.Context(), who, contentSite, rel, full, body)
	var problem *uploadProblem
	switch {
	case errors.As(err, &problem):
		out := map[string]any{"error": problem.Message}
		for key, value := range problem.Extra {
			out[key] = value
		}
		writeJSON(w, problem.Status, out)
	case errors.Is(err, media.ErrBadEdit), errors.Is(err, media.ErrUnsupported):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case err != nil:
		a.fail(w, r, err)
	default:
		writeJSON(w, http.StatusCreated, result)
	}
}

// saveEdit makes the new image and writes it with its metadata (see the top of this file).
func (a *API) saveEdit(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	rel, full string,
	body imageEdit,
) (*editedImage, error) {
	file, original, err := a.openInfo(ctx, full)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	format := media.EditFormat(original, body.Format)
	if format == "" {
		return nil, &uploadProblem{Status: http.StatusBadRequest, Message: "the format must be jpeg, png or webp"}
	}
	target, targetFull := rel, full
	if body.Replace {
		if err := replaceable(original, format); err != nil {
			return nil, err
		}
	} else if target, targetFull, err = a.newImageTarget(ctx, contentSite, body.Target, format); err != nil {
		return nil, err
	}
	if err := a.mayWrite(ctx, who, targetFull); err != nil {
		return nil, err
	}
	crop := image.Rect(body.Crop.X, body.Crop.Y, body.Crop.X+body.Crop.Width, body.Crop.Y+body.Crop.Height)
	data, made, err := media.ApplyEdit(file, media.Edit{
		Rotate: body.Rotate, Mirror: body.Mirror, Crop: crop, Width: body.Width, Height: body.Height, Format: format,
	}, a.maxPixels())
	if err != nil {
		return nil, err
	}
	file.Close() // before the original is written over
	if err := a.checkQuota(ctx, contentSite, targetFull, int64(len(data))); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if err := resource.PutStream(ctx, a.Guarded, targetFull, bytes.NewReader(data), digest); err != nil {
		return nil, err
	}
	turn, _ := media.TurnOrientation(body.Rotate, body.Mirror) // ApplyEdit refused any other
	meta := a.metaOfEdit(ctx, who, contentSite, rel, target, original.Size, turn, crop)
	result := &editedImage{
		Site: contentSite.Name, Path: target, Ref: refOf(contentSite, target), Width: made.Width, Height: made.Height,
		Format: made.Format, Bytes: len(data), Meta: meta, Replaced: body.Replace,
	}
	a.Log.InfoContext(ctx,
		"image edited",
		"site", contentSite.Name, "from", rel, "path", target, "replaced", body.Replace, "crop", crop.String(),
		"size", fmt.Sprintf("%dx%d", made.Width, made.Height), "bytes", len(data), "user", who.User,
	)
	return result, nil
}

// replaceable says whether an image can be written over with the result of an edit in format: only in its own format,
// so that its name and every reference to it stay as they are. A GIF cannot be, since no GIF is written.
func replaceable(original media.Info, format string) error {
	switch {
	case original.Format == "gif":
		return &uploadProblem{
			Status:  http.StatusBadRequest,
			Message: "a GIF cannot be replaced; save it as a new image",
		}
	case format != original.Format:
		return &uploadProblem{
			Status:  http.StatusBadRequest,
			Message: "an image that is replaced keeps its format (" + original.Format + ")",
		}
	}
	return nil
}

// newImageTarget checks where a new image goes: a site-relative path of the site, with an ending of its format, where
// nothing is yet. It returns the cleaned path and the resource path.
func (a *API) newImageTarget(
	ctx context.Context, contentSite *site.Site, raw, format string,
) (target, full string, err error) {
	target, err = a.uploadTarget(raw)
	if err != nil {
		return "", "", &uploadProblem{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if endings := media.Extensions(format); !slices.Contains(endings, strings.ToLower(path.Ext(target))) {
		return "", "", &uploadProblem{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("a %s image ends in %s", strings.ToUpper(format), strings.Join(endings, " or ")),
		}
	}
	full = path.Join(contentSite.Root, target)
	if a.sites().ForResource(full) != contentSite {
		return "", "", &uploadProblem{Status: http.StatusBadRequest, Message: "the new image must lie inside the site"}
	}
	if exists, err := a.Raw.Exists(ctx, full); err != nil {
		return "", "", err
	} else if exists {
		return "", "", &uploadProblem{
			Status: http.StatusConflict, Message: target + " is there already", Extra: map[string]any{"exists": true},
		}
	}
	return target, full, nil
}

// metaOfEdit gives the new image at target the metadata of the original at rel: all of them, but the focal point only
// where it lies in the part, turned along with the image (turn, an EXIF orientation) and moved to its place in the
// part, and the original as its source (model.SourceField). The image that replaces the original (target = rel) keeps
// them so. What cannot be written is logged; the image is there anyway.
func (a *API) metaOfEdit(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	rel, target string,
	size media.Size,
	turn int,
	crop image.Rectangle,
) map[string]any {
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	source, err := a.metaSubjectOf(ctx, contentSite, rel)
	if err != nil {
		return map[string]any{}
	}
	values, _, err := a.readMeta(ctx, source)
	if err != nil {
		return map[string]any{}
	}
	focus, hasFocus := media.ParseFocus(values["focus"])
	delete(values, "focus")
	if turn >= 5 {
		size.Width, size.Height = size.Height, size.Width
	}
	if hasFocus {
		if moved, inside := focusInCrop(media.TurnPoint(focus, turn), size, crop); inside {
			values["focus"] = moved.String()
		}
	}
	if target != rel { // a new image remembers where it comes from
		values[model.SourceField] = refOf(contentSite, rel)
	}
	subject, err := a.metaSubjectOf(ctx, contentSite, target)
	if err == nil {
		err = a.mayWrite(ctx, who, subject.File)
	}
	if err == nil {
		var fields []schema.FieldDef
		_, fields, err = a.metaFields(ctx, contentSite, false)
		if err == nil {
			// a new image is protected like the one it was made from (see package access)
			err = a.writeMeta(access.Carry(ctx), subject, values, fields)
		}
	}
	if err != nil {
		a.Log.WarnContext(ctx, "the metadata of an edited image cannot be saved", "site", contentSite.Name,
			"path", target, "err", err)
		return map[string]any{}
	}
	return values
}

// focusInCrop moves a focal point of an image of the given size to its place in the part crop; inside=false when it
// lies outside of it.
func focusInCrop(focus media.Focus, size media.Size, crop image.Rectangle) (moved media.Focus, inside bool) {
	x := float64(size.Width) * float64(focus.X) / 100
	y := float64(size.Height) * float64(focus.Y) / 100
	if x < float64(crop.Min.X) || x > float64(crop.Max.X) || y < float64(crop.Min.Y) || y > float64(crop.Max.Y) {
		return media.Focus{}, false
	}
	return media.Focus{
		X: int(math.Round((x - float64(crop.Min.X)) / float64(crop.Dx()) * 100)),
		Y: int(math.Round((y - float64(crop.Min.Y)) / float64(crop.Dy()) * 100)),
	}, true
}

// refOf is how a page refers to the file at the site-relative path rel: ref:/… in a site, lib:/… in the library.
func refOf(contentSite *site.Site, rel string) string {
	if contentSite.IsLibrary() {
		return model.LibPrefix + rel
	}
	return "ref:" + rel
}

// ---- The focal point suggested -------------------------------------------------------------

// focusSuggestions remembers the focal points suggested for images, per file and version, so that opening the details
// of an image again costs nothing: that of Camus (see media.SuggestFocus), and that of the AI service once it was asked
// for one (see aiFocus), which is offered from then on instead. It forgets everything once it holds too much.
type focusSuggestions struct {
	mu     sync.Mutex
	points map[string]focusSuggestion
}

// focusSuggestion is a focal point suggested for an image, and by whom: "camus", or "ai" with what is there (Subject).
type focusSuggestion struct {
	Focus   media.Focus
	By      string
	Subject string
}

// The ones who suggest a focal point.
const (
	byCamus = "camus"
	byAI    = "ai"
)

const maxFocusSuggestions = 10_000

func (c *focusSuggestions) get(by, full, version string) (focusSuggestion, bool) {
	if version == "" {
		return focusSuggestion{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	suggestion, ok := c.points[by+"|"+full+"|"+version]
	return suggestion, ok
}

func (c *focusSuggestions) put(full, version string, suggestion focusSuggestion) {
	if version == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.points == nil || len(c.points) >= maxFocusSuggestions {
		c.points = map[string]focusSuggestion{}
	}
	c.points[suggestion.By+"|"+full+"|"+version] = suggestion
}

// suggestedFocus is the focal point suggested for the raster image at full, that of the AI service when it was asked
// for one; ok=false when there is none (no raster image, too large, damaged).
func (a *API) suggestedFocus(ctx context.Context, full string) (focusSuggestion, bool) {
	if !media.IsRaster(full) {
		return focusSuggestion{}, false
	}
	file, err := resource.Open(ctx, a.Raw, full)
	if err != nil {
		return focusSuggestion{}, false
	}
	defer file.Close()
	for _, by := range []string{byAI, byCamus} {
		if suggestion, ok := a.suggestions.get(by, full, file.Version); ok {
			return suggestion, true
		}
	}
	focus, err := media.SuggestFocus(file, a.maxPixels())
	if err != nil {
		return focusSuggestion{}, false
	}
	suggestion := focusSuggestion{Focus: focus, By: byCamus}
	a.suggestions.put(full, file.Version, suggestion)
	return suggestion, true
}
