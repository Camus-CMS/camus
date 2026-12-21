package media

import (
	"image"
	"image/color"
	"math"
)

// Streamender Catmull-Rom-Skalierer (separabel, premultipliziertes Float-Format).
//
// golang.org/x/image/draw creates an intermediate buffer of
// target width × source height × 32 bytes for large reductions (about 184 MB per conversion at
// 1920 px width and 3000 rows). Here source rows are filtered horizontally one after another and sorted
// into the target rows; only a small window of the filtered
// rows stays in memory (about 4 × source width values). As a result memory use depends practically
// only on the result image, not on the size of the original.

// catmullRom is the Catmull-Rom kernel (a = -0.5), support [-2, 2].
func catmullRom(x float64) float64 {
	x = math.Abs(x)
	switch {
	case x < 1:
		return 1.5*x*x*x - 2.5*x*x + 1
	case x < 2:
		return -0.5*x*x*x + 2.5*x*x - 4*x + 2
	}
	return 0
}

// axis holds, for every target index, the first source index and the normalized weights.
type axis struct {
	lo []int
	w  [][]float32
}

func newAxis(srcN, dstN int) axis {
	f := float64(srcN) / float64(dstN)
	scale := math.Max(1, f) // when shrinking, the kernel is stretched (low-pass against aliasing)
	radius := 2 * scale
	out := axis{lo: make([]int, dstN), w: make([][]float32, dstN)}
	for i := 0; i < dstN; i++ {
		center := (float64(i)+0.5)*f - 0.5
		lo, hi := int(math.Floor(center-radius)), int(math.Ceil(center+radius))
		loC, hiC := max(lo, 0), min(hi, srcN-1)
		ws := make([]float64, hiC-loC+1)
		var sum float64
		for j := lo; j <= hi; j++ {
			wgt := catmullRom((float64(j) - center) / scale)
			ws[min(max(j, 0), srcN-1)-loC] += wgt // repeat the edges: weights outside land on the edge
			sum += wgt
		}
		out.lo[i] = loC
		out.w[i] = make([]float32, len(ws))
		for k, v := range ws {
			out.w[i][k] = float32(v / sum)
		}
	}
	return out
}

// rowReader fills out (4 values per pixel: R, G, B, A on a 0–255 scale, R/G/B multiplied by A).
type rowReader func(sy int, out []float32)

// newRowReader returns a function that reads one row of src as premultiplied float32 RGBA (four values per pixel on a
// 0-255 scale). The common image types have fast paths that avoid a call per pixel; every other type (16-bit PNG, CMYK,
// ...) goes through the slower general path.
func newRowReader(src image.Image) rowReader {
	bounds := src.Bounds()
	width := bounds.Dx()
	switch src := src.(type) {
	case *image.YCbCr:
		return func(sy int, out []float32) {
			y := bounds.Min.Y + sy
			for x := 0; x < width; x++ {
				px := bounds.Min.X + x
				cb, cr := src.Cb[src.COffset(px, y)], src.Cr[src.COffset(px, y)]
				red, green, blue := color.YCbCrToRGB(src.Y[src.YOffset(px, y)], cb, cr)
				o := out[4*x : 4*x+4 : 4*x+4]
				o[0], o[1], o[2], o[3] = float32(red), float32(green), float32(blue), 255
			}
		}
	case *image.NRGBA:
		return func(sy int, out []float32) {
			p := src.Pix[src.PixOffset(bounds.Min.X, bounds.Min.Y+sy):]
			for x := 0; x < width; x++ {
				a := float32(p[4*x+3])
				f := a / 255
				o := out[4*x : 4*x+4 : 4*x+4]
				o[0], o[1], o[2], o[3] = float32(p[4*x])*f, float32(p[4*x+1])*f, float32(p[4*x+2])*f, a
			}
		}
	case *image.RGBA: // bereits premultipliziert
		return func(sy int, out []float32) {
			p := src.Pix[src.PixOffset(bounds.Min.X, bounds.Min.Y+sy):]
			for x := 0; x < 4*width; x++ {
				out[x] = float32(p[x])
			}
		}
	case *image.Gray:
		return func(sy int, out []float32) {
			p := src.Pix[src.PixOffset(bounds.Min.X, bounds.Min.Y+sy):]
			for x := 0; x < width; x++ {
				v := float32(p[x])
				o := out[4*x : 4*x+4 : 4*x+4]
				o[0], o[1], o[2], o[3] = v, v, v, 255
			}
		}
	case *image.Paletted:
		pal := make([][4]float32, len(src.Palette))
		for i, c := range src.Palette {
			n := color.NRGBAModel.Convert(c).(color.NRGBA)
			f := float32(n.A) / 255
			pal[i] = [4]float32{float32(n.R) * f, float32(n.G) * f, float32(n.B) * f, float32(n.A)}
		}
		return func(sy int, out []float32) {
			p := src.Pix[src.PixOffset(bounds.Min.X, bounds.Min.Y+sy):]
			for x := 0; x < width; x++ {
				c := pal[0]
				if int(p[x]) < len(pal) {
					c = pal[p[x]]
				}
				copy(out[4*x:4*x+4], c[:])
			}
		}
	}
	// General (slower) path, e.g. 16-bit PNG or CMYK.
	return func(sy int, out []float32) {
		for x := 0; x < width; x++ {
			r, g, bl, a := src.At(bounds.Min.X+x, bounds.Min.Y+sy).RGBA() // premultipliziert, 0–65535
			o := out[4*x : 4*x+4 : 4*x+4]
			o[0], o[1], o[2], o[3] = float32(r)/257, float32(g)/257, float32(bl)/257, float32(a)/257
		}
	}
}

