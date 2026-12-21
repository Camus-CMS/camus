package site

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
)

// SitesDir is the folder the content of the sites lies in (the root of a site is a folder under it); StoreDir is the
// site store, where the sites are defined: one file per site, named after it. The site store is a mount of its own in
// the editorial server (configured like any other, so an operator can write its files), and it is published like the
// content: a release carries the sites it was made with, the live and the audit server read them from there, and
// rolling back brings back the sites of that time as well.
const (
	SitesDir = "/sites"
	StoreDir = "/site-store"
)

// Definition is the file of a site in the site store, /site-store/<name>.yaml. The name of the site is the name of the
// file, so two sites can never have the same one. Every key is optional:
//
//	title: Das Blog            # what the editorial UI calls the site (see Site.Title); default its name
//	hosts: [blog.example.org, "*.blog.example.org"]
//	default: false             # the site for every host that no site has
//	timezone: Europe/Berlin    # times without an offset in the models are read in it; default UTC
//	base_url: https://blog.example.org
//	language_hosts:            # further languages on hosts of their own (see LanguageHost)
//	  en: {hosts: [blog.example.com], base_url: https://blog.example.com}
//	root: /sites/blog          # the folder of the content; default /sites/<name>
//	disabled: false            # off the net: the live server answers its hosts with 404
//	quota: 5GB                 # how much its media may take together; default media.quota of the configuration
//	accessibility: required    # a release that changes a page with an error of accessibility is rejected
//	                           # (see Site.Accessibility); default hints
//	languages: [de, en]        # the languages of the content, the first the default (see Site.Languages); else [en]
//	fallbacks: {en: [de]}      # what a language lacks comes from these, in order (see Site.Fallbacks); default none
//	ai: [translate, write]     # what its texts and images may go to the AI service for (see Site.AI); default nothing
//	plugins: {cdn: {zone: abc}}  # the plugins of the server it uses, with its settings for each (see Site.Plugins)
//	expect_translations: [/events]  # the folders whose pages should be in every language
//	                                # (see Site.ExpectTranslations)
//	registration: approval     # visitors register: open, or approval by a publisher (see Site.Registration)
//	registration_notify: [office@example.org]  # who is told of every registration
//	sign_in: [google]          # visitors sign in through these services of visitors.providers too (see Site.SignIn)
//	managers: {users: [ada], groups: [blog-team]}  # who runs the site (see Site.Managers)
//	editors: {groups: [blog-writers]}              # who works in it besides them; with either, nobody else sees it
//	parts:                     # folders, pages and files with people of their own, who alone change them
//	  /careers: {managers: {groups: [hr-leads]}, editors: {groups: [hr]}}  # (see Site.Parts)
//	  /imprint.yaml: {editors: {users: [lea]}}
//	goals:                     # what visitors are to do, counted by the visitor statistics (see Goal)
//	  - {name: Tickets, page: /tickets/thanks}
//	  - {name: Program, event: download, path: /program-*.pdf}
//	analytics_script: consent  # the script of the visitor statistics in its pages (see Site.AnalyticsScript)
//	analytics_consent:         # what its question says (see Site.AnalyticsConsent)
//	  en: {privacy: /privacy, question: May we measure how long our pages are read?}
//	functions_prefix: /_site/  # where the live server has its functions on the hosts (see Site.FunctionsPrefix);
//	                           # default /-/
//	block_ai_crawlers: true    # its robots.txt asks the crawlers that collect for AI models to stay away
//	                           # (see Site.BlockAICrawlers)
//	comments:                  # the comments of the visitors below its pages (see Comments)
//	  types: [article]
//	  moderation: first
type Definition struct {
	Title              string                  `yaml:"title,omitempty"               json:"title"`
	Hosts              []string                `yaml:"hosts,omitempty,flow"          json:"hosts"`
	Default            bool                    `yaml:"default,omitempty"             json:"default"`
	Timezone           string                  `yaml:"timezone,omitempty"            json:"timezone"`
	BaseURL            string                  `yaml:"base_url,omitempty"            json:"base_url"`
	LanguageHosts      map[string]LanguageHost `yaml:"language_hosts,omitempty"      json:"language_hosts"`
	Root               string                  `yaml:"root,omitempty"                json:"root,omitempty"`
	Disabled           bool                    `yaml:"disabled,omitempty"            json:"disabled"`
	Quota              string                  `yaml:"quota,omitempty"               json:"quota"`
	Accessibility      string                  `yaml:"accessibility,omitempty"       json:"accessibility"`
	Languages          []string                `yaml:"languages,omitempty,flow"      json:"languages"`
	Fallbacks          map[string][]string     `yaml:"fallbacks,omitempty,flow"      json:"fallbacks"`
	AI                 []string                `yaml:"ai,omitempty,flow"             json:"ai"`
	Plugins            Plugins                 `yaml:"plugins,omitempty"             json:"plugins"`
	ExpectTranslations []string                `yaml:"expect_translations,omitempty,flow" json:"expect_translations"`
	Registration       string                  `yaml:"registration,omitempty"        json:"registration"`
	RegistrationNotify []string                `yaml:"registration_notify,omitempty,flow" json:"registration_notify"`
	SignIn             []string                `yaml:"sign_in,omitempty,flow"        json:"sign_in"`
	Managers           authz.People            `yaml:"managers,omitempty" json:"managers"`
	Editors            authz.People            `yaml:"editors,omitempty"  json:"editors"`
	Parts              map[string]PartPeople   `yaml:"parts,omitempty"   json:"parts"`
	Goals              []Goal                  `yaml:"goals,omitempty"    json:"goals"`
	AnalyticsScript    string                  `yaml:"analytics_script,omitempty" json:"analytics_script"`
	AnalyticsConsent   map[string]Consent      `yaml:"analytics_consent,omitempty" json:"analytics_consent"`
	FunctionsPrefix    string                  `yaml:"functions_prefix,omitempty" json:"functions_prefix"`
	BlockAICrawlers    bool                    `yaml:"block_ai_crawlers,omitempty" json:"block_ai_crawlers"`
	Comments           *Comments               `yaml:"comments,omitempty"   json:"comments"`
}

