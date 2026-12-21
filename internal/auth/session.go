package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/objectstore"
)

const (
	cookieName = "camus_session"
	aad        = "camus-session-v1"
	// deviceCookie names the accounts that signed in in a browser (see Sessions.KnowsDevice): the last few, for a year.
	deviceCookie   = "camus_device"
	deviceTTL      = 365 * 24 * time.Hour
	deviceAccounts = 5
)

// LoadKey reads the session key (32 bytes, hex) or creates it at the first start. It lives next to the user file
// (secret.key, readable by the owner only): whoever has it can forge sessions.
func LoadKey(dir string) ([]byte, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, err
	}
	bucket, err := objectstore.NewDir(dir, objectstore.Private)
	if err != nil {
		return nil, err
	}
	return LoadKeyFrom(context.Background(), bucket)
}

// LoadKeyFrom reads the session key from the object secret.key of a store (a directory, or a bucket the live servers
// share), or creates it there; of two servers that create it at once, the one that comes second takes the key of the
// first.
func LoadKeyFrom(ctx context.Context, bucket objectstore.Bucket) ([]byte, error) {
	read := func() ([]byte, error) {
		stored, err := bucket.Get(ctx, keyName)
		if err != nil {
			return nil, err
		}
		key, err := hex.DecodeString(strings.TrimSpace(string(stored.Data)))
		if err != nil || len(key) != 32 {
			return nil, errors.New(keyName + ": expected 64 hex characters (32 bytes)")
		}
		return key, nil
	}
	if key, err := read(); err == nil || !errors.Is(err, objectstore.ErrNotFound) {
		return key, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	err := bucket.Create(ctx, keyName, []byte(hex.EncodeToString(key)+"\n"))
	if errors.Is(err, objectstore.ErrExists) { // another process was faster
		return read()
	}
	if err != nil {
		return nil, err
	}
	return key, nil
}

// keyName is the name of the session key in its store.
const keyName = "secret.key"

// Sessions encrypts and authenticates (AES-256-GCM) the content of the session cookie. The server stores no sessions:
// the cookie carries user, expiry, the way of signing in and the account's "epoch". When the epoch changes (password
// change, reset, lock, logout), all older cookies expire at once.
type Sessions struct {
	aead           cipher.AEAD
	ttl            time.Duration
	secure         string // auto | always | never
	trustForwarded bool
	now            func() time.Time
}

// NewSessions seals and opens cookies with key (32 bytes, see LoadKey); a session lasts ttl, secure says when a cookie
// gets the Secure flag (auto, always, never).
func NewSessions(
	key []byte,
	ttl time.Duration,
	secure string,
	trustForwarded bool,
	now func() time.Time,
) (*Sessions, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sessions{aead: aead, ttl: ttl, secure: secure, trustForwarded: trustForwarded, now: now}, nil
}

type claims struct {
	User  string `json:"u"`
	Exp   int64  `json:"e"`
	Epoch int    `json:"v"`
	Via   string `json:"p,omitempty"` // the provider the session was signed in through
	// how the person proved who they are (see authz.Factors)
	Methods []string `json:"a,omitempty"`
	Level   string   `json:"l,omitempty"`
	MFA     bool     `json:"f,omitempty"`
}

func (s *Sessions) isSecure(r *http.Request) bool {
	switch s.secure {
	case "always":
		return true
	case "never":
		return false
	}
	return r.TLS != nil || (s.trustForwarded && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// sealBytes encrypts plain text for a purpose (the additional data): what was sealed for one purpose cannot be opened
// for another, so a cookie of a sign-in in progress never passes as a session.
func (s *Sessions) sealBytes(purpose string, plain []byte) string {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, []byte(purpose)))
}

// openBytes opens what sealBytes sealed for the purpose, in the one spelling it sealed it in. The decoder of Go skips
// line breaks and the unused bits of the last character, so that other spellings would open as well; what counts once
// (a link, a key, the stamp of a form) is marked spent by its spelling, and would count once for each of them.
func (s *Sessions) openBytes(purpose, value string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != value ||
		len(raw) < s.aead.NonceSize()+s.aead.Overhead() {
		return nil, false
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(purpose))
	return plain, err == nil
}

func (s *Sessions) seal(c claims) string {
	plain, _ := json.Marshal(c)
	return s.sealBytes(aad, plain)
}

func (s *Sessions) open(value string) (claims, bool) {
	var decoded claims
	plain, ok := s.openBytes(aad, value)
	if !ok || json.Unmarshal(plain, &decoded) != nil || decoded.User == "" || s.now().Unix() >= decoded.Exp {
		return claims{}, false
	}
	return decoded, true
}

type sealedValue struct {
	Exp   int64           `json:"e"`
	Value json.RawMessage `json:"v"`
}

// SealValue encrypts a value that the browser keeps for a while, such as the state of a sign-in through a provider;
// OpenValue gets it back for the same purpose until ttl has passed.
func (s *Sessions) SealValue(purpose string, value any, ttl time.Duration) (string, error) {
	plain, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	box, err := json.Marshal(sealedValue{Exp: s.now().Add(ttl).Unix(), Value: plain})
	if err != nil {
		return "", err
	}
	return s.sealBytes("camus-value-v1:"+purpose, box), nil
}

// OpenValue reads into value what SealValue sealed for the purpose; false if it is not that, or expired.
func (s *Sessions) OpenValue(purpose, sealed string, value any) bool {
	plain, ok := s.openBytes("camus-value-v1:"+purpose, sealed)
	var box sealedValue
	if !ok || json.Unmarshal(plain, &box) != nil || s.now().Unix() >= box.Exp {
		return false
	}
	return json.Unmarshal(box.Value, value) == nil
}

// Secure reports whether a cookie set in answer to r gets the Secure flag (see Config.CookieSecure).
func (s *Sessions) Secure(r *http.Request) bool { return s.isSecure(r) }

// begin seals a session for an account that signs in through via with the factors: the value of its cookie (see
// SessionID) and when it expires.
func (s *Sessions) begin(user *User, via string, factors authz.Factors) (string, time.Time) {
	exp := s.now().Add(s.ttl)
	return s.seal(claims{
		User: user.ID, Exp: exp.Unix(), Epoch: user.Epoch, Via: via,
		Methods: factors.Methods, Level: factors.Level, MFA: factors.MFA,
	}), exp
}

// set gives the browser the session of begin, and marks it as one the account signed in in (see KnowsDevice).
func (s *Sessions) set(w http.ResponseWriter, r *http.Request, user *User, value string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(s.ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isSecure(r),
	})
	s.markDevice(w, r, NormalizeUsername(user.Username))
}

