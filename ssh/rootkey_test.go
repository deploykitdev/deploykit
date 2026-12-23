package ssh

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestReplaceRootKeys(t *testing.T) {
	p1, p2 := pin{ID: "01", Root: newPublicKey()}, pin{ID: "02", Root: newPublicKey()}
	line := func(p pin) string { return p.Root + " deploykit-root-" + p.ID + "\n" }
	person := "# laptop\n" + newPublicKey() + " jo@laptop\n"
	noRoot := p1
	noRoot.Root = ""
	for _, tc := range []struct {
		name    string
		content string
		pins    []pin
		want    string
	}{
		{"NamesTheKeyTheProviderPut", p1.Root + "\n", []pin{p1}, line(p1)},
		{"NamesItWithoutANewline", p1.Root, []pin{p1}, line(p1)},
		{"ReplacesAnOlderKey", person + line(p1) + "\n# end", []pin{p2}, person + line(p2) + "\n# end"},
		{"KeepsBothWhileBothArePinned", line(p1), []pin{p2, p1}, line(p2) + line(p1)},
		{"DropsTheOlderOfTwo", line(p2) + person + line(p1), []pin{p2}, line(p2) + person},
		{"NeverAddsOne", person, []pin{p1}, person},
		{"RemovesItWhenNoneIsPinned", person + line(p1), []pin{noRoot}, person},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := replaceRootKeys(tc.content, tc.pins)
			if got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
			if again := replaceRootKeys(got, tc.pins); again != got {
				t.Fatalf("a second pass changed it to\n%s", again)
			}
		})
	}
}

func newPublicKey() string {
	return authorizedKey(newKeyPair(deploykit.NewKey()).root.PublicKey())
}

func rootKeyAgent(t *testing.T, join, content string) (a *testAgent, authorized func() string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "root_authorized_keys")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	a = newAgentAt(t, Paths{
		Config:             filepath.Join(dir, "config.json"),
		Key:                filepath.Join(dir, "agent_key"),
		AuthorizedKeys:     filepath.Join(dir, "authorized_keys"),
		RootAuthorizedKeys: path,
		SSHCarrier:         filepath.Join(dir, "ssh-carrier"),
		Bin:                agentBin,
	}, join, nil)
	return a, func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestAgentService_RootKeyFollowsTheAppKey(t *testing.T) {
	st := newStore()
	k1, k2 := deploykit.NewKey(), deploykit.NewKey()
	d1 := newDeploykit(t, st, deploykit.Keyring{Current: k1})
	addr := d1.addr()
	srv := providerServer(t, d1)
	in, err := d1.Install(srv, "")
	if err != nil {
		t.Fatal(err)
	}
	person := newPublicKey() + " jo@laptop\n"
	a, authorized := rootKeyAgent(t, in.Join, person+in.RootKey+"\n")
	a.run(t)
	waitFor(t, "a session under k1", func() bool { return d1.status(org, srv.ID).Connected })
	if got := rootKeyIDs(authorized()); !slices.Equal(got, []string{k1.ID()}) {
		t.Fatalf("root's deploykit keys %v, want k1's", got)
	}
	d1.stop()

	d2 := newDeploykitAt(t, st, deploykit.Keyring{Current: k2, Previous: []deploykit.Key{k1}}, addr)
	waitFor(t, "root's keys to be k2's and k1's", func() bool { return slices.Equal(rootKeyIDs(authorized()), []string{k2.ID(), k1.ID()}) })
	waitFor(t, "deploykit to record that the agent pins k2", func() bool { return firstPin(st.server(srv.ID)) == k2.ID() })
	d2.stop()

	newDeploykitAt(t, st, deploykit.Keyring{Current: k2}, addr)
	waitFor(t, "root's key to be k2's alone", func() bool { return slices.Equal(rootKeyIDs(authorized()), []string{k2.ID()}) })
	if got := authorized(); strings.Contains(got, in.RootKey) || !strings.HasPrefix(got, person) {
		t.Errorf("root's authorized_keys:\n%s\nwant k1's key gone and the person's kept", got)
	}
}

func TestAgentService_BroughtServerGetsNoRootKey(t *testing.T) {
	d := newDeploykit(t, newStore(), deploykit.Keyring{Current: deploykit.NewKey()})
	srv, join := d.newServer(t, nil)
	in, err := d.Install(srv, "")
	if err != nil {
		t.Fatal(err)
	}
	j, err := decodeJoin(join)
	if err != nil {
		t.Fatal(err)
	}
	if in.RootKey != "" || j.Pins[0].Root != "" || d.pins(srv)[0].Root != "" {
		t.Errorf("a brought server is given a root key: install %q, join %q, pins %q", in.RootKey, j.Pins[0].Root, d.pins(srv)[0].Root)
	}
	a, authorized := rootKeyAgent(t, join, newPublicKey()+" "+rootKeyComment+"01\n")
	a.run(t)
	waitFor(t, "a session", func() bool { return d.status(org, srv.ID).Connected })
	if got := authorized(); got != "" {
		t.Errorf("a server brought back after deploykit made it still lets deploykit in as root:\n%s", got)
	}
}