// resize shrinks (or copies when the size is equal) to tw × th.
func resize(src image.Image, tw, th int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	hx, vy := newAxis(sw, tw), newAxis(sh, th)

	window := 0
	for y := range vy.w {
		window = max(window, len(vy.w[y]))
	}
	ring := make([][]float32, window+1)
	ringRow := make([]int, len(ring))
	for i := range ringRow {
		ringRow[i] = -1
	}
	read := newRowReader(src)
	scratch := make([]float32, sw*4)
	acc := make([]float32, tw*4)
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))

	for y := 0; y < th; y++ {
		for i := range acc {
			acc[i] = 0
		}
		for j, wgt := range vy.w[y] {
			sy := vy.lo[y] + j
			slot := sy % len(ring)
			if ringRow[slot] != sy { // every source row is filtered horizontally only once
				if ring[slot] == nil {
					ring[slot] = make([]float32, tw*4)
				}
				read(sy, scratch)
				hfilter(scratch, ring[slot], hx)
				ringRow[slot] = sy
			}
			row := ring[slot]
			for i := range acc {
				acc[i] += wgt * row[i]
			}
		}
		out := dst.Pix[dst.PixOffset(0, y):]
		for x := 0; x < tw; x++ {
			alpha := acc[4*x+3]
			if alpha <= 0.0005 {
				continue // fully transparent: (0,0,0,0)
			}
			k := 255 / alpha // back to non-premultiplied
			out[4*x] = clamp8(acc[4*x] * k)
			out[4*x+1] = clamp8(acc[4*x+1] * k)
			out[4*x+2] = clamp8(acc[4*x+2] * k)
			out[4*x+3] = clamp8(alpha)
		}
	}
	return dst
}

func hfilter(in, out []float32, ax axis) {
	for x := range ax.w {
		var red, green, blue, alpha float32
		base := ax.lo[x] * 4
		for k, w := range ax.w[x] {
			p := in[base+4*k : base+4*k+4 : base+4*k+4]
			red += w * p[0]
			green += w * p[1]
			blue += w * p[2]
			alpha += w * p[3]
		}
		o := out[4*x : 4*x+4 : 4*x+4]
		o[0], o[1], o[2], o[3] = red, green, blue, alpha
	}
}

func clamp8(value float32) uint8 {
	switch {
	case value <= 0:
		return 0
	case value >= 255:
		return 255
	}
	return uint8(value + 0.5)
}
