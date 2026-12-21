package plugins

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/camus-cms/camus/internal/transport"
	"github.com/camus-cms/camus/plugin"
)

// The proxy of a plugin (see "The network" in docs/PLUGINS.md). Where the server runs the program of a plugin in its
// sandbox, the program reaches the network through a proxy of the server alone, one for each plugin, which takes
// CONNECT (HTTPS, and any TCP a client tunnels through a proxy) and requests of HTTP with the whole address. It lets
// the plugin reach the hosts granted it (plugin.RightNetwork, as restrict keeps them in its manifest) on the internet
// alone (transport.PublicOnly, which checks the address dialed, after the name was resolved), and the hosts the
// configuration names (sandbox.network) at any address. It answers 407 to a request without its credentials, which
// only the program has (in the environment, plugin.EnvProxy), and 403 to one for a host the plugin may not reach,
// which the log of the server says, once a minute for each host.
//
// The sandbox leaves the program no other way out: in a network of its own, which has nothing but the proxy, or where
// the system gives it none, with Landlock and the filter of system calls, which let it connect to no TCP port but the
// proxy's and make no socket of UDP (see package sandbox).

// proxyUser is the user of the credentials of a proxy.
const proxyUser = "camus"

// maxRefusedNoted is how many hosts a proxy remembers it logged as refused; beyond, it forgets them all.
const maxRefusedNoted = 1000

// proxyDialTimeout is how long the proxy waits for a host to take a connection.
const proxyDialTimeout = 30 * time.Second

// errNotPublic is a host that resolved to an address that is not on the internet.
var errNotPublic = errors.New("it is no host on the internet")

// proxy is the proxy of a plugin.
type proxy struct {
	plugin string
	token  string // the password of its credentials
	// granted are the hosts granted the plugin now (its manifest as its rights cover it), configured those of the
	// configuration, which it reaches at any address.
	granted    func() []string
	configured []plugin.Host
	log        *slog.Logger
	transport  *http.Transport // for the requests of HTTP, through dial

	mu      sync.Mutex
	refused map[string]time.Time  // host:port → when the log last said it was refused
	tunnels map[net.Conn]struct{} // the connections CONNECT holds open, closed when the program ends
}

// newProxy makes the proxy of the plugin name, which reaches the hosts granted and those of the configuration
// (sandbox.network, which config.Load checked).
func newProxy(name string, granted func() []string, configured []string, log *slog.Logger) (*proxy, error) {
	token := make([]byte, 24)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	created := &proxy{
		plugin: name, token: hex.EncodeToString(token), granted: granted, log: log,
		refused: map[string]time.Time{}, tunnels: map[net.Conn]struct{}{},
	}
	for _, text := range configured {
		host, err := plugin.ParseHost(text)
		if err != nil {
			return nil, fmt.Errorf("sandbox.network: %w", err)
		}
		created.configured = append(created.configured, host)
	}
	created.transport = transport.HTTP()
	created.transport.Proxy = nil
	created.transport.DialContext = created.dial
	return created, nil
}

// url is the address of the proxy at port of the loopback, with its credentials, for the environment of the program.
func (p *proxy) url(port int) string {
	return "http://" + proxyUser + ":" + p.token + "@127.0.0.1:" + strconv.Itoa(port)
}

// serve serves the proxy at listener; stop ends it, with the connections it holds open.
func (p *proxy) serve(listener net.Listener) (stop func()) {
	server := &http.Server{
		Handler: p, ReadHeaderTimeout: 30 * time.Second, ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() { _ = server.Serve(listener) }()
	return func() {
		_ = server.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for conn := range p.tunnels {
			_ = conn.Close()
		}
		clear(p.tunnels)
	}
}

// ServeHTTP takes a request of the program: CONNECT, or a request with the whole address (http://host/…).
func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		w.Header().Set("Proxy-Authenticate", `Basic realm="camus"`)
		http.Error(w, "camus: the proxy of the plugin asks for its credentials", http.StatusProxyAuthRequired)
		return
	}
	switch {
	case r.Method == http.MethodConnect:
		p.connect(w, r)
	case r.URL.IsAbs() && (r.URL.Scheme == "http" || r.URL.Scheme == "https") && r.URL.Hostname() != "":
		p.forward(w, r)
	default:
		http.Error(w, "camus: the proxy takes CONNECT, and requests with the whole address", http.StatusBadRequest)
	}
}

// authorized says whether the request has the credentials of the proxy.
func (p *proxy) authorized(r *http.Request) bool {
	asked := &http.Request{Header: http.Header{"Authorization": r.Header.Values("Proxy-Authorization")}}
	user, password, ok := asked.BasicAuth()
	return ok && user == proxyUser && subtle.ConstantTimeCompare([]byte(password), []byte(p.token)) == 1
}

// reach says whether the plugin may reach the host at address (host:port), and whether at any address (one of the
// configuration) rather than on the internet alone.
func (p *proxy) reach(address string) (allowed, anywhere bool) {
	for _, host := range p.configured {
		if host.Matches(address) {
			return true, true
		}
	}
	for _, text := range p.granted() {
		if host, err := plugin.ParseHost(text); err == nil && host.Matches(address) {
			return true, false
		}
	}
	return false, false
}

