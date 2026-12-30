package deploykit_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
)

func TestNextServerAddress(t *testing.T) {
	t.Parallel()
	next := func(taken []netip.Addr) netip.Addr {
		t.Helper()
		a, err := deploykit.NextServerAddress(taken)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first, last := serverAddress(1), netip.MustParseAddr("10.93.15.254")
	var taken []netip.Addr
	for a := first; a.Compare(last) <= 0; a = a.Next() {
		taken = append(taken, a)
	}
	if got := next(nil); got != first {
		t.Errorf("first=%s, want %s", got, first)
	}
	if got := next(taken[:300]); got != taken[300] {
		t.Errorf("got %s after 300 addresses, want %s", got, taken[300])
	}
	if got := next(taken[:len(taken)-1]); got != last {
		t.Errorf("last=%s, want %s", got, last)
	}
	if a, err := deploykit.NextServerAddress(taken); deploykit.ErrorCode(err) != deploykit.ECONFLICT {
		t.Errorf("got %s, %v when all are taken, want %s", a, err, deploykit.ECONFLICT)
	}
	freed := taken[7]
	if got := next(slices.Delete(taken, 7, 8)); got != freed {
		t.Errorf("got %s, want %s used again", got, freed)
	}
}

func TestNewNetworkSpec(t *testing.T) {
	t.Parallel()
	server := func(n int, network *deploykit.NetworkReport) *deploykit.Server {
		return &deploykit.Server{ID: deploykit.ServerID{byte(n)}, Status: deploykit.ServerReady, NetworkAddress: serverAddress(n), Network: network}
	}
	a, b, c := server(1, nil), server(2, &deploykit.NetworkReport{Key: newNetworkKey(t), Endpoints: endpointsAt(privateB, publicB)}), server(3, &deploykit.NetworkReport{Key: newNetworkKey(t)})
	b.IPv4 = netip.MustParseAddr("192.0.2.2")
	c.Network.Peers = []deploykit.PeerReport{{ServerID: b.ID, State: deploykit.PeerConnected, Endpoint: netip.MustParseAddrPort(observedB)}, {ServerID: a.ID, State: deploykit.PeerUnreachable}}
	notReported := server(4, nil)
	deleting := server(5, &deploykit.NetworkReport{Key: newNetworkKey(t)})
	deleting.Status = deploykit.ServerDeleting

	got := deploykit.NewNetworkSpec(a, []*deploykit.Server{a, b, c, notReported, deleting}, nil)
	want := &deploykit.NetworkSpec{Address: a.NetworkAddress, Port: deploykit.NetworkPort, Peers: []deploykit.NetworkPeer{
		{ServerID: b.ID, Address: b.NetworkAddress, Key: b.Network.Key, Endpoints: endpointsAt(publicB, observedB, privateB)},
		{ServerID: c.ID, Address: c.NetworkAddress, Key: c.Network.Key},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("spec=%+v\nwant %+v", got, want)
	}
	if err := got.Validate(); err != nil {
		t.Error(err)
	}

	for i := range 20 {
		b.Network.Endpoints = append(b.Network.Endpoints, netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}), 1))
	}
	if n := len(deploykit.NewNetworkSpec(a, []*deploykit.Server{b}, nil).Peers[0].Endpoints); n != deploykit.MaxNetworkEndpoints {
		t.Errorf("%d endpoints, want at most %d", n, deploykit.MaxNetworkEndpoints)
	}
}

func TestNewNetworkSpec_KeepsItsOwnEndpointsHoweverManyServersSeeItElsewhere(t *testing.T) {
	t.Parallel()
	home := &deploykit.Server{ID: deploykit.ServerID{1}, IPv4: netip.MustParseAddr("192.0.2.2"), Network: &deploykit.NetworkReport{Key: newNetworkKey(t), Endpoints: endpointsAt(privateB)}}
	servers := []*deploykit.Server{home}
	for i := range 20 {
		seenAt := netip.AddrPortFrom(netip.MustParseAddr("203.0.113.9"), uint16(40000+i))
		servers = append(servers, &deploykit.Server{ID: deploykit.ServerID{byte(10 + i)}, Network: &deploykit.NetworkReport{Peers: []deploykit.PeerReport{{ServerID: home.ID, Endpoint: seenAt}}}})
	}
	got := deploykit.NewNetworkSpec(&deploykit.Server{ID: deploykit.ServerID{2}, NetworkAddress: serverAddress(2)}, servers, nil).Peers[0].Endpoints
	want := endpointsAt(publicB, "203.0.113.9:40000", "203.0.113.9:40001", "203.0.113.9:40002", privateB)
	if !slices.Equal(got, want) {
		t.Errorf("endpoints=%v, want %v", got, want)
	}
}

