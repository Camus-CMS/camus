package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/internal/workspace"
)

// A site with people of its own (see site.Site.Managers) is out of sight of everybody else: Guarded and Raw leave it
// out of every request of theirs (see site.Registry.Hides), siteOf does not know it, and what concerns the working tree
// as a whole (the overview of the changes, publishing, the approvals, the tasks, the hints, the search) leaves it out
// here. Its managers publish it, and only they and the administrators (see site.Site.Publishes): what a publisher may
// do is asked per site (see publishes).

// errUnknownSite answers for a site whoever asks may not see, as for one that is not there.
var errUnknownSite = fmt.Errorf("%w: unknown site", resource.ErrNotFound)

// errConcealed refuses what works on all of the working tree, or on a folder that holds a site whoever asks may not
// see: it would not see all of it.
var errConcealed = errors.New(
	"this takes in sites you do not work in; only somebody who works in all of them may do it",
)

// errHoldsUnseen refuses what works on all of a folder that holds a hidden part of a site whoever asks does not see
// (see site.Site.Sees): it would not see all of it.
var errHoldsUnseen = errors.New(
	"this holds parts you do not see; only somebody who sees all of it may do it",
)

// errWithheld refuses what makes all of the working tree live by somebody who does not publish all of it.
var errWithheld = errors.New(
	"this takes in sites you do not publish; only somebody who publishes all of them may do it",
)

// errNothingVisible refuses a publish of everything by somebody who sees nothing of it.
var errNothingVisible = errors.New("there is nothing you may publish")

// errUnknownRequest answers for a request that holds something whoever asks may not see, as for one that is not there.
var errUnknownRequest = fmt.Errorf("%w: unknown request", resource.ErrNotFound)

// errUnseenChanges refuses a decision about a request by somebody who does not see all of it (see seesAllOf).
var errUnseenChanges = errors.New(
	"this request holds changes you do not see; somebody who sees all of it decides about it",
)

// requestPaths are the paths of a request: all of the working tree where it names none.
func requestPaths(request publish.ApprovalRequest) []string {
	if len(request.Paths) == 0 {
		return []string{"/"}
	}
	return request.Paths
}

// seesRequest says whether who sees a request: none of its paths holds a site out of their sight (see
// site.Registry.ConcealsSites), and some of them lie outside the hidden parts they do not see. What of it they do not
// see, describeRequest leaves out; only who sees all of it decides about it (see seesAllOf).
func (a *API) seesRequest(who *authz.Principal, request publish.ApprovalRequest) bool {
	reg, seen := a.sites(), false
	for _, p := range requestPaths(request) {
		if reg.ConcealsSites(who, p) {
			return false
		}
		seen = seen || !reg.Unseen(who, p)
	}
	return seen
}

// seesAllOf says whether who sees all a request holds: its paths hold nothing out of their sight (see conceals).
func (a *API) seesAllOf(who *authz.Principal, request publish.ApprovalRequest) bool {
	return !slices.ContainsFunc(requestPaths(request), func(p string) bool { return a.conceals(who, p) })
}

// visibleTask returns the task of that id where who sees what it is about (task.ErrNotFound otherwise).
func (a *API) visibleTask(ctx context.Context, who *authz.Principal, id string) (*task.Task, error) {
	found, err := a.Tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if found.Subject != "" && !a.admits(who, found.Subject) {
		return nil, task.ErrNotFound
	}
	return found, nil
}

// admits says whether who sees the site of a path (one outside every site: always).
func (a *API) admits(who *authz.Principal, resourcePath string) bool {
	return !a.sites().Hides(who, resourcePath)
}

// admitsSite says whether who sees the site named so (the library and an unknown name: yes; see siteOf for those).
func (a *API) admitsSite(who *authz.Principal, name string) bool {
	found := a.sites().Site(name)
	return found == nil || found.Admits(who)
}

// admittedSites are the sites who sees.
func (a *API) admittedSites(who *authz.Principal) []*site.Site {
	var out []*site.Site
	for _, contentSite := range a.sites().Sites() {
		if contentSite.Admits(who) {
			out = append(out, contentSite)
		}
	}
	return out
}