// DefinitionPath is the file of the site name in the site store.
func DefinitionPath(name string) string { return StoreDir + "/" + name + ".yaml" }

// DefaultRoot is the folder of a site whose definition names none.
func DefaultRoot(name string) string { return SitesDir + "/" + name }

// NameOf returns the site that a file of the site store defines, or "" if resourcePath is no such file.
func NameOf(resourcePath string) string {
	dir, file := path.Split(resourcePath)
	if dir != StoreDir+"/" || !strings.HasSuffix(file, ".yaml") {
		return ""
	}
	return strings.TrimSuffix(file, ".yaml")
}

// ParseDefinition reads the file of a site. Unknown keys are an error (a misspelled "hosts" must not silently leave a
// site without hosts); an empty file is a site with every default.
func ParseDefinition(data []byte) (*Definition, error) {
	def := &Definition{}
	if strings.TrimSpace(string(data)) == "" {
		return def, nil
	}
	if err := yaml.UnmarshalWithOptions(data, def, yaml.Strict()); err != nil {
		return nil, err
	}
	return def, nil
}

// Marshal writes the file of a site, leaving out what has its default value.
func (d *Definition) Marshal() ([]byte, error) { return yaml.Marshal(d) }

// Site is the site the definition describes under that name.
func (d *Definition) Site(name string) Site {
	root := d.Root
	if root == "" {
		root = DefaultRoot(name)
	}
	return Site{
		Name:     name,
		Title:    strings.TrimSpace(d.Title),
		Hosts:    append([]string{}, d.Hosts...),
		Root:     root,
		Default:  d.Default,
		Timezone: d.Timezone,
		BaseURL:  d.BaseURL,
		Disabled: d.Disabled,
		Quota:    d.Quota,

		LanguageHosts:      cloneLanguageHosts(d.LanguageHosts),
		Accessibility:      d.Accessibility,
		Languages:          append([]string{}, d.Languages...),
		Fallbacks:          cloneFallbacks(d.Fallbacks),
		AI:                 append([]string{}, d.AI...),
		Plugins:            d.Plugins.Clone(),
		ExpectTranslations: append([]string{}, d.ExpectTranslations...),
		Registration:       d.Registration,
		RegistrationNotify: append([]string{}, d.RegistrationNotify...),
		SignIn:             append([]string{}, d.SignIn...),
		Managers:           d.Managers.Clean(),
		Editors:            d.Editors.Clean(),
		Parts:              cleanParts(d.Parts),
		Goals:              slices.Clone(d.Goals),
		AnalyticsScript:    d.AnalyticsScript,
		AnalyticsConsent:   maps.Clone(d.AnalyticsConsent),
		FunctionsPrefix:    d.FunctionsPrefix,
		BlockAICrawlers:    d.BlockAICrawlers,
		Comments:           d.Comments.Clone(),
	}
}

