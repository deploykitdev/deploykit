package ximage

// Memory returns what EncodeAvatar expects turning src into an avatar to
// take, in bytes, or false if it can't read src's headers.
func Memory(src []byte) (int64, bool) {
	_, n, ok := memory(src)
	return n, ok
}

func Orientation(jpg []byte) int { return jpegOrientation(jpg) }
