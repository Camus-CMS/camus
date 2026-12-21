package certs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/transport"
)

// ACME gets certificates from a CA that speaks ACME (RFC 8555, see config.ACME), for the hosts the servers of a
// process name: when a client first asks for one, and anew a month before it expires (package autocert). There is one
// per process, which each of its servers tells what it names (Allow), so that an editorial server and the live server
// beside it share the account and the certificates, kept in a directory.
type ACME struct {
	manager *autocert.Manager
	dir     string          // tls.acme.dir
	hosts   map[string]bool // tls.acme.hosts
	log     *slog.Logger

	mu    sync.Mutex
	names []func(host string) bool
	// served: per host, when the certificate a client got last expires: a new one says so in the log.
	served map[string]time.Time
	// failed: per host, why none could be got: said once a minute in the log.
	failed map[string]failure
}

type failure struct {
	err string
	at  time.Time
}

// NewACME prepares the certificates of settings; the directory of the account and the certificates must be writable.
func NewACME(settings config.ACME, log *slog.Logger) (*ACME, error) {
	eab, err := settings.EABKey()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(settings.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("tls.acme.dir: %w", err)
	}
	probe, err := os.CreateTemp(settings.Dir, ".writable-*")
	if err != nil {
		return nil, fmt.Errorf("tls.acme.dir: %w", err)
	}
	_ = probe.Close()
	_ = os.Remove(probe.Name())
	toCA := transport.HTTP()
	if settings.CA != "" {
		roots, err := Roots(settings.CA)
		if err != nil {
			return nil, fmt.Errorf("tls.acme.ca: %w", err)
		}
		toCA.TLSClientConfig.RootCAs = roots
	}
	client := &acme.Client{
		DirectoryURL: settings.DirectoryURL(), UserAgent: "camus/" + buildinfo.Version(),
		HTTPClient: &http.Client{Transport: toCA},
	}
	issuer := &ACME{
		dir: settings.Dir, hosts: map[string]bool{}, log: log, served: map[string]time.Time{},
		failed: map[string]failure{},
	}
	for _, host := range settings.Hosts {
		issuer.hosts[host] = true
	}
	issuer.manager = &autocert.Manager{
		Prompt:     autocert.AcceptTOS, // tls.acme.accept_terms, which the configuration requires
		Cache:      autocert.DirCache(settings.Dir),
		HostPolicy: issuer.policy,
		Client:     client,
		Email:      settings.Email,
	}
	if eab != nil {
		issuer.manager.ExternalAccountBinding = &acme.ExternalAccountBinding{KID: settings.EAB.KeyID, Key: eab}
	}
	observeACME(issuer)
	log.Info("tls: certificates by ACME", "directory", client.DirectoryURL, "dir", settings.Dir,
		"hosts", settings.Hosts)
	return issuer, nil
}

// Allow has certificates got for the hosts a server names as well (see server.Server.Names).
func (a *ACME) Allow(names func(host string) bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.names = append(a.names, names)
}

// Names says whether a certificate is got for host: one of tls.acme.hosts, or one a server of the process names.
func (a *ACME) Names(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	if a.hosts[host] {
		return true
	}
	a.mu.Lock()
	names := a.names
	a.mu.Unlock()
	for _, named := range names {
		if named(host) {
			return true
		}
	}
	return false
}

// policy is the policy of autocert: for a challenge of http-01 it gets the Host of the request, which may carry a port.
func (a *ACME) policy(_ context.Context, host string) error {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if a.Names(host) {
		return nil
	}
	return fmt.Errorf("no site names the host %s", host)
}

// acmeALPN is the protocol of the challenges of tls-alpn-01 (RFC 8737).
const acmeALPN = acme.ALPNProto

// challenge says whether a client is the CA, asking for the certificate of a challenge of tls-alpn-01.
func challenge(hello *tls.ClientHelloInfo) bool {
	for _, proto := range hello.SupportedProtos {
		if proto == acmeALPN {
			return true
		}
	}
	return false
}

// Certificate is the certificate of the host the client asks for: from the directory, or from the CA, which it asks
// while the client waits. A host it cannot get one for says so in the log, at most once a minute.
func (a *ACME) Certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	cert, err := a.manager.GetCertificate(hello)
	host := strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		if last := a.failed[host]; last.err != err.Error() || time.Since(last.at) > time.Minute {
			a.failed[host] = failure{err: err.Error(), at: time.Now()}
			a.log.Warn("tls: no certificate by ACME", "host", host, "err", err)
		}
		return nil, err
	}
	delete(a.failed, host)
	if cert.Leaf != nil && !a.served[host].Equal(cert.Leaf.NotAfter) {
		a.served[host] = cert.Leaf.NotAfter
		a.log.Info("tls: a certificate by ACME", "host", host, "issuer", cert.Leaf.Issuer.String(),
			"expires", cert.Leaf.NotAfter)
	}
	return cert, nil
}

// HTTPHandler answers the challenges of http-01 the CA asks on the port of plain HTTP, and leaves every other request
// to fallback.
func (a *ACME) HTTPHandler(fallback http.Handler) http.Handler {
	return a.manager.HTTPHandler(fallback)
}

// expiries are when the certificates of the hosts the servers still name expire, by the file in the directory each
// lies in (that of autocert: the key, then the chain), so that the report needs no client and follows a renewal.
func (a *ACME) expiries() map[string]time.Time {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return nil
	}
	out := map[string]time.Time{}
	for _, entry := range entries {
		name := entry.Name()
		host := strings.TrimSuffix(name, "+rsa") // the certificate for clients without ECDSA
		if entry.IsDir() || strings.ContainsAny(host, "+") || strings.HasPrefix(host, ".") || !a.Names(host) {
			continue // the account (acme_account+key), the certificates of challenges (+token), a host no longer named
		}
		data, err := os.ReadFile(filepath.Join(a.dir, name))
		if err != nil {
			continue
		}
		for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
			if block.Type != "CERTIFICATE" {
				continue
			}
			if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
				out[filepath.Join(a.dir, name)] = leaf.NotAfter
			}
			break
		}
	}
	return out
}
