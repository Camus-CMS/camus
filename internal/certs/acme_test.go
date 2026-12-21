package certs

import (
	"context"
	"crypto/tls"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/certs/certstest"
	"github.com/camus-cms/camus/internal/config"
)

// ACME gets certificates for tls.acme.hosts and for the hosts the servers name, never for an address; the report of
// the expiries reads them from the directory, for the hosts still named.
func TestTheHostsAndTheExpiriesOfACME(t *testing.T) {
	dir := t.TempDir()
	acme, err := NewACME(config.ACME{AcceptTerms: true, Dir: dir, Hosts: []string{"audit.example.org"}},
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	acme.Allow(func(host string) bool { return host == "demo.test" })
	for host, want := range map[string]bool{
		"audit.example.org": true, "demo.test": true, "Demo.Test.": true, "other.test": false, "127.0.0.1": false,
		"": false,
	} {
		if acme.Names(host) != want {
			t.Errorf("%q: %v", host, !want)
		}
	}
	if acme.policy(context.Background(), "demo.test:80") != nil || acme.policy(context.Background(), "other.test:80") == nil {
		t.Error("the policy of autocert, with the Host of a request of http-01")
	}

	ca := certstest.NewCA(t, "ACME")
	issued := t.TempDir()
	notAfter := time.Now().Add(60 * 24 * time.Hour).Truncate(time.Second)
	certFile, keyFile := filepath.Join(issued, "c.pem"), filepath.Join(issued, "k.pem")
	ca.Write(t, certFile, keyFile, notAfter, "demo.test")
	certPEM, _ := os.ReadFile(certFile)
	keyPEM, _ := os.ReadFile(keyFile)
	for _, name := range []string{"demo.test", "demo.test+rsa", "gone.test", "demo.test+token", "acme_account+key"} {
		if err := os.WriteFile(filepath.Join(dir, name), append(append([]byte{}, keyPEM...), certPEM...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := acme.expiries()
	if len(got) != 2 || !got[filepath.Join(dir, "demo.test")].Equal(notAfter) ||
		!got[filepath.Join(dir, "demo.test+rsa")].Equal(notAfter) {
		t.Errorf("the expiries: %v", got)
	}
}

// A certificate of tls.certs for the host comes first; one ACME gets only for a host it names; otherwise the first of
// tls.certs, without one none.
func TestTheCertificatesOfFilesBeforeThoseOfACME(t *testing.T) {
	acme, err := NewACME(config.ACME{AcceptTerms: true, Dir: t.TempDir()}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ca := certstest.NewCA(t, "Files")
	pair := issue(t, ca, t.TempDir(), "files.test")
	config := Server(acme, pair)
	if cert, err := config.GetCertificate(helloFor("files.test")); err != nil || cert != pair.Certificate() {
		t.Errorf("files.test: %v", err)
	}
	if cert, err := config.GetCertificate(helloFor("other.test")); err != nil || cert != pair.Certificate() {
		t.Errorf("other.test, named by no server: the first of the files: %v", err)
	}
	if _, err := Server(acme).GetCertificate(helloFor("other.test")); err == nil {
		t.Error("other.test without files: a certificate")
	}
	if protos := config.NextProtos; protos[len(protos)-1] != "acme-tls/1" {
		t.Errorf("the challenges of tls-alpn-01: %v", protos)
	}
}

// helloFor is the hello of a client of TLS 1.3 that asks for host.
func helloFor(host string) *tls.ClientHelloInfo {
	return &tls.ClientHelloInfo{
		ServerName: host, SupportedVersions: []uint16{tls.VersionTLS13}, CipherSuites: []uint16{tls.TLS_AES_128_GCM_SHA256},
		SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}, SupportedCurves: []tls.CurveID{tls.CurveP256},
	}
}
