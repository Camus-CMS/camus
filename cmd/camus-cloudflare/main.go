// Command camus-cloudflare is a plugin of Camus (see package github.com/camus-cms/camus/plugin) that purges the cache
// of Cloudflare: when a release goes live, what changed on the sites that use it, and at the push of a button in the
// editorial UI, a whole site or the paths somebody names.
//
// What changed it purges by prefix (host and path, without the scheme), which takes the variants of a page along: its
// other views (/news.rss), the pages of an overview (/news?page=2) and the sizes of an image (?w=800). A folder whose
// page changed purges what lies in it, since its overview lists it. The home page is purged by its address alone. When
// something changed that many pages show (the navigation, the theme), it purges the hosts of the site.
//
// Or it purges by cache tag (purge_by: tags), where the live servers name the tags of their responses in the header
// Cache-Tag (live.cache_tags in the configuration of Camus): then exactly the pages that show something that changed
// are fetched again, also those that list or link to a changed page elsewhere, and a change of the navigation or of a
// shared part no longer purges all of the site.
//
// The environment of the plugin:
//
//	CLOUDFLARE_API_TOKEN  a token of the API with the permission Zone → Cache Purge (required)
//	CLOUDFLARE_API_URL    the API (default https://api.cloudflare.com/client/v4)
//
// What each site sets for it in its definition (plugins: {cloudflare: {…}}): zone_id, the zone of its hosts;
// purge_by, paths (the default) or tags; whole_zone, true to purge the whole zone rather than the hosts of the site
// when much changed.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// version is the version of the plugin.
const version = "1.0.0"

