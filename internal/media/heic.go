package media

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"path"
	"strings"

	"github.com/gen2brain/h265/heic"
)

// HEIC photos (iPhones take them): no browser but Safari shows them, so an upload of one becomes a JPEG (see
// ConvertHEIC). The decoder is pure Go (github.com/gen2brain/h265, MIT).

// IsHEIC reports whether a file name is that of a HEIC or HEIF image.
func IsHEIC(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".heic" || ext == ".heif"
}

// JPEGName is the name a HEIC upload gets as a JPEG: "img-1234.heic" → "img-1234.jpg".
func JPEGName(name string) string {
	return strings.TrimSuffix(name, path.Ext(name)) + ".jpg"
}

// ConvertHEIC reads a HEIC image, upright (its rotation and mirroring applied), brings its colors into sRGB (the
// Display P3 of iPhones, by its ICC profile or the primaries it names) and encodes it as a JPEG, as good as the
// originals the image editor writes. ErrUnsupported (wrapped): no HEIC that can be read, or one larger than maxPixels.
func ConvertHEIC(file io.ReadSeeker, maxPixels int64) ([]byte, error) {
	config, err := heic.DecodeConfig(file)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, fmt.Errorf("%w: %dx%d exceeds the pixel limit", ErrUnsupported, config.Width, config.Height)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	decoded, colors, err := heic.DecodeColor(file, heic.Options{AutoRotate: true})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	img, ok := decoded.(*image.NRGBA)
	if !ok { // more than 8 bits per channel, or another model: as 8-bit NRGBA
		img = image.NewNRGBA(decoded.Bounds())
		draw.Draw(img, img.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	if matrix, ok := toSRGB(colors); ok {
		convertColors(img, matrix)
	}
	return encode(img, "jpeg", true, editQuality)
}

// The colorants of sRGB as an ICC profile holds them (XYZ, adapted to D50), the columns of its matrix to XYZ.
var srgbD50 = [9]float64{
	0.4360747, 0.3850649, 0.1430804,
	0.2225045, 0.7168786, 0.0606169,
	0.0139322, 0.0971045, 0.7141733,
}

// displayP3ToSRGB takes linear Display P3 (SMPTE EG 432-1, D65) to linear sRGB (D65).
var displayP3ToSRGB = [9]float64{
	1.2249401, -0.2249404, 0.0,
	-0.0420569, 1.0420571, 0.0,
	-0.0196376, -0.0786361, 1.0982735,
}

// toSRGB is the matrix that takes linear RGB of the color space a HEIC says to linear sRGB; ok=false when it is sRGB
// already, or one this does not know (then the colors stay as they are).
func toSRGB(colors heic.ColorInfo) ([9]float64, bool) {
	if len(colors.ICCP) > 0 {
		profile, ok := iccColorants(colors.ICCP)
		if !ok || near(profile, srgbD50) {
			return [9]float64{}, false
		}
		inverse, ok := invert(srgbD50)
		if !ok {
			return [9]float64{}, false
		}
		return multiply(inverse, profile), true
	}
	if colors.Primaries == 12 { // Display P3
		return displayP3ToSRGB, true
	}
	return [9]float64{}, false
}

// iccColorants reads the matrix of an RGB ICC profile from XYZ: its colorants rXYZ, gXYZ and bXYZ as columns; ok=false
// for a profile without them (a table-based one, say).
func iccColorants(profile []byte) ([9]float64, bool) {
	var out [9]float64
	if len(profile) < 132 {
		return out, false
	}
	count := int(binary.BigEndian.Uint32(profile[128:]))
	found := 0
	for index := 0; index < count && 132+12*index+12 <= len(profile); index++ {
		entry := profile[132+12*index:]
		column := map[string]int{"rXYZ": 0, "gXYZ": 1, "bXYZ": 2}
		col, wanted := column[string(entry[:4])]
		offset := int(binary.BigEndian.Uint32(entry[4:]))
		if !wanted || offset+20 > len(profile) || string(profile[offset:offset+4]) != "XYZ " {
			continue
		}
		for row := range 3 {
			//nolint:gosec // G115: an s15Fixed16Number of ICC is signed
			out[3*row+col] = float64(int32(binary.BigEndian.Uint32(profile[offset+8+4*row:]))) / 65536
		}
		found++
	}
	return out, found == 3
}

// near reports whether two matrices are the same to a few thousandths.
func near(a, b [9]float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > 0.003 {
			return false
		}
	}
	return true
}

func multiply(a, b [9]float64) [9]float64 {
	var out [9]float64
	for row := range 3 {
		for col := range 3 {
			for k := range 3 {
				out[3*row+col] += a[3*row+k] * b[3*k+col]
			}
		}
	}
	return out
}

func invert(matrix [9]float64) ([9]float64, bool) {
	m00, m01, m02 := matrix[0], matrix[1], matrix[2] // m<row><column>
	m10, m11, m12 := matrix[3], matrix[4], matrix[5]
	m20, m21, m22 := matrix[6], matrix[7], matrix[8]
	det := m00*(m11*m22-m12*m21) - m01*(m10*m22-m12*m20) + m02*(m10*m21-m11*m20)
	if math.Abs(det) < 1e-12 {
		return [9]float64{}, false
	}
	return [9]float64{
		(m11*m22 - m12*m21) / det, (m02*m21 - m01*m22) / det, (m01*m12 - m02*m11) / det,
		(m12*m20 - m10*m22) / det, (m00*m22 - m02*m20) / det, (m02*m10 - m00*m12) / det,
		(m10*m21 - m11*m20) / det, (m01*m20 - m00*m21) / det, (m00*m11 - m01*m10) / det,
	}, true
}

// convertColors applies matrix to the linear colors of img, in place. Both color spaces have the curve of sRGB (that
// of Display P3 is the same); what falls outside sRGB is clipped.
func convertColors(img *image.NRGBA, matrix [9]float64) {
	var linear [256]float64
	for v := range linear {
		level := float64(v) / 255
		if level <= 0.04045 {
			linear[v] = level / 12.92
		} else {
			linear[v] = math.Pow((level+0.055)/1.055, 2.4)
		}
	}
	const steps = 4096 // linear light back to the curve, in steps fine enough for 8 bits
	var curve [steps + 1]uint8
	for i := range curve {
		level := float64(i) / steps
		if level <= 0.0031308 {
			level *= 12.92
		} else {
			level = 1.055*math.Pow(level, 1/2.4) - 0.055
		}
		curve[i] = uint8(math.Round(math.Min(1, math.Max(0, level)) * 255))
	}
	back := func(v float64) uint8 { return curve[int(math.Round(math.Min(1, math.Max(0, v))*steps))] }
	for at := 0; at+3 < len(img.Pix); at += 4 {
		r, g, b := linear[img.Pix[at]], linear[img.Pix[at+1]], linear[img.Pix[at+2]]
		img.Pix[at] = back(matrix[0]*r + matrix[1]*g + matrix[2]*b)
		img.Pix[at+1] = back(matrix[3]*r + matrix[4]*g + matrix[5]*b)
		img.Pix[at+2] = back(matrix[6]*r + matrix[7]*g + matrix[8]*b)
	}
}
