package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
)

// The tools of the MCP server (see mcp.go). Each makes its requests to the API as the agent (mcpCall.call) and answers
// with what the agent needs of the answer, as JSON:
//
//	list_sites         GET /sites                         the sites who asks sees
//	describe_site      GET /sites, GET /sites/{s}/pages   the types of a site with their fields, its elements, and
//	                                                      where the pages of each type lie
//	list_pages         GET /sites/{s}/pages               its pages, by folder and type
//	read_page          GET /models/{path}?draft=1         a page (or who asks's draft of it) as YAML, its problems
//	search             GET /search                        the full-text search of the working tree
//	list_media         GET /sites/{s}/media               its files, by folder and kind
//	list_drafts        GET /drafts                        the drafts of who asks
//	list_changes       GET /changes?format=text           what differs from the live state
//	create_page        PUT /models/{path} {"create"}      a new page
//	update_page        PUT /models/{path}                 a page written whole, into the draft by default
//	change_fields      PATCH /models/{path}               single values of a page, into the draft by default
//	save_draft         POST /drafts/save                  the draft becomes the page
//	discard_draft      POST /drafts/discard               the draft is thrown away
//	create_translation POST /translations                 the version of a page in another language
//	publish            POST /publish, POST /approvals     publish, or submit for approval where that is needed
//
// The tools of the history of a page are in mcp_history.go, those of files, folders and the trash in mcp_files.go,
// those of the menu in mcp_menu.go, those of tasks and requests for approval in mcp_tasks.go, those of the comments
// of the visitors in mcp_comments.go. The tools that change
// something are left out for a token that only reads. The tools of the help assistant (see
// ai_tools.go) are bound to the site the editor works on (mcpCall.only): they refuse other sites and their files, and
// list nothing of them.

// Tool annotations: what a client may tell its person before it calls a tool.
var (
	mcpReads   = &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
	mcpAdds    = &mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}
	mcpChanges = &mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(false)}
	// publishing changes what the visitors of the sites see
	mcpPublishes = &mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(true)}
	// an upload fetches from the internet, and may replace a file
	mcpUploads = &mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(true)}
)

