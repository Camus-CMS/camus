package server

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/visitor"
)

// The subscriptions by e-mail of the overviews (see visitor/subscribe.go and visitor/announce.go): a live server offers
// the form for an overview whose field subscribe is on and which everybody may see (subscribable), on a subscribe page
// of the site that everybody may see (see visitor/page.go), else at visitor.SubscribePath; the forms of the accounts
// are on the account page of the site that everybody may see (see visitor/forms.go), else at visitor.Path. The
// editorial server that works announces what is new in them as the live sites show it: it follows the active release
// as a live server does, and reads the feeds of the overviews through a pipeline of its own that signs nobody in
// (publicFeed).

// subscribable is the overview at a public path of a site when it offers a subscription by e-mail: an article or an
// event overview with the field subscribe on, which everybody may see.
func subscribable(ctx context.Context, src resource.Driver, index *access.Cache, st *site.Site, list string) (
	visitor.Overview, bool,
) {
	overview, ok := publicPage(ctx, src, index, st, list)
	if !ok || !offersSubscription(overview) {
		return visitor.Overview{}, false
	}
	footer, _ := overview.Fields["mail_footer"].(string)
	return visitor.Overview{
		Path: list, Title: cmp.Or(overview.Title, list), Newsletter: sendsWhole(overview), Footer: footer,
	}, true
}

// publicPage is the page a public path of a site shows, when everybody may see it.
func publicPage(ctx context.Context, src resource.Driver, index *access.Cache, st *site.Site, address string) (
	*model.Model, bool,
) {
	for _, candidate := range st.Candidates(address) {
		loaded, err := src.Get(ctx, candidate)
		if err != nil {
			continue
		}
		page, err := model.Parse(loaded.Path, loaded.Data)
		if err != nil {
			return nil, false
		}
		settings, err := index.Index(ctx, src, st)
		if err != nil || !settings.Of(address).Who.Allows(nil) {
			return nil, false
		}
		return page, true
	}
	return nil, false
}

// shownPage is the page the public address of a site shows, whoever may see it (two pages may claim one address: the
// first of its candidates wins, as for the visitors).
func shownPage(ctx context.Context, src resource.Driver, st *site.Site, address string) (*model.Model, bool) {
	for _, candidate := range st.Candidates(address) {
		loaded, err := src.Get(ctx, candidate)
		if err != nil {
			continue
		}
		page, err := model.Parse(loaded.Path, loaded.Data)
		return page, err == nil
	}
	return nil, false
}

func offersSubscription(overview *model.Model) bool {
	return (overview.Type == "article-list" || overview.Type == "event-list") && overview.Fields["subscribe"] == true
}

// sendsWhole says whether an overview that offers a subscription is a newsletter: an article overview with the field
// newsletter on, which sends each new article whole (see visitor.Feed.Newsletter).
func sendsWhole(overview *model.Model) bool {
	return overview.Type == "article-list" && overview.Fields["newsletter"] == true
}

// offers keeps what each site offers its visitors on pages of its own (see visitor.Offer), for each release.
type offers struct {
	mu      sync.Mutex
	entries map[string]visitor.Offer // site and release → what it offers
	index   *access.Cache            // who may see the overviews, the subscribe pages and the account pages
	log     *slog.Logger
}

func newOffers(log *slog.Logger) *offers { return &offers{index: &access.Cache{}, log: log} }

// maxReleases bounds the releases whose offers are kept: those served lately.
const maxReleases = 16

// of is what a site offers its visitors (see findOffer); a store without versions is read every time.
func (c *offers) of(ctx context.Context, src resource.Driver, st *site.Site) (visitor.Offer, error) {
	revision := ""
	if rv, ok := src.(resource.Revisioned); ok {
		revision = rv.Revision()
	}
	key := st.Name + "|" + st.Root + "|" + revision
	if revision != "" {
		c.mu.Lock()
		hit, ok := c.entries[key]
		c.mu.Unlock()
		if ok {
			return hit, nil
		}
	}
	found, err := findOffer(ctx, src, c.index, st)
	if err != nil || revision == "" {
		return found, err
	}
	c.mu.Lock()
	if c.entries == nil || len(c.entries) >= maxReleases {
		c.entries = map[string]visitor.Offer{}
	}
	c.entries[key] = found
	c.mu.Unlock()
	return found, nil
}

