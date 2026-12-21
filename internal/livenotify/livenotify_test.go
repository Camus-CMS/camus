package livenotify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/certs"
	"github.com/camus-cms/camus/internal/certs/certstest"
)

// fakeLive is a live server: it serves what is live after it looked (after behind looks, it still serves the old one).
type fakeLive struct {
	mu      sync.Mutex
	serving string
	live    string
	behind  int // how many looks find nothing new yet
	looks   int
}

func (f *fakeLive) handler(token, replica string) http.Handler {
	return Handler(token, Live{
		Look: func(context.Context) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.looks++
			if f.behind > 0 {
				f.behind--
			} else {
				f.serving = f.live
			}
			return f.serving
		},
		Serving: func() string {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.serving
		},
		Replica: replica,
	})
}

func TestTheLiveServerHearsWithTheToken(t *testing.T) {
	live := &fakeLive{serving: "r1", live: "r2"}
	handler := live.handler("s3cret", "live-0")
	call := func(method, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, Path, strings.NewReader(`{"release":"r2"}`))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, token := range []string{"", "wrong"} {
		if w := call(http.MethodPost, token); w.Code != http.StatusUnauthorized || live.looks != 0 {
			t.Fatalf("token %q: %d, %d looks", token, w.Code, live.looks)
		}
	}
	if w := call(http.MethodGet, "s3cret"); w.Code != 200 || !strings.Contains(w.Body.String(), `"release":"r1"`) {
		t.Fatalf("what it serves: %d %s", w.Code, w.Body)
	}
	w := call(http.MethodPost, "s3cret")
	var answer Answer
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || answer != (Answer{Release: "r2", Replica: "live-0"}) {
		t.Fatalf("a notice: %d %s", w.Code, w.Body)
	}
	if w := call(http.MethodDelete, "s3cret"); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("another method: %d", w.Code)
	}
	// no token configured: nothing is heard
	unset := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, Path, nil)
	r.Header.Set("Authorization", "Bearer ")
	(&fakeLive{}).handler("", "x").ServeHTTP(unset, r)
	if unset.Code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", unset.Code)
	}
}

// network makes up addresses: a name has several, each reaches a server of its own.
type network struct {
	servers map[string]*httptest.Server // "10.0.0.1:8081" → the server
	names   map[string][]string
}

func (n *network) notifier(t *testing.T, token string, servers ...string) *Notifier {
	t.Helper()
	notifier := &Notifier{Token: token, Timeout: 2 * time.Second}
	for _, server := range servers {
		parsed, err := url.Parse(server)
		if err != nil {
			t.Fatal(err)
		}
		notifier.Servers = append(notifier.Servers, parsed)
	}
	notifier.Lookup = func(_ context.Context, host string) ([]string, error) {
		if found, ok := n.names[host]; ok {
			return found, nil
		}
		return nil, fmt.Errorf("no such host %s", host)
	}
	notifier.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		server, ok := n.servers[address]
		if !ok {
			return nil, errors.New("connection refused")
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	return notifier
}

func (n *network) add(t *testing.T, address string, handler http.Handler) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	n.servers[address] = server
}

func TestTheEditorialServerTellsEveryLiveServer(t *testing.T) {
	fake := &network{servers: map[string]*httptest.Server{}, names: map[string][]string{
		"camus-live-notify": {"10.0.0.2", "10.0.0.1"},
	}}
	first, second, other := &fakeLive{live: "r2"}, &fakeLive{live: "r2", behind: 2}, &fakeLive{live: "r2"}
	fake.add(t, "10.0.0.1:8081", first.handler("tok", "live-a"))
	fake.add(t, "10.0.0.2:8081", second.handler("tok", "live-b"))
	fake.add(t, "192.0.2.7:9000", other.handler("tok", "far"))
	notifier := fake.notifier(t, "tok", "http://camus-live-notify:8081", "http://192.0.2.7:9000")
	var served []string
	notifier.Served = func(_ context.Context, release string) { served = append(served, release) }

	status := notifier.Tell(context.Background(), "r2")
	if !status.Served || len(status.Servers) != 3 || len(served) != 1 || served[0] != "r2" {
		t.Fatalf("status: %+v, served %v", status, served)
	}
	// the name stands for both its addresses; the one that was behind was asked until it served it
	if got := status.Servers[0]; got.Address != "10.0.0.1:8081" || got.Replica != "live-a" ||
		got.Of != "http://camus-live-notify:8081" || got.Release != "r2" {
		t.Fatalf("the first: %+v", got)
	}
	if second.looks != 3 || status.Servers[1].Replica != "live-b" || status.Servers[2].Replica != "far" {
		t.Fatalf("the second looked %d times: %+v", second.looks, status.Servers)
	}
	if !notifier.ServedRelease("r2") || notifier.ServedRelease("r1") {
		t.Fatal("served: r2, not r1")
	}
}

