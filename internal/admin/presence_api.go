package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/workspace"
)

// Who else works on a page: an editor of a page that is open tells the editorial server so now and then (a heartbeat),
// and whether it holds changes that are not saved yet. The answer names the other people who have the page open, and
// with ?drafts=1 those who keep a draft of it; and whether the page was saved since the version the editor works on,
// and by whom (the journal tells, see lastChange). Nothing is locked: everybody can still change the page, and saving
// asks as before when somebody saved in the meantime (see drafts_api.go).
//
//	GET /_camus/api/presence/{path...}?window=&version=&changing=1&drafts=1  the editor is open
//	GET /_camus/api/presence/{path...}?window=&leave=1                       it closed
//
// Both are GET requests although they note something: what they note is held in memory and changes no content, so the
// audit, which hears of every writing request, does not hear of a heartbeat every few seconds. Like a writing request,
// they come from the UI's own origin only. The editorial server that serves the UI is one at a time (see package
// leader); after a switch to the other one, the open editors are known again with their next heartbeat. An editor that
// was not heard of for presenceTTL counts as closed (a window that crashed, a laptop that went to sleep).

const (
	presenceEvery = 15 * time.Second // how often an open editor tells (the answer says so to the UI)
	presenceTTL   = 90 * time.Second // a browser slows down the timers of a window in the background
	// presencePerUser bounds the windows one person has open at once, presenceWindows those of everybody: a heartbeat
	// beyond them is answered, but not noted.
	presencePerUser = 64
	presenceWindows = 20000
)

// presence is who has which page open, in the working tree or in a workspace.
type presence struct {
	mu     sync.Mutex
	pages  map[presenceKey]map[windowKey]*openWindow
	users  map[string]int // the windows each user has open
	count  int
	swept  time.Time
	nowFor func() time.Time // the clock (tests)
}

type presenceKey struct{ space, path string }

// windowKey names an open editor: the window the UI made up, of its user (whose windows nobody else can name).
type windowKey struct{ user, window string }

type openWindow struct {
	name        string // the user's display name
	changing    bool   // it holds changes that are not saved
	since, seen time.Time
}

func (p *presence) now() time.Time {
	if p.nowFor != nil {
		return p.nowFor()
	}
	return time.Now()
}

// beat notes that the window of who has the page open, and whether it is changing it.
func (p *presence) beat(key presenceKey, window windowKey, name string, changing bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	p.sweep(now)
	if open := p.pages[key][window]; open != nil {
		open.name, open.changing, open.seen = name, changing, now
		return
	}
	if p.count >= presenceWindows || p.users[window.user] >= presencePerUser {
		return
	}
	if p.pages == nil {
		p.pages, p.users = map[presenceKey]map[windowKey]*openWindow{}, map[string]int{}
	}
	if p.pages[key] == nil {
		p.pages[key] = map[windowKey]*openWindow{}
	}
	p.pages[key][window] = &openWindow{name: name, changing: changing, since: now, seen: now}
	p.users[window.user]++
	p.count++
}

// leave notes that the window closed.
func (p *presence) leave(key presenceKey, window windowKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.drop(key, window)
}

// drop forgets a window. The caller holds mu.
func (p *presence) drop(key presenceKey, window windowKey) {
	if _, ok := p.pages[key][window]; !ok {
		return
	}
	delete(p.pages[key], window)
	if len(p.pages[key]) == 0 {
		delete(p.pages, key)
	}
	if p.users[window.user]--; p.users[window.user] <= 0 {
		delete(p.users, window.user)
	}
	p.count--
}

// sweep forgets the windows nothing was heard of for presenceTTL, at most once in a while. The caller holds mu.
func (p *presence) sweep(now time.Time) {
	if now.Sub(p.swept) < presenceEvery {
		return
	}
	p.swept = now
	for key, windows := range p.pages {
		for window, open := range windows {
			if now.Sub(open.seen) > presenceTTL {
				p.drop(key, window)
			}
		}
	}
}

