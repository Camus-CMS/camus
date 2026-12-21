// Package admin is the HTTP API of the editorial server (only in "editorial" mode). An editorial UI can be built on
// this API alone.
//
//	GET|PUT|DELETE /_camus/api/resources/{path...}          read, save, delete models
//	GET            /_camus/api/linkcheck                    the link check of the working tree
//	GET            /_camus/api/changes                      what differs between the working tree and the live state
//	                                                        (?against=<release>&limit=&format=text&rescan=true; or
//	                                                        ?path= for the changes at a file or folder alone;
//	                                                        ?authors=true names who wrote each change,
//	                                                        ?fields=true the fields of each page that changed)
//	GET            /_camus/api/releases/{id}/changes        what a release changed against its predecessor (?base=)
//	POST           /_camus/api/publish                      create a release (and activate it); optionally only
//	                                                        {"sites":["demo"],"paths":["/sites/demo/news"]}, with
//	                                                        "with_files" the files those pages show along; with a
//	                                                        required approval only {"emergency": "<reason>"}; with
//	                                                        "live_at" it goes live at that time (approvals_api.go);
//	                                                        role publisher, or a manager of the workspace one works
//	                                                        in (managers.go)
//	GET|POST       /_camus/api/approvals                    the four-eyes approval: the requests, submit; POST
//	                                                        …/{id}/approve|reject|withdraw|confirm (approvals_api.go);
//	                                                        who decides needs no role editor (deciders.go)
//	GET            /_camus/api/themes                       the themes (built-in and /themes/*) with their usage
//	PUT            /_camus/api/themes/{name}                upload a theme as a ZIP (role "admin")
//	GET            /_camus/api/extensions                   the installed extensions, with what they bring and who
//	                                                        uses them (extensions_api.go)
//	PUT            /_camus/api/extensions/{name}            upload an extension as a ZIP (role "admin")
//	DELETE         /_camus/api/extensions/{name}            remove an extension no site uses (role "admin"); likewise
//	                                                        DELETE /_camus/api/themes/{name}
//	GET            /_camus/api/catalog                      what the catalogs offer, and what of it is installed;
//	                                                        POST …/install installs a package of one, GET …/news
//	                                                        says what they say of those installed, POST …/review
//	                                                        has the AI service review a version (role "admin",
//	                                                        catalog_api.go, catalog_news.go, catalog_review.go)
//	GET|PUT        /_camus/api/sites/{site}/theme           read or choose the theme of a site (PUT: role "admin")
//	PUT            /_camus/api/sites/{site}/theme/settings  set the settings of the theme (role "publisher")
//	PUT            /_camus/api/sites/{site}/media/{path...} upload a media file (image, video, PDF …)
//	POST           /_camus/api/gc                           garbage collection (role "admin"; a dry run by default)
//	GET            /_camus/api/releases                     list the releases
//	GET            /_camus/api/activations                  the history: what was live when
//	GET            /_camus/api/live-servers                 what the live servers answered of a release (live.notify)
//	POST           /_camus/api/releases/{id}/activate       rollback or roll-forward
//	POST           /_camus/api/releases/{id}/checkout       bring a release back into the working tree
//	POST           /_camus/api/releases/{id}/restore        bring back a single file or folder from a release
//	GET            /_camus/api/releases/{id}/tree           a folder of a release, compared with the working tree
//	GET            /_camus/api/releases/{id}/files/{path...} a file as a release holds it (history_api.go)
//	POST           /_camus/api/drafts/save|discard          end the draft of a page in direct editing (drafts_api.go)
//	GET|PUT        /_camus/api/sites/{site}/meta/{path...}  metadata of a file or folder (meta_api.go);
//	                                                        GET|POST …/tags: the tags of a site
//	POST           /_camus/api/sites/{site}/embedded        take over what files say about themselves (media_api.go);
//	                                                        GET …/media-notices: what the media lack
//	GET            /_camus/api/sites/{site}/translations    the language versions of its pages and folders; POST
//	                                                        /_camus/api/translations makes a translation
//	                                                        (translations_api.go)
//	GET|POST       /_camus/api/site-store                   the sites: list, create; PUT …/{name},
//	                                                        POST …/{name}/rename|delete (role "admin", sites_api.go)
//	GET|POST       /_camus/api/tasks                        the tasks of the editors: list, create; GET|PATCH|DELETE
//	                                                        …/{id}, POST …/{id}/comments; GET /_camus/api/people
//	                                                        (tasks_api.go)
//	GET            /_camus/api/hints                        what Camus finds lacking; POST …/dismiss, …/restore: a
//	                                                        missing translation not needed (hints_api.go)
//	GET|PUT        /_camus/api/sites/{site}/access          who may see the pages and files of a site (access_api.go)
//	POST           /_camus/api/mcp                          the MCP server: agents read, change and publish pages with
//	                                                        the tools of the requests above (mcp.go, mcp_tools.go)
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/analytics"
	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/livenotify"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/previewlink"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/internal/trash"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/internal/workspace"
)

// The roles that the endpoints of the API require (an administrator has all of them).
const (
	RoleEditor    = "editor"
	RolePublisher = "publisher"
	RoleAdmin     = "admin"
	// RoleModerator moderates the comments of the visitors of the sites that admit it, and does nothing else (see
	// site.Site.Moderates and comments_api.go).
	RoleModerator = "moderator"
)

