package ximage_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/ximage"
)

var (
	red    = color.NRGBA{255, 0, 0, 255}
	green  = color.NRGBA{0, 255, 0, 255}
	blue   = color.NRGBA{0, 0, 255, 255}
	yellow = color.NRGBA{255, 255, 0, 255}
)

const notPicture = "Use a JPEG, PNG or WebP picture."

func TestAvatarEncoder(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		src  func(testing.TB) []byte
	}{
		{"JPEG", func(tb testing.TB) []byte { return mustJPEG(tb, middle(300, 100)) }},
		{"PNG", func(tb testing.TB) []byte { return mustPNG(tb, middle(300, 100)) }},
		// 16 by 8, red on the left, blue on the right, made with cwebp
		// -lossless, as nothing in Go encodes WebP.
		{"WebP", func(tb testing.TB) []byte { return mustReadFile(tb, "testdata/wide.webp") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(tt.src(t))
			if err != nil {
				t.Fatal(err)
			}
			if contentType != "image/jpeg" {
				t.Fatalf("contentType=%q, want image/jpeg", contentType)
			}
			m := mustDecodeAvatar(t, out, contentType)
			if tt.name == "WebP" {
				mustColorAt(t, m, 32, 128, red)
				mustColorAt(t, m, 224, 128, blue)
				return
			}
			for _, p := range corners {
				mustColorAt(t, m, p.X, p.Y, green)
			}
		})
	}

	for _, tt := range []struct {
		name string
		m    image.Image
	}{
		{"Tall", rotate(middle(360, 120))},
		{"Tiny", middle(3, 1)},
		{"OnePixel", fill(1, 1, func(x, y int) color.NRGBA { return green })},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(mustPNG(t, tt.m))
			if err != nil {
				t.Fatal(err)
			}
			m := mustDecodeAvatar(t, out, contentType)
			for _, p := range append(corners, image.Pt(128, 128)) {
				mustColorAt(t, m, p.X, p.Y, green)
			}
		})
	}

	t.Run("Transparent", func(t *testing.T) {
		src := mustPNG(t, fill(64, 64, func(x, y int) color.NRGBA {
			if x < 32 {
				return color.NRGBA{}
			}
			return blue
		}))
		out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(src)
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "image/png" {
			t.Fatalf("contentType=%q, want image/png", contentType)
		}
		m := mustDecodeAvatar(t, out, contentType)
		if _, _, _, a := m.At(32, 128).RGBA(); a != 0 {
			t.Fatalf("alpha at the left=%d, want 0", a)
		}
		mustColorAt(t, m, 224, 128, blue)
	})

	t.Run("OpaquePNG", func(t *testing.T) {
		src := mustPNG(t, fill(64, 64, func(x, y int) color.NRGBA { return blue }))
		if _, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(src); err != nil || contentType != "image/jpeg" {
			t.Fatalf("contentType=%q err=%v, want image/jpeg", contentType, err)
		}
	})

	t.Run("NoMetadata", func(t *testing.T) {
		const secret = "GPS 51.5 N, 0.1 W, Jo's iPhone"
		jpg := mustJPEG(t, middle(64, 64))
		jpg = withSegment(jpg, 0xe1, append(exif(binary.BigEndian, orientationTag(1)), secret...))
		jpg = withSegment(jpg, 0xfe, []byte(secret))
		out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(jpg)
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "image/jpeg" || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("Exif")) {
			t.Fatalf("contentType=%q, want a JPEG without the input's metadata", contentType)
		}
		if got, want := jpegMarkers(t, out), []byte{0xd8, 0xdb, 0xc0, 0xc4, 0xda}; !slices.Equal(got, want) {
			t.Fatalf("JPEG markers=% x, want % x", got, want)
		}

		transparent := mustPNG(t, fill(64, 64, func(x, y int) color.NRGBA { return color.NRGBA{0, 0, 255, 128} }))
		transparent = withChunk(transparent, "tEXt", []byte("Comment\x00"+secret))
		out, contentType, err = ximage.NewAvatarEncoder().EncodeAvatar(transparent)
		if err != nil {
			t.Fatal(err)
		}
		if contentType != "image/png" || bytes.Contains(out, []byte(secret)) {
			t.Fatalf("contentType=%q, want a PNG without the input's metadata", contentType)
		}
		if got, want := pngChunks(t, out), []string{"IHDR", "IDAT", "IEND"}; !slices.Equal(got, want) {
			t.Fatalf("PNG chunks=%q, want %q", got, want)
		}
	})

	t.Run("AnimatedPNG", func(t *testing.T) {
		out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(apng(t, green, red))
		if err != nil {
			t.Fatal(err)
		}
		mustColorAt(t, mustDecodeAvatar(t, out, contentType), 128, 128, green)
	})

	t.Run("ErrAnimatedWebP", func(t *testing.T) {
		_, _, err := ximage.NewAvatarEncoder().EncodeAvatar(animatedWebP(t))
		mustInvalid(t, err, notPicture)
	})

	for _, tt := range []struct {
		name string
		src  []byte
	}{
		{"ErrEmpty", nil},
		{"ErrText", []byte("hello, world")},
		{"ErrGIF", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")},
		{"ErrSVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"ErrSignatureOnly", []byte("\x89PNG\r\n\x1a\n")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ximage.NewAvatarEncoder().EncodeAvatar(tt.src)
			mustInvalid(t, err, notPicture)
		})
	}
}

