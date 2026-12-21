package site

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// LanguageHost is where a further language of a site is on the net when it has an address of its own: hosts of its
// own (example.com beside example.de), and its public address among them. Its pages stay in the folder of the language
// (/en/…); on its hosts they are at their paths there without the folder (example.com/about is /en/about), and the
// files of the site outside the folders of its languages (its media, say) are there as well.
//
//	language_hosts:
//	  en: {hosts: [example.com, www.example.com], base_url: https://example.com}
type LanguageHost struct {
	Hosts   []string `yaml:"hosts,omitempty,flow" json:"hosts"`
	BaseURL string   `yaml:"base_url,omitempty"   json:"base_url"`
}

// normalizeLanguageHosts checks the hosts of the further languages and brings them into the form the registry keeps
// (hosts in lower case, base_url without a slash at the end). Whether a host belongs to another site already, Build
// finds out.
func (s *Site) normalizeLanguageHosts() error {
	if len(s.LanguageHosts) == 0 {
		s.LanguageHosts = nil
		return nil
	}
	if s.BaseURL == "" {
		return errors.New("language_hosts needs the public address of the site (base_url): the pages of the other " +
			"languages link to it")
	}
	out := make(map[string]LanguageHost, len(s.LanguageHosts))
	for lang, address := range s.LanguageHosts {
		if !s.IsLanguageFolder(lang) {
			return fmt.Errorf("language_hosts: %q is no further language of the site (languages, after the first)",
				lang)
		}
		var hosts []string
		for _, host := range address.Hosts {
			host = strings.ToLower(strings.TrimSpace(host))
			if !ValidHost(host) || slices.Contains(hosts, host) {
				return fmt.Errorf("language_hosts.%s: invalid host %q (a name such as example.com, *.example.com, or "+
					"an IP address; no port; each once)", lang, host)
			}
			hosts = append(hosts, host)
		}
		if len(hosts) == 0 {
			return fmt.Errorf("language_hosts.%s: no host", lang)
		}
		base, err := normalBaseURL(address.BaseURL)
		if err != nil || base == "" {
			return fmt.Errorf("language_hosts.%s: invalid base_url %q (the address of the language, e.g. "+
				"https://example.com)", lang, address.BaseURL)
		}
		out[lang] = LanguageHost{Hosts: hosts, BaseURL: base}
	}
	s.LanguageHosts = out
	return nil
}

// normalBaseURL checks a public address (a plain http(s) address without query and fragment) and writes it without a
// slash at the end; "" stays "".
func normalBaseURL(address string) (string, error) {
	if address == "" {
		return "", nil
	}
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" ||
		u.Fragment != "" {
		return "", fmt.Errorf("invalid address %q", address)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// HasLanguageHosts says whether a further language of the site has hosts of its own.
func (s *Site) HasLanguageHosts() bool { return s != nil && len(s.LanguageHosts) > 0 }

// HostLanguage is the language whose hosts serve the pages of lang: lang itself where it has hosts of its own, the
// default language (the hosts of the site) for every other.
func (s *Site) HostLanguage(lang string) string {
	if _, own := s.LanguageHosts[lang]; own {
		return lang
	}
	return s.Language()
}

// BaseURLOf is the public address of the hosts that serve the pages of lang (see HostLanguage).
func (s *Site) BaseURLOf(lang string) string {
	if address, own := s.LanguageHosts[lang]; own {
		return address.BaseURL
	}
	return s.BaseURL
}

// Served says which hosts serve a path of the site (a page, a file; with or without escapes): the language whose
// hosts they are (see HostLanguage), and the path there: without the folder of a language with hosts of its own.
func (s *Site) Served(sitePath string) (lang, address string) {
	if first, rest, ok := languageFolder(sitePath); ok && s.IsLanguageFolder(first) {
		if _, own := s.LanguageHosts[first]; own {
			return first, rest
		}
	}
	return s.Language(), sitePath
}

// languageFolder splits a path of the site ("/en/about?x=1") into its first folder ("en") and the rest as a path
// ("/about?x=1"; "/" for the folder itself, also before a query or a fragment).
func languageFolder(sitePath string) (first, rest string, ok bool) {
	inner, absolute := strings.CutPrefix(sitePath, "/")
	if !absolute {
		return "", "", false
	}
	end := strings.IndexAny(inner, "/?#")
	if end < 0 {
		return inner, "/", true
	}
	return inner[:end], "/" + strings.TrimPrefix(inner[end:], "/"), true
}

// Address is the address of a page of the site in a link of a page in the language from: its path where the same
// hosts serve both (without the folder of a language with hosts of its own), else its absolute address on the hosts
// that serve it. A site without language hosts links every page at its path.
func (s *Site) Address(sitePath, from string) string {
	if !s.HasLanguageHosts() || !strings.HasPrefix(sitePath, "/") {
		return sitePath
	}
	lang, address := s.Served(sitePath)
	if lang == s.HostLanguage(from) {
		return address
	}
	return s.BaseURLOf(lang) + address
}

// FileAddress is Address for a file of the site: one outside the folders of its languages is served by every host of
// the site, and keeps its path.
func (s *Site) FileAddress(sitePath, from string) string {
	first, _, _ := strings.Cut(strings.TrimPrefix(sitePath, "/"), "/")
	if !s.IsLanguageFolder(first) {
		return sitePath
	}
	return s.Address(sitePath, from)
}

// URL is the absolute address of a path of the site on the net (a page, a file; with or without escapes): on the hosts
// of the language that serve it (see Address); "" for a site without base_url.
func (s *Site) URL(sitePath string) string {
	if s.BaseURL == "" {
		return ""
	}
	lang, address := s.Served(sitePath)
	return s.BaseURLOf(lang) + address
}

// HostPath is the path of the site that a request on the hosts of a further language asks for (see LanguageHost): the
// path within the folder of the language. "" for lang: the path as it is.
func (s *Site) HostPath(lang, requestPath string) string {
	if lang == "" {
		return requestPath
	}
	if requestPath == "/" {
		return "/" + lang
	}
	return "/" + lang + requestPath
}

// OnHost is the inverse of HostPath: the path a request on the hosts of lang uses for a path of the site, without the
// folder of the language; a path outside it (a file the hosts share) as it is.
func (s *Site) OnHost(lang, sitePath string) string {
	if lang == "" {
		return sitePath
	}
	if sitePath == "/"+lang {
		return "/"
	}
	if rest, ok := strings.CutPrefix(sitePath, "/"+lang+"/"); ok {
		return "/" + rest
	}
	return sitePath
}

// cloneLanguageHosts is a copy of the language hosts of a site; nil for none.
func cloneLanguageHosts(in map[string]LanguageHost) map[string]LanguageHost {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]LanguageHost, len(in))
	for lang, address := range in {
		out[lang] = LanguageHost{Hosts: slices.Clone(address.Hosts), BaseURL: address.BaseURL}
	}
	return out
}

