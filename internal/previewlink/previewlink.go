// Package previewlink keeps the preview links of the editorial server: an address that shows pages of a site as the
// working tree or a workspace holds them, before they are published, to whoever has the address, without signing in,
// until a time. An editor makes one for pages or folders (see admin/previewlinks_api.go); the editorial server serves
// it under /_camus/preview-link/<token>/… (see server/previewlinks.go).
//
// A link shows its pages whatever the settings of access say (whoever made it chose to show them), with their
// translations and the files they use. Of the rest of the site the lists, the search and the sitemap of its pages name
// only what visitors who have not signed in may see and what is live, so that what is not published yet (a page under
// embargo, say) stays out of sight; the files of the site that visitors may see are there, the pages are not.
//
// The token is the address: 32 random bytes. The store keeps a link under a name derived from it (see IDOf), so that
// the server finds it without looking through all of them, and keeps the token itself, so that whoever made it can
// copy the address again: it opens nothing the store does not hold already.
//
// The links live in a store of their own (configured like a mount, but not mounted into the virtual file system), one
// JSON file each: they are never published and no release holds them. What a link shows are resource paths; the API
// keeps them up to date when a page, a folder or a site moves (see Move).
package previewlink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/resource"
)

// Prefix is where the editorial server serves the links: Prefix + token + the path of a page.
const Prefix = "/_camus/preview-link/"

// Limits of what a link holds.
const (
	MaxPaths = 50  // pages and folders together
	MaxNote  = 200 // characters
)

// Errors of the store.
var (
	ErrNotFound = errors.New("preview link not found")
	ErrInvalid  = errors.New("invalid preview link")
)

var (
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`) // 32 bytes, base64url without padding
	idPattern    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// Link is a preview link.
type Link struct {
	ID    string `json:"id"` // derived from the token (see IDOf)
	Token string `json:"token"`
	Site  string `json:"site"`
	// Pages are the resource paths of the pages it shows ("/sites/demo/tour/stage.yaml"), each with its translations.
	Pages []string `json:"pages,omitempty"`
	// Folders are the resource paths of the folders it shows ("/sites/demo/tour"), each with all that lies in it.
	Folders []string `json:"folders,omitempty"`
	// Workspace: the workspace it shows ("": the working tree).
	Workspace string `json:"workspace,omitempty"`
	Note      string `json:"note,omitempty"` // for whom, say
	CreatedBy string `json:"created_by"`
	// Roles and Groups are those whoever made it had then: they count where the server cannot tell those they have now
	// (a sign-in through a gateway, see admin.API.PersonOf).
	Roles   []string  `json:"roles,omitempty"`
	Groups  []string  `json:"groups,omitempty"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	// LastUsed is when it was opened last, to the minutes (see Store.Touch); zero while nobody has opened it.
	LastUsed time.Time `json:"last_used,omitzero"`
}

// Expired says whether the link no longer opens anything at now.
func (l *Link) Expired(now time.Time) bool { return !now.Before(l.Expires) }

// Base is the prefix of the addresses of the link: Base + the public path of a page ("/" for the home page).
func (l *Link) Base() string { return Prefix + l.Token }

// Paths are the pages and folders of the link.
func (l *Link) Paths() []string { return append(slices.Clone(l.Pages), l.Folders...) }

// Within says whether a resource path lies in what the link shows: it is one of its pages, or lies in one of its
// folders.
func (l *Link) Within(resourcePath string) bool {
	if slices.Contains(l.Pages, resourcePath) {
		return true
	}
	for _, folder := range l.Folders {
		if strings.HasPrefix(resourcePath, folder+"/") {
			return true
		}
	}
	return false
}

// NewToken makes the token of a new link.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// IDOf is the ID of the link of a token: half of its SHA-256, which names it in the store and in the API. It tells
// nobody the token.
func IDOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:16])
}

// ValidToken says whether text has the form of a token.
func ValidToken(text string) bool { return tokenPattern.MatchString(text) }

// Store keeps the links, one JSON file each at the top of its storage (a directory, memory, a table or a bucket: the
// drivers of the mounts).
type Store struct {
	rw resource.ReadWriter
	mu sync.Mutex
	// Now returns the time of day (default time.Now); tests fix it.
	Now func() time.Time
}

// NewStore keeps the links in rw.
func NewStore(rw resource.ReadWriter) *Store { return &Store{rw: rw} }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func file(id string) string { return "/" + id + ".json" }

