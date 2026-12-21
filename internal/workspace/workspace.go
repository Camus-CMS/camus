// Package workspace keeps changes apart from the working tree, as a branch in Git does: a workspace is a part of a site
// (its paths) that a group of editors (its members) changes on its own. It stands on the live state, the active
// release: whoever works in it sees what is live, with the changes of the workspace laid over it, and what goes live
// meanwhile shows in it by itself, wherever the workspace changed nothing. Only its own files are kept (copy on write):
// the files it added or changed, and the deletions, each with the hash of the file as it was live when the workspace
// first changed it. Publishing a workspace lays its files onto the active release, as a partial publish does; a file
// that went live in another state since (a conflict) is kept, merged with that state (see Manager.Merge) or given up
// first. Its changes can also be taken into the working tree without publishing them, with who wrote them (see
// Manager.Take).
//
// A workspace can have reviewers: then what it changes goes live only once one of them approved it, and only a
// reviewer takes it into the working tree, as the four-eyes approval asks (see Workspace.Reviewed). It can have
// managers too: members who decide who works in it, take its changes into the working tree and publish it (see
// Workspace.Managed).
//
// Somebody works in a workspace after choosing it (a setting of their own, see Choices): from then on every request of
// the editorial UI reads and writes it (see Manager.Enter and Switch), and the preview shows it. Outside its paths it
// can be read, not written.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Errors of the workspaces.
var (
	ErrNotFound = errors.New("workspace not found")
	ErrExists   = errors.New("a workspace of that name exists already")
	ErrInvalid  = errors.New("invalid workspace")
	// ErrOutside refuses a write in a workspace outside its paths.
	ErrOutside = errors.New("this lies outside the paths of the workspace: it can be read here, not changed")
	// ErrNotMember refuses entering a workspace one is no member of.
	ErrNotMember = errors.New("you are no member of this workspace")
	// ErrLocked refuses a write in the working tree to a path that an exclusive workspace holds.
	ErrLocked = errors.New("a workspace holds this exclusively: it is changed there until the workspace is deleted")
)

// The roles that decide who may work in a workspace (the roles of package admin).
const (
	roleEditor    = "editor"
	rolePublisher = "publisher"
)

