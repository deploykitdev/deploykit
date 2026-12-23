package main

import (
	"bytes"
	"os"
	"testing"
)

func TestLimits(t *testing.T) {
	t.Parallel()

	const path = "../../ui/src/limits.gen.ts"
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, limits()) {
		t.Errorf("ui/src/limits.gen.ts is not what internal/uigen writes from deploykit's constants; regenerate it with:\n\tgo generate ./ui\nor, without building the dashboard:\n\tgo run ./internal/uigen ui/src/limits.gen.ts")
	}
}
