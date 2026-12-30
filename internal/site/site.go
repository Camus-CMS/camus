// Package site implements multisite: which site answers for a host (or X-Forwarded-Host), and the translation between
// public paths and resource paths. The sites are defined in the site store, one YAML file per site under /site-store in
// the virtual file system (see store.go): administrators manage them in the editorial UI, and anything from outside (an
// operator, a script) may write the files as well. The site store is published with everything else, so a release
// carries the sites it was made with.
package site

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/mail"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
)

// The library (see docs/DAM.md): an area of the virtual file system that every site can use, built like the root of a
// site but without hosts and without a theme. Its files are referenced as "lib:/media/logo.svg" from the sites, and
// inside the library itself "ref:/" points into it; the live server delivers them under /lib/… of every site. The
// registry keeps it as a site of its own (see Registry.Library): what works on the files of a site (the media list,
// metadata, uploads, the link check) works on it as well. It is no site of the store: Sites and Site leave it out, and
// no site can be called like it.
const (
	LibraryName = "library"  // its name in the addresses of the API and the UI (/_camus/api/sites/library/media)
	LibraryDir  = "/library" // its root in the virtual file system, a mount of its own
	LibraryPath = "/lib"     // the public path its files are delivered under, on every site
)

// Site is a website: its hosts and its root in the virtual file system.
type Site struct {
	Name string
	// Title is what the site is called ("Das Blog"): in the editorial UI, such as the selector of the sites, and
	// towards its visitors, on its pages, in its feeds and e-mails, unless its theme settings name it otherwise there
	// (see render.Env.SiteTitle). Empty: the title its theme settings give it, else its name (see
	// theme.SiteConfig.Title).
	Title   string
	Hosts   []string // exact or "*.example.org"
	Root    string   // site root in the virtual file system, e.g. /sites/demo
	Default bool     // fallback for an unknown host
	// Timezone is the time zone of the site (IANA name, e.g. "Europe/Berlin"). Times without an offset in
	// models ("2026-10-24T20:00") are read in this zone; the default is UTC.
	Timezone string
	// BaseURL is the public address of the site (e.g. "https://example.org"). It is needed for absolute addresses
	// that appear in calendars (iCal) and structured data (schema.org). It is defined with the site and is
	// not derived from the request: otherwise the cached output would depend on the host.
	BaseURL string
	// LanguageHosts are the further languages with hosts of their own (example.com for en beside example.de), by their
	// codes (see LanguageHost): their pages stay in the folders of the languages and are on their hosts without the
	// folder. Empty: every language is on the hosts of the site, in its folder.
	LanguageHosts map[string]LanguageHost
	// Disabled takes the site off the net without deleting anything: the live server answers its hosts with 404 (and
	// does not hand them to the default site), while the editorial server still shows and previews it.
	Disabled bool
	// Quota is how much the media files of the site may take together ("5GB", see media.ParseSize; empty: the default
	// of the configuration), QuotaBytes the same in bytes.
	Quota      string
	QuotaBytes int64
	// Accessibility is what the check of accessibility of the pages does for the site (see package a11y): "" tells
	// (in the editor, the hints, the dialog of a publish), AccessibilityRequired also rejects a release that adds or
	// changes a page in whose content it finds an error (see publish.AccessibilityError).
	Accessibility string
	// Languages are the languages of the content, as codes (de, en, pt-BR); the first is the default language. Its
	// pages lie in the root of the site, those of every other language in a folder of the root named by its code
	// (/en/…), and their addresses are their paths there. Which page translates which, the pages say themselves (see
	// package translation). Empty: one language, DefaultLanguage.
	Languages []string
	// Fallbacks are, for a language, the languages it falls back to, in order (see fallbacks.go): {fr: [en, de]} shows
	// in French what lacks a French version in English, else in German. A language not named has none.
	Fallbacks map[string][]string
	// AI are the functions of the AI assistance the site uses (ai.Translate, ai.Write, ai.Describe, ai.Focus, ai.Help,
	// ai.Create): only for them do its texts and images go to the AI service, and only when the configuration names
	// one. Empty: for nothing.
	AI []string
	// Plugins are the plugins of the editorial server the site uses, with what it sets for each (see package plugins):
	// only they hear of its releases, and only their actions are offered for it. Empty: none.
	Plugins Plugins
	// ExpectTranslations are the folders of the default language (content paths; "/" is the whole site) whose pages
	// should have a version in every further language: the hints of the editorial UI name the pages there that lack
	// one (see admin/hints_api.go). Empty: no page needs one.
	ExpectTranslations []string
	// Registration: how visitors get an account of the site (see package visitor). Empty: only by invitation of a
	// publisher; RegistrationOpen: they register themselves and sign in once they confirmed their address;
	// RegistrationApproval: they register themselves, and a publisher approves the account before it signs in.
	Registration string
	// RegistrationNotify are the addresses told of every registration (approval: that one waits).
	RegistrationNotify []string
	// SignIn names the services of the configuration (visitors.providers) visitors may sign in through on the site
	// besides their password, such as google.
	SignIn []string
	// Managers and Editors are the people of the site on the editorial server. While both name nobody, the site is
	// open: every editor works in it, and the publishers publish it. Otherwise only they and the administrators see
	// it at all (see Admits): its editors work in it as editors, its managers also publish it (see Publishes); the
	// roles editor and publisher of everybody else count for nothing there.
	Managers authz.People
	Editors  authz.People
	// Parts are the folders, pages and files of the site with people of their own, by their paths relative to its root
	// (such as /careers, /imprint.yaml or /media/logo.svg): what lies in such a part only its people change, besides
	// those who run the site and the managers of the folders around it, and only its managers publish it (see Changes,
	// PublishesAt). Everybody the site admits sees it; its people the site admits as well. Empty: no part has people
	// of its own.
	Parts map[string]PartPeople
	// Goals are what the visitors of the site are to do, which the visitor statistics count (see Goal): how many
	// visitors reached each of them. Empty: none.
	Goals []Goal
	// AnalyticsScript is how the site has the script of the visitor statistics, which the live servers put into its
	// pages and which tells how long a page was shown and which links to other sites were followed (see package
	// analytics): ScriptConsent, ScriptTool or ScriptAlways. Empty: none, the default.
	AnalyticsScript string
	// AnalyticsConsent is what the question of the script (ScriptConsent) says in the languages of the site: the page
	// on privacy it links to, and its own words (see ConsentOf). Empty: the words of the language packs, no link.
	AnalyticsConsent map[string]Consent
	// FunctionsPrefix is the path below which the live server answers the visitors of the site with its functions
	// (accounts, subscriptions, the script of the statistics, the feeds of the channels, the routes of the plugins),
	// such as /_site/; no page of the site can lie there (see functions.go). Empty: DefaultFunctionsPrefix, /-/.
	FunctionsPrefix string
	// BlockAICrawlers: the robots.txt the site makes (see render.Env.robots) asks the crawlers that collect texts and
	// images for training AI models (render.AICrawlers) to read nothing of it, while search engines read on. A request
	// in the file, which a crawler may ignore; a robots.txt of the site's own replaces it.
	BlockAICrawlers bool
	// Comments are the settings of the comments of the visitors below its pages (see Comments). Nil: it takes none.
	Comments *Comments

	loc   *time.Location
	parts map[string]PartPeople // Parts by their paths in lower case (see normalizeParts)
}

