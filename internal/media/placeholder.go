package media

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
)

// The placeholder of an image: what a page shows where the image will be, while it loads. Its color (the average of its
// pixels) and a tiny copy of it, a few pixels wide, which the browser stretches to the size of the image, blurred by
// stretching it. Variants makes it like a variant (FormatPlaceholder), keeps it as such, and a release holds it beside
// the variants its pages show (see publish/variants.go), so that a live server, which converts nothing, has it too.

// FormatPlaceholder is the format of the placeholder of an image among the variants (see Spec.Format): no format of
// an image a browser gets, but a Placeholder as JSON. No address asks for it (see Variants.Parse).
const FormatPlaceholder = "placeholder"

// placeholderSide is the length of the longer side of the tiny copy, in pixels: enough for where the light and the dark
// parts of the image lie, small enough to be a few hundred bytes in the page.
const placeholderSide = 12

// Placeholder is what a page shows for an image while it loads (see FormatPlaceholder).
type Placeholder struct {
	// Color is the average color of the image, as #rrggbb.
	Color string `json:"color"`
	// Image is the tiny copy as a data address (data:image/webp;base64,…), for a background stretched to the size of
	// the image.
	Image string `json:"image"`
	// Opaque: no pixel of the image lets anything through. Only such an image may have the placeholder behind it, as
	// its background: through a transparent one it would show once the image is there.
	Opaque bool `json:"opaque"`
}

// ParsePlaceholder reads a placeholder as Variants makes it.
func ParsePlaceholder(data []byte) (*Placeholder, error) {
	var placeholder Placeholder
	if err := json.Unmarshal(data, &placeholder); err != nil {
		return nil, err
	}
	return &placeholder, nil
}

// makePlaceholder makes the placeholder of the image img as it is stored (orientation, the EXIF orientation, turns it
// for display; size is its size as displayed), as JSON.
func makePlaceholder(img image.Image, orientation int, size Size, quality Quality) ([]byte, error) {
	width, height := placeholderSide, placeholderSide
	if size.Width >= size.Height {
		height = max(1, (size.Height*placeholderSide+size.Width/2)/size.Width)
	} else {
		width = max(1, (size.Width*placeholderSide+size.Height/2)/size.Height)
	}
	tiny := transform(img, orientation, image.Rect(0, 0, size.Width, size.Height), width, height)
	var red, green, blue, alpha uint64
	opaque := true
	for i := 0; i+3 < len(tiny.Pix); i += 4 {
		a := uint64(tiny.Pix[i+3])
		red += uint64(tiny.Pix[i]) * a
		green += uint64(tiny.Pix[i+1]) * a
		blue += uint64(tiny.Pix[i+2]) * a
		alpha += a
		opaque = opaque && a == 0xff
	}
	color := "#ffffff" // an image that lets everything through
	if alpha > 0 {
		color = fmt.Sprintf("#%02x%02x%02x", (red+alpha/2)/alpha, (green+alpha/2)/alpha, (blue+alpha/2)/alpha)
	}
	webp, err := encode(tiny, "webp", true, quality)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Placeholder{
		Color: color, Image: "data:image/webp;base64," + base64.StdEncoding.EncodeToString(webp), Opaque: opaque,
	})
}
