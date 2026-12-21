# Plugins für Camus

[English](PLUGINS.md) · **Deutsch**

Ein **Plugin** gibt Camus, was nicht jede Site braucht: Es leert den Cache eines CDN, wenn ein Release live geht, stellt
die Stellenangebote einer Site auf eine Jobbörse, zeigt das Wetter auf der Seite einer Veranstaltung. Es ist ein eigenes
Programm, in jeder Sprache, mit dem Camus über HTTP mit JSON spricht. Dieses Dokument sagt, wie ein Administrator
Plugins einrichtet und was die Plugins tun, die mit Camus kommen (1 und 2), und für die, die eines schreiben, was ein
Plugin kann, wie Camus es betreibt, wie man eines Schritt für Schritt schreibt, wie man es ausprobiert, und das
Protokoll im Ganzen (ab 3).

Das Protokoll ist `camus.plugin/v1alpha1`: Es kann sich zwischen Versionen von Camus noch ändern. Drei Dinge beschreiben
es, und Tests halten sie gleich:

* dieses Dokument;
* das Go-Paket [`plugin`](../plugin/protocol.go) (`go doc -all ./plugin`), das einem Plugin in Go auch das HTTP abnimmt;
* [`plugin/openapi.yaml`](../plugin/openapi.yaml), das Protokoll als OpenAPI 3.1, für andere Sprachen.

