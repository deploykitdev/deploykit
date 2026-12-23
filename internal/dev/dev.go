package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Its fields are used from the goroutine running
// run, except where noted.
type dev struct {
	out       *output
	log       io.Writer
	agentHost string
	agentAddr string
	dataDir   string
	binDir    string
	proxy     *proxy
	children  *children

	goFiles *watcher
	uiDeps  *watcher

	api   *proc
	types *proc

	uiMu sync.Mutex // guards ui, which Vite's exit goroutine restarts
	ui   *proc

	sawMigrateErr atomic.Bool
}

// It reports whether it installed.
func (d *dev) installUI(ctx context.Context) (bool, error) {
	marker := filepath.Join(stateDir, "ui-installed")
	if _, err := os.Stat(filepath.Join("ui", "node_modules")); err == nil {
		if have, err := os.ReadFile(marker); err == nil && string(have) == depsSum() {
			return false, nil
		}
	}
	fmt.Fprintln(d.log, "installing dashboard dependencies")
	cmd := exec.CommandContext(ctx, "pnpm", "install", "--reporter=append-only")
	cmd.Dir = "ui"
	cmd.Env = nodeEnv()
	w := d.out.prefix("ui", nil)
	cmd.Stdout, cmd.Stderr = w, w
	inGroup(cmd)
	err := cmd.Run()
	w.(flusher).flush()
	if err != nil {
		return false, fmt.Errorf("pnpm install: %w", err)
	}
	// pnpm may rewrite the lockfile, so the sum is taken after.
	if err := os.WriteFile(marker, []byte(depsSum()), 0o644); err != nil {
		return false, err
	}
	if d.uiDeps != nil {
		d.uiDeps.rebase()
	}
	return true, nil
}

