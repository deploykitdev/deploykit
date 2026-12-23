//go:build ignore

package main

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/deploykitdev/deploykit/agentdist"
)

func main() {
	if err := build(cmp.Or(os.Getenv("DEPLOYKIT_VERSION"), "dev"), "dist"); err != nil {
		fmt.Fprintln(os.Stderr, "agentdist:", err)
		os.Exit(1)
	}
}

func build(version, dir string) error {
	versionFile := filepath.Join(dir, "version")
	if err := os.Remove(versionFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := buildArches(version, dir); err != nil {
		return err
	}
	return os.WriteFile(versionFile, []byte(version+"\n"), 0o644)
}

func buildArches(version, dir string) error {
	arches := agentdist.Arches()
	errs := make([]error, len(arches))
	var wg sync.WaitGroup
	for i, arch := range arches {
		wg.Go(func() {
			var out bytes.Buffer
			cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.version="+version,
				"-o", filepath.Join(dir, agentdist.Name(arch)), "../cmd/agentd")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Run(); err != nil {
				errs[i] = fmt.Errorf("build %s: %v\n%s", arch, err, out.Bytes())
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