func TestNewNetworkSpec_TriesWhereDeploykitSeesAServerFirstAmongWhatWasSeen(t *testing.T) {
	t.Parallel()
	home := &deploykit.Server{ID: deploykit.ServerID{1}, IPv4: netip.MustParseAddr("192.0.2.2"), NetworkSighting: netip.MustParseAddrPort(observedB), Network: &deploykit.NetworkReport{Key: newNetworkKey(t), Endpoints: endpointsAt(privateB)}}
	servers := []*deploykit.Server{home}
	for i := range 3 {
		seenAt := netip.AddrPortFrom(netip.MustParseAddr("203.0.113.9"), uint16(40000+i))
		servers = append(servers, &deploykit.Server{ID: deploykit.ServerID{byte(10 + i)}, Network: &deploykit.NetworkReport{Peers: []deploykit.PeerReport{{ServerID: home.ID, Endpoint: seenAt}}}})
	}
	got := deploykit.NewNetworkSpec(&deploykit.Server{ID: deploykit.ServerID{2}, NetworkAddress: serverAddress(2)}, servers, nil).Peers[0].Endpoints
	if want := endpointsAt(publicB, observedB, "203.0.113.9:40000", "203.0.113.9:40001", privateB); !slices.Equal(got, want) {
		t.Errorf("endpoints=%v, want %v", got, want)
	}
}

func TestNewNetworkSpec_LeavesOutAServerThatClaimsToBeTheObserver(t *testing.T) {
	t.Parallel()
	observer := &deploykit.NetworkObserver{Key: newNetworkKey(t), Address: ":51831"}
	liar := &deploykit.Server{ID: deploykit.ServerID{1}, NetworkAddress: serverAddress(1), Network: &deploykit.NetworkReport{Key: observer.Key}}
	honest := &deploykit.Server{ID: deploykit.ServerID{2}, NetworkAddress: serverAddress(2), Network: &deploykit.NetworkReport{Key: newNetworkKey(t)}}
	spec := deploykit.NewNetworkSpec(&deploykit.Server{ID: deploykit.ServerID{3}, NetworkAddress: serverAddress(3)}, []*deploykit.Server{liar, honest}, observer)
	if err := spec.Validate(); err != nil {
		t.Error(err)
	}
	if len(spec.Peers) != 1 || spec.Peers[0].ServerID != honest.ID || spec.Observer != observer {
		t.Errorf("spec=%+v, want the honest server and the observer", spec)
	}
}

func TestNetworkObserver_ReachedLike(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ address, url, want string }{
		{":51831", "https://deploykit.example.com", "deploykit.example.com:51831"},
		{":51831", "http://192.0.2.1:8080", "192.0.2.1:51831"},
		{":51831", "http://[2001:db8::1]:8080", "[2001:db8::1]:51831"},
		{"vps.example.com:7", "https://deploykit.example.com", "vps.example.com:7"},
		{":51831", "", ":51831"},
	} {
		o := deploykit.NetworkObserver{Key: "k", Address: tt.address}
		if got, want := o.ReachedLike(tt.url), (deploykit.NetworkObserver{Key: "k", Address: tt.want}); *got != want {
			t.Errorf("%s with %q: %+v, want %+v", tt.address, tt.url, *got, want)
		}
	}
}

