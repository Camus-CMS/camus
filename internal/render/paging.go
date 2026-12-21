package render

import "github.com/camus-cms/camus/internal/model"

// Paging is where one page of a list stands among the pages of the list: what a pager shows.
type Paging struct {
	Total   int // entries of the list in all
	Page    int // the page shown (1-based, limited to the valid range)
	Pages   int // pages in all (at least 1)
	PerPage int
	Prev    int // number of the previous page (0: none)
	Next    int // number of the next page (0: none)
	HasPrev bool
	HasNext bool
	// NewestFirst: the list runs back in time (the articles, the archive of events), so the older entries are on the
	// following pages. A pager then puts the next page on the left, as "← Older".
	NewestFirst bool
}

// perPageOf is the option per_page: 10 if it is missing or below 1, at most limit.
func perPageOf(opts map[string]any, limit int) int {
	perPage := optInt(opts, "per_page", 10)
	if perPage < 1 {
		perPage = 10
	}
	return min(perPage, limit)
}

// paginate places the page that opts asks for (default: the ?page= of the request) among the pages of total entries,
// perPage of them on each, and returns the range of the entries it shows. A number beyond the last page shows the last
// one. A list that pages by the request tells the page it shows and its last page to the head of the page (the
// canonical address carries ?page=) and to Collect, which renders every page of a list into the release.
func (e *Env) paginate(opts map[string]any, total, perPage int) (pg Paging, lo, hi int) {
	pg = Paging{Total: total, PerPage: perPage, Pages: max(1, (total+perPage-1)/perPage)}
	pg.Page = min(max(1, optInt(opts, "page", e.Page())), pg.Pages)
	if _, explicit := opts["page"]; !explicit {
		if e.listPage != nil {
			*e.listPage = pg.Page // the page of the request as it really is: ?page=99 of three pages shows the third
		}
		if e.listPages != nil {
			*e.listPages = max(*e.listPages, pg.Pages)
		}
	}
	if pg.Page > 1 {
		pg.HasPrev, pg.Prev = true, pg.Page-1
	}
	if pg.Page < pg.Pages {
		pg.HasNext, pg.Next = true, pg.Page+1
	}
	lo, hi = min((pg.Page-1)*perPage, total), min(pg.Page*perPage, total)
	return pg, lo, hi
}

// ArticlePage is one page of the articles of a folder, the newest first.
type ArticlePage struct {
	Paging
	Items []*model.Model
}

// ArticlePage returns one page of the articles directly in a folder, the newest first (in the order of Articles), for
// the overview of a blog, or of the pages of another type, such as the episodes of a podcast:
//
//	{{ $p := .Env.ArticlePage (dict "source" "/posts" "per_page" 10) }}
//
// options: source (content path, default "/"), type (default "article"), per_page (10, at most 100), page (default:
// ?page= of the request; an embedded list sets 1, so that it does not page along with the page it is in).
func (e *Env) ArticlePage(opts map[string]any) (*ArticlePage, error) {
	all, err := e.children(optText(opts, "source", "/"), optText(opts, "type", "article"), 0)
	if err != nil {
		return nil, err
	}
	pg := &ArticlePage{}
	var lo, hi int
	pg.Paging, lo, hi = e.paginate(opts, len(all), perPageOf(opts, maxPerPage))
	pg.NewestFirst = true
	pg.Items = all[lo:hi]
	return pg, nil
}
