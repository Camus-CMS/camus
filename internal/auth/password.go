// Package auth contains the built-in user management: the accounts of Camus with their roles, sessions, throttling of
// login attempts, the first-time setup and the HTTP endpoints that belong to them. People sign in with name and
// password or through a provider such as Google (see Provider); either way the account and its roles are those of
// Camus. It is the kind of login that works without any additional software (gateway headers are the alternative).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id with the minimum values of the OWASP recommendation (19 MiB, 2 passes, 1 thread). The parameters are part of
// the stored hash, so they can be raised later without making existing hashes unusable.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB
	argonThreads = 1
	argonKeyLen  = 32
	saltLen      = 16
)

// Argon2 needs memory (19 MiB per hash): simultaneous hashes are limited so that many parallel login attempts cannot
// exhaust the server. Hashing a new password and checking one (also the check for an unknown name, see burn) share the
// slots.
var hashSlots = func() chan struct{} {
	slots := runtime.NumCPU()
	if slots > 4 {
		slots = 4
	}
	if slots < 1 {
		slots = 1
	}
	return make(chan struct{}, slots)
}()

func derive(password string, salt []byte, t, m uint32, p uint8, keyLen uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, t, m, p, keyLen)
}

// HashPassword returns the encoded form "$argon2id$v=19$m=…,t=…,p=…$<salt>$<hash>".
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := derive(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

type hashParams struct {
	t, m uint32
	p    uint8
	salt []byte
	key  []byte
}

func parseHash(enc string) (hashParams, bool) {
	var hp hashParams
	parts := strings.Split(enc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return hp, false
	}
	var iterations, memory, threads uint64
	for _, kv := range strings.Split(parts[3], ",") {
		k, value, ok := strings.Cut(kv, "=")
		number, err := strconv.ParseUint(value, 10, 32)
		if !ok || err != nil {
			return hp, false
		}
		switch k {
		case "t":
			iterations = number
		case "m":
			memory = number
		case "p":
			threads = number
		}
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	key, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	// Upper bounds protect against a manipulated user file making the server grind on huge parameters.
	if err1 != nil || err2 != nil || len(salt) < 8 || len(key) < 16 ||
		iterations < 1 || iterations > 10 || memory < 8 || memory > 256*1024 || threads < 1 || threads > 8 {
		return hp, false
	}
	return hashParams{t: uint32(iterations), m: uint32(memory), p: uint8(threads), salt: salt, key: key}, true
}

// VerifyPassword checks a password against a stored hash (constant-time comparison).
func VerifyPassword(enc, password string) bool {
	hp, ok := parseHash(enc)
	if !ok {
		return false
	}
	//nolint:gosec // G115: the length of the key of a hash Camus made
	got := derive(password, hp.salt, hp.t, hp.m, hp.p, uint32(len(hp.key)))
	return subtle.ConstantTimeCompare(got, hp.key) == 1
}

// NeedsRehash reports whether the hash was created with weaker parameters than today's.
func NeedsRehash(enc string) bool {
	hp, ok := parseHash(enc)
	return !ok || hp.t < argonTime || hp.m < argonMemory || hp.p < argonThreads
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// Burn spends the same computing time as a real check, so the response time does not reveal whether a name exists.
func Burn(password string) {
	dummyOnce.Do(func() { dummyHash, _ = HashPassword("dummy-password-for-timing") })
	VerifyPassword(dummyHash, password)
}

// ---- Password rules ------------------------------------------------------------------------------

const (
	// MinPasswordLen is the number of characters a password needs at least.
	MinPasswordLen = 10
	// MaxPasswordLen is the number of bytes a password may have at most: it limits the effort a requester can cause.
	MaxPasswordLen = 256
)

// ErrWeakPassword means the password does not meet the rules (see PasswordMessage).
var ErrWeakPassword = errors.New("weak password")

var commonPasswords = map[string]bool{
	"password":      true,
	"passwort":      true,
	"1234567890":    true,
	"12345678910":   true,
	"qwertzuiop":    true,
	"qwertyuiop":    true,
	"passwort123":   true,
	"password123":   true,
	"1q2w3e4r5t":    true,
	"abcdefghij":    true,
	"0123456789":    true,
	"iloveyou12":    true,
	"administrator": true,
	"welcome123":    true,
	"willkommen":    true,
	"changeme123":   true,
	"camus12345":    true,
	"letmein123":    true,
}

// CheckPassword checks a new password: length counts, composition rules do not (they only encourage predictable
// patterns).
func CheckPassword(username, password string) error {
	weak := func(format string, a ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrWeakPassword}, a...)...)
	}
	length := utf8.RuneCountInString(password)
	switch {
	case !utf8.ValidString(password):
		return weak("invalid characters")
	case length < MinPasswordLen:
		return weak("at least %d characters", MinPasswordLen)
	case len(password) > MaxPasswordLen:
		return weak("at most %d bytes", MaxPasswordLen)
	case strings.EqualFold(password, username):
		return weak("must not equal the username")
	case commonPasswords[strings.ToLower(password)]:
		return weak("too common")
	case strings.Count(password, string([]rune(password)[0])) == length:
		return weak("one repeated character")
	}
	return nil
}

// GeneratePassword creates a one-time password (about 100 bits, easy to type: no look-alike characters).
func GeneratePassword() string {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	alphabetSize := big.NewInt(int64(len(alphabet)))
	var out strings.Builder
	for i := 0; i < 20; i++ {
		if i > 0 && i%5 == 0 {
			out.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, alphabetSize)
		if err != nil {
			panic("crypto/rand unavailable: " + err.Error())
		}
		out.WriteByte(alphabet[n.Int64()])
	}
	return out.String()
}
