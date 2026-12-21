package plugins

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// A manifest names a host by its name, every name below a domain, every host or an address, with a port or without
// one for HTTPS and HTTP; a host stands for the addresses dialed it names, in any case.
func TestTheHostsAPluginNames(t *testing.T) {
	for _, wrong := range []string{
		"", "API.example.com", "example.com.", "-api.example.com", "api..example.com", "api_1.example.com",
		"example.com:0", "example.com:65536", "example.com:08", "example.com:", "*.", "**.example.com",
		"api.*.example.com", "2001:db8::1", "[2001:DB8::1]", "[203.0.113.7]", "203.0.113.007", "http://example.com",
	} {
		if _, err := plugin.ParseHost(wrong); err == nil {
			t.Errorf("%q is a host", wrong)
		}
	}
	for _, test := range []struct {
		host     string
		matches  []string
		mismatch []string
	}{
		{"api.example.com", []string{"api.example.com:443", "API.Example.com.:80"},
			[]string{"api.example.com:8443", "example.com:443", "x.api.example.com:443"}},
		{"*.example.com", []string{"api.example.com:443", "a.b.example.com:80"},
			[]string{"example.com:443", "badexample.com:443", "api.example.com:22"}},
		{"ollama:11434", []string{"ollama:11434"}, []string{"ollama:443", "ollama:80"}},
		{"*", []string{"anything.test:443", "203.0.113.7:80"}, []string{"anything.test:25"}},
		{"*:5432", []string{"db.test:5432"}, []string{"db.test:443"}},
		{"203.0.113.7", []string{"203.0.113.7:443", "[::ffff:203.0.113.7]:80"}, []string{"203.0.113.8:443"}},
		{"[2001:db8::1]:8080", []string{"[2001:db8::1]:8080"}, []string{"[2001:db8::2]:8080", "[2001:db8::1]:80"}},
		{"localhost", []string{"localhost:80"}, []string{"127.0.0.1:80", "localhost:11434"}},
	} {
		host, err := plugin.ParseHost(test.host)
		if err != nil {
			t.Fatalf("%q: %v", test.host, err)
		}
		for _, address := range test.matches {
			if !host.Matches(address) {
				t.Errorf("%q does not stand for %s", test.host, address)
			}
		}
		for _, address := range test.mismatch {
			if host.Matches(address) {
				t.Errorf("%q stands for %s", test.host, address)
			}
		}
	}
	for address, want := range map[string]string{
		"https://api.openai.com/v1": "api.openai.com", "http://Ollama:11434/v1": "ollama:11434",
		"https://api.example.com:443/": "api.example.com", "http://[2001:db8::1]:8080/": "[2001:db8::1]:8080",
		"http://203.0.113.7/x": "203.0.113.7", "no address": "",
	} {
		if got := plugin.HostOf(address); got != want {
			t.Errorf("HostOf(%q) = %q, want %q", address, got, want)
		}
		if want != "" {
			if _, err := plugin.ParseHost(want); err != nil {
				t.Errorf("HostOf(%q) = %q, which is no host: %v", address, want, err)
			}
		}
	}
}

