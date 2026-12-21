package visitor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/webauthn"
)

// Errors of the store.
var (
	ErrNotFound = errors.New("no such account")
	ErrExists   = errors.New("an account with this address exists")
	ErrInvalid  = errors.New("invalid account")
	// ErrLinked: the person at the service signs in to another account of the site already.
	ErrLinked = errors.New("linked to another account")
)

// Account is the account of a visitor of one site.
type Account struct {
	ID    string   `json:"id"`
	Email string   `json:"email"`
	Name  string   `json:"name,omitempty"`
	Roles []string `json:"roles"`
	// PasswordHash is "" until the visitor takes up the invitation and chooses a password, and for an account that
	// signs in otherwise alone: by links, through a service, with a passkey.
	PasswordHash string `json:"password_hash,omitempty"`
	// Links: the account signed in with a link by e-mail, or took up its invitation or registration without a
	// password, and signs in by links (see links.go).
	Links bool `json:"links,omitempty"`
	// Identities are the people at the services the account signs in through besides its password (see
	// providers.go), at most one at each service.
	Identities []Identity `json:"identities,omitempty"`
	// Passkeys are the passkeys the account signs in with besides its password (see passkeys.go).
	Passkeys []auth.Passkey `json:"passkeys,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	// Pending: the visitor registered, and the account waits until a publisher approves it (see Approve).
	Pending bool `json:"pending,omitempty"`
	// Epoch rises whenever the password is set, the account is locked or signs out: the sessions and the links sent
	// before end.
	Epoch     int       `json:"epoch"`
	InvitedBy string    `json:"invited_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	LastLogin time.Time `json:"last_login,omitzero"`
}

// Identity links an account to a person at a service visitors sign in through: the name of the service
// (visitors.providers) and the ID it gives the person, which never changes, unlike their address; since when.
type Identity struct {
	Provider string    `json:"provider"`
	Subject  string    `json:"subject"`
	Since    time.Time `json:"since"`
}

// Identity is the person at the service the account signs in through (false: none).
func (a *Account) Identity(provider string) (Identity, bool) {
	at := slices.IndexFunc(a.Identities, func(id Identity) bool { return id.Provider == provider })
	if at < 0 {
		return Identity{}, false
	}
	return a.Identities[at], true
}

// SignsIn says whether the account has a way to sign in: a password, links by e-mail, a service or a passkey.
func (a *Account) SignsIn() bool {
	return a.PasswordHash != "" || a.Links || len(a.Identities) > 0 || len(a.Passkeys) > 0
}

// holds says whether the account signs in as the person at the service.
func (a *Account) holds(provider, subject string) bool {
	identity, ok := a.Identity(provider)
	return ok && identity.Subject == subject
}

// Store keeps the accounts of the visitors, apart for each site (by its name).
type Store interface {
	Get(ctx context.Context, site, id string) (*Account, error)
	ByEmail(ctx context.Context, site, email string) (*Account, error)
	// ByIdentity is the account that signs in as the person at the service.
	ByIdentity(ctx context.Context, site, provider, subject string) (*Account, error)
	List(ctx context.Context, site string) ([]*Account, error)
	// Create stores a new account (ErrExists: the address has one), with a new ID, or with the one it has where a
	// passkey names it already (see JoinWithPasskey): ErrExists where another account has that ID.
	Create(ctx context.Context, site string, account Account) (*Account, error)
	// Update changes an account under a lock, so that two servers changing it at once lose nothing.
	Update(ctx context.Context, site, id string, change func(account *Account) error) (*Account, error)
	Delete(ctx context.Context, site, id string) error
}

// NormalizeEmail is an address as it is compared: without spaces around it, in lower case.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// validEmail says whether email is a bare address (no name, no angle brackets), as a visitor types it.
func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && parsed.Name == "" && len(email) <= 254
}

// ObjectStore keeps every account in an object of its own (see package objectstore), below sites/<site>/:
// accounts/<id>.json, for every address emails/<hash> with the ID of its account, and for every person at a service it
// signs in through identities/<hash>. Such an object is created only where there is none, so two servers that create
// an account for the same address or link the same person at the same time cannot both succeed.
// It suits a directory that every live server and the editorial server mount, and a bucket they share; what it
// writes, it writes whole.
type ObjectStore struct {
	bucket objectstore.Bucket
	Now    func() time.Time
}

