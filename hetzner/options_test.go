package hetzner_test

import (
	"net/http"
	"reflect"
	"sync"
	"testing"

	"github.com/deploykitdev/deploykit"
)

const locationsJSON = `{
  "locations": [
    {"id": 1, "name": "fsn1", "description": "Falkenstein DC Park 1", "country": "DE", "city": "Falkenstein", "latitude": 50.47612, "longitude": 12.370071, "network_zone": "eu-central"},
    {"id": 2, "name": "nbg1", "description": "Nuremberg DC Park 1", "country": "DE", "city": "Nuremberg", "latitude": 49.452102, "longitude": 11.076665, "network_zone": "eu-central"},
    {"id": 3, "name": "hel1", "description": "Helsinki DC Park 1", "country": "FI", "city": "Helsinki", "latitude": 60.169855, "longitude": 24.938379, "network_zone": "eu-central"},
    {"id": 4, "name": "ash", "description": "Ashburn, VA", "country": "US", "city": "Ashburn, VA", "latitude": 39.045821, "longitude": -77.487073, "network_zone": "us-east"}
  ],
  "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 4}}
}`

// The first page of server types: cax11 is arm, sold out in hel1; cpx11
// is deprecated everywhere; cx23 has no price in ash.
const serverTypesPage1JSON = `{
  "server_types": [
    {
      "id": 45, "name": "cax11", "description": "CAX11", "category": "cost_optimized",
      "cores": 2, "memory": 4, "disk": 40, "storage_type": "local", "cpu_type": "shared", "architecture": "arm",
      "deprecation": null,
      "prices": [
        {"location": "fsn1", "price_hourly": {"net": "0.0062000000", "gross": "0.0073780000000000"}, "price_monthly": {"net": "3.7900000000", "gross": "4.5101000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}},
        {"location": "nbg1", "price_hourly": {"net": "0.0062000000", "gross": "0.0073780000000000"}, "price_monthly": {"net": "3.7900000000", "gross": "4.5101000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}},
        {"location": "hel1", "price_hourly": {"net": "0.0062000000", "gross": "0.0073780000000000"}, "price_monthly": {"net": "3.7900000000", "gross": "4.5101000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}}
      ],
      "locations": [
        {"id": 1, "name": "fsn1", "deprecation": null, "available": true, "recommended": true},
        {"id": 2, "name": "nbg1", "deprecation": null, "available": true, "recommended": false},
        {"id": 3, "name": "hel1", "deprecation": null, "available": false, "recommended": false}
      ]
    },
    {
      "id": 22, "name": "cpx11", "description": "CPX 11", "category": "regular_purpose",
      "cores": 2, "memory": 2, "disk": 40, "storage_type": "local", "cpu_type": "shared", "architecture": "x86",
      "prices": [
        {"location": "fsn1", "price_hourly": {"net": "0.0070000000", "gross": "0.0083300000000000"}, "price_monthly": {"net": "4.3500000000", "gross": "5.1765000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}}
      ],
      "locations": [
        {"id": 1, "name": "fsn1", "deprecation": {"announced": "2025-10-16T06:00:00Z", "unavailable_after": "2026-01-01T00:00:00Z"}, "available": false, "recommended": false}
      ]
    }
  ],
  "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": 2, "last_page": 2, "total_entries": 5}}
}`

// The second page: ccx13 is deprecated by the old top-level field.
const serverTypesPage2JSON = `{
  "server_types": [
    {
      "id": 109, "name": "cpx22", "description": "CPX22", "category": "regular_purpose",
      "cores": 3, "memory": 4, "disk": 80, "storage_type": "local", "cpu_type": "shared", "architecture": "x86",
      "prices": [
        {"location": "fsn1", "price_hourly": {"net": "0.0060000000", "gross": "0.0071400000000000"}, "price_monthly": {"net": "3.4900000000", "gross": "4.1531000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}},
        {"location": "ash", "price_hourly": {"net": "0.0090000000", "gross": "0.0107100000000000"}, "price_monthly": {"net": "5.0000000000", "gross": "5.9500000000000000"}, "included_traffic": 1099511627776, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}}
      ],
      "locations": [
        {"id": 1, "name": "fsn1", "deprecation": null, "available": true, "recommended": true},
        {"id": 4, "name": "ash", "deprecation": null, "available": true, "recommended": true}
      ]
    },
    {
      "id": 114, "name": "cx23", "description": "CX23", "category": "cost_optimized",
      "cores": 2, "memory": 4, "disk": 40, "storage_type": "local", "cpu_type": "shared", "architecture": "x86",
      "prices": [
        {"location": "fsn1", "price_hourly": {"net": "0.0060000000", "gross": "0.0071400000000000"}, "price_monthly": {"net": "3.4900000000", "gross": "4.1531000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}},
        {"location": "nbg1", "price_hourly": {"net": "0.0060000000", "gross": "0.0071400000000000"}, "price_monthly": {"net": "3.4900000000", "gross": "4.1531000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}}
      ],
      "locations": [
        {"id": 1, "name": "fsn1", "deprecation": null, "available": true, "recommended": true},
        {"id": 2, "name": "nbg1", "deprecation": null, "available": true, "recommended": true},
        {"id": 4, "name": "ash", "deprecation": null, "available": true, "recommended": false}
      ]
    },
    {
      "id": 96, "name": "ccx13", "description": "CCX13 Dedicated CPU", "category": "general_purpose",
      "cores": 2, "memory": 8, "disk": 80, "storage_type": "local", "cpu_type": "dedicated", "architecture": "x86",
      "deprecation": {"announced": "2026-03-01T00:00:00Z", "unavailable_after": "2026-06-01T00:00:00Z"},
      "prices": [
        {"location": "fsn1", "price_hourly": {"net": "0.0200000000", "gross": "0.0238000000000000"}, "price_monthly": {"net": "12.4900000000", "gross": "14.8631000000000000"}, "included_traffic": 21990232555520, "price_per_tb_traffic": {"net": "1.0000000000", "gross": "1.1900000000000000"}}
      ],
      "locations": [
        {"id": 1, "name": "fsn1", "deprecation": null, "available": true, "recommended": true}
      ]
    }
  ],
  "meta": {"pagination": {"page": 2, "per_page": 50, "previous_page": 1, "next_page": null, "last_page": 2, "total_entries": 5}}
}`

