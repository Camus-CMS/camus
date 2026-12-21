package oidc

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	_ "crypto/sha256" // the hashes of the algorithms
	_ "crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The signature of the ID token (JSON Web Signature, RFC 7515) is checked with the keys the service publishes at the
// jwks_uri of its discovery document (JSON Web Key, RFC 7517). The algorithms are those of RFC 7518 and RFC 8037 with a
// key of the service's own: RSA (RS256 to RS512, PS256 to PS512), ECDSA (ES256 to ES512) and Ed25519 (EdDSA). An HMAC
// with the client secret (HS256) proves nothing Camus does not know itself and is refused, and so is none.

const (
	// refetchKeys: a token signed with a key that is not in the set read last makes the set be read again, at most
	// this often.
	refetchKeys = time.Minute
	// minRSABits: a shorter RSA key of the service is not taken. 2048 bits is what every common service signs with
	// (Google, Keycloak, Entra ID, Okta).
	minRSABits = 2048
)

// errUnknownKey means no key of the set fits the token: a key the service has added since the set was read, say.
var errUnknownKey = errors.New("no key of the service fits the token")

// algorithm is what an alg of the header asks of the key and how it checks the signature.
type algorithm struct {
	kty   string         // the type of key: RSA, EC or OKP
	hash  crypto.Hash    // of the signing input; 0 for Ed25519, which hashes itself
	pss   bool           // RSASSA-PSS instead of PKCS #1 v1.5
	curve elliptic.Curve // of an EC key
}

var algorithms = map[string]algorithm{
	"RS256":   {kty: "RSA", hash: crypto.SHA256},
	"RS384":   {kty: "RSA", hash: crypto.SHA384},
	"RS512":   {kty: "RSA", hash: crypto.SHA512},
	"PS256":   {kty: "RSA", hash: crypto.SHA256, pss: true},
	"PS384":   {kty: "RSA", hash: crypto.SHA384, pss: true},
	"PS512":   {kty: "RSA", hash: crypto.SHA512, pss: true},
	"ES256":   {kty: "EC", hash: crypto.SHA256, curve: elliptic.P256()},
	"ES384":   {kty: "EC", hash: crypto.SHA384, curve: elliptic.P384()},
	"ES512":   {kty: "EC", hash: crypto.SHA512, curve: elliptic.P521()},
	"EdDSA":   {kty: "OKP"},
	"Ed25519": {kty: "OKP"}, // the name of RFC 9864 for EdDSA with Ed25519
}

// publicKey is a key of the service to check signatures with.
type publicKey struct {
	id  string // kid
	alg string // the algorithm the set names for it; "" for any of its type
	kty string
	key crypto.PublicKey // *rsa.PublicKey, *ecdsa.PublicKey or ed25519.PublicKey
}

// jwk is a key of a JSON Web Key Set as the service writes it.
type jwk struct {
	Kty    string   `json:"kty"`
	Kid    string   `json:"kid"`
	Use    string   `json:"use"`
	Alg    string   `json:"alg"`
	KeyOps []string `json:"key_ops"`
	N      string   `json:"n"`
	E      string   `json:"e"`
	Crv    string   `json:"crv"`
	X      string   `json:"x"`
	Y      string   `json:"y"`
}

// parseKeySet reads a JSON Web Key Set and returns its keys for signatures; the others (for encryption, of a type or
// curve Camus does not check with, too short) it leaves out. A set without any is an error.
func parseKeySet(data []byte) ([]publicKey, error) {
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("not a set of keys: %w", err)
	}
	var keys []publicKey
	var skipped []string
	for i, raw := range set.Keys {
		var entry jwk
		if err := json.Unmarshal(raw, &entry); err != nil {
			skipped = append(skipped, fmt.Sprintf("key %d: %v", i, err))
			continue
		}
		key, err := entry.publicKey()
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("key %q: %v", entry.Kid, err))
			continue
		}
		if key != nil {
			keys = append(keys, *key)
		}
	}
	if len(keys) == 0 {
		if len(skipped) > 0 {
			return nil, fmt.Errorf("no key to check signatures with (%s)", strings.Join(skipped, "; "))
		}
		return nil, errors.New("no key to check signatures with")
	}
	return keys, nil
}

