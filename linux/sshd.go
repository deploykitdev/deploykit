//go:build unix

package linux

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type account struct {
	name, home  string
	hasPassword bool
}

func (m *Machine) sshLogins(ctx context.Context) ([]*deploykit.SSHLogin, error) {
	accounts, err := m.accountsWithShell()
	if err != nil {
		return nil, err
	}
	// sshd refuses even to check its settings without this directory, which is
	// missing while sshd isn't running: https://bugs.launchpad.net/bugs/2107356
	if err := os.MkdirAll(m.path("/run/sshd"), 0o755); err != nil {
		return nil, err
	}
	logins := []*deploykit.SSHLogin{}
	for _, a := range accounts {
		settings, err := sshdSettings(ctx, a.name)
		if err != nil {
			return nil, err
		}
		login, err := m.sshLogin(a, settings)
		if err != nil {
			return nil, err
		}
		if login.Password || len(login.Keys) > 0 {
			logins = append(logins, login)
		}
	}
	return logins, nil
}

func (m *Machine) sshLogin(a account, settings map[string]string) (*deploykit.SSHLogin, error) {
	login := &deploykit.SSHLogin{User: a.name, Keys: []*deploykit.SSHKey{}}
	rootMay := settings["permitrootlogin"]
	if a.name == "root" && rootMay == "no" {
		return login, nil
	}
	asksPassword := settings["passwordauthentication"] == "yes" || settings["kbdinteractiveauthentication"] == "yes"
	login.Password = a.hasPassword && asksPassword && passwordSuffices(settings["authenticationmethods"]) && (a.name != "root" || rootMay == "yes")
	if settings["pubkeyauthentication"] != "yes" {
		return login, nil
	}
	for _, pattern := range strings.Fields(settings["authorizedkeysfile"]) {
		if pattern == "none" {
			continue
		}
		keys, err := m.authorizedKeys(a.keysFile(pattern))
		if err != nil {
			return nil, err
		}
		login.Keys = append(login.Keys, keys...)
	}
	if command := settings["forcecommand"]; command != "" && command != "none" {
		for _, key := range login.Keys {
			key.OneCommand = true
		}
	}
	return login, nil
}

func passwordSuffices(authenticationMethods string) bool {
	return slices.ContainsFunc(strings.Fields(cmp.Or(authenticationMethods, "any")), func(together string) bool {
		return !strings.Contains(together, "publickey")
	})
}

func (a account) keysFile(pattern string) string {
	path := strings.NewReplacer("%%", "%", "%h", a.home, "%u", a.name).Replace(pattern)
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.home, path)
	}
	return path
}

func (m *Machine) accountsWithShell() ([]account, error) {
	passwd, err := os.ReadFile(m.path("/etc/passwd"))
	if err != nil {
		return nil, err
	}
	shadow, err := os.ReadFile(m.path("/etc/shadow"))
	if err != nil {
		return nil, err
	}
	hasPassword := map[string]bool{}
	for line := range strings.Lines(string(shadow)) {
		if f := strings.Split(line, ":"); len(f) > 1 {
			hasPassword[f[0]] = f[1] != "" && !strings.ContainsAny(f[1][:1], "!*")
		}
	}
	var accounts []account
	for line := range strings.Lines(string(passwd)) {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 7 || slices.Contains([]string{"nologin", "false", "sync"}, filepath.Base(cmp.Or(f[6], "/bin/sh"))) {
			continue
		}
		accounts = append(accounts, account{name: f[0], home: f[5], hasPassword: hasPassword[f[0]]})
	}
	return accounts, nil
}

func sshdSettings(ctx context.Context, user string) (map[string]string, error) {
	out, err := output(ctx, "sshd", "-T", "-C", "user="+user+",host="+user+",addr=192.0.2.1,laddr=192.0.2.2,lport=22")
	if err != nil {
		return nil, err
	}
	settings := map[string]string{}
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		settings[key] = value
	}
	return settings, nil
}

func (m *Machine) authorizedKeys(path string) ([]*deploykit.SSHKey, error) {
	content, err := os.ReadFile(m.path(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var keys []*deploykit.SSHKey
	for line := range bytes.Lines(content) {
		key, comment, options, _, err := ssh.ParseAuthorizedKey(line)
		if err != nil {
			continue
		}
		keys = append(keys, &deploykit.SSHKey{
			Type:        key.Type(),
			Fingerprint: ssh.FingerprintSHA256(key),
			Comment:     comment,
			OneCommand:  slices.ContainsFunc(options, forcesCommand),
		})
	}
	return keys, nil
}

func forcesCommand(option string) bool {
	name, _, _ := strings.Cut(option, "=")
	return strings.EqualFold(name, "command")
}
