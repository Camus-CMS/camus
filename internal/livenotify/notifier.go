package livenotify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// Notifier tells the live servers of the release that went live, the newest one only: a release that is followed
// before they heard of it is no news any more.
type Notifier struct {
	// Servers are the live servers, http://camus-live-notify:8081 (see config.LiveNotify.Servers): a name stands
	// for every address it has.
	Servers []*url.URL
	Token   string
	// TLS is the configuration of TLS for the servers of https (see config.NotifyTLS); nil: that of Go, with the roots
	// the system trusts.
	TLS *tls.Config
	// Timeout is how long it tries to reach a live server.
	Timeout time.Duration
	Log     *slog.Logger
	// Served hears of a release every live server answered that it serves (the plugins, whose events go out then);
	// nil: nobody.
	Served func(ctx context.Context, release string)
	// Lookup finds the addresses of a name (default: those of the resolver of the system); Dial reaches an address
	// (default: TCP). Tests replace them.
	Lookup func(ctx context.Context, host string) ([]string, error)
	Dial   func(ctx context.Context, network, address string) (net.Conn, error)

	once    sync.Once
	client  *http.Client
	wake    chan struct{}
	mu      sync.Mutex
	pending string  // the release to tell of next
	last    *Status // what they answered last
}

// Status is what the live servers answered of a release.
type Status struct {
	Release string    `json:"release"`
	At      time.Time `json:"at"`     // when they were told
	Served  bool      `json:"served"` // every one answered that it serves it
	Servers []Server  `json:"servers"`
}

// Server is what a live server answered.
type Server struct {
	Of      string `json:"of"`      // the entry of Servers it is one of
	Address string `json:"address"` // its address, host and port
	Replica string `json:"replica,omitempty"`
	Release string `json:"release,omitempty"` // the release it serves
	Error   string `json:"error,omitempty"`   // why it did not answer, or "" when it did
}

// What the notices did: per live server and notice, by result (served: it serves the release, other: it serves
// another one, failed: it did not answer).
const (
	resultServed = "served"
	resultOther  = "other"
	resultFailed = "failed"
)

var notices = telemetry.Must(otel.Meter("github.com/camus-cms/camus/internal/livenotify").Int64Counter(
	"camus.release.notices", metric.WithUnit("{notice}"),
	metric.WithDescription("Notices of a new release to the live servers (live.notify), per live server, by result: "+
		"served, other or failed.")))

// Nudge has the live servers told of release, which went live: at once, or after the notice under way.
func (n *Notifier) Nudge(release string) {
	n.init()
	n.mu.Lock()
	n.pending = release
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// Run tells the live servers of every release nudged, one after the other, until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	n.init()
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.wake:
		}
		n.mu.Lock()
		release := n.pending
		n.pending = ""
		n.mu.Unlock()
		if release != "" {
			n.Tell(ctx, release)
		}
	}
}

// Last is what the live servers answered of the last release they were told of; ok is false before the first.
func (n *Notifier) Last() (Status, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.last == nil {
		return Status{}, false
	}
	out := *n.last
	out.Servers = slices.Clone(out.Servers)
	return out, true
}

// ServedRelease says whether every live server answered that it serves release.
func (n *Notifier) ServedRelease(release string) bool {
	last, ok := n.Last()
	return ok && last.Release == release && last.Served
}

func (n *Notifier) init() {
	n.once.Do(func() {
		n.wake = make(chan struct{}, 1)
		// Every result from 0: a counter that first shows with 1 makes no increase for Prometheus, and the first
		// notice that failed would not count.
		for _, result := range []string{resultServed, resultOther, resultFailed} {
			notices.Add(context.Background(), 0, metric.WithAttributes(attribute.String("camus.notice.result", result)))
		}
		dial := n.Dial
		if dial == nil {
			dial = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
		}
		n.client = &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				// every request goes to the address it names (see target), not to one the name had before
				DisableKeepAlives: true,
				DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					if chosen, ok := ctx.Value(addressKey{}).(string); ok {
						address = chosen
					}
					return dial(ctx, network, address)
				},
				TLSClientConfig:     n.TLS,
				TLSHandshakeTimeout: 5 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	})
}

// addressKey carries the address a request goes to in its context.
type addressKey struct{}

// target is a live server to tell: the entry of Servers it is one of, and its address.
type target struct {
	of      *url.URL
	address string // host and port
}

