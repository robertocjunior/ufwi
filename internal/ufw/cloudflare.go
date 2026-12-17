package ufw

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Cloudflare publishes its proxy address ranges at these URLs.
var CloudflareURLs = []string{
	"https://www.cloudflare.com/ips-v4",
	"https://www.cloudflare.com/ips-v6",
}

// Fetcher downloads a small text resource (injection point for tests).
type Fetcher func(ctx context.Context, url string) ([]byte, error)

const (
	maxRangesBody = 64 << 10
	maxRanges     = 256
)

// NewHTTPFetcher returns a Fetcher that only accepts HTTPS and caps the body.
func NewHTTPFetcher() Fetcher {
	client := &http.Client{Timeout: 15 * time.Second}
	return func(ctx context.Context, url string) ([]byte, error) {
		if !strings.HasPrefix(url, "https://") {
			return nil, errors.New("ufw: refusing non-HTTPS URL")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "ufwi")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxRangesBody+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxRangesBody {
			return nil, errors.New("ufw: response too large")
		}
		return b, nil
	}
}

// ErrNoRanges means the downloaded lists held no valid prefix.
var ErrNoRanges = errors.New("ufw: no address ranges")

// CloudflareRanges downloads and validates Cloudflare's address ranges.
func (c *Client) CloudflareRanges(ctx context.Context) ([]netip.Prefix, error) {
	if c.Fetcher == nil {
		return nil, errors.New("ufw: no fetcher")
	}
	var out []netip.Prefix
	seen := map[netip.Prefix]bool{}
	for _, u := range CloudflareURLs {
		b, err := c.Fetcher(ctx, u)
		if err != nil {
			return nil, err
		}
		ps, err := ParseRanges(string(b))
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if !seen[p] && len(out) < maxRanges {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return nil, ErrNoRanges
	}
	return out, nil
}

// ParseRanges reads one CIDR prefix per line. Any line that is not a valid,
// non-default prefix rejects the whole list (a tampered list must not open
// the firewall to unexpected addresses).
func ParseRanges(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		p, err := netip.ParsePrefix(l)
		if err != nil || p.Bits() < 8 || p.Addr().Zone() != "" {
			return nil, fmt.Errorf("ufw: invalid address range %q", truncate(l, 64))
		}
		out = append(out, p.Masked())
		if len(out) > maxRanges {
			return nil, errors.New("ufw: too many address ranges")
		}
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
