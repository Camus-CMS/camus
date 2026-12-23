# Contributing to Camus

Camus takes issues and pull requests on GitHub, https://github.com/camus-cms/camus. A question about using Camus goes
to [Q&A in the discussions](https://github.com/camus-cms/camus/discussions/categories/q-a), not into an issue. A
security issue is not one for an issue either: [SECURITY.md](SECURITY.md) says how to report it. Who decides about a
change, and how one becomes a maintainer, [GOVERNANCE.md](GOVERNANCE.md) says; how we treat each other,
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Before you write code

* **A bug:** open an issue with what you did, what you expected and what happened instead, the version or commit you
  run, and the lines of the log around it.
* **A feature or a larger change:** open an issue first and describe it, so that we agree on the way before you spend
  time on the code. Camus is for everyone: a feature is designed for many sites, not around one.
* **A small fix** (a typo, a test, an obvious bug) can go straight to a pull request.

## The Developer Certificate of Origin

Camus is licensed under the [Apache License 2.0](LICENSE), and so is what you contribute (section 5 of the license).
There is no contributor license agreement. Instead, every commit carries a line

```
Signed-off-by: Your Name <you@example.org>
```

with which you certify the [Developer Certificate of Origin 1.1](https://developercertificate.org): that you wrote the
change, or may contribute it under the license of Camus. `git commit -s` adds the line, with the name and address of
your Git configuration; use a name you are known by. A pull request whose commits lack it is not merged. The pull
requests of Dependabot are the exception: a bot certifies nothing, and what they change is the version of a dependency.

## Contributions made with AI

Contributions made with tools of AI and with coding agents are welcome: code, tests, documents and translations. A
person stands behind each of them, and the rules are about that person, not about who typed the lines:

* **You answer for the change.** Look through all of it before you send it, understand what it does and why, and see to
  it that the tests of what it touches and `tools/check.sh --quick` pass; the CI runs the rest.
* **An agent may do the steps for you.** Once you have told it to, for this one change, it may write the commits and
  the description, run `git commit -s` and open the pull request or the issue. The sign-off is still yours: with it you
  certify where all of the change comes from, the generated part included. A long piece that looks familiar may come
  from code under another license; find where it comes from, or have it written anew. An agent that looks for work and
  sends it by itself is not welcome.
* **Say what helped.** A line in the pull request is enough: the tool or the model, and what it was used for. A commit
  that an agent wrote for the most part names it in a trailer, as the agent writes it
  (`Co-Authored-By: <model> <address>`), or as `Assisted-by: <tool and model>`. Help with spelling, grammar or the
  translation of your own words needs no mention, here or anywhere else.
* **Reviews may have help.** An agent may help you answer the review of your pull request, and may review that of
  somebody else where a person asked for it. Read what it wrote before you post it, and sign it with its name:
  `🤖 <agent> (<model>)`. The approval of a maintainer is always that of a person.
* **Issues and discussions are between people.** Say what you saw and what you think; a tool may help you put it into
  words. A bug or a vulnerability that a tool found you have reproduced on Camus as it is, and the issue has the steps.
  One that names code Camus does not have, or that nobody can reproduce, is closed.

Whoever misses one of these rules is told so first, and can put it right. Only a pull request that nobody looked at
before it was sent (tests that do not run, documents that describe what the code does not do) may be closed without a
review in detail. The rules for agents in this repository are in [CLAUDE.md](CLAUDE.md), which [AGENTS.md](AGENTS.md)
points to.

## Build, test, lint

Go 1.26.4 or newer, and Node.js 22.22.2 or a newer 22, 24.15 or a newer 24, or 26 and newer for the tests of the UI
(which jsdom requires) and the checks of JavaScript and CSS.

```sh
# in the root of the repository
go build ./cmd/camus                                     # the server, as ./camus
go test -race ./...                                      # the tests of Go
(cd plugin && go vet ./... && go test ./...)             # the package for plugins, a module of its own
(cd internal/ui/test && npm install && npm test)         # the UI against ./camus (jsdom, no browser)
golangci-lint fmt && golangci-lint run                   # formats and checks Go (.golangci.yml)
npm install && npm run format && npm run lint            # formats and checks JavaScript, CSS, HTML and JSON
tools/check.sh                                           # all checks of the CI (--quick: without the tests)
```

The tests of the UI take `content/`, `themes/` and `extensions/` as Git has them staged: stage a change there before you
run them. [*Conventions*](#conventions) below names the versions of the linters and the rules of the code, and
[CLAUDE.md](CLAUDE.md) sums up those a change misses most often. The CI (`.github/workflows/ci.yml`) runs the same on
every pull request, golangci-lint with the linters of security and correctness, varnamelen, lll and misspell only, and
checks the sign-off of every commit. `tools/check.sh` runs the checks of the CI on your computer,
`tools/check.sh --quick` all but the tests of Go and the UI in seconds; after
`git config core.hooksPath tools/githooks`, Git runs the quick ones before every push.

## Tested and not tested

The UI is tested in more than 400 tests against a real binary (jsdom, `internal/ui/test`): all views, saving, conflicts,
partial publish, rollback, restoring single files and folders, the event schema in the editor, the menu editor of the
navigation (arrows, keys, dragging), the built-in login (login page, setup, user management, password change),
copy/move, uploads, permissions, XSS and direct editing (block editor, round trip editor ↔ Go parser, conflicts, keeping
comments), the marks, links and anchors in the text (in the page and in the form; 400 random texts with marks and links
written by the editor and rendered by the server agree). Patching YAML is tested with more than 200,000 combinations of
file, path and value, taken from the demo content. In addition, Go tests check the backend, CSRF and, statically,
conformity with the CSP (jsdom does not enforce a CSP).

jsdom does not check the **appearance** (it does not render). **Seen in a browser** (Chromium, desktop and phone width)
are all views in English and German and direct editing: typing at the caret, the draft (typed text arriving in it by
itself), the "Draft | Saved" switch with the scroll position, discarding, the toolbars of blocks, elements and columns,
the marks in the text (the buttons, the keys, typing after Ctrl/⌘+B, the toolbar on two rows at phone width, the buttons
above the text field of the form), the link and anchor dialogs in the page and in the form, the settings dialog and the
type menu, the values in the page (a choice, a date, start and end of an event, a link, with their checks), the "More"
menu in tables and event cards in a grid, the menu editor of the navigation (its drop zones with drag events sent by the
page), dragging elements in the page with a real mouse (into another column, with the line and the chip) and moving them
with the arrow keys, the extensions (the job offers and the team on the demo site), the settings of a site in the form
editor (saving, with the home page as the preview), the draft of the form editor (the preview following every change at
its scroll position, the same draft in the page and back in the form, a YAML that is no page, discarding), the question
when leaving the form or the page with a draft (stay, keep, discard), the view "Drafts", the drafts and conflicts in the
content list, deleting a page with a draft, and the setting "always keep drafts". **Unchecked** are Safari and Firefox,
dragging a menu entry with a real mouse (the automation starts no native drag), real touch input (the phone emulation
clicks with a mouse) and accessibility with a screen reader; `node internal/ui/test/snapshot.js <folder>` writes static
snapshots of the views.

Barriers that a program can tell, `tools/a11y` finds: it runs axe-core (the rules of WCAG 2.1, levels A and AA) in
Chrome over every view of the editorial UI, in the light and the dark colors, with the dialogs most often open and the
editor in the page, and over the pages the navigation of every demo site leads to; a view it checks as wide as a phone
must also not be wider than the window (Reflow). `go build -o camus ./cmd/camus` first, then
`cd tools/a11y && npm install && npm run check` (a few words after it check only the views and sites whose
names contain them). It is not part of `tools/check.sh`, as it needs Chrome; run it after a change of the UI or of a
theme, and fix what it finds. What it cannot tell (whether a text makes sense, whether the order of the focus fits) is
tried with a keyboard and a screen reader. A server of the UI tests has the demo sites `blog` and `demo`; a test that
looks at others names them (`sites` of `startServer`), as a publish renders every page of every site and the tests would
take twice as long with all of them.

## Budgets

The CI holds Camus to budgets of size and speed (`tools/budgets/budgets.yaml`): the size of the program for linux/amd64
as the image builds it, how long an editorial and a live server take to start on the demo content, and how long a live
server takes to answer pages (rendered into the release) and a search (rendered on request), each the median of several
measurements. A measurement over its budget fails the job "Budgets of size and speed".

* **They only fall.** Where the measurements of the runner are well under a budget, the summary of the job names the
  lower value, and `go run ./tools/budgets -tighten` writes such values into the file, with room for the noise of the
  machine (a share of the measurement and, for a time, some milliseconds). Times are checked on the runner of the CI
  alone (linux/amd64, with `CI` set), the size everywhere.
* **Raising one is a decision.** A change that has to make Camus bigger or slower raises the budget in the same commit
  and says why in its message: `Budget-Raised: size.camus_bytes: the encoder of AVIF is built in`. The job refuses a
  budget raised since the base of the pull request (on `main`, since the commit before) without such a line.
* **On a computer:** `go run ./tools/budgets` measures and compares in about a minute; with `-times` it checks the times
  there as well.

## Agents as editors

`tools/agent-tests` lets a model that knows nothing of the code go through the editorial UI as an editor: each task of
`tasks.js` in words ("Add the page … to the menu of the site …"), in Chrome, in a Camus of its own on the demo content.
The agent sees the page as a screen reader presents it, from the accessibility tree of Chrome, with a number for each
control, and acts with clicks, keys and text: a control without a name is as lost to it as to a person who cannot see
the screen. Whether a task was done, the content and the API say, not the agent; what it found unclear on the way, it
notes. The report says for each task whether it was done, how the agent ended, its actions, its tokens and its notes.

* **The model** is any service with the chat completions of OpenAI and tools (`AGENT_MODEL_URL`, `AGENT_MODEL`,
  `AGENT_MODEL_KEY`): OpenAI, a gateway before another provider, or Ollama on the computer. A model on the computer may
  need more than the 300 seconds an answer may take: `AGENT_MODEL_SECONDS` gives it more. A request asks for temperature
  0 and at most 8192 tokens an answer, so that a model that writes on without end fails instead of running for ever;
  `AGENT_MODEL_OPTIONS`, an object in JSON, changes that for a service that wants other parameters (see `agent.js`).
  `go build -o camus ./cmd/camus` first, then `cd tools/agent-tests && npm install && npm start` (words after it choose
  the tasks, `--report report.md` writes the report into a file).
* **In the CI** (`.github/workflows/agents.yml`) the agents run once a week and on demand, where the repository names a
  model; the self-test (`npm test`), with a model that follows a script, runs on every change of the agent tests.
* **A model is not a person:** a task it fails may be hard for the model alone, and one it does may still be hard for
  people. Its notes and its actions show where the UI made it search. A new view or flow of the UI gets a task.

## Conventions

* **Code and documentation are English**: comments in the source (Go, JavaScript, CSS, templates, configuration),
  identifiers, the server's error messages and the command line (`camus user`, `camus gc`). The UI speaks English (the
  source language and the default) and German (see [*Languages*](docs/EDITORIAL.md#languages)); the demo content is
  English with German translations, the Kulturkreis German only. The README, the documents in `docs/`, CONTRIBUTING,
  SECURITY, GOVERNANCE and CODE_OF_CONDUCT exist in English (`*.md`) and German (`*.de.md`); both are maintained
  together.
* **Comments explain the why**: every package starts with an overview (its job, how it fits with the others), and every
  non-trivial function with a sentence about its purpose and peculiarities.
* **Descriptive names**: local variables are named after their role (`contentSite`, `pageModel`, `resourcePath`), not
  after their type or a single letter. One letter only for what is used right away (within five lines) and for the usual
  ones: loop counters (`i`, `j`, `k`), coordinates (`x`, `y`), receivers, `t` in tests, `w` and `r` in HTTP handlers,
  and in the scripts `h` (builds an element), `t` (translates) and `e` (an event or an error). varnamelen (Go) and the
  rule `camus/short-names` (ESLint) check it, in the CI as well.
* **Scripts of the UI**: classic scripts without a build step that share `window.Camus`. Each one takes at its top, in
  one `const { … } = C;`, what the scripts before it add, and adds its own at its end; what the app adds last
  (`js/app.js`, the router) is read as `C.name` when needed. `index.html` loads them in that order, and a test checks
  it. The editor of direct editing (`inline/*.js`, started by `inline.js`) shares `window.Camus.inline` the same way.
* **Formatting and linting**: Go with golangci-lint v2 (`.golangci.yml`; install it with
  `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`): `golangci-lint fmt` formats (gofumpt,
  goimports), `golangci-lint run` checks (among others lines up to 120 characters). JavaScript, CSS, HTML and JSON with
  Prettier and ESLint (`.prettierrc.json`, `eslint.config.mjs`, versions in `package.json`): `npm install` once in the
  root of the repository, then `npm run format` and `npm run lint`. Go templates that Prettier cannot read (`{{…}}` in
  an attribute) are listed in `.prettierignore`.
* **120 characters a line, comments and documents too**: Prettier does not wrap comments, and nothing wraps Markdown or
  YAML. The comments of the scripts, styles, templates and YAML files and the prose of the documents are wrapped at 120
  characters by hand, Markdown at a space outside code spans, and never so that a line begins with what Markdown reads
  as a list, a heading, a quote, a table or HTML. A comment that would make a line of code longer goes above it; tables,
  code blocks and a YAML key with its comment may be longer. A dollar sign in a document is written `\$` outside code:
  GitHub, GitLab and many previews read the text between two of them as a formula, set in one line, which breaks a
  table. Tests of the repository check both (`tools/repotest/lines_test.go`).
* **Accessible UI and themes**: the editorial UI and the themes keep to WCAG 2.1, levels A and AA. Every button, link
  and field has a name, and the name of a button holds the text it shows; text keeps a contrast of 4.5:1 to its
  background, in the light and the dark colors; headings go down one level at a time; a modal dialog has `role="dialog"`
  and `aria-modal="true"`, and `js/dialogs.js` keeps the keyboard in it and makes the page behind it inert. A color of
  the dark scheme goes into a block of its own (`@media (prefers-color-scheme: dark)`), not into `light-dark()`, which
  Safari 18 resolved by the system again once a link had opened another tab. A column of a grid of the editorial UI that
  shares the width is `minmax(0, 1fr)`, not `1fr`, which is at least as wide as its widest content and pushed a narrow
  form out of its pane. Tests of the repository check both (`tools/repotest/styles_test.go`). `tools/a11y` finds what a
  program can tell (see *Tested and not tested*).
* **CI**: [.github/workflows/ci.yml](.github/workflows/ci.yml) runs the tests on every push to `main` and every pull
  request, with the linters of security, correctness, names, width and spelling, Prettier and ESLint, `helm lint` and,
  for a pull request, the sign-off of every commit (see [*The Developer Certificate of
  Origin*](#the-developer-certificate-of-origin)). Dependabot proposes the updates of Go, npm, the actions and the base
  images once a week ([.github/dependabot.yml](.github/dependabot.yml)); the actions are pinned to the commit of their
  release.

## The change

* **English first.** Code, comments, messages and documentation are English (American spelling); the UI and the
  documents that have a German version (`*.de.md`, the German texts of the UI) get it in the same change.
* **Comments explain the why**, names say what a thing holds (see *Conventions* below).
* **Tests:** a fix comes with a test that fails without it; a feature with tests of what it promises. What a test
  makes up (titles, names, paths, texts) is English, unless the test is about German content; the UI tests read the
  German texts of the UI.
* **Documentation:** what changes for administrators goes into the document in `docs/` it belongs to (the README says
  only what Camus is and how to try it, and lists the documents), what changes for editors into the handbook
  (`docs/HANDBOOK.md`), in the same change. A changed handbook makes its site and PDFs anew (`tools/handbook-site`,
  `tools/handbook-pdf`), a changed view of the UI the screenshots of the handbook and of the README that show it
  (`tools/handbook-shots`), a changed extension or theme its package in `catalog/`
  (`go test ./tools/repotest -run TestTheCatalog -pack`).
* **Commits:** a subject line that says what is now true, and a body that says why, wrapped by hand. One subject per
  commit; a pull request may have several.
* **Dependencies:** a new one needs a reason, a license compatible with Apache 2.0, and its notice in
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). A fix of our own to a dependency lives in `third_party/` (see its
  README).