// publicKey returns the key of the entry; nil, nil for one that is not for signatures.
func (k jwk) publicKey() (*publicKey, error) {
	if k.Use != "" && k.Use != "sig" || k.KeyOps != nil && !slices.Contains(k.KeyOps, "verify") {
		return nil, nil
	}
	if k.Alg != "" {
		alg, known := algorithms[k.Alg]
		if !known {
			return nil, fmt.Errorf("the algorithm %q is not one Camus checks", k.Alg)
		}
		if alg.kty != k.Kty {
			return nil, fmt.Errorf("the algorithm %s is not for a key of type %s", k.Alg, k.Kty)
		}
	}
	var (
		key crypto.PublicKey
		err error
	)
	switch k.Kty {
	case "RSA":
		key, err = k.rsaKey()
	case "EC":
		key, err = k.ecKey()
	case "OKP":
		key, err = k.edKey()
	default:
		return nil, fmt.Errorf("the type %q is not one Camus checks with", k.Kty)
	}
	if err != nil {
		return nil, err
	}
	return &publicKey{id: k.Kid, alg: k.Alg, kty: k.Kty, key: key}, nil
}

func (k jwk) rsaKey() (*rsa.PublicKey, error) {
	modulus, err := bigInt(k.N)
	if err != nil {
		return nil, fmt.Errorf("n: %w", err)
	}
	exponent, err := bigInt(k.E)
	if err != nil {
		return nil, fmt.Errorf("e: %w", err)
	}
	if modulus.BitLen() < minRSABits {
		return nil, fmt.Errorf("an RSA key of %d bits is shorter than %d", modulus.BitLen(), minRSABits)
	}
	if !exponent.IsInt64() || exponent.Int64() < 3 || exponent.Int64() > 1<<31-1 || exponent.Bit(0) == 0 {
		return nil, errors.New("e is not an odd exponent of at most 31 bits")
	}
	return &rsa.PublicKey{N: modulus, E: int(exponent.Int64())}, nil
}

func (k jwk) ecKey() (*ecdsa.PublicKey, error) {
	curve, size := ecCurve(k.Crv)
	if curve == nil {
		return nil, fmt.Errorf("the curve %q is not one Camus checks with", k.Crv)
	}
	x, errX := base64.RawURLEncoding.DecodeString(k.X)
	y, errY := base64.RawURLEncoding.DecodeString(k.Y)
	if errX != nil || errY != nil || len(x) != size || len(y) != size {
		return nil, fmt.Errorf("x and y are not two coordinates of %d bytes", size)
	}
	return ecdsa.ParseUncompressedPublicKey(curve, slices.Concat([]byte{4}, x, y))
}

