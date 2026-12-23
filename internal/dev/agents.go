package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/deploykitdev/deploykit/agentdist"
)

type agentBuilder struct {
	record string
	now    func() time.Time
	build  func(version string) (sum string, err error)
}

func newAgentBuilder(ctx context.Context, output io.Writer) *agentBuilder {
	return &agentBuilder{
		record: filepath.Join(stateDir, "agent-version"),
		now:    time.Now,
		build:  func(version string) (string, error) { return generateAgents(ctx, output, version) },
	}
}

func (b *agentBuilder) Build() (string, error) {
	var version, sum string
	if have, err := os.ReadFile(b.record); err == nil {
		fmt.Sscan(string(have), &version, &sum)
	}
	if version != "" {
		if got, err := b.build(version); err != nil || got == sum {
			return version, err
		}
	}
	version = risingVersion(b.now())
	sum, err := b.build(version)
	if err != nil {
		return "", err
	}
	return version, os.WriteFile(b.record, []byte(version+" "+sum+"\n"), 0o644)
}

func risingVersion(t time.Time) string {
	t = t.UTC()
	return fmt.Sprintf("0.%s.%d", t.Format("20060102"), t.Hour()*10_000+t.Minute()*100+t.Second())
}

func generateAgents(ctx context.Context, output io.Writer, version string) (sum string, err error) {
	cmd := exec.CommandContext(ctx, "go", "generate", "./agentdist")
	cmd.Env = append(os.Environ(), "DEPLOYKIT_VERSION="+version, "GOFLAGS="+os.Getenv("GOFLAGS")+" -buildvcs=false")
	cmd.Stdout, cmd.Stderr = output, output
	inGroup(cmd)
	if err := cmd.Run(); err != nil {
		return "", err
	}
	h := sha256.New()
	for _, arch := range agentdist.Arches() {
		f, err := os.Open(filepath.Join("agentdist", "dist", agentdist.Name(arch)))
		if err != nil {
			return "", err
		}
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
