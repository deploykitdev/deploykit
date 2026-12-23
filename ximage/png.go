package ximage

import (
	"encoding/binary"
	"image"
)

// pngDecodeCost returns the most memory image/png allocates to decode
// src, from its header (IHDR), which image/png requires to be the first
// chunk. It allocates the picture, at 1 byte a pixel for a palette and
// 4 or 8 (for 16-bit samples) otherwise, a grey one included, which a
// tRNS chunk makes NRGBA; and two rows of the encoded picture. An
// interlaced picture is decoded pass by pass, each into a picture and
// rows of its own, then copied into the whole one.
func pngDecodeCost(src []byte, _ image.Config) (int64, bool) {
	const ihdr = 8 + 8 // signature, then the chunk's length and type
	if len(src) < ihdr+13 || string(src[12:16]) != "IHDR" {
		return 0, false
	}
	w := int64(binary.BigEndian.Uint32(src[ihdr:]))
	h := int64(binary.BigEndian.Uint32(src[ihdr+4:]))
	depth, colorType, interlaced := int64(src[ihdr+8]), src[ihdr+9], src[ihdr+12] != 0
	if depth != 1 && depth != 2 && depth != 4 && depth != 8 && depth != 16 {
		return 0, false
	}

	var samples, bytesPerPixel int64
	switch colorType {
	case 0: // grey
		samples, bytesPerPixel = 1, 4
	case 2: // RGB
		samples, bytesPerPixel = 3, 4
	case 3: // palette
		samples, bytesPerPixel = 1, 1
	case 4: // grey and alpha
		samples, bytesPerPixel = 2, 4
	case 6: // RGBA
		samples, bytesPerPixel = 4, 4
	default:
		return 0, false
	}
	if depth == 16 {
		bytesPerPixel = 8
	}
	rows := func(width int64) int64 { return 2 * (1 + (samples*depth*width+7)/8) }

	if !interlaced {
		return w*h*bytesPerPixel + rows(w), true
	}
	cost := 2 * w * h * bytesPerPixel
	for _, p := range [7]struct{ x, y, dx, dy int64 }{
		{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2},
	} {
		pw, ph := (w-p.x+p.dx-1)/p.dx, (h-p.y+p.dy-1)/p.dy
		if pw > 0 && ph > 0 {
			cost += rows(pw)
		}
	}
	return cost, true
}