// page is where an overview of a site is subscribed to, for render.Renderer.SubscribePage: the address of its
// subscribe page, and whether the page names it; "" for none.
func (c *offers) page(ctx context.Context, src resource.Driver, st *site.Site, list string) (string, bool) {
	offer, err := c.of(ctx, src, st)
	if err != nil {
		c.log.ErrorContext(ctx, "the subscribe pages could not be read", "site", st.Name, "err", err)
	}
	page, ok := offer.PageFor(list, st.LanguageOf(list))
	if !ok {
		return "", false
	}
	return page.Path, page.List != ""
}

// findOffer reads every page of a site for the overviews that offer a subscription, for the subscribe pages, for the
// account pages, and for the pages that take a form: the form pages, and the pages that show the form of one.
func findOffer(ctx context.Context, src resource.Driver, index *access.Cache, st *site.Site) (visitor.Offer, error) {
	lists, pages := map[string]bool{}, map[string]string{} // the address of a page → its type
	forms, comments := map[string]bool{}, map[string]bool{}
	err := walkPages(ctx, src, st.Root, func(page *model.Model) {
		publicPath, ok := st.PublicPath(page.Path)
		if ok && st.Comments != nil && slices.Contains(st.Comments.Types, page.Type) {
			comments[publicPath] = true
		}
		switch {
		case !ok:
		case offersSubscription(page):
			lists[publicPath] = true
		case page.Type == visitor.TypeSubscribe, page.Type == visitor.TypeAccount:
			pages[publicPath] = page.Type
		case page.Type == visitor.TypeForm:
			forms[publicPath] = true
		}
		if ok && showsForm(page.Fields) {
			forms[publicPath] = true
		}
	})
	if err != nil {
		return visitor.Offer{}, err
	}
	var found visitor.Offer
	for _, list := range slices.Sorted(maps.Keys(lists)) {
		if overview, ok := subscribable(ctx, src, index, st, list); ok { // the page the address shows, if two
			found.Overviews = append(found.Overviews, overview)
		}
	}
	takers := map[string]*model.Model{} // the address of a page that takes a form → the page
	for _, address := range slices.Sorted(maps.Keys(forms)) {
		page, ok := shownPage(ctx, src, st, address)
		if ok && (page.Type == visitor.TypeForm || showsForm(page.Fields)) {
			found.Forms = append(found.Forms, address)
			takers[address] = page
		}
	}
	for _, address := range found.Forms {
		if takesFiles(takers[address], takers) {
			found.Uploads = append(found.Uploads, address)
		}
	}
	for _, address := range slices.Sorted(maps.Keys(pages)) {
		page, ok := publicPage(ctx, src, index, st, address)
		switch {
		case !ok || page.Type != pages[address]:
		case page.Type == visitor.TypeSubscribe:
			found.Subscribe = append(found.Subscribe, visitor.Page{
				Path: address, Lang: st.LanguageOf(address), List: visitor.PageList(page.Fields["list"]),
			})
		default:
			found.Account = append(found.Account, visitor.Page{
				Path: address, Lang: st.LanguageOf(address), Texts: textFields(page.Fields),
			})
		}
	}
	found.Comments = commentPages(ctx, src, index, st, comments)
	return found, nil
}

// commentPages are the pages of the addresses that take comments by their type, as visitor.Offer.Comments has them:
// the page each address shows, if everybody may see it (comments below a page with readers of its own would show
// what it holds to whoever reads them, so they are not taken there).
func commentPages(
	ctx context.Context, src resource.Driver, index *access.Cache, st *site.Site, addresses map[string]bool,
) map[string]visitor.CommentPage {
	if len(addresses) == 0 {
		return nil
	}
	found := map[string]visitor.CommentPage{}
	for address := range addresses {
		page, ok := publicPage(ctx, src, index, st, address)
		if !ok || !slices.Contains(st.Comments.Types, page.Type) {
			continue
		}
		setting, _ := page.Meta["comments"].(string)
		date, _, _ := model.ParseTime(page.Meta["date"], st.Location())
		found[address] = visitor.CommentPage{
			Path: address, Lang: st.LanguageOf(address), Title: page.Title, Type: page.Type, Setting: setting,
			Date: date,
		}
	}
	return found
}

