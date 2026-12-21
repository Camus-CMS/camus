package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // HMAC-SHA1 is what RFC 6238 and the authenticator apps use
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

// The codes of an authenticator app (TOTP, RFC 6238), the second factor of the password (see secondfactor.go). The
// app and Camus share a secret of 20 bytes; every 30 seconds both derive a code of six digits from it and the time,
// with HMAC-SHA1 as RFC 4226 has it and every app knows it. A code counts in the step before and after its own too,
// for clocks that differ a little, and only once (see checkTOTP).

const (
	totpPeriod = 30 // seconds a code lasts
	totpDigits = 6
	totpSkew   = 1  // steps before and after the current one that count as well
	secretSize = 20 // bytes, as RFC 4226 recommends

	// RecoveryCodes is how many recovery codes an account gets with its app: for a sign-in without it, each once.
	RecoveryCodes = 10
	// recoveryAlphabet leaves out what is easily mistaken for something else (0 and o, 1, i and l).
	recoveryAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"
	recoveryLength   = 10 // characters, about 49 bits
)

// encoding is the Base32 of the secrets, as the apps want them: capitals, without padding.
var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret returns a new secret for an app.
func newTOTPSecret() []byte {
	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return secret
}

// totpCode returns the code of the secret in the time step (the seconds since 1970 divided by totpPeriod).
func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) //nolint:gosec // the steps since 1970 are positive
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%1_000_000)
}

// checkTOTP returns the time step of the code at the time now: one of the steps around now, and after last, the step
// of the code used before, so that none counts twice.
func checkTOTP(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	code = strings.Join(strings.Fields(code), "")
	if len(code) != totpDigits {
		return 0, false
	}
	current := now.Unix() / totpPeriod
	for step := current - totpSkew; step <= current+totpSkew; step++ {
		if step > last && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// isTOTPCode says whether what somebody typed is a code of the app rather than a recovery code: six digits.
func isTOTPCode(code string) bool {
	code = strings.Join(strings.Fields(code), "")
	return len(code) == totpDigits && strings.Trim(code, "0123456789") == ""
}

// otpauthURI is the address of the secret that an app reads from the QR code (the Key Uri Format of Google
// Authenticator, which the other apps read as well): the issuer and the account name it shows the codes under.
func otpauthURI(issuer, account string, secret []byte) string {
	query := url.Values{
		"secret":    {encoding.EncodeToString(secret)},
		"issuer":    {issuer},
		"algorithm": {"SHA1"},
		"digits":    {fmt.Sprint(totpDigits)},
		"period":    {fmt.Sprint(totpPeriod)},
	}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + query.Encode()
}

// qrImage returns the address as a QR code, an SVG image in a data URL for an img element, with the quiet zone of four
// modules the readers need around it.
func qrImage(address string) (string, error) {
	code, err := qr.Encode(address, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	size := code.Size + 2*quiet
	var path strings.Builder
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`+
		`<rect width="%d" height="%d" fill="#fff"/><path d="%s" fill="#000"/></svg>`,
		size, size, size, size, path.String())
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)), nil
}

// newRecoveryCodes returns new recovery codes, such as 7kq2m-9xa4e, and what the account keeps of them (see
// recoveryHash).
func newRecoveryCodes() (codes, hashes []string) {
	size := big.NewInt(int64(len(recoveryAlphabet)))
	for range RecoveryCodes {
		var code strings.Builder
		for i := range recoveryLength {
			if i == recoveryLength/2 {
				code.WriteByte('-')
			}
			n, err := rand.Int(rand.Reader, size)
			if err != nil {
				panic("crypto/rand unavailable: " + err.Error())
			}
			code.WriteByte(recoveryAlphabet[n.Int64()])
		}
		codes = append(codes, code.String())
		hashes = append(hashes, recoveryHash(code.String()))
	}
	return codes, hashes
}

// recoveryHash is what an account keeps of a recovery code: the SHA-256 of the code without spaces and hyphens, in
// small letters. The codes are random enough that nobody finds one by its hash.
func recoveryHash(code string) string {
	code = strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(code))
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}
