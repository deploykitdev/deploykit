package ssh

import (
	"fmt"
	"strings"
)

const (
	sshUser            = "deploykit"
	agentBin           = "/usr/local/bin/deploykit-agent"
	authorizedKeysPath = "/etc/deploykit-agent/authorized_keys"
	sshDropInPath      = "/etc/ssh/sshd_config.d/60-deploykit.conf"
	sshCarrierPath     = "/var/lib/deploykit-agent/ssh-carrier"
	bridgeSocket       = "/run/deploykit-agent/bridge.sock"
	bridgeCommand      = agentBin + " connect --stdio"
)

const sshDropIn = `# Managed by deploykit: its key may carry the agent's session and nothing else.
Match User ` + sshUser + `
    AuthorizedKeysFile ` + authorizedKeysPath + `
    AuthenticationMethods publickey
    PubkeyAuthentication yes
    PasswordAuthentication no
    KbdInteractiveAuthentication no
    PermitTTY no
    AllowTcpForwarding no
    AllowStreamLocalForwarding no
    AllowAgentForwarding no
    X11Forwarding no
    PermitTunnel no
    PermitUserRC no
    ForceCommand ` + bridgeCommand + `
`

func authorizedKeys(bin string, pins []pin) (string, error) {
	var b strings.Builder
	for _, p := range pins {
		k, err := parseKey(p.Tunnel)
		if err != nil {
			return "", fmt.Errorf("pin %s tunnel key: %w", p.ID, err)
		}
		fmt.Fprintf(&b, "restrict,command=\"%s connect --stdio\" %s deploykit-%s\n", bin, authorizedKey(k), p.ID)
	}
	return b.String(), nil
}

func authorizedKeyIDs(content string) []string {
	ids := []string{}
	for line := range strings.SplitSeq(content, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if id, ok := strings.CutPrefix(f[len(f)-1], "deploykit-"); ok {
			ids = append(ids, id)
		}
	}
	return ids
}
