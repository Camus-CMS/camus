# Camus einrichten

[English](SETUP.md) · **Deutsch**

Wie Camus für die Leute eingerichtet wird, die damit arbeiten: wie sich die Redaktion anmeldet (eingebaut, über Google,
Keycloak und andere Dienste, mit zweitem Faktor und Passkeys), ihre Konten, Rollen und Gruppen, die E-Mails, die sie
bekommt, und was das alles sicher hält; dann die Sites und ihre Inhalte in mehreren Sprachen. Wie man Camus ausprobiert,
sagt die [README](../README.de.md), was die Sites ihren Besuchern geben, [SITES.de.md](SITES.de.md), wie Camus läuft,
[OPERATIONS.de.md](OPERATIONS.de.md).

## Anmeldung und Benutzer

Camus bringt eine **eingebaute Anmeldung** mit (Name und Passwort): ohne zusätzliche Software, ohne Datenbank, ohne
Gateway. Dieselben Konten können sich auch **über Google, Keycloak oder einen anderen OpenID-Connect-Dienst** anmelden
(Provider, siehe unten); ihre Rollen werden immer in Camus vergeben, an das Konto oder an seine **Gruppen**, in die ein
Provider Leute per Claim aufnehmen kann (siehe *Gruppen*). Alternativen sind ein vorgelagerter OIDC-Gateway
(Header-Modus) und, nur für lokale Entwicklung, ein fester Entwicklungsnutzer. **Die mitgelieferte Beispielkonfiguration
startet im Entwicklungsmodus**, damit man ohne Einrichtung loslegen kann; für die eingebaute Anmeldung genügt es,
`dev_user` auszukommentieren. Welche Art gilt, steht in `authz`:

| Art | wann aktiv | wofür |
|---|---|---|
| **eingebaut** (`authz.local`) | Redaktions- und Audit-Modus, **automatisch**, solange weder `user_header` noch `dev_user` gesetzt sind (oder `local.enabled: true`) | der Standard: schnell starten, kleine Teams; mit `authz.providers` auch über Google oder Keycloak |
| **Header** (`authz.user_header`) | nur wenn `user_header` **ausdrücklich** gesetzt ist | OIDC über kgateway/oauth2-proxy; die Gruppen im Header sind Gruppen und Rollen |
| **Entwicklung** (`authz.dev_user`) | nur wenn gesetzt; **so ist `configs/camus.yaml` ausgeliefert** | lokal ohne Anmeldung; schaltet die eingebaute Anmeldung ab |

### Der Header-Modus hat keinen Standardwert mehr

Früher galt `X-Auth-Request-User` automatisch; wo kein Gateway davorstand, hätte sich jeder Client mit
`X-Auth-Request-Groups: admin` als Administrator ausgeben können. Wer den Header-Modus nutzt, setzt `user_header` (und
`groups_header`) jetzt ausdrücklich; der Gateway muss diese Header von außen weiterhin entfernen. Die E-Mail-Adresse
kommt aus `email_header` (Standard `X-Auth-Request-Email`, wie oauth2-proxy sie weitergibt), ein Name zum Anzeigen aus
`name_header` (ohne Standard, etwa `X-Auth-Request-Preferred-Username`); an diese Adresse schickt der Redaktionsserver
seine E-Mails (siehe *E-Mails an die Redaktion*).

