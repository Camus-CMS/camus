package transport

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// strict is a policy as a program of its own brings one: TLS 1.3 and the curve P-256 alone.
type strict struct{}

func (strict) Server(config *tls.Config) { strict{}.Client(config) }
func (strict) Client(config *tls.Config) {
	config.MinVersion = tls.VersionTLS13
	config.CurvePreferences = []tls.CurveID{tls.CurveP256}
}
func (strict) Details() map[string]any { return map[string]any{"min_version": "1.3"} }

// Without a policy the configurations of TLS have TLS 1.2 at least; with one, its parameters, until it is taken back.
func TestThePolicyOfTheProcess(t *testing.T) {
	defer Use(nil)
	if config := Server(&tls.Config{MinVersion: tls.VersionTLS10}); config.MinVersion != tls.VersionTLS12 {
		t.Errorf("TLS 1.0 asked for: %x", config.MinVersion)
	}
	if config := Client(nil); config.MinVersion != tls.VersionTLS12 || config.CurvePreferences != nil ||
		Details() != nil {
		t.Errorf("without a policy: %+v %v", config, Details())
	}
	Use(strict{})
	roots := Client(&tls.Config{ServerName: "camus.test"})
	if roots.MinVersion != tls.VersionTLS13 || roots.ServerName != "camus.test" ||
		!slices.Equal(roots.CurvePreferences, []tls.CurveID{tls.CurveP256}) {
		t.Errorf("a client with the policy: %+v", roots)
	}
	if config := HTTPClient(0).Transport.(*http.Transport).TLSClientConfig; config.MinVersion != tls.VersionTLS13 {
		t.Errorf("the transport of HTTP: %+v", config)
	}
	if Server(&tls.Config{}).MinVersion != tls.VersionTLS13 || Details()["min_version"] != "1.3" {
		t.Errorf("a server with the policy: %v", Details())
	}
	Use(nil)
	if Client(nil).MinVersion != tls.VersionTLS12 {
		t.Error("the policy taken back")
	}
}

// Only hosts on the internet are public: not the computer itself, a private network, the metadata of a cloud or what
// is reserved, written in IPv4, IPv6 or IPv4 inside IPv6.
func TestOnlyAddressesOnTheInternetArePublic(t *testing.T) {
	for address, public := range map[string]bool{
		"93.184.215.14": true, "2606:2800:21f:cb07:6820:80da:af6b:8b2c": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.0.1": false, "172.16.5.4": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "::1": false, "fd00::1": false, "fe80::1": false,
		"::ffff:10.0.0.1": false, "64:ff9b::a00:1": false, "224.0.0.1": false,
	} {
		if got := PublicAddress(netip.MustParseAddr(address)); got != public {
			t.Errorf("%s: %v, want %v", address, got, public)
		}
	}
}

// A transport of PublicHTTP connects to no address of the computer itself, and says why.
func TestThePublicTransportRefusesTheComputerItself(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	client := &http.Client{Transport: PublicHTTP()}
	response, err := client.Get(server.URL)
	if err == nil {
		response.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "no address on the internet") {
		t.Errorf("a request to %s: %v", server.URL, err)
	}
}
