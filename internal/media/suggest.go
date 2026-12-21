package media

import (
	"fmt"
	"image"
	"io"
	"math"
)

// Suggesting a focal point (see docs/DAM.md, stage 3): where an image draws the eye, found without any service. The
// faces first (see facesFocus): a photo with people has its focal point in the middle of their faces. Else the image is
// looked at small; every pixel scores for its detail (edges), its color and skin tones (hands, a face turned away), a
// little less towards the borders, and the window with the most of it gives the focal point, at the middle of its
// score. A suggestion only (principle 6 of docs/DAM.md): an editor takes it over or not. A site that lets the AI
// service look at its images gets the suggestion of the model instead (see ai.Service.SuggestFocus).

const (
	suggestSide   = 96   // the image is looked at this many pixels on its longer side
	suggestWindow = 0.35 // the window looked for, as a share of each side
)

// SuggestFocus reads the image in file and suggests its focal point; Center for an image that has nothing that stands
// out. An image larger than maxPixels is not looked at (ErrUnsupported).
func SuggestFocus(file io.ReadSeeker, maxPixels int64) (Focus, error) {
	info, err := readInfo(file)
	if err != nil {
		return Center, err
	}
	if int64(info.Width)*int64(info.Height) > maxPixels {
		return Center, fmt.Errorf("%w: %dx%d exceeds the pixel limit", ErrUnsupported, info.Width, info.Height)
	}
	img, err := decode(file, info.Format)
	if err != nil {
		return Center, err
	}
	whole := image.Rect(0, 0, info.Width, info.Height)
	scale := math.Min(1, float64(faceSide)/float64(max(info.Width, info.Height)))
	searched := transform(img, info.Orientation, whole,
		max(1, int(math.Round(float64(info.Width)*scale))), max(1, int(math.Round(float64(info.Height)*scale))))
	if focus, ok := facesFocus(searched); ok {
		return focus, nil
	}
	scale = math.Min(1, float64(suggestSide)/float64(max(info.Width, info.Height)))
	width := max(3, int(math.Round(float64(info.Width)*scale)))
	height := max(3, int(math.Round(float64(info.Height)*scale)))
	small := transform(img, info.Orientation, whole, width, height)
	return focusOf(interest(small)), nil
}

// interest scores every pixel of img for how much it draws the eye.
func interest(img *image.NRGBA) [][]float64 {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	light := make([][]float64, height)
	scores := make([][]float64, height)
	for y := range height {
		light[y] = make([]float64, width)
		scores[y] = make([]float64, width)
		for x := range width {
			p := img.Pix[img.PixOffset(x, y):]
			red, green, blue, alpha := float64(p[0]), float64(p[1]), float64(p[2]), float64(p[3])/255
			light[y][x] = (0.299*red + 0.587*green + 0.114*blue) * alpha
			high, low := math.Max(red, math.Max(green, blue)), math.Min(red, math.Min(green, blue))
			saturation := 0.0
			if high > 0 {
				saturation = (high - low) / high * (high / 255) // dark pixels have no color to speak of
			}
			skin := 0.0
			if red > 95 && green > 40 && blue > 20 && high-low > 15 && math.Abs(red-green) > 15 &&
				red > green && red > blue {
				skin = 1
			}
			scores[y][x] = (0.3*saturation + 0.6*skin) * alpha
		}
	}
	for y := 1; y < height-1; y++ { // the edges: the gradient of the light (Sobel)
		for x := 1; x < width-1; x++ {
			gx := light[y-1][x+1] + 2*light[y][x+1] + light[y+1][x+1] -
				light[y-1][x-1] - 2*light[y][x-1] - light[y+1][x-1]
			gy := light[y+1][x-1] + 2*light[y+1][x] + light[y+1][x+1] -
				light[y-1][x-1] - 2*light[y-1][x] - light[y-1][x+1]
			scores[y][x] += math.Min(1, math.Hypot(gx, gy)/(4*255))
		}
	}
	for y := range height { // a little less towards the borders, where the eye goes last
		for x := range width {
			dx, dy := float64(x)/float64(width-1)-0.5, float64(y)/float64(height-1)-0.5
			scores[y][x] *= 1 - 0.6*(dx*dx+dy*dy)
		}
	}
	return scores
}

// focusOf finds the window with the most interest (through a summed-area table) and returns the middle of its interest
// as a focal point; Center when there is hardly any interest at all.
func focusOf(scores [][]float64) Focus {
	height, width := len(scores), len(scores[0])
	sums := make([][]float64, height+1) // sums[y][x]: the scores above and left of (x, y)
	for y := range sums {
		sums[y] = make([]float64, width+1)
	}
	total := 0.0
	for y := range height {
		for x := range width {
			sums[y+1][x+1] = scores[y][x] + sums[y][x+1] + sums[y+1][x] - sums[y][x]
			total += scores[y][x]
		}
	}
	if total < 0.5 {
		return Center // flat: nothing stands out
	}
	windowW, windowH := max(1, int(float64(width)*suggestWindow)), max(1, int(float64(height)*suggestWindow))
	best, bestX, bestY := -1.0, 0, 0
	for y := 0; y+windowH <= height; y++ {
		for x := 0; x+windowW <= width; x++ {
			sum := sums[y+windowH][x+windowW] - sums[y][x+windowW] - sums[y+windowH][x] + sums[y][x]
			if sum > best {
				best, bestX, bestY = sum, x, y
			}
		}
	}
	var weight, cx, cy float64
	for y := bestY; y < bestY+windowH; y++ {
		for x := bestX; x < bestX+windowW; x++ {
			weight += scores[y][x]
			cx += scores[y][x] * (float64(x) + 0.5)
			cy += scores[y][x] * (float64(y) + 0.5)
		}
	}
	if weight <= 0 {
		return Center
	}
	return Focus{
		X: min(100, max(0, int(math.Round(cx/weight/float64(width)*100)))),
		Y: min(100, max(0, int(math.Round(cy/weight/float64(height)*100)))),
	}
}