// presentPerson is somebody who works on a page: who has it open (since when, and whether they are changing it), or
// keeps a draft of it (changed when).
type presentPerson struct {
	User     string    `json:"user"`
	Name     string    `json:"name"`
	Open     bool      `json:"open,omitempty"`
	Changing bool      `json:"changing,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Draft    time.Time `json:"draft,omitzero"`
}

// others returns the other people who have the page open, one per person (the earliest of their windows, changing
// where one of them is), the one who came first first; and whether user has it open in another window as well.
func (p *presence) others(key presenceKey, own windowKey) ([]presentPerson, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	byUser := map[string]*presentPerson{}
	elsewhere := false
	for window, open := range p.pages[key] {
		if now.Sub(open.seen) > presenceTTL || window == own {
			continue
		}
		if window.user == own.user {
			elsewhere = true
			continue
		}
		person := byUser[window.user]
		if person == nil {
			person = &presentPerson{User: window.user, Name: open.name, Open: true, Since: open.since}
			byUser[window.user] = person
		}
		person.Changing = person.Changing || open.changing
		if open.since.Before(person.Since) {
			person.Since = open.since
		}
	}
	out := make([]presentPerson, 0, len(byUser))
	for _, person := range byUser {
		out = append(out, *person)
	}
	slices.SortFunc(out, func(a, b presentPerson) int {
		if c := a.Since.Compare(b.Since); c != 0 {
			return c
		}
		return strings.Compare(a.User, b.User)
	})
	return out, elsewhere
}

// changeBy is who changed a page last (saved or deleted it), and when; You: the user who asks did, in another window.
type changeBy struct {
	User string    `json:"user"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
	You  bool      `json:"you,omitempty"`
}

// presenceAnswer is what an open editor learns with its heartbeat.
type presenceAnswer struct {
	Every int `json:"every"` // seconds until the next heartbeat
	// Others: the other people who have the page open; with ?drafts=1, those who keep a draft of it as well.
	Others []presentPerson `json:"others"`
	// Elsewhere: the user has the page open in another window too (whose changes go into the same draft).
	Elsewhere bool `json:"elsewhere,omitempty"`
	// Drafts: the others' drafts were looked at (?drafts=1); without, the editor keeps what it knew of them.
	Drafts bool `json:"drafts,omitempty"`
	// Version: of the page as it is saved now; Gone: it is not there any more.
	Version string `json:"version,omitempty"`
	Gone    bool   `json:"gone,omitempty"`
	// Behind: the page was saved since the version the editor works on (that of its page, or for the user's draft the
	// one the draft began from); By: who saved it, where the journal tells (for a page that is gone, who deleted it).
	Behind bool      `json:"behind,omitempty"`
	By     *changeBy `json:"by,omitempty"`
	// Notices: that somebody saved the page over changes of the user, until the user dismisses it (see overwritten.go).
	Notices []noticeOut `json:"notices,omitempty"`
}

func (a *API) registerPresence(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/presence/{path...}", a.need(RoleEditor, a.presenceBeat))
}