// NewObjectStore keeps the accounts (and the subscriptions, see subscriptions_store.go) in bucket.
func NewObjectStore(bucket objectstore.Bucket) *ObjectStore {
	return &ObjectStore{bucket: bucket, Now: time.Now}
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// siteDir is the directory of a site, or an error for a name that is no single plain path segment.
func (s *ObjectStore) siteDir(site string) (string, error) {
	if site == "" || site != path.Base(site) || strings.HasPrefix(site, ".") || strings.ContainsAny(site, `/\`) {
		return "", fmt.Errorf("%w: site %q", ErrInvalid, site)
	}
	return "sites/" + site, nil
}

func (s *ObjectStore) accountKey(site, id string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	if !idPattern.MatchString(id) {
		return "", ErrNotFound
	}
	return dir + "/accounts/" + id + ".json", nil
}

func (s *ObjectStore) emailKey(site, email string) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(NormalizeEmail(email)))
	return dir + "/emails/" + hex.EncodeToString(sum[:]), nil
}

func (s *ObjectStore) identityKey(site string, identity Identity) (string, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(identity.Provider + "\x00" + identity.Subject))
	return dir + "/identities/" + hex.EncodeToString(sum[:]), nil
}

// readJSON reads the object of key into value, and returns its version (ErrNotFound: there is none).
func (s *ObjectStore) readJSON(ctx context.Context, key string, value any) (string, error) {
	read, err := s.bucket.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(read.Data, value); err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	return read.Version, nil
}

func encode(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// write replaces the object whole: a reader sees the old account or the new one, never half of one.
func (s *ObjectStore) write(ctx context.Context, key string, value any) error {
	data, err := encode(value)
	if err != nil {
		return err
	}
	return s.bucket.Put(ctx, key, data)
}

// replace writes the object if it is still the version read under the lock: should the lock have been taken over
// meanwhile (a change that took longer than objectstore.StaleLock), the change of the other is not lost.
func (s *ObjectStore) replace(ctx context.Context, key string, value any, version string) error {
	data, err := encode(value)
	if err != nil {
		return err
	}
	if err := s.bucket.Replace(ctx, key, data, version); errors.Is(err, objectstore.ErrChanged) {
		return fmt.Errorf("%s was changed by another server meanwhile", key)
	} else if err != nil {
		return err
	}
	return nil
}

func (s *ObjectStore) read(ctx context.Context, key string) (*Account, string, error) {
	var account Account
	version, err := s.readJSON(ctx, key, &account)
	if err != nil {
		return nil, "", err
	}
	return &account, version, nil
}

// Get returns the account with the ID.
func (s *ObjectStore) Get(ctx context.Context, site, id string) (*Account, error) {
	key, err := s.accountKey(site, id)
	if err != nil {
		return nil, err
	}
	account, _, err := s.read(ctx, key)
	return account, err
}

// ByEmail returns the account with the address.
func (s *ObjectStore) ByEmail(ctx context.Context, site, email string) (*Account, error) {
	key, err := s.emailKey(site, email)
	if err != nil {
		return nil, err
	}
	return s.heldBy(ctx, site, key, func(account *Account) bool { return account.Email == NormalizeEmail(email) })
}

// ByIdentity returns the account that signs in as the person at the service.
func (s *ObjectStore) ByIdentity(ctx context.Context, site, provider, subject string) (*Account, error) {
	key, err := s.identityKey(site, Identity{Provider: provider, Subject: subject})
	if err != nil {
		return nil, err
	}
	return s.heldBy(ctx, site, key, func(account *Account) bool { return account.holds(provider, subject) })
}

// heldBy is the account the claim of key names, while it still holds what it claimed.
func (s *ObjectStore) heldBy(ctx context.Context, site, key string, holds func(*Account) bool) (*Account, error) {
	held, err := s.bucket.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	account, err := s.Get(ctx, site, strings.TrimSpace(string(held.Data)))
	if err != nil {
		return nil, err
	}
	if !holds(account) { // the claim of an address or a person the account gave up
		return nil, ErrNotFound
	}
	return account, nil
}

// List returns the accounts of a site, by address.
func (s *ObjectStore) List(ctx context.Context, site string) ([]*Account, error) {
	dir, err := s.siteDir(site)
	if err != nil {
		return nil, err
	}
	entries, err := s.bucket.List(ctx, dir+"/accounts")
	if err != nil {
		return nil, err
	}
	accounts := []*Account{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name, ".json")
		if entry.Dir || !ok || !idPattern.MatchString(id) {
			continue
		}
		account, _, err := s.read(ctx, dir+"/accounts/"+entry.Name)
		if errors.Is(err, ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	slices.SortFunc(accounts, func(a, b *Account) int { return strings.Compare(a.Email, b.Email) })
	return accounts, nil
}

// claim makes the object of key (an address, a person at a service) for the account id; taken: the error when another
// account holds it, which holds says. A claim whose account is gone (a create that broke off halfway) is taken over.
func (s *ObjectStore) claim(ctx context.Context, site, key, id string, taken error, holds func(*Account) bool) error {
	for range 2 {
		err := s.bucket.Create(ctx, key, []byte(id+"\n"))
		if !errors.Is(err, objectstore.ErrExists) {
			return err
		}
		held, err := s.bucket.Get(ctx, key)
		if errors.Is(err, objectstore.ErrNotFound) { // given up meanwhile
			continue
		}
		if err != nil {
			return err
		}
		owner := strings.TrimSpace(string(held.Data))
		if owner == id {
			return nil
		}
		account, err := s.Get(ctx, site, owner)
		if err == nil && holds(account) {
			return taken
		}
		// The account does not hold it (yet): a create or a move under way holds it for a moment, one that broke off
		// halfway left the claim behind, which is taken over once it is old (only by one server: Replace).
		if time.Since(held.ModTime) < objectstore.StaleLock {
			return taken
		}
		if err := s.bucket.Replace(ctx, key, []byte(id+"\n"), held.Version); err == nil {
			return nil
		} else if !errors.Is(err, objectstore.ErrChanged) {
			return err
		}
	}
	return taken
}

// claimEmail claims the address for the account id (ErrExists: another account has it).
func (s *ObjectStore) claimEmail(ctx context.Context, site, email, id string) error {
	key, err := s.emailKey(site, email)
	if err != nil {
		return err
	}
	return s.claim(ctx, site, key, id, ErrExists, func(account *Account) bool {
		return account.Email == NormalizeEmail(email)
	})
}

// claimIdentities claims the people at the services for the account id (ErrLinked: another account signs in as one
// of them); none of them, should one fail.
func (s *ObjectStore) claimIdentities(ctx context.Context, site, id string, identities []Identity) error {
	for i, identity := range identities {
		key, err := s.identityKey(site, identity)
		if err == nil {
			err = s.claim(ctx, site, key, id, ErrLinked, func(account *Account) bool {
				return account.holds(identity.Provider, identity.Subject)
			})
		}
		if err != nil {
			s.releaseIdentities(ctx, site, id, identities[:i])
			return err
		}
	}
	return nil
}

// release removes the object of key if it still belongs to the account id.
func (s *ObjectStore) release(ctx context.Context, key, id string) {
	if held, err := s.bucket.Get(ctx, key); err == nil && strings.TrimSpace(string(held.Data)) == id {
		_ = s.bucket.Delete(ctx, key)
	}
}

// releaseEmail gives up the claim of the address, if the account id holds it.
func (s *ObjectStore) releaseEmail(ctx context.Context, site, email, id string) {
	if key, err := s.emailKey(site, email); err == nil {
		s.release(ctx, key, id)
	}
}

// releaseIdentities gives up the claims of the people at the services, where the account id holds them.
func (s *ObjectStore) releaseIdentities(ctx context.Context, site, id string, identities []Identity) {
	for _, identity := range identities {
		if key, err := s.identityKey(site, identity); err == nil {
			s.release(ctx, key, id)
		}
	}
}

// otherIdentities are those of these that those does not have.
func otherIdentities(these, those []Identity) []Identity {
	var out []Identity
	for _, identity := range these {
		if !slices.ContainsFunc(those, func(other Identity) bool {
			return other.Provider == identity.Provider && other.Subject == identity.Subject
		}) {
			out = append(out, identity)
		}
	}
	return out
}

// checkIdentities refuses a person without service or ID, and two at the same service.
func checkIdentities(identities []Identity) error {
	for i, identity := range identities {
		if identity.Provider == "" || identity.Subject == "" {
			return fmt.Errorf("%w: a person at a service without its name or ID", ErrInvalid)
		}
		same := func(other Identity) bool { return other.Provider == identity.Provider }
		if slices.ContainsFunc(identities[:i], same) {
			return fmt.Errorf("%w: two people at %s", ErrInvalid, identity.Provider)
		}
	}
	return nil
}

// checkPasskeys refuses more than maxPasskeys, one without its ID, public key or host, an ID twice, and a name longer
// than maxPasskeyName.
func checkPasskeys(keys []auth.Passkey) error {
	if len(keys) > maxPasskeys {
		return fmt.Errorf("%w: more than %d passkeys", ErrInvalid, maxPasskeys)
	}
	for i, key := range keys {
		if key.ID == "" || len(key.ID) > 2*webauthn.MaxCredentialID || key.PublicKey == "" || key.RPID == "" {
			return fmt.Errorf("%w: a passkey is incomplete", ErrInvalid)
		}
		if slices.ContainsFunc(keys[:i], func(other auth.Passkey) bool { return other.ID == key.ID }) {
			return fmt.Errorf("%w: a passkey twice", ErrInvalid)
		}
		if utf8.RuneCountInString(key.Name) > maxPasskeyName {
			return fmt.Errorf("%w: the name of a passkey is too long", ErrInvalid)
		}
	}
	return nil
}

// lock takes the lock of the object of key.
func (s *ObjectStore) lock(ctx context.Context, key string) (func(), error) {
	unlock, err := s.bucket.Lock(ctx, key)
	if errors.Is(err, objectstore.ErrLocked) {
		return nil, errors.New("the account is locked by another process")
	}
	return unlock, err
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Create stores a new account.
func (s *ObjectStore) Create(ctx context.Context, site string, account Account) (*Account, error) {
	account.Email = NormalizeEmail(account.Email)
	if !validEmail(account.Email) {
		return nil, fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, account.Email)
	}
	switch {
	case account.ID == "":
		account.ID = newID()
	case !idPattern.MatchString(account.ID):
		return nil, fmt.Errorf("%w: the ID %q", ErrInvalid, account.ID)
	}
	now := s.Now().UTC()
	account.CreatedAt, account.UpdatedAt = now, now
	if account.Roles == nil {
		account.Roles = []string{}
	}
	if err := checkIdentities(account.Identities); err != nil {
		return nil, err
	}
	if err := checkPasskeys(account.Passkeys); err != nil {
		return nil, err
	}
	key, err := s.accountKey(site, account.ID)
	if err != nil {
		return nil, err
	}
	if err := s.claimEmail(ctx, site, account.Email, account.ID); err != nil {
		return nil, err
	}
	if err := s.claimIdentities(ctx, site, account.ID, account.Identities); err != nil {
		s.releaseEmail(ctx, site, account.Email, account.ID)
		return nil, err
	}
	data, err := encode(account)
	if err == nil {
		err = s.bucket.Create(ctx, key, data) // never over another account of the ID
	}
	if err != nil {
		s.releaseEmail(ctx, site, account.Email, account.ID)
		s.releaseIdentities(ctx, site, account.ID, account.Identities)
		if errors.Is(err, objectstore.ErrExists) {
			return nil, fmt.Errorf("%w: the ID %s", ErrExists, account.ID)
		}
		return nil, err
	}
	return &account, nil
}

// Update changes an account under its lock; a new address and a new person at a service are claimed before, the old
// ones given up after.
func (s *ObjectStore) Update(ctx context.Context, site, id string, change func(account *Account) error) (*Account,
	error,
) {
	key, err := s.accountKey(site, id)
	if err != nil {
		return nil, err
	}
	unlock, err := s.lock(ctx, key)
	if err != nil {
		return nil, err
	}
	defer unlock()
	account, version, err := s.read(ctx, key)
	if err != nil {
		return nil, err
	}
	before, had := account.Email, slices.Clone(account.Identities)
	if err := change(account); err != nil {
		return nil, err
	}
	account.ID, account.Email = id, NormalizeEmail(account.Email)
	if !validEmail(account.Email) {
		return nil, fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, account.Email)
	}
	if err := checkIdentities(account.Identities); err != nil {
		return nil, err
	}
	if err := checkPasskeys(account.Passkeys); err != nil {
		return nil, err
	}
	added, removed := otherIdentities(account.Identities, had), otherIdentities(had, account.Identities)
	if account.Email != before {
		if err := s.claimEmail(ctx, site, account.Email, id); err != nil {
			return nil, err
		}
	}
	if err := s.claimIdentities(ctx, site, id, added); err != nil {
		if account.Email != before {
			s.releaseEmail(ctx, site, account.Email, id)
		}
		return nil, err
	}
	account.UpdatedAt = s.Now().UTC()
	if err := s.replace(ctx, key, account, version); err != nil {
		if account.Email != before {
			s.releaseEmail(ctx, site, account.Email, id)
		}
		s.releaseIdentities(ctx, site, id, added)
		return nil, err
	}
	if account.Email != before {
		s.releaseEmail(ctx, site, before, id)
	}
	s.releaseIdentities(ctx, site, id, removed)
	return account, nil
}

// Delete removes an account and the claims of its address and of its people at services: nothing of it stays behind.
func (s *ObjectStore) Delete(ctx context.Context, site, id string) error {
	key, err := s.accountKey(site, id)
	if err != nil {
		return err
	}
	unlock, err := s.lock(ctx, key)
	if err != nil {
		return err
	}
	defer unlock()
	account, _, err := s.read(ctx, key)
	if err != nil {
		return err
	}
	if err := s.bucket.Delete(ctx, key); err != nil {
		return err
	}
	s.releaseEmail(ctx, site, account.Email, id)
	s.releaseIdentities(ctx, site, id, account.Identities)
	return nil
}