// The roles of the editorial server that decide over an open site (the roles of package admin).
const (
	rolePublisher = "publisher"
	roleAdmin     = "admin"
	// roleModerator moderates the comments of the visitors of the sites that admit them (see Moderates).
	roleModerator = "moderator"
)

// Restricted says whether the site has people of its own (see Managers): then only they work in it.
func (s *Site) Restricted() bool { return s != nil && (!s.Managers.Empty() || !s.Editors.Empty()) }

// Admits says whether who sees the site on the editorial server and works in it: everybody where it is open (the
// editorial server asks the role editor of all), else its managers, its editors, the people of its parts (see
// Parts) and the administrators; with an API token limited to some sites, only where it is one of them (see
// authz.Principal.Sites). Where in it they change something, Changes says.
func (s *Site) Admits(who *authz.Principal) bool {
	switch {
	case !who.Reaches(s.Name):
		return false
	case !s.Restricted() || who.Has(roleAdmin):
		return true
	}
	return s.Managers.Includes(who) || s.Editors.Includes(who) || s.inParts(who)
}

// Publishes says whether who has the rights of a publisher for the site: the role publisher where it is open, else
// its managers and the administrators; with an API token limited to some sites, only where it is one of them. What lies
// in a part with people of its own only its managers publish besides (see PublishesAt).
func (s *Site) Publishes(who *authz.Principal) bool {
	switch {
	case !who.Reaches(s.Name):
		return false
	case !s.Restricted():
		return who.Has(rolePublisher)
	}
	return who.Has(roleAdmin) || s.Managers.Includes(who)
}

