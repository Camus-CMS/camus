package catalog

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The keys of a catalog are Ed25519. A key is kept in two files named by its ID: <id>.key, the private key (PEM,
// PKCS #8), which signs, and <id>.pub, the public key (PEM, PKIX), which verifies.

// PrivateKey is a key that signs, with its ID.
type PrivateKey struct {
	ID  string
	Key ed25519.PrivateKey
}

// PublicKey is a key that verifies, with its ID.
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

var keyIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidKeyID says whether id can be the ID of a key: lowercase letters, digits, ".", "-" and "_", at most 64.
func ValidKeyID(id string) bool { return keyIDRe.MatchString(id) }

// GenerateKey makes a new key of the ID and writes it into dir as <id>.key (readable by its owner only) and <id>.pub.
// It never overwrites a key.
func GenerateKey(dir, id string) (*PublicKey, error) {
	if !ValidKeyID(id) {
		return nil, fmt.Errorf("invalid key ID %q (lowercase letters, digits, ., - and _)", id)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, err
	}
	publicDER, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return nil, err
	}
	privatePath, publicPath := filepath.Join(dir, id+".key"), filepath.Join(dir, id+".pub")
	for _, p := range []string{privatePath, publicPath} {
		if _, err := os.Stat(p); err == nil {
			return nil, fmt.Errorf("%s exists already", p)
		}
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})
	if err := writeNew(privatePath, privatePEM, 0o600); err != nil {
		return nil, err
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	if err := writeNew(publicPath, publicPEM, 0o644); err != nil {
		return nil, err
	}
	return &PublicKey{ID: id, Key: public}, nil
}

// writeNew writes a file that must not exist yet.
func writeNew(p string, data []byte, perm os.FileMode) error {
	file, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// keyID is the ID of the key in the file p: its name without the ending.
func keyID(p string) (string, error) {
	base := filepath.Base(p)
	id := strings.TrimSuffix(base, filepath.Ext(base))
	if !ValidKeyID(id) {
		return "", fmt.Errorf("%s: the name of a key file is its ID (lowercase letters, digits, ., - and _) and "+
			"an ending, such as camus-2026.key", p)
	}
	return id, nil
}

// readPEM reads the one PEM block of the type in the file keyPath.
func readPEM(keyPath, blockType string) ([]byte, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != blockType {
		return nil, fmt.Errorf("%s: no PEM block %q", keyPath, blockType)
	}
	return block.Bytes, nil
}

// ReadPrivateKey reads a key that signs from its file (<id>.key).
func ReadPrivateKey(keyPath string) (*PrivateKey, error) {
	id, err := keyID(keyPath)
	if err != nil {
		return nil, err
	}
	der, err := readPEM(keyPath, "PRIVATE KEY")
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", keyPath, err)
	}
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an Ed25519 key", keyPath)
	}
	return &PrivateKey{ID: id, Key: private}, nil
}

// ReadPublicKey reads a key that verifies from its file (<id>.pub).
func ReadPublicKey(keyPath string) (*PublicKey, error) {
	id, err := keyID(keyPath)
	if err != nil {
		return nil, err
	}
	der, err := readPEM(keyPath, "PUBLIC KEY")
	if err != nil {
		return nil, err
	}
	key, err := publicKey(id, der)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", keyPath, err)
	}
	return key, nil
}

// ParsePublicKey reads a key that verifies as a configuration names it: the base64 of its DER (PKIX).
func ParsePublicKey(id, encoded string) (*PublicKey, error) {
	if !ValidKeyID(id) {
		return nil, fmt.Errorf("invalid key ID %q", id)
	}
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("key %s: not base64", id)
	}
	return publicKey(id, der)
}

// publicKey reads the DER (PKIX) of an Ed25519 key.
func publicKey(id string, der []byte) (*PublicKey, error) {
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", id, err)
	}
	public, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("key " + id + ": not an Ed25519 key")
	}
	return &PublicKey{ID: id, Key: public}, nil
}

// Encoded is the key as a configuration names it: the base64 of its DER (PKIX).
func (k *PublicKey) Encoded() string {
	der, err := x509.MarshalPKIXPublicKey(k.Key)
	if err != nil {
		panic(err) // an Ed25519 key always marshals
	}
	return base64.StdEncoding.EncodeToString(der)
}