// addTools adds the tools of who makes the request to server.
func (c *mcpCall) addTools(server *mcp.Server) {
	mcpTool(server, c, &mcp.Tool{
		Name: "list_sites", Title: "List the sites", Annotations: mcpReads,
		Description: "The sites you can work on: name, title, languages (the default first), address, time zone, " +
			"the page types, and whether you may change and publish them.",
	}, c.listSites)
	mcpTool(server, c, &mcp.Tool{
		Name: "describe_site", Title: "Describe a site", Annotations: mcpReads,
		Description: "What the pages of a site may hold: each page type with its fields (name, kind, whether " +
			"required, help, the options of a choice), how many pages it has and some of them as examples; the " +
			"content elements a field of the kind 'elements' takes; and how a value of each kind of field is " +
			"written. A type or element marked retired is not used for anything new; pages that have one keep " +
			"it. Call it before you create or change a page of the site.",
	}, c.describeSite)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_pages", Title: "List the pages of a site", Annotations: mcpReads,
		Description: "The pages of a site with their file, address, type and title, sorted by address; below a " +
			"folder or of a type only, if you ask. A record (in a folder whose name starts with '_') has no page " +
			"of its own: other pages show it.",
	}, c.listPages)
	mcpTool(server, c, &mcp.Tool{
		Name: "read_page", Title: "Read a page", Annotations: mcpReads,
		Description: "A page as YAML, with its version (pass it to update_page or change_fields), its address, " +
			"its type, its versions in other languages and the problems it has. Where you keep a draft of the " +
			"page, it shows the draft (shows: draft) unless you ask for the page itself. With release or save " +
			"(page_history names them) it shows the page as it was then.",
	}, c.readPage)
	mcpTool(server, c, &mcp.Tool{
		Name: "search", Title: "Search the sites", Annotations: mcpReads,
		Description: "Full-text search through the pages and documents of the working tree, of every site or one; " +
			"it finds words with typos and in other forms. Each hit names its site, its file, address, title and " +
			"a snippet.",
	}, c.search)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_media", Title: "List the files of a site", Annotations: mcpReads,
		Description: "The media files of a site (images, videos, audio, documents) with their path, which a page " +
			"names as ref:<path>, their kind, size and metadata (alternative text, credit and so on).",
	}, c.listMedia)
	mcpTool(server, c, &mcp.Tool{
		Name: "read_file", Title: "Read a text file", Annotations: mcpReads,
		Description: "Gives a text file of the media of a site as its text: an SVG, a CSV or text file, subtitles " +
			"(VTT), up to 512 KB. To change one, read it, change only what your person asks for, and write it " +
			"back with upload_file: its text in text, and replace.",
	}, c.readFile)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_drafts", Title: "List your drafts", Annotations: mcpReads,
		Description: "The pages you keep a draft of: changed since the page was saved (stale), or deleted since " +
			"(gone).",
	}, c.listDrafts)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_changes", Title: "List what is not live yet", Annotations: mcpReads,
		Description: "What the working tree has that is not live: the files added (A), modified (M) and deleted " +
			"(D), with the titles of the pages. publish takes these files or their sites.",
	}, c.listChanges)
	mcpTool(server, c, &mcp.Tool{
		Name: "page_history", Title: "Show the history of a page", Annotations: mcpReads,
		Description: "The earlier states of a page, newest first: the releases in which it came, changed or went, " +
			"with who published them and when, and the saves in between where the audit keeps them, with who " +
			"saved. read_page shows such a state, restore_page brings it back.",
	}, c.pageHistory)
	mcpTool(server, c, &mcp.Tool{
		Name: "read_menu", Title: "Read the menu of a site", Annotations: mcpReads,
		Description: "The entries of the menu (the navigation) of a site, as a tree: each with its label and where " +
			"it leads (ref:/address, or a web address), and the entries below it. Its version goes to change_menu.",
	}, c.readMenu)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_tasks", Title: "List the tasks", Annotations: mcpReads,
		Description: "The tasks of the editors, the open ones unless you say: what is to be done, about which " +
			"page, file or folder, for whom (a person or a role), by when, and their comments; and the people and " +
			"roles a task can be for.",
	}, c.listTasks)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_requests", Title: "List the requests for approval", Annotations: mcpReads,
		Description: "The requests for approval that wait (and, if you ask, the decided ones): who submitted what " +
			"and when, when it is to go live, and whether it waits for you. People decide about them in the " +
			"editorial UI; no tool approves or rejects one.",
	}, c.listRequests)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_trash", Title: "List what was deleted", Annotations: mcpReads,
		Description: "The pages, files and folders that were deleted and that the trash still keeps, newest first: " +
			"who deleted them, when, and until when they can come back (restore_deleted).",
	}, c.listTrash)
	mcpTool(server, c, &mcp.Tool{
		Name: "list_visitor_comments", Title: "List the comments of the visitors", Annotations: mcpReads,
		Description: "The comments visitors wrote below the pages of a site, for whoever moderates them: those " +
			"that wait for a decision (unless you ask for those that show, were refused, were reported by " +
			"visitors, or all), each with its page, the name its writer gave, its text, what the AI service " +
			"found and the reports. Not the addresses of the writers. These are not the comments on tasks " +
			"(list_tasks).",
	}, c.listVisitorComments)
	if c.who.ReadOnly {
		return
	}
	mcpTool(server, c, &mcp.Tool{
		Name: "create_page", Title: "Create a page", Annotations: mcpAdds,
		Description: "Creates a new page from YAML (type, title, fields, meta), in the working tree; it does not " +
			"overwrite a page. Its file ends in .yaml and lies where the pages of its type lie; its address " +
			"follows from it (/sites/blog/posts/hello.yaml is /posts/hello). The answer names its problems, and " +
			"where the page goes in the menu of the site if the menu names the pages of its type one by one: it " +
			"does not come into the menu by itself.",
	}, c.createPage)
	mcpTool(server, c, &mcp.Tool{
		Name: "update_page", Title: "Write a page", Annotations: mcpChanges,
		Description: "Writes a page whole, as YAML: into your draft of it by default, which the editors see and " +
			"save_draft makes the page; with draft false the page itself. Pass the version read_page returned " +
			"for what you changed: a page changed since is refused, and you read it again. The answer names the " +
			"problems of the page.",
	}, c.updatePage)
	mcpTool(server, c, &mcp.Tool{
		Name: "change_fields", Title: "Change single values", Annotations: mcpChanges,
		Description: "Changes single values of a page, and leaves the rest of its file as it is: the title, a " +
			"field (fields.teaser), a value of its metadata (meta.date) or of an element (fields.elements.2." +
			"title); a list of texts (references, tags) as list; or leaves an optional field out. Into your draft " +
			"by default, as update_page.",
	}, c.changeFields)
	mcpTool(server, c, &mcp.Tool{
		Name: "save_draft", Title: "Save a draft", Annotations: mcpChanges,
		Description: "Your draft of a page becomes the page. Refused where somebody saved the page since your " +
			"draft began: read the page, bring your changes into it, and discard your draft.",
	}, c.saveDraft)
	mcpTool(server, c, &mcp.Tool{
		Name: "discard_draft", Title: "Discard a draft", Annotations: mcpChanges,
		Description: "Throws your draft of a page away; the page stays as it is saved.",
	}, c.discardDraft)
	mcpTool(server, c, &mcp.Tool{
		Name: "create_translation", Title: "Translate a page", Annotations: mcpAdds,
		Description: "Makes the version of a page in another language of its site: a copy in the folder of that " +
			"language, linked to its original, with the folders above it. Then write the texts of the copy in " +
			"that language with update_page.",
	}, c.createTranslation)
	mcpTool(server, c, &mcp.Tool{
		Name: "restore_page", Title: "Bring back an earlier state", Annotations: mcpChanges,
		Description: "Brings an earlier state of a page (a release or a save, see page_history) back into your " +
			"draft of it: the editors see it, save_draft makes it the page, discard_draft throws it away. A page " +
			"that is gone comes back as a new page.",
	}, c.restorePage)
	mcpTool(server, c, &mcp.Tool{
		Name: "delete", Title: "Delete", Annotations: mcpChanges,
		Description: "Deletes a page, a file (with its metadata) or a folder with all it holds, into the trash, " +
			"from where restore_deleted brings it back; it stays live until the next publish. What other pages " +
			"still refer to is not deleted: the answer names them. The original of translations asks with keep " +
			"what becomes of them: ask your person. Try a folder with dry_run first.",
	}, c.deleteResource)
	mcpTool(server, c, &mcp.Tool{
		Name: "move", Title: "Move or rename", Annotations: mcpChanges,
		Description: "Moves a page, a file or a folder to another path (which renames it, and gives a page another " +
			"address), and rewrites the links of other pages to it; a single page may leave a redirect at its " +
			"old address. Try it with dry_run first: it says what moves, and what stands in the way.",
	}, c.moveResource)
	mcpTool(server, c, &mcp.Tool{
		Name: "copy", Title: "Copy", Annotations: mcpAdds,
		Description: "Copies a page, a file or a folder to another path; it does not overwrite anything. The links " +
			"between the pages of a copied folder lead to the copies.",
	}, c.copyResource)
	mcpTool(server, c, &mcp.Tool{
		Name: "upload_file", Title: "Upload a file", Annotations: mcpUploads,
		Description: "Puts a file (an image, a video, a document …) into the media of a site: fetched from an " +
			"address on the internet, sent in base64, or, a text file (an SVG, a CSV, subtitles), as its text. " +
			"An SVG you may draw yourself (a pictogram, an icon, a diagram, a simple graphic), as text: one with a " +
			"script or an event handler is refused. Its content is checked against its name, and the location is " +
			"removed from photos. Give an image its alternative text (meta.alt), and its credit where it has one. " +
			"The answer names the file as ref:<path> for a page.",
	}, c.uploadFile)
	mcpTool(server, c, &mcp.Tool{
		Name: "set_file_meta", Title: "Describe files", Annotations: mcpChanges,
		Description: "Sets values of the metadata of files of a site, or takes them away: the alternative text of " +
			"an image (alt), its caption, its credit, its license and so on. A value a kind of file does not have " +
			"is left out for it.",
	}, c.setFileMeta)
	mcpTool(server, c, &mcp.Tool{
		Name: "restore_deleted", Title: "Bring back what was deleted", Annotations: mcpAdds,
		Description: "Brings a deletion back from the trash (list_trash, or the answer of delete names it): the " +
			"page, the file or the folder, as it was deleted, with the drafts of its pages.",
	}, c.restoreDeleted)
	mcpTool(server, c, &mcp.Tool{
		Name: "change_menu", Title: "Change the menu of a site", Annotations: mcpChanges,
		Description: "Adds, removes, moves and renames entries of the menu of a site, each named by where it " +
			"leads (ref:/address). Into your draft of the menu by default, as update_page. A new page comes into " +
			"the menu only where you add it.",
	}, c.changeMenu)
	mcpTool(server, c, &mcp.Tool{
		Name: "create_task", Title: "Create a task", Annotations: mcpAdds,
		Description: "Creates a task for the editors: what is to be done, about which page, file or folder, for a " +
			"person or a role (list_tasks names them), by when. With a field (and a passage of its text) it is a " +
			"comment the editor shows there. They hear of it as they chose to, and so does whom its text mentions " +
			"with an @ (@anna).",
	}, c.createTask)
	mcpTool(server, c, &mcp.Tool{
		Name: "comment_task", Title: "Comment a task", Annotations: mcpAdds,
		Description: "Adds a comment to a task: what you did about it, what is missing, a question. Whom it " +
			"mentions with an @ (@anna) hears of it.",
	}, c.commentTask)
	mcpTool(server, c, &mcp.Tool{
		Name: "change_task", Title: "Change a task", Annotations: mcpChanges,
		Description: "Changes a task: its state (open, doing, done), whom it is for, its day, its title or text; " +
			"with a field (and a passage of its text) moves a comment there.",
	}, c.changeTask)
	mcpTool(server, c, &mcp.Tool{
		Name: "change_comment", Title: "Change or delete a comment", Annotations: mcpChanges,
		Description: "Changes the text of a comment you wrote on a task (by the id list_tasks gives it in the " +
			"log), or deletes it (delete: true; an administrator deletes any). Whom the new text mentions with " +
			"an @ hears of it.",
	}, c.editComment)
	mcpTool(server, c, &mcp.Tool{
		Name: "moderate_visitor_comment", Title: "Moderate a comment of a visitor", Annotations: mcpChanges,
		Description: "Approves a comment of a visitor (it shows on the live site within a minute; one that " +
			"shows and was reported is kept, its reports end), refuses it as spam or against the house rules " +
			"(it no longer shows, and is kept 30 days), or deletes it. Changes what the visitors of the site " +
			"see: ask the person first, unless they told you to. No tool changes the words of a comment.",
	}, c.moderateVisitorComment)
	mcpTool(server, c, &mcp.Tool{
		Name: "withdraw_request", Title: "Withdraw a request for approval", Annotations: mcpChanges,
		Description: "Takes back a request for approval that you submitted: its changes stay in the working tree, " +
			"and publish submits them again.",
	}, c.withdrawRequest)
	mcpTool(server, c, &mcp.Tool{
		Name: "publish", Title: "Publish", Annotations: mcpPublishes,
		Description: "Makes the changes of sites, folders or files live, now or at a time, as a release; or, " +
			"where you may not publish or the rules ask for an approval, submits them for one (done: submitted). " +
			"Try it with dry_run first: it says what would go live and what stands in the way (broken links, " +
			"problems of pages). Changes the public sites: ask the person first, unless they told you to.",
	}, c.publish)
}