// DefinitionOf is the definition of a site; the root is named only when it is not the default one.
func DefinitionOf(site *Site) *Definition {
	def := &Definition{
		Title:    site.Title,
		Hosts:    append([]string{}, site.Hosts...),
		Default:  site.Default,
		Timezone: site.Timezone,
		BaseURL:  site.BaseURL,
		Disabled: site.Disabled,
		Quota:    site.Quota,

		LanguageHosts:      cloneLanguageHosts(site.LanguageHosts),
		Accessibility:      site.Accessibility,
		Languages:          append([]string{}, site.Languages...),
		Fallbacks:          cloneFallbacks(site.Fallbacks),
		AI:                 append([]string{}, site.AI...),
		Plugins:            site.Plugins.Clone(),
		ExpectTranslations: append([]string{}, site.ExpectTranslations...),
		Registration:       site.Registration,
		RegistrationNotify: append([]string{}, site.RegistrationNotify...),
		SignIn:             append([]string{}, site.SignIn...),
		Managers:           site.Managers.Clean(),
		Editors:            site.Editors.Clean(),
		Parts:              cleanParts(site.Parts),
		Goals:              slices.Clone(site.Goals),
		AnalyticsScript:    site.AnalyticsScript,
		AnalyticsConsent:   maps.Clone(site.AnalyticsConsent),
		FunctionsPrefix:    site.FunctionsPrefix,
		BlockAICrawlers:    site.BlockAICrawlers,
		Comments:           site.Comments.Clone(),
	}
	if site.Root != DefaultRoot(site.Name) {
		def.Root = site.Root
	}
	return def
}

// Load reads the site store of a driver (the working tree, or a release) and builds the registry of its sites: the
// default site first, then the others in the order of their names. A store that does not exist has no sites. Like
// Build, Load does not fail for a wrong file: it is left out and reported in the registry's Problems; only an error of
// the storage itself is returned.
func Load(ctx context.Context, driver resource.Driver, trustForwarded bool) (*Registry, error) {
	sites, problems, err := readStore(ctx, driver)
	if err != nil {
		return nil, err
	}
	r := Build(sites, trustForwarded) // a host or the default goes to the site whose name comes first
	r.problems = append(problems, r.problems...)
	sort.SliceStable(r.sites, func(i, j int) bool { return r.sites[i].Default && !r.sites[j].Default })
	return r, nil
}

// Entry is a file of the site store as it is: its definition, or the problem that keeps it from being one.
type Entry struct {
	Name       string
	Path       string
	Version    string
	Definition *Definition // nil when Problem says why the file cannot be used
	Problem    string
}

