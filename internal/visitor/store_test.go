package visitor

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// newStore is a store of accounts in a fresh directory.
func newStore(t *testing.T) *ObjectStore {
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	return NewObjectStore(dir)
}

// stores are the stores the tests of the store run on: in a directory and in a bucket of S3.
func stores(t *testing.T) map[string]*ObjectStore {
	server := s3test.New(t)
	return map[string]*ObjectStore{
		"dir": newStore(t), "s3": NewObjectStore(server.Client(t, 0).Bucket("camus", "visitors")),
	}
}

// An address has one account per site: the second one is refused, also when two servers create it at the same time,
// and another site may have its own.
func TestAnAddressHasOneAccountPerSite(t *testing.T) {
	for kind, store := range stores(t) {
		t.Run(kind, func(t *testing.T) { oneAccountPerSite(t, store) })
	}
}

func oneAccountPerSite(t *testing.T, store *ObjectStore) {
	ctx := context.Background()
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, err := store.Create(ctx, "demo", Account{Email: " Ada@Example.org ", Roles: []string{"member"}})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	created := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, ErrExists):
			t.Errorf("not refused as taken: %v", err)
		}
	}
	if created != 1 {
		t.Fatalf("%d accounts for one address", created)
	}
	ada, err := store.ByEmail(ctx, "demo", "ADA@example.org")
	if err != nil || ada.Email != "ada@example.org" || ada.Roles[0] != "member" {
		t.Fatalf("by address: %+v %v", ada, err)
	}
	if _, err := store.Create(ctx, "blog", Account{Email: "ada@example.org"}); err != nil {
		t.Errorf("another site: %v", err)
	}
	if list, _ := store.List(ctx, "demo"); len(list) != 1 {
		t.Errorf("the site lists %d accounts", len(list))
	}
}

// A new address frees the old one; a deleted account leaves nothing behind.
func TestAnAccountMovesAndGoes(t *testing.T) {
	for kind, store := range stores(t) {
		t.Run(kind, func(t *testing.T) { accountMovesAndGoes(t, store) })
	}
}

func accountMovesAndGoes(t *testing.T, store *ObjectStore) {
	ctx := context.Background()
	ada, err := store.Create(ctx, "demo", Account{Email: "ada@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, "demo", Account{Email: "bob@example.org"}); err != nil {
		t.Fatal(err)
	}
	moved, err := store.Update(ctx, "demo", ada.ID, func(a *Account) error { a.Email = "bob@example.org"; return nil })
	if !errors.Is(err, ErrExists) || moved != nil {
		t.Errorf("to a taken address: %v", err)
	}
	if _, err := store.Update(ctx, "demo", ada.ID, func(a *Account) error { a.Email = "lovelace@example.org"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ByEmail(ctx, "demo", "ada@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the old address: %v", err)
	}
	if _, err := store.Create(ctx, "demo", Account{Email: "ada@example.org"}); err != nil {
		t.Errorf("the old address is free again: %v", err)
	}
	if err := store.Delete(ctx, "demo", ada.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "demo", ada.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
	emails, _ := store.bucket.List(ctx, "sites/demo/emails")
	accounts, _ := store.bucket.List(ctx, "sites/demo/accounts")
	if len(emails) != 2 || len(accounts) != 2 {
		t.Errorf("left behind: %d addresses, %d accounts", len(emails), len(accounts))
	}
}

// Names that would lead out of the directory are refused.
func TestTheStoreStaysInItsDirectory(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	for _, site := range []string{"", "..", "../x", "a/b", ".hidden"} {
		if _, err := store.Create(ctx, site, Account{Email: "ada@example.org"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("site %q: %v", site, err)
		}
	}
	if _, err := store.Get(ctx, "demo", "../../secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an ID with a path: %v", err)
	}
	for _, email := range []string{"Ada <ada@example.org>", "no address", ""} {
		if _, err := store.Create(ctx, "demo", Account{Email: email}); !errors.Is(err, ErrInvalid) {
			t.Errorf("address %q: %v", email, err)
		}
	}
}