// What the check of accessibility does for a site (see Site.Accessibility): it tells, the default, or it is required.
const (
	AccessibilityHints    = "hints"
	AccessibilityRequired = "required"
)

// RequiresAccessibility says whether a release that adds or changes a page of the site with an error of accessibility
// in its content is rejected.
func (s *Site) RequiresAccessibility() bool {
	return s != nil && s.Accessibility == AccessibilityRequired
}

// The ways of registering (see Site.Registration).
const (
	RegistrationOpen     = "open"
	RegistrationApproval = "approval"
)

// DefaultLanguage is the language of a site that names none: the one the texts the core shows visitors are written in
// (see render.NotFoundPage).
const DefaultLanguage = "en"

var languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

// Language is the default language of the site: the first of its languages, the language of the pages in its root.
func (s *Site) Language() string {
	if s == nil || len(s.Languages) == 0 {
		return DefaultLanguage
	}
	return s.Languages[0]
}

// TitleOrName is what the site is called where its theme settings do not say it: its title, else its name.
func (s *Site) TitleOrName() string { return cmp.Or(strings.TrimSpace(s.Title), s.Name) }

// UsesAI says whether the site uses the AI assistance for a function (see AI).
func (s *Site) UsesAI(function string) bool { return s != nil && slices.Contains(s.AI, function) }

// Plugins are the plugins a site uses, by their name in the configuration, with the settings of the site for each.
type Plugins map[string]map[string]string

// Clone copies the plugins, their settings included.
func (p Plugins) Clone() Plugins {
	if p == nil {
		return nil
	}
	out := make(Plugins, len(p))
	for name, settings := range p {
		out[name] = maps.Clone(settings)
		if out[name] == nil {
			out[name] = map[string]string{}
		}
	}
	return out
}

// UsesPlugin says whether the site uses the plugin name, and with what settings.
func (s *Site) UsesPlugin(name string) (map[string]string, bool) {
	if s == nil {
		return nil, false
	}
	settings, ok := s.Plugins[name]
	return settings, ok
}

