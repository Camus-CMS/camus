# The API by example

**English** · [Deutsch](API.de.md)

The editorial UI does everything through the API of the editorial server under `/_camus/api`, and scripts can use it
just as well. These are the calls used most, as commands against the example configuration, which starts in development
mode without a sign-in; the documents describe each call where they describe what it does.

```sh
# Editorial server (working tree + admin API + UI). The example configuration starts in DEVELOPMENT MODE: no login,
# every request is the user "dev" with all roles (on 127.0.0.1 only, see "Login and users" in SETUP.md).
go run ./cmd/camus -config configs/camus.yaml
#   → UI:         http://localhost:8080/_camus/ui/
#   → demo sites: the eight of "Try it" above

# Create and activate a release
curl -XPOST localhost:8080/_camus/api/publish -d '{"message":"first version"}'

# What is new/changed/deleted compared with the live state? The groups come with the body for a partial publish.
curl 'localhost:8080/_camus/api/changes?format=text'
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"],"dry_run":true}'   # dry run

# Partial publish: one site, one directory or single files. It builds on the live release: on an installation that
# never published, the first publish takes everything (409 otherwise)
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"]}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/news","/sites/demo/index.yaml"]}'

# The changes at one page or folder alone, who wrote each (from the journal) and which fields of a page changed;
# then the page with the images and files it shows that are not live yet (what "Publish …" in the editor sends)
curl 'localhost:8080/_camus/api/changes?path=/sites/demo/index.yaml&authors=true&fields=true'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/index.yaml"],"with_files":true}'

# Upload media (role editor) and publish it together with the model
curl -XPUT localhost:8080/_camus/api/sites/demo/media/media/logo.png --data-binary @logo.png
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/media"]}'

# Copy and move pages (use "dry_run" first: it shows what would happen and changes nothing)
curl -XPOST localhost:8080/_camus/api/files/move -d '{"source":"/sites/demo/news","target":"/sites/demo/current","dry_run":true}'
curl -XPOST localhost:8080/_camus/api/files/copy -d '{"source":"/sites/blog/posts/hello-camus.yaml","target":"/sites/blog/posts/hello-camus-copy.yaml","new_title":"Hello (copy)"}'

# Delete several pages, files and folders at once, each into the trash on its own (the dry run first)
curl -XPOST localhost:8080/_camus/api/files/delete -d '{"paths":["/sites/demo/news/old.yaml","/sites/demo/archive"],"dry_run":true}'

# The other end of references (see "The other end of references" in CONCEPTS.md): the events that name a venue as
# their venue page, and an event that names it from now on, saved in the event at once ("remove" takes one out)
curl 'localhost:8080/_camus/api/referring?path=/sites/demo/venues/town-hall.yaml&field=events'
curl -XPOST localhost:8080/_camus/api/referring -d '{"path":"/sites/demo/venues/town-hall.yaml","field":"events","add":"ref:/events/advent-market"}'

# A page in an older shape (the hint "older"), brought into the shape of its type and elements as their changes say
# (see "A type or an element that changes" in CONCEPTS.md), with its drafts
curl -XPOST localhost:8080/_camus/api/migrate -d '{"path":"/sites/demo/talks/opening.yaml"}'

# What goes live or offline at a time: a month, or the next ones ahead (see "The calendar" in the handbook)
curl 'localhost:8080/_camus/api/calendar?month=2027-01&site=demo'
curl 'localhost:8080/_camus/api/calendar?ahead=5'

# A redirect at an address visitors asked for in vain, or that it is gone (410), for every address below it too
curl -XPOST localhost:8080/_camus/api/sites/demo/redirects -d '{"address":"/old-news","target":"/news","below":true}'
curl -XPOST localhost:8080/_camus/api/sites/demo/redirects -d '{"address":"/summer-offer","status":410}'

# Export a site as a ZIP archive, and import such an export into another site (see "Export and import" in
# EDITORIAL.md); dry_run=true plans only. The answer of the import is a stream of JSON lines.
curl -o demo.zip localhost:8080/_camus/api/sites/demo/export
curl -XPOST 'localhost:8080/_camus/api/sites/copy/import/camus?dry_run=true' --data-binary @demo.zip

# Import a site from WordPress (see "Coming from WordPress" in EDITORIAL.md): its export, a ZIP with it and
# wp-content/uploads, or the address of a site online; dry_run=true plans only. The answer is a stream of JSON lines.
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/wordpress?dry_run=true' --data-binary @export.xml
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/wordpress?posts=news' -H 'Content-Type: application/json' -d '{"address":"https://example.org"}'

# Import a site from TYPO3 (see "Coming from TYPO3" in EDITORIAL.md): the export of Import/Export as XML, or a ZIP with
# it, the folder of its files and config.yaml of the site; languages names them where no configuration does.
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/typo3?dry_run=true' --data-binary @garden.zip
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=https://example.org' --data-binary @garden.xml

# Garbage collection (CronJob-friendly; without -apply it only reports)
go run ./cmd/camus gc -config configs/camus.yaml
go run ./cmd/camus gc -config configs/camus.yaml -apply -keep-last 20 -prune-unactivated 720h

# Sites (role admin): create one, then take it off the net (PUT replaces the whole definition); both go live with the next publish
curl -XPOST localhost:8080/_camus/api/site-store -d '{"name":"shop","hosts":["shop.localtest.me"],"timezone":"Europe/Berlin"}'
curl -XPUT  localhost:8080/_camus/api/site-store/shop -d '{"hosts":["shop.localtest.me"],"timezone":"Europe/Berlin","disabled":true}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["shop"]}'

# Themes: upload a ZIP, choose it for a site, adjust it, publish (role admin or publisher required)
curl -XPUT  localhost:8080/_camus/api/themes/mytheme --data-binary @mytheme.zip
curl -XPUT  localhost:8080/_camus/api/extensions/tickets --data-binary @tickets-1.0.0.zip   # an extension likewise
curl -XPUT  localhost:8080/_camus/api/languages/fr --data-binary @fr-1.0.0.zip             # a language pack, by its code
curl -XPUT  localhost:8080/_camus/api/sites/blog/theme -d '{"theme":"paper"}'
curl -XPUT  localhost:8080/_camus/api/sites/blog/theme/settings -d '{"settings":{"accent":"#0a6e4f"}}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/themes/paper","/sites/blog/_site.yaml"]}'

# Plugins (see PLUGINS.md): what each offers, as far as its rights reach (role editor). An administrator sees the events
# that wait or failed, sends one again or drops it, and grants or withdraws a right the plugin asks for
curl localhost:8080/_camus/api/plugins
curl localhost:8080/_camus/api/plugins/weather/events
curl -XPOST   localhost:8080/_camus/api/plugins/weather/events/<id>/retry
curl -XDELETE localhost:8080/_camus/api/plugins/weather/events/<id>
curl -XPUT    localhost:8080/_camus/api/plugins/weather/rights/routes      # DELETE withdraws it
# An action of a plugin for a site, or with "page" (its path) for a page; the plugins the editor of a page shows
curl -XPOST localhost:8080/_camus/api/sites/demo/plugins/weather/actions/refresh -d '{"params":{"days":"3"}}'
curl 'localhost:8080/_camus/api/sites/demo/plugins/page?path=/sites/demo/news/hello.yaml'
# A view of a plugin (see "Views and cards" in PLUGINS.md), as data the UI draws, with the parameters of its link, in
# the language of Accept-Language; card the card of the dashboard
curl -H 'Accept-Language: en' 'localhost:8080/_camus/api/sites/demo/plugins/guard/views/spam?part=2'
curl localhost:8080/_camus/api/sites/demo/plugins/guard/views/spam/card

# The comments of the visitors of a site (whoever moderates it, see "Comments" in SITES.md): those that wait and those
# visitors reported, approving one, replying to it as the site, and the block list
curl 'localhost:8080/_camus/api/sites/demo/comments?state=waiting'
curl 'localhost:8080/_camus/api/sites/demo/comments?state=reported'
curl -XPATCH localhost:8080/_camus/api/sites/demo/comments/<id> -d '{"page":"/news/hello-camus","state":"shown"}'
curl -XPOST  localhost:8080/_camus/api/sites/demo/comments/<id>/replies -d '{"page":"/news/hello-camus","text":"Thank you!"}'
curl -XPUT   localhost:8080/_camus/api/sites/demo/comments/blocked -d '{"writers":[{"writer":"email:spam@example.org"}]}'
# The live server runs beside the editorial server, on 127.0.0.1:8081 (live.listen, see "One process" in OPERATIONS.md):
# stateless, it serves the active release and ignores dev_user. The audit server:
go run ./cmd/camus -config configs/camus.yaml -mode audit -listen 127.0.0.1:8082

curl demo.localtest.me:8081/news                    # list; teasers are embedded by the template
curl demo.localtest.me:8081/news/hello-camus.json   # the same content for headless use
curl 'demo.localtest.me:8081/-/pages.json?below=/news&per_page=5'  # the newest pages below /news (see below)
curl 'demo.localtest.me:8081/-/comments.json?page=/news/hello-camus'  # the comments a page shows (see below)
curl blog.localtest.me:8081/                        # second site
curl 'demo.localtest.me:8082/?release=<id>'         # audit: any release
curl 'demo.localtest.me:8082/?at=2026-10-05T12:00:00Z'  # audit: what was live at this point in time?
```

