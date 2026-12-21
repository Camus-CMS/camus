package webauthn_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/camus-cms/camus/internal/webauthn"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

// fuzzCeremony is the registration or sign-in the fuzz tests answer, with its offer.
func fuzzCeremony() (webauthn.Ceremony, webauthntest.Offer) {
	check := webauthn.Ceremony{
		Challenge: []byte("0123456789abcdef0123"), RPID: "example.com", Origin: "http://example.com",
	}
	offer := webauthntest.Challenge(check.Challenge)
	return check, offer
}

// FuzzPasskeyRegistration reads what a browser may send at the registration of a passkey: the ID of the key, the
// client data and the attestation object. Whatever it is, it is refused as no answer of a passkey, or gives a new key
// with that ID and a public key that Camus accepts.
func FuzzPasskeyRegistration(f *testing.F) {
	check, offer := fuzzCeremony()
	for _, synced := range []bool{false, true} {
		answer := webauthntest.New(f, synced).Create(offer)
		clientData, _ := webauthn.Encoding.DecodeString(answer.Response.ClientDataJSON)
		attestation, _ := webauthn.Encoding.DecodeString(answer.Response.AttestationObject)
		f.Add(answer.ID, clientData, attestation)
	}
	f.Fuzz(func(t *testing.T, id string, clientData, attestation []byte) {
		var answer webauthn.Answer
		answer.ID, answer.Type = id, "public-key"
		answer.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(clientData)
		answer.Response.AttestationObject = webauthn.Encoding.EncodeToString(attestation)
		made, err := check.VerifyRegistration(answer)
		if err != nil {
			if !errors.Is(err, webauthn.ErrPasskey) {
				t.Fatalf("refused otherwise than as no answer of a passkey: %v", err)
			}
			return
		}
		if _, _, err := webauthn.ParseCOSEKey(made.PublicKey); err != nil || webauthn.Encoding.EncodeToString(made.ID) != id ||
			len(made.ID) > webauthn.MaxCredentialID {
			t.Fatalf("a key taken that is not one: %+v %v", made, err)
		}
	})
}

// FuzzPasskeyAssertion reads what a browser may send at a sign-in with a passkey: the client data, the data of the
// authenticator and the signature. Whatever it is, it is refused as no answer of a passkey, or the key signed it.
func FuzzPasskeyAssertion(f *testing.F) {
	check, offer := fuzzCeremony()
	device := webauthntest.New(f, false)
	answer := device.Get(offer)
	decoded := func(text string) []byte { data, _ := webauthn.Encoding.DecodeString(text); return data }
	f.Add(decoded(answer.Response.ClientDataJSON), decoded(answer.Response.AuthenticatorData),
		decoded(answer.Response.Signature))
	publicKey := device.COSEKey()
	f.Fuzz(func(t *testing.T, clientData, data, signature []byte) {
		var answer webauthn.Answer
		answer.Type = "public-key"
		answer.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(clientData)
		answer.Response.AuthenticatorData = webauthn.Encoding.EncodeToString(data)
		answer.Response.Signature = webauthn.Encoding.EncodeToString(signature)
		if _, err := check.VerifyAssertion(answer, publicKey); err != nil && !errors.Is(err, webauthn.ErrPasskey) {
			t.Fatalf("refused otherwise than as no answer of a passkey: %v", err)
		}
	})
}

// FuzzCBOR reads one data item of CBOR. Whatever the bytes are, they are refused, or what follows the item is the end
// of them.
func FuzzCBOR(f *testing.F) {
	f.Add(cbor(pairs{"a", -300, 1, []byte{1, 2}, "t", true}))
	f.Add([]byte{0x83, 0x01, 0x61, 0x78, 0xf6}) // [1, "x", null]
	f.Add([]byte{0x9b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add(webauthntest.New(f, false).COSEKey())
	f.Fuzz(func(t *testing.T, data []byte) {
		_, rest, err := webauthn.CBORRead(data, 0)
		if err == nil && !bytes.HasSuffix(data, rest) {
			t.Fatalf("what follows is not the end of the data: %x of %x", rest, data)
		}
	})
}

// FuzzCOSEKey reads a public key of COSE, as a passkey registers it. Whatever the bytes are, they are refused as no
// key of a passkey, or give a key of one of the algorithms Camus accepts.
func FuzzCOSEKey(f *testing.F) {
	f.Add(webauthntest.New(f, false).COSEKey())
	f.Add(cbor(pairs{1, 1, 3, eddsa, -1, 6, -2, make([]byte, 32)}))
	f.Add(cbor(pairs{1, 3, 3, rs256, -1, append([]byte{0x80}, make([]byte, 255)...), -2, []byte{1, 0, 1}}))
	f.Fuzz(func(t *testing.T, raw []byte) {
		alg, verify, err := webauthn.ParseCOSEKey(raw)
		switch {
		case err != nil && !errors.Is(err, webauthn.ErrPasskey):
			t.Fatalf("refused otherwise than as no key of a passkey: %v", err)
		case err == nil && !slices.Contains(webauthn.Algorithms, alg):
			t.Fatalf("a key of algorithm %d", alg)
		case err == nil:
			verify([]byte("data"), make([]byte, 64))
		}
	})
}
