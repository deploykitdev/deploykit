//go:build unix

package linux

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.MetricRecorder = (*MetricRecorder)(nil)

type MetricRecorder struct {
	path string

	Proc     string
	Networks string
	Disk     string

	Logger *slog.Logger

	Now func() time.Time

	done chan struct{}
	wg   sync.WaitGroup

	mu     sync.Mutex
	live   []*deploykit.ServerMetrics
	minute []*deploykit.ServerMetrics

	file     *os.File
	slot     [metricSlotSize]byte
	previous *counters
	failing  map[string]bool

	text     bytes.Buffer
	physical map[string]bool
}

func NewMetricRecorder(path string) *MetricRecorder {
	return &MetricRecorder{
		path:     path,
		Proc:     "/proc",
		Networks: "/sys/class/net",
		Disk:     "/",
		Logger:   slog.New(slog.DiscardHandler),
		Now:      time.Now,
		failing:  map[string]bool{},
		physical: map[string]bool{},
	}
}

func (r *MetricRecorder) Open() error {
	if r.done != nil {
		return errors.New("already opened")
	}
	r.done = make(chan struct{})
	r.mu.Lock()
	r.report("open the metrics file", r.openFileLocked())
	r.resumeMinuteLocked()
	r.mu.Unlock()
	r.wg.Go(r.record)
	return nil
}

func (r *MetricRecorder) Close() error {
	close(r.done)
	r.wg.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.storeMinuteLocked()
	if r.file == nil {
		return nil
	}
	return r.file.Close()
}

func (r *MetricRecorder) record() {
	t := time.NewTicker(deploykit.MetricSampleInterval)
	defer t.Stop()
	for {
		r.sample()
		select {
		case <-r.done:
			return
		case <-t.C:
		}
	}
}

func (r *MetricRecorder) sample() {
	m, err := r.read()
	r.report("read the server's metrics", err)
	if m == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live = append(r.live, m)
	r.live = slices.Delete(r.live, 0, max(0, len(r.live)-deploykit.LiveMetricSamples))
	if len(r.minute) > 0 && !m.Time.Truncate(time.Minute).Equal(r.minute[0].Time.Truncate(time.Minute)) {
		r.storeMinuteLocked()
		r.minute = nil
		clear(r.physical)
	}
	r.minute = append(r.minute, m)
}

func (r *MetricRecorder) LiveMetrics(after time.Time) []*deploykit.ServerMetrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	last := slices.IndexFunc(r.live, func(m *deploykit.ServerMetrics) bool { return m.Time.Equal(after) })
	return slices.Clone(r.live[last+1:])
}

func (r *MetricRecorder) FinishedMetricMinutes(after, until time.Time, limit int) []*deploykit.ServerMetrics {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	unfinished := r.Now()
	if len(r.minute) > 0 {
		unfinished = r.minute[0].Time
	}
	if oldest := until.Add(-deploykit.MetricMinutesKept); after.Before(oldest) {
		after = oldest
	}
	var minutes []*deploykit.ServerMetrics
	for at := after.Truncate(time.Minute).Add(time.Minute); !at.After(until) && len(minutes) < limit; at = at.Add(time.Minute) {
		if s, ok := r.readSlotLocked(at); ok && !at.Equal(unfinished.Truncate(time.Minute)) {
			minutes = append(minutes, s.metrics())
		}
	}
	return minutes
}

const (
	metricSlots    = int64(deploykit.MetricMinutesKept / time.Minute)
	metricSlotSize = 128
)

type metricSlot struct {
	Time    int64
	Samples int64
	Cores   int64

	CPU, CPUPeak float64

	MemoryUsed, MemoryPeak, MemoryTotal int64
	DiskUsed, DiskTotal                 int64
	NetworkIn, NetworkInPeak            int64
	NetworkOut, NetworkOutPeak          int64
}

func slotOffset(minute int64) int64 { return minute / 60 % metricSlots * metricSlotSize }

