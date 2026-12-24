package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/http"
)

type config struct {
	Current  string           `json:"current"`
	Contexts map[string]login `json:"contexts"`
}

type login struct {
	URL   string `json:"url"`
	Token string `json:"token"`

	OwnsToken    bool `json:"ownsToken"`
	InsecureHTTP bool `json:"insecureHttp,omitempty"`

	OrganizationID deploykit.OrganizationID `json:"organizationId,omitzero"`
}

func (l login) client() *http.Client {
	c := http.NewClient(l.URL, l.Token)
	c.AllowPublicHTTP = l.InsecureHTTP
	return c
}

func (c *config) names() []string {
	return slices.Sorted(maps.Keys(c.Contexts))
}

func (c *config) namesAt(url string) []string {
	return slices.DeleteFunc(c.names(), func(name string) bool { return c.Contexts[name].URL != url })
}

const configFile = "deployctl/config.json"

func configPath(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, configFile), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("deployctl keeps your login in your home directory, but HOME isn't set")
	}
	return filepath.Join(home, ".config", configFile), nil
}

func readConfig(getenv func(string) string) (*config, error) {
	path, err := configPath(getenv)
	if err != nil {
		return nil, err
	}
	c := &config{}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, &adviceError{problem: fmt.Sprintf("other users of this computer can open %s, which holds your tokens", path), command: fmt.Sprintf("chmod 600 %q", path)}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return c, nil
}

func updateConfig(getenv func(string) string, update func(*config) error) error {
	c, err := readConfig(getenv)
	if err != nil {
		return err
	}
	if c.Contexts == nil {
		c.Contexts = map[string]login{}
	}
	if err := update(c); err != nil {
		return err
	}
	path, err := configPath(getenv)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(path, append(b, '\n'))
}

func writePrivateFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*") // made with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

type target struct {
	context   string
	oneOfMany bool
	login
}

func findTarget(getenv func(string) string, contextFlag string) (target, error) {
	fromEnv, ok, err := envLogin(getenv)
	if err != nil {
		return target{}, err
	}
	name := chosenContext(getenv, contextFlag)
	if ok {
		if name != "" {
			return target{}, &adviceError{problem: fmt.Sprintf("DEPLOYCTL_URL and DEPLOYCTL_TOKEN are set, so context %q can't be used too", name), note: "unset them, or leave the context out"}
		}
		return target{login: fromEnv}, nil
	}
	c, err := readConfig(getenv)
	if err != nil {
		return target{}, err
	}
	return savedTarget(c, name)
}

func savedTarget(c *config, name string) (target, error) {
	if len(c.Contexts) == 0 {
		return target{}, &adviceError{problem: "you aren't logged in", command: "deployctl login <url>"}
	}
	if name == "" {
		name = c.Current
	}
	if name == "" {
		return target{}, &adviceError{problem: "no context is in use", command: "deployctl context use <name>"}
	}
	saved, ok := c.Contexts[name]
	if !ok {
		return target{}, errNoContext(c, name)
	}
	return target{context: name, oneOfMany: len(c.Contexts) > 1, login: saved}, nil
}

func errNoContext(c *config, name string) error {
	return fmt.Errorf("there is no context %q, only %s", name, strings.Join(c.names(), ", "))
}

func chosenContext(getenv func(string) string, contextFlag string) string {
	if contextFlag != "" {
		return contextFlag
	}
	return getenv("DEPLOYCTL_CONTEXT")
}

func envLogin(getenv func(string) string) (l login, ok bool, err error) {
	rawURL, token := getenv("DEPLOYCTL_URL"), getenv("DEPLOYCTL_TOKEN")
	if rawURL == "" && token == "" {
		return login{}, false, nil
	}
	if rawURL == "" || token == "" {
		return login{}, false, &adviceError{problem: "only one of DEPLOYCTL_URL and DEPLOYCTL_TOKEN is set", note: "set both or neither, since a token is only sent to the address it belongs to"}
	}
	u, err := normalizeURL(rawURL)
	if err != nil {
		return login{}, false, fmt.Errorf("DEPLOYCTL_URL: %w", err)
	}
	if !deploykit.IsAccessTokenSecret(token) {
		return login{}, false, errors.New("DEPLOYCTL_TOKEN isn't a deploykit token")
	}
	return login{URL: u, Token: token}, true, nil
}

func refuseEnvLogin(getenv func(string) string) error {
	if getenv("DEPLOYCTL_URL") != "" || getenv("DEPLOYCTL_TOKEN") != "" {
		return &adviceError{problem: "DEPLOYCTL_URL or DEPLOYCTL_TOKEN is set, which takes the place of a saved login", note: "unset both first"}
	}
	return nil
}

func normalizeURL(raw string) (string, error) {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return "", errors.New("write the address like https://deploykit.example.com")
	}
	if u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("give only the address of deploykit, without a path, like https://deploykit.example.com")
	}
	host := strings.ToLower(u.Host)
	if defaultPort := map[string]string{"https": ":443", "http": ":80"}[u.Scheme]; u.Port() == defaultPort[1:] {
		host = strings.TrimSuffix(host, defaultPort)
	}
	return u.Scheme + "://" + host, nil
}

var contextName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

func checkContextName(name string) error {
	if !contextName.MatchString(name) {
		return &adviceError{problem: fmt.Sprintf("%q can't be a context's name", name), note: "use lowercase letters, digits, dots, dashes and underscores"}
	}
	return nil
}