var (
	pluginNameRe    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	pluginSettingRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// maxPluginSetting is the longest value of a setting for a plugin.
const maxPluginSetting = 4096

// checkPlugins checks the names of the plugins and of their settings (which plugins there are, the configuration of
// the server says: one it does not name is left alone).
func (s *Site) checkPlugins() error {
	for name, settings := range s.Plugins {
		if !pluginNameRe.MatchString(name) {
			return fmt.Errorf("plugins: %q is no name for a plugin (small letters, digits and -)", name)
		}
		for key, value := range settings {
			if !pluginSettingRe.MatchString(key) {
				return fmt.Errorf("plugins.%s: %q is no name for a setting (small letters, digits and _)", name, key)
			}
			if len(value) > maxPluginSetting {
				return fmt.Errorf("plugins.%s.%s: longer than %d bytes", name, key, maxPluginSetting)
			}
		}
	}
	return nil
}

// Multilingual says whether the site has pages in more than one language.
func (s *Site) Multilingual() bool { return s != nil && len(s.Languages) > 1 }

// IsLanguageFolder says whether name, a folder directly in the root of the site, holds the pages of a further language.
func (s *Site) IsLanguageFolder(name string) bool {
	return s.Multilingual() && slices.Contains(s.Languages[1:], name)
}

// LanguageOf is the language of a path of the site (a content path such as /en/program, or the path of a file
// relative to the root): that of the folder of a further language it lies in, the default language otherwise.
func (s *Site) LanguageOf(sitePath string) string {
	first, _, _ := strings.Cut(strings.TrimPrefix(sitePath, "/"), "/")
	if s.IsLanguageFolder(first) {
		return first
	}
	return s.Language()
}

// LanguageRoot is the content path of the folder of a language: "/" for the default language, "/en" for English.
func (s *Site) LanguageRoot(lang string) string {
	if s.IsLanguageFolder(lang) {
		return "/" + lang
	}
	return "/"
}

// ExpectsTranslations says whether the page or folder at contentPath, of the default language, should have a version in
// every further language (see ExpectTranslations).
func (s *Site) ExpectsTranslations(contentPath string) bool {
	if !s.Multilingual() || s.LanguageOf(contentPath) != s.Language() {
		return false
	}
	for _, folder := range s.ExpectTranslations {
		if folder == "/" || contentPath == folder || strings.HasPrefix(contentPath, folder+"/") {
			return true
		}
	}
	return false
}

// IsLibrary says whether the site is the library (see LibraryDir).
func (s *Site) IsLibrary() bool { return s != nil && s.Root == LibraryDir }

// Location returns the time zone of the site (UTC if none is set).
func (s *Site) Location() *time.Location {
	if s == nil || s.loc == nil {
		return time.UTC
	}
	return s.loc
}

// Day is the day t falls on in the time zone of the site (2026-11-30).
func (s *Site) Day(t time.Time) string { return t.In(s.Location()).Format(time.DateOnly) }

// BaseHost is the host name of BaseURL, in lower case and without a port; "" for a site without one.
func (s *Site) BaseHost() string {
	if s == nil || s.BaseURL == "" {
		return ""
	}
	return HostOf(s.BaseURL)
}

// Candidates returns the possible resource paths for a public
// content path ("/news/a" -> /root/news/a.yaml, /root/news/a/index.yaml).
func (s *Site) Candidates(contentPath string) []string {
	resourcePath, err := resource.Clean(contentPath)
	if err != nil {
		return nil
	}
	if resourcePath == "/" {
		return []string{path.Join(s.Root, "index.yaml")}
	}
	return []string{path.Join(s.Root, resourcePath+".yaml"), path.Join(s.Root, resourcePath, "index.yaml")}
}

// PublicPath is the inverse: resource path -> public path.
func (s *Site) PublicPath(resPath string) (string, bool) {
	relativePath, ok := s.rel(resPath)
	if !ok {
		return "", false
	}
	switch {
	case strings.HasSuffix(relativePath, ".yaml"):
		relativePath = strings.TrimSuffix(relativePath, ".yaml")
	case strings.HasSuffix(relativePath, ".yml"):
		relativePath = strings.TrimSuffix(relativePath, ".yml")
	default:
		return "", false
	}
	if path.Base(relativePath) == "index" {
		relativePath = path.Dir(relativePath)
	}
	if relativePath == "." || relativePath == "" {
		relativePath = "/"
	}
	return relativePath, true
}

// Rel returns the path relative to the site root (with a leading "/").
func (s *Site) rel(resPath string) (string, bool) {
	if s.Root == "/" {
		return resPath, true
	}
	if resPath == s.Root {
		return "/", true
	}
	if strings.HasPrefix(resPath, s.Root+"/") {
		return resPath[len(s.Root):], true
	}
	return "", false
}

// Rel returns resPath relative to the root of the site, and whether it lies in the site.
func (s *Site) Rel(resPath string) (string, bool) { return s.rel(resPath) }

type wildcard struct {
	suffix string // ".example.org"
	site   *Site
	lang   string // a further language whose hosts these are (see Site.LanguageHosts); "" for those of the site
}

// Problem is something in the definition of a site that cannot be used as it is: the site, or the part of it, is left
// out (see Build).
type Problem struct {
	Site    string `json:"site"`
	Message string `json:"message"`
}

func (p Problem) String() string { return "site " + p.Site + ": " + p.Message }

// Registry finds the site of a host or of a resource path.
type Registry struct {
	sites    []*Site
	library  *Site
	exact    map[string]*Site
	langs    map[string]string // the further languages of the exact hosts that are theirs (see Site.LanguageHosts)
	wild     []wildcard
	def      *Site
	problems []Problem

	// TrustForwardedHost: only evaluate X-Forwarded-Host if a trusted
	// gateway/ingress sits in front that sets or overwrites the header.
	TrustForwardedHost bool
}

// Provider gives the sites that apply right now: a Registry is its own, a Watcher has those of the site store as it is
// now.
type Provider interface {
	Registry() *Registry
}

// Registry makes a fixed registry a Provider.
func (r *Registry) Registry() *Registry { return r }

// NewRegistry is Build for sites that must all be right (tests, and a definition about to be saved): the first problem
// is an error.
func NewRegistry(sites []Site, trustForwarded bool) (*Registry, error) {
	r := Build(sites, trustForwarded)
	if len(r.problems) > 0 {
		return nil, errors.New(r.problems[0].String())
	}
	return r, nil
}

// Build validates the sites and builds the lookup from host name to site: exact hosts, "*.example.org" wildcards, and
// the default site that answers for unknown hosts. Every site needs a valid name and root (a folder under /sites), and
// a base_url, if given, must be a plain http(s) address. Build never fails: the site store can be written from outside,
// and one wrong file must not take the other sites down. What does not fit is left out and reported in Problems: a site
// with an invalid name, root, time zone or base_url, or with the root of a site before it; a host that a site before it
// has already; a second default site; a base_url whose host leads to another site (see checkBaseURLs). "Before" is the
// order of sites (the store: by name). The result is read-only and safe for concurrent use.
func Build(sites []Site, trustForwarded bool) *Registry {
	registry := &Registry{
		exact:              map[string]*Site{},
		langs:              map[string]string{},
		library:            &Site{Name: LibraryName, Root: LibraryDir},
		TrustForwardedHost: trustForwarded,
	}
	roots := map[string]string{}
	for i := range sites {
		site := sites[i]
		if err := site.normalize(); err != nil {
			registry.problems = append(registry.problems, Problem{Site: site.Name, Message: err.Error()})
			continue
		}
		if other, taken := roots[site.Root]; taken {
			registry.problems = append(
				registry.problems,
				Problem{
					Site:    site.Name,
					Message: fmt.Sprintf("the root %s is the one of the site %s", site.Root, other),
				},
			)
			continue
		}
		roots[site.Root] = site.Name
		sp := &site
		var hosts []string
		for _, host := range site.Hosts {
			host = strings.ToLower(strings.TrimSpace(host))
			if host == "" {
				continue
			}
			if !ValidHost(host) {
				registry.problems = append(
					registry.problems,
					Problem{
						Site: site.Name,
						Message: fmt.Sprintf(
							"invalid host %q (a name such as blog.example.org, *.example.org for its subdomains, "+
								"or an IP address; no port)",
							host,
						),
					},
				)
				continue
			}
			if registry.addHost(sp, "", host) {
				hosts = append(hosts, host)
			}
		}
		sp.Hosts = hosts
		registry.addLanguageHosts(sp)
		if site.Default {
			if registry.def != nil {
				registry.problems = append(
					registry.problems,
					Problem{
						Site:    site.Name,
						Message: fmt.Sprintf("only one default site is possible, and it is %s", registry.def.Name),
					},
				)
				sp.Default = false
			} else {
				registry.def = sp
			}
		}
		registry.sites = append(registry.sites, sp)
	}
	registry.checkBaseURLs()
	return registry
}

// checkBaseURLs leaves out a base_url whose host leads to no site or to another one (it is none of the site's hosts,
// and the site is not the default that takes it): its addresses would point elsewhere, and the live server, which
// sends every other host of a site to that of its base_url, would send visitors to the wrong site.
func (r *Registry) checkBaseURLs() {
	for _, contentSite := range r.sites {
		if contentSite.BaseURL == "" {
			continue
		}
		baseHost := contentSite.BaseHost()
		if target, lang, _ := r.resolveHost(baseHost); target != contentSite || lang != "" {
			r.problems = append(r.problems, Problem{
				Site: contentSite.Name,
				Message: fmt.Sprintf(
					"the host of base_url %s is not one of its hosts: add %s to them", contentSite.BaseURL, baseHost,
				),
			})
			contentSite.BaseURL = ""
		}
		r.checkLanguageBaseURLs(contentSite)
	}
}

var (
	nameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	labelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidHost says whether a host can be given to a site: a host name of letters, digits and "-" in labels separated by
// dots (an international one in its xn-- form), the same behind "*." for every subdomain, or an IP address. A port is
// not part of it: a site answers on every port.
func ValidHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	host = strings.TrimPrefix(host, "*.")
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !labelRe.MatchString(label) {
			return false
		}
	}
	return true
}

