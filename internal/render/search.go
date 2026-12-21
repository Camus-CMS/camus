package render

import (
	"crypto/sha256"
	_ "embed" // the script of the suggestions
	"encoding/hex"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
)

// The search of a site (see package search) in its pages. A site has a search when it has a search page (type
// "search"): the theme shows its form on every page (SearchPage), the search page what a query finds (Search, ?q=,
// ?page=), and its view .json what it finds while the query is typed (SearchHandler, ?q=, ?limit=), for suggestions.
// What a search finds depends on who asks (a protected page only for whom may see it), so its answer is never cached
// and marked private (Output.Private).

// SearchRequest is what a request asks a search page for (see SetSearch).
type SearchRequest struct {
	Query string // ?q=
	Limit int    // ?limit=: how many suggestions (the view .json)
	// Shows says whether the one who asks may see a page (its public and its resource path), as the pipeline would
	// show it to them; nil: every one.
	Shows func(publicPath, resourcePath string) bool
	// Source is the content searched: the saved state of the pages, not the drafts of an editor.
	Source resource.Driver
}

// searchState is what a render knows of the search, shared with the embedded views.
type searchState struct {
	request  SearchRequest
	results  *SearchResults
	searched bool // the render showed what a query found: its output is private
}

// SetSearch gives the render what the request asks the search for.
func (e *Env) SetSearch(request SearchRequest) {
	e.search.request = request
}

// Private says whether the output depends on who asked (it shows what a search found, or a list a page that visitors
// who have not signed in may not see, see viewer.go) and must not be kept for others.
func (e *Env) Private() bool { return e.search.searched || e.viewer.personal }

// SearchResults is what Search found, for a template.
type SearchResults struct {
	Query string
	Total int // the pages found
	// Partial: no page holds every word; the hits hold some of them.
	Partial bool
	Hits    []SearchHit
	Page    int    // the page of the results shown (?page=), from 1
	Pages   int    // how many pages of results there are
	Prev    string // the address of the page of results before ("" on the first)
	Next    string // the address of the page of results after ("" on the last)
	// Available: the site can be searched (its release has an index); false shows that a search cannot find anything
	// right now, not that it found nothing.
	Available bool
}

// SearchHit is a page a search found: its address, its title and a passage of it, with the words found in <mark>,
// its type, its language and its day (see search.Document.Date; "" for none). A file found (a PDF, say) has no type
// and no day, but a format, in capitals ("PDF", "DOCX"), for a theme to show:
//
//	<a href="{{.URL}}">{{.Title}}</a>{{with .Format}} <span class="search-format">{{.}}</span>{{end}}
type SearchHit struct {
	URL     string
	Title   template.HTML
	Snippet template.HTML
	Type    string
	Lang    string
	Date    string
	Format  string
}

// maxPerPage bounds the results on a page of a search page (fields.per_page) and the suggestions (?limit=).
const (
	defaultPerPage = 10
	maxSearchPage  = 50
	defaultSuggest = 5
	maxSuggest     = 20
)

// index returns the index of the site being searched; nil where it has none.
func (e *Env) index() *search.Index {
	if e.r.Search == nil {
		return nil
	}
	src := e.search.request.Source
	if src == nil {
		src = e.Source
	}
	index, err := e.r.Search.Index(e.Ctx, src, e.Site)
	if err != nil {
		slog.Warn("the search index of the site cannot be read", "site", e.Site.Name, "err", err)
		return nil
	}
	return index
}

// synonyms are the rules of the search of the site, from its settings in the content searched (see search.Synonyms);
// nil for none, or where they cannot be read.
func (e *Env) synonyms() *search.Synonyms {
	src := e.search.request.Source
	if src == nil {
		src = e.Source
	}
	cfg, err := e.r.Themes.SiteConfig(e.Ctx, src, e.Site)
	if err != nil {
		slog.Warn("the synonyms of the site cannot be read", "site", e.Site.Name, "err", err)
		return nil
	}
	return cfg.SearchSynonyms()
}

// SearchPage is the address of the search page of the site in the language of the page ("" where the site has none),
// for the form of the search, which themes show on every page:
//
//	{{with .Env.SearchPage}}<form role="search" action="{{.}}"><input type="search" name="q"></form>{{end}}
func (e *Env) SearchPage() string {
	if address := e.index().Page(e.language()); address != "" {
		return e.based(address)
	}
	return ""
}

