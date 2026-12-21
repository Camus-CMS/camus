// Package usersettings keeps what each person chooses for the editorial UI for themselves: its color scheme and
// language, where it starts after signing in (a site and an area), whether leaving an editor asks what becomes of the
// draft, and which e-mails the editorial server sends them, at once or collected once a day (see Collect), with what it
// told them once (Told) and what it has to tell them until they have seen it (see Notice). It works for every way
// of signing in (the built-in login, a gateway, the development user), so it does not live in the accounts of the
// built-in login but in a store of its own (configured like a mount, but not mounted into the virtual file system): one
// small JSON file per user. Of somebody who signs in through a gateway, of whom Camus keeps no account, the file also
// holds how they were last seen (Seen): their address for the e-mails.
package usersettings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// The color schemes of the UI: follow the system setting, or always light or dark.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// languageRe is a language the UI may speak: a code of the language packs ("de", "pt-BR"). Whether there is a pack for
// it the admin API checks; a pack removed later leaves the UI and the e-mails in English.
var languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

// StartViews are the areas the UI can start in: those every editor has (not the users or the maintenance of
// administrators). The dashboard is where it starts unless the user chose another.
var StartViews = []string{"dashboard", "changes", "content", "media", "tasks", "extensions", "releases"}

// The kinds of e-mails the editorial server sends its people (see admin/notify.go).
const (
	MailApprovals = "approvals" // a request for an approval, or an emergency, that they may decide about
	MailDecisions = "decisions" // what became of a request they submitted, or of one of a workspace they manage
	MailTasks     = "tasks"     // a task given to them, a comment on a task that is theirs
	MailCatalog   = "catalog"   // a newer version of a package installed from a catalog, or the one installed withdrawn
	// MailOverwritten: somebody saved a page over changes of theirs (see NoticeOverwritten)
	MailOverwritten = "overwritten"
	MailComments    = "comments" // comments of visitors that wait for them, on a site they publish
)

// How a user gets a kind of e-mails (see Settings.Delivery).
const (
	DeliveryNow    = "now"    // each at once
	DeliveryDigest = "digest" // collected, in one e-mail a day at DigestAt
	DeliveryOff    = "off"    // not at all
)

// DefaultDigestAt is when the collected e-mails go out where a user chose no time.
const DefaultDigestAt = "07:00"

// MailKinds is a choice for each kind of e-mails: those switched off, or those collected.
type MailKinds struct {
	Approvals bool `json:"approvals"`
	Decisions bool `json:"decisions"`
	Tasks     bool `json:"tasks"`
	Catalog   bool `json:"catalog"`
	// Overwritten: see MailOverwritten
	Overwritten bool `json:"overwritten"`
	Comments    bool `json:"comments"`
}

// ErrInvalid means a setting with a value the UI does not know.
var ErrInvalid = errors.New("invalid setting")

// Settings are one user's choices. A field that is not set has its default (see Defaults).
type Settings struct {
	Theme string `json:"theme"`
	// Language: "" while the user has not chosen one; the UI then keeps the language of the browser it runs in.
	Language string `json:"language"`
	// StartSite: the site the UI chooses after signing in; "" for the default site. The API checks that the site
	// exists when it is chosen; one that was removed from the configuration later counts as "" in the UI.
	StartSite string `json:"start_site"`
	// StartView: the area the UI opens with when no address says otherwise.
	StartView string `json:"start_view"`
	// KeepDrafts: leaving an editor (the form, or a page edited in place) always keeps the draft of the page; otherwise
	// it asks whether to keep it or throw it away.
	KeepDrafts bool `json:"keep_drafts"`
	// Workspace: the workspace the user works in ("": the working tree; see package workspace). It is chosen through
	// the workspaces (SetWorkspace), which check that the user may work in it, not through an Update.
	Workspace string `json:"workspace"`
	// MailOff: the kinds of e-mails the user switched off; every other kind they get, where their account has an
	// address and the server sends e-mails.
	MailOff MailKinds `json:"mail_off"`
	// MailDigest: the kinds of e-mails the user gets collected, in one e-mail a day at DigestAt, rather than each at
	// once (a kind switched off they get neither way).
	MailDigest MailKinds `json:"mail_digest"`
	// DigestAt: when the collected e-mails go out, "15:04" in DigestZone (the time zone of the browser in which the
	// user chose it; "" for none, where the editorial server takes that of the default site).
	DigestAt   string `json:"digest_at"`
	DigestZone string `json:"digest_zone"`
}

