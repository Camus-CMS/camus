package media

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Crops in fixed aspect ratios around a focal point (see docs/DAM.md, stage 3). The ratios are a whitelist
// (media.variants.ratios), asked for as ?ar=16x9; the focal point is no parameter of the address but lies in the
// metadata of the image (the field focus), so that nobody can have arbitrary crops made.

// Focus is the focal point of an image: the point that matters most, in percent of its width and height from the top
// left corner, as the image is displayed (after the EXIF rotation). A crop keeps it where it is in the image, as CSS
// object-position does: a point a third from the left stays a third from the left of the crop, and so it is always
// inside it.
type Focus struct{ X, Y int } // 0–100 each

// Center is the focal point of an image without one of its own.
var Center = Focus{50, 50}

var focusPattern = regexp.MustCompile(`^\s*(\d{1,3})\s*%\s+(\d{1,3})\s*%\s*$`)

// ParseFocus reads a focal point as the metadata hold it: "40% 30%" (from the left, from the top).
func ParseFocus(value any) (Focus, bool) {
	text, ok := value.(string)
	if !ok {
		return Focus{}, false
	}
	match := focusPattern.FindStringSubmatch(text)
	if match == nil {
		return Focus{}, false
	}
	x, _ := strconv.Atoi(match[1])
	y, _ := strconv.Atoi(match[2])
	if x > 100 || y > 100 {
		return Focus{}, false
	}
	return Focus{x, y}, true
}

// FocusOf returns the focal point in the metadata of an image (the field focus); Center when it has none.
func FocusOf(meta map[string]any) Focus {
	if focus, ok := ParseFocus(meta["focus"]); ok {
		return focus
	}
	return Center
}

// WholeOf reports whether the metadata of an image ask for it whole (the field whole): set into another ratio on a
// blurred copy of itself instead of being cut to it, as a poster wants.
func WholeOf(meta map[string]any) bool {
	whole, _ := meta["whole"].(bool)
	return whole
}

// WholeIn reports whether an image of the size given goes whole into the ratio shape, on a blurred copy of itself,
// instead of being cut to it: when its metadata ask for that (see WholeOf), and when it stands upright and the ratio
// lies across, unless its metadata set a focal point. Cut to a wide frame, a poster or a flyer would lose most of its
// height, and with it its title and its date; a focal point says where to cut instead, as for the portrait of a
// person. An image that lies across is cut to an upright ratio as to any other: that is what a template that asks for
// one on a narrow screen wants.
func WholeIn(meta map[string]any, size Size, shape Ratio) bool {
	if WholeOf(meta) {
		return true
	}
	if _, focused := ParseFocus(meta["focus"]); focused {
		return false
	}
	return size.Height > size.Width && shape.W > shape.H
}

// String writes the focal point as the metadata hold it and as CSS object-position takes it: "40% 30%".
func (f Focus) String() string { return strconv.Itoa(f.X) + "% " + strconv.Itoa(f.Y) + "%" }

// CropVersion is the version of the crops of an image in its address (?v=): that of the file, and the focal point
// unless it is the middle, since the crops change with it while the file stays the same.
func CropVersion(version string, focus Focus) string {
	if version == "" || focus == Center {
		return version
	}
	return fmt.Sprintf("%s-%d-%d", version, focus.X, focus.Y)
}

// Ratio is the aspect ratio of a crop, width to height, as it is written ("16:10", not "8:5"); the zero value means no
// crop.
type Ratio struct{ W, H int }

// ShareRatio is the shape of the picture of a shared link (1200 × 630, og:image): always allowed besides the ratios of
// the configuration, unless crops are switched off.
var ShareRatio = Ratio{40, 21}

// PostTall is the narrowest shape every service takes for the picture of a post (Instagram takes 4:5 to 1.91:1 and
// nothing beyond): always allowed besides the ratios of the configuration, unless crops are switched off.
var PostTall = Ratio{4, 5}

// PostWide is the widest shape every service takes for the picture of a post, that of a shared link.
var PostWide = ShareRatio

// PostRatio returns the shape a picture of the size s needs for a post: PostTall for one narrower than it, PostWide for
// one wider, and the zero Ratio for one between them, which stays as it is.
func PostRatio(s Size) Ratio {
	switch {
	case s.Width*PostTall.H < s.Height*PostTall.W:
		return PostTall
	case s.Width*PostWide.H > s.Height*PostWide.W:
		return PostWide
	}
	return Ratio{}
}

var ratioPattern = regexp.MustCompile(`^\s*(\d{1,3})\s*[:x/]\s*(\d{1,3})\s*$`)