func (k jwk) edKey() (ed25519.PublicKey, error) {
	if k.Crv != "Ed25519" {
		return nil, fmt.Errorf("the curve %q is not one Camus checks with", k.Crv)
	}
	x, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil || len(x) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("x is not a key of %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(x), nil
}

func ecCurve(name string) (elliptic.Curve, int) {
	switch name {
	case "P-256":
		return elliptic.P256(), 32
	case "P-384":
		return elliptic.P384(), 48
	case "P-521":
		return elliptic.P521(), 66
	}
	return nil, 0
}

// bigInt reads a number of a key: unsigned, big-endian, base64url without padding (RFC 7518, 6.3.1).
func bigInt(field string) (*big.Int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(field)
	if err != nil || len(raw) == 0 {
		return nil, errors.New("not a number in base64url")
	}
	return new(big.Int).SetBytes(raw), nil
}

// jwsHeader is the protected header of the token.
type jwsHeader struct {
	Alg  string          `json:"alg"`
	Kid  string          `json:"kid"`
	Crit json.RawMessage `json:"crit"`
}

// checkSignature checks the signature of a token in the compact form (header.payload.signature) with the keys and
// returns its payload. It is errUnknownKey (wrapped) where none of the keys fits the header.
func checkSignature(token string, keys []publicKey) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("not a JWT")
	}
	rawHeader, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	var header jwsHeader
	if err := json.Unmarshal(rawHeader, &header); err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	alg, known := algorithms[header.Alg]
	switch {
	case !known:
		return nil, fmt.Errorf("signed with %q, not with a key of the service (RS256, PS256, ES256, EdDSA, …)",
			header.Alg)
	case len(header.Crit) > 0 && !bytes.Equal(header.Crit, []byte("null")):
		return nil, errors.New("the header names extensions Camus would have to understand (crit)")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("signature: %w", err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	signed := []byte(parts[0] + "." + parts[1])
	fitting := 0
	for _, key := range keys {
		if !fits(key, header, alg) {
			continue
		}
		fitting++
		if verifies(key, alg, signed, signature) {
			return payload, nil
		}
	}
	if fitting == 0 {
		return nil, fmt.Errorf("%w (kid %q, alg %s)", errUnknownKey, header.Kid, header.Alg)
	}
	return nil, errors.New("the signature does not hold")
}

// fits reports whether the key may check a signature of the header: of its kid, if it names one, of the type and the
// curve of the algorithm, and of the algorithm the set names for the key.
func fits(key publicKey, header jwsHeader, alg algorithm) bool {
	if header.Kid != "" && key.id != header.Kid || key.kty != alg.kty {
		return false
	}
	if key.alg != "" && key.alg != header.Alg && !(isEdDSA(key.alg) && isEdDSA(header.Alg)) {
		return false
	}
	if ec, ok := key.key.(*ecdsa.PublicKey); ok && ec.Curve != alg.curve {
		return false
	}
	return true
}

func isEdDSA(alg string) bool { return alg == "EdDSA" || alg == "Ed25519" }

// verifies checks the signature of signed with the key.
func verifies(key publicKey, alg algorithm, signed, signature []byte) bool {
	if alg.hash == 0 {
		pub, ok := key.key.(ed25519.PublicKey)
		return ok && ed25519.Verify(pub, signed, signature)
	}
	digest := alg.hash.New()
	digest.Write(signed)
	sum := digest.Sum(nil)
	switch pub := key.key.(type) {
	case *rsa.PublicKey:
		if alg.pss {
			return rsa.VerifyPSS(pub, alg.hash, sum, signature,
				&rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}) == nil
		}
		return rsa.VerifyPKCS1v15(pub, alg.hash, sum, signature) == nil
	case *ecdsa.PublicKey:
		// r and s, each as long as the order of the curve (RFC 7518, 3.4)
		size := (pub.Curve.Params().BitSize + 7) / 8
		if len(signature) != 2*size {
			return false
		}
		r := new(big.Int).SetBytes(signature[:size])
		s := new(big.Int).SetBytes(signature[size:])
		return ecdsa.Verify(pub, sum, r, s)
	}
	return false
}

// keysFor returns the keys of the service to check a token with, read from its jwks_uri at the first sign-in, again
// when the endpoints are read again (see discover), and when stale says that a token named a key the set lacked and the
// set is older than refetchKeys. If the service cannot be reached then, the keys read before stay.
func (p *provider) keysFor(ctx context.Context, ep *endpoints, stale bool) ([]publicKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	current := p.keys != nil && p.keysFrom == ep.JWKSURI && now.Sub(p.keysAt) < rediscover
	if current && (!stale || now.Sub(p.keysAt) < refetchKeys) {
		return p.keys, nil
	}
	keys, err := p.fetchKeys(ctx, ep.JWKSURI)
	if err != nil {
		if p.keys != nil && p.keysFrom == ep.JWKSURI {
			p.host.Logger().Warn("sign-in: reading the keys of the service again failed", "via", p.name, "err", err)
			return p.keys, nil
		}
		return nil, err
	}
	p.keys, p.keysFrom, p.keysAt = keys, ep.JWKSURI, now
	return keys, nil
}

func (p *provider) fetchKeys(ctx context.Context, address string) ([]publicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, application/jwk-set+json")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", address, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	keys, err := parseKeySet(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return keys, nil
}

// signedPayload checks the signature of the ID token with the keys of the service and returns its payload; a key the
// set lacks makes it read the set again once (the service has changed its keys).
func (p *provider) signedPayload(ctx context.Context, ep *endpoints, token string) ([]byte, error) {
	keys, err := p.keysFor(ctx, ep, false)
	if err != nil {
		return nil, fmt.Errorf("the keys of the service: %w", err)
	}
	payload, err := checkSignature(token, keys)
	if !errors.Is(err, errUnknownKey) {
		return payload, err
	}
	if keys, err = p.keysFor(ctx, ep, true); err != nil {
		return nil, fmt.Errorf("the keys of the service: %w", err)
	}
	return checkSignature(token, keys)
}
