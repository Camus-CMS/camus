// Package certs gives the servers their certificates of TLS (see config.TLS and config.NotifyTLS): read from files of
// PEM, and read again when the files change, so that a certificate renewed on the disk (by cert-manager in a Secret,
// by certbot, by the PKI of an institution) serves without a restart; or got from a CA that speaks ACME, Let's Encrypt
// say (see ACME). The servers report when each one expires (camus.tls.certificate.expires), for an alert before it
// does.
package certs

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
	"github.com/camus-cms/camus/internal/transport"
)

// recheck is how often a certificate in use is compared with its files, at most.
const recheck = 10 * time.Second

var (
	meter   = otel.Meter("github.com/camus-cms/camus/internal/certs")
	expires = telemetry.Must(meter.Int64ObservableGauge("camus.tls.certificate.expires",
		metric.WithUnit("s"),
		metric.WithDescription("When a certificate of TLS that the server shows expires, in seconds since 1970, "+
			"by the file it lies in.")))

	observing  sync.Once
	observedMu sync.Mutex
	loaded     = map[string]*Pair{} // by the file of the certificate
	acmes      = map[string]*ACME{} // by its directory
)

// Pair is a certificate with its key, from two files of PEM: the certificate, followed by those of the intermediate
// CAs, and its private key.
type Pair struct {
	certFile, keyFile string
	log               *slog.Logger
	every             time.Duration // how often the files are compared, at most (recheck; tests make it shorter)

	mu              sync.Mutex
	current         *tls.Certificate
	certPEM, keyPEM []byte    // what the files held when they were read last
	checked         time.Time // when the files were compared last
	unreadable      string    // why they could not be read at the last comparison: said once in the log
}

// Load reads a certificate and its key; an error when a file cannot be read, or they do not belong together.
func Load(certFile, keyFile string, log *slog.Logger) (*Pair, error) {
	pair := &Pair{certFile: certFile, keyFile: keyFile, log: log, every: recheck}
	certPEM, keyPEM, err := pair.files()
	if err != nil {
		return nil, err
	}
	cert, err := parse(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("%s and %s: %w", certFile, keyFile, err)
	}
	pair.current, pair.certPEM, pair.keyPEM, pair.checked = cert, certPEM, keyPEM, time.Now()
	pair.report("tls: a certificate", cert)
	observe(pair)
	return pair, nil
}

// Certificate is the certificate to show. When its files changed since they were compared last (at most every 10
// seconds), it is read again; files that cannot be read or do not belong together (one renewed, the other not yet)
// leave the one before in use, and the log says so once.
func (p *Pair) Certificate() *tls.Certificate {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.checked) < p.every {
		return p.current
	}
	p.checked = time.Now()
	certPEM, keyPEM, err := p.files()
	if err != nil {
		if err.Error() != p.unreadable {
			p.unreadable = err.Error()
			p.log.Warn("tls: the files of a certificate cannot be read; the one read before stays in use",
				"file", p.certFile, "err", err)
		}
		return p.current
	}
	p.unreadable = ""
	if bytes.Equal(certPEM, p.certPEM) && bytes.Equal(keyPEM, p.keyPEM) {
		return p.current
	}
	p.certPEM, p.keyPEM = certPEM, keyPEM // tried once; again only when they change once more
	cert, err := parse(certPEM, keyPEM)
	if err != nil {
		p.log.Warn("tls: the files of a certificate changed, but do not make one; the one read before stays in use",
			"file", p.certFile, "key", p.keyFile, "err", err)
		return p.current
	}
	p.current = cert
	p.report("tls: a certificate was read again", cert)
	return cert
}

func (p *Pair) files() (certPEM, keyPEM []byte, err error) {
	if certPEM, err = os.ReadFile(p.certFile); err != nil {
		return nil, nil, err
	}
	if keyPEM, err = os.ReadFile(p.keyFile); err != nil {
		return nil, nil, err
	}
	return certPEM, keyPEM, nil
}

// report logs which names a certificate is for and when it expires, and warns of one that expired already.
func (p *Pair) report(message string, cert *tls.Certificate) {
	leaf := cert.Leaf
	attrs := []any{"file", p.certFile, "subject", leaf.Subject.String(), "names", names(leaf), "expires", leaf.NotAfter}
	if time.Now().After(leaf.NotAfter) {
		p.log.Warn(message+" that expired already", attrs...)
		return
	}
	p.log.Info(message, attrs...)
}

