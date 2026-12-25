package http

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/deploykitdev/deploykit"
)

type Server struct {
	ln            net.Listener
	server        *http.Server
	logger        *slog.Logger
	sessions      deploykit.SessionService
	tokens        deploykit.AccessTokenService
	deviceLogins  deploykit.DeviceLoginService
	logins        deploykit.LoginService
	signups       deploykit.SignupService
	users         deploykit.UserService
	credentials   deploykit.CredentialService
	avatars       deploykit.AvatarService
	organizations deploykit.OrganizationService
	members       deploykit.MemberService
	connections   deploykit.ConnectionService
	servers       deploykit.ServerService
	clouds        deploykit.CloudService
	agents        deploykit.AgentService
	metrics       deploykit.MetricService
	jobs          deploykit.JobService
	catalog       deploykit.CatalogService
	apps          deploykit.AppService
	deployments   deploykit.DeploymentService
	deployer      deploykit.DeployService
	limiter       deploykit.RateLimiter

	// Defaults to ":8080".
	Addr string

	// InsecureHTTP sends the session cookie without Secure, for an install
	// served over plain HTTP, where browsers would otherwise drop it and
	// every login would leave the user logged out. Anyone on the network
	// can then read the cookie, so it is for trying deploykit out only.
	InsecureHTTP bool

	// TrustedProxies are the reverse proxies in front of the server. A
	// request from one of them is attributed to the address it names in
	// X-Forwarded-For; any other request, to the address it came from.
	// Without it, behind a proxy every request would share the proxy's
	// address, and one client's rate limit would stop them all. A client
	// inside a trusted range that connects directly can write the header
	// itself and pick its own address, so trust no more than the proxies.
	TrustedProxies []netip.Prefix

	// ProxyHops, if above 0, is the most X-Forwarded-For entries read,
	// from the right: with 1, a trusted proxy's last entry is the client,
	// even if it is in a trusted range too. That suits broad ranges, where
	// the client may share a network with the proxy; 0 reads past trusted
	// entries, for a chain of proxies named exactly.
	ProxyHops int

	// LoginLimit limits login attempts per client address, whatever the
	// account, and, separately, sign-up attempts. Defaults to 10, then
	// one every 6 seconds.
	LoginLimit deploykit.Limit

	// ReadTimeout bounds reading a whole request, body included, so a
	// client can't hold a connection open by sending slowly. Defaults to
	// 30 seconds.
	ReadTimeout time.Duration

	ReadHeaderTimeout time.Duration

	// WriteTimeout bounds a request from the end of its headers to the
	// end of its response, so a client can't hold a connection open by
	// reading slowly. Defaults to 60 seconds. A handler that streams or
	// runs longer must extend its own deadline with
	// http.NewResponseController(w).SetWriteDeadline.
	WriteTimeout time.Duration

	// IdleTimeout bounds how long a kept-alive connection waits for its
	// next request. Defaults to 2 minutes.
	IdleTimeout time.Duration

	// UI is the dashboard's built files, served at every path outside
	// /api and /storage. Defaults to nil, which serves a page saying it
	// isn't built.
	UI fs.FS

	// PublicFiles is served under PublicFilesPath, to anyone. Defaults to
	// nil, which serves nothing there.
	PublicFiles deploykit.FileStorage

	// PrivateFiles is served under PrivateFilesPath, to requests whose URL
	// FileURLSigner signed, which it needs. Defaults to nil, which serves
	// nothing there.
	PrivateFiles deploykit.FileStorage

	// FileURLSigner checks the URLs of PrivateFiles. It must be the signer
	// the store signs them with.
	FileURLSigner *deploykit.FileURLSigner

	AgentHandler http.Handler

	AgentURL     string
	AgentVersion string

	// ShutdownTimeout bounds how long Close waits for in-flight requests.
	// Defaults to 10 seconds.
	ShutdownTimeout time.Duration
}

func NewServer(logger *slog.Logger, sessions deploykit.SessionService, tokens deploykit.AccessTokenService, deviceLogins deploykit.DeviceLoginService, logins deploykit.LoginService, signups deploykit.SignupService, users deploykit.UserService, credentials deploykit.CredentialService, avatars deploykit.AvatarService, organizations deploykit.OrganizationService, members deploykit.MemberService, connections deploykit.ConnectionService, servers deploykit.ServerService, clouds deploykit.CloudService, agents deploykit.AgentService, metrics deploykit.MetricService, jobs deploykit.JobService, catalog deploykit.CatalogService, apps deploykit.AppService, deployments deploykit.DeploymentService, deployer deploykit.DeployService, limiter deploykit.RateLimiter) *Server {
	return &Server{
		server:            &http.Server{},
		logger:            logger,
		sessions:          sessions,
		tokens:            tokens,
		deviceLogins:      deviceLogins,
		logins:            logins,
		signups:           signups,
		users:             users,
		credentials:       credentials,
		avatars:           avatars,
		organizations:     organizations,
		members:           members,
		connections:       connections,
		servers:           servers,
		clouds:            clouds,
		agents:            agents,
		metrics:           metrics,
		jobs:              jobs,
		catalog:           catalog,
		apps:              apps,
		deployments:       deployments,
		deployer:          deployer,
		limiter:           limiter,
		Addr:              ":8080",
		LoginLimit:        deploykit.Limit{Burst: 10, Every: 6 * time.Second},
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ShutdownTimeout:   10 * time.Second,
	}
}

