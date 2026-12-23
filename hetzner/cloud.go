package hetzner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/deploykitdev/deploykit"
)

var _ deploykit.ServerCloud = (*Cloud)(nil)

// Cloud is a Hetzner Cloud project, as one API token reaches it.
type Cloud struct {
	provider *Provider
	token    string
}

// Verify can't tell a read-only token from one that can write: the API
// has no way to ask without making something.
func (c *Cloud) Verify(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/servers?per_page=1", nil, nil)
}

// maxResponseLen bounds the response bodies read, far above a full page
// of the largest listing.
const maxResponseLen = 4 << 20

// do sends a request with in, if not nil, as its JSON body, and decodes
// the response's into out, if not nil.
func (c *Cloud) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("hetzner: %s %s: encode request: %w", method, path, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.provider.BaseURL+path, body)
	if err != nil {
		return fmt.Errorf("hetzner: %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.provider.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("hetzner: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseLen+1))
	if err != nil {
		return fmt.Errorf("hetzner: %s %s: read response: %w", method, path, err)
	}
	if len(data) > maxResponseLen {
		return fmt.Errorf("hetzner: %s %s: response over %d bytes", method, path, maxResponseLen)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return responseError(method, path, resp, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("hetzner: %s %s: decode response: %w", method, path, err)
	}
	return nil
}

// maxPages bounds a listing, so an API that always offers another page
// can't keep a caller listing forever.
const maxPages = 100

// list returns every item of a paginated listing at path, whose items
// are in the response's key, such as "servers".
func list[T any](ctx context.Context, c *Cloud, path, key string, query url.Values) ([]T, error) {
	query.Set("per_page", "50")
	var all []T
	for page := 1; page != 0; {
		if page > maxPages {
			return nil, fmt.Errorf("hetzner: GET %s: more than %d pages", path, maxPages)
		}
		query.Set("page", strconv.Itoa(page))
		var resp map[string]json.RawMessage
		if err := c.do(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		raw, ok := resp[key]
		if !ok {
			return nil, fmt.Errorf("hetzner: GET %s: response has no %q", path, key)
		}
		var items []T
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("hetzner: GET %s: decode %s: %w", path, key, err)
		}
		all = append(all, items...)

		next, err := nextPage(resp["meta"])
		if err != nil {
			return nil, fmt.Errorf("hetzner: GET %s: %w", path, err)
		}
		if next != 0 && next <= page {
			return nil, fmt.Errorf("hetzner: GET %s: page %d says the next is %d", path, page, next)
		}
		page = next
	}
	return all, nil
}

// nextPage returns the next page meta names, or 0 for none.
func nextPage(meta json.RawMessage) (int, error) {
	if meta == nil {
		return 0, nil
	}
	var m struct {
		Pagination struct {
			NextPage *int `json:"next_page"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(meta, &m); err != nil {
		return 0, fmt.Errorf("decode meta: %w", err)
	}
	if m.Pagination.NextPage == nil {
		return 0, nil
	}
	return *m.Pagination.NextPage, nil
}
