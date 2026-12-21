---
name: camus-plugin
description: >-
  Writes, tries and ships a plugin for the Camus CMS: a program of its own, in any language, that Camus talks to over
  HTTP/JSON (CloudEvents for events), started by Camus (exec, sandboxed on Linux), as a sidecar or as a remote service.
  Use it when someone wants a plugin for Camus or to connect Camus to another system (a CDN, a job board, a CRM, a
  calendar, a ticket shop), a Camus webhook or something that reacts when a release goes live, a function for
  templates that shows live data, a route that answers visitors, a button in the editorial UI, a check before
  publishing that can hold a release, a scheduled job, a store for the plugin's state, a channel editors send pages
  to, or an AI provider for Camus. Covers the manifest, the rights an administrator grants, the Go package
  github.com/camus-cms/camus/plugin, the protocol for other languages, camus.yaml and the settings of a site.
---

# Writing a plugin for Camus

A plugin is a program of its own that Camus calls over HTTP with JSON. The protocol is `camus.plugin/v1alpha1` and may
still change between versions of Camus: build against the version the person runs. [PLUGINS.md][plugins] is the
reference; read the section this skill links when you need the details.

**Plugin, extension or theme?** A theme changes the look of a site, an extension brings page types, content elements
and their views; both are files that go live with a release and run no code ([Pages, themes and
extensions][concepts]). Write a plugin only for what needs a program: another system, an answer at the moment of a
request, a reaction to a release, a check before one, work at times, a language model. A theme shows what a plugin's
function answers (`.Env.Plugin`).

## What a plugin can do, and the right each needs

Camus hands a plugin only what an administrator granted it, one right at a time; the rights follow from the manifest
([Rights][rights]). Ask for no more than the task needs.

| to | manifest | in Go | right |
|---|---|---|---|
| hear that a release went live (paths, cache tags) | `events`: `camus.release.live` | `OnEvent` | `release` |
| follow the public pages of some types, note on them | `events`: `camus.page.published`, `.changed`, `.withdrawn` with `page_types` | `OnPage` | `pages` |
| take the entries of forms (personal data) | `events`: `camus.form.entry` | `OnEvent` | `forms` |
| hear of the comments of the visitors, refuse spam (personal data) | `events`: `camus.comment.posted`, `.decided` | `OnComment`, answering `Verdict` | `comments` |
| be a channel the editors send pages to | `channel` | `OnPage` | `channel` (scopes `feed`, `availability`) |
| offer buttons in the editorial UI | `actions` with `role` | `Actions` | `actions` (per role) |
| show pages of its own and dashboard cards, as data Camus draws | `views` with `role`, `card` | `Views` | `views` (per role) |
| give templates a value at render time | `functions` | `Functions` | `functions` |
| answer visitors below `/-/plugins/<name>/` | `routes` | `OnRoute` | `routes` |
| hold a release with findings | `checks` | `Checks` | `checks` |
| work at times (cron) | `schedules` | `Schedules` | `schedules` |
| keep documents of its own | `store` | `plugin.OpenStore()` | `store` |
| reach hosts on the internet | `network`: `api.example.com`, `*.example.com`, `host:8443` | `plugin.HostOf(baseURL)` | `network` (the hosts) |
| answer the AI service | `ai` | `AIComplete`, `AIStream` | none: `ai.plugin` or `ai.functions` names it |

Events, actions, views, checks, schedules, the store and the AI service are the editorial server's. Functions and routes
run on the live servers when the configuration says `live: true`; the editorial preview calls functions too, but has no
routes. A plugin cannot change content, see drafts, act as a person, run code in an editor's browser or know a signed-in
visitor ([What a plugin can do][can-do]).

## The shape of a plugin

It answers these requests, each with `Authorization: Bearer <token>` ([The protocol][protocol]):
`GET /v1alpha1/manifest` (every minute), `GET /v1alpha1/health`, `POST /v1alpha1/events` (a CloudEvent),
`POST /v1alpha1/actions/{id}`, `POST /v1alpha1/views/{name}`, `POST /v1alpha1/functions/{name}`,
`POST /v1alpha1/routes`, `POST /v1alpha1/checks/{name}`, `POST /v1alpha1/ai/complete` and `POST /v1alpha1/ai/stream`,
as far as its manifest names them.

