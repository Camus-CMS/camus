package auth

import "github.com/camus-cms/camus/internal/authz"

// The methods of signing in that Camus names itself (see authz.Factors), in the words of RFC 8176 where it has one.
const (
	MethodPassword = "pwd"
	MethodOTP      = "otp"      // a code of an authenticator app (TOTP, RFC 6238)
	MethodRecovery = "recovery" // one of the recovery codes of the app (RFC 8176 has no word for it)
	// a passkey that never leaves its device (a key secured by hardware) and one that is synced (by software)
	MethodHardwareKey = "hwk"
	MethodSoftwareKey = "swk"
)

// passwordOnly returns the factors of a sign-in with the password alone.
func passwordOnly() authz.Factors { return authz.Factors{Methods: []string{MethodPassword}} }
