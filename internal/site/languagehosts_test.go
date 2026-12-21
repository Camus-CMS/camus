package site

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// lindenhain is a site in German, English and French whose English pages are on hosts of their own.
func lindenhain() Site {
	return Site{
		Name: "lindenhain", Root: "/sites/lindenhain", Hosts: []string{"lindenhain.example", "www.lindenhain.example"},
		BaseURL: "https://lindenhain.example/", Languages: []string{"de", "en", "fr"},
		LanguageHosts: map[string]LanguageHost{
			"en": {Hosts: []string{"Lindenhain-en.example", "www.lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example/"},
		},
	}
}

func TestAHostOfALanguageLeadsToItsFolder(t *testing.T) {
	reg, err := NewRegistry([]Site{lindenhain()}, false)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"lindenhain.example": "", "www.lindenhain.example": "", "lindenhain-en.example": "en", "WWW.lindenhain-en.example:8443": "en",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		contentSite, lang, explicit := reg.ResolveLanguage(r)
		if contentSite == nil || contentSite.Name != "lindenhain" || lang != want || !explicit {
			t.Errorf("%s: %v %q %v, want the site and %q", host, contentSite, lang, explicit, want)
		}
	}
	contentSite := reg.Site("lindenhain")
	if got := contentSite.LanguageHosts["en"]; got.BaseURL != "https://lindenhain-en.example" || got.Hosts[0] != "lindenhain-en.example" {
		t.Errorf("the hosts are kept in their form: %+v", got)
	}
	for _, tc := range []struct{ lang, path, want string }{
		{"en", "/", "/en"},
		{"en", "/about", "/en/about"},
		{"", "/about", "/about"},
	} {
		if got := contentSite.HostPath(tc.lang, tc.path); got != tc.want {
			t.Errorf("HostPath(%q, %q) = %q, want %q", tc.lang, tc.path, got, tc.want)
		}
		if got := contentSite.OnHost(tc.lang, tc.want); got != tc.path {
			t.Errorf("OnHost(%q, %q) = %q, want %q", tc.lang, tc.want, got, tc.path)
		}
	}
	if got := contentSite.OnHost("en", "/media/a.jpg"); got != "/media/a.jpg" {
		t.Errorf("a file outside the folder: %q", got)
	}
}

// A page links a page that the same hosts serve at its path, without the folder of a language with hosts of its own,
// and every other at its address on the hosts that serve it.
func TestTheAddressesOfThePagesOfALanguageWithHostsOfItsOwn(t *testing.T) {
	reg, err := NewRegistry([]Site{lindenhain()}, false)
	if err != nil {
		t.Fatal(err)
	}
	contentSite := reg.Site("lindenhain")
	cases := []struct{ path, from, want string }{
		{"/about", "de", "/about"},
		{"/fr/apropos", "de", "/fr/apropos"},
		{"/en/about", "de", "https://lindenhain-en.example/about"},
		{"/en", "de", "https://lindenhain-en.example/"},
		{"/en/about", "en", "/about"},
		{"/en", "en", "/"},
		{"/en/about#team", "en", "/about#team"},
		{"/en?page=2", "en", "/?page=2"},
		{"/en#top", "de", "https://lindenhain-en.example/#top"},
		{"/english", "de", "/english"},
		{"/about", "en", "https://lindenhain.example/about"},
		{"/", "en", "https://lindenhain.example/"},
		{"/fr/apropos", "en", "https://lindenhain.example/fr/apropos"},
		{"/fr/apropos", "fr", "/fr/apropos"},
		{"/en/about", "fr", "https://lindenhain-en.example/about"},
		{"https://elsewhere.example/x", "en", "https://elsewhere.example/x"},
	}
	for _, c := range cases {
		if got := contentSite.Address(c.path, c.from); got != c.want {
			t.Errorf("Address(%q, %s) = %q, want %q", c.path, c.from, got, c.want)
		}
	}
	for path, want := range map[string]string{
		"/media/a.jpg": "/media/a.jpg", "/en/program.pdf": "/program.pdf", "/program.pdf": "/program.pdf",
	} {
		if got := contentSite.FileAddress(path, "en"); got != want {
			t.Errorf("FileAddress(%q, en) = %q, want %q", path, got, want)
		}
	}
	if got := contentSite.FileAddress("/en/program.pdf", "de"); got != "https://lindenhain-en.example/program.pdf" {
		t.Errorf("a file in the folder of the language, from another host: %q", got)
	}
	for path, want := range map[string]string{
		"/":          "https://lindenhain.example/",
		"/about":     "https://lindenhain.example/about",
		"/fr":        "https://lindenhain.example/fr",
		"/en":        "https://lindenhain-en.example/",
		"/en/about":  "https://lindenhain-en.example/about",
		"/media/a.j": "https://lindenhain.example/media/a.j",
	} {
		if got := contentSite.URL(path); got != want {
			t.Errorf("URL(%q) = %q, want %q", path, got, want)
		}
	}
	if contentSite.HostLanguage("fr") != "de" || contentSite.HostLanguage("en") != "en" ||
		contentSite.BaseURLOf("fr") != "https://lindenhain.example" {
		t.Error("the hosts of a language without its own are those of the site")
	}
	plain := &Site{Name: "plain", Root: "/sites/plain", Languages: []string{"de", "en"}}
	if got := plain.Address("/en/about", "de"); got != "/en/about" || plain.HasLanguageHosts() {
		t.Errorf("a site without language hosts: %q", got)
	}
}

