package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"

	"github.com/gen2brain/h265/heic"
)

func TestAHEICBecomesAJPEG(t *testing.T) {
	canvas := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			if x < 32 {
				canvas.SetNRGBA(x, y, color.NRGBA{220, 30, 30, 255})
			} else {
				canvas.SetNRGBA(x, y, color.NRGBA{30, 30, 220, 255})
			}
		}
	}
	var photo bytes.Buffer
	if err := heic.Encode(&photo, canvas, heic.EncodeOptions{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	data, err := ConvertHEIC(bytes.NewReader(photo.Bytes()), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 32 {
		t.Fatalf("a JPEG of 64 × 32: %v %v", img.Bounds(), err)
	}
	if r, _, b, _ := img.At(10, 16).RGBA(); r>>8 < 180 || b>>8 > 80 {
		t.Errorf("red on the left: %d %d", r>>8, b>>8)
	}
	if _, err := ConvertHEIC(bytes.NewReader(photo.Bytes()), 100); !errors.Is(err, ErrUnsupported) {
		t.Errorf("larger than the pixel limit: %v", err)
	}
	if _, err := ConvertHEIC(bytes.NewReader([]byte("no heic")), 1<<30); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no HEIC: %v", err)
	}
	if !IsHEIC("IMG_1234.HEIC") || !IsHEIC("a.heif") || IsHEIC("a.jpg") || JPEGName("/media/img-1234.heic") != "/media/img-1234.jpg" {
		t.Error("IsHEIC, JPEGName")
	}
}

// iccWithColorants builds the part of an ICC profile that toSRGB reads: the header, the tag table and the colorants.
func iccWithColorants(columns [3][3]float64) []byte {
	profile := make([]byte, 132+3*12+3*20)
	binary.BigEndian.PutUint32(profile[128:], 3)
	for index, sig := range []string{"rXYZ", "gXYZ", "bXYZ"} {
		offset := 132 + 3*12 + 20*index
		entry := profile[132+12*index:]
		copy(entry, sig)
		binary.BigEndian.PutUint32(entry[4:], uint32(offset))
		binary.BigEndian.PutUint32(entry[8:], 20)
		copy(profile[offset:], "XYZ ")
		for row := range 3 {
			binary.BigEndian.PutUint32(profile[offset+8+4*row:], uint32(int32(math.Round(columns[index][row]*65536))))
		}
	}
	return profile
}

func TestTheColorsOfDisplayP3BecomeThoseOfSRGB(t *testing.T) {
	if matrix, ok := toSRGB(heic.ColorInfo{Primaries: 12}); !ok || matrix != displayP3ToSRGB {
		t.Error("nclx: Display P3")
	}
	if _, ok := toSRGB(heic.ColorInfo{Primaries: 1}); ok {
		t.Error("nclx: sRGB stays as it is")
	}
	// The ICC profile of Display P3 (colorants adapted to D50), as iPhones embed it.
	p3 := iccWithColorants([3][3]float64{{0.5151, 0.2412, -0.0011}, {0.2919, 0.6922, 0.0419}, {0.1571, 0.0666, 0.7841}})
	matrix, ok := toSRGB(heic.ColorInfo{ICCP: p3})
	if !ok {
		t.Fatal("an ICC profile of Display P3")
	}
	for i := range matrix {
		if math.Abs(matrix[i]-displayP3ToSRGB[i]) > 0.01 {
			t.Errorf("by its ICC profile: %v, want about %v", matrix, displayP3ToSRGB)
			break
		}
	}
	srgb := iccWithColorants([3][3]float64{
		{srgbD50[0], srgbD50[3], srgbD50[6]}, {srgbD50[1], srgbD50[4], srgbD50[7]}, {srgbD50[2], srgbD50[5], srgbD50[8]},
	})
	if _, ok := toSRGB(heic.ColorInfo{ICCP: srgb}); ok {
		t.Error("an ICC profile of sRGB changes nothing")
	}
	if _, ok := toSRGB(heic.ColorInfo{ICCP: []byte("broken")}); ok {
		t.Error("a profile that cannot be read changes nothing")
	}
	// Gray stays gray; a saturated P3 green is more than sRGB can show and loses a little red.
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{128, 128, 128, 255})
	img.SetNRGBA(1, 0, color.NRGBA{60, 200, 60, 255})
	convertColors(img, displayP3ToSRGB)
	if gray := img.NRGBAAt(0, 0); gray.R != 128 || gray.G != 128 || gray.B != 128 {
		t.Errorf("gray: %v", gray)
	}
	if green := img.NRGBAAt(1, 0); green.R >= 60 || green.G <= 200 {
		t.Errorf("P3 green in sRGB: %v", green)
	}
}
