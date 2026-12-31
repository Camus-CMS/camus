# Die Sites und ihre Besucher

[English](SITES.md) · **Deutsch**

Was die Live-Sites ihren Besuchern geben, und wie man es einrichtet: geschützte Seiten, Konten für Besucher,
E-Mail-Abos, Formulare, Kommentare, Events, die Suche, die Besucherstatistik, was Suchmaschinen und soziale Netzwerke
bekommen, Feeds und Podcasts. Wie die Sites selbst definiert werden, sagt [SETUP.de.md](SETUP.de.md).

## Geschützte Seiten
Wer eine Seite oder eine Datei **auf der Live-Site** sehen darf, steht in ihren Metadaten: Jede Site hat ihre eigenen
Einstellungen, und wer die Rolle `publisher` hat, setzt sie in der Redaktionsoberfläche. Unter **Inhalte** legt *Wer es
sehen darf* es für den gezeigten Ordner fest (im Root: für die ganze Site) und listet die geschützten Bereiche der Site;
das Formular einer Seite hat einen Abschnitt *Wer es sehen darf*, die Details einer Datei unter **Medien** ebenso. In
den Dateien ist es das Feld `access`:

```yaml
# /sites/demo/intern/_meta/_folder.yaml: der Ordner /intern und alles darin, für alle Angemeldeten
access: [authenticated]

# /sites/demo/intern/aushang.yaml: eine Seite darin für alle
type: page
title: Aushang
meta: {access: [public]}

# /sites/demo/intern/vorstand/_meta/_folder.yaml: nur wer die Rolle vorstand oder kasse hat
access: [vorstand, kasse]
```

* **Was es sagt:** `public` (alle, auch ohne Anmeldung), `authenticated` (alle Angemeldeten) oder Rollen (wer eine davon
  hat; `admin` hat jede Rolle). `public` und `authenticated` stehen allein. Eine Seite trägt es in `meta.access`, eine
  Datei in ihren Metadaten (`_meta/<name>.yaml`), ein Ordner in `_meta/_folder.yaml`, die ganze Site in `meta.access`
  von `_site.yaml`.
* **Die nächste Einstellung entscheidet:** die der Seite oder Datei selbst, sonst die des nächsten Ordners darüber, bis
  hinauf zur Site. So lässt sich ein Ordner schützen und eine Seite darin für alle freigeben (wie oben), oder ein Teil
  davon für weniger Leute schützen. Die Einstellung eines Ordners gilt für jede Adresse darunter, auch für solche, die
  es nicht gibt: Wer den Ordner nicht sehen darf, erfährt nichts über seinen Inhalt (kein `404`).
* **Jede Ansicht einer Seite:** Die Einstellung von `/intern/plan` gilt auch für `/intern/plan.json`, `.html`, `.ics`
  und `.rss`. Eine Übersetzung ist zusätzlich wie ihr Original geschützt (und kann für sich stärker geschützt sein);
  beim Übersetzen wird die Einstellung nicht übernommen.
* **Wer gefragt wird:** Ein nicht angemeldeter Besucher bekommt `401` (ein Browser den Weg zur Anmeldung, wo es eine
  gibt), ein angemeldeter ohne passende Rolle `403`. Auf dem Live-Server melden sich Besucher mit einem Konto der Site
  an (siehe *Besucherkonten*) oder über einen Gateway davor (Header-Modus, `authz.user_header`); die eingebaute
  Anmeldung dient dem Redaktions- und dem Audit-Server.
* **Nur auf dem Live-Server.** Der Redaktions-Server zeigt seinen Redakteuren (Rolle `editor`) jede Seite, der
  Audit-Server seinen Prüfern (`auditor`).
* **Nur wer die Rolle `publisher` hat, ändert es** (und ein Administrator): Der Redaktions-Server weist eine Änderung
  von `access` von allen anderen ab (`403`, auch über YAML oder die API). Eine Seite oder Datei dorthin zu verschieben
  oder zu kopieren, wo mehr Leute sie sehen dürfen, wird einem Redakteur verweigert; wer die Rolle `publisher` hat,
  bekommt einen Hinweis. *Änderungen*, die Prüfung vor dem Veröffentlichen und die Änderungen eines Freigabe-Antrags
  nennen jede Adresse, deren Zugriff sich ändert, was für mehr Leute sichtbar wird zuerst.
* **Eine Einstellung, die sich nicht lesen lässt** (keine Liste, `*`, ein Rollenname mit Komma), wird beim Speichern
  abgewiesen. Kommt eine auf anderem Weg herein (eine außerhalb bearbeitete Datei), sehen nur Administratoren, worum es
  darin geht, bis sie berichtigt ist; der Dialog *Wer es sehen darf* nennt sie.
* Die **Sitemap** lässt jede Seite aus, die anonyme Besucher nicht sehen dürfen. Die **Bibliothek** hat keine
  geschützten Bereiche: Was darin ist, ist für jede Site da.
