package ssh

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/deploykitdev/deploykit"
)

func (s *AgentService) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+connectPath, s.handleConnect)
	mux.HandleFunc("GET "+installPath, s.handleInstall)
	mux.HandleFunc("GET "+distPath+"{version}/{arch}", s.handleDist)
	return mux
}

func (s *AgentService) handleConnect(w http.ResponseWriter, r *http.Request) {
	release, err := s.clientSlot(s.Client(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return
	}
	release = sync.OnceFunc(release)
	defer release()
	// A server's read and write timeouts, set for the request, would
	// outlast it and end the session; HandshakeTimeout and the keepalive
	// bound it instead.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Time{})
	rc.SetWriteDeadline(time.Time{})
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn := abruptConn{Conn: websocket.NetConn(context.Background(), c, websocket.MessageBinary), ws: c}
	sess, err := s.begin(conn, deploykit.CarrierDirect, deploykit.ServerID{}, "", release)
	if err != nil {
		s.Logger.Info("direct stream ended", "client", s.Client(r), "err", err)
		return
	}
	go s.attend(sess)
}

// websocket.Conn.Close waits up to 5 seconds for the peer to answer its
// close frame.
type abruptConn struct {
	net.Conn
	ws *websocket.Conn
}

func (c abruptConn) Close() error { return c.ws.CloseNow() }

func (s *AgentService) handleInstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(s.installScript()))
}

func (s *AgentService) handleDist(w http.ResponseWriter, r *http.Request) {
	build, ok := s.Builds[r.PathValue("arch")]
	if r.PathValue("version") != s.Version || !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "deploykit-agent", time.Time{}, fromStart(build))
}
