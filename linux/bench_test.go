//go:build unix

package linux

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkMetricRecorder_Sample(b *testing.B) {
	const cores = 16
	dir := b.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	var stat strings.Builder
	stat.WriteString("cpu  2255 34 2290 22625563 6290 127 456 0 0 0\n")
	for i := range cores {
		fmt.Fprintf(&stat, "cpu%d 1132 34 1441 11311718 3675 127 438 0 0 0\n", i)
	}
	stat.WriteString("intr 114930548" + strings.Repeat(" 0", 1000) + "\nctxt 1990473\nbtime 1062191376\nprocesses 2915\n")
	write("proc/stat", stat.String())
	var dev strings.Builder
	dev.WriteString("Inter-|   Receive                                                |  Transmit\n face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n")
	for i := range 30 {
		fmt.Fprintf(&dev, "veth%d: 1296 16 0 0 0 0 0 0 1296 16 0 0 0 0 0 0\n", i)
	}
	dev.WriteString("  eth0: 122222 1666 0 0 0 0 0 0 333333 4444 0 0 0 0 0 0\n")
	write("proc/net/dev", dev.String())
	write("net/eth0/device/x", "")
	var mem strings.Builder
	mem.WriteString("MemTotal:       16314936 kB\nMemFree:          538472 kB\nMemAvailable:   12045340 kB\n")
	for i := range 50 {
		fmt.Fprintf(&mem, "Other%d:          538472 kB\n", i)
	}
	write("proc/meminfo", mem.String())

	r := NewMetricRecorder(filepath.Join(dir, "metrics"))
	r.Proc, r.Networks, r.Disk = filepath.Join(dir, "proc"), filepath.Join(dir, "net"), dir
	if err := r.openFileLocked(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		r.sample()
	}
}
