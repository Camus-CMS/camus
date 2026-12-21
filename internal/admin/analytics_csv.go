package admin

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/analytics"
)

// The lists of the visitor statistics as CSV (GET /_camus/api/analytics?format=csv&list=…): every one of a list, not
// only those counted most, one row each, the heads in the first row in English (they name the fields of the report).
// The file begins with a byte order mark, so that spreadsheets read it as UTF-8, and a cell that begins as a formula
// would (=, +, -, @) gets an apostrophe before it.

// csvLists are the lists a CSV can be of, with their heads and the rows of a report.
var csvLists = map[string]struct {
	heads []string
	rows  func(report *analytics.Report) [][]string
}{
	"days": {
		[]string{"day", "views", "visits", "visitors", "bounced"},
		func(report *analytics.Report) [][]string {
			if report.Page != nil { // the days of the page
				return rowsOf(report.Page.ByDay, func(day analytics.Day) []any {
					return []any{day.Day, day.Views, "", day.Visitors, ""}
				})
			}
			return rowsOf(report.ByDay, func(day analytics.Day) []any {
				return []any{day.Day, day.Views, day.Visits, day.Visitors, day.Bounced}
			})
		},
	},
	"pages":   {pageHeads, func(report *analytics.Report) [][]string { return pageRows(report.Pages) }},
	"entries": {pageHeads, func(report *analytics.Report) [][]string { return pageRows(report.Entries) }},
	"exits":   {pageHeads, func(report *analytics.Report) [][]string { return pageRows(report.Exits) }},
	"events": {
		[]string{"site", "event", "path", "count", "visitors"},
		func(report *analytics.Report) [][]string {
			return rowsOf(report.Events, func(event analytics.EventCount) []any {
				return []any{event.Site, event.Kind, event.Path, event.Count, event.Visitors}
			})
		},
	},
	"goals": {
		[]string{"site", "goal", "page", "event", "path", "visitors", "count"},
		func(report *analytics.Report) [][]string {
			return rowsOf(report.Goals, func(goal analytics.GoalCount) []any {
				return []any{goal.Site, goal.Name, goal.Page, goal.Event, goal.Path, goal.Visitors, goal.Count}
			})
		},
	},
	"not_found": {
		[]string{"site", "path", "requests"},
		func(report *analytics.Report) [][]string {
			return rowsOf(report.NotFound, func(page analytics.PageCount) []any {
				return []any{page.Site, page.Path, page.Views}
			})
		},
	},
	"sources": {
		[]string{"source", "views"},
		func(report *analytics.Report) [][]string { return countRows(report.Sources) },
	},
	"campaigns": {
		[]string{"campaign", "views"},
		func(report *analytics.Report) [][]string { return countRows(report.Campaigns) },
	},
	"devices": {
		[]string{"device", "views"},
		func(report *analytics.Report) [][]string {
			return rowsOf([]string{analytics.DeviceDesktop, analytics.DeviceMobile, analytics.DeviceTablet},
				func(device string) []any { return []any{device, report.Devices[device]} })
		},
	},
	"sites": {
		[]string{"site", "views", "visits", "visitors", "bounced"},
		func(report *analytics.Report) [][]string {
			names := make([]string, 0, len(report.Sites))
			for name := range report.Sites {
				names = append(names, name)
			}
			slices.Sort(names)
			return rowsOf(names, func(name string) []any {
				totals := report.Sites[name]
				return []any{name, totals.Views, totals.Visits, totals.Visitors, totals.Bounced}
			})
		},
	},
}

// pageHeads are the heads of a list of pages: seconds is how long visitors looked at the page on average, of stays
// views, measured by the script of the site or estimated (see analytics.PageCount).
var pageHeads = []string{
	"site", "path", "views", "visitors", "entries", "exits", "entry_visitors", "bounced", "seconds", "stays",
	"measured",
}

func pageRows(pages []analytics.PageCount) [][]string {
	return rowsOf(pages, func(page analytics.PageCount) []any {
		return []any{
			page.Site, page.Path, page.Views, page.Visitors, page.Entries, page.Exits, page.EntryVisitors,
			page.Bounced, page.Seconds, page.Stays, page.Measured,
		}
	})
}

func countRows(counts []analytics.Count) [][]string {
	return rowsOf(counts, func(count analytics.Count) []any { return []any{count.Name, count.Views} })
}

// rowsOf makes a row of cells of each item.
func rowsOf[T any](items []T, cells func(T) []any) [][]string {
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		values := cells(item)
		row := make([]string, len(values))
		for i, value := range values {
			switch value := value.(type) {
			case int:
				row[i] = strconv.Itoa(value)
			case bool:
				row[i] = strconv.FormatBool(value)
			case string:
				row[i] = safeCell(value)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// safeCell is a text as a cell of a spreadsheet keeps it as text: one that begins as a formula with an apostrophe
// before it (an utm_campaign of an address may be anything).
func safeCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}

// errNoList: a CSV of the statistics needs a list it knows.
var errNoList = errors.New("unknown list (?list=days, pages, entries, exits, events, goals, not_found, sources, " +
	"campaigns, devices or sites)")

// writeCSV answers with a list of the report as CSV, named after the site ("" every one), the list and the days.
func writeCSV(w http.ResponseWriter, report *analytics.Report, siteName, list string) {
	format, ok := csvLists[list]
	if !ok {
		writeErr(w, http.StatusBadRequest, errNoList)
		return
	}
	name := "statistics-" + strings.Join(slices.DeleteFunc([]string{siteName, list, report.From, report.To},
		func(part string) bool { return part == "" }), "-") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte{0xef, 0xbb, 0xbf}) // the byte order mark of UTF-8
	out := csv.NewWriter(w)
	_ = out.Write(format.heads)
	_ = out.WriteAll(format.rows(report)) // flushes
}
