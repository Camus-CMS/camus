package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/translation"
)

// Hints: what Camus finds lacking in the sites and the library, worked out anew on every request and never stored, so
// that a hint is gone as soon as what it says is fixed. Most of it the editorial UI shows elsewhere already (in the
// media, in the editor of a translation, when publishing); the hints put it together, each with the way to fix it.
//
//	undescribed    an image that a page shows without a description (see mediaState)
//	rights         a file whose rights expired, or end within 30 days
//	outdated       a translation whose original changed since (see outdatedTranslations)
//	untranslated   a page without a version in a further language, in a folder whose pages should have one (see
//	               site.Site.ExpectTranslations)
//	broken         a reference to something that is not there (see package linkcheck): publishing refuses it
//	invalid        a page that cannot be read: publishing refuses it as well
//	offline        a reference to a page or file that goes off the net at a time, or went, while what holds the
//	               reference stays longer (see offlineLinks): from then a link keeps only its text, and an image or a
//	               file it names is gone
//	pack           a language of a site that Camus has no language pack for (see missingPacks): its visitors see
//	               the texts of Camus in English there; about the site, one for each such language
//	channel        a page that a channel (a plugin, see channels_api.go) asks the editors to do something for: to
//	               enter it into a form by hand, or because the target refused it or sending it failed
//	accessibility  a page in whose content the check of accessibility finds errors or warnings (see
//	               accessibility_api.go)
//	older          a page in an older shape than the definitions of its type and its elements say, which their
//	               changes bring it into (see migrate.go): POST /_camus/api/migrate does
//
// A task can be made of a hint (task.Task.Hint names it by its key); it is done by itself once the hint no longer
// holds, when the tasks or the hints are asked for (see settleHintTasks). A missing translation that is not needed, or
// a language a site makes do without a pack for, the editors dismiss; the task store keeps that (see task.Dismissal).
//
//	GET  /_camus/api/hints               the hints of every site and the library (?site=<name>: of one of them)
//	POST /_camus/api/hints/dismiss       {"subject", "hint"}: the hint is not needed
//	POST /_camus/api/hints/restore       {"subject", "hint"}: it is needed after all
func (a *API) registerHints(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/hints", a.need(RoleEditor, a.listHints))
	mux.HandleFunc("POST /_camus/api/hints/dismiss", a.need(RoleEditor, a.withTasks(a.dismissHint)))
	mux.HandleFunc("POST /_camus/api/hints/restore", a.need(RoleEditor, a.withTasks(a.restoreHint)))
}

// The kinds of hints, in the order the list shows them: what blocks publishing first.
const (
	hintBroken        = "broken"
	hintInvalid       = "invalid"
	hintChannel       = "channel"
	hintOffline       = "offline"
	hintPack          = "pack"
	hintOlder         = "older"
	hintRights        = "rights"
	hintUndescribed   = "undescribed"
	hintAccessibility = "accessibility"
	hintOutdated      = "outdated"
	hintUntranslated  = "untranslated"
)

var hintKinds = []string{
	hintBroken, hintInvalid, hintChannel, hintOffline, hintPack, hintOlder, hintRights, hintUndescribed,
	hintAccessibility, hintOutdated, hintUntranslated,
}