// conceals says whether a path holds anything who may not see (see site.Registry.Conceals).
func (a *API) conceals(who *authz.Principal, resourcePath string) bool {
	return a.sites().Conceals(who, resourcePath)
}

// reach is what of the working tree an operation of somebody may take in: has says whether a path holds anything of
// theirs, conceals whether it holds something that is not.
type reach struct {
	has      func(p string) bool
	conceals func(p string) bool
}

// reachOf is the reach of who: what they see, and publishing, what they publish of it (see site.Registry.Publishes).
func (a *API) reachOf(who *authz.Principal, publishing bool) reach {
	reg := a.sites()
	if !publishing {
		return reach{
			has:      func(p string) bool { return !reg.Hides(who, p) },
			conceals: func(p string) bool { return reg.Conceals(who, p) },
		}
	}
	return reach{
		has:      func(p string) bool { return !reg.Hides(who, p) && reg.Publishable(who, p) },
		conceals: func(p string) bool { return reg.Conceals(who, p) || reg.Withholds(who, p) },
	}
}

// publishing says whether a publish of who in the request ctx takes in only what they publish (see reachOf): not where
// they publish the workspace they work in as one of its managers, who publish it without the role publisher.
func (a *API) publishing(ctx context.Context, who *authz.Principal) bool {
	space := workspace.From(ctx)
	return space == nil || space.Reviewed() || !space.Manager(who)
}

// narrow keeps a publish or a request of who to what is theirs (see reachOf). The sites and paths it names must be
// theirs; a publish of everything, of a site, or of a folder that holds something else (a folder with people of its
// own they do not publish, say), covers their parts of it (see ownParts), and the rest stays as it is live.
func (a *API) narrow(ctx context.Context, who *authz.Principal, options *publish.Options, publishing bool) error {
	reg, own := a.sites(), a.reachOf(who, publishing)
	if !own.conceals("/") {
		return nil
	}
	whole := len(options.Sites) == 0 && len(options.Paths) == 0
	var sites, narrowed []string
	for _, name := range options.Sites {
		switch found := reg.Site(name); {
		case !a.admitsSite(who, name):
			return fmt.Errorf("%w %s", errUnknownSite, name)
		case publishing && found != nil && !found.Publishes(who):
			return errNeedsPublisher
		case found != nil && own.conceals(found.Root):
			parts, err := a.siteParts(ctx, own, found)
			if err != nil {
				return err
			}
			narrowed = append(narrowed, parts...)
		default:
			sites = append(sites, name)
		}
	}
	paths := options.Paths
	if whole {
		paths = []string{"/"}
	}
	for _, wanted := range paths {
		switch {
		case reg.Hides(who, wanted):
			return fmt.Errorf("%w: %s", resource.ErrNotFound, wanted)
		case !own.has(wanted):
			return errNeedsPublisher
		case own.conceals(wanted):
			parts, err := a.ownParts(ctx, own, wanted)
			if err != nil {
				return err
			}
			narrowed = append(narrowed, parts...)
		default:
			narrowed = append(narrowed, wanted)
		}
	}
	if len(sites) == 0 && len(narrowed) == 0 {
		return errNothingVisible // no sites and no paths would be everything
	}
	options.Sites, options.Paths = sites, narrowed
	return nil
}

// siteParts are the parts of a site that holds something not in the reach own (see ownParts), with its definition where
// that is theirs, and the files deleted from it that no folder of the working tree holds any more: what publishing the
// site would publish of theirs.
func (a *API) siteParts(ctx context.Context, own reach, contentSite *site.Site) ([]string, error) {
	parts, err := a.ownParts(ctx, own, contentSite.Root)
	if err != nil {
		return nil, err
	}
	if definition := site.DefinitionPath(contentSite.Name); own.has(definition) && !own.conceals(definition) {
		parts = append(parts, definition)
	}
	diff, err := a.Publisher.Diff(ctx, a.Guarded, "", 1<<20)
	if err != nil {
		return nil, err
	}
	for _, change := range diff.Changes {
		covered := slices.ContainsFunc(parts, func(part string) bool {
			return change.Path == part || strings.HasPrefix(change.Path, part+"/")
		})
		if change.Kind == "deleted" && strings.HasPrefix(change.Path, contentSite.Root+"/") && !covered &&
			own.has(change.Path) && !own.conceals(change.Path) {
			parts = append(parts, change.Path)
		}
	}
	return parts, nil
}

