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
    icmp type echo-request fib daddr type local limit rate 10/second accept
    drop
  }
  chain from_containers_and_neighbours {
    type filter hook forward priority -10; policy accept;
    oifname "IFACE" jump only_replies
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

var errFirewallUnknown = errors.New("the rules can't be read")

func (t *Tunnel) setFirewall(ctx context.Context) error {
	loaded, listErr := nft(ctx, "", "list", "table", "inet", deploykit.NetworkInterface)
	if listErr == nil && t.firewall != nil && bytes.Equal(loaded, t.firewall) {
		return nil
	}
	if _, err := nft(ctx, firewallTable+"\ndelete "+firewallTable+"\n"+firewallTable+" {"+firewallRules+"}\n", "-f", "-"); err != nil {
		if listErr != nil && !isNoTable(listErr) {
			err = errors.Join(err, errFirewallUnknown)
		}
		return noFirewall(err)
	}
	t.firewall, _ = nft(ctx, "", "list", "table", "inet", deploykit.NetworkInterface)
	return nil
}

func isNoTable(err error) bool {
	return strings.Contains(err.Error(), "Error: No such file or directory")
}

func noFirewall(err error) error {
	return &deploykit.NetworkError{Problem: deploykit.NetworkNoFirewall, Err: err}
}

func deleteFirewall(ctx context.Context) error {
	_, err := nft(ctx, firewallTable+"\ndelete "+firewallTable+"\n", "-f", "-")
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