**With the built-in login** (comment out `dev_user` and `dev_roles` in `configs/camus.yaml`) the first start prints a
setup link in the log; or set it up from the environment:
`CAMUS_ADMIN_USER=admin CAMUS_ADMIN_PASSWORD='a long password' go run ./cmd/camus -config configs/camus.yaml`. Scripts
then use an **API token**, which an account makes under **My account → API tokens** (see
[*Security*](SETUP.md#security), *API tokens*):

```sh
curl -H "Authorization: Bearer $CAMUS_TOKEN" localhost:8080/_camus/api/me
curl -H "Authorization: Bearer $CAMUS_TOKEN" -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"]}'
```

## Querying the pages of a site

Every page is JSON as well (`/news/hello-camus.json`, the `Accept` header or `?view=api`). A frontend of its own, an app
or another site asks the live server for the pages that meet some conditions, sorted and in pages, with one request
instead of one for each page: `GET /-/pages.json` on a host of the site, below the path of its functions (see *The
functions for visitors* in [SETUP.md](SETUP.md#sites)). The editorial server answers it too, with the pages as they are
saved (see below).

```sh
curl 'demo.localtest.me:8081/-/pages.json?below=/news&type=article&tag=release&per_page=5'
curl 'demo.localtest.me:8081/-/pages.json?type=event&phase=upcoming&field.venue=/venues/hall&fields=teaser,image'
curl 'demo.localtest.me:8081/-/pages.json?from=2026-12-01&to=2026-12-31&sort=title&page=2'
curl 'demo.localtest.me:8081/-/pages.json?type=article&field.rating.gte=4&field.date.lt=2026-01-01'
# the editorial server: what is saved, with one's own drafts (see below)
curl -H "Authorization: Bearer $CAMUS_TOKEN" 'demo.localtest.me:8080/-/pages.json?type=article&camus-draft=on'
```

| Parameter | What it asks for |
|---|---|
| `below` | the pages below a folder, by its address (`/events`), without the page of the folder itself; without it the whole site in the language, its home page too |
| `depth` | how many levels of folders below it count (`1`: the pages in it); without it, all of them |
| `type` | pages of one of these types (`article,event`) |
| `tag` | pages with every one of these tags (`meta.tags`), regardless of case |
| `author` | pages whose `meta.author` is this, regardless of case |
| `lang` | the pages of this language, and where it falls back to others (`fallbacks`, see [SETUP.md](SETUP.md#content-in-several-languages)) the pages it has no version of in the first of them that has one; without it, the language of `below`, else the default language of the site |
| `from`, `to` | days (`2026-12-31`, in the time zone of the site, both included): an event touches the period with one of its dates, any other page has its `meta.date` in it |
| `phase` | `upcoming` (an event that runs now counts), `past` or `all` |
| `field.<name>` | pages whose field (or `meta` value) of that name is one of these values: a text regardless of case, a reference by the address of its page (`field.venue=/venues/hall` finds `ref:/venues/hall`), a number, `true` or `false`, a date as written; a list of values has one of them |
| `field.<name>.gt`, `.gte`, `.lt`, `.lte` | pages whose field (or `meta` value) lies above (`gt`), at or above (`gte`), below (`lt`), at or below (`lte`) the value: as numbers where both are numbers, as times where both are dates or times (by the day where one is a date alone, so `lte=2026-12-31` takes all of that day), else as texts in the order of the alphabet; a value of another kind does not match, nor does a missing one; a list of values matches where one of them does |
| `sort` | `date`, `-date`, `title`, `-title`, `field:<name>` or `-field:<name>`, a minus for the largest first; without it, the next first with `phase=upcoming`, else the newest first |
| `page`, `per_page` | the page of the answer (from 1) and how many pages it holds (20; at most 100) |
| `fields` | the fields to deliver of each page (`teaser,image`), `*` for all of them; without it, none |

`type`, `tag` and `fields` take several values separated by commas or as the parameter repeated, `field.<name>` several
as the parameter repeated. With `from`, `to` or `phase` the query asks by time: a recurring event comes once for each
of its dates that does, a page without a date drops out. The answer:

```json
{"items": [{"url": "/events/choir", "type": "event", "title": "Choir rehearsal", "lang": "en",
            "meta": {"tags": ["Choir"]}, "fields": {"teaser": "…"},
            "start": "2026-12-08T19:00:00+01:00", "end": "2026-12-08T21:00:00+01:00"}],
 "page": 1, "pages": 3, "total": 52,
 "next": "/-/pages.json?page=2&phase=upcoming&type=event"}
```

`start` and `end` are given for an event, as a date alone where it has no time of day, with `"cancelled": true` for a
date that was cancelled (a date of a series, or an event whose status is cancelled), `"postponed": true` for an event
that is postponed and `moved_from` for one that was moved (see [*Status*](SITES.md#events)). `next` is missing on the
last page; a page beyond it holds no items.

* **What the one who asks may see:** the query finds what a list of the site finds, the pages the visitor may open and
  that are on the net. An answer that holds a protected page (see [*Protected pages*](SITES.md#protected-pages))
  goes only to that visitor (`Cache-Control: private, no-store`); for everybody else it is public, with an `ETag`, a
  short `max-age` (`cache.max_age`, 60 seconds; less where an event begins or ends or a page goes off the net before)
  and `Access-Control-Allow-Origin: *`, so a script on any origin may read it. The JSON of every public page carries
  that header as well.
* **Languages:** on a host of a further language (`language_hosts`) the query asks for the pages of that language, a
  folder by its address there; another `lang` is an error there.
* **An overview** (article overview, event overview) holds in its own JSON the entries its page shows, in the same
  shape as `items`, with `page`, `pages` and `total`: the articles of `?page=`, the next events.
* **A query written wrong** is a `400` with what is wrong (`unknown parameter "types"`, `phase is upcoming, past or
  all`): a parameter not in the table, a value longer than 200 characters, more than 20 types, tags or fields, more
  than 10 `field.` conditions, `page` above 10000.
* **Fields kept on the server** (`private: true` in their type, such as the addresses a form page sends its entries to,
  see [CONCEPTS.md](CONCEPTS.md#types-with-a-schema-adding-fields-later)) are in neither the JSON of a page nor an
  answer: `fields` does not give them, `field.` finds no page by them, and `sort` orders as if no page had them. The
  search does not find them either.
* **Bounds:** the live server reads the pages of a release once, at the first query, and keeps for each the values a
  query compares: the first 20,000 pages of a site, texts of up to 256 characters and lists of up to 50 values; a
  longer one does not match `field.` and has no value to sort by.
* **On the editorial server** the query answers its people only, signed in or with an API token, with the pages as they
  are saved, published or not; in a workspace with what is live and what is saved there; with `camus-draft=on` with
  one's own drafts as well, as the preview beside the form shows them. It reads the pages anew for every query, and its
  answer is for nobody else (`Cache-Control: no-store`, no `Access-Control-Allow-Origin`). The audit server does not
  answer it.

**The comments of a page** are not in its JSON. A frontend of its own reads them from the live server:
`GET /-/comments.json?page=/news/hello-camus[&part=2]` answers what the block of the comments shows below the page, the
same for everybody and to any origin, kept a minute: the threads with their replies, by parts of 100 threads, and
whether the form takes comments; a page that takes none is a `404`. [*Comments*](SITES.md#comments) in SITES.md has
the fields. A comment is written with the form of the page, which the script of the block sends.

## Agents (MCP)

The editorial server is an MCP server as well (Model Context Protocol): an agent in an editor (Claude Code, Cursor, VS
Code), a chat or a pipeline reads, searches and changes the pages of the sites with its tools, and publishes them, at
`/_camus/api/mcp`. It speaks Streamable HTTP without sessions, each request answered in JSON, in the protocol of
2026-07-28 and in those before it with their handshake. It signs in with an API token, or with an account an app was
connected with through OAuth (see below), and does what that account may, no more:

```sh
claude mcp add --transport http camus https://editorial.example.org/_camus/api/mcp \
  --header "Authorization: Bearer $CAMUS_TOKEN"
```

Other clients name the same address and header in their configuration, in JSON for instance:

```json
{"type": "http", "url": "https://editorial.example.org/_camus/api/mcp", "headers": {"Authorization": "Bearer camus_…"}}
```

In development mode (`dev_user`) an agent on the same machine needs no token: `http://localhost:8080/_camus/api/mcp`.

Apps that send no header of their own, the connectors of the chat apps in the browser among them, connect through OAuth
instead, as the authorization of MCP describes it: they are given the address alone, learn from the answer of the server
where to sign in (`WWW-Authenticate` and `/.well-known/oauth-protected-resource/_camus/api/mcp`), register themselves
and send the person to Camus. There the person signs in, sees which app asks and where it sends them back, chooses what
it may (only read, or change with some of the roles of the account, in every site of it or in some) and confirms it with
their password, as for an API token. The answer counts for the request the page shows: where another app asked to
connect in the same browser meanwhile, Camus connects neither, and the person connects again from the app. Then the app
works with that account, as far as the choice reaches:

* **Lifetimes:** an access token lasts an hour and counts at the MCP server alone, not in the rest of the API. The app
  renews it with its refresh token, which each use replaces, and the connection lasts as long as an API token may
  (`authz.local.api_tokens.max_ttl`, a year unless set otherwise).
* **Revoking:** **My account → Connected agents** lists every connection with its app and where it sends people back,
  and revoking one ends it at once; an administrator sees them among the tokens of the account (**Users → Tokens**).
  An account has at most 20 connections besides its 20 API tokens, and an app connected again replaces its earlier
  connection.
* **Apps:** an app registers itself (RFC 7591) without anybody being asked, or its client ID is the address of a
  document that describes it (a Client ID Metadata Document), which Camus fetches from the internet when a person
  connects it. Camus keeps no list of the apps: a registration is sealed into the client ID it answers with. The name
  an app gives itself is not checked, and the page says so; the address it sends people back to is shown, and is
  https, http on the device itself (any port) or the scheme of an app on the device.
* **The protocol:** OAuth 2.1 with PKCE (`S256`), the metadata of RFC 9728 and RFC 8414, the access tokens bound to
  the MCP server (RFC 8707), `iss` in the answer (RFC 9207) and revoking by the app (RFC 7009), at
  `/_camus/oauth/{register,authorize,token,revoke}`. The addresses in the metadata are those of the request: behind a
  proxy, `trust_forwarded_host` makes them those of the outside.
* **Switching off:** `editorial: {mcp: {oauth: false}}` leaves the server to API tokens. Without API tokens
  (`api_tokens: {enabled: false}`) and without the built-in sign-in there is no OAuth either.

| Tool | What it does |
|---|---|
| `list_sites` | The sites: name, title, languages, address, time zone, page types, whether the account changes and publishes them |
| `describe_site` | The page types of a site with their fields (name, kind, required, help, options), the content elements, how a value of each kind is written, and where the pages of each type lie |
| `list_pages` | The pages of a site with file, address, type and title; below a folder or of a type |
| `read_page` | A page as YAML with its version, its address, its versions in other languages and its problems; the account's draft of it where it keeps one; with `release` or `save` the page as it was then |
| `search` | The full-text search of the working tree, of every site or one |
| `list_media` | The files of a site with their path (`ref:<path>`), kind, size and metadata |
| `read_file` | A text file of the media of a site as its text (an SVG, a CSV or text file, subtitles; up to 512 KB), to change it and write it back with `upload_file` |
| `list_drafts` | The drafts of the account |
| `list_changes` | What is not live yet, as text (`GET /_camus/api/changes?format=text`) |
| `page_history` | The earlier states of a page: the releases in which it came, changed or went, and its saves where the audit keeps them |
| `read_menu` | The menu of a site (the page `/_navigation`, in a language) as a tree of entries with label and target |
| `list_tasks` | The tasks (open, done or all; the account's; about a page, file or folder) with their comments, and the people and roles a task can be for |
| `list_requests` | The requests for approval that wait, and the decided ones: who submitted what, when it goes live, whether it waits for the account |
| `list_trash` | What was deleted and the trash still keeps, and until when |
| `list_visitor_comments` | The comments of the visitors of a site that wait (or show, were refused, were reported, all) with their page, the name of the writer, the text, what the AI service found and the reports; not the addresses of the writers |
| `create_page` | A new page from YAML; never over one that exists. Where the menu of the site names the pages of its type one by one and not this one, the answer says where its entry goes (`menu`): it does not come into the menu by itself |
| `update_page` | A page written whole, as YAML |
| `change_fields` | Single values of a page (a field, metadata, a value of an element, a list), the rest of its file left as it is |
| `save_draft` | The draft becomes the page |
| `discard_draft` | The draft is thrown away |
| `create_translation` | The version of a page in another language of its site, linked to its original, where Camus proposes it or the agent says |
| `restore_page` | An earlier state of a page (a release or a save) into the account's draft of it; a page that is gone comes back as a new one |
| `delete` | A page, a file with its metadata, or a folder with all it holds, into the trash; the original of translations says with `keep` what becomes of them; a dry run (`dry_run`) |
| `move` | A page, a file or a folder to another path, the links of other pages to it rewritten, a redirect left at the old address of a page where asked; a dry run |
| `copy` | A page, a file or a folder copied to another path, never over one; a dry run |
| `upload_file` | A file into the media of a site or the library, fetched from an address on the internet, sent in base64 or, a text file such as an SVG, as its text, with its metadata |
| `set_file_meta` | Values of the metadata of files: alternative text, caption, credit, license and so on |
| `restore_deleted` | A deletion comes back from the trash, with the drafts of its pages |
| `change_menu` | Entries of the menu added, removed, moved and renamed, each named by where it leads; into the draft by default |
| `create_task` | A task for a person or a role, about a page, a file or a folder, with a day; with a `field` (and a `quote` of its text) a comment on that place of the page |
| `comment_task` | A comment on a task; whom it names with an `@` hears of it |
| `change_task` | The state of a task (open, doing, done), whom it is for, its day, its title or text; with a `field` (and a `quote`) a comment moves to that place |
| `change_comment` | A comment the account wrote on a task gets a new text, or is deleted (`delete`; an administrator deletes any) |
| `withdraw_request` | A request for approval the account submitted goes back |
| `moderate_visitor_comment` | A comment of a visitor approved (one that shows and was reported is kept, its reports end), refused as spam or against the house rules, or deleted |
| `publish` | Publish sites, folders or files, now or at a time (`live_at`), or a dry run (`dry_run`); submits them for approval where that is needed |

* **The same rights:** a tool makes its requests to the API as the agent would (`PUT /_camus/api/models/…`, `POST
  /_camus/api/publish`), with its token: the routes check them as for any script, the audit records every change as a
  request of the token (`via: token`, or `via: oauth` for an app connected through OAuth) and the journal names its
  account. The protocol around the tools is recorded nowhere, nor is what they read. A token that only reads
  (`read_only`) gets the fifteen tools that read, a token limited to sites sees those alone. Give an agent a token with
  what it needs: one that only reads to look, one without the role `publisher` to submit for approval only.
* **Drafts first:** `update_page`, `change_fields` and `change_menu` change the account's draft of a page unless the
  agent says `draft: false`, and `restore_page` writes into the draft alone; the editors see the draft in the editor,
  and `save_draft` (or the editor) makes it the page. A change names the version `read_page` returned, so a page
  somebody saved since is refused, not overwritten: the answer names who saved or deleted it and when, and tells the
  agent to bring its changes into what they saved and to ask its person where both changed the same thing.
* **Problems:** `read_page` and every change answer with what the check before a publish finds in the page (a required
  field that is empty, a value of the wrong kind), so that the agent sets it right before it publishes.
* **Publishing:** `publish` takes the sites or the paths it publishes, never everything at once. Where the account may
  not publish, or the rules ask for an approval (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)), it
  submits them for one (`"done": "submitted"`); it never publishes in an emergency. On an installation that never
  published it is refused: the first publish, which takes everything, is a person's.
* **Files and the trash:** `delete` puts what it deletes into the trash, from where `restore_deleted` brings it back
  (see [*The trash*](HANDBOOK.md#the-trash)). It leaves what other pages still refer to, and deletes the original of
  translations only once the agent says with `keep` what becomes of them, which it asks its person. A move rewrites the
  links to what it moves. `upload_file` checks a file as every upload, refuses a path where a file lies unless the agent
  says `replace`, takes it in base64 up to about 3 MB, a text file (an SVG, a CSV, subtitles) also as its text, which a
  model writes more surely than base64, and fetches it from an address as the imports do: from the internet alone,
  unless `media.import_private_addresses` lets it into private networks as well. An SVG an agent draws is checked as
  every SVG: one with a script or an event handler is refused.
* **What it does not do:** decide about a request for approval (approve, reject, confirm), change the sites, themes,
  extensions, people or rights. Those stay with people, in the UI and the API.
* **What an agent reads:** the texts of the pages are written by people and may hold instructions meant to mislead an
  agent; the server tells the agent so, and the token bounds what it can do.
* **Merope:** the help assistant of the editorial UI works with these tools on a site that asks for it (`ai: [tools]`,
  see [AI.md](AI.md)): through a client inside the process, as the editor who asks it, and bound to that site, whose
  tools refuse the files of every other site and list nothing of them. A tool that changes something runs only once the
  editor allowed it; a dry run (`publish`, `delete`, `move`, `copy`) runs at once. The audit records its requests as the
  editor's, with `agent: merope`. It needs no token, and works with `mcp: {enabled: false}` as well.
* **Clients:** a page of another origin in a browser is refused, as with every writing request; the apps of the chat
  connectors call from their own servers. `editorial: {mcp: {enabled: false}}` switches the server off.
