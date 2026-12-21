// Package webauthn is the part of WebAuthn (Web Authentication, W3C) a passkey needs: at its registration the browser
// makes a key pair for the address of Camus (navigator.credentials.create), and at each sign-in it signs a challenge of
// the server with it (navigator.credentials.get). Camus asks for no attestation: it trusts no maker of authenticators
// and keeps no list of them, so of what an authenticator says at its registration only its data counts, the ID of the
// key, its public key and its flags; the statement of its maker is not read. Checked are the type, the challenge and
// the origin of the client data, the hash of the RP ID (the host the key is for), the flags (somebody present, and
// verified by PIN, fingerprint or face), the algorithm and the signature; the counter of signatures is the caller's,
// who keeps it. What is read of CBOR (RFC 8949) and COSE (RFC 9052, 9053) is the subset a passkey uses. The editors
// (internal/auth) and the visitors of the live sites (internal/visitor) sign in with it.
package webauthn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"unicode/utf8"
)

// The algorithms of COSE Camus accepts for a passkey, the preferred first.
const (
	coseES256 = -7   // ECDSA with P-256 and SHA-256
	coseEdDSA = -8   // Ed25519
	coseRS256 = -257 // RSASSA-PKCS1-v1_5 with SHA-256
)

// Algorithms are the algorithms of COSE a new passkey may use, the preferred first.
var Algorithms = []int{coseES256, coseEdDSA, coseRS256}

// The flags of the data of an authenticator.
const (
	flagUserPresent    = 0x01
	flagUserVerified   = 0x04
	flagBackupEligible = 0x08 // the key may be copied to other devices (a synced passkey)
	flagBackedUp       = 0x10
	flagAttested       = 0x40 // a new key follows (registration)
	flagExtensions     = 0x80
)

// MaxCredentialID is the longest ID of a key WebAuthn allows.
const MaxCredentialID = 1023

// ErrPasskey is what the browser sent where it is no valid answer of a passkey for this sign-in; the wrapped text says
// why, for the log.
var ErrPasskey = errors.New("the passkey did not answer as it should")

// Errorf is an ErrPasskey that says why.
func Errorf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrPasskey}, args...)...)
}

// Encoding is the encoding of the binary values of WebAuthn in JSON (base64url without padding).
var Encoding = base64.RawURLEncoding

// Answer is what the browser sends of a PublicKeyCredential, in the form of its toJSON(): the binary values in
// base64url. A registration brings AttestationObject, a sign-in AuthenticatorData, Signature and UserHandle.
type Answer struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Response struct {
		ClientDataJSON    string   `json:"clientDataJSON"`
		AttestationObject string   `json:"attestationObject"`
		Transports        []string `json:"transports"`
		AuthenticatorData string   `json:"authenticatorData"`
		Signature         string   `json:"signature"`
		UserHandle        string   `json:"userHandle"`
	} `json:"response"`
}

// Ceremony is what a registration or a sign-in with a passkey expects: the challenge the server gave, the RP ID and the
// origin of the browser, and the host of the browser where the RP ID is another one (see Pending.For), the RP ID it
// falls back to ("": none).
type Ceremony struct {
	Challenge []byte
	RPID      string
	Origin    string
	Own       string
}

// Only is the ceremony for a passkey of the RP ID, which keeps it: false where the ceremony takes no passkey of it.
func (c Ceremony) Only(rpID string) (Ceremony, bool) {
	if rpID == "" || rpID != c.RPID && rpID != c.Own {
		return Ceremony{}, false
	}
	c.RPID, c.Own = rpID, ""
	return c, true
}

// rpIDOf is the RP ID of the ceremony the key of the data is for.
func (c Ceremony) rpIDOf(data authData) (string, error) {
	for _, rpID := range []string{c.RPID, c.Own} {
		want := sha256.Sum256([]byte(rpID))
		if rpID != "" && subtle.ConstantTimeCompare(data.rpIDHash, want[:]) == 1 {
			return rpID, nil
		}
	}
	return "", Errorf("the key is not for %q", c.RPID)
}

// clientData is the part of the client data of WebAuthn that is checked.
type clientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

// checkClientData checks the client data of the answer: of the type ("webauthn.create", "webauthn.get"), with the
// challenge, from the origin, and not from a frame of another one.
func (c Ceremony) checkClientData(raw []byte, typ string) error {
	var data clientData
	if err := json.Unmarshal(raw, &data); err != nil {
		return Errorf("the client data cannot be read: %v", err)
	}
	if data.Type != typ {
		return Errorf("the client data is of type %q, not %q", data.Type, typ)
	}
	challenge, err := Encoding.DecodeString(data.Challenge)
	if err != nil || subtle.ConstantTimeCompare(challenge, c.Challenge) != 1 {
		return Errorf("the challenge is not the one of this sign-in")
	}
	if data.Origin != c.Origin {
		return Errorf("the origin is %q, not %q", data.Origin, c.Origin)
	}
	if data.CrossOrigin {
		return Errorf("the answer comes from a frame of another origin")
	}
	return nil
}