// Create makes a link of what link names (Site, Pages, Folders, Workspace, Note, CreatedBy, Expires), with a new token.
func (s *Store) Create(ctx context.Context, link Link) (*Link, error) {
	link.Note = strings.TrimSpace(link.Note)
	link.Pages, link.Folders = cleanPaths(link.Pages), cleanPaths(link.Folders)
	now := s.now().UTC().Truncate(time.Second)
	switch {
	case link.Site == "" || link.CreatedBy == "":
		return nil, fmt.Errorf("%w: a link needs a site and somebody who made it", ErrInvalid)
	case len(link.Pages)+len(link.Folders) == 0:
		return nil, fmt.Errorf("%w: a link shows at least one page or folder", ErrInvalid)
	case len(link.Pages)+len(link.Folders) > MaxPaths:
		return nil, fmt.Errorf("%w: a link shows at most %d pages and folders", ErrInvalid, MaxPaths)
	case utf8.RuneCountInString(link.Note) > MaxNote:
		return nil, fmt.Errorf("%w: the note has at most %d characters", ErrInvalid, MaxNote)
	case !link.Expires.After(now):
		return nil, fmt.Errorf("%w: a link lasts into the future", ErrInvalid)
	}
	for _, p := range link.Paths() {
		if cleaned, err := resource.Clean(p); err != nil || cleaned != p || p == "/" {
			return nil, fmt.Errorf("%w: %q is no path of a page or a folder", ErrInvalid, p)
		}
	}
	token, err := NewToken()
	if err != nil {
		return nil, err
	}
	link.Token, link.ID, link.Created, link.LastUsed = token, IDOf(token), now, time.Time{}
	link.Expires = link.Expires.UTC().Truncate(time.Second)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(ctx, &link); err != nil {
		return nil, err
	}
	return &link, nil
}

// cleanPaths are the paths without duplicates, in their order.
func cleanPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Open returns the link of a token while it lasts; ErrNotFound for a token that opens none (any longer).
func (s *Store) Open(ctx context.Context, token string) (*Link, error) {
	if !ValidToken(token) {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	link, err := s.read(ctx, IDOf(token))
	if err != nil {
		return nil, err
	}
	if link.Token != token || link.Expired(s.now()) {
		return nil, ErrNotFound
	}
	return link, nil
}

// Get returns the link of an ID, also when it has expired.
func (s *Store) Get(ctx context.Context, id string) (*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(ctx, id)
}

// List returns the links that have not expired, the newest first.
func (s *Store) List(ctx context.Context) ([]*Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Link
	now := s.now()
	err := s.each(ctx, func(l *Link) error {
		if !l.Expired(now) {
			out = append(out, l)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, err
}

// Delete removes a link: its address opens nothing from then on.
func (s *Store) Delete(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.rw.Delete(ctx, file(id))
	if errors.Is(err, resource.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// touchEvery is how often the store notes that a link was opened: not at every request (each image of a page is one),
// only when the last note is older.
const touchEvery = 10 * time.Minute

// Touch notes that a link was opened now, unless it was noted a short while ago (see touchEvery). first says that
// nobody had opened it before.
func (s *Store) Touch(ctx context.Context, link *Link) (first bool, err error) {
	now := s.now().UTC().Truncate(time.Minute)
	if now.Sub(link.LastUsed) < touchEvery {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.read(ctx, link.ID)
	if err != nil {
		return false, err
	}
	if now.Sub(current.LastUsed) < touchEvery {
		return false, nil
	}
	first = current.LastUsed.IsZero()
	current.LastUsed = now
	return first, s.write(ctx, current)
}

// Prune removes the links that have expired, and says how many.
func (s *Store) Prune(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var expired []string
	err := s.each(ctx, func(l *Link) error {
		if l.Expired(now) {
			expired = append(expired, l.ID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, id := range expired {
		if err := s.rw.Delete(ctx, file(id)); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return 0, err
		}
	}
	return len(expired), nil
}

// Move lets the links that show from, or something in it, show the same at to (a page, a folder or a site moved
// there); and those of the site fromSite that of toSite, where a site was renamed (both "" for a move within a site).
// It says how many links it changed.
func (s *Store) Move(ctx context.Context, fromSite, toSite, from, to string) (int, error) {
	if (from == "" || from == to) && fromSite == toSite {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := 0
	err := s.each(ctx, func(link *Link) error {
		changed := false
		if fromSite != "" && fromSite != toSite && link.Site == fromSite {
			link.Site, changed = toSite, true
		}
		for _, paths := range []*[]string{&link.Pages, &link.Folders} {
			for i, p := range *paths {
				if target, ok := movedTo(p, from, to); ok {
					(*paths)[i], changed = target, true
				}
			}
		}
		if !changed {
			return nil
		}
		moved++
		return s.write(ctx, link)
	})
	return moved, err
}

// movedTo is where a path is after from moved to to (ok: it moved with it).
func movedTo(resourcePath, from, to string) (string, bool) {
	from, to = strings.TrimSuffix(from, "/"), strings.TrimSuffix(to, "/")
	switch {
	case resourcePath == from:
		return to, true
	case strings.HasPrefix(resourcePath, from+"/"):
		return path.Join(to, strings.TrimPrefix(resourcePath, from+"/")), true
	}
	return "", false
}

// each calls fn with every link in the store; what is not a link is left out. The caller holds mu.
func (s *Store) each(ctx context.Context, fn func(*Link) error) error {
	entries, err := s.rw.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name, ".json")
		if entry.IsDir || !ok || !idPattern.MatchString(id) {
			continue
		}
		link, err := s.read(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := fn(link); err != nil {
			return err
		}
	}
	return nil
}

// read reads the link of an ID. The caller holds mu.
func (s *Store) read(ctx context.Context, id string) (*Link, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	loaded, err := s.rw.Get(ctx, file(id))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var l Link
	if json.Unmarshal(loaded.Data, &l) != nil || l.ID != id || IDOf(l.Token) != id {
		return nil, ErrNotFound
	}
	return &l, nil
}

// write stores a link as it is. The caller holds mu.
func (s *Store) write(ctx context.Context, l *Link) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, file(l.ID), b)
}