// mcpText is the answer of a tool that is text, not JSON.
type mcpText string

// mcpTool adds a tool whose function run takes In and answers with JSON (or mcpText), or an error, which the agent gets
// as the answer of the tool, to set it right.
func mcpTool[In any](server *mcp.Server, c *mcpCall, tool *mcp.Tool, run func(context.Context, In) (any, error)) {
	handler := func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out, err := run(ctx, in)
		c.api.Log.InfoContext(c.outer.Context(), "mcp tool", "tool", tool.Name, "user", c.who.User,
			"failed", err != nil)
		if err != nil {
			return nil, nil, err
		}
		if text, ok := out.(mcpText); ok {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil, nil
		}
		return nil, out, nil
	}
	mcp.AddTool(server, tool, handler)
}

// ---- Sites --------------------------------------------------------------------------------------------------------

// mcpSiteInfo is what the tools take of a site from GET /sites (see siteInfo).
type mcpSiteInfo struct {
	Name       string                    `json:"name"`
	Title      string                    `json:"title"`
	BaseURL    string                    `json:"base_url"`
	Disabled   bool                      `json:"disabled"`
	Theme      string                    `json:"theme"`
	ThemeError string                    `json:"theme_error"`
	Types      []string                  `json:"types"`
	Schemas    map[string]schema.TypeDef `json:"schemas"`
	Elements   map[string]schema.TypeDef `json:"elements"`
	Meta       []schema.FieldDef         `json:"meta"`
	Timezone   string                    `json:"timezone"`
	Languages  []string                  `json:"languages"`
	Publishes  bool                      `json:"publishes"`
	Changes    bool                      `json:"changes"`
}

// sites are the sites who asks sees; for a call bound to a site, that one.
func (c *mcpCall) sites() ([]mcpSiteInfo, error) {
	var sites []mcpSiteInfo
	if err := c.json(http.MethodGet, "/_camus/api/sites", nil, &sites); err != nil {
		return nil, err
	}
	if c.only != nil {
		sites = slices.DeleteFunc(sites, func(info mcpSiteInfo) bool { return info.Name != c.only.Name })
	}
	return sites, nil
}