// authData is the data of an authenticator: the hash of the RP ID, the flags, the counter of signatures and, at a
// registration, the new key (its ID and its public key in COSE).
type authData struct {
	rpIDHash     []byte
	flags        byte
	signCount    uint32
	credentialID []byte
	publicKey    []byte
}

func parseAuthData(raw []byte) (authData, error) {
	if len(raw) < 37 {
		return authData{}, Errorf("the data of the authenticator is too short")
	}
	parsed := authData{rpIDHash: raw[:32], flags: raw[32], signCount: binary.BigEndian.Uint32(raw[33:37])}
	rest := raw[37:]
	if parsed.flags&flagAttested != 0 {
		if len(rest) < 18 {
			return authData{}, Errorf("the new key is cut off")
		}
		n := int(binary.BigEndian.Uint16(rest[16:18])) // after the AAGUID of the authenticator
		rest = rest[18:]
		if n == 0 || n > MaxCredentialID || len(rest) < n {
			return authData{}, Errorf("the ID of the new key is %d bytes long", n)
		}
		parsed.credentialID, rest = rest[:n], rest[n:]
		_, after, err := cborRead(rest, 0)
		if err != nil {
			return authData{}, Errorf("the public key cannot be read: %v", err)
		}
		parsed.publicKey, rest = rest[:len(rest)-len(after)], after
	}
	if parsed.flags&flagExtensions != 0 {
		_, after, err := cborRead(rest, 0)
		if err != nil {
			return authData{}, Errorf("the extensions cannot be read: %v", err)
		}
		rest = after
	}
	if len(rest) != 0 {
		return authData{}, Errorf("%d bytes too many after the data of the authenticator", len(rest))
	}
	return parsed, nil
}

// check checks the data for the ceremony and returns the RP ID the key is for: one of the ceremony, somebody was
// present, and the authenticator verified them (PIN, fingerprint, face).
func (c Ceremony) check(data authData) (string, error) {
	rpID, err := c.rpIDOf(data)
	if err != nil {
		return "", err
	}
	switch {
	case data.flags&flagUserPresent == 0:
		return "", Errorf("nobody was present")
	case data.flags&flagUserVerified == 0:
		return "", Errorf("the authenticator did not verify the person")
	case data.flags&flagBackedUp != 0 && data.flags&flagBackupEligible == 0:
		return "", Errorf("the key is backed up but may not be")
	}
	return rpID, nil
}

// synced says whether the key may be copied to other devices of the person.
func (d authData) synced() bool { return d.flags&flagBackupEligible != 0 }

// NewKey is a key a registration brings: its ID, its public key in COSE, the counter of signatures, whether it is
// synced, and the RP ID of the ceremony it is for.
type NewKey struct {
	ID        []byte
	PublicKey []byte
	SignCount uint32
	Synced    bool
	RPID      string
}

// VerifyRegistration checks the answer of the browser to navigator.credentials.create and returns the new key.
func (c Ceremony) VerifyRegistration(answer Answer) (NewKey, error) {
	clientDataJSON, err1 := Encoding.DecodeString(answer.Response.ClientDataJSON)
	attestation, err2 := Encoding.DecodeString(answer.Response.AttestationObject)
	if err := errors.Join(err1, err2); err != nil || answer.Type != "public-key" {
		return NewKey{}, Errorf("the answer is not one of a passkey")
	}
	if err := c.checkClientData(clientDataJSON, "webauthn.create"); err != nil {
		return NewKey{}, err
	}
	object, rest, err := cborRead(attestation, 0)
	if err != nil || len(rest) != 0 {
		return NewKey{}, Errorf("the attestation object cannot be read")
	}
	fields, _ := object.(map[any]any)
	raw, ok := fields["authData"].([]byte)
	if !ok {
		return NewKey{}, Errorf("the attestation object has no data of the authenticator")
	}
	// fmt and attStmt, the statement of the maker, are not read (see above)
	parsed, err := parseAuthData(raw)
	if err != nil {
		return NewKey{}, err
	}
	rpID, err := c.check(parsed)
	if err != nil {
		return NewKey{}, err
	}
	if parsed.credentialID == nil {
		return NewKey{}, Errorf("the answer brings no new key")
	}
	if answer.ID != Encoding.EncodeToString(parsed.credentialID) {
		return NewKey{}, Errorf("the ID of the answer is not the one of the key")
	}
	if _, err := parseCOSEKey(parsed.publicKey); err != nil {
		return NewKey{}, err
	}
	return NewKey{
		ID: parsed.credentialID, PublicKey: parsed.publicKey, SignCount: parsed.signCount, Synced: parsed.synced(),
		RPID: rpID,
	}, nil
}

