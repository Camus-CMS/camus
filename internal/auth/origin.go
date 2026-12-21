package auth

import (
	"net/http"
	"net/url"
	"strings"
)

// SameOrigin protects writing requests against cross-site request forgery (the login itself too: otherwise somebody
// could be logged into a foreign account). Browsers send "Sec-Fetch-Site"; if it is missing (curl, older browsers), the
// Origin header counts, and with neither it is not a browser request.
func SameOrigin(r *http.Request, trustForwardedHost bool) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		o := r.Header.Get("Origin")
		if o == "" {
			return true
		}
		parsed, err := url.Parse(o)
		if err != nil || o == "null" {
			return false
		}
		host := r.Host
		if trustForwardedHost {
			if xf := r.Header.Get("X-Forwarded-Host"); xf != "" {
				host, _, _ = strings.Cut(xf, ",")
			}
		}
		return strings.EqualFold(parsed.Host, strings.TrimSpace(host))
	}
	return false // same-site, cross-site
}

// IsLocalPath reports whether target is an address on this host ("/path?x") that every browser reads the same way:
// never "//host" or "https://…", and without a backslash or a control character. Browsers read a backslash as "/" and
// drop tabs and line breaks from an address, so "/\t/evil.example" would take the visitor to "//evil.example".
func IsLocalPath(target string) bool {
	if target == "" || len(target) > 2048 || target[0] != '/' || strings.HasPrefix(target, "//") {
		return false
	}
	for i := 0; i < len(target); i++ {
		if c := target[i]; c == '\\' || c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// SafeNext turns a return address into a safe, local target ("/path?x"), otherwise def.
func SafeNext(next, defaultValue string) string {
	if !IsLocalPath(next) {
		return defaultValue
	}
	// The login pages themselves make no sense as a target (they would loop).
	if strings.HasPrefix(next, "/_camus/login") || strings.HasPrefix(next, "/_camus/setup") ||
		strings.HasPrefix(next, "/_camus/auth/") {
		return defaultValue
	}
	return next
}
