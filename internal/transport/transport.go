// Package transport makes the configurations of TLS of a server: of every port it listens on and of every connection it
// makes, to the release store, the mail server, the identity provider, the catalog, a plugin, the other servers. Each
// package takes them from here (Server, Client, HTTP), so that a policy of the process (Use) sets the parameters of
// them all at once: the versions of TLS, the cipher suites, the groups of the key exchange. Without one they are Go's,
// TLS 1.2 at least.
//
// Which connections a server has, the configuration says (config.Connections); a program of its own may register a
// policy that checks them when the server starts and sets the parameters (see server.RegisterTransportPolicy).
package transport

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"syscall"
	"time"
)

// Policy sets the parameters of TLS of the process. Server and Client change a configuration of TLS before it is
// used: they may raise MinVersion and set CipherSuites and CurvePreferences, and leave everything else (the
// certificates, the roots, the names) as it is.
type Policy interface {
	Server(config *tls.Config)
	Client(config *tls.Config)
	// Details are what the audit log records of the policy when a server starts (audit.ActionServerStart).
	Details() map[string]any
}

var (
	mu     sync.RWMutex
	policy Policy
)

// Use makes p the policy of the process (nil: none), for the configurations of TLS made from now on: it is set once
// at the start, before the server makes any.
func Use(p Policy) {
	mu.Lock()
	defer mu.Unlock()
	policy = p
}

// Details are those of the policy of the process; nil without one.
func Details() map[string]any {
	mu.RLock()
	defer mu.RUnlock()
	if policy == nil {
		return nil
	}
	return policy.Details()
}

// Server is config, a configuration of TLS of a server, with TLS 1.2 at least and the parameters of the policy.
func Server(config *tls.Config) *tls.Config {
	least(config)
	mu.RLock()
	defer mu.RUnlock()
	if policy != nil {
		policy.Server(config)
	}
	return config
}

// Client is config (nil: a new one), a configuration of TLS of a client, with TLS 1.2 at least and the parameters of
// the policy.
func Client(config *tls.Config) *tls.Config {
	if config == nil {
		config = &tls.Config{}
	}
	least(config)
	mu.RLock()
	defer mu.RUnlock()
	if policy != nil {
		policy.Client(config)
	}
	return config
}

func least(config *tls.Config) {
	if config.MinVersion < tls.VersionTLS12 {
		config.MinVersion = tls.VersionTLS12
	}
}

// HTTP is a transport of HTTP like http.DefaultTransport (the proxy of the environment, HTTP/2, its timeouts), whose
// connections over TLS are those of Client. It keeps ten idle connections to a host, as the SDKs of the clouds do.
func HTTP() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = Client(transport.TLSClientConfig)
	transport.MaxIdleConnsPerHost = 10
	return transport
}

// HTTPClient is a client of HTTP over HTTP() that gives up after timeout (0: never).
func HTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: HTTP(), Timeout: timeout}
}

// PublicOnly is the Control of a net.Dialer that connects to hosts on the internet alone (see PublicAddress): a request
// to an address that a person or a file named never reaches the server itself, its private network or the metadata of
// its cloud. It checks the address dialed, after the name was resolved, so a name that resolves to a private address is
// refused as well.
func PublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !PublicAddress(ip) {
		return fmt.Errorf("%s is no address on the internet", host)
	}
	return nil
}

// PublicHTTP is a transport like HTTP that reaches hosts on the internet alone (see PublicOnly), and no proxy, which
// would reach what the dialer refuses.
func PublicHTTP() *http.Transport {
	transport := HTTP()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: PublicOnly}).
		DialContext
	return transport
}

// privateRanges are the addresses of no host on the internet that IsGlobalUnicast and IsPrivate leave out.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),  // shared address space (carrier-grade NAT)
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64, which may lead into a private network
	netip.MustParsePrefix("64:ff9b:1::/48"), // local NAT64
	netip.MustParsePrefix("2001:db8::/32"),  // documentation
}

// PublicAddress reports whether ip is an address of a host on the internet: not the computer itself, not a private or
// link-local network (the metadata of a cloud, 169.254.169.254), not one reserved for something else.
func PublicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range privateRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
