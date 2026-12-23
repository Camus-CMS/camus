# <picture><source media="(prefers-color-scheme: dark)" srcset="docs/logo/camus-mark-dark.svg"><img src="docs/logo/camus-mark-light.svg" alt="" height="26"></picture> Camus

**English** · [Deutsch](README.de.md)

**Edit in the page. Publish like a commit. Go back to any day.**

Camus is a content management system in a single Go program. Editors click into the real page and type, with drafts,
approvals and several languages. Every page is a file and every publish a release, addressed by the hash of its content
like a commit: compare any two, roll back in one step, and see the site exactly as visitors saw it on any day. The live
servers keep no state and scale out, and search, visitor statistics without cookies, newsletters and visitor accounts
come built in.

![A post of the Camus Journal in the editorial UI: the form on the left, the preview on the
right](docs/readme/editor.webp)

## Why Camus

* **Nothing gets lost, everything can go back.** Every page is a YAML file, every publish a release addressed by the
  hash of its content. Publish a part, try it as a dry run first, roll back in one step; the audit server shows what
  was live at any time, with the theme of that time.
* **Editors work where they read.** They click into the headline of the real page and type. Content elements, drafts
  that merge with what others saved, workspaces, the four-eyes approval, tasks, and AI assistance that saves nothing on
  its own; the UI in English and German, further languages as packs, and a handbook that goes through it task by task.
* **Running it stays simple.** One program in three modes: editorial, live and audit. The content lies in a directory
  or a database, the releases on a volume or in S3, Azure Blob Storage or Google Cloud Storage; Kubernetes,
  OpenTelemetry and a Grafana dashboard. Search and visitor statistics are built in, without a search server and
  without a cookie.
* **What a site needs is in it.** Many sites and languages on one installation, themes and extensions (signed
  packages from a catalog), events with a calendar, feeds and podcasts, sign-in through OpenID Connect and with
  passkeys, protected pages, visitor accounts, e-mail subscriptions.
* **Made for those who must show what they published.** A four-eyes approval that Camus enforces: nobody approves a
  release they submitted or wrote a change of, and Camus records who wrote what. An audit log keeps every change,
  sign-in and publish, and any past day can be shown as visitors saw it.
