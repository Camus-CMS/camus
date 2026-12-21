# The pictures of the catalog

Takes the pictures of the catalog of the repository (`catalog/`, see its README): screenshots of the demo sites, each
showing the extension or theme of a package, on a screen and on a phone, light and dark. Run it whenever a package looks
different, and commit the pictures with the change: they are not made by the build, and no test can say whether they
still show the package as it is.

Node 22.4 or later (for its WebSocket), Go and Chrome; nothing to install.

## Steps

```sh
# in the root of the repository

# 1. Take the pictures of all packages, or of those named. Prints a line for each package; a minute for all.
node tools/catalog-pictures/catalog-pictures.js
node tools/catalog-pictures/catalog-pictures.js aurora conference

# 2. Look at them (a local server: Extensions → Catalog), then commit them with the change.
git add catalog
```

## What it does

* **A Camus of its own:** it builds Camus and starts it on a free port, in a temporary folder, with the demo sites of
  the last commit (not what is changed in `content/` and not saved yet) and the extensions and themes as they are. Every
  site gets the host `<site>.localhost`, which Chrome takes for this machine; the demo site comes once more as `paper`,
  with the theme Paper, which has no demo site of its own. The server you may run on port 8080 is not touched.
* **Chrome without a window** (`$CHROME`, or where it is usually installed) opens each page in its plain view, without
  direct editing, waits for its fonts and for the images it shows, and takes the picture as WebP.
* **The pictures** are named at the top of the script (`PICTURES`): for each package the site and the path of each page,
  on a screen (1280 × 800) or on a phone (390 × 844, `PHONE`), light or dark (`DARK`), and where it is to scroll to
  (`at`, a selector). The first is the one on the card. A page whose images do not load stops it.
* **The page of each package** (`catalog/<name>.yaml`) gets the list of its pictures (`pictures:`); its tags and changes
  stay as they are. Pictures of the package the script no longer takes are removed.
