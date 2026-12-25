//go:build unix

package linux_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/internal/scripttest"
	"github.com/deploykitdev/deploykit/linux"
)

const (
	simulatedUpgrade = `NOTE: This is only a simulation!
51 upgraded, 2 newly installed, 0 to remove and 3 not upgraded.
Inst perl [5.40.1-7ubuntu0.5] (5.40.1-7ubuntu0.7 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [arm64]) []
Inst linux-libc-dev [7.0.0-48.48] (7.0.0-56.56 Ubuntu:26.04/resolute-updates [arm64])
Inst curl [8.18.0-1ubuntu2.7] (8.18.0-1ubuntu2.9 Ubuntu:26.04/resolute-updates [arm64])
Inst linux-image-7.0.0-56-generic (7.0.0-56.56 Ubuntu:26.04/resolute-updates [arm64])
Conf perl (5.40.1-7ubuntu0.7 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [arm64])
`
	policy = `perl:
  Installed: 5.40.1-7ubuntu0.5
  Candidate: 5.40.1-7ubuntu0.7
  Version table:
     5.40.1-7ubuntu0.7 500
        500 http://archive.ubuntu.com/ubuntu resolute-updates/main arm64 Packages
        500 http://security.ubuntu.com/ubuntu resolute-security/main arm64 Packages
 *** 5.40.1-7ubuntu0.5 100
        100 /var/lib/dpkg/status
linux-libc-dev:
  Installed: 7.0.0-48.48
  Candidate: 7.0.0-56.56
  Version table:
     7.0.0-56.56 500
        500 http://archive.ubuntu.com/ubuntu resolute-updates/main arm64 Packages
 *** 7.0.0-48.48 500
        500 http://security.ubuntu.com/ubuntu resolute-security/main arm64 Packages
        100 /var/lib/dpkg/status
     7.0.0-14.14 500
        500 http://security.ubuntu.com/ubuntu resolute-security/main arm64 Packages
curl:
  Installed: 8.18.0-1ubuntu2.7
  Candidate: 8.18.0-1ubuntu2.9
  Version table:
     8.18.0-1ubuntu2.9 500
        500 http://archive.ubuntu.com/ubuntu resolute-updates/main arm64 Packages
     8.18.0-1ubuntu2.8 500
        500 http://security.ubuntu.com/ubuntu resolute-security/main arm64 Packages
 *** 8.18.0-1ubuntu2.7 100
        100 /var/lib/dpkg/status
linux-image-7.0.0-56-generic:
  Installed: (none)
  Candidate: 7.0.0-56.56
  Version table:
     7.0.0-56.56 500
        500 http://archive.ubuntu.com/ubuntu resolute-updates/main arm64 Packages
`
	aptConfig = `APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
Unattended-Upgrade::Allowed-Origins:: "${distro_id}:${distro_codename}-security";
`
	sshdConfig = "port 22\npermitrootlogin prohibit-password\npubkeyauthentication yes\npasswordauthentication yes\nkbdinteractiveauthentication no\nauthorizedkeysfile .ssh/authorized_keys /etc/ssh/keys/%u\n"
)

type upkeepServer struct {
	t    *testing.T
	root string
	m    *linux.Machine
	log  bytes.Buffer
}

