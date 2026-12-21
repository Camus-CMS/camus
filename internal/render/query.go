package render

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// The query of the pages of a site: a frontend of its own, an app or another site asks for the pages that meet some
// conditions, sorted and in pages, in one request instead of one for each page, and gets them as JSON. The live server
// answers it below the prefix of the functions of the site (see pipeline.QueryFunction), and the editorial server to
// its people, with what is saved:
//
//	/-/pages.json?below=/events&type=event&phase=upcoming&tag=jazz&per_page=20&fields=teaser,image
//
// It finds what the lists of a render find (see viewer.go): the pages the one who asks may see and that are on the
// net, in one language; a page that a visitor who has not signed in may not see makes the answer that of the one who
// asks (Private), and the next change of what it holds bounds it (ValidUntil): an event that begins or ends, a page
// that goes off the net. It reads the pages of a release once (see pageCatalog), not for every query, those of the
// working tree for every query, and the fields it delivers only of the pages it delivers.

// Query is what a request asks the pages of a site for (see ParseQuery and Env.Query).
type Query struct {
	// Below is a folder of the site, by its address (a content path), "" for the whole site in the language; Depth is
	// how many levels of folders below it count (1: the pages in it), 0 for all.
	Below string
	Depth int
	// Types: the page is of one of them, none for any type. Tags: it has every one of them (meta.tags). Author: it
	// names them as its author (meta.author). Neither counts the case.
	Types  []string
	Tags   []string
	Author string
	// Lang is the language of the pages, "" for that of Below or else the default language of the site.
	Lang string
	// From and To are the days of a period ("2026-12-31", "" for open), Phase upcoming, past or all ("" for none). With
	// any of them the query asks by time: an event by its dates, each date of a recurring event on its own, any other
	// page by meta.date, and a page without a date drops out.
	From, To, Phase string
	// Fields are the values the fields of a page are to have: for each field one of them (see matchesField). Bounds
	// are the ranges their values are to lie in (see FieldBound).
	Fields map[string][]string
	Bounds []FieldBound
	// Sort is date, -date, title, -title, field:<name> or -field:<name> (a minus: the largest first); "" for the next
	// first where the query asks for what is upcoming, else for the newest first.
	Sort string
	// Page is the page of the answer, PerPage how many pages it holds.
	Page, PerPage int
	// Want are the fields to deliver of each page, "*" for all of them; none for none.
	Want []string

	values url.Values   // as asked, for the address of the next page of the answer
	limits []boundLimit // the Bounds as they compare (see Env.Query)
}

// FieldBound is a range the value of a field of a page is to lie in (field.<name>.gt=…): Op is gt (above, after), gte
// (that or above), lt (below, before) or lte (that or below); Value the bound, a number, a date or a time, or a text
// (see Env.inBound).
type FieldBound struct {
	Field, Op, Value string
}

// boundOps are the ranges a FieldBound may ask for.
var boundOps = []string{"gt", "gte", "lt", "lte"}

// The bounds of a query.
const (
	queryPerPage   = 20    // the pages of an answer where the query names no number
	maxQueryValue  = 200   // characters of a value
	maxQueryList   = 20    // types, tags, values of a field, fields to deliver
	maxQueryFields = 10    // fields to compare, values and ranges together
	maxQueryPage   = 10000 // the last page of an answer one may ask for
)

// queryName is the shape of a name a query takes: of a type, a field.
var queryName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ErrBadQuery is a query that cannot be answered as it is asked: a parameter it does not know, a value of the wrong
// shape, a language the site does not have. Its message says what is wrong.
var ErrBadQuery = errors.New("bad query")

func badQuery(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadQuery, fmt.Sprintf(format, args...))
}

// ParseQuery reads a query from the parameters of a request (see Query): below, depth, type, tag, author, lang, from,
// to, phase, sort, page, per_page, fields, field.<name> and field.<name>.gt (gte, lt, lte). type, tag and fields take
// several values, separated by commas or as the parameter repeated; field.<name> several, as the parameter repeated.
// Any other parameter is an error, so that a name written wrong does not go unnoticed, but for camus-draft, the switch
// of the editorial server for the drafts of the one who asks (see pipeline.Context.ShowDraft).
func ParseQuery(values url.Values) (Query, error) {
	query := Query{Page: 1, PerPage: queryPerPage, values: values}
	for name, given := range values {
		for _, value := range given {
			if len(value) > maxQueryValue {
				return Query{}, badQuery("%s is longer than %d characters", name, maxQueryValue)
			}
		}
		if err := query.take(name, given); err != nil {
			return Query{}, err
		}
	}
	if query.From != "" && query.To != "" && query.To < query.From {
		return Query{}, badQuery("to (%s) lies before from (%s)", query.To, query.From)
	}
	return query, nil
}

