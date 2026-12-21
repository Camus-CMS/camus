package site

import (
	"context"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
)

// What a site with people of its own (see Site.Managers) keeps out of sight of everybody else on the editorial server:
// its folder and its definition in the site store; and what a hidden part of a site (see PartPeople.Hidden) keeps out
// of sight of everybody but its people. The editorial server reads and writes through a driver that asks Hides for
// every path of a request (see workspace.Switch): for whoever may not see the site or the part, it is not there.

type allSitesKey struct{}

// WithAllSites marks a context whose reads see every site, whoever makes the request: for what works on the working
// tree as a whole (publishing, the overview of the changes), which reads every site and narrows its result itself.
func WithAllSites(ctx context.Context) context.Context {
	return context.WithValue(ctx, allSitesKey{}, true)
}

// AllSites says whether a context sees every site (see WithAllSites).
func AllSites(ctx context.Context) bool {
	all, _ := ctx.Value(allSitesKey{}).(bool)
	return all
}

// Hides says whether a path is out of sight for who: it lies in a site they may not see (see Site.Admits), or it is the
// definition of such a site, or it lies in a hidden part of a site they do not see (see Unseen). Nobody (who is nil:
// the server itself) sees everything.
func (r *Registry) Hides(who *authz.Principal, resourcePath string) bool {
	return r.hidesSite(who, resourcePath) || r.Unseen(who, resourcePath)
}

// hidesSite says whether a path lies in a site who may not see, or is the definition of such a site.
func (r *Registry) hidesSite(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return false
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false // the store refuses the path itself
	}
	if name := NameOf(cleaned); name != "" {
		if defined := r.Site(name); defined != nil {
			return !defined.Admits(who)
		}
	}
	found := r.ForResource(cleaned)
	return found != nil && !found.IsLibrary() && !found.Admits(who)
}

// Unseen says whether a path lies in a hidden part of a site who sees, but not the part (see Site.Sees): it is not
// there for them, and its name is not free for them either.
func (r *Registry) Unseen(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return false
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	found := r.ForResource(cleaned)
	return found != nil && !found.IsLibrary() && found.Admits(who) && !found.Sees(who, cleaned)
}

// Hidden are the sites who may not see (nobody: none).
func (r *Registry) Hidden(who *authz.Principal) []*Site {
	if who == nil {
		return nil
	}
	var out []*Site
	for _, s := range r.sites {
		if !s.Admits(who) {
			out = append(out, s)
		}
	}
	return out
}

// Conceals says whether a path holds something out of sight for who: it is hidden itself (see Hides), or it is a
// folder that holds a site, or a definition, they may not see (see ConcealsSites), or a hidden part of a site they do
// not see, or the definition of such a site, which names it. What works on all of such a folder would not see all of
// it.
func (r *Registry) Conceals(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return false
	}
	if r.ConcealsSites(who, resourcePath) || r.Unseen(who, resourcePath) {
		return true
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	for _, partly := range r.sites {
		if !partly.Admits(who) || !partly.HasHidden() {
			continue
		}
		rel, ok := partly.rel(cleaned)
		switch {
		case ok && partly.concealsWithin(who, rel):
			return true
		case !ok && (cleaned == "/" || strings.HasPrefix(partly.Root, cleaned+"/") || cleaned == StoreDir ||
			NameOf(cleaned) == partly.Name) && partly.concealsWithin(who, "/"):
			return true
		}
	}
	return false
}

// ConcealsSites says whether a path holds a site, or a definition, who may not see, or lies in one: what concerns
// their sites as a whole, not the parts of them they do not see.
func (r *Registry) ConcealsSites(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return false
	}
	if r.hidesSite(who, resourcePath) {
		return true
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	for _, hidden := range r.Hidden(who) {
		if r.holds(cleaned, hidden) {
			return true
		}
	}
	return false
}

// PublishesPath says whether who publishes a path: in a site as Site.PublishesAt says, its definition as Site.Publishes
// says; outside every site (the library, the themes, the extensions) a publisher, unless an API token limited to some
// sites makes the request (see Bars). Nobody (who is nil: the server itself) publishes everything.
func (r *Registry) PublishesPath(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return true
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	if name := NameOf(cleaned); name != "" {
		if defined := r.Site(name); defined != nil {
			return defined.Publishes(who)
		}
	}
	if found := r.ForResource(cleaned); found != nil && !found.IsLibrary() {
		return found.PublishesAt(who, cleaned)
	}
	return who.Has(rolePublisher) && !who.Limited()
}

// PublishesAny says whether who publishes anything: a publisher, a manager of a site with people of its own, or of a
// part with people of its own; with an API token limited to some sites, in one of them.
func (r *Registry) PublishesAny(who *authz.Principal) bool {
	if who.Has(rolePublisher) && !who.Limited() {
		return true
	}
	for _, s := range r.sites {
		if s.PublishesSome(who) {
			return true
		}
	}
	return false
}

// Bars says why a path who sees is not theirs to write, nil where it is:
//   - authz.ErrOutsideSites: an API token limited to some sites (see authz.Principal.Sites) writes only in those sites
//     and their definitions, not in the library, the themes, the extensions, or a definition of a new site. The other
//     sites it does not see (see Hides).
//   - authz.ErrPartPeople: the path lies in a site who sees, where the people of the site and of its parts keep
//     them from changing it (see Site.Changes).
//
// Nobody (who is nil: the server itself) is barred from anything.
func (r *Registry) Bars(who *authz.Principal, resourcePath string) error {
	if who == nil {
		return nil
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return nil // the store refuses the path itself
	}
	if name := NameOf(cleaned); name != "" {
		if who.Limited() && r.Site(name) == nil {
			return authz.ErrOutsideSites
		}
		return nil
	}
	found := r.ForResource(cleaned)
	switch {
	case found == nil || found.IsLibrary():
		if who.Limited() {
			return authz.ErrOutsideSites
		}
	case found.Admits(who) && !found.Changes(who, cleaned):
		return authz.ErrPartPeople
	}
	return nil
}

// Withholds says whether a path holds something who does not publish (see PublishesPath): it is such a thing
// itself, or a folder that holds a site, a definition, or a part with people of its own, they do not publish. What
// publishes all of such a folder would publish more than is theirs.
func (r *Registry) Withholds(who *authz.Principal, resourcePath string) bool {
	if who == nil {
		return false
	}
	if !r.PublishesPath(who, resourcePath) {
		return true
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	for _, s := range r.sites {
		if !s.Publishes(who) && r.holds(cleaned, s) || s.withholds(who, cleaned) {
			return true
		}
	}
	return false
}

// Publishable says whether a path holds anything who publishes: it is theirs (see PublishesPath), or a folder that
// holds a site, a definition, or a part with people of its own, they publish.
func (r *Registry) Publishable(who *authz.Principal, resourcePath string) bool {
	if r.PublishesPath(who, resourcePath) {
		return true
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return false
	}
	for _, s := range r.sites {
		if s.Publishes(who) && r.holds(cleaned, s) || s.publishesWithin(who, cleaned) {
			return true
		}
	}
	return false
}

// holds says whether the folder dir holds the root of a site or its definition.
func (r *Registry) holds(dir string, s *Site) bool {
	for _, p := range []string{s.Root, DefinitionPath(s.Name)} {
		if dir == "/" || strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}
