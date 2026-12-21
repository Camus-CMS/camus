package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/webauthn"
)

// Errors of the user store.
var (
	// ErrNotFound means there is no account of that name.
	ErrNotFound  = errors.New("user not found")
	ErrExists    = errors.New("user already exists")
	ErrInvalid   = errors.New("invalid user data")
	ErrLastAdmin = errors.New("this would leave no enabled administrator")
	// ErrEmailTaken means another account has the e-mail address already.
	ErrEmailTaken = errors.New("e-mail address already used")
	// ErrIdentityTaken means the person of a provider is linked to another account already.
	ErrIdentityTaken = errors.New("identity already linked")
	// ErrPasskeyTaken means a passkey belongs to an account already.
	ErrPasskeyTaken = errors.New("passkey already registered")
	// ErrTokenTaken means the ID of an API token belongs to another one already.
	ErrTokenTaken = errors.New("token already exists")
)

// User is an account. The password is in the file only as a hash; an account that signs in through a provider only
// (Google, say) has none.
type User struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name,omitempty"`
	Email       string   `json:"email,omitempty"`
	Roles       []string `json:"roles"`
	// Groups: the groups an administrator put the account in (see Group).
	Groups []string `json:"groups,omitempty"`
	// Claimed: the groups providers put the account in at its last sign-in through them (see Person.Groups); only such
	// a sign-in changes them.
	Claimed []Claim `json:"claimed,omitempty"`
	// Identities link the account to providers it may sign in through.
	Identities   []Identity `json:"identities,omitempty"`
	PasswordHash string     `json:"password_hash,omitempty"`
	// SecondFactor: the authenticator app the account signs in with besides its password; nil for none.
	SecondFactor *SecondFactor `json:"second_factor,omitempty"`
	// Passkeys: the passkeys the account signs in with, alone or besides its password (see passkey.go).
	Passkeys []Passkey `json:"passkeys,omitempty"`
	// Tokens: the API tokens the scripts of the account reach the API with (see tokens.go).
	Tokens             []Token   `json:"tokens,omitempty"`
	Disabled           bool      `json:"disabled,omitempty"`
	MustChangePassword bool      `json:"must_change_password,omitempty"`
	Epoch              int       `json:"epoch"` // rises on password change, reset and lock: older sessions expire
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	LastLogin          time.Time `json:"last_login,omitempty"`
}

// SecondFactor is the authenticator app of an account, the second factor of its password (see secondfactor.go).
type SecondFactor struct {
	// Secret: the secret it shares with the app, sealed with the key of the sessions (see Service.openSecret).
	Secret string    `json:"secret"`
	Since  time.Time `json:"since"`
	// LastStep: the time step of the last code that was used (see checkTOTP); no code counts twice.
	LastStep int64 `json:"last_step,omitempty"`
	// RecoveryCodes: what the account keeps of the recovery codes it has not used (see recoveryHash).
	RecoveryCodes []string `json:"recovery_codes,omitempty"`
}

// Passkey is a key of WebAuthn an account signs in with (see passkey.go), as its authenticator gave it at its
// registration.
type Passkey struct {
	ID   string `json:"id"`   // the ID of the key (credential ID), base64url
	Name string `json:"name"` // what the person calls it ("YubiKey", "iPhone")
	// PublicKey: the public key in COSE, base64url.
	PublicKey string `json:"public_key"`
	// RPID: the host it is for, the one its sign-ins come from.
	RPID string `json:"rp_id"`
	// SignCount: the counter of signatures of the authenticator at the last sign-in; one that does not rise any more
	// betrays a copy of a key that should not have any (0: the authenticator keeps none).
	SignCount uint32 `json:"sign_count,omitempty"`
	// Synced: the passkey may be copied to other devices of the person, by their password manager or the keychain of
	// their phone, say; otherwise it never leaves its device, such as a security key.
	Synced bool `json:"synced,omitempty"`
	// Transports: how the browser reaches it ("usb", "nfc", "internal", "hybrid"), as it said at the registration.
	Transports []string  `json:"transports,omitempty"`
	Created    time.Time `json:"created"`
	LastUsed   time.Time `json:"last_used,omitzero"`
}

