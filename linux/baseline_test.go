//go:build unix

package linux_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/scripttest"
	"github.com/deploykitdev/deploykit/linux"
)

const (
	docker, updates, timeSync = deploykit.BaselineDocker, deploykit.BaselineSecurityUpdates, deploykit.BaselineTimeSync
	on, off                   = deploykit.BaselineOn, deploykit.BaselineOff
)

func TestMachine_CheckBaseline(t *testing.T) {
	const aptOn = `APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
Unattended-Upgrade::Origins-Pattern:: "origin=Debian,codename=${distro_codename}-security";`
	aptReady := []string{"config", aptOn, "command", "unattended-upgrade", "active", "apt-daily.timer", "enabled", "apt-daily.timer", "active", "apt-daily-upgrade.timer", "enabled", "apt-daily-upgrade.timer"}
	without := func(name string) []string {
		var kept []string
		for i := 0; i < len(aptReady); i += 2 {
			if aptReady[i]+" "+aptReady[i+1] != name {
				kept = append(kept, aptReady[i], aptReady[i+1])
			}
		}
		return kept
	}
	for _, tt := range []struct {
		name  string
		item  deploykit.BaselineItem
		want  deploykit.BaselineWant
		setup []string
		found deploykit.BaselineState
	}{
		{"NoDocker", docker, on, nil, deploykit.BaselineWrong},
		{"DockerThatDoesNotAnswer", docker, on, []string{"active", "docker.service", "installed", "docker.service"}, deploykit.BaselineWrong},
		{"DockerStarting", docker, on, []string{"activating", "docker.service"}, deploykit.BaselineWaiting},
		{"DockerCannotBeOff", docker, off, nil, deploykit.BaselineUnsupported},

		{"UpdatesOn", updates, on, aptReady, deploykit.BaselineOK},
		{"UpdatesOnThatShouldBeOff", updates, off, aptReady, deploykit.BaselineWrong},
		{"UpdatesMissing", updates, on, without("command unattended-upgrade"), deploykit.BaselineWrong},
		{"UpdatesMissingAndOff", updates, off, without("command unattended-upgrade"), deploykit.BaselineOK},
		{"DownloadTimerDisabled", updates, on, without("enabled apt-daily.timer"), deploykit.BaselineWrong},
		{"UpgradeTimerStopped", updates, on, without("active apt-daily-upgrade.timer"), deploykit.BaselineWrong},
		{"ListsNeverFetched", updates, on, append(without("config "+aptOn), "config", strings.Replace(aptOn, `Lists "1"`, `Lists "0"`, 1)), deploykit.BaselineWrong},
		{"NoSecurityOrigin", updates, on, append(without("config "+aptOn), "config", strings.Replace(aptOn, "-security", "", 1)), deploykit.BaselineWrong},
		{"PeriodicOff", updates, on, append(without("config "+aptOn), "config", aptOn+"\nAPT::Periodic::Enable \"0\";"), deploykit.BaselineWrong},
		{"UpdatesWithoutApt", updates, on, []string{"without", "apt-get"}, deploykit.BaselineUnsupported},

		{"Chrony", timeSync, on, []string{"active", "chrony.service"}, deploykit.BaselineOK},
		{"NoTimeService", timeSync, on, nil, deploykit.BaselineWrong},
		{"TimeServiceStopped", timeSync, on, []string{"installed", "chronyd.service", "without", "apt-get"}, deploykit.BaselineWrong},
		{"NoTimeServiceWithoutApt", timeSync, on, []string{"without", "apt-get"}, deploykit.BaselineUnsupported},
		{"TimeInAContainer", timeSync, on, []string{"command", "systemd-detect-virt"}, deploykit.BaselineNotNeeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newBaselineServer(t, tt.setup...)
			if found, err := s.m.CheckBaseline(t.Context(), tt.item, tt.want); err != nil || found != tt.found {
				t.Errorf("found %q err=%v, want %q", found, err, tt.found)
			}
		})
	}
}

