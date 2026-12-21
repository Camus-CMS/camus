package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"path"
	"regexp"
	"strings"
)

// Where a picture was taken often travels along in it: the GPS data a phone or a camera writes into EXIF, and the GPS
// properties Lightroom and others copy into XMP. The variants of a picture never carry them, but the original is
// delivered as it was uploaded. StripLocation removes them from the original at upload (media.strip_location).
//
// It works in place: the GPS entries and the values they point at are overwritten with zeros, the GPS properties of an
// XMP packet with spaces. Nothing changes its length, so nothing in the file has to move, and a file of any size is
// changed by a few writes. A PNG gets the checksums of the chunks it changed anew.

// File is what StripLocation works on: a file that can be read and written at any place (an *os.File).
type File interface {
	io.ReaderAt
	io.WriterAt
}

// StripLocation removes the location from a JPEG, PNG or WebP picture (by its name) of the given size, in place, and
// reports whether it held one. Other kinds of file are left alone.
func StripLocation(name string, file File, size int64) (bool, error) {
	var stripper locationStripper
	stripper.file, stripper.size = file, size
	var err error
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		err = stripper.jpeg()
	case ".png":
		err = stripper.png()
	case ".webp":
		err = stripper.webp()
	default:
		return false, nil
	}
	if errors.Is(err, errNotUnderstood) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil // what was found up to there is removed
	}
	return stripper.removed, err
}

type locationStripper struct {
	file    File
	size    int64
	removed bool
}

// read reads n bytes at off (nil when they are not all there, or too many for metadata).
func (s *locationStripper) read(off, n int64) ([]byte, error) {
	if n < 0 || n > maxMetaSegment || off < 0 || off+n > s.size {
		return nil, errNotUnderstood
	}
	buf := make([]byte, n)
	if _, err := s.file.ReadAt(buf, off); err != nil {
		return nil, err
	}
	return buf, nil
}

// jpeg looks through the segments up to the image data for EXIF and XMP in APP1.
func (s *locationStripper) jpeg() error {
	head, err := s.read(0, 2)
	if err != nil || head[0] != 0xFF || head[1] != 0xD8 {
		return errNotUnderstood
	}
	off := int64(2)
	for range maxMetaScan {
		marker, err := s.read(off, 2)
		if err != nil || marker[0] != 0xFF {
			return errNotUnderstood
		}
		code := marker[1]
		switch {
		case code == 0xFF: // a fill byte
			off++
			continue
		case code == 0xDA || code == 0xD9:
			return nil
		case code >= 0xD0 && code <= 0xD8 || code == 0x01:
			off += 2
			continue
		}
		size, err := s.read(off+2, 2)
		if err != nil {
			return err
		}
		length := int64(binary.BigEndian.Uint16(size)) - 2
		start := off + 4
		if code == 0xE1 && length > 0 {
			segment, err := s.read(start, length)
			if err != nil {
				return err
			}
			if s.stripSegment(segment) {
				if _, err := s.file.WriteAt(segment, start); err != nil {
					return err
				}
			}
		}
		off = start + length
	}
	return nil
}

// stripSegment removes the location from an APP1 segment (EXIF or XMP) and reports whether it changed it.
func (s *locationStripper) stripSegment(segment []byte) bool {
	switch {
	case bytes.HasPrefix(segment, []byte("Exif\x00\x00")):
		return s.stripTIFF(segment[6:])
	case bytes.HasPrefix(segment, []byte(xmpSignature)):
		return s.stripXMP(segment[len(xmpSignature):])
	}
	return false
}

// typeSizes are the sizes of the TIFF field types (BYTE, ASCII, SHORT, LONG, RATIONAL, SBYTE, UNDEFINED, SSHORT,
// SLONG, SRATIONAL, FLOAT, DOUBLE).
var typeSizes = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8}

// stripTIFF empties the GPS IFD of EXIF data (a TIFF structure), in place: its entries and the values they point at
// become zeros, and it counts none. The pointer to it stays and leads to an empty IFD, which every reader takes.
func (s *locationStripper) stripTIFF(tiff []byte) bool {
	if len(tiff) < 8 {
		return false
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return false
	}
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return false
	}
	gps := 0
	for entry := range int(order.Uint16(tiff[ifd:])) {
		at := ifd + 2 + 12*entry
		if at+12 > len(tiff) {
			return false
		}
		if order.Uint16(tiff[at:]) == 0x8825 { // the pointer to the GPS IFD
			gps = int(order.Uint32(tiff[at+8:]))
		}
	}
	if gps < 8 || gps+2 > len(tiff) {
		return false
	}
	count := int(order.Uint16(tiff[gps:]))
	if count == 0 {
		return false
	}
	for entry := range count {
		at := gps + 2 + 12*entry
		if at+12 > len(tiff) {
			break
		}
		size := typeSizes[order.Uint16(tiff[at+2:])] * int(order.Uint32(tiff[at+4:]))
		if size > 4 {
			if value := int(order.Uint32(tiff[at+8:])); value >= 8 && value+size <= len(tiff) {
				clear(tiff[value : value+size])
			}
		}
		clear(tiff[at : at+12])
	}
	order.PutUint16(tiff[gps:], 0)
	s.removed = true
	return true
}