// Identity links an account to a provider: its name (in authz.providers) and the ID it gives the person, which never
// changes, unlike an e-mail address. A link without a subject is an invitation: the first sign-in through the provider
// with the account's e-mail address (confirmed by the provider) makes it; from then on only the subject counts.
type Identity struct {
	Provider string `json:"provider"`
	Subject  string `json:"subject,omitempty"`
}

// Claim is a membership a provider gave: the group and the provider, which alone changes it.
type Claim struct {
	Group    string `json:"group"`
	Provider string `json:"provider"`
}

// HasPassword reports whether the account can sign in with a password.
func (u *User) HasPassword() bool { return u.PasswordHash != "" }

// Identity returns the account's link to the provider.
func (u *User) Identity(provider string) (Identity, bool) {
	for _, id := range u.Identities {
		if id.Provider == provider {
			return id, true
		}
	}
	return Identity{}, false
}

// Has reports whether the user has the role (of its own, not by a group).
func (u *User) Has(role string) bool { return slices.Contains(u.Roles, role) }

// InGroup reports whether an administrator put the account in the group.
func (u *User) InGroup(group string) bool { return slices.Contains(u.Groups, group) }

// Name is the display name, otherwise the login name.
func (u *User) Name() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

func (u *User) clone() *User {
	copied := *u
	copied.Roles = append([]string{}, u.Roles...)
	copied.Groups = slices.Clone(u.Groups)
	copied.Claimed = slices.Clone(u.Claimed)
	copied.Identities = append([]Identity(nil), u.Identities...)
	if u.SecondFactor != nil {
		second := *u.SecondFactor
		second.RecoveryCodes = slices.Clone(u.SecondFactor.RecoveryCodes)
		copied.SecondFactor = &second
	}
	copied.Passkeys = slices.Clone(u.Passkeys)
	for i := range copied.Passkeys {
		copied.Passkeys[i].Transports = slices.Clone(copied.Passkeys[i].Transports)
	}
	copied.Tokens = slices.Clone(u.Tokens)
	for i := range copied.Tokens {
		copied.Tokens[i].Roles = slices.Clone(copied.Tokens[i].Roles)
	}
	return &copied
}