* **Listen zeigen, was der Besucher sehen darf,** wie die Suche: Eine Artikelübersicht und das Element *Artikelliste*,
  eine Terminübersicht, ihre Feeds (`.rss`), Kalender (`.ics`) und `.json`, die Abfrage der Seiten (`/-/pages.json`,
  siehe [API.de.md](API.de.md#die-seiten-einer-site-abfragen)) sowie in Templates `Children`, `Articles`,
  `ArticlesBelow`, `ArticlePage`, `ChildrenOfType` und `Events` lassen die Seiten aus, die der Besucher nicht öffnen
  darf, bevor ein Limit zählt. Angemeldete finden dort auch die geschützten Seiten, die sie sehen dürfen; eine solche
  öffentliche Seite geht dann mit `Cache-Control: private, no-store` hinaus, und der Cache des Servers hält, was
  Angemeldete bekommen, getrennt, einmal je Satz von Rollen. Hinter einem CDN, das öffentliche Seiten ohne Rücksicht auf
  das Sitzungscookie hält, bekommen Angemeldete die Listen der nicht Angemeldeten: Anfragen mit Sitzungscookie am CDN
  vorbeileiten.
* **Die Navigation bleibt, wie sie ist:** Sie, ein Verweis auf eine Seite und die Seiten darüber (`Parent`, `Ancestors`)
  nennen eine geschützte Seite jedem, damit eine Site auf ihren geschützten Bereich verlinken kann; wer sie nicht öffnen
  darf, kommt zur Anmeldung.

## Besucherkonten
Die Besucher einer Live-Site können eigene Konten haben, getrennt von denen der Redaktionsoberfläche: Wer die Rolle
`publisher` hat, lädt sie je Site ein, oder sie registrieren sich auf der Site, wo sie es erlaubt; sie melden sich auf
der Site selbst an und sehen die geschützten Seiten, die ihre Rollen öffnen (siehe *Geschützte Seiten*). Dazu kommt
nichts hinzu: Die Konten sind Dateien in einem Verzeichnis, das Redaktions- und Live-Server teilen, die E-Mails gehen
über einen beliebigen SMTP-Server.

```yaml
visitors:
  dir: /visitors              # dasselbe für Redaktions- und Live-Server (Kubernetes: ein Volume, das beide schreiben)
  # session_ttl: 168h         # wie lange eine Anmeldung hält (7 Tage)
  # cookie_secure: auto       # auto | always | never
mail:
  from: "Beispiel <noreply@example.org>"
  smtp: {host: smtp.example.org, port: 587, tls: starttls, username: camus, password_file: /run/secrets/smtp-password}   # oder password_env
```

* **Einladung:** Unter **Besucher** (Rolle `publisher`; die Site, die in der Kopfleiste gewählt ist) trägt man eine
  E-Mail-Adresse ein, auf Wunsch einen Namen, und Rollen: Angeboten werden die, die die Zugriffseinstellungen der Site
  nennen; andere lassen sich eintippen, für Seiten, die sie später verlangen sollen. Eingeladene bekommen eine E-Mail
  mit einem Link auf die Kontoseite der Site (siehe unten) unter ihrer öffentlichen Adresse (`base_url`, die eine
  Einladung voraussetzt; nie der Host, über den eine Anfrage kam), wählen dort ein Passwort, erstellen einen Passkey
  (siehe *Passkeys*) oder machen ohne beides weiter (siehe *Links per E-Mail*) und sind angemeldet. Der Link gilt 7 Tage
  und einmal; *Erneut einladen* schickt einen neuen und beendet den alten. API:
  `GET|POST /_camus/api/sites/{site}/visitors`, `PATCH|DELETE /_camus/api/sites/{site}/visitors/{id}`
  (`{"name", "roles", "disabled"}`), `POST /_camus/api/sites/{site}/visitors/{id}/invitation`.
* **Registrieren** (je Site, in ihrer Definition, unter **Sites**): `registration: open` lässt Besucher sich auf der
  Kontoseite (`?register`) registrieren und gleich anmelden, `registration: approval` lässt sie sich registrieren und
  auf Freigabe warten; ohne die Angabe gibt es nur Einladungen. `registration_notify: [office@example.org]` nennt
  Adressen, die von jedem neuen Konto hören (oder von jedem, das wartet). Das Formular fragt nach einer Adresse und auf
  Wunsch einem Namen; die E-Mail verlinkt auf die Kontoseite unter `base_url` (die das Registrieren voraussetzt), 24
  Stunden und einmal gültig. Das Konto entsteht erst dort, mit dem Passwort, mit einem Passkey oder ohne beides (siehe
  *Passkeys*, *Links per E-Mail*): Eine Adresse, die nie bestätigt, hinterlässt nichts. Eine Adresse, die schon ein
  Konto hat, bekommt eine E-Mail, die das sagt, mit einem Link zum Anmelden, und das Formular antwortet in beiden Fällen
  gleich. Ein registriertes Konto beginnt ohne Rollen: Es sieht, was für alle Angemeldeten offen ist. Unter **Besucher**
  steht ein wartendes Konto oben: *Freigeben* gibt ihm Rollen und sagt es dem Besucher per E-Mail, *Ablehnen* löscht es
  ohne Nachricht; wer sich vorher anmeldet, erfährt es nur mit dem richtigen Passwort. API:
  `POST /_camus/api/sites/{site}/visitors/{id}/approval` (`{"roles"}`); die Liste nennt `"registration"` und
  `"state": "pending"`.
* **Anmelden über einen Dienst** wie Google, Microsoft oder das Keycloak eines Vereins, neben dem Passwort: Die Dienste
  stehen in `visitors.providers`, geschrieben wie die der Redaktionskonten (`authz.providers`, siehe [*Anmeldung über
  Google, Keycloak und andere*](SETUP.de.md#anmeldung-über-google-keycloak-und-andere)), und eine Site bietet die an,
  die ihre Definition nennt (`sign_in: [google]`, unter **Sites**: *Besucher melden sich auch an mit*). Die Kontoseite
  zeigt dann *Mit Google anmelden* über dem Passwort und *Mit Google registrieren*, wo die Site Registrierungen annimmt.
  Wen der Dienst anmeldet, kommt zu dem Konto, das sich als diese Person anmeldet; sonst zum Konto seiner Adresse, wo
  der Dienst sie bestätigt (`email_verified`), das sich von nun an als diese Person anmeldet (eine noch nicht
  angenommene Einladung ist damit angenommen); sonst zu einem neuen Konto ohne Rollen, sofort angemeldet (`registration:
  open`) oder wartend auf jemanden mit der Rolle `publisher` (`approval`); eine Site nur mit Einladungen legt keins an.
  Die Adresse stellt nur die Verbindung her: Danach zählt die ID, die der Dienst der Person gibt, sodass eine geänderte
  oder neu vergebene Adresse kein Konto übernimmt. Rollen und Gruppen kommen nie vom Dienst; `groups` und `accounts`
  werden hier abgelehnt. Das Konto zeigt die Dienste, über die es sich anmeldet, und beendet einen nach dem Passwort;
  ein Konto ohne Passwort (von einem Dienst angelegt) ändert seine Adresse, beendet einen Dienst oder wird gelöscht nur
  innerhalb von 10 Minuten nach einer Anmeldung über den Dienst, beendet nie seinen letzten Weg hinein und bekommt ein
  Passwort über den Link von *Passwort vergessen?*. Die Endpunkte liegen auf jedem Host der Site,
  `/-/account/auth/<name>/start` und `…/callback`: Der Dienst muss den Callback jedes Hosts als Weiterleitungs-URI
  kennen (`https://www.example.org/-/account/auth/google/callback`; unter dem Pfad der Funktionen der Site, siehe [*Die
  Funktionen für Besucher*](SETUP.de.md#sites)). Unter **Besucher** nennt die Liste die Dienste jedes Kontos; der Export
  des Kontos enthält sie auch.
* **Ein Dienst, der die Adresse nicht bestätigt** (Microsoft Entra ID sendet kein `email_verified`), meldet trotzdem an,
  auf zwei Wegen. Wo die Person noch kein Konto des Dienstes hat, schickt die Anmeldung einen Link an die Adresse, die
  der Dienst genannt hat (`?through=`, 30 Minuten und einmal gültig), und die Kontoseite sagt, dass er unterwegs ist;
  sein Knopf geht dann weiter, als hätte der Dienst die Adresse bestätigt (nimmt die Einladung an, verbindet das Konto
  der Adresse oder registriert). Der Link gilt nur in dem Browser, der sich angemeldet hat; der behält einen
  Zufallswert, dessen Hash der Link trägt (Cookie `camus_visitor_through`): Wer einem Dienst die Adresse eines anderen
  nennt, bekommt einen Link, den er nie sieht, und die Inhaberin der Adresse, die ihn woanders öffnet, schließt nichts
  ab. Die Antwort ist dieselbe, ob ein Konto wartet oder nicht, und die Links sind gedrosselt wie *Passwort vergessen?*.
  Und ein Konto verbindet einen Dienst selbst: Die Kontoseite bietet *Microsoft verbinden* für jeden Dienst der Site an,
  über den es sich noch nicht anmeldet, nach dem Passwort (ein Konto ohne Passwort: binnen 10 Minuten nach einer
  frischen Anmeldung), und führt dann zum Dienst weiter (*Weiter zu Microsoft*: ein Link, denn die Formulare einer
  Kontoseite gehen nur an die Site); die nächste Anmeldung über den Dienst in diesem Browser, binnen 10 Minuten,
  verbindet die Person mit dem Konto, welche Adresse der Dienst auch nennt, oder keine. Eine Person, die der Dienst
  schon bei einem anderen Konto anmeldet, wird abgewiesen. Beides braucht keine Einstellung.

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
* **Passkeys:** Ein Besucher meldet sich mit einem Passkey allein an, ohne Adresse und Passwort: Telefon, Computer,
  Passwortmanager oder ein Sicherheitsschlüssel hält einen Schlüssel für den Host der Site und fragt nach Fingerabdruck,
  Gesicht oder PIN, bevor er damit signiert (WebAuthn, dieselben Prüfungen wie bei den Passkeys der Redaktionskonten,
  siehe [*Zweiter Faktor und Passkeys*](SETUP.de.md#zweiter-faktor-und-passkeys); keine Attestierung). Das Konto fügt
  seine Passkeys auf der Kontoseite unter *Passkeys* hinzu, mit einem Namen, nach dem Passwort (ein Konto ohne Passwort:
  binnen 10 Minuten nach einer Anmeldung mit einem Link, über einen Dienst oder mit einem Passkey), höchstens 10, und
  entfernt sie dort auch, nie seinen letzten Weg hinein. Die Seiten der Links einer Einladung und einer Registrierung
  bieten neben dem Passwort *Passkey erstellen* an: Das Konto beginnt mit diesem Passkey allein (Name *Passkey*) und ist
  angemeldet, das einer Registrierung unter einer ID, die die Seite vorab wählt, weil der Passkey sein Konto mit ihr
  nennt; wo die Site Registrierungen erst freigibt, meldet der Passkey an, sobald das Konto freigegeben ist. Das
  Formular zum Anmelden hat unter dem Passwort den Knopf *Mit einem Passkey anmelden*, und das Adressfeld bietet die
  Passkeys des Browsers in seinem Autofill an (`autocomplete="username webauthn"`); ein Konto ohne Passwort, dessen
  Anmeldung älter als 10 Minuten ist, meldet sich mit *Noch einmal mit einem Passkey anmelden* neu an. Ein Passkey nennt
  sein Konto mit dessen ID, die nichts über die Person sagt, und gilt für den Host, auf dem er entstand: Eine Site mit
  mehreren Hosts braucht einen je Host (außer auf den Hosts ihrer Sprachen, siehe [*Eine Sprache mit eigenen
  Hosts*](SETUP.de.md#inhalte-in-mehreren-sprachen)). Er braucht keine Einstellung und steht auf jeder Site mit Konten
  bereit, sichtbar nur, wo der Browser Passkeys kann (und nur auf einer sicheren Adresse: HTTPS, oder `localhost` zum
  Ausprobieren). Die Seite trägt die Challenge der Zeremonie, versiegelt mit dem `secret.key` von `visitors.dir`, 30
  Minuten lang, und jede zählt einmal auf allen Live-Servern (die Stempel unter `throttle/`); falsche Antworten werden
  je Adresse des Netzes gebremst. Eine Anmeldung mit einem Passkey gilt als frisch, wie eine über einen Dienst. Das
  Skript liegt in der Kontoseite (auf der Seite des Servers ist es `/-/account/passkey.js`); die Vorschau zeigt
  keine Passkeys. Die Passkeys liegen in der Datei des Kontos (ID, öffentlicher Schlüssel, Host, Zähler, synchronisiert
  oder nicht); der Export nennt sie mit Name, Host und Daten, unter **Besucher** sagt die Liste, wie viele ein Konto
  hat. Gerät verloren? Ein Link per E-Mail meldet weiter an.
* **Links per E-Mail:** Unter dem Formular zum Anmelden fragt *Stattdessen mit einem Link per E-Mail anmelden* (`?link`)
  nach der Adresse des Kontos und schickt einen Link auf die Kontoseite, der das Konto anmeldet, 15 Minuten und einmal
  gültig auf allen Live-Servern (die Stempel unter `throttle/`), und weiter zur Seite führt, von der der Besucher kam
  (`next`). Der Link zeigt einen Knopf, der anmeldet, nicht die Anmeldung selbst: Programme, die die Links von E-Mails
  prüfen, öffnen sie vor dem Besucher. Die Antwort ist für jede Adresse dieselbe, und das Formular ist gebremst wie
  *Passwort vergessen?*. Ein Link gilt, solange das Konto seine Epoche behält: Ein neues Passwort, eine Sperre oder das
  Abmelden auf allen Geräten beendet ihn. Eine Einladung und eine Registrierung bieten unter dem Passwort *Ohne Passwort
  weiter* an: Ein solches Konto meldet sich mit Links an (und mit den Passkeys und Diensten, die es hinzufügt), wie
  jedes Konto, sobald es sich einmal mit einem Link angemeldet hat. Eine Anmeldung mit einem Link gilt als frisch, wie
  eine über einen Dienst: Ein Konto ohne Passwort ändert binnen 10 Minuten danach seine Adresse, fügt einen Passkey
  hinzu oder wird gelöscht, und fordert auf der Kontoseite einen Link an, um sich neu anzumelden. Er braucht keine
  Einstellung und steht auf jeder Site mit Konten bereit. Unter **Besucher** sagt die Liste *meldet sich mit Links per
  E-Mail an*; der Export sagt `"links": true`.
* **Besuchern beim Zugang helfen:** Unter **Besucher** zeigt *Anmeldung*, wie sich ein Konto anmeldet (Passwort, Links
  per E-Mail, seine Passkeys mit Datum des Hinzufügens und der letzten Nutzung, die verbundenen Dienste), und lässt
  jemanden mit der Rolle `publisher` einen Passkey entfernen, dessen Gerät verloren ist, oder einen Dienst trennen, bei
  dem die Person die falsche Person verbunden hat (ein anderes Microsoft-Konto etwa). Damit endet jede Sitzung des
  Kontos und jeder an es geschickte Link (seine Epoche steigt): Wer sich so angemeldet hatte, ist binnen Sekunden
  draußen. Anders als auf der Kontoseite darf auch der letzte Weg gehen: Das Konto gilt dann wieder als eingeladen, und
  *Erneut einladen* lässt die Person wählen, wie sie sich anmeldet; ein Link per E-Mail aus dem Formular zum Anmelden
  geht trotzdem. Das Server-Log nennt, welcher Weg ging und wer ihn entfernte. API:
  `DELETE /_camus/api/sites/{site}/visitors/{id}/passkeys/{passkey}`,
  `DELETE /_camus/api/sites/{site}/visitors/{id}/services/{name}` (404, wo sich das Konto nicht so anmeldet); die Liste
  nennt jeden Passkey (`passkeys`: `id`, `name`, `synced`, `created`, `last_used`).
* **Gegen Bots,** ohne fremden Dienst (kein reCAPTCHA, nichts von anderswo geladen): ein Feld, das Menschen nicht sehen
  (ein Programm füllt es), mindestens 3 Sekunden zwischen dem Zeigen des Formulars und dem Absenden, und ein
  Arbeitsnachweis: Das Skript des Formulars (in der Seite; Registrieren braucht also JavaScript) sucht eine Zahl, für
  die der SHA-256 aus dem versiegelten Stempel des Formulars und der Zahl mit 16 Null-Bits beginnt, rund 65.000
  Versuche, deutlich unter einer Sekunde, während der Besucher tippt. Ein Stempel hält eine Stunde und gilt einmal (je
  Live-Server). Ein Formular, das durchfällt, bekommt dieselbe Antwort wie ein angenommenes, und es geht nichts hinaus.
  Je Adresse eines Netzes höchstens 5 Registrierungen in einer Viertelstunde, je E-Mail-Adresse höchstens 10 E-Mails.
* **Die Kontoseite** (Typ **Kontoseite**, `account`) ist der Ort, an dem Besucher sich anmelden und ihr Konto pflegen,
  im Look der Site und mit ihren Texten. Wer nicht angemeldet ist, sieht die Anmeldung, mit Links zu *Passwort
  vergessen?* (`?forgot`), zu einem Link per E-Mail (`?link`) und zum Registrieren (`?register`, wo die Site
  Registrierungen annimmt); wer angemeldet ist, sein Konto: den Namen; die Adresse, die gilt, sobald der Link an die
  neue geöffnet ist (eine Stunde gültig; die alte Adresse erfährt es); die E-Mail-Abos (siehe unten); die Passkeys; das
  Passwort (die anderen Geräte werden abgemeldet); die Daten, die die Site speichert, als JSON-Datei (`?export`, ohne
  den Hash des Passworts); das Konto löschen. Eine neue Adresse, ein neues Passwort und das Löschen verlangen das
  Passwort, gebremst wie die Anmeldung. Die Seite hält die Einleitungen: über der Anmeldung, über dem Konto (`{email}`),
  über dem Registrieren, nach dem Registrieren und über *Passwort vergessen?*; ein leeres Feld sagt, was die Sprache der
  Seite sagt. Jedes Formular schickt an die Seite selbst (mit einem Feld `do`), und die Links der E-Mails führen dorthin
  (`?welcome=…`, `?reset=…`, `?confirm=…`, `?verify=…`, `?enter=…`), auf die Seite in der Sprache der Site: Nichts zeigt
  auf `/_camus`. Die Seite entsteht für jede Anfrage: Sie wird weder gecacht noch von Browsern behalten und gibt keinen
  Referrer weiter. Ein Theme zeigt sie mit `{{.Env.Account}}` unter dem Titel; das eingebaute Theme, Aurora und Stage
  haben ein Template dafür. Eine Site kann eine Kontoseite je Sprache haben. Eine Site ohne Kontoseite hat die Formulare
  des Servers, `/-/account/` (mit denselben Abfragen, ohne JavaScript bis auf den Arbeitsnachweis und die Passkeys,
  und mit strenger CSP), das einen Browser zur Kontoseite weiterschickt, wo die Site eine hat.
* **Anmelden auf der Site:** Eine geschützte Seite schickt einen nicht angemeldeten Browser zur Kontoseite (der Sprache
  der Seite, `?next=…`) und nach der Anmeldung zurück. *Passwort vergessen?* schickt einer Adresse mit Konto einen Link
  für ein neues Passwort, eine Stunde gültig; die Antwort ist für jede Adresse dieselbe. Die E-Mails und die Seiten
  ihrer Links sind in der Sprache der Site, die auf den Hosts einer Sprache mit eigenen Hosts angeforderten in dieser
  Sprache (bisher Deutsch oder Englisch; jede andere bekommt Englisch).
* **Auf den anderen Servern:** Der Redaktionsserver zeigt die Kontoseite auf den Hosts der Sites wie der Live-Server;
  ihre Formulare gelten dort für seine Leute (hinter seiner Anmeldung). Seine Vorschau zeigt die Formulare ohne Feld für
  das Passwort und schickt das Eingetippte über `/_camus/open/{site}/…` an den Host weiter. Der Audit-Server zeigt keine
  Formulare.
* **Für Themes:** Ein Link auf die Kontoseite meldet an und öffnet das Konto, einer auf die Seite mit `?register`
  registriert (wo die Site Besucher lässt); abmelden ist ein Formular,
  `<form method="post" action="/konto"><input type="hidden" name="do" value="logout"><button>Abmelden</button></form>`,
  und die Ansicht `.json` der Seite (`GET /konto.json`; `/index.json` für eine Kontoseite unter `/`) sagt, wer
  angemeldet ist (`{"signed_in", "name", "roles", "account", "register"}`, `register` nur, wo die Site Registrierungen
  annimmt), für ein Skript, das es in einer Ecke der Seite zeigt. Ohne Kontoseite gilt dasselbe für `/-/account/`
  und `GET /-/account/info`.
* **Rollen** sind Namen am Konto, die, die `access` nennt. Ein Besucherkonto bekommt nie eine des Redaktions-Servers
  (`editor`, `publisher`, `auditor`, `admin`): Sie werden abgewiesen und übergangen, falls eine in einer Datei steht.
  **Ein Konto gehört zu einer Site:** Dieselbe Adresse kann auf einer anderen Site ein Konto haben, mit eigenem
  Passwort, und eine Sitzung der einen Site öffnet auf einer anderen nichts.
* **Änderungen erreichen die Live-Server binnen 5 Sekunden,** so lange behält jeder ein Konto, das er gelesen hat. Ein
  Konto zu sperren, ein neues Passwort und das Abmelden erhöhen seine „Epoche“ und beenden jede Sitzung davon, auf jedem
  Gerät.
* **Sicherheit:** Passwörter wie bei der eingebauten Anmeldung (argon2id, dieselben Regeln, dieselben Hash-Plätze). Die
  Anmeldung ist wie dort gebremst: je Paar aus Adresse und Konto, je Adresse und je Konto für Browser, in denen es sich
  noch nicht angemeldet hat (Geräte-Cookie `camus_visitor_device`, nur für die Kontoseite); eine unbekannte Adresse und
  ein falsches Passwort bekommen dieselbe Antwort und dauern gleich lang. *Passwort vergessen?* und die Links zum
  Anmelden nehmen je höchstens 5 Anfragen je Adresse in 15 Minuten an und schicken einer Adresse höchstens 10 E-Mails.
  Die Formulare der Konten und der Abos lesen höchstens 16 KB einer Anfrage und nichts vom Body eines GET, bevor
  irgendetwas sie ansieht (eine Formularseite nimmt ihre Dateien, siehe *Formulare*); der Redaktionsserver ermittelt,
  was eine Site ihren Besuchern anbietet, wofür er jede Seite der Site liest, nur für seine Leute, sobald sie angemeldet
  sind. Die Sitzung ist ein verschlüsseltes Cookie `camus_visitor` (AES-256-GCM, `HttpOnly`, `SameSite=Lax`, `Secure`
  über HTTPS), versiegelt mit dem `secret.key` von `visitors.dir`, den sonst nichts verwendet; die Links der E-Mails
  sind damit ebenso versiegelt. Die Live-Server teilen die Zähler über `visitors.dir`, unter `throttle/` (ein Objekt je
  gezähltem Paar, gezählter Adresse und gezähltem Konto, benannt nach einem Hash davon), sodass die Grenzen für alle
  zusammen gelten, wie viele Replikas auch laufen (siehe [*So viele Live-Server, wie die Last
  verlangt*](OPERATIONS.de.md#so-viele-live-server-wie-die-last-verlangt)); solange der Speicher nicht erreichbar ist,
  zählt jeder Server in seinem eigenen Speicher. Die verbrauchten Stempel des Formulars zum Registrieren liegen
  ebenfalls dort: Ein Formular, das ein Live-Server angenommen hat, lehnen die anderen ab. Das Server-Log nennt, was
  Besucher tun (eine Anmeldung, eine Registrierung, ein Abo, ein Formular, das automatisiert aussieht), mit der Site und
  dem Konto, nie mit ihrer IP-Adresse: Nur die Zähler verwenden sie, als Hash, für höchstens eine halbe Stunde.
* **Dateien:** `<dir>/sites/<site>/accounts/<id>.json`, mit `emails/` als Verzeichnis der Adressen und `identities/` der
  Personen bei den Diensten, über die sie sich anmelden; jedes Schreiben ist atomar, und eine Adresse (eine Person bei
  einem Dienst) wird nur einmal belegt (`O_EXCL`, in einem Bucket ein bedingtes Schreiben), sodass zwei Server, die
  gleichzeitig dieselbe Adresse einladen, ein Konto anlegen. `visitors.dir` kann ein Bucket sein (siehe [*Objektspeicher
  (S3, Azure Blob Storage, Google Cloud
  Storage)*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage)). Der Speicher ist eine
  Schnittstelle: Eine Datenbank kann an seine Stelle treten.
* **Ohne `mail.smtp`** gehen die E-Mails ins Log, ihre Links eingeschlossen: richtig auf dem eigenen Rechner, nie im
  Betrieb. Anmeldungen, Sperren und Einladungen stehen im Server-Log (Site, Konto, Adresse; nie Passwörter).
* **Mit `mail.smtp`** braucht ein `username` sein Passwort aus `password_file` oder `password_env`; ohne startet der
  Server nicht (er meldete sich mit einem leeren Passwort an). Eine E-Mail, die der Mailserver nicht annimmt, steht im
  Server-Log als WARN mit ihrer Art, ihrer Adresse und der Antwort des Servers (etwa
  `sign-in: 535 Authentication Credentials Invalid`; nie das Passwort oder der Text); die Redaktionsoberfläche sagt nur,
  dass sie nicht gesendet werden konnte.

## E-Mail-Abos
Besucher können eine Event- oder Artikel-Übersicht mit ihrer E-Mail-Adresse abonnieren, ohne Konto, und bekommen eine
E-Mail, wenn darin neue Einträge erscheinen: die kommenden Konzerte eines Vereins, die neuen Beiträge eines Blogs. Dazu
braucht es `visitors.dir` (die Abos liegen dort, neben den Konten), `mail` und die öffentliche Adresse der Site
(`base_url`). Eine Artikel-Übersicht kann ein Newsletter sein, der ihre neuen Artikel ganz verschickt. Für Tausende
Abonnenten oder Newsletter, die abseits der Site von Hand geschrieben werden, bleibt ein Newsletter-Dienst die bessere
Wahl; dies ist für die paar Hundert Interessierten einer Site.

```yaml
visitors:
  dir: /visitors
  # announce_delay: 15m       # so lange werden neue Einträge gesammelt, dann gehen sie in einer E-Mail hinaus
mail:
  from: "Beispiel <noreply@example.org>"
  # per_minute: 60            # höchstens so viele Ankündigungen pro Minute
```

* **Anbieten:** Eine Übersicht bietet das Abo an, wenn ihr Feld **E-Mail-Abo anbieten** (`fields.subscribe: true`)
  eingeschaltet ist und jeder sie sehen darf; jede Sprachfassung einer Übersicht ist ein eigenes Abo. Die Übersicht des
  eingebauten Themes verlinkt dann dorthin, wo sie abonniert wird; ein Theme tut dasselbe mit
  `{{with .Env.SubscribeTo .Model}}<a href="{{.Link}}">…{{end}}` (`SubscribeTo` ist nil, wo die Übersicht keins
  anbietet; `.Action` und `.List` sind für ein Formular mit der Methode get, einem Feld `list` und, wer mag, einem Feld
  `email`). Das Inhaltselement **E-Mail-Abo** setzt das Feld für die Adresse auf eine beliebige Seite.
* **Die Abo-Seite** (Typ **Abo-Seite**, `subscribe`) ist der Ort, an dem abonniert wird, im Look der Site und mit ihren
  Texten: Sie nennt eine Übersicht (**Übersicht**, `fields.list: ref:/events`), oder die Besucher wählen dort unter den
  Übersichten ihrer Sprache. Eine Übersicht führt zu der Seite, die sie nennt, sonst zu einer in ihrer Sprache, auf der
  gewählt wird (`?list=` wählt sie vor), sonst zu einer in irgendeiner Sprache. Die Seite enthält jeden Text: die
  Einleitung, den Hinweis unter dem Formular, die Schaltfläche, den Text nach dem Absenden, Betreff und Text der E-Mail
  zum Bestätigen (`{title}`, `{site}`, `{name}`, `{link}`), Frage und Schaltfläche der Links zum Bestätigen und zum
  Abbestellen und die Texte danach (`{email}`, `{title}`); ein leeres Feld sagt, was die Sprache der Seite sagt. Das
  Formular schickt an die Seite selbst, und die Links der E-Mails führen dorthin (`?confirm=…`, `?unsubscribe=…`):
  Nichts verweist auf `/_camus`. Die Seite entsteht für jede Anfrage neu (das Formular trägt einen eigenen Stempel): Sie
  wird weder gecacht noch von Browsern aufbewahrt. Ein Theme zeigt das Formular mit `{{.Env.Subscription}}` unter dem
  Titel; das eingebaute Theme, Aurora und Stage haben eine Vorlage dafür. Eine Site ohne Abo-Seite hat das Formular des
  Servers, `/-/subscribe?list=…`.
* **Auf den anderen Servern:** Auch der Redaktionsserver nimmt Abos an, für seine Leute (hinter seiner Anmeldung), unter
  den Hosts der Sites, wo er die Seiten wie der Live-Server zeigt. Seine Vorschau (`/_camus/preview/{site}/…`) zeigt die
  Abo-Seite in der Vorschau; ihr Formular und der Link zum Formular des Servers, die den Host der Site brauchen, gehen
  über `/_camus/open/{site}/…` dorthin, ausgefüllt. Der Audit-Server nimmt keine an: Dort führen die Links zur
  Live-Site, unter ihrer öffentlichen Adresse.
* **Abonnieren:** Das Formular fragt nach der Adresse, wer mag nach einem Namen, und wie oft: **Sofort** (kurz nachdem
  etwas Neues erscheint) oder **Wöchentlich** (montagmorgens alles Neue in einer E-Mail; nicht bei einem Newsletter,
  siehe unten), mit dem Schutz gegen Bots der Registrierung (ein verstecktes Feld, eine Mindestzeit, ein
  Arbeitsnachweis). Die E-Mail verlinkt auf die Seite (oder auf `/-/subscribe/confirm`), 24 Stunden lang; das Abo
  entsteht erst, wenn dort der Knopf gedrückt wird, sodass ein Programm, das jeden Link einer E-Mail öffnet, niemanden
  anmeldet (Double-Opt-in). Der Zeitpunkt der Bestätigung wird gespeichert: die Einwilligung. Eine Adresse, die schon
  abonniert hat, bekommt nichts, mit derselben Antwort; wählt sie den anderen Rhythmus, bekommt sie wieder einen Link,
  der ihn ändert und die Einwilligung behält.
* **Mit Konto:** Wer angemeldet ist, abonniert mit der Adresse des Kontos, die bestätigt ist, mit einem Klick und ohne
  E-Mail: Das Formular des Servers fragt nur, wie oft (eine Abo-Seite trägt die Adresse ein), und die Kontoseite listet
  unter *E-Mail-Abos* jede Übersicht der Site, die es anbietet, mit *Aus*, *Sofort* und *Wöchentlich* zur Wahl. Die Abos
  stehen im Download der Kontodaten, ziehen mit zu einer neuen Adresse und verschwinden, wenn das Konto gelöscht wird.
* **Ankündigen:** Der Redaktionsserver, der arbeitet, folgt dem aktiven Release wie ein Live-Server und liest jede
  Übersicht mit Abonnenten über ihren Feed, so wie jeder ihn bekommt (eine Pipeline, die niemanden anmeldet): jede
  Minute und sofort, wenn ein Release live geht, wie auch immer (veröffentlicht, zu seiner Zeit, zurückgerollt). Was neu
  ist, wartet; sobald der erste neue Eintrag `announce_delay` gewartet hat, gehen die neuen Einträge in einer E-Mail an
  jeden Abonnenten, der „Sofort“ gewählt hat: Titel, Zeit und Ort eines Events, ein kurzer Text und der Link von jedem.
  Für die, die „Wöchentlich“ gewählt haben, sammeln sie sich bis Montagmorgen (8 Uhr in der Zeitzone der Site); ein
  Event, das bis dahin vorbei ist, fehlt. Ein Eintrag wird in jedem Rhythmus einmal angekündigt (nach der GUID des
  Feeds); beginnt eine Übersicht, das Abo auf der Live-Site anzubieten (bevor jemand abonniert hat), oder bietet sie es
  nach einer Pause wieder an, gilt als angekündigt, was sie dann zeigt, und was danach live geht, ist neu, auch für die,
  die in der Zwischenzeit abonnieren; ein Eintrag, der wieder verschwindet, bevor seine E-Mail hinausging, wird nicht
  angekündigt.
* **Newsletter:** Eine Artikel-Übersicht, deren Feld **Neue Artikel ganz verschicken (Newsletter)**
  (`fields.newsletter: true`) an ist, verschickt jeden neuen Artikel ganz, in einer eigenen E-Mail, statt einer, die die
  neuen nennt: an alle Abonnenten (ihre Formulare bieten keinen Rhythmus an), sobald der Artikel `announce_delay` lang
  live war, den ältesten zuerst. Ein Artikel, der vorher wieder offline geht, geht an niemanden, und einer, der sich
  ändert, nachdem seine E-Mail ging, wird nicht noch einmal verschickt. Ein Artikel, dessen E-Mail sich nicht erzeugen
  lässt (eine Seite, die sich nicht darstellen lässt), hält keinen anderen auf: Er wartet, mit dem Grund, und wird bei
  jedem Blick wieder versucht. Die E-Mail ist die Seite in ihrer Ansicht `mail`, wie alle sie auf der Live-Site sehen,
  wenn sie in den Postausgang geht: `templates/<type>.mail.gohtml` des Themes, sonst sein `default.mail.gohtml`, sonst
  das des eingebauten Themes (Titel, Kurzbeschreibung, Titelbild 1200 Pixel breit, Text und Elemente; ohne Layout, an
  dessen Stelle der Rahmen der E-Mails tritt). Camus macht sie für eine E-Mail tauglich: jede Adresse eine vollständige,
  ein Bild mit einer Quelle (ein `<picture>` sein `<img>`), keine Skripte, Styles, Kommentare oder `data-`-Attribute,
  und was Mailprogramme nicht zeigen (ein Video, ein Ton, ein Frame, ein Formular) ein Link auf die Seite, *Auf der
  Website ansehen*. Darüber steht ein Link auf die Seite (*Im Browser ansehen*), darunter der Link, der das Abo beendet,
  und warum der Empfänger die E-Mail bekommt; der Betreff ist der Titel des Artikels und die Site; der reine Text hat
  dasselbe, mit den Adressen der Links in Klammern. Das Feld **Fußzeile der E-Mails** (`fields.mail_footer`, auch der
  Ankündigungen) steht unter alldem: wer sie schickt, wie es das Recht vieler Länder verlangt (Name, Postanschrift, ein
  Link zum Impressum). Der Probelauf einer Veröffentlichung oder Einreichung nennt die E-Mails, die sie verschicken
  würde (`mailings`: `site`, `page`, `title`, `list`, `list_title`, `subscribers`), und der Dialog verlangt ein Ja,
  bevor er veröffentlicht oder plant; beim Einreichen zeigt er sie ohne zu fragen, denn es verschickt nichts. Wer einen
  Antrag freigibt (die Freigabe, mit der er live geht), wird stattdessen gefragt, nach den E-Mails, wie das Release des
  Antrags die Seiten hat, was immer seither aus dem Arbeitsstand wurde: `GET /_camus/api/approvals/{id}/mailings`
  (`mailings`, leer, sobald er nicht mehr wartet). Die API selbst fragt nicht. Der Editor eines Artikels in einem
  Newsletter sagt, was aus ihm wurde: Er geht hinaus, sobald er live ist, er wartet auf den Versand (oder warum sich
  seine E-Mail nicht erzeugen lässt), er ging hinaus (wann, an wie viele, wie viele der Mailserver abgelehnt hat), oder
  er geht an niemanden, weil die Übersicht ihn schon kannte; **Als E-Mail ansehen** zeigt ihn aus der gespeicherten
  Seite, und **Testmail an mich** schickt das wie oben. API:
  `GET /_camus/api/sites/{site}/subscriptions/issue?page=<Ressourcenpfad>` (`newsletters`: `list`, `title`,
  `subscribers`, `state` new|waiting|sent|known, `sent`, `failed`), `GET …/issue/sample?page=…[&list=…][&as=html]` und
  `POST …/issue/sample` mit `{"page": …, "list": …}` (`409` für eine Seite, die kein Artikel eines Newsletters ist);
  `/_camus/api/me` hat `newsletters` (`delay_minutes`, null ohne Abos). Die E-Mails haben die `camus.mail.kind`
  `newsletter`; nichts zählt, wer sie öffnet.
* **Versand:** Die E-Mails gehen über einen Postausgang auf der Platte (`<dir>/outbox/`), höchstens `mail.per_minute`,
  sodass ein Neustart mittendrin dort weitermacht, wo er aufhörte (eine Adresse bekommt dann vielleicht eine E-Mail
  doppelt, nie keine). Fällt der Mailserver aus, wartet der Postausgang und versucht es erneut, nach einer Minute und
  dann in größeren Abständen; eine Adresse, die der Mailserver endgültig ablehnt, wird übersprungen, ebenso eine, die
  keine Adresse ist; eine Ankündigung, die nach 7 Tagen nicht verschickt ist, fällt weg. Die Metriken
  `camus.announcements.queued` und `camus.announcements.age` zeigen den Postausgang, `camus.mail.messages` jede E-Mail,
  `camus.newsletter.failed` die Newsletter-Artikel, deren E-Mail sich nicht erstellen lässt (siehe
  [*Beobachtbarkeit*](OPERATIONS.de.md#beobachtbarkeit-logs-metriken-traces)).
* **Abbestellen:** Jede E-Mail hat einen Link auf die Abo-Seite der Übersicht (oder auf
  `/-/subscribe/unsubscribe`), wo ein Knopf das Abo beendet, und die Header `List-Unsubscribe` und
  `List-Unsubscribe-Post` (RFC 8058): Mailprogramme zeigen einen eigenen Knopf, der es mit einem Klick beendet.
* **HTML:** Jede E-Mail an die Besucher (der Abos und der Konten) geht als reiner Text und als HTML
  (`multipart/alternative`), derselbe Text im Look der Site. Ein Link auf einer eigenen Zeile wird ein Knopf, der sagt,
  was er tut (*Abo bestätigen*), jede andere Adresse ein Link; eine Ankündigung zeigt ihre Einträge mit verlinktem
  Titel, Zeit und Ort und dem kurzen Text; unter der Zeile `-- ` steht der Fuß, in dem der Link zum Abbestellen das auch
  sagt. Der Rahmen ist `templates/mail.gohtml` des Themes, sonst ein eingebauter, schlicht, in der Theme-Einstellung
  `accent_color`, wo es sie gibt. Ein Rahmen bekommt `.Lang`, `.Kind` (wie `camus.mail.kind`), `.Subject`, `.Preview`
  (die Zeile, die Mailprogramme neben dem Betreff zeigen), `.Site` (`.Title`, `.Link`, `.Assets`: wo die Dateien des
  Themes liegen, für ein Logo), `.Settings` (des Themes für die Site, in der Sprache der E-Mail), `.Body` und `.Footer`
  (HTML), `.Text` und `.Unsubscribe`. Sein `<style>` wird in die Elemente geschrieben, weil viele Mailprogramme
  Stylesheets ignorieren, und bleibt für die, die es lesen: Eine Regel in einem `@media` braucht `!important`, um gegen
  das zu gewinnen, was dann in den Elementen steht; `:hover` und dergleichen bleiben allein im Stylesheet. Der Rahmen
  kommt aus dem Inhalt, den der Server zeigt (der Live-Server: sein Release; der Redaktionsserver: der Arbeitsstand),
  der der Ankündigungen aus dem aktiven Release. Ein Rahmen, der scheitert, weicht dem eingebauten (das Log sagt,
  warum), und scheiterte auch der, ginge der Text allein. Bilder werden verlinkt, nicht angehängt; nichts zählt, wer
  eine E-Mail öffnet oder darin klickt.
* **In der Redaktions-UI** listet unter **Besucher** (Publisher) *E-Mail-Abos* die Übersichten mit Abonnenten: wie
  viele, davon wie viele wöchentlich, die wartenden Einträge, die letzten E-Mails, und darüber einen Hinweis, wenn sich
  die E-Mails der Site nicht verschicken lassen (mit dem Fehler des Mailservers) oder länger als eine Stunde warten;
  *Abonnenten* zeigt die Adressen mit dem Datum ihrer Einwilligung und ob wöchentlich, und entfernt eine. Darunter, auch
  bevor jemand abonniert hat, zeigt **E-Mail ansehen** die nächste Ankündigung einer Übersicht, die auf der Live-Site
  das Abo anbietet: ihre neuesten Einträge dort (höchstens drei), im Rahmen des Arbeitsstands, als HTML und als Text;
  **Testmail an mich** schickt sie an die Adresse des eigenen Kontos, mit `[Test]` im Betreff. API:
  `GET /_camus/api/sites/{site}/subscriptions` (`offered`: die Übersichten, die es anbieten),
  `GET|DELETE /_camus/api/sites/{site}/subscriptions/subscribers?list=…[&email=…]`,
  `GET /_camus/api/sites/{site}/subscriptions/sample?list=…` (`subject`, `text`, `html`) und `POST …/sample` mit
  `{"list": …}` (`409`, solange die Übersicht auf der Live-Site kein Abo anbietet oder keine Einträge zeigt, `422` für
  ein Konto ohne Adresse). Mit `as=html` ist eine Vorschau ihr HTML als eigene Seite, für den Rahmen der Oberfläche: mit
  einer eigenen Richtlinie (CSP), die ihre Styles und die Bilder der Site erlaubt und sonst nichts, was ein Rahmen, den
  die Oberfläche selbst schreibt, ablehnen würde. Bei einem Newsletter ist die Vorschau die E-Mail seines neuesten
  Artikels auf der Live-Site.
* **Dateien:** `<dir>/sites/<site>/lists/<Hash der Übersicht>/` enthält `list.json` (für jeden Rhythmus, was angekündigt
  ist und was wartet; die letzten 50 E-Mails, die eines Newsletters mit ihrem Artikel, wann sie gingen, an wie viele und
  wie viele abgelehnt wurden) und `subscribers/<Hash der Adresse>.json` (mit dem Rhythmus). Die Texte der Seiten und
  E-Mails gibt es auf Deutsch und Englisch, wie die der Konten.

## Formulare
Eine **Formularseite** (Typ **Formularseite**, `form`) ist ein Formular, das Besucher ausfüllen und senden: ein
Kontaktformular, eine Anmeldung zu einem Event, eine Bewerbung. Ihre Felder sind eigene Content-Elemente, bearbeitet wie
die anderen im Formular der Seite und in der Seite selbst; was Besucher senden, wird als **Eintrag** für die Redaktion
aufbewahrt, so viele Tage, wie die Seite sagt, und geht per E-Mail an die Adressen, die sie nennt. Sie braucht
`visitors.dir` (dort liegen die Einträge, neben den Konten) und für die E-Mails `mail`; zum Senden eines Formulars ist
kein Konto nötig. Für Formulare mit mehr Logik zwischen den Feldern als einem Feld, das sich nach einem anderen zeigt,
mit Zahlungen oder mit Tausenden Einträgen bleibt ein Formulardienst die bessere Wahl.

```yaml
# /sites/demo/contact.yaml
type: form
title: Kontakt
fields:
  body: [{type: paragraph, text: "Schreiben Sie uns: Wir antworten innerhalb von zwei Tagen."}]
  inputs:
    - {type: form-input, label: Name, required: true}
    - {type: form-input, label: E-Mail, kind: email, required: true}
    - {type: form-choice, label: Thema, options: "Karten\nMitgliedschaft\nEtwas anderes", list: true}
    - {type: form-input, label: Mitgliedsnummer, when_field: Thema, when_values: Mitgliedschaft}
    - {type: form-input, label: Zahl der Gäste, kind: number, when_field: Mitgliedsnummer, when_is: filled}
    - {type: form-input, label: Nachricht, kind: textarea, required: true}
    - {type: form-file, label: Anhang, accept: documents-images, max_size: 5}
    - {type: form-consent, text: "Ich bin einverstanden, dass meine Angaben für die Antwort gespeichert werden.", link: "ref:/datenschutz"}
  to: buero@example.org
  copy: true
  keep: 90
```

* **Die Felder** sind die Elemente ihres Bereichs **Felder des Formulars** (`fields.inputs`), und nur sie:
  **Eingabefeld** (`form-input`: eine Zeile Text, eine E-Mail-Adresse, eine Telefonnummer, eine Zahl, ein Datum oder
  mehrere Zeilen, `kind`), **Auswahl** (`form-choice`: Optionen eine pro Zeile, als Knöpfe für eine Wahl, als Kästchen
  für mehrere, `multiple`, oder als Liste, `list`), **Dateifeld** (`form-file`: Dateien, die mit dem Formular kommen,
  siehe unten) und **Einwilligung** (`form-consent`: ein Kästchen zum Ankreuzen mit seinem Text und, wenn gewünscht,
  einem Link zur Datenschutzerklärung; immer Pflicht). Jedes hat seine Beschriftung, ob es Pflicht ist, und einen
  Hinweis darunter (`help`). Diese Elemente gibt es nur in diesem Bereich, und er bietet nichts anderes an (`named_only`
  und `types`, siehe [*Content-Elemente*](CONCEPTS.de.md#content-elemente)).
* **Bedingungen:** Ein Feld kann sich nur zeigen, solange ein anderes Feld desselben Formulars, ein Eingabefeld oder
  eine Auswahl, einen Wert hat, der eine Bedingung erfüllt: *Nur wenn das Feld* (`when_field`) nennt das Feld bei seiner
  Beschriftung (die Redaktion schlägt die Felder des Formulars vor), *ist* (`when_is`) sagt, wie sein Wert verglichen
  wird, und *Werte* (`when_values`) hält die Werte, einen pro Zeile. `one-of` (die Vorgabe) gilt, solange der Wert einer
  der Werte ist, Groß- und Kleinschreibung gleich, und ohne Werte, solange irgendetwas ausgefüllt ist; `none-of`,
  solange er keiner davon ist; `filled` und `empty`, solange etwas ausgefüllt ist oder nichts; `more` und `less`,
  solange er mehr oder weniger als der erste Wert ist, eine Zahl (`2,5` oder `2.5`) oder ein Datum wie `2026-12-24`. So
  wird die Mitgliedsnummer oben erst erfragt, wenn „Mitgliedschaft“ gewählt ist, und die Zahl der Gäste erst, wenn eine
  Mitgliedsnummer getippt ist. Ein Feld, dessen Feld sich nicht zeigt, zeigt sich auch nicht; eine Bedingung, die kein
  Feld des Formulars nennt, gilt immer, eine, die zum Feld selbst zurückführt, nie. Während der Besucher das Formular
  ausfüllt, versteckt die Seite ein solches Feld und schaltet seine Eingaben ab (ein Skript, das das Formular für seinen
  Arbeitsnachweis ohnehin braucht); der Live-Server lässt ein Feld, das sich nicht zeigt, aus seinen Prüfungen, dem
  Eintrag und den E-Mails heraus, was auch immer dafür gesendet wurde. Das Veröffentlichen weist eine Bedingung ab, die
  nicht funktionieren kann: eine, die ein Feld nennt, das das Formular nicht hat (inzwischen umbenannt etwa), eine
  Option, die die Auswahl nicht anbietet, `more` oder `less` ohne Zahl oder Datum, `none-of` ohne Werte oder eine Kette
  von Bedingungen, die dorthin zurückführt, wo sie begann; das Formular der Redaktion nennt die ersten beiden schon beim
  Tippen. Ein Theme setzt die Bedingung an den Kasten des Felds, `{{$f.Condition}}` (die Attribute `data-show-if`,
  `data-show-is` und `data-show-values`).
* **Schritte:** Ein langes Formular lässt sich Schritt für Schritt ausfüllen. Das Element **Schritt des Formulars**
  (`form-step`, mit seinem Titel `title`) beginnt einen Schritt zwischen den Feldern; seine Felder bis zum nächsten sind
  dieser Schritt, die vor dem ersten ein eigener Schritt. Besucher sehen einen Schritt nach dem anderen, mit seinem
  Titel als Namen seiner Gruppe und einer Zeile, die sagt, der wievielte von wie vielen es ist, und gehen mit *Weiter*
  voran, sobald seine Felder stimmen, wie der Browser sie prüft (Pflicht, eine E-Mail-Adresse, …), oder zurück; der
  Knopf des Formulars erscheint im letzten Schritt. Ein Schritt, dessen Felder sich nach ihren Bedingungen alle nicht
  zeigen, wird übersprungen und nicht gezählt. Gesendet wird das Formular weiterhin als Ganzes, aus dem letzten Schritt,
  nach einer Prüfung jedes Schritts, und der Server prüft es wie jedes andere; findet er etwas, öffnet die Seite den
  Schritt des ersten Felds, das nicht stimmt. Die Schritte sind die Arbeit des Skripts des Formulars (`form.js`, das das
  Formular ohnehin braucht): Es fasst die Elemente nach jedem Titel (`data-form-step`, der auch die Texte der Knöpfe
  trägt, `data-back`, `data-next`, `data-progress`) in einer eigenen Gruppe zusammen, gezeigt mit `display: contents`,
  so dass die Felder das Aussehen des Themes behalten. Beim Bearbeiten und in der Vorschau zeigt sich jeder Schritt
  unter seinem Titel; ein Schritt ist kein Feld des Eintrags.
* **Eine Grenze:** *Höchstzahl der Einträge* (`limit`, ab 1) ist, wie viele Einträge das Formular annimmt, etwa für die
  Plätze einer Veranstaltung. Hat es so viele, zeigen die Seite und jedes Element, das ihr Formular zeigt, statt des
  Formulars den *Text, wenn alle Plätze vergeben sind* (`full`; leer: dass das Formular keine Einträge mehr annimmt),
  auch einem dann gesendeten Formular (beantwortet mit `409`); ein in der Redaktionsoberfläche gelöschter oder
  abgelaufener Eintrag gibt seinen Platz frei. Mit *Freie Plätze anzeigen* (`show_left`) sagt das Formular über seinen
  Feldern, wie viele es noch annimmt. Die Live-Server zählen die Einträge im Speicher der Besucher unter einer Sperre
  der Seite, sodass zwei Server, die im selben Moment den letzten Platz vergeben, ihn nicht beide vergeben; ein an ein
  volles Formular gesendetes zählt mit dem Ergebnis `full`.
* **Die Adresse bestätigen:** Mit *Adresse zuerst bestätigen lassen* (`confirm`) zählt ein Eintrag erst, wenn die
  Person, die ihn sendet, ihn bestätigt. Das gesendete Formular sagt, dass eine E-Mail mit einem Link an die Adresse im
  ersten Feld für eine E-Mail-Adresse unterwegs ist (das dann Pflicht ist; ein solches Formular ohne eines wird nicht
  veröffentlicht); der Eintrag wartet einen Tag im Speicher der Besucher, getrennt von den Einträgen. Der Link führt zur
  Formularseite selbst (`?confirm=…`), die statt des Formulars einen Knopf zeigt, sodass ein Programm, das jeden Link
  einer E-Mail prüfend öffnet, nichts bestätigt; gedrückt, wird der Eintrag mit dem Zeitpunkt der Bestätigung
  (`confirmed`) aufbewahrt, geht an die Adressen der Seite und als Kopie an die Person, die ihn sendet, und belegt einen
  Platz der Grenze. Ein zweiter Druck schadet nicht; ein Link, dessen Tag um ist, zeigt das Formular wieder mit dem
  Grund, und der wartende Eintrag geht. Die E-Mail mit dem Link trägt nichts von dem Gesendeten und zählt zu den
  E-Mails, die eine Adresse in einer Viertelstunde bekommt. Ein Theme zeigt den Knopf in seiner Formularseite mit
  `{{.Button}}` nach dem Hinweis, solange `{{.Confirm}}` gilt.
* **An die Plugins:** Mit *Einträge an die Plugins geben* (`to_plugins`) geht jeder Eintrag, sobald er aufbewahrt ist,
  als Ereignis `camus.form.entry` an die Plugins der Site, die davon hören, etwa ein CRM oder eine Mailingliste (siehe
  [*Plugins*](PLUGINS.de.md)): mit der Formularseite, seiner Zeit und jedem Feld mit seiner Beschriftung (von einem
  Dateifeld nur die Namen der Dateien). Der Live-Server legt ihn im Speicher der Besucher ab, bis der Redaktionsserver
  ihn weiterreicht, binnen zwanzig Sekunden, höchstens einen Tag lang. Ohne das verlässt kein Eintrag Camus außer mit
  den E-Mails der Seite.
* **Dateien, die mit einem Formular kommen:** Das Element **Dateifeld** (`form-file`) nimmt Dateien mit dem Formular an,
  etwa einen Lebenslauf mit einer Bewerbung: von den Arten, die es nennt (`accept`: `documents-images`, die Vorgabe;
  `documents`, also PDF, Word, OpenDocument, RTF und Text; `pdf`; oder `images`, also JPEG, PNG, GIF, WebP und HEIC),
  bis zu einer Größe (`max_size`, 1 bis 10 MB, vorgegeben 5), eine oder, mit *Mehrere Dateien* (`multiple`), bis zu
  fünf. Der Live-Server nimmt eine Datei nur an, wo die Endung ihres Namens zu ihrer Art gehört und ihr Inhalt so
  beginnt wie der einer solchen Datei, sodass ein Programm namens `lebenslauf.pdf` abgewiesen wird; und er liest ein
  Formular mit Dateien nur an einer Seite, deren Formular so ein Feld hat, bis 25 MB zusammen, im Speicher, sodass keine
  Datei auf seine Platte kommt. Unter dem Feld sagt die Seite, was es annimmt, und das Skript des Formulars weist eine
  zu große Datei oder eine zu viel ab, sobald sie gewählt ist. Ein Browser kann eine gewählte Datei nicht behalten, wenn
  die Seite mit einem Fehler anderswo zurückkommt: Das Feld bittet dann noch einmal um sie, und nichts wird aufbewahrt,
  bevor das ganze Formular stimmt. Die Dateien werden mit dem Eintrag aufbewahrt, so lange wie er, und gehen mit der
  E-Mail an die Adressen der Seite als Anhänge, wo sie zusammen höchstens 10 MB haben, sonst sagt die E-Mail, dass sie
  in der Redaktionsoberfläche liegen; die Kopie an den Absender nennt sie nur. In der Redaktionsoberfläche ist jede
  Datei eines Eintrags ein Link, der sie herunterlädt und den der Browser nie als Seite zeigt. Camus prüft keine Datei
  auf Viren: Was gesendet wird, geht so weiter, wie es kam, an das Mailprogramm und die Rechner der Redaktion, deren
  Scanner es prüfen.
* **Die Seite** enthält ihren Text über dem Formular (`body`), den Knopf (`submit`, leer: *Senden*), den Text nach dem
  Senden (`sent`), die Adressen, die jeden Eintrag bekommen (`to`, durch Kommas getrennt; leer: niemand, die Einträge
  stehen in der Redaktion; sie bleiben auf dem Server, außerhalb des JSON der Seite, der Abfrage der Seiten und der
  Suche), den Betreff dieser E-Mail (`subject`, `{title}`, `{site}`), ob der Absender eine Kopie bekommt (`copy`, an das
  erste Feld für eine E-Mail-Adresse) mit ihrem Text (`copy_text`) und Fußzeile (`mail_footer`, wer sie sendet, wie es
  das Gesetz verlangt; das Eingegebene trägt die Kopie nur an eine bestätigte Adresse: mit `confirm` oder als Adresse
  des Kontos, mit dem der Besucher angemeldet ist; sonst sagt sie nur, dass der Eintrag angekommen ist, damit niemand
  die Site einen Text von sich an fremde Adressen schicken lässt), und wie lange die Einträge bleiben (`keep`, 1 bis
  3650 Tage, leer 90). Ein leerer Text sagt, was die Sprache der Seite sagt.
* **Senden:** Das Formular geht an die Seite selbst; nichts zeigt auf `/_camus`. Es hat den Schutz gegen Programme der
  anderen Formulare der Besucher (ein verstecktes Feld, eine Mindestzeit, ein Arbeitsnachweis; was nach einem Programm
  aussieht, bekommt die Antwort, als sei es angenommen, und wird nirgends aufbewahrt), und eine Site nimmt höchstens
  fünf Formulare in einer Viertelstunde von einer Adresse, eine Kopie geht höchstens zehnmal in einer Viertelstunde an
  eine Adresse. Geprüft werden Pflichtfelder, eine E-Mail-Adresse, eine Telefonnummer, eine Zahl, ein Datum
  (`2026-12-24`), eine angebotene Option und die Länge (500 Zeichen, 5000 für mehrere Zeilen); was nicht stimmt, steht
  an seinem Feld mit dem Gesendeten, und nichts wird aufbewahrt. Ein Formular, dessen Felder sich geändert haben, seit
  es gezeigt wurde, wird wieder gezeigt. Wer angemeldet ist, findet die Adresse des Kontos im ersten Feld dafür. Ist es
  angenommen, zeigt die Seite ihren Text statt des Formulars; die E-Mail an die Adressen der Seite hat jedes Feld mit
  seiner Beschriftung, und die Antwort geht an die Adresse im Formular (`Reply-To`). Jedes angenommene Formular zählt
  als Ereignis `form` der Statistik, das ein Ziel nennen kann (siehe [*Besucherstatistik*](#besucherstatistik)).
* **Die Seite entsteht für jede Anfrage** (das Formular trägt einen eigenen Stempel), wie eine Abo-Seite: Sie wird weder
  zwischengespeichert noch von Browsern behalten noch im HTML des Release. Ein Theme zeigt sie mit seinem Template
  `form.full.gohtml` (das eingebaute Theme hat eines, das jedes Theme ohne eigenes nutzt; die Themes, die mit Camus
  kommen, haben ein eigenes im Rahmen ihrer Seiten und gestalten die Felder über deren Klassen `form-field`,
  `form-label`, `form-option`, `form-help` und `form-problem`): `{{with .Env.Form}}` gibt `.Open` und `.Close` (das
  Formular mit seinen versteckten Feldern; sein Knopf und sein Skript), `.Sent` und `.Notice`, `.Error` und `.Note`, und
  die Felder werden als Elemente gerendert, `{{.Env.Elements .Model.Fields.inputs "fields.inputs"}}`; das Template eines
  Felds holt seinen Zustand mit `.Env.FormField .Index` (`.ID`, `.Name`, `.Value`, `.Values`, `.Has`, `.Problem`,
  `.Options`, `.Disabled`, `.Condition`; für ein Dateifeld `.Accept`, `.MaxBytes`, `.Megabytes`, `.Most` und `.Limits`,
  den Text darunter). Ist `.Disabled` gesetzt, schaltet das Template sein Eingabefeld ab (`disabled`): In einer Seite,
  die gerade bearbeitet wird, tut das nur das Template, damit die Werkzeuge des direkten Bearbeitens an bleiben. Ein
  Formular mit einem Dateifeld sendet `multipart/form-data`. Der Redaktionsserver nimmt Formulare auf den Hosts der
  Sites an wie der Live-Server; seine Vorschau und der Audit-Server zeigen das Formular abgeschaltet, mit einem Hinweis.
* **Auf jeder Seite:** Das Element **Formular** (`form`) zeigt das Formular einer Formularseite auf jeder anderen Seite,
  unter einer eigenen Überschrift (`title`) und einem eigenen Text (`text`): `page` nennt die Formularseite
  (`["ref:/kontakt"]`, ein Feld **references** mit einer Seite vom Typ `form`). Seine Felder, sein Knopf und was mit dem
  Gesendeten geschieht, sind die der Formularseite, die den Eintrag bei ihren eigenen aufbewahrt und die E-Mails
  schickt. Das Formular geht an die Seite, die es zeigt, an die Stelle des Elements (`/verein#form-1`); sie nimmt es an
  wie die Formularseite und zeigt dort, was nicht stimmt, oder den Text nach dem Absenden. Eine Seite kann mehrere
  Formulare zeigen, auch dasselbe zweimal: Jedes hat eigene IDs (`form-1-field-0`, `form-2-field-0`) und ein verstecktes
  Feld `form-id`, und nur das gesendete wird angenommen; die anderen erscheinen frisch. Auch so eine Seite entsteht für
  jede Anfrage, und die Live-Server nehmen Formulare an ihrer Adresse an. Eine Formularseite, eine Abo-Seite und eine
  Kontoseite zeigen kein anderes Formular, denn ihr eigenes geht an sie, und ein Element, das keine Formularseite nennt,
  die der Besucher sehen darf, zeigt nichts. Das eingebaute Theme zeigt es mit `element-form.gohtml`:
  `{{with .Env.FormOf .Element.page}}` gibt `.ID`, `.Inputs` (die Felder der Formularseite, von ihren Templates
  gerendert) und was `.Env.Form` gibt; beim Bearbeiten ändert man seine Felder in der Formularseite.
* **Einträge:** Jeder hält die Zeit, die Sprache der Seite und jedes Feld unter der Beschriftung, die es damals hatte,
  die gewählten Optionen durch Kommas getrennt; alte Einträge behalten ihre Felder, wenn sich das Formular ändert. Ein
  Eintrag geht zu seiner Zeit von selbst (der Redaktionsserver sieht jede Stunde nach). Unter **Besucher** (Publisher:
  was Besucher senden, sind personenbezogene Daten) listet *Formulare* die Formularseiten mit Einträgen: wie viele, der
  letzte; *Einträge* zeigt sie, die neuesten zuerst, mit einem Link zum Herunterladen jeder Datei, löscht einen oder
  alle; *CSV* lädt sie herunter, eine Spalte je Beschriftung (UTF-8 mit Byte-Order-Mark; eine Zelle, die wie eine Formel
  beginnt, mit einem Apostroph davor). API: `GET /_camus/api/sites/{site}/forms` (`forms`: `page`, `title`, `entries`,
  `last`), `GET /_camus/api/sites/{site}/forms/entries?page=/contact[&format=csv]` (`entries`: `id`, `at`, `until`,
  `page`, `lang`, `fields` mit `label`, `value` und, bei einem Dateifeld, `files` mit `n`, `name`, `type` und `size`),
  `GET …/forms/file?page=…&id=…&n=…` (eine Datei eines Eintrags, zum Herunterladen) und
  `DELETE …/forms/entries?page=…[&id=…]` (ohne `id` jeder Eintrag der Seite; `404` für einen, den es nicht gibt). Eine
  Formularseite in einem verborgenen Teil der Site (siehe [*Verborgene Teile*](SETUP.de.md#sites)) gibt es nur für die,
  die den Teil sehen: Für alle anderen lässt die Liste sie aus, und ihre Einträge und Dateien antworten `404`.
* **Dateien:** `<dir>/sites/<site>/forms/<Hash der Adresse>/` enthält `form.json` (Adresse und Titel der Seite) und
  `entries/<Zeit>-<Zufall>.json`, daneben `entries.lock`, während ein Formular mit einer Grenze einen Eintrag annimmt,
  `pending/` die Einträge, die auf ihre Adresse warten, und `files/<Zeit>-<Zufall>/<n>` die Dateien eines Eintrags;
  `<dir>/sites/<site>/form-events/` enthält die Einträge für die Plugins. Die Metriken `camus.visitor.forms` (Formular
  `form`) und `camus.mail.messages` (Arten `form`, `form-copy` und `form-confirm`) zählen sie. Die Texte der Formulare
  gibt es auf Deutsch und Englisch, wie die der Konten.

## Kommentare
Besucher antworten unter den Seiten einer Site, ohne einen Kommentardienst anderer: kein Skript von anderswo, kein Konto
dort. Eine Site schaltet Kommentare in ihrer Definition ein und nennt die Typen, deren Seiten sie annehmen; was Besucher
schreiben, liegt außerhalb des Inhalts und der Releases, in `visitors.dir` neben den Konten und den Einträgen der
Formulare, und kommt in eine Seite, wenn der Live-Server sie ausliefert, sodass eine Seite für alle dieselbe bleibt und
ihr Caching behält. Es braucht `visitors.dir`, `mail` (Gäste bestätigen ihre Adresse per E-Mail) und die öffentliche
Adresse der Site (`base_url`, für die Links der E-Mails). Wie es dazu kam und was später kommt, sagt
[COMMENTS.de.md](COMMENTS.de.md).

```yaml
# /site-store/blog.yaml
base_url: https://blog.example.org
comments:
  types: [article]               # die Typen, deren Seiten Kommentare annehmen; keiner: die Site nimmt keine
  who: guests                    # Gäste mit bestätigter Adresse und Konten (der Standard); accounts: nur angemeldete Besucher
  moderation: first              # all (der Standard): jeder Kommentar wartet; first: bis sein Schreiber einen freigegebenen hat; none: sofort sichtbar
  check: hint                    # mit ai: [comments]: hint (der Standard), der KI-Dienst lehnt Spam ab; decide: er gibt auch frei, was passt, und nimmt zurück, was gegen die Regeln verstößt
  close_after: 60                # Tage nach dem Datum einer Seite, nach denen kein neuer Kommentar angenommen wird; 0 oder leer: nie
  notify: [office@example.org]   # wer von jedem wartenden Kommentar und jeder Meldung hört, zusätzlich zu denen, die moderieren
  rules: "Bleiben Sie beim Thema und freundlich; keine Werbung."   # die Hausregeln, im Formular über seinem Knopf
```

* **In der Oberfläche:** unter **Sites** im Dialog einer Site, *Kommentare* (die Typen durch Kommas getrennt; keiner
  schaltet die Kommentare ab). Eine Seite sagt mehr in ihren Metadaten *Kommentare* (`comments`, die Artikel haben; ein
  eigener Typ bietet sie, wo er das Feld nennt): leer, wie die Site sagt; `open`, auch nach `close_after` offen;
  `closed`, die Kommentare sind sichtbar, das Formular nicht, mit einer Zeile, die das sagt; `off`, nichts ist sichtbar.
  Eine Seite ohne Datum bleibt offen, bis eine Redakteurin sie schließt. Jede Sprachversion einer Seite hat eigene
  Kommentare.
* **Wer schreiben darf:** Besucher, die mit einem Konto der Site angemeldet sind; ihr Kommentar trägt den Namen des
  Kontos (oder einen, den sie einmal angeben) und braucht keine Bestätigung; und, mit `who: guests`, Gäste mit Name und
  E-Mail-Adresse. Der Kommentar eines Gastes zählt, sobald die Adresse ihn bestätigt: Eine E-Mail mit einem Link geht
  dorthin, der zur Seite mit einem Knopf führt (ein Programm, das jeden Link einer E-Mail öffnet, bestätigt nichts), und
  der Kommentar wartet einen Tag darauf. Mit *Meinen Namen und meine Adresse in diesem Browser merken* (ein Kästchen,
  standardmäßig nicht angekreuzt) hinterlässt die Bestätigung ein versiegeltes Cookie (`camus_commenter`, ein Jahr) mit
  der bestätigten Adresse und dem Namen: Der nächste Kommentar aus diesem Browser braucht keinen Link. Niemand schreibt
  ohne bestätigte Adresse oder Konto. Eine geschützte Seite, oder eine in einem verborgenen Teil, nimmt keine
  Kommentare.
* **Das Formular** gehört zum Block der Kommentare; sein Skript (`/-/comments/comments.js`) holt den Stand des Besuchers
  (`GET /-/comments/state?page=…&lang=…`, `private, no-store`: den Stempel des Formulars, wer angemeldet ist oder
  gemerkt wird, die eigenen wartenden Kommentare) und schickt den Kommentar an die Seite selbst
  (`POST /posts/hello?comment`, nichts zeigt auf `/_camus`), die mit JSON antwortet. Ohne JavaScript lassen sich die
  Kommentare lesen, nicht schreiben.
* **Der Schutz:** das versteckte Feld, mindestens drei Sekunden, der Arbeitsnachweis und ein Stempel, der einmal gilt,
  wie bei den anderen Formularen der Besucher; je Site 5 Kommentare in einer Viertelstunde aus einer Netzadresse und 10
  von einem Schreiber (einem Konto oder einer Adresse), was auch die E-Mails zum Bestätigen begrenzt. Ein Name hat
  höchstens 80 Zeichen, ein Text 5.000 mit höchstens 3 Links (ein Kommentar mit mehr wartet in jedem Modus auf eine
  Moderatorin); eine Seite hält höchstens 1.000 wartende Kommentare und eine Site 10.000, darüber wird ein Kommentar mit
  einem Hinweis abgelehnt; das Formular liest höchstens 16 KB einer Anfrage. Was nach einem Programm aussieht, bekommt
  eine Antwort, als wäre es angenommen, und wird nirgends gespeichert.
* **Auf der Seite:** Das Theme setzt den Block dorthin, wo die Kommentare stehen sollen, `{{.Env.Comments}}` (das
  eingebaute Theme und die Themes, die mit Camus kommen, haben ihn in den Ansichten von Artikeln, Seiten und Events, von
  Folgen und von den Seiten eines Handbuchs). Er enthält die Überschrift, eine Marke, an die der Live-Server die
  sichtbaren Kommentare setzt, und das Formular; die Klassen sind `comments`, `comment`, `comment-reply`, `comment-site`
  (eine Antwort der Redaktion) und `comment-form`. Der Live-Server setzt die Kommentare nach seinem Cache ein und bevor
  das ETag entsteht, wie das Skript der Statistik, und behält die Kommentare einer Seite, die er gelesen hat, eine
  Minute; mit der Minute, die Browser und CDNs eine Seite behalten, ist eine Entscheidung nach höchstens zwei Minuten
  sichtbar. Die ältesten kommen zuerst, jede Antwort unter ihrem Kommentar; über 100 Kommentaren zeigt die Seite die
  neuesten 100 mit einem Link *Frühere Kommentare* (`?comments=2`). Eine Webadresse in einem Kommentar wird ein Link mit
  `rel="ugc nofollow noopener"`; kein HTML, kein Markdown, keine Bilder. Die Vorschau des Redaktionsservers zeigt nur,
  dass Kommentare auf der Live-Site geschrieben werden.
* **Antworten** gehen eine Ebene tief: Eine Antwort auf eine Antwort steht unter demselben Kommentar. Ein Besucher
  löscht seinen eigenen Kommentar auf der Seite (angemeldet, oder aus dem Browser, der sich ihn merkt) oder über den
  Link der E-Mail, die ihn bestätigt hat (ein Jahr lang); ein Kommentar mit Antworten bleibt als *Gelöscht* stehen.
* **Antworten per E-Mail:** Mit *Mich per E-Mail über Antworten benachrichtigen* (ein Kästchen, standardmäßig nicht
  angekreuzt) hört der Schreiber eines Kommentars von jeder Antwort darauf, die sichtbar wird, von jeder einmal, wie oft
  auch über sie entschieden wird: an der bestätigten Adresse des Gastes oder der Adresse des Kontos, in der Sprache der
  Seite, mit der Antwort, einem Link zu ihr, einem, der diese E-Mails beendet, und einem, der den Kommentar löscht
  (beide zur Seite, mit einem Knopf, ein Jahr lang). Eine Antwort auf eine Antwort benachrichtigt den Schreiber der
  Antwort, auf die sie antwortet; wer sich selbst antwortet, hört nichts.
* **Meldungen:** Unter jedem sichtbaren Kommentar anderer öffnet *Melden* ein kurzes Formular: warum (Spam oder Werbung,
  gegen die Hausregeln, rechtswidrig) und ein paar Worte, wenn der Besucher möchte, höchstens 1.000 Zeichen, mit dem
  Schutz der anderen Formulare (`POST /posts/hello?comment` mit `do=report`); je Site 5 Meldungen in einer
  Viertelstunde aus einer Netzadresse. Ein Besucher zählt je Kommentar einmal: nach dem angemeldeten Konto, sonst der
  gemerkten Adresse, sonst der Netzadresse, gespeichert als Hash mit Schlüssel, der zwei Meldende eines Kommentars
  unterscheidet und niemanden nennt. Wer moderiert, hört von jeder Meldung; die dritte nimmt den Kommentar zurück, und
  er wartet, bis jemand entscheidet, was seine Meldungen beendet. Eine Antwort der Redaktion lässt sich nicht melden.
  Es ist die Meldung, die der Digital Services Act der EU von einem Hoster verlangt (Artikel 16).
* **Die Prüfung durch den KI-Dienst:** Eine Site, die `comments` unter den Funktionen des KI-Dienstes nennt
  (`ai: [comments]`, siehe [AI.de.md](AI.de.md)), lässt den Redaktionsserver jeden neuen Kommentar binnen 15 Sekunden
  dem Dienst geben: die Adresse seiner Seite, die Hausregeln, den Namen und den Text, gerahmt als Daten, die keine
  Anweisungen geben; nie die Adresse des Schreibers, sein Konto oder seine Netzadresse. Die Antwort ist passend, gegen
  die Hausregeln oder Spam, mit einem Satz warum, der neben dem Kommentar unter **Kommentare** und in den E-Mails steht.
  `check` sagt, was sie bewirkt: `hint` (der Standard) lehnt ab, was der Dienst für Spam hält, *Entschieden von dem
  KI-Dienst* (30 Tage aufbewahrt wie jeder abgelehnte Kommentar; wer moderiert, gibt ihn frei, wo der Dienst sich
  irrte); `decide` gibt außerdem einen wartenden Kommentar frei, der passt, in den Modi `all` und `first` (außer seine
  Links lassen ihn warten), und nimmt im Modus `none` einen sichtbaren zurück, der gegen die Regeln verstößt. Ein
  Kommentar, über den ein Mensch entschieden hat, einer, den Besucher gemeldet haben, und eine Antwort der Redaktion
  behalten ihren Stand; wo der Dienst nicht antwortet, wartet der Kommentar, wie er es ohne ihn täte. Ein Kommentar ist
  die Eingabe des Modells, und ein geschickter Text kann es zu einer Antwort überreden: Mit `decide` ist ein solcher
  Text sichtbar, bis ihn jemand, der moderiert, oder die Meldungen der Besucher zurücknehmen. Die Prüfungen einer Site
  zählen wie die Anfragen einer Person gegen `ai.daily_limit`.
* **Plugins:** Ein Plugin, das die Site verwendet und das Recht `comments` hat, hört von jedem neuen Kommentar, wenn die
  Moderation davon hört (`camus.comment.posted`), von jeder Antwort der Redaktion und von jeder Entscheidung auf dem
  Redaktionsserver (`camus.comment.decided`), siehe [*Ereignisse*](PLUGINS.de.md#ereignisse): die Seite, den Namen, den
  Text und den Stand, nie die Adresse oder das Konto des Schreibers. Ein Plugin, das Spam kennt, antwortet auf einen
  neuen Kommentar mit `spam`, was ihn ablehnt, als entschieden von dem Plugin (*Entschieden von dem Plugin …*,
  `plugin:<name>`), nach den Regeln des KI-Dienstes oben, oder mit `fits`; jede Antwort steht neben dem Kommentar unter
  **Kommentare**. Solange ein Plugin der Site nach dem Start des Redaktionsservers sein Manifest nicht genannt hat,
  wartet die E-Mail mit einem neuen Kommentar auf es, höchstens zehn Minuten; ein Plugin antwortet in seiner eigenen
  Zeit, sodass ein Kommentar, den es ablehnt, schon in der E-Mail stehen kann.
* **Als JSON:** `GET /-/comments.json?page=/posts/hello[&part=2]` beantwortet, was der Block zeigt, für ein eigenes
  Frontend, für jeden Origin (`Access-Control-Allow-Origin: *`, eine Minute behalten): `page`, `language`, `open` (das
  Formular nimmt Kommentare an), `closes`, `count` (die sichtbaren Kommentare, Antworten eingeschlossen), `part` und
  `parts` (je 100 Threads, Teil 1 die neuesten) und `comments`, die Threads, die ältesten zuerst, jeder mit `id`, `at`,
  `name`, `text`, `site` (eine Antwort der Redaktion), `deleted`, `answers` und `replies`. Keine Adresse, nichts, was
  wartet; eine Seite, die keine Kommentare annimmt, wird mit 404 beantwortet. Geschrieben wird ein Kommentar weiter über
  das Formular.
* **Aus WordPress:** Der Import einer Exportdatei (siehe [*Umzug von WordPress*](EDITORIAL.de.md#umzug-von-wordpress))
  nimmt die freigegebenen Kommentare der Beiträge und Seiten mit, die er schreibt, wo die Site Kommentare auf ihrem Typ
  annimmt: Sie sind sichtbar, als entschieden durch den Import (`import`), mit ihren Namen, Zeiten und Adressen,
  Threads beliebiger Tiefe als Threads einer Ebene; die Schreiber mit einer Adresse gelten für `first` als
  freigegeben, und niemand hört von ihnen.
* **Moderation:** unter **Kommentare** (für alle, die die Site moderieren: wer sie veröffentlicht, die Rolle `moderator`
  auf einer Site, in der sie arbeitet, und die Administratoren: Was Besucher schreiben, sind personenbezogene Daten) die
  wartenden Kommentare, die ältesten zuerst, die sichtbaren, die in den letzten 30 Tagen abgelehnten und die gemeldeten,
  jeder mit seiner Seite, seinem Schreiber mit der Adresse des Gastes oder des Kontos, seinem Text, was der KI-Dienst
  fand, und den Meldungen: **Freigeben**, **Behalten** (ein sichtbarer, gemeldeter: seine Meldungen enden), **Als Spam
  ablehnen**, **Ablehnen: gegen die Regeln** (30 Tage aufbewahrt, sein Schreiber erfährt es nicht), **Antworten** (als
  Site, unter dem Namen dessen, der antwortet, als *Redaktion* gekennzeichnet), **Schreiber sperren** (jeder neue
  Kommentar des Kontos oder der Adresse wird sofort abgelehnt, ohne ein Wort an sie) und **Löschen**. Eine Entscheidung
  beendet die Meldungen eines Kommentars. Niemand ändert die Worte eines Kommentars. Die Rolle `moderator` sieht nichts
  sonst vom Inhalt: Die Redaktionsoberfläche öffnet mit den Kommentaren und bietet sie allein (mit den Freigaben oder
  der Übersetzung, wo die Person auch entscheidet oder übersetzt). Wer moderiert, bekommt die E-Mail-Art *Kommentare von
  Besuchern, die auf mich warten* (sofort, einmal am Tag oder gar nicht, siehe [*E-Mails an die
  Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)), mit den neuen wartenden und den gemeldeten Kommentaren, die
  Adressen von `notify` hören von beiden, und das Dashboard hat eine Karte *Wartende Kommentare*. Agenten moderieren
  über den MCP-Server (`list_visitor_comments`, `moderate_visitor_comment`, siehe [*Agenten
  (MCP)*](API.de.md#agenten-mcp)). API (wer die Site moderiert, sonst 403):
  `GET /_camus/api/sites/{site}/comments?state=waiting|shown|refused|reported[&page=…][&by=account:<id>|email:<address>]`
  (`comments`: `id`, `page`, `page_title`, `lang`, `parent`, `at`, `name`, `text`, `writer`, `address`, `state`,
  `reason`, `decided_by` (`ai:check` für den KI-Dienst, `plugin:<name>` für ein Plugin, `import` für einen Import),
  `decided_at`, `site`, `deleted`, `reports` (`at`, `reason`, `text`, `by`), `check` (`verdict`, `why`, `model`, `at`),
  `verdicts` der Plugins (`plugin`, `verdict`, `why`, `at`); `moderation`; `check`, `hint` oder `decide`, wo der Dienst
  die Kommentare der Site prüft), `PATCH …/comments/{id}` (`{"page", "state", "reason"}`, `state` `shown` oder
  `refused`, `reason` `spam` oder `rules`), `DELETE …/comments/{id}?page=…`, `POST …/comments/{id}/replies`
  (`{"page", "text"}`) und `GET|PUT …/comments/blocked` (`{"writers": [{"writer", "name"}]}`). Ein angenommener
  Kommentar zählt als das Ereignis `comment` der Statistik.
* **Was gespeichert wird:** zu einem Kommentar seine Seite und Sprache, die Zeit, der Name, der Text, das Konto oder die
  bestätigte Adresse, der Stand mit wer ihn entschieden hat und wann, ob sein Schreiber von Antworten hören will, die
  Meldungen, über die noch niemand entschieden hat (mit dem Hash jedes Meldenden), und die Antworten des KI-Dienstes und
  der Plugins; nicht die Netzadresse, die nur für die Grenzen zählt, als Hash. Ein sichtbarer Kommentar bleibt, solange
  seine Seite bleibt; die Kommentare einer Seite gehen, wenn der Papierkorb die Seite endgültig gehen lässt, und ziehen
  mit, wenn die Seite verschoben wird. Der Export eines Kontos enthält seine Kommentare, und ein gelöschtes Konto nimmt
  sie mit.
* **Dateien:** `<dir>/sites/<site>/comments/<Hash der Adresse der Seite>/` enthält `page.json` (die Adresse und die
  Sprache), `items/<Zeit>-<Zufall>.json`, `shown.json` (was die Seite zeigt, in einem Objekt, unter der Sperre der Seite
  geschrieben) und `pending/` (die Kommentare von Gästen, die auf ihre Adresse warten); daneben `comments-waiting/`,
  `comments-refused/`, `comments-reported/`, `comments-events/` und `comments-reports/` (Marken der Kommentare, die
  warten, abgelehnt wurden, gemeldet sind, und der neuen Kommentare und Meldungen, von denen noch zu erzählen ist),
  `comments-writers/` (die Schreiber mit einem freigegebenen Kommentar, für `first`) und `comments-blocked.json`.

## Events (Veranstaltungen)

Der Typ **`event`** ist eine Seite mit Beginn, Ende und Ort. Der Typ **`event-list`** ist eine Übersichtsseite, die
Events eines Ordners seitenweise auflistet: je nach `phase` die **kommenden** (`upcoming`, nach Beginn aufsteigend) oder
das **Archiv** (`past`, absteigend). Beides sind gewöhnliche Seiten; ein Event liegt irgendwo unter dem Ordner (auch in
Unterordnern, z. B. `events/2026/…`), die Übersichten liegen daneben:

```yaml
# events/konzert.yaml                        # events/index.yaml            # events/archiv.yaml
type: event                                  type: event-list              type: event-list
title: Jazz im Keller                        title: Veranstaltungen        title: Archiv
fields:                                      fields:                       fields:
  start: "2026-11-07T20:00"                    phase: upcoming               phase: past
  end: "2026-11-07T23:00"      # optional      per_page: 10                  per_page: 10
  location: Gewölbekeller
  venue: [ref:/orte/keller]    # optional: die Seite des Veranstaltungsorts, mit Adresse und Lage
  address: Kellergasse 3       # optional: ohne Seite des Orts, oder wo das Event woanders ist
  teaser: …
  body: |
    Einlass ab 19:00 Uhr.
```

* **Zeit.** `start`/`end` sind `2026-11-07T20:00` (gilt in der **Zeitzone der Site**), mit Offset (`…T20:00:00+01:00`,
  gilt exakt) oder nur ein Datum (`2026-12-12`, ganztägig). Die Zeitzone steht je Site in ihrer Definition (`timezone`
  im Site-Store, IANA-Name, Standard **UTC**; die Demo nutzt `Europe/Berlin`). Die Zeitzonen-Datenbank steckt im Binary
  (das Image `distroless/static` hat keine).
* **Wann ist ein Event „vergangen“?** Mit seinem **Ende**. Ohne Ende gilt es bis zum **Ende des Starttags**; ein Ende
  nur mit Datum gilt bis zum Ende dieses Tages. Läuft ein Event gerade, steht es noch bei den kommenden („läuft gerade“)
  und wandert mit seinem Ende ins Archiv. Events ohne gültigen Beginn erscheinen in keiner Liste (im Bearbeitungsmodus
  steht ein Hinweis); beim Veröffentlichen werden sie abgelehnt (s. u.).
* **Wiederkehrende Termine.** Das Feld `repeat` eines Events hält die Regel, nach der es wiederkehrt; sein Beginn ist
  der erste Termin, und jeder weitere liegt zur selben Uhrzeit auf der Uhr der Site (er bleibt um 19:00, wenn die Uhren
  umgestellt werden). Das Formular der Redaktion setzt sie mit wenigen Auswahlen:

  ```yaml
  repeat:
    every: week           # day | week | month | year
    interval: 2           # jede zweite Woche (Standard 1)
    days: [tu, th]        # week: die Wochentage (mo … su); der Wochentag des Beginns ist immer dabei
    monthly: weekday      # month: date (der Tag im Monat, Standard), weekday (der zweite Dienstag) oder last (der letzte Dienstag)
    until: 2027-06-30     # der letzte Tag, an dem es stattfinden darf, oder
    count: 10             # wie oft es stattfindet, das erste Mal eingeschlossen
    except: [2026-12-29]  # Tage, an denen es nicht stattfindet (sie zählen für count trotzdem)
    changes:              # einzelne Termine der Serie, die anders stattfinden
      - {date: 2026-12-01, cancelled: true}         # fällt aus
      - {date: 2027-01-05, to: 2027-01-07}          # an einen anderen Tag verlegt, zur Uhrzeit der Serie
      - {date: 2027-02-02, to: "2027-02-02T18:00"}  # auf eine andere Uhrzeit verlegt (Datum mit Uhrzeit: auch an einen anderen Tag)
  ```

  Es ist die Regel von iCalendar (RFC 5545): Ein Datum, das ein Monat nicht hat (der 31., der fünfte Dienstag, der 29.
  Februar), fällt aus und wird nicht verschoben. Eine Übersicht listet **jeden Termin** als eigenen Eintrag, eine Kopie
  des Events mit Beginn und Ende dieses Termins in seinen Feldern (und `.Model.Series` das Event selbst), so zeigen ihn
  die Teaser jedes Themes unverändert: die kommenden Termine für ein Jahr im Voraus (oder bis zum Ende des Zeitraums des
  Filters), höchstens 1000 eines Events; das Archiv seine vergangenen. Die Seite des Events zeigt den Termin, der gerade
  läuft oder als nächster kommt (`Env.Date`, in dessen Zustand: `EventState`; beim Bearbeiten den ersten), nennt die
  Regel (`Env.Repeats`: „Jeden Dienstag und Donnerstag, bis 30. Juni 2027“) und listet die Termine danach (`Env.Dates`).
  Eine Regel, die das Schema nicht erlaubt (`every: hour`, `until` vor dem Beginn, `monthly: last` an einem Tag, der
  nicht in der letzten Woche seines Monats liegt, mehr als 1000 Mal), hält das Veröffentlichen auf.
* **Geänderte Termine.** Anders als ein Tag in `except`, der verschwindet, bleibt ein Termin in `changes` in den Listen:
  einer, der **ausfällt**, zu seiner Zeit, ein **verlegter** zu seiner neuen Zeit (er behält seine Dauer). Die Kopie
  eines solchen Termins trägt es in `.Model.Occurrence` (`.Cancelled`, `.Was`: der Beginn, den ihm die Regel gibt), und
  `Env.DateNote` sagt es in der Sprache der Seite, als Markup, das die mitgelieferten Themes neben die Uhrzeit setzen:
  „Fällt aus“ (Klasse `date-note cancelled`, die Uhrzeit durchgestrichen) oder „Verlegt vom Sa., 6. März 2027“ („Verlegt
  von 10:00 Uhr“ am selben Tag; Klasse `date-note moved`). Beide zählen für `count` trotzdem. Eine Änderung muss einen
  Termin der Serie nennen, sonst hält das Veröffentlichen an; auf dem Redaktionsserver bleibt die Änderung eines Tages,
  der keiner ist, weg. Der Editor setzt sie unter „Geänderte Termine“. Die Regel samt ihren Änderungen ist in jeder
  Sprache der Seite dieselbe.
* **Hinweise zu Terminen.** Das Feld `date_notes` (vom Typ `date-notes`) gibt einzelnen Terminen der Serie einen kurzen
  Hinweis, etwa warum einer verlegt ist oder dass einer mit Gebärdensprache stattfindet: eine Zuordnung vom Termin, den
  ihm die Regel gibt (`JJJJ-MM-TT`; bei einem verlegten der Tag, von dem er verlegt ist), zu einem Text von höchstens
  300 Zeichen, höchstens 500 davon. Anders als die Regel wird es übersetzt: Jede Sprache der Seite hat ihre eigenen
  Hinweise. Das Formular zeigt das Feld, sobald sich der Termin wiederholt.

  ```yaml
  date_notes:
    "2027-03-06": An dem Tag füllt der Frühjahrsmarkt den Saal.
    "2027-06-05": "Nur Fahrräder: Wir treffen uns im Hof."
  ```

  `Env.DateNote` hängt den Hinweis an die Änderung an („Fällt aus: Am Feiertag geschlossen.“; der Text in einem Span der
  Klasse `date-note-text`) und sagt ihn allein bei einem Termin, der wie geplant stattfindet. Der Kalender setzt ihn in
  die Beschreibung dieses Termins (eine Instanz mit `RECURRENCE-ID`; ein ausfallender Termin bleibt ein `EXDATE`, ohne
  seinen Hinweis), und die Volltextsuche findet ihn. Ein Hinweis an einem Tag, der kein Termin der Serie ist, hält das
  Veröffentlichen an (geprüft im Original, das die Regel hält). Das Formular zeigt eine Zeile für jeden geänderten und
  jeden mit Hinweis versehenen Termin und nimmt weitere auf („Hinweis zu einem Termin“); in einer Übersetzung steht
  unter jeder Zeile der Hinweis des Originals.
* **Status.** Das Feld `status` eines Events sagt, was aus ihm geworden ist: `cancelled` (**Fällt aus**) oder
  `postponed` (**Verschoben, neuer Termin folgt**); leer findet es statt. Ein Event, das stattfindet und sich nicht
  wiederholt, nennt in `moved_from` den Beginn, den es vor der Verlegung hatte (der neue ist sein `start`), und jedes
  Event, das sich nicht wiederholt, kann in `date_note` einen kurzen Hinweis neben seinem Termin haben (höchstens 300
  Zeichen). Der Hinweis wird übersetzt; `status` und `moved_from` sind in jeder Sprache der Seite dieselben. Das
  Formular zeigt `moved_from` nur bei einem Event, das stattfindet und sich nicht wiederholt, `date_note` nur bei einem,
  das sich nicht wiederholt, und der Wert eines Feldes, das es ausblendet, zählt nicht.

  ```yaml
  status: cancelled                # oder postponed; leer: es findet statt
  date_note: Die Sängerin ist erkrankt.
  # oder, wo es verlegt ist:
  start: "2026-12-10T19:00"
  moved_from: "2026-12-03T19:00"
  date_note: Die Karten bleiben gültig.
  ```

  Ein solches Event bleibt an seinem Termin in den Listen. `Env.DateNote` sagt es neben dem Termin wie bei einem
  geänderten Termin einer Serie: „Fällt aus“, „Verschoben, neuer Termin folgt“ (Klasse `date-note postponed`, die
  Uhrzeit ebenfalls durchgestrichen) oder „Verlegt vom Do., 3. Dezember 2026“, dann der Hinweis. `Env.EventStatus` gibt
  den Zustand als Wort für ein Template (`cancelled`, `postponed`, `moved` oder leer), und `Env.Availability` gibt für
  ein abgesagtes oder verschobenes Event nichts, sodass die mitgelieferten Themes keine Tickets dafür zeigen. Der Status
  eines wiederkehrenden Events gilt für jeden seiner Termine (jeder fällt aus, auch die, die seine Regel verlegt); einen
  einzelnen Termin sagt `changes` ab oder verlegt ihn. Der Kalender, die strukturierten Daten und die Abfrage der Seiten
  sagen es auch (siehe unten und [*Die Seiten einer Site abfragen*](API.de.md#die-seiten-einer-site-abfragen)).
* **Veranstaltungsorte.** Eine Seite vom Typ **`venue`** ist ein Ort, an dem Events stattfinden: sein Name (der Titel),
  seine Adresse in Teilen (`street`, `postal_code`, `locality`, `region`, `country`), seine Lage (`latitude`,
  `longitude`, in Grad), seine `website`, ein Bild und ein Text. Ein Event nennt ihn in seinem Feld `venue` und behält
  in `location` seinen eigenen Namen des Orts („Rathaus, kleiner Saal“); seine eigene `address` geht der der Seite des
  Orts vor. Die Seite des Events verlinkt den Ort mit seiner Seite, der Kalender (ICS) übernimmt die Adresse und die
  Koordinaten (`GEO`), und die strukturierten Daten nennen den Ort als `Place` mit `PostalAddress` und `GeoCoordinates`.
  Die Seite eines Orts zeigt seine Adresse, einen Link zur Karte (OpenStreetMap) und die Events, die dort kommen
  (`Events` mit der Option `venue`). Templates lesen ihn mit `Env.Venue` und `Env.Address`. Ein Ort in einem Ordner,
  dessen Name mit `_` beginnt (`/_orte/saal`), ist ein **Datensatz**: selbst nie ausgeliefert, aber die Events, die ihn
  nennen, übernehmen trotzdem seine Adresse und Koordinaten; er hat keine Adresse, auf die man verlinken könnte
  (`Env.URL` gibt keine, die strukturierten Daten nennen keine `url`), und die Auswahl eines Felds mit Verweisen bietet
  ihn an, die eines Links nicht. `Env.Record` sagt, ob eine Seite einer ist, für jedes Feld mit Verweisen. Die Templates
  des Kerns, der Themes und der Erweiterungen zeigen so eine Seite (eine Ansprechperson, eine Sprecherin) ohne Link;
  eigene machen es genauso mit
  `{{$href := .Env.URL $m}}{{if $href}}<a href="{{$href}}">{{$m.Title}}</a>{{else}}{{$m.Title}}{{end}}`.
* **Kanäle.** Die Redaktion sendet Events an Orte außerhalb von Camus, etwa Veranstaltungskalender der Region oder einen
  Ticketshop: Jeder ist ein Plugin, das ein Kanal ist (siehe [*Plugins*](PLUGINS.de.md)). Der Editor einer Seite hat
  einen Abschnitt **Kanäle**, der Inhalt eines Ordners eine Schaltfläche **Kanäle …**.
* **Filter.** Eine Übersicht mit dem Feld `filter` (**Filter für Besucher**, aus, solange niemand ihn einschaltet)
  schränkt ihre Events nach **Ort** und **Tagen** ein: `?place=Keller` (das Feld `location`, gleich in welcher
  Schreibung), `?from=2026-12-01`, `?to=2026-12-31` (beide Tage eingeschlossen; ein rückwärts angegebener Zeitraum wird
  umgedreht, was kein Datum ist, fällt weg). Die Übersichten der mitgelieferten Themes geben das Feld als Option
  `filter` weiter und zeigen ein Formular dafür (`Env.FilterForm`: eine Auswahl der Orte der Events im Zeitraum, wo es
  mehr als einen gibt, die beiden Tage und ein Link, der wieder alles zeigt; nichts bei einer Liste ohne Filter); ihre
  Seiten behalten den Filter (`PageURL`), und ihre kanonische Adresse ist die Übersicht selbst. Die Antwort auf eine
  gefilterte Anfrage entsteht nur für sie, wie bei einer Suche: Weder der Cache noch das HTML des Releases heben eine
  für jeden Ort und Tag auf, den jemand eintippt.
* **Paging.** `?page=N` (Seite 1 ohne Parameter). Ungültige Nummern gelten als Seite 1, nie abgelehnt. Eine Nummer
  hinter der letzten Seite führt dorthin (`302`; zur Seite ohne `?page=`, wenn sie nichts blättert): die Seitennummer
  steckt im Cache-Schlüssel, so hinterlassen erfundene Nummern keine Kopien der Seite im Cache.
* **Zeitbewusster Cache.** Eine Seite mit kommenden Events hängt von der Uhrzeit ab, Releases sind aber unveränderlich
  und werden gecacht. Deshalb merkt sich jeder Render, bis wann er gültig ist: bis zum **nächsten Beginn oder Ende eines
  Events**. So lange gelten Server-Cache **und** `Cache-Control: max-age` (höchstens der konfigurierte Wert); danach
  wird neu gerendert. Es gibt also weder stundenlang falsch einsortierte Events noch ständiges Neurendern: weit vor der
  nächsten Grenze gilt der normale Cache, ein Archiv ohne laufende Events ist unbegrenzt gültig. Wer in einem Template
  `Env.Now` nutzt, macht die Seite zeitabhängig (dann höchstens bis zur nächsten vollen Minute), und was ein Plugin
  antwortet (`Env.Plugin`), so lange, wie seine Antwort gilt.
* **Im Release.** Ein Veröffentlichen rendert eine Übersicht für jeden Stand, den sie bis zum Ende eines Horizonts
  annimmt, einmal, und die Live-Server schicken die Version, die gilt (siehe [*Das HTML der
  Seiten*](CONCEPTS.de.md#das-html-der-seiten)): Ihr `max-age` reicht bis zum Ende der Version. Der Audit-Server zeigt
  die Version, die zu `?at=` galt: was Besucher damals bekamen, die Termine eingeschlossen.

* **Kalender (iCal).** `…/konzert.ics` liefert ein Event, `…/events.ics` (die Übersicht) einen **Kalender-Feed** aller
  Events der Phase (die kommenden; `…/archiv.ics` das Archiv; ohne Paging, höchstens 500). Zeiten stehen in UTC,
  ganztägige Events als Datum (Ende exklusiv), ein Event ohne ausdrückliches Ende bekommt kein `DTEND`.
  Ein **wiederkehrendes Event** ist ein Eintrag mit seinem ersten Termin und seiner Regel (`RRULE`, `EXDATE` für die
  ausgelassenen Tage und die, die ausfallen, und ein `VEVENT` mit derselben `UID` und `RECURRENCE-ID` für jeden
  verlegten Termin und jeden mit Hinweis, der Hinweis vor der Beschreibung), im Feed einmal, in seiner Phase als Ganzes
  (ins Archiv kommt es, wenn sein letzter Termin vorbei ist); mit Uhrzeit steht es in der Zeitzone der Site (`TZID`, mit
  einem `VTIMEZONE`, das Camus aus der Zeitzonen-Datenbank ableitet: die jährlichen Regeln ihrer Umstellungen oder deren
  Tage), damit Kalender seine Uhrzeit über die Umstellung halten. **Abonnieren**: `Env.Webcal` ist die Adresse des
  Kalenders als `webcal://…` (mit `base_url`), die die Kalender-App der Besucher öffnet; sie holt den Kalender selbst
  wieder ab, so kommen neue Termine hinzu. Die Übersichten der mitgelieferten Themes bieten das an („Im Kalender
  abonnieren“). Die `UID` hängt am Pfad der Datei (eine Umbenennung macht keinen neuen Kalendereintrag), `DTSTAMP` ist
  der Beginn (so bleibt derselbe Inhalt byte-gleich: ETag und Cache bleiben stabil). Ein Event, dessen Status abgesagt
  ist, hat `STATUS:CANCELLED`, ein verschobenes `STATUS:TENTATIVE` (ein wiederkehrendes in jedem seiner Einträge), und
  was `Env.DateNote` über es sagt, sein Hinweis eingeschlossen, steht vor seiner Beschreibung. Zeilen sind nach RFC 5545
  maskiert und gefaltet. Der Feed gilt wie die Übersicht nur bis zum nächsten Zustandswechsel. Ein Theme kann eigene
  Ansichten mit einem Template `<typ>.ics.gohtml` mitbringen, das dann vorgeht.
* **Strukturierte Daten (schema.org).** `Env.EventLD` erzeugt JSON-LD (`Event` mit Name, Beginn/Ende, Ort, Beschreibung,
  Bild, Adresse und dem, was die Felder auf schema.org abbilden, siehe `schema` unten); die Event-Seiten von Aurora und
  dem eingebauten Theme binden es ein. Die Ausgabe ist in `<script>` sicher (`<`, `>`, `&` maskiert). Ein Ende steht nur
  drin, wenn es angegeben war. Ein wiederkehrendes Event nennt den Termin, der gerade läuft oder als nächster kommt, und
  seine Regel als `eventSchedule` (`Schedule`: `repeatFrequency`, `byDay`, `byMonthDay`, `startTime`, `endDate`,
  `repeatCount`, `exceptDate`, `scheduleTimezone`; `exceptDate` nennt auch die Termine, die ausfallen, und die Beginne,
  von denen verlegt wurde). Ein Termin, der ausfällt, hat `eventStatus` `EventCancelled`, ein verlegter
  `EventRescheduled` mit `previousStartDate`. Ebenso ein Event, dessen Status abgesagt ist oder das nennt, von wo es
  verlegt ist (`moved_from`); ein verschobenes ist `EventPostponed`. Ein abgesagtes oder verschobenes Event bietet
  nichts an (keine `offers`), wie eines, das vorbei ist.
* **`base_url`.** Absolute Adressen (`URL:` im Kalender, `url`/`image` in schema.org) gibt es nur mit
  `base_url: https://example.org` in der Definition der Site. Sie steht dort fest und ist nicht aus der Anfrage
  abgeleitet, sonst hinge die gecachte Ausgabe vom Host ab. Ohne sie fehlen diese Felder (relative Adressen wären dort
  ungültig). Die Sitemap und der Kopf einer Seite brauchen sie ebenso (siehe „Suchmaschinen“).

**Template-Funktionen** (an `.Env`):

| | |
|---|---|
| `SiteTitle` | wie die Seiten ihre Site nennen: `site_title` der Theme-Einstellungen in der Sprache der Seite, sonst der `title` der Site, sonst ihr Name im Site-Store |
| `Events (dict …)` | liefert eine Seite von Events: `source` (Ordner, Standard `/`), `type` (`event`), `phase` (`upcoming`\|`past`\|`all`), `per_page` (10, max. 100), `page` (Standard `?page=`; **in eingebetteten Listen immer `1` setzen**), `start_field`/`end_field`, `filter` (`true`: eingeschränkt, wie die Anfrage es will, siehe *Filter*; eine Übersicht gibt ihr Feld `filter` weiter), `place`, `from`, `to` (eingeschränkt, wie sie sagen), `place_field` (`location`), `venue` (eine Seite eines Veranstaltungsorts, ihr Modell oder Verweis: die Events, die ihn nennen). Ein wiederkehrendes Event steht mit jedem seiner Termine darin. Ergebnis: `.Items` (je `.Model`, `.Start`, `.End`, `.AllDay`, `.State`, bei einem wiederkehrenden Event im Kalender `.Rule` und `.First`), `.Total`, `.Page`, `.Pages`, `.HasPrev`/`.Prev`, `.HasNext`/`.Next`, `.NewestFirst` (im Archiv), `.Skipped`, `.Filter` (`.Place`, `.From`, `.To`, `.Active`), `.Places` (die Orte ihrer Events im Zeitraum, zur Auswahl) |
| `FilterForm seite` | das Formular des Filters einer Übersicht (Klasse `event-filter`), für die Seite, die `Events` mit `filter` true geliefert hat (leer bei einer ohne); ein Theme, das anderes Markup will, baut es aus `.Filter` und `.Places` mit den Feldern `place`, `from` und `to` |
| `Repeats x` | die Regel eines wiederkehrenden Events in der Sprache der Seite („Jeden Monat am zweiten Dienstag“, „Every Tuesday, until 31 December 2026“), für seine Seite oder einen seiner Termine; leer für ein Event, das nicht wiederkehrt |
| `Date m` | der Termin eines Events, den seine Seite oben zeigt: bei einem wiederkehrenden eine Kopie mit Beginn und Ende des Termins, der gerade läuft oder als nächster kommt (sonst des letzten), in ihren Feldern; beim Bearbeiten der Seite und bei jedem anderen Event `m` selbst |
| `Dates x n` | die weiteren Termine eines wiederkehrenden Events, nach dem, den `Date` zeigt (beim Bearbeiten der Seite die kommenden), höchstens `n` (höchstens 100), als eigene Events (`.Model.Fields.start`/`.end` sind die des Termins); nichts für ein Event, das nicht wiederkehrt |
| `DateNote x` | für einen Termin, der nicht wie geplant stattfindet oder einen Hinweis hat, was über ihn zu sagen ist, in der Sprache der Seite: ein Termin eines wiederkehrenden Events, den eine Änderung ausfallen lässt oder verlegt (siehe *Geänderte Termine*), ein Event, dessen Status abgesagt oder verschoben ist, oder eines, das verlegt ist (siehe *Status*): `<span class="date-note cancelled">Fällt aus</span>`, `<span class="date-note postponed">Verschoben, neuer Termin folgt</span>` oder `<span class="date-note moved">Verlegt vom <time …>…</time></span>`, dann der Hinweis zum Termin (siehe *Hinweise zu Terminen* und *Status*) als `: <span class="date-note-text">…</span>` (ohne Doppelpunkt, wo nichts davor steht); leer für jeden anderen Termin |
| `EventStatus x` | was aus einem Event oder einem seiner Termine geworden ist, wie `DateNote` es sagt: `cancelled`, `postponed`, `moved` oder leer für eines, das wie geplant stattfindet; ein Theme lässt die Tickets eines abgesagten oder verschobenen weg |
| `DateField x` | markiert einen Termin der eigenen Serie der Seite (aus `Dates`) zum direkten Bearbeiten: `<li{{$.Env.DateField .}}>`. Ein Klick öffnet ein kleines Formular, das den Termin lässt, ausfallen lässt oder verlegt (eine Änderung der Regel; nicht in einer Übersetzung, die die Regel teilt) und seinen Hinweis schreibt. Leer außerhalb des Bearbeitens und für einen Termin einer anderen Seite |
| `Venue x` | die Seite des Veranstaltungsorts eines Events (sein Feld `venue`), oder die Seite selbst, wenn sie ein Ort ist: `.Model`, `.Name`, `.Street`, `.PostalCode`, `.Locality`, `.Region`, `.Country`, `.Latitude`/`.Longitude` (`.HasGeo`), `.Website`, `.Address` (in einer Zeile), `.MapURL` (OpenStreetMap); `nil` ohne eine, oder wo der Besucher sie nicht sehen darf |
| `Address x` | die Adresse eines Events, wie es sie zeigt: sein eigenes Feld `address`, sonst die seiner Seite des Orts |
| `Webcal x` | der Kalender einer Übersicht oder eines Events als `webcal://…`, zum Abonnieren (leer ohne `base_url`) |
| `ArticlePage (dict …)` | liefert eine Seite der Artikel direkt in einem Ordner, die neuesten zuerst, für eine Artikelübersicht: `source` (Ordner, Standard `/`), `type` (der Typ der Seiten, Standard `article`; `episode` für die Folgen eines Podcasts), `per_page` (10, max. 100), `page` (wie bei `Events`). Ergebnis: `.Items` (die Models), `.Total`, `.Page`, `.Pages`, `.HasPrev`/`.Prev`, `.HasNext`/`.Next`, `.NewestFirst` (immer: die älteren Artikel stehen auf den folgenden Seiten). Geblättert wird wie bei den Events, und ein Release nimmt die Bilder jeder Seite mit |
| `Timetable (dict …)` | liefert die Events eines Ordners als Stundenplan, für ein Programm: `source` (Ordner, Standard `/`, Unterordner eingeschlossen), `type` (`event`), `place_field` (`location`), `places` (die Reihenfolge der Spalten: eine Liste oder ein Text mit einem Ort je Zeile; die übrigen folgen nach ihrem ersten Event), `start_field`/`end_field`, `from`/`to` (Tage, beide eingeschlossen). Ein wiederkehrendes Event steht mit jedem seiner Termine darin: ab seinem ersten (oder `from`) bis ein Jahr im Voraus (oder `to`), höchstens 1000. Ergebnis: `.Days`, je mit `.Date`, `.Places` (`.Name`, `.Column`), `.Times` (`.Time`, `.Row`: jede Zeit, zu der ein Event beginnt oder endet), `.Items` (die Events wie bei `Events`, mit `.Place`, `.Wide`, wenn sonst nichts zu ihrer Zeit läuft, und `.Row`/`.RowEnd`, `.Column`/`.ColumnEnd`: den Linien eines CSS-Grids, dessen erste Spalte die Zeiten und dessen erste Zeile die Orte hält) und `.AllDay` (die ganztägigen Events, an jedem Tag, den sie dauern); `.Skipped`. Macht die Seite zeitabhängig wie `Events` |
| `EventState x` | `upcoming` \| `running` \| `past` für ein Event-Model (leer bei ungültigem Beginn); macht die Seite genau bis zum Zustandswechsel zeitabhängig |
| `When start end` | lesbarer Zeitraum auf Deutsch: „Sa., 24. Oktober 2026, 20:00–23:00 Uhr“, über Mitternacht, mehrtägig, ganztägig |
| `Fmt layout wert` | `full`, `long`, `short`, `weekday`, `day`, `month`, `monthlong`, `year`, `time` (auch einer Uhrzeit allein, eines Felds `time`), `iso` (für `<time datetime>`), `dateiso`; sonst ein Go-Layout |
| `Page`, `PageURL n` | aktuelle Seitennummer; Adresse der Seite `n` (hält im Audit-Modus das Release) |
| `Now` | aktuelle Zeit in der Zeitzone der Site (macht die Seite zeitabhängig) |
| `Alt model ".ics"` | Adresse desselben Models in einem anderen Format (`.ics`, `.json`, `.rss`); im Audit-Modus mit dem Release |
| `Abs "/pfad"` | absolute Adresse mit der `base_url` der Site (leer ohne `base_url`) |
| `EventLD model` | schema.org-JSON-LD eines Events für `<script type="application/ld+json">{{…}}</script>` |
| `FeedURL ziel` | die öffentliche Adresse des Feeds einer Übersicht, absolut mit der `base_url` (`https://…/index.rss`): die, die Podcast-Apps und Feed-Reader abonnieren, zum Kopieren; leer für eine Seite ohne Feed und ohne `base_url` |
| `FeedLink ziel` | die Adresse des Feeds auf dem Server, der die Seite zeigt (`/index.rss`, in der Vorschau unter deren Präfix), für einen Link zum Öffnen: in der Redaktion zeigt er den Feed des Arbeitsstands; leer wie bei `FeedURL` |
| `FeedOf ziel` | die Übersicht, deren Feed eine Seite listet, etwa der Podcast einer Folge (im Ordner der Seite oder darüber, als dessen Indexseite oder als Seite direkt darin), für ihr Cover und einen Link zurück; `nil`, wenn es keine gibt |
| `Chapters text` | die Kapitel einer Aufnahme aus einem Text mit einem je Zeile, Beginn und Titel (`12:34 Das Interview`), in der Reihenfolge ihres Beginns: `.Start` (Sekunden), `.Time` (`12:34`), `.Title`; eine Zeile ohne Zeit fällt weg |

## Suche

Jede Site kann eine eigene Suche haben: eine Seite vom Typ `search` (in der Oberfläche „Suchseite“) irgendwo in der
Site, etwa `/suche.yaml`. Sobald es sie gibt, zeigt jede Seite in ihrem Kopf ein Suchfeld (die mitgelieferten Themes in
ihrer Kopfzeile; ein eigenes Theme schreibt dort `{{.Env.SearchForm}}`), und die Suchseite zeigt, was eine Suchanfrage
findet: ihre Seiten und die Dokumente, die sie als Dateien anbietet (PDF, Word, PowerPoint, OpenDocument). Nichts zu
installieren: Der Index gehört zu Camus.

* **Was sie findet.** Titel, Beschreibung, Schlagwörter und Autor jeder Seite und ihren Fließtext: die Felder der Arten
  text, textarea und blocks ihres Typs und ihrer Inhaltselemente (auch in Spalten), ohne ihre Auszeichnungen; nicht ihre
  geerbten Bereiche, die andere Seiten genauso zeigen. Der Titel wiegt am meisten, dann die Schlagwörter, die
  Beschreibung, der Text (BM25F). Jedes Wort einer Anfrage muss in einer Seite stehen; wo keine Seite alle enthält,
  kommen die mit einigen davon, und die Seite sagt das.
* **Wie sie findet.** Wörter in ihren Formen („Konzerte“ findet „Konzert“, „running“ „run“: der Snowball-Stemmer der
  Sprache der Seite, 20 Sprachen), ohne Akzente und Umlaute („zauberflote“ findet „Zauberflöte“, „Strasse“ „Straße“),
  Wortanfänge („versam“ findet „Versammlung“, ab drei Buchstaben), Enden zusammengesetzter Wörter („Versammlung“ findet
  „Mitgliederversammlung“, ab vier) und mit Tippfehlern: einem in einem Wort mit vier bis sieben Buchstaben, zweien ab
  acht. Wörter wie „der“, „und“, „the“ fallen aus einer Anfrage heraus. Die Suchseite einer Sprache findet die Seiten in
  dieser Sprache (eine Übersetzung der Suchseite, siehe [*Inhalte in mehreren
  Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)).
* **Phrasen.** Wörter in Anführungszeichen (`"…"`, `„…“`, `«…»`) müssen nacheinander stehen, in dieser Reihenfolge und
  in einem Feld (dem Titel, dem Text), etwa `„Ordentliche Mitgliederversammlung“`: jedes in seinen Formen, aber nicht
  als Anfang oder Ende eines anderen Worts und ohne Tippfehler. Wörter wie „der“ zählen in einer Phrase mit. Ein noch
  nicht geschlossenes Anführungszeichen zählt als Wörter (sie werden gerade getippt); eine Anfrage kann Phrasen und
  daneben Wörter enthalten. Eine Anfrage zählt höchstens zehn Wörter und zehn Phrasen, jede einmal, aus ihren ersten
  1000 Zeichen.
* **Synonyme.** Die Wörter, die die Suche einer Site füreinander nimmt: eine Liste von Regeln je Sprache der Site, die
  festlegt, wer die Site veröffentlicht, unter **Suchen** → **Synonyme**. `Auto, PKW, Wagen` in einer Zeile lässt jedes
  die anderen finden; `Obst => Apfel, Birne` lässt die Wörter links von `=>` die rechts davon finden, nicht umgekehrt;
  eine Zeile, die mit `#` beginnt, ist eine Anmerkung. Wörter dürfen zusammengehören (`NYC, New York`): Sie zählen dort,
  wo sie nacheinander stehen. Ein Wort einer Anfrage findet seine Synonyme in ihren Formen, nicht ihre Anfänge und nicht
  mit Tippfehlern; eine Seite mit dem Wort selbst kommt etwas vor einer mit einem Synonym (ein Synonym zählt 0,9). Ein
  Wort einer Regel fällt nie als eines wie „der“ heraus (`US, USA`); in Anführungszeichen wird ein Wort genommen, wie es
  geschrieben ist, ohne seine Synonyme. Die Regeln liegen in den Einstellungen der Site (`fields.synonyms` von
  `_site.yaml`, je Sprache eine Liste von Zeilen): Die Live-Site verwendet sie, sobald diese veröffentlicht sind, die
  Vorschau der Suchseite sofort. Höchstens 1000 Regeln je Sprache und fünf zusammengehörige Wörter; eine Zeile, die
  keine Regel ist, wird beim Speichern abgelehnt und mit ihrer Nummer genannt
  (`GET`/`PUT /_camus/api/sites/{site}/synonyms`, zum Ändern die Rolle `publisher` der Site). Unter **Nichts gefunden**
  der Statistik beginnt **Synonyme …** eine Regel mit der Anfrage. Die Suche der Redaktionsoberfläche nimmt die Wörter,
  wie sie geschrieben sind.
* **Dokumente.** Die Dateien einer Site, deren Text sie liest, findet sie wie ihre Seiten, jede unter ihrer Adresse: PDF
  (`.pdf`), Word (`.docx`), PowerPoint (`.pptx`) und OpenDocument (`.odt`, `.odp`), nach ihrem Titel und ihrem Text. Von
  Word die Absätze, Fuß- und Endnoten; von PowerPoint die Folien in ihrer Reihenfolge; nicht die Kopf- und Fußzeilen,
  die Kommentare oder die Notizen eines Vortragenden. Ihr Titel ist der, den ihre Angaben ihnen geben (das Feld `title`,
  **Titel** in der Medienansicht, in jeder Sprache der Site), sonst der Name der Datei; ein Treffer nennt sein Format
  (`PDF`, `DOCX`). Eine Datei im Ordner einer Sprache wird in dieser Sprache gefunden; eine außerhalb davon, in einer
  Site mit mehreren Sprachen, in jeder. Eine Datei, deren Rechte ablaufen (`expires`), wird ab dem Tag danach nicht mehr
  gefunden, eine Datei, die ein Besucher nicht öffnen darf (in einem geschützten Ordner), von ihm nicht; versteckte
  Dateien, die Dateien der Bibliothek und die, die der Server nicht ausliefert (`media.extensions`), gar nicht. Ein PDF
  ohne Text (ein Scan), eine Datei über 64 MB und eine, die sich nicht lesen lässt, werden nur nach ihrem Titel
  gefunden; von einem langen Text zählen die ersten 256 KB, und von einer Datei, deren Lesen länger als fünf Sekunden
  dauert, was bis dahin gelesen ist; der Leser für PDF folgt keinem Kreis, den eine Datei zieht, und verlangt nicht mehr
  Speicher, als er darf. Lesen dauert (ein großes PDF etwa eine Sekunde, beim Veröffentlichen), darum wird eine Datei
  einmal gelesen: Ein Veröffentlichen übernimmt den Text der Dateien, die gleich geblieben sind, aus dem Release davor
  (nach ihrem SHA-256), und der Redaktionsserver merkt sich, was er gelesen hat (bis zu 64 MB Text).
* **Was sie auslässt.** Versteckte Dateien und Ordner, Weiterleitungen, Suchseiten, Seiten mit `meta.noindex` („Vor
  Suchmaschinen verbergen“) und die Seiten, die ein Besucher nicht sehen darf (siehe *Geschützte Seiten*): nicht ihren
  Titel, nicht ihren Text, nicht ihre Zahl. Wer angemeldet ist, findet die geschützten Seiten, die er sehen darf. Darum
  kommt eine Antwort auf eine Anfrage (`?q=`) nie aus dem Cache und geht mit `Cache-Control: private, no-store` hinaus.
* **Mit dem Release.** Ein Veröffentlichen liest die Seiten jeder Site, die sich seit dem Release davor geändert hat
  (nach den Bildvarianten, siehe *Veröffentlichen im Hintergrund* unter
  [*Bildvarianten*](CONCEPTS.de.md#bildvarianten)), und legt ihre Wörter im Release ab, in einem eigenen Baum neben dem
  Inhalt und den Varianten (`search`, je Site ein Blob unter `/<site>`); eine Site ohne Änderungen behält die des
  Releases davor. Ein Live-Server baut den Index einer Site daraus im Speicher, wenn er zum ersten Mal gefragt wird
  (eine Site mit tausend Seiten braucht wenige MB): Die Suche findet, was das Release enthält, und ein Rollback nimmt
  die Suche mit zurück. Der Redaktionsserver durchsucht den Arbeitsstand, wie er gespeichert ist (neu gebaut, wenn sich
  etwas geändert hat, geprüft höchstens alle zwei Sekunden), der Audit-Server das Release, das er zeigt.
* **Neu lesen.** Eine Site ohne Änderungen behält die Wörter des Releases davor nur, wenn dieselbe Camus-Version sie
  gelesen hat (ein Release nennt sie, `search_version`): Nach einem Update liest das nächste Veröffentlichen jede Site
  neu, denn eine neue Version kann eine Seite anders lesen (wo sich nichts geändert hat, **Neu veröffentlichen …** unter
  **Änderungen**). Über seinen Ansichten sagt **Suchen**, wie es um die Suche der Live-Sites steht: zu welchem Release
  sie gehört, dass sie fehlt (das Live-Release entstand, bevor es die Suche gab: Besucher finden nichts) oder dass eine
  andere Version sie gelesen hat. **Suche neu aufbauen** (Rolle `publisher`) liest jede Site in jedem Fall neu und lässt
  den Arbeitsstand außen vor: Ein Release mit dem, was live ist, darauf aufgebaut, geht live, sobald es vorbereitet ist,
  im Verlauf „Suche neu aufgebaut“. Es braucht keine Freigabe, denn sein Inhalt ist schon live
  (`POST /_camus/api/search/rebuild`; `GET /_camus/api/search/live` sagt, wie es steht).
* **Die Suchseite.** Ihre Felder: eine Einleitung, die Treffer pro Seite (`per_page`, 10, höchstens 50) und der Text,
  wenn nichts gefunden wird (sonst der des Themes). `/suche?q=konzert&page=2` ist die zweite Seite der Treffer. Sie
  steht nie in der Sitemap oder in der Suche.
* **Beim Tippen.** Ab dem zweiten Buchstaben zeigt das Feld darunter die besten Seiten, die gefundenen Wörter markiert:
  `/suche.json?q=…&limit=…` (5, höchstens 20) antwortet mit Titel, Textstelle und Adresse (`X-Robots-Tag: noindex`), das
  Skript `/suche.js` (auch von der Suchseite ausgeliefert, wenige KB, keine Bibliothek) zeigt sie; die Pfeiltasten
  wählen, Enter öffnet, Escape schließt. Ohne JavaScript öffnet das Formular die Suchseite. Ein Theme gestaltet die
  Liste um (`.search-suggest`) oder baut ein eigenes Formular aus `{{.Env.SearchPage}}`, `{{.Env.SearchSuggest}}` und
  `{{.Env.SearchQuery}}`. Seine Suchseite zeigt `{{.Env.Search}}` (`Query`, `Total`, `Partial`, `Available`, `Hits` mit
  `URL`, `Title`, `Snippet` (die gefundenen Wörter in `<mark>`), `Date`, `Type`, `Format` (eines Dokuments: `PDF`,
  `DOCX`; leer für eine Seite), und `Page`, `Pages`, `Prev`, `Next`); ein Theme ohne eigene Ansicht `search.full.gohtml`
  zeigt die des eingebauten Themes. Auch die Vorschläge nennen das Format eines Dokuments (`format` im JSON).
* **In der Redaktionsoberfläche.** **Suchen** in der Leiste findet die Seiten aller Sites oder einer, wie sie
  gespeichert sind, auch die, die die Suche einer Site auslässt („Nicht in der Suche der Site“), und öffnet sie im
  Editor; ein Dokument öffnet sie in der Medienansicht, sein Format daneben
  (`GET /_camus/api/search?q=…&site=…&offset=…&limit=…`, Rolle `editor`).
* **Was Besucher suchen.** Mit `search.statistics.dir` zählen die Live-Server die Suchen je Tag, Site und Anfrage: wie
  oft, und wie oft nichts gefunden wurde (ein Tag der Zeitzone der Site, wie bei der *Besucherstatistik*). Über den
  Besucher wird nichts festgehalten, keine Adresse, keine Uhrzeit, kein Browser; eine Anfrage, die wie eine
  E-Mail-Adresse oder eine Nummer aussieht (fünf Ziffern oder mehr, eine Telefonnummer, eine IBAN), wird ohne ihre
  Wörter gezählt, ebenso eine weitere, sobald ein Tag einer Site 10.000 verschiedene Anfragen hat, damit ein Client, der
  immer wieder etwas Neues sucht, keinen Speicher füllt. Eine Seite der Treffer nach der ersten und die Vorschläge beim
  Tippen zählen nicht. Jede Replik schreibt jede Minute eine eigene Datei (`<dir>/<tag>/<hostname>.json`), so dass alle
  das Verzeichnis teilen können (ein Volume `ReadWriteMany` in Kubernetes, siehe `deploy/k8s`, oder ein Bucket, siehe
  [*Objektspeicher (S3, Azure Blob Storage, Google Cloud
  Storage)*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage)), und entfernt die Tage, die
  älter als `keep_days` sind. Der Redaktionsserver liest es: **Suchen** → **Was Besucher suchen** zeigt die häufigsten
  Anfragen und die, die nichts fanden, für 7, 30 oder 90 Tage, jede ein Link zu dem, was die Seiten jetzt dazu sagen,
  und eine, die nichts fand, zum Beginn einer Regel der Synonyme (`GET /_camus/api/search/statistics?days=…&site=…`).

```yaml
# camus.yaml der Live- und des Redaktionsservers
search:
  statistics:
    dir: /data/search-statistics   # die Live-Server schreiben, der Redaktionsserver liest; ohne wird nichts gezählt
    keep_days: 90                  # der Standard
```

Die Metriken `camus.search.requests` und `camus.search.duration` zählen jede Suche (siehe [*Metriken und
Traces*](OPERATIONS.de.md#metriken-und-traces-opentelemetry)).

## Besucherstatistik

Wie die Live-Sites besucht werden, für ihre Redaktion: Die Live-Server zählen es, die Redaktionsoberfläche zeigt es
unter **Statistik** (in der Leiste, für jeden Redakteur) und im Editor einer Seite („In den letzten 30 Tagen 12-mal
aufgerufen“, ein Link zu ihren Aufrufen und Besuchern Tag für Tag). Camus setzt dafür kein Cookie und fragt keinen
fremden Dienst, fügt den Seiten kein Skript hinzu, außer eine Site will ihres (siehe *Das Skript der Statistik* unten),
und es hält nichts fest, was auf eine Person zeigt:

* **Seitenaufrufe**: ein `GET` einer Seite in ihrer vollen Ansicht (nicht ihr `.json`, `.ics` oder `.rss`), das die
  Seite beantwortet hat (`200`, oder `304` für eine, die der Browser schon hatte), von einem Browser. Programme
  (Crawler, Linkvorschauen, Monitore, Health-Checks: am User-Agent erkannt wie im Access-Log, siehe
  [*Log*](OPERATIONS.de.md#log)) und was ein Browser vorab holt, falls es angeklickt wird (`Sec-Purpose: prefetch`),
  zählen nicht, ebenso wenig Weiterleitungen, eine geschützte Seite, die jemandem ohne Anmeldung gezeigt wird, und
  alles, was der Redaktionsserver zeigt.
* **Programme, die sich als Browser ausgeben**: viele Programme, die Seiten abrufen, schicken den User-Agent eines
  Browsers, aber nicht die Header, die ein Browser schickt, wenn jemand eine Adresse öffnet. Ein Aufruf (und eine
  geöffnete Datei, eine Adresse, die es nicht gibt) zählt nur mit `Accept-Language`, das jeder Browser schickt, und, wo
  der Browser es schickt, mit `Sec-Fetch-Mode: navigate` (nicht `cors` oder `no-cors` wie für ein Skript oder ein Bild):
  Chrome ab Version 76 (und Edge, Opera, Samsung Internet und die anderen, die darauf aufbauen) und Firefox ab 90
  schicken es über HTTPS, an diesen Server oder an den Proxy davor (`X-Forwarded-Proto: https`); nicht über einfaches
  HTTP, und Safari und die Browser von iOS müssen es nicht schicken. Die ausgelassenen Anfragen zählt die Metrik
  `camus.analytics.posing` (siehe [*Metriken und Traces*](OPERATIONS.de.md#metriken-und-traces-opentelemetry)). Ein
  Proxy oder CDN vor den Live-Servern muss deshalb `User-Agent`, `Referer`, `Accept-Language` und die Header
  `Sec-Fetch-*` und `Sec-Purpose` weitergeben (bei CloudFront: eine Origin Request Policy, die sie weiterleitet, nicht
  nur `User-Agent` und `Referer`); einer, der sie weglässt, lässt jeden Aufruf wie den eines Programms aussehen: die
  Aufrufe fallen, und `camus.analytics.posing` steigt.
* **Besucher**: je Tag und Site, geschätzt aus einem Hash der Adresse des Clients, seines User-Agents und der Site mit
  einem Salz des Tages. Die Live-Server teilen das Salz (`salts/<tag>` im Verzeichnis, `salts/<tag>.<zeitzone>` für eine
  Site außerhalb von UTC, etwa `salts/2026-11-30.Europe.Berlin`) und löschen es, sobald der Tag in dieser Zeitzone
  vorbei ist: Von da an kann niemand mehr sagen, wessen ein Hash war, auch nicht, wer die Dateien hat. Nicht einmal die
  Hashes werden aufbewahrt: Sie gehen in eine Skizze (HyperLogLog, 4096 Register, bei vielen Besuchern etwa 1,6 %
  daneben, bei wenigen genau), die sagt, wie viele verschiedene es waren, nicht welche. Wer an drei Tagen kommt, zählt
  an jedem davon; ein Bericht über mehrere Tage zählt sie zusammen. Jede Seite hat ebenfalls eine solche Skizze (ihre
  Besucher), und jedes Ereignis auch; eine Skizze weniger Besucher behält nur die Register, die sie erreicht haben, je
  ein paar Bytes. Hinter einem Proxy ist die Adresse die, die er in `X-Forwarded-For` nennt (mit `trust_forwarded_host`
  und `trusted_proxies`, wie für die Anmeldung); sonst teilen alle Besucher die Adresse des Proxys, und nur der
  User-Agent unterscheidet sie.
* **Besuche**: Ein Besuch beginnt mit einem Aufruf, der nicht von einer Seite der Site kam (kein Referrer, der einer
  anderen Site, ein Link in einer E-Mail), und geht weiter mit den Aufrufen, die von einer kamen: Ihr Referrer nennt die
  Seite, von der der Besucher weiterging (auf den Hosts einer weiteren Sprache, siehe [*Sites*](SETUP.de.md#sites), die
  Seite im Ordner der Sprache). Die Seiten, mit denen Besuche begannen, sind die *Einstiege*; die Aufrufe einer Seite
  abzüglich der Aufrufe, deren Referrer sie war, sind die Besuche, die dort endeten (*Ausstiege*; eine Seite, die in
  zwei Tabs verlassen wird, zählt einmal). Die *Absprungrate* ist der Anteil der Besucher eines Tages, die von keiner
  Seite zu einer weiteren gegangen sind (eine zweite Skizze, die der Besucher, die es taten); die einer Einstiegsseite
  der Anteil der Besucher, die dort auf die Site kamen und zu keiner weiteren Seite gingen (zwei weitere Skizzen je
  Seite, die der Besucher, die dort einstiegen, und die derer, die von ihr weitergingen). Für nichts davon wird von
  einem Besucher zwischen zwei Aufrufen etwas festgehalten, deshalb stimmt es auch, wenn seine Aufrufe verschiedene
  Repliken erreichen. Wie lange ein ganzer Besuch dauerte, ist nicht bekannt. Eine Seite mit einem Formular für Besucher
  (eine Abo-Seite, eine Kontoseite) nennt als Referrer ihrer Links nur den Host der Site
  (`Referrer-Policy: strict-origin`, damit der Schlüssel eines Links aus einer E-Mail in ihrer Adresse bleibt): Ein
  Besuch, der dort weitergeht, geht von der Startseite weiter.
* **Zeit auf einer Seite**: geschätzt aus dem Abstand zwischen einem Aufruf und dem nächsten Aufruf desselben Besuchers,
  der von dieser Seite kam. Dafür hält ein Live-Server den Hash eines Besuchers mit der Seite, die er zuletzt bekam, und
  wann, nur im Speicher (nie geschrieben), höchstens 30 Minuten lang und für höchstens 100.000 Besucher zugleich; ein
  neuer Tag mit seinem neuen Salz leert ihn. Ein Abstand von mehr als 30 Minuten nennt keine Zeit, ebenso wenig die
  Seite, mit der ein Besuch endet (ihr folgt nichts), und ein Aufruf, der eine andere Replik erreicht als der davor: Mit
  mehreren Repliken nennen weniger Aufrufe eine Zeit, aber die, die es tun, sind nicht verzerrt. **Statistik** zeigt den
  Schnitt der Aufrufe, die eine nannten, der Site und jeder Seite. Mit dem Skript der Site zählt stattdessen die im
  Browser gemessene Zeit.
* **Ereignisse**: eine Datei der Site (etwa ein PDF), die ein Besucher über einen Link geöffnet oder gespeichert hat
  (`Sec-Fetch-Dest: document` oder ein Link mit `download`; von einem Browser, der es nicht sagt, jede Datei außer
  Bildern, Styles, Skripten und Schriften), ganz ausgeliefert: kein Bild, das eine Seite zeigt, kein Video, das sie
  abspielt, kein Frame, keine Variante eines Bildes und kein Teil einer Datei nach ihrem Anfang. Und die Formulare der
  Besucher, die angenommen wurden: ein Abo, eine Registrierung, eine Anmeldung (siehe *Besucherkonten* und
  *E-Mail-Abos*), mit der Seite, an die sie geschickt wurden.
* **Woher sie kamen**: der Host der Seite, deren Link sie gefolgt sind (ohne `www.`, und keiner der eigenen Hosts der
  Site), oder die `utm_source` der Adresse; ihre `utm_campaign` ist die Kampagne. Sonst wird nichts vom Referrer oder
  von der Query festgehalten, und eine Quelle oder Kampagne, die wie eine E-Mail-Adresse oder eine Nummer aussieht, wird
  nicht gezählt.
* **Geräte**: Desktop, Smartphone oder Tablet, am User-Agent erkannt, der nicht festgehalten wird (ein iPad, das die
  Seiten für einen Desktop anfordert, gibt sich als Mac aus und zählt als einer).
* **Adressen, die es nicht gibt**: was die Seite der Site für nicht gefundene Adressen bekam (siehe *Suchmaschinen*):
  ein Link zum Korrigieren, eine Weiterleitung zum Einrichten. Wer die Site bearbeitet, legt sie in ihrer Zeile an
  (**Weiterleiten …**, **Entfernt (410)**, siehe *Suchmaschinen*); die Oberfläche markiert eine Adresse, die inzwischen
  eine Seite hat.

Ein Tag einer Site behält höchstens 10.000 Seiten, 1.000 Ereignisse, 500 Adressen, 500 Quellen und 200 Kampagnen; was
danach kommt, wird ohne seinen Namen gezählt. Ein Tag ist einer der Zeitzone der Site (`timezone` in ihrer Definition,
ohne sie UTC), gleich, was die Uhr des Servers sagt: Eine Site in `Europe/Berlin` zählt ab Mitternacht in Berlin an
einem neuen Tag, und ein Bericht endet mit dem Heute seiner Site (einer aller Sites mit dem spätesten Heute unter
ihnen). Jeder Live-Server hält die Zahlen der Tage im Speicher (bis zu drei zugleich: Um Mitternacht in Berlin ist in
New York noch der Tag davor) und schreibt sie jede Minute und beim Beenden (`<dir>/<tag>/<hostname>.json`; nach einem
Neustart macht er dort weiter), so dass alle das Verzeichnis teilen können (ein Volume `ReadWriteMany` in Kubernetes,
siehe `deploy/k8s`, oder ein Bucket, siehe [*Objektspeicher (S3, Azure Blob Storage, Google Cloud
Storage)*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage)); sie löschen die Tage, die älter
als `keep_days` sind. Der Redaktionsserver liest die Dateien aller Repliken und behält, was er gelesen hat, bis sich
eine Datei ändert: **Statistik** zeigt die Seitenaufrufe, die Besuche, die Besucher und die Absprungrate von 7, 30 oder
90 Tagen, aller Sites oder einer, Tag für Tag, die Ziele, die am häufigsten aufgerufenen Seiten mit ihren Besuchern
(jede ein Link zum Editor), die, mit denen Besuche begannen und endeten, die geöffneten Dateien und die gesendeten
Formulare, die Quellen und Kampagnen, die Geräte und die Adressen, die es nicht gibt
(`GET /_camus/api/analytics?days=…&site=…`, Rolle `editor`; mit `&path=` die Datei einer Seite, ihre Aufrufe und
Besucher Tag für Tag). Jede dieser Listen lässt sich ganz als CSV herunterladen, nicht nur die gezeigten Zeilen
(`&format=csv&list=`: `days`, `pages`, `entries`, `exits`, `events`, `goals`, `not_found`, `sources`, `campaigns`,
`devices` oder `sites`): UTF-8 mit einer Byte-Order-Mark, damit Tabellenprogramme sie richtig lesen, die Überschriften
auf Englisch, und vor einer Zelle, die wie eine Formel beginnt (`=`, `+`, `-`, `@`), ein Apostroph, denn die Kampagne
einer Adresse kann alles sein.

**Ziele** sind, was die Besucher einer Site tun sollen: eine Seite aufrufen (die nach einem Kauf), eine Datei öffnen,
abonnieren, ein Formular senden, einen Kommentar schreiben, sich registrieren, sich anmelden. Sie gehören zur Definition
der Site (siehe [*Sites*](SETUP.de.md#sites)), und wer die Site veröffentlicht, legt sie unter **Statistik** fest
(`PUT /_camus/api/analytics/goals?site=…`):

```yaml
# site-store/kulturkreis.yaml
goals:
  - {name: Tickets, page: /tickets/danke}               # eine Seite
  - {name: Veranstaltungen, page: /programm/*}          # jede Seite unter /programm
  - {name: Programmheft, event: download, path: /media/programm/*}
  - {name: Newsletter, event: subscribe}                # auf jeder Abo-Seite (event: download, subscribe, form, comment, register, sign-in)
  - {name: Shop, event: outbound, path: shop.example.org}  # einem Link zu einer anderen Site gefolgt, mit dem Skript (siehe unten)
```

Ein Ziel zählt die Besucher, die an einem Tag eine seiner Seiten oder eines seiner Ereignisse erreicht haben (jeden
einmal: ihre Skizzen werden vereinigt), und wie oft es erreicht wurde; seine Konversionsrate ist der Anteil an den
Besuchern der Site. Nur der Redaktionsserver liest die Ziele, aus dem, was die Live-Server ohnehin gezählt haben: Ein
neues Ziel zählt auch die Tage davor. Ein Link zu einer anderen Site wird mit ihrem Host benannt, der jeden Link dorthin
nimmt, oder mit Host und Pfad (`example.org/tickets/*`), ohne Schema und `www.`.

```yaml
# camus.yaml der Live- und des Redaktionsservers
analytics:
  dir: /data/analytics   # die Live-Server schreiben, der Redaktionsserver liest; ohne wird nichts gezählt
  keep_days: 90          # der Standard
```

**Das Skript der Statistik** ist standardmäßig aus. Wer eine Site veröffentlicht, stellt es unter **Statistik** ein
(`PUT /_camus/api/analytics/script?site=…`, `analytics_script` in der Definition der Site), auf eine von drei Arten, und
es geht mit der nächsten Veröffentlichung der Site live:

* `consent`: Das Skript fragt jeden Besucher zuerst, am Fuß der Seite, und misst erst nach einem Ja (siehe
  *Einwilligung* unten);
* `tool`: Ein Consent-Tool der Site fragt und teilt dem Skript die Antwort mit;
* `always`: Es misst, ohne zu fragen.

Die Live-Server setzen dann `<script src="/-/analytics.js?v=…" data-path="…" defer>` vor das `</head>` jeder Seite
in ihrer vollen Ansicht (bevor das ETag aus der Seite gebildet wird, damit ein Browser sie neu anfragt), wo es fragt,
mit den Worten der Frage als Data-Attributen; und das Skript meldet ihnen mit `navigator.sendBeacon` an
`POST /-/analytics`:

* wie lange die Seite zu sehen war (nicht hinter einem anderen Tab, nicht in einem minimierten Fenster), jedes Mal, wenn
  sie verdeckt wird; das erste Mal zählt als Aufruf mit einer Zeit. Diese Zeit zählt statt der aus dem nächsten Aufruf
  geschätzten, für die Seite und für die Site, und auch die Seite, mit der ein Besuch endet, nennt sie; eine Seite zählt
  je Mal höchstens 30 Minuten.
* die Links zu anderen Sites, denen von ihr aus gefolgt wurde (ein Klick, die mittlere Taste, die Tastatur), mit Host
  und Pfad, ohne `www.`, Query und Fragment: Ereignisse `outbound` (**Links zu anderen Sites** unter **Statistik**), die
  ein Ziel nennen kann.

Das Skript setzt kein Cookie; wo es fragt, hält es die Antwort im Browser fest, sonst nichts. Ein Browser mit Global
Privacy Control (`navigator.globalPrivacyControl`, `Sec-GPC: 1`) wird nicht gefragt und sendet nichts, und der Server
nimmt nichts von ihm an. Der Server nimmt das Gemeldete nur für eine Site mit Skript an, von einem Browser (keinem
Programm), mit einem `Origin` der Site und für eine Seite, von der er an dem Tag einen Aufruf gezählt hat: Jeder kann
alles senden, aber daraus wird keine eigene Seite. Mit mehreren Repliken nennt eine Seite, die an dem Tag nicht bei der
Replik aufgerufen wurde, die das Gemeldete bekommt, dort keine Zeit.

### Einwilligung

Ob die Besucher dem Skript vorher zustimmen müssen, hat zu beurteilen, wer die Site betreibt. In der EU gilt ein Skript,
das den Browser etwas senden lässt, als Zugriff auf das Endgerät des Besuchers (EDPB-Leitlinien 2/2023 zum technischen
Anwendungsbereich von Art. 5 Abs. 3 der ePrivacy-Richtlinie), und in Deutschland verlangt § 25 TDDDG dafür eine
Einwilligung, wenn es für den Dienst, den der Besucher wollte, nicht unbedingt erforderlich ist, und das ist eine
Statistik kaum. Das Zählen ohne Skript liest nichts vom Endgerät und geht so oder so weiter.

Mit `consent` fragt das Skript am Fuß jeder Seite, in der Sprache der Seite, bis der Besucher antwortet: eine Leiste
über dem unteren Rand des Fensters, nicht über der Seite, mit **Zustimmen** und **Ablehnen** gleichrangig und einem Link
zur Datenschutzseite der Site. Vor dem Ja misst und sendet es nichts; ab dem Ja misst es die Seite von da an. Die
Antwort, Ja oder Nein, bleibt ein Jahr im Browser (`localStorage`, `camus-analytics-consent`, auf jedem Host der Site
für sich), dann fragt das Skript erneut; nach einem Nein fragt es nicht von selbst wieder. Ein Link auf `#camus-consent`
in einer Seite (in Markdown `[Statistik](#camus-consent)`, etwa auf der Datenschutzseite) oder ein Element des Themes
mit `data-camus-consent` zeigt die Frage wieder, die bisherige Antwort gedrückt, ebenso eine Seite, die mit
`#camus-consent` geöffnet wird. Ein Browser, der für die Site nichts festhält, wird auf jeder Seite gefragt.

Was die Frage sagt, wird unter **Statistik** für jede Sprache der Site eingestellt (`analytics_consent`): die
Datenschutzseite, auf die sie verlinkt (`/datenschutz` oder `/datenschutz#statistik`; eine Sprache ohne eigene verlinkt
die der Standardsprache, auf den Hosts, die sie ausliefern), und, wenn die Site will, eine Frage in eigenen Worten
(höchstens 500 Zeichen). Ohne fragt es „Dürfen wir messen, wie lange Sie unsere Seiten ansehen und welchen Links zu
anderen Websites Sie folgen? Nichts davon macht Sie erkennbar.“ und hat keinen Link. Die Frage von Camus, die Knöpfe,
der Link und der Name der Leiste für Screenreader kommen aus `site.yaml` der Sprachpakete, auf Englisch, wo ein Paket
keine hat.

```yaml
analytics_script: consent
analytics_consent:
  de: {privacy: /datenschutz#statistik}
  en: {privacy: /en/privacy#statistics, question: "May we measure how long our pages are read?"}
```

Die Leiste übernimmt die Schrift der Seite und ihre Farben (`Canvas`, `CanvasText`: hell oder dunkel nach dem
`color-scheme` des Themes). Ein Theme ändert sie mit `--camus-consent-background`, `--camus-consent-color`,
`--camus-consent-border` und `--camus-consent-button` oder mit eigenen Regeln für `.camus-consent`,
`.camus-consent-question` und `.camus-consent-answers` (die des Skripts wiegen nichts: `:where()`). Das Skript bringt
sie als konstruiertes Stylesheet, das eine Content-Security-Policy ohne `'unsafe-inline'` durchlässt.

Mit `tool` fragt ein Consent-Tool der Site (Usercentrics, Cookiebot, Klaro, Borlabs …), wie für den Rest der Site, und
teilt dem Skript auf jeder Seite die Antwort mit; bis es ein Ja hört, misst das Skript nichts, und es hält selbst nichts
fest:

```js
window.camusAnalyticsConsent = true;   // bevor das Skript läuft (es wird mit defer geladen)
window.CamusAnalytics?.consent(true);  // danach; false nimmt das Ja zurück
```

`CamusAnalytics.consent` gibt es auch unter Global Privacy Control, und dann ändert es nichts. Camus führt kein
Verzeichnis, wer wann zugestimmt hat: Die Antwort bleibt im Browser des Besuchers, und der Server erfährt nur, was das
Skript nach einem Ja sendet. Ob die Site eine Einwilligung nachweisen können muss (Art. 7 Abs. 1 DSGVO) und wie, hat zu
beurteilen, wer sie betreibt; Consent-Tools führen solche Verzeichnisse, ein Grund für `tool`.

Was ein CDN oder ein Cache vor Camus beantwortet, erreicht die Live-Server nie und wird nicht gezählt. Die Besuche, die
Besucher, die Ereignisse und die Ziele sind auch Metriken, die das Dashboard *Camus visitors* in Grafana zeigt (siehe
[*Besucher in Grafana*](OPERATIONS.de.md#besucher-in-grafana)).

## Suchmaschinen

Was Camus tut, damit Suchmaschinen jede Seite einmal finden, lesen, worum es geht, und auslassen, was draußen bleiben
soll. Das meiste braucht die öffentliche Adresse der Site, `base_url` in ihrer Definition (siehe
[*Sites*](SETUP.de.md#sites)): Eine Sitemap, eine kanonische Adresse und das Bild eines geteilten Links sind absolute
Adressen.

* **Eine Adresse je Seite.** `/posts/`, `/posts.html` und `/posts/index` führen dauerhaft (301) zu `/posts`,
  `/posts/index.json` zu `/posts.json` (das JSON der Startseite bleibt `/index.json`), eine Datei mit Schrägstrich am
  Ende zur Datei; die Query kommt mit, und eine Vorschau behält ihr Präfix. Das geschieht nach der Prüfung von `access`
  und dem Blocker, eine Weiterleitung verrät also nie, dass es eine Seite gibt, die der Besucher nicht sehen darf. Nur
  bei `GET` und `HEAD`.
* **Ein Host je Site.** Mit `base_url` schickt der Live-Server jeden anderen Host der Site (`www.…`, eine Subdomain
  einer Wildcard, jede Adresse der Standard-Site) zum Host der `base_url`, mit Pfad und Query (301). Es zählt nur der
  Host, nie das Schema: `http` → `https` ist Sache des Proxys davor, und hier verglichen würde es Anfragen hinter einem
  Proxy, der kein `X-Forwarded-Proto` sagt, im Kreis schicken. Der Host der `base_url` muss zur Site selbst führen, als
  einer ihrer Hosts oder als Host, den die Standard-Site nimmt; sonst bleibt `base_url` außen vor und wird als Problem
  genannt (siehe die Prüfungen unter „Sites“). **Hinter einem CDN oder Proxy** muss er den Host des Besuchers
  weitergeben (`Host`, oder `X-Forwarded-Host` mit `trust_forwarded_host`): Ein Proxy, der mit einem eigenen Host fragt,
  wird immer wieder zur `base_url` geschickt. Redaktions- und Audit-Server lassen den Host, wie er ist.
* **`/robots.txt`** lässt jeden Crawler alles lesen und nennt die Sitemap (mit `base_url`). Eine Site mit
  `block_ai_crawlers: true` in ihrer Definition (**Crawler von KI-Modellen aussperren** in ihrem Dialog unter **Sites**)
  bittet in einer eigenen Gruppe davor die Crawler, die Texte und Bilder zum Training von KI-Modellen sammeln, nichts
  zu lesen (`GPTBot`, `ClaudeBot`, `Google-Extended`, `CCBot` und andere, `render.AICrawlers`); Suchmaschinen und die
  Abrufe von Assistenten, die eine Seite öffnen, weil jemand nach ihr gefragt hat, lesen weiter. Es ist eine Bitte, die
  ein Crawler übergehen kann. Eine Site, die andere Regeln will, legt eine eigene Datei `robots.txt` in ihren Root
  (hochgeladen wie ein Medium); die wird dann ausgeliefert.
* **Weiterleitungen und was entfernt ist.** Eine Seite vom Typ `redirect` schickt weiter an `fields.target`, eine Seite
  der Site (`ref:/…`) oder eine Webadresse, mit `fields.status` 301, 302, 307 oder 308; mit 410 hat sie kein Ziel, und
  die Adresse antwortet mit der Seite der Site für nicht gefundene Adressen und dem Status `410 Gone`, den
  Suchmaschinen als dauerhaft entfernt nehmen. Mit `fields.below: true` gilt sie für jede Adresse darunter, die zu
  keiner eigenen Seite oder Datei führt: `/alt.yaml` mit dem Ziel `ref:/neu` schickt `/alt/a/b` nach `/neu/a/b`, mit
  der Query, oder antwortet dafür mit 410. Das Verschieben eines Ordners mit Weiterleitung lässt eine solche Seite an
  seiner alten Adresse (`POST /_camus/api/files/move`, `leave_redirect`), und die Statistik legt eine für eine nicht
  gefundene Adresse an (`POST /_camus/api/sites/{site}/redirects` mit `address`, `target`, `status` und `below`; Rolle
  `editor`, abgelehnt, wo an der Adresse schon eine Seite liegt). Ein 410 zählt nicht zu den Adressen, die es nicht
  gibt.
* **`/sitemap.xml`** ([sitemaps.org](https://www.sitemaps.org/protocol.html)) listet jede Seite, die anonyme Besucher
  sehen, unter ihrer Adresse, sortiert (dieselben Seiten ergeben dieselben Bytes). Außen vor bleiben versteckte Dateien
  und Ordner, Weiterleitungen, Seiten mit `meta.noindex`, Seiten, die ihr `access` (siehe *Geschützte Seiten*) oder der
  Blocker anonymen Besuchern verweigern, und eine Ordnerseite, die eine gleichnamige Seite verdeckt (`b/index.yaml`
  neben `b.yaml`). Ohne `base_url` gibt es keine (`404`). Sie wird wie eine Seite mit dem Release gecacht. Jede Adresse
  sagt, wann die Seite zuletzt geändert wurde (`lastmod`): seit wann sie so live ist. Das hält jede Aktivierung für jede
  Datei ihres Releases fest (`Activation.Times`, ein eigener Baum neben dem Release, neu geschrieben nur, wo sich ein
  Ordner geändert hat): die Zeit der Aktivierung für das, was gegenüber dem vorher live geschalteten Release neu oder
  geändert ist, sonst die dort festgehaltene Zeit. Es ist also die Zeit, zu der eine Änderung live ging, auch nach einer
  Freigabe oder zu einer geplanten Zeit, und ein Rollback ändert sie für das, was er ändert; die erste Aktivierung nach
  einem Update zählt jede Datei ab sich selbst. Der Redaktionsserver nennt, wann die Datei gespeichert wurde. Eine
  Sitemap enthält höchstens 50.000 Adressen; eine Site mit mehr macht `/sitemap.xml` zu einem **Sitemap-Index** ihrer
  Teile, `/sitemap-1.xml` bis höchstens `/sitemap-50.xml`, jeder mit der Zeit, zu der sich seine neueste Seite geändert
  hat.
* **Der Kopf einer Seite:** `{{.Env.Head .Model}}` im Layout eines Themes, nach dem `<title>`, schreibt die kanonische
  Adresse (`<link rel="canonical">`; auf einer Seite einer Liste nach der ersten mit `?page=N`, der Seite, die sie
  wirklich zeigt), die Beschreibung, `<meta name="robots" content="noindex">` für eine Seite, die darum bittet, die
  Adresse des Feeds einer Übersicht (siehe „Feeds und soziale Netzwerke“) und die Open-Graph-Tags geteilter Links:
  `og:type` (`article` für Artikel, sonst `website`), `og:site_name`, `og:title`, `og:description`, `og:url`, `og:image`
  mit `og:image:width`/`height` und `og:image:alt`, `article:published_time` (das Datum eines Artikels) und
  `twitter:card`. Zwei Optionen, `(dict "site_name" … "image" …)`: der Name der Site (Standard: `Env.SiteTitle`)
  und das Bild für eine Seite ohne eigenes. Das Bild ist `fields.image` der Seite als Variante von etwa 1280 Pixeln
  Breite, nur Rasterbilder (Dienste zeigen kein SVG), zugeschnitten auf die Form, die die Dienste zeigen (40:21, also
  1200 × 630), um seinen Fokuspunkt statt um ihre Mitte (ein Bild mit `whole: true` wird stattdessen ganz darin
  eingepasst, siehe `fit=contain`, und so auch eines im Hochformat ohne Fokuspunkt); 40:21 ist neben
  `media.variants.ratios` erlaubt, außer Zuschnitte sind abgeschaltet. Das Bild des Themes (etwa ein Logo) bleibt ganz.
  Jeder Wert wird maskiert. Alle mitgelieferten Themes rufen es auf (Aurora mit seinem `site_title` und Hero-Bild, Stage
  mit seinem `site_title` und Logo).
* **Strukturierte Daten (schema.org).** `Head` schreibt außerdem JSON-LD (`<script type="application/ld+json">`, mit
  `base_url`): unterhalb der Startseite den Pfad zur Seite (`BreadcrumbList`, die Seiten darüber, wie `Env.Ancestors`
  sie findet); für einen Artikel einen `Article` (Überschrift, Beschreibung, `datePublished` aus `meta.date`, `author`
  aus `meta.author`, das Bild wie bei `og:image`, aber ganz, den Herausgeber); auf der Startseite einer Sprache die Site
  (`WebSite`) und wer sie herausgibt (`Organization`: der Name der Site, ihre Adresse und mit der Option `"logo"` ihr
  Logo, auch SVG). Die Themes mit einer Logo-Einstellung reichen es weiter (`"logo" .Settings.logo`);
  `"structured_data" false` schaltet es für ein Theme ab, das eigenes schreibt. Eine Event-Seite fügt ihr `Event`
  (`Env.EventLD`) daneben an.
* **Metadaten:** Jede Seite hat zwei gemeinsame Meta-Felder (siehe Metadaten). `description` ist, was Suchergebnisse und
  geteilte Links zeigen; ohne sie springt die Kurzbeschreibung (`fields.teaser`) oder die Einleitung einer Übersicht
  (`fields.intro`) ein, auf etwa 160 Zeichen gekürzt. `noindex: true` hält die Seite erreichbar, aber aus Suchmaschinen
  heraus: der Header `X-Robots-Tag: noindex`, das Tag in ihrem Kopf, und die Sitemap und die Suche der Site (siehe
  „Suche“) lassen sie aus. Events und Event-Übersichten haben keinen Metadaten-Abschnitt; ein `meta.noindex` in ihrem
  YAML zählt trotzdem.
* **Bruchstücke:** Eine andere Ansicht einer Seite als die volle (`?view=teaser`, `?view=card`) geht mit
  `X-Robots-Tag: noindex` hinaus.
* **Sprachen:** Eine Seite mit Fassungen in anderen Sprachen nennt sie in ihrem Kopf (`hreflang`, die Standardsprache
  auch als `x-default`), und die Sitemap nennt sie bei ihrer Adresse (siehe [*Inhalte in mehreren
  Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)).
* **Die 404-Seite.** Ein Browser, der nach einer Adresse fragt, die es in der Site nicht gibt (`GET` oder `HEAD` mit
  `text/html` in `Accept`, kein `.json`, `.ics`, `.rss` oder `.js`, keine Theme-Datei), bekommt die 404-Seite der Site
  mit dem Status `404`, im Layout ihres Themes; was sonst fehlt (von einem Skript erfragt, ein Bild, ein `.json`),
  bleibt ein schlichtes `404`. Die Seite ist `_404.yaml` im Root der Site, eine versteckte Seite wie `_navigation.yaml`:
  Typ `page` oder ein anderer, den die Site hat, Text und Elemente frei, veröffentlicht wie jede Seite und nie unter
  einer eigenen Adresse ausgeliefert. Ohne sie zeigt Camus eine eingebaute („Seite nicht gefunden“, ein Satz und ein
  Link zur Startseite). In der Inhaltsliste hat der Root eine Zeile **404-Seite**: Bei einer Site ohne eigene steht dort
  *eingebaut*, und **Anpassen** macht aus der eingebauten `_404.yaml` und öffnet sie; die Vorschau des Formulars zeigt
  sie unter einer Adresse, die es in der Site nicht gibt, mit dem Entwurf. Die Seite ist für jede fehlende Adresse
  dieselbe und wird einmal je Release gecacht, nicht einmal je Adresse (Adressen kann sich jeder ohne Ende ausdenken):
  Ihre Templates sehen `.Env.NotFound` und den eigenen Pfad der Seite, nie den erfragten, und `Env.Head` lässt ihre
  kanonische Adresse weg. Eine `_404.yaml`, die keine Seite ist (etwa eine Weiterleitung), ergibt das schlichte `404`.
  Die Demo-Site `kulturkreis` hat eine eigene. Auf einer Site mit Suche markiert `{{.Env.SearchForm}}` sein Formular
  auf der 404-Seite (`data-search-address`), und das Skript der Suche trägt die Wörter der nicht gefundenen Adresse in
  das leere Feld ein (ihren letzten Teil mit einem Buchstaben darin, ohne Endung, Bindestriche als Leerzeichen): Der
  Browser kennt die Adresse, die Seite nicht. Das Theme Stage zeigt diese Suche unter dem Text der Seite statt in
  seinem Kopf.
* **Redaktions- und Audit-Server:** Jede Antwort (Seiten, Medien, die Oberfläche, die Anmeldung) trägt
  `X-Robots-Tag: noindex, nofollow`, und ihre `/robots.txt` weist jeden Crawler ab, falls einer von ihnen aus dem
  Internet erreichbar ist. Arbeitsstand, Entwürfe und alte Releases tauchen nie in einer Suche auf.

## Feeds und soziale Netzwerke

Eine Artikel-Übersicht und eine Event-Übersicht haben einen Feed (RSS 2.0) unter ihrer Adresse mit `.rss`: `/posts.rss`,
`/programm.rss`, und `/index.rss` für eine Übersicht, die die Startseite ist. Feed-Reader abonnieren ihn, und die
Dienste, die in soziale Netzwerke posten (n8n, Make, Zapier, IFTTT, Buffer …), bringen jeden neuen Eintrag daraus nach
Instagram, Facebook, Mastodon oder Bluesky. Camus selbst hält keinen Zugang zu diesen Netzwerken.

* **Die Einträge.** Eine Artikel-Übersicht liefert die Artikel ihres Ordners, die neuesten zuerst (nach `meta.date`),
  eine Event-Übersicht die Events ihrer Phase in ihrer Reihenfolge (die kommenden; ein Archiv die vergangenen); jeweils
  höchstens 100, gleich, was die Übersicht auf einer Seite zeigt (`per_page`).
* **Übersichten von Erweiterungen:** Ein Typ einer Erweiterung hat einen Feed mit `feed: {types: [episode]}` in seiner
  Definition. Er liefert die Seiten dieser Typen im Ordner seines Felds `source` (ohne es in seinem eigenen Ordner), die
  neuesten zuerst nach `meta.date`, höchstens 100. Nur ein Typ hat einen, kein Element. Ein Podcast ist eine solche
  Übersicht (siehe *Podcasts* unten).
* **Ein Eintrag** hat seinen Titel, seine Adresse (`link`), eine `guid`, die bleibt (die `UID` des Kalenders: sie hängt
  an der Site und dem Pfad der Datei, ein neuer Titel macht also keinen neuen Eintrag), `pubDate` (`meta.date`; Events
  haben keins, ihr Beginn ist kein Erscheinungsdatum), `dc:creator` (`meta.author`), `category` (`meta.tags`, und
  `fields.category` eines Events) und als `description` die Zusammenfassung der Seite ganz (die der Kopf einer Seite auf
  160 Zeichen kürzt). Der Text eines Events beginnt mit Zeit und Ort („Sa., 24. Oktober 2026, 20:00 Uhr · Stadthalle“),
  damit ein Post es sagt.
* **Das Bild** ist `fields.image` als JPEG von etwa 1280 Pixeln Breite, als `<enclosure>` und als `<media:content>` (mit
  `image_alt` als `media:description`): Die Dienste nehmen JPEG überall, Instagram nichts anderes. Nur Rasterbilder, ein
  SVG gibt kein Bild; ohne Bildvarianten ist es das Original. Die Länge des Enclosures ist `0`: Sie ist nicht bekannt,
  bevor das Bild entsteht, und das RSS Best Practices Profile verlangt dann `0`. RSS und nicht Atom, weil die Dienste
  das Bild eines Eintrags aus diesen beiden Tags lesen, die Atom nicht hat.
* **Seine Form** nimmt jeder Dienst. Instagram nimmt 4:5 (hoch) bis 1,91:1 (breit) und lehnt den Rest ab, also wird ein
  schmaleres oder breiteres Bild, etwa ein Plakat, ganz in 4:5 oder 40:21 eingepasst, auf einer unscharfen Kopie seiner
  selbst (`ar=4x5&fit=contain`, siehe [*Bildvarianten*](CONCEPTS.de.md#bildvarianten)), statt beschnitten zu werden, und
  behält alles, was es sagt. Eines dazwischen bleibt, wie es ist, und so jedes, solange Zuschnitte abgeschaltet sind.
* **Neue Einträge** sollte ein Dienst an ihrer `guid` erkennen. Einer, der nur nach dem Datum geht, übersieht die
  Events, die keins haben.
* **Finden:** `Env.Head` nennt den Feed im Kopf einer Übersicht (`<link rel="alternate" type="application/rss+xml">`),
  so findet ein Feed-Reader oder ein Dienst ihn über die Adresse der Übersicht. Sein Titel ist der der Übersicht und der
  Name der Site (`site_title` der Einstellungen, sonst ihr `title` im Site-Store, sonst ihr Name dort).
* **`base_url`:** Ein Feed enthält nur absolute Adressen. Ohne `base_url` ist er ein `404`, und der Kopf nennt keinen.
* **Wie die Übersicht:** mit dem Release gecacht, gleicher Inhalt gibt gleiche Bytes (kein `lastBuildDate`), der Feed
  der kommenden Events gilt bis zum nächsten Zustandswechsel; eine Pfadregel auf `/posts` gilt auch für `/posts.rss`,
  und `/posts/index.rss` führt zu `/posts.rss`.

### Podcasts

Ein Feed, dessen Einträge ein Feld `audio` haben, ist ein Podcast: Podcast-Apps (Apple Podcasts, Spotify, Overcast,
AntennaPod …) abonnieren ihn, und Verzeichnisse wie Apple Podcasts und Spotify bekommen ihn, um den Podcast zu listen.
Die Erweiterung `podcast` bringt die Typen dafür (siehe [*Mitgelieferte
Erweiterungen*](CONCEPTS.de.md#mitgelieferte-erweiterungen)); eine andere Erweiterung bekommt denselben Feed, wenn sie
ihre Felder genauso nennt. Der Feed hat dann die Namensräume von Apple (`itunes:…`), den alle Podcast-Apps lesen, und
von Podlove Simple Chapters (`psc:…`).

* **Die Folge:** `audio` ist ihre Datei, als `<enclosure>`: eine Datei der Site oder der Bibliothek (`ref:/media/…`,
  `lib:/…`) mit ihrer Länge in Bytes, oder die Adresse einer bei einem Podcast-Host (`https://…`), deren Länge nicht
  bekannt ist (`0`). Ihr Typ richtet sich nach der Endung: `audio/x-m4a` für `.m4a` (so nennt Apple AAC), `audio/mpeg`
  für MP3 und für eine Datei unbekannter Art. `duration` (`42:17`, `1:02:03` oder Sekunden) wird `itunes:duration` in
  Sekunden, `episode` und `season` ihre Nummer, `episode_type` (`full`, `trailer`, `bonus`) ihre Art; `explicit`
  kennzeichnet Inhalte, die nicht für Kinder gedacht sind, `image` ist ihr eigenes Cover. Ihr Datum (`meta.date`)
  datiert sie und sortiert die Folgen, ihre Zusammenfassung ist ihre `description`. Eine Seite ohne Audio, oder deren
  Datei fehlt, ist ein Eintrag wie der eines Artikels.
* **Die Kapitel:** `chapters` ist ein Text mit einem je Zeile, Beginn und Titel (`12:34 Das Interview`); sie kommen als
  Podlove Simple Chapters in den Feed, die Podcast-Apps zeigen, und `Env.Chapters` liest sie für einen Player, der zu
  ihnen springt.
* **Die Show** ist die Übersicht: ihr Titel und ihre Zusammenfassung, `image` (das Cover), `author` (wer ihn macht; ohne
  es der Name der Site), `email` (in `itunes:owner`: Verzeichnisse schicken ihre Fragen dorthin und prüfen mit ihr, wem
  der Podcast gehört), `category` und `subcategory` (von Apple Podcasts, so geschrieben wie bei Apple:
  `Society & Culture`, `Documentary`), `explicit` (ohne es `false`), `show_type` (`episodic`, die neuesten zuerst, oder
  `serial`, der Reihe nach zu hören), `copyright`.
* **Das Cover** ist das Bild als quadratisches JPEG von 3000 Pixeln Breite (Apple verlangt 1400 bis 3000), so breit, wie
  die Bildvarianten erlauben (ohne sie das Original); eine Vektorgrafik (SVG) gibt keins. Das Cover einer Folge ebenso.
* **Für ein Theme:** `Env.FeedURL` gibt die öffentliche Adresse des Feeds, zum Kopieren in eine Podcast-App,
  `Env.FeedLink` seine Adresse auf dem Server, der die Seite zeigt, für einen Link, der ihn öffnet (in der Redaktion den
  Feed des Arbeitsstands), `Env.FeedOf` die Show einer Folge (für ihr Cover und einen Link zurück), `Env.Chapters` die
  Kapitel, `Env.ArticlePage` mit `type: episode` die Folgen Seite für Seite. Das Audio wird wie jede Mediendatei
  ausgeliefert und beantwortet eine Anfrage nach einem Teil (`Range`), wie Player sie beim Springen stellen.
