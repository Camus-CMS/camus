package media

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"testing"

	xdraw "golang.org/x/image/draw"
)

// texturedImage: gradients, fine stripes, a hard edge and a half-transparent area.
func texturedImage(width, height int, withAlpha bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			across, down := float64(x)/float64(width), float64(y)/float64(height)
			pixel := color.NRGBA{
				R: uint8(127 + 120*math.Sin(across*18+down*3)),
				G: uint8(255 * down),
				B: uint8(127 + 100*math.Sin(float64(x)*0.9)*math.Cos(float64(y)*0.7)),
				A: 255,
			}
			if across > 0.5 && across < 0.52 {
				pixel = color.NRGBA{250, 250, 250, 255} // a hard vertical edge
			}
			if withAlpha && down > 0.4 && down < 0.7 && across < 0.5 {
				pixel.A = uint8(40 + 200*across)
			}
			img.SetNRGBA(x, y, pixel)
		}
	}
	return img
}

// meanAbsDiff compares both results as non-premultiplied values, weighted by opacity.
func meanAbsDiff(got, want *image.NRGBA) float64 {
	var sum, weightSum float64
	for i := 0; i < len(got.Pix); i += 4 {
		wgt := float64(min(got.Pix[i+3], want.Pix[i+3])) / 255
		for c := 0; c < 3; c++ {
			sum += wgt * math.Abs(float64(got.Pix[i+c])-float64(want.Pix[i+c]))
		}
		sum += math.Abs(float64(got.Pix[i+3]) - float64(want.Pix[i+3]))
		weightSum += 3*wgt + 1
	}
	return sum / weightSum
}

func TestResizeMatchesTheReferenceScaler(t *testing.T) {
	for _, tc := range []struct {
		name         string
		sw, sh, w, h int
		alpha        bool
	}{
		{"strong downscale", 1600, 1000, 320, 200, false},
		{"mild downscale", 800, 600, 640, 480, false},
		{"odd sizes", 1001, 777, 333, 259, false},
		{"with transparency", 900, 600, 300, 200, true},
	} {
		src := texturedImage(tc.sw, tc.sh, tc.alpha)
		got := resize(src, tc.w, tc.h)
		ref := image.NewNRGBA(image.Rect(0, 0, tc.w, tc.h))
		xdraw.CatmullRom.Scale(ref, ref.Bounds(), src, src.Bounds(), xdraw.Src, nil)
		if d := meanAbsDiff(got, ref); d > 1.6 {
			t.Errorf("%s: mean abs difference to x/image is %.2f (of 255), want <= 1.6", tc.name, d)
		} else {
			t.Logf("%s: mean abs difference to x/image %.3f", tc.name, d)
		}
	}
}

func TestResizeProperties(t *testing.T) {
	// Same size: exact copy.
	src := texturedImage(120, 80, true)
	same := resize(src, 120, 80)
	for i := range src.Pix {
		if src.Pix[i] != same.Pix[i] && src.Pix[i+(3-i%4)] != 0 { // the invisible color at A=0 does not matter
			t.Fatalf("same size must be an exact copy (byte %d: %d vs %d)", i, src.Pix[i], same.Pix[i])
		}
	}
	// A single color stays a single color (the weights are normalized).
	flat := image.NewNRGBA(image.Rect(0, 0, 500, 300))
	for i := 0; i < len(flat.Pix); i += 4 {
		copy(flat.Pix[i:], []byte{10, 120, 230, 255})
	}
	out := resize(flat, 77, 51)
	for i := 0; i < len(out.Pix); i += 4 {
		if out.Pix[i] != 10 || out.Pix[i+1] != 120 || out.Pix[i+2] != 230 || out.Pix[i+3] != 255 {
			t.Fatalf("flat image changed at pixel %d: %v", i/4, out.Pix[i:i+4])
		}
	}
	// Transparency: a red, fully transparent field next to opaque blue must not produce
	// dark or red fringes at the border (computing in premultiplied values).
	edge := image.NewNRGBA(image.Rect(0, 0, 400, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 400; x++ {
			if x < 200 {
				edge.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 0})
			} else {
				edge.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 255})
			}
		}
	}
	resized := resize(edge, 100, 25)
	for x := 0; x < 100; x++ {
		p := resized.NRGBAAt(x, 12)
		if p.A > 8 && (p.R > 8 || p.B < 240) {
			t.Fatalf("pixel %d on the edge has a color fringe: %v", x, p)
		}
	}
	if resized.NRGBAAt(10, 12).A != 0 || resized.NRGBAAt(90, 12).A != 255 {
		t.Error("fully transparent and fully opaque areas must stay so")
	}
	// Output size exactly as requested, even for extreme aspect ratios.
	for _, sz := range [][2]int{{1, 1}, {16, 9}, {1, 40}, {40, 1}} {
		if o := resize(texturedImage(2000, 100, false), sz[0], sz[1]); o.Bounds().Dx() != sz[0] || o.Bounds().Dy() != sz[1] {
			t.Errorf("size %v: got %v", sz, o.Bounds())
		}
	}
}

