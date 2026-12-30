# The threat model of Camus

**English** · [Deutsch](THREATS.de.md)

Who may do what in Camus, what each party is trusted with, which boundaries Camus holds between them, and how severe a
breach of one counts. It is the yardstick for a report of a vulnerability (see [SECURITY.md](../SECURITY.md)), for the
review of a change, and for the design of a new feature: a change that moves a boundary changes this document in the
same commit.

## Contents

1. [What Camus protects](#what-camus-protects)
2. [The parties](#the-parties)
3. [The boundaries Camus holds](#the-boundaries-camus-holds)
4. [Degrees of severity](#degrees-of-severity)
5. [Not a vulnerability](#not-a-vulnerability)
6. [Known gaps](#known-gaps)

## What Camus protects

* **What goes live:** a site shows what a release holds, and a release goes live only as the rights and the approval of
  the site allow. Nobody else changes what visitors see.
* **What is not yet live:** the working tree, the drafts, the workspaces and the requests for approval, and the hidden
  parts of a site, which only their people see (see [*Sites*](SETUP.md#sites)).
* **The record:** the releases with their history, the journal of who wrote what, the log of the approvals and the audit
  events. They say who did what and through which way (a person, a token, a connected agent).
* **Accounts and secrets:** the hashes of the passwords and of the API tokens, the key of the sessions (`secret.key`),
  the tokens of connected agents, of the plugins, of the notices and of a wake, and the secrets of the services Camus
  talks to.
* **The data of visitors:** their accounts, their subscriptions, the entries of the forms, and what the statistics count
  (without a cookie, keeping nothing that points to a person).
* **The live sites being there:** the live servers serve from memory and keep no state; the editorial server may be away
  for a while without a visitor noticing.

## The parties

| Party | Reaches | Is trusted with |
|---|---|---|
| **Anyone on the internet** | the live servers: the pages, the functions below `/-/` (search, forms, comments, subscriptions, the sign-in of visitors, the query of the pages, the feeds, the routes of plugins); on the editorial server the sign-in pages, `/_camus/connect`, a preview link with its token, a wake with its token | nothing |
| **A visitor with an account** | their account, the protected pages of their roles, their subscriptions | their own data |
| **An editor** (an account with roles) | the editorial server, as far as the roles of the account, its groups, the sites and parts it belongs to, and its workspaces reach (see [*Accounts and roles*](SETUP.md#accounts-and-roles)) | the content those rights name, nothing beyond them |
| **A translator** (the role `translator`, or `translator-<code>` for one language) | the texts of Camus in the languages its roles name, through the view *Translate* of the editorial server (see [*Translating in the editorial UI*](EDITORIAL.md#translating-in-the-editorial-ui)) | the wording of those texts, which everybody who chooses the language reads |
| **A moderator** (the role `moderator`) | the comments of the visitors of the sites it works in, with the addresses of their writers, through the view *Comments* of the editorial server (see [*Comments*](SITES.md#comments)) | what shows below the pages of those sites, and the addresses of the writers |
| **An administrator** (the role `admin`) | everything in the editorial UI: accounts and roles, sites, themes, extensions, the rights of plugins, maintenance | the installation as far as Camus reaches it |
| **A program or an agent** with an API token or as a connected agent | the API or the MCP server, with the rights of the account as far as the token reaches (its roles, read only, some sites) | what its token allows; the approval holds for it as for a person |
| **The AI assistance and Merope** | the texts the sites send to the AI service; Merope acts with the rights of the person who asks | nothing: what a model answers is a proposal, and Merope writes only after the person allows it |
| **A plugin** | what the rights an administrator granted it hand it; a plugin in the container (`exec`) runs in a sandbox on Linux (see [*The sandbox*](PLUGINS.md#the-sandbox)), and reaches the network through the proxy of Camus (see [*The network*](PLUGINS.md#the-network)) | what its rights name |
| **A theme or an extension** | its templates render every page of the sites that use it, in the origin of the editorial UI as well; its scripts run in the browsers of visitors and editors | as much as the administrator who installed it trusts it |
| **A catalog** | offers packages; installs nothing itself; switches a version of its own off where it is installed, with a signed withdrawal | nothing but its signature: a package is installed only as the catalog signed it (and, where the source names builders, as the key of its pipeline attested its build), and only its own versions are switched off |
| **The operator** | the machine, the configuration, the storage (the working tree, the releases, the data directory with the accounts and `secret.key`, the buckets), the network between the servers | everything; Camus does not defend against its operator |

Some of it in detail:

* **Anyone on the internet** must never get further than a visitor: no page that is not public, no unpublished content,
  no data of another visitor, no file of a server, no state of a live server that outlasts the request. Paths with a
  segment beginning with `_` or `.` are never public.
* **An editor** does not get more than their rights by any request of their own: no hidden site or part (nor through a
  preview link they make, which shows the site as they see it, nor through a workspace they share with the people of a
  hidden part, the list of the releases, the check before publishing or the entries of a form in it), no publishing
  where a request for approval is needed, no approval of their own change, no change of who may see a page, a file or a
  folder where they do not publish (nor by moving, copying or deleting the metadata that say it on their own), no role
  they lack, no theme, extension or `_site.yaml` (those run in the origin of the editorial UI or choose what does, and
  stay with `admin`), nor an earlier site definition through a checkout of a release. Deleting several pages, files and
  folders at once (`POST /_camus/api/files/delete`) asks for every file the rights deleting it alone asks for, and
  refuses a folder that holds what they do not see. The changes name who wrote them (`GET /_camus/api/changes` with
  `authors=true`, from the journal) only among those the editor sees, as the history of a page does; a publish or a
  submission `with_files` adds the files its pages show, read with the editor's rights, and asks for each of them what
  naming it would ask. What an editor writes is content,
  never a script: it is rendered escaped, its marks and links are of a fixed set, and an uploaded file that a browser
  could run (SVG) is served so that it runs nothing.
* **A translator** writes data, never a script: a text of a pack is escaped wherever it is shown, keeps the placeholders
  of its English text and the plural forms of its language, and goes only into the files of a pack of a language its
  roles name; without the role `editor` they reach no content. What they can do is mislead: a button labelled with what
  it does not do, a warning that says something else. The editorial server shows a text at once, the live sites with
  the next publish of someone who may publish; the journal records every text with its person. The role is given like
  that of an editor, to people trusted with the words of the UI.
* **A moderator** decides what visitors read below the pages, never the content: without the role `editor` they reach
  no page, file or release, and the editorial UI offers them the comments alone. They see the addresses of the writers,
  as the publishers of the site do: personal data, for which the role is given to people trusted with it. A comment on a
  page in a hidden part they are not one of reaches them neither in the list of the comments nor in an e-mail. Every
  decision keeps their name and time with the comment, and nobody changes the words of a comment.
* **An administrator** cannot start a program on a server through the UI: the plugins and their programs come from the
  configuration of the operator, and an administrator grants them rights only. The administrator's own actions are in
  the audit log, and only the roles in `approval.emergency_roles` publish past the approval in an emergency, recorded as
  such.
* **A program or an agent** reads what it is given as data. Text in a page, an import or a mail may hold instructions to
  an agent (a prompt injection); what such an agent can do is bounded by its token, so a token is made with the fewest
  roles and sites its work needs.
* **The AI service** sees the texts the sites send it (see [AI.md](AI.md)). Its answers are shown as text and put into a
  field only by a person; Merope's tools write only after the person allows each change, and only with that person's
  rights. The description of an image it translates in the page is the one the form shows the person, so it is told
  nothing they do not see. For the note of a release it is told the changes the person's dry run shows, never those they
  do not see, and only where every site among them uses it for writing. It also reads the code of a package an
  administrator has it review (see [*The AI review*](CATALOG.md#6-the-catalog-in-camus)): a package may try to talk the
  model out of a finding, so its files are framed by a mark it cannot know and every citation is checked against them,
  but a review that finds nothing proves nothing, and nothing installs or switches on by a review alone. Where a site
  asks for it, it reads the comments of visitors (see [*Comments*](SITES.md#comments)), strangers' text that may try to
  talk the model into finding it fitting: a comment is framed the same way, its answer is one of three words, and it
  never sees the address, account or network address of a writer. Its spam is only refused, which a moderator undoes;
  where it decides (`check: decide`), a comment it was talked into showing shows until a moderator or the reports of the
  visitors take it back.
* **A plugin** that reaches more than its rights grant breaks a boundary of Camus, if Camus handed it the more. The
  hosts it reaches are a right as well (`network`), which the proxy of its sandbox holds it to; where the system cannot
  hold the sandbox, what the program does by itself is limited by the container, not by the rights;
  [PLUGINS.md](PLUGINS.md#the-network) says where.
* **A theme or an extension** is code in all but name: its templates decide what a page holds, and its scripts run where
  its pages are shown. The signature of a catalog says who published a package and that it is unchanged, not that it is
  harmless. A key or a pipeline of a publisher taken over signs what the attacker wants: a new version waits for the
  minimum age of its catalog before it is offered as an update, so that the catalog can withdraw it first, and an
  administrator's consent names the package by its hash, so that a catalog cannot swap it behind the dialog. Where the
  source names the builders of its catalog, a version needs the key of the pipeline that built it as well as the key of
  the catalog, so that one key stolen is not enough, and its build names the commit, which anyone can pack again and
  compare with the ZIP; a pipeline taken over attests what it is made to build. Where it was installed all the same, the
  catalog switches the version off: the sites that use it are served without it within the time the editorial server
  takes to look (`catalog.check`) and a live server to read the list, whatever release they serve. That power is the
  catalog's key's too: a key taken over can switch off the versions of that catalog, which costs the sites their theme
  or extension, not their content, and an administrator switches them on again with a reason, in the audit. Before
  installing, an administrator can have the AI service review the code: its findings cite the lines, and a grave one
  makes the installation ask first; it is a second look, not a guarantee.

## The boundaries Camus holds

What a change must keep, and a review looks for:

* **Rights on the server, on every request.** A button the UI hides is no boundary. The roles are read from the account
  and its groups on every request, and a token narrows them, never widens them.
* **The live servers only serve.** They take no write into the working tree or a release; what visitors send (forms,
  subscriptions, accounts, comments, the statistics) is kept apart from the releases.
* **What a visitor writes goes to others only where the site chose them.** An e-mail a visitor sets off goes to an
  address in the form only with texts of the site, unless the address is confirmed (by a link sent there, or as the
  address of the account the visitor is signed in with): a form never sends a text of a stranger to an address of
  others.
* **What a visitor writes for others to read shows only as the site chose.** A comment shows escaped, as plain text, its
  links marked `ugc nofollow`, and only in the way the moderation of the site says; the comment of a guest counts only
  once a link sent to its address confirms it; the mark of the editorial team on a reply is set by the editorial server
  alone, while the name of a guest is free text; the page carries nothing of one visitor, and what does (the state of
  the form, the writer's own comments that wait) is answered `private, no-store`. The comments that wait are bounded per
  page and per site, refused ones are kept 30 days. Who moderates (the publishers of the site, the role `moderator` on a
  site it works in, and the administrators) sees the addresses of the writers, which nobody else does. Visitors report a
  comment, each once, kept as a keyed hash that names nobody: three reports take it back until a moderator decides, so
  that a few accounts or networks can hide a comment for a while, never refuse it. The e-mail of a reply goes only to
  the confirmed address of a guest or the address of an account, only where its writer asked for it, and with a link
  that stops it. The JSON of the comments of a page (`/-/comments.json`) gives anyone what the page shows already, no
  address and nothing that waits. A plugin with the right `comments` reads the comments of the sites that use it with
  the names of their writers, never their addresses or accounts, and its verdict `spam` refuses a new comment as the AI
  service may: never one a person decided about, one visitors reported or a reply of the editorial team. Comments an
  import takes along show as the old site showed them, and nobody hears of them, only where whoever imports them
  moderates the comments of the site: an export says what its sender likes, so the comments of an import by anybody else
  wait for those who moderate, as new ones do, and approve no writer.
* **What a type keeps on the server stays there.** A field marked `private` (the addresses of a form page) is read by
  the templates alone: the JSON of a page, the query of the pages (its fields, filters and order) and the search leave
  it out.
* **An export holds what its maker sees, an import writes what its maker may write.** The export of a site
  (`GET …/sites/{site}/export`, role `editor` on the site) is its working tree as the editor reads it in the UI: a
  hidden part they do not see stays out, and drafts, tasks, the history, the definition of the site (hosts, people,
  parts) and the accounts are never in it. It is content all the same: whoever holds the archive holds pages not yet
  published. Importing an export (`POST …/import/camus`) goes through the checks of every import: each name inside the
  site, each file as an upload (type, content, size, quota), each page and setting only where its maker may write it
  (the settings of the site only an administrator), nothing that is there already, and no word of what lies in a hidden
  part. The definition of the site it changes in one point, and only for an administrator, who may change all of it: a
  new site that names no language takes those of the old one.
* **A page changes another only with the rights to write that one.** The other end of references (a field `referring`
  of a type, `/_camus/api/referring`) writes the field of references of the other page, not of the page the person
  edits, and so needs the rights to write the other page (its site, its part, its workspace), as a move that updates the
  references to a page does. It lists only the pages that name the page which the person sees: one in a hidden part is
  not there for them, not even as a number. It changes nothing in a translation.
* **An update changes pages only as its changes say, and asks first.** Installing or uploading a version of an
  extension or a theme (role `admin`) whose `changes` find pages to change names them, and only once confirmed writes
  them, each as a save of that person in *Changes*; the steps can only rename, replace values of, remove and fill the
  fields of its own types and elements and make a retired element another one of the site, checked when it is loaded,
  so a package cannot write anything else into a page. `/_camus/api/migrate` migrates one page and its drafts for
  whoever may write it, as saving it would; the hint that offers it lists only pages the person sees.
* **What is sent costs about what it is large.** A request is bounded before it is read (a form of the visitors 16 KB, a
  GET nothing), a query of the search, an image variant and the statistics have their limits, and YAML whose aliases,
  written out, would make it far larger than it is (a "billion laughs") is refused when it is read; the text of a file
  is read for five seconds at most, by a reader of PDF that follows no circle and asks for no more memory than it may,
  and the packed metadata of a PNG unpack to 1 MB at most; the exports in the archive of an import unpack to no more
  together than one sent alone may be large, and so do the pages and the metadata of an export of Camus, and a page of
  an import takes in content from elsewhere a thousand times at most and reads each of its shortcodes once; no export of
  TYPO3 leads the import in circles or deeper than 64 elements; running text is read in a time that grows with its
  length, its marks looked for 64 inside each other at most, and a draft is merged with the page in one that grows with
  their size, 64 levels deep at most; a question to the help is 10,000 characters long at most, and its search reads the
  first 1000: no small request and no small file an editor saves keeps a server busy for long.
* **Writing comes from the UI itself.** Every request that writes to the editorial server checks `Sec-Fetch-Site` or
  `Origin`; a token sends no cookie and needs no such check.
* **Output is escaped.** Templates are `html/template`, and content reaches a page through its escaping; a value that
  goes into a page unescaped (`template.HTML`) is one Camus made safe itself, such as the marks of a text it rendered.
* **Requests that others name stay on the internet.** Where Camus fetches an address that an editor, an agent or another
  party gave (the files of an import, a file an agent uploads from an address, the metadata of a client of OAuth), it
  reaches hosts on the internet alone: `transport.PublicOnly` refuses private addresses when it connects, so DNS
  rebinding does not get past it. `media.import_private_addresses` lets the imports into private networks, for an
  operator who wants that.
* **A plugin reaches the hosts it was granted, on the internet.** The proxy of a plugin in its sandbox lets it reach a
  granted host only at an address on the internet (`transport.PublicOnly`), and a host of the network of the server only
  where `sandbox.network` in the configuration names it; it asks for its password on every request, and the sandbox
  leaves the program no other way out where the system holds it.
* **A plugin never acts as a visitor.** A route of a plugin gets the request of a visitor without its cookies, its
  credentials and the addresses a proxy writes, even where the route names further headers it needs (the signature of a
  webhook); what it answers runs no script at the address of the site.
* **A plugin never runs in the editorial UI.** Its views and the cards of the dashboard are data that Camus draws as
  text, never HTML or a script; Camus asks for them for the person who opens them (`GET
  /_camus/api/sites/<site>/plugins/<plugin>/views/<view>`, and `…/card`), only with the right `views` for a role the
  person has, and leaves out of the answer a link to a view they may not open, to a page they may not see, to an
  address not of https or http, and a button or a form of an action they may not start. A link out of Camus opens in a
  tab of its own, without the address of the editorial UI; what a button starts is an action, with its question and the
  role it needs, which the server checks again.
* **Secrets from files or the environment.** Never in the configuration, never in a log, never in an audit event; a
  token is kept as a hash where Camus only has to check it.
* **Everything that changes something is recorded:** in the journal before the write, in the audit log after it, with
  the actor and the way (`via`).
* **The tests say it:** a new endpoint comes with tests of who is refused, not only of who is let in.

## Degrees of severity

The degree follows from who is needed (the fewer rights an attacker needs, the more severe), what is gained, and whether
it works in a configuration as the documents recommend it. A finding that needs a setting the documents warn against
(development mode, `trust_forwarded_host` without `trusted_proxies`) counts lower, or not at all.

| Degree | What it means | For example |
|---|---|---|
| **Critical** | Anyone on the internet, without an account and without help, takes control of something Camus protects | running code on a server; reading `secret.key`, the accounts or a token; signing in to the editorial server as somebody; changing what a live site shows; reading unpublished content or the data of visitors at large |
| **High** | An account, or a step of a victim (a click on a link), is needed, or the reach is narrower | an editor publishing past the approval, approving their own change, reaching a hidden site or part, gaining a role; a script from content running in the session of another editor; a visitor reading the data of another visitor or a protected page not of their roles; a token doing more than it names; a plugin getting what its rights do not grant, or reaching a host round its proxy where the sandbox holds the network; a package installed without a valid signature; a request that others name reaching a private address; Merope writing without the person allowing it; a change without its record in the audit log |
| **Medium** | A limited gain, or an outage with little effort | one request, or a few, that make a server unavailable (a body too large, a file that unpacks without end); telling which accounts exist; names or titles of unpublished pages; a change by a forged request where nothing is lost; a limit of the sign-ins that does not hold |
| **Low** | A defense in depth that falls while another still holds | a header of security missing without a way to use it; a difference in time without practical use; a version shown |

The degree of a report is agreed with the reporter in the advisory (see [SECURITY.md](../SECURITY.md)), and decides how
soon the fix comes: a critical one as soon as it is ready, a high one in the next release.

## Not a vulnerability

* **What an administrator may do:** granting rights, installing a theme or an extension whose scripts run in the
  browsers of visitors and editors, changing roles. A theme, an extension or a plugin that does harm with what it was
  given is no vulnerability of Camus.
* **What the operator may do** with the machine, the storage, the configuration and the network.
* **Development mode** (`authz.dev_user`), and the other cases [SECURITY.md](../SECURITY.md#what-counts) names.
* **Content** that an editor with the right to publish puts live: it is their site.
* **Floods of requests** at the scale of a botnet: a live server keeps its work per request small, the rest is for a CDN
  or the network in front of it.

## Known gaps

Where Camus holds less than it should, and says so: a plugin in the container runs without a sandbox outside Linux,
reaches the network that the server reaches where the system does not hold its network (see [*The
network*](PLUGINS.md#the-network)), and reaches the Unix sockets of the system that the user of the server may write
(see [*The sandbox*](PLUGINS.md#the-sandbox)); files sent through forms are not checked for viruses (see
[*Forms*](SITES.md#forms)); [ROADMAP.md](ROADMAP.md) lists the rest. A report about one of them is welcome all the same,
if it shows a way that the documents do not name.
