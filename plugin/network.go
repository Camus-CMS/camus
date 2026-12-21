package plugin

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// The network of a plugin (see "The network" in docs/PLUGINS.md): a plugin names the hosts it reaches in its manifest
// (Manifest.Network), an administrator grants them (RightNetwork), and where the server runs the program in its
// sandbox, the program reaches the network through a proxy of Camus (EnvProxy), which lets it reach those hosts on the
// internet and nothing else.

// EnvProxy is the address of the proxy of Camus through which the program reaches the network, with its credentials
// (http://camus:<token>@127.0.0.1:<port>); HTTP_PROXY and HTTPS_PROXY name it as well. The server sets it only where
// it runs the program in its sandbox.
const EnvProxy = "CAMUS_PLUGIN_PROXY"

// MaxNetwork is how many hosts a manifest names at most.
const MaxNetwork = 32

// The ports a host without one stands for: HTTPS and HTTP.
const (
	portHTTPS = 443
	portHTTP  = 80
)

// camusProxy is the proxy of EnvProxy, nil where the server set none.
var camusProxy = func() *url.URL {
	proxy, err := url.Parse(os.Getenv(EnvProxy))
	if err != nil || proxy.Scheme != "http" || proxy.Host == "" {
		return nil
	}
	return proxy
}()

func init() {
	// net/http reaches localhost and the loopback without the proxy of the environment, which in the sandbox would
	// reach nothing there: every request of the default transport goes through the proxy of Camus
	if transport, ok := http.DefaultTransport.(*http.Transport); ok && camusProxy != nil {
		transport.Proxy = Proxy
	}
}

// Proxy is the proxy of a request, for a transport of its own (http.Transport.Proxy): in the sandbox of Camus its
// proxy for every request, localhost included; elsewhere the one of the environment (http.ProxyFromEnvironment).
// http.DefaultTransport uses it already.
func Proxy(req *http.Request) (*url.URL, error) {
	if camusProxy != nil {
		return camusProxy, nil
	}
	return http.ProxyFromEnvironment(req)
}

// HostOf is the host of the address rawURL as Manifest.Network names it: its name or address in small letters, with
// its port where that is neither 443 nor 80 ("api.example.com", "ollama:11434"); "" where rawURL has no host.
func HostOf(rawURL string) string {
	address, err := url.Parse(rawURL)
	if err != nil || address.Hostname() == "" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(address.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		host = "[" + ip.String() + "]"
	}
	switch port := address.Port(); port {
	case "", strconv.Itoa(portHTTPS), strconv.Itoa(portHTTP):
		return host
	default:
		return host + ":" + port
	}
}

// Host is a host a plugin reaches, as a manifest (Manifest.Network) or the configuration names it: a name
// (api.example.com, localhost), every name below a domain (*.example.com), every host (*), or an address
// (203.0.113.7, [2001:db8::1]), each with a port after a colon (:8443), or without one for HTTPS and HTTP (443, 80).
type Host struct {
	name   string     // in small letters; "" for an address or every host
	suffix bool       // every name below name (*.example.com)
	any    bool       // every host (*)
	addr   netip.Addr // the address, where it is one
	port   int        // 0: 443 and 80
}

// ParseHost reads a host as Manifest.Network names it, in the form a manifest writes it: names in small letters,
// without a dot at their end, an address of IPv6 in its shortest form in brackets.
func ParseHost(text string) (Host, error) {
	var host Host
	name := text
	if i := strings.LastIndexByte(text, ':'); i >= 0 && !strings.HasSuffix(text, "]") {
		port, err := strconv.Atoi(text[i+1:])
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != text[i+1:] {
			return Host{}, fmt.Errorf("%q: no port from 1 to 65535 after the colon", text)
		}
		name, host.port = text[:i], port
	}
	switch {
	case name == "*":
		host.any = true
	case strings.HasPrefix(name, "["):
		addr, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(name, "["), "]"))
		if err != nil || !addr.Is6() || "["+addr.String()+"]" != name {
			return Host{}, fmt.Errorf("%q: no address of IPv6 in its shortest form", text)
		}
		host.addr = addr
	default:
		if addr, err := netip.ParseAddr(name); err == nil {
			if !addr.Is4() || addr.String() != name {
				return Host{}, fmt.Errorf("%q: an address of IPv6 goes in brackets", text)
			}
			host.addr = addr
			break
		}
		host.name, host.suffix = strings.CutPrefix(name, "*.")
		if err := checkHostName(host.name); err != nil {
			return Host{}, fmt.Errorf("%q: %w", text, err)
		}
	}
	return host, nil
}

// checkHostName checks a name of a host: labels of small letters, digits and -, apart by dots, the last with a letter
// (one of digits alone would be an address written otherwise).
func checkHostName(name string) error {
	if name == "" || len(name) > 253 {
		return errors.New("no name of a host")
	}
	last := name[strings.LastIndexByte(name, '.')+1:]
	if strings.Trim(last, "0123456789") == "" {
		return errors.New("no name of a host, nor an address in its shortest form")
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return errors.New("no name of a host (labels of small letters, digits and -, apart by dots)")
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return errors.New("no name of a host (labels of small letters, digits and -, apart by dots)")
			}
		}
	}
	return nil
}

// Matches says whether the host stands for the host at the address dialed (host:port, as net.SplitHostPort reads
// it): a name in any case, with a dot at its end or without, or an address.
func (h Host) Matches(address string) bool {
	name, portText, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || h.port == 0 && port != portHTTPS && port != portHTTP || h.port != 0 && port != h.port {
		return false
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	addr, err := netip.ParseAddr(name)
	switch {
	case h.any:
		return true
	case h.addr.IsValid():
		return err == nil && addr.Unmap() == h.addr
	case err == nil:
		return false
	case h.suffix:
		return strings.HasSuffix(name, "."+h.name)
	}
	return name == h.name
}
