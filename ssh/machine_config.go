package ssh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/deploykitdev/deploykit"
)

type Paths struct {
	Config string
	Key    string

	AuthorizedKeys     string
	RootAuthorizedKeys string

	SSHCarrier string

	Bridge string
	Bin    string

	SSHHostKeys string

	Metrics  string
	AppSpecs string

	Baseline      string
	BaselineFixes string

	Network string
}

func DefaultPaths() Paths {
	return Paths{
		Config:             "/etc/deploykit-agent/config.json",
		Key:                "/etc/deploykit-agent/agent_key",
		AuthorizedKeys:     authorizedKeysPath,
		RootAuthorizedKeys: "/root/.ssh/authorized_keys",
		SSHCarrier:         sshCarrierPath,
		Bridge:             bridgeSocket,
		Bin:                agentBin,
		SSHHostKeys:        "/etc/ssh/ssh_host_*_key.pub",
		Metrics:            metricsPath,
		AppSpecs:           appSpecsDir,
		Baseline:           baselinePath,
		BaselineFixes:      baselineFixesPath,
		Network:            networkPath,
	}
}

type config struct {
	ServerID string `json:"serverId"`
	URL      string `json:"url,omitempty"`
	Listen   string `json:"listen,omitempty"`

	Token string `json:"token,omitempty"`

	Pins []pin `json:"pins"`

	KeepaliveSeconds      int `json:"keepalive,omitempty"`
	UpgradeConfirmSeconds int `json:"upgradeConfirm,omitempty"`
}

func (c config) keepalive() time.Duration      { return seconds(c.KeepaliveSeconds, 10) }
func (c config) upgradeConfirm() time.Duration { return seconds(c.UpgradeConfirmSeconds, 120) }

func seconds(n, def int) time.Duration {
	if n <= 0 {
		n = def
	}
	return time.Duration(n) * time.Second
}

func loadConfig(path string) (*config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if c.ServerID == "" || len(c.Pins) == 0 {
		return nil, fmt.Errorf("config %s: no server or no pins", path)
	}
	return &c, nil
}

func (a *Agent) saveConfig(ctx context.Context, c *config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return a.write(ctx, a.paths.Config, b, 0o600)
}

func (a *Agent) write(ctx context.Context, path string, b []byte, mode fs.FileMode) error {
	return a.machine.Put(ctx, &deploykit.Upload{Path: path, Mode: mode, Size: int64(len(b)), SHA256: sha256Hex(b), Body: bytes.NewReader(b)})
}

func (a *Agent) Setup(ctx context.Context, joinArg string) error {
	j, err := decodeJoin(joinArg)
	if err != nil {
		return err
	}
	for _, p := range j.Pins {
		if err := p.validate(); err != nil {
			return fmt.Errorf("pin %s: %w", p.ID, err)
		}
	}
	pins := j.Pins
	if old, err := loadConfig(a.paths.Config); err == nil && old.ServerID == j.ServerID {
		pins = withCurrentPin(j.Pins, old.Pins)
	} else if err := errors.Join(removeIfExists(a.paths.Key), removeIfExists(a.paths.Metrics), removeIfExists(a.paths.Baseline), os.RemoveAll(a.paths.AppSpecs)); err != nil {
		return err
	}
	if err := removeIfExists(a.paths.Network); err != nil {
		return err
	}
	cfg := &config{
		ServerID:              j.ServerID,
		URL:                   j.URL,
		Listen:                j.Listen,
		Token:                 j.Token,
		Pins:                  pins,
		KeepaliveSeconds:      j.KeepaliveSeconds,
		UpgradeConfirmSeconds: j.UpgradeConfirmSeconds,
	}
	if _, err := a.loadOrCreateKey(ctx); err != nil {
		return err
	}
	if err := a.writeAuthorizedKeys(ctx, cfg.Pins); err != nil {
		return err
	}
	return a.saveConfig(ctx, cfg)
}

func (p pin) validate() error {
	_, sessionErr := parseKey(p.Session)
	_, tunnelErr := parseKey(p.Tunnel)
	var rootErr error
	if p.Root != "" {
		_, rootErr = parseKey(p.Root)
	}
	return errors.Join(sessionErr, tunnelErr, rootErr)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func withCurrentPin(join, have []pin) []pin {
	if len(have) == 0 || slices.ContainsFunc(join, func(p pin) bool { return p.ID == have[0].ID }) {
		return join
	}
	return append(slices.Clone(join), have[0])
}

func (a *Agent) writeAuthorizedKeys(ctx context.Context, pins []pin) error {
	keys, err := authorizedKeys(a.paths.Bin, pins)
	if err != nil {
		return err
	}
	return a.write(ctx, a.paths.AuthorizedKeys, []byte(keys), 0o644)
}

func (a *Agent) loadOrCreateKey(ctx context.Context) (ssh.Signer, error) {
	b, err := os.ReadFile(a.paths.Key)
	if errors.Is(err, fs.ErrNotExist) {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		block, err := ssh.MarshalPrivateKey(priv, "deploykit-agent")
		if err != nil {
			return nil, err
		}
		b = pem.EncodeToMemory(block)
		if err := a.write(ctx, a.paths.Key, b, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(b)
}

func pinIDs(pins []pin) []string {
	ids := make([]string, len(pins))
	for i, p := range pins {
		ids[i] = p.ID
	}
	return ids
}
