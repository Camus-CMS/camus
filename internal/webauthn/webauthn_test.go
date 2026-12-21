package webauthn_test

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/webauthn"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

// cbor and pairs write CBOR, as webauthntest does.
var cbor = webauthntest.CBOR

type pairs = webauthntest.Pairs

// The algorithms of COSE of the keys of the tests.
const (
	es256 = webauthn.COSEES256
	eddsa = webauthn.COSEEdDSA
	rs256 = webauthn.COSERS256
)

func TestTheAnswerOfANewPasskeyIsChecked(t *testing.T) {
	check := webauthn.Ceremony{
		Challenge: []byte("0123456789abcdef0123"), RPID: "example.com", Origin: "http://example.com",
	}
	offer := webauthntest.Challenge(check.Challenge)
	key := webauthntest.New(t, true)
	made, err := check.VerifyRegistration(key.Create(offer))
	if err != nil || string(made.ID) != string(key.RawID) || !made.Synced || string(made.PublicKey) != string(key.COSEKey()) {
		t.Fatalf("a right answer: %+v %v", made, err)
	}
	for name, spoil := range map[string]func(a *webauthntest.Authenticator, answer *webauthn.Answer){
		"another challenge": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			other := offer
			other.Options.Challenge = webauthn.Encoding.EncodeToString([]byte("another challenge!!"))
			*answer = a.Create(other)
		},
		"another origin": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			a.Origin = "https://example.com"
			*answer = a.Create(offer)
		},
		"another host": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			a.RPID = "camus.example.com"
			*answer = a.Create(offer)
		},
		"nobody verified": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			a.Silent = true
			*answer = a.Create(offer)
		},
		"the type of a sign-in": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			answer.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(a.ClientData("webauthn.get", offer.Options.Challenge))
		},
		"from a frame": func(_ *webauthntest.Authenticator, answer *webauthn.Answer) {
			answer.Response.ClientDataJSON = webauthn.Encoding.EncodeToString([]byte(`{"type":"webauthn.create","challenge":"` +
				offer.Options.Challenge + `","origin":"http://example.com","crossOrigin":true}`))
		},
		"another ID": func(_ *webauthntest.Authenticator, answer *webauthn.Answer) { answer.ID = "AAAA" },
		"no key": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			answer.Response.AttestationObject = webauthn.Encoding.EncodeToString(cbor(pairs{
				"fmt", "none", "attStmt", pairs{}, "authData", a.Data(false),
			}))
		},
		"bytes too many": func(a *webauthntest.Authenticator, answer *webauthn.Answer) {
			answer.Response.AttestationObject = webauthn.Encoding.EncodeToString(cbor(pairs{
				"fmt", "none", "attStmt", pairs{}, "authData", append(a.Data(true), 0),
			}))
		},
	} {
		a := webauthntest.New(t, false)
		answer := a.Create(offer)
		spoil(a, &answer)
		if _, err := check.VerifyRegistration(answer); !errors.Is(err, webauthn.ErrPasskey) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheSignatureOfAPasskeyIsChecked(t *testing.T) {
	check := webauthn.Ceremony{
		Challenge: []byte("0123456789abcdef0123"), RPID: "example.com", Origin: "http://example.com",
	}
	offer := webauthntest.Challenge(check.Challenge)
	key := webauthntest.New(t, false)
	key.Count = 41
	answer := key.Get(offer)
	data, err := check.VerifyAssertion(answer, key.COSEKey())
	if err != nil || data.SignCount != 42 || data.Synced {
		t.Fatalf("a right answer: %+v %v", data, err)
	}
	other := webauthntest.New(t, false)
	if _, err := check.VerifyAssertion(answer, other.COSEKey()); !errors.Is(err, webauthn.ErrPasskey) {
		t.Errorf("another key: %v", err)
	}
	answer.Response.ClientDataJSON = webauthn.Encoding.EncodeToString(key.ClientData("webauthn.get", webauthn.Encoding.EncodeToString([]byte("x"))))
	if _, err := check.VerifyAssertion(answer, key.COSEKey()); !errors.Is(err, webauthn.ErrPasskey) {
		t.Errorf("another challenge: %v", err)
	}
}

// A ceremony for another RP ID than the host of the browser (related origins) takes the passkeys of either and says
// which one a new passkey is for; narrowed to a passkey, it takes that RP ID alone.
func TestACeremonyForTheRelatedOrigins(t *testing.T) {
	begun, err := webauthn.Begin("https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if begun.For("") != begun || begun.For("example.com") != begun {
		t.Errorf("the host of the browser changes the ceremony: %+v", begun.For("example.com"))
	}
	pending := begun.For("example.de")
	if pending.RPID != "example.de" || pending.Own != "example.com" || pending.For("example.de") != pending {
		t.Fatalf("the ceremony for example.de: %+v", pending)
	}
	check, ok := pending.Ceremony()
	if !ok || check.RPID != "example.de" || check.Own != "example.com" {
		t.Fatalf("the ceremony: %+v %v", check, ok)
	}
	offer := webauthntest.Challenge(check.Challenge)
	for _, rpID := range []string{"example.de", "example.com"} {
		key := webauthntest.New(t, false)
		key.Origin, key.RPID = "https://example.com", rpID
		made, err := check.VerifyRegistration(key.Create(offer))
		if err != nil || made.RPID != rpID {
			t.Errorf("a passkey for %s: %+v %v", rpID, made, err)
		}
		only, ok := check.Only(rpID)
		if !ok || only.RPID != rpID || only.Own != "" {
			t.Fatalf("the ceremony for a passkey of %s: %+v %v", rpID, only, ok)
		}
		if _, err := only.VerifyAssertion(key.Get(offer), key.COSEKey()); err != nil {
			t.Errorf("signing in with the passkey for %s: %v", rpID, err)
		}
		other, _ := check.Only(map[string]string{"example.de": "example.com", "example.com": "example.de"}[rpID])
		if _, err := other.VerifyAssertion(key.Get(offer), key.COSEKey()); !errors.Is(err, webauthn.ErrPasskey) {
			t.Errorf("the passkey for %s in the ceremony of the other host: %v", rpID, err)
		}
	}
	stranger := webauthntest.New(t, false)
	stranger.Origin, stranger.RPID = "https://example.com", "example.org"
	if _, err := check.VerifyRegistration(stranger.Create(offer)); !errors.Is(err, webauthn.ErrPasskey) {
		t.Errorf("a passkey for example.org: %v", err)
	}
	for _, rpID := range []string{"example.org", ""} {
		if _, ok := check.Only(rpID); ok {
			t.Errorf("the ceremony takes a passkey of %q", rpID)
		}
	}
}

func TestTheKeysOfEd25519AndRSACount(t *testing.T) {
	message := []byte("authenticator data and the hash of the client data")
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	_, edVerify, err := webauthn.ParseCOSEKey(cbor(pairs{1, 1, 3, eddsa, -1, 6, -2, []byte(public)}))
	if err != nil || !edVerify(message, ed25519.Sign(private, message)) || edVerify(message, make([]byte, 64)) {
		t.Errorf("Ed25519: %v", err)
	}
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	hash := sha256.Sum256(message)
	signature, _ := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, hash[:])
	exponent := big.NewInt(int64(rsaKey.E)).Bytes()
	_, rsaVerify, err := webauthn.ParseCOSEKey(cbor(pairs{1, 3, 3, rs256, -1, rsaKey.N.Bytes(), -2, exponent}))
	if err != nil || !rsaVerify(message, signature) || rsaVerify(append(message, '!'), signature) {
		t.Errorf("RSA: %v", err)
	}
	weak, _ := rsa.GenerateKey(rand.Reader, 1024)
	if _, _, err := webauthn.ParseCOSEKey(cbor(pairs{1, 3, 3, rs256, -1, weak.N.Bytes(), -2, exponent})); err == nil {
		t.Error("a key of RSA with 1024 bits")
	}
	if _, _, err := webauthn.ParseCOSEKey(cbor(pairs{1, 2, 3, -35, -1, 2, -2, make([]byte, 48), -3, make([]byte, 48)})); err == nil ||
		!strings.Contains(err.Error(), "does not accept") {
		t.Errorf("ES384: %v", err)
	}
	if _, _, err := webauthn.ParseCOSEKey(cbor(pairs{1, 2, 3, es256, -1, 1, -2, make([]byte, 32), -3, make([]byte, 32)})); err == nil {
		t.Error("a point that is not on the curve")
	}
}