const tooLarge = "Use a picture with a smaller width and height."

// The memory a picture takes is read from its headers and refused before
// anything is decoded, so a picture that claims too many pixels costs
// nothing: these headers have no pixels at all.
func TestAvatarEncoder_MaxDecodeMemory(t *testing.T) {
	t.Parallel()

	e := ximage.NewAvatarEncoder()
	for _, src := range [][]byte{pngHeader(20_000, 20_000), webpHeader(16_000, 16_000), pngHeader(1, 1<<30)} {
		_, _, err := e.EncodeAvatar(src)
		mustInvalid(t, err, tooLarge)
		if got := deploykit.ErrorFields(err); got != nil {
			t.Fatalf("fields=%v, want none: the caller names the field", got)
		}
	}

	src := mustJPEG(t, middle(600, 400))
	n, ok := ximage.Memory(src)
	if !ok {
		t.Fatal("Memory can't read a JPEG")
	}
	if _, _, err := (&ximage.AvatarEncoder{MaxDecodeMemory: n}).EncodeAvatar(src); err != nil {
		t.Fatalf("at the budget: %v", err)
	}
	_, _, err := (&ximage.AvatarEncoder{MaxDecodeMemory: n - 1}).EncodeAvatar(src)
	mustInvalid(t, err, tooLarge)

	for _, tt := range []struct {
		name string
		src  []byte
		want bool
	}{
		{"36 megapixels", jpegHeader(0xc0, 6016, 6016, 0x22, 0x11, 0x11), true},
		{"phone photo", withSegment(jpegHeader(0xc0, 5712, 4284, 0x22, 0x11, 0x11), 0xe1, exif(binary.BigEndian, orientationTag(6))), true},
		{"progressive CMYK", withSegment(jpegHeader(0xc2, 5000, 5000, 0x11, 0x11, 0x11, 0x11), 0xee, []byte("Adobe\x00\x64\x00\x00\x00\x00\x00")), false},
	} {
		n, ok := ximage.Memory(tt.src)
		if !ok || n <= e.MaxDecodeMemory != tt.want {
			t.Fatalf("%s: memory=%d MiB, ok=%v; want within %d MiB: %v", tt.name, n>>20, ok, e.MaxDecodeMemory>>20, tt.want)
		}
	}
}

func TestAvatarEncoder_MaxDecodeMemory_UnusualSamplingDecodesAtFullSize(t *testing.T) {
	t.Parallel()

	full, ok := ximage.Memory(jpegHeader(0xc0, 6016, 6016, 0x11, 0x11, 0x11))
	if !ok {
		t.Fatal("Memory can't read a 4:4:4 JPEG")
	}
	if n, ok := ximage.Memory(jpegHeader(0xc0, 6016, 6016, 0x22, 0x21, 0x11)); !ok || n < full {
		t.Fatalf("Memory=%d, %v; want at least the %d of 4:4:4", n, ok, full)
	}
}

