package render

import (
	"cmp"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// PageList returns the pages of a folder for a list that is no overview of articles or events: the job offers, the
// rooms to rent, the projects of a site, as the element "page-list" shows them:
//
//	{{ $pages := .Env.PageList (dict "source" "/jobs" "type" "job" "sort" "field" "sort_field" "deadline"
//	     "until" "deadline" "limit" 6) }}
//
// options: source (a folder of the site, default the folder of the page shown; its subfolders do not count), type
// (only pages of this type; default every type), sort ("date": the newest first by meta.date, the default; "title":
// from A to Z; "field": by the field sort_field, the smallest first; "field-desc": the largest first), limit (default
// 0: all of them) and until (a field with a date, or a date and a time: a page is listed up to that day, or that
// moment, and no longer; a page without it stays). A field is looked for among the fields of a page, then in its
// metadata (meta.date). The values of sort_field compare as numbers where both are numbers, as times where both are
// dates (a date alone as the start of its day, as the newest first sorts them), else as words (see sortKey); a page
// without one comes last.
//
// A list with until ends by itself: the next page to go bounds the render (see ValidUntil), so the cache of the live
// servers and a release show the page with it only until then.
func (e *Env) PageList(opts map[string]any) ([]*model.Model, error) {
	sortBy := optText(opts, "sort", "date")
	if sortBy != "date" && sortBy != "title" && sortBy != "field" && sortBy != "field-desc" {
		return nil, fmt.Errorf("page list: sort must be date, title, field or field-desc, got %q", sortBy)
	}
	source := optText(opts, "source", "")
	if source == "" {
		source = e.hereFolder()
	}
	pages, err := e.children(source, optText(opts, "type", ""), 0)
	if err != nil {
		return nil, err
	}
	if until := optText(opts, "until", ""); until != "" {
		pages = e.notPast(pages, until)
	}
	switch sortBy {
	case "title":
		sort.SliceStable(pages, func(i, j int) bool { return sortKey(pages[i].Title) < sortKey(pages[j].Title) })
	case "field", "field-desc":
		e.sortByField(pages, optText(opts, "sort_field", ""), sortBy == "field-desc")
	}
	if limit := optInt(opts, "limit", 0); limit > 0 && len(pages) > limit {
		pages = pages[:limit]
	}
	return pages, nil
}

// hereFolder is the folder of the page shown, for a list without a folder of its own: the folder an index page stands
// for, else the one its file lies in.
func (e *Env) hereFolder() string {
	if e.shownPage == nil {
		return "/"
	}
	publicPath, ok := e.Site.PublicPath(e.shownPage.Path)
	switch {
	case !ok:
		return "/"
	case strings.TrimSuffix(strings.TrimSuffix(path.Base(e.shownPage.Path), ".yaml"), ".yml") == "index":
		return publicPath
	}
	return path.Dir(publicPath)
}

// valueOf is the value of a field of a page, else that of its metadata under the name.
func valueOf(pageModel *model.Model, name string) any {
	if value, ok := pageModel.Fields[name]; ok && value != nil && value != "" {
		return value
	}
	return pageModel.Meta[name]
}

// notPast leaves out the pages whose time in the field has passed: a date at the end of its day in the time zone of
// the site, a date with a time at that moment. The first of those still listed to go bounds the render.
func (e *Env) notPast(pages []*model.Model, field string) []*model.Model {
	now, loc := e.clock(), e.Site.Location()
	var kept []*model.Model
	for _, pageModel := range pages {
		moment, dateOnly, ok := model.ParseTime(valueOf(pageModel, field), loc)
		if !ok {
			kept = append(kept, pageModel)
			continue
		}
		if dateOnly {
			day := moment.In(loc)
			moment = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc)
		}
		if !now.Before(moment) {
			continue
		}
		e.bound(moment)
		kept = append(kept, pageModel)
	}
	return kept
}

// fieldSortValue is the value of a page to sort by, as a number, a time and a word, so far as it is each.
type fieldSortValue struct {
	present  bool
	number   float64
	isNumber bool
	moment   time.Time
	isTime   bool
	word     string
	title    string
}

// sortByField sorts the pages by the value of the field, the smallest first (descending: the largest), those without
// it last, then by title.
func (e *Env) sortByField(pages []*model.Model, field string, descending bool) {
	loc := e.Site.Location()
	values := make(map[*model.Model]fieldSortValue, len(pages))
	for _, pageModel := range pages {
		values[pageModel] = sortValueOf(valueOf(pageModel, field), loc, pageModel.Title)
	}
	sort.SliceStable(pages, func(i, j int) bool {
		first, second := values[pages[i]], values[pages[j]]
		if first.present != second.present {
			return first.present
		}
		if order := compareSortValues(first, second); first.present && order != 0 {
			return order < 0 != descending
		}
		return sortKey(first.title) < sortKey(second.title)
	})
}

// sortValueOf is what a value of a field sorts by: a number, else a time in the time zone of the site, and always the
// words; the title of the page decides between equal values.
func sortValueOf(value any, loc *time.Location, title string) fieldSortValue {
	out := fieldSortValue{title: title}
	if value == nil || value == "" {
		return out
	}
	out.present = true
	switch number := value.(type) {
	case int:
		out.number, out.isNumber = float64(number), true
	case int64:
		out.number, out.isNumber = float64(number), true
	case uint64:
		out.number, out.isNumber = float64(number), true
	case float64:
		out.number, out.isNumber = number, true
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64); err == nil {
			out.number, out.isNumber = parsed, true
		}
	}
	if !out.isNumber {
		out.moment, _, out.isTime = model.ParseTime(value, loc)
	}
	out.word = sortKey(fmt.Sprint(value))
	return out
}

// compareSortValues is -1, 0 or 1 as first comes before, with or after second: as numbers, as times, else as words.
func compareSortValues(first, second fieldSortValue) int {
	switch {
	case first.isNumber && second.isNumber:
		return cmp.Compare(first.number, second.number)
	case first.isTime && second.isTime:
		return first.moment.Compare(second.moment)
	}
	return strings.Compare(first.word, second.word)
}