func TestCBORIsReadAsFarAsAPasskeyUsesIt(t *testing.T) {
	value, rest, err := webauthn.CBORRead(append(cbor(pairs{"a", -300, 1, []byte{1, 2}, "t", true}), 0xff), 0)
	fields, _ := value.(map[any]any)
	if err != nil || len(rest) != 1 || fields["a"] != int64(-300) || string(fields[int64(1)].([]byte)) != "\x01\x02" ||
		fields["t"] != true {
		t.Fatalf("a map: %#v %v %v", value, rest, err)
	}
	deep := []byte{}
	for range 12 {
		deep = append(deep, 0x81) // an array of one
	}
	for name, data := range map[string][]byte{
		"indefinite length": {0x9f, 0x01, 0xff},
		"a tag":             {0xc0, 0x01},
		"a float":           {0xf9, 0x3c, 0x00},
		"a key twice":       cbor(pairs{1, 1, 1, 2}),
		"a key of bytes":    {0xa1, 0x41, 0x00, 0x01},
		"cut off":           {0x58, 0x05, 0x01},
		"a long array":      {0x9b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		"no UTF-8":          {0x61, 0xff},
		"nested too deep":   append(deep, 0x01),
		"nothing":           {},
	} {
		if _, _, err := webauthn.CBORRead(data, 0); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