// API is the HTTP API of the editorial server; Register adds its routes to a mux.
type API struct {
	// Alarm lets something outside wake the loops of the deadlines and of the collected e-mails (see package alarm);
	// nil: nothing does.
	Alarm *alarm.Clock
	// TrustForwardedHost: take X-Forwarded-Host into account when comparing origins (CSRF protection).
	TrustForwardedHost bool

	modelMu   sync.Mutex // serializes the version check + writing of a model, so two saves cannot both pass the check
	a11y      a11yCache  // what the check of accessibility found on the pages, for the hints (see accessibility_api.go)
	storeMu   sync.Mutex // serializes the changes of the site store (see sites_api.go)
	Media     *media.Policy
	MaxUpload int64 // bytes, default 50 MiB
	// Quota is how much the media of a site may take (bytes, 0: no limit) unless its definition says otherwise;
	// LibraryQuota that of the library (see upload.go).
	Quota, LibraryQuota int64
	// StripLocation removes the location (GPS) from uploaded pictures.
	StripLocation bool
	// ConvertHEIC turns an upload of a HEIC or HEIF photo into a JPEG (see media.ConvertHEIC); without it such an
	// upload is refused like any type that is not allowed.
	ConvertHEIC bool
	// UploadDir is where an upload waits while it is checked ("": the temporary folder of the system).
	UploadDir string
	// Fetch fetches the files of an import from their old addresses (see wordpress_api.go); nil: a client that asks
	// only addresses on the internet (transport.PublicHTTP).
	Fetch *http.Client
	// Ratios are the aspect ratios of the crops of images ("16:9", see media.variants.ratios): the details of an image
	// show what its focal point makes of them, and the image editor offers them.
	Ratios []string
	// MaxPixels is the largest image that is edited into a new one (media.variants.max_pixels; 0: the default).
	MaxPixels int64
	// suggestions are the focal points suggested for images (see imageedit_api.go).
	suggestions focusSuggestions

	Guarded resource.ReadWriter // write access with link protection (editorial)
	// Raw is write access without link protection, for what writes a consistent whole (a checkout, a move). Like
	// Guarded it records every change in the journal (see package journal).
	Raw       resource.ReadWriter
	Publisher *publish.Publisher
	// PublishWait is how long a publish, a submission and an approval wait for their release to be prepared before they
	// answer (see preparations_api.go); 0: until it is.
	PublishWait time.Duration
	// Approval: how releases go live, directly or through a four-eyes approval (see approvals_api.go).
	Approval ApprovalPolicy
	// Sites holds the sites of the working tree, as the site store defines them (see sites_api.go).
	Sites *site.Watcher
	// Library: the virtual file system mounts the library (site.LibraryDir), the files all sites can use; without it
	// there is none, and its endpoints answer 404.
	Library bool
	Policy  *authz.Policy
	Log     *slog.Logger
	// Auth is the built-in user management (nil: not active, e.g. with gateway login).
	Auth *auth.Service
	// Visitors are the accounts of the visitors of the live sites (see visitors_api.go; nil: visitors.dir is not set).
	Visitors *visitor.Service
	// OverviewFeed reads an overview as everybody sees it on the live site, for a sample of its e-mails
	// (visitor.ErrNotOffered: it offers no subscription there); nil: no samples.
	OverviewFeed func(ctx context.Context, st *site.Site, list string) (*visitor.Feed, error)
	// LiveIssue reads an entry of a newsletter (its address) as everybody sees it on the live site in its view "mail"
	// (see theme.MailView), for the sample of the newsletter.
	LiveIssue func(ctx context.Context, st *site.Site, link string) (string, error)
	// Newsletters are the pages of a site (resource paths) that are entries of a newsletter as the working tree has
	// them, each with its newsletter; DraftIssue reads a page (its address) in its view "mail" as the working tree has
	// it. Nil: no warnings and samples of newsletters (see newsletter_api.go).
	Newsletters func(ctx context.Context, st *site.Site, pages []string) (map[string][]visitor.NewsletterEntry, error)
	DraftIssue  func(ctx context.Context, st *site.Site, link string) (string, error)
	// RequestNewsletters is Newsletters as a release has the pages (that of a request for an approval).
	RequestNewsletters func(ctx context.Context, st *site.Site, release string, pages []string) (
		map[string][]visitor.NewsletterEntry, error)
	// IssueDelay is how long an entry of a newsletter waits after it went live before it goes out.
	IssueDelay time.Duration
	// Drafts holds the drafts of direct editing (see drafts_api.go; nil: none, changes go straight into the pages).
	Drafts *draft.Store
	// Saves are the states the pages were saved in, where the audit keeps the content of every save (see
	// history_api.go; nil: it keeps none, the history of a page shows its releases only).
	Saves *journal.Saves
	// Journal returns the journal of the working tree, or of the workspace a request works in: it tells who saved a
	// page (see presence_api.go; nil: nobody is named).
	Journal func(ctx context.Context) *journal.Journal
	// presence is who has which page open in the editor (see presence_api.go).
	presence presence
	// Renderer resolves what a page shows of an area it inherits (see areas_api.go; nil: no such answer).
	Renderer *render.Renderer
	// UserSettings keeps what each person chooses for the UI (see usersettings_api.go; nil: none, everybody has the
	// defaults).
	UserSettings *usersettings.Store
	// Languages are the language packs of the working tree (see langpack.For), for the e-mails to the editors and the
	// choice of their language; nil: the built-in ones.
	Languages func() *langpack.Set
	// Tasks keeps the tasks of the editors (see tasks_api.go; nil: none, its endpoints answer 501).
	Tasks *task.Store
	// PreviewLinks keeps the preview links (see previewlinks_api.go; nil: there are none, and no endpoints for them),
	// which last PreviewLinkDays at most.
	PreviewLinks    *previewlink.Store
	PreviewLinkDays int
	// Trash keeps what the editors delete for some days, to bring it back (see trash_api.go; nil: what they delete is
	// gone at once).
	Trash *trash.Store
	// Mail sends the e-mails to the people of the editorial server (see notify.go; nil: none), whose links lead to the
	// UI at EditorialURL (https://host, without a slash at its end; "": they have none).
	Mail         *mail.Queue
	EditorialURL string
	// lastSeen remembers per user what seen wrote down last (see notify.go).
	lastSeen sync.Map
	// deadlinesWoken wakes the deadlines of the approvals (see deadlines.go), made once.
	deadlinesOnce  sync.Once
	deadlinesWoken chan struct{}
	// collecting: the users for whom e-mails wait to go out together (see digest.go), under collectMu.
	collectMu  sync.Mutex
	collecting map[string]bool
	// translations keeps the index of the language versions of the pages of each site (see translations_api.go).
	translations translation.Cache
	// Access keeps the index of who may see the pages and files of each site, in the working tree and in the releases
	// it is compared with (see access_api.go).
	Access *access.Cache
	// AI is the AI assistance (see ai_api.go; nil: none). LibraryAI are the functions the files of the library use it
	// for (the sites name theirs in their definitions).
	AI        *ai.Service
	LibraryAI []string
	// AIHelp: the help assistant answers the questions of editors (see ai_help.go).
	AIHelp bool
	// Plugins are the plugins of the server (see plugins_api.go; nil: none).
	Plugins *plugins.Host
	// ResendChannel sends a channel the pages of a site sent to it once more (see plugins.Follower.Resend; nil: no
	// plugin hears of the releases).
	ResendChannel func(plugin, site, by string)
	// LiveServers tells the live servers of every release that goes live (live.notify; nil: nobody tells them, they
	// look themselves).
	LiveServers *livenotify.Notifier
	// handbooks are the indexes of the editorial handbook by language, for the help assistant.
	handbooks handbookIndexes
	// knowledge is what the help assistant knows of the sites that ask for it (see ai_help_site.go).
	knowledge siteKnowledgeCache
	// Workspaces keeps the workspaces, parts of a site changed apart from the working tree (see workspaces_api.go; nil:
	// none). A request of somebody who works in one reads and writes it through Guarded and Raw (see need).
	Workspaces *workspace.Manager
	// SearchStatistics: where the live servers keep what visitors search for, and how many days (see search_api.go;
	// Store nil: no statistics).
	SearchStatistics struct {
		Store    objectstore.Bucket
		KeepDays int
	}
	// Analytics: the visitor statistics the live servers keep, and how many days (see analytics_api.go; Reader nil: no
	// statistics).
	Analytics struct {
		Reader   *analytics.Reader
		KeepDays int
	}
	// Audit hears of every writing request before it runs, and of how it went (see audit.go); nil: nobody.
	Audit audit.Recorder
	// Catalog fetches what the catalogs offer, and their packages (see catalog_api.go; nil: no catalog).
	Catalog *catalog.Client
	// catalogNews is what the catalogs say now of the packages installed from them (see catalog_news.go).
	catalogNews catalogNews
	// SwitchOffs are the packages installed here that their catalogs switched off, beside the releases (see
	// catalog_switchoff.go; nil: none are), and switchOffMu keeps two changes of the list apart.
	SwitchOffs  *catalog.SwitchOffWatch
	switchOffMu sync.Mutex
	// CatalogReviews keeps what the AI service found in the versions of the catalogs, beside the releases (see
	// catalog_review.go; nil: they are not kept), and reviewMu keeps two writes of its index apart.
	CatalogReviews objectstore.Bucket
	reviewMu       sync.Mutex
	// translating keeps two saves of a translation apart: each compares the text with the one the translator started
	// from, and writes the file of the part anew (see languagetexts_api.go).
	translating sync.Mutex
	// commentChecks keeps the checks of the comments by the AI service one at a time (see CheckComments).
	commentChecks sync.Mutex
	// Additions are what a program built on Core adds to the API (see additions.go).
	Additions []Addition
	// MCP: agents work through the MCP server, POST /_camus/api/mcp (see mcp.go); MCPOAuth: their apps connect with
	// the account of a person through OAuth as well (see auth/oauth.go), where Auth has the accounts.
	MCP      bool
	MCPOAuth bool
	// routes are the routes of the API, which the tools of the MCP server make their requests to, and mcpSchemas the
	// schemas of the tools, made once (see mcp.go); both are set by Register.
	routes     http.Handler
	mcpSchemas *mcp.SchemaCache
}