func newUpkeepServer(t *testing.T, changed map[string]string) *upkeepServer {
	t.Helper()
	scripts := map[string]string{
		"apt-get":            heredoc(simulatedUpgrade),
		"apt-cache":          heredoc(policy),
		"apt-config":         heredoc(aptConfig),
		"unattended-upgrade": "",
		"sshd":               heredoc(sshdConfig),
		"systemctl":          "",
	}
	for name, script := range changed {
		scripts[name] = script
	}
	bin := t.TempDir()
	for name, script := range scripts {
		scripttest.MustWrite(t, filepath.Join(bin, name), "#!/bin/sh\n"+script)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	s := &upkeepServer{t: t, root: t.TempDir(), m: linux.NewMachine()}
	s.m.Root = s.root
	s.m.Logger = slog.New(slog.NewTextHandler(&s.log, nil))
	s.write("etc/passwd", "root:x:0:0:root:/root:/bin/bash\nsync:x:4:65534:sync:/bin:/bin/sync\nwww-data:x:33:33::/var/www:/usr/sbin/nologin\njo:x:1000:1000:Jo:/home/jo:/bin/bash\nana:x:1001:1001::/home/ana:/bin/zsh\n")
	s.write("etc/shadow", "root:$y$hash:1::::::\nsync:*:1::::::\nwww-data:*:1::::::\njo:$y$hash:1::::::\nana:!$y$hash:1::::::\n")
	s.write("proc/net/tcp", "  sl  local_address rem_address\n")
	return s
}

func heredoc(s string) string { return "cat <<'END'\n" + s + "END\n" }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustWriteUnder(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (s *upkeepServer) write(name, content string) {
	s.t.Helper()
	mustWriteUnder(s.t, s.root, name, content)
}

func (s *upkeepServer) setTime(name string, at time.Time) {
	s.t.Helper()
	if err := os.Chtimes(filepath.Join(s.root, name), at, at); err != nil {
		s.t.Fatal(err)
	}
}

func newKey(t *testing.T) (line, fingerprint string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key, err := gossh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(gossh.MarshalAuthorizedKey(key))), gossh.FingerprintSHA256(key)
}

func (s *upkeepServer) read() *deploykit.Upkeep {
	s.t.Helper()
	return s.m.Upkeep(context.Background())
}

func TestMachine_Upkeep_Updates(t *testing.T) {
	t.Run("SecurityEvenWhenANewerOrdinaryUpdateHidesIt", func(t *testing.T) {
		s := newUpkeepServer(t, nil)
		got := s.read().Updates
		want := []*deploykit.PackageUpgrade{
			{Name: "perl", Installed: "5.40.1-7ubuntu0.5", Available: "5.40.1-7ubuntu0.7", Security: true},
			{Name: "linux-libc-dev", Installed: "7.0.0-48.48", Available: "7.0.0-56.56"},
			{Name: "curl", Installed: "8.18.0-1ubuntu2.7", Available: "8.18.0-1ubuntu2.9", Security: true},
			{Name: "linux-image-7.0.0-56-generic", Available: "7.0.0-56.56"},
		}
		if got == nil || !reflect.DeepEqual(got.Packages, want) {
			t.Fatalf("got %+v; log: %s", got, s.log.String())
		}
	})

	t.Run("CheckedAt", func(t *testing.T) {
		s := newUpkeepServer(t, nil)
		s.write("var/lib/apt/lists/lock", "")
		if at := s.read().Updates.CheckedAt; !at.IsZero() {
			t.Fatalf("checked at %s, want never: there are no lists", at)
		}

		s.write("var/lib/apt/lists/deb.debian.org_InRelease", "")
		s.write("var/lib/apt/lists/partial/left-by-a-failed-update", "")
		arrived := time.Date(2026, 12, 20, 8, 18, 39, 0, time.UTC)
		s.setTime("var/lib/apt/lists", arrived)
		if got := s.read().Updates.CheckedAt; !got.Equal(arrived) {
			t.Fatalf("checked at %s, want %s, when the lists last changed", got, arrived)
		}

		s.write("var/lib/apt/periodic/update-success-stamp", "")
		succeeded := arrived.Add(48 * time.Hour)
		s.setTime("var/lib/apt/periodic/update-success-stamp", succeeded)
		if got := s.read().Updates.CheckedAt; !got.Equal(succeeded) {
			t.Fatalf("checked at %s, want %s, the last success", got, succeeded)
		}
	})

	t.Run("SecurityAutomatic", func(t *testing.T) {
		for name, tt := range map[string]struct {
			config string
			want   bool
		}{
			"Ubuntu":           {aptConfig, true},
			"Debian":           {"APT::Periodic::Unattended-Upgrade \"1\";\nUnattended-Upgrade::Origins-Pattern:: \"origin=Debian,codename=${distro_codename}-security,label=Debian-Security\";\n", true},
			"TurnedOff":        {strings.Replace(aptConfig, `Unattended-Upgrade "1"`, `Unattended-Upgrade "0"`, 1), false},
			"NotSet":           {"", false},
			"PeriodicOff":      {aptConfig + "APT::Periodic::Enable \"0\";\n", false},
			"PeriodicOn":       {aptConfig + "APT::Periodic::Enable \"1\";\n", true},
			"NoSecurityOrigin": {strings.Replace(aptConfig, "-security", "-updates", 1), false},
		} {
			t.Run(name, func(t *testing.T) {
				s := newUpkeepServer(t, map[string]string{"apt-config": heredoc(tt.config)})
				if got := s.read().Updates.SecurityAutomatic; got != tt.want {
					t.Fatalf("got %t, want %t", got, tt.want)
				}
			})
		}
	})

	t.Run("SecurityNotAutomaticWithItsTimerOff", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"systemctl": "echo disabled; exit 1"})
		if s.read().Updates.SecurityAutomatic {
			t.Fatal("nothing starts the upgrade, yet it is said to run by itself")
		}
	})

	t.Run("NoneIsAnEmptyList", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"apt-get": heredoc("0 upgraded, 0 newly installed.\n")})
		if got := s.read().Updates; got == nil || got.Packages == nil || len(got.Packages) != 0 {
			t.Fatalf("got %+v, want an empty list", got)
		}
	})

	t.Run("UnknownWhenAptFails", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"apt-get": "echo 'E: dpkg was interrupted' >&2; exit 100"})
		u := s.read()
		if u.Updates != nil {
			t.Fatalf("got %+v, want nil: an empty list would say it is up to date", u.Updates)
		}
		if u.SSHLogins == nil || u.Ports == nil {
			t.Errorf("got %+v, want the rest of the report", u)
		}
		if !strings.Contains(s.log.String(), "dpkg was interrupted") {
			t.Errorf("log %q, want apt's reason", s.log.String())
		}
	})
}

