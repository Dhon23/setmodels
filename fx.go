package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type fxRate struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Rate      float64   `json:"rate"`
	Date      string    `json:"date"`
	FetchedAt time.Time `json:"fetchedAt"`
	Stale     bool      `json:"stale,omitempty"`
}

type fxClient struct {
	mu     sync.Mutex
	cache  map[string]fxRate
	ttl    time.Duration
	urlFmt string
}

var defaultFX = &fxClient{cache: map[string]fxRate{}, ttl: 24 * time.Hour,
	urlFmt: "https://api.frankfurter.dev/v1/latest?base=%s&symbols=%s"}

const fxFetchTimeout = 6 * time.Second

var errInvalidCurrency = fmt.Errorf("invalid currency code")

func validCurrencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func (c *fxClient) Rate(from, to string) (fxRate, error) {
	from, to = strings.ToUpper(from), strings.ToUpper(to)
	if !validCurrencyCode(from) || !validCurrencyCode(to) {
		return fxRate{}, fmt.Errorf("%w: %s>%s", errInvalidCurrency, from, to)
	}
	from, to = strings.ToUpper(from), strings.ToUpper(to)
	if from == to {
		return fxRate{From: from, To: to, Rate: 1}, nil
	}
	key := from + ">" + to
	c.mu.Lock()
	if r, ok := c.cache[key]; ok && time.Since(r.FetchedAt) < c.ttl {
		c.mu.Unlock()
		return r, nil
	}
	stale, haveStale := c.cache[key]
	c.mu.Unlock()

	r, err := c.fetch(from, to)
	if err != nil {
		if haveStale {
			stale.Stale = true
			return stale, nil
		}
		return fxRate{}, err
	}
	c.mu.Lock()
	c.cache[key] = r
	c.mu.Unlock()
	return r, nil
}

func (c *fxClient) fetch(from, to string) (fxRate, error) {
	u := fmt.Sprintf(c.urlFmt, url.QueryEscape(from), url.QueryEscape(to))
	ctx, cancel := context.WithTimeout(context.Background(), fxFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fxRate{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fxRate{}, fmt.Errorf("fx fetch %s>%s: %w", from, to, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fxRate{}, fmt.Errorf("fx fetch %s>%s: HTTP %d", from, to, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fxRate{}, err
	}
	var env struct {
		Base  string             `json:"base"`
		Date  string             `json:"date"`
		Rates map[string]float64 `json:"rates"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fxRate{}, fmt.Errorf("fx decode %s>%s: %w", from, to, err)
	}
	rate, ok := env.Rates[to]
	if !ok || rate <= 0 {
		return fxRate{}, fmt.Errorf("fx: no %s rate in Frankfurter response", to)
	}
	return fxRate{From: from, To: to, Rate: rate, Date: env.Date, FetchedAt: time.Now()}, nil
}

const kenariMicroIDR = 1e6

func roundUSD(v float64) float64 {
	return float64(int64(v*1e6+0.5)) / 1e6
}

func convertIDRtoUSD(amountIDR float64) (float64, bool) {
	r, err := defaultFX.Rate("USD", "IDR")
	if err != nil || r.Rate <= 0 {
		return 0, false
	}
	return roundUSD(amountIDR / r.Rate), true
}

type fxPricing struct {
	Input     *float64 `json:"input,omitempty"`
	Output    *float64 `json:"output,omitempty"`
	CacheRead *float64 `json:"cache_read,omitempty"`
	Currency  string   `json:"currency,omitempty"`
	Free      bool     `json:"free,omitempty"`
	Unit      string   `json:"unit,omitempty"`
}

func fxForModel(m modelInfo) *fxPricing {
	if m.Pricing == nil {
		return nil
	}
	switch strings.ToUpper(m.Pricing.Currency) {
	case "USD":
		return &fxPricing{
			Input: m.Pricing.Input, Output: m.Pricing.Output, CacheRead: m.Pricing.CacheRead,
			Currency: m.Pricing.Currency, Free: m.Pricing.Free, Unit: m.Pricing.Unit,
		}
	case "IDR":
		out := &fxPricing{Currency: "USD", Free: m.Pricing.Free}
		if m.Pricing.Input != nil {
			if v, ok := convertIDRtoUSD(*m.Pricing.Input / kenariMicroIDR); ok {
				out.Input = &v
			}
		}
		if m.Pricing.Output != nil {
			if v, ok := convertIDRtoUSD(*m.Pricing.Output / kenariMicroIDR); ok {
				out.Output = &v
			}
		}
		if out.Input == nil && out.Output == nil {
			return nil
		}
		return out
	default:
		return nil
	}
}
