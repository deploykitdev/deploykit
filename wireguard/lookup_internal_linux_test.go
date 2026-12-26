package wireguard

import (
	"net/netip"
	"testing"
)

func TestLookup_FindsAnAddressAsTheKernelGivesItBack(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"203.0.113.7:51831", "[2001:db8::7]:51831"} {
		var l lookup
		l.refresh(t.Context(), address)
		if got, want := l.at(address), netip.MustParseAddrPort(address); got != want {
			t.Errorf("found %s, want %s", got, want)
		}
	}
}
