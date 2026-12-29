package wireguard_test

import (
	"context"
	"encoding/hex"
	"net"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	"github.com/deploykitdev/deploykit/wireguard"
)

func TestObserver_SeesOnlyWhatIsMeantForIt(t *testing.T) {
	t.Parallel()
	sightings := make(chan *deploykit.Sighting, 1000)
	observer := wireguard.NewObserver(wireguard.AnotherObserver, 0, func(_ context.Context, saw *deploykit.Sighting) { sightings <- saw })
	if err := observer.Open(); err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	// macOS lets another program hold the port for IPv4 alone, and gives it the packets.
	conn := must(net.Dial("udp6", observer.ReachedAt("::1").Address))(t)
	defer conn.Close()

	for _, packet := range [][]byte{
		must(hex.DecodeString(wireguard.SentByLinux))(t),
		must(hex.DecodeString(wireguard.SentByLinuxToAnother + "00"))(t),
		must(hex.DecodeString(wireguard.SentByLinuxToAnother))(t),
	} {
		must(conn.Write(packet))(t)
	}
	saw := <-sightings
	observer.Close()
	if more := len(sightings); more != 0 {
		t.Errorf("saw %d more", more)
	}
	if saw.Key != wireguard.SenderOfBoth || saw.From != conn.LocalAddr().(*net.UDPAddr).AddrPort() || saw.SentAt.Sub(time.Unix(wireguard.SentToAnotherAround, 0)).Abs() > 2*time.Second {
		t.Errorf("saw %+v", saw)
	}
}
