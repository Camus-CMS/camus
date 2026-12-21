package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/camus-cms/camus/internal/certs"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/workers"
)

// The replicas of the editorial server that stand by work for the one that leads (editorial.workers, see package
// workers): the leader hands them image variants to make (workerPool), a replica standing by takes them
// (ServeWorker).

// workerMemory is the budget of the memory cache of the variants of a replica standing by: what it makes goes into
// the release store, and it is seldom asked for the same again.
const workerMemory = 16 << 20

// ServeWorker has a replica of the editorial server that stands by take work on its port (editorial.workers.listen)
// until ctx ends, and then closes the port at once: the leader it worked for is gone, and the replica leads now, or
// stops. It opens the release store and the image variants as the leader has them. Without the port it does nothing.
func ServeWorker(ctx context.Context, cfg *config.Config, log *slog.Logger) (net.Addr, error) {
	settings := cfg.Editorial.Workers
	if settings.Listen == "" {
		return nil, nil
	}
	token, err := settings.Token()
	if err != nil {
		return nil, err
	}
	store, err := OpenReleases(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("editorial.workers: the release store: %w", err)
	}
	variantsConfig := cfg.VariantsConfig()
	variantsConfig.MemoryBytes = workerMemory
	variants, err := media.NewVariants(variantsConfig)
	if err != nil {
		return nil, err
	}
	go variants.RunJanitor(ctx, 10*time.Minute)
	secure, err := listenTLS("editorial.workers.tls", settings.TLS, log)
	if err != nil {
		return nil, err
	}
	handler := workers.Handler(token,
		&workers.Worker{Store: store, Variants: variants, Replica: replicaName(), Log: log})
	addr, err := workers.Serve(ctx, settings.Listen, secure, handler, log)
	if err != nil {
		return nil, fmt.Errorf("editorial.workers.listen: %w", err)
	}
	log.Info("standing by, the replica works for the leader on the image variants", "listen", addr.String(),
		"tls", secure != nil, "client_certificates", secure != nil && settings.TLS.CA != "")
	return addr, nil
}

// workerPool is how the leader finds the replicas that work for it (editorial.workers.servers); nil without them.
func (b *builder) workerPool() (*workers.Pool, error) {
	settings := b.cfg.Editorial.Workers
	if len(settings.Servers) == 0 {
		return nil, nil
	}
	token, err := settings.Token()
	if err != nil {
		return nil, err
	}
	pool := &workers.Pool{Token: token, Timeout: settings.WorkTimeout(), Log: b.log}
	if pool.TLS, err = dialTLS("editorial.workers.tls", settings.TLS, b.log); err != nil {
		return nil, err
	}
	for _, server := range settings.Servers {
		address, _ := config.NotifyAddress(server) // checked with the configuration
		pool.Servers = append(pool.Servers, address)
	}
	b.log.Info("the replicas standing by work for the leader on the image variants", "servers", settings.Servers)
	return pool, nil
}

// listenTLS is TLS for a port of notices or work (see config.NotifyTLS): with Cert and Key, with clients of CA alone
// where it names one; nil without Cert. key names the section in the messages.
func listenTLS(key string, settings config.NotifyTLS, log *slog.Logger) (*tls.Config, error) {
	if settings.Cert == "" {
		return nil, nil
	}
	pair, err := certs.Load(settings.Cert, settings.Key, log)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	secure := certs.Server(nil, pair)
	if settings.CA != "" {
		roots, err := certs.Roots(settings.CA)
		if err != nil {
			return nil, fmt.Errorf("%s.ca: %w", key, err)
		}
		certs.RequireClients(secure, roots)
	}
	return secure, nil
}

// dialTLS is TLS for the side that reaches a port of notices or work: it trusts CA alone where the section names one,
// and shows Cert and Key where it names them; nil without the section (Go's own, with the roots of the system).
func dialTLS(key string, settings config.NotifyTLS, log *slog.Logger) (*tls.Config, error) {
	if !settings.On() {
		return nil, nil
	}
	var roots *x509.CertPool
	if settings.CA != "" {
		var err error
		if roots, err = certs.Roots(settings.CA); err != nil {
			return nil, fmt.Errorf("%s.ca: %w", key, err)
		}
	}
	var pair *certs.Pair
	if settings.Cert != "" {
		var err error
		if pair, err = certs.Load(settings.Cert, settings.Key, log); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	return certs.Client(roots, pair), nil
}