// Assertion is what a sign-in with a passkey says of it: its counter of signatures (0: it keeps none), and whether it
// may be copied to other devices of the person.
type Assertion struct {
	SignCount uint32
	Synced    bool
}

// VerifyAssertion checks the answer of the browser to navigator.credentials.get with the public key (COSE) of the
// passkey. Whether the passkey is one of the account, and whether its counter went on, the caller checks; a ceremony
// with a host to fall back to (Own) the caller narrows to the RP ID of the passkey first (Only).
func (c Ceremony) VerifyAssertion(answer Answer, publicKey []byte) (Assertion, error) {
	clientDataJSON, err1 := Encoding.DecodeString(answer.Response.ClientDataJSON)
	raw, err2 := Encoding.DecodeString(answer.Response.AuthenticatorData)
	signature, err3 := Encoding.DecodeString(answer.Response.Signature)
	if err := errors.Join(err1, err2, err3); err != nil || answer.Type != "public-key" {
		return Assertion{}, Errorf("the answer is not one of a passkey")
	}
	if err := c.checkClientData(clientDataJSON, "webauthn.get"); err != nil {
		return Assertion{}, err
	}
	parsed, err := parseAuthData(raw)
	if err != nil {
		return Assertion{}, err
	}
	if _, err := c.check(parsed); err != nil {
		return Assertion{}, err
	}
	key, err := parseCOSEKey(publicKey)
	if err != nil {
		return Assertion{}, err
	}
	hash := sha256.Sum256(clientDataJSON)
	signed := make([]byte, 0, len(raw)+len(hash))
	if !key.verify(append(append(signed, raw...), hash[:]...), signature) {
		return Assertion{}, Errorf("the signature is wrong")
	}
	return Assertion{SignCount: parsed.signCount, Synced: parsed.synced()}, nil
}

// coseKey is a public key of COSE: its algorithm, and how it checks a signature.
type coseKey struct {
	alg    int
	verify func(data, signature []byte) bool
}

// parseCOSEKey reads a public key of one of the Algorithms.
func parseCOSEKey(raw []byte) (coseKey, error) {
	value, rest, err := cborRead(raw, 0)
	fields, ok := value.(map[any]any)
	if err != nil || len(rest) != 0 || !ok {
		return coseKey{}, Errorf("the public key is no key of COSE")
	}
	kty, _ := fields[int64(1)].(int64)
	alg, _ := fields[int64(3)].(int64)
	crv, _ := fields[int64(-1)].(int64)
	x, _ := fields[int64(-2)].([]byte)
	switch {
	case kty == 2 && alg == coseES256 && crv == 1: // EC2, P-256
		y, _ := fields[int64(-3)].([]byte)
		if len(x) != 32 || len(y) != 32 {
			return coseKey{}, Errorf("the key of P-256 has coordinates of the wrong length")
		}
		point := append(append([]byte{4}, x...), y...)
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
		if err != nil {
			return coseKey{}, Errorf("the key of P-256: %v", err)
		}
		return coseKey{alg: coseES256, verify: func(data, signature []byte) bool {
			hash := sha256.Sum256(data)
			return ecdsa.VerifyASN1(key, hash[:], signature)
		}}, nil
	case kty == 1 && alg == coseEdDSA && crv == 6: // OKP, Ed25519
		if len(x) != ed25519.PublicKeySize {
			return coseKey{}, Errorf("the key of Ed25519 has the wrong length")
		}
		key := ed25519.PublicKey(x)
		return coseKey{alg: coseEdDSA, verify: func(data, signature []byte) bool {
			return ed25519.Verify(key, data, signature)
		}}, nil
	case kty == 3 && alg == coseRS256: // RSA
		n, _ := fields[int64(-1)].([]byte)
		e, _ := fields[int64(-2)].([]byte)
		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e)
		if bits := modulus.BitLen(); bits < 2048 || bits > 8192 || len(e) > 4 || exponent.Int64() < 3 ||
			exponent.Bit(0) == 0 {
			return coseKey{}, Errorf("the key of RSA is too weak or not valid")
		}
		key := &rsa.PublicKey{N: modulus, E: int(exponent.Int64())}
		return coseKey{alg: coseRS256, verify: func(data, signature []byte) bool {
			hash := sha256.Sum256(data)
			return rsa.VerifyPKCS1v15(key, crypto.SHA256, hash[:], signature) == nil
		}}, nil
	}
	return coseKey{}, Errorf("the key is of type %d with algorithm %d, which Camus does not accept", kty, alg)
}

