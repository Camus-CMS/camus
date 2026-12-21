package media

import (
	"bytes"
	"errors"
	"image/color"
	"io"
	"testing"
)

// memFile is a file in memory for StripLocation, which cannot grow.
type memFile []byte

func (m memFile) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off > int64(len(m)) {
		return 0, io.EOF
	}
	n := copy(p, m[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (m memFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > int64(len(m)) {
		return 0, errors.New("a write beyond the end of the file")
	}
	return copy(m[off:], p), nil
}

// pictureKinds are the extensions of the pictures whose metadata Camus reads, which the fuzz tests choose by a number.
var pictureKinds = []string{".jpg", ".png", ".webp"}

// pictureSeeds adds pictures with metadata as seeds: with a location, with XMP and IIM, with an orientation.
func pictureSeeds(f *testing.F) {
	iim := bytes.Join([][]byte{iimDataset(1, 90, "\x1b%G"), iimDataset(2, 120, "A description")}, nil)
	xmpPNG := tinyPNG()
	xmpPNG = append(xmpPNG[:33:33], append(pngChunk("iTXt",
		append([]byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"), testXMP...)), xmpPNG[33:]...)...)
	for _, seed := range []struct {
		kind uint8
		data []byte
	}{
		{0, locationJPEG()},
		{1, locationPNG()},
		{2, locationWebP()},
		{0, testJPEG(testXMP, iim)},
		{1, xmpPNG},
		{0, withEXIF(jpegImage(4, 4, func(int, int) color.Color { return color.White }), 6)},
	} {
		f.Add(seed.kind, seed.data)
	}
}

// FuzzStripLocation removes the location from what may be uploaded as a picture. Whatever it is, the file keeps its
// length; it changes only where a location was removed, and a second time there is none left.
func FuzzStripLocation(f *testing.F) {
	pictureSeeds(f)
	f.Fuzz(func(t *testing.T, kind uint8, data []byte) {
		name := "upload" + pictureKinds[int(kind)%len(pictureKinds)]
		file := memFile(bytes.Clone(data))
		removed, err := StripLocation(name, file, int64(len(file)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !removed && !bytes.Equal(file, data) {
			t.Fatalf("%s: changed, without a location removed", name)
		}
		if removed {
			if again, err := StripLocation(name, file, int64(len(file))); again || err != nil {
				t.Fatalf("%s: a second time %v %v", name, again, err)
			}
		}
	})
}

// FuzzReadEmbedded reads the metadata of what may be uploaded as a picture, and turns them into those of a file.
func FuzzReadEmbedded(f *testing.F) {
	pictureSeeds(f)
	f.Fuzz(func(_ *testing.T, kind uint8, data []byte) {
		ReadEmbeddedBytes("upload"+pictureKinds[int(kind)%len(pictureKinds)], data).Meta()
	})
}

// FuzzReadInfo reads the format, the size and the orientation of what may be uploaded as a picture. Whatever it is,
// the orientation is one of EXIF's.
func FuzzReadInfo(f *testing.F) {
	pictureSeeds(f)
	f.Fuzz(func(t *testing.T, _ uint8, data []byte) {
		if orientation := exifOrientation(data); orientation < 1 || orientation > 8 {
			t.Fatalf("orientation %d", orientation)
		}
		lossyWebP(data)
		if info, err := ReadInfo(bytes.NewReader(data)); err == nil && (info.Orientation < 1 || info.Orientation > 8) {
			t.Fatalf("orientation %d", info.Orientation)
		}
	})
}
