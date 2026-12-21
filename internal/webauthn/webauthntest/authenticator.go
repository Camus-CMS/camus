// Package webauthntest is a passkey for the tests, as a browser and its device give it: it answers the options of the
// server as navigator.credentials.create and navigator.credentials.get do.
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/camus-cms/camus/internal/webauthn"
)

// The flags of the data of an authenticator.
const (
	flagUserPresent    = 0x01
	flagUserVerified   = 0x04
	flagBackupEligible = 0x08
	flagBackedUp       = 0x10
	flagAttested       = 0x40
)

// Pairs is a map of CBOR, written in the order of its pairs: key, value, key, value.
type Pairs []any

// CBOR writes what the tests need of CBOR: integers, byte and text strings, maps and booleans.
func CBOR(value any) []byte {
	head := func(major byte, arg uint64) []byte {
		switch {
		case arg < 24:
			return []byte{major<<5 | byte(arg)}
		case arg < 1<<8:
			return []byte{major<<5 | 24, byte(arg)}
		case arg < 1<<16:
			return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(arg))
		}
		return binary.BigEndian.AppendUint32([]byte{major<<5 | 26}, uint32(arg))
	}
	switch item := value.(type) {
	case int:
		if item >= 0 {
			return head(0, uint64(item))
		}
		return head(1, uint64(-1-item))
	case []byte:
		return append(head(2, uint64(len(item))), item...)
	case string:
		return append(head(3, uint64(len(item))), item...)
	case Pairs:
		out := head(5, uint64(len(item)/2))
		for _, item := range item {
			out = append(out, CBOR(item)...)
		}
		return out
	case bool:
		if item {
			return []byte{0xf5}
		}
		return []byte{0xf4}
	}
	panic(fmt.Sprintf("webauthntest.CBOR: %T", value))
}

// Offer is what a server asks the browser, in JSON: to make a passkey, or for one, with the sealed state its answer
// goes back with.
type Offer struct {
	Token   string `json:"token"`
	Options struct {
		Challenge          string                   `json:"challenge"`
		RPID               string                   `json:"rpId"`
		RP                 webauthn.RelyingParty    `json:"rp"`
		User               webauthn.User            `json:"user"`
		AllowCredentials   []webauthn.CredentialRef `json:"allowCredentials"`
		ExcludeCredentials []webauthn.CredentialRef `json:"excludeCredentials"`
		Hints              []string                 `json:"hints"`
	} `json:"options"`
}

// Challenge is an offer with the challenge only.
func Challenge(challenge []byte) Offer {
	var offer Offer
	offer.Options.Challenge = webauthn.Encoding.EncodeToString(challenge)
	return offer
}

// Authenticator is a passkey: a key of P-256 for the host example.com, which the browser reaches at
// http://example.com.
type Authenticator struct {
	t      testing.TB
	key    *ecdsa.PrivateKey
	RawID  []byte
	Handle []byte // the handle of the account, from its registration
	Origin string
	RPID   string
	Count  uint32 // its counter of signatures; 0: it keeps none
	Synced bool
	Silent bool // it does not verify the person
}

// New makes a passkey; synced: one that may be copied to other devices of the person.
func New(t testing.TB, synced bool) *Authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &Authenticator{t: t, key: key, RawID: id, Origin: "http://example.com", RPID: "example.com", Synced: synced}
}

// ID is the ID of the passkey in base64url, as the answers name it and an account keeps it.
func (a *Authenticator) ID() string { return webauthn.Encoding.EncodeToString(a.RawID) }

// COSEKey is the public key of the passkey in COSE, as its registration gives it.
func (a *Authenticator) COSEKey() []byte {
	point, err := a.key.PublicKey.Bytes()
	if err != nil {
		a.t.Fatal(err)
	}
	return CBOR(Pairs{1, 2, 3, -7, -1, 1, -2, point[1:33], -3, point[33:]})
}

// PublicKey is the public key of the passkey in COSE and base64url, as an account keeps it.
func (a *Authenticator) PublicKey() string { return webauthn.Encoding.EncodeToString(a.COSEKey()) }

// Data is the data of the authenticator for its next signature; attested: with the key, for a registration.
func (a *Authenticator) Data(attested bool) []byte {
	hash := sha256.Sum256([]byte(a.RPID))
	flags := byte(flagUserPresent)
	if !a.Silent {
		flags |= flagUserVerified
	}
	if a.Synced {
		flags |= flagBackupEligible | flagBackedUp
	}
	if attested {
		flags |= flagAttested
	}
	if a.Count > 0 {
		a.Count++
	}
	out := binary.BigEndian.AppendUint32(append(hash[:], flags), a.Count)
	if attested {
		out = binary.BigEndian.AppendUint16(append(out, make([]byte, 16)...), uint16(len(a.RawID)))
		out = append(append(out, a.RawID...), a.COSEKey()...)
	}
	return out
}

// ClientData is the client data the browser signs for a ceremony of the type with the challenge (base64url).
func (a *Authenticator) ClientData(typ, challenge string) []byte {
	data, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": a.Origin})
	return data
}

// Create answers an offer to make a passkey, as navigator.credentials.create does.
func (a *Authenticator) Create(offer Offer) webauthn.Answer {
	a.Handle, _ = webauthn.Encoding.DecodeString(offer.Options.User.ID)
	var out webauthn.Answer
	out.ID, out.Type = a.ID(), "public-key"
	out.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(a.ClientData("webauthn.create",
		offer.Options.Challenge))
	out.Response.AttestationObject = webauthn.Encoding.EncodeToString(CBOR(Pairs{
		"fmt", "none", "attStmt", Pairs{}, "authData", a.Data(true),
	}))
	out.Response.Transports = []string{"internal", "carrier-pigeon"}
	return out
}

// Get answers an offer for a passkey, as navigator.credentials.get does.
func (a *Authenticator) Get(offer Offer) webauthn.Answer {
	clientData := a.ClientData("webauthn.get", offer.Options.Challenge)
	data := a.Data(false)
	hash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(slices.Clone(data), hash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		a.t.Fatal(err)
	}
	var out webauthn.Answer
	out.ID, out.Type = a.ID(), "public-key"
	out.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(clientData)
	out.Response.AuthenticatorData = webauthn.Encoding.EncodeToString(data)
	out.Response.Signature = webauthn.Encoding.EncodeToString(signature)
	out.Response.UserHandle = webauthn.Encoding.EncodeToString(a.Handle)
	return out
}
