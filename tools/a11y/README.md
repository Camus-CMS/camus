# Barriers in the editorial UI and the themes

Checks the editorial UI and the demo sites of the themes for barriers, with the rules of WCAG 2.1, levels A and AA, as
axe-core knows them, in Chrome. Run it after a change of the UI or of a theme, and fix what it finds: it is not part of
`tools/check.sh` and not made by the build, as it needs Chrome.

Node 20 or later and Chrome (or Chromium). The packages are `axe-core` (the rules; Mozilla Public License 2.0) and
`puppeteer-core` (drives Chrome; Apache License 2.0). They stay in `tools/a11y/node_modules`, which git ignores, and
nothing of them goes into Camus.

## Steps

```sh
# 1. Build the server: the editorial UI is embedded in it.
go build -o camus ./cmd/camus

cd tools/a11y            # from the root of the repository

# 2. Once: install the packages.
npm install

# 3. Check everything: takes about two minutes and prints one line per view and per page.
npm run check

# Only the views and the sites whose names contain one of the words.
npm run check -- dashboard dialog kulturkreis

# Another binary, or Chrome somewhere else than /Applications or /usr/bin.
CAMUS_BIN=/path/to/camus CHROME="/path/to/chrome" npm run check
```

The content, the themes and the extensions are taken as Git has them staged, as in the UI tests: `git add` a change of
a theme before you check it.

## What it checks

* **The editorial UI:** every view of its navigation, a page in the form, the history of a page, and the dialogs most
  often open (a new page, a new folder, publishing, the list of barriers, the import from WordPress, adding an element),
  each in the light and the dark colors (as the system chooses them); and the editor in the page (its bar, its dialogs,
  the one that adds an element too). It signs in as an editor who may do everything, so every view is there.
* **The themes:** the start page of every demo site, and the pages its navigation leads to (up to eight), in the light
  and the dark colors. The demo sites show the built-in theme and those of the extensions; Paper, which none of them
  shows, is checked on a copy of the demo site.

What it finds is printed by view, with the rule, what it asks, and the first elements that break it (a CSS selector);
for a contrast the colors and the ratio. At the end, the rules broken and in how many views. The exit code is 1 when it
finds anything, 2 when it could not run.

## Not covered

What a program cannot tell: whether a text makes sense, whether a description says what an image shows, whether the
order of the focus fits the page, and how a screen reader reads it all. That is tried by hand, with a keyboard alone
and with a screen reader (VoiceOver, NVDA). Also not covered: the pages of a site that its navigation does not lead to,
and the dialogs it does not open.