// has says whether the choice is made for a kind (MailApprovals etc.).
func (k MailKinds) has(kind string) bool {
	switch kind {
	case MailApprovals:
		return k.Approvals
	case MailDecisions:
		return k.Decisions
	case MailTasks:
		return k.Tasks
	case MailCatalog:
		return k.Catalog
	case MailOverwritten:
		return k.Overwritten
	case MailComments:
		return k.Comments
	}
	return false
}

// MailKindNames are the kinds of e-mails, in the order the UI shows them.
var MailKindNames = []string{MailApprovals, MailDecisions, MailTasks, MailOverwritten, MailComments, MailCatalog}

// Delivery says how the user gets e-mails of a kind (MailApprovals etc.): DeliveryNow, DeliveryDigest or DeliveryOff
// (also for a kind the server does not know).
func (s Settings) Delivery(kind string) string {
	switch {
	case !slices.Contains(MailKindNames, kind) || s.MailOff.has(kind):
		return DeliveryOff
	case s.MailDigest.has(kind):
		return DeliveryDigest
	}
	return DeliveryNow
}

// Mails says whether the user gets e-mails of a kind (MailApprovals etc.), at once or collected.
func (s Settings) Mails(kind string) bool { return s.Delivery(kind) != DeliveryOff }

// Defaults are the settings of somebody who has not chosen anything yet.
func Defaults() Settings {
	return Settings{Theme: ThemeSystem, StartView: "dashboard", DigestAt: DefaultDigestAt}
}

// Update is a change of some settings: what is nil stays as it is ("" resets the language and the start site).
type Update struct {
	Theme      *string `json:"theme"`
	Language   *string `json:"language"`
	StartSite  *string `json:"start_site"`
	StartView  *string `json:"start_view"`
	KeepDrafts *bool   `json:"keep_drafts"`
	// MailOff replaces the kinds of e-mails switched off, all of them; MailDigest those collected.
	MailOff    *MailKinds `json:"mail_off"`
	MailDigest *MailKinds `json:"mail_digest"`
	// DigestAt and DigestZone: when the collected e-mails go out ("07:00"), and in which time zone ("Europe/Berlin";
	// "" for that of the default site).
	DigestAt   *string `json:"digest_at"`
	DigestZone *string `json:"digest_zone"`
}

// digestAt is a time of the day, "07:00".
var digestAt = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// validZone says whether zone names a time zone of the IANA database ("" for none).
func validZone(zone string) bool {
	if zone == "" {
		return true
	}
	if zone == "Local" {
		return false
	}
	_, err := time.LoadLocation(zone)
	return err == nil
}

func oneOf(value string, allowed ...string) bool {
	for _, a := range allowed {
		if value == a {
			return true
		}
	}
	return false
}

