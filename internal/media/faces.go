package media

import (
	_ "embed" // the cascade of the face finder
	"image"
	"math"
	"sync"

	pigo "github.com/esimov/pigo/core"
)

// Faces for the focal point suggested (see SuggestFocus): a photo with people draws the eye to their faces. They are
// found by pigo, a face finder in pure Go, with the cascade of pico it comes with ("facefinder", trained on frontal
// faces); see THIRD_PARTY_NOTICES.md.

//go:embed facefinder
var faceCascade []byte

// faceFinder is the face finder, unpacked once. It keeps nothing of a search, so every request may use it at once.
var faceFinder = sync.OnceValues(func() (*pigo.Pigo, error) { return pigo.NewPigo().Unpack(faceCascade) })

const (
	faceSide    = 800 // the image is searched this many pixels on its longer side: faces of a group stay large enough
	faceMinSize = 20  // the smallest face looked for, in pixels of that image
	faceQuality = 5   // the score of a face from which on it counts (pigo's own threshold)
	// faceShare: a face much smaller than the largest is in the background, a passer-by or a picture on the wall
	faceShare = 0.4
)

// facesFocus is the focal point of the faces in img (the image as displayed): the middle of those in front, each by its
// size; ok=false when it has none.
func facesFocus(img *image.NRGBA) (Focus, bool) {
	finder, err := faceFinder()
	if err != nil {
		return Center, false
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	gray := make([]uint8, width*height)
	for y := range height {
		for x := range width {
			p := img.Pix[img.PixOffset(x, y):]
			gray[y*width+x] = uint8(0.299*float64(p[0]) + 0.587*float64(p[1]) + 0.114*float64(p[2]))
		}
	}
	found := finder.RunCascade(pigo.CascadeParams{
		MinSize: faceMinSize, MaxSize: min(width, height), ShiftFactor: 0.1, ScaleFactor: 1.1,
		ImageParams: pigo.ImageParams{Pixels: gray, Rows: height, Cols: width, Dim: width},
	}, 0)
	return focusOfFaces(finder.ClusterDetections(found, 0.2), width, height)
}

// focusOfFaces is the middle of the faces found in an image of width × height pixels, each counting by its size, of
// those that are faces and in front (see faceQuality, faceShare).
func focusOfFaces(found []pigo.Detection, width, height int) (Focus, bool) {
	largest := 0
	for _, face := range found {
		if face.Q > faceQuality {
			largest = max(largest, face.Scale)
		}
	}
	var weight, x, y float64
	for _, face := range found {
		if face.Q <= faceQuality || float64(face.Scale) < faceShare*float64(largest) {
			continue
		}
		size := float64(face.Scale)
		weight += size
		x += size * float64(face.Col)
		y += size * float64(face.Row)
	}
	if weight == 0 {
		return Center, false
	}
	return Focus{
		X: min(100, max(0, int(math.Round(x/weight/float64(width)*100)))),
		Y: min(100, max(0, int(math.Round(y/weight/float64(height)*100)))),
	}, true
}
