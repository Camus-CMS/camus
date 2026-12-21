package admin

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/analytics"
)

// A list of the statistics as CSV has its heads first and every row, begins with the byte order mark of UTF-8, and
// keeps a text that begins as a formula as text.
func TestTheStatisticsAsCSV(t *testing.T) {
	report := &analytics.Report{
		From: "2026-11-01", To: "2026-11-07",
		Campaigns: []analytics.Count{{Name: "=HYPERLINK(\"x\")", Views: 3}, {Name: "autumn", Views: 1}},
		Pages: []analytics.PageCount{{
			Site: "blog", Path: "/a", Views: 4, Visitors: 3, Entries: 2, Exits: 1, EntryVisitors: 2, Bounced: 1,
			Seconds: 42, Stays: 2,
		}},
	}
	w := httptest.NewRecorder()
	writeCSV(w, report, "blog", "campaigns")
	if got := w.Body.String(); got != "\xef\xbb\xbfcampaign,views\n\"'=HYPERLINK(\"\"x\"\")\",3\nautumn,1\n" {
		t.Errorf("the campaigns: %q", got)
	}
	if got := w.Header().Get("Content-Disposition"); got != `attachment; filename="statistics-blog-campaigns-2026-11-01-2026-11-07.csv"` {
		t.Errorf("the name: %s", got)
	}
	w = httptest.NewRecorder()
	writeCSV(w, report, "", "pages")
	if got := w.Body.String(); !strings.HasSuffix(got, "site,path,views,visitors,entries,exits,entry_visitors,"+
		"bounced,seconds,stays,measured\nblog,/a,4,3,2,1,2,1,42,2,false\n") {
		t.Errorf("the pages: %q", got)
	}
	w = httptest.NewRecorder()
	writeCSV(w, report, "", "nonsense")
	if w.Code != 400 {
		t.Errorf("an unknown list: %d", w.Code)
	}
}