func parse(certPEM, keyPEM []byte) (*tls.Certificate, error) {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	if cert.Leaf == nil {
		if cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0]); err != nil {
			return nil, err
		}
	}
	return &cert, nil
}

// names are the hosts and addresses a certificate is for.
func names(leaf *x509.Certificate) []string {
	out := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}

// Server is the configuration of TLS of a server that shows these certificates: to each client the first that is for
// the host it asks for (SNI) and that it can take; otherwise, for a host acme names, the certificate of acme (nil:
// none); otherwise the first. TLS 1.2 at least, or what the policy of the process sets (package transport); HTTP/2
// and HTTP/1.1, and the challenges of tls-alpn-01 of acme.
func Server(acme *ACME, pairs ...*Pair) *tls.Config {
	config := &tls.Config{
		NextProtos: []string{"h2", "http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if acme != nil && challenge(hello) {
				return acme.manager.GetCertificate(hello)
			}
			var first *tls.Certificate
			for _, pair := range pairs {
				cert := pair.Certificate()
				if first == nil {
					first = cert
				}
				if hello.SupportsCertificate(cert) == nil {
					return cert, nil
				}
			}
			if acme != nil && acme.Names(hello.ServerName) {
				return acme.Certificate(hello)
			}
			if first == nil {
				return nil, fmt.Errorf("no certificate for the host %q", hello.ServerName)
			}
			return first, nil
		},
	}
	if acme != nil {
		config.NextProtos = append(config.NextProtos, acmeALPN)
	}
	return transport.Server(config)
}

// RequireClients makes a server hear only a client that shows a certificate of roots (mutual TLS).
func RequireClients(config *tls.Config, roots *x509.CertPool) {
	config.ClientCAs = roots
	config.ClientAuth = tls.RequireAndVerifyClientCert
}

// Client is the configuration of TLS of a client that trusts the certificates of roots alone (nil: those the system
// trusts) and, with a pair, shows its certificate when a server asks for one. TLS 1.2 at least, or what the policy of
// the process sets (package transport).
func Client(roots *x509.CertPool, pair *Pair) *tls.Config {
	config := transport.Client(&tls.Config{RootCAs: roots})
	if pair != nil {
		config.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return pair.Certificate(), nil
		}
	}
	return config
}

// Roots reads the certificates of a file of PEM as roots to trust; an error when it holds none.
func Roots(file string) (*x509.CertPool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("%s: no certificate of PEM", file)
	}
	return pool, nil
}

// observe has the expiry of the certificate of p reported, from now on: the one in use, so that a certificate renewed
// on the disk is read again for the report as well, even while no client comes.
func observe(p *Pair) {
	observedMu.Lock()
	loaded[p.certFile] = p
	observedMu.Unlock()
	register(p.log)
}

// observeACME has the expiries of the certificates of a reported, from now on (see ACME.expiries).
func observeACME(a *ACME) {
	observedMu.Lock()
	acmes[a.dir] = a
	observedMu.Unlock()
	register(a.log)
}

// register registers the report of the expiries, once.
func register(log *slog.Logger) {
	observing.Do(func() {
		_, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
			observedMu.Lock()
			pairs := make([]*Pair, 0, len(loaded))
			for _, pair := range loaded {
				pairs = append(pairs, pair)
			}
			managers := make([]*ACME, 0, len(acmes))
			for _, a := range acmes {
				managers = append(managers, a)
			}
			observedMu.Unlock()
			for _, pair := range pairs {
				observer.ObserveInt64(expires, pair.Certificate().Leaf.NotAfter.Unix(),
					metric.WithAttributes(attribute.String("camus.tls.certificate", pair.certFile)))
			}
			for _, a := range managers {
				for file, at := range a.expiries() {
					observer.ObserveInt64(expires, at.Unix(),
						metric.WithAttributes(attribute.String("camus.tls.certificate", file)))
				}
			}
			return nil
		}, expires)
		if err != nil {
			log.Warn("opentelemetry", "err", err)
		}
	})
}