// Workspace is the definition of a workspace: which part of which site is changed in it, and by whom.
type Workspace struct {
	Name        string `yaml:"-" json:"name"`
	Title       string `yaml:"title" json:"title"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Site        string `yaml:"site" json:"site"`
	// Paths are the folders and files of the site that can be changed in the workspace, relative to the root of the
	// site ("/internal/management", "/_navigation.yaml"); "/" is the whole site.
	Paths []string `yaml:"paths" json:"paths"`
	// Users, Groups and Roles are its members: whoever is named, is in one of the groups or has one of the roles, works
	// in it (with the role editor).
	Users  []string `yaml:"users,omitempty" json:"users"`
	Groups []string `yaml:"groups,omitempty" json:"groups"`
	Roles  []string `yaml:"roles,omitempty" json:"roles"`
	// Managers decide who works in it, and take its changes into the working tree and publish them (see Managed).
	Managers People `yaml:"managers,omitempty" json:"managers"`
	// Reviewers approve what the workspace publishes, in place of the publishers (see Reviewed).
	Reviewers People `yaml:"reviewers,omitempty" json:"reviewers"`
	// Exclusive: while the workspace exists, its paths cannot be changed in the working tree (see Manager.Check).
	Exclusive bool      `yaml:"exclusive,omitempty" json:"exclusive"`
	CreatedBy string    `yaml:"created_by,omitempty" json:"created_by,omitempty"`
	Created   time.Time `yaml:"created,omitzero" json:"created,omitzero"`
}

// People name somebody with a task in a workspace (its managers, its reviewers): whoever is named, is in one of the
// groups or has one of the roles (and the role editor, to see the changes).
type People struct {
	Users  []string `yaml:"users,omitempty" json:"users"`
	Groups []string `yaml:"groups,omitempty" json:"groups"`
	Roles  []string `yaml:"roles,omitempty" json:"roles"`
}

// Empty says whether nobody is named.
func (p People) Empty() bool { return len(p.Users) == 0 && len(p.Groups) == 0 && len(p.Roles) == 0 }

// IsZero leaves people who name nobody out of the definition (omitempty).
func (p People) IsZero() bool { return p.Empty() }

// Include says whether who is named, in one of the groups or has one of the roles, and has the role editor.
func (p People) Include(who *authz.Principal) bool {
	return who.Has(roleEditor) && named(who, p.Users, p.Groups, p.Roles)
}

func (p People) clone() People {
	return People{Users: slices.Clone(p.Users), Groups: slices.Clone(p.Groups), Roles: slices.Clone(p.Roles)}
}

func (p People) clean() People {
	return People{Users: cleanNames(p.Users), Groups: cleanNames(p.Groups), Roles: cleanNames(p.Roles)}
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidName says whether name can name a workspace: small letters, digits and "-", at most 63, as a site's name.
func ValidName(name string) bool { return nameRe.MatchString(name) }

// nameLetters are what NameOf writes for letters a name cannot have.
var nameLetters = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// NameOf makes the name of a workspace of its title, as the UI makes a slug: in lower case, umlauts written out,
// every other sign a hyphen, at most 63; "workspace" for a title of signs alone.
func NameOf(title string) string {
	var out strings.Builder
	hyphen := false
	for _, char := range nameLetters.Replace(strings.ToLower(title)) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			out.WriteRune(char)
			hyphen = false
		case !hyphen && out.Len() > 0:
			out.WriteByte('-')
			hyphen = true
		}
	}
	name := out.String()
	if len(name) > maxName {
		name = name[:maxName]
	}
	if name = strings.TrimRight(name, "-"); name == "" {
		return "workspace"
	}
	return name
}

// maxName is how long the name of a workspace may be.
const maxName = 63

// numbered is name with the number n behind it ("blog-2"), cut so that it stays a name.
func numbered(name string, n int) string {
	suffix := fmt.Sprintf("-%d", n)
	return strings.TrimRight(name[:min(len(name), maxName-len(suffix))], "-") + suffix
}

// normalize cleans the definition and checks it against the sites there are.
func (w *Workspace) normalize(sites *site.Registry) error {
	if !ValidName(w.Name) {
		return fmt.Errorf("%w: the name %q is not small letters, digits and \"-\"", ErrInvalid, w.Name)
	}
	w.Title = strings.TrimSpace(w.Title)
	if w.Title == "" {
		w.Title = w.Name
	}
	w.Description = strings.TrimSpace(w.Description)
	contentSite := sites.Site(w.Site)
	if contentSite == nil || contentSite.IsLibrary() {
		return fmt.Errorf("%w: there is no site %q", ErrInvalid, w.Site)
	}
	var paths []string
	for _, raw := range w.Paths {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		cleaned, err := resource.Clean(raw)
		if err != nil {
			return fmt.Errorf("%w: the path %q", ErrInvalid, raw)
		}
		for _, segment := range strings.Split(cleaned, "/") {
			if strings.HasPrefix(segment, ".") {
				return fmt.Errorf("%w: the path %q", ErrInvalid, raw)
			}
		}
		paths = append(paths, cleaned)
	}
	if len(paths) == 0 {
		return fmt.Errorf("%w: a workspace needs at least one path of the site", ErrInvalid)
	}
	w.Paths = outermost(paths)
	w.Users = cleanNames(w.Users)
	w.Groups = cleanNames(w.Groups)
	w.Roles = cleanNames(w.Roles)
	w.Managers = w.Managers.clean()
	w.Reviewers = w.Reviewers.clean()
	return nil
}

// outermost sorts paths and drops those that lie in another one.
func outermost(paths []string) []string {
	sort.Strings(paths)
	var out []string
	for _, p := range paths {
		if !within(p, out) {
			out = append(out, p)
		}
	}
	return out
}

func within(p string, roots []string) bool {
	for _, root := range roots {
		if root == "/" || p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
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

// Member says whether who belongs to the workspace: named, in one of its groups or with one of its roles.
func (w *Workspace) Member(who *authz.Principal) bool { return named(who, w.Users, w.Groups, w.Roles) }

// Reviewed says whether the workspace has reviewers: then what it changes goes live only through an approval, even
// where none is required otherwise, and only one of them approves it (no publisher in their place); only one of them
// takes changes into the working tree, and none that they wrote (see package admin).
func (w *Workspace) Reviewed() bool { return !w.Reviewers.Empty() }

// Reviewer says whether who is one of the reviewers: named, in one of their groups or with one of their roles, and
// with the role editor.
func (w *Workspace) Reviewer(who *authz.Principal) bool { return w.Reviewers.Include(who) }

// Managed says whether the workspace has managers: then they decide who works in it (its members), and only they take
// its changes into the working tree; where it has no reviewers, they publish it, also without the role publisher; a
// member discards only changes they alone wrote (see package admin).
func (w *Workspace) Managed() bool { return !w.Managers.Empty() }

// Manager says whether who is one of the managers: named, in one of their groups or with one of their roles, and with
// the role editor.
func (w *Workspace) Manager(who *authz.Principal) bool { return w.Managers.Include(who) }

// named says whether who is among users, in one of groups or has one of roles.
func named(who *authz.Principal, users, groups, roles []string) bool {
	if who == nil {
		return false
	}
	if slices.Contains(users, who.User) {
		return true
	}
	for _, group := range groups {
		if slices.Contains(who.Groups, group) {
			return true
		}
	}
	for _, role := range roles {
		if slices.Contains(who.Roles, role) {
			return true
		}
	}
	return false
}

// MayEnter says whether who may work in the workspace: an editor who is a member, one of its managers or of its
// reviewers, or who publishes its site (publisher), and looks at what goes live (an administrator is both).
func (w *Workspace) MayEnter(who *authz.Principal, publisher bool) bool {
	return publisher || who.Has(roleEditor) && w.Member(who) || w.Manager(who) || w.Reviewer(who)
}

// roots returns the paths of the workspace in the virtual file system (nil while its site is missing).
func (w *Workspace) roots(sites *site.Registry) []string {
	contentSite := sites.Site(w.Site)
	if contentSite == nil {
		return nil
	}
	out := make([]string, 0, len(w.Paths))
	for _, p := range w.Paths {
		out = append(out, path.Join(contentSite.Root, p))
	}
	return out
}

// Covers says whether the workspace may change the file at resourcePath: it lies in one of its paths, or it holds the
// metadata of what does.
func (w *Workspace) Covers(sites *site.Registry, resourcePath string) bool {
	roots := w.roots(sites)
	if within(resourcePath, roots) {
		return true
	}
	if subject, _, ok := model.MetaSubject(resourcePath); ok {
		return within(subject, roots)
	}
	return false
}

// Covering returns the paths of the workspace in the virtual file system.
func (w *Workspace) Covering(sites *site.Registry) []string { return w.roots(sites) }

type enteredKey struct{}

// entered is a request inside a workspace: the workspace, and what the request reads and writes it through.
type entered struct {
	workspace *Workspace
	view      *View
	guarded   resource.ReadWriter
	raw       resource.ReadWriter
}

// From returns the workspace a request works in (see Manager.Enter); nil: the working tree.
func From(ctx context.Context) *Workspace {
	if e, ok := ctx.Value(enteredKey{}).(*entered); ok {
		return e.workspace
	}
	return nil
}

// NameFrom returns the name of the workspace a request works in; "": the working tree.
func NameFrom(ctx context.Context) string {
	if w := From(ctx); w != nil {
		return w.Name
	}
	return ""
}

// ViewFrom returns the view of the workspace a request works in; nil: the working tree.
func ViewFrom(ctx context.Context) *View {
	if e, ok := ctx.Value(enteredKey{}).(*entered); ok {
		return e.view
	}
	return nil
}
