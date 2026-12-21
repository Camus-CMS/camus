package admin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/workspace"
)

// The people of a part of a site (see site.Site.Parts): a folder, a page or a file with managers and editors of its
// own, in the definition of the site; a hidden part with readers besides (see site.PartPeople.Hidden). Those who run
// the site (the administrators, and the managers of a site with people of its own) name its managers; they and the
// managers of a part, and of the folders around it, name its editors and its readers and hide it. A part whose people
// are all emptied has no people of its own any more. A part that moves takes its people along (see partsMoving); one
// that is deleted keeps them, so that only they put something there again, and what comes back from the trash is
// theirs as before. A hidden part who does not see is not there for them (see site.Site.Sees).
//
//	GET /_camus/api/sites/{site}/part-people?path=/careers   {"path", "managers", "editors", "readers", "hidden",
//	                                                          "version", "may_change_managers", "may_change_editors"}
//	PUT /_camus/api/sites/{site}/part-people                 {"path", "managers", "editors", "readers", "hidden",
//	                                                          "version"}: null (or left out) keeps them
//	POST /_camus/api/sites/{site}/unseen                     {"refs": ["ref:/board/minutes", "/board", …]}:
//	                                                          {"unseen": those that lead into a hidden part who asks
//	                                                          does not see}, so that the editor names them so instead
//	                                                          of as broken
func (a *API) registerPartPeople(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/part-people", a.need(RoleEditor, a.getPartPeople))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/part-people", a.needTree(RoleEditor, a.putPartPeople))
	mux.HandleFunc("POST /_camus/api/sites/{site}/unseen", a.need(RoleEditor, a.unseenRefs))
}

// maxUnseenRefs bounds the references one question names.
const maxUnseenRefs = 500

