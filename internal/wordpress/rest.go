package wordpress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/siteimport"
)

// The REST API of WordPress as the source of an import (ReadREST), for a site that is still online: it gives the same
// Export as the file of an export.
//
// Anybody may read the published posts and pages, the media, categories, tags and authors, and the content as
// WordPress shows it: the blocks rendered, the shortcodes run. The conversion takes that HTML as well; what the blocks
// said about themselves is lost (that a list was one of the newest posts, that a link was an embed), and so are the
// menus. Signed in with an application password (Users → Profile → Application Passwords), WordPress gives the content
// as the editor wrote it, with the comments of its blocks, the excerpts as written, the reusable blocks and the menus,
// and with Options.Drafts the drafts and what waits for review or its time.

const (
	restPageSize = 100      // the most WordPress gives on a page of results
	maxRESTPages = 500      // pages of results of one kind: 50,000 items
	maxRESTBody  = 64 << 20 // bytes of one answer
	maxHomeBody  = 1 << 20  // bytes of the home page read for its language
)

// SignIn is an application password of a user of WordPress.
type SignIn struct {
	User     string
	Password string
}

// RESTOptions say how ReadREST asks.
type RESTOptions struct {
	Client *http.Client // asks WordPress; it decides which addresses may be reached
	SignIn *SignIn      // nil: what anybody may read
	Drafts bool         // signed in: the drafts, pending, private and scheduled posts and pages as well
	// Progress is told how many items of a kind ("posts", "pages", "media") were read so far.
	Progress func(kind string, count int)
}

// ErrNoREST is the error of ReadREST for an address where no REST API of WordPress answers.
var ErrNoREST = errors.New("no REST API of WordPress answers at this address")

// restReader asks the REST API of one site.
type restReader struct {
	opts RESTOptions
	root *url.URL // https://example.org/wp-json/, or https://example.org/?rest_route=/ without pretty addresses
}

// restText is a text of WordPress: as it shows it (rendered), and signed in as the editor wrote it (raw).
type restText struct {
	Rendered  string `json:"rendered"`
	Raw       string `json:"raw"`
	Protected bool   `json:"protected"` // behind a password
}

// text is the text as the editor wrote it, where WordPress gave it, else as it shows it.
func (t restText) text() string {
	if t.Raw != "" {
		return t.Raw
	}
	return t.Rendered
}

// restPost is a post, a page, a medium or a reusable block.
type restPost struct {
	ID            int      `json:"id"`
	Date          string   `json:"date"` // the time of the site: "2024-05-12T14:30:00"
	Slug          string   `json:"slug"`
	Status        string   `json:"status"`
	Type          string   `json:"type"`
	Link          string   `json:"link"`
	Title         restText `json:"title"`
	Content       restText `json:"content"`
	Excerpt       restText `json:"excerpt"`
	Author        int      `json:"author"`
	FeaturedMedia int      `json:"featured_media"`
	Parent        int      `json:"parent"`
	MenuOrder     int      `json:"menu_order"`
	Categories    []int    `json:"categories"`
	Tags          []int    `json:"tags"`
	Password      string   `json:"password"`   // signed in
	Caption       restText `json:"caption"`    // a medium
	AltText       string   `json:"alt_text"`   // a medium
	SourceURL     string   `json:"source_url"` // a medium: the address of its file
	Post          int      `json:"post"`       // a medium: the post it was uploaded to
}

// restTerm is a category, a tag or a menu.
type restTerm struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type restUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type restMenuItem struct {
	ID        int      `json:"id"`
	Title     restText `json:"title"`
	Status    string   `json:"status"`
	MenuOrder int      `json:"menu_order"`
	Parent    int      `json:"parent"`
	Type      string   `json:"type"` // post_type, taxonomy, post_type_archive, custom
	Object    string   `json:"object"`
	ObjectID  int      `json:"object_id"`
	URL       string   `json:"url"`
	Menu      int      `json:"menus"`
}

// restError is an answer of WordPress that is no success.
type restError struct {
	Status  int
	Route   string
	Message string // what WordPress said, if anything
}

func (e *restError) Error() string {
	text := fmt.Sprintf("WordPress answers %d %s for %s", e.Status, http.StatusText(e.Status), e.Route)
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text
}

