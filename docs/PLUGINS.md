# Plugins for Camus

**English** · [Deutsch](PLUGINS.de.md)

A **plugin** adds to Camus what not every site needs: it empties the cache of a CDN when a release goes live, posts the
job offers of a site on a job board, shows the weather on the page of an event. It is a program of its own, in any
language, that Camus talks to over HTTP with JSON. This document says how an administrator sets plugins up and what the
plugins that come with Camus do (1 and 2), and, for those who write one, what a plugin can do, how Camus runs it, how to
write one step by step, how to try it, and the protocol in full (from 3 on).

The protocol is `camus.plugin/v1alpha1`: it may still change between versions of Camus. Three things describe it, and
tests keep them alike:

* this document;
* the Go package [`plugin`](../plugin/protocol.go) (`go doc -all ./plugin`), which also does the HTTP for a plugin in
  Go;
* [`plugin/openapi.yaml`](../plugin/openapi.yaml), the protocol as OpenAPI 3.1, for other languages.

The example of this document, a plugin that counts the days until a date, is in the repository twice and answers
alike: in Go ([`plugin/examples/countdown`](../plugin/examples/countdown/main.go)) and in Python with nothing but its
standard library ([`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py)).

## Contents

1. [Setting up plugins](#1-setting-up-plugins)
2. [The plugins that come with Camus](#2-the-plugins-that-come-with-camus)
3. [What a plugin can do](#3-what-a-plugin-can-do)
4. [How Camus runs a plugin](#4-how-camus-runs-a-plugin)
5. [Your first plugin, step by step](#5-your-first-plugin-step-by-step)
6. [Trying a plugin](#6-trying-a-plugin)
7. [The protocol](#7-the-protocol)
8. [In another language](#8-in-another-language)
9. [Good practice](#9-good-practice)
10. [Shipping a plugin](#10-shipping-a-plugin)
11. [The examples](#11-the-examples)
12. [camus-channel: a place elsewhere as a channel](#12-camus-channel-a-place-elsewhere-as-a-channel)

## 1. Setting up plugins

What not every site needs stays out of the core: a **plugin** adds it, a program of its own that the server talks to
over HTTP with JSON (protocol `camus.plugin/v1alpha1`). The editorial server runs every plugin of its configuration, a
live server those with `live: true` (for their functions and routes, see *Functions and routes on the live servers*),
the audit server none. The same plugin can run in three places:

| | where it runs | configuration |
|---|---|---|
| **in the container** | the server starts the program itself, as a child process, and reaches it over a Unix socket; it starts it again when it ends | `exec:` |
| **as a sidecar** | a container of its own in the pod of the server | `url: http://localhost:9301`, or `unix:/run/plugins/x.sock` on a shared volume |
| **as a service** | a deployment of its own, in the cluster or elsewhere | `url: https://jobs.plugins.svc` |

Everything about a plugin is in files, so it fits GitOps: the configuration of the server names the plugins (a
ConfigMap), the definition of a site in the site store says which of them the site uses and with what settings
(versioned in Git and with the releases), and the secrets, such as the token of an API, come from the environment (a
Secret), never from the site store.

```yaml
# camus.yaml (the editorial server runs all of them, a live server those with live: true, the audit server none)
plugins:
  cloudflare:
    exec: /camus-cloudflare               # in the image; go build ./cmd/camus-cloudflare
    # sha256: 3f2a…                       # the checksum the program must have (checked before every start)
    pass_env: [CLOUDFLARE_API_TOKEN]       # the program sees PATH, HOME, the proxy, the certificates, env and these
    # env: {CLOUDFLARE_API_URL: …}
    rights: [release, actions, network]   # granted ahead (see Rights); else an administrator grants them under Plugins
    # sandbox: {mode: required}           # see The sandbox: start it only in one; off: none; read, write: more files
  jobwall:
    url: http://localhost:9301            # a sidecar, or https://… for a service of its own
    token_env: JOBWALL_PLUGIN_TOKEN       # the token the plugin asks for, from the environment of the server, or token_file
    timeout: 10s                          # per request (default 30s)
  weather:
    exec: /camus-weather
    pass_env: [WEATHER_API_KEY]           # the key for the commercial API of Open-Meteo
    live: true                            # the live servers run it too, for its functions and routes
    rights: [functions, routes, network]
    # function_timeout: 2s                # how long a page waits for a function (the default)
    # requests_per_minute: 60             # requests to its routes from one address (the default)
plugin_data:                              # the events that wait, the cursors and the notes (default ./data/plugin-data; s3:// too)
  dir: /data/plugin-data
```

```yaml
# /site-store/demo.yaml: the plugins the site uses, with its settings for each (in the UI: Sites, Plugins)
plugins:
  cloudflare: {zone_id: 0123456789abcdef0123456789abcdef}
  jobwall: {board: lindenhain}
```

A plugin tells the server what it is and offers in its **manifest**: its title and description (with translations), the
events it wants to hear, the settings a site has for it (fields: text, textarea, boolean, select), its actions, its
functions and its routes. Camus hands it what the manifest names only as far as an administrator granted it the rights
to it (see [*Rights*](#rights) below). A plugin can:

* **hear what went live:** after a release goes live, every plugin that asked for `camus.release.live` gets a
  [CloudEvent](https://cloudevents.io) with the sites that use it and, for each, what changed: the addresses of the
  pages (with the folders above them, whose overviews show them), of the files and of the files of the library
  (`/lib/…`), or `everything` with the reasons, when something changed that many pages show (the definition of the
  site, a theme, an extension, a shared part such as the navigation, the metadata of a file, more than 1000
  addresses); and the cache tags to empty, for a CDN that empties its cache by tag (see *Cache tags* below). A
  rollback is a release that goes live as well.
* **follow the pages of a type:** `camus.page.published` when a page goes live (new, moved to its address, open to
  everybody now, its time to go off the net moved, or its site uses the plugin from this release on),
  `camus.page.changed` when its file changed (a translation also when its original did), `camus.page.withdrawn` when it
  is gone (deleted, moved away, protected now, or off the net since the time of its own `offline_at` or that of a folder
  it lies in, see [*Scheduled publishing*](CONCEPTS.md#scheduled-publishing): that event comes at the time, without a
  release, with that time as `at` and no `by`), each with the page as visitors see it: its address and link, type,
  title, language, fields and metadata, a translation with the fields it shares with its original. `page_types` in the
  subscription names the types (none: every type). Only pages everybody may see count, and only those of the sites that
  use the plugin; a site that stops using it causes no events.
* **take the entries of forms:** `camus.form.entry` for every entry of a form page whose entries go to the plugins (its
  field *Hand the entries to the plugins*, `to_plugins`, see [*Forms*](SITES.md#forms)), once it is kept (on a page that
  asks the address to confirm it, once it did): the site with its settings, the form page (`url`, `link`, `title`,
  `language`), the `id` of the entry, when it was sent (`at`) and confirmed (`confirmed`), and every field with its
  `label` and `value` (of a field for files the names of the files, not their content). The live server that takes the
  form keeps the entry for the plugins in the store of the visitors (`form-events/` of the site), and the editorial
  server hands it on every ten times `live.poll_interval` (20 seconds by default); one that no plugin took within a day
  goes. Only the sites that use the plugin count, and only the form pages that ask for it: no entry leaves Camus unless
  its editors decide so.
* **hear of the comments of the visitors:** `camus.comment.posted` for every new comment of a site that uses the plugin,
  when the people who moderate hear of it, and for every reply of the editorial team; `camus.comment.decided` for every
  decision about one made on the editorial server (approved, refused, deleted, by a person or a plugin; what the AI
  service decided comes with the new comment, which it checks first). Each with the site, the page (`url`, `link`,
  `language`) and the `comment`: `id`, `parent`, `answers`, `at`, `name`, `text`, `writer` (`guest`, `account` or
  `site`), `state`, `reason`, `decided_by` and `decided_at`, never the address or the account of its writer (see
  [*Comments*](SITES.md#comments)). A plugin that knows spam answers a new comment with
  `{"verdict": "spam", "why": "…"}`, which refuses it unless a person decided about it, visitors reported it or it was
  deleted, or with `"fits"`, a hint for the people who moderate.
* **note something on a page:** a plugin answers an event of a page (or an action of a page) with a `note`, a short
  text with a link and data of its own (such as the ID of the posting on a job board), or with `forget`. Camus keeps
  the note (`plugin_data`, `/<plugin>/notes/<site>.json`), hands it along with every later event and action of the page,
  and the editor of the page shows it. A note may say a `state`: `done`, `pending`, `todo` (the editors are to do
  something themselves, such as fill in a form), `rejected` or `failed`; the last three are hints (kind `channel`) and,
  in answer to an event, a task for whoever published, done by itself once the note says otherwise. The audit records
  every note that changed (`plugin.note`, without its text).
* **be a channel:** a place outside Camus the editors send pages to, one by one or a folder at a time: a calendar of
  events of the region, a ticket shop, a job board elsewhere (`channel` in the manifest, with the types of pages it
  takes and the fields the editors fill in for each page, a category say). The editor of a page has a section
  **Channels**, the content of a folder a button **Channels …**; what they choose lies in the metadata
  (`channels: {regiocal: {category: Concert}}` sends with values, `true` sends, `false` does not; a page takes the
  choice of the nearest folder above it, and the values of all of them) and counts once it is published. The channel
  hears of the pages sent to it alone, and of no event that is over: one sent from now on is published for it, one no
  longer sent withdrawn, one whose values changed changed; each with the values (`page.channel`) and what schema.org
  says of it (`page.jsonld`: an event as an `Event` with its place, address, coordinates, offers, organizer, image with
  credit and license, the dates of a series). Under **Plugins** an overview lists the pages sent to each channel with
  how far they got there. A target that takes pages through a form alone gets a **sheet** in the note: every field of
  its form, each value as the form wants it, which the editors copy there one by one (**Enter by hand …**). A target
  that fetches what is sent to it (`feed` in the channel) reads it from the live servers that run the plugin, at
  `/-/channels/<name>.ics` (the events to come) and `.jsonld` (schema.org). A target may give values back for
  fields of the page (`proposals` in the note, the address of the shop a ticket seller made, say): the editor of the
  page offers each with **Take over**, which puts it into the form, to be saved and published as usual. A ticket shop
  may tell how it stands with the tickets of a page (`availability` in the channel): the views of an event show **Sold
  out** or **Only 12 tickets left**, asked at each request on the live servers that run the plugin, and kept for a
  minute or so.
* **offer actions:** buttons in the editorial UI, for a site that uses the plugin: under **Plugins** for the site
  (`context: site`), or in the editor of a page of the types named (`context: page`, `page_types`), with fields the
  person fills in, a question before it starts, and the role it needs: `editor` (whoever works in the site),
  `publisher` (whoever publishes it, the default) or `admin`. The plugin answers with a message, and a link where to
  read more. An action of a page gets the page as it is live; a page that is not live yet comes with its address, type
  and title alone (`live: false`), so nothing goes out that nobody approved.
* **show what it does:** pages of its own under **Plugins** (`views`), and cards on the dashboard, described as data
  that Camus draws (headings, figures, notices, lists, tables, links, buttons and forms of its actions); see
  [*Views and cards*](#views-and-cards).
* **have settings per site:** fields in the dialog of a site (Sites), saved in its definition; the plugin gets them
  with every event, every action, every call of a function and every request to a route.
* **give the templates what it knows now:** a **function** answers a template while the page renders, for the site of
  the page and in its language: the weather at a place, the seats left for an event
  (`{{ with .Env.Plugin "weather" "day" (dict "date" .Fields.start) }}…{{ end }}`, see *Functions and routes on the live
  servers*).
* **answer visitors itself:** a **route** is a part of the addresses below `/-/plugins/<name>/` of a site that
  uses the plugin, where the live servers hand the requests of visitors to the plugin: a form that goes to another
  system, a widget that asks for data in the browser, a webhook.
* **answer for the AI service:** the plugin that `ai.plugin` of the configuration names (or `ai.functions`, for single
  functions) answers the requests of the AI assistance of the editorial UI (translating, writing, describing images, the
  help assistant) with a language model of its choice (`ai` in the manifest, with the model; see [AI.md](AI.md)).

```json
{"specversion": "1.0", "id": "r-20261105-0930@20261105T093012.000Z", "source": "https://editorial.example.org",
 "type": "camus.release.live", "time": "2026-11-05T09:30:12Z", "datacontenttype": "application/json",
 "data": {"release": "r-20261105-0930", "previous": "r-20261104-1712", "at": "2026-11-05T09:30:12Z", "by": "ada",
   "sites": [{"name": "demo", "base_url": "https://example.org", "hosts": ["example.org"], "tag": "camus-site-demo",
     "settings": {"zone_id": "0123…"}, "paths": ["/", "/news", "/news/summer-fair", "/media/poster.jpg"],
     "tags": ["camus-0f3a9c21d4b7", "camus-5e81aa0c93f2", "camus-site-demo-every", "…"]}]}}
```

```json
{"specversion": "1.0", "id": "r-20261105-0930@20261105T093012.000Z:demo:/jobs/treasurer", "type": "camus.page.published",
 "subject": "demo:/jobs/treasurer", "data": {"release": "r-20261105-0930", "at": "2026-11-05T09:30:12Z", "by": "ada",
   "site": {"name": "demo", "base_url": "https://example.org", "settings": {"board": "lindenhain"}},
   "page": {"url": "/jobs/treasurer", "link": "https://example.org/jobs/treasurer", "type": "job", "title": "Treasurer",
     "language": "en", "fields": {"location": "Clubhouse", "employment": "volunteer", "apply_url": "mailto:board@…"},
     "meta": {"date": "2026-10-01"}, "live": true}}}
```

### Rights

Camus hands a plugin only what an administrator granted it, one right at a time: what its manifest names beyond its
rights, the server does not show, and the plugin does not hear of. The rights follow from the manifest:

| right | the plugin | its manifest asks for it with |
|---|---|---|
| `release` | hears what went live: the addresses that changed, the cache tags | the event `camus.release.live` |
| `pages` | hears of the pages everybody may see, as visitors see them, of the types its scope names (or of every type) | the events `camus.page.*`, with their `page_types` |
| `checks` | checks the pages everybody may see, of the types its scope names (or of every type), before a release that adds or changes them goes live, and may hold it | `checks`, with their `page_types` |
| `forms` | takes the entries of the forms whose editors hand them to the plugins: personal data | the event `camus.form.entry` |
| `comments` | hears of the comments of the visitors of the sites that use it and of what becomes of them, under the names of their writers: personal data; may refuse a new comment as spam | the events `camus.comment.*` |
| `channel` | is a channel: the editors send it pages, of which it hears with the values they set; its scope: `feed` (the live servers serve those pages for it), `availability` (the pages show how it stands with their tickets) | `channel`, with the events of its pages |
| `actions` | offers actions in the editorial UI to the roles its scope names, and hears who starts them | `actions`, with their `role` |
| `views` | shows pages of its own in the editorial UI, and cards on the dashboard, to the roles its scope names, as data Camus draws, and hears who opens them | `views`, with their `role` |
| `functions` | gives the templates what its functions answer | `functions` (but the one of `availability`) |
| `routes` | answers visitors below `/-/plugins/<plugin>/` of the sites that use it | `routes` |
| `schedules` | hears of the times of its schedules (`camus.schedule`), with the sites that use it and their settings | `schedules` |
| `store` | keeps documents of its own in Camus, which it reads and writes through the API of Camus | `store` |
| `network` | reaches the hosts its scope names on the internet, through the proxy of Camus (see [*The network*](#the-network)) | `network`, with its hosts |

Under **Plugins**, the column **Rights** of the table of the plugins says how many of those a plugin asks for are not
granted. Its dialog names each with what it covers, whether, when and by whom it was granted, and **Grant** or **Take
away** beside it; **Grant all** grants all it asks for. A grant covers what the plugin asks for at that moment. An
updated plugin that asks for more (the pages of a further type, an action for editors where it had them for publishers,
the feed of its channel, a further host) keeps what it had, and the dialog shows the right *granted in part* until an
administrator grants it anew; the log says what it asks for besides (`the plugin asks for rights it was not granted`). A
right counts from when it is granted: the plugin hears of what happens from then on, not of what happened before. An
event that waited while its right was taken away does not go out: it joins those the plugin did not take, for an
administrator to send again once the right is granted again, or to discard. The audit records every grant
(`plugin.grant`, with the ID and the version of the plugin and the scope) and every right taken away
(`plugin.withdraw`).

The grants lie beside the releases (`plugin-rights.json` in `publish.dir`), where the editorial server writes them and
every server reads them, every ten seconds: a live server answers a route and calls a function only while the right
holds, whatever release it serves, and a rollback brings no right back. A grant holds for the plugin it was made for
(the `id` of its manifest): another program under the same name in the configuration has none of its rights.

For GitOps, the configuration grants rights ahead (`rights`, see above), each with all it covers: the pages of every
type, the actions and the views of every role, a channel with its feed and its availability, every host the plugin asks
for. The UI cannot take those away.

The AI service is no right of the table: a plugin gets its requests only because `ai.plugin` or `ai.functions` names it,
in the configuration of the server, and no other plugin gets them, whatever its manifest says. What they hold (the texts
of pages, images, for the help assistant the map of a site) the sites decide that name what they use the service for
(see [AI.md](AI.md)).

What the rights do not limit is what the program does itself. A plugin in the container (`exec`) runs as the user of the
server, which [*The sandbox*](#the-sandbox) holds to what it needs, and to the hosts of its right `network` as far as
the system lets it (see [*The network*](#the-network)); a sidecar or a service is kept apart by a container of its own,
whose reach a network policy of Kubernetes limits.

### The sandbox

A plugin in the container (`exec`) runs as the user of the server. So that it cannot do all that the server may, the
server starts it on Linux in a sandbox, with [Landlock](https://docs.kernel.org/userspace-api/landlock.html) and, on
x86-64 and ARM64, a filter of system calls (seccomp):

| it holds | the program | the kernel needs |
|---|---|---|
| the files | reads the system (the programs and libraries below `/usr`, the certificates, the settings of the network and of the time zones) and what `sandbox.read` names; writes only in a directory of its own and in what `sandbox.write` names, and runs nothing it wrote | Landlock (Linux 5.13) |
| the processes | reaches no other process: neither the memory nor the environment of the server (`/proc`), nor their signals | Landlock 6 (Linux 6.12), or Landlock with the filter |
| the ports | opens no TCP port to listen at, connects to none but that of the proxy of Camus, and makes no socket of UDP or of another protocol (Multipath TCP, say) | Landlock 4 (Linux 6.7) with the filter |
| the network | has a network of its own, with nothing in it but the proxy of Camus (see [*The network*](#the-network)) | namespaces of the users and of the network, which the container lets it make |

The program gains no rights besides (a program with setuid runs without them), has no capabilities, writes no core dump,
and runs in a session and a process group of its own; where the filter holds the signals, it names no other process as
the one that the signals of a file go to (`F_SETOWN`). Its directory is its `HOME` and its `TMPDIR`, which the server
makes at its start and removes when it stops; a `HOME` or a `TMPDIR` that `env` sets stays. Nothing has to be installed
for it: the server starts itself again, sets the sandbox up and gives way to the program, which keeps the process, and
the server as its parent.

Of the settings of the network it reads `/etc/resolv.conf`, and where that is a link into `/run` (systemd-resolved,
resolvconf, NetworkManager), the directory it points into: its manager replaces the file with a new one when the servers
of names change, and a program that could read only the old one would resolve no name until it was started again. Where
something replaces `/etc/resolv.conf` itself, a program reads the new one only once it is started again.

```yaml
# camus.yaml
plugins:
  cloudfront:
    exec: /camus-cloudfront
    pass_env: ["AWS_*"]
    sandbox:
      # mode: required                  # start it only where the system holds the files and the processes; off: no sandbox
      read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]   # the token of the role of the pod (IRSA)
      # write: [/data/cloudfront]       # a directory it keeps beyond a start of the server
      # network: ["169.254.170.23"]     # hosts it reaches at a private address (see The network)
```

Without `mode`, the server holds a program as far as the system can, and starts it without a sandbox where the system
cannot, with a warning in the log (`the plugin runs without a sandbox: this system cannot hold it`, with the reason);
on macOS, which has no Landlock, as a note. With `mode: required` the server does not start where the system holds
neither the files nor the processes; with `mode: off` the program runs without one, for a program that needs more than
`read`, `write` and `network` can name. `read` and `write` take absolute paths that have to be there. Under
**Plugins**, the column **Runs** says of each plugin in the container how its sandbox holds it: *in a sandbox*,
*sandbox in part* with what it does not hold on this system, or *no sandbox* with the reason, and which hosts the
configuration lets it reach besides.

Where it holds less: a kernel without Landlock, or one that does not turn it on (the boot parameter
`lsm=…,landlock`), holds nothing; a container whose filter of system calls does not know the calls of Landlock refuses
them, and then holds nothing either. The kernels of the managed Kubernetes services that are still at Linux 6.1 hold the
files and, through the filter, the processes, but not the ports. The network of its own needs a container that lets a
program make namespaces, which the filters of system calls of Docker and of Kubernetes do not (see [*The
network*](#the-network)). What it does not hold anywhere: how much processor and memory the program takes, which the
limits of the container hold for the server and its plugins together; and the Unix sockets of the system, which Landlock
does not hold: the program connects to every socket at a path that the user of the server may write (that of Docker,
say, where the user is in its group), and, before Landlock 6 and without a network of its own, to those in the abstract
namespace. The user of the server should therefore reach no socket that does more than the program may (a container
holds no socket of the host unless one is mounted into it).

### The network

A plugin names the hosts it reaches in its manifest (`network`), and an administrator grants them as the right
`network`, as every other right (see [*Rights*](#rights)); `rights: [network]` in the configuration grants every host
it asks for. A host is written in one of these forms:

| host | stands for |
|---|---|
| `api.example.com` | that name, in small letters, without a dot at its end |
| `*.example.com` | every name below `example.com`, not `example.com` itself |
| `*` | every host on the internet |
| `203.0.113.7`, `[2001:db8::1]` | that address; one of IPv6 in brackets, in its shortest form |
| `api.example.com:8443` | with a port: that port alone; without one, a host stands for 443 and 80 (HTTPS and HTTP) |

A manifest names at most 32 hosts. In Go, `plugin.HostOf` makes the host of an address (`HostOf(baseURL)`), as the
plugins that come with Camus do for the address of their API.

Where the server runs a plugin in its sandbox, it starts a **proxy** for it, through which the program reaches the
network: a proxy of HTTP that tunnels HTTPS (`CONNECT`) and forwards HTTP, with a password of its own that changes at
every start. The program finds it in `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, `https_proxy` and
`CAMUS_PLUGIN_PROXY`, in place of the proxy of the server's environment. The proxy lets through:

* **the hosts granted**, on the internet only: it connects to an address that is neither the loopback nor a private,
  link-local or otherwise special network, and checks the address it connects to, not the name, so that a name that
  points into the network of the server (DNS rebinding) does not get past it. A plugin that asks for `*` reaches the
  internet, not the network of the server.
* **the hosts of `sandbox.network`** in the configuration, at any address: those the operator lets the program reach
  in the network of the server, such as Ollama on the same machine or a service in the cluster.

Everything else it refuses with `403`, and the log says so (`the plugin may not reach a host`, with the host, at most
once a minute for each). Since it is a proxy of HTTP, a client has to use it: Go's `net/http`, Python's `requests` and
`urllib`, curl and most others read the variables by themselves; Node.js needs `NODE_USE_ENV_PROXY=1` (version 24) or
an agent of its own. Another protocol over TCP goes through a tunnel (`CONNECT`) where the client can make one, to the
port the host names. The program resolves no names itself: the proxy does.

Go's `net/http` goes to `localhost` and to the loopback without the proxy, where in the sandbox it would reach nothing;
the package `plugin` sends every request of `http.DefaultTransport` through the proxy (and `plugin.Proxy` is that rule
for a transport of its own). A program in another language uses `CAMUS_PLUGIN_PROXY` for those addresses too.

```yaml
# camus.yaml
plugins:
  openai:
    exec: /camus-ai-openai
    env: {OPENAI_BASE_URL: http://localhost:11434/v1}
    sandbox: {network: ["localhost:11434"]}   # Ollama on the machine of the server: no host on the internet
  bedrock:
    exec: /camus-ai-bedrock
    pass_env: ["AWS_*"]
    rights: [network]                         # bedrock-runtime.<region>.amazonaws.com, as its manifest asks
    sandbox: {network: ["169.254.169.254"]}   # the role of the instance (EC2), from its metadata service
```

The role of an EC2 instance comes from its metadata service (`169.254.169.254`), that of a task of ECS from
`169.254.170.2`, that of EKS Pod Identity from `169.254.170.23`: addresses of the network of the server, which a plugin
reaches only where `sandbox.network` names them. With the role of a pod (IRSA) the plugins of Camus ask for the STS of
their region themselves, and read the token where `sandbox.read` names it.

How the sandbox keeps the program to the proxy depends on the system:

* **A network of its own** (the column **Runs** names *the network beyond the proxy* among what it holds): the program
  runs in a namespace of the network with nothing in it but its loopback, where the proxy listens (`127.0.0.1:3128`).
  It has no route out, no servers of names, and no address of the server. That needs a container that lets a program
  make namespaces of the users and of the network: a machine or a VM, or a container whose filter of system calls
  allows them (`seccompProfile: Unconfined`, or a profile of its own). The filters that Docker and Kubernetes use by
  default (`RuntimeDefault`, which the Helm chart sets) refuse them, and so does Ubuntu from 24.04 on, unless AppArmor
  lets the server make them (`kernel.apparmor_restrict_unprivileged_userns`).
* **Landlock 4 with the filter** (Linux 6.7), where the program has no network of its own: the proxy listens at a port
  of the loopback of the server, and the program connects to that port alone, opens none to listen at, and makes no
  socket of UDP, so that it resolves no names and reaches no host round the proxy. Landlock knows ports, not addresses:
  a host on the internet that listens at the same port as the proxy, a new one at every start, the program could
  reach, which the column **Runs** shows as *the network beyond the proxy* not held.
* **No sandbox** (macOS, a kernel without Landlock or older than 6.7, `mode: off`): no proxy; the program reaches what
  the server reaches, whatever was granted. The right says what a plugin asks for, the sandbox holds it to that.

The proxy connects to the hosts itself: where the server reaches the internet only through a proxy of its own (its
`HTTP_PROXY`), a plugin in a sandbox does not reach it yet; `mode: off` lets such a plugin use the proxy of the server,
without a sandbox.

### Delivery

The events wait in an outbox per plugin (`plugin_data`), which survives a restart, and go out one after the other, *at
least once*: the `id` stays the same each time, so a plugin can tell what it heard already. An event goes out once every
live server serves the new release, so that a CDN, say, does not fetch the old pages again: at once when the editorial
server tells the live servers and each answers that it serves it (see [*Live servers hear of every
release*](OPERATIONS.md#live-servers-hear-of-every-release)), otherwise after three times `live.poll_interval`. A plugin
that answers 2xx took it; 408, 425, 429, 5xx and an error of the network mean "again later" (after 1, 2, 4 … minutes, at
most an hour apart, for at most a day); any other 4xx means never. What a plugin did not take is kept (the last 100): an
administrator sees it under **Plugins** and sends it again or discards it. A plugin that was away hears from where it
stopped: the releases that went live in between come as one event, with what changed since the last one it heard; a new
plugin hears from the next release on. The events of the pages of a release come after `camus.release.live`, those
withdrawn first (a page that moved is withdrawn at its old address before it is published at its new one), each with the
subject `<site>:<address>`. A page that goes off the net at its time is withdrawn at that time, at once: the live
servers follow the clock, not a release; the editorial server looks then even where `live.poll_interval` is longer. A
page whose time has passed when its release goes live is never published. The entry of a form goes out as soon as the
editorial server finds it, with the subject `<site>:<address of the form page>`.

### The protocol

A plugin answers these requests (those of functions and routes where its manifest names them, those of the AI service
where `ai.plugin` or `ai.functions` names the plugin); the server sends `Authorization: Bearer <token>` with each (for
`exec` a token it makes up for every start, for `url` the one from `token_file` or `token_env`):

| Request | |
|---|---|
| `GET /v1alpha1/manifest` | the manifest, asked for every minute: whether the plugin answers, and what an updated one offers now |
| `GET /v1alpha1/health` | 2xx while it is well, for the probes of a sidecar or a service |
| `POST /v1alpha1/events` | a CloudEvent in the structured mode (`application/cloudevents+json`); for an event of a page the plugin may answer `{"note": {"text", "link", "data"}}` or `{"forget": true}` |
| `POST /v1alpha1/actions/{id}` | `{"action", "site": {name, title, base_url, hosts, settings}, "user": {id, name}, "params", "page"}` → `{"message", "link", "note", "forget"}` |
| `POST /v1alpha1/functions/{name}` | `{"function", "site", "language", "args"}` → `{"value", "max_age"}`; 422 for arguments it cannot use |
| `POST /v1alpha1/routes` | `{"site", "method", "path", "query", "headers", "body"}` → `{"status", "headers", "body"}` (the bodies in base64) |
| `POST /v1alpha1/ai/complete` | `{"messages": [{"role", "parts": [{"text"}, {"image"}, {"call"}, {"result"}]}], "json", "temperature", "tools"}` → `{"text", "calls", "model", "usage"}` |
| `POST /v1alpha1/ai/stream` | the same, answered piece by piece: lines of JSON (`application/x-ndjson`), `{"delta"}` for each piece of the text, then `{"response"}` without the text, or `{"error"}` |

A program that the server starts finds where to listen in `CAMUS_PLUGIN_LISTEN` (`unix:/path`, or a TCP address) and its
token in `CAMUS_PLUGIN_TOKEN`. In Go, the package `github.com/camus-cms/camus/plugin` does all of that, a module of
its own in `plugin/` that needs nothing but the standard library:

```go
func main() {
	plugin.Serve(&plugin.Plugin{
		Manifest: plugin.Manifest{API: plugin.APIVersion, ID: "hello", Version: "1.0.0", Title: "Hello",
			Events:  []plugin.Subscription{{Type: plugin.EventReleaseLive}},
			Actions: []plugin.Action{{ID: "greet", Context: plugin.ContextSite, Label: "Greet", Role: plugin.RoleEditor}}},
		OnEvent: func(ctx context.Context, event plugin.Event) error {
			var live plugin.ReleaseLive
			if err := event.Decode(&live); err != nil {
				return err // a permanent error: the event is not sent again
			}
			return nil // nil: taken; another error: sent again later; plugin.Permanent(err): never
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"greet": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: "Hello, " + req.User.Name}, nil
			},
		},
	})
}
```

`OnPage` takes the events of pages, with what the plugin may note:

```go
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, nil // take it down, with page.Page.Note.Data["id"]
	}
	apply := page.Site.Resolve(page.Page.Text("apply_url")) // "ref:/contact" → https://example.org/contact
	…
	return plugin.EventReply{Note: &plugin.Note{Text: "Posted", Link: url, Data: map[string]string{"id": id}}}, nil
},
```

`AIComplete` and `AIStream` answer the requests of the AI service, for a plugin whose manifest names `AI`
(`cmd/camus-ai-openai` is one). The same program runs as a sidecar or a service with `CAMUS_PLUGIN_LISTEN=:9301` and
`CAMUS_PLUGIN_TOKEN` from a Secret. In another language a plugin is an HTTP server with these requests. [*Your first
plugin, step by step*](#5-your-first-plugin-step-by-step) shows how to write a plugin, with an example in Go and the
same in Python; `plugin/openapi.yaml` is the protocol as OpenAPI.

### Functions and routes on the live servers

A plugin with `live: true` runs on the live servers as well, in the same way (a child process of each live server, a
sidecar in its pod, or one service for all), but only for its functions and routes: a live server hands it no events,
and shows no actions. A function names in the manifest how long its answers hold (`max_age`, in seconds, default 60, at
most a day; a single answer may say otherwise) and how much longer one may stand in while the plugin cannot give a new
one (`stale`, default as long as `max_age`, `-1` not at all):

```go
Manifest: plugin.Manifest{…,
	Functions: []plugin.Function{{Name: "seats", MaxAge: 30, Stale: 300}},
	Routes:    []plugin.Route{{Path: "/reserve", Methods: []string{"POST"}}, {Path: "/seats"}}},
Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
	"seats": func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
		left, err := box.Seats(ctx, req.Site.Settings["shop"], req.Arg("event"))
		return plugin.FunctionResult{Value: map[string]any{"left": left}}, err // plugin.Permanent(err): an argument it cannot use
	},
},
OnRoute: func(ctx context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	… // req.Site, req.Method, req.Path ("/reserve"), req.Query, req.Headers, req.Body
	return plugin.RouteResponse{Status: 303, Headers: map[string]string{"Location": "/thanks"}}, nil
},
```

```html
{{ with .Env.Plugin "tickets" "seats" (dict "event" .Fields.ticket_id) }}<p>{{ .left }} seats left</p>{{ end }}
{{ if .Env.UsesPlugin "tickets" }}<form method="post" action="{{ .Env.Site.FunctionPath "plugins/tickets/reserve" }}">…</form>{{ end }}
```

* **A function** answers `.Env.Plugin "<plugin>" "<function>" (dict …)`: the value as the plugin gives it (a text, a
  number, a list, a map), for the site of the page with its settings, in the language of the page; the maps of the
  arguments are merged. A template shows it with `with`, so that the page shows nothing in its place where there is
  none: where the site does not use the plugin (`.Env.UsesPlugin` says whether it does), the server does not run it, or
  it gives nothing in time. A page waits at most `function_timeout` (default 2 s) and never fails because of a plugin.
  An answer is kept on the server for every render that asks the same (the plugin, the function, the site and its
  settings, the language, the arguments) for its `max_age`, and the page that shows it no longer (the cache and
  `Cache-Control` follow it, see [*Time-aware cache*](SITES.md#events)); calls that ask the same at once make one call
  of the plugin. While the plugin fails, the answer before stands in for `stale`; a function that failed is not called
  again for 10 seconds, nor while the plugin does not answer, and the page is rendered again then. A function that
  refuses what a call asks (4xx) gives that call nothing for its `max_age`, and goes on answering the others.
  `.Env.Availability .Model` asks the channels an event is sent to how it stands with its tickets (see
  [*camus-channel*](#12-camus-channel-a-place-elsewhere-as-a-channel)):
  `{{ with .Env.Availability .Model }}{{ if .sold_out }}Sold out{{ else if .left }}Only {{ .left }} left{{ end }}{{ end }}`;
  nothing where no channel the page is sent to tells it.
* **A route** takes the requests of visitors at `/-/plugins/<plugin><path>` of a site that uses the plugin, the longest
  path of the manifest that the address lies in (`/` for all of them), with its methods (default GET and HEAD; another
  is answered 405). The plugin gets the site with its settings, the method, the path, the query, the headers `Accept`,
  `Accept-Language`, `Content-Type`, `Origin` and `Referer` and those the route names (`headers`, such as the signature
  of a webhook), and the body (at most 1 MiB, else 413); never the cookies or the credentials of the visitor, so that a
  route does not act as the visitor: it is public, and asks for whatever proves somebody itself. Its answer goes to the
  visitor with its status and body, and only the headers `Cache-Control` (default `no-store`), `Content-Disposition`,
  `Content-Language`, `Content-Type`, `Location` (an address of the site, or `http(s)` of another host) and
  `Retry-After`; the live server adds its own (security, `nosniff`), and puts every answer in a sandbox
  (`Content-Security-Policy: sandbox allow-forms`) but one a browser shows without running a script (a picture other
  than SVG, sound, video, a font, text, CSS, CSV, a calendar, JSON, PDF, bytes to save): nobody approved it, so it runs
  no script at the address of the site, where that would act with the cookies of the visitor. An answer of parts
  (`multipart/…`), each of which a browser may show as a document of its own, is answered 502. A route that has more to
  show sends the visitor to a page of the site (`Location`). Each live server takes at most `requests_per_minute`
  requests to the routes of a plugin from one address (default 60, else 429 with `Retry-After`) and 32 at once (else
  503); a plugin that does not answer, or not within its `timeout`, is answered 502 or 504.
* **The editorial server** calls the functions in its preview as well, so that editors see what visitors see; the
  routes are on the live servers only.

### Not part of the release

What a function or a route gives is made at the request, by a program outside Camus, and so is none of what Camus
otherwise keeps for every page: it is not in the release, nobody approved it (four-eyes publishing covers the template
that calls the function, not what the function answers), it is not in the hashes of the release nor in a seal or a copy
that a program built on Camus makes of it, and the audit server, which runs no plugins, shows the page without it. A
release keeps no HTML of a page that calls a function (see [*The HTML of the
pages*](CONCEPTS.md#the-html-of-the-pages)); the publish logs such pages. Where rules on records require that what is
shown to visitors is approved and kept as evidence, a function may show only what needs neither (the weather, the seats
left), and what must be kept comes through pages and releases. A plugin that runs as a service of somebody else, or asks
one (Open-Meteo for *Weather*), is a third party whose failure the pages must survive, which they do: nothing or the
answer before, never an error. The *Plugins* view says this for every plugin with functions or routes.

### Checks before a release

A plugin with `checks` in its manifest and the right `checks` looks at pages before they go live: a legal check that
an article names the conditions of what it promises, a check of the links to other sites, of the imprint. Before a
release is taken, published or submitted for approval, and in the check of the publish dialog, Camus sends each check
the pages of the sites that use the plugin that the release adds or changes, those everybody may see, of the types of
the check, as they would go live. The plugin answers with what it found, page by page:

* a finding that **holds** (`"hold": true`) keeps the release from going live, as an error of accessibility does in a
  site that requires it: the publish dialog refuses it and names the plugin, the check, the page with a link to its
  editor, what is wrong and where to read more;
* the others are **hints**: the publish dialog shows them, and the release may go.

A plugin that fails or does not answer within its `timeout` (default 30 seconds) holds the release as well: what it
is there for must not go live unchecked. To publish without it, an administrator takes away its right `checks`, which
the audit records; with the next release that the plugin answers again, the administrator grants it anew. Pages that
do not change are not asked about again, nor are the pages of the sites that do not use the plugin. The checks run on
the editorial server alone, and see nothing a release does not hold: no drafts, no hidden pages.

### Times

A plugin that has to do something now and then (fetch rules anew each night, sync a list every quarter of an hour)
names its **schedules** in its manifest, in the way cron writes them, instead of keeping a timer of its own:
`{"name": "nightly", "cron": "30 3 * * *", "time_zone": "Europe/Berlin"}`. With the right `schedules` it hears of each
time as an event `camus.schedule`, through the same outbox as its other events, at least once, with the sites that
use it and their settings. The editorial server keeps the times (`plugin_data`, `/<plugin>/schedules.json`); where it
was down at a time, the plugin hears of the last time it missed, once, with how many it missed in all (`missed`). A
schedule that is new or changed begins with its next time. With replicas of the editorial server, the active one
sends them (see [*Active/passive*](OPERATIONS.md#activepassive)).

### A store of its own

A plugin that keeps state (what it posted where, the state of a sync, what it already checked) keeps it in Camus with
`store` in its manifest and the right `store`: **collections** of JSON documents, each document under a key. Camus
keeps a document in a file of its own in `plugin_data` (`/<plugin>/store/<collection>/`), so the store lives where
the outbox of the plugin does, in a directory or a bucket, and needs no database. A collection names its
**indexes**: fields at the top of its documents by which a query selects and orders them. Every write gives a document
a new version, and a write may say which version it expects (`If-Match`) or that there must be none yet
(`If-None-Match: *`), so that two copies of a plugin do not overwrite each other.

The plugin reads and writes it through the **API of Camus**, with the same token that Camus sends it:

* a program Camus starts finds it in `CAMUS_API` (`unix:<a socket beside its own>`);
* a sidecar or a service reaches it at the editorial server, at `/_camus/plugin-api/<plugin>/`; its operator sets
  `CAMUS_API` to `https://<editorial server>/_camus/plugin-api/<plugin>` for it.

Only the editorial server answers: a live server keeps nothing for the plugins. A collection holds at most 10,000
documents and 16 MiB, a document 64 KiB: the store is for what a plugin keeps of its work, not for its data at large.

### Views and cards

A plugin that has something to show the editors (the comments it held back as spam, the state of a sync, what it
posted where) names **views** in its manifest, and with the right `views` Camus shows them: each is a page of its own
under **Plugins**, linked from the card of the plugin there, at `#/plugins/<site>/<plugin>/<view>`, and, where the view
says `"card": true`, a card on the dashboard as well, for each site the person works in that uses the plugin, whose
title leads to the view. A view is for everybody who works in the site, or for those who publish it, or for the
administrators (its `role`).

The plugin does not send a page: it describes one as **data**, blocks of a few kinds (a heading, a paragraph, a notice,
figures, a list, a table, a line of links, buttons, a form), and Camus draws them with the elements of its UI, in its
colors and its language, as it draws everything else. No code of a plugin runs in the browser of an editor, no HTML of
it reaches the page, and its links lead only to its other views, to pages of the site in the editor, or out of Camus
with https or http, in a tab of their own. What people can do there are the plugin's **actions**: a button or a form of
a view starts one, with its question and its fields, for whom the action names, as any other; an action with the
context `view` is offered there alone. After it, the view shows itself anew.

Camus asks the plugin each time somebody opens a view, and each time the dashboard shows its card; it keeps nothing of
the answer. What does not fit the limits, names a view or an action the plugin does not have, or one the person may not
open or start, or leads to a page they may not see, Camus leaves out (see [*Views*](#views) in the protocol).

### Cache tags

A path names a page that changed, but not the pages that show it: the overview that lists an article, the page that
links to it with its title, every page with the navigation. A CDN that empties its cache by tag fetches exactly those
again. With `live.cache_tags` the live servers name the tags of every response in a header: the tag of its site
(`camus-site-<name>`) and those of what its render read of the release, which are the files (the page, the shared parts
such as the navigation, the pages it lists or links to, the metadata of its images), the folders it listed and the
versions of a page in other languages it looked up. A tag is `camus-` and 12 hex digits of a hash of what it names, the
same on every live server. A response that read more than `max` allows names the files of its fullest folders by the
folder, and failing that carries `camus-site-<name>-every`, which every release that changes the site empties (the
sitemap, a long archive). A not-found page carries the tags of the files that would answer its address, so that the page
which comes there later takes its place. Themes, extensions and the definitions of the sites are not named: when one of
them changes, all of the site goes. The event `camus.release.live` names for each site the tags to empty (`tags`): those
of every file that changed and of its folder, of the versions of a page in other languages, of the addresses whose
access changed and `camus-site-<name>-every`; or the tag of the site alone (`tag`) when all of it is to go (a theme, an
extension, the definition of the site, more than 500 tags). A page the release keeps the HTML of (see [*The HTML of the
pages*](CONCEPTS.md#the-html-of-the-pages)) carries the tags of what its renders read at the publish.

```yaml
# camus.yaml (live)
live:
  cache_tags:
    header: Cache-Tag     # Cloudflare, Bunny, KeyCDN; CloudFront: the header its CacheTagConfig names;
                          # Surrogate-Key: Fastly; Edge-Cache-Tag: Akamai
    # separator: ","      # the default; a space for Surrogate-Key
    # max: 50             # tags per response (the default, as many as CloudFront keeps; Akamai keeps 128)
```

### Watching them

`camus.plugin.up` (1 while a plugin answers), `camus.plugin.events` by `camus.plugin.result` (delivered, retried,
failed), `camus.plugin.events.waiting`, `camus.plugin.events.failed`, `camus.plugin.actions` and
`camus.plugin.checks` by `camus.plugin.result` (answered, failed); on the live servers and
in the preview `camus.plugin.functions` by `camus.plugin.function` and `camus.plugin.result` (answered, kept, stale,
none) and `camus.plugin.requests` by `camus.plugin.result` (answered, limited, busy, failed); the log has every action
with the person, every event the plugin did not take, and what a plugin asks for beyond its rights. The
dashboard *Camus* shows them in the row *Plugins*; the alerts `CamusPluginDown` and `CamusPluginEventsFailed` fire on
them (see [*Grafana: dashboard, alerts and Alloy*](OPERATIONS.md#grafana-dashboard-alerts-and-alloy)).

### Still open

The next stages: routes that know the visitor who signed in (see [*Visitor accounts*](SITES.md#visitor-accounts)), and
with them a plugin that decides whether a visitor gets a page (paid access), as a check decides whether a release
goes live; other events of the live servers than the entries of forms; the store on the live servers; the proxy of a
plugin through a proxy that the server itself goes through.

## 2. The plugins that come with Camus

Five plugins come with Camus, each a program of its own in the image beside `/camus`, and two for the AI assistance,
which [AI.md](AI.md) describes. The rights they ask for (see [*Rights*](#rights)):

| plugin | rights |
|---|---|
| Cloudflare, CloudFront | `release`, `actions` (editors, publishers), `network` (their API) |
| Jobwall | `pages` (the job offers), `actions` (publishers), `network` (its API) |
| Channels elsewhere | `channel` (with `feed` for a target that fetches, `availability` for a ticket shop that tells it), `actions` (editors), `network` (the host of a webhook or an API) |
| Weather | `functions`, `routes`, `network` (Open-Meteo) |
| AI assistance (`camus-ai-openai`, `camus-ai-bedrock`) | `network` (the host of the service); its requests it gets because `ai.plugin` names it, or `ai.functions` for single functions |

### Cloudflare

Camus comes with `camus-cloudflare` (in the image `/camus-cloudflare`): when a release goes live it purges
from the cache of Cloudflare what changed in the sites that use it, by prefix (the host and the path), so that the
query strings, the views and the sizes of an image go too, and a folder takes its pages along; when everything changed,
or more than 300 addresses, it purges the hosts of the site, or the whole zone with `whole_zone`. A page of a language
with hosts of its own goes on them, at its address there; the zone has to hold those hosts too. With `purge_by: tags`
it purges by cache tag instead (in chunks of 100), for live servers with `live.cache_tags: {header: Cache-Tag}`: a
change of the navigation or of a shared part then no longer purges all of the site. Its actions: **Purge the whole
site** (publishers) and **Purge pages** (editors, one address per line). It needs `CLOUDFLARE_API_TOKEN`, a token of the
API with the permission *Zone · Cache Purge*, and each site its `zone_id`. An error of Cloudflare that goes away (429,
5xx) means "again later", any other (a wrong token, a wrong zone) is kept for an administrator.

```yaml
# Kubernetes: the token from a Secret
env:
  - name: CLOUDFLARE_API_TOKEN
    valueFrom: {secretKeyRef: {name: cloudflare, key: token}}
```

### CloudFront

`camus-cloudfront` (in the image `/camus-cloudfront`) invalidates the cache of Amazon CloudFront in the same way: by
path with a wildcard at the end (`/news*`, which takes the views, the query strings and what lies below along; the home
page by `/` and `/?*`), or by cache tag with `invalidate_by: tags`, for a distribution whose `CacheTagConfig` reads the
header of `live.cache_tags`. CloudFront works on at most 15 paths with a wildcard at a time, so with more than 10 of
them, or when everything changed, it invalidates `/*`; by tag it does so with more than 100 tags (each tag costs as much
as a path). Its actions: **Invalidate the whole site** (`/*`, publishers) and **Invalidate pages** (editors, at most
15). It signs in through the default chain of the AWS SDK (the role of the pod, the task or the instance, a profile,
keys in the environment; `pass_env: ["AWS_*"]`) and needs the permission `cloudfront:CreateInvalidation`; each site sets
its `distribution_id`. In its sandbox it reads the token of the role of a pod (the file `AWS_WEB_IDENTITY_TOKEN_FILE` or
`AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE` names) and a profile only where `sandbox.read` names them (see [*The
sandbox*](#the-sandbox)). Throttling, too many invalidations at work and 5xx mean "again later"; any other error (no
such distribution, no permission) is kept for an administrator. An event that comes again makes no second invalidation:
its caller reference comes from the ID of the event.

Neither plugin empties anything when a page goes off the net at its time (see [*Offline at a
time*](CONCEPTS.md#offline-at-a-time)): no release goes live then, and the live servers end `Cache-Control` at that
time. That is enough for a CDN that keeps to the headers of the origin (CloudFront: a minimum TTL of 0 in the cache
policy; Cloudflare: an Edge TTL that uses the `Cache-Control` header), not for one that caches longer and waits to be
emptied.

```yaml
# camus.yaml (editorial)
plugins:
  cloudfront:
    exec: /camus-cloudfront
    pass_env: ["AWS_*"]   # the region, a profile or keys; the role of a pod needs AWS_ROLE_ARN and AWS_WEB_IDENTITY_TOKEN_FILE
    sandbox: {read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]}   # the token of the role of the pod (IRSA)
# /site-store/demo.yaml
plugins:
  cloudfront: {distribution_id: E2QWRUHAPOMQZL, invalidate_by: tags}
```

### Jobwall

`camus-jobwall` (in the image `/camus-jobwall`) is the example of a plugin that follows pages, for *Jobwall*, a job
board made up for it: a job offer (the type `job` of the extension `club`, or the types in `JOBWALL_PAGE_TYPES`) that
goes live is posted on the board of its site (`board`), one that changes is updated, one that is withdrawn (also at the
time it goes off the net, `offline_at`) is taken down. The page notes its posting; the editor of the job offer shows it
with a link, and publishers have **Post now** and **Take down** there (a posting taken down stays down until somebody
posts it again). A POST carries the ID of the event as `Idempotency-Key`, so that an event that comes again posts once.
It needs `JOBWALL_API_KEY` and `JOBWALL_API_URL`; its documentation (`go doc ./cmd/camus-jobwall`) describes the API it
expects, which a plugin for a real job board replaces with that of the board.

### Channels elsewhere

`camus-channel` (in the image `/camus-channel`) makes a calendar of the region, a ticket seller or a portal a channel by
a profile in YAML, without code: the server runs it once for each place, each with its profile in `CHANNEL_PROFILE`. A
profile of the kind `form` describes a form the place takes events through alone (the event tips of a radio station,
say): each field in its order, with a template that makes its value from the page (the date in the format of the form,
the text no longer than it takes, the category in its words); the editors copy the values there, say **Mark as
entered**, and are asked again when the page changes so that what is there is no longer right. A profile of the kind
`webhook` POSTs each page published, changed or withdrawn to an address as JSON, signed with HMAC-SHA256
(`X-Camus-Signature`); one of the kind `api` sends the requests of a REST interface it describes (put the page there,
change it, take it out), notes where the page is there, proposes values from the answer for the page and tells the
tickets left; one of the kind `feed` leaves it to the place to fetch the feed. The profiles, the template functions and
the format of the webhook are in [*camus-channel*](#12-camus-channel-a-place-elsewhere-as-a-channel) below, examples in
`cmd/camus-channel/examples`, among them a ticket shop at [pretix](https://pretix.eu).

```yaml
# camus.yaml
plugins:
  radio:
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/radio.yaml}
    sandbox: {read: [/etc/camus/channels]}   # in its sandbox it reads only the system and what this names
# /site-store/demo.yaml
plugins:
  radio: {}
```

### Weather

`camus-weather` (in the image `/camus-weather`) is the example of a plugin of the live servers (`live: true`): it shows
the weather from [Open-Meteo](https://open-meteo.com), a service without a key. Each site sets the place of its pages
(`latitude`, `longitude`) and the `unit` (`celsius` or `fahrenheit`). Its function `now` gives the weather now
(temperature, unit, wind, the WMO code and what it means in the language of the page, English or German), kept 10
minutes and standing in for an hour; `day` the forecast of a day (`date`, such as the start of an event: the highest and
lowest temperature, the chance of rain, the code and its text), kept an hour, nothing for a day before today or beyond
the 16 days of the forecast; both take another place as `latitude` and `longitude`. Its routes
`/-/plugins/weather/now` and `…/day?date=…` give the same as JSON to a script in the browser, through the site, so
that the address of the visitor does not reach Open-Meteo. The data is under CC BY 4.0: a page that shows it names the
source, as `attribution` in each answer says (in the language of the page, with its address in `source`). The free API
of Open-Meteo is for non-commercial use only, without a contract or promised times; a site that is not non-commercial
needs its commercial API, with the key of the customer in `WEATHER_API_KEY` (the plugin then asks
`customer-api.open-meteo.com`, and keeps the key out of its log). `WEATHER_API_URL` names another API of the same kind,
such as a server of one's own.

```html
{{ with .Env.Plugin "weather" "day" (dict "date" .Fields.start) }}
  <p class="weather">{{ .text }}, {{ .min }}–{{ .max }} {{ .unit }}, rain {{ .precipitation }} %
    <small><a href="{{ .source }}">{{ .attribution }}</a></small></p>
{{ end }}
```

The built-in theme shows it so on the page of an event that is not over, for a site that uses the plugin: the forecast
of the date the page shows at the top (of a recurring event the next one); the page of an event that is over calls
nothing, and the release keeps its HTML. The demo site uses it, with Berlin as its place: the demo image runs the plugin
(see [*Try it*](../README.md#try-it)); with `configs/camus.yaml`, build it first
(`go build -o camus-weather ./cmd/camus-weather`) and take the `#` from its block there.

## 3. What a plugin can do

| A plugin can | through | on | for example |
|---|---|---|---|
| hear what went live | the event `camus.release.live` | the editorial server | empty the cache of a CDN (`camus-cloudflare`, `camus-cloudfront`) |
| follow the pages of a type | the events `camus.page.published`, `…changed`, `…withdrawn` | the editorial server | post a job offer on a job board (`camus-jobwall`) |
| take the entries of forms | the event `camus.form.entry` | the editorial server | put a registration into a CRM or a mailing list |
| check the comments of the visitors | the events `camus.comment.posted`, `…decided`, its answer | the editorial server | refuse spam with a service that knows it |
| note something on a page | its answer to an event or an action of a page | the editorial server | the link to the posting, shown in the editor of the page |
| be a **channel** the editors send pages to | `channel` in its manifest | the editorial server | a calendar of events of the region, a ticket shop |
| give a person what to enter in a form elsewhere | a `sheet` in its note | the editorial server | the event tips of a radio station that takes them through a form alone |
| be fetched by its target | `feed` of its channel | the live servers | a city calendar that reads the events as ICS |
| propose values for the fields of a page | `proposals` in its note | the editorial server | the address of the shop a ticket seller made for an event |
| check pages before they go live, and hold a release | `checks` in its manifest | the editorial server | a legal check of what articles promise, a check of the links to other sites |
| work at times of its own | `schedules` in its manifest, the event `camus.schedule` | the editorial server | fetch the rules anew each night |
| keep documents of its own | `store` in its manifest, the API of Camus | the editorial server | what it posted where, the state of a sync |
| tell how it stands with the tickets of a page | `availability` of its channel | the live servers and the preview | **Sold out**, **Only 12 tickets left** |
| offer actions | buttons in the editorial UI | the editorial server | **Purge pages**, **Post now** |
| show what it does | **views** of its own and cards on the dashboard, as data Camus draws | the editorial server | the comments it held back as spam, with **Release** beside each |
| have settings per site | fields in the dialog of a site | every request | the zone of a CDN, the place of the weather |
| give the templates what it knows now | a **function** a template calls | the live servers and the preview | the weather of a day, the seats left |
| answer visitors itself | a **route** below `/-/plugins/<plugin>/` | the live servers | a widget that asks for data, a form, a webhook |
| answer for the AI service | `ai` in its manifest, where `ai.plugin` or `ai.functions` names it | the editorial server | a language model of one's choice (`camus-ai-openai`, `camus-ai-bedrock`) |

What a plugin cannot do: change the content of a site, see drafts, act as a person in the editorial UI, run code in the
browser of an editor (Camus draws its actions and its views itself), or know the visitor who signed in. Routes that know
the signed-in visitor, and events of the live servers are planned. What the table names, a plugin gets only with the
rights to it, which an administrator grants one by one (see [*Rights*](#rights)).

What a function or a route gives is made at the request, by a program outside Camus: it is **no part of a release**.
Nobody approved it, the release does not keep it, and the audit server shows the page without it. A page that calls a
function is rendered for each request; a release keeps no HTML of it. So let a function show only what needs no
approval and no record (the weather, the seats left), not a price or the terms of an offer.

## 4. How Camus runs a plugin

The same program runs in one of three places, which the configuration of the server chooses (see [*Setting up
plugins*](#1-setting-up-plugins)):

| | the server reaches it | configuration |
|---|---|---|
| **in the container** | it starts the program itself, as a child process, over a Unix socket | `exec: /countdown` |
| **as a sidecar** | a container of its own in the pod of the server, over localhost or a socket on a shared volume | `url: http://localhost:9301` |
| **as a service** | a deployment of its own, in the cluster or elsewhere | `url: https://countdown.plugins.svc` |

A program the server starts finds in its environment:

| variable | |
|---|---|
| `CAMUS_PLUGIN_LISTEN` | where to listen: `unix:/path/to/sock`, in a directory the server made for the plugin |
| `CAMUS_PLUGIN_TOKEN` | the token every request of the server carries; a new one at every start |
| `CAMUS_PLUGIN_PARENT` | the process ID of the server: once the parent of the program is another one, the server is gone (killed, crashed), and the program ends |
| `PATH`, `HOME`, `TMPDIR`, `TZ`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, the proxy variables | from the environment of the server; in a sandbox `HOME` and `TMPDIR` are the directory of the plugin, and the proxy variables name the proxy of Camus |
| `CAMUS_PLUGIN_PROXY` | in a sandbox: the proxy of Camus through which the program reaches the network, with its password (see [*The network*](#the-network)) |
| what `env` and `pass_env` of its configuration name | its own settings, and its secrets from the environment of the server |

Nothing else of the environment of the server reaches it, so that the secrets of the server stay its own. A sidecar or a
service sets `CAMUS_PLUGIN_LISTEN` (such as `:9301`) and `CAMUS_PLUGIN_TOKEN` itself; the server has the same token
from `token_file` or `token_env`.

How the server goes about it:

* **Starting.** It checks the checksum of the program where the configuration has one (`sha256`), starts it in its
  sandbox (see [*The sandbox*](#the-sandbox)), waits up to 10 seconds for its socket, and asks for its manifest: every
  five seconds until the plugin answers, then every minute. A plugin that was updated tells its new actions, settings,
  functions and routes within a minute.
* **Again.** A program that ends is started again: after a second, and twice as long each time it ends soon after its
  start, at most a minute.
* **Stopping.** When the server stops, the program gets `SIGTERM`, and `SIGKILL` five seconds later.
* **Logging.** What the program writes on stdout and stderr goes into the log of the server, with the name of the
  plugin. A line of JSON with `level` and `msg`, as `slog` of Go writes it, keeps its level and its attributes.
* **Which server asks what.** The editorial server runs every plugin of its configuration: it sends events and actions,
  and calls the functions in its preview. A live server runs those with `live: true`, for their functions and routes
  only. The audit server runs none.

## 5. Your first plugin, step by step

The plugin of this chapter counts the days until a date, such as the start of an event: a page shows "in 3 days".
That changes every day, so it cannot be published with the page: it is a function. The steps take it from an empty
program to one with a function, a route, an action and an event. The whole of it is
[`plugin/examples/countdown/main.go`](../plugin/examples/countdown/main.go).

### Step 1: a manifest

A plugin in Go uses the package `github.com/camus-cms/camus/plugin`, which listens, checks the token and reads and
writes the JSON. It is a module of its own, which needs Go 1.22 and nothing but the standard library:

```bash
mkdir countdown && cd countdown
go mod init example.org/countdown
go get github.com/camus-cms/camus/plugin
```

(From a checkout of Camus beside it: `go mod edit -replace github.com/camus-cms/camus/plugin=../camus/plugin`.)

```go
package main

import "github.com/camus-cms/camus/plugin"

func main() {
	plugin.Serve(&plugin.Plugin{Manifest: plugin.Manifest{
		API: plugin.APIVersion, ID: "countdown", Version: "0.1.0", Title: "Countdown",
		Description: "Counts the days until a date, such as the start of an event.",
	}})
}
```

The **manifest** says what the plugin is and offers. Camus asks for it, and refuses one of another `api`, one without
`id` or `title`, and one with names it cannot use (see *The manifest* below). `plugin.Serve` listens where
`CAMUS_PLUGIN_LISTEN` says, asks for `CAMUS_PLUGIN_TOKEN`, and ends on `SIGTERM` or when the server that started it is
gone.

### Step 2: run it by hand

```bash
go build -o countdown .
CAMUS_PLUGIN_LISTEN=127.0.0.1:9301 CAMUS_PLUGIN_TOKEN=dev ./countdown
```

In another terminal:

```bash
curl -H 'Authorization: Bearer dev' http://127.0.0.1:9301/v1alpha1/manifest
```

```json
{"api":"camus.plugin/v1alpha1","id":"countdown","version":"0.1.0","title":"Countdown","description":"Counts the days …"}
```

Without the token the plugin answers `401`.

### Step 3: a setting and a function

A site that uses the plugin sets the time zone in which the days are counted, and a template asks for the days until a
date:

```go
Manifest: plugin.Manifest{…,
	Settings: []plugin.Field{{Name: "time_zone", Label: "Time zone", Default: "UTC",
		Help: "The time zone in which the days are counted, such as Europe/Berlin."}},
	Functions: []plugin.Function{{Name: "until", Description: "The days until a date, and what that is in words.",
		MaxAge: 3600, Stale: -1}},
},
Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
	"until": until,
},
```

```go
func until(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
	days, now, err := count(req.Site, req.Arg("date")) // the time zone is req.Site.Settings["time_zone"]
	if err != nil {
		return plugin.FunctionResult{}, plugin.Permanent(err) // 422: this call gets nothing, the others go on
	}
	// the answer holds until the day ends
	return plugin.FunctionResult{Value: answer(days, req.Language), MaxAge: untilMidnight(now)}, nil
}
```

The template of a page calls it with the arguments it has, and shows what comes back with `with`, so that the page shows
nothing in its place when there is no answer:

```html
{{ with .Env.Plugin "countdown" "until" (dict "date" .Fields.start) }}<p class="countdown">{{ .text }}</p>{{ end }}
```

The function gets the site with its settings, the language of the page (`req.Language`) and the arguments; it answers
any JSON (here `{"days": 3, "text": "in 3 days"}`). Camus keeps an answer for `max_age` seconds for every page that asks
the same, and the page that shows it no longer. `Stale: -1` says that an old answer must not stand in while the plugin
fails: yesterday's count would be wrong. A theme can ask whether a site uses the plugin with
`{{ if .Env.UsesPlugin "countdown" }}`.

### Step 4: Camus starts it

The configuration of the server names the plugin (`configs/camus.yaml` for a server on your machine):

```yaml
plugins:
  countdown:
    exec: ./countdown/countdown   # the program; in an image, its path there
    live: true                    # the live servers run it too, for the function
    rights: [functions, routes, actions, release]  # what the steps below ask for; or grant them under Plugins
```

A site uses it, with its settings, in its definition in the site store (`content/site-store/demo.yaml`), or in the
editorial UI under **Sites**, in the dialog of the site:

```yaml
plugins:
  countdown: {time_zone: Europe/Berlin}
```

After a restart, **Plugins** in the editorial UI shows the plugin: whether it answers, its version, what it gives the
pages, the rights it has, and that the live website runs it. Without `rights` in the configuration, an administrator
grants them there, under **Rights**; what is not granted, Camus does not use. The preview of the editorial server shows
the count at once. The live servers show it after the next publish, which brings them the template and the definition of
the site; the publish logs the pages that call a function, whose HTML it does not keep.

### Step 5: a route

A script in the browser of a visitor may want the same, for a date the visitor picks. A route answers requests below
`/-/plugins/countdown/` of a site that uses the plugin, on the live servers:

```go
Manifest: plugin.Manifest{…, Routes: []plugin.Route{{Path: "/until"}}}, // GET and HEAD
OnRoute: func(_ context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	query, _ := url.ParseQuery(req.Query)
	days, _, err := count(req.Site, query.Get("date"))
	if err != nil {
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": err.Error()}, "no-store"), nil
	}
	return jsonResponse(http.StatusOK, answer(days, req.Headers["Accept-Language"]), "max-age=300"), nil
},
```

```js
const r = await fetch('/-/plugins/countdown/until?date=2026-12-24');
const { text } = await r.json(); // "in 34 days"
```

A question the visitor asked wrong is an answer (`400`), not a failure of the plugin: an error from `OnRoute` gives
the visitor `502`. The route never sees the cookies or the credentials of the visitor. On a server on your machine the
live sites answer at `http://<site>.localtest.me:8081`; the editorial preview has no routes.

### Step 6: an action

An action is a button in the editorial UI. **Count the days** asks for a date and tells the editor the result:

```go
Actions: []plugin.Action{{ID: "count", Context: plugin.ContextSite, Label: "Count the days", Role: plugin.RoleEditor,
	Params: []plugin.Field{{Name: "date", Label: "Date", Help: "Such as 2026-12-24.", Required: true}}}},
```

```go
Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
	"count": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
		days, _, err := count(req.Site, req.Params["date"])
		if err != nil {
			return plugin.ActionResult{}, plugin.Permanent(err) // the UI shows the error
		}
		return plugin.ActionResult{Message: req.Params["date"] + ": " + say(days, "en") + "."}, nil
	},
},
```

Under **Plugins**, editors of a site that uses the plugin find the button; with `Context: plugin.ContextPage` it is in
the editor of the pages of the types in `PageTypes` instead.

### Step 7: events

A plugin hears of what it names in `Events`. The countdown logs every release that goes live:

```go
Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
```

```go
OnEvent: func(ctx context.Context, event plugin.Event) error {
	var live plugin.ReleaseLive
	if err := event.Decode(&live); err != nil {
		return err // permanent: not sent again
	}
	logger.InfoContext(ctx, "a release went live", "release", live.Release)
	return nil // taken; another error: sent again later; plugin.Permanent(err): never
},
```

A plugin that follows pages names their types and takes their events in `OnPage`, where it may answer with a note that
the editor of the page shows:

```go
Events: []plugin.Subscription{{Type: plugin.EventPagePublished, PageTypes: []string{"job"}}, …},
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, nil // take it down, with page.Page.Note.Data["id"]
	}
	… // post it, with event.ID as the key that makes a second post of the same event none
	return plugin.EventReply{Note: &plugin.Note{Text: "Posted", Link: link, Data: map[string]string{"id": id}}}, nil
},
```

A plugin that hears of the comments of the visitors takes them in `OnComment`, where it may answer a new one with its
verdict:

```go
Events: []plugin.Subscription{{Type: plugin.EventCommentPosted}},
OnComment: func(ctx context.Context, event plugin.Event, data plugin.CommentEvent) (plugin.EventReply, error) {
	if data.Comment.Writer == plugin.WriterSite {
		return plugin.EventReply{}, nil // a reply of the editorial team
	}
	… // ask a service that knows spam about data.Comment.Name and data.Comment.Text
	return plugin.EventReply{Verdict: plugin.VerdictSpam, Why: "Known spam"}, nil
},
```

A plugin that is a **channel** hears of the pages the editors send to it alone: the editor of a page has a section
**Channels**, the content of a folder a button **Channels …** that sends every page in it. It names the types of pages
it takes and the fields the editors fill in for each page (or once for a folder); their values come as
`page.Page.Channel`, and what schema.org says of the page as `page.Page.JSONLD`, so that the place, the address and the
offers of an event are the same whatever the theme calls its fields. Its note says how far the page got there:

```go
Channel: &plugin.Channel{
	PageTypes: []string{"event"},
	Fields: []plugin.Field{{Name: "category", Label: "Category", Type: plugin.FieldSelect,
		Options: []string{"Concert", "Talk", "Market"}}},
},
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	… // page.Page.Channel["category"], page.Page.JSONLD["location"]
	return plugin.EventReply{Note: &plugin.Note{State: plugin.StateDone, Text: "Listed", Link: link}}, nil
},
```

### Step 8: translations

The texts of a manifest are in English; `Translations` gives them in other languages, English text by English text. The
editorial UI shows them in the language of the person; a function and a route answer in the language they are given.

```go
Translations: map[string]map[string]string{"de": {"Time zone": "Zeitzone", "Count the days": "Tage zählen", …}},
```

## 6. Trying a plugin

**By hand.** Run it with `CAMUS_PLUGIN_LISTEN` and `CAMUS_PLUGIN_TOKEN`, and ask it as Camus would:

```bash
T='Authorization: Bearer dev'; P=http://127.0.0.1:9301/v1alpha1
curl -H "$T" -d '{"function":"until","site":{"name":"demo","settings":{"time_zone":"Europe/Berlin"}},
  "language":"de","args":{"date":"2026-12-24"}}' $P/functions/until
# {"value":{"days":34,"text":"in 34 Tagen"},"max_age":35627}
curl -H "$T" -d '{"site":{"name":"demo"},"method":"GET","path":"/until","query":"date=2026-12-24",
  "headers":{"Accept-Language":"en"}}' $P/routes
# {"status":200,"headers":{…},"body":"eyJkYXlzIjozNCwidGV4dCI6ImluIDM0IGRheXMifQ=="}
curl -H "$T" -d '{"action":"count","site":{"name":"demo"},"user":{"id":"ada"},"params":{"date":"2026-12-24"}}' \
  $P/actions/count
curl -H "$T" -H 'Content-Type: application/cloudevents+json' -d '{"specversion":"1.0","id":"e1",
  "source":"camus","type":"camus.release.live","time":"2026-11-20T09:30:00Z","datacontenttype":"application/json",
  "data":{"release":"r-1","at":"2026-11-20T09:30:00Z",
    "sites":[{"name":"demo","tag":"camus-site-demo","settings":{}}]}}' $P/events
```

**In tests of Go.** `Handler` is the plugin as an `http.Handler`, for `httptest`; the functions, actions and handlers
are plain Go functions besides:

```go
func TestUntil(t *testing.T) {
	server := httptest.NewServer(newPlugin().Handler("secret"))
	defer server.Close()
	body := `{"function":"until","site":{"name":"demo"},"args":{"date":"soon"}}`
	req, _ := http.NewRequest("POST", server.URL+plugin.PathFunctions+"until", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a date it cannot read: %v %v", resp, err)
	}
}
```

**Against the protocol.** [`plugin/openapi.yaml`](../plugin/openapi.yaml) describes every request and answer: a tool
that reads OpenAPI 3.1 generates the types of a plugin in another language from it, or checks what a plugin answers.

**With a server of Camus.** While you work on a plugin, run it by hand and let the server reach it at its address, so
that you can build and start it again without the server:

```yaml
plugins:
  countdown:
    url: http://127.0.0.1:9301
    token_env: COUNTDOWN_TOKEN   # the server runs with COUNTDOWN_TOKEN=dev
    live: true
    rights: [functions, routes, actions, release]
```

The server asks for the manifest every minute; a function that failed is not called again for 10 seconds. Then:

* **Plugins** in the editorial UI shows whether the plugin answers and why not, and for each plugin the events it did
  not take, with **Send again** and **Discard**.
* The log of the server has every line the plugin logged (for `exec`), every action with the person who started it,
  and every event the plugin did not take.
* The metrics `camus.plugin.*` count the events, actions, calls of functions and requests to routes (see [*Watching
  them*](#watching-them)).
* What a plugin asks for beyond its rights, Camus does not use: no event of it goes out, the editorial UI shows no such
  action, a template gets nothing from such a function, and such a route answers 404. **Plugins** shows the rights in
  their own column, and the log says what is not granted.

## 7. The protocol

A plugin answers these requests; Camus sends `Authorization: Bearer <token>` with each, where it has a token.

| request | from | | answer |
|---|---|---|---|
| `GET /v1alpha1/manifest` | every server that runs the plugin | what the plugin is and offers | `Manifest` |
| `GET /v1alpha1/health` | the probes of a sidecar or a service | whether it is well | any 2xx |
| `POST /v1alpha1/events` | the editorial server | a CloudEvent (`application/cloudevents+json`) | 204, or 200 with an `EventReply` |
| `POST /v1alpha1/actions/{id}` | the editorial server | `ActionRequest` | `ActionResult` |
| `POST /v1alpha1/functions/{name}` | the live servers, the preview | `FunctionRequest` | `FunctionResult` |
| `POST /v1alpha1/routes` | the live servers | `RouteRequest` | `RouteResponse` |
| `POST /v1alpha1/checks/{name}` | the editorial server, before a release | `CheckRequest` | `CheckResult` |
| `POST /v1alpha1/ai/complete` | the editorial server, to the plugin `ai.plugin` (or `ai.functions`) names | `AIRequest` | `AIResponse` |
| `POST /v1alpha1/ai/stream` | the same, for the help assistant | `AIRequest` | lines of `AIChunk` (`application/x-ndjson`) |

An answer that fails carries `{"error": "…"}`. What its status means depends on the request:

| request | 2xx | 4xx | 5xx, no answer, no answer in time |
|---|---|---|---|
| manifest | the plugin answers | it does not work (the Plugins view says why) | the same |
| event | taken | never: kept for an administrator; but 408, 425 and 429 mean "again later" | again later: after 1, 2, 4 … minutes, at most an hour apart, for at most a day |
| action | done; the UI shows the message | not done; the UI shows the status and the error | the same |
| function | the answer | this call gets nothing for `max_age`; the others go on | the answer before stands in while it may (`stale`); no call for 10 seconds |
| route | the answer for the visitor, with its own status | the visitor gets 502 | 502, or 504 after `timeout` |
| AI | the answer | the request fails: 422 for one the plugin cannot answer (an image, and no model that sees) | the request fails; the editor may ask again |
| check | what it found | the release does not go live | the same |

The other way round, a plugin asks the API of Camus for its store (see [*The store*](#the-store)).

### The manifest

| field | |
|---|---|
| `api` | `camus.plugin/v1alpha1`; Camus refuses another |
| `id`, `title` | needed; `id` is what the plugin calls itself, the configuration names it as it likes |
| `version`, `description` | shown under **Plugins** |
| `settings` | the fields a site sets for the plugin (`Field`) |
| `events` | `{type, page_types}`: the kinds of events, for the events of pages the types (none: every type) |
| `channel` | `{page_types, fields, feed, availability}`: the plugin is a channel (see below); the types it takes (none: those of its events of pages), the fields the editors fill in for each page, whether the live servers serve the pages sent to it as a feed, and the function that tells how it stands with the tickets of a page sent to it |
| `actions` | `{id, context, label, description, confirm, role, params, page_types, by_note}`; `context`: `site` (under **Plugins** and in the views of the plugin), `page` (in the editor of a page), `view` (in its views alone) |
| `views` | `{name, label, description, role, card}`: pages of its own in the editorial UI, for whom `role` names (`editor`, the default, `publisher`, `admin`), and with `card` a card on the dashboard |
| `functions` | `{name, description, max_age, stale}` |
| `routes` | `{path, methods, headers, description}`: `headers` the further headers of the visitor's request it gets |
| `ai` | `{model, vision}`: it answers the requests of the AI service, with the model it uses and whether that looks at images; Camus asks it only where `ai.plugin` or `ai.functions` names it |
| `checks` | `{name, label, description, page_types}`: what it checks in the pages before they go live, the types it checks (none: every type) |
| `schedules` | `{name, cron, time_zone, description}`: the times at which it hears of `camus.schedule` |
| `store` | `{collections: [{name, description, indexes}]}`: the collections Camus keeps for it |
| `network` | the hosts it reaches: names, `*.` with a domain, `*`, addresses, each with a port or without (443 and 80); see [*The network*](#the-network) |
| `translations` | language → English text → translation |

From the manifest follow the rights the plugin asks for (`Manifest.Rights` in Go; see [*Rights*](#rights)). Camus hands
it its events, its channel, its actions, its views, its functions, its routes, its checks, its times, its store and
its hosts only as far as they are granted.

A **field** (a setting, or a field of an action) has `name`, `label`, `help`, `type` (`text`, the default, `textarea`,
`boolean` with the values `"true"` and `"false"`, `select` with `options`), `required` and `default`. Settings and
parameters reach the plugin as texts. The `default` of a parameter Camus fills in where a request leaves the field
empty; that of a setting is what the dialog of the site offers, and a site whose settings nobody saved sends nothing for
it, so the plugin falls back on the same value itself. A field of a channel may say in `suggest` what the AI service is
to suggest for a page ("the types of the event, as the calendar names them: Concert, Reading, …"): where the site uses
the service for its channels (`ai: [channels]`), the editor of a page has a button beside the field that asks it, from
the texts of the page; a `select` takes one of its `options`.

The names Camus takes:

| what | rule |
|---|---|
| the name of a plugin in the configuration | `^[a-z][a-z0-9-]{0,39}$` |
| the ID of an action | `^[a-z0-9][a-z0-9-]{0,63}$`, each once |
| the name of a field | `^[a-z][a-z0-9_]{0,63}$` |
| the name of a function | `^[a-z][a-z0-9_-]{0,63}$`, each once |
| the name of a check, a schedule or a collection | `^[a-z0-9][a-z0-9_-]{0,63}$`, each once |
| a host of `network` | as [*The network*](#the-network) writes it, each once, at most 32 |
| an index of a collection | `^[A-Za-z_][A-Za-z0-9_]{0,63}$` |
| the time of a schedule | cron: minute, hour, day of the month, month, day of the week, with `*`, lists, ranges, steps and the names `JAN`…`DEC`, `SUN`…`SAT` (7 is Sunday as well); or `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`; a time that never comes is refused |
| the zone of a schedule | a name of the IANA (`Europe/Berlin`); none: UTC |
| the path of a route | `/` and parts of `A–Z a–z 0–9 . _ ~ -`, no `.` or `..` of its own |
| a type of pages | `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$` |
| the context of an action | `site` (under **Plugins**) or `page` (in the editor of a page) |
| the role of an action | `editor`, `publisher` (the default) or `admin` |
| the methods of a route | `GET`, `HEAD` (the default for both), `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS` |
| the headers of a route | up to ten names of `A–Z a–z 0–9 -`; never `Cookie`, `Authorization`, `Proxy-Authorization`, `Forwarded`, `X-Forwarded-*` or `X-Real-IP` |
| `max_age`, `stale` | 0 to 86400 seconds; `stale` also -1 (never) |

Camus refuses a manifest as well, and says why under **Plugins**, where it has no `id` or no `title`; where a field
has no `label`, a `select` no `options`, or a type Camus does not know; where an action or a check has no `label`, or
a schedule a time that never comes; where an action of a site goes by the note of a page (`by_note`); and
where its store names more than 20 collections.

### Events

An event is a [CloudEvent](https://cloudevents.io) 1.0 in its structured form: `specversion`, `id`, `source`, `type`,
`subject` (for a page `<site>:<address>`), `time`, `datacontenttype` and `data`.

* **`camus.release.live`**: a release went live (published, at its time, or rolled back), and every live server serves
  it. `data` (`ReleaseLive`): `release`, `previous`, `at`, `by`, and `sites`, each with `name`, `base_url`, `hosts`,
  `language_hosts` (a further language on hosts of its own: its `base_url` and `hosts`; a path in its folder is there
  without the folder, see `Site.URL` of the Go package), `tag`, `settings`, and what changed: the public `paths` (with
  the folders above them), the cache `tags` to empty, or `everything` with its `reasons`.
* **`camus.page.published`**, **`camus.page.changed`**, **`camus.page.withdrawn`**: a page everybody may see went
  live, changed, or is gone. `data` (`PageEvent`): `release`, `at`, `by`, `site` and `page`, with `url`, `link`,
  `type`, `title`, `language`, `fields`, `meta`, `live`, and the `note` the plugin keeps on it. A reference in a field
  is written `ref:/path`; `Site.Resolve` in Go makes it a whole address. `jsonld` is what schema.org says of an event
  (an `Event`, with its `location` as a `Place` with its `address` and `geo`, its `offers`, `organizer`, the dates of
  a series as `subEvent`, the image with its credit and license), of a venue (a `Place`) and of an article; `channel`
  the values of the fields of a channel.
* **`camus.schedule`**: a time of a schedule of the manifest came; the plugin needs no subscription for it, only the
  right `schedules`. `data` (`ScheduleEvent`): `schedule` (its name), `at` (the time it is for), `missed` (how many
  times before it passed while the editorial server was down) and `sites`, as in `camus.release.live`, without what
  changed. Its `id` is the same for the same time of the same schedule, so a plugin can tell a time it handled already.
* **`camus.comment.posted`**, **`camus.comment.decided`**: a comment of a visitor is new, or a decision about one was
  made on the editorial server. `data` (`CommentEvent`): `site`, `url`, `link`, `language` and `comment`
  (`VisitorComment`), as [*Setting up plugins*](#1-setting-up-plugins) says; a deleted comment comes without its name
  and text. The `id` of a new comment is the same however often it is told; each decision is an event of its own. The
  answer to `camus.comment.posted` may carry `verdict` (`spam` or `fits`) and `why` (500 bytes at most), which show
  beside the comment under **Comments**; Camus keeps the verdict of each plugin once, ten for a comment at most, and
  none on a reply of the editorial team.

[*Setting up plugins*](#1-setting-up-plugins) shows an event of each kind, with every case in which an event of a page
comes.

Events come **at least once**, one after the other, in the order in which things went live: the same event comes
again, with the same `id`, after an answer of 408, 425, 429 or 5xx, or when the plugin did not answer. The events of a
release come after the release is served everywhere; a plugin that was away hears of what went live in between as one
event. To an event of a page a plugin may answer `{"note": {"text", "link", "data"}}`, which Camus keeps on the page,
shows in its editor and sends with every later event and action of the page, or `{"forget": true}`; an empty answer
keeps the note there is.

A note may have a `state`: `done` (the page is there, `link` leads to it), `pending` (on its way), `todo` (the
editors are to do something themselves, such as fill in a form that `link` opens), `rejected` (the target refused
it, `text` says why) or `failed` (sending it failed, and trying again will not help). The overview of the channels
shows it; `todo`, `rejected` and `failed` are hints, and an answer to an event that brings one of them makes a task
for whoever published, which is done by itself once the note says otherwise. The audit records every note that
changed (`plugin.note`), without its text.

**A sheet.** Where the target takes pages through a form on its website alone, a plugin cannot hand the page over: a
person enters it there. A note's `sheet` is what they enter, field by field, in the order of the form:
`[{"label", "value", "kind", "help", "problem", "changed", "max", "write"}]`, `kind` `text` (the default), `long`
(several lines) or `file` (the address of a file to upload), `problem` what is wrong with the value (it is missing, not
among the choices of the form), `changed` whether it changed since the person last entered it, `max` the most
characters the form takes, and `write` an instruction for the AI service, where the form wants another text than the
page has ("An inviting text of three or four sentences for the event tips of the radio"). A plugin gives a value whole:
Camus has the service write the text `write` asks for from it, within `max`, and shortens a value longer than `max`,
with the service where the site uses it for its channels (`ai: [channels]`), else at the last word before the limit
with "…"; without the service an entry with `write` offers its value. Camus keeps that text beside the value as
`text`, with `text_by` (`written`, `shortened`, `cut`); a text the service wrote stays while the value, `max` and
`write` are the same, so the service is asked once for each text, and an action never waits for it. An editor may have
a text of the sheet revised in the editorial UI (improved, shortened, written anew as the channel asks, or as the editor
says): Camus keeps that as `revised`, with `revised_by`, before `text` and `value`, while the value and `max` stay the
same. Camus sets `text`, `text_by`, `revised` and `revised_by`, never the plugin. The plugin keeps telling a change of
the page by its own whole values. The editorial UI shows the sheet beside the note, each entry with the text to enter
and a button that copies it (a text other than the value marked, with the text of the page below; a text of several
lines with the menu of the AI service where the site uses it for its channels), the form behind `link`, and the
actions of the plugin for the page that fit as buttons (**Mark as entered**, say, which answers with the note that says
so). A note whose page is gone from the site stays in the overview of the channels, where a publisher drops it once it
is settled there.

**Proposals.** A note's `proposals` are values for fields of the page that the target gave back, such as the address
of the shop a ticket seller made for an event: `[{"field", "value", "label"}]`, `field` a field of the type of the page
(`ticket_url`), `label` what the editors read beside it ("The shop of the event"). The editor of the page shows each
beside the note, with **Take over**, where the type has the field, the page holds another value there, and it is not
one a translation shares with its original; a click puts the value into the form as if typed, to be saved, approved
and published as any change. Nothing goes into a page by itself. At most 10, each field once, a value of at most 2000
bytes; Camus drops the rest.

**Channels.** The editors send a page to a channel in its metadata, or every page of a folder in the metadata of the
folder (`<folder>/_meta/_folder.yaml`), under `channels`: `{<plugin>: {<field>: <value>}}` sends it with values,
`true` sends it, `false` does not. A page takes the choice of the nearest folder above it, and the values of all of
them where it gives none; a translation lies in a folder of its language and chooses for itself. A channel hears of
`camus.page.published` for a page it is sent from now on, of `…withdrawn` for one it no longer is, and of `…changed`
also when only the values of its fields changed; of pages of other types it hears nothing. An event that is over
(its end, or that of the last date of a series that ends) goes to no channel: a channel hears nothing of it, neither
when a folder full of past events sends its pages from now on, nor when it ends. A channel hears of a page again only
when it changes; after its program or its profile changed (other buttons that fit, other fields of its sheet), a
publisher of the site has it note every page anew with **Send again …** in the card **Channels** (`POST
/_camus/api/sites/{site}/channels/{plugin}/resend`): it hears of each page sent to it in the live release once more,
as `camus.page.changed`, with its note and who asked (`by`). A channel that hands pages over by itself (a webhook)
hands them over again.

**Feeds.** A channel with `"feed": true` is a target that fetches what is sent to it. The live servers that run the
plugin (`live: true`) serve the pages sent to it in the live release at `/-/channels/<plugin>.ics`, a calendar of
the events to come, and `/-/channels/<plugin>.jsonld`, a schema.org `ItemList` of every page sent, each item as
`jsonld` describes it (with the credit and license of its image) and the values of the fields of the channel as
`camus:channel`; on the host of the site, refreshed at most every 5 minutes, open to everybody (the pages are public).
The plugin itself is not asked: it hears of the pages as any channel does, and may note `done` on them. The dialog of
a folder and the overview of the channels show the addresses.

**Availability.** A channel that sells tickets names in `availability` one of its `functions`, which tells how it
stands with the tickets of a page sent to it. Camus calls it with the arguments `url` (the address of the page in the
site), `link` (its whole address), `type`, `title` and `channel` (the values of the fields of the channel for it), and
the plugin answers `{"sold_out": true}`, `{"left": 12}` (how many are left, where it tells it: as a rule only when few
are) or nothing (`null`), with a link to the shop in `url` where it likes; the answer stands for the `max_age` of the
function. A template asks for it with `.Env.Availability .Model`: a map with `sold_out`, `left` and `url`, or nothing,
where no channel the page is sent to tells anything. The views of an event in the built-in theme and in the themes of
the extensions show **Sold out** or **Only 12 tickets left** while it is not over; the field `sold_out` of the culture
extension stays for setting it by hand. Like a page that calls a function, a page that asks is rendered for each
request, and the live servers answer only where they run the plugin (`live: true`). The plugin knows the page by these
arguments alone: on the live servers there is no note.

### Actions

`ActionRequest`: `action`, `site` (with its settings), `user` (`id`, `name`), `params`, and for an action of a page the
`page` as it is live, with its note; a page that is not live comes with `url`, `type` and `title` alone
(`"live": false`), so that nothing goes out that nobody approved. `ActionResult`: `message` (translated where
`translations` has it), `link`, and for an action of a page `note` or `forget`. An action is not tried again.

An action of a page with `"by_note": true` fits only as the page stands at the plugin, such as one that says a page was
entered in a form, which fits while it is to be entered: the editor offers it only for a page whose note names it in
`actions` (`{"state": "todo", "actions": ["entered"]}`), and Camus refuses it for another (409, `"conflict": "note"`),
so that a button shown before the page changed there does nothing. An action without it is offered for every page of
its types. The line of the plugins at the top of the editor of a page and the section of its channels show the same
note, how it stands, its text, the link to the page out there and the sheet, with the actions that fit; both show anew
whatever an action answers.

### Views

`POST /v1alpha1/views/<name>` with a `ViewRequest`: `view`, `site` (with its settings), `user` (`id`, `name`),
`language` (of the UI of the person, for the texts the plugin writes itself), `params` (those of the link that led
there) and `card` (the dashboard asks for the card of the view). The answer, a `ViewResult`: `count` (the number a card
shows beside its title), `alert` (the number asks for something to be done) and `blocks`, drawn in their order:

| `kind` | its fields | drawn as |
|---|---|---|
| `heading` | `text` | a heading |
| `text` | `text` | a paragraph, its lines kept |
| `notice` | `text`, `tone` (`info`, the default, `success`, `warning`, `error`) | a box in the colors of its tone |
| `figures` | `figures`: `{label, value, detail}` | figures side by side, as on the statistics |
| `list` | `items`: `{text, detail, chip, link, buttons}` | a list, a chip and buttons at the end of each line |
| `table` | `columns` (their headings) and `rows`: `{cells: [{text, link}], buttons}` | a table, the buttons of a row in a last column |
| `links` | `links`: `{text, url \| view and params \| page}` | a line of links |
| `buttons` | `buttons`: `{text, action, params}` | a line of buttons |
| `form` | `action`, `values` | the fields of the action, filled with `values`, and a button that starts it (not on a card) |

A **link** (`link` of an item or a cell, an entry of `links`) leads to one of: `url`, an address with https or http,
opened in a tab of its own; `view`, a view of the plugin, asked for with `params` (at most 10, names of letters, digits,
`_` and `-`, values of at most 200 characters); `page`, the address of a page of the site (`/events/concert`), opened in
the editor. A **button** starts an action of the plugin of the context `view` or `site` with `params` as the values of
its fields: the UI asks the question of the action first, and opens its dialog where a required field is left empty;
`text` is its label (default: that of the action). The texts are text, never HTML; the UI translates those the
`translations` of the manifest have.

Camus checks every answer before the UI sees it, for the person who asked: it leaves out a block of a kind it does not
know (so a newer plugin works with an older Camus), a link to a view they may not open, to a page they may not see or
that is not there, to an address that is not of https or http, a button or a form of an action that is not there, that
is of the context `page`, or that they may not start, and the values of fields the action does not have. A card shows
at most 5 blocks, 5 lines of a list or a table, and no form; a card with neither blocks nor `count` is left out. A link
to a page reaches the UI as the resource path of the page, for the editor.

In Go, `Plugin.Views` answers them by their names:

```go
Views: map[string]func(context.Context, plugin.ViewRequest) (plugin.ViewResult, error){
	"spam": func(ctx context.Context, req plugin.ViewRequest) (plugin.ViewResult, error) {
		held := heldBack(ctx, req.Site.Name) // the comments it held back, from its store
		if req.Card {
			return plugin.ViewResult{Count: len(held), Alert: len(held) > 0}, nil
		}
		rows := []plugin.Row{}
		for _, comment := range held {
			rows = append(rows, plugin.Row{
				Cells:   []plugin.Cell{{Text: comment.Name}, {Text: comment.Text, Link: &plugin.Target{Page: comment.Page}}},
				Buttons: []plugin.Button{{Action: "release", Params: map[string]string{"id": comment.ID}}},
			})
		}
		return plugin.ViewResult{Blocks: []plugin.Block{
			{Kind: plugin.BlockFigures, Figures: []plugin.Figure{{Label: "Held back", Value: strconv.Itoa(len(held))}}},
			{Kind: plugin.BlockTable, Columns: []string{"Name", "Comment"}, Rows: rows},
		}}, nil
	},
},
```

### Functions

`FunctionRequest`: `function`, `site` (with its settings), `language` (of the page), and `args` (the maps of `dict`,
merged). `FunctionResult`: `value`, any JSON, and `max_age`, which for this answer takes the place of the `max_age` of
the function.

A page waits for a function at most `function_timeout` (default 2 seconds) and never fails because of a plugin. Camus
keeps an answer for every render that asks the same (the plugin, the function, the site and its settings, the
language, the arguments) for its `max_age` (default 60 seconds, at most a day); calls that ask the same at once make
one request. While the plugin fails, the answer before stands in for `stale` seconds (default as long as `max_age`;
`-1`: not at all). The `Cache-Control` of the page follows the answer.

### Routes

`RouteRequest`: `site` (with its settings), `method`, `path` below `/-/plugins/<plugin>` (`/until`), `query`,
`headers` (of the visitor's only `Accept`, `Accept-Language`, `Content-Type`, `Origin`, `Referer`) and `body` (base64,
at most 1 MiB; a larger one is answered 413 before it reaches the plugin). The longest path of the manifest the address
lies in takes the request; another method is answered 405.

`RouteResponse`: `status` (default 200), `headers` and `body` (base64). Of the headers only `Cache-Control` (default
`no-store`), `Content-Disposition`, `Content-Language`, `Content-Type`, `Location` (an address of the site, or `http(s)`
of another host) and `Retry-After` reach the visitor. Camus adds its own, and puts every answer in a sandbox
(`Content-Security-Policy: sandbox allow-forms`) but a picture other than SVG, sound, video, a font, `text/plain`,
`text/css`, `text/csv`, `text/calendar`, `application/json`, `application/pdf`, `application/octet-stream` and
`application/zip`: it runs no script at the address of the site, where that would act with the cookies of the visitor.
An answer of parts (`multipart/…`) is answered 502. A route that has a page to show sends the visitor to a page of the
site (`Location`).

### Checks

`CheckRequest`: `check` (its name), `site` (with its settings), and `pages`, at most 100 a request, as the events of
pages have them (`url`, `type`, `title`, `language`, `fields`, `meta`, `jsonld`), as they would go live. A release
with more pages makes more requests. `CheckResult`: `findings`, at most 100, each with `page` (its `url`; none for all
the pages of the request), `message` (at most 2000 bytes), `link` (where to read more; the UI shows only `http(s)`)
and `hold`. A check is asked again and again about the same pages (each dry run, each release): it changes nothing,
and what it keeps between two checks goes into its store. In Go, `Plugin.Checks` maps the name of a check to a
function.

### Schedules

A time comes as an event `camus.schedule` (see [*Events*](#events)); in Go, `Plugin.Schedules` maps the name of a
schedule to a function, which takes the event before `OnEvent` would. Where both days are given (`0 12 13 * FRI`),
either one will do, as in cron. A time that the clock skips when it goes forward (2:30 in a zone that goes from 2 to
3 that night) does not come that day.

### The store

The plugin asks Camus, at the address of `CAMUS_API`, with `Authorization: Bearer <its token>`:

| request | | answer |
|---|---|---|
| `GET /v1alpha1/store/{collection}/{key}` | a document | `Document` (`key`, `version`, `updated`, `data`), `ETag: "<version>"`; 404 if there is none |
| `PUT /v1alpha1/store/{collection}/{key}` | writes the body (a JSON object) as its `data`; `If-Match: "3"` only while it has the version 3, `If-None-Match: *` only where there is none | 200, or 201 where it is new, with the `Document` without its `data`; 412 if it is not as expected, 507 if the collection is full |
| `DELETE /v1alpha1/store/{collection}/{key}` | removes it; `If-Match` as above | 204; 404, 412 |
| `POST /v1alpha1/query/{collection}` | `Query`: `where` (conditions on indexes, all of which must hold: `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `in`, `prefix`), `key_prefix`, `order` (an index, `-` before it for the highest first; none: by key), `limit` (default 100, at most 1000), `cursor` | `QueryResult`: `documents`, and `cursor` where more follow |

A key is at most 256 bytes of text, written in the path with `/` as `%2F` or as it is. Errors: 400 (a collection the
manifest does not name, a body that is no object, a query by a field that is no index), 401 (no token or a wrong one),
403 (no right `store`), 503 (Camus does not know the manifest yet). An index of a document holds a text, a number or
true or false; a document whose field holds something else, or lacks it, is selected by no condition on it and comes
last in an order by it. In Go, `plugin.OpenStore()` reads `CAMUS_API` and the token and returns a `StoreClient` with
`Get`, `Put`, `PutIf`, `Create`, `Delete` and `Query`; `plugin.ErrNotFound` and `plugin.ErrConflict` are what 404 and
412 mean.

### Limits

| | |
|---|---|
| an answer of a plugin | 1 MiB of JSON (to a route: 12 MiB, its body at most 8 MiB; of the AI service 16 MiB) |
| the body of a request of a visitor | 1 MiB |
| a request to the plugin | `timeout` of its configuration (default 30 seconds); one of the AI service `ai.timeout` (default 5 minutes) |
| a page waits for a function | `function_timeout` (default 2 seconds) |
| requests to the routes of a plugin, per live server | `requests_per_minute` from one address (default 60), else 429; 32 at once, else 503 |
| events the plugin did not take | the last 100, under **Plugins** |
| a note | 32 KiB of JSON, else it is not kept; a `sheet` at most 100 entries, each value at most 8000 bytes, and the longest cut further until the note fits; `proposals` at most 10, each value at most 2000 bytes |
| a check | 100 pages a request; 100 findings an answer, each message at most 2000 bytes |
| the store | 20 collections, each at most 10,000 documents and 16 MiB; a document 64 KiB, a key 256 bytes; a query 1000 documents, and an answer at most 4 MiB |
| a view | 20 views a plugin; 100 blocks, 500 items or rows, 12 columns, 12 figures, 20 links, 10 buttons of a block, an item or a row; a text or a notice 2000 characters, any other text 300; a card 5 blocks and 5 lines |

## 8. In another language

A plugin is an HTTP server; any language that has one will do. What the package of Go does, a plugin in another
language does itself:

1. **Listen** where `CAMUS_PLUGIN_LISTEN` says: `unix:/path/to.sock` (remove a socket file a killed plugin left
   first) or a TCP address such as `:9301` or `127.0.0.1:9301`.
2. **Check the token**: `Authorization: Bearer <CAMUS_PLUGIN_TOKEN>`, compared in constant time; `401` without it.
3. **Answer JSON** (`Content-Type: application/json`) as `plugin/openapi.yaml` describes it, an error as
   `{"error": "…"}`; the bodies of routes in base64. Leave out what you have nothing for, and pass over a field of a
   request you do not know.
4. **End** on `SIGTERM`, within five seconds; and, when Camus started the program, once `CAMUS_PLUGIN_PARENT` is no
   longer the ID of its parent process, so that no plugin outlives a server that was killed.
5. **Log** lines of JSON with `level` and `msg` on stderr, if you like: the server keeps their level.

[`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py) does all of that in one file with the
standard library of Python, and answers as the plugin in Go does; a test of Camus starts each as the server does and
asks them the same. As `exec` it runs with `exec: ./plugin/examples/python/countdown.py` (it has a `#!` line and may
be run); in a container of its own with `CAMUS_PLUGIN_LISTEN=:9301`.

## 9. Good practice

* **Expect an event twice.** The `id` of an event stays the same when it comes again: keep what you did by it, or pass
  it on as the key that makes a second request none (`Idempotency-Key`, the caller reference of CloudFront).
* **Say whether to try again.** A setting that is missing, data that cannot be used: an error that will not go away is
  a 4xx (`plugin.Permanent` in Go), and an administrator sees it. A service that is down or busy: 5xx or 429, and Camus
  tries again for a day.
* **Secrets from the environment.** A token of an API comes through `pass_env` (from a Secret in Kubernetes), never as
  a setting: the settings of a site are in its definition, in Git and in the releases. Camus refuses an `env` whose name
  says it holds a secret. Never log a secret.
* **Be quick.** A page waits at most 2 seconds for a function: give your own requests a shorter timeout, answer from
  what you keep, and choose `max_age` and `stale` so that the pages need you seldom. A function never decides whether
  a page works: the template shows nothing in its place.
* **Routes are public.** Anybody can send anything to them, and they get no cookies: check what comes, ask for whatever
  proves somebody yourself (a signature of a webhook), and send visitors to a page of the site rather than answering
  HTML.
* **Approval and evidence.** What a function or a route gives is not approved and not kept. Where what visitors see
  must be approved and kept as evidence, show only what needs neither. A service of somebody else that a plugin asks
  is a third party, whose failure the pages survive.
* **Answer in the language.** A function gets the language of the page, a route `Accept-Language`, and the manifest
  has its `translations`.
* **Ask for what you need.** Every event, action, function and route in the manifest is a right an administrator
  grants (see [*Rights*](#rights)): name the types of the pages you follow rather than every type, and give an action
  to the role that needs it. A plugin updated to ask for more keeps what it had, and does what is new only once it is
  granted: say so in its notes for the release.
* **Version it.** Raise `version` with every release of the plugin; the Plugins view shows it. Pin the program with
  `sha256` where Camus starts it.

## 10. Shipping a plugin

**In the image of Camus**, started by the server: copy the program into the image and name it with `exec`, with its
checksum.

```dockerfile
FROM golang:1.26 AS countdown
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /out/countdown .

FROM ghcr.io/camus-cms/camus:<version>
COPY --from=countdown /out/countdown /countdown
```

```yaml
plugins:
  countdown:
    exec: /countdown
    sha256: 3f2a…           # sha256sum /out/countdown
    live: true
```

**As a sidecar**, in the pod of each server that runs it (the editorial server, and the live servers with
`live: true`):

```yaml
containers:
  - name: countdown
    image: registry.example.org/countdown:1.0.0
    env:
      - {name: CAMUS_PLUGIN_LISTEN, value: "127.0.0.1:9301"}
      - name: CAMUS_PLUGIN_TOKEN
        valueFrom: {secretKeyRef: {name: countdown, key: token}}
```

```yaml
plugins:
  countdown:
    url: http://localhost:9301
    token_env: COUNTDOWN_TOKEN   # the same Secret, in the environment of the Camus container
    live: true
```

**As a service** of its own: a deployment with a Service, `url: https://countdown.plugins.svc` and the token from
`token_file` or `token_env`. One service then answers the editorial server and all the live servers.

## 11. The examples

| example | shows |
|---|---|
| [`plugin/examples/countdown`](../plugin/examples/countdown/main.go) | the plugin of this document in Go: a setting, a function with an answer that holds until midnight, a route, an action, an event |
| [`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py) | the same in Python, the protocol by hand |
| [`cmd/camus-cloudflare`](../cmd/camus-cloudflare) | `camus.release.live` for a CDN, purging by address or by cache tag, actions of a site |
| [`cmd/camus-cloudfront`](../cmd/camus-cloudfront) | the same for CloudFront, the ID of the event as the caller reference |
| [`cmd/camus-jobwall`](../cmd/camus-jobwall) | the events of the pages of a type, notes, actions of a page, `Idempotency-Key` |
| [`cmd/camus-weather`](../cmd/camus-weather) | functions with `max_age` and `stale`, routes as a proxy that keeps the address of the visitor from a third party, a key of an API from the environment |
| [`cmd/camus-channel`](../cmd/camus-channel) | a channel by a profile: a sheet with actions of a page, a webhook signed with HMAC, the requests of a REST interface with values proposed for the page and the tickets left, a feed (see below) |

## 12. camus-channel: a place elsewhere as a channel

Most calendars of a region, ticket sellers and portals have no API a plugin could be written for once and for all.
`camus-channel` (in the image `/camus-channel`) makes any of them a channel by a **profile** in YAML, without code: the
server runs the program once for each place, each with its profile in `CHANNEL_PROFILE`. On Linux, where it runs in
its sandbox (see [*The sandbox*](#the-sandbox)), it reads the profile only where `sandbox.read` names it.

```yaml
plugins:
  radio:                                  # the name the sites use: plugins: {radio: {}}
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/radio.yaml}
    sandbox: {read: [/etc/camus/channels]}
  portal:
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/portal.yaml}
    sandbox: {read: [/etc/camus/channels]}
    pass_env: [PORTAL_SECRET]             # secret_env of the profile
    live: true                            # its profile has feed: true
```

A profile says what the place is (`title`, `description`, `translations`), which pages it takes (`page_types`, default
`event`), what the editors set for each page or folder (`fields`, as in a manifest), what a site sets once in its
dialog (`settings`, such as the contact a form asks for, the same for every page), whether the live servers serve a
feed of it (`feed`), and, by its `kind`, how the pages get there:

| kind | the place | what the plugin does |
|---|---|---|
| `form` | takes events through a form on its website alone | makes the sheet of the form for each page, notes it as **to do**, and offers **Mark as entered** and **Mark as taken out**, each where it fits |
| `webhook` | takes what is sent to an address of its own | POSTs each page published, changed or withdrawn there as JSON, signed |
| `api` | has a REST interface of its own, a ticket shop say | sends the requests the profile describes to put a page there, change it and take it out; notes where it is there, proposes values from the answer for the page, and tells how it stands with the tickets |
| `feed` | fetches what is sent to it | nothing more: the live servers serve the feed, the pages are noted as **in the feed** |

A form, a webhook or an api may have a feed as well (`feed: true`). The examples are in
[`cmd/camus-channel/examples`](../cmd/camus-channel/examples): a regional calendar with a form, a portal with a webhook,
a ticket shop at [pretix](https://pretix.eu) with an api, a city calendar that fetches.

**A form.** `form` is the address of the form, `sheet` its fields in its order, each with a `label` as the form names
it and a `value`, a template of Go (`text/template`) that makes the value from the page:

```yaml
kind: form
title: Event tips of the radio
form: https://radio.example/event-tips
fields:
  - name: category
    label: Category
    type: select
    options: [Concert, Theater, Market]
    suggest: What the event is above all   # for the AI service, where the site uses it for its channels
sheet:
  - {label: Title, value: "{{.LD.name}}", max: 80, required: true}
  - {label: Date, value: '{{date "02.01.2006" .LD.startDate}}', required: true}
  - {label: Time, value: '{{date "15:04" .LD.startDate}}'}
  - {label: Place, value: '{{get .LD "location.name"}}, {{get .LD "location.address.addressLocality"}}'}
  - {label: Category, value: "{{.Channel.category}}", map: {Concert: Music}, choices: [Music, Theater, Market]}
  - {label: Text, value: "{{plain .LD.description}}", kind: long, max: 1200}
  - {label: Image, value: '{{get .LD "image.contentUrl"}}', kind: file, help: Upload it in the field Image.}
```

A template sees `.Page` (the page as Camus sends it: `.Page.Title`, `.Page.Link`, `.Page.Fields.teaser`), `.LD` (what
schema.org says of it: `.LD.startDate`, `.LD.location.name`), `.Channel` (the values of the fields of the channel) and
`.Site` (`.Site.Title`, the settings as `.Site.Settings.contact_email`), and these functions:

| function | gives |
|---|---|
| `get .LD "location.address.postalCode"` | the value at a path of keys, `""` where there is none |
| `date "02.01.2006" .LD.startDate` | a date or time of schema.org in a layout of Go |
| `plain .Page.Fields.body` | Markdown as plain text: no marks, links as their text |
| `cut 200 .LD.description` | at most so many characters, shortened at a word, with "…" |
| `join ", " .Page.Fields.tags` | the values of a list, joined |
| `default "free" .Page.Fields.price` | the value, or the first where it is empty |
| ``match `\d{5}` .x`` | the first match of a regular expression of Go, or of its first group where it has one: the postal code of an address in one line |
| ``replace `\s+\d+\w?$` "" .x`` | every match replaced (`$1` for the first group): the street without its number |
| `json .Page.Title` | the value as JSON, `null` for none: for the body of a request (an api) |
| `slug 50 .Page.URL` | a name of small letters, digits and `-` of at most so many characters; a longer one ends in a part of its hash, so that it stays its own |
| `path .Channel.event` | the value as one part of an address, its `/` and `?` escaped |
| `pluck "available" .Answer.results` | the value at a key (a path of keys) of each object of a list |
| `where "closed" false .Answer.results` | the objects of a list whose value at a key is the one given |
| `total (pluck "left" .x)` | the sum of the numbers of a list; `""` where one of them is none (`null`, no limit) |
| `any (pluck "available" .x)` | whether one of the values of a list is true, a number other than 0, or a text |

A field of the sheet may be `required` (a page without a value is noted as **failed** until it has one), have a `max` in
characters (Camus shortens a longer value, with the AI service where the site uses it for its channels, else at a word,
and marks it: see *A sheet* above), a `write` (what the AI service writes for it from the value, such as a short
description that is not the whole text of the page), a `map` that turns a value into the words of the form, `choices`
(another value is marked), a `kind` (`long`, `file`) and a `help`. A field of the profile (`fields`) may have a
`suggest`, the instruction for the AI service that suggests its value for a page. Once a person entered the page there,
**Mark as entered** keeps a fingerprint of each value in the note; when the page changes later so that a value the form
holds is no longer right, the note asks again, the changed fields marked. A change that touches nothing the form holds
asks nothing. A page withdrawn after it was entered asks to take it out there (**Mark as taken out** drops the note);
one never entered is forgotten. **Mark as entered** is offered while there is something to enter (the page is new there,
or changed), **Mark as taken out** once something was entered; a page that misses a value the form needs offers nothing
to enter until it has it.

| how the page stands | state | text of the note | offered |
|---|---|---|---|
| sent, not entered yet | to do | Enter it in the form | Mark as entered |
| entered | there | Entered in the form | Mark as taken out |
| changed since, in what the form holds | to do | Changed since it was entered: enter the changes | Mark as entered, Mark as taken out |
| a value the form needs is missing | failed | Something the form needs is missing | Mark as taken out, where it was entered |
| no longer sent, or gone from the website, after it was entered | to do | No longer sent or gone from the website: take it out there | Mark as taken out |

**A webhook.** `url` is where the pages go (`https://`, or `http://` for a service beside the server), `secret_env` the
variable of the environment with the secret that signs them, `token_env` one with a token sent as `Authorization:
Bearer` (both optional; the configuration passes them on with `pass_env`). Each page goes there as

```json
{"id": "r-20261124-0930@…:demo:/events/advent-market", "type": "published", "time": "2026-11-24T09:30:12Z",
 "site": {"name": "demo", "title": "Lindenhain", "url": "https://example.org"},
 "page": {"url": "/events/advent-market", "link": "https://example.org/events/advent-market", "type": "event",
   "title": "Advent market", "language": "en"},
 "channel": {"category": "Market"},
 "jsonld": {"@type": "Event", "name": "Advent market", "startDate": "2026-12-05T14:00:00+01:00", "…": "…"}}
```

with the headers `X-Camus-Event` (`published`, `changed`, `withdrawn`), `X-Camus-Delivery` (the `id`, the same when it
comes again: Camus delivers at least once) and `X-Camus-Signature: t=<seconds>,sha256=<hex>`, the HMAC-SHA256 of
`<seconds>.<body>` with the secret. The place checks it so (`Verify` in the package of the plugin does the same in Go):

```python
import hashlib, hmac, time

def verify(secret: bytes, header: str, body: bytes, max_age=300) -> bool:
    parts = dict(p.split("=", 1) for p in header.split(","))
    if abs(time.time() - int(parts["t"])) > max_age:
        return False
    mac = hmac.new(secret, parts["t"].encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(mac, parts["sha256"])
```

An answer of 2xx takes it: the page is noted as **there**, or as the answer says where it is JSON with `state`
(`done`, `pending`, `rejected`), `message` and `url` (where the page is there). 429, 5xx and an error of the network
come again later; 401, 403 and 404 are noted as **failed** (the profile is wrong), another 4xx as **refused**, with the
`message` of the answer. A page withdrawn and taken is forgotten.

**An api.** `api` describes the interface of the place request by request; each value but `base` is a template, with
the functions above and, beside what a sheet sees, `.ID` (the ID of the page there) and `.Answer` (the JSON the place
answered):

```yaml
kind: api
title: Tickets at the shop
token_env: SHOP_TOKEN
api:
  base: https://shop.example/api/v1          # every request goes below its host
  headers: {Authorization: "Token {{.Token}}"}   # default with token_env: Authorization: Bearer
  id: '{{slug 50 .Page.URL}}'                # the ID of the page there, from the page
  create:   {method: POST,  url: /events/, body: '{"slug": {{json .ID}}, "name": {{json .Page.Title}}}'}
  update:   {method: PATCH, url: '/events/{{path .ID}}/', body: '{"name": {{json .Page.Title}}}'}
  withdraw: {method: DELETE, url: '/events/{{path .ID}}/'}
  answer:
    link: '{{.Answer.public_url}}'           # where the page is there
    state: '{{if .Answer.live}}done{{else}}todo{{end}}'
    text: '{{if not .Answer.live}}Not on sale yet{{end}}'
  propose:
    - {field: ticket_url, value: '{{.Answer.public_url}}', label: The shop of the event}
  availability:
    url: '/events/{{path .ID}}/availability/'
    sold_out: '{{not .Answer.available}}'
    left: '{{.Answer.left}}'
    few: 20                                  # tells how many are left from 20 down
    max_age: 60
```

`base` is where the interface is (`https://`, or `http://` for a service beside the server); the address of each request
is a path below it or a whole address on its host, so that nothing the editors enter sends a request, or the token,
elsewhere. `headers` go with each request, `.Token` being the token of `token_env` there alone. `id` makes the ID of the
page there from the page; it may use the address, the link, the type, the title and the language of the page, the
values of the channel and the settings of the site, since the live servers know no more of a page when they ask for the
availability. A request has a `method` (default `POST` for `create`, `PATCH` for `update`, `DELETE` for `withdraw`), a
`url` and a `body` (JSON; a body that is no JSON fails the note). Camus keeps the ID in the note (`data.id`):

* a page published or changed that is there (an ID in its note) is changed with `update`; where the place answers 404
  or 410, it is put there again with `create`. One that is not is put there with `create`; where the place refuses that
  (another 4xx), the note says why. A page changes and takes out only what it put there itself, by the ID in its note:
  what is there by the ID that `id` makes of it may be another page's (`slug` makes the same of `/events-spring` as of
  `/events/spring`), whose editors may be others. A profile without `update` sends `create` for every change.
* a page withdrawn is taken out with `withdraw`, by the ID in its note; one without, where the request names `.ID`, put
  nothing there. The note goes once the place takes it, or answers 404 or 410. A profile without `withdraw` keeps what
  was sent.
* an answer of 2xx takes the page: `answer.id` reads the ID the place gave it (default: the one it was sent with),
  `answer.link` where it is there, `answer.state` how it stands (`done`, the default, `pending`, `todo`, `rejected`),
  `answer.text` what the note says (default **Sent**); `propose` makes the values proposed for the page (see
  *Proposals*), an empty one proposing nothing. 429, 5xx and an error of the network come again later; 401, 403 and 404
  are noted as **failed**, another 4xx as **refused**, with the `message`, `detail` or `error` of the answer.
* `availability` makes the plugin a channel that tells how it stands with the tickets (see *Availability*; run it with
  `live: true`): a request (`method` default `GET`) whose answer `sold_out` (`true` where none are left) and `left` (a
  number, `""` where the place does not say) read; `left` is told from `few` down (0: always), `link` may give the
  address of the shop. A page the place does not know (404) tells nothing.

The example [`pretix.yaml`](../cmd/camus-channel/examples/pretix.yaml) makes each event an event of a pretix shop: a
copy of a template event that holds the products, quotas and prices (pretix makes no event that sells from its interface
alone), named in the field **Template event** of the channel, of the organizer the site sets; title, time and venue
follow the page. The shop is noted **to do** until somebody switches it live in pretix, its address is proposed for the
field `ticket_url`, and the tickets left come from the quotas that count for the event. A withdrawn event goes offline
in the shop, since one with orders cannot be deleted there.

**A feed.** `kind: feed` (or `feed: true` beside another kind): run the plugin with `live: true`, and give the place
the addresses the dialog of the folder shows, `https://<site>/-/channels/<name>.ics` or `.jsonld` (see *Feeds*
above).
