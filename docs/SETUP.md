# Setting up Camus

**English** · [Deutsch](SETUP.de.md)

How Camus is set up for the people who work with it: how the editors sign in (built in, through Google, Keycloak and
other services, with a second factor and passkeys), their accounts, roles and groups, the e-mails they get, and what
keeps it all safe; then the sites and their content in several languages. How to try Camus, the [README](../README.md)
says; what the sites give their visitors, [SITES.md](SITES.md); how Camus runs, [OPERATIONS.md](OPERATIONS.md).

## Login and users

Camus has a **built-in login** (name and password): no additional software, no database, no gateway. The same accounts
can also sign in **through Google, Keycloak or another OpenID Connect service** (providers, see below); their roles are
always granted in Camus, to the account or to its **groups**, into which a provider may put people by a claim (see
*Groups*). The alternatives are an upstream OIDC gateway (header mode) and, for local development only, a fixed
development user. **The shipped example configuration starts in development mode** so that you can get going without any
set-up; for the built-in login it is enough to comment out `dev_user`. Which kind applies is set in `authz`:

| Kind | when active | what for |
|---|---|---|
| **built-in** (`authz.local`) | editorial and audit mode, **automatically**, as long as neither `user_header` nor `dev_user` is set (or `local.enabled: true`) | the default for real use: quick to start, small teams; with `authz.providers` also through Google or Keycloak |
| **header** (`authz.user_header`) | only when `user_header` is set **explicitly** | OIDC through kgateway/oauth2-proxy; the groups in the header are groups and roles |
| **development** (`authz.dev_user`) | only when set; **this is how `configs/camus.yaml` is shipped** | local without a login; switches the built-in login off |

### Header mode has no default value

It used to apply `X-Auth-Request-User` automatically; where no gateway sat in front, any client could have claimed to be
an administrator with `X-Auth-Request-Groups: admin`. Whoever uses header mode now sets `user_header` (and
`groups_header`) explicitly; the gateway must still strip these headers from incoming requests. Its e-mail address comes
from `email_header` (default `X-Auth-Request-Email`, as oauth2-proxy passes it on), a name to show from `name_header`
(no default, e.g. `X-Auth-Request-Preferred-Username`); the editorial server sends its e-mails to that address (see
*E-mails to the editors*).

