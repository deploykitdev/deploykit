package multipass_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/scripttest"
	"github.com/deploykitdev/deploykit/multipass"
)

const (
	serverID = "srv_01m9v8b92xe71atb8rm422yxhq"
	instance = "srv-01m9v8b92xe71atb8rm422yxhq" // as in testdata
)

// fake is a multipass executable that runs a shell script, recording the
// arguments of each run as one line.
type fake struct {
	path string
	log  string
}

// mustFake writes a fake multipass that runs script after recording its
// arguments. In script, $TESTDATA is the absolute path of testdata.
func mustFake(tb testing.TB, script string) *fake {
	tb.Helper()
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		tb.Fatal(err)
	}
	dir := tb.TempDir()
	f := &fake{path: filepath.Join(dir, "multipass"), log: filepath.Join(dir, "args")}
	body := "#!/bin/sh\n" +
		"TESTDATA='" + testdata + "'\n" +
		`echo "$*" >> '` + f.log + "'\n" +
		script + "\n"
	scripttest.MustWrite(tb, f.path, body)
	return f
}

func (f *fake) cloud() deploykit.ServerCloud {
	p := multipass.NewProvider()
	p.Path = f.path
	sc, ok := p.Connect(nil).(deploykit.ServerCloud)
	if !ok {
		panic("multipass: Cloud isn't a ServerCloud")
	}
	return sc
}

func (f *fake) runs(tb testing.TB) []string {
	tb.Helper()
	b, err := os.ReadFile(f.log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		tb.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// cliFail prints msg to stderr as multipass does, terminal codes and all,
// and exits 2.
func cliFail(msg string) string {
	return `printf '` + msg + `\n\033[2K\033[0A\033[0E\033[2K\033[0A\033[0E\n' >&2; exit 2`
}

func mustServerID(tb testing.TB) deploykit.ServerID {
	tb.Helper()
	id, err := deploykit.ParseID[deploykit.Server](serverID)
	if err != nil {
		tb.Fatal(err)
	}
	return id
}

func TestProvider_Info(t *testing.T) {
	t.Parallel()
	info := multipass.NewProvider().Info()
	if got, want := info.Name, "multipass"; got != want {
		t.Fatalf("Name=%q, want %q", got, want)
	}
	if got, want := info.Title, "Multipass"; got != want {
		t.Fatalf("Title=%q, want %q", got, want)
	}
	if len(info.Capabilities) != 1 || !info.Can(deploykit.CapabilityServers) {
		t.Fatalf("Capabilities=%v, want [servers]", info.Capabilities)
	}
	if len(info.Fields) != 0 {
		t.Fatalf("Fields=%v, want none", info.Fields)
	}
	if err := deploykit.ValidateCredentials(info, deploykit.Credentials{}); err != nil {
		t.Fatalf("ValidateCredentials: %v", err)
	}
}

func TestCloud_Verify(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/version.json"`)
		if err := f.cloud().Verify(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Join(f.runs(t), "|"), "version --format json"; got != want {
			t.Fatalf("runs=%q, want %q", got, want)
		}
	})

	t.Run("ErrNotRunning", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/version-no-daemon.json"`)
		err := f.cloud().Verify(context.Background())
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINVALID, err)
		}
		if got, want := deploykit.ErrorMessage(err), "Multipass isn't running on the machine deploykit runs on."; got != want {
			t.Fatalf("message=%q, want %q", got, want)
		}
	})

	t.Run("ErrNotInstalled", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{
			filepath.Join(t.TempDir(), "multipass"),
			"deploykit-test-no-such-multipass",
		} {
			p := multipass.NewProvider()
			p.Path = path
			err := p.Connect(nil).Verify(context.Background())
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("%s: code=%q, want %q (err=%v)", path, code, deploykit.EINVALID, err)
			}
			if got, want := deploykit.ErrorMessage(err), "Multipass isn't installed on the machine deploykit runs on."; got != want {
				t.Fatalf("%s: message=%q, want %q", path, got, want)
			}
		}
	})

	t.Run("ErrInternal", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `echo 'something broke' >&2; exit 1`)
		err := f.cloud().Verify(context.Background())
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINTERNAL, err)
		}
		if !strings.Contains(err.Error(), "something broke") {
			t.Fatalf("err=%q, want multipass's stderr in it", err)
		}
	})
}