// showsForm says whether values hold an element "form" that shows the form of a form page (see render.Env.FormOf),
// in an area, in the entries of a list or in columns. Where something else looks like one, the page takes a form all
// the same, and its render takes none.
func showsForm(values any) bool {
	switch value := values.(type) {
	case map[string]any:
		if value["type"] == "form" && value["page"] != nil {
			return true
		}
		for _, inner := range value {
			if showsForm(inner) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(value, showsForm)
	}
	return false
}

// takesFiles says whether page takes a form with a field for files (an element form-file): a form page with one, or
// a page that shows the form of such a form page (one of takers, by its address).
func takesFiles(page *model.Model, takers map[string]*model.Model) bool {
	if page.Type == visitor.TypeForm {
		items, _ := page.Fields["inputs"].([]any)
		return slices.ContainsFunc(items, func(item any) bool {
			element, _ := item.(map[string]any)
			return element["type"] == "form-file"
		})
	}
	for _, ref := range shownForms(page.Fields) {
		if target := takers[ref]; target != nil && target.Type == visitor.TypeForm && takesFiles(target, nil) {
			return true
		}
	}
	return false
}

// shownForms are the addresses of the form pages the elements "form" among values show (see showsForm).
func shownForms(values any) []string {
	var refs []string
	switch value := values.(type) {
	case map[string]any:
		if value["type"] == "form" {
			target := value["page"]
			if list, ok := target.([]any); ok && len(list) == 1 {
				target = list[0]
			}
			if ref, ok := target.(string); ok && strings.HasPrefix(ref, "ref:/") {
				refs = append(refs, strings.TrimPrefix(ref, "ref:"))
			}
		}
		for _, inner := range value {
			refs = append(refs, shownForms(inner)...)
		}
	case []any:
		for _, inner := range value {
			refs = append(refs, shownForms(inner)...)
		}
	}
	return refs
}

// textFields are the texts among the fields of a page.
func textFields(fields map[string]any) map[string]string {
	texts := map[string]string{}
	for name, value := range fields {
		if text, ok := value.(string); ok {
			texts[name] = text
		}
	}
	return texts
}

// walkPages calls page for every page below dir that can be read; hidden files and folders are left out, as are
// those of the site (_access.yaml …).
func walkPages(ctx context.Context, src resource.Driver, dir string, page func(*model.Model)) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		file := path.Join(dir, entry.Name)
		if entry.IsDir {
			if err := walkPages(ctx, src, file, page); err != nil {
				return err
			}
			continue
		}
		if !model.IsModelFile(file) {
			continue
		}
		if loaded, err := src.Get(ctx, file); err == nil {
			if parsed, err := model.Parse(loaded.Path, loaded.Data); err == nil {
				page(parsed)
			}
		}
	}
	return ctx.Err()
}

// siteTitle is what a site is called towards its visitors: settings.site_title of its theme, else the title of its
// definition, else its name.
func siteTitle(ctx context.Context, themes *theme.Manager, src resource.Driver, st *site.Site) string {
	if resolved, err := themes.Resolve(ctx, src, st); err == nil {
		if title, ok := resolved.Settings["site_title"].(string); ok && strings.TrimSpace(title) != "" {
			return strings.TrimSpace(title)
		}
	}
	if st.Title != "" {
		return st.Title
	}
	return st.Name
}

// rssItems is what the announcements read of a feed (see render.FeedHandler).
type rssItems struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		Description string `xml:"description"`
	} `xml:"channel>item"`
}