Das Beispiel dieses Dokuments, ein Plugin, das die Tage bis zu einem Datum zählt, liegt zweimal im Repository und
antwortet gleich: in Go ([`plugin/examples/countdown`](../plugin/examples/countdown/main.go)) und in Python mit nichts
als seiner Standardbibliothek ([`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py)).

## Inhalt

1. [Plugins einrichten](#1-plugins-einrichten)
2. [Die Plugins, die mit Camus kommen](#2-die-plugins-die-mit-camus-kommen)
3. [Was ein Plugin kann](#3-was-ein-plugin-kann)
4. [Wie Camus ein Plugin betreibt](#4-wie-camus-ein-plugin-betreibt)
5. [Dein erstes Plugin, Schritt für Schritt](#5-dein-erstes-plugin-schritt-für-schritt)
6. [Ein Plugin ausprobieren](#6-ein-plugin-ausprobieren)
7. [Das Protokoll](#7-das-protokoll)
8. [In einer anderen Sprache](#8-in-einer-anderen-sprache)
9. [Gute Praxis](#9-gute-praxis)
10. [Ein Plugin ausliefern](#10-ein-plugin-ausliefern)
11. [Die Beispiele](#11-die-beispiele)
12. [camus-channel: ein Ort anderswo als Kanal](#12-camus-channel-ein-ort-anderswo-als-kanal)

## 1. Plugins einrichten

Was nicht jede Site braucht, bleibt aus dem Kern heraus: ein **Plugin** fügt es hinzu, ein eigenes Programm, mit dem der
Server über HTTP mit JSON spricht (Protokoll `camus.plugin/v1alpha1`). Der Redaktionsserver betreibt jedes Plugin seiner
Konfiguration, ein Live-Server die mit `live: true` (für ihre Funktionen und Routen, siehe *Funktionen und Routen auf
den Live-Servern*), der Audit-Server keines. Dasselbe Plugin kann an drei Orten laufen:

| | wo es läuft | Konfiguration |
|---|---|---|
| **im Container** | der Server startet das Programm selbst, als Kindprozess, und erreicht es über einen Unix-Socket; endet es, startet er es neu | `exec:` |
| **als Sidecar** | ein eigener Container im Pod des Servers | `url: http://localhost:9301`, oder `unix:/run/plugins/x.sock` auf einem geteilten Volume |
| **als Dienst** | ein eigenes Deployment, im Cluster oder anderswo | `url: https://jobs.plugins.svc` |

Alles an einem Plugin steht in Dateien, es passt also zu GitOps: die Konfiguration des Servers nennt die Plugins (eine
ConfigMap), die Definition einer Site im Site-Store sagt, welche davon die Site nutzt und mit welchen Einstellungen
(versioniert in Git und mit den Releases), und die Geheimnisse, etwa das Token einer API, kommen aus der Umgebung (ein
Secret), nie aus dem Site-Store.

```yaml
# camus.yaml (der Redaktionsserver betreibt alle, ein Live-Server die mit live: true, der Audit-Server keines)
plugins:
  cloudflare:
    exec: /camus-cloudflare               # im Image; go build ./cmd/camus-cloudflare
    # sha256: 3f2a…                       # die Prüfsumme, die das Programm haben muss (vor jedem Start geprüft)
    pass_env: [CLOUDFLARE_API_TOKEN]       # das Programm sieht PATH, HOME, den Proxy, die Zertifikate, env und diese
    # env: {CLOUDFLARE_API_URL: …}
    rights: [release, actions, network]   # vorab gewährt (siehe Rechte); sonst gewährt sie ein Administrator unter Plugins
    # sandbox: {mode: required}           # siehe Die Sandbox: nur in einer starten; off: keine; read, write: mehr Dateien
  jobwall:
    url: http://localhost:9301            # ein Sidecar, oder https://… für einen eigenen Dienst
    token_env: JOBWALL_PLUGIN_TOKEN       # das Token, nach dem das Plugin fragt, aus der Umgebung des Servers, oder token_file
    timeout: 10s                          # je Anfrage (Standard 30s)
  weather:
    exec: /camus-weather
    pass_env: [WEATHER_API_KEY]           # der Schlüssel für die kommerzielle API von Open-Meteo
    live: true                            # auch die Live-Server betreiben es, für seine Funktionen und Routen
    rights: [functions, routes, network]
    # function_timeout: 2s                # wie lange eine Seite auf eine Funktion wartet (der Standard)
    # requests_per_minute: 60             # Anfragen an seine Routen von einer Adresse (der Standard)
plugin_data:                              # die wartenden Ereignisse, die Cursor und die Notizen (Standard ./data/plugin-data; auch s3://)
  dir: /data/plugin-data
```

```yaml
# /site-store/demo.yaml: die Plugins, die die Site nutzt, mit ihren Einstellungen für jedes (in der UI: Sites, Plugins)
plugins:
  cloudflare: {zone_id: 0123456789abcdef0123456789abcdef}
  jobwall: {board: lindenhain}
```

Ein Plugin sagt dem Server in seinem **Manifest**, was es ist und anbietet: Titel und Beschreibung (mit Übersetzungen),
die Ereignisse, die es hören will, die Einstellungen, die eine Site dafür hat (Felder: text, textarea, boolean, select),
seine Aktionen, seine Funktionen und seine Routen. Was das Manifest nennt, gibt Camus ihm nur so weit, wie ein
Administrator ihm die Rechte dazu gewährt hat (siehe [*Rechte*](#rechte) unten). Ein Plugin kann:

* **hören, was live ging:** nachdem ein Release live ging, bekommt jedes Plugin, das `camus.release.live` verlangt, ein
  [CloudEvent](https://cloudevents.io) mit den Sites, die es nutzen, und für jede, was sich änderte: die Adressen der
  Seiten (mit den Ordnern darüber, deren Übersichten sie zeigen), der Dateien und der Dateien der Bibliothek (`/lib/…`),
  oder `everything` mit den Gründen, wenn sich etwas änderte, das viele Seiten zeigen (die Definition der Site, ein
  Theme, eine Extension, ein geteilter Teil wie die Navigation, die Metadaten einer Datei, mehr als 1000 Adressen);
  dazu die Cache-Tags, die zu leeren sind, für ein CDN, das seinen Cache nach Tag leert (siehe *Cache-Tags* unten). Ein
  Rollback ist ebenfalls ein Release, das live geht.
* **den Seiten eines Typs folgen:** `camus.page.published`, wenn eine Seite live geht (neu, an ihre Adresse verschoben,
  jetzt für alle offen, ihr Zeitpunkt, vom Netz zu gehen, verschoben, oder ihre Site nutzt das Plugin ab diesem
  Release), `camus.page.changed`, wenn sich ihre Datei änderte (eine Übersetzung auch, wenn sich ihr Original änderte),
  `camus.page.withdrawn`, wenn sie weg ist (gelöscht, verschoben, jetzt geschützt, oder vom Netz seit dem Zeitpunkt
  ihres eigenen `offline_at` oder dem eines Ordners, in dem sie liegt, siehe [*Zeitgesteuertes
  Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen): Dieses Ereignis kommt zu dem Zeitpunkt, ohne
  Release, mit diesem Zeitpunkt als `at` und ohne `by`), jeweils mit der Seite, wie Besucher sie sehen: Adresse und
  Link, Typ, Titel, Sprache, Felder und Metadaten, eine Übersetzung mit den Feldern, die sie mit ihrem Original teilt.
  `page_types` im Abonnement nennt die Typen (keine: jeder Typ). Es zählen nur Seiten, die alle sehen dürfen, und nur
  die der Sites, die das Plugin nutzen; eine Site, die es nicht mehr nutzt, löst keine Ereignisse aus.
* **die Einträge von Formularen übernehmen:** `camus.form.entry` für jeden Eintrag einer Formularseite, deren Einträge
  an die Plugins gehen (ihr Feld *Einträge an die Plugins geben*, `to_plugins`, siehe
  [*Formulare*](SITES.de.md#formulare)), sobald er aufbewahrt ist (auf einer Seite, die die Adresse bestätigen lässt,
  sobald sie es tat): die Site mit ihren Einstellungen, die Formularseite (`url`, `link`, `title`, `language`), die `id`
  des Eintrags, wann er gesendet (`at`) und bestätigt (`confirmed`) wurde, und jedes Feld mit `label` und `value` (von
  einem Dateifeld die Namen der Dateien, nicht ihr Inhalt). Der Live-Server, der das Formular annimmt, legt den Eintrag
  für die Plugins im Speicher der Besucher ab (`form-events/` der Site), und der Redaktionsserver reicht ihn alle zehn
  `live.poll_interval` weiter (nach Vorgabe alle 20 Sekunden); einer, den binnen eines Tages kein Plugin nahm, geht. Nur
  die Sites, die das Plugin nutzen, zählen, und nur die Formularseiten, die es verlangen: Kein Eintrag verlässt Camus,
  ohne dass die Redaktion es so entscheidet.
* **von den Kommentaren der Besucher hören:** `camus.comment.posted` für jeden neuen Kommentar einer Site, die das
  Plugin nutzt, wenn die Moderation davon hört, und für jede Antwort der Redaktion; `camus.comment.decided` für jede
  Entscheidung über einen auf dem Redaktionsserver (freigegeben, abgelehnt, gelöscht, durch eine Person oder ein Plugin;
  was der KI-Dienst entschied, kommt mit dem neuen Kommentar, den er zuerst prüft). Jeweils mit der Site, der Seite
  (`url`, `link`, `language`) und dem `comment`: `id`, `parent`, `answers`, `at`, `name`, `text`, `writer` (`guest`,
  `account` oder `site`), `state`, `reason`, `decided_by` und `decided_at`, nie die Adresse oder das Konto seines
  Schreibers (siehe [*Kommentare*](SITES.de.md#kommentare)). Ein Plugin, das Spam kennt, antwortet auf einen neuen
  Kommentar mit `{"verdict": "spam", "why": "…"}`, was ihn ablehnt, außer eine Person hat über ihn entschieden, Besucher
  haben ihn gemeldet oder er wurde gelöscht, oder mit `"fits"`, einem Hinweis für die Moderation.
* **sich etwas an einer Seite notieren:** ein Plugin antwortet auf ein Ereignis einer Seite (oder eine Aktion einer
  Seite) mit einer `note`, einem kurzen Text mit Link und eigenen Daten (etwa der ID der Ausschreibung in einer
  Jobbörse), oder mit `forget`. Camus bewahrt die Notiz auf (`plugin_data`, `/<plugin>/notes/<site>.json`), gibt sie
  jedem späteren Ereignis und jeder Aktion der Seite mit, und der Editor der Seite zeigt sie. Eine Notiz kann einen
  `state` sagen: `done`, `pending`, `todo` (die Redaktion soll selbst etwas tun, etwa ein Formular ausfüllen),
  `rejected` oder `failed`; die letzten drei sind Hinweise (Art `channel`) und, als Antwort auf ein Ereignis, eine
  Aufgabe für die Person, die veröffentlicht hat, die von selbst erledigt ist, sobald die Notiz etwas anderes sagt. Das
  Audit verzeichnet jede Notiz, die sich geändert hat (`plugin.note`, ohne ihren Text).
* **ein Kanal sein:** ein Ort außerhalb von Camus, an den die Redaktion Seiten sendet, einzeln oder einen Ordner auf
  einmal: ein Veranstaltungskalender der Region, ein Ticketshop, eine Jobbörse woanders (`channel` im Manifest, mit den
  Typen der Seiten, die er annimmt, und den Feldern, die die Redaktion für jede Seite ausfüllt, etwa eine Kategorie).
  Der Editor einer Seite hat einen Abschnitt **Kanäle**, der Inhalt eines Ordners eine Schaltfläche **Kanäle …**; was
  sie wählen, liegt in den Metadaten (`channels: {regiocal: {category: Concert}}` sendet mit Werten, `true` sendet,
  `false` nicht; eine Seite nimmt die Wahl des nächsten Ordners über ihr und die Werte aller) und gilt, sobald es
  veröffentlicht ist. Der Kanal hört nur von den Seiten, die an ihn gehen, und von keiner Veranstaltung, die vorbei ist:
  Eine, die ab jetzt gesendet wird, ist für ihn veröffentlicht, eine, die nicht mehr gesendet wird, zurückgezogen, eine,
  deren Werte sich geändert haben, geändert; jede mit den Werten (`page.channel`) und dem, was schema.org über sie sagt
  (`page.jsonld`: ein Event als `Event` mit Ort, Adresse, Koordinaten, Angeboten, Veranstalter, Bild mit Urheber und
  Lizenz, den Terminen einer Serie). Unter **Plugins** listet eine Übersicht die Seiten, die an jeden Kanal gehen, und
  wie weit sie dort sind. Ein Ziel, das Seiten nur über ein Formular annimmt, bekommt in der Notiz ein **Blatt**: jedes
  Feld seines Formulars, jeden Wert so, wie das Formular ihn will, den die Redaktion dort Stück für Stück einfügt (**Von
  Hand eintragen …**). Ein Ziel, das abholt, was an es gesendet wird (`feed` im Kanal), liest es von den Live-Servern,
  die das Plugin ausführen, unter `/-/channels/<name>.ics` (die kommenden Veranstaltungen) und `.jsonld`
  (schema.org). Ein Ziel kann Werte für Felder der Seite zurückgeben (`proposals` in der Notiz, etwa die Adresse des
  Shops, den ein Ticketverkäufer angelegt hat): Der Editor der Seite bietet jeden mit **Übernehmen** an, das ihn ins
  Formular setzt, zum Speichern und Veröffentlichen wie sonst. Ein Ticketshop kann sagen, wie es um die Tickets einer
  Seite steht (`availability` im Kanal): Die Ansichten einer Veranstaltung zeigen **Ausverkauft** oder **Nur noch 12
  Tickets**, bei jeder Anfrage gefragt auf den Live-Servern, die das Plugin ausführen, und etwa eine Minute aufbewahrt.
* **Aktionen anbieten:** Knöpfe in der Redaktionsoberfläche, für eine Site, die das Plugin nutzt: unter **Plugins** für
  die Site (`context: site`) oder im Editor einer Seite der genannten Typen (`context: page`, `page_types`), mit
  Feldern, die man ausfüllt, einer Frage vor dem Start und der Rolle, die es braucht: `editor` (wer in der Site
  arbeitet), `publisher` (wer sie veröffentlicht, der Standard) oder `admin`. Das Plugin antwortet mit einer Meldung
  und einem Link, wo man mehr liest. Eine Aktion einer Seite bekommt die Seite, wie sie live ist; eine Seite, die noch
  nicht live ist, kommt nur mit Adresse, Typ und Titel (`live: false`), damit nichts hinausgeht, das niemand
  freigegeben hat.
* **zeigen, was es tut:** eigene Seiten unter **Plugins** (`views`) und Karten im Dashboard, als Daten beschrieben, die
  Camus zeichnet (Überschriften, Kennzahlen, Hinweise, Listen, Tabellen, Links, Knöpfe und Formulare seiner Aktionen);
  siehe [*Ansichten und Karten*](#ansichten-und-karten).
* **Einstellungen je Site haben:** Felder im Dialog einer Site (Sites), gespeichert in ihrer Definition; das Plugin
  bekommt sie mit jedem Ereignis, jeder Aktion, jedem Aufruf einer Funktion und jeder Anfrage an eine Route.
* **den Templates geben, was es jetzt weiß:** eine **Funktion** antwortet einem Template, während die Seite rendert, für
  die Site der Seite und in ihrer Sprache: das Wetter an einem Ort, die freien Plätze einer Veranstaltung
  (`{{ with .Env.Plugin "weather" "day" (dict "date" .Fields.start) }}…{{ end }}`, siehe *Funktionen und Routen auf den
  Live-Servern*).
* **Besuchern selbst antworten:** eine **Route** ist ein Teil der Adressen unter `/-/plugins/<name>/` einer Site,
  die das Plugin nutzt, an dem die Live-Server die Anfragen der Besucher an das Plugin weitergeben: ein Formular, das an
  ein anderes System geht, ein Widget, das im Browser nach Daten fragt, ein Webhook.
* **für den KI-Dienst antworten:** das Plugin, das `ai.plugin` der Konfiguration nennt (oder `ai.functions`, für
  einzelne Funktionen), beantwortet die Anfragen der KI-Unterstützung der Redaktionsoberfläche (Übersetzen, Schreiben,
  Bilder beschreiben, der Hilfe-Assistent) mit einem Sprachmodell seiner Wahl (`ai` im Manifest, mit dem Modell; siehe
  [AI.de.md](AI.de.md)).

```json
{"specversion": "1.0", "id": "r-20261105-0930@20261105T093012.000Z", "source": "https://editorial.example.org",
 "type": "camus.release.live", "time": "2026-11-05T09:30:12Z", "datacontenttype": "application/json",
 "data": {"release": "r-20261105-0930", "previous": "r-20261104-1712", "at": "2026-11-05T09:30:12Z", "by": "ada",
   "sites": [{"name": "demo", "base_url": "https://example.org", "hosts": ["example.org"], "tag": "camus-site-demo",
     "settings": {"zone_id": "0123…"}, "paths": ["/", "/news", "/news/summer-fair", "/media/poster.jpg"],
     "tags": ["camus-0f3a9c21d4b7", "camus-5e81aa0c93f2", "camus-site-demo-every", "…"]}]}}
```

```json
{"specversion": "1.0", "id": "r-20261105-0930@20261105T093012.000Z:demo:/jobs/treasurer", "type": "camus.page.published",
 "subject": "demo:/jobs/treasurer", "data": {"release": "r-20261105-0930", "at": "2026-11-05T09:30:12Z", "by": "ada",
   "site": {"name": "demo", "base_url": "https://example.org", "settings": {"board": "lindenhain"}},
   "page": {"url": "/jobs/treasurer", "link": "https://example.org/jobs/treasurer", "type": "job", "title": "Treasurer",
     "language": "en", "fields": {"location": "Clubhouse", "employment": "volunteer", "apply_url": "mailto:board@…"},
     "meta": {"date": "2026-10-01"}, "live": true}}}
```

### Rechte

Camus gibt einem Plugin nur, was ein Administrator ihm gewährt hat, ein Recht nach dem anderen: was sein Manifest über
seine Rechte hinaus nennt, zeigt der Server nicht, und davon hört das Plugin nicht. Die Rechte ergeben sich aus dem
Manifest:

| Recht | das Plugin | sein Manifest verlangt es mit |
|---|---|---|
| `release` | hört, was live ging: die Adressen, die sich änderten, die Cache-Tags | dem Ereignis `camus.release.live` |
| `pages` | hört von den Seiten, die alle sehen dürfen, wie Besucher sie sehen, der Typen, die sein Umfang nennt (oder jedes Typs) | den Ereignissen `camus.page.*`, mit ihren `page_types` |
| `checks` | prüft die Seiten, die alle sehen dürfen, der Typen, die sein Umfang nennt (oder jedes Typs), bevor ein Release live geht, das sie hinzufügt oder ändert, und kann es aufhalten | `checks`, mit ihren `page_types` |
| `forms` | nimmt die Einträge der Formulare, deren Redakteure sie an die Plugins geben: personenbezogene Daten | dem Ereignis `camus.form.entry` |
| `comments` | hört von den Kommentaren der Besucher der Sites, die es nutzen, und von dem, was aus ihnen wird, unter den Namen ihrer Schreiber: personenbezogene Daten; darf einen neuen Kommentar als Spam ablehnen | den Ereignissen `camus.comment.*` |
| `channel` | ist ein Kanal: die Redakteure schicken ihm Seiten, von denen es mit den Werten hört, die sie setzen; sein Umfang: `feed` (die Live-Server stellen diese Seiten für es bereit), `availability` (die Seiten zeigen, wie es um ihre Tickets steht) | `channel`, mit den Ereignissen seiner Seiten |
| `actions` | bietet in der Redaktionsoberfläche den Rollen Aktionen an, die sein Umfang nennt, und erfährt, wer sie startet | `actions`, mit ihrer `role` |
| `views` | zeigt eigene Seiten in der Redaktionsoberfläche und Karten im Dashboard den Rollen, die sein Umfang nennt, als Daten, die Camus zeichnet, und erfährt, wer sie öffnet | `views`, mit ihrer `role` |
| `functions` | liefert den Templates, was seine Funktionen antworten | `functions` (außer der von `availability`) |
| `routes` | antwortet Besuchern unter `/-/plugins/<plugin>/` der Sites, die es nutzen | `routes` |
| `schedules` | hört von den Zeiten seiner Zeitpläne (`camus.schedule`), mit den Sites, die es nutzen, und ihren Einstellungen | `schedules` |
| `store` | legt eigene Dokumente in Camus ab, die es über die API von Camus liest und schreibt | `store` |
| `network` | erreicht die Hosts, die sein Umfang nennt, im Internet, über den Proxy von Camus (siehe [*Das Netz*](#das-netz)) | `network`, mit seinen Hosts |

Unter **Plugins** sagt die Spalte **Rechte** der Tabelle der Plugins, wie viele der Rechte, die ein Plugin verlangt,
nicht gewährt sind. Ihr Dialog nennt jedes mit dem, was es umfasst, ob, wann und von wem es gewährt wurde, und daneben
**Gewähren** oder **Entziehen**; **Alle gewähren** gewährt alle, die es verlangt. Eine Gewährung umfasst, was das Plugin
in diesem Moment verlangt. Ein aktualisiertes Plugin, das mehr verlangt (die Seiten eines weiteren Typs, eine Aktion für
Redakteure, wo es sie für Veröffentlichende hatte, den Feed seines Kanals, einen weiteren Host), behält, was es hatte,
und der Dialog zeigt das Recht *zum Teil gewährt*, bis ein Administrator es neu gewährt; das Log sagt, was es darüber
hinaus verlangt (`the plugin asks for rights it was not granted`). Ein Recht zählt ab seiner Gewährung: das Plugin hört
von dem, was von da an geschieht, nicht von dem, was vorher geschah. Ein Ereignis, das wartete, während sein Recht
entzogen wurde, geht nicht hinaus: es kommt zu denen, die das Plugin nicht annahm, und ein Administrator sendet es
erneut, sobald das Recht wieder gewährt ist, oder verwirft es. Das Audit hält jede Gewährung fest (`plugin.grant`, mit
der ID und der Version des Plugins und dem Umfang) und jedes entzogene Recht (`plugin.withdraw`).

Die Gewährungen liegen neben den Releases (`plugin-rights.json` in `publish.dir`), wo der Redaktionsserver sie schreibt
und jeder Server sie liest, alle zehn Sekunden: ein Live-Server beantwortet eine Route und ruft eine Funktion nur,
solange das Recht gilt, welches Release er auch ausliefert, und ein Rollback bringt kein Recht zurück. Eine Gewährung
gilt für das Plugin, für das sie gemacht wurde (die `id` seines Manifests): ein anderes Programm unter demselben Namen
in der Konfiguration hat keines seiner Rechte.

Für GitOps gewährt die Konfiguration Rechte vorab (`rights`, siehe oben), jedes mit allem, was es umfasst: die Seiten
jedes Typs, die Aktionen und die Ansichten jeder Rolle, einen Kanal mit seinem Feed und seiner Verfügbarkeit, jeden
Host, den das Plugin verlangt. Die UI kann diese nicht entziehen.

Der KI-Dienst ist kein Recht der Tabelle: Ein Plugin bekommt seine Anfragen nur, weil `ai.plugin` oder `ai.functions` es
nennt, in der Konfiguration des Servers, und kein anderes Plugin bekommt sie, was sein Manifest auch sagt. Was sie
enthalten (die Texte von Seiten, Bilder, für den Hilfe-Assistenten die Beschreibung einer Site), entscheiden die Sites,
die nennen, wofür sie den Dienst nutzen (siehe [AI.de.md](AI.de.md)).

Was die Rechte nicht begrenzen, ist, was das Programm selbst tut. Ein Plugin im Container (`exec`) läuft als der
Benutzer des Servers, den [*Die Sandbox*](#die-sandbox) an das hält, was es braucht, und an die Hosts seines Rechts
`network`, so weit das System es zulässt (siehe [*Das Netz*](#das-netz)); ein Sidecar oder ein Dienst ist durch einen
eigenen Container getrennt, dessen Reichweite eine Network Policy von Kubernetes begrenzt.

### Die Sandbox

Ein Plugin im Container (`exec`) läuft als der Benutzer des Servers. Damit es nicht alles kann, was der Server darf,
startet der Server es unter Linux in einer Sandbox, mit [Landlock](https://docs.kernel.org/userspace-api/landlock.html)
und, auf x86-64 und ARM64, einem Filter der Systemaufrufe (seccomp):

| sie hält | das Programm | der Kernel braucht |
|---|---|---|
| die Dateien | liest das System (die Programme und Bibliotheken unter `/usr`, die Zertifikate, die Einstellungen des Netzes und der Zeitzonen) und was `sandbox.read` nennt; schreibt nur in einem eigenen Verzeichnis und in dem, was `sandbox.write` nennt, und führt nichts aus, was es schrieb | Landlock (Linux 5.13) |
| die Prozesse | erreicht keinen anderen Prozess: weder den Speicher noch die Umgebung des Servers (`/proc`), noch ihre Signale | Landlock 6 (Linux 6.12), oder Landlock mit dem Filter |
| die Ports | öffnet keinen TCP-Port zum Lauschen, verbindet sich mit keinem außer dem des Proxys von Camus und legt keinen Socket von UDP oder einem anderen Protokoll an (etwa Multipath TCP) | Landlock 4 (Linux 6.7) mit dem Filter |
| das Netz | hat ein eigenes Netz, in dem nichts ist als der Proxy von Camus (siehe [*Das Netz*](#das-netz)) | Namensräume der Benutzer und des Netzes, die der Container es anlegen lässt |

Das Programm gewinnt außerdem keine Rechte (ein Programm mit setuid läuft ohne sie), hat keine Capabilities, schreibt
keinen Core-Dump und läuft in einer eigenen Session und Prozessgruppe; wo der Filter die Signale hält, nennt es keinen
anderen Prozess als den, an den die Signale einer Datei gehen (`F_SETOWN`). Sein Verzeichnis ist sein `HOME` und sein
`TMPDIR`, das der Server bei seinem Start anlegt und beim Beenden entfernt; ein `HOME` oder `TMPDIR`, das `env` setzt,
bleibt. Installiert werden muss dafür nichts: Der Server startet sich selbst noch einmal, richtet die Sandbox ein und
macht dem Programm Platz, das den Prozess behält, und den Server als seinen Elternprozess.

Von den Einstellungen des Netzes liest es `/etc/resolv.conf` und, wo das ein Link nach `/run` ist (systemd-resolved,
resolvconf, NetworkManager), das Verzeichnis, auf das er zeigt: Sein Verwalter ersetzt die Datei durch eine neue, wenn
sich die Namensserver ändern, und ein Programm, das nur die alte lesen könnte, löste keinen Namen mehr auf, bis es neu
gestartet würde. Wo etwas `/etc/resolv.conf` selbst ersetzt, liest ein Programm die neue erst nach einem Neustart.

```yaml
# camus.yaml
plugins:
  cloudfront:
    exec: /camus-cloudfront
    pass_env: ["AWS_*"]
    sandbox:
      # mode: required                  # nur starten, wo das System die Dateien und die Prozesse hält; off: keine Sandbox
      read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]   # das Token der Rolle des Pods (IRSA)
      # write: [/data/cloudfront]       # ein Verzeichnis, das es über einen Start des Servers hinaus behält
      # network: ["169.254.170.23"]     # Hosts, die es unter einer privaten Adresse erreicht (siehe Das Netz)
```

Ohne `mode` hält der Server ein Programm, so weit das System es kann, und startet es ohne Sandbox, wo das System es
nicht kann, mit einer Warnung im Log (`the plugin runs without a sandbox: this system cannot hold it`, mit dem Grund);
unter macOS, das kein Landlock hat, als Hinweis. Mit `mode: required` startet der Server nicht, wo das System weder die
Dateien noch die Prozesse hält; mit `mode: off` läuft das Programm ohne, für ein Programm, das mehr braucht, als `read`,
`write` und `network` nennen können. `read` und `write` nehmen absolute Pfade, die es geben muss. Unter **Plugins** sagt
die Spalte **Läuft** von jedem Plugin im Container, wie seine Sandbox es hält: *in einer Sandbox*, *Sandbox zum Teil*
mit dem, was sie auf diesem System nicht hält, oder *keine Sandbox* mit dem Grund, und welche Hosts die Konfiguration es
außerdem erreichen lässt.

Wo sie weniger hält: Ein Kernel ohne Landlock, oder einer, der es nicht einschaltet (der Boot-Parameter
`lsm=…,landlock`), hält nichts; ein Container, dessen Filter der Systemaufrufe die Aufrufe von Landlock nicht kennt,
verweigert sie und hält dann ebenfalls nichts. Die Kernel der verwalteten Kubernetes-Dienste, die noch bei Linux 6.1
sind, halten die Dateien und, über den Filter, die Prozesse, aber nicht die Ports. Das eigene Netz braucht einen
Container, der ein Programm Namensräume anlegen lässt, was die Filter der Systemaufrufe von Docker und Kubernetes nicht
tun (siehe [*Das Netz*](#das-netz)). Was sie nirgends hält: wie viel Prozessor und Speicher das Programm nimmt, was die
Grenzen des Containers für den Server und seine Plugins zusammen halten; und die Unix-Sockets des Systems, die Landlock
nicht hält: Das Programm verbindet sich mit jedem Socket unter einem Pfad, den der Benutzer des Servers schreiben darf
(dem von Docker etwa, wo der Benutzer in dessen Gruppe ist), und, vor Landlock 6 und ohne eigenes Netz, mit denen im
abstrakten Namensraum. Der Benutzer des Servers sollte deshalb keinen Socket erreichen, der mehr tut, als das Programm
darf (ein Container hat keinen Socket des Hosts, außer einem, der in ihn eingehängt ist).

### Das Netz

Ein Plugin nennt die Hosts, die es erreicht, in seinem Manifest (`network`), und ein Administrator gewährt sie als das
Recht `network`, wie jedes andere Recht (siehe [*Rechte*](#rechte)); `rights: [network]` in der Konfiguration gewährt
jeden Host, den es verlangt. Ein Host wird in einer dieser Formen geschrieben:

| Host | steht für |
|---|---|
| `api.example.com` | diesen Namen, in Kleinbuchstaben, ohne Punkt am Ende |
| `*.example.com` | jeden Namen unter `example.com`, nicht `example.com` selbst |
| `*` | jeden Host im Internet |
| `203.0.113.7`, `[2001:db8::1]` | diese Adresse; eine von IPv6 in Klammern, in ihrer kürzesten Form |
| `api.example.com:8443` | mit einem Port: nur diesen Port; ohne einen steht ein Host für 443 und 80 (HTTPS und HTTP) |

Ein Manifest nennt höchstens 32 Hosts. In Go macht `plugin.HostOf` den Host einer Adresse (`HostOf(baseURL)`), wie die
Plugins, die mit Camus kommen, es für die Adresse ihrer API tun.

Wo der Server ein Plugin in seiner Sandbox laufen lässt, startet er einen **Proxy** für es, über den das Programm das
Netz erreicht: einen Proxy von HTTP, der HTTPS durchtunnelt (`CONNECT`) und HTTP weiterleitet, mit einem eigenen
Passwort, das sich bei jedem Start ändert. Das Programm findet ihn in `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`,
`https_proxy` und `CAMUS_PLUGIN_PROXY`, an Stelle des Proxys aus der Umgebung des Servers. Der Proxy lässt durch:

* **die gewährten Hosts**, nur im Internet: Er verbindet sich mit einer Adresse, die weder das Loopback noch ein
  privates, link-lokales oder sonst besonderes Netz ist, und prüft die Adresse, mit der er sich verbindet, nicht den
  Namen, damit ein Name, der ins Netz des Servers zeigt (DNS-Rebinding), nicht an ihm vorbeikommt. Ein Plugin, das `*`
  verlangt, erreicht das Internet, nicht das Netz des Servers.
* **die Hosts von `sandbox.network`** in der Konfiguration, unter jeder Adresse: die, die der Betreiber das Programm im
  Netz des Servers erreichen lässt, etwa Ollama auf derselben Maschine oder einen Dienst im Cluster.

Alles andere weist er mit `403` ab, und das Log sagt es (`the plugin may not reach a host`, mit dem Host, höchstens
einmal in der Minute für jeden). Da es ein Proxy von HTTP ist, muss ein Client ihn nutzen: `net/http` von Go,
`requests` und `urllib` von Python, curl und die meisten anderen lesen die Variablen von selbst; Node.js braucht
`NODE_USE_ENV_PROXY=1` (Version 24) oder einen eigenen Agent. Ein anderes Protokoll über TCP geht durch einen Tunnel
(`CONNECT`), wo der Client einen aufbauen kann, zu dem Port, den der Host nennt. Namen löst das Programm nicht selbst
auf: das tut der Proxy.

`net/http` von Go geht zu `localhost` und zum Loopback ohne den Proxy, wo es in der Sandbox nichts erreichte; das Paket
`plugin` schickt jede Anfrage von `http.DefaultTransport` über den Proxy (und `plugin.Proxy` ist diese Regel für einen
eigenen Transport). Ein Programm in einer anderen Sprache nutzt `CAMUS_PLUGIN_PROXY` auch für diese Adressen.

```yaml
# camus.yaml
plugins:
  openai:
    exec: /camus-ai-openai
    env: {OPENAI_BASE_URL: http://localhost:11434/v1}
    sandbox: {network: ["localhost:11434"]}   # Ollama auf der Maschine des Servers: kein Host im Internet
  bedrock:
    exec: /camus-ai-bedrock
    pass_env: ["AWS_*"]
    rights: [network]                         # bedrock-runtime.<region>.amazonaws.com, wie sein Manifest verlangt
    sandbox: {network: ["169.254.169.254"]}   # die Rolle der Instanz (EC2), von ihrem Metadatendienst
```

Die Rolle einer EC2-Instanz kommt von ihrem Metadatendienst (`169.254.169.254`), die eines Tasks von ECS von
`169.254.170.2`, die von EKS Pod Identity von `169.254.170.23`: Adressen des Netzes des Servers, die ein Plugin nur
erreicht, wo `sandbox.network` sie nennt. Mit der Rolle eines Pods (IRSA) verlangen die Plugins von Camus den STS ihrer
Region selbst und lesen das Token, wo `sandbox.read` es nennt.

Wie die Sandbox das Programm an den Proxy hält, hängt vom System ab:

* **Ein eigenes Netz** (die Spalte **Läuft** nennt *das Netz jenseits des Proxys* unter dem, was sie hält): Das
  Programm läuft in einem Namensraum des Netzes, in dem nichts ist als sein Loopback, an dem der Proxy lauscht
  (`127.0.0.1:3128`). Es hat keinen Weg hinaus, keine Namensserver und keine Adresse des Servers. Das braucht einen
  Container, der ein Programm Namensräume der Benutzer und des Netzes anlegen lässt: eine Maschine oder eine VM, oder
  einen Container, dessen Filter der Systemaufrufe sie erlaubt (`seccompProfile: Unconfined`, oder ein eigenes Profil).
  Die Filter, die Docker und Kubernetes von Haus aus nutzen (`RuntimeDefault`, das das Helm-Chart setzt), verweigern
  sie, und ebenso Ubuntu ab 24.04, sofern AppArmor den Server sie nicht anlegen lässt
  (`kernel.apparmor_restrict_unprivileged_userns`).
* **Landlock 4 mit dem Filter** (Linux 6.7), wo das Programm kein eigenes Netz hat: Der Proxy lauscht an einem Port des
  Loopbacks des Servers, und das Programm verbindet sich nur mit diesem Port, öffnet keinen zum Lauschen und legt
  keinen Socket von UDP an, sodass es keine Namen auflöst und keinen Host am Proxy vorbei erreicht. Landlock kennt
  Ports, keine Adressen: einen Host im Internet, der am selben Port lauscht wie der Proxy, bei jedem Start einem
  anderen, könnte das Programm erreichen, was die Spalte **Läuft** als *das Netz jenseits des Proxys* nicht gehalten
  zeigt.
* **Keine Sandbox** (macOS, ein Kernel ohne Landlock oder älter als 6.7, `mode: off`): kein Proxy; das Programm
  erreicht, was der Server erreicht, was auch gewährt ist. Das Recht sagt, was ein Plugin verlangt, die Sandbox hält es
  daran.

Der Proxy verbindet sich selbst mit den Hosts: Wo der Server das Internet nur über einen eigenen Proxy erreicht (sein
`HTTP_PROXY`), erreicht ein Plugin in einer Sandbox es noch nicht; `mode: off` lässt ein solches Plugin den Proxy des
Servers nutzen, ohne Sandbox.

### Zustellung

Die Ereignisse warten in einem Postausgang je Plugin (`plugin_data`), der einen Neustart übersteht, und gehen
nacheinander hinaus, *mindestens einmal*: die `id` bleibt jedes Mal dieselbe, ein Plugin erkennt also, was es schon
gehört hat. Ein Ereignis geht hinaus, sobald jeder Live-Server das neue Release ausliefert, damit etwa ein CDN nicht
noch einmal die alten Seiten holt: sofort, wenn der Redaktionsserver es den Live-Servern mitteilt und jeder antwortet,
dass er es ausliefert (siehe [*Live-Server erfahren von jedem
Release*](OPERATIONS.de.md#live-server-erfahren-von-jedem-release)), sonst nach dreimal `live.poll_interval`. Antwortet
ein Plugin mit 2xx, hat es das Ereignis angenommen; 408, 425, 429, 5xx und ein Fehler des Netzes heißen „später noch
einmal“ (nach 1, 2, 4 … Minuten, höchstens eine Stunde Abstand, höchstens einen Tag lang); jedes andere 4xx heißt nie.
Was ein Plugin nicht angenommen hat, bleibt erhalten (die letzten 100): ein Administrator sieht es unter **Plugins** und
sendet es erneut oder verwirft es. Ein Plugin, das weg war, hört dort weiter, wo es aufhörte: die Releases, die
dazwischen live gingen, kommen als ein Ereignis, mit dem, was sich seit dem zuletzt gehörten änderte; ein neues Plugin
hört ab dem nächsten Release. Die Ereignisse der Seiten eines Releases kommen nach `camus.release.live`, die
zurückgezogenen zuerst (eine verschobene Seite wird an ihrer alten Adresse zurückgezogen, bevor sie an ihrer neuen
veröffentlicht wird), jedes mit dem Subject `<site>:<adresse>`. Eine Seite, die zu ihrem Zeitpunkt vom Netz geht, wird
zu diesem Zeitpunkt zurückgezogen, sofort: Die Live-Server folgen der Uhr, nicht einem Release; der Redaktionsserver
sieht dann nach, auch wo `live.poll_interval` länger ist. Eine Seite, deren Zeitpunkt vorbei ist, wenn ihr Release live
geht, wird nie veröffentlicht. Der Eintrag eines Formulars geht hinaus, sobald der Redaktionsserver ihn findet, mit dem
Subject `<site>:<adresse der Formularseite>`.

### Das Protokoll

Ein Plugin beantwortet diese Anfragen (die der Funktionen und Routen, wo sein Manifest sie nennt, die des KI-Dienstes,
wo `ai.plugin` oder `ai.functions` das Plugin nennt); der Server schickt bei jeder `Authorization: Bearer <token>` mit
(bei `exec` ein Token, das er sich für jeden Start ausdenkt, bei `url` das aus `token_file` oder `token_env`):

| Anfrage | |
|---|---|
| `GET /v1alpha1/manifest` | das Manifest, jede Minute erfragt: ob das Plugin antwortet, und was ein aktualisiertes jetzt anbietet |
| `GET /v1alpha1/health` | 2xx, solange es ihm gut geht, für die Probes eines Sidecars oder Dienstes |
| `POST /v1alpha1/events` | ein CloudEvent im strukturierten Modus (`application/cloudevents+json`); auf ein Ereignis einer Seite darf das Plugin `{"note": {"text", "link", "data"}}` oder `{"forget": true}` antworten |
| `POST /v1alpha1/actions/{id}` | `{"action", "site": {name, title, base_url, hosts, settings}, "user": {id, name}, "params", "page"}` → `{"message", "link", "note", "forget"}` |
| `POST /v1alpha1/functions/{name}` | `{"function", "site", "language", "args"}` → `{"value", "max_age"}`; 422 für Argumente, mit denen es nichts anfangen kann |
| `POST /v1alpha1/routes` | `{"site", "method", "path", "query", "headers", "body"}` → `{"status", "headers", "body"}` (die Bodys in Base64) |
| `POST /v1alpha1/ai/complete` | `{"messages": [{"role", "parts": [{"text"}, {"image"}, {"call"}, {"result"}]}], "json", "temperature", "tools"}` → `{"text", "calls", "model", "usage"}` |
| `POST /v1alpha1/ai/stream` | dasselbe, Stück für Stück beantwortet: Zeilen mit JSON (`application/x-ndjson`), `{"delta"}` für jedes Stück des Texts, dann `{"response"}` ohne den Text, oder `{"error"}` |

Ein Programm, das der Server startet, findet in `CAMUS_PLUGIN_LISTEN`, wo es lauschen soll (`unix:/pfad` oder eine
TCP-Adresse), und in `CAMUS_PLUGIN_TOKEN` sein Token. In Go erledigt das alles das Paket
`github.com/camus-cms/camus/plugin`, ein Modul für sich in `plugin/`, das nichts als die Standardbibliothek braucht:

```go
func main() {
	plugin.Serve(&plugin.Plugin{
		Manifest: plugin.Manifest{API: plugin.APIVersion, ID: "hello", Version: "1.0.0", Title: "Hello",
			Events:  []plugin.Subscription{{Type: plugin.EventReleaseLive}},
			Actions: []plugin.Action{{ID: "greet", Context: plugin.ContextSite, Label: "Greet", Role: plugin.RoleEditor}}},
		OnEvent: func(ctx context.Context, event plugin.Event) error {
			var live plugin.ReleaseLive
			if err := event.Decode(&live); err != nil {
				return err // ein dauerhafter Fehler: das Ereignis wird nicht erneut gesendet
			}
			return nil // nil: angenommen; ein anderer Fehler: später erneut; plugin.Permanent(err): nie
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"greet": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: "Hello, " + req.User.Name}, nil
			},
		},
	})
}
```

`OnPage` nimmt die Ereignisse der Seiten, mit dem, was sich das Plugin notieren darf:

```go
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, nil // abnehmen, mit page.Page.Note.Data["id"]
	}
	apply := page.Site.Resolve(page.Page.Text("apply_url")) // "ref:/contact" → https://example.org/contact
	…
	return plugin.EventReply{Note: &plugin.Note{Text: "Posted", Link: url, Data: map[string]string{"id": id}}}, nil
},
```

`AIComplete` und `AIStream` beantworten die Anfragen des KI-Dienstes, für ein Plugin, dessen Manifest `AI` nennt
(`cmd/camus-ai-openai` ist eines). Dasselbe Programm läuft als Sidecar oder Dienst mit `CAMUS_PLUGIN_LISTEN=:9301` und
`CAMUS_PLUGIN_TOKEN` aus einem Secret. In einer anderen Sprache ist ein Plugin ein HTTP-Server mit diesen Anfragen.
[*Dein erstes Plugin, Schritt für Schritt*](#5-dein-erstes-plugin-schritt-für-schritt) zeigt, wie man ein Plugin
schreibt, mit einem Beispiel in Go und demselben in Python; `plugin/openapi.yaml` ist das Protokoll als OpenAPI.

### Funktionen und Routen auf den Live-Servern

Ein Plugin mit `live: true` läuft auch auf den Live-Servern, auf dieselbe Weise (ein Kindprozess jedes Live-Servers, ein
Sidecar in seinem Pod, oder ein Dienst für alle), aber nur für seine Funktionen und Routen: Ein Live-Server gibt ihm
keine Ereignisse und zeigt keine Aktionen. Eine Funktion nennt im Manifest, wie lange ihre Antworten gelten (`max_age`,
in Sekunden, Standard 60, höchstens ein Tag; eine einzelne Antwort darf anderes sagen) und wie viel länger eine
einspringen darf, solange das Plugin keine neue geben kann (`stale`, Standard so lange wie `max_age`, `-1` gar nicht):

```go
Manifest: plugin.Manifest{…,
	Functions: []plugin.Function{{Name: "seats", MaxAge: 30, Stale: 300}},
	Routes:    []plugin.Route{{Path: "/reserve", Methods: []string{"POST"}}, {Path: "/seats"}}},
Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
	"seats": func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
		left, err := box.Seats(ctx, req.Site.Settings["shop"], req.Arg("event"))
		return plugin.FunctionResult{Value: map[string]any{"left": left}}, err // plugin.Permanent(err): ein unbrauchbares Argument
	},
},
OnRoute: func(ctx context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	… // req.Site, req.Method, req.Path ("/reserve"), req.Query, req.Headers, req.Body
	return plugin.RouteResponse{Status: 303, Headers: map[string]string{"Location": "/thanks"}}, nil
},
```

```html
{{ with .Env.Plugin "tickets" "seats" (dict "event" .Fields.ticket_id) }}<p>{{ .left }} seats left</p>{{ end }}
{{ if .Env.UsesPlugin "tickets" }}<form method="post" action="{{ .Env.Site.FunctionPath "plugins/tickets/reserve" }}">…</form>{{ end }}
```

* **Eine Funktion** beantwortet `.Env.Plugin "<plugin>" "<funktion>" (dict …)`: den Wert, wie das Plugin ihn gibt (einen
  Text, eine Zahl, eine Liste, eine Map), für die Site der Seite mit ihren Einstellungen, in der Sprache der Seite; die
  Maps der Argumente werden zusammengeführt. Ein Template zeigt ihn mit `with`, damit die Seite an seiner Stelle nichts
  zeigt, wo es keinen gibt: wo die Site das Plugin nicht nutzt (`.Env.UsesPlugin` sagt, ob sie es tut), der Server es
  nicht betreibt oder es nicht rechtzeitig etwas gibt. Eine Seite wartet höchstens `function_timeout` (Standard 2 s) und
  scheitert nie an einem Plugin. Eine Antwort bleibt auf dem Server für jedes Rendering, das dasselbe fragt (das Plugin,
  die Funktion, die Site und ihre Einstellungen, die Sprache, die Argumente), für ihr `max_age`, und die Seite, die sie
  zeigt, nicht länger (der Cache und `Cache-Control` folgen ihr, siehe [*Zeitbewusster
  Cache*](SITES.de.md#events-veranstaltungen)); Aufrufe, die zugleich dasselbe fragen, machen einen Aufruf des Plugins.
  Solange das Plugin scheitert, springt die Antwort davor für `stale` ein; eine Funktion, die scheiterte, wird 10
  Sekunden nicht wieder aufgerufen, auch nicht, solange das Plugin nicht antwortet, und die Seite wird dann neu
  gerendert. Eine Funktion, die ablehnt, was ein Aufruf fragt (4xx), gibt diesem Aufruf für ihr `max_age` nichts und
  beantwortet die anderen weiter. `.Env.Availability .Model` fragt die Kanäle, an die eine Veranstaltung geht, wie es um
  ihre Tickets steht (siehe [*camus-channel*](#12-camus-channel-ein-ort-anderswo-als-kanal)):
  `{{ with .Env.Availability .Model }}{{ if .sold_out }}Ausverkauft{{ else if .left }}Nur noch {{ .left }}{{ end }}{{ end }}`;
  nichts, wo kein Kanal, an den die Seite geht, es sagt.
* **Eine Route** nimmt die Anfragen der Besucher an `/-/plugins/<plugin><pfad>` einer Site an, die das Plugin nutzt, den
  längsten Pfad des Manifests, in dem die Adresse liegt (`/` für alle), mit seinen Methoden (Standard GET und HEAD; eine
  andere bekommt 405). Das Plugin bekommt die Site mit ihren Einstellungen, die Methode, den Pfad, die Query, die Header
  `Accept`, `Accept-Language`, `Content-Type`, `Origin` und `Referer` und die, die die Route nennt (`headers`, etwa die
  Signatur eines Webhooks), und den Body (höchstens 1 MiB, sonst 413); nie die Cookies oder die Zugangsdaten des
  Besuchers, damit eine Route nicht als der Besucher handelt: Sie ist öffentlich und verlangt selbst, was jemanden
  ausweist. Ihre Antwort geht mit Status und Body an den Besucher, und nur mit den Headern `Cache-Control` (Standard
  `no-store`), `Content-Disposition`, `Content-Language`, `Content-Type`, `Location` (eine Adresse der Site, oder
  `http(s)` eines anderen Hosts) und `Retry-After`; der Live-Server fügt seine eigenen hinzu (Sicherheit, `nosniff`) und
  legt jede Antwort in eine Sandbox (`Content-Security-Policy: sandbox allow-forms`) außer einer, die ein Browser zeigt,
  ohne ein Skript auszuführen (ein Bild, das kein SVG ist, Ton, Video, eine Schrift, Text, CSS, CSV, ein Kalender, JSON,
  PDF, Bytes zum Speichern): Niemand hat es freigegeben, also läuft darin kein Skript unter der Adresse der Site, wo es
  mit den Cookies des Besuchers handeln würde. Eine Antwort aus Teilen (`multipart/…`), deren jeden ein Browser als
  eigenes Dokument zeigen kann, ergibt 502. Eine Route, die mehr zu zeigen hat, schickt den Besucher auf eine Seite der
  Site (`Location`). Jeder Live-Server nimmt von einer Adresse höchstens `requests_per_minute` Anfragen an die Routen
  eines Plugins (Standard 60, sonst 429 mit `Retry-After`) und 32 zugleich (sonst 503); ein Plugin, das nicht antwortet
  oder nicht innerhalb seines `timeout`, ergibt 502 oder 504.
* **Der Redaktionsserver** ruft die Funktionen auch in seiner Vorschau auf, damit Redakteure sehen, was Besucher sehen;
  die Routen gibt es nur auf den Live-Servern.

### Nicht Teil des Releases

Was eine Funktion oder eine Route gibt, entsteht bei der Anfrage, durch ein Programm außerhalb von Camus, und ist
deshalb nichts von dem, was Camus sonst für jede Seite festhält: Es steht nicht im Release, niemand hat es freigegeben
(das Vier-Augen-Veröffentlichen deckt das Template, das die Funktion aufruft, nicht, was sie antwortet), es steht nicht
in den Hashes des Releases und nicht in einem Siegel oder einer Kopie, die ein Programm, das auf Camus aufbaut, davon
macht, und der Audit-Server, der keine Plugins betreibt, zeigt die Seite ohne es. Ein Release hält kein HTML einer
Seite, die eine Funktion aufruft (siehe [*Das HTML der Seiten*](CONCEPTS.de.md#das-html-der-seiten)); das
Veröffentlichen protokolliert solche Seiten. Wo Regeln über Aufzeichnungen verlangen, dass, was Besuchern gezeigt wird,
freigegeben und als Nachweis aufbewahrt wird, darf eine Funktion nur zeigen, was beides nicht braucht (das Wetter, die
freien Plätze), und was aufbewahrt werden muss, kommt über Seiten und Releases. Ein Plugin, das als Dienst eines anderen
läuft oder einen fragt (Open-Meteo für *Wetter*), ist ein Dritter, dessen Ausfall die Seiten überstehen müssen, und das
tun sie: nichts oder die Antwort davor, nie ein Fehler. Die Ansicht *Plugins* sagt das für jedes Plugin mit Funktionen
oder Routen.

### Prüfungen vor einem Release

Ein Plugin mit `checks` in seinem Manifest und dem Recht `checks` sieht sich Seiten an, bevor sie live gehen: eine
rechtliche Prüfung, ob ein Artikel die Bedingungen dessen nennt, was er verspricht, eine Prüfung der Links zu anderen
Sites, des Impressums. Bevor ein Release übernommen, veröffentlicht oder zur Freigabe eingereicht wird, und bei der
Prüfung im Veröffentlichen-Dialog schickt Camus jeder Prüfung die Seiten der Sites, die das Plugin nutzen, die das
Release hinzufügt oder ändert, die alle sehen dürfen, der Typen der Prüfung, wie sie live gingen. Das Plugin antwortet
mit dem, was es fand, Seite für Seite:

* ein Befund, der **aufhält** (`"hold": true`), hält das Release auf, wie es ein Fehler der Barrierefreiheit in einer
  Site tut, die sie verlangt: Der Veröffentlichen-Dialog lehnt es ab und nennt das Plugin, die Prüfung, die Seite mit
  einem Link zu ihrem Editor, was falsch ist und wo man mehr dazu liest;
* die anderen sind **Hinweise**: Der Veröffentlichen-Dialog zeigt sie, und das Release darf gehen.

Ein Plugin, das fehlschlägt oder nicht innerhalb seines `timeout` antwortet (Standard 30 Sekunden), hält das Release
ebenfalls auf: Was es prüfen soll, darf nicht ungeprüft live gehen. Um ohne es zu veröffentlichen, entzieht ein
Administrator ihm das Recht `checks`, was das Audit festhält; beim nächsten Release, auf das das Plugin wieder
antwortet, gewährt der Administrator es neu. Seiten, die sich nicht ändern, werden nicht noch einmal geprüft, ebenso
wenig die Seiten der Sites, die das Plugin nicht nutzen. Die Prüfungen laufen allein auf dem Redaktionsserver und sehen
nichts, was ein Release nicht enthält: keine Entwürfe, keine verborgenen Seiten.

### Zeiten

Ein Plugin, das ab und zu etwas zu tun hat (jede Nacht Regeln neu holen, jede Viertelstunde eine Liste abgleichen),
nennt seine **Zeitpläne** in seinem Manifest, so, wie cron sie schreibt, statt einen eigenen Timer zu halten:
`{"name": "nightly", "cron": "30 3 * * *", "time_zone": "Europe/Berlin"}`. Mit dem Recht `schedules` hört es von jeder
Zeit als Ereignis `camus.schedule`, durch denselben Ausgang wie seine anderen Ereignisse, mindestens einmal, mit den
Sites, die es nutzen, und ihren Einstellungen. Der Redaktionsserver hält die Zeiten fest (`plugin_data`,
`/<plugin>/schedules.json`); war er zu einer Zeit nicht da, hört das Plugin von der letzten verpassten Zeit, einmal, mit
der Zahl aller verpassten (`missed`). Ein Zeitplan, der neu ist oder sich geändert hat, beginnt mit seiner nächsten
Zeit. Bei Replikas des Redaktionsservers schickt sie der aktive (siehe
[*Active/Passive*](OPERATIONS.de.md#activepassive)).

### Ein eigener Speicher

Ein Plugin, das einen Zustand hat (was es wo eingestellt hat, den Stand eines Abgleichs, was es schon geprüft hat),
legt ihn mit `store` in seinem Manifest und dem Recht `store` in Camus ab: **Sammlungen** von JSON-Dokumenten, jedes
Dokument unter einem Schlüssel. Camus legt ein Dokument in einer eigenen Datei in `plugin_data` ab
(`/<plugin>/store/<collection>/`), so lebt der Speicher dort, wo auch der Ausgang des Plugins liegt, in einem
Verzeichnis oder einem Bucket, und braucht keine Datenbank. Eine Sammlung nennt ihre **Indizes**: Felder auf der
obersten Ebene ihrer Dokumente, nach denen eine Abfrage sie auswählt und ordnet. Jedes Schreiben gibt einem Dokument
eine neue Version, und ein Schreiben kann sagen, welche Version es erwartet (`If-Match`) oder dass es noch keines geben
darf (`If-None-Match: *`), damit zwei Kopien eines Plugins einander nicht überschreiben.

Das Plugin liest und schreibt ihn über die **API von Camus**, mit demselben Token, das Camus ihm schickt:

* ein Programm, das Camus startet, findet sie in `CAMUS_API` (`unix:<ein Socket neben seinem eigenen>`);
* ein Sidecar oder ein Dienst erreicht sie am Redaktionsserver unter `/_camus/plugin-api/<plugin>/`; sein Betreiber
  setzt ihm `CAMUS_API` auf `https://<Redaktionsserver>/_camus/plugin-api/<plugin>`.

Nur der Redaktionsserver antwortet: Ein Live-Server hält nichts für die Plugins. Eine Sammlung fasst höchstens 10.000
Dokumente und 16 MiB, ein Dokument 64 KiB: Der Speicher ist für das, was ein Plugin von seiner Arbeit festhält, nicht
für seine Daten im Ganzen.

### Ansichten und Karten

Ein Plugin, das der Redaktion etwas zu zeigen hat (die Kommentare, die es als Spam zurückhielt, den Stand eines
Abgleichs, was es wo veröffentlicht hat), nennt in seinem Manifest **Ansichten** (`views`), und mit dem Recht `views`
zeigt Camus sie: jede als eigene Seite unter **Plugins**, verlinkt von der Karte des Plugins dort, unter
`#/plugins/<site>/<plugin>/<view>`, und wo die Ansicht `"card": true` sagt, zusätzlich als Karte im Dashboard, für jede
Site, in der die Person arbeitet und die das Plugin nutzt; der Titel der Karte führt zur Ansicht. Eine Ansicht ist für
alle, die in der Site arbeiten, für die, die sie veröffentlichen, oder für die Administratoren (ihre `role`).

Das Plugin schickt keine Seite: Es beschreibt eine als **Daten**, Blöcke weniger Arten (eine Überschrift, einen Absatz,
einen Hinweis, Kennzahlen, eine Liste, eine Tabelle, eine Zeile Links, Knöpfe, ein Formular), und Camus zeichnet sie
mit den Elementen seiner UI, in seinen Farben und seiner Sprache, wie es alles andere zeichnet. Kein Code eines Plugins
läuft im Browser der Redaktion, kein HTML davon erreicht die Seite, und seine Links führen nur zu seinen anderen
Ansichten, zu Seiten der Site im Editor oder mit https oder http aus Camus hinaus, in einem eigenen Tab. Was man dort
tun kann, sind die **Aktionen** des Plugins: Ein Knopf oder ein Formular einer Ansicht startet eine, mit ihrer Frage und
ihren Feldern, für wen die Aktion es nennt, wie jede andere; eine Aktion mit dem Kontext `view` wird nur dort
angeboten. Danach zeigt sich die Ansicht neu.

Camus fragt das Plugin jedes Mal, wenn jemand eine Ansicht öffnet, und jedes Mal, wenn das Dashboard ihre Karte zeigt;
von der Antwort behält es nichts. Was die Grenzen sprengt, eine Ansicht oder Aktion nennt, die das Plugin nicht hat
oder die die Person nicht öffnen oder starten darf, oder zu einer Seite führt, die sie nicht sehen darf, lässt Camus
weg (siehe [*Ansichten*](#ansichten) im Protokoll).

### Cache-Tags

Ein Pfad nennt eine Seite, die sich änderte, aber nicht die Seiten, die sie zeigen: die Übersicht, die einen Artikel
listet, die Seite, die mit seinem Titel auf ihn verlinkt, jede Seite mit der Navigation. Ein CDN, das seinen Cache nach
Tag leert, holt genau diese neu. Mit `live.cache_tags` nennen die Live-Server die Tags jeder Antwort in einem Header:
das Tag ihrer Site (`camus-site-<name>`) und die Tags dessen, was ihr Rendern vom Release las, also der Dateien (die
Seite, die geteilten Teile wie die Navigation, die Seiten, die sie listet oder verlinkt, die Metadaten ihrer Bilder),
der Ordner, die es auflistete, und der Fassungen einer Seite in anderen Sprachen, die es nachschlug. Ein Tag ist
`camus-` und 12 Hexziffern eines Hashs dessen, was es nennt, auf jedem Live-Server dasselbe. Eine Antwort, die mehr las,
als `max` erlaubt, nennt die Dateien ihrer vollsten Ordner durch den Ordner, und wenn das nicht reicht, trägt sie
`camus-site-<name>-every`, das jedes Release leert, das die Site ändert (die Sitemap, ein langes Archiv). Eine
Nicht-gefunden-Seite trägt die Tags der Dateien, die ihre Adresse beantworten würden, damit die Seite, die später dort
entsteht, an ihre Stelle tritt. Themes, Extensions und die Definitionen der Sites werden nicht genannt: ändert sich
eines davon, geht die ganze Site. Das Ereignis `camus.release.live` nennt je Site die Tags, die zu leeren sind (`tags`):
die jeder geänderten Datei und ihres Ordners, der Fassungen einer Seite in anderen Sprachen, der Adressen, deren Zugriff
sich änderte, und `camus-site-<name>-every`; oder allein das Tag der Site (`tag`), wenn alles gehen soll (ein Theme,
eine Extension, die Definition der Site, mehr als 500 Tags). Eine Seite, deren HTML das Release hält (siehe [*Das HTML
der Seiten*](CONCEPTS.de.md#das-html-der-seiten)), trägt die Tags dessen, was ihre Renderings beim Veröffentlichen
lasen.

```yaml
# camus.yaml (live)
live:
  cache_tags:
    header: Cache-Tag     # Cloudflare, Bunny, KeyCDN; CloudFront: der Header, den seine CacheTagConfig nennt;
                          # Surrogate-Key: Fastly; Edge-Cache-Tag: Akamai
    # separator: ","      # der Standard; ein Leerzeichen für Surrogate-Key
    # max: 50             # Tags je Antwort (der Standard, so viele, wie CloudFront behält; Akamai behält 128)
```

### Im Blick behalten

`camus.plugin.up` (1, solange ein Plugin antwortet), `camus.plugin.events` nach `camus.plugin.result` (delivered,
retried, failed), `camus.plugin.events.waiting`, `camus.plugin.events.failed`, `camus.plugin.actions` und
`camus.plugin.checks` nach `camus.plugin.result` (answered, failed); auf den Live-Servern und in der Vorschau
`camus.plugin.functions` nach `camus.plugin.function` und `camus.plugin.result` (answered, kept, stale, none) und
`camus.plugin.requests` nach `camus.plugin.result` (answered, limited, busy, failed); das Log hat jede Aktion mit der
Person, jedes Ereignis, das das Plugin nicht annahm, und was ein Plugin über seine Rechte hinaus verlangt. Das
Dashboard *Camus* zeigt sie in der Zeile *Plugins*; die Alerts `CamusPluginDown` und `CamusPluginEventsFailed` schlagen
darauf an (siehe [*Grafana: Dashboard, Alerts und Alloy*](OPERATIONS.de.md#grafana-dashboard-alerts-und-alloy)).

### Noch offen

Die nächsten Stufen: Routen, die den angemeldeten Besucher kennen (siehe
[*Besucherkonten*](SITES.de.md#besucherkonten)), und mit ihnen ein Plugin, das entscheidet, ob ein Besucher eine Seite
bekommt (bezahlter Zugang), wie eine Prüfung entscheidet, ob ein Release live geht; andere Ereignisse der Live-Server
als die Einträge von Formularen; der Speicher auf den Live-Servern; der Proxy eines Plugins über einen Proxy, über den
der Server selbst geht.

## 2. Die Plugins, die mit Camus kommen

Fünf Plugins kommen mit Camus, jedes ein eigenes Programm im Image neben `/camus`, und zwei für die
KI-Unterstützung, die [AI.de.md](AI.de.md) beschreibt. Die Rechte, die sie verlangen (siehe [*Rechte*](#rechte)):

| Plugin | Rechte |
|---|---|
| Cloudflare, CloudFront | `release`, `actions` (Redakteure, Veröffentlichende), `network` (ihre API) |
| Jobwall | `pages` (die Stellenangebote), `actions` (Veröffentlichende), `network` (seine API) |
| Kanäle anderswo | `channel` (mit `feed` für ein Ziel, das abholt, `availability` für einen Ticketshop, der sie meldet), `actions` (Redakteure), `network` (der Host eines Webhooks oder einer API) |
| Wetter | `functions`, `routes`, `network` (Open-Meteo) |
| KI-Unterstützung (`camus-ai-openai`, `camus-ai-bedrock`) | `network` (der Host des Dienstes); seine Anfragen bekommt es, weil `ai.plugin` es nennt, oder `ai.functions` für einzelne Funktionen |

### Cloudflare

Camus bringt `camus-cloudflare` mit (im Image `/camus-cloudflare`): geht ein Release live, leert es im Cache von
Cloudflare, was sich in den Sites änderte, die es nutzen, nach Präfix (Host und Pfad), sodass auch die Query-Strings,
die Ansichten und die Größen eines Bildes gehen und ein Ordner seine Seiten mitnimmt; änderte sich alles oder mehr als
300 Adressen, leert es die Hosts der Site, oder mit `whole_zone` die ganze Zone. Eine Seite einer Sprache mit eigenen
Hosts geht dort, unter ihrer Adresse dort; die Zone muss diese Hosts mit umfassen. Mit `purge_by: tags` leert es
stattdessen nach Cache-Tag (in Paketen zu 100), für Live-Server mit `live.cache_tags: {header: Cache-Tag}`: eine
Änderung der Navigation oder eines geteilten Teils leert dann nicht mehr die ganze Site. Seine Aktionen: **Die ganze
Site leeren** (Publisher) und **Seiten leeren** (Redakteure, eine Adresse pro Zeile). Es braucht `CLOUDFLARE_API_TOKEN`,
ein Token der API mit der Berechtigung *Zone · Cache Purge*, und jede Site ihre `zone_id`. Ein Fehler von Cloudflare,
der vergeht (429, 5xx), heißt „später noch einmal“, jeder andere (ein falsches Token, eine falsche Zone) bleibt für
einen Administrator erhalten.

```yaml
# Kubernetes: das Token aus einem Secret
env:
  - name: CLOUDFLARE_API_TOKEN
    valueFrom: {secretKeyRef: {name: cloudflare, key: token}}
```

### CloudFront

`camus-cloudfront` (im Image `/camus-cloudfront`) leert den Cache von Amazon CloudFront ebenso: nach Pfad mit einem
Platzhalter am Ende (`/news*`, das die Ansichten, die Query-Strings und was darunter liegt mitnimmt; die Startseite mit
`/` und `/?*`), oder nach Cache-Tag mit `invalidate_by: tags`, für eine Distribution, deren `CacheTagConfig` den Header
von `live.cache_tags` liest. CloudFront arbeitet an höchstens 15 Pfaden mit Platzhalter zugleich, deshalb invalidiert es
bei mehr als 10 davon, oder wenn sich alles änderte, `/*`; nach Tag tut es das bei mehr als 100 Tags (jedes Tag kostet
so viel wie ein Pfad). Seine Aktionen: **Die ganze Site leeren** (`/*`, Publisher) und **Seiten leeren** (Redakteure,
höchstens 15). Es meldet sich über die Standardkette des AWS SDK an (die Rolle des Pods, des Tasks oder der Instanz, ein
Profil, Schlüssel in der Umgebung; `pass_env: ["AWS_*"]`) und braucht die Berechtigung `cloudfront:CreateInvalidation`;
jede Site setzt ihre `distribution_id`. In seiner Sandbox liest es das Token der Rolle eines Pods (die Datei, die
`AWS_WEB_IDENTITY_TOKEN_FILE` oder `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE` nennt) und ein Profil nur, wo `sandbox.read`
sie nennt (siehe [*Die Sandbox*](#die-sandbox)). Drosselung, zu viele laufende Invalidierungen und 5xx heißen „später
noch einmal“; jeder andere Fehler (keine solche Distribution, keine Berechtigung) bleibt für einen Administrator
erhalten. Ein Ereignis, das erneut kommt, macht keine zweite Invalidierung: seine Caller-Reference kommt aus der ID des
Ereignisses.

Keines der beiden Plugins leert etwas, wenn eine Seite zu ihrem Zeitpunkt vom Netz geht (siehe [*Offline zu einem
Zeitpunkt*](CONCEPTS.de.md#offline-zu-einem-zeitpunkt)): Dann geht kein Release live, und die Live-Server lassen
`Cache-Control` zu diesem Zeitpunkt enden. Das reicht für ein CDN, das sich an die Header des Ursprungs hält
(CloudFront: eine minimale TTL von 0 in der Cache-Policy; Cloudflare: eine Edge-TTL, die den `Cache-Control`-Header
nimmt), nicht für eines, das länger hält und darauf wartet, geleert zu werden.

```yaml
# camus.yaml (editorial)
plugins:
  cloudfront:
    exec: /camus-cloudfront
    pass_env: ["AWS_*"]   # die Region, ein Profil oder Schlüssel; die Rolle eines Pods braucht AWS_ROLE_ARN und AWS_WEB_IDENTITY_TOKEN_FILE
    sandbox: {read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]}   # das Token der Rolle des Pods (IRSA)
# /site-store/demo.yaml
plugins:
  cloudfront: {distribution_id: E2QWRUHAPOMQZL, invalidate_by: tags}
```

### Jobwall

`camus-jobwall` (im Image `/camus-jobwall`) ist das Beispiel eines Plugins, das Seiten folgt, für *Jobwall*, eine dafür
erfundene Jobbörse: eine Stellenanzeige (der Typ `job` der Extension `club`, oder die Typen in `JOBWALL_PAGE_TYPES`),
die live geht, wird auf dem Board ihrer Site (`board`) ausgeschrieben, eine geänderte aktualisiert, eine zurückgezogene
(auch zu dem Zeitpunkt, an dem sie vom Netz geht, `offline_at`) abgenommen. Die Seite notiert sich ihre Ausschreibung;
der Editor der Stellenanzeige zeigt sie mit Link, und Publisher haben dort **Jetzt ausschreiben** und **Zurückziehen**
(eine zurückgezogene Ausschreibung bleibt weg, bis jemand sie wieder ausschreibt). Ein POST trägt die ID des Ereignisses
als `Idempotency-Key`, damit ein Ereignis, das erneut kommt, nur einmal ausschreibt. Es braucht `JOBWALL_API_KEY` und
`JOBWALL_API_URL`; seine Dokumentation (`go doc ./cmd/camus-jobwall`) beschreibt die API, die es erwartet und die ein
Plugin für eine echte Jobbörse durch die der Börse ersetzt.

### Kanäle anderswo

`camus-channel` (im Image `/camus-channel`) macht einen Kalender der Region, einen Ticketverkäufer oder ein Portal zu
einem Kanal, nach einem Profil in YAML, ohne Code: Der Server führt es einmal für jeden Ort aus, jedes mit seinem Profil
in `CHANNEL_PROFILE`. Ein Profil der Art `form` beschreibt ein Formular, über das der Ort allein Veranstaltungen annimmt
(etwa die Veranstaltungstipps eines Radiosenders): jedes Feld in seiner Reihenfolge, mit einer Vorlage, die seinen Wert
aus der Seite macht (das Datum im Format des Formulars, den Text nicht länger, als es nimmt, die Kategorie in seinen
Worten); die Redaktion fügt die Werte dort ein, sagt **Als eingetragen markieren** und wird wieder gefragt, wenn sich
die Seite so ändert, dass nicht mehr stimmt, was dort steht. Ein Profil der Art `webhook` schickt jede Seite, die
veröffentlicht, geändert oder zurückgezogen wird, als JSON per POST an eine Adresse, signiert mit HMAC-SHA256
(`X-Camus-Signature`); eines der Art `api` schickt die Anfragen einer REST-Schnittstelle, die es beschreibt (die Seite
dort anlegen, ändern, herausnehmen), notiert, wo die Seite dort ist, schlägt Werte aus der Antwort für die Seite vor und
sagt, wie viele Tickets übrig sind; eines der Art `feed` überlässt es dem Ort, den Feed abzuholen. Die Profile, die
Funktionen der Vorlagen und das Format des Webhooks stehen unten in
[*camus-channel*](#12-camus-channel-ein-ort-anderswo-als-kanal), Beispiele in `cmd/camus-channel/examples`, darunter ein
Ticketshop bei [pretix](https://pretix.eu).

```yaml
# camus.yaml
plugins:
  radio:
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/radio.yaml}
    sandbox: {read: [/etc/camus/channels]}   # in seiner Sandbox liest es nur das System und was dies nennt
# /site-store/demo.yaml
plugins:
  radio: {}
```

### Wetter

`camus-weather` (im Image `/camus-weather`) ist das Beispiel eines Plugins der Live-Server (`live: true`): Es zeigt das
Wetter von [Open-Meteo](https://open-meteo.com), einem Dienst ohne Schlüssel. Jede Site setzt den Ort ihrer Seiten
(`latitude`, `longitude`) und die Einheit `unit` (`celsius` oder `fahrenheit`). Seine Funktion `now` gibt das Wetter
jetzt (Temperatur, Einheit, Wind, den WMO-Code und was er bedeutet, in der Sprache der Seite, Englisch oder Deutsch), 10
Minuten behalten und eine Stunde einspringend; `day` die Vorhersage eines Tages (`date`, etwa der Beginn einer
Veranstaltung: die höchste und die niedrigste Temperatur, die Regenwahrscheinlichkeit, den Code und seinen Text), eine
Stunde behalten, nichts für einen Tag vor heute oder jenseits der 16 Tage der Vorhersage; beide nehmen einen anderen Ort
als `latitude` und `longitude`. Seine Routen `/-/plugins/weather/now` und `…/day?date=…` geben dasselbe als JSON an
ein Skript im Browser, über die Site, damit die Adresse des Besuchers Open-Meteo nicht erreicht. Die Daten stehen unter
CC BY 4.0: Eine Seite, die sie zeigt, nennt die Quelle, wie `attribution` in jeder Antwort sagt (in der Sprache der
Seite, mit ihrer Adresse in `source`). Die freie API von Open-Meteo ist nur für die nicht-kommerzielle Nutzung, ohne
Vertrag und ohne zugesagte Zeiten; eine Site, die nicht nicht-kommerziell ist, braucht seine kommerzielle API, mit dem
Schlüssel des Kunden in `WEATHER_API_KEY` (das Plugin fragt dann `customer-api.open-meteo.com` und hält den Schlüssel
aus seinem Log heraus). `WEATHER_API_URL` nennt eine andere API derselben Art, etwa einen eigenen Server.

```html
{{ with .Env.Plugin "weather" "day" (dict "date" .Fields.start) }}
  <p class="weather">{{ .text }}, {{ .min }}–{{ .max }} {{ .unit }}, Regen {{ .precipitation }} %
    <small><a href="{{ .source }}">{{ .attribution }}</a></small></p>
{{ end }}
```

Das eingebaute Theme zeigt sie so auf der Seite einer Veranstaltung, die nicht vorbei ist, für eine Site, die das Plugin
nutzt: die Vorhersage des Termins, den die Seite oben zeigt (bei einer wiederkehrenden Veranstaltung des nächsten); die
Seite einer vergangenen Veranstaltung ruft nichts auf, und die Freigabe behält ihr HTML. Die Demo-Site nutzt es, mit
Berlin als Ort: Das Demo-Image startet das Plugin (siehe [*Ausprobieren*](../README.de.md#ausprobieren)); mit
`configs/camus.yaml` es zuerst bauen (`go build -o camus-weather ./cmd/camus-weather`) und dort das `#` vor seinem Block
entfernen.

## 3. Was ein Plugin kann

| Ein Plugin kann | über | auf | zum Beispiel |
|---|---|---|---|
| hören, was live ging | das Ereignis `camus.release.live` | dem Redaktionsserver | den Cache eines CDN leeren (`camus-cloudflare`, `camus-cloudfront`) |
| den Seiten eines Typs folgen | die Ereignisse `camus.page.published`, `…changed`, `…withdrawn` | dem Redaktionsserver | ein Stellenangebot auf eine Jobbörse stellen (`camus-jobwall`) |
| die Einträge von Formularen übernehmen | das Ereignis `camus.form.entry` | dem Redaktionsserver | eine Anmeldung in ein CRM oder eine Mailingliste übernehmen |
| die Kommentare der Besucher prüfen | die Ereignisse `camus.comment.posted`, `…decided`, seine Antwort | dem Redaktionsserver | Spam mit einem Dienst ablehnen, der ihn kennt |
| etwas an einer Seite notieren | seine Antwort auf ein Ereignis oder eine Aktion einer Seite | dem Redaktionsserver | den Link zur Anzeige, im Editor der Seite gezeigt |
| ein **Kanal** sein, an den die Redaktion Seiten sendet | `channel` in seinem Manifest | dem Redaktionsserver | ein Veranstaltungskalender der Region, ein Ticketshop |
| einer Person geben, was sie in ein Formular anderswo einträgt | ein `sheet` in seiner Notiz | dem Redaktionsserver | die Veranstaltungstipps eines Radiosenders, der sie nur über ein Formular annimmt |
| von seinem Ziel abgeholt werden | `feed` seines Kanals | den Live-Servern | ein Stadtkalender, der die Veranstaltungen als ICS liest |
| Werte für die Felder einer Seite vorschlagen | `proposals` in seiner Notiz | dem Redaktionsserver | die Adresse des Shops, den ein Ticketverkäufer für eine Veranstaltung angelegt hat |
| Seiten prüfen, bevor sie live gehen, und ein Release aufhalten | `checks` in seinem Manifest | dem Redaktionsserver | eine rechtliche Prüfung dessen, was Artikel versprechen, eine Prüfung der Links zu anderen Sites |
| zu eigenen Zeiten arbeiten | `schedules` in seinem Manifest, das Ereignis `camus.schedule` | dem Redaktionsserver | jede Nacht die Regeln neu holen |
| eigene Dokumente ablegen | `store` in seinem Manifest, die API von Camus | dem Redaktionsserver | was es wo eingestellt hat, den Stand eines Abgleichs |
| sagen, wie es um die Tickets einer Seite steht | `availability` seines Kanals | den Live-Servern und der Vorschau | **Ausverkauft**, **Nur noch 12 Tickets** |
| Aktionen anbieten | Schaltflächen in der Redaktionsoberfläche | dem Redaktionsserver | **Seiten leeren**, **Jetzt ausschreiben** |
| zeigen, was es tut | eigene **Ansichten** und Karten im Dashboard, als Daten, die Camus zeichnet | dem Redaktionsserver | die Kommentare, die es als Spam zurückhielt, mit **Freigeben** neben jedem |
| Einstellungen je Site haben | Felder im Dialog einer Site | jeder Anfrage | die Zone eines CDN, der Ort des Wetters |
| den Templates geben, was es jetzt weiß | eine **Funktion**, die ein Template aufruft | den Live-Servern und der Vorschau | das Wetter eines Tages, die freien Plätze |
| Besuchern selbst antworten | eine **Route** unter `/-/plugins/<plugin>/` | den Live-Servern | ein Widget, das nach Daten fragt, ein Formular, ein Webhook |
| für den KI-Dienst antworten | `ai` in seinem Manifest, wo `ai.plugin` oder `ai.functions` es nennt | dem Redaktionsserver | ein Sprachmodell eigener Wahl (`camus-ai-openai`, `camus-ai-bedrock`) |

Was ein Plugin nicht kann: den Inhalt einer Site ändern, Entwürfe sehen, als eine Person in der Redaktionsoberfläche
handeln, Code im Browser einer Redakteurin oder eines Redakteurs ausführen (Camus zeichnet seine Aktionen und seine
Ansichten selbst) oder den angemeldeten Besucher kennen. Routen, die den angemeldeten Besucher kennen, und Ereignisse
der Live-Server sind geplant. Was die Tabelle nennt, bekommt ein Plugin nur mit den Rechten dazu, die ein Administrator
eines nach dem anderen gewährt (siehe [*Rechte*](#rechte)).

Was eine Funktion oder eine Route gibt, entsteht bei der Anfrage, durch ein Programm außerhalb von Camus: Es ist **kein
Teil eines Release**. Niemand hat es freigegeben, das Release bewahrt es nicht auf, und der Audit-Server zeigt die Seite
ohne es. Eine Seite, die eine Funktion aufruft, wird für jede Anfrage gerendert; ein Release behält kein HTML von ihr.
Lass eine Funktion also nur zeigen, was keine Freigabe und keinen Nachweis braucht (das Wetter, die freien Plätze),
keinen Preis und keine Bedingungen eines Angebots.

## 4. Wie Camus ein Plugin betreibt

Dasselbe Programm läuft an einem von drei Orten, den die Konfiguration des Servers wählt (siehe [*Plugins
einrichten*](#1-plugins-einrichten)):

| | der Server erreicht es | Konfiguration |
|---|---|---|
| **im Container** | er startet das Programm selbst, als Kindprozess, über einen Unix-Socket | `exec: /countdown` |
| **als Sidecar** | ein eigener Container im Pod des Servers, über localhost oder einen Socket auf einem geteilten Volume | `url: http://localhost:9301` |
| **als Dienst** | ein eigenes Deployment, im Cluster oder anderswo | `url: https://countdown.plugins.svc` |

Ein Programm, das der Server startet, findet in seiner Umgebung:

| Variable | |
|---|---|
| `CAMUS_PLUGIN_LISTEN` | wo es lauschen soll: `unix:/pfad/zum/sock`, in einem Verzeichnis, das der Server für das Plugin angelegt hat |
| `CAMUS_PLUGIN_TOKEN` | das Token, das jede Anfrage des Servers trägt; bei jedem Start ein neues |
| `CAMUS_PLUGIN_PARENT` | die Prozess-ID des Servers: Ist der Elternprozess des Programms ein anderer, ist der Server weg (beendet, abgestürzt), und das Programm endet |
| `PATH`, `HOME`, `TMPDIR`, `TZ`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, die Proxy-Variablen | aus der Umgebung des Servers; in einer Sandbox sind `HOME` und `TMPDIR` das Verzeichnis des Plugins, und die Proxy-Variablen nennen den Proxy von Camus |
| `CAMUS_PLUGIN_PROXY` | in einer Sandbox: der Proxy von Camus, über den das Programm das Netz erreicht, mit seinem Passwort (siehe [*Das Netz*](#das-netz)) |
| was `env` und `pass_env` seiner Konfiguration nennen | seine eigenen Einstellungen, und seine Geheimnisse aus der Umgebung des Servers |

Sonst erreicht es nichts aus der Umgebung des Servers, damit die Geheimnisse des Servers seine eigenen bleiben. Ein
Sidecar oder ein Dienst setzt `CAMUS_PLUGIN_LISTEN` (etwa `:9301`) und `CAMUS_PLUGIN_TOKEN` selbst; der Server hat
dasselbe Token aus `token_file` oder `token_env`.

Wie der Server dabei vorgeht:

* **Starten.** Er prüft die Prüfsumme des Programms, wo die Konfiguration eine hat (`sha256`), startet es in seiner
  Sandbox (siehe [*Die Sandbox*](#die-sandbox)), wartet bis zu 10 Sekunden auf seinen Socket und fragt nach seinem
  Manifest: alle fünf Sekunden, bis das Plugin antwortet, danach jede Minute. Ein Plugin, das aktualisiert wurde, nennt
  seine neuen Aktionen, Einstellungen, Funktionen und Routen innerhalb einer Minute.
* **Erneut.** Ein Programm, das endet, startet er neu: nach einer Sekunde, und jedes Mal doppelt so spät, wenn es bald
  nach seinem Start endet, höchstens nach einer Minute.
* **Beenden.** Hält der Server an, bekommt das Programm `SIGTERM` und fünf Sekunden später `SIGKILL`.
* **Protokollieren.** Was das Programm auf stdout und stderr schreibt, kommt ins Log des Servers, mit dem Namen des
  Plugins. Eine Zeile JSON mit `level` und `msg`, wie `slog` von Go sie schreibt, behält ihre Stufe und ihre Attribute.
* **Welcher Server was fragt.** Der Redaktionsserver betreibt jedes Plugin seiner Konfiguration: Er schickt Ereignisse
  und Aktionen und ruft die Funktionen in seiner Vorschau auf. Ein Live-Server betreibt die mit `live: true`, nur für
  ihre Funktionen und Routen. Der Audit-Server betreibt keines.

## 5. Dein erstes Plugin, Schritt für Schritt

Das Plugin dieses Kapitels zählt die Tage bis zu einem Datum, etwa dem Beginn einer Veranstaltung: Eine Seite zeigt „in
3 Tagen“. Das ändert sich jeden Tag, kann also nicht mit der Seite veröffentlicht werden: Es ist eine Funktion. Die
Schritte führen von einem leeren Programm zu einem mit einer Funktion, einer Route, einer Aktion und einem Ereignis. Das
Ganze steht in [`plugin/examples/countdown/main.go`](../plugin/examples/countdown/main.go).

### Schritt 1: ein Manifest

Ein Plugin in Go nutzt das Paket `github.com/camus-cms/camus/plugin`, das lauscht, das Token prüft und das JSON liest
und schreibt. Es ist ein Modul für sich, das Go 1.22 braucht und nichts als die Standardbibliothek:

```bash
mkdir countdown && cd countdown
go mod init example.org/countdown
go get github.com/camus-cms/camus/plugin
```

(Mit einem Checkout von Camus daneben: `go mod edit -replace github.com/camus-cms/camus/plugin=../camus/plugin`.)

```go
package main

import "github.com/camus-cms/camus/plugin"

func main() {
	plugin.Serve(&plugin.Plugin{Manifest: plugin.Manifest{
		API: plugin.APIVersion, ID: "countdown", Version: "0.1.0", Title: "Countdown",
		Description: "Counts the days until a date, such as the start of an event.",
	}})
}
```

Das **Manifest** sagt, was das Plugin ist und anbietet. Camus fragt danach und weist eines mit einer anderen `api`
zurück, eines ohne `id` oder `title` und eines mit Namen, die es nicht verwenden kann (siehe *Das Manifest* unten).
`plugin.Serve` lauscht, wo `CAMUS_PLUGIN_LISTEN` sagt, verlangt `CAMUS_PLUGIN_TOKEN` und endet bei `SIGTERM` oder wenn
der Server weg ist, der es gestartet hat.

### Schritt 2: von Hand starten

```bash
go build -o countdown .
CAMUS_PLUGIN_LISTEN=127.0.0.1:9301 CAMUS_PLUGIN_TOKEN=dev ./countdown
```

In einem anderen Terminal:

```bash
curl -H 'Authorization: Bearer dev' http://127.0.0.1:9301/v1alpha1/manifest
```

```json
{"api":"camus.plugin/v1alpha1","id":"countdown","version":"0.1.0","title":"Countdown","description":"Counts the days …"}
```

Ohne das Token antwortet das Plugin `401`.

### Schritt 3: eine Einstellung und eine Funktion

Eine Site, die das Plugin nutzt, stellt die Zeitzone ein, in der die Tage gezählt werden, und ein Template fragt nach
den Tagen bis zu einem Datum:

```go
Manifest: plugin.Manifest{…,
	Settings: []plugin.Field{{Name: "time_zone", Label: "Time zone", Default: "UTC",
		Help: "The time zone in which the days are counted, such as Europe/Berlin."}},
	Functions: []plugin.Function{{Name: "until", Description: "The days until a date, and what that is in words.",
		MaxAge: 3600, Stale: -1}},
},
Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
	"until": until,
},
```

```go
func until(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
	days, now, err := count(req.Site, req.Arg("date")) // the time zone is req.Site.Settings["time_zone"]
	if err != nil {
		return plugin.FunctionResult{}, plugin.Permanent(err) // 422: this call gets nothing, the others go on
	}
	// the answer holds until the day ends
	return plugin.FunctionResult{Value: answer(days, req.Language), MaxAge: untilMidnight(now)}, nil
}
```

Das Template einer Seite ruft sie mit den Argumenten auf, die es hat, und zeigt mit `with`, was zurückkommt, damit die
Seite an der Stelle nichts zeigt, wenn keine Antwort da ist:

```html
{{ with .Env.Plugin "countdown" "until" (dict "date" .Fields.start) }}<p class="countdown">{{ .text }}</p>{{ end }}
```

Die Funktion bekommt die Site mit ihren Einstellungen, die Sprache der Seite (`req.Language`) und die Argumente; sie
antwortet beliebiges JSON (hier `{"days": 3, "text": "in 3 Tagen"}`). Camus behält eine Antwort `max_age` Sekunden lang
für jede Seite, die dasselbe fragt, und die Seite, die sie zeigt, nicht länger. `Stale: -1` sagt, dass eine alte Antwort
nicht einspringen darf, solange das Plugin versagt: die Zählung von gestern wäre falsch. Ein Theme fragt mit
`{{ if .Env.UsesPlugin "countdown" }}`, ob eine Site das Plugin nutzt.

### Schritt 4: Camus startet es

Die Konfiguration des Servers nennt das Plugin (`configs/camus.yaml` für einen Server auf deinem Rechner):

```yaml
plugins:
  countdown:
    exec: ./countdown/countdown   # das Programm; in einem Image sein Pfad dort
    live: true                    # die Live-Server betreiben es auch, für die Funktion
    rights: [functions, routes, actions, release]  # was die Schritte unten verlangen; oder unter Plugins gewähren
```

Eine Site nutzt es, mit ihren Einstellungen, in ihrer Definition im Site-Store (`content/site-store/demo.yaml`) oder in
der Redaktionsoberfläche unter **Sites** im Dialog der Site:

```yaml
plugins:
  countdown: {time_zone: Europe/Berlin}
```

Nach einem Neustart zeigt **Plugins** in der Redaktionsoberfläche das Plugin: ob es antwortet, seine Version, was es den
Seiten gibt, die Rechte, die es hat, und dass die Live-Website es betreibt. Ohne `rights` in der Konfiguration gewährt
sie ein Administrator dort, unter **Rechte**; was nicht gewährt ist, nutzt Camus nicht. Die Vorschau des
Redaktionsservers zeigt die Zählung sofort. Die Live-Server zeigen sie nach der nächsten Veröffentlichung, die ihnen das
Template und die Definition der Site bringt; die Veröffentlichung protokolliert die Seiten, die eine Funktion aufrufen
und deren HTML sie nicht behält.

### Schritt 5: eine Route

Ein Skript im Browser eines Besuchers will vielleicht dasselbe, für ein Datum, das der Besucher wählt. Eine Route
beantwortet Anfragen unter `/-/plugins/countdown/` einer Site, die das Plugin nutzt, auf den Live-Servern:

```go
Manifest: plugin.Manifest{…, Routes: []plugin.Route{{Path: "/until"}}}, // GET and HEAD
OnRoute: func(_ context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
	query, _ := url.ParseQuery(req.Query)
	days, _, err := count(req.Site, query.Get("date"))
	if err != nil {
		return jsonResponse(http.StatusBadRequest, map[string]string{"error": err.Error()}, "no-store"), nil
	}
	return jsonResponse(http.StatusOK, answer(days, req.Headers["Accept-Language"]), "max-age=300"), nil
},
```

```js
const r = await fetch('/-/plugins/countdown/until?date=2026-12-24');
const { text } = await r.json(); // "in 34 Tagen" bei Accept-Language de
```

Eine falsch gestellte Frage des Besuchers ist eine Antwort (`400`), kein Versagen des Plugins: Ein Fehler aus `OnRoute`
gibt dem Besucher `502`. Die Route sieht nie die Cookies oder die Zugangsdaten des Besuchers. Auf einem Server auf
deinem Rechner antworten die Live-Sites unter `http://<site>.localtest.me:8081`; die Vorschau der Redaktion hat keine
Routen.

### Schritt 6: eine Aktion

Eine Aktion ist eine Schaltfläche in der Redaktionsoberfläche. **Tage zählen** fragt nach einem Datum und sagt der
Redaktion das Ergebnis:

```go
Actions: []plugin.Action{{ID: "count", Context: plugin.ContextSite, Label: "Count the days", Role: plugin.RoleEditor,
	Params: []plugin.Field{{Name: "date", Label: "Date", Help: "Such as 2026-12-24.", Required: true}}}},
```

```go
Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
	"count": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
		days, _, err := count(req.Site, req.Params["date"])
		if err != nil {
			return plugin.ActionResult{}, plugin.Permanent(err) // the UI shows the error
		}
		return plugin.ActionResult{Message: req.Params["date"] + ": " + say(days, "en") + "."}, nil
	},
},
```

Unter **Plugins** finden die Redakteure einer Site, die das Plugin nutzt, die Schaltfläche; mit
`Context: plugin.ContextPage` steht sie stattdessen im Editor der Seiten der Typen in `PageTypes`.

### Schritt 7: Ereignisse

Ein Plugin hört von dem, was es in `Events` nennt. Der Countdown protokolliert jedes Release, das live geht:

```go
Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
```

```go
OnEvent: func(ctx context.Context, event plugin.Event) error {
	var live plugin.ReleaseLive
	if err := event.Decode(&live); err != nil {
		return err // permanent: not sent again
	}
	logger.InfoContext(ctx, "a release went live", "release", live.Release)
	return nil // taken; another error: sent again later; plugin.Permanent(err): never
},
```

Ein Plugin, das Seiten folgt, nennt ihre Typen und nimmt ihre Ereignisse in `OnPage`, wo es mit einer Notiz antworten
kann, die der Editor der Seite zeigt:

```go
Events: []plugin.Subscription{{Type: plugin.EventPagePublished, PageTypes: []string{"job"}}, …},
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	if event.Type == plugin.EventPageWithdrawn {
		return plugin.EventReply{Forget: true}, nil // take it down, with page.Page.Note.Data["id"]
	}
	… // post it, with event.ID as the key that makes a second post of the same event none
	return plugin.EventReply{Note: &plugin.Note{Text: "Posted", Link: link, Data: map[string]string{"id": id}}}, nil
},
```

Ein Plugin, das von den Kommentaren der Besucher hört, nimmt sie in `OnComment`, wo es einen neuen mit seinem Urteil
beantworten kann:

```go
Events: []plugin.Subscription{{Type: plugin.EventCommentPosted}},
OnComment: func(ctx context.Context, event plugin.Event, data plugin.CommentEvent) (plugin.EventReply, error) {
	if data.Comment.Writer == plugin.WriterSite {
		return plugin.EventReply{}, nil // a reply of the editorial team
	}
	… // ask a service that knows spam about data.Comment.Name and data.Comment.Text
	return plugin.EventReply{Verdict: plugin.VerdictSpam, Why: "Known spam"}, nil
},
```

Ein Plugin, das ein **Kanal** ist, hört nur von den Seiten, die die Redaktion an es sendet: Der Editor einer Seite hat
einen Abschnitt **Kanäle**, der Inhalt eines Ordners eine Schaltfläche **Kanäle …**, die jede Seite darin sendet. Es
nennt die Typen der Seiten, die es annimmt, und die Felder, die die Redaktion für jede Seite ausfüllt (oder einmal für
einen Ordner); ihre Werte kommen als `page.Page.Channel` und das, was schema.org über die Seite sagt, als
`page.Page.JSONLD`, damit Ort, Adresse und Angebote einer Veranstaltung dieselben sind, wie auch immer das Theme seine
Felder nennt. Seine Notiz sagt, wie weit die Seite dort gekommen ist:

```go
Channel: &plugin.Channel{
	PageTypes: []string{"event"},
	Fields: []plugin.Field{{Name: "category", Label: "Category", Type: plugin.FieldSelect,
		Options: []string{"Concert", "Talk", "Market"}}},
},
OnPage: func(ctx context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
	… // page.Page.Channel["category"], page.Page.JSONLD["location"]
	return plugin.EventReply{Note: &plugin.Note{State: plugin.StateDone, Text: "Listed", Link: link}}, nil
},
```

### Schritt 8: Übersetzungen

Die Texte eines Manifests sind englisch; `Translations` gibt sie in anderen Sprachen, englischer Text für englischen
Text. Die Redaktionsoberfläche zeigt sie in der Sprache der Person; eine Funktion und eine Route antworten in der
Sprache, die sie bekommen.

```go
Translations: map[string]map[string]string{"de": {"Time zone": "Zeitzone", "Count the days": "Tage zählen", …}},
```

## 6. Ein Plugin ausprobieren

**Von Hand.** Starte es mit `CAMUS_PLUGIN_LISTEN` und `CAMUS_PLUGIN_TOKEN` und frag es, wie Camus es fragen würde:

```bash
T='Authorization: Bearer dev'; P=http://127.0.0.1:9301/v1alpha1
curl -H "$T" -d '{"function":"until","site":{"name":"demo","settings":{"time_zone":"Europe/Berlin"}},
  "language":"de","args":{"date":"2026-12-24"}}' $P/functions/until
# {"value":{"days":34,"text":"in 34 Tagen"},"max_age":35627}
curl -H "$T" -d '{"site":{"name":"demo"},"method":"GET","path":"/until","query":"date=2026-12-24",
  "headers":{"Accept-Language":"en"}}' $P/routes
# {"status":200,"headers":{…},"body":"eyJkYXlzIjozNCwidGV4dCI6ImluIDM0IGRheXMifQ=="}
curl -H "$T" -d '{"action":"count","site":{"name":"demo"},"user":{"id":"ada"},"params":{"date":"2026-12-24"}}' \
  $P/actions/count
curl -H "$T" -H 'Content-Type: application/cloudevents+json' -d '{"specversion":"1.0","id":"e1",
  "source":"camus","type":"camus.release.live","time":"2026-11-20T09:30:00Z","datacontenttype":"application/json",
  "data":{"release":"r-1","at":"2026-11-20T09:30:00Z",
    "sites":[{"name":"demo","tag":"camus-site-demo","settings":{}}]}}' $P/events
```

**In Tests von Go.** `Handler` ist das Plugin als `http.Handler`, für `httptest`; die Funktionen, Aktionen und Handler
sind außerdem gewöhnliche Go-Funktionen:

```go
func TestUntil(t *testing.T) {
	server := httptest.NewServer(newPlugin().Handler("secret"))
	defer server.Close()
	body := `{"function":"until","site":{"name":"demo"},"args":{"date":"soon"}}`
	req, _ := http.NewRequest("POST", server.URL+plugin.PathFunctions+"until", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a date it cannot read: %v %v", resp, err)
	}
}
```

**Gegen das Protokoll.** [`plugin/openapi.yaml`](../plugin/openapi.yaml) beschreibt jede Anfrage und jede Antwort: Ein
Werkzeug, das OpenAPI 3.1 liest, erzeugt daraus die Typen eines Plugins in einer anderen Sprache oder prüft, was ein
Plugin antwortet.

**Mit einem Server von Camus.** Solange du an einem Plugin arbeitest, starte es von Hand und lass den Server es unter
seiner Adresse erreichen, damit du es ohne den Server neu bauen und starten kannst:

```yaml
plugins:
  countdown:
    url: http://127.0.0.1:9301
    token_env: COUNTDOWN_TOKEN   # der Server läuft mit COUNTDOWN_TOKEN=dev
    live: true
    rights: [functions, routes, actions, release]
```

Der Server fragt jede Minute nach dem Manifest; eine Funktion, die versagt hat, ruft er 10 Sekunden lang nicht wieder
auf. Dann:

* **Plugins** in der Redaktionsoberfläche zeigt, ob das Plugin antwortet und warum nicht, und für jedes Plugin die
  Ereignisse, die es nicht angenommen hat, mit **Erneut senden** und **Verwerfen**.
* Das Log des Servers hat jede Zeile, die das Plugin protokolliert hat (bei `exec`), jede Aktion mit der Person, die sie
  gestartet hat, und jedes Ereignis, das das Plugin nicht angenommen hat.
* Die Metriken `camus.plugin.*` zählen die Ereignisse, Aktionen, Aufrufe von Funktionen und Anfragen an Routen (siehe
  [*Im Blick behalten*](#im-blick-behalten)).
* Was ein Plugin über seine Rechte hinaus verlangt, nutzt Camus nicht: kein Ereignis dazu geht hinaus, die
  Redaktionsoberfläche zeigt keine solche Aktion, ein Template bekommt von einer solchen Funktion nichts, und eine
  solche Route antwortet 404. **Plugins** zeigt die Rechte in einer eigenen Spalte, und das Log sagt, was nicht gewährt
  ist.

## 7. Das Protokoll

Ein Plugin beantwortet diese Anfragen; Camus schickt mit jeder `Authorization: Bearer <token>`, wo es ein Token hat.

| Anfrage | von | | Antwort |
|---|---|---|---|
| `GET /v1alpha1/manifest` | jedem Server, der das Plugin betreibt | was das Plugin ist und anbietet | `Manifest` |
| `GET /v1alpha1/health` | den Proben eines Sidecars oder Dienstes | ob es ihm gut geht | ein beliebiges 2xx |
| `POST /v1alpha1/events` | dem Redaktionsserver | ein CloudEvent (`application/cloudevents+json`) | 204, oder 200 mit einer `EventReply` |
| `POST /v1alpha1/actions/{id}` | dem Redaktionsserver | `ActionRequest` | `ActionResult` |
| `POST /v1alpha1/functions/{name}` | den Live-Servern, der Vorschau | `FunctionRequest` | `FunctionResult` |
| `POST /v1alpha1/routes` | den Live-Servern | `RouteRequest` | `RouteResponse` |
| `POST /v1alpha1/checks/{name}` | dem Redaktionsserver, vor einem Release | `CheckRequest` | `CheckResult` |
| `POST /v1alpha1/ai/complete` | dem Redaktionsserver, an das Plugin, das `ai.plugin` (oder `ai.functions`) nennt | `AIRequest` | `AIResponse` |
| `POST /v1alpha1/ai/stream` | ebenso, für den Hilfe-Assistenten | `AIRequest` | Zeilen mit `AIChunk` (`application/x-ndjson`) |

Eine Antwort, die fehlschlägt, trägt `{"error": "…"}`. Was ihr Status bedeutet, hängt von der Anfrage ab:

| Anfrage | 2xx | 4xx | 5xx, keine Antwort, keine Antwort rechtzeitig |
|---|---|---|---|
| Manifest | das Plugin antwortet | es arbeitet nicht (die Ansicht Plugins sagt, warum) | ebenso |
| Ereignis | angenommen | nie: für einen Administrator aufbewahrt; aber 408, 425 und 429 heißen „später noch einmal“ | später noch einmal: nach 1, 2, 4 … Minuten, höchstens eine Stunde auseinander, höchstens einen Tag lang |
| Aktion | erledigt; die Oberfläche zeigt die Nachricht | nicht erledigt; die Oberfläche zeigt den Status und den Fehler | ebenso |
| Funktion | die Antwort | dieser Aufruf bekommt `max_age` lang nichts; die anderen laufen weiter | die vorige Antwort springt ein, solange sie darf (`stale`); 10 Sekunden kein Aufruf |
| Route | die Antwort für den Besucher, mit ihrem eigenen Status | der Besucher bekommt 502 | 502, oder 504 nach `timeout` |
| KI | die Antwort | die Anfrage scheitert: 422 für eine, die das Plugin nicht beantworten kann (ein Bild, und kein Modell, das sieht) | die Anfrage scheitert; die Redaktion kann erneut fragen |
| Prüfung | was sie fand | das Release geht nicht live | ebenso |

Umgekehrt fragt ein Plugin die API von Camus nach seinem Speicher (siehe [*Der Speicher*](#der-speicher)).

### Das Manifest

| Feld | |
|---|---|
| `api` | `camus.plugin/v1alpha1`; eine andere weist Camus zurück |
| `id`, `title` | nötig; `id` ist, wie das Plugin sich selbst nennt, die Konfiguration nennt es, wie sie will |
| `version`, `description` | gezeigt unter **Plugins** |
| `settings` | die Felder, die eine Site für das Plugin einstellt (`Field`) |
| `events` | `{type, page_types}`: die Arten von Ereignissen, für die Ereignisse von Seiten die Typen (keine: jeder Typ) |
| `channel` | `{page_types, fields, feed, availability}`: Das Plugin ist ein Kanal (siehe unten); die Typen, die es annimmt (keine: die seiner Ereignisse von Seiten), die Felder, die die Redaktion für jede Seite ausfüllt, ob die Live-Server die an ihn gesendeten Seiten als Feed ausliefern, und die Funktion, die sagt, wie es um die Tickets einer an ihn gesendeten Seite steht |
| `actions` | `{id, context, label, description, confirm, role, params, page_types, by_note}`; `context`: `site` (unter **Plugins** und in den Ansichten des Plugins), `page` (im Editor einer Seite), `view` (nur in seinen Ansichten) |
| `views` | `{name, label, description, role, card}`: eigene Seiten in der Redaktionsoberfläche, für wen `role` nennt (`editor`, der Standard, `publisher`, `admin`), und mit `card` eine Karte im Dashboard |
| `functions` | `{name, description, max_age, stale}` |
| `routes` | `{path, methods, headers, description}`: `headers` die weiteren Header der Anfrage des Besuchers, die sie bekommt |
| `ai` | `{model, vision}`: es beantwortet die Anfragen des KI-Dienstes, mit dem Modell, das es nutzt, und ob dieses Bilder ansieht; Camus fragt es nur, wo `ai.plugin` oder `ai.functions` es nennt |
| `checks` | `{name, label, description, page_types}`: was es an den Seiten prüft, bevor sie live gehen, die Typen, die es prüft (keine: jeder Typ) |
| `schedules` | `{name, cron, time_zone, description}`: die Zeiten, zu denen es von `camus.schedule` hört |
| `store` | `{collections: [{name, description, indexes}]}`: die Sammlungen, die Camus für es ablegt |
| `network` | die Hosts, die es erreicht: Namen, `*.` mit einer Domain, `*`, Adressen, jeweils mit einem Port oder ohne (443 und 80); siehe [*Das Netz*](#das-netz) |
| `translations` | Sprache → englischer Text → Übersetzung |

Aus dem Manifest ergeben sich die Rechte, die das Plugin verlangt (`Manifest.Rights` in Go; siehe [*Rechte*](#rechte)).
Seine Ereignisse, seinen Kanal, seine Aktionen, seine Ansichten, seine Funktionen, seine Routen, seine Prüfungen, seine
Zeiten, seinen Speicher und seine Hosts gibt Camus ihm nur so weit, wie sie gewährt sind.

Ein **Feld** (eine Einstellung, oder ein Feld einer Aktion) hat `name`, `label`, `help`, `type` (`text`, der Standard,
`textarea`, `boolean` mit den Werten `"true"` und `"false"`, `select` mit `options`), `required` und `default`.
Einstellungen und Parameter erreichen das Plugin als Texte. Den `default` eines Parameters setzt Camus ein, wo eine
Anfrage das Feld leer lässt; der einer Einstellung ist, was der Dialog der Site anbietet, und eine Site, deren
Einstellungen niemand gespeichert hat, schickt für sie nichts, also greift das Plugin selbst auf denselben Wert zurück.

Die Namen, die Camus annimmt:

| was | Regel |
|---|---|
| der Name eines Plugins in der Konfiguration | `^[a-z][a-z0-9-]{0,39}$` |
| die ID einer Aktion | `^[a-z0-9][a-z0-9-]{0,63}$`, jede einmal |
| der Name eines Feldes | `^[a-z][a-z0-9_]{0,63}$` |
| der Name einer Funktion | `^[a-z][a-z0-9_-]{0,63}$`, jeder einmal |
| der Name einer Prüfung, eines Zeitplans oder einer Sammlung | `^[a-z0-9][a-z0-9_-]{0,63}$`, jeder einmal |
| ein Host von `network` | wie [*Das Netz*](#das-netz) ihn schreibt, jeder einmal, höchstens 32 |
| ein Index einer Sammlung | `^[A-Za-z_][A-Za-z0-9_]{0,63}$` |
| die Zeit eines Zeitplans | cron: Minute, Stunde, Tag des Monats, Monat, Wochentag, mit `*`, Listen, Bereichen, Schritten und den Namen `JAN`…`DEC`, `SUN`…`SAT` (7 ist ebenfalls Sonntag); oder `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`; eine Zeit, die nie kommt, wird abgewiesen |
| die Zone eines Zeitplans | ein Name der IANA (`Europe/Berlin`); keiner: UTC |
| der Pfad einer Route | `/` und Teile aus `A–Z a–z 0–9 . _ ~ -`, kein `.` oder `..` als eigener Teil |
| ein Typ von Seiten | `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$` |
| der Kontext einer Aktion | `site` (unter **Plugins**) oder `page` (im Editor einer Seite) |
| die Rolle einer Aktion | `editor`, `publisher` (der Standard) oder `admin` |
| die Methoden einer Route | `GET`, `HEAD` (beide der Standard), `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS` |
| die Header einer Route | bis zu zehn Namen aus `A–Z a–z 0–9 -`; nie `Cookie`, `Authorization`, `Proxy-Authorization`, `Forwarded`, `X-Forwarded-*` oder `X-Real-IP` |
| `max_age`, `stale` | 0 bis 86400 Sekunden; `stale` auch -1 (nie) |

Camus lehnt ein Manifest auch ab, und sagt unter **Plugins**, warum, wo es keine `id` oder keinen `title` hat; wo ein
Feld kein `label` hat, ein `select` keine `options` oder eine Art, die Camus nicht kennt; wo eine Aktion oder eine
Prüfung kein `label` hat oder ein Zeitplan eine Zeit, die nie kommt; wo eine Aktion einer Site sich nach der Notiz einer
Seite richtet (`by_note`); und wo sein Speicher mehr als 20 Sammlungen nennt.

### Ereignisse

Ein Ereignis ist ein [CloudEvent](https://cloudevents.io) 1.0 in seiner strukturierten Form: `specversion`, `id`,
`source`, `type`, `subject` (für eine Seite `<site>:<adresse>`), `time`, `datacontenttype` und `data`.

* **`camus.release.live`**: Ein Release ging live (veröffentlicht, zu seiner Zeit oder zurückgerollt), und jeder
  Live-Server liefert es aus. `data` (`ReleaseLive`): `release`, `previous`, `at`, `by` und `sites`, jede mit `name`,
  `base_url`, `hosts`, `language_hosts` (eine weitere Sprache mit eigenen Hosts: ihre `base_url` und `hosts`; ein Pfad
  in ihrem Ordner liegt dort ohne den Ordner, siehe `Site.URL` des Go-Pakets), `tag`, `settings` und dem, was sich
  geändert hat: die öffentlichen `paths` (mit den Ordnern darüber), die zu leerenden Cache-`tags` oder `everything` mit
  seinen `reasons`.
* **`camus.page.published`**, **`camus.page.changed`**, **`camus.page.withdrawn`**: Eine Seite, die alle sehen dürfen,
  ging live, hat sich geändert oder ist weg. `data` (`PageEvent`): `release`, `at`, `by`, `site` und `page`, mit `url`,
  `link`, `type`, `title`, `language`, `fields`, `meta`, `live` und der `note`, die das Plugin an ihr aufbewahrt. Ein
  Verweis in einem Feld wird `ref:/pfad` geschrieben; `Site.Resolve` macht ihn in Go zu einer ganzen Adresse.
  `jsonld` ist das, was schema.org über eine Veranstaltung sagt (ein `Event`, mit seinem `location` als `Place` mit
  `address` und `geo`, seinen `offers`, dem `organizer`, den Terminen einer Serie als `subEvent`, dem Bild mit Urheber
  und Lizenz), über einen Veranstaltungsort (ein `Place`) und über einen Artikel; `channel` die Werte der Felder eines
  Kanals.
* **`camus.schedule`**: Eine Zeit eines Zeitplans des Manifests ist gekommen; das Plugin braucht dafür kein Abonnement,
  nur das Recht `schedules`. `data` (`ScheduleEvent`): `schedule` (sein Name), `at` (die Zeit, für die es gilt),
  `missed` (wie viele Zeiten davor vergingen, während der Redaktionsserver nicht da war) und `sites`, wie in
  `camus.release.live`, ohne das, was sich änderte. Seine `id` ist für dieselbe Zeit desselben Zeitplans dieselbe, so
  erkennt ein Plugin eine Zeit, die es schon erledigt hat.
* **`camus.comment.posted`**, **`camus.comment.decided`**: Ein Kommentar eines Besuchers ist neu, oder über einen wurde
  auf dem Redaktionsserver entschieden. `data` (`CommentEvent`): `site`, `url`, `link`, `language` und `comment`
  (`VisitorComment`), wie [*Plugins einrichten*](#1-plugins-einrichten) sagt; ein gelöschter Kommentar kommt ohne Namen
  und Text. Die `id` eines neuen Kommentars ist dieselbe, wie oft er auch erzählt wird; jede Entscheidung ist ein
  eigenes Ereignis. Die Antwort auf `camus.comment.posted` kann `verdict` (`spam` oder `fits`) und `why` (höchstens 500
  Byte) tragen, die neben dem Kommentar unter **Kommentare** stehen; Camus bewahrt das Urteil jedes Plugins einmal auf,
  höchstens zehn je Kommentar, und keines zu einer Antwort der Redaktion.

[*Plugins einrichten*](#1-plugins-einrichten) zeigt ein Ereignis jeder Art, mit jedem Fall, in dem ein Ereignis einer
Seite kommt.

Ereignisse kommen **mindestens einmal**, eines nach dem anderen, in der Reihenfolge, in der die Dinge live gingen:
Dasselbe Ereignis kommt mit derselben `id` noch einmal nach einer Antwort 408, 425, 429 oder 5xx, oder wenn das Plugin
nicht geantwortet hat. Die Ereignisse eines Release kommen, nachdem das Release überall ausgeliefert wird; ein Plugin,
das weg war, hört von dem, was dazwischen live ging, als einem Ereignis. Auf ein Ereignis einer Seite kann ein Plugin
`{"note": {"text", "link", "data"}}` antworten, was Camus an der Seite aufbewahrt, in ihrem Editor zeigt und mit jedem
späteren Ereignis und jeder Aktion der Seite mitschickt, oder `{"forget": true}`; eine leere Antwort lässt die Notiz,
wie sie ist.

Eine Notiz kann einen `state` haben: `done` (die Seite ist dort, `link` führt hin), `pending` (unterwegs), `todo` (die
Redaktion soll selbst etwas tun, etwa ein Formular ausfüllen, das `link` öffnet), `rejected` (das Ziel hat sie
abgelehnt, `text` sagt warum) oder `failed` (das Senden ist fehlgeschlagen, und ein neuer Versuch hilft nicht). Die
Übersicht der Kanäle zeigt ihn; `todo`, `rejected` und `failed` sind Hinweise, und eine Antwort auf ein Ereignis, die
einen davon bringt, macht eine Aufgabe für die Person, die veröffentlicht hat, die von selbst erledigt ist, sobald die
Notiz etwas anderes sagt. Das Audit verzeichnet jede Notiz, die sich geändert hat (`plugin.note`), ohne ihren Text.

**Ein Blatt.** Wo das Ziel Seiten nur über ein Formular auf seiner Website annimmt, kann ein Plugin die Seite nicht
übergeben: Eine Person trägt sie dort ein. Das `sheet` einer Notiz ist das, was sie einträgt, Feld für Feld, in der
Reihenfolge des Formulars: `[{"label", "value", "kind", "help", "problem", "changed"}]`, `kind` `text` (der Standard),
`long` (mehrere Zeilen) oder `file` (die Adresse einer Datei zum Hochladen), `problem`, was mit dem Wert nicht stimmt
(er fehlt, ist länger, als das Formular nimmt), `changed`, ob er sich geändert hat, seit die Person ihn zuletzt
eingetragen hat. Die Redaktionsoberfläche zeigt es neben der Notiz, jeden Wert mit einem Knopf, der ihn kopiert, das
Formular hinter `link` und die Aktionen des Plugins für die Seite, die passen, als Knöpfe (etwa **Als eingetragen
markieren**, das mit der Notiz antwortet, die das sagt). Eine Notiz, deren Seite von der Site verschwunden ist, bleibt
in der Übersicht der Kanäle, wo eine Person, die veröffentlicht, sie verwirft, sobald es dort erledigt ist.

**Vorschläge.** Die `proposals` einer Notiz sind Werte für Felder der Seite, die das Ziel zurückgegeben hat, etwa die
Adresse des Shops, den ein Ticketverkäufer für eine Veranstaltung angelegt hat: `[{"field", "value", "label"}]`,
`field` ein Feld des Typs der Seite (`ticket_url`), `label`, was die Redaktion daneben liest („Der Shop der
Veranstaltung“). Der Editor der Seite zeigt jeden neben der Notiz, mit **Übernehmen**, wo der Typ das Feld hat, die
Seite dort einen anderen Wert hat und es keines ist, das eine Übersetzung mit ihrem Original teilt; ein Klick setzt den
Wert ins Formular, als wäre er getippt, zum Speichern, Freigeben und Veröffentlichen wie jede Änderung. Von selbst kommt
nichts in eine Seite. Höchstens 10, jedes Feld einmal, ein Wert höchstens 2000 Bytes; den Rest verwirft Camus.

**Kanäle.** Die Redaktion sendet eine Seite an einen Kanal in ihren Metadaten, oder jede Seite eines Ordners in den
Metadaten des Ordners (`<ordner>/_meta/_folder.yaml`), unter `channels`: `{<plugin>: {<feld>: <wert>}}` sendet sie
mit Werten, `true` sendet sie, `false` nicht. Eine Seite nimmt die Wahl des nächsten Ordners über ihr und die Werte
aller, wo sie selbst keine gibt; eine Übersetzung liegt in einem Ordner ihrer Sprache und wählt für sich. Ein Kanal
hört von `camus.page.published` für eine Seite, die ab jetzt an ihn geht, von `…withdrawn` für eine, die es nicht mehr
tut, und von `…changed` auch dann, wenn sich nur die Werte seiner Felder geändert haben; von Seiten anderer Typen hört
er nichts. Eine Veranstaltung, die vorbei ist (ihr Ende oder das des letzten Termins einer Serie, die endet), geht an
keinen Kanal: Ein Kanal hört nichts von ihr, weder wenn ein Ordner voller vergangener Veranstaltungen ab jetzt seine
Seiten sendet, noch wenn sie endet. Ein Kanal hört von einer Seite erst wieder, wenn sie sich ändert; nachdem sich
sein Programm oder sein Profil geändert hat (andere Knöpfe, die passen, andere Felder seines Blatts), lässt eine
Person, die die Site veröffentlicht, ihn jede Seite mit **Erneut senden …** in der Karte **Kanäle** neu notieren
(`POST /_camus/api/sites/{site}/channels/{plugin}/resend`): Er hört von jeder Seite, die im Live-Release an ihn
gesendet wird, noch einmal, als `camus.page.changed`, mit ihrer Notiz und wer darum gebeten hat (`by`). Ein Kanal, der
Seiten selbst übergibt (ein Webhook), übergibt sie noch einmal.

**Feeds.** Ein Kanal mit `"feed": true` ist ein Ziel, das abholt, was an es gesendet wird. Die Live-Server, die das
Plugin ausführen (`live: true`), liefern die im Live-Release an ihn gesendeten Seiten unter
`/-/channels/<plugin>.ics` aus, als Kalender der kommenden Veranstaltungen, und unter
`/-/channels/<plugin>.jsonld`, als `ItemList` von schema.org mit jeder gesendeten Seite, jeder Eintrag so, wie
`jsonld` ihn beschreibt (mit Urheber und Lizenz seines Bildes), und den Werten der Felder des Kanals als
`camus:channel`; auf dem Host der Site, höchstens alle 5 Minuten neu, für alle offen (die Seiten sind öffentlich). Das
Plugin selbst wird nicht gefragt: Es hört von den Seiten wie jeder Kanal und kann `done` an ihnen notieren. Der Dialog
eines Ordners und die Übersicht der Kanäle zeigen die Adressen.

**Verfügbarkeit.** Ein Kanal, der Tickets verkauft, nennt in `availability` eine seiner `functions`, die sagt, wie es
um die Tickets einer an ihn gesendeten Seite steht. Camus ruft sie mit den Argumenten `url` (die Adresse der Seite in
der Site), `link` (ihre ganze Adresse), `type`, `title` und `channel` (die Werte der Felder des Kanals für sie) auf, und
das Plugin antwortet `{"sold_out": true}`, `{"left": 12}` (wie viele übrig sind, wo es das sagt: in der Regel nur, wenn
es wenige sind) oder nichts (`null`), wo es mag mit einem Link zum Shop in `url`; die Antwort gilt für das `max_age` der
Funktion. Ein Template fragt danach mit `.Env.Availability .Model`: eine Map mit `sold_out`, `left` und `url`, oder
nichts, wo kein Kanal, an den die Seite geht, etwas sagt. Die Ansichten einer Veranstaltung im eingebauten Theme und in
den Themes der Erweiterungen zeigen **Ausverkauft** oder **Nur noch 12 Tickets**, solange sie nicht vorbei ist; das
Feld `sold_out` der Erweiterung culture bleibt, um es von Hand zu setzen. Wie eine Seite, die eine Funktion aufruft,
wird eine Seite, die fragt, für jede Anfrage gerendert, und die Live-Server antworten nur, wo sie das Plugin ausführen
(`live: true`). Das Plugin kennt die Seite nur über diese Argumente: Auf den Live-Servern gibt es keine Notiz.

### Aktionen

`ActionRequest`: `action`, `site` (mit ihren Einstellungen), `user` (`id`, `name`), `params` und bei einer Aktion einer
Seite die `page`, wie sie live ist, mit ihrer Notiz; eine Seite, die nicht live ist, kommt nur mit `url`, `type` und
`title` (`"live": false`), damit nichts hinausgeht, was niemand freigegeben hat. `ActionResult`: `message` (übersetzt,
wo `translations` sie hat), `link` und bei einer Aktion einer Seite `note` oder `forget`. Eine Aktion wird nicht noch
einmal versucht.

Eine Aktion einer Seite mit `"by_note": true` passt nur dazu, wie die Seite beim Plugin steht, etwa eine, die sagt,
dass eine Seite in ein Formular eingetragen ist, und die passt, solange sie einzutragen ist: Der Editor bietet sie nur
für eine Seite an, deren Notiz sie in `actions` nennt (`{"state": "todo", "actions": ["entered"]}`), und Camus lehnt
sie für eine andere ab (409, `"conflict": "note"`), damit ein Knopf, der gezeigt wurde, bevor sich die Seite dort
geändert hat, nichts tut. Eine Aktion ohne das wird für jede Seite ihrer Typen angeboten. Die Leiste der Plugins oben
im Editor einer Seite und der Abschnitt ihrer Kanäle zeigen dieselbe Notiz, wie es steht, ihren Text, den Link zur
Seite dort und das Blatt, mit den Aktionen, die passen; beide zeigen neu, was eine Aktion antwortet.

### Ansichten

`POST /v1alpha1/views/<name>` mit einem `ViewRequest`: `view`, `site` (mit ihren Einstellungen), `user` (`id`,
`name`), `language` (der UI der Person, für die Texte, die das Plugin selbst schreibt), `params` (die des Links, der
dorthin führte) und `card` (das Dashboard fragt nach der Karte der Ansicht). Die Antwort, ein `ViewResult`: `count` (die
Zahl, die eine Karte neben ihrem Titel zeigt), `alert` (die Zahl verlangt, dass etwas getan wird) und `blocks`, in ihrer
Reihenfolge gezeichnet:

| `kind` | seine Felder | gezeichnet als |
|---|---|---|
| `heading` | `text` | eine Überschrift |
| `text` | `text` | ein Absatz, seine Zeilen bleiben |
| `notice` | `text`, `tone` (`info`, der Standard, `success`, `warning`, `error`) | ein Kasten in den Farben seines Tons |
| `figures` | `figures`: `{label, value, detail}` | Kennzahlen nebeneinander, wie in der Statistik |
| `list` | `items`: `{text, detail, chip, link, buttons}` | eine Liste, ein Chip und Knöpfe am Ende jeder Zeile |
| `table` | `columns` (ihre Überschriften) und `rows`: `{cells: [{text, link}], buttons}` | eine Tabelle, die Knöpfe einer Zeile in einer letzten Spalte |
| `links` | `links`: `{text, url \| view und params \| page}` | eine Zeile Links |
| `buttons` | `buttons`: `{text, action, params}` | eine Zeile Knöpfe |
| `form` | `action`, `values` | die Felder der Aktion, mit `values` gefüllt, und ein Knopf, der sie startet (nicht auf einer Karte) |

Ein **Link** (`link` eines Eintrags oder einer Zelle, ein Eintrag von `links`) führt zu einem von: `url`, eine Adresse
mit https oder http, in einem eigenen Tab geöffnet; `view`, eine Ansicht des Plugins, mit `params` erfragt (höchstens
10, Namen aus Buchstaben, Ziffern, `_` und `-`, Werte von höchstens 200 Zeichen); `page`, die Adresse einer Seite der
Site (`/events/concert`), im Editor geöffnet. Ein **Knopf** startet eine Aktion des Plugins mit dem Kontext `view` oder
`site`, mit `params` als den Werten ihrer Felder: Die UI stellt zuerst die Frage der Aktion und öffnet ihren Dialog, wo
ein Pflichtfeld leer bleibt; `text` ist seine Beschriftung (Standard: die der Aktion). Die Texte sind Text, nie HTML;
die UI übersetzt die, die die `translations` des Manifests haben.

Camus prüft jede Antwort, bevor die UI sie sieht, für die Person, die gefragt hat: Es lässt einen Block einer Art weg,
die es nicht kennt (so arbeitet ein neueres Plugin mit einem älteren Camus), einen Link zu einer Ansicht, die sie nicht
öffnen darf, zu einer Seite, die sie nicht sehen darf oder die es nicht gibt, zu einer Adresse, die nicht https oder
http ist, einen Knopf oder ein Formular einer Aktion, die es nicht gibt, die den Kontext `page` hat oder die sie nicht
starten darf, und die Werte von Feldern, die die Aktion nicht hat. Eine Karte zeigt höchstens 5 Blöcke, 5 Zeilen einer
Liste oder Tabelle und kein Formular; eine Karte ohne Blöcke und ohne `count` entfällt. Ein Link zu einer Seite
erreicht die UI als Ressourcenpfad der Seite, für den Editor.

In Go beantwortet `Plugin.Views` sie nach ihren Namen:

```go
Views: map[string]func(context.Context, plugin.ViewRequest) (plugin.ViewResult, error){
	"spam": func(ctx context.Context, req plugin.ViewRequest) (plugin.ViewResult, error) {
		held := heldBack(ctx, req.Site.Name) // the comments it held back, from its store
		if req.Card {
			return plugin.ViewResult{Count: len(held), Alert: len(held) > 0}, nil
		}
		rows := []plugin.Row{}
		for _, comment := range held {
			rows = append(rows, plugin.Row{
				Cells:   []plugin.Cell{{Text: comment.Name}, {Text: comment.Text, Link: &plugin.Target{Page: comment.Page}}},
				Buttons: []plugin.Button{{Action: "release", Params: map[string]string{"id": comment.ID}}},
			})
		}
		return plugin.ViewResult{Blocks: []plugin.Block{
			{Kind: plugin.BlockFigures, Figures: []plugin.Figure{{Label: "Held back", Value: strconv.Itoa(len(held))}}},
			{Kind: plugin.BlockTable, Columns: []string{"Name", "Comment"}, Rows: rows},
		}}, nil
	},
},
```

### Funktionen

`FunctionRequest`: `function`, `site` (mit ihren Einstellungen), `language` (der Seite) und `args` (die Maps von
`dict`, zusammengeführt). `FunctionResult`: `value`, beliebiges JSON, und `max_age`, das für diese Antwort an die Stelle
des `max_age` der Funktion tritt.

Eine Seite wartet höchstens `function_timeout` (Standard 2 Sekunden) auf eine Funktion und schlägt nie wegen eines
Plugins fehl. Camus behält eine Antwort für jedes Rendern, das dasselbe fragt (das Plugin, die Funktion, die Site und
ihre Einstellungen, die Sprache, die Argumente), `max_age` lang (Standard 60 Sekunden, höchstens ein Tag); Aufrufe, die
gleichzeitig dasselbe fragen, werden eine Anfrage. Solange das Plugin versagt, springt die vorige Antwort `stale`
Sekunden lang ein (Standard so lange wie `max_age`; `-1`: gar nicht). Das `Cache-Control` der Seite folgt der Antwort.

### Routen

`RouteRequest`: `site` (mit ihren Einstellungen), `method`, `path` unter `/-/plugins/<plugin>` (`/until`), `query`,
`headers` (von denen des Besuchers nur `Accept`, `Accept-Language`, `Content-Type`, `Origin`, `Referer`) und `body`
(base64, höchstens 1 MiB; ein größerer wird mit 413 beantwortet, bevor er das Plugin erreicht). Der längste Pfad des
Manifests, in dem die Adresse liegt, nimmt die Anfrage; eine andere Methode wird mit 405 beantwortet.

`RouteResponse`: `status` (Standard 200), `headers` und `body` (base64). Von den Headern erreichen nur `Cache-Control`
(Standard `no-store`), `Content-Disposition`, `Content-Language`, `Content-Type`, `Location` (eine Adresse der Site,
oder `http(s)` eines anderen Hosts) und `Retry-After` den Besucher. Camus fügt seine eigenen hinzu und legt jede Antwort
in eine Sandbox (`Content-Security-Policy: sandbox allow-forms`), ausgenommen ein Bild, das kein SVG ist, Ton, Video,
eine Schrift, `text/plain`, `text/css`, `text/csv`, `text/calendar`, `application/json`, `application/pdf`,
`application/octet-stream` und `application/zip`: Es führt kein Skript unter der Adresse der Site aus, wo es mit den
Cookies des Besuchers handeln würde. Eine Antwort aus Teilen (`multipart/…`) ergibt 502. Eine Route, die eine Seite zu
zeigen hat, schickt den Besucher zu einer Seite der Site (`Location`).

### Prüfungen

`CheckRequest`: `check` (ihr Name), `site` (mit ihren Einstellungen) und `pages`, höchstens 100 je Anfrage, wie die
Ereignisse von Seiten sie haben (`url`, `type`, `title`, `language`, `fields`, `meta`, `jsonld`), so, wie sie live
gingen. Ein Release mit mehr Seiten stellt mehr Anfragen. `CheckResult`: `findings`, höchstens 100, jeder mit `page`
(ihre `url`; keine für alle Seiten der Anfrage), `message` (höchstens 2000 Bytes), `link` (wo man mehr dazu liest; die
Oberfläche zeigt nur `http(s)`) und `hold`. Eine Prüfung wird wieder und wieder nach denselben Seiten gefragt (bei jeder
Prüfung im Dialog, bei jedem Release): Sie ändert nichts, und was sie zwischen zwei Prüfungen festhält, kommt in ihren
Speicher. In Go ordnet `Plugin.Checks` dem Namen einer Prüfung eine Funktion zu.

### Zeitpläne

Eine Zeit kommt als Ereignis `camus.schedule` (siehe [*Ereignisse*](#ereignisse)); in Go ordnet `Plugin.Schedules` dem
Namen eines Zeitplans eine Funktion zu, die das Ereignis nimmt, bevor `OnEvent` es täte. Wo beide Tage angegeben sind
(`0 12 13 * FRI`), genügt einer von beiden, wie bei cron. Eine Zeit, die die Uhr überspringt, wenn sie vorgestellt wird
(2:30 in einer Zone, die in jener Nacht von 2 auf 3 springt), kommt an diesem Tag nicht.

### Der Speicher

Das Plugin fragt Camus unter der Adresse aus `CAMUS_API`, mit `Authorization: Bearer <sein Token>`:

| Anfrage | | Antwort |
|---|---|---|
| `GET /v1alpha1/store/{collection}/{key}` | ein Dokument | `Document` (`key`, `version`, `updated`, `data`), `ETag: "<version>"`; 404, wenn es keines gibt |
| `PUT /v1alpha1/store/{collection}/{key}` | schreibt den Body (ein JSON-Objekt) als sein `data`; `If-Match: "3"` nur, solange es die Version 3 hat, `If-None-Match: *` nur, wo es keines gibt | 200, oder 201, wo es neu ist, mit dem `Document` ohne sein `data`; 412, wenn es nicht wie erwartet ist, 507, wenn die Sammlung voll ist |
| `DELETE /v1alpha1/store/{collection}/{key}` | entfernt es; `If-Match` wie oben | 204; 404, 412 |
| `POST /v1alpha1/query/{collection}` | `Query`: `where` (Bedingungen an Indizes, die alle gelten müssen: `eq`, `ne`, `lt`, `lte`, `gt`, `gte`, `in`, `prefix`), `key_prefix`, `order` (ein Index, `-` davor für die höchsten zuerst; keiner: nach Schlüssel), `limit` (Standard 100, höchstens 1000), `cursor` | `QueryResult`: `documents`, und `cursor`, wo weitere folgen |

Ein Schlüssel ist höchstens 256 Bytes Text, im Pfad mit `/` als `%2F` oder wie er ist. Fehler: 400 (eine Sammlung, die
das Manifest nicht nennt, ein Body, der kein Objekt ist, eine Abfrage nach einem Feld, das kein Index ist), 401 (kein
Token oder ein falsches), 403 (kein Recht `store`), 503 (Camus kennt das Manifest noch nicht). Ein Index eines
Dokuments enthält einen Text, eine Zahl oder wahr oder falsch; ein Dokument, dessen Feld etwas anderes enthält oder
fehlt, wählt keine Bedingung daran aus, und in einer Ordnung danach kommt es zuletzt. In Go liest `plugin.OpenStore()`
`CAMUS_API` und das Token und gibt einen `StoreClient` mit `Get`, `Put`, `PutIf`, `Create`, `Delete` und `Query`
zurück; `plugin.ErrNotFound` und `plugin.ErrConflict` sind das, was 404 und 412 bedeuten.

### Grenzen

| | |
|---|---|
| eine Antwort eines Plugins | 1 MiB JSON (an eine Route: 12 MiB, ihr Body höchstens 8 MiB; des KI-Dienstes 16 MiB) |
| der Body einer Anfrage eines Besuchers | 1 MiB |
| eine Anfrage an das Plugin | `timeout` seiner Konfiguration (Standard 30 Sekunden); eine des KI-Dienstes `ai.timeout` (Standard 5 Minuten) |
| eine Seite wartet auf eine Funktion | `function_timeout` (Standard 2 Sekunden) |
| Anfragen an die Routen eines Plugins, je Live-Server | `requests_per_minute` von einer Adresse (Standard 60), sonst 429; 32 gleichzeitig, sonst 503 |
| Ereignisse, die das Plugin nicht angenommen hat | die letzten 100, unter **Plugins** |
| eine Notiz | 32 KiB JSON, sonst wird sie nicht aufbewahrt; ein `sheet` höchstens 100 Einträge, jeder Wert höchstens 8000 Bytes, und die längsten weiter gekürzt, bis die Notiz passt; `proposals` höchstens 10, jeder Wert höchstens 2000 Bytes |
| eine Prüfung | 100 Seiten je Anfrage; 100 Befunde je Antwort, jede Nachricht höchstens 2000 Bytes |
| der Speicher | 20 Sammlungen, jede höchstens 10.000 Dokumente und 16 MiB; ein Dokument 64 KiB, ein Schlüssel 256 Bytes; eine Abfrage 1000 Dokumente, und eine Antwort höchstens 4 MiB |
| eine Ansicht | 20 Ansichten je Plugin; 100 Blöcke, 500 Einträge oder Zeilen, 12 Spalten, 12 Kennzahlen, 20 Links, 10 Knöpfe eines Blocks, eines Eintrags oder einer Zeile; ein Text oder Hinweis 2000 Zeichen, jeder andere Text 300; eine Karte 5 Blöcke und 5 Zeilen |

## 8. In einer anderen Sprache

Ein Plugin ist ein HTTP-Server; jede Sprache, die einen hat, taugt. Was das Paket von Go tut, tut ein Plugin in einer
anderen Sprache selbst:

1. **Lauschen**, wo `CAMUS_PLUGIN_LISTEN` sagt: `unix:/pfad/zum.sock` (zuerst eine Socket-Datei entfernen, die ein
   beendetes Plugin hinterlassen hat) oder eine TCP-Adresse wie `:9301` oder `127.0.0.1:9301`.
2. **Das Token prüfen**: `Authorization: Bearer <CAMUS_PLUGIN_TOKEN>`, in konstanter Zeit verglichen; ohne es `401`.
3. **JSON antworten** (`Content-Type: application/json`), wie `plugin/openapi.yaml` es beschreibt, einen Fehler als
   `{"error": "…"}`; die Bodys von Routen in base64. Lass weg, wofür du nichts hast, und übergeh ein Feld einer Anfrage,
   das du nicht kennst.
4. **Enden** bei `SIGTERM`, innerhalb von fünf Sekunden; und, wenn Camus das Programm gestartet hat, sobald
   `CAMUS_PLUGIN_PARENT` nicht mehr die ID seines Elternprozesses ist, damit kein Plugin einen Server überlebt, der
   beendet wurde.
5. **Protokollieren**, wenn du magst, in Zeilen JSON mit `level` und `msg` auf stderr: Der Server behält ihre Stufe.

[`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py) tut all das in einer Datei mit der
Standardbibliothek von Python und antwortet, wie das Plugin in Go antwortet; ein Test von Camus startet jedes, wie der
Server es tut, und fragt beide dasselbe. Als `exec` läuft es mit `exec: ./plugin/examples/python/countdown.py` (es hat
eine `#!`-Zeile und darf ausgeführt werden); in einem eigenen Container mit `CAMUS_PLUGIN_LISTEN=:9301`.

## 9. Gute Praxis

* **Rechne mit einem Ereignis zweimal.** Die `id` eines Ereignisses bleibt dieselbe, wenn es noch einmal kommt: Bewahre
  auf, was du dazu getan hast, oder gib sie als den Schlüssel weiter, der eine zweite Anfrage wirkungslos macht
  (`Idempotency-Key`, die Caller Reference von CloudFront).
* **Sag, ob es noch einmal versucht werden soll.** Eine Einstellung fehlt, Daten sind nicht zu gebrauchen: Ein Fehler,
  der nicht weggeht, ist ein 4xx (`plugin.Permanent` in Go), und ein Administrator sieht ihn. Ein Dienst ist nicht
  erreichbar oder ausgelastet: 5xx oder 429, und Camus versucht es einen Tag lang wieder.
* **Geheimnisse aus der Umgebung.** Das Token einer API kommt über `pass_env` (in Kubernetes aus einem Secret), nie als
  Einstellung: Die Einstellungen einer Site stehen in ihrer Definition, in Git und in den Releases. Camus weist ein
  `env` zurück, dessen Name sagt, dass es ein Geheimnis hält. Protokolliere nie ein Geheimnis.
* **Sei schnell.** Eine Seite wartet höchstens 2 Sekunden auf eine Funktion: Gib deinen eigenen Anfragen ein kürzeres
  Timeout, antworte aus dem, was du aufbewahrst, und wähle `max_age` und `stale` so, dass die Seiten dich selten
  brauchen. Eine Funktion entscheidet nie, ob eine Seite funktioniert: Das Template zeigt an ihrer Stelle nichts.
* **Routen sind öffentlich.** Jeder kann ihnen alles schicken, und sie bekommen keine Cookies: Prüfe, was kommt,
  verlange selbst, was jemanden ausweist (die Signatur eines Webhooks), und schick Besucher lieber zu einer Seite der
  Site, als HTML zu antworten.
* **Freigabe und Nachweis.** Was eine Funktion oder eine Route gibt, ist nicht freigegeben und nicht aufbewahrt. Wo das,
  was Besucher sehen, freigegeben und als Nachweis aufbewahrt werden muss, zeig nur, was keines von beiden braucht. Ein
  Dienst eines anderen, den ein Plugin fragt, ist ein Drittanbieter, dessen Ausfall die Seiten überstehen.
* **Antworte in der Sprache.** Eine Funktion bekommt die Sprache der Seite, eine Route `Accept-Language`, und das
  Manifest hat seine `translations`.
* **Verlange, was du brauchst.** Jedes Ereignis, jede Aktion, Funktion und Route im Manifest ist ein Recht, das ein
  Administrator gewährt (siehe [*Rechte*](#rechte)): Nenne die Typen der Seiten, denen du folgst, statt jedes Typs, und
  gib eine Aktion der Rolle, die sie braucht. Ein Plugin, das nach einem Update mehr verlangt, behält, was es hatte, und
  tut das Neue erst, wenn es gewährt ist: Sag es in seinen Hinweisen zur Ausgabe.
* **Versioniere es.** Erhöhe `version` mit jeder Ausgabe des Plugins; die Ansicht Plugins zeigt sie. Leg das Programm
  mit `sha256` fest, wo Camus es startet.

## 10. Ein Plugin ausliefern

**Im Image von Camus**, vom Server gestartet: Kopiere das Programm ins Image und nenne es mit `exec`, mit seiner
Prüfsumme.

```dockerfile
FROM golang:1.26 AS countdown
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /out/countdown .

FROM ghcr.io/camus-cms/camus:<version>
COPY --from=countdown /out/countdown /countdown
```

```yaml
plugins:
  countdown:
    exec: /countdown
    sha256: 3f2a…           # sha256sum /out/countdown
    live: true
```

**Als Sidecar**, im Pod jedes Servers, der es betreibt (des Redaktionsservers, und der Live-Server bei `live: true`):

```yaml
containers:
  - name: countdown
    image: registry.example.org/countdown:1.0.0
    env:
      - {name: CAMUS_PLUGIN_LISTEN, value: "127.0.0.1:9301"}
      - name: CAMUS_PLUGIN_TOKEN
        valueFrom: {secretKeyRef: {name: countdown, key: token}}
```

```yaml
plugins:
  countdown:
    url: http://localhost:9301
    token_env: COUNTDOWN_TOKEN   # dasselbe Secret, in der Umgebung des Camus-Containers
    live: true
```

**Als eigener Dienst**: ein Deployment mit einem Service, `url: https://countdown.plugins.svc` und das Token aus
`token_file` oder `token_env`. Ein Dienst antwortet dann dem Redaktionsserver und allen Live-Servern.

## 11. Die Beispiele

| Beispiel | zeigt |
|---|---|
| [`plugin/examples/countdown`](../plugin/examples/countdown/main.go) | das Plugin dieses Dokuments in Go: eine Einstellung, eine Funktion mit einer Antwort, die bis Mitternacht gilt, eine Route, eine Aktion, ein Ereignis |
| [`plugin/examples/python/countdown.py`](../plugin/examples/python/countdown.py) | dasselbe in Python, das Protokoll von Hand |
| [`cmd/camus-cloudflare`](../cmd/camus-cloudflare) | `camus.release.live` für ein CDN, Leeren nach Adresse oder nach Cache-Tag, Aktionen einer Site |
| [`cmd/camus-cloudfront`](../cmd/camus-cloudfront) | dasselbe für CloudFront, die ID des Ereignisses als Caller Reference |
| [`cmd/camus-jobwall`](../cmd/camus-jobwall) | die Ereignisse der Seiten eines Typs, Notizen, Aktionen einer Seite, `Idempotency-Key` |
| [`cmd/camus-weather`](../cmd/camus-weather) | Funktionen mit `max_age` und `stale`, Routen als Proxy, der die Adresse des Besuchers von einem Drittanbieter fernhält, ein API-Schlüssel aus der Umgebung |
| [`cmd/camus-channel`](../cmd/camus-channel) | ein Kanal nach einem Profil: ein Blatt mit Aktionen einer Seite, ein mit HMAC signierter Webhook, die Anfragen einer REST-Schnittstelle mit Werten, die für die Seite vorgeschlagen werden, und den übrigen Tickets, ein Feed (siehe unten) |

## 12. camus-channel: ein Ort anderswo als Kanal

Die meisten Kalender einer Region, Ticketverkäufer und Portale haben keine API, für die man ein Plugin ein für alle Mal
schreiben könnte. `camus-channel` (im Image `/camus-channel`) macht jeden von ihnen zu einem Kanal, nach einem
**Profil** in YAML, ohne Code: Der Server führt das Programm einmal für jeden Ort aus, jedes mit seinem Profil in
`CHANNEL_PROFILE`. Unter Linux, wo es in seiner Sandbox läuft (siehe [*Die Sandbox*](#die-sandbox)), liest es das
Profil nur, wo `sandbox.read` es nennt.

```yaml
plugins:
  radio:                                  # der Name, den die Sites verwenden: plugins: {radio: {}}
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/radio.yaml}
    sandbox: {read: [/etc/camus/channels]}
  portal:
    exec: /camus-channel
    env: {CHANNEL_PROFILE: /etc/camus/channels/portal.yaml}
    sandbox: {read: [/etc/camus/channels]}
    pass_env: [PORTAL_SECRET]             # secret_env des Profils
    live: true                            # sein Profil hat feed: true
```

Ein Profil sagt, was der Ort ist (`title`, `description`, `translations`), welche Seiten er annimmt (`page_types`,
Standard `event`), was die Redaktion für jede Seite oder jeden Ordner einstellt (`fields`, wie in einem Manifest), was
eine Site einmal in ihrem Dialog einstellt (`settings`, etwa die Kontaktperson, nach der ein Formular fragt, für jede
Seite dieselbe), ob die Live-Server einen Feed von ihm ausliefern (`feed`) und, nach seiner Art (`kind`), wie die
Seiten dorthin kommen:

| kind | der Ort | was das Plugin tut |
|---|---|---|
| `form` | nimmt Veranstaltungen nur über ein Formular auf seiner Website an | macht für jede Seite das Blatt des Formulars, notiert sie als **zu tun** und bietet **Als eingetragen markieren** und **Als herausgenommen markieren** an, jedes, wo es passt |
| `webhook` | nimmt an, was an eine eigene Adresse gesendet wird | schickt jede Seite, die veröffentlicht, geändert oder zurückgezogen wird, als JSON per POST dorthin, signiert |
| `api` | hat eine eigene REST-Schnittstelle, etwa ein Ticketshop | schickt die Anfragen, die das Profil beschreibt, um eine Seite dort anzulegen, zu ändern und herauszunehmen; notiert, wo sie dort ist, schlägt Werte aus der Antwort für die Seite vor und sagt, wie es um die Tickets steht |
| `feed` | holt ab, was an ihn gesendet wird | nichts weiter: Die Live-Server liefern den Feed aus, die Seiten werden als **im Feed** notiert |

Auch ein Formular, ein Webhook oder eine api kann einen Feed haben (`feed: true`). Die Beispiele liegen in
[`cmd/camus-channel/examples`](../cmd/camus-channel/examples): ein Regionalkalender mit einem Formular, ein Portal mit
einem Webhook, ein Ticketshop bei [pretix](https://pretix.eu) mit einer api, ein Stadtkalender, der abholt.

**Ein Formular.** `form` ist die Adresse des Formulars, `sheet` seine Felder in seiner Reihenfolge, jedes mit einem
`label`, wie das Formular es nennt, und einem `value`, einer Vorlage von Go (`text/template`), die den Wert aus der
Seite macht:

```yaml
kind: form
title: Event tips of the radio
form: https://radio.example/event-tips
fields:
  - {name: category, label: Category, type: select, options: [Concert, Theater, Market]}
sheet:
  - {label: Title, value: "{{.LD.name}}", max: 80, required: true}
  - {label: Date, value: '{{date "02.01.2006" .LD.startDate}}', required: true}
  - {label: Time, value: '{{date "15:04" .LD.startDate}}'}
  - {label: Place, value: '{{get .LD "location.name"}}, {{get .LD "location.address.addressLocality"}}'}
  - {label: Category, value: "{{.Channel.category}}", map: {Concert: Music}, choices: [Music, Theater, Market]}
  - {label: Text, value: "{{plain .LD.description}}", kind: long, max: 1200}
  - {label: Image, value: '{{get .LD "image.contentUrl"}}', kind: file, help: Upload it in the field Image.}
```

Eine Vorlage sieht `.Page` (die Seite, wie Camus sie sendet: `.Page.Title`, `.Page.Link`, `.Page.Fields.teaser`),
`.LD` (was schema.org über sie sagt: `.LD.startDate`, `.LD.location.name`), `.Channel` (die Werte der Felder des
Kanals) und `.Site` (`.Site.Title`, die Einstellungen als `.Site.Settings.contact_email`), und diese Funktionen:

| Funktion | gibt |
|---|---|
| `get .LD "location.address.postalCode"` | den Wert an einem Pfad von Schlüsseln, `""`, wo es keinen gibt |
| `date "02.01.2006" .LD.startDate` | ein Datum oder eine Zeit von schema.org in einem Layout von Go |
| `plain .Page.Fields.body` | Markdown als reinen Text: ohne Zeichen, Links als ihr Text |
| `cut 200 .LD.description` | höchstens so viele Zeichen, an einem Wort gekürzt, mit „…“ |
| `join ", " .Page.Fields.tags` | die Werte einer Liste, verbunden |
| `default "free" .Page.Fields.price` | den Wert, oder den ersten, wo er leer ist |
| ``match `\d{5}` .x`` | den ersten Treffer eines regulären Ausdrucks von Go, oder den seiner ersten Gruppe, wo er eine hat: die Postleitzahl einer Adresse in einer Zeile |
| ``replace `\s+\d+\w?$` "" .x`` | jeden Treffer ersetzt (`$1` für die erste Gruppe): die Straße ohne ihre Hausnummer |
| `json .Page.Title` | den Wert als JSON, `null` für keinen: für den Body einer Anfrage (eine api) |
| `slug 50 .Page.URL` | einen Namen aus Kleinbuchstaben, Ziffern und `-` mit höchstens so vielen Zeichen; ein längerer endet in einem Stück seines Hashs, damit er sein eigener bleibt |
| `path .Channel.event` | den Wert als ein Teil einer Adresse, sein `/` und `?` maskiert |
| `pluck "available" .Answer.results` | den Wert an einem Schlüssel (einem Pfad von Schlüsseln) jedes Objekts einer Liste |
| `where "closed" false .Answer.results` | die Objekte einer Liste, deren Wert an einem Schlüssel der angegebene ist |
| `total (pluck "left" .x)` | die Summe der Zahlen einer Liste; `""`, wo eine davon keine ist (`null`, ohne Grenze) |
| `any (pluck "available" .x)` | ob einer der Werte einer Liste wahr ist, eine Zahl außer 0 oder ein Text |

Ein Feld des Blatts kann `required` sein (eine Seite ohne Wert wird als **fehlgeschlagen** notiert, bis sie einen
hat), ein `max` in Zeichen haben (ein längerer Wert wird gekürzt und markiert), eine `map`, die einen Wert in die
Worte des Formulars übersetzt, `choices` (ein anderer Wert wird markiert), eine Art (`kind`: `long`, `file`) und eine
`help`. Sobald eine Person die Seite dort eingetragen hat, bewahrt **Als eingetragen markieren** einen Fingerabdruck
jedes Werts in der Notiz auf; ändert sich die Seite später so, dass ein Wert, den das Formular hält, nicht mehr
stimmt, fragt die Notiz wieder, die geänderten Felder markiert. Eine Änderung, die nichts berührt, was das Formular
hält, fragt nichts. Eine Seite, die zurückgezogen wird, nachdem sie eingetragen war, bittet darum, sie dort
herauszunehmen (**Als herausgenommen markieren** verwirft die Notiz); eine, die nie eingetragen war, wird vergessen.
**Als eingetragen markieren** wird angeboten, solange etwas einzutragen ist (die Seite ist dort neu oder geändert),
**Als herausgenommen markieren**, sobald etwas eingetragen war; einer Seite, der ein Wert fehlt, den das Formular
braucht, wird nichts zum Eintragen angeboten, bis sie ihn hat.

| wie die Seite steht | Zustand | Text der Notiz | angeboten |
|---|---|---|---|
| gesendet, noch nicht eingetragen | zu tun | Im Formular eintragen | Als eingetragen markieren |
| eingetragen | dort | Im Formular eingetragen | Als herausgenommen markieren |
| seitdem geändert, in dem, was das Formular hält | zu tun | Seit dem Eintragen geändert: Änderungen eintragen | Als eingetragen markieren, Als herausgenommen markieren |
| ein Wert, den das Formular braucht, fehlt | fehlgeschlagen | Etwas, das das Formular braucht, fehlt | Als herausgenommen markieren, wo sie eingetragen war |
| nicht mehr gesendet oder von der Website verschwunden, nachdem sie eingetragen war | zu tun | Nicht mehr gesendet oder von der Website verschwunden: dort herausnehmen | Als herausgenommen markieren |

**Ein Webhook.** `url` ist, wohin die Seiten gehen (`https://` oder `http://` für einen Dienst neben dem Server),
`secret_env` die Variable der Umgebung mit dem Geheimnis, das sie signiert, `token_env` eine mit einem Token, das als
`Authorization: Bearer` mitgeht (beide optional; die Konfiguration reicht sie mit `pass_env` weiter). Jede Seite geht
dorthin als

```json
{"id": "r-20261124-0930@…:demo:/events/advent-market", "type": "published", "time": "2026-11-24T09:30:12Z",
 "site": {"name": "demo", "title": "Lindenhain", "url": "https://example.org"},
 "page": {"url": "/events/advent-market", "link": "https://example.org/events/advent-market", "type": "event",
   "title": "Advent market", "language": "en"},
 "channel": {"category": "Market"},
 "jsonld": {"@type": "Event", "name": "Advent market", "startDate": "2026-12-05T14:00:00+01:00", "…": "…"}}
```

mit den Headern `X-Camus-Event` (`published`, `changed`, `withdrawn`), `X-Camus-Delivery` (die `id`, dieselbe, wenn es
wiederkommt: Camus liefert mindestens einmal) und `X-Camus-Signature: t=<sekunden>,sha256=<hex>`, dem HMAC-SHA256 von
`<sekunden>.<body>` mit dem Geheimnis. Der Ort prüft es so (`Verify` im Paket des Plugins tut dasselbe in Go):

```python
import hashlib, hmac, time

def verify(secret: bytes, header: str, body: bytes, max_age=300) -> bool:
    parts = dict(p.split("=", 1) for p in header.split(","))
    if abs(time.time() - int(parts["t"])) > max_age:
        return False
    mac = hmac.new(secret, parts["t"].encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(mac, parts["sha256"])
```

Eine Antwort 2xx nimmt es an: Die Seite wird als **dort** notiert, oder so, wie die Antwort sagt, wo sie JSON mit
`state` (`done`, `pending`, `rejected`), `message` und `url` ist (wo die Seite dort ist). 429, 5xx und ein Fehler des
Netzes kommen später wieder; 401, 403 und 404 werden als **fehlgeschlagen** notiert (das Profil stimmt nicht), ein
anderes 4xx als **abgelehnt**, mit der `message` der Antwort. Eine zurückgezogene Seite, die angenommen wurde, wird
vergessen.

**Eine api.** `api` beschreibt die Schnittstelle des Orts Anfrage für Anfrage; jeder Wert außer `base` ist eine
Vorlage, mit den Funktionen oben und, neben dem, was ein Blatt sieht, `.ID` (die ID der Seite dort) und `.Answer` (das
JSON, das der Ort geantwortet hat):

```yaml
kind: api
title: Tickets im Shop
token_env: SHOP_TOKEN
api:
  base: https://shop.example/api/v1          # jede Anfrage geht unter seinen Host
  headers: {Authorization: "Token {{.Token}}"}   # Standard mit token_env: Authorization: Bearer
  id: '{{slug 50 .Page.URL}}'                # die ID der Seite dort, aus der Seite
  create:   {method: POST,  url: /events/, body: '{"slug": {{json .ID}}, "name": {{json .Page.Title}}}'}
  update:   {method: PATCH, url: '/events/{{path .ID}}/', body: '{"name": {{json .Page.Title}}}'}
  withdraw: {method: DELETE, url: '/events/{{path .ID}}/'}
  answer:
    link: '{{.Answer.public_url}}'           # wo die Seite dort ist
    state: '{{if .Answer.live}}done{{else}}todo{{end}}'
    text: '{{if not .Answer.live}}Not on sale yet{{end}}'
  propose:
    - {field: ticket_url, value: '{{.Answer.public_url}}', label: The shop of the event}
  availability:
    url: '/events/{{path .ID}}/availability/'
    sold_out: '{{not .Answer.available}}'
    left: '{{.Answer.left}}'
    few: 20                                  # sagt ab 20 abwärts, wie viele übrig sind
    max_age: 60
```

`base` ist, wo die Schnittstelle ist (`https://` oder `http://` für einen Dienst neben dem Server); die Adresse jeder
Anfrage ist ein Pfad darunter oder eine ganze Adresse auf seinem Host, damit nichts, was die Redaktion eingibt, eine
Anfrage oder das Token anderswohin schickt. `headers` gehen mit jeder Anfrage, `.Token` ist nur dort das Token aus
`token_env`. `id` macht die ID der Seite dort aus der Seite; es darf die Adresse, den Link, den Typ, den Titel und die
Sprache der Seite, die Werte des Kanals und die Einstellungen der Site nutzen, denn mehr wissen die Live-Server von
einer Seite nicht, wenn sie nach der Verfügbarkeit fragen. Eine Anfrage hat eine `method` (Standard `POST` für
`create`, `PATCH` für `update`, `DELETE` für `withdraw`), eine `url` und einen `body` (JSON; ein Body, der kein JSON
ist, lässt die Notiz scheitern). Camus bewahrt die ID in der Notiz (`data.id`):

* Eine Seite, die veröffentlicht oder geändert wird und dort ist (eine ID in ihrer Notiz), wird mit `update` geändert;
  wo der Ort 404 oder 410 antwortet, wird sie mit `create` neu angelegt. Eine, die es nicht ist, wird mit `create`
  angelegt; wo der Ort das ablehnt (ein anderes 4xx), sagt die Notiz, warum. Eine Seite ändert und nimmt nur heraus, was
  sie selbst dort angelegt hat, nach der ID in ihrer Notiz: Was unter der ID dort ist, die `id` aus ihr macht, kann das
  einer anderen Seite sein (`slug` macht aus `/events-spring` dasselbe wie aus `/events/spring`), deren Redakteure
  andere sein können. Ein Profil ohne `update` schickt für jede Änderung `create`.
* Eine zurückgezogene Seite wird mit `withdraw` herausgenommen, nach der ID in ihrer Notiz; eine ohne, wo die Anfrage
  `.ID` nennt, hat dort nichts angelegt. Die Notiz geht, sobald der Ort das annimmt oder 404 oder 410 antwortet. Ein
  Profil ohne `withdraw` lässt, was gesendet wurde.
* Eine Antwort 2xx nimmt die Seite an: `answer.id` liest die ID, die der Ort ihr gab (Standard: die, mit der sie
  gesendet wurde), `answer.link`, wo sie dort ist, `answer.state`, wie sie steht (`done`, der Standard, `pending`,
  `todo`, `rejected`), `answer.text`, was die Notiz sagt (Standard **Gesendet**); `propose` macht die Werte, die für
  die Seite vorgeschlagen werden (siehe *Vorschläge*), ein leerer schlägt nichts vor. 429, 5xx und ein Fehler des Netzes
  kommen später wieder; 401, 403 und 404 werden als **fehlgeschlagen** notiert, ein anderes 4xx als **abgelehnt**, mit
  `message`, `detail` oder `error` der Antwort.
* `availability` macht das Plugin zu einem Kanal, der sagt, wie es um die Tickets steht (siehe *Verfügbarkeit*; führ es
  mit `live: true` aus): eine Anfrage (`method` Standard `GET`), aus deren Antwort `sold_out` (`true`, wo keine übrig
  sind) und `left` (eine Zahl, `""`, wo der Ort es nicht sagt) lesen; `left` wird ab `few` abwärts gesagt (0: immer),
  `link` kann die Adresse des Shops geben. Eine Seite, die der Ort nicht kennt (404), sagt nichts.

Das Beispiel [`pretix.yaml`](../cmd/camus-channel/examples/pretix.yaml) macht jede Veranstaltung zu einer Veranstaltung
eines pretix-Shops: eine Kopie einer Vorlage, die die Produkte, Kontingente und Preise hat (pretix legt über seine
Schnittstelle allein keine Veranstaltung an, die verkauft), genannt im Feld **Vorlage** des Kanals, des Veranstalters,
den die Site einstellt; Titel, Zeit und Ort folgen der Seite. Der Shop wird als **zu tun** notiert, bis ihn jemand in
pretix live schaltet, seine Adresse wird für das Feld `ticket_url` vorgeschlagen, und die übrigen Tickets kommen aus den
Kontingenten, die für die Veranstaltung zählen. Eine zurückgezogene Veranstaltung geht im Shop offline, denn eine mit
Bestellungen lässt sich dort nicht löschen.

**Ein Feed.** `kind: feed` (oder `feed: true` neben einer anderen Art): Führ das Plugin mit `live: true` aus und gib
dem Ort die Adressen, die der Dialog des Ordners zeigt, `https://<site>/-/channels/<name>.ics` oder `.jsonld`
(siehe *Feeds* oben).