// ownParts are the parts of a folder that holds something not in the reach own: what it holds of theirs, and in place
// of a folder that holds such a thing again, its parts.
func (a *API) ownParts(ctx context.Context, own reach, dir string) ([]string, error) {
	cleaned, err := resource.Clean(dir)
	if err != nil {
		return nil, err
	}
	entries, err := a.Guarded.List(ctx, cleaned) // leaves out what who may not see
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		child := path.Join(cleaned, entry.Name)
		switch {
		case !own.has(child):
		case own.conceals(child) && entry.IsDir:
			parts, err := a.ownParts(ctx, own, child)
			if err != nil {
				return nil, err
			}
			out = append(out, parts...)
		case !own.conceals(child):
			out = append(out, child)
		}
	}
	return out, nil
}

// publishedSite is siteOf for what only who publishes the site may do (see site.Site.Publishes): 403 for anybody else.
func (a *API) publishedSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) *site.Site {
	contentSite := a.siteOf(w, r)
	if contentSite != nil && !contentSite.Publishes(who) {
		a.fail(w, r, errNeedsPublisher)
		return nil
	}
	return contentSite
}

// publishesNamed says whether who publishes the site named so (an unknown name: a publisher).
func (a *API) publishesNamed(who *authz.Principal, name string) bool {
	if found := a.sites().Site(name); found != nil {
		return found.Publishes(who)
	}
	return who.Has(RolePublisher)
}

// publishesWorkspace says whether who decides over the workspace space as a publisher: they publish its site (one that
// is gone: a publisher).
func (a *API) publishesWorkspace(space *workspace.Workspace, who *authz.Principal) bool {
	return a.publishesNamed(who, space.Site)
}

// splitWhole turns a request of who for everything, where some site has people of its own, into what changed: the sites
// with changes, and the folders outside every site where something else changed. So the managers of a site decide over
// a request that changes only their site (see publishesRequest), not only who publishes every site.
func (a *API) splitWhole(ctx context.Context, who *authz.Principal, options *publish.Options) error {
	restricted := slices.ContainsFunc(a.sites().Sites(), (*site.Site).Restricted)
	if len(options.Sites) > 0 || len(options.Paths) > 0 || !restricted {
		return nil
	}
	diff, err := a.Publisher.Diff(a.unseeing(site.WithAllSites(ctx), who), a.Guarded, "", 1) // the groups count all
	if err != nil {
		return err
	}
	a.narrowDiff(who, diff)
	var sites, paths []string
	rest := false
	for _, group := range diff.Groups {
		if name, ok := strings.CutPrefix(group.Scope, "site:"); ok {
			sites = append(sites, name)
		} else {
			rest = true
		}
	}
	if rest {
		entries, err := a.Guarded.List(ctx, "/")
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if p := "/" + entry.Name; p != site.SitesDir && p != site.StoreDir {
				paths = append(paths, p)
			}
		}
	}
	if len(sites) > 0 || len(paths) > 0 { // nothing changed: the request of everything says so
		options.Sites, options.Paths = sites, paths
	}
	return nil
}

// publishesRequest says whether who publishes all a request holds (all of the working tree where it names no paths).
func (a *API) publishesRequest(who *authz.Principal, request publish.ApprovalRequest) bool {
	for _, p := range requestPaths(request) {
		if a.sites().Withholds(who, p) {
			return false
		}
	}
	return true
}

// refuseWithheld answers 403 where a path holds something who does not publish (see site.Registry.Withholds), and says
// so.
func (a *API) refuseWithheld(w http.ResponseWriter, who *authz.Principal, resourcePath string) bool {
	if !a.sites().Withholds(who, resourcePath) {
		return false
	}
	writeErr(w, http.StatusForbidden, errWithheld)
	return true
}

// unseeing is ctx for a comparison of who: it leaves out the changes in the hidden parts of their sites they do not
// see, and counts them (see publish.Unseeing); what lies in sites they may not see, narrowDiff leaves out.
func (a *API) unseeing(ctx context.Context, who *authz.Principal) context.Context {
	reg := a.sites()
	return publish.Unseeing(ctx, func(p string) bool { return reg.Unseen(who, p) })
}