// addHost gives a host (valid, in lower case) to a site, or to a further language of it: false, with a problem, when
// another site or language has it already.
func (r *Registry) addHost(contentSite *Site, lang, host string) bool {
	if suffix, ok := strings.CutPrefix(host, "*"); ok {
		r.wild = append(r.wild, wildcard{suffix: suffix, site: contentSite, lang: lang})
		return true
	}
	if other, dup := r.exact[host]; dup {
		owner := "the site " + other.Name
		if otherLang := r.langs[host]; otherLang != "" {
			owner = fmt.Sprintf("the language %s of the site %s", otherLang, other.Name)
		}
		r.problems = append(r.problems, Problem{
			Site: contentSite.Name, Message: fmt.Sprintf("the host %s belongs to %s already", host, owner),
		})
		return false
	}
	r.exact[host] = contentSite
	if lang != "" {
		r.langs[host] = lang
	}
	return true
}

// addLanguageHosts gives the hosts of the further languages of a site to them (normalize has checked them): a language
// keeps those no other site or language has.
func (r *Registry) addLanguageHosts(contentSite *Site) {
	for _, lang := range slices.Sorted(maps.Keys(contentSite.LanguageHosts)) {
		address := contentSite.LanguageHosts[lang]
		var hosts []string
		for _, host := range address.Hosts {
			if r.addHost(contentSite, lang, host) {
				hosts = append(hosts, host)
			}
		}
		address.Hosts = hosts
		contentSite.LanguageHosts[lang] = address
	}
}

// checkLanguageBaseURLs leaves out a further language whose base_url leads to no host of it, and every one of a site
// without a base_url of its own (see checkBaseURLs): their links would point elsewhere. Its hosts lead nowhere then.
func (r *Registry) checkLanguageBaseURLs(contentSite *Site) {
	for _, lang := range slices.Sorted(maps.Keys(contentSite.LanguageHosts)) {
		address := contentSite.LanguageHosts[lang]
		var message string
		baseHost := HostOf(address.BaseURL)
		if contentSite.BaseURL == "" {
			message = fmt.Sprintf("language_hosts.%s needs the base_url of the site", lang)
		} else if target, targetLang, _ := r.resolveHost(baseHost); target != contentSite || targetLang != lang {
			message = fmt.Sprintf("the host of language_hosts.%s.base_url %s is not one of its hosts: add %s to "+
				"them", lang, address.BaseURL, baseHost)
		}
		if message == "" {
			continue
		}
		r.problems = append(r.problems, Problem{Site: contentSite.Name, Message: message})
		r.dropLanguageHosts(contentSite, lang)
	}
}

// dropLanguageHosts takes the hosts of a further language away from it, and the language from the language hosts.
func (r *Registry) dropLanguageHosts(contentSite *Site, lang string) {
	for host, hostLang := range r.langs {
		if hostLang == lang && r.exact[host] == contentSite {
			delete(r.exact, host)
			delete(r.langs, host)
		}
	}
	r.wild = slices.DeleteFunc(r.wild, func(w wildcard) bool { return w.site == contentSite && w.lang == lang })
	delete(contentSite.LanguageHosts, lang)
	if len(contentSite.LanguageHosts) == 0 {
		contentSite.LanguageHosts = nil
	}
}

// HostOf is the host name of an address, in lower case and without a port; "" for none.
func HostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
