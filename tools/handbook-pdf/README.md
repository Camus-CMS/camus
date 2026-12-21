# PDFs of the editorial handbook

Makes `HANDBOOK.pdf` and `HANDBOOK.de.pdf` in `docs/` from `HANDBOOK.md` and `HANDBOOK.de.md` beside them. Run it
whenever a handbook has changed, and commit the PDFs with it: they are not made by the build.

Node 22.12 or later and Chrome (or Chromium). The packages are `marked`, which turns the Markdown into HTML, and
`puppeteer-core`, which makes the JPEGs of the screenshots in the Chrome that is installed.

## Steps

```sh
cd tools/handbook-pdf    # from the root of the repository

# 1. Once: install marked (into tools/handbook-pdf/node_modules, which git ignores).
npm install

# 2. Make both PDFs. Prints one line per PDF and takes a few seconds.
npm run pdf

# Chrome somewhere else than /Applications or /usr/bin: name it.
CHROME="/path/to/chrome" npm run pdf

# 3. Look at them, then commit them with the change to the handbook.
cd ../.. && git add docs/HANDBOOK.pdf docs/HANDBOOK.de.pdf
```

## What it does

* **Layout:** A4, in the terracotta and the fonts of the editorial UI (`handbook.css`). Every chapter (`##`) begins on a
  new page; the foot of a page holds the title of the handbook and the page number, the first page the number only.
* **Date:** under the title, "Stand …" or "As of …": the day of the last commit of the Markdown, or today where it has
  changes not yet committed.
* **Links:** the headings get the anchors GitHub gives them, so the table of contents and the links between the chapters
  work in the PDF. A link to an anchor that is not there stops the script with its name; fix the link in the Markdown
  and run it again. Links to the web stay links; links to the other documents of the repository (README, DAM) become
  their text, as they would lead nowhere from a PDF. The line that switches the language is left out.
* **Outline:** the headings are the bookmarks of the PDF, which a PDF viewer shows beside the pages.
* **Screenshots:** the images of `docs/images` (see `tools/handbook-shots`) as wide as the text at most, framed, never
  split across two pages. Each goes in as a JPEG, 1600 pixels wide at most: Chrome takes a JPEG into a PDF as it is,
  but any other image as all its pixels without loss, which made a PDF four times as big.

## Not covered

Page numbers in the table of contents (Chrome cannot print them), and the other documents (README, DAM).
