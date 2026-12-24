package docker_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/deploykitdev/deploykit/docker"
)

func TestFindHost(t *testing.T) {
	t.Parallel()
	const desktop = "fe9c6bd7a66301f49ca9b6a70b217107cd1284598bfc254700c989b916da791e"
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".docker/config.json"), `{"currentContext":"desktop-linux"}`)
	mustWrite(t, filepath.Join(home, ".docker/contexts/meta", desktop, "meta.json"), `{"Name":"desktop-linux","Endpoints":{"docker":{"Host":"unix:///desktop.sock"}}}`)

	for _, tt := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"CurrentContext", map[string]string{"HOME": home}, "unix:///desktop.sock"},
		{"HostWinsOverContext", map[string]string{"HOME": home, "DOCKER_HOST": "unix:///other.sock"}, "unix:///other.sock"},
		{"ContextNamed", map[string]string{"HOME": home, "DOCKER_CONTEXT": "default"}, docker.DefaultHost},
		{"ConfigElsewhere", map[string]string{"HOME": t.TempDir(), "DOCKER_CONFIG": filepath.Join(home, ".docker")}, "unix:///desktop.sock"},
		{"NothingConfigured", map[string]string{"HOME": t.TempDir()}, docker.DefaultHost},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := docker.FindHost(func(name string) string { return tt.env[name] })
			if err != nil || got != tt.want {
				t.Fatalf("host=%q err=%v, want %q", got, err, tt.want)
			}
		})
	}

	t.Run("ErrContextUnknown", func(t *testing.T) {
		t.Parallel()
		env := map[string]string{"HOME": home, "DOCKER_CONTEXT": "nope"}
		if host, err := docker.FindHost(func(name string) string { return env[name] }); err == nil {
			t.Fatalf("host=%q", host)
		}
	})
}

func mustWrite(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		tb.Fatal(err)
	}
}