func TestResizeAllPixelFormats(t *testing.T) {
	const width, height = 64, 48
	nrgba := texturedImage(width, height, true)
	rgba := image.NewRGBA(nrgba.Bounds())
	gray := image.NewGray(nrgba.Bounds())
	ycc := image.NewYCbCr(nrgba.Bounds(), image.YCbCrSubsampleRatio420)
	pal := image.NewPaletted(nrgba.Bounds(), color.Palette{color.NRGBA{0, 0, 0, 255}, color.NRGBA{255, 255, 255, 255}, color.NRGBA{255, 0, 0, 0}})
	rgba64 := image.NewRGBA64(nrgba.Bounds())
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := nrgba.NRGBAAt(x, y)
			rgba.Set(x, y, c)
			rgba64.Set(x, y, c)
			gray.Set(x, y, color.GrayModel.Convert(color.NRGBA{c.R, c.R, c.R, 255}))
			ycc.Y[ycc.YOffset(x, y)] = c.R
			ycc.Cb[ycc.COffset(x, y)], ycc.Cr[ycc.COffset(x, y)] = 128, 128
			pal.SetColorIndex(x, y, uint8((x/8+y/8)%2))
		}
	}
	for name, src := range map[string]image.Image{"nrgba": nrgba, "rgba": rgba, "rgba64 (generic)": rgba64, "gray": gray, "ycbcr": ycc, "paletted": pal} {
		out := resize(src, 32, 24)
		if out.Bounds().Dx() != 32 || out.Bounds().Dy() != 24 {
			t.Errorf("%s: wrong size", name)
		}
		var sum int
		for i := 0; i < len(out.Pix); i += 4 {
			sum += int(out.Pix[i+3])
		}
		if sum == 0 {
			t.Errorf("%s: result is empty", name)
		}
	}
	// The fast paths must deliver the same as the general one.
	generic := resize(rgba64, 32, 24)
	for name, src := range map[string]image.Image{"nrgba": nrgba, "rgba": rgba} {
		if d := meanAbsDiff(resize(src, 32, 24), generic); d > 1.0 {
			t.Errorf("%s fast path differs from the generic path by %.2f", name, d)
		}
	}
}

// The reason for our own scaler: memory must not grow with the size of the original.
func TestResizeMemoryIsBoundedByTheResult(t *testing.T) {
	src := texturedImage(3000, 2000, false)
	measure := func(f func()) uint64 {
		runtime.GC()
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	ours := measure(func() { _ = resize(src, 1920, 1280) })
	ref := measure(func() {
		d := image.NewNRGBA(image.Rect(0, 0, 1920, 1280))
		xdraw.CatmullRom.Scale(d, d.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	})
	result := uint64(1920 * 1280 * 4)
	t.Logf("allocated for 3000x2000 -> 1920x1280: ours %.1f MB, x/image %.1f MB (result itself %.1f MB)", float64(ours)/1e6, float64(ref)/1e6, float64(result)/1e6)
	if ours > result+result/4 {
		t.Errorf("allocation must stay close to the result size: %d vs %d", ours, result)
	}
	if ours*3 > ref {
		t.Errorf("expected at least 3x less allocation than x/image: %d vs %d", ours, ref)
	}
}
