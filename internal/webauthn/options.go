package webauthn

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"slices"
	"time"
)

// Timeout is how long the browser has for a ceremony: to make a passkey, or to sign in with one.
const Timeout = 5 * time.Minute

// Transports are the ways a browser reaches an authenticator that WebAuthn names.
var Transports = []string{"usb", "nfc", "ble", "smart-card", "hybrid", "internal"}

// KnownTransports returns those of the transports the browser named for a new passkey that WebAuthn knows, each once.
func KnownTransports(named []string) []string {
	var known []string
	for _, transport := range named {
		if slices.Contains(Transports, transport) && !slices.Contains(known, transport) {
			known = append(known, transport)
		}
	}
	return known
}

// RequestOptions asks the browser for a passkey (navigator.credentials.get): the options of WebAuthn, binary values in
// base64url (as PublicKeyCredential.parseRequestOptionsFromJSON reads them).
type RequestOptions struct {
	Challenge        string          `json:"challenge"`
	RPID             string          `json:"rpId"`
	Timeout          int64           `json:"timeout"`
	UserVerification string          `json:"userVerification"`
	AllowCredentials []CredentialRef `json:"allowCredentials"`
}

// CredentialRef names a passkey to the browser.
type CredentialRef struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Transports []string `json:"transports,omitempty"`
}

// Ref names the passkey of the ID (base64url) to the browser, which reaches it in the ways of transports.
func Ref(id string, transports []string) CredentialRef {
	return CredentialRef{Type: "public-key", ID: id, Transports: transports}
}

// CreationOptions asks the browser to make a passkey (navigator.credentials.create): the options of WebAuthn, binary
// values in base64url (as PublicKeyCredential.parseCreationOptionsFromJSON reads them).
type CreationOptions struct {
	Challenge              string                 `json:"challenge"`
	RP                     RelyingParty           `json:"rp"`
	User                   User                   `json:"user"`
	PubKeyCredParams       []CredentialParam      `json:"pubKeyCredParams"`
	Timeout                int64                  `json:"timeout"`
	ExcludeCredentials     []CredentialRef        `json:"excludeCredentials"`
	AuthenticatorSelection AuthenticatorSelection `json:"authenticatorSelection"`
	Attestation            string                 `json:"attestation"`
	// Hints: "security-key" where the account needs a passkey that never leaves its device.
	Hints []string `json:"hints,omitempty"`
}

// RelyingParty is the site a passkey is for: its host (the RP ID) and the name the devices show it under.
type RelyingParty struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// User is the account a new passkey is for: its handle (base64url), which the passkey gives back at each sign-in, and
// the names the devices show it under.
type User struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

// CredentialParam is an algorithm of COSE a new passkey may use.
type CredentialParam struct {
	Type string `json:"type"`
	Alg  int    `json:"alg"`
}

// AuthenticatorSelection says what kind of passkey to make.
type AuthenticatorSelection struct {
	ResidentKey        string `json:"residentKey"`
	RequireResidentKey bool   `json:"requireResidentKey"`
	UserVerification   string `json:"userVerification"`
}

// Pending is a ceremony in progress, sealed in the page until the browser answers: the challenge (base64url), the RP
// ID and the origin of the browser, the host of the browser where the RP ID is another one (see For), and the account
// it is for with the epoch of its sessions (none: a sign-in with a passkey alone, which names the account).
type Pending struct {
	Challenge string `json:"c"`
	RPID      string `json:"r"`
	Origin    string `json:"o"`
	Own       string `json:"h,omitempty"`
	User      string `json:"u,omitempty"`
	Epoch     int    `json:"v,omitempty"`
}

// Begin begins a ceremony for a browser at the origin (scheme, host and port): a new challenge, with the host as the
// RP ID.
func Begin(origin string) (Pending, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" {
		return Pending{}, fmt.Errorf("passkey: the address %q has no host", origin)
	}
	challenge := make([]byte, 32)
	if _, err := rand.Read(challenge); err != nil {
		return Pending{}, err
	}
	return Pending{Challenge: Encoding.EncodeToString(challenge), RPID: parsed.Hostname(), Origin: origin}, nil
}

// For is the ceremony with rpID as its RP ID instead of the host of the browser: a host whose /.well-known/webauthn
// names the origin of the browser among its related origins (WebAuthn Level 3, Related Origin Requests), so that a
// passkey holds on every host it names. The host of the browser stays an RP ID the answer may be for (Own): a browser
// that cannot ask the other host for its related origins makes and uses the passkeys of its own host. "", or the host
// of the browser itself, changes nothing.
func (p Pending) For(rpID string) Pending {
	if rpID != "" && rpID != p.RPID {
		p.Own, p.RPID = p.RPID, rpID
	}
	return p
}

// Ceremony is what the answer of the browser to the pending ceremony is checked against; false for a state that is
// not one of Begin.
func (p Pending) Ceremony() (Ceremony, bool) {
	challenge, err := Encoding.DecodeString(p.Challenge)
	return Ceremony{Challenge: challenge, RPID: p.RPID, Origin: p.Origin, Own: p.Own},
		err == nil && len(challenge) >= 16
}

// Request asks the browser for one of the passkeys of allow, or, with none, for any of the person for this host; the
// browser verifies the person.
func (p Pending) Request(allow []CredentialRef) RequestOptions {
	if allow == nil {
		allow = []CredentialRef{}
	}
	return RequestOptions{
		Challenge: p.Challenge, RPID: p.RPID, Timeout: Timeout.Milliseconds(), UserVerification: "required",
		AllowCredentials: allow,
	}
}

// Creation asks the browser to make a passkey for the account of user, shown under the name of the site, unless it
// has one of exclude already: one it finds without the name of the account (a discoverable credential), which
// verifies the person, with no attestation.
func (p Pending) Creation(site string, user User, exclude []CredentialRef) CreationOptions {
	params := make([]CredentialParam, 0, len(Algorithms))
	for _, alg := range Algorithms {
		params = append(params, CredentialParam{Type: "public-key", Alg: alg})
	}
	if exclude == nil {
		exclude = []CredentialRef{}
	}
	return CreationOptions{
		Challenge:          p.Challenge,
		RP:                 RelyingParty{ID: p.RPID, Name: site},
		User:               user,
		PubKeyCredParams:   params,
		Timeout:            Timeout.Milliseconds(),
		ExcludeCredentials: exclude,
		AuthenticatorSelection: AuthenticatorSelection{
			ResidentKey: "required", RequireResidentKey: true, UserVerification: "required",
		},
		Attestation: "none",
	}
}
