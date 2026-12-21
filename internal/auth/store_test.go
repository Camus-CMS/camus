package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "auth")
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func mustCreate(t *testing.T, s *Store, name string, roles ...string) *User {
	t.Helper()
	h, _ := HashPassword("correct horse battery")
	u, err := s.Create(context.Background(), User{Username: name, Roles: roles, PasswordHash: h})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("a good password")
	if err != nil || !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("%q %v", hash, err)
	}
	h2, _ := HashPassword("a good password")
	if hash == h2 {
		t.Error("every hash has its own salt")
	}
	if !VerifyPassword(hash, "a good password") || VerifyPassword(hash, "a good password ") || VerifyPassword(hash, "") || VerifyPassword(hash, "another") {
		t.Error("verify")
	}
	if NeedsRehash(hash) {
		t.Error("a fresh hash is current")
	}
	if !NeedsRehash("$argon2id$v=19$m=1024,t=1,p=1$c2FsdHNhbHRzYWx0$" + strings.Repeat("QUJD", 8)) {
		t.Error("weaker parameters need a rehash")
	}
	// Manipulated or foreign hashes are rejected and do not make the server compute.
	for _, bad := range []string{
		"", "plain", "$argon2id$v=19$m=999999999,t=1,p=1$c2FsdHNhbHRzYWx0$QUJDREVGR0hJSktMTU5PUA", "$argon2id$v=19$m=19456,t=99,p=1$c2FsdHNhbHRzYWx0$QUJDREVGR0hJSktMTU5PUA",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0$QUJDREVGR0hJSktMTU5PUA", "$argon2id$v=19$m=19456,t=2,p=1$!!$QUJD",
	} {
		start := time.Now()
		if VerifyPassword(bad, "x") || time.Since(start) > 500*time.Millisecond {
			t.Errorf("%q must be rejected quickly", bad)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	for pw, ok := range map[string]bool{
		"a long password": true, "elevenchars": true, "Ünïcödé passwords are longer": true,
		"short": false, "123456789": false, "": false, "aaaaaaaaaaaa": false, "Passwort123": false, "anna.schmidt": false, strings.Repeat("x", 300): false,
	} {
		err := CheckPassword("anna.schmidt", pw)
		if (err == nil) != ok {
			t.Errorf("CheckPassword(%q) = %v, want ok=%v", pw, err, ok)
		}
		if err != nil && !errors.Is(err, ErrWeakPassword) {
			t.Errorf("%q: wrong error type %v", pw, err)
		}
	}
	if err := CheckPassword("x", string([]byte{0xff, 0xfe, 'a', 'a', 'a', 'a', 'a', 'a', 'a', 'a'})); err == nil {
		t.Error("invalid UTF-8 is refused")
	}
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		password := GeneratePassword()
		if len(password) != 23 || strings.Count(password, "-") != 3 || strings.ContainsAny(password, "0O1lI") || seen[password] {
			t.Fatalf("generated password %q", password)
		}
		seen[password] = true
		if CheckPassword("x", password) != nil {
			t.Errorf("generated passwords satisfy the policy: %q", password)
		}
	}
}

func TestStoreCRUDAndPersistence(t *testing.T) {
	store, dir := newStore(t)
	a := mustCreate(t, store, "Anna.Schmidt", "admin", "editor") // login names are normalized
	if a.Username != "anna.schmidt" || a.ID == "" || a.CreatedAt.IsZero() {
		t.Fatalf("%+v", a)
	}
	mustCreate(t, store, "bob", "editor")
	if _, err := store.Create(context.Background(), User{Username: "BOB"}); !errors.Is(err, ErrExists) {
		t.Errorf("duplicates (case-insensitive): %v", err)
	}
	for _, bad := range []User{{Username: "ab"}, {Username: "Anna Schmidt"}, {Username: "-anna"}, {Username: "anna", Roles: []string{"Editor"}}, {Username: "anna2", Roles: []string{"a", "a"}}, {Username: "anna3", DisplayName: strings.Repeat("x", 81)}} {
		if _, err := store.Create(context.Background(), bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v must be invalid, got %v", bad, err)
		}
	}
	got, ok := store.Get("  BOB ")
	if !ok || got.Username != "bob" || !got.Has("editor") {
		t.Fatalf("get: %+v %v", got, ok)
	}
	// Copies: whoever changes the result does not change the store.
	got.Roles[0] = "hacker"
	if again, _ := store.Get("bob"); again.Roles[0] != "editor" {
		t.Error("Get returns copies")
	}
	if updated, err := store.Update(context.Background(), "bob", func(u *User) error {
		u.Roles = []string{"editor", "publisher"}
		u.DisplayName = "Bob B."
		u.Username = "is-ignored"
		return nil
	}); err != nil || updated.Username != "bob" || updated.DisplayName != "Bob B." || len(updated.Roles) != 2 || !updated.UpdatedAt.After(updated.CreatedAt) {
		t.Errorf("update: %+v %v", updated, err)
	}
	if _, err := store.Update(context.Background(), "nobody", func(*User) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	// persistent and readable by the owner only
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{filepath.Join(dir, "users.json"): 0o600, dir: 0o700} {
			if st, err := os.Stat(p); err != nil || st.Mode().Perm() != want {
				t.Errorf("%s: mode %v, want %v (%v)", p, st.Mode().Perm(), want, err)
			}
		}
	}
	re, err := OpenStore(dir)
	if err != nil || re.Count() != 2 {
		t.Fatalf("reopen: %v", err)
	}
	if u, _ := re.Get("anna.schmidt"); !VerifyPassword(u.PasswordHash, "correct horse battery") {
		t.Error("the hash survives")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "users.json")); strings.Contains(string(b), "correct horse") {
		t.Error("no plaintext password in the file")
	}
	if names := func() []string {
		var n []string
		for _, u := range re.List() {
			n = append(n, u.Username)
		}
		return n
	}(); strings.Join(names, ",") != "anna.schmidt,bob" {
		t.Errorf("list is sorted: %v", names)
	}
	if err := store.Delete(context.Background(), "bob"); err != nil || store.Count() != 1 {
		t.Errorf("delete: %v", err)
	}
	if err := store.Delete(context.Background(), "bob"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}