func main() {
	token := strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "camus-cloudflare: CLOUDFLARE_API_TOKEN is not set")
		os.Exit(2)
	}
	api := &cloudflare{
		base:  strings.TrimRight(cmpOr(os.Getenv("CLOUDFLARE_API_URL"), "https://api.cloudflare.com/client/v4"), "/"),
		token: token,
		http:  &http.Client{Timeout: 30 * time.Second},
	}
	plugin.Serve(newPlugin(api))
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// manifest is what the plugin tells Camus of itself.
var manifest = plugin.Manifest{
	API:     plugin.APIVersion,
	ID:      "cloudflare",
	Version: version,
	Title:   "Cloudflare",
	Description: "Purges the cache of Cloudflare when a release goes live: the pages and files that changed, or the " +
		"whole site when something changed that many pages show.",
	Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
	Settings: []plugin.Field{
		{
			Name: "zone_id", Label: "Zone ID", Required: true,
			Help: "The zone of the hosts of the site: in the dashboard of Cloudflare, on the overview of the zone, " +
				"under API.",
		},
		{
			Name: "purge_by", Label: "Purge by", Type: plugin.FieldSelect, Options: []string{"paths", "tags"},
			Default: "paths",
			Help: "paths: the pages that changed and the folders above them. tags: every page that shows something " +
				"that changed; the live servers must name the tags in the header Cache-Tag (live.cache_tags).",
		},
		{
			Name: "whole_zone", Label: "Purge the whole zone", Type: plugin.FieldBoolean,
			Help: "When much changed, purge everything in the zone rather than the hosts of the site: for a " +
				"zone that holds the site alone.",
		},
	},
	Actions: []plugin.Action{
		{
			ID: "purge-site", Context: plugin.ContextSite, Role: plugin.RolePublisher,
			Label:       "Purge the whole site",
			Description: "Everything Cloudflare keeps of the site is fetched again.",
			Confirm: "Purge everything Cloudflare keeps of the site? Until the pages are fetched again, visitors " +
				"wait a little longer.",
		},
		{
			ID: "purge-paths", Context: plugin.ContextSite, Role: plugin.RoleEditor,
			Label:       "Purge pages",
			Description: "The pages and files named, with their variants, are fetched again.",
			Params: []plugin.Field{{
				Name: "paths", Label: "Paths", Type: plugin.FieldTextarea, Required: true,
				Help: "One per line: /events/summer, or the whole address. A folder takes what lies in it along.",
			}},
		},
	},
	Translations: map[string]map[string]string{"de": {
		"Purges the cache of Cloudflare when a release goes live: the pages and files that changed, or the whole " +
			"site when something changed that many pages show.": "Leert den Cache von Cloudflare, wenn ein Release " +
			"live geht: die geänderten Seiten und Dateien, oder die ganze Site, wenn sich etwas änderte, das viele " +
			"Seiten zeigen.",
		"Zone ID": "Zonen-ID",
		"The zone of the hosts of the site: in the dashboard of Cloudflare, on the overview of the zone, " +
			"under API.": "Die Zone der Hosts der Site: im Dashboard von Cloudflare, in der Übersicht der Zone, " +
			"unter API.",
		"Purge the whole zone": "Die ganze Zone leeren",
		"Purge by":             "Leeren nach",
		"paths":                "Pfaden",
		"tags":                 "Tags",
		"paths: the pages that changed and the folders above them. tags: every page that shows something that " +
			"changed; the live servers must name the tags in the header Cache-Tag (live.cache_tags).": "Pfaden: die " +
			"geänderten Seiten und die Ordner darüber. Tags: jede Seite, die etwas Geändertes zeigt; die " +
			"Live-Server müssen die Tags im Header Cache-Tag nennen (live.cache_tags).",
		"When much changed, purge everything in the zone rather than the hosts of the site: for a zone that holds " +
			"the site alone.": "Wenn sich viel änderte, alles in der Zone leeren statt der Hosts der Site: für eine " +
			"Zone, die nur die Site enthält.",
		"Purge the whole site": "Die ganze Site leeren",
		"Everything Cloudflare keeps of the site is fetched again.": "Alles, was Cloudflare von der Site " +
			"zwischenspeichert, wird neu geholt.",
		"Purge everything Cloudflare keeps of the site? Until the pages are fetched again, visitors wait a little " +
			"longer.": "Alles leeren, was Cloudflare von der Site zwischenspeichert? Bis die Seiten neu geholt sind, " +
			"warten Besucher etwas länger.",
		"Purge pages": "Seiten leeren",
		"The pages and files named, with their variants, are fetched again.": "Die genannten Seiten und Dateien " +
			"werden mit ihren Varianten neu geholt.",
		"Paths":                               "Pfade",
		"Cloudflare fetches the site again.":  "Cloudflare holt die Site neu.",
		"Cloudflare fetches the pages again.": "Cloudflare holt die Seiten neu.",
		"One per line: /events/summer, or the whole address. A folder takes what lies in it along.": "Einer pro " +
			"Zeile: /events/summer oder die ganze Adresse. Ein Ordner nimmt mit, was in ihm liegt.",
	}},
}

func newPlugin(api *cloudflare) *plugin.Plugin {
	told := manifest
	told.Network = []string{plugin.HostOf(api.base)} // the API it purges with
	return &plugin.Plugin{
		Manifest: told,
		OnEvent: func(ctx context.Context, event plugin.Event) error {
			if event.Type != plugin.EventReleaseLive {
				return nil
			}
			var live plugin.ReleaseLive
			if err := event.Decode(&live); err != nil {
				return err
			}
			var errs []error
			for _, changed := range live.Sites {
				if err := purgeChanges(ctx, api, changed); err != nil {
					errs = append(errs, fmt.Errorf("site %s: %w", changed.Name, err))
				}
			}
			return joinErrors(errs)
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"purge-site": func(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				zone, err := zoneOf(req.Site)
				if err != nil {
					return plugin.ActionResult{}, err
				}
				if err := purgeSite(ctx, api, zone, req.Site); err != nil {
					return plugin.ActionResult{}, err
				}
				return plugin.ActionResult{Message: "Cloudflare fetches the site again."}, nil
			},
			"purge-paths": func(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				zone, err := zoneOf(req.Site)
				if err != nil {
					return plugin.ActionResult{}, err
				}
				paths, err := namedPaths(req.Params["paths"])
				if err != nil {
					return plugin.ActionResult{}, err
				}
				if err := purgePaths(ctx, api, zone, req.Site, paths); err != nil {
					return plugin.ActionResult{}, err
				}
				return plugin.ActionResult{Message: "Cloudflare fetches the pages again."}, nil
			},
		},
	}
}

