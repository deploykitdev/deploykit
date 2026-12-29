package agentdist

//go:generate go run build.go

import (
	"bytes"
	"embed"
	"io"
	"io/fs"
	"strings"
)

//go:embed all:dist
var dist embed.FS

func Arches() []string {
	return []string{"amd64", "arm64"}
}

func Builds() (version string, builds map[string]*io.SectionReader) {
	return readInPlace(dist)
}

func readInPlace(fsys fs.FS) (version string, builds map[string]*io.SectionReader) {
	sub, err := fs.Sub(fsys, "dist")
	if err != nil {
		return "", nil
	}
	return read(sub, openInPlace)
}

func Read(fsys fs.FS) (version string, builds map[string]*io.SectionReader) {
	return read(fsys, openCopy)
}

func read(fsys fs.FS, open func(fsys fs.FS, name string) (*io.SectionReader, error)) (version string, builds map[string]*io.SectionReader) {
	v, err := fs.ReadFile(fsys, "version")
	if err != nil {
		return "", nil
	}
	builds = map[string]*io.SectionReader{}
	for _, arch := range Arches() {
		build, err := open(fsys, Name(arch))
		if err != nil {
			return "", nil
		}
		builds[arch] = build
	}
	return strings.TrimSpace(string(v)), builds
}

func openInPlace(fsys fs.FS, name string) (*io.SectionReader, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return io.NewSectionReader(f.(io.ReaderAt), 0, info.Size()), nil
}

func openCopy(fsys fs.FS, name string) (*io.SectionReader, error) {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	return io.NewSectionReader(bytes.NewReader(b), 0, int64(len(b))), nil
}

func Name(arch string) string {
	return "deploykit-agent-linux-" + arch
}