// KnowsDevice says whether the account signed in in the browser of r before: then the limit per account spares it
// (see Throttle). The device cookie outlives the session and a logout; it only lets the browser try the password
// while others are kept off, it signs nobody in.
func (s *Sessions) KnowsDevice(r *http.Request, username string) bool {
	return slices.Contains(s.deviceAccounts(r), username)
}

// deviceAccounts are the accounts the device cookie of r names.
func (s *Sessions) deviceAccounts(r *http.Request) []string {
	c, err := r.Cookie(deviceCookie)
	if err != nil {
		return nil
	}
	var names []string
	if !s.OpenValue("device", c.Value, &names) {
		return nil
	}
	return names
}

// markDevice puts the account first into the device cookie, encrypted, which only the sign-in gets to see.
func (s *Sessions) markDevice(w http.ResponseWriter, r *http.Request, username string) {
	names := []string{username}
	for _, known := range s.deviceAccounts(r) {
		if known != username && len(names) < deviceAccounts {
			names = append(names, known)
		}
	}
	sealed, err := s.SealValue("device", names, deviceTTL)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name:     deviceCookie,
		Value:    sealed,
		Path:     "/_camus/auth/",
		Expires:  s.now().Add(deviceTTL),
		MaxAge:   int(deviceTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   s.isSecure(r),
	})
}

// readCookie returns the content of a valid, unexpired cookie, and the ID of its session (see SessionID).
func (s *Sessions) readCookie(r *http.Request) (claims, string, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return claims{}, "", false
	}
	decoded, ok := s.open(c.Value)
	return decoded, SessionID(c.Value), ok
}

// SessionID names the session of a cookie, the same for every request of one sign-in, without giving the cookie away:
// the first 16 hex digits of the SHA-256 of its value. Sessions are kept in the cookie alone, so this is their name in
// the audit events (see audit.Actor).
func SessionID(cookie string) string {
	sum := sha256.Sum256([]byte(cookie))
	return hex.EncodeToString(sum[:8])
}

// Clear deletes the cookie in the browser.
func (s *Sessions) Clear(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(
		w,
		&http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
			Name:     cookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   s.isSecure(r),
		},
	)
}
