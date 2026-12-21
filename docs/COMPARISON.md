# Camus compared

**English** · [Deutsch](COMPARISON.de.md)

Whoever chooses a content management system compares it with others. This document sets Camus beside the ways content
management systems are commonly built, not beside particular products: it names none, because a product changes with
every version, while the kinds change slowly. It begins with what Camus does well; then, for each question, it says how
the common kinds answer it, how Camus answers it, and what Camus lacks. Whoever has products in mind can hold each of
them against the questions at the end, in [*Questions for any system*](#questions-for-any-system).

Camus is young: version 0.1.0, with every key feature in a first, tested form (see [*Request
pipeline*](CONCEPTS.md#request-pipeline)); what is missing is in [ROADMAP.md](ROADMAP.md).

## What Camus does well

Camus is built around one idea: a site is files, and every publish makes a release of all of them. Much of what follows
comes from it.

* **Every publish is a release.** The whole site, addressed by the hash of its content like a commit: two releases
  compared, the site rolled back in one step, and any past day shown again as visitors saw it, with the theme of that
  time (see [*Publishing and releases*](CONCEPTS.md#publishing-and-releases)). What was live when is a question Camus
  answers, not a backup.
* **An approval that holds in an audit.** With the four-eyes approval a release goes live only once somebody approved it
  who neither submitted it nor wrote any of its changes; Camus records who wrote what, and an audit log keeps every
  change, sign-in and publish (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)). Made for public authorities,
  regulated companies and everybody who must show what they published.
* **Live servers with nothing behind them.** They serve finished releases from memory, without a backend or a database;
  they keep no state, so any number of them serve the same release, and an autoscaler adds and removes them with the
  load (see [*As many live servers as the load asks for*](OPERATIONS.md#as-many-live-servers-as-the-load-asks-for)).
* **A whole website out of the box.** A search with typos, synonyms and the text of PDF and Office files, visitor
  statistics without cookies, newsletters, forms with steps and files, events passed on to calendars and ticketing,
  visitor accounts with passkeys, podcasts, data for search engines and a check of accessibility: built in, tested
  together and updated with Camus, without a plugin to choose for each (see [SITES.md](SITES.md)).
* **Many sites and languages on one installation.** Sites with people of their own, hidden from others where need be; a
  folder and a host per language, fallbacks in an order of one's own, and pre-translation by AI (see [*Content in
  several languages*](SETUP.md#content-in-several-languages)).
* **Editing where readers read.** Editors click into the real page and type, or work in the form; they see who else has
  the page open, and their drafts are merged line by line with what others saved. Types and fields are made in the
  editorial UI and belong to extensions, so content survives a change of theme (see [EDITORIAL.md](EDITORIAL.md)).
* **Plugins beside the core, not inside it.** A plugin is a program of its own, in any language, over HTTP/JSON, and
  gets only the rights an administrator grants it, one by one; extensions, themes and language packs come as signed
  packages (see [PLUGINS.md](PLUGINS.md)).
* **Light to run.** One program in one container, without a database; HTTPS through Let's Encrypt built in; Docker,
  Kubernetes with a Helm chart, an image for AWS, any cloud; OpenTelemetry, dashboards and alerts (see
  [OPERATIONS.md](OPERATIONS.md)).
* **An open license, open content.** Apache-2.0 for everything Camus does, with no license that counts servers, sites or
  users; in a folder or a bucket, the content is YAML files that can be read, copied and moved without Camus.
* **AI on one's own terms.** AI assistance in the editor and the help assistant Merope run with Ollama on a machine of
  one's own, so the texts stay in the house, or with a service in the cloud; the AI saves nothing on its own, and an MCP
  server lets agents work with the rights of an account (see [AI.md](AI.md)).
* **Accessible, and sparing with data.** The editorial UI and the themes are made for WCAG 2.1 AA and checked with
  axe-core, and every page is checked in the editor; the statistics count without cookies, and the protection against
  bots on registering and subscribing loads nothing from elsewhere (see
  [*Accessibility*](HANDBOOK.md#accessibility-what-keeps-people-out)).

## The common kinds

What follows describes kinds, not products: a product of a kind may do more or less than said here, and many combine
kinds.

* **Systems with a database:** the content lies in a relational database, and the public site renders each page from it
  when it is called. Themes and extensions are written in the language of the system and run in its process; the
  editorial backend runs on the same servers as the public site. Many of the widespread systems are of this kind, and
  many hosts install them on shared web space.
* **Enterprise platforms:** separate instances for authoring and for delivery, a repository of their own, often in Java
  or .NET, with modules for digital assets, personalization, commerce and marketing. They are licensed by contract and
  often run by their maker as a service.
* **Headless systems:** the content is structured data behind an API, with an app for the editors; the website or the
  app that shows it is a frontend of one's own, built and run beside it.
* **Flat-file systems:** the content lies in text files on the server, without a database; they are quick to install and
  to back up, and are often used for smaller sites.
* **Static site generators:** pages are built ahead from files in a repository and served as files; editors work in a
  text editor and Git, or in an editorial app added on top.
* **Hosted platforms:** the maker runs the site as a service, ready at once, as far as its functions and plans reach.

**Camus** takes something from several of them. The content lies in files, as in a flat-file system; every publish makes
a release of the whole site, kept like a commit in a repository; an editorial server serves the editors, and live
servers deliver finished releases, as the delivery tier of a platform does; every page is JSON too, for frontends of
one's own. It is one program in Go, in three modes: editorial, live and audit (see [CONCEPTS.md](CONCEPTS.md)).

## At a glance

| Question | Common answers | Camus |
|---|---|---|
| Where the content lies | A relational database; a repository of the platform; text files; files in a repository, built ahead | YAML files, in a folder, a bucket or a table of PostgreSQL or SQLite |
| Going live | A state in the database that the public site reads; a copy to delivery servers; a build of files | A release of the whole site, addressed by the hash of its content |
| Going back | Revisions per page or entry, a recycle bin; the whole site from a backup | The whole site in one step; any day called up again |
| Several sites and languages | One site per installation or many; languages built in or through extensions | Many sites on one installation; a folder and a host per language, with fallbacks |
| Approvals | Roles; workflows with states of one's own; workspaces | Four-eyes approval, workspaces, tasks |
| Extensions | Code in the process of the system; modules licensed on their own; sandboxes | Programs of their own in any language, over HTTP/JSON, with rights granted one by one |
| What comes with it | A small core and extensions; or a suite of products | Search, statistics, newsletters, forms, events, visitor accounts, a check of accessibility |
| API | REST, GraphQL | Every page as JSON, a query of the pages across a site, an MCP server |
| Running it | Shared web space; application servers and a database; the maker's service | One container without a database; live servers without state |
| License | The GPL; licenses of their own; contracts | Apache-2.0 |
| Maturity | Years or decades in use, large markets of extensions | Version 0.1.0 |

## Where the content lies and how it goes live

**Common:** many systems keep the content in a database, and publishing sets a state in it that the public site reads
when a page is called next; enterprise platforms copy what is published to delivery servers; static generators build
files. A database suits large amounts of structured data, queries and reports, and many tools and people know it. Files
built ahead are fast and leave little to attack.

**Camus:** the content is YAML files in a working tree: a folder, a bucket, or a table of PostgreSQL or SQLite (the
driver `sql`, not yet tested against a database). Types give the files a schema. Every publish makes a release of the
whole site, addressed by the hash of its content like a commit; live servers serve the HTML the release keeps, from
memory, without a database (see [*Publishing and releases*](CONCEPTS.md#publishing-and-releases)). The working tree
changes without changing the site until somebody publishes. In a folder or a bucket, the content can be read, copied and
moved without Camus.

**What Camus lacks:** content that is data more than pages, a catalog of products or records that change by the minute,
belongs in a system of its own, and Camus has no connectors to such systems yet, only plugins one writes. There is no
personalization: every visitor gets the page of the release.

## Going back and showing what was live

**Common:** revisions per page or entry, restored one by one, a recycle bin for what was deleted, a log of who changed
what; the whole site comes back from a backup. Some systems keep versions with their dates and show a page as it was
published on a day.

**Camus:** the whole site goes back to an earlier release in one step, and two releases can be compared. The audit
server shows any day as visitors saw it, with the theme of that time; an audit log keeps every change, sign-in and
publish (see [*Audit events*](OPERATIONS.md#audit-events)). What is deleted lies in a trash first. Since every visitor
gets the page of the release, what was live is what the release holds.

## Several sites and languages

**Common:** one site per installation, several through a mode of their own, or many sites on one installation with
people of their own; languages built in or added through extensions, field by field or as a tree of pages per language,
with or without a fallback where a translation is missing; some systems add countries or audiences as further
dimensions.

**Camus:** many sites on one installation, with people per site, and sites hidden from those who do not work on them
(see [*Sites*](SETUP.md#sites)). A folder and a host per language, fallbacks from a language to others in an order of
one's own, for the fields of a page and the pages of a list, and pre-translation by AI (see [*Content in several
languages*](SETUP.md#content-in-several-languages)).

**What Camus lacks:** no dimensions beside the language, such as countries or audiences.

## Approvals, workflows and rights

**Common:** roles with permissions; workflows with states and transitions of their own, in which a role releases what
reaches a state; workspaces in which changes wait apart until they are published; rights per page, folder or item, in
some systems down to the field.

**Camus:** with the four-eyes approval, a release goes live only once somebody approved it who neither submitted it nor
wrote any of its changes; Camus records who wrote what (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)). A
workspace holds a part of a site with its members, managers and reviewers, and what it changed is merged field by field
and line by line with what changed elsewhere meanwhile (see [*Workspaces*](CONCEPTS.md#workspaces)); tasks, a dashboard
and e-mails tell the editors what waits for them. Pages and folders are published and go offline at a time (see
[*Scheduled publishing*](CONCEPTS.md#scheduled-publishing)). Rights are set per site, folder, page and file, reading
too, with groups also from OpenID Connect (see [*Sites*](SETUP.md#sites)).

**What Camus lacks:** no workflows with stages of one's own on the way to a publish, no rights per field, no
organizational units.

## Editing and the content model

**Common:** a block editor or a page builder, forms of fields, and in some systems editing in the page; types and fields
defined in code, in files of configuration or in the user interface. Where the types belong to the theme, a change of
theme can mean moving content.

**Camus:** editors work in the real page or in the form, with the same block editor for running text, and undo step by
step through the changes of a draft; content elements with an anchor, a background and times of their own, and patterns,
synced or copied. Types with a schema belong to extensions, not to the theme, so content survives a change of theme;
they are made in files or in the editorial UI, and fields can be added later (see [*Types with a
schema*](CONCEPTS.md#types-with-a-schema-adding-fields-later)). A type lays its form out in tabs, with fields side by
side and fields shown on a condition (see [*The layout of the form*](CONCEPTS.md#the-layout-of-the-form)). Camus shows
who has the page open, takes in what others saved and merges drafts line by line (see [EDITORIAL.md](EDITORIAL.md)).

**What Camus lacks:** the kinds of fields and the content elements of a first version, without a market of further
ones.

## What comes built in

**Common:** a core with few functions of the site, and the rest through extensions, each with its own maker, updates and
license; or a suite in which search, forms, statistics and newsletters are products licensed on their own.

**Camus:** a site has, without extensions, a search with word forms, typos, phrases, synonyms and the text of PDF and
Office files (see [*Search*](SITES.md#search)); visitor statistics without cookies, with goals (see [*Visitor
statistics*](SITES.md#visitor-statistics)); subscriptions and newsletters with double opt-in (see [*E-mail
subscriptions*](SITES.md#e-mail-subscriptions)); forms with steps, conditions, files and a limit of entries (see
[*Forms*](SITES.md#forms)); comments of the visitors, moderated, reported by visitors and checked by the AI service
where a site asks (see [*Comments*](SITES.md#comments)); events with repeats and iCal, passed on to calendars and
ticketing (see [*Events*](SITES.md#events)); visitor accounts with passkeys, and protected pages (see [*Visitor
accounts*](SITES.md#visitor-accounts)); a check of accessibility by WCAG 2.1 (see
[*Accessibility*](HANDBOOK.md#accessibility-what-keeps-people-out)); a sitemap, canonical addresses, JSON-LD and Open
Graph (see [*Search engines*](SITES.md#search-engines)); feeds and podcasts (see [*Feeds and social
networks*](SITES.md#feeds-and-social-networks)); preview links for people without an account (see [*Preview
links*](HANDBOOK.md#showing-it-before-it-is-published-preview-links)); media with rights, an expiry and a focal point
(see [DAM.md](DAM.md)); a check of references that refuses a release with broken ones (see [*Broken
links*](CONCEPTS.md#broken-links)); and imports from other systems (see [EDITORIAL.md](EDITORIAL.md)).

**What Camus lacks:** no shop, no payment and no paying members, no connectors to outside DAMs; the newsletter is made
for a few hundred subscribers; links to other sites are not checked.

## Extensions and the security of the architecture

**Common:** extensions in the language of the system, in its process and with its rights, and the editorial backend on
the public server; on enterprise platforms, delivery servers behind a filter that each run the whole system; static
files on web servers without the system; in some systems, a sandbox for extensions.

**Camus:** live servers serve finished releases only, without a backend or a database. Themes are Go templates without
program logic of their own. A plugin is a program of its own in any language, over HTTP/JSON, in the container, as a
sidecar or as a service, with the rights an administrator grants it one by one from what its manifest asks for (see
[PLUGINS.md](PLUGINS.md)). Extensions, themes and language packs come as signed packages from a catalog (see
[CATALOG.md](CATALOG.md)). Where the editorial and the live server share one machine, the editorial UI answers only
under a host of its own (see [*One process*](OPERATIONS.md#one-process)). Editors sign in through OpenID Connect or with
accounts of Camus, with a second factor and passkeys (see [*Login and users*](SETUP.md#login-and-users)), and repeated
guessing of passwords is locked out (see [*Security*](SETUP.md#security)).

**What Camus lacks:** its code is young and has not had years of use behind it; a plugin of the kind `exec` is held by
its sandbox only on Linux, and to the hosts granted it only where the system lets the sandbox hold its network
(see [*The sandbox*](PLUGINS.md#the-sandbox) and [*The network*](PLUGINS.md#the-network)).

## Headless, API and AI

**Common:** REST and GraphQL APIs for frontends of one's own; AI assistants and MCP servers as modules, products or
subscriptions.

**Camus:** every page as JSON too (an extension of the path, the `Accept` header, `?view=`), and a query of the pages
across a site (`/-/pages.json`: by folder, type, tag, field and date, sorted and in pages). AI assistance in the editor
(pre-translation, writing in the form, descriptions and focal points of images) and the help assistant Merope, with
Ollama on a machine of one's own or a service in the cloud (see [AI.md](AI.md)). An MCP server on the editorial server,
with which an agent reads, changes and publishes pages with the rights of an account (see [*Agents
(MCP)*](API.md#agents-mcp)).

**What Camus lacks:** no GraphQL; editing in the page only where Camus renders the page itself; a public MCP server is
still open.

## Running, scaling and hosting

**Common:** a web server with the language of the system and a database, on shared web space often installed by a script
of the host; on enterprise platforms, application servers and repositories, or the maker's service by contract; hosted
platforms leave nothing to run.

**Camus:** one program in one container, without a database; the editorial and the live server in one process and on one
port if wanted, with HTTPS through Let's Encrypt built in. Live servers keep no state of their own: in Kubernetes an
autoscaler adds and removes them with the load (see [*As many live servers as the load asks
for*](OPERATIONS.md#as-many-live-servers-as-the-load-asks-for)). The releases lie on a volume or in S3, Azure Blob
Storage or Google Cloud Storage; there are a Helm chart and an image for AWS (see [*An image for
AWS*](OPERATIONS.md#an-image-for-aws)), and OpenTelemetry, dashboards and alerts (see
[*Observability*](OPERATIONS.md#observability)). No license counts servers, sites or users.

**What Camus lacks:** shared web space does not run it: it needs a server or a platform for containers.

## License and cost

**Common:** the GPL, with paid extensions, themes and hosting around it; licenses of their own, free up to a limit of
users, revenue or use; contracts priced on request.

**Camus:** Apache-2.0, for everything this document describes; extensions and plugins of one's own may have any license.
What it costs is running it, and the people who set it up and look after it.

## Maturity and ecosystem

**Common:** established systems have years or decades of use behind them, markets of themes and extensions, agencies and
hosts that know them, people to hire, books and courses.

**Camus:** version 0.1.0. Nine extensions come with it (club, culture, newspaper, conference, town, podcast,
documentation, the blog theme Aurora, the demo) and the theme Paper, and a catalog of signed packages is growing (see
[CATALOG.md](CATALOG.md)). Its features run in a first, tested form, the user interface alone with more than 400 tests;
those of established systems have run for years. Few people know it yet.

## Where Camus fits

* Many sites and languages on one installation, with people of their own per site.
* An approval by a second person and the duty to show what was live when: public authorities, regulated companies,
  associations, publishers, universities.
* A search, statistics, newsletters, forms, events and visitor accounts that come with the site, without extensions to
  choose and update.
* Running in containers of one's own, in any cloud, under an open license.
* Blogs and small company sites that want little upkeep and have a place to run a container.

## Where another kind fits better

* Where maturity, a large market of extensions and agencies count most: an established system of long standing.
* Where content feeds apps and shops and is personalized per visitor: an enterprise platform or a headless system.
* Where the website or the app is a frontend of one's own, built by a team, and the content is data: a headless system.
* Where a site is to be online at once without running anything, or on shared web space: a hosted platform, or a system
  that hosts install by a script.
* Where readers pay for content: a platform made for paying members. Where goods are sold: a shop system.

## Questions for any system

Whoever compares products, Camus among them, can ask each of them:

* Which edition, plan or license does a function need, and what does it cost? Which functions are extensions, and who
  maintains them?
* How does the whole site go back to an earlier state, and how long does that take?
* Can it show what visitors saw on a given day, and can it prove it?
* Can it require that somebody other than the authors approves a change, and does it record who wrote what?
* How do several sites and languages share people, types and content, and what happens where a translation is missing?
* Where do extensions run, with which rights, and what can one of them do to the rest of the site?
* What runs on the public servers: the whole system, or only what it delivers?
* What does it need to run, and who runs it: shared web space, servers of one's own, a contract with its maker?
* In what form does the content leave the system, if one leaves it?
* How long has the version one chooses been in use, and until when does it get security fixes?

## As of

December 2026: Camus at version 0.1.0 and as this documentation describes it. The kinds of systems are described in
general; what a particular product does, its own documentation says.
