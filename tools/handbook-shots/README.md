# Screenshots of the editorial handbook

Makes the screenshots that `docs/HANDBOOK.md` and `docs/HANDBOOK.de.md` show, as WebP files in `docs/images/en` and
`docs/images/de`, and the two that the READMEs show, in `docs/readme`. They are made by a program rather than taken by
hand, so that they follow the UI: run it whenever the editorial UI changed in a way one of them shows, and commit them
with the change.

Node 20 or later, Chrome (or Chromium) and the binary of Camus. The only package is `puppeteer-core`, which drives the
Chrome that is installed.

## Steps

```sh
go build -o camus ./cmd/camus    # from the root of the repository: the UI is embedded in the binary
git add content themes extensions    # the tool takes them as Git has them staged

cd tools/handbook-shots

# 1. Once: install puppeteer-core (into tools/handbook-shots/node_modules, which git ignores).
npm install

# 2. Make every screenshot, in both languages. Prints one line per file and takes two or three minutes.
npm run shots

# Only some: those whose names contain one of the words; readme the two of the README.
npm run shots -- dashboard editor
npm run shots -- readme

# Chrome somewhere else than /Applications or /usr/bin, or another binary of Camus: name them.
CHROME="/path/to/chrome" CAMUS_BIN="/path/to/camus" npm run shots

# 3. Look at them, then make the handbook site and the PDFs anew, which show them, and commit them all.
cd ../.. && node tools/handbook-site/handbook-site.js && (cd tools/handbook-pdf && npm run pdf)
git add docs/images docs/readme content/sites/handbook docs/HANDBOOK.pdf docs/HANDBOOK.de.pdf
```

## What it does

- **A server per language:** an editorial server on a copy of `content/`, `themes/` and `extensions/` as the Git index
  has them, with the demo site as the default and an editor `alex` who may do everything (development sign-in). The UI
  speaks the language of the cookie `camus_lang`.
- **A day of work:** before the screenshots, the demo site is published once; then a teaser is changed and saved, a
  draft left, a job set to go live in two days, an event to go offline in five, two tasks given and a comment with a
  reply written on words of an article. So the dashboard, the changes, the calendar and the tasks have something to
  show.
- **The views:** `SHOTS` at the top of the script names each screenshot, the address of its view, what to click before
  it (a dialog, a filter) and whether only the dialog is taken. The window is 1280 × 800 pixels at twice the density,
  in the light colors (but for those of the README), without transitions, the blinking caret and the notes that come
  and go.
- **The handbooks:** a screenshot stands on a line of its own, `![what it shows](images/en/dashboard.webp)`, with a
  description for those who do not see it. `go test ./tools/repotest -run TestTheHandbooksShowTheirScreenshots` checks
  that every screenshot a handbook names is there, that both show the same ones, and that none lies there that neither
  shows.
- **The README:** `readme-editor` and `readme-in-page` show a post of the Camus Journal in the form beside its preview
  and edited directly in the page, as `docs/readme/editor.webp` and `docs/readme/in-page.webp`: in English only, which
  both READMEs show, in the dark colors and in a window of 1440 × 900 pixels.
  `go test ./tools/repotest -run TestTheReadmesShowTheirScreenshots` checks that every image a README names is one of
  them and there, and that both show the same ones.
- **Where else they go:** the handbook site turns each into the element **Image** and copies it into its media
  (`tools/handbook-site`), the PDFs show it as a JPEG (`tools/handbook-pdf`). The help assistant leaves them out.

## A new screenshot

Add it to `SHOTS`, run `npm run shots -- <its name>`, and put its line into both handbooks where it belongs, with a
description in each language. A screenshot taken out of a handbook is taken out of `SHOTS` and its files deleted.