// ValidName says whether a name can name a site: lower-case letters, digits, "-" and "_", starting with a letter or a
// digit, at most 63 characters, and not the name of the library (LibraryName). The name is the file name in the site
// store, a part of addresses (/_camus/preview/<site>/) and the default folder.
func ValidName(name string) bool { return nameRe.MatchString(name) && name != LibraryName }

// NameProblem says what is wrong with the name of a site ("" when nothing is).
func NameProblem(name string) string {
	switch {
	case name == LibraryName:
		return fmt.Sprintf("the name %q is reserved for the library", name)
	case !ValidName(name):
		return fmt.Sprintf("invalid name %q (a-z, 0-9, - and _, starting with a letter or a digit)", name)
	}
	return ""
}

// normalize checks a site and brings it into the form the registry keeps (cleaned root, loaded time zone, base_url
// without a slash at the end).
func (s *Site) normalize() error {
	if problem := NameProblem(s.Name); problem != "" {
		return errors.New(problem)
	}
	root, err := resource.Clean(s.Root)
	if err != nil || s.Root == "" || !strings.HasPrefix(root, SitesDir+"/") {
		return fmt.Errorf("invalid root %q (a folder under %s, e.g. %s/%s)", s.Root, SitesDir, SitesDir, s.Name)
	}
	s.Root = root
	if s.Timezone != "" {
		if s.loc, err = time.LoadLocation(s.Timezone); err != nil {
			return fmt.Errorf("invalid timezone %q (IANA name expected, e.g. Europe/Berlin)", s.Timezone)
		}
	}
	if s.QuotaBytes, err = media.ParseSize(s.Quota); err != nil {
		return fmt.Errorf("invalid quota %q (e.g. 500MB or 5GB)", s.Quota)
	}
	seen := map[string]bool{}
	for _, lang := range s.Languages {
		if !languageRe.MatchString(lang) {
			return fmt.Errorf("invalid language %q (a code such as de, en or pt-BR)", lang)
		}
		if seen[lang] {
			return fmt.Errorf("the language %s is named twice", lang)
		}
		seen[lang] = true
	}
	for i, function := range s.AI {
		if !slices.Contains(ai.Functions, function) {
			return fmt.Errorf("invalid ai %q (%s)", function, strings.Join(ai.Functions, ", "))
		}
		if slices.Contains(s.AI[:i], function) {
			return fmt.Errorf("ai: %s is named twice", function)
		}
	}
	if err := s.checkPlugins(); err != nil {
		return err
	}
	if err := s.normalizeExpected(); err != nil {
		return err
	}
	if err := s.normalizeRegistration(); err != nil {
		return err
	}
	if err := s.normalizeComments(); err != nil {
		return err
	}
	switch s.Accessibility {
	case "", AccessibilityHints:
		s.Accessibility = "" // the default, which a definition need not name
	case AccessibilityRequired:
	default:
		return fmt.Errorf("invalid accessibility %q (hints or required)", s.Accessibility)
	}
	if err := NormalizeGoals(s.Goals); err != nil {
		return err
	}
	if err := s.normalizeScript(); err != nil {
		return err
	}
	if err := s.normalizeParts(); err != nil {
		return err
	}
	if err := s.normalizeFunctions(); err != nil {
		return err
	}
	if s.BaseURL, err = normalBaseURL(s.BaseURL); err != nil {
		return fmt.Errorf("invalid base_url %q (e.g. https://example.org)", s.BaseURL)
	}
	if err := s.normalizeFallbacks(); err != nil {
		return err
	}
	return s.normalizeLanguageHosts()
}

