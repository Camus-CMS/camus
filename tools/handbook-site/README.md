# The handbook as a site

Makes the demo site `handbook` (`content/sites/handbook/`) from `docs/HANDBOOK.md` and `docs/HANDBOOK.de.md`: the
editorial handbook as a documentation, with the extension Docs and its theme Manual. Run it whenever a handbook has
changed, and commit the site with it: it is not made by the build.

Node 20 or later, nothing to install.

## Steps

```sh
# in the root of the repository

# 1. Make the site anew. Prints one line and takes a moment.
node tools/handbook-site/handbook-site.js     # or: cd tools/handbook-site && npm run site

# 2. Look at it (http://handbook.localtest.me:8080/), then commit it with the change to the handbook.
git add docs/HANDBOOK.md docs/HANDBOOK.de.md content/sites/handbook
```

A test of Go (`TestTheHandbookSiteIsMadeFromTheHandbooks` in `tools/repotest/lines_test.go`) makes the site into a
folder of its own, `node tools/handbook-site/handbook-site.js <folder>`, and fails when it is not the one in
`content/sites/handbook/`.

## What it does

* **Anew every time:** the folder `content/sites/handbook/` is deleted and written again. What was changed in it by
  hand, in the editorial UI too, is gone: change the handbook instead.
* **Parts and pages:** the parts of the documentation and the chapters in each are named at the top of the script
  (`PARTS`), with a short description of every part and every chapter (`TEASERS`) in both languages. A chapter is a page
  of the type `doc`, its address made from its title; a part is a folder with a page of its own. A handbook with other
  chapters than the script knows stops it: add the new chapter there.
* **The text:** `###` and `####` become the headings `##` and `###` of the page, paragraphs and lists stay running text.
  A table becomes the element **Table** (a head with nothing in it, `| | |`, is no head), a numbered list the element
  **Steps**. The table of contents of the handbook is left out: the navigation is that here.
* **Screenshots:** a line that only shows one, `![what it shows](images/en/dashboard.webp)` (see
  `tools/handbook-shots`), becomes the element **Image** with that description; its file is copied into
  `media/screenshots/en/` of the site.
* **Links:** a link to a chapter becomes a reference to its page, a link to a heading a reference to its anchor; that
  heading gets the anchor written into the text (`{#name}`), as the check of the links knows only those. A link to an
  anchor that is not there stops the script with its name. Links to the web stay links; links to the other documents of
  the repository (README, DAM) become their text. In code, the examples of references (`ref:/program`) get an invisible
  word joiner after the colon: Camus takes every `ref:/…` of a page for a reference, in code too, and would not publish
  a site whose references lead nowhere.
* **Languages:** the German pages lie below `/de` and name the English ones as their originals (`translation_of`); so do
  the parts, the home page, the navigation and the search page.
* **Date:** every page has the day of the last commit of its handbook, or today (in the time zone of the computer, as
  Git dates the commit) where it has changes not yet committed; the theme shows it as "Updated …".
* **The rest:** the home page (the introduction of the handbook), the search page, `_site.yaml` (theme, settings and
  their German texts), a favicon, and a page *About this site* that tells how the site is made and shows every element
  of the extension.

## Not covered

Images (the handbook has none), and the other documents (README, DAM).