const pricingJSON = `{
  "pricing": {
    "currency": "EUR",
    "vat_rate": "19.00",
    "primary_ips": [{"type": "ipv4", "prices": [{"location": "fsn1", "price_hourly": {"net": "0.0008000000", "gross": "0.0009520000000000"}, "price_monthly": {"net": "0.5000000000", "gross": "0.5950000000000000"}}]}],
    "server_types": []
  }
}`

func TestCloud_ServerOptions(t *testing.T) {
	t.Parallel()

	t.Run("OK", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/locations", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, locationsJSON)
		})
		var mu sync.Mutex
		var pages []string
		mux.HandleFunc("GET /v1/server_types", func(w http.ResponseWriter, r *http.Request) {
			if got, want := r.URL.Query().Get("per_page"), "50"; got != want {
				t.Errorf("per_page=%q, want %q", got, want)
			}
			page := r.URL.Query().Get("page")
			mu.Lock()
			pages = append(pages, page)
			mu.Unlock()
			switch page {
			case "1":
				writeJSON(w, http.StatusOK, serverTypesPage1JSON)
			case "2":
				writeJSON(w, http.StatusOK, serverTypesPage2JSON)
			default:
				t.Errorf("page=%q", page)
			}
		})
		mux.HandleFunc("GET /v1/pricing", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, pricingJSON)
		})

		opts, err := mustConnect(t, mux).ServerOptions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if got, want := pages, []string{"1", "2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("pages=%v, want %v", got, want)
		}
		if got, want := opts.Currency, "EUR"; got != want {
			t.Errorf("Currency=%q, want %q", got, want)
		}
		wantRegions := []deploykit.Region{
			{ID: "fsn1", Name: "Falkenstein", Country: "DE"},
			{ID: "nbg1", Name: "Nuremberg", Country: "DE"},
			{ID: "hel1", Name: "Helsinki", Country: "FI"},
			{ID: "ash", Name: "Ashburn, VA", Country: "US"},
		}
		if !reflect.DeepEqual(opts.Regions, wantRegions) {
			t.Errorf("Regions=%+v, want %+v", opts.Regions, wantRegions)
		}
		// The fixture prices an IPv4 address at 0.50 in fsn1 only, so fsn1's
		// prices include it.
		wantSizes := []deploykit.Size{
			{ID: "cax11", Arch: "arm64", CPUs: 2, MemoryMB: 4096, DiskGB: 40, Regions: []deploykit.SizeRegion{
				{Region: "fsn1", MonthlyPrice: "4.29"},
				{Region: "nbg1", MonthlyPrice: "3.79"},
				{Region: "hel1", MonthlyPrice: "3.79", SoldOut: true},
			}},
			{ID: "cpx22", Arch: "amd64", CPUs: 3, MemoryMB: 4096, DiskGB: 80, Regions: []deploykit.SizeRegion{
				{Region: "fsn1", MonthlyPrice: "3.99"},
				{Region: "ash", MonthlyPrice: "5"},
			}},
			{ID: "cx23", Arch: "amd64", CPUs: 2, MemoryMB: 4096, DiskGB: 40, Regions: []deploykit.SizeRegion{
				{Region: "fsn1", MonthlyPrice: "3.99"},
				{Region: "nbg1", MonthlyPrice: "3.49"},
			}},
		}
		if !reflect.DeepEqual(opts.Sizes, wantSizes) {
			t.Errorf("Sizes=%+v\nwant %+v", opts.Sizes, wantSizes)
		}
		if sr, ok := opts.Size("cax11", "hel1"); !ok || !sr.SoldOut {
			t.Error("cax11 isn't sold out in hel1, where it is unavailable")
		}
	})

	t.Run("ErrNotDecimal", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/locations", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, locationsJSON)
		})
		mux.HandleFunc("GET /v1/server_types", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"server_types": [{"id": 114, "name": "cx23", "cores": 2, "memory": 4, "disk": 40, "architecture": "x86",
				"prices": [{"location": "fsn1", "price_monthly": {"net": "3,49", "gross": "4,15"}}],
				"locations": [{"id": 1, "name": "fsn1", "deprecation": null, "available": true, "recommended": true}]}],
				"meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": null, "last_page": 1, "total_entries": 1}}}`)
		})
		mux.HandleFunc("GET /v1/pricing", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, pricingJSON)
		})
		if _, err := mustConnect(t, mux).ServerOptions(t.Context()); err == nil {
			t.Fatal("expected an error for a price that isn't a decimal")
		}
	})

	t.Run("ErrPageLoop", func(t *testing.T) {
		t.Parallel()
		mux := http.NewServeMux()
		mux.HandleFunc("GET /v1/locations", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, `{"locations": [], "meta": {"pagination": {"page": 1, "per_page": 50, "previous_page": null, "next_page": 1, "last_page": null, "total_entries": null}}}`)
		})
		if _, err := mustConnect(t, mux).ServerOptions(t.Context()); err == nil {
			t.Fatal("expected an error for a page that names itself as the next")
		}
	})
}