func TestMachine_Upkeep_RebootNeeded(t *testing.T) {
	s := newUpkeepServer(t, nil)
	if u := s.read(); u.RebootNeeded || u.RebootPackages == nil {
		t.Fatalf("got %+v, want no reboot needed", u)
	}
	s.write("run/reboot-required", "*** System restart required ***\n")
	if u := s.read(); !u.RebootNeeded || len(u.RebootPackages) != 0 {
		t.Fatalf("got %+v, want a reboot needed by no known package", u)
	}
	s.write("run/reboot-required.pkgs", "linux-image-7.0.0-56-generic\nlibc6\nlinux-image-7.0.0-56-generic\n")
	if u := s.read(); !slices.Equal(u.RebootPackages, []string{"libc6", "linux-image-7.0.0-56-generic"}) {
		t.Fatalf("packages %q, want each once", u.RebootPackages)
	}
}

func TestMachine_Upkeep_SSHLogins(t *testing.T) {
	laptop, laptopPrint := newKey(t)
	image, imagePrint := newKey(t)
	ana, anaPrint := newKey(t)
	withKeys := func(s *upkeepServer) {
		s.write("root/.ssh/authorized_keys", laptop+" José's MacBook (work)\n\n# old\nssh-dss AAAAB3NzaC1kc3M= retired\nssh-ed25519 cut-off-by-a-wrapped-pa\nno-pty,command=\"echo 'Please login as the user \\\"ubuntu\\\".'\" "+image+"\n")
		s.write("home/ana/.ssh/authorized_keys", "# none yet\n\n")
		s.write("etc/ssh/keys/ana", ana+" ana\n")
	}

	t.Run("OK", func(t *testing.T) {
		s := newUpkeepServer(t, nil)
		withKeys(s)
		want := []*deploykit.SSHLogin{
			{User: "root", Keys: []*deploykit.SSHKey{{Type: "ssh-ed25519", Fingerprint: laptopPrint, Comment: "José's MacBook (work)"}, {Type: "ssh-ed25519", Fingerprint: imagePrint, OneCommand: true}}},
			{User: "jo", Password: true, Keys: []*deploykit.SSHKey{}},
			{User: "ana", Keys: []*deploykit.SSHKey{{Type: "ssh-ed25519", Fingerprint: anaPrint, Comment: "ana"}}},
		}
		if got := s.read().SSHLogins; !reflect.DeepEqual(got, want) {
			t.Fatalf("got %s; log: %s", mustJSON(t, got), s.log.String())
		}
	})

	for name, tt := range map[string]struct {
		change [2]string
		want   []string
	}{
		"RootPasswordOnlyWhenAllowed": {[2]string{"permitrootlogin prohibit-password", "permitrootlogin yes"}, []string{"root password", "jo password", "ana"}},
		"RootLoginOff":                {[2]string{"permitrootlogin prohibit-password", "permitrootlogin no"}, []string{"jo password", "ana"}},
		"PasswordsOff":                {[2]string{"passwordauthentication yes", "passwordauthentication no"}, []string{"root", "ana"}},
		"PasswordsNeverEnough":        {[2]string{"permitrootlogin", "authenticationmethods publickey,password publickey\npermitrootlogin"}, []string{"root", "ana"}},
		"PasswordEnoughBesideKeys":    {[2]string{"permitrootlogin", "authenticationmethods publickey password\npermitrootlogin"}, []string{"root", "jo password", "ana"}},
		"KeysOff":                     {[2]string{"pubkeyauthentication yes", "pubkeyauthentication no"}, []string{"jo password"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newUpkeepServer(t, map[string]string{"sshd": heredoc(strings.Replace(sshdConfig, tt.change[0], tt.change[1], 1))})
			withKeys(s)
			got := []string{}
			for _, login := range s.read().SSHLogins {
				said := login.User
				if login.Password {
					said += " password"
				}
				got = append(got, said)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %q, want %q; log: %s", got, tt.want, s.log.String())
			}
		})
	}

	t.Run("SFTPOnly", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"sshd": heredoc(sshdConfig + "forcecommand internal-sftp\n")})
		withKeys(s)
		for _, login := range s.read().SSHLogins {
			for _, key := range login.Keys {
				if !key.OneCommand {
					t.Errorf("%s's key %s opens a shell, though sshd runs one command for everyone", login.User, key.Fingerprint)
				}
			}
		}
	})

	t.Run("ReadBeforeAnyoneConnected", func(t *testing.T) {
		s := newUpkeepServer(t, nil)
		scripttest.MustWrite(t, filepath.Join(filepath.SplitList(os.Getenv("PATH"))[0], "sshd"),
			"#!/bin/sh\n[ -d '"+s.root+"/run/sshd' ] || { echo 'Missing privilege separation directory: /run/sshd' >&2; exit 255; }\n"+heredoc(sshdConfig))
		if s.read().SSHLogins == nil {
			t.Fatalf("log: %s", s.log.String())
		}
	})

	t.Run("UnknownWhenAKeyFileCannotBeRead", func(t *testing.T) {
		s := newUpkeepServer(t, nil)
		withKeys(s)
		s.write("etc/ssh/keys/jo/is-a-folder", "")
		if got := s.read().SSHLogins; got != nil {
			t.Fatalf("got %s, want nil: a shorter list would hide who can log in", mustJSON(t, got))
		}
	})
}

