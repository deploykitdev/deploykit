package ximage

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"sync"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.AvatarEncoder = (*AvatarEncoder)(nil)

// jpegQuality is the quality of an avatar without transparency: past it,
// a 256-pixel photo grows without looking better.
const jpegQuality = 85

// AvatarEncoder decodes a JPEG, PNG or WebP picture, told apart by its
// first bytes, and encodes the avatar as a JPEG, or as a PNG if any of it
// is transparent. An animated PNG gives its first frame; an animated WebP
// is refused, as x/image/webp doesn't decode one.
type AvatarEncoder struct {
	// MaxDecodeMemory is the most memory, in bytes, that turning one
	// picture into an avatar may take. Before a picture is decoded, its
	// headers say what decoding it will take, which depends on how it is
	// encoded as much as on its size, and a picture that would take more
	// is refused. Defaults to 256 MiB, which takes a 36-megapixel JPEG
	// as a camera saves one (baseline, 4:2:0) and a 24-megapixel phone
	// photo, but not a 25-megapixel progressive CMYK JPEG. A lossless WebP,
	// or a lossy one with alpha, gets far less: x/image/webp may take 200
	// MiB for its Huffman codes, whatever its size, and its headers can't
	// say how much less.
	MaxDecodeMemory int64

	// mu lets one picture be decoded at a time. MaxDecodeMemory bounds one
	// decode; this makes it bound the program, however many users upload
	// at once.
	mu sync.Mutex
}

func NewAvatarEncoder() *AvatarEncoder {
	return &AvatarEncoder{MaxDecodeMemory: 256 << 20}
}

const notPicture deploykit.Text = "Use a JPEG, PNG or WebP picture."

func (e *AvatarEncoder) EncodeAvatar(src []byte) ([]byte, string, error) {
	f, cost, ok := memory(src)
	if !ok {
		return nil, "", deploykit.Errorf(deploykit.EINVALID, notPicture)
	}
	if cost > e.MaxDecodeMemory {
		return nil, "", deploykit.Errorf(deploykit.EINVALID, "Use a picture with a smaller width and height.")
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	// The scaler reads the decoded picture's buffers directly, so a decoder
	// that returned inconsistent ones panics there: both are contained.
	avatar, err := safely(func() (*image.NRGBA, error) {
		m, err := f.decode(bytes.NewReader(src))
		if err != nil {
			return nil, err
		}
		return square(m)
	})
	if err != nil {
		return nil, "", deploykit.Errorf(deploykit.EINVALID, notPicture)
	}
	if f.orientation != nil {
		avatar = orient(avatar, f.orientation(src))
	}

	var buf bytes.Buffer
	if !avatar.Opaque() {
		if err := png.Encode(&buf, avatar); err != nil {
			return nil, "", fmt.Errorf("encode png: %w", err)
		}
		return buf.Bytes(), "image/png", nil
	}
	if err := jpeg.Encode(&buf, avatar, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), "image/jpeg", nil
}

// memory returns the format of src and the most memory turning it into
// an avatar takes, from its headers alone; false if src isn't a picture
// whose headers it reads.
func memory(src []byte) (*format, int64, bool) {
	f := formatOf(src)
	if f == nil {
		return nil, 0, false
	}
	config, err := safely(func() (image.Config, error) { return f.decodeConfig(bytes.NewReader(src)) })
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return nil, 0, false
	}
	cost, ok := f.decodeCost(src, config)
	if !ok {
		return nil, 0, false
	}
	return f, cost + encodeCost(config), true
}

type format struct {
	decodeConfig func(io.Reader) (image.Config, error)
	decode       func(io.Reader) (image.Image, error)

	// decodeCost returns, from src's headers alone, the most memory
	// decode will allocate for it, in bytes; false if src isn't a picture
	// it will decode, as when the headers can't be read. It never returns
	// less than decode takes.
	decodeCost func(src []byte, config image.Config) (int64, bool)

	// orientation returns src's EXIF orientation, or is nil for a format
	// whose pictures aren't turned.
	orientation func(src []byte) int
}

var (
	jpegFormat = &format{jpeg.DecodeConfig, jpeg.Decode, jpegDecodeCost, jpegOrientation}
	pngFormat  = &format{png.DecodeConfig, png.Decode, pngDecodeCost, nil}
	webpFormat = &format{webp.DecodeConfig, webp.Decode, webpDecodeCost, nil}
)