func depsSum() string {
	h := sha256.New()
	for _, f := range []string{"package.json", "pnpm-lock.yaml"} {
		b, _ := os.ReadFile(filepath.Join("ui", f))
		fmt.Fprintf(h, "%s %d\n", f, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// nodeEnv is the environment for pnpm and what it runs, without Node's
// deprecation notices about pnpm's own code, which no one here can fix.
func nodeEnv() []string {
	env := os.Environ()
	opts := "--disable-warning=DEP0169"
	for i, kv := range env {
		if v, ok := strings.CutPrefix(kv, "NODE_OPTIONS="); ok {
			env[i] = "NODE_OPTIONS=" + strings.TrimSpace(v+" "+opts)
			return env
		}
	}
	return append(env, "NODE_OPTIONS="+opts)
}

// startUI starts Vite and returns a channel closed once it answers or has
// failed. Vite updates the browser itself as the dashboard's code
// changes, and restarts itself when its config does.
func (d *dev) startUI(ctx context.Context) <-chan struct{} {
	ready := make(chan struct{})
	addr, err := freeAddr()
	if err != nil {
		fmt.Fprintln(d.log, err)
		d.proxy.ui.set(stateDown, "", "The dashboard's dev server (Vite) couldn't start: see the dev terminal.")
		close(ready)
		return ready
	}
	d.proxy.ui.set(stateRestarting, "", "")
	_, port, _ := strings.Cut(addr, ":")
	cmd := exec.Command("pnpm", "exec", "vite",
		"--host", "127.0.0.1", "--port", port, "--strictPort", "--clearScreen", "false")
	cmd.Dir = "ui"
	cmd.Env = nodeEnv()
	start := time.Now()
	p, err := d.startProc(cmd, "ui", viteFilter())
	if err != nil {
		fmt.Fprintf(d.log, "start vite: %v\n", err)
		d.proxy.ui.set(stateDown, "", "The dashboard's dev server (Vite) couldn't start: see the dev terminal.")
		close(ready)
		return ready
	}
	d.uiMu.Lock()
	d.ui = p
	d.uiMu.Unlock()

	go func() {
		defer close(ready)
		if waitHTTP(ctx, "http://"+addr+"/", p.done, 60*time.Second) {
			d.proxy.ui.set(stateUp, addr, "")
			fmt.Fprintf(d.out.prefix("ui", nil), "ready in %s\n", since(start))
			return
		}
		if ctx.Err() == nil && p.running() {
			fmt.Fprintln(d.log, "vite didn't answer within 60s")
			d.proxy.ui.set(stateDown, "", "The dashboard's dev server (Vite) didn't start: see the dev terminal.")
		}
	}()
	go func() {
		<-p.done
		if ctx.Err() != nil || p.stopping.Load() {
			return
		}
		if time.Since(start) > 10*time.Second {
			fmt.Fprintf(d.log, "vite exited (%v); starting it again\n", p.err)
			d.startUI(ctx)
			return
		}
		fmt.Fprintf(d.log, "vite exited (%v); fix the error above, then save ui/package.json or restart dev\n", p.err)
		d.proxy.ui.set(stateDown, "", "The dashboard's dev server (Vite) stopped: see the dev terminal.")
	}()
	return ready
}

func (d *dev) stopUI() {
	d.uiMu.Lock()
	p := d.ui
	d.uiMu.Unlock()
	if p != nil {
		p.stop(5 * time.Second)
	}
}

// viteFilter drops Vite's banner, which names Vite's own address rather
// than the one to open, and its blank lines.
func viteFilter() func(string) bool {
	return func(line string) bool {
		return strings.TrimSpace(line) != "" && !strings.Contains(line, "➜") && !strings.Contains(line, "VITE v")
	}
}

// startTypes runs the TypeScript checker in watch mode, since Vite only
// strips types and never reports a type error.
func (d *dev) startTypes(ctx context.Context) {
	cmd := exec.Command("pnpm", "exec", "tsc", "--noEmit", "--watch", "--preserveWatchOutput")
	cmd.Dir = "ui"
	cmd.Env = nodeEnv()
	p, err := d.startProc(cmd, "types", typesFilter())
	if err != nil {
		fmt.Fprintf(d.log, "start tsc: %v\n", err)
		return
	}
	d.types = p
}

func (d *dev) stopTypes() {
	if d.types != nil {
		d.types.stop(5 * time.Second)
	}
}

func typesFilter() func(string) bool {
	var failing atomic.Bool
	return func(line string) bool {
		switch {
		case strings.TrimSpace(line) == "",
			strings.Contains(line, "Starting compilation"),
			strings.Contains(line, "Starting incremental compilation"):
			return false
		case strings.Contains(line, "Found 0 errors"):
			return failing.Swap(false)
		case strings.Contains(line, "Found ") && strings.Contains(line, " error"):
			failing.Store(true)
		}
		return true
	}
}

// changedAt is when the change that caused it was seen, for the timing
// it reports.
func (d *dev) rebuildAPI(ctx context.Context, changedAt time.Time) {
	fmt.Fprintln(d.log, "building api")
	bin := filepath.Join(d.binDir, "deploykit")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	next := bin + ".next"
	if err := os.MkdirAll(d.binDir, 0o755); err != nil {
		d.apiFailed(fmt.Sprintf("build failed: %v", err))
		return
	}
	var output bytes.Buffer
	version, err := newAgentBuilder(ctx, &output).Build()
	if err == nil {
		build := exec.CommandContext(ctx, "go", "build", "-ldflags", "-X main.version="+version, "-o", next, "./cmd/deploykit")
		build.Stdout, build.Stderr = &output, &output
		inGroup(build)
		err = build.Run()
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		w := d.out.prefix("api", nil)
		w.Write(output.Bytes())
		w.(flusher).flush()
		if output.Len() == 0 {
			fmt.Fprintf(d.log, "go build: %v\n", err)
		}
		d.apiFailed("")
		return
	}
	d.goFiles.track()

	d.proxy.api.set(stateRestarting, "", "")
	d.proxy.buildFailed.Store(false)
	d.stopAPI()
	if err := os.Rename(next, bin); err != nil {
		d.apiFailed(fmt.Sprintf("build failed: %v", err))
		return
	}
	addr, err := freeAddr()
	if err != nil {
		d.apiFailed(err.Error())
		return
	}
	cmd := exec.Command(bin, "serve",
		"--http", addr,
		"--data", d.dataDir,
		"--insecure-http")
	cmd.Env = append(os.Environ(), "DEPLOYKIT_DEV_MULTIPASS=multipass", "DEPLOYKIT_AGENT_URL="+d.agentURL())
	p, err := d.startProc(cmd, "api", d.apiFilter())
	if err != nil {
		d.apiFailed(fmt.Sprintf("start api: %v", err))
		return
	}
	d.api = p
	go func() {
		<-p.done
		if ctx.Err() == nil && !p.stopping.Load() {
			fmt.Fprintf(d.log, "api exited (%v); fix the error above and save to restart it\n", p.err)
			if d.sawMigrateErr.Swap(false) {
				fmt.Fprintln(d.log, "the dev database doesn't match this code's migrations, as after switching branches; start over with: go run ./internal/dev -reset")
			}
			d.proxy.api.set(stateDown, "", "The API stopped: see the dev terminal.")
		}
	}()
	if !waitHTTP(ctx, "http://"+addr+"/healthz", p.done, 30*time.Second) {
		if ctx.Err() == nil && p.running() {
			fmt.Fprintln(d.log, "api didn't answer /healthz within 30s")
			d.proxy.api.set(stateDown, "", "The API didn't start: see the dev terminal.")
		}
		return
	}
	if !p.running() {
		return // it answered, then crashed; its exit goroutine reported it
	}
	d.proxy.api.set(stateUp, addr, "")
	fmt.Fprintf(d.log, "api ready in %s\n", since(changedAt))
}

func (d *dev) apiFailed(msg string) {
	if msg != "" {
		fmt.Fprintln(d.log, msg)
	}
	if d.api != nil && d.api.running() {
		d.proxy.buildFailed.Store(true)
		fmt.Fprintln(d.log, "build failed; the previous build is still serving")
		return
	}
	fmt.Fprintln(d.log, "build failed; the API is down until it builds")
	d.proxy.api.set(stateDown, "", "The API failed to build: see the dev terminal.")
}

func (d *dev) stopAPI() {
	if d.api != nil {
		d.api.stop(5 * time.Second)
	}
}

func (d *dev) apiFilter() func(string) bool {
	return func(line string) bool {
		switch {
		case strings.Contains(line, `msg="insecure HTTP`),
			strings.Contains(line, "msg=listening"),
			strings.Contains(line, "path=/healthz"):
			return false
		case strings.Contains(line, "open database: migrate:"):
			d.sawMigrateErr.Store(true)
		}
		return true
	}
}

// watchers starts watching, before the first build, so an edit made
// while it runs isn't missed.
func (d *dev) watchers() {
	d.goFiles = newWatcher(".", isAPISource)
	d.uiDeps = newWatcher("ui", func(path string, isDir bool) bool {
		if isDir {
			return path == "ui"
		}
		return path == filepath.Join("ui", "package.json") || path == filepath.Join("ui", "pnpm-lock.yaml")
	})
}

func (d *dev) watch(ctx context.Context) {
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if changed, at := d.goFiles.settled(ctx); len(changed) > 0 {
			fmt.Fprintf(d.log, "changed: %s\n", summarize(changed))
			d.rebuildAPI(ctx, at)
		}
		if changed, _ := d.uiDeps.settled(ctx); len(changed) > 0 {
			fmt.Fprintf(d.log, "changed: %s\n", summarize(changed))
			installed, err := d.installUI(ctx)
			if err != nil {
				fmt.Fprintln(d.log, err)
				continue
			}
			if installed {
				d.stopUI()
				d.startUI(ctx)
			}
		}
	}
}

func (d *dev) startProc(cmd *exec.Cmd, name string, keep func(string) bool) (*proc, error) {
	p, err := startProc(cmd, d.out.prefix(name, keep))
	if err != nil {
		return nil, err
	}
	d.children.add(p.cmd.Process.Pid)
	go func() {
		<-p.done
		d.children.remove(p.cmd.Process.Pid)
	}()
	return p, nil
}

func summarize(files []string) string {
	if len(files) <= 3 {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(files[:3], ", "), len(files)-3)
}

func since(t time.Time) time.Duration {
	return time.Since(t).Round(10 * time.Millisecond)
}

// waitHTTP polls url until it answers, the process exits (done), ctx is
// done or timeout passes. It reports whether url answered.
func waitHTTP(ctx context.Context, url string, done <-chan struct{}, timeout time.Duration) bool {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-done:
			return false
		case <-time.After(25 * time.Millisecond):
		}
	}
	return false
}
