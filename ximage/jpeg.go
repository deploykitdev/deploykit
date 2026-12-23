package ximage

import (
	"bytes"
	"encoding/binary"
	"image"
	"slices"
)

// jpegFrame is what a JPEG's frame header (SOF) says about decoding it,
// with each component's sampling factors as image/jpeg uses them.
type jpegFrame struct {
	width, height int
	progressive   bool
	h, v          []int
	rgb           bool
}

// jpegDecodeCost returns the most memory image/jpeg allocates to decode
// src. It allocates, in blocks of 8 by 8 samples padded to whole MCUs:
//   - a plane of samples for each component, or, for sampling factors
//     that aren't one of the usual ratios, three planes at full size;
//   - for a progressive JPEG, the coefficients of every block, at 4
//     bytes a sample, to refine them scan after scan;
//   - for 4 components, or for 3 that it converts from RGB, a 4-byte
//     pixel for each pixel of the picture.
//
// It converts from RGB if an Adobe segment says the picture is RGB, which
// may come after the first scan, so any "Adobe" in src counts as one.
func jpegDecodeCost(src []byte, _ image.Config) (int64, bool) {
	if bytes.Count(src, []byte{0xff, 0xda}) > maxJPEGScans {
		return 0, false
	}
	f, ok := readJPEGFrame(src)
	if !ok {
		return 0, false
	}
	maxH, maxV := slices.Max(f.h), slices.Max(f.v)
	mxx := int64((f.width + 8*maxH - 1) / (8 * maxH))
	myy := int64((f.height + 8*maxV - 1) / (8 * maxV))
	samples := func(i int) int64 { return 64 * int64(f.h[i]) * mxx * int64(f.v[i]) * myy }

	var cost int64
	switch n := len(f.h); {
	case n == 1:
		cost = samples(0)
	case jpegFlex(f.h, f.v, maxH, maxV):
		cost = 3 * 64 * int64(maxH) * mxx * int64(maxV) * myy
	default:
		cost = samples(0) + samples(1) + samples(2)
	}
	if len(f.h) == 4 {
		cost += samples(3)
	}
	if f.progressive {
		for i := range f.h {
			cost += 4 * samples(i)
		}
	}
	if len(f.h) == 4 || len(f.h) == 3 && (f.rgb || bytes.Contains(src, []byte("Adobe"))) {
		cost += 4 * int64(f.width) * int64(f.height)
	}
	return cost, true
}

// maxJPEGScans is the most scans (SOS segments) a JPEG may have.
// image/jpeg has no limit, and visits every block of a component in
// every scan of it, so a file of tens of thousands of scans that each
// hold almost nothing takes minutes to decode. Encoders write 1 scan, or
// about 6 to 18 progressive ones, and an embedded thumbnail or a second
// picture (MPF) adds as many again: 100 leaves room over all of them,
// and bounds a decode to a hundred passes over the picture. libjpeg-turbo
// has a scan limit against the same attack.
//
// Counting 0xFF 0xDA in src overcounts the scans, never undercounts them:
// image/jpeg finds a marker only as 0xFF and its code, and within a
// scan's data an 0xFF byte is always followed by 0x00. Any other pair,
// as in an EXIF thumbnail, only counts against the file.
const maxJPEGScans = 100

// jpegFlex reports whether image/jpeg decodes components sampled h by v
// at full size, as it does for any but the usual chroma subsampling
// ratios.
func jpegFlex(h, v []int, maxH, maxV int) bool {
	if h[1] != h[2] || v[1] != v[2] || h[0] != maxH || v[0] != maxV || maxH%h[1] != 0 || maxV%v[1] != 0 {
		return true
	}
	switch (maxH/h[1])<<4 | maxV/v[1] {
	case 0x11, 0x12, 0x21, 0x22, 0x41, 0x42:
		return false
	}
	return true
}

func readJPEGFrame(b []byte) (jpegFrame, bool) {
	var f jpegFrame
	found := false
	scans := walkJPEG(b, func(marker byte, segment []byte) bool {
		// SOF0, SOF1 and SOF2 are the frames image/jpeg decodes; it
		// refuses a second one.
		if marker != 0xc0 && marker != 0xc1 && marker != 0xc2 {
			return true
		}
		f, found = parseJPEGFrame(segment, marker == 0xc2)
		return false
	})
	return f, found && scans
}