// xmpLocation finds the GPS properties of an XMP packet (exif:GPSLatitude, exif:GPSLongitude, …, whatever the prefix),
// written as attributes or as elements; an attribute also right after the one before it, without the space XML asks
// for, which a lenient reader does without.
var xmpLocation = regexp.MustCompile(
	`(?s)\b[A-Za-z0-9_]+:GPS[A-Za-z]+\s*=\s*(?:"[^"]*"|'[^']*')` +
		`|<([A-Za-z0-9_]+:GPS[A-Za-z]+)(?:\s[^>]*)?/>` +
		`|<([A-Za-z0-9_]+:GPS[A-Za-z]+)(?:\s[^>]*)?>.*?</[A-Za-z0-9_]+:GPS[A-Za-z]+>`,
)

// stripXMP overwrites the GPS properties of an XMP packet with spaces (whitespace between attributes and elements is
// still valid XML) and reports whether there were any.
func (s *locationStripper) stripXMP(packet []byte) bool {
	found := false
	for _, at := range xmpLocation.FindAllIndex(packet, -1) {
		for i := at[0]; i < at[1]; i++ {
			if packet[i] != '\n' && packet[i] != '\r' {
				packet[i] = ' '
			}
		}
		found = true
	}
	if found {
		s.removed = true
	}
	return found
}

// png looks through the chunks for eXIf (EXIF) and an uncompressed iTXt chunk with XMP, and writes a changed chunk
// back with its checksum. A compressed XMP chunk would change its length and is left alone.
func (s *locationStripper) png() error {
	head, err := s.read(0, int64(len(pngSignature)))
	if err != nil || !bytes.Equal(head, pngSignature) {
		return errNotUnderstood
	}
	off := int64(len(pngSignature))
	for range maxMetaScan {
		header, err := s.read(off, 8)
		if err != nil {
			return err
		}
		length := int64(binary.BigEndian.Uint32(header[:4]))
		kind := string(header[4:8])
		if kind == "IEND" {
			return nil
		}
		if kind == "eXIf" || kind == "iTXt" {
			if err := s.pngChunk(off, kind, length); err != nil {
				return err
			}
		}
		off += 12 + length
	}
	return nil
}

func (s *locationStripper) pngChunk(off int64, kind string, length int64) error {
	// type, data and checksum: a chunk cut off at the end of the file is not written, which would make it longer
	read, err := s.read(off+4, 8+length)
	if err != nil {
		return err
	}
	chunk := read[:4+length] // what the checksum covers
	data := chunk[4:]
	changed := false
	switch kind {
	case "eXIf":
		changed = s.stripTIFF(data)
	case "iTXt":
		keyword, rest, ok := bytes.Cut(data, []byte{0})
		if ok && string(keyword) == "XML:com.adobe.xmp" && len(rest) > 2 && rest[0] == 0 {
			changed = s.stripXMP(rest[2:])
		}
	}
	if !changed {
		return nil
	}
	if _, err := s.file.WriteAt(data, off+8); err != nil {
		return err
	}
	var sum [4]byte
	binary.BigEndian.PutUint32(sum[:], crc32.ChecksumIEEE(chunk))
	_, err = s.file.WriteAt(sum[:], off+8+length)
	return err
}

// webp looks through the chunks for "EXIF" and "XMP ".
func (s *locationStripper) webp() error {
	header, err := s.read(0, 12)
	if err != nil || string(header[:4]) != "RIFF" || string(header[8:12]) != "WEBP" {
		return errNotUnderstood
	}
	off := int64(12)
	for range maxMetaScan {
		chunkHeader, err := s.read(off, 8)
		if err != nil {
			return err
		}
		size := int64(binary.LittleEndian.Uint32(chunkHeader[4:]))
		kind := string(chunkHeader[:4])
		if kind == "EXIF" || kind == "XMP " {
			data, err := s.read(off+8, size)
			if err != nil {
				return err
			}
			changed := false
			if kind == "EXIF" {
				changed = s.stripTIFF(bytes.TrimPrefix(data, []byte("Exif\x00\x00")))
			} else {
				changed = s.stripXMP(data)
			}
			if changed {
				if _, err := s.file.WriteAt(data, off+8); err != nil {
					return err
				}
			}
		}
		off += 8 + size + size%2
	}
	return nil
}