func TestWrongLanguageHosts(t *testing.T) {
	broken := func(change func(*Site)) Site {
		s := lindenhain()
		change(&s)
		return s
	}
	for want, wrong := range map[string]Site{
		"no further language": broken(func(s *Site) {
			s.LanguageHosts = map[string]LanguageHost{"de": {Hosts: []string{"x.example"}, BaseURL: "https://x.example"}}
		}),
		"needs the public address": broken(func(s *Site) { s.BaseURL = "" }),
		"no host": broken(func(s *Site) {
			s.LanguageHosts = map[string]LanguageHost{"en": {BaseURL: "https://lindenhain-en.example"}}
		}),
		"invalid host": broken(func(s *Site) {
			s.LanguageHosts = map[string]LanguageHost{"en": {Hosts: []string{"x.example:80"}, BaseURL: "https://x.example"}}
		}),
		"invalid base_url": broken(func(s *Site) {
			s.LanguageHosts = map[string]LanguageHost{"en": {Hosts: []string{"x.example"}, BaseURL: "x.example"}}
		}),
	} {
		reg := Build([]Site{wrong}, false)
		if reg.Site("lindenhain") != nil || !strings.Contains(fmt.Sprint(reg.Problems()), want) {
			t.Errorf("%s: the site is left out and the problem named: %v", want, reg.Problems())
		}
	}

	// A base_url that leads to no host of its language leaves the language on the hosts of the site, as does a
	// language whose hosts another site has.
	other := Site{Name: "other", Root: "/sites/other", Hosts: []string{"lindenhain-en.example"}}
	elsewhere := broken(func(s *Site) {
		s.LanguageHosts["fr"] = LanguageHost{Hosts: []string{"lindenhain-fr.example"}, BaseURL: "https://www.lindenhain-fr.example"}
	})
	reg := Build([]Site{other, elsewhere}, false)
	contentSite := reg.Site("lindenhain")
	if contentSite == nil || contentSite.HasLanguageHosts() {
		t.Fatalf("both languages are left out: %+v", contentSite)
	}
	problems := fmt.Sprint(reg.Problems())
	for _, want := range []string{
		"the host lindenhain-en.example belongs to the site other already", "add www.lindenhain-fr.example to them",
		"add lindenhain-en.example to them",
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("%q is not named: %s", want, problems)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "lindenhain-fr.example"
	if got, _, _ := reg.ResolveLanguage(r); got != nil {
		t.Errorf("the hosts of a language left out lead nowhere: %v", got)
	}

	// Two languages cannot share a host.
	twice := broken(func(s *Site) {
		s.LanguageHosts["fr"] = LanguageHost{Hosts: []string{"lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example"}
	})
	reg = Build([]Site{twice}, false)
	if !strings.Contains(fmt.Sprint(reg.Problems()), "belongs to the language en of the site lindenhain") {
		t.Errorf("the host of two languages: %v", reg.Problems())
	}
}

func TestADefinitionKeepsTheLanguageHosts(t *testing.T) {
	def, err := ParseDefinition([]byte("languages: [de, en]\nbase_url: https://lindenhain.example\nhosts: [lindenhain.example]\n" +
		"language_hosts:\n  en: {hosts: [lindenhain-en.example], base_url: https://lindenhain-en.example}\n"))
	if err != nil {
		t.Fatal(err)
	}
	contentSite := def.Site("lindenhain")
	if contentSite.LanguageHosts["en"].BaseURL != "https://lindenhain-en.example" {
		t.Fatalf("read: %+v", contentSite.LanguageHosts)
	}
	data, err := DefinitionOf(&contentSite).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "language_hosts:\n  en:\n    hosts: [lindenhain-en.example]\n    base_url: https://lindenhain-en.example") {
		t.Errorf("written: %s", data)
	}
}