// providerName is the name of a service visitors sign in through (see auth.NewProvider).
var providerName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// normalizeRegistration checks the way of registering, the addresses told of it and the services to sign in through.
func (s *Site) normalizeRegistration() error {
	switch s.Registration {
	case "", RegistrationOpen, RegistrationApproval:
	default:
		return fmt.Errorf("invalid registration %q (open or approval; empty: by invitation only)", s.Registration)
	}
	if s.Registration != "" && s.BaseURL == "" {
		return errors.New("registration needs the public address of the site (base_url) for the links of its e-mails")
	}
	if len(s.RegistrationNotify) > 0 && s.Registration == "" {
		return errors.New("registration_notify needs registration (open or approval)")
	}
	for i, name := range s.SignIn {
		if !providerName.MatchString(name) || slices.Contains(s.SignIn[:i], name) {
			return fmt.Errorf("invalid service %q in sign_in (the name of one of visitors.providers, once)", name)
		}
	}
	for _, address := range s.RegistrationNotify {
		if parsed, err := mail.ParseAddress(address); err != nil || parsed.Address != address || parsed.Name != "" {
			return fmt.Errorf("invalid address %q in registration_notify (e.g. office@example.org)", address)
		}
	}
	return nil
}

// normalizeExpected checks the folders of ExpectTranslations and writes them clean ("/events/" is "/events").
func (s *Site) normalizeExpected() error {
	if len(s.ExpectTranslations) > 0 && !s.Multilingual() {
		return errors.New("expect_translations needs a further language (languages)")
	}
	seen := map[string]bool{}
	for i, folder := range s.ExpectTranslations {
		cleaned, err := resource.Clean(folder)
		if err != nil || !strings.HasPrefix(folder, "/") {
			return fmt.Errorf(
				"invalid folder %q in expect_translations (a folder of the site, such as / or /events)", folder)
		}
		if s.LanguageOf(cleaned) != s.Language() {
			return fmt.Errorf("%s in expect_translations lies in the folder of a further language: name the folder of "+
				"the default language", cleaned)
		}
		if seen[cleaned] {
			return fmt.Errorf("the folder %s is named twice in expect_translations", cleaned)
		}
		seen[cleaned] = true
		s.ExpectTranslations[i] = cleaned
	}
	return nil
}

