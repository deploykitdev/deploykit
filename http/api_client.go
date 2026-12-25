package http

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/deploykitdev/deploykit"
)

type Client struct {
	client *http.Client
	url    string
	token  string

	AllowPublicHTTP bool
}

const (
	clientTimeout  = 30 * time.Second
	connectTimeout = 10 * time.Second
)

type clientTimeoutKey struct{}

func WithClientTimeout(ctx context.Context, timeout time.Duration) context.Context {
	return context.WithValue(ctx, clientTimeoutKey{}, timeout)
}

func timeoutOr(ctx context.Context, standard time.Duration) time.Duration {
	if timeout, ok := ctx.Value(clientTimeoutKey{}).(time.Duration); ok {
		return timeout
	}
	return standard
}

func NewClient(url, token string) *Client {
	c := &Client{url: url, token: token}
	c.client = &http.Client{
		Transport: c.newTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return c
}

func (c *Client) newTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if !strings.HasPrefix(c.url, "https://") {
		transport.Proxy = nil
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			return c.plainHTTPDialer(ctx).DialContext(ctx, network, address)
		}
	}
	return transport
}

func (c *Client) plainHTTPDialer(ctx context.Context) *net.Dialer {
	return &net.Dialer{Timeout: timeoutOr(ctx, connectTimeout), Control: c.checkPlainHTTP}
}

func (c *Client) checkPlainHTTP(_, address string, _ syscall.RawConn) error {
	peer, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if c.AllowPublicHTTP || isPrivateNetwork(peer.Addr()) {
		return nil
	}
	return PublicHTTPError{Addr: peer.Addr()}
}

type PublicHTTPError struct {
	Addr netip.Addr
}

func (e PublicHTTPError) Error() string {
	return fmt.Sprintf("plain HTTP to the public address %s would expose your token", e.Addr)
}

type UnreachableError struct {
	URL string
	Err error
}

func (e *UnreachableError) Error() string { return "can't reach " + e.URL + " (" + e.reason() + ")" }

func (e *UnreachableError) Unwrap() error { return e.Err }