// SearchQuery is the query of the request (?q=), for the field of the form, which shows it again.
func (e *Env) SearchQuery() string { return e.search.request.Query }

// SearchSuggest is the address of the suggestions of the search page (its view .json, see SearchHandler; "" where the
// site has none).
func (e *Env) SearchSuggest() string { return e.searchView(".json") }

// searchView is the address of a view of the search page of the site in the language of the page, by its ending ("" if
// the site has none); the home page has /index.json, since /.json would be hidden.
func (e *Env) searchView(ending string) string {
	address := e.index().Page(e.language())
	if address == "" {
		return ""
	}
	if address == "/" {
		address = "/index"
	}
	return e.href(address + ending)
}

// searchScript is the script of the suggestions (search.js), the same for every site and theme. The search page
// delivers it as its view .js (see SearchHandler), so that a page loads it from the site, at an address of the site.
//
//go:embed search.js
var searchScript []byte

var searchScriptVersion = func() string {
	sum := sha256.Sum256(searchScript)
	return hex.EncodeToString(sum[:8])
}()

// SearchForm is the form of the search of the site, for the head of every page and for the search page: a field for
// the query (which shows the query of the request again), a button, and the script that shows what a query finds while
// it is typed (search.js, the view .js of the search page, such as /search.js; without JavaScript the form opens the
// search page). Nothing where the site has no search page. Its class is "search"; the texts are in the language of the
// page:
//
//	{{.Env.SearchForm}}
//
// A theme that wants other markup builds it from SearchPage, SearchSuggest and SearchQuery. The script finds the form
// by its attributes data-search-* (not data-camus-*: those mark what direct editing changes, and no live page has
// them). On the not-found page (Env.NotFound) the form carries data-search-address, and the script puts the words of
// the address that was not found into its empty field: the page is the same for every missing address, so the words
// come from the browser.
func (e *Env) SearchForm() template.HTML {
	action := e.SearchPage()
	if action == "" {
		return ""
	}
	esc := template.HTMLEscapeString
	var out strings.Builder
	out.WriteString(`<form class="search" role="search" action="` + esc(action) + `" data-search-suggest="` +
		esc(e.SearchSuggest()) + `" data-search-more="` + esc(e.T("All {n} results")) + `" data-search-none="` +
		esc(e.T("Nothing found.")) + `"`)
	if e.NotFound {
		out.WriteString(` data-search-address`)
	}
	out.WriteString(`>`)
	out.WriteString(`<input type="search" name="q" value="` + esc(e.SearchQuery()) + `" placeholder="` +
		esc(e.T("Search …")) + `" aria-label="` + esc(e.T("Search the site")) + `" autocomplete="off" required>`)
	query, _ := url.ParseQuery(e.linkQuery) // the audit server: the release, which a form sends as a field
	for key, values := range query {
		for _, value := range values {
			out.WriteString(`<input type="hidden" name="` + esc(key) + `" value="` + esc(value) + `">`)
		}
	}
	out.WriteString(`<button type="submit">` + esc(e.T("Search")) + `</button></form>`)
	// the version in the address fetches the script anew once it changes, before the browser would ask again
	script, sep := e.searchView(".js"), "?"
	if strings.Contains(script, "?") {
		sep = "&"
	}
	out.WriteString(`<script src="` + esc(script+sep+"v="+searchScriptVersion) + `" defer></script>`)
	return template.HTML(out.String()) //nolint:gosec // G203: every value is escaped
}

// Search returns what the query of the request (?q=) finds on the site, in the language of the page, for a search page:
// the page of the results the request asks for (?page=), as many on each as the page says (fields.per_page, 10 at
// most 50). Without a query it finds nothing.
func (e *Env) Search() *SearchResults {
	if e.search.results != nil {
		return e.search.results
	}
	perPage := defaultPerPage
	if e.shownPage != nil {
		if n := toInt(e.shownPage.Fields["per_page"]); n > 0 {
			perPage = min(n, maxSearchPage)
		}
	}
	page := max(e.page, 1)
	results, found := e.find(search.KindPage, (page-1)*perPage, perPage)
	results.Page, results.Pages = page, (results.Total+perPage-1)/perPage
	if page > 1 {
		results.Prev = e.searchURL(page - 1)
	}
	if page < results.Pages {
		results.Next = e.searchURL(page + 1)
	}
	e.search.results = results
	if results.Query != "" && found && page == 1 { // the following pages are the same search
		e.r.Statistics.Record(e.Site, results.Query, results.Total)
	}
	return results
}

