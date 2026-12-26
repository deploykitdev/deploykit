package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestServe_AppKey(t *testing.T) {
	t.Parallel()

	t.Run("Created", func(t *testing.T) {
		t.Parallel()
		_, dataDir := startServer(t)
		path := filepath.Join(dataDir, "key")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("mode=%v, want 0600", got)
		}
		key := mustReadKeyFile(t, path)

		startServerIn(t, dataDir, noEnv)
		if again := mustReadKeyFile(t, path); again.ID() != key.ID() {
			t.Fatal("restart changed the key")
		}
	})

	t.Run("ErrKeyFileMissing", func(t *testing.T) {
		t.Parallel()
		_, dataDir := startServer(t)
		path := filepath.Join(dataDir, "key")
		key := mustReadKeyFile(t, path)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}

		_, err := serveErr(t, dataDir, noEnv)
		if code := deploykit.ErrorCode(err); code != deploykit.ECONFLICT {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
		if msg := deploykit.ErrorMessage(err); !strings.Contains(msg, key.ID()) || !strings.Contains(msg, path) {
			t.Fatalf("message %q doesn't name the key and where it goes", msg)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat key file: %v, want it absent", err)
		}
	})

	t.Run("ErrKeyFileInvalid", func(t *testing.T) {
		t.Parallel()
		dataDir := t.TempDir()
		const garbage = "dkk_notakeybutsecretlooking"
		if err := os.WriteFile(filepath.Join(dataDir, "key"), []byte(garbage+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		log, err := serveErr(t, dataDir, noEnv)
		if err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Fatalf("err=%v, want one naming the line", err)
		}
		if strings.Contains(err.Error()+log, garbage) {
			t.Fatal("the key file's content was printed")
		}
	})

	t.Run("Env", func(t *testing.T) {
		t.Parallel()
		dataDir := t.TempDir()
		key := deploykit.NewKey()
		startServerIn(t, dataDir, envOf("DEPLOYKIT_KEY", key.Encode()))
		if _, err := os.Stat(filepath.Join(dataDir, "key")); !os.IsNotExist(err) {
			t.Fatalf("stat key file: %v, want it absent", err)
		}

		if _, err := serveErr(t, dataDir, noEnv); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
			t.Fatalf("err=%v, want ECONFLICT", err)
		}
	})

	t.Run("ErrPreviousKeysWithoutCurrent", func(t *testing.T) {
		t.Parallel()
		_, dataDir := startServer(t)
		path := filepath.Join(dataDir, "key")
		key := mustReadKeyFile(t, path)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}

		_, err := serveErr(t, dataDir, envOf("DEPLOYKIT_PREVIOUS_KEYS", key.Encode()))
		if err == nil || !strings.Contains(err.Error(), "no current app key") {
			t.Fatalf("err=%v, want one saying there is no current key", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat key file: %v, want it absent", err)
		}
	})

	t.Run("ErrKeyFileFlagMissing", func(t *testing.T) {
		t.Parallel()
		dataDir := t.TempDir()
		path := filepath.Join(t.TempDir(), "key")
		_, err := serveErr(t, dataDir, noEnv, "--key-file", path)
		if err == nil {
			t.Fatal("serve started without its key file")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat key file: %v, want it absent: only the default is made", err)
		}
	})

	t.Run("ErrEnvAndKeyFile", func(t *testing.T) {
		t.Parallel()
		_, err := serveErr(t, t.TempDir(), envOf("DEPLOYKIT_KEY", deploykit.NewKey().Encode()), "--key-file", "key")
		if err == nil || !strings.Contains(err.Error(), "not both") {
			t.Fatalf("err=%v, want one saying not both", err)
		}
	})

	t.Run("ErrEnvInvalid", func(t *testing.T) {
		t.Parallel()
		const garbage = "not-a-key-but-secret"
		for _, name := range []string{"DEPLOYKIT_KEY", "DEPLOYKIT_PREVIOUS_KEYS"} {
			getenv := envOf(name, garbage)
			if name == "DEPLOYKIT_PREVIOUS_KEYS" {
				getenv = envOf("DEPLOYKIT_KEY", deploykit.NewKey().Encode(), name, garbage)
			}
			log, err := serveErr(t, t.TempDir(), getenv)
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err=%v, want one naming %s", err, name)
			}
			if strings.Contains(err.Error()+log, garbage) {
				t.Fatalf("%s's value was printed", name)
			}
		}
	})
}

func serveErr(t *testing.T, dataDir string, getenv func(string) string, flags ...string) (log string, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var buf bytes.Buffer
	args := append([]string{"deploykit", "serve", "--http", "127.0.0.1:0", "--network-observer", ":0", "--data", dataDir}, flags...)
	err = run(ctx, args, getenv, &buf, &buf)
	if err == nil {
		t.Fatal("serve ran until stopped, want it to fail")
	}
	return buf.String(), err
}

func envOf(pairs ...string) func(string) string {
	return func(name string) string {
		for i := 0; i+1 < len(pairs); i += 2 {
			if pairs[i] == name {
				return pairs[i+1]
			}
		}
		return ""
	}
}

func mustReadKeyFile(tb testing.TB, path string) deploykit.Key {
	tb.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			key, err := deploykit.ParseKey(line)
			if err != nil {
				tb.Fatal(err)
			}
			return key
		}
	}
	tb.Fatal("no key in key file")
	return deploykit.Key{}
}