func (e *UnreachableError) reason() string {
	var lookup *net.DNSError
	var network net.Error
	switch {
	case errors.As(e.Err, &lookup) && lookup.IsNotFound:
		return "there is no such address"
	case errors.Is(e.Err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(e.Err, &network) && network.Timeout():
		return "it didn't answer in time"
	}
	return e.Err.Error()
}

var carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10") // Tailscale's addresses

func isPrivateNetwork(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || carrierGradeNAT.Contains(addr)
}

func (c *Client) FindCurrentUser(ctx context.Context) (*deploykit.User, error) {
	var user deploykit.User
	if err := c.do(ctx, http.MethodGet, "/api/user", nil, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

func (c *Client) DeleteCurrentAccessToken(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, "/api/token", nil, nil)
}

type StartedDeviceLogin struct {
	Secret       string
	Code         string
	Lifetime     time.Duration
	PollInterval time.Duration
}

func (c *Client) StartDeviceLogin(ctx context.Context, name string) (StartedDeviceLogin, error) {
	var started deviceLoginStarted
	if err := c.do(ctx, http.MethodPost, "/api/device-logins", deviceLoginName{Name: name}, &started); err != nil {
		return StartedDeviceLogin{}, err
	}
	return StartedDeviceLogin{
		Secret:       started.Secret,
		Code:         started.Code,
		Lifetime:     time.Duration(started.ExpiresSeconds) * time.Second,
		PollInterval: time.Duration(started.IntervalSeconds) * time.Second,
	}, nil
}

func (c *Client) CollectDeviceLogin(ctx context.Context, secret string) (deploykit.DeviceLoginResult, error) {
	var collected deviceLoginCollected
	if err := c.do(ctx, http.MethodPost, "/api/device-logins/collect", deviceLoginSecret{Secret: secret}, &collected); err != nil {
		return deploykit.DeviceLoginResult{}, err
	}
	switch {
	case collected.Status == deviceLoginPending:
		return deploykit.DeviceLoginResult{}, nil
	case collected.Status == deviceLoginApproved && collected.Token != nil && collected.Secret != "":
		return deploykit.DeviceLoginResult{Token: collected.Token, Secret: collected.Secret}, nil
	}
	return deploykit.DeviceLoginResult{}, c.errNotDeploykit()
}

func (c *Client) FindOrganizations(ctx context.Context) ([]*deploykit.Organization, error) {
	var found struct {
		Organizations []*deploykit.Organization `json:"organizations"`
	}
	err := c.do(ctx, http.MethodGet, "/api/organizations", nil, &found)
	return found.Organizations, err
}

func (c *Client) FindProviders(ctx context.Context) ([]deploykit.ProviderInfo, error) {
	var found struct {
		Providers []deploykit.ProviderInfo `json:"providers"`
	}
	err := c.do(ctx, http.MethodGet, "/api/providers", nil, &found)
	return found.Providers, err
}

func (c *Client) FindConnections(ctx context.Context, orgID deploykit.OrganizationID) ([]*deploykit.Connection, error) {
	var found struct {
		Connections []*deploykit.Connection `json:"connections"`
	}
	err := c.do(ctx, http.MethodGet, organizationPath(orgID)+"/connections", nil, &found)
	return found.Connections, err
}

func (c *Client) FindServerOptions(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ConnectionID) (*deploykit.ServerOptions, error) {
	var opts deploykit.ServerOptions
	if err := c.do(ctx, http.MethodGet, organizationPath(orgID)+"/connections/"+id.String()+"/server-options", nil, &opts); err != nil {
		return nil, err
	}
	return &opts, nil
}

func (c *Client) FindServers(ctx context.Context, orgID deploykit.OrganizationID) ([]*ServerResponse, error) {
	var found struct {
		Servers []*ServerResponse `json:"servers"`
	}
	if err := c.do(ctx, http.MethodGet, organizationPath(orgID)+"/servers", nil, &found); err != nil {
		return nil, err
	}
	for _, s := range found.Servers {
		if s == nil || !s.wellFormed() {
			return nil, c.errNotDeploykit()
		}
	}
	return found.Servers, nil
}

func (c *Client) FindServerByID(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*ServerResponse, error) {
	return c.doServer(ctx, http.MethodGet, serverPath(orgID, id), nil)
}

func (c *Client) CreateServer(ctx context.Context, orgID deploykit.OrganizationID, server CreateServerRequest) (*ServerResponse, error) {
	return c.doServer(ctx, http.MethodPost, organizationPath(orgID)+"/servers", server)
}

func (c *Client) DeleteServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*ServerResponse, error) {
	return c.doServer(ctx, http.MethodDelete, serverPath(orgID, id), nil)
}

func (c *Client) ForgetServer(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	return c.do(ctx, http.MethodPost, serverPath(orgID, id)+"/forget", nil, nil)
}

func (c *Client) ReissueJoin(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*ServerResponse, error) {
	return c.doServer(ctx, http.MethodPost, serverPath(orgID, id)+"/join", nil)
}

func (c *Client) UpgradeAgent(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) error {
	return c.doWithin(ctx, deploykit.AgentUpgradeTimeout, http.MethodPost, serverPath(orgID, id)+"/upgrade", nil, nil)
}

func (c *Client) FindAgentInfo(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) (*deploykit.AgentInfo, error) {
	var info deploykit.AgentInfo
	if err := c.do(ctx, http.MethodGet, serverPath(orgID, id)+"/agent", nil, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *Client) FindLiveMetrics(ctx context.Context, orgID deploykit.OrganizationID, id deploykit.ServerID) ([]*deploykit.ServerMetrics, error) {
	var found struct {
		Metrics []*deploykit.ServerMetrics `json:"metrics"`
	}
	err := c.do(ctx, http.MethodGet, serverPath(orgID, id)+"/metrics", nil, &found)
	return found.Metrics, err
}

func (c *Client) FindAgentRelease(ctx context.Context) (AgentRelease, error) {
	var release AgentRelease
	err := c.do(ctx, http.MethodGet, "/api/agent", nil, &release)
	return release, err
}

func organizationPath(id deploykit.OrganizationID) string {
	return "/api/organizations/" + id.String()
}

func serverPath(orgID deploykit.OrganizationID, id deploykit.ServerID) string {
	return organizationPath(orgID) + "/servers/" + id.String()
}

func (c *Client) doServer(ctx context.Context, method, path string, in any) (*ServerResponse, error) {
	var server ServerResponse
	if err := c.do(ctx, method, path, in, &server); err != nil {
		return nil, err
	}
	if !server.wellFormed() {
		return nil, c.errNotDeploykit()
	}
	return &server, nil
}

func (s *ServerResponse) wellFormed() bool {
	return s.Server != nil && !strings.ContainsFunc(s.Name, func(r rune) bool { return !unicode.IsPrint(r) })
}

const maxClientResponseBytes = 1 << 20

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return c.doWithin(ctx, clientTimeout, method, path, in, out)
}

func (c *Client) doWithin(ctx context.Context, timeout time.Duration, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeoutOr(ctx, timeout))
	defer cancel()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.url)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.client.Do(req)
	if errors.Is(err, http.ErrSchemeMismatch) || errors.As(err, &tls.RecordHeaderError{}) {
		return fmt.Errorf("%s doesn't answer over HTTPS. If it only has plain HTTP, write the address with http://", c.url)
	}
	if failed := (*url.Error)(nil); errors.As(err, &failed) {
		err = failed.Err
	}
	if err != nil {
		return &UnreachableError{URL: c.url, Err: err}
	}
	defer resp.Body.Close()
	respBody := io.LimitReader(resp.Body, maxClientResponseBytes)

	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return c.errRedirected(resp)
	case resp.StatusCode >= 400:
		return c.readError(resp, respBody)
	case out == nil:
		return nil
	}
	if err := json.NewDecoder(respBody).Decode(out); err != nil {
		return c.errNotDeploykit()
	}
	return nil
}

