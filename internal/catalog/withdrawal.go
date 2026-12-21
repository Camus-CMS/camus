package catalog

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// WithdrawalType is the type of the statement that withdraws a version of a package.
const WithdrawalType = "camus.package.withdrawn/v1"

// maxReason is the longest reason of a withdrawal, in bytes.
const maxReason = 1000

// Withdrawal is what the key of a catalog signs to withdraw a version of a package (a vulnerability, a broken
// release): Camus no longer installs it, and marks it with the reason where it is installed. A withdrawal that switches
// it off (SwitchOff, for code that does harm where it runs) also takes it out of service where it is installed.
type Withdrawal struct {
	Type      string `json:"type"`
	Catalog   string `json:"catalog"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Reason    string `json:"reason"`
	Time      string `json:"time"`                 // RFC 3339 in UTC, in whole seconds
	SwitchOff bool   `json:"switch_off,omitempty"` // signed only where true, so a plain withdrawal stays as it was
}

// NewWithdrawal is the withdrawal of a version of the package name in the catalog, for the reason, at the time; one
// that switches the version off where it is installed with switchOff.
func NewWithdrawal(catalog, name, version, reason string, at time.Time, switchOff bool) Withdrawal {
	return Withdrawal{
		Type: WithdrawalType, Catalog: catalog, Name: name, Version: version, Reason: strings.TrimSpace(reason),
		Time: at.UTC().Truncate(time.Second).Format(time.RFC3339), SwitchOff: switchOff,
	}
}

// Check says whether the withdrawal is complete and well-formed.
func (w *Withdrawal) Check() error {
	var problems []string
	if w.Type != WithdrawalType {
		problems = append(problems, fmt.Sprintf("type %q is not %s", w.Type, WithdrawalType))
	}
	if !ValidCatalog(w.Catalog) {
		problems = append(problems, fmt.Sprintf("catalog %q is no host name in lowercase", w.Catalog))
	}
	if !theme.ValidName(w.Name) && !theme.ValidPackageName(theme.KindLanguage, w.Name) {
		problems = append(problems, fmt.Sprintf("invalid name %q", w.Name))
	}
	if _, err := semver.Parse(w.Version); err != nil {
		problems = append(problems, err.Error())
	}
	switch {
	case strings.TrimSpace(w.Reason) == "":
		problems = append(problems, "a withdrawal needs a reason")
	case len(w.Reason) > maxReason:
		problems = append(problems, fmt.Sprintf("the reason is longer than %d bytes", maxReason))
	case !canonicalText(w.Reason):
		problems = append(problems, "the reason must be text in UTF-8 without control characters")
	}
	if t, err := time.Parse(time.RFC3339, w.Time); err != nil || t.UTC().Format(time.RFC3339) != w.Time {
		problems = append(problems, fmt.Sprintf("time %q is no time of RFC 3339 in UTC and whole seconds", w.Time))
	}
	if len(problems) > 0 {
		return errors.New("invalid withdrawal: " + strings.Join(problems, "; "))
	}
	return nil
}

// canonicalText says whether encoding/json writes s as RFC 8785 does: valid UTF-8 without control characters, and
// without U+2028 and U+2029, which encoding/json escapes and RFC 8785 does not.
func canonicalText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if c < 0x20 || c == 0x7f || c == ' ' || c == ' ' {
			return false
		}
	}
	return true
}

// Canonical is the withdrawal in canonical JSON (RFC 8785).
func (w *Withdrawal) Canonical() ([]byte, error) {
	if err := w.Check(); err != nil {
		return nil, err
	}
	fields := map[string]any{
		"type": w.Type, "catalog": w.Catalog, "name": w.Name, "version": w.Version, "reason": w.Reason, "time": w.Time,
	}
	if w.SwitchOff {
		fields["switch_off"] = true
	}
	return canonical(fields)
}

// SignedWithdrawal is a withdrawal with the signature of a key of its catalog over its canonical form: the content of
// the file <name>-<version>.zip.withdrawn beside the ZIP it withdraws.
type SignedWithdrawal struct {
	Statement Withdrawal `json:"statement"`
	Key       string     `json:"key"`       // the ID of the key
	Signature string     `json:"signature"` // Ed25519, in standard base64
}

// Withdraw signs the withdrawal with the key.
func Withdraw(statement Withdrawal, key *PrivateKey) (*SignedWithdrawal, error) {
	canonical, err := statement.Canonical()
	if err != nil {
		return nil, err
	}
	return &SignedWithdrawal{Statement: statement, Key: key.ID, Signature: key.sign(canonical)}, nil
}

// Verify checks the signature with the key it names, among keys (see Signature.Verify).
func (w *SignedWithdrawal) Verify(keys []*PublicKey) error {
	canonical, err := w.Statement.Canonical()
	if err != nil {
		return err
	}
	return verify(canonical, w.Key, w.Signature, keys)
}
