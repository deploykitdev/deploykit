package linux_test

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/linux"
)

func TestNetworkStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "agent", "network.json")
	store := linux.NewNetworkStore(path)
	if record, err := store.LoadNetwork(); record != nil || err != nil {
		t.Fatalf("record=%+v err=%v before anything was saved", record, err)
	}
	want := &deploykit.NetworkRecord{Secret: deploykit.NetworkSecret{1, 2, 3}, Spec: &deploykit.NetworkSpec{
		Address: netip.MustParseAddr("10.93.0.1"),
		Peers:   []deploykit.NetworkPeer{{ServerID: deploykit.ServerID{2}, Address: netip.MustParseAddr("10.93.0.2"), Key: "k", Endpoints: []netip.AddrPort{netip.MustParseAddrPort("192.0.2.2:51830")}}},
	}}
	if err := store.SaveNetwork(want); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LoadNetwork(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode=%v err=%v, want only root to read the secret", info.Mode(), err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadNetwork(); err == nil {
		t.Error("a broken file was read")
	}
}
