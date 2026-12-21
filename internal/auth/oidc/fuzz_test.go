package oidc

import (
	"bytes"
	"encoding/base64"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/auth/oidc/oidctest"
)

// quietHost is the host of a provider whose log goes nowhere; the fuzz test calls nothing else of it.
type quietHost struct{ auth.Host }

func (quietHost) Logger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// FuzzIDToken reads what a service may sign as the payload of an ID token. Whatever it is, it is refused or names the
// issuer, the client, a subject and the nonce of the sign-in; what the provider reads of it then breaks nothing.
func FuzzIDToken(f *testing.F) {
	now := time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC)
	idp := &provider{
		name: "fuzz", issuers: []string{"https://id.example.com"}, clientID: "camus", domains: []string{"example.com"},
		groups:       &groupSettings{Claim: "realm_access.roles", Map: map[string]string{"editors": "editor"}},
		secondFactor: secondFactorSettings{AMR: []string{"mfa"}, ACR: []string{"2"}},
		host:         quietHost{}, now: func() time.Time { return now },
	}
	for _, payload := range []string{
		`{"iss":"https://id.example.com","aud":"camus","sub":"1","exp":1794470460,"iat":1794470400,"nonce":"n",` +
			`"email":"anna@example.com","email_verified":true,"amr":["pwd","mfa"],"acr":2}`,
		`{"iss":"https://id.example.com","aud":["camus","other"],"azp":"camus","sub":"2","exp":1794470460,` +
			`"nonce":"n","email":"ben@example.com","email_verified":"true","realm_access":{"roles":["editors","x"]}}`,
		`{"iss":"https://id.example.com","aud":"camus","sub":"3","exp":1e300,"iat":-1e300,"nonce":"n"}`,
	} {
		f.Add([]byte(payload), "n")
	}
	f.Fuzz(func(t *testing.T, payload []byte, nonce string) {
		got, err := idp.claimsOf(payload, nonce)
		if err != nil {
			return
		}
		if !slices.Contains(idp.issuers, got.Issuer) || !slices.Contains(got.Audience, idp.clientID) ||
			got.Subject == "" || got.Nonce != nonce {
			t.Fatalf("a token taken that is not for this sign-in: %+v", got)
		}
		idp.admits(got)
		idp.factorsOf(got)
		idp.groupsOf(got)
	})
}

// FuzzSignature reads what a service may publish as its set of keys and send as an ID token. Whatever both are, the
// token is refused, or its signature holds for a key of the set and what comes back is its payload.
func FuzzSignature(f *testing.F) {
	rsa, ec, ed := oidctest.RSA("r"), oidctest.EC("e", "ES256"), oidctest.Ed25519("d")
	set := oidctest.Set(rsa, ec, ed)
	claims := map[string]any{"iss": "https://id.example.com", "sub": "1"}
	for _, token := range []string{
		rsa.Sign(claims), ec.Sign(claims), ed.Sign(claims),
		rsa.SignWith(map[string]any{"alg": "RS256"}, claims),
		oidctest.EC("e", "ES384").Sign(claims),
		"eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"1"}`)) + ".",
	} {
		f.Add(set, token)
	}
	f.Add([]byte(`{"keys":[{"kty":"EC","crv":"P-256","x":"AA","y":"AA"},{"kty":"RSA","n":"AQAB","e":"AQAB"}]}`),
		ec.Sign(claims))
	f.Fuzz(func(t *testing.T, set []byte, token string) {
		keys, err := parseKeySet(set)
		if err != nil {
			return
		}
		payload, err := checkSignature(token, keys)
		if err != nil {
			return
		}
		parts := strings.Split(token, ".")
		want, _ := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
		if len(parts) != 3 || !bytes.Equal(payload, want) {
			t.Fatalf("a payload that is not the token's: %q", payload)
		}
	})
}
