package docker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/moby/moby/api/pkg/authconfig"
)

func TestLogins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	config := `{"auths": {
		"https://index.docker.io/v1/": {"auth": "aHViOnNlY3JldA=="},
		"registry.example.com:5000": {"auth": "b3duOnNlY3JldA=="}
	}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	logins, err := FindLogins(func(name string) string { return map[string]string{"DOCKER_CONFIG": dir}[name] })
	if err != nil {
		t.Fatal(err)
	}
	for image, want := range map[string]string{
		"redis:8":                            "hub",
		"getfider/fider:v1":                  "hub",
		"registry.example.com:5000/shop:1":   "own",
		"ghcr.io/someone/public:1":           "",
		"registry.example.com.evil.test/x:1": "",
	} {
		encoded := logins.forImage(image)
		if want == "" {
			if encoded != "" {
				t.Errorf("%s gets a login", image)
			}
			continue
		}
		if got, err := authconfig.Decode(encoded); err != nil || got.Username != want || got.Password != "secret" {
			t.Errorf("%s: login=%+v err=%v, want %s", image, got, err, want)
		}
	}
	if (*Logins)(nil).forImage("redis:8") != "" {
		t.Error("no logins gave one")
	}
}