// ReadREST reads the site of WordPress at address (its home page) through its REST API (see the top of this file).
func ReadREST(ctx context.Context, address string, opts RESTOptions) (*Export, error) {
	if opts.Client == nil {
		return nil, errors.New("no client of HTTP to ask WordPress with")
	}
	home, err := homeAddress(address)
	if err != nil {
		return nil, err
	}
	reader := &restReader{opts: opts}
	export := &Export{Link: home.String(), Authors: map[string]string{}}
	if reader.root, export.Language, err = reader.discover(ctx, home); err != nil {
		return nil, err
	}
	if opts.SignIn != nil && (home.Scheme != "https" || reader.root.Scheme != "https") {
		return nil, errors.New("an application password is sent to an address with https only")
	}
	var index struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Home        string   `json:"home"`
		Namespaces  []string `json:"namespaces"`
	}
	_, err = reader.get(ctx, "", nil, &index)
	var problem *restError
	if opts.SignIn != nil && errors.As(err, &problem) && problem.Status == http.StatusUnauthorized {
		return nil, fmt.Errorf("WordPress does not take the sign-in of %s: %w", opts.SignIn.User, err)
	}
	if err != nil || !slices.Contains(index.Namespaces, "wp/v2") {
		return nil, fmt.Errorf("%w (%s)", ErrNoREST, reader.root)
	}
	export.Title, export.Description = siteimport.TextOnly(index.Name), siteimport.TextOnly(index.Description)
	if index.Home != "" {
		export.Link = index.Home
	}
	if opts.SignIn != nil {
		if _, err := reader.get(ctx, "wp/v2/users/me", nil, &restUser{}); err != nil {
			return nil, fmt.Errorf("WordPress does not take the sign-in of %s: %w", opts.SignIn.User, err)
		}
	}
	if err := reader.read(ctx, export); err != nil {
		return nil, err
	}
	return export, nil
}

// homeAddress is the address of the home page of a site, an address without a scheme taken with https.
func homeAddress(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	home, err := url.Parse(address)
	if err != nil || (home.Scheme != "http" && home.Scheme != "https") || home.Host == "" {
		return nil, fmt.Errorf("%q is no address of a site", address)
	}
	home.Fragment, home.RawQuery = "", ""
	return home, nil
}

// apiLink is the root of the REST API in the header Link of the home page of WordPress.
var apiLink = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?https://api\.w\.org/"?`)

// htmlLang is the language of a page of HTML.
var htmlLang = regexp.MustCompile(`(?is)<html\b[^>]*?\slang=["']?([a-z]{2,3}(?:[-_][a-z0-9]+)*)`)

// discover finds the root of the REST API of the site at home, from the header Link of its home page (else at
// /wp-json/), and the language of the home page.
func (r *restReader) discover(ctx context.Context, home *url.URL) (root *url.URL, language string, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, home.String(), nil)
	if err != nil {
		return nil, "", err
	}
	request.Header.Set("Accept", "text/html")
	request.Header.Set("User-Agent", userAgent)
	response, err := r.opts.Client.Do(request)
	if err != nil {
		return nil, "", fmt.Errorf("the site cannot be reached: %w", err)
	}
	defer response.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(response.Body, maxHomeBody))
	if match := htmlLang.FindSubmatch(page); match != nil {
		language = strings.ReplaceAll(string(match[1]), "_", "-")
	}
	for _, link := range response.Header.Values("Link") {
		if match := apiLink.FindStringSubmatch(link); match != nil {
			if found, err := response.Request.URL.Parse(match[1]); err == nil {
				return found, language, nil
			}
		}
	}
	root = response.Request.URL.ResolveReference(&url.URL{Path: "/wp-json/"})
	if home.Path != "" && home.Path != "/" { // WordPress in a folder of the host
		root = home.JoinPath("wp-json/")
	}
	return root, language, nil
}

const userAgent = "Camus (import from WordPress)"

// endpoint is the address of a route of the API ("wp/v2/posts") with its query.
func (r *restReader) endpoint(route string, query url.Values) string {
	address := *r.root
	values := address.Query()
	if values.Has("rest_route") {
		values.Set("rest_route", "/"+route)
	} else if route != "" {
		address.Path = strings.TrimSuffix(address.Path, "/") + "/" + route
		address.RawPath = ""
	}
	for key, list := range query {
		values[key] = list
	}
	address.RawQuery = values.Encode()
	return address.String()
}