// hint is one thing Camus finds lacking.
type hint struct {
	Kind string `json:"kind"`
	// Key tells the hints about one subject apart: the kind, with the language of a missing translation
	// ("untranslated:en") or of a missing language pack ("pack:fr"), the name of a channel ("channel:regiocal"), or
	// the reference of a link as the link check
	// reports it ("broken:/news/a", "broken:lib:/logo.svg", "broken:/news/a#start", "offline:/fest"). A task made of
	// the hint keeps it.
	Key         string       `json:"key"`
	Subject     string       `json:"subject"` // the resource path of what it is about: a file, a page
	SubjectInfo *subjectInfo `json:"subject_info"`
	// Lang: the language that lacks a version (untranslated) or a pack (pack), or that of the translation (outdated).
	Lang string `json:"lang,omitempty"`
	// Original: the original of an outdated translation (a resource path).
	Original string `json:"original,omitempty"`
	// Ref: the reference that points nowhere (broken), or to what goes off the net (offline); Error: why a page
	// cannot be read (invalid).
	Ref   string `json:"ref,omitempty"`
	Error string `json:"error,omitempty"`
	// OfflineAt: from when what Ref names is off the net (RFC 3339), Offline: it is; OfflineFrom: the folder whose time
	// it is ("/": the site's, "": that of the page itself).
	OfflineAt   string `json:"offline_at,omitempty"`
	OfflineFrom string `json:"offline_from,omitempty"`
	Offline     bool   `json:"offline,omitempty"`
	// ExpiresAt: when the rights end or ended (RFC 3339), Expired: they have.
	ExpiresAt string `json:"expires_at,omitempty"`
	Expired   bool   `json:"expired,omitempty"`
	// UsedBy: the pages that use the file (undescribed, rights).
	UsedBy []string `json:"used_by,omitempty"`
	// Channel: the channel and what it noted on the page (channel).
	Channel *channelHintInfo `json:"channel,omitempty"`
	// Accessibility: what the check found in the content of the page (accessibility).
	Accessibility *accessibilityHint `json:"accessibility,omitempty"`
	// Edits: what migrating the page changes in it (older).
	Edits []schema.Edit `json:"edits,omitempty"`
	// Task: the open task made of the hint; Dismissed: who found it not needed.
	Task      *hintTask       `json:"task,omitempty"`
	Dismissed *task.Dismissal `json:"dismissed,omitempty"`
}

// hintTask is the task made of a hint, as far as the list of hints shows it.
type hintTask struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Assignee string `json:"assignee,omitempty"`
	Role     string `json:"role,omitempty"`
}

// hintKind is the kind of a key ("untranslated:en" → "untranslated").
func hintKind(key string) string {
	kind, _, _ := strings.Cut(key, ":")
	return kind
}

// hintID names a hint about a subject: what a task made of it, or a dismissal, is matched by.
func hintID(subject, key string) string { return subject + "\n" + key }

// hintSites are the sites with the name given, or every site and the library for "".
func (a *API) hintSites(who *authz.Principal, name string) ([]*site.Site, error) {
	registry := a.sites()
	switch {
	case name == "":
		out := a.admittedSites(who)
		if a.Library && registry.Library() != nil {
			out = append(out, registry.Library())
		}
		return out, nil
	case name == site.LibraryName && a.Library && registry.Library() != nil:
		return []*site.Site{registry.Library()}, nil
	case registry.Site(name) != nil && registry.Site(name).Admits(who):
		return []*site.Site{registry.Site(name)}, nil
	}
	return nil, fmt.Errorf("there is no site %q", name)
}