// Tell tells every live server of release and waits until each answered, or the time ran out: what they answered.
func (n *Notifier) Tell(ctx context.Context, release string) Status {
	n.init()
	status := Status{Release: release, At: time.Now().UTC(), Served: true}
	var targets []target
	for _, server := range n.Servers {
		found, err := n.targets(ctx, server)
		if err != nil {
			failed := Server{Of: server.String(), Address: server.Host, Error: err.Error()}
			status.Servers = append(status.Servers, failed)
			continue
		}
		targets = append(targets, found...)
	}
	answers := make([]Server, len(targets))
	var wg sync.WaitGroup
	for i, to := range targets {
		wg.Go(func() { answers[i] = n.tellOne(ctx, to, release) })
	}
	wg.Wait()
	status.Servers = append(status.Servers, answers...)
	for _, server := range status.Servers {
		result := resultServed
		switch {
		case server.Error != "":
			result = resultFailed
		case server.Release != release:
			result = resultOther
		}
		status.Served = status.Served && result == "served"
		notices.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.notice.result", result)))
	}
	status.Served = status.Served && len(status.Servers) > 0
	n.mu.Lock()
	n.last = &status
	n.mu.Unlock()
	n.report(ctx, status)
	if status.Served && n.Served != nil {
		n.Served(ctx, release)
	}
	return status
}

// report logs what the live servers answered.
func (n *Notifier) report(ctx context.Context, status Status) {
	if n.Log == nil {
		return
	}
	if status.Served {
		n.Log.InfoContext(ctx, "the live servers serve the release", "release", status.Release,
			"servers", len(status.Servers))
		return
	}
	for _, server := range status.Servers {
		if server.Error != "" || server.Release != status.Release {
			n.Log.WarnContext(ctx, "a live server does not serve the release that went live (it looks again within "+
				"live.poll_interval)", "release", status.Release, "server", server.Address, "of", server.Of,
				"serves", server.Release, "err", server.Error)
		}
	}
}

// targets are the live servers an entry of Servers stands for: each address of its name.
func (n *Notifier) targets(ctx context.Context, server *url.URL) ([]target, error) {
	host, port := server.Hostname(), server.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[server.Scheme]
	}
	addresses := []string{host}
	if net.ParseIP(host) == nil {
		lookup := n.Lookup
		if lookup == nil {
			lookup = net.DefaultResolver.LookupHost
		}
		found, err := lookup(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("the addresses of %s: %w", host, err)
		}
		addresses = found
	}
	slices.Sort(addresses)
	out := make([]target, 0, len(addresses))
	for _, address := range slices.Compact(addresses) {
		out = append(out, target{of: server, address: net.JoinHostPort(address, port)})
	}
	return out, nil
}

// tellOne tells one live server, again and again until it answers that it serves release, the time runs out, or a
// newer release is to be told of.
func (n *Notifier) tellOne(ctx context.Context, to target, release string) Server {
	out := Server{Of: to.of.String(), Address: to.address}
	timeout := n.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for wait := 250 * time.Millisecond; ; wait = min(2*wait, 4*time.Second) {
		answer, err := n.post(ctx, to, release)
		out.Error = ""
		if err != nil {
			out.Error = err.Error()
		} else {
			out.Release, out.Replica = answer.Release, answer.Replica
		}
		if err == nil && answer.Release == release || final(err) || n.newer(release) {
			return out
		}
		select {
		case <-ctx.Done(): // it answered last with another release, or not at all (Error says why)
			return out
		case <-time.After(wait):
		}
	}
}

// errRefused: the live server refused the token; asking again changes nothing.
var errRefused = errors.New("the live server refused the token of the notices (live.notify.token_file or token_env)")

// final says whether asking again cannot change what a live server answered: it refused the token, or its certificate
// is not to be trusted.
func final(err error) bool {
	var untrusted *tls.CertificateVerificationError
	return errors.Is(err, errRefused) || errors.As(err, &untrusted)
}

// post tells a live server once.
func (n *Notifier) post(ctx context.Context, to target, release string) (Answer, error) {
	address := *to.of
	address.Path = Path
	body := strings.NewReader(fmt.Sprintf(`{"release":%q}`, release))
	req, err := http.NewRequestWithContext(context.WithValue(ctx, addressKey{}, to.address), http.MethodPost,
		address.String(), body)
	if err != nil {
		return Answer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return Answer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return Answer{}, errRefused
	case resp.StatusCode != http.StatusOK:
		return Answer{}, fmt.Errorf("the live server answered %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var answer Answer
	if err := json.Unmarshal(data, &answer); err != nil {
		return Answer{}, fmt.Errorf("the answer of the live server: %w", err)
	}
	return answer, nil
}

// newer says whether a newer release than release is to be told of.
func (n *Notifier) newer(release string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.pending != "" && n.pending != release
}
