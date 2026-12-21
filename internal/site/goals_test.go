package site

import "testing"

// A goal of links to other sites names a host, or a host with a path, written as the statistics count a link
// (without the scheme, "www." and a slash at the end); a host alone takes every link to it, a path ending in "*" every
// one below it.
func TestAGoalOfLinksToOtherSites(t *testing.T) {
	goals := []Goal{
		{Name: "Shop", Event: EventOutbound, Path: "https://www.Shop.example.org/"},
		{Name: "Tickets", Event: EventOutbound, Path: "example.org/tickets/*"},
		{Name: "Press", Event: EventOutbound, Path: "press.example.org/2026/report"},
		{Name: "Anywhere", Event: EventOutbound},
		{Name: "Everything", Event: EventOutbound, Path: "example.net/*"},
	}
	if err := NormalizeGoals(goals); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"shop.example.org", "example.org/tickets/*", "press.example.org/2026/report", "",
		"example.net",
	} {
		if goals[i].Path != want {
			t.Errorf("%s: %q, want %q", goals[i].Name, goals[i].Path, want)
		}
	}
	for _, test := range []struct {
		goal    int
		at      string
		reached bool
	}{
		{0, "shop.example.org", true},
		{0, "shop.example.org/cart", true},
		{0, "shop.example.org.evil.test", false},
		{0, "shop.example.organic.test/x", false},
		{1, "example.org/tickets/2026", true},
		{1, "example.org/tickets", false},
		{1, "example.org/ticketshop", false},
		{2, "press.example.org/2026/report", true},
		{2, "press.example.org/2026/report/more", false},
		{3, "anything.example", true},
		{4, "example.net", true},
		{4, "example.net/a/b", true},
	} {
		if got := goals[test.goal].Reached(EventOutbound, test.at); got != test.reached {
			t.Errorf("%s at %s: %v", goals[test.goal].Name, test.at, got)
		}
	}
	if goals[0].Reached(EventDownload, "shop.example.org") {
		t.Error("another event reaches a goal of links")
	}
	for _, wrong := range []string{
		"/shop", "*.example.org", "exa*mple.org", "example.org?x=1", "ftp://example.org",
		"not a host",
	} {
		if err := NormalizeGoals([]Goal{{Name: "Wrong", Event: EventOutbound, Path: wrong}}); err == nil {
			t.Errorf("%q is taken", wrong)
		}
	}
}