// take reads the parameter name of a query.
func (q *Query) take(name string, given []string) error {
	value := strings.TrimSpace(given[len(given)-1])
	var err error
	switch name {
	case "below":
		if !strings.HasPrefix(value, "/") {
			return badQuery("below is a folder of the site, such as /events")
		}
		if q.Below = path.Clean(value); q.Below == "/" {
			q.Below = "" // the whole site, its home page too
		}
	case "depth":
		q.Depth, err = numberIn(name, value, 1, maxQueryPage)
	case "type":
		q.Types, err = namesOf(name, given)
	case "tag":
		if q.Tags = listOf(given); len(q.Tags) > maxQueryList {
			return badQuery("tag names at most %d", maxQueryList)
		}
	case "author":
		q.Author = value
	case "lang":
		q.Lang = value
	case "from":
		q.From, err = dayOf(name, value)
	case "to":
		q.To, err = dayOf(name, value)
	case "phase":
		if value != "upcoming" && value != "past" && value != "all" {
			return badQuery("phase is upcoming, past or all")
		}
		q.Phase = value
	case "sort":
		err = q.takeSort(value)
	case "page":
		q.Page, err = numberIn(name, value, 1, maxQueryPage)
	case "per_page":
		q.PerPage, err = numberIn(name, value, 1, maxPerPage)
	case "fields":
		q.Want, err = namesOf(name, given)
	case "camus-draft": // read by the pipeline of the editorial server, kept for the address of the next page
		if value != "on" && value != "off" {
			return badQuery("camus-draft is on or off")
		}
	default:
		err = q.takeField(name, given)
	}
	return err
}

// takeSort reads the order of a query (see Query.Sort).
func (q *Query) takeSort(value string) error {
	field, byField := strings.CutPrefix(strings.TrimPrefix(value, "-"), "field:")
	switch {
	case byField && queryName.MatchString(field):
	case !byField && (value == "date" || value == "-date" || value == "title" || value == "-title"):
	default:
		return badQuery("sort is date, -date, title, -title, field:<name> or -field:<name>")
	}
	q.Sort = value
	return nil
}

// takeField reads the values a field of the pages is to have (field.<name>), or a range its value is to lie in
// (field.<name>.gt and the others of boundOps, see FieldBound).
func (q *Query) takeField(name string, given []string) error {
	field, ok := strings.CutPrefix(name, "field.")
	field, op, ranged := strings.Cut(field, ".") // a name has no dot
	if !ok || !queryName.MatchString(field) || ranged && !slices.Contains(boundOps, op) {
		return badQuery("unknown parameter %q", name)
	}
	if len(q.Fields)+len(q.Bounds) == maxQueryFields || len(given) > maxQueryList {
		return badQuery("at most %d fields with %d values each", maxQueryFields, maxQueryList)
	}
	if ranged {
		bound := FieldBound{Field: field, Op: op, Value: strings.TrimSpace(given[len(given)-1])}
		if bound.Value == "" {
			return badQuery("%s needs a number, a date or a text", name)
		}
		q.Bounds = append(q.Bounds, bound)
		return nil
	}
	if q.Fields == nil {
		q.Fields = map[string][]string{}
	}
	for _, value := range given {
		q.Fields[field] = append(q.Fields[field], strings.TrimSpace(value))
	}
	return nil
}

// dayOf reads a day of a period (see Query.From).
func dayOf(name, value string) (string, error) {
	day := filterDay(value)
	if day == "" {
		return "", badQuery("%s is a day such as 2026-12-31", name)
	}
	return day, nil
}

// numberIn reads a whole number from least to most.
func numberIn(name, value string, least, most int) (int, error) {
	number, err := strconv.Atoi(value)
	if err != nil || number < least || number > most {
		return 0, badQuery("%s is a number from %d to %d", name, least, most)
	}
	return number, nil
}

