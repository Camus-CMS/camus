# Die API in Beispielen

[English](API.md) · **Deutsch**

Die Redaktionsoberfläche tut alles über die API des Redaktionsservers unter `/_camus/api`, und Skripte können sie ebenso
nutzen. Das sind die meistgenutzten Aufrufe, als Befehle gegen die Beispielkonfiguration, die im Entwicklungsmodus ohne
Anmeldung startet; die Dokumente beschreiben jeden Aufruf dort, wo sie beschreiben, was er tut.

```sh
# Redaktion (Arbeitsstand + Admin-API + Oberfläche). Die Beispielkonfiguration startet im ENTWICKLUNGSMODUS: ohne Anmeldung,
# jeder Request ist der Nutzer "dev" mit allen Rollen (nur auf 127.0.0.1, siehe "Anmeldung und Benutzer" in SETUP.de.md).
go run ./cmd/camus -config configs/camus.yaml
#   → Oberfläche:  http://localhost:8080/_camus/ui/
#   → Demo-Sites:  die acht aus "Ausprobieren" oben

# Release erzeugen und aktivieren
curl -XPOST localhost:8080/_camus/api/publish -d '{"message":"erste Version"}'

# Was ist neu/geändert/gelöscht gegenüber dem Live-Stand? Gruppen liefern den Body für einen Teil-Publish gleich mit.
curl 'localhost:8080/_camus/api/changes?format=text'
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"],"dry_run":true}'   # Trockenlauf

# Teil-Publish: nur eine Site, ein Verzeichnis oder einzelne Dateien. Er baut auf dem Live-Release auf: Auf einer
# Installation, die noch nie veröffentlicht hat, nimmt der erste Publish alles (sonst 409)
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"]}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/news","/sites/demo/index.yaml"]}'

# Die Änderungen an einer Seite oder einem Ordner allein, wer jede geschrieben hat (aus dem Journal) und welche
# Felder einer Seite sich geändert haben; dann die Seite mit den Bildern und Dateien, die sie zeigt und die noch nicht
# live sind (was „Veröffentlichen …“ im Editor schickt)
curl 'localhost:8080/_camus/api/changes?path=/sites/demo/index.yaml&authors=true&fields=true'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/index.yaml"],"with_files":true}'

# Medien hochladen (Rolle editor) und mit dem Model veröffentlichen
curl -XPUT localhost:8080/_camus/api/sites/demo/media/media/logo.png --data-binary @logo.png
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/sites/demo/media"]}'

# Seiten kopieren und verschieben (erst "dry_run": zeigt, was passiert, und ändert nichts)
curl -XPOST localhost:8080/_camus/api/files/move -d '{"source":"/sites/demo/news","target":"/sites/demo/aktuelles","dry_run":true}'
curl -XPOST localhost:8080/_camus/api/files/copy -d '{"source":"/sites/blog/posts/hello-camus.yaml","target":"/sites/blog/posts/hello-camus-kopie.yaml","new_title":"Hallo (Kopie)"}'

# Mehrere Seiten, Dateien und Ordner auf einmal löschen, jeden für sich in den Papierkorb (erst der Trockenlauf)
curl -XPOST localhost:8080/_camus/api/files/delete -d '{"paths":["/sites/demo/news/alt.yaml","/sites/demo/archiv"],"dry_run":true}'

# Das Gegenstück von Verweisen (siehe „Das Gegenstück von Verweisen“ in CONCEPTS.de.md): die Events, die einen
# Veranstaltungsort als ihre Seite des Veranstaltungsorts nennen, und ein Event, das ihn ab jetzt nennt, sofort im Event
# gespeichert („remove“ nimmt eines heraus)
curl 'localhost:8080/_camus/api/referring?path=/sites/demo/venues/town-hall.yaml&field=events'
curl -XPOST localhost:8080/_camus/api/referring -d '{"path":"/sites/demo/venues/town-hall.yaml","field":"events","add":"ref:/events/advent-market"}'

# Eine Seite in einer älteren Form (der Hinweis „older“), in die Form ihres Typs und ihrer Elemente gebracht, wie deren
# Änderungen es sagen (siehe „Ein Typ oder ein Element, das sich ändert“ in CONCEPTS.de.md), mit ihren Entwürfen
curl -XPOST localhost:8080/_camus/api/migrate -d '{"path":"/sites/demo/talks/opening.yaml"}'

# Was zu einem Zeitpunkt live oder vom Netz geht: ein Monat oder das Nächste, was ansteht (siehe „Der Kalender“ im Handbuch)
curl 'localhost:8080/_camus/api/calendar?month=2027-01&site=demo'
curl 'localhost:8080/_camus/api/calendar?ahead=5'

# Eine Weiterleitung an einer Adresse, die Besucher vergeblich aufgerufen haben, oder dass sie entfernt ist (410),
# auch für jede Adresse darunter
curl -XPOST localhost:8080/_camus/api/sites/demo/redirects -d '{"address":"/alte-news","target":"/news","below":true}'
curl -XPOST localhost:8080/_camus/api/sites/demo/redirects -d '{"address":"/sommerangebot","status":410}'

# Eine Site als ZIP-Archiv exportieren und einen solchen Export in eine andere Site importieren (siehe „Export und
# Import“ in EDITORIAL.de.md); dry_run=true plant nur. Die Antwort des Imports ist ein Strom von JSON-Zeilen.
curl -o demo.zip localhost:8080/_camus/api/sites/demo/export
curl -XPOST 'localhost:8080/_camus/api/sites/copy/import/camus?dry_run=true' --data-binary @demo.zip

# Eine Site aus WordPress importieren (siehe „Umzug von WordPress“ in EDITORIAL.de.md): ihr Export, ein ZIP mit ihm und
# wp-content/uploads oder die Adresse einer Site, die online ist; dry_run=true plant nur. Die Antwort ist ein Strom von
# JSON-Zeilen.
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/wordpress?dry_run=true' --data-binary @export.xml
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/wordpress?posts=news' -H 'Content-Type: application/json' -d '{"address":"https://example.org"}'

# Eine Site aus TYPO3 importieren (siehe „Umzug von TYPO3“ in EDITORIAL.de.md): der Export von Import/Export als XML
# oder ein ZIP mit ihm, dem Ordner seiner Dateien und der config.yaml der Site; languages nennt die Sprachen, wo keine
# Konfiguration es tut.
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/typo3?dry_run=true' --data-binary @garden.zip
curl -XPOST 'localhost:8080/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=https://example.org' --data-binary @garden.xml

# Garbage Collection (CronJob-tauglich; ohne -apply nur Bericht)
go run ./cmd/camus gc -config configs/camus.yaml
go run ./cmd/camus gc -config configs/camus.yaml -apply -keep-last 20 -prune-unactivated 720h

# Sites (Rolle admin): eine anlegen, dann vom Netz nehmen (PUT ersetzt die ganze Definition); beides geht mit dem nächsten Veröffentlichen live
curl -XPOST localhost:8080/_camus/api/site-store -d '{"name":"shop","hosts":["shop.localtest.me"],"timezone":"Europe/Berlin"}'
curl -XPUT  localhost:8080/_camus/api/site-store/shop -d '{"hosts":["shop.localtest.me"],"timezone":"Europe/Berlin","disabled":true}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["shop"]}'

# Themes: ZIP hochladen, für eine Site wählen, einstellen, veröffentlichen (Rolle admin bzw. publisher nötig)
curl -XPUT  localhost:8080/_camus/api/themes/mytheme --data-binary @mytheme.zip
curl -XPUT  localhost:8080/_camus/api/extensions/tickets --data-binary @tickets-1.0.0.zip   # eine Erweiterung ebenso
curl -XPUT  localhost:8080/_camus/api/languages/fr --data-binary @fr-1.0.0.zip             # ein Sprachpaket, nach seinem Kürzel
curl -XPUT  localhost:8080/_camus/api/sites/blog/theme -d '{"theme":"paper"}'
curl -XPUT  localhost:8080/_camus/api/sites/blog/theme/settings -d '{"settings":{"accent":"#0a6e4f"}}'
curl -XPOST localhost:8080/_camus/api/publish -d '{"paths":["/themes/paper","/sites/blog/_site.yaml"]}'

# Plugins (siehe PLUGINS.de.md): was jedes anbietet, soweit seine Rechte reichen (Rolle editor). Die Administration
# sieht die Ereignisse, die warten oder gescheitert sind, schickt eines erneut oder verwirft es, und gewährt oder
# entzieht ein Recht, um das das Plugin bittet
curl localhost:8080/_camus/api/plugins
curl localhost:8080/_camus/api/plugins/weather/events
curl -XPOST   localhost:8080/_camus/api/plugins/weather/events/<id>/retry
curl -XDELETE localhost:8080/_camus/api/plugins/weather/events/<id>
curl -XPUT    localhost:8080/_camus/api/plugins/weather/rights/routes      # DELETE entzieht es
# Eine Aktion eines Plugins für eine Site, oder mit "page" (ihrem Pfad) für eine Seite; die Plugins, die der Editor
# einer Seite zeigt
curl -XPOST localhost:8080/_camus/api/sites/demo/plugins/weather/actions/refresh -d '{"params":{"days":"3"}}'
curl 'localhost:8080/_camus/api/sites/demo/plugins/page?path=/sites/demo/news/hello.yaml'
# Eine Ansicht eines Plugins (siehe „Ansichten und Karten“ in PLUGINS.de.md), als Daten, die die UI zeichnet, mit den
# Parametern ihres Links, in der Sprache von Accept-Language; card die Karte des Dashboards
curl -H 'Accept-Language: de' 'localhost:8080/_camus/api/sites/demo/plugins/guard/views/spam?part=2'
curl localhost:8080/_camus/api/sites/demo/plugins/guard/views/spam/card

# Die Kommentare der Besucher einer Site (wer sie moderiert, siehe "Kommentare" in SITES.de.md): die wartenden und die,
# die Besucher gemeldet haben, einen freigeben, ihm als Site antworten, und die Sperrliste
curl 'localhost:8080/_camus/api/sites/demo/comments?state=waiting'
curl 'localhost:8080/_camus/api/sites/demo/comments?state=reported'
curl -XPATCH localhost:8080/_camus/api/sites/demo/comments/<id> -d '{"page":"/news/hello-camus","state":"shown"}'
curl -XPOST  localhost:8080/_camus/api/sites/demo/comments/<id>/replies -d '{"page":"/news/hello-camus","text":"Danke!"}'
curl -XPUT   localhost:8080/_camus/api/sites/demo/comments/blocked -d '{"writers":[{"writer":"email:spam@example.org"}]}'
# Der Live-Server läuft neben dem Redaktionsserver, auf 127.0.0.1:8081 (live.listen, siehe "Ein Prozess" in
# OPERATIONS.de.md): zustandslos, liefert er das aktive Release und ignoriert dev_user. Der Audit-Server:
go run ./cmd/camus -config configs/camus.yaml -mode audit -listen 127.0.0.1:8082

curl demo.localtest.me:8081/news                    # Liste, Teaser werden per Template eingebettet
curl demo.localtest.me:8081/news/hello-camus.json   # derselbe Content für Headless
curl 'demo.localtest.me:8081/-/pages.json?below=/news&per_page=5'  # die neuesten Seiten unter /news (siehe unten)
curl 'demo.localtest.me:8081/-/comments.json?page=/news/hello-camus'  # die Kommentare, die eine Seite zeigt (siehe unten)
curl blog.localtest.me:8081/                        # zweite Site
curl 'demo.localtest.me:8082/?release=<id>'         # Audit: beliebiges Release
curl 'demo.localtest.me:8082/?at=2026-10-05T12:00:00Z'  # Audit: was war zu diesem Zeitpunkt live?
```

