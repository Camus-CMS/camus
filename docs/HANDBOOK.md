# Editorial handbook

**English** · [Deutsch](HANDBOOK.de.md)

This handbook is for everybody who looks after content with Camus: writing pages, uploading images, translating and
publishing. It describes the editorial UI as you see it, with the names of its buttons. How to set up Camus is in
[SETUP.md](SETUP.md), how to run it in [OPERATIONS.md](OPERATIONS.md), how the media are meant to work in
[DAM.md](DAM.md).

## Contents

1. [The essentials](#1-the-essentials)
2. [Signing in and the interface](#2-signing-in-and-the-interface)
3. [Finding and creating pages](#3-finding-and-creating-pages)
4. [Editing pages](#4-editing-pages)
5. [Content elements](#5-content-elements)
6. [Special pages](#6-special-pages)
7. [Copying, moving, deleting, undoing](#7-copying-moving-deleting-undoing)
8. [Media](#8-media)
9. [Content in several languages](#9-content-in-several-languages)
10. [AI assistance](#10-ai-assistance)
11. [Tasks](#11-tasks)
12. [Publishing](#12-publishing)
13. [The settings of a site](#13-the-settings-of-a-site)
14. [Search engines and shared links](#14-search-engines-and-shared-links)
15. [Newsletter and e-mail subscriptions](#15-newsletter-and-e-mail-subscriptions)
16. [Frequent questions](#16-frequent-questions)
17. [Keyboard shortcuts](#17-keyboard-shortcuts)
18. [Terms](#18-terms)

## 1. The essentials

In Camus every page is a file. What you do to it goes through three stages, and only the last one is seen by the
visitors of the website:

| Stage | Who sees it | How it gets there |
|---|---|---|
| **Draft** | only you | every change in the form or in the page goes into it by itself |
| **Saved** (the *working tree*) | the whole editorial team, not the visitors yet | **Save** makes your draft the page |
| **Live** (a *release*) | every visitor | **Publish**, or submit and somebody else approves |

So:

* **Nothing gets lost and nothing goes live unasked.** Your draft stays until you save it or throw it away, for days
  and in any browser.
* **Saved is not published yet.** Whether something is on the website is decided by publishing (see
  [chapter 12](#12-publishing)).
* **What was live once can be brought back.** Every publish makes a release, and Camus keeps the releases. What was
  never published, though, has no wastebasket.
* **Links do not break.** Camus knows which page refers to which: a page something still points to cannot be deleted,
  moving takes the references along, and a release with a broken link does not go live.

## 2. Signing in and the interface

### Signing in

The editorial UI is at `/_camus/ui/` on the address of your editorial server; you get the address from whoever looks
after Camus. You sign in with your name and password or, where it is set up, through Google, Keycloak or another
sign-in service of your organization. If you got a one-time password, you choose your own on your first sign-in; until
then only **My account** works. You change your password at any time under **My account → Change password**;
**Sign out** is the button at the very right of the top bar (in a narrow window at the foot of the menu). Where you sign
in through a portal of your organization, both are there instead of in Camus.

Forgot your password? Where Camus sends e-mails, the sign-in page has **Forgot your password?**: give your name or your
e-mail address, and you get a link by e-mail with which you choose a new password within the hour; then you sign in
with it, with your second factor as always. Without an e-mail address on your account, whoever looks after Camus gives
you a one-time password.

Signed in through a service, and the sign-in page says it sent a link to your address? Some services (Microsoft, for
one) do not tell Camus that your e-mail address is really yours. The first time, Camus therefore sends a link to it:
open it within 30 minutes **in the same browser** and choose **Confirm and sign in**. From then on the service alone
signs you in.

**Passkeys and second factor:** under **My account → Passkeys** you add a passkey: you confirm it with your password,
give it a name, and your browser asks where to keep it, on this computer, on your phone or on a security key; whenever
you use it, it asks for your PIN, your fingerprint or your face. With a passkey you sign in without your password
(**Sign in with a passkey** on the sign-in page), and a sign-in with your password asks for it as well. Instead of a
passkey, or besides, you can set up an authenticator app on your phone under **My account → Authenticator app**
(Microsoft Authenticator, Google Authenticator, 1Password or another): you confirm it with your password, scan the QR
code with the app and enter the code it shows. From then on a sign-in with your password asks for a passkey or a code
of the app. Keep the 10 recovery codes you get with the app in a safe place, apart from your phone: without the app,
each of them signs you in once. Where your account needs a second factor, you add it when you next sign in; where it
needs a passkey, the codes of an app do not count. If your passkeys and your phone are lost and no recovery code is
left, an administrator removes your second factors under **Users**, and you add new ones. Where you sign in through a
service of your organization, that service asks for its own second factor.

**Sessions:** under **My account → Sessions** you see where you are signed in: the browser, how and when it signed in,
its last request and when it ends without another. A session ends when you sign out in it, after a while without a
request (an hour, unless your Camus is set otherwise) and at the latest after 12 hours. **End** ends one of your other
sessions at once, **End all other sessions** all of them but the one you are working in: for a computer you left signed
in, or when you think somebody else uses your account. An administrator sees and ends the sessions of every account
under **Users → Sessions**.

**API tokens:** a script that works with Camus for you (a backup, publishing from a pipeline) uses an API token, never
your password. Under **My account → API tokens**, **New token** asks for its name, its roles (yours, or fewer) and how
long it counts, and your password confirms it. Camus shows the token once: copy it into the secret store of the script
at once. The token reaches the API only, not the interface, and it cannot make another one. It counts until it expires
or you **revoke** it; a new password does not end it. Revoke a token you no longer need, or one that may have got into
the wrong hands. An administrator sees and revokes the tokens of every account under **Users → Tokens**.

Who gets an account and which roles it has, an administrator decides (under **Users**): roles of its own, and **groups**
whose roles it has on top of them. Where you sign in through a service of your organization, that service may put you
into groups as well, at every sign-in.

### The interface at a glance

![The dashboard: the areas on the left, the site and the language at the top, and cards with what waits for a decision, the tasks and drafts of the editor, the requests waiting for approval, what is not published yet, what happens soon, what went live last and the hints.](images/en/dashboard.webp)

* **On the left, the areas**, in groups: the **Dashboard** and the work on the content with **Content**, **Media**,
  **Drafts**, **Tasks**, **Search** and **Trash**; under *Publishing* the way to the live site with **Changes**,
  **Approvals**, **Releases** and, where the live servers count the visits, **Statistics**; administrators also see
  *Administration* with **Sites**, **Users**, **Extensions** and **Maintenance**, which folds away under its heading
  and then shows only the area you are in. **Drafts** says how many drafts you have, **Tasks** how many open tasks
  there are for you, **Approvals** how many requests you may decide on.
* **The menu button** at the top left opens and closes the column of the areas. Open, it shows their icons with their
  names; closed, the icons alone, which leaves the content more room, and pointing at an icon or reaching it with the
  keyboard shows its name beside it. Your browser remembers your choice; until you choose, the column is open in a
  window of 1200 pixels and more. In a narrow window and on a phone held across, the areas open over the content.
* **The dashboard** is where the interface opens: what waits for you, at a glance. **For your decision** lists the
  requests you may approve (where you decide about any), **Saved over your changes** the pages somebody saved over
  changes of yours (only while there are any), **My tasks** the open tasks for you, the overdue ones first, **My
  drafts** your drafts, **My requests** what you submitted and what others decided about it in the last two weeks, **Not
  published yet** the changes by site, **Coming up** what goes live or offline at a time next (see [The
  calendar](#the-calendar)), **Live** what went live last, **Hints** what Camus finds lacking, and, where the live
  servers count the visits, the visits of the last 7 days, and the cards of the plugins your sites use (see
  [Plugins](#plugins)). The cards that hold something come first; one with nothing to show is a slim line at the end
  (like *My drafts: You have no drafts.*). The cards close up in their columns, without gaps below short ones. Each
  card leads to its area. When you come back to the dashboard from another tab or program, where you may have
  published or done a task, the cards load anew in place; **Reload** does it at once.
* **At the top, the site:** the selector in the top bar chooses the site you work on. It holds for this browser tab; in
  a second tab you can work on another site.
* **At the top right:** the language of the interface (English, German, and any other language an administrator
  installed as a language pack), the color scheme (light, dark or like the system) and your name with **My account**.
  In a narrow window, as on a phone, the top bar keeps to one line: the language, the color scheme and **Sign out** are
  at the foot of the menu there. On a tablet or a phone held across, your account shows as its initial alone.
* **Lists too wide for the window,** as the releases, the trash or the sites on a phone, do not slide sideways: first
  the buttons of their rows wrap, and where that is not enough every row becomes a block of its own, each value with
  the name of its column in front of it and the buttons below.

### Your settings

Under **My account** you choose for yourself:

![My account: who is signed in with which roles, and the settings color scheme, language, start site and start area.](images/en/account.webp)

* the **Color scheme** and the **Language** of the interface,
* the **Start site** (the site the interface chooses when it opens) and the **Start area** (Dashboard, Changes,
  Content, Media, Tasks, Extensions or Releases),
* **Always keep drafts when leaving the editor**: without it, leaving a page with a draft asks whether you keep it or
  throw it away,
* **E-mails**, where the editorial server sends any: requests for an approval you may decide about, what became of your
  requests (and of those of the workspaces you manage), and tasks given to you with the comments on your tasks; for
  whoever moderates a site that takes comments, the comments of visitors that wait and those reported; for
  administrators also new versions
  of the extensions and themes installed from a catalog, and withdrawn ones. For each kind you choose **At once** (until
  you choose otherwise), **Once a day** or **Not at all**. What comes once a day waits and goes out in one e-mail at the
  time you set below the kinds (07:00 unless you choose another), in the time zone of the browser in which you chose it;
  the page says how many e-mails wait and when they go out. They go to the e-mail address of your account; without one
  an administrator adds it under **Users**. Where you sign in through your organization's login, they go to the address
  it names, as long as you sign in at least once in 30 days. A link in the e-mail leads to the place in the interface, a
  task opens right away.

Your settings hold in every browser you sign in with.

### Camus in another language

Camus speaks English and German; further languages come as **language packs**, which anybody can make and share. Under
**Extensions**, the card **Languages** shows each language with a bar of how many of the texts of Camus it translates
(hover over it to see it per part). What a pack does not translate appears in English. A site with content in a
language that has no pack shows it under **Sites** and among the hints, and publishing it says so.

* **Translating Camus in the browser:** with the role `translator` (every language) or `translator-fr` (French only),
  **Translate** in the navigation lists your languages and how far each is; administrators find **Translate** in the
  row of a language, and **Translate here** for a new one. A new language gets its name first, as it calls itself
  ("Français"). Then each text of Camus stands beside the English one and, to help, the German one (choose another
  under **Beside the English**): type the translation, and it is saved as you leave the field. Keep the placeholders
  in curly brackets (`{name}`) as they are; a text with a number has a field for each form of your language, labelled
  with numbers it is for. What cannot be saved stays marked, with the reason. The interface speaks a text at once, the
  websites after the next publish. **Dates and numbers** is how your language writes them, as a whole.
* **Translating in a file:** enter the code of the language (`fr`, `pt-BR`) beside **Download template** and translate
  the files in the ZIP; for a language that is there already, **Template** in its row brings what is translated so far.
  Everybody may download a template.
* **Installing a pack** is for administrators: **Upload language pack** takes the ZIP; a catalog may offer packs as
  well. The interface speaks the new language at once; the websites show it to visitors after the next publish, as with
  a theme. **Remove** takes it out again.

### Roles: who may do what

| Role | may |
|---|---|
| **Editor** (`editor`) | edit, create, move and delete pages and media, edit in the page, restore what was deleted, submit changes for approval, create, take on and finish tasks |
| **Publisher** (`publisher`) | also publish, approve or reject the requests of others, make an earlier release live, save the settings of a site, decide who may see a page (see [Who may see a page](#who-may-see-a-page)), set up workspaces and work in every one (see [Workspaces](#workspaces-working-apart)) |
| **Administrator** (`admin`) | everything: also manage sites, users, themes and extensions, choose the theme of a site |
| **Auditor** (`auditor`) | look at earlier states of the website on the audit server |
| **Translator** (`translator`, or `translator-fr` for one language) | translate the texts of Camus itself (see [Camus in another language](#camus-in-another-language)); without the role editor, nothing else |

Whoever only approves, a publisher or compliance, say, needs no role editor (see [Four-eyes
approval](#four-eyes-approval)).

A site can have **people of its own**: an administrator chooses them under **Sites** in the dialog of the site (managers
and editors, each with **Choose …**: people, groups or roles). Then only they and the administrators see that site; for
everybody else it does not appear at all, not in the selection of the sites, not in the search, the changes, the
requests, the releases or the tasks. Its editors work in it as editors. Its managers also publish it, decide its
requests, change its settings, who may see its pages and its visitors, set up its workspaces and name its editors
under **Sites → People …**. "Publish everything" publishes only the sites you publish; the others stay as they are live.

A folder, a page or a file can have **people of its own** as well, for a part of a site that belongs to some of its
people only, such as the job offers or the imprint. Whoever runs the site (an administrator, or a manager of a site with
people of its own) chooses them in the content view with **People …**: for a folder in the menu **Folder ▾** above its
list or under **More ▾** of its row, for a page or a file under **More ▾** of its row; its managers name its editors
themselves. Then only they change it, and what lies in it, besides those who run the site and the managers of the
folders around it. Everybody else still reads it, unless it is hidden: the list marks it, the editor says so above the
form, and **Edit in the page** shows it without editing it. Its managers also publish it. What you move or rename takes
its people along.

Such a part can also be **hidden from everybody else**: tick it in the same dialog, and name its **readers** if some
should see it without changing it. Then, here in the editorial system, only its people and readers see it, besides
those who run the site and the managers of the folders around it; for everybody else it is not there, not in the
lists, the search, the changes, the requests or the entries of its forms, and the list marks it for those who see it.
Whoever does not see it cannot create anything at its name either ("the name is not free"). A link to one of its pages
tells them "a page you do not see", and the preview of a page says at the bottom when it leaves out parts. A request
that holds changes in it is decided by somebody who sees all of it. In a workspace, a change in it is counted for
everybody else, not shown, and only somebody who sees it takes or discards all of the changes of the workspace. On the
live site a hidden part is like any other: who may see it there, **Who may see it** says.

What you may not do, the interface mostly does not offer; where it does, it says why it cannot be done.

## 3. Finding and creating pages

### The content view

**Content** shows the folders and pages of the chosen site, each with its **Title** and its **File** apart, and
its **Kind**: the title of its type, such as *Page*, *Event* or *Start page*. A folder has the title of its own page
(its `index.yaml`); that page comes first in the folder, marked **Page of the folder** (in the top folder **Home
page**), the folders after it. A folder whose page is of a kind of its own is of that kind (a working group, an event
overview), and where events lie in it or below it, it says how many dates lie ahead (**3 upcoming dates**, counted as
the lists of the website count them). The path above the list names the folders by the titles of their pages, as
in *Program › Music › 2027*. A page with a date shows it in the column **Date**: an event its start, an article its
date. Until you choose an order, a folder whose pages mostly have a date (events, articles) and a folder of folders of
years (`2026`, `2027`) list the newest first, every other folder by the title. A click on **Title**, **Date**
or **File** at the top of the list sorts it by that (the date from the newest, the others from A), a second click the
other way round; the browser remembers it. By the date, a folder counts with the newest page in it, and what has no date
comes last. Where the window is narrow, the name of the file stands below the title. A click on a folder opens it, a
click on a page the editor. Small marks say what changed compared with the website: **+** new, **~** changed, **−**
deleted. The chip **Draft** shows where you have a draft; **Draft · conflict** means somebody saved the page since your
draft began. A folder counts the drafts in it. The round badge in front of an entry tells its kind by its color and
symbol: pages in the color of Camus (the home page with a house), folders in ocher, the folder of a further language in
green with the sign of translating, other files and the settings of the site in gray; an image shows itself. A page
whose type gives it a color, such as a working group, and its folder have that color.

![The content view of the demo site: the home page first, then its folders, each with its title, its file, its kind, language versions and status, and at the top the buttons New page, New folder and Upload files.](images/en/content.webp)

The top folder of a site also lists:

* **Navigation**: the menu of the site (see [Navigation](#navigation)),
* **Site settings**: theme, colors, texts (see [chapter 13](#13-the-settings-of-a-site)),
* **Not-found page**: what visitors see for an address that does not exist (see [The not-found
  page](#the-not-found-page)),
* where the theme has one, a further menu by its title, such as the **Footer** of the theme Stage (`_footer.yaml`).

Every row has its buttons: **In page** opens the page in its real look for editing, **More ▾** leads to copying, moving,
history and undoing (see [chapter 7](#7-copying-moving-deleting-undoing)) and has **Delete** as its last item. On a site
with several languages every row shows its languages (see [chapter 9](#9-content-in-several-languages)). A right-click
on a row opens its **More ▾** where the pointer is; with Shift held, the browser keeps its own menu. A click on the icon
of a row, or on the row beside its title and buttons, chooses it, to delete, move or copy several at once (see [Several
at once](#several-at-once)). On a tablet the list leaves out the kind, which the badge in front of the title shows; on
a phone it leaves out **Edit** as well (the title leads there too), shows the date below the title, and **In page**
shows only its icon. Files whose names begin with a dot, like the `.DS_Store` of a
Mac, are never public and are not listed. Above the list stand **New page**, **New event** (where events lie in the
folder or below it, see [A new event](#a-new-event)), **New folder** and **Upload files**, and the menu **Folder ▾** (in
the top folder **Site ▾**) with what the folder can be given: **Who may see it**, **People …**, **Channels …**
and **Offline from …**. The **More ▾** of a folder's row holds them as well.

### Creating a page

![The dialog New page with the fields Title, File name and Type, the type most pages of the folder have already chosen.](images/en/new-page.webp)

1. In **Content**, open the folder the page belongs in.
2. Click **New page**.
3. Enter the **Title** and choose the **Type**. The **File name** is optional: without it Camus makes one from the
   title.
4. **Create** opens the new page in the editor.

**The file name is the address.** A page `my-post` in the folder `posts` is at `/posts/my-post`. Choose it with care;
renaming later works, with a redirect from the old address (see [chapter 7](#7-copying-moving-deleting-undoing)). The
page `index` of a folder is its home page: `posts/index` has the address `/posts`.

The **types** every site has:

| Type | for |
|---|---|
| **Article** | a post with a date, author, tags, short description, cover image, text and [content elements](#5-content-elements) |
| **Page** | a free page with a short description, cover image, text and [content elements](#5-content-elements) |
| **Event** | a date with a start, an end and a venue (see [Events](#events-and-their-overviews)) |
| **Event overview** | lists the events of a folder, upcoming or past |
| **Venue** | a place where events take place, with its address and where it lies (see [Venues](#venues)) |
| **Article overview** | lists the articles of a folder, the newest first |
| **Redirect** | shows nothing, sends visitors to another address |

A theme or an extension can bring further types (job offers or a team, say). A new page is filled with the presets of
its type, an article for instance with the date and time it is created.

### A new event

![The dialog New event in the program of the Kulturkreis: the title, the working group, the day and the time of day, empty for an event all day.](images/en/new-event.webp)

Where events lie in a folder or below it, **New event** stands beside **New page**. It puts the event where the events
of the site lie, without you looking for the folder:

1. Click **New event**, in the folder of the program for instance.
2. Enter the **Title**, the **Day** and, where it has one, the **Time of day**; empty, the event lasts all day.
3. Where the events lie in more than one folder (one per working group, one per day of a conference), choose the
   folder. The field is named after the kind of their pages where they share one, **Working group** for instance.
4. **Create** opens the new event in the editor. The line above the buttons shows its address and its file beforehand.

Where the events of the folder lie in folders of years, as in `music/2027`, the new event goes into the folder of the
year of its start, which comes into being with it.

### Folders

**New folder** in the content view makes a folder; its name consists of lower-case letters, digits, `-` and `_` and
becomes part of the address of every page in it. An empty folder exists in the editorial UI only and is not
published; where the content lies in a database or a bucket there are none, and a folder comes into being with its first
page. **Delete** on a folder first shows everything in it that goes, and cannot be done while a page outside the
folder still refers to something in it (the message names it).

### Searching

**Search** on the left finds pages in every site, or in the one you choose beside the field, as they are saved, also
before they are published. It searches the title, the text, the description and the tags, finds words in their forms
(“concerts” finds “concert”), the beginnings of words (“assem” finds “assembly”) and words with a typo, and marks
what it found. Words in quotes, `"annual general meeting"`, must stand just so, one after the other. A click on the
title opens the editor, **In page** the page itself. The chip **Not in the search of the site** marks a page that
visitors do not find with the search of the website: a redirect, a search page or a page hidden from search engines.
Protected pages you find all the same.

It finds documents too, by the text in them: PDFs, Word and PowerPoint files and those of LibreOffice (OpenDocument).
Their hits say so (**PDF**, **DOCX**); **Open the file** shows the file in the media, with its details.

### Putting files into a folder

**Upload files** in the content view, or drag files from your file manager onto the list: they go into the open
folder. More on files in [chapter 8](#8-media).

### Exporting and importing a site

**Export** in the menu **More** beside a site in **Sites** downloads the site as a ZIP archive: its pages, files with
their descriptions, settings, patterns and navigation, as they are now (not the drafts, the tasks or the history).
**Import …** in the same menu takes such an archive into a site, for instance a new one in another installation of
Camus: what is there already stays as it is, a site that was just made takes the home page of the export, and the report
names what it did. The same dialog takes the exports of WordPress and TYPO3 (below): it recognizes by the file which
kind it is.

### Coming from WordPress

A site made with WordPress comes into Camus with what it holds: an administrator chooses **Sites**, then **More** beside
the site and **Import …**, and gives the export of the old site or its address. **Check** says first what
the import would do. Afterwards you find:

* the **posts** as articles in the folder **posts**, with their date, author, categories and tags as **Tags**, their
  excerpt as the **Short description** and their featured image as the **Cover image**;
* the **pages** where they were, a page with pages below it as the page of its folder;
* the **files** in **media**, in the folders of their year and month, with their image descriptions and captions;
* the **menu** as the [navigation](#navigation), and a [redirect](#redirects) at every old address that changed.

A new site for which nobody entered a language takes that of the old one; where the pages come in another language than
the site has, the report says so. What a block of WordPress showed becomes running text or a [content
element](#5-content-elements). What could not be taken as it was, the report of the import names page by page, with a
link to the old page: an image of another site that became a link, a shortcode of a plugin, a form (build it again as a
page of the type **Form**). Look through those pages before you publish. Drafts that came along stay offline until you
remove their time **Offline from** (see [Taking a page offline at a time](#taking-a-page-offline-at-a-time)). An import
run again takes only what is still missing and leaves everything else as it is.

### Coming from TYPO3

A site made with TYPO3 comes along the same way: **Import …** takes the export of the module Import/Export of TYPO3
(best as a ZIP archive with the folder of its files and the configuration of the site). Afterwards you find:

* the **pages** at the addresses they had, a page with pages below it as the page of its folder, and its **content
  elements** as running text and [content elements](#5-content-elements): text with its images, galleries, lists,
  tables, downloads, accordions as questions and answers, cards side by side as columns;
* the **news** of the extension news as articles in the folder of the page that listed them;
* the **files** in **media**, in the folders they had in fileadmin, with their alternative texts and descriptions;
* the **translations** in the folders of their languages (see [chapter 9](#9-content-in-several-languages)), the page
  tree as the [navigation](#navigation), and a [redirect](#redirects) at every old address that changed.

A new site for which nobody entered a language takes those of the old one, and the translations with them. The report
names what was not taken as it was, and in which language the site still lacks translations: an administrator adds the
language to the site, and the import run again takes them. Hidden pages stay in TYPO3, unless
**Hidden pages and news as well** is ticked; then they come along offline.

### Who may see a page

Normally everybody may see the website. A part of it can be kept for those who sign in: an area for the members, the
papers of the board. **Folder ▾ → Who may see it** in the content view sets it for the folder you are in, and **More ▾**
of a folder's row for that folder (in the top folder **Site ▾**: for the whole site), and it applies to everything in
the folder. A page has a section **Who may see it** in its form, a file in its details (see [chapter 8](#8-media)):
there it can differ from its folder.

| Choice | Who may see it on the website |
|---|---|
| **As above** | as the folder above decides (the choice names it); in the top folder: everybody |
| **Everybody, also without signing in** | everybody: say one page in a protected folder that all may read |
| **Everybody signed in** | whoever signs in |
| **Only certain roles …** | whoever has one of the roles you name (such as `member, board`) |

A lock in the list marks what has a setting of its own, with whom it is for; a protected folder says so above its
content, and the dialog **Who may see it** lists every protected area of the site.

Good to know:

* It applies to the **website** only. In the editorial UI every editor sees every page.
* Only a **publisher** changes it. Editors see it, but cannot change it; nor may they move or copy a page or a file to
  where more people may see it.
* It goes live with the next publication, like every change. Before that, Camus lists under **Who may see what** every
  page and file whose visibility changes, what becomes visible to more people first (see [chapter 12](#12-publishing)).
* A translation is protected like its original as well.

### Accounts for visitors

Where the website has accounts for its visitors (the administrator of the server switches them on), a publisher finds
**Visitors** in the bar on the left: the accounts of the site chosen at the top. **Invite** asks for an e-mail address,
a name if you like, and roles: those the site asks for under **Who may see it** are offered, others can be typed in. The
visitor gets an e-mail with a link, chooses a password on the website, creates a passkey or goes on without either, and
is signed in there; from then on they see what is open to everybody signed in and the pages for their roles.

* **Invite again** sends a new link to somebody who has not taken up the invitation yet; the old one no longer works. A
  link holds for 7 days.
* **Edit** changes the name and the roles, **Lock** keeps somebody out without deleting the account, **Delete** removes
  it for good. The website notices within a few seconds, also where somebody is signed in right now.
* **Sign-in** shows how somebody signs in: password, links by e-mail, passkeys, services such as Google. When a visitor
  lost the device of a passkey, or connected the wrong account of a service, **Remove** or **Disconnect** takes it away;
  every session of the account ends, and the visitor signs in again another way. If it was the only way, the account
  counts as invited again: **Invite again** lets the visitor choose a new one.
* Visitors who forgot their password ask for a new one on the sign-in page of the website themselves, or sign in with a
  link by e-mail.
* An account belongs to its site: on another site of the server the same address needs an invitation of its own.
* Visitors never get the roles of the editorial UI (`editor`, `publisher`, `auditor`, `admin`).

**Visitors who register themselves.** An administrator can let visitors of a site register on the website (under
**Sites**, *How visitors get an account*): either they can sign in at once, or their account waits for approval. Above
the list it says which applies. A registration that waits comes first in the list, marked *waits*: **Approve** asks for
the roles and lets the visitor in, who gets an e-mail saying so; **Reject** deletes the registration without telling the
visitor. The addresses the administrator names for it get an e-mail for every new registration. Who registers chooses on
the page of the link in the e-mail how they sign in: with a password, a passkey or a link by e-mail each time.

**What visitors do themselves.** On the website, under *Your account*, visitors change their name, their e-mail address
(it changes once they open the link sent to the new one) and their password, add passkeys and remove them, subscribe to
overviews by e-mail or end those subscriptions, download what the website keeps about them, and delete their account.
With a passkey a visitor signs in by the fingerprint, the face or the PIN of their device instead of the password: with
the button *Sign in with a passkey* below the sign-in form, or with the passkey the browser offers in the address field.
With a link by e-mail a visitor signs in without the password: *Sign in with a link by e-mail instead* below the sign-in
form sends one, valid for 15 minutes and once. Who went on without a password signs in so every time. The list of the
visitors here says how many passkeys an account has, and whether it signs in with links by e-mail. Where the website
offers a service such as Microsoft, a visitor connects it on the account page (*Connect Microsoft*, after the password)
and from then on signs in through it; a service that does not confirm the e-mail address sends a link to it the first
time, to open in the same browser.

**E-mail subscriptions and the newsletter.** Visitors can subscribe to event and article overviews by e-mail, and an
article overview can be a newsletter that sends each new article whole: see
[chapter 15](#15-newsletter-and-e-mail-subscriptions).

### Comments of visitors

Where an administrator lets a site take comments (under **Sites**, *Comments*: the types of the pages, articles say, who
may write, and how comments are moderated), visitors answer below those pages on the website: signed in with their
account, or as guests with a name and an e-mail address, whose comment counts once they confirm it by a link in an
e-mail. A visitor may let the browser remember name and address, and needs no link the next time. Whoever moderates
the site (who publishes it, and who has the role *moderator*) finds **Comments** in the bar on the left; with the role
moderator alone, Camus opens with it and shows nothing else:

* **Waiting**, the oldest first: what visitors wrote and waits for you. **Approve** shows it on the website within a
  minute or two. **Refuse as spam** or **Refuse: against the rules** keeps it back; refused comments stay
  under **Refused** for 30 days, in case you change your mind, and their writers are not told.
* **Shown**: what the website shows. **Reply** answers below a comment as the editorial team: your reply shows at once,
  under your name and marked *Editorial team*. **Delete** removes a comment for good; one with replies stays
  as *Deleted*, the replies below it.
* **Reported**: what visitors reported, with why (spam or advertising, against the house rules, unlawful) and their
  words. Three reports take a comment off the website until you decide: **Approve** shows it again, the refusals keep
  it back. A comment that still shows has **Keep it**, which ends its reports. Every decision ends the reports of a
  comment.
* **Block the writer** refuses every new comment of that account or address at once. The block list below the comments
  shows who is blocked, and **Unblock** lets them write again.
* Nobody changes the words of a comment.
* The comments of a page go with it when the trash lets it go for good, and move along when you move it.

How comments are moderated, the site decides: every comment waits for you, or only the first one of a writer, or none. A
comment with more than three links always waits. You hear of the comments that wait by e-mail (*Comments of visitors
that wait for me* under **My account**), and the dashboard has a card *Comments that wait*. A page says more
under **Comments** in its metadata (articles have it): open after the days of the site too, closed (the comments show,
the form does not), or off. What visitors write is personal data: remove what does not belong there, and a comment whose
writer asks you to.

Below a comment, a visitor may ask to hear of replies by e-mail: they get one for every reply that shows below it, yours
too, with a link that ends these e-mails. Where an administrator lets the AI service check the comments of a site, each
new comment shows what the service found (fitting, against the house rules or spam) with a sentence why, and the view
says what the service does: it refuses what it takes for spam (*Decided by the AI service*; look under **Refused** now
and then, and approve what it got wrong), and where the site lets it decide, it also shows what fits and takes back
what breaks the rules. The service can be wrong, and a clever text can trick it: what it let through stays your
responsibility, and the reports of the visitors help you find it.

A plugin of the site may check the comments as well: what it found shows below the comment (*The plugin … takes it for
spam*, or *finds nothing wrong*), and what it takes for spam it refuses (*Decided by the plugin …*), as the AI service
does. Comments that came along with a site from WordPress show as *Decided by the import of the site* where the person
who imported it moderates the comments; where somebody else imported it, they wait for you, as new ones do.

## 4. Editing pages

### The editor

At its top the editor of a page has the way back to its folder, its title and the buttons. Below them, in one line,
are its path and its state: **Saved**, **Draft, not saved yet** or, when a change did not reach the draft, **Not in the
draft yet**; beside it whether the page is live as saved (see
[Publishing from the editor](#publishing-from-the-editor)); where the live servers count the visits, also how often the
page was viewed in the last 30 days, a link to its views, visitors and visits day by day (see
[Statistics](#statistics-how-the-site-is-visited)); then its languages and its tasks. The buttons:

![The editor of an article: at the top its title, path, state and language versions, an open comment and the buttons; below, the form on the left and the preview of the saved state on the right, with the words of the comment marked.](images/en/editor.webp)

* **Edit in the page**: the page in its real look (see [Editing directly in the page](#editing-directly-in-the-page)),
* **Preview**: shows and hides the preview beside the form (where it does not fit there, it is a tab, see below),
* **Accessibility**: what keeps people with disabilities from using the page, with its number (see
  [Accessibility](#accessibility-what-keeps-people-out)),
* **More ▾**: duplicate, copy, rename, history (see [chapter 7](#7-copying-moving-deleting-undoing)), a preview link
  (see [Showing it before it is published](#showing-it-before-it-is-published-preview-links)), and last **Delete** (see
  [Deleting](#deleting)),
* the arrows **Undo** and **Redo**, **Discard**, **Save** and **Publish …** (see
  [Publishing from the editor](#publishing-from-the-editor)). On a phone, and in a window too low for the top of the
  editor to stay in view, they stand in a bar at the foot of the window, so that you save without scrolling back up.

Below them you choose between **Form** and **YAML**, which stay at the top of the form while it scrolls. The preview on
the right shows the page with your draft; drag the handle between form and preview to share the width (a double click
resets it). Where the window is wide enough for both, the form scrolls on its own, with its scrollbar beside it, and the
preview stays beside it:

* **Scroll with the form**, above the preview, lets the preview follow the form: what is at the top of the
  form is at the top of the preview, the element you are working on beside its card. The browser remembers the choice.
* **A click in the preview** leads to its place in the form: the field of a text, a heading or an image, or the card of
  the element, which is marked for a moment; its input gets the cursor. A link you click there keeps the page in the
  preview; with Ctrl (on a Mac ⌘) held, it opens as a link does.

Where the window is too narrow for the preview beside the form, as on a tablet or a phone, the preview is a third tab
beside **Form** and **YAML**, in place of the button **Preview** at the top. **Preview** shows the page with your draft
in place of the form; a click on a place in it leads back to the form, to that place.

Beside the form the preview is often as narrow as a phone, and the site shows its narrow layout there. The four buttons
at the top right of the preview choose how wide it draws the page: **Fit** as wide as the preview, **Phone** 390 pixels,
**Tablet** 768 and **Desktop** 1280 (their names show when you point at them). Where the preview is narrower, the page
is made smaller to fit, so that you see its whole layout; a click in it and scrolling with the form work as before. The
browser remembers the choice.

![The preview at the width of a desktop: the article made smaller, with the sidebar of the home page beside it, and above it the four buttons Fit, Phone, Tablet and Desktop.](images/en/preview-desktop.webp)

### Draft, save, discard

* **Everything you change goes into your draft**, shortly after the last key stroke and at once when you leave a field.
  The preview follows every change. Nobody but you sees the draft.
* **Save** (Ctrl+S, on a Mac ⌘+S) makes the draft the page. Now the editorial team sees it; live it is only after
  publishing.
* **Discard** throws the draft away and goes back to the saved page.
* **Undo** (Ctrl+Z, on a Mac ⌘Z) takes your last change back, one step after the other; **Redo** (Ctrl+Y or
  Ctrl+Shift+Z, on a Mac ⇧⌘Z) does it again. A step is what you typed until a pause, an element added, moved or deleted,
  a setting. In an input field Ctrl+Z undoes your typing as usual; in running text and outside the fields it undoes a
  step. The steps last until you save or discard, also when you close the page and come back, or switch between the form
  and the page; Camus keeps the last 100.
* **Undo every change** so that the draft is the page again, and the draft is gone by itself.
* **Leave the editor** with a draft, and Camus asks: **Keep draft**, **Discard** or **Stay**. With “Always keep my
  drafts from now on, without asking” (or the setting under **My account**) it does not ask any more.
* **Drafts** lists all your drafts with their last change: edit, save or discard each from there.

The same draft holds in the form and when editing in the page: you can switch between the two.

### When somebody else works on the same page

Nothing is locked: everybody can work on a page at the same time, and everybody has a draft of their own. Below the
title the editor names who else has the page open (“Anna has this page open”), who is changing it right now, and who has
unsaved changes to it while away. When editing in the page, the bar names them.

When somebody saves the page while you have it open:

* **Without changes of your own** the editor shows the page as it is saved now and tells you who saved it.
* **With changes of your own** they stay. A note above the form says who saved; **What changed?** shows their changes,
  field by field (or line by line in the YAML), and **Merge …** puts your draft and theirs together and saves it.

When somebody saved the page since your draft began, **Save** asks as well, names who it was and shows what they
changed:

* **Merge …** puts your draft and the other person's changes together. What only they changed comes in, a text you both
  changed in different lines keeps both changes, and where you both changed the same, you choose which version stays
  (for a passage of a text also both, yours first). When editing in the page, **Merge** saves at once where nothing
  needs a choice; otherwise it opens the form, where you choose.
* **Save my draft anyway** replaces the whole page with your draft: the other person's changes are lost, and they are
  told so.

With the page open in two windows, when one of them changed the draft, the other asks whether to reload or **Keep my
version**.

When somebody saves the page over changes of yours they had not seen, or merges and keeps the other version of a field
you changed, you learn of it: in the editor of the page (a note above the form, a chip in the bar when editing in the
page) and in the card **Saved over your changes** on the dashboard. It says who it was, when, and which of your changes
are lost; **Compare with your version** shows your version beside the page now, where its history keeps it. **OK** ends
the note. You get an e-mail as well, unless you switch “Pages somebody saved over my changes” off under **My account**.

### The form

The form shows the fields of the page type, each with its label and a help text beneath; an asterisk `*` marks a
required field. The fields are fitting inputs: a date picker for a date, a menu for a choice and boxes to tick for a
choice of several, a checkbox for yes/no, inputs for a time of day, an e-mail address and a phone number, the code of a
color with a color picker beside it, a slider for a range with its number beside it (**Clear** takes the number away
again), a selection dialog for an image, a page or a folder, a field for tags (separated by commas, with suggestions).
What does not fit the field, an address without an @, a color that is none or a number above the largest allowed, is
named below it while you type. An empty date or time says **not set**, and the **×** beside one that is set empties it
again; so it is in the page and in the dialogs too.

* **Metadata**: what describes the page rather than being its content: the **Date** (it sorts lists), the
  **Description for search engines**, **Hide from search engines**, and for articles **Author** and **Tags**.
* **More fields**: what the file holds that the type does not describe; **+ Field** adds one.
* **Type**: at the top of the form the type of a page can be changed. Fields the new type does not know stay under
  **More fields**.

A type with many fields can lay its form out for you:

* **Tabs** above the fields group them, the offer and how to apply, say. A tab shows how many problems its fields have,
  so that nothing in a tab you do not look at goes unnoticed; a problem you choose in the checks of the page opens its
  tab. The arrow keys go from tab to tab, and the form keeps the tab you chose while the browser tab is open. The form
  of an entry of a list, and the metadata, can have tabs of their own.
* Some fields stand **side by side**, a place beside the kind of work, say; on a narrow screen they stand one below the
  other.
* Some fields show **only when another has a certain value**: the hours a week only for part-time work, the deadline
  only while applications are open. A field that does not show is not checked, and what you typed into it stays: it is
  there again once the other value is.
* A text can have a **length** (at most 160 characters, say), which a counter beneath it shows while you type, and a
  **form** it must have, such as two letters, a hyphen and four digits for a reference. The problem is shown beneath the
  field, and publishing checks it.

### Lists of entries

Some types have a list of entries, each with fields of its own: the members of a board, each with a name, a role and a
photo, say, or the stops of a tour. In the form every entry is a card that names it by its first texts; a click opens
its fields. **Add an entry** puts a new one at the end, the arrows move an entry up and down, its handle drags it (or,
clicked, moves it with the arrow keys), and the bin deletes it after a question. Where the entries have short fields,
**Table view** shows the list as a table, a row for each entry; the other fields open beneath the row. The form keeps
the view you chose.

![A list of entries in the form: the members of a board as cards, the first one open with its fields Name and Office, beside the preview, which shows the members as a table.](images/en/entries.webp)

In the page every entry has a bar of its own when you hover over it, as the content elements have: move it, change all
its fields in a small form, or delete it; **Add an entry** at the end of the list adds one. Its texts you type where
they stand.

Some types keep fields that belong together in a group, such as the street, the town and the opening hours of an office.
In the form they stand together below the label of the group, set off by a line; in the page you change each of them
where it stands, and the small form of an entry has the fields of a group in it. A group whose fields are all empty is
left out of the page; once one of them has a value, its required fields are asked for.

An entry or a group can also have content elements of its own, a text and a button of a committee, say. In the page they
stand in the entry with their bars, as those of the page do: **Add element** below them adds one of the elements the
field allows, and you move them, also into another entry or onto the page, change and delete them as on the page itself.
The small form of an entry leaves them out; in the form you find them among the fields of the entry.

### Formatting running text

A field of running text (the **Text** of an article, say) is edited as it looks, in the form just as in the page.
**Enter** begins a new paragraph, and typed at the start of a paragraph

* `## ` makes it a heading, `### ` a subheading,
* `> ` a quote,
* `- ` an item of a list, `1. ` an item of a numbered list (it begins with the number you write).

The bar above the paragraph does the same with buttons, and moves or deletes it. **Tab** moves an item of a list into
the item before it, **Shift+Tab** back out. **Shift+Enter** breaks the line inside the paragraph (a postal address, the
lines of a poem).

Within the text, the buttons of the bar (or the keys) mark a selection:

| Mark | written | key |
|---|---|---|
| bold | `**bold**` | Ctrl+B |
| italic | `_italic_` | Ctrl+I |
| struck through | `~~struck through~~` | Ctrl+Shift+X |
| highlighted | `==highlighted==` | Ctrl+Shift+H |
| code | `` `code` `` | Ctrl+E |
| superscript | `m^2^` | Ctrl+. |
| subscript | `H~2~O` | Ctrl+, |

A mark always covers whole words: a selection that starts inside a word takes the whole word. That is why `snake_case`
or `5 * 3` stay as they are. Superscript and subscript mark just what you selected, a part of a word too: m², CO₂, 1ˢᵗ.
On a Mac, ⌘ instead of Ctrl.

**Language of the passage** in the bar marks a word or a passage in another language than the page: choose it from the
menu, and screen readers read it in that language (“We say bonjour”, a quote in French). The text keeps it as
`[bonjour]{lang=fr}`; **The language of the page** in the menu takes it away again.

The file keeps the text as plain text, as the **YAML** tab shows it: a blank line between paragraphs, `## ` in front of
a heading, a list in an item indented to where the text of the item begins, and the marks as in the column "written".

Text you copy from Word, LibreOffice, Google Docs or a web page keeps its headings, lists, tables, quotes, line breaks,
marks and links when you paste it; colors, fonts and underline do not come along, nor images.

### Tables

A table is written one row per line, the cells separated by `|`. A line of dashes below the first row makes it the head;
a colon in it aligns the column: `:-:` centered, `--:` right. Equals signs instead of dashes in its first cell make the
first column the head of each row, where it names what the row is about; a line beginning with `: ` above the table is
its caption, which says what the table holds. Screen readers name the heads with every cell and read the caption first.

```
: Opening hours
| Day | Time |
|===|--:|
| Monday | 6 pm |
```

You fill in a table cell by cell: **Tab** goes to the next cell (after the last one a new row begins), **Enter** to the
cell below; Enter in an empty last row leaves the table. When the caret is in a table, the bar has buttons to add a row
or a column, to delete them, for the **Header row**, the **Header column** and the **Caption of the table**, and to
**align** the column. **Add block** → **Table** starts a new one, the button **Table** in the bar makes a paragraph or a
list a table. A table you copy from Word, Google Docs or a web page stays a table.

### Links and anchors

**Link** (Ctrl+K) makes the selection a link. The dialog suggests the pages of the site and also understands a web
address, an e-mail address or a phone number; **Choose a page** finds a page by folder or with a search. A link can
lead

* to a page of the site: `[Program](ref:/program)`, also to a place in it: `ref:/program#july`,
* to a file of the site (`ref:/media/flyer.pdf`) or of the [library](#the-library) (`lib:/media/statutes.pdf`),
* to a web address, `mailto:` or `tel:`,
* to a place on the same page: `#name`.

`{target=_blank}` right after a link opens it in a new tab. An **anchor** is `{#name}` at the end of a paragraph or a
heading, or the button **#**.

To change the text of a link, select it and type over it: the new text stays in the link until you move the caret, for
example with the arrow key **→**. What you type right behind a link is not part of it.

**References with `ref:` are safe:** move the target page, and the link follows it; it cannot be deleted while the link
is there, and a link to a missing page or anchor holds up publishing. So always write links to your own pages with
`ref:` (the dialog does), never as a full address.

### Styles

Colors and sizes come from the theme of the site, as **styles**: that way the site keeps its design. **Paragraph style**
gives the paragraph, heading or quote with the caret a style, **Text style** the selected text (without a selection the
word at the caret). Both are menus in the bar above a paragraph; the style checked in the menu is the current one, and
**No style** or choosing it again takes it away. Every theme has these:

| Paragraph style | written | | Text style | written |
|---|---|---|---|---|
| Lead (larger) | `{.lead}` | | Accent color | `[text]{.accent}` |
| Notice (a box) | `{.note}` | | Large | `[text]{.large}` |
| Warning (a box) | `{.warning}` | | Small | `[text]{.small}` |
| Small print | `{.small}` | | | |
| Centered | `{.center}` | | | |

The theme may add its own and show these its own way. A paragraph style is written at the end of the paragraph, beside
an anchor too: `{#july .lead}`; a text style around the text, a link can have one as well:
`[tickets](ref:/tickets){.accent}`. Enter at the end of a paragraph with a style begins a new one without it. A list
has no style.

### Special characters

Some characters have no key of their own, yet decide where a line may break. They work alike in the form and in the
page, and they stay what they are when saved:

| Character | what for | Mac | Windows | Linux |
|---|---|---|---|---|
| no-break space | keeps two words on one line: 10 km, p. 5, Mr Smith | ⌥ Option+Space | Alt+0160 | Ctrl+Shift+U, `a0`, Space |
| zero-width space | lets a long word or an address break there, without a hyphen | Character Viewer: `200B` | Character Map: U+200B | Ctrl+Shift+U, `200b`, Space |
| soft hyphen | lets a long word break there, with a hyphen | Character Viewer: `00AD` | Alt+0173 | Ctrl+Shift+U, `ad`, Space |
| en dash – | ranges and asides: 10–12 o’clock | ⌥ Option+Hyphen | Alt+0150 | Ctrl+Shift+U, `2013`, Space |
| em dash — | a pause in a sentence | ⌥ Option+Shift+Hyphen | Alt+0151 | Ctrl+Shift+U, `2014`, Space |

On Windows, type the digits of Alt+… on the number pad while you hold Alt. The **Character Viewer** on a Mac opens
with Ctrl+⌘+Space (or 🌐+E): search for the code and double-click the character. The **Character Map** on Windows is
`charmap` in the Start menu: under **Advanced view**, **Go to Unicode** finds the code; **Select**, **Copy**, and paste
it.

In the text these characters are hard to see: a no-break space looks like a space, a zero-width space and a soft hyphen
cannot be seen at all (the soft hyphen shows only where it breaks the word). To get rid of one, select across the place
and type the text again. A no-break space next to an ordinary one, or at the start or the end of a paragraph, counts as
an ordinary space: browsers put such ones there by themselves while you type.

### The YAML

**YAML** shows the file of the page as it is: for whoever likes working in the text, or for fields the form does not
know. You switch between form and YAML without losing anything. Comments (`# …`) in the file stay when the form saves;
when you changed comments in the YAML and switch to the form, Camus warns that those changes will be lost. YAML that is
no valid page does not go into the draft, and the editor says why.

### Editing directly in the page

**Edit in the page** (in the editor) and **In page** (in the content view) open the page in its real look, at its real
address. A click into the heading, the short description or the text is enough, and you type. Links in the page lead to
other pages as usual, which you can edit just the same.

![Editing in the page: the page in its real look, with a button to add a block above its stage, and at the bottom the bar of the editor: whether the page is live, the sizes of screens, undo and redo, save, publish, the menu More and the eye.](images/en/in-page.webp)

* **The bar at the bottom** shows the state of your draft, and beside it whether the page is live: **Live as saved**,
  **Changes not live yet**, **Never published**, **waits for approval**, **goes live on …** or **being published**. It
  has **Undo** and **Redo** (Ctrl+Z and Ctrl+Y, here in the fields too), **Save** (Ctrl+S) and **Publish …** (see
  [Publishing from the editor](#publishing-from-the-editor)). The switch **Draft | Saved** shows the saved page for
  comparison.
* **The eye** at the end of the bar, **View without editing**, hides everything, and a small **Edit** button at the
  bottom right brings it back.
* **More ▾** (on a phone the three dots) has what is needed less often: **Open in the form**, **Page settings …** (see
  below), **Preview link …** (see [Showing it before it is
  published](#showing-it-before-it-is-published-preview-links)), **History**, **Comments** (see [Comments on a field or
  a passage](#comments-on-a-field-or-a-passage)), **Accessibility** and **Discard draft**. A number on it says that the
  check of [accessibility](#accessibility-what-keeps-people-out) found something, red where there is an error. Where the
  bar has no room for the switch **Draft | Saved**, **Look at the saved page** is in the menu too.
* **Tablet and phone:** the switch **Desktop | Tablet | Mobile phone** in the bar (without editing, beside the **Edit**
  button) shows the page as wide as a tablet or a phone, in a frame over the page. You edit it there as in the whole
  window; the bar stands below the frame. **Desktop** or Esc brings the whole window back, with your changes. On a
  phone the switch is not there.
* **Text** is edited in the block editor: Enter splits a paragraph, Backspace at its start joins it with the one before,
  `## `, `### `, `> `, `- ` or `1. ` at the start turn it into something else, Shift+Enter breaks the line. In a list,
  Tab moves an item into the list of the item before it and Shift+Tab back out; Enter in an empty item ends the list.
  The bar above a paragraph turns it into something else, moves it, deletes it and has the buttons for marks, link,
  anchor and the [styles](#styles), in a [table](#tables) those for its rows and columns. The speech bubble in it
  comments on the words you chose, and where the site uses the AI service for writing, the sparkle beside it writes and
  revises the paragraph (see [chapter 10](#10-ai-assistance)). The title and other short texts have a small bar with
  both too; Alt+F10 goes from the text into the bar, Esc back. **Add block** at the end of the text appends one: its
  menu has the kinds.
* **An image** and its **Image description** are changed together: a click on the image opens a small form with both.
  **Choose another image** leads to the image selection with search and tags; there **Upload** adds a new one (see
  [Uploading](#uploading)). After a change the form asks whether the description still fits, and **Apply** puts both
  into the draft. An image file dragged from your computer onto the image is uploaded and stands in the same form. An
  image without a description of its own, on a card or a stage, say, is chosen at once. In a translation (see [chapter
  9](#9-content-in-several-languages)) a click changes the description in its language; the image itself you change in
  the original.
* **What to describe an image with** stands below its description in the same form: the description from the details of
  the file, with **Take over from the media**, and, where the site uses the AI service for it (see [chapter
  10](#10-ai-assistance)), **Suggest a description**. A page in another language also shows the description of its
  original, or else the one of the media, with **Translate with the AI service**. Each puts its text into the field,
  where you check and change it; Ctrl+Z brings back what was there.
* **A date, a time, a choice, a link, an e-mail address, a phone number, a color or a range** open a small form with a
  click (a choice of several with boxes to tick, a range with a slider); **Apply** puts the value into the draft, and
  the page shows it as the website shows it.
* **The author and the tags** of an article open the same small form with a click, where the theme shows them; an
  article without them has a place for each while you edit. Tags are separated by commas, with the tags of the site as
  suggestions while you type.
* **Page settings …** in the menu **More** holds what the page does not show: the description for search engines, with
  the number of its characters, **Hide from search engines**, **Offline from** and, where the theme does not show them,
  the date, the author and the tags. **Apply** puts it all into the draft in one step. A translation has a description
  of its own; what is the same in every language is named, with **Edit the original**. A type without metadata, an
  event, say, has no page settings.
* **Content elements** have a bar of their own when you hover over them (see [chapter 5](#5-content-elements)), and so
  has every entry of a [list of entries](#lists-of-entries).

What else is not on the page (who may see it, say, or fields the theme does not show), you edit in the form.

### Accessibility: what keeps people out

Camus checks every page for what keeps people with disabilities from using it: people who cannot see the screen and
have it read to them, who use only the keyboard, or who cannot hear. The check reads the page as visitors get it, with
your draft. **Accessibility** in the editor shows how much it finds in the content (red where there is an error); a
click lists it, each finding with what to do and the success criterion of WCAG 2.1 it is about. When you edit in the
page, the number is on **More ▾** in the bar, and **Accessibility** in that menu has the list. A click on a finding
leads to its field or content element.

| Finding | What to do |
|---|---|
| **Image without a description** | describe it in the page or in the details of the file, or mark it there as **Only decoration** |
| **The description of an image is the name of its file** | say what the image shows |
| **Link text that says nothing** | “here”, “read more” or a bare address do not say where a link leads: write what is behind it |
| **The same link text for different targets** | make each text say where it leads |
| **Link without text** | give it a text, or the image in it a description |
| **A heading skips a level** | take the next level: after a **Heading** comes a **Subheading** |
| **Empty heading** | write its text, or make it a paragraph |
| **Table without a header** | make the first row the header, and the first column too where it names the rows (see [Tables](#tables)) |
| **Video without captions** | upload its captions as a WebVTT file beside the video, named after it with their language: `talk.en.vtt` for `talk.mp4` |
| **Embedded content without a title** | give the video or the map a description |
| **Field without a label**, **Button without text** | in a form, give the field its label |

* **Errors** fail the criterion; **warnings** likely do, and you judge them.
* What the **theme** or an extension writes is listed too, marked as such: around the content, or as a fixed text of a
  content element (“Read more” below a teaser). You cannot change it there; an administrator takes it to the theme. It
  is not counted.
* The [hints](#hints) name every page with findings in its content, and the dialog of a publish names them among the
  pages it publishes. **Accessibility report** in the hints of a site downloads what the check finds in all its pages,
  as a CSV file: for an audit, or the statement on accessibility (see [The statement on
  accessibility](#the-statement-on-accessibility)).
* Where a site **requires accessibility** (an administrator sets it under **Sites**), a change of a page with an
  **error** in its content is not published until it is fixed. Warnings and what the theme writes never hold it up, nor
  do pages nobody changes.
* The check finds what the markup of the page shows. Whether a description says what the image shows, or whether a text
  is easy to read, it cannot judge; the contrast of the colors of the theme shows in its settings (see [chapter
  13](#13-the-settings-of-a-site)).

## 5. Content elements

A page of the type **Page**, and an **Article** below its text, can be put together from building blocks, the **content
elements**:

![The dialog that adds a content element: a search field and the elements by category (text, media and files, highlights), each with a short description of what it shows.](images/en/add-element.webp)

| Element | Settings |
|---|---|
| **Text** | running text with paragraphs, headings, quotes, lists and tables |
| **Image** | the image, its **Image description** and **Caption** (empty: those from the media), a **Format** (cut to an aspect ratio, around its focal point) and another **Format on narrow screens** |
| **Image and text** | an **Image** with its **Image description**, a **Text**, the side of the image (**Image on the** left or right), the **Width of the image** (a third or half) and a **Format**. On narrow screens the image stands above the text |
| **Gallery** | a **Heading**, the **Images** (2 to 100) and the **Format** of their tiles; a click shows them large, one after the other |
| **Video** | a **Video file** of the site (best an MP4, which every browser plays; a MOV of a phone plays in Safari, in other browsers only when it holds H.264), a **Still image**, a **Caption** and a **Description** for screen readers. Its captions are WebVTT files beside the video, named after it with their language (`talk.en.vtt`, `talk.de.vtt` for `talk.mp4`): the player offers them, the one in the language of the page switched on; moved or copied, the video takes them along |
| **Audio** | an **Audio file** of the site (best an MP3 or an M4A), a **Title** above the player, a **Caption** and a **Transcript**: what is said or sung, as text, for those who cannot hear it; visitors open it below the player |
| **Video from YouTube or Vimeo** | the **Address of the video** as your browser shows it there, a **Description**, a **Still image** of the site, a **Caption** and a **Format** (empty: 16:9). Visitors first see a button with the still image: only when they click it is the video loaded from the service, which learns of the visit then and not before |
| **Map** | a **Description** ("The town hall"), the **Latitude** and **Longitude** of the place (on openstreetmap.org the two numbers at the end of the address while you look at it there: `#map=17/52.5163/13.3777`), a **Zoom** (5 a country, 12 a town, 16 its streets, 19 a building), an **Address** beside the map and a **Format**. As with a video, visitors first see a button: only when they click it is the map loaded from OpenStreetMap, which learns of the visit then and not before |
| **Stage** | a large **Image** across the page with a **Heading**, a short **Text** and a button on it (**Label of the button** and **Link of the button**), and its **Height**: the opening of a page. The text stands on a dark shade, so that it stays readable on a bright image |
| **Cards** | a **Heading** and the **Cards**, each with a heading, a short text, an image and a link: the whole card leads there; and the **Format of the images** (empty: 3:2). In the page every card has a toolbar, and **Add an entry** at the end adds one |
| **Quote** | the words (**Quote**), **Who said it**, their **Role or source** and a **Portrait** beside the name |
| **Note** | a box set off from the text: its **Kind** (Note, Tip, Important or Warning, each with a color of its own), a **Heading** (empty: the kind) and the **Text** |
| **Tabs** | a **Heading** and the **Parts**: write every part as a heading, its name, with its text below it, as for questions and answers. The **Look**: tabs side by side, or the parts one below the other, each opened with a click |
| **Questions and answers** | a **Heading** and the **Questions and answers**: write every question as a heading and its answer below it. Visitors open an answer with a click; search engines get the questions as such |
| **Person** | **Name**, **Role**, **Photo**, **E-mail**, **Phone**, a **Text** and a **Link** to a page about the person: visitors write and call with a click |
| **Figures** | a **Heading** and the **Figures**, each with what it counts, such as "120 · Members": large, side by side |
| **Button** | a **Label** ("Buy tickets"), the **Link** (a page or a file of the site, a web address or mailto:…), the **Look** (filled with the accent color or outlined) and whether it is **Centered** |
| **Downloads** | a **Heading** and the **Files**: each is listed with its title from the media, its kind and its size, such as "Sign-up form (PDF, 24 KB)" |
| **Divider** | a line, three dots or just some space between parts of the page |
| **List of articles** | **Heading**, **Folder**, **Number** (1 to 50) and **Layout** (Cards or List): the newest articles of the folder |
| **List of events** | like the list of articles, plus **Show** (Upcoming events or Archive) and a **Text when nothing is coming up** |
| **List of pages** | **Heading**, **Folder** (empty: the folder of this page), **Type** (only pages of this type, such as job offers), **Order** (newest first, by title, or by a field, the smallest or the largest first; the field then under **Field to sort by**), **Number**, **Layout**, **Listed until the date in** (a field with a date, such as the deadline of a job offer: a page is listed up to that day, then no longer, without anyone taking it off) and a **Text when there is nothing to list**. While you type, the type and the fields offer the names the site knows |
| **E-mail subscription** | **Heading**, the **Overview** to subscribe to (it must offer the e-mail subscription) and a **Text** above the field for the address |
| **Form** | **Heading**, the **Form page** whose form it shows, and a **Text** above it: visitors send the form where they are (see [Forms](#forms)) |
| **Columns** | an **Arrangement** (two, three or four columns, equally wide or 2:1 and the like) and elements of their own in each column |

On narrow screens columns are stacked. Columns can be nested once.

**Display.** Besides its own settings, every element has those of its display, in the form on a tab **Display** and in
the page below its settings: an **Anchor**, a name such as `directions` that a link ending in `#directions` leads to; a
**Background** that sets it apart (a gray area, an area in the accent color or a frame); and **Shown from** and **Shown
until**: before and after them the element is not on the live site, without anyone taking it off, such as a button for
tickets from the start of the sale or a note on a closure until it ends. In the page an element with times shows them
above it, faded while it is not shown. Like every change, the times count once they are published.

**Patterns.** What many pages show, such as the opening hours or the box about the next concert, you keep once as a
**pattern**. **Save as pattern** on an element (in the form a button on its card, in the page one in its bar) asks for
a name and whether the pattern is **Synced**. From then on the dialog that adds an element offers it on every page of
the site, under **Patterns** after the elements:

* A **synced** pattern shows on every page as the pattern is. You change it in the pattern, which **Edit the pattern**
  opens, and once it is published every page that shows it has the change. In the page a line above it names the
  pattern; its texts are not changed there.
* A pattern that is **not synced** is a template: a page that inserts it gets a copy of its elements, which you change
  on that page alone.

**Detach from the pattern** turns a synced pattern on a page into such a copy. The patterns lie in the folder
**_patterns** of the site, which visitors never see; a page in another language shows the translation of the pattern,
where it has one.

**In the form** the elements are under **Content elements**: **+ Element** adds one at the end, the discreet **+** in
front of an element inserts one there. Every element is a card with its settings, a handle and arrows for moving it and
a button for deleting it. Drag a card by its handle to another place, another column too; a click on the handle gives it
to the arrow keys until Escape lets it go. Another arrangement of the columns never loses content: the elements of a
column that goes move into the last one.

**In the page** every element shows a small bar when you hover over it: a handle for dragging, insert another element,
**Settings**, up and down, delete. Every list ends with **Element** (or, while it is empty, **Add element**); a new
element opens its settings at once.

**Adding an element.** In the form and in the page the same dialog opens: the elements the place takes, as tiles with
their names and a line about each, under their categories (**Text**, **Media and files**, **Highlights**, **Lists**,
**Forms**, **Structure**, and those an extension brings), the elements without a category under **More elements**, and
the patterns of the site under **Patterns** at the end. The search at the top keeps the tiles that hold every word you
type, in their names, their lines or their categories, regardless of capitals and accents: `list team` finds **Team**. A
click on a tile adds its element; Enter in the search adds the first tile shown. The arrow keys go from tile to tile, up
and down to the row above or below; Escape closes the dialog without adding anything.

An element that lacks required settings can be kept in a draft and saved; only publishing asks for everything to be
right.

An element marked **Retired** in the form is one its extension no longer offers: the dialog leaves it out, but where
a page has one it stays, shown and edited as before. A type that is retired is not offered under **New page** either.
When an extension changes its elements, an administrator who updates it brings the pages into their new shape (see
[Hints](#hints) for a page that is still in an older one).

## 6. Special pages

### Navigation

**Navigation** in the content view opens the menu of the site as a list: a row per entry, with label and link, the
entries of a submenu indented beneath it.

* **+ Page …** chooses a page of the site and takes its title as the label; **+ Link** is for an address outside the
  site.
* **↑ ↓** move an entry, **→** puts it into the submenu of the entry above, **←** takes it out; the same with the arrow
  keys on the handle **⋮⋮** or by dragging the handle.
* Every row says what it lacks: a label, a link or a page at the address.

The preview shows the home page with your draft of the menu. The menu has one level of submenus. In the theme Stage
every entry keeps to one line; where they do not all fit beside the name of the site, the menu folds into its button, as
on a phone.

### The not-found page

The row **Not-found page** in the top folder shows what visitors see when they open an address that does not exist.
Without one of its own Camus shows a built-in one; **Adjust** makes it a page of your own, which you edit and publish
like any other.

On a site with a search page the search field of the not-found page already holds the words of the address the visitor
opened, such as *jazz night* for `/program/jazz-night`: one click on **Search** finds the page if it moved or the
address has a typo. The theme Stage shows the search below the text of the page.

### The search page

A page of the type **Search page** gives the website a search: visitors type a word and get the pages that hold it,
the best first, the words found marked. Once a site has one (create it like any page, as `/search` say), every page of
the site shows a search field at the top, which suggests pages while a visitor types. Its fields: an **Introduction**,
**Results per page** and the **Text when nothing is found**. On a site in several languages translate it, and each
language has its own search.

The search finds what is published, so a change shows up in it after the next publish. It leaves out redirects and
pages hidden from search engines, and shows protected pages only to visitors who may see them.

It finds the documents of the site as well, by the text in them: PDFs, Word and PowerPoint files and those of
LibreOffice, wherever they lie in the site (not those of the library). A hit names the document by the **Title** of its
details (see [The details of a file](#the-details-of-a-file)), else by the name of the file, and says its format
(**PDF**). A document with **Usable until** is no longer found from the day after; one in a protected folder only by
those who may open it. A scanned PDF has no text to read: it is found by its title alone.

Words in quotes, `"annual general meeting"`, must stand just so, one after the other; a visitor types them like that
too.

Above its views **Search** says how the search of the website stands. If it has none yet, or an older version of
Camus read it, a **publisher** clicks **Rebuild the search**: Camus reads every page again, and the search goes live
with what is live, as a release of its own (“Search rebuilt” in the history). Nothing else changes, and nothing waits
for an approval. After an update of Camus the next publish does it by itself.

**What visitors search for:** under **Search** → **What visitors search for** you see the words searched for most on
the website, and those that found nothing, for the last 7, 30 or 90 days: a hint which page is missing, or which word
your texts do not use. Camus counts only the words, nothing about the visitors; an e-mail address or a phone number is
counted without its words, and so is a search once a day has 10,000 different ones. A click on a word shows what your
pages say about it now. If the view says the statistics are off, the administrator has not set them up.

**Synonyms:** visitors do not always use the words your pages use: they look for a “car” where the page says
“automobile”. Under **Search** → **Synonyms** you tell the search of a site which words to take for one another, one
rule per line:

| Line | What it does |
|---|---|
| `car, automobile, auto` | each word finds the others |
| `fruit => apple, pear` | “fruit” finds apples and pears as well, but “apple” no fruit |
| `TV, television` | an abbreviation and its word find each other |
| `NYC, New York` | words taken together count where they stand one after the other |
| `# Vehicles` | a note for you; the search ignores it |

The search finds the synonyms in their forms (“automobiles” too), and puts a page with the word itself a little before
one with a synonym. A site in several languages has a list per language. **Synonyms …** beside a word under **Found
nothing** begins a rule with it. Who publishes the site changes the list; a line that is no rule is named with its
number when you save. The list is part of the settings of the site: the search page in the preview uses it at once, the
website once it is published.

### Redirects

A page of the type **Redirect** sends visitors on, to a page of the site (`ref:/…`) or a web address. The **Status
code** tells search engines whether the page moved for good (301) or for now (302). With **410** it sends nobody
anywhere: visitors learn that what was at the address is gone for good, and search engines forget it sooner than an
address that does not exist. **Every address below it too** has it stand for a whole folder: `/old/a/b`, which has no
page of its own, is sent on to `/new/a/b`, or is gone as well. When you move a page or a folder, Camus can leave such a
redirect at the old place by itself, and the statistics make one for an address visitors asked for in vain (see
[Statistics](#statistics-how-the-site-is-visited)).

### Events and their overviews

An **Event** has a **Start**, an **End** (optional, not before the start), a **Venue** and an **Address**, plus a short
description, an image and a description. **New event** in the content view makes one in the right folder (see [A new
event](#a-new-event)). Its form has two tabs: **When and where** holds the times, the rule of a recurring event and the
place, **Text and images** the short description, the images and the description. An extension puts its fields there or
into a tab of its own: on a site with the extension Culture the **Category** comes first among the texts, **Doors open**
right after the start, and **Admission and tickets** is a third tab; a conference has a tab **Session** with its format,
track and speakers.

* **Times** are in the time zone of the site. A date without a time means: all day.
* **More images** follow the image on the page of the event: depending on the theme as a slideshow (Stage shows one at a
  time and changes to the next every few seconds, until a visitor stops it or steps through them) or as a gallery below
  the description. Their descriptions, captions and credits come from the media, as with every image there. Lists and
  shared links show the image alone.
* **Past** is an event with its end, without one with the end of its day. While it runs, it is still among the upcoming
  ones.
* An **Event overview** lists the events of its **Folder with the events** (subfolders included): the **Upcoming
  events**, the next first, or the **Archive**, the last first, page by page. The website moves them along by itself
  when an event is over; you need not publish for that.
* Every event and every overview is also a calendar file: its address with `.ics` at the end. The overviews offer
  **Subscribe in your calendar** as well: the calendar of the visitor then fetches the events again by itself, so new
  ones come in (this needs the public address of the site in its definition).
* **Filter for visitors** puts a form above the list with which visitors narrow it by venue and days: they choose a
  venue (where its events take place at more than one) and a first and a last day, and **Show all** takes the filter
  away again. Switch it on for a long list; without it the overview has no filter.
* **Offer an e-mail subscription** lets visitors subscribe to the overview: they get an e-mail when new events appear in
  it (see [chapter 15](#15-newsletter-and-e-mail-subscriptions); it needs accounts for visitors on the server).
* **Without images**, on a site with the extension Culture, shows the overview as lines of text. Where the theme shows
  the image of each event in its lists (Stage: beside the date among the upcoming events, a small one in the archive),
  this box leaves the images out; while it is empty, the list shows them. The **List of events** as a content element
  (as a list) and the page of a working group have the same box.
* **Without the next event**, on a site with the extension Culture, is a box of the **List of events** as a content
  element, for a list below a **Highlight** of the same folder, such as on the start page of an association: the
  highlight shows the next event already, so the list begins with the one after it. Where nothing else is coming up,
  the list says that more dates will follow, with the e-mail subscription where the folder offers it.

An event without a valid start is in no list and cannot be published.

#### Venues

A place where events take place again and again, a hall or a club house, gets a page of its own of the type **Venue**:
its name as the title, **Street and number**, **Postal code**, **City**, **State or region** and **Country** (best as
its code of two letters, `DE`), where it lies (**Latitude** and **Longitude**, in degrees), its **Website** and a
description of how to get there. Its page shows the address with a link to the map and the events coming up there.

An event names it as its **Venue page**. Choosing one fills in the **Venue** of the event with its name while that is
still empty; change it to what the event calls the place (“Town hall, small hall”). The **Address** can stay empty
then: the event takes the one of the venue page. Calendar files, search engines and the channels (see
[Plugins](#plugins)) get the whole address and where the place lies from it. A place used only once needs no page:
fill in **Venue** and **Address** alone.

The form of a venue lists its **Events**, those that name it as their venue page, each with a link to its own form.
**Add a page** chooses an event that takes place there from now on, and the bin beside an event takes it out. Such a
change is made in the event, not in the venue: the event is saved at once, the venue has nothing to save, and an event
that named another venue page names this one instead. The other fields of the event stay as they are, and Camus never
removes the last venue page of an event that requires one. A translation of the venue shows the events of its original:
they are changed there. A conference does the same with its speakers: the form of a speaker lists the **Sessions** that
name the person, to add and take out in the same way; the person comes last among the speakers of a session.

A venue that is to have no page on the website lies in a folder whose name starts with `_`, say `/_venues`. Such a page
is a record, data for the pages that name it: the website never delivers it (its address answers “not found”), no list,
search or sitemap shows it, and an event shows its name and address without a link to it. **Venue page** offers it
beside the other venues; choosing a page for a link in a text does not. The same holds for any page in such a folder
that a list of references names, a person or a sponsor say.

#### Events that recur

A course every Tuesday, a market on the first Saturday of the month: one event with a rule, not a page for every date.
**Repeats** below the end sets it:

* **Daily**, **Weekly**, **Monthly** or **Yearly**, and the **Interval**: 2 weeks is every second week.
* Weekly: the **weekdays**. The weekday of the start is always one of them.
* Monthly: **on day 14**, **on the second Tuesday** or, when the start lies in the last week of its month, **on the last
  Tuesday**. The choices follow the start.
* **Ends**: **never**, **on** a last day, or **after** a number of dates.
* **Except on**: days it does not take place, a holiday say. **Add a day** adds one more.
* **Changed dates**: single dates that are cancelled or move. **Change a date** adds one: pick the date of the series,
  then **is cancelled** or **moves to** and the new date; it begins at the time of the start, change that if it moves to
  another time.

The **Start** is the first date; every other one has the same time of day, also when the clocks change. The overviews
list every date on its own, for a year ahead; the page of the event shows the date that comes next, says the rule
(“Every Tuesday, until 30 June 2027”) and lists the dates after it. While you edit the page, it shows the first date. In
a calendar it is one entry with its rule. A date that does not exist in a month (the 31st, the fifth Tuesday) is left
out, not moved. A day in **Except on** vanishes from the lists; a changed date stays in them, marked “Cancelled” or
“Moved from …”, and a calendar takes the change over too.

**Notes on dates** appears below the rule once the event repeats. It gives single dates a short note: why one moved,
that one has sign language. A changed date has a line for it already; **Add a note to a date** adds another date of the
series. The note stands beside the date in the lists, on the page and in a calendar. The rule is the same in every
language of the page, the notes are not: a translation writes its own and shows the note of the original beneath each
line.

In the page itself, click the rule to change it, or one of the dates below it: a small form keeps, cancels or moves
that date and writes its note. In a translation only the note can be changed there.

#### When an event is cancelled or moves

**Status**, below the rule, says what became of an event:

* Empty: it takes place.
* **Cancelled**: it stays in the lists at its date, marked “Cancelled” with the time struck through, and without its
  ticket button.
* **Postponed, new date to follow**: the same, marked so, until the new date is known. Then put it into **Start**, empty
  the status and enter the old start under **Moved from**.

**Moved from** takes the start an event had before it moved; the new one goes into **Start**. The event then says
“Moved from Thu, 3 December 2026” beside its date and keeps its tickets. **Note on the date** adds a short text beside
the date, in the lists and on the page: why it is cancelled, that the tickets stay valid. Every language writes its own
note; the status and the old start are the same in all of them.

Calendars that subscribed to the events learn it: a cancelled event is marked cancelled there, a postponed one
tentative, and the note stands in its description. Search engines and the channels the event is sent to read it as
well. The status of an event that repeats concerns every date of it; a single date is cancelled or moved under
**Changed dates** instead, and its note goes into **Notes on dates**.

### Articles and their overviews

The **Date** of an article sorts every list: the newest first, the articles of one day by their time (**all day** leaves
the time out). **A page without a date comes last.** The **Short description** appears below the heading, in lists and
on cards. The **Cover image** goes with an **Image description**; without one Camus takes the one from the media (see
[Image description](#the-details-of-a-file)). An **Article overview** lists the articles of its folder, the newest
first; with **Offer an e-mail subscription** visitors can subscribe to it, as to an event overview, and with **Send
new articles whole (newsletter)** it is a newsletter (see [chapter 15](#15-newsletter-and-e-mail-subscriptions)).

### Forms

A page of the type **Form page** is a form visitors fill in and send: a contact form, a registration for an event, an
application. It needs accounts for visitors on the server, which the administrator sets up.

* **Its fields** are elements of their own, under **Fields of the form**, added with **+ Element** like any other:
  **Input field** (a line of text, an e-mail address, a phone number, a number, a date or several lines), **Choice**
  (options one per line, to choose one or several, or from a list that opens), **File field** (files sent with the form,
  see below) and **Consent** (a box visitors tick, with its text and a link to the privacy policy). Each has a label,
  can be **Required** and has a **Note** below it. They are offered on a form page only, and there nothing else.
* **Fields on a condition:** a field can show only by what visitors enter in another field of the same form: the member
  number once they say they are members, the names of the guests once they come with more than one person, say. In its
  settings, **Only when the field** names the other field by its label (it suggests the fields of the form), **is** says
  how: **one of these values** or **none of these values** (in **Values**, one per line, upper and lower case alike),
  **filled in**, **empty**, **more than** or **less than** a number or a date like 2026-12-24. A field that does not
  show is neither checked nor sent. If the other field is renamed, or a value is not one of its options, the form says
  so below the setting, and the page is not published so.
* **In steps:** a long form, an application say, is easier in steps. Add a **Step of the form** with its **Title** where
  a step begins, like a heading between the fields. Visitors then see one step at a time and go on with **Next** once
  its fields are filled in right, or back with **Back**; the button of the form comes in the last step. A step whose
  fields all do not show by their conditions is passed over. In the editor you see every step below its title.
* **A limit of places:** for a course or an event with so many seats, set **Most entries**. Once the form has that many,
  visitors see the **Text once full** in place of the form (left empty: that it takes no more entries). An entry you
  delete under **Visitors** → **Forms**, or whose time is over, frees its place. **Show the places left** says above the
  fields how many the form still takes.
* **Confirming the address:** with **Confirm the address first**, an entry counts only once whoever sent it opens the
  link of an e-mail to the address they gave and confirms it there, within a day. Until then it is neither under
  **Visitors** → **Forms** nor sent to you, and takes no place. So nobody can send the form in the name of somebody
  else. The form needs a field for an e-mail address.
* **To other programs:** where your site uses a plugin that takes the entries of forms, such as a CRM or a mailing list,
  **Hand the entries to the plugins** gives it every entry of this form. Tell your visitors so, in the text of the form
  or in the privacy policy.
* **Files:** a **File field** takes files with the form, a CV with an application or a photo with a message, say. Choose
  the **Kinds of files** (documents and images, documents only, PDF only, or images only), the **Most megabytes a file**
  (up to 10) and, if visitors may send more than one, **Several files** (up to five). The page says below the field what
  it takes. Files of other kinds, programs that pretend to be a document among them, are turned away. The files are kept
  with the entry: under **Visitors** → **Forms** → **Entries** each is a link that downloads it, and they come with the
  e-mail of the entry as attachments as long as they have 10 MB together. Camus does not check them for viruses: leave
  that to the scanner of your mail program or your computer, and open only what you expect.
* **Its texts:** the text above the form, the **Button of the form**, and the **Text once sent**, which visitors see in
  place of the form. Left empty, Camus says “Send” and thanks them.
* **Where the entries go:** **Send entries to** takes e-mail addresses, separated by commas; each gets every entry, and
  a reply goes to the address in the form. With **Send a copy to whoever sent it** the visitor gets one too, at the
  first field for an e-mail address; fill in its **Footer** with who sends it, as the law asks. The copy repeats what
  was entered only where the address is confirmed: with **Confirm the address first**, or when the visitor is signed in
  and gives the address of their account. Else it only says that the entry arrived, so that nobody can use the form to
  send a text of theirs to the addresses of others.
* **How long they are kept:** **Keep entries for (days)**, 90 unless you say otherwise. Then they are deleted by
  themselves.

Camus checks what is sent: the required fields, an e-mail address, a phone number, a date; a field that does not show is
left out. What is wrong is shown at its field, with what the visitor typed. Programs that fill in forms are kept out,
without a puzzle for the visitors. The preview shows the form switched off: it is sent on the website only.

**A form on another page:** the content element **Form** shows the form of a form page on any page, with a heading and a
text of its own: choose the form page under **Form page**. Visitors fill it in and send it where they are, and see there
what is wrong or the text once sent; the entries and e-mails are those of the form page. A page can show several forms.
Their fields are changed in the form page, so that every page that shows it changes with it.

Whoever has the role **Publisher** finds the entries under **Visitors** → **Forms**: the form pages with entries, how
many, the last one. **Entries** shows them, the newest first, and deletes one or all; **CSV** downloads them for a
spreadsheet. What visitors send is personal data: delete what you no longer need.

### The statement on accessibility

A page of the type **Accessibility statement** says how accessible the website is, in the parts of the model statement
of the EU: public bodies in the EU publish one, and any site can. Its fields are the **Website** it applies to, the
**Compliance** (fully, partially or not) with the **Requirements** (EN 301 549, that is WCAG 2.1 at level AA, unless you
say otherwise), the **Content that is not accessible**, the day it was **Prepared on** and its **Method**, the day it
was **Last reviewed on**, where to report a barrier (**E-mail**, **Telephone** or **Form for feedback**) and the
**Enforcement body** to turn to when that is not answered.

**Take in what the check finds**, below the field **Content that is not accessible** in the form, adds what the check of
accessibility finds in all pages of the site (see [Accessibility](#accessibility-what-keeps-people-out)): a list with an
item for each kind of barrier, its criterion of WCAG and links to the pages it is on. Say for each why it is so, what to
use instead and until when it is to be fixed; what the check cannot find (a document that is not accessible, say), add
yourself.

## 7. Copying, moving, deleting, undoing

### Duplicating, copying, renaming, moving

**More ▾** (on every page, medium and folder in the content view, on every file in the media view, and in the editor; a
right-click on a row or a card opens it too) offers:

| | |
|---|---|
| **Duplicate** | a copy beside the original, with “(copy)” in its title |
| **Copy to …** | a copy at another place, in another site too |
| **Rename / Move** | another name or place; for a folder, everything in it comes along |

Before you confirm, the dialog shows what will happen: which files go where, which other pages are adjusted and what
cannot be done. **References come along:** the links of other pages to what moves are adjusted, the folders of lists of
articles and events too. When you move a page, a **redirect** can stay at the old place, so that bookmarks and search
engines still find it; for a folder one at its old address that stands for every address below it too (`/old/a` leads
to `/new/a`). A folder needs its index page for that, and nothing else may lie at its old address.

Moving works within one site (copying into another one as well). The home page, the navigation and the settings of a
site cannot be moved. Nothing is overwritten: the dialog refuses a target that exists already. What has people of its
own (see [Roles](#roles-who-may-do-what)) takes them along; inside a workspace it is not moved.

### Deleting

**Delete** asks first and cannot be done while another page refers to what you delete; the message names those pages, so
that you change their links first. Deleting also throws away everybody's drafts of the page. The page stays live until
the next publish, and what was live once you bring back with **Restore** (see [Bringing back what was
deleted](#bringing-back-what-was-deleted)).

What you delete goes into the **trash** first: the message after deleting has **Undo**, which brings it back at once.

### Several at once

In **Content** you choose entries as in the files of your computer or in a mail app; the icon of an entry chosen turns
into a check mark:

* **A click on the icon** chooses the entry or no longer, besides the others; on a phone **a tap on the row** does the
  same, beside its title and buttons.
* **A click on the row** with the mouse chooses it alone, with **Ctrl** (on a Mac **⌘**) held besides the others, and
  with **Shift** held together with the rows between it and the one clicked before.
* **Pressing the mouse on a row and moving it** over others chooses all of them.
* **Ctrl+A** (**⌘A**) chooses all entries of the folder, **Escape** none.

A bar below the list (where the list is longer than the window at its foot) says how many are chosen and offers:

| | |
|---|---|
| **Move to …** | all of them into one folder of the site, each with its name |
| **Copy to …** | all of them into one folder, in another site too |
| **Delete** | all of them, a folder with everything in it |

Type the folder or choose one of those the site has; one that is not there yet is made. Before you confirm, the dialog
shows for each where it goes and what stands in its way, as for a single one: references come along when they move,
and a name taken in the target holds all of it back until you choose another folder. Deleting asks first and is not
possible while pages that stay refer to what goes; references among what you chose do not count, so pages that refer to
each other go together. Each one goes into the trash on its own, and **Undo** in the message brings all of them back.
The settings, the navigation and the not-found page of a site cannot be chosen.

![The folder News with two posts chosen: their icons turned into check marks, their rows marked, and below the list the bar with Move to, Copy to, Delete, Select all and Clear the choice.](images/en/content-chosen.webp)

### The trash

**Trash** on the left lists what was deleted in the last days (30, unless your administrator chose otherwise): pages,
files and whole folders, each as it was when it went, with the drafts of its pages, who deleted it and until when it
waits. That is the way back for a page that was never published, which no release holds. Administrators find whole sites
there too.

* **Restore** puts it back where it was, a folder with everything that was in it, a site with its definition and its
  content. Each draft comes back to its author, unless they began another one of that page meanwhile. If another file
  stands at one of those places by now, nothing comes back, and Camus names those files: move or delete them first. A
  site comes back only while the other sites leave room for it: if another one took its address or became the default
  site meanwhile, change that first.
* An original whose translations went on with one of them as the new original (see
  [chapter 9](#9-content-in-several-languages)) becomes the original again: its translations translate it again, the new
  original too. A translation that was changed in that respect meanwhile stays as it is; Camus names it, and you link it
  again yourself if it should be.
* **Remove for good** throws it away at once; only whoever deleted it, or an administrator, may.

After the days it waits, it is gone for good. The trash has a size too: when it is full, the oldest go first, and
something larger than the whole trash (a folder of big videos, say) is not kept at all; the question before deleting a
folder or a site says so, and the message after it as well. In a workspace you see what was deleted in that workspace,
and it comes back there.

### Undoing changes

**More ▾ → Undo changes …** sets a changed page, medium or a whole folder back to the state that is live, after a
preview that names the files. It is the undo for everything not published yet. In the changes view the same button is
called **Undo**. A new page that was never live has no state to go back to.

### The history of a page

**More ▾ → History** shows the published states of a page, the newest first, each with date, author and note, and which
one is live; at the top the working tree and a state that waits for approval. You compare two states

![The history of an article: on the left the working state, changed since it was published, and the published state that is live; on the right the change of the short description compared with the live release, the words taken out and the words added marked in color.](images/en/history.webp)

* **field by field**, under the names of the form (a long text word by word),
* **line by line** in the YAML, or
* **side by side**, as the pages looked, both scrolling together. **Highlight changes** marks what went in the older
  page in red and what came in the newer one in green, word by word, and frames an image that went or came; beside it
  stands at how many places they differ. The arrows **↑ ↓** lead from one change to the next and take each page to its
  own place of it; the change you are at is marked more strongly. The choice stays for the next comparison.

Where your setup keeps every save, the saves stand between the releases, each with its date and who saved it, and
you compare them like any other state; in a workspace you see those of the workspace. Otherwise only published states
count: what was saved and replaced again between two publishes is not kept.

## 8. Media

### The media view

**Media** shows the files of the site as a grid with previews. On the left stands the tree of its folders that hold
files, each with how many are in it and below it; it stays in view while you scroll through the files. A folder with
pages and no files is not in it: you put a file beside a page with **Upload files** in **Content**. A click on a folder
shows its files and those of the folders in it (the site at the top shows all of them), and what you upload goes there;
Camus remembers the folder per site. On a phone the tree opens from the side, as the menu does: the bar above the files,
which stays in view while you scroll, names the folder chosen and opens the tree with it, and **Upload** is beside
it; **New folder** is in the tree. While files are chosen, the buttons for them stay at the bottom of the screen. At the
top you find

![The media view narrowed to the tag Photos: the tree of the folders on the left, the search, the tags with their counts, and the photos as cards, each with its size, the number of pages it is on, its tags and its buttons.](images/en/media.webp)

* the **search** (by name and tag) and **Show**, which narrows the view to files that need attention (see [What a file
  lacks](#what-a-file-lacks)); they and the tags look through every folder, and a click on a folder in the tree ends
  them,
* **New folder** (in the folder chosen) and **Upload** (into it),
* the **Library** as a second source beside the site (see [The library](#the-library)),
* below the heading, how much storage the media of the site take and, where there is a limit, how much they may.

Every card shows the file's tags and has two buttons: **Details** (what describes the file) and **More ▾**. That holds,
for images, **Edit image** (the image editor), then **Copy reference** (the `ref:` reference for a field or a link),
what renames, moves, copies or duplicates the file (see [Duplicating, copying, renaming,
moving](#duplicating-copying-renaming-moving)): its details come along, and the pages that use it are adjusted; and
last **Delete**. A file a page uses cannot be deleted. On a phone the cards stand in two columns.

### Uploading

**Upload** puts files into the folder chosen in the tree. Or drag them onto the view (onto a folder shown there: into
that folder) or onto a folder of the tree, which takes them and is chosen. On the way

* Camus takes only allowed types of file (images, videos, audio, PDF, text, CSV, the captions of videos in WebVTT), up
  to a size your setup decides;
* unpacks a **ZIP archive** with its folders; names become fit for addresses (“Stage 1.JPG” becomes `stage-1.jpg`), and
  what cannot be done, the message names;
* turns an **iPhone photo** (HEIC) into a JPEG, since most browsers do not show HEIC;
* removes the **location** (GPS) from photos, so that the website does not tell where they were taken;
* asks, for a **duplicate** (the same file is in the site or the library already), whether to skip it or upload it
  anyway;
* fills empty details with what the file says about itself (image description, caption, credit, rights, tags from IPTC
  and XMP); what is filled in already stays;
* gives files you upload while a tag filter is active its tags.

When the storage of the site is full, Camus refuses the upload and says how much is taken.

**Where you choose a file** (an image field of the form, an image of the page, a link to a file) you can upload as
well, without going to the media view: **Upload** in the selection, or files dragged onto it, go into the folder it
shows, or else where the media view uploads; the line beside the button names the folder. One file uploaded is chosen
at once; of several, the selection shows them to choose one. A file dragged onto an image field of the form or onto an
image of the page is uploaded where the media view uploads and takes the place of the image. A file whose content is
there already is not uploaded again: the one there is used.

### The details of a file

**Details** on a card opens what describes the file; each kind of file has its own fields only (a PDF has no image
description):

![The details of a photo: its image description, whether it is only decoration, its caption, and its focal point, set by a click into the picture.](images/en/file-details.webp)

| Field | for |
|---|---|
| **Title** | the title of a document (a PDF, a Word file) in the results of the search of the website; empty: the name of the file |
| **Image description** | what a screen reader reads out and what appears when the image does not load; it holds wherever a page shows the image without a description of its own |
| **Only decoration** | the image adds nothing to the text: screen readers skip it, and it needs no description |
| **Caption** | shown below the image where the theme has captions and the page has none of its own |
| **Focal point** | the part of the image that matters most (see [Focal point](#focal-point)) |
| **Show whole** | for posters, logos and pictures with text: shown whole instead of cut (see [Focal point](#focal-point)) |
| **Credit** | who made it, as they are to be named, “Photo: Anna Berg” |
| **Rights of use** | license, contract or permission; for the editorial team only, never shown on the website |
| **Usable until** | from the day after, the website no longer shows or delivers the file (see [Expiry](#expiry)) |
| **Cut out of** | the image this one was made from in the image editor |
| **Tags** | for finding the file in the media; not shown on the website |

Below them are the pages that use the file, as links. When the file says something about itself that is not filled in
here, **Take it over** offers it. With several files selected (the checkboxes of their cards), **Set fields …** sets a
field for all of them at once (a credit for a whole shoot, say), and **Take over what the files say** takes over what
they say about themselves.

**A good image description** says in one sentence what the image shows and what of it matters for the page, without
“image of”. A page can give an image a description of its own (the field **Image description** beside the cover image,
or in the element **Image**), which then wins. Where a site requires accessibility, it refuses a release that changes a
page showing an undescribed image (see [Accessibility](#accessibility-what-keeps-people-out)).

### Focal point

Where a theme shows an image in another format (as a wide card, a square, a shared link), Camus cuts it. The **focal
point** makes sure what matters stays in the picture. You set it in the details with a click into the image or with the
arrow keys; the details show the crops it gives right away. Camus suggests one itself (dashed, in the image), which you
take with a click: the middle of the faces when there are people in the picture. Where the site uses the AI service for
it, the service looks at the image as soon as the details are open, and its suggestion takes the place of Camus's, with
what it sees beside **Take the suggestion**. Without a focal point, the middle counts.

A poster, a logo or a picture with text should not be cut at all: tick **Show whole**. Wherever the theme shows the
image in another format, and in the preview of a shared link, it then appears whole, in the middle, on a blurred and
somewhat darker copy of itself that fills the rest. The crops in the details show it as soon as you tick the box.

Most posters and flyers stand upright. Camus shows an upright image whole in every wide format by itself, as long as it
has no focal point: a flyer in the program keeps its title and its date without a box. Give it a focal point where it
is to be cut instead, the face in the portrait of a person, say. In an upright or a square format it is cut as any
image. The crops in the details show what happens.

### What a file lacks

Chips on every card say what needs doing:

* **No description**: a page shows the image, but neither the page nor the medium describes it.
* **Usable until …**: the rights end within the next 30 days. **Expired**: the website no longer shows the file.
* **On 1 page**, **On 3 pages** or **Not used**: where the file is.
* **Twice**: the same file is somewhere else as well (the hint says where).

**Show** narrows the view to such files: **Files that need attention**, **Images without a description**, **Files no
page uses**, **Rights expired or ending soon** or **Files that are there twice**. The changes view names, for every
site, what its media lack, with a link there.

### Expiry

A file with **Usable until** leaves the website by itself on the day after, without publishing: pages no longer show it,
and its address answers “gone”. In the editorial UI it stays visible. To go on using it, extend the date and publish.

### Tags

You give tags on the card of a file or on the head of a folder, with the tags of the site as suggestions. Several
selected files get or lose tags at once. Chips above the grid filter by tag (several chosen: files that have all of
them; **Without tags**: files that have none); a folder with the tag appears with everything in it. Of many tags the
chips show the ten used most and every chosen one; **All … tags** shows the others, **Fewer tags** hides them again.
The image selection in the form and in the page filters by tag too. The tags of files are not shown on the website.

### The image editor: rotate, crop, resize

**Edit image** in the **More ▾** of the card of a JPEG, PNG, GIF or WebP opens the image editor:

![The image editor: the photo with a frame to crop it, and beside it the templates for shared links and social media, rotating and mirroring, the aspect ratios and the crop in pixels.](images/en/image-editor.webp)

* **Rotate** in quarters and **mirror**, horizontally or vertically.
* **The part**: drag it into the image, move it, resize it by its handles, move it with the arrow keys, or type it in
  pixels. An **aspect ratio** keeps it in shape (free, that of the original, the usual ones or one of your own); choose
  one, and you get the largest part around the focal point.
* **Templates** give shape and size at once: shared link 1200 × 630, square post 1080 × 1080 and upright 1080 × 1350,
  story 1080 × 1920, widescreen 1920 × 1080.
* **Size** with the slider (at most that of the part: nothing is enlarged), **format** (JPEG, PNG, WebP) and **name**.

The result becomes a **new image** beside the original, with its details (description, credit, rights, expiry, tags);
the original stays as it is. When the credit, rights or expiry of the original change later, Camus offers to carry them
over to the images cut out of it. Or you write the result **over the original**: every page then shows the new image,
and earlier releases keep the old one. Either goes live with the next publish.

### The library

The **library** holds files every site can use: a logo, statutes, photos for several websites. You open it in the media
view as a source of its own; it works like the media of a site. A reference to a file of the library starts with `lib:`
instead of `ref:` (`lib:/media/logo.svg`); the image selection in the form and in the page offers the library as well.
Camus knows its uses in every site: a file any site uses cannot be deleted. Between a site and the library you can copy,
but not move.

## 9. Content in several languages

A site can have its pages in several languages. The pages of the first language are in the top folder, those of every
further one in a folder named by its code: the German version of `/program/concert` is at `/de/programm/konzert`, say,
with a name of its own, translated. Which page translates which, every translation knows itself.

Which pages should be in every language, an administrator sets for the site (**Expected translations**). Which of them
still lack a version is then listed under **Tasks → Hints** (see [chapter 11](#11-tasks)).

A further language can also have an address of its own, `example.com` beside `example.de`: an administrator sets it
for the site (**Addresses of the languages**). Nothing changes for you: its pages stay in its folder, the preview shows
them there, and links between the languages are made by Camus. Visitors reach them without the folder
(`example.com/program/concert`); in the preview and in **Edit in the page** they stay in their folder, on the editorial
server.

### Translating a page

In the content view every page shows its languages: a link per version, and **+ EN** (or the code of another language)
where it has none yet. In the editor the same chips are below the title.

![The German translation of an article in the editor: below its path the note that it is a translation of “Hello Camus”, and above the form its original opened.](images/en/translation.webp)

1. Click **+ EN** for an English version.
2. The dialog proposes the address of the translation: the folder of the language, then the folders that have a version
   in the language already (fixed), and the original's names for the rest. Translate the names where you like; Camus
   checks as you type whether the address works.
3. **Translate** makes the translation, with the texts of the original to write over, and opens it.

Folders that do not exist in the language yet, Camus makes on the way, and it remembers which folder of the original
they translate. A folder can be translated on its own as well (**+ EN** on its row).

### What a translation shares with its original

What is the same in every language comes from the original: a date, a time, a number, a choice, an image, a link, a
folder. So a concert does not begin at another time in English. The form of a translation shows those fields with the
value of the original and without an input, with a link to the original, where you change them. Texts, content elements
and tags are the translation's own; beneath each text, folded, is the text of the original. A [list of
entries](#lists-of-entries) shows the entries of the original in its order: you translate their texts, and an entry
whose texts are not translated yet says **Not translated yet**. Entries are added, moved and deleted in the original.

### What a language takes from another

An administrator can let a language of the site fall back to others (**Fallbacks of the languages**): French to English,
say. Then a French page shows a text it lacks as its English version has it, and a list on a French page shows the
English pages that have no French version yet, at their English address. In **Edit in the page** such a text has a
dotted frame and says, when you point at it, that it is not translated yet; what you type there is the French text. A
list or content elements that come so you translate in the form, which shows the translation as it is, its empty fields
empty.

### When the original changes

When somebody changes the texts of the original, the form of the translation says so at the top and shows, beneath every
text that changed, what changed (when the original was published so once). Once you followed it, **Mark as up to date**
marks the translation as following the original as it is now (with the next save). In the content view such a
translation is marked, and under **Tasks → Hints** they are all listed together. Where the site uses AI assistance,
**Pre-translate the changed texts** can do the work for you (see [chapter 10](#10-ai-assistance)).

### Deleting and moving

When you delete an original with translations, Camus asks what becomes of them: they go along, or one of them becomes
the new original. After you moved an original, Camus asks whether the translations should move into the matching folders
of their languages; the link between them stays either way.

### Settings and media in other languages

The texts in the settings of a site (a tagline, the text of the footer) and the title, image description, caption and
credit of a file have a section of their own per further language (**Texts in EN** and so on). Left empty, the text of
the first language holds. A text you leave at the default of the theme comes in each language as the theme translates
it: with the theme Paper, the tagline "Written on paper" reads "Geschrieben auf Papier" on German pages, and the form
shows it so.

Visitors see every page in its language, the navigation and the texts of the theme included; the theme shows a language
switcher.

## 10. AI assistance

Where your setup connects an AI service and a site uses it (an administrator switches that on under **Sites → More →
Edit … → AI assistance**), it helps with five things; Merope, the help assistant, can also answer questions about the
editorial UI. **Nothing the service suggests is saved without you**: a translation goes into your draft, a text, a
description or a focal point into the form. Check every suggestion before you use it; the service can be wrong.

* **Pre-translating:** in the editor of a translation, **Pre-translate** translates every text of the original into
  your draft. When the original changed, **Pre-translate the changed texts** (in the notice at the top of the form)
  translates only what changed; your own words stay where the original stayed the same. The dialog **+ EN** can
  pre-translate a new translation right away. A text whose link or reference the service would have changed stays as in
  the original, and Camus tells you which ones those are.
* **Writing and revising:** beside a text field of the form, the sparkle icon opens a menu: **Write from notes …**,
  **Improve**, **Shorten**, **Write a teaser from the page** (for the short description), **Write a description from the
  page** (for the description for search engines) and **Revise as I say …**. The suggestion appears in a dialog: change
  it, **Use it** or **Cancel**. Ctrl+Z in the field undoes what you used. In the page the same menu is in the bar above
  a text (see [Editing directly in the page](#editing-directly-in-the-page)): in running text it works on the paragraph,
  the heading, the list or the table you are in, not on the whole text, and **Undo** in the bar at the bottom takes back
  what you used. **Page settings …** has **Write a description from the page** below the description for search engines.
* **The note of a release:** in the dialog before publishing, **Write the note with the AI service** writes the note for
  the history of releases from what changes, such as “Concert moved to May, new poster for the summer fair”. It
  replaces the note in the field; check it before you publish.
* **Image descriptions:** in the details of an image, **Suggest a description** suggests an image description in every
  language of the site, with the text of a poster word for word; an SVG it reads from its code. Not right yet? Change it
  yourself, or write below what should be different (“more detailed”, “without the address”) and choose **Revise**; the
  service remembers what you asked before. **Use them** takes the latest suggestion as it stands. In the page, the form
  of an image suggests its description in the language of the page, and in a translation translates that of the original
  (see [Editing directly in the page](#editing-directly-in-the-page)).
* **Focal points:** in the details of an image, the service suggests the focal point by itself, a moment after they
  open (see [Focal point](#focal-point)); you take it over or not.
* **Help:** where the help assistant is switched on, **Help** (the question mark at the top right) opens a panel beside
  the view with **Merope**, the help assistant. The name is that of Merope, the wife of Sisyphus, whose stone is the
  logo of Camus: one of the Pleiades, the sister who, the story goes, hides from view; a helper who keeps in the
  background until you ask. Ask how something is done (“How do I create a new page?”), and the answer comes from this
  handbook, with the sections it came from. Merope knows where you are (the area, the page and its type) and the last
  error the UI showed you, so “Why does this not work?” is a fair question. Follow-up questions understand what was said
  before; **New conversation** starts afresh. The conversation stays in this browser tab. Administrators can switch the
  panel from **Editing** to **Operations**: then it answers questions about setting up and running Camus, from the
  README and the other documents of Camus.
* **Help that knows the site:** where a site has **Help assistant knows the site** ticked, Merope knows that site as
  well: the page types its theme and extensions bring and where their pages lie, its folders, its menu, and the texts of
  its pages as they are saved (not your drafts). Then it answers questions such as “How do I create a new working
  group?” or “Which page gives the bank details?” too, and links the pages its answer came from.
* **Pages from Merope:** where a site has **Help assistant creates pages** ticked, tell Merope to make a page: “Create a
  page about our summer party”, “Create a new working group Social Media”. It shows you the page it proposes: its type,
  its address, the menu entry it gets, its texts, and the fields it leaves to you. **Create** creates it, as **New
  page** does, and opens it in the editor, and so does a “Yes” in reply; **Discard** drops it. Want something different?
  Say so (“Make it green”, “Call it Social Media & Web”), and Merope proposes it anew. When it cannot tell what the page
  is to be about, it asks, and your answer leads to the proposal. It does not invent names, dates or addresses, and
  leaves the images to you. Nothing is created before your click or yes, and the page is published only when you publish
  it.
* **Merope at work:** where a site has **Help assistant works with the tools** ticked, Merope reads the pages of the
  site itself and changes them when you tell it to: “Change the teaser of this page”, “Translate this page into
  English”, “Which events have no picture yet?”. It also moves, copies and deletes pages, files and folders, uploads a
  file from an address on the web, brings back an earlier state of a page or what was deleted, changes the menu, and
  creates, comments and closes tasks: “Move the old events into the archive”, “Put the photo from this address on the
  page”. Under the answer it lists what it read (“Read: /sites/…”), and what a deletion or a move would take along,
  which it checks without asking. Before it changes anything, it asks: a card shows what it is to do (the values it
  changes, the page as it would write it, what it would publish) with **Allow** and **Decline**, and nothing is written
  before your click; a new message instead of a click leaves it undone. Its changes go into your draft unless you tell
  it to save, and it publishes only when you tell it to; a page you have open without changes of your own shows the
  change at once. It works with your rights and on this site only: what you may not do, it may not either, and it sees
  nothing of the other sites. The journal and the audit name you, the audit Merope as well. With this ticked, Merope
  makes pages with the tools too, in place of the card of **Help assistant creates pages**. Where the menu has an entry
  for every page like the new one, Merope adds the new page to the menu as well, right after it, with a second card to
  allow; tell it if the page is not to go into the menu. It needs a model that calls tools; your administrator knows
  which one is set up.
* **Pictures Merope draws:** where Merope works with the tools, it also draws a simple picture itself, as an SVG: a
  pictogram, an icon, a diagram (“Draw a pictogram of a bicycle for this page”). The card shows the picture before you
  allow it into the media. Photos and paintings it cannot make. An SVG of the site it changes too (“Make the sun
  orange”): the card shows it before and after, and once you allow it, the changed one takes its place.
* **Terms from elsewhere:** a general term such as CMS or SEO, which this handbook does not explain, Merope explains in
  a sentence or two from what it knows. How Camus works it takes from the handbook alone.

* **Channels:** where a site has **Help with the channels** ticked, some fields of a channel have **Suggest** beside
  them in the section **Channels** of a page (see [Plugins](#plugins)): the service reads the texts of the page and
  suggests the value, such as the category of a calendar for a reading that is really a concert. It goes into the field;
  save it as usual. For the sheet (**Enter by hand …**) the service writes the texts a channel asks for, such as a
  short tip for a radio, marked **written by the AI service**, and a text longer than the form takes shorter, marked
  **shortened by the AI service**, each with the text of the page below it: read it before you enter it. A text of
  several lines in the sheet has the menu of the service too: **Improve**, **Shorten**, **Revise as I say …** (and
  **Write anew as the channel asks** where the channel asks for a text). You see the suggestion beside the text, with
  its characters counted against what the form takes; **Use it** keeps it in the sheet, marked **revised**, for
  everybody who opens it, until the text of the page changes. **Undo the revision** goes back.

A service on a machine of your own may take minutes for an answer; the dialog that waits has **Cancel**. Only the texts
or the image in question go to the service; to the help assistant of a site that allows it, also what it knows of the
site that fits the question, and what its tools read of the site.

## 11. Tasks

Under **Tasks** you note down what is to be done: "A picture for the concert page", "Add the image descriptions of the
gallery", "Translate the page into German", or quite generally "Have the imprint checked by the lawyer". Everybody in
the editorial team sees every task, creates tasks, takes them on and finishes them. Tasks belong to the work on the
website, not to it: they are never published. Beside them are the **hints**: what Camus notices itself, such as an image
without a description (see [below](#hints)).

### Creating a task

* in **Tasks** with **New task**,
* in the content view on a page, a file or a folder through **More ▾ → New task …**,
* in the editor of a page and in the **details** of a file with **+ Task** (below the title of the page, at the top of
  the details). The open tasks about it are shown there as well; a click opens one.

| Field | Meaning |
|---|---|
| **Title** | what is to be done; the only thing a task needs |
| **Description** | details, as long as needed |
| **About** | **Nothing in particular**, a site or the library, and in it a page or a file through **Choose a page or a file …**; created from a folder, the folder. **The whole site** takes the choice back. In a task that is there, **Open in the editor** (a file: **Open the file**, a folder: **Open the folder**) leads there |
| **For** | **Nobody in particular**, yourself, a person or **Anybody with the role …** (say all publishers); **Somebody else …** takes a user name the list does not know yet. **Take it on myself** gives it to you |
| **Due** | the day by which it is to be done; after that it is marked red |
| **Status** | **Open**, **In progress** or **Completed** (a new task is open) |

### The list

At the top you choose what the list shows: **For me** (what is given to you or to one of your roles), **All open**,
**Created by me**, **Completed** or the **Hints**; Camus remembers the choice in this browser. **Where** narrows it to a
site, the library or the tasks **About nothing in particular**. What is due first comes first, tasks without a due day
after them; under **Completed** the one completed last comes first.

![The list of tasks with all open ones: two tasks for alex, one with a due day and the page it is about, and a comment on words of an article.](images/en/tasks.webp)

* The **check mark** at the start of a row marks the task as completed; on a completed one it opens it again.
* **About** leads to where the work is done: a page to its editor, a file to its details, a folder to the content view.
  If it was deleted in the meantime, it says **Gone**.
* **Tasks** in the rail on the left says how many open tasks there are for you.
* In the content view a chip like **2 tasks** says that a page, a file or a folder has open tasks; it leads to them.

### Comments and history

A click on the title opens the task. Under **History and comments** it says who created it, who changed its status, whom
it is for, its due day or its title when, and what was commented. **Add comment** adds your comment at once; a comment
still in the field when you **Save** goes along. Who wrote a comment changes it with **Edit** and deletes it
with **Delete**, which an administrator does with any. Only who created a task, or an administrator, can delete it; its
comments are gone with it. Completed tasks stay under **Completed** until somebody deletes them.

Whom you give a task hears of it by e-mail; the person a task is for, who created it and who commented on it hear of
the comments on it, and whom a description or a comment names with **@** hears of that (see “Your settings”). A task
for a role tells nobody.

### Comments on a field or a passage

In the editor of a page you comment right where there is something to say: on a field, or on words of its text.

![A comment opened from its field: the words it is on, the comment and a reply, each with Edit and Delete, a field for another reply and the buttons Open as a task, Move, Resolve, Close and Reply.](images/en/comment.webp)

* Every field has a speech bubble at the end of its label line; in the table view of a list it shows on the cell you
  point at or work in. Click it to comment on the whole field, or first choose the words in the field (the title too)
  to comment on them; Ctrl+Alt+M (on the Mac ⌃⌥M) does the same in the field you are in. A choice need not be opened
  for it. The dialog quotes what you chose: write your comment and click **Add comment** there.
* Every open comment stands below its field, as a chip with who wrote it and its first words; the words it is on are
  marked, in the field and in the preview. A click opens it with the passage, the comment and the replies; closed again,
  its words are chosen in the field. **Reply** adds your answer, **Resolve** marks it done (it leaves the
  field), **Reopen** brings a resolved one back, and **Open as a task** shows it with all the fields of a task.
* **Edit** and **Delete** beside the comment and each reply are for who wrote it; an administrator deletes any. A
  changed one says **(edited)**, and whom its new text names with @ hears of it. A deleted reply leaves **Comment
  deleted** in its place, so that the others still read in order; deleting the comment itself deletes it with its
  replies.
* **Move** puts the comment on other words or another field: every field now shows an arrow in place of the speech
  bubble (**Move here**). Choose the words first, or click only the arrow of a field for the whole field. **Cancel** in
  the bar at the bottom of the window, or Esc, leaves it where it was.
* **In the page itself** (see [Editing directly in the page](#editing-directly-in-the-page)) you see and write the same
  comments: their words are marked, and a speech bubble at the edge of the text opens each, to reply and to resolve it.
  To write one, choose words and click the speech bubble in the bar above the text; without words chosen, the comment is
  on the whole field. For an image, a date or tags it is at the top of the small form that a click opens, and Ctrl+Alt+M
  works here too. **Comments** in the menu **More** says how many are open and lists them, also those on fields the page
  does not show. The eye hides them all. You move a comment in the form.
* A comment stays with its words while the text around them changes, also when somebody edits the YAML or moves the
  content element: Camus finds the words again by themselves and by what stood before and after them. Once they are
  gone, the comment stays at its field and says **The passage it was on has changed**.
* A comment is a task about the page: it is among the open tasks above the form and under **Tasks**, where it says on
  which field and which words it is. Its link opens the editor at its place.
* Type **@** and the beginning of a name, and Camus offers the people it knows. Whom you name like that (@anna) hears
  of it by e-mail, with a link to the place. This works in the description and the comments of every task as well.
* A comment on a field of an entry of a list goes along with the entry when you move it; while the entry is closed, it
  stands below its head. Once the entry is deleted, the comment stands at the list and says that its place has
  changed.

### When the page changes

* **Moving and renaming** (a page, a file, a folder, a site): the tasks go along, and their history says so.
* **Copying and duplicating:** the tasks stay with the original.
* **Deleting:** the task stays and says **Gone**. Bring the page back, and the task belongs to it again.

### Hints

Under **Hints** is what Camus notices itself; the number on the tab says how many there are. Camus works the hints out
anew whenever they are opened: once a thing is fixed, its hint is gone. Each hint has a button that leads to where it is
fixed.

| Hint | What raises it | The button |
|---|---|---|
| **Broken link** | a page links to something that is not there; it cannot be published like that | **Fix**: the editor of the page |
| **Page cannot be read** | a page Camus cannot read (mostly written outside of Camus); it holds up publishing as well | **Fix**: the editor, YAML tab |
| **Link to what goes offline** or **Link to what is offline** | a page links to a page, a picture or a document that leaves the website at a time (see [Taking a page offline at a time](#taking-a-page-offline-at-a-time)), while it stays longer itself | **Check**: the editor of the page |
| **No language pack for French** | the site has content in a language Camus has no language pack for: its visitors see the texts of Camus there in English (search, forms, accounts, dates) | **To the languages**: the card **Languages** under **Extensions**, where an administrator installs a pack |
| **Rights expired** or **Rights end soon** | the expiry of a file is past, or within the next 30 days | **Check**: the details of the file |
| **Image without a description** | a page shows an image without a description of its own, and the file has none either | **Describe**: the details of the file, with a suggestion of the AI where the site uses it |
| **Page in an older shape** | its type or its elements changed with a newer version of their extension, and the page is still as it was written (the hint says what migrating changes: a field renamed or gone, an option renamed, an element that becomes another) | **Migrate**: brings it and its drafts into the new shape at once, kept where it stands in the text |
| **Barriers on the page** | the check of accessibility finds something in the content of a page (see [Accessibility](#accessibility-what-keeps-people-out)) | **Fix**: the editor of the page |
| **Translation out of date** | the original changed since it was translated | **Update**: the editor of the translation |
| **No EN version** | a page in a folder the site expects in every language lacks that version | **Translate …**: the dialog of [chapter 9](#9-content-in-several-languages) |

* **Take over as task** makes a task of a hint, with a fitting title, for whoever you choose. It is done by itself once
  the hint is gone; its history then says "Camus marked it done". Open it again, or give it another subject, and it is
  an ordinary task. Where a hint has a task already, the task stands in its place.
* **Not needed** sets a missing translation aside that is not needed, such as that of the imprint, or a language the
  site makes do without a pack for. Those set aside are folded away below the list; **Needed after all** brings one
  back. The other hints cannot be set aside: they go once the thing is fixed (an image that only adorns you mark as
  **Only decoration** in its details).
* **Where** narrows the hints to a site or the library. For a site, **Accessibility report** beside it downloads what
  the check of accessibility finds in all its pages, as a CSV file, a line a finding.

## 12. Publishing

### Working tree and live state

What is saved is the editorial team's **working tree**. The website shows the **live state**, a release. A release is
a fixed snapshot: it never changes again, and Camus keeps every one. Publishing makes a new release of the working tree
(or of a part of it) and makes it live. **Drafts are never published**, only what is saved.

### Workspaces: working apart

Sometimes a group works on a part of a site that is not to go live, nor to be seen by the rest of the editorial team,
before it is ready: the pages of a board, the relaunch of a blog. For that a publisher sets up a **workspace** under
**Workspaces**: a title, the site, the folders and pages that can be changed in it, and its members. You choose the
folders and pages with **Choose …** in the tree of the site (a folder holds everything in it, **The whole site** all of
it); a folder that is not there yet you type into the search as a path, such as `/internal`. The members, managers and
reviewers you choose the same way: people, groups and roles, each in a tab. Whom Camus does not know yet you type by
name.

* **Working in it:** choose **Work here** under **Workspaces**, or the workspace in the switch at the top. The top bar
  then has a colored line, so you always know where your changes go. Everything you save goes into the workspace; the
  working tree and the other workspaces do not see it. The rest of the site you see as it is live: you can read it, but
  change only the folders and pages of the workspace (the editor says so on a page outside them). **Back to the working
  tree** (or **Working tree** in the switch) leaves it; your changes stay in it.
* **Publishing:** while you work in it, **Changes** shows the changes of the workspace, and you publish them, or submit
  them for approval, as usual. What lies beside them stays as it is live. The working tree takes over what was published
  wherever nobody changed it there.
* **Conflicts:** if a page of the workspace went live in another state in the meantime (somebody published it from the
  working tree, say), **Workspaces** marks it as a **Conflict**. **Keep** keeps your version (publishing it then
  overwrites the other one); **Give up** drops your change; **Merge …** combines the two versions field by field: what
  only the live version changed is taken over, and for each field both changed you choose **Workspace** or **Live**.
  A longer text is combined line by line: paragraphs that only one side changed are taken from it, and only where both
  changed the same lines do you choose, with the lines around them for orientation (**Both: Workspace, then Live**
  keeps the two). Until then the workspace cannot publish it.
* **Into the working tree:** a change can also go into the working tree without being published: **To the working
  tree** for one, **Take all into the working tree …** for all. It leaves the workspace (which shows the live state
  there again) and is published from the working tree, like any change there; it still counts as written by whoever
  wrote it in the workspace, for the four-eyes approval too, and where your setup keeps every save, its history in the
  working tree shows the saves from the workspace. If somebody changed the same page in the working tree in
  the meantime, Camus asks first: **Overwrite** replaces their version, **Only the others** leaves that page in the
  workspace, and **Merge …** beside the page combines the two versions as for a conflict (**Workspace** or **Working
  tree** where both changed the same thing); the merged page goes into the working tree.
* **Discarding:** under **Workspaces**, the changes of a workspace are discarded one by one, or all at once with
  **Discard all …**.
* **Exclusive:** a workspace can hold its folders and pages: while it exists, nobody changes them in the working tree.
* **Managers:** a workspace can have managers, named like its members (they need the role `editor`). They change who
  works in it, its title and its description (**More ▾ → Edit …**, without what it covers), and only they take its
  changes into the working tree. Without reviewers, they publish it under **Changes**, also without the role
  `publisher`, and approve what its members submit, unless every publish needs an approval. A member then discards only
  the changes they alone wrote; the others a manager discards. The card says **You manage it** to them.
* **Reviewers:** a workspace can have reviewers, named like its members (by name, group or role; they need the role
  `editor`). Then what it changes goes live only once one of them approved it: **Changes** offers **Submit for
  approval** instead of **Publish**, also for publishers and where publishing needs no approval otherwise, and under
  **Approvals** only its reviewers approve or reject it, not the publishers; as always, nobody approves what they
  submitted or wrote themselves. The card of the workspace names its reviewers and says **You review it** to them; the
  number beside **Approvals** counts what waits for them. Changes go into the working tree only through a reviewer too,
  and only those they did not write. Reviewers may look into the workspace with **Work here**.
* A publisher changes and deletes workspaces (**More ▾**). Deleting one discards its changes; what it published stays
  live.

### Showing it before it is published: preview links

To show a new or changed page to somebody who has no access to the editorial UI, before it goes live, make a
**preview link**: an address that shows the page to whoever has it, without signing in, for some days. **More ▾ →
Preview link …** on a page or a folder in the content view (or in the editor) opens the dialog: choose how long it is
**valid for** (a week unless you choose otherwise, at most what the server allows, 30 days unless it is set otherwise),
add a **note** if you like (for whom it is, say), and **Make link**. The link is copied at once; send it as you like.

* **What it shows:** the page as it is saved, or, for a folder, every page in it, the folders below too. What you save
  later shows as well, until the link ends; **drafts** and changes in direct editing that are not saved do not show.
  Made while you work in a workspace, the link shows the workspace.
* **What the recipient sees:** the page in its real look, with a band at the top: “Preview, not published”, until when
  the link works, and the way back to the start of the preview. Links between the pages of the preview work. A link to a
  page outside it says “Not part of this preview”, with the address the page has on the website. Pictures and files the
  pages use show too, new ones and protected ones as well; lists, overviews and the search name only the pages of the
  preview and what is live and visible to everybody, so nothing that waits elsewhere slips out. A part of the site
  that is hidden from you does not show either: a folder that holds one cannot be linked, and a part you no longer see
  drops out of your links.
* **When it ends:** at its time, when you **withdraw** it, and by itself when you may no longer edit the site or the
  workspace it shows is deleted. A link follows its page when the page is moved or renamed.
* **Your links:** the dialog of a page lists the links that show it, with until when they work, their note and when
  they were last opened, to **copy** again or **withdraw**; the **Dashboard** lists all of yours under **My preview
  links**. An administrator sees and withdraws everybody's.

Whoever has the link sees what it shows; there is no password. Send it only to whom it is meant for, and withdraw it
when it has done its job. Search engines are told to leave preview pages alone.

### The changes view

**Changes** shows what differs from the website, grouped by site, theme and extension: every file as new,
changed or deleted, pages with **History** (the comparison with the live state) and **Undo**. A page is named by its
title and its address on the website, with the fields that changed in it (“Changed: Title, Text”), a part of a site by
the title of its page. You choose what goes live:

![The changes view: what is live, a request that waits for its time, the changes of the demo site, which can be shown one by one, and the button that checks and publishes them.](images/en/changes.webp)

* **Check & publish** on a group publishes it: Camus checks first, shows a summary with a note for the history of
  releases, then makes it live. The note starts as what changes (“New: Summer fair, 2 files · Changed: Home”): keep it
  or type over it. Where the site uses the AI service for writing, **Write the note with the AI service** has it say
  what changed in the pages as well. Several ticked groups go live together (“Check & publish 2 groups together …”), a
  theme and an extension that need each other, say.
* **Only a part of a site:** in a site you tick the parts (the folders and pages at its top level) or, in the unfolded
  list, single changes; a part of which only some changes are chosen is half ticked. **Deselect all** takes every tick
  out and unfolds the list, so you choose single ones, **Select all** puts them back. **Check & publish selection**
  then takes only what is ticked.
* **Publish everything …** takes everything at once.

What you do not choose stays as it is live. When a change decides anew who may see something (see
[Who may see a page](#who-may-see-a-page)), **Who may see what** names every address it concerns, in the changes as in
the check before publishing: look at it before a protected page becomes visible to everybody.

**Only mine**, at the top of **Changes** and in the card **Not published yet** of the **Dashboard**, lists the changes
you saved that are not live yet, from every site, with **Check & publish selection**: the same list as **All my
changes** in the editor (see below). Who saved a change Camus knows from its record of the saves; in a workspace, from
that of the workspace. Changes nobody saved in Camus, files changed on the disk or brought in by an import, show only
among all changes.

### Publishing from the editor

To take a page live you need not leave it. **Publish …**, beside **Save**, saves what is not saved yet and asks what is
to go live:

* **This page**, unless you choose otherwise: the page as it is saved, with the pictures and files it shows that are not
  live yet, a new picture, say. The pages it links to do not go along; if one of them is not live yet, the check names
  it, as on every publish.
* **All my changes**: every change you saved that is not live yet, from every site, in a list with boxes. A change
  somebody else worked on as well, or that was also made outside Camus, starts unticked and says so (“also by Anna”):
  publishing it takes their work live too. One that waits for approval or is being published starts unticked as well.

**Check …** goes on as under **Changes**: the check, a note, the time. Without the right to publish, the button is
**Submit for approval …** and submits what you chose. After it the line below the title tells how the page stands:
**Live as saved**, **Changes not live yet**, **Never published**, **waits for approval**, **goes live on …** or
**being published**.

**When you edit in the page**, **Publish …** (or **Submit for approval …**) is in the bar at the bottom. There it is
always about this page alone, with the pictures and files it shows: it saves what is not saved yet and shows the check
at once, with the note and the time, over the page. If somebody else saved the page meanwhile, Camus asks about that
first and publishes nothing. When the page is live as saved, a message says that there is nothing to publish.

### When it takes a while

Before a release goes live, Camus makes every picture its pages show in the sizes and formats the browsers ask for, so
that visitors get them at once, and reads the words of the pages for the search of the site. Usually that takes a
moment: meanwhile a circle turns in the button you clicked, and nothing in the dialog can be changed any more, since
what it sends is fixed. When it takes longer, a message says “The release is being prepared”, and **Changes** and
**Approvals** show at the top how far it has come (“image variants 37 of 120”). You can go on working or close the
window; once it is ready, the release goes live, and a message says so. The first publish after an update of Camus or a
change of the theme may take a good while; after that, only new pictures are made.

Until then, **Changes** still lists what the release takes live, marked **being published** and without a button for
it; **Publish everything …** is grayed out while everything is on its way. What you change in the meantime you publish
as always: it waits for its turn and builds on the release being prepared. A page you changed again in between says
**changed since it was published**. Camus refuses to take the same changes live a second time.

When there is nothing to publish, **Changes** offers **Publish anew …**. After an update of Camus that is sometimes
worth it: the content stays as it is, but the new release takes along what the new version makes of it, such as the
image variants. With the four-eyes approval the button is **Submit anew for approval …**.

### What publishing checks

Camus publishes nothing that would break the website. Where you cannot publish, it says why and what to do, with a link
to the place:

* **broken references**: a link, an image or a list points to something that does not exist (or no longer, because you
  delete it);
* **missing required details** and values that do not fit (a date like `2026-9-1`, a number outside its range);
* **events without a valid start**;
* **errors of accessibility** in the content of the pages it changes, an undescribed image among them, where the site
  requires accessibility (see [Accessibility](#accessibility-what-keeps-people-out));
* **problems of the theme** or of an extension.

Drafts and the working tree may hold all of that: only what is to go live is checked. The dialog also names the pages it
publishes in which the check of accessibility finds something (see
[Accessibility](#accessibility-what-keeps-people-out)); where the site does not require accessibility, that does not
hold it up.

### Four-eyes approval

Where it is set up, or when you do not have the role publisher, you do not publish yourself but **submit**: the buttons
are then **Check & submit** and **Submit everything for approval …**. A release goes live once somebody approves it who
neither submitted it nor wrote any of its changes.

* **What was submitted** is marked under Changes (“waits for approval”) and cannot be submitted twice. If you change a
  submitted file afterwards, that does not change the request: approved, it goes live as it was submitted.
  **Submit anew** replaces your request with the state as it is now.
* **Approvals** lists the waiting requests, each with who submitted it and the authors of its changes. There you can
  **Approve** (“Approve and make live”), **Reject** with a reason, or **Withdraw** your own. A request you may not
  decide on says why.
* **Review** opens a request on a page of its own: its changes on the left, the one you choose on the right, as it was
  submitted against the live state. A page shows what changed field by field, in its YAML or **side by side** as
  visitors see it; a picture before and after, any other file line by line. **Next** leads through them, and a tick
  marks what you have looked at. **As it goes live** opens the website as the request makes it live, in a new tab. You
  decide on the same page; the link in the e-mail leads there as well.
* **Several approvals:** some changes may need more than one approval, say one from compliance and one from a publisher;
  whoever runs Camus sets that up. Such a request lists the approvals it needs, who gave them so far and which of them
  is yours to give. It goes live with the last; until then it says what it still waits for. Where an approval has a
  deadline, the request says when it is due, and marks it **overdue** once that has passed; whoever may give it gets a
  reminder by e-mail before.
* **Approving without the role editor:** whoever only decides, a publisher or, say, compliance, needs no role editor.
  The editorial UI then shows them **Approvals** and the review of a request, the website as it goes live included, and
  nothing else: they change no content.
* A request can be approved once its release is prepared (see “When it takes a while”); until then it says so.
* When something else went live on the same pages meanwhile, a request is outdated and has to be submitted again.
* When exactly what a request holds goes live without it (you publish the same changes yourself, or in an emergency), it
  is done: it is listed among the decided ones as “published directly”.
* **In an emergency** (a wrong phone number, a legal matter), whoever has the emergency role may publish at once, with a
  reason: **Emergency: publish now …**. Somebody else confirms it afterwards under **Approvals**.
* **By e-mail** you hear of a request you may decide about, and of what became of yours (see “Your settings”).

### Publishing at a time

When something is to go live later, say a press release on Monday at 9 a.m., choose **At** instead of **Now** under
**When does it go live?** in the dialog before publishing, with the date and the time (in your time zone). The button
then says **Schedule**; with the four-eyes approval you submit it for that time.

![The dialog before publishing: the result of the check, what would change, a change that waits for its time, a note for the history of releases, and When does it go live?, now or at a date and time.](images/en/publish.webp)

* **Until then** it waits under **Approvals**, with its time (“Goes live on …”), and it is marked under Changes
  (“scheduled”, per file “goes live on …”). At its time it goes live by itself, even when nobody is signed in; a message
  says so when you are in the editorial UI.
* **It stays out:** what waits for its time is taken along by no other publish before, not even by **Publish
  everything …**. The dialog names it (“… stays out until then”). To take it along all the same, tick **Take them
  along** when you submit or schedule yourself: that replaces the request, with its changes as they are now.
* **Approving:** a request with a time that is approved before it waits as “scheduled” for its time afterwards. In the
  dialog you can choose **Now** or another time as well. Approved only after its time, it goes live at once.
* **Moving it:** on a scheduled request **Change the time …** moves it, **Publish now** makes it live at once, and
  **Withdraw** calls it off (the changes stay in the working tree). The time is changed by whoever scheduled or
  submitted it; once it is approved, by somebody who may approve it.
* **When it does not work:** if something else goes live on the same pages before its time, the request can no longer go
  live at it; **Approvals** says so ahead of time (“stale”). It is then listed among the decided ones as “missed its
  time”, with the reason, and you schedule the changes again.

### Taking a page offline at a time

When a page is to leave the website at a time, say an invitation once its evening is over, give it the time under
**Metadata** in the editor, or in the page under **More ▾ → Page settings …**: **Offline from**, a date with or without
a time (a date alone means from the start of that day). Save and publish as usual: like every change, the time counts
once it is published.

* **From then on** the website no longer shows the page, by itself and without anybody publishing: its address answers
  “gone”, lists and overviews leave it out, a link to it keeps only its text, and neither the search of the site nor the
  sitemap for search engines names it. A translation goes with its original.
* **Here it stays:** the editorial UI still shows the page, and the list of its folder marks it: “offline from …” while
  its time lies ahead, “offline” once it has come.
* **Bringing it back:** move the time, or remove it, and publish.
* A link in the menu to such a page stays as text without a link; take it out of the menu when you set the time.
* **A whole folder:** in **Content**, **Folder ▾ → Offline from …** (or **More ▾** of its row) gives the folder a time.
  From then on the website no longer shows any page in it or in the folders inside it, as if each had that time; a page
  with an earlier time of its own goes earlier. The pictures and documents of the folder go with it: their addresses
  answer “gone” as well, and the search no longer finds them; one that may be used only until an earlier day (**Usable
  until**) goes then. A picture of the folder shown on a page elsewhere is missing there from then on, and a link to one
  of its documents keeps only its text, so keep such pictures and documents in a folder that stays. The list of the
  folder says so above its pages, and every page and file in it is marked.
* **The whole site:** in the root of the site in **Content**, **Site ▾ → Offline from …** gives the site a time, say for
  the site of a conference once it is over. From then on the website shows none of its pages and files, as if every
  folder had that time; whatever has an earlier time goes earlier. Only who publishes the site sets it, and like every
  change it counts once it is published. Taking a site off the net at once, without publishing, is up to an
  administrator (**Sites** → **Take off the net …**).
* **Links to it:** a page that links to such a page, or shows a picture or names a document of such a folder, gets a
  hint under **Tasks** → **Hints**, “Link to what goes offline”, as long as it stays longer itself: so you can take the
  link out, or change it, in time. Once the time has come, the hint says “Link to what is offline” until the link is
  gone.

For a change that is to go live at a time, see [Publishing at a time](#publishing-at-a-time); for a picture or a
document that may be used only until a day, **Usable until** in its metadata (see [Expiry](#expiry)).

### The calendar

**Changes** → **Calendar** (beside **Not published yet** at the top) shows month by month what happens at a time,
day by day with the hour:

![The calendar of the changes in a month: a page that goes live at nine in the morning as scheduled, and an event that goes offline at eight in the evening.](images/en/calendar.webp)

* **goes live:** a request with a time (see [Publishing at a time](#publishing-at-a-time)), with its state (scheduled,
  waiting for approval, missed its time), who submitted it, its note and what it takes along; the request leads to
  **Approvals**. What went live at a time stays in the month it went live in.
* **goes offline:** a page, a folder or the whole site with an **Offline from** time (see [Taking a page offline at a
  time](#taking-a-page-offline-at-a-time)), leading to the page, or to the index page of the folder. **not published
  yet** marks a time that so far lies only in the working tree: it counts once it is published. Once its time has come,
  it says **went offline**.

The arrows beside the month and **This month** page through the months, the selector chooses one site or every one,
and the address keeps both, to send it to somebody. The times are in the time zone of the site. Everybody
sees the requests they would see under **Approvals**, and nothing of a site or a part they do not see. On the
dashboard, **Coming up** names the next things ahead, with **Go to the calendar**.

### Releases and rolling back

**Releases** shows when what was live, the newest at the top, approvals, emergencies and scheduled activations marked,
and the changes of each release. Each says first whether it is **live**, **was live** or was **never live**; its id
stands small below, to name it where you speak of it. **Make live** on an earlier release makes it the live state again:
the quick way back when something went wrong (where an approval is required, only to a release that was live before).
That changes what the website shows, not your working tree.

![The releases: the one that is live at the top, a partial release that went live, and the first one, each with its time, its author, its note and links to its changes and files; below, what was live when.](images/en/releases.webp)

Where the editorial server tells the live servers of every release, a box above the list says how many of them serve the
one that went live last ("2 of 2 live servers serve …"). If one is behind, the box turns into a warning and names it: it
finds the release itself within moments; if it stays behind, tell whoever runs the servers.

### Bringing back what was deleted

**Restore** brings a file or a folder from a release back into the working tree, without rolling back the whole release.
You find it

* on every deleted file under **Changes** (from the live state),
* on deleted pages and folders in the content view,
* under **Releases → Files …** for any release, comparing each entry: *missing*, *differs* or *same*.

Camus shows first what will happen. **What is missing comes back; what changed since stays**, unless you expressly agree
to set it back. Afterwards it is in the working tree; live with the next publish. What was never published is in no
release: it comes back from the [trash](#the-trash), for some days.

### Statistics: how the site is visited

Where the live servers count the visits (your administrator turns it on), **Statistics** on the left shows how the live
sites were visited in the last 7, 30 or 90 days, of every site or of the one you choose:

* **Page views**, **Visits**, **Visitors**, the **Bounce rate** and the **Time on a page**, and below them a bar for
  each day (pointing at one shows its numbers; **Day by day** lists them). A day runs from midnight to midnight in the
  time zone of the site, wherever the server stands. A visit begins with a page a visitor did not reach from another
  page of the site: from a search engine, another site, a link in an e-mail or a bookmark. A visitor counts once a day:
  whoever comes on two days counts twice. The bounce rate is the share of the visitors who went on from no page to
  another. The time on a page is how long visitors stayed on a page before they went on to the next one, on average; the
  page a visit ends with tells none, as nothing follows it.
* **Goals**: what visitors are to do on the site, with how many visitors reached each goal and their share of all
  visitors, the conversion rate (see below).
* **Pages viewed most**, with the views, the visitors and the time on each page: a click opens the page in the editor.
* **Where visits began** and **Where visits ended**: the pages visitors came to from elsewhere, and those from which
  they went on to no other. The **Bounce rate** of a page where visits began is the share of the visitors who came to
  the site there and went on to no other page; the **Exit rate** is the share of the views of the page that ended a
  visit: a high one on a page meant to lead further (a program, an order form) is worth a look.
* **Files opened**: the files of the site (a PDF, a document, a recording) that visitors opened or saved through a link,
  with how many visitors did so. The images a page shows are not in it.
* **Forms sent**: subscriptions, registrations and sign-ins, by the page the form was sent to.
* **Where visitors came from**: the site whose link they followed (a search engine, a social network, another website),
  or the `utm_source` of the address they came by, as a newsletter can add to its links; **Campaigns** are the
  `utm_campaign` of such addresses. Visitors who typed the address or used a bookmark are not in it.
* **Devices**: desktop, mobile phone or tablet.
* **Addresses that do not exist**: what visitors asked for in vain, perhaps through an old link: correct the link, or
  make a redirect right there. **Redirect …** asks for the target (a page of the site or a web address), whether it
  moved for good or for now, and whether every address below it is sent on too; **Gone (410)** says that what was
  there is gone for good. Both make a page of the type Redirect at the address (see [Redirects](#redirects)), which
  goes live with the next publish. **exists now** marks an address that has a page by now.

The link at the top of the editor of a page (see [The editor](#the-editor)) opens its own numbers: views, visitors, how
many visits began and ended there, its bounce rate and the time on it, and its views day by day; **Every page** leads to
those of the whole site.

**CSV** beside a list downloads the whole of it, not only the rows shown, as a file for a spreadsheet: every page of the
days you chose, say, with its views, visitors, bounce rate and time.

#### Goals

A goal is what visitors are to do: view a page (the one that thanks for an order, say), open a file, subscribe,
register or sign in. Whoever publishes a site sets its goals: choose the site, then **Set goals**. Each goal has a name
and one of these:

* **Viewing a page**: the path of the page, such as `/tickets/thanks`.
* **Opening a file**, **Subscribing**, **Registering** or **Signing in**: optionally the path where it counts, such as
  `/media/program.pdf` or the page of the form; without a path it counts wherever it happens.
* **Following a link to another site**: the host of that site, such as `shop.example.org` (every link to it), or a host
  and a path, such as `example.org/tickets/*`. It counts only where the site has the script of the statistics (see
  below).

A path that ends in `*` takes every path that begins so: `/events/*` is every page under `/events`. A goal counts the
days before it as well, as far back as the statistics go: set one today and see at once how often it was reached last
month. A site has at most 50 goals. They count at once; saved directly, without a draft, they are part of the definition
of the site and go into the release with the next publish.

Camus counts without cookies and without anything about the visitors: no address, no browser, nothing that leads back to
a person. A visit is told apart from the next by the page visitors came from, not by following them. Programs such as
search engines are left out, and so are programs that pretend to be a browser but do not behave like one, and what you
look at in the editorial UI.

#### Measuring in the browser

Whoever publishes a site can give it the script of the statistics: choose the site, then, at the end of the statistics,
**Change** under **Measuring in the browser**. From the next publish on, the pages of the site measure in the browser
how long they were shown, the last page of a visit as well, and the time on a page is the one measured (pointing at it
says so). They also tell which links to other sites visitors followed: **Links to other sites** lists them, and a goal
can name them. The script sets no cookie, and browsers with Global Privacy Control send nothing.

Still, it is a script that makes the browser of a visitor send something, which in the EU may need their consent first:
ask whoever looks after data protection for your site which of the three ways to choose.

* **With a yes first, asked at the foot of the page**: a bar at the bottom of every page asks visitors, in the language
  of the page, with **Accept** and **Decline** alike, until they answer; nothing is measured before a yes. The browser
  keeps the answer for a year. For each language of the site, give the privacy page the question links to (such as
  `/privacy`, or `/privacy#statistics` for a section of it) and, if you like, a question of your own; without, Camus
  asks in its own words. A link to `#camus-consent` in a page, written as `[Statistics](#camus-consent)` on the privacy
  page, say, asks visitors again, so that they can change their mind.
* **With a yes first, from a consent tool of the site**: where the site already asks for consent with a tool of its own
  (a cookie banner), that tool tells the script the answer; your web developer connects the two.
* **Without asking**: the script measures from the start.

## 13. The settings of a site

**Site settings** in the content view (or **Extensions → Settings**) opens the settings of the theme as a form, with
the home page as the preview: colors, texts such as the tagline or the footer, a logo, depending on the theme. A mark
shows what differs from the default; set a value back to the default, and it disappears. On a site with several
languages, the texts have a section per language.

![The settings of the demo site in the editor: the theme and the extensions in the form, and the start page of the site in the preview.](images/en/site-settings.webp)

A color the theme uses for text, or puts text on, shows its **contrast** with what it stands with, such as “White text
on the accent color: contrast 5.4:1”. Below 4.5:1, which WCAG asks of text, it is marked: such text is hard to read for
many people, on a phone in the sun for everybody.

The settings are saved directly, without a draft, and go live with the next publish. Whoever is a publisher may save
them; the theme and the extensions of a site are chosen by an administrator.

### Types of your own

Under **Extensions → Types** you find the types a new page can have, those of Camus and those of the extensions, each
with its fields and how many pages have it. An administrator can define types of their own there, a job offer with a
place, a deadline and a way to apply, say: **New extension …** makes the extension that holds them, for the sites
ticked, and **New type …** a type with its fields, each with a label and a kind that says how a page shows it (a short
text among the facts, a date written out, a time of day, an e-mail address as a link that writes to it, a phone number
as one that calls it, a color with a swatch of it, a range with a bar as full as its number, a link as a button, an
image with its description, references as cards, a list of entries as cards or as a table, a group of fields below its
label). The fields of the entries of a list are laid out beneath it in the same way, with **Tabs of an entry** for their
form, and so are those of a **Group of fields**, which keeps fields together that belong together, an address say. Among
the fields of an entry and of a group, **Content elements** gives each entry elements of its own; the pages of the type
have theirs with **Its pages have content elements below the fields**. **Several can be chosen** turns a choice into
boxes to tick, for the days a place is open, say. A number and a range have a **Smallest value**, a **Largest value**
and **Steps of**; a range is chosen on a slider and takes 0, 100 and 1 where they are empty. **Same in every language**
keeps a text, a name say, as the original has it in every translation. **Tabs** above the fields lay the form out in
tabs (from two on), and **More** under a field holds how it stands **In the form**: its tab, where it **Stands** in a
type it is added to (at the end, or after a field of the type there), its width beside the others, the placeholder of
its empty input, the fewest and most characters of a text, a **Pattern** a line of text must match, and **Show only
when** another field of the type has a value: yes or no, say, one of the options of a choice or none of them, a text
filled in or empty, or a number more or less than one you name; **Add a condition** adds another line, and the field
shows while all of them hold. **Add fields to a type …** gives a type of Camus or of another extension further
fields. **Pages that name it** shows on the pages of a type those of another type that name them in a field of
references, the sessions of a speaker say: under **More**, the field of references it is the other end of, as the type,
a dot and the field (`event.speakers`); such pages are added and taken out in the form of either (see
[Venues](#venues)). A page of such a type is made and filled like every other, and it shows its fields in every theme,
without a view of its own. When a change would make pages fail at publishing, a field made required that they lack, say,
Camus names them and saves only once you confirm; a type that pages have cannot be deleted. The types go live with the
next publish.

### Plugins

A server can have **plugins**: programs that add what Camus itself does not do, such as emptying the cache of a CDN when
something goes live, or posting a job offer to a job board. An administrator sets them up and grants each the rights it
asks for, one at a time, under **Plugins** in the column **Rights**: to hear what goes live, to follow pages, to offer
actions, and so on. What a plugin has no right to, it does not do, and its buttons for it do not show. A plugin the
server starts itself runs in a sandbox where the system allows it; the column **Runs** says how it holds it: *in a
sandbox*, *sandbox in part* with what it does not hold there, or *no sandbox* with the reason. Which plugins a site uses
is in its definition. Under **Plugins** in the rail you find the plugins of the chosen site, with the actions you may
start: **Purge pages** of the Cloudflare plugin, say, which has Cloudflare fetch the pages you name again (one address
per line, such as `/events/summer`; a folder takes what lies in it along). Some actions ask before they start, and some
are for publishers or administrators only. The answer of the plugin appears at the bottom of the window.

A plugin can also show you what it does, on pages of its own: a spam guard, say, the comments it held back. The card of
the plugin under **Plugins** links them; some also show a card on the dashboard, with a number where something waits for
you. Camus draws these pages itself, in its colors and your language: figures, notices, lists and tables, links to pages
of your site (they open in the editor) or to other websites (in a tab of their own), and the buttons and forms of the
actions of the plugin, **Release** beside a comment, say, which ask before they start as any action does. After an
action the page shows itself anew. **All plugins of the site** leads back.

A plugin can also follow the pages of a type. The Jobwall plugin, say, posts every job offer that goes live on a job
board, updates the posting when the job offer changes, and takes it down when the job offer is deleted or no longer
open to everybody. The editor of such a page then shows, below its title, what the plugin noted on it, **Jobwall:
Posted** with a link to the posting, and the buttons of the plugin for the page: **Post now** posts the job offer as it
is live (a change you have not published yet goes along only once it is live), **Take down** takes the posting off the
board while the job offer stays on the website; it then stays down until somebody posts it again.

A plugin can also add something to the pages that is made anew for every visitor: the weather on the day of an event,
say, or the seats still left. The theme decides where it appears; the card of the plugin under **Plugins** says what
the plugin gives the pages, and whether the live website runs it. What it shows is not part of what you publish:
nobody approves it, it is not kept with the release, and an audit link shows the page without it. So let a plugin show
only what needs no approval and no record (the weather, not a price or the terms of an offer). When the plugin is slow
or away, the page shows what it showed before, or nothing in its place; it never fails because of it. The preview
shows it as visitors see it.

A plugin can also be a **channel**: a place outside the website where pages go, a calendar of the region or a ticket
seller, say. Which pages go there you choose, not the plugin. **Folder ▾ → Channels …** in the content view (or **More
▾** of its row) sets it for a folder: **Send its pages** sends every page of it of the types the channel takes, with the
values of its fields (a category, say), and the folders below take that over. The editor of a page has a
section **Channels** that shows what the folders choose for the page and lets it differ: **Send**, **Do not send**, or
other values for the fields. Like everything else it goes there only once it is live; a change of the page or of its
values goes along when you publish, and a page that goes offline is taken out there again. An event that is over goes
nowhere: a folder full of past events sends only those still to come.

What the channel noted on a page shows in the section of the page: **there**, **on its way**, or, where it could not
do it alone, **to do** (with what to do and a link to the form of the calendar, say), **refused** or **failed**. The
last three are also hints, and the one who published gets a task of it, which is done by itself once the channel notes
the page as there. The line of the plugins at the top of the editor shows the same, with the buttons of the channel
that fit as the page stands. Under **Plugins** the card **Channels** lists every page that is sent, with what each
channel noted.

Many calendars take events through a form on their website alone, which no plugin can fill in for you. Such a channel
gives you what to enter there: **Enter by hand …** beside its note opens a sheet with every field of the form, in its
order, each value as the form wants it (the date in its format, the text no longer than it takes: shortened by the AI
service where the site uses it for that, else cut at a word, with the text of the page below; a text the channel asks
for written by the service), with **Copy** beside it, and **Open the form**. Copy the values over one by one; once the
event is there, say so with **Mark as entered** (in the sheet, or in the line at the top of the editor); the note then
says **there**: **Entered in the form**. When the page changes later so that what is there is no longer right, the note
asks again (**to do**: **Changed since it was entered: enter the changes**), with the fields that changed marked
**changed**; enter those and mark it as entered again. A field marked red is missing on the page or does not fit the
form. To take an event out there, choose **Do not send** for it and publish: the note asks to take it out there, and
**Mark as taken out** says it is done. Each button shows only while it fits: **Mark as entered** while there is
something to enter, **Mark as taken out** once it was entered. A page gone from the website stays in the card
**Channels** until it is settled; whoever publishes the site then drops what the channel noted with **Drop the note**. A
channel notes a page anew only when the page changes. When the channel itself changed (an update of its program, a new
field in its form), whoever publishes the site clicks **Send again …** under its name in the card **Channels**: it hears
of every page sent to it once more and notes each as it works now. A channel that hands pages over by itself hands them
over again.

Some calendars fetch the events themselves. For such a channel the dialog **Channels …** of a folder and the card
**Channels** show two addresses: a **Calendar (.ics)** of the events to come and a **List for programs (.jsonld)**.
Give the calendar one of them once; from then on it finds every event you send it there, a few minutes after it is
live.

A ticket shop may give something back once it has the event, such as the address of its shop for it. The note then
shows it with **Take over**: a click puts it into the field of the page (**Ticket link**, say), and you save and publish
as with any change; nothing goes into the page without you. The view of the event on the website then shows by itself
whether it is **Sold out** or how few tickets are left (**Only 12 tickets left**), as the shop tells it; that changes
without publishing. To show an event as sold out yourself, tick **Sold out** where its type has the field.

A plugin can also **check pages before they go live**: whether an article names the conditions of what it promises,
say, or whether its links to other websites still lead somewhere. Its card under **Plugins** says what it checks. When
you publish or submit changes, the check of the publish dialog asks it about the pages you changed. What it points
out, the dialog shows below the changes, and you may still publish. What it finds that holds a page keeps the changes
from going live: the dialog then names the plugin, the page with **Edit**, what is wrong and often **Read more**.
Change the page and publish again. While such a plugin does not answer, nothing it checks goes live; an administrator
can take away its right to check, and the changes go without it.

Most plugins work by themselves: what goes live, they hear of, and some work at times of their own (every night, say),
which their card names. If a page still looks old on the website a few minutes after publishing, empty its cache by
hand, or tell an administrator, who sees under **Plugins** whether a plugin did not take what went live.

## 14. Search engines and shared links

* **Description for search engines** (in the metadata, or in the page under **More ▾ → Page settings …**): what search
  results and shared links show below the title, about 160 characters. Without it Camus takes the short description or
  the introduction, shortened.
* **Hide from search engines**: the page stays reachable, but search engines leave it out, and so does the search of
  the site (see [The search page](#the-search-page)).
* **The image of a shared link** is the cover image of the page, cut to the format social networks show (1200 × 630),
  around its focal point; an image to be shown whole (**Show whole**), and an upright one without a focal point, is set
  into it on a blurred copy of itself.
* The **sitemap** and what search engines read in the head of a page Camus writes itself, the versions of a page in
  other languages included. The sitemap tells when each page last changed: when your change to it went live, also after
  an approval or at its scheduled time. For an article search engines also learn its date and its **Author**, and for
  every page the way to it from the home page.
* The editorial server itself, drafts and old releases never appear in a search engine.

## 15. Newsletter and e-mail subscriptions

Visitors can subscribe by e-mail to an event or article overview of the website. They then hear of what is new in it in
one of two ways:

* **Announcements:** an e-mail that names the new entries, with their titles as links, soon after they appear or once a
  week, as each subscriber chooses. For event and article overviews.
* **Newsletter:** each new article itself, whole, in an e-mail of its own, to every subscriber. For article overviews.

Camus sends these e-mails itself. This needs accounts for visitors on the server and the public address of the site,
both of which the administrator sets up. For thousands of subscribers, or for newsletters written apart from the
website, a newsletter service remains the better choice.

### Switching it on

Open the overview in the editor:

1. Switch on **Offer an e-mail subscription**.
2. For a newsletter, switch on **Send new articles whole (newsletter)** as well (article overviews only).
3. Fill in the **Footer of the e-mails**: who sends them, as the law asks, such as the name, the postal address and a
   link to the legal notice. It stands below every e-mail of the overview; web addresses in it become links.
4. Save and publish the overview: the subscription is offered only once it is live.

* Each language version of an overview is a subscription of its own: a translation has its own switches and its own
  subscribers.
* What the overview lists when it goes live with the subscription switched on counts as known: nobody gets the old
  entries, even when the first visitor subscribes weeks later. The same holds when you switch the subscription on again
  after a pause. What goes live after that is new, also for a visitor who subscribes in the meantime.
* Switch on the newsletter for an overview that has subscribers already, and from then on all of them get each new
  article whole, those who chose weekly too.

### How visitors subscribe

* An overview that offers the subscription links to it; how and where depends on the theme.
* The content element **E-mail subscription** puts a field for the address on any page (see
  [chapter 5](#5-content-elements)).
* A **Subscribe page** (a page type, under **New page**) holds the form with all of its texts: the introduction, the
  note below the form, the button, the e-mail to confirm, and what the page says once the subscription is confirmed or
  ended. It names one overview, or visitors choose among the overviews of its language. Overviews that offer a
  subscription link to it. A field left empty takes a text of Camus in the language of the page.

Visitors enter their e-mail address (and a name, if they like) and get an e-mail with a link; only that link subscribes
them, so nobody can subscribe somebody else. They choose how often: **Right away** or **Weekly**; a newsletter asks for
no rhythm. Visitors who are signed in with an account subscribe with one click, on the form or on their account page,
without a second e-mail, and switch between off, right away and weekly there. Every e-mail has a link that ends the
subscription with one click; many mail programs show a button of their own for it as well.

### Announcements of new entries

**Right away** gathers the new entries for about a quarter of an hour after they went live, then sends one e-mail with
all of them. **Weekly** sends one e-mail on Monday morning with everything new since the last one, without the events
that are over by then. The e-mails come as text and in the look of the website, with buttons for what to do and the
titles of the new entries as links; a theme can give them a frame of its own. Only entries everybody may see are
announced, and an entry taken offline before its e-mail went is not named.

### What the newsletter sends

Each new article goes to every subscriber in an e-mail of its own:

* the article as the website shows it, with its pictures and text; what mail programs do not show (a video, an embedded
  map, a form) becomes a link to the article;
* above it a link to the article on the website, below it the link to unsubscribe, why the visitor gets the e-mail, and
  the **Footer of the e-mails**;
* the title of the article and the name of the site as the subject;
* as HTML and as text, for mail programs that show no HTML.

The pictures are loaded from the website, not attached; many mail programs ask before they show them.

When it goes:

* About a quarter of an hour after the article went live, however it went live: published, approved or at its time. The
  administrator can change how long it waits.
* Several articles at once: each in an e-mail of its own, the oldest first.
* Only articles everybody may see: one for signed-in visitors or certain roles only is not sent.
* Taken offline within that quarter of an hour, the article goes to nobody.
* What you change after the e-mail went is not sent again. So read the article through before (see below).
* Camus sends at most 60 e-mails a minute, unless the server says otherwise: for 600 subscribers that takes about ten
  minutes.

### Before it goes out

* **Show as e-mail** in the editor of the article shows it as the subscribers will get it, from the page as it is saved
  (not from your draft). **Send a test to me** sends it to the e-mail address of your account, with “[Test]” in the
  subject.
* When you publish, the dialog names the articles that will be sent and to how many subscribers. **Publish** and
  **Schedule** (and publishing in an emergency) can be pressed only once you ticked **Yes, send it**. When you submit a
  request for approval, the dialog shows the same without the tick: submitting sends nothing. Whoever approves the
  request sees the articles in the dialog of the approval and ticks **Yes, send it** there.

### What became of an article

In the editor of an article in the folder of a newsletter, a line below its path says what became of it:

| The line says | What it means |
|---|---|
| it goes to its subscribers … after it went live | it is not live yet |
| it is live and goes to its subscribers shortly | it waits for its quarter of an hour |
| it is being sent to … addresses | the e-mails are going out now |
| it went to … addresses on … | it was sent; *the mail server refused …* counts addresses that do not exist or take no mail |
| the e-mail of the article cannot be made | the article cannot be shown as an e-mail, for the reason given; it waits and is tried again every minute, while the other articles go. Correct the article, or tell the administrator |
| it was not sent to all, it waited too long | the mail server took no e-mail for a week; whoever did not get it by then gets none |
| it is not sent (again), the overview knew it already | it was in the overview before the subscription was offered, it went live while the overview had no subscribers, or it went already |
| it has no subscribers yet | nobody gets it |

### Subscribers and the e-mails sent

Whoever has the role **Publisher** finds **E-mail subscriptions** below **Visitors** (see
[Accounts for visitors](#accounts-for-visitors)): the overviews of the site with subscribers, how many, how many of them
weekly, which new entries wait to be sent, and the last e-mails (for a newsletter, each article with the number of
subscribers it went to).

* **Subscribers** shows the addresses with the date they confirmed and whether weekly; **Remove** takes one off, say for
  somebody who asked you by phone.
* **Show the e-mail** shows the next e-mail of an overview you choose below the list, even before anybody subscribed:
  with the newest entries of the live site, for a newsletter with its newest article, as HTML and as text (the overview
  has to be published with its subscription switched on). **Send a test to me** sends it to you.
* When the e-mails cannot be sent, a yellow note above the list says so, with the error of the mail server; they wait
  and go out once it works again. Pass the note on to whoever runs the server: the mail settings are theirs.

Camus does not count who opens an e-mail or clicks in it. What visitors download from their account holds their
subscriptions, and deleting the account ends them.

## 16. Frequent questions

### I saved, but I see nothing on the website

Saved is not live yet. Your page is under **Changes**; publish it (or submit it and wait until somebody approves). If it
is published already, reload the page in the browser.

### Where is my draft?

Under **Drafts**. Drafts are yours alone; you do not see them with another account. A page somebody deleted loses its
drafts.

### “Publishing is refused”: a broken reference

A page refers to something that does not exist (or that you are deleting). The message names the page and the
reference, with a link for editing: correct the link, or publish the target page along with it.

### “Publishing is refused”: a check of a plugin

A plugin checks pages before they go live (see [Plugins](#plugins)), and it found something in one of yours that may
not go live like this. The message names the plugin, the page with **Edit**, what is wrong and often **Read more**:
change the page and publish again. If it says that the plugin did not answer, try again later, or ask an
administrator.

### I cannot delete a page or an image

Something still refers to it; the message names it. Change those pages first, or move instead of deleting.

### Somebody saved the page in the meantime

Then your draft is based on an older page. **Save** offers **Merge …**: your changes and theirs are put together, and
you choose only where you both changed the same. **Save my draft anyway** replaces the page with your draft; compare
first with the switch **Draft | Saved** or the history what the other person changed.

### An image shows “No description”

Give it an image description in its **Details**, or mark it **Only decoration** if it adds nothing to the text.

### An event does not appear in the list

It has no valid start, it is over (then it is in the archive), or it is not in the folder the list shows.

### An article is at the very bottom of the list

It has no date. Pages without a date come last in lists.

### The file cannot be uploaded

Its type is not allowed (Camus never takes web pages, scripts or programs), the file is too large, or the storage of the
site is full. The message says which.

### I deleted something I need

If it was live once, bring it back with **Restore** (see [Bringing back what was
deleted](#bringing-back-what-was-deleted)). What was never published is gone.

### Why can I not publish?

You lack the role publisher, or your site requires a four-eyes approval. Submit the changes; somebody else approves
them. When the dialog says that what you chose is to go live at a later time, it waits in a scheduled request (see
[Publishing at a time](#publishing-at-a-time)).

### The website is broken, what now?

Under **Releases**, **Make live** the last good release. Then correct things in the working tree at your leisure and
publish again.

## 17. Keyboard shortcuts

On a Mac, ⌘ instead of Ctrl. Characters without a key of their own, such as the no-break space (⌥ Option+Space on a
Mac): see [Special characters](#special-characters).

| Key | where | what |
|---|---|---|
| Ctrl+S | editor, in the page | save |
| Ctrl+B / Ctrl+I | running text | bold / italic |
| Ctrl+Shift+X / Ctrl+Shift+H / Ctrl+E | running text | struck through / highlighted / code |
| Ctrl+. / Ctrl+, | running text | superscript / subscript |
| Ctrl+K | running text | link |
| Enter / Backspace | block editor in the page | split a paragraph / join it with the one before |
| Shift+Enter | block editor in the page | a line break in a paragraph or a quote |
| Tab / Shift+Tab | list in the block editor | move the item in / out |
| arrow keys | handle of an element or a menu entry, focal point, part of an image | move |
| Escape | dialog, element held | close, let go |
| Tab / Shift+Tab | everywhere | to the next / the previous button or field; in a dialog round within it |
| Enter, arrow keys | a menu (**More**) | open it, go through its entries |
| arrow keys, Enter | the dialog that adds an element | from the search to the tiles and from tile to tile, add one |

### With the keyboard and a screen reader

The editorial UI and the editor in the page can be used with the keyboard alone and with a screen reader; they are made
to WCAG 2.1, level AA:

* **Skip to content:** the first press of Tab shows the link **Skip to content**; Enter jumps over the bar and the
  navigation into the view.
* **The focus** is always seen as a ring around the button or the field. Tab goes forward, Shift+Tab back.
* **A dialog** keeps the keyboard: Tab goes round within it, and the page behind it is out of reach, for the keyboard
  as for a screen reader. Escape closes it, and the focus goes back to the button that opened it.
* **Menus** such as **More** open with Enter; the arrow keys go through their entries, Escape closes them.
* **Names:** every button says what it does, also one that shows only an icon. A number on a button (the barriers of a
  page) is part of its name, so you can name the button as you see it to software that clicks at your voice.
* **Messages** of the interface, such as “Saved” or an error, are read out by screen readers as they appear.
* **Colors:** text stands out from its background by at least 4.5 to 1, in the light and the dark color scheme (**My
  account**); what is set aside, a user locked out say, is muted but readable.

Every view and every theme of Camus is checked by a program for what it can tell (names, contrast, the order of the
headings). If something still keeps you out, tell your administrator.

## 18. Terms

| Term | Meaning |
|---|---|
| **Working tree** | everything saved in the editorial UI; not live yet |
| **Workspace** | a part of a site that a group changes apart from the working tree until it publishes it |
| **Draft** | your changes to a page that are not saved yet; only you see them |
| **Task** | what somebody in the editorial team is to do, about a page, a file, a folder, a site or in general; never published |
| **Hint** | what Camus notices itself, such as an image without a description; gone once fixed, and it can become a task |
| **Release** | a fixed snapshot of the working tree, made by publishing; the live state is one of them |
| **Publish** | make a release and make it live |
| **Submit, approval** | with the four-eyes approval: propose a release that somebody else makes live |
| **Scheduled** | changes that go live by themselves at a time; until then every other publish leaves them out |
| **Reference** | a link to a page or file of the site (`ref:/…`) or of the library (`lib:/…`), which Camus knows and protects |
| **Site** | a website with its own addresses, pages and media; an editorial team can look after several |
| **Library** | files every site can use |
| **Theme** | the look of a site |
| **Extension** | brings a site further page types and elements, job offers for instance |
| **Content element** | a building block of a page: text, image, list, columns |
| **Search page** | the page of a site where visitors search it; with it every page has a search field |
| **E-mail subscription** | visitors who get an e-mail when an overview has new entries, right away or once a week |
| **Newsletter** | an article overview that sends each new article whole, by e-mail, to its subscribers |
| **Focal point** | the part of an image that stays in the picture when it is cut |
| **Original, translation** | a page and its version in another language |
| **Live state** | the release the website shows now |