// ParseRatio reads an aspect ratio: "16:9" (templates, the configuration) or "16x9" (the address).
func ParseRatio(text string) (Ratio, bool) {
	match := ratioPattern.FindStringSubmatch(strings.ToLower(text))
	if match == nil {
		return Ratio{}, false
	}
	w, _ := strconv.Atoi(match[1])
	h, _ := strconv.Atoi(match[2])
	if w == 0 || h == 0 {
		return Ratio{}, false
	}
	return Ratio{w, h}, true
}

// reduced is the ratio in lowest terms: 16:10 and 8:5 are the same.
func (r Ratio) reduced() Ratio {
	if r.IsZero() {
		return r
	}
	d := gcd(r.W, r.H)
	return Ratio{r.W / d, r.H / d}
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// IsZero reports whether the ratio means no crop.
func (r Ratio) IsZero() bool { return r.W == 0 || r.H == 0 }

// String writes the ratio as templates and the configuration name it: "16:9".
func (r Ratio) String() string { return strconv.Itoa(r.W) + ":" + strconv.Itoa(r.H) }

// Param writes the ratio as the address asks for it: "16x9".
func (r Ratio) Param() string { return strconv.Itoa(r.W) + "x" + strconv.Itoa(r.H) }

// Crop returns the size of the largest part of an image of the given size that has the ratio: the whole width or the
// whole height of the image.
func (r Ratio) Crop(size Size) Size {
	if r.IsZero() || size.Width <= 0 || size.Height <= 0 {
		return size
	}
	if size.Width*r.H > size.Height*r.W { // wider than the ratio: the height stays
		return Size{
			max(1, min(size.Width, int(math.Round(float64(size.Height)*float64(r.W)/float64(r.H))))), size.Height,
		}
	}
	return Size{size.Width, max(1, min(size.Height, int(math.Round(float64(size.Width)*float64(r.H)/float64(r.W)))))}
}

// Contain returns the size of the smallest area with the ratio that holds an image of the given size whole: its whole
// width or its whole height, and more of the other.
func (r Ratio) Contain(size Size) Size {
	if r.IsZero() || size.Width <= 0 || size.Height <= 0 {
		return size
	}
	if size.Width*r.H > size.Height*r.W { // wider than the ratio: the width stays
		return Size{size.Width, max(size.Height, r.HeightFor(size.Width))}
	}
	return Size{max(size.Width, int(math.Round(float64(size.Height)*float64(r.W)/float64(r.H)))), size.Height}
}

// HeightFor returns the height of a crop with the ratio that is width wide.
func (r Ratio) HeightFor(width int) int {
	return max(1, int(math.Round(float64(width)*float64(r.H)/float64(r.W))))
}

// cropRect places a crop of the size crop in an image of the size s (both as displayed) so that the focal point keeps
// its place, as CSS object-position does: the part left of the crop is the focal point's share of what is cut away.
func cropRect(s, crop Size, focus Focus) image.Rectangle {
	x := int(math.Round(float64(s.Width-crop.Width) * float64(focus.X) / 100))
	y := int(math.Round(float64(s.Height-crop.Height) * float64(focus.Y) / 100))
	return image.Rect(x, y, x+crop.Width, y+crop.Height)
}

// sensorRect turns a rectangle of the image as displayed into one of the stored pixels (the sensor), which the EXIF
// orientation turns and mirrors (see orientImage); width and height are those of the stored pixels.
func sensorRect(shown image.Rectangle, orientation, width, height int) image.Rectangle {
	x0, y0, x1, y1 := shown.Min.X, shown.Min.Y, shown.Max.X, shown.Max.Y
	switch orientation {
	case 2:
		return image.Rect(width-x1, y0, width-x0, y1)
	case 3:
		return image.Rect(width-x1, height-y1, width-x0, height-y0)
	case 4:
		return image.Rect(x0, height-y1, x1, height-y0)
	case 5:
		return image.Rect(y0, x0, y1, x1)
	case 6:
		return image.Rect(y0, height-x1, y1, height-x0)
	case 7:
		return image.Rect(width-y1, height-x1, width-y0, height-x0)
	case 8:
		return image.Rect(width-y1, x0, width-y0, x1)
	}
	return shown
}

// subImage returns the part of src (relative to its top left corner) without copying where the type allows it.
func subImage(src image.Image, part image.Rectangle) image.Image {
	bounds := src.Bounds()
	part = part.Add(bounds.Min).Intersect(bounds)
	if part == bounds {
		return src
	}
	if sub, ok := src.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return sub.SubImage(part)
	}
	out := image.NewNRGBA(image.Rect(0, 0, part.Dx(), part.Dy()))
	draw.Draw(out, out.Bounds(), src, part.Min, draw.Src)
	return out
}