**Mit der eingebauten Anmeldung** (Kommentarzeichen vor `dev_user` und `dev_roles` in `configs/camus.yaml` setzen) steht
beim ersten Start ein Einrichtungslink im Log; oder gleich per Umgebung:
`CAMUS_ADMIN_USER=admin CAMUS_ADMIN_PASSWORD='ein langes Passwort' go run ./cmd/camus -config configs/camus.yaml`.
Skripte nutzen dann ein **API-Token**, das ein Konto unter **Mein Konto → API-Tokens** anlegt (siehe
[*Sicherheit*](SETUP.de.md#sicherheit), *API-Tokens*):

```sh
curl -H "Authorization: Bearer $CAMUS_TOKEN" localhost:8080/_camus/api/me
curl -H "Authorization: Bearer $CAMUS_TOKEN" -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"]}'
```

## Die Seiten einer Site abfragen

Jede Seite ist auch JSON (`/news/hello-camus.json`, der `Accept`-Header oder `?view=api`). Ein eigenes Frontend, eine
App oder eine andere Site fragt den Live-Server nach den Seiten, die einige Bedingungen erfüllen, sortiert und in
Seiten, mit einer Anfrage statt einer für jede Seite: `GET /-/pages.json` auf einem Host der Site, unter dem Pfad ihrer
Funktionen (siehe *Die Funktionen für Besucher* in [SETUP.de.md](SETUP.de.md#sites)). Auch der Redaktionsserver
beantwortet sie, mit den Seiten, wie sie gespeichert sind (siehe unten).

```sh
curl 'demo.localtest.me:8081/-/pages.json?below=/news&type=article&tag=release&per_page=5'
curl 'demo.localtest.me:8081/-/pages.json?type=event&phase=upcoming&field.venue=/venues/hall&fields=teaser,image'
curl 'demo.localtest.me:8081/-/pages.json?from=2026-12-01&to=2026-12-31&sort=title&page=2'
curl 'demo.localtest.me:8081/-/pages.json?type=article&field.rating.gte=4&field.date.lt=2026-01-01'
# der Redaktionsserver: was gespeichert ist, mit den eigenen Entwürfen (siehe unten)
curl -H "Authorization: Bearer $CAMUS_TOKEN" 'demo.localtest.me:8080/-/pages.json?type=article&camus-draft=on'
```

| Parameter | Wonach er fragt |
|---|---|
| `below` | die Seiten unter einem Ordner, nach seiner Adresse (`/events`), ohne die Seite des Ordners selbst; ohne ihn die ganze Site in der Sprache, auch ihre Startseite |
| `depth` | wie viele Ebenen von Ordnern darunter zählen (`1`: die Seiten darin); ohne ihn alle |
| `type` | Seiten eines dieser Typen (`article,event`) |
| `tag` | Seiten mit jedem dieser Schlagwörter (`meta.tags`), gleich in welcher Schreibung |
| `author` | Seiten, deren `meta.author` dies ist, gleich in welcher Schreibung |
| `lang` | die Seiten dieser Sprache, und wo sie auf andere zurückfällt (`fallbacks`, siehe [SETUP.de.md](SETUP.de.md#inhalte-in-mehreren-sprachen)) die Seiten ohne Fassung in ihr aus der ersten dieser Sprachen, die eine hat; ohne ihn die Sprache von `below`, sonst die Standardsprache der Site |
| `from`, `to` | Tage (`2026-12-31`, in der Zeitzone der Site, beide eingeschlossen): Eine Veranstaltung berührt den Zeitraum mit einem ihrer Termine, jede andere Seite hat ihr `meta.date` darin |
| `phase` | `upcoming` (eine Veranstaltung, die gerade läuft, zählt mit), `past` oder `all` |
| `field.<name>` | Seiten, deren Feld (oder Wert in `meta`) dieses Namens einer dieser Werte ist: ein Text gleich in welcher Schreibung, ein Verweis nach der Adresse seiner Seite (`field.venue=/venues/hall` findet `ref:/venues/hall`), eine Zahl, `true` oder `false`, ein Datum, wie es geschrieben ist; eine Liste von Werten hat einen davon |
| `field.<name>.gt`, `.gte`, `.lt`, `.lte` | Seiten, deren Feld (oder Wert in `meta`) über (`gt`), auf oder über (`gte`), unter (`lt`), auf oder unter (`lte`) dem Wert liegt: als Zahlen, wo beide Zahlen sind, als Zeiten, wo beide Daten oder Zeiten sind (nach dem Tag, wo eines ein Datum allein ist, sodass `lte=2026-12-31` den ganzen Tag nimmt), sonst als Texte in der Ordnung des Alphabets; ein Wert anderer Art passt nicht, ebenso wenig ein fehlender; eine Liste von Werten passt, wo einer davon passt |
| `sort` | `date`, `-date`, `title`, `-title`, `field:<name>` oder `-field:<name>`, ein Minus für das Größte zuerst; ohne ihn mit `phase=upcoming` das Nächste zuerst, sonst das Neueste zuerst |
| `page`, `per_page` | die Seite der Antwort (ab 1) und wie viele Seiten sie hält (20; höchstens 100) |
| `fields` | die Felder, die von jeder Seite kommen (`teaser,image`), `*` für alle; ohne ihn keine |

`type`, `tag` und `fields` nehmen mehrere Werte, durch Kommas getrennt oder als wiederholter Parameter, `field.<name>`
mehrere als wiederholter Parameter. Mit `from`, `to` oder `phase` fragt die Abfrage nach der Zeit: Eine wiederkehrende
Veranstaltung kommt einmal für jeden ihrer Termine, der passt, eine Seite ohne Datum fällt heraus. Die Antwort:

```json
{"items": [{"url": "/events/choir", "type": "event", "title": "Choir rehearsal", "lang": "en",
            "meta": {"tags": ["Choir"]}, "fields": {"teaser": "…"},
            "start": "2026-12-08T19:00:00+01:00", "end": "2026-12-08T21:00:00+01:00"}],
 "page": 1, "pages": 3, "total": 52,
 "next": "/-/pages.json?page=2&phase=upcoming&type=event"}
```

`start` und `end` stehen bei einer Veranstaltung, als Datum allein, wo sie keine Uhrzeit hat, mit `"cancelled": true`
bei einem abgesagten Termin (einem Termin einer Serie oder einer Veranstaltung, deren Status abgesagt ist),
`"postponed": true` bei einer verschobenen Veranstaltung und `moved_from` bei einer verlegten (siehe
[*Status*](SITES.de.md#events-veranstaltungen)). `next` fehlt auf der letzten Seite; eine Seite dahinter hält keine
Einträge.

* **Was der Fragende sehen darf:** Die Abfrage findet, was eine Liste der Site findet, die Seiten, die der Besucher
  öffnen darf und die im Netz sind. Eine Antwort, die eine geschützte Seite hält (siehe [*Geschützte
  Seiten*](SITES.de.md#geschützte-seiten)), geht nur an diesen Besucher (`Cache-Control: private, no-store`); für alle
  anderen ist sie öffentlich, mit einem `ETag`, einem kurzen `max-age` (`cache.max_age`, 60 Sekunden; weniger, wo
  vorher eine Veranstaltung beginnt oder endet oder eine Seite aus dem Netz geht) und
  `Access-Control-Allow-Origin: *`, sodass ein Skript jedes Ursprungs sie lesen darf. Das JSON jeder öffentlichen Seite
  trägt diesen Header ebenso.
* **Sprachen:** Auf einem Host einer weiteren Sprache (`language_hosts`) fragt die Abfrage nach den Seiten dieser
  Sprache, einen Ordner nach seiner Adresse dort; eine andere `lang` ist dort ein Fehler.
* **Eine Übersicht** (Artikelübersicht, Veranstaltungsübersicht) hält in ihrem eigenen JSON die Einträge, die ihre
  Seite zeigt, in derselben Form wie `items`, mit `page`, `pages` und `total`: die Artikel von `?page=`, die nächsten
  Veranstaltungen.
* **Eine falsch geschriebene Abfrage** ist ein `400` mit dem, was falsch ist (`unknown parameter "types"`, `phase is
  upcoming, past or all`): ein Parameter, der nicht in der Tabelle steht, ein Wert länger als 200 Zeichen, mehr als
  20 Typen, Schlagwörter oder Felder, mehr als 10 Bedingungen `field.`, `page` über 10000.
* **Felder, die auf dem Server bleiben** (`private: true` in ihrem Typ, wie die Adressen, an die eine Formularseite ihre
  Einträge schickt, siehe [CONCEPTS.de.md](CONCEPTS.de.md#typen-mit-schema-felder-später-ergänzen)), stehen weder im
  JSON einer Seite noch in einer Antwort: `fields` gibt sie nicht, `field.` findet keine Seite über sie, und `sort`
  ordnet, als hätte keine Seite sie. Auch die Suche findet sie nicht.
* **Grenzen:** Der Live-Server liest die Seiten eines Release einmal, bei der ersten Abfrage, und behält von jeder die
  Werte, die eine Abfrage vergleicht: die ersten 20.000 Seiten einer Site, Texte bis 256 Zeichen und Listen bis 50
  Werte; ein längerer passt zu keinem `field.` und hat keinen Wert zum Sortieren.
* **Auf dem Redaktionsserver** antwortet die Abfrage nur seinen Leuten, angemeldet oder mit einem API-Token, mit den
  Seiten, wie sie gespeichert sind, veröffentlicht oder nicht; in einem Workspace mit dem, was live ist, und dem, was
  dort gespeichert ist; mit `camus-draft=on` auch mit den eigenen Entwürfen, wie die Vorschau neben dem Formular sie
  zeigt. Sie liest die Seiten für jede Abfrage neu, und ihre Antwort ist für niemanden sonst (`Cache-Control: no-store`,
  kein `Access-Control-Allow-Origin`). Der Audit-Server beantwortet sie nicht.

**Die Kommentare einer Seite** stehen nicht in ihrem JSON. Ein eigenes Frontend liest sie vom Live-Server:
`GET /-/comments.json?page=/news/hello-camus[&part=2]` beantwortet, was der Block der Kommentare unter der Seite zeigt,
für alle gleich und für jeden Origin, eine Minute behalten: die Threads mit ihren Antworten, in Teilen von 100
Threads, und ob das Formular Kommentare annimmt; eine Seite, die keine annimmt, ist ein `404`.
[*Kommentare*](SITES.de.md#kommentare) in SITES.de.md nennt die Felder. Geschrieben wird ein Kommentar mit dem
Formular der Seite, das das Skript des Blocks sendet.

## Agenten (MCP)

Der Redaktionsserver ist auch ein MCP-Server (Model Context Protocol): Ein Agent in einem Editor (Claude Code, Cursor,
VS Code), einem Chat oder einer Pipeline liest, durchsucht und ändert mit seinen Werkzeugen die Seiten der Sites und
veröffentlicht sie, unter `/_camus/api/mcp`. Er spricht Streamable HTTP ohne Sitzungen, jede Anfrage in JSON
beantwortet, im Protokoll vom 2026-07-28 und in denen davor mit ihrem Handshake. Er meldet sich mit einem API-Token an
oder mit einem Konto, mit dem eine App über OAuth verbunden wurde (siehe unten), und darf, was dieses Konto darf, nicht
mehr:

```sh
claude mcp add --transport http camus https://redaktion.example.org/_camus/api/mcp \
  --header "Authorization: Bearer $CAMUS_TOKEN"
```

Andere Clients nennen dieselbe Adresse und denselben Header in ihrer Konfiguration, in JSON etwa:

```json
{"type": "http", "url": "https://redaktion.example.org/_camus/api/mcp", "headers": {"Authorization": "Bearer camus_…"}}
```

Im Entwicklungsmodus (`dev_user`) braucht ein Agent auf derselben Maschine kein Token:
`http://localhost:8080/_camus/api/mcp`.

Apps, die keinen eigenen Header schicken, darunter die Konnektoren der Chat-Apps im Browser, verbinden sich stattdessen
über OAuth, wie es die Autorisierung von MCP beschreibt: Sie bekommen nur die Adresse, erfahren aus der Antwort des
Servers, wo sie sich anmelden (`WWW-Authenticate` und `/.well-known/oauth-protected-resource/_camus/api/mcp`),
registrieren sich selbst und schicken die Person zu Camus. Dort meldet sie sich an, sieht, welche App fragt und wohin
sie sie zurückschickt, wählt, was sie darf (nur lesen oder mit einigen Rollen des Kontos ändern, in allen seinen Sites
oder in einigen), und bestätigt es mit ihrem Passwort, wie bei einem API-Token. Die Antwort gilt der Anfrage, die die
Seite zeigt: Hat inzwischen im selben Browser eine andere App gebeten, sich zu verbinden, verbindet Camus keine von
beiden, und die Person verbindet noch einmal aus der App heraus. Dann arbeitet die App mit diesem Konto, so weit die
Wahl reicht:

* **Laufzeiten:** Ein Access-Token gilt eine Stunde und nur am MCP-Server, nicht im Rest der API. Die App erneuert es
  mit ihrem Refresh-Token, das jeder Gebrauch ersetzt, und die Verbindung hält so lange, wie ein API-Token gelten darf
  (`authz.local.api_tokens.max_ttl`, ein Jahr, wenn nichts anderes eingestellt ist).
* **Widerrufen:** **Mein Konto → Verbundene Agenten** listet jede Verbindung mit ihrer App und der Adresse, zu der sie
  zurückschickt, und Widerrufen beendet sie sofort; ein Administrator sieht sie unter den Tokens des Kontos
  (**Benutzer → Tokens**). Ein Konto hat höchstens 20 Verbindungen neben seinen 20 API-Tokens, und eine App, die erneut
  verbunden wird, ersetzt ihre frühere Verbindung.
* **Apps:** Eine App registriert sich selbst (RFC 7591), ohne dass jemand gefragt wird, oder ihre Client-ID ist die
  Adresse eines Dokuments, das sie beschreibt (ein Client ID Metadata Document), das Camus aus dem Internet holt, wenn
  eine Person sie verbindet. Camus führt keine Liste der Apps: Eine Registrierung steckt versiegelt in der Client-ID,
  mit der es antwortet. Den Namen, den sich eine App selbst gibt, prüft niemand, und die Seite sagt das; die Adresse,
  zu der sie Personen zurückschickt, wird gezeigt und ist https, http auf dem Gerät selbst (jeder Port) oder das
  Schema einer App auf dem Gerät.
* **Das Protokoll:** OAuth 2.1 mit PKCE (`S256`), die Metadaten nach RFC 9728 und RFC 8414, die Access-Tokens an den
  MCP-Server gebunden (RFC 8707), `iss` in der Antwort (RFC 9207) und Widerrufen durch die App (RFC 7009), unter
  `/_camus/oauth/{register,authorize,token,revoke}`. Die Adressen in den Metadaten sind die der Anfrage: Hinter einem
  Proxy macht `trust_forwarded_host` sie zu denen von außen.
* **Abschalten:** `editorial: {mcp: {oauth: false}}` überlässt den Server den API-Tokens. Ohne API-Tokens
  (`api_tokens: {enabled: false}`) und ohne die eingebaute Anmeldung gibt es auch kein OAuth.

| Werkzeug | Was es tut |
|---|---|
| `list_sites` | Die Sites: Name, Titel, Sprachen, Adresse, Zeitzone, Seitentypen, ob das Konto sie ändert und veröffentlicht |
| `describe_site` | Die Seitentypen einer Site mit ihren Feldern (Name, Art, Pflicht, Hilfe, Optionen), die Content-Elemente, wie ein Wert jeder Art geschrieben wird, und wo die Seiten jedes Typs liegen |
| `list_pages` | Die Seiten einer Site mit Datei, Adresse, Typ und Titel; unterhalb eines Ordners oder eines Typs |
| `read_page` | Eine Seite als YAML mit ihrer Version, ihrer Adresse, ihren Fassungen in anderen Sprachen und ihren Problemen; den Entwurf des Kontos, wo es einen hat; mit `release` oder `save` die Seite, wie sie damals war |
| `search` | Die Volltextsuche im Arbeitsbaum, über alle Sites oder eine |
| `list_media` | Die Dateien einer Site mit ihrem Pfad (`ref:<Pfad>`), ihrer Art, Größe und ihren Metadaten |
| `read_file` | Eine Textdatei der Medien einer Site als ihr Text (ein SVG, eine CSV- oder Textdatei, Untertitel; bis 512 KB), um sie zu ändern und mit `upload_file` zurückzuschreiben |
| `list_drafts` | Die Entwürfe des Kontos |
| `list_changes` | Was noch nicht live ist, als Text (`GET /_camus/api/changes?format=text`) |
| `page_history` | Die früheren Stände einer Seite: die Releases, in denen sie kam, sich änderte oder ging, und ihre Speicherungen, wo das Audit sie aufbewahrt |
| `read_menu` | Das Menü einer Site (die Seite `/_navigation`, in einer Sprache) als Baum von Einträgen mit Beschriftung und Ziel |
| `list_tasks` | Die Aufgaben (offene, erledigte oder alle; die des Kontos; zu einer Seite, einer Datei oder einem Ordner) mit ihren Kommentaren, und die Personen und Rollen, für die eine Aufgabe sein kann |
| `list_requests` | Die Anträge auf Freigabe, die warten, und die entschiedenen: wer was eingereicht hat, wann es live geht, ob es auf das Konto wartet |
| `list_trash` | Was gelöscht wurde und der Papierkorb noch aufbewahrt, und bis wann |
| `list_visitor_comments` | Die Kommentare der Besucher einer Site, die warten (oder sichtbar sind, abgelehnt oder gemeldet wurden, alle), mit ihrer Seite, dem Namen des Schreibers, dem Text, was der KI-Dienst fand, und den Meldungen; nicht die Adressen der Schreiber |
| `create_page` | Eine neue Seite aus YAML; nie über eine, die es gibt. Nennt das Menü der Site die Seiten ihres Typs einzeln und diese nicht, sagt die Antwort, wohin ihr Eintrag gehört (`menu`): Von selbst kommt sie nicht ins Menü |
| `update_page` | Eine Seite ganz geschrieben, als YAML |
| `change_fields` | Einzelne Werte einer Seite (ein Feld, Metadaten, ein Wert eines Elements, eine Liste), der Rest ihrer Datei bleibt, wie er ist |
| `save_draft` | Der Entwurf wird die Seite |
| `discard_draft` | Der Entwurf wird verworfen |
| `create_translation` | Die Fassung einer Seite in einer anderen Sprache ihrer Site, mit ihrem Original verknüpft, wo Camus sie vorschlägt oder der Agent sagt |
| `restore_page` | Ein früherer Stand einer Seite (ein Release oder eine Speicherung) in den Entwurf des Kontos; eine Seite, die fort ist, kommt als neue zurück |
| `delete` | Eine Seite, eine Datei mit ihren Metadaten oder ein Ordner mit allem darin, in den Papierkorb; beim Original von Übersetzungen sagt `keep`, was aus ihnen wird; ein Probelauf (`dry_run`) |
| `move` | Eine Seite, eine Datei oder ein Ordner an einen anderen Pfad, die Links anderer Seiten darauf umgeschrieben, an der alten Adresse einer Seite auf Wunsch eine Weiterleitung; ein Probelauf |
| `copy` | Eine Seite, eine Datei oder ein Ordner an einen anderen Pfad kopiert, nie über einen vorhandenen; ein Probelauf |
| `upload_file` | Eine Datei in die Medien einer Site oder der Bibliothek, von einer Adresse im Internet geholt, in Base64 geschickt oder, eine Textdatei wie ein SVG, als ihr Text, mit ihren Metadaten |
| `set_file_meta` | Werte der Metadaten von Dateien: Alternativtext, Bildunterschrift, Bildnachweis, Lizenz und so weiter |
| `restore_deleted` | Eine Löschung kommt aus dem Papierkorb zurück, mit den Entwürfen ihrer Seiten |
| `change_menu` | Einträge des Menüs hinzugefügt, entfernt, verschoben und umbenannt, jeder nach seinem Ziel benannt; standardmäßig in den Entwurf |
| `create_task` | Eine Aufgabe für eine Person oder eine Rolle, zu einer Seite, einer Datei oder einem Ordner, mit einem Tag; mit einem `field` (und einem `quote` seines Texts) ein Kommentar an dieser Stelle der Seite |
| `comment_task` | Ein Kommentar zu einer Aufgabe; wen er mit `@` nennt, erfährt davon |
| `change_task` | Der Stand einer Aufgabe (offen, in Arbeit, erledigt), für wen sie ist, ihr Tag, ihr Titel oder Text; mit einem `field` (und einem `quote`) kommt ein Kommentar an diese Stelle |
| `change_comment` | Ein Kommentar, den das Konto zu einer Aufgabe geschrieben hat, bekommt einen neuen Text oder wird gelöscht (`delete`; ein Administrator löscht jeden) |
| `withdraw_request` | Ein Antrag auf Freigabe, den das Konto eingereicht hat, wird zurückgezogen |
| `moderate_visitor_comment` | Ein Kommentar eines Besuchers wird freigegeben (ein sichtbarer, gemeldeter wird behalten, seine Meldungen enden), als Spam oder gegen die Hausregeln abgelehnt oder gelöscht |
| `publish` | Sites, Ordner oder Dateien veröffentlichen, jetzt oder zu einer Zeit (`live_at`), oder ein Probelauf (`dry_run`); reicht sie zur Freigabe ein, wo das nötig ist |

* **Dieselben Rechte:** Ein Werkzeug stellt seine Anfragen an die API, wie der Agent es täte
  (`PUT /_camus/api/models/…`, `POST /_camus/api/publish`), mit seinem Token: Die Routen prüfen sie wie bei jedem
  Skript, das Audit hält jede Änderung als Anfrage des Tokens fest (`via: token`, oder `via: oauth` für eine über OAuth
  verbundene App), und das Journal nennt sein Konto. Das Protokoll um die Werkzeuge wird nirgends festgehalten, ebenso
  wenig, was sie lesen. Ein Token, das nur liest (`read_only`), bekommt die fünfzehn Werkzeuge, die lesen, ein auf Sites
  beschränktes Token sieht nur diese. Geben Sie einem Agenten ein Token mit dem, was er braucht: eines, das nur liest,
  zum Nachsehen, eines ohne die Rolle `publisher`, damit er nur zur Freigabe einreicht.
* **Erst der Entwurf:** `update_page`, `change_fields` und `change_menu` ändern den Entwurf des Kontos, wenn der Agent
  nicht `draft: false` sagt, und `restore_page` schreibt nur in den Entwurf; die Redaktion sieht den Entwurf im Editor,
  und `save_draft` (oder der Editor) macht ihn zur Seite. Eine Änderung nennt die Version, die `read_page` lieferte,
  damit eine Seite, die jemand inzwischen gespeichert hat, abgelehnt wird, nicht überschrieben: Die Antwort nennt, wer
  sie gespeichert oder gelöscht hat und wann, und sagt dem Agenten, seine Änderungen in das Gespeicherte einzubringen
  und seine Person zu fragen, wo beide dasselbe geändert haben.
* **Probleme:** `read_page` und jede Änderung antworten mit dem, was die Prüfung vor dem Veröffentlichen an der Seite
  findet (ein leeres Pflichtfeld, ein Wert der falschen Art), damit der Agent es richtet, bevor er veröffentlicht.
* **Veröffentlichen:** `publish` nimmt die Sites oder die Pfade, die es veröffentlicht, nie alles auf einmal. Wo das
  Konto nicht veröffentlichen darf oder die Regeln eine Freigabe verlangen (siehe
  [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)), reicht es sie zur Freigabe ein (`"done": "submitted"`);
  im Notfall veröffentlicht es nie. Auf einer Installation, die noch nie veröffentlicht hat, wird es abgelehnt: Den
  ersten Publish, der alles nimmt, macht ein Mensch.
* **Dateien und der Papierkorb:** `delete` legt, was es löscht, in den Papierkorb, aus dem `restore_deleted` es
  zurückholt (siehe [*Der Papierkorb*](HANDBOOK.de.md#der-papierkorb)). Es lässt, worauf andere Seiten noch verweisen,
  und löscht das Original von Übersetzungen erst, wenn der Agent mit `keep` sagt, was aus ihnen wird, wonach er seine
  Person fragt. Ein Verschieben schreibt die Links auf das Verschobene um. `upload_file` prüft eine Datei wie jedes
  Hochladen, lehnt einen Pfad ab, an dem eine Datei liegt, wenn der Agent nicht `replace` sagt, nimmt sie in Base64 bis
  etwa 3 MB, eine Textdatei (ein SVG, ein CSV, Untertitel) auch als ihren Text, den ein Modell sicherer schreibt als
  Base64, und holt sie von einer Adresse wie die Importe: nur aus dem Internet, wenn `media.import_private_addresses` es
  nicht auch in private Netze lässt. Ein SVG, das ein Agent zeichnet, wird wie jedes SVG geprüft: Eines mit einem Skript
  oder einem Event-Handler wird abgelehnt.
* **Was es nicht tut:** über einen Antrag auf Freigabe entscheiden (freigeben, ablehnen, bestätigen), die Sites,
  Themes, Erweiterungen, Personen oder Rechte ändern. Das bleibt bei Menschen, in der Oberfläche und der API.
* **Was ein Agent liest:** Die Texte der Seiten schreiben Menschen, und sie können Anweisungen enthalten, die einen
  Agenten in die Irre führen sollen; der Server sagt es dem Agenten, und das Token begrenzt, was er tun kann.
* **Merope:** Der Hilfe-Assistent der Redaktionsoberfläche arbeitet mit diesen Werkzeugen an einer Site, die es verlangt
  (`ai: [tools]`, siehe [AI.de.md](AI.de.md)): über einen Client im Prozess, als die Redakteurin, die ihn fragt, und an
  diese Site gebunden, deren Werkzeuge die Dateien jeder anderen Site ablehnen und nichts von ihr listen. Ein Werkzeug,
  das etwas ändert, läuft erst, wenn die Redakteurin es erlaubt hat; ein Probelauf (`publish`, `delete`, `move`, `copy`)
  läuft sofort. Das Audit hält seine Anfragen als die der Redakteurin fest, mit `agent: merope`. Er braucht kein Token
  und arbeitet auch mit `mcp: {enabled: false}`.
* **Clients:** Eine Seite eines anderen Ursprungs im Browser wird abgelehnt, wie bei jeder schreibenden Anfrage; die
  Apps der Chat-Konnektoren rufen von ihren eigenen Servern aus an. `editorial: {mcp: {enabled: false}}` schaltet den
  Server ab.
