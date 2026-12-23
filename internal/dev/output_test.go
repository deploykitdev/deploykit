package main

import (
	"bytes"
	"testing"
)

func TestOutput(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	out := newOutput(&buf)
	api := out.prefix("api", func(line string) bool { return line != "noise\n" })
	ui := out.prefix("ui", nil)

	api.Write([]byte("one\nnoi"))
	ui.Write([]byte("vite\n"))
	api.Write([]byte("se\ntw"))
	api.Write([]byte("o"))
	api.(flusher).flush()

	if got, want := buf.String(), "[api] one\n[ui] vite\n[api] two\n"; got != want {
		t.Fatalf("output=%q, want %q", got, want)
	}
}