**The manifest** ([fields and name rules][manifest]) needs `api` (`camus.plugin/v1alpha1`), `id` and `title`; it may
have `version`, `description`, `settings`, `events`, `channel`, `actions`, `views`, `functions`, `routes`, `checks`,
`schedules`, `store`, `network`, `ai` and `translations`. Camus refuses one with another `api`, without `id` or
`title`, with a name that breaks the rules, a field, action, view or check without `label`, an action without
`context` (`site`, `page` or `view`), or a `select` without `options`; the **Plugins** view and the server log say why.

**Views** ([Views and cards][views]) describe a page as blocks, never HTML: `heading`, `text`, `notice` (`tone`),
`figures`, `list` (`items`), `table` (`columns`, `rows`), `links`, `buttons` and `form` (an action with its `values`).
A link leads to `url` (https or http), to another `view` with `params`, or to a `page` of the site; a button starts an
action of the context `view` or `site`. Camus drops what a person may not open or start, and a card (`req.Card`)
shows at most 5 blocks and `count`.

**Settings per site** are fields: `name` (`^[a-z][a-z0-9_]{0,63}$`), `label`, `help`, `type` (`text`, `textarea`,
`boolean` as `"true"`/`"false"`, `select` with `options`), `required`, `default`. A site sets them in its definition in
the site store, under the name the server's configuration gives the plugin (not its `id`):

```yaml
# /site-store/<site>.yaml; in the editorial UI: Sites, the dialog of the site, Plugins
plugins:
  hello: {greeting: Welcome}
```

They come as texts in `site.settings` with every event, action, function call and route request. A `default` only
fills the field in that dialog: fall back in code. Settings lie in Git and in the releases: never a secret.

## Write it in Go

The package is a module of its own that needs only the standard library and Go 1.22:

```bash
mkdir hello && cd hello
go mod init example.org/hello
go get github.com/camus-cms/camus/plugin@latest
```

A complete plugin with a setting, a function, an action and an event:

```go
// Command hello is a minimal plugin for Camus: a setting, a function for templates, an action and an event.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/camus-cms/camus/plugin"
)

var logger = slog.New(slog.NewJSONHandler(os.Stderr, nil)) // the server keeps level and attributes

func main() { plugin.Serve(newPlugin()) }

func newPlugin() *plugin.Plugin {
	return &plugin.Plugin{
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "hello", Version: "0.1.0", Title: "Hello",
			Description: "Greets the visitors of a site.",
			Settings:    []plugin.Field{{Name: "greeting", Label: "Greeting", Default: "Hello"}},
			Events:      []plugin.Subscription{{Type: plugin.EventReleaseLive}}, // right: release
			Functions:   []plugin.Function{{Name: "greet", MaxAge: 300}},        // right: functions
			Actions: []plugin.Action{{ID: "try", Context: plugin.ContextSite, Label: "Try the greeting", // right: actions
				Role: plugin.RoleEditor, Params: []plugin.Field{{Name: "name", Label: "Name", Required: true}}}},
			Translations: map[string]map[string]string{"de": {"Greeting": "Gruß", "Try the greeting": "Gruß ausprobieren",
				"Name": "Name", "Greets the visitors of a site.": "Begrüßt die Besucher einer Site."}},
		},
		Log: logger,
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			"greet": func(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				name := req.Arg("name")
				if name == "" {
					return plugin.FunctionResult{}, plugin.Permanent(errors.New("name is missing")) // 422
				}
				return plugin.FunctionResult{Value: map[string]any{"text": greeting(req.Site) + ", " + name}}, nil
			},
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"try": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: greeting(req.Site) + ", " + req.Params["name"]}, nil
			},
		},
		OnEvent: func(ctx context.Context, event plugin.Event) error {
			var live plugin.ReleaseLive
			if err := event.Decode(&live); err != nil {
				return err // already Permanent: not sent again
			}
			for _, changed := range live.Sites {
				logger.InfoContext(ctx, "went live", "event", event.ID, "site", changed.Name, "paths", len(changed.Paths))
			}
			return nil // taken; another error: sent again later
		},
	}
}

// greeting is the setting of the site; a default in the manifest only fills the field in the UI.
func greeting(site plugin.Site) string { return cmp.Or(site.Settings["greeting"], "Hello") }
```