func TestAvatarEncoder_JPEGMarkersWithoutLength(t *testing.T) {
	t.Parallel()

	plain := mustJPEG(t, middle(64, 48))
	want, ok := ximage.Memory(plain)
	if !ok {
		t.Fatal("Memory can't read a JPEG")
	}
	for _, tt := range []struct {
		name    string
		between []byte
	}{
		{"Fill", []byte{0xff, 0xff, 0xff}},
		{"Stuffed", []byte{0xff, 0x00}},
		{"Restart", []byte{0xff, 0xd0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := slices.Insert(bytes.Clone(plain), 2, tt.between...)
			if n, ok := ximage.Memory(src); !ok || n != want {
				t.Fatalf("Memory=%d, %v; want %d as without them", n, ok, want)
			}
			if _, _, err := ximage.NewAvatarEncoder().EncodeAvatar(src); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func varied(x, y int, alpha uint8) color.NRGBA {
	return color.NRGBA{uint8(x / 5), uint8(y / 4), uint8(128 + 60*math.Sin(float64(x)/37)*math.Cos(float64(y)/23)), alpha}
}

func file(name string) func(testing.TB) []byte {
	return func(tb testing.TB) []byte { return mustReadFile(tb, name) }
}

// A progressive JPEG of a great many scans that each hold almost
// nothing is refused unread: image/jpeg would visit every block in every
// scan, and this one, 1000 scans of a 6400-pixel square, would hold the
// encoder for about ten seconds. 100 scans are a picture.
func TestAvatarEncoder_ManyScans(t *testing.T) {
	t.Parallel()

	tooMany := progressiveScans(6400, 6400, 1000)
	if n, ok := ximage.Memory(tooMany); ok {
		t.Fatalf("Memory=%d, want it refused before it is decoded", n)
	}
	_, _, err := ximage.NewAvatarEncoder().EncodeAvatar(tooMany)
	mustInvalid(t, err, notPicture)

	_, _, err = ximage.NewAvatarEncoder().EncodeAvatar(progressiveScans(64, 64, 101))
	mustInvalid(t, err, notPicture)
	for _, src := range [][]byte{progressiveScans(64, 64, 100), mustReadFile(t, "testdata/progressive420.jpg")} {
		if _, _, err := ximage.NewAvatarEncoder().EncodeAvatar(src); err != nil {
			t.Fatal(err)
		}
	}
}

// A camera stores a picture as its sensor saw it and records which way
// is up in EXIF. Each orientation is a picture whose displayed corners
// are red, green, blue and yellow, clockwise from the top left, stored
// as the EXIF specification says: for orientation 6, the stored top row
// is the displayed right side. The stored picture is wider than tall, so
// the crop comes before the turn.
func TestAvatarEncoder_Orientation(t *testing.T) {
	t.Parallel()

	// For each orientation, the displayed corner that each stored corner
	// shows, from where the specification puts row 0 and column 0.
	const tl, tr, bl, br = 0, 1, 2, 3
	displayed := [4]color.NRGBA{tl: red, tr: green, bl: yellow, br: blue}
	for _, tt := range []struct {
		orientation uint16
		stored      [4]int // the displayed corner at the stored tl, tr, bl and br
	}{
		{1, [4]int{tl, tr, bl, br}}, // row 0 top, column 0 left
		{2, [4]int{tr, tl, br, bl}}, // row 0 top, column 0 right
		{3, [4]int{br, bl, tr, tl}}, // row 0 bottom, column 0 right
		{4, [4]int{bl, br, tl, tr}}, // row 0 bottom, column 0 left
		{5, [4]int{tl, bl, tr, br}}, // row 0 left, column 0 top
		{6, [4]int{tr, br, tl, bl}}, // row 0 right, column 0 top
		{7, [4]int{br, tr, bl, tl}}, // row 0 right, column 0 bottom
		{8, [4]int{bl, tl, br, tr}}, // row 0 left, column 0 bottom
	} {
		stored := fill(96, 64, func(x, y int) color.NRGBA {
			corner := 0
			if x >= 48 {
				corner++
			}
			if y >= 32 {
				corner += 2
			}
			return displayed[tt.stored[corner]]
		})
		for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			src := withSegment(mustJPEG(t, stored), 0xe1, exif(order, ifdEntry{tag: 0x010f, typ: 2, count: 4}, orientationTag(tt.orientation)))
			out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(src)
			if err != nil {
				t.Fatal(err)
			}
			m := mustDecodeAvatar(t, out, contentType)
			for corner, p := range []image.Point{tl: {64, 64}, tr: {192, 64}, bl: {64, 192}, br: {192, 192}} {
				if !near(m.At(p.X, p.Y), displayed[corner]) {
					t.Fatalf("orientation %d, %v: at %v=%v, want %v", tt.orientation, order, p, m.At(p.X, p.Y), displayed[corner])
				}
			}
		}
	}
}

func TestAvatarEncoder_Orientation_Malformed(t *testing.T) {
	t.Parallel()

	le, be := binary.LittleEndian, binary.BigEndian
	valid := exif(be, orientationTag(6))
	other := exif(be, ifdEntry{tag: 0x010f, typ: 2, count: 4})
	for name, payload := range map[string][]byte{
		"Empty":          []byte("Exif\x00\x00"),
		"ShortHeader":    []byte("Exif\x00\x00MM\x00*\x00"),
		"ByteOrder":      append([]byte("Exif\x00\x00XX"), valid[8:]...),
		"IFDOutOfBounds": slices.Concat(valid[:10], []byte{0xff, 0xff, 0xff, 0xf0}, valid[14:]),
		"CountTooHigh":   slices.Concat(other[:14], []byte{0xff, 0xff}, other[16:]),
		"Truncated":      valid[:len(valid)-8],
		"TypeLong":       exif(le, ifdEntry{tag: 0x0112, typ: 4, count: 1, value: 6}),
		"CountTwo":       exif(le, ifdEntry{tag: 0x0112, typ: 3, count: 2, value: 6}),
		"Zero":           exif(le, orientationTag(0)),
		"Nine":           exif(le, orientationTag(9)),
		"Max":            exif(be, orientationTag(0xffff)),
		"NoOrientation":  other,
		"NotEXIF":        []byte("http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta/>"),
	} {
		stored := fill(64, 64, func(x, y int) color.NRGBA {
			if x < 32 {
				return red
			}
			return blue
		})
		out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(withSegment(mustJPEG(t, stored), 0xe1, payload))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		m := mustDecodeAvatar(t, out, contentType)
		if !near(m.At(64, 128), red) || !near(m.At(192, 128), blue) {
			t.Fatalf("%s: turned, want the picture as stored", name)
		}
	}
}

// Whatever the bytes, EncodeAvatar returns an avatar or EINVALID: it never
// panics, and never fails as if the server were at fault.
const longestSignature = len("RIFF....WEBP")

func TestAvatarEncoder_Hostile(t *testing.T) {
	t.Parallel()

	withEXIF := withSegment(mustJPEG(t, middle(64, 48)), 0xe1, exif(binary.LittleEndian, ifdEntry{tag: 0x010f, typ: 2, count: 4}, orientationTag(6)))
	transparent := mustPNG(t, fill(48, 64, func(x, y int) color.NRGBA { return color.NRGBA{0, 0, 255, uint8(x * 5)} }))

	try := func(t *testing.T, what string, src []byte) {
		t.Helper()
		out, contentType, err := ximage.NewAvatarEncoder().EncodeAvatar(src)
		if err != nil {
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("%s: code=%q, want %q (err=%v)", what, code, deploykit.EINVALID, err)
			}
			return
		}
		mustDecodeAvatar(t, out, contentType)
	}

	for name, sample := range map[string][]byte{"JPEG": withEXIF, "PNG": transparent, "WebP": mustReadFile(t, "testdata/wide.webp")} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(1, 2))
			for n := range len(sample) {
				try(t, "truncated", sample[:n])
			}
			for range 100 {
				corrupt := bytes.Clone(sample)
				for range 1 + r.IntN(8) {
					corrupt[r.IntN(len(corrupt))] = byte(r.Uint32())
				}
				try(t, "corrupt", corrupt)
			}
			for range 100 {
				random := make([]byte, r.IntN(4096))
				for i := range random {
					random[i] = byte(r.Uint32())
				}
				try(t, "random", append(bytes.Clone(sample[:longestSignature]), random...))
			}
		})
	}

	t.Run("EXIF", func(t *testing.T) {
		t.Parallel()
		r := rand.New(rand.NewPCG(1, 2))
		app1 := bytes.Index(withEXIF, []byte("Exif"))
		for range 10_000 {
			corrupt := bytes.Clone(withEXIF)
			for range 1 + r.IntN(4) {
				corrupt[app1+r.IntN(60)] = byte(r.Uint32())
			}
			ximage.Orientation(corrupt)
		}
	})
}