func TestNewNetworkSpec_BelievesEachServerOnceAboutWhereAnotherIs(t *testing.T) {
	t.Parallel()
	home := &deploykit.Server{ID: deploykit.ServerID{1}, Network: &deploykit.NetworkReport{Key: newNetworkKey(t), Endpoints: endpointsAt(privateB)}}
	seen := func(by byte, at ...string) *deploykit.Server {
		report := &deploykit.NetworkReport{}
		for _, e := range endpointsAt(at...) {
			report.Peers = append(report.Peers, deploykit.PeerReport{ServerID: home.ID, Endpoint: e})
		}
		return &deploykit.Server{ID: deploykit.ServerID{by}, Network: report}
	}
	liar, honest := seen(10, "203.0.113.1:9", "203.0.113.2:9", "203.0.113.3:9"), seen(11, "198.51.100.7:40001")
	got := deploykit.NewNetworkSpec(&deploykit.Server{ID: deploykit.ServerID{2}, NetworkAddress: serverAddress(2)}, []*deploykit.Server{home, liar, honest}, nil).Peers[0].Endpoints
	if want := endpointsAt("203.0.113.1:9", "198.51.100.7:40001", privateB); !slices.Equal(got, want) {
		t.Errorf("endpoints=%v, want %v", got, want)
	}
}

func TestNewNetworkSpec_BelievesConnectedServersFirstAboutWhereAnotherIs(t *testing.T) {
	t.Parallel()
	home := &deploykit.Server{ID: deploykit.ServerID{1}, Network: &deploykit.NetworkReport{Key: newNetworkKey(t)}}
	servers := []*deploykit.Server{home}
	seen := func(by byte, at string, connectedAt time.Time) {
		peers := []deploykit.PeerReport{{ServerID: home.ID, Endpoint: netip.MustParseAddrPort(at)}}
		servers = append(servers, &deploykit.Server{ID: deploykit.ServerID{by}, ConnectedAt: connectedAt, Network: &deploykit.NetworkReport{Peers: peers}})
	}
	for i := range byte(3) {
		seen(10+i, fmt.Sprintf("203.0.113.9:%d", 40000+int(i)), time.Time{})
	}
	seen(20, observedB, time.Now())
	got := deploykit.NewNetworkSpec(&deploykit.Server{ID: deploykit.ServerID{2}, NetworkAddress: serverAddress(2)}, servers, nil).Peers[0].Endpoints
	if want := endpointsAt(observedB, "203.0.113.9:40000", "203.0.113.9:40001"); !slices.Equal(got, want) {
		t.Errorf("endpoints=%v, want %v", got, want)
	}
}

