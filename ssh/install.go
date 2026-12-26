package ssh

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/deploykitdev/deploykit"
)

//go:embed install.sh
var installTemplate string

var installScript = template.Must(template.New("install.sh").Parse(installTemplate))

func (s *AgentService) CreateServer(ctx context.Context, orgID deploykit.OrganizationID, srv *deploykit.Server) error {
	if len(s.Builds) == 0 {
		return errNoBuilds
	}
	srv.JoinNonce = newNonce()
	if srv.JoinExpiresAt.IsZero() {
		srv.JoinExpiresAt = s.Now().Add(s.JoinTTL)
	}
	srv.AgentKey = ""
	srv.AgentPins = []string{s.keys[0].id}
	srv.SSHHostKey = ""
	if err := s.servers.CreateServer(ctx, orgID, srv); err != nil {
		return err
	}
	s.startDialing(srv.ID)
	return nil
}

func (s *AgentService) ReissueJoin(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	srv, err := s.reissueJoin(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	pins := []string{s.keys[0].id}
	noHostKey := ""
	upd := deploykit.ServerUpdate{AgentPins: &pins, SSHHostKey: &noHostKey}
	if srv.Status == deploykit.ServerReady {
		ready, running := deploykit.ServerReady, deploykit.ServerRunning
		upd.IfStatus, upd.Status = &ready, &running
	}
	srv, err = s.servers.UpdateServer(ctx, orgID, id, upd)
	if deploykit.ErrorCode(err) == deploykit.ECONFLICT && upd.Status != nil {
		upd.IfStatus, upd.Status = nil, nil
		srv, err = s.servers.UpdateServer(ctx, orgID, id, upd)
	}
	if err != nil {
		return nil, err
	}
	s.startDialing(id)
	return srv, nil
}

func (s *AgentService) reissueJoin(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.Server, error) {
	s.attachMu.Lock()
	defer s.attachMu.Unlock()
	srv, err := s.agents.ReissueJoin(ctx, orgID, id, newNonce(), s.Now().Add(s.JoinTTL))
	if err != nil {
		return nil, err
	}
	if sess := s.current(id); sess != nil {
		sess.conn.Close()
	}
	return srv, nil
}

var errNoBuilds = deploykit.Errorf(deploykit.ECONFLICT, "This deploykit can't add servers: it was built without its agent.")

func newNonce() []byte {
	b := make([]byte, 16)
	rand.Read(b)
	return b
}

func (s *AgentService) Install(srv *deploykit.Server, fallbackURL string) (*deploykit.AgentInstall, error) {
	if srv.JoinNonce == nil {
		return nil, deploykit.Errorf(deploykit.ECONFLICT, "The server's agent has joined. Reissue its join to install it again.")
	}
	url := strings.TrimSuffix(cmp.Or(s.URL, fallbackURL), "/")
	kp := s.keyPair(firstPin(srv))
	trusted := kp.pinFor(srv)
	j := join{
		ServerID:              srv.ID.String(),
		URL:                   url,
		Token:                 joinToken(kp, srv.ID, srv.JoinNonce),
		Pins:                  []pin{trusted},
		KeepaliveSeconds:      int(s.Keepalive.Seconds()),
		UpgradeConfirmSeconds: int(s.UpgradeConfirm.Seconds()),
	}
	if srv.ListenPort != 0 {
		j.Listen = ":" + strconv.Itoa(srv.ListenPort)
	}
	in := &deploykit.AgentInstall{Join: j.encode(), RootKey: trusted.Root}
	var sums []string
	for _, arch := range slices.Sorted(maps.Keys(s.Builds)) {
		sum, err := buildSHA256(s.Builds[arch])
		if err != nil {
			return nil, err
		}
		sums = append(sums, arch+"="+sum)
	}
	in.Args = []string{"--join", in.Join, "--version", s.Version, "--sha256", strings.Join(sums, ",")}
	if url != "" {
		in.Args = append(in.Args, "--dist", url+strings.TrimSuffix(distPath, "/"))
	}
	script := s.installScript()
	quoted := make([]string, len(in.Args))
	for i, a := range in.Args {
		quoted[i] = a
		if !strings.HasPrefix(a, "--") {
			quoted[i] = "'" + a + "'"
		}
	}
	args := strings.Join(quoted, " ")
	if url != "" {
		in.OneLiner = fmt.Sprintf("curl -fsSL %s%s | sudo sh -s -- %s", url, installPath, args)
	}
	in.OfflineOneLiner = fmt.Sprintf("echo %s | base64 -d | sudo sh -s -- %s", base64.StdEncoding.EncodeToString([]byte(script)), args)
	in.CloudInit = cloudInit(trusted, in, script)
	return in, nil
}

func (s *AgentService) installScript() string {
	dist := ""
	if s.URL != "" {
		dist = strings.TrimSuffix(s.URL, "/") + strings.TrimSuffix(distPath, "/")
	}
	var b bytes.Buffer
	err := installScript.Execute(&b, map[string]string{
		"Version": s.Version, "DistURL": dist, "ReleaseURL": s.ReleaseURL,
		"Bin": agentBin, "SSHDropIn": sshDropIn, "SSHDropInPath": sshDropInPath, "RootKeyComment": rootKeyComment, "NetworkInterface": deploykit.NetworkInterface,
	})
	if err != nil {
		panic(err)
	}
	return b.String()
}

func cloudInit(trusted pin, in *deploykit.AgentInstall, script string) string {
	var b strings.Builder
	b.WriteString("#cloud-config\n")
	// The ssh carrier's user and files go in before sshd first starts,
	// which cloud-init's network stage precedes: a login made while the
	// installer is still running then meets a missing bridge, not a
	// missing user, which fail2ban would count.
	fmt.Fprintf(&b, "bootcmd:\n  - [sh, -c, %q]\n", "id "+sshUser+" >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /nonexistent --shell /bin/sh "+sshUser)
	b.WriteString("write_files:\n")
	keys, err := authorizedKeys(agentBin, []pin{trusted})
	if err != nil {
		panic(err)
	}
	for _, file := range []struct{ path, mode, content string }{
		{authorizedKeysPath, "0644", keys},
		{sshDropInPath, "0644", sshDropIn},
		{"/run/deploykit/install.sh", "0700", script},
	} {
		fmt.Fprintf(&b, "  - path: %s\n    permissions: '%s'\n    encoding: b64\n    content: %s\n", file.path, file.mode, base64.StdEncoding.EncodeToString([]byte(file.content)))
	}
	quoted := []string{`"sh"`, `"/run/deploykit/install.sh"`}
	for _, a := range in.Args {
		quoted = append(quoted, strconv.Quote(a))
	}
	fmt.Fprintf(&b, "runcmd:\n  - [%s]\n", strings.Join(quoted, ", "))
	return b.String()
}

func fromStart(build *io.SectionReader) *io.SectionReader {
	return io.NewSectionReader(build, 0, build.Size())
}

func buildSHA256(build *io.SectionReader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, fromStart(build)); err != nil {
		return "", fmt.Errorf("read agent build: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