**Der Entwicklungsmodus macht jeden Request zum Administrator** und ist deshalb gesichert: Der Server **verweigert den
Start**, wenn `dev_user` gesetzt ist und er auf einer Adresse lauscht, die andere Rechner erreichen (z. B. `:8080`; die
Beispielkonfiguration nutzt `127.0.0.1:8080`), außer mit `authz.dev_allow_remote: true`. Im **Live-Modus wird `dev_user`
ignoriert** (er würde dort jede geschützte Seite zeigen, siehe [*Geschützte Seiten*](SITES.de.md#geschützte-seiten)).

### Erster Start
Ohne Entwicklungsmodus: Gibt es noch kein Konto, schreibt Camus beim Start einen Link ins Log:
`http://localhost:8080/_camus/setup?token=…`, unter der Adresse von `editorial.url`, wo sie gesetzt ist. Der Schlüssel
gilt nur für diesen Prozess und nur bis zum ersten Konto; wer den Server betreibt, kann den ersten Administrator
anlegen, sonst niemand (Versuche werden gebremst). Ohne Browser: `CAMUS_ADMIN_USER` und `CAMUS_ADMIN_PASSWORD`, oder
`CAMUS_ADMIN_PASSWORD_FILE` mit der Datei des Passworts (Container, Automatisierung) oder
`camus user add <name> -role admin`. Danach leitet die Oberfläche nicht angemeldete Browser auf `/_camus/login` (mit
Rücksprung), API-Aufrufe bekommen `401`.

### Konten und Rollen
Konten verwalten Administratoren in der Oberfläche unter **Benutzer** oder im Terminal mit
`camus user list|add|passwd|roles|email|providers|reset-second-factor|disable|enable|delete` (das Terminal wirkt auch
auf einen laufenden Server). Ein Passwort gibt es nie als Kommandozeilenargument: entweder erzeugt Camus ein
**Einmalpasswort** (wird einmal angezeigt, nirgends gespeichert) oder es kommt über `-password-stdin`. Ein Konto mit
Einmalpasswort muss es bei der ersten Anmeldung ändern; bis dahin gibt es nur „Mein Konto“.

**Passwort vergessen?** Wo der Redaktionsserver E-Mails schickt (`mail.from`) und seine Adresse kennt (`editorial.url`),
bietet die Anmeldeseite *Passwort vergessen?* an: Wer den Namen seines Kontos oder dessen E-Mail-Adresse eingibt,
bekommt per E-Mail, in der Sprache der Seite, einen Link, der ein neues Passwort setzt, gültig eine Stunde und einmal.
Die Antwort ist dieselbe, ob es ein solches Konto gibt oder nicht. Nur ein Konto mit Passwort, E-Mail-Adresse und ohne
Sperre bekommt einen Link; eines, das sich über einen Provider anmeldet, bekommt so kein Passwort. Der Link führt immer
zu `editorial.url`, nie zu dem Host, den eine Anfrage nennt, sodass ein gefälschter `Host`-Header ihn nicht woandershin
schicken kann. Das neue Passwort beendet jede Sitzung des Kontos und jeden älteren Link, und es meldet nicht an: Die
Anmeldung danach fragt wie immer nach dem zweiten Faktor, sodass ein Postfach allein kein Konto öffnet, das einen hat.
Eine Adresse fragt höchstens 5-mal in 15 Minuten, ein Konto bekommt in dieser Zeit höchstens 10 Links; das Audit
verzeichnet das neue Passwort als Änderung des Kontos durch sich selbst, `via: reset_link`.
`authz.local.password_reset: false` schaltet es ab.

**Wie läuft die Rollenzuordnung?** Rollen sind Namen am Konto; ein Administrator vergibt sie in der Oberfläche oder im
Terminal. Die Standardrollen:

| Rolle | darf |
|---|---|
| `editor` | Inhalte, Medien, Vorschau, direktes Bearbeiten, Wiederherstellen, Änderungen zur Freigabe einreichen (kein Veröffentlichen; Theme-Dateien und das `_site.yaml` einer Site bleiben bei `admin`) |
| `publisher` | veröffentlichen, Eingereichtes anderer freigeben oder ablehnen (siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)), zurückrollen, Einstellungen speichern |
| `auditor` | den Audit-Server nutzen (frühere Stände) |
| `translator` | die Texte von Camus in der Redaktionsoberfläche in jede Sprache außer Englisch übersetzen; `translator-<code>` (`translator-fr`, `translator-pt-br`) in eine (siehe [*Übersetzen in der Redaktionsoberfläche*](EDITORIAL.de.md#übersetzen-in-der-redaktionsoberfläche)) |
| `moderator` | die Kommentare der Besucher der Sites moderieren, in denen die Rolle arbeitet, ohne den Inhalt zu sehen (siehe [*Kommentare*](SITES.de.md#kommentare)); wer eine Site veröffentlicht, moderiert ihre Kommentare ebenso |
| `admin` | alles, auch Benutzer, Themes hochladen und wählen, Wartung |

Wer nur über Anträge auf Freigabe entscheidet, braucht kein `editor` (siehe
[*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)), ebenso wenig, wer nur übersetzt.

Weitere Rollen (z. B. `mitarbeiter`) sind möglich und für geschützte Seiten gedacht (siehe [*Geschützte
Seiten*](SITES.de.md#geschützte-seiten)). Rollen werden bei **jeder Anfrage** aus dem Konto und seinen Gruppen gelesen:
eine Änderung wirkt sofort, auch für laufende Sitzungen (kein Abmelden nötig). Ein Konto ohne Rolle darf sich anmelden,
aber nichts (die Oberfläche sagt das). Im Header-Modus sind die Gruppen des Gateways zugleich Gruppen und Rollen, 1:1
(`dev_groups` gibt dem Entwicklungsnutzer welche).

### Gruppen
Eine **Gruppe** ist ein Team von Konten, das Rollen trägt: Wer in ihr ist, hat ihre Rollen **zusätzlich zu den
eigenen**, bei jeder Anfrage neu gelesen wie diese. Administratoren verwalten Gruppen unter **Benutzer → Gruppen**
(Name, Titel, Beschreibung, Rollen, Mitglieder); ein Workspace kann Gruppen unter seinen Mitgliedern nennen (siehe
[*Workspaces*](CONCEPTS.de.md#workspaces)). In eine Gruppe kommt ein Konto auf zwei Wegen, die sich mischen lassen:

* **Durch einen Administrator:** im Dialog der Gruppe (ihre Mitglieder) oder des Kontos (seine Gruppen).
* **Durch einen Provider**, der Gruppen zuordnet (siehe unten): Bei **jeder Anmeldung** über ihn sagt der Provider, in
  welchen Gruppen die Person ist, und Camus übernimmt das für diesen Provider: Das Konto kommt in die Gruppen, deren
  Wert im Claim steht, und verlässt die, deren Wert fehlt. Nur der Provider ändert diese Mitgliedschaften; die
  Oberfläche zeigt sie als „über <Provider>“, nur lesend. Sie gelten so, wie der Provider sie bei der letzten Anmeldung
  über ihn genannt hat. Wird der Provider aus der Konfiguration genommen oder ordnet er keine Gruppen mehr zu, zählen
  seine Mitgliedschaften nicht; nimmt man einem Konto den Provider, fallen sie weg.

Ein Provider legt nie eine Gruppe an: Ein Wert des Claims, den die Konfiguration nicht zuordnet oder einer Gruppe
zuordnet, die es nicht gibt, zählt nicht (das Server-Log sagt es). Eine Gruppe darf `admin` tragen; über einen Provider
gibt sie `admin` aber nur, wenn seine Konfiguration `admin: true` sagt. Niemand kann sich selbst `admin` nehmen, weder
über die eigenen Rollen noch durch Verlassen, Ändern oder Löschen einer Gruppe, und mindestens ein aktiver Administrator
bleibt immer (gezählt werden die eigene Rolle und Gruppen, in die ein Administrator das Konto aufgenommen hat). Gruppen
stehen mit den Konten in `users.json`. API: `GET /_camus/api/groups` (Rolle `publisher`: die Gruppen mit Rollen und
Mitgliedern, für die Dialoge der Workspaces), `POST /_camus/api/groups`, `PATCH|DELETE /_camus/api/groups/{name}` (Rolle
`admin`; `members` sind alle Konten, die ein Administrator aufnimmt), und `groups` in `POST|PATCH /_camus/api/users`.

### Anmeldung über Google, Keycloak und andere
Außer mit dem Passwort können sich die Konten von Camus über einen **OpenID-Connect-Dienst** anmelden: Google (zum
Beispiel den Google Workspace eines Vereins), Keycloak oder jeden anderen. Jede solche Anmeldeart ist ein **Provider**
in `authz.providers`; das Passwort gibt es immer zusätzlich (der erste Administrator behält es als Zugang, wenn der
Dienst nicht erreichbar ist). Wie auch immer sich jemand anmeldet: **Konto, Rollen und Sitzung sind die von Camus**. Die
Rollen vergibt ein Administrator unter **Benutzer**, genau wie bei Konten mit Passwort. Der Dienst sagt nur, wer jemand
ist, und mit `groups`, in welchen Gruppen von Camus.

```yaml
authz:
  local:
    dir: /srv/camus/data/auth
  providers:
    - name: google                                  # in den Adressen (/_camus/auth/google/…) und in den Konten: später nicht umbenennen
      type: google
      client_id: 1234-abc.apps.googleusercontent.com
      client_secret_env: CAMUS_GOOGLE_CLIENT_SECRET # oder client_secret_file: /etc/camus/google-secret; nie in der Konfiguration selbst
      domains: [verein.example]                     # nur Konten dieses Workspace (der Claim hd)
      accounts: domain                              # invite (Standard) | domain
      # title: Google                               # auf dem Knopf: „Mit Google anmelden“
      # redirect_url: https://redaktion.example.org/_camus/auth/google/callback   # Standard: die Adresse der Anfrage
    - name: sso
      type: oidc                                    # Keycloak und jeder andere OpenID-Connect-Dienst
      title: Vereins-SSO
      issuer: https://sso.example.org/realms/verein # genau so, wie sich der Dienst selbst nennt
      client_id: camus
      client_secret_file: /etc/camus/sso-secret
      groups:                                       # wahlweise: der Claim nimmt Leute in Gruppen von Camus auf (siehe Gruppen)
        claim: groups                               # Punkte führen in verschachtelte Claims: realm_access.roles
        map:                                        # ein Wert des Claims: die Gruppe von Camus
          /redaktion: redaktion
          /vorstand: vorstand
        # admin: true                               # eine Gruppe darf über diesen Provider admin geben (Vorgabe: nein)
        # scope: groups                             # ein weiterer Scope, falls der Dienst einen für den Claim will (Okta)
```

**Wie man zu einem Konto kommt** (`accounts`):

* **`invite`** (Standard): Ein Administrator legt das Konto unter **Benutzer → Neues Konto → Anmeldung: über Google**
  an, nur mit E-Mail-Adresse und Rollen (oder `camus user add -provider google -email anna@example.org -role editor`).
  Das Konto hat kein Passwort; sein Anmeldename entsteht aus der Adresse (`anna.berg` aus `anna.berg@example.org`,
  `anna.berg-2`, wenn der vergeben ist), und ohne Anzeigenamen übernimmt es den, den Google bei der ersten Anmeldung
  mitteilt. Die **erste** Anmeldung über Google mit dieser Adresse (von Google bestätigt) verknüpft das Google-Konto
  damit; danach zählt nur noch Googles ID für die Person, nie wieder die Adresse. Ein bestehendes Konto (auch eines mit
  Passwort) bekommt Google unter **Bearbeiten** dazu oder mit `camus user providers <name> google`. Wer nicht eingeladen
  ist, landet auf der Anmeldeseite mit „Für dich gibt es noch kein Konto“.
* **`domain`**: Wer aus `domains` sich anmeldet, bekommt ein Konto **ohne Rollen** (Name aus der Adresse, Anzeigename
  vom Dienst). Ohne Rolle zeigt die Oberfläche nur den Hinweis, einen Administrator zu fragen; in der Benutzerliste
  steht das Konto als „wartet auf eine Rolle“, und der Administrator gibt ihm etwa `editor`. Einladungen gehen hier
  ebenso.

**Wer sich überhaupt anmelden darf:** Mit `domains` nur Personen dieser Domänen; bei Google ist das der **Workspace**
des Kontos (der Claim `hd`, ein privates Gmail-Konto mit passender Adresse kommt also nicht durch), bei anderen Diensten
die Domäne der E-Mail-Adresse, die der Dienst nennt (eine Adresse, die er nicht bestätigt, macht kein Konto, bis ein
Link sie bestätigt, siehe unten). Ohne `domains` (nur mit `invite`) jeder, den ein Administrator eingeladen hat, auch
mit privater Adresse. Ein gesperrtes Konto kommt nicht hinein, egal was der Dienst sagt. Wer einem Konto einen Provider
wegnimmt (oder es sperrt), beendet seine Sitzungen sofort; wer aus dem Workspace entfernt wird, kann sich nicht mehr
anmelden, eine laufende Sitzung hält aber bis `session_ttl`, außer das Konto wird auch in Camus gesperrt.

**Ein Dienst, der die Adresse nicht bestätigt** (Microsoft Entra ID sendet kein `email_verified`), nimmt trotzdem eine
Einladung an und macht mit `accounts: domain` das Konto einer Adresse von `domains`: Wo der Redaktionsserver E-Mails
sendet (siehe *Passwort vergessen?*), schickt die erste Anmeldung über ihn einen Link an die Adresse, die der Dienst
genannt hat, zur Anmeldeseite unter `editorial.url` (`?through=`, 30 Minuten gültig, in der Sprache der Anmeldeseite),
und die Anmeldeseite sagt, dass er unterwegs ist; ihr Knopf schließt die Anmeldung ab, als hätte der Dienst die Adresse
bestätigt. Der Link gilt nur in dem Browser, der sich angemeldet hat; der behält einen Zufallswert, dessen Hash der Link
trägt (Cookie `camus_through`): Wer einem Dienst die Adresse eines anderen nennt, bekommt einen Link, den er nie sieht,
und die Inhaberin der Adresse, die ihn woanders öffnet, schließt nichts ab. Die Antwort ist dieselbe, ob eine Einladung
wartet oder nicht; eine Netzadresse fragt höchstens 5-mal in 15 Minuten, eine E-Mail-Adresse bekommt höchstens 10 Links.
Einmal verbunden, meldet sich das Konto über die ID an, die der Dienst nennt, und mit `domains` über die Domäne der
Adresse, die er jetzt nennt, bestätigt oder nicht; ohne E-Mails findet eine Anmeldung über einen solchen Dienst nur die
Konten, die schon verbunden sind.

**Google einrichten** (Google Cloud Console, mit einem Konto des Workspace):

1. Ein Projekt anlegen (oder eines nehmen), dann **APIs & Dienste → OAuth-Zustimmungsbildschirm**: Nutzertyp **Intern**.
   Dann können sich überhaupt nur Konten des Workspace anmelden, bevor Camus `domains` selbst prüft. Bereiche: `openid`,
   `email`, `profile`.
2. **Anmeldedaten → Anmeldedaten erstellen → OAuth-Client-ID**, Anwendungstyp **Webanwendung**. **Autorisierter
   Weiterleitungs-URI**: `https://<Adresse der Redaktion>/_camus/auth/google/callback` (genau so, mit dem `name` des
   Providers; für einen lokalen Test `http://localhost:8080/_camus/auth/google/callback`).
3. Die Client-ID kommt in `client_id`, der Clientschlüssel in die Datei von `client_secret_file` (Kubernetes: ein
   Secret, als Volume eingehängt; systemd: `LoadCredential=`) oder in die Umgebungsvariable, die `client_secret_env`
   nennt (siehe *Geheimnisse* unter *Sicherheit*).
4. Hinter einem Proxy sorgt `trust_forwarded_host` (mit `trusted_proxies`) dafür, dass der Weiterleitungs-URI die
   öffentliche Adresse und `https` nutzt; sonst `redirect_url` setzen.

**Keycloak:** ein Client mit eingeschalteter *Client authentication* (vertraulich) und *Standard flow*, der
Weiterleitungs-URI wie oben mit dem Namen des Providers (`…/_camus/auth/sso/callback`), `issuer` die Adresse des Realms
(`https://sso.example.org/realms/verein`). Für Gruppen: ein Mapper *Group Membership* am Client (oder an seinem eigenen
Scope) mit dem Token-Claim-Namen `groups` und eingeschaltetem *Add to ID token*; mit *Full group path* sind die Werte
Pfade wie `/redaktion`, wie im Beispiel. Der Claim muss im **ID-Token** stehen: Camus fragt den Userinfo-Endpunkt nicht.
Realm-Rollen (`realm_access.roles`) gehen genauso. Ein Claim, dessen Name selbst Punkte hat
(`https://example.org/groups`), wird zuerst unter seinem ganzen Namen gesucht.

**Wie es funktioniert:** der Authorization-Code-Flow mit PKCE, `state` und `nonce`; deren Zustand wartet höchstens 10
Minuten in einem eigenen verschlüsselten Cookie. Camus tauscht den Code direkt beim Token-Endpunkt des Dienstes gegen
das ID-Token, mit dem Clientschlüssel, über TLS. Die **Signatur** des Tokens prüft es trotzdem, mit den Schlüsseln, die
der Dienst unter der `jwks_uri` seines Discovery-Dokuments veröffentlicht, denn die Claims `amr` und `acr` entscheiden
über den Zweitfaktor: RSA (RS256 bis RS512, PS256 bis PS512, mindestens 2048 Bit), ECDSA (ES256 bis ES512) und Ed25519
(EdDSA); ein Token, das mit `none` oder mit dem Clientschlüssel (HS256) signiert ist, wird abgelehnt. Danach prüft es
Aussteller, Empfänger, Ablauf und Nonce. Die Endpunkte und die Schlüssel liest Camus bei der ersten Anmeldung aus
`<issuer>/.well-known/openid-configuration` (der Server startet ohne den Dienst) und danach einmal am Tag; ein Token mit
einem Schlüssel, der in der Menge fehlt, lässt sie neu lesen, höchstens einmal in der Minute (der Dienst hat seine
Schlüssel gewechselt). Ist der Dienst dann nicht erreichbar, bleibt, was vorher gelesen wurde. Ein Fehler in der
Konfiguration (ein unbekannter Typ, ein fehlender Schlüssel, eine Domäne ohne Punkt) verhindert den Start mit einer
Meldung, die den Eintrag nennt.

**Ein eigener Provider:** Ein Provider ist ein Go-Paket, das seinen Typ in `init` mit `auth.RegisterProvider` anmeldet
(wie ein `database/sql`-Treiber) und in `internal/app` importiert wird, oder in einem eigenen Programm, das `app.Main`
ausführt (siehe dort); `internal/auth/oidc` ist das Beispiel. Es implementiert `auth.Provider` (seinen Knopf und seine
Endpunkte unter `/_camus/auth/<name>/`) und ruft, sobald der Dienst gesagt hat, wer jemand ist, `Host.Complete` auf:
Camus findet oder legt dann das Konto an und startet die Sitzung.

### Zweiter Faktor und Passkeys
Ein Passwort allein lässt sich erraten, abfischen oder von einem anderen Dienst kennen. Zwei Arten von zweitem Faktor
machen eine Anmeldung damit stärker, und ein Konto kann beide haben:

* **Passkeys** (WebAuthn): Das Handy, der Computer oder ein Sicherheitsschlüssel bewahrt einen Schlüssel für die Adresse
  der Redaktion auf und fragt nach PIN, Fingerabdruck oder Gesicht, bevor er damit signiert. Ein Passkey meldet allein
  an, ohne das Passwort, und er ist zugleich der zweite Faktor des Passworts. Niemand kann ihn abfischen: Er antwortet
  nur der Adresse, für die er gemacht wurde. Wer einen will, fügt ihn unter **Mein Konto → Passkeys** hinzu: Das
  Passwort bestätigt, dass man es selbst ist, der Passkey bekommt einen Namen, und der Browser fragt, wo er ihn
  aufbewahren soll (auf diesem Gerät, auf dem Handy, auf einem Sicherheitsschlüssel). Ein Konto hat höchstens 20.
* Eine **Authenticator-App** (TOTP, RFC 6238: Microsoft Authenticator, Google Authenticator, 1Password oder eine andere)
  gibt einen Code, den eine Anmeldung mit dem Passwort zusätzlich braucht. Wer eine will, richtet sie unter **Mein Konto
  → Authenticator-App** ein: Das Passwort bestätigt, dass man es selbst ist, die App liest einen QR-Code (oder den
  eingetippten Schlüssel), und ihr erster Code schließt die Einrichtung ab. Das Konto bekommt dann **10
  Wiederherstellungscodes**, nur dieses eine Mal angezeigt: Jeder meldet es einmal ohne die App an. Eine neue App
  ersetzt die alte und deren Wiederherstellungscodes.

```yaml
authz:
  local:
    dir: /srv/camus/data/auth
    second_factor: required     # optional (Voreinstellung) | required | off
```

* **`optional`** (Voreinstellung): Wer will, fügt einen Passkey hinzu oder richtet eine App ein; eine Anmeldung mit dem
  Passwort eines Kontos, das eines davon hat, braucht von da an eines davon.
* **`required`**: Jedes Konto, das sich mit seinem Passwort anmeldet, braucht einen zweiten Faktor. Eines ohne fügt bei
  seiner nächsten Anmeldung einen Passkey hinzu oder richtet eine App ein, bevor es eine Sitzung bekommt (die Anmeldung
  wartet 15 Minuten darauf); ein Konto mit Einmalpasswort ändert es danach.
* **`off`**: Niemand fügt einen Passkey hinzu oder richtet eine App ein. Was vorher da war, zählt weiter, damit das
  Ausschalten kein Konto hinter seinem Rücken schwächt.

**Bei der Anmeldung** mit dem Passwort fragt die Seite danach nach einem Passkey oder einem Code der App und wartet 5
Minuten darauf. Ein Code zählt in seinen 30 Sekunden und in denen davor und danach (für Uhren, die ein wenig abweichen),
und nur einmal. Falsche Codes und Passkeys nach dem Passwort werden wie falsche Passwörter gebremst, je Konto und
Adresse und, aus Browsern, in denen sich das Konto noch nicht angemeldet hat, je Konto. Der Knopf **Mit Passkey
anmelden** meldet mit einem Passkey allein an: Der Browser bietet die an, die er für die Adresse aufbewahrt, und der
gewählte nennt das Konto; falsche werden je Adresse gebremst.

**Synchronisiert oder auf einem Gerät:** Ein Passkey, den ein Passwortmanager oder das Handy auf die anderen Geräte der
Person kopiert (iCloud-Schlüsselbund, Google Passwortmanager, 1Password), ist ebenso sicher vor dem Abfischen, lebt aber
überall dort; einer auf einem Sicherheitsschlüssel (etwa einem YubiKey) verlässt ihn nie. Die Liste der Passkeys sagt,
welcher welcher ist, so wie der Authenticator es meldet (die Flags BE und BS von WebAuthn), und eine Richtlinie kann
einen verlangen, der auf seinem Gerät bleibt (siehe unten).

**Wie es funktioniert:** Camus verlangt einen auffindbaren Schlüssel und die Prüfung der Person (PIN, Fingerabdruck,
Gesicht), nimmt keine Attestierung entgegen (welches Fabrikat der Schlüssel ist, prüft es nicht) und akzeptiert die
Algorithmen ES256, EdDSA und RS256. Es prüft bei jeder Antwort die Herkunft, die Adresse, für die sie gemacht wurde (die
RP-ID: der Host der Adresse der Redaktion, ein Passkey gehört also zu diesem Host und wird nach einem Umzug neu
hinzugefügt), und ihre Signatur, jede Herausforderung nur einmal und 5 Minuten lang, und den Zähler der Signaturen des
Schlüssels: Einer, der nicht steigt, deutet auf einen kopierten Schlüssel, und die Anmeldung wird abgelehnt
(`copied_passkey`). Der Passkey einer Anmeldung mit dem Passwort gehört zum selben Konto.

**Das Handy ist weg?** Ein Wiederherstellungscode meldet einmal an, und unter **Mein Konto** richtet die Person eine
neue App ein; ein anderer Passkey meldet ebenso an. Ohne beides nimmt ein Administrator die zweiten Faktoren unter
**Benutzer → Zweite Faktoren entfernen** weg (oder `camus user reset-second-factor <name>`): die App, ihre
Wiederherstellungscodes und die Passkeys. Die Sitzungen des Kontos enden, und wo es einen zweiten Faktor braucht,
richtet es bei seiner nächsten Anmeldung einen ein. Einen weggenommenen Passkey löscht man auch auf dem Gerät, wo der
Browser ihn sonst weiter anbietet. Die Liste der Benutzer zeigt „Passwort und App“ und die Passkeys („2 Passkeys“), und
„Passwort, zweiter Faktor fehlt“ (oder „Passkey fehlt“) für ein Konto, das einen braucht und noch keinen hat. Das
Geheimnis einer App liegt in `users.json`, verschlüsselt mit dem Sitzungsschlüssel; von den Wiederherstellungscodes nur
ihre SHA-256-Hashes, von einem Passkey sein öffentlicher Schlüssel.

**Über einen Provider** fragt der Dienst nach seinem eigenen zweiten Faktor; Camus fragt dann nach keinem. Was der
Dienst getan hat, sagt sein ID-Token: der Claim `amr` (die Methoden, RFC 8176: `mfa`, `otp`, `hwk` …) und der Claim
`acr` (eine Stufe, die der Dienst festlegt; `phr` und `phrh` sagen, wie OpenID sie festlegt, dass er die Person so
angemeldet hat, dass niemand es abfischen konnte, bei `phrh` mit einem Schlüssel in Hardware). Mit `second_factor` lehnt
ein Provider eine Anmeldung ohne einen ab:

```yaml
  providers:
    - name: sso
      type: oidc
      # ... wie oben
      second_factor:
        required: true            # eine Anmeldung ohne zweiten Faktor wird abgelehnt
        # amr: [mfa, otp, hwk]    # die Werte von amr, die als zweiter Faktor zählen (Voreinstellung: mfa)
        # acr: [gold]             # Stufen von acr, die ebenso zählen
        # acr_values: [gold]      # verlangt diese Stufen vom Dienst (der Parameter acr_values der Anmeldung)
```

Welchen der beiden Claims ein Dienst schickt, und mit welchen Werten, sagt seine Dokumentation; Google schickt keinen,
deshalb wird `second_factor` für `type: google` abgelehnt (dort stattdessen die Bestätigung in zwei Schritten im
Workspace verlangen). Auf welchem Weg sich jemand auch anmeldet, die Sitzung behält, wie: Die Einträge des Audit-Logs
tragen `actor.mfa`, `actor.amr` und `actor.acr` (bei einem Passkey `hwk` und `phrh`, oder `swk` und `phr`, wo er
synchronisiert ist; `actor.via` ist `passkey` bei einem allein), und eine abgelehnte Anmeldung nennt den Grund
(`wrong_code`, `wrong_passkey`, `copied_passkey`, `second_factor`, `no_second_factor`).

**Eine Richtlinie eines Programms**, das auf Camus aufbaut (`server.RegisterSignInPolicy`, siehe `auth.SignInPolicy`),
sagt, wie stark die Anmeldung jedes Kontos sein muss, egal auf welchem Weg es sich anmeldet (`authz.Strength`): mit
einem zweiten Faktor (mit dem Passwort ein Passkey oder eine App, eingerichtet wie bei `required`; über einen Provider
ein ID-Token, das einen zweiten Faktor meldet), mit einem Passkey (mit dem Passwort ein Passkey, die Codes einer App
zählen nicht; über einen Provider die Stufe `phr` oder `phrh`) oder mit einem Passkey, der auf seinem Gerät bleibt
(einer, der nicht synchronisiert ist; über einen Provider `phrh`). Eine Konfiguration, die die Richtlinie nicht erlaubt,
verhindert den Start, in jedem Modus.

### E-Mails an die Redaktion
Der Redaktionsserver sagt seinen Leuten per E-Mail, was sie tun sollen oder wissen müssen, sobald er eine
Absenderadresse hat (`mail.from`, über `mail.smtp` wie oben; ohne gehen die E-Mails ins Log):

```yaml
editorial:
  url: https://redaktion.example.org   # die Adresse der Redaktionsoberfläche, für die Links der E-Mails
mail:
  from: "Camus <redaktion@example.org>"
```

* **Anträge auf Freigabe:** Wer über einen Antrag entscheiden darf, erfährt beim Einreichen davon: die Reviewer seines
  Workspace, seine Manager, wo sie entscheiden, sonst die Publisher (siehe
  [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe) und [*Workspaces*](CONCEPTS.de.md#workspaces)); nie, wer
  ihn eingereicht oder einige seiner Änderungen geschrieben hat, denn die dürfen nicht entscheiden. Ebenso bei einem
  Notfall, der zu bestätigen ist. Wo die Regeln mehrerer Freigaben einer eine Frist geben, erfährt, wer sie geben darf,
  noch einmal davon, sobald ihre Erinnerung fällig ist, und ist sie überfällig, auch jede Person, an die sie eskaliert
  (siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)).
* **Entscheidungen:** Wer einen Antrag eingereicht hat, erfährt, was daraus wurde (freigegeben, und ob er live ist oder
  auf seinen Zeitpunkt wartet; abgelehnt, mit der Begründung; ein Notfall bestätigt; zu seinem Zeitpunkt nicht live, mit
  dem Grund; von jemand anderem zurückgezogen, oder weil sich sein Release nicht vorbereiten ließ), und ebenso die
  Manager seines Workspace.
* **Aufgaben:** Wer eine Aufgabe bekommt, erfährt davon (mit ihrem Text und Fälligkeitstag); für wen eine Aufgabe ist
  und wer sie angelegt hat, erfährt von den Kommentaren dazu. Eine Aufgabe für eine Rolle meldet niemandem etwas.
* **Der Katalog:** Die Administratoren erfahren von einer neueren Version einer Erweiterung oder eines Themes, die aus
  einem Katalog installiert wurden, und von einer installierten Version, die ihr Katalog zurückgezogen hat (siehe [*Der
  Katalog*](CONCEPTS.de.md#der-katalog) unter *Erweiterungen*).
* **Überschrieben:** Wer Änderungen an einer Seite gemacht hat, über die jemand anderes gespeichert hat, ohne sie
  gesehen zu haben, erfährt davon, mit dem, was davon verloren ist (siehe *Überschrieben* unter [*Direkt in der Seite
  bearbeiten*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)).
* **Kommentare:** Wer eine Site moderiert, die Kommentare ihrer Besucher annimmt (wer sie veröffentlicht, und die Rolle
  `moderator`), hört von jedem neuen, der wartet, und von jeder Meldung eines Besuchers, mit dem, was der KI-Dienst
  fand, wo er sie prüft (siehe [*Kommentare*](SITES.de.md#kommentare)).
* **Wer sie bekommt:** die Konten der eingebauten Anmeldung (mit Passwort oder über einen Anbieter), die eine
  E-Mail-Adresse haben (unter **Benutzer**), in der Sprache, die sie für die Oberfläche gewählt haben (sonst Englisch);
  niemand bekommt eine E-Mail über das, was er selbst getan hat. Über ein Gateway (Header-Modus) kommt die Adresse aus
  `authz.email_header`: Von diesen Personen führt Camus kein Konto, also merkt es sich in ihren Benutzereinstellungen,
  wie es sie zuletzt gesehen hat (Adresse, Name, Rollen und Gruppen; geschrieben, wenn sich davon etwas geändert hat,
  sonst einmal am Tag), und schreibt allen, die es in den letzten 30 Tagen gesehen hat, mit den Rollen und Gruppen von
  damals; wer sich nie mit Adresse angemeldet hat oder seit 30 Tagen nicht mehr, bekommt keine. Unter **Mein Konto →
  Einstellungen → E-Mails** wählt jede Person für jede Art, ob sie **sofort** kommt (die Voreinstellung), **einmal am
  Tag** oder **gar nicht** (`PATCH /_camus/api/me/settings` mit
  `{"mail_off": {"approvals", "decisions", "tasks", "catalog", "overwritten", "comments"}}`, jeweils `true` für aus, und
  `{"mail_digest": {…}}`, dieselben Arten, jeweils `true` für einmal am Tag; den Katalog nur Administratoren, wo es
  einen gibt); `GET /_camus/api/me` hat `mail` (`null`: der Server verschickt keine, sonst die Adresse `address`, an die
  sie gehen, `""` für keine, wie viele E-Mails auf die E-Mail am Tag warten als `collected`, wann sie hinausgeht als
  `next` und die Zeitzone ihrer Uhrzeit als `zone`).
* **Einmal am Tag:** Die E-Mails einer so gewählten Art warten in den Benutzereinstellungen der Person, so wie sie für
  sie geschrieben wurden, und gehen zusammen in einer E-Mail hinaus, jede unter ihrem Betreff, in der Reihenfolge, in
  der sie kamen: um `digest_at` (`"07:00"`, wenn die Person keine andere Uhrzeit gewählt hat) in `digest_zone`, der
  Zeitzone des Browsers, in dem sie es gewählt hat (die Oberfläche schickt sie mit; ohne die der Standard-Site), zur
  ersten solchen Uhrzeit nach der ältesten von ihnen. Eine seitdem abgeschaltete Art geht nicht mehr mit; wer keine Art
  mehr sammelt, bekommt, was wartet, innerhalb einer Minute; wer keine Adresse mehr hat, nichts. Höchstens 200 warten
  für eine Person (darüber hinaus gehen die ältesten). Da sie in den Einstellungen warten, überstehen sie einen
  Neustart; der Redaktionsserver (bei mehreren Replicas sein Leader) schaut jede Minute, ob welche fällig sind.
  `camus.mail.messages` zählt die E-Mail am Tag als `digest`.
* **Links:** Mit `editorial.url` führt jede E-Mail an ihren Ort in der Oberfläche: `/_camus/ui/#/approvals`, oder die
  Aufgabe (`#/tasks?task=<id>`, das sie öffnet). Ohne nennen sie den Ort (*Freigaben*, *Aufgaben*), und der Server warnt
  beim Start.
* **Versand:** im Hintergrund, in der Reihenfolge, in der sie entstehen, höchstens `mail.per_minute` pro Minute
  (Voreinstellung 60), getrennt von denen der Abos. Fällt der Mailserver aus, versucht der Server dieselbe E-Mail eine
  Minute später wieder und dann in größeren Abständen (höchstens eine Stunde), einen Tag lang; eine Adresse, die der
  Mailserver endgültig ablehnt, wird übersprungen, und eine E-Mail, die sich nicht als solche schreiben lässt (ein
  Empfänger, der keine Adresse ist), wird sofort verworfen, mit einem Fehler im Log, damit sie keine nach ihr aufhält.
  Ein Zeilenumbruch im Betreff, den der Titel einer Aufgabe mitbringen kann, geht als Leerzeichen. `camus.mail.messages`
  zählt sie (`request`, `decision`, `task`).
* **Warteschlange:** Jede E-Mail wartet als eigene Datei in `mail.queue` (eingerichtet wie `drafts`: Standard
  `{driver: fs, dir: ./data/mail-queue}`, auch `sql` oder ein Bucket), bis sie verschickt oder übersprungen ist. Was
  beim Anhalten des Servers wartet, geht nach seinem Start hinaus, vor allem Neuen, und ihr Tag zählt ab dem Schreiben;
  bei einem Neustart mitten im Versand kann diese eine E-Mail zweimal hinausgehen. In Kubernetes gehört die
  Warteschlange auf ein Volume (etwa `/data/mail-queue`) oder in einen Bucket, wo der nächste Leader sie findet (siehe
  [*Active/Passive*](OPERATIONS.de.md#activepassive)). `camus.mail.queued` und `camus.mail.age` sagen, wie viele warten
  und seit wann; der Alert `CamusEditorMailStuck` schlägt nach einer Stunde an.

### Sicherheit
* **Passwörter:** argon2id (19 MiB, 2 Durchläufe, nach OWASP; die Parameter stehen im Hash und lassen sich später
  erhöhen), je Hash eigenes Salz, nie im Klartext. Regeln: mindestens 10 Zeichen, nicht der Name, nicht aus einer
  kleinen Liste verbreiteter Passwörter, keine Zusammensetzungszwänge. Gleichzeitige Hashes sind begrenzt.
* **Anmeldung:** unbekannter Name, gesperrtes Konto und falsches Passwort erzeugen dieselbe Antwort **und brauchen
  gleich lang**. Drosselung: 5 Fehlversuche je (Name, Adresse) sperren dieses Paar 15 Minuten (ein Angreifer sperrt also
  sich selbst, nicht das Opfer), dazu höchstens 20 je Adresse; eine IPv6-Adresse zählt als ihr `/64`, das Netz, das ein
  Anschluss meist ganz bekommt. Gegen das Raten von vielen Adressen aus gibt es ein Limit je Konto: 10 Fehlversuche in
  15 Minuten aus Browsern, in denen sich das Konto noch nicht angemeldet hat, sperren es für solche Browser 15 Minuten
  (ein unbekannter Name zählt ebenso). Ein Browser, in dem sich das Konto angemeldet hat, trägt ein **Geräte-Cookie**
  (`camus_device`: verschlüsselt, ein Jahr, die letzten 5 Konten, nur für `/_camus/auth/`, übersteht die Abmeldung) und
  bleibt verschont: wer bei einem Konto rät, kann andere Browser eine Weile aussperren, nicht aber den, in dem es sich
  sonst anmeldet (OWASP, Device Cookies). Hinter einem Proxy kommt die Adresse aus `X-Forwarded-For` (nur mit
  `trust_forwarded_host`): mit `trusted_proxies` der erste Eintrag von rechts, der kein Proxy ist, sonst der letzte; die
  Zähler liegen im Speicher der Instanz. Jede Passwortprüfung belegt einen von wenigen Hash-Plätzen (je 19 MiB): ein
  Schwall von Anmeldungen wartet, statt den Speicher zu erschöpfen. Ein Versuch zählt, sobald er kommt: die, die noch
  geprüft werden, belegen Platz unter den Grenzen, so dass ein Schwall nicht mehr Prüfungen bekommt, als die Grenzen
  fehlschlagen lassen, und die übrigen sofort abgewiesen werden.
* **Sitzungen:** ein verschlüsseltes und beglaubigtes Cookie (AES-256-GCM), `HttpOnly`, `SameSite=Lax`, `Secure` bei
  HTTPS (auch hinter einem Proxy mit `X-Forwarded-Proto`). Der Server führt neben der Benutzerdatei eine **Liste der
  Sitzungen** (`sessions.json`: Konto, wie und wann es sich angemeldet hat, von welcher Adresse und mit welchem Browser,
  seine letzte Anfrage, nie das Cookie selbst), und ein Cookie, dessen Sitzung nicht darin steht, meldet niemanden an,
  wie gültig sein Siegel auch ist: **Abmelden beendet seine Sitzung**, auch ein kopiertes Cookie, und die anderen
  Sitzungen des Kontos laufen weiter. Eine Sitzung endet nach `session_idle` ohne Anfrage (Voreinstellung 1 h; die
  letzte Anfrage wird auf die Minute genau festgehalten) und spätestens nach `session_ttl` (Voreinstellung 12 h);
  Passwortwechsel, Zurücksetzen, Sperren und das Wegnehmen eines Providers erhöhen die „Epoche“ des Kontos und beenden
  alle seine Sitzungen sofort. Unter **Mein Konto → Sitzungen** sieht man, wo man angemeldet ist, und beendet einzelne
  Sitzungen oder alle anderen (`GET /_camus/auth/sessions`, `POST /_camus/auth/sessions/end` mit `{"id": …}` oder
  `{"others": true}`); ein Administrator tut dasselbe für jedes Konto
  (`GET`/`DELETE /_camus/api/users/{name}/sessions[/{id}]`), nie für die Sitzung, in der er arbeitet. Jedes Ende steht
  im Audit-Log: Abmelden als `auth.logout`, die anderen als `auth.session.end` mit dem Grund (`ended` von dem, den der
  Akteur nennt, `idle`, `expired`, `account`), die der Server binnen einer Minute findet.
* **API-Tokens:** Ein Konto legt sie unter **Mein Konto → API-Tokens** für seine Skripte an: einen Namen, die Rollen
  (die des Kontos oder weniger) und wie viele Tage es gilt (Voreinstellung 90, höchstens `api_tokens.max_ttl`, ohne
  Einstellung ein Jahr). Das aktuelle Passwort bestätigt es; ein Konto ohne Passwort braucht eine Anmeldung der letzten
  15 Minuten, und eine Sitzung, die schwächer ist, als die Anmeldungen des Kontos jetzt sein müssen, legt keines an. Ein
  Skript schickt es als `Authorization: Bearer camus_<id>_<geheimnis>`, und es gilt **nur für die API
  (`/_camus/api/`)**: nicht für die Oberfläche, die Seiten oder `/_camus/auth/`, ein Skript ändert also kein Passwort,
  beendet keine Sitzung und legt kein weiteres Token an. Seine Rollen sind die, die es nennt, soweit das Konto sie zur
  Zeit der Anfrage hat; was das Konto in einer Site oder einem Workspace namentlich oder über seine Gruppen darf (als
  Manager, Mitglied, Prüfer), darf das Token dort auch, soweit seine Rollen reichen. Es kann noch weniger: **nur lesen**
  (`read_only`; jede Anfrage, die schreibt, wird mit 403 abgelehnt), oder **nur in einigen Sites** arbeiten (`sites`,
  gewählt aus denen, die das Konto sieht): Es sieht keine andere Site, veröffentlicht nichts sonst, tut nichts, was den
  ganzen Arbeitsbaum erfasst, und schreibt nichts außerhalb seiner Sites, etwa in die Bibliothek; ein so beschränktes
  Token hat nicht die Rolle `admin`, die in allen arbeitet. Das Token erscheint einmal; `users.json` hält nur den
  SHA-256 seines Geheimnisses (256 Bit) und seine letzte Anfrage (auf die Minute). Es gilt, bis es abläuft oder
  widerrufen wird (vom Konto oder von einem Administrator unter **Benutzer → Tokens**,
  `GET`/`DELETE /_camus/api/users/{name}/tokens[/{id}]`): Ein neues Passwort beendet es nicht, ein gesperrtes Konto
  lässt es nichts gelten, solange es gesperrt ist, ein gelöschtes nimmt es mit. Mit `api_tokens: {enabled: false}` gilt
  kein Token. Ein Token erreicht die API ohne zweiten Faktor, deshalb können die Regeln der Anmeldung eines Programms
  (siehe `auth.SignInPolicy`) die Tokens eines Kontos von Rollen fernhalten: Eines mit einer solchen Rolle wird nicht
  angelegt, eines von vorher gilt nichts und ist in der Liste so markiert, und zur Wahl stehen nur die Rollen, die sie
  erlauben. Im Audit-Log stehen `auth.token.create` und `auth.token.revoke`; die Anfragen eines Skripts nennen den
  Akteur mit `via: token` und der ID des Tokens, und ein abgewiesenes Token ist ein `auth.login` mit `via: token`,
  abgelehnt (`wrong_token`, `expired_token`, `locked`, `tokens_off`, `token_policy`, `throttled`). Falsche Tokens werden
  je Adresse getrennt von den Anmeldungen gedrosselt: Ein kaputtes Skript sperrt niemanden in seinem Büro aus.
* **Verbundene Agenten:** Die App eines Agenten, die selbst kein Token senden kann (der Konnektor einer Chat-App),
  verbindet sich über OAuth mit einem Konto: Die Person erlaubt es auf `/_camus/connect` mit derselben Wahl und
  derselben Bestätigung wie ein API-Token, und **Mein Konto → Verbundene Agenten** listet sie, bis sie widerrufen ist.
  Ihre Tokens gelten nur am MCP-Server, ihre Anfragen nennen den Akteur mit `via: oauth`, und ihre Ablehnungen sind ein
  `auth.login` mit `via: oauth`: die der Tokens und `wrong_resource` (ein Token, das woandershin geschickt wurde als an
  den MCP-Server), `wrong_client`, `wrong_code`, `wrong_verifier`, `too_many_agents`. Siehe [*Agenten
  (MCP)*](API.de.md#agenten-mcp).
* **CSRF:** alle schreibenden Endpunkte (auch die Anmeldung) prüfen `Sec-Fetch-Site`/`Origin`; die Anmeldeseiten haben
  eine strikte CSP und lassen sich nicht einbetten. Ein Skript mit Token schickt kein Cookie und braucht diese Prüfung
  nicht.
* **Schutz vor Aussperren:** der letzte aktive Administrator lässt sich nicht löschen, sperren oder herabstufen (auch
  nicht im Terminal); das eigene Konto lässt sich nicht sperren, löschen oder der Administrator-Rolle berauben.
* **Dateien:** `users.json` (Hashes der Passwörter und der API-Tokens), `sessions.json` (die Liste der Sitzungen) und
  `secret.key` (Sitzungsschlüssel) liegen im Datenverzeichnis `authz.local.dir` mit Rechten `0600`/`0700`; ein Schreiben
  ist atomar und unter einer Sperrdatei, auch zwischen Prozessen. Wer den Schlüssel hat, kann Sitzungen fälschen:
  Verzeichnis persistent halten und nicht ins Repository legen. Geht er verloren, endet nur jede Sitzung (neuer
  Schlüssel beim nächsten Start). `authz.local.dir` kann stattdessen einen Bucket nennen (`s3://bucket/prefix`,
  `azblob://…`, `gs://…`, siehe
  [*Objektspeicher*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage)): Die drei Dateien sind
  dann Objekte unter dem Präfix, die sich die Redaktionsserver und `camus user` teilen. Eine Änderung von anderswo (ein
  gesperrtes Konto, eine Abmeldung, ein neues Token) gilt binnen einer Sekunde: Ein Server fragt den Bucket höchstens
  einmal je Sekunde, ob sich eine Datei geändert hat, mit einer Anfrage, die nichts zurückschickt, wenn nicht. Eine
  Änderung wartet auf ein Sperrobjekt (`users.json.lock`, `sessions.json.lock`) und wird nur über die gelesene Version
  geschrieben, sodass zwei, die zugleich schreiben, nichts verlieren. Ist der Bucket nicht erreichbar, melden die
  zuletzt gelesenen Konten weiter an, und Änderungen werden abgelehnt.
* **Provider:** Die Identität ist (Provider, die ID des Dienstes für die Person), nie die E-Mail-Adresse allein: Sie
  stellt nur die Verknüpfung einer Einladung her, und nur, wenn der Dienst sie bestätigt. Jede Anmeldung über einen
  Provider und jede Abweisung mit ihrem Grund steht im Server-Log (Weg, Adresse, IP).
* **Geheimnisse** stehen nie in der Konfiguration: der Clientschlüssel eines Providers, das Passwort des Mailservers,
  das Token der Mitteilungen und eines Plugins, der Schlüssel von ACME kommen jeweils aus einer Datei (`…_file`) oder
  aus einer Umgebungsvariable (`…_env`). Eine Datei ist der bessere Weg: ein Secret von Kubernetes, als Volume
  eingehängt, das der Cluster an Ort und Stelle erneuert, oder ein Credential von systemd (`LoadCredential=`), das nur
  der Dienst liest; eine Umgebungsvariable sehen mehr (`/proc/<pid>/environ`, die Prozesse, die er startet, die Abzüge
  eines Absturzes). Leerzeichen und das Zeilenende um ein Geheimnis in einer Datei zählen nicht. Da jeder Start die
  Konfiguration festhält (siehe [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse)), wird eine Einstellung mit
  freiem Text abgelehnt, deren Name sagt, dass sie ein Geheimnis hält: eine Variable eines Plugins (`env`: `API_KEY`,
  `ACCESS_TOKEN`, `DB_PASSWORD`; stattdessen nennt `pass_env` die Variable des Servers), auch die der Plugins der
  KI-Assistenz (`OPENAI_API_KEY`).
* **Protokoll:** Anmeldungen, Fehlversuche, Sperren, Konten- und Rollenänderungen stehen im Server-Log (Konto, Adresse,
  Grund; nie Passwörter). Jedes ist auch ein Audit-Ereignis (siehe
  [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse)): Camus behält es so lange wie das Server-Log, ein Recorder
  eines Programms, das auf Camus aufbaut, behält es dauerhaft.

Grenzen: Der Nutzerspeicher ist eine Datei, für mehrere Redaktions-Replicas nicht geeignet, und eine einzelne Sitzung
lässt sich nicht beenden (siehe „Bekannte Lücken“).

## Sites

Welche Sites es gibt, steht im **Site-Store**: eine YAML-Datei je Site unter `/site-store` im virtuellen Dateisystem,
ein eigener Mount (in der Beispielkonfiguration `./content/site-store`). Der Dateiname ist der Name der Site; jeder
Schlüssel ist optional:

```yaml
# /site-store/blog.yaml
title: Das Blog                                   # so heißt die Site: in der Redaktionsoberfläche, auf ihren Seiten; Standard ihr Name
hosts: [blog.example.org, "*.blog.example.org"]  # genaue Namen oder jede Subdomain; ohne Port
timezone: Europe/Berlin                           # Zeiten ohne Offset in den Models gelten in ihr; Standard UTC
base_url: https://blog.example.org                # die öffentliche Adresse: absolute Adressen, ein Host (siehe „Suchmaschinen“)
default: true                                     # die Site für jeden Host, den keine Site hat (höchstens eine)
root: /sites/journal                              # der Ordner ihrer Inhalte, unter /sites; Standard /sites/<name>
disabled: true                                    # vom Netz: der Live-Server beantwortet ihre Hosts mit 404
quota: 5GB                                        # wie viel ihre Medien zusammen belegen dürfen; Standard media.quota (keins)
accessibility: required                           # ein Release, das eine Seite mit einem Fehler der Barrierefreiheit im Inhalt ändert, wird abgelehnt
languages: [en, de]                               # die Sprachen der Inhalte, die Standardsprache zuerst; Standard [en]
language_hosts:                                   # eine weitere Sprache mit eigenen Hosts (siehe „Inhalte in mehreren Sprachen“)
  de: {hosts: [blog.example.de], base_url: https://blog.example.de}
fallbacks: {de: [en]}                             # was einer Sprache fehlt, kommt aus diesen, der Reihe nach (siehe „Inhalte in mehreren Sprachen“)
expect_translations: [/program]                   # Ordner, deren Seiten es in jeder Sprache geben soll (/ für alle): Hinweise nennen die fehlenden
registration: approval                            # Besucher registrieren sich und warten auf Freigabe (open: gleich; siehe „Besucherkonten“ in SITES.de.md)
registration_notify: [office@example.org]         # wer von jedem neuen Besucherkonto hört
comments: {types: [article], moderation: first}   # die Kommentare der Besucher unter ihren Seiten (siehe „Kommentare“ in SITES.de.md)
sign_in: [google]                                 # Besucher melden sich auch über diese Dienste aus visitors.providers an
managers: {users: [ada], groups: [blog-team]}     # die Leute der Site (siehe „Wer in einer Site arbeitet“); Standard: jeder Redakteur
editors: {groups: [blog-writers], roles: [intern]}
parts: {/careers: {editors: {groups: [hr]}}}      # ein Ordner, eine Seite oder Datei mit eigenen Leuten (siehe „Teile mit eigenen Leuten“)
goals: [{name: Tickets, page: /tickets/thanks}]       # was Besucher tun sollen (siehe „Besucherstatistik“ in SITES.de.md), festgelegt unter Statistik
analytics_script: consent                         # das Skript der Statistik in ihren Seiten: consent, tool, always; Standard keins
analytics_consent: {en: {privacy: /privacy}}      # was seine Frage in jeder Sprache sagt (siehe „Besucherstatistik“ in SITES.de.md)
functions_prefix: /_site/                         # wo ihre Funktionen für Besucher liegen (siehe „Die Funktionen für Besucher“); Standard /-/
block_ai_crawlers: true                           # ihre robots.txt bittet die Crawler von KI-Modellen, nichts zu lesen (siehe „Suchmaschinen“ in SITES.de.md)
```

* **In der Oberfläche** verwalten Administratoren die Sites unter **Sites**: eine Site anlegen (Titel, Name, Hosts,
  Zeitzone, Sprachen, erwartete Übersetzungen, öffentliche Adresse, Theme, Speicher für Medien, Bildbeschreibung als
  Pflicht, wie Besucher ein Konto bekommen, die Kommentare der Besucher, Pfad der Funktionen, Standard-Site (die erste
  Site ist es), vom Netz, Crawler von KI-Modellen aussperren; ein leerer Ordner bekommt eine Startseite und das Theme in
  seinen Einstellungen, ein Ordner, in dem schon Inhalte liegen, wird so, wie er ist, zu den Inhalten der Site), sie
  ändern (wird eine zur Standard-Site, verliert die bisherige das), vom Netz nehmen und wieder ans Netz, umbenennen (der
  Ordner `/sites/<alt>` wird zu `/sites/<neu>`, mit den Entwürfen seiner Seiten; Verweise sind relativ zum Root einer
  Site, keiner muss sich ändern; ein in der Definition genannter Root bleibt, wo er ist) und löschen (zuerst, was
  entfällt, mit Dateien, Seiten, Medien und Entwürfen; dann die Definition und der Ordner mit allem darin, oder mit
  „Ordner behalten“ nur die Definition; ein Ordner, der den Root einer anderen Site oder ein Git-Repository enthält,
  wird nicht gelöscht; was wegfällt, wartet im Papierkorb, siehe
  [*Papierkorb*](EDITORIAL.de.md#die-redaktionsoberfläche)). Die Tabelle zeigt jede Site mit Hosts, Zeitzone,
  öffentlicher Adresse und Theme, ob sie so live ist (*noch nicht live*, *geändert*, *gelöscht, live bis zum nächsten
  Veröffentlichen*) und was an ihrer Datei nicht stimmt. Die Auswahl in der Kopfleiste folgt sofort und kennzeichnet
  eine Site vom Netz. API (Rolle `admin`): `GET|POST /_camus/api/site-store`, `PUT /_camus/api/site-store/{name}` (die
  ganze Definition; mit `version`, eine veraltete ist ein `409`), `POST /_camus/api/site-store/{name}/rename`
  (`{"name", "dry_run"}`) und `POST /_camus/api/site-store/{name}/delete` (`{"dry_run", "keep_content"}`).
* **Der Name einer Site:** Die Redaktionsoberfläche nennt eine Site bei ihrem `title` (die Auswahl in der Kopfleiste,
  die Suche, Workspaces, Verschieben und Kopieren), sonst bei `site_title` ihrer Theme-Einstellungen, sonst bei ihrem
  Namen. Ihre Besucher lesen zuerst `site_title`, dann den `title`, dann den Namen: oben auf jeder Seite und in ihrem
  `<title>`, in Feeds und in E-Mails. Ein Theme schreibt es mit `{{.Env.SiteTitle}}`.
* **Die Funktionen für Besucher:** Der Live-Server beantwortet die Besucher einer Site an Adressen unter `/-/` auf jedem
  Host der Site: ihre Konten (`/-/account/`), die Abonnements (`/-/subscribe`), das Skript der Statistik
  (`/-/analytics.js`), der Stand und das Skript der Kommentare (`/-/comments/`), die Feeds der Kanäle (`/-/channels/`),
  die Routen der Plugins (`/-/plugins/`), die Abfrage der Seiten (`/-/pages.json`, siehe
  [API.de.md](API.de.md#die-seiten-einer-site-abfragen)) und die Proben (`/-/healthz`, `/-/readyz`). Jede andere Adresse
  eines Hosts ist eine Seite oder eine Datei der Site, und unter `/_camus/` liegt nur der Redaktionsserver, sodass ein
  Proxy davor die beiden am Pfad unterscheiden kann. `functions_prefix` legt die Funktionen einer Site in einen eigenen
  Ordner (`/_site/`, `/visitors/`), für eine Site, deren Inhalte schon einen Ordner `/-/` haben, oder für Adressen, die
  einem besser gefallen; nicht nach `/_camus/`, `/lib/`, `/assets/` oder in den Ordner einer Sprache. In der Oberfläche
  ist es der Pfad der Funktionen im Dialog der Site. Der Redaktionsserver lehnt eine neue Seite oder Datei unter dem
  Präfix ab und ein Präfix, in dessen Ordner schon Inhalte liegen (`409`, `behind_functions`): Diese erst woandershin
  verschieben. Wer es ändert, ändert Adressen, die Besucher und Dienste kennen: die Weiterleitungs-URIs der
  Anmeldedienste (siehe [*Besucherkonten*](SITES.de.md#besucherkonten)), die Feeds, die ein Kalender abholt, die Routen,
  die ein Template aufruft (`{{ .Env.Site.FunctionPath "plugins/<name>/…" }}` gibt die Adresse einer). Eine Anfrage an
  eine Adresse, die keine Site nennt (die Proben von Kubernetes oder eines Load Balancers), hat die Funktionen unter
  `/-/`, welches Präfix die Standard-Site auch hat.
* **Wer in einer Site arbeitet:** `managers` und `editors` nennen Benutzer, Gruppen und Rollen, wie ein Workspace.
  Solange beide niemanden nennen, ist die Site offen: Jeder Redakteur arbeitet in ihr, wie bisher. Sobald eine der
  beiden jemanden nennt, sehen nur diese Leute und die Administratoren die Site auf dem Redaktionsserver; für alle
  anderen gibt es sie gar nicht (`404`): nicht in der Auswahl, nicht als Inhalt, Medium, Seite oder Vorschau, nicht in
  der Suche, den Änderungen, den Freigabeanträgen, den Releases, ihren Vorbereitungen und dem, was wann live ging (ein
  Release von allem bleibt: Es hat auch ihre Sites geändert), den Aufgaben und den Hinweisen, und keinen ihrer
  Workspaces; eine Prüfung vor dem Veröffentlichen nennt einen wartenden Antrag, der etwas davon enthält, nur mit seiner
  Zeit. Ihre Leute brauchen die Rolle `editor`. Ihre Redakteure arbeiten in ihr als Redakteure. Ihre Manager
  veröffentlichen sie außerdem, wie es ein Publisher täte: Sie veröffentlichen sie, entscheiden ihre Freigabeanträge,
  ändern ihre Einstellungen, wer ihre Seiten sehen darf und ihre Besucher, richten ihre Workspaces ein und führen sie,
  und sie nennen ihre Redakteure (`GET|PUT /_camus/api/sites/{site}/people`, in der Oberfläche unter Sites → Leute …);
  die Manager nennt nur ein Administrator. Die Rollen `editor` und `publisher` aller anderen zählen dort nichts: Ein
  Publisher, der einer ihrer Redakteure ist, veröffentlicht sie nicht. Was den ganzen Arbeitsstand betrifft, umfasst nur
  die Sites, die man sieht: „Alles veröffentlichen“ veröffentlicht die Sites, die man veröffentlicht, und lässt die
  anderen, wie sie live sind, und ein Freigabeantrag für alles nennt die geänderten Sites, die man sieht, damit die
  Manager einer Site ihn entscheiden dürfen, wenn er nichts anderes enthält. Ein früheres Release live schalten und
  eines in den Arbeitsstand holen betrifft jede Site, das darf darum nur, wer alle veröffentlicht; ein Holen, das eine
  Site-Definition, ein Theme oder eine Erweiterung ändern würde, bleibt einem Administrator, wie diese Dateien. Die
  Bibliothek (`/library`) teilen sich weiter alle Sites.
* **Teile mit eigenen Leuten:** `parts` gibt einem Teil einer Site eigene Leute, seine `managers` und seine
  `editors`, genannt wie die der Site: einem Ordner, einer Seite oder einer Datei (ein Pfad relativ zur Wurzel der Site,
  ohne Rücksicht auf Groß- und Kleinschreibung verglichen: `parts: {/careers: {managers: {groups: [hr-leads]}, editors:
  {groups: [hr]}}, /imprint.yaml: {editors: {users: [lea]}}, /media/logo.svg: {managers: {groups: [design]}}}`). Die
  Metadaten einer Datei gehören zu ihr (`/media/_meta/logo.svg.yaml` zu `/media/logo.svg`), ein Teil nennt darum die
  Datei, nicht ihre Metadaten. Sobald ein Teil welche hat, ändern nur sie ihn, und bei einem Ordner, was in ihm liegt,
  außer denen, die die Site führen (die Administratoren und die Manager einer Site mit eigenen Leuten), und den
  Managern der Ordner um ihn herum; liegen Teile ineinander, die Redakteure des innersten. Die Redakteure der Site oder
  eines Ordners um ihn herum und alle anderen, deren Rolle `editor` zählen würde, sehen ihn weiter, können dort aber
  nicht speichern, hochladen, verschieben oder löschen (`403`); die Oberfläche sagt es über dem Ordner und im Editor,
  zeigt eine Seite in der Seite selbst, ohne sie zu bearbeiten, und markiert jeden Teil in der Liste. Seine Manager
  veröffentlichen ihn außerdem; die Publisher der Site veröffentlichen alles außerhalb ihrer Teile mit eigenen Leuten
  und nichts darin. Eine Site oder alles zu veröffentlichen lässt aus, was man nicht veröffentlicht, damit es bleibt,
  wie es live ist; einen Freigabeantrag, der einen solchen Teil einschließt, entscheidet, wer alles darin
  veröffentlicht. Die Leute eines Teils brauchen die Rolle `editor`; die einer Site mit eigenen Leuten sehen die Site
  und arbeiten nur in ihren Teilen. Wer die Site führt, nennt beide, die Manager eines Teils nennen seine Redakteure und
  die der Teile in ihm (`GET|PUT /_camus/api/sites/{site}/part-people`, `{"path", "managers", "editors", "version"}`;
  in der Oberfläche unter Inhalte → Leute … im Ordner und im Menü einer Seite oder Datei). Ein Teil, der verschoben
  oder umbenannt wird, nimmt seine Leute mit, ein Ordner auch die der Teile in ihm; in einem Workspace wird er nicht
  verschoben (`409`: Seine Leute stehen in der Definition der Site, die kein Workspace enthält). Ein Teil, der gelöscht
  wird, behält seine Leute: Nur sie legen dort wieder etwas ab, und was aus dem Papierkorb zurückkommt, gehört ihnen wie
  zuvor; wer die Site führt, entfernt sie über die API (beide leer). Ein Ordner einer anderen Sprache ist ein eigener
  Teil: `/careers` umfasst `/de/careers` nicht.
* **Verborgene Teile:** `hidden: true` hält einen Teil mit eigenen Leuten auf dem Redaktionsserver vor allen anderen
  verborgen, und `readers` nennt, wer ihn sieht, ohne ihn zu ändern (sie brauchen die Rolle `editor`; nur gültig mit
  `hidden`): `parts: {/board: {managers: {users: [lena]}, editors: {groups: [board]}, readers: {groups: [auditors]},
  hidden: true}}`. Seine Manager, Redakteure und Leser sehen ihn, außerdem die, die die Site führen, und die Manager der
  Ordner um ihn herum; für alle anderen gibt es ihn nicht: Lesen antwortet `404`, die Listen, die Suche, die Änderungen,
  die Releases, die Historie, die Aufgaben, die Hinweise und die Einträge seiner Formulare lassen ihn aus, und die
  Vorschau lässt ihn in Listen, der Navigation und Teasern aus, ein Verweis auf eine seiner Seiten zeigt nichts davon,
  und die Vorschau sagt, dass sie Teile auslässt. Sein Name ist für sie auch nicht frei: Schreiben an einem Pfad darin
  antwortet `409`. Verweise von einer Seite, die sie sehen, auf eine darin sind erlaubt: Sie erfahren „eine Seite, die
  du nicht siehst“ statt ihres Titels (`POST /_camus/api/sites/{site}/unseen`, `{"refs": [...]}`, sagt, welche Verweise
  einer Liste in einen solchen Teil führen), und die Linkprüfung vor dem Veröffentlichen sieht alles. Was mit einem
  ganzen Ordner arbeitet, der einen solchen Teil enthält (ihn löschen oder verschieben, einen Ordner veröffentlichen,
  einen Vorschau-Link darauf erstellen), wird abgelehnt, wenn man nicht alles darin sieht (`403`), und ein Vorschau-Link
  zeigt keinen Teil, den die Person, die ihn erstellt hat, nicht oder nicht mehr sieht; was auf eine Seite verweist, die
  man verschiebt, löscht oder prüft, wird in Seiten, die man nicht sieht, gezählt, nicht genannt, und mit Verweisen, die
  angepasst werden sollen, verschiebt eine Seite, auf die von dort verwiesen wird, wer diese Seiten sieht. Der Vergleich
  der Änderungen und eines Release zählt, was er auslässt (`unseen`), ebenso die Änderungen eines Workspace: Wer eine
  davon nicht sieht, kann sie weder zusammenführen noch auflösen, übernehmen oder verwerfen (`404`), und auch nicht alle
  Änderungen des Workspace oder die eines Ordners um sie herum (`403`). Ein Freigabeantrag erscheint ohne die Pfade, die
  man nicht sieht, und entscheiden darf ihn nur, wer alles darin sieht und veröffentlicht (`refusal: "unseen"`). Die
  Definition der Site nennt ihre verborgenen Teile, darum liest sie nur, wer die ganze Site sieht (`403`). Eine Aufgabe
  gibt es nur für jemanden, der sieht, worum es geht. Verborgen betrifft nur den Redaktionsserver: Die Live-Site zeigt,
  was davon veröffentlicht ist, wie jede andere Seite, und wer es dort sehen darf, sagen seine Zugriffseinstellungen
  (siehe [*Geschützte Seiten*](SITES.de.md#geschützte-seiten)).
* **Von außen:** Auch alles andere darf die Dateien schreiben, etwa ein Kubernetes-Operator: Der Mount kann ein Volume
  sein, das er beschreibt, oder eine ConfigMap mit einem Schlüssel je Site (die `..data`-Einträge einer eingehängten
  ConfigMap bleiben außen vor; schreibgeschützt eingehängt, lässt sie sich in der Oberfläche nicht ändern). Der
  Redaktionsserver liest den Site-Store innerhalb von `live.poll_interval` neu und sofort nach jeder Änderung über seine
  API; unveränderte Dateien liest er nicht noch einmal.
* **Versioniert mit den Inhalten:** Der Site-Store wird veröffentlicht wie alles andere. Der Redaktionsserver übernimmt
  eine Änderung sofort (Vorschau, direktes Bearbeiten, Oberfläche); die Live-Server nehmen die Sites **aus dem aktiven
  Release**, eine Änderung geht also mit dem nächsten Veröffentlichen live, und ein Rollback bringt auch die Sites von
  damals zurück. Der Audit-Server zeigt die Sites des Release, das er zeigt. Live und Audit brauchen darum weder einen
  Mount noch eine Konfiguration für die Sites; ein Live-Server ohne Release liefert keine Site aus. Unter **Änderungen**
  gehört die Definition einer Site zur Gruppe der Site: Wer eine Site veröffentlicht (`{"sites": ["blog"]}`), nimmt ihre
  Definition mit, auch deren Löschung.
* **Prüfungen:** Eine Datei, die sich nicht verwenden lässt (YAML, das sich nicht lesen lässt, ein unbekannter
  Schlüssel, ein Name aus anderem als `a-z`, `0-9`, `-` und `_`, die Endung `.yml`), ein ungültiger Host, eine ungültige
  Zeitzone, `base_url` oder Root, ein Host zweier Sites, eine zweite Standard-Site, ein Root, den schon eine andere Site
  hat, oder eine `base_url`, deren Host zu einer anderen Site führt: Die Site (oder der Host, ihr Standard oder ihre
  `base_url`) bleibt außen vor, das Problem steht in der Oberfläche und im Log, und die anderen Sites laufen weiter. Ein
  Host und der Standard gehen an die Site, deren Name zuerst kommt. Die Oberfläche lehnt eine Änderung ab, die ein
  Problem brächte (`422`), und Veröffentlichen lehnt einen Stand ab, dessen Site-Store eines hat (`422` mit
  `site_problems`). Eine Umbenennung geht darum zusammen mit dem alten Namen live (allein teilte der neue im Release
  seine Hosts mit dem alten), und eine neue Standard-Site zusammen mit der bisherigen.
* **Die eigene Adresse des Redaktionsservers:** Auf dem Redaktionsserver führt die Wurzel `/` eines Hosts, den keine
  Site nennt (`localhost`, `redaktion.example.org`), zur Redaktionsoberfläche (`/_camus/ui/`), auch wenn es eine
  Standard-Site gibt; die anderen Pfade eines solchen Hosts werden beantwortet wie bisher. Mit
  `editorial.own_host: true` zeigt die Wurzel stattdessen die zuletzt gewählte Site (siehe „„In Seite“ öffnet die echte
  Adresse der Site“) und die Oberfläche nur, solange keine gewählt ist. Live- und Audit-Server haben keine Oberfläche:
  Dort bekommt die Standard-Site auch die Wurzel.
* **Vom Netz:** Der Live-Server beantwortet die Hosts einer deaktivierten Site mit `404` und gibt sie nicht an die
  Standard-Site weiter; der Redaktionsserver zeigt sie weiter an und in der Vorschau, damit die Redaktion sie
  vorbereiten kann.

## Inhalte in mehreren Sprachen

Eine Site kann ihre Seiten in mehreren Sprachen haben. Ihre Definition nennt sie, die Standardsprache zuerst
(`languages: [en, de]`; ohne das hat die Site eine Sprache, `en`). Die Seiten der Standardsprache liegen wie bisher in
der Wurzel der Site, die jeder weiteren Sprache in einem Ordner mit ihrem Kürzel, mit eigenen Namen und Ordnern. Die
Adresse einer Seite ist ihr Pfad dort, eine deutsche Seite hat also eine deutsche Adresse:

```
/sites/club/program/music/concert.yaml               /program/music/concert
/sites/club/de/programm/musik/konzert.yaml           /de/programm/musik/konzert
```

```yaml
# /sites/club/de/programm/musik/konzert.yaml
type: event
title: Konzert
meta:
  translation_of: ref:/program/music/concert     # das Original
fields:
  location: Stadthalle
```

* **Die Verknüpfung:** Nur die Übersetzung nennt ihr Original, als Verweis in `meta.translation_of`. Wer übersetzt,
  schreibt nur Dateien der eigenen Sprache (Entwürfe und Freigaben bleiben je Sprache), und zwei Seiten können nichts
  Widersprüchliches übereinander sagen. Ein Ordner wird über seine Indexseite übersetzt oder, wo er keine hat, über
  `translation_of` in seinen Metadaten (`_meta/_folder.yaml`). Weil die Verknüpfung ein Verweis ist, schreibt das
  Verschieben des Originals sie um, die Linkprüfung meldet ein Original, das es nicht gibt, und das Original lässt sich
  nicht löschen, solange eine Übersetzung es nennt. Eine Seite in einem Sprachordner ohne `translation_of` gibt es nur
  in dieser Sprache; ein Original darf in jeder Sprache sein. Die Ordner der Sprachen sind ohne eigene Angabe Fassungen
  der Wurzel (`/de` übersetzt `/`).
* **Was eine Übersetzung mit ihrem Original teilt:** die Felder, die in jeder Sprache gleich sind, nach der Art des
  Felds. Text, Textfeld, Blöcke, Elemente und Schlagwörter hat die Übersetzung selbst; Datum, Uhrzeit, Zahl, Auswahl,
  Bild, Link, Ordner und Verweisliste kommen aus dem Original, damit ein Konzert auf Deutsch nicht zu einer anderen Zeit
  beginnt und eine Übersetzung nur ihre Texte braucht. Eine Liste von Einträgen hat die Übersetzung nur in ihren Texten
  selbst, Eintrag für Eintrag nach ihren IDs; welche Einträge es gibt und ihre anderen Werte kommen aus dem Original.
  `translate: true` (oder `false`) in der Definition eines Felds ändert das; `meta.noindex` gilt je Sprache. Das direkte
  Bearbeiten in der Seite lässt die geteilten Felder einer Übersetzung in Ruhe: Sie werden im Original bearbeitet, und
  die Prüfung beim Veröffentlichen verlangt sie nur dort (ein übersetztes Event braucht keinen eigenen Beginn).
* **Ein Verweis führt zur Fassung in der Sprache der Seite:** `ref:/program` ist auf einer deutschen Seite
  `/de/programm`, in einem Link, einem Teaser, einer Liste, `.Env.URL` und auch in den festen Pfaden des Themes:
  `.Env.Href "/"` ist die Startseite der Sprache, `.Env.Find "/_navigation"` ihre Navigation (eine `_navigation.yaml` in
  `/de`, die `ref:/_navigation` nennt; `_footer.yaml` und Ähnliches genauso). Ein Ziel ohne Fassung in der Sprache wird
  in der ersten Sprache verlinkt, auf die die Seite zurückfällt und in der es eine hat (siehe *Ersatzsprachen* unten),
  sonst so, wie es ist. Eine Liste (die Seiten eines Ordners, Artikel, Events, Feeds) zeigt nur Seiten in der Sprache
  der Seite, auf der sie steht, es sei denn, diese fällt auf andere zurück: Der Ordner, den sie nennt, wird in seiner
  Fassung genommen, und ein Ordner ohne eine ergibt keine Liste; die Listen der Standardsprache lassen die Sprachordner
  aus. Über einer deutschen Seite stehen nur deutsche (`.Env.Parent`, `.Env.Ancestors`, bis `/de`).
* **Ersatzsprachen:** Eine Sprache kann auf andere zurückfallen, wo ihr etwas fehlt, damit eine Site nicht ganz
  übersetzt sein muss, bevor eine Sprache online geht. Die Definition der Site nennt für eine Sprache die Sprachen, auf
  die sie zurückfällt, der Reihe nach (`fallbacks: {fr: [en, de]}`; in der Redaktionsoberfläche
  unter *Sites*, *Ersatzsprachen*); eine Sprache ohne Eintrag zeigt nur, was sie hat, wie bisher. Eine Seite in einer
  solchen Sprache zeigt ihren Titel und jedes Feld, das bei ihr keinen Wert hat (ein leerer Text, eine leere Liste), so,
  wie die erste Fassung entlang der Kette, die einen hat, es hat; was sie mit ihrem Original teilt, kommt ohnehin von
  dort, und ihre Metadaten bleiben ihre eigenen. Eine Liste in ihr zeigt neben den Seiten des Ordners in ihrer Sprache
  die Seiten, die keine Fassung in ihr haben, aus der ersten Sprache der Kette, die eine hat, unter ihrer eigenen
  Adresse und in ihrer eigenen Sprache: Der Teaser einer solchen Seite wird in ihrer Sprache gerendert, sein erstes
  Element mit `lang` ausgezeichnet (WCAG 3.1.2), und ein Template, das die Einträge einer Liste selbst schreibt,
  zeichnet jeden mit `{{$.Env.LangAttr .}}` aus (die mitgelieferten Themes tun das). Eine Seite mit einer Fassung in
  einer früheren Sprache der Kette wird nie aus einer späteren gezeigt, auch solange diese Fassung nicht im Netz ist.
  Die Abfrage der Seiten (`/-/pages.json?lang=fr`, siehe [API.de.md](API.de.md)) antwortet ebenso, das `lang` jedes
  Eintrags nennt seine Sprache. Unter *In der Seite bearbeiten* hat ein Text aus einer anderen Sprache einen gepunkteten
  Rahmen und sagt das; was dort getippt wird, ist die Übersetzung. Eine Liste oder ein Objekt, das so kommt, wird im
  Formular geändert. Ein Rückfall schafft keine Adresse: Sitemap, `hreflang` und Sprachumschalter nennen die Fassungen,
  die es gibt.
* **In einem Theme:** `<html lang="{{.Env.Lang}}">` und `{{.Env.Languages .Model}}` für einen Sprachumschalter: für jede
  Sprache ihr Kürzel, die Adresse der Fassung der Seite in ihr (sonst der Startseite der Sprache), ob es die Seite
  selbst ist und ob es die aktuelle ist. Die mitgelieferten Themes haben beides. `.Env.Home` ist die Startseite der
  Sprache (`/` oder `/de`), um den aktuellen Eintrag einer Navigation zu markieren.
* **Texte für Besucher:** Ein Template schreibt, was es Besuchern zeigt, auf Englisch und über `{{$.Env.T "Read on"}}`
  (Platzhalter in geschweiften Klammern nehmen die folgenden Werte:
  `{{$.Env.T "Page {page} of {pages}" "page" $p.Page "pages" $p.Pages}}`; `{{$.Env.Tn $n "{n} event" "{n} events"}}`
  wählt nach der Anzahl). Die Übersetzungen sind die, die auch die Redaktionsoberfläche nutzt: `translations.<sprache>`
  in der `theme.yaml` des Themes, der `types.yaml` seiner Erweiterung und in `core.yaml`, die des Themes gewinnen; ein
  Text ohne Übersetzung bleibt, wie er geschrieben ist. Auch Datum und Uhrzeit folgen der Sprache (`.Env.Fmt`,
  `.Env.When`: „Sa., 24. Oktober 2026, 20:00–23:00 Uhr“, „Sat, 24 October 2026, 8–11 pm“; deutsch für `de`, englisch für
  jede andere Sprache), ebenso die eingebaute Nicht-gefunden-Seite. Die mitgelieferten Themes sind so geschrieben, und
  ihre deutschen Einträge werden auf Vollständigkeit getestet (`internal/theme/i18n_test.go`).
* **Suchmaschinen:** Der Kopf einer Seite nennt alle ihre Fassungen (`<link rel="alternate" hreflang="…">`, die in der
  Standardsprache auch als `x-default`), die Sitemap ebenso (`xhtml:link`, soweit eine Sitemap der Site sie aufführt);
  ein Feed nennt seine Sprache.
* **Eine Sprache mit eigenen Hosts:** Eine weitere Sprache kann eine eigene Adresse haben, `example.de` neben
  `example.com`, während ihre Seiten bleiben, wo sie sind: in ihrem Ordner. Die Definition der Site nennt ihre Hosts und
  ihre öffentliche Adresse (`language_hosts: {de: {hosts: [example.de, www.example.de], base_url: https://example.de}}`;
  in der Redaktionsoberfläche unter *Sites*, *Adressen der Sprachen*); die Site braucht dann eine eigene `base_url`. Auf
  diesen Hosts fragt eine Anfrage nach dem Ordner der Sprache: `example.de/programm` ist `/de/programm`, `example.de/`
  ihre Startseite. Die Dateien außerhalb der Ordner der Sprachen (etwa `/media`) gibt es dort auch, Theme-Dateien und
  die Bibliothek ebenso. Links zwischen Seiten auf denselben Hosts sind Pfade ohne den Ordner, zu einer Seite einer
  anderen Sprache ihre Adresse auf den Hosts, die sie zeigen (`https://example.com/program`); ebenso `hreflang`, die
  kanonische Adresse, die Sitemap, Feeds, Kalender und die Adressen, die Plugins bekommen. Der Live-Server schickt
  `example.com/de/programm` nach `example.de/programm` und die anderen Hosts der Sprache zum Host ihrer `base_url`, wie
  bei der Site. Jeder Host hat seine eigene `robots.txt`, Sitemap (seine Seiten, mit den Fassungen auf den anderen Hosts
  als `hreflang`) und Nicht-gefunden-Seite. All das gilt auf dem Live-Server: Der Redaktionsserver bleibt bei den
  Ordnern, in der Vorschau (`/_camus/preview/blog/de/programm`) wie in *In der Seite bearbeiten*, das `/de/programm` auf
  einem Host der Site öffnet, und kein Link dort führt auf die Live-Site; die Hosts einer Sprache sind dort Hosts der
  Site wie die anderen. Ebenso der Audit-Server, der solche Seiten neu rendert, statt das HTML zu senden, das ein
  Release für die Hosts aufbewahrt. Die Besucherkonten bleiben auf den Hosts, auf denen ein Besucher ist: die Kontoseite
  der Sprache unter ihrem Pfad dort (sonst die Formulare des Servers, `/-/account/`, dort), und die E-Mails, die er
  dort anfordert, sind in dieser Sprache und führen dorthin zurück. Eine Anmeldung geht durch die anderen Hosts der
  Site, bevor sie weitergeht (`/-/account/carry`): Jeder übernimmt die Sitzung mit einem Schlüssel, der zwei
  Minuten und einmal gilt, so ist der Besucher auf allen angemeldet; das Abmelden beendet ohnehin jede Sitzung. Ein
  Passkey gilt auf all diesen Hosts für den Host der `base_url` der Site (die RP-ID), der die anderen unter
  `/.well-known/webauthn` nennt (die „Related Origins“ von WebAuthn: die Origins der `base_url`s und jedes voll
  genannten Hosts, mit Schema und Port seiner `base_url`). So meldet ein Passkey, auf irgendeinem von ihnen erstellt,
  auf jedem an, in den Browsern, die Related Origins nutzen (Chrome, Edge und Safari). Ein Browser, der das nicht kann
  (Firefox) oder dem diese Adresse verweigert wird, erstellt und nutzt einen Passkey des Hosts, auf dem er ist, der nur
  dort gilt. Browser nehmen aus dieser Liste höchstens fünf verschiedene Namen (`example.com` und `example.de` zählen
  als einer).
* **Einstellungen und Medien in anderen Sprachen:** Was etwas beschreibt, statt eine Adresse zu haben, trägt seine
  Übersetzungen in sich, unter `translations`. In `_site.yaml` die Einstellungen vom Typ Text (ein Untertitel, der Text
  der Fußzeile) in jeder weiteren Sprache (`fields.translations.de.tagline`); das Formular der Site-Einstellungen hat
  einen Abschnitt je Sprache, mit der Einstellung, wie die Seiten dieser Sprache sie zeigen, als Platzhalter. Ein Text,
  den die Site auf dem Standard ihres Themes lässt, kommt in der Sprache der Seite, so wie das Theme ihn in seiner
  `theme.yaml` übersetzt (`translations`, wie seine anderen Texte): Mit dem Theme Paper heißt der Untertitel „Written on
  paper“ auf einer deutschen Seite „Geschrieben auf Papier“, in der ersten Sprache einer Site wie in einer weiteren, und
  so zeigt ihn auch das Formular. In den Metadaten einer Datei ihre Beschreibung, Bildunterschrift und ihr
  Urhebervermerk (siehe DAM.md); Rechte und Schlagwörter sind in jeder Sprache gleich. Eine Seite in dieser Sprache
  zeigt sie, und den Text, wie er ist, wo es keinen gibt.
* **Geschützte Seiten** (`access`, siehe [*Geschützte Seiten*](SITES.de.md#geschützte-seiten)) sind auch über ihr
  Original geschützt: Eine Einstellung auf `/internal` schützt `/de/intern`, wenn es `/internal` übersetzt, und alles
  unter einer übersetzten Seite oder einem übersetzten Ordner. Die Sitemap lässt sie genauso aus.
* **Die Nicht-gefunden-Seite** einer Adresse in einem Sprachordner ist die Übersetzung von `_404.yaml` in diese Sprache,
  wenn es eine gibt.
* **Prüfungen:** Das Veröffentlichen lehnt eine Verknüpfung ab, die sich nicht verwenden lässt (ein Original in der
  eigenen Sprache, eine Übersetzung statt des Originals, eine zweite Übersetzung einer Seite in dieselbe Sprache, ein
  Wert, der kein Verweis ist); die Oberfläche nennt sie unter *Übersetzungen*. Ein Original, das es nicht gibt, ist ein
  kaputter Verweis.
* **In der Redaktionsoberfläche:** Der Kopf des Editors nennt die Sprachen der Site, verlinkt die Fassungen der Seite
  und bei einer Übersetzung ihr Original; eine Sprache ohne Fassung ist ein Knopf **+ EN**. In der Inhaltsliste zeigt
  jede Seite und jeder Ordner dasselbe (ein Link je Fassung, **+ EN**, wo es keine gibt; bei einem Ordner legt es die
  Fassung des Ordners in dieser Sprache an oder verknüpft einen vorhandenen Ordner, ohne Seite). **+ EN** öffnet einen
  Dialog mit der Adresse der Übersetzung: der Ordner der Sprache, dann die Fassungen, die die Ordner des Originals dort
  schon haben (fest), und Namen für den Rest (zu Beginn die des Originals), beim Tippen geprüft; Ordner, die es noch
  nicht gibt, werden angelegt, und jeder neue oder vorhandene Ordner wird die Fassung des Ordners des Originals (in
  seiner `_meta/_folder.yaml`). Die Übersetzung beginnt mit den Texten der Seite, ohne das, was sie mit dem Original
  teilt, und öffnet sich im Editor. Ihr Formular zeigt die geteilten Felder mit den Werten des Originals und ohne
  Eingabe (mit einem Link zum Original) und unter jedem Text den Text des Originals, zugeklappt.
* **Ein Original löschen und verschieben:** Wer ein Original mit Übersetzungen löscht, wird gefragt, was aus ihnen wird:
  Sie gehen mit, oder eine von ihnen wird das Original, das die anderen dann übersetzen
  (`POST /_camus/api/translations/delete`, `{"path", "keep", "dry_run"}`; was sonst auf die Seite verweist, verhindert
  das Löschen wie bei jeder Seite). Nachdem ein Original verschoben wurde, kann der Editor jede Übersetzung in die
  Fassung des neuen Ordners in ihrer Sprache mitnehmen, wo dieser Ordner eine hat; die Verknüpfung einer Übersetzung
  übersteht das Verschieben so oder so.
* **Wenn sich das Original ändert:** Eine Übersetzung hält in `meta.translation_base` einen Fingerabdruck der Texte des
  Originals (Titel, Texte, Elemente; nicht, was in jeder Sprache gleich ist), wie sie beim Anlegen waren. Ändern sie
  sich, sagt das Formular der Übersetzung es, und unter jedem geänderten Text zeigt es die Änderung (aus dem neuesten
  Release, das das Original noch in diesem Stand enthält; ein Original, das so nie veröffentlicht wurde, kann sie nicht
  zeigen). **Als aktuell markieren** lässt die Übersetzung den Texten folgen, wie sie jetzt sind, mit dem nächsten
  Speichern. In der Inhaltsliste ist der Chip einer solchen Übersetzung markiert, auf beiden Seiten, und die Hinweise
  unter **Aufgaben** nennen alle (siehe *Aufgaben* unten). Welche Seiten es in jeder Sprache geben soll, sagt
  `expect_translations` in der Definition der Site: Ordner der Standardsprache (`/` für alle Seiten); den Seiten darin,
  denen eine Fassung fehlt, gilt je ein Hinweis. API: `GET /_camus/api/sites/{site}/translations` (die Fassungen jeder
  Seite und jedes Ordners, die welche haben, und `outdated`: Übersetzung → Original), `POST /_camus/api/translations`
  (`{"source", "lang", "target", "dry_run"}`, `source` eine Seite oder ein Ordner; ein Probelauf ohne `target` schlägt
  die Adresse vor) und `translation` in `GET /_camus/api/models/{path}`.
* **Der Index** der Verknüpfungen entsteht auf dem Live-Server einmal je Release, auf dem Redaktionsserver neu, sobald
  sich ein Model geändert hat (er vergleicht die Versionen der Dateien, ohne sie zu lesen). Eine Site mit einer Sprache
  hat keinen.
