package http

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/deploykitdev/deploykit"
)

type Client struct {
	client *http.Client
	url    string
	token  string

	AllowPublicHTTP bool
}

func NewClient(url, token string) *Client {
	c := &Client{url: url, token: token}
	c.client = &http.Client{
		Timeout:   30 * time.Second,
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
		transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: c.checkPlainHTTP}).DialContext
	}
	return transport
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
	return fmt.Sprintf("plain HTTP to %s, a public address, would send your token in the clear", e.Addr)
}

type UnreachableError struct {
	URL string
	Err error
}

func (e *UnreachableError) Error() string { return "can't reach " + e.URL + ": " + e.Reason() }

func (e *UnreachableError) Unwrap() error { return e.Err }

func (e *UnreachableError) Reason() string {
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

const maxClientResponseBytes = 1 << 20

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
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
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		e.RetryAfter = time.Duration(seconds) * time.Second
	}
	return e
}

type APIError struct {
	Code       string
	Message    string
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
