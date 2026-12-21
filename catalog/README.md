# The catalog for development

The extensions and themes of this repository as a catalog of files: the catalog the example configuration
(`configs/camus.yaml`) names, so that the editorial UI of a local server shows them under *Extensions → Catalog*, with
their pictures, and installs them from there. It is a folder without signatures (`unsigned: true`): only for
development, never for a server others use. See [*The catalog*](../docs/CONCEPTS.md#the-catalog) and
[CATALOG.md](../docs/CATALOG.md).

## What lies here

* **`<name>-<version>.zip`:** each package of `extensions/` and `themes/`, packed as `camus package pack` packs it, in
  the version of its manifest.
* **`<name>.yaml`:** the page of a package: its pictures, its tags and what changed in a version.
* **`<name>-*.webp`:** the pictures, of the demo site that uses the package (Paper: the demo site with the theme Paper),
  on a screen (1280 × 800) and on a phone (390 × 844), light and, where the theme has it, dark. The first is the one on
  the card. The photos they show are those of the demo sites, with their author, license and source in the `_meta` file
  beside them (`content/sites/*/media/**/_meta/`).

## After a change to an extension or a theme

A test makes sure that every ZIP holds its package as the repository has it now, and that no ZIP of another version or
of a package removed is left. After a change, pack them anew and commit the ZIPs with the change:

```sh
go test ./tools/repotest -run TestTheCatalog -pack
```

When a package looks different, take its pictures anew, with Chrome (see
[tools/catalog-pictures](../tools/catalog-pictures/README.md)), and commit them as well:

```sh
node tools/catalog-pictures/catalog-pictures.js            # all packages, or: … conference paper
```

A new package gets its ZIP the same way, its pictures by a line in that script, and its tags and changes in its page by
hand.

## Installing from it

The packages are installed already: the example configuration mounts `extensions/` and `themes/`, and the demo sites
use them. Installing one from this catalog asks first, since the one there was not installed from a catalog; it then
writes the same files with a `package.yaml`. To try installing from scratch, remove the package first (*Extensions*, or
`DELETE /_camus/api/extensions/{name}`), which only works while no site uses it.