func TestCloud_ServerOptions(t *testing.T) {
	t.Parallel()
	f := mustFake(t, `exit 1`)
	opts, err := f.cloud().ServerOptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Regions) != 1 || opts.Regions[0].ID != "local" || opts.Regions[0].Name != host || opts.Regions[0].Country != "" {
		t.Fatalf("Regions=%+v, want one, local, named %q", opts.Regions, host)
	}
	if opts.Currency != "" {
		t.Fatalf("Currency=%q, want none", opts.Currency)
	}
	want := []deploykit.Size{
		{ID: "small", CPUs: 1, MemoryMB: 1024, DiskGB: 10},
		{ID: "medium", CPUs: 2, MemoryMB: 2048, DiskGB: 20},
		{ID: "large", CPUs: 4, MemoryMB: 4096, DiskGB: 40},
	}
	if len(opts.Sizes) != len(want) {
		t.Fatalf("Sizes=%+v, want %d", opts.Sizes, len(want))
	}
	for i, w := range want {
		got := opts.Sizes[i]
		if got.ID != w.ID || got.CPUs != w.CPUs || got.MemoryMB != w.MemoryMB || got.DiskGB != w.DiskGB {
			t.Fatalf("Sizes[%d]=%+v, want %+v", i, got, w)
		}
		if got.Arch != "amd64" && got.Arch != "arm64" {
			t.Fatalf("Sizes[%d].Arch=%q, want amd64 or arm64", i, got.Arch)
		}
		sr, ok := opts.Size(w.ID, "local")
		if !ok || sr.MonthlyPrice != "" {
			t.Fatalf("Size(%q, local)=%+v, %v; want free there", w.ID, sr, ok)
		}
	}
	if runs := f.runs(t); len(runs) != 0 {
		t.Fatalf("runs=%q, want none", runs)
	}
}

