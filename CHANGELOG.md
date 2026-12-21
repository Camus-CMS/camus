# Changelog

**English** · [Deutsch](CHANGELOG.de.md)

What changed from one release of Camus to the next, the newest first. Camus is at 0.x: a release may still change the
configuration, the format of the content or the API without a way back, and says here what an installation has to do
for it. A version tag publishes the images and the Helm chart, and the section of its version becomes the text of the
release on GitHub (see [*Versions*](docs/OPERATIONS.md#versions)).

## 0.1.0

The first public release: Camus as one Go program that runs the editorial server, the live servers and the audit
server, with its editorial UI in English and German, eight demo sites and a handbook for the editors.

### What is in it

* **Editing:** editors click into the real page and type, or fill in the form beside its preview, which shows the page
  as wide as a phone, a tablet or a desktop. 31 content elements, and patterns kept once for many pages; running text
  with lists, tables and the styles of the theme; drafts that merge with what others saved and are undone step by step;
  comments on a field or on words of a page, with mentions; workspaces, the four-eyes approval and several approvals,
  tasks, hints, a dashboard, preview links and a trash; publishing from the editor, with a note on the release that the
  dialog suggests. The editorial UI fits phones and tablets as well. See [the handbook](docs/HANDBOOK.md) and
  [EDITORIAL.md](docs/EDITORIAL.md).
* **Content:** every page a YAML file of a type, with fields of many kinds, lists of entries, groups of fields and
  references, whose other end the page they name shows; types defined in the editorial UI or in an extension, whose
  update brings the pages into the shape of its types, and records without a page of their own; a site exported as a ZIP
  archive, and one import that takes such an export or one of WordPress or TYPO3. See [CONCEPTS.md](docs/CONCEPTS.md).
* **Publishing:** every publish a release addressed by the hash of its content. A part of a site or all of it, a dry
  run first, a rollback in one step, going live and offline at a time; the audit server shows what was live on any day.
* **Sites and languages:** many sites on one installation, a folder per language with fallbacks to others, a host per
  language, people of their own for a folder, a page or a file, and parts hidden from everybody else.
* **Visitors:** a full-text search without a search server, also in PDF and Office files; visitor statistics without
  cookies; visitor accounts with passkeys, links by e-mail and sign-in through other services; protected pages; e-mail
  subscriptions and newsletters; comments below the pages, which visitors report and moderators and the AI service
  check; forms, in steps and with files; events that recur, with several images and a status when they are cancelled,
  postponed or moved, with feeds and channels; a check of every page for barriers; structured data and sitemaps for
  search engines. See [SITES.md](docs/SITES.md).
* **Sign-in and records:** editors sign in with built-in accounts, through OpenID Connect, with passkeys and a second
  factor; sessions they can see, API tokens, and every action in the audit log. See [SETUP.md](docs/SETUP.md).
* **Extending it:** themes and extensions, signed packages from a catalog that names the pipeline that built a version,
  lets a new version wait for a minimum age and can switch one off; language packs, which volunteers translate in the
  editorial UI, and an editorial UI that turns around for languages written from right to left; plugins over HTTP, with
  rights an administrator grants one by one (the hosts they reach among them), on Linux in a sandbox, and with views and
  dashboard cards that Camus draws from their data; the pages of a site as JSON at `/-/pages.json`; an MCP server for
  agents; AI assistance that saves nothing on its own. See [PLUGINS.md](docs/PLUGINS.md), [CATALOG.md](docs/CATALOG.md),
  [API.md](docs/API.md) and [AI.md](docs/AI.md).
* **Running it:** the content in a directory or a database, the releases on a volume or in S3, Azure Blob Storage or
  Google Cloud Storage; HTTPS by itself; images for Docker, a Helm chart for Kubernetes with a standby editorial server
  and live servers that scale with the load, files for Docker Compose, Render, Fly.io, Google Cloud Run and Azure, and
  an image for AWS built with Packer; OpenTelemetry, a Grafana dashboard and alerts. See
  [OPERATIONS.md](docs/OPERATIONS.md).
* **The project:** rules for contributions made with AI, a governance, a code of conduct, a threat model with its
  degrees of severity, and limits on what a request, an import, a PDF, an image or a YAML file may cost; skills for
  coding agents (a theme, an extension, a plugin, moving a site to Camus) with `llms.txt`; budgets of size and speed
  that the CI lets only fall, and agents that go through the editorial UI as editors. See
  [CONTRIBUTING.md](CONTRIBUTING.md), [GOVERNANCE.md](GOVERNANCE.md), [THREATS.md](docs/THREATS.md) and
  [skills/](skills/README.md).

### Images and modules

* `ghcr.io/camus-cms/camus:0.1.0`, with `-native` on Debian and `-platform` for the platforms that mount a volume as
  root's
* `ghcr.io/camus-cms/camus-demo:0.1.0`, the demo of [*Try it*](README.md#try-it)
* `ghcr.io/camus-cms/camus-content:0.1.0` and the Helm chart `oci://ghcr.io/camus-cms/charts/camus`, version 0.1.0
* `github.com/camus-cms/camus/plugin v0.1.0`, the package for plugins written in Go

### Known gaps

Every key feature exists in a first, tested form, and a lot of it is deliberately kept minimal. What is missing most:
active/active for the editorial server (active/passive works), a database for the visitor accounts instead of files,
repeating times for scheduled publishing, a calendar view of the events, text recognition (OCR) in the search, and the
editorial UI is tested in Chromium only. [ROADMAP.md](docs/ROADMAP.md) lists all of it, feature by feature.
