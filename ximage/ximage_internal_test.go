package ximage

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
	"time"
)

// Two encodes never overlap: one waits while another holds the encoder,
// so MaxDecodeMemory bounds the program, not each upload.
func TestAvatarEncoder_OneAtATime(t *testing.T) {
	t.Parallel()

	var src bytes.Buffer
	if err := jpeg.Encode(&src, image.NewGray(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	e := NewAvatarEncoder()
	e.mu.Lock()
	done := make(chan error, 1)
	go func() {
		_, _, err := e.EncodeAvatar(src.Bytes())
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("encoded while another encode held the encoder (err=%v)", err)
	case <-time.After(100 * time.Millisecond):
	}
	e.mu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