// admitSite refuses a site other than the one a call is bound to (see mcpCall.only).
func (c *mcpCall) admitSite(name string) error {
	if c.only == nil || name == c.only.Name {
		return nil
	}
	return fmt.Errorf("you work on the site %q only, not on %q", c.only.Name, name)
}

// admitPath refuses a file or folder outside the site a call is bound to (see mcpCall.only).
func (c *mcpCall) admitPath(resourcePath string) error {
	if c.only == nil {
		return nil
	}
	if inSite := c.api.sites().ForResource(resourcePath); inSite != nil && inSite.Name == c.only.Name {
		return nil
	}
	return fmt.Errorf("%s is not in the site %q, which you work on only: its files lie below %s", resourcePath,
		c.only.Name, c.only.Root)
}

// pagePath is the path of a page the agent names (see mcpResourcePath), within the site a call is bound to.
func (c *mcpCall) pagePath(given string) (string, error) {
	resourcePath, err := mcpResourcePath(given)
	if err == nil {
		err = c.admitPath(resourcePath)
	}
	return resourcePath, err
}

// site is the site of the name.
func (c *mcpCall) site(name string) (mcpSiteInfo, error) {
	if err := c.admitSite(name); err != nil {
		return mcpSiteInfo{}, err
	}
	sites, err := c.sites()
	if err != nil {
		return mcpSiteInfo{}, err
	}
	for _, info := range sites {
		if info.Name == name {
			return info, nil
		}
	}
	names := make([]string, 0, len(sites))
	for _, info := range sites {
		names = append(names, info.Name)
	}
	return mcpSiteInfo{}, errors.New("there is no site " + strconv.Quote(name) + "; the sites: " +
		strings.Join(names, ", "))
}

type mcpNoInput struct{}

type mcpSiteSummary struct {
	Name       string   `json:"name"`
	Title      string   `json:"title"`
	Languages  []string `json:"languages"`
	Address    string   `json:"address,omitempty"`
	TimeZone   string   `json:"time_zone"`
	Offline    bool     `json:"offline,omitempty"` // the site is off the net
	Theme      string   `json:"theme"`
	Types      []string `json:"types"`
	MayChange  bool     `json:"may_change"`  // outside the parts with people of their own
	MayPublish bool     `json:"may_publish"` // else publish submits for approval
}

func (c *mcpCall) listSites(context.Context, mcpNoInput) (any, error) {
	sites, err := c.sites()
	if err != nil {
		return nil, err
	}
	out := make([]mcpSiteSummary, 0, len(sites))
	for _, info := range sites {
		out = append(out, mcpSiteSummary{
			Name: info.Name, Title: info.Title, Languages: info.Languages, Address: info.BaseURL,
			TimeZone: info.Timezone, Offline: info.Disabled, Theme: info.Theme, Types: info.Types,
			MayChange: info.Changes, MayPublish: info.Publishes,
		})
	}
	return map[string]any{"sites": out}, nil
}

type mcpSiteInput struct {
	Site string `json:"site" jsonschema:"the name of the site (list_sites)"`
}

// mcpFieldKinds say how a value of each kind of field is written in the YAML of a page (see schema.checkFieldValue).
var mcpFieldKinds = map[string]string{
	"text":     "a line of text",
	"textarea": "a text of a few lines",
	"blocks":   "running text in Markdown: paragraphs, ## headings, lists, links",
	"elements": "a list of content elements, each a mapping with its type (one of 'elements') and its fields",
	"date":     "a date, as 2026-05-31",
	"datetime": "a date and a time in the time zone of the site, as 2026-05-31T19:30",
	"time":     "a time of day, as \"19:30\" (hours and minutes of 24 hours, quoted)",
	"url":      "an address: https://…, mailto:…, or a page of the site as ref:/address",
	"email":    "an e-mail address alone, as ada@example.org (without mailto:)",
	"phone":    "a phone number as people write it, as +49 30 1234567 (without tel:)",
	"color":    "a color, as \"#1d5fa8\" (# and six hexadecimal digits, quoted)",
	"image":    "an image of the site or of the library as ref:/path (list_media), or a web address",
	"number":   "a number, within its min and max",
	"range":    "a number within its min and max (0 and 100 without them), in its steps (1 without a step)",
	"boolean":  "true or false",
	"select": "one of its options (the option, not its label); with 'multiple' a list of some of them, in the order " +
		"of the options",
	"directory":  "a folder of the site, as /posts",
	"tags":       "a list of words",
	"references": "a list of pages or files, each as ref:/address",
	"referring": "no value: the pages of the type in its 'of' (type.field) that name this page in that field; they " +
		"are changed there, with update_page on those pages",
	"focus":      "a point of the image, as \"40% 30%\" (from the left, from the top)",
	"ratio":      "an aspect ratio, as 16:9",
	"repeat":     "how an event repeats (a rule with freq, interval, until …): as the pages of its type write it",
	"date-notes": "notes on single dates of a repeating event: as the pages of its type write them",
	"list": "a list of entries, each a mapping of the values of its fields (the field's 'fields') with an id of " +
		"its own: 4 to 16 small letters and digits, beginning with a letter (an entry without one gets one)",
	"object": "a mapping of the values of its fields (the field's 'fields'), without an id",
}

// mcpPageFormat says how a page is written.
const mcpPageFormat = `A page is a YAML file: "type" (one of types), "title", "fields" (the fields of its type, by ` +
	`name) and "meta" (the metadata fields: date, author, tags and those of its type). A field that is not ` +
	`required may be left out. Links to pages and files are written ref:/address.`

