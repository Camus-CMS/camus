# The concepts of Camus

**English** · [Deutsch](CONCEPTS.de.md)

How Camus works inside: the way a request takes, what a page, a theme, an extension and a package are, how media,
releases and publishing work, and what keeps it safe. For whoever builds sites, themes and extensions on Camus or works
on Camus itself; how to set it up, [SETUP.md](SETUP.md) says, how to run it, [OPERATIONS.md](OPERATIONS.md).

## Request pipeline

```
Source (live: active release | editorial: VFS | audit: release/point in time) + its sites (site store)
                                  │
Host/X-Forwarded-Host ─► Site ────┤
                                  │
  Authz ─► Path translation ─► Request blocker ─► Dispatcher ─► Cache ─► Render
  roles     site root + path     method, "_"/"."    choose view,  releases template (full/teaser/…),
  (header)  → resource path      paths, deny regex  send response only     API (JSON), redirect, …
```

| Key feature | Where | State |
|---|---|---|
| Phases authz → translation → blocker → dispatcher → cache → render; each wraps the ones after it (middleware) | `internal/pipeline` | ✔ |
| Path → file (model) | `site.Candidates` (`/a/b` → `<root>/a/b.yaml` or `…/b/index.yaml`) | ✔ |
| The dispatcher chooses the view, render the handler for it | `internal/render` (`Handler` interface, `Match(env, view, model)`) | ✔ template, API, redirect, iCal, feed |
| Themes (layout, assets, settings, ZIP upload) | `internal/theme` | ✔ |
| Extensions: types, elements, views and themes that come together, chosen per site | `internal/theme/extension.go`, `/extensions` | ✔ directories, the upload of a ZIP, packages for a catalog (`camus package`), the catalog with its view, installing, updating and removing, the look for new versions and withdrawals with the e-mail ([CATALOG.md](CATALOG.md)) |
| Language packs: Camus in further languages, data only (the UI, the sign-in pages, the e-mails, what the core shows on the sites, dates and numbers) | `internal/langpack`, `/languages` | ✔ English and German built in, the upload of a ZIP, packages for a catalog, the template and the check (`camus language`) |
| Types, fields, content elements and their checks: the core and what a theme adds | `internal/schema` (`core.yaml`, `Registry`) | ✔ |
| Full page / teaser / headless | view via the `.json` extension, `Accept`, `?view=`; teaser through `{{ .Env.Render . "teaser" }}`; the query of the pages of a site (`/-/pages.json`, `render.Env.Query`, [API.md](API.md#querying-the-pages-of-a-site)) | ✔ |
| Resource drivers as a virtual FS | `internal/resource` (VFS with mount points) | ✔ fs, mem · sql (compiles, not tested against a database) |
| Live and editorial server + publishing | `internal/publish`, `internal/admin` | ✔ |
| Traceability, restoring, audit server | releases + activation log, `activate`/`checkout`, mode `audit` | ✔ |
| Stateless/scalable, cache, NFS or a bucket | live pods poll the `ACTIVE` pointer, and the editorial server tells them of every switch (`internal/livenotify`); the cache key contains the release ID; the stores in a directory or a bucket (`internal/objectstore`, `internal/publish/bucketstore.go`) | ✔ in-memory cache, S3 and S3-compatible services, Azure Blob Storage, Google Cloud Storage · Redis/Infinispan: interface present, adapter missing |
| Multisite | `internal/site` (the site store `/site-store`, one file per site, versioned with the releases; host / `X-Forwarded-Host`, wildcards, default site, off the net) | ✔ |
| Protection against broken links | `internal/linkcheck` (see below) | ✔ |
| Search engines: one address per page and one host per site, robots.txt, sitemap, the tags in the head | `pipeline.Dispatcher`, `pipeline.Engine.CanonicalHost`, `internal/render/seo.go` | ✔ |
| Search of a site: forms of words, typos, phrases, documents by their text (PDF, Word, PowerPoint, OpenDocument), protected pages filtered, in the release; what visitors search for | `internal/search`, `internal/filetext`, `internal/render/search.go`, `internal/render/documents.go`, `internal/render/documents_files.go`, `internal/publish/search.go`, `internal/admin/search_api.go` | ✔ |
| Visitor statistics without cookies: page views, visits with entry and exit pages and the bounce rate (of each entry page as well), the time on a page estimated from the next view, visitors of a day and of each page (a salted hash of the day in a HyperLogLog), files opened, forms sent, goals, sources, campaigns, devices, addresses that do not exist, every list as CSV; with a script per site, off by default and asking first where the site wants (with a question of its own in the language of the page, or through a consent tool of the site), the time a page was shown and the links to other sites followed; visits, visitors, events and goals as metrics for Grafana | `internal/analytics`, `pipeline.Engine.Visits`, `internal/admin/analytics_api.go`, `deploy/monitoring/grafana/camus-visitors.json` | ✔ |
| Feeds of the overviews (RSS 2.0) for feed readers and social networks, podcasts for podcast apps and directories | `internal/render/feed.go`, `internal/render/podcast.go` | ✔ |
| Media described once: description, caption, credit, rights, expiry; IPTC/XMP; where used ([DAM.md](DAM.md)) | `internal/media/embedded.go`, `internal/admin/media_api.go`, `internal/render/mediameta.go` | ✔ stages 1 to 3: the library for media, duplicates, streams, quotas, archives, location removed, descriptions required, crops around a focal point, AVIF and lossy WebP, variants in the release, made when publishing · shared content, previews of PDFs and videos, external DAMs planned |
| Accessibility: every page checked as visitors get it for what keeps people out (images, links, buttons, fields, frames, tables, headings, by WCAG 2.1), in the editor with the drafts, among the hints and when publishing; what the theme writes told apart from the content | `internal/a11y`, `internal/render/check.go`, `internal/admin/accessibility_api.go`, `internal/publish/accessibility.go`, `internal/render/captions.go`, `internal/ui/web/js/accessibility.js`, `internal/ui/web/js/dialogs.js`, `tools/a11y` | ✔ stages 1–4: the check, required per site, a report, the contrast of a theme, the language of a passage, captions, tables with a column of heads and a caption, the statement with what the check finds; the editorial UI and the themes to WCAG 2.1 AA (the keyboard kept in dialogs, names, contrast, skip links), checked with axe-core |
| Export and import of a site: its working tree (pages, files with their metadata, settings, patterns, navigation) as a ZIP archive, taken into another site with the checks of every import; one dialog that recognizes an export of Camus, WordPress or TYPO3 ([EDITORIAL.md](EDITORIAL.md#export-and-import)) | `internal/admin/siteexport_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ |
| Coming from WordPress: posts, pages, media, menu and old addresses from an export (WXR, a ZIP with the uploads) or the REST API of a site online, the blocks of Gutenberg as content elements, a report of what was not taken ([EDITORIAL.md](EDITORIAL.md#coming-from-wordpress)) | `internal/wordpress`, `internal/siteimport`, `internal/admin/wordpress_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ · the comments of the visitors from an export file · the comments through the REST API, the post types of plugins, custom fields and the translations of WPML or Polylang open |
| Coming from TYPO3: the tree of pages at its addresses, the content elements (of the Bootstrap Package, container and gridelements too), the news of the extension news, files, translations and redirects from the export of Import/Export (XML, a ZIP with the folder of its files and the configuration of the site) ([EDITORIAL.md](EDITORIAL.md#coming-from-typo3)) | `internal/typo3`, `internal/siteimport`, `internal/admin/typo3_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ · T3D, forms, visitor accounts, other plugins and the old addresses of news open; no import from Joomla |
| AI assistance: pre-translating, writing in the form, descriptions and focal points of images, a help assistant; the service as one of the plugins (see the next row) | `internal/ai`, `internal/ai/help`, `internal/plugins/ai.go`, `plugin/ai.go`, `cmd/camus-ai-openai`, `cmd/camus-ai-bedrock`, `internal/admin/ai_api.go` | ✔ OpenAI-compatible services (OpenAI, Ollama, vLLM, LiteLLM …) and Amazon Bedrock · a glossary for translations planned |
| Plugins: programs of their own in the container, as a sidecar or a service (HTTP/JSON, CloudEvents), which hear what went live, follow the pages of a type, note something on a page, offer actions in the UI, show views and cards of the dashboard that Camus draws, have settings per site, give the templates functions, answer routes on the sites, take pages as a channel, check pages before a release, work at times of their own, keep documents in a store and answer for the AI service | `plugin` (the protocol and the SDK for Go), `internal/plugins`, `internal/admin/plugins_api.go`, `internal/admin/plugin_views_api.go`, `cmd/camus-cloudflare`, `cmd/camus-cloudfront`, `cmd/camus-jobwall`, `cmd/camus-weather`, `cmd/camus-channel` | ✔ releases that went live, events of pages, notes, actions for a site and a page, views and cards drawn as data, functions for templates and routes on the live servers, channels, checks that hold a release, schedules, a store per plugin (editorial server), rights an administrator grants one by one, a sandbox for those in the container (Linux) that holds them to the hosts granted through a proxy of Camus; Cloudflare, CloudFront, Jobwall, the weather, a place elsewhere as a channel · open: the store on the live servers |
| Cache tags: the live servers name what a response shows (its files, folders and versions in other languages), the events name what to empty | `internal/cachetag`, `internal/pipeline/cachetags.go`, `internal/config/cachetags.go` | ✔ the headers of Cloudflare, CloudFront, Fastly, Akamai, Bunny and KeyCDN; the plugins for Cloudflare and CloudFront empty by tag |
| Observability: log and access log (JSON), metrics and traces with OpenTelemetry (OTLP, Prometheus) | `internal/telemetry`, `deploy/monitoring` (dashboards and alerts for Grafana, the visitors from the access log), see [*Observability*](OPERATIONS.md#observability) | ✔ |

## Pages, themes and extensions

### Model

A YAML file with `type`, `title`, `meta`, `fields`. Anchors and aliases are read, but no YAML whose aliases, written
out, add more than 100,000 values, or ten times its own where that is more: it is refused when it is read, a page as any
other file, since every walk through its values would go through every copy (a "billion laughs"). The `type`, together
with the view, chooses the template of the theme (`<type>.<view>.gohtml`, falling back to `default.<view>.gohtml`).

**Themes**. A theme is a directory `/themes/<name>/` in the virtual file system, or
`/extensions/<extension>/themes/<name>/` when an extension brings it:

```
themes/paper/
  theme.yaml              version (required), title, description, author, config, settings, styles; as a package
                          license, homepage, camus, icon (see Packages below)
  templates/
    layout.gohtml         optional: wraps the "full" view, the content is in {{ .Content }}
    mail.gohtml           optional: the frame of the e-mails to the visitors (see E-mail subscriptions)
    <type>.<view>.gohtml  article.full, article.teaser, article-list.full, … ; default.<view> as the fallback;
                          <type>.mail and default.mail: a page as the e-mail of a newsletter (else the built-in one)
    field-<group>.gohtml  optional: the look of a kind of field where Env.Fields shows the fields of a page by their kind
                          (facts, textarea, blocks, image, url, references, list, object, elements; else the built-in
                          one)
    partials/*.gohtml     any further files with {{ define }} blocks (names = file names, unique)
  assets/css/…            static files, served under /assets/… (reserved!)
```

* **Per site:** `<site-root>/_site.yaml` (a model of type `site`, never public) chooses the theme, the extensions and
  the settings; without the file the built-in theme `camus-default` applies.
  ```yaml
  type: site
  fields:
    theme: paper
    extensions: [club]            # see Extensions below
    settings: {accent: "#0a6e4f", font: sans}
    synonyms:                     # the words its search takes for one another, see Search
      en: ["car, automobile, auto", "fruit => apple, pear"]
  ```
* **Settings**: the theme declares them in `theme.yaml` (`text`, `boolean`, `select`, `color`, `number`, `image`, with a
  default); the values per site are in `_site.yaml` and arrive in templates as `.Settings.<name>`. `.Config` is the
  fixed theme configuration, `.Theme` the manifest. A color says what it stands with in the light scheme under
  `contrast` (`against`: a color or another color setting; `darken`: the percent of black the theme mixes into it there;
  `use`: what for, translated with the theme's `translations`), and the settings in the editorial UI show the contrast
  of the color chosen with each, marked below the 4.5:1 that WCAG 2.1 asks of text. The shipped themes say it of their
  accent.
* **Styles** of running text: a paragraph, a heading or a quote can have one (`{.lead}` at its end, beside an anchor
  `{#name .lead}`), and so can a span of text in it (`[text]{.accent}`, a link too: `[text](target){.accent}`); both
  come out as the class `style-<name>` of their element, which the stylesheet of the theme gives its look. The core has
  a few every theme offers: for blocks `lead`, `note`, `warning`, `small` and `center`, for text `accent`, `large` and
  `small`. `.Env.Head` writes their look into the head of the page, with selectors that weigh nothing
  (`:where(.style-lead)`), so any rule of the theme for the class wins. Its colors are two variables of the theme:
  `--accent-text`, its accent as a color of text (readable on the background, light and dark), and `--accent-soft`, a
  light background in it; without them they come from the color of the text. The shipped themes define both. A theme
  names its own under `styles` in `theme.yaml`, with the label the editor shows (translated with its `translations`);
  one that names a style of the core gives it its own label and look (the core then writes none for it):
  ```yaml
  styles:
    blocks:
      - {name: note, label: Tip}       # its own look for a style of the core
      - {name: boxed, label: Box}
    text:
      - {name: brand, label: Brand color}
  ```
  The editor offers the styles of the core, then those of the theme. A style the theme does not know stays in the text
  and keeps its class.
* **Templates** are Go templates. Data: `.Model`, `.Settings`, `.Config`, `.Theme`, `.Site`, `.View`, `.Env`, in the
  layout additionally `.Content`.
  * **Views** can be named freely: `<type>.<view>.gohtml`. Usual are `full`, `teaser` and `card`; `?view=card` calls
    a view directly, `{{ .Env.Render "ref:/…" "card" }}` embeds it (missing targets stay empty).
  * **The heading of an embedded view** takes its level from the list it stands in, so that the headings of a page skip
    none (WCAG 1.3.1): the view writes `<h{{.Env.HeadingLevel}}>…</h{{.Env.HeadingLevel}}>`, and the list says which
    heading it lies under with `Under`: `{{(.Env.Under 1).Render . "teaser"}}` right below the title of the page (the
    teasers are headed h2), `Under 2` below a heading h2 of its own, as a list element with a title; where the list says
    nothing, h3. The overviews and list elements of the core and of the shipped extensions say it. A theme styles the
    title of a card by a class, not by `h3`, so that it looks the same at every level.
  * **`.Env`:** `Asset "css/x.css"` (→ `/assets/…?v=<hash>`), `MediaURL "ref:/media/x.png"`,
    `Picture`/`ImageURL`/`SrcSet`/`ImageSize`/`FocusPosition`/`Placeholder` (image variants, crops and placeholders,
    see below),
    `AltText target own`/`Caption target own`/`Credit target`/`MediaMeta target` (the description, caption, credit and
    metadata of a medium, see Media), `Captions video` (the captions of a video: the WebVTT files beside it,
    `talk.en.vtt` for `talk.mp4`, each with `.URL`, `.Lang`, `.Label` and `.Default`, that in the language of the page
    first and shown at first), `Href "/"`, `URL target`, `PublicPath target`, `Render target view`,
    `Children "/path" limit` (every page directly in a folder, newest first), `Articles "/path" limit` (only its
    articles; `ArticlePage` pages through them, see [*Events*](SITES.md#events)), `ArticlesBelow "/path" limit` (the
    articles of a folder and of every folder below it, newest first: the latest news of a whole site, as on the front
    page of a newspaper; it reads the folders whenever it renders, so it belongs on a page or two),
    `ChildrenOfType "type" "/path" limit` (all four leave out what the visitor may not see, see [*Protected
    pages*](SITES.md#protected-pages)), `Find "/_navigation"` (hidden models such as navigations; `nil` if there is
    none), `Parent target` (the page at the nearest address above: for `/program/music/concert` the page
    `/program/music`; a folder without an index page is passed over; `nil` for the home page) and `Ancestors target`
    (every page above, from the home page down: the trail of a breadcrumb navigation), `Alphabetical options` (the pages
    of a folder from A to Z for a register, under their titles and under the other names of a field: every letter with
    its entries, sorted as German sorts a list of words, Ä as A and ß as ss; options `source`, `type`, `aliases`,
    `letters`), `PageList options` (the pages of a folder for a list that is no overview of articles or events, as the
    element `page-list` shows them: options `source` (empty: the folder of the page), `type`, `sort` (`date`, `title`,
    `field`, `field-desc`), `sort_field`, `limit` and `until`, a field with a date after which a page is no longer
    listed; the list ends by itself, as one of events does), `Referring options` (the pages that name a page in a field
    of references, the other side of a link: the services of an office; options `to`, `field`, `source` (a folder; its
    own page counts too, with `/` the home page), `type`, `sort`), `File target` (the name, kind and size of a media
    file for a link to download it: `anmeldung.pdf`, `PDF`, `24 KB`; `nil` when it is missing), `Head model [options]`
    (what search engines and shared links read in the head of a page, see [*Search engines*](SITES.md#search-engines)),
    `SearchForm`, `SearchPage`, `SearchSuggest`, `SearchQuery` and `Search` (the search of the site, see
    [*Search*](SITES.md#search)), `Field path kind [placeholder]` and `Editing` (direct editing, see above; no output
    live), and `NotFound` (the page is the site's not-found page); in the language of the page: `Lang`,
    `Languages target`, `Home`, `T text [name value …]`, `Tn count one other`, `Fmt layout value` and `When start end`
    (see [*Content in several languages*](SETUP.md#content-in-several-languages)).
  * **Functions:** `blocks` (plain text → paragraphs, `##`/`###` headings, `>` quotes, `-` lists, `1.` numbered lists
    (`.Kind` `ol`, `.Start` the number of the first item), a list inside an item indented below it (`.Items`, each with
    `.Text` and `.List`); the text of each block stays as written, with its marks; a `\` at the end of a line of a
    paragraph or a quote is a line break; a block whose lines all begin with `|` is a table (`.Kind` `table`, `.Rows`
    with the text of its cells, all as many, `.Head` whether the first row is its head (the line of dashes `|---|:-:|`
    below it), `.Side` whether the first column heads the rows (equals signs in the first cell of that line,
    `|===|---|`), `.Align` the alignment of each column from that line: `left`, `center`, `right` or empty, `.Caption`
    its caption, a line `: …` above it); a leading `\` protects a paragraph that starts with `##`, `>`, `-`, `1.` or
    `|`), `list block` (a list from `blocks` as HTML: `<ul>` or `<ol>`, the lists inside it, the text of every item as
    `inline` gives it), `table block` (a table from `blocks` as HTML: `<table>` in `<div class="text-table">`, its
    caption in `<caption>`, its head in `<thead>` with `<th scope="col">`, the first cell of every other row a
    `<th scope="row">` where the first column heads the rows, the alignment of a column on its cells, the text of every
    cell as `inline` gives it; `.Env.Head` gives it lines between the rows where the theme has no rule for it),
    `inline text` (the text of a block escaped, with its marks `**bold**`, `_italic_`, `~~struck through~~`,
    `==highlighted==`, `` `code` ``, `^superscript^` and `~subscript~` as `<strong>`, `<em>`, `<s>`, `<mark>`, `<code>`,
    `<sup>`, `<sub>` (superscript and subscript also inside a word, `m^2^`), its line breaks as `<br>`, its links
    `[text](target)` as `<a>`, its spans with a style `[text]{.name}` as `<span class="style-name">` (a link with one as
    `<a class="style-name">`), its passages in another language `[text]{lang=fr}` as `<span lang="fr">` (with a style
    too: `[text]{.name lang=fr}`), and web addresses such as `https://…` or `www.…` and e-mail addresses in it as links,
    outside code and links; punctuation after an address is not part of it; the shipped themes use it for every block,
    and the stored text stays as it is), `attrs block` (the attributes of the element of a block: its anchor, `{#name}`
    at its end, as `id` (`.ID` of the block), its style, `{.name}`, as `class="style-name"` (`.Style`):
    `<h2{{attrs .}}>`), `anchored` (the blocks as `blocks` gives them, with an anchor for every heading that has none:
    made from its text as the editor makes the name of an anchor, "Über uns" → `ueber-uns`, numbered where it is taken;
    `.Auto` says so, and the element carries `data-camus-auto-id` (`attrs` writes it), which keeps the editor from
    writing it into the text; for a theme that lists the headings of a page as its contents. A link from another page
    can only name an anchor written into the text), `plain text` (the text of a block without its marks, as it reads:
    for the entries of such contents), `table text` (with a text: the rows of a table written as text, one per line, as
    lists of cells: `a | b`, `| a | b |` and the line of dashes below a head as Markdown writes them; `\|` is a `|` in a
    cell), `lines text` (the lines of a text that say something, trimmed), `videoEmbed address` (a video of YouTube or
    Vimeo: `.Service`, `.Src` of its player, `.Link` to it there; nil for any other address),
    `mapEmbed latitude longitude zoom` (a place on a map of OpenStreetMap: `.Src` of the map with a marker on it,
    `.Link` to the place there; nil without a place on the map), `aspect ratio` (`16:9` as CSS writes it, `16 / 9`),
    `faq text` (`.Intro` and `.Entries`, each with its `.Question`, a heading block, and its `.Answer`, blocks: `blocks`
    and the partial `prose` take blocks read before as they are), `faqLD text` (those as a schema.org `FAQPage` for
    `<script type="application/ld+json">`), `truncate N text`, `readingtime text`, `toint`, `default def value`, `dict`,
    `join`, `lower`, `upper`, `hasprefix`.
* **Themes are part of every release.** That is why an audit request shows content with the theme of that time, and a
  rollback also restores the theme. A theme goes live with a normal or a partial publish, e.g.
  `{"paths": ["/themes/paper", "/sites/blog/_site.yaml"]}`.
* **Validation**: on upload and on every publish the theme must exist and compile (syntax, unknown functions,
  `default.full.gohtml` present), and the settings of the site must match the schema; otherwise 422 with a list of
  problems. A theme that cannot be loaded at runtime makes live fall back to the built-in theme (and log), the
  editorial UI shows the error. **The templates are compiled, not run:** one that fails while it renders a page (a
  field it takes for a text holds a list, say) goes live with the theme, and that page answers 500 and is logged; look
  at the pages of every type of a site in the preview before a theme goes live.
* **No Content-Security-Policy** goes with the pages of a site: the core writes small styles and scripts into them (the
  structured data, the consent bar, the editing in the page), and a theme may as well. An installation that wants one
  sets it at its proxy, with `'unsafe-inline'` for styles and scripts; the frames of `embed` and `map` need their
  `frame-src` (see *Content elements*).
* **Settings of a site in the form editor:** `_site.yaml` opens (from **Extensions** → *Settings ✎*, or the row
  **Site settings** in the content list) as a form of its own with the home page as the preview: the theme (with its
  description), a checkbox per installed extension (the one of the theme ticked and fixed), and a typed input per
  setting of the chosen theme (color picker, choice, number, yes/no, media choice) with its description and a mark when
  it differs from the default. Choosing another theme shows its settings at once and names those it does not know, which
  saving drops. A value set back to its default leaves the file; values the file already holds stay. A site without
  `_site.yaml` opens all the same, and saving creates the file. Saving goes through
  `PUT /_camus/api/sites/{site}/config` with `{"theme", "extensions", "settings", "version"}`: the settings need the
  role `publisher`, the theme and the extensions the role `admin`; the theme must exist, the extensions must exist and
  agree, the settings must suit the theme (`422` with the problems), and a stale `version` is a `409` like for a page.
  In YAML mode the file is saved as it is (role `admin`). Comments in `_site.yaml` are lost when saving from the form.
* **Management by API:** `GET /_camus/api/themes`, `GET /_camus/api/themes/{name}` (the description with the settings),
  `PUT /_camus/api/themes/{name}` (ZIP, role `admin`), `DELETE /_camus/api/themes/{name}` (role `admin`; `409` with
  `used_by` while a site uses it, or when the theme comes with an extension), `GET|PUT /_camus/api/sites/{site}/theme`
  (switching: `admin`), `PUT …/theme/settings` (role `publisher`), `PUT /_camus/api/sites/{site}/config` (all at once,
  see above). The ZIP is unpacked and checked against limits (2000 files, 10 MB per file, 50 MB in total); paths outside
  the theme, symlinks and hidden files are rejected or skipped. The theme is compiled as a trial and checked with every
  site that uses it: a version that would give a site a problem it does not have now is refused (`422` with the
  `problems`).
* **Security:** templates can deliver any HTML/JS. Uploading and switching is therefore reserved for `admin`;
  settings are validated by the schema, values are escaped according to their context when rendering.

### Metadata (`meta`)

Every page can have a `meta` section next to `fields`. What Camus and the shipped themes do with it:

| Field | Effect |
|---|---|
| `date` | **Sorts lists:** `Env.Children` (and with it the post and event lists, the home page) puts the newest page first, then by title. **A page without a date comes last.** It is shown in articles (built-in theme and Aurora). Written as `2026-10-24`. The date of an **article** may have a time, `2026-10-24T08:15` (in the time zone of the site, or with an offset), so the articles of one day come in the order they appeared; a date alone is the start of its day. A new article gets the minute it is created. |
| `author` | Aurora shows "von …" in the byline of an article. |
| `tags` | Aurora shows them as a list on cards and in the article (there are no tag pages, no filter). |
| `description` | What search results and shared links show (`Env.Head`, see [*Search engines*](SITES.md#search-engines)); without it the short description or the introduction, cut to about 160 characters. |
| `noindex` | `true`: search engines leave the page out (`X-Robots-Tag`, the robots tag in its head, not in the sitemap), and so does the search of the site; visitors still reach it. |
| `lang` | Sets the `lang` attribute of the page (both layouts). Not in the schema: add it with "+ Feld". |
| everything in `meta` | Is searched for `ref:` references (link check, moving, delete protection) and is part of the JSON of a page (`.json`). |

**The schema describes `meta` like `fields`:** a list of fields with a name, label, kind, `required`, `help` and
`default`. There are two levels: shared fields that every type has (`meta:` at the top of `core.yaml` or of an
extension's `types.yaml`; the core defines `date`, `description`, `noindex` and `offline_at`), and fields a type adds
under `types.<type>.meta` (`article` adds `author` and `tags`; a field with the name of a shared one replaces it, which
is how `article` gives the date the default `today`). A type turns the shared fields off with `inherit_meta: false`
(events do: their times are in `fields`). An extension adds shared fields of its own the same way, without Go code. The
new kind **`tags`** is a list of short texts (up to 50, up to 80 characters each); the editor takes it as
comma-separated text, with the tags of the site's pages, files and folders as suggestions for the one being typed.
`default: today` on a date field means the day the page is created, `default: now` on a field of a date with a time
(`datetime`) the minute it is created, `default: here` on a folder field the folder it is created in (a new article
overview shows its own folder).

* **Editor:** the section "Metadaten" appears where the type has metadata fields, with typed inputs (a date picker,
  text, a checkbox, tags); meta keys the schema does not know stay reachable under "Weitere Felder"; an event has no
  such section (unless its file already has something in `meta`). A new page gets only what is required or preset (an
  article: `meta: {date: <today>}`), so the file stays lean.
* **Publishing** checks `meta` like `fields`: a date must look like `2026-10-24`, so `2026-9-1` (which would sort
  wrongly) is refused with the page named; tags must be short texts; required metadata must be there. Events do not
  check `meta`.
* **API:** `GET /_camus/api/sites` returns, per type with a schema, the effective `meta` fields in
  `schemas.<type>.meta`, and the shared ones in `meta` for every other type.

### Extensions

An extension brings what belongs together and is not the look of a site: page types, content elements, shared meta
fields, plain views for them, and themes. Every part is optional. It is a directory `/extensions/<name>/` in the virtual
file system (mounted like `/themes`, see `configs/camus.yaml`):

```
extensions/club/
  extension.yaml          version (required), title, description, author; as a package license, homepage,
                          camus, icon (see Packages below)
  types.yaml              types, elements, element_categories, meta, translations (as in core.yaml); extend,
                          extend_elements
  templates/              views of its types and elements: <type>.<view>.gohtml, element-<type>.gohtml, partials
  themes/<name>/          themes, laid out like /themes/<name>/ (optional)
```

* **Per site:** `_site.yaml` lists the extensions in `fields.extensions` (in the order they apply). A theme that comes
  from an extension brings it along: a site with the theme `aurora` uses the extension `aurora` without listing it.
  Installed extensions are shared by all sites; each site chooses its own.
* **Types belong to extensions, not to themes** (see *Types with a schema* above): switching the theme never changes
  which types a site has, apart from those of an extension that only came with the theme. A type is defined by one
  source alone; the others add optional fields to it under `extend`.
* **Views:** a page of a type is shown with the theme's own `<type>.<view>.gohtml`, otherwise the view of an extension
  that has one, otherwise the theme's `default.<view>`. A content element likewise with `element-<type>.gohtml` of the
  theme, of an extension, or of the built-in theme. An extension can therefore show its types in any theme, and a theme
  can restyle them. In the built-in theme, the plain one of every site without a theme, an extension's view comes before
  the theme's own: an extension that adds fields to a type of the core (the speakers of an event) shows them there too.
  Extension templates are a template set of their own: they have the functions and `.Env` of every template, but not the
  theme's partials.
* **Fields by their kind:** `{{.Env.Fields .Model}}` shows the fields of a page as its type defines them, in their
  order, for a type without a view of its own: the `default.full` of the shipped themes call it, so a type of an
  extension or one made in the editorial UI shows its pages in every theme. The short values that follow one another (a
  text, a number, a date, a date with a time, a choice with its label, yes or no, tags) are facts with their labels; a
  text of several lines is a paragraph (the short description `teaser` the lead), running text is running text, an image
  a picture with its description (the field `<name>_alt`, else that of the medium), a link a button with the label of
  the field, a list of references the cards of what it names, a list of entries its entries (as a table where each
  field of them holds a short value, else as cards). Left out are the areas of content elements (`Elements`
  shows them), a folder, a focal point, an aspect ratio, and the rule and the notes of a recurring event; names after
  the model leave out what the template shows itself: `{{.Env.Fields .Model "teaser" "body"}}`. An empty field is there
  only while the page is edited directly, with a placeholder, to be filled in place. Each group has a template of its
  own, `field-facts`, `field-textarea`, `field-blocks`, `field-image`, `field-url`, `field-references`, `field-list`,
  `field-object` and `field-elements` (the content elements in an object; those of the page `Elements` shows)
  (`.gohtml`):
  the theme's, else the built-in one. It receives `.Field` (the facts `.Facts`, a list), with `.Name`, `.Kind`, `.Label`
  (in the language of the page), `.Value`, `.Text` (the value as a visitor reads it: a date written out, the label of a
  choice), `.Time` (for `<time datetime>`), `.Href`, `.Alt`, `.Path`, `.Edit` (the mark for direct editing) and
  `.Empty`, and `.Model`, `.Env`, `.Settings` and `.Config`. A type without a definition has its fields shown by what
  they hold.
* **Publishing:** extensions live in the working tree and are part of every release like themes; the overview of changes
  groups them as **"Extension …"** (a partial publish with `{"paths": ["/extensions/club"]}`). Publishing checks for
  every site that its extensions exist and are valid, that their definitions agree, and every page against the merged
  schema.
* **Management:** the extensions of a site are chosen in its settings (see *Settings of a site in the form editor*
  above); the **Extensions** view lists the installed extensions with what they bring and who uses them. API:
  `GET /_camus/api/extensions` (role `editor`), `PUT /_camus/api/sites/{site}/extensions` with `{"extensions": [...]}`
  (role `admin`; `422` if one is missing, broken or disagrees), `DELETE /_camus/api/extensions/{name}` (role `admin`;
  `409` with `used_by` while a site uses it). `GET /_camus/api/themes` lists the themes of extensions with `extension`;
  uploading a theme under a name an extension uses is refused (`409`).
* **Types made in the editorial UI:** the tab **Types** of the **Extensions** view lists the types of Camus and of every
  extension with their fields and how many pages have each. An administrator makes an extension for types of their own
  there (`POST /_camus/api/extensions` with `name`, `title`, `description` and the `sites` that use it at once; its
  `extension.yaml` says `editable: true`) and defines its types: a title, the fields with a label and a kind (a short
  text, a text of several lines, running text, a date, a date with a time, a number with its bounds, yes or no, a choice
  with its options, tags, a link, an image, references with what they name, the pages that name the page with the field
  of references they name it in), whether a field is required, a help text, the property of schema.org it gives, content
  elements below the fields, and the translations of the texts in the other languages of the UI. A new type starts with
  a short description, an image and a text. Fields added to a type of another source (`extend`) cannot be required; a
  page of that type shows them by their kind after what its view shows, unless the view places them itself with
  `{{.Env.AddedFields .Model}}`. Every change writes the `types.yaml` of the extension anew:
  `PUT /_camus/api/extensions/{name}/types` with `types`, `extend`, `translations` and the `version` it was read in
  (role `admin`; `409` for an extension written by hand or installed from a catalog, `409` with the code `stale` when it
  changed in between, `422` with the `problems` when a site that uses it would get one, `409` with the code `in_use`
  when a type that pages have would go, `409` with the code `failing`, the `count` and the first `pages` when pages
  would fail at publishing, saved all the same with `force`). `GET /_camus/api/types` (role `editor`) lists the sources
  with their types, what they add to others and who uses them, and the pages per type. A type or field that pages have
  keeps its name, and views are written in the files of a theme or an extension, not in the browser.
* **Upload:** an extension comes as a directory (in the repository, or through the API for files) or as a ZIP, like a
  theme: `PUT /_camus/api/extensions/{name}` with the ZIP as the body (role `admin`; at most 20 MB, 2,000 files, 10 MB
  each and 50 MB together unpacked; one directory at the top is removed). It is loaded as a trial with the themes it
  brings and refused (`422`) if it is broken; a theme it brings must not have the name of one in `/themes` or in another
  extension (`409`). Then every site that uses it is checked with it, as choosing the extensions checks them: a version
  that would give a site a problem the site does not have now is refused (`422` with the `problems`, each named by its
  site). A version that changes pages as its `changes` say, or that leaves pages failing at publishing, asks first
  (`409` with `code: confirm` and the `reasons`; the request again with `?confirm=true` uploads it, see [*A type or an
  element that changes*](#a-type-or-an-element-that-changes)). Otherwise the directory `/extensions/<name>` is
  replaced, the pages and drafts are migrated (the answer says how many: `migrated`), and the change goes live with the
  next publish. The upload of a theme does the same.
* **Security:** like themes, extensions run their templates in the origin of the editorial UI, so only `admin` may write
  under `/extensions` (editing endpoints, upload, restore).

### Packages

An extension and a theme are packages: a ZIP for each version, which a catalog can offer (see [CATALOG.md](CATALOG.md)).
Their manifests can say what a catalog shows of them, each field optional:

```yaml
license: MIT                       # the license, an SPDX expression
homepage: https://example.org/club # an address of http or https
camus: ">=1.4, <2"                 # the versions of Camus it works with: conditions (>=, >, <=, <, =) separated by commas
icon: icon.svg                     # a file of the package: SVG, PNG or WebP
```

`package.yaml` beside the manifest is written by Camus when it installs a package from a catalog (see *The catalog*
below), so a package never brings one along. The command `camus package` makes packages for a catalog, checks them, and
makes the index of a catalog of files:

```sh
camus package keygen -dir keys camus-2026            # keys/camus-2026.key signs (keep it secret), keys/camus-2026.pub verifies
camus package pack -o dist extensions/club           # dist/club-1.0.0.zip: the same files make the same bytes
camus package sign -key keys/camus-2026.key -catalog catalog.camus.io dist/club-1.0.0.zip   # dist/club-1.0.0.zip.sig
camus package verify -key keys/camus-2026.pub dist/club-1.0.0.zip
camus package withdraw -key keys/camus-2026.key -reason "breaks the form" dist/club-1.0.0.zip   # dist/club-1.0.0.zip.withdrawn
camus package index -key keys/camus-2026.pub dist   # dist/packages.json, and the icon of each package beside the ZIPs
```

* **pack** checks the package by itself (its manifest, that its templates compile, the types of an extension each on
  its own) and wants a semantic version (`1.2.0`); hidden files stay out, and the folder of `-o` is made where it is
  not there. How a package fits with the core and the other extensions (a name taken twice, a type it extends, a group,
  a condition or a category it names, a required field it adds to pages already written) only an upload checks: upload
  it to an installation for trying before it goes into a catalog. Its files are sorted and carry the same time, so
  packing again gives the same ZIP; a ZIP of the same name with other content is not overwritten, since other content
  needs another version.
* **sign** signs a statement about the version with an Ed25519 key: the catalog, the name, the kind, the version, the
  versions of Camus, the size and SHA-256 of the ZIP and the time it is published, in canonical JSON (RFC 8785). The
  signature file holds the statement, the ID of the key (the name of its file) and the signature.
* **verify** checks the signature with the keys given and that its statement is about the ZIP: a ZIP changed by a single
  byte, another key or another name is refused.
* **withdraw** signs that a version is withdrawn (a vulnerability, a broken release), with the reason, for the catalog
  its signature names. Camus no longer installs it, and says so where it is installed. With `-switch-off` it is
  switched off where it is installed too (see *Switched off* below; not for a language pack).
* **index** makes the index of a folder of ZIPs with their signatures and withdrawals (`camus.catalog/v1`): every
  signature must name the same catalog and be about its ZIP, and with `-key` check with one of those keys. A version
  withdrawn is no longer offered; the texts and the icon of a package come from its newest version. The addresses are
  relative to the index, so any web server can serve the folder as a catalog.

**The page of a package**, `<name>.yaml` beside its ZIPs, gives what a catalog shows of it beyond its manifest, each
field optional. `camus package index` and a folder as a source (see *The catalog*) read it:

```yaml
pictures: [club-jobs.webp, club-map.png]  # files beside it: PNG, JPEG, WebP, GIF, AVIF or SVG; the first is on the card
tags: [association, events]
page: https://example.org/club            # its page on the web, http or https
changes:                                  # what a version changed
  1.2.0: Jobs by place.
```

### The catalog

The editorial server installs extensions and themes from the catalogs its configuration names, each with the keys that
sign its packages (the public key as `camus package keygen` prints it). There is none by default: the official catalog
`catalog.camus.io` comes with its key once it runs. Only the editorial server talks to a catalog; its requests go
through the proxy of the environment and say `User-Agent: Camus/<version>`, nothing else about the installation.

```yaml
catalog:
  sources:
    - url: https://extensions.example.org/packages.json
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}
      # builders: {ci-2027: "MCowBQYDK2VwAyEA…"}  # the keys of its pipelines: only versions they built
      # min_age: 72h                     # how long a new version waits before it is offered (the default; a folder: 0)
    - dir: /srv/catalog                  # a folder of this machine, with what camus package index reads
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}
    - dir: ./catalog                     # for development: the packages of the repository, without signatures
      unsigned: true
  check: 1h                              # how often to look for new versions and switch-offs (the default); 0: only when the view opens
```

* A source is the address of an index (`url`, http or https) or a **folder** of this machine (`dir`) with what
  `camus package index` reads: the ZIPs with their signatures and withdrawals, and the pages of the packages. Camus
  makes the index of a folder itself, anew whenever its files change, and leaves out what it cannot read, naming it in
  `problems`.
* **A folder for the development of packages** is `unsigned: true`: the ZIPs as `camus package pack -o <folder> <dir>`
  makes them are enough, pages if wanted. Camus makes their statements itself, for the catalog `localhost` and with the
  time of the file as published, and ignores signatures and withdrawals there; what it installs from there is checked as
  every package is but for the signature, and its `package.yaml` says `unsigned: true`. Only a folder can be unsigned,
  and an unsigned one names no keys; the server warns at its start that it has one.
* **The catalog of the repository,** `catalog/`, is such a folder, and the example configuration names it: the
  extensions and themes of the repository packed, each with pictures of the demo site that uses it, on a screen and on a
  phone, light and dark, its tags and its changes. A test makes sure that its ZIPs are the packages as the repository
  has them; after a change to one, `go test ./tools/repotest -run TestTheCatalog -pack` packs them anew, and
  `node tools/catalog-pictures/catalog-pictures.js` takes the pictures anew (see `catalog/README.md`).
* **The minimum age** (`min_age`, default `72h` for an address, `0` for a folder): a version new in a catalog is
  neither offered as an update nor installed as the newest until it has been there that long, so that the catalog can
  withdraw it before it spreads, where the key of its publisher was misused or the pipeline that built it was taken
  over. Its age counts from the later of the time it was published, which its signature covers but whoever signs it
  chooses, and the time this installation first saw it in the index, which no signature moves back; a version whose ZIP
  changed counts as new. What the index offered when this installation first looked at the catalog counts from when it
  was published, so that a new installation does not wait for what was long there. The first sightings lie beside the
  releases (`catalog-seen.json` in `publish.dir`), so that neither a restart nor the other server of an active/passive
  pair starts the waiting again. A withdrawal never waits.
* **Builders** (`builders`, named as the keys are): the keys of the pipelines that build the packages of a catalog. A
  build (`<zip>.build`, made by `camus package attest` in the pipeline) says from which repository, commit and folder a
  ZIP was packed, and by which run; it is signed only where packing that folder again gives the ZIP byte for byte, and
  `camus package verify -from` does the same for anyone with the commit. Where a source names builders, Camus offers
  and installs only a version whose build one of them signed, naming the others in `problems`, so that the key of the
  catalog alone no longer makes a version that Camus installs; without builders, a key of the catalog checks a build.
  The view shows the build beside the version, `GET /_camus/api/catalog` gives it (`build`), and an installation keeps
  it in `package.yaml`, in `origin.build` and in the audit.
* `GET /_camus/api/catalog` (role `admin`): what each source offers (its `address`, the address of its index or its
  folder, and `unsigned`), as far as its keys vouch for it (a version or a withdrawal whose signature does not check is
  left out and named in `problems`), with each version saying whether it suits this Camus (`suits`, see
  [*Versions*](OPERATIONS.md#versions) under *Build*) and, where it waits for the minimum age, when it is offered
  (`available`), the `newest` version that may be installed, a newer one that waits (`next`, with its `version` and
  `available`), and what is `installed`: its `version`, its `origin`, an `update` its catalog offers, and the reason
  where it was `withdrawn`. An index is fetched at most once a minute, and asked with `If-None-Match` whether it
  changed.
* `POST /_camus/api/catalog/install` with
  `{"source": "<address>", "name": "club", "version": "1.2.0", "sha256": "9f2c…"}` (role `admin`; without `version` the
  newest release that suits and does not wait). `sha256` is the hash of the ZIP that was shown, so that a consent is to
  that package alone: where the catalog now offers the version with another hash, the answer is `409` with
  `"code": "changed"`, and the view asks to look at it again. Camus downloads the ZIP, checks its size and hash against
  the statement its catalog signed, and that its name, kind and version are those signed; a version withdrawn or not for
  this Camus is refused (`422`), a catalog that cannot be reached or that serves another file is `502`. The package is
  unpacked within the limits of an upload, loaded as a trial and checked with every site that uses it (`422` with the
  `problems`, `409` for a theme of another's name), and only then written into the working tree with its `package.yaml`:
  the source, the signed statement with its signature, the build with its signature, when and by whom, and the SHA-256
  of every file. It answers `201` with what it wrote, and `200` with `"unchanged": true` for the version that is there.
  Installing over an older version, over files changed by hand, or over a package installed by hand or from another
  catalog, and a version that waits for the minimum age, asks first: `409` with `"code": "confirm"`, the `reasons`, and
  the `version` and `sha256` it would install, and again with `"confirm": true` and that `sha256`, which a confirmation
  needs (`400` without). The change goes live with the next publish, like every change.
* `GET /_camus/api/catalog/image?source=<address>&url=<address>` (role `admin`): a picture or the icon of a package,
  only one its index names: from the folder, or fetched by the editorial server (an image of at most 8 MB) and kept for
  an hour, so that the browser asks no catalog itself. It is served with a sandbox, so that an SVG runs nothing.
* The lists of the extensions and themes name where one came from (`origin`: the catalog, the version, when and by whom,
  `unsigned` from an unsigned folder, the `build`, and the files `changed` since); an upload by hand has no
  `package.yaml` and no `origin`. The audit records an installation (`package.install`, with the catalog, the version,
  the hash and the key, or `unsigned`, and the `repository`, `revision` and `builder` of its build) and a removal
  (`package.remove`).
* **The view.** Where a catalog is configured, administrators find the tab *Catalog* under *Extensions*: a card for each
  package with its icon, its first picture, the title, the description, the author, the newest version and what is
  installed of it; a search (in titles, descriptions, names and tags), filters by kind and tag, and *installed only*. A
  card opens the details: the pictures, what the package says of itself, and its versions with their changes, each to
  install. Where the API asks first, the view asks with its reasons. The tab *Installed* names where a package came from
  and what was changed by hand since, and removes one that no site uses.
* **New versions and withdrawals.** The editorial server looks at every catalog at its start and then every
  `catalog.check` (asking with `If-None-Match`), and whenever the view opens. What a catalog says of a package installed
  from it, a newer version that may be installed or the version installed withdrawn, the lists of the extensions and
  themes show with where it came from (`origin.update`, `origin.withdrawn`), the menu counts it at *Extensions*, and
  `GET /_camus/api/catalog/news` (role `admin`) gives it without asking a catalog. Where e-mail is set up, every
  administrator hears of each news once (the e-mails of the kind `catalog`, see *E-mails*): what they were told is
  recorded with their user settings, so a restart tells nothing twice, and whoever becomes an administrator hears of
  what is open. Installing the update ends it. With `check: 0` the server looks only when the view opens, and tells
  nobody.
* **Switched off.** A withdrawal that switches the version off (see [CATALOG.md](CATALOG.md)) goes, when the editorial
  server looks, into a list beside the releases (`catalog-switched-off.json` in `publish.dir`, by kind, name, version
  and catalog), which every server reads anew while requests come, at most once in `live.poll_interval`, and not at all
  while none come (`internal/catalog/switchoff.go`). The themes of the server (`theme.Manager.Switch`) then serve a site
  that uses that version as if it were not there: the built-in theme with the settings of the site it knows in place of
  a theme, nothing in place of an extension; the HTML a release keeps is not sent for the site meanwhile, and the cache
  keys of the pages name what is off. The view, the lists and the news say *Switched off* (`switched_off` with the
  version installed), the audit records it (`package.switch_off`, as the server), and the e-mail of the catalog tells of
  it at once. An administrator switches the version on again with a reason, and off again:
  `PUT /_camus/api/catalog/switched-off` (role `admin`, `{"kind", "name", "version", "catalog", "on", "reason"}`;
  `package.switch_on`). A catalog that no longer switches it off lifts it (`package.switch_on` with `lifted`); one that
  cannot be read lifts nothing.
* **The AI review.** `POST /_camus/api/catalog/review` (role `admin`; the body as for an installation, and `lang`, the
  language of the findings; `404` without an AI service) downloads the version and checks it as an installation does,
  and has the AI service review its text files (`ai.ReviewPackage` in `internal/ai/review.go`, the function `review`):
  in parts of about 40,000 characters with their lines numbered, each file begun by a mark that is new in every review,
  at most 25 parts (`422` for a package with more). The answer is a JSON object per part with the findings (`file`,
  `line`, `end_line`, `quote`, `severity`: `high`, `medium` or `low`, `category`, `title`, `explanation`); a finding
  whose lines do not hold its quote is placed where the quote is, where it is in one place of the file only, and is
  dropped otherwise, and so is one of a file the package does not have (`dropped` counts them). A finding keeps the
  lines of the file (`code`), not the quote. Files that are no UTF-8 text, and those with a line longer than 2,000
  characters, are `unreviewed` with the reason (`binary`, `minified`). The review is kept by the hash of the ZIP beside
  the releases (`catalog-reviews/<sha256>.json` in `publish.dir`, and `catalog-reviews/index.json` with what each
  found), and recorded in the audit (`package.review`, with the counts and the model). `GET /_camus/api/catalog`
  gives each version a review kept (`review`: the counts, when, for whom, with which model),
  `GET /_camus/api/catalog/review?sha256=<hash>` the review itself, and installing a version whose review found
  something `high` asks first (`409` with the reason). The view has a column *AI review* in the versions of a package:
  **Review**, or what was found, which opens the findings with the lines they cite.

### Shipped extensions

* `extensions/aurora`: the theme Aurora (`themes/aurora`, see *Shipped themes* below) and the type of its home page,
  `home` (subtitle, hero image, the folders and numbers of the latest posts and the next events; the button of the hero
  is still a free field). The demo's blog site uses it through its theme.
* `extensions/club`: for a club or an association. The types `job` (a job offer: place, kind of work, deadline, how to
  apply, text) and `team-member` (role, photo, e-mail, text; listed alphabetically, without a date), the elements
  `job-list` (the offers of a folder, newest first) and `team-list` (the team of a folder as a grid of portraits), plain
  views for all of them, and German translations. The demo site uses it: its home page shows both lists, `/jobs` and
  `/team` hold three offers and three people (with SVG portraits). An offer stays listed after its deadline until it is
  deleted (lists that end by themselves exist for events only).
* `extensions/demo`: what the demo site adds to the core, without Go code. Articles and pages get a `sidebar` (an
  inherited area) and `related` (up to four references to pages); its gallery is the element `gallery` of the core now.
  On the demo site the home page holds the sidebar for all pages (welcome, next events, contact); `/news/multisite`
  hides the contact, `/team` and `/building-blocks` take nothing, `/news/hello-camus` and `/jobs` add their own. The
  page `/building-blocks` shows the elements together (text, image, columns with lists, gallery, the lists of Club), the
  header the menu from `_navigation.yaml`. The type `board` is a page with lists of entries, `/team/board`: the members
  of the board and the committees, each with a list of its members; having no view of its own, it shows them with
  `field-list`, and its German version translates the offices and the tasks entry by entry.
* `extensions/culture`: for a cultural association, with the theme Stage (see *Shipped themes*). Fields for the core's
  events: `category`, `doors` (when doors open), `price` (admission), `ticket_url` and `sold_out` ("Ausverkauft" instead
  of the ticket button; once the event is over there is no button at all). The event overview of the core, its element
  `event-list` (as a list) and a group get `without_images` ("Without images": the lines without the images of the
  events, where the theme shows them; a box to tick off, so that a list saved before it keeps its images). The type
  `group` (a working group: short description, color, image, contact, text) is the index page of a folder that holds its
  events; its page shows the next events and a look back with paging. The type `landing` is a page made only of content
  elements, without a heading of its own (the home page). Elements: `event-highlight` (the next event of a folder,
  large; it changes by itself when the event is over), `group-grid` (the groups of a folder as tiles with the number of
  their upcoming events), `callout` (an info box with a button) and `download` (a file to download with a title and a
  note such as "PDF, 2.4 MB"). Events and groups get a field `elements` ("Pictures and downloads": images as a gallery
  below the text, flyers), as an article of the core has one, a group also `contact_photo`. Plain views for every theme
  and German translations. The demo site `kulturkreis` uses it.
* `extensions/newspaper`: for a newspaper or a news site, with the theme Broadsheet (see *Shipped themes*). Articles get
  a `kicker` (a word or two above the headline), an `image_caption` and `see_also` (up to four references, "More on the
  topic"). The type `front` is a front page: a line of breaking news with a link, the top stories (`top`, up to three
  references; empty: the newest articles), the latest news of a folder and all its subfolders beside them
  (`latest_source`, `latest_limit`; without the top stories), and below them the sections as content elements. The
  element `news-section` shows the newest articles of a section, its folder and the folders below it, below a heading
  that links to the page of the folder, arranged by `layout`: `lead` (the first large, the others as headlines beside
  it), `row`, `headlines` or `opinion` (commentary, the author first). Both read their folders with `Env.ArticlesBelow`.
  Plain views for every theme and German translations. The demo site `rundschau` uses it.
* `extensions/docs`: for a documentation, a manual or a knowledge base, with the theme Manual (see *Shipped themes*).
  The type `doc` (a page of the documentation: `teaser`, `body`, `elements`) and three content elements (notes are the
  element `note` of the core, which began here; Manual shows it in its own way): `code` (`code`, `language`, `caption`),
  `table` (`rows`: one row per line, the cells separated by `|` as Markdown writes them; `head`: the first row is the
  head; `side`: the first column heads the rows; `caption`) and `steps` (`title`, `steps`: one step per line, numbered).
  The order of the pages is that of the navigation, which a documentation shows as its table of contents. The plain
  views list the headings of a page as its contents (the template function `anchored`). Plain views for every theme and
  German translations. The demo site `handbook` uses it.
* `extensions/conference`: for a conference or a symposium, with the theme Podium (see *Shipped themes*). A session is
  an event of the core with the fields `format` (talk, keynote, workshop, panel, break, get-together), `track` (a
  reference to a page of the type `track`), `speakers` (up to eight references to pages of the type `speaker`), `level`,
  `language`, `slides` and `video`, so it keeps its calendar file and its structured data. The type `speaker` (`role`,
  `organization`, `photo`, a short and a long biography, `website`) lists the person's sessions, the type `track`
  (`color` from eight, a description) its sessions. The type `schedule` is the program: the sessions of a folder day by
  day as a grid of the rooms and the times (`Env.Timetable`), the rooms in the order of the field `rooms`, the tracks of
  the folder of `tracks` as a legend; a recurring session is in it on each of its days, between the days of the fields
  `from` and `to`. Elements: `speaker-grid`, `session-list` (the sessions of a folder by time, of one format if wanted)
  and `track-grid`. Plain views for every theme and German translations. The demo site `fachtag` uses it.
* `extensions/civic`: for the website of a town, a district or another public body, with the theme Agora (see *Shipped
  themes*). The type `service` is a service from A to Z: its other names (`aliases`, under which the register lists it
  too), the offices responsible and the contact persons (references), what is required, the documents to bring and the
  fees (one per line), the duration and the deadlines, the links to apply online and to book an appointment, the forms
  to download (references to media, each with its kind and size, `Env.File`), the legal basis, and a text in easy
  language. The type `office` (address, room, phone, fax, e-mail, opening hours, the booking of appointments, the access
  for wheelchairs, a map, an image) lists its contact persons and its services, the type `contact` (role, office,
  responsibility, phone, e-mail, room, photo) and the type `life-event` (a symbol from eleven, a description) their
  services: the other side of their references, read with `Env.Referring`. The type `service-index` is the register: the
  services of a folder from A to Z under their titles and their other names (`Env.Alphabetical`), a letter bar that
  links only the letters with entries. The type `easy-read` is a page in easy language; Agora has a view of its own for
  the statement on accessibility, a type of the core. Elements: `service-finder` (a search of the services with a link
  to the register), `service-tiles` (chosen services), `life-event-grid` and `office-list`. Plain views for every theme
  and German translations. The demo site `lindenhain` uses it.
* `extensions/podcast`: for a podcast, with the theme Studio (see *Shipped themes*). The type `podcast` is the show: its
  short description, its cover, the folder of its episodes, its hosts, what the feed says of it (the author, the e-mail
  of the owner, the category and subcategory of Apple Podcasts, explicit content, episodic or serial, the copyright),
  its addresses at Apple Podcasts, Spotify and YouTube, and a text about it; its feed (`feed: {types: [episode]}`) is
  the podcast that apps subscribe to and directories list (see [*Podcasts*](SITES.md#podcasts)). The type `episode` is
  an episode: its audio (a file of the site or the address of one at a podcast host), the duration, the number and the
  season, the kind (episode, trailer, bonus), explicit content, a cover of its own, its guests, the chapters (one a
  line, `12:34 The interview`), the show notes and a transcript. The type `voice` (role, photo, a short and a long
  biography, website) is a host or a guest; the page lists the show the person hosts and the episodes the person is a
  guest of (`Env.Referring`). Elements: `episode-list` (the newest episodes, each to play), `episode-player` (one
  episode with its player and its chapters, on any page), `podcast-subscribe` (the feed and the addresses at the
  directories) and `voice-grid`. Plain views for every theme and German translations. The demo site `hoerweite` uses it.
* **Caching:** parsed themes are cached by the hash of their directory and survive release switches
  as long as the theme stays the same. Assets are delivered conditionally by their version (304 without reading).

### Types with a schema: adding fields later

#### The types belong to Camus and its extensions, not to the theme

The definitions of a site come from its sources, merged in this order (package `internal/schema`):

1. **The core** (`internal/schema/core.yaml`): the page types `article`, `page`, `event`, `event-list` (an overview of
   the events of a folder), `venue` (a place where events take place, see [*Events*](SITES.md#events)), `article-list`
   (an overview of the articles of a folder, page by page: `per_page`), `redirect`, `search` (the search page, see
   [*Search*](SITES.md#search)), `subscribe` (the subscribe page, see [*E-mail
   subscriptions*](SITES.md#e-mail-subscriptions)), `form` (a form visitors send, see [*Forms*](SITES.md#forms)),
   `account` (the account page, see [*Visitor accounts*](SITES.md#visitor-accounts)) and `accessibility-statement` (the
   statement on accessibility, in the parts of the model statement of the EU; its field `issues` suggests `barriers`,
   which has the editor offer what the check of accessibility finds on the site), the shared metadata (`date`) and the
   content elements. Every site has them, whatever its theme, and the views that go with them are in the built-in theme.
2. **The extensions** of the site (see [*Extensions*](CONCEPTS.md#extensions)), each with its `types.yaml`: types and
   elements of their own (sections `types` and `elements`: Aurora's `home`, Club's `job` and `team-member`), optional
   fields for the types and elements of the core and of other extensions (sections `extend` and `extend_elements`),
   categories for elements (`element_categories`, see *Categories* under [*Content
   elements*](CONCEPTS.md#content-elements)), shared meta fields (`meta`) and translations (`translations`).
3. **The theme** only adds translations (of its settings and the placeholders of its templates); a `theme.yaml` with
   `types`, `elements`, `element_categories`, `meta`, `extend` or `extend_elements` is refused with a pointer to
   extensions.

#### A type or an element is defined by one source alone

`types` and `elements` define new ones only: a name the core or another extension of the site defines already is an
error that names both, so two extensions that each mean a `home` of their own never silently become one. The
others **add** to it under `extend` (types) and `extend_elements` (elements): fields (and meta fields of a type) with
new names that are not required, so that the pages written for it keep passing whatever else a site uses; its title,
description and kind stay as they are. An added field stands at the end of the form of the type, in the tab it names
(`group`, see [*The layout of the form*](#the-layout-of-the-form)), or where it says: `after: start` right after a field
of the type (after the fields added there before it), `before: teaser` right before one. The fields of a type's own
definition and of entries stand where their list has them, and say neither. A name under `extend` that none of the
sources of the site defines is an error as well, and so is one the same `types.yaml` defines (its fields belong in its
definition). The additions are made once every source has defined its own, so an extension may extend a type of another
one whichever comes first in the list of the site. What does not agree (a type defined twice, a field that exists
already, an added required field, a shared meta field that exists, a field to stand after one the type does not have) is
left out and reported: in the editor (Extensions, the site's row), when choosing extensions (`422`), and at publish
time, which refuses the site until it is fixed. Each schema says where it comes from (`origin`: `core`,
`extension club`).

An article has `teaser`, `image`, `image_alt` and `body` (and its metadata, see above); a page the same plus `elements`
(the content elements); an event its dates, place, image, more images (`images`) and description, in two tabs of its
form, `date` (*When and where*) and `text` (*Text and images*), into which an extension puts its fields too; an article
overview its introduction, folder (`default: here`), number and layout (it lists articles only, newest first); a
redirect its target, status code (410: gone, without a target) and whether it holds for every address below it (`below`,
see [*Search engines*](SITES.md#search-engines)), no metadata. The text of `body` is written in blocks (paragraphs,
`##`, `>`, `-`) in all shipped themes. All of them therefore get typed inputs in the editor, and the check at publish
time covers them (required fields, kinds, order of times). **"New page"** offers every type of the site: those with a
schema and those the theme or an extension only has a view for (without one, a page appears with `default.full`, which
shows its fields by their kind); the Paper theme, which has views only for events and the overview of articles,
therefore offers articles and pages too. Switching the theme keeps the types and their checks; only an extension that
came with the theme goes with it. `GET /_camus/api/sites` returns the merged definitions (`extensions`, `types`,
`schemas`, `elements`, `element_categories`, `meta`, `translations`) and the `problems` of the site.

Models are free: a new field needs only one line in the template. Whoever also wants a matching **input in the editor**,
a **preset for new pages** and a **check at publish time** adds it to the **schema** of the type: in the `types.yaml` of
an extension the site uses, as an optional field of the core type under `extend`:

```yaml
# extensions/tickets/types.yaml
extend:
  event:
    fields:
      - {name: ticket_url, label: Ticket link, type: url}          # ← added later: that is the whole schema change
```

Plus one line in the template: `{{with .Model.Fields.ticket_url}}<a href="{{.}}">Tickets</a>{{end}}`. That is all; no Go
code is involved (a test proves exactly this flow). Field kinds: `text`, `textarea`, `blocks`, `datetime`, `date`,
`time` (a time of day, `19:30`), `url`, `email`, `phone`, `color` (its code, `#1d5fa8`), `image`, `number` (between
`min` and `max`, in steps of `step` from `min` or 0), `range` (a number chosen on a slider between `min` and `max`, 0
and 100 without them, in steps of `step`, 1 without it), `boolean`, `select` (with `options` and `labels`;
`multiple: true` makes it a choice of several, whose value is the list of the options chosen, in their order;
`colors: {red: "#b3202c"}` gives each option the color it stands for, where the choice is the color a theme gives the
page: the form shows it beside the choice, the content list the page and the folder whose page it is in it), `tags`,
`references`, `referring` (the pages that name the page in a field of references, see below), `list` (entries with
fields of their own, see below), `object` (a group of fields that belong together, see below), `elements` (an area of
content elements), `directory` (a folder of the site, as an overview names its source), `focus` (the focal point of an
image) and `ratio` (an aspect ratio, `16:9`), `repeat` (the rule of a recurring event, see [*Events*](SITES.md#events))
and `date-notes` (notes on its single dates, translated); per field `label`, `required`, `help`, `default`, for times
`not_before` (for `repeat`: the field of the first date), and `translate: false` for a text that is the same in every
language (a name), `private: true` for a value that stays on the server: the templates read it, but the JSON of the
page, the query of the pages and the search leave it out (the addresses a form page sends its entries to; see
[API.md](API.md#querying-the-pages-of-a-site)). A field of text that holds a name can suggest names while it is typed,
`suggest`: `types` the page types of the site, `fields` the fields of a type and `date-fields` those with a date, of the
type the field after the colon holds (`fields:page_type`), else of every type; the element `page-list` suggests so.
`form-fields` suggests the labels of the inputs and choices of the same form, for the conditions of the fields of a form
page (see [*Forms*](SITES.md#forms)). How a field stands in the form and the rules of its text (`group`, `width`,
`when`, `placeholder`, `min_length`, `max_length`, `pattern`) are in [*The layout of the
form*](#the-layout-of-the-form).

Publishing refuses an e-mail address that is none (`ada@example.org`, without a name and without `mailto:`), a phone
number with other characters than digits, spaces and `+ ( ) - / .`, a color that is not `#` with six hexadecimal digits,
a time of day other than hours and minutes, a number or a range below its `min`, above its `max` or between its steps,
and an option of a choice of several that it does not offer or names twice; the form of the editor says so while the
value is typed. Where a theme has no view of its own for the type, an e-mail address is a link that writes to it, a
phone number one that calls it (`tel:` with its digits), a color has a swatch before its code, a range a bar that is as
full as its number lies between its bounds, a time of day is written as the language writes it (`Fmt "time"`), and a
choice of several names the options chosen. In the structured data of schema.org a choice of several gives a list.

#### A type or an element that changes

A newer version of an extension (or of a theme) may change its types and elements. What it adds (a field that is not
required, an option) leaves the pages as they are; what it renames or takes away would leave them failing at
publishing. So the definition says under `changes` how its pages come into its new shape, one step after the other, in
the order the versions made them:

```yaml
types:
  talk:
    title: Talk
    fields:
      - {name: hall, label: Hall, type: text}
      - {name: level, label: Level, type: select, options: [basic, advanced], required: true}
    changes:
      - since: 2.0.0                      # the version that made the change (it shows in the messages)
        rename: {room: hall}              # the field room is called hall now
        values: {level: {beginner: basic}} # an option of a choice renamed
        remove: [stream]                  # a field that is gone, with its values
        fill: {level: basic}              # a required field, filled where a page has none
elements:
  banner:
    title: Banner
    retired: true                         # no new ones; those on the pages stay
    fields: [{name: text, label: Text, type: text}]
    changes:
      - {since: 3.0.0, become: hero}      # the banners become heroes
```

Within a step the fields are renamed first, then the values replaced, then fields removed and filled, and last an
element becomes another (`become`, only for one that is `retired`, as its last step). A step names the fields of the
type or the element itself, not those in the entries of a list or of an object. The change of an element holds
wherever it stands: in an area, in a column, in the elements of a list entry or of an object.

A page records no version: a migration takes every step, and a step a page has taken already changes nothing in it.
That holds because a name a step gives up never comes back, which loading the definitions checks like their other
problems (Extensions, the site's row; publishing): a field renamed or removed is no field of the definition any more,
the fields a step renames to, replaces values of or fills are (after the renames of later steps), an option replaced is
no option any more and the one that replaces it is, `fill` fills only a required field with a value that passes, and
`become` leads to an element that is there and not retired.

**Retired** (`retired: true`, on a type or an element): nothing new is made of it. **New page** does not offer the type
(`PUT /_camus/api/models/…` with `create` answers `422`), and the dialogs that add an element do not offer the element
(the insert answers `422`); a page that has one keeps it, shown and edited as before (the form marks it **Retired**),
until a change of it makes it another element. `describe_site` of the MCP server says which are retired.

**Migrating** the pages: installing or uploading a version whose changes find pages to change, or that would leave
pages failing at publishing (a field now required, a type it no longer defines), names them first (`409` with
`code: confirm` and the `reasons`: *2 pages change into the shape of this version, as its changes say: …*). Once
confirmed, Camus writes the package, then brings the pages of the sites that use it into its shape, and the drafts of
the working tree with them (a draft that began from the page as it was begins from the page as it is now). Each edit
is made where it stands in the text, so comments and the layout of the rest stay; where that cannot be done safely,
the page is written anew. Every page is saved as a change of the person who installed the version, and *Changes* shows
it. A page that is still in an older shape (a version copied into `/extensions` by hand, a page restored from the trash
or the history) is a hint, **Page in an older shape**, with what migrating it changes; **Migrate** brings it into shape
(`POST /_camus/api/migrate` with `path`, for whoever may write the page; it answers `changed`, the `edits` and the
`drafts` migrated). The pages of workspaces, the history and the trash keep the shape they were written in.

#### schema.org

A field may name the property of schema.org it gives, `schema` (a path of up to three properties), so that the
structured data of the page and what the channels hear of it (see *Plugins*) carry it whatever the extension calls the
field; `schema_values` maps its values to those of schema.org, a value it does not name adds nothing. Camus writes
structured data for the pages of the types `article` (an `Article`), `event` (an `Event`) and `venue` (a `Place`), with
the fields an extension adds to them (`extend`): on a type of an extension's own, `schema` gives nothing yet. The
extension `culture` maps its price, its ticket link and sold out so:

```yaml
- {name: price, label: Price, type: text, schema: offers.description}
- {name: ticket_url, label: Ticket link, type: url, schema: offers.url}
- {name: sold_out, label: Sold out, type: boolean, schema: offers.availability, schema_values: {"true": "https://schema.org/SoldOut"}}
```

**A list of references** (`type: references`) holds pages of the site (`ref:/posts/a`) and files of the site
(`ref:/media/a.jpg`) or of the library (`lib:/media/a.jpg`), in the order the editor puts them in. The core only has the
kind; what a list is for, its label and its help text come from the extension that defines the field. `only: page` or
`only: media` limits it to pages or to files, `types: [office]` the pages to pages of these types (the pickers of the
editor offer only them), `max` to so many entries (at most 100), `min` asks for so many once there are entries
(`required` for at least one). `fill` names a text field of the same type that the editor fills in with the title of the
first page chosen, while it is empty (the venue of an event puts its name into the location so). The editor shows a page
with its title and a file with a thumbnail, to add with the picker, move and take out, and marks a reference that leads
nowhere; publishing refuses another kind, a reference named twice and more entries than allowed, and the link check one
that leads nowhere. Aurora adds such a list to the article and to the page, the cards at their end:

```yaml
# extensions/aurora/types.yaml
extend:
  article:
    fields:
      - {name: related, label: Read on, type: references, only: page, max: 6, help: "Other pages of the site, shown as cards below the article, in this order."}
translations:
  de:
    "Read on": "Weiterlesen"
```

In a template the list is a list of references like any other:
`{{range .Model.Fields.related}}{{$.Env.Render . "card"}}{{end}}`; marked with
`.Env.Field "fields.related" "references"` and its entries with `.Env.ListItem`, it is edited in the page as well (see
[*Editing directly in the page*](EDITORIAL.md#editing-directly-in-the-page)).

**The other end of references** (`type: referring`) shows on a page the pages that name it in a field of references: a
speaker the sessions whose speakers name the speaker, a venue the events whose venue page it is. `of` names that field,
by its type and its name (`of: event.speakers`): a field of references of pages that may name pages of this type
(`types` empty or with the type), or the site refuses it. The field holds no value: the references stay in the pages
that name the other, in one place, which their translations share, as they share every reference. It is a field of a
page type only, not of an element, of the metadata or of an entry, and has no `required`, `min`, `max`, `default`,
`fill` or `translate`. The editor lists the pages in the form, each with a link to its own form, adds one through the
picker (pages of that type only, a translation for its original) and takes one out; such a change writes the field of
the other page and saves that page at once, with the rights to write it, not into the draft of this page, whose saving
would take out what others added meanwhile. Where the other field names one page only (`max: 1`), adding it there
replaces the page it named before; a change that would fill it beyond its `max`, or leave it below its `min` or empty
where it is required, is refused. A translation shows the pages that name its original and changes none. Where a theme
has no view of its own, the page shows them as it shows references, below the label; a template reads them with
`.Env.Referring`. The venue of the core has its events so (`events`, of `event.venue`), the speaker of the extension
Conference its sessions:

```yaml
# extensions/conference/types.yaml
types:
  speaker:
    fields:
      - {name: sessions, label: Sessions, type: referring, of: event.speakers}
```

**A list of entries** (`type: list`) holds entries that each have the fields `fields` names for them: the members of a
board, each with a name, a role and a photo, or the opening hours of a place, a day and the hours each. Its entries can
have the kinds of fields above but a folder and what belongs to an image or an event alone, lists and objects of their
own (three deep at most) and content elements (see below). `max` allows so many entries (at most 100), `min` asks for so
many once there are entries, `required` for at least one; a list has no `default`, and `id` is no name of a field of its
entries. Every entry has an id of its own (`id`: a small letter, then three to fifteen small letters or digits), which
the editor gives it when it is added and the server when an entry comes without one through the editor or the API (an
agent); an entry written into the files by hand needs one written with it, as publishing refuses an entry without one;
publishing checks every entry, its id, its fields by their kinds and the lists in it, and names the entry a problem is
in ("Members entry 2: "Name" is required"). A translation has the texts of the entries of its original (the fields that
are translated, those of the lists in them too), by their ids: which entries there are, their order and every other
value come from the original, and an entry without a text of its own shows the original's; a list whose entries have no
text is the same in every language as a whole. `schema` on a field of the entries makes every entry an object of the
property the list names (`member` with `name` and `roleName`, say).

```yaml
types:
  board:
    title: Board
    fields:
      - name: members
        label: Members
        type: list
        max: 20
        schema: member
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false, schema: name}
          - {name: role, label: Role, type: text, schema: roleName}
          - {name: photo, label: Photo, type: image}
```

```yaml
fields:
  members:
    - id: anna1
      name: Anna Berg
      role: Chair
      photo: ref:/media/anna.jpg
```

The form shows the entries as cards that open to their fields, or as a table; in the page they are edited like the
content elements (see [*Editing directly in the page*](EDITORIAL.md#editing-directly-in-the-page)). The search finds
the texts of the entries, and a page shows them with the built-in template `field-list` unless its view shows them
itself.

**An object** (`type: object`) is a group of fields that belong together, which `fields` names, as an address has a
street, a town and opening hours: a page holds it as one mapping of their values, without an id. Its fields can have the
kinds an entry can have, a list and an object among them (lists and objects nest three deep at most), and the condition
of one of them (`when`) names another of the same object; an object has no `min`, `max` or `default`. An object none of
whose fields has a value is empty: `required` asks for a value, and the required fields of an object are asked for once
it has one ("Office": "Street" is required). A translation has an object of its own as a whole, as it has a text, where
one of its fields is translated, and shares one without such a field with its original. `schema` on the object and on
its fields makes it one object of schema.org (`address` with `streetAddress`, say).

```yaml
- name: office
  label: Office
  type: object
  schema: address
  fields:
    - {name: street, label: Street, type: text, required: true, schema: streetAddress}
    - {name: town, label: Town, type: text, schema: addressLocality}
    - {name: open, label: Open to visitors, type: boolean}
    - {name: hours, label: Opening hours, type: text, when: {open: true}}
```

```yaml
fields:
  office: {street: 12 Linden Road, town: Lindenhain, open: true, hours: "Tuesdays, 5 to 7 pm"}
```

The form shows the fields of an object in a group below its label; in the page each of them is edited where it stands,
and the small form of an entry has the fields of an object in it. A page shows an object with the built-in template
`field-object`: its label as a heading and its fields as those of a page are shown.

**Content elements in an entry or an object** (`type: elements` among its fields) are a list of content elements of its
own under a name of its own, as an area of the page holds them (see [*Content elements*](#content-elements)): a
committee of a board with a text and a button below its task, say. `types` names the elements it holds (without it every
element but those of a form); it is not inherited. Publishing checks them as those of an area ("Committees" entry 3:
"More"[0] (text): "Text" is required). A translation has them of its own as a whole, entry by entry, as a text; an entry
whose elements it does not have yet shows those of the original. In the page each such list has its button to add an
element, named by its field; its elements are moved, also from one entry into another and to and from the areas of the
page, set and removed as those of an area. The small form of an entry leaves them to the page, and the form edits them
in the entry. A page shows them in the entry, and in an object with the built-in template `field-elements`; the search
finds their texts.

#### The layout of the form

A type with many fields can lay out its form: in tabs, with fields side by side, some shown only while others have
certain values, and texts with rules of their own.

* `groups` (of a type) are the tabs of its form, each with a `name`, a `label` and, if it likes, a `help` text above its
  fields; a field names its tab with `group`, and a field without one is in the first. The form shows tabs from two
  groups on, each with the number of problems in it; the tab chosen stays while the browser tab is open, and a problem
  chosen in the checks of the page opens its tab. An extension adds tabs to a type of another source under `extend`
  (`groups`, after those of the type). A list of entries lays out the form of an entry in tabs of its own the same way
  (`groups` beside its `fields`, which name them); its table shows the fields without them. The metadata of a page has
  tabs as well: `meta_groups` at the top of a source for the shared metadata, and `meta_groups` of a type after them for
  its own; a shared field without a group is in the first. Two sources that name a tab of the metadata alike are
  reported. The small forms in the page show the fields one below the other.
* `width` puts a field beside others: `1/2`, `1/3`, `2/3`, `1/4` or `3/4` of the width of the form (`1/1`, all of it,
  without one). The fields fill a line one after the other; on a narrow screen every field takes the whole width.
* `when` shows a field only while fields beside it (of the page, of its metadata, or of the same entry) have what it
  names: one of some values (`when: {kind: part-time}`, `when: {kind: [part-time, full-time], open: true}`), or, written
  as a mapping, one of them (`is`), none of them (`not`), more or less than a number (`more`, `less`), or several of
  these: `when: {kind: {not: volunteer}, hours: {more: 10, less: 40}}`. `{not: ""}` holds for a field filled in, `""`
  for an empty one. Every field named must match. A condition compares a text, a choice (by values among its options), a
  yes or no, or a number, and only a number is more or less than another; of a field of another kind, an image, a list
  or the rule of a recurring event, it asks only whether it is filled in or empty: the notes on the dates of an event
  show once it repeats (`when: {repeat: {not: ""}}`). A field without a value counts as empty and as `false`, and is
  neither more nor less than a number. A field that does not show is hidden in the form and in the small forms of the
  page, not checked at publishing, left out by `Env.Fields` (which shows the fields of a page by their kind) and not
  found by the search; its value stays, so that it is there again once the condition holds. In a translation, a field
  whose condition names a field it shares with its original is checked in the original.
* `placeholder` is what the empty input of a `text`, `textarea`, `url`, `email`, `phone` or `number` shows, and the
  placeholder of the field in the page.
* `min_length` and `max_length` ask a `text` or a `textarea` for so many characters at least and at most (without the
  spaces around it), which the form counts while they are typed. `pattern` asks a `text` for a form: a regular
  expression (RE2, the syntax of Go) the whole text matches, such as `[A-Z]{2}-[0-9]{4}`. Publishing checks both; an
  empty text is left to `required`.

```yaml
types:
  vacancy:
    title: Vacancy
    groups:
      - {name: offer, label: Offer}
      - {name: apply, label: Applying, help: How and until when.}
    fields:
      - {name: place, label: Place, type: text, width: 1/2, placeholder: e.g. Town hall}
      - {name: kind, label: Kind of work, type: select, options: [volunteer, part-time, full-time], width: 1/2}
      - {name: hours, label: Hours a week, type: number, required: true, when: {kind: [part-time, full-time]}}
      - {name: overtime, label: Overtime, type: text, when: {kind: {not: volunteer}, hours: {more: 10}}}
      - {name: summary, label: Summary, type: textarea, max_length: 160}
      - {name: reference, label: Reference, type: text, pattern: "[A-Z]{2}-[0-9]{4}", group: apply}
      - {name: open, label: Open, type: boolean, group: apply}
      - {name: deadline, label: Apply by, type: date, required: true, when: {open: true}, group: apply}
```

The type editor (Extensions → Types) sets them all: the tabs of a type above its fields, and the tab, the width, the
placeholder, the length, the pattern and the conditions of a field behind "More", a line for each. Loading the
definitions checks them: a tab no group of the type defines, a condition on a field that is not beside it or on a value
a choice does not offer, more or less than on what is no number, a condition that never holds, a pattern that is no
regular expression.

#### Translations

The texts the editorial UI shows from definitions (titles and descriptions of types and elements, labels and help texts
of fields, labels of options, placeholders of fields, labels and help texts of tabs, and the placeholders templates give
to `Env.Field`) are written in one language and translated in a section `translations`: language code → the text as
written → its translation. An extension does that in its `types.yaml` (also for the description in its
`extension.yaml`), a theme in its `theme.yaml` (descriptions of its settings, placeholders of its templates, and the
defaults of its text settings, which a page shows in its language while the site keeps them). The core (`core.yaml`,
together with the placeholders of the built-in templates, which are the views of the core for every theme) is written in
English and translated by the language packs (`site.yaml`, see [*Language packs*](EDITORIAL.md#language-packs)); their
translations apply to every site, like its types, and extensions and themes add or replace entries. A text without a
translation appears as written (see [*Languages*](EDITORIAL.md#languages) under "Editorial UI").

```yaml
translations:
  de:
    "Ticket link": Ticket-Link
    "Add a subtitle …": Untertitel hinzufügen …
```

* **Editor:** matching inputs (date and time with "all day", choice with display texts, number, yes/no, link and image
  with a picker), required fields marked, a hint while typing ("end is before start"). Fields outside the schema stay
  reachable under "More fields" and are never lost. "New page" creates required fields and defaults, everything optional
  only appears in the editor (the file stays lean). Clearing an optional field removes it.
* **Publishing:** all models are checked against the schema of their type (required fields, kind, order of times, links
  only `https`/`http`/`mailto`/`tel`/`ref:`). Violations reject the publish and appear with their location and a link to
  edit them; an event without a start cannot go live. A file in the working tree may be incomplete (a draft); only
  publishing checks.
* **Types without a schema** are left alone. The schema itself is checked when an extension is loaded (unknown kind,
  `select` without `options`, …), and `core.yaml` by the tests.
* **Times** are always written in quotes by Camus when saving (`start: "2026-11-07T20:00"`) so that other tools do not
  turn them into ambiguous timestamps.

**Demo:** `content/sites/blog/events/` holds twelve made-up IT events (fairs, meetups, a hackathon, webinars and
community calls) with an overview and an archive (four per page, so with paging), each translated in `de/events/`. In
the blog every event has an image (an SVG) with a description and a longer text (agenda, practical information); in the
lists the card shows the image as a teaser with the date on it, and an event without an image keeps the plain date box.
The Aurora home page shows the next three (`events: /events`). The dates are fixed and slide into the archive over time.
All four themes ship templates (Aurora: cards with a date badge; Stage: lines with a date tile and the image; built-in
and Paper plainer).

**Demo of a cultural association:** the site `kulturkreis` (`content/sites/kulturkreis/`) is the Kulturkreis Lindenhain
e.V., a made-up association: people, places and addresses are invented, the e-mail addresses end in `.example`. It runs
on the extension `culture` with its theme Stage and on the extension `club` (the board as a team, open positions). Every
working group is a folder in `programm/`: its index page is the group (type `group`), its other pages are its events, in
folders by year (`programm/musik/2026/jazz-im-gewoelbe.yaml`). `programm/index.yaml` (the program, by month, with the
e-mail subscription) and `archiv.yaml` (the archive, by year) are event overviews of the whole folder; the page of a
group shows only its own events and a look back, and an event shows its group (`Env.Parent`). About fifty events from
2024 to 2027 show what the extension offers: prices, door times, ticket links, sold-out events, exhibitions that run for
weeks, events without an image of their own (they show their group's), posters (`whole`), flyers and forms to download.
The home page is built from content elements (highlight, program, info boxes, subscription, tiles of the groups, an
image cut to 21:9, articles). The photos are free ones from Flickr (CC BY, CC BY-SA, public domain): the theme names who
took them, and their license and source are in the metadata of each file (`media/**/_meta/`). The logo, the initials of
the people, the posters and the PDFs were made for the demo.

**Demo of a newspaper:** the site `rundschau` (`content/sites/rundschau/`, http://rundschau.localtest.me:8080/) is the
Lindenhainer Rundschau, a made-up daily newspaper of the same made-up town: every person, company and event is invented.
It runs on the extension `newspaper` with its theme Broadsheet. Every section is a folder with an article overview as
its index page (`politik/`, `wirtschaft/`, `kultur/`, `sport/`, `meinung/`, and `lindenhain/` with the subfolder
`ortsteile/`), twenty articles in all with kickers, captions and "more on the topic". The home page is a front page
(type `front`): the breaking news, the three top stories it names, the latest news of all sections beside them, and
below them the sections as blocks in the four arrangements of the element `news-section` (a lead story with headlines,
commentary, a row, headlines). The illustrations are SVGs drawn for the demo.

**Demo of a documentation:** the site `handbook` (`content/sites/handbook/`, http://handbook.localtest.me:8080/) is the
editorial handbook as a documentation, in English and, below `/de`, in German. It runs on the extension `docs` with its
theme Manual. Every part of the handbook is a folder (`getting-started/`, `pages/`, `media-and-languages/`,
`working-together/`, `the-site/`, `reference/`) with a page for each chapter; `_navigation.yaml` is the table of
contents, and its order that of the pages. The tables of the handbook are the element `table`, its numbered lists the
element `steps`; *About this site* shows the elements `note` and `code` too. The site is made from `docs/HANDBOOK.md`
and `docs/HANDBOOK.de.md` by `tools/handbook-site` (`node tools/handbook-site/handbook-site.js`, see its README): what
is changed in it by hand is gone the next time it runs. Links between the chapters become references to the pages and to
the anchors of their headings, so that the check of the links watches over them as over any site.

**Demo of a conference:** the site `fachtag` (`content/sites/fachtag/`, http://fachtag.localtest.me:8080/) is the
Digital Municipalities Forum 2027, a made-up conference of two days in the same made-up town: every person, organization
and session is invented. It runs on the extension `conference` with its theme Podium, in English with a German
translation in `de/` (the Fachtag Digitale Kommune, http://fachtag.localtest.me:8080/de). `program/index.yaml` is the
program (type `schedule`) with the order of the four rooms and the folder of the tracks; the sessions lie in
`program/wednesday/` and `program/thursday/`, 38 of them with keynotes, parallel talks, workshops over two slots of
talks, panels, breaks and an evening reception, and an exhibition of both days. The speakers are pages in `speakers/`
(their pictures are placeholders with their initials), the four tracks pages in `tracks/`. The home page is built from
the elements `session-list` (the keynotes), `track-grid` and `speaker-grid`. A German session has its own title, texts
and room (`de/programm/index.yaml` names the rooms in German) and takes its times, format, track and speakers from the
original.

**Demo of the services of a town:** the site `lindenhain` (`content/sites/lindenhain/`,
http://lindenhain.localtest.me:8080/) is the website of the made-up town of Lindenhain for its citizens: every office,
person, address and fee is invented, and the links to apply online lead to the reserved domain `.example`. It runs on
the extension `civic` with its theme Agora. `leistungen/` holds 25 services and their register from A to Z (type
`service-index`), with other names such as "Perso" for the identity card; `dienststellen/` eight offices,
`ansprechpersonen/` eleven contact persons, `lebenslagen/` ten life events such as a move or a birth, each with its
services. `barrierefreiheit.yaml` is the statement on accessibility, `leichte-sprache/` the pages in easy language,
`media/formulare/` the forms to download. The home page is built from the elements `service-finder`, `service-tiles`,
`life-event-grid` and `article-list`.

**Demo of a podcast:** the site `hoerweite` (`content/sites/hoerweite/`, http://hoerweite.localtest.me:8080/) is
"Hörweite", the made-up podcast of the town of Lindenhain: talks with the people who keep the town running. It runs on
the extension `podcast` with its theme Studio. The home page is the show (type `podcast`) with its cover, its two hosts
and its feed (`/index.rss`); `folgen/` holds a trailer and six episodes of about a minute each, spoken by the voices of
the system (synthetic speech, made with `say` on macOS), with chapters, show notes and a transcript; `stimmen/` the
hosts and the guests (type `voice`); `ueber.yaml` is a page about the podcast built from the elements `episode-player`
and `podcast-subscribe`. It has no addresses at Apple Podcasts, Spotify or YouTube: it is listed nowhere.

## Media

All non-model files in the site root are served under their path: `<root>/media/logo.png` → `/media/logo.png` (also next
to the pages, e.g. `/news/hello/cover.jpg`). They are part of every release, hence versioned, auditable and releasable
individually by partial publish (`{"paths": ["/sites/demo/media"]}`).
* **Allowed** are only the extensions from `media.extensions` (default: images, `svg`, video (`mp4`, `webm` and `mov`,
  the videos of phones and cameras, which Safari plays and other browsers only when they hold H.264), audio, `pdf`,
  `txt`, `csv`, and the documents of Word, PowerPoint and OpenDocument: `docx`, `pptx`, `odt`, `odp`; not those with
  macros or the old formats of Office, `.doc` and `.ppt`). Models (`.yaml`), HTML/JS/XML, files in `_`/`.` paths and
  everything else answer 404.
* **Streaming instead of a full read:** files are streamed from the store (`resource.Opener`), with range requests
  (seeking in videos, resuming downloads), `HEAD` and 416. Measured: a 40 MB file ⇒ ~11 MB of memory in the live server.
  The write timeout is extended per response for media so that slow downloads do not break off.
* **Caching:** the version (hash) is the `ETag`; `If-None-Match` is answered without opening the file. With
  `{{ .Env.MediaURL "ref:/media/logo.png" }}` you get `/media/logo.png?v=<hash>`: cacheable without limit, changes with
  the content. If the file is missing, `MediaURL` returns `""` and the template leaves the image out.
* **Link protection:** `ref:/media/logo.png` in fields counts like a model reference. A referenced medium cannot be
  deleted (409 with the list of referrers), and a release with a reference to a missing file is rejected (422).
* **Upload:** `PUT /_camus/api/sites/{site}/media/{path…}` (role `editor`), body = file content, limit
  `media.max_upload_bytes` (default 50 MiB, otherwise 413). The content is checked against the extension: disguised HTML
  (e.g. as `.png`) and SVGs with scripts/event handlers are rejected with 422. In addition the server delivers SVG with
  `Content-Security-Policy: sandbox` and all media with `nosniff`. What the file says about itself fills the empty
  fields of its metadata (see *Describing the media*). An upload is never held in memory: it waits in a temporary file
  (`media.upload_dir`, default the temporary folder of the system; in Kubernetes an `emptyDir` as large as the largest
  upload) while it is checked, and goes into the working tree as a stream; publishing, restoring and delivering stream
  media files as well, so a video of a few GB costs no memory (only moving and copying still read a file as a whole). On
  the way:
  * **HEIC:** a photo of an iPhone (`.heic`, `.heif`) becomes a JPEG of the same name, since no browser but Safari shows
    HEIC: upright, its colors brought from Display P3 into sRGB (by its ICC profile or the primaries it names), without
    its EXIF data. Alone or in a ZIP archive; the answer says so (`"converted": "heic"`, `path` the JPEG). HEVC, the
    codec inside HEIC, is covered by patents in some countries: `media.convert_heic: false` refuses HEIC instead, like
    any type not allowed.
  * **Location:** the GPS data of a photo (in EXIF and XMP; JPEG, PNG, WebP) are removed from the original, in place, so
    that the site does not reveal where it was taken (`media.strip_location`, default `true`). The answer says so
    (`location_removed`).
  * **Duplicates:** files with the same content in the site and the library (for the library: in every site) are named
    in the answer (`duplicates`: site, path, `ref:/…` or `lib:/…`); with `?duplicates=refuse` the upload stops there
    (409, nothing written), and the UI asks whether to skip it or upload it all the same. Only files of the same size
    are hashed. The media list names the twins of every file (`twins`), and "Show" offers them.
  * **Quota:** `media.quota` ("5GB"; empty: none) is how much the media of a site may take together, `quota` in its
    definition its own, `media.library_quota` that of the library; an upload beyond it is refused with 507.
    `GET /_camus/api/sites/{site}/storage` → `{"used", "quota", "files"}`, shown below the heading of the media view.
* **Many files at once:** a ZIP archive is unpacked into a folder, its folders included
  (`POST /_camus/api/sites/{site}/unpack/{folder…}`, the archive as the body, up to ten times `max_upload_bytes`; the UI
  does so when a `.zip` is uploaded): every file goes through the checks of an upload, its name made safe for a
  reference ("Bühne 1.JPG" → `buehne-1.jpg`); what cannot be (a type not allowed, a hidden file, one too large, a
  duplicate, the quota) is skipped and named (`{"uploaded", "skipped"}`). `POST /_camus/api/sites/{site}/meta` with
  `{"paths", "set", "unset"}` sets fields of the metadata of up to 2,000 files at once (a credit for a whole shoot; not
  the tags, which have `/tags`; a field a file's kind does not have is left out for it); in the UI "Set fields …" for
  the chosen files.
* **Editing an image into a new one:** "Edit" on the card of a JPEG, PNG, GIF or WebP opens the image editor. The image
  can be turned in quarters and mirrored (left to right, top to bottom: a scan that lies on its side). The part is drawn
  into the image with the mouse (dragged to move it, resized at its eight handles, moved with the arrow keys) or typed
  in pixels of the original; an aspect ratio holds it in shape (free, that of the original, those of
  `media.variants.ratios`, upright as well, or one of its own such as 1200:630), and choosing one places the largest
  part around the focal point; or a template gives shape and size at once (a shared link 1200 × 630, square and portrait
  posts 1080 × 1080 and 1080 × 1350, a story 1080 × 1920, wide 1920 × 1080; an image smaller than the template gives
  what it has, which the editor says). The size of the result is set with a slider or typed (at most that of the part:
  images are not enlarged), the format kept or changed (JPEG, PNG, WebP), the name suggested free. The result is saved
  as a new image beside the original, which stays as it is, with the metadata of the original (description, credit,
  rights, expiry, tags; the focal point only where it lies in the part, moved to its place there), and goes live with
  the next publish. Or it replaces the original ("Over the original", after asking): in its own format and under its own
  name, so that every page that shows it shows the new one; its metadata stay (the focal point moved into the part), and
  the releases keep the old one, which the history brings back. A GIF cannot be replaced, since Camus writes none. A new
  image remembers where it comes from (`source: ref:/media/…`, "Cut out of"): the details of the original list what was
  cut out of it, and when its credit, rights or expiry change, they offer to carry them over to those images. The source
  is a note, not a use: the link check does not count it, so the original can still be deleted; moving it rewrites the
  note. The part is meant as the image is displayed, after the EXIF rotation; the new file is upright and without EXIF.
  `GET /_camus/api/sites/{site}/image/{path…}` → `{"width", "height", "format", "lossy"}`; `POST` the same address with
  `{"rotate", "mirror", "crop": {"x", "y", "width", "height"}, "width", "height", "format", "target"}` (`rotate`: 0, 90,
  180 or 270 degrees clockwise, then `mirror`ed left to right; the part lies in the turned image; `"replace": true`
  instead of `target` writes over the image itself, `"replaced": true` in the answer) → 201 with the new image
  (`{"site", "path", "ref", "width", "height", "format", "bytes", "meta"}`); a target that is there already is refused
  with 409 (`"exists": true`), a part outside the image, a larger size or one out of its proportions with 422.
* **Accessibility required:** a site whose definition says `accessibility: required` (in the UI: "Errors in the content
  hold up publishing") rejects a release that changes one of its pages with an error of accessibility in its content, an
  image without a description among them (none of its own, none of the medium, no decoration); see *Accessibility* in
  [EDITORIAL.md](EDITORIAL.md).
* **Audit:** media links carry `release=<id>` like all internal links, so that images come from the same release.
* **Metadata and tags.** A page carries its metadata itself (`meta`); a file or a folder cannot, so its metadata lie
  beside it in a folder `_meta`, one YAML file each: those of `media/party/stage.jpg` in
  `media/party/_meta/stage.jpg.yaml`, those of the folder `media/party` itself in `media/party/_meta/_folder.yaml`. Such
  a file holds only the values (`tags: [summer party, stage]`). Which fields there are, the schema says like for pages:
  `files.meta` and `folders.meta` in `core.yaml` (the core defines `tags` for both, and for files more, see *Describing
  the media*) or in an extension's `types.yaml`, which adds optional fields the same way. A page has no entry there, and
  the root folder of a site has none (its settings describe it).
  * **One file each**, so that a file and its metadata go together: publishing a file publishes its metadata (also when
    only they changed, and its deletion takes them along), moving, renaming and copying a file takes them to its new
    name, a folder carries its own and those of everything in it, deleting a file deletes them, and restoring a file
    from a release brings them back. Two people tagging neighboring files never get into each other's way.
  * **Only with what they describe:** they change through the metadata of their file or folder (its details in the
    editor, the API below, the tool `set_file_meta`), where only a publisher changes who may see it (see *Who may see a
    page* in the [handbook](HANDBOOK.md)), and they go along when it is moved, copied or deleted. The endpoints that
    write, move, copy or delete files and folders refuse a path in a folder `_meta`, in any spelling (`400`): on their
    own, a setting of access would go away from a folder that stays, or onto another one.
  * **Checked** like a page: publishing checks the values against their fields (tags must be a list of short texts), and
    references in them count for the link check. Like everything in `_` paths they are never served, and the content
    view and the folder lists do not show them; the overview of changes names them after their file, with the chip
    "Metadaten".
  * **API** (role `editor`, paths site-relative as the media list gives them):
    `GET /_camus/api/sites/{site}/meta/{path…}` → `{"path", "folder", "meta", "version"}`; `PUT` the same address with
    `{"meta", "version"}` writes them as a whole (trimmed, tags without repeats that differ only in case; nothing left
    deletes the file; a different version answers 409 with what is there now). `GET /_camus/api/sites/{site}/tags` lists
    every tag of the site's pages, files and folders (`[{"tag", "pages", "files", "folders"}]`, spellings that differ
    only in case are one tag, written as it is used most); `POST` the same address with `{"paths", "add", "remove"}`
    changes the tags of up to 2,000 files and folders at once (everything is checked first; if one cannot be changed,
    none is).
* **Describing the media** (the first stage of a small DAM, see [DAM.md](DAM.md)). Besides the tags the core gives a
  file `alt` (an image description), `decorative` (only decoration), `caption`, `focus` (the focal point, `40% 30%` from
  the left and from the top: where the crops lie, see *Image variants*; the details of an image set it with a click into
  it, or with the arrow keys, and show the crops it gives; Camus suggests one, dashed in the image, to take over with a
  click: the middle of the faces of the people in it (found by pigo, a face finder in pure Go), else where the image
  draws the eye by its detail, color and skin tones, without any service; for a site that uses the AI service for it,
  the point its model sees (see [*AI assistance*](AI.md#ai-assistance)); `GET …/meta/{path…}` gives it as `suggested`
  (`by`: `camus` or `ai`, with the `subject` the model names), and the image editor starts from it while there is none),
  `whole` (show whole: `true` sets the image whole into the ratios a template asks for and into the picture of a shared
  link, on a blurred copy of itself, instead of cutting it, for posters, logos and pictures with text; an upright image
  without a focal point gets that in the ratios that lie across without it; see `fit=contain` under *Image variants*),
  `credit` ("Photo: Anna Berg"), `license` (the rights of use, for the editorial team only) and `expires` (usable until,
  a date). `alt`, `decorative`, `caption`, `focus` and `whole` are for images only: `kinds` limits a field of
  `files.meta` to kinds of file (`image`, `video`, `audio`, `document`).
  * **What the file says:** an upload reads the metadata embedded in the file (IPTC-IIM and XMP in a JPEG, XMP and the
    text chunks of a PNG, XMP in a WebP) and fills the empty fields with them: `alt` ← Alt Text (Accessibility),
    `caption` ← Description, `credit` ← Credit Line, else Creator, `license` ← Copyright Notice and Rights Usage Terms,
    `tags` ← Keywords (added to those there are). It never replaces what somebody entered; the answer of the upload
    names the fields it filled (`imported`). `GET …/meta/{path…}` gives what a file says as `embedded`, and
    `POST /_camus/api/sites/{site}/embedded` with `{"paths"}` takes it over for up to 2,000 files at once
    (`{"changed": {path: meta}}`).
  * **On the website:** `Picture` takes the description the page gives it (`alt`), else that of the medium; a medium
    marked as decoration gets `alt=""`, and so does a picture with the option `decorative` (cards and teasers, where it
    decorates the title beside it). For templates of their own `AltText target own`, `Caption target own`,
    `Credit target` and `MediaMeta target` do the same; `og:image:alt` and the feed fall back on the medium too. The
    shipped themes show the caption and the credit.
  * **Expiry:** from the day after `expires` (in the time zone of the site) a file leaves the site by itself, without a
    publish: templates get nothing for it (as for a missing file), and the live server answers it and every variant of
    it with `410 Gone`. A page that shows it is cached only until then, and the file itself is cacheable only until
    then. The editorial and the audit server still deliver it, and it does not block a publish.
  * **Where used, what lacks:** `GET /sites/{site}/media` gives every file with `used_by` (the pages that refer to it),
    `undescribed` (an image a page shows without a description of its own while the medium has none and is no
    decoration; a description of its own is `image_alt` beside `image`, `alt` in an image element, `<field>_alt` beside
    `<field>`; the settings and the navigation of a site do not count), `expires_at`, `expired` and `expiring` (within
    30 days). `GET /sites/{site}/media-notices` sums that up: `{"undescribed", "expired", "expiring", "files"}`.

### The library

What every site can use lies in the library (see [DAM.md](DAM.md), 4.2): an area of the virtual file system under
`/library`, a mount of its own (`./content/library` in the example configuration), published like the rest. It is built
like the root of a site, only without hosts and without a theme; `media/` holds its images, PDFs and videos (the default
target of uploads), and later stages put shared text blocks and data beside them. Without the mount there is no library.
* **References:** `lib:/media/logo.svg` in the fields and the running text of any site; inside the library `ref:/`
  points into the library. Image and link fields accept `lib:/…` as well as `ref:/…`.
* **Delivery:** every site serves the media files of the library under the reserved path `/lib/…`
  (`/lib/media/logo.svg`), like `/assets/` for theme files, with image variants, `Picture`, the description, caption and
  credit of their metadata, and their expiry (in the time zone of the site that shows them).
* **Across the sites:** the link check, the protection against deletion, "Where is it used?" and the notices know the
  references of every site; moving or renaming a file of the library updates the `lib:` references of every site. A move
  between a site and the library is refused (copying works). A site cannot be called `library`.
* **API:** the library goes through the endpoints of a site called `library`: `GET /_camus/api/sites/library/media`,
  `PUT …/media/{path…}`, `GET|PUT …/meta/{path…}`, `GET|POST …/tags`, `POST …/embedded`, `GET …/media-notices`,
  `GET …/folders`; `GET /_camus/api/library` describes it (404 without a mount). Its changes are a group of their own
  (`"scope": "library"`, published by its paths). The editorial UI shows its files as `/_camus/preview/library/{path…}`.

### Image variants

Raster images (`jpg`, `png`, `gif`, `webp`) can be shrunk, cropped and converted through the URL:
`/media/photo.jpg?w=640` · `…?w=640&fmt=avif` · `…?w=640&ar=16x9` · `…?w=1280&ar=4x5&fit=contain` · `…?w=640&v=<hash>`.
A release takes along the variants its pages show (see *In the release*); what it lacks is created on first request and
cached.
* **Whitelist instead of free dimensions:** `w` must be in `media.variants.widths` (default 320, 480, 640, 800, 1024,
  1280, 1600, 1920) or in `media.variants.thumbnail_widths` (default 160, for the UI's preview images), otherwise 400.
  The thumbnail widths may be requested but **never appear in a `srcset`** and are never chosen when a template asks for
  "about this wide": otherwise every page image would get a tiny candidate. `thumbnail_widths: []` switches them off.
  This way the server cannot be forced into computing and filling the cache with random widths. Never upscale: if the
  original is not wider and the format is the same, it is delivered unchanged (range, 304 as usual).
* **Format `fmt=auto|jpeg|png|webp|avif`** (default `auto`): JPEG stays JPEG (q82); **PNG/GIF sources arrive as WebP if
  the browser accepts it** (`Accept: image/webp`, response with `Vary: Accept`), otherwise as PNG. **A photo** (a lossy
  original: JPEG, lossy WebP) **becomes lossy WebP (`webp_quality`, default 78) or AVIF (`avif_quality`, default 55)**,
  much smaller than JPEG (a photo 800 px wide: JPEG 183 KB, WebP 110 KB, AVIF 78 KB); **a graphic** (PNG, GIF, lossless
  WebP: text, logos, screenshots) **stays lossless as WebP**, so that its edges stay sharp (demo: 155 → 77 KB). `auto`
  never makes a JPEG into anything else; `Picture` offers AVIF and WebP as `<source>`s, and the browser takes the best
  it knows. The encoders take their time (that photo: WebP 0.24 s, AVIF 0.76 s), which is why a release takes them
  along. `formats` lists the formats that may be asked for; without `avif` there is no AVIF.
* **Crops `ar=16x9`:** the largest part of the image in that aspect ratio (its whole width or its whole height), shrunk
  to `w`. The ratios are a whitelist too, `media.variants.ratios` (default 16:9, 16:10, 3:2, 4:3, 1:1; `[]` switches
  crops off), and the address writes them as the configuration does (`16x10`, not `8x5` or `16:10`), otherwise 400.
  **The crop lies around the focal point** of the image (`focus` in its metadata, without one the middle) the way CSS
  `object-position` does: the focal point keeps its place in the picture, one a third from the left stays a third from
  the left of the crop, and so it is always inside. The focal point is no parameter of the address (nobody can have
  arbitrary crops made); it goes into the key and the `ETag` of the crop and into its `v=` (`v=<hash>-40-30`), so that a
  moved focal point gives new addresses and no browser or CDN keeps the old crop.
* **Set in whole `fit=contain`** (with `ar`): the whole image in the ratio instead of a part of it, in the middle and
  as large as it fits, on a copy of itself that fills the rest, enlarged, blurred and a little darker: no empty bars,
  and nothing of a poster cut away. The focal point plays no part, and the address carries none. An image whose metadata
  say `whole: true` gets it in every ratio a template asks for and as the picture of a shared link; the details of the
  image show its crops that way while the box is ticked. **An upright image without a focal point gets it in every ratio
  that lies across** (a flyer in a 3:2 row of a program, 600 × 800 cut to 600 × 400, would lose half its height and with
  it its title and date): a focal point says where to cut it instead, as for the portrait of a person, and in an upright
  or a square ratio it is cut as any image, since a template asks for an upright one on a narrow screen to fill it. The
  details of the image show its crops so as long as it has no focal point. The feeds take it for pictures of a shape
  Instagram refuses (see [*Feeds and social networks*](SITES.md#feeds-and-social-networks)); their ratios 4:5 and 40:21
  are allowed besides `media.variants.ratios` unless crops are off.
* **Correct, not just small:** the EXIF rotation is applied (phone photos do not stand on their head; dimensions and
  `width`/`height` are those of the display), transparency is kept in PNG/WebP (JPEG lays it onto white), metadata such
  as GPS is dropped in variants. **The originals keep their EXIF data** and are delivered unchanged. Animated GIFs, SVG,
  PDF, video, images that are too large or damaged get no variant: the original is delivered (or, for non-raster images,
  the parameters are ignored).
* **Caching:** the key contains the content hash of the original plus width, format, ratio and focal point (or
  `fit=contain`), so it changes exactly with the image; release switches without an image change cost nothing. Levels:
  memory (LRU with a byte budget) and optionally a directory (`media.variants.dir`, e.g. `emptyDir` or a shared volume;
  a janitor keeps it under `max_dir_bytes`). Simultaneous requests for the same variant compute it only once. The `ETag`
  is derived from version + parameters: conditional requests (304) cost no computing time.
* **In the release:** publishing renders the pages of the sites with changes (every page of a list, the feeds too) and
  makes the variants their pictures name: every width of the `srcset`, every format of the `<picture>`, every ratio the
  templates ask for, and for an address without a format each one a browser may get. They lie in the release as ordinary
  blobs, in a tree of their own beside the content (`variants` beside `root`), per site at
  `/<site>/<path of the original>/<its version>/<variant>`, as in
  `/blog/sites/blog/media/team.jpg/3fa2c1d0e9b8a7f6/w640-16x9-40-30.avif`, also those of the HTML of the pages in every
  state (see *The HTML of the pages*). A site without changes keeps the variants of the release before; the others take
  over what it holds, so that only new pictures are converted. The live and the audit server deliver them from there:
  nothing is converted on a live server, and what a visitor got belongs to the release. With
  `media.variants.release_only: true` they serve the original for a variant a release lacks instead of converting it.
  The configuration of the variants (`media.variants`) must be the same on the editorial and the live servers: a release
  names the one it was made with (`variant_profile`), and a live server with another one logs a warning.
* **Publishing in the background:** a publish checks the working tree and takes its content at once (what stands in its
  way is said right away), then reads the words of the pages for the search (see [*Search*](SITES.md#search)), renders
  the HTML of the pages (see *The HTML of the pages*) and makes the variants; only then is the release written and live.
  A publish, a submission, an approval and a rebuild of the search wait for that `publish.wait` (default 5 s) and
  otherwise answer `202` with `"preparing": true`, while it goes on in the background: `GET /_camus/api/preparations`
  (and `…/preparations/{id}`) says what waits, runs and finished (`state` waiting, preparing, done, failed; `progress`
  with the phase, the words of the pages for the search, the HTML of the pages, pages, then images, and how far it
  came), and the UI shows it under **Changes**, **Approvals** and **Search**. Releases are prepared one after another,
  each built on the one before it, so that a second publish does not undo the first; one goes live only onto the release
  it was built on (otherwise it fails and is published again). A request can be approved once its release is prepared.
  An emergency goes live at once, with the variants of the live release. A preparation stays in the release store
  (`preparing/`) until it is done: the garbage collection keeps what it wrote, and the editorial server takes it up
  again after a restart. **Cost:** the first release converts every variant its pages show, after that only those of new
  pictures, and again everything after a change of `media.variants` or of the ratios a theme asks for. Where nothing
  changed, **Changes** offers **Publish anew …**: after an update of Camus, so that the release takes along what the new
  version makes of the same content. Measured with the demo content: 1,623 variants of 361 pictures, about 3 minutes on
  an Apple laptop with `concurrency: 2`; a slower server needs much longer (a higher `media.variants.concurrency` on the
  editorial server, the image `native` of the Dockerfile, or replicas that make variants for the leader shorten it, see
  [*Replicas that work for the leader*](OPERATIONS.md#replicas-that-work-for-the-leader)). `publish.variants: false`
  switches it off: releases then hold no variants, and the live servers convert each one when it is first asked for.
* **Protection against overload:** `max_pixels` (default 40 MP: a larger original is not converted, and no variant has
  more pixels; one that would, such as an image set into a ratio far from its own, comes smaller in the same ratio),
  `concurrency` (default 2 simultaneous conversions). The scaler is streaming (Catmull-Rom, image-identical to
  `golang.org/x/image` with a mean deviation of 0.15/255): memory depends on the result, not on the original. Measured
  with a 12 MP photo (3.9 MB): 640 px in ~0.5 s (then 0.4 ms from the cache), variants 5 KB (320 px) to 205 KB (1600
  px); a peak of 90 MB with 24 parallel requests.
* **In the template:** `{{ .Env.Picture ref (dict "alt" "…" "sizes" "…" "width" 1280 "ratio" "16:9" "class" "…") }}`
  produces `<picture>` with an AVIF and a WebP `source` (only where they help: AVIF for photos, WebP for all but WebP)
  and `<img src srcset sizes width height loading decoding>`. With `ratio` every one of them is a crop in that aspect
  ratio, `width`/`height` included; a ratio that is not allowed, or that the image has already, leaves it whole. With
  `ratio_narrow` narrow screens get another crop (art direction: square on a phone, wide on a desk), as `<source
  media="(max-width: 40rem)">` with their size before the others; the option `narrow` sets another media query. An image
  with a focal point gets it as `object-position`, so that a crop in CSS (`object-fit: cover`) keeps it in view as well.
  With `"placeholder" true` an image that lets nothing through has its placeholder as its background while it loads, its
  average color and a copy 12 px wide (see *A placeholder while it loads* in [DAM.md](DAM.md)); `Placeholder ref` gives
  it (`.Color`, `.Image`, a data address, `.Opaque`) to a template that writes its own markup. Building blocks:
  `ImageURL ref width [ratio]`, `SrcSet ref format [ratio]`, `ImageSize ref [ratio]`, `FocusPosition ref` (`40% 30%`).
  The shipped themes crop their cards and the pictures of groups (Aurora 16:9 and 4:3, Stage 16:10, 16:9, 4:3 and 1:1).
  If the file is missing or not a raster image, nothing is produced, or a plain `<img>`.

## Content elements and shipped themes

### Content elements

A page does not have to be one block of text: it can be built from **elements**, the building blocks an editor puts on a
page, rearranges and configures: a block of text, an image, a list of posts or events (with a folder and a number), or a
container that arranges other elements in columns. A page holds them as a list in `fields.elements`:

```yaml
fields:
  elements:
    - {type: text, body: "## Welcome\n\nA paragraph."}
    - {type: article-list, title: News, source: /posts, limit: 3, layout: cards}
    - type: columns
      layout: "2:1"                       # two columns, the first twice as wide
      columns:
        - elements: [{type: text, body: "Left column"}]
        - elements: [{type: event-list, source: /events, limit: 3, layout: list}]
```

| Element | Settings |
|---|---|
| `text` | `body` (the usual block syntax: paragraphs, `##`, `>`, lists, tables) |
| `image` | `image` (`ref:/media/…`), `alt`, `caption`, `ratio` (an aspect ratio of the server: the image cut to it around its focal point; empty: as it is), `ratio_narrow` (another one on narrow screens, say upright on a phone) |
| `media-text` | `image`, `alt` (empty: the description in the media), `body`, `side` (`left`, `right`), `share` (`third`, `half`: of the width), `ratio` (empty: as it is). A row that wraps: where there is no room for both, the image stands above the text |
| `gallery` | `title`, `images` (2–100 references to files), `ratio` (of the tiles; empty: square); a click shows them large, one after the other |
| `video` | `video` (a file of the site or a web address of one), `poster`, `caption`, `title` (for screen readers) |
| `audio` | `audio` (a file of the site or a web address of one, best an MP3 or an M4A), `title` (above the player, and for screen readers), `caption` (with the credit from the media), `transcript` (running text: what is said or sung, opened below the player with a click, a `<details>`). The browser loads only the beginning until it is played |
| `embed` | `url` (an address of YouTube or Vimeo as the browser shows it: a page, a short link, a short, a player; with its start time), `title`, `poster`, `caption`, `ratio` (empty: 16:9). Until a visitor clicks the button over the still image, nothing of the service is loaded and no cookie is set; then its player takes the place of the button, from `youtube-nocookie.com` or with Vimeo's `dnt=1`. A Content-Security-Policy in front of the server needs `frame-src https://www.youtube-nocookie.com https://player.vimeo.com` for it |
| `map` | `title` (on the button and for screen readers), `latitude`, `longitude`, `zoom` (5–19; empty: 16), `address` (beside the map), `ratio` (empty: 16:9). Like `embed`, a button until a visitor clicks it: only then the map of OpenStreetMap with a marker on the place takes its place (the template function `mapEmbed`); a link to the place on openstreetmap.org works without a script. A Content-Security-Policy in front of the server needs `frame-src https://www.openstreetmap.org` for it |
| `hero` | `image` (covering the stage around its focal point, loaded at once), `title` (`h2`), `text`, `label` and `link` of a button, `height` (`low`, `medium`, `tall`). The text stands white on a dark shade that grows towards the bottom of the image |
| `cards` | `title`, `cards` (a list of up to 12 entries with `title`, `text`, `image`, `link`: the whole card leads there), `ratio` (of the images; empty: 3:2). The headings of the cards are `h2`, `h3` below the title of the element |
| `quote` | `text`, `author`, `source` (a role, or where the words stand), `image` (a small round portrait beside the name): a `<blockquote>` in a `<figure>` |
| `note` | `tone` (`note`, `tip`, `important`, `warning`: a color of its own each, the same on every site), `title` (empty: the kind), `body` |
| `tabs` | `title`, `body` (running text: every heading begins a part and names it, as with `faq`), `look` (`tabs`: a tablist of ARIA, made by a script once per page, with the arrow keys; without the script every part stands below its heading; `accordion`: every part a `<details>`) |
| `faq` | `title`, `body`: running text whose headings are the questions and the blocks below each its answer (text before the first question stands above them). Each question is a `<details>`, opened by a click without a script; the questions with an answer go into the page as a schema.org `FAQPage` too (JSON-LD, the answers as plain text) |
| `person` | `name`, `role`, `image` (a round photo), `email` and `phone` (as links that write and dial: `Env.MailLink`, `Env.PhoneLink`), `text`, `link` (`Env.LinkOf`). The name is no heading: the persons of a page about the board stand below a heading of the page |
| `stats` | `title`, `figures` (a list of up to 8 entries with `value` and `label`): a description list, the figures large in the accent of the theme |
| `button` | `label`, `link` (a page or a file of the site, a web address, `mailto:`), `look` (`filled` with the accent of the theme, `outline`), `center` |
| `downloads` | `title`, `files` (references to files): each with its title from the media (else its caption, else its name), its kind and its size (`Env.File`) |
| `divider` | `look` (`line`, `dots`, `space`) |
| `article-list` | `title`, `source` (a folder of the site; the newest articles directly in it), `limit` (1–50), `layout` (`cards` or `list`) |
| `event-list` | like `article-list`, plus `phase` (`upcoming` or `past`) and `empty_text`; the list is valid exactly until the next event starts or ends, as everywhere else |
| `page-list` | `title`, `source` (a folder of the site; empty: the folder of the page), `page_type` (only pages of this type), `sort` (`date`: the newest first, `title`: from A to Z, `field` and `field-desc`: by the field `sort_field`), `limit` (1–50), `layout`, `until` (a field with a date: a page is listed up to that day or moment, then no longer; the list is valid until the next one goes) and `empty_text` (see `Env.PageList`) |
| `pattern` | `pattern` (a reference to a pattern, `ref:/_patterns/…`): its elements as the pattern has them now (see *Patterns* below). The dialog that adds an element offers the patterns instead of the element itself |
| `columns` | `layout` (`1:1`, `1:1:1`, `1:1:1:1`, `2:1`, `1:2`, `3:1`, `1:3`, `1:2:1`) and one list of elements per column |

* **Responsive without a media query.** A column gets a `flex-basis` proportional to its share, so when the container
  narrows, the columns that no longer fit wrap below the others, and on a phone they stand one above the other. The core
  templates carry this in inline styles (and the grids of the lists wrap with `auto-fill`), so it works in every theme,
  however little CSS it brings.
* **Limits.** At most 100 elements per list, two to four columns, and columns can be nested once (columns inside
  columns).
* **Display.** Every element but the fields of a form has, besides its own settings, those of its display, on a tab of
  their own in its form (`element_display` in `core.yaml`, which the registry adds to every element): `anchor` (small
  letters, digits and hyphens: the `id` of the element, which a link ending in `#anchor` leads to; a form has its own),
  `background` (`muted`, `accent` or `framed`: the attribute `data-el-background`, whose rules of the lowest weight the
  page gets once, so that a theme gives it a look of its own with rules of its own) and `shown_from` and `shown_until`
  (a date and a time: outside them the live site leaves the element out of the page and its JSON, renders the page again
  when that changes, and the search does not read its text). They come with `ElementAttrs`, which every element template
  puts on its outermost tag; while editing, an element with times shows them, faded while it is not shown.
* **Lists in elements.** The cards of `cards` and the figures of `stats` are lists of entries, as a field of the kind
  `list` of a page is (see “A list of entries” under [Types with a schema](#types-with-a-schema-adding-fields-later)):
  every entry with an `id` that the editor gives it (the server gives one to an entry that has none, also in the
  elements of columns), in the page with a toolbar of its own and a button that adds one, in the form as cards. The
  settings of an element in the page leave them out. Their texts are found by the search. A script that the elements of
  a kind need once per page (the tabs, the button that loads a map or a video) comes once however many of them a page
  shows (`Env.Once`).
* **Patterns.** A pattern holds content elements to be used again: a page of the type `pattern` (fields `synced` and
  `elements`) in the folder `_patterns` of the site, which, like every folder whose name begins with `_`, is never
  delivered as pages but goes into every release. The editor makes one with **Save as pattern** on an element, in the
  form or in the page, and changes it in the form like any page; the dialog that adds an element offers the patterns of
  the site under a heading of their own after the elements. A synced pattern (`synced: true`, the default) goes into a
  page as the element `pattern`, which shows its elements as the pattern has them (`Env.Pattern`): in the language of
  the page (the translation of the pattern where it has one), without the marks of the editor, since they are changed in
  the pattern; while editing, a line above them names the pattern and the toolbar opens it. Its texts are found by the
  search with the page, and when a changed pattern is published, every page that shows it is rendered anew. A pattern
  that is not synced goes into a page as a copy of its elements, which the page then changes alone; **Detach from the
  pattern** turns the element `pattern` into such a copy. A pattern among the elements of a pattern shows nothing, and
  publishing refuses a page whose pattern is not there (a broken link).
* **Draft and publish.** The structure is always checked (known types, a layout with the matching number of columns);
  the settings (required fields, number ranges, `source` a folder path, choices) are checked when **publishing**, so an
  element that is still empty can be saved as a draft. Violations are reported with their place
  (`elements[2] (posts): "Anzahl" must be at most 50`).
* **Moving a folder** updates the `source` of elements that point at it, like every other path value.
* **For authors of extensions and themes.** An extension describes its elements in `types.yaml` under `elements` (like
  `types`: `title`, `description`, `fields`; the field kinds are the usual ones plus `directory` and `ratio` (an aspect
  ratio, chosen from those of the server), and `min`/`max` for numbers) and renders each with a template
  `templates/element-<type>.gohtml`; a theme can bring its own template for any element. The core elements are defined
  in `internal/schema/core.yaml` and their templates are in the built-in theme, so every theme has them; an extension
  can add optional settings to an element, a new name adds one. A template receives `.Element` (its settings), `.Path`,
  `.Env`, `.Settings`, `.Config`. A page template renders the list with
  `{{.Env.Elements .Model.Fields.elements "fields.elements"}}` (the shipped `page.full` and `default.full` do). Helpers
  on `.Env`: `Elements list path` (renders a list; a column calls it again for its own), `Columns element` (the columns
  with `.Weight`, `.Basis` and their `.Elements`), `RenderAny page "card" "teaser"` (the first view the theme has),
  `Gallery images` (images that are no element, such as the more images of an event, shown as the theme shows the
  element `gallery`), and for direct editing `ElementAttrs path type`, `ElementList path` and `ListItem path index` (an
  entry of a list of references) (markers that appear only while editing, like `Env.Field`).
* **Categories.** The dialog that adds an element, in the form and in the page (`js/elementpicker.js`), shows the
  elements a list takes as tiles with their titles and descriptions, under **categories**. The core defines them in
  `core.yaml` under `element_categories` (`text`, `media`, `highlights`, `lists`, `forms`, `structure`, each with a
  `name` and a `label`, like the groups of a form), and every element names its own with `category`. An extension can
  bring categories of its own under `element_categories` in its `types.yaml`, which come after those of the core in the
  order of the extensions (a name that exists already is a problem), and put its elements into any category of the
  site; an element whose category none of the sources of the site defines is a problem of the site, as is a
  `category` on a type. Elements without a category stand under **More elements** after the categories, the patterns of
  the site under **Patterns** last. The search above them keeps the tiles that hold each of its words in their title,
  description, name or category, regardless of case and accents; the arrow keys go from tile to tile (up and down to
  the row above or below), Enter adds an element, Escape closes the dialog.
* **Editing in the form.** Under **Inhaltselemente** (for pages of type `page`, and for any page that already has
  elements): **+ Element** to add at the end and a discreet **+** in front of every element to insert in between (also
  before the first), both through the dialog of the categories, a card per element with its settings, a handle and
  arrows to move, a delete button, and for columns one list per column. The handle works as in the page: a card dragged
  by it goes before or after another one, into another column (an empty one too, or onto its head) or out of the
  columns, a line shows where it lands; clicked, it gives the card to the arrow keys (up and down, left and right into
  the column beside it), marked by a frame, until Escape lets it go. A change of layout never loses content (the
  elements of a removed column move into the last one). The folder field suggests the folders of the site that hold
  pages. An element type the theme does not know is kept as it is.
* **Editing in the page.** Every element shows a small toolbar when you point at it: a **handle** to drag it elsewhere,
  insert another element after it, **settings** (a form built from the definition; an image is chosen with the same
  media picker as the images in the page), move up/down, delete. Dragged by its handle, an element goes before or after
  the element it is dropped on (by its upper or lower half), at the end of a list, or into another column, an empty one
  too, and out of the columns onto the page; a line shows where it lands, and where it cannot go (into itself, columns
  nested too deep) there is none; near the edge of the window the page scrolls along, and Escape puts it back. A click
  on the handle (or Tab to it) gives the element to the arrow keys, marked by a solid frame: they move it up and down,
  left and right into the column beside it, and Escape lets it go. Dragging works with the pointer events, with a mouse
  and with a finger, not with the drag and drop of the browser. Every list (the page, each column) ends with **Element**
  (**Add element** while it is empty). A new element opens its settings at once. Text inside elements is edited in place
  like any other text. Every change goes into the editor's draft of the page (see
  [*Draft*](EDITORIAL.md#editing-directly-in-the-page) under "Editing directly in the page"), typed text first, so the
  reload loses nothing; each is a step that **Undo** (Ctrl+Z) takes back and **Redo** does again. Behind it is
  `POST /_camus/api/elements` (role `editor`), body `{"path", "version", "list", "op", "draft", …}` (without
  `"draft": true` the page itself changes) with `op` one of `insert` (`index`, `element`), `remove` (`index`), `move`
  (`index`, `to`: its position afterwards; with `to_list` into another list, both named as they are before the move) and
  `set` (`index`, `values`; `null` removes a setting), and for patterns `insert` with `elements` (a list, in place of
  `element`: the copy of a pattern) and `replace` (`index`, `elements`: they take the place of the element, as when a
  pattern is detached); `list` is the field path of the list (an area, `fields.elements`
  or `fields.sidebar`, or `fields.elements.2.columns.0.elements`). Only the text of the entries that change is replaced,
  everything else in the file stays byte for byte and the result is checked against the original; comments **inside**
  the elements are lost, and if the file is laid out in a way that cannot be handled with certainty, the data is written
  anew and the answer says `comments_preserved: false`. A stale `version` is a `409`.
* **API for the editor.** `GET /_camus/api/sites` returns, per site, the `elements` (definitions), their
  `element_categories` and the `column_layouts`;
  `GET /_camus/api/sites/{site}/folders` every folder of the site, empty ones too, with the number of `pages` and
  `media` directly in it (the folder field of the list elements offers the ones with pages).
* **Several areas, inherited ones.** Besides `fields.elements` a type can have more **areas**: every field of kind
  `elements` is one (a sidebar, say: `{name: sidebar, label: Sidebar, type: elements}`), edited like the page's own in
  the form and in the page, and an element can be dragged from one area into another. An area that names elements
  (`types: [form-input, form-choice]`) holds those alone; an element with `named_only: true` (the fields of a form page)
  only an area that names it, never `fields.elements` or the columns. With `inherit: true` the pages below **inherit**
  an area: a page shows what the nearest page above shows of it (the page of its folder, the one above, up to the home
  page of its language), less what it hides, then its own elements. So the home page can hold the sidebar of the whole
  site, and a section can add to it or hide some of it for everything below. A page says what it takes in its metadata:
  `inherit: {sidebar: {hide: [k3x9a1]}}` hides elements, `inherit: {sidebar: false}` takes nothing. Every element of
  such an area has an `id` (4 to 16 small letters and digits, which the editor gives it) by which the pages below name
  what they hide; publishing checks it, and the metadata. In the page an inherited element says where it comes from, and
  its toolbar hides it here (a hidden one stays there while editing, faded, to show it again) or leads to the form of
  its page; the end of the area has **Nichts erben** / **Wieder erben**. In the form the area lists, above the page's
  own elements, what the pages above pass on, each with a checkbox and a link to its page, and **Nichts erben**. A
  template shows an area with
  `{{$sidebar := .Env.Area "sidebar"}}{{if or $sidebar .Env.Editing}}<aside{{.Env.ElementList "fields.sidebar"}}>{{.Env.Elements $sidebar "fields.sidebar"}}</aside>{{end}}`;
  `{{if .Env.HasArea "sidebar"}}` asks whether the page's type has the area at all (`{{if .Env.HasField "related"}}` the
  same for any field). The built-in theme shows an area `sidebar` beside the text wherever a type has one (while editing
  an empty one below the text, so that nothing shifts); the extension `demo` gives one to articles and pages of the demo
  site (see *Shipped extensions*). API: `POST /_camus/api/elements` with `op` `hide` or `show` (`id`) and `inherit`
  (`"inherit": false` or `true`) on the area; `GET /_camus/api/areas/{path}?area=sidebar` gives the form what the pages
  above pass on (`inherit`, `entries` with `id`, `element`, `hidden` and `from`).

### Shipped themes

* `camus-default` (built in): plain, with a layout, four settings. Its header shows the main navigation from
  `_navigation.yaml` (with one level below), its colors follow the light or dark setting of the system, an area
  `sidebar` stands beside the text of a page whose type has one, and a field `related` (references to pages) as teasers
  at the end, editable in the page.
* `themes/paper`: a minimal example to copy from (a layout, a view for every page and its teaser, views for events and
  the overviews of events and articles, four settings).
* `extensions/aurora/themes/aurora`: a showcase for almost everything themes can do; it comes with the extension
  `aurora` (the demo's blog site uses it): layout with partials (`partials/`), a header with a navigation from the
  hidden model `_navigation.yaml` (an item with `children` opens them as a dropdown, as the archive below "Events"
  does), dark mode (system default or a switch, the choice stays in the browser), a view of the type `home` of its
  extension with a hero and the latest posts, card and list views (`card`, `teaser`; `layout: list` in the list model),
  articles with a cover, tags, reading time and "read on" cards (the field `related`, which its extension adds to the
  article and the page), a fallback for unknown types, an accessible navigation (`aria-current`, skip link, dropdowns
  with `aria-expanded` and Escape), `prefers-reduced-motion`, a print view, and event pages and lists with teaser
  images, a calendar link and structured data. Eleven settings cover all kinds: `site_title`, `tagline`, `footer_text`
  (text), `accent` (color), `font_pairing`, `color_scheme`, `columns` (select), `measure` (number), `hero_image` (image,
  a reference to a media file), `show_hero`, `show_dates`, `show_reading_time` (boolean). Fixed values (`default_limit`,
  `excerpt_length`) live under `config`. Structure of the demo: `index.yaml` (home), `posts/` (list + 137 articles on
  the development of Camus, each with an SVG cover), `building-blocks.yaml` (a page made only of content elements),
  `events/` (fifteen events with images), `about.yaml` (page), `media/`, `_navigation.yaml`, `_site.yaml`; in `de/` all
  of it once more in German.
* `extensions/culture/themes/stage` (Stage): for a cultural program; it comes with the extension `culture` (the site
  `kulturkreis` uses it). A home page with the next highlight from edge to edge, the program as lines with a date tile
  and the image of the event (in a narrow list, on a phone or in a column beside a sidebar, the date as a line above the
  title instead of the tile) and by month (the headings stay in view while scrolling), the archive as compact lines by
  year with a small image of each event, the working groups as chips above the overviews, every group and its events in
  its color, event pages with a trail, the image and the more images of the event as a slideshow (one at a time,
  changing every six seconds until a visitor stops it or steps through them; without the script side by side to swipe),
  a box of facts (when, doors, where with a route link to OpenStreetMap, admission, tickets, calendar) and "more from
  the group", a footer from the hidden model `_footer.yaml` (a navigation: items with `children` become columns, the
  others links at the bottom), a menu button on phones, and a print view. Light and dark: the setting `color_scheme`
  decides how the page starts (`auto` follows the system), a switch in the header (`scheme_toggle`) lets visitors
  choose, and the browser remembers the choice. In the light scheme the highlight stands beside its image on the group's
  soft color and the footer is light; in the dark one the image fills the highlight. System fonts: nothing is loaded
  from other servers. Settings: `site_title`, `tagline`, `logo` and `logo_dark` (a light version for the dark scheme),
  `favicon`, `accent`, `color_scheme`, `scheme_toggle`, `ticket_url` and `ticket_label` (the button in the header),
  `footer_text`, `social_url`, `social_label`. A list ticked "Without images" (a field of the extension) shows its
  events as lines of text, in the views `row-text` and `teaser-text`: a line cannot see the list it is in, so the list
  chooses its view.
* `extensions/newspaper/themes/broadsheet` (Broadsheet): for a newspaper; it comes with the extension `newspaper` (the
  site `rundschau` uses it). A masthead with the name in a large serif, today's date and the edition above it (the
  script writes the date in the language of the page, so the pages do not depend on the day), and below it the sections
  of `_navigation.yaml` as a bar that stays at the top while the page scrolls, with the name small in it once the
  masthead is out of view (on a phone the bar scrolls sideways; the children of an item are in the footer). The front
  page: the breaking news in the accent color, the lead story large, the next top stories and the latest news beside it
  in columns set off by rules, the dates of today as "Today, 08:15"; the sections as blocks below a thick rule. A
  section: its newest article as the lead story, the others as teasers with a small image, in two columns on a wide
  screen. An article: the section and the kicker above the headline, the lead, the byline with the date, the time and
  the reading time, the cover with its caption and credit, a drop cap, quotes as pull quotes, tags, more on the topic
  and more from the section. Views of an article: `full`, `lead`, `card`, `teaser`, `headline` and `opinion`. Light and
  dark in one set of colors, system fonts only, a print view. Settings: `site_title`, `tagline`, `edition`, `logo` (a
  wordmark instead of the name), `favicon`, `accent`, `color_scheme`, `body_font` (serif or sans for the text of
  articles), `show_reading_time`, `footer_text`.
* `extensions/docs/themes/manual` (Manual): for a documentation; it comes with the extension `docs` (the site `handbook`
  uses it). A bar at the top with the name, a label (`label`, "Docs" say), the search and the languages; beside every
  page the table of contents of the documentation from `_navigation.yaml` (an item with `children` is a part, its
  children its pages), with the current page and its part marked and in view; the page with a breadcrumb trail, its
  title and short description, its text and elements, the day it was last changed (`show_updated`), and Previous and
  Next in the order of the navigation. Its headings are its contents: on a wide screen beside it, with the heading being
  read marked, otherwise to open above the text. A part shows its pages as cards with their descriptions; the home page
  the search and every part with its first pages (`part_pages` in the configuration of the theme). Notes in four tones,
  code with a button to copy it, tables that scroll sideways on a phone, numbered steps. On a phone the table of
  contents opens from a button in the bar. Light and dark in one set of colors, system fonts only, a print view.
  Settings: `site_title`, `label`, `logo`, `favicon`, `accent`, `color_scheme`, `show_updated`, `footer_text`.
* `extensions/conference/themes/podium` (Podium): for a conference; it comes with the extension `conference` (the site
  `fachtag` uses it). A bar at the top that stays while the page scrolls, with the name and the dates, the navigation,
  the search and a button (to register); the home page opens with a band in the accent color with the dates, the venue,
  the title and the button. The program: the tracks as a legend in their colors, a tab for every day (the script shows
  today's or the first; without it the days stand one below the other), and for every day a grid with a column for every
  room and a row for every time at which a session begins or ends; what runs alone (a keynote, a break) takes all rooms,
  a workshop the rows of two talks, an exhibition of the whole day stands above the grid. Every session is set off in
  the color of its track, with its speakers, its format and level, marked while it runs and fainter once it is over; on
  a phone the grid becomes a list by time, each session with its room. A session: format, track and level above the
  title, when and where with the calendar beside the description, slides and recording, the speakers with their short
  biographies. A speaker: the photo large, the biography and the sessions; a track: a band in its color and its
  sessions. Light and dark in one set of colors, system fonts only, a print view. Settings: `site_title`, `dates`,
  `venue`, `logo`, `favicon`, `accent`, `color_scheme`, `cta_label` and `cta_url` (the button), `footer_text`.
* `extensions/civic/themes/agora` (Agora): for the services of a town or another public body; it comes with the
  extension `civic` (the site `lindenhain` uses it). Sober, of high contrast and usable with the keyboard alone: a link
  to skip to the content, a focus that cannot be missed (yellow behind links, a yellow ring around controls), targets of
  at least 44 pixels, the breadcrumb trail, landmarks and headings in their order, icons only beside words. A bar above
  the header leads to easy language, sign language and the phone number of the town. The home page opens with the search
  of the services, the popular services as tiles, the life events and the news. The register: a filter that keeps what
  matches every word typed (without regard to case and to the marks of letters, the count said once the typing pauses),
  the letters, and every service under its title and its other names. A service: what is required, the documents as a
  list to tick, the fees, the forms with their kind and size, at a glance beside it the duration, the deadlines, the
  offices and the contact persons. An office: address, contact and opening hours beside its text, its contact persons
  and services. The statement on accessibility shows its state of compliance as a box. On a phone the navigation opens
  from a button. Light and dark in one set of colors, forced colors of the system respected, system fonts only, a print
  view. Settings: `site_title`, `tagline`, `logo`, `favicon`, `accent`, `color_scheme`, `easy_read` and `sign_language`
  (the pages in easy and in sign language), `phone`, `footer_text`.
* `extensions/podcast/themes/studio` (Studio): for a podcast; it comes with the extension `podcast` (the site
  `hoerweite` uses it). The show, an episode and a voice open in a dark band like a studio, with the cover. The home
  page: the show with its hosts and where to listen (the feed to copy into a podcast app, which opens in the editorial
  UI; Apple Podcasts, Spotify, YouTube), the newest episode with its player, below it every episode as a row to play at
  once. A row plays in a bar at the bottom that stays while one reads on, with its own seek bar, 15 seconds back and 30
  forward. An episode: a player of its own (one plays at a time; it remembers where one stopped and the speed, from 0.75
  to twice as fast), the chapters to jump to with the current one marked, the show notes, the transcript to unfold, the
  guests and the hosts beside them, more episodes below. A voice: the photo, the role, the biography and the episodes.
  Where scripts do not run, the player of the browser stays. Light and dark in one set of colors, system fonts only, a
  print view. Settings: `site_title`, `tagline`, `logo`, `favicon`, `accent`, `color_scheme`, `footer_text`.

## Publishing and releases

### Publishing

The editorial UI works on the working tree. *Publish* freezes it as an immutable **release** (a directory tree as in
Git, see below). "Live" is only a pointer to a release; every switch is in the append-only log (`activations.jsonl`:
who, when, why). Rollback = activate an older release ID. `checkout` brings a release back into the working tree. Every
file of the store is flushed to the disk (`fsync`) before it takes its name, so a crash leaves it complete or absent. A
blob is checked against its hash when it is read (a damaged one is an error, not wrong content) and is written anew when
the same content is published again. The new `ACTIVE` is prepared before the log line is written and takes its name only
after it, so the log never names an activation that did not happen; a log line that a crash cut short is skipped when
the history is read.

### Release store

Every directory is a content-addressed *tree* object of its own (entries: name, file/directory, hash); the release
contains only the hash of the root tree plus metadata. Unchanged directories have the same hash in every release and are
shared:

```
<publish.dir>/
  blobs/ab/abcdef…     file contents       trees/ab/abcdef…   directories
  releases/<id>.json   id, author, time, root=<tree hash>, variants, search, html=<tree hashes>, files   (~300 bytes)
  preparing/<id>.json  the releases being prepared (see "Publishing in the background")
  activations.jsonl    log of live switches                       ACTIVE   current pointer
  approvals.jsonl      log of the requests for approval and what became of them
```

Measured with 20,000 files in 400 directories: a release with one changed file costs +4 trees (~43 KB) instead of a
complete manifest (~2 MB). Live pods load trees only on access and keep them in a cache that stays valid across release
switches (hash = identity). Very wide directories (tens of thousands of files directly in one folder) stay a single tree
and are rewritten with every change in them.

Publish works in a streaming fashion: large files go to the store as a stream, and it reads and writes 16 files at a
time. Measured with 470 MB in 2,965 files: the heap grew by 5 MB at most with the releases in a directory, by 21 MB in
S3, of which the memory of small objects keeps 10 MB (see `publish.cache_size`); one file at a time would save 2 to 4
MB. A link check that reads only models runs first, so a rejected publish writes nothing.

### What the servers check

Every file and directory is named by its hash, and a server takes one only with that hash: a small file it reads whole,
a large one (a video) it reads whole once for each state of its file (on a disk) or each version of its object (in a
bucket) before it streams it in ranges. A file changed in the store is an error, not content that is wrong. A program of
its own can seal the activations (`server.RegisterSealer`, see `publish.Sealer`): the editorial server then has every
activation sealed before it writes it, and the live servers, the announcements to the subscribers, the plugins and the
workspaces take a release that went live only with a seal that checks, and never an earlier activation than the one they
serve. Where they serve none yet, as after a start, the last activation of the history of the release store whose seal
checks stands in for it: an earlier one put back keeps its seal, but the history holds what went live after it, so that
a live server that starts serves what the others serve (a rollback is an activation of its own, at its time). One
refused goes once into the server log, is counted (`camus.release.checks` with `refused`), and they serve on what they
served; with nothing to serve, a live server stays not ready. The editorial server builds a new release only on what
they serve as well: where the active activation is earlier than the last of the history whose seal checks, on that one's
release; where a later one's seal does not check, it publishes nothing (`409`) until a release whose seal checks is live
again (**Make live** on one, which seals it anew); while none ever had one, on nothing. Otherwise it would seal, as a
release of its own, what was written past it: the content of the sites a publish leaves as they are live, and the HTML,
the variants and the search it carries over. A program can also have the live servers serve the releases from a store of
its own instead (`server.RegisterArchive`, with `Archive.Live`), as the audit server shows them.

### The HTML of the pages

A publish renders every page of a site that a visitor who has not signed in may see, in its full view and with every
page of its lists, as the live server would send it, and keeps the bytes in the release, in a tree of its own (`html`
beside `root`): per site and page the versions of each page of its lists at
`/<site>/<path of the page>/<page of the list>/<from>~<until>`, in UTC, as in
`/blog/sites/blog/events/index.yaml/1/20261106T101500Z~20261124T190000Z` (without until: for good). A page that changes
with the time (the events it lists begin and end, the rights of its images run out) is rendered once for each state it
takes until the end of a horizon, a year by default; `html_until` in the release says how far its versions reach. A
version begins at the whole second before its state: better a second too early than too late, as the cache does. The
live servers send visitors who have not signed in those bytes, with the headers `X-Camus-HTML` (the version) and
`X-Camus-HTML-SHA256` (the hash of the body, its blob in the release), and the tags of what the renders read (see
[*Cache tags*](PLUGINS.md#cache-tags)); the audit server shows the version that held at `?at=` (see *Audit links*). What
a visitor got is part of the release, its hash under the release like that of every file.

A page is kept only where its HTML follows from the release and the time alone: rendered by the templates of the theme
(not a redirect, a search, the view of a plugin), the same for every visitor (not a page with a form of the visitors,
nor one of type `account`, `subscribe` or `form`), not with the time of day (`Env.Now`, which changes a page every
minute), not with what a plugin answers (`Env.Plugin`, see [*Functions and routes on the live
servers*](PLUGINS.md#functions-and-routes-on-the-live-servers)), and with at most 10,000 states until the end of the
horizon; a publish logs the pages it keeps none of. The live servers render the others for each request, as before, and
every page for whoever signed in; the editorial server renders every page.

A site whose pages, theme and library did not change keeps the HTML of the release before where it was rendered alike
(`html_profile`: the version of Camus and the settings the HTML depends on, `media.variants`, `visitors` and
`blocker.deny`): only its pages whose versions end are rendered again, from where the release before ended to the new
end. The editorial server renews the HTML of the live release once less than a quarter of the horizon is left (it
looks every hour): a release of the same content, by `camus`, which goes live without an approval, since what goes live
is live already. A live server warns where the HTML of its release was rendered with other settings than its own, and
30 days before it ends; after its end it renders the pages. **Cost:** a page is rendered once for each state it takes;
measured with the demo content, about 0.9 s for the site kulturkreis with its program, 0.1 s for each of the others.
`publish.html.enabled: false` switches it off: releases then hold no HTML, and the live servers render every page.

```yaml
# camus.yaml (editorial)
publish:
  html:
    enabled: true        # default
    horizon_days: 365    # how far the versions reach; default a year, at most 3650
```

### Partial publish

`POST /publish` accepts `sites` (names) and/or `paths` (directories or files in the virtual file system). The new
release is the *active release in which the chosen paths are replaced by the state of the editorial UI*; everything else
(also unpublished drafts next to it) stays as it is live. If a path is missing in the editorial UI, it is removed from
the release. Internally only the trees along the paths are written anew. The result is checked as a whole: whoever
deletes a page that another page still refers to gets 422 with a report. Further rules:
* The path `/` or no selection = full publish; overlapping paths are merged; paths with `.` segments are invalid (400).
* A partial publish needs an active release as its base; a full publish is necessary first (otherwise 409), so that a
  nearly empty site does not go live by accident.
* Nothing to publish (the selection is identical to the live state) = 409; a path neither in the editorial UI nor
  live = 404.
* The release remembers the selection (`paths`) and the activation log contains it in the reason.
* On rejection the objects already written stay until the next GC (not with a full publish).

### Four-eyes approval

With `approval.required: true` a release goes live only once somebody approved it who neither submitted it nor wrote any
of its changes. Without it a publisher publishes directly, and an editor without the role `publisher` submits for
approval all the same. What is approved is a release, not the working tree: submitting makes the release (as a publish
with `"activate": false` would), approving makes it live. So whoever approves sees exactly what goes live, and nobody
can change it in between.
* **Who wrote what:** every write of the editorial server to the working tree (saving, uploading, moving, restoring, a
  checkout …) is recorded in the **journal** before it is made: the path, the user and the SHA-256 of the content before
  and after. A change that cannot be recorded is not made. The journal is a storage of its own (`journal`, configured
  like the drafts, default `./data/journal`). When changes are submitted, Camus follows the chain of hashes of every
  changed file back from its state in the release to its state live; everybody on the way is an author, and a change
  that was taken back does not count. A change that merges work made elsewhere (a change of a workspace merged into the
  working tree) names those who did it as well (`with`), so they count as authors too. A file changed outside of Camus
  (Git, the disk, an operator) breaks the chain: the request names it as "changed outside of Camus", and
  `approval.external_changes: deny` refuses such a submission (`422`). Such a change stays without an author until it is
  live; to submit the file all the same, take it back to the live state (**Undo**) and make the change again in Camus,
  or publish it in an emergency.
* **Records that cannot be changed past Camus:** the journal and the log of the approvals (`approvals.jsonl` in the
  release store) are plain files. Where the audit vouches for what it heard (see [*Audit
  events*](OPERATIONS.md#audit-events)), an entry written into the journal past Camus counts for nothing (it breaks the
  chain like a change from outside), and the approval decides nothing on a log of the approvals that is not what the
  audit heard: every call that reads it is refused (`500`, code `approvals_changed`) until it is put back. Camus itself
  vouches for neither.
* **One request per change:** a change waits in one request at a time. Submitting paths that a waiting request holds is
  refused (`409`); with `"replace": true` the new request replaces it instead (the old one is recorded as `replaced`)
  and takes its paths along, in the state of the working tree now, so that nothing that waited is dropped. Only one's
  own request can be replaced (an administrator's: any). A request that is stale holds nothing any more. The overview of
  changes marks what waits: per file `pending` (the request) and `pending_changed` (changed since it was submitted), per
  group and part `pending` and `waiting` (how many changes wait as they were submitted).
* **Changing it afterwards:** a request holds the state that was submitted. Changing or taking back (**Undo**) one of
  its files in the working tree does not change it: approved, it goes live as it was submitted. So the dialog of
  **Undo** and of restoring names a waiting request that changes the file and offers to withdraw one's own along with it
  (it never does so by itself: the request may hold more that should go live); the dry run of
  `POST /releases/{id}/restore` lists such requests as `pending`. Under **Approvals** a request names the files that
  were changed again or taken back since it was submitted (`diverged`, `diverged_count`).
* **The rule:** nobody approves a request they submitted or whose changes they wrote (`403`); approving needs the role
  `publisher`, or, for a request from a workspace with reviewers, being one of them, and for one from a workspace with
  managers but no reviewers, where no approval is required everywhere, being one of its managers (see *Workspaces*).
  Rejecting needs the same and a reason; whoever submitted a request (or an administrator) withdraws it.
* **Several approvals:** a program of its own can give rules for which approvals a request needs, by the files it
  changes (`server.RegisterApprovalRules`, see `admin.ApprovalRules`): so many approvals by people with a role or a
  group (an administrator only where they have it as well), or by whoever may decide about it without rules (`default`).
  Every approval follows the rule above, everybody approves once, and each approval counts for one of them: who has two
  roles counts for the one still missing. Approving or rejecting needs one of them. The approvals before the last are
  recorded as `agreed`, with what each counts for (`as`); the last decides the request as one approval alone does (it
  goes live, at its time, or confirms an emergency), and the time of the request is chosen with it. Whoever may give one
  of them hears of the request by e-mail. In the API a waiting request has `required` (each requirement with `name`,
  `count`, `roles`, `by`, who gave it so far, and `yours`) and `last` (the approval of the caller is the last it needs);
  the refusals are `rules` (none is theirs to give), `agreed` (they approved it already) and `approved_for` (what they
  approve for has its approvals); approving answers `{"agreed": true, "waiting": [...]}` while some are missing. The
  list says `"rules": true` where rules are set.
* **Deadlines:** the rules can give each approval deadlines (`admin.Requirement`: `Remind`, `Deadline`, `Escalate`),
  which count from when the request began: it was submitted, or made live in an emergency. While it waits for the
  approval, whoever may give it hears again by e-mail once its reminder is due; once its deadline has passed, it is
  overdue: they hear so, and so does whoever has one of the roles or groups it escalates to, with who may give it. Each
  is told once and recorded (`reminded`, `overdue`, see *Records*); what came due while the editorial server was down is
  told when it is back. It takes the e-mails of the editorial server: without, nobody is told and nothing recorded. The
  UI shows when each approval is due, and an overdue one; in the API each requirement has `due` and `overdue`, and the
  request `reminded` and `overdue` (the requirements told so far).
* **E-mails:** who may decide about a request hears of it by e-mail, and whoever submitted it hears what became of it
  (see [*E-mails to the editors*](SETUP.md#e-mails-to-the-editors)).
* **Review:** whoever decides looks at a request on a page of its own (`#/approvals/{id}` in the UI, the link of the
  e-mails): its changes one by one, each as it was submitted against the state it was built on; a page field by field,
  in its YAML or side by side as visitors see it, a picture before and after, any other file line by line; and the
  website as the request makes it live. API: `GET /_camus/api/approvals/{id}` (one request, as the list has it) and
  `GET /_camus/api/releases/{id}/files/{path}` (a file as a release holds it).
* **Without the role `editor`:** whoever decides about requests needs no role editor (`admin.API.Decides`): whoever
  publishes something (the role `publisher`, or a manager of a site with people of its own), and whoever has a role or
  group that rules for several approvals name (`admin.ApprovalRules.Roles`), compliance, say. They read the requests,
  what a request changes (`GET /releases/{id}/changes`, `…/models/…`, `…/files/…`, `/preparations`) and its pages as its
  release holds them (`/_camus/preview-release/…`), and they approve, reject, confirm and change the time; they read
  nothing of the working tree and change nothing else. `GET /_camus/api/me` says so with `decides`; the UI then shows
  them **Approvals** and the review alone, and the e-mails of the requests reach them as well.
* **Something else went live in the meantime:** a request is a partial publish of its paths (the groups under
  **Changes**). If another release went live since it was submitted, its paths are laid onto that one when it is
  approved: their content is exactly what was approved, only what lies beside them is the newer state, and the result is
  checked as a whole, like a partial publish. If the other release changed one of its paths, or the request covers
  everything, it is **stale** and has to be submitted again. If what went live is exactly its content (a direct publish
  of the same changes, an emergency, its release made live by hand), it is **published directly** (`published`), naming
  the release that went live.
* **Emergency:** the roles in `approval.emergency_roles` (default `[admin]`, with the role `publisher`) can make a
  release live at once, with a reason: `POST /publish` with `{"emergency": "<reason>"}`. The activation and the approval
  log say so, and it waits under **Approvals** until somebody else confirms it afterwards (the same rule: not who
  published it, not an author of its changes).
* **Rollback:** where an approval is required, `POST /releases/{id}/activate` makes only a release live that was live
  before (it was approved then, or published while none was required). Any other release goes live only through an
  approval (`403` with the code `approval_required`), and so does a direct publish.
* **Records:** `approvals.jsonl` in the release store, append-only like the activation log: one line per event
  (`submitted`, `approved`, `rejected`, `withdrawn`, `replaced`, `published`, `emergency`, `confirmed`, `agreed`, and
  for requests with a time `scheduled`, `rescheduled`, `live`, `missed`; for deadlines `reminded` and `overdue`, by
  `camus`, with the requirements in `as` and who was told in `to`) with who, when, the note, the time (`live_at`), for a
  submission or an emergency the authors and, where it needs several approvals, what an approval counts for (`as`). An
  activation that an approval caused names the request (`approval`) and who approved it (`by`; where it needed several
  approvals, everybody who gave one, in `approvers`); one in an emergency carries `"emergency": true`. The garbage
  collection keeps the releases of requests that wait.
* **API:** `GET /_camus/api/approvals` (the requests that wait, with what the caller may do with each, `may_approve`,
  `refusal` and `may_reject`, and the workspace they come from, `workspace_title` and `reviewed`; then the decided ones,
  `?limit=`, default 50; `reviewed`: some workspace has reviewers), `POST /_camus/api/approvals` (submit:
  `{"sites", "paths", "message", "live_at", "replace", "replace_held", "dry_run"}`, role `editor`; the dry run names the
  requests it would replace, `replaces`, each with `may_replace`, `state`, `live_at` and `holds`),
  `POST /_camus/api/approvals/{id}/approve|reject|withdraw|confirm` (`{"note"}`; approving also `{"live_at"}` or
  `{"now": true}`) and `POST /_camus/api/approvals/{id}/reschedule` (see *Scheduled publishing*). Submitting and
  approving answer `202` while the release is being prepared (see *Publishing in the background*); until it is, a
  request has `"preparing": true` and cannot be approved.

### Scheduled publishing

Changes can go live at a time: as a request with one (`live_at`, RFC 3339 with its offset, such as
`2026-11-02T09:00:00+01:00`; the UI takes it in the time zone of the browser). Where no approval is required, a
publisher schedules them: `POST /publish` with `"live_at"` takes their content as a release, as submitting does, and the
request waits under **Approvals** as `scheduled` until its time, when it goes live by itself. Where an approval is
required, they are submitted with the time (`POST /approvals` with `"live_at"`): approved before it, the request waits
as `scheduled`; approved after it, it goes live at once. Approving can set another time as well (`"live_at"`), or make
it live now (`"now": true`).
* **Until its time** a request holds what it changes: the files it changes against the release it was built on (one that
  changes more than 1000 holds the paths that were chosen), not the folders or sites that were chosen, so what goes live
  beside them in the meantime does not make it stale. Nothing else takes them live before: a publish, a submission and
  an emergency leave them out and keep the live state there. Their dry run names those requests (`diff.held`: who, the
  note, the time and how many of the chosen changes each one leaves out); a selection that lies in them entirely is
  refused (`409` with the code `held`). To take them along all the same, a submission or a schedule replaces the request
  (`"replace_held": true`; one's own, an administrator's any). The overview of changes marks them per file (`pending`,
  `live_at`, `scheduled`: it needs no approval any more) and counts them per group and part (`scheduled`).
* **At its time** the editorial server makes it live, the way an approval does: if another release went live in the
  meantime, its files are laid onto that one, and the result is checked as a whole. If that release changed one of its
  files (the request is stale: **Approvals** says so ahead of time, and the log warns as soon as it happens), or the
  result does not pass the checks, it misses its time (`missed`, with the reason) and has to be scheduled again. A time
  that passed while the editorial server was down is caught up on when it starts, and logged with how late it was. The
  activation says so: `scheduled` is the time it was to go live at, `at` the one it did, and its reason names the time.
* **Prepared ahead:** where no program seals the activations (see [*What the servers check*](#what-the-servers-check)),
  the editorial server does that from a day before its time on, not at it: it lays the request onto what is live, checks
  it and prepares its release (HTML, search, image variants), and keeps it in the release store beside the active one
  (`UPCOMING`), the requests of the day one onto the other in the order of their times. The live servers make it live at
  its time themselves: the first request after it waits for their look, 3 seconds at most, whether the editorial server
  runs then or not, which a platform that stops it while nobody uses it needs (see [*Scaled to
  zero*](OPERATIONS.md#scaled-to-zero)). The editorial server records it afterwards, at its next round, with its time as
  `at`; what follows an activation (the notices to the live servers, the events of the plugins, the announcements to the
  subscribers) happens then. The checks of the plugins see it as it is prepared, not at its time. Whatever goes live
  before it (a publish, a rollback, an emergency) takes it off, and so does moving or withdrawing the request; the next
  round prepares it anew. One that cannot go live onto what is live is not prepared, and goes the way above at its time.
* **Changing it:** `POST /_camus/api/approvals/{id}/reschedule` with `{"live_at"}` moves a waiting request to another
  time, `{"now": true}` makes a scheduled one live at once (and takes the time off a pending one, which then goes live
  as soon as it is approved). The time of an approved request belongs to its approval: somebody who may approve it
  changes it; that of any other one whoever submitted or scheduled it, or an administrator (`may_reschedule`, otherwise
  `403`). Withdrawing a scheduled request keeps it from going live; its changes stay in the working tree.
* **Watching it:** `camus.publish.scheduled` counts the requests whose time came (`live`, `missed`),
  `camus.publish.scheduled.delay` how late they went live; the alert `CamusScheduledPublishMissed` fires when one missed
  its time.

### Offline at a time

A page leaves the live site at a time by itself, without a publish. Its metadata name the time (`meta.offline_at`,
"Offline from" in the editor: a date with or without a time, read in the time zone of the site where it has no offset; a
date alone is the start of its day). A folder can have one as well (`offline_at` in its metadata, `_meta/_folder.yaml`;
"Offline from …" in the folder in **Content**): it takes every page and file in it and in the folders below off the net,
as if each had that time, and a page or a folder below with an earlier time goes earlier, as does a file usable until an
earlier day (`expires`). Like every change the time counts once it is published, so an approval sees it, and what was
live when still follows from the release and the time alone.
* **From then on** the live server answers the address of the page with `410 Gone` in every view (`.json`, `.rss` …); a
  browser gets the not-found page of the site with that status. The lists (`Children`, `Articles`, `Events`, the
  overviews with their feeds and calendars), the sitemap and the search leave the page out, a link to it keeps only its
  text (`Env.URL` gives none, as for a page that is not there), an embedded view of it is empty (`Env.Render`), and
  `Env.Parent` passes it over. A translation shares the time with its original and goes with it, and with the folders
  its original lies in.
* **The files** of such a folder (images, PDFs, documents …) answer `410 Gone` from then on as well, a browser with the
  not-found page, and so do the variants of an image; the search leaves them out. A page elsewhere that shows an image
  of the folder shows none from then on, and a link to a file of it keeps only its text (`Env.MediaURL` and `Env.File`
  give nothing, as for a file whose rights expired); until then such a page, too, is kept no longer than that time. A
  file has no time of its own to go off the net; it has `expires` (see *Describing the media*).
* **Until then** nothing keeps the page, or a page that names it, beyond that time: neither the cache of the live
  servers nor `Cache-Control` (`max-age` ends at the time; for a file of the folder too, at a versioned address `?v=` as
  well, which is otherwise cached as immutable), and the HTML a release keeps has a state of its own from then on. So a
  CDN in front of the live servers needs no purge at that time, as long as it keeps to the `Cache-Control` of the
  origin: with CloudFront a cache policy whose minimum TTL is 0 (or a few seconds, the time a page may stay longer),
  with Cloudflare a cache rule whose Edge TTL uses the `Cache-Control` header. A CDN that caches pages longer than the
  origin says, and relies on being emptied at every release, keeps them until its own time ends.
* **Editors** still see the page, in every list of the editorial server; the content view marks it ("offline", or
  "offline from …"; `offline_at`, `offline` and the folder whose time it is, `offline_from`, in
  `GET /_camus/api/sites/{site}/pages`), marks a folder with a time of its own (`offline` in
  `GET /_camus/api/sites/{site}/access`) and says above the list of a folder from when its pages and files go, marking
  each of its files (`offline_at` and `offline_from` in `GET /_camus/api/sites/{site}/access?path=…&folder=true`).
  Moving or removing the time and publishing brings it back. The audit server shows a page or a file as visitors got it
  at the time it is asked for (`?at=`).
* **The whole site** has a time as well: `meta.offline_at` of its settings (`_site.yaml`), which a publisher sets with
  "Offline from …" in the root of the site in **Content** (`GET|PUT /_camus/api/sites/{site}/offline`,
  `{"offline_at": "2027-01-10T18:00" | null}`, as written, `""` for none; the time is checked, `422` for one that cannot
  be read). From then every page and file of the site goes as if the folder `/` had that time (`offline_from` is `/`),
  every address answers `410 Gone` with the not-found page, and the sitemap and the search name nothing; a folder or a
  page with an earlier time goes earlier. The files of the theme and the library stay, so the not-found page keeps its
  look. That is not `disabled` of the site definition, which an administrator switches, at once and without a publish,
  and which answers every host of the site with a plain `404`.
* **Links to it** are hints (`offline`, see [*Hints*](EDITORIAL.md#the-editorial-ui)): a page, the metadata of a file or
  folder, or the navigation and settings of the site that refer to a page or file with a time are named, with that time,
  as long as they themselves stay longer; once the time has come the hint stays until the reference is gone. So the
  editors learn before it happens that a link will keep only its text and an image of a folder that goes will be missing
  from a page that stays.
* **Plugins** that follow the pages of its type hear at that time that it is withdrawn (`camus.page.withdrawn`, see
  [*Plugins*](HANDBOOK.md#plugins)), so that a job board, say, takes the job offer down.
* **What it does not do:** no release goes live at that time, so `camus.release.live` does not come and a CDN plugin
  empties nothing (the caching headers end there instead, see above); the time of a page does not take the files it
  shows, no plugin hears of a file that goes; the types without the shared metadata (events, redirects, the search,
  subscribe and account pages) have no field for it in the editor.

### The calendar

What goes live and what goes offline at a time, side by side by month (**Changes** → **Calendar**, `calendar.js`; the
card **Coming up** of the dashboard names the next ones). `GET /_camus/api/calendar?month=2027-01[&site=]` lists the
entries of a month, `?ahead=N` (at most 50) the next ones from now, earliest first, for an editor and whoever decides
about requests (`internal/admin/calendar_api.go`):

* **live:** the requests with a time (`live_at`) that are scheduled, wait for their approval or missed it, and those
  that went live at a time in that month; each with its state, who submitted it, its note, up to ten of its paths and
  whether it is stale. Only the requests the caller sees under **Approvals**.
* **offline:** the times that pages, folders and sites set themselves (`access.Index.Times`: of a page and a folder page
  of the same name the one served), from the live release (`published: true`) and from the working tree where it
  differs (`published: false`, a time that counts once it is published); each with its address, its file and the title
  of the page, of the index page of the folder or of the site. Nothing of the library, nor of a part the caller does not
  see.

Each entry has its time (`at`), its day and hour in the time zone of its site (`day`, `time`, `zone`) and whether it is
past. The calendar reads what the scheduling and the index of access know already; it keeps nothing of its own. The
events of the sites are not in it yet (see [ROADMAP](ROADMAP.md)).

### Workspaces

A workspace is a part of a site that a group of editors changes apart from the working tree, as in a branch of Git: its
changes stay in it, unseen by everybody else, until they are published from it. A publisher defines one
under **Workspaces** (`POST /_camus/api/workspaces`): a title (its `name` is made of it unless one is given: small
letters, digits and `-`, with `-2`, `-3` … while another workspace has it), a site, its `paths` (folders and pages from
the root of the site, `/` for all of it), its members (`users`, `groups`, `roles`: whoever is named, is in one of the
groups or has one of the roles; see [*Groups*](SETUP.md#groups)), its `managers` and its `reviewers` (each
`{"users", "groups", "roles"}`, named in the same way) and whether it is `exclusive`.
* **On the live state:** a workspace keeps only what it added, changed or deleted, each file with the hash of the state
  it started from; everything else is read from the release that is live, so it follows every publish by itself. It lies
  in a storage of its own (`workspaces`, configured like the drafts, default `./data/workspaces`): per workspace its
  definition (`<name>/workspace.yaml`), the list of its changes and their contents by hash.
* **Working in one:** a member with the role `editor`, one of its managers or reviewers, or a publisher, chooses it in
  the top bar or under **Workspaces** (`PUT /_camus/api/workspace` with `{"name"}`, `""` for the working tree); the
  choice is kept in the user settings. From then on every request of theirs reads and writes the workspace: the content
  and the media, the preview and direct editing, the overview of changes, publishing and submitting for approval.
  Outside its paths everything can be read and nothing changed (`403` with the code `outside_workspace`), and a move
  that would rewrite a page or leave a redirect outside them is refused. Drafts and the journal (who wrote what) are
  kept per workspace.
* **Managers:** the managers of a workspace run it for the publishers. They change who works in it, its title and its
  description (`PUT /_camus/api/workspaces/{name}`; what it covers, who manages or reviews it and whether it is
  exclusive stays as it is; `403`, code `not_manager`, for anybody else without the role `publisher`;
  `GET /_camus/api/groups` gives them the names of the groups). Only they, or a publisher, take its changes into the
  working tree (`403`, code `not_manager`). Where it has no reviewers, they publish from it, also without the role
  `publisher` (`POST /_camus/api/publish` inside it; `approval.publish` of `GET /_camus/api/me` says so), and decide
  about what its members submit, unless `approval.required` is on: then the publishers decide, as anywhere. A member
  discards only the changes they alone wrote (`403`, code `others_changes`; `may_discard` of each change says so);
  whatever others wrote too, a manager or a publisher discards. A manager needs the role `editor` and may enter the
  workspace. Where it has reviewers as well, these decide what goes live; a manager then takes changes into the working
  tree only where it requires an approval itself (`approval.required`), so that one comes before they go live.
* **Reviewers:** a workspace with reviewers publishes only through their approval. What it changes goes live only
  through a request (see *Four-eyes approval*), even where `approval.required` is off: publishing from it directly, or
  at a time, is refused (`403`, code `approval_required`; `GET /_camus/api/me` says so with `approval.required` and
  `approval.reviewed`), and so is making a release of it live by hand that never was. Its requests are approved,
  rejected or confirmed by one of its reviewers, not by the publishers (`403`, code `not_reviewer`; `refusal`
  `reviewer`), under the same rule: not who submitted it, not who wrote any of it. A reviewer needs the role `editor`,
  not `publisher`, and may enter the workspace to look at it. Its changes go into the working tree only through a
  reviewer too, and only those the reviewer did not write (`403`, code `own_changes`): there, nobody would look at them
  before they go live. Without reviewers, or once the workspace is gone, the publishers decide as anywhere.
* **Exclusive:** while an exclusive workspace exists, its paths cannot be changed in the working tree (`409`, code
  `workspace_locked`), so that nothing is changed in two places at once.
* **Publishing:** under **Changes**, inside the workspace, as anywhere: a partial publish of its changes onto the live
  state, or a request for approval whose authors come from the journal of the workspace. The release names the workspace
  (`workspace`); once a change is live, the workspace drops it. The working tree follows: wherever it held exactly what
  was live before, it takes the new state; where it had changes of its own, they stay, and the overview of changes shows
  them against the new live state.
* **Conflicts:** a change whose file went live in another state since the workspace changed it is a conflict, and it is
  not published while it is one (`409`, code `workspace_conflicts`): kept (`POST /_camus/api/workspaces/{name}/resolve`
  with `{"path", "keep": true}`; publishing then overwrites what went live), given up (`"keep": false`), or merged field
  by field. `GET /_camus/api/workspaces/{name}/merge?path=` proposes the merge: what only the live version changed is
  taken from it (`taken`), a text both changed in different lines is put together line by line (`combined`), and each
  field both changed otherwise is one of the `conflicts`, with what was live before and the two versions now; a text of
  more than one line comes in its `passages`, the lines that merge as `text` and those both changed in different ways
  with their `key` and the lines of each side. `POST …/merge` with `{"path", "state" of the proposal, "choices":
  {"<path>": "ours" | "theirs", "<key>": "ours"
  | "theirs" | "both"}}` (`both`: the workspace's lines, then the live ones) writes the result into the workspace, in the formatting of its
  version where it can (`409`, code `merge_stale`, if the conflict changed in the meantime; `422`, code `merge_choices`,
  while a field or a passage has no choice). Mappings merge key by key, content elements with an `id` element by
  element, other lists of the same length entry by entry, a text of more than one line line by line (diff3: between
  lines both kept, what only one side changed comes from it); any other value, and any other list, is one. Pages and
  metadata merge, as long as both versions have them (`422`, code `not_mergeable`, otherwise). What was live when the
  workspace first changed the file is read from the releases; once they are gone, every field the two versions hold
  differently is a choice, and what only one of them holds stays. Whoever keeps or merges a conflict is recorded in the
  journal of the workspace besides those who wrote the change, so the four-eyes approval names them as authors of what
  goes live over the other version.
* **Taking into the working tree:** changes can also go into the working tree without being published
  (`POST /_camus/api/workspaces/{name}/take` with `{"paths"}`, none: all of them; a member with the role `editor`, where
  it has managers or reviewers one of them, see above; `may_take` of the workspace says so): they leave the workspace,
  which shows the live state there again, and are published from the working tree like any change of it. Where the
  working tree changed a file since the workspace did, nothing is taken (`409`, code `working_tree_changed`, with the
  files under `changed`) unless `"overwrite": true`; the UI asks whether to overwrite them, to take only the others, or
  to merge one of them. Merging works as for a conflict (see above), with the working tree's version instead of the live
  one: `GET …/merge?path=…&with=tree` proposes it, `POST …/merge` with `"with": "tree"` writes the result into the
  working tree, and the change leaves the workspace; the journal of the working tree records the merge by whoever makes
  it, with those who wrote the workspace's version. They are written through the checks of the working tree (an
  exclusive workspace other than this one, who may change who sees what), and the journal of the working tree gets who
  wrote each change in the workspace, so the four-eyes approval tells the same authors; whoever overwrites what the
  working tree had is recorded for that too. The audit hears of each as of any write (`content.write`, `content.delete`,
  without `workspace`), by whoever takes it, and keeps its content where it keeps those of the saves: the history of the
  page in the working tree then shows the saves that led to it in the workspace, and what a merge wrote.
* **Discarding and deleting:** `POST /_camus/api/workspaces/{name}/discard` with `{"paths"}` (none: all of them) takes
  changes back. Deleting a workspace (`DELETE /_camus/api/workspaces/{name}`, role `publisher`; `?dry_run=true` only
  says how many changes it has) drops its changes; what it published stays live. A site with workspaces can be neither
  renamed nor deleted (`409`, code `site_has_workspaces`).
* **API:** `GET /_camus/api/workspaces` (the workspaces the caller may work in, each with how many changes and conflicts
  it has, and the one the caller works in), `POST /_camus/api/workspaces` and `PUT|DELETE /_camus/api/workspaces/{name}`
  (role `publisher`), `GET /_camus/api/workspaces/{name}/changes` (with the conflicts), `POST …/discard`,
  `POST …/resolve`, `GET|POST …/merge`, `POST …/take`, `PUT /_camus/api/workspace`.

### Overview of changes

What differs between the working tree and the live state, and what would a publish change?
```sh
curl localhost:8080/_camus/api/changes                    # JSON; ?format=text shows it like "git status"
curl 'localhost:8080/_camus/api/changes?against=<release>&limit=200'
curl localhost:8080/_camus/api/releases/<id>/changes      # what did this release change compared with its predecessor? (audit)
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"],"dry_run":true}'   # dry run, writes nothing
```
* **Content:** per file the kind (`added|modified|deleted`), type (`model|theme|file`), group (`site:<name>`,
  `theme:<name>`, `other`) and, for models, the title and public URL (for deleted ones from the old state). In addition
  counters and **groups with a ready-made `publish` body** for a partial publish, and finer `parts` (the first level
  below the site root). `limit` (default 1000, max. 5000) only cuts the list, never the counters.
* **Comparison through trees:** the working tree is condensed into the same tree hashes that publish would write; equal
  hashes skip whole subtrees. So exactly what a publish would publish is compared (hidden `.` files and empty
  directories do not count). After a publish the difference is empty, after a partial publish only the rest of the
  changes remains.
* **Hash cache:** files are hashed in a streaming fashion and remembered per path as long as (modification time, size)
  stay the same; stored in `<publish.dir>/hashcache.json` so that it survives restarts (`publish.hash_cache` names
  another file; with the releases in a bucket there is none unless it is set, and the cache starts empty after a
  restart). The cache also speeds up **publish**: unchanged non-model files whose content is already in the store are
  not read again. Files that were hashed less than 2 s after their change do not count as hits (as in Git, "racy
  timestamp"). **Known limit:** tools that preserve timestamps (`rsync -t`, `cp -p`, restoring a backup) can replace a
  file with one of the same size and different content; the cache does not notice. For that there is `?rescan=true`
  (comparison) or `"rescan": true` (publish), which reads every file again.
* **Dry run (`dry_run`):** checks a selection against "active release + chosen paths from the working tree", that is
  exactly the state that would be live afterwards, and reports the same errors as a real publish (422 broken
  references/theme, 409 nothing to do, 404/400 paths) without writing anything. The same check now runs before every
  partial publish, so rejected partial publishes leave no objects behind.
* **Measured** (3,031 files, 313 MB, of which 300 MB media): first comparison 1.06 s (everything is hashed), afterwards
  0.05 s, also after a restart; a changed page is found in 0.06 s including its title; a second publish takes 0.46 s
  instead of 2.4 s. The dry run of a partial publish takes 1.4 s because the check reads all models.

### Garbage collection

Mark-and-sweep over the root hashes of the remaining releases (shared subtrees are visited only once), and over the
times of their activations (`Activation.Times`, see `/sitemap.xml`). Default: remove only orphaned blobs/trees (e.g.
from rejected publishes); releases stay. Safety nets: objects younger than `grace` (default 1 h, must be longer than the
longest publish) are never deleted, dedup hits reset the age, and if marking fails (a missing tree) nothing is deleted.
Nor does it delete anything while a release file cannot be read (cut short by a crash, a disk or NFS error) or the
active release is missing: its objects would look orphaned. The error names the release; repair or remove it first.
Optionally a retention policy for releases: the `keep-last` newest and the active one always stay; beyond that releases
that were never live (`prune-unactivated`) and/or old releases that were live (`prune-activated`) can be deleted by age.
For deleted releases there is neither audit nor rollback afterwards. A recorder of the audit events that holds releases
as evidence (`publish.Holder`) keeps those it holds; the report names them (`releases_held`). Call it with `camus gc`
(CronJob; only the release volume or bucket is needed) or `POST /_camus/api/gc` (role `admin`; the default is a dry run,
something is deleted only with `"dry_run": false`).

Because the cache key contains the release ID, there is no cache invalidation. When an entry is missing, **only one
request** renders it, however many ask for it at the same time: the others wait for it and send the same result. That
matters most for event overviews and archives, which all run out at the same fixed moment (the start or end of an
event). If the render ends with an error, each waiting request renders for itself (the error may belong to the first one
alone, for example when its client went away). The bundling is per process: several live replicas still render once
each.

### Broken links

Internal references are written as `ref:/path` inside any string values (running text included: `[text](ref:/path)`);
links to anchors (`#name`, `ref:/path#name`) count too and must find their anchor (`{#name}` at the end of a block of
that page). References into the library (`lib:/path`) are checked from every site against the library.
1. *Saving:* models must be parsable (otherwise 422).
2. *Deleting:* models that are still referenced cannot be deleted (409 + list of referrers).
3. *Publish:* a release with broken references is rejected (422 + report); drafts may contain them.
4. *Rendering:* `Env.URL`/`Env.Render` leave out missing targets instead of printing dead links.

### Audit links

The audit server shows a page as the release keeps its HTML (see *The HTML of the pages*), byte for byte what the live
site sent, at `?at=`, the time the pages are shown at (else now); `?release=<id>` chooses the release, `?at=…` alone the
one that was live then. Its links, styles and images name no state: a request without one that a page with one made (its
`Referer`, of the same host) is sent to the same address with the state of that page, so you stay in it while
navigating. A page the release keeps no HTML of is rendered at `?at=`, and its internal links (teasers, home link,
redirects, `url` in the JSON) get the state appended. The mechanism is the interface `resource.LinkParams`; your own
templates should create links with `{{ .Env.URL … }}` or `{{ .Env.Href "/path" }}`, not hard-coded. The pages of the
server for visitors (`/-/subscribe`, `/-/account/`) lead to the live site.

## Security

Signing in works through the built-in login, with a password or through Google, Keycloak and other OpenID Connect
services (see [*Login and users*](SETUP.md#login-and-users)), through an upstream OIDC gateway (header mode, only with
an explicitly set `authz.user_header`; the gateway **must** strip these headers from outside) or, locally, through
`authz.dev_user` (use it there only). Only enable `trust_forwarded_host` if the proxy also sets
`X-Forwarded-Host`/`-For`/`-Proto`, and list its addresses in `trusted_proxies` (IP or CIDR, e.g. `[10.0.0.0/8]`): the
headers of every other client are then removed before anything reads them. Without the list every client is believed
(the server warns at start); that is only safe when nothing but the proxy can reach the port. The example configuration
has it off. Paths with `_`/`.` segments are never public.
