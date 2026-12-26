package sqlite_test

import (
	"net/netip"
	"reflect"
	"sync"
	"testing"

	"github.com/deploykitdev/deploykit"
)

func TestServerAppService_RecordNetwork(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	other := f.mustOtherOrganization(t)
	web2 := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
	mustHave := func(id deploykit.ServerID, want *deploykit.NetworkReport) {
		t.Helper()
		server, err := f.servers.FindServerByID(t.Context(), f.org.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(server.Network, want) {
			t.Errorf("network=%+v, want %+v", server.Network, want)
		}
	}
	record := func(report *deploykit.NetworkReport, wantOthersMustKnow bool) {
		t.Helper()
		othersMustKnow, err := f.serverApps.RecordNetwork(t.Context(), f.org.ID, f.server.ID, report)
		if err != nil {
			t.Fatal(err)
		}
		if othersMustKnow != wantOthersMustKnow {
			t.Errorf("othersMustKnow=%v after %+v", othersMustKnow, report)
		}
		mustHave(f.server.ID, report)
	}

	first := &deploykit.NetworkReport{Key: "k1", Endpoints: []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:51830")}}
	record(first, true)
	record(first, false)
	mustHave(web2.ID, nil)
	for _, orgID := range []deploykit.OrganizationID{other.ID, {}} {
		_, err := f.serverApps.RecordNetwork(t.Context(), orgID, f.server.ID, &deploykit.NetworkReport{Key: "stolen"})
		mustCode(t, err, deploykit.ENOTFOUND)
	}
	mustHave(f.server.ID, first)

	record(&deploykit.NetworkReport{Key: "k1", Endpoints: first.Endpoints, Problem: deploykit.NetworkPortTaken, Output: "a\nb", Peers: []deploykit.PeerReport{
		{ServerID: web2.ID, State: deploykit.PeerUnreachable, Since: storedNow()},
	}}, false)
	record(&deploykit.NetworkReport{Key: "k2"}, true)
}

func TestServerAppService_RecordNetwork_ErrKeyOfAnotherServer(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	other := f.mustOtherOrganization(t)
	web2 := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
	stranger := mustBroughtServer(t, f.db, other.ID, "stranger", []byte("n"), storedNow())
	record := func(orgID deploykit.OrganizationID, id deploykit.ServerID) error {
		_, err := f.serverApps.RecordNetwork(t.Context(), orgID, id, &deploykit.NetworkReport{Key: "k"})
		return err
	}
	if err := record(f.org.ID, f.server.ID); err != nil {
		t.Fatal(err)
	}
	mustCode(t, record(f.org.ID, web2.ID), deploykit.ECONFLICT)
	if err := record(other.ID, stranger.ID); err != nil {
		t.Errorf("another organization's server with the same key: %v", err)
	}
	if server, err := f.servers.FindServerByID(t.Context(), f.org.ID, web2.ID); err != nil || server.Network != nil {
		t.Errorf("err=%v network=%+v, want nothing recorded", err, server.Network)
	}
}

func TestServerAppService_FindServerSpec_Network(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	web2 := mustServer(t, f.db, f.org.ID, f.connection.ID, "web-2")
	mustServer(t, f.db, f.org.ID, f.connection.ID, "not-reported")
	other := f.mustOtherOrganization(t)
	stranger := mustBroughtServer(t, f.db, other.ID, "stranger", []byte("n"), storedNow())
	for _, s := range []struct {
		orgID deploykit.OrganizationID
		id    deploykit.ServerID
		key   deploykit.NetworkKey
	}{{f.org.ID, f.server.ID, "web-1"}, {f.org.ID, web2.ID, "web-2"}, {other.ID, stranger.ID, "stranger"}} {
		if _, err := f.serverApps.RecordNetwork(t.Context(), s.orgID, s.id, &deploykit.NetworkReport{Key: s.key}); err != nil {
			t.Fatal(err)
		}
	}
	spec, err := f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Network == nil || spec.Network.Address != f.server.NetworkAddress {
		t.Fatalf("network=%+v, want the address %s", spec.Network, f.server.NetworkAddress)
	}
	if peers := spec.Network.Peers; len(peers) != 1 || peers[0].ServerID != web2.ID || peers[0].Key != "web-2" || peers[0].Address != web2.NetworkAddress {
		t.Errorf("peers=%+v, want only web-2: neither another organization's, nor one without a key", peers)
	}

	f.serverApps.PrivateNetwork = false
	if spec, err = f.serverApps.FindServerSpec(t.Context(), f.org.ID, f.server.ID); err != nil || spec.Network == nil || len(spec.Network.Peers) != 0 {
		t.Errorf("network=%+v err=%v, want it without peers once turned off, so its tunnels go", spec.Network, err)
	}
}

func TestServerService_CreateServer_NetworkAddress(t *testing.T) {
	t.Parallel()
	f := newAppFixture(t)
	other := f.mustOtherOrganization(t)

	var mu sync.Mutex
	addresses := map[netip.Addr]bool{f.server.NetworkAddress: true}
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			server := mustBroughtServer(t, f.db, f.org.ID, "web-"+string(rune('a'+i)), []byte{byte(i)}, storedNow())
			mu.Lock()
			defer mu.Unlock()
			if addresses[server.NetworkAddress] || !deploykit.PrivateRange.Contains(server.NetworkAddress) {
				t.Errorf("address=%s, among %v", server.NetworkAddress, addresses)
			}
			addresses[server.NetworkAddress] = true
		})
	}
	wg.Wait()

	if s := mustBroughtServer(t, f.db, other.ID, "web", []byte("n"), storedNow()); s.NetworkAddress != netip.MustParseAddr("10.93.0.1") {
		t.Errorf("another organization's first server is at %s, want its own first address", s.NetworkAddress)
	}
}