// Register adds the routes of the API to mux, each with the role it requires.
func (a *API) Register(mux *http.ServeMux) {
	a.routes, a.mcpSchemas = mux, mcp.NewSchemaCache() // the MCP server's, and the help assistant's (ai_tools.go)
	mux.HandleFunc("GET /_camus/api/resources/{path...}", a.need(RoleEditor, a.getResource))
	mux.HandleFunc("PUT /_camus/api/resources/{path...}", a.need(RoleEditor, a.putResource))
	mux.HandleFunc("DELETE /_camus/api/resources/{path...}", a.need(RoleEditor, a.deleteResource))
	a.registerUI(mux)
	a.registerUsers(mux)
	a.registerGroups(mux)
	a.registerVisitors(mux)
	a.registerSubscriptions(mux)
	a.registerForms(mux)
	a.registerComments(mux)
	a.registerUserSettings(mux)
	a.registerRelocate(mux)
	a.registerElements(mux)
	a.registerAreas(mux)
	a.registerFolders(mux)
	a.registerDeletion(mux)
	a.registerHistory(mux)
	a.registerDrafts(mux)
	a.registerPresence(mux)
	a.registerNotices(mux)
	a.registerTrash(mux)
	a.registerMeta(mux)
	a.registerMedia(mux)
	a.registerUploads(mux)
	a.registerSiteExport(mux)
	a.registerImageEdits(mux)
	a.registerApprovals(mux)
	a.registerCalendar(mux)
	a.registerRedirects(mux)
	a.registerPreparations(mux)
	a.registerAI(mux)
	a.registerTasks(mux)
	a.registerPreviewLinks(mux)
	a.registerHints(mux)
	a.registerAccessibility(mux)
	a.registerAccess(mux)
	a.registerSearch(mux)
	a.registerAnalytics(mux)
	a.registerWorkspaces(mux)
	a.registerMigrate(mux)
	a.registerReferring(mux)
	if a.Plugins != nil {
		a.registerPlugins(mux)
		a.registerPluginViews(mux)
	}
	a.registerChannels(mux) // without plugins: no channels
	if a.MCP {
		a.registerMCP(mux)
	}
	mux.HandleFunc("GET /_camus/api/linkcheck", a.need(RoleEditor, a.linkcheck))
	mux.HandleFunc("POST /_camus/api/publish", a.need(RoleEditor, a.publish))
	mux.HandleFunc("GET /_camus/api/themes", a.need(RoleEditor, a.listThemes))
	mux.HandleFunc("PUT /_camus/api/themes/{name}", a.needTree(RoleAdmin, a.uploadTheme))
	mux.HandleFunc("GET /_camus/api/sites/{site}/theme", a.need(RoleEditor, a.getSiteTheme))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/theme", a.need(RoleAdmin, a.setSiteTheme))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/theme/settings", a.need(RoleEditor, a.setSiteSettings))
	a.registerExtensions(mux)
	a.registerTypes(mux)
	a.registerCatalog(mux)
	a.registerLanguages(mux)
	a.registerLanguageTexts(mux)
	a.registerSiteConfig(mux)
	a.registerSiteStore(mux)
	a.registerSitePeople(mux)
	a.registerPartPeople(mux)
	mux.HandleFunc("POST /_camus/api/gc", a.need(RoleAdmin, a.gc))
	mux.HandleFunc("GET /_camus/api/changes", a.need(RoleEditor, a.changes))
	mux.HandleFunc("GET /_camus/api/releases/{id}/changes", a.needDecider(a.releaseChanges))
	mux.HandleFunc("GET /_camus/api/releases", a.need(RoleEditor, a.releases))
	mux.HandleFunc("GET /_camus/api/activations", a.need(RoleEditor, a.activations))
	mux.HandleFunc("GET /_camus/api/live-servers", a.need(RoleEditor, a.liveServers))
	mux.HandleFunc("POST /_camus/api/releases/{id}/activate", a.need(RolePublisher, a.activate))
	mux.HandleFunc("POST /_camus/api/releases/{id}/checkout", a.needTree(RolePublisher, a.checkout))
	mux.HandleFunc("POST /_camus/api/releases/{id}/restore", a.need(RoleEditor, a.restore))
	mux.HandleFunc("GET /_camus/api/releases/{id}/tree", a.need(RoleEditor, a.releaseTree))
	a.registerAdditions(mux)
}

type handler func(w http.ResponseWriter, r *http.Request, who *authz.Principal)

// need serves a request of who has role, inside the workspace they work in (see package workspace): what it reads and
// writes through Guarded and Raw is that workspace then. Every writing route goes through need or needTree: that is how
// the audit hears of every writing request (see audit.go).
func (a *API) need(role string, next handler) http.HandlerFunc { return a.serve(role, true, next) }

// needTree serves a request of who has role in the working tree, whatever workspace they work in: what concerns the
// working tree as a whole (a checkout of a release) or lies in no site (the site store, themes, extensions).
func (a *API) needTree(role string, next handler) http.HandlerFunc { return a.serve(role, false, next) }

