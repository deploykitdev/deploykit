package enginetest

import (
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

const (
	networksPerTest       = 2
	networksForAllTests   = 16
	networkSlots          = networksForAllTests / networksPerTest
	networkSlotPollPeriod = 50 * time.Millisecond

	firstTestPort = 20000
	testPorts     = 10_000
)

func SkipWithoutDocker(tb testing.TB, err error) {
	tb.Helper()
	switch {
	case err == nil:
	case os.Getenv("CI") != "":
		tb.Fatalf("Docker isn't running, and CI must not skip its tests: %v", err)
	default:
		tb.Skipf("Docker isn't running: %v", err)
	}
}

func HoldNetworkSlot(tb testing.TB) {
	tb.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		tb.Fatal(err)
	}
	sharedByAllProcesses := filepath.Join(cache, "deploykit-test-networks")
	if err := os.MkdirAll(sharedByAllProcesses, 0o700); err != nil {
		tb.Fatal(err)
	}
	for ; ; time.Sleep(networkSlotPollPeriod) {
		for _, slot := range rand.Perm(networkSlots) {
			release, err := tryLock(filepath.Join(sharedByAllProcesses, strconv.Itoa(slot)))
			if err != nil {
				tb.Fatal(err)
			}
			if release != nil {
				tb.Cleanup(release)
				return
			}
		}
	}
}

func tryLock(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

func HoldPort(tb testing.TB) int {
	tb.Helper()
	for _, i := range rand.Perm(testPorts) {
		address := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(firstTestPort+i))
		held, err := net.ListenPacket("udp4", address.String())
		if err != nil {
			continue
		}
		l, err := net.Listen("tcp4", address.String())
		if err != nil {
			held.Close()
			continue
		}
		l.Close()
		tb.Cleanup(func() { held.Close() })
		return int(address.Port())
	}
	tb.Fatal("no free port")
	return 0
}
