package authz

import (
	"slices"
	"sort"
	"strings"
)

// People name who has a part in something, such as the managers and the editors of a site: whoever is named, is in one
// of the groups or has one of the roles.
type People struct {
	Users  []string `yaml:"users,omitempty,flow"  json:"users"`
	Groups []string `yaml:"groups,omitempty,flow" json:"groups"`
	Roles  []string `yaml:"roles,omitempty,flow"  json:"roles"`
}

// Empty says whether nobody is named.
func (p People) Empty() bool { return len(p.Users) == 0 && len(p.Groups) == 0 && len(p.Roles) == 0 }

// IsZero leaves people who name nobody out of a file (omitempty).
func (p People) IsZero() bool { return p.Empty() }

// Includes says whether who is named, is in one of the groups or has one of the roles.
func (p People) Includes(who *Principal) bool {
	if who == nil {
		return false
	}
	if slices.Contains(p.Users, who.User) {
		return true
	}
	for _, group := range p.Groups {
		if slices.Contains(who.Groups, group) {
			return true
		}
	}
	for _, role := range p.Roles {
		if slices.Contains(who.Roles, role) {
			return true
		}
	}
	return false
}

// Clean is the same people with every name trimmed, once and in order, and no empty one; the lists are never nil.
func (p People) Clean() People {
	return People{Users: cleanNames(p.Users), Groups: cleanNames(p.Groups), Roles: cleanNames(p.Roles)}
}

func cleanNames(names []string) []string {
	out := []string{}
	for _, name := range names {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