func TestNewNetworkSpec_GivesServersBehindOneRouterAPortEach(t *testing.T) {
	t.Parallel()
	const router, otherRouter = "198.51.100.7:51830", "198.51.100.8:51830"
	server := func(n int, own string, seenAt string) *deploykit.Server {
		s := &deploykit.Server{ID: deploykit.ServerID{byte(n)}, NetworkAddress: serverAddress(n), Network: &deploykit.NetworkReport{Key: newNetworkKey(t), Endpoints: endpointsAt(own)}}
		if seenAt != "" {
			s.NetworkSighting = netip.MustParseAddrPort(seenAt)
		}
		return s
	}
	const usual, second = deploykit.NetworkPort, 52002
	for name, tt := range map[string]struct {
		servers []*deploykit.Server
		want    [2]uint16
	}{
		"BehindOneRouter":         {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), server(2, "10.0.0.2:51830", router)}, [2]uint16{usual, second}},
		"OlderWithALaterAddress":  {[]*deploykit.Server{at(9, server(1, "10.0.0.1:51830", router)), server(2, "10.0.0.2:51830", router)}, [2]uint16{usual, second}},
		"RouterGivesOtherPorts":   {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), server(2, "10.0.0.2:51830", "198.51.100.7:40001")}, [2]uint16{usual, second}},
		"BehindTwoRouters":        {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), server(2, "10.0.0.2:51830", otherRouter)}, [2]uint16{usual, usual}},
		"NotSeen":                 {[]*deploykit.Server{server(1, "10.0.0.1:51830", ""), server(2, "10.0.0.2:51830", "")}, [2]uint16{usual, usual}},
		"OnTheRouterItself":       {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), server(2, router, router)}, [2]uint16{usual, second}},
		"OtherIsTheRouter":        {[]*deploykit.Server{server(1, router, router), server(2, "10.0.0.2:51830", router)}, [2]uint16{usual, second}},
		"KeepsItOnceItHasIt":      {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), movedTo(second, server(2, "10.0.0.2:52002", otherRouter))}, [2]uint16{usual, second}},
		"ReportsSomeOtherPort":    {[]*deploykit.Server{server(1, "10.0.0.1:51830", router), movedTo(1024, server(2, "10.0.0.2:1024", otherRouter))}, [2]uint16{usual, usual}},
		"SeenByAThirdServer":      {seenByAThird(server(1, "10.0.0.1:51830", ""), server(2, "10.0.0.2:51830", ""), "198.51.100.7:40001", "198.51.100.7:40002"), [2]uint16{usual, second}},
		"SeenByEachOtherAtHome":   {seenByAThird(server(1, "10.0.0.1:51830", ""), server(2, "10.0.0.2:51830", ""), "10.0.0.1:51830", "10.0.0.2:51830"), [2]uint16{usual, usual}},
		"AThirdServerLies":        {seenByAThird(server(1, "10.0.0.1:51830", router), server(2, "10.0.0.2:51830", otherRouter), "203.0.113.9:1", "203.0.113.9:2"), [2]uint16{usual, usual}},
		"LiesAboutPublicServers":  {seenByAThird(server(1, router, router), server(2, otherRouter, otherRouter), "203.0.113.9:1", "203.0.113.9:2"), [2]uint16{usual, usual}},
		"LiesThatAnUnseenIsHere":  {seenByAThird(server(1, "10.0.0.1:51830", ""), server(2, router, router), router, router), [2]uint16{usual, usual}},
		"LiesAboutOneNotSeenYet":  {seenByAThird(server(1, router, router), server(2, otherRouter, ""), router, router), [2]uint16{usual, usual}},
		"DeploykitSeesAllAtOne":   {[]*deploykit.Server{server(1, router, "172.17.0.1:40001"), server(2, otherRouter, "172.17.0.1:40002")}, [2]uint16{usual, usual}},
		"DeploykitRunsOnOne":      {seenByAThird(server(1, "10.0.0.1:51830", "127.0.0.1:51830"), server(2, "10.0.0.2:51830", "10.0.0.2:51830"), router, "198.51.100.7:40002"), [2]uint16{usual, second}},
		"NobodyHeardFromThem":     {seenByAThird(server(1, "10.0.0.1:51830", ""), server(2, "10.0.0.2:51830", ""), "", ""), [2]uint16{usual, usual}},
		"DeploykitIsAtHomeToo":    {seenByAThird(server(1, "10.0.0.1:51830", "10.0.0.1:51830"), server(2, "10.0.0.2:51830", "10.0.0.2:51830"), router, "198.51.100.7:40002"), [2]uint16{usual, second}},
		"DeploykitIsOnTailscale":  {seenByAThird(server(1, "10.0.0.1:51830", "100.64.0.1:51830"), server(2, "10.0.0.2:51830", "100.64.0.2:51830"), router, "198.51.100.7:40002"), [2]uint16{usual, second}},
		"DeploykitSeesIPv6":       {seenByAThird(server(1, "[2001:db8::1]:51830", "[2001:db8::1]:51830"), server(2, "[2001:db8::2]:51830", "[2001:db8::2]:51830"), router, "198.51.100.7:40002"), [2]uint16{usual, second}},
		"FirstHasNothingReported": {[]*deploykit.Server{{ID: deploykit.ServerID{1}, NetworkAddress: serverAddress(1)}, server(2, "10.0.0.2:51830", router)}, [2]uint16{usual, usual}},
	} {
		var got [2]uint16
		for i := range got {
			got[i] = deploykit.NewNetworkSpec(tt.servers[i], tt.servers, nil).Port
		}
		if got != tt.want {
			t.Errorf("%s: ports=%v, want %v", name, got, tt.want)
		}
	}

	moved := movedTo(second, server(2, "10.0.0.2:52002", ""))
	moved.IPv4 = netip.MustParseAddr("198.51.100.7")
	got := deploykit.NewNetworkSpec(server(1, "10.0.0.1:51830", ""), []*deploykit.Server{moved}, nil).Peers[0].Endpoints
	if want := endpointsAt("198.51.100.7:52002", "10.0.0.2:52002"); !slices.Equal(got, want) {
		t.Errorf("endpoints=%v, want %v", got, want)
	}
}

