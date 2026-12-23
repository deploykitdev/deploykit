package ssh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

func TestPreamble(t *testing.T) {
	t.Parallel()
	p := preamble{Major: major, ServerID: "srv_01jf8x2m7q4w9t3k6v0r5n8b2c", KeyID: "0123456789abcdef"}
	r := strings.NewReader(p.String() + "SSH-2.0-rest")
	got, err := readPreamble(r)
	if err != nil || got != p {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	if rest, _ := io.ReadAll(r); string(rest) != "SSH-2.0-rest" {
		t.Fatalf("after the preamble the stream holds %q, want the SSH that follows it", rest)
	}
	if _, err := parsePreamble("deploykit-agent/2 srv_x k"); !errors.Is(err, errMajor) {
		t.Fatalf("major 2: %v, want errMajor", err)
	}
	for _, bad := range []string{"", "SSH-2.0-OpenSSH", "deploykit-agent/x a b", "deploykit-agent/1 a"} {
		if _, err := parsePreamble(bad); err == nil || errors.Is(err, errMajor) {
			t.Errorf("%q: %v, want malformed", bad, err)
		}
	}
	if _, err := readPreamble(strings.NewReader(strings.Repeat("a", 200) + "\n")); err == nil {
		t.Error("a 200-byte preamble was read")
	}
}

func TestListenHello(t *testing.T) {
	t.Parallel()
	if !readListenHello(strings.NewReader(listenHello("srv_a")), "srv_a") {
		t.Error("an agent refused its own server's hello")
	}
	if readListenHello(strings.NewReader(listenHello("srv_b")), "srv_a") {
		t.Error("an agent answered another server's hello")
	}
}

func TestClient(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]string{
		"203.0.113.7:4000":            "203.0.113.7",
		"[2001:db8:1:2:3:4:5:6]:4000": "2001:db8:1:2::/64",
		"[2001:db8:1:2:ffff::1]:9":    "2001:db8:1:2::/64",
		"[::ffff:203.0.113.7]:4000":   "203.0.113.7",
		"203.0.113.7":                 "203.0.113.7",
		"@":                           "@",
	} {
		if got := client(addr); got != want {
			t.Errorf("client(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestAuthorizedKeyIDs(t *testing.T) {
	t.Parallel()
	content := "restrict,command=\"/bin/x connect --stdio\" ssh-ed25519 AAAA deploykit-k2\n" +
		"restrict,command=\"/bin/x connect --stdio\" ssh-ed25519 AAAB deploykit-k1\n\n"
	if got := authorizedKeyIDs(content); strings.Join(got, ",") != "k2,k1" {
		t.Errorf("ids %v, want k2,k1", got)
	}
}

func TestJoin(t *testing.T) {
	t.Parallel()
	j := join{ServerID: "srv_a", Token: "dkj_x", Pins: []pin{{ID: "k1", Session: "s", Tunnel: "t"}}}
	got, err := decodeJoin(" " + j.encode() + "\n")
	if err != nil || got.ServerID != j.ServerID || got.Token != j.Token || len(got.Pins) != 1 {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	for _, bad := range []string{"", "!!", join{ServerID: "srv_a"}.encode()} {
		if _, err := decodeJoin(bad); err == nil {
			t.Errorf("%q decoded", bad)
		}
	}
}

func TestOpUpgrade_WireFormatNeverChanges(t *testing.T) {
	t.Parallel()
	const golden = `{"protocol":1,"op":"upgrade","args":{"version":"2.0.0","size":5,"sha256":"44575cf5b28512d75644bf54a517dcef304ff809fd511747621b4d64f19aac66"}}`
	args, err := json.Marshal(upgradeArgs{Version: "2.0.0", Size: 5, SHA256: sha256Hex([]byte("build"))})
	if err != nil {
		t.Fatal(err)
	}
	req, err := json.Marshal(request{Protocol: 1, Op: opUpgrade, Args: args})
	if err != nil {
		t.Fatal(err)
	}
	if string(req) != golden {
		t.Fatalf("deploykit sends an upgrade as\n%s\nwant\n%s", req, golden)
	}
	if chanOp != "op" || reqResult != "result" {
		t.Fatalf("an op travels on channel %q and ends with request %q, want op and result", chanOp, reqResult)
	}

	a := newAgent(t, join{ServerID: "srv_a", Token: "dkj_x", Pins: []pin{{ID: "k1", Session: keyA, Tunnel: keyB}}}.encode(), nil)
	if err := a.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	var decoded request
	if err := json.Unmarshal([]byte(golden), &decoded); err != nil {
		t.Fatal(err)
	}
	body, deploykitEnd := net.Pipe()
	go func() {
		io.WriteString(deploykitEnd, "build")
		deploykitEnd.Close()
	}()
	if _, err := a.do(context.Background(), pipeChannel{Conn: body}, decoded); err != nil {
		t.Fatal(err)
	}
	if len(a.updater.versions) != 1 || a.updater.versions[0] != "2.0.0" || string(a.updater.builds[0]) != "build" {
		t.Fatalf("the agent upgraded to %v with %q", a.updater.versions, a.updater.builds)
	}
}