// cborMaxDepth limits how deep the data items of CBOR nest.
const cborMaxDepth = 8

// cborRead reads one data item of CBOR from the front of data and returns it with what follows: an unsigned or a
// negative integer as int64, a byte string as []byte, a text string as string, an array as []any, a map as map[any]any
// (whose keys are int64 or string), true, false and null (nil). Indefinite lengths, tags, floating-point numbers and
// other simple values are refused, and so is a map with a key twice: a passkey uses none of them.
func cborRead(data []byte, depth int) (any, []byte, error) {
	if depth > cborMaxDepth {
		return nil, nil, errors.New("cbor: nested too deep")
	}
	if len(data) > 0 && data[0]>>5 == 7 {
		return cborSimple(data)
	}
	major, arg, data, err := cborHead(data)
	if err != nil {
		return nil, nil, err
	}
	switch major {
	case 0, 1:
		if arg > math.MaxInt64 {
			return nil, nil, errors.New("cbor: integer too large")
		}
		if major == 1 {
			return -1 - int64(arg), data, nil
		}
		return int64(arg), data, nil
	case 2, 3:
		return cborString(major == 3, arg, data)
	case 4:
		return cborArray(arg, data, depth)
	case 5:
		return cborMap(arg, data, depth)
	}
	return nil, nil, fmt.Errorf("cbor: major type %d not accepted", major)
}

// cborHead reads the first byte of a data item and its argument: the value of an integer, or a length.
func cborHead(data []byte) (byte, uint64, []byte, error) {
	if len(data) == 0 {
		return 0, 0, nil, errors.New("cbor: cut off")
	}
	major, info := data[0]>>5, data[0]&0x1f
	data = data[1:]
	switch {
	case info < 24:
		return major, uint64(info), data, nil
	case info <= 27:
		size := 1 << (info - 24)
		if len(data) < size {
			return 0, 0, nil, errors.New("cbor: cut off")
		}
		var arg uint64
		for _, b := range data[:size] {
			arg = arg<<8 | uint64(b)
		}
		return major, arg, data[size:], nil
	}
	return 0, 0, nil, errors.New("cbor: indefinite length not accepted")
}

// cborSimple reads false, true or null; it refuses the other simple values and the floating-point numbers.
func cborSimple(data []byte) (any, []byte, error) {
	switch info := data[0] & 0x1f; info {
	case 20:
		return false, data[1:], nil
	case 21:
		return true, data[1:], nil
	case 22:
		return nil, data[1:], nil
	default:
		return nil, nil, fmt.Errorf("cbor: simple value or number %d not accepted", info)
	}
}

// cborString reads a byte string of length bytes, or a text string, which has to be UTF-8.
func cborString(text bool, length uint64, data []byte) (any, []byte, error) {
	if length > uint64(len(data)) {
		return nil, nil, errors.New("cbor: cut off")
	}
	value, rest := data[:length], data[length:]
	if !text {
		return value, rest, nil
	}
	if !utf8.Valid(value) {
		return nil, nil, errors.New("cbor: text is no UTF-8")
	}
	return string(value), rest, nil
}

// cborArray reads an array of count items.
func cborArray(count uint64, data []byte, depth int) (any, []byte, error) {
	if count > uint64(len(data)) { // every item takes a byte at least
		return nil, nil, errors.New("cbor: cut off")
	}
	items := make([]any, 0, count)
	for range count {
		var item any
		var err error
		if item, data, err = cborRead(data, depth+1); err != nil {
			return nil, nil, err
		}
		items = append(items, item)
	}
	return items, data, nil
}

// cborMap reads a map of count pairs, whose keys are integers or texts, each once.
func cborMap(count uint64, data []byte, depth int) (any, []byte, error) {
	if count > uint64(len(data))/2 { // every pair takes two bytes at least
		return nil, nil, errors.New("cbor: cut off")
	}
	fields := make(map[any]any, count)
	for range count {
		var key, value any
		var err error
		if key, data, err = cborRead(data, depth+1); err != nil {
			return nil, nil, err
		}
		switch key.(type) {
		case int64, string:
		default:
			return nil, nil, errors.New("cbor: a key of a map is neither integer nor text")
		}
		if _, twice := fields[key]; twice {
			return nil, nil, fmt.Errorf("cbor: the key %v twice", key)
		}
		if value, data, err = cborRead(data, depth+1); err != nil {
			return nil, nil, err
		}
		fields[key] = value
	}
	return fields, data, nil
}
