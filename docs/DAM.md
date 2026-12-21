# Camus DAM: the media library as digital asset management

**English** · [Deutsch](DAM.de.md)

> **Status: concept.** Stages 1 to 3 are built (see [*Media*](CONCEPTS.md#media) and [*Image
> variants*](CONCEPTS.md#image-variants) in CONCEPTS.md), except the shared content of the library (4.2.2) and the
> previews of PDFs and videos (4.3); stage 4 is planned. This document describes how the media library of Camus grows
> into a lean digital asset management (DAM): describe images, documents and videos once, know their rights, see where
> they are used, and use them across several sites.

## Contents

1. [Goal](#1-goal)
2. [What Camus had before the DAM](#2-what-camus-had-before-the-dam)
3. [Principles](#3-principles)
4. [Stages](#4-stages)
5. [What deliberately does not come](#5-what-deliberately-does-not-come)
6. [Open decisions](#6-open-decisions)
7. [TODO](#7-todo)

## 1. Goal

A DAM system of its own beside Camus (Bynder, Fotoware, Celum, ResourceSpace …) is too much for most editorial teams:
one more login, one more set of data, and the image on the website is a copy all the same. Camus should do itself what
an editorial team really needs of a DAM:

* **Describe:** keep the image description (alternative text), the caption, the credit and the rights of use once, on
  the medium, not again on every page.
* **Know the rights:** know which license an image is under and until when it may be used, and stop showing it after
  that.
* **Find again:** tags, search, filters, and take over what the file itself says (IPTC/XMP).
* **Keep track:** see where a medium is used, what lies around unused and where something is missing.
* **Share:** use an image in several sites without copying it, and text blocks and data as well.

Whoever has a DAM already (a large organization, say) should be able to connect it (stage 4) without Camus losing its
strengths: immutable releases, an audit server that shows what was live when, and a live server that depends on no other
service.

## 2. What Camus had before the DAM

Much of what makes a DAM was there when this concept was written. What was missing was above all what describes a
medium, and the shared stock; the table shows the state of then.

| Area | there | missing |
|---|---|---|
| Storage | media in the content tree of every site, folders, upload by drag and drop, disguised files recognized | a shared stock for several sites (stage 2), streaming upload of large files |
| Versions | every medium is part of every release, content-addressed (SHA-256) as in Git; partial publish, restore, audit | recognizing duplicates at upload (stage 2) |
| Metadata | a `_meta` file beside every file, extensible through the schema; tags for files and folders | description, caption, credit, rights, expiry (**stage 1**) |
| Usage | the link check knows every `ref:`; a medium in use cannot be deleted | "Where is it used?" in the UI (**stage 1**) |
| Delivery | image variants (a whitelist of widths, lossless WebP, EXIF rotation), streaming, range requests, `<picture>` | crops and a focal point, lossy WebP/AVIF (stage 3) |
| Integration | the upload API | an interface to external DAMs (stage 4) |

## 3. Principles

1. **Camus stays the source of what is on the website.** A file and its metadata lie in the content tree, are published,
   restored, copied and moved together, and every release holds both. What the audit server shows for a point in time is
   complete.
2. **No database of its own, no service of its own.** Metadata are YAML files like everything else; they work with every
   storage (file system, SQL, Git) and with every tool chain that writes files.
3. **Describe once, use everywhere.** What the medium says applies wherever a page says nothing of its own. A page can
   override it for itself.
4. **Copy, do not link.** An image from an external DAM is taken into Camus too. A reference to someone else's address
   would make releases changeable, make the live server depend on the DAM and hand visitors on to third parties.
5. **Whitelists instead of free parameters.** As with the image widths: aspect ratios and formats are fixed, so that
   nobody can keep the server busy with arbitrary variants.
6. **Suggest, do not decide.** What the file says (and later the suggestions of an image recognition) fills empty fields
   only; it never overwrites what an editor entered.
7. **Accessibility first.** An image without a description is a defect that Camus makes visible instead of keeping quiet
   about.

## 4. Stages

### 4.1 Stage 1: metadata that take effect (built)

**Fields.** The metadata of a file (`files.meta` in `core.yaml`) get, besides the tags:

| Field | Kind | for | Meaning |
|---|---|---|---|
| `title` | text | documents | the title of a document (a PDF, a Word file) where the site names it, as in the results of its search; without it the name of the file |
| `alt` | text | images | image description for screen readers; applies wherever a page has none of its own |
| `decorative` | yes/no | images | decoration only: needs no description, screen readers skip it |
| `caption` | text | images | the caption, where the theme shows one and the page has none of its own |
| `credit` | text | all | the credit as it is to be given ("Photo: Anna Berg"); with the image, depending on the theme |
| `license` | multi-line | all | license, contract, permission ("CC BY 4.0", "website only, agency X until 2027"); internal only |
| `expires` | date | all | usable up to and including this day (time zone of the site); after it the site no longer shows the file |

A field can be limited to kinds of files (`kinds: [image]`): a PDF does not ask for an image description. A theme or an
extension adds fields of its own as before.

**In other languages.** On a site with more than one language the texts of a file (title, description, caption, credit;
not the rights, the tags or anything else the same in every language) can be written in each further language, under
`translations` in the same metadata file; a page in that language shows them, and the text as it is where there is none.
The dialog of the metadata has a section per language, with the text as it is beneath each field; that of a file of the
library offers the further languages of all sites.

```yaml
alt: The stage in summer
translations:
  de: {alt: Die Bühne im Sommer}
```

**What the file says.** At upload Camus reads the embedded metadata (IPTC-IIM and XMP from JPEG, XMP and text chunks
from PNG, XMP from WebP; the compressed text chunks of a PNG unpack to 1 MB together at most, a chunk after that is not
read) and fills the empty fields with them:

| Camus | IPTC/XMP |
|---|---|
| `alt` | *Alt Text (Accessibility)* (`Iptc4xmpCore:AltTextAccessibility`) |
| `caption` | *Description* (`dc:description`, IIM 2:120) |
| `credit` | *Credit Line* (`photoshop:Credit`, IIM 2:110), else *Creator* (`dc:creator`, IIM 2:80) |
| `license` | *Copyright Notice* (`dc:rights`, IIM 2:116) and *Rights Usage Terms* (`xmpRights:UsageTerms`) |
| `tags` | *Keywords* (`dc:subject`, IIM 2:25), added to those there are |

For files that are there already, the dialog of the metadata offers what the file says, and for several chosen files
there is "Take over what the files say". This, too, fills empty fields only.

**On the website.** `Picture` takes the image description of the page, else that of the medium; an image marked as
decoration gets `alt=""`. For cards and teasers, where the image beside the title is only decoration, there is the
option `decorative`. New building blocks for templates: `AltText ref own`, `Caption ref own`, `Credit ref` and
`MediaMeta ref`. The shipped themes show the caption and the credit; `og:image:alt` and the image description in the
feed fall back on the medium as well.

**Expiry of the rights.** From the day after `expires` the pages no longer show the image (the templates leave it out
like a missing file), and the live server no longer delivers the file, answering `410 Gone`, nor any variant of it. That
happens by itself, without anyone publishing: pages with such an image are cached only until the expiry, and the file
itself is never delivered as cacheable for longer than that. The editorial server and the audit server still show the
file. It is deliberately not a bar at publish time: that would not take an expired image off the website, but it would
hold up every publish, including those that have nothing to do with it.

**Overview.** The media view shows on every file where it is used (with links to the pages) and marks what is missing or
ends soon: *no image description*, *not used*, *expires on …* (30 days ahead), *expired*. A filter shows exactly these
files. Before publishing, the overview of changes says for every site with changes how many images in use have no
description and how many files have expired or expire soon, with a link into the filtered media view. An image counts as
described when the medium has a description, is marked as decoration, or every page that shows it gives it one of its
own (`image_alt` beside `image`, `alt` in an image element, `<field>_alt` beside `<field>`).

### 4.2 Stage 2: the library, a shared stock for all sites

The library is an area of the virtual file system under `/library`, a mount of its own like the site store, and is
published with everything else. It is built like the root of a site, only without a host and without a theme: it holds
what has no address of its own but is used by all sites. Not only media:

| What | Associations | Companies |
|---|---|---|
| Media | logos of partners and sponsors, the statutes, the membership form | brand images, forms, product information |
| Text blocks | the membership fee, a note on donations | legal notice, privacy notice, terms, disclaimers |
| Structured data | venues, people (the board on several sites) | branches, contact persons, prices |

```
/library
  media/       images, PDFs, videos (the default target of uploads, like /media in a site)
  bausteine/   shared text blocks (models, later)
  …            the types extensions bring (venues, people, branches)
```

Whether something is a medium or content is decided by the kind of file, as in a site, not by the folder; `media/` is a
convention. The folders allow storage of their own (a mount of its own for `/library/media`; the longest prefix wins).
The library has no protected areas (`access`, see [*Protected pages*](SITES.md#protected-pages)): what is in it is there
for every site.

#### 4.2.1 Media in the library (built)

* **References:** `lib:/media/logo.svg` in every site, in fields as in running text
  (`[Statutes](lib:/media/statutes.pdf)`). In the library itself `ref:/` points into the library.
* **Delivery** under the reserved path `/lib/…` of every site (like `/assets/` for theme files), with image variants,
  image description, credit and expiry like the media of a site. The expiry counts in the time zone of the site that
  shows the file.
* **Across the sites:** the link check, the protection against deletion and "Where is it used?" know the references of
  all sites, and whoever renames or moves a file of the library can have the `lib:` references of all sites updated.
* **UI:** the library is one more source of the media view and of the pickers in the form and in the page. In the
  overview of changes it is a group of its own: its changes affect all sites, and the four-eyes approval applies as
  everywhere.
* **Without a mount** there is no library: the UI does not show it, and a `lib:` reference is a broken link.
* In the addresses of the API and the UI it is called `library` (`/_camus/api/sites/library/media`, `#/media/library`);
  no site can have that name.

#### 4.2.2 Shared content (planned)

Text blocks and structured data in the library are models without an address of their own: a page embeds them
(`{{ .Env.Render "lib:/blocks/legal-notice" "full" }}`), rendered with the theme of the site that embeds them. `ref:` in
a block points into the library. Their types come from the core and from extensions switched on for the library. "Where
is it used?" shows before a change which pages of which sites it affects.

#### 4.2.3 Further in stage 2 (built)

* **Recognize duplicates:** at upload Camus names the files with the same content in the site and in the library; the UI
  asks whether to skip the file or upload it all the same. Only files of the same size are hashed, and the hasher
  remembers what did not change. The media view marks twins and filters by them.
* **Large files:** an upload waits in a temporary file while it is checked and goes into the working tree as a stream;
  publishing and restoring stream as well. Quotas per site (`quota` in its definition) and for the library; the media
  view shows how much is taken.
* **Many files at once:** "Set fields …" sets fields for all chosen files; a ZIP archive is unpacked into the chosen
  folder at upload, its folders included, and what does not fit is named.
* **HEIC:** a photo of an iPhone becomes a JPEG at upload (upright, in sRGB), since no browser but Safari shows HEIC
  (`media.convert_heic`, on by default; HEVC is covered by patents in some countries).
* **Privacy at upload:** the GPS data of a photo (EXIF and XMP in JPEG, PNG and WebP) are removed from the original, in
  place, without anything else of the file changing (`media.strip_location`, on by default).
* **Image description required:** where a site requires accessibility (`accessibility: required`; the German BFSG, the
  European Accessibility Act), a release that changes a page of the site showing an image without a description is
  rejected, as is one with another error of accessibility in its content. Pages that do not change hold nothing up, so
  the rule can be switched on for a site with many old images as well.

### 4.3 Stage 3: image work (built, but for the previews)

**Focal point.** The metadata of an image get the field `focus`: the point that matters most, in percent from the left
and from the top as the image is displayed (`40% 30%`, after the EXIF rotation; without it the middle). The details of
an image set it with a click into the image (dragging moves it), with the arrow keys (Shift: in steps of ten) or by
typing both numbers, and show beside it the crops it gives in the ratios of the server, cut as the server cuts them.

**A suggested focal point.** Camus suggests where an image draws the eye, in pure Go and without any service: the middle
of the faces of the people in it (pigo, a face finder in pure Go, with the cascade of pico for frontal faces), else what
stands out when it looks at the image small (detail, color, skin tones). For a site that lets the AI service look at its
images for it (`focus`, see [AI.md](AI.md)), the model suggests the point instead: the faces, else the subject. Tried on
twelve photos and posters of the demo content, the faces were right for the six photos with faces large enough, the
model for all twelve (the handcuffs on a table, the truck on a poster), the old suggestion by detail and color alone for
about four. The details show it dashed, to take over with a click. As principle 6 says, it decides nothing: it is no
focal point until somebody takes it over, but the image editor starts from it while there is none.

**Crops** in fixed aspect ratios, a whitelist like the widths: `media.variants.ratios` (default 16:9, 16:10, 3:2, 4:3,
1:1; `[]` switches them off), asked for as `?w=640&ar=16x9`. A crop is the largest part of the image in the ratio (its
whole width or its whole height), shrunk to the width. It lies around the focal point the way CSS `object-position`
does: the focal point keeps its place in the picture (one a third from the left stays a third from the left of the
crop), so it is always inside the crop, and a theme that crops in CSS with the focal point as `object-position` gets the
same part. The focal point is no parameter of the address, so that nobody can have arbitrary crops made: the server
takes it from the metadata, and it goes into the key of the crop, its `ETag` and its version in the address
(`v=<hash>-40-30`), so that a moved focal point gives new addresses and no cache keeps the old crop. `Picture` gets the
option `ratio` (`width`/`height` are those of the crop), `ImageURL`, `SrcSet` and `ImageSize` an optional ratio,
`FocusPosition` gives the focal point for CSS, and `Picture` sets it as `object-position` of every image that has one. A
ratio that is not allowed, or that the image has already, leaves the image whole. The shipped themes crop their cards
and the pictures of groups.

**Lossy WebP and AVIF** (decided, see 6): libwebp and libavif (with aom) compiled to WebAssembly and run in pure Go
(`gen2brain/webp`, `gen2brain/avif`, AVIF through wazero). No cgo, so the binary stays static, and no service, so the
live server depends on nothing else. A photo (a lossy original: JPEG, lossy WebP) becomes lossy WebP (`webp_quality`,
default 78) or AVIF (`avif_quality`, default 55); a graphic (PNG, GIF, lossless WebP) stays lossless as WebP, so that
text and edges stay sharp. `Picture` offers an AVIF and a WebP `<source>` where they help (AVIF for photos, WebP for all
but WebP). A photo 800 px wide: JPEG 183 KB, WebP 110 KB in 0.24 s, AVIF 78 KB in 0.76 s; slower than native code, which
is why a release takes its variants along. Where libwebp and libavif are installed as shared libraries (the image
`native` of the Dockerfile, see [*Build*](OPERATIONS.md#build) in OPERATIONS.md), the encoders take them: AVIF about ten
times as fast.

**The variants in the release.** Publishing renders the pages of the sites with changes (their full view, every page of
a list, the feed of an overview) and makes the variants their pictures name before the release is written: every width
of the `srcset`, every format of the `<picture>`, every ratio the templates ask for, and for an address without a format
each one a browser may get. Rendering finds them where the templates really use them; a list of widths would miss the
ratios. The renders of the HTML of the release (see [*The HTML of the pages*](CONCEPTS.md#the-html-of-the-pages)) name
them for most pages already: only the pages they do not cover are rendered for them once more, those a visitor who has
not signed in does not see, as it is or as a list shows it to them, the forms and the feeds. They lie in the release as
ordinary blobs, in a tree of their own beside the content (`variants` beside `root`), per site at
`/<site>/<path of the original>/<its version>/<variant>`, as in
`/blog/sites/blog/media/team.jpg/3fa2c1d0e9b8a7f6/w640-16x9-40-30.avif`: the version of the original in the path ties
every variant to the file it was made from, and the name says which one it is. A site without changes keeps the variants
of the release before; the others take over what it holds, so that only new pictures are converted, and a change of the
configuration of the variants (its profile, `variant_profile`) makes them all anew. The live and the audit server
deliver them from the release: a live server converts nothing (with `media.variants.release_only` not even what a
release lacks, it serves the original then), all of them deliver the same bytes, and what a visitor got belongs to the
release, under its hash like every file. The publish waits for them: it checks the working tree and takes its content at
once, makes the variants in the background, and only then is the release written and goes live; the editorial UI shows
how far it came (see "Image variants" in [CONCEPTS.md](CONCEPTS.md#image-variants)). An emergency goes live at once,
with the variants of the live release. The first release makes every variant its pages show: for the demo content 1,623
of 361 pictures, about 3 minutes on an Apple laptop with two conversions at a time.

**A placeholder while it loads.** Beside its variants every picture has a placeholder: its average color and a copy
of it 12 px on its longer side as lossy WebP, a data address of about a hundred bytes (`media.Placeholder`, made like a
variant, `placeholder.json` in the tree of the release). `Picture` with the option `placeholder: true` puts it into the
page as the background of the `<img>`, at its focal point (`background: #7f6a55 url(data:image/webp;…) 40% 30% / cover
no-repeat`): the browser stretches the tiny copy to the size of the picture, which blurs it, and the picture covers it
once it is there. Only a picture that lets nothing through gets it: through a transparent one, a logo say, it would
show. The built-in theme asks for it on its large pictures (image, gallery, hero, cards, media and text, the image
field); a theme of its own does with the option, or writes its own markup with `.Env.Placeholder`. A page with a
Content Security Policy of its own needs `img-src data:` for it. Like the variants, a live server takes it from the
release and makes none.

**Editing an image into a new one.** Where a crop of the server is not enough (a part that is no fixed ratio, an exact
size such as 1200 × 630 for a shared link, a detail of a group photo), the image editor of the media view cuts a part
out of an image and shrinks it: drawn with the mouse or typed, held in an aspect ratio (free, the original's, those of
the server, upright, or one of its own), the size set with a slider or typed, never larger than the part, the format
kept or changed; templates give shape and size at once (a shared link 1200 × 630, posts, a story). The result is a new
image beside the original, which stays as it is, with the metadata of the original (a derived image is under the same
rights and expires with them; the focal point moves along where it lies in the part). Or it replaces the original, in
its own format and under its own name, so that every page shows the new one; the releases keep the old one. A new image
notes its source (`source`): the original lists what was cut out of it, and offers to carry changes of its credit,
rights and expiry over to those images, since a part stands under the rights of the whole. It is no variant: it is made
once, by an editor, and kept, published and described like any other medium. It does not contradict section 5: cutting
and shrinking are no image editing beyond crops.

**A crop per use.** The image element of a page chooses the aspect ratio of its image itself (`ratio`, from those of the
server) and another one for narrow screens (`ratio_narrow`), without a new file: `Picture` offers that crop to phones as
`<source media=…>`.

**The picture of a shared link** (`og:image`) is cut to the shape services show (40:21) around the focal point of the
page's image, instead of the services cutting it around its middle; 40:21 is allowed besides the configured ratios.

**The picture of a post** (the feed of an overview, which services post to Instagram, Facebook and others) must have a
shape all of them take: Instagram takes 4:5 to 1.91:1 and refuses the rest. A picture narrower or wider, a poster say,
is not cut but set whole into 4:5 or 40:21 (`?ar=4x5&fit=contain`): in the middle, as large as it fits, on a copy of
itself that fills the rest, enlarged, blurred and a little darker, as the services do with pictures of another shape.
The blur is cheap: the copy is blurred at a 32nd of its size and enlarged again. Such a variant has no focal point; in
the release it is named `w1280-4x5-contain.jpg`. 4:5 is allowed besides the configured ratios like 40:21.

**Show whole.** A poster, a logo or a picture with text should not be cut at all. The field `whole` of its metadata
(*Show whole*, a box in its details) sets it into every ratio a template asks for, and into the picture of a shared
link, the same way: whole, on a blurred copy of itself (`?ar=16x9&fit=contain`). While the box is ticked, the crops in
the details show it so (in CSS: the image with `object-fit: contain` over a blurred copy of it). A theme that cuts an
image in CSS alone, without asking for a ratio, still cuts it.

**Upright images whole across.** Most posters and flyers stand upright, and few editors tick a box for each: an upright
image without a focal point is set whole into every ratio that lies across without it, in a 3:2 row of a program as on
a 16:10 card (`media.WholeIn`). Cut there, a flyer of 600 × 800 would keep 600 × 400 of itself, without its title and
date. A focal point says where to cut it instead, as for the portrait of a person; in an upright or a square ratio it is
cut as any image, since a template that asks for 4:5 on a phone wants the screen filled. The crops in the details of the
image show it so while it has no focal point.

**Previews** for PDFs (the first page) and videos (a still) through an optional worker, since they need external tools
(planned).

### 4.4 Stage 4: connect external DAMs

* A **provider interface** after the pattern of the login providers: a Go package registers its type
  (`dam.RegisterProvider`) and can search, deliver a file with its metadata and say what changed since a point in time.
  Candidates: Bynder, Fotoware, Celum, Canto, Aprimo, Pimcore, ResourceSpace; for associations Nextcloud or WebDAV.
* **Choosing:** the media picker gets a tab per provider. What one chooses is copied into the media of the site (or into
  the library), with the source, the ID and the version in the metadata.
* **Keeping in step:** a job takes new versions into the working tree (they go live with the next publish, the approval
  applies as always) and takes over expiry dates and rights, so that an image blocked in the DAM leaves the website even
  without a publish (see stage 1).
* **Suggestions by image recognition** for tags, switchable and off by default, because the images go to a service for
  it; always as a suggestion that somebody confirms. (Image descriptions and focal points the AI assistance suggests
  already, see [AI.md](AI.md).)

## 5. What deliberately does not come

* A DAM service of its own with a database beside Camus.
* References to files in an external DAM (hotlinks) instead of a copy.
* Freely chosen image sizes and crops through the URL.
* Image editing beyond crops (filters, retouching): there are good tools for that.

## 6. Open decisions

* **Shared content:** which extensions apply to the library, and whether a block may have an address of its own (stage
  2).
* **Expiry:** `410 Gone` (today) or `404`; whether an expired image should stay visible in the editorial preview (today
  it disappears there as it does live).
* **Previews of PDFs and videos:** which tools (pdftoppm or MuPDF, ffmpeg). Where they are made is decided by the
  variants: beside the editorial server when publishing, kept with the release (stage 3).
* **External DAMs:** which first, and whether keeping in step may replace files in the working tree without anyone
  agreeing.
* **Image recognition:** which service, where the images are processed, and who switches it on.

## 7. TODO

The next steps, in the order they suggest themselves. What needs a decision points to section 6.

### 7.1 Move into the library and merge duplicates

Occasion: a site taken over from another system holds many files twice or more (in one, 141 of 413: a logo 15 times, in
the folders of the events).

- [ ] Allow moving a file or a folder from a site into the library (refused today, only copying works): media only, no
  pages; the references of the site (`ref:/media/…`) become `lib:/media/…`, with the preview of the changes as when
  moving inside a site, and the metadata move along.
- [ ] Merge duplicates: of a group of twins keep one file (one of the site, or one in the library), rewrite the
  references of all others to it, delete the others. Merge the metadata (fill empty fields from the twins, unite the
  tags).
- [ ] In the media view, under "Show → Files that are there twice", an action "Merge …" with the choice of the target
  and the preview of which pages change.
- [ ] Tidy up the Kulturkreis site with it and check that the link check and the preview are right afterwards.

### 7.2 Shared content in the library (4.2.2)

- [ ] Decide (see 6): which extensions apply to the library (proposal: `/library/_site.yaml` with `extensions: […]`, as
  for a site), and whether a block may have an address of its own (proposal: no).
- [ ] Resolve `lib:` references to models: `Env.Render "lib:/blocks/legal-notice" "full"` renders the block with the
  theme of the embedding site; `ref:` in a block points into the library.
- [ ] A content element "block", so that an editor can put a block on a page without template work, chosen from the
  library.
- [ ] The library in the content view and the editor: create, edit and delete blocks (protected against deletion across
  all sites); the schemas from the core and the extensions of the library.
- [ ] "Where is it used?" for blocks, also before publishing: which pages of which sites a change affects.
- [ ] Demo: the legal notice and the privacy notice as blocks, used by the blog and the demo site.

### 7.3 Stage 3: image work (4.3)

- [x] A focal point in the metadata (`focus`), set by a click into the preview in the details dialog.
- [x] Crops in fixed aspect ratios (`media.variants.ratios`), asked for as `?w=640&ar=16x9`, around the focal point;
  `Picture` gets the option `ratio`; the key of the variant cache takes in the ratio.
- [x] Decide (see 6) how lossy WebP/AVIF is made (cgo, WebAssembly or an external service), and build it: WebAssembly.
- [x] Make the variants when publishing and keep them in the release, a tree of their own beside the content; the
  publish goes on in the background, the live servers deliver them from the release.
- [x] An image editor in the media view: a part with the mouse or typed, in a ratio, shrunk, saved as a new image with
  the metadata of the original.
- [ ] Optional: previews of PDFs and videos through a worker (decide first, see 6).

### 7.4 Smaller gaps

- [ ] Move and copy large files as a stream (today `relocate` reads every file into memory as a whole).
- [ ] Remove the location from videos as well (MP4/QuickTime metadata).
- [ ] PNG with compressed XMP: remove the location there too (today a compressed iTXt chunk stays as it is).
- [ ] Render only the pages that can show what changed (today publishing renders every page of a site with changes once,
  and every page of every site after a change of the library, a theme or an extension).
