package wireguard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/deploykitdev/deploykit"
)

var firewallRules = strings.NewReplacer("IFACE", deploykit.NetworkInterface, "RANGE", deploykit.PrivateRange.String()).Replace(`
  chain from_other_servers {
    type filter hook prerouting priority mangle; policy accept;
    iifname "IFACE" jump only_replies_and_pings
  }
  chain only_replies_and_pings {
    ct direction reply ct state established,related accept
    icmp type echo-request limit rate 10/second accept
    drop
  }
  chain from_containers_and_neighbours {
    type filter hook forward priority -10; policy accept;
    ip daddr RANGE jump only_replies
  }
  chain to_this_server {
    type filter hook input priority -10; policy accept;
    iifname != { "lo", "IFACE" } ip daddr RANGE jump only_replies
  }
  chain only_replies {
    ct direction reply ct state established,related accept
    meta l4proto tcp reject with tcp reset
    drop
  }
`)

const firewallTable = "table inet " + deploykit.NetworkInterface

func (t *Tunnel) setFirewall(ctx context.Context) error {
	loaded, err := nft(ctx, "", "list", "table", "inet", deploykit.NetworkInterface)
	if err == nil && t.firewall != nil && bytes.Equal(loaded, t.firewall) {
		return nil
	}
	if _, err := nft(ctx, firewallTable+"\ndelete "+firewallTable+"\n"+firewallTable+" {"+firewallRules+"}\n", "-f", "-"); err != nil {
		return noFirewall(err)
	}
	if t.firewall, err = nft(ctx, "", "list", "table", "inet", deploykit.NetworkInterface); err != nil {
		return noFirewall(err)
	}
	return nil
}

func noFirewall(err error) error {
	return &deploykit.NetworkError{Problem: deploykit.NetworkNoFirewall, Err: err}
}

func deleteFirewall(ctx context.Context) error {
	_, err := nft(ctx, firewallTable+"\ndelete "+firewallTable+"\n", "-f", "-")
	if errors.Is(err, exec.ErrNotFound) {
		return nil
	}
	return err
}

func nft(ctx context.Context, input string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "nft", args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("nft: %w: %s", err, bytes.TrimSpace(out))
	}
	return out, nil
}
