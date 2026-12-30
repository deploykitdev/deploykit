package ssh

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func newNetwork() *deploykit.NetworkSpec {
	return &deploykit.NetworkSpec{Address: netip.MustParseAddr("10.93.0.1"), Port: deploykit.NetworkPort, Peers: []deploykit.NetworkPeer{
		{ServerID: deploykit.ServerID{2}, Address: netip.MustParseAddr("10.93.0.2"), Key: "k", Endpoints: []netip.AddrPort{netip.MustParseAddrPort("[2001:db8::2]:51830")}},
	}}
}

func TestAgentService_Apps_Apply_Network(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	apps := d.Apps(org, srv.ID)

	spec := specOf()
	if err := apps.Apply(t.Context(), spec); err != nil || len(a.network.applied) != 0 {
		t.Fatalf("err=%v applied=%v, want a spec without a network to leave the server's alone", err, a.network.applied)
	}
	spec.Network = newNetwork()
	if err := apps.Apply(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if want := []*deploykit.NetworkSpec{newNetwork()}; !reflect.DeepEqual(a.network.applied, want) {
		t.Errorf("applied %+v, want %+v", a.network.applied, want)
	}

	spec.Network.Observer = &deploykit.NetworkObserver{Key: "o", Address: ":51831"}
	if err := apps.Apply(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if o := a.network.applied[1].Observer; o == nil || o.Key != "o" || o.Address != "127.0.0.1:51831" {
		t.Errorf("observer=%+v, want it at the host the agent dials", o)
	}

	applied := len(a.apps.applied)
	a.network.set(func() { a.network.err = errors.New("no space left on device") })
	if err := apps.Apply(t.Context(), spec); deploykit.ErrorCode(err) != deploykit.EINTERNAL {
		t.Errorf("err=%v, want it told that the network wasn't saved", err)
	}
	if len(a.apps.applied) != applied+1 {
		t.Error("a network that couldn't be saved held back the apps")
	}
}

func TestAgentService_Apps_Apply_OlderAgentsGetWhatTheyKnow(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		knowsBaseline bool
		network       *deploykit.NetworkSpec
	}{
		{"FromBeforeNetworks", true, newNetwork()},
		{"FromBeforeBaselines", false, newNetwork()},
		{"FromBeforeBaselinesWithoutANetworkToJoin", false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d, srv, a := connectedApps(t)
			notUnderstood := &opError{Code: codeSpecNotUnderstood, Message: "json: unknown field"}
			a.network.set(func() { a.network.err = notUnderstood })
			if !tt.knowsBaseline {
				a.baseline.set(func() { a.baseline.err = notUnderstood })
			}
			spec := specOf()
			spec.Baseline, spec.Network = dockerOn, tt.network
			if err := d.Apps(org, srv.ID).Apply(t.Context(), spec); err != nil {
				t.Fatal(err)
			}
			last := a.apps.applied[len(a.apps.applied)-1]
			if last.Network != nil || (last.Baseline != nil) != tt.knowsBaseline || !reflect.DeepEqual(last.Apps, spec.Apps) {
				t.Errorf("applied %+v", last)
			}
			if spec.Network != tt.network || spec.Baseline == nil {
				t.Error("the caller's spec was changed")
			}
		})
	}
}

func TestAgentService_WatchNetwork(t *testing.T) {
	t.Parallel()
	d, srv, a := connectedApps(t)
	want := &deploykit.NetworkReport{Key: "k", Endpoints: []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:51830")}, Problem: deploykit.NetworkPortTaken, Output: "a\nb", Peers: []deploykit.PeerReport{
		{ServerID: deploykit.ServerID{2}, State: deploykit.PeerConnected, Since: time.Now().UTC().Round(0), Endpoint: netip.MustParseAddrPort("[2001:db8::2]:51830")},
		{ServerID: deploykit.ServerID{3}, State: deploykit.PeerUnreachable, Since: time.Now().UTC().Round(0)},
	}}
	a.network.report = want
	enough := errors.New("enough")
	var got *deploykit.NetworkReport
	report := func(r *deploykit.NetworkReport) error {
		got = r
		return enough
	}
	if err := d.WatchNetwork(t.Context(), org, srv.ID, report); !errors.Is(err, enough) || !reflect.DeepEqual(got, want) {
		t.Errorf("err=%v got=%+v", err, got)
	}
	for _, orgID := range []deploykit.OrganizationID{other, {}} {
		if err := d.WatchNetwork(t.Context(), orgID, srv.ID, report); deploykit.ErrorCode(err) != deploykit.ENOTFOUND {
			t.Errorf("under organization %q: err=%v, want ENOTFOUND", orgID, err)
		}
	}
}