// formatOf returns the format of src, by its signature, or nil if it is
// none of the three.
func formatOf(src []byte) *format {
	switch {
	case bytes.HasPrefix(src, []byte("\xff\xd8\xff")):
		return jpegFormat
	case bytes.HasPrefix(src, []byte("\x89PNG\r\n\x1a\n")):
		return pngFormat
	case len(src) >= 12 && string(src[:4]) == "RIFF" && string(src[8:12]) == "WEBP":
		return webpFormat
	}
	return nil
}

// encodeCost is the memory that making the avatar takes besides decoding:
// the scaler's buffer, a row of AvatarSize float64 colours for each row
// of the central square, and its weights; the avatar and its turned copy;
// and, for every picture alike, the decoders' and encoders' own state,
// such as zlib's window and deflate's tables.
func encodeCost(config image.Config) int64 {
	side := int64(min(config.Width, config.Height))
	const scaled = deploykit.AvatarSize * 4 * 8
	const weights = 2 * 4 * 16 // 2 axes, 4 weights of 16 bytes each per source pixel, at most
	return side*(scaled+weights) + fixedCost
}

// fixedCost is what making any avatar takes, whatever the picture: at
// most 2 MiB, measured, for a PNG avatar of noise, which compresses
// least.
const fixedCost = 3 << 20

// safely calls f, turning a panic into an error: the decoders read bytes
// anyone can upload, and a bug one of them hits must refuse that upload,
// not take the program down.
func safely[T any](f func() (T, error)) (v T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("decode picture: panic: %v", r)
		}
	}()
	return f()
}

// square scales the central square of m to AvatarSize pixels a side, with
// Catmull-Rom, which x/image widens to every source pixel when shrinking,
// so a photo shrunk twenty times over stays smooth rather than aliased.
//
// It scales straight from the decoded picture, in whatever form the
// decoder returned, so the full-size picture is never copied.
func square(m image.Image) (*image.NRGBA, error) {
	b := m.Bounds()
	side := min(b.Dx(), b.Dy())
	if side <= 0 {
		return nil, errors.New("empty picture")
	}
	at := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := image.NewNRGBA(image.Rect(0, 0, deploykit.AvatarSize, deploykit.AvatarSize))
	draw.CatmullRom.Scale(dst, dst.Bounds(), scalable(m), image.Rectangle{Min: at, Max: at.Add(image.Pt(side, side))}, draw.Src, nil)
	return dst, nil
}

// scalable returns m as x/image/draw reads it without allocating. It has
// its own paths for most pictures the decoders return, and reads any
// other image.RGBA64Image through RGBA64At, but a YCbCr picture
// subsampled other than 4:4:4, 4:2:2, 4:2:0 or 4:4:0, such as a 4:1:1
// JPEG, it reads through At, which allocates for every pixel: hundreds
// of MiB for a large one. Hidden behind the interface, such a picture
// takes the RGBA64At path too.
func scalable(m image.Image) image.Image {
	if m, ok := m.(*image.YCbCr); ok {
		switch m.SubsampleRatio {
		case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440:
		default:
			return struct{ image.RGBA64Image }{m}
		}
	}
	return m
}

// orient returns the square m turned upright from how a camera stored it,
// by an EXIF orientation from 1 to 8. Each pixel of the result is taken
// from where the orientation says it was stored.
func orient(m *image.NRGBA, orientation int) *image.NRGBA {
	if orientation < 2 || orientation > 8 {
		return m
	}
	n := m.Bounds().Dx()
	out := image.NewNRGBA(m.Bounds())
	for y := range n {
		for x := range n {
			sx, sy := x, y
			switch orientation {
			case 2: // flip left to right
				sx = n - 1 - x
			case 3: // turn half a turn
				sx, sy = n-1-x, n-1-y
			case 4: // flip top to bottom
				sy = n - 1 - y
			case 5: // flip along the diagonal from the top left
				sx, sy = y, x
			case 6: // turn a quarter clockwise
				sx, sy = y, n-1-x
			case 7: // flip along the diagonal from the top right
				sx, sy = n-1-y, n-1-x
			case 8: // turn a quarter anticlockwise
				sx, sy = n-1-y, x
			}
			out.SetNRGBA(x, y, m.NRGBAAt(sx, sy))
		}
	}
	return out
}
