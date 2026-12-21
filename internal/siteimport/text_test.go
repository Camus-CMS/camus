package siteimport

import (
	"strings"
	"testing"
)

// linkSite is a site of a test whose links all lead where they point, and that has no media.
type linkSite struct{ notes []string }

func (s *linkSite) Target(href string) string              { return href }
func (s *linkSite) Media(string, int) (string, bool)       { return "", false }
func (s *linkSite) Described(string) (alt, caption string) { return "", "" }
func (s *linkSite) Own(string) bool                        { return false }
func (s *linkSite) IsImageLink(string) bool                { return false }
func (s *linkSite) TitleFile(string, string)               {}
func (s *linkSite) Note(reason string)                     { s.notes = append(s.notes, reason) }

func TestLinksBesideANoBreakSpaceStayLinks(t *testing.T) {
	site := &linkSite{}
	body, _ := Convert(`<p>Read&nbsp;<a href="https://example.org/guide">the guide</a>&nbsp;and `+
		`<a href="https://example.org/faq">the questions</a>.</p>`, site)
	for _, link := range []string{"[the guide](https://example.org/guide)", "[the questions](https://example.org/faq)"} {
		if !strings.Contains(body, link) {
			t.Errorf("lacks %s: %q", link, body)
		}
	}
	if len(site.notes) > 0 {
		t.Errorf("notes: %v", site.notes)
	}
}

// The HTML of an item is converted up to 16 MB (here 32 bytes), the rest left out and named: content that inserts
// other content could make a page of gigabytes from a small export.
func TestAnItemIsMadeOfSixteenMegabytesAtMost(t *testing.T) {
	converted := maxConverted
	maxConverted = 32
	t.Cleanup(func() { maxConverted = converted })
	site := &linkSite{}
	converting := NewConverter(site)
	converting.HTML("<p>First paragraph</p>")
	converting.HTML("<p>Second paragraph</p>")
	converting.HTML("<p>Third paragraph</p>")
	body, _ := converting.Fields()
	if !strings.Contains(body, "First paragraph") || strings.Contains(body, "Third") || len(body) > 32 {
		t.Errorf("the body: %q", body)
	}
	if len(site.notes) != 2 || !strings.Contains(site.notes[0], "larger than 0 MB: the rest was left out") {
		t.Errorf("the notes: %q", site.notes)
	}
}
