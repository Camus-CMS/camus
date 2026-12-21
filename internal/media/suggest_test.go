package media

import (
	"bytes"
	"image/color"
	"os"
	"testing"

	pigo "github.com/esimov/pigo/core"
)

// A photo of people has its focal point in the middle of their faces: here three volunteers behind an info stand in the
// demo content of the Kulturkreis, side by side.
func TestThePeopleOfAPhotoAreItsFocalPoint(t *testing.T) {
	file, err := os.Open("../../content/sites/kulturkreis/media/verein/infostand.jpg")
	if err != nil {
		t.Skip("the photo of the demo content is not there:", err)
	}
	defer file.Close()
	focus, err := SuggestFocus(file, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if focus.X < 38 || focus.X > 56 || focus.Y < 32 || focus.Y > 50 {
		t.Errorf("the faces are in the middle, a little above it; the suggestion is at %v", focus)
	}
}

func TestTheFacesInFrontCountBySize(t *testing.T) {
	found := []pigo.Detection{
		{Col: 200, Row: 100, Scale: 100, Q: 20}, // the face in front
		{Col: 400, Row: 100, Scale: 50, Q: 12},  // another, smaller one: counts half as much
		{Col: 50, Row: 300, Scale: 30, Q: 30},   // a face far back, in a picture on the wall
		{Col: 380, Row: 350, Scale: 90, Q: 3},   // no face: too low a score
	}
	focus, ok := focusOfFaces(found, 500, 400)
	if !ok || focus != (Focus{X: 53, Y: 25}) { // (200·100 + 400·50) / 150 = 267 of 500, 100 of 400
		t.Errorf("focus = %v, %v", focus, ok)
	}
	if _, ok := focusOfFaces(found[3:], 500, 400); ok {
		t.Error("a detection with too low a score is no face")
	}
}

func TestTheFocalPointSuggestedIsWhereTheImageDrawsTheEye(t *testing.T) {
	suggest := func(data []byte) Focus {
		t.Helper()
		focus, err := SuggestFocus(bytes.NewReader(data), 1<<30)
		if err != nil {
			t.Fatal(err)
		}
		return focus
	}
	// A gray wall with a colorful, busy patch low on the left.
	patch := pngImage(400, 300, func(x, y int) color.NRGBA {
		if x >= 60 && x < 140 && y >= 180 && y < 260 {
			if (x/8+y/8)%2 == 0 {
				return color.NRGBA{220, 30, 40, 255}
			}
			return color.NRGBA{30, 60, 220, 255}
		}
		return color.NRGBA{128, 128, 128, 255}
	})
	if focus := suggest(patch); focus.X < 15 || focus.X > 35 || focus.Y < 60 || focus.Y > 87 {
		t.Errorf("the patch lies at 15–35%% from the left and 60–87%% from the top, the suggestion at %v", focus)
	}
	// A face: a skin-colored oval on a blue ground, high on the right.
	face := pngImage(300, 400, func(x, y int) color.NRGBA {
		dx, dy := float64(x-220)/40, float64(y-90)/55
		if dx*dx+dy*dy <= 1 {
			return color.NRGBA{224, 172, 140, 255}
		}
		return color.NRGBA{40, 70, 120, 255}
	})
	if focus := suggest(face); focus.X < 62 || focus.X > 85 || focus.Y < 12 || focus.Y > 35 {
		t.Errorf("the face lies at about 73%% 22%%, the suggestion at %v", focus)
	}
	// Nothing that stands out: the middle.
	if focus := suggest(pngImage(200, 200, func(_, _ int) color.NRGBA { return color.NRGBA{200, 200, 200, 255} })); focus != Center {
		t.Errorf("a flat image: %v", focus)
	}
	// The suggestion is in the image as displayed: a photo stored on its side has the patch where the editor sees it.
	stored := jpegImage(160, 80, func(x, y int) color.Color { // the busy part at the right end as stored
		if x >= 120 && (x/6+y/6)%2 == 0 {
			return color.RGBA{230, 40, 40, 255}
		}
		if x >= 120 {
			return color.RGBA{40, 40, 230, 255}
		}
		return color.RGBA{120, 120, 120, 255}
	})
	if focus := suggest(withEXIF(stored, 6)); focus.Y < 65 { // turned clockwise, the right end is the bottom
		t.Errorf("the patch is at the bottom of the turned photo, the suggestion at %v", focus)
	}
}