func TestMachine_Upkeep_Ports(t *testing.T) {
	s := newUpkeepServer(t, nil)
	s.write("proc/net/tcp", `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 17413 1 ffff00000f185580 100 0 0 10 0
   1: 3600007F:0035 00000000:0000 0A 00000000:00000000 00:00000000 00000000   989        0 10678 1 ffff00000f187200 100 0 0 10 5
   2: FB02A8C0:2710 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 20001 1 ffff00000f187200 100 0 0 10 5
   3: FB02A8C0:0016 0102A8C0:E2D3 01 00000000:00000000 02:000AFC3D 00000000     0        0 37793 3 ffff00000f186880 20 5 19 10 -1
`)
	s.write("proc/net/tcp6", `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 17415 1 ffff00000f172800 100 0 0 10 0
   1: 00000000000000000000000001000000:0277 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 17416 1 ffff00000f172800 100 0 0 10 0
`)
	for pid, name := range map[string]string{"1": "systemd", "1165": "sshd"} {
		s.write("proc/"+pid+"/comm", name+"\n")
		s.write("proc/"+pid+"/fd/.keep", "")
		if err := os.Symlink("socket:[17413]", filepath.Join(s.root, "proc", pid, "fd/3")); err != nil {
			t.Fatal(err)
		}
	}
	want := []*deploykit.OpenPort{{Port: 22, Process: "sshd"}, {Port: 10000, Address: "192.168.2.251"}}
	if got := s.read().Ports; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %s, want %s: no loopback, no open connection, each port once", mustJSON(t, got), mustJSON(t, want))
	}
}