// hintsOf works out the hints of the sites, of the kinds given (nil: of every kind), sorted by kind and subject. The
// subjects are not described yet (see describeHints). It reads every page, whoever asks: a link to a page in a hidden
// part of a site is no broken link for those who do not see it, nor does a task about one go by itself because they
// looked (see settleHintTasks); what they do not see, seenHints leaves out.
func (a *API) hintsOf(ctx context.Context, sites []*site.Site, kinds map[string]bool) ([]hint, error) {
	ctx = site.WithAllSites(ctx)
	want := func(kind string) bool { return kinds == nil || kinds[kind] }
	var links *linkcheck.Index
	var report *linkcheck.Report
	if want(hintBroken) || want(hintInvalid) || want(hintOffline) {
		var err error
		if links, err = linkcheck.BuildIndex(ctx, a.Guarded, a.sites()); err != nil {
			return nil, err
		}
		if want(hintBroken) || want(hintInvalid) {
			report = links.Report()
		}
	}
	out := []hint{}
	var packs *langpack.Set
	if want(hintPack) {
		packs = a.languages()
	}
	for _, contentSite := range sites {
		if want(hintPack) && !contentSite.IsLibrary() {
			for _, lang := range missingPacks(packs, contentSite.Languages) {
				out = append(out, hint{
					Kind: hintPack, Key: hintPack + ":" + lang, Subject: contentSite.Root, Lang: lang,
				})
			}
		}
		if want(hintChannel) && !contentSite.IsLibrary() {
			found, err := a.channelHints(ctx, contentSite)
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
		if want(hintOffline) && !contentSite.IsLibrary() {
			found, err := a.offlineLinks(ctx, contentSite, links)
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
		if want(hintUndescribed) || want(hintRights) {
			items, err := a.mediaItems(ctx, contentSite)
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				if item.Undescribed && want(hintUndescribed) {
					out = append(out, hint{
						Kind: hintUndescribed, Key: hintUndescribed, Subject: item.Resource, UsedBy: item.UsedBy,
					})
				}
				if (item.Expired || item.Expiring) && want(hintRights) {
					out = append(out, hint{
						Kind: hintRights, Key: hintRights, Subject: item.Resource, UsedBy: item.UsedBy,
						ExpiresAt: item.ExpiresAt, Expired: item.Expired,
					})
				}
			}
		}
		if want(hintOlder) && !contentSite.IsLibrary() {
			found, err := a.olderHints(ctx, contentSite)
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
		if want(hintAccessibility) {
			found, err := a.accessibilityHints(ctx, contentSite)
			if err != nil {
				return nil, err
			}
			out = append(out, found...)
		}
		if contentSite.Multilingual() && (want(hintOutdated) || want(hintUntranslated)) {
			index, err := a.translationsOf(ctx, contentSite)
			if err != nil {
				return nil, err
			}
			if want(hintOutdated) {
				outdated, err := a.outdatedTranslations(ctx, contentSite, index)
				if err != nil {
					return nil, err
				}
				for file, original := range outdated {
					rel, _ := contentSite.Rel(file)
					out = append(out, hint{
						Kind: hintOutdated, Key: hintOutdated, Subject: file, Original: original,
						Lang: contentSite.LanguageOf(rel),
					})
				}
			}
			if want(hintUntranslated) && len(contentSite.ExpectTranslations) > 0 {
				missing, err := a.untranslated(ctx, contentSite, index)
				if err != nil {
					return nil, err
				}
				out = append(out, missing...)
			}
		}
		if report != nil {
			in := func(resourcePath string) bool { return a.sites().ForResource(resourcePath) == contentSite }
			for _, broken := range report.Broken {
				if want(hintBroken) && in(broken.From) {
					out = append(out, hint{
						Kind: hintBroken, Key: hintBroken + ":" + broken.Ref, Subject: broken.From, Ref: broken.Ref,
					})
				}
			}
			for _, invalid := range report.Invalid {
				if want(hintInvalid) && in(invalid.Path) {
					out = append(out, hint{
						Kind: hintInvalid, Key: hintInvalid, Subject: invalid.Path, Error: invalid.Error,
					})
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := slices.Index(hintKinds, out[i].Kind), slices.Index(hintKinds, out[j].Kind)
		if x != y {
			return x < y
		}
		if out[i].Subject != out[j].Subject {
			return out[i].Subject < out[j].Subject
		}
		return out[i].Key < out[j].Key
	})
	return out, nil
}

// offlineLinks are the hints of the references in contentSite to a page or file that goes off the net at a time, or
// went (see access.Index.OfflineOf; a translation with its original, as the live server takes it), while what holds the
// reference stays longer: from then a link to it keeps only its text, an image it names is gone, a file answers 410.
// What holds a reference is a page, the metadata of a file or folder, or an internal file of the site (its settings,
// its navigation), which stays as long as the folder it lies in.
func (a *API) offlineLinks(ctx context.Context, contentSite *site.Site, links *linkcheck.Index) ([]hint, error) {
	index, err := a.accessIndex(ctx, contentSite)
	if err != nil {
		return nil, err
	}
	var translations *translation.Index
	if contentSite.Multilingual() {
		if translations, err = a.translationsOf(ctx, contentSite); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	out := []hint{}
	for _, link := range links.Links(contentSite) {
		at, from := offlineOfFile(contentSite, index, translations, link.To)
		if at.IsZero() {
			continue
		}
		if own, _ := offlineOfFile(contentSite, index, translations, link.From); !own.IsZero() && !own.After(at) {
			continue // what holds the reference goes no later
		}
		out = append(out, hint{
			Kind: hintOffline, Key: hintOffline + ":" + link.Ref, Subject: link.From, Ref: link.Ref,
			OfflineAt: at.Format(time.RFC3339), OfflineFrom: from, Offline: !now.Before(at),
		})
	}
	return out, nil
}

// offlineOfFile is from when the live site no longer has what the file at resourcePath is, and the folder whose time it
// is (see access.Index.OfflineOf): a page (a translation goes with its original as well), a file, a folder or a file
// whose metadata it holds, or else what lies in its folder.
func offlineOfFile(
	contentSite *site.Site, index *access.Index, translations *translation.Index, resourcePath string,
) (time.Time, string) {
	rel, ok := contentSite.Rel(resourcePath)
	if !ok {
		return time.Time{}, ""
	}
	if subject, folder, ok := model.MetaSubject(rel); ok {
		return index.OfflineOf(subject, folder)
	}
	address := rel
	if model.IsModelFile(rel) {
		if address, ok = contentSite.PublicPath(resourcePath); !ok {
			address = rel
		}
	}
	if !index.Has(address) {
		return index.OfflineOf(path.Dir(rel), true)
	}
	at, from := index.OfflineOf(address, false)
	if translations != nil {
		if original := translations.Address(address); original != address {
			if then, by := index.OfflineOf(original, false); !then.IsZero() && (at.IsZero() || then.Before(at)) {
				at, from = then, by
			}
		}
	}
	return at, from
}

// untranslated are the pages of contentSite, of its default language and in a folder whose pages should be in every
// language, that lack a version in one of the further languages: a hint for each such language.
func (a *API) untranslated(ctx context.Context, contentSite *site.Site, index *translation.Index) ([]hint, error) {
	out := []hint{}
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
		if !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != contentSite {
			return nil
		}
		rel, _ := contentSite.Rel(resourcePath)
		contentPath, ok := contentSite.PublicPath(resourcePath)
		if !ok || hiddenOrInternal(rel) || !contentSite.ExpectsTranslations(contentPath) {
			return nil
		}
		for _, lang := range contentSite.Languages[1:] {
			if version, ok := index.Version(contentPath, lang); !ok || index.File(version) == "" {
				out = append(out, hint{
					Kind: hintUntranslated, Key: hintUntranslated + ":" + lang, Subject: resourcePath, Lang: lang,
				})
			}
		}
		return nil
	})
	return out, err
}

// describeHints says what the subject of each hint is (see subjectOf), once for each subject.
func (a *API) describeHints(ctx context.Context, hints []hint) {
	subjects := map[string]*subjectInfo{}
	for i := range hints {
		subject := hints[i].Subject
		if subjects[subject] == nil {
			subjects[subject] = a.subjectOf(ctx, subject)
		}
		hints[i].SubjectInfo = subjects[subject]
	}
}

// seenHints are the hints about what who sees (see site.Registry.Hides), each naming only the pages they see.
func (a *API) seenHints(who *authz.Principal, hints []hint) []hint {
	reg := a.sites()
	out := hints[:0:0]
	for _, entry := range hints {
		if reg.Hides(who, entry.Subject) {
			continue
		}
		entry.UsedBy = slices.DeleteFunc(slices.Clone(entry.UsedBy), func(p string) bool { return reg.Hides(who, p) })
		if entry.Original != "" && reg.Hides(who, entry.Original) {
			entry.Original = ""
		}
		out = append(out, entry)
	}
	return out
}

// openHintTasks are the tasks made of a hint that are not done.
func (a *API) openHintTasks(ctx context.Context) ([]*task.Task, error) {
	if a.Tasks == nil {
		return nil, nil
	}
	return a.Tasks.List(ctx, func(t *task.Task) bool { return t.Hint != "" && t.State != task.StateDone })
}

// settleHintTasks marks done the tasks made of a hint that no longer holds. hints are what holds now in the sites
// covered, of every kind the tasks are made of; a task about something in another site stays as it is, one about
// something in no site any more is done. It returns the tasks still open. A failure is only logged.
func (a *API) settleHintTasks(
	ctx context.Context, tasks []*task.Task, hints []hint, covered []*site.Site,
) []*task.Task {
	holds := map[string]bool{}
	for _, h := range hints {
		holds[hintID(h.Subject, h.Key)] = true
	}
	open := []*task.Task{}
	for _, candidate := range tasks {
		contentSite := a.sites().ForResource(candidate.Subject)
		if contentSite != nil &&
			(!slices.Contains(covered, contentSite) || holds[hintID(candidate.Subject, candidate.Hint)]) {
			open = append(open, candidate)
			continue
		}
		if _, err := a.Tasks.Resolve(ctx, candidate.ID); err != nil {
			a.Log.ErrorContext(ctx, "marking a task done failed", "task", candidate.ID, "err", err)
			open = append(open, candidate)
			continue
		}
		a.Log.InfoContext(ctx, "task done by itself", "task", candidate.ID, "subject", candidate.Subject,
			"hint", candidate.Hint)
	}
	return open
}

// settleTasks marks done the open tasks made of a hint that no longer holds (see settleHintTasks), working out only the
// hints of the sites and the kinds those tasks are about. A failure is only logged: the tasks are shown either way.
func (a *API) settleTasks(ctx context.Context) {
	tasks, err := a.openHintTasks(ctx)
	if err != nil || len(tasks) == 0 {
		if err != nil {
			a.Log.ErrorContext(ctx, "reading the tasks made of hints failed", "err", err)
		}
		return
	}
	var sites []*site.Site
	kinds := map[string]bool{}
	for _, t := range tasks {
		if contentSite := a.sites().ForResource(t.Subject); contentSite != nil && !slices.Contains(sites, contentSite) {
			sites = append(sites, contentSite)
		}
		kinds[hintKind(t.Hint)] = true
	}
	hints, err := a.hintsOf(ctx, sites, kinds)
	if err != nil {
		a.Log.ErrorContext(ctx, "working out the hints failed", "err", err)
		return
	}
	a.settleHintTasks(ctx, tasks, hints, sites)
}

// listHints answers the hints of a site, or of every site and the library: those that are needed, and those found not
// needed (dismissed), each with the open task made of it.
func (a *API) listHints(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	sites, err := a.hintSites(who, r.URL.Query().Get("site"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	hints, err := a.hintsOf(ctx, sites, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	tasks, err := a.openHintTasks(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	byHint := map[string]*task.Task{}
	for _, t := range a.settleHintTasks(ctx, tasks, hints, sites) {
		byHint[hintID(t.Subject, t.Hint)] = t
	}
	hints = a.seenHints(who, hints)
	dismissed := map[string]*task.Dismissal{}
	if a.Tasks != nil {
		list, err := a.Tasks.Dismissed(ctx)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for i := range list {
			dismissed[hintID(list[i].Subject, list[i].Hint)] = &list[i]
		}
	}
	a.describeHints(ctx, hints)
	out := struct {
		Hints     []hint `json:"hints"`
		Dismissed []hint `json:"dismissed"`
	}{Hints: []hint{}, Dismissed: []hint{}}
	for _, entry := range hints {
		if t := byHint[hintID(entry.Subject, entry.Key)]; t != nil {
			entry.Task = &hintTask{ID: t.ID, Title: t.Title, State: t.State, Assignee: t.Assignee, Role: t.Role}
		}
		if d := dismissed[hintID(entry.Subject, entry.Key)]; d != nil {
			entry.Dismissed = d
			out.Dismissed = append(out.Dismissed, entry)
			continue
		}
		out.Hints = append(out.Hints, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// errHintGone: a hint that does not hold (any more) cannot become a task or be dismissed.
var errHintGone = errors.New("there is no such hint (any more)")

// findHint works out whether the hint key about subject holds; errHintGone when it does not.
func (a *API) findHint(ctx context.Context, subject, key string) error {
	kind := hintKind(key)
	if !slices.Contains(hintKinds, kind) {
		return fmt.Errorf("%w: no hint is called %q", task.ErrInvalid, key)
	}
	contentSite := a.sites().ForResource(subject)
	if contentSite == nil {
		return fmt.Errorf("%w: %s", errHintGone, subject)
	}
	hints, err := a.hintsOf(ctx, []*site.Site{contentSite}, map[string]bool{kind: true})
	if err != nil {
		return err
	}
	for _, h := range hints {
		if h.Subject == subject && h.Key == key {
			return nil
		}
	}
	return fmt.Errorf("%w: %s about %s", errHintGone, key, subject)
}

// hintRequest names a hint: what it is about, and its key.
type hintRequest struct {
	Subject string `json:"subject"`
	Hint    string `json:"hint"`
}

func decodeHintRequest(w http.ResponseWriter, r *http.Request) (hintRequest, bool) {
	var in hintRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return in, false
	}
	cleaned, err := resource.Clean(in.Subject)
	if err != nil || in.Subject == "" {
		writeErr(w, http.StatusBadRequest, errors.New("invalid subject"))
		return in, false
	}
	in.Subject = cleaned
	return in, true
}

// dismissHint records that a hint is not needed: a missing translation, or a language the site makes do without a pack
// for (its visitors see the texts of Camus in English there), since the other hints go when what they say is fixed.
func (a *API) dismissHint(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	in, ok := decodeHintRequest(w, r)
	if !ok {
		return
	}
	if kind := hintKind(in.Hint); kind != hintUntranslated && kind != hintPack {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("only a missing translation or language pack can be "+
			"not needed; the other hints go once what they say is fixed"))
		return
	}
	if !a.admits(who, in.Subject) {
		a.hintFail(w, r, fmt.Errorf("%w: %s", errHintGone, in.Subject))
		return
	}
	if err := a.findHint(r.Context(), in.Subject, in.Hint); err != nil {
		a.hintFail(w, r, err)
		return
	}
	dismissal, err := a.Tasks.Dismiss(r.Context(), who.User, in.Subject, in.Hint)
	if err != nil {
		a.hintFail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "hint dismissed", "subject", in.Subject, "hint", in.Hint, "user", who.User)
	writeJSON(w, http.StatusOK, dismissal)
}

// restoreHint takes back that a hint is not needed.
func (a *API) restoreHint(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	in, ok := decodeHintRequest(w, r)
	if !ok {
		return
	}
	if !a.admits(who, in.Subject) {
		a.hintFail(w, r, fmt.Errorf("%w: %s", errHintGone, in.Subject))
		return
	}
	if err := a.Tasks.Restore(r.Context(), in.Subject, in.Hint); err != nil {
		a.hintFail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "hint restored", "subject", in.Subject, "hint", in.Hint, "user", who.User)
	w.WriteHeader(http.StatusNoContent)
}

// hintFail answers with what went wrong with a hint.
func (a *API) hintFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errHintGone) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	a.taskFail(w, r, err)
}

// hintOfTask makes sure that the hint a new task is to be made of holds (see findHint).
func (a *API) hintOfTask(ctx context.Context, change task.Change) error {
	if change.Hint == nil || change.Subject == nil || *change.Subject == "" {
		return nil // the task store refuses a hint without a subject
	}
	return a.findHint(ctx, *change.Subject, *change.Hint)
}