// dial connects to the host at address where the plugin may reach it: on the internet alone, unless the configuration
// names it.
func (p *proxy) dial(ctx context.Context, _, address string) (net.Conn, error) {
	allowed, anywhere := p.reach(address)
	if !allowed {
		return nil, fmt.Errorf("%s: no right of the plugin names it", address)
	}
	dialer := &net.Dialer{Timeout: proxyDialTimeout, KeepAlive: 30 * time.Second}
	if !anywhere {
		dialer.Control = func(network, address string, conn syscall.RawConn) error {
			if err := transport.PublicOnly(network, address, conn); err != nil {
				return fmt.Errorf("%w: %w", errNotPublic, err)
			}
			return nil
		}
	}
	return dialer.DialContext(ctx, "tcp", address)
}

// connect opens a tunnel to the host the request names (host:port) and passes what comes through it both ways, until
// either side ends it.
func (p *proxy) connect(w http.ResponseWriter, r *http.Request) {
	address := r.Host
	if _, _, err := net.SplitHostPort(address); err != nil {
		http.Error(w, "camus: CONNECT names no host:port", http.StatusBadRequest)
		return
	}
	if allowed, _ := p.reach(address); !allowed {
		p.refuse(w, address, notGranted)
		return
	}
	upstream, err := p.dial(r.Context(), "tcp", address)
	if err != nil {
		p.failed(w, address, err)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		http.Error(w, "camus: the proxy cannot tunnel this connection", http.StatusInternalServerError)
		return
	}
	conn, buffered, err := hijacker.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	p.track(conn, upstream)
	defer p.untrack(conn, upstream)
	if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, buffered.Reader)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, upstream)
		done <- struct{}{}
	}()
	<-done
	_ = conn.Close()
	_ = upstream.Close()
	<-done
}

// track keeps the connections of a tunnel, to close them when the proxy stops.
func (p *proxy) track(conns ...net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range conns {
		p.tunnels[conn] = struct{}{}
	}
}

// untrack forgets the connections of a tunnel that ended, closing them.
func (p *proxy) untrack(conns ...net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
		delete(p.tunnels, conn)
	}
}

// forward passes a request of HTTP on to the host it names, and its answer back.
func (p *proxy) forward(w http.ResponseWriter, r *http.Request) {
	port := r.URL.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[r.URL.Scheme]
	}
	address := net.JoinHostPort(r.URL.Hostname(), port)
	if allowed, _ := p.reach(address); !allowed {
		p.refuse(w, address, notGranted)
		return
	}
	target := *r.URL
	forwarder := &httputil.ReverseProxy{
		Rewrite: func(out *httputil.ProxyRequest) {
			out.Out.URL = &target
			out.Out.Host = ""
		},
		Transport: p.transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			p.failed(w, address, err)
		},
	}
	forwarder.ServeHTTP(w, r)
}

// Why the proxy refuses a host.
const (
	notGranted = "no right of the plugin names it (network), nor the configuration (sandbox.network)"
	notPublic  = "it is no host on the internet, and the configuration does not name it (sandbox.network)"
)

// failed answers a request whose host could not be reached: 403 where it resolved to an address not on the internet,
// else 502.
func (p *proxy) failed(w http.ResponseWriter, address string, err error) {
	if errors.Is(err, errNotPublic) {
		p.refuse(w, address, notPublic)
		return
	}
	http.Error(w, fmt.Sprintf("camus: %s cannot be reached: %v", address, err), http.StatusBadGateway)
}

// refuse answers a request for a host the plugin may not reach, and says so in the log once a minute for each host.
func (p *proxy) refuse(w http.ResponseWriter, address, why string) {
	address = strings.ToLower(address)
	p.mu.Lock()
	now, noted := time.Now(), false
	if last, ok := p.refused[address]; !ok || now.Sub(last) >= time.Minute {
		if len(p.refused) >= maxRefusedNoted {
			clear(p.refused)
		}
		p.refused[address], noted = now, true
	}
	p.mu.Unlock()
	if noted {
		p.log.Warn("the plugin may not reach a host", "plugin", p.plugin, "host", address, "why", why)
	}
	http.Error(w, fmt.Sprintf("camus: the plugin %s may not reach %s: %s", p.plugin, address, why),
		http.StatusForbidden)
}

// proxyEnv are the variables of the environment that name a proxy, which the proxy of Camus replaces in a sandbox.
var proxyEnv = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
}

// withProxy is env with the proxy at address instead of those it names: for HTTP and HTTPS, and as plugin.EnvProxy,
// through which a plugin in Go reaches localhost as well.
func withProxy(env []string, address string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return slices.Contains(proxyEnv, key)
	})
	return append(env, "HTTP_PROXY="+address, "HTTPS_PROXY="+address, "http_proxy="+address,
		"https_proxy="+address, plugin.EnvProxy+"="+address)
}