func TestMachine_InstallUpdates(t *testing.T) {
	const record = `echo "$DEBIAN_FRONTEND $*"; `
	t.Run("InstallsWhatTheReportCounts", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"apt-get": record})
		var out bytes.Buffer
		if err := s.m.InstallUpdates(context.Background(), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 2 || !strings.HasSuffix(lines[0], " update") || !strings.HasSuffix(lines[1], " upgrade --with-new-pkgs") {
			t.Fatalf("ran %q", lines)
		}
		for _, line := range lines {
			if !strings.HasPrefix(line, "noninteractive -y ") || !strings.Contains(line, "--force-confold") {
				t.Errorf("ran %q, which could stop to ask", line)
			}
			if !strings.Contains(line, "APT::Update::Post-Invoke-Success::=touch /var/lib/apt/periodic/update-success-stamp") {
				t.Errorf("ran %q, which leaves no time of success where apt doesn't, as on Debian", line)
			}
		}
	})

	t.Run("OneBrokenRepositoryDoesNotHoldBackTheRest", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"apt-get": record + `case "$*" in *update) exit 100;; esac`})
		var out bytes.Buffer
		if err := s.m.InstallUpdates(context.Background(), &out, io.Discard); err != nil {
			t.Errorf("err=%v, though the updates were installed", err)
		}
		if !strings.Contains(out.String(), "upgrade --with-new-pkgs") {
			t.Errorf("ran %q, want the upgrade too", out.String())
		}
	})

	t.Run("ErrUpgradeFails", func(t *testing.T) {
		s := newUpkeepServer(t, map[string]string{"apt-get": "exit 100"})
		err := s.m.InstallUpdates(context.Background(), io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "apt-get update") || !strings.Contains(err.Error(), "apt-get upgrade") {
			t.Errorf("err=%v, want both failures", err)
		}
	})
}

func TestMachine_Reboot(t *testing.T) {
	const record = `echo "$*" > "$(dirname "$0")/asked"`
	s := newUpkeepServer(t, map[string]string{"systemd-run": record})
	if err := s.m.Reboot(context.Background()); err != nil {
		t.Fatal(err)
	}
	asked, err := os.ReadFile(filepath.Join(filepath.SplitList(os.Getenv("PATH"))[0], "asked"))
	if err != nil || !strings.HasSuffix(string(asked), "-- systemctl reboot\n") {
		t.Fatalf("asked %q, %v", asked, err)
	}
}
