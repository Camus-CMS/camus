# The sites and their visitors

**English** · [Deutsch](SITES.de.md)

What the live sites give their visitors, and how it is set up: protected pages, accounts of visitors, e-mail
subscriptions, forms, comments, events, the search, the visitor statistics, what search engines and social networks
get, feeds and podcasts. How the sites themselves are defined, [SETUP.md](SETUP.md) says.

## Protected pages
Who may see a page or a file **on the live site** is part of its metadata: each site has its own, and a publisher sets
it in the editorial UI. Under **Content**, *Who may see it* sets it for the folder shown (in the root: for the whole
site) and lists the protected areas of the site; the form of a page has a section *Who may see it*, the details of a
file under **Media** too. In the files it is the field `access`:

```yaml
# /sites/demo/internal/_meta/_folder.yaml: the folder /internal and everything in it, for everybody signed in
access: [authenticated]

# /sites/demo/internal/notices.yaml: one page in it for everybody
type: page
title: Notice board
meta: {access: [public]}

# /sites/demo/internal/management/_meta/_folder.yaml: only who has the role management or finance
access: [management, finance]
```

* **What it says:** `public` (everybody, also without signing in), `authenticated` (everybody signed in) or roles
  (whoever has one of them; `admin` has every role). `public` and `authenticated` stand alone. A page carries it in
  `meta.access`, a file in its metadata (`_meta/<name>.yaml`), a folder in `_meta/_folder.yaml`, the whole site in
  `meta.access` of `_site.yaml`.
* **The nearest setting decides:** that of the page or file itself, otherwise that of the nearest folder above it, up to
  the site. So a folder can be protected with one page in it for everybody (as above), or a part of it for fewer people.
  A folder's setting covers every address below it, also those that do not exist: who may not see the folder learns
  nothing of what is in it (no `404`).
* **Every view of a page:** the setting of `/internal/plan` covers `/internal/plan.json`, `.html`, `.ics` and `.rss`
  too. A translation is protected like its original as well (and may be protected more on its own); making a translation
  does not copy the setting.
* **Who is asked:** a visitor who is not signed in gets `401` (a browser the way to the login, where there is one), one
  who is signed in without the right role `403`. On the live server visitors sign in with an account of the site (see
  *Visitor accounts*) or through a gateway in front of it (header mode, `authz.user_header`); the built-in login serves
  the editorial and the audit server.
* **Only on the live server.** The editorial server shows every page to its editors (role `editor`), the audit server to
  its auditors (`auditor`).
* **Only a publisher changes it** (and an administrator): the editorial server refuses a change of `access` from anybody
  else (`403`, also through YAML or the API). Moving or copying a page or a file to where more people may see it is
  refused to an editor; a publisher is told. *Changes*, the check before publishing and the changes of an approval name
  every address whose access changes, what becomes visible to more people first.
* **A setting that cannot be read** (no list, `*`, a role name with a comma) is refused when it is saved. One that comes
  in another way (a file edited outside) keeps what it is about from everybody but administrators until it is mended;
  the dialog *Who may see it* names it.
* The **sitemap** leaves out every page that anonymous visitors may not see. The **library** has no protected areas:
  what is in it is there for every site.