// The hosts of a manifest are a right of their own, whose scope they are: an administrator grants those it asks for
// now, the configuration every one; the rest of the server sees those granted alone. A manifest with a host that is
// none, one named twice or too many hosts is refused.
func TestTheNetworkIsARightOfItsOwn(t *testing.T) {
	manifest := plugin.Manifest{
		API: plugin.APIVersion, ID: "weather", Title: "Weather", Network: []string{"api.open-meteo.com", "*.example.com"},
	}
	asked := plugin.Right{Name: plugin.RightNetwork, Scope: []string{"*.example.com", "api.open-meteo.com"}}
	if got := manifest.Rights(); !reflect.DeepEqual(got, []plugin.Right{asked}) {
		t.Fatalf("asked: %+v", got)
	}
	if !covers(fullRight(plugin.RightNetwork), asked) || !covers(asked, asked) ||
		covers(plugin.Right{Name: plugin.RightNetwork, Scope: []string{"api.open-meteo.com"}}, asked) {
		t.Fatal("what a grant of the network covers")
	}
	if shown := restrict(&manifest, nil); shown.Network != nil {
		t.Errorf("without the right: %v", shown.Network)
	}
	partly := restrict(&manifest, []plugin.Right{{Name: plugin.RightNetwork, Scope: []string{"api.open-meteo.com"}}})
	if !slices.Equal(partly.Network, []string{"api.open-meteo.com"}) {
		t.Errorf("granted one host: %v", partly.Network)
	}
	if all := restrict(&manifest, []plugin.Right{fullRight(plugin.RightNetwork)}); !slices.Equal(all.Network,
		manifest.Network) {
		t.Errorf("granted by the configuration: %v", all.Network)
	}
	if err := checkManifest(&manifest); err != nil {
		t.Fatal(err)
	}
	many := make([]string, plugin.MaxNetwork+1)
	for i := range many {
		many[i] = fmt.Sprintf("host%d.example.com", i)
	}
	for name, network := range map[string][]string{
		"no host": {"https://api.example.com"}, "twice": {"api.example.com", "api.example.com"}, "too many": many,
	} {
		wrong := manifest
		wrong.Network = network
		if err := checkManifest(&wrong); err == nil || !strings.Contains(err.Error(), "network") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// lockedLog is a log the proxy writes to from the goroutines of its requests.
type lockedLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// The proxy of a plugin lets it reach the hosts granted it on the internet alone, and those of the configuration at
// any address: over CONNECT (HTTPS) and with requests of HTTP. It asks for its credentials, refuses every other host
// with 403, which the log says once a minute for each host, and closes its tunnels when it stops.
func TestTheProxyOfAPlugin(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "plain %s %s", r.URL.Path, r.Header.Get("Proxy-Authorization"))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "secure %s", r.URL.Path)
	}))
	defer secure.Close()
	plainHost, secureHost := plugin.HostOf(plain.URL), plugin.HostOf(secure.URL)
	_, securePort, _ := net.SplitHostPort(secureHost)

	var granted []string
	var mu sync.Mutex
	grant := func(hosts ...string) {
		mu.Lock()
		defer mu.Unlock()
		granted = hosts
	}
	var logged lockedLog
	served, err := newProxy("weather", func() []string {
		mu.Lock()
		defer mu.Unlock()
		return granted
	}, []string{plainHost}, slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := served.serve(listener)
	defer stop()
	address := served.url(listener.Addr().(*net.TCPAddr).Port)
	proxyURL, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	pool := secure.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	client := func(proxy *url.URL) *http.Client {
		return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			Proxy: http.ProxyURL(proxy), TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		}}
	}
	fetch := func(proxy *url.URL, target string) (int, string) {
		t.Helper()
		resp, err := client(proxy).Get(target)
		if err != nil {
			// a refused CONNECT is an error of the client, with the status in its text
			return 0, err.Error()
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	// a host of the configuration at a private address, by a request of HTTP; the credentials go no further
	if status, body := fetch(proxyURL, plain.URL+"/today"); status != http.StatusOK || body != "plain /today " {
		t.Errorf("a host of the configuration: %d %q", status, body)
	}
	// granted, but at a private address: refused, after the name was resolved
	grant("localhost:" + securePort)
	if _, text := fetch(proxyURL, "https://localhost:"+securePort+"/"); !strings.Contains(text, "Forbidden") {
		t.Errorf("a granted host at a private address: %s", text)
	}
	// neither granted nor configured
	grant()
	if status, body := fetch(proxyURL, "http://"+secureHost+"/x"); status != http.StatusForbidden ||
		!strings.Contains(body, "no right of the plugin names it") {
		t.Errorf("a host not granted: %d %q", status, body)
	}
	if _, text := fetch(proxyURL, secure.URL+"/"); !strings.Contains(text, "Forbidden") {
		t.Errorf("CONNECT to a host not granted: %s", text)
	}
	if _, text := fetch(proxyURL, secure.URL+"/"); !strings.Contains(text, "Forbidden") {
		t.Errorf("CONNECT to a host not granted, again: %s", text)
	}
	if n := strings.Count(logged.String(), "host="+secureHost); n != 1 {
		t.Errorf("the log says %d times that the host was refused:\n%s", n, logged.String())
	}
	// without the credentials, or with others
	for _, wrong := range []*url.URL{{Scheme: "http", Host: proxyURL.Host}, {
		Scheme: "http", Host: proxyURL.Host, User: url.UserPassword(proxyUser, "guessed"),
	}} {
		if status, _ := fetch(wrong, plain.URL+"/"); status != http.StatusProxyAuthRequired {
			t.Errorf("without its credentials (%s): %d", wrong.Redacted(), status)
		}
	}

	// a tunnel of the configuration to HTTPS, closed when the proxy stops
	configured, err := newProxy("weather", func() []string { return nil }, []string{secureHost},
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	second, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stopSecond := configured.serve(second)
	tunnelProxy, _ := url.Parse(configured.url(second.Addr().(*net.TCPAddr).Port))
	if status, body := fetch(tunnelProxy, secure.URL+"/news"); status != http.StatusOK || body != "secure /news" {
		t.Errorf("a tunnel: %d %q", status, body)
	}
	conn, err := net.Dial("tcp", second.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	request := &http.Request{
		Method: http.MethodConnect, URL: &url.URL{Opaque: secureHost}, Host: secureHost,
		Header: http.Header{"Proxy-Authorization": {"Basic " + basic(proxyUser, configured.token)}},
	}
	if err := request.Write(conn); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, request)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT: %v %v", resp, err)
	}
	defer func() { _ = resp.Body.Close() }() // a tunnel has no body: the connection stays the reader's
	stopSecond()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := reader.ReadByte(); err != io.EOF {
		t.Errorf("the tunnel after the proxy stopped: %v", err)
	}
}

// basic is the value of a header of HTTP Basic credentials.
func basic(user, password string) string {
	request := &http.Request{Header: http.Header{}}
	request.SetBasicAuth(user, password)
	return strings.TrimPrefix(request.Header.Get("Authorization"), "Basic ")
}

// In its sandbox a program finds the proxy of Camus where it looks for a proxy, instead of those of the server.
func TestTheProgramFindsTheProxy(t *testing.T) {
	env := withProxy([]string{
		"PATH=/usr/bin", "HTTPS_PROXY=http://corporate:3128", "no_proxy=localhost", "ALL_PROXY=socks5://x:1080",
	}, "http://camus:secret@127.0.0.1:3128")
	want := []string{
		"PATH=/usr/bin", "HTTP_PROXY=http://camus:secret@127.0.0.1:3128", "HTTPS_PROXY=http://camus:secret@127.0.0.1:3128",
		"http_proxy=http://camus:secret@127.0.0.1:3128", "https_proxy=http://camus:secret@127.0.0.1:3128",
		plugin.EnvProxy + "=http://camus:secret@127.0.0.1:3128",
	}
	if !slices.Equal(env, want) {
		t.Errorf("the environment: %v", env)
	}
}
