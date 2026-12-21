package analytics

import (
	"bytes"
	"crypto/sha256"
	_ "embed" // the script
	"encoding/hex"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/site"
)

// The script of the statistics, for a site that has it (see site.Site.AnalyticsScript): the live servers put it into
// the pages of the site (Counter.Script), serve it (ServeScript) and take what it tells them (Counter.Beacon): how
// long a page was shown, which counts instead of the time estimated from the next view, and which links to other sites
// were followed from it, as events (site.EventOutbound). It sets no cookie; under Global Privacy Control
// (navigator.globalPrivacyControl, Sec-GPC) neither it nor the server counts anything. Where the site wants a yes
// first, the script asks for it itself (site.ScriptConsent), in the language of the page, and keeps the answer in the
// browser, or a consent tool of the site tells it (site.ScriptTool); until then it sends nothing.

// ScriptFunction and BeaconFunction are the addresses of the script and of what it tells among the functions of the
// live server, below the prefix of a site (/-/analytics.js, see site.Site.FunctionPath). The script finds where to
// tell beside its own address.
const (
	ScriptFunction = "analytics.js"
	BeaconFunction = "analytics"
)

// maxBeacon is how large what the script tells may be; maxShown how long a page counts as shown at most, each time
// it tells (a page left open in a window nobody looks at).
const (
	maxBeacon = 2048
	maxShown  = maxStay
)

//go:embed web/analytics.js
var script []byte

// scriptVersion names the script as it is: its address in the pages carries it, so that browsers keep it as long as
// it does not change.
var scriptVersion = func() string {
	sum := sha256.Sum256(script)
	return hex.EncodeToString(sum[:6])
}()

// Script is the element that loads the script into the page at publicPath of a site that has it; "" for another
// site, and without a Counter. Its data-path names the page as the statistics count it; where the site asks for a yes
// first, it carries the words of the question in the language of the page, from the site (site.Site.ConsentOf) and
// the language packs.
func (c *Counter) Script(packs *langpack.Set, contentSite *site.Site, publicPath string) string {
	if c == nil || contentSite == nil || contentSite.AnalyticsScript == "" {
		return ""
	}
	var tag strings.Builder
	attr := func(name, value string) { tag.WriteString(` ` + name + `="` + html.EscapeString(value) + `"`) }
	tag.WriteString(`<script`)
	attr("src", contentSite.FunctionPath(ScriptFunction)+"?v="+scriptVersion)
	attr("data-path", cut(publicPath))
	switch contentSite.AnalyticsScript {
	case site.ScriptTool:
		attr("data-consent", "tool")
	case site.ScriptConsent:
		lang := contentSite.LanguageOf(publicPath)
		consent, words := contentSite.ConsentOf(lang), questionWords(packs, lang)
		if consent.Question != "" {
			words.question = consent.Question
		}
		attr("data-consent", "ask")
		attr("data-label", words.label)
		attr("data-question", words.question)
		attr("data-accept", words.accept)
		attr("data-decline", words.decline)
		if consent.Privacy != "" {
			attr("data-privacy", words.privacy)
			attr("data-privacy-href", contentSite.Address(consent.Privacy, lang))
		}
	}
	tag.WriteString(` defer></script>`)
	return tag.String()
}

// words are what the question of the script says, in a language.
type words struct{ label, question, accept, decline, privacy string }

// questionWords are the words of the question of the script in lang, from the language packs (site.yaml): the name of
// the region for screen readers, the question where the site has none of its own, the buttons and the link.
func questionWords(packs *langpack.Set, lang string) words {
	question := packs.String(lang, langpack.Site,
		"May we measure how long you view our pages and which links to other sites you follow? Nothing identifies you.")
	return words{
		label: packs.String(lang, langpack.Site, "Visitor statistics"), question: question,
		accept: packs.String(lang, langpack.Site, "Accept"), decline: packs.String(lang, langpack.Site, "Decline"),
		privacy: packs.String(lang, langpack.Site, "Privacy policy"),
	}
}

// ServeScript answers GET ScriptFunction: the script, which a browser keeps for a year at the address of its version.
func ServeScript(w http.ResponseWriter, r *http.Request) {
	headers := w.Header()
	headers.Set("Content-Type", "text/javascript; charset=utf-8")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("ETag", `"`+scriptVersion+`"`)
	if r.URL.Query().Get("v") == scriptVersion {
		headers.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		headers.Set("Cache-Control", "public, max-age=300")
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(script))
}

// told is what the script tells (see Beacon).
type told struct {
	Path    string `json:"path"`
	Seconds *int   `json:"seconds"`
	First   bool   `json:"first"`
	Link    string `json:"link"`
}

// Beacon takes what the script in a page of a site tells (POST BeaconFunction, a JSON object sent as text/plain, as
// navigator.sendBeacon does): {"path", "seconds", "first"} how long the page at path was shown (first: the first time
// of the view, which counts it as a view with a time), or {"path", "link"} a link to another site followed from it.
// It counts only for a site with the script on, from a browser (not a program), from a page of the site (Origin is
// one of its hosts), not under Global Privacy Control, and only for a page this server counted a view of today: what
// anybody could send otherwise makes no page of its own. It answers 204, whatever it counted.
func (c *Counter) Beacon(w http.ResponseWriter, r *http.Request, contentSite *site.Site) {
	defer w.WriteHeader(http.StatusNoContent)
	if c == nil || contentSite == nil || contentSite.AnalyticsScript == "" || r.Header.Get("Sec-GPC") == "1" ||
		program(r) || r.Header.Get("Accept-Language") == "" {
		return
	}
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Hostname() == "" {
		return
	}
	if _, own := ownHost(strings.ToLower(origin.Hostname()), r, contentSite); !own {
		return
	}
	var beacon told
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBeacon)).Decode(&beacon) != nil ||
		!strings.HasPrefix(beacon.Path, "/") {
		return
	}
	switch {
	case beacon.Link != "":
		c.outbound(r, contentSite, beacon.Path, beacon.Link)
	case beacon.Seconds != nil:
		c.shown(contentSite, beacon.Path, *beacon.Seconds, beacon.First)
	}
}

// shown counts the seconds the page at publicPath was shown, a view with a time where it is the first time the view
// tells it.
func (c *Counter) shown(contentSite *site.Site, publicPath string, seconds int, first bool) {
	seconds = min(max(seconds, 0), int(maxShown.Seconds()))
	c.mu.Lock()
	defer c.mu.Unlock()
	counts, _ := c.todayLocked(contentSite)
	page := counts.Pages[cut(publicPath)]
	if page == nil {
		return
	}
	page.Shown += seconds
	if first {
		page.Shows++
	}
}

// outbound counts a link to another site followed from the page at publicPath, by its host (without "www.") and its
// path, as site.Goal names it.
func (c *Counter) outbound(r *http.Request, contentSite *site.Site, publicPath, link string) {
	target, err := url.Parse(link)
	if err != nil || target.Scheme != "http" && target.Scheme != "https" {
		return
	}
	host := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(target.Hostname()), "."), "www.")
	if _, own := ownHost(host, r, contentSite); own || !site.ValidHost(host) || strings.Contains(host, "*") {
		return
	}
	c.mu.Lock()
	counts, _ := c.todayLocked(contentSite)
	viewed := counts.Pages[cut(publicPath)] != nil
	c.mu.Unlock()
	if viewed {
		c.Event(r, contentSite, site.EventOutbound, host+strings.TrimSuffix(path.Clean("/"+target.Path), "/"))
	}
}