* **Lists show what the visitor may see,** as the search does: an article overview and the element *article list*, an
  event list, their feeds (`.rss`), calendars (`.ics`) and `.json`, the query of the pages (`/-/pages.json`, see
  [API.md](API.md#querying-the-pages-of-a-site)), and in templates `Children`, `Articles`, `ArticlesBelow`,
  `ArticlePage`, `ChildrenOfType` and `Events` leave out the pages the visitor may not open, before a limit counts.
  Whoever has signed in finds there the protected pages they may see; such a public page is then sent to them with
  `Cache-Control: private, no-store`, and the cache of the server keeps what visitors who signed in get apart, once per
  set of roles. Behind a CDN that keeps public pages without regard to the session cookie, visitors who signed in get
  the lists of those who did not: let requests with a session cookie pass it.
* **The navigation stays as it is:** it, a reference to a page and the pages above one (`Parent`, `Ancestors`) name a
  protected page to everybody, so that a site can link its protected area; a visitor who may not open it is sent to the
  login.

## Visitor accounts
The visitors of a live site can have accounts of their own, apart from those of the editorial UI: a publisher invites
them per site, or they register on the site where it lets them; they sign in on the site itself and see the protected
pages their roles open (see *Protected pages*). Nothing is added: the accounts are files in a directory the editorial
and the live servers share, the e-mails go through any SMTP server.

```yaml
visitors:
  dir: /visitors              # the same for the editorial and the live servers (Kubernetes: a volume both write)
  # session_ttl: 168h         # how long a sign-in lasts (7 days)
  # cookie_secure: auto       # auto | always | never
mail:
  from: "Example <noreply@example.org>"
  smtp: {host: smtp.example.org, port: 587, tls: starttls, username: camus, password_file: /run/secrets/smtp-password}   # or password_env
```

* **Invitation:** under **Visitors** (role `publisher`; the site chosen in the top bar) a publisher enters an e-mail
  address, a name if they like, and roles: those the settings of access of the site name are offered, others can be
  typed for pages that are to ask for them later. The visitor gets an e-mail with a link to the account page of the site
  (see below) on its public address (`base_url`, which an invitation requires; never the host a request came by),
  chooses a password there, creates a passkey (see *Passkeys*) or goes on without either (see *Links by e-mail*), and is
  signed in. The link holds for 7 days and once; *Invite again* sends a new one and ends the old. API:
  `GET|POST /_camus/api/sites/{site}/visitors`, `PATCH|DELETE /_camus/api/sites/{site}/visitors/{id}`
  (`{"name", "roles", "disabled"}`), `POST /_camus/api/sites/{site}/visitors/{id}/invitation`.
* **Registering** (per site, in its definition, under **Sites**): `registration: open` lets visitors register on the
  account page (`?register`) and sign in at once, `registration: approval` lets them register and wait for a publisher;
  without it, only invitations. `registration_notify: [office@example.org]` names addresses that hear of every new
  account (or of every one that waits). The form asks for an address and, if they like, a name; the e-mail links to the
  account page on `base_url` (which registering requires), valid for 24 hours and once. The account comes into being
  only there, with the password, with a passkey or with neither (see *Passkeys*, *Links by e-mail*): an address that
  never confirms leaves nothing behind. An address that has an account gets an e-mail saying so, with a link to sign in,
  and the form answers the same either way. A registered account starts without roles: it sees what is open to everybody
  signed in. Under **Visitors** an account that waits comes first: *Approve* gives it roles and tells the visitor by
  e-mail, *Reject* deletes it without a word; signing in before says so only to who knows the password. API:
  `POST /_camus/api/sites/{site}/visitors/{id}/approval` (`{"roles"}`); the list says `"registration"` and
  `"state": "pending"`.
* **Signing in through a service** such as Google, Microsoft or the Keycloak of an association, besides the password:
  the services are written in `visitors.providers` as those of the editorial accounts (`authz.providers`, see [*Signing
  in through Google, Keycloak and others*](SETUP.md#signing-in-through-google-keycloak-and-others)), and a site offers
  those its definition names (`sign_in: [google]`, under **Sites**: *Visitors also sign in with*). The account page then
  shows *Sign in with Google* above the password, and *Register with Google* where the site takes registrations. The
  person the service signs in comes to the account that signs in as them; else to the account of their address, where
  the service confirms it (`email_verified`), which signs in as them from now on (an invitation not yet taken up is
  taken up so); else to a new account without roles, signed in at once (`registration: open`) or waiting for a publisher
  (`approval`); a site of invitations only makes none. The address only ever makes the link: afterwards the ID the
  service gives the person counts, so a changed or reassigned address takes over no account. Roles and groups never come
  from the service, so `groups` and `accounts` are refused here. The account shows the services it signs in through, and
  ends one after the password; an account without a password (made by a service) changes its address, ends a service or
  is deleted only within 10 minutes of a sign-in through the service, never ends its last way in, and gets a password
  through the link of *Forgot your password?*. The endpoints lie on every host of the site,
  `/-/account/auth/<name>/start` and `…/callback`: the service has to know the callback of every host as a redirect URI
  (`https://www.example.org/-/account/auth/google/callback`; below the path of the functions of the site, see [*The
  functions for visitors*](SETUP.md#sites)). Under **Visitors** the list names the services of each account; the export
  of the account holds them too.
* **A service that does not confirm the address** (Microsoft Entra ID sends no `email_verified`) still signs people in,
  in two ways. Where the person has no account of the service yet, the sign-in sends a link to the address the service
  gave (`?through=`, valid for 30 minutes and once) and the account page says that it is on its way; its button then
  goes on as if the service had confirmed the address (it takes up the invitation, links the account of the address or
  registers). The link holds only in the browser that signed in, which keeps a random value whose hash the link carries
  (cookie `camus_visitor_through`): whoever gives a service somebody else's address gets a link they never see, and the
  owner of the address who opens it elsewhere finishes nothing. The answer is the same whether an account waits or not,
  and the links are throttled as *Forgot your password?* is. And an account connects a service itself: the account page
  offers *Connect Microsoft* for every service of the site it does not sign in through yet, after the password (an
  account without one: within 10 minutes of a fresh sign-in), and then leads on to the service (*Continue to Microsoft*:
  a link, since the forms of an account page go to the site alone); the next sign-in through the service in that
  browser, within 10 minutes, links the person to the account, whatever address the service gives, or none. A person the
  service signs in to another account already is refused (*taken*). Both need no setting.

  ```yaml
  visitors:
    dir: /visitors
    providers:
      - {name: google, type: google, client_id: 1234-abc.apps.googleusercontent.com, client_secret_env: CAMUS_VISITOR_GOOGLE_SECRET}
      - name: microsoft
        type: oidc
        title: Microsoft
        issuer: https://login.microsoftonline.com/<tenant>/v2.0
        client_id: 00000000-0000-0000-0000-000000000000
        client_secret_file: /run/secrets/visitor-microsoft
  ```
* **Passkeys:** a visitor signs in with a passkey alone, without address and password: the phone, the computer, the
  password manager or a security key keeps a key for the host of the site and asks for the fingerprint, the face or the
  PIN before it signs with it (WebAuthn, the same checks as the passkeys of the editorial accounts, see [*Second factor
  and passkeys*](SETUP.md#second-factor-and-passkeys); no attestation). The account adds its passkeys on the account
  page under *Passkeys*, with a name, after the password (an account without one: within 10 minutes of a sign-in with a
  link, through a service or with a passkey), at most 10, and removes them there too, never its last way in. The pages
  of the links of an invitation and of a registration offer *Create a passkey* besides the password: the account starts
  with that passkey alone (named *Passkey*) and is signed in, the one of a registration under an ID the page picks in
  advance, since the passkey names its account by it; where the site approves registrations first, the passkey signs in
  once the account is approved. The form to sign in has the button *Sign in with a passkey* below the password, and the
  address field offers the passkeys of the browser in its autofill (`autocomplete="username webauthn"`); an account
  whose sign-in is older than 10 minutes and has no password signs in anew with *Sign in again with a passkey*. A
  passkey names its account by the ID of the account, which says nothing about the person, and is bound to the host it
  was made on: a site with several hosts needs one per host (except the hosts of its languages, see [*A language on
  hosts of its own*](SETUP.md#content-in-several-languages)). It needs no setting and is offered on every site with
  accounts, shown only where the browser can use passkeys (and only on a secure address: HTTPS, or `localhost` while
  trying it out). The page carries the challenge of the ceremony, sealed with the `secret.key` of `visitors.dir`, for 30
  minutes, and each counts once on every live server (the stamps of `throttle/`); wrong answers are throttled per
  address of the network. A sign-in with a passkey counts as fresh, as one through a service does. The script lies in
  the account page (on the page of the server it is `/-/account/passkey.js`); the preview shows no passkeys. The
  passkeys lie in the file of the account (ID, public key, host, counter, synced or not); the export names them with
  their name, host and dates, under **Visitors** the list says how many an account has. Lost the device? A link by
  e-mail still signs in.
* **Links by e-mail:** below the form to sign in, *Sign in with a link by e-mail instead* (`?link`) asks for the address
  of the account and sends a link to the account page that signs the account in, valid for 15 minutes and once on every
  live server (the stamps of `throttle/`), and leads on to the page the visitor came from (`next`). The link shows a
  button that signs in, not the sign-in itself: programs that check the links of e-mails open them before the visitor
  does. The answer is the same for every address, and the form is throttled as *Forgot your password?* is. A link holds
  while the account keeps its epoch: a new password, a lock or a sign-out on every device ends it. An invitation and a
  registration offer *Go on without a password* below the password: such an account signs in by links (and with the
  passkeys and services it adds), as every account does once it signed in with a link. A sign-in with a link counts as
  fresh, as one through a service does: an account without a password changes its address, adds a passkey or is deleted
  within 10 minutes of it, and asks for a link on the account page to sign in anew. It needs no setting and is offered
  on every site with accounts. Under **Visitors** the list says *signs in with links by e-mail*; the export says
  `"links": true`.
* **Helping visitors in:** under **Visitors**, *Sign-in* shows how an account signs in (password, links by e-mail, its
  passkeys with when they were added and last used, the services it is connected to) and lets a publisher take a passkey
  away, whose device is lost, or a service, where the visitor connected the wrong person at it (another Microsoft
  account, say). Every session of the account ends with it, and every link sent to it (its epoch rises): whoever signed
  in that way is out within seconds. Unlike on the account page, the last way may go too: the account then counts as
  invited again, and *Invite again* lets the visitor choose how to sign in; a link by e-mail from the form to sign in
  works all the same. The server log says which way went, and who took it. API:
  `DELETE /_camus/api/sites/{site}/visitors/{id}/passkeys/{passkey}`,
  `DELETE /_camus/api/sites/{site}/visitors/{id}/services/{name}` (404 where the account does not sign in that way); the
  list gives each passkey (`passkeys`: `id`, `name`, `synced`, `created`, `last_used`).
* **Against bots,** without a service of others (no reCAPTCHA, nothing loaded from elsewhere): a field people do not see
  (a program fills it), at least 3 seconds between showing the form and sending it, and a proof of work: the script of
  the form (in the page, so registering needs JavaScript) finds a number for which the SHA-256 of the form's sealed
  stamp and the number begins with 16 zero bits, some 65,000 tries, well under a second, while the visitor types. A
  stamp holds an hour and goes once (per live server). A form that fails is answered as if it had been taken, and
  nothing is sent. Per address of the network at most 5 registrations a quarter of an hour, per e-mail address at most
  10 e-mails.
* **The account page** (type **Account page**, `account`) is where visitors sign in and keep their account, in the look
  of the site and with its texts. To whoever is not signed in it shows the sign-in, with links to *Forgot your
  password?* (`?forgot`), to a link by e-mail (`?link`) and to registering (`?register`, where the site takes
  registrations); to whoever is signed in the account: the name; the address, which changes once the link sent to the
  new one is opened (valid an hour; the old address is told); the e-mail subscriptions (see below); the passkeys; the
  password (the other devices are signed out); the data the site keeps, as a JSON file (`?export`, without the hash of
  the password); deleting the account. A new address, a new password and deleting ask for the password, throttled like
  the sign-in. The page holds the introductions: above the sign-in, above the account (`{email}`), above registering,
  once registered, and above *Forgot your password?*; an empty field says what the language of the page says. Every form
  posts to the page itself (with a field `do`), and the links of the e-mails lead there (`?welcome=…`, `?reset=…`,
  `?confirm=…`, `?verify=…`, `?enter=…`), to the page in the language of the site: nothing points at `/_camus`. The page
  is made for each request: neither cached nor kept by browsers, and it gives no referrer away. A theme shows it with
  `{{.Env.Account}}` below the title; the built-in theme, Aurora and Stage have a template for it. A site may have one
  account page per language. A site without one has the forms of the server, `/-/account/` (with the same queries,
  without JavaScript but for the proof of work and the passkeys, and with a strict CSP), which sends a browser on to the
  account page where the site has one.
* **Signing in on the site:** a protected page sends a browser that is not signed in to the account page (of the
  language of the page, `?next=…`), and back once it is. *Forgot your password?* sends a link for a new password, valid
  for an hour, to an address with an account; the answer is the same for every address. The e-mails and the pages of
  their links are in the language of the site, those asked for on the hosts of a language with hosts of its own in that
  language (German or English so far; any other gets English).
* **On the other servers:** the editorial server shows the account page on the hosts of the sites as the live server
  does; its forms work there for its people (behind its sign-in). Its preview shows the forms without a field for the
  password, and sends what is typed on to the host through `/_camus/open/{site}/…`. The audit server shows no forms.
* **For themes:** a link to the account page signs in and opens the account, one to the page with `?register` registers
  (where the site lets visitors); signing out is a form,
  `<form method="post" action="/konto"><input type="hidden" name="do" value="logout"><button>Sign out</button></form>`,
  and the view `.json` of the page (`GET /konto.json`; `/index.json` for an account page at `/`) says who is signed in
  (`{"signed_in", "name", "roles", "account", "register"}`, `register` only where the site takes registrations), for a
  script that shows it in the corner of a page. Without an account page the same holds for `/-/account/` and
  `GET /-/account/info`.
* **Roles** are names on the account, the ones `access` names. A visitor never gets one of the editorial server
  (`editor`, `publisher`, `auditor`, `admin`): they are refused, and ignored should one be in a file. **An account
  belongs to one site:** the same address may have an account on another site, with a password of its own, and a session
  of one site opens nothing on another.
* **Changes reach the live servers within 5 seconds,** for so long each keeps an account it read. Locking an account, a
  new password and signing out raise its "epoch" and end every session of it, on every device.
* **Security:** passwords as with the built-in login (argon2id, the same rules, the same hash slots). The sign-in is
  throttled like it: per pair of address and account, per address, and per account for browsers in which it has not
  signed in before (device cookie `camus_visitor_device`, only for the account page); an unknown address and a wrong
  password get the same answer and take equally long. *Forgot your password?* and the links to sign in each take at most
  5 requests per address in 15 minutes and send at most 10 e-mails to an address. The forms of the accounts and of the
  subscriptions read at most 16 KB of a request, and nothing of the body of a GET, before anything looks at it (a form
  page takes its files, see *Forms*); the editorial server finds what a site offers its visitors, which reads every page
  of the site, only for its people, once they are signed in. The session is an encrypted cookie `camus_visitor`
  (AES-256-GCM, `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS), sealed with the `secret.key` of `visitors.dir`, which
  nothing else uses; the links of the e-mails are sealed with it as well. The live servers share the counters through
  `visitors.dir`, below `throttle/` (an object for each counted pair, address and account, named by a hash of it), so
  the limits hold for all of them together, however many replicas run (see [*As many live servers as the load asks
  for*](OPERATIONS.md#as-many-live-servers-as-the-load-asks-for)); while the store cannot be reached, each server counts
  in its own memory. The used stamps of the form to register lie there too: a form one live server took, the others
  refuse. The server log names what visitors do (a sign-in, a registration, a subscription, a form that looks automated)
  with the site and the account, never with their IP address: only the counters use it, as a hash, for half an hour at
  most.
* **Files:** `<dir>/sites/<site>/accounts/<id>.json`, with `emails/` as index of the addresses and `identities/` of the
  people at the services they sign in through; every write is atomic and an address (a person at a service) is taken
  only once (`O_EXCL`, in a bucket a conditional write), so two servers inviting the same address at once make one
  account. `visitors.dir` can be a bucket (see [*Object storage (S3, Azure Blob Storage, Google Cloud
  Storage)*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage)). The store is an interface: a
  database can take its place.
* **Without `mail.smtp`** the e-mails go to the log, their links included: right on your own machine, never in
  production. Logins, locks and invitations are in the server log (site, account, address; never passwords).
* **With `mail.smtp`** a `username` needs its password from `password_file` or `password_env`; without one the server
  does not start (it would sign in with an empty password). An e-mail the mail server does not take stands in the server
  log at WARN with its kind, its address and the answer of the server (such as
  `sign-in: 535 Authentication Credentials Invalid`; never the password or the text); the editorial UI only says that it
  could not be sent.

## E-mail subscriptions
Visitors can subscribe to an event or article overview with their e-mail address, without an account, and get an e-mail
when new entries appear in it: the upcoming concerts of a club, the new posts of a blog. It needs `visitors.dir` (the
subscriptions lie there, beside the accounts), `mail` and the public address of the site (`base_url`). An article
overview can be a newsletter, which sends its new articles whole. For thousands of subscribers, or newsletters written
by hand apart from the site, a newsletter service remains the better choice; this is for the few hundred interested
people of a site.

```yaml
visitors:
  dir: /visitors
  # announce_delay: 15m       # new entries are gathered this long, then go out in one e-mail
mail:
  from: "Example <noreply@example.org>"
  # per_minute: 60            # announcements at most per minute
```

* **Offering it:** an overview offers the subscription when its field **Offer an e-mail subscription**
  (`fields.subscribe: true`) is on and everybody may see it; each language version of an overview is a subscription of
  its own. The overview of the built-in theme then links to where it is subscribed to; a theme does the same with
  `{{with .Env.SubscribeTo .Model}}<a href="{{.Link}}">…{{end}}` (`SubscribeTo` is nil where the overview offers none;
  `.Action` and `.List` are for a form with the method get, a field `list` and, if it likes, a field `email`). The
  content element **E-mail subscription** puts the field for the address on any page.
* **The subscribe page** (type **Subscribe page**, `subscribe`) is where it is subscribed to, in the look of the site
  and with its texts: it names an overview (**Overview**, `fields.list: ref:/events`), or visitors choose there among
  the overviews of its language. An overview leads to the page that names it, else to one in its language where visitors
  choose (`?list=` preselects it), else to one in any language. The page holds every text: the introduction, the note
  below the form, the button, the text once sent, the subject and the text of the e-mail to confirm (`{title}`,
  `{site}`, `{name}`, `{link}`), the question and the button of the links to confirm and to end, and the texts once done
  (`{email}`, `{title}`); an empty field says what the language of the page says. The form posts to the page itself, and
  the links of the e-mails lead there (`?confirm=…`, `?unsubscribe=…`): nothing points at `/_camus`. The page is made
  for each request (the form carries a stamp of its own): it is neither cached nor kept by browsers. A theme shows the
  form with `{{.Env.Subscription}}` below the title; the built-in theme, Aurora and Stage have a template for it. A site
  without a subscribe page has the form of the server, `/-/subscribe?list=…`.
* **On the other servers:** the editorial server takes subscriptions as well, for its people (behind its sign-in), on
  the hosts of the sites, where it shows the pages as the live server does. Its preview (`/_camus/preview/{site}/…`)
  shows the subscribe page in the preview; its form, and the link to the form of the server, which need the host of the
  site, go there through `/_camus/open/{site}/…`, filled in. The audit server takes none: there the links lead to the
  live site, at its public address.
* **Subscribing:** the form asks for the address, if they like a name, and how often: **right away** (soon after
  something new appears) or **weekly** (on Monday morning, everything new in one e-mail; not for a newsletter, see
  below), with the protection against bots of the registration (a hidden field, a least time, a proof of work). The
  e-mail links to the page (or to `/-/subscribe/confirm`), valid 24 hours; the subscription comes into being only
  when its button is pressed there, so a program that opens every link of an e-mail subscribes nobody (double opt-in).
  The moment of the confirmation is kept: the consent. An address that subscribed already gets nothing, with the same
  answer; one that chooses the other rhythm gets a link again, which changes it and keeps the consent.
* **With an account:** a visitor signed in subscribes with the address of the account, which is confirmed, with one
  click and no e-mail: the form of the server asks only how often (a subscribe page fills the address in), and the
  account page lists under *E-mail subscriptions* every overview of the site that offers it, with *Off*, *Right away*
  and *Weekly* to choose. The subscriptions are in the download of the account's data, move with it to a new address,
  and go when it is deleted.
* **Announcing:** the editorial server that works follows the active release as a live server does, and reads each
  overview with subscribers through its feed, as everybody gets it (a pipeline that signs nobody in): every minute, and
  at once when a release goes live, however it does (published, at its time, rolled back). What is new waits; once the
  first new entry has waited `announce_delay`, the new entries go out in one e-mail to every subscriber who chose right
  away: title, time and place of an event, a short text and the link of each. For those who chose weekly they gather
  until Monday morning (8 o'clock in the time zone of the site); an event over by then is left out. An entry is
  announced once in each rhythm (by the GUID of the feed); when an overview begins to offer the subscription on the live
  site (before anybody subscribed), or offers it again after a pause, what it shows then counts as announced, and what
  goes live after that is new, for those who subscribe meanwhile too; an entry taken off before its e-mail went is not
  announced.
* **Newsletter:** an article overview whose field **Send new articles whole (newsletter)** (`fields.newsletter: true`)
  is on sends each new article whole, in an e-mail of its own, instead of one that names the new ones: to every
  subscriber (its forms offer no rhythm), once the article has waited `announce_delay` since it went live, the oldest
  first. An article taken offline before then goes to nobody, and one changed after its e-mail went is not sent again.
  An article whose e-mail cannot be made (a page that fails to render) holds up no other: it waits, with the reason, and
  is tried again at every look. The e-mail is the page in its view `mail`, as everybody sees it on the live site when it
  goes into the outbox: the theme's `templates/<type>.mail.gohtml`, else its `default.mail.gohtml`, else the built-in
  theme's (the title, the short description, the cover image 1200 pixels wide, the text and the elements; without
  layout, which the frame of the e-mails replaces). Camus makes it fit for an e-mail: every address a full one, an image
  with one source (a `<picture>` its `<img>`), no scripts, styles, comments or `data-` attributes, and what mail
  programs do not show (a video, a sound, a frame, a form) a link to the page, *See it on the website*. Above it stands
  a link to the page (*View it on the website*), below it the link that ends the subscription and why the recipient gets
  the e-mail; the subject is the title of the article and the site; the plain text has the same, with the addresses of
  the links in brackets. The field **Footer of the e-mails** (`fields.mail_footer`, of announcements too) stands below
  all that: who sends it, as the law of many countries asks (the name, the postal address, a link to the legal notice).
  The dry run of a publish or a submission names the e-mails it would send (`mailings`: `site`, `page`, `title`, `list`,
  `list_title`, `subscribers`), and the dialog asks for a yes before it publishes or schedules; a submission shows them
  without asking, since it sends nothing. Whoever approves a request (the approval that makes it go live) is asked
  instead, of the e-mails as the request's release has the pages, whatever became of the working tree since:
  `GET /_camus/api/approvals/{id}/mailings` (`mailings`, empty once it is no longer waiting). The API itself does not
  ask. The editor of an article in a newsletter says what became of it: it goes out once live, it waits to go out (or
  why its e-mail cannot be made), it went out (when, to how many, how many the mail server refused), or it goes to
  nobody because the overview knew it already; **Show as e-mail** shows it from the page as saved, and **Send a test to
  me** sends that as above. API: `GET /_camus/api/sites/{site}/subscriptions/issue?page=<resource path>` (`newsletters`:
  `list`, `title`, `subscribers`, `state` new|waiting|sent|known, `sent`, `failed`),
  `GET …/issue/sample?page=…[&list=…][&as=html]` and `POST …/issue/sample` with `{"page": …, "list": …}` (`409` for a
  page that is no article of a newsletter); `/_camus/api/me` has `newsletters` (`delay_minutes`, null without
  subscriptions). The e-mails are of the `camus.mail.kind` `newsletter`; nothing counts who opens them.
* **Sending:** the e-mails go through an outbox on disk (`<dir>/outbox/`), at most `mail.per_minute`, so a restart in
  the middle goes on where it stopped (an address may get an e-mail twice then, never none). When the mail server fails,
  the outbox waits and tries again, a minute later and then longer apart; an address the mail server refuses for good is
  skipped, as is one that is no address; an announcement not sent within 7 days is dropped. The metrics
  `camus.announcements.queued` and `camus.announcements.age` show the outbox, `camus.mail.messages` every e-mail,
  `camus.newsletter.failed` the articles of newsletters whose e-mail cannot be made (see
  [*Observability*](OPERATIONS.md#observability)).
* **Unsubscribing:** every e-mail has a link to the subscribe page of the overview (or to
  `/-/subscribe/unsubscribe`), where a button ends it, and the headers `List-Unsubscribe` and
  `List-Unsubscribe-Post` (RFC 8058): mail programs show their own button, which ends it with one click.
* **HTML:** every e-mail to the visitors (of the subscriptions and of the accounts) goes as plain text and as HTML
  (`multipart/alternative`), the same text in the look of the site. A link on a line of its own becomes a button that
  says what it does (*Confirm the subscription*), any other address a link; an announcement shows its entries with their
  titles linked, time and place and the short text; below the line `-- ` is the footer, where the link that ends the
  subscription says so. The frame is the theme's `templates/mail.gohtml`, else a built-in one, plain, in the theme's
  setting `accent_color` where there is one. A frame gets `.Lang`, `.Kind` (as `camus.mail.kind`), `.Subject`,
  `.Preview` (the line mail programs show beside the subject), `.Site` (`.Title`, `.Link`, `.Assets`: where the files of
  the theme are, for a logo), `.Settings` (of the theme for the site, in the language of the e-mail), `.Body` and
  `.Footer` (HTML), `.Text` and `.Unsubscribe`. Its `<style>` is written into the elements, as many mail programs ignore
  style sheets, and stays for those that read it: a rule in an `@media` needs `!important` to win over what is then in
  the elements; `:hover` and the like stay in the sheet alone. The frame comes from the content the server shows (the
  live server: its release; the editorial server: the working tree), that of the announcements from the active release.
  A frame that fails gives way to the built-in one (the log says why), and if that failed too the text would go alone.
  Images are linked, not attached; nothing counts who opens an e-mail or clicks in it.
* **In the editorial UI,** under **Visitors** (publishers), *E-mail subscriptions* lists the overviews with subscribers:
  how many, how many of them weekly, the entries that wait, the last e-mails, and above them a note when the e-mails of
  the site cannot be sent (with the error of the mail server) or have waited longer than an hour; *Subscribers* shows
  the addresses with the date of their consent and whether weekly, and removes one. Below them, before anybody
  subscribed too, **Show the e-mail** shows the next announcement of an overview that offers the subscription on the
  live site: its newest entries there (three at most), in the frame of the working tree, as HTML and as text; **Send a
  test to me** sends it to the address of one's own account, `[Test]` in its subject. API:
  `GET /_camus/api/sites/{site}/subscriptions` (`offered`: the overviews that offer it),
  `GET|DELETE /_camus/api/sites/{site}/subscriptions/subscribers?list=…[&email=…]`,
  `GET /_camus/api/sites/{site}/subscriptions/sample?list=…` (`subject`, `text`, `html`) and `POST …/sample` with
  `{"list": …}` (`409` while the overview offers no subscription or shows no entries on the live site, `422` for an
  account without an address). With `as=html` a sample is its HTML as a page of its own, for the frame of the UI: with a
  policy (CSP) of its own that allows its styles and the images of the site and nothing else, which a frame written by
  the UI itself would refuse. For a newsletter the sample is the e-mail of its newest article on the live site.
* **Files:** `<dir>/sites/<site>/lists/<hash of the overview>/` holds `list.json` (for each rhythm what is announced and
  what waits; the last 50 e-mails, those of a newsletter with their article, when they went, to how many and how many
  were refused) and `subscribers/<hash of the address>.json` (with the rhythm). The texts of the pages and the e-mails
  are in German and English, as those of the accounts.

## Forms
A **form page** (type **Form page**, `form`) is a form visitors fill in and send: a contact form, a registration for an
event, an application. Its fields are content elements of their own, edited like the others in the form of the page and
in the page itself; what visitors send is kept as an **entry** for the editorial team, for as many days as the page
says, and goes by e-mail to the addresses it names. It needs `visitors.dir` (the entries lie there, beside the accounts)
and, for the e-mails, `mail`; an account is not needed to send a form. For forms with more logic between the fields than
a field shown by another, with payments or with thousands of entries a form service remains the better choice.

```yaml
# /sites/demo/contact.yaml
type: form
title: Contact
fields:
  body: [{type: paragraph, text: "Write to us: we answer within two days."}]
  inputs:
    - {type: form-input, label: Name, required: true}
    - {type: form-input, label: E-mail, kind: email, required: true}
    - {type: form-choice, label: Topic, options: "Tickets\nMembership\nSomething else", list: true}
    - {type: form-input, label: Member number, when_field: Topic, when_values: Membership}
    - {type: form-input, label: Number of guests, kind: number, when_field: Member number, when_is: filled}
    - {type: form-input, label: Message, kind: textarea, required: true}
    - {type: form-file, label: Attachment, accept: documents-images, max_size: 5}
    - {type: form-consent, text: "I agree that my details are kept to answer me.", link: "ref:/privacy"}
  to: office@example.org
  copy: true
  keep: 90
```

* **The fields** are the elements of its area **Fields of the form** (`fields.inputs`), and only they: **Input field**
  (`form-input`: one line of text, an e-mail address, a phone number, a number, a date or several lines, `kind`),
  **Choice** (`form-choice`: options one per line, as buttons to choose one, as boxes to tick several, `multiple`, or as
  a list, `list`), **File field** (`form-file`: files sent with the form, see below) and **Consent** (`form-consent`: a
  box to tick with its text and, if wanted, a link to the privacy policy; always required). Each has its label, whether
  it is required and a note below it (`help`). These elements are offered in this area alone, and it offers nothing else
  (`named_only` and `types`, see [*Content elements*](CONCEPTS.md#content-elements)).
* **Conditions:** a field can show only while another field of the same form, an input or a choice, has a value that
  meets a condition: *Only when the field* (`when_field`) names the field by its label (the editor suggests the fields
  of the form), *is* (`when_is`) says how its value is compared, and *Values* (`when_values`) holds the values, one per
  line. `one-of` (the default) holds while the value is one of the values, upper and lower case alike, and without
  values while anything is filled in; `none-of` while it is none of them; `filled` and `empty` while something is filled
  in or nothing; `more` and `less` while it is more or less than the first value, a number (`2,5` or `2.5`) or a date
  like `2026-12-24`. So the member number above is asked for only once “Membership” is chosen, and the number of guests
  only once a member number is typed. A field whose field does not show does not show either; a condition that names no
  field of the form always holds, one that leads back to the field itself never. While the visitor fills the form in,
  the page hides such a field and switches off its inputs (a script, which the form needs anyway for its proof of work);
  the live server leaves a field that does not show out of its checks, of the entry and of the e-mails, whatever was
  sent for it. Publishing refuses a condition that cannot work: one that names a field the form does not have (renamed
  since, say), an option the choice does not offer, `more` or `less` without a number or a date, `none-of` without
  values, or a chain of conditions that leads back to where it began; the form of the editor names the first two while
  they are typed. A theme puts the condition on the box of the field, `{{$f.Condition}}` (the attributes `data-show-if`,
  `data-show-is` and `data-show-values`).
* **Steps:** a long form can be filled in step by step. The element **Step of the form** (`form-step`, with its `title`)
  begins a step among the fields; its fields up to the next one are that step, those before the first one a step of
  their own. Visitors see one step at a time, with its title as the name of its group and a line that says which of how
  many it is, and go on with *Next* once its fields are right as the browser checks them (required, an e-mail address,
  …), or back; the button of the form shows in the last step. A step whose fields all do not show by their conditions is
  passed over and not counted. The form is still sent whole, from the last step, after a check of every step, and the
  server checks it as any other; where it finds something wrong, the page opens at the step of the first field that is
  wrong. The steps are the work of the script of the form (`form.js`, which the form needs anyway): it groups the
  elements that follow each title (`data-form-step`, which also carries the texts of the buttons, `data-back`,
  `data-next`, `data-progress`) in a group of its own, shown with `display: contents`, so that the fields keep the look
  of the theme. While editing, and in the preview, every step shows below its title; a step is no field of the entry.
* **A limit:** *Most entries* (`limit`, from 1) is how many entries the form takes, say for the seats of an event. Once
  it has that many, the page, and every element that shows its form, shows the *Text once full* (`full`; empty: that the
  form takes no more entries) in place of the form, also to a form sent then (answered with `409`); an entry deleted in
  the editorial UI, or whose time is over, frees its place. With *Show the places left* (`show_left`) the form says
  above its fields how many it still takes. The live servers count the entries in the store of the visitors under a lock
  of the page, so that two servers taking the last place at the same moment do not both take it; a form sent to a full
  form counts with the result `full`.
* **Confirming the address:** with *Confirm the address first* (`confirm`) an entry counts only once its sender confirms
  it. The form, once sent, says that an e-mail with a link is on its way to the address in the first field for an e-mail
  address (which is then required; publishing refuses such a form without one); the entry waits in the store of the
  visitors for a day, apart from the entries. The link leads to the form page itself (`?confirm=…`), which shows a
  button in place of the form, so that a program that opens every link of an e-mail to check it confirms nothing;
  pressed, the entry is kept with the moment of the confirmation (`confirmed`), goes to the addresses of the page and as
  a copy to the sender, and takes a place of the limit. A second press is fine; a link whose day is over shows the form
  again with why, and the entry that waited goes. The e-mail with the link carries nothing of what was sent, and counts
  towards the e-mails an address gets a quarter of an hour. A theme shows the button in its form page with `{{.Button}}`
  after the notice while `{{.Confirm}}` holds.
* **To the plugins:** with *Hand the entries to the plugins* (`to_plugins`) every entry, once kept, goes as the event
  `camus.form.entry` to the plugins of the site that hear of it, a CRM or a mailing list, say (see
  [*Plugins*](PLUGINS.md)): with the form page, its time and every field with its label (of a field for files the names
  of the files only). The live server keeps it in the store of the visitors until the editorial server hands it on,
  within twenty seconds, a day at most. Without it, no entry leaves Camus but by the e-mails of the page.
* **Files sent with a form:** the element **File field** (`form-file`) takes files with the form, a CV with an
  application, say: of the kinds it names (`accept`: `documents-images`, the default; `documents`, that is PDF, Word,
  OpenDocument, RTF and text; `pdf`; or `images`, that is JPEG, PNG, GIF, WebP and HEIC), up to a size (`max_size`, 1 to
  10 MB, by default 5), one or, with *Several files* (`multiple`), up to five. The live server takes a file only where
  the ending of its name is one of its kind and its content begins as such a file does, so that a program named `cv.pdf`
  is refused; and it reads a form with files only at a page whose form has such a field, up to 25 MB together, in
  memory, so that no file goes to its disk. Below the field the page says what it takes, and the script of the form
  refuses a file too large or one too many as soon as it is chosen. A browser cannot keep a file chosen when the page
  comes back with something wrong elsewhere: the field then asks for it again, and nothing is kept until the whole form
  is right. The files are kept with the entry, as long as it is, and go with the e-mail to the addresses of the page as
  attachments where they have 10 MB at most together, else the e-mail says that they are in the editorial UI; the copy
  to the sender only names them. In the editorial UI each file of an entry is a link that downloads it, which the
  browser never shows as a page. Camus checks no file for viruses: what is sent goes on as it came, to the mail program
  and the computers of the editors, whose scanners check it.
* **The page** holds its text above the form (`body`), the button (`submit`, empty: *Send*), the text once sent
  (`sent`), the addresses that get every entry (`to`, separated by commas; empty: nobody, the entries are in the
  editorial UI; they stay on the server, out of the JSON of the page, the query of the pages and the search), the
  subject of that e-mail (`subject`, `{title}`, `{site}`), whether whoever sent it gets a copy (`copy`, to the first
  field for an e-mail address) with its text (`copy_text`) and footer (`mail_footer`, who sends it, as the law asks; the
  copy carries what was entered only to an address that is confirmed: with `confirm`, or as the address of the account
  the visitor is signed in with; else it says only that the entry arrived, so that nobody can have the site send a text
  of theirs to an address of others), and how long the entries are kept (`keep`, 1 to 3650 days, empty 90). An empty
  text says what the language of the page says.
* **Sending:** the form posts to the page itself; nothing points at `/_camus`. It has the protection against programs
  of the other forms of the visitors (a hidden field, a least time, a proof of work; what looks like a program is
  answered as if taken and kept nowhere), and a site takes at most five forms a quarter of an hour from one address, a
  copy goes at most ten times a quarter of an hour to one address. What is required, an e-mail address, a phone number,
  a number, a date (`2026-12-24`), an option offered and the length (500 letters, 5000 for several lines) are checked;
  what is wrong is shown at its field with what was sent, and nothing is kept. A form whose fields changed since it was
  shown is shown again. A visitor who is signed in finds the address of the account in the first field for one. Once
  taken, the page shows its text in place of the form; the e-mail to the addresses of the page has every field with its
  label, and the answer goes to the address in the form (`Reply-To`). Each form taken counts as the event `form` of the
  statistics, which a goal can name (see [*Visitor statistics*](#visitor-statistics)).
* **The page is made for each request** (the form carries a stamp of its own), as a subscribe page is: it is neither
  cached nor kept by browsers nor in the HTML of the release. A theme shows it with its template `form.full.gohtml` (the
  built-in theme has one, which every theme without its own uses; the themes that come with Camus have their own, in the
  frame of their pages, and style the fields by their classes `form-field`, `form-label`, `form-option`, `form-help` and
  `form-problem`): `{{with .Env.Form}}` gives `.Open` and `.Close` (the form with its hidden fields; its button and its
  script), `.Sent` and `.Notice`, `.Error` and `.Note`, and the fields are rendered as elements,
  `{{.Env.Elements .Model.Fields.inputs "fields.inputs"}}`; the template of a field gets its state with
  `.Env.FormField .Index` (`.ID`, `.Name`, `.Value`, `.Values`, `.Has`, `.Problem`, `.Options`, `.Disabled`,
  `.Condition`; for a field for files `.Accept`, `.MaxBytes`, `.Megabytes`, `.Most` and `.Limits`, the text below it).
  Where `.Disabled` is set, the template switches its input off (`disabled`): in a page that is being edited nothing
  else does, so that the tools of direct editing stay on. A form with a field for files sends `multipart/form-data`.
  The editorial server takes forms on the hosts of the sites as the live server does; its preview and the audit server
  show the form switched off, with a note.
* **On any page:** the element **Form** (`form`) shows the form of a form page on any other page, below a heading
  (`title`) and a text (`text`) of its own: `page` names the form page (`["ref:/contact"]`, a field **references** of
  one page of the type `form`). Its fields, its button and what becomes of what is sent are those of the form page,
  which keeps the entry with its own and sends the e-mails. The form posts to the page that shows it, at the element
  (`/club#form-1`), which takes it as the form page does and shows there what is wrong or the text once sent. A page may
  show several forms, the same one twice too: each has ids of its own (`form-1-field-0`, `form-2-field-0`) and a hidden
  field `form-id`, and only the one sent is taken; the others are shown afresh. Such a page is made for each request as
  well, and the live servers take forms at its address. A form page, a subscribe page and an account page show no other
  form, since their own goes to them, and an element that names no form page the visitor may see shows nothing. The
  built-in theme shows it with `element-form.gohtml`: `{{with .Env.FormOf .Element.page}}` gives `.ID`, `.Inputs` (the
  fields of the form page, rendered by their templates) and what `.Env.Form` gives; while editing, its fields are
  changed in the form page.
* **Entries:** each keeps the time, the language of the page and every field by the label it had then, the options
  chosen separated by commas; old entries keep their fields when the form changes. An entry goes at its time by itself
  (the editorial server looks every hour). Under **Visitors** (publishers: what visitors send is personal data), *Forms*
  lists the form pages with entries: how many, the last one; *Entries* shows them, the newest first, with a link to
  download each file, deletes one or all; *CSV* downloads them, a column for each label (UTF-8 with a byte order mark; a
  cell that begins like a formula with an apostrophe before it). API: `GET /_camus/api/sites/{site}/forms` (`forms`:
  `page`, `title`, `entries`, `last`), `GET /_camus/api/sites/{site}/forms/entries?page=/contact[&format=csv]`
  (`entries`: `id`, `at`, `until`, `page`, `lang`, `fields` with `label`, `value` and, for a field for files, `files`
  with `n`, `name`, `type` and `size`), `GET …/forms/file?page=…&id=…&n=…` (a file of an entry, as a download) and
  `DELETE …/forms/entries?page=…[&id=…]` (without `id` every entry of the page; `404` for one that is not there). A form
  page in a hidden part of the site (see [*Hidden parts*](SETUP.md#sites)) is there only for who sees the part: for
  everybody else the list leaves it out, and its entries and files answer `404`.
* **Files:** `<dir>/sites/<site>/forms/<hash of the address>/` holds `form.json` (the address and title of the page) and
  `entries/<time>-<random>.json`, beside them `entries.lock` while a form with a limit takes an entry, `pending/` the
  entries that wait for their address, and `files/<time>-<random>/<n>` the files of an entry;
  `<dir>/sites/<site>/form-events/` holds the entries for the plugins. The metrics `camus.visitor.forms` (form `form`)
  and `camus.mail.messages` (kinds `form`, `form-copy` and `form-confirm`) count them. The texts of the forms are in
  German and English, as those of the accounts.

## Comments
Visitors answer below the pages of a site, without a comment service of others: no script from elsewhere, no account
there. A site switches comments on in its definition and names the types whose pages take them; what visitors write is
kept outside the content and the releases, in `visitors.dir` beside the accounts and the entries of the forms, and is
put into a page when the live server serves it, so that a page stays the same for everybody and keeps its caching. It
needs `visitors.dir`, `mail` (guests confirm their address by e-mail) and the public address of the site (`base_url`,
for the links of the e-mails). How it came to be so, and what comes later, [COMMENTS.md](COMMENTS.md) says.

```yaml
# /site-store/blog.yaml
base_url: https://blog.example.org
comments:
  types: [article]               # the types whose pages take comments; none: the site takes none
  who: guests                    # guests with a confirmed address and accounts (the default); accounts: only visitors signed in
  moderation: first              # all (the default): every comment waits; first: until its writer has one approved; none: shown at once
  check: hint                    # with ai: [comments]: hint (the default), the AI service refuses spam; decide: it also shows what fits and takes back what breaks the rules
  close_after: 60                # days after the date of a page after which no new comment is taken; 0 or empty: never
  notify: [office@example.org]   # who hears of every comment that waits and every report, besides the people who moderate
  rules: "Stay on topic and be kind; no advertising."   # the house rules, in the form above its button
```

* **In the UI:** under **Sites**, the dialog of a site, *Comments* (the types separated by commas; none switches the
  comments off). A page says more in its metadata *Comments* (`comments`, which articles have; a type of its own offers
  it where it names the field): empty, as the site says; `open`, open past `close_after` too; `closed`, the comments
  show and the form does not, with a line that says so; `off`, nothing shows. A page without a date stays open until an
  editor closes it. Each language version of a page has comments of its own.
* **Who may write:** visitors signed in with an account of the site, whose comment carries the name of the account (or
  one they give once) and needs no confirmation; and, with `who: guests`, guests with a name and an e-mail address. The
  comment of a guest counts once the address confirms it: an e-mail with a link goes there, which leads to the page with
  a button (a program that opens every link of an e-mail confirms nothing), and the comment waits a day for it.
  With *Remember my name and address in this browser* (a box not ticked by default) the confirmation leaves a sealed
  cookie (`camus_commenter`, a year) with the confirmed address and name: the next comment from that browser needs no
  link. Nobody writes without a confirmed address or an account. A protected page, or one in a hidden part, takes no
  comments.
* **The form** is part of the block of the comments; its script (`/-/comments/comments.js`) fetches the state of the
  visitor (`GET /-/comments/state?page=…&lang=…`, `private, no-store`: the stamp of the form, who is signed in or
  remembered, the writer's own comments that wait) and sends the comment to the page itself
  (`POST /posts/hello?comment`, nothing points at `/_camus`), which answers with JSON. Without JavaScript the comments
  can be read, not written.
* **The protection:** the hidden field, three seconds at least, the proof of work and a stamp that goes once, as with
  the other forms of the visitors; per site 5 comments a quarter of an hour from one network address and 10 from one
  writer (an account or an address), which bounds the e-mails to confirm as well. A name has 80 letters at most, a text
  5,000 with 3 links at most (a comment with more waits for a moderator in every mode); a page keeps at most 1,000
  comments that wait and a site 10,000, beyond which a comment is refused with a note; the form reads 16 KB of a request
  at most. What looks like a program is answered as if taken and kept nowhere.
* **On the page:** the theme puts the block where the comments go, `{{.Env.Comments}}` (the built-in theme and the
  themes that come with Camus have it in the views of articles, pages and events, of episodes and of the pages of a
  manual). It holds the heading, a marker where the live server puts the comments that show, and the form; the classes
  are `comments`, `comment`, `comment-reply`, `comment-site` (a reply of the editorial team) and `comment-form`. The
  live server puts the comments in after its cache and before the ETag is made, as the script of the statistics, and
  keeps the comments of a page it read for a minute; with the minute browsers and CDNs keep a page, a decision shows
  within two minutes at most. The oldest come first, every reply below its comment; beyond 100 comments the page shows
  the newest 100 with a link *Earlier comments* (`?comments=2`). A web address in a comment becomes a link marked
  `rel="ugc nofollow noopener"`; no HTML, no Markdown, no images. The preview of the editorial server shows only that
  comments are written on the live site.
* **Replies** go one level deep: a reply to a reply goes below the same comment. A visitor deletes their own comment on
  the page (signed in, or from the browser that remembers them) or by the link of the e-mail that confirmed it (for a
  year); a comment with replies stays as *Deleted*.
* **Replies by e-mail:** with *Tell me of replies by e-mail* (a box not ticked by default) the writer of a comment hears
  of every reply to it that shows, once each, however often it is decided about: at the confirmed address of the guest
  or the address of the account, in the language of the page, with the reply, a link to it, one that stops these
  e-mails and one that deletes the comment (both to the page, with a button, for a year). A reply to a reply tells the
  writer of the reply it answers; a writer who answers themselves hears nothing.
* **Reports:** below every comment of others that shows, *Report* opens a short form: why (spam or advertising, against
  the house rules, unlawful) and a few words if the visitor likes, 1,000 letters at most, with the protection of the
  other forms (`POST /posts/hello?comment` with `do=report`); 5 reports a quarter of an hour from one network address
  per site. A visitor counts once per comment: by the account signed in, else the address remembered, else the network
  address, kept as a keyed hash that tells two reporters of a comment apart and names nobody. The people who moderate
  hear of every report; the third takes the comment back, and it waits until somebody decides, which ends its reports.
  A reply of the editorial team cannot be reported. It is the notice the Digital Services Act of the EU asks a host to
  take (Article 16).
* **The check of the AI service:** a site that names `comments` among the functions of the AI service (`ai: [comments]`,
  see [AI.md](AI.md)) has the editorial server give every new comment to the service within 15 seconds: the address of
  its page, the house rules, the name and the text, framed as data that gives no orders; never the address of the
  writer, their account or their network address. The answer is fits, against the house rules or spam, with a sentence
  why, which shows beside the comment under **Comments** and in the e-mails. `check` says what it does: `hint` (the
  default) refuses what the service takes for spam, *Decided by the AI service* (kept 30 days as every comment refused;
  a moderator approves it where the service was wrong); `decide` also approves a comment that waits and fits in the
  modes `all` and `first` (unless its links keep it waiting), and in the mode `none` takes back a comment that shows and
  breaks the rules. A comment a person decided about, one visitors reported and a reply of the editorial team keep their
  state; where the service gives no answer, the comment waits as it would without it. A comment is the input of the
  model, and a clever text may talk it into an answer: with `decide` such a text shows until a moderator or the reports
  of the visitors take it back. The checks of a site count as the requests of one person against `ai.daily_limit`.
* **Plugins:** a plugin the site uses that has the right `comments` hears of every new comment when the people who
  moderate do (`camus.comment.posted`), of every reply of the editorial team, and of every decision made on the
  editorial server (`camus.comment.decided`), see [*Events*](PLUGINS.md#events): the page, the name, the text and the
  state, never the address or the account of the writer. A plugin that knows spam answers a new comment with `spam`,
  which refuses it as decided by the plugin (*Decided by the plugin …*, `plugin:<name>`) under the rules of the AI
  service above, or with `fits`; each answer shows beside the comment under **Comments**. While a plugin of the site has
  not told its manifest, after the editorial server started, the e-mail with a new comment waits for it, ten minutes at
  most; a plugin answers in its own time, so a comment it refuses may already be in the e-mail.
* **As JSON:** `GET /-/comments.json?page=/posts/hello[&part=2]` answers what the block shows, for a frontend of its
  own, to any origin (`Access-Control-Allow-Origin: *`, kept a minute): `page`, `language`, `open` (the form takes
  comments), `closes`, `count` (the comments that show, replies among them), `part` and `parts` (100 threads each, part
  1 the newest) and `comments`, the threads the oldest first, each `id`, `at`, `name`, `text`, `site` (a reply of the
  editorial team), `deleted`, `answers` and `replies`. No address, nothing that waits; a page that takes no comments
  is answered 404. Writing a comment stays with the form.
* **From WordPress:** the import of an export file (see [*Coming from WordPress*](EDITORIAL.md#coming-from-wordpress))
  takes the approved comments of the posts and pages it writes along, where the site takes comments on their type: they
  show, as decided by the import (`import`), with their names, times and addresses, threads of any depth as threads of
  one level; the writers with an address count as approved for `first`, and nobody hears of them.
* **Moderation:** under **Comments** (for whoever moderates the site: its publishers, the role `moderator` on a site it
  works in, and the administrators: what visitors write is personal data) the comments that wait, the oldest first,
  those that show, those refused in the last 30 days and those reported, each with its page, its writer with the
  address of the guest or of the account, its text, what the AI service found and the reports: **Approve**, **Keep it**
  (one that shows and was reported: its reports end), **Refuse as spam**, **Refuse: against the rules** (kept 30 days,
  its writer is not told), **Reply** (as the site, under the name of who replies, marked *Editorial team*), **Block the
  writer** (every new comment of the account or address is refused at once, without a word to them) and **Delete**. A
  decision ends the reports of a comment. Nobody changes the words of a comment. The role `moderator` sees nothing else
  of the content: the editorial UI opens with the comments and offers them alone (with the approvals or the translation
  where the person decides or translates as well). Whoever moderates gets the e-mail kind *Comments of visitors that
  wait for me* (at once, once a day or not at all, see [*E-mails to the editors*](SETUP.md#e-mails-to-the-editors)),
  with the new comments that wait and those reported, the addresses of `notify` hear of both, and the dashboard has a
  card *Comments that wait*. Agents moderate through the MCP server (`list_visitor_comments`,
  `moderate_visitor_comment`, see [*Agents (MCP)*](API.md#agents-mcp)). API (whoever moderates the site, else 403):
  `GET /_camus/api/sites/{site}/comments?state=waiting|shown|refused|reported[&page=…][&by=account:<id>|email:<address>]`
  (`comments`: `id`, `page`, `page_title`, `lang`, `parent`, `at`, `name`, `text`, `writer`, `address`, `state`,
  `reason`, `decided_by` (`ai:check` for the AI service, `plugin:<name>` for a plugin, `import` for an import),
  `decided_at`, `site`, `deleted`, `reports` (`at`, `reason`, `text`, `by`), `check` (`verdict`, `why`, `model`, `at`),
  `verdicts` of the plugins (`plugin`, `verdict`, `why`, `at`); `moderation`; `check`, `hint` or `decide` where the
  service checks the comments of the site), `PATCH …/comments/{id}` (`{"page", "state", "reason"}`, `state` `shown` or
  `refused`, `reason` `spam` or `rules`), `DELETE …/comments/{id}?page=…`, `POST …/comments/{id}/replies`
  (`{"page", "text"}`) and `GET|PUT …/comments/blocked` (`{"writers": [{"writer", "name"}]}`). A comment taken counts as
  the event `comment` of the statistics.
* **What is kept:** with a comment its page and language, the time, the name, the text, the account or the confirmed
  address, the state with who decided it and when, whether its writer wants to hear of replies, the reports nobody
  decided about yet (with the hash of each reporter) and the answers of the AI service and the plugins; not the network
  address, which counts for the limits only, as a hash.
  A comment that shows is kept as long as its page; the comments of a page go when the trash lets the page go for good,
  and move along when the page moves. The export of an account holds its comments, and a deleted account takes them
  along.
* **Files:** `<dir>/sites/<site>/comments/<hash of the address of the page>/` holds `page.json` (the address and the
  language), `items/<time>-<random>.json`, `shown.json` (what the page shows, in one object, written under the lock of
  the page) and `pending/` (the comments of guests that wait for their address); beside it `comments-waiting/`,
  `comments-refused/`, `comments-reported/`, `comments-events/` and `comments-reports/` (markers of the comments that
  wait, were refused, are reported, and of the new comments and reports still to be told of), `comments-writers/` (the
  writers with an approved comment, for `first`) and `comments-blocked.json`.

## Events

The type **`event`** is a page with a start, an end and a place. The type **`event-list`** is an overview page that
lists the events of a folder page by page: depending on `phase` the **upcoming** ones (`upcoming`, ascending by start)
or the **archive** (`past`, descending). Both are ordinary pages; an event lives anywhere below the folder (also in
subfolders, e.g. `events/2026/…`), the overviews sit next to them:

```yaml
# events/concert.yaml                        # events/index.yaml            # events/archive.yaml
type: event                                  type: event-list              type: event-list
title: Jazz in the Cellar                    title: Events                 title: Archive
fields:                                      fields:                       fields:
  start: "2026-11-07T20:00"                    phase: upcoming               phase: past
  end: "2026-11-07T23:00"      # optional      per_page: 10                  per_page: 10
  location: Vaulted cellar
  venue: [ref:/venues/cellar]  # optional: the page of the venue, with its address and where it lies
  address: Kellergasse 3       # optional: without a venue page, or where the event is elsewhere
  teaser: …
  body: |
    Doors open at 19:00.
```

* **Time.** `start`/`end` are `2026-11-07T20:00` (valid in the **time zone of the site**), with an offset
  (`…T20:00:00+01:00`, valid exactly) or just a date (`2026-12-12`, all day). The time zone is set per site in its
  definition (`timezone` in the site store, IANA name, default **UTC**; the demo uses `Europe/Berlin`). The time zone
  database is part of the binary (the `distroless/static` image has none).
* **When is an event "past"?** With its **end**. Without an end it counts until the **end of the start day**; an end
  with a date only counts until the end of that day. While an event is running it is still listed as upcoming ("running
  now") and moves to the archive with its end. Events without a valid start appear in no list (in editing mode there is
  a hint); at publish time they are rejected (see below).
* **Recurring events.** The field `repeat` of an event holds the rule by which it recurs; its start is the first date,
  and every other one is at the same time of day on the clock of the site (it stays at 19:00 when the clocks change).
  The form of the editor sets it with a few choices:

  ```yaml
  repeat:
    every: week           # day | week | month | year
    interval: 2           # every second week (default 1)
    days: [tu, th]        # week: the weekdays (mo … su); the weekday of the start is always one of them
    monthly: weekday      # month: date (the day of the month, default), weekday (the second Tuesday) or last (the last Tuesday)
    until: 2027-06-30     # the last day it may take place on, or
    count: 10             # how often it takes place, the first time included
    except: [2026-12-29]  # days it does not take place on (they still count for count)
    changes:              # single dates of the series that take place otherwise
      - {date: 2026-12-01, cancelled: true}         # cancelled
      - {date: 2027-01-05, to: 2027-01-07}          # moved to another day, at the time of day of the series
      - {date: 2027-02-02, to: "2027-02-02T18:00"}  # moved to another time (a date and time: another day too)
  ```

  It is the rule of iCalendar (RFC 5545): a date a month does not have (the 31st, the fifth Tuesday, the 29th of
  February) is skipped, not moved. An overview lists **every date** as an entry of its own, a copy of the event with the
  start and end of that date in its fields (and `.Model.Series` the event itself), so the teasers of every theme show it
  unchanged: the upcoming dates for a year ahead (or up to the end of the period of the filter), at most 1000 of one
  event; the archive its past dates. The page of the event shows the date that runs now or comes next (`Env.Date`, in
  that state: `EventState`; while it is edited the first date), says the rule (`Env.Repeats`: "Every Tuesday and
  Thursday, until 30 June 2027") and lists the dates after it (`Env.Dates`). A rule the schema does not allow
  (`every: hour`, `until` before the start, `monthly: last` on a day that is not in the last week of its month, more
  than 1000 times) stops the publish.
* **Changed dates.** Unlike a day in `except`, which vanishes, a date in `changes` stays in the lists: a **cancelled**
  one at its time, a **moved** one at its new time (it keeps its length). The copy of such a date carries it in
  `.Model.Occurrence` (`.Cancelled`, `.Was`: the start the rule gives it), and `Env.DateNote` says it in the language of
  the page, as markup the shipped themes put beside the time: "Cancelled" (class `date-note cancelled`, the time struck
  through) or "Moved from Sat, 6 March 2027" ("Moved from 10 am" on the same day; class `date-note moved`). Both still
  count for `count`. A change must name a date of the series, else the publish stops; on the editorial server a change
  of a day that is none is left out. The editor sets them under "Changed dates". The rule, its changes included, is the
  same in every language of the page.
* **Notes on dates.** The field `date_notes` (of the type `date-notes`) gives single dates of the series a short note,
  such as why one moved or that one has sign language: a mapping from the date the rule gives it (`YYYY-MM-DD`; for a
  moved date the day it moved from) to a text of at most 300 characters, at most 500 of them. Unlike the rule it is
  translated: every language of the page has notes of its own. The form shows the field once the event repeats.

  ```yaml
  date_notes:
    "2027-03-06": The spring market fills the hall that day.
    "2027-06-05": "Bicycles only: we meet in the courtyard."
  ```

  `Env.DateNote` adds the note after the change ("Cancelled: Closed for the holiday."; the text in a span of the class
  `date-note-text`), and says it alone for a date that takes place as planned. The calendar puts it into the description
  of that date (an instance with `RECURRENCE-ID`; a cancelled date stays an `EXDATE`, without its note), and the
  full-text search finds it. A note on a day that is no date of the series stops the publish (checked in the original,
  which holds the rule). The form shows a line for every changed and every noted date and adds others ("Add a note to a
  date"); in a translation each line shows the note of the original beneath it.
* **Status.** The field `status` of an event says what became of it: `cancelled` (**Cancelled**) or `postponed`
  (**Postponed, new date to follow**); empty, it takes place. An event that takes place and does not recur names in
  `moved_from` the start it had before it moved (the new one is its `start`), and every event that does not recur can
  have a short note beside its date in `date_note` (at most 300 characters). The note is translated; `status` and
  `moved_from` are the same in every language of the page. The form shows `moved_from` only for an event that takes
  place and does not recur, `date_note` only for one that does not recur, and the value of a field it hides counts for
  nothing.

  ```yaml
  status: cancelled                # or postponed; empty: it takes place
  date_note: The singer is ill.
  # or, where it moved:
  start: "2026-12-10T19:00"
  moved_from: "2026-12-03T19:00"
  date_note: The tickets stay valid.
  ```

  Such an event stays in the lists at its date. `Env.DateNote` says it beside the date as it does for a changed date of
  a series: "Cancelled", "Postponed, new date to follow" (class `date-note postponed`, the time struck through as well)
  or "Moved from Thu, 3 December 2026", then the note. `Env.EventStatus` gives the state as a word for a template
  (`cancelled`, `postponed`, `moved` or empty), and `Env.Availability` gives nothing for a cancelled or postponed event,
  so the shipped themes show no tickets for it. The status of a recurring event concerns every date of it (each one is
  cancelled, those its rule moved too); a single date is cancelled or moved in `changes`. The calendar and the
  structured data say it too (see below), and so does the query of the pages (see
  [*Querying the pages of a site*](API.md#querying-the-pages-of-a-site)).
* **Venues.** A page of the type **`venue`** is a place where events take place: its name (the title), its address in
  parts (`street`, `postal_code`, `locality`, `region`, `country`), where it lies (`latitude`, `longitude`, in degrees),
  its `website`, an image and a text. An event names it in its field `venue` and keeps its own name of the place in
  `location` ("Town hall, small hall"); its own `address` goes before that of the venue page. The page of the event
  links the place to the venue page, the calendar (ICS) takes the address and the coordinates (`GEO`), and the
  structured data name the place as a `Place` with a `PostalAddress` and `GeoCoordinates`. The page of a venue shows its
  address, a link to the map (OpenStreetMap) and the events coming up there (`Events` with the option `venue`).
  Templates read it with `Env.Venue` and `Env.Address`. A venue in a folder whose name starts with `_` (`/_venues/hall`)
  is a **record**: never delivered itself, but the events that name it take its address and coordinates all the same; it
  has no address to link to (`Env.URL` gives none, the structured data name no `url`), and the picker of a field of
  references offers it, that of a link does not. `Env.Record` says whether a page is one, for any field of references.
  The templates of the core, of the themes and of the extensions show such a page (a contact person, a speaker) without
  a link; your own do the same with
  `{{$href := .Env.URL $m}}{{if $href}}<a href="{{$href}}">{{$m.Title}}</a>{{else}}{{$m.Title}}{{end}}`.
* **Channels.** The editors send events to places outside Camus, such as calendars of the region or a ticket shop: each
  is a plugin that is a channel (see [*Plugins*](PLUGINS.md)). The editor of a page has a section **Channels**, the
  content of a folder a button **Channels …**.
* **Filter.** An overview with the field `filter` (**Filter for visitors**, off unless an editor switches it on) narrows
  its events by **venue** and **days**: `?place=Cellar` (the field `location`, in any case), `?from=2026-12-01`,
  `?to=2026-12-31` (both days included; a period given backwards is turned round, what is no date is left out). The
  overviews of the shipped themes pass the field as the option `filter` and show a form for it (`Env.FilterForm`: a
  choice of the venues of the events in the period, where there is more than one, the two days and a link that shows
  everything again; nothing for a list without the filter); its pages keep the filter (`PageURL`), and their canonical
  address is the overview itself. The answer to a filtered request is made for it alone, as a search is: neither the
  cache nor the HTML of the release keep one for every venue and day somebody types in.
* **Paging.** `?page=N` (page 1 without a parameter). Invalid numbers count as page 1, never rejected. A number beyond
  the last page leads there (`302`; to the page without `?page=` if it pages nothing): the page number is part of the
  cache key, so made-up numbers keep no copies of the page in the cache.
* **Time-aware cache.** A page with upcoming events depends on the time of day, but releases are immutable and are
  cached. So every render remembers until when it is valid: until the **next start or end of an event**. Server cache
  **and** `Cache-Control: max-age` last that long (at most the configured value); after that the page is rendered again.
  So events are neither sorted wrongly for hours nor rendered constantly: far from the next boundary the normal cache
  applies, and an archive without running events is valid without limit. Whoever uses `Env.Now` in a template makes the
  page time-dependent (then valid at most until the next full minute), and what a plugin answers (`Env.Plugin`) as long
  as its answer holds.
* **In the release.** A publish renders an overview once for each state it takes until the end of a horizon, and the
  live servers send the version that holds (see [*The HTML of the pages*](CONCEPTS.md#the-html-of-the-pages)): its
  `max-age` lasts until the version ends. The audit server shows the version that held at `?at=`: what visitors got
  then, events included.

* **Calendar (iCal).** `…/concert.ics` returns one event, `…/events.ics` (the overview) a **calendar feed** of all
  events of the phase (the upcoming ones; `…/archive.ics` the archive; without paging, at most 500). Times are in UTC,
  all-day events are dates (exclusive end), an event without an explicit end gets no `DTEND`. A **recurring event** is
  one entry with its first date and its rule (`RRULE`, `EXDATE` for the days it leaves out and its cancelled dates, and
  a `VEVENT` of the same `UID` with `RECURRENCE-ID` for each moved date and each date with a note, the note ahead of the
  description), in the feed once, in its phase as a whole (the archive takes it once its last date is over); with a time
  of day it is written in the time zone of the site (`TZID`, with a `VTIMEZONE` Camus derives from the time zone
  database: the yearly rules of its changes, or their days), so that calendars keep its time when the clocks change.
  **Subscribing**: `Env.Webcal` is the address of the calendar as `webcal://…` (with `base_url`), which opens the
  calendar app of the visitor; it fetches the calendar again by itself, so new events come in. The overviews of the
  shipped themes offer it ("Subscribe in your calendar"). The `UID` depends on the path of the file (a rename does not
  create a new calendar entry), `DTSTAMP` is the start (so the same content stays byte-identical: ETag and cache stay
  stable). An event whose status is cancelled has `STATUS:CANCELLED`, a postponed one `STATUS:TENTATIVE` (a recurring
  one on each of its entries), and what `Env.DateNote` says of it, its note included, comes ahead of its description.
  Lines are escaped and folded as RFC 5545 requires. Like the overview, the feed is only valid until the next
  change of state. A theme can bring its own views with a template `<type>.ics.gohtml`, which then takes precedence.
* **Structured data (schema.org).** `Env.EventLD` produces JSON-LD (`Event` with name, start/end, place, description,
  image, address, what the fields map to schema.org, see `schema` below); the event pages of Aurora and of the built-in
  theme include it. The output is safe inside `<script>` (`<`, `>`, `&` escaped). An end is only included if one was
  given. A recurring event names the date that runs now or comes next, and its rule as an `eventSchedule` (`Schedule`:
  `repeatFrequency`, `byDay`, `byMonthDay`, `startTime`, `endDate`, `repeatCount`, `exceptDate`, `scheduleTimezone`;
  `exceptDate` names the cancelled dates and the starts moved away too). A cancelled date has `eventStatus`
  `EventCancelled`, a moved one `EventRescheduled` with `previousStartDate`. So has an event whose status is cancelled
  or that names where it moved from (`moved_from`); a postponed one is `EventPostponed`. A cancelled or postponed event
  offers nothing (no `offers`), as one that is over.
* **`base_url`.** Absolute addresses (`URL:` in the calendar, `url`/`image` in schema.org) exist only with
  `base_url: https://example.org` in the definition of the site. It is fixed there and not derived from the request,
  otherwise the cached output would depend on the host. Without it these fields are missing (relative addresses would be
  invalid there). The sitemap and the head of a page need it too (see "Search engines").

**Template functions** (on `.Env`):

| | |
|---|---|
| `SiteTitle` | what the pages call their site: `site_title` of the theme settings in the language of the page, else the `title` of the site, else its name in the site store |
| `Events (dict …)` | returns a page of events: `source` (folder, default `/`), `type` (`event`), `phase` (`upcoming`\|`past`\|`all`), `per_page` (10, max. 100), `page` (default `?page=`; **always set `1` in embedded lists**), `start_field`/`end_field`, `filter` (`true`: narrowed as the request asks, see *Filter*; an overview passes its field `filter`), `place`, `from`, `to` (narrowed as they say), `place_field` (`location`), `venue` (a venue page, its model or reference: the events that name it). A recurring event is in it with each of its dates. Result: `.Items` (each with `.Model`, `.Start`, `.End`, `.AllDay`, `.State`, and for a recurring event in a calendar `.Rule` and `.First`), `.Total`, `.Page`, `.Pages`, `.HasPrev`/`.Prev`, `.HasNext`/`.Next`, `.NewestFirst` (in the archive), `.Skipped`, `.Filter` (`.Place`, `.From`, `.To`, `.Active`), `.Places` (the venues of its events in the period, for a choice) |
| `FilterForm page` | the form of the filter of an overview (class `event-filter`), for the page `Events` returned with `filter` true (empty for one without it); a theme that wants other markup builds it from `.Filter` and `.Places` with the fields `place`, `from` and `to` |
| `Repeats x` | the rule of a recurring event in the language of the page ("Every month on the second Tuesday", "Jeden Dienstag, bis 31. Dezember 2026"), for its page or one of its dates; empty for an event that does not recur |
| `Date m` | the date of an event its page shows at the top: for a recurring event a copy with the start and end of the date that runs now or comes next (else the last one) in its fields; while the page is edited, and for any other event, `m` itself |
| `Dates x n` | the further dates of a recurring event, after the one `Date` shows (while the page is edited the upcoming ones), at most `n` (at most 100), as events of their own (`.Model.Fields.start`/`.end` are those of the date); nothing for an event that does not recur |
| `DateNote x` | for a date that does not take place as planned or has a note, what is to say about it in the language of the page: a date of a recurring event that a change cancelled or moved (see *Changed dates*), an event whose status is cancelled or postponed, or one that moved (see *Status*): `<span class="date-note cancelled">Cancelled</span>`, `<span class="date-note postponed">Postponed, new date to follow</span>` or `<span class="date-note moved">Moved from <time …>…</time></span>`, then the note on the date (see *Notes on dates* and *Status*) as `: <span class="date-note-text">…</span>` (without the colon where there is nothing before it); empty for any other date |
| `EventStatus x` | what became of an event, or a date of it, as `DateNote` says it: `cancelled`, `postponed`, `moved`, or empty for one that takes place as planned; a theme leaves out the tickets of a cancelled or postponed one |
| `DateField x` | marks a date of the page's own series (from `Dates`) for direct editing: `<li{{$.Env.DateField .}}>`. A click opens a small form that keeps, cancels or moves the date (a change of the rule; not in a translation, which shares the rule) and writes its note. Empty outside editing and for a date of another page |
| `Venue x` | the venue page of an event (its field `venue`), or the page itself when it is a venue: `.Model`, `.Name`, `.Street`, `.PostalCode`, `.Locality`, `.Region`, `.Country`, `.Latitude`/`.Longitude` (`.HasGeo`), `.Website`, `.Address` (in one line), `.MapURL` (OpenStreetMap); `nil` without one, or where the visitor may not see it |
| `Address x` | the address of an event as it shows it: its own field `address`, else that of its venue page |
| `Webcal x` | the calendar of an overview or an event as `webcal://…`, to subscribe to (empty without `base_url`) |
| `ArticlePage (dict …)` | returns a page of the articles directly in a folder, the newest first, for an article overview: `source` (folder, default `/`), `type` (of the pages, default `article`; `episode` for the episodes of a podcast), `per_page` (10, max. 100), `page` (as with `Events`). Result: `.Items` (the models), `.Total`, `.Page`, `.Pages`, `.HasPrev`/`.Prev`, `.HasNext`/`.Next`, `.NewestFirst` (always: the older articles are on the following pages). Paging works as with the events, and a release takes along the images of every page |
| `Timetable (dict …)` | returns the events of a folder as a timetable, for a program: `source` (folder, default `/`, subfolders included), `type` (`event`), `place_field` (`location`), `places` (the order of the columns: a list, or a text with one place per line; the others follow by their first event), `start_field`/`end_field`, `from`/`to` (days, both included). A recurring event is in it with each of its dates: from its first one (or `from`) up to a year ahead (or `to`), at most 1000. Result: `.Days`, each with `.Date`, `.Places` (`.Name`, `.Column`), `.Times` (`.Time`, `.Row`: every time at which an event begins or ends), `.Items` (the events, as with `Events`, with `.Place`, `.Wide` when nothing else runs at their time, and `.Row`/`.RowEnd`, `.Column`/`.ColumnEnd`: the lines of a CSS grid whose first column holds the times and whose first row the places) and `.AllDay` (the events of the whole day, on each day they last); `.Skipped`. Makes the page time-dependent as `Events` does |
| `EventState x` | `upcoming` \| `running` \| `past` for an event model (empty for an invalid start); makes the page time-dependent exactly until the change of state |
| `When start end` | readable time range in German: "Sa., 24. Oktober 2026, 20:00–23:00 Uhr", across midnight, multi-day, all-day |
| `Fmt layout value` | `full`, `long`, `short`, `weekday`, `day`, `month`, `monthlong`, `year`, `time` (also of a time of day alone, a field `time`), `iso` (for `<time datetime>`), `dateiso`; otherwise a Go layout |
| `Page`, `PageURL n` | current page number; address of page `n` (keeps the release in audit mode) |
| `Now` | current time in the time zone of the site (makes the page time-dependent) |
| `Alt model ".ics"` | address of the same model in another format (`.ics`, `.json`, `.rss`); in audit mode with the release |
| `Abs "/path"` | absolute address with the `base_url` of the site (empty without `base_url`) |
| `EventLD model` | schema.org JSON-LD of an event for `<script type="application/ld+json">{{…}}</script>` |
| `FeedURL target` | the public address of the feed of an overview, absolute with the `base_url` (`https://…/index.rss`): the one podcast apps and feed readers subscribe to, to copy; empty for a page without a feed and without `base_url` |
| `FeedLink target` | the address of the feed on the server that shows the page (`/index.rss`, in the preview under its prefix), for a link to open it: in the editorial UI it shows the feed of the working tree; empty as with `FeedURL` |
| `FeedOf target` | the overview whose feed lists a page, such as the podcast of an episode (in the folder of the page or above it, as its index page or a page directly in it), for its cover and a link back; `nil` if there is none |
| `Chapters text` | the chapters of a recording from a text with one a line, when it starts and its title (`12:34 The interview`), in the order of their start: `.Start` (seconds), `.Time` (`12:34`), `.Title`; a line without a time is left out |

## Search

Every site can have a search of its own: a page of the type `search` (in the UI "Search page") anywhere in the site,
`/search.yaml` say. Once it is there, every page shows a search field in its head (the shipped themes in their header; a
theme of its own writes `{{.Env.SearchForm}}` there), and the search page shows what a query finds: its pages, and the
documents it offers as files (PDF, Word, PowerPoint, OpenDocument). Nothing to install: the index is part of Camus.

* **What it finds.** The title, the description, the tags and the author of every page, and its running text: the fields
  of the kinds text, textarea and blocks of its type and of its content elements (in columns too), without their marks;
  not its inherited areas, which other pages show as well. The title weighs most, then the tags, the description, the
  text (BM25F). Every word of a query must be in a page; where no page holds them all, the pages with some of them come,
  and the page says so.
* **How it finds.** Words in their forms ("Konzerte" finds "Konzert", "running" "run": the Snowball stemmer of the
  language of the page, 20 languages), without accents and umlauts ("zauberflote" finds "Zauberflöte", "Strasse"
  "Straße"), the beginnings of words ("versam" finds "Versammlung", from three letters on), the ends of compound words
  ("Versammlung" finds "Mitgliederversammlung", from four), and with typos: one in a word of four to seven letters, two
  from eight on. Words like "der", "und", "the" are left out of a query. The search page of a language finds the pages
  in that language (a translation of the search page, see [*Content in several
  languages*](SETUP.md#content-in-several-languages)).
* **Phrases.** Words in quotes (`"…"`, `„…“`, `«…»`) must stand one after the other, in that order and in one field (the
  title, the text), as in `"annual general meeting"`: each in its forms, but not as the beginning or the end of another
  word and without typos. Words like "the" count in a phrase. A quote not yet closed counts as words (they are being
  typed); a query can hold phrases and words besides them. A query counts at most ten words and ten phrases, each once,
  of its first 1000 letters.
* **Synonyms.** The words the search of a site takes for one another: a list of rules per language of the site, which
  who publishes the site sets under **Search** → **Synonyms**. `car, automobile, auto` on a line lets each find the
  others; `fruit => apple, pear` lets the words left of `=>` find those right of it, not the other way round; a line
  that begins with `#` is a note. Words may be taken together (`NYC, New York`): they count where they stand one after
  the other. A word of a query finds its synonyms in their forms, not their beginnings and not with typos; a page with
  the word itself comes a little before one with a synonym (a synonym counts 0.9). A word of a rule is never left out as
  one like "the" (`US, USA`); in quotes a word is taken as written, without its synonyms. The rules lie in the settings
  of the site (`fields.synonyms` of `_site.yaml`, per language a list of lines): the live site uses them once those are
  published, the preview of the search page at once. At most 1000 rules per language and five words taken together; a
  line that is no rule is refused when saved and named with its number (`GET`/`PUT /_camus/api/sites/{site}/synonyms`,
  the role `publisher` of the site to change them). Under **Found nothing** of the statistics, **Synonyms …** begins a
  rule with the query. The search of the editorial UI takes the words as written.
* **Documents.** The files of a site whose text it reads are found like its pages, each at its address: PDF (`.pdf`),
  Word (`.docx`), PowerPoint (`.pptx`) and OpenDocument (`.odt`, `.odp`), by their title and their text. Of Word the
  paragraphs, the footnotes and endnotes; of PowerPoint the slides in their order; not the headers and footers, the
  comments or the notes of a speaker. Their title is the one their details give them (the field `title`, **Title** in
  the media view, in every language of the site), else the name of the file; a hit names its format (`PDF`, `DOCX`). A
  file in the folder of a language is found in that language; one outside them, in a site of several languages, in each.
  A file whose rights expire (`expires`) is no longer found from the day after, a file a visitor may not open (in a
  protected folder) is not found by them; hidden files, the files of the library and those the server does not deliver
  (`media.extensions`) are not found at all. A PDF without text (a scan), a file of more than 64 MB and one that cannot
  be read are found by their title alone; of a long text the first 256 KB count, and of a file that takes longer than
  five seconds to read what was read until then; the reader of PDF follows no circle a file draws, and asks for no more
  memory than it may. Reading takes a while (a large PDF a second or so, when publishing), so a file is read once: a
  publish takes the text of the files that stayed the same over from the release before (by their SHA-256), and the
  editorial server remembers what it read (up to 64 MB of text).
* **What it leaves out.** Hidden files and folders, redirects, search pages, pages with `meta.noindex` ("Hide from
  search engines"), and the pages a visitor may not see (see *Protected pages*): not their title, not their text, not
  their number. Who has signed in finds the protected pages they may see. That is why an answer to a query (`?q=`) never
  comes from the cache and is sent with `Cache-Control: private, no-store`.
* **With the release.** A publish reads the pages of every site that changed since the release before (after the image
  variants, see *Publishing in the background* under [*Image variants*](CONCEPTS.md#image-variants)) and keeps their
  words in the release, in a tree of its own beside the content and the variants (`search`, per site a blob at
  `/<site>`); a site without changes keeps those of the release before. A live server builds the index of a site from it
  in memory when it is first asked (a site of a thousand pages takes a few MB): the search finds what the release holds,
  and a rollback takes the search back as well. The editorial server searches the working tree as it is saved (built
  again when something changed, checked at most every two seconds), the audit server the release it shows.
* **Read again.** A site without changes keeps the words of the release before only if the same version of Camus read
  them (a release names it, `search_version`): after an update the next publish reads every site again, as a new version
  may read a page differently (where nothing changed, **Publish anew …** under **Changes**). Above its views **Search**
  says how the search of the live sites stands: the release it belongs to, that it is missing (the live release was made
  before there was a search: visitors find nothing), or that another version read it. **Rebuild the search** (role
  `publisher`) reads every site again in any case and leaves the working tree out: a release of what is live, built on
  it, goes live once prepared, "Search rebuilt" in the history. It needs no approval, since its content is live already
  (`POST /_camus/api/search/rebuild`; `GET /_camus/api/search/live` says how it stands).
* **The search page.** Its fields: an introduction, the results on each page (`per_page`, 10, at most 50) and the text
  when nothing is found (else the theme's). `/search?q=concert&page=2` is the second page of the results. It is never in
  the sitemap or in the search.
* **While typing.** From the second letter the field shows the best pages below it, the words found marked:
  `/search.json?q=…&limit=…` (5, at most 20) answers with their title, passage and address (`X-Robots-Tag: noindex`),
  the script `/search.js` (the search page delivers it as well, a few KB, no library) shows them; the arrow keys choose,
  Enter opens, Escape closes. Without JavaScript the form opens the search page. A theme restyles the list
  (`.search-suggest`), or builds a form of its own from `{{.Env.SearchPage}}`, `{{.Env.SearchSuggest}}` and
  `{{.Env.SearchQuery}}`. Its search page shows `{{.Env.Search}}` (`Query`, `Total`, `Partial`, `Available`, `Hits` with
  `URL`, `Title`, `Snippet` (the words found in `<mark>`), `Date`, `Type`, `Format` (of a document: `PDF`, `DOCX`; empty
  for a page), and `Page`, `Pages`, `Prev`, `Next`); a theme without a view `search.full.gohtml` of its own shows the
  one of the built-in theme. The suggestions name the format of a document as well (`format` in the JSON).
* **In the editorial UI.** **Search** in the rail finds the pages of every site, or of one, as they are saved, also
  those the search of a site leaves out ("Not in the search of the site"), and opens them in the editor; a document it
  opens in the media view, its format beside it (`GET /_camus/api/search?q=…&site=…&offset=…&limit=…`, role `editor`).
* **What visitors search for.** With `search.statistics.dir` the live servers count the searches per day, site and
  query: how often, and how often nothing was found (a day of the time zone of the site, as for the *Visitor
  statistics*). Nothing about the visitor is kept, no address, no time of day, no browser; a query that looks like an
  e-mail address or a number (five digits or more, a phone number, an IBAN) is counted without its words, and so is one
  more once a day of a site has 10,000 different queries, so that a client that searches for something new again and
  again fills no memory. A page of the results after the first, and the suggestions while typing, are not counted. Each
  replica writes a file of its own every minute (`<dir>/<day>/<host name>.json`), so all of them can share the directory
  (a volume `ReadWriteMany` in Kubernetes, see `deploy/k8s`, or a bucket, see [*Object storage (S3, Azure Blob Storage,
  Google Cloud Storage)*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage)), and removes the
  days older than `keep_days`. The editorial server reads it: **Search** → **What visitors search for** shows the
  queries searched most and those that found nothing, for 7, 30 or 90 days, each a link to what the pages say now, and
  one that found nothing to begin a rule of the synonyms with (`GET /_camus/api/search/statistics?days=…&site=…`).

```yaml
# camus.yaml of the live and the editorial servers
search:
  statistics:
    dir: /data/search-statistics   # the live servers write, the editorial server reads; without it nothing is counted
    keep_days: 90                  # the default
```

The metrics `camus.search.requests` and `camus.search.duration` count every search (see [*Metrics and
traces*](OPERATIONS.md#metrics-and-traces-opentelemetry)).

## Visitor statistics

How the live sites are visited, for their editors: the live servers count it, the editorial UI shows it under
**Statistics** (in the rail, for every editor) and in the editor of a page ("Viewed 12 times in the last 30 days", a
link to its views and its visitors day by day). Camus sets no cookie for it and asks no service of others, adds no
script to the pages unless a site wants its own (see *The script of the statistics* below), and it keeps nothing that
points to a person:

* **Page views**: a `GET` of a page in its full view (not its `.json`, `.ics` or `.rss`) that the page answered (`200`,
  or `304` for one the browser had), from a browser. Programs (crawlers, link previews, monitors, health checks: told
  from the User-Agent as in the access log, see [*Log*](OPERATIONS.md#log)) and what a browser fetches ahead in case it
  is clicked (`Sec-Purpose: prefetch`) are left out, and so are redirects, a protected page shown to somebody not signed
  in, and everything the editorial server shows.
* **Programs posing as a browser**: many programs that fetch pages send the User-Agent of a browser, but not the headers
  a browser sends when somebody opens an address. A view (and a file opened, an address that does not exist) counts only
  with `Accept-Language`, which every browser sends, and, where the browser sends it, `Sec-Fetch-Mode: navigate` (not
  `cors` or `no-cors`, as for a script or an image): Chrome since version 76 (and Edge, Opera, Samsung Internet and the
  others built on it) and Firefox since 90 send it over HTTPS, to this server or to the proxy in front of it
  (`X-Forwarded-Proto: https`); not over plain HTTP, and Safari and the browsers of iOS need not send it. The requests
  left out count in the metric `camus.analytics.posing` (see [*Metrics and
  traces*](OPERATIONS.md#metrics-and-traces-opentelemetry)). A proxy or CDN in front of the live servers must therefore
  pass `User-Agent`, `Referer`, `Accept-Language` and the `Sec-Fetch-*` and `Sec-Purpose` headers on (for CloudFront: an
  origin request policy that forwards them, not just `User-Agent` and `Referer`); one that drops them makes every view
  look like a program's: the views fall, and `camus.analytics.posing` rises.
* **Visitors**: per day and site, estimated from a hash of the address of the client, its User-Agent and the site, with
  a salt of the day. The live servers share the salt (`salts/<day>` in the directory, `salts/<day>.<time zone>` for a
  site outside UTC, such as `salts/2026-11-30.Europe.Berlin`) and delete it once the day is over in that time zone: from
  then on nobody can tell whose a hash was, not even who has the files. Not even the hashes are kept: they go into a
  sketch (HyperLogLog, 4096 registers, about 1.6 % off for many visitors and exact for a few) that tells how many
  different ones there were, not which. A visitor who comes on three days counts on each of them; a report of several
  days sums them up. Every page has such a sketch as well (its visitors), and so has every event; a sketch of few
  visitors keeps only the registers they reached, a few bytes each. Behind a proxy the address is the one it names in
  `X-Forwarded-For` (with `trust_forwarded_host` and `trusted_proxies`, as for the login); otherwise every visitor
  shares the address of the proxy, and only the User-Agent tells them apart.
* **Visits**: a visit begins with a view that did not come from a page of the site (no referrer, another site's, a link
  in an e-mail), and goes on with the views that did: their referrer names the page the visitor went on from (on the
  hosts of a further language, see [*Sites*](SETUP.md#sites), the page in the folder of the language). The pages visits
  began with are the *entries*; the views of a page less the views whose referrer it was are the visits that ended there
  (*exits*; a page left in two tabs counts once). The *bounce rate* is the share of the visitors of a day who went on
  from no page to another (a second sketch, of the visitors who did); that of an entry page, the share of the visitors
  who came to the site there and went on to no other page (two more sketches per page, of the visitors who entered there
  and of those who went on from it). None of this keeps anything of a visitor from one view to the next, so it holds as
  well when their views reach different replicas. How long a whole visit lasted is not known. A page with a form for
  visitors (a subscribe page, an account page) names only the host of the site as the referrer of its links
  (`Referrer-Policy: strict-origin`, so that the key of a link of an e-mail stays in its address): a visit going on from
  there goes on from the home page.
* **Time on a page**: estimated from the gap between a view and the next view of the same visitor that came from that
  page. For it a live server keeps the hash of a visitor with the page they got last and when, in memory only (never
  written), for 30 minutes at most and for at most 100,000 visitors at a time; a new day, with its new salt, clears it.
  A gap of more than 30 minutes tells no time, nor does the page a visit ends with (nothing follows it), nor a view that
  reaches another replica than the one before: with several replicas fewer views tell a time, but those that do are not
  biased. **Statistics** shows the average of the views that told one, of the site and of each page. With the script of
  the site, the time measured in the browser counts instead.
* **Events**: a file of the site (a PDF, say) that a visitor opened or saved through a link (`Sec-Fetch-Dest: document`,
  or a link with `download`; from a browser that does not say, every file but images, styles, scripts and fonts), sent
  whole: not an image a page shows, a video it plays or a frame, nor a variant of an image or a part of a file after its
  beginning. And the forms of the visitors that were taken: a subscription, a registration, a sign-in (see *Visitor
  accounts* and *E-mail subscriptions*), with the page they were sent to.
* **Where they came from**: the host of the page whose link they followed (without `www.`, and none of the site's own
  hosts), or the `utm_source` of the address; its `utm_campaign` is the campaign. Nothing else of the referrer or of the
  query is kept, and a source or a campaign that looks like an e-mail address or a number is not counted.
* **Devices**: desktop, mobile phone or tablet, told from the User-Agent, which is not kept (an iPad that asks for the
  pages of a desktop says it is a Mac, and counts as one).
* **Addresses that do not exist**: what got the not-found page of the site (see *Search engines*): a link to correct, a
  redirect to set. An editor of the site makes it in its row (**Redirect …**, **Gone (410)**, see *Search engines*);
  the UI marks an address that has a page by now.

A day of a site keeps at most 10,000 pages, 1,000 events, 500 addresses, 500 sources and 200 campaigns; what comes later
is counted without its name. A day is one of the time zone of the site (`timezone` in its definition, UTC without one),
whatever the clock of the server says: a site in `Europe/Berlin` counts on a new day from midnight in Berlin, and a
report ends with today of its site (one of every site with the latest today among them). Each live server keeps the
counts of the days in memory (up to three at once: at midnight in Berlin it is still the day before in New York) and
writes them every minute and when it stops (`<dir>/<day>/<host name>.json`; after a restart it goes on from there), so
all of them can share the directory (a volume `ReadWriteMany` in Kubernetes, see `deploy/k8s`, or a bucket, see [*Object
storage (S3, Azure Blob Storage, Google Cloud
Storage)*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage)); they delete the days older than
`keep_days`. The editorial server reads the files of every replica and keeps what it read until a file changes:
**Statistics** shows the page views, the visits, the visitors and the bounce rate of 7, 30 or 90 days, of every site or
of one, day by day, the goals, the pages viewed most with their visitors (each a link to the editor), those visits began
and ended with, the files opened and the forms sent, the sources and campaigns, the devices, and the addresses that do
not exist (`GET /_camus/api/analytics?days=…&site=…`, role `editor`; with `&path=` the file of a page, its views and
visitors day by day). Each of these lists can be downloaded whole as CSV, not only the rows shown (`&format=csv&list=`:
`days`, `pages`, `entries`, `exits`, `events`, `goals`, `not_found`, `sources`, `campaigns`, `devices` or `sites`):
UTF-8 with a byte order mark, so that spreadsheets read it right, the heads in English, and a cell that begins like a
formula (`=`, `+`, `-`, `@`) with an apostrophe before it, since a campaign of an address may be anything.

**Goals** are what the visitors of a site are to do: view a page (the one after a purchase), open a file, subscribe,
send a form, write a comment, register, sign in. They are part of the definition of the site (see
[*Sites*](SETUP.md#sites)), and who publishes the site sets them under **Statistics**
(`PUT /_camus/api/analytics/goals?site=…`):

```yaml
# site-store/kulturkreis.yaml
goals:
  - {name: Tickets, page: /tickets/thanks}             # a page
  - {name: Events, page: /events/*}                     # any page under /events
  - {name: Booklet, event: download, path: /media/program/*}
  - {name: Newsletter, event: subscribe}                # on any subscribe page (event: download, subscribe, form, comment, register, sign-in)
  - {name: Shop, event: outbound, path: shop.example.org}  # a link to another site followed, with the script (see below)
```

A goal counts the visitors who reached any of its pages or events on a day (each once: their sketches merge) and how
often it was reached; its conversion rate is the share of the visitors of the site. Only the editorial server reads the
goals, from what the live servers counted anyway: a new goal counts the days before it as well. A link to another site
is named by its host, which takes every link to it, or by its host and path (`example.org/tickets/*`), without the
scheme and `www.`.

```yaml
# camus.yaml of the live and the editorial servers
analytics:
  dir: /data/analytics   # the live servers write, the editorial server reads; without it nothing is counted
  keep_days: 90          # the default
```

**The script of the statistics** is off by default. Who publishes a site sets it under **Statistics**
(`PUT /_camus/api/analytics/script?site=…`, `analytics_script` in the definition of the site) in one of three ways, and
it goes live with the next publish of the site:

* `consent`: the script asks every visitor first, at the foot of the page, and measures only after a yes (see *Consent*
  below);
* `tool`: a consent tool of the site asks, and tells the script the answer;
* `always`: it measures without asking.

The live servers then put `<script src="/-/analytics.js?v=…" data-path="…" defer>` before the `</head>` of every
page in its full view (before the ETag is made of the page, so that a browser asks for it anew), with the words of the
question as data attributes where it asks; and the script tells them, with `navigator.sendBeacon` to
`POST /-/analytics`:

* how long the page was shown (not behind another tab, not in a window minimized), whenever it is hidden; the first time
  counts as a view with a time. This time counts instead of the one estimated from the next view, of the page and of the
  site, and the page a visit ends with tells it as well; a page counts 30 minutes at most each time.
* the links to other sites followed from it (a click, the middle button, the keys), by their host and path, without
  `www.`, the query and the fragment: events `outbound` (**Links to other sites** under **Statistics**), which a goal
  can name.

The script sets no cookie; where it asks, it keeps the answer in the browser, nothing else. A browser with Global
Privacy Control (`navigator.globalPrivacyControl`, `Sec-GPC: 1`) is not asked and sends nothing, and the server takes
nothing from it. The server takes what it is told only for a site with the script, from a browser (not a program), with
an `Origin` of the site, and for a page it counted a view of that day: anybody can send anything, but it makes no page
of its own. With several replicas, a page not viewed that day at the replica that gets what the script tells gives no
time there.

### Consent

Whether the visitors have to agree to the script first is for whoever runs the site to judge. In the EU, a script that
makes the browser send something counts as access to the device of the visitor (EDPB Guidelines 2/2023 on the technical
scope of Art. 5(3) of the ePrivacy Directive), and in Germany § 25 TDDDG asks for consent to it unless it is strictly
necessary for the service the visitor asked for, which a statistic hardly is. The counting without the script reads
nothing from the device and goes on either way.

With `consent` the script asks at the foot of every page, in the language of the page, until the visitor answers: a bar
over the bottom of the window, not over the page, with **Accept** and **Decline** alike and a link to the privacy page
of the site. Before the yes it measures and sends nothing; from the yes on it measures the page from then. The answer,
yes or no, stays in the browser for a year (`localStorage`, `camus-analytics-consent`, on every host of the site by
itself), then the script asks again; after a no it does not ask again by itself. A link to `#camus-consent` in a page
(in Markdown `[Statistics](#camus-consent)`, say on the privacy page) or an element of the theme with
`data-camus-consent` shows the question again, the answer so far pressed, and so does a page opened at `#camus-consent`.
A browser that keeps nothing for the site is asked on every page.

What the question says is set under **Statistics** for each language of the site (`analytics_consent`): the privacy page
it links to (`/privacy`, or `/privacy#statistics`; a language without one links to that of the default language, on the
hosts that serve it), and, if the site wants, a question in its own words (at most 500 characters). Without them it asks
"May we measure how long you view our pages and which links to other sites you follow? Nothing identifies you.", and has
no link. The question of Camus, the buttons, the link and the name of the bar for screen readers come from `site.yaml`
of the language packs, in English where a pack has none.

```yaml
analytics_script: consent
analytics_consent:
  en: {privacy: /privacy#statistics}
  de: {privacy: /de/datenschutz#statistik, question: "Dürfen wir messen, wie lange unsere Seiten gelesen werden?"}
```

The bar takes the font of the page and its colors (`Canvas`, `CanvasText`: light or dark as the `color-scheme` of the
theme). A theme changes it with `--camus-consent-background`, `--camus-consent-color`, `--camus-consent-border` and
`--camus-consent-button`, or with rules of its own for `.camus-consent`, `.camus-consent-question` and
`.camus-consent-answers` (those of the script weigh nothing: `:where()`). The script brings them as a constructed style
sheet, which a Content-Security-Policy without `'unsafe-inline'` lets through.

With `tool` a consent tool of the site (Usercentrics, Cookiebot, Klaro, Borlabs …) asks, as it does for the rest of the
site, and tells the script the answer on every page; until it hears a yes, the script measures nothing, and it keeps
nothing itself:

```js
window.camusAnalyticsConsent = true;   // before the script runs (it is loaded with defer)
window.CamusAnalytics?.consent(true);  // after; false takes the yes back
```

`CamusAnalytics.consent` is there under Global Privacy Control as well, and changes nothing then. Camus keeps no record
of who agreed when: the answer stays in the browser of the visitor, and the server learns only what the script sends
after a yes. Whether the site has to be able to prove a consent (Art. 7(1) GDPR), and how, is for whoever runs it to
judge; consent tools keep such records, one reason for `tool`.

What a CDN or a cache in front of Camus answers never reaches the live servers and is not counted. The visits, the
visitors, the events and the goals are metrics as well, which the dashboard *Camus visitors* shows in Grafana (see
[*Visitors in Grafana*](OPERATIONS.md#visitors-in-grafana)).

## Search engines

What Camus does so that search engines find every page once, read what it is about, and leave out what should stay out.
Most of it needs the public address of the site, `base_url` in its definition (see [*Sites*](SETUP.md#sites)): a
sitemap, a canonical address and the picture of a shared link are absolute addresses.

* **One address per page.** `/posts/`, `/posts.html` and `/posts/index` lead to `/posts` for good (301),
  `/posts/index.json` to `/posts.json` (the JSON of the home page stays `/index.json`), a file with a slash at the end
  to the file; the query comes along, and a preview keeps its prefix. It happens after the check of `access` and the
  blocker, so a redirect never tells that a page exists that the visitor may not see. `GET` and `HEAD` only.
* **One host per site.** With `base_url`, the live server sends every other host of the site (`www.…`, a subdomain of a
  wildcard, any address of the default site) to the host of `base_url`, with path and query (301). Only the host counts,
  never the scheme: `http` → `https` is the job of the proxy in front, and comparing it here would send requests round
  in a circle behind a proxy that does not say `X-Forwarded-Proto`. The host of `base_url` must lead to the site itself,
  as one of its hosts or as a host the default site takes; otherwise `base_url` is left out and named as a problem (see
  the checks under "Sites"). **Behind a CDN or a proxy** it must pass on the visitor's host (`Host`, or
  `X-Forwarded-Host` with `trust_forwarded_host`): a proxy that asks with a host of its own is sent back to `base_url`
  again and again. The editorial and the audit server leave the host alone.
* **`/robots.txt`** lets every crawler read everything and names the sitemap (with `base_url`). A site with
  `block_ai_crawlers: true` in its definition (**Keep the crawlers of AI models out** in its dialog under **Sites**)
  asks, in a group of its own before, the crawlers that collect texts and images for training AI models to read nothing
  (`GPTBot`, `ClaudeBot`, `Google-Extended`, `CCBot` and others, `render.AICrawlers`); search engines and the fetchers
  of assistants that open a page because somebody asked about it read on. It is a request, which a crawler may ignore.
  A site that wants other rules puts a file `robots.txt` of its own into its root (uploaded like a medium); it is served
  instead.
* **Redirects and what is gone.** A page of the type `redirect` sends on to `fields.target`, a page of the site
  (`ref:/…`) or a web address, with `fields.status` 301, 302, 307 or 308; with 410 it has no target, and the address
  answers with the not-found page of the site and the status `410 Gone`, which search engines take as gone for good.
  With `fields.below: true` it stands for every address below it that leads to no page or file of its own: `/old.yaml`
  with the target `ref:/new` sends `/old/a/b` to `/new/a/b`, with the query, or answers 410 for it. Moving a folder
  with a redirect leaves such a page at its old address (`POST /_camus/api/files/move`, `leave_redirect`), and the
  statistics make one for an address not found (`POST /_camus/api/sites/{site}/redirects` with `address`, `target`,
  `status` and `below`; role `editor`, refused where a page is at the address already). A 410 is not counted among the
  addresses that do not exist.
* **`/sitemap.xml`** ([sitemaps.org](https://www.sitemaps.org/protocol.html)) lists every page that anonymous visitors
  see, at its address, sorted (the same pages give the same bytes). Left out are hidden files and folders, redirects,
  pages with `meta.noindex`, pages that their `access` (see *Protected pages*) or the blocker refuse to anonymous
  visitors, and a folder page that a page of the same name shadows (`b/index.yaml` beside `b.yaml`). Without `base_url`
  there is none (`404`). It is cached with the release like a page. Each address says when the page last changed
  (`lastmod`): since when it is live as it is. Every activation keeps that for every file of its release
  (`Activation.Times`, a tree of its own beside the release, written only where a folder changed): the time of the
  activation for what is new or changed against the release live before, else the time kept there. So it is the time a
  change went live, also after an approval or at a scheduled time, and a rollback changes it for what it changes; the
  first activation after an update counts every file from itself. The editorial server names when the file was saved. A
  sitemap holds at most 50,000 addresses; a site with more makes `/sitemap.xml` a **sitemap index** of its parts,
  `/sitemap-1.xml` to at most `/sitemap-50.xml`, each with the time its newest page changed.
* **The head of a page:** `{{.Env.Head .Model}}` in the layout of a theme, after the `<title>`, writes the canonical
  address (`<link rel="canonical">`; on a page of a list after the first with `?page=N`, the page it really shows), the
  description, `<meta name="robots" content="noindex">` for a page that asks for it, the address of the feed of an
  overview (see "Feeds and social networks"), and the Open Graph tags of shared links: `og:type` (`article` for
  articles, otherwise `website`), `og:site_name`, `og:title`, `og:description`, `og:url`, `og:image` with
  `og:image:width`/`height` and `og:image:alt`, `article:published_time` (the date of an article) and `twitter:card`.
  Two options, `(dict "site_name" … "image" …)`: the name of the site (default: `Env.SiteTitle`) and the
  picture for a page without one of its own. The picture is `fields.image` of the page as a variant about 1280 pixels
  wide, raster images only (services show no SVG), cut to the shape services show (40:21, that is 1200 × 630) around its
  focal point instead of theirs around the middle (an image with `whole: true` is set into it whole instead, see
  `fit=contain`, and so is an upright one without a focal point); 40:21 is allowed besides `media.variants.ratios`
  unless crops are off. The picture of the theme (a logo, say) stays whole. Every value is escaped. All shipped themes
  call it (Aurora with its `site_title` and hero image, Stage with its `site_title` and logo).
* **Structured data (schema.org).** `Head` also writes JSON-LD (`<script type="application/ld+json">`, with `base_url`):
  below the home page the trail to the page (`BreadcrumbList`, the pages above it as `Env.Ancestors` finds them); for an
  article an `Article` (headline, description, `datePublished` from `meta.date`, `author` from `meta.author`, the
  picture as for `og:image` but whole, the publisher); on the home page of a language the site (`WebSite`) and who
  publishes it (`Organization`: the name of the site, its address and, with the option `"logo"`, its logo, also SVG).
  The themes with a logo setting pass it (`"logo" .Settings.logo`); `"structured_data" false` turns it off for a theme
  that writes its own. An event page adds its `Event` (`Env.EventLD`) beside it.
* **Metadata:** every page has two shared meta fields (see Metadata). `description` is what search results and shared
  links show; without it the short description (`fields.teaser`) or the introduction of an overview (`fields.intro`)
  stands in, cut to about 160 characters. `noindex: true` keeps the page reachable but out of search engines: the header
  `X-Robots-Tag: noindex`, the tag in its head, and the sitemap and the search of the site (see "Search") leave it out.
  Events and event overviews have no metadata section; a `meta.noindex` in their YAML counts all the same.
* **Fragments:** another view of a page than the full one (`?view=teaser`, `?view=card`) is sent with
  `X-Robots-Tag: noindex`.
* **Languages:** a page with versions in other languages names them in its head (`hreflang`, the default language also
  as `x-default`), and the sitemap names them with its address (see [*Content in several
  languages*](SETUP.md#content-in-several-languages)).
* **The not-found page (404).** A browser that asks for an address the site does not have (`GET` or `HEAD` with
  `text/html` in `Accept`, no `.json`, `.ics`, `.rss` or `.js`, no theme file) gets the site's not-found page with the
  status `404`, in the layout of its theme; whatever else is missing (asked for by a script, an image, a `.json`) stays
  a plain `404`. The page is `_404.yaml` in the root of the site, a hidden page like `_navigation.yaml`: type `page` or
  any other the site has, its text and elements free, published like every page and never served at an address of its
  own. Without it Camus shows a built-in one ("Seite nicht gefunden", a sentence and a link to the home page). In the
  content list the root has a row **Not-found page**: for a site without its own it says *built in*, and **Adjust**
  makes `_404.yaml` from the built-in one and opens it; the preview of the form shows it at an address the site does not
  have, with the draft. The page is the same for every missing address and is cached once per release, not once per
  address (anybody can make up addresses without end): its templates see `.Env.NotFound` and the page's own path, never
  the one asked for, and `Env.Head` leaves out its canonical address. A `_404.yaml` that is no page (a redirect, say)
  gives the plain `404`. The demo site `kulturkreis` has one of its own. On a site with a search `{{.Env.SearchForm}}`
  marks its form on the not-found page (`data-search-address`), and the script of the search puts the words of the
  address that was not found into the empty field (its last part with a letter in it, without an ending, hyphens as
  spaces): the browser knows the address, the page does not. The theme Stage shows that search below the text of the
  page instead of in its header.
* **Editorial and audit server:** every answer (pages, media, the UI, the login) carries
  `X-Robots-Tag: noindex, nofollow`, and their `/robots.txt` turns every crawler away, should one of them be reachable
  from the internet. The working tree, drafts and old releases never turn up in a search.

## Feeds and social networks

An article overview and an event overview have a feed (RSS 2.0) at their address with `.rss`: `/posts.rss`,
`/program.rss`, and `/index.rss` for an overview that is the home page. Feed readers subscribe to it, and the services
that post to social networks (n8n, Make, Zapier, IFTTT, Buffer …) take every new entry from it to Instagram, Facebook,
Mastodon or Bluesky. Camus itself holds no access to these networks.

* **The entries.** An article overview gives the articles of its folder, the newest first (by `meta.date`), an event
  overview the events of its phase in its order (the upcoming ones; an archive the past ones); at most 100 each,
  whatever the overview shows on a page (`per_page`).
* **Overviews of extensions:** a type of an extension has a feed with `feed: {types: [episode]}` in its definition. It
  lists the pages of these types in the folder of its field `source` (in its own folder without one), the newest first
  by `meta.date`, at most 100. Only a type has one, not an element. A podcast is such an overview (see *Podcasts*
  below).
* **An entry** has its title, its address (`link`), a `guid` that stays (the `UID` of the calendar: it depends on the
  site and the path of the file, so a new title makes no new entry), `pubDate` (`meta.date`; events have none, their
  start is no date of publication), `dc:creator` (`meta.author`), `category` (`meta.tags`, and `fields.category` of an
  event), and as `description` the summary of the page in full (what the head of a page cuts to 160 characters). The
  text of an event begins with when and where ("Sa., 24. Oktober 2026, 20:00 Uhr · Stadthalle"), so that a post says it.
* **The picture** is `fields.image` as a JPEG about 1280 pixels wide, as `<enclosure>` and as `<media:content>` (with
  `image_alt` as `media:description`): the services take JPEG everywhere, Instagram nothing else. Raster images only, an
  SVG gives no picture; without image variants it is the original.
* **Its shape** is one every service takes. Instagram takes 4:5 (upright) to 1.91:1 (wide) and refuses the rest, so a
  picture narrower or wider, a poster say, is set whole into 4:5 or 40:21 on a blurred copy of itself
  (`ar=4x5&fit=contain`, see [*Image variants*](CONCEPTS.md#image-variants)) instead of being cut, and keeps all it
  says. One between them stays as it is, and so does every picture while crops are off. The length of the enclosure is
  `0`: it is not known before the picture is made, and the RSS Best Practices Profile asks for `0` then. RSS and not
  Atom, because the services read the picture of an entry from these two tags, which Atom does not have.
* **New entries:** a service should recognize them by their `guid`. One that goes by the date alone misses the events,
  which have none.
* **Finding it:** `Env.Head` names the feed in the head of an overview
  (`<link rel="alternate" type="application/rss+xml">`), so a feed reader or a service finds it from the address of the
  overview. Its title is that of the overview and the name of the site (`site_title` of the settings, otherwise its
  `title` in the site store, otherwise its name there).
* **`base_url`:** a feed holds absolute addresses only. Without `base_url` it is a `404`, and the head names none.
* **Like the overview:** cached with the release, the same content gives the same bytes (no `lastBuildDate`), the feed
  of upcoming events is valid until the next change of state; a path rule on `/posts` covers `/posts.rss`, and
  `/posts/index.rss` leads to `/posts.rss`.

### Podcasts

A feed whose entries have a field `audio` is a podcast: podcast apps (Apple Podcasts, Spotify, Overcast, AntennaPod …)
subscribe to it, and it is what directories such as Apple Podcasts and Spotify are given to list the podcast. The
extension `podcast` brings the types for it (see [*Shipped extensions*](CONCEPTS.md#shipped-extensions)); another
extension gets the same feed by naming its fields the same way. The feed then has the namespaces of Apple (`itunes:…`),
which every podcast app reads, and of Podlove Simple Chapters (`psc:…`).

* **The episode:** `audio` is its file, as `<enclosure>`: a file of the site or of the library (`ref:/media/…`,
  `lib:/…`) with its length in bytes, or the address of one at a podcast host (`https://…`), whose length is not known
  (`0`). Its type goes by its ending: `audio/x-m4a` for `.m4a` (as Apple names AAC), `audio/mpeg` for MP3 and for a file
  of an unknown kind. `duration` (`42:17`, `1:02:03` or seconds) becomes `itunes:duration` in seconds, `episode` and
  `season` its number, `episode_type` (`full`, `trailer`, `bonus`) its kind; `explicit` marks content not meant for
  children, `image` is its own cover. Its date (`meta.date`) dates it and sorts the episodes, its summary is its
  `description`. A page without audio, or whose file is not there, is an entry like that of an article.
* **The chapters:** `chapters` is a text with one a line, when it starts and its title (`12:34 The interview`); they go
  into the feed as Podlove Simple Chapters, which podcast apps show, and `Env.Chapters` reads them for a player that
  jumps to them.
* **The show** is the overview: its title and summary, `image` (the cover), `author` (who makes it; the name of the site
  without one), `email` (in `itunes:owner`: directories send their questions to it and check with it whose the podcast
  is), `category` and `subcategory` (of Apple Podcasts, written as Apple writes them: `Society & Culture`,
  `Documentary`), `explicit` (`false` without it), `show_type` (`episodic`, the newest first, or `serial`, to be heard
  in order), `copyright`.
* **The cover** is the image as a square JPEG 3000 pixels wide (Apple asks for 1400 to 3000), as wide as the image
  variants allow (without them the original); a vector graphic (SVG) gives none. The cover of an episode likewise.
* **For a theme:** `Env.FeedURL` gives the public address of the feed, to copy into a podcast app, `Env.FeedLink` its
  address on the server that shows the page, for a link that opens it (in the editorial UI the feed of the working
  tree), `Env.FeedOf` the show of an episode (for its cover and a link back), `Env.Chapters` the chapters,
  `Env.ArticlePage` with `type: episode` the episodes page by page. The audio is served like any media file and answers
  a request for a part of it (`Range`), as players ask when they seek.