func at(address int, s *deploykit.Server) *deploykit.Server {
	s.NetworkAddress = serverAddress(address)
	return s
}

func movedTo(port uint16, s *deploykit.Server) *deploykit.Server {
	s.Network.Port = port
	return s
}

func seenByAThird(a, b *deploykit.Server, aAt, bAt string) []*deploykit.Server {
	third := &deploykit.Server{ID: deploykit.ServerID{3}, NetworkAddress: serverAddress(3), Network: &deploykit.NetworkReport{Peers: []deploykit.PeerReport{{ServerID: a.ID}, {ServerID: b.ID}}}}
	if aAt != "" {
		third.Network.Peers[0].Endpoint = netip.MustParseAddrPort(aAt)
	}
	if bAt != "" {
		third.Network.Peers[1].Endpoint = netip.MustParseAddrPort(bAt)
	}
	return []*deploykit.Server{a, b, third}
}

func TestNetworkReport_ProblemMessage_NamesThePortInUse(t *testing.T) {
	t.Parallel()
	for port, want := range map[uint16]string{0: "51830", 51830: "51830", 52002: "52002"} {
		text, params := (&deploykit.NetworkReport{Port: port, Problem: deploykit.NetworkPortTaken}).ProblemMessage()
		if got := text.Format(params); !strings.Contains(got, "UDP port "+want+",") {
			t.Errorf("%d: %q", port, got)
		}
	}
}

func TestNetworkSpec_Validate(t *testing.T) {
	t.Parallel()
	b := deploykit.NetworkPeer{ServerID: deploykit.ServerID{2}, Address: serverAddress(2), Key: newNetworkKey(t)}
	with := func(change func(*deploykit.NetworkPeer)) []deploykit.NetworkPeer {
		c := deploykit.NetworkPeer{ServerID: deploykit.ServerID{3}, Address: serverAddress(3), Key: newNetworkKey(t)}
		change(&c)
		return []deploykit.NetworkPeer{b, c}
	}
	for name, spec := range map[string]deploykit.NetworkSpec{
		"NoAddress":          {},
		"AddressOutside":     {Address: netip.MustParseAddr("192.168.1.1"), Port: deploykit.NetworkPort},
		"PeerOutside":        {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Address = netip.MustParseAddr("8.8.8.8") })},
		"PeerWithOwnAddress": {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Address = serverAddress(1) })},
		"SameAddressTwice":   {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Address = b.Address })},
		"SameKeyTwice":       {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Key = b.Key })},
		"NoKey":              {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Key = "" })},
		"ObserverWithoutKey": {Address: serverAddress(1), Port: deploykit.NetworkPort, Observer: &deploykit.NetworkObserver{Address: ":51831"}},
		"ObserverIsAPeer":    {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(*deploykit.NetworkPeer) {}), Observer: &deploykit.NetworkObserver{Key: b.Key, Address: ":51831"}},
		"ObserverNowhere":    {Address: serverAddress(1), Port: deploykit.NetworkPort, Observer: &deploykit.NetworkObserver{Key: newNetworkKey(t), Address: "deploykit.example.com"}},
		"ShortKey":           {Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(p *deploykit.NetworkPeer) { p.Key = "c2hvcnQ=" })},
		"NoPort":             {Address: serverAddress(1)},
	} {
		if err := spec.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	fine := deploykit.NetworkSpec{Address: serverAddress(1), Port: deploykit.NetworkPort, Peers: with(func(*deploykit.NetworkPeer) {}), Observer: &deploykit.NetworkObserver{Key: newNetworkKey(t), Address: ":51831"}}
	if err := fine.Validate(); err != nil {
		t.Error(err)
	}
}