func (a *API) serve(role string, inWorkspace bool, next handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writes := !safeMethod(r.Method)
		if writes && !a.sameOrigin(r) {
			a.denied(r, nil, "foreign_origin")
			writeErr(w, http.StatusForbidden, errors.New("cross-origin request refused"))
			return
		}
		who, err := a.require(r, role)
		if err != nil && writes {
			a.denied(r, who, deniedReason(err))
		}
		switch {
		case errors.Is(err, authz.ErrUnauthenticated):
			writeErr(w, http.StatusUnauthorized, err)
		case errors.Is(err, authz.ErrPasswordChange):
			writeJSON(
				w,
				http.StatusForbidden,
				map[string]string{
					"error": "You have to change your password first.",
					"code":  "password_change_required",
				},
			)
		case err != nil:
			writeErr(w, http.StatusForbidden, err)
		default:
			// whoever makes the request is who the journal records for what it writes
			r = r.WithContext(authz.WithPrincipal(r.Context(), who))
			if writes { // the audit hears of it before anything happens, and of how it went (see audit.go)
				started, end, err := a.startRequest(r, who)
				if err != nil {
					writeMessage(w, http.StatusServiceUnavailable,
						"The change cannot be recorded right now, so it is not made. Please try again later.")
					return
				}
				status := &statusWriter{ResponseWriter: w}
				r, w = started, status
				defer func() { end(status.Status()) }()
			}
			a.seen(r.Context(), who) // where the e-mails reach them through a gateway
			if inWorkspace && a.Workspaces != nil {
				ctx, err := a.Workspaces.Enter(r.Context(), who)
				if err != nil {
					a.fail(w, r, err)
					return
				}
				r = r.WithContext(ctx)
			}
			next(w, r, who)
			// Any write may have touched the site store (a restore, a checkout, a file saved through /resources): the
			// next request sees the sites as they are now. Unchanged files are not read again (see site.Watcher).
			if !safeMethod(r.Method) && a.Sites != nil {
				if err := a.Sites.Reload(r.Context()); err != nil {
					a.Log.WarnContext(r.Context(), "read the site store", "err", err)
				}
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeMessage(w, status, err.Error())
}

// writeMessage answers with a message for a person: a sentence the UI shows as it is (and translates).
func writeMessage(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		ref *linkcheck.ReferencedError
		bl  *publish.BrokenLinksError
		th  *publish.ThemeError
		ae  *publish.AccessibilityError
		pc  *publish.PluginCheckError
		sp  *publish.SitesError
		rp  *publish.RestoreProblemsError
		ex  *publish.ExternalChangesError
		pe  *publish.PendingError
		he  *publish.HeldError
		wc  *conflictsError
		tc  *workspace.TreeChangedError
	)
	switch {
	case errors.As(err, &sp):
		problems := make([]string, 0, len(sp.Problems))
		for _, p := range sp.Problems {
			problems = append(problems, p.String())
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": sp.Error(), "site_problems": problems})
	case errors.As(err, &rp):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": rp.Error(), "problems": rp.Strings()})
	case errors.As(err, &ex):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": ex.Error(), "external": ex.Total, "external_paths": ex.Paths,
		})
	case errors.As(err, &pe):
		writeJSON(w, http.StatusConflict, map[string]any{"error": pe.Error(), "pending": pe.Requests})
	case errors.As(err, &he):
		writeJSON(w, http.StatusConflict, map[string]any{"error": he.Error(), "held": he.Requests, "code": "held"})
	case errors.Is(err, publish.ErrPastTime), errors.Is(err, publish.ErrNoTime), errors.Is(err, errBadTime),
		errors.Is(err, errTimeAndEmergency):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, publish.ErrNotScheduled):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, errReplaceNotYours):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, errApprovalRequired), errors.Is(err, errNeverLive):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "approval_required"})
	case errors.Is(err, errNoEmergency),
		errors.Is(err, publish.ErrOwnRequest),
		errors.Is(err, publish.ErrOwnChanges):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, publish.ErrRequestNotFound), errors.Is(err, trash.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, errNoRequirement):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "rules"})
	case errors.Is(err, publish.ErrAgreedAlready):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "agreed"})
	case errors.Is(err, publish.ErrApprovedFor):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "approved_for"})
	case errors.Is(err, publish.ErrRequestDecided),
		errors.Is(err, publish.ErrNotEmergency),
		errors.Is(err, publish.ErrStale),
		errors.Is(err, publish.ErrPreparing),
		errors.Is(err, publish.ErrApproving):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, publish.ErrApprovalsChanged):
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": err.Error(), "code": "approvals_changed",
		})
	case errors.Is(err, publish.ErrPreparationNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, errNeedsAdmin):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, errBehindFunctions):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "behind_functions"})
	case errors.Is(err, workspace.ErrOutside):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "outside_workspace"})
	case errors.Is(err, workspace.ErrLocked):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "workspace_locked"})
	case errors.Is(err, workspace.ErrNotMember), errors.Is(err, errNeedsPublisher), errors.Is(err, errHoldsUnseen):
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, errNotReviewer):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "not_reviewer"})
	case errors.Is(err, errUnseenChanges):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "unseen"})
	case errors.Is(err, errTakeOwnChanges):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "own_changes"})
	case errors.Is(err, errNotManager):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "not_manager"})
	case errors.Is(err, errDiscardOthers):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "others_changes"})
	case errors.Is(err, workspace.ErrStale), errors.Is(err, errDraftStale):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "merge_stale"})
	case errors.Is(err, workspace.ErrNoConflict), errors.Is(err, errNotSavedMeanwhile):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "no_conflict"})
	case errors.Is(err, errNotMergeable):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "code": "not_mergeable"})
	case errors.Is(err, errMergeChoices):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "code": "merge_choices"})
	case errors.Is(err, workspace.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, workspace.ErrExists):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, workspace.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.As(err, &wc):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": wc.Error(), "code": "workspace_conflicts", "conflicts": wc.Paths,
		})
	case errors.As(err, &tc):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": tc.Error(), "code": "working_tree_changed", "changed": tc.Paths,
		})
	case errors.Is(err, access.ErrNeedsPublisher):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "access_needs_publisher"})
	case errors.Is(err, access.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, errNoDrafts), errors.Is(err, publish.ErrNoSearch):
		writeErr(w, http.StatusNotImplemented, err)
	case errors.Is(err, publish.ErrNotInRelease):
		writeErr(w, http.StatusNotFound, err)
	case errors.As(err, &ref):
		from, unseen := a.seenOnly(authz.PrincipalFrom(r.Context()), ref.From)
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": ref.Error(), "referenced_by": orEmpty(from), "referenced_unseen": unseen,
		})
	case errors.As(err, &bl):
		report, unseen := a.seenLinkReport(authz.PrincipalFrom(r.Context()), bl.Report)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": bl.Error(), "report": report, "unseen": unseen,
		})
	case errors.As(err, &th):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": th.Error(), "problems": th.Problems})
	case errors.As(err, &ae):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": ae.Error(), "accessibility": ae.Pages})
	case errors.As(err, &pc):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": pc.Error(), "plugin_checks": pc.Findings})
	case errors.Is(err, theme.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, theme.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, publish.ErrInvalidPath), errors.Is(err, publish.ErrUnknownSite):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, publish.ErrPathNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, publish.ErrNothingToPublish),
		errors.Is(err, publish.ErrBeingPrepared),
		errors.Is(err, publish.ErrConflict),
		errors.Is(err, publish.ErrNoBaseRelease):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, publish.ErrUnsealed): // the release store was written past the editorial server
		a.Log.ErrorContext(r.Context(), "nothing is built on a release without a seal that checks", "path", r.URL.Path,
			"err", err)
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, linkcheck.ErrInvalidModel):
		writeErr(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, resource.ErrNotFound), errors.Is(err, publish.ErrReleaseNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, authz.ErrForbidden): // such as a write outside the sites of a token (authz.ErrOutsideSites)
		writeErr(w, http.StatusForbidden, err)
	case errors.Is(err, resource.ErrReadOnly), errors.Is(err, resource.ErrExists), errors.Is(err, resource.ErrChanged):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, resource.ErrNoEmptyFolders):
		writeErr(w, http.StatusNotImplemented, err)
	default:
		a.Log.ErrorContext(r.Context(), "admin request failed", "path", r.URL.Path, "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("internal server error"))
	}
}

func resPath(r *http.Request) string { return "/" + r.PathValue("path") }

// errNeedsAdmin: an editing endpoint was asked to write a file that only an administrator may change (see mayWrite).
var errNeedsAdmin = errors.New("only an administrator may change theme files, extensions and the site settings")

// errBehindFunctions: a new file of a site below the prefix of its functions (see site.Site.Functions), which the live
// server would never show.
var errBehindFunctions = errors.New("the live server has the functions of the site there (functions_prefix), " +
	"so no page or file can lie there")