// presenceBeat: the heartbeat of an open editor of a page (?window= names it), with the version of the page it works
// on (?version=) and whether it holds changes (?changing=1); or, with ?leave=1, its end.
func (a *API) presenceBeat(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if !a.sameOrigin(r) {
		writeErr(w, http.StatusForbidden, errors.New("cross-origin request refused"))
		return
	}
	resourcePath, _, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	window := query.Get("window")
	if window == "" || len(window) > 64 {
		writeErr(w, http.StatusBadRequest, errors.New("window must name the editor (at most 64 characters)"))
		return
	}
	ctx := r.Context()
	key := presenceKey{space: workspace.NameFrom(ctx), path: resourcePath}
	own := windowKey{user: who.User, window: window}
	if query.Get("leave") == "1" {
		a.presence.leave(key, own)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// the page as it is saved: whoever may not read it learns nothing of it (404, as for the page itself)
	cur, err := resource.StatOf(ctx, a.Guarded, resourcePath)
	gone := errors.Is(err, resource.ErrNotFound)
	if err != nil && !gone {
		a.fail(w, r, err)
		return
	}
	var ownDraft *draft.Draft
	if a.Drafts != nil && who.User != "" {
		if ownDraft, err = a.Drafts.Get(ctx, who.User, resourcePath); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if who.User != "" { // an API token without a user works on nothing anybody should see
		name := who.Name
		if name == "" {
			name = a.displayName(ctx, who.User)
		}
		a.presence.beat(key, own, name, query.Get("changing") == "1" || ownDraft != nil)
	}
	answer := presenceAnswer{Every: int(presenceEvery / time.Second), Gone: gone}
	answer.Others, answer.Elsewhere = a.presence.others(key, own)
	if query.Get("drafts") == "1" {
		if answer.Others, err = a.withDrafts(ctx, resourcePath, who.User, answer.Others); err != nil {
			a.fail(w, r, err)
			return
		}
		answer.Drafts = true
	}
	if gone {
		answer.By = a.lastChange(ctx, resourcePath, nil)
	} else {
		answer.Version = cur.Version
		base := query.Get("version")
		if ownDraft != nil {
			base = ownDraft.Base // the editor works on the draft, whatever window changed it last
		}
		if base != "" && base != cur.Version {
			answer.Behind = true
			if loaded, err := a.Guarded.Get(ctx, resourcePath); err == nil {
				answer.By = a.lastChange(ctx, resourcePath, loaded.Data)
			}
		}
	}
	space := workspace.NameFrom(ctx)
	if answer.Notices, err = a.noticesOf(ctx, who.User, func(notice usersettings.Notice) bool {
		return notice.Path == resourcePath && notice.Workspace == space
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// withDrafts adds to the people who have the page open those who keep a draft of it (but user).
func (a *API) withDrafts(
	ctx context.Context, resourcePath, user string, people []presentPerson,
) ([]presentPerson, error) {
	if a.Drafts == nil {
		return people, nil
	}
	space := workspace.NameFrom(ctx)
	drafts, err := a.Drafts.List(ctx, func(d *draft.Draft) bool {
		return d.Path == resourcePath && d.Workspace == space && d.User != user
	})
	if err != nil {
		return nil, err
	}
	for _, d := range drafts {
		if k := slices.IndexFunc(people, func(p presentPerson) bool { return p.User == d.User }); k >= 0 {
			people[k].Draft = d.Updated
			continue
		}
		people = append(people, presentPerson{User: d.User, Name: a.displayName(ctx, d.User), Draft: d.Updated})
	}
	return people, nil
}

// lastChange tells who saved the page at resourcePath with its content now (nil: who deleted it), and when, as the
// journal of the working tree or of the workspace of the request records it; nil where it does not tell (a change from
// outside Camus, or no journal). The conflicts of saving name them (see conflictWith), and so does presenceBeat.
func (a *API) lastChange(ctx context.Context, resourcePath string, content []byte) *changeBy {
	if a.Journal == nil {
		return nil
	}
	entries, err := a.Journal(ctx).Entries(ctx, resourcePath)
	if err != nil {
		return nil
	}
	hash := "" // a deletion
	if content != nil {
		sum := sha256.Sum256(content)
		hash = hex.EncodeToString(sum[:])
	}
	for _, entry := range slices.Backward(entries) {
		if entry.After != hash {
			continue // a write that failed after it was recorded, or one undone since
		}
		if entry.User == "" {
			return nil
		}
		return &changeBy{
			User: entry.User,
			Name: a.displayName(ctx, entry.User),
			At:   entry.At,
			You:  entry.User == authz.UserFrom(ctx),
		}
	}
	return nil
}