var corners = []image.Point{{4, 4}, {251, 4}, {4, 251}, {251, 251}}

// middle returns a w by h picture green in its central square and red
// either side of it.
func middle(w, h int) *image.NRGBA {
	side := min(w, h)
	x0 := (w - side) / 2
	return fill(w, h, func(x, y int) color.NRGBA {
		if x < x0 || x >= x0+side {
			return red
		}
		return green
	})
}

// rotate returns m turned a quarter, so a wide picture is tall.
func rotate(m *image.NRGBA) *image.NRGBA {
	b := m.Bounds()
	return fill(b.Dy(), b.Dx(), func(x, y int) color.NRGBA { return m.NRGBAAt(y, x) })
}

func fill(w, h int, f func(x, y int) color.NRGBA) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, f(x, y))
		}
	}
	return m
}

func mustJPEG(tb testing.TB, m image.Image) []byte {
	tb.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: 95}); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func mustPNG(tb testing.TB, m image.Image) []byte {
	tb.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func mustUncompressedPNG(tb testing.TB, m image.Image) []byte {
	tb.Helper()
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&buf, m); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func mustReadFile(tb testing.TB, name string) []byte {
	tb.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// mustDecodeAvatar decodes an avatar as its content type says, and checks
// it is AvatarSize square.
func mustDecodeAvatar(tb testing.TB, b []byte, contentType string) image.Image {
	tb.Helper()
	var m image.Image
	var err error
	switch contentType {
	case "image/jpeg":
		m, err = jpeg.Decode(bytes.NewReader(b))
	case "image/png":
		m, err = png.Decode(bytes.NewReader(b))
	default:
		tb.Fatalf("contentType=%q, want image/jpeg or image/png", contentType)
	}
	if err != nil {
		tb.Fatalf("decode %s: %v", contentType, err)
	}
	if got, want := m.Bounds(), image.Rect(0, 0, deploykit.AvatarSize, deploykit.AvatarSize); got != want {
		tb.Fatalf("bounds=%v, want %v", got, want)
	}
	return m
}

func mustColorAt(tb testing.TB, m image.Image, x, y int, want color.NRGBA) {
	tb.Helper()
	if got := m.At(x, y); !near(got, want) {
		tb.Fatalf("color at (%d, %d)=%v, want about %v", x, y, got, want)
	}
}

// near reports whether c is want, give or take what JPEG loses.
func near(c color.Color, want color.NRGBA) bool {
	got := color.NRGBAModel.Convert(c).(color.NRGBA)
	for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B), int(got.A) - int(want.A)} {
		if d < -40 || d > 40 {
			return false
		}
	}
	return true
}

