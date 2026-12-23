package hetzner

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/crypto/ssh"
)

type sshKey struct {
	ID int64 `json:"id"`
}

func (c *Cloud) findOrCreateSSHKey(ctx context.Context, authorizedKey string) (int64, error) {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorizedKey))
	if err != nil {
		return 0, fmt.Errorf("hetzner: root key: %w", err)
	}
	fingerprint := ssh.FingerprintLegacyMD5(pub)
	id, err := c.findSSHKey(ctx, fingerprint)
	if err != nil || id != 0 {
		return id, err
	}
	var resp struct {
		SSHKey sshKey `json:"ssh_key"`
	}
	body := map[string]any{
		"name":       "deploykit-" + strings.ReplaceAll(fingerprint, ":", ""),
		"public_key": authorizedKey,
	}
	createErr := c.do(ctx, http.MethodPost, "/ssh_keys", body, &resp)
	if createErr == nil {
		return resp.SSHKey.ID, nil
	}
	if id, err := c.findSSHKey(ctx, fingerprint); err == nil && id != 0 {
		return id, nil
	}
	return 0, createErr
}

func (c *Cloud) findSSHKey(ctx context.Context, fingerprint string) (int64, error) {
	keys, err := list[sshKey](ctx, c, "/ssh_keys", "ssh_keys", url.Values{"fingerprint": {fingerprint}})
	if err != nil || len(keys) == 0 {
		return 0, err
	}
	return keys[0].ID, nil
}
