// Package plugin is the protocol between Camus and its plugins, and a small kit for writing a plugin in Go (see Serve).
//
// A plugin is a program of its own that extends Camus with what not every installation needs: it purges the cache of
// a CDN when a release goes live, posts the job offers of a site to a job board, and the like. Camus talks to it over
// HTTP with JSON, in one of three ways that are the same to the plugin:
//
//   - exec: the server starts the program itself, as a child process in its own container, and talks to it over a
//     Unix socket (CAMUS_PLUGIN_LISTEN names it, CAMUS_PLUGIN_TOKEN is the token it must ask for).
//   - a sidecar: a container of its own in the pod of the server, reached over a Unix socket in a shared volume or
//     over localhost.
//   - external: a service anywhere, reached over HTTPS with a token.
//
// The plugin answers these requests (see the Path constants):
//
//	GET  /v1alpha1/manifest           what the plugin is and does (Manifest), asked for every minute
//	GET  /v1alpha1/health             200 while it works (for the probes of a sidecar or a service)
//	POST /v1alpha1/events             an Event, as a CloudEvent in JSON (application/cloudevents+json)
//	POST /v1alpha1/actions/{id}       an action somebody started in the editorial UI (ActionRequest → ActionResult)
//	POST /v1alpha1/functions/{name}   a function a template calls (FunctionRequest → FunctionResult)
//	POST /v1alpha1/routes             a request of a visitor to the plugin (RouteRequest → RouteResponse)
//	POST /v1alpha1/ai/complete        a request of the AI service (AIRequest → AIResponse)
//	POST /v1alpha1/ai/stream          the same, answered piece by piece (AIRequest → lines of AIChunk)
//	POST /v1alpha1/checks/{name}      pages that are to go live, to check (CheckRequest → CheckResult)
//	POST /v1alpha1/views/{name}       a view of the plugin, or its card, somebody opened (ViewRequest → ViewResult)
//
// The events, the actions and the views are the editorial server's. The functions and the routes are for the pages
// visitors see: a plugin the configuration lets run on the live servers as well (live: true) answers them there, and
// its functions in the preview of the editorial server. What they give is made at the moment of the request: it is no
// part of a release, nobody approved it, and the audit server does not show it (see Function and Route). The requests
// of the AI service go to the plugin the configuration of the editorial server names as its provider (see ai.go).
//
// A plugin hears of the releases that go live (EventReleaseLive: what changed, for a CDN, say), and of the pages of the
// types it asks for that are published, changed or withdrawn (EventPagePublished, EventPageChanged,
// EventPageWithdrawn: a job offer that goes live goes to a job board). It may answer an event of a page with a Note:
// what it keeps of the page (the ID of the posting, a link to it, how it stands there), which Camus shows in the editor
// of the page and sends along with every later event and action of that page.
//
// A plugin that is a channel (Manifest.Channel: a calendar of the region, a ticket shop, a job board elsewhere) hears
// only of the pages the editors send to it: in the editor of a page, or of a folder for every page in it. A page they
// stop sending is withdrawn for it. What the editors set for the page there comes along as Page.Channel, and the page
// as schema.org describes it as Page.JSONLD, the same for every theme.
//
// Every request carries "Authorization: Bearer <token>" when Camus has a token for the plugin. Events come at least
// once: a plugin that fails (an answer of 5xx or 429, no answer, an error of the network) gets the same event again, a
// little later and then longer apart, for a day. Each event has an ID of its own, which comes again with it, so that a
// plugin can tell an event it has seen. An answer of another 4xx says the plugin will never take it (see Permanent):
// it is not sent again.
//
// A plugin may check the pages before they go live (Manifest.Checks): a finding of it that holds keeps a release from
// going live. It may hear of times it names (Manifest.Schedules, EventSchedule) instead of keeping a timer of its own,
// and keep data in Camus (Manifest.Store), which it reads and writes through the API of Camus (see store.go). It may
// show what it does in the editorial UI, in views of its own and cards on the dashboard, as data Camus draws (see
// views.go).
//
// The API is at version v1alpha1 (APIVersion): it may still change between versions of Camus.
//
// docs/PLUGINS.md in the repository of Camus describes how to write a plugin, step by step; openapi.yaml beside this
// file describes the protocol as OpenAPI, for a plugin in another language; examples/countdown is the plugin of
// docs/PLUGINS.md, and examples/python/countdown.py the same in Python.
package plugin

import (
	"encoding/json"
	"time"
)

// APIVersion is the version of the protocol, as a manifest names it.
const APIVersion = "camus.plugin/v1alpha1"

// The paths a plugin answers.
const (
	PathManifest  = "/v1alpha1/manifest"
	PathHealth    = "/v1alpha1/health"
	PathEvents    = "/v1alpha1/events"
	PathActions   = "/v1alpha1/actions/"   // + the ID of the action
	PathFunctions = "/v1alpha1/functions/" // + the name of the function
	PathRoutes    = "/v1alpha1/routes"
	// PathAIComplete and PathAIStream: the requests of the AI service (see ai.go).
	PathAIComplete = "/v1alpha1/ai/complete"
	PathAIStream   = "/v1alpha1/ai/stream"
	PathChecks     = "/v1alpha1/checks/" // + the name of the check
)