func (c *Client) errRedirected(resp *http.Response) error {
	location, err := resp.Location()
	if err != nil {
		return c.errNotDeploykit()
	}
	address := location.Scheme + "://" + location.Host
	if address == c.url {
		return c.errNotDeploykit()
	}
	return fmt.Errorf("%s redirects to another address. If that is your deploykit, use %q", c.url, address)
}

func (c *Client) readError(resp *http.Response, body io.Reader) error {
	var refusal errorResponse
	if err := json.NewDecoder(body).Decode(&refusal); err != nil || refusal.Error.Code == "" {
		if resp.StatusCode >= 500 {
			return fmt.Errorf("%s answered %s", c.url, resp.Status)
		}
		return c.errNotDeploykit()
	}
	e := &APIError{Code: refusal.Error.Code, Message: refusal.Error.Message}
	for _, field := range slices.Sorted(maps.Keys(refusal.Error.Fields)) {
		for _, problem := range refusal.Error.Fields[field] {
			e.Fields = append(e.Fields, APIFieldError{Field: field, Message: problem.Message})
		}
	}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		e.RetryAfter = time.Duration(seconds) * time.Second
	}
	return e
}

type APIFieldError struct {
	Field   string
	Message string
}

type APIError struct {
	Code       string
	Message    string
	Fields     []APIFieldError
	RetryAfter time.Duration
}

func (e *APIError) Error() string { return e.Message }

func APIErrorCode(err error) string {
	if e := (*APIError)(nil); errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func (c *Client) errNotDeploykit() error {
	return errors.New(c.url + " didn't answer the way deploykit does: check the address")
}