var (
	usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,39}$`)
	roleRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	// the names of providers and groups follow the rules of roles
	providerRe = roleRe
	groupRe    = roleRe
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// NormalizeUsername turns the input into the login name (lower case, no whitespace at the edges).
func NormalizeUsername(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// NormalizeEmail turns the input into the form an account keeps (lower case, no whitespace at the edges).
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func validate(user *User) error {
	if !usernameRe.MatchString(user.Username) {
		return fmt.Errorf(
			"%w: username must be 3 to 40 characters (a-z, 0-9, . _ -) and start with a letter or digit",
			ErrInvalid,
		)
	}
	if len([]rune(user.DisplayName)) > 80 {
		return fmt.Errorf("%w: display name is too long (80 characters)", ErrInvalid)
	}
	if user.Email != "" && (len(user.Email) > 254 || !emailRe.MatchString(user.Email)) {
		return fmt.Errorf("%w: the e-mail address is not valid", ErrInvalid)
	}
	if err := validRoles(user.Roles); err != nil {
		return err
	}
	in := map[string]bool{}
	for _, group := range user.Groups {
		if !groupRe.MatchString(group) || in[group] {
			return fmt.Errorf("%w: invalid or repeated group %q", ErrInvalid, group)
		}
		in[group] = true
	}
	claimed := map[Claim]bool{}
	for _, claim := range user.Claimed {
		if !groupRe.MatchString(claim.Group) || !providerRe.MatchString(claim.Provider) || claimed[claim] {
			return fmt.Errorf("%w: invalid or repeated group %q of %q", ErrInvalid, claim.Group, claim.Provider)
		}
		claimed[claim] = true
	}
	linked := map[string]bool{}
	for _, id := range user.Identities {
		if !providerRe.MatchString(id.Provider) || id.Provider == PasswordProvider || id.Provider == PasskeyProvider ||
			linked[id.Provider] ||
			len(id.Subject) > 255 || strings.ContainsFunc(id.Subject, unicode.IsControl) {
			return fmt.Errorf("%w: invalid or repeated way of signing in %q", ErrInvalid, id.Provider)
		}
		if id.Subject == "" && user.Email == "" {
			return fmt.Errorf(
				"%w: an account that signs in through a provider needs an e-mail address",
				ErrInvalid,
			)
		}
		linked[id.Provider] = true
	}
	if err := validPasskeys(user.Passkeys); err != nil {
		return err
	}
	return validTokens(user.Tokens)
}

// validPasskeys checks the passkeys of an account: each has an ID, a public key and the host it is for, and a name of
// at most maxPasskeyName characters, and there are at most maxPasskeys.
func validPasskeys(keys []Passkey) error {
	if len(keys) > maxPasskeys {
		return fmt.Errorf("%w: an account has at most 20 passkeys", ErrInvalid)
	}
	for _, key := range keys {
		if key.ID == "" || len(key.ID) > 2*webauthn.MaxCredentialID || key.PublicKey == "" || key.RPID == "" {
			return fmt.Errorf("%w: a passkey is incomplete", ErrInvalid)
		}
		if len([]rune(key.Name)) > maxPasskeyName || strings.ContainsFunc(key.Name, unicode.IsControl) {
			return fmt.Errorf("%w: the name of a passkey has at most 64 characters", ErrInvalid)
		}
	}
	return nil
}

// validRoles checks that the roles are valid and none is repeated.
func validRoles(roles []string) error {
	seen := map[string]bool{}
	for _, role := range roles {
		if !roleRe.MatchString(role) || seen[role] {
			return fmt.Errorf("%w: invalid or repeated role %q", ErrInvalid, role)
		}
		seen[role] = true
	}
	return nil
}

type fileData struct {
	Version int      `json:"version"`
	Users   []*User  `json:"users"`
	Groups  []*Group `json:"groups,omitempty"`
}

// state is what the file holds: the accounts and the groups.
type state struct {
	users  []*User
	groups []*Group
}

func (st *state) user(username string) *User {
	for _, user := range st.users {
		if user.Username == username {
			return user
		}
	}
	return nil
}

func (st *state) group(name string) *Group {
	for _, group := range st.groups {
		if group.Name == name {
			return group
		}
	}
	return nil
}

// admin reports whether the account is an enabled administrator as far as the file says: by its own role or by a
// group an administrator put it in. Groups of providers do not count here: they can go at any sign-in.
func (st *state) admin(user *User) bool {
	if user == nil || user.Disabled {
		return false
	}
	if user.Has("admin") {
		return true
	}
	for _, name := range user.Groups {
		if group := st.group(name); group != nil && slices.Contains(group.Roles, "admin") {
			return true
		}
	}
	return false
}

func (st *state) admins() int {
	count := 0
	for _, user := range st.users {
		if st.admin(user) {
			count++
		}
	}
	return count
}

func (st *state) clone() *state {
	work := &state{users: make([]*User, len(st.users)), groups: make([]*Group, len(st.groups))}
	for i, user := range st.users {
		work.users[i] = user.clone()
	}
	for i, group := range st.groups {
		work.groups[i] = group.clone()
	}
	return work
}

// Store keeps the users in a JSON file, users.json (readable by the owner only), in a directory or a bucket (see
// storefile.go). The file is read again whenever it changes, so a "camus user …" in the terminal takes effect on the
// running server. Writes happen under a lock (also between processes) and replace the file whole.
type Store struct {
	// Audit hears of every change of an account or a group before it is written (see changes.go), and may refuse it:
	// a change it cannot record is not made.
	Audit audit.Recorder

	mu    sync.Mutex
	file  *storeFile
	state state
}

// usersKey is the name of the user file.
const usersKey = "users.json"

// OpenStore opens (and, if necessary, creates) the directory dir and reads the user file.
func OpenStore(dir string) (*Store, error) {
	file, err := dirFile(dir, usersKey)
	if err != nil {
		return nil, err
	}
	return openStore(file)
}

// OpenStoreIn reads the user file of a bucket, which it asks for changes at most once a second by the clock now.
func OpenStoreIn(bucket objectstore.Remote, now func() time.Time) (*Store, error) {
	return openStore(bucketFile(bucket, usersKey, now))
}

func openStore(file *storeFile) (*Store, error) {
	s := &Store{file: file}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// load reads the file afresh (mu must be held, or nobody else have the Store yet).
func (s *Store) load() error {
	data, err := s.file.read()
	if err != nil {
		return err
	}
	return s.parse(data)
}

func (s *Store) parse(data []byte) error {
	if data == nil {
		s.state = state{}
		return nil
	}
	var fd fileData
	if err := json.Unmarshal(data, &fd); err != nil {
		return fmt.Errorf("%s: %w", s.file, err)
	}
	s.state = state{users: fd.Users, groups: fd.Groups}
	return nil
}

// refresh reads the file again if it changed since the last time (mu must be held).
func (s *Store) refresh() {
	if data, changed := s.file.changed(); changed && s.parse(data) != nil {
		s.file.forget() // the last good state stays, and the file is read again the next time
	}
}

// Get returns a copy of the account with this login name.
func (s *Store) Get(username string) (*User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	username = NormalizeUsername(username)
	for _, user := range s.state.users {
		if user.Username == username {
			return user.clone(), true
		}
	}
	return nil, false
}

// GetByID returns the user with the ID.
func (s *Store) GetByID(id string) (*User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, user := range s.state.users {
		if user.ID == id {
			return user.clone(), true
		}
	}
	return nil, false
}

// GetByIdentity returns the account linked to the person of a provider.
func (s *Store) GetByIdentity(provider, subject string) (*User, bool) {
	if subject == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, user := range s.state.users {
		if id, ok := user.Identity(provider); ok && id.Subject == subject {
			return user.clone(), true
		}
	}
	return nil, false
}

// GetByPasskey returns the account with the passkey of the ID.
func (s *Store) GetByPasskey(id string) (*User, bool) {
	if id == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, user := range s.state.users {
		if slices.ContainsFunc(user.Passkeys, func(key Passkey) bool { return key.ID == id }) {
			return user.clone(), true
		}
	}
	return nil, false
}

// GetByEmail returns the account with the e-mail address.
func (s *Store) GetByEmail(email string) (*User, bool) {
	email = NormalizeEmail(email)
	if email == "" {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, user := range s.state.users {
		if user.Email == email {
			return user.clone(), true
		}
	}
	return nil, false
}

// List returns all accounts, sorted by login name.
func (s *Store) List() []*User {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]*User, len(s.state.users))
	for i, user := range s.state.users {
		out[i] = user.clone()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// Count returns the number of accounts.
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return len(s.state.users)
}

// lock takes the lock of the user file.
func (s *Store) lock() (func(), error) { return s.file.lock("the user store") }

// mutate reads the current state, applies fn, checks the rules and writes atomically. The account self (if not
// empty), who makes the change, must not stop being an administrator by it.
func (s *Store) mutate(ctx context.Context, self string, fn func(st *state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.load(); err != nil { // read afresh: another process may have written in the meantime
		return err
	}
	before, wasAdmin := s.state.admins(), self != "" && s.state.admin(s.state.user(self))
	work := s.state.clone()
	if err := fn(work); err != nil {
		return err
	}
	if err := checkAll(work); err != nil {
		return err
	}
	if wasAdmin && !work.admin(work.user(self)) {
		return ErrSelf
	}
	if before > 0 && work.admins() == 0 {
		return ErrLastAdmin
	}
	if err := recordChanges(ctx, s.Audit, &s.state, work); err != nil {
		return err
	}
	sort.Slice(work.groups, func(i, j int) bool { return work.groups[i].Name < work.groups[j].Name })
	data, err := json.MarshalIndent(fileData{Version: 1, Users: work.users, Groups: work.groups}, "", "  ")
	if err != nil {
		return err
	}
	if err := s.file.write(data); err != nil {
		return err
	}
	return s.load()
}

// checkAll validates every account and group, that names, e-mail addresses, the people of providers, the passkeys and
// the API tokens are unique and that the groups of the accounts exist.
func checkAll(st *state) error {
	groups := map[string]bool{}
	for _, group := range st.groups {
		if err := validateGroup(group); err != nil {
			return err
		}
		if groups[group.Name] {
			return ErrGroupExists
		}
		groups[group.Name] = true
	}
	names, emails, subjects, keys := map[string]bool{}, map[string]bool{}, map[Identity]bool{}, map[string]bool{}
	tokens := map[string]bool{}
	for _, user := range st.users {
		user.Email = NormalizeEmail(user.Email)
		if err := validate(user); err != nil {
			return err
		}
		for _, group := range user.Groups {
			if !groups[group] {
				return fmt.Errorf("%w: there is no group %q", ErrInvalid, group)
			}
		}
		for _, claim := range user.Claimed {
			if !groups[claim.Group] {
				return fmt.Errorf("%w: there is no group %q", ErrInvalid, claim.Group)
			}
		}
		if names[user.Username] {
			return ErrExists
		}
		names[user.Username] = true
		if user.Email != "" && emails[user.Email] {
			return ErrEmailTaken
		}
		emails[user.Email] = true
		for _, id := range user.Identities {
			if id.Subject != "" && subjects[id] {
				return ErrIdentityTaken
			}
			subjects[id] = id.Subject != ""
		}
		if err := uniqueCredentials(user, keys, tokens); err != nil {
			return err
		}
	}
	return nil
}

// uniqueCredentials checks that the passkeys and the API tokens of the account are no other one's, whose IDs keys and
// tokens hold, and adds its own.
func uniqueCredentials(user *User, keys, tokens map[string]bool) error {
	for _, key := range user.Passkeys {
		if keys[key.ID] {
			return ErrPasskeyTaken
		}
		keys[key.ID] = true
	}
	for _, token := range user.Tokens {
		if tokens[token.ID] {
			return ErrTokenTaken
		}
		tokens[token.ID] = true
	}
	return nil
}

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Create creates an account; the login name is normalized, the store sets ID and timestamps.
func (s *Store) Create(ctx context.Context, user User) (*User, error) {
	user.Username = NormalizeUsername(user.Username)
	user.ID, user.CreatedAt, user.UpdatedAt = newID(), time.Now().UTC(), time.Now().UTC()
	if user.Roles == nil {
		user.Roles = []string{}
	}
	err := s.mutate(ctx, "", func(st *state) error {
		st.users = append(st.users, user.clone())
		return nil
	})
	if err != nil {
		return nil, err
	}
	got, _ := s.GetByID(user.ID)
	return got, nil
}

// Update changes an account (by login name) under the lock; fn may change everything except ID and login name.
func (s *Store) Update(ctx context.Context, username string, fn func(user *User) error) (*User, error) {
	return s.update(ctx, "", username, func(user *User, _ *state) error { return fn(user) })
}

// update is Update by the account self (see mutate), where fn also sees the groups.
func (s *Store) update(
	ctx context.Context, self, username string, fn func(user *User, st *state) error,
) (*User, error) {
	username = NormalizeUsername(username)
	var id string
	err := s.mutate(ctx, NormalizeUsername(self), func(st *state) error {
		user := st.user(username)
		if user == nil {
			return ErrNotFound
		}
		if err := fn(user, st); err != nil {
			return err
		}
		user.Username, id = username, user.ID
		user.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	got, _ := s.GetByID(id)
	return got, nil
}

// Delete removes an account.
func (s *Store) Delete(ctx context.Context, username string) error {
	username = NormalizeUsername(username)
	return s.mutate(ctx, "", func(st *state) error {
		for i, user := range st.users {
			if user.Username == username {
				st.users = slices.Delete(st.users, i, i+1)
				return nil
			}
		}
		return ErrNotFound
	})
}