// find runs the query of the request: the hits from offset on, at most limit; found says whether it ran (a query, and
// an index to run it on).
func (e *Env) find(kind string, offset, limit int) (*SearchResults, bool) {
	request := e.search.request
	results := &SearchResults{Query: request.Query, Hits: []SearchHit{}, Page: 1}
	index := e.index()
	results.Available = index != nil
	if index == nil || request.Query == "" {
		return results, false
	}
	e.search.searched = true
	began := time.Now()
	query := search.Query{
		Text: request.Query, Lang: e.language(), Offset: offset, Limit: limit, Now: e.Now(), Synonyms: e.synonyms(),
	}
	if request.Shows != nil {
		query.Shows = func(doc *search.Document) bool { return request.Shows(doc.URL, doc.Path) }
	}
	found := index.Search(query)
	search.Observe(e.Ctx, e.Site.Name, kind, found.Total, time.Since(began))
	results.Total, results.Partial = found.Total, found.Partial
	for _, hit := range found.Hits {
		results.Hits = append(results.Hits, SearchHit{
			URL: e.href(hit.Doc.URL), Title: hit.Title.HTML(), Snippet: hit.Snippet.HTML(),
			Type: hit.Doc.Type, Lang: hit.Doc.Lang, Date: hit.Doc.Date, Format: strings.ToUpper(hit.Doc.Format),
		})
	}
	return results, true
}

// searchURL is the address of a page of the results of the query of the request: on the search page itself, also when
// the request asked for another view of it (the suggestions, .json).
func (e *Env) searchURL(page int) string {
	query, _ := url.ParseQuery(e.linkQuery)
	query.Set("q", e.search.request.Query)
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	resourcePath := e.Path
	if e.shownPage != nil {
		if public, ok := e.Site.PublicPath(e.shownPage.Path); ok {
			resourcePath = public
		}
	}
	if resourcePath == "" {
		resourcePath = "/"
	}
	return e.based(resourcePath) + "?" + query.Encode()
}

// SearchHandler answers the view .json of a search page: what the query of the request (?q=) finds, the best first,
// as many as ?limit= asks for (5, at most 20), for the suggestions while a query is typed. The title and the passage of
// each page come as HTML, escaped, with the words found in <mark>; "more" is the address of all the results. Its view
// .js is the script that shows them (see SearchForm).
type SearchHandler struct{}

// Name names the handler in logs.
func (SearchHandler) Name() string { return "search" }

// Match takes the views "api" and "script" of a search page.
func (SearchHandler) Match(_ *Env, view string, pageModel *model.Model) bool {
	return (view == "api" || view == "script") && pageModel.Type == search.TypeSearch
}

type suggestion struct {
	URL     string        `json:"url"`
	Title   template.HTML `json:"title"`
	Snippet template.HTML `json:"snippet"`
	Type    string        `json:"type"`
	Date    string        `json:"date,omitempty"`
	Format  string        `json:"format,omitempty"`
}

// Handle writes what the query finds as JSON, or the script.
func (SearchHandler) Handle(env *Env, view string, _ *model.Model) (*Output, error) {
	if view == "script" {
		return &Output{
			Status: 200, ContentType: "text/javascript; charset=utf-8", Body: searchScript,
			Headers: map[string]string{"X-Content-Type-Options": "nosniff"},
		}, nil
	}
	limit := env.search.request.Limit
	if limit <= 0 {
		limit = defaultSuggest
	}
	results, _ := env.find(search.KindSuggest, 0, min(limit, maxSuggest))
	hits := make([]suggestion, 0, len(results.Hits))
	for _, hit := range results.Hits {
		hits = append(hits, suggestion{
			URL: hit.URL, Title: hit.Title, Snippet: hit.Snippet, Type: hit.Type, Date: hit.Date, Format: hit.Format,
		})
	}
	body, err := json.Marshal(map[string]any{
		"query": results.Query, "total": results.Total, "partial": results.Partial, "available": results.Available,
		"hits": hits, "more": env.searchURL(1),
	})
	if err != nil {
		return nil, err
	}
	return &Output{
		Status: 200, ContentType: "application/json; charset=utf-8", Body: body,
		Headers: map[string]string{"X-Robots-Tag": "noindex"},
	}, nil
}