func TestNetworkReport_TellsOthersTheSameAs(t *testing.T) {
	t.Parallel()
	last := func() *deploykit.NetworkReport {
		return &deploykit.NetworkReport{Key: "k", Endpoints: endpointsAt(publicB), Peers: []deploykit.PeerReport{{ServerID: deploykit.ServerID{3}, State: deploykit.PeerConnected, Endpoint: netip.MustParseAddrPort(observedB)}}}
	}
	for _, tt := range []struct {
		name   string
		change func(*deploykit.NetworkReport)
		same   bool
	}{
		{"Nothing", func(*deploykit.NetworkReport) {}, true},
		{"State", func(r *deploykit.NetworkReport) {
			r.Peers[0] = deploykit.PeerReport{ServerID: deploykit.ServerID{3}, State: deploykit.PeerUnreachable, Since: time.Now()}
		}, true},
		{"Problem", func(r *deploykit.NetworkReport) { r.Problem = deploykit.NetworkNoFirewall }, true},
		{"Key", func(r *deploykit.NetworkReport) { r.Key = "other" }, false},
		{"Port", func(r *deploykit.NetworkReport) { r.Port = 52001 }, false},
		{"OwnEndpoints", func(r *deploykit.NetworkReport) { r.Endpoints = endpointsAt(privateB) }, false},
		{"ObservedEndpoint", func(r *deploykit.NetworkReport) { r.Peers[0].Endpoint = netip.MustParseAddrPort(publicB) }, false},
		{"NewlyObserved", func(r *deploykit.NetworkReport) {
			r.Peers = append(r.Peers, deploykit.PeerReport{ServerID: deploykit.ServerID{4}, Endpoint: netip.MustParseAddrPort(publicB)})
		}, false},
	} {
		report := last()
		tt.change(report)
		if same := report.TellsOthersTheSameAs(last()); same != tt.same {
			t.Errorf("%s: same=%v, want %v", tt.name, same, tt.same)
		}
	}
	if last().TellsOthersTheSameAs(nil) {
		t.Error("a first report tells others something")
	}
}

func TestNetworkReport_Understood(t *testing.T) {
	t.Parallel()
	key := newNetworkKey(t)
	for _, tt := range []struct {
		name   string
		report *deploykit.NetworkReport
		want   bool
	}{
		{"Fine", &deploykit.NetworkReport{Key: key, Peers: []deploykit.PeerReport{{State: deploykit.PeerConnected}}}, true},
		{"NewerProblem", &deploykit.NetworkReport{Key: key, Problem: "gremlins"}, true},
		{"NoKey", &deploykit.NetworkReport{Key: "x"}, false},
		{"KeySpelledAnotherWay", &deploykit.NetworkReport{Key: deploykit.NetworkKey(strings.Repeat("A", 42) + "B=")}, false},
		{"KeyWithNewline", &deploykit.NetworkReport{Key: key + "\n"}, false},
		{"NewerState", &deploykit.NetworkReport{Key: key, Peers: []deploykit.PeerReport{{State: "relayed"}}}, false},
	} {
		if got := tt.report.Understood(); got != tt.want {
			t.Errorf("%s: understood=%v", tt.name, got)
		}
	}
}

func TestNetworkSecret(t *testing.T) {
	t.Parallel()
	secret := make(deploykit.NetworkSecret, 32)
	rand.Read(secret)
	plain, _ := json.Marshal([]byte(secret))
	for _, format := range []string{"%v", "%+v", "%s", "%#v", "%x", "%q", "%d"} {
		printed := fmt.Sprintf(format, deploykit.NetworkRecord{Secret: secret})
		if strings.Contains(printed, fmt.Sprintf("%x", []byte(secret))) || strings.Contains(printed, strings.Trim(string(plain), `"`)) || strings.Contains(printed, fmt.Sprint([]byte(secret))) {
			t.Errorf("%s prints the secret: %s", format, printed)
		}
	}
	if key, err := secret.Key(); err != nil || !key.Valid() {
		t.Errorf("key=%q err=%v", key, err)
	}
	if _, err := (deploykit.NetworkSecret{1, 2}).Key(); err == nil {
		t.Error("a short secret has a key")
	}
}

func serverAddress(n int) netip.Addr { return netip.AddrFrom4([4]byte{10, 93, 0, byte(n)}) }

func endpointsAt(endpoints ...string) []netip.AddrPort {
	var parsed []netip.AddrPort
	for _, e := range endpoints {
		parsed = append(parsed, netip.MustParseAddrPort(e))
	}
	return parsed
}

func newNetworkKey(t testing.TB) deploykit.NetworkKey {
	t.Helper()
	secret := make(deploykit.NetworkSecret, 32)
	rand.Read(secret)
	key, err := secret.Key()
	if err != nil {
		t.Fatal(err)
	}
	return key
}