// publicFeed reads the entries of the feed of an overview as everybody gets it from the live site, through public at
// the address of base_url; ErrNotOffered when nobody may (any more).
func publicFeed(ctx context.Context, public http.Handler, st *site.Site, list string) ([]visitor.Entry, error) {
	lang, feedPath := st.Served(list) // on the hosts of its language (see site.Site.LanguageHosts)
	base, err := url.Parse(st.BaseURLOf(lang))
	if err != nil || base.Host == "" {
		return nil, visitor.ErrNotOffered
	}
	if feedPath == "/" {
		feedPath = "/index"
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, base.Scheme+"://"+base.Host+feedPath+".rss", nil)
	if err != nil {
		return nil, err
	}
	r.RemoteAddr = "127.0.0.1:0"
	w := httptest.NewRecorder()
	public.ServeHTTP(w, r)
	switch {
	case w.Code == http.StatusOK:
	case w.Code >= 300 && w.Code < 500: // elsewhere, protected or gone
		return nil, visitor.ErrNotOffered
	default:
		return nil, fmt.Errorf("the feed %s: %d %s", r.URL, w.Code, strings.TrimSpace(w.Body.String()))
	}
	var feed rssItems
	if err := xml.Unmarshal(w.Body.Bytes(), &feed); err != nil {
		return nil, fmt.Errorf("the feed %s: %w", r.URL, err)
	}
	entries := make([]visitor.Entry, 0, len(feed.Items))
	for _, item := range feed.Items {
		entries = append(entries, visitor.Entry{
			ID: item.GUID, Title: item.Title, Link: item.Link, Text: strings.TrimSpace(item.Description),
		})
	}
	return entries, nil
}

// mailView reads a page of a site (link, its public address) in its view "mail" (see theme.MailView) as everybody gets
// it through public, at the host of its address (else that of base_url): the HTML of its content, for the e-mail of a
// newsletter.
func mailView(ctx context.Context, public http.Handler, st *site.Site, link string) (string, error) {
	base, err := url.Parse(st.BaseURL)
	if err != nil || base.Host == "" {
		return "", visitor.ErrNotOffered
	}
	address, err := url.Parse(link)
	if err != nil {
		return "", err
	}
	if address.Host != "" { // on the hosts of its language (see site.Site.LanguageHosts)
		base = address
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet,
		base.Scheme+"://"+base.Host+address.EscapedPath()+"?view="+theme.MailView, nil)
	if err != nil {
		return "", err
	}
	r.RemoteAddr = "127.0.0.1:0"
	w := httptest.NewRecorder()
	public.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		return "", fmt.Errorf("the page %s as an e-mail: %d %s", r.URL, w.Code, strings.TrimSpace(w.Body.String()))
	}
	return w.Body.String(), nil
}

// newsletterEntries are the pages of a site (resource paths) that are entries of a newsletter, as everybody would see
// them through public (the working tree): those its feed lists, each with the newsletter (an overview that offers the
// subscription and sends its entries whole, see sendsWhole) and as its feed has it. src is the content of public.
func newsletterEntries(ctx context.Context, src resource.Driver, public http.Handler, themes *theme.Manager,
	st *site.Site, pages []string,
) (map[string][]visitor.NewsletterEntry, error) {
	var lists []*model.Model
	if err := walkPages(ctx, src, st.Root, func(page *model.Model) {
		if offersSubscription(page) && sendsWhole(page) {
			lists = append(lists, page)
		}
	}); err != nil || len(lists) == 0 {
		return nil, err
	}
	ids := make(map[string]string, len(pages)) // the ID of a page in the feeds → the page
	for _, page := range pages {
		ids[render.PageUID(st, page)] = page
	}
	out := map[string][]visitor.NewsletterEntry{}
	title := siteTitle(ctx, themes, src, st)
	for _, overview := range lists {
		list, ok := st.PublicPath(overview.Path)
		if !ok {
			continue
		}
		entries, err := publicFeed(ctx, public, st, list)
		if errors.Is(err, visitor.ErrNotOffered) { // not to be seen by everybody
			continue
		}
		if err != nil {
			return nil, err
		}
		footer, _ := overview.Fields["mail_footer"].(string)
		feed := visitor.Feed{
			Site: title, Title: cmp.Or(overview.Title, list), Link: st.URL(list),
			Newsletter: true, Footer: footer,
		}
		for _, entry := range entries {
			if page, ok := ids[entry.ID]; ok {
				out[page] = append(out[page], visitor.NewsletterEntry{List: list, Feed: feed, Entry: entry})
			}
		}
	}
	return out, nil
}