// listOf are the values of a parameter, separated by commas or as the parameter repeated, trimmed, without empty ones.
func listOf(given []string) []string {
	var out []string
	for _, value := range given {
		for _, item := range strings.Split(value, ",") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	return out
}

// namesOf are the names a parameter lists (see listOf), each of the shape of a name, at most maxQueryList of them.
func namesOf(parameter string, given []string) ([]string, error) {
	names := listOf(given)
	if len(names) > maxQueryList {
		return nil, badQuery("%s names at most %d", parameter, maxQueryList)
	}
	for _, name := range names {
		if !queryName.MatchString(name) && !(parameter == "fields" && name == "*") {
			return nil, badQuery("%s names %q, which is no name", parameter, name)
		}
	}
	return names, nil
}

// timed says whether the query asks by time (see Query.From).
func (q Query) timed() bool { return q.From != "" || q.To != "" || q.Phase != "" }

// order is how the answer is sorted (see Query.Sort).
func (q Query) order() string {
	switch {
	case q.Sort != "":
		return q.Sort
	case q.Phase == "upcoming":
		return "date"
	}
	return "-date"
}

// queryScope is the part of the site a query looks at: in the language asked for and in those it falls back to (see
// site.Site.Fallbacks), the pages below the version of the folder in each (dirs, by language, resource paths), not the
// page of the folder itself unless the query asks for the whole site in the language (whole). A language in which the
// folder has no version is left out.
type queryScope struct {
	dirs  map[string]string
	whole bool
}

// holds says whether a page in lang (its resource path) lies in the scope, at most depth levels of folders down (0:
// any).
func (s queryScope) holds(lang, resourcePath string, depth int) bool {
	dir, ok := s.dirs[lang]
	if !ok {
		return false
	}
	rel, ok := strings.CutPrefix(resourcePath, dir+"/")
	if !ok {
		return false
	}
	name := path.Base(rel)
	index := name == "index.yaml" || name == "index.yml"
	if index && !strings.Contains(rel, "/") {
		return s.whole
	}
	level := strings.Count(rel, "/") + 1
	if index {
		level--
	}
	return depth == 0 || level <= depth
}

// queryScope finds the language and the part of the site a query looks at, and makes the render one in that language.
func (e *Env) queryScope(query *Query) (queryScope, error) {
	if query.Lang == "" {
		query.Lang = e.Site.Language()
		if query.Below != "" {
			query.Lang = e.Site.LanguageOf(query.Below)
		}
	}
	if query.Lang != e.Site.Language() && !slices.Contains(e.Site.Languages, query.Lang) {
		return queryScope{}, badQuery("the site has no pages in the language %q", query.Lang)
	}
	e.Lang = query.Lang
	scope := queryScope{dirs: map[string]string{}, whole: query.Below == ""}
	for _, lang := range e.chain() {
		folder, ok := e.Site.LanguageRoot(lang), true
		if query.Below != "" {
			folder, ok = e.versionIn(query.Below, lang)
		}
		if ok {
			scope.dirs[lang] = e.siteDir(folder)
		}
	}
	return scope, nil
}

// queryHit is what a query found: a page as a list shows it, or one date of a recurring event; its event, nil for a
// page that is none; the moment it sorts by (the start of the event, else meta.date); its title as it sorts (see
// sortKey); and where the answer is sorted by a field, the value of that field.
type queryHit struct {
	page  *model.Model
	event *Event
	date  time.Time
	dated bool
	title string
	value fieldSortValue
}

// queryAnswer is what Query answers: the pages of one page of the answer, which page that is, how many pages there are
// and how many hits in all, and the address of the next page ("" on the last).
type queryAnswer struct {
	Items []queryItem `json:"items"`
	Page  int         `json:"page"`
	Pages int         `json:"pages"`
	Total int         `json:"total"`
	Next  string      `json:"next,omitempty"`
}

// queryItem is a page as the answer to a query delivers it, and as an overview delivers its own in its JSON (see
// APIHandler): its address, type, title and language, its metadata, the fields asked for (see Query.Want), and of an
// event the start and the end of its date, as a date alone where it was given so, and whether that date was cancelled,
// postponed or moved from another start.
type queryItem struct {
	URL       string         `json:"url"`
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Lang      string         `json:"lang,omitempty"`
	Meta      map[string]any `json:"meta,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
	Start     string         `json:"start,omitempty"`
	End       string         `json:"end,omitempty"`
	Cancelled bool           `json:"cancelled,omitempty"`
	Postponed bool           `json:"postponed,omitempty"`
	MovedFrom string         `json:"moved_from,omitempty"`
}

// Query answers a query of the pages of the site (see Query) as JSON. address is that of the query itself, to which
// the address of the next page of the answer adds its parameters. A page beyond the last one holds no pages.
func (e *Env) Query(query Query, address string) (*Output, error) {
	scope, err := e.queryScope(&query)
	if err != nil {
		return nil, err
	}
	pages, err := e.r.catalog.pagesOf(e)
	if err != nil {
		return nil, err
	}
	query.limits = make([]boundLimit, len(query.Bounds))
	for i, bound := range query.Bounds { // read once, not for each page
		query.limits[i] = e.limitOf(bound)
	}
	hits := e.queryHits(query, scope, pages)
	sortHits(hits, query.order())
	answer := queryAnswer{
		Items: []queryItem{}, Page: query.Page, Total: len(hits),
		Pages: max(1, (len(hits)+query.PerPage-1)/query.PerPage),
	}
	lo, hi := min((query.Page-1)*query.PerPage, len(hits)), min(query.Page*query.PerPage, len(hits))
	for _, hit := range hits[lo:hi] {
		item := e.itemOf(hit.page, hit.event)
		if item.Fields, err = e.fieldsOf(hit.page, query.Want); err != nil {
			return nil, err
		}
		answer.Items = append(answer.Items, item)
	}
	if query.Page < answer.Pages {
		next := url.Values{}
		for name, given := range query.values {
			next[name] = given
		}
		next.Set("page", strconv.Itoa(query.Page+1))
		answer.Next = address + "?" + next.Encode()
	}
	body, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	return &Output{Status: 200, ContentType: "application/json; charset=utf-8", Body: body}, nil
}

// queryHits are the pages of the site the query finds, each date of a recurring event on its own where it asks by
// time.
func (e *Env) queryHits(query Query, scope queryScope, pages []*model.Model) []queryHit {
	from, to := EventFilter{From: query.From, To: query.To}.period(e.Site.Location())
	var hits []queryHit
	for _, page := range pages {
		if !e.queryMatches(query, scope, page) {
			continue
		}
		hits = append(hits, e.hitsOf(query, page, from, to)...)
	}
	field, byField := strings.CutPrefix(strings.TrimPrefix(query.order(), "-"), "field:")
	loc := e.Site.Location()
	for i := range hits {
		hits[i].title = sortKey(hits[i].page.Title) // once for each hit, not for each comparison
		if byField {
			hits[i].value = sortValueOf(valueOf(hits[i].page, field), loc, hits[i].page.Title)
		}
	}
	return hits
}

// queryMatches says whether the query asks for a page, leaving its dates aside: in the language and the part of the
// site (or in a language it falls back to, see Env.gather), of a type and with the tags, author and fields asked for,
// and one the one who asks may see and that is on the net.
func (e *Env) queryMatches(query Query, scope queryScope, page *model.Model) bool {
	rel, ok := e.Site.Rel(page.Path)
	lang := e.Site.LanguageOf(rel)
	if !ok || !scope.holds(lang, page.Path, query.Depth) ||
		len(query.Types) > 0 && !slices.Contains(query.Types, page.Type) {
		return false
	}
	// in a language the one asked for falls back to, only a page without a version in a language before it
	if chain := e.chain(); lang != chain[0] && !e.firstIn(page, chain[:slices.Index(chain, lang)]) {
		return false
	}
	tags := model.Tags(page.Meta)
	for _, tag := range query.Tags {
		if !slices.ContainsFunc(tags, func(has string) bool { return strings.EqualFold(has, tag) }) {
			return false
		}
	}
	if query.Author != "" && !strings.EqualFold(strings.TrimSpace(optText(page.Meta, "author", "")), query.Author) {
		return false
	}
	for name, wanted := range query.Fields {
		if !e.matchesField(page, name, wanted) {
			return false
		}
	}
	for _, limit := range query.limits {
		if !e.inBound(page, limit) {
			return false
		}
	}
	return e.listed(page) && e.online(page)
}

// hitsOf is what the query finds of a page it asks for: the page, at the date of an event that runs now or comes next;
// where it asks by time, the page if its date lies in the phase and the period, and of an event each date that does.
func (e *Env) hitsOf(query Query, page *model.Model, from, to time.Time) []queryHit {
	event, isEvent := e.eventOf(page, "start", "end")
	if !isEvent {
		date, dated := sortDate(page, e.Site.Location())
		if query.timed() && !e.inTime(query.Phase, date, dated, from, to) {
			return nil
		}
		return []queryHit{{page: page, date: date, dated: dated}}
	}
	if !query.timed() {
		return []queryHit{{page: page, event: event, date: event.Start, dated: true}}
	}
	dates := []*Event{event}
	if event.Rule != nil {
		phase := query.Phase
		if phase == "" {
			phase = "all"
		}
		dates = e.seriesDates(event, phase, from, to, e.clock(), "start", "end")
	}
	var hits []queryHit
	for _, date := range dates {
		if inPhase(date, query.Phase, from, to) {
			hits = append(hits, queryHit{page: date.Model, event: date, date: date.Start, dated: true})
		}
	}
	return hits
}

// inPhase says whether an event lies in the phase (upcoming takes what runs now; "" or all takes every one) and
// touches the period from–to (zero: open).
func inPhase(event *Event, phase string, from, to time.Time) bool {
	if (phase == "upcoming" || phase == "past") && (phase == "past") != (event.State == "past") {
		return false
	}
	return (from.IsZero() || !event.End.Before(from)) && (to.IsZero() || event.Start.Before(to))
}

// inTime says whether a page that is no event lies, by its date, in the phase (past once the date has come) and in the
// period from–to; a page without a date does not. A page whose date is still to come changes its phase then.
func (e *Env) inTime(phase string, date time.Time, dated bool, from, to time.Time) bool {
	if !dated {
		return false
	}
	past := !date.After(e.clock())
	if !past {
		e.bound(date)
	}
	if (phase == "upcoming" || phase == "past") && (phase == "past") != past {
		return false
	}
	return (from.IsZero() || !date.Before(from)) && (to.IsZero() || date.Before(to))
}

// matchesField says whether the value of a field of a page (or of its metadata, see valueOf), or one of the values of a
// list, is one of wanted: a text regardless of case; a reference by the address of its page (ref:/venues/hall as
// /venues/hall), also in the language of the query; a number, a yes or no (true, false) and a time as written.
func (e *Env) matchesField(page *model.Model, name string, wanted []string) bool {
	value := valueOf(page, name)
	values, isList := value.([]any)
	if !isList {
		values = []any{value}
	}
	for _, item := range values {
		if slices.ContainsFunc(wanted, func(want string) bool { return e.fieldIs(item, want) }) {
			return true
		}
	}
	return false
}

// fieldIs says whether a value of a field is the one wanted (see matchesField).
func (e *Env) fieldIs(value any, want string) bool {
	switch typed := value.(type) {
	case string:
		if target, isRef := model.ParseRef(typed); isRef && strings.HasPrefix(want, "/") {
			target, want = path.Clean(target), path.Clean(want)
			return target == want || e.version(target) == want
		}
		return strings.EqualFold(strings.TrimSpace(typed), want)
	case bool:
		return strconv.FormatBool(typed) == strings.ToLower(want)
	case int, int64, uint64, float64:
		number, err := strconv.ParseFloat(want, 64)
		return err == nil && sortValueOf(typed, time.UTC, "").number == number
	case time.Time:
		return typed.Format(time.DateOnly) == want || typed.Format(time.RFC3339) == want
	}
	return false
}

// boundLimit is a FieldBound as it compares: the name of the field, the range, and the bound as a value of a field
// sorts (see sortValueOf), with whether it is a date alone.
type boundLimit struct {
	field, op string
	value     fieldSortValue
	dateOnly  bool
}

// limitOf reads the bound of a range in the time zone of the site.
func (e *Env) limitOf(bound FieldBound) boundLimit {
	loc := e.Site.Location()
	_, dateOnly, _ := model.ParseTime(bound.Value, loc)
	return boundLimit{field: bound.Field, op: bound.Op, value: sortValueOf(bound.Value, loc, ""), dateOnly: dateOnly}
}

// inBound says whether the value of a field of a page (or of its metadata, see valueOf), or one of the values of a
// list, lies in the range: as numbers where both are numbers, as moments where both are times, by their days where one
// of them is a date alone (lte=2026-12-31 takes all of that day), else as words in the order of the alphabet. A number
// or a time is no word: a field of text does not lie above or below one, nor does a page without the field.
func (e *Env) inBound(page *model.Model, limit boundLimit) bool {
	value := valueOf(page, limit.field)
	values, isList := value.([]any)
	if !isList {
		values = []any{value}
	}
	loc := e.Site.Location()
	for _, item := range values {
		order, comparable := compareToLimit(item, limit, loc)
		if !comparable {
			continue
		}
		switch limit.op {
		case "gt":
			comparable = order > 0
		case "gte":
			comparable = order >= 0
		case "lt":
			comparable = order < 0
		default: // lte
			comparable = order <= 0
		}
		if comparable {
			return true
		}
	}
	return false
}

// compareToLimit is -1, 0 or 1 as a value of a field lies below, at or above the bound of a range (see Env.inBound),
// and whether the two compare at all.
func compareToLimit(item any, limit boundLimit, loc *time.Location) (int, bool) {
	value := sortValueOf(item, loc, "")
	switch {
	case !value.present:
		return 0, false
	case limit.value.isNumber:
		return cmp.Compare(value.number, limit.value.number), value.isNumber
	case limit.value.isTime && !value.isTime:
		return 0, false
	case limit.value.isTime:
		if _, dateOnly, _ := model.ParseTime(item, loc); dateOnly || limit.dateOnly {
			return dayOfMoment(value.moment, loc).Compare(dayOfMoment(limit.value.moment, loc)), true
		}
		return value.moment.Compare(limit.value.moment), true
	}
	return strings.Compare(value.word, limit.value.word), !value.isNumber && !value.isTime
}

// dayOfMoment is the day of a moment in the time zone of the site, as a moment that compares with other days.
func dayOfMoment(moment time.Time, loc *time.Location) time.Time {
	year, month, day := moment.In(loc).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// sortHits sorts what a query found (see Query.Sort): by the moment, the title or the value of a field, a minus the
// largest first; what has no date or no value of the field comes last, and between equal ones the title decides.
func sortHits(hits []queryHit, order string) {
	turned, key := 1, strings.TrimPrefix(order, "-")
	if strings.HasPrefix(order, "-") {
		turned = -1
	}
	slices.SortStableFunc(hits, func(first, second queryHit) int {
		switch {
		case key == "date" && first.dated != second.dated:
			return firstIf(first.dated)
		case key == "date" && first.dated:
			if by := first.date.Compare(second.date); by != 0 {
				return turned * by
			}
		case key == "title":
			return turned * strings.Compare(first.title, second.title)
		case first.value.present != second.value.present:
			return firstIf(first.value.present)
		case first.value.present:
			if by := compareSortValues(first.value, second.value); by != 0 {
				return turned * by
			}
		}
		return strings.Compare(first.title, second.title)
	})
}

// firstIf is how a sort places what has a value before what has none: first where it has (yes).
func firstIf(yes bool) int {
	if yes {
		return -1
	}
	return 1
}

// itemOf is a page as an answer delivers it (see queryItem), at the date of event where it is one (nil: none).
func (e *Env) itemOf(page *model.Model, event *Event) queryItem {
	publicPath, _ := e.Site.PublicPath(page.Path)
	item := queryItem{URL: e.href(publicPath), Type: page.Type, Title: page.Title, Meta: page.Meta}
	if rel, ok := e.Site.Rel(page.Path); ok {
		item.Lang = e.Site.LanguageOf(rel)
	}
	if event == nil {
		return item
	}
	loc := e.Site.Location()
	item.Start = jsonTime(event.Start, event.AllDay, loc)
	if event.EndSet {
		item.End = jsonTime(event.End, event.EndDateOnly, loc)
	}
	item.Cancelled, item.Postponed = event.Cancelled, event.Postponed
	if !event.Was.IsZero() {
		item.MovedFrom = jsonTime(event.Was, event.AllDay, loc)
	}
	return item
}

// jsonTime is a moment as an answer writes it: a date alone where it was given so, else the date and time of day with
// the offset of the time zone of the site.
func jsonTime(moment time.Time, dateOnly bool, loc *time.Location) string {
	if dateOnly {
		return moment.In(loc).Format(time.DateOnly)
	}
	return moment.In(loc).Format(time.RFC3339)
}

// fieldsOf are the fields of a page an answer delivers (see Query.Want): all of them, without the content elements not
// shown now (see withoutHidden) and those kept on the server (see withoutPrivate), or those named; nil for none. They
// are read from the source, since the catalog keeps few of them (see slim).
func (e *Env) fieldsOf(page *model.Model, want []string) (map[string]any, error) {
	if len(want) == 0 {
		return nil, nil
	}
	loaded, err := e.Source.Get(e.Ctx, page.Path)
	if err != nil {
		return nil, err
	}
	full, err := e.parse(loaded)
	if err != nil {
		return nil, err
	}
	shown := e.shown(full)
	fields, _ := e.withoutHidden(e.withoutPrivate(shown.Type, shown.Fields)).(map[string]any)
	if slices.Contains(want, "*") {
		return fields, nil
	}
	picked := make(map[string]any, len(want))
	for _, name := range want {
		if value, ok := fields[name]; ok {
			picked[name] = value
		}
	}
	return picked, nil
}

// pageCatalog keeps the pages of the sites of the releases a server answered queries for lately (see Env.Query): a
// release never changes, so its pages are read once, the first time a query asks for them. The working tree of the
// editorial server is read for every query.
type pageCatalog struct {
	mu      sync.Mutex
	entries map[string]*catalogEntry // release and site → its pages
}

type catalogEntry struct {
	mu    sync.Mutex // one read at a time
	built bool
	pages []*model.Model
}

// The bounds of the catalog.
const (
	maxCatalogEntries = 16    // the releases and sites kept; beyond, all are read again
	maxCatalogPages   = 20000 // the pages of a site kept: the first of them, folder by folder
	maxCatalogText    = 256   // a longer text of a field is not kept (see slim)
	maxCatalogList    = 50    // nor a longer list
)

// pagesOf are the pages of the site of the render: every page in every language, as a list shows it (see Env.shown),
// with the values of its fields a query compares and sorts by (see slim).
func (c *pageCatalog) pagesOf(env *Env) ([]*model.Model, error) {
	revision := ""
	if released, ok := env.Source.(resource.Revisioned); ok {
		revision = released.Revision()
	}
	if revision == "" {
		return env.allPages()
	}
	key := revision + "|" + env.Site.Name
	c.mu.Lock()
	entry := c.entries[key]
	if entry == nil {
		if c.entries == nil || len(c.entries) >= maxCatalogEntries {
			c.entries = map[string]*catalogEntry{}
		}
		entry = &catalogEntry{}
		c.entries[key] = entry
	}
	c.mu.Unlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !entry.built {
		pages, err := env.allPages()
		if err != nil {
			return nil, err // read again by the next query: the error may be this request's own (its client left)
		}
		entry.pages, entry.built = pages, true
	}
	return entry.pages, nil
}

// allPages reads the pages of the site for the catalog: for whoever asks, so every page, and without noting what it
// reads for the cache tags of the answer, which names all of the site anyway (see pipeline.CacheTags).
func (e *Env) allPages() ([]*model.Model, error) {
	reader := *e
	reader.Source, reader.viewer = cachetag.Unrecorded(e.Source), &viewerState{}
	var pages []*model.Model
	err := reader.walkPages(e.Site.Root, func(pageModel *model.Model) bool {
		shown := reader.shown(pageModel)
		pages = append(pages, slim(&reader, shown))
		return len(pages) < maxCatalogPages
	})
	return pages, err
}

// slim is a page with the values of its fields a query compares and sorts by: a text of a few words, a number, a yes or
// no, a time, a short list of them, and the rule of a recurring event; its metadata whole. Long texts and content
// elements stay in the release, to be read for the pages an answer delivers (see fieldsOf); a field kept on the server
// is not there, so that no query finds or orders a page by it (see withoutPrivate).
func slim(reader *Env, page *model.Model) *model.Model {
	kept := *page
	fields := reader.withoutPrivate(page.Type, page.Fields)
	kept.Fields = make(map[string]any, len(fields))
	for name, value := range fields {
		if name == model.RepeatField || simpleValue(value, true) {
			kept.Fields[name] = value
		}
	}
	return &kept
}

// simpleValue says whether the catalog keeps a value of a field (see slim); a list only where list says it may be one.
func simpleValue(value any, list bool) bool {
	switch typed := value.(type) {
	case nil, bool, int, int64, uint64, float64, time.Time:
		return true
	case string:
		return len(typed) <= maxCatalogText
	case []any:
		return list && len(typed) <= maxCatalogList &&
			!slices.ContainsFunc(typed, func(item any) bool { return !simpleValue(item, false) })
	}
	return false
}
