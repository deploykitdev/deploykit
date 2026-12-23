package hetzner

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"github.com/deploykitdev/deploykit"
)

type location struct {
	Name    string `json:"name"`
	City    string `json:"city"`
	Country string `json:"country"`
}

type price struct {
	Location     string `json:"location"`
	PriceMonthly struct {
		Net string `json:"net"`
	} `json:"price_monthly"`
}

type serverType struct {
	Name         string  `json:"name"`
	Architecture string  `json:"architecture"`
	Cores        float64 `json:"cores"`
	Memory       float64 `json:"memory"` // GiB
	Disk         float64 `json:"disk"`   // GB

	// Deprecation is deprecated in favour of each location's, and is
	// still honoured while the API sends it.
	Deprecation *struct{} `json:"deprecation"`

	Prices []price `json:"prices"`

	// Locations are the only ones the type is made in, unless deprecated
	// there; one that isn't available is sold out for now.
	Locations []struct {
		Name        string    `json:"name"`
		Deprecation *struct{} `json:"deprecation"`
		Available   *bool     `json:"available"`
	} `json:"locations"`
}

func (c *Cloud) ServerOptions(ctx context.Context) (*deploykit.ServerOptions, error) {
	locations, err := list[location](ctx, c, "/locations", "locations", url.Values{})
	if err != nil {
		return nil, err
	}
	types, err := list[serverType](ctx, c, "/server_types", "server_types", url.Values{})
	if err != nil {
		return nil, err
	}
	var pricing struct {
		Pricing struct {
			Currency   string `json:"currency"`
			PrimaryIPs []struct {
				Type   string  `json:"type"`
				Prices []price `json:"prices"`
			} `json:"primary_ips"`
		} `json:"pricing"`
	}
	if err := c.do(ctx, http.MethodGet, "/pricing", nil, &pricing); err != nil {
		return nil, err
	}

	opts := &deploykit.ServerOptions{
		Regions:  make([]deploykit.Region, len(locations)),
		Sizes:    []deploykit.Size{},
		Currency: pricing.Pricing.Currency,
	}
	for i, l := range locations {
		opts.Regions[i] = deploykit.Region{ID: l.Name, Name: l.City, Country: l.Country}
	}
	// Every server gets a public IPv4 address, which Hetzner bills
	// apart from the server type.
	var ipv4 []price
	for _, ip := range pricing.Pricing.PrimaryIPs {
		if ip.Type == "ipv4" {
			ipv4 = ip.Prices
		}
	}
	for _, t := range types {
		size, err := t.size(locations, ipv4)
		if err != nil {
			return nil, err
		}
		if len(size.Regions) > 0 {
			opts.Sizes = append(opts.Sizes, size)
		}
	}
	return opts, nil
}

// size returns t as a size offered in the locations, in their order, each
// priced with the IPv4 address's price in its location added. A type that
// isn't made in any of them, or isn't for amd64 or arm64, has no Regions.
func (t *serverType) size(locations []location, ipv4 []price) (deploykit.Size, error) {
	size := deploykit.Size{
		ID:       t.Name,
		CPUs:     int(t.Cores),
		MemoryMB: int(math.Round(t.Memory * 1024)),
		DiskGB:   int(t.Disk),
		Regions:  []deploykit.SizeRegion{},
	}
	switch t.Architecture {
	case "x86":
		size.Arch = "amd64"
	case "arm":
		size.Arch = "arm64"
	default:
		return size, nil
	}
	if t.Deprecation != nil {
		return size, nil
	}

	for _, l := range locations {
		made, soldOut := t.madeIn(l.Name)
		if !made {
			continue
		}
		price, ok, err := monthlyPrice(t.Prices, l.Name)
		if err != nil {
			return size, fmt.Errorf("hetzner: server type %s: %w", t.Name, err)
		}
		if !ok {
			continue
		}
		ip, ok, err := monthlyPrice(ipv4, l.Name)
		if err != nil {
			return size, fmt.Errorf("hetzner: IPv4 address: %w", err)
		}
		if ok {
			price = addDecimals(price, ip)
		}
		size.Regions = append(size.Regions, deploykit.SizeRegion{Region: l.Name, MonthlyPrice: price, SoldOut: soldOut})
	}
	return size, nil
}

func (t *serverType) madeIn(location string) (made, soldOut bool) {
	for _, l := range t.Locations {
		if l.Name == location {
			return l.Deprecation == nil, l.Available != nil && !*l.Available
		}
	}
	return false, false
}

// monthlyPrice returns the net monthly price in location, trimmed of
// trailing zeros: "4.5100000000" is "4.51". Returns false if prices have
// none there.
func monthlyPrice(prices []price, location string) (string, bool, error) {
	for _, p := range prices {
		if p.Location != location {
			continue
		}
		s, ok := trimDecimal(p.PriceMonthly.Net)
		if !ok {
			return "", false, fmt.Errorf("price %q in %s isn't a decimal", p.PriceMonthly.Net, location)
		}
		return s, true, nil
	}
	return "", false, nil
}

// addDecimals adds two decimals trimDecimal accepted, exactly.
func addDecimals(a, b string) string {
	x, _ := new(big.Rat).SetString(a)
	y, _ := new(big.Rat).SetString(b)
	s, _ := trimDecimal(new(big.Rat).Add(x, y).FloatString(10))
	return s
}

func trimDecimal(s string) (string, bool) {
	whole, frac, hasFrac := strings.Cut(s, ".")
	if !isDigits(whole) || hasFrac && !isDigits(frac) {
		return "", false
	}
	frac = strings.TrimRight(frac, "0")
	if frac == "" {
		return whole, true
	}
	return whole + "." + frac, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