func TestMachine_CheckBaseline_AnInterruptedInstallStopsSecurityUpdates(t *testing.T) {
	s := newBaselineServer(t)
	s.mustFix(updates, on)
	s.write("var/lib/dpkg/updates/0003", "")
	if found, err := s.m.CheckBaseline(t.Context(), updates, on); err != nil || found != deploykit.BaselineWrong {
		t.Fatalf("found %q err=%v, want %q, since apt refuses to install anything", found, err, deploykit.BaselineWrong)
	}
	s.command("dpkg", "rm "+filepath.Join(s.m.Root, "var/lib/dpkg/updates/0003")+"\n")
	s.mustFix(updates, on)
	s.mustFix(updates, off)
}

func TestMachine_CheckBaseline_DockerThatAnswers(t *testing.T) {
	s := newBaselineServer(t)
	s.answerAsDocker()
	if found, err := s.m.CheckBaseline(t.Context(), docker, on); err != nil || found != deploykit.BaselineOK {
		t.Errorf("found %q err=%v, want any Docker on the socket to do", found, err)
	}
}

func TestMachine_FixBaseline(t *testing.T) {
	t.Run("FinishesAnInterruptedInstallAndStartsDocker", func(t *testing.T) {
		s := newBaselineServer(t, "installed", "docker.service", "masked", "docker.service")
		s.answerAsDocker()
		s.mustFix(docker, on)
		s.mustRun("dpkg --force-confdef --force-confold --configure -a", "systemctl unmask docker.service", "systemctl enable --now docker.service")
		s.mustNotRun("get.docker.com", "restart")
	})

	t.Run("InstallsDocker", func(t *testing.T) {
		s := newBaselineServer(t)
		s.serveInstaller(http.StatusOK, "echo get.docker.com \"$(cat $APT_CONFIG)\" >> $LOG; touch $STATE/installed-docker.service\n")
		s.answerAsDocker()
		s.mustFix(docker, on)
		s.mustRun("dpkg --force-confdef --force-confold --configure -a", "get.docker.com", `Dpkg::Use-Pty "0";`, `Dpkg::Options:: "--force-confold";`, "systemctl enable --now docker.service")
	})

	t.Run("InstallsADockerThatOnlyLeftItsInitScript", func(t *testing.T) {
		s := newBaselineServer(t, "leftover", "docker.service")
		s.serveInstaller(http.StatusOK, "echo get.docker.com >> $LOG; touch $STATE/installed-docker.service\n")
		s.answerAsDocker()
		s.mustFix(docker, on)
		s.mustRun("get.docker.com", "systemctl enable --now docker.service")
	})

	t.Run("ABrokenPackageOfTheOwnersCostsOneTry", func(t *testing.T) {
		s := newBaselineServer(t, "broken", "dpkg")
		for _, item := range []deploykit.BaselineItem{updates, timeSync} {
			s.mustFail(item, on, deploykit.BaselineInstallFailed, "")
			s.mustFix(item, on)
		}
	})

	t.Run("ErrDockerHangs", func(t *testing.T) {
		s := newBaselineServer(t, "installed", "docker.service", "hangs", "docker.service")
		s.m.ServiceStarts = 100 * time.Millisecond
		s.mustFail(docker, on, deploykit.BaselineStartFailed, "")
	})

	t.Run("ErrDockerInstall", func(t *testing.T) {
		s := newBaselineServer(t)
		s.serveInstaller(http.StatusOK, "echo 'E: Unable to locate package docker-ce'; exit 100\n")
		s.mustFail(docker, on, deploykit.BaselineInstallFailed, "Unable to locate package")
	})

	t.Run("ErrInstallerNotFound", func(t *testing.T) {
		s := newBaselineServer(t)
		s.serveInstaller(http.StatusNotFound, "echo ran-the-error-page >> $LOG; touch $STATE/installed-docker.service\n")
		s.answerAsDocker()
		s.mustFail(docker, on, deploykit.BaselineInstallFailed, "")
		s.mustNotRun("ran-the-error-page")
	})

	t.Run("ErrDockerDoesNotStart", func(t *testing.T) {
		s := newBaselineServer(t, "installed", "docker.service")
		s.m.ServiceStarts = 100 * time.Millisecond
		s.mustFail(docker, on, deploykit.BaselineStartFailed, "")
		s.mustNotRun("restart", "stop")
	})

	t.Run("ErrDiskFull", func(t *testing.T) {
		s := newBaselineServer(t, "fails", "E: You don't have enough free space in /var/cache/apt/archives/.")
		s.mustFail(updates, on, deploykit.BaselineNoSpace, "free space")
	})

	t.Run("TurnsUpdatesOnAndOff", func(t *testing.T) {
		s := newBaselineServer(t, "masked", "apt-daily.timer")
		s.mustFix(updates, on)
		s.mustRun("apt-get install unattended-upgrades", "systemctl unmask apt-daily.timer", "systemctl enable --now apt-daily.timer", "systemctl enable --now apt-daily-upgrade.timer")
		s.mustFix(updates, off)
		s.mustNotRun("disable", "stop")
	})

	t.Run("ErrOverruledByAnotherFile", func(t *testing.T) {
		s := newBaselineServer(t, "command", "unattended-upgrade", "config", `APT::Periodic::Unattended-Upgrade "0";`)
		s.mustFail(updates, on, deploykit.BaselineConfigFailed, "")
	})

	t.Run("NeverReplacesATimeService", func(t *testing.T) {
		s := newBaselineServer(t, "installed", "chrony.service")
		s.mustFix(timeSync, on)
		s.mustRun("systemctl enable --now chrony.service")
		s.mustNotRun("apt-get")
	})

	t.Run("InstallsATimeServiceWhereThereIsNone", func(t *testing.T) {
		s := newBaselineServer(t)
		s.mustFix(timeSync, on)
		s.mustRun("apt-get install systemd-timesyncd", "systemctl enable --now systemd-timesyncd.service")
	})

	t.Run("ErrUnknown", func(t *testing.T) {
		s := newBaselineServer(t)
		if err := s.m.FixBaseline(t.Context(), "firewall", on, &bytes.Buffer{}); err == nil {
			t.Error("fixed something it doesn't know")
		}
	})
}

func TestBaselineStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "agent", "baseline.json")
	store := linux.NewBaselineStore(path)
	if record, err := store.LoadBaseline(); record != nil || err != nil {
		t.Fatalf("record=%+v err=%v before anything was saved", record, err)
	}
	want := &deploykit.BaselineRecord{Baseline: deploykit.Baseline{docker: on, "firewall": "later"}, Failures: map[deploykit.BaselineItem]int{docker: 2}}
	if err := store.SaveBaseline(want); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LoadBaseline(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got=%+v err=%v", got, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if record, err := store.LoadBaseline(); err == nil {
		t.Errorf("read %+v from a broken file", record)
	}
}

const pretendSystemctl = `echo "systemctl $*" >> $LOG
cmd=$1; shift; [ "$1" = --now ] && shift
case $cmd in
is-active) ok=3; for u; do
	if [ -e $STATE/active-$u ]; then echo active; ok=0; elif [ -e $STATE/activating-$u ]; then echo activating; else echo inactive; fi; done; exit $ok ;;
is-enabled) [ -e $STATE/masked-$1 ] && echo masked && exit 1; [ -e $STATE/enabled-$1 ] && echo enabled || exit 1 ;;
cat) [ -e $STATE/installed-$1 ] || [ -e $STATE/leftover-$1 ] || exit 1
	[ -e $STATE/installed-$1 ] || echo "# /run/systemd/generator.late/$1" ;;
unmask) rm $STATE/masked-$1 ;;
enable) [ -e $STATE/hangs-$1 ] && exec sleep 86400; touch $STATE/active-$1 $STATE/enabled-$1 ;;
esac
`

const pretendAptGet = `while [ "$1" = -y ] || [ "$1" = -o ]; do [ "$1" = -o ] && shift; shift; done
echo "apt-get $*" >> $LOG
[ -e $STATE/fails ] && cat $STATE/fails && exit 100
[ "$1" = install ] || exit 0
case $2 in
unattended-upgrades) printf '#!/bin/sh\n' > $BIN/unattended-upgrade; chmod 755 $BIN/unattended-upgrade ;;
systemd-timesyncd) touch $STATE/installed-systemd-timesyncd.service ;;
esac
[ ! -e $STATE/broken-dpkg ] || exit 100
`

type baselineServer struct {
	t   *testing.T
	m   *linux.Machine
	bin string
	log string
}

