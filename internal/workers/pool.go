package workers

import (
	"bytes"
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

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/publish"
)

// Pool is how the leader finds the replicas that work for it (publish.VariantWorkers): every address of Servers that
// answers, with the token, and the configuration of the variants of the leader.
type Pool struct {
	// Servers are where the replicas take work, http://camus-editorial-workers:8082 (see config.Workers.Servers): a
	// name stands for every address it has.
	Servers []*url.URL
	Token   string
	// TLS is the configuration of TLS for the servers of https; nil: that of Go, with the roots the system trusts.
	TLS *tls.Config
	// Timeout is how long one variant may take at a replica (default 2m).
	Timeout time.Duration
	Log     *slog.Logger
	// Lookup finds the addresses of a name (default: those of the resolver of the system); Dial reaches an address
	// (default: TCP). Tests replace them.
	Lookup func(ctx context.Context, host string) ([]string, error)
	Dial   func(ctx context.Context, network, address string) (net.Conn, error)
}

// askFor is how long the leader waits for a replica to say whether it works.
const askFor = 3 * time.Second

// Join returns the replicas that answer at the addresses of Servers with the configuration profile of the variants,
// each once (publish.VariantWorkers). A replica that does not answer is left out: it is starting, it leads (its port
// is closed then), or it is gone; one with another configuration is left out as well, and the log says so.
func (p *Pool) Join(ctx context.Context, profile string) []publish.VariantWorker {
	var candidates []*remote
	for _, server := range p.Servers {
		addresses, err := p.addresses(ctx, server)
		if err != nil {
			p.Log.WarnContext(ctx, "editorial.workers: the replicas cannot be found; the leader makes the variants "+
				"itself", "server", server.String(), "err", err)
			continue
		}
		for _, address := range addresses {
			candidates = append(candidates, p.remote(server, address))
		}
	}
	statuses := make([]Status, len(candidates))
	errs := make([]error, len(candidates))
	var asked sync.WaitGroup
	for i, candidate := range candidates {
		asked.Go(func() { statuses[i], errs[i] = candidate.status(ctx) })
	}
	asked.Wait()
	var joined []publish.VariantWorker
	seen := map[string]bool{}
	for i, candidate := range candidates {
		status := statuses[i]
		switch {
		case errs[i] != nil:
			p.Log.DebugContext(ctx, "editorial.workers: no replica works here", "address", candidate.address,
				"err", errs[i])
		case status.Profile != profile:
			p.Log.WarnContext(ctx, "editorial.workers: a replica configures its variants otherwise (media.variants) "+
				"and does not work for the leader", "replica", status.Replica, "address", candidate.address)
		case seen[status.Replica]:
		default:
			seen[status.Replica] = true
			candidate.name, candidate.slots, candidate.profile = status.Replica, max(1, status.Slots), profile
			joined = append(joined, candidate)
		}
	}
	if len(joined) > 0 {
		names := make([]string, 0, len(joined))
		for _, worker := range joined {
			names = append(names, worker.Name())
		}
		p.Log.InfoContext(ctx, "replicas work for the leader on the image variants", "workers", names)
	}
	return joined
}

// addresses are the addresses (host and port) of an entry of Servers: each address of its name.
func (p *Pool) addresses(ctx context.Context, server *url.URL) ([]string, error) {
	host, port := server.Hostname(), server.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[server.Scheme]
	}
	found := []string{host}
	if net.ParseIP(host) == nil {
		lookup := p.Lookup
		if lookup == nil {
			lookup = net.DefaultResolver.LookupHost
		}
		var err error
		if found, err = lookup(ctx, host); err != nil {
			return nil, err
		}
	}
	slices.Sort(found)
	out := make([]string, 0, len(found))
	for _, address := range slices.Compact(found) {
		out = append(out, net.JoinHostPort(address, port))
	}
	return out, nil
}

// remote is a replica at one address of an entry of Servers, with a client of its own that always reaches that
// address, and checks its certificate for the name of the entry.
func (p *Pool) remote(server *url.URL, address string) *remote {
	dial := p.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	}
	var secure *tls.Config
	if server.Scheme == "https" {
		secure = &tls.Config{MinVersion: tls.VersionTLS12}
		if p.TLS != nil {
			secure = p.TLS.Clone()
		}
		secure.ServerName = server.Hostname()
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	endpoint := *server
	endpoint.Path = Path
	return &remote{
		endpoint: endpoint.String(), address: address, token: p.Token, timeout: timeout,
		client: &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return dial(ctx, network, address)
				},
				TLSClientConfig:     secure,
				TLSHandshakeTimeout: 5 * time.Second,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     30 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// remote is a replica that works for the leader (publish.VariantWorker).
type remote struct {
	endpoint string // the address of the work, under the name of the entry of Servers
	address  string // the address it is reached at, host and port
	token    string
	timeout  time.Duration
	client   *http.Client
	name     string // the replica, as it named itself
	slots    int
	profile  string // the configuration of the variants of the leader, which the replica checks
}

func (r *remote) Name() string { return r.name }

func (r *remote) Slots() int { return r.slots }

// status asks the replica whether and how it works.
func (r *remote) status(ctx context.Context) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, askFor)
	defer cancel()
	var status Status
	err := r.do(ctx, http.MethodGet, nil, &status)
	if err == nil && status.Replica == "" {
		err = errors.New("the replica names itself not")
	}
	return status, err
}

// Make has the replica make a variant (publish.VariantWorker).
func (r *remote) Make(
	ctx context.Context, root, resourcePath, version string, spec media.Spec,
) (publish.VariantMade, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var made publish.VariantMade
	err := r.do(ctx, http.MethodPost, Job{
		Root: root, Path: resourcePath, Version: version, Spec: SpecOf(spec),
		Profile: r.profile,
	}, &made)
	return made, err
}

// do sends a request to the replica and reads its answer into out.
func (r *remote) do(ctx context.Context, method string, job any, out any) error {
	var body io.Reader
	if job != nil {
		data, err := json.Marshal(job)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the replica answered %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return json.Unmarshal(data, out)
}