// inRelease shows every request as the release id has it (see AuditSource.For).
func inRelease(engine http.Handler, id string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Camus-Release", id)
		engine.ServeHTTP(w, r)
	})
}

// startAnnouncer announces the new entries of the overviews to their subscribers (editorial server), until ctx ends;
// wait returns once it has stopped, and the announcer reads overviews and the entries of newsletters as the
// announcements do (for the samples of the editorial UI). It looks at the active release every live.poll_interval,
// and at once when activated says that another one went live.
func (b *builder) startAnnouncer(
	ctx context.Context, visitors *visitor.Service, releases publish.Store, rendering content,
	activated <-chan struct{},
) (wait func(), announcer *visitor.Announcer, err error) {
	active := NewActiveSource(ctx, releases, b.sealer, b.cfg.TrustForwardedHost, b.log)
	public, err := b.newEngine(modeSetup{sources: active, public: true}, rendering)
	if err != nil {
		return nil, nil, err
	}
	var delay time.Duration
	if b.cfg.Visitors.AnnounceDelay != "" {
		delay, _ = time.ParseDuration(b.cfg.Visitors.AnnounceDelay) // checked with the configuration
	}
	announcer = &visitor.Announcer{
		Alarm:   b.alarm,
		Service: visitors,
		Sites:   func() []*site.Site { return active.cur.Load().sites.Sites() },
		Feed: func(ctx context.Context, st *site.Site, list string) (*visitor.Feed, error) {
			src := active.cur.Load().driver
			overview, ok := subscribable(ctx, src, rendering.offers.index, st, list)
			if !ok {
				return nil, visitor.ErrNotOffered
			}
			entries, err := publicFeed(ctx, public, st, list)
			if err != nil {
				return nil, err
			}
			page, _ := rendering.offers.page(ctx, src, st, list) // where the link to end the subscription leads
			return &visitor.Feed{
				Site: siteTitle(ctx, rendering.themes, src, st), Title: overview.Title,
				Link: st.URL(list), Page: page, Entries: entries,
				Newsletter: overview.Newsletter, Footer: overview.Footer,
			}, nil
		},
		Overviews: func(ctx context.Context, st *site.Site) ([]string, error) {
			offer, err := rendering.offers.of(ctx, active.cur.Load().driver, st)
			lists := make([]string, 0, len(offer.Overviews))
			for _, overview := range offer.Overviews {
				lists = append(lists, overview.Path)
			}
			return lists, err
		},
		Issue: func(ctx context.Context, st *site.Site, link string) (string, error) {
			return mailView(ctx, public, st, link)
		},
		Delay:     delay,
		PerMinute: b.cfg.Mail.PerMinute,
		Frame: func(ctx context.Context, st *site.Site, lang string) mailhtml.Frame { // as the live site has it
			return mailFrame(ctx, rendering.themes, active.cur.Load().driver, st, lang)
		},
	}
	// a release that goes live (published, at its time, rolled back) is looked at at once
	active.onSwitch = func(context.Context, *releaseState, *releaseState) { announcer.Nudge() }
	interval := time.Minute // or as often as new entries are to go out, when that is sooner
	if delay > 0 && delay < interval {
		interval = delay
	}
	var running sync.WaitGroup
	// The first release is looked at at once, as one that goes live later: it is no switch from another. It is the one
	// active at the start or, where there was none, the first that goes live; the empty state before it is none.
	loaded := false
	running.Go(func() {
		every(ctx, b.cfg.Duration(b.cfg.Live.PollInterval), activated, func(ctx context.Context) {
			active.Refresh(ctx)
			if !loaded && active.cur.Load().driver.Revision() != "" {
				loaded = true
				announcer.Nudge()
			}
		})
	})
	running.Go(func() { announcer.Run(ctx, interval) })
	return running.Wait, announcer, nil
}

// every runs work every interval, and whenever wake says so, until ctx ends.
func every(ctx context.Context, interval time.Duration, wake <-chan struct{}, work func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-wake:
		}
		work(ctx)
	}
}
