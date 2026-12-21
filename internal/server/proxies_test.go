package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/camus-cms/camus/internal/config"
)

// With trusted_proxies, X-Forwarded-* headers are only believed from those proxies, and X-Forwarded-For is reduced to
// the client.
func TestForwardedHeadersOnlyFromTrustedProxies(t *testing.T) {
	cfg := &config.Config{TrustedProxies: []string{"10.0.0.0/8", "192.168.1.5", "fd00::/8"}}
	var seen http.Header
	handler := forwardedHeaders(true, cfg.TrustedProxyRanges(), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r.Header.Clone() }))
	call := func(remote string, xff ...string) http.Header {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-Host", "blog.test")
		r.Header.Set("X-Forwarded-Proto", "https")
		for _, value := range xff {
			r.Header.Add("X-Forwarded-For", value)
		}
		handler.ServeHTTP(httptest.NewRecorder(), r)
		return seen
	}

	// A client that reaches the port directly: nothing it claims survives.
	for _, remote := range []string{"203.0.113.9:4000", "[2001:db8::1]:4000", "garbage"} {
		if h := call(remote, "10.0.0.1"); h.Get("X-Forwarded-Host") != "" || h.Get("X-Forwarded-Proto") != "" || h.Get("X-Forwarded-For") != "" {
			t.Errorf("%s is no proxy, its headers must go: %v", remote, h)
		}
	}
	// Through a trusted proxy: the headers stay, X-Forwarded-For names the client.
	for name, tc := range map[string]struct {
		remote string
		xff    []string
		want   string
	}{
		"one proxy":                         {"10.0.0.7:5000", []string{"198.51.100.4"}, "198.51.100.4"},
		"client forges an address in front": {"10.0.0.7:5000", []string{"1.2.3.4, 198.51.100.4"}, "198.51.100.4"},
		"chain of proxies":                  {"10.0.0.7:5000", []string{"198.51.100.4, 192.168.1.5", "10.9.9.9"}, "198.51.100.4"},
		"single address as a proxy":         {"192.168.1.5:80", []string{"198.51.100.4"}, "198.51.100.4"},
		"IPv6 and IPv4-mapped":              {"[fd00::1]:80", []string{"[2001:db8::7]:1234", "::ffff:10.1.1.1"}, "2001:db8::7"},
		"only proxies":                      {"10.0.0.7:5000", []string{"10.0.0.2, 10.0.0.3"}, "10.0.0.2"},
		"not an address":                    {"10.0.0.7:5000", []string{"198.51.100.4, unknown"}, "unknown"},
	} {
		h := call(tc.remote, tc.xff...)
		if got := h.Values("X-Forwarded-For"); len(got) != 1 || got[0] != tc.want || h.Get("X-Forwarded-Host") != "blog.test" {
			t.Errorf("%s: X-Forwarded-For %v, want %q (headers %v)", name, got, tc.want, h)
		}
	}
	if h := call("10.0.0.7:5000"); h.Get("X-Forwarded-For") != "" {
		t.Errorf("no X-Forwarded-For stays none: %v", h)
	}

	// Without a list, or without trust_forwarded_host, requests pass unchanged (the readers decide by the flag).
	for _, unchanged := range []http.Handler{
		forwardedHeaders(true, nil, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r.Header.Clone() })),
		forwardedHeaders(false, cfg.TrustedProxyRanges(), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r.Header.Clone() })),
	} {
		handler = unchanged
		if h := call("203.0.113.9:4000", "1.2.3.4"); h.Get("X-Forwarded-For") != "1.2.3.4" || h.Get("X-Forwarded-Host") != "blog.test" {
			t.Errorf("unchanged: %v", h)
		}
	}
}