// The environment of a plugin that the server starts itself (exec), and of one in a container of its own, whose
// operator sets them.
const (
	// EnvListen is where the plugin listens: "unix:/path/to.sock", or an address of TCP such as ":8080".
	EnvListen = "CAMUS_PLUGIN_LISTEN"
	// EnvToken is the token Camus sends with every request; a plugin that has one refuses a request without it.
	EnvToken = "CAMUS_PLUGIN_TOKEN" //nolint:gosec // G101: the name of the variable, not its value
)

// Manifest says what a plugin is and does: which events it wants, which actions it offers in the editorial UI and what
// a site sets for it. Texts are in English; Translations gives them in further languages.
type Manifest struct {
	API         string `json:"api"` // APIVersion
	ID          string `json:"id"`
	Version     string `json:"version"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Events are the kinds of events the plugin hears of.
	Events []Subscription `json:"events,omitempty"`
	// Actions are what people can start from the editorial UI.
	Actions []Action `json:"actions,omitempty"`
	// Views are pages of the plugin in the editorial UI, and cards on the dashboard (see views.go).
	Views []View `json:"views,omitempty"`
	// Functions are what the templates of a theme can call while they render a page of a site that uses the plugin
	// ({{ .Env.Plugin "weather" "forecast" (dict "place" "Münster") }}).
	Functions []Function `json:"functions,omitempty"`
	// Routes are the addresses below /-/plugins/<name>/ of a site that uses the plugin (below the prefix of the
	// functions of the site, /-/ unless it names another) at which the plugin answers visitors itself (the live servers
	// only). A template has the address of a site as {{ .Env.Site.FunctionPath "plugins/<name>/…" }}.
	Routes []Route `json:"routes,omitempty"`
	// Channel, when set, makes the plugin a channel: it hears of the pages the editors send to it alone.
	Channel *Channel `json:"channel,omitempty"`
	// Settings are what each site that uses the plugin sets for it in its definition (plugins: {<name>: {…}}), such as
	// the zone of a CDN. They come along with every event, action, function and route of the site. What the plugin
	// needs for itself, such as the token of an API, it takes from its environment.
	Settings []Field `json:"settings,omitempty"`
	// AI, when set, makes the plugin a provider of the AI service of the editorial server (see ai.go): the one the
	// configuration names (ai.plugin) gets its requests.
	AI *AIProvider `json:"ai,omitempty"`
	// Checks are what the plugin checks in the pages before they go live (see Check).
	Checks []Check `json:"checks,omitempty"`
	// Schedules are the times at which the plugin hears of EventSchedule (see Schedule), instead of a timer of its own.
	Schedules []Schedule `json:"schedules,omitempty"`
	// Store, when set, gives the plugin a store of its own in Camus (see store.go): the collections of documents it
	// names, which it reads and writes through the API of Camus.
	Store *Store `json:"store,omitempty"`
	// Network are the hosts the plugin reaches (see Host): "api.example.com", "*.example.com", "ollama:11434", "*"
	// for every host, at most MaxNetwork. Where the server runs the program in its sandbox, it reaches those granted
	// (RightNetwork) on the internet, through the proxy of Camus (EnvProxy), and nothing else; HostOf makes one of an
	// address the plugin is configured with.
	Network []string `json:"network,omitempty"`
	// Translations: the texts of the manifest in further languages, language → English text → translation.
	Translations map[string]map[string]string `json:"translations,omitempty"`
}

// Subscription is a kind of event a plugin wants.
type Subscription struct {
	Type string `json:"type"` // EventReleaseLive, EventPagePublished, …
	// PageTypes: for the events of pages, the types of the pages the plugin hears of ("job"); empty: every type.
	PageTypes []string `json:"page_types,omitempty"`
}

// Channel is a place outside Camus to which the editors send pages one by one, or the pages of a folder: a calendar of
// events, a ticket shop, a job board. The editor of a page offers it beside the metadata, the view of the content a
// folder; what they choose lies in the metadata of the page ("channels", per language) and of the folder, and counts
// once it is published. The plugin hears of the events of a page (see Subscription) only while the page is sent to it:
// a page it is sent to from now on is published for it, one it is no longer sent to withdrawn, and one whose values of
// the fields changed changed.
type Channel struct {
	// PageTypes: the types of the pages the editors may send to it; empty: those of its subscriptions of the events of
	// pages, or every type where they name none.
	PageTypes []string `json:"page_types,omitempty"`
	// Fields are what the editors set for each page they send, or for a folder: the category the target files it
	// under, say. Their values come as Page.Channel; a page takes those of the folders above it where it sets none.
	Fields []Field `json:"fields,omitempty"`
	// Feed: the target fetches what is sent to it. The live servers that run the plugin (live: true) serve the pages
	// of the live release sent to it at /-/channels/<name>.ics (the events, as a calendar) and
	// /-/channels/<name>.jsonld (every page as schema.org describes it, in a list, with the values of the fields),
	// below the prefix of the functions of the site.
	Feed bool `json:"feed,omitempty"`
	// Availability names the Function of the plugin that tells how it stands with the tickets of a page sent to it:
	// sold out, or how few are left. A theme shows it on the page (Env.Availability in the templates), on the live
	// servers that run the plugin (live: true), without the page being published again; a page sent to such a channel
	// is therefore rendered for each request (see Function). The function gets the page as its Args (see
	// AvailabilityArgs) and answers an Availability.
	Availability string `json:"availability,omitempty"`
}

// The arguments of the function of a channel that tells the availability of the tickets of a page
// (Channel.Availability), in FunctionRequest.Args: the address of the page on its site ("/events/concert"), its whole
// address ("https://example.org/events/concert"), its type and title, and the values of the fields of the channel for
// it (a map of texts).
const (
	ArgURL     = "url"
	ArgLink    = "link"
	ArgType    = "type"
	ArgTitle   = "title"
	ArgChannel = "channel"
)

// AvailabilityArgs are the names of the arguments of the function of Channel.Availability.
var AvailabilityArgs = []string{ArgURL, ArgLink, ArgType, ArgTitle, ArgChannel}

// Availability is what the function of Channel.Availability answers for a page (as FunctionResult.Value): whether it
// is sold out, and how many tickets are left where the plugin tells it (only when few are left, say; 0 tells
// nothing). URL is where to buy them, where that is another address than the page names; "" for the one it names.
type Availability struct {
	SoldOut bool   `json:"sold_out,omitempty"`
	Left    int    `json:"left,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Action is something people can start from the editorial UI: a button with its label, a question before it and the
// fields it asks for.
type Action struct {
	ID          string `json:"id"` // letters, digits and "-"
	Context     string `json:"context"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Confirm, when set, is the question the UI asks before the action starts.
	Confirm string `json:"confirm,omitempty"`
	// Role is who may start it (RoleEditor, RolePublisher, RoleAdmin; default RolePublisher).
	Role string `json:"role,omitempty"`
	// Params are the fields the UI asks for; their values come as ActionRequest.Params.
	Params []Field `json:"params,omitempty"`
	// PageTypes: for an action of a page, the types of the pages the editor offers it for; empty: every type.
	PageTypes []string `json:"page_types,omitempty"`
	// ByNote: an action of a page that fits only as the page stands at the plugin (one that says a page was entered
	// fits while it is to be entered): the editor offers it only for a page whose note names it (Note.Actions), and
	// Camus refuses it for another.
	ByNote bool `json:"by_note,omitempty"`
}

// The contexts of an action: where the UI offers it.
const (
	ContextSite = "site" // for a site that uses the plugin, in the view Plugins, and in the views of the plugin
	ContextPage = "page" // for a page of such a site, in its editor (ActionRequest.Page)
	ContextView = "view" // in the views of the plugin alone, by their buttons and forms (see views.go)
)

// Who may start an action, in the site it is started for.
const (
	RoleEditor    = "editor"    // who works in the site
	RolePublisher = "publisher" // who publishes the site (the default)
	RoleAdmin     = "admin"     // the administrators
)

// Function is something the templates of a theme ask the plugin for while they render a page: the weather at a place,
// the seats left for an event, the latest entries of a feed elsewhere. What it answers (FunctionResult.Value), the
// template shows; the server keeps it for MaxAge, for every page that asks the same (the same site, language and
// arguments), and the pages that show it for no longer.
//
// A page that calls a function is rendered for each request: a release does not keep its HTML, since what the
// function answers is not in the release. What a function gave a visitor is therefore no part of what was approved and
// published, and the audit server, which runs no plugins, shows the page without it.
type Function struct {
	Name        string `json:"name"` // small letters, digits, "_" and "-"
	Description string `json:"description,omitempty"`
	// MaxAge: for how many seconds an answer is shown (default 60, at most a day); FunctionResult.MaxAge may shorten or
	// lengthen it.
	MaxAge int `json:"max_age,omitempty"`
	// Stale: for how many seconds more an answer is still shown when the plugin cannot give a new one (it does not
	// answer, it fails); default as long as MaxAge, -1 not at all. After that the template gets nothing.
	Stale int `json:"stale,omitempty"`
}

// Route is a part of the addresses below /-/plugins/<name>/ of a site (see Manifest.Routes) at which the plugin answers
// visitors itself, on the live servers: a form that goes to another system, a widget that asks for data in the
// browser, a webhook. The request goes to the plugin without the cookies and the credentials of the visitor
// (RouteRequest), its answer goes back as the plugin gives it (RouteResponse). Like the answer of a Function, it is no
// part of a release.
type Route struct {
	// Path is the start of the addresses below /-/plugins/<name>, "/" for all of them, "/reserve" for
	// /-/plugins/<name>/reserve and what lies below it.
	Path string `json:"path"`
	// Methods are the methods of HTTP it takes (default GET and HEAD).
	Methods []string `json:"methods,omitempty"`
	// Headers are further headers of a request it gets beside those every route gets (see RouteRequest): the
	// signature of a webhook, say ("Stripe-Signature", "X-Hub-Signature-256"). At most ten; never the cookies, the
	// credentials or the addresses a proxy writes (Cookie, Authorization, Proxy-Authorization, Forwarded,
	// X-Forwarded-*, X-Real-IP).
	Headers     []string `json:"headers,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Check is something a plugin checks in the pages before they go live: that a page says what the law asks of it,
// that the links to other sites still lead somewhere, that a text keeps to the rules of a house. Before a release that
// adds or changes pages of a site that uses the plugin is taken (published, or submitted for approval), and in the dry
// run of the publish dialog, Camus sends the plugin the pages everybody may see among them, of the types the check
// names, as they would go live (CheckRequest), and waits for its answer (CheckResult). A finding that holds (Finding)
// keeps the release from going live, until the pages are changed or an administrator takes away the right of the
// plugin to check (see "Rights" in docs/PLUGINS.md); a plugin that does not answer in time holds it as well. The other
// findings, the publish dialog shows. A check changes nothing: the same pages may come again and again.
type Check struct {
	Name        string `json:"name"`  // small letters, digits, "_" and "-"
	Label       string `json:"label"` // what it checks, as the editors read it ("Imprint and privacy")
	Description string `json:"description,omitempty"`
	// PageTypes: the types of the pages it checks; empty: every type.
	PageTypes []string `json:"page_types,omitempty"`
}

// CheckRequest are pages of a site to check (see Check).
type CheckRequest struct {
	Check string `json:"check"`
	Site  Site   `json:"site"`
	// Pages are the pages the release adds or changes, as they would go live, at most MaxCheckPages: where more
	// change, a request follows with the next ones.
	Pages []Page `json:"pages"`
}

// CheckResult is what a check found, at most MaxFindings: nothing, where all is well.
type CheckResult struct {
	Findings []Finding `json:"findings,omitempty"`
}

// Finding is what a check found in a page, or in all of them.
type Finding struct {
	// Page is the address of the page in its site (Page.URL); "" for what concerns all the pages of the request.
	Page string `json:"page,omitempty"`
	// Message says what is wrong, for the editors, translated where the Translations of the manifest have it.
	Message string `json:"message"`
	// Link is where to read more.
	Link string `json:"link,omitempty"`
	// Hold: the release does not go live while it stands. A finding that does not hold is a hint.
	Hold bool `json:"hold,omitempty"`
}

// The limits of the checks: the pages of a request, the findings of an answer (more are left out), and the bytes of
// the message of a finding (a longer one is cut).
const (
	MaxCheckPages  = 100
	MaxFindings    = 100
	MaxFindingText = 2000
)

// Schedule is a time at which the plugin hears of EventSchedule, again and again: what it does by itself every night,
// say (it fetches what a calendar elsewhere holds, it clears out what it keeps). The editorial server keeps the times,
// so that the plugin needs no timer of its own and hears of each time once, however many servers run it; the event
// comes through the queue of the events, again until the plugin takes it.
type Schedule struct {
	Name string `json:"name"` // small letters, digits, "_" and "-"
	// Cron is when, as cron writes it: the minute, the hour, the day of the month, the month and the day of the week
	// ("30 3 * * *" every night at 3:30, "*/15 * * * *" every quarter of an hour, "0 8 * * MON-FRI" on workdays at
	// eight), or @hourly, @daily, @weekly, @monthly, @yearly. Where both days are given, either one will do. A time
	// the clock skips when it goes forward (2:30 in a zone that goes from 2 to 3) does not come that day.
	Cron string `json:"cron"`
	// TimeZone is the zone of the times (as the IANA names it: "Europe/Berlin"); default UTC.
	TimeZone    string `json:"time_zone,omitempty"`
	Description string `json:"description,omitempty"`
}

// ScheduleEvent is the data of EventSchedule.
type ScheduleEvent struct {
	Schedule string    `json:"schedule"` // its name
	At       time.Time `json:"at"`       // the time it is for
	// Missed is how many times of the schedule before At passed without an event, while the editorial server was down:
	// the plugin hears of the last one alone.
	Missed int `json:"missed,omitempty"`
	// Sites are the sites that use the plugin, as the release that is live has them, with their settings.
	Sites []Site `json:"sites"`
}

// Field is a setting of a site, a field an action asks for, or one a channel asks for for each page.
type Field struct {
	Name     string   `json:"name"` // letters, digits and "_"
	Label    string   `json:"label"`
	Help     string   `json:"help,omitempty"`
	Type     string   `json:"type,omitempty"`    // FieldText (default), FieldTextarea, FieldBoolean, FieldSelect
	Options  []string `json:"options,omitempty"` // FieldSelect: its values, shown translated (Manifest.Translations)
	Required bool     `json:"required,omitempty"`
	Default  string   `json:"default,omitempty"`
	// Suggest, for a field of a channel, tells the AI service what to suggest for a page from its texts ("the types
	// of the event, as the calendar names them: Concert, Reading, Theater, …"): where the site uses the AI service for
	// its channels (ai: [channels]), the editor of a page offers a button beside the field that asks it. A select
	// takes one of its Options; another field the text the service writes. Empty: no suggestion.
	Suggest string `json:"suggest,omitempty"`
}

// The types of a field. A boolean is "true" or "false".
const (
	FieldText     = "text"
	FieldTextarea = "textarea"
	FieldBoolean  = "boolean"
	FieldSelect   = "select"
)

// Event is what happened, as a CloudEvent (version 1.0) in its structured form.
type Event struct {
	SpecVersion     string          `json:"specversion"` // "1.0"
	ID              string          `json:"id"`
	Source          string          `json:"source"` // "camus", or the address of the editorial server
	Type            string          `json:"type"`
	Subject         string          `json:"subject,omitempty"`
	Time            time.Time       `json:"time"`
	DataContentType string          `json:"datacontenttype"` // "application/json"
	Data            json.RawMessage `json:"data"`
}

// The kinds of events.
const (
	// EventReleaseLive: a release went live, published, at its time or rolled back, and the live servers have had the
	// time to serve it. Data: ReleaseLive.
	EventReleaseLive = "camus.release.live"
	// EventPagePublished: a page everybody may see is live that was not before: it is new, it was moved here, it was
	// protected before, its time to go off the net was moved, or its site uses the plugin since this release. A page
	// whose time to go off the net has come when it goes live is never published. Data: PageEvent.
	EventPagePublished = "camus.page.published"
	// EventPageChanged: a page everybody may see changed. Data: PageEvent.
	EventPageChanged = "camus.page.changed"
	// EventPageWithdrawn: a page everybody could see is gone from the live site: deleted, moved elsewhere, protected
	// now, or off the net since the time its metadata or those of a folder it lies in name (offline_at). Data:
	// PageEvent, with the page as it was; for a page that went at its time, the event comes at that time, without a
	// release going live: At is that time, and By is empty.
	EventPageWithdrawn = "camus.page.withdrawn"
	// EventFormEntry: a visitor sent the form of a form page whose entries go to the plugins (its field to_plugins),
	// and it was kept as an entry (on a page that asks for it, once its address confirmed it). Only the sites that use
	// the plugin are heard of; the editorial server hands it on within a few seconds. Data: FormEntry.
	EventFormEntry = "camus.form.entry"
	// EventCommentPosted: a visitor wrote a comment below a page of a site that takes them (see "Comments" in
	// docs/SITES.md), and it was kept, a guest's once their address confirmed it; or the editorial team replied as the
	// site. Only the sites that use the plugin are heard of; the editorial server hands it on within a minute, with
	// what the AI service decided about it meanwhile. The plugin may answer with a Verdict (see EventReply). Data:
	// CommentEvent.
	EventCommentPosted = "camus.comment.posted"
	// EventCommentDecided: a comment changed on the editorial server: a person who moderates the site approved,
	// refused or deleted it, or a plugin refused it as spam. What becomes of a comment on a live server (the reports of
	// the visitors, a writer who deletes their own) is no event, nor what the AI service decided before the plugins
	// heard of the comment (that comes with EventCommentPosted). Data: CommentEvent, with the comment as it is now.
	EventCommentDecided = "camus.comment.decided"
	// EventSchedule: a time of a Schedule of the plugin came. Data: ScheduleEvent. Its schedules ask for it; the plugin
	// needs no Subscription.
	EventSchedule = "camus.schedule"
)

// IsPageEvent says whether events of the type are about a page (data: PageEvent).
func IsPageEvent(eventType string) bool {
	return eventType == EventPagePublished || eventType == EventPageChanged || eventType == EventPageWithdrawn
}

// IsCommentEvent says whether events of the type are about a comment of a visitor (data: CommentEvent).
func IsCommentEvent(eventType string) bool {
	return eventType == EventCommentPosted || eventType == EventCommentDecided
}

// ReleaseLive is the data of EventReleaseLive: what changed on the sites that use the plugin, against the release that
// was live before (the one the plugin heard of last).
type ReleaseLive struct {
	Release  string `json:"release"`
	Previous string `json:"previous,omitempty"` // "" when nothing was live
	// At: when it went live; By: who made it live (who approved it, or who scheduled it).
	At time.Time `json:"at"`
	By string    `json:"by,omitempty"`
	// Sites are the sites that use the plugin and changed, with their settings for it.
	Sites []SiteChanges `json:"sites"`
}

// SiteChanges is what changed on a site.
type SiteChanges struct {
	Site
	// Everything: something changed that many of its pages show (the navigation, the theme, an extension, the
	// definition of the site, the metadata of a file, …), or more than could be listed: all of it is to be taken as
	// changed. Reasons says what it was.
	Everything bool     `json:"everything,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
	// Paths are the public paths that show something else than before: the pages and files that were added, changed or
	// deleted, those that other people may see than before, and the folders that hold them (their overviews), up to the
	// home page. A page that lists or links to a changed page elsewhere is not among them (see Everything).
	Paths []string `json:"paths,omitempty"`
	// Tags are the cache tags to empty, for a CDN that empties its cache by tag (see live.cache_tags): those of the
	// responses that showed something that changed, also the pages that list or link to a changed page elsewhere. It
	// is the tag of the site alone (Site.Tag) when all of it is to be emptied: the theme, an extension or the
	// definition of the site changed, or more than could be named.
	Tags []string `json:"tags,omitempty"`
}

// Site is a site of Camus, as a plugin sees it.
type Site struct {
	Name    string   `json:"name"`
	Title   string   `json:"title,omitempty"`
	BaseURL string   `json:"base_url,omitempty"` // its public address, "https://example.org"; "" when it has none
	Hosts   []string `json:"hosts,omitempty"`    // the hosts it answers, also "*.example.org"
	// LanguageHosts are its further languages with hosts of their own, by their codes: the pages and files in the
	// folder of such a language (/en/…) are on its hosts without the folder (https://example.com/about for /en/about;
	// see URL). Empty: everything is on the hosts of the site.
	LanguageHosts map[string]LanguageHost `json:"language_hosts,omitempty"`
	// Tag is the cache tag every response of the site carries, when the live servers name tags (see live.cache_tags):
	// emptying it empties all of the site.
	Tag string `json:"tag"`
	// Settings are what the site sets for the plugin (see Manifest.Settings).
	Settings map[string]string `json:"settings"`
}

// LanguageHost is where a further language of a site is on the net (see Site.LanguageHosts).
type LanguageHost struct {
	BaseURL string   `json:"base_url"`        // its public address, "https://example.com"
	Hosts   []string `json:"hosts,omitempty"` // the hosts it answers, also "*.example.com"
}

// PageEvent is the data of the events of a page: the release in which it changed, the site, and the page. At is when
// the release went live, By who made it live; for a page that went off the net at its time while the release was live,
// At is that time and By is empty.
type PageEvent struct {
	Release string    `json:"release"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`
	Site    Site      `json:"site"`
	Page    Page      `json:"page"`
}

// FormEntry is the data of EventFormEntry: an entry of a form page, as the editorial UI shows it under the forms of the
// visitors.
type FormEntry struct {
	Site Site `json:"site"`
	// URL is the address of the form page in the site ("/contact"), Link the whole address where the site has one;
	// Title its title, Language its language.
	URL      string `json:"url"`
	Link     string `json:"link,omitempty"`
	Title    string `json:"title"`
	Language string `json:"language,omitempty"`
	// ID is the entry's, as the editorial UI and its CSV know it; At when it was sent, Confirmed when its address
	// confirmed it, on a page that asks for it.
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	Confirmed time.Time `json:"confirmed,omitzero"`
	// Fields are what was sent, field by field in the order of the form, with the labels the fields had; a field that
	// did not show is left out.
	Fields []FormValue `json:"fields"`
}

// FormValue is a field of an entry: its label, and what was sent in it (the options chosen, separated by commas).
type FormValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// CommentEvent is the data of the events of a comment: the site, the page it is below, and the comment.
type CommentEvent struct {
	Site Site `json:"site"`
	// URL is the address of the page in the site ("/news/hello"), Link its whole address where the site has one;
	// Language the language of the page, whose comments are a thread of their own.
	URL      string         `json:"url"`
	Link     string         `json:"link,omitempty"`
	Language string         `json:"language,omitempty"`
	Comment  VisitorComment `json:"comment"`
}

// VisitorComment is a comment of a visitor below a page, or a reply of the editorial team, as a plugin hears of it:
// what the page shows of it, and how it stands; never the address or the account of its writer, nor their network
// address.
type VisitorComment struct {
	ID string `json:"id"`
	// Parent is the comment it replies to (replies go one level deep); Answers the reply below the same comment it
	// answers, where it answers one.
	Parent  string    `json:"parent,omitempty"`
	Answers string    `json:"answers,omitempty"`
	At      time.Time `json:"at"`
	// Name and Text are what its writer wrote, the text plain (the page makes links of the addresses of the web in
	// it); both are empty for one that was deleted.
	Name string `json:"name,omitempty"`
	Text string `json:"text,omitempty"`
	// Writer is who wrote it: WriterGuest (a guest with a confirmed address), WriterAccount (a visitor signed in) or
	// WriterSite (the editorial team, as the site).
	Writer string `json:"writer"`
	// State is CommentWaiting, CommentShown, CommentRefused or CommentDeleted; Reason, for a refused one, why:
	// ReasonSpam or ReasonRules.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// DecidedBy is who decided about it last: the ID of a person of the editorial server, "ai:check" (the AI service),
	// "plugin:<name>" or "import"; DecidedAt when. Empty while nobody did.
	DecidedBy string    `json:"decided_by,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
}

// Who wrote a comment (VisitorComment.Writer).
const (
	WriterGuest   = "guest"
	WriterAccount = "account"
	WriterSite    = "site"
)

// How a comment stands (VisitorComment.State), and why one was refused (VisitorComment.Reason).
const (
	CommentWaiting = "waiting"
	CommentShown   = "shown"
	CommentRefused = "refused"
	CommentDeleted = "deleted"
	ReasonSpam     = "spam"
	ReasonRules    = "rules"
)

// What a plugin found in a new comment (EventReply.Verdict).
const (
	// VerdictSpam: the comment is spam. Camus refuses it as spam, decided by the plugin ("plugin:<name>"), unless a
	// person decided about it already or visitors reported it; the people who moderate see why, and may approve it
	// all the same.
	VerdictSpam = "spam"
	// VerdictFits: the plugin found nothing wrong. The comment goes on as the moderation of the site says, the verdict
	// beside it for the people who moderate.
	VerdictFits = "fits"
)

// MaxVerdictWhy is the most bytes of EventReply.Why that Camus keeps.
const MaxVerdictWhy = 500

// Page is a page of a site, as it went live (as it was live, when it is withdrawn).
type Page struct {
	// URL is its address in the site ("/jobs/intern"); Link the whole address, where the site has a public one.
	URL      string `json:"url"`
	Link     string `json:"link,omitempty"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Language string `json:"language,omitempty"`
	// Fields and Meta are those of the page, as its type has them (see the types of the theme and the extensions).
	// A reference to a page or a file of the site is written "ref:/path"; Resolve makes it a whole address.
	Fields map[string]any `json:"fields,omitempty"`
	Meta   map[string]any `json:"meta,omitempty"`
	// JSONLD is the page as schema.org describes it, in JSON-LD, whatever the theme and the extensions call its fields:
	// an Event for an event, a Place for a venue, an Article for an article; nil for the other types. An Event names
	// its date, or the next one of a series, with the rule of the series as its eventSchedule and every date of the
	// year ahead as a subEvent (cancelled or moved where it is); its venue as a Place with the postal address and the
	// geo coordinates of the page of the venue; the organizer (the site); the image as an ImageObject with its credit
	// and, as the license, its rights of use, which the site itself never shows; and what the type maps to schema.org
	// beside it (the offers, say: see the field "schema" of the types). Addresses are absolute where the site has a
	// base_url, and missing where it has none.
	JSONLD map[string]any `json:"jsonld,omitempty"`
	// Channel: for a plugin that is a channel (Manifest.Channel), the values of its fields for the page, its own and
	// those of the folders above it where it sets none.
	Channel map[string]string `json:"channel,omitempty"`
	// Live: the page is live, and everybody may see it (an action of a page that is not live gets its URL, type and
	// title only).
	Live bool `json:"live"`
	// Note is what the plugin noted on the page (see EventReply), nil when nothing.
	Note *Note `json:"note,omitempty"`
}

// Note is what a plugin keeps of a page: a text and a link the editor of the page shows ("On Jobwall", the address of
// the posting), how it stands with the page there, and data for the plugin itself (the ID of the posting).
type Note struct {
	Text string `json:"text"`
	Link string `json:"link,omitempty"`
	// State is how it stands with the page at the plugin (StateDone, StatePending, StateTodo, StateRejected,
	// StateFailed); "" says nothing. The editorial UI lists it in the overview of the channels; a page that is to be
	// done by hand, was refused or failed is a hint, and the person who published it gets a task (see Hint).
	State string `json:"state,omitempty"`
	// Sheet is what a person enters by hand in a form of the target (Link), field by field: the editorial UI shows it
	// beside the note, each value to copy, with the actions of the plugin for the page (one that says it was entered,
	// say). At most MaxSheet entries; a longer value is cut at MaxSheetValue bytes, and the longest ones further
	// until the note fits in MaxNote.
	Sheet []SheetEntry `json:"sheet,omitempty"`
	// Actions are the IDs of the actions of the page marked ByNote that fit as the page stands (Entered while it is to
	// be entered, Taken out once it is to be taken out there): the editor offers those alone. At most MaxNoteActions.
	Actions []string `json:"actions,omitempty"`
	// Proposals are values the plugin proposes for fields of the page: the address of the tickets in the shop it made
	// the event in, say. The editor of the page offers each one whose field has another value, to take into the form;
	// the page changes only when it is saved and published, as with any change. At most MaxProposals.
	Proposals []Proposal        `json:"proposals,omitempty"`
	Data      map[string]string `json:"data,omitempty"`
}

// Proposal is a value a plugin proposes for a field of the page (see Note.Proposals).
type Proposal struct {
	// Field is the name of the field of the page, as Page.Fields has it ("ticket_url"); the editor offers no field the
	// type of the page does not have, or one that takes no text, an address or a number.
	Field string `json:"field"`
	// Value is the value proposed, at most MaxProposalValue bytes (a longer one is not offered).
	Value string `json:"value"`
	// Label says what it is ("The ticket shop"); default the label of the field.
	Label string `json:"label,omitempty"`
}

// SheetEntry is a field of a form of a target, with what to enter there (see Note.Sheet).
type SheetEntry struct {
	// Label is the field as the form names it ("Postal code").
	Label string `json:"label"`
	// Value is what to enter; for SheetFile the address of the file to upload.
	Value string `json:"value"`
	// Kind is how the UI shows the value: SheetText (default), SheetLong (a text of several lines), SheetFile.
	Kind string `json:"kind,omitempty"`
	// Help says how to enter it ("Pick it from the list"); Problem what is wrong with it ("Missing", "Shortened to
	// 1200 characters"): the UI marks the entry.
	Help    string `json:"help,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Changed: the value changed since the page was entered there.
	Changed bool `json:"changed,omitempty"`
	// Max is the most characters the form takes (0: no limit). Where Value is longer, Camus shortens it: with the AI
	// service where the site uses it for its channels (ai: [channels]), else at the last word before the limit, with
	// "…" (Text: TextShortened, TextCut).
	Max int `json:"max,omitempty"`
	// Write tells the AI service what to write for the field from Value, where the form wants another text than the
	// page has ("An inviting text of three or four sentences for the event tips of the radio"): Camus has it written
	// (Text: TextWritten), within Max, where the site uses the service for its channels; elsewhere it is left out.
	Write string `json:"write,omitempty"`
	// Text is what to enter in place of Value, and TextBy how Camus made it (TextWritten, TextShortened, TextCut).
	// Value stays as the plugin gave it, so that the plugin tells a page that changed from one that did not by its own
	// values; Camus keeps a text of the AI service as long as Value, Max and Write stay the same.
	Text   string `json:"text,omitempty"`
	TextBy string `json:"text_by,omitempty"`
	// Revised is what to enter as an editor revised it in the editorial UI with the AI service, RevisedBy who: it
	// goes before Text and Value, and Camus keeps it as long as Value and Max stay the same.
	Revised   string `json:"revised,omitempty"`
	RevisedBy string `json:"revised_by,omitempty"`
	// Camus sets Text, TextBy, Revised and RevisedBy, never the plugin.
}

// How an entry of a sheet is shown (SheetEntry.Kind).
const (
	SheetText = "text"
	SheetLong = "long"
	SheetFile = "file"
)

// How Camus made the text to enter of an entry of a sheet (SheetEntry.TextBy).
const (
	TextWritten   = "written"   // the AI service wrote it as Write says: a person reads it before entering it
	TextShortened = "shortened" // the AI service wrote Value shorter
	TextCut       = "cut"       // Value cut at the last word before Max
)

// MaxWrite is the most bytes of SheetEntry.Write: a longer instruction is cut.
const MaxWrite = 2000

// The limits of a note: its JSON at most MaxNote bytes (a larger one is not kept, but for a sheet, whose longest
// values are cut until it fits), a sheet of at most MaxSheet entries, each value at most MaxSheetValue bytes, and at
// most MaxNoteActions actions.
const (
	MaxNote          = 32 << 10
	MaxSheet         = 100
	MaxSheetValue    = 8000
	MaxNoteActions   = 20
	MaxProposals     = 10
	MaxProposalValue = 2000
)

// How it stands with a page at a plugin (Note.State).
const (
	StateDone     = "done"     // it is there: posted, entered, on sale
	StatePending  = "pending"  // it was handed over and waits there: for the editors of a calendar, say
	StateTodo     = "todo"     // a person is to do something: enter it by hand, enter a change, take it out there
	StateRejected = "rejected" // it was refused there
	StateFailed   = "failed"   // it could not be handed over: something it needs is missing, say (Note.Text says what)
)

// NoteStates are the states a note may have.
var NoteStates = []string{StateDone, StatePending, StateTodo, StateRejected, StateFailed}

// Hint says whether a note in the state asks the editors to do something: a page to enter by hand, refused or failed.
func Hint(state string) bool {
	return state == StateTodo || state == StateRejected || state == StateFailed
}

// EventReply is what a plugin may answer to an event of a page: a Note to keep on the page (nil: the one it has
// stays), or Forget to drop it; and to EventCommentPosted a Verdict about the comment (VerdictSpam, VerdictFits; "":
// none), with a sentence Why for the people who moderate.
type EventReply struct {
	Note    *Note  `json:"note,omitempty"`
	Forget  bool   `json:"forget,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	Why     string `json:"why,omitempty"`
}

// ActionRequest is an action somebody started in the editorial UI.
type ActionRequest struct {
	Action string            `json:"action"`
	Site   Site              `json:"site"`
	User   User              `json:"user"`
	Params map[string]string `json:"params,omitempty"`
	// Page is the page of an action of a page (ContextPage).
	Page *Page `json:"page,omitempty"`
}

// User is who started an action.
type User struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// ActionResult is the answer to an action: what the UI tells the person who started it, translated where the
// Translations of the manifest have the message.
type ActionResult struct {
	Message string `json:"message"`
	Link    string `json:"link,omitempty"` // where to read more
	// Note and Forget change what the plugin noted on the page of an action of a page (see EventReply).
	Note   *Note `json:"note,omitempty"`
	Forget bool  `json:"forget,omitempty"`
}

// FunctionRequest is a call of a function of the plugin from a template (see Function): the site whose page renders,
// the language of the page, and the arguments the template gave.
type FunctionRequest struct {
	Function string         `json:"function"`
	Site     Site           `json:"site"`
	Language string         `json:"language,omitempty"`
	Args     map[string]any `json:"args,omitempty"`
}

// FunctionResult is the answer of a function: a value of JSON (a text, a number, a list, an object), which the
// template gets as it is.
type FunctionResult struct {
	Value any `json:"value"`
	// MaxAge, when above 0, is for how many seconds the server shows the value (at most a day), instead of the
	// MaxAge of the Function.
	MaxAge int `json:"max_age,omitempty"`
}

// RouteRequest is a request of a visitor to a Route of the plugin, on a live server.
type RouteRequest struct {
	Site   Site   `json:"site"`
	Method string `json:"method"`
	// Path is the address below /-/plugins/<name> ("/reserve"); Query what follows the "?" ("" for nothing).
	Path  string `json:"path"`
	Query string `json:"query,omitempty"`
	// Headers are those of the request a plugin may need: Accept, Accept-Language, Content-Type, Origin and
	// Referer, and those its route names (Route.Headers), by their canonical names ("X-Hub-Signature-256"); never
	// the cookies or the credentials of the visitor.
	Headers map[string]string `json:"headers,omitempty"`
	// Body is the body of the request (in JSON as base64), at most a mebibyte.
	Body []byte `json:"body,omitempty"`
}

// RouteResponse is the answer of the plugin to a visitor.
type RouteResponse struct {
	Status int `json:"status"` // default 200
	// Headers go to the visitor where they are among Cache-Control, Content-Disposition, Content-Language,
	// Content-Type, Location (an address of the site, or of another host with http(s)) and Retry-After; the others are
	// left out. The live server adds its own, such as those of the security of its pages, and puts every answer in a
	// sandbox (Content-Security-Policy: sandbox allow-forms) but a picture other than SVG, sound, video, a font, text,
	// CSS, CSV, a calendar, JSON, PDF or bytes to save: it runs no script at the address of the site. An answer of
	// parts (Content-Type multipart/…) is answered 502.
	Headers map[string]string `json:"headers,omitempty"`
	// Body is the body of the answer (in JSON as base64), at most 8 mebibytes.
	Body []byte `json:"body,omitempty"`
}

// ErrorBody is the body of an answer that fails.
type ErrorBody struct {
	Error string `json:"error"`
}
