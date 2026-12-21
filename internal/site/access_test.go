package site

import (
	"context"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
)

func accessRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry([]Site{
		{Name: "open", Hosts: []string{"open.test"}, Root: "/sites/open", Default: true},
		{
			Name: "closed", Hosts: []string{"closed.test"}, Root: "/sites/closed",
			Managers: authz.People{Users: []string{"mara"}},
			Editors:  authz.People{Groups: []string{"editors"}, Roles: []string{"trainee"}},
		},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestASiteWithPeopleOfItsOwnAdmitsThemAlone(t *testing.T) {
	reg := accessRegistry(t)
	open, closed := reg.Site("open"), reg.Site("closed")
	var (
		mara    = &authz.Principal{User: "mara", Roles: []string{"editor"}}
		emil    = &authz.Principal{User: "emil", Roles: []string{"editor"}, Groups: []string{"editors"}}
		pia     = &authz.Principal{User: "pia", Roles: []string{"editor", "trainee"}}
		paul    = &authz.Principal{User: "paul", Roles: []string{"editor", "publisher"}}
		root    = &authz.Principal{User: "root", Roles: []string{"admin"}}
		nothing *authz.Principal
	)
	if open.Restricted() || !closed.Restricted() {
		t.Errorf("restricted: open %v, closed %v", open.Restricted(), closed.Restricted())
	}
	for _, who := range []*authz.Principal{mara, emil, pia, paul, root, nothing} {
		if !open.Admits(who) {
			t.Errorf("the open site admits everybody, not %v", who)
		}
	}
	for who, want := range map[*authz.Principal]bool{mara: true, emil: true, pia: true, paul: false, root: true} {
		if got := closed.Admits(who); got != want {
			t.Errorf("closed admits %s: %v, want %v", who.User, got, want)
		}
	}
	// the publisher of an open site is whoever has the role (an administrator has every one); on the closed one its
	// managers and the administrators
	for who, want := range map[*authz.Principal]bool{mara: false, paul: true, root: true} {
		if got := open.Publishes(who); got != want {
			t.Errorf("open: %s publishes %v, want %v", who.User, got, want)
		}
	}
	for who, want := range map[*authz.Principal]bool{mara: true, emil: false, paul: false, root: true} {
		if got := closed.Publishes(who); got != want {
			t.Errorf("closed: %s publishes %v, want %v", who.User, got, want)
		}
	}
	// the comments of the visitors: who publishes moderates them, and so does the role moderator, on a site it
	// works in
	var (
		mia  = &authz.Principal{User: "mia", Roles: []string{"moderator"}}
		milo = &authz.Principal{User: "milo", Roles: []string{"moderator"}, Groups: []string{"editors"}}
	)
	for who, want := range map[*authz.Principal]bool{mia: true, emil: false, paul: true, nothing: false} {
		if got := open.Moderates(who); got != want {
			t.Errorf("open: %v moderates %v, want %v", who, got, want)
		}
	}
	for who, want := range map[*authz.Principal]bool{mia: false, milo: true, mara: true, paul: false} {
		if got := closed.Moderates(who); got != want {
			t.Errorf("closed: %s moderates %v, want %v", who.User, got, want)
		}
	}
}

func TestWhatASiteHidesAndWhatConcealsIt(t *testing.T) {
	reg := accessRegistry(t)
	paul := &authz.Principal{User: "paul", Roles: []string{"editor", "publisher"}}
	emil := &authz.Principal{User: "emil", Roles: []string{"editor"}, Groups: []string{"editors"}}
	for resourcePath, want := range map[string]bool{
		"/sites/closed":            true,
		"/sites/closed/index.yaml": true,
		"/site-store/closed.yaml":  true,
		"/sites/open/index.yaml":   false,
		"/site-store/open.yaml":    false,
		"/sites/closedish/x.yaml":  false,
		"/library/logo.svg":        false,
		"/themes/camus/theme.yaml": false,
		"/sites":                   false,
		"/":                        false,
		"../etc":                   false,
	} {
		if got := reg.Hides(paul, resourcePath); got != want {
			t.Errorf("paul: hides %s %v, want %v", resourcePath, got, want)
		}
		if reg.Hides(emil, resourcePath) || reg.Hides(nil, resourcePath) {
			t.Errorf("a member, and the server itself, see %s", resourcePath)
		}
	}
	if hidden := reg.Hidden(paul); len(hidden) != 1 || hidden[0].Name != "closed" {
		t.Errorf("hidden for paul: %v", hidden)
	}
	if len(reg.Hidden(emil)) != 0 {
		t.Error("nothing is hidden for a member")
	}
	for resourcePath, want := range map[string]bool{
		"/":                        true, // all of the working tree
		"/sites":                   true,
		"/site-store":              true,
		"/sites/closed/news":       true,
		"/sites/open":              false,
		"/sites/open/index.yaml":   false,
		"/library":                 false,
		"/themes":                  false,
		"/site-store/open.yaml":    false,
		"/sites/closed/index.yaml": true,
	} {
		if got := reg.Conceals(paul, resourcePath); got != want {
			t.Errorf("paul: conceals %s %v, want %v", resourcePath, got, want)
		}
		if reg.Conceals(emil, resourcePath) {
			t.Errorf("nothing is concealed from a member: %s", resourcePath)
		}
	}
	if !AllSites(WithAllSites(context.Background())) || AllSites(context.Background()) {
		t.Error("WithAllSites")
	}
}

func TestWhatWhoPublishes(t *testing.T) {
	reg := accessRegistry(t)
	mara := &authz.Principal{User: "mara", Roles: []string{"editor"}}                                           // manages closed
	paul := &authz.Principal{User: "paul", Roles: []string{"editor", "publisher"}}                              // publishes open
	emil := &authz.Principal{User: "emil", Roles: []string{"editor", "publisher"}, Groups: []string{"editors"}} // edits closed
	root := &authz.Principal{User: "root", Roles: []string{"admin"}}
	type want struct{ publishes, withholds, publishable bool }
	for who, cases := range map[*authz.Principal]map[string]want{
		mara: {
			"/sites/closed/a.yaml":    {true, false, true},
			"/site-store/closed.yaml": {true, false, true},
			"/sites/open/a.yaml":      {false, true, false},
			"/library/logo.svg":       {false, true, false},
			"/sites":                  {false, true, true}, // it holds the closed site
			"/":                       {false, true, true},
			"/themes":                 {false, true, false},
		},
		paul: {
			"/sites/open/a.yaml":   {true, false, true},
			"/library/logo.svg":    {true, false, true},
			"/sites/closed/a.yaml": {false, true, false},
			"/sites":               {true, true, true},
			"/":                    {true, true, true},
		},
		emil: {
			"/sites/closed/a.yaml": {false, true, false}, // an editor there, the role publisher counts for nothing
			"/sites/open/a.yaml":   {true, false, true},
		},
		root: {"/": {true, false, true}, "/sites/closed/a.yaml": {true, false, true}},
		nil:  {"/": {true, false, true}},
	} {
		for p, w := range cases {
			got := want{reg.PublishesPath(who, p), reg.Withholds(who, p), reg.Publishable(who, p)}
			if got != w {
				t.Errorf("%v %s: got %+v, want %+v", who, p, got, w)
			}
		}
	}
	for who, want := range map[*authz.Principal]bool{
		mara: true, paul: true, root: true, {User: "pia", Roles: []string{"editor", "trainee"}}: false,
	} {
		if got := reg.PublishesAny(who); got != want {
			t.Errorf("%s publishes anything: %v", who.User, got)
		}
	}
}

func TestATokenLimitedToSitesWorksInThemAlone(t *testing.T) {
	reg := accessRegistry(t)
	open, closed := reg.Site("open"), reg.Site("closed")
	var (
		// a token of mara, the manager of the closed site, limited to the open one; one of paul, limited to the
		// closed one he may not see; one of an administrator, limited to the closed one, which has no role admin then
		mara = &authz.Principal{User: "mara", Roles: []string{"editor", "publisher"}, Sites: []string{"open"}}
		paul = &authz.Principal{User: "paul", Roles: []string{"editor", "publisher"}, Sites: []string{"closed"}}
		root = &authz.Principal{User: "root", Roles: []string{"editor"}, Sites: []string{"closed"}}
	)
	if !mara.Limited() || !mara.Reaches("open") || mara.Reaches("closed") || (*authz.Principal)(nil).Limited() {
		t.Error("the limit of a principal")
	}
	for _, check := range []struct {
		who                *authz.Principal
		admitsOpen, closed bool
	}{{mara, true, false}, {paul, false, false}} {
		if open.Admits(check.who) != check.admitsOpen || closed.Admits(check.who) != check.closed {
			t.Errorf("%s: admitted to the open site %v, to the closed one %v", check.who.User, open.Admits(check.who),
				closed.Admits(check.who))
		}
	}
	if !open.Publishes(mara) || closed.Publishes(mara) || open.Publishes(paul) || reg.PublishesAny(paul) ||
		!reg.PublishesAny(mara) {
		t.Error("a limited token publishes in its sites alone")
	}
	for resourcePath, want := range map[string][2]bool{ // hides, bars
		"/sites/open/index.yaml":     {false, false},
		"/site-store/open.yaml":      {false, false},
		"/sites/closed/index.yaml":   {true, false},
		"/site-store/closed.yaml":    {true, false},
		"/site-store/new.yaml":       {false, true},
		"/library/logo.svg":          {false, true},
		"/themes/camus/theme.yaml":   {false, true},
		"/extensions/maps/main.yaml": {false, true},
	} {
		if hides, bars := reg.Hides(mara, resourcePath), reg.Bars(mara, resourcePath) != nil; hides != want[0] ||
			bars != want[1] {
			t.Errorf("%s: hides %v, bars %v; want %v", resourcePath, hides, bars, want)
		}
		if reg.Bars(&authz.Principal{User: "mara", Roles: []string{"editor"}}, resourcePath) != nil ||
			reg.Bars(nil, resourcePath) != nil {
			t.Errorf("%s: barred without a limit", resourcePath)
		}
	}
	if reg.PublishesPath(mara, "/library/logo.svg") || !reg.Conceals(mara, "/") {
		t.Error("a limited token publishes nothing outside its sites, and does not see all of the working tree")
	}
	if !reg.Hides(root, "/sites/open/index.yaml") || !reg.Hides(root, "/sites/closed/index.yaml") {
		t.Error("the token of an administrator limited to the closed site sees it only as one of its people")
	}
}
