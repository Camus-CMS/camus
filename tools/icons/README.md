# PNG icons of the editorial UI

Makes `favicon.png` (32 × 32, transparent) and `apple-touch-icon.png` (180 × 180, the mark on sand) from the mark in
`internal/ui/web/favicon.svg`, and puts both into `internal/ui/web` and `internal/auth/web`. The SVG is the favicon of
every browser that can show one; the PNG is for the others, the touch icon for a bookmark on the home screen of an
iPhone or iPad. Run it whenever the mark has changed, and commit the PNGs with it: they are not made by the build.

Node 20 or later and Chrome (or Chromium), no packages.

```sh
cd tools/icons    # from the root of the repository
npm run icons

# Chrome somewhere else than /Applications or /usr/bin: name it.
CHROME="/path/to/chrome" npm run icons
```

A PNG has no dark mode: both show the light colors of the mark, whatever scheme the system has.