func mustInvalid(tb testing.TB, err error, message string) {
	tb.Helper()
	if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != message {
		tb.Fatalf("err=%v, want EINVALID %q", err, message)
	}
}

type ifdEntry struct {
	tag, typ     uint16
	count, value uint32
}

func orientationTag(v uint16) ifdEntry {
	return ifdEntry{tag: 0x0112, typ: 3, count: 1, value: uint32(v)}
}

// exif returns an APP1 payload: the EXIF header, then a TIFF structure in
// order whose first IFD holds entries.
func exif(order binary.AppendByteOrder, entries ...ifdEntry) []byte {
	b := []byte("Exif\x00\x00MM\x00*")
	if order == binary.LittleEndian {
		b = []byte("Exif\x00\x00II*\x00")
	}
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, uint16(len(entries)))
	for _, e := range entries {
		b = order.AppendUint16(b, e.tag)
		b = order.AppendUint16(b, e.typ)
		b = order.AppendUint32(b, e.count)
		if e.typ == 3 { // a SHORT sits in the value's first two bytes
			b = append(order.AppendUint16(b, uint16(e.value)), 0, 0)
		} else {
			b = order.AppendUint32(b, e.value)
		}
	}
	return order.AppendUint32(b, 0) // no next IFD
}

// withSegment returns the JPEG jpg with a segment inserted after its SOI
// marker.
func withSegment(jpg []byte, marker byte, payload []byte) []byte {
	n := len(payload) + 2
	return slices.Concat(jpg[:2], []byte{0xff, marker, byte(n >> 8), byte(n)}, payload, jpg[2:])
}

