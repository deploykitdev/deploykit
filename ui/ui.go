package ui

//go:generate go run ../internal/uigen src/limits.gen.ts
//go:generate pnpm install --frozen-lockfile
//go:generate pnpm build

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built app, or nil if dist/ holds no build.
func Dist() fs.FS {
	return built(dist)
}

func built(fsys fs.FS) fs.FS {
	sub, err := fs.Sub(fsys, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
