package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/third_party/acmetest"
)

// withACME is the editorial server of besideTheEditorialServer, with the live server beside it, at the address
// https://editorial.demo.test:8443, getting its certificates from the CA of ACME at directory, kept in the folder it
// returns; tls is the rest of the section, after acme.
func withACME(t *testing.T, acme, tls string) (string, *config.Config, string) {
	t.Helper()
	cfgPath, _ := besideTheEditorialServer(t, "127.0.0.1:0")
	dir := filepath.Join(t.TempDir(), "acme")
	file, err := os.OpenFile(cfgPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := "editorial: {url: \"https://editorial.demo.test:8443\"}\n" +
		"tls:\n  acme: {accept_terms: true, dir: \"" + dir + "\", " + acme + "}\n" + tls
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	cfg, err := config.Load(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	return cfgPath, cfg, dir
}

// to is a client of HTTPS that reaches every host at address and trusts the certificates of roots; it follows no
// redirect.
func to(address string, roots *x509.CertPool) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, address)
			},
			TLSClientConfig: &tls.Config{RootCAs: roots},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       30 * time.Second,
	}
}

// served is the certificate a server at address shows for host, verified against roots.
func served(t *testing.T, address, host string, roots *x509.CertPool) *x509.Certificate {
	t.Helper()
	res, err := to(address, roots).Get("https://" + host + "/")
	if err != nil {
		t.Fatalf("%s: %v", host, err)
	}
	_ = res.Body.Close()
	return res.TLS.PeerCertificates[0]
}

// An editorial server with tls.acme gets the certificate of a host a site names when the first client asks for it, by
// the challenge of tls-alpn-01 on its own port, from a CA of the institution whose address speaks HTTPS (tls.acme.ca);
// it keeps it in tls.acme.dir. The live server beside it shares it, and neither asks for a host no site names.
func TestCertificatesByACME(t *testing.T) {
	ca := acmetest.NewCAServer(t).ChallengeTypes("tls-alpn-01").StartTLS()
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Certificate().Raw}),
		0o644); err != nil {
		t.Fatal(err)
	}
	cfgPath, cfg, dir := withACME(t, "directory: \""+ca.URL()+"\", ca: \""+caFile+"\"", "")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, s := range servers {
			_ = s.listener.Close()
		}
	}()
	if len(servers) != 2 {
		t.Fatalf("no redirect without tls.redirect_listen: %d servers", len(servers))
	}
	for _, s := range servers {
		go func() { _ = s.http.Serve(s.listener) }()
	}
	editorial, live := servers[0].listener.Addr().String(), servers[1].listener.Addr().String()
	ca.Resolve("demo.test", editorial)

	cert := served(t, editorial, "demo.test", ca.Roots())
	if len(cert.DNSNames) != 1 || cert.DNSNames[0] != "demo.test" || !strings.HasPrefix(cert.Issuer.CommonName, "Root CA") {
		t.Fatalf("the certificate of demo.test by the CA: %v from %s", cert.DNSNames, cert.Issuer)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo.test")); err != nil {
		t.Errorf("kept in tls.acme.dir: %v", err)
	}
	if again := served(t, live, "demo.test", ca.Roots()); again.SerialNumber.Cmp(cert.SerialNumber) != 0 {
		t.Errorf("the live server beside asked again: serial %s, not %s", again.SerialNumber, cert.SerialNumber)
	}
	for _, host := range []string{"other.test", ""} {
		conn, err := tls.Dial("tcp", editorial, &tls.Config{ServerName: host, RootCAs: ca.Roots()})
		if err == nil {
			_ = conn.Close()
			t.Errorf("%q: a certificate for a host no site names", host)
		}
	}
}

// With tls.redirect_listen, the CA may ask its challenge of http-01 on that port, where every other request goes on
// to HTTPS; a CA that wants an external account binding gets it (tls.acme.eab).
func TestHTTP01OnThePortOfTheRedirect(t *testing.T) {
	ca := acmetest.NewCAServer(t).ChallengeTypes("http-01").ExternalAccountRequired().Start()
	t.Setenv("CAMUS_TEST_ACME_HMAC", "c2VjcmV0LWtleQ")
	cfgPath, cfg, _ := withACME(t,
		"directory: \""+ca.URL()+"\", eab: {key_id: kid-1, hmac_env: CAMUS_TEST_ACME_HMAC}",
		"  redirect_listen: 127.0.0.1:0\n")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, s := range servers {
			_ = s.listener.Close()
		}
	}()
	if len(servers) != 3 || servers[2].handler != nil {
		t.Fatalf("the redirect last: %d servers", len(servers))
	}
	for _, s := range servers {
		go func() { _ = s.http.Serve(s.listener) }()
	}
	editorial, redirect := servers[0].listener.Addr().String(), servers[2].listener.Addr().String()
	ca.Resolve("editorial.demo.test", redirect)

	if cert := served(t, editorial, "editorial.demo.test", ca.Roots()); cert.DNSNames[0] != "editorial.demo.test" {
		t.Fatalf("the certificate of editorial.url: %v", cert.DNSNames)
	}
	for host, want := range map[string]string{
		"demo.test":                "https://demo.test/internal/plan?x=1",
		"editorial.demo.test":      "https://editorial.demo.test:8443/internal/plan?x=1",
		"Editorial.Demo.Test.:80":  "https://editorial.demo.test:8443/internal/plan?x=1",
		"[2001:db8::1]:80":         "https://[2001:db8::1]/internal/plan?x=1",
		"anything.example.org:123": "https://anything.example.org/internal/plan?x=1",
	} {
		req, _ := http.NewRequest(http.MethodPost, "http://"+redirect+"/internal/plan?x=1", nil)
		req.Host = host
		res, err := to(redirect, nil).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusPermanentRedirect || res.Header.Get("Location") != want {
			t.Errorf("%s: %d to %q, want 308 to %q", host, res.StatusCode, res.Header.Get("Location"), want)
		}
	}
}

// The log of an HTTP server only debugs the handshakes of TLS that fail; everything else it says warns.
func TestTheLogOfTheHTTPServer(t *testing.T) {
	var out strings.Builder
	log := newHTTPServer(slog.New(slog.NewTextHandler(&out, nil)), http.NotFoundHandler()).ErrorLog
	log.Print("http: TLS handshake error from 192.0.2.1:4711: EOF")
	log.Print("http: panic serving 192.0.2.1:4711: boom")
	if text := out.String(); strings.Contains(text, "handshake") || !strings.Contains(text, "level=WARN") ||
		!strings.Contains(text, "boom") {
		t.Errorf("the log:\n%s", text)
	}
}