**Development mode turns every request into an administrator** and is therefore guarded: the server **refuses to start**
when `dev_user` is set and it listens on an address that other machines can reach (e.g. `:8080`; the example
configuration uses `127.0.0.1:8080`), unless `authz.dev_allow_remote: true` is set. In **live mode `dev_user` is
ignored** (it would show every protected page there, see [*Protected pages*](SITES.md#protected-pages)).

### First start
Without development mode: if there is no account yet, Camus writes a link to the log at start:
`http://localhost:8080/_camus/setup?token=…`, at the address of `editorial.url` where it is set. The key is valid only
for this process and only until the first account exists; whoever operates the server can create the first
administrator, nobody else (attempts are throttled). Without a browser: `CAMUS_ADMIN_USER` and `CAMUS_ADMIN_PASSWORD`,
or `CAMUS_ADMIN_PASSWORD_FILE` with the file of the password (containers, automation) or
`camus user add <name> -role admin`. After that the UI redirects browsers that are not signed in to `/_camus/login`
(with a return address); API calls get `401`.

### Accounts and roles
Administrators manage accounts in the UI under **Users** or in the terminal with
`camus user list|add|passwd|roles|email|providers|reset-second-factor|disable|enable|delete` (the terminal also acts on
a running server). A password is never a command line argument: either Camus generates a **one-time password** (shown
once, stored nowhere) or it comes through `-password-stdin`. An account with a one-time password has to change it at the
first login; until then there is only "My account".

**Forgot your password?** Where the editorial server sends e-mails (`mail.from`) and knows its address
(`editorial.url`), the sign-in page offers *Forgot your password?*: whoever types the name of their account or its
e-mail address gets a link by e-mail, in the language of the page, that sets a new password, valid for an hour and once.
The answer is the same whether there is such an account or not. Only an account with a password, an e-mail address and
no lock gets a link; one that signs in through a provider gets no password this way. The link always leads to
`editorial.url`, never to the host a request names, so a forged `Host` header cannot send it elsewhere. The new password
ends every session of the account and every older link, and it does not sign in: the sign-in that follows asks for the
second factor as always, so a mailbox alone opens no account that has one. An address asks at most 5 times in 15
minutes, an account gets at most 10 links in that time; the audit records the new password as a change of the account by
itself, `via: reset_link`. `authz.local.password_reset: false` switches it off.

**How are roles assigned?** Roles are names on the account; an administrator grants them in the UI or in the terminal.
The standard roles:

| Role | may |
|---|---|
| `editor` | content, media, preview, direct editing, restoring, submitting changes for approval (no publishing; theme files and a site's `_site.yaml` stay with `admin`) |
| `publisher` | publish, approve or reject what others submitted (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)), roll back, save settings |
| `auditor` | use the audit server (earlier states) |
| `translator` | translate the texts of Camus into every language but English in the editorial UI; `translator-<code>` (`translator-fr`, `translator-pt-br`) into one (see [*Translating in the editorial UI*](EDITORIAL.md#translating-in-the-editorial-ui)) |
| `moderator` | moderate the comments of the visitors of the sites it works in, without seeing the content (see [*Comments*](SITES.md#comments)); the publishers of a site moderate its comments as well |
| `admin` | everything, including users, uploading and choosing themes, maintenance |

Whoever only decides about requests for approval needs no `editor` (see [*Four-eyes
approval*](CONCEPTS.md#four-eyes-approval)), nor does whoever only translates.

Further roles (e.g. `staff`) are possible and meant for protected pages (see [*Protected
pages*](SITES.md#protected-pages)). Roles are read from the account and its groups on **every request**: a change takes
effect at once, also for running sessions (no logout needed). An account without a role may sign in, but may do nothing
(the UI says so). In header mode the groups of the gateway are groups and roles at once, one to one (`dev_groups` gives
the development user some).

### Groups
A **group** is a team of accounts that carries roles: whoever is in it has its roles **on top of their own**, read
afresh on every request like those. Administrators manage groups under **Users → Groups** (name, title, description,
roles, members); a workspace can name groups among its members (see [*Workspaces*](CONCEPTS.md#workspaces)). An account
gets into a group in two ways, which can be mixed:

* **By an administrator:** in the dialog of the group (its members) or of the account (its groups).
* **By a provider** that maps groups (see below): at **every sign-in** through it, the provider says which groups the
  person is in, and Camus takes that over for this provider: the account joins the groups whose value is in the claim
  and leaves those whose value is gone. Only the provider changes these memberships; the UI shows them as
  "through <provider>", read-only. They are as the provider said at the last sign-in through it. If the provider is
  taken out of the configuration, or no longer maps groups, its memberships count for nothing; taking the provider away
  from an account drops them.

A provider never creates a group: a value of the claim that the configuration does not map, or maps to a group that does
not exist, counts for nothing (the server log says so). A group may carry `admin`; through a provider, though, it gives
`admin` only if the provider's configuration says `admin: true`. Nobody can take `admin` from themselves, neither by
their own roles nor by leaving, changing or deleting a group, and at least one enabled administrator always remains
(counting the own role and groups an administrator put the account in). Groups are kept in `users.json` with the
accounts. API: `GET /_camus/api/groups` (role `publisher`: the groups with their roles and members, for the dialogs of
workspaces), `POST /_camus/api/groups`, `PATCH|DELETE /_camus/api/groups/{name}` (role `admin`; `members` are the
accounts an administrator puts in it, all of them), and `groups` in `POST|PATCH /_camus/api/users`.

### Signing in through Google, Keycloak and others
Besides the password, the accounts of Camus can sign in through an **OpenID Connect service**: Google (for example the
Google Workspace of an association), Keycloak or any other. Each such way of signing in is a **provider** in
`authz.providers`; the password is always there as well (the first administrator keeps it as a way in when the service
is down). Whatever way somebody signs in, the **account, its roles and its session are those of Camus**: an
administrator grants the roles under **Users**, exactly as for accounts with a password. The service only says who
somebody is and, with `groups`, which groups of Camus they are in.

```yaml
authz:
  local:
    dir: /srv/camus/data/auth
  providers:
    - name: google                                  # in the addresses (/_camus/auth/google/…) and in the accounts: do not rename it later
      type: google
      client_id: 1234-abc.apps.googleusercontent.com
      client_secret_env: CAMUS_GOOGLE_CLIENT_SECRET # or client_secret_file: /etc/camus/google-secret; never in the configuration itself
      domains: [example.org]                        # only accounts of this Workspace (the claim hd)
      accounts: domain                              # invite (default) | domain
      # title: Google                               # on the button: "Sign in with Google"
      # redirect_url: https://editorial.example.org/_camus/auth/google/callback   # default: the address of the request
    - name: sso
      type: oidc                                    # Keycloak and any other OpenID Connect service
      title: Staff SSO
      issuer: https://sso.example.org/realms/example # exactly as the service names itself
      client_id: camus
      client_secret_file: /etc/camus/sso-secret
      groups:                                       # optional: the claim puts people into groups of Camus (see Groups)
        claim: groups                               # dots lead into nested claims: realm_access.roles
        map:                                        # a value of the claim: the group of Camus
          /editors: editors
          /management: management
        # admin: true                               # a group may give admin through this provider (default: no)
        # scope: groups                             # a further scope, if the service wants one for the claim (Okta)
```

**How people get an account** (`accounts`):

* **`invite`** (default): an administrator creates the account under **Users → New account → Sign-in: through Google**
  with nothing but the e-mail address and the roles (or
  `camus user add -provider google -email anna@example.org -role editor`). The account has no password; its username is
  made of the address (`anna.berg` of `anna.berg@example.org`, `anna.berg-2` if that is taken), and without a display
  name it takes the one Google gives at the first sign-in. The **first** sign-in through Google with this address
  (confirmed by Google) links the Google account to it; from then on only Google's ID for the person counts, never the
  address again. An existing account (one with a password, too) gets Google under **Edit** or with
  `camus user providers <name> google`. Whoever is not invited ends on the login page with "There is no account for you
  yet".
* **`domain`**: everybody of `domains` who signs in gets an account **without roles** (name from the address, display
  name from the service). Without a role the UI only shows "Ask an administrator"; the list of users shows the account
  as "waits for a role", and the administrator gives it `editor`, say. Invitations work here as well.

**Who may sign in at all:** with `domains`, only people of these domains; for Google that is the **Workspace** of the
account (the claim `hd`, so a private Gmail account with a matching address does not pass), for other services the
domain of the e-mail address the service gives (an address it does not confirm makes no account until a link confirms
it, see below). Without `domains` (only with `invite`) anybody an administrator invited, also with a private address. A
locked account does not get in, whatever the service says. Taking a provider away from an account (or locking it) ends
its sessions at once; somebody removed from the Workspace can no longer sign in, but a running session lasts until
`session_ttl` unless the account is locked in Camus as well.

**A service that does not confirm the address** (Microsoft Entra ID sends no `email_verified`) still takes up an
invitation, and with `accounts: domain` makes the account of an address of `domains`: where the editorial server sends
e-mails (see *Forgot your password?*), the first sign-in through it sends a link to the address the service gave, to the
login page at `editorial.url` (`?through=`, valid for 30 minutes, in the language of the login page), and the login page
says that it is on its way; its button finishes the sign-in as if the service had confirmed the address. The link holds
only in the browser that signed in, which keeps a random value whose hash the link carries (cookie `camus_through`):
whoever gives a service somebody else's address gets a link they never see, and the owner of the address who opens it
elsewhere finishes nothing. The answer is the same whether an invitation waits or not; an address of the network asks at
most 5 times in 15 minutes, an address of e-mail gets at most 10 links. Once linked, the account signs in by the ID the
service gives, and with `domains` by the domain of the address it gives now, confirmed or not; without e-mails a sign-in
through such a service finds only the accounts linked already.

**Setting up Google** (Google Cloud Console, with an account of the Workspace):

1. Create a project (or take one), then **APIs & Services → OAuth consent screen**: user type **Internal**. Then only
   accounts of the Workspace can sign in at all, before Camus checks `domains` itself. Scopes: `openid`, `email`,
   `profile`.
2. **Credentials → Create credentials → OAuth client ID**, application type **Web application**. **Authorized redirect
   URI**: `https://<the editorial address>/_camus/auth/google/callback` (exactly, with the `name` of the provider; for a
   local test `http://localhost:8080/_camus/auth/google/callback`).
3. Put the client ID into `client_id`, and the client secret into the file of `client_secret_file` (Kubernetes: a Secret
   mounted as a volume; systemd: `LoadCredential=`) or into the environment variable named by `client_secret_env` (see
   *Secrets* under *Security*).
4. Behind a proxy, `trust_forwarded_host` (with `trusted_proxies`) makes the redirect URI use the public address and
   `https`; otherwise set `redirect_url`.

**Keycloak:** a client with *Client authentication* on (confidential) and *Standard flow*, the redirect URI as above
with the provider's name (`…/_camus/auth/sso/callback`), `issuer` the address of the realm
(`https://sso.example.org/realms/example`). For groups: a mapper *Group Membership* on the client (or its dedicated
scope) with the token claim name `groups` and *Add to ID token* on; with *Full group path* on, the values are paths such
as `/editors`, as in the example. The claim has to be in the **ID token**: Camus does not ask the userinfo endpoint.
Realm roles (`realm_access.roles`) work the same way. A claim whose name has dots of its own
(`https://example.org/groups`) is found by its whole name first.

**How it works:** the authorization code flow with PKCE, `state` and `nonce`; their state waits for at most 10 minutes
in an encrypted cookie of its own. Camus exchanges the code for the ID token directly at the token endpoint of the
service, with the client secret, over TLS. It checks the **signature** of the token all the same, with the keys the
service publishes at the `jwks_uri` of its discovery document, for the claims `amr` and `acr` decide about the second
factor: RSA (RS256 to RS512, PS256 to PS512, at least 2048 bits), ECDSA (ES256 to ES512) and Ed25519 (EdDSA); a token
signed with `none` or with the client secret (HS256) is refused. Then it checks issuer, audience, expiry and nonce. The
endpoints and the keys are read from `<issuer>/.well-known/openid-configuration` at the first sign-in (the server starts
without the service) and once a day afterwards; a token signed with a key the set lacks reads the set again, at most
once a minute (the service has changed its keys). If the service cannot be reached then, what was read before stays. An
error of the configuration (an unknown type, a missing secret, a domain without dots) stops the start with a message
that names the entry.

**A provider of your own:** a provider is a Go package that registers its type in `init` with `auth.RegisterProvider`
(like a `database/sql` driver) and is imported in `internal/app`, or in a program of its own that runs `app.Main` (see
the package); `internal/auth/oidc` is the example. It implements `auth.Provider` (its button and its endpoints below
`/_camus/auth/<name>/`) and, once the service has said who somebody is, calls `Host.Complete`: Camus then finds or
creates the account and starts the session.

### Second factor and passkeys
A password alone can be guessed, phished or known from another service. Two kinds of second factor make a sign-in with
it stronger, and an account may have both:

* **Passkeys** (WebAuthn): the phone, the computer or a security key keeps a key for the editorial address and asks for
  the PIN, the fingerprint or the face before it signs with it. A passkey signs in alone, without the password, and it
  is the second factor of the password as well. Nobody can phish it: it answers only the address it was made for.
  Whoever wants one adds it under **My account → Passkeys**: the password confirms that it is them, the passkey gets a
  name, and the browser asks where to keep it (on this device, on the phone, on a security key). An account has at
  most 20.
* An **authenticator app** (TOTP, RFC 6238: Microsoft Authenticator, Google Authenticator, 1Password or any other) gives
  a code that a sign-in with the password needs as well. Whoever wants one sets it up under **My account → Authenticator
  app**: the password confirms that it is them, the app reads a QR code (or the key typed in), and its first code ends
  the setup. The account then gets **10 recovery codes**, shown this once: each of them signs it in once without the
  app. A new app replaces the old one and its recovery codes.

```yaml
authz:
  local:
    dir: /srv/camus/data/auth
    second_factor: required     # optional (default) | required | off
```

* **`optional`** (default): whoever wants to adds a passkey or sets up an app; a sign-in with the password of an account
  with either needs one of them from then on.
* **`required`**: every account that signs in with its password needs a second factor. One without adds a passkey or
  sets up an app at its next sign-in, before it gets a session (the sign-in waits 15 minutes for that); an account with
  a one-time password changes it afterwards.
* **`off`**: nobody adds a passkey or sets up an app. Those there before still count, so that switching it off weakens
  no account behind its back.

**At the sign-in** with the password the page asks next for a passkey or for a code of the app, and waits 5 minutes for
it. A code counts in its 30 seconds and in those before and after (for clocks that differ a little), and only once.
Wrong codes and passkeys after the password are throttled like wrong passwords, per account and address and, from
browsers the account has not signed in in before, per account. The button **Sign in with a passkey** signs in with a
passkey alone: the browser offers those it keeps for the address, and the one chosen names the account; wrong ones are
throttled per address.

**Synced or on one device:** a passkey that a password manager or the phone copies to the other devices of the person
(iCloud Keychain, Google Password Manager, 1Password) is as safe from phishing, but lives wherever they are; one on a
security key (a YubiKey, say) never leaves it. The list of passkeys says which is which, as the authenticator reports it
(the flags BE and BS of WebAuthn), and a policy can require one that stays on its device (see below).

**How it works:** Camus asks for a discoverable key and for the user verification (PIN, fingerprint, face), takes no
attestation (which make the key is, it does not check), and accepts the algorithms ES256, EdDSA and RS256. It checks the
origin of every answer, the address it was made for (the RP ID: the host of the editorial address, so a passkey belongs
to that host and is added anew after a move) and its signature, every challenge only once and for 5 minutes, and the
counter of signatures of the key: one that does not rise hints at a copied key, and the sign-in is refused
(`copied_passkey`). The passkey of a sign-in with the password belongs to the same account.

**The phone is lost?** A recovery code signs in once, and the person sets up a new app under **My account**; another
passkey signs in as well. Without either an administrator takes the second factors away under **Users → Remove second
factors** (or `camus user reset-second-factor <name>`): the app, its recovery codes and the passkeys. The sessions of
the account end, and where it needs a second factor it sets one up at its next sign-in. A passkey that was taken away is
to be deleted on the device too, where the browser would offer it still. The list of users shows "Password and app" and
the passkeys ("2 passkeys"), and "Password, second factor missing" (or "passkey missing") for an account that needs one
and has none yet. The secret of an app is in `users.json`, encrypted with the session key; of the recovery codes only
their SHA-256 hashes, of a passkey its public key.

**Through a provider** the service asks for its own second factor; Camus asks for none then. What the service did, its
ID token says: the claim `amr` (the methods, RFC 8176: `mfa`, `otp`, `hwk` …) and the claim `acr` (a level the service
defines; `phr` and `phrh` say, as OpenID defines them, that it signed the person in so that nobody could phish it, with
`phrh` with a key in hardware). With `second_factor` a provider refuses a sign-in without one:

```yaml
  providers:
    - name: sso
      type: oidc
      # ... as above
      second_factor:
        required: true            # a sign-in without a second factor is refused
        # amr: [mfa, otp, hwk]    # the values of amr that count as a second factor (default: mfa)
        # acr: [gold]             # levels of acr that count as well
        # acr_values: [gold]      # asks the service for these levels (the parameter acr_values of the sign-in)
```

Which of the two claims a service sends, and with which values, its documentation says; Google sends neither, so
`second_factor` is refused for `type: google` (require the 2-Step Verification in the Workspace instead). Whatever way
somebody signs in, the session keeps how: the entries of the audit log carry `actor.mfa`, `actor.amr` and `actor.acr`
(for a passkey `hwk` and `phrh`, or `swk` and `phr` where it is synced; `actor.via` is `passkey` for one alone), and a
refused sign-in names why (`wrong_code`, `wrong_passkey`, `copied_passkey`, `second_factor`, `no_second_factor`).

**A policy of a program** built on Camus (`server.RegisterSignInPolicy`, see `auth.SignInPolicy`) says how strong the
sign-in of every account has to be, whatever the way it signs in (`authz.Strength`): with a second factor (with the
password a passkey or an app, set up as with `required`; through a provider an ID token that reports a second factor),
with a passkey (with the password a passkey, the codes of an app do not count; through a provider the level `phr` or
`phrh`), or with a passkey that stays on its device (one that is not synced; through a provider `phrh`). A configuration
the policy does not allow stops the start, in every mode.

### E-mails to the editors
The editorial server tells its people by e-mail of what they are to do or hear of, whenever it has an address to send
from (`mail.from`, through `mail.smtp` as above; without it the e-mails go to the log):

```yaml
editorial:
  url: https://editorial.example.org   # the address of the editorial UI, for the links of the e-mails
mail:
  from: "Camus <editorial@example.org>"
```

* **Requests for an approval:** whoever may decide about a request hears of it when it is submitted: the reviewers of
  its workspace, its managers where they decide, the publishers otherwise (see [*Four-eyes
  approval*](CONCEPTS.md#four-eyes-approval) and [*Workspaces*](CONCEPTS.md#workspaces)); never whoever submitted it or
  wrote some of its changes, who may not decide. The same for an emergency that is to be confirmed. Where the rules of
  several approvals give one a deadline, who may give it hears again once its reminder is due, and once it is overdue,
  so does whoever it escalates to (see [*Four-eyes approval*](CONCEPTS.md#four-eyes-approval)).
* **Decisions:** whoever submitted a request hears what became of it (approved, and whether it is live or waits for its
  time; rejected, with the reason; an emergency confirmed; not live at its time, with the reason; withdrawn by somebody
  else, or because its release could not be prepared), and so do the managers of its workspace.
* **Tasks:** whoever is given a task hears of it (with its text and due day), the person a task is for and whoever
  created it hear of the comments on it. A task for a role tells nobody.
* **The catalog:** the administrators hear of a newer version of an extension or a theme installed from a catalog, and
  of a version installed that its catalog withdrew (see [*The catalog*](CONCEPTS.md#the-catalog) under *Extensions*).
* **Saved over:** whoever made changes to a page that somebody else saved over without having seen them hears of it,
  with what of them is lost (see *Saved over* under [*Editing directly in the
  page*](EDITORIAL.md#editing-directly-in-the-page)).
* **Comments:** whoever moderates a site that takes comments of its visitors (its publishers and the role `moderator`)
  hears of each new one that waits and of every report of a visitor, with what the AI service found where it checks
  them (see [*Comments*](SITES.md#comments)).
* **Who gets them:** the accounts of the built-in login (with a password or through a provider) that have an e-mail
  address (under **Users**), in the language they chose for the UI (else English); nobody gets an e-mail of what they
  did themselves. Through a gateway (header mode) the address comes from `authz.email_header`: Camus keeps no account of
  these people, so it remembers in their user settings how it last saw them (address, name, roles and groups; written
  when one of them changed, else once a day) and sends to whoever it saw in the last 30 days, with the roles and groups
  they had then; whoever never signed in with an address, or not for 30 days, gets none. Under **My account → Settings →
  E-mails** everybody chooses for each kind whether it comes **at once** (the default), **once a day** or **not at all**
  (`PATCH /_camus/api/me/settings` with
  `{"mail_off": {"approvals", "decisions", "tasks", "catalog", "overwritten", "comments"}}`, each `true` for off, and
  `{"mail_digest": {…}}`, the same kinds, each `true` for once a day; the catalog only administrators, where there is
  one); `GET /_camus/api/me` has `mail` (`null`: the server sends none, else the `address` they go to, `""` for none,
  how many e-mails wait for the e-mail a day as `collected`, when it goes out as `next` and the `zone` of its time).
* **Once a day:** the e-mails of a kind chosen so wait in the user settings of the person, as they were written for
  them, and go out together in one e-mail, each under its subject in the order they came: at `digest_at` (`"07:00"`
  unless the person chose another time) in `digest_zone`, the time zone of the browser in which they chose it (the UI
  sends it along; without one, that of the default site), the first such time after the oldest of them. A kind switched
  off since goes with them no more; whoever collects no kind any longer gets what waits within a minute; whoever has no
  address any longer, nothing. At most 200 wait for a person (beyond that the oldest go). Waiting in the settings, they
  outlast a restart; the editorial server (its leader, with several replicas) looks every minute whether some are due.
  `camus.mail.messages` counts the e-mail a day as `digest`.
* **Links:** with `editorial.url` each e-mail links to its place in the UI: `/_camus/ui/#/approvals`, or the task
  (`#/tasks?task=<id>`, which opens it). Without it they name the place (*Approvals*, *Tasks*) and the server warns at
  its start.
* **Sending:** in the background, in the order they come, at most `mail.per_minute` a minute (default 60), apart from
  those of the subscriptions. When the mail server fails, the server tries the same e-mail again a minute later and then
  longer apart (at most an hour), for a day; an address the mail server refuses for good is skipped, and an e-mail that
  cannot be written as one (a recipient that is no address) is dropped at once, with an error in the log, so that it
  holds back none after it. A line break in a subject, which the title of a task may bring, goes as a space.
  `camus.mail.messages` counts them (`request`, `decision`, `task`).
* **Queue:** each e-mail waits as a file of its own in `mail.queue` (configured like `drafts`: default
  `{driver: fs, dir: ./data/mail-queue}`, also `sql` or a bucket), until it is sent or skipped. What waits when the
  server stops goes out after its start, ahead of anything new, and its day counts from when it was written; on a
  restart while an e-mail is being sent, that one may go out twice. In Kubernetes the queue belongs on a volume (e.g.
  `/data/mail-queue`) or in a bucket, where the next leader finds it (see
  [*Active/passive*](OPERATIONS.md#activepassive)). `camus.mail.queued` and `camus.mail.age` tell how many wait and
  since when; the alert `CamusEditorMailStuck` fires after an hour.

### Security
* **Passwords:** argon2id (19 MiB, 2 passes, per OWASP; the parameters are part of the hash and can be raised later), a
  salt per hash, never in plain text. Rules: at least 10 characters, not the name, not from a small list of common
  passwords, no composition requirements. Simultaneous hashes are limited.
* **Login:** an unknown name, a locked account and a wrong password produce the same answer **and take equally long**.
  Throttling: 5 failed attempts per (name, address) lock that pair for 15 minutes (so an attacker locks themselves, not
  the victim), plus at most 20 per address; an IPv6 address counts as its `/64`, the network a connection usually gets
  whole. Against guessing from many addresses there is a limit per account: 10 failed attempts within 15 minutes from
  browsers in which the account has not signed in before lock it for such browsers for 15 minutes (an unknown name is
  counted alike). A browser in which the account signed in carries a **device cookie** (`camus_device`: encrypted, one
  year, the last 5 accounts, only for `/_camus/auth/`, it outlives a logout) and is spared: whoever guesses at an
  account can keep other browsers out for a while, not the one it usually signs in from (OWASP, device cookies). Behind
  a proxy the address comes from `X-Forwarded-For` (only with `trust_forwarded_host`): with `trusted_proxies` the first
  entry from the right that is not a proxy, otherwise the last entry; the counters live in the memory of the instance.
  Every check of a password takes one of a few hash slots (19 MiB each), so a burst of logins waits instead of
  exhausting the memory. An attempt counts from the moment it comes: those still being checked take room under the
  limits, so that a burst gets no more checks than the limits let fail, and the others are refused at once.
* **Sessions:** an encrypted and authenticated cookie (AES-256-GCM), `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS
  (also behind a proxy with `X-Forwarded-Proto`). The server keeps a **list of the sessions** beside the user file
  (`sessions.json`: account, how and when it signed in, from which address and browser, its last request, never the
  cookie itself), and a cookie whose session is not in it signs nobody in, however valid its seal: a **sign-out ends its
  session**, a copied cookie too, and the other sessions of the account go on. A session ends after `session_idle`
  without a request (default 1 h; the last request is written down to the minute) and at the latest after `session_ttl`
  (default 12 h); password change, reset, locking and taking a provider away raise the account's "epoch" and end all its
  sessions at once. Under **My account → Sessions** a person sees where they are signed in and ends single sessions or
  all the others (`GET /_camus/auth/sessions`, `POST /_camus/auth/sessions/end` with `{"id": …}` or `{"others": true}`);
  an administrator does the same for any account (`GET`/`DELETE /_camus/api/users/{name}/sessions[/{id}]`), never for
  the session they work in. Every end is in the audit log: a sign-out as `auth.logout`, the others as `auth.session.end`
  with the reason (`ended` by whom the actor names, `idle`, `expired`, `account`), which the server finds within a
  minute.
* **API tokens:** an account makes them for its scripts under **My account → API tokens**: a name, the roles (those of
  the account, or fewer) and how many days it counts (default 90, at most `api_tokens.max_ttl`, a year unless set
  otherwise). Its current password confirms it; an account without one needs a sign-in of the last 15 minutes, and a
  session weaker than its sign-ins need to be now makes none. A script sends it as
  `Authorization: Bearer camus_<id>_<secret>`, and it counts **for the API (`/_camus/api/`) only**: not for the UI, the
  pages or `/_camus/auth/`, so a script changes no password, ends no session and makes no other token. Its roles are
  those it names, as far as the account has them at the time of the request; what the account may do in a site or a
  workspace by its name or its groups (one of the managers, a member, a reviewer), the token may do there as well, as
  far as its roles reach. It can do less still: **only read** (`read_only`; every request that writes is refused with
  403), or work **in some sites only** (`sites`, chosen from those the account sees): it sees no other site, publishes
  nothing else, does nothing that takes in all of the working tree, and writes nothing outside its sites, such as into
  the library; a token limited so has no role `admin`, which works on all of them. The token is shown once; `users.json`
  keeps only the SHA-256 of its secret (256 bits) and its last request (to the minute). It counts until it expires or is
  revoked (by the account, or by an administrator under **Users → Tokens**,
  `GET`/`DELETE /_camus/api/users/{name}/tokens[/{id}]`): a new password does not end it, a locked account makes it
  count for nothing while it is locked, a deleted one takes it along. With `api_tokens: {enabled: false}` no token
  counts. A token reaches the API without a second factor, so the policy of the sign-in of a program (see
  `auth.SignInPolicy`) may keep the tokens of an account from roles: one with such a role is not made, one made before
  counts for nothing and is marked so in the list, and the roles to choose are only those it allows. The audit log has
  `auth.token.create` and `auth.token.revoke`; the requests of a script name the actor with `via: token` and the ID of
  the token, and a token refused is an `auth.login` of `via: token`, denied (`wrong_token`, `expired_token`, `locked`,
  `tokens_off`, `token_policy`, `throttled`). Wrong tokens are throttled per address apart from the sign-ins: a broken
  script locks no person of its office out.
* **Connected agents:** an app of an agent that cannot send a token itself (the connector of a chat app) connects with
  an account through OAuth: the person allows it on `/_camus/connect` with the same choices and the same confirmation
  as an API token, and **My account → Connected agents** lists it until it is revoked. Its tokens count at the MCP
  server alone, its requests name the actor with `via: oauth`, and its refusals are an `auth.login` of `via: oauth`:
  those of the tokens, and `wrong_resource` (a token sent elsewhere than to the MCP server), `wrong_client`,
  `wrong_code`, `wrong_verifier`, `too_many_agents`. See [*Agents (MCP)*](API.md#agents-mcp).
* **CSRF:** all writing endpoints (the login too) check `Sec-Fetch-Site`/`Origin`; the login pages have a strict CSP and
  cannot be embedded. A script with a token sends no cookie and needs no such check.
* **Protection against lock-out:** the last active administrator cannot be deleted, locked or demoted (not in the
  terminal either); one's own account cannot be locked, deleted or stripped of the administrator role.
* **Files:** `users.json` (hashes of the passwords and the API tokens), `sessions.json` (the list of the sessions) and
  `secret.key` (session key) live in the data directory `authz.local.dir` with permissions `0600`/`0700`; writing is
  atomic and happens under a lock file, also between processes. Whoever has the key can forge sessions: keep the
  directory persistent and out of the repository. If it is lost, only every session ends (a new key at the next start).
  `authz.local.dir` may name a bucket instead (`s3://bucket/prefix`, `azblob://…`, `gs://…`, see [*Object
  storage*](OPERATIONS.md#object-storage-s3-azure-blob-storage-google-cloud-storage)): the three files are then objects
  below the prefix, which the editorial servers and `camus user` share. A change made elsewhere (a locked account, a
  sign-out, a new token) shows within a second: a server asks the bucket at most once a second whether a file changed,
  by a request that sends nothing back when it did not. A change waits for a lock object (`users.json.lock`,
  `sessions.json.lock`) and is written only over the version read, so two that write at once lose nothing. While the
  bucket cannot be reached, the accounts read last keep signing in, and changes are refused.
* **Providers:** the identity is (provider, the service's ID for the person), never the e-mail address alone: it only
  makes the link of an invitation, and only when the service confirms it. Every sign-in through a provider, and every
  refusal with its reason, is in the server log (way, address, IP).
* **Secrets** never stand in the configuration: the client secret of a provider, the password of the mail server, the
  token of the notices and of a plugin, the key of ACME each come from a file (`…_file`) or from a variable of the
  environment (`…_env`). A file is the better way: a Secret of Kubernetes mounted as a volume, which the cluster renews
  in place, or a credential of systemd (`LoadCredential=`), which only the service reads; a variable of the environment
  is seen by more (`/proc/<pid>/environ`, the processes it starts, the dumps of a crash). Spaces and the end of the line
  around a secret in a file do not count. As every start records the configuration (see [*Audit
  events*](OPERATIONS.md#audit-events)), a setting of free text whose name says it holds a secret is refused: a variable
  of a plugin (`env`: `API_KEY`, `ACCESS_TOKEN`, `DB_PASSWORD`; `pass_env` names the variable of the server instead),
  those of the plugins of the AI assistance among them (`OPENAI_API_KEY`).
* **Log:** logins, failed attempts, locks, account and role changes appear in the server log (account, address, reason;
  never passwords). Each is an audit event as well (see [*Audit events*](OPERATIONS.md#audit-events)): Camus keeps it as
  long as the server log, a recorder of a program built on Camus keeps it lasting.

Limits: the user store is a file and not suitable for several editorial replicas, and a single session cannot be ended
(see "Known gaps").

## Sites

Which sites there are is defined in the **site store**: one YAML file per site under `/site-store` in the virtual file
system, a mount of its own (`./content/site-store` in the example configuration). The name of the file is the name of
the site; every key is optional:

```yaml
# /site-store/blog.yaml
title: The blog                                   # what the site is called: in the editorial UI, on its pages; default its name
hosts: [blog.example.org, "*.blog.example.org"]  # exact names or every subdomain; no port
timezone: Europe/Berlin                           # times without an offset in the models are read in it; default UTC
base_url: https://blog.example.org                # the public address: absolute addresses, one host (see "Search engines")
default: true                                     # the site for every host that no site has (one at most)
root: /sites/journal                              # the folder of its content, under /sites; default /sites/<name>
disabled: true                                    # off the net: the live server answers its hosts with 404
quota: 5GB                                        # how much its media may take together; default media.quota (none)
accessibility: required                           # a release changing a page with an error of accessibility in its content is rejected
languages: [en, de]                               # the languages of the content, the default first; default [en]
language_hosts:                                   # a further language on hosts of its own (see "Content in several languages")
  de: {hosts: [blog.example.de], base_url: https://blog.example.de}
fallbacks: {de: [en]}                             # what a language lacks comes from these, in order (see "Content in several languages")
expect_translations: [/program]                   # folders whose pages should be in every language (/ for all): hints name the missing ones
registration: approval                            # visitors register and wait for approval (open: at once; see "Visitor accounts" in SITES.md)
registration_notify: [office@example.org]         # who hears of every new account of a visitor
comments: {types: [article], moderation: first}   # the comments of the visitors below its pages (see "Comments" in SITES.md)
sign_in: [google]                                 # visitors sign in through these services of visitors.providers too
managers: {users: [ada], groups: [blog-team]}     # the people of the site (see "Who works in a site"); default: every editor
editors: {groups: [blog-writers], roles: [contributor]}
parts: {/careers: {editors: {groups: [hr]}}}      # a folder, page or file with people of its own (see "Parts with people of their own")
goals: [{name: Tickets, page: /tickets/thanks}]       # what visitors are to do (see "Visitor statistics" in SITES.md), set under Statistics
analytics_script: consent                         # the script of the statistics in its pages: consent, tool, always; default none
analytics_consent: {en: {privacy: /privacy}}      # what its question says in each language (see "Visitor statistics" in SITES.md)
functions_prefix: /_site/                         # where its functions for visitors lie (see "The functions for visitors"); default /-/
block_ai_crawlers: true                           # its robots.txt asks the crawlers of AI models to read nothing (see "Search engines" in SITES.md)
```

* **In the UI** administrators manage the sites under **Sites**: create a site (title, name, hosts, time zone,
  languages, expected translations, public address, theme, storage for media, image description required, how visitors
  get an account, the comments of the visitors, the path of the functions, default site (the first site is it), off the
  net, keeping the crawlers of AI models out; an empty folder gets a home page and the theme in its settings, a folder
  that holds content already becomes the content of the site as it is), change it (making one the default site takes
  that from the other), take it off the net and back, rename it (the folder `/sites/<old>` moves to `/sites/<new>`, with
  the drafts of its pages; references are relative to the root of a site, so none has to change; a root named in the
  definition stays where it is), and delete it (first what goes, with the files, pages, media and drafts; then the
  definition and the folder with everything in it, or, with "Keep the folder", the definition alone; a folder that holds
  the root of another site or a git repository is not deleted; what goes waits in the trash, see
  [*Trash*](EDITORIAL.md#the-editorial-ui)). The table shows every site with its hosts, time zone, public address and
  theme, whether it is live as it is (*not live yet*, *changed*, *deleted, live until the next publish*), and what is
  wrong with its file. The selector in the top bar follows at once and marks a site off the net. API (role `admin`):
  `GET|POST /_camus/api/site-store`, `PUT /_camus/api/site-store/{name}` (the whole definition; with `version`, a stale
  one is a `409`), `POST /_camus/api/site-store/{name}/rename` (`{"name", "dry_run"}`) and
  `POST /_camus/api/site-store/{name}/delete` (`{"dry_run", "keep_content"}`).
* **The name of a site:** the editorial UI calls a site by its `title` (the selector in the top bar, the search,
  workspaces, moving and copying), else by `site_title` of its theme settings, else by its name. Its visitors read
  `site_title` first, then the `title`, then the name: at the top of every page and in its `<title>`, in feeds and in
  e-mails. A theme writes it with `{{.Env.SiteTitle}}`.
* **The functions for visitors:** the live server answers the visitors of a site at addresses below `/-/` on every host
  of the site: their accounts (`/-/account/`), the subscriptions (`/-/subscribe`), the script of the statistics
  (`/-/analytics.js`), the state and the script of the comments (`/-/comments/`), the feeds of the channels
  (`/-/channels/`), the routes of the plugins (`/-/plugins/`), the query of the pages (`/-/pages.json`, see
  [API.md](API.md#querying-the-pages-of-a-site)) and the probes (`/-/healthz`, `/-/readyz`). Every other address of a
  host is a page or a file of the site, and below `/_camus/` lies only the editorial server, so that a proxy in front
  can tell the two apart by the path. `functions_prefix` moves the functions of a site to a folder of its own
  (`/_site/`, `/visitors/`), for a site whose content has a folder `/-/` already, or for addresses one likes better; not
  to `/_camus/`, `/lib/`, `/assets/` or the folder of a language. In the UI it is the path of the functions in the
  dialog of the site. The editorial server refuses a new page or file below the prefix and a prefix whose folder holds
  content already (`409`, `behind_functions`): move that elsewhere first. Changing it changes addresses that visitors
  and services know: the redirect URIs of the sign-in services (see [*Visitor accounts*](SITES.md#visitor-accounts)),
  the feeds a calendar fetches, the routes a template calls (`{{ .Env.Site.FunctionPath "plugins/<name>/…" }}` gives the
  address of one). A request for an address that names no site (the probes of Kubernetes or of a load balancer) has the
  functions below `/-/` whatever the prefix of the default site.
* **Who works in a site:** `managers` and `editors` name users, groups and roles, as a workspace does. While both name
  nobody the site is open: every editor works in it, as before. Once one of them names somebody, only those people and
  the administrators see the site on the editorial server; for everybody else it is not there at all (`404`): not in the
  selector, not as content, media, page or preview, not in the search, the changes, the requests for approval, the
  releases, their preparations and what went live when (a release of everything stays: it changed their sites too), the
  tasks and the hints, and none of its workspaces; a check before publishing names a waiting request that holds some of
  it by its time alone. Its people need the role `editor`. Its editors work in it as editors. Its managers publish it as
  well, as a publisher would: they publish it, decide its requests for approval, change its settings, who may see its
  pages and its visitors, set up and run its workspaces, and name its editors
  (`GET|PUT /_camus/api/sites/{site}/people`, in the UI under Sites → People …); only an administrator names the
  managers. The roles `editor` and `publisher` of everybody else count for nothing there: a publisher who is one of its
  editors does not publish it. What concerns the working tree as a whole covers only the sites one sees: "Publish
  everything" publishes the sites one publishes and leaves the others as they are live, and a request for approval of
  everything names the changed sites one sees, so that the managers of a site may decide it when it holds nothing else.
  Making an earlier release live and checking one out into the working tree take in every site, so only who publishes
  all of them may do it; a checkout that would change a site definition, a theme or an extension is an administrator's,
  as those files are. The library (`/library`) stays shared by all sites.
* **Parts with people of their own:** `parts` gives a part of a site people of its own, its `managers` and its
  `editors`, named as those of the site: a folder, a page or a file (a path relative to the root of the site, compared
  without regard to case: `parts: {/careers: {managers: {groups: [hr-leads]}, editors: {groups: [hr]}}, /imprint.yaml:
  {editors: {users: [lea]}}, /media/logo.svg: {managers: {groups: [design]}}}`). The metadata of a file go with it
  (`/media/_meta/logo.svg.yaml` belongs to `/media/logo.svg`), so a part names the file, not its metadata. Once a part
  has them, only they change it, and what lies in it when it is a folder, besides those who run the site (the
  administrators, and the managers of a site with people of its own) and the managers of the folders around it; where
  parts lie one in another, the editors of the innermost. The editors of the site or of a folder around it, and
  everybody else whose role `editor` would count, still see it, but cannot save, upload, move or delete there (`403`);
  the UI says so above the folder and in the editor, shows a page in the page itself without editing it, and marks
  each part in the list. Its managers publish it as well; the publishers of the site publish everything outside its
  parts with people of their own, and nothing inside them. Publishing a site, or everything, leaves out what one does
  not publish, so that it stays as it is live; a request for approval that takes in such a part is decided by somebody
  who publishes all of it. The people of a part need the role `editor`; those of a site with people of its own see the
  site, and work only in their parts. Those who run the site name both, the managers of a part name its editors and
  those of the parts in it (`GET|PUT /_camus/api/sites/{site}/part-people`, `{"path", "managers", "editors",
  "version"}`; in the UI under Content → People … in the folder, and in the menu of a page or a file). A part that
  moves or is renamed takes its people along, a folder those of the parts in it as well; inside a workspace it is not
  moved (`409`: its people are in the definition of the site, which no workspace holds). A part that is deleted keeps
  its people: only they put something there again, and what comes back from the trash is theirs as before; who runs
  the site removes them through the API (both empty). A folder of another language is a part of its own: `/careers`
  does not cover `/de/careers`.
* **Hidden parts:** `hidden: true` keeps a part with people of its own out of sight of everybody else on the editorial
  server, and `readers` names who see it without changing it (they need the role `editor`; only valid with `hidden`):
  `parts: {/board: {managers: {users: [lena]}, editors: {groups: [board]}, readers: {groups: [auditors]}, hidden:
  true}}`. Its managers, editors and readers see it, those who run the site, and the managers of the folders around it;
  for everybody else it is not there: reading it answers `404`, the lists, the search, the changes, the releases, the
  history, the tasks, the hints and the entries of its forms leave it out, and the preview leaves it out of lists, the
  navigation and teasers, a reference to one of its pages shows nothing of it, and the preview says that it leaves out
  parts. Its name is not free for them either: writing at a path in it answers `409`. References from a page they see to
  one in it are allowed: they are told "a page you do not see" instead of its title
  (`POST /_camus/api/sites/{site}/unseen`, `{"refs": [...]}`, says which of a list of references lead into such a part),
  and the link check before publishing sees everything. What works on all of a folder that holds such a part (deleting
  or moving it, publishing a folder, making a preview link of it) is refused to who does not see all of it (`403`), and
  a preview link shows no part that whoever made it does not see, or no longer sees; what refers to a page they move,
  delete or check, in pages they do not see, is counted, not named, and with references to update, a page referred to
  from there is moved by somebody who sees them. The comparison of the changes and of a release counts what it leaves
  out (`unseen`), and so do the changes of a workspace: who does not see one of them neither merges, settles, takes nor
  discards it (`404`), nor all of the changes of the workspace or those of a folder around it (`403`). A request for
  approval is shown without the paths that person does not see, and only somebody who sees all of it, and publishes it,
  decides it (`refusal: "unseen"`). The definition of the site names its hidden parts, so only who sees all of the site
  reads it (`403`). A task is only for somebody who sees what it is about. Hidden only concerns the editorial server:
  the live site shows what is published of it as any other page, and who may see it there, its access settings say (see
  [*Protected pages*](SITES.md#protected-pages)).
* **From outside:** anything else may write the files as well, for example a Kubernetes operator: the mount can be a
  volume it writes, or a ConfigMap with one key per site (the `..data` entries of a mounted ConfigMap are left out;
  mounted read-only, it cannot be changed from the UI). The editorial server reads the site store again within
  `live.poll_interval` and at once after every change through its API; files that did not change are not read again.
* **Versioned with the content:** the site store is published like everything else. The editorial server applies a
  change at once (preview, direct editing, the UI); the live servers take the sites **from the active release**, so a
  change goes live with the next publish, and a rollback brings back the sites of that time as well. The audit server
  shows the sites of the release it shows. Live and audit therefore need no mount and no configuration for the sites; a
  live server without a release serves no site. Under **Changes** the definition of a site belongs to the group of the
  site: publishing a site (`{"sites": ["blog"]}`) takes its definition along, also its deletion.
* **Checks:** a file that cannot be used (YAML that does not parse, an unknown key, a name other than `a-z`, `0-9`, `-`
  and `_`, the ending `.yml`), an invalid host, time zone, `base_url` or root, a host of two sites, a second default
  site, a root that another site has or a `base_url` whose host leads to another site: the site (or the host, its
  default or its `base_url`) is left out and the problem is named in the UI and in the log, and the other sites go on. A
  host and the default go to the site whose name comes first. The UI refuses a change that would bring a problem
  (`422`), and publishing refuses a state whose site store has one (`422` with `site_problems`). So a rename goes live
  together with the old name (alone, the new one would share its hosts with the old one in the release), and a new
  default site together with the one that was it.
* **The editorial server's own address:** on the editorial server, the root `/` of a host that no site names
  (`localhost`, `editorial.example.org`) leads to the editorial UI (`/_camus/ui/`), even when there is a default site;
  the other paths of such a host are answered as before. With `editorial.own_host: true` the root shows the site chosen
  last instead (see "In page"), and the UI only while no site is chosen. The live and audit servers have no UI: there
  the default site takes the root as well.
* **Off the net:** the live server answers the hosts of a disabled site with `404` and does not hand them to the default
  site; the editorial server still shows and previews it, so editors can prepare it.

## Content in several languages

A site can hold its pages in several languages. Its definition names them, the default language first
(`languages: [en, de]`; without it the site has one language, `en`). The pages of the default language lie in the root
of the site, as before; those of every further language in a folder named by its code, with names and folders of their
own. The address of a page is its path there, so a German page has a German address:

```
/sites/club/program/music/concert.yaml               /program/music/concert
/sites/club/de/programm/musik/konzert.yaml           /de/programm/musik/konzert
```

```yaml
# /sites/club/de/programm/musik/konzert.yaml
type: event
title: Konzert
meta:
  translation_of: ref:/program/music/concert     # the original
fields:
  location: Stadthalle
```

* **The link:** only the translation names its original, as a reference in `meta.translation_of`. Whoever translates
  writes the files of their own language only (drafts and approvals stay per language), and two pages cannot say
  different things about each other. A folder is translated by its index page, or, where it has none, by
  `translation_of` in its metadata (`_meta/_folder.yaml`). Because the link is a reference, moving the original rewrites
  it, the link check reports an original that is not there, and the original cannot be deleted while a translation names
  it. A page in a language folder without `translation_of` is a page of that language alone; an original may be in any
  language. The folders of the languages are versions of the root without saying so (`/de` translates `/`).
* **What a translation shares with its original:** the fields that are the same in every language, by the type of the
  field. Text, textarea, blocks, elements and tags are the translation's own; a date, a time, a number, a choice, an
  image, a link, a folder, a list of references come from the original, so a concert does not begin at another time in
  German and a translation needs its texts only. A list of entries is the translation's own in its texts only, entry by
  entry by their ids; which entries there are and their other values come from the original. `translate: true` (or
  `false`) in the definition of a field changes that; `meta.noindex` is per language. Editing directly in the page
  leaves the shared fields of a translation alone: they are edited in the original, and the check at publish time asks
  for them there only (a translated event needs no start of its own).
* **A reference leads to the version in the language of the page:** `ref:/program` on a German page is `/de/programm`,
  in a link, a teaser, a list, `.Env.URL`, and the theme's own paths too: `.Env.Href "/"` is the home page of the
  language, `.Env.Find "/_navigation"` its navigation (an `_navigation.yaml` in `/de` that names `ref:/_navigation`;
  `_footer.yaml` and the like the same). A target without a version in the language is linked in the first language the
  page falls back to that has one (see *Fallbacks* below), else as it is. A list (the pages of a folder, articles,
  events, feeds) shows only pages in the language of the page it is on, unless that falls back to others: the folder it
  names is taken in its version, and a folder without one gives no list; the lists of the default language leave the
  language folders out. Above a German page come German ones only (`.Env.Parent`, `.Env.Ancestors`, up to `/de`).
* **Fallbacks:** a language can fall back to others where it lacks something, so a site need not be translated in full
  before a language goes online. The definition of the site names, for a language, the languages it falls back to, in
  order (`fallbacks: {fr: [en, de]}`; in the editorial UI under *Sites*, *Fallbacks of the languages*); a language
  without an entry shows only what it has, as before. A page in such a language shows its title and every field it has
  no value of (an empty text, an empty list) as the first version along the chain that has one has them; what it shares
  with its original comes from there anyway, and its metadata stays its own. A list in it shows, besides the pages of
  the folder in its language, the pages that have no version in it, from the first language of the chain that has one,
  at their own address and in their own language: the teaser of such a page renders in its language, its first element
  marked with `lang` (WCAG 3.1.2), and a template that writes the entries of a list itself marks each with
  `{{$.Env.LangAttr .}}` (the shipped themes do). A page with a version in a language earlier in the chain is never
  shown from a later one, also while that version is off the net. The query of the pages (`/-/pages.json?lang=fr`, see
  [API.md](API.md)) answers the same way, the `lang` of each item naming its language. In *Edit in the page* a text that
  comes from another language has a dotted frame and says so; what is typed there is the translation. A list or an
  object that comes so is changed in the form. A fallback adds no address: the sitemap, `hreflang` and the language
  switcher name the versions there are.
* **In a theme:** `<html lang="{{.Env.Lang}}">`, and `{{.Env.Languages .Model}}` for a language switcher: for each
  language its code, the address of the version of the page in it (or else of the home page of the language), whether it
  is the page itself, and whether it is the current one. The shipped themes have both. `.Env.Home` is the home page of
  the language (`/` or `/de`), for marking the current entry of a navigation.
* **Texts for visitors:** a template writes what it shows visitors in English and through `{{$.Env.T "Read on"}}`
  (placeholders in braces take the values that follow:
  `{{$.Env.T "Page {page} of {pages}" "page" $p.Page "pages" $p.Pages}}`; `{{$.Env.Tn $n "{n} event" "{n} events"}}`
  chooses by the count). The translations are those the editorial UI uses: `translations.<language>` in the theme's
  `theme.yaml`, its extension's `types.yaml` and `core.yaml`, the theme's entries winning; a text without one stays as
  written. Dates and times follow the language too (`.Env.Fmt`, `.Env.When`: "Sa., 24. Oktober 2026, 20:00–23:00 Uhr",
  "Sat, 24 October 2026, 8–11 pm"; German for `de`, English for every other language), and so does the built-in
  not-found page. The shipped themes are written so, and their German entries are tested to be complete
  (`internal/theme/i18n_test.go`).
* **Search engines:** the head of a page names all its versions (`<link rel="alternate" hreflang="…">`, the one in the
  default language also as `x-default`), the sitemap as well (`xhtml:link`, those a sitemap of the site lists); a feed
  says its language.
* **A language on hosts of its own:** a further language can have an address of its own, `example.de` beside
  `example.com`, while its pages stay where they are, in its folder. The definition of the site names its hosts and its
  public address (`language_hosts: {de: {hosts: [example.de, www.example.de], base_url: https://example.de}}`; in the
  editorial UI under *Sites*, *Addresses of the languages*); the site needs a `base_url` of its own then. On these hosts
  a request asks for the folder of the language: `example.de/programm` is `/de/programm`, `example.de/` its home page.
  The files outside the folders of the languages (`/media`, say) are there as well, theme files and the library too.
  Links between pages on the same hosts are paths without the folder, to a page of another language its address on the
  hosts that show it (`https://example.com/program`); so are `hreflang`, the canonical address, the sitemap, feeds,
  calendars and the addresses plugins get. The live server sends `example.com/de/programm` to `example.de/programm`,
  and the other hosts of the language to the host of its `base_url`, as it does for the site. Each host has its own
  `robots.txt`, sitemap (its pages, with the versions on the other hosts as `hreflang`) and not-found page. All this is
  the live server's: the editorial server keeps the folders, in the preview (`/_camus/preview/blog/de/programm`) as in
  *Edit in the page*, which opens `/de/programm` on a host of the site, and no link there leads to the live site; on
  it the hosts of a language are hosts of the site like the others. So does the audit server, which renders such pages
  anew rather than send the HTML a release keeps for the hosts. The visitor accounts keep to the hosts a visitor is on:
  the account page of the language at its path there (else the forms of the server, `/-/account/`, there), and
  the e-mails asked for there are in that language and lead back there. A sign-in goes through the other hosts of the
  site before it goes on (`/-/account/carry`): each takes the session over with a key that holds for two minutes
  and once, so the visitor is signed in on all of them; signing out ends every session anyway. A passkey is for the
  host of the `base_url` of the site on all these hosts (the RP ID), which names the others at `/.well-known/webauthn`
  (WebAuthn's related origins: the origins of the `base_url`s and of every host named in full, with the scheme and port
  of its `base_url`). So one passkey, made on any of them, signs in on each, in the browsers that use related origins
  (Chrome, Edge and Safari). A browser that cannot (Firefox), or is refused that address, makes and uses a passkey of
  the host it is on, which holds there only. Browsers take at most five different names from that list (`example.com`
  and `example.de` count as one).
* **Settings and media in other languages:** what describes rather than has an address keeps its translations in itself,
  under `translations`. In `_site.yaml` the settings of the type text (a tagline, the text of the footer) in each
  further language (`fields.translations.de.tagline`); the form of the site settings has a section per language, with
  the setting as the pages of that language show it as the placeholder. A text the site keeps at the default of its
  theme comes in the language of the page, as the theme translates it in its `theme.yaml` (`translations`, like its
  other texts): with the theme Paper, the tagline "Written on paper" reads "Geschrieben auf Papier" on a German page, in
  the first language of a site as in a further one, and so it shows in the form. In the metadata of a file its
  description, caption and credit (see DAM.md); the rights and the tags are the same in every language. A page in that
  language shows them, and the text as it is where there is none.
* **Protected pages** (`access`, see [*Protected pages*](SITES.md#protected-pages)) are protected by their original as
  well: a setting on `/internal` protects `/de/intern` when it translates `/internal`, and everything below a translated
  page or folder. The sitemap leaves them out the same way.
* **The not-found page** of an address in a language folder is the translation of `_404.yaml` into that language, if
  there is one.
* **Checks:** publishing refuses a link that cannot be used (an original in the page's own language, a translation
  instead of the original, a second translation of a page into the same language, a value that is no reference); the UI
  names it under *Translations*. An original that is not there is a broken reference.
* **In the editorial UI:** the head of the editor names the languages of the site, links the versions of the page and,
  for a translation, its original; a language without a version is a button **+ EN**. In the content list every page and
  folder shows the same (a link per version, **+ EN** where it has none; for a folder it makes the folder's version in
  that language, or links an existing folder, without a page). **+ EN** opens a dialog with the address
  of the translation: the folder of the language, then the versions the folders of the original have there (fixed) and
  names for the rest (the original's to begin with), checked as you type; folders that do not exist yet are made, and
  every new or existing folder becomes the version of the original's (in its `_meta/_folder.yaml`). The translation
  starts with the texts of the page, without what it shares with the original, and opens in the editor. Its form shows
  the shared fields with the values of the original and no input (with a link to the original), and beneath each text
  the text of the original, folded.
* **Deleting and moving an original:** deleting an original with translations asks what becomes of them: they go with
  it, or one of them becomes the original, which the others then translate (`POST /_camus/api/translations/delete`,
  `{"path", "keep", "dry_run"}`; what else refers to the page keeps it from going, as for any page). After an original
  moved, the editor can move each translation into the version of the page's new folder in its language, where that
  folder has one; the link of a translation survives the move either way.
* **When the original changes:** a translation keeps in `meta.translation_base` a fingerprint of the original's texts
  (title, texts, elements; not what is the same in every language) as they were when it was made. When they change, the
  form of the translation says so, and beneath each text that changed it shows the change (from the newest release that
  still holds the original as it was then; an original never published so cannot show it). **Mark as up to date** makes
  the translation follow the texts as they are now, with the next save. In the content list the chip of such a
  translation is marked, on both sides, and the hints under **Tasks** name them all (see *Tasks* below). Which pages
  should be in every language, `expect_translations` in the definition of the site says: folders of the default language
  (`/` for every page); each page there that lacks a version gets a hint. API:
  `GET /_camus/api/sites/{site}/translations` (the versions of every page and folder that has some, and `outdated`:
  translation → original), `POST /_camus/api/translations` (`{"source", "lang", "target", "dry_run"}`, `source` a page
  or a folder; a dry run without `target` proposes the address), and `translation` in `GET /_camus/api/models/{path}`.
* **The index** of the links is built once per release on the live server; on the editorial server again whenever a
  model has changed (it compares the versions of the files without reading them). A site with one language has none.