func newBaselineServer(t *testing.T, setup ...string) *baselineServer {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "dk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	s := &baselineServer{t: t, m: linux.NewMachine(), bin: filepath.Join(root, "bin"), log: filepath.Join(root, "log")}
	s.m.Root, s.m.ReadTimeout, s.m.ServiceStarts, s.m.DockerInstallURL = root, noTimeout, noTimeout, ""
	s.m.DockerVersion = func(context.Context) (string, error) { return "", errors.New("no Docker") }
	state := filepath.Join(root, "state")
	for _, dir := range []string{s.bin, state, filepath.Join(root, "etc/apt/apt.conf.d")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	scripttest.SetPath(t, s.bin, "sh", "awk", "cat", "chmod", "rm", "sleep", "touch")
	t.Setenv("BIN", s.bin)
	t.Setenv("STATE", state)
	t.Setenv("LOG", s.log)
	s.write("log", "")
	s.command("systemctl", pretendSystemctl)
	s.command("apt-get", pretendAptGet)
	s.command("dpkg", `echo "dpkg $*" >> $LOG; [ ! -e $STATE/broken-dpkg ]`+"\n")
	s.command("apt-config", `cat $APT_CONFIGS/* | awk '{k = $1; if (k ~ /::$/) k = k NR; v[k] = $0} END {for (k in v) print v[k]}'`+"\n")
	t.Setenv("APT_CONFIGS", filepath.Join(root, "etc/apt/apt.conf.d"))
	for i := 0; i < len(setup); i += 2 {
		switch what, name := setup[i], setup[i+1]; what {
		case "command":
			s.command(name, "")
		case "without":
			if err := os.Remove(filepath.Join(s.bin, name)); err != nil {
				t.Fatal(err)
			}
		case "config":
			s.write("etc/apt/apt.conf.d/zzz-owner", name+"\n")
		case "fails":
			s.write("state/fails", name+"\n")
		default:
			s.write("state/"+what+"-"+name, "")
		}
	}
	return s
}

func (s *baselineServer) command(name, script string) {
	s.t.Helper()
	path := filepath.Join(s.bin, name)
	scripttest.MustWrite(s.t, path, "#!/bin/sh\n"+script)
}

func (s *baselineServer) write(name, content string) {
	s.t.Helper()
	mustWriteUnder(s.t, s.m.Root, name, content)
}

func (s *baselineServer) answerAsDocker() {
	s.m.DockerVersion = func(context.Context) (string, error) { return "29.1.0", nil }
}

func (s *baselineServer) serveInstaller(status int, script string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(script))
	}))
	s.t.Cleanup(srv.Close)
	s.m.DockerInstallURL = srv.URL
}

func (s *baselineServer) mustFix(item deploykit.BaselineItem, want deploykit.BaselineWant) {
	s.t.Helper()
	var said bytes.Buffer
	if err := s.m.FixBaseline(s.t.Context(), item, want, &said); err != nil {
		s.t.Fatalf("%v\n%s\n%s", err, &said, s.ran())
	}
	if found, err := s.m.CheckBaseline(s.t.Context(), item, want); err != nil || found != deploykit.BaselineOK {
		s.t.Fatalf("found %q err=%v after the fix", found, err)
	}
}

func (s *baselineServer) mustFail(item deploykit.BaselineItem, want deploykit.BaselineWant, problem deploykit.BaselineProblem, output string) {
	s.t.Helper()
	var said bytes.Buffer
	err := s.m.FixBaseline(s.t.Context(), item, want, &said)
	var failed *deploykit.BaselineFixError
	if !errors.As(err, &failed) || failed.Problem != problem || !strings.Contains(said.String(), output) {
		s.t.Errorf("err=%v output=%q, want %s with %q", err, &said, problem, output)
	}
}

func (s *baselineServer) ran() string {
	s.t.Helper()
	b, err := os.ReadFile(s.log)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(b)
}

func (s *baselineServer) mustRun(want ...string) {
	s.t.Helper()
	left := s.ran()
	for _, w := range want {
		_, rest, found := strings.Cut(left, w)
		if !found {
			s.t.Fatalf("didn't run %q, or not in this order; it ran\n%s", w, s.ran())
		}
		left = rest
	}
}

func (s *baselineServer) mustNotRun(unwanted ...string) {
	s.t.Helper()
	for _, w := range unwanted {
		if strings.Contains(s.ran(), w) {
			s.t.Errorf("ran %q:\n%s", w, s.ran())
		}
	}
}