// A bind failure is returned here, synchronously.
func (s *Server) Open() error {
	if s.PrivateFiles != nil && s.FileURLSigner == nil {
		return errors.New("private files need a FileURLSigner")
	}
	// Built here, not in NewServer, so it sees the fields set in between.
	s.server.Handler = newHandler(s.logger, sessionCookie{secure: !s.InsecureHTTP}, s.TrustedProxies, s.ProxyHops, s.LoginLimit, s.UI, s.sessions, s.tokens, s.deviceLogins, s.logins, s.signups, s.users, s.credentials, s.avatars, s.organizations, s.members, s.connections, s.servers, s.clouds, s.agents, s.metrics, s.jobs, s.catalog, s.apps, s.deployments, s.deployer, s.limiter, s.PublicFiles, s.PrivateFiles, s.FileURLSigner, s.AgentHandler, AgentRelease{URL: s.AgentURL, Version: s.AgentVersion})
	s.server.ReadTimeout = s.ReadTimeout
	s.server.ReadHeaderTimeout = s.ReadHeaderTimeout
	s.server.WriteTimeout = s.WriteTimeout
	s.server.IdleTimeout = s.IdleTimeout

	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	s.ln = ln
	go func() {
		if err := s.server.Serve(s.ln); !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("serve", "err", err)
		}
	}()
	return nil
}

func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), s.ShutdownTimeout)
	defer cancel()
	return s.server.Shutdown(ctx)
}

// URL returns the base URL, with the real port when Addr ends in ":0".
// Call it only after Open.
func (s *Server) URL() string {
	return "http://" + s.ln.Addr().String()
}

func handleNotFound(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, logger, deploykit.Errorf(deploykit.ENOTFOUND, "Not found."))
	})
}

func encode[T any](w http.ResponseWriter, r *http.Request, status int, v T) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

func encodeGzipped[T any](w http.ResponseWriter, r *http.Request, status int, v T) error {
	w.Header().Set("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		return encode(w, r, status, v)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(status)
	zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err := errors.Join(json.NewEncoder(zw).Encode(v), zw.Close()); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

const maxBodyBytes = 64 << 10

func decode[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&v); err != nil {
		return v, fmt.Errorf("decode json: %w", err)
	}
	return v, nil
}

var codes = map[string]int{
	deploykit.ECONFLICT:        http.StatusConflict,
	deploykit.EFORBIDDEN:       http.StatusForbidden,
	deploykit.EINVALID:         http.StatusBadRequest,
	deploykit.ENOTFOUND:        http.StatusNotFound,
	deploykit.ENOTIMPLEMENTED:  http.StatusNotImplemented,
	deploykit.ETOOMANYREQUESTS: http.StatusTooManyRequests,
	deploykit.EUNAUTHORIZED:    http.StatusUnauthorized,
	deploykit.EUNCONFIRMED:     http.StatusForbidden,
	deploykit.EINTERNAL:        http.StatusInternalServerError,
}

// Internal errors are logged; users see only "Internal error." A client
// that left cancels its request, and whatever was running fails with it:
// that is logged as the client's doing, not as a fault here, so hanging
// up can't fill the log with errors.
//
// Messages are rendered here and nowhere else in http, so that choosing
// the user's language changes one function.
func writeError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	code := deploykit.ErrorCode(err)
	if code == deploykit.EINTERNAL {
		if errors.Is(r.Context().Err(), context.Canceled) {
			logger.InfoContext(r.Context(), "request abandoned", "method", r.Method, "path", r.URL.Path, "err", err)
		} else {
			logger.ErrorContext(r.Context(), "internal error", "method", r.Method, "path", r.URL.Path, "err", err)
		}
	}

	status, ok := codes[code]
	if !ok {
		status = http.StatusInternalServerError
	}
	if e := (*deploykit.Error)(nil); errors.As(err, &e) && e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(e.RetryAfter.Seconds()))))
	}
	if err := encode(w, r, status, errorResponse{Error: newErrorBody(err)}); err != nil {
		logger.ErrorContext(r.Context(), "encode error response", "err", err)
	}
}

func newErrorBody(err error) errorBody {
	body := errorBody{Code: deploykit.ErrorCode(err), Message: deploykit.ErrorMessage(err)}
	if e := (*deploykit.Error)(nil); errors.As(err, &e) {
		body.Params = wireParams(e.Params)
		for _, f := range e.Fields {
			if body.Fields == nil {
				body.Fields = map[string][]fieldErrorBody{}
			}
			body.Fields[f.Field] = append(body.Fields[f.Field], fieldErrorBody{
				Code:    f.Code,
				Message: f.Message(),
				Params:  wireParams(f.Params),
			})
		}
	}
	return body
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string                      `json:"code"`
	Message string                      `json:"message"`
	Params  map[string]any              `json:"params,omitempty"`
	Fields  map[string][]fieldErrorBody `json:"fields,omitempty"`
}

type fieldErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Params  map[string]any `json:"params,omitempty"`
}

// A client formats a JSON string as given, so a plain string, which Format
// leaves out, stays out of the response too.
func wireParams(params deploykit.Params) map[string]any {
	var out map[string]any
	for name, v := range params {
		switch v.(type) {
		case int, int64, deploykit.Verbatim:
		default:
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[name] = v
	}
	return out
}
