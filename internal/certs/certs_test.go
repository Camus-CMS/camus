package certs

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/certs/certstest"
)

// serve accepts connections over TLS with config, and answers "ok" to each that completes the handshake.
func serve(t *testing.T, config *tls.Config) string {
	t.Helper()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				if conn.(*tls.Conn).Handshake() == nil {
					_, _ = io.WriteString(conn, "ok")
				}
			}()
		}
	}()
	return listener.Addr().String()
}

// dial connects over TLS with config and reads the answer: the connection, and an error where the handshake or the
// answer failed.
func dial(address string, config *tls.Config) (tls.ConnectionState, error) {
	conn, err := tls.Dial("tcp", address, config)
	if err != nil {
		return tls.ConnectionState{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	answer, err := io.ReadAll(conn)
	if err == nil && string(answer) != "ok" {
		err = errors.New("no answer")
	}
	return conn.ConnectionState(), err
}

// issue loads a certificate the CA issues for names.
func issue(t *testing.T, ca *certstest.CA, dir string, names ...string) *Pair {
	t.Helper()
	certFile, keyFile := ca.Issue(t, dir, names...)
	return load(t, certFile, keyFile, nil)
}

func load(t *testing.T, certFile, keyFile string, log *slog.Logger) *Pair {
	t.Helper()
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	pair, err := Load(certFile, keyFile, log)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

// A client gets the certificate for the host it asks for, one for another host the first; over TLS 1.2 at least, with
// HTTP/2 where it speaks it.
func TestEachHostGetsItsCertificate(t *testing.T) {
	dir, ca := t.TempDir(), certstest.NewCA(t, "Camus Test CA")
	first := issue(t, ca, dir, "editorial.test")
	second := issue(t, ca, dir, "example.test", "www.example.test")
	address := serve(t, Server(nil, first, second))

	for host, want := range map[string]string{
		"editorial.test": "editorial.test", "example.test": "example.test", "www.example.test": "example.test",
	} {
		state, err := dial(address, &tls.Config{ServerName: host, RootCAs: ca.Pool, NextProtos: []string{"h2"}})
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		if got := state.PeerCertificates[0].Subject.CommonName; got != want {
			t.Errorf("%s: the certificate of %s", host, got)
		}
		if state.NegotiatedProtocol != "h2" {
			t.Errorf("%s: protocol %q", host, state.NegotiatedProtocol)
		}
	}
	state, err := dial(address, &tls.Config{ServerName: "other.test", InsecureSkipVerify: true})
	if err != nil || state.PeerCertificates[0].Subject.CommonName != "editorial.test" {
		t.Errorf("another host gets the first: %v", err)
	}
	if _, err := dial(address, &tls.Config{ServerName: "other.test", RootCAs: ca.Pool}); err == nil {
		t.Error("the first is not for another host")
	}
	if _, err := dial(address, &tls.Config{
		ServerName: "example.test", RootCAs: ca.Pool,
		MaxVersion: tls.VersionTLS11,
	}); err == nil {
		t.Error("TLS 1.1 is refused")
	}
}

// A certificate renewed on the disk serves without a restart; files that do not make one, or cannot be read, leave
// the one before in use, and the log says so once.
func TestARenewedCertificateServesWithoutARestart(t *testing.T) {
	dir, ca := t.TempDir(), certstest.NewCA(t, "Camus Test CA")
	certFile, keyFile := ca.Issue(t, dir, "old.test")
	var logged bytes.Buffer
	pair := load(t, certFile, keyFile, slog.New(slog.NewTextHandler(&logged, nil)))
	if pair.every != 10*time.Second {
		t.Fatalf("compared every %v", pair.every)
	}
	pair.every = 0
	name := func() string { return pair.Certificate().Leaf.Subject.CommonName }
	if name() != "old.test" {
		t.Fatal(name())
	}

	ca.Write(t, certFile, keyFile, time.Now().Add(48*time.Hour), "renewed.test")
	if name() != "renewed.test" || !strings.Contains(logged.String(), "read again") {
		t.Fatalf("renewed: %s\n%s", name(), logged.String())
	}

	// the certificate renewed, its key not yet
	otherCert, otherKey := ca.Issue(t, t.TempDir(), "next.test")
	copyFile(t, otherCert, certFile)
	if first, again := name(), name(); first != "renewed.test" || again != "renewed.test" ||
		strings.Count(logged.String(), "do not make one") != 1 {
		t.Fatalf("half renewed: %s\n%s", name(), logged.String())
	}
	copyFile(t, otherKey, keyFile)
	if name() != "next.test" {
		t.Fatalf("both renewed: %s", name())
	}

	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	if first, again := name(), name(); first != "next.test" || again != "next.test" ||
		strings.Count(logged.String(), "cannot be read") != 1 {
		t.Fatalf("gone: %s\n%s", name(), logged.String())
	}

	// not compared again within every
	pair.every = time.Hour
	ca.Write(t, certFile, keyFile, time.Now().Add(48*time.Hour), "later.test")
	if name() != "next.test" {
		t.Fatalf("compared too soon: %s", name())
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRefusesWhatMakesNoCertificate(t *testing.T) {
	dir, ca := t.TempDir(), certstest.NewCA(t, "Camus Test CA")
	certFile, keyFile := ca.Issue(t, dir, "a.test")
	_, otherKey := ca.Issue(t, dir, "b.test")
	log := slog.New(slog.DiscardHandler)
	if _, err := Load(filepath.Join(dir, "missing.pem"), keyFile, log); err == nil {
		t.Error("a missing file")
	}
	if _, err := Load(certFile, otherKey, log); err == nil || !strings.Contains(err.Error(), certFile) {
		t.Errorf("the key of another: %v", err)
	}
	if _, err := Roots(keyFile); err == nil {
		t.Error("roots without a certificate")
	}
	if roots, err := Roots(ca.File(t, dir)); err != nil || !roots.Equal(ca.Pool) {
		t.Errorf("roots: %v", err)
	}
}

// With RequireClients a server hears only a client that shows a certificate of its roots; a client trusts the roots
// it is given alone.
func TestMutualTLS(t *testing.T) {
	dir, ca, other := t.TempDir(), certstest.NewCA(t, "Camus Test CA"), certstest.NewCA(t, "Another CA")
	config := Server(nil, issue(t, ca, dir, "camus-live-notify"))
	RequireClients(config, ca.Pool)
	address := serve(t, config)
	client := func(roots *x509.CertPool, pair *Pair) *tls.Config {
		c := Client(roots, pair)
		c.ServerName = "camus-live-notify"
		return c
	}

	if _, err := dial(address, client(ca.Pool, issue(t, ca, dir, "camus-editorial"))); err != nil {
		t.Fatalf("a client of the CA: %v", err)
	}
	if _, err := dial(address, client(ca.Pool, nil)); err == nil {
		t.Error("a client without a certificate")
	}
	if _, err := dial(address, client(ca.Pool, issue(t, other, dir, "camus-editorial"))); err == nil {
		t.Error("a client of another CA")
	}
	var untrusted *tls.CertificateVerificationError
	if _, err := dial(address, client(other.Pool, issue(t, ca, dir, "camus-editorial"))); !errors.As(err,
		&untrusted) {
		t.Errorf("a server of a CA the client does not trust: %v", err)
	}
	if c := Client(nil, nil); c.RootCAs != nil || c.GetClientCertificate != nil || c.MinVersion != tls.VersionTLS12 {
		t.Error("without roots and pair: those of the system, no certificate")
	}
}
