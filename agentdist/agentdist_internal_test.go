package agentdist

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"testing"
	"testing/fstest"
)

type embeddedBuilds struct{ files fstest.MapFS }

func (b embeddedBuilds) Open(name string) (fs.File, error) {
	f, err := b.files.Open(name)
	if err != nil || path.Base(name) == "version" {
		return f, err
	}
	return embeddedBuild{f, f.(io.ReaderAt)}, nil
}

type embeddedBuild struct {
	fs.File
	io.ReaderAt
}

func (embeddedBuild) Read([]byte) (int, error) {
	return 0, errors.New("a build was read whole when it was opened")
}

func TestReadInPlace_LeavesTheBuildsInTheBinary(t *testing.T) {
	t.Parallel()

	version, builds := readInPlace(embeddedBuilds{fstest.MapFS{
		"dist/version":          {Data: []byte("1.2.0\n")},
		"dist/" + Name("amd64"): {Data: []byte("amd")},
		"dist/" + Name("arm64"): {Data: []byte("arm64")},
	}})
	if version != "1.2.0" || len(builds) != 2 {
		t.Fatalf("version=%q with %d builds, want 1.2.0 and both, none of them read when opened", version, len(builds))
	}
	for arch, want := range map[string]string{"amd64": "amd", "arm64": "arm64"} {
		if got, err := io.ReadAll(builds[arch]); err != nil || string(got) != want {
			t.Errorf("%s: read %q, err=%v, want %q", arch, got, err, want)
		}
	}
}
