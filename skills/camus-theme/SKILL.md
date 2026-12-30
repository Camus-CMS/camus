---
name: camus-theme
description: >-
  Writes, changes, checks and packages themes for the Camus CMS: the theme.yaml manifest with settings, styles and
  translations, the Go templates of the layout, of page types and views and of content elements, the assets, the marks
  that let editors edit in the page, accessibility and dark colors, and the ZIP for an upload or a catalog. Use it when
  someone asks for a theme for Camus, a Camus template or layout, wants to change the look of a Camus site, restyle a
  page type or a content element of Camus, or pack, upload or publish a Camus theme.
---

# Writing a theme for Camus

A theme is the look of a Camus site: Go templates (`html/template`), static assets and settings, in a folder named like
the theme. Where this skill links a section of the documents, read it for the details instead of guessing.

## Theme or extension

* A theme brings no page types, content elements or fields: a `theme.yaml` with `types`, `elements`,
  `element_categories`, `meta`, `extend` or `extend_elements` is refused. They belong to an
  [extension](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#extensions), which can bring its theme.
* A theme restyles any type or element with a template of its name. `GET /_camus/api/sites` lists per site its
  `types`, their `schemas` (fields) and its `elements`: write views for those the sites have.

## The folder

```
mytheme/                      name: a-z, 0-9, - and _ (at most 64), not camus-default
  theme.yaml                  read strictly (an unknown key is an error): version (semantic, required), title,
                              description, author, config, settings, styles, translations, license, homepage, camus, icon
  templates/                  every *.gohtml below, subfolders too; the file name is the template name (unique)
    layout.gohtml             wraps the view "full"; the view is in {{.Content}}
    default.full.gohtml       required: every type without a full view of its own
    default.teaser.gohtml     the lists of the core render "card" where the theme has it, else "teaser"
    <type>.<view>.gohtml      article.full, article-list.full, event.teaser, …
    element-<type>.gohtml     a content element in this theme's look (optional)
    field-<group>.gohtml      how .Env.Fields shows a group of fields; mail.gohtml: the frame of e-mails (optional)
    partials/*.gohtml         {{define}} blocks shared by the theme's templates
  assets/                     served at /assets/… of every site that uses the theme
```

## A minimal theme that works

Tried with Camus 0.1 (it compiles, renders, publishes, and axe-core finds nothing); each file begins with its name.

```yaml
# theme.yaml
title: Sample
version: 0.1.0
description: A plain theme with an accent color.
license: MIT                    # author, homepage, icon and camus (">=0.1": the versions you tested) as you like
config: {teaser_length: 160}    # fixed: .Config.teaser_length
settings:                       # per site in _site.yaml: .Settings.<name>; text, boolean, select, color, number, image
  site_title: {type: text, default: "", description: Name in the header (empty = title of the site)}
  accent:
    type: color
    default: "#0a6e4f"
    description: Accent color
    contrast:                   # the UI shows the contrast of the chosen color with these, marked below 4.5:1
      - {against: "#ffffff", use: Links in the accent color on the page}
      - {against: "#ffffff", use: White text on the accent color}
styles: {blocks: [{name: boxed, label: Box}]}   # "{.boxed}" after a block of text: the class style-boxed
translations:                   # language → text as written here → translation: the texts above, placeholders, .Env.T
  de:
    "A plain theme with an accent color.": "Ein schlichtes Theme mit einer Akzentfarbe."
    "Accent color": "Akzentfarbe"
    "Box": "Kasten"
    "No entries.": "Keine Einträge."
```

```gohtml
{{/* templates/layout.gohtml */ -}}
{{$name := .Env.SiteTitle -}}
<!doctype html>
<html lang="{{.Env.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if ne .Model.Title $name}}{{.Model.Title}} – {{end}}{{$name}}</title>
{{.Env.Head .Model (dict "site_name" $name)}}
<link rel="stylesheet" href="{{.Env.Asset "css/sample.css"}}">
<style>:root{--accent:{{.Settings.accent}}}</style>
</head>
<body>
<a class="skip" href="#main">{{.Env.T "Skip to content"}}</a>
<header>
  <a class="brand" href="{{.Env.Href "/"}}">{{$name}}</a>
  {{with .Env.Find "/_navigation"}}{{$cur := $.Env.PublicPath $.Model}}
  <nav aria-label="{{$.Env.T "Main navigation"}}"><ul>
  {{range .Fields.items}}{{$url := $.Env.URL .url}}{{if $url}}<li><a href="{{$url}}"{{if eq ($.Env.PublicPath .url) $cur}} aria-current="page"{{end}}>{{.label}}</a></li>{{end}}{{end}}
  </ul></nav>{{end}}
  {{with .Env.Languages .Model}}<nav aria-label="{{$.Env.T "Language"}}">{{range .}}{{if .Current}}<span aria-current="true" lang="{{.Lang}}">{{upper .Lang}}</span>{{else if .URL}}<a href="{{.URL}}" hreflang="{{.Lang}}" lang="{{.Lang}}">{{upper .Lang}}</a>{{end}}{{end}}</nav>{{end}}
  {{if ne .Model.Type "search"}}{{.Env.SearchForm}}{{end}}
</header>
<main id="main">
{{.Content}}
</main>
</body>
</html>

{{/* templates/default.full.gohtml: the title, the fields by their kind, the text and the content elements */}}
<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>
{{.Env.Fields .Model "body"}}
{{with .Model.Fields.body}}<div class="prose"{{$.Env.Field "fields.body" "blocks"}}>{{template "prose" .}}</div>{{else}}{{if $.Env.Editing}}<div class="prose"{{$.Env.Field "fields.body" "blocks" "Write text …"}}></div>{{end}}{{end}}
{{if or .Model.Fields.elements .Env.Editing}}<div class="elements"{{.Env.ElementList "fields.elements"}}>{{.Env.Elements .Model.Fields.elements "fields.elements"}}</div>{{end}}

{{/* templates/default.teaser.gohtml: its heading level comes from the list it stands in */}}
{{$url := .Env.URL .Model}}
<article class="teaser">
  <h{{.Env.HeadingLevel}} class="teaser-title">{{if $url}}<a href="{{$url}}">{{.Model.Title}}</a>{{else}}{{.Model.Title}}{{end}}</h{{.Env.HeadingLevel}}>
  {{with .Model.Fields.teaser}}<p>{{truncate (toint $.Config.teaser_length) .}}</p>{{end}}
</article>

{{/* templates/article-list.full.gohtml, a type view: the articles of a folder, page by page, newest first */}}
<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>
{{$p := .Env.ArticlePage (dict "source" (default "/" .Model.Fields.source) "per_page" (toint (default 10 .Model.Fields.per_page)))}}
{{range $p.Items}}{{($.Env.Under 1).Render . "teaser"}}{{else}}<p>{{$.Env.T "No entries."}}</p>{{end}}
{{if gt $p.Pages 1}}<nav aria-label="{{$.Env.T "Pages"}}">
{{if $p.HasNext}}<a rel="next" href="{{$.Env.PageURL $p.Next}}">{{$.Env.T "← Older"}}</a>{{end}}
{{$.Env.T "Page {page} of {pages}" "page" $p.Page "pages" $p.Pages}}
{{if $p.HasPrev}}<a rel="prev" href="{{$.Env.PageURL $p.Prev}}">{{$.Env.T "Newer →"}}</a>{{end}}
</nav>{{end}}

{{/* templates/element-quote.gohtml, an element view: .Element holds its settings, .Path its place */}}
{{if or .Element.text .Env.Editing}}
<figure class="quote"{{.Env.ElementAttrs .Path "quote"}}>
  <blockquote><p{{.Env.Field (printf "%s.text" .Path) "plain" "The words of the quote …"}}>{{.Element.text}}</p></blockquote>
  {{if or .Element.author .Env.Editing}}<figcaption{{.Env.Field (printf "%s.author" .Path) "text" "Who said it …"}}>{{.Element.author}}</figcaption>{{end}}
</figure>
{{end}}

{{/* templates/partials/prose.gohtml: running text, as the views above call it */}}
{{define "prose"}}{{range blocks .}}
{{if eq .Kind "h2"}}<h2{{attrs .}}>{{inline .Text}}</h2>
{{else if eq .Kind "h3"}}<h3{{attrs .}}>{{inline .Text}}</h3>
{{else if eq .Kind "quote"}}<blockquote{{attrs .}}>{{inline .Text}}</blockquote>
{{else if eq .Kind "ul" "ol"}}{{list .}}
{{else if eq .Kind "table"}}{{table .}}
{{else}}<p{{attrs .}}>{{inline .Text}}</p>{{end}}
{{end}}{{end}}
```

```css
/* assets/css/sample.css: the dark colors in a block of their own */
:root {
  --bg: #ffffff; --text: #1f1f1f; color-scheme: light;
  --accent-text: var(--accent); /* the core's text styles and elements read these two */
  --accent-soft: color-mix(in srgb, var(--accent) 10%, var(--bg));
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #15171a; --text: #ececec; color-scheme: dark;
    --accent-text: color-mix(in srgb, var(--accent) 55%, #fff);
    --accent-soft: color-mix(in srgb, var(--accent) 20%, var(--bg));
  }
}
body { margin: 0 auto; max-width: 44rem; padding: 1rem; background: var(--bg); color: var(--text); font: 1rem/1.6 system-ui; }
a { color: var(--accent-text); }
.skip { position: absolute; left: -999px; } .skip:focus { left: 0.5rem; }
.style-boxed { padding: 0.75rem 1rem; border: 2px solid var(--accent-text); }
```

## How a page finds its template

* **A page:** the theme's `<type>.<view>`, else the view of the first extension of the site that has one, else for
  `search`, `subscribe`, `account` and `form` the built-in theme's, else the theme's `default.<view>`. So write the full
  views of the list types the sites use (`article-list`, `event-list`): `default.full` shows only their title.
* **Views** are free names; `full` is wrapped in the layout, `teaser` and `card` are usual. `?view=card` calls one,
  `{{.Env.Render target "card"}}` and `{{.Env.RenderAny target "card" "teaser"}}` embed one (a missing target is empty).
* **An [element](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#content-elements):** the theme's
  `element-<type>`, else an extension's, else the built-in one. **Fields** shown by `.Env.Fields`: the theme's
  `field-<group>` (facts, textarea, blocks, image, url, references, list, object, elements), else the built-in one.
  Fields an extension adds to a type follow the full view unless it places them with `{{.Env.AddedFields .Model}}`.

## Template data and functions

Page and layout templates get `.Model` (`.Type`, `.Title`, `.Fields`, `.Meta`, `.Path`), `.Settings` (the site's values
over the defaults, in the language of the page), `.Config`, `.Theme` (the manifest), `.Site` (`.Name`), `.View`, `.Env`,
and in the layout `.Content`. Element templates get `.Element` (its settings), `.Path` (`fields.elements.2`), `.Index`,
`.Env`, `.Settings`, `.Config`, `.Theme`, `.Site`. YAML numbers arrive as `int`, `uint64` or `float64`: `toint` them
for an `.Env` method that takes a number. The `.Env` methods used most (all of them under
[Model](https://github.com/camus-cms/camus/blob/main/docs/CONCEPTS.md#model)):

* Addresses: `Asset "css/x.css"`, `Href "/"`, `URL target` (`""` for a page that is gone: leave the link out),
  `MediaURL "ref:/media/x.pdf"`, `PublicPath target`, `PageURL n`. Never write `/assets/…` or a page path by hand: the
  preview puts a prefix before them, the audit server a release after them, and a language can have hosts of its own.
* `Head .Model (dict "site_name" … "image" … "logo" …)` once in the head: canonical, hreflang, Open Graph, schema.org
  and the look of the core's text styles.
* [Languages](https://github.com/camus-cms/camus/blob/main/docs/SETUP.md#content-in-several-languages): `Lang`,
  `Languages .Model` (`.Lang`, `.URL`, `.Current`), `LangAttr page`, `Home`, `T "text" "name" value …`,
  `Tn n "one" "other"`, `Fmt "long" date` (`full`, `long`, `medium`, `short`, `time`, `iso`, …), `When start end`.
* Other pages: `Find "/_navigation"`, `Load "/path"`, `Parent`, `Ancestors`, `Children "/path" limit`,
  `ChildrenOfType "type" "/path" limit`, `Articles`, `ArticlesBelow`, `ArticlePage (dict "source" … "per_page" …)`,
  `Events (dict "source" … "phase" "upcoming")` (items have `.Model`), `PageList`, `Referring`.
* Images: `Picture ref (dict "alt" … "width" 1280 "sizes" … "ratio" "16:9")`, `AltText`, `Caption`, `Credit`, `File`.
* Content: `Fields .Model "leave-out" …`, `Elements list "fields.elements"`, `Area "sidebar"`, `HasArea`, `HasField`,
  `Once "name"`, `SearchForm`, `SubscribeTo .Model`, `Webcal .Model`, the field `NotFound`.
* Editing: `Editing`, `Field path kind [placeholder]`, `ElementList path`, `ElementAttrs path type`, `ListItem path i`.

Functions besides Go's: `blocks`, `inline`, `attrs`, `list`, `table`, `anchored`, `plain`, `lines`, `faq`, `faqLD`,
`videoEmbed`, `mapEmbed`, `aspect`, `truncate`, `readingtime`, `toint`, `default`, `dict`, `join`, `lower`, `upper`,
`hasprefix`. A template with any other function does not compile.

## Rules a theme keeps

**[Direct editing](https://github.com/camus-cms/camus/blob/main/docs/EDITORIAL.md#editing-directly-in-the-page).**
Editors click into the page, and the editor knows only what the theme marks; outside editing the marks are empty.

* Mark every field a full view shows: `<h1{{.Env.Field "title" "text"}}>`. Kinds: `text`, `plain`, `blocks`, `image`,
  `select`, `date`, `datetime`, `url`, `value`, `references`, `list`. Render an empty field while `.Env.Editing`, with
  a placeholder, so it can be filled.
* Wrap every list of elements in an element with `.Env.ElementList "<path>"`, also while it is empty and editing.
  Every element template puts `.Env.ElementAttrs .Path "<type>"` on its outermost tag (live it writes the anchor `id`
  and the background) and marks its fields below `.Path`.
* A list of references or entries: `Field … "references"` (or `"list"`) on the container, `.Env.ListItem path $i` on
  an element around each entry.
* Keep `</head>` and `</body>` in the layout: the editor's stylesheet and scripts go there. While editing, show content
  as written, without a script that rebuilds it (tabs, sliders), as the core's tabs element does.

**Accessibility, WCAG 2.1 AA.** `lang` from `.Env.Lang`, a `<title>`, a skip link to `<main>`, named landmarks,
`aria-current` in navigations, visible focus, `prefers-reduced-motion`. Every link, button and field has a name, and a
button's name holds the text it shows. Text keeps 4.5:1 against its background in the light and the dark colors. The
page title is the only `h1`; a view in a list writes `<h{{.Env.HeadingLevel}}>`, the list renders it with
`(.Env.Under 1).Render` below the page title or `Under 2` below an `h2`; card titles get their look from a class.

**Dark colors** go into `@media (prefers-color-scheme: dark)` (or a `[data-scheme=dark]` rule for a switch the
visitor sets), never into `light-dark()`: Safari 18 resolves it by the system again after a link opened another tab.
Set `color-scheme`, and define `--accent-text`, `--accent-soft` and `--bg`: the core's styles and elements use them.

**Scripts, styles and the CSP.** Camus sends no Content-Security-Policy with the pages of a site, but the core writes
inline `<style>`, `style` attributes and small inline scripts (`.Env.Head`, the tabs, gallery, embed and map
elements), so a policy put in front needs `'unsafe-inline'` for both. Keep the theme's CSS and JavaScript in
`assets/` and load them with `.Env.Asset`; inline only what must run before the first paint; no `onclick=`, no
`eval`. Templates and scripts run in the origin of the editorial UI, with the session of every editor who opens a page.

**Nothing from other servers** unless the person asks for it: no scripts, CDNs, web fonts (use system fonts or files in
`assets/`), trackers or embeds that load on their own; load videos and maps after a click, as the core's `embed` and
`map` do (`videoEmbed`, `mapEmbed`).

## Try it locally

```sh
# The demo image (development mode, no sign-in) with the theme of the current folder mounted where it keeps themes
docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8081:8081 \
  -v "$PWD/mytheme:/data/content/themes/mytheme" ghcr.io/camus-cms/camus-demo
# Or from the source, with Go: the theme goes into themes/mytheme/, where the /themes mount of the configuration
# points (or point that mount's dir at your folder)
git clone https://github.com/camus-cms/camus.git && cd camus
go run ./cmd/camus -config configs/camus.yaml
```

* The editorial server is http://localhost:8080/, the demo sites `http://<site>.localtest.me:8080/` (`demo`, `blog`,
  …), the live server the same on 8081 ([Try it](https://github.com/camus-cms/camus/blob/main/README.md#try-it)).
* **Choose the theme** for a site: `fields.theme` in `/sites/<site>/_site.yaml`, the settings of the site in the UI
  (*Extensions*), or `curl -XPUT localhost:8080/_camus/api/sites/demo/theme -d '{"theme":"mytheme"}'` (it drops the
  settings the theme does not have and names them). `PUT …/theme/settings` with `{"settings": {…}}` replaces them all.
* **See changes:** the editorial server reads the theme anew on every request (reload; `?camus-view=plain` without the
  editor, `?view=teaser` one view; a broken theme shows "theme error: …", a failing template is in the log). The live
  server shows it after a publish of the theme and of the site's choice:
  `curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/themes/mytheme","/sites/demo/_site.yaml"]}'`.

## Check it

* `camus package pack` (below) checks the theme itself, without a server (its manifest, that its templates compile):
  run it after every change. Only a site that uses it checks it against that site's settings.
* Publishing refuses a theme that does not compile or does not fit a site's settings (`422` with `problems`), but runs
  no template: an error at run time (`index` of nothing, a wrong argument) is published and answers `500` live. Open a
  page of every type and view the sites have on the editorial server before you publish, and edit in it: click a
  title, type, add an element, open its settings.
* Accessibility in Camus: `GET /_camus/api/accessibility/sites/<site>/<page>.yaml`; findings with `"theme": true` are
  the theme's (they never hold up a publish, so nobody else will fix them). Colors are not in it.
* axe-core in Chrome (tags `wcag2a`, `wcag2aa`, `wcag21a`, `wcag21aa`) over a page of each type with
  `?camus-view=plain`, once with `prefers-color-scheme: light` and once `dark` (Puppeteer: `emulateMediaFeatures`).
  In a checkout of Camus, `tools/a11y` does it for the demo sites.

## Ship it

```sh
# Raise version in theme.yaml for every change: a ZIP of the same name with other content is not overwritten.
# The package: dist/mytheme-<version>.zip (dist is made; hidden files stay out; the same files give the same bytes)
camus package pack -o dist mytheme
# Upload it (role admin; the token comes from "My account → API tokens"), choose it for a site, publish as above
curl -XPUT -H "Authorization: Bearer $CAMUS_TOKEN" --data-binary @dist/mytheme-1.0.0.zip \
  https://editorial.example.org/_camus/api/themes/mytheme
# For a catalog: a key once (keep keys/<id>.key secret), then sign every ZIP and index the folder
camus package keygen -dir keys example-2027
camus package sign -key keys/example-2027.key -catalog catalog.example.org dist/mytheme-1.0.0.zip
camus package index -key keys/example-2027.pub dist
# In a pipeline, before the index: where it was built, with a key of the pipeline (GitHub Actions and GitLab CI give the
# repository and the commit), and the index with that key as well
camus package attest -key keys/ci-2027.key -from mytheme dist/mytheme-1.0.0.zip
camus package index -key keys/example-2027.pub -builder keys/ci-2027.pub dist
```

* An upload is at most 20 MB, 2,000 files, 10 MB each and 50 MB unpacked; `422` when it would give a site that uses
  it a new problem, `409` when an extension brings a theme of that name. Never add a `package.yaml`.
* [A catalog](https://github.com/camus-cms/camus/blob/main/docs/CATALOG.md#6-the-catalog-in-camus) is that folder
  served over HTTPS, named under `catalog.sources` with `url` and `keys` (while you develop: a folder of ZIPs as `dir`
  with `unsigned: true`). `<name>.yaml` beside the ZIPs gives `pictures`, `tags`, `page` and `changes`;
  `camus package withdraw` withdraws a broken version.

## Checklist

* `theme.yaml`: semantic `version`, no types or elements, settings with defaults and descriptions, colors with
  `contrast`, the texts of the manifest and of `.Env.T` translated for the languages of the sites.
* Layout: `lang`, `<title>`, `.Env.Head`, `.Env.Asset`, `.Env.Href`/`.Env.URL`, a skip link, `</head>`, `</body>`.
* `default.full`, `default.teaser`, and full views for `article-list`, `event-list` and the other types the sites use.
* Every field marked and shown empty while editing; `ElementList` on element lists, `ElementAttrs` on every element.
* Headings without gaps; 4.5:1 in light and dark; dark colors in their own block; nothing from other servers.
* `camus package pack` passes; every type and view opened and edited; no findings of the theme's.