// mayWrite says whether who may create, change or delete the file at resourcePath through an editing endpoint (role
// "editor"). Editors work on the content of the sites. Two kinds of files decide what a site looks like and what runs
// in the origin of the editorial UI, and stay with administrators, as their own endpoints already require:
//   - theme files (/themes/…) and anything that lies in no site. Theme templates and scripts run in the editorial
//     origin (preview, direct editing) with the session of whoever looks at them, so writing one is as powerful as
//     being an administrator (see uploadTheme).
//   - the site settings (_site.yaml in the root of a site): they choose the theme (setSiteTheme, admin) and hold its
//     settings (setSiteSettings, publisher, which keeps that endpoint).
//
// Names are compared without regard to case, which only refuses more: what stays with administrators does in every
// spelling.
//
// Inside a workspace (see package workspace) only what lies in its paths can be changed, by anybody; with an API token
// limited to sites, only what lies in them; in a part with people of its own, only what they may change (see
// site.Registry.Bars), and in a hidden part they do not see nothing: its names are not free (workspace.ErrNotFree).
// Whatever writes several files asks first, so it is refused as a whole instead of stopping halfway.
func (a *API) mayWrite(ctx context.Context, who *authz.Principal, resourcePath string) error {
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return err
	}
	if inside := workspace.From(ctx); inside != nil && !inside.Covers(a.sites(), cleaned) {
		return fmt.Errorf("%w: %s", workspace.ErrOutside, cleaned)
	}
	if a.sites().Unseen(who, cleaned) { // a hidden part they do not see: its names are not free (see workspace.Switch)
		return fmt.Errorf("%w: %s", workspace.ErrNotFree, path.Base(cleaned))
	}
	if err := a.sites().Bars(who, cleaned); err != nil {
		return fmt.Errorf("%w: %s", err, cleaned)
	}
	if err := a.notBehindFunctions(ctx, cleaned); err != nil {
		return err
	}
	if who.Has(RoleAdmin) {
		return nil
	}
	lower := strings.ToLower(cleaned)
	for _, root := range []string{"/themes", theme.ExtensionsDir} {
		// templates and assets run in the origin of the editorial UI
		if lower == root || strings.HasPrefix(lower, root+"/") {
			return fmt.Errorf("%w: %s", errNeedsAdmin, cleaned)
		}
	}
	contentSite := a.sites().ForResource(cleaned)
	if contentSite == nil {
		return fmt.Errorf("%w: %s", errNeedsAdmin, cleaned)
	}
	if relative, ok := contentSite.Rel(cleaned); ok {
		switch strings.ToLower(relative) {
		case "/" + theme.SiteFile, "/_site.yml":
			return fmt.Errorf("%w: %s", errNeedsAdmin, cleaned)
		}
	}
	return nil
}

// notBehindFunctions refuses a new file of a site below the prefix of its functions (site.Site.BehindFunctions); one
// that is there already, from before the site had the prefix, may still be changed, moved away and deleted.
func (a *API) notBehindFunctions(ctx context.Context, resourcePath string) error {
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil || contentSite.IsLibrary() {
		return nil
	}
	relative, ok := contentSite.Rel(resourcePath)
	if !ok || !contentSite.BehindFunctions(relative) {
		return nil
	}
	if there, err := a.Guarded.Exists(ctx, resourcePath); err == nil && there {
		return nil
	}
	return fmt.Errorf("%w: %s", errBehindFunctions, relative)
}

