package render

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// siteHTML renders the HTML of the pages of a site of files, as a release keeps it, for visitors who see every page.
func siteHTML(t *testing.T, files map[string][]byte) *SiteHTML {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	themes, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	html, err := New(themes, nil, nil).SiteHTML(context.Background(), resource.NewMem(files), reg.Sites()[0],
		func(string, string) bool { return true }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return html
}

// shownAt is the body of the version of the page of the lists that holds at t ("" for none).
func shownAt(page *HTMLPage, number int, t time.Time) string {
	for _, version := range page.Versions {
		if version.Page == number && version.Holds(t) {
			return string(version.Body)
		}
	}
	return ""
}

// The overview of the coming events is rendered once for each state it takes: until the first event begins, until it
// ends, until the second begins, until it ends, and then for good; each page of its lists for as long as it has one.
func TestAnEventOverviewHasAVersionForEachStateItTakes(t *testing.T) {
	from := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	event := func(title string, end time.Time) []byte {
		return ev(title, end.Add(-time.Hour).In(berlin).Format("2006-01-02T15:04"), end.In(berlin).Format("2006-01-02T15:04"))
	}
	html := siteHTML(t, map[string][]byte{
		"/sites/demo/events/index.yaml": []byte("type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n" +
			"  per_page: 1\n"),
		"/sites/demo/events/matinee.yaml": event("Matinee", from.Add(2*time.Hour)),
		"/sites/demo/events/soiree.yaml":  event("Soiree", from.Add(5*time.Hour)),
	})
	page, err := html.Page("/sites/demo/events/index.yaml", from, from.Add(24*time.Hour))
	if err != nil || page == nil {
		t.Fatalf("the overview: %v %v", page, err)
	}
	var names []string
	for _, version := range page.Versions {
		names = append(names, fmt.Sprintf("%d:%s", version.Page, version.Name()))
	}
	want := []string{ // the theme shows an event that runs as such: its start is a state as well
		"1:20261106T090000Z~20261106T100000Z", "1:20261106T100000Z~20261106T110000Z",
		"1:20261106T110000Z~20261106T130000Z", "1:20261106T130000Z~20261106T140000Z", "1:20261106T140000Z~",
		"2:20261106T090000Z~20261106T110000Z",
	}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("the versions: %v, want %v", names, want)
	}
	for _, test := range []struct {
		page        int
		hours       float64
		shows, hide string
	}{
		{1, 0, "Matinee", "Soiree"},
		{2, 1.9, "Soiree", "Matinee"},
		{1, 2, "Soiree", "Matinee"}, // the first one ended: the second is the first of the list
		{2, 2, "", ""},              // the list has no second page any more
		{1, 5, "", "Soiree"},
		{1, 1000, "", "Soiree"},
	} {
		body := shownAt(page, test.page, from.Add(time.Duration(test.hours*float64(time.Hour))))
		if test.shows == "" && test.hide == "" {
			if body != "" {
				t.Errorf("page %d at +%vh: a version %s", test.page, test.hours, body)
			}
			continue
		}
		if body == "" || test.shows != "" && !strings.Contains(body, test.shows) || strings.Contains(body, test.hide) {
			t.Errorf("page %d at +%vh: shows %q, hides %q: %.300s", test.page, test.hours, test.shows, test.hide, body)
		}
	}
}

// A page without time has one version, for good; the pages of the visitors (their forms) are not kept, nor what is
// not there.
func TestWhatTheHTMLOfAReleaseKeeps(t *testing.T) {
	from := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	html := siteHTML(t, map[string][]byte{
		"/sites/demo/index.yaml":     []byte("type: page\ntitle: Start\n"),
		"/sites/demo/subscribe.yaml": []byte("type: subscribe\ntitle: Subscribe\n"),
		"/sites/demo/account.yaml":   []byte("type: account\ntitle: Account\n"),
		"/sites/demo/onward.yaml":    []byte("type: redirect\ntitle: Onward\nfields: {target: ref:/index}\n"),
		"/sites/demo/_private.yaml":  []byte("type: page\ntitle: Private\n"),
	})
	page, err := html.Page("/sites/demo/index.yaml", from, from.Add(time.Hour))
	if err != nil || page == nil || len(page.Versions) != 1 || page.Versions[0].Name() != "20261106T090000Z~" ||
		!strings.Contains(string(page.Versions[0].Body), "Start") {
		t.Fatalf("the home page: %+v %v", page, err)
	}
	for _, resourcePath := range []string{
		"/sites/demo/subscribe.yaml", "/sites/demo/account.yaml", "/sites/demo/onward.yaml", "/sites/demo/missing.yaml",
	} {
		if page, err := html.Page(resourcePath, from, from.Add(time.Hour)); page != nil || err != nil {
			t.Errorf("%s is kept: %+v %v", resourcePath, page, err)
		}
	}
	var walked []string
	if err := html.Pages(func(resourcePath string) bool {
		walked = append(walked, resourcePath)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(walked, " "); strings.Contains(got, "_private") || !strings.Contains(got, "/sites/demo/index.yaml") {
		t.Errorf("the pages: %s", got)
	}
}

func TestTheNameOfAVersion(t *testing.T) {
	from, until := time.Date(2026, 11, 6, 10, 15, 0, 0, time.UTC), time.Date(2026, 11, 24, 19, 0, 0, 0, time.UTC)
	for _, version := range []HTMLVersion{{From: from, Until: until}, {From: from}} {
		gotFrom, gotUntil, err := ParseHTMLVersionName(version.Name())
		if err != nil || !gotFrom.Equal(version.From) || !gotUntil.Equal(version.Until) {
			t.Errorf("%s: %s %s %v", version.Name(), gotFrom, gotUntil, err)
		}
	}
	if name := (&HTMLVersion{From: from, Until: until}).Name(); name != "20261106T101500Z~20261124T190000Z" {
		t.Errorf("the name: %s", name)
	}
	for _, name := range []string{"20261106T101500Z", "yesterday~", "20261106T101500Z~tomorrow"} {
		if _, _, err := ParseHTMLVersionName(name); err == nil {
			t.Errorf("%q is read", name)
		}
	}
}

// A version goes on where the one before shows the same, and replaces the one before where both begin in the same
// second; the one before that then goes on where it shows the same.
func TestVersionsAreJoined(t *testing.T) {
	second := func(n int) time.Time { return time.Date(2026, 11, 6, 10, 0, n, 0, time.UTC) }
	version := func(from, until int, body string) HTMLVersion {
		v := HTMLVersion{Page: 1, From: second(from), Body: []byte(body)}
		if until > 0 {
			v.Until = second(until)
		}
		return v
	}
	var versions []HTMLVersion
	versions = addVersion(versions, version(0, 5, "a"))
	versions = addVersion(versions, version(5, 7, "a"))
	versions = addVersion(versions, version(7, 9, "b"))
	versions = addVersion(versions, version(7, 8, "a")) // the same second: it replaces b, and a goes on
	versions = addVersion(versions, version(8, 0, "c"))
	var got []string
	for _, v := range versions {
		got = append(got, v.Name()+"="+string(v.Body))
	}
	if want := "20261106T100000Z~20261106T100008Z=a 20261106T100008Z~=c"; strings.Join(got, " ") != want {
		t.Errorf("joined: %v, want %s", got, want)
	}
	if next := nextState(second(3), second(3)); !next.Equal(second(3).Add(time.Nanosecond)) {
		t.Errorf("a state that holds up to and including a moment changes right after it: %s", next)
	}
	if next := nextState(time.Time{}, second(3)); !next.IsZero() {
		t.Errorf("for good: %s", next)
	}
}
