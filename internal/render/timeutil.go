package render

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
)

// volatility collects until when a rendered page is valid. Pages that depend on the time of day
// (upcoming events, "running now") may only be cached until the next point in time at which
// their content changes. Pages without a time reference are valid without limit (until stays empty).
// clock: the page showed the time of day (Env.Now), which changes it every minute.
type volatility struct {
	mu    sync.Mutex
	until time.Time
	clock bool
}

func (v *volatility) bound(t time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.until.IsZero() || t.Before(v.until) {
		v.until = t
	}
}

// ValidUntil returns the point in time from which the result of this render may be outdated (zero: unlimited).
func (e *Env) ValidUntil() time.Time {
	if e.vol == nil {
		return time.Time{}
	}
	e.vol.mu.Lock()
	defer e.vol.mu.Unlock()
	return e.vol.until
}

// SetRequest sets the time of day, the public path and the page number of the request.
func (e *Env) SetRequest(now time.Time, publicPath string, page int) {
	e.now, e.Path, e.page = now, publicPath, page
}

// SetBelow says that the request is for an address below that of the redirect being rendered, which sends on every
// address below it too (fields.below): rest is what follows its own address (/a/b), which goes after its target.
func (e *Env) SetBelow(rest string) { e.below = rest }

func (e *Env) clock() time.Time {
	if e.now.IsZero() {
		return time.Now()
	}
	return e.now
}

func (e *Env) bound(t time.Time) {
	if e.vol != nil {
		e.vol.bound(t)
	}
}

// Now is the current time in the time zone of the site. Whoever uses it in a template makes the
// page time-dependent: it is then cached for one minute at most, and a release does not keep its HTML (see html.go).
// For events there are Events and EventState, which are more precise (expiry only when something really changes).
func (e *Env) Now() time.Time {
	now := e.clock()
	e.bound(now.Truncate(time.Minute).Add(time.Minute))
	if e.vol != nil {
		e.vol.mu.Lock()
		e.vol.clock = true
		e.vol.mu.Unlock()
	}
	return now.In(e.Site.Location())
}

// showsClock says whether the render showed the time of day (see Now).
func (e *Env) showsClock() bool {
	if e.vol == nil {
		return false
	}
	e.vol.mu.Lock()
	defer e.vol.mu.Unlock()
	return e.vol.clock
}

// Page is the requested page number (?page=N, at least 1).
func (e *Env) Page() int {
	if e.page < 1 {
		return 1
	}
	return e.page
}

// LastPage is the last page of the lists that showed a page for the ?page= of the request (see Events): 1 if none did.
// It is known once the page is rendered.
func (e *Env) LastPage() int {
	if e.listPages == nil || *e.listPages < 1 {
		return 1
	}
	return *e.listPages
}

// PageURL returns the address of the current page for the page number (page 1 without a parameter), with the filter of
// its list of events (see EventFilter).
func (e *Env) PageURL(page int) string {
	query := e.linkQuery
	if e.listFilter != nil && e.listFilter.Active() {
		if query != "" {
			query += "&"
		}
		query += e.listFilter.Values().Encode()
	}
	if page > 1 {
		if query != "" {
			query += "&"
		}
		query += fmt.Sprintf("page=%d", page)
	}
	resourcePath := e.Path
	if resourcePath == "" {
		resourcePath = "/"
	}
	resourcePath = e.based(resourcePath)
	if query == "" {
		return resourcePath
	}
	return resourcePath + "?" + query
}

// Fmt formats a time value in the language of the page (see langpack.Formats) and in the time zone of the site. Invalid
// values come back unchanged.
//
//	          German                     English
//	full      Sa., 24. Oktober 2026      Sat, 24 October 2026
//	long      24. Oktober 2026           24 October 2026
//	medium    24.10.2026                 24 Oct 2026
//	short     24.10.2026                 24/10/2026
//	weekday   Sa.                        Sat
//	day       24                         24
//	month     Okt.                       Oct
//	monthlong Oktober                    October
//	year      2026                       2026
//	time      20:00                      8 pm (empty for plain dates)
//	clock     20:00 Uhr                  8 pm (empty for plain dates)
//	iso       2026-10-24T20:00:00+02:00  (for <time datetime>; for plain dates 2026-10-24)
//	dateiso   2026-10-24
//
// Any other layout is one of Go's ("02.01."). A time of day alone ("19:30", a field "time") is written by time and
// clock; the other layouts give it back unchanged.
func (e *Env) Fmt(layout string, value any) string {
	moment, dateOnly, ok := model.ParseTime(value, e.Site.Location())
	if !ok {
		// a time of day (a field "time"): the layouts of a time write it
		if clock, isClock := model.ParseClock(value); isClock && (layout == "time" || layout == "clock") {
			return format(e.formats(), layout, clock, false)
		}
		return fmt.Sprint(value)
	}
	return format(e.formats(), layout, moment, dateOnly)
}

// formats is how the language of the page writes dates, times and numbers.
func (e *Env) formats() *langpack.Formats { return e.packs().Formats(e.language()) }

// packs are the language packs of the store the page comes from (see langpack.For), looked up once per render.
func (e *Env) packs() *langpack.Set {
	if e.packSet == nil {
		ctx := e.Ctx
		if ctx == nil {
			ctx = context.Background()
		}
		e.packSet = langpack.For(ctx, e.Source)
	}
	return e.packSet
}

func format(formats *langpack.Formats, layout string, moment time.Time, dateOnly bool) string {
	switch layout {
	case "full", "long", "medium", "short":
		return formats.Date(layout, moment)
	case "weekday":
		return formats.Weekdays[moment.Weekday()]
	case "day":
		return fmt.Sprint(moment.Day())
	case "month":
		return formats.MonthsShort[moment.Month()-1]
	case "monthlong":
		return formats.Months[moment.Month()-1]
	case "year":
		return fmt.Sprint(moment.Year())
	case "time":
		if dateOnly {
			return ""
		}
		return formats.Time(moment)
	case "clock":
		if dateOnly {
			return ""
		}
		return formats.TimeAt(moment)
	case "iso":
		if dateOnly {
			return moment.Format("2006-01-02")
		}
		return moment.Format(time.RFC3339)
	case "dateiso":
		return moment.Format("2006-01-02")
	}
	return moment.Format(layout) // a layout of Go's own
}

// When says when something takes place, in the language of the page: "Sa., 24. Oktober 2026, 20:00–23:00 Uhr", "Sat,
// 24 October 2026, 8–11 pm".
func (e *Env) When(start, end any) string {
	loc, formats := e.Site.Location(), e.formats()
	startTime, sDate, ok := model.ParseTime(start, loc)
	if !ok {
		return fmt.Sprint(start)
	}
	day := func(t time.Time) string { return formats.Date("full", t) }
	var en time.Time
	var enDate, hasEnd bool
	if end != nil && end != "" {
		en, enDate, hasEnd = model.ParseTime(end, loc)
	}
	sameDay := hasEnd && startTime.Year() == en.Year() && startTime.YearDay() == en.YearDay()
	at := formats.DayAndTime(day(startTime), formats.TimeAt(startTime))
	switch {
	case sDate && (!hasEnd || sameDay):
		return day(startTime)
	case sDate:
		return formats.DaySpan(day(startTime), day(en))
	case !hasEnd || (sameDay && enDate), sameDay && en.Equal(startTime):
		return at
	case sameDay:
		return formats.DayAndTime(day(startTime), formats.TimeSpan(startTime, en))
	case enDate:
		return formats.FromTo(at, day(en))
	}
	return formats.FromTo(at, formats.DayAndTime(day(en), formats.TimeAt(en)))
}
