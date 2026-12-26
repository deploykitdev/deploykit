package ssh

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	major = 1

	protocol = 1

	connectPath = "/agent/v1/connect"
	installPath = "/agent/v1/install.sh"
	distPath    = "/agent/v1/dist/"

	chanOp     = "op"
	chanEvents = "events"

	reqResult    = "result"
	reqKeepalive = "keepalive@deploykit.dev"

	reqAccepted = "accepted@deploykit.dev"

	tokenPrefix = "dkj_"
)

const (
	opInfo      = "info"
	opExec      = "exec"
	opPut       = "put"
	opJobStart  = "job.start"
	opJobAttach = "job.attach"
	opJobCancel = "job.cancel"
	opJobList   = "job.list"
	opJobDelete = "job.delete"
	opUpgrade   = "upgrade"
	opPins      = "pins"

	opMetrics       = "metrics"
	opMetricMinutes = "metrics.minutes"

	opUpkeep       = "upkeep"
	opUpdatesCheck = "updates.check"
	opReboot       = "reboot"

	opAppsApply = "apps.apply"
	opAppsWatch = "apps.watch"
	opAppsLogs  = "apps.logs"

	opBaselineWatch = "baseline.watch"

	opNetworkWatch = "network.watch"
)

const codeUnknownOp = "unknown_op"

type request struct {
	Protocol int             `json:"protocol"`
	Op       string          `json:"op"`
	Args     json.RawMessage `json:"args,omitempty"`
}

type result struct {
	Value json.RawMessage `json:"value,omitempty"`
	Error *opError        `json:"error,omitempty"`
}

type opError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *opError) Error() string { return "agent: " + e.Code + ": " + e.Message }

type info struct {
	Hostname     string    `json:"hostname"`
	OS           string    `json:"os"`
	Kernel       string    `json:"kernel"`
	Arch         string    `json:"arch"`
	AgentVersion string    `json:"agentVersion"`
	Protocol     int       `json:"protocol"`
	Docker       string    `json:"docker,omitempty"`
	Carriers     []carrier `json:"carriers"`

	SSHHostKeys []string `json:"sshHostKeys"`

	PinKeyIDs        []string `json:"pinKeyIds"`
	AuthorizedKeyIDs []string `json:"authorizedKeyIds"`
	RootKeyIDs       []string `json:"rootKeyIds"`
}

type carrier struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

const (
	problemNoURL         = "no_url"
	problemUnreachable   = "unreachable"
	problemNotConfigured = "not_configured"
	problemListenFailed  = "listen_failed"
	problemNotInstalled  = "not_installed"
	problemSSHDInvalid   = "sshd_invalid"
	problemSSHDUnread    = "sshd_unreadable"
	problemDropInIgnored = "dropin_ignored"
	problemPubkeyOff     = "pubkey_off"
	problemAllowUsers    = "allow_users"
	problemDenyUsers     = "deny_users"
	problemAllowGroups   = "allow_groups"
)

type execArgs struct {
	Argv []string `json:"argv"`
}

type execResult struct {
	ExitCode int `json:"exitCode"`
}

type putArgs struct {
	Path   string `json:"path"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type jobStartArgs struct {
	ID   string   `json:"id"`
	Argv []string `json:"argv"`
}

type jobArgs struct {
	ID string `json:"id"`
}

type jobListResult struct {
	IDs []string `json:"ids"`
}

type jobAttachArgs struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset"`
	Follow bool   `json:"follow"`
}

type jobStatus struct {
	State     string    `json:"state"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	Offset    int64     `json:"offset"`
	Omitted   int64     `json:"omitted,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

type upgradeArgs struct {
	Version string `json:"version"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

type pinsArgs struct {
	Keys []pin `json:"keys"`
}

type pin struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Tunnel  string `json:"tunnel"`
	Root    string `json:"root,omitempty"`
}

type event struct {
	Time     time.Time `json:"time"`
	Carriers []carrier `json:"carriers,omitempty"`
}

type join struct {
	ServerID string `json:"serverId"`

	URL string `json:"url,omitempty"`

	Listen string `json:"listen,omitempty"`

	Token string `json:"token"`

	Pins []pin `json:"pins"`

	KeepaliveSeconds      int `json:"keepalive,omitempty"`
	UpgradeConfirmSeconds int `json:"upgradeConfirm,omitempty"`
}

func (j join) encode() string {
	b, err := json.Marshal(j)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeJoin(s string) (join, error) {
	var j join
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return j, errors.New("join: not base64url")
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return j, errors.New("join: not JSON")
	}
	if j.ServerID == "" || len(j.Pins) == 0 {
		return j, errors.New("join: no server or no pins")
	}
	return j, nil
}

type preamble struct {
	Major    int
	ServerID string
	KeyID    string
}

func (p preamble) String() string {
	return fmt.Sprintf("deploykit-agent/%d %s %s\n", p.Major, p.ServerID, p.KeyID)
}

const maxLine = 128

var errMajor = errors.New("unsupported protocol major")

func readPreamble(r io.Reader) (preamble, error) {
	line, err := readLine(r)
	if err != nil {
		return preamble{}, fmt.Errorf("read preamble: %w", err)
	}
	return parsePreamble(line)
}

func parsePreamble(line string) (preamble, error) {
	f := strings.Fields(line)
	if len(f) != 3 {
		return preamble{}, errors.New("malformed preamble")
	}
	v, ok := strings.CutPrefix(f[0], "deploykit-agent/")
	n, err := strconv.Atoi(v)
	if !ok || err != nil {
		return preamble{}, errors.New("malformed preamble")
	}
	p := preamble{Major: n, ServerID: f[1], KeyID: f[2]}
	if n != major {
		return p, errMajor
	}
	return p, nil
}

func listenHello(serverID string) string { return "deploykit/1 " + serverID + "\n" }

func readListenHello(r io.Reader, serverID string) bool {
	line, err := readLine(r)
	return err == nil && line+"\n" == listenHello(serverID)
}

func readLine(r io.Reader) (string, error) {
	var line []byte
	b := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			return string(line), nil
		}
		if line = append(line, b[0]); len(line) > maxLine {
			return "", errors.New("line too long")
		}
	}
}

func client(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	p, _ := ip.Prefix(64)
	return p.String()
}

type chanConn struct {
	ssh.Channel
	carrier       net.Conn
	local, remote net.Addr
}

func (c *chanConn) Close() error                     { return c.carrier.Close() }
func (c *chanConn) LocalAddr() net.Addr              { return c.local }
func (c *chanConn) RemoteAddr() net.Addr             { return c.remote }
func (c *chanConn) SetDeadline(time.Time) error      { return nil }
func (c *chanConn) SetReadDeadline(time.Time) error  { return nil }
func (c *chanConn) SetWriteDeadline(time.Time) error { return nil }

type addr string

func (a addr) Network() string { return "deploykit" }
func (a addr) String() string  { return string(a) }

func authorizedKey(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

func parseKey(authorized string) (ssh.PublicKey, error) {
	k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorized))
	return k, err
}

func sameKey(a, b ssh.PublicKey) bool {
	return a.Type() == b.Type() && string(a.Marshal()) == string(b.Marshal())
}