func (s metricSlot) metrics() *deploykit.ServerMetrics {
	return &deploykit.ServerMetrics{
		Time:                    time.Unix(s.Time, 0).UTC(),
		Samples:                 int(s.Samples),
		Cores:                   int(s.Cores),
		CPU:                     s.CPU,
		CPUPeak:                 s.CPUPeak,
		MemoryUsed:              s.MemoryUsed,
		MemoryPeak:              s.MemoryPeak,
		MemoryTotal:             s.MemoryTotal,
		DiskUsed:                s.DiskUsed,
		DiskTotal:               s.DiskTotal,
		NetworkInPerSecond:      s.NetworkIn,
		NetworkInPerSecondPeak:  s.NetworkInPeak,
		NetworkOutPerSecond:     s.NetworkOut,
		NetworkOutPerSecondPeak: s.NetworkOutPeak,
	}
}

func newMetricSlot(m *deploykit.ServerMetrics) metricSlot {
	return metricSlot{
		Time:           m.Time.Unix(),
		Samples:        int64(m.Samples),
		Cores:          int64(m.Cores),
		CPU:            m.CPU,
		CPUPeak:        m.CPUPeak,
		MemoryUsed:     m.MemoryUsed,
		MemoryPeak:     m.MemoryPeak,
		MemoryTotal:    m.MemoryTotal,
		DiskUsed:       m.DiskUsed,
		DiskTotal:      m.DiskTotal,
		NetworkIn:      m.NetworkInPerSecond,
		NetworkInPeak:  m.NetworkInPerSecondPeak,
		NetworkOut:     m.NetworkOutPerSecond,
		NetworkOutPeak: m.NetworkOutPerSecondPeak,
	}
}

func (s metricSlot) bytes() []byte {
	b, _ := binary.Append(make([]byte, 0, metricSlotSize), binary.LittleEndian, s)
	return binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b))
}

func parseMetricSlot(b []byte) (metricSlot, bool) {
	var s metricSlot
	n, err := binary.Decode(b, binary.LittleEndian, &s)
	return s, err == nil && s.Samples > 0 && binary.LittleEndian.Uint32(b[n:]) == crc32.ChecksumIEEE(b[:n])
}