func TestALiveServerThatDoesNotAnswer(t *testing.T) {
	fake := &network{servers: map[string]*httptest.Server{}, names: map[string][]string{}}
	live := &fakeLive{live: "r2"}
	fake.add(t, "10.0.0.1:8081", live.handler("tok", "live-a"))
	fake.add(t, "10.0.0.3:8081", (&fakeLive{live: "r2"}).handler("another", "live-c"))
	fake.add(t, "10.0.0.4:8081", (&fakeLive{serving: "r1", live: "r2", behind: 100}).handler("tok", "live-d"))
	notifier := fake.notifier(t, "tok", "http://10.0.0.1:8081", "http://10.0.0.2:8081", "http://10.0.0.3:8081",
		"http://10.0.0.4:8081", "http://nowhere:8081")
	notifier.Timeout = 300 * time.Millisecond
	var heard atomic.Int32
	notifier.Served = func(context.Context, string) { heard.Add(1) }
	status := notifier.Tell(context.Background(), "r2")
	if status.Served || heard.Load() != 0 || len(status.Servers) != 5 {
		t.Fatalf("status: %+v", status)
	}
	byAddress := map[string]Server{}
	for _, server := range status.Servers {
		byAddress[server.Address] = server
	}
	if byAddress["10.0.0.1:8081"].Error != "" || !strings.Contains(byAddress["10.0.0.2:8081"].Error, "refused") ||
		!strings.Contains(byAddress["10.0.0.3:8081"].Error, "token") ||
		!strings.Contains(byAddress["nowhere:8081"].Error, "no such host") {
		t.Fatalf("servers: %+v", status.Servers)
	}
	// one that answers with another release until the time runs out: no error, the release it serves
	if behind := byAddress["10.0.0.4:8081"]; behind.Error != "" || behind.Release != "r1" || behind.Replica != "live-d" {
		t.Fatalf("the one behind: %+v", behind)
	}
	if notifier.ServedRelease("r2") {
		t.Fatal("not every live server serves it")
	}
}

func TestOnlyTheNewestReleaseIsTold(t *testing.T) {
	fake := &network{servers: map[string]*httptest.Server{}, names: map[string][]string{}}
	live := &fakeLive{live: "r3"}
	var told []string
	var mu sync.Mutex
	fake.add(t, "10.0.0.1:8081", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Release string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		told = append(told, body.Release)
		mu.Unlock()
		r.Body = http.NoBody
		live.handler("tok", "live-a").ServeHTTP(w, r)
	}))
	notifier := fake.notifier(t, "tok", "http://10.0.0.1:8081")
	for _, release := range []string{"r1", "r2", "r3"} { // before it runs: only the newest goes out
		notifier.Nudge(release)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go notifier.Run(ctx)
	deadline := time.Now().Add(3 * time.Second)
	for !notifier.ServedRelease("r3") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !notifier.ServedRelease("r3") || len(told) != 1 || told[0] != "r3" {
		t.Fatalf("told %v", told)
	}
}

// Over TLS the editorial server checks the certificate of each address of a name against that name, and a live server
// with a CA hears only an editorial server that shows a certificate of it. A certificate the editorial server does not
// trust ends the asking at once.
func TestTheNoticesOverTLS(t *testing.T) {
	dir, ca, other := t.TempDir(), certstest.NewCA(t, "Camus Test CA"), certstest.NewCA(t, "Another CA")
	log := slog.New(slog.DiscardHandler)
	load := func(ca *certstest.CA, names ...string) *certs.Pair {
		t.Helper()
		certFile, keyFile := ca.Issue(t, dir, names...)
		pair, err := certs.Load(certFile, keyFile, log)
		if err != nil {
			t.Fatal(err)
		}
		return pair
	}
	secure := certs.Server(nil, load(ca, "camus-live-notify"))
	certs.RequireClients(secure, ca.Pool)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	live := &fakeLive{live: "r2"}
	addr, err := Listen(ctx, "127.0.0.1:0", secure, live.handler("tok", "live-a"), log)
	if err != nil {
		t.Fatal(err)
	}
	notifier := func(server string, timeout time.Duration, client *tls.Config) *Notifier {
		parsed, err := url.Parse(server)
		if err != nil {
			t.Fatal(err)
		}
		return &Notifier{
			Servers: []*url.URL{parsed}, Token: "tok", Timeout: timeout, TLS: client,
			Lookup: func(context.Context, string) ([]string, error) { return []string{"10.0.0.1", "10.0.0.2"}, nil },
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr.String())
			},
		}
	}

	status := notifier("https://camus-live-notify:8081", 2*time.Second,
		certs.Client(ca.Pool, load(ca, "camus-editorial"))).Tell(ctx, "r2")
	if !status.Served || len(status.Servers) != 2 || status.Servers[1].Address != "10.0.0.2:8081" {
		t.Fatalf("over mutual TLS: %+v", status)
	}
	for name, client := range map[string]*tls.Config{
		"without a certificate":  certs.Client(ca.Pool, nil),
		"with one of another CA": certs.Client(ca.Pool, load(other, "camus-editorial")),
		"over http":              nil,
	} {
		server := "https://camus-live-notify:8081"
		if client == nil {
			server = "http://camus-live-notify:8081"
		}
		if status := notifier(server, 300*time.Millisecond, client).Tell(ctx, "r2"); status.Served ||
			status.Servers[0].Error == "" {
			t.Errorf("an editorial server %s: %+v", name, status)
		}
	}
	started := time.Now()
	status = notifier("https://camus-live-notify:8081", 5*time.Second,
		certs.Client(other.Pool, load(ca, "camus-editorial"))).Tell(ctx, "r2")
	if status.Served || !strings.Contains(status.Servers[0].Error, "certificate") || time.Since(started) > 2*time.Second {
		t.Fatalf("a live server the editorial server does not trust: %+v after %v", status, time.Since(started))
	}
	started = time.Now()
	status = notifier("https://camus-live:8081", 5*time.Second,
		certs.Client(ca.Pool, load(ca, "camus-editorial"))).Tell(ctx, "r2")
	if status.Served || !strings.Contains(status.Servers[0].Error, "camus-live") || time.Since(started) > 2*time.Second {
		t.Fatalf("a certificate for another name: %+v", status)
	}
}
