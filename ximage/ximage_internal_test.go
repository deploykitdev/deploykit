package ximage

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestAvatarEncoder_OneAtATime(t *testing.T) {
	e := NewAvatarEncoder()
	decoded := false
	replaceJPEGDecoder(t, func(r io.Reader) (image.Image, error) {
		decoded = true
		if e.mu.TryLock() {
			e.mu.Unlock()
			t.Error("another picture could be decoded at the same time")
		}
		return jpeg.Decode(r)
	})
	if _, _, err := e.EncodeAvatar(mustGrayJPEG(t)); err != nil {
		t.Fatal(err)
	}
	if !decoded {
		t.Fatal("the picture wasn't decoded")
	}
	if !e.mu.TryLock() {
		t.Fatal("the encoder is still held after its picture is encoded")
	}
}

func TestAvatarEncoder_ErrDecoderPanics(t *testing.T) {
	replaceJPEGDecoder(t, func(io.Reader) (image.Image, error) { panic("index out of range") })
	_, _, err := NewAvatarEncoder().EncodeAvatar(mustGrayJPEG(t))
	if deploykit.ErrorCode(err) != deploykit.EINVALID || deploykit.ErrorMessage(err) != string(notPicture) {
		t.Fatalf("err=%v, want EINVALID %q", err, notPicture)
	}
}

func replaceJPEGDecoder(tb testing.TB, decode func(io.Reader) (image.Image, error)) {
	tb.Helper()
	original := jpegFormat.decode
	tb.Cleanup(func() { jpegFormat.decode = original })
	jpegFormat.decode = decode
}

func mustGrayJPEG(tb testing.TB) []byte {
	tb.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 64, 64)), nil); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}