// jpegMarkers returns the markers of a JPEG's segments, up to its first
// scan.
func jpegMarkers(tb testing.TB, b []byte) []byte {
	tb.Helper()
	markers := []byte{b[1]}
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		markers = append(markers, b[i+1])
		if b[i+1] == 0xda {
			return markers
		}
		i += 2 + int(binary.BigEndian.Uint16(b[i+2:]))
	}
	tb.Fatalf("no scan after markers % x", markers)
	return nil
}

// pngChunks returns the types of a PNG's chunks, in order.
func pngChunks(tb testing.TB, b []byte) []string {
	tb.Helper()
	var types []string
	for i := 8; i+8 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[i:]))
		types = append(types, string(b[i+4:i+8]))
		i += 12 + n
	}
	return types
}

// withChunk returns the PNG p with a chunk inserted after its IHDR.
func withChunk(p []byte, typ string, data []byte) []byte {
	const afterIHDR = 8 + 12 + 13
	return slices.Concat(p[:afterIHDR], pngChunk(typ, data), p[afterIHDR:])
}

func pngChunk(typ string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, typ...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// pngHeader returns a PNG's signature and header, claiming w by h, with
// no pixels after them.
func pngHeader(w, h uint32) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 6, 0, 0, 0) // 8-bit RGBA, not interlaced
	return append([]byte("\x89PNG\r\n\x1a\n"), pngChunk("IHDR", ihdr)...)
}

// apng returns a 64-pixel animated PNG of two frames, first and then
// second, as acTL, fcTL and fdAT chunks around an ordinary PNG of first.
func apng(tb testing.TB, first, second color.NRGBA) []byte {
	tb.Helper()
	frame := func(c color.NRGBA) []byte {
		return mustPNG(tb, fill(64, 64, func(x, y int) color.NRGBA { return c }))
	}
	idat := func(p []byte) []byte {
		i := bytes.Index(p, []byte("IDAT"))
		return p[i+4 : i+4+int(binary.BigEndian.Uint32(p[i-4:]))]
	}
	fcTL := func(seq uint32) []byte {
		b := binary.BigEndian.AppendUint32(nil, seq)
		for _, v := range []uint32{64, 64, 0, 0} { // width, height, x, y
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return append(b, 0, 1, 0, 10, 0, 0) // a tenth of a second, no dispose or blend
	}
	p := frame(first)
	const afterIHDR = 8 + 12 + 13
	acTL := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, 2), 0) // 2 frames, looping
	fdAT := append(binary.BigEndian.AppendUint32(nil, 2), idat(frame(second))...)
	iend := len(p) - 12
	return slices.Concat(p[:afterIHDR], pngChunk("acTL", acTL), pngChunk("fcTL", fcTL(0)), p[afterIHDR:iend],
		pngChunk("fcTL", fcTL(1)), pngChunk("fdAT", fdAT), p[iend:])
}

// webpHeader returns a WebP's RIFF header and VP8X chunk, claiming w by
// h, and an empty lossless frame.
func webpHeader(w, h uint32) []byte {
	vp8x := []byte{0, 0, 0, 0, byte(w - 1), byte((w - 1) >> 8), byte((w - 1) >> 16), byte(h - 1), byte((h - 1) >> 8), byte((h - 1) >> 16)}
	return riff(riffChunk("VP8X", vp8x), riffChunk("VP8L", nil))
}

// jpegHeader returns a JPEG's SOI marker and a frame header, marker SOF0
// or SOF2, claiming w by h with components sampled hv, then the start of
// a scan.
func jpegHeader(marker byte, w, h uint16, hv ...byte) []byte {
	sof := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(len(hv))}
	for i, c := range hv {
		sof = append(sof, byte(i+1), c, 0)
	}
	b := withSegment([]byte{0xff, 0xd8}, marker, sof)
	return append(b, 0xff, 0xda, 0, 2)
}