// Components with
// sampling factors out of range fail, as image/jpeg fails them.
func parseJPEGFrame(s []byte, progressive bool) (jpegFrame, bool) {
	if len(s) < 6 {
		return jpegFrame{}, false
	}
	n := int(s[5])
	if n != 1 && n != 3 && n != 4 || len(s) != 6+3*n {
		return jpegFrame{}, false
	}
	f := jpegFrame{
		height:      int(binary.BigEndian.Uint16(s[1:])),
		width:       int(binary.BigEndian.Uint16(s[3:])),
		progressive: progressive,
		rgb:         n == 3 && s[6] == 'R' && s[9] == 'G' && s[12] == 'B',
	}
	for i := range n {
		h, v := int(s[7+3*i]>>4), int(s[7+3*i]&0x0f)
		if h < 1 || h > 4 || v < 1 || v > 4 {
			return jpegFrame{}, false
		}
		if n == 1 {
			// image/jpeg samples a single component 1 by 1, whatever its
			// header says.
			h, v = 1, 1
		}
		f.h, f.v = append(f.h, h), append(f.v, v)
	}
	return f, true
}

// jpegOrientation returns the EXIF orientation of the JPEG in b, from 1
// to 8. Anything it can't read, from a missing APP1 segment to an offset
// out of bounds or a value out of range, means 1, as stored: a picture
// shown on its side is better than one refused.
func jpegOrientation(b []byte) int {
	orientation := 1
	walkJPEG(b, func(marker byte, segment []byte) bool {
		if marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			orientation = exifOrientation(segment[6:])
			return false
		}
		return true
	})
	return orientation
}

// walkJPEG calls f with the marker and contents of each segment of the
// JPEG in b, in order, until f returns false or the first scan (SOS)
// begins. It reports whether a scan begins, so the headers are whole.
//
// It reads markers as image/jpeg does, so the segments it sees are the
// ones image/jpeg acts on: bytes between segments, "\xff\x00", fill bytes
// and restart markers are skipped; each other marker is followed by a
// big-endian length that counts itself.
func walkJPEG(b []byte, f func(marker byte, segment []byte) bool) bool {
	i := 2 // after SOI
	for {
		p := bytes.IndexByte(b[min(i, len(b)):], 0xff)
		if p < 0 {
			return false
		}
		i += p + 1
		if i >= len(b) {
			return false
		}
		marker := b[i]
		i++
		if marker == 0x00 {
			continue
		}
		for marker == 0xff {
			if i >= len(b) {
				return false
			}
			marker = b[i]
			i++
		}
		switch {
		case marker == 0xd9: // EOI
			return false
		case 0xd0 <= marker && marker <= 0xd7: // RST
			continue
		case marker == 0xda: // SOS
			return true
		}
		if i+2 > len(b) {
			return false
		}
		n := int(binary.BigEndian.Uint16(b[i:]))
		if n < 2 || i+n > len(b) {
			return false
		}
		if !f(marker, b[i+2:i+n]) {
			return true
		}
		i += n
	}
}

// exifOrientation returns the Orientation tag of the TIFF structure EXIF
// holds, read from its first IFD, or 1.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 1
	}
	size := uint64(len(tiff))
	ifd := uint64(order.Uint32(tiff[4:]))
	if ifd+2 > size {
		return 1
	}
	count := uint64(order.Uint16(tiff[ifd:]))
	for k := range count {
		entry := ifd + 2 + 12*k
		if entry+12 > size {
			return 1
		}
		if order.Uint16(tiff[entry:]) != 0x0112 {
			continue
		}
		// A SHORT, one of it, held in the first two bytes of the value.
		if order.Uint16(tiff[entry+2:]) != 3 || order.Uint32(tiff[entry+4:]) != 1 {
			return 1
		}
		if v := order.Uint16(tiff[entry+8:]); 1 <= v && v <= 8 {
			return int(v)
		}
		return 1
	}
	return 1
}
