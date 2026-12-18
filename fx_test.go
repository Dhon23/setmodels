package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func fakeFrankfurter(rate float64, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"amount":1.0,"base":"USD","date":"2026-12-15","rates":{"IDR":%v}}`, rate)
	}))
}

func TestFXRateCachesWithinTTL(t *testing.T) {
	var calls atomic.Int32
	srv := fakeFrankfurter(18416, &calls)
	defer srv.Close()

	c := &fxClient{cache: map[string]fxRate{}, ttl: time.Hour, urlFmt: srv.URL + "?base=%s&symbols=%s"}
	for i := 0; i < 3; i++ {
		r, err := c.Rate("USD", "IDR")
		if err != nil {
			t.Fatalf("Rate #%d: %v", i, err)
		}
		if r.Rate != 18416 || r.Date != "2026-12-15" {
			t.Fatalf("Rate #%d = %+v", i, r)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream calls = %d, want 1 (TTL cache)", got)
	}

	c.mu.Lock()
	e := c.cache["USD>IDR"]
	e.FetchedAt = time.Now().Add(-2 * time.Hour)
	c.cache["USD>IDR"] = e
	c.mu.Unlock()
	if _, err := c.Rate("USD", "IDR"); err != nil {
		t.Fatalf("Rate after expiry: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("upstream calls after expiry = %d, want 2", got)
	}
}

func TestFXRateServesStaleOnFetchFailure(t *testing.T) {
	var calls atomic.Int32
	srv := fakeFrankfurter(18000, &calls)
	c := &fxClient{cache: map[string]fxRate{}, ttl: time.Hour, urlFmt: srv.URL + "?base=%s&symbols=%s"}
	if _, err := c.Rate("USD", "IDR"); err != nil {
		t.Fatalf("seed Rate: %v", err)
	}
	srv.Close()

	c.mu.Lock()
	e := c.cache["USD>IDR"]
	e.FetchedAt = time.Now().Add(-2 * time.Hour)
	c.cache["USD>IDR"] = e
	c.mu.Unlock()

	r, err := c.Rate("USD", "IDR")
	if err != nil {
		t.Fatalf("stale fallback errored: %v", err)
	}
	if r.Rate != 18000 || !r.Stale {
		t.Fatalf("stale fallback = %+v, want rate 18000 stale=true", r)
	}
}

func TestFXForModelConvertsIDRAndPassesUSD(t *testing.T) {
	var calls atomic.Int32
	srv := fakeFrankfurter(20000, &calls)
	defer srv.Close()
	old := defaultFX
	defaultFX = &fxClient{cache: map[string]fxRate{}, ttl: time.Hour, urlFmt: srv.URL + "?base=%s&symbols=%s"}
	defer func() { defaultFX = old }()

	f := func(v float64) *float64 { return &v }
	mk := func(cur string) modelInfo {
		return modelInfo{ID: "m", Pricing: &struct {
			Input     *float64 `json:"input,omitempty"`
			Output    *float64 `json:"output,omitempty"`
			CacheRead *float64 `json:"cache_read,omitempty"`
			Currency  string   `json:"currency,omitempty"`
			Free      bool     `json:"free,omitempty"`
			Unit      string   `json:"unit,omitempty"`
		}{Input: f(3250000000), Output: f(6000000000), Currency: cur}}
	}

	idr := fxForModel(mk("IDR"))
	if idr == nil || idr.Input == nil || idr.Output == nil {
		t.Fatalf("IDR conversion = %+v, want USD amounts", idr)
	}
	if *idr.Input != 0.1625 {
		t.Fatalf("IDR input converted = %v, want 162500", *idr.Input)
	}
	if *idr.Output != 0.3 {
		t.Fatalf("IDR output converted = %v, want 300000", *idr.Output)
	}
	if idr.Currency != "USD" {
		t.Fatalf("converted currency = %q, want USD", idr.Currency)
	}

	usd := fxForModel(mk("USD"))
	if usd == nil || usd.Input == nil || *usd.Input != 3250000000 {
		t.Fatalf("USD passthrough = %+v", usd)
	}

	if eur := fxForModel(mk("EUR")); eur != nil {
		t.Fatalf("EUR should be omitted, got %+v", eur)
	}
	if none := fxForModel(modelInfo{ID: "x"}); none != nil {
		t.Fatalf("no pricing should be nil, got %+v", none)
	}
}
