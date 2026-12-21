// Package semver reads semantic versions (https://semver.org, 2.0.0) and ranges of them, as the manifests of extensions
// and themes name them: the version of a package ("1.2.0") and the versions of Camus it works with (">=1.4, <2").
package semver

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a semantic version: MAJOR.MINOR.PATCH, with a pre-release after "-" and build metadata after "+".
type Version struct {
	Major, Minor, Patch uint64
	Pre                 []string // the identifiers of the pre-release, none for a release
	Build               string   // the build metadata; it plays no part in the order
}

// Parse reads a semantic version: three numbers without leading zeros, an optional pre-release and build metadata.
func Parse(s string) (Version, error) {
	return parse(s, false)
}

// parse reads a version; with partial, "1" and "1.4" are read as 1.0.0 and 1.4.0 (in a range).
func parse(text string, partial bool) (Version, error) {
	var version Version
	rest, build, hasBuild := strings.Cut(text, "+")
	if hasBuild {
		if !identifiers(build, false) {
			return version, fmt.Errorf("version %q: invalid build metadata", text)
		}
		version.Build = build
	}
	core, pre, hasPre := strings.Cut(rest, "-")
	if hasPre {
		if !identifiers(pre, true) {
			return version, fmt.Errorf("version %q: invalid pre-release", text)
		}
		version.Pre = strings.Split(pre, ".")
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 && (!partial || len(parts) > 3) {
		return version, fmt.Errorf("version %q: want MAJOR.MINOR.PATCH", text)
	}
	numbers := []*uint64{&version.Major, &version.Minor, &version.Patch}
	for i, part := range parts {
		n, ok := number(part)
		if !ok {
			return version, fmt.Errorf("version %q: %q is no number", text, part)
		}
		*numbers[i] = n
	}
	return version, nil
}

// number reads a numeric identifier: digits, without a leading zero.
func number(s string) (uint64, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}

// identifiers checks the dot-separated identifiers of a pre-release or of build metadata: [0-9A-Za-z-], none empty,
// and in a pre-release no number with a leading zero.
func identifiers(s string, pre bool) bool {
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return false
		}
		digits := true
		for _, c := range id {
			switch {
			case c >= '0' && c <= '9':
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '-':
				digits = false
			default:
				return false
			}
		}
		if pre && digits && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// String writes the version as semantic versioning does.
func (v Version) String() string {
	text := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if len(v.Pre) > 0 {
		text += "-" + strings.Join(v.Pre, ".")
	}
	if v.Build != "" {
		text += "+" + v.Build
	}
	return text
}

// Compare orders two versions as semantic versioning does: -1 if v comes before other, 1 if after, 0 if they have the
// same precedence (build metadata is not compared).
func (v Version) Compare(other Version) int {
	for _, pair := range [][2]uint64{{v.Major, other.Major}, {v.Minor, other.Minor}, {v.Patch, other.Patch}} {
		if pair[0] != pair[1] {
			return order(pair[0] < pair[1])
		}
	}
	switch {
	case len(v.Pre) == 0 && len(other.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1 // a release comes after its pre-releases
	case len(other.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(other.Pre); i++ {
		id, otherID := v.Pre[i], other.Pre[i]
		if id == otherID {
			continue
		}
		idNumber, idNumeric := number(id)
		otherNumber, otherNumeric := number(otherID)
		switch {
		case idNumeric && otherNumeric:
			return order(idNumber < otherNumber)
		case idNumeric:
			return -1 // numbers come before words
		case otherNumeric:
			return 1
		default:
			return order(id < otherID)
		}
	}
	if len(v.Pre) == len(other.Pre) {
		return 0
	}
	return order(len(v.Pre) < len(other.Pre))
}

func order(before bool) int {
	if before {
		return -1
	}
	return 1
}

// Range is a set of versions: those that meet every one of its conditions.
type Range struct {
	text       string
	conditions []condition
}

type condition struct {
	op      string // >=, >, <=, <, =
	version Version
}

// ParseRange reads a range: conditions separated by commas, each an operator (>=, >, <=, <, =; none means =) and a
// version, which may leave out its minor and patch number (">=1.4" is ">=1.4.0"). Example: ">=1.4, <2".
func ParseRange(text string) (Range, error) {
	versions := Range{text: text}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return versions, fmt.Errorf("range %q: empty condition", text)
		}
		op := "="
		for _, candidate := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(part, candidate) {
				op, part = candidate, strings.TrimSpace(part[len(candidate):])
				break
			}
		}
		v, err := parse(part, true)
		if err != nil {
			return versions, fmt.Errorf("range %q: %w", text, err)
		}
		versions.conditions = append(versions.conditions, condition{op: op, version: v})
	}
	return versions, nil
}

// Contains says whether v meets every condition of the range.
func (r Range) Contains(v Version) bool {
	for _, c := range r.conditions {
		cmp := v.Compare(c.version)
		var ok bool
		switch c.op {
		case ">=":
			ok = cmp >= 0
		case ">":
			ok = cmp > 0
		case "<=":
			ok = cmp <= 0
		case "<":
			ok = cmp < 0
		default:
			ok = cmp == 0
		}
		if !ok {
			return false
		}
	}
	return true
}

// String is the range as it was written.
func (r Range) String() string { return r.text }