func TestLastAdminCannotBeLost(t *testing.T) {
	store, _ := newStore(t)
	mustCreate(t, store, "root1", "admin")
	mustCreate(t, store, "root2", "admin")
	ed := mustCreate(t, store, "emil", "editor")
	// one of two admins may go, the last may not: no deleting, no locking, no taking the role away
	if err := store.Delete(context.Background(), "root1"); err != nil {
		t.Fatalf("one of two: %v", err)
	}
	if err := store.Delete(context.Background(), "root2"); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("delete the last: %v", err)
	}
	if _, err := store.Update(context.Background(), "root2", func(u *User) error { u.Disabled = true; return nil }); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("disable the last: %v", err)
	}
	if _, err := store.Update(context.Background(), "root2", func(u *User) error { u.Roles = []string{"editor"}; return nil }); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("demote the last: %v", err)
	}
	if store.Count() != 2 || func() bool { u, _ := store.Get("root2"); return u.Disabled || !u.Has("admin") }() {
		t.Error("a refused change leaves everything as it was")
	}
	// Appointing another admin clears the way again.
	if _, err := store.Update(context.Background(), ed.Username, func(u *User) error { u.Roles = []string{"admin"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(context.Background(), "root2"); err != nil {
		t.Errorf("now another admin exists: %v", err)
	}
	// Without any admin (fresh store) a non-admin can be created too: otherwise one could never get started.
	s2, _ := newStore(t)
	mustCreate(t, s2, "first", "editor")
}

// A second process (e.g. "camus user add" in the terminal) changes the file: the running server sees it at once,
// and the two writers do not overwrite each other.
func TestStoreSeesChangesFromAnotherProcessAndDoesNotLoseUpdates(t *testing.T) {
	mine, dir := newStore(t)
	other, _ := OpenStore(dir) // "another process": a store of its own on the same file
	mustCreate(t, mine, "from-a", "admin")
	if _, ok := other.Get("from-a"); !ok {
		t.Fatal("b sees what a wrote")
	}
	mustCreate(t, other, "from-b", "editor")
	if _, ok := mine.Get("from-b"); !ok || mine.Count() != 2 {
		t.Fatal("a sees what b wrote, and nothing was lost")
	}
	// Many simultaneous writers from two stores: no lost entry.
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st := mine
			if i%2 == 1 {
				st = other
			}
			if _, err := st.Create(context.Background(), User{Username: "user" + string(rune('a'+i)) + "xx", Roles: []string{"editor"}}); err != nil {
				t.Errorf("create %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if mine.Count() != 22 || other.Count() != 22 {
		t.Errorf("no lost updates under contention: a=%d b=%d", mine.Count(), other.Count())
	}
	// An orphaned lock file (crashed process) does not block forever.
	lock := filepath.Join(dir, "users.json.lock")
	_ = os.WriteFile(lock, nil, 0o600)
	old := time.Now().Add(-time.Minute)
	_ = os.Chtimes(lock, old, old)
	if _, err := mine.Create(context.Background(), User{Username: "after-crash"}); err != nil {
		t.Errorf("stale lock: %v", err)
	}
	// A broken file at start is an error with its path, not a silent emptying.
	_ = os.WriteFile(filepath.Join(dir, "users.json"), []byte("{broken"), 0o600)
	if _, err := OpenStore(dir); err == nil || !strings.Contains(err.Error(), "users.json") {
		t.Errorf("corrupt file: %v", err)
	}
}
