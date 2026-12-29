package wireguard

import (
	"context"
	"crypto/ecdh"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/deploykitdev/deploykit"
)

const waitAfterFailedRead = time.Second

type Observer struct {
	Logger *slog.Logger

	secret deploykit.NetworkSecret
	port   uint16
	saw    func(context.Context, *deploykit.Sighting)

	private *ecdh.PrivateKey
	key     deploykit.NetworkKey
	conn    *net.UDPConn
	cancel  context.CancelFunc
	task    sync.WaitGroup
}

func NewObserver(secret deploykit.NetworkSecret, port uint16, saw func(context.Context, *deploykit.Sighting)) *Observer {
	return &Observer{Logger: slog.New(slog.DiscardHandler), secret: secret, port: port, saw: saw}
}

func (o *Observer) Open() (err error) {
	if o.conn != nil {
		return errors.New("network observer: already opened")
	}
	if o.key, err = o.secret.Key(); err != nil {
		return err
	}
	if o.private, err = ecdh.X25519().NewPrivateKey(o.secret); err != nil {
		return err
	}
	if o.conn, err = net.ListenUDP("udp", &net.UDPAddr{Port: int(o.port)}); err != nil {
		return fmt.Errorf("network observer: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.cancel = cancel
	o.task.Go(func() { o.listen(ctx) })
	return nil
}

func (o *Observer) Close() error {
	if o.cancel == nil {
		return nil
	}
	o.cancel()
	err := o.conn.Close()
	o.task.Wait()
	return err
}

func (o *Observer) ReachedAt(host string) *deploykit.NetworkObserver {
	port := o.conn.LocalAddr().(*net.UDPAddr).Port
	return &deploykit.NetworkObserver{Key: o.key, Address: net.JoinHostPort(host, strconv.Itoa(port))}
}

func (o *Observer) listen(ctx context.Context) {
	packet := make([]byte, initiationLen+1)
	for ctx.Err() == nil {
		n, from, err := o.conn.ReadFromUDPAddrPort(packet)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			o.Logger.Warn("network observer can't read", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(waitAfterFailedRead):
			}
			continue
		}
		if key, sentAt, ok := readInitiation(o.private, packet[:n]); ok {
			o.saw(ctx, &deploykit.Sighting{Key: key, From: netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), SentAt: sentAt})
		}
	}
}