// joinErrors joins errs; it is permanent when every one is (the others may go away when the event comes again).
func joinErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	err := errors.Join(errs...)
	if slices.ContainsFunc(errs, func(e error) bool { return !plugin.IsPermanent(e) }) {
		return err
	}
	return plugin.Permanent(err)
}

func zoneOf(st plugin.Site) (string, error) {
	zone := strings.TrimSpace(st.Settings["zone_id"])
	if zone == "" {
		return "", plugin.Permanent(errors.New("the site sets no zone_id"))
	}
	return zone, nil
}

// purgeChanges purges what changed on a site.
func purgeChanges(ctx context.Context, api *cloudflare, changed plugin.SiteChanges) error {
	zone, err := zoneOf(changed.Site)
	if err != nil {
		return err
	}
	if changed.Site.Settings["purge_by"] == "tags" && len(changed.Tags) > 0 {
		return purgeTags(ctx, api, zone, changed.Site, changed.Tags)
	}
	if changed.Everything {
		return purgeSite(ctx, api, zone, changed.Site)
	}
	return purgePaths(ctx, api, zone, changed.Site, changed.Paths)
}

// purgeTags purges the responses that carry the tags; the tag of the site alone stands for all of it, which goes by
// the hosts (see purgeSite): they take along what was kept before the live servers named tags.
func purgeTags(ctx context.Context, api *cloudflare, zone string, st plugin.Site, tags []string) error {
	if slices.Equal(tags, []string{st.Tag}) {
		return purgeSite(ctx, api, zone, st)
	}
	for batch := range slices.Chunk(tags, maxPerRequest) {
		if err := api.purge(ctx, zone, map[string]any{"tags": batch}); err != nil {
			return err
		}
	}
	return nil
}

// purgeSite purges the hosts of the site and of its languages, or the whole zone where the site says so or has no host
// to name.
func purgeSite(ctx context.Context, api *cloudflare, zone string, st plugin.Site) error {
	hosts := hostsOf(st, "")
	if st.Settings["whole_zone"] == "true" || len(hosts) == 0 {
		return api.purge(ctx, zone, map[string]any{"purge_everything": true})
	}
	for _, lang := range slices.Sorted(maps.Keys(st.LanguageHosts)) {
		hosts = append(hosts, hostsOf(st, lang)...)
	}
	for batch := range slices.Chunk(hosts, maxPerRequest) {
		if err := api.purge(ctx, zone, map[string]any{"hosts": batch}); err != nil {
			return err
		}
	}
	return nil
}

// maxPerRequest is how many hosts, prefixes, files or tags the API takes in one request.
const maxPerRequest = 100

// maxPrefixes is how many prefixes the plugin purges at most; with more it purges the site.
const maxPrefixes = 300