type mcpTypeInfo struct {
	Name        string            `json:"name"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Fields      []schema.FieldDef `json:"fields"`
	Meta        []schema.FieldDef `json:"meta,omitempty"`
	Retired     bool              `json:"retired,omitempty"` // no new pages of it; those there keep it
	Note        string            `json:"note,omitempty"`
	Pages       int               `json:"pages"`
	Examples    []string          `json:"examples,omitempty"` // files of pages of the type, to read
}

type mcpSiteDescription struct {
	Site        string                    `json:"site"`
	Title       string                    `json:"title"`
	Languages   []string                  `json:"languages"`
	TimeZone    string                    `json:"time_zone"`
	ThemeError  string                    `json:"theme_error,omitempty"`
	PageFormat  string                    `json:"page_format"`
	FieldKinds  map[string]string         `json:"field_kinds"`
	Types       []mcpTypeInfo             `json:"types"`
	Elements    map[string]schema.TypeDef `json:"elements"`
	OtherFolder string                    `json:"other_languages,omitempty"`
}

// mcpExamples is how many pages of each type describe_site names.
const mcpExamples = 3

func (c *mcpCall) describeSite(_ context.Context, in mcpSiteInput) (any, error) {
	info, err := c.site(in.Site)
	if err != nil {
		return nil, err
	}
	pages, err := c.pages(in.Site)
	if err != nil {
		return nil, err
	}
	out := mcpSiteDescription{
		Site: info.Name, Title: info.Title, Languages: info.Languages, TimeZone: info.Timezone,
		ThemeError: info.ThemeError, PageFormat: mcpPageFormat, FieldKinds: mcpFieldKinds, Elements: info.Elements,
	}
	if len(info.Languages) > 1 {
		out.OtherFolder = "The pages in " + strings.Join(info.Languages[1:], ", ") + " lie in the folder of their " +
			"language (/" + info.Languages[1] + "/…); create_translation makes one from its original."
	}
	for _, name := range info.Types {
		typeInfo := mcpTypeInfo{Name: name, Fields: []schema.FieldDef{}}
		if def, ok := info.Schemas[name]; ok {
			typeInfo.Title, typeInfo.Description, typeInfo.Fields, typeInfo.Meta = def.Title, def.Description,
				def.Fields, def.Meta
			typeInfo.Retired = def.Retired
		} else {
			typeInfo.Meta = info.Meta
			typeInfo.Note = "No fields are described for this type: write them as its pages do."
		}
		if name == "redirect" {
			typeInfo.Note = "A page that leads elsewhere: fields.target is the address (ref:/… or https://…)."
		}
		for _, page := range pages {
			if page.Type != name {
				continue
			}
			typeInfo.Pages++
			if len(typeInfo.Examples) < mcpExamples {
				typeInfo.Examples = append(typeInfo.Examples, page.Path)
			}
		}
		out.Types = append(out.Types, typeInfo)
	}
	return out, nil
}

// ---- Pages --------------------------------------------------------------------------------------------------------

// pages are the pages of a site (see pagesList).
func (c *mcpCall) pages(siteName string) ([]pageItem, error) {
	if err := c.admitSite(siteName); err != nil {
		return nil, err
	}
	var pages []pageItem
	err := c.json(http.MethodGet, apiURL("/_camus/api/sites/"+url.PathEscape(siteName)+"/pages", nil), nil, &pages)
	return pages, err
}

type mcpPagesInput struct {
	Site   string `json:"site"             jsonschema:"the name of the site"`
	Folder string `json:"folder,omitempty" jsonschema:"only the pages below this folder of the site, as /posts"`
	Type   string `json:"type,omitempty"   jsonschema:"only the pages of this type"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"at most so many pages (200 unless you say, at most 1000)"`
}

type mcpPageItem struct {
	Path    string `json:"path"`
	Address string `json:"address"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Record  bool   `json:"record,omitempty"`
	Offline bool   `json:"offline,omitempty"` // the live site no longer shows it (meta.offline_at)
}

// within says whether rel, a path in a site, lies in folder ("" or "/": anywhere).
func within(rel, folder string) bool {
	folder = strings.TrimSuffix("/"+strings.Trim(folder, "/"), "/")
	return folder == "" || rel == folder || strings.HasPrefix(rel, folder+"/")
}

// mcpLimit is limit, or else fallback, at most most.
func mcpLimit(limit, fallback, most int) int {
	if limit <= 0 {
		return fallback
	}
	return min(limit, most)
}

func (c *mcpCall) listPages(_ context.Context, in mcpPagesInput) (any, error) {
	pages, err := c.pages(in.Site)
	if err != nil {
		return nil, err
	}
	limit := mcpLimit(in.Limit, 200, 1000)
	out, total := []mcpPageItem{}, 0
	for _, page := range pages {
		if !within(page.Rel, in.Folder) || in.Type != "" && page.Type != in.Type {
			continue
		}
		if total++; len(out) < limit {
			out = append(out, mcpPageItem{
				Path: page.Path, Address: page.URL, Type: page.Type, Title: page.Title, Record: page.Record,
				Offline: page.Offline,
			})
		}
	}
	return map[string]any{"site": in.Site, "total": total, "pages": out, "more": total > len(out)}, nil
}

// mcpResourcePath is the path of a page as the API takes it: with a slash at its start.
func mcpResourcePath(given string) (string, error) {
	given = strings.TrimSpace(given)
	if given == "" {
		return "", errors.New("path is empty: name the file of the page, as /sites/blog/posts/hello.yaml")
	}
	if !strings.HasSuffix(given, ".yaml") && !strings.HasSuffix(given, ".yml") {
		return "", errors.New("path " + strconv.Quote(given) + " is no page: the file of a page ends in .yaml, " +
			"as /sites/blog/posts/hello.yaml (list_pages and search give it)")
	}
	return "/" + strings.TrimLeft(path.Clean("/"+given), "/"), nil
}

// modelURL is the address of the route of the page in /models.
func modelURL(resourcePath string, query url.Values) string {
	return apiURL("/_camus/api/models"+resourcePath, query)
}

type mcpReadInput struct {
	Path    string `json:"path"              jsonschema:"the file of the page, as /sites/blog/posts/hello.yaml"`
	Draft   *bool  `json:"draft,omitempty"   jsonschema:"your draft, where you keep one (default); false: the page"`
	Release string `json:"release,omitempty" jsonschema:"the page as this release holds it (page_history)"`
	Save    string `json:"save,omitempty"    jsonschema:"the page as this save left it (its state in page_history)"`
}

