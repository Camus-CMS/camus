// Package catalog is what Camus does with packages of extensions and themes for a catalog (see docs/CATALOG.md): it
// packs them into a ZIP that is the same for the same files, signs a statement about each version with a key of the
// catalog, and verifies a package against its statement and the keys it trusts.
package catalog

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// StatementType is the type of the statement about a version of a package.
const StatementType = "camus.package/v1"

// Statement is what the key of a catalog signs about a version of a package: it binds the ZIP (by its size and hash)
// to its catalog, its name, its kind and its version, and says which versions of Camus it is for.
type Statement struct {
	Type      string     `json:"type"`
	Catalog   string     `json:"catalog"` // the name of the catalog, such as catalog.camus.io
	Name      string     `json:"name"`
	Kind      theme.Kind `json:"kind"`
	Version   string     `json:"version"`
	Camus     string     `json:"camus,omitempty"` // the versions of Camus, from the manifest; none for every one
	Size      int64      `json:"size"`
	SHA256    string     `json:"sha256"`    // of the ZIP, in lowercase hex
	Published string     `json:"published"` // RFC 3339 in UTC, in whole seconds
}

var (
	catalogRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	sha256Re  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidCatalog says whether name can name a catalog: a host name in lowercase, such as catalog.camus.io.
func ValidCatalog(name string) bool { return len(name) <= 253 && catalogRe.MatchString(name) }

// Check says whether the statement is complete and well-formed.
func (s *Statement) Check() error {
	var problems []string
	if s.Type != StatementType {
		problems = append(problems, fmt.Sprintf("type %q is not %s", s.Type, StatementType))
	}
	if !ValidCatalog(s.Catalog) {
		problems = append(problems, fmt.Sprintf("catalog %q is no host name in lowercase", s.Catalog))
	}
	if !slices.Contains(theme.Kinds, s.Kind) {
		problems = append(problems, fmt.Sprintf("kind %q is no extension, theme or language", s.Kind))
	} else if !theme.ValidPackageName(s.Kind, s.Name) {
		problems = append(problems, fmt.Sprintf("invalid name %q", s.Name))
	}
	if _, err := semver.Parse(s.Version); err != nil {
		problems = append(problems, err.Error())
	}
	if s.Camus != "" {
		if _, err := semver.ParseRange(s.Camus); err != nil || !plain(s.Camus) {
			problems = append(problems, fmt.Sprintf("camus %q is no range of versions", s.Camus))
		}
	}
	if s.Size <= 0 {
		problems = append(problems, "size must be positive")
	}
	if !sha256Re.MatchString(s.SHA256) {
		problems = append(problems, "sha256 must be 64 digits of lowercase hex")
	}
	if t, err := time.Parse(time.RFC3339, s.Published); err != nil || t.UTC().Format(time.RFC3339) != s.Published {
		problems = append(problems, fmt.Sprintf(
			"published %q is no time of RFC 3339 in UTC and whole seconds", s.Published))
	}
	if len(problems) > 0 {
		return errors.New("invalid statement: " + strings.Join(problems, "; "))
	}
	return nil
}

// plain says whether s holds printable ASCII without quotes and backslashes only, which JSON writes as it is.
func plain(s string) bool {
	for _, c := range s {
		if c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// Canonical is the statement in canonical JSON (RFC 8785): its members sorted by name, without whitespace. Check makes
// sure that every string is plain ASCII, which encoding/json then writes as RFC 8785 does.
func (s *Statement) Canonical() ([]byte, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	members := map[string]any{
		"type": s.Type, "catalog": s.Catalog, "name": s.Name, "kind": string(s.Kind), "version": s.Version,
		"size": s.Size, "sha256": s.SHA256, "published": s.Published,
	}
	if s.Camus != "" {
		members["camus"] = s.Camus
	}
	return canonical(members)
}

// canonical writes members in canonical JSON (RFC 8785), as long as their strings are text that encoding/json writes as
// RFC 8785 does (see plain and canonicalText) and their numbers are integers.
func canonical(members map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(members); err != nil { // a map's keys come out sorted
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Signature is a statement with the signature of a key of its catalog over its canonical form: the content of the
// signature file of a package (<name>-<version>.zip.sig).
type Signature struct {
	Statement Statement `json:"statement"`
	Key       string    `json:"key"`       // the ID of the key
	Signature string    `json:"signature"` // Ed25519, in standard base64
}

// Sign signs the statement with the key.
func Sign(statement Statement, key *PrivateKey) (*Signature, error) {
	canonical, err := statement.Canonical()
	if err != nil {
		return nil, err
	}
	return &Signature{Statement: statement, Key: key.ID, Signature: key.sign(canonical)}, nil
}

// ErrUntrusted is a signature that no key verifies.
var ErrUntrusted = errors.New("the signature does not check")

// Verify checks the signature with the key it names, among keys; a key that is not among them, or a signature that
// does not fit, is ErrUntrusted.
func (s *Signature) Verify(keys []*PublicKey) error {
	canonical, err := s.Statement.Canonical()
	if err != nil {
		return err
	}
	return verify(canonical, s.Key, s.Signature, keys)
}

// sign signs the canonical form of a statement; the signature is in standard base64.
func (k *PrivateKey) sign(canonical []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(k.Key, canonical))
}

// verify checks the signature (standard base64) over the canonical form of a statement with the key of the ID among
// keys: ErrUntrusted for a key that is not among them, or a signature that does not fit.
func verify(canonical []byte, keyID, signature string, keys []*PublicKey) error {
	raw, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return fmt.Errorf("%w: the signature is no base64", ErrUntrusted)
	}
	for _, key := range keys {
		if key.ID == keyID {
			if !ed25519.Verify(key.Key, canonical, raw) {
				return fmt.Errorf("%w with the key %s", ErrUntrusted, keyID)
			}
			return nil
		}
	}
	return fmt.Errorf("%w: it names the key %s, which is not among those given", ErrUntrusted, keyID)
}
