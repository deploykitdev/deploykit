package main

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Polling, rather than
// OS file events, works the same on every OS, editor and filesystem.
const pollEvery = 250 * time.Millisecond

// settleFor is how long files must stay unchanged after a change before
// it is acted on, so a save of several files, or a branch switch, causes
// one rebuild.
const settleFor = 150 * time.Millisecond

// include sees every directory too, and returns false to skip it. A file
// whose modification time changes but whose content doesn't, as after
// touch, isn't a change.
type watcher struct {
	root string

	mu      sync.Mutex // guards include, which track replaces
	include func(path string, isDir bool) bool

	last map[string]stamp
}

type stamp struct {
	mod  time.Time
	size int64
	sum  [32]byte
}

func newWatcher(root string, include func(path string, isDir bool) bool) *watcher {
	w := &watcher{root: root, include: include}
	w.last = w.snapshot(nil)
	return w
}

func (w *watcher) snapshot(prev map[string]stamp) map[string]stamp {
	w.mu.Lock()
	include := w.include
	w.mu.Unlock()
	files := make(map[string]stamp)
	filepath.WalkDir(w.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if !include(path, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if !include(path, false) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		s := stamp{mod: info.ModTime(), size: info.Size()}
		if p, ok := prev[path]; ok && p.mod.Equal(s.mod) && p.size == s.size {
			s.sum = p.sum
		} else if b, err := os.ReadFile(path); err == nil {
			s.sum = sha256.Sum256(b)
		}
		files[path] = s
		return nil
	})
	return files
}

// settled returns the files added, changed or removed since the last
// call, once they have stopped changing, and when the change was first
// seen; or nil if none have changed.
func (w *watcher) settled(ctx context.Context) ([]string, time.Time) {
	now := w.snapshot(w.last)
	if sameContent(now, w.last) {
		w.last = now // a touch: keep the new times, so it isn't rehashed
		return nil, time.Time{}
	}
	seen := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil, time.Time{}
		case <-time.After(settleFor):
		}
		again := w.snapshot(now)
		if sameStamps(again, now) {
			break
		}
		now = again
	}
	changed := diff(w.last, now)
	w.last = now
	return changed, seen
}

func (w *watcher) rebase() {
	w.last = w.snapshot(w.last)
}

// It keeps
// the old rules if go list fails.
func (w *watcher) track() {
	out, err := exec.Command("go", "list", "-deps",
		"-f", `{{if not .Standard}}{{.Dir}}{{range .EmbedFiles}}{{"\t"}}{{.}}{{end}}{{end}}`,
		"./cmd/deploykit", "./cmd/agentd").Output()
	if err != nil {
		return
	}
	root, err := os.Getwd()
	if err != nil {
		return
	}
	dirs := map[string]bool{".": true}
	pkgs := map[string]bool{}
	embeds := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, "\t")
		dir, err := filepath.Rel(root, fields[0])
		if err != nil || strings.HasPrefix(dir, "..") {
			continue
		}
		pkgs[dir] = true
		for d := dir; d != "."; d = filepath.Dir(d) {
			dirs[d] = true
		}
		for _, f := range fields[1:] {
			path := filepath.Join(dir, filepath.FromSlash(f))
			embeds[path] = true
			for d := filepath.Dir(path); d != dir; d = filepath.Dir(d) {
				dirs[d] = true
			}
		}
	}
	include := func(path string, isDir bool) bool {
		if isDir {
			return isAPISource(path, true) && dirs[path]
		}
		for d := filepath.Dir(path); d != "."; d = filepath.Dir(d) {
			if !isAPISource(d, true) {
				return false
			}
		}
		if embeds[path] || path == "go.mod" || path == "go.sum" {
			return true
		}
		return isAPISource(path, false) && strings.HasSuffix(path, ".go") && pkgs[filepath.Dir(path)]
	}
	w.setInclude(include)
}

func (w *watcher) setInclude(include func(path string, isDir bool) bool) {
	w.mu.Lock()
	w.include = include
	w.mu.Unlock()
	for path := range w.last {
		if !include(path, false) {
			delete(w.last, path)
		}
	}
	w.adoptNewlyTracked()
}

func (w *watcher) adoptNewlyTracked() {
	for path, s := range w.snapshot(w.last) {
		if _, ok := w.last[path]; !ok {
			w.last[path] = s
		}
	}
}

func sameStamps(a, b map[string]stamp) bool {
	if len(a) != len(b) {
		return false
	}
	for path, s := range a {
		if t, ok := b[path]; !ok || t != s {
			return false
		}
	}
	return true
}

func sameContent(a, b map[string]stamp) bool {
	if len(a) != len(b) {
		return false
	}
	for path, s := range a {
		if t, ok := b[path]; !ok || t.sum != s.sum {
			return false
		}
	}
	return true
}

func diff(before, after map[string]stamp) []string {
	var changed []string
	for path, s := range after {
		if t, ok := before[path]; !ok || t.sum != s.sum {
			changed = append(changed, path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = append(changed, path)
		}
	}
	slices.Sort(changed)
	return changed
}

func isAPISource(path string, isDir bool) bool {
	name := filepath.Base(path)
	if isDir {
		if path == "." {
			return true
		}
		switch {
		case strings.HasPrefix(name, "."), strings.HasPrefix(name, "_"):
			return false
		case name == "node_modules", name == "testdata", name == "dist", name == "deploykit_data":
			return false
		case path == filepath.Join("internal", "dev"):
			return false
		}
		return true
	}
	switch {
	case strings.HasSuffix(name, "_test.go"):
		return false
	case strings.HasSuffix(name, ".go"), strings.HasSuffix(name, ".sql"):
		return true
	case path == "go.mod", path == "go.sum":
		return true
	}
	return false
}
