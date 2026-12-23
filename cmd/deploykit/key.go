package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/deploykitdev/deploykit"
)

// loadKeys returns the app keys serve runs with, and records the current
// one as a key of the database.
func loadKeys(ctx context.Context, logger *slog.Logger, getenv func(string) string, keyFile, dataDir string, keys deploykit.KeyService) (deploykit.Keyring, error) {
	var previous []deploykit.Key
	for i, s := range strings.Split(getenv("DEPLOYKIT_PREVIOUS_KEYS"), ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		key, err := deploykit.ParseKey(s)
		if err != nil {
			return deploykit.Keyring{}, fmt.Errorf("DEPLOYKIT_PREVIOUS_KEYS, key %d: %w", i+1, err)
		}
		previous = append(previous, key)
	}

	var ring deploykit.Keyring
	var created string
	path := keyFile
	if path == "" {
		path = filepath.Join(dataDir, "key")
	}
	env := getenv("DEPLOYKIT_KEY")
	switch {
	case env != "" && keyFile != "":
		return ring, errors.New("give the app key with DEPLOYKIT_KEY or --key-file, not both")
	case env != "":
		key, err := deploykit.ParseKey(strings.TrimSpace(env))
		if err != nil {
			return ring, fmt.Errorf("DEPLOYKIT_KEY: %w", err)
		}
		ring.Current = key
	default:
		var err error
		ring, err = readKeyFile(logger, path)
		if errors.Is(err, fs.ErrNotExist) && keyFile == "" {
			if len(previous) > 0 {
				return ring, fmt.Errorf("no current app key: DEPLOYKIT_PREVIOUS_KEYS is set, but %s is missing; restore it, or give the current key with DEPLOYKIT_KEY", path)
			}
			key := deploykit.NewKey()
			if err = createKeyFile(path, key); err == nil {
				ring, created = deploykit.Keyring{Current: key}, path
			}
		}
		if err != nil {
			return ring, err
		}
	}
	ring.Previous = append(ring.Previous, previous...)

	if err := keys.UseKeys(ctx, ring.IDs()); err != nil {
		var refused *deploykit.Error
		if !errors.As(err, &refused) || refused.Code != deploykit.ECONFLICT {
			// A key file made here stays: the next start records it, or
			// refuses it like any other.
			return ring, fmt.Errorf("record app key: %w", err)
		}
		if created != "" {
			// The database needs another key: this one has no use, and
			// left in place it would be where the right one belongs.
			os.Remove(created)
		}
		if env != "" {
			return ring, deploykit.Errorf(deploykit.ECONFLICT, "This database was used with a key that isn't given: {keys}. Give that key with DEPLOYKIT_KEY or DEPLOYKIT_PREVIOUS_KEYS.",
				refused.Params)
		}
		return ring, deploykit.Errorf(deploykit.ECONFLICT, "This database was used with a key that isn't given: {keys}. Restore its key file to {path}, or give that key with DEPLOYKIT_KEY.",
			refused.Params, deploykit.Params{"path": deploykit.Verbatim(path)})
	}

	if created != "" {
		logger.Warn("created app key: back this file up apart from the database, which can't be used without it",
			"path", created, "key", ring.Current)
	}
	logger.Info("app key", "key", ring.Current, "previous", len(ring.Previous))
	return ring, nil
}

// readKeyFile reads a key file: one key a line, the current one first,
// with blank lines and lines starting with # ignored.
func readKeyFile(logger *slog.Logger, path string) (deploykit.Keyring, error) {
	var ring deploykit.Keyring
	data, err := os.ReadFile(path)
	if err != nil {
		return ring, fmt.Errorf("read key file: %w", err)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
		logger.Warn("key file can be read by other users; chmod 600 it", "path", path, "mode", info.Mode().Perm())
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, err := deploykit.ParseKey(line)
		if err != nil {
			return ring, fmt.Errorf("%s, line %d: %w", path, n, err)
		}
		if ring.Current.IsZero() {
			ring.Current = key
		} else {
			ring.Previous = append(ring.Previous, key)
		}
	}
	if ring.Current.IsZero() {
		return ring, fmt.Errorf("%s: no key in it", path)
	}
	return ring, nil
}

const keyFileHeader = `# deploykit's app key. Back this file up apart from the database: the
# database can't be used without it, and its backups don't hold it.
# To change the key, put the new one first and keep the old one below.
`

// createKeyFile writes key to a new file at path, readable only by its
// owner, and never over a file already there. A failed write removes the
// file, so no partial key is left; a crash can leave one, which the next
// start refuses to read.
func createKeyFile(path string, key deploykit.Key) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create key file: %w", err)
	}
	_, err = f.WriteString(keyFileHeader + key.Encode() + "\n")
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return fmt.Errorf("write key file: %w", err)
	}
	return nil
}
