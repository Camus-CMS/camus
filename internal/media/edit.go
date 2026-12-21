package media

import (
	"errors"
	"fmt"
	"image"
	"io"
)

// Editing an image into a new one (see docs/DAM.md, stage 3): a part of it, cut out and shrunk, saved as a file of its
// own. Unlike a variant it is made once, by an editor, and kept as a medium with metadata of its own; the variants of
// the site are then made from it like from any other image.

// Edit is what becomes of an image: how it is turned (a multiple of 90 degrees clockwise, then mirrored left to right),
// the part cut out of it, in pixels of the image as it is displayed (after the EXIF rotation and the turn), the size
// that part is shrunk to, and the format of the result.
type Edit struct {
	Rotate        int  // 0, 90, 180 or 270
	Mirror        bool // left to right, after the rotation
	Crop          image.Rectangle
	Width, Height int
	Format        string // jpeg | png | webp; "" keeps that of the original (a GIF becomes a PNG)
}

// orientations are the eight EXIF orientations as matrices that take a point of the stored image (around its middle)
// to the displayed one (see orientImage): {a, b, c, d} maps (x, y) to (a·x + b·y, c·x + d·y).
var orientations = [9][4]int{
	1: {1, 0, 0, 1},
	2: {-1, 0, 0, 1},
	3: {-1, 0, 0, -1},
	4: {1, 0, 0, -1},
	5: {0, 1, 1, 0},
	6: {0, -1, 1, 0},
	7: {0, -1, -1, 0},
	8: {0, 1, -1, 0},
}

// orientationOf is the EXIF orientation of a matrix of orientations.
func orientationOf(m [4]int) int {
	for code := 1; code <= 8; code++ {
		if orientations[code] == m {
			return code
		}
	}
	return 1
}

// then is the orientation that turns a stored image first by first and then by second.
func then(first, second int) int {
	a, b := orientations[second], orientations[first]
	return orientationOf([4]int{
		a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
	})
}

// TurnOrientation is the EXIF orientation of a turn: rotate degrees clockwise (a multiple of 90), then mirrored left to
// right; ok=false when rotate is no multiple of 90.
func TurnOrientation(rotate int, mirror bool) (int, bool) {
	rotate = (rotate%360 + 360) % 360
	if rotate%90 != 0 {
		return 1, false
	}
	code := 1
	for range rotate / 90 {
		code = then(code, 6)
	}
	if mirror {
		code = then(code, 2)
	}
	return code, true
}

// TurnPoint moves a point of an image, in percent of its width and height, to its place after the turn of the
// orientation (an image turned a quarter is as wide as it was high, and the percentages follow it).
func TurnPoint(focus Focus, orientation int) Focus {
	m := orientations[orientation]
	x, y := focus.X-50, focus.Y-50
	return Focus{X: m[0]*x + m[1]*y + 50, Y: m[2]*x + m[3]*y + 50}
}

// editQuality is how a new image is encoded: better than its variants, since it is an original that variants are made
// from, and every encoding loses a little.
var editQuality = Quality{JPEG: 90, WebP: 90}

// ErrBadEdit means an edit that does not fit the image: a part outside it, a size larger than the part or out of its
// proportions, a format that is not offered.
var ErrBadEdit = errors.New("invalid edit")

// ReadInfo reads the format of an image, its size as displayed and whether it is lossy, without decoding it.
// ErrUnsupported (wrapped) means: no raster image that can be read.
func ReadInfo(file io.ReadSeeker) (Info, error) { return readInfo(file) }

// EditFormat is the format of the result of an edit that asks for format ("": that of the original, a GIF becomes a
// PNG); "" when the format is not offered.
func EditFormat(original Info, format string) string {
	if format == "" {
		format = original.Format
	}
	switch format {
	case "jpeg", "png", "webp":
		return format
	case "jpg":
		return "jpeg"
	case "gif":
		return "png"
	}
	return ""
}

// Extensions returns the file endings a format is written with, the usual one first.
func Extensions(format string) []string {
	switch format {
	case "jpeg":
		return []string{".jpg", ".jpeg"}
	case "png":
		return []string{".png"}
	case "webp":
		return []string{".webp"}
	}
	return nil
}

// ApplyEdit turns the image in file, cuts the part out of it, shrinks it and encodes it. An image larger than maxPixels
// is not edited (ErrUnsupported), like an animated GIF. It returns the new file and what it is.
func ApplyEdit(file io.ReadSeeker, edit Edit, maxPixels int64) ([]byte, Info, error) {
	original, err := readInfo(file)
	if err != nil {
		return nil, Info{}, err
	}
	if int64(original.Width)*int64(original.Height) > maxPixels {
		return nil, Info{}, fmt.Errorf(
			"%w: %dx%d exceeds the pixel limit", ErrUnsupported, original.Width, original.Height)
	}
	turn, ok := TurnOrientation(edit.Rotate, edit.Mirror)
	if !ok {
		return nil, Info{}, fmt.Errorf("%w: the image turns in quarters only (0, 90, 180, 270)", ErrBadEdit)
	}
	turned := original
	if turn >= 5 {
		turned.Width, turned.Height = original.Height, original.Width
	}
	if err := checkEdit(turned, edit); err != nil {
		return nil, Info{}, err
	}
	format := EditFormat(original, edit.Format)
	if format == "" {
		return nil, Info{}, fmt.Errorf("%w: the format must be jpeg, png or webp", ErrBadEdit)
	}
	img, err := decode(file, original.Format)
	if err != nil {
		return nil, Info{}, err
	}
	out := transform(img, then(original.Orientation, turn), edit.Crop, edit.Width, edit.Height)
	lossy := original.Lossy && format != "png"
	if format == "jpeg" {
		lossy = true
	}
	data, err := encode(out, format, lossy, editQuality)
	if err != nil {
		return nil, Info{}, err
	}
	return data, Info{Size: Size{edit.Width, edit.Height}, Format: format, Orientation: 1, Lossy: lossy}, nil
}

// checkEdit: the part lies in the image, and the size is no larger than the part and keeps its proportions (to a
// pixel, which a size like 1200 × 630 needs).
func checkEdit(original Info, edit Edit) error {
	crop := edit.Crop
	if crop.Empty() || !crop.In(image.Rect(0, 0, original.Width, original.Height)) {
		return fmt.Errorf("%w: the part must lie in the image (%d × %d)", ErrBadEdit, original.Width, original.Height)
	}
	if edit.Width < 1 || edit.Height < 1 || edit.Width > crop.Dx() || edit.Height > crop.Dy() {
		return fmt.Errorf("%w: the size must be between 1 × 1 and that of the part (%d × %d); images are not enlarged",
			ErrBadEdit, crop.Dx(), crop.Dy())
	}
	height := float64(edit.Width) * float64(crop.Dy()) / float64(crop.Dx())
	if diff := height - float64(edit.Height); diff > 1 || diff < -1 {
		return fmt.Errorf("%w: %d × %d does not keep the proportions of the part (%d × %d)",
			ErrBadEdit, edit.Width, edit.Height, crop.Dx(), crop.Dy())
	}
	return nil
}
