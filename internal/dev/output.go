package main

import (
	"bytes"
	"io"
	"os"
	"sync"
)

type output struct {
	mu    sync.Mutex
	w     io.Writer
	color bool
}

func newOutput(w io.Writer) *output {
	color := false
	if f, ok := w.(*os.File); ok && os.Getenv("NO_COLOR") == "" {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			color = true
		}
	}
	return &output{w: w, color: color}
}

var colors = map[string]string{"dev": "\x1b[36m", "api": "\x1b[32m", "ui": "\x1b[35m", "types": "\x1b[34m"}

// keep, if not
// nil, drops the lines it returns false for. Call flush when done, to
// write a last line with no newline.
func (o *output) prefix(name string, keep func(line string) bool) io.Writer {
	label := "[" + name + "] "
	if o.color {
		label = colors[name] + "[" + name + "]\x1b[0m "
	}
	return &prefixWriter{out: o, label: []byte(label), keep: keep}
}

type flusher interface{ flush() }

type prefixWriter struct {
	out   *output
	label []byte
	keep  func(string) bool
	mu    sync.Mutex
	buf   []byte
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buf = append(p.buf, b...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			break
		}
		p.writeLine(p.buf[:i+1])
		p.buf = p.buf[i+1:]
	}
	return len(b), nil
}

func (p *prefixWriter) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.buf) > 0 {
		p.writeLine(append(p.buf, '\n'))
		p.buf = nil
	}
}

func (p *prefixWriter) writeLine(line []byte) {
	if p.keep != nil && !p.keep(string(line)) {
		return
	}
	p.out.mu.Lock()
	defer p.out.mu.Unlock()
	p.out.w.Write(p.label)
	p.out.w.Write(line)
}
