package server

import (
	"net"
	"strings"
)

// isLoopbackAddress reports whether a listen address ("host:port") can only be reached from the machine itself. An
// empty host (":8080"), 0.0.0.0, :: and every other non-loopback address listen on network interfaces that other
// machines can reach. Host names other than "localhost" are treated as reachable, because we cannot know what they
// resolve to.
func isLoopbackAddress(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