// get reads an answer of the API into into and returns its headers.
func (r *restReader) get(ctx context.Context, route string, query url.Values, into any) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint(route, query), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", userAgent)
	if r.opts.SignIn != nil {
		request.SetBasicAuth(r.opts.SignIn.User, r.opts.SignIn.Password)
	}
	response, err := r.opts.Client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body := io.LimitReader(response.Body, maxRESTBody)
	if response.StatusCode != http.StatusOK {
		var problem struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(body).Decode(&problem)
		message := siteimport.TextOnly(problem.Message)
		return nil, &restError{Status: response.StatusCode, Route: "/" + route, Message: message}
	}
	if err := json.NewDecoder(body).Decode(into); err != nil {
		return nil, fmt.Errorf("the answer for /%s is no JSON of WordPress: %w", route, err)
	}
	return response.Header, nil
}

// collect reads every page of results of a route, and tells the progress as kind ("": not).
func collect[T any](ctx context.Context, reader *restReader, route string, query url.Values, kind string) ([]T, error) {
	var out []T
	for page := 1; page <= maxRESTPages; page++ {
		values := url.Values{"per_page": {strconv.Itoa(restPageSize)}, "page": {strconv.Itoa(page)}}
		for key, list := range query {
			values[key] = list
		}
		var batch []T
		header, err := reader.get(ctx, route, values, &batch)
		var problem *restError
		if page > 1 && errors.As(err, &problem) && problem.Status == http.StatusBadRequest {
			break // past the last page, where a cache took away the number of pages
		}
		if err != nil {
			return out, err
		}
		out = append(out, batch...)
		if kind != "" && reader.opts.Progress != nil {
			reader.opts.Progress(kind, len(out))
		}
		pages, _ := strconv.Atoi(header.Get("X-WP-TotalPages"))
		if len(batch) < restPageSize || (pages > 0 && page >= pages) {
			break
		}
	}
	return out, nil
}

// optional is the error of a route the import can do without (the authors, the menus): none, when WordPress does not
// have it or does not let the import read it.
func optional(err error) error {
	var problem *restError
	if errors.As(err, &problem) && (problem.Status == http.StatusUnauthorized ||
		problem.Status == http.StatusForbidden || problem.Status == http.StatusNotFound) {
		return nil
	}
	return err
}

// read reads the authors, terms, posts, pages, media, reusable blocks and menus into export.
func (r *restReader) read(ctx context.Context, export *Export) error {
	query := url.Values{}
	if r.opts.SignIn != nil {
		query.Set("context", "edit")
	}
	users, err := collect[restUser](ctx, r, "wp/v2/users", query, "")
	if err := optional(err); err != nil {
		return err
	}
	authors := map[int]string{}
	for _, user := range users {
		authors[user.ID] = user.Slug
		export.Authors[user.Slug] = user.Name
	}
	terms := map[string]map[int]restTerm{}
	for _, taxonomy := range []struct{ route, domain string }{
		{"wp/v2/categories", "category"}, {"wp/v2/tags", "post_tag"},
	} {
		list, err := collect[restTerm](ctx, r, taxonomy.route, query, "")
		if err := optional(err); err != nil {
			return err
		}
		terms[taxonomy.domain] = map[int]restTerm{}
		for _, term := range list {
			terms[taxonomy.domain][term.ID] = term
		}
	}
	posts := url.Values{}
	for key, list := range query {
		posts[key] = list
	}
	if r.opts.SignIn != nil && r.opts.Drafts {
		posts.Set("status", "publish,future,draft,pending,private")
	}
	for _, kind := range []string{"posts", "pages", "media", "blocks"} {
		values := posts
		if kind == "media" || kind == "blocks" {
			values = query
		}
		if kind == "blocks" && r.opts.SignIn == nil {
			continue
		}
		progress := kind
		if kind == "blocks" {
			progress = ""
		}
		list, err := collect[restPost](ctx, r, "wp/v2/"+kind, values, progress)
		if kind == "blocks" {
			err = optional(err)
		}
		if err != nil {
			return err
		}
		for _, post := range list {
			export.Items = append(export.Items, r.item(post, authors, terms))
		}
	}
	if r.opts.SignIn != nil {
		if err := r.menus(ctx, export, query); err != nil {
			return err
		}
	}
	var none []json.RawMessage
	if header, err := r.get(ctx, "wp/v2/comments", url.Values{"per_page": {"1"}}, &none); err == nil {
		export.Comments, _ = strconv.Atoi(header.Get("X-WP-Total"))
	}
	return nil
}

