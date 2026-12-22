# Comments of the visitors: a concept

**English** · [Deutsch](COMMENTS.de.md)

> **Status: built, all three stages** (December 2026). [*Comments*](SITES.md#comments) in SITES.md says how it works
> now. This document keeps the concept: how the visitors of a site answer below its pages, with threads, moderation, a
> check by the AI service and an end after a time, kept like the entries of forms outside the releases; what the stages
> built do otherwise than first thought is said where it is.

## Contents

1. [Goal](#1-goal)
2. [What there is today](#2-what-there-is-today)
3. [Principles](#3-principles)
4. [Where comments are open](#4-where-comments-are-open)
5. [Who may comment](#5-who-may-comment)
6. [Writing a comment](#6-writing-a-comment)
7. [Moderation](#7-moderation)
8. [The check by the AI service](#8-the-check-by-the-ai-service)
9. [On the page](#9-on-the-page)
10. [Replies and e-mails](#10-replies-and-e-mails)
11. [What is kept, and for how long](#11-what-is-kept-and-for-how-long)
12. [The editorial UI and the API](#12-the-editorial-ui-and-the-api)
13. [What changes for the threat model](#13-what-changes-for-the-threat-model)
14. [Stages](#14-stages)
15. [What deliberately does not come](#15-what-deliberately-does-not-come)
16. [Decisions](#16-decisions)

## 1. Goal

A site whose pages invite an answer (a blog, a newspaper, an association that writes about what it does) lets its
readers answer below a page, without a service of others: no script of a comment service that follows the readers from
site to site, no account there, nothing loaded from elsewhere. What the readers write:

* **shows only as the site chose:** at once, once a moderator approved it, or at once for those whose comments were
  approved before;
* **is the site's to keep and to delete,** apart from the content: no part of a release and of no Git, as the entries of
  forms are not;
* **costs the pages no speed:** a page stays the same for everybody and is cached as before; the comments are put into
  it when it is served;
* **is checked by the AI service where the site wants it,** which finds spam and what breaks the house rules of the
  site, and tells the moderators why;
* **ends after a time,** when the talk about a page is over and only spam still comes.

## 2. What there is today

* **The forms of the visitors** (form pages, registering, subscriptions) and their protection against programs: a hidden
  field, a least time, a proof of work in the script of the form, limits per address of the network and per e-mail
  address, which every live server shares through `visitors.dir` (see [*Visitor accounts*](SITES.md#visitor-accounts)).
* **Entries outside the releases,** in `visitors.dir` (a folder or a bucket): kept for so many days, with an address
  confirmed by a link and a button (`confirm`), and handed to the plugins by the editorial server (see
  [*Forms*](SITES.md#forms)).
* **Visitor accounts** that sign in with a password, a passkey, links by e-mail or a service, register openly or wait
  for a publisher, and take their data along in an export.
* **E-mails to the editors** per kind, at once, once a day or not at all, through a queue that outlasts a restart; the
  dashboard with its cards.
* **The AI service,** which the editorial server alone reaches, through a plugin, for the functions a site names (`ai:`,
  see [AI.md](AI.md)).
* **Something put into a cached page when it is served:** the script of the statistics goes into a page after the cache
  and before its ETag is made (see [*Visitor statistics*](SITES.md#visitor-statistics)). The comments take the same way.
* **The import from WordPress,** which leaves the comments of the posts out, since Camus has none (see [*Coming from
  WordPress*](EDITORIAL.md#coming-from-wordpress)).

## 3. Principles

* **A page stays one for everybody.** What everybody sees, the comments that show, goes into the page when the live
  server serves it, and the page keeps its caching (a minute by default, `cache.max_age`). What depends on the visitor
  (who is signed in, the stamp of the form, their own comment that waits) comes by a request of the script of the
  comments that no cache keeps.
* **The live servers take, the editorial server decides.** A live server takes a comment and keeps it in the store of
  the visitors, as it keeps an entry; the AI service, the e-mails to the moderators and the plugins are the work of the
  editorial server, which alone reaches them. A site that shows comments at once (mode `none`) needs none of it for
  that.
* **What shows can be taken back,** and a moderator never changes the words of another: approve, refuse, delete, reply.
* **No address shows.** A comment shows a name and its text. The e-mail address of a guest and the account behind a name
  stay with the site; the network address not even there: it counts for the limits only, as a hash, for half an hour, as
  with the forms.
* **Plain text.** A comment is text in paragraphs; a web address becomes a link marked `rel="ugc nofollow"`; no HTML, no
  Markdown, no images.
* **For every kind of site.** A blog, a newspaper, an association or an authority switches on what it needs; nothing is
  made for one of them.

## 4. Where comments are open

Three levels, each narrowing the one above it:

* **The site** switches comments on in its definition (under **Sites**, *Comments*) and names the types whose pages take
  them, the articles of a blog, say. The settings of this concept are there:

  ```yaml
  # /site-store/blog.yaml
  comments:
    types: [article]               # the types whose pages take comments
    who: guests                    # guests with a confirmed address and accounts; accounts: only visitors signed in
    moderation: first              # all | first | none
    close_after: 60                # days after the date of the page; 0 or empty: never
    notify: [office@example.org]   # who hears of every comment that waits, besides the moderators
    rules: "Stay on topic and be kind; no advertising."   # the house rules, in the form and for the AI check
  ```

* **The page** says in its metadata *Comments* (`comments`, which articles have, and a type of its own where it names
  the field): empty, as the site says (open until `close_after`); `open`,
  open past `close_after` too; `closed`, the comments show and the form does not, with a line that says so; `off`,
  nothing shows. A page counts `close_after` from its date (`date`, which articles have); a page without a date stays
  open until an editor closes it.
* **The language version:** each translation of a page is a page of its own, with comments of its own; a thread in
  German does not show below the English version.

A protected page (see [*Protected pages*](SITES.md#protected-pages)) would show its comments only to those who may see
it, and only they would write; a page in a hidden part of the site the same. Stage 1 leaves them out: such a page takes
no comments.

## 5. Who may comment

* **Visitors with an account** of the site, signed in: their comment carries the name of the account (or a name they
  give once, where the account has none) and needs no confirmation.
* **Guests** (`who: guests`): with a name and an e-mail address. The comment of a guest counts only once the address
  confirms it: an e-mail with a link goes there, which leads to the page with a button, so that a program that opens
  every link of an e-mail confirms nothing, as with a form with `confirm`; the comment waits a day for it.
  With *Remember me in this browser* (a box, not ticked by default) the button leaves a sealed cookie
  (`camus_commenter`, a year, on the hosts of the site) that names the confirmed address: the next comment from that
  browser with that address needs no link. Whoever types the address of another gets no further than an e-mail to its
  owner.
* **Nobody without a confirmed address:** an anonymous comment would invite spam and let anybody write in the name of
  another.

The name of a guest is free text. So a reply of the editorial team, written in the editorial UI, carries a mark of the
site (*Editorial team*, as the theme shows it) that no form of the site can set.

## 6. Writing a comment

* **The form** is part of the block of the comments: a name and an address for a guest who is not remembered, the
  text, *Remember me in this browser*, *Tell me of replies by e-mail* (stage 2), the house rules above its button and a
  sentence with a link to the privacy policy of the site (later). Its script (`comments.js`) fetches its stamp when the
  page loads, works the proof of work when the comment is sent, and sends the comment to the page itself
  (`POST /posts/hello?comment`): nothing points at `/_camus`. Without JavaScript the comments can be read, not written,
  as registering needs JavaScript as well.
* **The protection of the forms:** the hidden field, three seconds at least, the proof of work, a stamp that goes once;
  per site 5 comments a quarter of an hour from one network address and 10 from one writer (an account or an address)
  at most, which bounds the e-mails to confirm as well. What looks like a program is answered as
  if taken and kept nowhere.
* **Limits:** a name of 80 letters, a text of 5,000 letters with 3 links at most (a comment with more waits for a
  moderator in every mode), a reply to a comment only; a page keeps at most 1,000 comments that wait and a site 10,000,
  beyond which a comment is refused with a note, so that a flood fills no disk; the form reads 16 KB of a request at
  most, as the other forms of the visitors.
* **The answer:** JSON, from which the script puts the new comment in its place: shown, or marked *Waits for approval*
  for its writer alone (the request of the script brings it), or a note to check the e-mail where the address has yet
  to confirm it.

## 7. Moderation

* **The modes** (`moderation`):
  * `all`: every comment waits until a moderator approves it.
  * `first`: a comment waits while its writer, the account or the confirmed address, has no approved comment on the site
    yet; after that their comments show at once.
  * `none`: every comment shows at once, and the moderators take back what does not belong.
* **The states:** `waiting`, `shown` and `refused`, the last with its reason (`spam` or `rules`); a refused comment is
  kept 30 days, so that the moderators can still change their mind, and its writer is not told. A deleted comment is
  gone at once; one with replies stays as *Deleted*, the replies below it.
* **Who moderates:** in stage 1 the publishers of the site and the administrators, since what visitors write is personal
  data, as the entries of forms are; in stage 2 also the role `moderator`, which moderates the comments of the sites it
  belongs to and does nothing else.
* **What they do:** approve, refuse (as spam or against the rules), delete, reply as the site, and put a writer on the
  block list of the site: an account or an address whose comments are refused at once, without a word to their writer.
  No moderator changes the words of a comment.
* **Reports** (stage 2): below every comment that shows, *Report* opens a short form (why, with the protection of the
  forms). A comment that three visitors reported goes back to `waiting` until a moderator decides, and the moderators
  hear of every report. It is the kind of notice the Digital Services Act of the EU asks hosting services to take
  (Article 16).

Stage 2 does so, and besides: the role `moderator` moderates on an open site and on a site with people of its own where
it is among them, and sees nothing else of the content; a report posts to the page as a comment does (`do=report`), not
to a path of its own; each visitor counts once per comment, by the account, the address remembered or the network
address, kept as a keyed hash; reports bear the limit of 5 a quarter of an hour from one network address; and a comment
that shows with reports has *Keep it*, which ends them as every decision does.

## 8. The check by the AI service

Stage 2. A site that names `comments` among the functions of the AI service (`ai: [comments]`) has the editorial server
give every new comment to the service, within twenty seconds of its coming in: its text, its name, the title of the page
and the house rules; never the address, the account or the network address.

* **The answer** is one of `fits`, `rules` (against the house rules) and `spam`, with a sentence why. Camus keeps it
  with the comment, and the moderators see it.
* **What follows from it** (`comments.check`): with `hint` (the default) a comment the model takes for spam is refused
  as spam, and everything else goes on as the mode says, with the answer beside it. With `decide`, besides, in the modes
  `all` and `first` a comment the model finds fitting shows without a moderator and one against the rules waits with the
  reason; in the mode `none` a comment the model finds against the rules or spam is taken back to `waiting`.
* **When the service fails** (no answer, or an answer of another kind), nothing changes: a comment that waits goes on
  waiting, so a failure never shows a comment.
* **A comment is the input of the model,** so its text can try to talk the model into `fits`. That is why `hint` is the
  default, and why `decide` means that the site accepts that a clever text may show until a moderator or a report takes
  it back.

Stage 2 does so, with these differences: the server looks for new comments every 15 seconds; the service gets the
address of the page in place of its title, framed with the rest by a mark the comment cannot know; a comment it takes
for spam is refused in every mode, `none` too, as decided by the AI service (`ai:check`), which a moderator undoes;
`check` without `ai: [comments]` is refused when the site is read, so that a site never seems to be checked when it is
not; the checks of a site count against the daily limit of the service as the requests of one person
(`comments@<site>`), so that a flood of comments costs no more than that; and neither a comment a person decided about
nor one visitors reported is changed by an answer that comes later.

A plugin can check comments as well (stage 3): it hears of each with the event `camus.comment.posted` and answers
`spam`, `fits` or nothing, as a check of a plugin decides about a release (see [*Checks before a
release*](PLUGINS.md#checks-before-a-release)); a service such as Akismet becomes a plugin of its own, and the core
names none.

Stage 3 does so, with these differences: the plugin needs the right `comments`, and hears with `camus.comment.decided`
of every decision made on the editorial server as well, by a person or a plugin (what the AI service decided comes with
the new comment, which it checks first); it hears of a new comment when the people who moderate do, and they wait for it
up to ten minutes after the editorial server started, while it has not told its manifest; a plugin answers in its own
time, so that a comment it refuses may already be in their e-mail. `spam` refuses the comment as decided by the plugin
(`plugin:<name>`) under the same rules as the AI service, `fits` is a hint beside it; each plugin's answer is kept once,
at most ten for a comment. The event carries neither the address nor the account of the writer, only whether a guest, an
account or the site wrote it.

## 9. On the page

* **The theme** puts the block where the comments go: `{{.Env.Comments}}` in the template of a page (the built-in theme
  and the themes that come with Camus put it into the views of articles, pages and events, of episodes and of the pages
  of a manual). Camus makes the block itself, with the classes `comments`, `comment`, `comment-reply`, `comment-site`
  and `comment-form`, which the styles of a theme dress; a template `comments.gohtml` of a theme's own is left for
  later.
* **In the release** the block holds the form and an empty place for the list. The live server puts in the comments that
  show when it serves the page, after its cache, as it puts in the script of the statistics, and before the ETag is made
  of the page, so that a page whose comments changed gets a new ETag. Each live server keeps the comments of a page it
  read for a minute (and forgets them at once where it changed them itself); that the editorial server tells it through
  the live notices (see [*Live servers hear of every release*](OPERATIONS.md#live-servers-hear-of-every-release)) is
  left for later. Since browsers and CDNs keep a page for a minute too, an approved comment shows within two minutes at
  most.
* **The order:** the oldest first, every reply below its comment. Beyond 100 comments the page shows the newest 100 with
  their replies, and a link *Earlier comments* (`?comments=2`), which is made for its request.
* **Their number** (later): the JSON of a page, the query of the pages (`/-/pages.json`) and the data for search engines
  (`commentCount` of the article) give the number of comments that show; the comments themselves are neither in the JSON
  of the page nor in the full-text search. Built in stage 3: `/-/comments.json?page=…&part=…` gives a frontend of its
  own the comments as the block shows them, by parts of 100 threads, without the addresses of the writers, to any
  origin.
* **The editorial server** would show the comments in the preview of a page as the live server does, and mark those
  that wait for the people who moderate; stage 1 says in the preview that comments are written on the live site.

## 10. Replies and e-mails

* **Replies** go one level deep: a reply belongs to a comment, and a reply to a reply goes to the same comment,
  beginning with the name it answers. The editorial team replies from the editorial UI, with the mark of the site.
* **To the moderators:** a new kind of the e-mails to the editors, *Comments that wait*, which each person gets at once,
  once a day or not at all, as the others; a card *Comments that wait* on the dashboard; and the addresses of `notify`
  hear of every comment that waits.
* **To the writers** (stage 2): with *Tell me of replies by e-mail* a reply to their comment comes by e-mail, to a
  confirmed address alone, with a link to stop it. Built so: once per reply, when it shows, also for a reply of the
  editorial team; a reply to a reply tells the writer of the reply it answers, and nobody hears of their own reply.
* **Deleting one's own:** every e-mail of the comments carries a sealed link that deletes the comment it is about (for a
  year); a visitor with an account deletes theirs on the page as well.

## 11. What is kept, and for how long

* **With a comment:** its page and language, the time, the name, the text, the account or the confirmed address, the
  state with who decided it and when, the answer of the AI check, and its replies. Not the network address, not the
  browser.
* **How long:** a comment that shows as long as its page; a refused one 30 days; one whose address has yet to confirm it
  a day. Comments go with their page when the trash lets the page go, and come back with it out of the trash; when a
  page moves, the editorial server moves its comments along.
* **The rights of the visitors:** the export of an account holds its comments; an account deleted takes its comments
  along (a comment with replies stays as *Deleted*, the replies below it); a guest deletes a comment by the link of its
  e-mail; and the moderators find every comment of an address or an account and delete them together, on a request by
  e-mail, say.
* **Files:** `<dir>/sites/<site>/comments/<hash of the address of the page>/` holds `page.json` (the address and the
  language), `shown.json` (what the page shows, in one object, so that a live server reads one object for a page and a
  minute at most; written under the lock of the page by whoever changes it), `items/<time>-<random>.json` and `pending/`
  (the comments of guests that wait for their address); markers in `comments-waiting/`, `comments-refused/`,
  `comments-reported/`, `comments-events/` and `comments-reports/` find the comments that wait, were refused, are
  reported, and the new comments and reports still to be told of, without reading every page;
  `comments-writers/` keeps the writers with an approved comment, and `comments-blocked.json` is the block list. In a
  bucket as well (see [*Object storage*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage)); the
  store is an interface, so a database can take its place.

## 12. The editorial UI and the API

* **The view *Comments*** (for the people who moderate, the site of the top bar): *Waiting* (the oldest first, with the
  answer of the AI check and the reports), *Shown*, *Refused*; each comment with its page, its writer (the name, and for
  the moderators the address or the account), its text and *Approve*, *Refuse*, *Delete*, *Reply* and *Block*, several
  at once too and filters by page and by writer (later: the API filters by page and writer already).
* **The editor of a page:** the number of its comments and of those that wait, with a link to them (later), and the
  setting `comments` among the metadata.
* **API of the editorial server:** `GET /_camus/api/sites/{site}/comments?state=waiting&page=…&by=…`,
  `PATCH …/comments/{id}` (`{"page", "state", "reason"}`), `DELETE …/comments/{id}?page=…`,
  `POST …/comments/{id}/replies` and `GET|PUT …/comments/blocked`; the tools `list_comments` and `moderate_comment` of
  the MCP server, for agents with the right (stage 2). Built as `list_visitor_comments` and `moderate_visitor_comment`,
  apart from the comments on tasks, and without the addresses of the writers, which an agent does not need to decide.
* **The functions of the live servers,** below the path of the functions of the site (`/-/`, see [*The functions for
  visitors*](SETUP.md#sites)): `GET /-/comments/state?page=…&lang=…` (`private, no-store`: the stamp, who is signed in
  or remembered, the writer's own comments that wait), `GET /-/comments/comments.js` (the script of the form) and
  `POST /-/comments/report` (stage 2); a comment itself posts to its page. Built so that a report posts to the page as
  well (`do=report`), and so does the button of the link that stops the e-mails of replies (`do=stop`).
* **Statistics** (stage 2): every comment taken counts as the event `comment`, which a goal can name.
* **Import** (stage 3): the import from WordPress takes the approved comments of the posts along, with their replies,
  names, times and addresses, so that their writers can still delete them. Built so: from an export file alone (the REST
  API of WordPress does not tell the addresses), for the posts and pages the import writes, where the site takes
  comments on their type; threads of any depth become threads of one level, and pingbacks and trackbacks stay behind.
  Where whoever imports them moderates the comments of the site, they show as decided by the import (`import`), the
  writers with an address count as approved, and nobody hears of them. An export says what its sender likes: an import
  by anybody else (an editor who does not publish) brings them in as waiting comments, which the people who moderate
  hear of and decide about as they do about new ones, and approves no writer; its report counts them
  (`comments_waiting`).

## 13. What changes for the threat model

With stage 1, [THREATS.md](THREATS.md) has gained:

* **Anyone on the internet** writes text that other visitors read: it shows escaped, as plain text, its links marked
  `ugc nofollow`, and only as the mode of the site says.
* **A comment sets off e-mails only to a confirmed address,** with the texts of the site, which keeps the boundary that
  what a visitor writes goes to others only where the site chose them.
* **The mark of the site** on a reply is set by the editorial server alone; the names of guests are free text.
* **The page carries nothing of one visitor;** what does is answered `private, no-store`.
* **The AI check** reads text a stranger wrote: what the model answers is a proposal (`hint`), or a risk the site took
  (`decide`).
* **The store stays bounded:** comments that wait per page and site, refused ones for 30 days.
* **The people who moderate** see the addresses of guests: publishers now, the role `moderator` from stage 2.

Stage 3 adds: a plugin with the right `comments` reads the comments of the sites that use it, with the names of their
writers, and refuses those it takes for spam; `/-/comments.json` gives anyone what the pages show already.

## 14. Stages

1. **Comments** (built): sites, types and pages; guests with a confirmed address and accounts; replies one level deep;
   the modes `all`, `first` and `none`; the end after a time; the block in the themes, put in after the cache; the
   view *Comments* for publishers, with approve, refuse, delete, reply as the site and the block list; the e-mails to
   the moderators and the card of the dashboard; the limits and the protection; what is kept, the export and deleting by
   link; the documents, the handbook and the threat model.
2. **Moderation with help** (built): the AI check (`ai: [comments]`, `hint` and `decide`); the reports of the visitors
   and the list *Reported*; e-mails of replies to the writers; the role `moderator`; the tools of the MCP server; the
   event of the statistics.
3. **Beyond** (built): the plugins (the events `camus.comment.*` and a check of comments by a plugin);
   `/-/comments.json` for frontends of their own; the comments of WordPress in the import.

Stage 1 is of use alone, for a site that moderates by hand. Left for later from it: the number of the comments in the
JSON of a page, the query of the pages and the data for search engines; their number in the editor of a page; the
comments in the preview; the live notices of changed comments; filters and several comments at once in the view; the
link to the privacy policy in the form; a template of the block of a theme's own; comments on protected pages. Stage 2
leaves for later: the reason of a report beyond the three kinds, a word to the reporter on what became of it, and the
check of comments that came in before a site asked for it. Stage 3 leaves for later: the events of what changes on the
live servers (reports, a writer deleting their own comment), the comments of the REST API of WordPress and of other
systems, and the comments of a page an earlier import wrote.

## 15. What deliberately does not come

* **A comment service of others** (Disqus and the like) or its script: this is what replaces them.
* **Pictures of the writers from a service** such as Gravatar: each view of a page would tell the service who reads it.
* **Votes, reactions and an order by them:** they invite programs to vote, and need a memory of who voted.
* **HTML, Markdown and images** in a comment.
* **Editing a comment once it shows,** by its writer or a moderator: the edit would show words nobody approved, or words
  its writer never wrote. Deleting stays.
* **Anonymous comments,** without a confirmed address or an account.
* **Comments in a release** or in Git, and a list that changes by itself while the page is open.

## 16. Decisions

Taken as this concept proposed them, on December 17, 2026, before stage 1 was built:

* **Who comments where the site says nothing:** guests with a confirmed address and accounts (`guests`); `accounts`
  for accounts alone.
* **The mode where the site says nothing:** `all`, so that nothing shows before somebody saw it.
* **Who moderates in stage 1:** the publishers of the site and the administrators; the role `moderator` comes in
  stage 2.
* **One thread per language version** of a page.
* **Comments in the full-text search:** not.
* **Remembering a guest:** with a box not ticked by default.
* **Reports** (stage 2): three take a comment back.
* **The end:** counted from the date of the page.
