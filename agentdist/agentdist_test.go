package agentdist_test

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"

	"github.com/deploykitdev/deploykit/agentdist"
)

func TestRead(t *testing.T) {
	t.Parallel()

	if v, b := agentdist.Read(fstest.MapFS{".gitkeep": {}}); v != "" || b != nil {
		t.Fatalf("an empty dist read as version %q with %d builds", v, len(b))
	}
	partial := fstest.MapFS{"version": {Data: []byte("1.2.0\n")}, "deploykit-agent-linux-amd64": {Data: []byte("amd")}}
	if v, b := agentdist.Read(partial); v != "" || b != nil {
		t.Fatalf("a dist missing arm64 read as version %q with %d builds", v, len(b))
	}
	partial["deploykit-agent-linux-arm64"] = &fstest.MapFile{Data: []byte("arm")}
	v, b := agentdist.Read(partial)
	if v != "1.2.0" || mustRead(t, b["amd64"]) != "amd" || mustRead(t, b["arm64"]) != "arm" {
		t.Fatalf("version=%q builds=%v, want 1.2.0 and both", v, b)
	}
}

func TestRead_KeepsTheBuildsItRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, content := range map[string]string{"version": "1.2.0", agentdist.Name("amd64"): "amd", agentdist.Name("arm64"): "arm"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, b := agentdist.Read(os.DirFS(dir))
	if err := os.WriteFile(filepath.Join(dir, agentdist.Name("amd64")), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, b["amd64"]); got != "amd" {
		t.Fatalf("after a rebuild in the directory the build reads %q, want the one read at start", got)
	}
}

func TestBuilds_AreNotCopiedToTheHeap(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	version, builds := agentdist.Builds()
	runtime.ReadMemStats(&after)
	if version == "" {
		t.Skip("no agent builds; run go generate ./agentdist")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Fatalf("opening %d builds allocated %d bytes, want them left in the binary", len(builds), n)
	}
	for arch, build := range builds {
		if got := mustRead(t, build); int64(len(got)) != build.Size() || got[:4] != "\x7fELF" {
			t.Errorf("%s: read %d bytes of %d, or not an ELF binary", arch, len(got), build.Size())
		}
	}
}

func mustRead(tb testing.TB, build *io.SectionReader) string {
	tb.Helper()
	b, err := io.ReadAll(io.NewSectionReader(build, 0, build.Size()))
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}
