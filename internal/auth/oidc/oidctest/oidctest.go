// Package oidctest signs ID tokens for the tests of a sign-in through OpenID Connect, as a service does, and serves the
// keys that check them.
package oidctest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"time"
)

// Key is a key a service signs with: its kid, its alg and the private key.
type Key struct {
	ID      string
	Alg     string // RS256, PS256, ES256, ES384, EdDSA
	Private crypto.Signer
}

var (
	rsaOnce sync.Once
	rsaKey  *rsa.PrivateKey
)

// RSA returns a key of 2048 bits for RS256, the same in every test of the process (making one takes a while).
func RSA(id string) Key {
	rsaOnce.Do(func() {
		var err error
		if rsaKey, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
			panic(err)
		}
	})
	return Key{ID: id, Alg: "RS256", Private: rsaKey}
}

// EC returns a new key of the curve of alg (ES256, ES384, ES512).
func EC(id, alg string) Key {
	curves := map[string]elliptic.Curve{"ES256": elliptic.P256(), "ES384": elliptic.P384(), "ES512": elliptic.P521()}
	curve := curves[alg]
	private, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		panic(err)
	}
	return Key{ID: id, Alg: alg, Private: private}
}

// Ed25519 returns a new key for EdDSA.
func Ed25519(id string) Key {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return Key{ID: id, Alg: "EdDSA", Private: private}
}

// Sign makes a token of the claims with the key, its kid and alg in the header.
func (k Key) Sign(claims any) string {
	return k.SignWith(map[string]any{"alg": k.Alg, "kid": k.ID, "typ": "JWT"}, claims)
}

// SignWith makes a token of the claims with the key and the header as given.
func (k Key) SignWith(header map[string]any, claims any) string {
	head, err := json.Marshal(header)
	if err != nil {
		panic(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	signed := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(payload)
	return signed + "." + base64.RawURLEncoding.EncodeToString(k.signature([]byte(signed)))
}

func (k Key) signature(signed []byte) []byte {
	hash := map[string]crypto.Hash{"ES384": crypto.SHA384, "ES512": crypto.SHA512}[k.Alg]
	if hash == 0 {
		hash = crypto.SHA256
	}
	switch private := k.Private.(type) {
	case ed25519.PrivateKey:
		return ed25519.Sign(private, signed)
	case *rsa.PrivateKey:
		sum := sha256.Sum256(signed)
		var (
			out []byte
			err error
		)
		if k.Alg == "PS256" {
			out, err = rsa.SignPSS(rand.Reader, private, crypto.SHA256, sum[:],
				&rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		} else {
			out, err = rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, sum[:])
		}
		if err != nil {
			panic(err)
		}
		return out
	case *ecdsa.PrivateKey:
		digest := hash.New()
		digest.Write(signed)
		first, second, err := ecdsa.Sign(rand.Reader, private, digest.Sum(nil))
		if err != nil {
			panic(err)
		}
		size := (private.Curve.Params().BitSize + 7) / 8
		out := make([]byte, 2*size)
		first.FillBytes(out[:size])
		second.FillBytes(out[size:])
		return out
	}
	panic("oidctest: no key")
}

// JWK is the public key as a service publishes it in its set.
func (k Key) JWK() map[string]any {
	out := map[string]any{"kid": k.ID, "use": "sig", "alg": k.Alg}
	switch public := k.Private.Public().(type) {
	case *rsa.PublicKey:
		out["kty"], out["n"], out["e"] = "RSA", b64(public.N.Bytes()), b64(big.NewInt(int64(public.E)).Bytes())
	case *ecdsa.PublicKey:
		raw, err := public.Bytes()
		if err != nil {
			panic(err)
		}
		size := (len(raw) - 1) / 2
		out["kty"], out["crv"] = "EC", public.Curve.Params().Name
		out["x"], out["y"] = b64(raw[1:1+size]), b64(raw[1+size:])
	case ed25519.PublicKey:
		out["kty"], out["crv"], out["x"] = "OKP", "Ed25519", b64(public)
	}
	return out
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Set is the JSON Web Key Set of the keys.
func Set(keys ...Key) []byte {
	list := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		list = append(list, k.JWK())
	}
	out, err := json.Marshal(map[string]any{"keys": list})
	if err != nil {
		panic(err)
	}
	return out
}

// Keys serves the set of the keys current at the time of the request (they may change during a test), and counts
// how often it was read.
type Keys struct {
	mu    sync.Mutex
	keys  []Key
	reads int
}

// NewKeys serves the keys.
func NewKeys(keys ...Key) *Keys { return &Keys{keys: keys} }

// Publish replaces the keys the set holds.
func (s *Keys) Publish(keys ...Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = keys
}

// Reads says how often the set was read.
func (s *Keys) Reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

func (s *Keys) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	s.reads++
	set := Set(s.keys...)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/jwk-set+json")
	_, _ = w.Write(set)
}

// Service is an OpenID Connect service for the tests of other packages: discovery, an authorization endpoint that
// signs in at once whom Claims names and sends the browser back with a code, a token endpoint that checks code, client
// (camus), secret (Secret), redirect URI and the PKCE verifier, and the set of its key.
type Service struct {
	*httptest.Server
	key Key

	mu        sync.Mutex
	claims    map[string]any // of the ID token; nonce, iss, aud, exp and iat are filled in unless set
	challenge string
	nonce     string
	redirect  string
	cancel    bool
}

// Secret is the client secret the token endpoint of Service takes.
const Secret = "secret"

// NewService starts a service; it ends with the test.
func NewService(test interface{ Cleanup(func()) }) *Service {
	fake := &Service{key: RSA("k1"), claims: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 fake.URL,
			"authorization_endpoint": fake.URL + "/authorize",
			"token_endpoint":         fake.URL + "/token",
			"jwks_uri":               fake.URL + "/keys",
		})
	})
	mux.Handle("GET /keys", NewKeys(fake.key))
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		fake.mu.Lock()
		fake.challenge, fake.nonce, fake.redirect = query.Get("code_challenge"), query.Get("nonce"),
			query.Get("redirect_uri")
		answer := url.Values{"code": {"the-code"}, "state": {query.Get("state")}}
		if fake.cancel {
			answer = url.Values{"error": {"access_denied"}, "state": {query.Get("state")}}
		}
		fake.mu.Unlock()
		http.Redirect(w, r, query.Get("redirect_uri")+"?"+answer.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("code") != "the-code" || r.PostForm.Get("client_id") != "camus" ||
			r.PostForm.Get("client_secret") != Secret || r.PostForm.Get("redirect_uri") != fake.redirect ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != fake.challenge {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		claims := map[string]any{
			"iss": fake.URL, "aud": "camus", "nonce": fake.nonce,
			"exp": time.Now().Add(5 * time.Minute).Unix(), "iat": time.Now().Unix(),
		}
		maps.Copy(claims, fake.claims)
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": fake.key.Sign(claims), "token_type": "Bearer"})
	})
	fake.Server = httptest.NewServer(mux)
	test.Cleanup(fake.Close)
	return fake
}

// SignIn makes the service sign in the person of the claims (sub, email, email_verified, name, ...) from now on.
func (s *Service) SignIn(claims map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims, s.cancel = claims, false
}

// Cancel makes the person cancel at the service from now on.
func (s *Service) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel = true
}