// unseenRefs answers which of the references of a page (ref:/…, or an address of the site) lead into a hidden part of
// the site who asks does not see (see site.Site.SeesAddress): the link check finds them, they do not.
func (a *API) unseenRefs(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Refs []string `json:"refs"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if len(in.Refs) > maxUnseenRefs {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at most %d references", maxUnseenRefs))
		return
	}
	out := []string{}
	for _, ref := range in.Refs {
		address := strings.TrimPrefix(ref, "ref:")
		address, _, _ = strings.Cut(address, "#")
		address, _, _ = strings.Cut(address, "?")
		if strings.HasPrefix(address, "/") && !contentSite.SeesAddress(who, address) {
			out = append(out, ref)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"unseen": out})
}

// errNotPartManager: a change of the people of a part by somebody who may not make it (see mayChangePartPeople).
var errNotPartManager = errors.New(
	"only a manager of it or of a folder around it changes its editors, and only an administrator or a " +
		"manager of the site its managers",
)

// mayChangePartPeople says whether who names the editors of a part of a site (those who run the site, and the
// managers of the part and of the folders around it), and whether its managers as well (those who run the site: an
// administrator, or a manager of a site with people of its own).
func mayChangePartPeople(contentSite *site.Site, who *authz.Principal, part string) (editors, managers bool) {
	managers = who.Has(RoleAdmin) || contentSite.Restricted() && contentSite.Managers.Includes(who)
	return managers || contentSite.ManagesPart(who, part), managers
}

// partPath is the part of a site a request names: a cleaned path relative to its root (see site.CleanPart).
func partPath(raw string) (string, error) {
	cleaned, err := site.CleanPart(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errBadPart, err)
	}
	return cleaned, nil
}

var errBadPart = errors.New("invalid part")

type partPeople struct {
	Path     string       `json:"path"`
	Managers authz.People `json:"managers"`
	Editors  authz.People `json:"editors"`
	Readers  authz.People `json:"readers"`
	Hidden   bool         `json:"hidden"`
	Version  string       `json:"version"`
	// MayChangeManagers and MayChangeEditors: what who asks may change (see mayChangePartPeople)
	MayChangeManagers bool `json:"may_change_managers"`
	MayChangeEditors  bool `json:"may_change_editors"`
}

// partKey is the key under which parts names the path part (relative to the root of the site), without regard to
// case; part itself where none does.
func partKey(parts map[string]site.PartPeople, part string) (string, site.PartPeople) {
	for named, found := range parts {
		if clean, err := resource.Clean(named); err == nil && strings.EqualFold(clean, part) {
			return named, found
		}
	}
	return part, site.PartPeople{}
}

func (a *API) describePartPeople(
	r *http.Request, contentSite *site.Site, who *authz.Principal, part string,
) (*partPeople, error) {
	entries, err := site.ReadStore(r.Context(), a.Guarded)
	if err != nil {
		return nil, err
	}
	entry := storeEntry(entries, contentSite.Name)
	if entry == nil || entry.Definition == nil {
		return nil, errUnknownSite
	}
	named, people := partKey(entry.Definition.Parts, part)
	if !people.Empty() {
		part, _ = resource.Clean(named)
	}
	people = people.Clean()
	out := &partPeople{
		Path: part, Managers: people.Managers, Editors: people.Editors, Readers: people.Readers, Hidden: people.Hidden,
		Version: entry.Version,
	}
	out.MayChangeEditors, out.MayChangeManagers = mayChangePartPeople(contentSite, who, part)
	return out, nil
}

func (a *API) getPartPeople(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	part, err := partPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !contentSite.Sees(who, path.Join(contentSite.Root, part)) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, part))
		return
	}
	out, err := a.describePartPeople(r, contentSite, who, part)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putPartPeople(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Path     string        `json:"path"`
		Managers *authz.People `json:"managers"`
		Editors  *authz.People `json:"editors"`
		Readers  *authz.People `json:"readers"`
		Hidden   *bool         `json:"hidden"`
		Version  string        `json:"version"`
	}
	if !readBody(w, r, &in) {
		return
	}
	part, err := partPath(in.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !contentSite.Sees(who, path.Join(contentSite.Root, part)) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, part))
		return
	}
	editors, managers := mayChangePartPeople(contentSite, who, part)
	if !editors || in.Managers != nil && !managers {
		writeErr(w, http.StatusForbidden, errNotPartManager)
		return
	}
	stale, problems, err := a.changePartPeople(r, contentSite.Name, in.Version, part, partChange{
		managers: in.Managers, editors: in.Editors, readers: in.Readers, hidden: in.Hidden,
	})
	switch {
	case len(problems) > 0:
		writeSiteProblems(w, problems)
		return
	case stale != "":
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "the site was changed by someone else in the meantime", "conflict": "changed", "version": stale,
		})
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "people of the part changed", "site", contentSite.Name, "part", part,
		"user", who.User)
	out, err := a.describePartPeople(r, a.sites().Site(contentSite.Name), who, part)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// partChange is what changes of the people of a part: nil keeps it.
type partChange struct {
	managers, editors, readers *authz.People
	hidden                     *bool
}

// changePartPeople writes the people of a part of the site named so into its definition (all empty: the part has no
// people of its own any more). stale is the version of the definition where it is no longer version ("" checks
// nothing); problems are those the definition would have.
func (a *API) changePartPeople(
	r *http.Request, name, version, part string, change partChange,
) (stale string, problems []site.Problem, err error) {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(r.Context(), a.Guarded)
	if err != nil {
		return "", nil, err
	}
	entry := storeEntry(entries, name)
	switch {
	case entry == nil || entry.Definition == nil:
		return "", nil, errUnknownSite
	case version != "" && version != entry.Version:
		return entry.Version, nil, nil
	}
	def := *entry.Definition
	def.Parts = maps.Clone(def.Parts)
	if def.Parts == nil {
		def.Parts = map[string]site.PartPeople{}
	}
	key, people := partKey(def.Parts, part)
	for _, set := range []struct{ to, from *authz.People }{
		{&people.Managers, change.managers}, {&people.Editors, change.editors}, {&people.Readers, change.readers},
	} {
		if set.from != nil {
			*set.to = set.from.Clean()
		}
	}
	if change.hidden != nil {
		people.Hidden = *change.hidden
	}
	if people.Empty() {
		delete(def.Parts, key)
	} else {
		def.Parts[key] = people.Clean()
	}
	changes, problems := planStore(entries, map[string]*site.Definition{name: &def})
	if len(problems) > 0 {
		return "", problems, nil
	}
	return "", nil, a.writeStore(r.Context(), changes)
}

// partMove is a part with people of its own that a move takes along: from its path in one site to a path in the same
// or another (relative to their roots).
type partMove struct {
	From, To         string
	FromSite, ToSite *site.Site
}

// errPartsInWorkspace: what moves inside a workspace is or holds a part with people of its own, whose people are in
// the definition of its site, which no workspace holds.
var errPartsInWorkspace = errors.New("this has people of its own, who would not go along inside a workspace: move " +
	"it in the working tree")

// errPartsIntoSite: what moves into another site with people of its own is or holds a part with people of its own,
// who would see that site, but who moves it does not name the people there.
var errPartsIntoSite = errors.New("this has people of its own, who would then see the other site: only an " +
	"administrator or a manager of that site moves it there")

// partsMoving are the parts with people of their own that move from a path to another (resource paths), with what
// they become; an error where they may not go along (see errPartsInWorkspace, errPartsIntoSite).
func (a *API) partsMoving(ctx context.Context, who *authz.Principal, from, to string) ([]partMove, error) {
	fromSite, toSite := a.sites().ForResource(from), a.sites().ForResource(to)
	if fromSite == nil || toSite == nil || fromSite.IsLibrary() || toSite.IsLibrary() {
		return nil, nil
	}
	fromRel, ok := fromSite.Rel(from)
	toRel, okTo := toSite.Rel(to)
	if !ok || !okTo {
		return nil, nil
	}
	var moves []partMove
	for _, part := range fromSite.PartsWithin(fromRel) {
		moves = append(moves, partMove{
			From: part, To: toRel + part[len(fromRel):], FromSite: fromSite, ToSite: toSite,
		})
	}
	switch {
	case len(moves) == 0:
		return nil, nil
	case workspace.From(ctx) != nil:
		return nil, errPartsInWorkspace
	case toSite != fromSite && toSite.Restricted():
		if _, managers := mayChangePartPeople(toSite, who, toRel); !managers {
			return nil, errPartsIntoSite
		}
	}
	return moves, nil
}

// moveParts writes the parts that moved under their new paths: out of the definition of the site they left, into
// that of the site they reached (where a part was named there already, it is the one that came).
func (a *API) moveParts(ctx context.Context, moves []partMove) error {
	if len(moves) == 0 {
		return nil
	}
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return err
	}
	defs := map[string]*site.Definition{}
	definition := func(name string) (*site.Definition, error) {
		if def := defs[name]; def != nil {
			return def, nil
		}
		entry := storeEntry(entries, name)
		if entry == nil || entry.Definition == nil {
			return nil, errUnknownSite
		}
		def := *entry.Definition
		def.Parts = maps.Clone(def.Parts)
		if def.Parts == nil {
			def.Parts = map[string]site.PartPeople{}
		}
		defs[name] = &def
		return &def, nil
	}
	for _, move := range moves {
		from, err := definition(move.FromSite.Name)
		if err != nil {
			return err
		}
		key, people := partKey(from.Parts, move.From)
		if people.Empty() {
			continue // named no longer
		}
		delete(from.Parts, key)
		to, err := definition(move.ToSite.Name)
		if err != nil {
			return err
		}
		if there, _ := partKey(to.Parts, move.To); there != move.To {
			delete(to.Parts, there)
		}
		to.Parts[move.To] = people
	}
	for _, def := range defs {
		if len(def.Parts) == 0 {
			def.Parts = nil
		}
	}
	changes, problems := planStore(entries, defs)
	if len(problems) > 0 {
		return fmt.Errorf("the parts with people of their own that moved: %s", problems[0].String())
	}
	return a.writeStore(ctx, changes)
}
