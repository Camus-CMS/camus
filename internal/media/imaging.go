package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/gen2brain/avif"
	"github.com/gen2brain/webp"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// Size is width and height as displayed (after the EXIF rotation).
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Info describes an image file without decoding it completely.
type Info struct {
	Size
	Format      string // jpeg | png | gif | webp
	Orientation int    // EXIF 1–8
	// Lossy: the file is compressed with losses (JPEG, lossy WebP), like a photo. Its variants may be so as well (lossy
	// WebP, AVIF); those of a lossless file (PNG, GIF, lossless WebP: graphics, text, screenshots) stay lossless.
	Lossy bool
}

// ErrUnsupported means the image cannot be converted (not a raster image, animated,
// too large, damaged). The caller then serves the original.
var ErrUnsupported = errors.New("image cannot be converted")

// readInfo reads format, dimensions and orientation from the start of the file.
func readInfo(file io.ReadSeeker) (Info, error) {
	head := make([]byte, 128<<10) // EXIF sits at the very beginning
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	cfg, format, err := image.DecodeConfig(file)
	if err != nil {
		return Info{}, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	imageInfo := Info{Size: Size{cfg.Width, cfg.Height}, Format: format, Orientation: 1}
	switch format {
	case "jpeg":
		imageInfo.Orientation, imageInfo.Lossy = exifOrientation(head), true
	case "webp":
		imageInfo.Lossy = lossyWebP(head)
	}
	if imageInfo.Orientation >= 5 { // Achsen vertauscht
		imageInfo.Width, imageInfo.Height = imageInfo.Height, imageInfo.Width
	}
	return imageInfo, nil
}

// lossyWebP reports whether a WebP file holds a lossy image (a "VP8 " chunk) rather than a lossless one ("VP8L"). An
// extended file (VP8X) names its chunks after the header: alpha, color profile and metadata first, then the image.
func lossyWebP(head []byte) bool {
	for at := 12; at+8 <= len(head); {
		size := int(binary.LittleEndian.Uint32(head[at+4:]))
		switch string(head[at : at+4]) {
		case "VP8 ":
			return true
		case "VP8L":
			return false
		}
		at += 8 + size + size&1 // chunks are padded to an even length
	}
	return false
}

// decode reads the whole image. Multi-frame GIFs are animated and are not converted: that is found out by counting the
// frames first, without decompressing them, so a large animation costs a read of the file and not the decoding of every
// frame.
func decode(file io.ReadSeeker, format string) (image.Image, error) {
	if format == "gif" {
		frames, err := gifFrames(file, 2)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
		}
		if frames != 1 {
			return nil, fmt.Errorf("%w: animated gif", ErrUnsupported)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		img, err := gif.Decode(file) // the first (and only) frame
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
		}
		return img, nil
	}
	img, _, err := image.Decode(file)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	return img, nil
}

// gifFrames counts the frames of a GIF, up to limit, by walking its blocks (header, color tables, extensions, image
// descriptors) and skipping the compressed image data. It reads the whole file in the worst case, but decodes nothing.
func gifFrames(r io.Reader, limit int) (int, error) {
	in := bufio.NewReader(r)
	var head [13]byte // signature, version and the logical screen descriptor
	if _, err := io.ReadFull(in, head[:]); err != nil {
		return 0, err
	}
	if string(head[:3]) != "GIF" {
		return 0, errors.New("not a gif")
	}
	if err := skipColorTable(in, head[10]); err != nil {
		return 0, err
	}
	frames := 0
	for {
		block, err := in.ReadByte()
		if err != nil {
			return frames, err
		}
		switch block {
		case 0x21: // extension: a label, then data sub-blocks
			if _, err := in.ReadByte(); err != nil {
				return frames, err
			}
			if err := skipSubBlocks(in); err != nil {
				return frames, err
			}
		case 0x2C:
			// image descriptor: position, size, flags, maybe a local color table, the LZW code size, then the data
			frames++
			if frames >= limit {
				return frames, nil
			}
			var descriptor [9]byte
			if _, err := io.ReadFull(in, descriptor[:]); err != nil {
				return frames, err
			}
			if err := skipColorTable(in, descriptor[8]); err != nil {
				return frames, err
			}
			if _, err := in.ReadByte(); err != nil {
				return frames, err
			}
			if err := skipSubBlocks(in); err != nil {
				return frames, err
			}
		case 0x3B: // trailer
			return frames, nil
		default:
			return frames, fmt.Errorf("gif: unknown block 0x%02x", block)
		}
	}
}

