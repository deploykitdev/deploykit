package ssh

import (
	"io"
	"sync"
	"time"
)

// x/crypto keeps, for as long as a connection lasts, a buffer as large as
// the largest packet it sent and another for the largest it received.
const packetSize = 8 << 10

type smallPackets struct{ w io.Writer }

func (s smallPackets) Write(p []byte) (written int, err error) {
	for len(p) > 0 && err == nil {
		var n int
		n, err = s.w.Write(p[:min(len(p), packetSize)])
		written, p = written+n, p[n:]
	}
	return written, err
}

const batchDelay = 20 * time.Millisecond

type batchWriter struct {
	w io.Writer

	mu  sync.Mutex
	buf []byte
	due *time.Timer
	err error
}

func newBatchWriter(w io.Writer) *batchWriter { return &batchWriter{w: smallPackets{w}} }

func (b *batchWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.buf) > 0 && len(b.buf)+len(p) > packetSize {
		b.flushLocked()
	}
	if b.err != nil {
		return 0, b.err
	}
	b.buf = append(b.buf, p...)
	switch {
	case len(b.buf) >= packetSize:
		b.flushLocked()
	case b.due == nil:
		b.due = time.AfterFunc(batchDelay, func() { b.Flush() })
	}
	return len(p), b.err
}

func (b *batchWriter) Flush() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.flushLocked()
	return b.err
}

func (b *batchWriter) flushLocked() {
	if b.due != nil {
		b.due.Stop()
		b.due = nil
	}
	if len(b.buf) == 0 || b.err != nil {
		return
	}
	_, b.err = b.w.Write(b.buf)
	b.buf = b.buf[:0]
}
