# Camus Catalog: extensions, themes and language packs from the internet

**English** · [Deutsch](CATALOG.de.md)

> **Status: concept.** Stage 1 is built (see [*Extensions*](CONCEPTS.md#extensions), [*Packages*](CONCEPTS.md#packages)
> and [*The catalog*](CONCEPTS.md#the-catalog) in CONCEPTS.md): the upload of extensions, the fields of a package in the
> manifests, and `camus package`. Of stage 2, the sources (folders among them, unsigned ones for the development of
> packages), the index with the pages of the packages, the view, installing, updating and removing with `package.yaml`,
> `camus package withdraw` and `index`, the look for new versions and withdrawals with the e-mail, the minimum age of a
> new version, the consent bound to the hash of a package and the switch-off of a version withdrawn are built; the seam
> for editions is planned, as are stages 3 and 4. This document describes how Camus finds extensions and themes in a
> catalog on the internet, shows them with pictures and a description, installs them from there with their signatures
> checked, and says when a new version is out; and how the catalog itself, `catalog.camus.io`, runs as a Camus site that
> counts its requests and downloads.

## Contents

1. [Goal](#1-goal)
2. [What Camus had before the catalog](#2-what-camus-had-before-the-catalog)
3. [Principles](#3-principles)
4. [Packages](#4-packages)
5. [Signatures](#5-signatures)
6. [The catalog in Camus](#6-the-catalog-in-camus)
7. [catalog.camus.io](#7-catalogcamusio)
8. [Counting](#8-counting)
9. [Closed networks and editions](#9-closed-networks-and-editions)
10. [Stages](#10-stages)
11. [What deliberately does not come](#11-what-deliberately-does-not-come)
12. [Open decisions](#12-open-decisions)

## 1. Goal

Whoever runs Camus should get a new extension or theme, or a new version of one, without a terminal and without
unpacking anything by hand:

* **Find:** a catalog with pictures, a description, the author, the license and the versions, in the editorial UI and on
  the web at `catalog.camus.io`.
* **Install:** with one click, into the working tree, from where it goes live with the next publish like every other
  change.
* **Trust:** every package is signed; from a catalog, Camus installs only what a key it knows for that catalog signed.
* **Keep up to date:** Camus looks for new versions and for versions that were withdrawn, and says so.
* **Know the use:** the catalog counts how often it is asked and how often each version is downloaded, without anything
  about who asked.

The official catalog is curated: only the makers of Camus publish there. Extensions of others get a catalog of their
own later (see 12); Camus can use several catalogs from the start.

## 2. What Camus had before the catalog

* **Themes** were uploaded as a ZIP (`PUT /_camus/api/themes/{name}`, role `admin`): Camus unpacks it within limits (the
  number and sizes of the files, no path outside, no symlink), compiles the theme as a trial, and only then replaces the
  directory `/themes/<name>` in the working tree.
* **Extensions** were directories under `/extensions/<name>` without an upload: they came with the repository or
  through the API for files. `extension.yaml` named title, version, description and author; the version was required,
  but nothing compared it.
* **Both live in the working tree** and go live with a release. Their templates run in the origin of the editorial UI,
  so only `admin` writes there.
* **Plugins** are programs: the configuration of the server names them, the image or a sidecar brings them.

## 3. Principles

* **An installation is a change like any other.** Installing or updating writes the package into the working tree. It
  shows under *Changes*, goes live with the next publish (with the four-eyes approval where one is required), is
  recorded like every writing request, and is taken back by restoring. Nothing from a catalog goes live by itself.
* **Only the editorial server talks to a catalog.** The live servers never do, and the browsers of the editors do not
  either: the pictures of a catalog come through the editorial server, and the Content Security Policy of the UI stays
  as it is (`img-src 'self'`).
* **Signed or refused.** From a catalog, Camus installs only a package whose signature checks with a key it knows for
  that catalog. A ZIP uploaded by hand stays possible for `admin`, and says that it was.
* **Nothing about the users.** A request to a catalog carries no identifier of the installation and no list of what it
  has installed; the catalog counts without cookies and keeps no addresses.
* **A catalog is files:** an index and the packages. Whoever may not reach the internet copies them, checked, to a
  server of their own.
* **Camus runs its own catalog.** `catalog.camus.io` is a Camus site with the extension `catalog`; whoever wants a
  catalog of their own runs the same.

## 4. Packages

**One ZIP per version** of an extension or a theme, read as the upload of themes reads it today (the same limits; a
single directory at the top is removed). An extension brings its themes in `themes/`, as now; a theme alone is a
package of its own.

**The manifest** (`extension.yaml`, `theme.yaml`) gets what the catalog and the updates need:

```yaml
title: Club
version: 1.2.0                      # a semantic version; required as before
description: "For a club or an association: job offers and the team, each as pages and as lists to put on any page."
author: Camus
license: <SPDX identifier>          # new: the license of the package
homepage: https://catalog.camus.io/packages/club   # new
camus: ">=1.4"                      # new: the versions of Camus it works with
icon: icon.svg                      # new: a file of the package, for the lists
```

* `version` must be a semantic version for a package from a catalog, and `camus` is a range of them. A package for
  another version of Camus is shown, but not installed. The version of Camus is a semantic version from 0.1.0 on
  (built: `Release` in `internal/buildinfo`, and a release tags its commit `v<version>`).
* The pictures and the long description belong to the page of the package in the catalog, not to the package (see 7;
  until the extension runs, a page file beside the ZIPs gives the pictures, tags and changes).

**The provenance** (built). Installing from a catalog writes `package.yaml` beside the manifest: the address of the
index, the signed statement of the version with its key and signature (so that it can be checked again from the file
alone), where it was built with the signature of its builder (see 5), when and by whom it was installed, and the
SHA-256 of every file it unpacked. A ZIP that brings a
`package.yaml` of its own is refused, and `camus package pack` does not pack one. The file is part of every release, so
each release says where its extensions and themes came from; the hashes of the files show what was changed by hand
since (*changed locally*).

**The upload by hand** (built). Extensions get the upload themes have: `PUT /_camus/api/extensions/{name}` with a ZIP,
role `admin`. The extension is unpacked, loaded as a trial and checked with every site that uses it (as choosing the
extensions of a site checks them: a version that would give a site a problem it does not have now is refused, `422` with
the problems), and only then is the directory replaced. A theme it brings must not have the name of another (`409`).
Such a package has no `package.yaml`: it is *local*, and no catalog offers it an update.

**Removing** (built): `DELETE /_camus/api/extensions/{name}` and `DELETE /_camus/api/themes/{name}`, role `admin`. An
extension or a theme a site still uses is refused (`409`, with the sites that use it); a theme that comes with an
extension goes with it.

**Language packs** (built) are the third kind, `language`: Camus in a further language, data only (see [*Language
packs*](EDITORIAL.md#language-packs)). The package is named by the code of its language (`fr`, `pt-BR`; its ZIP
`pt-BR-1.0.0.zip`), its manifest is `language.yaml` (`code`, `name`, and the fields above, with `version`; no `icon`),
and it holds the files of a pack only: a script or a template is refused. `camus package pack` packs the folder of a
pack, and signing, withdrawing, the index, installing with `package.yaml`, the look for new versions and the upload by
hand (`PUT /_camus/api/languages/{code}`) go as for the other kinds; it lands in `/languages/<code>`. No site chooses a
pack, so none is checked against it and removing one is never refused (`DELETE /_camus/api/languages/{code}`); the
editorial server speaks it at once, the live sites with the next publish.

## 5. Signatures

**What is signed** is a short statement about one version, in canonical JSON (RFC 8785):

```json
{"type": "camus.package/v1", "catalog": "catalog.camus.io", "name": "club", "kind": "extension",
 "version": "1.2.0", "camus": ">=1.4", "size": 48213, "sha256": "9f2c…", "published": "2026-12-01T10:00:00Z"}
```

signed with Ed25519. It binds the ZIP (by its hash) to its catalog, its name, its kind and its version: a package cannot
be offered under another name, as another version, or from another catalog. The catalog is named by its name, not by
the address it was fetched from, so that a mirror serves the same statements.

**Withdrawing** a version (a vulnerability, a broken release) is a signed statement as well
(`"type": "camus.package.withdrawn/v1"`, with the catalog, name, version, reason and time; built:
`camus package withdraw` signs it into `<zip>.withdrawn`). Camus no longer installs a withdrawn version, and marks it
with the reason where it is installed.

**Switching off** a version (built) is for code that does harm where it runs: the withdrawal says so as well
(`"switch_off": true`, signed with it; `camus package withdraw -switch-off`, which also turns a plain withdrawal of the
version into one, once). When the editorial server looks at the catalog, it notes every switch-off of a theme or an
extension of the catalogs it trusts in a list beside the releases (`catalog-switched-off.json` in `publish.dir`), which
every server reads anew while requests come, at most once in `live.poll_interval` (a request after a longer rest waits
for it, 3 seconds at most), and not at all while none come. From then on a site that uses that version from that catalog
is served as if it were not there: a theme gives way to the built-in theme, with the settings of the site it knows (also
one that comes with an extension switched off), an extension is left out; live and in the preview, in its e-mails too,
without a publish, and the HTML the release keeps of the site is not sent meanwhile. The list names the version, so a
release that still has it stays covered after an update, and a rollback does not bring it back. It holds until the
catalog no longer switches the version off, or until an administrator switches it on again with a reason (*Extensions →
Catalog*), and off again; the audit records each step (`package.switch_off`, `package.switch_on`), and the
administrators hear of it by e-mail. How soon it takes hold depends on `check` (below, one hour by default). A language
pack holds no code: Camus does not switch one off. What a CDN keeps of the pages and the assets stays until it expires:
a plugin that empties it hears of a new release, not of a switch-off.

**The build** (built). A version can say where it was built: from which repository, at which commit and from which
folder of it its ZIP was packed, and by which run of a pipeline. That is a statement of its own beside the ZIP
(`<zip>.build`), signed with the key of the pipeline, a *builder*:

```json
{"type": "camus.package.build/v1", "name": "club", "kind": "extension", "version": "1.2.0", "sha256": "9f2c…",
 "repository": "https://github.com/example/club", "revision": "4e1d…", "path": "extensions/club",
 "run": "https://github.com/example/club/actions/runs/12", "built": "2026-12-01T09:58:00Z"}
```

`camus package attest -key <builder>.key -from <folder> <zip>` makes it in the pipeline: it packs the folder of the
package in the checkout again, and signs only where that gives the ZIP byte for byte, so that the statement is about
what the repository holds at that commit; its path below the top of the checkout (where `.git` is) is the folder. GitHub
Actions and GitLab CI give the repository, the commit and the run, elsewhere `-repository`, `-revision` and `-run` do.
The commit is named in full, never a tag or a branch, which move. Since the same files make the same bytes, whoever
checks the commit out can do the same: `camus package verify -builder <builder>.pub -from <folder> <zip>` checks the
build and packs the folder again. The index carries the build of each version (`build`, with its key and signature), the
view shows it beside the version (*Built from …, commit … · Pipeline run*), and an installation keeps it in
`package.yaml` and in the audit.

The source of a catalog names its **builders** as it names its keys (see 6): Camus then offers and installs only a
version whose build one of them signed, and leaves out the others, naming them in `problems`. Such a version needs two
keys: that of the catalog, which offers it, and that of the pipeline, which says what it was built from; one of them
stolen no longer makes a package that Camus installs. Without builders, a key of the catalog checks a build, and a build
that does not check is left out of its version, which stays offered. The build does not say that the pipeline was not
taken over, nor that the commit holds no harm: it makes the code of a version something that can be looked at and
checked against the ZIP, where it is public.

**The keys.** Camus knows the key of `catalog.camus.io` (built in, with the default source, once the catalog runs); the
source of another catalog names its keys (see 6). Each key has an ID, which the statements name. A new key comes with a
version of Camus before the old one ends, and while they change the catalog signs with both. `camus package sign` signs,
at the hands of whoever releases a version or in their pipeline, never on the server of the catalog: whoever can write
the catalog site can take packages away or hold new ones back, but cannot make one that Camus accepts. For now the key
of `catalog.camus.io` is kept offline by its maintainer, who alone signs with it.

**What the signatures do not do:** they do not say that a catalog shows all its versions, or its newest. Camus never
installs an older version over a newer one without asking, and the withdrawals are signed; a catalog that held a new
version back would delay an update, not slip in another package. For the official catalog, curated, behind HTTPS and
under its own four-eyes approval, this is enough. A catalog of third parties needs more: an index that is signed with a
time and an end, as The Update Framework (TUF) describes it, and keys of each publisher (see 12).

**Sigstore** does not come as the default: its signatures without keys are checked against services on the internet,
which a closed network does not reach. What its provenance (SLSA) says of a build through the identity the forge gives
the pipeline, the build of Camus says with a key of the pipeline, checked without a connection.

## 6. The catalog in Camus

**The sources,** in the configuration of the editorial server:

```yaml
catalog:
  sources:                           # default, once it runs: the official catalog, with its key built in
    - url: https://catalog.camus.io/packages.json
  check: 1h                          # how often to look for new versions and switch-offs (built); 0: only when the view opens
# catalog: {sources: []}             # no catalog: no request, no catalog view
```

Until `catalog.camus.io` runs, there is no default source: every source is configured with its keys (built).

**A folder** of the machine is a source as well (built): `dir` instead of `url`, with what `camus package index` reads
(section 7). Camus makes its index itself, anew whenever its files change. For the development of packages, a folder can
be without signatures:

```yaml
    - dir: ./catalog                 # the ZIPs of camus package pack -o ./catalog <dir>, pages if wanted
      unsigned: true                 # no keys: the statements are made from the ZIPs, for the catalog localhost
```

Its packages are installed as they are, checked in every other way; their `package.yaml` says `unsigned: true`, the
server warns at its start, and the view marks the source. Only a folder can be unsigned: a catalog on the internet
always needs its keys. The repository of Camus has such a folder, `catalog/`, with its own extensions and themes and
pictures of each on a screen and on a phone, and the example configuration names it (built).

The source of another catalog names its keys:

```yaml
    - url: https://extensions.example.org/packages.json
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}    # ID: the public key (base64 of its DER)
      builders: {ci-2027: "MCowBQYDK2VwAyEA…"}     # the keys of its pipelines: only what they built (see 5; built)
```

**The view** (built). *Extensions* gets a tab **Catalog** beside the installed extensions and themes: a card for each
package with its icon, its first picture, the title, the short description (in the language of the UI, where the catalog
has it), the author, the newest version, and whether it suits this Camus; a search, and filters (extensions or themes,
tags). A card opens the details: the pictures, the long description, the license, the versions with their changes, and
the link to its page in the catalog. The pictures come through the editorial server (`GET /_camus/api/catalog/image`,
only those the index of a source names, and kept for a while). The tab of the installed packages names where each came
from, and removes one no site uses.

**Installing** (built: `POST /_camus/api/catalog/install` with the source, the name and the version; role `admin`): the
editorial server downloads the ZIP, checks its size, its hash, its signature, its build where the source names builders,
and whether it was withdrawn, unpacks it within the limits, loads it as a trial and checks it with every site that uses
it, and only then writes it with its `package.yaml` into the working tree. It answers with what it wrote, and *Changes*
shows it as **"Extension …"** or **"Theme …"**. Like every writing request of the editorial API, the installation is
recorded, here with the catalog, the name, the version, the hash and the key, and, where it was built by a builder, the
repository, the commit and the key of the builder.

**Updating** is the same with a newer version: the directory is replaced. Where files were changed locally, Camus names
them first; the state before stays in the releases. An older version asks first, and so does a package installed by
hand or from another catalog (`409` with the reasons; the request again with `"confirm": true` replaces it), and so
does a version whose `changes` would change pages, or that would leave pages failing at publishing: the reasons name
them, and once it is installed Camus brings the pages and their drafts into the shape of the version (the answer says
how many: `migrated`; see [*A type or an element that changes*](CONCEPTS.md#a-type-or-an-element-that-changes)). The
version installed already answers that nothing changed. `GET /_camus/api/catalog` shows what each source offers and
what of it is installed, with an update its catalog offers and the reason where it was withdrawn (built), and the view
shows it (built).

**Trust before an update** (built): a new version is offered as an update only after the **minimum age** of its
catalog (`min_age`, 72 hours by default for an address), counted from when this installation first saw it, so that a
version signed with a stolen key, or built by a pipeline that was taken over, can be withdrawn before it spreads.
Installing it before asks first, with the day it would be offered. A **consent names its package** by the hash of the
ZIP shown (`sha256`): where the catalog swapped the package behind the same version in between, the installation stops
and the view asks to look again. Both are in [*The catalog*](CONCEPTS.md#the-catalog) in CONCEPTS.md.

**The AI review** (built): where the editorial server has the AI service (see [AI.md](AI.md)), an administrator has
it review a version before installing it: **Review** in the row of the version (`POST /_camus/api/catalog/review` with
the source, the name, the version and the hash of its ZIP; role `admin`). The editorial server downloads the ZIP and
checks it as for an installation, and the service reads the text files of the package with their lines numbered, in
parts of about 40,000 characters, at most 25 (a package with more is not reviewed). It names what sends data of
visitors or editors elsewhere, loads code from another host, uses the API of the editorial server, hides what it does,
tracks visitors, deceives, uses their computers for something else or puts input into a page unescaped, each finding
with how grave it is and the lines it cites. Camus checks every citation against the files: a finding whose lines do
not hold its quote, or that names a file the package does not have, is dropped and counted, and what the view shows
are the lines of the file, never the model's quote. Pictures, fonts and minified files (a line longer than 2,000
characters) are not read, and are named. The package cannot steer the review: its files are data, each begun by a mark
that is new in every review, and text in them that speaks to a reviewer is a finding itself. The findings are kept
beside the releases by the hash of the ZIP (`catalog-reviews/` in `publish.dir`), so that every administrator sees
them in the versions of the package (`GET /_camus/api/catalog/review?sha256=…`); the audit records each review
(`package.review`), and installing a version whose review found something grave asks first. A review that finds
nothing is a hint, not a promise: a model can miss what does harm, and the review replaces neither the signature, nor
the minimum age, nor a look at the code. Its requests count against the daily limit of the administrator, one per
part, and `ai.functions.review` can give it a model of its own.

**Looking for updates** (built): the editorial server that works (see [*Active/passive*](OPERATIONS.md#activepassive) in
OPERATIONS.md) fetches the index of each source at its start and every `check`, with `If-None-Match`, and whenever the
view opens. The installed packages show *Update to 1.3.0*, *Withdrawn: …*, *Switched off: …* and *Changed locally*,
and the menu entry
*Extensions* counts the updates and withdrawals (`GET /_camus/api/catalog/news`). Where e-mail is set up, every
administrator hears of each once, a withdrawal first: what they were told is recorded with their user settings, so a
restart tells nothing twice, and whoever becomes an administrator hears of what is open. That a version installed no
longer suits this Camus after an update of Camus is not shown yet.

**The requests** to a catalog go through the proxy of the environment (`HTTPS_PROXY`) and say
`User-Agent: Camus/<version>`, nothing else about the installation. Only the host of the index, which the configuration
names, is reached so: a picture or a package that the index names at another host, and every step of a redirect away
from the host of the index, is fetched only from an address on the internet and without the proxy, since the catalog
decides those addresses and they would else lead into the network of the server (its private addresses, the metadata of
its cloud).

## 7. catalog.camus.io

**A Camus site with the extension `catalog`,** which comes with Camus (`extensions/catalog`), so that anybody can run a
catalog: a company for its own extensions, or the catalog of third parties later.

* **The type `package`,** a page for each package (`/packages/club`): its kind, the fields of the manifest, the
  pictures, tags, the long description as content elements, and the versions, each with its ZIP (a file of the page),
  its signature and its changes. The views of the extension show the overview as cards with filters and the page with
  its pictures; the theme of the site gives them their look.
* **The index** is the JSON view of the overview, `https://catalog.camus.io/packages.json`:

  ```json
  {
    "format": "camus.catalog/v1",
    "catalog": "catalog.camus.io",
    "packages": [{
      "name": "club", "kind": "extension", "title": "Club", "description": "For a club or an association: …",
      "translations": {"de": {"Club": "Verein", "For a club or an association: …": "Für einen Verein: …"}},
      "author": "Camus", "license": "…", "homepage": "…", "page": "https://catalog.camus.io/packages/club",
      "icon": "https://catalog.camus.io/packages/club/icon.svg",
      "pictures": ["https://catalog.camus.io/packages/club/jobs.webp"], "tags": ["association"],
      "versions": [{"version": "1.2.0", "camus": ">=1.4", "url": "https://catalog.camus.io/packages/club/club-1.2.0.zip",
                    "size": 48213, "sha256": "9f2c…", "published": "2026-12-01T10:00:00Z",
                    "key": "camus-2026", "signature": "…", "changes": "…"}],
      "withdrawn": [{"version": "1.1.0", "reason": "…", "time": "…", "key": "camus-2026", "signature": "…"}]
    }]
  }
  ```

  Camus makes the statements of section 5 from these fields and checks the signatures against them; the addresses are
  not signed, so that a mirror can change them, and may be relative to the address of the index. A version withdrawn is
  no longer offered under `versions`. Until the extension runs, `camus package index` makes such an index from a folder
  of ZIPs with their signatures and withdrawals, and the page of each package beside them, `<name>.yaml` with its
  pictures, tags, page and changes (built), which any web server can serve. For the index the core gets what an
  extension cannot do yet: the JSON view (`.json`) of a type of its own from a template of its own, instead of the
  built-in one. That serves other extensions as well, which want to give their types a headless form of their own.
* **Publishing a version:** `camus package pack <dir>` makes the ZIP (the same bytes for the same files),
  `camus package sign -key <file>` the signature, `camus package attest` in the pipeline where it was built (see 5), and
  `camus package publish -catalog <address>` writes them into the page of the package through the editorial API of the
  catalog, and creates the page from the manifest the first time. Pictures, description and tags are edited in the
  catalog as on any site. The version goes live with a publish, which the four-eyes approval of the catalog covers; a
  pipeline can do every step but the approval.
* **The packages of Camus itself** (Club, Culture, Aurora, Paper …) stay in the repository of Camus, whose demo and
  tests use them; a release of Camus packs, signs and publishes them.
* **The code** of the extension and of the commands is open, with Camus; the content of the catalog lives in its own
  Camus.

## 8. Counting

The catalog counts with the visitor statistics of Camus, which need no cookie and keep no address (a salted hash of the
day in a HyperLogLog):

* **The pages of the catalog:** views, visits and sources, as on any site.
* **The requests of the index,** per day, and per version of Camus from the `User-Agent`. Every editorial server that
  looks for updates asks about once a day: this shows how many installations look, and which versions of Camus run,
  without telling one from another.
* **The downloads,** per package, version and day, those of people and those of programs apart: a download by Camus is
  an installation or an update.

Today the statistics count a file only when a browser opened it. They need two things more, which are of use to other
sites too: the files a program fetches (a site chooses this for its downloads), and the requests of a view such as the
index, by the program and its version.

Nothing more is sent or kept: no ID of the installation, no list of what it installed, no address. Whoever does not
want even the request switches the catalog off, or uses a mirror.

## 9. Closed networks and editions

* **A mirror:** `camus catalog mirror -from https://catalog.camus.io/packages.json -to <directory or s3://…>` copies
  the index and the packages, checks every signature on the way, and writes the addresses of the copies into the index.
  Any web server serves the result, or a Camus site. A source with the address of the mirror takes the keys of
  `catalog.camus.io`, since its index still names that catalog.
* **Editions** get a seam for their rules: the default sources (an edition can start without any) and a policy every
  installation must pass (keys from a list only, no upload by hand). Rules for the approvals, which editions can bring,
  can require a further approval for whatever changes `/extensions` or `/themes`.

## 10. Stages

1. **Packages** (built): the upload of extensions, the new fields of the manifest, the name `package.yaml` reserved,
   and `camus package keygen`, `pack`, `sign` and `verify`.
2. **The catalog in Camus:** the sources, the index, installing and updating with `package.yaml`, removing, and
   `camus package withdraw` and `index`, folders as sources, unsigned ones for the development of packages, and the
   catalog view with its pictures, the look for new versions and withdrawals, the e-mail, the AI review and where a
   version was built (`camus package attest`, builders) (built); the seam for editions (planned).
3. **catalog.camus.io:** the extension `catalog`, the JSON view of an extension's types, the counting of programs and of
   the index, `camus package publish`, and the site with the packages of Camus.
4. **The mirror:** `camus catalog mirror`.

Stage 1 is of use without a catalog: it closes the gap of the upload. Stage 2 can be tried against a folder or a
catalog of files before stage 3.

## 11. What deliberately does not come

* **Plugins from the catalog.** They are programs: the image or a sidecar brings them, the configuration of the server
  names them. A catalog may describe one and link to it; Camus does not install it.
* **Updates that go live by themselves.** An update is a change of the working tree, and goes live with a publish.
* **Paid packages.** The catalog is free: a download needs no account and no license key.
* **Dependencies between packages,** for now: an extension brings its themes, and the catalog installs no other along
  with it. One that adds fields to a type of another (`extend` in its `types.yaml`) can only be chosen for a site that
  uses that one as well.
* **Telemetry** beyond the counting of section 8.

## 12. Open decisions

* **Where `catalog.camus.io` runs,** and who runs it.
* **The key:** it is kept offline by its maintainer for now (see 5). Open are who else may sign, when it changes,
  whether it moves to a KMS, and whether the pipeline of the repository attests the packages of Camus with a key of a
  builder that the default source names.
* **The licenses** of the catalog and of the packages of Camus, which follow the license of Camus.
* **The catalog of third parties:** its name, who checks a package before it is listed (the catalog site could run the
  AI review of section 6 on every version submitted, before people decide, and pack it again from the commit its build
  names), the keys of the publishers, an index signed as TUF describes it, and the namespaces of extensions
  [ROADMAP.md](ROADMAP.md) plans for then.
