package ui

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestBuilt(t *testing.T) {
	t.Parallel()

	if got := built(fstest.MapFS{"dist/.gitkeep": {}}); got != nil {
		t.Fatal("an empty dist counted as a build")
	}
	got := built(fstest.MapFS{"dist/.gitkeep": {}, "dist/index.html": {Data: []byte("app")}})
	if got == nil {
		t.Fatal("a build wasn't found")
	}
	if b, err := fs.ReadFile(got, "index.html"); err != nil || string(b) != "app" {
		t.Fatalf("index.html=%q err=%v, want the build's", b, err)
	}
}