* **Safe by how it is built.** The live servers serve finished releases from memory, without a backend or a database.
  Plugins run as programs of their own, and Camus hands each only what an administrator granted it. On Linux, a sandbox
  also confines the plugins Camus starts itself, as far as the kernel and the container allow (see [*The
  sandbox*](docs/PLUGINS.md#the-sandbox)). Packages are signed, and editors can sign in with passkeys and a second
  factor.
* **Open, and in your hands.** Apache-2.0 for everything, with no license that counts servers, sites or users, and
  content in YAML files that can be read and moved without Camus. AI assistance runs with Ollama on a machine of your
  own if you like, so the texts stay in the house; an MCP server lets agents work with the rights of an account.
* **Accessible from the start.** The editorial UI and the themes are made for WCAG 2.1 AA and checked with axe-core, and
  every page is checked for barriers in the editor and when it is published.

![Editing directly in the page: the post as visitors see it, with the bar of the editor at the
bottom](docs/readme/in-page.webp)

## Try it

With Docker, in one command:

```sh
docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8081:8081 ghcr.io/camus-cms/camus-demo
```

Then open the editorial UI at http://localhost:8080/ and the demo site at http://demo.localtest.me:8080/, where the
editorial server shows it as it is being edited. Publish under **Changes**, and http://demo.localtest.me:8081/ shows it
as visitors see it: the live server, which runs beside the editorial server in the same process (see [*One
process*](docs/OPERATIONS.md#one-process)). The demo starts in development mode: no sign-in, every request to the
editorial server is the user `dev` with every role, and the `127.0.0.1` of the command keeps the ports to your machine
(see [*Login and users*](docs/SETUP.md#login-and-users)). What you change goes with the container; `-v camus-demo:/data`
keeps it.

Or from the source, with Go 1.26.4 or newer, at the same addresses and in the same mode:

```sh
git clone https://github.com/camus-cms/camus.git && cd camus
go run ./cmd/camus -config configs/camus.yaml
```

`docker build --target demo -t camus-demo .` builds the image of the first way from the source.

For a site of your own, the image without the demo starts empty, signs its editors in and keeps everything in `/data`:
`docker run -p 8080:8080 -v camus:/data ghcr.io/camus-cms/camus`, then http://localhost:8080/ leads to its setup (see
[*An image without a configuration*](docs/OPERATIONS.md#an-image-without-a-configuration)). Render, Fly.io and Railway
run it in a variant of their own, with the files of [*Platforms*](docs/OPERATIONS.md#platforms). On Cloud Run and
Azure Container Apps it sleeps while nobody visits, with everything in a bucket, and costs next to nothing; on Fly.io
a script stops its machine (see [*Scaled to zero*](docs/OPERATIONS.md#scaled-to-zero)):

[![Run on Google Cloud][run-button]][run-deploy] [![Deploy to Azure][azure-button]][azure-deploy]

[run-button]: https://deploy.cloud.run/button.svg
[run-deploy]: https://deploy.cloud.run/?git_repo=https://github.com/camus-cms/camus.git
[azure-button]: https://aka.ms/deploytoazurebutton
[azure-deploy]:
https://portal.azure.com/#create/Microsoft.Template/uri/https%3A%2F%2Fraw.githubusercontent.com%2Fcamus-cms%2Fcamus%2Fmain%2Fdeploy%2Fazure%2Fazuredeploy.json

Eight demo sites run on the same server, each one a different kind of organization (`*.localtest.me` leads to
127.0.0.1, so the addresses work without any setup; behind a router that blocks such answers, a FRITZ!Box say, the names
go into `/etc/hosts`):

| Site | What it shows | Address |
|---|---|---|
| `demo` | a tour of Camus in fourteen stations, and events that show the forecast of the weather plugin (in the image) | http://demo.localtest.me:8080/ |
| `blog` | the Camus Journal: 137 posts on how Camus came about, and fifteen IT events, with the theme Aurora | http://blog.localtest.me:8080/ |
| `kulturkreis` | the program, archive and working groups of a cultural association (extension `culture`) | http://kulturkreis.localtest.me:8080/ |
| `rundschau` | a daily newspaper with its sections (`newspaper`) | http://rundschau.localtest.me:8080/ |
| `handbook` | the editorial handbook as a documentation, in English and German (`docs`) | http://handbook.localtest.me:8080/ |
| `fachtag` | a conference of two days with its program, speakers and tracks, in English and German (`conference`) | http://fachtag.localtest.me:8080/ |
| `lindenhain` | the services of a town from A to Z, its offices and life events (`civic`) | http://lindenhain.localtest.me:8080/ |
| `hoerweite` | a podcast with its episodes, chapters and voices, and its feed for podcast apps (`podcast`) | http://hoerweite.localtest.me:8080/ |

## Documentation

For editors, **[the editorial handbook](docs/HANDBOOK.md)** ([PDF](docs/HANDBOOK.pdf)) goes through the editorial UI
task by task. For administrators:

* **[SETUP.md](docs/SETUP.md):** how the editors sign in (built in, through Google, Keycloak and other services, with a
  second factor and passkeys), their accounts, roles and groups, the e-mails they get, the sites, and content in
  several languages.
* **[SITES.md](docs/SITES.md):** what the sites give their visitors: protected pages, visitor accounts, e-mail
  subscriptions, events, the search, visitor statistics, search engines, feeds and podcasts.
* **[EDITORIAL.md](docs/EDITORIAL.md):** the editorial UI view by view, its languages and the language packs, editing in
  the page.
* **[AI.md](docs/AI.md):** AI assistance through a plugin, with Ollama on your own machine or a service in the cloud,
  and Merope, the help assistant.
* **[OPERATIONS.md](docs/OPERATIONS.md):** build, deployment (Docker, Kubernetes, the Helm chart, an image for AWS,
  HTTPS, object storage, active/passive) and observability.
* **[API.md](docs/API.md):** the API of the editorial server by example, as commands.

For developers:

* **[CONCEPTS.md](docs/CONCEPTS.md):** how Camus works inside: the request pipeline, pages, metadata and types, themes
  and extensions, media, publishing and releases, security.
* **[PLUGINS.md](docs/PLUGINS.md):** setting up plugins and those that come with Camus, and writing one, step by step,
  with the protocol in full.
* **[DAM.md](docs/DAM.md)** on the media and the library, **[CATALOG.md](docs/CATALOG.md)** on extensions, themes and
  language packs from a catalog, **[OPERATOR.md](docs/OPERATOR.md)** on an operator for Kubernetes beside the Helm chart
  (a concept), **[COMMENTS.md](docs/COMMENTS.md)** on comments of the visitors below the pages (the concept, built).
* **[THREATS.md](docs/THREATS.md):** the threat model: who may do what in Camus, the boundaries it holds between them,
  and how severe a breach of one counts.
* **[CONTRIBUTING.md](CONTRIBUTING.md):** contributing to Camus (issues, pull requests, the Developer Certificate of
  Origin, contributions made with AI, the conventions, what the tests cover); **[GOVERNANCE.md](GOVERNANCE.md):** who
  decides and how one becomes a maintainer; **[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md):** how we treat each other, and
  reporting a comment that breaks it; **[SECURITY.md](SECURITY.md):** reporting a vulnerability.
* **For coding agents:** [skills/](skills/README.md) holds skills for writing a theme, an extension or a plugin and for
  moving a site from WordPress or TYPO3 to Camus, for Claude Code and the other agents that read skills;
  [llms.txt](llms.txt) lists the documents for them.

**Merope**, the help assistant of the editorial UI, answers from these documents, where it is switched on.

Choosing a CMS: **[COMPARISON.md](docs/COMPARISON.md)** sets Camus beside the common kinds of content management
systems, question by question, with what Camus lacks and the questions to ask of any system.

## Status

Camus is at version 0.1.0: a working foundation. Every key feature exists in a first, tested form (see the table in
[*Request pipeline*](docs/CONCEPTS.md#request-pipeline); the UI alone has more than 400 tests); a lot of it is
deliberately kept minimal. What is missing most: active/active for the editorial server (active/passive works), a
database for the visitor accounts instead of files, repeating times for scheduled publishing, a calendar view of the
events, text recognition (OCR) in the search, and the editorial UI is tested in Chromium only.
[ROADMAP.md](docs/ROADMAP.md) lists all of it, feature by feature, and [CHANGELOG.md](CHANGELOG.md) what each release
changes.

## License

Camus is licensed under the [Apache License 2.0](LICENSE), copyright 2026 Clouds Sky GmbH (see [NOTICE](NOTICE)). The
work of others it contains keeps its own license: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) lists it with the
license texts. The photos of the demo sites name their author, license and source in the `_meta` file beside them
(`content/sites/*/media/**/_meta/`), mostly CC BY and CC BY-SA from Flickr; the pictures of the catalog
(`catalog/*.webp`) show the demo sites with these photos.

The logo, the stone of Sisyphus on its slope, is in [docs/logo](docs/logo/): the mark alone and with the name, in light
colors, in dark ones and in those of the color scheme, as SVG, and the pictures of the organization and of the
repository on GitHub. The name is drawn with the letters of Roboto (SIL Open Font License 1.1).