// validate checks the values of an update that do not depend on the server's configuration (the start site does: see
// the API).
func (up Update) validate() error {
	if up.Theme != nil && !oneOf(*up.Theme, ThemeSystem, ThemeLight, ThemeDark) {
		return fmt.Errorf(
			"%w: the color scheme is %q, %q or %q, not %q",
			ErrInvalid,
			ThemeSystem,
			ThemeLight,
			ThemeDark,
			*up.Theme,
		)
	}
	if up.Language != nil && *up.Language != "" && !languageRe.MatchString(*up.Language) {
		return fmt.Errorf("%w: the UI does not speak %q", ErrInvalid, *up.Language)
	}
	if up.StartView != nil && !oneOf(*up.StartView, StartViews...) {
		return fmt.Errorf("%w: the UI cannot start in %q", ErrInvalid, *up.StartView)
	}
	if up.DigestAt != nil && !digestAt.MatchString(*up.DigestAt) {
		return fmt.Errorf("%w: the time of the collected e-mails is %q, not a time such as 07:00", ErrInvalid,
			*up.DigestAt)
	}
	if up.DigestZone != nil && !validZone(*up.DigestZone) {
		return fmt.Errorf("%w: %q is no time zone such as Europe/Berlin", ErrInvalid, *up.DigestZone)
	}
	return nil
}

// Seen is how somebody who signs in through a gateway was last seen: their address, name, roles and groups, which the
// e-mails of the editorial server need when they are not there (see admin/notify.go).
type Seen struct {
	Email  string    `json:"email"`
	Name   string    `json:"name,omitempty"`
	Roles  []string  `json:"roles"`
	Groups []string  `json:"groups"`
	At     time.Time `json:"at"`
}

// Person is a user with their settings and, for somebody who signs in through a gateway, how they were last seen.
type Person struct {
	User     string
	Settings Settings
	Seen     *Seen
}

// stored is the file of a user: the name next to the settings, because the file name is only a hash of it.
type stored struct {
	User string `json:"user"`
	Settings
	Seen *Seen `json:"seen,omitempty"`
	// Told: what the editorial server told the user once and need not tell again, by topic (see Told).
	Told map[string][]string `json:"told,omitempty"`
	// Notices: what the editorial server has to tell the user until they have seen it (see Notice).
	Notices []Notice `json:"notices,omitempty"`
	// Collected: the e-mails that wait to go out together, in the order they came (see Collect).
	Collected []Collected `json:"collected,omitempty"`
}

// Store keeps the settings, one JSON file per user at the top of its storage (a directory, memory or a table: the
// drivers of the mounts).
type Store struct {
	rw resource.ReadWriter
	mu sync.Mutex
}

// NewStore keeps the settings in rw.
func NewStore(rw resource.ReadWriter) *Store { return &Store{rw: rw} }

// file names the file of a user. A user name can hold anything (it may come from a gateway), so the name is a hash of
// it.
func file(user string) string {
	sum := sha256.Sum256([]byte(user))
	return "/" + hex.EncodeToString(sum[:]) + ".json"
}

// Get returns the settings of a user, the defaults where they chose nothing.
func (s *Store) Get(ctx context.Context, user string) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	return st.Settings, err
}

// Person returns a user with their settings and how they were last seen.
func (s *Store) Person(ctx context.Context, user string) (Person, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	return Person{User: user, Settings: st.Settings, Seen: st.Seen}, err
}

// See records how somebody who signs in through a gateway was seen now.
func (s *Store) See(ctx context.Context, user string, seen Seen) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return err
	}
	st.Seen = &seen
	return s.write(ctx, st)
}

// Told returns what the editorial server told a user of a topic, as it recorded it with SetTold: the keys it gave
// what it told (the catalog, for instance: a version of a package), so that the user hears of each once, a restart
// in between.
func (s *Store) Told(ctx context.Context, user, topic string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	return st.Told[topic], err
}

// SetTold records what the editorial server told a user of a topic, all of it: what it no longer needs to remember
// (it is over) is left out.
func (s *Store) SetTold(ctx context.Context, user, topic string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return err
	}
	if st.Told == nil {
		st.Told = map[string][]string{}
	}
	st.Told[topic] = keys
	if len(keys) == 0 {
		delete(st.Told, topic)
	}
	return s.write(ctx, st)
}

