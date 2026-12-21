# Camus Core

The rules of a change are in [CONTRIBUTING.md](CONTRIBUTING.md); these are the ones a change misses most often. Keep to
them while you write, not after a check has failed: the checks at the end only find what was missed, and every miss
costs a round of fixing, testing and committing again.

## While writing

* **English, American spelling** (color, license, program, organization; "cancelled" stays) in code, comments, error
  messages, commit messages and documents. German only as a translation: the documents `*.de.md`, the German texts of
  the UI (`internal/langpack/builtin/de/`), the demo content below `de/`, and the site Kulturkreis, which is German.
* **A document and its German version change together:** the README, CONTRIBUTING, SECURITY, GOVERNANCE, CODE_OF_CONDUCT
  and every document in `docs/` exist as `*.md` and `*.de.md`, with the same sections and the same links. What changes
  for administrators goes into the document in `docs/` it belongs to, what changes for editors into the handbook
  (`docs/HANDBOOK.md`), in the same commit. A new document goes into `llms.txt`, and a change of what a party may do (a
  new endpoint, a right, what reaches the live servers) into the threat model (`docs/THREATS.md`).
* **At most 120 characters a line**, in every kind of file:
  * Go: lll checks it, comments included.
  * JavaScript, CSS, HTML and JSON: Prettier formats the code to 120 (long strings and the keys of texts may stay
    longer), but never wraps a comment: wrap comments by hand. A comment that would make a line of code too long goes
    on a line of its own above it.
  * Go templates (`*.gohtml`, the pages of `internal/visitor/web`): the comments, by hand.
  * Markdown: the prose is wrapped at 120, at a space outside code spans. A continuation line never begins with `-`,
    `*`, `+`, `1.`, `#`, `>`, `|` or `<`, which Markdown would read as something else. Tables, headings, code blocks and
    lone images may be longer.
  * YAML: the comments. A key with its comment after it, commented out or not, may be longer.
  * Everywhere: a comment laid out in columns (a table) and a word longer than a line (an address) may be longer.
* **A dollar sign in Markdown is `\$`** outside code: GitHub, GitLab and many previews read the text between two dollar
  signs as a formula, set in one line, which breaks a table (`tools/repotest/lines_test.go` checks it).
* **Names say what a thing holds:** `resourcePath`, `pageModel`, not `p` or `pm`. One letter only for what is used
  within five lines and for the usual ones: `i`, `j`, `k`, `x`, `y`, receivers, `t` in tests, `w` and `r` in HTTP
  handlers, and in the scripts `h`, `t` and `e`. varnamelen (Go) and the ESLint rule `camus/short-names` check it.
* **Comments explain the why:** an overview at the top of every package, a sentence on every function that is not
  trivial.
* **Test data is English:** the titles, names, paths and texts a test makes up are English, unless the test is about
  German (a translation, the German search, the site Kulturkreis). The UI tests read the German texts of the UI
  (`internal/ui/test/harness.js`), so the labels they look for are German.
* **Prettier cannot read Go templates** with `{{…}}` in an attribute: a new one goes into `.prettierignore`, beside the
  others there.
* **The editorial UI and the themes keep to WCAG 2.1 AA:** every button, link and field has a name, and the name of a
  button holds the text it shows; text keeps a contrast of 4.5:1 to its background, in the light and the dark colors;
  headings go down one level at a time; a modal dialog has `role="dialog"` and `aria-modal="true"`, and
  `js/dialogs.js` keeps the keyboard in it. A color of the dark scheme goes into a block of its own, never into
  `light-dark()`, which Safari 18 resolves by the system again after a link opened another tab. A column of a grid
  of the UI that shares the width is `minmax(0, 1fr)`, never a bare `1fr`, which grows to its widest content.
* **Tests:** a fix comes with a test that fails without it, a feature with tests of what it promises.
* **A new dependency** needs a license compatible with Apache 2.0 and its notice in `THIRD_PARTY_NOTICES.md`.
* **Commits:** a subject line that says what is now true, a body that says why.

## After a change

* **The handbook** (`docs/HANDBOOK.md`, `docs/HANDBOOK.de.md`): `node tools/handbook-site/handbook-site.js` makes the
  site `content/sites/handbook` anew, `cd tools/handbook-pdf && npm install && npm run pdf` the PDFs in `docs/` (with
  Chrome). Commit both with the handbook.
* **The editorial UI, as a screenshot of the handbook shows it:** `cd tools/handbook-shots && npm install && npm run
  shots` makes the screenshots in `docs/images` and the two of the README in `docs/readme` anew (after
  `go build -o camus ./cmd/camus`; `npm run shots -- <words>` only those whose names contain one), then the handbook
  site and the PDFs as above. Commit them with the change.
* **An extension or a theme** (`extensions/`, `themes/`): `go test ./tools/repotest -run TestTheCatalog -pack` packs
  `catalog/*.zip` anew.
* **The editorial UI or a theme:** `cd tools/a11y && npm install && npm run check` checks them for barriers in Chrome,
  after `go build -o camus ./cmd/camus` (`npm run check -- <words>` only the views and sites whose names contain one of
  them); fix what it finds.
* **A change that may make Camus bigger or slower** (a dependency, work at the start, the path of an answer):
  `go run ./tools/budgets` measures it against the budgets of the CI; one raised takes a line
  `Budget-Raised: <name>: <why>` in the commit (see *Budgets* in CONTRIBUTING.md). **A new view or flow of the UI:** a
  task for the agents in `tools/agent-tests/tasks.js`.
* **Demo content, themes or extensions before the UI tests:** `git add` them first; the UI tests take `content/`,
  `themes/` and `extensions/` from the Git index.

## Before a commit

`tools/check.sh` runs what the CI runs: gofmt, go vet and the linters of the CI in both modules (lll and misspell
among them), the tests of Go with the race detector, the UI tests, Prettier, ESLint and `helm lint`.
`tools/check.sh --quick` leaves out the tests of Go and of the UI, which take minutes, and takes seconds; run the tests
of what you changed yourself. The tests in `tools/repotest` (`lines_test.go`, `styles_test.go`) check the width of
documents and comments, that no style sets a color with `light-dark()` and no grid of the UI a column of a bare
`1fr`, that the handbook site is what the handbooks make, and that GitHub can read its workflows
(`workflows_test.go`), which nothing else reads before they run there.

`git config core.hooksPath tools/githooks` turns on the hook that runs `tools/check.sh --quick` before every push.