type mcpPage struct {
	Path    string `json:"path"`
	Site    string `json:"site"`
	Address string `json:"address,omitempty"` // "" for a page without one of its own (a record, _-folders)
	Type    string `json:"type,omitempty"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
	// Shows: "draft" (your draft of the page), "page", or an earlier state of it: "release" or "save" (State names
	// which; it has no version to pass on); HasDraft: you keep a draft, which this does not show; Stale: the page was
	// saved since your draft began.
	Shows       string           `json:"shows"`
	State       string           `json:"state,omitempty"`
	HasDraft    bool             `json:"has_draft,omitempty"`
	Stale       bool             `json:"stale,omitempty"`
	Translation *translationInfo `json:"translation,omitempty"`
	YAML        string           `json:"yaml"`
	ParseError  string           `json:"parse_error,omitempty"`
	Problems    []string         `json:"problems,omitempty"`
}

func (c *mcpCall) readPage(_ context.Context, in mcpReadInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	target, err := stateURL(resourcePath, in.Release, in.Save)
	if err != nil {
		return nil, err
	}
	if target == "" {
		query := url.Values{}
		if in.Draft == nil || *in.Draft {
			query.Set("draft", "1")
		}
		target = modelURL(resourcePath, query)
	}
	var doc modelDoc
	if err := c.json(http.MethodGet, target, nil, &doc); err != nil {
		return nil, err
	}
	out := mcpPage{
		Path: doc.Path, Site: doc.Site, Address: doc.URL, Type: doc.Type, Title: doc.Title, Version: doc.Version,
		Shows: "page", HasDraft: doc.HasDraft, Stale: doc.Stale, Translation: doc.Translation, YAML: doc.YAML,
		ParseError: doc.ParseError,
	}
	switch {
	case in.Release != "":
		out.Shows, out.State, out.Version = "release", in.Release, ""
	case in.Save != "":
		out.Shows, out.State, out.Version = "save", in.Save, ""
	case doc.Draft:
		out.Shows = "draft"
	}
	if doc.ParseError == "" && out.State == "" {
		out.Problems = c.problems(doc.Path, doc.YAML)
	}
	return out, nil
}

type mcpSearchInput struct {
	Query  string `json:"query"            jsonschema:"what to look for"`
	Site   string `json:"site,omitempty"   jsonschema:"only this site"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"at most so many hits (20 unless you say, at most 100)"`
	Offset int    `json:"offset,omitempty" jsonschema:"leave out so many hits first, for the next of them"`
}

func (c *mcpCall) search(_ context.Context, in mcpSearchInput) (any, error) {
	if c.only != nil && in.Site == "" {
		in.Site = c.only.Name
	}
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	query := url.Values{"q": {in.Query}}
	if in.Site != "" {
		query.Set("site", in.Site)
	}
	if in.Limit > 0 {
		query.Set("limit", strconv.Itoa(in.Limit))
	}
	if in.Offset > 0 {
		query.Set("offset", strconv.Itoa(in.Offset))
	}
	var out map[string]any
	err := c.json(http.MethodGet, apiURL("/_camus/api/search", query), nil, &out)
	return out, err
}

type mcpMediaInput struct {
	Site   string `json:"site"             jsonschema:"the name of the site, or library for the files all sites share"`
	Folder string `json:"folder,omitempty" jsonschema:"only the files below this folder, as /media/events"`
	Kind   string `json:"kind,omitempty"   jsonschema:"only image, video, audio or document"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"at most so many files (200 unless you say, at most 1000)"`
}

type mcpMediaItem struct {
	Path string         `json:"path"` // in its site: ref:<path>
	Kind string         `json:"kind"`
	Size int64          `json:"size"`
	Meta map[string]any `json:"meta,omitempty"`
}

func (c *mcpCall) listMedia(_ context.Context, in mcpMediaInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	var media []mcpMediaItem
	target := apiURL("/_camus/api/sites/"+url.PathEscape(in.Site)+"/media", nil)
	if err := c.json(http.MethodGet, target, nil, &media); err != nil {
		return nil, err
	}
	limit := mcpLimit(in.Limit, 200, 1000)
	out, total := []mcpMediaItem{}, 0
	for _, item := range media {
		if !within(item.Path, in.Folder) || in.Kind != "" && item.Kind != in.Kind {
			continue
		}
		if total++; len(out) < limit {
			out = append(out, item)
		}
	}
	return map[string]any{"site": in.Site, "total": total, "media": out, "more": total > len(out)}, nil
}

func (c *mcpCall) listDrafts(context.Context, mcpNoInput) (any, error) {
	var drafts []draftInfo
	if err := c.json(http.MethodGet, "/_camus/api/drafts", nil, &drafts); err != nil {
		return nil, err
	}
	if c.only != nil {
		drafts = slices.DeleteFunc(drafts, func(draft draftInfo) bool { return draft.Site != c.only.Name })
	}
	return map[string]any{"drafts": drafts}, nil
}

func (c *mcpCall) listChanges(context.Context, mcpNoInput) (any, error) {
	if c.only != nil {
		return c.siteChanges()
	}
	status, answer, err := c.call(http.MethodGet, apiURL("/_camus/api/changes",
		url.Values{"format": {"text"}, "limit": {"500"}}), nil)
	if err != nil {
		return nil, err
	}
	if status >= http.StatusBadRequest {
		return nil, &mcpRefusal{status: status, body: answer}
	}
	return mcpText(answer), nil
}

// siteChanges are the changes of the site a call is bound to, as list_changes says them: the files of the site, its
// group and who may see what on it, counted for it alone.
func (c *mcpCall) siteChanges() (any, error) {
	var diff publish.Diff
	if err := c.json(http.MethodGet, apiURL("/_camus/api/changes", url.Values{"limit": {"500"}}), nil,
		&diff); err != nil {
		return nil, err
	}
	scope := "site:" + c.only.Name
	diff.Changes = slices.DeleteFunc(diff.Changes, func(change publish.Change) bool { return change.Scope != scope })
	diff.Groups = slices.DeleteFunc(diff.Groups, func(group publish.Group) bool { return group.Scope != scope })
	diff.Access = slices.DeleteFunc(diff.Access, func(change publish.AccessChange) bool {
		return change.Site != c.only.Name
	})
	diff.Held, diff.Total = nil, publish.Counts{}
	for _, group := range diff.Groups {
		diff.Total = group.Counts
	}
	diff.Truncated = len(diff.Changes) < diff.Total.Added+diff.Total.Modified+diff.Total.Deleted
	return mcpText(diff.Text()), nil
}

// ---- Changing pages -----------------------------------------------------------------------------------------------

// mcpSaved is the answer of a tool that wrote a page or a draft of it.
type mcpSaved struct {
	Path    string `json:"path"`
	Address string `json:"address,omitempty"`
	Version string `json:"version"`
	// Draft: what was written is your draft of the page, which the editors see and save_draft makes the page.
	Draft    bool     `json:"draft"`
	Problems []string `json:"problems,omitempty"`
	// Menu says where a new page goes in the menu of its site, which names the pages of its type one by one and not
	// this one yet (see menuHint).
	Menu string `json:"menu,omitempty"`
}

// saved is the answer of a tool from the answer of the API to writing the page or its draft.
func (c *mcpCall) saved(answer map[string]any) mcpSaved {
	text, _ := answer["yaml"].(string)
	out := mcpSaved{}
	out.Path, _ = answer["path"].(string)
	out.Address, _ = answer["url"].(string)
	out.Version, _ = answer["version"].(string)
	out.Draft, _ = answer["draft"].(bool)
	out.Problems = c.problems(out.Path, text)
	return out
}

type mcpCreateInput struct {
	Path string `json:"path" jsonschema:"the file of the new page, ending in .yaml, where the pages of its type lie"`
	YAML string `json:"yaml" jsonschema:"the page as YAML: type, title, fields, meta"`
}

func (c *mcpCall) createPage(_ context.Context, in mcpCreateInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	body := map[string]any{"yaml": in.YAML, "create": true}
	if err := c.json(http.MethodPut, modelURL(resourcePath, nil), body, &answer); err != nil {
		return nil, err
	}
	out := c.saved(answer)
	text, _ := answer["yaml"].(string)
	out.Menu = c.menuHint(out.Path, out.Address, text)
	return out, nil
}

// menuHint says, of a page just created whose type the menu of its site names one by one (see kindKnowledge.InMenu),
// that the menu does not name it yet and where its entry goes: such a page does not come into the menu by itself, as
// the help assistant learns from the outline of the site, and another agent would not know. It is "" for any other
// page, for one in a further language (its menu is the translation of that of the default language), and where the
// site cannot be described, which leaves the answer as it was.
func (c *mcpCall) menuHint(file, address, text string) string {
	contentSite := c.api.sites().ForResource(file)
	if contentSite == nil || address == "" || contentSite.LanguageOf(address) != contentSite.Language() {
		return ""
	}
	pageModel, err := model.Parse(file, []byte(text))
	if err != nil {
		return ""
	}
	known, err := c.api.knowledgeOf(c.ctx, contentSite, contentSite.Language())
	if err != nil {
		return ""
	}
	kind := known.Kinds[pageModel.Type]
	if !kind.InMenu || known.MenuFile == "" || inMenu(known.Menu, address) {
		return ""
	}
	where, under := "among the entries of the others", ""
	if kind.Under != nil && kind.Under.label != "" {
		where = fmt.Sprintf("below the entry %q, among the others", kind.Under.label)
	}
	if kind.Under != nil && kind.Under.target != "" {
		under = ", under: " + kind.Under.target
	}
	return fmt.Sprintf("The menu of the site names the pages of this type one by one, and not this one: unless it is "+
		"not to be in the menu, add its entry (label: its title, url: ref:%s) %s, with change_menu (site: %s, "+
		"action: add%s); the menu is the page %s.", address, where, contentSite.Name, under, known.MenuFile)
}

type mcpUpdateInput struct {
	Path    string `json:"path"            jsonschema:"the file of the page"`
	YAML    string `json:"yaml"            jsonschema:"the whole page as YAML"`
	Version string `json:"version"         jsonschema:"the version read_page returned for what you changed"`
	Draft   *bool  `json:"draft,omitempty" jsonschema:"into your draft (default); false: save the page itself"`
}

// draft is whether a change goes into the draft of the page: unless the agent says otherwise.
func draftOf(given *bool) bool { return given == nil || *given }

func (c *mcpCall) updatePage(_ context.Context, in mcpUpdateInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	body := map[string]any{"yaml": in.YAML, "version": in.Version, "draft": draftOf(in.Draft)}
	if err := c.json(http.MethodPut, modelURL(resourcePath, nil), body, &answer); err != nil {
		return nil, err
	}
	return c.saved(answer), nil
}

// mcpChange is a change of change_fields. Its value is named "field", not "path" as in the API (PATCH of a model):
// beside the path of the page, models took "path" for the file and named the value "field" all the same, often by
// the name of the field alone, which stands for the field of the page (see changeFields).
type mcpChange struct {
	Field  string    `json:"field"            jsonschema:"title, a field (teaser), meta.<key>, fields.<list>.<i>.<key>"`
	Value  any       `json:"value,omitempty"  jsonschema:"text, number, true or false, mapping, list of entries"`
	List   *[]string `json:"list,omitempty"   jsonschema:"a list of texts instead (references, tags)"`
	Remove bool      `json:"remove,omitempty" jsonschema:"leave the field out instead (not the title or the type)"`
}

type mcpChangeInput struct {
	Path    string      `json:"path"            jsonschema:"the file of the page"`
	Set     []mcpChange `json:"set"             jsonschema:"at most 50: each sets a value or a list, or drops a field"`
	Version string      `json:"version"         jsonschema:"the version read_page returned for what you changed"`
	Draft   *bool       `json:"draft,omitempty" jsonschema:"into your draft (default); false: save the page itself"`
}

func (c *mcpCall) changeFields(_ context.Context, in mcpChangeInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	set := make([]map[string]any, 0, len(in.Set))
	for _, change := range in.Set {
		field := change.Field
		if !strings.Contains(field, ".") && field != "title" && field != "type" {
			field = "fields." + field // a field of the page by its name: "teaser"
		}
		set = append(set, map[string]any{"path": field, "value": change.Value, "list": change.List,
			"remove": change.Remove})
	}
	var answer map[string]any
	body := map[string]any{"set": set, "version": in.Version, "draft": draftOf(in.Draft)}
	if err := c.json(http.MethodPatch, modelURL(resourcePath, nil), body, &answer); err != nil {
		return nil, err
	}
	return c.saved(answer), nil
}

type mcpPathInput struct {
	Path string `json:"path" jsonschema:"the file of the page, as /sites/blog/posts/hello.yaml"`
}

func (c *mcpCall) saveDraft(_ context.Context, in mcpPathInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	if err := c.json(http.MethodPost, "/_camus/api/drafts/save", map[string]any{"path": resourcePath},
		&answer); err != nil {
		return nil, err
	}
	out := c.saved(answer)
	out.Draft = false
	return out, nil
}

func (c *mcpCall) discardDraft(_ context.Context, in mcpPathInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	err = c.json(http.MethodPost, "/_camus/api/drafts/discard", map[string]any{"path": resourcePath}, &answer)
	return answer, err
}

type mcpTranslateInput struct {
	Path     string `json:"path"         jsonschema:"the file of the original page"`
	Language string `json:"language"     jsonschema:"the language of the translation, one of the languages of the site"`
	To       string `json:"to,omitempty" jsonschema:"its address, as /de/posts/hallo (proposed unless you say)"`
}

func (c *mcpCall) createTranslation(_ context.Context, in mcpTranslateInput) (any, error) {
	resourcePath, err := c.pagePath(in.Path)
	if err != nil {
		return nil, err
	}
	request := translateRequest{Source: resourcePath, Lang: in.Language, Target: in.To}
	if request.Target == "" { // the address Camus proposes: where the folders of the language have a version already
		var proposal translatePlan
		request.DryRun = true
		if err := c.json(http.MethodPost, "/_camus/api/translations", request, &proposal); err != nil {
			return nil, err
		}
		if len(proposal.Problems) > 0 || proposal.To == "" {
			return proposal, errors.New("the translation cannot be made: " + strings.Join(proposal.Problems, "; "))
		}
		request.Target, request.DryRun = proposal.To, false
	}
	var plan translatePlan
	if err := c.json(http.MethodPost, "/_camus/api/translations", request, &plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// ---- Publishing ---------------------------------------------------------------------------------------------------

type mcpPublishInput struct {
	Message string   `json:"message,omitempty" jsonschema:"what the changes are, for the history of the releases"`
	Sites   []string `json:"sites,omitempty"   jsonschema:"whole sites to publish, by name"`
	Paths   []string `json:"paths,omitempty"   jsonschema:"files and folders, as /sites/blog/posts/hello.yaml"`
	LiveAt  string   `json:"live_at,omitempty" jsonschema:"when it goes live (RFC 3339); now unless you say"`
	DryRun  bool     `json:"dry_run,omitempty" jsonschema:"only check: what would go live, and what stands in the way"`
}

func (c *mcpCall) publish(_ context.Context, in mcpPublishInput) (any, error) {
	if len(in.Sites) == 0 && len(in.Paths) == 0 {
		return nil, errors.New("name what to publish: sites or paths (list_changes says what is not live yet)")
	}
	for _, name := range in.Sites {
		if err := c.admitSite(name); err != nil {
			return nil, err
		}
	}
	for _, given := range in.Paths {
		resourcePath, err := resource.Clean(given)
		if err == nil {
			err = c.admitPath(resourcePath)
		}
		if err != nil {
			return nil, err
		}
	}
	body := map[string]any{
		"message": in.Message, "sites": in.Sites, "paths": in.Paths, "live_at": in.LiveAt, "dry_run": in.DryRun,
	}
	limit := url.Values{"limit": {"200"}} // of the changes a dry run lists
	var answer map[string]any
	err := c.json(http.MethodPost, apiURL("/_camus/api/publish", limit), body, &answer)
	var refusal *mcpRefusal
	submits := errors.As(err, &refusal) && refusal.status == http.StatusForbidden &&
		(refusal.code() == "approval_required" || refusal.message() == errNeedsPublisher.Error())
	if submits { // what the editor may not publish (or not without an approval) they submit for approval, as in the UI
		answer = nil
		err = c.json(http.MethodPost, apiURL("/_camus/api/approvals", limit), body, &answer)
	}
	if err != nil {
		return nil, err
	}
	switch {
	case in.DryRun:
		answer = mcpDryRun(answer, submits)
		answer["done"] = "checked"
	case submits:
		answer["done"] = "submitted"
	case in.LiveAt != "":
		answer["done"] = "scheduled"
	default:
		answer["done"] = "published"
	}
	return answer, nil
}

// mcpDryRun is the answer of a dry run with its changes as lines of text (see publish.Diff.Text), which say the same
// in fewer words than the diff; submits: it was a dry run of a submission (see publish).
func mcpDryRun(answer map[string]any, submits bool) map[string]any {
	out := map[string]any{}
	for key, value := range answer {
		if list, ok := value.([]any); key == "diff" || key == "dry_run" || key == "valid" || ok && len(list) == 0 {
			continue // the diff as text below; an empty list says nothing
		}
		out[key] = value
	}
	if data, err := json.Marshal(answer["diff"]); err == nil {
		var diff publish.Diff
		if json.Unmarshal(data, &diff) == nil {
			out["changes"] = strings.Split(strings.TrimSpace(diff.Text()), "\n")
		}
	}
	if submits {
		out["note"] = "You may not publish these changes yourself: publish without dry_run submits them for approval."
	}
	return out
}