// progressiveScans returns a w by h grey progressive JPEG of scans scans:
// one of every block's DC coefficient, then AC scans that each hold only
// runs of blocks with nothing to add.
func progressiveScans(w, h, scans int) []byte {
	segment := func(b []byte, marker byte, data []byte) []byte {
		b = append(b, 0xff, marker, byte((len(data)+2)>>8), byte(len(data)+2))
		return append(b, data...)
	}
	huffman := func(class byte, symbols ...byte) []byte { // each a 1-bit code
		b := append([]byte{class, byte(len(symbols))}, make([]byte, 15)...)
		return append(b, symbols...)
	}
	b := []byte{0xff, 0xd8}
	b = segment(b, 0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...))
	b = segment(b, 0xc2, []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), 1, 1, 0x11, 0})
	b = segment(b, 0xc4, huffman(0x00, 0x00))       // DC: no difference
	b = segment(b, 0xc4, huffman(0x10, 0x00, 0xe0)) // AC: end of block, and a run of 2^14 of them
	blocks := ((w + 7) / 8) * ((h + 7) / 8)
	b = segment(b, 0xda, []byte{1, 1, 0x00, 0, 0, 0})
	b = append(b, make([]byte, (blocks+7)/8)...)
	runs := (blocks + 1<<14 - 1) >> 14
	ac := make([]byte, (15*runs+7)/8) // a 1 for each run, then its 14 extra bits, all 0
	for i := range runs {
		ac[15*i/8] |= 0x80 >> (15 * i % 8)
	}
	for range scans - 1 {
		b = segment(b, 0xda, []byte{1, 1, 0x00, 1, 63, 0})
		b = append(b, ac...)
	}
	return append(b, 0xff, 0xd9)
}

// interlacedPNG returns a w by h PNG of colorType at depth, interlaced
// with Adam7, as the standard library can't encode one.
func interlacedPNG(tb testing.TB, w, h int, depth, colorType byte) []byte {
	tb.Helper()
	samples := map[byte]int{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[colorType]
	var raw bytes.Buffer
	for _, p := range [7][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
		pw, ph := (w-p[0]+p[2]-1)/p[2], (h-p[1]+p[3]-1)/p[3]
		if pw == 0 || ph == 0 {
			continue
		}
		row := make([]byte, 1+(samples*int(depth)*pw+7)/8) // unfiltered
		for y := range ph {
			for i := 1; i < len(row); i++ {
				row[i] = byte(i*7 + y*13)
			}
			raw.Write(row)
		}
	}
	var z bytes.Buffer
	zw, err := zlib.NewWriterLevel(&z, zlib.NoCompression)
	if err != nil {
		tb.Fatal(err)
	}
	zw.Write(raw.Bytes())
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	ihdr := binary.BigEndian.AppendUint32(nil, uint32(w))
	ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(h))
	ihdr = append(ihdr, depth, colorType, 0, 0, 1)
	b := append([]byte("\x89PNG\r\n\x1a\n"), pngChunk("IHDR", ihdr)...)
	if colorType == 3 {
		b = append(b, pngChunk("PLTE", []byte{0, 0, 0, 255, 255, 255})...)
	}
	b = append(b, pngChunk("IDAT", z.Bytes())...)
	return append(b, pngChunk("IEND", nil)...)
}

// animatedWebP returns testdata/wide.webp's picture as the one frame of
// an animation: VP8X with the animation flag, ANIM, and ANMF holding the
// frame.
func animatedWebP(tb testing.TB) []byte {
	tb.Helper()
	still := mustReadFile(tb, "testdata/wide.webp")
	vp8l := still[12:] // the VP8L chunk, after RIFF, its size and WEBP
	vp8x := []byte{1 << 1, 0, 0, 0, 15, 0, 0, 7, 0, 0}
	anim := []byte{0, 0, 0, 0, 0, 0}
	anmf := append([]byte{0, 0, 0, 0, 0, 0, 15, 0, 0, 7, 0, 0, 100, 0, 0, 0}, vp8l...)
	return riff(riffChunk("VP8X", vp8x), riffChunk("ANIM", anim), riffChunk("ANMF", anmf))
}

func riff(chunks ...[]byte) []byte {
	body := slices.Concat(append([][]byte{[]byte("WEBP")}, chunks...)...)
	return slices.Concat([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body)
}

func riffChunk(id string, data []byte) []byte {
	b := append(binary.LittleEndian.AppendUint32([]byte(id), uint32(len(data))), data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}
