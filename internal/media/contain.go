package media

import (
	"image"
	"image/draw"
	"math"
)

// An image set whole into another shape (Spec.Contain) instead of being cut to it: a poster keeps all it says. What
// the image leaves free is not an empty bar but the image once more, enlarged to fill the area, blurred and a little
// darker, as the services do with pictures of another shape.

const (
	blurShrink = 32 // the background is blurred at a 32nd of its size, where a wide blur is cheap
	blurRadius = 2  // in pixels of that small copy: about 80 pixels of a picture 1280 wide
)

// contain sets an image whole into width × height: in the middle, as large as it fits, on a blurred copy of itself.
// size is the size of the image as displayed (after the EXIF orientation).
func contain(src image.Image, orientation int, size Size, width, height int) *image.NRGBA {
	fit := Size{width, height}
	if size.Width*height > size.Height*width { // wider than the area: as wide as it
		fit.Height = max(1, int(math.Round(float64(size.Height)*float64(width)/float64(size.Width))))
	} else {
		fit.Width = max(1, int(math.Round(float64(size.Width)*float64(height)/float64(size.Height))))
	}
	front := transform(src, orientation, image.Rect(0, 0, size.Width, size.Height), fit.Width, fit.Height)
	// The background is the middle of the image in the shape of the area, made small, blurred and enlarged again.
	cover := Ratio{width, height}.Crop(fit)
	small := resize(subImage(front, cropRect(fit, cover, Center)), max(1, width/blurShrink), max(1, height/blurShrink))
	blur(small, blurRadius)
	dim(small)
	out := resize(small, width, height)
	at := image.Pt((width-fit.Width)/2, (height-fit.Height)/2)
	if !front.Opaque() {
		draw.Draw(out, front.Bounds().Add(at), front, image.Point{}, draw.Over)
		return out
	}
	for y := range fit.Height {
		copy(out.Pix[out.PixOffset(at.X, at.Y+y):], front.Pix[front.PixOffset(0, y):front.PixOffset(fit.Width, y)])
	}
	return out
}

// blur softens an image in place with three passes of a box blur in each direction, which comes close to a Gaussian
// blur. The edges repeat.
func blur(img *image.NRGBA, radius int) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	line := make([]uint8, 4*max(width, height))
	for range 3 {
		for y := range height {
			boxLine(img.Pix[img.PixOffset(0, y):], 4, width, radius, line)
		}
		for x := range width {
			boxLine(img.Pix[img.PixOffset(x, 0):], img.Stride, height, radius, line)
		}
	}
}

// boxLine blurs the count pixels that lie step bytes apart in pix: each becomes the mean of itself and the radius
// pixels on either side of it.
func boxLine(pix []uint8, step, count, radius int, line []uint8) {
	for i := range count {
		copy(line[4*i:4*i+4], pix[i*step:i*step+4])
	}
	span := 2*radius + 1
	for i := range count {
		var sum [4]int
		for k := i - radius; k <= i+radius; k++ {
			at := 4 * min(max(k, 0), count-1)
			for c := range 4 {
				sum[c] += int(line[at+c])
			}
		}
		for c := range 4 {
			pix[i*step+c] = uint8((sum[c] + span/2) / span) //nolint:gosec // G115: the average of bytes
		}
	}
}

// dim darkens an image to four fifths of its brightness, so that what lies on it stands out.
func dim(img *image.NRGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		for c := range 3 {
			img.Pix[i+c] = uint8(int(img.Pix[i+c]) * 4 / 5) //nolint:gosec // G115: four fifths of a byte
		}
	}
}