func (a *API) getResource(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath := resPath(r)
	if a.refuseDefinition(w, who, resourcePath) {
		return
	}
	if resourcePath == "/" || strings.HasSuffix(r.URL.Path, "/") {
		entries, err := a.Guarded.List(r.Context(), resourcePath)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		// Title and Type: of an internal page of the folder (_footer.yaml), which the list of pages leaves out, so that
		// the content list names it as its editors do.
		type e struct {
			Name  string `json:"name"`
			Dir   bool   `json:"dir"`
			Title string `json:"title,omitempty"`
			Type  string `json:"type,omitempty"`
		}
		out := make([]e, 0, len(entries))
		for _, x := range entries {
			entry := e{Name: x.Name, Dir: x.IsDir}
			if internal := path.Join(resourcePath, x.Name); !x.IsDir && strings.HasPrefix(x.Name, "_") &&
				model.IsModelFile(internal) {
				entry.Title, entry.Type = pageTitleAndType(r.Context(), a.Guarded, internal)
			}
			out = append(out, entry)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	loaded, err := a.Guarded.Get(r.Context(), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", `"`+loaded.Version+`"`)
	_, _ = w.Write(loaded.Data) //nolint:gosec // G705: YAML, which nosniff keeps from being read as HTML
}

func (a *API) putResource(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if model.InMeta(resPath(r)) {
		writeErr(w, http.StatusBadRequest, errMetadataAlone)
		return
	}
	if err := a.mayWrite(r.Context(), who, resPath(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	if err := a.Guarded.Put(r.Context(), resPath(r), data); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "resource saved", "path", resPath(r), "user", who.User)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteResource(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if model.InMeta(resPath(r)) { // a file takes them along (see dropMeta)
		writeErr(w, http.StatusBadRequest, errMetadataAlone)
		return
	}
	if a.sites().Hides(who, resPath(r)) { // not there for them (see workspace.Switch.Delete)
		a.fail(w, r, resource.ErrNotFound)
		return
	}
	if err := a.mayWrite(r.Context(), who, resPath(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	cleaned, err := resource.Clean(resPath(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// a page goes alone, a file with its metadata
	kind, files := trash.KindPage, []string{cleaned}
	if !model.IsModelFile(cleaned) {
		kind = trash.KindFile
		if meta := a.metaOfDeleted(r.Context(), cleaned); meta != "" {
			files = append(files, meta)
		}
	}
	kept, err := a.toTrash(r.Context(), who, trash.Item{Kind: kind, Path: cleaned}, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Guarded.Delete(r.Context(), cleaned); err != nil {
		a.untrash(r.Context(), kept)
		a.fail(w, r, err)
		return
	}
	if kind == trash.KindPage {
		a.dropDrafts(r.Context(), cleaned)
	} else {
		a.dropMeta(r.Context(), cleaned) // a file takes its metadata along
	}
	a.Log.InfoContext(r.Context(), "resource deleted", "path", cleaned, "user", who.User, "trash", kept.ID)
	writeJSON(w, http.StatusOK, kept)
}

func (a *API) linkcheck(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	rep, err := linkcheck.Check(r.Context(), a.Guarded, a.sites())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// publish creates a release from the working tree (POST /_camus/api/publish). Without paths or sites it publishes
// everything; with them it publishes only those parts (a partial publish). "dry_run" only reports what would happen,
// and "rescan" makes it read every file again instead of trusting remembered hashes. Problems such as broken links come
// back in a form the UI can show. Where an approval is required (and from a workspace with reviewers), a release goes
// live only through one (see approvals_api.go), or in an emergency: "emergency" says why, and only the emergency roles
// may. "live_at" schedules
// the release to go live at that time instead (where no approval is required; see publish/schedule.go): it waits as a
// request, which takes along those it meets with "replace" (and "replace_held"), as a submission does. Publishers
// publish, and the managers of a workspace without reviewers what they work in (see mayPublish).
func (a *API) publish(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.allowPublish(w)
	if !a.mayPublish(r.Context(), who) {
		a.fail(w, r, errNeedsPublisher)
		return
	}
	var in struct {
		Message     string   `json:"message"`
		Activate    *bool    `json:"activate"`
		Sites       []string `json:"sites"`        // partial publish: whole sites
		Paths       []string `json:"paths"`        // partial publish: directories or files
		DryRun      bool     `json:"dry_run"`      // only check and show what would change; write nothing
		Rescan      bool     `json:"rescan"`       // throw away the hash cache and read every file again
		Emergency   string   `json:"emergency"`    // why it goes live without an approval (only where one is required)
		LiveAt      string   `json:"live_at"`      // when it goes live: a request that waits for its time
		Replace     bool     `json:"replace"`      // a schedule replaces the waiting requests it meets
		ReplaceHeld bool     `json:"replace_held"` // ... those with a time ahead as well
		WithFiles   bool     `json:"with_files"`   // the files the chosen pages show go along (see withFiles)
	}
	if !readBody(w, r, &in) {
		return
	}
	at, err := liveAt(in.LiveAt)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if in.WithFiles {
		in.Paths = a.withFiles(r.Context(), in.Paths)
	}
	activate := in.Activate == nil || *in.Activate
	emergency := strings.TrimSpace(in.Emergency)
	required := a.approvalRequired(r.Context())
	// what who may not see stays as it is live; the publisher reads every site for the rest (see narrow)
	narrowed := publish.Options{Sites: in.Sites, Paths: in.Paths}
	if err := a.narrow(r.Context(), who, &narrowed, a.publishing(r.Context(), who)); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Sites, in.Paths = narrowed.Sites, narrowed.Paths
	ctx := site.WithAllSites(r.Context())
	if !at.IsZero() {
		switch {
		case emergency != "":
			a.fail(w, r, errTimeAndEmergency)
		case required:
			a.fail(w, r, errApprovalRequired)
		default:
			if in.Rescan {
				a.Publisher.ResetHashes()
			}
			options := publish.Options{
				Author: who.User, Message: in.Message, Sites: in.Sites, Paths: in.Paths, LiveAt: at,
			}
			a.beginRequest(w, r, who, options, replacing{all: in.Replace, held: in.ReplaceHeld}, in.DryRun,
				a.Publisher.BeginSchedule)
		}
		return
	}
	if required && activate && !in.DryRun {
		switch {
		case emergency == "":
			a.fail(w, r, errApprovalRequired)
			return
		case !a.mayPublishInEmergency(required, who):
			a.fail(w, r, errNoEmergency)
			return
		}
	} else {
		emergency = ""
	}
	if in.Rescan {
		a.Publisher.ResetHashes()
	}
	if in.DryRun {
		selection := publish.Options{Sites: in.Sites, Paths: in.Paths}
		if err := a.fromWorkspace(r.Context(), &selection); err != nil {
			a.fail(w, r, err)
			return
		}
		diff, err := a.Publisher.Preview(a.unseeing(ctx, who), a.Guarded, selection, queryLimit(r))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		a.narrowDiff(who, diff)
		// the waiting requests it meets, which a schedule of the same changes would replace (see beginRequest)
		_, waiting, err := a.Publisher.Replacing(ctx, selection, nil)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		replaces := make([]replacedRequest, 0, len(waiting))
		for _, request := range waiting {
			replaces = append(replaces, a.replacedOf(who, request))
		}
		a.maskHeld(ctx, who, diff, waiting)
		writeJSON(w, http.StatusOK, map[string]any{
			"dry_run": true, "valid": true, "diff": diff, "replaces": replaces, "mailings": a.mailingsOf(ctx, diff),
			"missing_packs": a.packsOfPublish(who, diff), "accessibility": a.accessibilityOfPublish(ctx, diff),
		})
		return
	}
	options := publish.Options{
		Author: who.User, Message: in.Message, Activate: activate, Sites: in.Sites, Paths: in.Paths,
	}
	if err := a.fromWorkspace(r.Context(), &options); err != nil {
		a.fail(w, r, err)
		return
	}
	var release *publish.Release
	prepared := true
	if emergency != "" {
		release, err = a.Publisher.EmergencyPublish(ctx, a.Guarded, options, emergency)
	} else if release, err = a.Publisher.Begin(ctx, a.Guarded, options); err == nil {
		var done *publish.Release
		if done, prepared, err = a.waitPrepared(r, release.ID); prepared {
			release = done
		}
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "published", "release", release.ID, "user", who.User, "activate", activate,
		"prepared", prepared, "emergency", emergency)
	out := map[string]any{
		"id":        release.ID,
		"files":     release.Files,
		"activated": activate && prepared,
		"partial":   len(release.Paths) > 0,
		"emergency": emergency != "",
	}
	if len(release.Paths) > 0 {
		out["paths"] = release.Paths
	}
	if !prepared { // the image variants are being made: it goes live once they are, if it is to
		out["preparing"], out["activate"] = true, activate
		writeJSON(w, http.StatusAccepted, out)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// releaseView is a release as who sees it in the list (see seenRelease): Unseen counts the paths of a partial publish
// left out because they lie where they do not see.
type releaseView struct {
	publish.ReleaseInfo
	Unseen int `json:"unseen,omitempty"`
}

// seenRelease says whether who sees a release in the lists of the releases, the activations and the preparations, and
// what of its paths. One of the whole working tree they see as it is, their sites changed with it. One of paths (a
// partial publish) they see as a request (see seesRequest): none of the paths in or around a site they may not see,
// and some outside the hidden parts they do not see, which it leaves out and counts. A release of a site or a hidden
// part they do not see would tell them what changed there, by whom, and why.
func (a *API) seenRelease(who *authz.Principal, paths []string) (seen []string, unseen int, ok bool) {
	if len(paths) == 0 {
		return nil, 0, true
	}
	reg := a.sites()
	if slices.ContainsFunc(paths, func(p string) bool { return reg.ConcealsSites(who, p) }) {
		return nil, 0, false
	}
	seen, unseen = a.seenOnly(who, paths)
	return seen, unseen, len(seen) > 0
}

func (a *API) releases(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	infos, err := a.Publisher.Store.ListReleases(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	byID := make(map[string]publish.ReleaseInfo, len(infos))
	for _, info := range infos {
		byID[info.ID] = info
	}
	sees := func(id string) bool { // one that is gone: as far as who can tell
		info, ok := byID[id]
		if ok {
			_, _, ok = a.seenRelease(who, info.Paths)
			return ok
		}
		return true
	}
	out := make([]releaseView, 0, len(infos)) // "[]" instead of "null"
	for _, info := range infos {
		seen, unseen, ok := a.seenRelease(who, info.Paths)
		if !ok {
			continue
		}
		// the release it came from, as far as who sees: one they do not see gives way to its own
		for steps := 0; info.Parent != "" && !sees(info.Parent) && steps < len(infos); steps++ {
			info.Parent = byID[info.Parent].Parent
		}
		info.Paths = seen
		out = append(out, releaseView{ReleaseInfo: info, Unseen: unseen})
	}
	writeJSON(w, http.StatusOK, out)
}

// activations is the history of what went live when, without the releases who does not see (see seenRelease).
func (a *API) activations(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	history, err := a.Publisher.Store.History(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	infos, err := a.Publisher.Store.ListReleases(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pathsOf := make(map[string][]string, len(infos))
	for _, info := range infos {
		pathsOf[info.ID] = info.Paths
	}
	out := make([]publish.Activation, 0, len(history))
	for _, activation := range history {
		if _, _, ok := a.seenRelease(who, pathsOf[activation.ReleaseID]); ok {
			out = append(out, activation)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// liveServers is what the live servers answered when they were told of the last release that went live: whether each
// serves it. Configured is false where the editorial server tells them nothing (live.notify.servers).
func (a *API) liveServers(w http.ResponseWriter, _ *http.Request, _ *authz.Principal) {
	type answer struct {
		Configured bool `json:"configured"`
		*livenotify.Status
	}
	if a.LiveServers == nil {
		writeJSON(w, http.StatusOK, answer{})
		return
	}
	out := answer{Configured: true}
	if last, ok := a.LiveServers.Last(); ok {
		out.Status = &last
	}
	writeJSON(w, http.StatusOK, out)
}

// activate makes a release live: the way back to an earlier state (rollback) or forward again. Where an approval is
// required, only a release that was live before: it was approved then (or published while none was required).
func (a *API) activate(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in)
	}
	id := r.PathValue("id")
	if a.refuseWithheld(w, who, "/") { // a release makes every site live as it holds it
		return
	}
	required, err := a.activationNeedsApproval(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if required {
		history, err := a.Publisher.Store.History(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		wasLive := func(activation publish.Activation) bool { return activation.ReleaseID == id }
		if !slices.ContainsFunc(history, wasLive) {
			a.fail(w, r, errNeverLive)
			return
		}
	}
	if err := a.Publisher.Activate(r.Context(), id, who.User, in.Reason); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "release activated", "release", id, "user", who.User, "reason", in.Reason)
	writeJSON(w, http.StatusOK, map[string]string{"active": id})
}

// checkout brings a release back into the working tree. It writes every site as the release holds it, so only who
// sees and publishes all of them may do it, as only they make a release live (see activate). It writes the site
// definitions, themes and extensions too: a file of those it changes refuses the checkout of who may not change it
// (see mayWrite), as a restore of the file would be refused.
func (a *API) checkout(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.refuseConcealed(w, who, "/") || a.refuseWithheld(w, who, "/") {
		return
	}
	options := publish.CheckoutOptions{
		Prune: r.URL.Query().Get("prune") == "true",
		Check: func(p string) error { return a.mayWrite(r.Context(), who, p) },
	}
	written, deleted, err := a.Publisher.Checkout(r.Context(), r.PathValue("id"), a.Raw, options)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "release checked out", "release", r.PathValue("id"), "user", who.User,
		"prune", options.Prune)
	writeJSON(w, http.StatusOK, map[string]int{"written": written, "deleted": deleted})
}

// gc: dry_run is the default; something is only deleted with an explicit "dry_run": false.
func (a *API) gc(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		DryRun                    *bool  `json:"dry_run"`
		Grace                     string `json:"grace"`
		KeepLast                  int    `json:"keep_last"`
		PruneUnactivatedOlderThan string `json:"prune_unactivated_older_than"`
		PruneActivatedOlderThan   string `json:"prune_activated_older_than"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	dur := func(s string) (time.Duration, error) {
		if s == "" {
			return 0, nil
		}
		return time.ParseDuration(s)
	}
	opts := publish.GCOptions{DryRun: in.DryRun == nil || *in.DryRun, KeepLast: in.KeepLast}
	var err error
	if opts.Grace, err = dur(in.Grace); err == nil {
		if opts.PruneUnactivatedOlderThan, err = dur(in.PruneUnactivatedOlderThan); err == nil {
			opts.PruneActivatedOlderThan, err = dur(in.PruneActivatedOlderThan)
		}
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rep, err := a.Publisher.GC(r.Context(), opts)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "gc", "user", who.User, "dry_run", rep.DryRun,
		"releases_pruned", len(rep.ReleasesPruned),
		"blobs", rep.BlobsRemoved, "trees", rep.TreesRemoved, "bytes", rep.BytesFreed)
	writeJSON(w, http.StatusOK, rep)
}

// ---- Themes -------------------------------------------------------------------

type themeInfo struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	theme.PackageFields
	Builtin bool `json:"builtin"`
	// the extension the theme comes with (choosing the theme uses it on the site)
	Extension string   `json:"extension,omitempty"`
	UsedBy    []string `json:"used_by"`
	Error     string   `json:"error,omitempty"`
	// Origin: the catalog the theme was installed from (see catalog_api.go); none for one installed by hand.
	Origin *packageOrigin `json:"origin,omitempty"`
}

// siteThemes: name of the active theme per site in the working tree.
func (a *API) siteThemes(r *http.Request) (map[string][]string, error) {
	used := map[string][]string{}
	for _, contentSite := range a.admittedSites(authz.PrincipalFrom(r.Context())) {
		cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
		if err != nil {
			return nil, err
		}
		n := cfg.ThemeName()
		used[n] = append(used[n], contentSite.Name)
	}
	return used, nil
}

func (a *API) listThemes(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	used, err := a.siteThemes(r)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	out := []themeInfo{}
	if b, err := theme.BuiltinTheme(); err == nil {
		out = append(out, themeInfo{
			Name: theme.Builtin, Title: b.Manifest.Title, Version: b.Manifest.Version,
			Description: b.Manifest.Description, Builtin: true, UsedBy: nonNil(used[theme.Builtin]),
		})
	}
	entries, err := a.Guarded.List(r.Context(), "/themes")
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		a.fail(w, r, err)
		return
	}
	describe := func(name, dir, extension string) {
		info := themeInfo{Name: name, Extension: extension, UsedBy: nonNil(used[name])}
		if loaded, err := a.Guarded.Get(r.Context(), dir+"/theme.yaml"); err != nil {
			info.Error = "theme.yaml is missing"
		} else if man, err := theme.ParseManifest(loaded.Data); err != nil {
			info.Error = err.Error()
		} else {
			info.Title, info.Version, info.Description = man.Title, man.Version, man.Description
			info.PackageFields = man.PackageFields
		}
		out = append(out, info)
	}
	own := map[string]bool{}
	for _, e := range entries {
		if e.IsDir {
			own[e.Name] = true
			describe(e.Name, "/themes/"+e.Name, "")
			origin, err := a.origin(r.Context(), theme.KindTheme, e.Name)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			out[len(out)-1].Origin = origin
		}
	}
	// The themes of the extensions: a name under /themes wins (see theme.FindTheme), so a theme of that name in an
	// extension is not offered.
	extensions, err := theme.ListExtensions(r.Context(), a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, x := range extensions {
		themes, err := a.Guarded.List(r.Context(), path.Join(theme.ExtensionsDir, x, "themes"))
		if err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.fail(w, r, err)
			return
		}
		for _, e := range themes {
			if e.IsDir && !own[e.Name] {
				own[e.Name] = true
				describe(e.Name, path.Join(theme.ExtensionsDir, x, "themes", e.Name), x)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// nonNil is s, or an empty list for none (JSON [], not null).
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// uploadTheme: PUT /themes/{name} with a ZIP as the body. The theme is unpacked and compiled as a trial, and checked
// with every site that uses it (a version that would give a site a problem it does not have now is refused, 422 with
// the problems; one that changes their pages asks first, see confirmMigration); only then is a theme of the same name
// in the working tree replaced, and the pages of those sites migrated. Live only changes with the next publish.
func (a *API) uploadTheme(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	name := r.PathValue("name")
	if !theme.ValidName(name) || name == theme.Builtin {
		writeErr(
			w,
			http.StatusBadRequest,
			errors.New("invalid theme name (a-z, 0-9, - and _; \""+theme.Builtin+"\" is reserved)"),
		)
		return
	}
	if _, ext, err := theme.FindTheme(r.Context(), a.Guarded, name); err == nil && ext != "" {
		writeErr(
			w,
			http.StatusConflict,
			fmt.Errorf("the extension %s brings a theme %q already; choose another name", ext, name),
		)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, catalog.MaxPackageSize))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	_, files, err := theme.ReadZip(data, theme.DefaultZipLimits, theme.KindTheme)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pkg, err := theme.LoadPackage(r.Context(), theme.KindTheme, name, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	users, ok := a.checkUpload(w, r, pkg, files)
	if !ok || !a.confirmMigration(w, r, pkg, users, files) {
		return
	}
	if err := a.replaceDir(r.Context(), "/themes/"+name, files); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(),
		"theme uploaded",
		"theme", name,
		"version", pkg.Version,
		"files", len(files),
		"user", who.User,
	)
	out := map[string]any{"name": name, "title": pkg.Title, "version": pkg.Version, "files": len(files)}
	a.migrated(r, who, pkg, users, out)
	writeJSON(w, http.StatusCreated, out)
}

// replaceDir replaces everything under dir in the working tree with files (relative path → content).
func (a *API) replaceDir(ctx context.Context, dir string, files map[string][]byte) error {
	var old []string
	collect := func(resourcePath string) error { old = append(old, resourcePath); return nil }
	if err := resource.WalkFiles(ctx, a.Guarded, dir, collect); err != nil {
		return err
	}
	for _, p := range old {
		if err := a.Guarded.Delete(ctx, p); err != nil {
			return err
		}
	}
	for _, relativePath := range theme.SortedPaths(files) {
		if err := a.Guarded.Put(ctx, path.Join(dir, relativePath), files[relativePath]); err != nil {
			return err
		}
	}
	return nil
}

// sites returns the sites of the working tree as they are now.
func (a *API) sites() *site.Registry { return a.Sites.Registry() }

func (a *API) siteOf(w http.ResponseWriter, r *http.Request) *site.Site {
	name := r.PathValue("site")
	if contentSite := a.sites().Site(name); contentSite != nil && contentSite.Admits(authz.PrincipalFrom(r.Context())) {
		return contentSite
	}
	writeErr(w, http.StatusNotFound, errors.New("unknown site "+name))
	return nil
}

// filesSiteOf is siteOf for what works on the files of a site and of the library alike: the media and their metadata
// and tags, the folders, uploads. The name "library" (site.LibraryName) stands for the library.
func (a *API) filesSiteOf(w http.ResponseWriter, r *http.Request) *site.Site {
	if r.PathValue("site") != site.LibraryName {
		return a.siteOf(w, r)
	}
	if !a.Library {
		writeErr(w, http.StatusNotFound, errors.New("there is no library: the virtual file system does not mount "+
			site.LibraryDir))
		return nil
	}
	return a.sites().Library()
}

func (a *API) getSiteTheme(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	name := cfg.ThemeName()
	siteTheme, err := theme.LoadByName(r.Context(), a.Guarded, name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"site":            contentSite.Name,
		"theme":           name,
		"version":         siteTheme.Manifest.Version,
		"settings_schema": siteTheme.Manifest.Settings,
		// the descriptions of the settings in further languages
		"translations": siteTheme.Manifest.Translations,
		"settings":     siteTheme.Manifest.Resolve(cfg.Settings), // effective values (defaults + site)
		"overrides":    cfg.Settings,                             // only those set in _site.yaml
	})
}

func (a *API) writeSiteConfig(ctx context.Context, contentSite *site.Site, cfg *theme.SiteConfig) error {
	data, err := cfg.Marshal(contentSite)
	if err != nil {
		return err
	}
	return a.Guarded.Put(ctx, theme.SiteFilePath(contentSite), data)
}

// setSiteTheme: PUT {"theme":"paper"}. Settings that the new theme does not
// know (or that have an invalid value) are dropped.
func (a *API) setSiteTheme(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Theme string `json:"theme"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Theme == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`body must be {"theme": "<name>"}`))
		return
	}
	siteTheme, err := theme.LoadByName(r.Context(), a.Guarded, in.Theme)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	kept, dropped := keepValidSettings(siteTheme.Manifest, cfg.Settings)
	cfg.Theme, cfg.Settings = in.Theme, kept
	if err := a.writeSiteConfig(r.Context(), contentSite, cfg); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "site theme changed", "site", contentSite.Name, "theme", in.Theme, "user", who.User)
	writeJSON(
		w,
		http.StatusOK,
		map[string]any{"site": contentSite.Name, "theme": in.Theme, "dropped_settings": nonNil(dropped)},
	)
}

// setSiteSettings: PUT {"settings": {...}} replaces all settings of the site.
func (a *API) setSiteSettings(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.publishedSite(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	siteTheme, err := theme.LoadByName(r.Context(), a.Guarded, cfg.ThemeName())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if problems := siteTheme.Manifest.CheckSettings(in.Settings); len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid settings", "problems": problems})
		return
	}
	cfg.Settings = in.Settings
	if err := a.writeSiteConfig(r.Context(), contentSite, cfg); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "theme settings changed", "site", contentSite.Name, "user", who.User)
	writeJSON(
		w,
		http.StatusOK,
		map[string]any{"site": contentSite.Name, "settings": siteTheme.Manifest.Resolve(in.Settings)},
	)
}

// ---- Overview of changes ---------------------------------------------------------------

func queryLimit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return 1000
	}
	return min(n, 5000)
}

func writeDiff(w http.ResponseWriter, r *http.Request, diff *publish.Diff) {
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, diff.Text()) //nolint:gosec // G705: text, which nosniff keeps from being read as HTML
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

// changes: the working tree against the active release (or the one chosen with ?against=). The answer
// is grouped by site/theme and gives every group the finished body for a partial publish. ?path= lists the changes at
// a file or below a folder alone (against the active release: the editor asks so whether its page is live as saved),
// ?authors=true names who wrote each change since the live state (see publish.NameAuthors), so that editors find
// their own.
func (a *API) changes(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	query := r.URL.Query()
	against, at := query.Get("against"), query.Get("path")
	if at != "" && against != "" {
		writeErr(w, http.StatusBadRequest, errPathAndAgainst)
		return
	}
	if query.Get("rescan") == "true" {
		a.Publisher.ResetHashes() // read every file again instead of trusting the remembered hashes
	}
	// every site, or what who may not see would look deleted; narrowDiff and unseeing leave it out
	ctx := a.unseeing(site.WithAllSites(r.Context()), who)
	var diff *publish.Diff
	var err error
	if at != "" {
		diff, err = a.Publisher.DiffAt(ctx, a.Guarded, at, queryLimit(r))
	} else {
		diff, err = a.Publisher.Diff(ctx, a.Guarded, against, queryLimit(r))
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.narrowDiff(who, diff)
	if query.Get("authors") == "true" && against == "" {
		if err := a.Publisher.NameAuthors(ctx, diff, a.authorSource(ctx)); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if query.Get("fields") == "true" {
		a.Publisher.NameFields(ctx, diff, a.Guarded)
	}
	writeDiff(w, r, diff)
}

// errPathAndAgainst refuses a list of the changes at a path against another release than the active one.
var errPathAndAgainst = errors.New("the changes at a path are those against the live state: leave out against")

// releaseChanges: what a release changed compared with its predecessor (or ?base=).
func (a *API) releaseChanges(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := a.unseeing(r.Context(), who)
	diff, err := a.Publisher.DiffReleases(ctx, r.PathValue("id"), r.URL.Query().Get("base"), queryLimit(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.narrowDiff(who, diff)
	writeDiff(w, r, diff)
}
