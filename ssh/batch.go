package ssh

import (
	"io"
	"sync"
	"time"
)

const (
	batchSize  = 8 << 10
	batchDelay = 20 * time.Millisecond
)

type batchWriter struct {
	w io.Writer

	mu  sync.Mutex
	buf []byte
	due *time.Timer
	err error
}

func newBatchWriter(w io.Writer) *batchWriter { return &batchWriter{w: w} }

func (b *batchWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.buf) > 0 && len(b.buf)+len(p) > batchSize {
		b.flushLocked()
	}
	if b.err != nil {
		return 0, b.err
	}
	b.buf = append(b.buf, p...)
	switch {
	case len(b.buf) >= batchSize:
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
