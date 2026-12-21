package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// TLS is HTTPS on the port of the server (listen) and, for an editorial server with live.listen, on that of the live
// server beside it (see package certs and "HTTPS" in docs/OPERATIONS.md). Without certificates the server speaks HTTP,
// and TLS ends in the proxy or the ingress in front of it.
type TLS struct {
	// Certs: the certificates with their keys. A client gets the first that is for the host it asks for, otherwise the
	// first. A server reads the files again when they change, within 10 seconds.
	Certs []CertFiles `yaml:"certs"`
	// ACME: certificates from a CA that speaks ACME, Let's Encrypt by default, for the hosts none of Certs is for (see
	// ACME).
	ACME ACME `yaml:"acme"`
	// RedirectListen: an address of plain HTTP (":80") that sends every request on to HTTPS, and where the CA of ACME
	// asks its challenges of http-01. One per process.
	RedirectListen string `yaml:"redirect_listen"`
}

// ACME gets the certificates of the hosts the server names from a CA that speaks ACME (RFC 8555): when a client first
// asks for one, and anew a month before it expires. A host is named by a site in its hosts (on the live server, and on
// the editorial server unless editorial.own_host), by editorial.url (on the editorial server), or in Hosts; never one
// behind "*.", nor one the default site takes, so that nobody makes the server ask for certificates of names of their
// choosing. It is for one server per host: behind a load balancer the challenge may reach another.
type ACME struct {
	// AcceptTerms says that whoever runs the server accepts the terms of the CA (those of Let's Encrypt: its
	// Subscriber Agreement); required.
	AcceptTerms bool `yaml:"accept_terms"`
	// Email: the address of the account at the CA (optional).
	Email string `yaml:"email"`
	// Dir: where the account and the certificates are kept (default ./data/acme). It belongs on a volume: a server
	// that forgets them asks again at every start, and the CA limits how often.
	Dir string `yaml:"dir"`
	// Directory: the address of the directory of the CA; empty: Let's Encrypt
	// (https://acme-v02.api.letsencrypt.org/directory; for trying, its staging:
	// https://acme-staging-v02.api.letsencrypt.org/directory).
	Directory string `yaml:"directory"`
	// CA: the roots (PEM) the certificate of the CA's own address must join, for a CA of the institution; empty: the
	// roots the system trusts.
	CA string `yaml:"ca"`
	// Hosts: further hosts to get certificates for, the address of an audit server, say.
	Hosts []string `yaml:"hosts"`
	// EAB: the external account binding some CAs ask for, with an account of theirs: its key ID, and the file or the
	// variable of the environment that holds its HMAC key (base64url; see Secret).
	EAB struct {
		KeyID    string `yaml:"key_id"`
		HMACFile string `yaml:"hmac_file"`
		HMACEnv  string `yaml:"hmac_env"`
	} `yaml:"eab"`
}

// LetsEncrypt is the directory of Let's Encrypt, the CA of ACME unless another is configured.
const LetsEncrypt = "https://acme-v02.api.letsencrypt.org/directory"

// On says whether the server gets certificates by ACME.
func (a ACME) On() bool {
	return a.AcceptTerms || a.Email != "" || a.Dir != "" || a.Directory != "" || a.CA != "" || len(a.Hosts) > 0 ||
		a.EAB.KeyID != "" || a.EAB.HMACEnv != "" || a.EAB.HMACFile != ""
}

// DirectoryURL is the directory of the CA.
func (a ACME) DirectoryURL() string {
	if a.Directory == "" {
		return LetsEncrypt
	}
	return a.Directory
}

// EABKey is the HMAC key of the external account binding, from its file or the environment; nil without one, an error
// when neither has it or it is no base64url.
func (a ACME) EABKey() ([]byte, error) {
	if a.EAB.KeyID == "" {
		return nil, nil
	}
	value, err := Secret("tls.acme.eab.hmac", a.EAB.HMACEnv, a.EAB.HMACFile)
	if err != nil {
		return nil, err
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
	if err != nil || value == "" {
		return nil, errors.New("tls.acme.eab.hmac: the key is no base64url") // the key is secret: not what it is
	}
	return key, nil
}

func (a ACME) validate() error {
	if !a.On() {
		return nil
	}
	if !a.AcceptTerms {
		return errors.New("tls.acme.accept_terms: getting certificates by ACME means accepting the terms of the CA " +
			"(those of Let's Encrypt: its Subscriber Agreement); say so with accept_terms: true")
	}
	if a.Directory != "" {
		if u, err := url.Parse(a.Directory); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("tls.acme.directory: %q is no address of http(s)", a.Directory)
		}
	}
	for _, host := range a.Hosts {
		if !acmeHost(host) {
			return fmt.Errorf("tls.acme.hosts: %q is no host name (no port, no address, nothing behind *.)", host)
		}
	}
	if a.EAB.KeyID == "" && (a.EAB.HMACEnv != "" || a.EAB.HMACFile != "") {
		return errors.New("tls.acme.eab: an HMAC key without key_id")
	}
	return CheckSecret("tls.acme.eab.hmac", a.EAB.HMACEnv, a.EAB.HMACFile, a.EAB.KeyID != "")
}