// Problems lists what Build had to leave out.
func (r *Registry) Problems() []Problem { return append([]Problem{}, r.problems...) }

// Site returns the site of that name, or nil.
func (r *Registry) Site(name string) *Site {
	for _, s := range r.sites {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Sites returns the sites in their order (read from the store: the default site first, then by name). The library is
// none of them.
func (r *Registry) Sites() []*Site { return r.sites }

// Library returns the library (see LibraryDir). It is there whether or not the virtual file system mounts it: without a
// mount it holds nothing.
func (r *Registry) Library() *Site { return r.library }

// Resolve determines the site from Host / X-Forwarded-Host.
func (r *Registry) Resolve(req *http.Request) *Site {
	contentSite, _ := r.ResolveExplicit(req)
	return contentSite
}

// RequestHost is the host name a request was sent to, in lower case and without a port: the Host header, or
// X-Forwarded-Host if a trusted gateway sets it (TrustForwardedHost).
func (r *Registry) RequestHost(req *http.Request) string {
	host := req.Host
	if r.TrustForwardedHost {
		if xf := req.Header.Get("X-Forwarded-Host"); xf != "" {
			host, _, _ = strings.Cut(xf, ",")
		}
	}
	return normalizeHost(host)
}

// ResolveExplicit like Resolve; explicit says whether the host is explicitly assigned to a site
// (false: only the default site applies for unknown hosts, or there is no site).
func (r *Registry) ResolveExplicit(req *http.Request) (contentSite *Site, explicit bool) {
	contentSite, _, explicit = r.resolveHost(r.RequestHost(req))
	return contentSite, explicit
}

// ResolveLanguage is ResolveExplicit with the further language whose hosts the host is one of (see
// Site.LanguageHosts): its requests ask for the pages in the folder of the language. "" for a host of the site.
func (r *Registry) ResolveLanguage(req *http.Request) (contentSite *Site, lang string, explicit bool) {
	return r.resolveHost(r.RequestHost(req))
}

// resolveHost finds the site of a host name (lower case, without a port), see ResolveLanguage.
func (r *Registry) resolveHost(host string) (contentSite *Site, lang string, explicit bool) {
	if s, ok := r.exact[host]; ok {
		return s, r.langs[host], true
	}
	for _, w := range r.wild {
		if strings.HasSuffix(host, w.suffix) {
			return w.site, w.lang, true
		}
	}
	return r.def, "", false
}

// Names says whether a site names host in its hosts (any case, without a port): not one behind "*.", nor one the
// default site takes because no other site has it.
func (r *Registry) Names(host string) bool {
	_, ok := r.exact[normalizeHost(host)]
	return ok
}

// ForResource assigns a resource path to the site with the longest matching root, or to the library.
func (r *Registry) ForResource(resourcePath string) *Site {
	if r.library.IsLibrary() {
		if _, ok := r.library.rel(resourcePath); ok {
			return r.library
		}
	}
	var best *Site
	for _, s := range r.sites {
		if _, ok := s.rel(resourcePath); !ok {
			continue
		}
		if best == nil || len(s.Root) > len(best.Root) {
			best = s
		}
	}
	return best
}

func normalizeHost(hash string) string {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hh, _, err := net.SplitHostPort(hash); err == nil {
		hash = hh
	}
	return strings.TrimSuffix(strings.TrimPrefix(hash, "["), "]")
}
