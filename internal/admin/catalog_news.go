package admin

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/usersettings"
)

// The news of the catalogs: what they say now of the packages installed from them, a newer version to install or the
// version installed withdrawn. The editorial server learns them when it looks at the catalogs (WatchCatalog, every
// catalog.check), when the view of the catalog opens, and after an installation or a removal. The lists of the
// extensions and themes show them with where a package came from, GET /catalog/news gives them to the menu, and where
// e-mail is set up the administrators hear of each once (usersettings.MailCatalog): what they were told is recorded
// with their settings (usersettings.Store.Told), so a restart tells nothing twice and whoever becomes an administrator
// hears of what is open.

// toldCatalog is the topic under which the settings of a user record the news of the catalogs they were told.
const toldCatalog = "catalog"

// packageNews is what a catalog says now of a package installed from it.
type packageNews struct {
	Kind      theme.Kind `json:"kind"`
	Name      string     `json:"name"`
	Title     string     `json:"title,omitempty"`
	Catalog   string     `json:"catalog"`
	Source    string     `json:"source"`              // its address, as the configuration names it
	Version   string     `json:"version"`             // the version installed
	Update    string     `json:"update,omitempty"`    // the newest version that may be installed, newer than it
	Withdrawn string     `json:"withdrawn,omitempty"` // why the catalog withdrew the version installed
	// SwitchedOff: the catalog switched the version installed off, so that the sites that use it are served without it
	// (an administrator may have switched it on again since: that is no news).
	SwitchedOff bool `json:"switched_off,omitempty"`
	// titles are the title in the languages the catalog gives it, for the e-mails.
	titles map[string]string
}

// key names the package of the news.
func (n packageNews) key() string { return string(n.Kind) + "/" + n.Name }

// catalogNews are the news of the catalogs, as the editorial server learned them last.
type catalogNews struct {
	mu     sync.Mutex
	items  map[string]packageNews // by kind/name
	looked time.Time              // when it last looked at every catalog
}

// newsOf is the news of a package of the catalog of a source (its address) described by describePackage; false: there
// are none.
func newsOf(address, catalogName string, pkg catalogPackage) (packageNews, bool) {
	installed := pkg.Installed
	if installed == nil || installed.Update == "" && installed.Withdrawn == "" {
		return packageNews{}, false
	}
	titles := map[string]string{}
	for lang, texts := range pkg.Translations {
		if title, ok := texts[pkg.Title]; ok {
			titles[lang] = title
		}
	}
	return packageNews{
		Kind: pkg.Kind, Name: pkg.Name, Title: pkg.Title, Catalog: catalogName, Source: address,
		Version: installed.Version, Update: installed.Update, Withdrawn: installed.Withdrawn,
		SwitchedOff: installed.SwitchedOff != nil, titles: titles,
	}, true
}

// keepNews keeps the news of the view of every catalog in place of those known, and returns them.
func (a *API) keepNews(view *catalogView) []packageNews {
	items := map[string]packageNews{}
	for _, source := range view.Sources {
		for _, pkg := range source.Packages {
			if news, ok := newsOf(source.Address, source.Catalog, pkg); ok {
				items[news.key()] = news
			}
		}
	}
	sorted := sortedNews(items) // before the map is kept: an installation changes it then (setNews)
	news := &a.catalogNews
	news.mu.Lock()
	news.items, news.looked = items, time.Now()
	news.mu.Unlock()
	return sorted
}

// renewNews learns the news of one package of a catalog anew, after it was installed.
func (a *API) renewNews(ctx context.Context, in *installation) {
	described, err := a.describePackage(ctx, in.source, in.catalog, *in.pkg, nil)
	if err != nil {
		a.Log.ErrorContext(ctx, "the news of a package of the catalog", "name", in.pkg.Name, "err", err)
		return
	}
	news, ok := newsOf(in.source.Address(), in.catalog, described)
	a.setNews(string(in.pkg.Kind)+"/"+in.pkg.Name, news, ok)
}

// setNews keeps the news of a package (kind/name), or forgets them (ok false).
func (a *API) setNews(key string, news packageNews, ok bool) {
	state := &a.catalogNews
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.items == nil {
		state.items = map[string]packageNews{}
	}
	if ok {
		state.items[key] = news
	} else {
		delete(state.items, key)
	}
}

// newsAbout returns the news of the package of the kind and name; nil: there are none.
func (a *API) newsAbout(kind theme.Kind, name string) *packageNews {
	state := &a.catalogNews
	state.mu.Lock()
	defer state.mu.Unlock()
	if news, ok := state.items[string(kind)+"/"+name]; ok {
		return &news
	}
	return nil
}

// sortedNews are the news by kind and name.
func sortedNews(items map[string]packageNews) []packageNews {
	out := make([]packageNews, 0, len(items))
	for _, news := range items {
		out = append(out, news)
	}
	slices.SortFunc(out, func(x, y packageNews) int { return cmp.Compare(x.key(), y.key()) })
	return out
}

