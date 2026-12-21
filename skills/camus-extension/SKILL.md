---
name: camus-extension
description: >-
  Writes, checks and ships an extension for the Camus CMS: page types (content types) with a schema of fields,
  content elements, shared meta fields, plain views in Go templates and translations, and optionally themes. Use it
  when someone wants a new page type or content type in Camus, custom fields in Camus (also fields added to its own
  types such as article, page or event), a new content element or building block, or asks to write, try, pack, sign,
  upload or publish an extension for Camus (extension.yaml, types.yaml, templates/*.gohtml, camus package pack).
---

# Writing an extension for Camus

An extension is a folder `/extensions/<name>/` in the working tree of Camus with page types and their fields, content
elements, shared meta fields, plain views, translations and, if it likes, themes: YAML and Go templates, no Go code.
See [Extensions](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#extensions); the [shipped
extensions](https://github.com/camus-cms/camus/tree/main/extensions) (club, culture, civic, docs, …) are examples.

## Extension, theme, plugin or the type editor

* **Extension:** what content is made of (types, fields, elements, metadata) and plain views that work in every theme.
* **Theme:** how a site looks: layout, CSS, settings, views of its own. A theme defines no types: a `theme.yaml` with
  `types`, `elements`, `element_categories`, `meta`, `extend` or `extend_elements` is refused. A theme restyles the
  types of an extension with views of the same names, and an extension can bring a theme in `themes/<name>/`.
* **Plugin:** a program Camus talks to over HTTP for behavior: other services, reacting to publishing, template
  functions, routes on the live servers. See [PLUGINS.md](https://github.com/camus-cms/camus/blob/main/docs/PLUGINS.md).
* **Type editor:** a simple type needs no files. An administrator makes it under **Extensions → Types** (*New
  extension …*, *New type …*, *Add fields to a type …*), and its pages show their fields by kind in every theme; it
  makes no elements, element categories, shared metadata or views. Point the person there when that is enough ([Types
  of your own](https://github.com/camus-cms/camus/blob/main/docs/HANDBOOK.md#types-of-your-own)).

## Layout

```
extensions/recipes/
  extension.yaml   version (required); title, description, author, license, homepage, camus, icon
  types.yaml       types, elements, element_categories, meta, meta_groups, extend, extend_elements, translations
  templates/       <type>.<view>.gohtml, element-<element>.gohtml, any other *.gohtml with {{define}} blocks
  themes/<name>/   optional: themes laid out like /themes/<name>/ (theme.yaml, templates/, assets/)
```

* Names: the extension `[a-z0-9][a-z0-9_-]*` (up to 64, not `camus-default`), types and elements
  `[a-z][a-z0-9-]*` (up to 32), fields `[A-Za-z][A-Za-z0-9_]*` (up to 64).
* `extension.yaml` and `types.yaml` are read strictly: an unknown key is an error, not ignored.
* `version` is a semantic version (`1.2.0`); `camus` is a range of versions of Camus (`">=0.1, <1"`); `icon` a file of
  the package (SVG, PNG or WebP); `license` an SPDX expression. Never write `editable: true` (the type editor writes
  that and then rewrites `types.yaml`) or a `package.yaml` (Camus writes it when it installs from a catalog).

## A minimal working example

`extension.yaml`:

```yaml
title: Recipes
version: 1.0.0
description: "Recipes with their ingredients and steps, and a list of them for any page."
author: Example Kitchen
license: MIT
```

`types.yaml`: a type with tabs and a list of entries, an element, a field added to the core's `article`:

```yaml
types:
  recipe:
    title: Recipe
    description: "A dish with its ingredients and the steps to cook it."
    groups:
      - {name: dish, label: Dish}
      - {name: cooking, label: Cooking}
    fields:
      - {name: teaser, label: Short description, type: textarea, max_length: 200}
      - {name: image, label: Image, type: image}
      - {name: image_alt, label: Image description, type: text, help: "For screen readers. Empty: the medium's."}
      - {name: servings, label: Servings, type: number, min: 1, max: 50, width: 1/2}
      - {name: diet, label: Diet, type: select, options: [any, vegan], labels: {any: Any, vegan: Vegan}, width: 1/2}
      - name: ingredients
        label: Ingredients
        type: list
        group: cooking
        required: true
        fields:
          - {name: amount, label: Amount, type: text, width: 1/3}
          - {name: item, label: Ingredient, type: text, required: true, width: 2/3}
      - {name: steps, label: Steps, type: blocks, group: cooking, required: true}

elements:
  recipe-list:
    title: List of recipes
    description: The recipes of a folder, from A to Z.
    category: lists
    fields:
      - {name: title, label: Heading, type: text}
      - {name: source, label: Folder, type: directory, required: true, default: /recipes}

extend:
  article:
    fields:
      - {name: recipe, label: Recipe, type: references, only: page, types: [recipe], max: 1}

translations:
  de:
    "Recipe": "Rezept"
    "Ingredients": "Zutaten"
    "{n} servings": "{n} Portionen"
    # … every title, description, label, help, option label, tab label, placeholder and text of the views
```

`templates/recipe.full.gohtml` (the page; the theme's layout wraps it):

```gohtml
<article class="recipe" style="max-width:46rem;margin:0 auto">
<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>
{{with .Model.Fields.teaser}}<p class="lead"{{$.Env.Field "fields.teaser" "plain"}}>{{.}}</p>{{end}}
{{with .Model.Fields.image}}{{$.Env.Picture . (dict "alt" $.Model.Fields.image_alt "sizes" "46rem")}}{{end}}
{{with .Model.Fields.servings}}
  <p{{$.Env.Field "fields.servings" "value"}}>{{$.Env.T "{n} servings" "n" .}}</p>{{end}}
<h2>{{.Env.T "Ingredients"}}</h2>
<ul{{.Env.Field "fields.ingredients" "list"}}>{{range $i, $entry := .Model.Fields.ingredients}}
  <li{{$.Env.ListItem "fields.ingredients" $i}}>{{with $entry.amount}}{{.}} {{end}}{{$entry.item}}</li>{{end}}
</ul>
<h2>{{.Env.T "Steps"}}</h2>
<div{{.Env.Field "fields.steps" "blocks" "Write the steps …"}}>{{template "recipes-prose" .Model.Fields.steps}}</div>
{{.Env.AddedFields .Model}}
</article>
```

`templates/recipe.teaser.gohtml` (the page in a list; its heading takes the level the list gives it):

```gohtml
<article class="teaser">
<h{{.Env.HeadingLevel}}><a href="{{.Env.URL .Model}}">{{.Model.Title}}</a></h{{.Env.HeadingLevel}}>
{{with .Model.Fields.teaser}}<p>{{.}}</p>{{end}}
</article>
```

`templates/element-recipe-list.gohtml` (`ElementAttrs` on the outermost tag, always):

```gohtml
{{$items := .Env.PageList (dict "source" (default "/recipes" .Element.source) "type" "recipe" "sort" "title")}}
<section class="el el-recipe-list"{{.Env.ElementAttrs .Path "recipe-list"}}>
  {{$list := .Env.Under 1}}{{with .Element.title}}<h2>{{.}}</h2>{{$list = $.Env.Under 2}}{{end}}
  {{range $items}}{{$list.Render . "teaser"}}{{end}}
</section>
```

`templates/_partials.gohtml` (prefix the names of your own blocks: the theme's partials are not there):

```gohtml
{{define "recipes-prose"}}{{range blocks .}}
  {{if eq .Kind "h2"}}<h2{{attrs .}}>{{inline .Text}}</h2>{{else if eq .Kind "h3"}}<h3{{attrs .}}>{{inline .Text}}</h3>
  {{else if eq .Kind "quote"}}<blockquote{{attrs .}}>{{inline .Text}}</blockquote>
  {{else if eq .Kind "ul" "ol"}}{{list .}}{{else if eq .Kind "table"}}{{table .}}
  {{else}}<p{{attrs .}}>{{inline .Text}}</p>{{end}}
{{end}}{{end}}
```

A site uses it when its `<site-root>/_site.yaml` (`type: site`) lists it under `fields.extensions`, in the order they
apply (`extensions: [club, recipes]`; the extension of the site's theme comes with the theme). A page of the type is a
YAML file anywhere in the site:

```yaml
# <site-root>/recipes/pancakes.yaml
type: recipe
title: Pancakes
fields:
  servings: 4
  ingredients:            # every entry of a list needs an id when you write the file yourself
    - {id: flour1, amount: 250 g, item: flour}
    - {id: milk1, amount: 500 ml, item: milk}
  steps: Whisk everything into a batter and bake thin pancakes, a minute a side.
```

## types.yaml

* **Sections:** `types` and `elements` (new names only), `extend` and `extend_elements` (fields, meta fields and
  `groups` added to a type or an element of another source), `element_categories` (`{name, label}`, after the core's
  `text`, `media`, `highlights`, `lists`, `forms`, `structure`), `meta` and `meta_groups` (shared metadata of every
  page), `files.meta` and `folders.meta` (metadata of files and folders), `translations`.
* **A type:** `title`, `description`, `fields`, `groups` (tabs: `{name, label, help}`), `meta` (its own metadata; one
  with the name of a shared field replaces it), `inherit_meta: false` (no shared metadata: no date, say), `meta_groups`,
  `feed: {types: [episode]}` (an overview with a feed).
* **An element:** `title`, `description`, `fields`, `category`, `named_only: true` (only in an area that names it).
* **A field:** `name`, `label`, `type` (its kind: `text`, `textarea`, `blocks`, `date`, `datetime`, `time`, `number`,
  `range`, `boolean`, `select`, `tags`, `url`, `email`, `phone`, `color`, `image`, `references`, `referring` (the pages
  that name the page: `of: session.speakers`), `list`, `object`, `elements`, `directory`, …), `required`, `help`,
  `default`, the options of its kind (a `select` whose choice is the color a theme gives the page names it per option,
  `colors: {red: "#b3202c"}`, so that the editorial UI shows the page and its folder in it), and its place in the form
  (`group`, `width`, `when`, `placeholder`). Read [references/fields.md](references/fields.md) for every kind with its
  options, lists of entries and objects, and what checks a definition when.
* **A new version that changes them:** what it adds (a field that is not required, an option) needs nothing; what it
  renames or takes away goes under `changes` of the type or the element, a list of steps in the order of the versions:
  `- {since: 2.0.0, rename: {room: hall}, values: {level: {beginner: basic}}, remove: [stream], fill: {level: basic}}`
  (`fill` only for a required field). An element no longer wanted gets `retired: true` (nothing new is made of it;
  pages keep theirs) and may end with `{since: 3.0.0, become: hero}`; a type no longer wanted gets `retired: true` too,
  never a removal while pages have it. A name given up must never come back: Camus checks the steps when it loads them,
  asks before an update that changes pages and then migrates them and their drafts. See [A type or an element that
  changes](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#a-type-or-an-element-that-changes).
* **Translations:** write every text in English; `translations.<language>` maps each text as written to its
  translation: the texts of the definitions and of `extension.yaml`, the placeholders of `Env.Field`, the texts of
  `Env.T`. See [Translations](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#translations).

## Templates

* **Names:** `<type>.<view>.gohtml` for a page (`full`; `teaser` and `card` for lists; `mail` for a newsletter; any
  other name, called with `?view=<name>` or `{{.Env.Render target "<view>"}}`), `element-<element>.gohtml` for an
  element. Every other `*.gohtml` holds `{{define}}` blocks; file names are unique across subfolders.
* **Which view wins:** the theme's own, then the first extension of the site that has one, then the theme's
  `default.<view>` (`default.full` shows the fields by kind); in the built-in theme the extension's view comes first.
  So your views must look right in any theme. They are a template set of their own: the functions and `.Env` of every
  template, but none of the theme's partials.
* **Data:** a page view gets `.Model` (`.Title`, `.Type`, `.Fields.<name>`, `.Meta.<name>`), `.Env`, `.Site`, `.View`,
  `.Settings`, `.Config`, `.Theme`; an element view `.Element.<setting>`, `.Path`, `.Index` and the same others.
* **Fields by kind:** `{{.Env.Fields .Model}}` shows a page's fields as its type defines them;
  `{{.Env.Fields .Model "teaser" "body"}}` all but those named. `{{.Env.AddedFields .Model}}` shows the fields an
  administrator added to the type in the type editor; put it where they belong, or they come after your view.
* **Texts** for visitors: `{{.Env.T "Text {n}" "n" value}}`, translated in `translations`; dates `{{.Env.Fmt "long" .}}`
* **Direct editing:** `{{.Env.Field "<path>" "<kind>" "Placeholder …"}}` on the tag that shows a field, with the kinds
  `text`, `plain` (a textarea), `blocks`, `image`, `select`, `date`, `datetime`, `url`, `value` (a number, yes or no,
  …), `references` and `list`; `{{.Env.ListItem "<path>" $i}}` on each entry of a list. An empty field shows only
  `{{if .Env.Editing}}`. An area of elements is a container with `{{.Env.ElementList "fields.elements"}}` around
  `{{.Env.Elements .Model.Fields.elements "fields.elements"}}`. None of this is in the live HTML. See [Editing
  directly in the page](https://github.com/camus-cms/camus/blob/main/docs/EDITORIAL.md#editing-directly-in-the-page).
* **Helpers:** `.Env.URL`, `.Env.Picture`, `.Env.AltText`, `.Env.PageList`, `.Env.ChildrenOfType`, `.Env.Referring`,
  `.Env.File`, `.Env.Find`, `.Env.Parent`; `blocks`, `inline`, `list`, `table`, `attrs`, `default`, `dict`. All of
  them: *Templates* in [Model](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#model).

## Rules

* **Names stay.** A type, an element or a field that pages have keeps its name: renamed, its pages fall out of the
  schema (no inputs, no checks) and their values end up under "More fields". Add a new name instead.
* **One source per type.** `types` and `elements` define new names only. A name the core or another extension of the
  site defines is an error that names both; look the names up in `GET /_camus/api/sites` (`types`, `elements`). Add to
  another source's type under `extend`, to an element under `extend_elements`, never to your own there.
* **Required fields only where the type is defined.** A field added under `extend` cannot be `required`, and cannot take
  a name the type has. It stands last in the first tab of the form of the type, unless it names a tab (`group`) and a
  place in it: `after: start` or `before: teaser`, a field of the type. An `event` has the tabs `date` (when and where)
  and `text` (texts and images); add a tab of your own under `extend` (`groups`) for fields of their own kind. Shared
  metadata (`meta` at the top) takes new names only; the core has `date`, `description`, `noindex` and `offline_at`.
* **Added fields show where a view names them.** A field you add under `extend` to a type the theme has a view for
  (an `article`, an `event`) appears only if that view shows it; in the built-in theme a view of the type in your
  extension comes first. Only fields added in the type editor are appended by kind.
* **schema.org:** the core writes structured data for `article`, `event` and `venue` only, so `schema: offers.url` and
  `schema_values` count on fields of those types (under `extend`). See
  [schema.org](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#schemaorg).
* **Accessibility (WCAG 2.1 AA):** a teaser or card heads with `<h{{.Env.HeadingLevel}}>`; a list renders with
  `(.Env.Under 1).Render . "teaser"`, or `Under 2` below its own `<h2>`, so no level is skipped. Images go through
  `.Env.Picture` or `.Env.AltText` with the page's `<name>_alt`. A link or a button says where it leads in its own
  text. Text keeps 4.5:1 contrast in light and dark.
* **Plain views carry no colors of their own:** `color: inherit`, translucent grays (`rgb(127 127 127 / .1)`), the
  theme's classes. Lay them out without media queries (`flex-wrap`, `grid-template-columns:
  repeat(auto-fill, minmax(min(100%, 12rem), 1fr))`), since they run in any theme.
* **Styles of a theme you bring:** set the dark colors in a block of their own, `@media (prefers-color-scheme: dark)`,
  never with `light-dark()`, which Safari 18 resolves by the system again after a link opened another tab.

## Try it locally

1. **Start Camus.** With Docker, the demo image with the extension mounted where the server reads extensions:
   ```sh
   docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8081:8081 \
     -v "$PWD/extensions/recipes:/data/content/extensions/recipes:ro" ghcr.io/camus-cms/camus-demo
   ```
   Or from a clone of https://github.com/camus-cms/camus (Go 1.26.4 or newer): copy the folder into its
   `extensions/` and run `go run ./cmd/camus -config configs/camus.yaml`. On another server, the folder goes where its
   configuration mounts `/extensions`. Both examples run in development mode: no sign-in, every request is an admin.
2. **Let a site use it:** under **Extensions**, the site's *Settings ✎*, tick it; or
   `curl -X PUT localhost:8080/_camus/api/sites/demo/extensions -d '{"extensions": ["club", "demo", "recipes"]}'`
   (the list replaces the site's: keep what it has). A `422` lists the `problems`.
3. **Make a page:** *New page* in the editorial UI offers every type of the site; or write the YAML file into the site.
4. **Look at it** on the editorial server (http://demo.localtest.me:8080/recipes/pancakes, `?view=teaser` for a view),
   edit it in the page, and publish under **Changes** to see it on the live server (port 8081).

The server reads the files again when they change. What checks what:

* `camus package pack -o dist extensions/recipes` (build `camus` in the clone: `go build -o camus ./cmd/camus`) checks
  the extension alone: the manifest, `types.yaml` (names, kinds, options), the templates, the themes it brings.
* Only a site checks it against the core and its other extensions: a name defined twice, `extend` of a type nobody
  defines, an added required field, a tab or a condition that names nothing, an unknown category. Choosing it for a
  site refuses those (`422`); `GET /_camus/api/sites` lists them under the site's `problems`, and so does the site's
  row under **Extensions**.
* Publishing checks every page against the merged schema: required fields, kinds, bounds, ids of entries.
  `curl -X POST localhost:8080/_camus/api/publish -d '{"dry_run": true}'` shows it without publishing (a `422` lists
  the `problems`, each with its page).
* `curl localhost:8080/_camus/api/accessibility/sites/demo/recipes/pancakes.yaml` checks a page for barriers, as the
  editor's **Accessibility** panel does. What your views write is in `findings` with `"theme": true`, not counted in
  `errors` and `warnings`: read the findings.

## Ship it

* **Pack:** `camus package pack -o dist extensions/recipes` writes `dist/recipes-1.0.0.zip` (making the folder), without
  hidden files; it never overwrites a ZIP of that name with other content, so raise `version` for a release.
* **Upload by hand:** `PUT /_camus/api/extensions/{name}` with the ZIP as the body (role `admin`; an API token goes in
  `Authorization: Bearer …`), or the upload under **Extensions**. It is checked with every site that uses it (`422`
  with the `problems`), then replaces `/extensions/<name>`; choose it for the sites and publish.
* **Through a catalog:** `camus package keygen -dir keys example-2027`, then
  `camus package sign -key keys/example-2027.key -catalog catalog.example.org dist/recipes-1.0.0.zip` and
  `camus package index -key keys/example-2027.pub dist`; serve the folder. Administrators add it with its public key
  under `catalog.sources` and install from **Extensions → Catalog**. `camus package withdraw` takes back a broken
  version. In a pipeline, `camus package attest -key keys/ci-2027.key -from extensions/recipes dist/recipes-1.0.0.zip`
  says before the index from which repository and commit the ZIP was built (then `index` with `-builder` and that key's
  `.pub`); a source that names `builders` installs only what they attested. See
  [Packages](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#packages) and [The
  catalog](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#the-catalog).
* **In a working tree under version control:** commit the folder below the `/extensions` mount; it goes live with the
  next publish (`{"paths": ["/extensions/recipes"]}` publishes it alone).

## Checklist

- [ ] `extension.yaml` with `title` and a semantic `version`, no unknown keys, no `editable`, no `package.yaml`
- [ ] New names under `types`/`elements`; fields for others' types under `extend`/`extend_elements`, none `required`
- [ ] Every title, label, help, option label, placeholder and `.Env.T` text translated under `translations`
- [ ] Views `<type>.full` and `<type>.teaser` (`card` where the theme's lists use cards); `element-<name>` with
  `ElementAttrs` on its outermost tag; partials of its own, prefixed
- [ ] Headings by `HeadingLevel`/`Under`, images with descriptions, links that say where they lead; no colors of
  their own in plain views, dark colors of a theme in their own block, no `light-dark()`
- [ ] `camus package pack` passes; a site that uses it has no `problems`; a sample page passes the `dry_run`
- [ ] A field that pages have, renamed or removed in this version, is a step under `changes`; a type or an element
  no longer wanted is `retired`, not removed
