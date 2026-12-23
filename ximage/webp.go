package ximage

import (
	"encoding/binary"
	"image"
)

// webpDecodeCost returns the most memory x/image/webp allocates to decode
// src. Its RIFF chunks say whether the picture is lossy (VP8) or lossless
// (VP8L), and whether a lossy one has alpha (VP8X, ALPH) and how that is
// compressed.
//
// A lossy picture is decoded into 4:2:0 planes padded to whole 16-pixel
// macroblocks, with its compressed partitions copied, at most twice the
// file. Alpha is a byte a pixel, decoded, if compressed, from a lossless
// picture.
func webpDecodeCost(src []byte, config image.Config) (int64, bool) {
	lossless, alpha, alphaCompressed := false, false, true
	found := false
	for i := 12; !found && i+8 <= len(src); {
		id, n := string(src[i:i+4]), uint64(binary.LittleEndian.Uint32(src[i+4:]))
		data := src[i+8:]
		switch id {
		case "VP8X":
			alpha = len(data) > 0 && data[0]&0x10 != 0
		case "ALPH":
			alphaCompressed = len(data) == 0 || data[0]&0x03 != 0
		case "VP8 ":
			found = true
		case "VP8L":
			found, lossless = true, true
		}
		if n > uint64(len(data)) {
			break
		}
		i += 8 + int(n) + int(n&1)
	}
	if !found {
		return 0, false
	}

	w, h := int64(config.Width), int64(config.Height)
	if lossless {
		return vp8lDecodeCost(w, h), true
	}
	mbw, mbh := (w+15)/16, (h+15)/16
	cost := mbw*mbh*(16*16*3/2+4) + 8*mbw + 2*int64(len(src)) // planes, filter levels, a row of macroblocks, partitions
	if alpha {
		cost += w * h
		if alphaCompressed {
			cost += vp8lDecodeCost(w, h)
		}
	}
	return cost, true
}

// vp8lDecodeCost returns the most memory x/image/vp8l allocates to decode
// a lossless w by h picture: its pixels, 4 bytes each, and as many again
// to expand them from a palette; the smaller pictures its transforms and
// Huffman codes are coded with, at least 4 by 4 pixels to one of theirs;
// and the Huffman trees, which the header can't tell, so each the most
// a file can make it allocate.
func vp8lDecodeCost(w, h int64) int64 {
	tiles := ((w + 3) / 4) * ((h + 3) / 4)
	return 8*w*h + 3*4*tiles + huffmanCost
}

// huffmanCost is the most memory x/image/vp8l's Huffman trees can take:
// up to 2600 groups of 5 trees, it refuses more, each tree up to 24 bytes
// a symbol of its alphabet, 3136 in all with the largest color cache,
// while it is built.
const huffmanCost = 2600 * (24*3136 + 5*1024)