// getCatalogNews: GET /catalog/news, the news of the catalogs as the editorial server learned them last, without
// asking a catalog.
func (a *API) getCatalogNews(w http.ResponseWriter, _ *http.Request, _ *authz.Principal) {
	state := &a.catalogNews
	state.mu.Lock()
	out := map[string]any{"news": sortedNews(state.items)}
	if !state.looked.IsZero() {
		out["looked"] = state.looked.UTC().Format(time.RFC3339)
	}
	state.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// WatchCatalog looks at the catalogs at once and then every so often, until ctx ends: their news are shown on the
// installed packages and in the menu, and the administrators hear of them by e-mail.
func (a *API) WatchCatalog(ctx context.Context, every time.Duration) {
	for {
		a.lookAtCatalog(ctx)
		timer := time.NewTimer(every)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// lookAtCatalog asks every catalog what it offers now (with If-None-Match: an index unchanged is not sent again),
// keeps the news and tells them.
func (a *API) lookAtCatalog(ctx context.Context) {
	view, err := a.catalogView(ctx, 0)
	if err != nil {
		a.Log.ErrorContext(ctx, "looking at the catalogs failed", "err", err)
		return
	}
	for _, source := range view.Sources {
		if source.Error != "" {
			a.Log.WarnContext(ctx, "a catalog cannot be asked for new versions", "source", source.Address,
				"err", source.Error)
		}
	}
	a.keepSwitchOffs(ctx, view)
	news := a.keepNews(view)
	if a.Mail != nil && a.UserSettings != nil {
		a.tellNews(ctx, news)
	}
}

// newsItem is what an e-mail tells of the news of a package: its update, or that its version was withdrawn.
type newsItem struct {
	news      packageNews
	withdrawn bool
}

// key names what is told, the version with it: a newer version of the same package is news again, and so is a
// withdrawal that switches the version off.
func (item newsItem) key() string {
	if item.withdrawn && item.news.SwitchedOff {
		return item.news.key() + "@" + item.news.Version + "!switched-off"
	}
	if item.withdrawn {
		return item.news.key() + "@" + item.news.Version + "!withdrawn"
	}
	return item.news.key() + "@" + item.news.Update
}

// tellNews tells each administrator of the news they were not told yet, in one e-mail, and records what they were
// told; what is over is forgotten.
func (a *API) tellNews(ctx context.Context, news []packageNews) {
	var items []newsItem
	for _, n := range news {
		if n.Withdrawn != "" {
			items = append(items, newsItem{news: n, withdrawn: true})
		}
		if n.Update != "" {
			items = append(items, newsItem{news: n})
		}
	}
	for _, person := range a.addressees(ctx) {
		if !person.who.Has(RoleAdmin) {
			continue
		}
		lang, ok := a.mails(ctx, person, usersettings.MailCatalog)
		if !ok {
			continue
		}
		user := person.who.User
		told, err := a.UserSettings.Told(ctx, user, toldCatalog)
		if err != nil {
			a.Log.ErrorContext(ctx, "what an administrator was told of the catalogs", "user", user, "err", err)
			continue
		}
		var fresh []newsItem
		var keep []string // what of the news they know, once this e-mail is sent
		for _, item := range items {
			if !slices.Contains(told, item.key()) {
				fresh = append(fresh, item)
			}
			keep = append(keep, item.key())
		}
		if len(fresh) > 0 {
			a.send(ctx, person, lang, usersettings.MailCatalog, func(lang string) (string, string) {
				return a.newsMail(lang, fresh)
			})
		}
		if slices.Equal(keep, told) {
			continue
		}
		if err := a.UserSettings.SetTold(ctx, user, toldCatalog, keep); err != nil {
			a.Log.ErrorContext(ctx, "recording what an administrator was told of the catalogs", "user", user,
				"err", err)
		}
	}
}

// newsMail is the e-mail of the news of the catalogs in lang: what was withdrawn first, then the updates.
func (a *API) newsMail(lang string, items []newsItem) (subject, text string) {
	var withdrawn, updates strings.Builder
	switchedOff := false
	for _, item := range items {
		news := item.news
		title := news.Title
		if translated, ok := news.titles[lang]; ok {
			title = translated
		}
		if title == "" {
			title = news.Name
		}
		params := map[string]string{
			"title": title, "kind": a.notifyText(lang, "catalog.kind."+string(news.Kind), nil), "version": news.Version,
			"update": news.Update, "reason": news.Withdrawn, "catalog": news.Catalog,
		}
		switch {
		case item.withdrawn && news.SwitchedOff:
			switchedOff = true
			withdrawn.WriteString(a.notifyText(lang, "catalog.switched_off.item", params))
		case item.withdrawn:
			withdrawn.WriteString(a.notifyText(lang, "catalog.withdrawn.item", params))
		default:
			updates.WriteString(a.notifyText(lang, "catalog.update.item", params))
		}
	}
	var parts []string
	subject = a.notifyText(lang, "catalog.updates.subj", nil)
	if withdrawn.Len() > 0 {
		subject = a.notifyText(lang, "catalog.withdrawn.subj", nil)
		if switchedOff {
			subject = a.notifyText(lang, "catalog.switched_off.subj", nil)
		}
		parts = append(parts, a.notifyText(lang, "catalog.withdrawn.text",
			map[string]string{"items": withdrawn.String()}))
	}
	if updates.Len() > 0 {
		parts = append(parts, a.notifyText(lang, "catalog.updates.text", map[string]string{"items": updates.String()}))
	}
	return subject, strings.Join(parts, "\n\n") + a.link("#/extensions/catalog")
}