A template of the site's theme calls the function, and shows nothing where there is no answer:

```html
{{ with .Env.Plugin "hello" "greet" (dict "name" .Model.Title) }}<p>{{ .text }}</p>{{ end }}
```

An error means: `nil` is taken; `plugin.Permanent(err)` answers 422 (an event is not sent again but kept for an
administrator, a function call gets nothing for its `max_age`, an action shows the error); any other error answers 503
(an event comes again later, a function's previous answer stands in for `stale`). `plugin.Serve` listens where
`CAMUS_PLUGIN_LISTEN` says (`unix:/path` or a TCP address, default `:8080`), checks `CAMUS_PLUGIN_TOKEN`, and ends on
SIGTERM or when the server that started it is gone.

Following pages and checking them before a release (the first lines go into the `plugin.Manifest`, the handlers into
the `plugin.Plugin`; `post` and `remove` stand for your code):

```go
types := []string{"job"} // right: pages, for these types
Events: []plugin.Subscription{{Type: plugin.EventPagePublished, PageTypes: types},
	{Type: plugin.EventPageChanged, PageTypes: types}, {Type: plugin.EventPageWithdrawn, PageTypes: types}},
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, remove(ctx, page.Page.Note) // Note.Data["id"]: what to remove
	}
	link, id, err := post(ctx, event.ID, page.Site.Resolve(page.Page.Text("apply_url"))) // ID: idempotency key
	if err != nil {
		return plugin.EventReply{}, err // sent again later; plugin.Permanent(err): never
	}
	return plugin.EventReply{Note: &plugin.Note{State: plugin.StateDone, Text: "Posted", Link: link,
		Data: map[string]string{"id": id}}}, nil // the editor of the page shows the note
},

Checks: []plugin.Check{{Name: "todo", Label: "No TODO in titles", PageTypes: []string{"page"}}}, // right: checks
Checks: map[string]func(context.Context, plugin.CheckRequest) (plugin.CheckResult, error){
	"todo": func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResult, error) {
		var result plugin.CheckResult
		for _, page := range req.Pages { // at most 100 a request, as they would go live
			if strings.Contains(page.Title, "TODO") {
				result.Findings = append(result.Findings, plugin.Finding{Page: page.URL,
					Message: "The title still says TODO.", Hold: true}) // Hold false: a hint
			}
		}
		return result, nil // an error or a timeout holds the release as well
	},
},
```

For the rest, read the docs and `go doc -all github.com/camus-cms/camus/plugin`: routes (`OnRoute`, bodies as bytes,
[Functions and routes on the live servers][live]), schedules (`Schedules`, [Times][times]), the store
(`plugin.OpenStore()` with `Get`, `Put`, `PutIf`, `Create`, `Delete`, `Query`; [The store][store]), channels with
sheets, proposals, feeds and availability ([Events][events]), and AI providers (`AI: &plugin.AIProvider{…}`,
`AIComplete`, `AIStream`; [AI.md][ai] and [`cmd/camus-ai-openai`][openai]).

## Write it in another language

The plugin is an HTTP server ([In another language][other]). Listen where `CAMUS_PLUGIN_LISTEN` says (`unix:/path`,
removing a stale socket file first, or a TCP address). Answer 401 unless `Authorization` is `Bearer` and the value of
`CAMUS_PLUGIN_TOKEN`, compared in constant time. Answer JSON as [`plugin/openapi.yaml`][openapi] describes (generate
the types from it): an error as `{"error": "…"}`, route bodies in base64, unknown fields of a request passed over. End
on SIGTERM within five seconds, and once the parent process is no longer `CAMUS_PLUGIN_PARENT`. Log JSON lines with
`level` and `msg` on stderr. [`countdown.py`][python] does all of it with Python's standard library alone.

## Try it

The `camus` command has no subcommand for plugins: try one by hand, in tests, then with a Camus server ([Trying a
plugin][trying]).

```bash
go build -o hello .
CAMUS_PLUGIN_LISTEN=127.0.0.1:9301 CAMUS_PLUGIN_TOKEN=dev ./hello &
T='Authorization: Bearer dev'; P=http://127.0.0.1:9301/v1alpha1
curl -H "$T" $P/manifest                                    # without the token: 401
curl -H "$T" -d '{"function":"greet","site":{"name":"demo","settings":{"greeting":"Hi"}},"language":"en",
  "args":{"name":"Ada"}}' $P/functions/greet                # {"value":{"text":"Hi, Ada"}}
curl -H "$T" -d '{"action":"try","site":{"name":"demo"},"user":{"id":"ada"},"params":{"name":"Ada"}}' $P/actions/try
curl -H "$T" -H 'Content-Type: application/cloudevents+json' -d '{"specversion":"1.0","id":"e1","source":"camus",
  "type":"camus.release.live","time":"2026-11-20T09:30:00Z","datacontenttype":"application/json",
  "data":{"release":"r-1","at":"2026-11-20T09:30:00Z","sites":[{"name":"demo","tag":"camus-site-demo",
  "settings":{},"paths":["/"]}]}}' $P/events                # 204
```

In Go tests, serve `newPlugin().Handler("secret")` with `httptest.NewServer` and post to the `plugin.Path…`
constants (`plugin.PathFunctions + "greet"`) with that token.

With a Camus server (`camus -config camus.yaml`; an editorial server with `live.listen` runs a live server beside it),
let it reach the plugin you run by hand, so that you rebuild it without restarting the server:

```yaml
# camus.yaml
plugins:
  hello:                          # the name sites use: ^[a-z][a-z0-9-]{0,39}$
    url: http://127.0.0.1:9301    # or exec: ./hello (from the server's working directory, without arguments)
    token_env: HELLO_TOKEN        # url only: start the server with HELLO_TOKEN=dev
    live: true                    # the live servers call its functions and routes
    rights: [release, actions, functions]   # granted ahead; else an administrator grants them under Plugins
```

Then add `plugins: {hello: {…}}` to the site's definition. **Plugins** in the editorial UI shows whether the plugin
answers and why not, its version, its rights (**Grant**, **Take away**; as an administrator also
`PUT /_camus/api/plugins/<name>/rights/<right>`) and the events it did not take (**Send again**, **Discard**). What is
not granted, Camus does not use (no events, no buttons, nothing from a function, 404 from a route), and the log says
so. The preview shows a function's answer at once, the live servers after the next publish; routes answer on the live
server alone, at `/-/plugins/<name>/…` of a host of the site. Checks run in the dry run of the publish dialog. What an
`exec` plugin writes on stdout and stderr is in the server log.

## Rules

* **Rights.** Name the page types you follow or check rather than every type; give an action the lowest role that
  needs it (`editor`, `publisher`, `admin`). An update that asks for more does the new part only once an administrator
  grants it: say so in the release notes.
* **Sandbox.** As `exec` on Linux the program reads only the system, its own file and `sandbox.read`; writes only in
  its `HOME`/`TMPDIR` and `sandbox.write`; runs nothing it wrote; reaches no other process; opens no TCP port to listen
  at. Files beside the program (a Python package, data) need `sandbox.read`: document them. macOS has no sandbox: test
  on Linux before you ship ([The sandbox][sandbox]).
* **Network.** Name every host the program reaches in `network` (the host of a configurable base address with
  `plugin.HostOf`). In its sandbox it reaches the network only through the proxy of Camus (`HTTP_PROXY`,
  `HTTPS_PROXY`, `CAMUS_PLUGIN_PROXY`), the hosts granted only on the internet; a host in the network of the server
  (Ollama on localhost, the metadata service of a cloud) needs `sandbox.network` in the configuration: document it. Use
  an HTTP client that honors the proxy; in Go, `http.DefaultTransport` or `plugin.Proxy` ([The network][network]).
* **Events come at least once,** in order: the same `id` again after 408, 425, 429, 5xx or no answer (after 1, 2, 4 …
  minutes, at most an hour apart, for a day); any other 4xx is never sent again. Keep what you did by the event ID, or
  pass it on as an idempotency key ([Delivery][delivery]).
* **Be quick.** A page waits for a function at most `function_timeout` (2 s): give your own requests a shorter
  timeout, answer from what you keep, choose `max_age` (default 60, at most 86400) and `stale` (-1: never). Other
  requests have `timeout` (30 s; the AI service `ai.timeout`, 5 min). Keep to the [limits][limits]: 1 MiB of JSON per
  answer, a note 32 KiB, 100 pages and 100 findings per check.
* **Secrets** come from the environment: `pass_env` for `exec` (Camus refuses an `env` whose name says it holds a
  secret), the container's own for a sidecar or a service. Never put one in a setting; never log a token, a key or
  the personal data of form entries.
* **Translations.** Write the texts of the manifest, action messages and finding messages in English, with
  `translations` (language, English text, translation). A function gets the page's `language`, a route
  `Accept-Language`.
* **Not part of a release.** What a function or a route gives is not approved, not kept, not on the audit server, and
  a page that calls a function is rendered for each request: show only what needs neither approval nor a record (the
  weather, the seats left), never prices or terms ([Not part of the release][release]).
* **Routes are public.** They get no cookies, only the headers `Accept`, `Accept-Language`, `Content-Type`, `Origin`
  and `Referer` and those the route names in `headers` (up to ten; never `Cookie`, `Authorization`, `Forwarded` or
  `X-Forwarded-*`): a webhook's route names its signature (`"headers": ["Stripe-Signature"]`) and verifies it against
  the body. HTML answers are sandboxed (no scripts): send visitors to a page of the site with `Location`.
* **Checks change nothing** and see the same pages again and again: keep state in the store.

## Ship it

* **In the Camus image:** build the program (`CGO_ENABLED=0` for Go), copy it into an image built on
  `ghcr.io/camus-cms/camus:<version>`, and name it with `exec: /hello` and `sha256: <its sha256sum>`.
* **As a sidecar** beside each server that runs it (the editorial server, the live servers with `live: true`): it sets
  `CAMUS_PLUGIN_LISTEN=127.0.0.1:9301` and `CAMUS_PLUGIN_TOKEN` from a Secret; Camus has `url:` and the same token
  through `token_env` or `token_file`. **As a service:** `url: https://…`, one for all servers. Either one that uses
  the store sets `CAMUS_API` to `https://<editorial server>/_camus/plugin-api/<name>`.
* The catalog does not install plugins. Ship a README that names the program or image, the `env` and `pass_env` it
  reads, its `sandbox.read` and `write` paths, whether it needs `live: true`, its settings, and the rights it asks for
  and why ([Shipping a plugin][shipping], [the examples][examples]). Raise `version` with every release.

## Checklist

- [ ] A plugin is the right tool, not a theme or an extension.
- [ ] The manifest has `api`, `id`, `title`, `version`, a `label` on every field, action and check, and translations.
- [ ] It asks only for the events, page types, roles, functions and routes it needs.
- [ ] `plugin.Permanent` (a 4xx) only where trying again cannot help; events are idempotent by their ID.
- [ ] Settings are read with a fallback; secrets come from the environment and reach no log.
- [ ] Functions answer within 2 s, templates call them with `with`; routes check what proves the sender.
- [ ] Tried by hand with curl, in a test with `Handler`, and with a Camus server: Plugins shows it ready and granted.
- [ ] Shipped with `sha256` (exec) or a token (url), and a README of its configuration, settings and rights.

[plugins]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md
[concepts]: https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#pages-themes-and-extensions
[rights]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#rights
[can-do]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#3-what-a-plugin-can-do
[protocol]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#7-the-protocol
[manifest]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#the-manifest
[views]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#views-and-cards
[live]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#functions-and-routes-on-the-live-servers
[times]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#times
[store]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#the-store
[events]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#events
[ai]: https://github.com/camus-cms/camus/blob/main/docs/AI.md
[openai]: https://github.com/camus-cms/camus/tree/main/cmd/camus-ai-openai
[other]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#8-in-another-language
[openapi]: https://github.com/camus-cms/camus/blob/main/plugin/openapi.yaml
[python]: https://github.com/camus-cms/camus/blob/main/plugin/examples/python/countdown.py
[trying]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#6-trying-a-plugin
[sandbox]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#the-sandbox
[network]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#the-network
[delivery]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#delivery
[limits]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#limits
[release]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#not-part-of-the-release
[shipping]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#10-shipping-a-plugin
[examples]: https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md#11-the-examples
