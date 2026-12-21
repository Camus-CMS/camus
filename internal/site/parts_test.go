package site

import (
	"errors"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
)

// partRegistry is an open site and a closed one, each with folders with people of their own: /legal of the open site
// with its managers and editors, /legal/contracts within it with editors alone; /careers of the closed site.
func partRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry([]Site{
		{
			Name: "open", Hosts: []string{"open.test"}, Root: "/sites/open", Default: true,
			Parts: map[string]PartPeople{
				"/legal":           {Managers: authz.People{Users: []string{"lena"}}, Editors: authz.People{Groups: []string{"legal"}}},
				"/legal/contracts": {Editors: authz.People{Users: []string{"carl"}}},
			},
		},
		{
			Name: "closed", Hosts: []string{"closed.test"}, Root: "/sites/closed",
			Managers: authz.People{Users: []string{"mara"}},
			Editors:  authz.People{Groups: []string{"editors"}},
			Parts: map[string]PartPeople{
				"/careers/": {Managers: authz.People{Users: []string{"hanna"}}, Editors: authz.People{Roles: []string{"hr"}}},
			},
		},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

var (
	lena   = &authz.Principal{User: "lena", Roles: []string{"editor"}}
	luis   = &authz.Principal{User: "luis", Roles: []string{"editor"}, Groups: []string{"legal"}}
	carl   = &authz.Principal{User: "carl", Roles: []string{"editor"}}
	mara   = &authz.Principal{User: "mara", Roles: []string{"editor"}}
	emil   = &authz.Principal{User: "emil", Roles: []string{"editor"}, Groups: []string{"editors"}}
	hanna  = &authz.Principal{User: "hanna", Roles: []string{"editor"}}
	henrik = &authz.Principal{User: "henrik", Roles: []string{"editor", "hr"}}
	paul   = &authz.Principal{User: "paul", Roles: []string{"editor", "publisher"}}
	root   = &authz.Principal{User: "root", Roles: []string{"admin"}}
)

func TestAFolderWithPeopleOfItsOwnIsChangedByThemAlone(t *testing.T) {
	reg := partRegistry(t)
	open, closed := reg.Site("open"), reg.Site("closed")
	if open.Restricted() || !reflectParts(closed, "/careers") || !reflectParts(open, "/legal", "/legal/contracts") {
		t.Fatalf("the parts: open %v, closed %v", open.PartPaths(), closed.PartPaths())
	}
	type rights struct{ changes, publishes bool }
	for _, check := range []struct {
		site *Site
		path string
		want map[*authz.Principal]rights
	}{
		// outside every folder of the open site: every editor changes it, the publishers publish it
		{open, "/sites/open/about.yaml", map[*authz.Principal]rights{
			lena: {true, false}, luis: {true, false}, carl: {true, false}, paul: {true, true}, root: {true, true},
		}},
		// in /legal: its people change it, its managers publish it; the role publisher counts for nothing there
		{open, "/sites/open/legal/imprint.yaml", map[*authz.Principal]rights{
			lena: {true, true}, luis: {true, false}, carl: {false, false}, paul: {false, false}, root: {true, true},
		}},
		{open, "/sites/open/LEGAL/Imprint.yaml", map[*authz.Principal]rights{ // a disk may not tell the case
			luis: {true, false}, paul: {false, false},
		}},
		{open, "/sites/open/legal", map[*authz.Principal]rights{luis: {true, false}, paul: {false, false}}},
		{open, "/sites/open/legalese/x.yaml", map[*authz.Principal]rights{paul: {true, true}}},
		// in /legal/contracts: its editors, and the managers of /legal around it; not the editors of /legal
		{open, "/sites/open/legal/contracts/nda.yaml", map[*authz.Principal]rights{
			lena: {true, true}, luis: {false, false}, carl: {true, false}, paul: {false, false}, root: {true, true},
		}},
		// the closed site: its managers run all of it, its editors work outside /careers
		{closed, "/sites/closed/index.yaml", map[*authz.Principal]rights{
			mara: {true, true}, emil: {true, false}, hanna: {false, false}, henrik: {false, false},
			paul: {false, false}, root: {true, true},
		}},
		{closed, "/sites/closed/careers/jobs/cook.yaml", map[*authz.Principal]rights{
			mara: {true, true}, emil: {false, false}, hanna: {true, true}, henrik: {true, false},
			paul: {false, false}, root: {true, true},
		}},
		{closed, "/sites/open/index.yaml", map[*authz.Principal]rights{root: {false, false}}}, // not in the site
	} {
		for who, want := range check.want {
			got := rights{check.site.Changes(who, check.path), check.site.PublishesAt(who, check.path)}
			if got != want {
				t.Errorf("%s %s: %+v, want %+v", who.User, check.path, got, want)
			}
		}
	}
	// the people of a folder of the closed site see the site; the others still do not
	for who, want := range map[*authz.Principal]bool{hanna: true, henrik: true, emil: true, paul: false, lena: false} {
		if got := closed.Admits(who); got != want {
			t.Errorf("closed admits %s: %v, want %v", who.User, got, want)
		}
	}
	if !closed.PublishesSome(hanna) || closed.Publishes(hanna) || closed.PublishesSome(henrik) ||
		!open.PublishesSome(lena) || open.PublishesSome(luis) {
		t.Error("the managers of a folder publish some of the site, not all of it")
	}
	if !open.ManagesPart(lena, "/legal/contracts") || open.ManagesPart(carl, "/legal/contracts") ||
		open.ManagesPart(lena, "/about") {
		t.Error("the managers of a folder manage the folders in it")
	}
	// a token limited to the closed site does nothing in the open one
	limited := &authz.Principal{User: "lena", Roles: []string{"editor"}, Sites: []string{"closed"}}
	if open.PublishesAt(limited, "/sites/open/legal/x.yaml") || open.PublishesSome(limited) ||
		open.Changes(limited, "/sites/open/legal/x.yaml") {
		t.Error("a token limited to another site")
	}
}

func reflectParts(s *Site, want ...string) bool {
	return strings.Join(s.PartPaths(), ",") == strings.Join(want, ",")
}

func TestTheRegistryBarsAndWithholdsThePartsOfOthers(t *testing.T) {
	reg := partRegistry(t)
	for _, check := range []struct {
		who  *authz.Principal
		path string
		want error
	}{
		{paul, "/sites/open/legal/imprint.yaml", authz.ErrPartPeople},
		{luis, "/sites/open/legal/imprint.yaml", nil},
		{luis, "/sites/open/legal/contracts/nda.yaml", authz.ErrPartPeople},
		{hanna, "/sites/closed/index.yaml", authz.ErrPartPeople}, // the closed site admits her for /careers alone
		{hanna, "/sites/closed/careers/index.yaml", nil},
		{paul, "/sites/closed/careers/index.yaml", nil}, // he does not see the site: it hides it (see Hides)
		{paul, "/library/logo.svg", nil},
		{paul, "/site-store/open.yaml", nil},
		{nil, "/sites/open/legal/imprint.yaml", nil}, // the server itself
		{
			&authz.Principal{User: "paul", Roles: []string{"editor"}, Sites: []string{"open"}}, "/library/logo.svg",
			authz.ErrOutsideSites,
		},
	} {
		if got := reg.Bars(check.who, check.path); !errors.Is(got, check.want) || (got == nil) != (check.want == nil) {
			t.Errorf("%v %s: %v, want %v", check.who, check.path, got, check.want)
		}
	}
	if !errors.Is(authz.ErrPartPeople, authz.ErrForbidden) {
		t.Error("ErrPartPeople is no ErrForbidden")
	}

	type want struct{ publishesPath, withholds, publishable bool }
	for _, check := range []struct {
		who  *authz.Principal
		path string
		want want
	}{
		{paul, "/sites/open/about.yaml", want{true, false, true}},
		{paul, "/sites/open", want{true, true, true}}, // the site holds /legal, which is not his
		{paul, "/sites/open/legal", want{false, true, false}},
		{paul, "/", want{true, true, true}},
		{lena, "/sites/open", want{false, true, true}}, // she publishes /legal in it, and nothing else
		{lena, "/sites/open/legal", want{true, false, true}},
		{lena, "/sites", want{false, true, true}},
		{luis, "/sites/open", want{false, true, false}},
		{hanna, "/sites/closed", want{false, true, true}},
		{mara, "/sites/closed", want{true, false, true}},
		{root, "/", want{true, false, true}},
	} {
		got := want{
			reg.PublishesPath(check.who, check.path), reg.Withholds(check.who, check.path),
			reg.Publishable(check.who, check.path),
		}
		if got != check.want {
			t.Errorf("%s %s: %+v, want %+v", check.who.User, check.path, got, check.want)
		}
	}
	for who, publishes := range map[*authz.Principal]bool{lena: true, hanna: true, luis: false, henrik: false} {
		if reg.PublishesAny(who) != publishes {
			t.Errorf("%s publishes anything: %v", who.User, !publishes)
		}
	}
}

func TestThePartsOfASiteAreChecked(t *testing.T) {
	people := PartPeople{Editors: authz.People{Users: []string{"carl"}}}
	for parts, want := range map[*map[string]PartPeople]string{
		{"careers": people}:                           `parts: invalid part "careers"`,
		{"/../x": people}:                             `parts: invalid part "/../x"`,
		{"/": people}:                                 "parts: / is the site itself",
		{"/careers": {}}:                              "parts: /careers names nobody",
		{"/careers": people, "/Careers": people}:      "parts: /careers is named twice",
		{"/media/_meta/logo.svg.yaml": people}:        "parts: /media/_meta/logo.svg.yaml holds metadata",
		{"/media/_META": people}:                      "parts: /media/_META holds metadata",
		{"/imprint.yaml": people, "/a/b.svg": people}: "",
	} {
		_, err := NewRegistry([]Site{{Name: "x", Root: "/sites/x", Parts: *parts}}, false)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%v: %v, want %q", *parts, err, want)
		}
	}

	// the definition keeps them, cleaned
	def, err := ParseDefinition([]byte("parts:\n  /careers/: {managers: {users: [hanna, ' hanna']}, editors: {roles: [hr]}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewRegistry([]Site{def.Site("x")}, false)
	if err != nil {
		t.Fatal(err)
	}
	built := reg.Site("x")
	if got := built.Parts["/careers"]; len(got.Managers.Users) != 1 || got.Editors.Roles[0] != "hr" {
		t.Fatalf("the parts of the site: %+v", built.Parts)
	}
	data, err := DefinitionOf(built).Marshal()
	if err != nil || !strings.Contains(string(data), "parts:\n  /careers:\n    managers:\n      users: [hanna]\n") {
		t.Errorf("the definition written: %v\n%s", err, data)
	}
	if _, err := ParseDefinition([]byte("parts:\n  /careers: {publishers: {users: [x]}}\n")); err == nil {
		t.Error("an unknown key of a part")
	}
}

// A page and a file with people of their own: only they change them, the metadata of the file too, and only their
// managers publish them; what lies beside them stays open. A page in a folder with people of its own has its own
// editors in place of those of the folder; the managers of the folder keep it.
func TestAPageOrAFileWithPeopleOfItsOwnIsChangedByThemAlone(t *testing.T) {
	reg, err := NewRegistry([]Site{{
		Name: "open", Hosts: []string{"open.test"}, Root: "/sites/open", Default: true,
		Parts: map[string]PartPeople{
			"/imprint.yaml":   {Editors: authz.People{Users: []string{"carl"}}},
			"/media/Logo.svg": {Managers: authz.People{Users: []string{"lena"}}},
			"/legal": {
				Managers: authz.People{Users: []string{"lena"}}, Editors: authz.People{Groups: []string{"legal"}},
			},
			"/legal/contract.yaml": {Editors: authz.People{Users: []string{"carl"}}},
		},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	open := reg.Site("open")
	type rights struct{ changes, publishes bool }
	for path, want := range map[string]map[*authz.Principal]rights{
		"/sites/open/imprint.yaml": {
			carl: {true, false}, paul: {false, false}, lena: {false, false}, root: {true, true},
		},
		"/sites/open/imprint-old.yaml":          {carl: {true, false}, paul: {true, true}},
		"/sites/open/media/logo.svg":            {lena: {true, true}, paul: {false, false}},
		"/sites/open/media/_meta/logo.svg.yaml": {lena: {true, true}, paul: {false, false}}, // its metadata
		"/sites/open/media/_meta/_folder.yaml":  {lena: {true, false}, paul: {true, true}},  // those of the folder
		"/sites/open/media/other.svg":           {lena: {true, false}, paul: {true, true}},
		"/sites/open/legal/contract.yaml":       {carl: {true, false}, luis: {false, false}, lena: {true, true}},
		"/sites/open/legal/other.yaml":          {carl: {false, false}, luis: {true, false}, lena: {true, true}},
	} {
		for who, rights := range want {
			if got := open.Changes(who, path); got != rights.changes {
				t.Errorf("%s changes %s: %v", who.User, path, got)
			}
			if got := open.PublishesAt(who, path); got != rights.publishes {
				t.Errorf("%s publishes %s: %v", who.User, path, got)
			}
		}
	}
	if err := reg.Bars(paul, "/sites/open/media/_meta/logo.svg.yaml"); !errors.Is(err, authz.ErrPartPeople) {
		t.Errorf("paul writes the metadata of the logo: %v", err)
	}
	if !reg.Withholds(paul, "/sites/open/media") || reg.Withholds(lena, "/sites/open/media/logo.svg") {
		t.Error("what holds the logo is not all paul's to publish")
	}

	// what goes along when a path moves, and the part at a path
	for rel, want := range map[string]string{
		"/legal": "/legal,/legal/contract.yaml", "/imprint.yaml": "/imprint.yaml", "/media": "/media/Logo.svg",
		"/med": "", "/": "/imprint.yaml,/legal,/legal/contract.yaml,/media/Logo.svg",
	} {
		if got := strings.Join(open.PartsWithin(rel), ","); got != want {
			t.Errorf("parts within %s: %s, want %s", rel, got, want)
		}
	}
	if part, people := open.PartAt("/MEDIA/logo.svg"); part != "/media/Logo.svg" || !people.Managers.Includes(lena) {
		t.Errorf("the part at /MEDIA/logo.svg: %q %+v", part, people)
	}
	if part, _ := open.PartAt("/media"); part != "" {
		t.Errorf("a part at /media: %q", part)
	}
}

// A hidden part: on the editorial server only its people see it (its readers without changing it), those who run the
// site and the managers of the parts around it; for everybody else it is not there, nor what holds it all of theirs.
func TestAHiddenPartIsSeenByItsPeopleAlone(t *testing.T) {
	rita := &authz.Principal{User: "rita", Roles: []string{"editor"}}
	reg, err := NewRegistry([]Site{{
		Name: "open", Hosts: []string{"open.test"}, Root: "/sites/open", Default: true,
		Parts: map[string]PartPeople{
			"/board": {
				Managers: authz.People{Users: []string{"lena"}}, Editors: authz.People{Groups: []string{"legal"}},
				Readers: authz.People{Users: []string{"rita"}}, Hidden: true,
			},
			"/board/salaries.yaml": {Editors: authz.People{Users: []string{"carl"}}, Hidden: true},
			"/news":                {Editors: authz.People{Users: []string{"emil"}}},
		},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	open := reg.Site("open")
	type sight struct{ sees, changes bool }
	for target, want := range map[string]map[*authz.Principal]sight{
		"/sites/open/about.yaml":  {paul: {true, true}, rita: {true, true}},
		"/sites/open/news/a.yaml": {paul: {true, false}, emil: {true, true}},
		"/sites/open/board/minutes.yaml": {
			lena: {true, true}, luis: {true, true}, rita: {true, false}, carl: {false, false}, paul: {false, false},
			root: {true, true}, nil: {true, false},
		},
		"/sites/open/board":        {rita: {true, false}, paul: {false, false}},
		"/sites/open/Board/x.yaml": {paul: {false, false}}, // a disk may not tell the case
		"/sites/open/board/salaries.yaml": {
			lena: {true, true}, luis: {false, false}, rita: {false, false}, carl: {false, false}, root: {true, true},
		},
	} {
		for who, want := range want {
			got := sight{open.Sees(who, target), who != nil && open.Changes(who, target)}
			if got != want {
				t.Errorf("%v %s: %+v, want %+v", who, target, got, want)
			}
			if reg.Unseen(who, target) == want.sees || reg.Hides(who, target) == want.sees {
				t.Errorf("%v %s: unseen %v, hidden %v", who, target, reg.Unseen(who, target), reg.Hides(who, target))
			}
		}
	}

	// what holds a hidden part, who does not see all of it
	for _, check := range []struct {
		who      *authz.Principal
		path     string
		conceals bool
	}{
		{paul, "/", true},
		{paul, "/sites", true},
		{paul, "/sites/open", true},
		{paul, "/sites/open/news", false},
		{luis, "/sites/open", true},
		{luis, "/sites/open/board", true},
		{lena, "/sites/open", false},
		{root, "/", false},
		{paul, "/library", false},
	} {
		if got := reg.Conceals(check.who, check.path); got != check.conceals {
			t.Errorf("%s conceals %s: %v", check.who.User, check.path, got)
		}
		if reg.ConcealsSites(check.who, check.path) {
			t.Errorf("%s: %s conceals a site", check.who.User, check.path)
		}
	}

	// an address of the site, and what a render was made for
	for address, want := range map[string]bool{"/board/minutes": false, "/board": false, "/about": true, "/": true} {
		if got := open.SeesAddress(paul, address); got != want {
			t.Errorf("paul sees %s: %v", address, got)
		}
	}
	for who, want := range map[*authz.Principal]string{
		paul: "hidden:", luis: "hidden:/board", lena: "hidden:/board,/board/salaries.yaml",
	} {
		if got := open.SeenHidden(who); got != want {
			t.Errorf("%s has seen %q, want %q", who.User, got, want)
		}
	}
	if got := partRegistry(t).Site("open").SeenHidden(paul); got != "" {
		t.Errorf("a site without hidden parts: %q", got)
	}

	// readers only where the part is hidden, and the definition keeps both
	_, err = NewRegistry([]Site{{Name: "x", Root: "/sites/x", Parts: map[string]PartPeople{
		"/board": {Readers: authz.People{Users: []string{"rita"}}},
	}}}, false)
	if err == nil || !strings.Contains(err.Error(), "parts: /board names readers, but is not hidden") {
		t.Errorf("readers of a part that is not hidden: %v", err)
	}
	data, err := DefinitionOf(open).Marshal()
	if err != nil || !strings.Contains(string(data), "    readers:\n      users: [rita]\n    hidden: true\n") {
		t.Errorf("the definition written: %v\n%s", err, data)
	}
}
