# Known gaps and next steps

**English** · [Deutsch](ROADMAP.de.md)

What Camus does not do yet, or does only in part, feature by feature.

* Four-eyes approval: without a program of its own one approval per request (but the reviewers of a workspace); rules
  for several approvals by the files a request changes, with their deadlines, come from a program built on Camus (see
  [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)); the journal records the hashes of the changes (their content
  only where an audit keeps it, see [*Audit events*](OPERATIONS.md#audit-events)), keeps the last 1000 changes per file
  and, like the log of the approvals, is not tamper-proof without an audit that vouches for it
* **Workflows:** a request waits until somebody approves or rejects it (several approvals only through the rules of a
  program built on Camus, see above); no workflows with stages of their own (states such as "legal review" or
  "translation", the steps from one to the next with the people who may take them, an e-mail or a task on a step)
* **Rights, still open** (see [*Sites*](SETUP.md#sites)): roles per site, groups, folders, pages and files with people
  of their own, hidden from everybody else if need be; no rights per field (whoever may change a page changes all its
  fields, whoever sees it reads all of them), rights per language only through the folder of a language with people of
  its own, no organizational units that keep the people and groups of one part of an organization apart; the people of
  a deleted part are removed only through the API, and a part with people of its own is not moved inside a workspace
* Scheduled publishing: no repeating times. A file has no time of its own to go off the net (only that of its folder or
  its site, or `expires`). The calendar of what goes live or off the net when (**Changes** → **Calendar**) does not
  show the events of the sites yet
* Tasks: no subtasks or dependencies; the hints are worked out on every request (which takes a while on very large
  sites), and a hint set aside stays in the store even once its page is deleted
* **Workspaces, still open** (see [*Workspaces*](CONCEPTS.md#workspaces)): a text merges by lines, not by words within a
  line (a paragraph is one line), no workspaces on workspaces and no personal ones
* **E-mails to the editors, still open** (see [*E-mails to the editors*](SETUP.md#e-mails-to-the-editors)): through a
  gateway only to whoever signed in lately (Camus cannot ask the identity provider for the others), nothing for a task
  for a role or a group, no e-mail when a request waits long, unless the rules of several approvals give it a deadline
* **Visitor accounts, still open** (see [*Visitor accounts*](SITES.md#visitor-accounts)): a database for the accounts
* **Paid access:** protected pages open by sign-in only (see [*Protected pages*](SITES.md#protected-pages)): no payment
  as a condition of access, neither for people (a membership or a single article through a payment service, which puts
  a visitor account into a group for as long as it is paid) nor for agents per request (HTTP 402, as x402 does it); and
  a protected page shows the others nothing of itself, not its beginning with an offer to pay, as a paywall does. Open:
  a way for a plugin to decide about the delivery of a page (paid, then the page), as a check of a plugin decides about
  a release (see [*Checks before a release*](PLUGINS.md#checks-before-a-release)), so that each kind of payment is a
  plugin of its own and the core names none
* **Readers of a publication, still open** (see [*E-mail subscriptions*](SITES.md#e-mail-subscriptions)): the comments
  of the visitors (see [*Comments*](SITES.md#comments)) have no number in the JSON of a page, the query of the pages and
  the data for search engines, and the plugins hear nothing of what changes on the live servers (reports, a writer
  deleting their own comment; see [COMMENTS.md](COMMENTS.md#14-stages)); no welcome e-mail and no series of e-mails to a
  new subscriber; nothing counts who opens an e-mail or clicks in it; no part of a page for some readers only (a block
  for those with a role, a block only in the e-mail); nothing for the social web but the feeds, which services carry
  there (a site cannot be followed over ActivityPub from Mastodon or Threads)
* **Forms, still open** (see [*Forms*](SITES.md#forms)): no check of the files sent for viruses (the scanners of the
  mail programs and computers of the editors check them), and the entry for the plugins names the files without their
  content
* **Plugins, still open** (see [*Plugins*](PLUGINS.md)): routes that know the visitor who signed in, other events of the
  live servers than the entries of forms; no store on the live servers (a plugin keeps its documents on the editorial
  server, see [*A store of its own*](PLUGINS.md#a-store-of-its-own)). A plugin shows pages of its own and cards on the
  dashboard, described as data that Camus draws (see [*Views and cards*](PLUGINS.md#views-and-cards)), so that no code
  of a plugin runs in the browser; it checks the pages of a release before it goes live and may hold it (see [*Checks
  before a release*](PLUGINS.md#checks-before-a-release)), and hears of the times its manifest names (see
  [*Times*](PLUGINS.md#times)). An administrator grants a plugin its rights one by one (see
  [*Rights*](PLUGINS.md#rights)), the hosts it reaches among them, and on Linux a sandbox holds a plugin in the
  container (`exec`) to its files, away from the other processes, and to the hosts granted through a proxy of Camus (see
  [*The sandbox*](PLUGINS.md#the-sandbox) and [*The network*](PLUGINS.md#the-network)). Open: a sandbox where the system
  has no Landlock (macOS, older kernels), a network of its own where the container refuses namespaces (the default
  profiles of Docker and Kubernetes), and the proxy of a plugin through a proxy the server goes through
* Automation: what is to happen on an event (a page published, a form sent, a time reached) needs a plugin, a program
  of its own; no steps put together in the editorial UI without code (a condition, an e-mail, a request to another
  service, a change of a page)
* **AI assistance, still open** (see [AI.md](AI.md)): no glossary for translations (the terms of a site that are always
  translated the same way, or not at all)
* **AI agents, still open** (see [*Agents (MCP)*](API.md#agents-mcp)): a public MCP server on the live servers that
  reads what is published
* **Cache tags, still open** (see [*Cache tags*](PLUGINS.md#cache-tags)): the plain answer 404 (to what is no browser, a
  file that is not there) carries none, and the results of the search name nothing of what they found; plugins for
  Fastly and Akamai
* Cache adapters for Redis/Infinispan; a blob cache for NFS reads
* Object storage: a database instead of the files for the releases and the visitors (the working tree, the stores of the
  live servers and the other storages of the editorial server can lie in a bucket, see [*Object storage (S3, Azure Blob
  Storage, Google Cloud Storage)*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage))
* Persist the link check index (currently a full scan per delete/publish, but it reads only models)
* Links to other sites: not checked; a page whose link to another site leads nowhere goes live, and nothing lists such
  links for the editors
* Short links: a page of the type Redirect sends visitors on, but there are no short addresses made for print, with a
  QR code whose target can change later and a count of the visits (the statistics leave redirects out)
* **Redirects, still open:** a redirect leads from one address, or from everything below it, not from a pattern of its
  own (`/2024/*/hello` → `/posts/hello`); the redirects of a site have no list of their own, beside its pages
* Very large files: upload, publish, restore and delivery stream, but moving and copying read a file as a whole
* Image variants: previews of PDFs and videos (the first page, a still), made when publishing like the variants
* Media, the next stages of [DAM.md](DAM.md): shared content in the library (text blocks, data, embedded by the pages of
  every site), external DAMs, a gallery of the images with a tag; moving a file from a site into the library (and its
  references along) is a copy and a delete for now; tags filter the media view and the pickers but not the content view;
  no inheritance from a folder to what is in it; the location is removed from pictures only, not from videos
* Themes: previewing a theme that is not active yet without switching, theme inheritance
* Extensions: no dependencies between extensions yet, and no policy of editions for the catalog yet (see
  [CATALOG.md](CATALOG.md)); the list of job offers of Club keeps an offer listed after its deadline (a list of pages
  listed until the date in `deadline` drops it by itself); the `changes` of a type or an element (see [*A type or an
  element that changes*](CONCEPTS.md#a-type-or-an-element-that-changes)) name its own fields, not those in the entries
  of a list or an object, and no change turns a field into another kind; the pages of workspaces, the history and the
  trash keep the shape they were written in (a page restored from them is a hint); the type editor (Extensions →
  Types) writes no `changes` for a field it renames or removes, and cannot retire a type
* **Catalog, still open** (see [CATALOG.md](CATALOG.md)): a switch-off does not empty a CDN; the AI review runs where
  a package is installed, not where a catalog lists it: the catalog of third parties is to review every version
  submitted the same way, and pack it again from the commit its build names, before people decide
* Extensions, namespaces (later, once extensions of third parties come along): qualified names only where needed.
  Inside, the type is `aurora:home`; a page keeps `type: home` as long as the name is unique on its site, and only a
  real clash has to be written qualified. A fixed prefix everywhere is not planned: it would tie every page to the name
  of the extension (renaming or replacing it would rewrite the content; today the type name is the contract and the
  extension one implementation of it), and a `:` cannot be in a template's file name (Windows), while `.` already
  separates type and view.
* Types and fields in the editorial UI (see [*Extensions*](CONCEPTS.md#extensions)): a type or a field that pages have
  keeps its name (renaming it would rewrite the pages), the content elements of one's own and the views of a type are
  written in the files of an extension or a theme, and an extension written by hand or installed from a catalog is
  changed in its files only
* Kinds of fields (see [*Types with a schema*](CONCEPTS.md#types-with-a-schema-adding-fields-later)): none for a person
  of the site (a reference to the page of the person serves; the accounts of the editorial UI are not content); at most
  100 entries in a list, and lists and groups of fields three deep; a reference carries no data of its own (the role of
  a speaker in a talk needs a list of entries, each with a reference and a role, and the other end of references,
  `referring`, shows no references in entries)
* Lists of content: the element `page-list` lists the pages of a folder, by type, in an order and up to a number; no
  lists put together in the editorial UI from the pages of a whole site, filtered by their fields and shown as a table
  or as a feed
* Overview of changes: the check of a dry run reads all models (a cache by content hash would limit that to the changed
  ones)
* Links in running text: no anchors on list items, no anchors in other places than at the end of a block
* Direct editing: no removing of an image (only swapping; removing in the form), uploading images only in the UI under
  "Media", no editing of lists of simple values and of values in `{…}` notation without losing comments; unchecked in
  Safari and Firefox (seen in Chromium; jsdom simulates neither typing nor layout)
* Marks in the text: no underline; colors and sizes only as styles of the theme, none chosen freely; a mark other than
  superscript, subscript and a text style covers whole words only (the notation cannot mark part of a word); no image
  in running text (it is an element of its own); a cell of a table holds one line, no merged cells
* Editorial UI: seen in Chromium only; undo goes through the changes of the draft (the text typed until a pause is
  one), in an input of the form through the browser's own, and not back past a save; a language written from right to
  left turns the UI around, but not yet the sites (the themes set no direction and are laid out from left to right)
  nor the fields of content in the form; translating Camus in the UI shows a text without the place where it appears,
  proposes no translation of the AI service, and a text goes into the pack without a second person looking at it
* Accessibility: the editorial UI and the themes are checked by a program (axe-core, see `tools/a11y`), not yet with
  screen readers by the people who use them; the check of the pages (see [EDITORIAL.md](EDITORIAL.md)) cannot tell a
  passage in another language that is not marked as one, nor whether captions say what is said, and sees the contrast
  of a theme only where the theme says what its colors stand with
* **Concurrent editing** (largely implemented). The editor names who else has a page open, is changing it or keeps a
  draft of it, shows a page somebody saved as saved now where it holds no changes, and otherwise says who saved and what
  they changed (see [*Who else works on the page*](EDITORIAL.md#editing-directly-in-the-page)); saving a draft of a page
  somebody saved since the draft began merges the two (see [*Draft*](EDITORIAL.md#editing-directly-in-the-page), package
  `internal/yamlmerge`): what only the other changed stays, a text both changed in different lines is put together line
  by line, and the editor chooses where both changed the same. Open: (1) the rest of the three-way merge: the first
  change of a draft at a version somebody saved over, and saving without a draft (the settings of a site), still get the
  dialog "Somebody was faster", now with who saved and what (directly in the page only the edited fields are then
  written, in the form/YAML the whole file), and two changes within one line are a choice, not merged word by word, (2)
  who is there is held in the memory of the editorial server that serves the UI (an active/active editorial server would
  need a shared store for it), (3) a draft belongs to one person, the settings of a site have none, (4) whoever was
  saved over is told of pages saved through the editor (see [*Saved over*](EDITORIAL.md#editing-directly-in-the-page)),
  not of the settings of a site saved anyway, of a workspace taken with "overwrite", of a page saved through the API
  without `version`, or of a deleted page created again; where several people made the changes that were saved over,
  each hears of all fields lost, (5) no editing together while others type: what somebody else changes in the page or
  the form shows once it is saved, not letter by letter as it is typed
* **Login, still open** (the built-in login, providers through OpenID Connect, a second factor and passkeys are
  implemented, see [*Login and users*](SETUP.md#login-and-users)): through a provider only the ID token is read, not the
  userinfo endpoint; a shared throttle counter (today per instance)
* **Editorial server with several replicas working at once** (active/active; not implemented, active/passive is: see
  [*Active/passive*](OPERATIONS.md#activepassive)). Stateless are the login (header), the preview, the editing mode
  (cookies) and the UI; theme and image variant caches live per instance. With shared storage (an RWX volume or the SQL
  driver for the working tree, a shared `publish.dir`) it starts up, but **all locks live in the process** and the store
  has no atomic "compare and set": (1) saving, direct editing and restoring check the file version and write under a
  mutex in the process: between replicas a short window remains in which two editors overwrite each other despite the
  check (the SQL driver also writes unconditionally, without `WHERE version = ?`; a working tree in a bucket writes only
  over the version it listed); (2) publishing is only serialized in the process and `ACTIVE` is set without
  compare-and-set: with two simultaneous publishes on different replicas one can be overwritten (the releases stay, but
  one is not live); (3) `activations.jsonl` (O_APPEND) is not strictly atomic between clients on NFS (in a bucket it is:
  a conditional write); (4) the hash cache (`hashcache.json`) is overwritten by the last writer (extra work only).
  Active/passive rules these races out; active/active would need compare-and-set in the store (SQL: `WHERE version = ?`,
  file system: a lock), a distributed lock for publishing, the history in SQL or an object store, and tests with two
  processes on shared storage. Also open: active/passive outside Kubernetes (two VMs on shared storage, with a lock on
  it instead of a Lease)
* **Restoring, still open:** restoring with "remove what did not exist in the release" for a folder (only the whole
  release knows `prune`), undoing a restore (overwritten changes in the working tree are gone afterwards), restoring
  into the release instead of only into the working tree
* **Content elements, still open:** in the page a new element goes behind an existing one or at the end of a list, but
  not in front of the first one (the form can); only `page` and untyped pages render elements (articles and events have
  their own templates); no elements shared between pages, no hiding or scheduling of one element, no settings per column
  (alignment, background), no paging inside a list element (folders are read directly, not their subfolders); changes
  inside the elements lose their comments; the fallback templates use inline styles (a theme restyles them with
  templates of its own)
* **Copy/move, still open:** moving works inside one site only; there are no redirects for folders (one per page would
  be needed); the overview of changes does not detect renames (it shows "deleted" plus "new"); references in **themes**
  (templates with fixed paths) are not updated; only path values that are a line of their own (or sit in a one-line
  `[…]`/`{…}` notation) can be rewritten, everything else is reported as "not safe"
* Events: no calendar view in the browser, no filter by category (only by venue and days), a date of a recurring event
  has no page of its own (only a change and a note), and structured data (JSON-LD) carry no note; the audit request
  calculates with the current time, not with `?at=`; the list reads all models of the folder on every render (for very
  many events an index would be needed)
* **Sites, still open:** comments in a file of the site store are lost when it is saved from the UI; a rename does not
  change the start site in the settings of the users (it falls back to the default site); a site cannot be copied as a
  template yet, and none follows another as a copy that takes its changes over
* Several languages (see [*Content in several languages*](SETUP.md#content-in-several-languages)): a fallback
  (`fallbacks`) fills in the title and the fields of a page and the pages of a list, not its metadata (a description for
  search engines), the texts of an entry a translation leaves empty in a list of entries, or the full-text search, which
  finds the pages of the language only; and nothing beside the language sets versions of a page apart (a country or an
  audience with content of its own, each falling back to another)
* **Coming from another CMS, still open** (see [*Coming from WordPress*](EDITORIAL.md#coming-from-wordpress) and
  [*Coming from TYPO3*](EDITORIAL.md#coming-from-typo3)): imports from WordPress and TYPO3 only, none from Joomla or
  another CMS. From WordPress no comments through the REST API (it does not tell the addresses of their writers, an
  export file does), no post types of plugins (products, the episodes of a podcast plugin into the type of the extension
  Podcast), no custom fields (ACF), no translations of WPML or Polylang into the folders of the languages, one site of a
  network at a time. From TYPO3 the export as XML only (not T3D), no forms of the form framework as pages of the type
  Form, no visitor accounts (fe_users), no plugins but the list of the news, no old addresses of news (they depend on
  the routing of the site), the content elements of extensions other than the Bootstrap Package, container and
  gridelements only as far as their heading, text and images go. An import goes on when its dialog is closed, but
  nothing but the log says how it ended
* Search engines: `lastmod` is the time the file of a page went live, not when what it shows changed (an overview whose
  list grew, a page whose inherited elements changed); an Article has no `dateModified` (the HTML a release keeps is
  made before it goes live)
* Observability, still open: the log goes to stdout and not through OTLP (Alloy collects it); the AI plugins and the SQL
  driver have no spans of their own; no profiling (Pyroscope)
* **Visitor statistics, still open** (see [*Visitor statistics*](SITES.md#visitor-statistics)): no length of a visit;
  the time on the page a visit ends with and the links to other sites followed only with the script of the site; no
  record of consents to it; Grafana shows the totals, the goals and the events, not the pages or the sources (see
  [*Visitors in Grafana*](OPERATIONS.md#visitors-in-grafana); those as CSV); what a CDN answers is not counted
* Search: no text of spreadsheets, of the old formats of Office or of scans (OCR), the index of a site in the memory of
  every live server (fine for thousands of pages, not for millions); the words searched for in the editorial UI only
  (Grafana counts the searches, by site and whether they found something); no facets (filters beside the results by
  type, folder, language or date) and no "Did you mean?" for a query that finds nothing
* **Headless, still open** (see [*Querying the pages of a site*](API.md#querying-the-pages-of-a-site)): no GraphQL;
  the query of the pages keeps of a site its first 20,000 pages, the editorial server reads them anew for every query,
  and the audit server does not answer it
* Rate limiting in the blocker, Markdown rendering
* Kubernetes: the Helm chart has no notices over TLS, no audit server, no Alloy and no probes of the sites from outside
  (see [*Helm chart*](OPERATIONS.md#helm-chart)); the manifests in `deploy/k8s` are for a local cluster with one node
  and images built locally; the operator of [OPERATOR.md](OPERATOR.md) is a concept, nothing of it is built
* **The image for AWS, still open** (see [*An image for AWS*](OPERATIONS.md#an-image-for-aws)): no image built and
  published yet, neither public nor in the AWS Marketplace; `camus-setup` sets up neither e-mail nor AI assistance;
  Camus on the machine is updated by hand or with a new image; one machine, without a second one that takes over
* Platforms (see [*Scaled to zero*](OPERATIONS.md#scaled-to-zero)): buttons for Cloud Run and Azure Container Apps and a
  script for Fly.io set Camus up asleep while nobody visits, but the buttons work only once the repository is public and
  its images are published, and none of them has run on its platform yet
* **The project, still open:** no MCP server of the documents (agents find them through `llms.txt`, see
  [skills/](../skills/README.md)). The budgets of size and speed and the agents as editors (see
  [*Budgets*](../CONTRIBUTING.md#budgets) and [*Agents as editors*](../CONTRIBUTING.md#agents-as-editors)) have not run
  in the CI yet, which works once the repository is on GitHub: the first times were measured on a laptop, with room for
  a slower runner, and no model is named for the agents
