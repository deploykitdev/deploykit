//go:build !race

package ximage_test

import (
	"image"
	"image/color"
	"runtime"
	"testing"

	"github.com/deploykitdev/deploykit/ximage"
)

// Each kind of picture its headers tell apart takes no more memory than
// they say. Turning one into an avatar is measured by what the program
// allocates meanwhile, which counts what is soon garbage too, so it is
// at least the most the encoder holds at once.
//
// Not parallel: every allocation in the program counts, so nothing else
// may run.
func TestAvatarEncoder_Memory(t *testing.T) {
	const w, h = 2400, 450
	// Varied content, as a photo has, so every decoder does real work.
	opaque := fill(w, h, func(x, y int) color.NRGBA { return varied(x, y, 255) })
	half := fill(w, h, func(x, y int) color.NRGBA { return varied(x, y, uint8((x+y)*255/(w+h))) })
	grey := image.NewGray(image.Rect(0, 0, w, h))
	grey16 := image.NewGray16(image.Rect(0, 0, w, h))
	rgb16 := image.NewNRGBA64(image.Rect(0, 0, w, h))
	rgba16 := image.NewNRGBA64(image.Rect(0, 0, w, h))
	twoColours := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	manyColours := image.NewPaletted(image.Rect(0, 0, w, h), nil)
	for i := range 256 {
		manyColours.Palette = append(manyColours.Palette, color.NRGBA{uint8(i), uint8(255 - i), uint8(i * 7), 255})
	}
	for y := range h {
		for x := range w {
			c := varied(x, y, 255)
			grey.SetGray(x, y, color.Gray{c.G})
			grey16.SetGray16(x, y, color.Gray16{uint16(c.G)<<8 | uint16(c.B)})
			rgb16.SetNRGBA64(x, y, color.NRGBA64{uint16(c.R) << 8, uint16(c.G) << 8, uint16(c.B)<<8 | uint16(x), 0xffff})
			rgba16.SetNRGBA64(x, y, color.NRGBA64{uint16(c.R) << 8, uint16(c.G) << 8, uint16(c.B) << 8, uint16(x * 50)})
			twoColours.SetColorIndex(x, y, uint8(c.B&1))
			manyColours.SetColorIndex(x, y, c.B)
		}
	}

	for _, tt := range []struct {
		name string
		src  func(testing.TB) []byte
	}{
		{"JPEG baseline 4:2:0", func(tb testing.TB) []byte { return mustJPEG(tb, opaque) }},
		{"JPEG baseline 4:2:2", file("testdata/baseline422.jpg")},
		{"JPEG baseline 4:4:4", file("testdata/baseline444.jpg")},
		{"JPEG baseline 4:1:1", file("testdata/baseline411.jpg")},
		{"JPEG baseline 4:1:0", file("testdata/baseline410.jpg")},
		{"JPEG baseline grey", func(tb testing.TB) []byte { return mustJPEG(tb, grey) }},
		{"JPEG baseline other sampling", file("testdata/flex.jpg")}, // Y 2x2, Cb 2x1, Cr 1x1
		{"JPEG baseline RGB", func(tb testing.TB) []byte {
			return withSegment(mustJPEG(tb, opaque), 0xee, []byte("Adobe\x00\x64\x00\x00\x00\x00\x00"))
		}},
		{"JPEG baseline CMYK", file("testdata/cmyk.jpg")},
		{"JPEG progressive 4:2:0", file("testdata/progressive420.jpg")},
		{"JPEG progressive 4:4:4", file("testdata/progressive444.jpg")},
		{"JPEG progressive 4:1:1", file("testdata/progressive411.jpg")},
		{"JPEG progressive grey", file("testdata/progressivegray.jpg")},
		{"JPEG progressive CMYK", file("testdata/progressivecmyk.jpg")},
		{"PNG grey", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, grey) }},
		{"PNG grey with tRNS", func(tb testing.TB) []byte { return withChunk(mustUncompressedPNG(tb, grey), "tRNS", []byte{0, 0}) }},
		{"PNG 16-bit grey", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, grey16) }},
		{"PNG RGB", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, opaque) }},
		{"PNG RGBA", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, half) }},
		{"PNG 16-bit RGB", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, rgb16) }},
		{"PNG 16-bit RGBA", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, rgba16) }},
		{"PNG 1-bit palette", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, twoColours) }},
		{"PNG 8-bit palette", func(tb testing.TB) []byte { return mustUncompressedPNG(tb, manyColours) }},
		{"PNG interlaced 16-bit RGBA", func(tb testing.TB) []byte { return interlacedPNG(tb, w, h, 16, 6) }},
		{"PNG interlaced 1-bit palette", func(tb testing.TB) []byte { return interlacedPNG(tb, w, h, 1, 3) }},
		{"WebP lossy", file("testdata/lossy.webp")},
		{"WebP lossy with alpha", file("testdata/lossyalpha.webp")},
		{"WebP lossless", file("testdata/lossless.webp")},
		{"WebP lossless palette", file("testdata/losslesspalette.webp")},
	} {
		src := tt.src(t)
		want, ok := ximage.Memory(src)
		if !ok {
			t.Fatalf("%s: Memory can't read it", tt.name)
		}
		e := ximage.NewAvatarEncoder()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := e.EncodeAvatar(src)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		got := int64(after.TotalAlloc - before.TotalAlloc)
		if want < got {
			t.Errorf("%s: Memory=%.1f MiB, but it took %.1f MiB", tt.name, mib(want), mib(got))
			continue
		}
		t.Logf("%-30s estimate %6.1f MiB, measured %6.1f MiB, %.2fx", tt.name, mib(want), mib(got), float64(want)/float64(got))
	}
}

func mib(n int64) float64 { return float64(n) / (1 << 20) }