// narrowDiff leaves out of a comparison what who may not see: the groups and the changes of their sites (and their
// definitions), and the pages whose access changed there or in a hidden part they do not see. The totals are those of
// the groups left. The changes in hidden parts, a comparison in the context of unseeing left out already.
func (a *API) narrowDiff(who *authz.Principal, diff *publish.Diff) {
	if diff == nil {
		return
	}
	reg := a.sites()
	diff.Access = slices.DeleteFunc(diff.Access, func(c publish.AccessChange) bool {
		found := reg.Site(c.Site)
		return found != nil && (!found.SeesAddress(who, c.Path) || c.From != "" && !found.SeesAddress(who, c.From))
	})
	if len(reg.Hidden(who)) == 0 {
		return
	}
	hiddenScope := func(scope string) bool {
		name, ok := strings.CutPrefix(scope, "site:")
		return ok && !a.admitsSite(who, name)
	}
	diff.Groups = slices.DeleteFunc(diff.Groups, func(g publish.Group) bool { return hiddenScope(g.Scope) })
	diff.Changes = slices.DeleteFunc(diff.Changes, func(c publish.Change) bool {
		return hiddenScope(c.Scope) || !a.admits(who, c.Path)
	})
	diff.Access = slices.DeleteFunc(diff.Access, func(c publish.AccessChange) bool {
		return !a.admitsSite(who, c.Site)
	})
	total := publish.Counts{}
	for _, group := range diff.Groups {
		total.Added += group.Added
		total.Modified += group.Modified
		total.Deleted += group.Deleted
		total.Waiting += group.Waiting
		total.Scheduled += group.Scheduled
	}
	diff.Total = total
}

// errDefinitionConcealed refuses the definition of a site to somebody who does not see all of it: it names its hidden
// parts.
var errDefinitionConcealed = errors.New(
	"the definition of this site names parts of it you do not see; only somebody who sees all of it reads it",
)

// refuseDefinition answers 403 where a path is the definition of a site who does not see all of (see conceals), and
// says so.
func (a *API) refuseDefinition(w http.ResponseWriter, who *authz.Principal, resourcePath string) bool {
	cleaned, err := resource.Clean(resourcePath)
	if err != nil || site.NameOf(cleaned) == "" || a.sites().Hides(who, cleaned) || !a.conceals(who, cleaned) {
		return false // the definition of a site they may not see is not there for them (see site.Registry.Hides)
	}
	writeErr(w, http.StatusForbidden, errDefinitionConcealed)
	return true
}

// seenLinkReport is a report of the link check as who sees it: without the pages they do not see (see
// site.Registry.Hides), which it counts.
func (a *API) seenLinkReport(who *authz.Principal, report *linkcheck.Report) (*linkcheck.Report, int) {
	if report == nil {
		return nil, 0
	}
	reg, out := a.sites(), *report
	unseen := func(p string) bool { return reg.Hides(who, p) }
	out.Broken = slices.DeleteFunc(slices.Clone(report.Broken), func(b linkcheck.Broken) bool { return unseen(b.From) })
	out.Invalid = slices.DeleteFunc(slices.Clone(report.Invalid), func(i linkcheck.Invalid) bool {
		return unseen(i.Path)
	})
	out.Translations = slices.DeleteFunc(slices.Clone(report.Translations), func(p translation.Problem) bool {
		return unseen(p.Path)
	})
	left := len(report.Broken) + len(report.Invalid) + len(report.Translations) -
		len(out.Broken) - len(out.Invalid) - len(out.Translations)
	return &out, left
}

// orEmpty is a list for JSON: [] instead of null.
func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// refuseConcealed answers 403 where a path holds something out of sight of who (see conceals), and says so.
func (a *API) refuseConcealed(w http.ResponseWriter, who *authz.Principal, resourcePath string) bool {
	switch {
	case !a.conceals(who, resourcePath):
		return false
	case a.sites().ConcealsSites(who, resourcePath):
		writeErr(w, http.StatusForbidden, errConcealed)
	default:
		writeErr(w, http.StatusForbidden, errHoldsUnseen)
	}
	return true
}
