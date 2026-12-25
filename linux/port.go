//go:build unix

package linux

import (
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/deploykitdev/deploykit"
)

// The kernel's TCP_LISTEN, as /proc/net/tcp prints it:
// https://github.com/torvalds/linux/blob/master/include/net/tcp_states.h
const tcpListen = "0A"

type listener struct {
	addr  netip.AddrPort
	inode string
}

func (m *Machine) openPorts() ([]*deploykit.OpenPort, error) {
	var listeners []listener
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(m.path(name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found, err := parseListeners(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		listeners = append(listeners, found...)
	}
	processes := m.socketProcesses()
	ports := []*deploykit.OpenPort{}
	for _, l := range listeners {
		addr := l.addr.Addr()
		if addr.IsLoopback() {
			continue
		}
		port := &deploykit.OpenPort{Port: int(l.addr.Port()), Process: processes[l.inode]}
		if !addr.IsUnspecified() {
			port.Address = addr.String()
		}
		if !slices.ContainsFunc(ports, func(p *deploykit.OpenPort) bool { return p.Port == port.Port && p.Address == port.Address }) {
			ports = append(ports, port)
		}
	}
	slices.SortFunc(ports, func(a, b *deploykit.OpenPort) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), strings.Compare(a.Address, b.Address))
	})
	return ports, nil
}

func parseListeners(table string) ([]listener, error) {
	var listeners []listener
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) < 10 || f[3] != tcpListen {
			continue
		}
		addr, err := parseSocketAddress(f[1])
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, listener{addr: addr, inode: f[9]})
	}
	return listeners, nil
}

// The kernel prints an address as 32-bit words in the machine's own byte
// order: https://github.com/torvalds/linux/blob/master/net/ipv4/tcp_ipv4.c
func parseSocketAddress(s string) (netip.AddrPort, error) {
	host, port, _ := strings.Cut(s, ":")
	b, err := hex.DecodeString(host)
	if err != nil || len(b)%4 != 0 {
		return netip.AddrPort{}, fmt.Errorf("address %q", s)
	}
	for i := 0; i < len(b); i += 4 {
		binary.NativeEndian.PutUint32(b[i:], binary.BigEndian.Uint32(b[i:]))
	}
	addr, ok := netip.AddrFromSlice(b)
	n, err := strconv.ParseUint(port, 16, 16)
	if !ok || err != nil {
		return netip.AddrPort{}, fmt.Errorf("address %q", s)
	}
	return netip.AddrPortFrom(addr.Unmap(), uint16(n)), nil
}

func (m *Machine) socketProcesses() map[string]string {
	processes := map[string]string{}
	links, _ := filepath.Glob(m.path("/proc/[0-9]*/fd/*"))
	for _, link := range links {
		target, err := os.Readlink(link)
		inode, ok := strings.CutPrefix(strings.TrimSuffix(target, "]"), "socket:[")
		if err != nil || !ok {
			continue
		}
		process := filepath.Dir(filepath.Dir(link))
		if name, err := os.ReadFile(filepath.Join(process, "comm")); err == nil {
			processes[inode] = strings.TrimSpace(string(name))
		}
	}
	return processes
}
