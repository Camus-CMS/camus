package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAGroupGivesItsMembersItsRoles(t *testing.T) {
	svc, _, dir := newService(t, false)
	root, _, _ := svc.CreateUser(context.Background(), "t", NewUser{Username: "root", Roles: []string{"admin"}, Password: "a good password"})
	anna, _, _ := svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"translator"}, Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "emil", Password: "a good password"})
	group, err := svc.CreateGroup(context.Background(), "root", NewGroup{
		Name: "editors", Title: " Editors ", Roles: []string{"editor", "publisher"}, Members: []string{"Anna", "emil"},
	})
	if err != nil || group.Title != "Editors" || group.CreatedAt.IsZero() {
		t.Fatalf("%+v %v", group, err)
	}
	p := svc.Authenticate(cookieFor(t, svc, anna))
	if !slices.Equal(p.Groups, []string{"editors"}) || !slices.Equal(p.Roles, []string{"translator", "editor", "publisher"}) {
		t.Fatalf("principal: %+v", p)
	}
	if p := svc.Authenticate(cookieFor(t, svc, root)); len(p.Groups) != 0 || !slices.Equal(p.Roles, []string{"admin"}) {
		t.Errorf("not a member: %+v", p)
	}
	// a change of the group takes effect at once, like one of the account
	if _, err := svc.UpdateGroup(context.Background(), "root", "editors", GroupUpdate{Roles: &[]string{"editor"}, Members: &[]string{"anna"}}); err != nil {
		t.Fatal(err)
	}
	if p := svc.Authenticate(cookieFor(t, svc, anna)); !slices.Equal(p.Roles, []string{"translator", "editor"}) {
		t.Errorf("after the change: %+v", p)
	}
	if emil, _ := svc.Store.Get("emil"); len(emil.Groups) != 0 {
		t.Errorf("emil left: %+v", emil.Groups)
	}
	// the groups are in the file of the accounts
	data, _ := os.ReadFile(filepath.Join(dir, "users.json"))
	if !strings.Contains(string(data), `"groups": [`) || !strings.Contains(string(data), `"name": "editors"`) {
		t.Errorf("file: %s", data)
	}
	// deleted, it leaves no member behind
	if err := svc.DeleteGroup(context.Background(), "root", "editors"); err != nil {
		t.Fatal(err)
	}
	if user, _ := svc.Store.Get("anna"); len(user.Groups) != 0 || len(svc.Store.Groups()) != 0 {
		t.Errorf("after deleting: %+v", user)
	}
	if err := svc.DeleteGroup(context.Background(), "root", "editors"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("twice: %v", err)
	}
}

func TestGroupsAreChecked(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Password: "a good password"})
	if _, err := svc.CreateGroup(context.Background(), "t", NewGroup{Name: "editors"}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []NewGroup{
		{Name: "Editors"},
		{Name: ""},
		{Name: "a", Title: strings.Repeat("x", 81)},
		{Name: "a", Description: strings.Repeat("x", 501)},
		{Name: "a", Roles: []string{"editor", "editor"}},
		{Name: "a", Members: []string{"nobody"}},
	} {
		if _, err := svc.CreateGroup(context.Background(), "t", in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, err := svc.CreateGroup(context.Background(), "t", NewGroup{Name: "editors"}); !errors.Is(err, ErrGroupExists) {
		t.Errorf("twice: %v", err)
	}
	if _, err := svc.UpdateGroup(context.Background(), "t", "missing", GroupUpdate{}); !errors.Is(
		err, ErrGroupNotFound) {
		t.Errorf("missing: %v", err)
	}
	// an account can only be in groups that exist
	if _, err := svc.UpdateUser(context.Background(), "t", "anna", UserUpdate{Groups: &[]string{"editors", "missing"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown group: %v", err)
	}
	if _, err := svc.UpdateUser(context.Background(), "t", "anna", UserUpdate{Groups: &[]string{"editors", "editors"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("repeated group: %v", err)
	}
}

func TestTheRoleAdminByAGroupIsGuardedLikeTheOwnOne(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "root", Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "second", Password: "a good password"})
	if _, err := svc.CreateGroup(context.Background(), "t", NewGroup{Name: "admins", Roles: []string{"admin"}, Members: []string{"root", "second"}}); err != nil {
		t.Fatal(err)
	}
	// nobody takes admin from themselves: neither by leaving the group, nor by changing or deleting it
	if _, err := svc.UpdateUser(context.Background(), "root", "root", UserUpdate{Groups: &[]string{}}); !errors.Is(err, ErrSelf) {
		t.Errorf("leave: %v", err)
	}
	if _, err := svc.UpdateGroup(context.Background(), "root", "admins", GroupUpdate{Roles: &[]string{"editor"}}); !errors.Is(err, ErrSelf) {
		t.Errorf("change: %v", err)
	}
	if _, err := svc.UpdateGroup(context.Background(), "root", "admins", GroupUpdate{Members: &[]string{"second"}}); !errors.Is(err, ErrSelf) {
		t.Errorf("leave by the members: %v", err)
	}
	if err := svc.DeleteGroup(context.Background(), "root", "admins"); !errors.Is(err, ErrSelf) {
		t.Errorf("delete: %v", err)
	}
	// another may, until the last one is left
	if _, err := svc.UpdateGroup(context.Background(), "root", "admins", GroupUpdate{Members: &[]string{"root"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteGroup(context.Background(), "", "admins"); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("the last admin: %v", err)
	}
	// with the role of its own, the account no longer needs the group
	if _, err := svc.UpdateUser(context.Background(), "", "root", UserUpdate{Roles: &[]string{"admin"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteGroup(context.Background(), "root", "admins"); err != nil {
		t.Errorf("delete then: %v", err)
	}
}

func TestOnlyAProviderThatMapsGroupsChangesItsGroups(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Email: "anna@example.org", Password: "a good password"})
	_, _ = svc.CreateGroup(context.Background(), "t", NewGroup{Name: "editors", Roles: []string{"editor"}})
	user, _ := svc.Store.Get("anna")
	// a provider that maps no groups (here the password) leaves them alone
	if _, err := svc.Store.update(context.Background(), "", "anna", func(x *User, _ *state) error {
		x.Claimed = []Claim{{Group: "editors", Provider: "sso"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if upd, err := svc.signedIn(context.Background(), user, Person{Provider: PasswordProvider, Groups: []string{}}); err != nil || len(upd.Claimed) != 1 {
		t.Errorf("%+v %v", upd, err)
	}
	// and the groups of a provider that is not there (any more) count for nothing
	if p := svc.Authenticate(cookieFor(t, svc, user)); len(p.Groups) != 0 || len(p.Roles) != 0 {
		t.Errorf("principal: %+v", p)
	}
}