// ReadStore reads every file of the site store, in the order of their names; a file that cannot be used is there with
// its problem. A store that does not exist is empty.
func ReadStore(ctx context.Context, driver resource.Driver) ([]Entry, error) {
	entries, err := driver.List(ctx, StoreDir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the site store: %w", err)
	}
	var out []Entry
	for _, entry := range entries {
		filePath := StoreDir + "/" + entry.Name
		switch {
		case entry.IsDir || strings.HasPrefix(entry.Name, "."):
			// a mounted ConfigMap keeps its versions in "..data" and the like
		case strings.HasSuffix(entry.Name, ".yml"):
			out = append(
				out,
				Entry{
					Name:    strings.TrimSuffix(entry.Name, ".yml"),
					Path:    filePath,
					Problem: fmt.Sprintf("%s is not read: the file of a site ends in .yaml", filePath),
				},
			)
		case strings.HasSuffix(entry.Name, ".yaml"):
			name := strings.TrimSuffix(entry.Name, ".yaml")
			if problem := NameProblem(name); problem != "" {
				out = append(out, Entry{Name: name, Path: filePath, Problem: problem})
				continue
			}
			loaded, err := driver.Get(ctx, filePath)
			if errors.Is(err, resource.ErrNotFound) { // removed while being read
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", filePath, err)
			}
			e := Entry{Name: name, Path: filePath, Version: loaded.Version}
			if e.Definition, err = ParseDefinition(loaded.Data); err != nil {
				e.Problem = fmt.Sprintf("%s: %v", filePath, err)
			}
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Sites returns the sites that the usable entries define, in the order of their names, and the problems of the others.
func Sites(entries []Entry) ([]Site, []Problem) {
	var sites []Site
	var problems []Problem
	for _, e := range entries {
		if e.Definition == nil {
			problems = append(problems, Problem{Site: e.Name, Message: e.Problem})
			continue
		}
		sites = append(sites, e.Definition.Site(e.Name))
	}
	return sites, problems
}

func readStore(ctx context.Context, driver resource.Driver) ([]Site, []Problem, error) {
	entries, err := ReadStore(ctx, driver)
	if err != nil {
		return nil, nil, err
	}
	sites, problems := Sites(entries)
	return sites, problems, nil
}

// Watcher keeps the sites of the working tree of the editorial server: it reads the site store again after every change
// through the editorial API (Reload) and, since the files may be changed from outside as well, looks at the store every
// few seconds (Run). Reading is cheap: only when a file is new, gone or has another version are the files read again.
type Watcher struct {
	driver         resource.Driver
	trustForwarded bool
	log            *slog.Logger

	mu          sync.Mutex // one reload at a time
	fingerprint string
	problems    string
	current     atomic.Pointer[Registry]
}

// NewWatcher reads the site store of driver for the first time.
func NewWatcher(ctx context.Context, driver resource.Driver, trustForwarded bool, log *slog.Logger) (*Watcher, error) {
	w := &Watcher{driver: driver, trustForwarded: trustForwarded, log: log}
	w.current.Store(Build(nil, trustForwarded))
	if err := w.Reload(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

// Registry returns the sites as the site store defines them now.
func (w *Watcher) Registry() *Registry { return w.current.Load() }

// Reload reads the site store again if it changed since the last time.
func (w *Watcher) Reload(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	fingerprint, err := w.stamp(ctx)
	if err != nil {
		return err
	}
	if fingerprint == w.fingerprint {
		return nil
	}
	registry, err := Load(ctx, w.driver, w.trustForwarded)
	if err != nil {
		return err
	}
	w.current.Store(registry)
	w.fingerprint = fingerprint
	var problems []string
	for _, p := range registry.Problems() {
		problems = append(problems, p.String())
	}
	if joined := strings.Join(problems, "; "); joined != w.problems {
		w.problems = joined
		if joined != "" && w.log != nil {
			w.log.Warn("the site store has problems; the affected sites (or hosts) are left out", "problems", joined)
		}
	}
	return nil
}

// stamp sums up the site store without reading it: the names of its files and their versions.
func (w *Watcher) stamp(ctx context.Context) (string, error) {
	entries, err := w.driver.List(ctx, StoreDir)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var parts []string
	for _, entry := range entries {
		if entry.IsDir || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		version := ""
		if stat, err := resource.StatOf(ctx, w.driver, StoreDir+"/"+entry.Name); err == nil {
			version = stat.Version
		}
		parts = append(parts, entry.Name+"@"+version)
	}
	sort.Strings(parts)
	return "store|" + strings.Join(parts, "|"), nil
}

// Run looks at the site store every interval until ctx ends.
func (w *Watcher) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.Reload(ctx); err != nil && w.log != nil && ctx.Err() == nil {
				w.log.Warn("read the site store", "err", err)
			}
		}
	}
}