func (r *MetricRecorder) openFileLocked() error {
	f, err := os.OpenFile(r.path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := f.Truncate(metricSlots * metricSlotSize); err != nil {
		f.Close()
		return err
	}
	r.file = f
	return nil
}

func (r *MetricRecorder) readSlotLocked(minute time.Time) (metricSlot, bool) {
	if _, err := r.file.ReadAt(r.slot[:], slotOffset(minute.Unix())); err != nil {
		return metricSlot{}, false
	}
	s, ok := parseMetricSlot(r.slot[:])
	return s, ok && s.Time == minute.Unix()
}

func (r *MetricRecorder) resumeMinuteLocked() {
	if r.file == nil {
		return
	}
	if s, ok := r.readSlotLocked(r.Now().Truncate(time.Minute)); ok {
		r.minute = append(r.minute, s.metrics())
	}
}

func (r *MetricRecorder) storeMinuteLocked() {
	if len(r.minute) == 0 {
		return
	}
	r.report("write the metrics file", r.writeLocked(newMetricSlot(deploykit.FoldMetrics(r.minute, time.Minute)[0])))
}

func (r *MetricRecorder) writeLocked(slot metricSlot) error {
	if r.file == nil {
		if err := r.openFileLocked(); err != nil {
			return err
		}
	}
	_, err := r.file.WriteAt(slot.bytes(), slotOffset(slot.Time))
	return errors.Join(err, r.file.Sync())
}

func (r *MetricRecorder) report(what string, err error) {
	if failing := err != nil; failing != r.failing[what] {
		r.failing[what] = failing
		if failing {
			r.Logger.Error("metrics: can't "+what, "err", err)
		} else {
			r.Logger.Info("metrics: can " + what + " again")
		}
	}
}

type counters struct {
	at       time.Time
	cores    int
	busy     int64
	total    int64
	networks map[string]traffic
}

type traffic struct{ in, out int64 }

func (r *MetricRecorder) read() (*deploykit.ServerMetrics, error) {
	now, err := r.readCounters()
	if err != nil {
		return nil, err
	}
	before := r.previous
	r.previous = now
	if before == nil {
		return nil, nil
	}
	elapsed := now.at.Sub(before.at).Seconds()
	if elapsed <= 0 {
		return nil, nil
	}

	m := &deploykit.ServerMetrics{Time: now.at.UTC().Truncate(time.Millisecond), Samples: 1, Cores: now.cores}
	if total := now.total - before.total; total > 0 {
		m.CPU = min(1, max(0, float64(now.busy-before.busy)/float64(total)))
	}
	for name, t := range now.networks {
		if b, ok := before.networks[name]; ok {
			m.NetworkInPerSecond += int64(float64(max(0, t.in-b.in)) / elapsed)
			m.NetworkOutPerSecond += int64(float64(max(0, t.out-b.out)) / elapsed)
		}
	}
	if m.MemoryUsed, m.MemoryTotal, err = r.readMemory(); err != nil {
		return nil, err
	}
	if m.DiskUsed, m.DiskTotal, err = r.readDisk(); err != nil {
		return nil, err
	}
	m.CPUPeak, m.MemoryPeak = m.CPU, m.MemoryUsed
	m.NetworkInPerSecondPeak, m.NetworkOutPerSecondPeak = m.NetworkInPerSecond, m.NetworkOutPerSecond
	return m, nil
}

func (r *MetricRecorder) readProc(name string) ([]byte, error) {
	f, err := os.Open(filepath.Join(r.Proc, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r.text.Reset()
	if _, err := r.text.ReadFrom(f); err != nil {
		return nil, err
	}
	return r.text.Bytes(), nil
}

func (r *MetricRecorder) readCounters() (*counters, error) {
	c := &counters{at: r.Now(), networks: map[string]traffic{}}
	stat, err := r.readProc("stat")
	if err != nil {
		return nil, err
	}
	for line := range bytes.Lines(stat) {
		if !bytes.HasPrefix(line, []byte("cpu")) {
			break
		}
		times, isTotal := bytes.CutPrefix(line, []byte("cpu "))
		if !isTotal {
			c.cores++
			continue
		}
		// user nice system idle iowait irq softirq steal; the guest times
		// after them are already counted in user and nice.
		var t [8]int64
		n, err := parseInts(times, t[:])
		if err != nil || n < 5 {
			return nil, fmt.Errorf("parse %s/stat: %q", r.Proc, line)
		}
		for _, v := range t {
			c.total += v
		}
		c.busy = c.total - t[3] - t[4]
	}

	dev, err := r.readProc("net/dev")
	if err != nil {
		return nil, err
	}
	for line := range bytes.Lines(dev) {
		name, rest, ok := bytes.Cut(line, []byte(":"))
		name = bytes.TrimSpace(name)
		if !ok || !r.isPhysical(name) {
			continue
		}
		var t [9]int64
		if n, err := parseInts(rest, t[:]); err != nil || n < len(t) {
			return nil, fmt.Errorf("parse %s/net/dev: %q", r.Proc, line)
		}
		c.networks[string(name)] = traffic{in: t[0], out: t[8]}
	}
	return c, nil
}

func (r *MetricRecorder) isPhysical(network []byte) bool {
	physical, known := r.physical[string(network)]
	if !known {
		_, err := os.Stat(filepath.Join(r.Networks, string(network), "device"))
		physical = err == nil
		r.physical[string(network)] = physical
	}
	return physical
}

func (r *MetricRecorder) readMemory() (used, total int64, err error) {
	b, err := r.readProc("meminfo")
	if err != nil {
		return 0, 0, err
	}
	total, err1 := meminfo(b, "MemTotal:")
	available, err2 := meminfo(b, "MemAvailable:")
	return max(0, total-available), total, errors.Join(err1, err2)
}

func meminfo(b []byte, name string) (int64, error) {
	for line := range bytes.Lines(b) {
		if value, ok := bytes.CutPrefix(line, []byte(name)); ok {
			kib, isKiB := bytes.CutSuffix(bytes.TrimSpace(value), []byte(" kB"))
			n, err := strconv.ParseInt(string(kib), 10, 64)
			if !isKiB || err != nil {
				break
			}
			return n << 10, nil
		}
	}
	return 0, fmt.Errorf("no %s in meminfo", name)
}

func (r *MetricRecorder) readDisk() (used, total int64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(r.Disk, &st); err != nil {
		return 0, 0, fmt.Errorf("statfs %s: %w", r.Disk, err)
	}
	block := int64(st.Bsize)
	used = int64(st.Blocks-st.Bfree) * block
	return used, used + int64(st.Bavail)*block, nil
}

func parseInts(text []byte, into []int64) (n int, err error) {
	for field := range bytes.FieldsSeq(text) {
		if n == len(into) {
			break
		}
		if into[n], err = strconv.ParseInt(string(field), 10, 64); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