func TestCloud_CreateServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `case "$1" in
launch) echo 'Launched: '"$4" ;;
info) cat "$TESTDATA/info-running.json" ;;
*) exit 1 ;;
esac`)
		req := deploykit.ServerRequest{ID: mustServerID(t), Name: "web-1", Region: "local", Size: "medium"}
		cs, err := f.cloud().CreateServer(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := cs.CloudID, instance; got != want {
			t.Fatalf("CloudID=%q, want %q", got, want)
		}
		if !cs.Running {
			t.Fatal("Running=false, want true")
		}
		if got, want := cs.IPv4.String(), "192.168.2.167"; got != want {
			t.Fatalf("IPv4=%s, want %s", got, want)
		}
		wantRuns := []string{
			"launch 26.04 --name " + instance + " --cpus 2 --memory 2G --disk 20G --timeout 600",
			"info " + instance + " --format json",
		}
		if got, want := strings.Join(f.runs(t), "\n"), strings.Join(wantRuns, "\n"); got != want {
			t.Fatalf("runs:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("UserData", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `case "$1" in
launch) cat > "$(dirname "$0")/stdin" ;;
info) cat "$TESTDATA/info-running.json" ;;
*) exit 1 ;;
esac`)
		req := deploykit.ServerRequest{ID: mustServerID(t), Region: "local", Size: "small", UserData: "#cloud-config\nruncmd: []\n"}
		if _, err := f.cloud().CreateServer(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if got, want := f.runs(t)[0], "launch 26.04 --name "+instance+" --cpus 1 --memory 1G --disk 10G --timeout 600 --cloud-init -"; got != want {
			t.Fatalf("run=%q, want %q", got, want)
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(f.path), "stdin"))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b); got != req.UserData {
			t.Fatalf("stdin=%q, want %q", got, req.UserData)
		}
	})

	t.Run("ErrConflict", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`launch failed: instance "`+instance+`" already exists`))
		req := deploykit.ServerRequest{ID: mustServerID(t), Region: "local", Size: "small"}
		_, err := f.cloud().CreateServer(context.Background(), req)
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.ECONFLICT, err)
		}
	})

	t.Run("ErrInvalid", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `exit 1`)
		for _, req := range []deploykit.ServerRequest{
			{ID: mustServerID(t), Region: "fsn1", Size: "small"},
			{ID: mustServerID(t), Region: "local", Size: "huge"},
		} {
			_, err := f.cloud().CreateServer(context.Background(), req)
			if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
				t.Fatalf("%+v: code=%q, want %q (err=%v)", req, code, deploykit.EINVALID, err)
			}
		}
		if runs := f.runs(t); len(runs) != 0 {
			t.Fatalf("runs=%q, want none", runs)
		}
	})

	t.Run("ErrInternal", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`launch failed: Remote "" is unknown or unreachable.`))
		req := deploykit.ServerRequest{ID: mustServerID(t), Region: "local", Size: "small"}
		_, err := f.cloud().CreateServer(context.Background(), req)
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINTERNAL, err)
		}
		if !strings.HasSuffix(err.Error(), `launch failed: Remote "" is unknown or unreachable.`) {
			t.Fatalf("err=%q, want multipass's stderr, trimmed, at its end", err)
		}
	})
}

func TestCloud_FindServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/info-running.json"`)
		cs, err := f.cloud().FindServer(context.Background(), mustServerID(t))
		if err != nil {
			t.Fatal(err)
		}
		if cs.CloudID != instance || !cs.Running || cs.IPv4.String() != "192.168.2.167" || cs.IPv6.IsValid() {
			t.Fatalf("server=%+v, want %s running at 192.168.2.167 without IPv6", cs, instance)
		}
		if got, want := strings.Join(f.runs(t), "|"), "info "+instance+" --format json"; got != want {
			t.Fatalf("runs=%q, want %q", got, want)
		}
	})

	t.Run("Starting", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/info-unknown.json"`)
		cs, err := f.cloud().FindServer(context.Background(), mustServerID(t))
		if err != nil {
			t.Fatal(err)
		}
		if cs.CloudID != instance || cs.Running || cs.IPv4.IsValid() {
			t.Fatalf("server=%+v, want %s not running, without an address", cs, instance)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`info failed: The following errors occurred:\ninstance "`+instance+`" does not exist`))
		_, err := f.cloud().FindServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	t.Run("ErrNotFoundDeleted", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/info-deleted.json"`)
		_, err := f.cloud().FindServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	t.Run("ErrNotFoundZeroID", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `cat "$TESTDATA/info-running.json"`)
		_, err := f.cloud().FindServer(context.Background(), deploykit.ServerID{})
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.ENOTFOUND, err)
		}
		if runs := f.runs(t); len(runs) != 0 {
			t.Fatalf("runs=%q, want none", runs)
		}
	})

	t.Run("ErrInternal", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`info failed: cannot connect to the multipass socket`))
		_, err := f.cloud().FindServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINTERNAL, err)
		}
		if !strings.HasSuffix(err.Error(), "info failed: cannot connect to the multipass socket") {
			t.Fatalf("err=%q, want multipass's stderr, trimmed, at its end", err)
		}
	})

	t.Run("ErrNotInstalled", func(t *testing.T) {
		t.Parallel()
		p := multipass.NewProvider()
		p.Path = filepath.Join(t.TempDir(), "multipass")
		sc, ok := p.Connect(nil).(deploykit.ServerCloud)
		if !ok {
			t.Fatal("Cloud isn't a ServerCloud")
		}
		_, err := sc.FindServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.EINVALID {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINVALID, err)
		}
	})

	t.Run("ErrCanceled", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `exec sleep 30`)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := f.cloud().FindServer(ctx, mustServerID(t))
			done <- err
		}()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v, want context.Canceled", err)
		}
	})
}

func TestCloud_DeleteServer(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, `exit 0`)
		if err := f.cloud().DeleteServer(context.Background(), mustServerID(t)); err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Join(f.runs(t), "|"), "delete --purge "+instance; got != want {
			t.Fatalf("runs=%q, want %q", got, want)
		}
	})

	t.Run("ErrNotFound", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`delete failed: The following errors occurred:\ninstance "`+instance+`" does not exist`))
		err := f.cloud().DeleteServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.ENOTFOUND {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.ENOTFOUND, err)
		}
	})

	t.Run("ErrInternal", func(t *testing.T) {
		t.Parallel()
		f := mustFake(t, cliFail(`delete failed: cannot connect to the multipass socket`))
		err := f.cloud().DeleteServer(context.Background(), mustServerID(t))
		if code := deploykit.ErrorCode(err); code != deploykit.EINTERNAL {
			t.Fatalf("code=%q, want %q (err=%v)", code, deploykit.EINTERNAL, err)
		}
	})
}
