package webauthn

// What the tests of webauthn_test read of the inside.

// The algorithms of COSE.
const (
	COSEES256 = coseES256
	COSEEdDSA = coseEdDSA
	COSERS256 = coseRS256
)

// CBORRead reads one data item of CBOR.
var CBORRead = cborRead

// ParseCOSEKey reads a public key of COSE: its algorithm, and how it checks a signature.
func ParseCOSEKey(raw []byte) (int, func(data, signature []byte) bool, error) {
	key, err := parseCOSEKey(raw)
	return key.alg, key.verify, err
}