// People returns everybody who signs in through a gateway and was seen (see See).
func (s *Store) People(ctx context.Context) ([]Person, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.rw.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Person
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		loaded, err := s.rw.Get(ctx, "/"+entry.Name)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var st stored
		if json.Unmarshal(loaded.Data, &st) != nil || st.Seen == nil || "/"+entry.Name != file(st.User) {
			continue
		}
		out = append(out, Person{User: st.User, Settings: sanitize(st.Settings), Seen: st.Seen})
	}
	return out, nil
}

// Change applies an update to the settings of a user and returns them as they are now.
func (s *Store) Change(ctx context.Context, user string, up Update) (Settings, error) {
	if err := up.validate(); err != nil {
		return Settings{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return Settings{}, err
	}
	current := &st.Settings
	for _, field := range []struct{ to, from *string }{
		{&current.Theme, up.Theme},
		{&current.Language, up.Language},
		{&current.StartSite, up.StartSite},
		{&current.StartView, up.StartView},
	} {
		if field.from != nil {
			*field.to = *field.from
		}
	}
	if up.KeepDrafts != nil {
		current.KeepDrafts = *up.KeepDrafts
	}
	if up.MailOff != nil {
		current.MailOff = *up.MailOff
	}
	if up.MailDigest != nil {
		current.MailDigest = *up.MailDigest
	}
	if up.DigestAt != nil {
		current.DigestAt = *up.DigestAt
	}
	if up.DigestZone != nil {
		current.DigestZone = *up.DigestZone
	}
	if err := s.write(ctx, st); err != nil {
		return Settings{}, err
	}
	return st.Settings, nil
}

// Workspace returns the workspace a user works in ("": the working tree; see workspace.Choices).
func (s *Store) Workspace(ctx context.Context, user string) (string, error) {
	settings, err := s.Get(ctx, user)
	return settings.Workspace, err
}

// SetWorkspace records the workspace a user works in from now on (see workspace.Choices).
func (s *Store) SetWorkspace(ctx context.Context, user, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.read(ctx, user)
	if err != nil {
		return err
	}
	st.Workspace = name
	return s.write(ctx, st)
}

// Delete forgets the settings of a user (their account was deleted); settings that are not there are no error.
func (s *Store) Delete(ctx context.Context, user string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.rw.Delete(ctx, file(user)); err != nil && !errors.Is(err, resource.ErrNotFound) {
		return err
	}
	return nil
}

// read returns the file of a user, with their settings over the defaults. A file that cannot be read as settings (or
// belongs to somebody else) counts as no choice. The caller holds mu.
func (s *Store) read(ctx context.Context, user string) (stored, error) {
	out := stored{User: user, Settings: Defaults()}
	loaded, err := s.rw.Get(ctx, file(user))
	if errors.Is(err, resource.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var st stored
	if json.Unmarshal(loaded.Data, &st) != nil || st.User != user {
		return out, nil
	}
	out.Settings, out.Seen, out.Told, out.Notices = sanitize(st.Settings), st.Seen, st.Told, st.Notices
	out.Collected = st.Collected
	return out, nil
}

// sanitize returns what a file holds over the defaults, where it is a value the UI knows (a file may be older than this
// server, or written by hand).
func sanitize(in Settings) Settings {
	out := Defaults()
	if oneOf(in.Theme, ThemeLight, ThemeDark) {
		out.Theme = in.Theme
	}
	if languageRe.MatchString(in.Language) {
		out.Language = in.Language
	}
	out.StartSite = in.StartSite
	if oneOf(in.StartView, StartViews...) {
		out.StartView = in.StartView
	}
	out.KeepDrafts = in.KeepDrafts
	out.Workspace = in.Workspace
	out.MailOff = in.MailOff
	out.MailDigest = in.MailDigest
	if digestAt.MatchString(in.DigestAt) {
		out.DigestAt = in.DigestAt
	}
	if validZone(in.DigestZone) {
		out.DigestZone = in.DigestZone
	}
	return out
}

// write writes the file of a user. The caller holds mu.
func (s *Store) write(ctx context.Context, st stored) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, file(st.User), b)
}
