package server

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// forwardedHeaders makes the X-Forwarded-* headers trustworthy before anything reads them: the site comes from
// X-Forwarded-Host, "https" from X-Forwarded-Proto (secure cookies, redirects), and the client address of the login
// throttle from X-Forwarded-For. A client that reaches the port directly could otherwise send them itself: choose any
// site for a cache in front of us, or escape the throttle with a new address on every attempt.
//
// With a list of trusted proxies, the headers of every other peer are removed, and X-Forwarded-For is reduced to the
// client: the nearest address, read from the right, that is not one of the proxies (so a chain of several proxies does
// not make every visitor the same address, and what a client wrote at the start of the header does not count). Without
// a list (or without trust_forwarded_host) the requests pass unchanged.
func forwardedHeaders(trust bool, proxies []netip.Prefix, next http.Handler) http.Handler {
	if !trust || len(proxies) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isProxy(proxies, peerAddress(r.RemoteAddr)) {
			r.Header.Del("X-Forwarded-For")
			r.Header.Del("X-Forwarded-Host")
			r.Header.Del("X-Forwarded-Proto")
		} else if client := nearestClient(proxies, r.Header.Values("X-Forwarded-For")); client != "" {
			r.Header.Set("X-Forwarded-For", client)
		}
		next.ServeHTTP(w, r)
	})
}

// peerAddress returns the address of the direct peer ("10.0.0.7:51234" → 10.0.0.7), or the zero address.
func peerAddress(remoteAddr string) netip.Addr {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	addr, _ := netip.ParseAddr(host)
	return addr.Unmap()
}

func isProxy(proxies []netip.Prefix, addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range proxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// nearestClient walks the X-Forwarded-For entries from the right (each proxy appends the address it saw) and returns
// the first one that is not a trusted proxy; if all of them are, the leftmost. An entry that is not an address ends the
// walk: it is what the client claims.
func nearestClient(proxies []netip.Prefix, values []string) string {
	var entries []string
	for _, value := range values {
		for _, entry := range strings.Split(value, ",") {
			if entry = strings.TrimSpace(entry); entry != "" {
				entries = append(entries, entry)
			}
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		addr := peerAddress(strings.Trim(entries[i], "[]"))
		if !addr.IsValid() {
			if port, err := netip.ParseAddrPort(entries[i]); err == nil {
				addr = port.Addr().Unmap()
			}
		}
		if i == 0 || !isProxy(proxies, addr) {
			if addr.IsValid() {
				return addr.String()
			}
			return entries[i]
		}
	}
	return ""
}