// acmeHost says whether a CA of ACME can be asked for a certificate of host: a name with a dot, in lower case, not an
// address, nothing behind "*.".
func acmeHost(host string) bool {
	if host == "" || host != strings.ToLower(host) || net.ParseIP(host) != nil || strings.ContainsAny(host, "*:/ ") ||
		!strings.Contains(strings.Trim(host, "."), ".") {
		return false
	}
	return true
}

// On says whether the server speaks HTTPS.
func (t TLS) On() bool { return len(t.Certs) > 0 || t.ACME.On() }

// CertFiles is a certificate and its key, each in a file of PEM.
type CertFiles struct {
	// Cert: the certificate, followed by those of the intermediate CAs.
	Cert string `yaml:"cert"`
	// Key: its private key.
	Key string `yaml:"key"`
}

// validate checks the section; cfg is the configuration it belongs to.
func (t TLS) validate(cfg *Config) error {
	for i, pair := range t.Certs {
		if pair.Cert == "" || pair.Key == "" {
			return fmt.Errorf("tls.certs[%d]: a certificate needs cert and key", i)
		}
	}
	if err := t.ACME.validate(); err != nil {
		return err
	}
	leader := cfg.Mode == ModeEditorial && cfg.Editorial.Leader.Lease != ""
	if t.ACME.On() && leader {
		return errors.New("tls.acme: an editorial server with several replicas (editorial.leader) gets its " +
			"certificates from elsewhere, from cert-manager say, in tls.certs")
	}
	if t.RedirectListen == "" {
		return nil
	}
	if !t.On() {
		return errors.New("tls.redirect_listen: sends to HTTPS, which needs tls.certs or tls.acme")
	}
	if leader {
		return errors.New("tls.redirect_listen: an editorial server with several replicas (editorial.leader) leaves " +
			"it to the ingress")
	}
	_, port, err := net.SplitHostPort(t.RedirectListen)
	if err != nil {
		return fmt.Errorf("tls.redirect_listen: %w", err)
	}
	for key, address := range map[string]string{
		"listen": cfg.Listen, "live.listen": cfg.Live.Listen,
		"live.notify.listen": cfg.Live.Notify.Listen,
	} {
		if _, own, err := net.SplitHostPort(address); err == nil && own == port && port != "0" {
			return fmt.Errorf("tls.redirect_listen: the port %s is that of %s", port, key)
		}
	}
	return nil
}

// NotifyTLS is TLS for the notices of live.notify. Each side shows the certificate of Cert and Key and trusts the
// roots of CA, so that one section serves both:
//
//   - a live server (listen) with Cert and Key hears over TLS; with CA as well, it hears only an editorial server that
//     shows a certificate of those roots (mutual TLS);
//   - the editorial server (servers, each of https) checks the certificates of the live servers against CA alone,
//     without it against the roots the system trusts, and shows that of Cert and Key when a live server asks for one.
type NotifyTLS struct {
	Cert string `yaml:"cert"`
	Key  string `yaml:"key"`
	CA   string `yaml:"ca"`
}

// On says whether the notices go over TLS.
func (t NotifyTLS) On() bool { return t != NotifyTLS{} }

// validate checks the section; listening says whether the server hears notices (live.notify.listen).
func (t NotifyTLS) validate(listening bool) error {
	if (t.Cert == "") != (t.Key == "") {
		return errors.New("live.notify.tls: cert and key, both or neither")
	}
	if listening && t.CA != "" && t.Cert == "" {
		return errors.New("live.notify.tls.ca: a live server checks the certificate of the editorial server only " +
			"over TLS, with cert and key of its own")
	}
	return nil
}
