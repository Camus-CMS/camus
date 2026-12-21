package server

import "testing"

// The port of an address made with the Host of a request is a number, or there is none: what else it held would be
// the host of the address.
func TestThePortOfTheHostIsANumber(t *testing.T) {
	for host, want := range map[string]string{
		"camus.test:8443": ":8443", "camus.test": "", "[::1]:80": ":80", "camus.test:8443@evil.test": "",
	} {
		if got := portOf(host); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
}