// skipColorTable skips the color table that the flags byte of a screen or image descriptor announces (3 · 2^(n+1)
// bytes).
func skipColorTable(in *bufio.Reader, flags byte) error {
	if flags&0x80 == 0 {
		return nil
	}
	_, err := in.Discard(3 << (flags&0x07 + 1))
	return err
}

// skipSubBlocks skips a sequence of data sub-blocks (a length byte, that many bytes, …, ended by a length of 0).
func skipSubBlocks(in *bufio.Reader) error {
	for {
		size, err := in.ReadByte()
		if err != nil {
			return err
		}
		if size == 0 {
			return nil
		}
		if _, err := in.Discard(int(size)); err != nil {
			return err
		}
	}
}

// transform cuts the part crop out of the image (as displayed, after the EXIF orientation), scales it to width × height
// (never larger than the part) and applies the orientation. It cuts and shrinks first and rotates afterwards, which is
// cheaper.
func transform(src image.Image, orientation int, crop image.Rectangle, width, height int) *image.NRGBA {
	bounds := src.Bounds()
	part := subImage(src, sensorRect(crop, orientation, bounds.Dx(), bounds.Dy()))
	tw, th := width, height // target size in the sensor coordinate system
	if orientation >= 5 {
		tw, th = height, width
	}
	return orientImage(resize(part, tw, th), orientation)
}

// orientImage rotates/mirrors according to the eight EXIF orientations.
func orientImage(src *image.NRGBA, orientation int) *image.NRGBA {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := width, height
	if orientation >= 5 {
		dw, dh = height, width
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = width-1-x, y
			case 3:
				sx, sy = width-1-x, height-1-y
			case 4:
				sx, sy = x, height-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, height-1-x
			case 7:
				sx, sy = width-1-y, height-1-x
			case 8:
				sx, sy = width-1-y, x
			}
			si := src.PixOffset(sx, sy)
			di := dst.PixOffset(x, y)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// Quality is how the lossy formats are encoded (0–100 each).
type Quality struct{ JPEG, WebP, AVIF int }

// avifSpeed is the speed of the AVIF encoder (0–10): fast, since a variant is made while a visitor may wait for it.
const avifSpeed = 8

// Encoders says where the encoders of WebP and AVIF come from: "system" for the shared library of the system (libwebp,
// libavif 1.1 or newer; several times faster for AVIF), else "built-in" and why the library was not taken.
func Encoders() (webpFrom, avifFrom string) {
	from := func(err error) string {
		if err == nil {
			return "system"
		}
		return "built-in (" + err.Error() + ")"
	}
	return from(webp.Dynamic()), from(avif.Dynamic())
}

// encode encodes into the target format. Metadata (EXIF, GPS) is lost in the process, that is intended. JPEG has no
// transparency: it is laid onto white. WebP is lossless when the original is (lossy false): graphics and text keep
// their sharp edges; AVIF is always lossy, it is only offered for photos (see Variants.Helps).
func encode(img *image.NRGBA, format string, lossy bool, quality Quality) ([]byte, error) {
	var buf bytes.Buffer
	switch format {
	case "jpeg":
		var out image.Image = img
		if !img.Opaque() {
			flat := image.NewRGBA(img.Bounds())
			draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
			draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
			out = flat
		}
		if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: quality.JPEG}); err != nil {
			return nil, err
		}
	case "png":
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
	case "webp":
		if err := webp.Encode(&buf, img, webp.Options{Quality: quality.WebP, Lossless: !lossy, Method: 4}); err != nil {
			return nil, err
		}
	case "avif":
		if err := avif.Encode(&buf, img, avif.Options{Quality: quality.AVIF, Speed: avifSpeed}); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown output format %q", format)
	}
	// A copy of its own size: the buffer grew in steps to up to twice what it holds, and a variant is kept a long time
	// (in the memory cache, in a release).
	return bytes.Clone(buf.Bytes()), nil
}

// ContentTypeFor returns the content type of an output format.
func ContentTypeFor(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "avif":
		return "image/avif"
	case FormatPlaceholder:
		return "application/json"
	}
	return "application/octet-stream"
}
