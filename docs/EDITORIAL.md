# The editorial UI

**English** · [Deutsch](EDITORIAL.de.md)

The editorial UI as administrators and developers see it: its views one by one, its languages and the language packs,
copying and moving pages, and editing directly in the page. How editors work with it, task by task, the
[handbook](HANDBOOK.md) says.

How to work with it, task by task, is in the [editorial handbook](HANDBOOK.md); this section describes how it is built.

In `editorial` mode a web UI runs at **`/_camus/ui/`** (role `editor`). It is plain HTML/CSS/JS without a build step and
without dependencies, embedded in the binary (`internal/ui/web`), and uses the admin API exclusively. It follows
Material Design 3 in CSS of its own (light and dark after the system setting, Material icons as inline SVG): the areas
are in a navigation rail on the left, in a narrow window and on a phone held across (lower than 500 pixels) in a drawer
behind the menu button, and the views use the width of the window, never more: a table wider than that first wraps the
buttons of its rows and then folds, each row a block with the head of its column in front of every value (only the list
of the content, which has a narrow form of its own, scrolls sideways within itself). The icons are Google's Material
Icons under the Apache License 2.0; their notice and the license text are in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md). Areas:

| Area | What you do |
|---|---|
| **Dashboard** | Where the UI opens unless the user's settings name another start area: what waits for them, in cards that each load on their own and lead to their area. **For your decision** the requests they may approve, an emergency and what is overdue first (only for who decides about requests); **My tasks** the open tasks for them, the overdue ones first, with "New task"; **My drafts** the last changed drafts; **My requests** what they submitted and waits, and what others decided about their requests in the last 14 days, a rejection with its reason (only where there is any); **Not published yet** the changes by site; **Live** what goes live at a time and what went live last; **Hints** what Camus finds lacking, by kind; **My preview links** the links they made that still work, the one that ends first on top, to copy or withdraw (only where there are any); **Comments that wait** the comments of visitors that wait for approval, the oldest first (only for who moderates a site that takes comments, and only where there are any); where the live servers count the visits, those of the last 7 days; and what the views a program adds count (their `nav.count`, see *Views of a program of its own* below) and, for administrators, the news of the catalogs. Inside a workspace a line says so. |
| **Changes** | What is new/changed/deleted compared with the live state? Grouped by site, theme and extension; in a site its parts (the first level below its root) and single changes can be ticked, a part half ticked when only some of its changes are, with "Select all" and "Deselect all", "Check & publish" (dry run → summary with a note, suggested from the changes or written by the AI service where the sites use it for writing, see [*AI assistance*](AI.md) → live), "Publish everything". Groups ticked in their titles go live together in one publish: every publish is checked with everything else as it is live, so a theme and an extension that need each other (after an update that changed both, for example) can only go live together, without the rest. Broken references and theme problems appear with their location and a link to edit them. Without the role `publisher`, and for everybody where an approval is required, the same buttons submit for approval ("Check & submit", "Submit everything for approval"); an emergency role may still publish at once, with a reason (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)). What was submitted says so ("waits for approval", per group, part and file) and is not submitted twice: a group that waits as a whole leads to its request instead; a file changed since it was submitted can be submitted anew, which replaces the request. The dialog asks when it goes live: now, or at a time ("Schedule", or submitted for that time; see [*Scheduled publishing*](CONCEPTS.md#scheduled-publishing)). What waits for its time says so ("goes live on …", "scheduled"), and a publish that leaves it out names it (one the user does not see, by its time alone), with the choice to take it along. |
| **Workspaces** | The parts of sites that groups of editors change apart from the working tree (see [*Workspaces*](CONCEPTS.md#workspaces)), each with its site, its folders and pages, its members and how many changes and conflicts it has: work in one ("Work here", or the switch in the top bar, which marks the frame while one is chosen; "Back to the working tree"), its changes with who made them and when, a conflict kept, merged field by field (a text line by line, choosing where both changed the same lines) or given up, changes taken into the working tree or discarded, one by one or all; a publisher creates, changes and deletes them. Inside a workspace, a page outside its paths says so in the editor, and **Changes** shows the changes of the workspace. The rail shows the entry to publishers and to the members of a workspace. |
| **Approvals** | The four-eyes approval: the requests that wait, each with who submitted it, who wrote its changes, files changed outside of Camus and what it changes (each change leads to the review of the request, see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)); approve (it goes live), reject with a reason, withdraw one's own; where rules ask for several approvals, which it needs and who gave them so far; an emergency to be confirmed; requests with a time, which say when they go live and can be moved to another time or made live now ([*Scheduled publishing*](CONCEPTS.md#scheduled-publishing)); below, what was decided, a request that missed its time with the reason. A request one may not decide says why. The rail counts the requests the user may decide. |
| **Content** | Folder view per site with titles and status (in the root also the navigation, the settings of the site and the not-found page, see [*Search engines*](SITES.md#search-engines)) (new/changed/deleted, and the user's **draft** of a page, red when the page was saved since it began or is gone; a folder counts the drafts in it), new page (every type of the site, preset from its schema), upload files (also by drag & drop), delete with reference protection, and the **More ▾** menu to copy, duplicate, rename and move. |
| **Page editor** | **Form** (nested fields, lists, groups, running text edited as it looks, with the block editor of the page (see *Block editor* below), a reference dialog for pages/media, image preview; the navigation as a menu and the settings of a site, see below) **or YAML**; switching without data loss. Both keep the comments and the formatting of the file: the form writes only the entries that changed (a block of running text stays a block, a list in brackets stays in brackets), and only where a change cannot be written in its place safely (a file laid out in an unusual way) is the page written anew, which the editor then says. Every change goes into the user's **draft** of the page a moment after the last keystroke (at once when the focus leaves a field), and the preview beside the form shows it (the handle between them shares the width, remembered in the browser; a double click restores the default; where the window is too narrow for both, below 1000 pixels, the preview is a third tab beside Form and YAML instead of the button "Preview"); **Save** (Ctrl+S) makes the draft the page, **Discard** throws it away, and leaving the editor with a draft asks whether to keep it or throw it away (unless the user always keeps drafts, see the user settings). The settings of a site are saved directly. The button "Edit in the page" opens the page in its real view, see below. |
| **Drafts** | Every page the user keeps a draft of, from the form or from editing in the page, with its last change and whether the page was saved since the draft began or is gone; edit, open in the page, save (asking first on a conflict) or discard each one. The rail shows how many there are. |
| **Tasks** | What is to be done in the editorial team, about a page, a file, a folder, a site or the library, or about nothing in particular: for a person, for anybody with a role or nobody in particular, with a due day, a state (open, in progress, completed), comments and a history. Lists "For me", "All open", "Created by me" and "Completed", narrowed to a site or to tasks about nothing in particular; new ones also through **More ▾** of a row in the content view, in the editor and in the details of a file (see *Tasks* below). The rail counts the user's open tasks. Beside them the **hints**: what Camus notices itself, each with the way to fix it, to be taken over as a task. |
| **Comments** | What visitors wrote below the pages of a site, for who moderates it: its publishers, the role `moderator` and the administrators (only where a site they moderate takes comments, see [*Comments*](SITES.md#comments)): **Waiting**, **Shown**, **Refused** and **Reported**, each comment with its page, its writer with the address, its text and when, what the AI service found where it checks the comments, and the reports of the visitors; **Approve**, **Keep it** (one that shows and was reported), **Refuse as spam**, **Refuse: against the rules**, **Reply** as the editorial team, **Block the writer** and **Delete**; below, the block list with **Unblock**. Whoever only moderates sees this view alone. |
| **Media** | Grid with preview by folder, search (by name and tag), upload, "Copy reference" (`ref:/media/…`), delete with reference protection. Uploads go to the folder chosen in the tree of the folders beside the files, which stays in view while they scroll (on a phone a drawer, opened from a bar above the files that stays in view, names the folder chosen and holds Upload; the bar of the chosen files stays at the bottom there): the folders that hold files, the default `/media` and the folder chosen, but not one that holds only pages (files go beside pages through "Upload files" in Content); `/media` by default, remembered per site in the browser, and scrolled to in the tree; "New folder" makes a subfolder of it and chooses it. Or they go to the folder the files are dropped on. **Tags** ("Schlagwörter") on files and folders (see Media below): set in a dialog on the card or the folder head, with the tags of the site's pages, files and folders as suggestions; several chosen files get tags or lose them at once. **Library**: a source of its own beside the site, with the same view, for the files every site can use (see [*The library*](CONCEPTS.md#the-library)); the pickers of the form and the page offer it as well. Chips above the grid filter by tag (several: all of them; "Ohne Schlagwörter": what has none); a folder with the chosen tags shows with everything in it, and files uploaded while the view is filtered get its tags. The picker of the form and the image picker in the page filter by tags too, and show the files as a **list** or **by folder** (a tree of the folders that hold files, with how many, beside the files of the one chosen and the way back up above them; at first the tree shows only the way to the chosen folder and what lies directly in it, a click on a folder chooses and opens it, the arrow before it only opens or closes it; the search finds files in every folder). The choice of the view and the folder chosen last stay in the browser (per site and for the library). Both sort the files as a person expects ("Bild 2" before "Bild 10", capitals and small letters together, a folder before the files beside it) and show at most 200 at once, saying how many there are. The page pickers (a link, a related page) show the pages the same way, as a list or by folder (where they lie in the site; the page of a folder first in it, the others by title). **Details** ("Angaben") of a file: its title (of a document, for the search), description, caption, credit, rights and expiry besides the tags (only the fields for its kind: a PDF has no image description), what the file says about itself (IPTC/XMP) to take over, and the pages that use it, as links. Chips on every card say what it lacks: "Keine Bildbeschreibung" (a page shows it without a description), "Nutzbar bis …" (its rights end within 30 days) or "Abgelaufen", and on how many pages it is ("Nicht verwendet"); "Anzeigen" narrows the view to such files (`#/media/<site>?show=attention`, `undescribed`, `unused`, `expiring`). Several chosen files take over what they say at once. The overview of changes says for every site with changes what its media lack, with a link there (see Media below and [DAM.md](DAM.md)). |
| **Extensions** | Which site uses which theme and extensions (with a link to its settings), the available themes and the installed extensions, each with the upload of one as a ZIP (the name comes from the file, without its version: `club-1.2.0.zip` is `club`), and with the license, the versions of Camus and the homepage a package names. |
| **Search** | The pages and documents (PDF, Word, …) of every site, or of one, that a query finds, as they are saved: title and passage with the words found marked, the site, the language, "Not in the search of the site" for what the search of a site leaves out; each opens in the editor or in the page. **What visitors search for**: the queries searched most on the live sites and those that found nothing. Above both, how the search of the live sites stands, and **Rebuild the search** (see [*Search*](SITES.md#search)). |
| **Releases** | History ("what was live when", with approvals, emergencies and scheduled activations marked), changes per release, switch live (rollback; where an approval is required only to a release that was live before), restore into the working tree. With `live.notify`, above it how many live servers serve the release that went live last, and those that do not (see [*Live servers hear of every release*](OPERATIONS.md#live-servers-hear-of-every-release)). |
| **Sites** (admin) | The sites of the site store with their hosts, time zone, public address and theme: create, change, take off the net, rename and delete them (see [*Sites*](SETUP.md#sites) above), export one and fill one with an export of Camus or the content of a site of WordPress or TYPO3 (see [*Export and import*](#export-and-import), [*Coming from WordPress*](#coming-from-wordpress) and [*Coming from TYPO3*](#coming-from-typo3) below). |
| **Maintenance** (admin) | Garbage collection with a dry run. |

* **Restoring deleted things:** A single file or folder can be brought back from a release into the working tree without
  restoring the whole release. Entry points: every deleted file under **Changes** (from the live state), deleted pages
  and folders in the **content list**, and **Releases → "Files …"** for any release (browse folders, each entry
  *missing* / *differs* / *same*). The flow is always: a dry run shows what happens, then you confirm. By default **what
  is missing comes back, what differs stays untouched**; only an explicit consent ("reset", red button) overwrites
  changes in the working tree. Files that exist only in the working tree are never touched. Before the first write
  **all** files are checked (permission, valid models); if one fails, nothing is written. Only `admin` may bring back
  theme files and a site's `_site.yaml` (themes run in the origin of the editorial UI, and `_site.yaml` chooses the
  theme). The same holds for every editing endpoint (`/resources`, `/models`, copy/move, folders, elements, media): for
  anyone else they answer `403`. So does **Restore** of a whole release under **Releases**
  (`POST /_camus/api/releases/{id}/checkout`, with `?prune=true` removing what the release does not hold): where it
  would change a site definition, a theme, an extension or a `_site.yaml`, it writes nothing for anyone else and names
  the files. It changes the working tree only: it is live only after publishing. API:
  `POST /_camus/api/releases/{id}/restore` (`{"path": "/sites/blog/posts", "overwrite": false, "dry_run": true}`) and
  `GET /_camus/api/releases/{id}/tree?path=…`. What is in no release comes back from the trash, for some days (see
  *Trash* below).
* **New folder and delete folder** (content view). **New folder** creates a real, empty folder (a name of letters,
  digits, `-` and `_`, made safe like a page name); you land in it and can put pages and media there. Empty folders are
  not content: publishing leaves them out, they only exist for the editor. A storage without directories of its own (the
  SQL driver, a bucket) answers `501`; there a folder comes into being with its first page. **Delete** on a folder row
  shows first what goes (pages, media, the files) and then deletes the folder with everything in it. Pages **outside**
  the folder that still `ref:` something in it block the deletion and are named (pages inside the folder that refer to
  each other do not count), as for a single page; pages that use the folder as the `source` of a list element do not
  block but are named as a warning (they would show nothing afterwards). The site root and a folder with a `.git` inside
  cannot be deleted from here. What was live stays live until the next publish and can be brought back with *Restore*;
  everything that went waits in the trash as well (see *Trash* below). API: `POST /_camus/api/folders`
  (`{"path": "/sites/blog/guides"}`, role `editor`) and `POST /_camus/api/folders/delete` (`{"path", "dry_run"}`; the
  answer lists `files`, `pages`, `media`, `referrers`, `uses`, `blocked`, and `trash` or `too_large_for_trash`; `409`
  while referenced). The entries chosen in the content list go the same way, together: `POST /_camus/api/files/delete`
  (`{"paths", "dry_run"}`, pages, files and folders) answers with the same lists, the `paths` it deletes and, once done,
  `deleted` with the `trash` of each; references among them do not count, and one path that cannot go keeps all.
* **Taking changes back (the undo for what is not published yet):** a changed page, medium or folder has **More ▾ → Undo
  changes …** in the content list, and a changed page has an **Undo** button in the overview of changes. It puts the
  file (for a folder: everything changed in it) back to the state that is live, after a preview that names the files; it
  is the restore flow above with the reset preselected. Pages that are new (not live yet) have nothing to go back to and
  stay; without an active release nothing is offered. What is deleted comes back from the trash (see *Trash* below);
  there is no undo for other single actions.
* **History of a page:** the published states of a page, newest first: every release in which it came, changed or went,
  with its date, author and note, and which one is live; above them a state submitted for approval that waits ("waits
  for approval"; a release that never went live otherwise, rejected, withdrawn or replaced, is no state of the page),
  and on top the working state ("submitted" where it is the one that waits), also where it is as live. The working state
  and a waiting state are compared with the live one at first, as their labels describe them (where the working state is
  as live it then shows no differences); any other state with the one before it. Any older state, or nothing, can be
  chosen instead. It is compared **field by field** under the names of the form (a value as old → new, a long text word
  by word, content elements that came, went, changed or moved), **line by line** in the YAML (at first as the form
  writes it, so that quotes, line breaks and the form of lists do not count; "Ignore formatting" switches that off), or
  **side by side** as the pages look, over the whole width: each rendered with the theme of its release, the working
  state as the saved page; both scroll together unless that is switched off. Entry points: **More ▾ → History** in the
  page editor and in the content list (for pages that were published, and for every page where the saves are kept), and
  **History** beside a changed or deleted page in the overview of changes; the way back leads to where the history was
  opened (the content list in its folder, the changes, the editor). A deleted page keeps its history. Where the audit
  keeps the content of every save (`audit.ContentKeeper`, see [*Audit events*](OPERATIONS.md#audit-events); Camus itself
  keeps none), the **saves** come in between, by their time: each with its date and who saved it, compared like any
  other state, side by side among the other pages as they are now; in a workspace those of the workspace. Otherwise only
  published states count: what was saved in between and replaced before the next publish is kept nowhere. API:
  `GET /_camus/api/history/{path}` (the versions, newest first, with `live` and `working`: `same`, `modified`, `added`,
  `deleted` or `absent`; `saves`, newest first, each with `saved_at`, `user`, `kind` and `state`, the SHA-256 of what it
  saved, empty without them), `GET /_camus/api/releases/{id}/models/{path}` (the page as the release holds it, in the
  form of `GET /models`) and `GET /_camus/api/saves/{sha256}/models/{path}` (the page as that save of it wrote it,
  checked against its hash); the page as a release shows it is at
  `/_camus/preview-release/{release}/{site}/{public path}` (role `editor`, or deciding about requests, see [*Four-eyes
  approval*](CONCEPTS.md#four-eyes-approval); its links stay in that release, like those of the audit server), as a save
  wrote it at `/_camus/preview/{site}/{public path}?camus-state={sha256}` (role `editor`).
* **The "More" menu:** its list is placed relative to the window, not to its row: it opens downwards, for the last rows
  upwards, always stays inside the window, is never cut off by the table, and closes on scroll. The **home page** has
  the menu too (copy and duplicate; "Rename / Move" is grayed out, as the server requires); `_site.yaml` and
  `_navigation.yaml` have none.
* **Concurrent editing:** The editor remembers the version of the file (or of the draft). If somebody else has saved
  before the draft began, or another window changed the draft, writing into it (409) asks: reload, or deliberately keep
  your own version; if somebody saved since the draft began, saving offers to merge the two (field by field, a text line
  by line) or to replace the page with the draft. New pages never overwrite an existing one.
* **General editor, typed inputs:** for a type without a schema the editor looks at what a text is: a date
  (`2026-09-20`) gets the browser's date picker, a time of day (`2026-10-24T19:00`) the date-and-time picker, a long
  text a text area, a **reference** (a value starting with `ref:/`, or a field called `image`, `url`, `link`, `href`,
  `src`, `cover`, `logo`, `file`, …) the link picker with a thumbnail for images, and everything else (a label, a name)
  a plain field. The link button is not next to every text any more.
* **Navigation as a menu:** a model of type `navigation` (the site's `_navigation.yaml`: `fields.items`, each entry with
  `label`, `url` and perhaps `children`) gets an editor of its own instead of nested groups: one row per entry with its
  label and link, the entries of a submenu indented below their entry. **+ Page …** chooses a page and takes its title
  as the label (a label that was empty or the old page's title follows a newly chosen page, one written by hand stays);
  **+ Link** is for an address outside the site; the address field suggests the pages of the site. An entry moves with
  **↑ ↓**, **→** puts it in the submenu of the entry above, **←** takes it out; the same with the arrow keys on its
  handle **⋮⋮**, or by dragging the handle (upper part of a row: before it, lower part: after it, middle: into its
  submenu; below the last entry: at the end). The editor nests one level deep, as Aurora shows it; deeper entries in a
  file are shown and can be moved up. Each row says what is missing: a label, a link (an entry without one is not shown,
  or only opens its submenu), or a page at the address (publishing would be refused). Keys of an entry other than
  `label`, `url` and `children` and other fields stay as they are. The preview shows the home page with the draft of the
  navigation; the type and the shared metadata (a date) are not offered. The content list names the file
  **Navigation**. A navigation whose entries are not all of this shape stays with the general editor, with a note.
* **Form without data loss:** The server converts YAML ↔ JSON preserving the order of keys (`/_camus/api/convert`);
  unknown fields are kept. **Comments are lost with a change in form mode** (the UI warns about it and leaves them
  untouched in YAML mode). Keys that look like whole numbers ("2024") can be reordered in the form (JavaScript objects).
* **"In page" opens the real address of the site.** `/_camus/open/{site}/{path}` redirects to the **first configured
  host** of the site, with the query of the request (scheme and port of the current request are kept; `https` only if
  the proxy reports it and is trusted). If the editor already came in through a host of the site, the path is enough. If
  the site has no concrete host (none, or only `*.example.org`), a cookie selects the site on the current host. With the
  built-in login the session cookie belongs to **one** host: you sign in once on the host of the site. An editorial
  server with an address of its own, whose sites' hosts lead to the live servers (`editorial.own_host: true` in the
  configuration), always stays on its address and selects the site with the cookie.
* **Previewing several sites:** The site is otherwise determined by the host. `/_camus/preview/{site}/{path}` chooses it
  explicitly, independent of the host, and every link the page generates (theme files, media, other pages) points under
  `/_camus/preview/{site}/` as well, so the preview shows the right site even when the editorial UI runs on a host of
  another site or of none (`localhost`). It also remembers the site in the cookie `camus_site` (HTML only) for plain
  paths on a host that is not assigned to any site, except its root, which leads to the UI (see
  [*Sites*](SETUP.md#sites)); a host that is explicitly assigned to a site takes precedence there. The preview runs the
  site's theme (and thus its scripts) in the origin of the editorial UI: themes can therefore only be uploaded by
  `admin`.
* **Security:** strict CSP (`script-src 'self'`, no inline code, no `eval`); all content is inserted as text (no
  `innerHTML`, secured by a test). Writing API calls are checked against **CSRF** (`Sec-Fetch-Site`, otherwise
  `Origin`), `curl` works unchanged. The server still enforces permissions; the UI only blocks actions in addition.
* **Login endpoints:** `GET /_camus/login`, `GET /_camus/setup?token=…` (pages), `GET /_camus/auth/info`,
  `POST /_camus/auth/login|logout|password|setup` (JSON). **Users** (role `admin`, only with the built-in login):
  `GET|POST /_camus/api/users`, `PATCH|DELETE /_camus/api/users/{name}`, `POST /_camus/api/users/{name}/reset-password`,
  `DELETE /_camus/api/users/{name}/second-factor`. **Second factor** (see [*Second factor and
  passkeys*](SETUP.md#second-factor-and-passkeys)): `POST /_camus/auth/login/code`, `GET /_camus/auth/second-factor`,
  `POST /_camus/auth/second-factor/begin`, `POST /_camus/auth/second-factor` (the first code),
  `POST /_camus/auth/second-factor/remove`. **Passkeys:** `POST /_camus/auth/passkey/begin|login` (a passkey alone),
  `POST /_camus/auth/passkey/second|second/new` (after the password), `POST /_camus/auth/passkey/add/begin|add|remove`
  (My account). **Groups:** `GET /_camus/api/groups` (role `publisher`), `POST /_camus/api/groups`,
  `PATCH|DELETE /_camus/api/groups/{name}` (role `admin`), see [*Groups*](SETUP.md#groups).
* **Copy/move:** `POST /_camus/api/files/copy`, `POST /_camus/api/files/move` (see above).
* **User settings:** what each person chooses for the UI for themselves, under "My account" (color scheme and language
  also in the top bar, in a narrow window at the foot of the menu, where the top bar keeps to one line): the **color
  scheme** (system setting, light or dark), the **language** (see "Languages"), the **start site** (the site the UI
  chooses when it opens; otherwise the default site of the configuration) and the
  **start area** (the dashboard, changes, content, media, tasks, extensions or releases; content and media of the start
  site; the dashboard unless one is chosen), where the UI opens without an address, whether to **always keep drafts when
  leaving the editor** (otherwise leaving the form or a page edited in place with a draft asks; the question can set it
  too), and, where the server sends any, which **e-mails** they get (see [*E-mails to the
  editors*](SETUP.md#e-mails-to-the-editors)). They are kept on the server with the user, whatever way they sign in
  (built-in login, gateway, development user), so they apply in every browser. The browser also remembers color scheme
  and language to show them before the server answers (the color scheme in `localStorage`, key `camus.theme`; the
  language in the cookie `camus_lang`, path `/_camus/`, from which the server sends the texts of the language); the
  sign-in pages and the bar of direct editing follow them. The site chosen in the top bar while working belongs to the
  browser tab (`sessionStorage`, key `camus.site`), so two tabs can work on two sites and the next one starts at the
  start site again. Storage: `user_settings` in the configuration (default `{driver: fs, dir: ./data/user-settings}`),
  set up like `drafts` (`fs`, `mem`, `sql`; not in a mount, not in the drafts' storage); one JSON file per user, named
  by the SHA-256 of the user name. `GET /_camus/api/me` returns `settings`
  (`{"theme": "system"|"light"|"dark", "language": "en"|"de"|"", "start_site": "<site>"|"", "start_view": "dashboard"|…, "keep_drafts": false, "mail_off": {…}, "mail_digest": {…}, "digest_at": "07:00", "digest_zone": ""}`,
  the e-mails as under [*E-mails to the editors*](SETUP.md#e-mails-to-the-editors)), `PATCH /_camus/api/me/settings`
  changes them (no role needed; what is left out stays; `""` resets language, start site and the time zone of the e-mail
  a day).
* **Tasks:** everybody with the role `editor` sees every task, creates tasks, changes, takes on, comments and completes
  them; only who created a task, or an administrator, may delete it. A task has a title, a text, a **subject** (the
  resource path of a page, a file, a folder or the root of a site or of the library; empty: about nothing in
  particular), a person (`assignee`) **or** a role (`role`) it is for, a due day (`due`) and a state (`open`, `doing`,
  `done`). Its **history** records who created it, commented it and changed which field (the last 500 entries; a change
  of the text without its content). The subject must exist when the task is created; when it moves or is renamed (a
  folder above it, or the site whose folder moves along, as well), the task goes along, on a copy it stays with the
  original, and once it is deleted the task says so (`subject_info.missing`). "For me" are the tasks that are not done
  and are given to the user or to one of their roles. Tasks are work on the content, not content: no release holds them.
  Storage: `tasks` in the configuration (default `{driver: fs, dir: ./data/tasks}`), set up like `drafts` (`fs`, `mem`,
  `sql`; not in a mount, not in the storage of the drafts, the user settings or the journal); one JSON file per task.
  API (role `editor`): `GET /_camus/api/tasks` (`?state=open|done`, `?mine=true`, `?subject=<path>` and `&below=true`
  for everything in it; with `subject_info` (`kind`: `page`, `file`, `folder`, `site`, `library`; `site`, `rel`,
  `title`, `missing`), `mine` and `may_delete`), `POST /_camus/api/tasks`
  (`{"title", "text", "subject", "assignee"|"role", "due"}`), `GET|PATCH|DELETE /_camus/api/tasks/{id}` (PATCH with the
  same fields and `state`; what is left out stays), `POST /_camus/api/tasks/{id}/comments` (`{"text"}`),
  `PATCH|DELETE /_camus/api/tasks/{id}/comments/{comment}` (a comment by the `id` of its entry in the log: changed by
  who wrote it, `{"text"}`, the time in `edited`; deleted by them or an administrator, its entry kept with `deleted` and
  without its text, so that the replies after it read in order; `may_delete_comments` says that the user may delete
  those of others too) and `GET /_camus/api/people` (whom a task can be given to: the active accounts of the built-in
  login, whoever appears in a task, and the roles; with a gateway Camus knows only those, any other user name can be
  entered all the same). The address `#/tasks?subject=<path>` shows the tasks about a subject and what is in it,
  `#/media/<site>?file=<path>` opens the details of a file.
* **Comments:** a comment on a field of a page, or on a passage of its text, is a task about the page with an **anchor**
  (`anchor`: `field`, the path of the field as `title`, `fields.body`, `meta.summary`, `fields.elements.2.text` or, in
  an entry of a list, `fields.team.1.role`; `label`, how the form named it; `quote`, the words, with some of what stands
  `before` and `after` them; `entry`, the id of the entry the field lies in, which the server takes from the page),
  given when the task is created or later (`PATCH` with `anchor` moves a comment, the log says so with the kind `anchor`
  and the label), and dropped when it gets another subject; its title is the first line of its text where it has none,
  and follows a change of the text. A comment on a field of an entry follows the entry when the entries move, and is
  lost with it, at the list. The words are found again wherever they are now, spaces and line breaks not counting, the
  place with most of what stood around them winning, also in another field once content elements moved; a running text
  is searched as stored and as the editor shows it, without its marks. The API says where for each comment, in the page
  as the user sees it in the editor (their draft of it, else the page): `anchor_info` (`field`, and `lost` once the
  words, the entry or the page are gone). The editor marks the words in a running text, in a field of one line and in
  the preview. Whom the text of a task or a comment names with an `@` (`@anna`, `@anna@example.org`) hears of it by
  e-mail, if they see the page (the kind of mail `tasks`); the comments of a task reach whom it is for, who created it
  and who commented on it before. The address `#/edit/<path>?comment=<id>` opens the editor at the place of a comment,
  as the e-mails link to it.
* **Hints:** what the sites and the library lack, the editorial server works out anew on every request and does not
  store; once it is fixed, the hint is gone. Kinds (`kind`): `broken` (a reference to nothing, as the link check reports
  it), `invalid` (a page that cannot be read; both hold up publishing), `offline` (a reference to a page or file that
  goes off the net at a time, or went, from something that stays longer; with `ref`, `offline_at`, `offline` and
  `offline_from`, see [*Offline at a time*](CONCEPTS.md#offline-at-a-time)), `pack` (a language of a site that Camus has
  no language pack for, neither its own nor one of its base language: its visitors see the texts of Camus in English
  there; about the site, with `lang`), `rights` (rights expired, or ending within 30 days), `undescribed` (an image a
  page shows without a description that has none itself), `accessibility` (a page in whose content the check of
  accessibility finds something, see *Accessibility* below), `outdated` (a translation whose original changed) and
  `untranslated` (a page in a folder of `expect_translations` without a version in a further language). Each hint has a
  subject (`subject`) and a key (`key`: the kind, for `untranslated` and `pack` with the language, `untranslated:en`,
  `pack:fr`, for `broken` and `offline` with the reference, `broken:/news/a`, `offline:/fest`). A task created with
  `"hint": "<key>"` about its subject (the hint must hold, otherwise 409) is **made of the hint** and done by itself
  once the hint no longer holds (Camus looks when the tasks or the hints are asked for; the history says `resolved`);
  opened again, or given another subject, it is an ordinary task. A missing translation that is not needed, or a
  language a site makes do without a pack for, can be set aside as **not needed**; the store of the tasks keeps that
  (`dismissed.json`), and it moves along with a move. API (role `editor`): `GET /_camus/api/hints` (`?site=<name>` or
  `library`; `hints` and `dismissed`, each with `subject_info` and the open task made of it, `task`),
  `POST /_camus/api/hints/dismiss` and `POST /_camus/api/hints/restore` (`{"subject", "hint"}`).
* **Accessibility:** the check of package `a11y` reads a page as visitors get it, the theme with the content
  (`render.Renderer.PageToCheck`), and names what keeps people with disabilities out: images, links, buttons, fields and
  frames without a name, link texts that say nothing of where they lead ("here", a bare address; the texts by language
  in `vague_links` of a pack's `formats.yaml`), tables without headers, videos without captions (a `<track>` of kind
  `captions` or `subtitles`; one that plays muted without controls needs none), headings that are empty or skip a level,
  a page without a language, a title or a main heading. Each finding has its rule (`rule`), the success criterion of
  WCAG 2.1 (`wcag`), `error` or `warning` (`level`), and where it lies: the field (`field`), the content element
  (`element`), the page an inherited element comes from (`from`), or the theme (`theme`: around the content, or a text a
  template writes outside the fields the editors write, which they cannot change). The marks of the fields and elements,
  as the editor in the page has them, tell them apart; the images without a description come from the media, as for
  `undescribed`. `GET /_camus/api/accessibility/<path>` (role `editor`) checks a page with the user's drafts (`checked`:
  false for a page without HTML of its own; `errors` and `warnings` count the content); the hints name every page with
  findings in its content (kind `accessibility`, with `accessibility`: `errors`, `warnings`, `rules`; not an image
  without a description, which `undescribed` names), checked once per version of the page and kept for up to 10 minutes,
  as many pages at a time as there are processors; the dry run of a publish and of a submission names them among the
  pages it adds or changes (`accessibility`). A site whose definition says `accessibility: required` (see
  [SETUP.md](SETUP.md)) has a release refused that adds or changes a page of it with an error in its content (422, with
  `accessibility`: the pages, each with `site`, `path`, `errors` and those `findings`), in the dry run and on submission
  too; warnings, findings of the theme and pages that do not change hold nothing up, so a site with many old pages can
  require it as well. `GET /_camus/api/sites/<site>/accessibility` (role `editor`) is the report of a site, its pages as
  they are saved: how many were checked (`pages`), the `errors` and `warnings` in their content, the findings of the
  theme (`theme`, on every page it is found on), and in `found` every page with findings (`path`, `url`, `title`, the
  counts, `findings`); `?format=csv` gives a line a finding (page, address, title, level, rule, WCAG, where: content or
  theme, field, text), for an audit or a statement on accessibility; the field `issues` of the type
  `accessibility-statement` takes it in as a list in the editor (see
  [HANDBOOK.md](HANDBOOK.md#the-statement-on-accessibility)).
* **Preview links:** an address that shows pages, or folders with everything below them, of one site as the working tree
  holds them (or the workspace the link was made in), to whoever has it, without signing in, until a time: for showing
  what is not published yet to somebody without access to the editorial UI. Made in the UI with **More ▾ → Preview link
  …** of a page or a folder (in the content view and the editor); the dashboard lists the user's own (see the
  [handbook](HANDBOOK.md#showing-it-before-it-is-published-preview-links)). The address is
  `/_camus/preview-link/<token>/<path>` on the **editorial server**, which whoever gets it must therefore be able to
  reach; the token (32 random bytes) is all it takes, and only its SHA-256 names the file of the link. What it serves:
  the saved state, never drafts, rendered like the live site with a band on top ("Preview, not published", until when),
  with `Cache-Control: private, no-store`, `Referrer-Policy: no-referrer` and `X-Robots-Tag: noindex`; no cookie goes in
  or out. Pages of the link, and the files they use (also new and protected ones, found as the references of those
  pages), are shown; any other address answers a 404 notice "Not part of this preview" with the address on the live
  site. Lists, the search and the sitemap name only the pages of the link and what is live and visible to everybody, so
  nothing that waits elsewhere (an embargo, a page of a protected folder) slips out. Nor does a hidden part of the site
  that whoever made the link does not see (see *Hidden parts* in [SETUP](SETUP.md#sites)), not even in one of its
  folders: they cannot link a folder that holds one (`403`), and a part they no longer see drops out of their links. A
  link stops working at its time,
  when it is withdrawn (by whoever made it, or an administrator), when whoever made it may no longer edit its site (an
  account that is disabled or deleted, a role or a site access taken away; signed in through a gateway, Camus checks the
  roles and groups they had when they made it), and when the workspace it shows is deleted. It follows its pages and
  folders when they move, and its site when the site is renamed. The audit records `preview_link.create`,
  `preview_link.delete` and the first opening, `preview_link.open` (`via: preview_link`, with the IP address; never the
  token). Configuration:

  ```yaml
  preview_links:                 # where the links are kept (default {driver: fs, dir: ./data/preview-links}), set up like drafts
    dir: ./data/preview-links
  editorial:
    preview_links:
      enabled: true              # the default; false: no menu entry, no API, no address
      max_days: 30               # how long a link lasts at most, 1 to 365 (the default 30); the UI offers a week first
  ```

  The storage holds the tokens themselves (so the UI can copy a link again): treat it like the drafts. Expired links are
  removed when the server starts and every six hours. API (role `editor`): `GET /_camus/api/preview-links` (the user's
  own that still work, an administrator's all; `?path=<resource path>` only those that show it; each with `path`, the
  address to open, `author`, `mine`), `POST /_camus/api/preview-links`
  (`{"paths": [pages and folders of one site, by resource path], "days", "note"}`, at most 50 paths and a note of 200
  characters; not the whole site, not the library) and `DELETE /_camus/api/preview-links/{id}`. `GET /_camus/api/me`
  says `preview_link_days` (0: none are made).
* **Trash:** a page, a file (with its metadata), a folder (with everything in it) or a whole site (its definition and
  its content) that is deleted in the editorial UI goes into the trash first, as it was when it went, with the drafts of
  its pages, whoever's they are, and waits there for some days (30 by default). That matters most for what was never
  published, which no release holds; what was live comes back from the live state too (*Restore*, above), but as it was
  published. The message of a deletion takes it back at once (**Undo**); the view **Trash** (in the rail) lists what was
  deleted, newest first, with who deleted it and until when it waits, and brings it back where it was (**Restore**), or
  removes it for good (**Remove for good**: whoever deleted it, or an administrator). Bringing back needs the right to
  change every place it comes back to, and that none of those places is taken by another file meanwhile (then nothing
  comes back, and the answer names them); a file that is there as the trash holds it (a deletion that stopped halfway)
  counts as back. The settings of access come back as they were, the settings of folders first. The drafts come back to
  their users, standing on the page brought back as before; a draft its user began meanwhile stays. A site in the trash
  is seen and brought back by administrators alone, in the working tree, and only while the other sites leave room for
  its definition (no other site took one of its hosts or became the default site meanwhile; then nothing comes back, and
  the answer names the problems). An original deleted with its translations, one of which became the original, makes the
  others translate the original again and the new original a translation again, each with what it said of the original
  (`translation_base`), where the page still says what the deletion made it say and nothing translates the new original
  by now; a page changed in that respect stays as it is, and the answer names it. What comes back is recorded in the
  journal as a change of whoever brings it back. The trash is kept apart for the working tree and each workspace: a
  deletion comes back where it was deleted, and the trash shows those of the workspace one works in. Only the sites one
  sees are listed. When the trash would hold more than its size (the drafts count), the oldest deletions go first; a
  deletion larger than the whole size is not kept: it goes for good, the message says so, and the question before
  deleting a folder or a site says so beforehand. When nothing can be written to the trash, nothing is deleted.
  Configuration:

  ```yaml
  trash:                         # where the trash is kept (default {driver: fs, dir: ./data/trash}), set up like drafts
    dir: ./data/trash
  editorial:
    trash:
      enabled: true              # the default; false: what is deleted is gone at once, and the UI has no trash
      keep_days: 30              # how long a deletion waits, 1 to 365 (the default 30)
      max_size: 1GB              # how much the trash holds together (the default 1GB)
  ```

  Expired deletions are removed when the server starts and every hour. API (role `editor`): `GET /_camus/api/trash`
  (each deletion with `id`, `path`, `kind` (`page`, `file`, `folder`, `site`), `title`, `site`, `user` and `name` of who
  deleted it, `deleted`, `expires`, `size`, `file_count`, the first 50 `files`, `draft_count`, `may_restore`,
  `may_remove`; not what the drafts say), `POST /_camus/api/trash/{id}/restore` (answers with `path`, `kind`, `site`,
  the numbers of `files` and `drafts` that came back, how many pages were `relinked` and the paths `not_relinked`; `409`
  with `conflict: taken` and the paths in `taken`, or with `conflict: site` and the problems in `site_problems`) and
  `DELETE /_camus/api/trash/{id}`. Deleting a page or file (`DELETE /_camus/api/resources/{path}`, which answers `200`
  with JSON), a folder (`POST /_camus/api/folders/delete`), several at once (`POST /_camus/api/files/delete`, each a
  deletion of its own, in `deleted`), an original with its translations
  (`POST /_camus/api/translations/delete`) or a site (`POST /_camus/api/site-store/{name}/delete`; with `keep_content`
  the definition alone) answers with the ID of the deletion in the trash (`trash`), or `too_large_for_trash: true`; the
  dry run of a folder or a site says the latter beforehand. `GET /_camus/api/me` says `trash_days` (0: there is no
  trash).
* **Additional API endpoints** (usable with curl as well): `GET /_camus/api/me`, `GET /sites`,
  `GET|PUT|PATCH /models/{path}` (JSON, YAML or single values, with `version` and `create`), `POST /convert`,
  `GET /sites/{site}/pages`, `GET /sites/{site}/media` (with the `meta` of each file, where it is used and what it
  lacks), `GET /sites/{site}/folders` (with the `meta` of each folder), `GET|PUT /sites/{site}/meta/{path…}` and
  `GET|POST /sites/{site}/tags` (the metadata of files and folders, see Media), `POST /sites/{site}/embedded` and
  `GET /sites/{site}/media-notices` (what files say about themselves, what the media lack, see Media).
* **Views of a program of its own:** a program that runs `app.Main` adds routes to the editorial API and views to the
  UI: `server.RegisterAddition` gives the editorial server an `admin.Addition`, with a storage of its own for what it
  keeps, and `ui.Register` its files, served under `/_camus/ui/<name>/`. Each route goes through the checks of every
  request of the API (the role it names, or whoever is signed in; the same origin; `request.start` and `request.end` in
  the audit), and what the program says of a person stands in `GET /_camus/api/me` under `additions`. Its scripts load
  before the UI starts and add a view with `addView` (`js/util.js`): its route, its entry in the rail and a count beside
  it, which the dashboard shows as well. It changes the definition of a site as the API does (`API.ChangeSite`) and
  writes to a person by e-mail (`API.Tell`).

## Languages

The editorial UI speaks **English** (the default) and **German**, and further languages through **language packs** (see
below). The language is chosen in the top bar (next to the site), under "My account" or on the sign-in pages. It is kept
in the user settings (see above) and remembered in the browser (the cookie `camus_lang`, path `/_camus/`), which starts
in it; after signing in the user settings decide, and a browser that showed another language switches once. A language
chosen on the sign-in page just now wins and goes into the user settings. A new choice reloads the page (with unsaved
changes it asks first). It applies everywhere the UI appears:

* **the UI** itself, dates included, and **the sign-in and setup pages** (they share the choice);
* **editing directly in the page:** the editing bar, its dialogs and toolbars speak the language of the UI, while the
  page keeps its own (what the editor adds carries a `lang` attribute). "Edit in the page" usually opens the site's own
  host, where the browser may not have chosen yet: the link carries the choice along in its fragment (`#camus-lang=de`),
  and the page sets the cookie, removes it and loads once more;
* **the texts of the core, the extensions and the theme** (names of page types and elements, labels and help texts of
  fields, placeholders, settings): the language packs translate those of the core (`site.yaml`), an extension's
  `types.yaml` and a theme's `theme.yaml` their own, see [*Translations*](CONCEPTS.md#translations) under "Types with a
  schema";
* **the e-mails to the editors** (requests, decisions, tasks, the daily digest, a new password) go out in the language
  of the person they are for.

A language **written from right to left** (Arabic, Hebrew, Persian, Urdu: Camus knows it by the script CLDR gives the
language, `langpack.Direction`) turns the UI, the sign-in pages and the bar of direct editing around: their layout goes
by the start and the end of a line, not by left and right, so the navigation stands at the right, a dialog closes at
its left, and the arrows and the icons that point along a line (back, forward, undo, indent) point the other way. The
arrow keys follow: the left one goes to the next tab, indents an entry of the navigation and gives the form more room
beside the preview. The page under the bar of direct editing keeps its own direction.

The admin API answers in English. The UI turns the messages it knows into its own wording in the chosen language
(`internal/ui/web/js/api.js`); others appear as the server sent them, among them the checks at publish time (they name
fields by the labels written in `core.yaml` or `types.yaml`). What the sites show their visitors follows the language of
the page, not that of the UI (see [*Content in several languages*](SETUP.md#content-in-several-languages)); not
translated are the command line and the log.

### Language packs

Every language of Camus, apart from English, is a **language pack**: a folder named by its language code (`fr`, `pt-BR`)
with data only, no code. German is one as well, built into Camus (`internal/langpack/builtin/de/`, the English texts by
key in `builtin/en/`). A pack has a file per part, each one optional:

| File | Translates | How |
|---|---|---|
| `language.yaml` | the pack itself: `code`, `name` (in the language: "Français"), and `version`, `description`, `author`, `license`, `homepage`, `camus` (the versions it fits) | required |
| `editorial.yaml` | the editorial UI | English text → translation |
| `signin.yaml` | the sign-in and setup pages of the editorial server | English text → translation |
| `site.yaml` | what the core shows on the sites (search, forms, a page not found), the titles of the redirects it makes, and its page types and fields in the editorial UI | English text → translation |
| `visitors.yaml` | the account pages and the e-mails to visitors | key → text |
| `editors.yaml` | the e-mails to the editors, those of signing in included | key → text |
| `formats.yaml` | how the language writes dates, times, lists and numbers, the sentences of a repeating event, and the texts of links that say nothing (`vague_links`, for the check of accessibility) | patterns, complete or not at all |

```yaml
# editorial.yaml
"Delete “{name}”?": "Supprimer « {name} » ?"
"{n} files": {"one": "{n} fichier", "other": "{n} fichiers"}
# formats.yaml (a part)
full: "{weekday_long} {day} {month} {year}"
clock: "{hour2}:{minute2}"
at: "{time}"
between: "{from}–{to}"
ordinal: {"one": "{n}er", "other": "{n}e"}
```

* **What a pack lacks shows in English**, text by text; a pack may translate only a part. A pack for a region (`de-CH`)
  has what it lacks from its base language (`de`), then English. A pack for a language Camus has overlays it entry by
  entry (a German pack with "du" for the e-mails, say).
* **Placeholders** (`{name}`) must stay those of the English text; **plurals** go by the rules of CLDR
  (`Intl.PluralRules` in the browser, `golang.org/x/text` on the server): a text with a number has a form for each
  category of the language (`zero`, `one`, `two`, `few`, `many`, `other`; `other` is required, `"=1"` gives a single
  number one of its own, and a form may leave out `{n}`, as "One file" does). A text that breaks this, a key Camus does
  not know and an incomplete `formats.yaml` are problems: the entry is left out, the others count.
* **Texts are always escaped**, a translation can bring no HTML into a page.
* **Not in a pack:** the stemmers and stop words of the search, the handbook, and the prompts of the AI help.

#### A language without a pack

A language of a site that Camus has no pack for (neither its own nor one of its base language: `de-CH` has German's,
English needs none) is a **hint** about the site (kind `pack`, see *Hints*), named under **Sites** with the site and, as
a note that keeps nobody from publishing, in the check before publishing the site or a pack (`missing_packs` in the dry
run of `POST /_camus/api/publish` and `POST /_camus/api/approvals`; `missing_packs` of a site in
`GET /_camus/api/site-store`).

**`camus language template [-o <file>] <code>`** writes a pack to translate as a ZIP: `language.yaml` to complete, every
text of Camus with the English and the German one in a comment above it, forms for the plural categories of the
language, and `formats.yaml` as English writes dates, to adapt; for a language Camus has, its translations are filled
in. **`camus language check <folder>`** reads a pack as Camus reads it, names the problems and says how much of each
part it translates (exit code 1 for a problem).

#### Installing a pack

Packs lie in the working tree under **`/languages/<code>/`** (a mount like `/extensions`, see `configs/camus.yaml`) and
go into every release with it. In the view **Extensions**, the card **Languages** lists every language with how much it
translates (per file on hovering), its version and what of it was left out; there `admin` uploads a pack as a ZIP (its
folder may be at the top, as the template has it; the code comes from the file name, `pt-BR-1.0.0.zip` gives `pt-BR`)
and removes it, and every editor downloads the template of a language, with what the working tree translates of it. A
catalog offers packs as well, as the kind `language` (see [CATALOG.md](CATALOG.md)): installed with their signature
checked, with `package.yaml` beside them, and updated like extensions.

* **When it applies:** the editorial server (the UI, the sign-in pages, the e-mails to the editors, the preview links)
  takes a pack at once, one changed by hand in the folder after two seconds; the live sites with the next publish, like
  a theme (in *Changes*: "Language pack “fr”"). Removing a pack goes the same way; what it translated shows in English
  again, or as the built-in pack has it.
* **Checked on upload:** a ZIP for another language than its code (`422`), a file that is not one of a pack (no script,
  no template: `language.yaml`, the parts, `formats.yaml`, a `README` and a `LICENSE` only) and a pack without a name
  are refused; a text with a problem is left out, and the answer names it. A folder whose name is not the code of its
  pack is left out and logged.
* **API** (the body is the ZIP): `GET /_camus/api/languages` (role `editor` or a translator, see below),
  `GET /_camus/api/languages/{code}/template` (the same, a ZIP), `PUT /_camus/api/languages/{code}` (role `admin`,
  `201` with the coverage and the problems), `DELETE /_camus/api/languages/{code}` (role `admin`; `404` for a built-in
  language without a pack over it).

#### Translating in the editorial UI

Volunteers translate Camus in the browser, text by text, without a file in their hands. The role **`translator`**
translates every language but English, the source; **`translator-<code>`**, the code in lower case (`translator-fr`,
`translator-pt-br`), one language; `admin` every one. A role of a group or of a claim of a provider counts as well (see
[SETUP.md](SETUP.md)). Whoever has such a role without `editor` sees the view **Translate** alone (and the approvals,
where they decide about requests), with their account; an editor who translates has it in the navigation, an
administrator reaches it from the card **Languages** (**Translate** in the row of a language, **Translate here** for a
new code). `/me` says what the user may translate (`translates`: `all`, or the `languages` by their codes; `null` for
nothing).

* **The view** (`#/translate`, `#/translate/<code>`) lists the languages the user may translate with a bar of how far
  each is, then the texts of a part of the pack (the editorial UI, the sign-in pages, the e-mails to the editors, the
  sites, the e-mails to visitors) and how far that part is: those not translated yet first, or all, or the translated
  ones, a search, 50 to a page. Each text stands beside the English and, to help, the text of another language (the
  language of the UI, else German), with the placeholders to keep; it is typed in the language and the direction of
  the pack (`lang`, `dir`), a text with a number in a field per plural category of the language, labelled with numbers
  it stands for. **Dates and numbers** is `formats.yaml` as a whole, starting from that of English.
* **Saving:** a text is saved as its field is left, checked as a pack is (the placeholders, the forms, a key Camus
  knows); one that is not keeps its field marked, with the reason. An empty field takes the translation away. A text
  somebody else changed since it was shown is not overwritten (`409`): the field shows theirs. The text goes into the
  file of its part in `/languages/<code>/`, written anew (the texts of Camus in the order of the template, then those
  of what a program adds; comments are not kept), recorded in the journal with its person; the editorial server speaks
  it at once, the live sites with the next publish, as with a pack uploaded. A pack installed from a catalog can be
  translated further, but its next update replaces it (its files no longer match their signature, which the card
  shows).
* **A new language** gets its name first (in the language itself, "Français", which the browser proposes), and who
  translates it and under which license if they like: that is its `language.yaml`, version `0.1.0`. A language built
  into Camus (German) gets a pack of its own over the built-in one with its first text, which overlays it entry by
  entry.
* **API:** `GET /_camus/api/languages/{code}/texts?part=editorial&reference=de` (the texts of a part: `key`, the
  `english` text of a part by key, `plural`, `reference`, `text`; `parts` with `[translated, total]`, `forms`, `dir`,
  `info`, `exists`, `problems`), `PUT /_camus/api/languages/{code}/texts/{part}` with `{"key", "text", "was"}`
  (`text` a string, its forms, or `null`; `was` the text the change started from; `409` with the stored `text`, `422`
  with the reason), `GET` and `PUT /_camus/api/languages/{code}/formats` (`{"yaml"}`; `422` with the `problems` of one
  that is not complete, an empty one takes the formats away), `PUT /_camus/api/languages/{code}/info` (the fields of
  `language.yaml`, the code from the address; `201` for a new pack, `422` without a name). Each needs the right to
  translate the language (`403` without it, `400` for English or a code that is none).

The tests keep the built-in German pack complete (`internal/ui/i18n_test.go`, `internal/auth/i18n_test.go`,
`internal/theme/i18n_test.go`, `internal/visitor`, `internal/admin`). **In the code** every visible text is written in
English and goes through `t()` (placeholders as `{name}`), `tn()` for counts (`tn(count, "One file", "{n} files")`, the
forms by the "other" text) or `tf()` when an element sits inside the text, always as a literal: that is how the test
finds it. The UI loads the texts of its language from the server (`/_camus/ui/lang.js`, `/_camus/auth/assets/lang.js`,
by the cookie) before `js/i18n.js`.

## Copying, duplicating, renaming and moving pages

In the **content list** (for every page, medium and folder) and in the **editor** there is the **"More ▾"** menu. It
opens a dialog with three choices:

| Choice | Effect |
|---|---|
| **Duplicate** | a copy next to the original (name `…-kopie`, title "… (Kopie)") |
| **Copy to …** | a copy anywhere, also in **another site** |
| **Rename / Move …** | changes the name or place of a page, a medium or a **whole folder** (everything below it moves along, empty folders too; an empty folder can be renamed) |

The dialog **shows beforehand what will happen** (a dry run, repeated on every input): which files go where, which other
pages are updated, what collides and what looks suspicious. You can only confirm once the server agrees.

* **References move along.** A page, medium or folder gets a new address when it moves. References to it from other
  pages (`ref:/…`, also in running text) are updated by default, and so are **path values without `ref:`** that
  templates resolve directly (e.g. `source: /posts`, `events: /events`): the link index does not know them, and a moved
  folder would silently leave them pointing at nothing. The **text** is edited (comments, order and indentation stay),
  then the result is parsed and compared with what the mapping of the paths predicts. **If they do not match** (for
  example because a multi-line text contains a line that looks like a path), the page is **not touched**, the move is
  refused and the page is named: better to fix it by hand than to write something wrong silently. Whoever moves without
  updating is told how many pages will point at the old address afterwards (the link check then blocks publishing).
* **Redirect.** When a page is moved, a redirect (`type: redirect`, 301) can stay at the old place so that bookmarks
  and search engines still find the page. A folder gets one beside it, at its old address (`/old.yaml` for `/old`),
  with `below: true`, which sends every address below it on as well (`/old/a` → `/new/a`, see [*Search
  engines*](SITES.md#search-engines)); it needs the folder's index page, and no page at the old address of the folder.
  Its title, "Moved from /old", is in the language of the pages there, as is that of a redirect made in the statistics.
* **Copying.** A copy changes no existing references (they keep pointing at the original). For a **folder**, references
  **between the copied pages** are pointed at the copies by default. References of a copy that point at nothing in the
  target site are reported as a warning (they only block publishing there).
* **Limits and protection.** Moving works **inside one site** only (otherwise orphaned references could not be updated);
  the home page, `_site.yaml` and `_navigation.yaml` cannot be moved. Nothing is overwritten; a target that already
  exists, or whose address a folder page (`b/index.yaml` versus `b.yaml`) already occupies, is a conflict. A medium
  stays an allowed medium, a page stays a page (`.yaml`). At most 2000 files per operation.
* **All or nothing.** Planning and execution run under the same lock as saving a page. If a step fails in the middle,
  **everything is undone** (new files, updated pages, deleted originals). The folders the move emptied on its way are
  removed; empty folders **beside** it (made with "New folder") stay. Only the working tree changes; it is live only
  after publishing. In the overview of changes a move appears as "deleted" plus "new" (renames are not detected there).
* **API.** `POST /_camus/api/files/copy` and `POST /_camus/api/files/move` (role `editor`), body
  `{"source","target","dry_run", …}` (not `from` and `to`, which the rules of a web application firewall against SQL
  injection read as SQL at the start of a body, see [OPERATIONS.md](OPERATIONS.md#a-web-application-firewall-in-front));
  `move` knows `update_references` (default `true`) and `leave_redirect`, `copy` knows `new_title` (single page) and
  `retarget_inside_copy` (folder, default `true`). The answer names `files`, `rewrites` (with the changed values),
  `conflicts`, `blocked`, `warnings` and, on success, `done`. On conflicts the server answers `409` with the same plan.

## Export and import

**Export** in the menu **More** of a site in **Sites** downloads a ZIP archive of the site as it is in the working tree:
its pages, its files with their metadata (descriptions, focal points, translations), its settings, patterns and
navigation, in a folder `site/`, with a file `camus-export.yaml` first that names the site, its title and its
languages. Drafts, tasks, the history and the definition of the site (its hosts and people) are not in it: they belong
to the installation. A hidden part of the site is in the export only of those who see it.

**Import …** in the same menu takes an export into the site: of Camus, of WordPress or of TYPO3, which the dialog
recognizes by the file (an archive of Camus by `camus-export.yaml`, one of WordPress by `wp-content/uploads`, one of
TYPO3 by the folder of its files or its `config.yaml`, the file of an export by its content); where it cannot tell, the
editor chooses. The fields of each kind are those of the sections below. An export of Camus goes in as it is:

* What lies at an address already stays and is named in the report, so that an import can be repeated and takes only
  what is still missing; a site that was just made takes the home page of the export in place of its empty one, and its
  settings in place of those that only choose the theme (settings only for an administrator, who alone may write them).
* Every file goes through the checks of an upload (type, content, size, the quota of the site) and keeps its metadata
  as the export holds them.
* **The languages:** a new site that names none takes those of the export, as from WordPress and TYPO3 (see below). Else
  pages in the folder of a language the site does not have are left out, and the report names the language: add it to
  the site (**Sites**, **Edit …**), then import again.

To move a site to another installation: make the site there (**Sites**, **New site**, with its hosts), then import its
export. **Check** first plans the import without writing anything; the report, the limits and going on
alone are those of the import from WordPress (see below).

* **API:** `GET /_camus/api/sites/{site}/export` (role `editor`, who sees the site) answers the archive;
  `POST /_camus/api/sites/{site}/import/camus` (role `editor`, with the right to write the home page of the site) takes
  it as the body, with `dry_run=true` in the query, and answers the stream of the import from WordPress.

## Coming from WordPress

**Import …** in the menu **More** of a site in **Sites**, with the export of WordPress or the address of its site (for
administrators; an editor who may write the folders of a site imports through the API, below), brings the content of a
site of WordPress into it: its posts, pages,
files, menu and old addresses. The site is made first, with its theme; the import fills it. It
takes either of two sources:

* **The file of an export:** in WordPress under Tools → Export, "All content" (a file of the format WXR). The files then
  come from their old addresses, as long as the old site is online. A **ZIP archive** that holds the export and the
  folder `wp-content/uploads` of the old site (from its server or a backup) brings them along, for a site that is no
  longer online.
* **A site that is online,** by its address, through its REST API (found by the link the site names, also where
  WordPress lives in a folder or without pretty addresses). Without signing in the import takes what is public. With a
  user and an **application password** (in WordPress under Users → Profile; sent over HTTPS only and used for this
  import alone) it also takes drafts, the menus, reusable blocks and the content as it was written rather than as
  WordPress shows it.

**Check** plans the import without fetching or writing anything and says what it would do; **Import** does it, a bar
saying how far it got. What it makes:

| WordPress | Camus |
|---|---|
| Post | an article in the folder of the posts (`posts`, or the one the dialog names), `posts/<slug>.yaml`: its title, its date and time, its author (by the name WordPress shows), its categories and tags as tags, its excerpt as the short description, its featured image as the cover image, and its content as text and content elements |
| Page | a page at the address it had: `/about/team` becomes `about/team.yaml`, a page with pages below it the `index.yaml` of its folder |
| Attachment | a file in the folder of the media (`media`), in the folders it had below `wp-content/uploads` (`media/2024/05/photo.jpg`), with its image description, caption and title in its details |
| Menu | the navigation of the site (the menu with the most entries; an entry for a category leads to the overview of the posts) |
| Address | a redirect (`type: redirect`, 301) at every old address of a post or page that changed (`/2024/05/12/hello/` → `/posts/hello`), so that links and bookmarks keep working |
| Blog page | the overview of the posts (`posts/index.yaml`); a home page that is still a page without content gets a list of the newest posts |

**The content:** the blocks of Gutenberg become running text (paragraphs and headings with their anchors, lists, quotes,
code, tables) and content elements: image, gallery, video, video from YouTube or Vimeo, button, divider, columns (media
and text side by side too), downloads (the block "File"), questions and answers (the block "Details") and the list of
articles (the block "Latest posts"); a reusable block is written into the page that uses it. The HTML of the classic
editor becomes paragraphs at its blank lines, and the shortcodes of WordPress what their blocks would make (`[caption]`,
`[gallery]`, `[embed]`, `[video]`, `[audio]`). A link to the old site leads to the page or file of the import, a link to
a place a page has no anchor for (a footnote of the block editor) to the page, or in its own page it becomes its text,
as publishing refuses a link to an anchor that is not there; an image of another site, a frame or a post of a social
network embedded becomes a link to its address, since Camus shows the images it holds and loads nothing of others before
a visitor asks for it.

**The language:** a new site that names no language counts as English. When an administrator imports into it, it takes
the language of the old site, so that its pages say theirs, and its dates and the words of its theme are in it; the
report says so, and **Check** before. From TYPO3 and Camus it takes the further languages as well. The import changes
nothing about the languages of a site that names some, has pages already (a home page without content does not count) or
has a workspace, nor when an editor imports, as only administrators change the definition of a site. Where the pages
then come in another language than the first one of the site, the report says so.

**The comments of the visitors** come along from an export file: the approved comments of the posts and pages the import
writes, where the site takes comments on their type (see [*Comments*](SITES.md#comments)), with their names, times and
addresses, so that their writers can still delete them; threads of any depth become threads of one level. They show at
once, as decided by the import, where whoever imports them moderates the comments of the site; an import by anybody else
brings them in as waiting comments, which the people who moderate decide about as about new ones, and the report says
how many wait. The REST API of WordPress does not tell the addresses of the writers: through it, the comments stay
behind.

**What it leaves**, and says: comments where the site takes none on the type of their page, and those of the REST API,
pingbacks and trackbacks, post types of plugins (products of a shop, podcasts), the custom fields of posts and pages
(the box "Custom Fields", Advanced Custom Fields and the like: a page of Camus has no field for them, and the note of
each post names them), what lies in the trash or behind a password, the menus besides the navigation; drafts, posts
waiting for review, private and scheduled ones unless **Drafts and what waits for review as well** is ticked, and then
they stay offline (their time "Offline from" is the time of the import) until an editor removes it. Shortcodes of
plugins and page builders are taken away, their text kept; scripts and forms are left out (a form is built again as a
page of the type Form). An audio becomes a link to its file: Camus plays audio in the episodes of a podcast only. A
**static front page** (in WordPress under Settings → Reading) is not in the export: it comes in as a page at its own
address (`/welcome`), and the home page gets the list of the newest posts while it is empty. **No redirect** is made for
the archives of categories, tags, authors and dates, for the feeds and for the old addresses of the files
(`/wp-content/uploads/…`): what visitors still ask for there, the statistics list as not found, and an editor makes a
redirect of it there (see [*Visitor statistics*](SITES.md#visitor-statistics)).

**The report** at the end counts the pages, redirects and files and names, per page, what was not taken as it was (a
note for each, with a link to the old address), what could not be fetched (a file that fails the checks of an upload or
cannot be reached is shown on no page, and a link to it leads to its old address) and what was there already. **What
lies at an address already stays as it is:** an import can be repeated after a fix and takes only what is still missing,
and it overwrites nothing an editor made. Nothing goes live before it is published.

* **Fetching:** the files come from the archive, else from their old addresses, four at a time, through the checks of an
  upload (type, size, the quota; see [*Media*](CONCEPTS.md#media)). Only addresses on the internet are asked, so that an
  export cannot make the server read what lies behind its firewall; `media.import_private_addresses: true` lets the
  import fetch from a site in an intranet or on the same machine. A photo in HEIC becomes a JPEG, as it does on an
  upload; a file of a type the installation does not take (`media.extensions`) is named by the check already and not
  fetched, and a link to it leads to its old address.
* **Limits:** an export or an archive up to ten times `media.max_upload_bytes`, and as much for what the exports of an
  archive unpack to together, with the configurations beside them; 100,000 entries in an archive. A page is made of 16
  MB of HTML at most, and takes in content from elsewhere (a reusable block, an element of TYPO3 that shows others) a
  thousand times at most; of the shortcodes of WordPress 100,000 in one text are taken, 32 inside each other. The rest
  is left out, or stays as it is written, and is named in the report. An export of TYPO3 whose elements go more than 64
  deep is refused.
* **Going on alone:** closing the dialog does not stop an import; the log says what it did ("imported a site", with
  `from` WordPress).
* **API:** `POST /_camus/api/sites/{site}/import/wordpress` (role `editor`, with the right to write the folder of the
  posts; a file the account may not write in the folder of the media is named among those that could not be fetched),
  with `posts`, `media`, `drafts=true` and `dry_run=true` in the query. The body is the export or
  the archive, or as JSON (`Content-Type: application/json`) `{"address", "user", "password"}`. The answer is a stream
  of lines of JSON (NDJSON) while it works (`{"step": "read", …}`, `"planned"`, `"files"`, `"pages"`), then
  `{"report": {…}}` and `{"done": true}`, or `{"error": …}` where it had to stop. The report names the `language` of the
  old site, `languages_taken` where the site got its languages from it, and `site_language`, the first language of the
  site, where the pages come in another one.

## Coming from TYPO3

**Import …** in the menu **More** of a site in **Sites**, with the export of TYPO3 (for administrators; an editor who
may write the home page of a site imports through the API, below), brings a site of TYPO3 into it: its tree of pages
with their content elements, its files, the news of the extension news, its translations and its old addresses. The
site is made first, with its theme; the import fills it, and where the new site names no language, it takes those of the
old one (see [*Coming from WordPress*](#coming-from-wordpress)).

**The export** comes from the module Import/Export of TYPO3 (the system extension `impexp`, which may have to be
activated first): in the page tree, the context menu of the home page of the site, **More options … → Export**, with
the **Levels** "Infinite", "[ ALL tables ]" under **Include tables** and **Include relations to tables**, and the **File
format** "XML". The files go into the export, or with **Save files in extra folder beside the export file** (when it is
saved to a file of the server) into a folder beside it (`<name>.xml.files`). On the command line of TYPO3 (1 the number
of the home page; the file lands in `fileadmin/user_upload/_temp_/importexport/`):

```bash
vendor/bin/typo3 impexp:export --type=xml --pid=1 --levels=999 --table=_ALL --include-related=_ALL garden
```

The dialog takes the file of the export, or a **ZIP archive** that holds it, the folder of its files and the
configuration of the site (`config/sites/<site>/config.yaml`), which names the address of the old site and its
languages. Where nothing names them (TYPO3 11 and before, an export without the configuration), the dialog asks for the
**Address of the old site**, from which the files the export does not hold are fetched, and the **Languages** by their
numbers in TYPO3 and their codes (`0:en, 1:de`). **Check** plans the import without fetching or writing anything;
**Import** does it. What it makes:

| TYPO3 | Camus |
|---|---|
| Page | a page at the address it had (its URL segment): `/about-us/our-beds` becomes `about-us/our-beds.yaml`, a page with pages below it the `index.yaml` of its folder; the root page of the site becomes the home page and replaces the empty one a new site begins with. Its title, description, "No index" and stop time come along |
| Content element | running text and content elements of its page, in the order of the main column, the other columns after it: Text, Text & Images, Text & Media and Header as text with their images (above, below, or beside the text as two columns), Images as an image or a gallery, Bullet List as a list, Table as a table, File Links as downloads, Divider as a divider, Media of YouTube or Vimeo as a video, a menu of subpages as a list of pages, Insert Records as what it inserts |
| Bootstrap Package | its elements as well: text with an icon or a teaser, a panel as a note, a quote, a list group, an accordion as questions and answers, tabs, a timeline, groups of icons and of cards (two to four cards side by side as columns) and carousels with their texts and images |
| Container | of the extensions container and gridelements: two to four columns as the element columns |
| News (extension news) | articles in the folder of the page that lists them (else `news`, or the one the dialog names): title, date, author, teaser, categories and tags as tags, the first image as the cover image, further images, related files and content elements; the list of news on that page becomes the list of articles |
| File | a file in the folder of the media (`media`), in the folders it had in its storage (`fileadmin/photos/tomatoes.jpg` becomes `media/photos/tomatoes.jpg`), with its alternative text, description and title in its details |
| Translation | a page in the folder of its language (`de/ueber-uns.yaml`) with `translation_of`; news and the navigation likewise |
| Shortcut, external URL | a redirect (302) to the page or address it led to |
| Redirect, old address | a redirect (301) for every redirect of the module Redirects and every old address of a page that changed |
| Page tree | the navigation of the site: the pages shown in menus, with the titles they have there |

**Links:** a link of TYPO3 (`t3://page`, `t3://file`, `t3://record`, also the older `12`, `12#34`, `file:7` and
`record:tx_news:3`), a link to the old site and one to a size of an image TYPO3 made (`_processed_`) lead to the page or
file of the import; a link to a content element (`#c34`) leads to its heading or first paragraph, which keeps the anchor
`c34`. A link to what was not taken becomes its text.

**What it leaves**, and says: hidden pages, news and content elements, those whose time had not come or was over and
those only signed-in visitors saw (with **Hidden pages and news as well** pages and news come along and stay offline
until an editor removes their time "Offline from"); folders of records, spacers, mount points and what lies in the
trash; news that are links; redirects by a pattern; forms (build one again as a page of the type Form), the sign-in
(Camus has [visitor accounts](SITES.md#visitor-accounts) of its own), the search (make a search page), other plugins,
and the menus Camus makes in other ways (a sitemap, sections, categories). **Translations in a language the site does
not have** are left out, and the report names the language: add it to the languages of the site (**Sites**, **Edit …**),
then import again.

The report, the checks of the files, the limits, what stays as it is and going on alone are those of the import from
WordPress (see above).

* **API:** `POST /_camus/api/sites/{site}/import/typo3` (role `editor`, with the right to write the home page of the
  site), with `news`, `media`, `address`, `languages` (`0:en,1:de`), `hidden=true` and `dry_run=true` in the query. The
  body is the export or the archive; the answer is the stream of the import from WordPress, whose report also names
  `languages` and `languages_missing`.

## Editing directly in the page

On the **editorial server** every page is **editable in its real view** for signed-in editors (role `editor`): at its
normal address (`/posts/my-post`), in the look of the theme, without a switch, without the editorial UI and without a
redirect. One click into the headline, teaser or text is enough; a bar at the bottom, in the Material Design 3 look of
the editorial UI, shows the state, saves (Ctrl+S) and publishes; in a narrower window its buttons form a second row.
Links inside the page lead to the next pages as usual, which are editable as well. Whoever may only read sees the page
unchanged; there is nothing of this live.

* **Viewing without editing:** "View without editing", the eye in the bar, hides everything (the page is then, apart
  from one injected file, byte-identical to the live page; with a draft it shows the draft, see below). A small "Edit"
  button at the bottom right switches back. The cookie `camus_edit=0` remembers it (30 days); the default is "on".
  Technically: `/_camus/edit?mode=on|off&to=<path>`.
* **Devices:** the switch Desktop | Tablet | Mobile phone (icons, in the bar and beside the "Edit" button; not below
  40rem, on a phone) shows the page in a frame of the size of a tablet (768 × 1024) or a phone (390 × 844) over the
  page, as far as the window has room, so the theme lays it out for that width. Typed text goes into the draft first;
  the frame opens the page at the same place, and the page is edited in it as in the window (the frame is named
  `camus-device`; the preview of the editorial UI stays a page without an editor). Its bar, or its "Edit" button,
  stands below the frame, outside the page, with the switch and the size in it. The editor of the page around it says
  nothing meanwhile (no heartbeat, see below), and links to the editorial UI leave the frame. "Desktop" or Escape
  puts what is typed in the frame into the draft and loads the page the frame shows in the whole window: with its
  changes, in the mode the frame was in (editing or the view), at the place it showed.
* **Publishing:** a chip in the bar says whether the page is live as saved (`GET /_camus/api/changes?path=…`, the words
  of the form editor), and "Publish …" (for whoever may not, or where the rules ask for an approval, "Submit for
  approval …") saves the draft and publishes this page with the images and files it shows (`with_files`), in the dialog
  of the UI: the check, the note, the time. If saving has to ask first, because somebody else saved the page meanwhile,
  nothing is published. All one's own changes are published from the form editor or under "Changes".
* **The dialogs of the UI over the page** (publishing, a preview link, a comment, the AI service): the page opens the UI
  in a frame as large as the window, with what it asks for as a property of the element of the frame, which only a page
  of the same origin reaches; the UI then draws nothing but that dialog (`js/page-dialog.js`, `inline/ui-dialog.js`). So
  there is one such dialog, with one set of rules. A link in it opens its view of the UI in the window.
* **The menu "More"** has "Open in the form", "Page settings …", "Preview link …", "History", "Comments",
  "Accessibility" and "Discard draft"; what the check of accessibility found shows as a number on its button too. In
  windows of about 77 to 89rem and below 49rem, where the switch Draft | Saved (see below) has no room, it offers the
  saved page instead.
* **The page settings** (`inline/settings.js`) are the fields of the metadata of the type (`meta` in its definition, or
  the shared ones) that the page has no mark for, or hides: in one small form, with the inputs, the rules and the
  conditions of the others, and into the draft as one step. A translation has those of its own; what it shares with its
  original is named, with a link to it. Fields that need an editor of their own (`blocks`, `list`, `elements`,
  `date-notes`, `referring`) are named and changed in the form, as are who may see the page and the channels it is sent
  to. A type without metadata (`inherit_meta: false`) does not have the entry in the menu.
* **The comments in the page** (`inline/comments.js`) are the open ones of the form (see *Tasks*): their words are
  marked as a highlight of the browser (`::highlight(camus-comment)`, without an element in the text), and a speech
  bubble at the edge of the field opens each in the dialog of the UI. A new one is on the words chosen or on the whole
  field: from the toolbar of a text (`inline/texttools.js`), from the head of a small form, or with Ctrl+Alt+M. What was
  typed goes into the draft first, where the server looks for the words. They are read when the page loads, after a
  change of the draft and when the window comes back to the front. "Comments" in the menu lists them all; moving one is
  for the form.
* **The AI service in the page** (`inline/write.js`, where the site uses it for writing, `ai: [write]`): the sparkle in
  the toolbar of a text has the menu of the form (see [*AI assistance*](AI.md)), whose dialogs open over the page. In
  running text it works on the block one is in, which goes to the service in the block syntax and keeps its anchor and
  its style. What was typed goes into the draft first and a suggestion taken after it, so "Undo" takes back the
  suggestion alone.
* **Draft:** no change in the page changes the page itself, but the editor's **draft** of it: a copy per user and page
  in a storage of its own: `drafts` in the configuration (default `{driver: fs, dir: ./content/drafts}`), set up like a
  mount (`fs`, `mem`, `sql`) but not mounted into the virtual file system, so publishing, checkout, the overview of
  changes and the resource API never see a draft. The server refuses to start when it lies in (or around) a mount or in
  `publish.dir`. Typed text goes into the draft a moment after the last keystroke, at once when the focus leaves the
  field, the editor follows a link or switches views; inserting, moving, deleting an element, its settings and the
  values go there at once. While it is edited the page shows the draft, the bar says "Draft, not saved yet", **Save**
  makes the draft the page and **Discard draft** throws it away (after asking): nothing is lost and nothing is saved
  unasked. A change that is undone ends the draft (it would change nothing). **Undo** and **Redo** (two buttons in the
  bar and in the head of the form editor; Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y, on a Mac ⌘Z and ⇧⌘Z) go back and forth through
  the changes of the draft one by one: every change is a step (the text typed until a pause, an element inserted, moved
  or deleted, its settings, a value, a change in the form). The server keeps the steps beside the draft, the last 100
  and of those no more than 4 MB of text, so they hold across a reload and between the page and the form; undoing the
  first change ends the draft and doing it again begins it anew, a new change after an undo drops what was undone, and
  saving or discarding the draft ends them. In the page Ctrl+Z undoes a step in its fields as well (the page then shows
  the draft anew, at the same place); in the form running text does the same (it is the block editor of the page), an
  input and the YAML keep the browser's own undo of the typing, and Ctrl+Z undoes a step outside them. The **form
  editor** works on the same draft (see "Editorial UI"), so a page can be edited in both at once. The switch **Draft |
  Saved** shows the saved page beside the draft, to compare (`?camus-draft=off`; nothing is editable there). "View
  without editing" shows the draft as well, without anything to edit, and has the same switch beside its "Edit" button
  (which always opens the draft). The editor also sees their drafts of other pages where the page shows them (the
  navigation, the teasers of a list), and so does the preview of the form editor (`?camus-draft=on`); the theme and the
  settings of the site always come from the saved state. Nobody else sees a draft: not other editors, not the overview
  of changes, not publishing. If somebody saved the page since the draft began, the bar and the form editor say so, and
  saving asks: **Merge …** merges the draft with what was saved since it began (what only the saved page changed comes
  in, a text both changed in different lines is put together line by line, and the editor chooses a version for every
  field, and every passage of a text, both changed; in the page it merges at once where nothing needs a choice, else it
  leads to the form editor), **Save my draft anyway** replaces the whole page. Following a link away from a page with a
  draft asks whether to keep the draft or throw it away (or to stay), as leaving the form editor does, unless the user
  always keeps drafts (user settings); the view "Drafts" lists them all. Deleting a page or a folder drops every user's
  drafts of it, and moving it takes them along (a draft whose page the move rewrote, because references in it changed,
  counts as behind the page); drafts of pages that disappeared otherwise (a checkout, the file system) are marked as
  such under "Drafts" and removed when the server starts. `GET /_camus/api/drafts` lists the user's drafts (`path`,
  `site`, `title`, `type`, `url`, `updated`, `version`, `stale`, `gone`). API: `PATCH /_camus/api/models/{path}`,
  `PUT /_camus/api/models/{path}` (the whole page, `yaml` or `data`; `data` is written into the page as it is, only what
  changed, and `"rewritten": true` says when the page had to be written anew) and `POST /_camus/api/elements` with
  `"draft": true` change the draft (the first change begins it; the answer says with `"draft"` whether there is one now;
  for `data`, which cannot hold comments or a layout, a draft that says what the page says counts as undone),
  `GET /_camus/api/models/{path}?draft=1` returns it (`"draft": true`, `"stale": true` when the page was saved since it
  began, `undo` and `redo` the number of steps; without the parameter `"has_draft": true` says there is one),
  `POST /_camus/api/drafts/undo` and `POST /_camus/api/drafts/redo` (`{"path", "version"}`: the answer has `version`,
  `draft` and the steps left, `undo` and `redo`; `409` with `"nothing": true` when there is nothing to undo or do again,
  else a conflict as for a change of the draft, `"conflict"` `draft` or `changed`), `POST /_camus/api/drafts/save`
  (`{"path", "version", "force"}`; `409` with `"conflict"` `changed`, `gone` or `draft`),
  `GET /_camus/api/drafts/merge?path=` (the merge of the draft, as the page was when it began and the page now, proposed
  as for a conflict of a workspace: `conflicts`, `taken`, `combined`, `state`, and `base_known`, false for a draft that
  does not know how the page was when it began, where every field the two hold differently is a choice; `409`
  `no_conflict` when nobody saved the page since), `POST /_camus/api/drafts/merge` (`{"path", "state", "choices"}`:
  saves the merge into the page and drops the draft; `409` `merge_stale` when the draft or the page changed since the
  proposal, `422` `merge_choices` while a choice is missing) and `POST /_camus/api/drafts/discard` (`{"path"}`).
* **Who else works on the page:** nothing is locked, but an open editor (the form editor and the bar in the page) tells
  the editorial server every 15 seconds that it is open, and whether it holds changes. The head of the form editor names
  who else has the page open, who is changing it, and who keeps a draft of it while they are away ("Anna has unsaved
  changes to this page from …"); the bar in the page names the first of them. When somebody saves the page meanwhile, an
  editor without changes shows it as saved now and says who saved it (the page in its real view loads again, at the same
  place); one with changes keeps them, its draft counts as behind the page, and a note says who saved, with **What
  changed?** (their changes, field by field or line by line, from the page as the changes here began to the page now)
  and **Merge …**. The questions when saving conflicts name who saved or deleted the page as well, and show what they
  changed. Who saved comes from the journal (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)): a change
  written past Camus names nobody. `GET /_camus/api/presence/{path}?window=&version=&changing=1` is the heartbeat
  (`window`: the editor, made up by the UI; `version`: the version of the page it works on, or of the user's draft,
  whose beginning counts then; with `&drafts=1` the answer names the others' drafts too, which reads every draft, so the
  UI asks for them now and then):
  `{"every", "others": [{"user", "name", "open", "changing", "since", "draft"}], "elsewhere", "version", "gone", "behind", "by": {"user", "name", "at", "you"}}`;
  `&leave=1` ends it. It is a `GET` although it notes something: what it notes is held in memory and changes no content,
  so the audit, which hears of every writing request, does not hear of a heartbeat every 15 seconds; like a writing
  request it comes from the UI's own origin only. An editor not heard of for 90 seconds counts as closed. The editorial
  server that serves the UI is one at a time (see [*Active/passive*](OPERATIONS.md#activepassive)); after a switch the
  editors are known again with their next heartbeat. A `409` of saving (`changed`, `gone`, `deleted`) carries `by`, and
  for `changed` the page as it is now (`yaml`; saving a draft also `origin`, the page as the draft began), and
  `GET /_camus/api/models/{path}?draft=1` returns `origin` as well.
* **Saved over:** whoever made changes that somebody else then saved over without having seen them learns of it. That is
  a draft saved anyway although the page was saved since it began, a draft that began with **Keep my version** over a
  version the editor had not seen, and a merge that kept the other version of a field both changed. The server compares
  the page the saved version began from, the page it replaced and the page as saved (`yamlmerge.Lost`): only fields
  whose change is really gone count (a text both changed in different lines and merged with both lines keeps it), and
  nobody is told where the save keeps everything. Who made the changes comes from the journal (the saves between the two
  pages; where that chain breaks off, only whoever saved last). They see it in the editor of the page (a note above the
  form, a chip in the bar in the page) and in the card **Saved over your changes** on the dashboard, with what is lost
  and, where the history keeps their version (see *History of a page*), **Compare with your version**, until they click
  **OK**; by e-mail too, where they leave that on (the kind `overwritten`, see [*E-mails to the
  editors*](SETUP.md#e-mails-to-the-editors)). The question before saving over says that the other person will hear of
  it. The notices are kept in the user settings (at most 50 per person, none older than 30 days).
  `GET /_camus/api/notices` lists them, the newest first
  (`[{"id", "kind": "overwritten", "at", "by", "by_name", "path", "workspace", "title", "site", "fields": [{"path", "field"}], "merged", "state"}]`,
  `state` being the SHA-256 of the version that was saved over, for `#/history/<path>?with=<state>`),
  `POST /_camus/api/notices/dismiss` (`{"ids"}`) ends them, and the heartbeat carries those of its page (`notices`).
  Writing into a draft that begins over a version not seen sends what the changes began from: `origin` (the page,
  `PUT /_camus/api/models/{path}`) or `was` (the values of the fields of `set` before, `PATCH`).
* **From the editorial UI:** in the page editor ("Edit in the page") and in the content list ("In page")
  `/_camus/open/<site>/<path>` opens the page in its real view. The preview in the UI itself is a plain preview
  (`?camus-view=plain`, without the bar) of the editor's drafts (`&camus-draft=on`). For the form of a page it carries
  the marks of the fields and content elements as well (`&camus-marks=on`, `data-camus-field` and
  `data-camus-element` with their paths, nothing else of the editor; never cached): by them the preview follows the
  form as it scrolls (between two places both show, in step), and a click in the preview leads to the place in the
  form (`js/formpreview.js`).
* **Several sites:** which site appears at an address is decided by the host; if the editorial server has no assignment
  for it, the cookie `camus_site` remembers the one opened last.

| Field kind | Editing |
|---|---|
| `text` | Headlines, teasers: one click, type. Enter ends the line. |
| `plain` | Multi-line text without markup (e.g. the running text of the built-in theme). |
| `blocks` | **Block editor** (see below) for texts that the theme outputs with `blocks` and `inline`; the form has the same one. |
| `image` | One click opens a **small form with the image and its description**, where the type has a field for it (`<field>_alt` beside `<field>`, or `alt` beside `image`): the image large, a button to the **media picker in the page** (images of the site with preview, search, as a list or by folder, uploading), and the description below. Once another image is chosen, the form asks whether the description still fits; “Apply” puts both into the draft in one step, and the page reloads. Below the description stands what there is to describe the image with: the description the media have in the language of the page, to take over; on a page in another language that of its original, or else the one the media have in their main language, to have the AI service translate it; and a suggestion of the AI service (where the site, or the library for its images, uses it for that, see [AI.md](AI.md)). Each goes into the input, never into the draft by itself. An empty place asks for the image first; an image file dropped on the place is uploaded and stands in the form. An image without such a field (a card, a stage) is chosen in the picker at once and appears in place. A translation shows the image of its original: there `Env.Field` marks the place with the description, which the translation has of its own (`image-alt`), and a click changes that alone. |
| `select`, `date`, `datetime`, `url` | Values the page shows otherwise than they are stored (“Teilzeit” for `part-time`, “30. November 2026” for `2026-11-30`, a button for a link): one click opens a **small form** with the input of the field from its definition (the options with their labels, a date, a date with a time and “all day”, a link). The end of an event (`not_before: start`) is in the same form as its start. “Apply” puts the value into the draft together with the typed text, and the page reloads to show it as the theme renders it; an emptied optional field is left out, as in the form. |
| `value` | The value of a field of another kind, however the page shows it: a text of several lines with one entry per line as a list, tags as chips or joined in a sentence, a text inside a sentence (“applies to …”), a number (“Episode 3”), a yes or no, a time of day, an e-mail address, a phone number, a color, the options of a choice of several. One click opens the **small form** with the input of the field from its definition (a text box for a text of several lines, a line for tags, separated by commas, with the tags of the site as suggestions as in the form, a field for a number, a checkbox for yes or no, the inputs of their kinds for a time, an address and a number, the code of a color with a color picker, a box to tick for each option); “Apply” puts it into the draft, and the page reloads to show it. |
| `references` | A list of references (a field `references`), however the page shows it (Aurora: the cards below an article), edited **like the content elements**: every entry the theme marks (`Env.ListItem`) gets the toolbar of an element (a handle to drag it elsewhere in the list, or, clicked, to move it with the arrow keys; earlier, later, take it out), and at the end of the list “Add a page” chooses one of the pages of the site (only those of the types the field names, `types`), “Add a file” a file of the site or the library, as the field allows (`only`), until there are as many as it allows (`max`). Every change goes into the draft at once and the page reloads. An entry that leads nowhere shows in its place what is missing. “Edit the list” opens the whole list in the **small form** of the values, each page by its title and each file by its name, to change several things at once. The cards do not lead away while editing. |
| `list` | A list of entries (a field `list`), however the page shows it (the built-in template: cards, or a table where the entries hold short values only), edited **like the content elements** too: every entry the theme marks (`Env.ListItem`) gets the toolbar of an element (the handle, earlier, later, change all its fields in a small form, delete after a question), and at the end of the list “Add an entry” opens the same form for a new one, until there are as many as the field allows (`max`). The values of an entry are fields of their own (`fields.members.2.role`), typed in place or chosen in the small form of values. Every change goes into the draft at once and the page reloads; the server gives a new entry its id. In a translation only the texts of the entries are marked, at their places in the translation, by the ids of the entries. |

**Block editor** (it works like Editor.js, but without a dependency and without HTML in the content): paragraph, heading
(`##`), subheading (`###`), quote (`>`), list (`-`), numbered list (`1.`), table (`|`, see *Tables in the text* below).
*Enter* splits the block, at the start of a paragraph `## `, `### `, `> `, `- ` and `1. ` (any number: the list begins
with it) convert it as they are typed, the bar above the block converts, moves (↑ ↓) and deletes, *Backspace* at the
start joins with the predecessor, "Add block" at the end of the text appends one of the kind chosen in its menu.
*Shift+Enter* breaks the line inside a paragraph or a quote; in the text the line ends in `\` (as in CommonMark), and
the page shows `<br>`. **Lists in lists:** *Tab* moves an item into the list of the item before it, *Shift+Tab* back out
(with the items inside it), as do the two indent buttons of the bar; in the text an item inside another is indented to
where the text of that one begins (`- `: two spaces, `1. `: three), five levels at most. *Enter* in an empty item moves
it out one level, at the outer level it ends the list; *Backspace* at the start of an item moves it out one level, the
first item of a list becomes a paragraph. The buttons for the two kinds of list change the list the caret is in; in the
page the template function `list` renders a list with the lists in its items (`<ol start="3">` for one that begins with
3). The content stays text with the familiar syntax; a paragraph that itself should start with `## `, `### `, `> `, `- `
or `1. ` is protected with `\` (`\## not a heading`; the editor does that itself, `blocks` removes it again). **Marks in
the text** (bold, italic, struck through, highlighted, code, superscript, subscript) stay text as well, in a notation
like Markdown's: `**bold**`, `_italic_` (or `*italic*`), `~~struck through~~`, `==highlighted==`, `` `code` ``, `m^2^`,
`H~2~O`; the template function `inline` shows them as `<strong>`, `<em>`, `<s>`, `<mark>`, `<code>`, `<sup>` and
`<sub>`. The bar above the block has a button for each, and there are keys (Ctrl/⌘ + B, I, E, Ctrl/⌘ + Shift + X and H,
Ctrl/⌘ + . for superscript and Ctrl/⌘ + , for subscript): a selection gets the mark or, if all of it has it, loses it; a
selection that begins or ends inside a word, and a caret inside a word, take the whole word (as a word processor does);
at a caret elsewhere the mark applies to what is typed next. The marks stay through splitting, joining and converting
blocks, and pasted text in the notation keeps them. A mark begins only in front of a word and ends only after one, never
inside a word: `Künstler*innen`, `snake_case`, ``Käpt`n``, `a == b` and `5 * 3` stay as they are, and a backslash makes
a mark character text (`\*`; the editor does that itself). So a mark cannot cover part of a word: the editor gives it
the whole word and shows that when the text is left. Superscript and subscript are the exception: they mark what is
selected, a part of a word too (`m^2^`, `CO~2~`, `1^st^`), hold no space (a selection of several words gets them around
each word), and exclude each other; `~~` is always struck through, and `x^2 + y^2` stays text. The editor writes italic
with `_`, so that two marks next to each other never share a character (`**bold**_italic_` cannot mean two things).
**Pasting** text in the block syntax makes blocks of it, with its marks; what a word processor (Word, LibreOffice),
Google Docs or a web page put on the clipboard as HTML comes as the blocks and marks the syntax has for it: headings,
paragraphs, quotes, line breaks, lists in lists (Word's list paragraphs and Google Docs' levels too), tables, bold,
italic, struck through, highlighted, code, superscript, subscript and links to web addresses, e-mail addresses and
numbers; everything else becomes plain text (colors, fonts, underline; a table of one column a paragraph per row),
images and scripts are left out, and nothing of the HTML stays in the content. HTML that says no more than its text (a
code editor, say) is pasted as its text, in the block syntax. A list pasted into an item joins that list. **In the
form** a field of running text is the same block editor, in a box of its own: the same blocks, bar, keys and pasting,
everything below as in the page; the field holds its text in the block syntax, which the YAML tab shows, and setting it
there draws the blocks anew.

### Links and anchors in the text

A link has a text of its own: `[tickets](https://…)`, `{target=_blank}` right after it opens it in a new tab
(`target="_blank" rel="noopener"`). It leads to a web address, `mailto:…`, `tel:…`, a page or a file of the site
(`ref:/page`, also `ref:/page#name`; `ref:/media/flyer.pdf`), a file of the library (`lib:/media/bylaws.pdf`, see [*The
library*](CONCEPTS.md#the-library)) or an anchor on the page itself (`#name`); anything else stays text. `{#name}` at
the end of a paragraph, a heading or a quote is an anchor: its block gets the id `name`. A reference becomes the address
of the page when the page is rendered (in the preview under its prefix, in audit mode with the release); a link to a
page that is gone keeps its text only. The link check knows these links: publishing waits for a link to a missing page
or anchor (`#name` on the page itself, `ref:/page#name` elsewhere), a page that running text links to cannot be deleted,
and moving it updates the links. In the page, "Link" (Ctrl/⌘ + K) in the bar of a block makes the selection a link, or a
text of its own when nothing is selected; the dialog suggests the pages of the site and the anchors of the page, and
reads `/page`, `www.…`, an e-mail address or a number as what they mean; with the caret in a link it changes or removes
it. "#" gives the block an anchor (named after its text, one of this page alone). A link to a page that is gone is
struck through while editing. "Choose a page" in the dialog picks the target by folder and with a search, as a reference
of the page does (`ref:/…`).

### Tables in the text

A block whose lines all begin with `|` is a table, as Markdown writes tables: one row per line, its cells separated by
`|` (`\|` is a `|` in a cell). A line of dashes below the first row makes it the head (`<th>`), and its cells say how
the columns are aligned: `:--` left, `:-:` centered, `--:` right, `---` as the theme has it; one above the first row
aligns the columns of a table without a head. A cell holds one line of text with marks, links and text styles; a row
with fewer cells than the others is filled up with empty ones. A paragraph that itself begins with `|` is protected
with `\`.

```
| Day | Time | Place |
|---|--:|:-:|
| Monday | 6 pm | Hall |
| Tuesday | 7 pm | [Garden](ref:/venues/garden) |
```

The page shows it as `<table>` in `<div class="text-table">`, which scrolls sideways where the table is wider than the
text, with lines between the rows where the theme has no look of its own for tables. In the page every cell is edited in
place, as a grid: *Tab* goes to the next cell (after the last one into a new row), *Shift+Tab* back, *Enter* to the cell
below (after the last row into a new one; in an empty last row it leaves the table for a paragraph after it), the arrows
up and down at the edge of a cell to the cell above or below, and on out of the table. The bar of a table adds a row
below the one with the caret and a column after it, deletes them (the last one deletes the table), switches the head row
on and off and aligns the column (as the theme has it, centered, right). "Table" in the bar makes a paragraph or a list
a table (a row for each line or item, its text in the first cell), and a table a paragraph or a list (a block or an item
for each row); "Add block" adds a new one of two columns and two rows, the first the head; *Backspace* in an empty table
makes it a paragraph again. A table has no anchor and no style. A table pasted from a word processor, Google Docs or a
web page comes as a table (a cell keeps its marks and links, its paragraphs and lists as one line; a table of one
column, which lays out a page, as its text); text pasted into a cell goes into it as one line. The search reads every
cell, the link check every link in a cell.

### Styles in the text

A paragraph, a heading or a quote can have a **paragraph style** of the theme, a span of text in it a **text style**:
`{.lead}` at the end of the block (beside an anchor: `{#name .lead}`), `[text]{.accent}` around the span (a part of a
word too; a link can have one: `[tickets](https://…){.accent}`, beside a new tab: `{.accent target=_blank}`). The page
gets the class `style-<name>` on the element of the block or on a `<span>` (an `<a>`) around the span, and the theme
says what it looks like. Every theme has the styles of the core: for paragraphs *Lead* (`lead`, larger), *Notice*
(`note`, a box in the accent color), *Warning* (`warning`, an amber box), *Small print* (`small`) and *Centered*
(`center`); for text *Accent color* (`accent`), *Large* (`large`) and *Small* (`small`). A theme adds its own and can
give those of the core a look of its own (see [*Pages, themes and
extensions*](CONCEPTS.md#pages-themes-and-extensions)). Colors and sizes come from the theme this way, never from the
text: a site stays in its design, and another theme changes them all at once. In the page, the bar of a block has
"Paragraph style" (after "#") and "Text style" (after "Link"), each a menu with the styles of the theme, "No style"
first and the current one checked. The text style applies to the selection, without one to the span with a style the
caret is in or else to the word at the caret; choosing the style a span has, or "No style", takes it away. A span with a
style holds marks, but no link and no other span. *Enter* at the end of a block with a style begins a paragraph without
it; splitting it in the middle keeps the style on both parts. A list has no style. Pasted text keeps the styles it has
in the notation, and HTML from another page of Camus keeps its classes `style-<name>`. A style the theme does not know
stays in the text and keeps its class.

### Only what you changed is saved, and the file stays as it was

`PATCH /_camus/api/models/{path}` replaces only the text range of the changed values; comments, order and formatting of
everything else stay byte for byte (the YAML library itself loses comments when replacing and can produce invalid YAML,
which is why Camus replaces the text itself). Every change is then checked semantically: the result must be exactly the
old content plus the one new value. Where that is not possible safely (values in `{…}` notation), the file is rewritten,
and the UI says explicitly that comments were lost in the process (`comments_preserved: false`). A text that ends with a
line break, as a block in the YAML does (`body: |`), keeps it when the new one comes without it: the page does not show
that line break, and so Git shows only the lines somebody changed. If somebody else has saved the page in the meantime
(version check), the editor asks; overwriting only affects the edited fields. Missing fields (e.g. an empty teaser) are
created at the right place when saving. An entry `{"path": "fields.deadline", "remove": true}` leaves an emptied field
out: only its lines go (for fields of the page and of its metadata, never for the title or the type). An entry
`{"path": "fields.related", "list": ["ref:/a", …]}` sets a list of texts (up to 100, for a field of the page or of its
metadata): only the lines of that entry are written anew. A `value` is a text, or a number or `true`/`false` for a field
of the page or of its metadata (`{"path": "fields.episode", "value": 3}`), written on the line of its entry, or a
mapping for a field of the page (`{"path": "fields.repeat", "value": {"every": "week", "interval": 2}}`), written as
YAML below its name, the keys in the order they are sent.

**For theme authors:** the editor only knows what the theme marks. `{{ .Env.Field "<path>" "<kind>" }}` outputs the
attributes in editing mode and **nothing** otherwise: the delivered HTML stays unchanged (measured: all pages of the
demo sites live byte-identical before and after marking).

```gotemplate
<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>
{{with .Model.Fields.teaser}}<p class="lead"{{$.Env.Field "fields.teaser" "text"}}>{{.}}</p>
{{else}}{{if $.Env.Editing}}<p class="lead"{{$.Env.Field "fields.teaser" "text" "Add a short description …"}}></p>{{end}}{{end}}
<div class="prose"{{.Env.Field "fields.body" "blocks" "Write the text …"}}>{{template "prose" .Model.Fields.body}}</div>
<figure{{$.Env.Field "fields.image" "image"}}>…</figure>
{{with .Model.Fields.employment}}<span{{$.Env.Field "fields.employment" "select"}}>{{template "employment" .}}</span>{{end}}
<time datetime="{{.Env.Fmt "iso" .Model.Fields.start}}"{{.Env.Field "fields.start" "datetime"}}>{{.Env.When .Model.Fields.start .Model.Fields.end}}</time>
<a class="button" href="{{.Env.URL .Model.Fields.apply_url}}"{{.Env.Field "fields.apply_url" "url"}}>Apply now</a>
```

A value (`select`, `date`, `datetime`, `url`, `value`, `references`) needs the definition of its field, in the type of
the page (`fields.…`, `meta.…`) or of the content element around it; the form follows that definition. The rule of a
recurring event is a value as well (`{{.Env.Field "fields.repeat" "value"}}` on what `Env.Repeats` writes; its form has
the inputs of the editor), and each date `Env.Dates` lists is marked with `Env.DateField` (see
[*Events*](SITES.md#events)). A link marked this way does not lead away while editing. A list of references is a field
of the page or of its metadata. The template marks the list with `Field` and each entry with `ListItem`, on an element
it writes itself around the entry, also where the entry shows nothing (a page that is not there); with no entries it
shows the place only where it can be edited (`Field` is empty outside editing and in a translation, which shows the list
of its original):

```gohtml
{{with .Model.Fields.related}}
<section class="related"{{$.Env.Field "fields.related" "references"}}>
  {{range $i, $ref := .}}<div{{$.Env.ListItem "fields.related" $i}}>{{$.Env.Render $ref "card"}}</div>{{end}}
</section>
{{else}}{{with .Env.Field "fields.related" "references"}}<section class="related"{{.}}></section>{{end}}{{end}}
```

A list of entries (`list`) is marked the same way, with its entries; the values of an entry are fields with their path
in the list, and a list in an entry is a list of its own (`fields.members.0.links`). `{{.Env.Fields .Model}}` does all
of it with the built-in template `field-list`:

```gohtml
{{with .Model.Fields.members}}
<ul class="board"{{$.Env.Field "fields.members" "list"}}>
  {{range $i, $member := .}}<li{{$.Env.ListItem "fields.members" $i}}>
    <strong{{$.Env.Field (printf "fields.members.%d.name" $i) "text"}}>{{$member.name}}</strong>
    <span{{$.Env.Field (printf "fields.members.%d.role" $i) "text"}}>{{$member.role}}</span>
  </li>{{end}}
</ul>
{{end}}
```
Paths are field paths (`fields.items.0.label`); the third parameter is a placeholder for empty fields (`Env.Editing`
shows empty elements that are otherwise hidden). Only the **main page** is editable: teasers and cards of other pages
that are embedded with `Env.Render` are never marked (their fields belong to other files). The script is injected into
the full view independently of the theme (`render.InjectEditor`); the shipped themes (`camus-default`, `paper` and those
of the extensions: `aurora`, `stage`, `broadsheet`, `manual`, `podium`, `agora`) are marked. As with the preview, the
theme runs in the origin of the editorial UI.