// item makes of a post, a page, a medium or a reusable block of the API the item an export would hold.
func (r *restReader) item(post restPost, authors map[int]string, terms map[string]map[int]restTerm) Item {
	item := Item{
		ID: post.ID, Type: post.Type, Status: post.Status, Title: post.Title.text(), Slug: decodedSlug(post.Slug),
		Link: post.Link, Date: strings.Replace(post.Date, "T", " ", 1), Author: authors[post.Author],
		Content: post.Content.text(), Excerpt: r.excerpt(post), Parent: post.Parent, Order: post.MenuOrder,
		Password: post.Content.Protected || post.Password != "", Meta: map[string]string{},
	}
	if post.FeaturedMedia > 0 {
		item.Meta["_thumbnail_id"] = strconv.Itoa(post.FeaturedMedia)
	}
	if post.Type == "attachment" {
		item.URL, item.Excerpt, item.Parent = post.SourceURL, post.Caption.text(), post.Post
		if post.AltText != "" {
			item.Meta["_wp_attachment_image_alt"] = post.AltText
		}
	}
	for _, taxonomy := range []struct {
		domain string
		ids    []int
	}{{"category", post.Categories}, {"post_tag", post.Tags}} {
		for _, id := range taxonomy.ids {
			if term, ok := terms[taxonomy.domain][id]; ok {
				named := Term{Domain: taxonomy.domain, Slug: term.Slug, Name: siteimport.TextOnly(term.Name)}
				item.Terms = append(item.Terms, named)
			}
		}
	}
	return item
}

// excerpt is the excerpt of a post as the editor wrote it. Not signed in, WordPress gives every post one, made of the
// beginning of its text where the editor wrote none: such an excerpt is no teaser of its own.
func (r *restReader) excerpt(post restPost) string {
	if r.opts.SignIn != nil || post.Type == "attachment" {
		return post.Excerpt.Raw
	}
	made := siteimport.TextOnly(post.Excerpt.Rendered)
	for _, more := range []string{"[…]", "[...]", "…", "..."} { // what WordPress puts at the end of one it made
		made = strings.TrimSpace(strings.TrimSuffix(made, more))
	}
	excerpt := []rune(made)
	if len(excerpt) > 40 {
		excerpt = excerpt[:40]
	}
	if len(excerpt) == 0 || strings.HasPrefix(siteimport.TextOnly(post.Content.Rendered), string(excerpt)) {
		return ""
	}
	return post.Excerpt.Rendered
}

// menus reads the menus and their entries, which only a user who may change them sees.
func (r *restReader) menus(ctx context.Context, export *Export, query url.Values) error {
	menus, err := collect[restTerm](ctx, r, "wp/v2/menus", query, "")
	if err != nil {
		return optional(err)
	}
	byID := map[int]restTerm{}
	for _, menu := range menus {
		byID[menu.ID] = menu
	}
	entries, err := collect[restMenuItem](ctx, r, "wp/v2/menu-items", query, "")
	if err != nil {
		return optional(err)
	}
	for _, entry := range entries {
		menu, ok := byID[entry.Menu]
		if !ok {
			continue
		}
		export.Items = append(export.Items, Item{
			ID: entry.ID, Type: "nav_menu_item", Status: entry.Status, Title: entry.Title.text(),
			Order: entry.MenuOrder,
			Terms: []Term{{Domain: "nav_menu", Slug: menu.Slug, Name: menu.Name}},
			Meta: map[string]string{
				"_menu_item_type":             entry.Type,
				"_menu_item_menu_item_parent": strconv.Itoa(entry.Parent),
				"_menu_item_object_id":        strconv.Itoa(entry.ObjectID),
				"_menu_item_object":           entry.Object,
				"_menu_item_url":              entry.URL,
			},
		})
	}
	return nil
}

// decodedSlug is the name of a post as it reads: WordPress keeps one with umlauts percent-encoded.
func decodedSlug(slug string) string {
	if decoded, err := url.PathUnescape(slug); err == nil {
		return decoded
	}
	return slug
}
