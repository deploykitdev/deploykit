package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const modulePath = "github.com/deploykitdev/deploykit"

const stateDir = ".deploykit-dev"

func main() {
	err := run(context.Background(), os.Args[1:], os.Stdout)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dev:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	// Closing the terminal sends SIGHUP; the children, in process groups
	// of their own, never see it, so dev must stop them.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	go func() {
		// A second Ctrl-C kills dev at once; the next start reaps what
		// it leaves behind.
		<-ctx.Done()
		stop()
	}()

	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	addr := fs.String("http", "localhost:8080", "`address` to serve the API and dashboard on")
	dataDir := fs.String("data", filepath.Join(stateDir, "data"), "data `directory` for the development server")
	reset := fs.Bool("reset", false, "delete the development server's data first, to start over")
	agentAddr := fs.String("agent-http", ":8081", "`address` to serve agents on, where Multipass VMs reach it; only /agent/ is served there")
	agentHost := fs.String("agent-host", "", "`host` VMs reach this machine at (default: its address on Multipass's network)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if err := chdirToRoot(); err != nil {
		return err
	}
	if _, err := exec.LookPath("pnpm"); err != nil {
		return errors.New("pnpm not found: install it with `corepack enable pnpm` (Node 20+), or see https://pnpm.io/installation")
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	unlock, err := lockCheckout(filepath.Join(stateDir, "lock"))
	if err != nil {
		return err
	}
	defer unlock()

	out := newOutput(stdout)
	d := &dev{
		out:       out,
		log:       out.prefix("dev", nil),
		agentHost: *agentHost,
		agentAddr: *agentAddr,
		dataDir:   *dataDir,
		binDir:    filepath.Join(stateDir, "bin"),
		children:  newChildren(filepath.Join(stateDir, "children")),
	}
	if n := d.children.reap(); n > 0 {
		fmt.Fprintf(d.log, "stopped %d process(es) left by a dev loop that didn't exit cleanly\n", n)
	}
	if *reset {
		if err := os.RemoveAll(*dataDir); err != nil {
			return err
		}
		fmt.Fprintf(d.log, "deleted %s\n", *dataDir)
	}

	// Listen before the slow work, so a busy port fails at once.
	lns, err := listen(*addr)
	if err != nil {
		return err
	}
	url := "http://" + displayAddr(lns[0].Addr().String(), *addr)

	d.proxy = newProxy()
	srv := &http.Server{Handler: d.proxy, ReadHeaderTimeout: 10 * time.Second}
	for _, ln := range lns {
		go srv.Serve(ln)
	}
	defer srv.Close()

	agentLn, err := net.Listen("tcp", *agentAddr)
	if err != nil {
		return listenErr(*agentAddr, err)
	}
	agentSrv := &http.Server{Handler: agentsOnly(d.proxy), ReadHeaderTimeout: 10 * time.Second}
	go agentSrv.Serve(agentLn)
	defer agentSrv.Close()

	if _, err := d.installUI(ctx); err != nil {
		return err
	}
	d.watchers()
	uiReady := d.startUI(ctx)
	d.startTypes(ctx)
	defer d.stopUI()
	defer d.stopTypes()

	d.rebuildAPI(ctx, time.Now())
	defer d.stopAPI()

	select {
	case <-uiReady:
	case <-ctx.Done():
	}
	if ctx.Err() == nil {
		switch state, _, _ := d.proxy.api.get(); state {
		case stateUp:
			fmt.Fprintf(d.log, "ready: %s, agents at %s (Ctrl-C to stop)\n", url, cmp.Or(d.agentURL(), "no address VMs reach"))
		default:
			fmt.Fprintf(d.log, "serving %s, but the API isn't running: fix the error above and save (Ctrl-C to stop)\n", url)
		}
		d.watch(ctx)
	}
	fmt.Fprintln(d.log, "stopping")
	return nil
}

func chdirToRoot() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && bytes.Contains(b, []byte("module "+modulePath+"\n")) {
			return os.Chdir(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return errors.New("not inside the deploykit repository: run it from the repository, as go run ./internal/dev")
		}
		dir = parent
	}
}

// listen listens on addr. For localhost, it listens on both loopback
// addresses, since browsers may resolve localhost to either.
func listen(addr string) ([]net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("-http %q: %v", addr, err)
	}
	if host != "localhost" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, listenErr(addr, err)
		}
		return []net.Listener{ln}, nil
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, listenErr(addr, err)
	}
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	lns := []net.Listener{ln}
	if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", port)); err == nil {
		lns = append(lns, ln6)
	}
	return lns, nil
}

func (d *dev) agentURL() string {
	_, port, err := net.SplitHostPort(d.agentAddr)
	if err != nil {
		return ""
	}
	host := d.agentHost
	if host == "" {
		h, ok := vmHost()
		if !ok {
			return ""
		}
		host = h.String()
	}
	return "http://" + net.JoinHostPort(host, port)
}

var multipassQEMUGatewayOnMacOS = netip.MustParseAddr("192.168.2.1")

func vmHost() (netip.Addr, bool) {
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		bridge := strings.HasPrefix(ifc.Name, "bridge1") || ifc.Name == "mpqemubr0" || ifc.Name == "mpbr0"
		if !bridge || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
				return p.Addr(), true
			}
		}
	}
	if runtime.GOOS == "darwin" {
		return multipassQEMUGatewayOnMacOS, true
	}
	return netip.Addr{}, false
}

func agentsOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/agent/") {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func listenErr(addr string, err error) error {
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("%s is in use: is another dev loop or server running? Pick another address with -http", addr)
	}
	return fmt.Errorf("listen on %s: %w", addr, err)
}

// freeAddr returns a loopback address with a port nothing listens on, for
// a child to listen on right away.
func freeAddr() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("find a free port: %w", err)
	}
	defer ln.Close()
	return ln.Addr().String(), nil
}

func displayAddr(actual, requested string) string {
	host, _, err := net.SplitHostPort(requested)
	if err != nil || host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	_, port, _ := net.SplitHostPort(actual)
	return net.JoinHostPort(host, port)
}
