package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Errors of the groups.
var (
	// ErrGroupNotFound means there is no group of that name.
	ErrGroupNotFound = errors.New("group not found")
	// ErrGroupExists means a group of that name exists already.
	ErrGroupExists = errors.New("group already exists")
)

// Group is a group of accounts: whoever is in it has its roles on top of their own, read afresh on every request like
// those. An administrator puts accounts in it (User.Groups), or a provider does at every sign-in through it
// (User.Claimed, see GroupMapper).
type Group struct {
	Name        string    `json:"name"`
	Title       string    `json:"title,omitempty"`
	Description string    `json:"description,omitempty"`
	Roles       []string  `json:"roles"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (g *Group) clone() *Group {
	c := *g
	c.Roles = append([]string{}, g.Roles...)
	return &c
}

func validateGroup(group *Group) error {
	switch {
	case !groupRe.MatchString(group.Name):
		return fmt.Errorf(
			"%w: the name of a group must be 1 to 32 characters (a-z, 0-9, _ -) and start with a letter",
			ErrInvalid,
		)
	case len([]rune(group.Title)) > 80:
		return fmt.Errorf("%w: the title of a group is too long (80 characters)", ErrInvalid)
	case len([]rune(group.Description)) > 500:
		return fmt.Errorf("%w: the description of a group is too long (500 characters)", ErrInvalid)
	}
	return validRoles(group.Roles)
}

// Groups returns all groups, sorted by name.
func (s *Store) Groups() []*Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]*Group, len(s.state.groups))
	for i, group := range s.state.groups {
		out[i] = group.clone()
	}
	return out
}

// Group returns a copy of the group of that name.
func (s *Store) Group(name string) (*Group, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if group := s.state.group(name); group != nil {
		return group.clone(), true
	}
	return nil, false
}

// ---- Management (UI) ---------------------------------------------------------------------------------------

// NewGroup describes a group to be created (see CreateGroup).
type NewGroup struct {
	Name, Title, Description string
	Roles                    []string
	// Members: the login names of the accounts an administrator puts in it.
	Members []string
}

// GroupUpdate holds the changes to a group; nil fields stay as they are (see UpdateGroup).
type GroupUpdate struct {
	Title, Description *string
	Roles              *[]string
	// Members: the accounts an administrator put in it, all of them; those a provider put in it stay.
	Members *[]string
}

// CreateGroup creates a group with the accounts named as its members.
func (s *Service) CreateGroup(ctx context.Context, actor string, in NewGroup) (*Group, error) {
	now := s.now().UTC()
	group := &Group{
		Name:        strings.TrimSpace(in.Name),
		Title:       strings.TrimSpace(in.Title),
		Description: strings.TrimSpace(in.Description),
		Roles:       append([]string{}, in.Roles...),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	err := s.Store.mutate(ctx, "", func(st *state) error {
		if st.group(group.Name) != nil {
			return ErrGroupExists
		}
		st.groups = append(st.groups, group.clone())
		return setMembers(st, group.Name, in.Members)
	})
	if err != nil {
		return nil, err
	}
	s.log.Info("group created", "group", group.Name, "by", actor, "roles", group.Roles, "members", len(in.Members))
	created, _ := s.Store.Group(group.Name)
	return created, nil
}

// UpdateGroup changes title, description, roles or members of a group. Nobody can take the role admin from themselves
// by it.
func (s *Service) UpdateGroup(ctx context.Context, actor, name string, up GroupUpdate) (*Group, error) {
	err := s.Store.mutate(ctx, NormalizeUsername(actor), func(st *state) error {
		group := st.group(name)
		if group == nil {
			return ErrGroupNotFound
		}
		if up.Title != nil {
			group.Title = strings.TrimSpace(*up.Title)
		}
		if up.Description != nil {
			group.Description = strings.TrimSpace(*up.Description)
		}
		if up.Roles != nil {
			group.Roles = append([]string{}, *up.Roles...)
		}
		group.UpdatedAt = s.now().UTC()
		if up.Members != nil {
			return setMembers(st, name, *up.Members)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	group, _ := s.Store.Group(name)
	s.log.Info("group updated", "group", name, "by", actor, "roles", group.Roles)
	return group, nil
}

// DeleteGroup deletes a group; its members leave it. Nobody can take the role admin from themselves by it.
func (s *Service) DeleteGroup(ctx context.Context, actor, name string) error {
	err := s.Store.mutate(ctx, NormalizeUsername(actor), func(st *state) error {
		i := slices.IndexFunc(st.groups, func(g *Group) bool { return g.Name == name })
		if i < 0 {
			return ErrGroupNotFound
		}
		st.groups = slices.Delete(st.groups, i, i+1)
		for _, user := range st.users {
			user.Groups = slices.DeleteFunc(user.Groups, func(g string) bool { return g == name })
			user.Claimed = slices.DeleteFunc(user.Claimed, func(c Claim) bool { return c.Group == name })
		}
		return nil
	})
	if err == nil {
		s.log.Info("group deleted", "group", name, "by", actor)
	}
	return err
}

// setMembers puts exactly the accounts named in the group, as far as an administrator does.
func setMembers(st *state, group string, members []string) error {
	want := map[string]bool{}
	for _, name := range members {
		name = NormalizeUsername(name)
		if st.user(name) == nil {
			return fmt.Errorf("%w: there is no account %q", ErrInvalid, name)
		}
		want[name] = true
	}
	for _, user := range st.users {
		switch in := user.InGroup(group); {
		case want[user.Username] && !in:
			user.Groups = append(user.Groups, group)
		case !want[user.Username] && in:
			user.Groups = slices.DeleteFunc(user.Groups, func(g string) bool { return g == group })
		}
	}
	return nil
}

// ---- Effective roles ---------------------------------------------------------------------------------------

// A GroupMapper is a provider that says which groups of Camus the people it signs in are in (Person.Groups), from what
// the service says about them: an OpenID Connect provider, say, from a claim of the ID token.
type GroupMapper interface {
	// MapsGroups reports whether it does (its settings map groups) and whether its groups may give the role admin.
	MapsGroups() (maps, admin bool)
}

// MapsGroups reports whether the provider of that name puts people into groups now.
func (s *Service) MapsGroups(provider string) bool {
	maps, _ := s.mapsGroups(provider)
	return maps
}

// mapsGroups answers MapsGroups for the provider of that name; false for one that is not there (any more).
func (s *Service) mapsGroups(provider string) (maps, admin bool) {
	for _, p := range s.providers {
		if mapper, ok := p.(GroupMapper); ok && p.Info().Name == provider {
			return mapper.MapsGroups()
		}
	}
	return false, false
}

// Memberships returns the groups the account is in, as far as they count, and the roles it has with them: those an
// administrator put it in, and those of providers that map groups now; its own roles and those of these groups, where
// a group of a provider gives the role admin only if the provider may grant it.
func (s *Service) Memberships(user *User) (groups, roles []string) {
	byName := map[string]*Group{}
	for _, group := range s.Store.Groups() {
		byName[group.Name] = group
	}
	roles = append([]string{}, user.Roles...)
	join := func(name string, admin bool) {
		group := byName[name]
		if group == nil {
			return
		}
		if !slices.Contains(groups, name) {
			groups = append(groups, name)
		}
		for _, role := range group.Roles {
			if (role != "admin" || admin) && !slices.Contains(roles, role) {
				roles = append(roles, role)
			}
		}
	}
	for _, name := range user.Groups {
		join(name, true)
	}
	for _, claim := range user.Claimed {
		if maps, admin := s.mapsGroups(claim.Provider); maps {
			join(claim.Group, admin)
		}
	}
	slices.Sort(groups)
	return groups, roles
}

// claim records the groups a provider that maps groups put the account in at a sign-in through it, those that exist;
// the names of the others are returned.
func claim(user *User, st *state, provider string, groups []string) (unknown []string) {
	user.Claimed = slices.DeleteFunc(user.Claimed, func(c Claim) bool { return c.Provider == provider })
	for _, name := range groups {
		switch {
		case st.group(name) == nil:
			unknown = append(unknown, name)
		case !slices.Contains(user.Claimed, Claim{Group: name, Provider: provider}):
			user.Claimed = append(user.Claimed, Claim{Group: name, Provider: provider})
		}
	}
	return unknown
}
