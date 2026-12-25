package ssh

import (
	"context"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

type heardConn struct {
	net.Conn
	opened    time.Time
	lastHeard atomic.Int64
}

func newHeardConn(conn net.Conn) *heardConn {
	return &heardConn{Conn: conn, opened: time.Now()}
}

func (c *heardConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.lastHeard.Store(int64(time.Since(c.opened)))
	}
	return n, err
}

const missedKeepalives = 2

func keepAlive(ctx context.Context, conn ssh.Conn, heard *heardConn, quiet, interval time.Duration) (answered bool) {
	const never = -1
	dead := quiet + missedKeepalives*interval
	askedAfter := time.Duration(never)
	for ctx.Err() == nil {
		last := time.Duration(heard.lastHeard.Load())
		silence := time.Since(heard.opened) - last
		switch {
		case silence >= dead:
			return false
		case silence < quiet:
			sleep(ctx, quiet-silence)
		case askedAfter != last:
			askedAfter = last
			go conn.SendRequest(reqKeepalive, true, nil)
			sleep(ctx, interval)
		default:
			sleep(ctx, dead-silence)
		}
	}
	return true
}