// purgePaths purges the paths of a site: by prefix, which takes the variants of each along, but the home page, whose
// prefix would be all of it, by its address. A path in the folder of a language with hosts of its own is purged on
// them, without the folder (see plugin.Site.LanguageHosts).
func purgePaths(ctx context.Context, api *cloudflare, zone string, st plugin.Site, paths []string) error {
	if len(hostsOf(st, "")) == 0 {
		return purgeSite(ctx, api, zone, st)
	}
	byLanguage := map[string][]string{} // "" for the hosts of the site
	for _, p := range paths {
		lang, address := st.Served(p)
		byLanguage[lang] = append(byLanguage[lang], address)
	}
	var prefixes, files []string
	for _, lang := range slices.Sorted(maps.Keys(byLanguage)) {
		base := st.BaseURL
		if lang != "" {
			base = st.LanguageHosts[lang].BaseURL
		}
		scheme := "https"
		if u, err := url.Parse(base); err == nil && u.Scheme != "" {
			scheme = u.Scheme
		}
		for _, p := range covering(byLanguage[lang]) {
			escaped := (&url.URL{Path: p}).EscapedPath()
			for _, host := range hostsOf(st, lang) {
				if p == "/" {
					files = append(files, scheme+"://"+host+"/")
				} else {
					prefixes = append(prefixes, host+escaped)
				}
			}
		}
	}
	if len(prefixes) > maxPrefixes {
		return purgeSite(ctx, api, zone, st)
	}
	for batch := range slices.Chunk(prefixes, maxPerRequest) {
		if err := api.purge(ctx, zone, map[string]any{"prefixes": batch}); err != nil {
			return err
		}
	}
	for batch := range slices.Chunk(files, maxPerRequest) {
		if err := api.purge(ctx, zone, map[string]any{"files": batch}); err != nil {
			return err
		}
	}
	return nil
}

// covering leaves out of the paths those a prefix of another one takes along already ("/news/a" with "/news"); "/"
// stands for the home page alone.
func covering(paths []string) []string {
	sorted := slices.Clone(paths)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	var out []string
	for _, candidate := range sorted {
		covered := slices.ContainsFunc(out, func(kept string) bool {
			return kept != "/" && strings.HasPrefix(candidate, kept)
		})
		if candidate == "/" || !covered {
			out = append(out, candidate)
		}
	}
	return out
}

// hostsOf are the hosts whose pages Cloudflare keeps, of the site or of a further language with hosts of its own (lang,
// see plugin.Site.LanguageHosts): the host of the public address, where there is one (the other hosts send every
// request there), else the hosts that are no pattern.
func hostsOf(st plugin.Site, lang string) []string {
	base, hosts := st.BaseURL, st.Hosts
	if lang != "" {
		base, hosts = st.LanguageHosts[lang].BaseURL, st.LanguageHosts[lang].Hosts
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return []string{strings.ToLower(u.Host)}
	}
	var out []string
	for _, host := range hosts {
		if !strings.Contains(host, "*") {
			out = append(out, strings.ToLower(host))
		}
	}
	return out
}

// namedPaths reads the paths somebody named, one per line: a path, or a whole address of which the path counts.
func namedPaths(text string) ([]string, error) {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "/") {
			u, err := url.Parse(line)
			if err != nil || u.Host == "" {
				return nil, plugin.Permanent(fmt.Errorf("%q is neither a path nor an address", line))
			}
			line = u.Path
			if line == "" {
				line = "/"
			}
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil, plugin.Permanent(errors.New("no path named"))
	}
	return out, nil
}

// cloudflare is the API of Cloudflare.
type cloudflare struct {
	base  string
	token string
	http  *http.Client
}

// purge asks Cloudflare to purge the cache of zone (see "Purge Cached Content" in the API of Cloudflare).
func (c *cloudflare) purge(ctx context.Context, zone string, body map[string]any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/zones/"+url.PathEscape(zone)+"/purge_cache", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var answer struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &answer)
	if resp.StatusCode == http.StatusOK && answer.Success {
		return nil
	}
	var messages []string
	for _, e := range answer.Errors {
		messages = append(messages, fmt.Sprintf("%s (%d)", e.Message, e.Code))
	}
	err = fmt.Errorf("the API of Cloudflare answered %d: %s", resp.StatusCode, cmpOr(strings.Join(messages, "; "),
		strings.TrimSpace(string(raw))))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return err // it may go away
	}
	return plugin.Permanent(err)
}
