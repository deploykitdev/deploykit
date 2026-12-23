package ssh

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

const rootKeyComment = "deploykit-root-"

func replaceRootKeys(content string, pins []pin) string {
	var keys []string
	var lines strings.Builder
	for _, p := range pins {
		if p.Root != "" {
			keys = append(keys, p.Root)
			lines.WriteString(p.Root + " " + rootKeyComment + p.ID + "\n")
		}
	}
	var b strings.Builder
	replaced := false
	for line := range strings.SplitAfterSeq(content, "\n") {
		key, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || !strings.HasPrefix(comment, rootKeyComment) && !slices.Contains(keys, authorizedKey(key)) {
			b.WriteString(line)
			continue
		}
		if !replaced {
			b.WriteString(lines.String())
			replaced = true
		}
	}
	return b.String()
}

func rootKeyIDs(content string) []string {
	ids := []string{}
	for line := range strings.SplitSeq(content, "\n") {
		_, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if id, ok := strings.CutPrefix(comment, rootKeyComment); err == nil && ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func (a *Agent) syncRootKeys(ctx context.Context, pins []pin) error {
	have, err := os.ReadFile(a.paths.RootAuthorizedKeys)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	want := replaceRootKeys(string(have), pins)
	if want == string(have) {
		return nil
	}
	return a.write(ctx, a.paths.RootAuthorizedKeys, []byte(want), 0o600)
}
