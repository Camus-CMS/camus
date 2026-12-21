# Die Konzepte von Camus

[English](CONCEPTS.md) · **Deutsch**

Wie Camus innen arbeitet: welchen Weg eine Anfrage nimmt, was eine Seite, ein Theme, eine Erweiterung und ein Paket
sind, wie Medien, Releases und das Veröffentlichen funktionieren, und was es sicher hält. Für alle, die Sites, Themes
und Erweiterungen auf Camus bauen oder an Camus selbst arbeiten; wie man es einrichtet, sagt [SETUP.de.md](SETUP.de.md),
wie man es betreibt, [OPERATIONS.de.md](OPERATIONS.de.md).

## Request-Pipeline

```
Source (Live: aktives Release | Redaktion: VFS | Audit: Release/Zeitpunkt) + ihre Sites (Site-Store)
                                  │
Host/X-Forwarded-Host ─► Site ────┤
                                  │
  Authz ─► Path-Translation ─► Request-Blocker ─► Dispatcher ─► Cache ─► Render
  Rollen    Site-Root + Pfad       Methode, "_"/"."-    View wählen,  nur bei  Template (full/teaser/…),
  (Header)  → Resource-Pfad        Pfade, Deny-Regex    antwortet     Releases API (JSON), Redirect, …
```

| Key-Feature | Wo | Stand |
|---|---|---|
| Phasen Authz → Translation → Blocker → Dispatcher → Cache → Render; jede umschließt die folgenden (Middleware) | `internal/pipeline` | ✔ |
| Pfad → Datei (Model) | `site.Candidates` (`/a/b` → `<root>/a/b.yaml` bzw. `…/b/index.yaml`) | ✔ |
| Dispatcher wählt die View, Render den Handler dazu | `internal/render` (`Handler`-Interface, `Match(env, view, model)`) | ✔ Template, API, Redirect, iCal, Feed |
| Themes (Layout, Assets, Einstellungen, ZIP-Upload) | `internal/theme` | ✔ |
| Erweiterungen: Typen, Elemente, Ansichten und Themes, die zusammengehören, je Site gewählt | `internal/theme/extension.go`, `/extensions` | ✔ Verzeichnisse, das Hochladen eines ZIPs, Pakete für einen Katalog (`camus package`), der Katalog mit seiner Ansicht, installieren, aktualisieren und entfernen, die Suche nach neuen Versionen und Rückzügen mit der E-Mail ([CATALOG.de.md](CATALOG.de.md)) |
| Sprachpakete: Camus in weiteren Sprachen, nur Daten (die Oberfläche, die Anmeldeseiten, die E-Mails, was der Kern auf den Sites zeigt, Datum und Zahlen) | `internal/langpack`, `/languages` | ✔ Englisch und Deutsch eingebaut, das Hochladen eines ZIPs, Pakete für einen Katalog, die Vorlage und die Prüfung (`camus language`) |
| Typen, Felder, Content-Elemente und ihre Prüfung: der Kern und was ein Theme ergänzt | `internal/schema` (`core.yaml`, `Registry`) | ✔ |
| Fullpage / Teaser / Headless | View via `.json`-Endung, `Accept`, `?view=`; Teaser über `{{ .Env.Render . "teaser" }}`; die Abfrage der Seiten einer Site (`/-/pages.json`, `render.Env.Query`, [API.de.md](API.de.md#die-seiten-einer-site-abfragen)) | ✔ |
| Resource-Driver als virtuelles FS | `internal/resource` (VFS mit Mount-Punkten) | ✔ fs, mem · sql (kompiliert, nicht gegen eine DB getestet) |
| Live-/Redaktionsserver + Publishing | `internal/publish`, `internal/admin` | ✔ |
| Nachvollziehbarkeit, Wiederherstellung, Audit-Server | Releases + Aktivierungs-Log, `activate`/`checkout`, Modus `audit` | ✔ |
| Stateless/skalierbar, Cache, NFS oder ein Bucket | Live-Pods pollen den `ACTIVE`-Zeiger, und der Redaktionsserver teilt ihnen jeden Wechsel mit (`internal/livenotify`); Cache-Key enthält die Release-ID; die Speicher in einem Verzeichnis oder einem Bucket (`internal/objectstore`, `internal/publish/bucketstore.go`) | ✔ In-Memory-Cache, S3 und S3-kompatible Dienste, Azure Blob Storage, Google Cloud Storage · Redis/Infinispan: Interface da, Adapter fehlt |
| Multisite | `internal/site` (der Site-Store `/site-store`, eine Datei je Site, versioniert mit den Releases; Host / `X-Forwarded-Host`, Wildcards, Default-Site, vom Netz) | ✔ |
| Schutz vor broken Links | `internal/linkcheck` (siehe unten) | ✔ |
| Suchmaschinen: eine Adresse je Seite und ein Host je Site, robots.txt, Sitemap, die Tags im Kopf | `pipeline.Dispatcher`, `pipeline.Engine.CanonicalHost`, `internal/render/seo.go` | ✔ |
| Suche einer Site: Wortformen, Tippfehler, Phrasen, Dokumente nach ihrem Text (PDF, Word, PowerPoint, OpenDocument), geschützte Seiten herausgefiltert, im Release; was Besucher suchen | `internal/search`, `internal/filetext`, `internal/render/search.go`, `internal/render/documents.go`, `internal/render/documents_files.go`, `internal/publish/search.go`, `internal/admin/search_api.go` | ✔ |
| Besucherstatistik ohne Cookies: Seitenaufrufe, Besuche mit Einstiegs- und Ausstiegsseiten und der Absprungrate (auch jeder Einstiegsseite), die Zeit auf einer Seite, geschätzt aus dem nächsten Aufruf, Besucher eines Tages und jeder Seite (ein gesalzener Hash des Tages in einem HyperLogLog), geöffnete Dateien, gesendete Formulare, Ziele, Quellen, Kampagnen, Geräte, Adressen, die es nicht gibt, jede Liste als CSV; mit einem Skript je Site, standardmäßig aus und, wo die Site es will, zuerst fragend (mit einer eigenen Frage in der Sprache der Seite oder über ein Consent-Tool der Site), die Zeit, die eine Seite zu sehen war, und die Links zu anderen Sites, denen gefolgt wurde; Besuche, Besucher, Ereignisse und Ziele als Metriken für Grafana | `internal/analytics`, `pipeline.Engine.Visits`, `internal/admin/analytics_api.go`, `deploy/monitoring/grafana/camus-visitors.json` | ✔ |
| Feeds der Übersichten (RSS 2.0) für Feed-Reader und soziale Netzwerke, Podcasts für Podcast-Apps und Verzeichnisse | `internal/render/feed.go`, `internal/render/podcast.go` | ✔ |
| Medien einmal beschreiben: Beschreibung, Bildunterschrift, Urhebervermerk, Rechte, Ablauf; IPTC/XMP; wo verwendet ([DAM.de.md](DAM.de.md)) | `internal/media/embedded.go`, `internal/admin/media_api.go`, `internal/render/mediameta.go` | ✔ Stufen 1 bis 3: Bibliothek für Medien, Duplikate, Datenströme, Kontingente, Archive, Standort entfernt, Bildbeschreibung als Pflicht, Zuschnitte um einen Fokuspunkt, AVIF und verlustbehaftetes WebP, Varianten im Release, beim Veröffentlichen gerechnet · gemeinsame Inhalte, Vorschaubilder für PDFs und Videos, externe DAMs geplant |
| Barrierefreiheit: jede Seite, wie Besucher sie bekommen, darauf geprüft, was Menschen aussperrt (Bilder, Links, Schaltflächen, Felder, Frames, Tabellen, Überschriften, nach WCAG 2.1), im Editor mit den Entwürfen, unter den Hinweisen und beim Veröffentlichen; was das Theme schreibt, vom Inhalt unterschieden | `internal/a11y`, `internal/render/check.go`, `internal/admin/accessibility_api.go`, `internal/publish/accessibility.go`, `internal/render/captions.go`, `internal/ui/web/js/accessibility.js`, `internal/ui/web/js/dialogs.js`, `tools/a11y` | ✔ Stufen 1–4: die Prüfung, Pflicht je Site, ein Bericht, der Kontrast eines Themes, die Sprache einer Passage, Untertitel, Tabellen mit Kopfspalte und Beschriftung, die Erklärung mit dem, was die Prüfung findet; die Redaktionsoberfläche und die Themes nach WCAG 2.1 AA (die Tastatur im Dialog gehalten, Namen, Kontrast, Sprunglinks), geprüft mit axe-core |
| Export und Import einer Site: ihr Arbeitsstand (Seiten, Dateien mit ihren Metadaten, Einstellungen, Muster, Navigation) als ZIP-Archiv, in eine andere Site übernommen mit den Prüfungen jedes Imports; ein Dialog, der einen Export aus Camus, WordPress oder TYPO3 erkennt ([EDITORIAL.de.md](EDITORIAL.de.md#export-und-import)) | `internal/admin/siteexport_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ |
| Umzug von WordPress: Beiträge, Seiten, Medien, Menü und alte Adressen aus einem Export (WXR, ein ZIP mit den Uploads) oder über die REST-API einer Site, die online ist, die Blöcke von Gutenberg als Inhaltselemente, ein Bericht dessen, was nicht übernommen wurde ([EDITORIAL.de.md](EDITORIAL.de.md#umzug-von-wordpress)) | `internal/wordpress`, `internal/siteimport`, `internal/admin/wordpress_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ · die Kommentare der Besucher aus einer Exportdatei · die Kommentare über die REST-API, die Beitragstypen von Plugins, eigene Felder und die Übersetzungen von WPML oder Polylang offen |
| Umzug von TYPO3: der Seitenbaum an seinen Adressen, die Inhaltselemente (auch die von Bootstrap Package, container und gridelements), die Nachrichten der Extension news, Dateien, Übersetzungen und Weiterleitungen aus dem Export von Import/Export (XML, ein ZIP mit dem Ordner seiner Dateien und der Konfiguration der Site) ([EDITORIAL.de.md](EDITORIAL.de.md#umzug-von-typo3)) | `internal/typo3`, `internal/siteimport`, `internal/admin/typo3_api.go`, `internal/admin/siteimport_api.go`, `internal/ui/web/js/site-import.js` | ✔ · T3D, Formulare, Besucherkonten, andere Plugins und die alten Adressen von Nachrichten offen; kein Import aus Joomla |
| KI-Unterstützung: Vorübersetzen, Schreiben im Formular, Beschreibungen und Fokuspunkte von Bildern, ein Hilfe-Assistent; der Dienst als eines der Plugins (siehe die nächste Zeile) | `internal/ai`, `internal/ai/help`, `internal/plugins/ai.go`, `plugin/ai.go`, `cmd/camus-ai-openai`, `cmd/camus-ai-bedrock`, `internal/admin/ai_api.go` | ✔ OpenAI-kompatible Dienste (OpenAI, Ollama, vLLM, LiteLLM …) und Amazon Bedrock · ein Glossar für Übersetzungen geplant |
| Plugins: eigene Programme im Container, als Sidecar oder als Dienst (HTTP/JSON, CloudEvents), die hören, was live ging, den Seiten eines Typs folgen, sich etwas an einer Seite notieren, Aktionen in der UI anbieten, Ansichten und Karten im Dashboard zeigen, die Camus zeichnet, Einstellungen je Site haben, den Templates Funktionen geben, auf Routen in den Sites antworten, Seiten als Kanal annehmen, Seiten vor einem Release prüfen, zu eigenen Zeiten arbeiten, Dokumente in einem Speicher ablegen und für den KI-Dienst antworten | `plugin` (das Protokoll und das SDK für Go), `internal/plugins`, `internal/admin/plugins_api.go`, `internal/admin/plugin_views_api.go`, `cmd/camus-cloudflare`, `cmd/camus-cloudfront`, `cmd/camus-jobwall`, `cmd/camus-weather`, `cmd/camus-channel` | ✔ Releases, die live gingen, Ereignisse von Seiten, Notizen, Aktionen für eine Site und eine Seite, Ansichten und Karten als Daten gezeichnet, Funktionen für Templates und Routen auf den Live-Servern, Kanäle, Prüfungen, die ein Release aufhalten, Zeitpläne, ein Speicher je Plugin (Redaktionsserver), Rechte, die ein Administrator einzeln gewährt, eine Sandbox für die im Container (Linux), die sie über einen Proxy von Camus an die gewährten Hosts hält; Cloudflare, CloudFront, Jobwall, das Wetter, ein Ort anderswo als Kanal · offen: der Speicher auf den Live-Servern |
| Cache-Tags: die Live-Server nennen, was eine Antwort zeigt (ihre Dateien, Ordner und Fassungen in anderen Sprachen), die Ereignisse, was zu leeren ist | `internal/cachetag`, `internal/pipeline/cachetags.go`, `internal/config/cachetags.go` | ✔ die Header von Cloudflare, CloudFront, Fastly, Akamai, Bunny und KeyCDN; die Plugins für Cloudflare und CloudFront leeren nach Tag |
| Beobachtbarkeit: Log und Access-Log (JSON), Metriken und Traces mit OpenTelemetry (OTLP, Prometheus) | `internal/telemetry`, `deploy/monitoring` (Dashboards und Alerts für Grafana, die Besucher aus dem Access-Log), siehe [*Beobachtbarkeit*](OPERATIONS.de.md#beobachtbarkeit-logs-metriken-traces) | ✔ |

## Seiten, Themes und Erweiterungen

### Model

Eine YAML-Datei mit `type`, `title`, `meta`, `fields`. Anker und Aliase werden gelesen, aber kein YAML, dessen Aliase
ausgeschrieben mehr als 100.000 Werte hinzufügen, oder das Zehnfache seiner eigenen, wo das mehr ist: Es wird beim Lesen
abgewiesen, eine Seite wie jede andere Datei, weil jeder Gang durch seine Werte durch jede Kopie ginge (ein „Billion
Laughs“). Der `type` wählt zusammen mit der View das Template des Themes (`<type>.<view>.gohtml`, Fallback
`default.<view>.gohtml`).

**Themes**. Ein Theme ist ein Verzeichnis `/themes/<name>/` im virtuellen Filesystem, oder
`/extensions/<erweiterung>/themes/<name>/`, wenn eine Erweiterung es mitbringt:

```
themes/paper/
  theme.yaml              version (Pflicht), title, description, author, config, settings, styles; als Paket
                          license, homepage, camus, icon (siehe Pakete unten)
  templates/
    layout.gohtml         optional: umhüllt die "full"-Ansicht, der Inhalt steht in {{ .Content }}
    mail.gohtml           optional: der Rahmen der E-Mails an die Besucher (siehe E-Mail-Abos)
    <type>.<view>.gohtml  article.full, article.teaser, article-list.full, … ; default.<view> als Fallback;
                          <type>.mail und default.mail: eine Seite als E-Mail eines Newsletters (sonst die eingebaute)
    field-<gruppe>.gohtml optional: das Aussehen einer Art von Feld, wo Env.Fields die Felder einer Seite nach ihrer Art
                          zeigt (facts, textarea, blocks, image, url, references, list, object, elements; sonst das
                          eingebaute)
    partials/*.gohtml     beliebige weitere Dateien mit {{ define }}-Blöcken (Namen = Dateinamen, eindeutig)
  assets/css/…            statische Dateien, ausgeliefert unter /assets/… (reserviert!)
```

* **Pro Site:** `<site-root>/_site.yaml` (ein Model vom Typ `site`, nie öffentlich) wählt Theme, Erweiterungen und
  Einstellungen; ohne die Datei gilt das eingebaute Theme `camus-default`.
  ```yaml
  type: site
  fields:
    theme: paper
    extensions: [club]            # siehe Erweiterungen unten
    settings: {accent: "#0a6e4f", font: sans}
    synonyms:                     # die Wörter, die ihre Suche füreinander nimmt, siehe Suche
      de: ["Auto, PKW, Wagen", "Obst => Apfel, Birne"]
  ```
* **Einstellungen**: Das Theme deklariert sie in `theme.yaml` (`text`, `boolean`, `select`, `color`, `number`, `image`,
  mit Default); die Werte je Site stehen in `_site.yaml` und kommen in Templates als `.Settings.<name>` an. `.Config`
  ist die feste Theme-Konfiguration, `.Theme` das Manifest. Eine Farbe sagt unter `contrast`, womit sie im hellen Schema
  steht (`against`: eine Farbe oder eine andere Farbeinstellung; `darken`: wie viel Prozent Schwarz das Theme ihr dort
  beimischt; `use`: wofür, übersetzt mit den `translations` des Themes), und die Einstellungen in der
  Redaktionsoberfläche zeigen den Kontrast der gewählten Farbe mit jeder, markiert unter den 4,5:1, die WCAG 2.1 von
  Text verlangt. Die mitgelieferten Themes sagen es von ihrem Akzent.
* **Stile** im Fließtext: Ein Absatz, eine Überschrift oder ein Zitat kann einen haben (`{.lead}` an seinem Ende,
  neben einer Sprungmarke `{#name .lead}`), und ebenso ein Stück Text darin (`[Text]{.accent}`, auch ein Link:
  `[Text](Ziel){.accent}`); beide kommen als Klasse `style-<name>` ihres Elements heraus, der das Stylesheet des Themes
  ihr Aussehen gibt. Der Kern hat ein paar, die jedes Theme anbietet: für Blöcke `lead`, `note`, `warning`, `small` und
  `center`, für Text `accent`, `large` und `small`. `.Env.Head` schreibt ihr Aussehen in den Kopf der Seite, mit
  Selektoren ohne Gewicht (`:where(.style-lead)`), sodass jede Regel des Themes für die Klasse gewinnt. Seine
  Farben sind zwei Variablen des Themes: `--accent-text`, sein Akzent als Farbe von Text (lesbar auf dem Hintergrund,
  hell und dunkel), und `--accent-soft`, ein heller Hintergrund darin; ohne sie kommen sie aus der Farbe des Texts. Die
  mitgelieferten Themes definieren beide. Ein Theme nennt seine eigenen unter
  `styles` in `theme.yaml`, mit der Beschriftung, die der Editor zeigt (übersetzt mit seinen `translations`); nennt es
  einen Stil des Kerns, gibt es ihm seine eigene Beschriftung und sein eigenes Aussehen (der Kern schreibt dann keines
  dafür):
  ```yaml
  styles:
    blocks:
      - {name: note, label: Tip}       # ein eigenes Aussehen für einen Stil des Kerns
      - {name: boxed, label: Box}
    text:
      - {name: brand, label: Brand color}
  ```
  Der Editor bietet die Stile des Kerns an, danach die des Themes. Ein Stil, den das Theme nicht kennt, bleibt im Text
  und behält seine Klasse.
* **Templates** sind Go-Templates. Daten: `.Model`, `.Settings`, `.Config`, `.Theme`, `.Site`, `.View`, `.Env`, im
  Layout zusätzlich `.Content`.
  * **Views** sind frei benennbar: `<type>.<view>.gohtml`. Üblich sind `full`, `teaser` und `card`; `?view=card` ruft
    eine Ansicht direkt auf, `{{ .Env.Render "ref:/…" "card" }}` bettet sie ein (fehlende Ziele bleiben leer).
  * **Die Überschrift einer eingebetteten Ansicht** nimmt ihre Ebene von der Liste, in der sie steht, damit die
    Überschriften einer Seite keine überspringen (WCAG 1.3.1): Die Ansicht schreibt
    `<h{{.Env.HeadingLevel}}>…</h{{.Env.HeadingLevel}}>`, und die Liste sagt mit `Under`, unter welcher Überschrift sie
    steht: `{{(.Env.Under 1).Render . "teaser"}}` direkt unter dem Titel der Seite (die Teaser bekommen h2), `Under 2`
    unter einer eigenen Überschrift h2, wie ein Listen-Element mit Titel; sagt die Liste nichts, h3. Die Übersichten und
    Listen-Elemente des Kerns und der mitgelieferten Erweiterungen sagen es. Ein Theme gestaltet den Titel einer Karte
    über eine Klasse, nicht über `h3`, damit er auf jeder Ebene gleich aussieht.
  * **`.Env`:** `Asset "css/x.css"` (→ `/assets/…?v=<hash>`), `MediaURL "ref:/media/x.png"`,
    `Picture`/`ImageURL`/`SrcSet`/`ImageSize`/`FocusPosition`/`Placeholder` (Bildvarianten, Zuschnitte und
    Platzhalter, siehe unten),
    `AltText ziel eigene`/`Caption ziel eigene`/`Credit ziel`/`MediaMeta ziel` (Beschreibung, Bildunterschrift,
    Urhebervermerk und Metadaten eines Mediums, siehe Medien), `Captions video` (die Untertitel eines Videos: die
    WebVTT-Dateien neben ihm, `vortrag.de.vtt` für `vortrag.mp4`, jede mit `.URL`, `.Lang`, `.Label` und `.Default`, die
    in der Sprache der Seite zuerst und zuerst gezeigt), `Href "/"`, `URL ziel`, `PublicPath ziel`, `Render ziel view`,
    `Children "/pfad" limit` (jede Seite direkt in einem Ordner, die neuesten zuerst), `Articles "/pfad" limit` (nur
    seine Artikel; `ArticlePage` blättert durch sie, siehe [*Events*](SITES.de.md#events-veranstaltungen)),
    `ArticlesBelow "/pfad" limit` (die Artikel eines Ordners und aller Ordner darunter, die neuesten zuerst: die
    neuesten Meldungen einer ganzen Site wie auf der Titelseite einer Zeitung; liest die Ordner bei jedem Rendern,
    gehört also auf eine Seite oder zwei), `ChildrenOfType "typ" "/pfad" limit` (alle vier lassen aus, was der Besucher
    nicht sehen darf, siehe [*Geschützte Seiten*](SITES.de.md#geschützte-seiten)), `Find "/_navigation"` (versteckte
    Models wie Navigationen; `nil`, wenn es sie nicht gibt), `Parent ziel` (die Seite an der nächsten Adresse darüber:
    für `/programm/musik/konzert` die Seite `/programm/musik`; ein Ordner ohne Indexseite wird übersprungen; `nil` für
    die Startseite) und `Ancestors ziel` (alle darüber, von der Startseite an: der Pfad einer Brotkrumen-Navigation),
    `Alphabetical optionen` (die Seiten eines Ordners von A bis Z für ein Register, unter ihren Titeln und unter den
    anderen Namen eines Felds: jeder Buchstabe mit seinen Einträgen, sortiert, wie man im Deutschen eine Liste von
    Wörtern sortiert, Ä wie A und ß wie ss; Optionen `source`, `type`, `aliases`, `letters`), `PageList optionen` (die
    Seiten eines Ordners für eine Liste, die keine Übersicht von Artikeln oder Events ist, wie das Element `page-list`
    sie zeigt: Optionen `source` (leer: der Ordner der Seite), `type`, `sort` (`date`, `title`, `field`, `field-desc`),
    `sort_field`, `limit` und `until`, ein Feld mit einem Datum, nach dem eine Seite nicht mehr gelistet wird; die Liste
    endet von selbst, wie eine von Events), `Referring optionen` (die Seiten, die eine Seite in einem Feld von
    Referenzen nennen, die andere Seite eines Verweises: die Leistungen einer Dienststelle; Optionen `to`, `field`,
    `source` (ein Ordner; seine eigene Seite zählt mit, bei `/` die Startseite), `type`, `sort`), `File ziel` (Name, Art
    und Größe einer Mediendatei für einen Link zum Herunterladen: `anmeldung.pdf`, `PDF`, `24 KB`; `nil`, wenn sie
    fehlt), `Head model [optionen]` (was Suchmaschinen und geteilte Links im Kopf einer Seite lesen, siehe
    [*Suchmaschinen*](SITES.de.md#suchmaschinen)), `SearchForm`, `SearchPage`, `SearchSuggest`, `SearchQuery` und
    `Search` (die Suche der Site, siehe [*Suche*](SITES.de.md#suche)), `Field pfad art [platzhalter]` und `Editing`
    (direktes Bearbeiten, siehe unten; live ohne Ausgabe), und `NotFound` (die Seite ist die 404-Seite der Site); in der
    Sprache der Seite: `Lang`, `Languages ziel`, `Home`, `T text [name wert …]`, `Tn anzahl eins andere`,
    `Fmt layout wert` und `When beginn ende` (siehe [*Inhalte in mehreren
    Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)).
  * **Funktionen:** `blocks` (Klartext → Absätze, `##`/`###` Überschriften, `>` Zitate, `-` Listen, `1.` nummerierte
    Listen (`.Kind` `ol`, `.Start` die Zahl des ersten Punkts), eine Liste in einem Punkt darunter eingerückt (`.Items`,
    jeder mit `.Text` und `.List`); der Text jedes Blocks bleibt, wie er geschrieben ist, mit seinen Auszeichnungen; ein
    `\` am Ende einer Zeile eines Absatzes oder Zitats ist ein Zeilenumbruch; ein Block, dessen Zeilen alle mit `|`
    beginnen, ist eine Tabelle (`.Kind` `table`, `.Rows` mit dem Text ihrer Zellen, alle gleich viele, `.Head`, ob die
    erste Reihe ihr Kopf ist (die Zeile aus Strichen `|---|:-:|` darunter), `.Side`, ob die erste Spalte der Kopf der
    Reihen ist (Gleichheitszeichen in der ersten Zelle dieser Zeile, `|===|---|`), `.Align` die Ausrichtung jeder Spalte
    aus dieser Zeile: `left`, `center`, `right` oder leer, `.Caption` ihre Beschriftung, eine Zeile `: …` darüber); ein
    vorangestelltes `\` schützt einen Absatz, der mit `##`, `>`, `-`, `1.` oder `|` beginnt), `list block` (eine Liste
    aus `blocks` als HTML: `<ul>` oder `<ol>`, die Listen darin, der Text jedes Punkts, wie `inline` ihn liefert),
    `table block` (eine Tabelle aus `blocks` als HTML: `<table>` in `<div class="text-table">`, ihre Beschriftung in
    `<caption>`, ihr Kopf in `<thead>` mit `<th scope="col">`, die erste Zelle jeder anderen Reihe ein
    `<th scope="row">`, wo die erste Spalte der Kopf der Reihen ist, die Ausrichtung einer Spalte an ihren Zellen, der
    Text jeder Zelle, wie `inline` ihn liefert; `.Env.Head` gibt ihr Linien zwischen den Reihen, wo das Theme keine
    Regel dafür hat), `inline text` (der Text eines Blocks escaped, seine Auszeichnungen `**fett**`, `_kursiv_`,
    `~~durchgestrichen~~`, `==hervorgehoben==`, `` `Code` ``, `^hochgestellt^` und `~tiefgestellt~` als `<strong>`,
    `<em>`, `<s>`, `<mark>`, `<code>`, `<sup>`, `<sub>` (Hoch- und Tiefgestelltes auch in einem Wort, `m^2^`), seine
    Zeilenumbrüche als `<br>`, seine Links `[Text](Ziel)` als `<a>`, seine Stücke mit Stil `[Text]{.name}` als
    `<span class="style-name">` (einen Link mit einem als `<a class="style-name">`), seine Passagen in einer anderen
    Sprache `[Text]{lang=fr}` als `<span lang="fr">` (auch mit Stil: `[Text]{.name lang=fr}`), Webadressen wie
    `https://…` oder `www.…` und E-Mail-Adressen darin als Links, außerhalb von Code und Links; Satzzeichen hinter einer
    Adresse gehören nicht dazu; die mitgelieferten Themes nutzen es für jeden Block, der gespeicherte Text bleibt
    unverändert), `attrs block` (die Attribute des Elements eines Blocks: seine Sprungmarke, `{#name}` an seinem Ende,
    als `id` (`.ID` des Blocks), seinen Stil, `{.name}`, als `class="style-name"` (`.Style`): `<h2{{attrs .}}>`),
    `anchored` (die Blöcke, wie `blocks` sie liefert, mit einer Sprungmarke für jede Überschrift ohne eigene: aus ihrem
    Text gemacht, wie der Editor den Namen einer Sprungmarke macht, „Über uns“ → `ueber-uns`, nummeriert, wo er vergeben
    ist; `.Auto` sagt das, und das Element trägt `data-camus-auto-id` (`attrs` schreibt es), damit der Editor sie nicht
    in den Text schreibt; für ein Theme, das die Überschriften einer Seite als ihren Inhalt listet. Ein Link von einer
    anderen Seite kann nur eine Sprungmarke nennen, die im Text steht), `plain text` (der Text eines Blocks ohne seine
    Auszeichnungen, wie er sich liest: für die Einträge eines solchen Inhalts), `table text` (mit einem Text: die Reihen
    einer als Text geschriebenen Tabelle, eine je Zeile, als Listen von Zellen: `a | b`, `| a | b |` und die Zeile aus
    Strichen unter einem Kopf, wie Markdown sie schreibt; `\|` ist ein `|` in einer Zelle), `lines text` (die Zeilen
    eines Textes, die etwas sagen, ohne Leerraum am Rand), `videoEmbed adresse` (ein Video von YouTube oder Vimeo:
    `.Service`, `.Src` seines Players, `.Link` zu ihm dort; nil für jede andere Adresse), `mapEmbed breite länge zoom`
    (ein Ort auf einer Karte von OpenStreetMap: `.Src` der Karte mit einer Markierung darauf, `.Link` zum Ort dort; nil
    ohne einen Ort auf der Karte), `aspect verhältnis` (`16:9`, wie CSS es schreibt, `16 / 9`), `faq text` (`.Intro` und
    `.Entries`, jeder mit seiner `.Question`, einem Überschriften-Block, und seiner `.Answer`, Blöcken: `blocks` und das
    Partial `prose` nehmen schon gelesene Blöcke, wie sie sind), `faqLD text` (diese als schema.org-`FAQPage` für
    `<script type="application/ld+json">`), `truncate N text`, `readingtime text`, `toint`, `default def wert`, `dict`,
    `join`, `lower`, `upper`, `hasprefix`.
* **Themes sind Teil jedes Releases.** Deshalb zeigt ein Audit-Abruf Inhalt mit dem damaligen Theme, und ein
  Rollback stellt auch das Theme wieder her. Ein Theme geht mit einem normalen oder einem Teil-Publish live,
  z.B. `{"paths": ["/themes/paper", "/sites/blog/_site.yaml"]}`.
* **Validierung**: Beim Hochladen und bei jedem Publish muss das Theme existieren, kompilieren (Syntax, unbekannte
  Funktionen, `default.full.gohtml` vorhanden) und die Einstellungen der Site müssen zum Schema passen; sonst 422 mit
  Problemliste. Ein Theme, das sich zur Laufzeit nicht laden lässt, lässt Live auf das eingebaute Theme zurückfallen
  (und loggt), die Redaktion zeigt den Fehler. **Die Templates werden kompiliert, nicht ausgeführt:** Eines, das beim
  Darstellen einer Seite scheitert (ein Feld, das es für einen Text hält, enthält eine Liste), geht mit dem Theme live,
  und diese Seite antwortet mit 500 und wird geloggt; die Seiten jedes Typs einer Site gehören in der Vorschau
  angesehen, bevor ein Theme live geht.
* **Keine Content-Security-Policy** geht mit den Seiten einer Site: Der Kern schreibt kleine Styles und Skripte in sie
  (die strukturierten Daten, die Einwilligungsleiste, das Bearbeiten in der Seite), und ein Theme darf es auch. Eine
  Installation, die eine will, setzt sie an ihrem Proxy, mit `'unsafe-inline'` für Styles und Skripte; die Rahmen von
  `embed` und `map` brauchen ihr `frame-src` (siehe *Inhaltselemente*).
* **Einstellungen einer Site im Formular-Editor:** `_site.yaml` öffnet sich (über **Erweiterungen** → *Einstellungen ✎*
  oder die Zeile **Einstellungen der Site** in der Inhaltsliste) als eigenes Formular mit der Startseite als Vorschau:
  das Theme (mit seiner Beschreibung), ein Häkchen je installierter Erweiterung (die des Themes angehakt und fest) und
  ein passendes Eingabefeld je Einstellung des gewählten Themes (Farbwähler, Auswahl, Zahl, Ja/Nein, Medienwahl) mit
  Beschreibung und einer Markierung, wenn sie vom Standard abweicht. Wählt man ein anderes Theme, zeigt das Formular
  gleich dessen Einstellungen und nennt die, die es nicht kennt; sie entfallen beim Speichern. Ein Wert, den man auf den
  Standard zurücksetzt, verschwindet aus der Datei; Werte, die schon in der Datei stehen, bleiben. Eine Site ohne
  `_site.yaml` öffnet sich trotzdem, und Speichern legt die Datei an. Gespeichert wird über
  `PUT /_camus/api/sites/{site}/config` mit `{"theme", "extensions", "settings", "version"}`: Einstellungen brauchen die
  Rolle `publisher`, Theme und Erweiterungen die Rolle `admin`; das Theme muss existieren, die Erweiterungen müssen da
  sein und zusammenpassen, die Einstellungen zum Theme passen (`422` mit den Problemen), und eine veraltete `version`
  ist wie bei einer Seite ein `409`. Im YAML-Modus wird die Datei so gespeichert, wie sie ist (Rolle `admin`).
  Kommentare in `_site.yaml` gehen beim Speichern aus dem Formular verloren.
* **Verwaltung per API:** `GET /_camus/api/themes`, `GET /_camus/api/themes/{name}` (die Beschreibung mit den
  Einstellungen), `PUT /_camus/api/themes/{name}` (ZIP, Rolle `admin`), `DELETE /_camus/api/themes/{name}` (Rolle
  `admin`; `409` mit `used_by`, solange eine Site es nutzt, oder wenn das Theme mit einer Erweiterung kommt),
  `GET|PUT /_camus/api/sites/{site}/theme` (Wechsel: `admin`), `PUT …/theme/settings` (Rolle `publisher`),
  `PUT /_camus/api/sites/{site}/config` (alles auf einmal, siehe oben). Das ZIP wird entpackt, mit Limits (2000 Dateien,
  10 MB je Datei, 50 MB gesamt) geprüft; Pfade außerhalb des Themes, Symlinks und versteckte Dateien werden abgelehnt
  bzw. übersprungen. Das Theme wird probeweise übersetzt und mit jeder Site geprüft, die es nutzt: Eine Version, die
  einer Site ein Problem gäbe, das sie jetzt nicht hat, wird abgelehnt (`422` mit den `problems`).
* **Sicherheit:** Templates können beliebiges HTML/JS ausliefern. Hochladen und Wechseln ist deshalb `admin`
  vorbehalten; Einstellungen werden per Schema validiert, Werte beim Rendern kontextabhängig escaped.

### Metadaten (`meta`)

Jede Seite kann neben `fields` einen Abschnitt `meta` haben. Was Camus und die mitgelieferten Themes damit tun:

| Feld | Wirkung |
|---|---|
| `date` | **Sortiert Listen:** `Env.Children` (und damit Beitrags- und Eventlisten, die Startseite) stellt die neueste Seite nach vorn, danach nach Titel. **Eine Seite ohne Datum steht am Ende.** Es wird in Artikeln angezeigt (eingebautes Theme und Aurora). Geschrieben als `2026-10-24`. Das Datum eines **Artikels** kann eine Uhrzeit haben, `2026-10-24T08:15` (in der Zeitzone der Site, oder mit Versatz), dann stehen die Artikel eines Tages in der Reihenfolge, in der sie erschienen sind; ein Datum allein ist der Anfang seines Tages. Ein neuer Artikel bekommt die Minute, in der er angelegt wird. |
| `author` | Aurora zeigt „von …“ in der Byline eines Artikels. |
| `tags` | Aurora zeigt sie als Liste auf Karten und im Artikel (es gibt keine Tag-Seiten und keinen Filter). |
| `description` | Was Suchergebnisse und geteilte Links zeigen (`Env.Head`, siehe [*Suchmaschinen*](SITES.de.md#suchmaschinen)); ohne sie die Kurzbeschreibung oder die Einleitung, auf etwa 160 Zeichen gekürzt. |
| `noindex` | `true`: Suchmaschinen lassen die Seite aus (`X-Robots-Tag`, das Robots-Tag in ihrem Kopf, nicht in der Sitemap), und die Suche der Site auch; Besucher erreichen sie trotzdem. |
| `lang` | Setzt das `lang`-Attribut der Seite (beide Layouts). Nicht im Schema: über „+ Feld“ anlegen. |
| alles in `meta` | Wird nach `ref:`-Verweisen durchsucht (Linkprüfung, Verschieben, Löschschutz) und steht im JSON einer Seite (`.json`). |

**Das Schema beschreibt `meta` wie `fields`:** eine Liste von Feldern mit Name, Label, Art, `required`, `help` und
`default`. Es gibt zwei Ebenen: gemeinsame Felder, die jeder Typ hat (`meta:` oben in `core.yaml` oder in der
`types.yaml` einer Erweiterung; der Kern definiert `date`, `description`, `noindex` und `offline_at`), und Felder, die
ein Typ unter `types.<typ>.meta` ergänzt (`article` ergänzt `author` und `tags`; ein Feld mit dem Namen eines
gemeinsamen ersetzt es, so bekommt `article` für das Datum den Vorgabewert `today`). Ein Typ schaltet die gemeinsamen
Felder mit `inherit_meta: false` ab (Events tun das: ihre Zeiten stehen in `fields`). Eine Erweiterung ergänzt
gemeinsame Felder auf dieselbe Weise, ohne Go-Code. Die neue Art **`tags`** ist eine Liste kurzer Texte (bis 50, je bis
80 Zeichen); der Editor nimmt sie als kommagetrennten Text, mit den Schlagwörtern der Seiten, Dateien und Ordner der
Site als Vorschlägen für das, das gerade getippt wird. `default: today` an einem Datumsfeld heißt: der Tag, an dem die
Seite angelegt wird; `default: now` an einem Feld mit Datum und Uhrzeit (`datetime`): die Minute, in der sie angelegt
wird; `default: here` an einem Ordnerfeld: der Ordner, in dem sie angelegt wird (eine neue Artikel-Übersicht zeigt ihren
eigenen Ordner).

* **Editor:** Der Abschnitt „Metadaten“ erscheint dort, wo der Typ Metadaten-Felder hat, mit typisierten Eingaben
  (Datumsauswahl, Text, Ankreuzfeld, Schlagwörter); Meta-Schlüssel, die das Schema nicht kennt, bleiben unter „Weitere
  Felder“ erreichbar; ein Event hat den Abschnitt nicht (außer seine Datei hat schon etwas in `meta`). Eine neue Seite
  bekommt nur, was verlangt oder vorbelegt ist (ein Artikel: `meta: {date: <heute>}`), die Datei bleibt also schlank.
* **Veröffentlichen** prüft `meta` wie `fields`: Ein Datum muss wie `2026-10-24` aussehen, `2026-9-1` (das falsch
  sortieren würde) wird also mit Nennung der Seite abgelehnt; Schlagwörter müssen kurze Texte sein; verlangte Metadaten
  müssen da sein. Events prüfen `meta` nicht.
* **API:** `GET /_camus/api/sites` liefert je Typ mit Schema die wirksamen `meta`-Felder in `schemas.<typ>.meta` und für
  jeden anderen Typ die gemeinsamen in `meta`.

### Erweiterungen

Eine Erweiterung bringt mit, was zusammengehört und nicht das Aussehen einer Site ist: Seitentypen, Content-Elemente,
gemeinsame Metadatenfelder, schlichte Ansichten dafür und Themes. Jeder Teil ist optional. Sie ist ein Verzeichnis
`/extensions/<name>/` im virtuellen Filesystem (eingehängt wie `/themes`, siehe `configs/camus.yaml`):

```
extensions/club/
  extension.yaml          version (Pflicht), title, description, author; als Paket license, homepage,
                          camus, icon (siehe Pakete unten)
  types.yaml              types, elements, element_categories, meta, translations (wie in core.yaml); extend,
                          extend_elements
  templates/              Ansichten ihrer Typen und Elemente: <type>.<view>.gohtml, element-<type>.gohtml, Partials
  themes/<name>/          Themes, aufgebaut wie /themes/<name>/ (optional)
```

* **Pro Site:** `_site.yaml` führt die Erweiterungen in `fields.extensions` auf (in der Reihenfolge, in der sie gelten).
  Ein Theme aus einer Erweiterung bringt diese mit: Eine Site mit dem Theme `aurora` nutzt die Erweiterung `aurora`,
  ohne sie aufzuführen. Installierte Erweiterungen teilen sich alle Sites; jede Site wählt ihre eigenen.
* **Typen gehören zu Erweiterungen, nicht zu Themes** (siehe *Typen mit Schema* oben): Ein Theme-Wechsel ändert nie,
  welche Typen eine Site hat, außer denen einer Erweiterung, die nur mit dem Theme kam. Einen Typ definiert eine Quelle
  allein; die anderen ergänzen ihn unter `extend` um optionale Felder.
* **Ansichten:** Eine Seite eines Typs wird mit dem eigenen `<type>.<view>.gohtml` des Themes gezeigt, sonst mit der
  Ansicht einer Erweiterung, die eine hat, sonst mit `default.<view>` des Themes. Ein Content-Element ebenso mit
  `element-<type>.gohtml` des Themes, einer Erweiterung oder des eingebauten Themes. Eine Erweiterung zeigt ihre Typen
  also in jedem Theme, und ein Theme kann sie umgestalten. Im eingebauten Theme, dem schlichten jeder Site ohne Theme,
  geht die Ansicht einer Erweiterung der eigenen des Themes vor: Eine Erweiterung, die einem Typ des Kerns Felder
  hinzufügt (die Referenten eines Events), zeigt sie auch dort. Templates einer Erweiterung bilden einen eigenen Satz:
  Sie haben die Funktionen und `.Env` jedes Templates, aber nicht die Partials des Themes.
* **Felder nach ihrer Art:** `{{.Env.Fields .Model}}` zeigt die Felder einer Seite, wie ihr Typ sie definiert, in ihrer
  Reihenfolge, für einen Typ ohne eigene Ansicht: Die `default.full` der mitgelieferten Themes rufen es auf, so zeigt
  ein Typ einer Erweiterung oder einer, der in der Redaktionsoberfläche angelegt ist, seine Seiten in jedem Theme. Die
  kurzen Werte, die aufeinander folgen (ein Text, eine Zahl, ein Datum, ein Datum mit Uhrzeit, eine Auswahl mit ihrem
  Anzeigetext, ja oder nein, Schlagwörter), sind Fakten mit ihren Beschriftungen; ein mehrzeiliger Text ist ein Absatz
  (die Kurzbeschreibung `teaser` der Vorspann), Fließtext ist Fließtext, ein Bild ein Bild mit seiner Beschreibung (das
  Feld `<name>_alt`, sonst die des Mediums), ein Link ein Button mit der Beschriftung des Felds, eine Liste von
  Verweisen die Karten dessen, was sie nennt, eine Liste von Einträgen ihre Einträge (als Tabelle, wo jedes ihrer Felder
  einen kurzen Wert hat, sonst als Karten). Weg bleiben die Bereiche von Content-Elementen (`Elements` zeigt sie), ein
  Ordner, ein Fokuspunkt, ein Seitenverhältnis sowie Regel und Notizen eines wiederkehrenden Events; Namen nach dem
  Modell lassen weg, was das Template selbst zeigt: `{{.Env.Fields .Model "teaser" "body"}}`. Ein leeres Feld ist nur
  da, während die Seite direkt bearbeitet wird, mit einem Platzhalter, um es an Ort und Stelle zu füllen. Jede Gruppe
  hat ein eigenes Template, `field-facts`, `field-textarea`, `field-blocks`, `field-image`, `field-url`,
  `field-references`, `field-list`, `field-object` und `field-elements` (die Inhaltselemente in einem Objekt; die der
  Seite zeigt `Elements`) (`.gohtml`): das des Themes, sonst das eingebaute. Es bekommt `.Field` (die Fakten
  `.Facts`, eine Liste), mit `.Name`, `.Kind`, `.Label` (in der Sprache der Seite), `.Value`, `.Text` (der Wert, wie ein
  Besucher ihn liest: ein ausgeschriebenes Datum, der Anzeigetext einer Auswahl), `.Time` (für `<time datetime>`),
  `.Href`, `.Alt`, `.Path`, `.Edit` (die Markierung für direktes Bearbeiten) und `.Empty`, dazu `.Model`, `.Env`,
  `.Settings` und `.Config`. Ein Typ ohne Definition zeigt seine Felder nach dem, was sie enthalten.
* **Veröffentlichen:** Erweiterungen liegen im Arbeitsstand und sind wie Themes Teil jedes Releases; die
  Änderungsübersicht fasst sie als **„Erweiterung …“** zusammen (Teil-Publish mit `{"paths": ["/extensions/club"]}`).
  Das Veröffentlichen prüft für jede Site, dass ihre Erweiterungen da und gültig sind, dass ihre Definitionen
  zusammenpassen, und jede Seite gegen das zusammengeführte Schema.
* **Verwaltung:** Die Erweiterungen einer Site wählt man in ihren Einstellungen (siehe *Einstellungen einer Site im
  Formular-Editor* oben); die Ansicht **Erweiterungen** führt die installierten Erweiterungen mit dem, was sie
  mitbringen, und wer sie nutzt. API: `GET /_camus/api/extensions` (Rolle `editor`),
  `PUT /_camus/api/sites/{site}/extensions` mit `{"extensions": [...]}` (Rolle `admin`; `422`, wenn eine fehlt, kaputt
  ist oder nicht passt), `DELETE /_camus/api/extensions/{name}` (Rolle `admin`; `409` mit `used_by`, solange eine Site
  sie nutzt). `GET /_camus/api/themes` führt die Themes von Erweiterungen mit `extension`; ein Theme unter einem Namen
  hochzuladen, den eine Erweiterung nutzt, wird abgelehnt (`409`).
* **Typen aus der Redaktionsoberfläche:** Der Reiter **Typen** der Ansicht **Erweiterungen** führt die Typen von Camus
  und jeder Erweiterung mit ihren Feldern und wie viele Seiten jeden haben. Ein Administrator legt dort eine Erweiterung
  für eigene Typen an (`POST /_camus/api/extensions` mit `name`, `title`, `description` und den `sites`, die sie gleich
  nutzen; ihre `extension.yaml` sagt `editable: true`) und definiert ihre Typen: einen Titel, die Felder mit einer
  Bezeichnung und einer Art (ein kurzer Text, ein mehrzeiliger Text, Fließtext, ein Datum, ein Datum mit Uhrzeit, eine
  Zahl mit ihren Grenzen, ja oder nein, eine Auswahl mit ihren Optionen, Schlagwörter, ein Link, ein Bild, Verweise mit
  dem, was sie nennen, die Seiten, die die Seite nennen, mit dem Verweisfeld, in dem sie sie nennen), ob ein Feld
  Pflicht ist, einen Hilfetext, die Eigenschaft von schema.org, die es liefert, Inhaltselemente unter den Feldern und
  die Übersetzungen der Texte in die anderen Sprachen der Oberfläche. Ein neuer Typ beginnt mit einer Kurzbeschreibung,
  einem Bild und einem Text. Felder, die einem Typ einer anderen Quelle hinzugefügt werden (`extend`), können keine
  Pflichtfelder sein; eine Seite dieses Typs zeigt sie nach ihrer Art nach dem, was ihre Ansicht zeigt, es sei denn, die
  Ansicht setzt sie selbst mit `{{.Env.AddedFields .Model}}`. Jede Änderung schreibt die `types.yaml` der Erweiterung
  neu: `PUT /_camus/api/extensions/{name}/types` mit `types`, `extend`, `translations` und der `version`, in der sie
  gelesen wurde (Rolle `admin`; `409` für eine von Hand geschriebene oder aus einem Katalog installierte Erweiterung,
  `409` mit dem Code `stale`, wenn sie sich inzwischen geändert hat, `422` mit den `problems`, wenn eine Site, die sie
  nutzt, eines bekäme, `409` mit dem Code `in_use`, wenn ein Typ wegfiele, den Seiten haben, `409` mit dem Code
  `failing`, der Anzahl `count` und den ersten `pages`, wenn Seiten beim Veröffentlichen scheitern würden, trotzdem
  gespeichert mit `force`). `GET /_camus/api/types` (Rolle `editor`) führt die Quellen mit ihren Typen, dem, was sie
  anderen hinzufügen, und wer sie nutzt, und die Seiten je Typ. Ein Typ oder Feld, das Seiten haben, behält seinen
  Namen, und Ansichten werden in den Dateien eines Themes oder einer Erweiterung geschrieben, nicht im Browser.
* **Hochladen:** Eine Erweiterung kommt als Verzeichnis (im Repository oder über die API für Dateien) oder wie ein Theme
  als ZIP: `PUT /_camus/api/extensions/{name}` mit dem ZIP als Rumpf (Rolle `admin`; höchstens 20 MB, 2.000 Dateien,
  entpackt je 10 MB und zusammen 50 MB; ein Verzeichnis oben wird entfernt). Sie wird probeweise mit den Themes geladen,
  die sie mitbringt, und abgelehnt (`422`), wenn sie kaputt ist; ein Theme, das sie mitbringt, darf nicht den Namen
  eines Themes in `/themes` oder in einer anderen Erweiterung haben (`409`). Dann wird jede Site, die sie nutzt, mit ihr
  geprüft, wie die Wahl der Erweiterungen sie prüft: Eine Version, die einer Site ein Problem gäbe, das die Site jetzt
  nicht hat, wird abgelehnt (`422` mit den `problems`, jedes mit seiner Site). Sonst wird das Verzeichnis
  `/extensions/<name>` ersetzt, die Seiten und Entwürfe werden migriert (die Antwort sagt, wie viele: `migrated`), und
  die Änderung geht mit dem nächsten Veröffentlichen live. Eine Version, die Seiten so ändert, wie ihre `changes` es
  sagen, oder die Seiten beim Veröffentlichen scheitern ließe, fragt vorher (`409` mit `code: confirm` und den
  `reasons`; dieselbe Anfrage mit `?confirm=true` lädt sie hoch, siehe [*Ein Typ oder ein Element, das sich
  ändert*](#ein-typ-oder-ein-element-das-sich-ändert)). Das Hochladen eines Themes tut dasselbe.
* **Sicherheit:** Wie Themes lassen Erweiterungen ihre Templates im Ursprung der Redaktion laufen, daher darf nur
  `admin` unter `/extensions` schreiben (Bearbeitungs-Endpunkte, Hochladen, Wiederherstellen).

### Pakete

Eine Erweiterung und ein Theme sind Pakete: ein ZIP je Version, das ein Katalog anbieten kann (siehe
[CATALOG.de.md](CATALOG.de.md)). Ihre Manifeste können sagen, was ein Katalog von ihnen zeigt, jedes Feld optional:

```yaml
license: MIT                       # die Lizenz, ein SPDX-Ausdruck
homepage: https://example.org/club # eine Adresse mit http oder https
camus: ">=1.4, <2"                 # die Versionen von Camus, mit denen es läuft: Bedingungen (>=, >, <=, <, =), durch Kommas getrennt
icon: icon.svg                     # eine Datei des Pakets: SVG, PNG oder WebP
```

`package.yaml` neben dem Manifest schreibt Camus, wenn es ein Paket aus einem Katalog installiert (siehe *Der Katalog*
unten), deshalb bringt ein Paket nie eine mit. Der Befehl `camus package` macht Pakete für einen Katalog, prüft sie und
macht den Index eines Katalogs aus Dateien:

```sh
camus package keygen -dir keys camus-2026            # keys/camus-2026.key signiert (geheim halten), keys/camus-2026.pub prüft
camus package pack -o dist extensions/club           # dist/club-1.0.0.zip: dieselben Dateien ergeben dieselben Bytes
camus package sign -key keys/camus-2026.key -catalog catalog.camus.io dist/club-1.0.0.zip   # dist/club-1.0.0.zip.sig
camus package verify -key keys/camus-2026.pub dist/club-1.0.0.zip
camus package withdraw -key keys/camus-2026.key -reason "zerstört das Formular" dist/club-1.0.0.zip   # dist/club-1.0.0.zip.withdrawn
camus package index -key keys/camus-2026.pub dist   # dist/packages.json, und das Icon jedes Pakets neben den ZIPs
```

* **pack** prüft das Paket für sich (sein Manifest, dass seine Templates kompilieren, die Typen einer Erweiterung jeden
  für sich) und will eine semantische Version (`1.2.0`); versteckte Dateien bleiben draußen, und der Ordner von `-o`
  wird angelegt, wo es ihn nicht gibt. Wie ein Paket zum Kern und zu den anderen Erweiterungen passt (ein Name, der
  zweimal vergeben ist, ein Typ, den es erweitert, eine Gruppe, eine Bedingung oder eine Kategorie, die es nennt, ein
  Pflichtfeld, das es schon geschriebenen Seiten hinzufügt), prüft erst ein Hochladen: Es gehört in eine Installation
  zum Ausprobieren hochgeladen, bevor es in einen Katalog kommt. Seine Dateien sind sortiert und tragen dieselbe Zeit,
  so ergibt erneutes Packen dasselbe ZIP; ein ZIP desselben Namens mit anderem Inhalt wird nicht überschrieben, denn
  anderer Inhalt braucht eine andere Version.
* **sign** signiert eine Aussage über die Version mit einem Ed25519-Schlüssel: den Katalog, den Namen, die Art, die
  Version, die Versionen von Camus, Größe und SHA-256 des ZIPs und wann es veröffentlicht wird, in kanonischem JSON (RFC
  8785). Die Signaturdatei hält die Aussage, die ID des Schlüssels (den Namen seiner Datei) und die Signatur.
* **verify** prüft die Signatur mit den angegebenen Schlüsseln und dass ihre Aussage über das ZIP ist: Ein um ein
  einziges Byte geändertes ZIP, ein anderer Schlüssel oder ein anderer Name wird abgelehnt.
* **withdraw** signiert, dass eine Version zurückgezogen ist (eine Lücke, ein kaputtes Release), mit dem Grund, für den
  Katalog, den ihre Signatur nennt. Camus installiert sie nicht mehr und sagt es, wo sie installiert ist. Mit
  `-switch-off` wird sie auch abgeschaltet, wo sie installiert ist (siehe *Abgeschaltet* unten; nicht für ein
  Sprachpaket).
* **index** macht den Index eines Ordners mit ZIPs, ihren Signaturen und Rückzügen (`camus.catalog/v1`): Jede Signatur
  muss denselben Katalog nennen und über ihr ZIP sein, und mit `-key` mit einem dieser Schlüssel stimmen. Eine
  zurückgezogene Version wird nicht mehr angeboten; Texte und Icon eines Pakets kommen aus seiner neuesten Version. Die
  Adressen sind relativ zum Index, so kann jeder Webserver den Ordner als Katalog ausliefern.

**Die Seite eines Pakets**, `<name>.yaml` neben seinen ZIPs, gibt, was ein Katalog über sein Manifest hinaus von ihm
zeigt, jedes Feld optional. `camus package index` und ein Ordner als Quelle (siehe *Der Katalog*) lesen sie:

```yaml
pictures: [club-jobs.webp, club-map.png]  # Dateien daneben: PNG, JPEG, WebP, GIF, AVIF oder SVG; das erste steht auf der Karte
tags: [association, events]
page: https://example.org/club            # seine Seite im Web, http oder https
changes:                                  # was eine Version geändert hat
  1.2.0: Jobs by place.
```

### Der Katalog

Die Redaktion installiert Erweiterungen und Themes aus den Katalogen, die ihre Konfiguration nennt, jeden mit den
Schlüsseln, die seine Pakete signieren (der öffentliche Schlüssel, wie `camus package keygen` ihn ausgibt). Ohne Angabe
gibt es keinen: Der offizielle Katalog `catalog.camus.io` kommt mit seinem Schlüssel, sobald er läuft. Nur die Redaktion
spricht mit einem Katalog; ihre Anfragen gehen über den Proxy der Umgebung und sagen `User-Agent: Camus/<Version>`,
sonst nichts über die Installation.

```yaml
catalog:
  sources:
    - url: https://extensions.example.org/packages.json
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}
      # builders: {ci-2027: "MCowBQYDK2VwAyEA…"}  # die Schlüssel seiner Pipelines: nur Versionen, die sie bauten
      # min_age: 72h                     # wie lange eine neue Version wartet, bevor sie angeboten wird (Voreinstellung; ein Ordner: 0)
    - dir: /srv/catalog                  # ein Ordner dieser Maschine, mit dem, was camus package index liest
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}
    - dir: ./catalog                     # für die Entwicklung: die Pakete des Repositorys, ohne Signaturen
      unsigned: true
  check: 1h                              # wie oft nach neuen Versionen und Abschaltungen schauen (die Voreinstellung); 0: nur, wenn die Ansicht sich öffnet
```

* Eine Quelle ist die Adresse eines Index (`url`, http oder https) oder ein **Ordner** dieser Maschine (`dir`) mit dem,
  was `camus package index` liest: die ZIPs mit ihren Signaturen und Rückzügen, und die Seiten der Pakete. Den Index
  eines Ordners macht Camus selbst, neu, sobald sich seine Dateien ändern, und lässt draußen, was es nicht lesen kann,
  mit dem Grund in `problems`.
* **Ein Ordner für die Entwicklung von Paketen** ist `unsigned: true`: Es genügen die ZIPs, wie
  `camus package pack -o <Ordner> <Verzeichnis>` sie macht, Seiten nach Wunsch. Camus macht ihre Aussagen selbst, für
  den Katalog `localhost` und mit der Zeit der Datei als Veröffentlichung, und übergeht dort Signaturen und Rückzüge;
  was es von dort installiert, wird geprüft wie jedes Paket, nur ohne Signatur, und seine `package.yaml` sagt
  `unsigned: true`. Nur ein Ordner kann unsigniert sein, und ein unsignierter nennt keine Schlüssel; der Server warnt
  beim Start, dass er einen hat.
* **Der Katalog des Repositorys,** `catalog/`, ist ein solcher Ordner, und die Beispielkonfiguration nennt ihn: die
  Erweiterungen und Themes des Repositorys gepackt, jedes mit Bildern der Demo-Site, die es nutzt, auf einem Bildschirm
  und auf einem Handy, hell und dunkel, seinen Tags und seinen Änderungen. Ein Test stellt sicher, dass seine ZIPs die
  Pakete sind, wie das Repository sie hat; nach einer Änderung an einem packt
  `go test ./tools/repotest -run TestTheCatalog -pack` sie neu, und `node tools/catalog-pictures/catalog-pictures.js`
  nimmt die Bilder neu auf (siehe `catalog/README.md`).
* **Das Mindestalter** (`min_age`, Voreinstellung `72h` für eine Adresse, `0` für einen Ordner): Eine Version, die neu
  in einem Katalog ist, wird weder als Update angeboten noch als neueste installiert, bevor sie so lange dort ist, damit
  der Katalog sie zurückziehen kann, bevor sie sich verbreitet, wo der Schlüssel ihres Herausgebers missbraucht oder die
  Pipeline, die sie baute, übernommen wurde. Ihr Alter zählt ab dem späteren von zwei Zeitpunkten: wann sie
  veröffentlicht wurde, was ihre Signatur abdeckt, aber wer signiert, wählt, und wann diese Installation sie zum ersten
  Mal im Index sah, was keine Signatur zurückdatieren kann; eine Version, deren ZIP sich geändert hat, zählt als neu.
  Was der Index anbot, als diese Installation zum ersten Mal in den Katalog schaute, zählt ab seiner Veröffentlichung,
  damit eine neue Installation nicht auf das wartet, was lange da war. Die ersten Sichtungen liegen neben den Releases
  (`catalog-seen.json` in `publish.dir`), damit weder ein Neustart noch der andere Server eines Aktiv/Passiv-Paars das
  Warten neu beginnt. Ein Rückzug wartet nie.
* **Builder** (`builders`, benannt wie die Schlüssel): die Schlüssel der Pipelines, die die Pakete eines Katalogs
  bauen. Ein Build (`<zip>.build`, gemacht von `camus package attest` in der Pipeline) sagt, aus welchem Repository,
  Commit und Ordner ein ZIP gepackt wurde, und von welchem Lauf; signiert wird er nur, wo das erneute Packen dieses
  Ordners das ZIP Byte für Byte ergibt, und `camus package verify -from` tut dasselbe für jeden, der den Commit hat. Wo
  eine Quelle Builder nennt, bietet und installiert Camus nur eine Version, deren Build einer von ihnen signiert hat,
  und nennt die anderen unter `problems`, damit der Schlüssel des Katalogs allein keine Version mehr macht, die Camus
  installiert; ohne Builder prüft ein Schlüssel des Katalogs einen Build. Die Ansicht zeigt den Build neben der
  Version, `GET /_camus/api/catalog` gibt ihn an (`build`), und eine Installation behält ihn in `package.yaml`, in
  `origin.build` und im Audit.
* `GET /_camus/api/catalog` (Rolle `admin`): was jede Quelle anbietet (ihre Adresse `address`, die ihres Index oder ihr
  Ordner, und `unsigned`), soweit ihre Schlüssel dafür bürgen (eine Version oder ein Rückzug, deren Signatur nicht
  stimmt, bleibt draußen und steht in `problems`), wobei jede Version sagt, ob sie zu diesem Camus passt (`suits`, siehe
  [*Versionen*](OPERATIONS.de.md#versionen) unter *Build*) und, wo sie auf das Mindestalter wartet, ab wann sie
  angeboten wird (`available`), die neueste Version, die installiert werden darf (`newest`), eine neuere, die wartet
  (`next`, mit ihrer `version` und `available`), und was installiert ist (`installed`): seine `version`, seine Herkunft
  (`origin`), ein `update`, das sein Katalog anbietet, und der Grund, wo es zurückgezogen wurde (`withdrawn`). Ein Index
  wird höchstens einmal je Minute geholt, und mit `If-None-Match` gefragt, ob er sich geändert hat.
* `POST /_camus/api/catalog/install` mit
  `{"source": "<Adresse>", "name": "club", "version": "1.2.0", "sha256": "9f2c…"}` (Rolle `admin`; ohne `version` das
  neueste passende Release, das nicht wartet). `sha256` ist der Hash des ZIPs, das gezeigt wurde, damit eine Zustimmung
  nur diesem Paket gilt: Wo der Katalog die Version jetzt mit einem anderen Hash anbietet, ist die Antwort `409` mit
  `"code": "changed"`, und die Ansicht bittet, sie noch einmal anzusehen. Camus lädt das ZIP, prüft Größe und Hash gegen
  die Aussage, die sein Katalog signiert hat, und dass Name, Art und Version die signierten sind; eine zurückgezogene
  oder nicht zu diesem Camus passende Version wird abgelehnt (`422`), ein Katalog, der nicht erreichbar ist oder eine
  andere Datei liefert, ist `502`. Das Paket wird in den Grenzen eines Hochladens entpackt, probeweise geladen und mit
  jeder Site geprüft, die es nutzt (`422` mit den `problems`, `409` für ein Theme mit dem Namen eines anderen), und erst
  dann mit seiner `package.yaml` in den Arbeitsstand geschrieben: die Quelle, die signierte Aussage mit ihrer Signatur,
  der Build mit seiner Signatur, wann und von wem, und der SHA-256 jeder Datei. Es antwortet `201` mit dem, was es
  schrieb, und `200` mit `"unchanged": true` für die Version, die schon da ist. Über eine ältere Version, über von Hand
  geänderte Dateien oder über ein von Hand oder aus einem anderen Katalog installiertes Paket zu installieren, und eine
  Version, die auf das Mindestalter wartet, fragt erst: `409` mit `"code": "confirm"`, den Gründen (`reasons`) und der
  `version` und dem `sha256`, die es installieren würde, und noch einmal mit `"confirm": true` und diesem `sha256`, den
  eine Bestätigung braucht (`400` ohne). Die Änderung geht mit dem nächsten Veröffentlichen live, wie jede Änderung.
* `GET /_camus/api/catalog/image?source=<Adresse>&url=<Adresse>` (Rolle `admin`): ein Bild oder das Icon eines Pakets,
  nur eines, das sein Index nennt: aus dem Ordner, oder von der Redaktion geholt (ein Bild von höchstens 8 MB) und eine
  Stunde behalten, damit der Browser selbst keinen Katalog fragt. Es wird mit einer Sandbox ausgeliefert, damit ein SVG
  nichts ausführt.
* Die Listen der Erweiterungen und Themes nennen, woher eines kam (`origin`: der Katalog, die Version, wann und von wem,
  `unsigned` aus einem unsignierten Ordner, der Build, `build`, und die seither geänderten Dateien, `changed`); ein von
  Hand hochgeladenes hat keine `package.yaml` und kein `origin`. Das Audit zeichnet eine Installation auf
  (`package.install`, mit Katalog, Version, Hash und Schlüssel, oder `unsigned`, und `repository`, `revision` und
  `builder` ihres Builds) und ein Entfernen (`package.remove`).
* **Die Ansicht.** Wo ein Katalog eingerichtet ist, finden Administratoren unter *Erweiterungen* den Reiter *Katalog*:
  eine Karte je Paket mit seinem Icon, seinem ersten Bild, dem Titel, der Beschreibung, dem Autor, der neuesten Version
  und dem, was davon installiert ist; eine Suche (in Titeln, Beschreibungen, Namen und Schlagwörtern), Filter nach Art
  und Schlagwort, und *nur installierte*. Eine Karte öffnet die Details: die Bilder, was das Paket über sich sagt, und
  seine Versionen mit ihren Änderungen, jede zum Installieren. Wo die API erst fragt, fragt die Ansicht mit den Gründen.
  Der Reiter *Installiert* nennt, woher ein Paket kam und was seither von Hand geändert wurde, und entfernt eines, das
  keine Site nutzt.
* **Neue Versionen und Rückzüge.** Die Redaktion schaut beim Start in jeden Katalog und dann alle `catalog.check` (mit
  `If-None-Match`), und wann immer die Ansicht sich öffnet. Was ein Katalog über ein aus ihm installiertes Paket sagt,
  eine neuere Version, die installiert werden darf, oder die installierte zurückgezogen, zeigen die Listen der
  Erweiterungen und Themes bei der Herkunft (`origin.update`, `origin.withdrawn`), das Menü zählt es bei
  *Erweiterungen*, und `GET /_camus/api/catalog/news` (Rolle `admin`) gibt es, ohne einen Katalog zu fragen. Wo E-Mail
  eingerichtet ist, erfährt jeder Administrator von jeder Neuigkeit einmal (die E-Mails der Art `catalog`, siehe
  *E-Mails*): Was ihm gesagt wurde, steht bei seinen Benutzereinstellungen, so sagt ein Neustart nichts doppelt, und wer
  Administrator wird, erfährt, was offen ist. Das Update zu installieren beendet sie. Mit `check: 0` schaut der Server
  nur, wenn die Ansicht sich öffnet, und sagt niemandem etwas.
* **Abgeschaltet.** Ein Rückzug, der die Version abschaltet (siehe [CATALOG.de.md](CATALOG.de.md)), kommt, wenn die
  Redaktion schaut, in eine Liste neben den Releases (`catalog-switched-off.json` in `publish.dir`, nach Art, Name,
  Version und Katalog), die jeder Server neu liest, solange Anfragen kommen, höchstens einmal in `live.poll_interval`,
  und gar nicht, solange keine kommen (`internal/catalog/switchoff.go`). Die Themes des Servers (`theme.Manager.Switch`)
  liefern dann eine Site, die diese Version nutzt, aus, als wäre sie nicht da: das eingebaute Theme mit den
  Einstellungen der Site, die es kennt, anstelle eines Themes, nichts anstelle einer Erweiterung; das HTML, das ein
  Release hält, wird für die Site so lange nicht gesendet, und die Cache-Schlüssel der Seiten nennen, was abgeschaltet
  ist. Die Ansicht, die Listen und die Neuigkeiten sagen *Abgeschaltet* (`switched_off` bei der installierten Version),
  das Audit hält es fest (`package.switch_off`, als der Server), und die E-Mail des Katalogs sagt es sofort. Ein
  Administrator schaltet die Version mit einer Begründung wieder ein, und wieder ab:
  `PUT /_camus/api/catalog/switched-off` (Rolle `admin`, `{"kind", "name", "version", "catalog", "on", "reason"}`;
  `package.switch_on`). Ein Katalog, der sie nicht mehr abschaltet, hebt es auf (`package.switch_on` mit `lifted`);
  einer, der sich nicht lesen lässt, hebt nichts auf.
* **Die KI-Prüfung.** `POST /_camus/api/catalog/review` (Rolle `admin`; der Rumpf wie für eine Installation, und
  `lang`, die Sprache der Befunde; `404` ohne KI-Dienst) lädt die Version herunter, prüft sie wie eine Installation und
  lässt ihre Textdateien vom KI-Dienst prüfen (`ai.ReviewPackage` in `internal/ai/review.go`, die Funktion `review`):
  in Teilen von etwa 40.000 Zeichen mit nummerierten Zeilen, jede Datei mit einer Marke begonnen, die in jeder Prüfung
  neu ist, höchstens 25 Teile (`422` für ein Paket mit mehr). Die Antwort ist je Teil ein JSON-Objekt mit den Befunden
  (`file`, `line`, `end_line`, `quote`, `severity`: `high`, `medium` oder `low`, `category`, `title`, `explanation`);
  ein Befund, dessen Zeilen sein Zitat nicht enthalten, kommt dorthin, wo das Zitat steht, wenn es nur an einer Stelle
  der Datei steht, und wird sonst verworfen, ebenso einer zu einer Datei, die das Paket nicht hat (`dropped` zählt
  sie). Ein Befund behält die Zeilen der Datei (`code`), nicht das Zitat. Dateien, die kein UTF-8-Text sind, und solche
  mit einer Zeile länger als 2.000 Zeichen, sind `unreviewed` mit dem Grund (`binary`, `minified`). Die Prüfung liegt
  nach dem Hash des ZIPs neben den Releases (`catalog-reviews/<sha256>.json` in `publish.dir`, und
  `catalog-reviews/index.json` mit dem, was jede fand), und das Audit hält sie fest (`package.review`, mit den Zahlen
  und dem Modell). `GET /_camus/api/catalog` gibt jeder Version eine gespeicherte Prüfung mit (`review`: die Zahlen,
  wann, für wen, mit welchem Modell), `GET /_camus/api/catalog/review?sha256=<hash>` die Prüfung selbst, und eine
  Version zu installieren, in der die Prüfung etwas `high` fand, fragt erst (`409` mit dem Grund). Die Ansicht hat
  eine Spalte *KI-Prüfung* in den Versionen eines Pakets: **Prüfen**, oder was gefunden wurde, das die Befunde mit den
  Zeilen öffnet, die sie zitieren.

### Mitgelieferte Erweiterungen

* `extensions/aurora`: das Theme Aurora (`themes/aurora`, siehe *Mitgelieferte Themes* unten) und der Typ seiner
  Startseite, `home` (Untertitel, Hero-Bild, Ordner und Anzahl der neuesten Beiträge und der nächsten Veranstaltungen;
  der Knopf im Hero ist noch ein freies Feld). Die Blog-Site der Demo nutzt sie über ihr Theme.
* `extensions/club`: für einen Verein. Die Typen `job` (eine Stellenanzeige: Ort, Art der Stelle, Bewerbungsfrist,
  Bewerbungsweg, Text) und `team-member` (Aufgabe, Foto, E-Mail, Text; alphabetisch gelistet, ohne Datum), die Elemente
  `job-list` (die Anzeigen eines Ordners, die neuesten zuerst) und `team-list` (das Team eines Ordners als Raster von
  Porträts), schlichte Ansichten für alle und deutsche Übersetzungen. Die Demo-Site nutzt sie: Ihre Startseite zeigt
  beide Listen, `/jobs` und `/team` enthalten drei Anzeigen und drei Personen (mit SVG-Porträts). Eine Anzeige bleibt
  nach ihrer Frist gelistet, bis sie gelöscht wird (Listen, die von selbst enden, gibt es nur für Events).
* `extensions/demo`: was die Demo-Site dem Kern hinzufügt, ohne Go-Code. Artikel und Seiten bekommen eine `sidebar`
  (einen vererbten Bereich) und `related` (bis zu vier Verweise auf Seiten); ihre Galerie ist inzwischen das Element
  `gallery` des Kerns. Auf der Demo-Site trägt die Startseite die Marginalspalte für alle Seiten (Willkommen, nächste
  Termine, Kontakt); `/news/multisite` blendet den Kontakt aus, `/team` und `/building-blocks` übernehmen nichts,
  `/news/hello-camus` und `/jobs` ergänzen eigene. Die Seite `/building-blocks` zeigt die Elemente beisammen (Text,
  Bild, Spalten mit Listen, Galerie, die Listen von Club), der Kopf das Menü aus `_navigation.yaml`. Der Typ `board`
  ist eine Seite mit Listen von Einträgen, `/team/board`: die Mitglieder des Vorstands und die Ausschüsse, jeder mit
  einer Liste seiner Mitglieder; ohne eigene Ansicht zeigt sie sie mit `field-list`, und ihre deutsche Fassung übersetzt
  die Ämter und die Aufgaben Eintrag für Eintrag.
* `extensions/culture`: für einen Kulturverein, mit dem Theme Stage (siehe *Mitgelieferte Themes*). Felder für Events
  des Kerns: `category` (Sparte), `doors` (Einlass), `price` (Eintritt), `ticket_url` und `sold_out` (statt des
  Ticket-Knopfs „Ausverkauft“; nach dem Ende gibt es keinen Knopf mehr). Die Veranstaltungsübersicht des Kerns, ihr
  Element `event-list` (als Liste) und ein Arbeitskreis bekommen `without_images` („Ohne Bilder“: die Zeilen ohne die
  Bilder der Veranstaltungen, wo das Theme sie zeigt; ein Häkchen zum Abschalten, damit eine vorher gespeicherte Liste
  ihre Bilder behält). Der Typ `group` (ein Arbeitskreis: Kurzbeschreibung, Farbe, Bild, Kontakt, Text) ist die
  Indexseite eines Ordners, in dem seine Veranstaltungen liegen; seine Seite zeigt die nächsten Termine und einen
  Rückblick mit Paging. Der Typ `landing` ist eine Seite nur aus Content-Elementen, ohne eigene Überschrift (die
  Startseite). Elemente: `event-highlight` (die nächste Veranstaltung eines Ordners, groß; sie wechselt von selbst, wenn
  sie vorbei ist), `group-grid` (die Arbeitskreise eines Ordners als Kacheln mit der Zahl ihrer kommenden Termine),
  `callout` (Infokasten mit Knopf) und `download` (eine Datei zum Herunterladen mit Titel und Hinweis wie „PDF, 2,4
  MB“). Events und Arbeitskreise bekommen ein Feld `elements` („Bilder und Downloads“: Bilder als Galerie unter dem
  Text, Flyer), wie es ein Artikel des Kerns hat, ein Arbeitskreis außerdem `contact_photo`. Schlichte Ansichten für
  jedes Theme und deutsche Übersetzungen. Die Demo-Site `kulturkreis` nutzt sie.
* `extensions/newspaper`: für eine Zeitung oder ein Nachrichtenportal, mit dem Theme Broadsheet (siehe *Mitgelieferte
  Themes*). Artikel bekommen eine `kicker` (Dachzeile: ein, zwei Wörter über der Überschrift), eine `image_caption` und
  `see_also` (bis zu vier Verweise, „Mehr zum Thema“). Der Typ `front` ist eine Titelseite: eine Eilmeldung mit Link,
  die Top-Themen (`top`, bis zu drei Verweise; leer: die neuesten Artikel), daneben die neuesten Meldungen eines Ordners
  samt aller Unterordner (`latest_source`, `latest_limit`; ohne die Top-Themen) und darunter die Ressorts als
  Inhaltselemente. Das Element `news-section` zeigt die neuesten Artikel eines Ressorts, seines Ordners und der Ordner
  darunter, unter einer Überschrift, die die Seite des Ordners verlinkt, angeordnet nach `layout`: `lead` (der erste
  groß, die anderen als Schlagzeilen daneben), `row`, `headlines` oder `opinion` (Kommentare, der Autor zuerst). Beide
  lesen ihre Ordner mit `Env.ArticlesBelow`. Schlichte Ansichten für jedes Theme und deutsche Übersetzungen. Die
  Demo-Site `rundschau` nutzt sie.
* `extensions/docs`: für eine Dokumentation, ein Handbuch oder eine Wissensdatenbank, mit dem Theme Manual (siehe
  *Mitgelieferte Themes*). Der Typ `doc` (eine Seite der Dokumentation: `teaser`, `body`, `elements`) und drei
  Inhaltselemente (Hinweise sind das Element `note` des Kerns, das hier begann; Manual zeigt es auf seine Weise): `code`
  (`code`, `language`, `caption`), `table` (`rows`: eine Zeile je Reihe, die Zellen durch `|` getrennt, wie Markdown sie
  schreibt; `head`: die erste Reihe ist der Kopf; `side`: die erste Spalte ist der Kopf der Reihen; `caption`) und
  `steps` (`title`, `steps`: ein Schritt je Zeile, nummeriert). Die Reihenfolge der Seiten ist die der Navigation, die
  eine Dokumentation als ihr Inhaltsverzeichnis zeigt. Die schlichten Ansichten listen die Überschriften einer Seite als
  ihren Inhalt (die Template-Funktion `anchored`). Schlichte Ansichten für jedes Theme und deutsche Übersetzungen. Die
  Demo-Site `handbook` nutzt sie.
* `extensions/conference`: für eine Konferenz oder eine Fachtagung, mit dem Theme Podium (siehe *Mitgelieferte Themes*).
  Ein Programmpunkt ist ein Event des Kerns mit den Feldern `format` (Vortrag, Keynote, Workshop, Podiumsdiskussion,
  Pause, Get-together), `track` (eine Referenz auf eine Seite vom Typ `track`), `speakers` (bis zu acht Referenzen auf
  Seiten vom Typ `speaker`), `level`, `language`, `slides` und `video`, sodass er seine Kalenderdatei und seine
  strukturierten Daten behält. Der Typ `speaker` (`role`, `organization`, `photo`, eine kurze und eine lange Vita,
  `website`) listet die Programmpunkte der Person, der Typ `track` (`color` aus acht, eine Beschreibung) seine
  Programmpunkte. Der Typ `schedule` ist das Programm: die Programmpunkte eines Ordners Tag für Tag als Raster der Räume
  und Zeiten (`Env.Timetable`), die Räume in der Reihenfolge des Felds `rooms`, die Tracks des Ordners aus `tracks` als
  Legende; ein wiederkehrender Programmpunkt steht an jedem seiner Tage darin, zwischen den Tagen der Felder `from` und
  `to`. Elemente: `speaker-grid`, `session-list` (die Programmpunkte eines Ordners nach Zeit, auf Wunsch eines Formats)
  und `track-grid`. Schlichte Ansichten für jedes Theme und deutsche Übersetzungen. Die Demo-Site `fachtag` nutzt sie.
* `extensions/civic`: für den Internetauftritt einer Stadt, eines Kreises oder einer anderen öffentlichen Stelle, mit
  dem Theme Agora (siehe *Mitgelieferte Themes*). Der Typ `service` ist eine Leistung von A bis Z: ihre anderen Namen
  (`aliases`, unter denen das Register sie auch führt), die zuständigen Dienststellen und die Ansprechpersonen
  (Referenzen), die Voraussetzungen, die nötigen Unterlagen und die Gebühren (eine je Zeile), die Bearbeitungsdauer und
  die Fristen, die Links zum Online-Antrag und zur Terminbuchung, die Formulare zum Herunterladen (Referenzen auf
  Medien, jedes mit Art und Größe, `Env.File`), die Rechtsgrundlage und ein Text in Leichter Sprache. Der Typ `office`
  (Adresse, Raum, Telefon, Fax, E-Mail, Öffnungszeiten, Terminbuchung, der Zugang für Rollstühle, eine Karte, ein Bild)
  listet seine Ansprechpersonen und seine Leistungen, der Typ `contact` (Funktion, Dienststelle, Zuständigkeit, Telefon,
  E-Mail, Raum, Foto) und der Typ `life-event` (ein Symbol aus elf, eine Beschreibung) ihre Leistungen: die andere Seite
  ihrer Referenzen, gelesen mit `Env.Referring`. Der Typ `service-index` ist das Register: die Leistungen eines Ordners
  von A bis Z unter ihren Titeln und ihren anderen Namen (`Env.Alphabetical`), eine Leiste der Buchstaben, die nur die
  Buchstaben mit Einträgen verlinkt. Der Typ `easy-read` ist eine Seite in Leichter Sprache; Agora hat eine eigene
  Ansicht der Erklärung zur Barrierefreiheit, eines Typs des Kerns. Elemente: `service-finder` (eine Suche der
  Leistungen mit einem Link zum Register), `service-tiles` (ausgewählte Leistungen), `life-event-grid` und
  `office-list`. Schlichte Ansichten für jedes Theme und deutsche Übersetzungen. Die Demo-Site `lindenhain` nutzt sie.
* `extensions/podcast`: für einen Podcast, mit dem Theme Studio (siehe *Mitgelieferte Themes*). Der Typ `podcast` ist
  die Show: ihre Kurzbeschreibung, ihr Cover, der Ordner ihrer Folgen, ihre Moderation, was der Feed über sie sagt (der
  Autor, die E-Mail des Inhabers, Kategorie und Unterkategorie von Apple Podcasts, nicht jugendfreie Inhalte, einzeln
  oder als Serie zu hören, das Copyright), ihre Adressen bei Apple Podcasts, Spotify und YouTube und ein Text über sie;
  ihr Feed (`feed: {types: [episode]}`) ist der Podcast, den Apps abonnieren und Verzeichnisse listen (siehe
  [*Podcasts*](SITES.de.md#podcasts)). Der Typ `episode` ist eine Folge: ihr Audio (eine Datei der Site oder die Adresse
  einer bei einem Podcast-Host), die Dauer, die Nummer und die Staffel, die Art (Folge, Trailer, Bonus), nicht
  jugendfreie Inhalte, ein eigenes Cover, ihre Gäste, die Kapitel (eines je Zeile, `12:34 Das Interview`), die Shownotes
  und ein Transkript. Der Typ `voice` (Rolle, Foto, eine kurze und eine lange Vita, Website) ist eine Person der
  Moderation oder ein Gast; ihre Seite listet die Show, die sie moderiert, und die Folgen, in denen sie zu Gast ist
  (`Env.Referring`). Elemente: `episode-list` (die neuesten Folgen, jede zum Abspielen), `episode-player` (eine Folge
  mit ihrem Player und ihren Kapiteln, auf jeder Seite), `podcast-subscribe` (der Feed und die Adressen bei den
  Verzeichnissen) und `voice-grid`. Schlichte Ansichten für jedes Theme und deutsche Übersetzungen. Die Demo-Site
  `hoerweite` nutzt sie.
* **Caching:** Geparste Themes werden über den Hash ihres Verzeichnisses gecacht und überleben Release-Wechsel,
  solange das Theme gleich bleibt. Assets werden anhand ihrer Version bedingt ausgeliefert (304 ohne Lesen).

### Typen mit Schema: Felder später ergänzen

#### Die Typen gehören zu Camus und seinen Erweiterungen, nicht zum Theme

Die Definitionen einer Site kommen aus ihren Quellen, in dieser Reihenfolge zusammengeführt (Paket `internal/schema`):

1. **Der Kern** (`internal/schema/core.yaml`): die Seitentypen `article`, `page`, `event`, `event-list` (eine Übersicht
   der Events eines Ordners), `venue` (ein Ort, an dem Events stattfinden, siehe
   [*Events*](SITES.de.md#events-veranstaltungen)), `article-list` (eine Übersicht der Artikel eines Ordners, Seite für
   Seite: `per_page`), `redirect`, `search` (die Suchseite, siehe [*Suche*](SITES.de.md#suche)), `subscribe` (die
   Abo-Seite, siehe [*E-Mail-Abos*](SITES.de.md#e-mail-abos)), `form` (ein Formular, das Besucher senden, siehe
   [*Formulare*](SITES.de.md#formulare)), `account` (die Kontoseite, siehe
   [*Besucherkonten*](SITES.de.md#besucherkonten)) und `accessibility-statement` (die Erklärung zur Barrierefreiheit, in
   den Teilen der Mustererklärung der EU; ihr Feld `issues` schlägt `barriers` vor, womit der Editor anbietet, was die
   Prüfung der Barrierefreiheit auf der Site findet), die gemeinsamen Metadaten (`date`) und die Content-Elemente. Jede
   Site hat sie, egal mit welchem Theme; die Ansichten dazu liegen im eingebauten Theme.
2. **Die Erweiterungen** der Site (siehe [*Erweiterungen*](CONCEPTS.de.md#erweiterungen)), jede mit ihrer `types.yaml`:
   eigene Typen und Elemente (Abschnitte `types` und `elements`: Auroras `home`, `job` und `team-member` von Club),
   optionale Felder für die Typen und Elemente des Kerns und anderer Erweiterungen (Abschnitte `extend` und
   `extend_elements`), Kategorien für Elemente (`element_categories`, siehe *Kategorien* unter
   [*Content-Elemente*](CONCEPTS.de.md#content-elemente)), gemeinsame Metadatenfelder (`meta`) und Übersetzungen
   (`translations`).
3. **Das Theme** ergänzt nur Übersetzungen (seiner Einstellungen und der Platzhalter seiner Templates); eine
   `theme.yaml` mit `types`, `elements`, `element_categories`, `meta`, `extend` oder `extend_elements` wird mit einem
   Hinweis auf Erweiterungen abgelehnt.

#### Einen Typ oder ein Element definiert eine Quelle allein

`types` und `elements` definieren nur Neues: Ein Name, den der Kern oder eine andere Erweiterung der Site schon
definiert, ist ein Fehler, der beide nennt, sodass zwei Erweiterungen, die jede ein eigenes `home` meinen, nie
stillschweigend eins werden. Die anderen **ergänzen** es unter `extend` (Typen) und `extend_elements` (Elemente): Felder
(und Metadatenfelder eines Typs) mit neuen Namen, die nicht Pflicht sind, damit die dafür geschriebenen Seiten gültig
bleiben, egal was eine Site sonst nutzt; Titel, Beschreibung und Art bleiben, wie sie sind. Ein ergänztes Feld steht am
Ende des Formulars des Typs, in dem Reiter, den es nennt (`group`, siehe [*Der Aufbau des
Formulars*](#der-aufbau-des-formulars)), oder wo es sagt: `after: start` direkt nach einem Feld des Typs (nach den
Feldern, die dort schon vorher ergänzt wurden), `before: teaser` direkt davor. Die Felder in der eigenen Definition
eines Typs und die von Einträgen stehen, wo ihre Liste sie hat, und sagen keins von beiden. Ein Name unter `extend`, den
keine Quelle der Site definiert, ist ebenfalls ein Fehler, und ebenso einer, den dieselbe `types.yaml` definiert (seine
Felder gehören in seine Definition). Ergänzt wird, nachdem jede Quelle ihre eigenen definiert hat, sodass eine
Erweiterung den Typ einer anderen erweitern kann, egal welche in der Liste der Site zuerst steht. Was nicht
zusammenpasst (ein doppelt definierter Typ, ein schon vorhandenes Feld, ein ergänztes Pflichtfeld, ein vorhandenes
gemeinsames Metadatenfeld, ein Feld, das nach einem stehen soll, das der Typ nicht hat), bleibt außen vor und wird
gemeldet: im Editor (Erweiterungen, Zeile der Site), beim Wählen der Erweiterungen (`422`) und beim Veröffentlichen, das
die Site ablehnt, bis es behoben ist. Jedes Schema sagt, woher es kommt (`origin`: `core`, `extension club`).

Ein Artikel hat `teaser`, `image`, `image_alt` und `body` (und seine Metadaten, siehe oben); eine Seite dasselbe plus
`elements` (die Content-Elemente); ein Event seine Zeiten, Ort, Bild, weitere Bilder (`images`) und Beschreibung, in
zwei Reitern seines Formulars, `date` (*Termin und Ort*) und `text` (*Text und Bilder*), in die auch eine Erweiterung
ihre Felder stellt; eine Artikel-Übersicht ihre Einleitung, ihren Ordner (`default: here`), Anzahl und Darstellung (sie
listet nur Artikel, die neuesten zuerst); eine Weiterleitung Ziel, Statuscode (410: entfernt, ohne Ziel) und ob sie für
jede Adresse darunter gilt (`below`, siehe [*Suchmaschinen*](SITES.de.md#suchmaschinen)), ohne Metadaten. Der Text in
`body` wird in allen mitgelieferten Themes in Blöcken geschrieben (Absätze, `##`, `>`, `-`). Alle bekommen dadurch
typisierte Eingabefelder im Editor, und die Prüfung beim Veröffentlichen erfasst sie (Pflichtfelder, Arten, Reihenfolge
von Zeiten). **„Neue Seite“** bietet jeden Typ der Site an: die mit Schema und die, für die das Theme oder eine
Erweiterung nur eine Ansicht hat (ohne eigene erscheint eine Seite mit `default.full`, das ihre Felder nach ihrer Art
zeigt); das Paper-Theme, das nur Ansichten für Events und die Übersicht der Artikel hat, bietet also auch Artikel und
Seiten an. Ein Theme-Wechsel behält die Typen und ihre Prüfung; nur eine Erweiterung, die mit dem Theme kam, geht mit
ihm. `GET /_camus/api/sites` liefert die zusammengeführten Definitionen (`extensions`, `types`, `schemas`, `elements`,
`element_categories`, `meta`, `translations`) und die `problems` der Site.

Models sind frei: ein neues Feld braucht nur eine Zeile im Template. Wer dafür außerdem ein passendes **Eingabefeld im
Editor**, eine **Vorbelegung neuer Seiten** und eine **Prüfung beim Veröffentlichen** möchte, nimmt es ins **Schema**
des Typs auf: in der `types.yaml` einer Erweiterung, die die Site nutzt, als optionales Feld des Kern-Typs unter
`extend`:

```yaml
# extensions/tickets/types.yaml
extend:
  event:
    fields:
      - {name: ticket_url, label: Ticket-Link, type: url}          # ← später ergänzt: das ist die ganze Schema-Änderung
```

Dazu im Template eine Zeile: `{{with .Model.Fields.ticket_url}}<a href="{{.}}">Tickets</a>{{end}}`. Das ist alles;
Go-Code ist nicht beteiligt (ein Test belegt genau diesen Ablauf). Feldarten: `text`, `textarea`, `blocks`, `datetime`,
`date`, `time` (eine Uhrzeit, `19:30`), `url`, `email`, `phone`, `color` (ihr Code, `#1d5fa8`), `image`, `number`
(zwischen `min` und `max`, in Schritten von `step` ab `min` oder 0), `range` (eine Zahl, auf einem Schieberegler
zwischen `min` und `max` gewählt, ohne sie 0 und 100, in Schritten von `step`, ohne ihn 1), `boolean`, `select` (mit
`options` und `labels`; `multiple: true` macht daraus eine Auswahl von mehreren, deren Wert die Liste der gewählten
Optionen ist, in ihrer Reihenfolge; `colors: {red: "#b3202c"}` gibt jeder Option die Farbe, für die sie steht, wo die
Auswahl die Farbe ist, die ein Theme der Seite gibt: Das Formular zeigt sie neben der Auswahl, die Inhaltsliste die
Seite und den Ordner, dessen Seite sie ist, in ihr), `tags`, `references`, `referring` (die Seiten, die die Seite in
einem Verweisfeld nennen, siehe unten), `list` (Einträge mit eigenen Feldern, siehe unten), `object` (eine Gruppe von
Feldern, die zusammengehören, siehe unten), `elements` (ein Bereich von Inhaltselementen), `directory` (ein Ordner der
Site, wie eine Übersicht ihre Quelle nennt), `focus` (der Fokuspunkt eines Bilds) und `ratio` (ein Seitenverhältnis,
`16:9`), `repeat` (die Regel eines wiederkehrenden Events, siehe [*Events*](SITES.de.md#events-veranstaltungen)) und
`date-notes` (Hinweise zu seinen einzelnen Terminen, übersetzt); je Feld `label`, `required`, `help`, `default`, bei
Zeiten `not_before` (bei `repeat`: das Feld des ersten Termins) und `translate: false` für einen Text, der in jeder
Sprache gleich ist (ein Name), `private: true` für einen Wert, der auf dem Server bleibt: Die Templates lesen ihn, aber
das JSON der Seite, die Abfrage der Seiten und die Suche lassen ihn weg (die Adressen, an die eine Formularseite ihre
Einträge schickt; siehe [API.de.md](API.de.md#die-seiten-einer-site-abfragen)). Ein Feld mit Text, das einen Namen hält,
kann beim Tippen Namen vorschlagen, `suggest`: `types` die Seitentypen der Site, `fields` die Felder eines Typs und
`date-fields` die mit einem Datum, des Typs, den das Feld nach dem Doppelpunkt hält (`fields:page_type`), sonst aller
Typen; das Element `page-list` schlägt so vor. `form-fields` schlägt die Beschriftungen der Eingabefelder und Auswahlen
desselben Formulars vor, für die Bedingungen der Felder einer Formularseite (siehe
[*Formulare*](SITES.de.md#formulare)). Wie ein Feld im Formular steht und die Regeln seines Texts (`group`, `width`,
`when`, `placeholder`, `min_length`, `max_length`, `pattern`) stehen unter [*Der Aufbau des
Formulars*](#der-aufbau-des-formulars).

Das Veröffentlichen weist eine E-Mail-Adresse ab, die keine ist (`ada@example.org`, ohne Namen und ohne `mailto:`), eine
Telefonnummer mit anderen Zeichen als Ziffern, Leerzeichen und `+ ( ) - / .`, eine Farbe, die nicht `#` mit sechs
hexadezimalen Ziffern ist, eine Uhrzeit, die nicht aus Stunden und Minuten besteht, eine Zahl oder einen Bereich unter
seinem `min`, über seinem `max` oder zwischen seinen Schritten, und eine Option einer Auswahl von mehreren, die sie
nicht anbietet oder zweimal nennt; das Formular der Redaktion sagt es schon beim Tippen. Wo ein Theme für den Typ keine
eigene Ansicht hat, ist eine E-Mail-Adresse ein Link, der an sie schreibt, eine Telefonnummer einer, der sie anruft
(`tel:` mit ihren Ziffern), eine Farbe hat ein Farbfeld vor ihrem Code, ein Bereich einen Balken, der so voll ist, wie
seine Zahl zwischen seinen Grenzen liegt, eine Uhrzeit steht, wie die Sprache sie schreibt (`Fmt "time"`), und eine
Auswahl von mehreren nennt die gewählten Optionen. In den strukturierten Daten von schema.org ergibt eine Auswahl von
mehreren eine Liste.

#### Ein Typ oder ein Element, das sich ändert

Eine neuere Version einer Erweiterung (oder eines Themes) darf ihre Typen und Elemente ändern. Was sie hinzufügt (ein
Feld, das nicht Pflicht ist, eine Option), lässt die Seiten, wie sie sind; was sie umbenennt oder wegnimmt, ließe sie
beim Veröffentlichen scheitern. Darum sagt die Definition unter `changes`, wie ihre Seiten in ihre neue Form kommen,
Schritt für Schritt, in der Reihenfolge, in der die Versionen sie gemacht haben:

```yaml
types:
  talk:
    title: Talk
    fields:
      - {name: hall, label: Hall, type: text}
      - {name: level, label: Level, type: select, options: [basic, advanced], required: true}
    changes:
      - since: 2.0.0                      # die Version, die es geändert hat (sie steht in den Meldungen)
        rename: {room: hall}              # das Feld room heißt jetzt hall
        values: {level: {beginner: basic}} # eine Option einer Auswahl umbenannt
        remove: [stream]                  # ein Feld, das wegfällt, mit seinen Werten
        fill: {level: basic}              # ein Pflichtfeld, gefüllt, wo eine Seite keines hat
elements:
  banner:
    title: Banner
    retired: true                         # keine neuen mehr; die auf den Seiten bleiben
    fields: [{name: text, label: Text, type: text}]
    changes:
      - {since: 3.0.0, become: hero}      # die Banner werden Heros
```

In einem Schritt werden die Felder zuerst umbenannt, dann die Werte ersetzt, dann Felder entfernt und gefüllt, und
zuletzt wird ein Element ein anderes (`become`, nur bei einem, das `retired` ist, als sein letzter Schritt). Ein Schritt
nennt die Felder des Typs oder des Elements selbst, nicht die in den Einträgen einer Liste oder eines Objekts. Die
Änderung eines Elements gilt, wo immer es steht: in einem Bereich, in einer Spalte, in den Elementen eines
Listeneintrags oder eines Objekts.

Eine Seite trägt keine Version: Eine Migration geht jeden Schritt, und ein Schritt, den eine Seite schon gegangen ist,
ändert nichts mehr an ihr. Das gilt, weil ein Name, den ein Schritt aufgibt, nie wiederkommt, was das Laden der
Definitionen wie ihre anderen Probleme prüft (Erweiterungen, die Zeile der Site; Veröffentlichen): Ein umbenanntes oder
entferntes Feld ist kein Feld der Definition mehr, die Felder, in die ein Schritt umbenennt, deren Werte er ersetzt
oder die er füllt, sind es (nach den Umbenennungen späterer Schritte), eine ersetzte Option ist keine Option mehr und
die, die sie ersetzt, ist eine, `fill` füllt nur ein Pflichtfeld, mit einem Wert, der besteht, und `become` führt zu
einem Element, das es gibt und das nicht ausgemustert ist.

**Ausgemustert** (`retired: true`, an einem Typ oder einem Element): Es wird nichts Neues mehr daraus. **Neue Seite**
bietet den Typ nicht an (`PUT /_camus/api/models/…` mit `create` antwortet `422`), und die Dialoge, die ein Element
hinzufügen, bieten das Element nicht an (das Einfügen antwortet `422`); eine Seite, die eines hat, behält es, gezeigt
und bearbeitet wie bisher (das Formular markiert es mit **Ausgemustert**), bis eine Änderung es zu einem anderen
Element macht. `describe_site` des MCP-Servers sagt, welche ausgemustert sind.

**Migrieren** der Seiten: Wer eine Version installiert oder hochlädt, deren Änderungen Seiten zu ändern finden, oder die
Seiten beim Veröffentlichen scheitern ließe (ein Feld ist jetzt Pflicht, ein Typ, den sie nicht mehr definiert),
bekommt sie vorher genannt (`409` mit `code: confirm` und den `reasons`: *2 Seiten bekommen die Form dieser Version,
wie deren Änderungen es sagen: …*). Ist es bestätigt, schreibt Camus das Paket und bringt dann die Seiten der Sites, die
es nutzen, in seine Form, und die Entwürfe des Arbeitsstands mit ihnen (ein Entwurf, der von der Seite begann, wie sie
war, beginnt nun von der Seite, wie sie jetzt ist). Jede Änderung wird dort gemacht, wo sie im Text steht, sodass
Kommentare und das Layout des Rests bleiben; wo das nicht sicher geht, wird die Seite neu geschrieben. Jede Seite wird
als Änderung der Person gespeichert, die die Version installiert hat, und *Änderungen* zeigt sie. Eine Seite, die noch
in einer älteren Form ist (eine Version, von Hand nach `/extensions` kopiert, eine Seite aus dem Papierkorb oder der
Historie zurückgeholt), ist ein Hinweis, **Seite in einer älteren Form**, mit dem, was das Migrieren an ihr ändert;
**Migrieren** bringt sie in Form (`POST /_camus/api/migrate` mit `path`, für alle, die die Seite schreiben dürfen; die
Antwort sagt `changed`, die `edits` und die migrierten `drafts`). Die Seiten der Workspaces, die Historie und der
Papierkorb behalten die Form, in der sie geschrieben wurden.

#### schema.org

Ein Feld kann die Eigenschaft von schema.org nennen, die es gibt, `schema` (ein Pfad aus bis zu drei Eigenschaften),
damit die strukturierten Daten der Seite und das, was die Kanäle von ihr hören (siehe *Plugins*), sie tragen, wie auch
immer die Erweiterung das Feld nennt; `schema_values` bildet seine Werte auf die von schema.org ab, ein Wert, den es
nicht nennt, fügt nichts hinzu. Camus schreibt strukturierte Daten für die Seiten der Typen `article` (ein `Article`),
`event` (ein `Event`) und `venue` (ein `Place`), mit den Feldern, die eine Erweiterung ihnen hinzufügt (`extend`): An
einem eigenen Typ einer Erweiterung gibt `schema` noch nichts. Die Erweiterung `culture` bildet Preis, Ticket-Link und
ausverkauft so ab:

```yaml
- {name: price, label: Price, type: text, schema: offers.description}
- {name: ticket_url, label: Ticket link, type: url, schema: offers.url}
- {name: sold_out, label: Sold out, type: boolean, schema: offers.availability, schema_values: {"true": "https://schema.org/SoldOut"}}
```

**Eine Verweisliste** (`type: references`) enthält Seiten der Site (`ref:/posts/a`) und Dateien der Site
(`ref:/media/a.jpg`) oder der Bibliothek (`lib:/media/a.jpg`), in der Reihenfolge, die der Editor ihnen gibt. Der Kern
hat nur die Feldart; wofür eine Liste da ist, ihre Beschriftung und ihren Hilfetext bringt die Erweiterung mit, die das
Feld definiert. `only: page` oder `only: media` beschränkt sie auf Seiten oder auf Dateien, `types: [office]` die Seiten
auf Seiten dieser Typen (die Auswahl des Editors bietet nur sie an), `max` auf so viele Einträge (höchstens 100), `min`
verlangt so viele, sobald es Einträge gibt (`required` mindestens einen). `fill` nennt ein Textfeld desselben Typs, das
der Editor mit dem Titel der ersten gewählten Seite füllt, solange es leer ist (so trägt der Veranstaltungsort eines
Events seinen Namen in den Ort ein). Der Editor zeigt eine Seite mit ihrem Titel und eine Datei mit einem Vorschaubild,
zum Hinzufügen über die Auswahl, Verschieben und Herausnehmen, und markiert einen Verweis, der ins Leere führt; das
Veröffentlichen lehnt eine andere Art, einen doppelten Verweis und mehr Einträge als erlaubt ab, die Linkprüfung einen,
der ins Leere führt. Aurora ergänzt eine solche Liste beim Artikel und bei der Seite, die Karten an ihrem Ende:

```yaml
# extensions/aurora/types.yaml
extend:
  article:
    fields:
      - {name: related, label: Read on, type: references, only: page, max: 6, help: "Other pages of the site, shown as cards below the article, in this order."}
translations:
  de:
    "Read on": "Weiterlesen"
```

Im Template ist die Liste eine Liste von Verweisen wie jede andere:
`{{range .Model.Fields.related}}{{$.Env.Render . "card"}}{{end}}`; markiert mit
`.Env.Field "fields.related" "references"` und ihre Einträge mit `.Env.ListItem`, lässt sie sich auch in der Seite
bearbeiten (siehe [*Direkt in der Seite bearbeiten*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)).

**Das Gegenstück von Verweisen** (`type: referring`) zeigt an einer Seite die Seiten, die sie in einem Verweisfeld
nennen: an einem Referenten die Programmpunkte, deren Referenten ihn nennen, an einem Veranstaltungsort die Events,
deren Veranstaltungsort er ist. `of` nennt dieses Feld, mit seinem Typ und seinem Namen (`of: event.speakers`): ein
Verweisfeld auf Seiten, das Seiten dieses Typs nennen darf (`types` leer oder mit dem Typ), sonst lehnt die Site es ab.
Das Feld hat keinen Wert: Die Verweise bleiben in den Seiten, die die andere nennen, an einer Stelle, die ihre
Übersetzungen teilen, wie sie jeden Verweis teilen. Es ist nur ein Feld eines Seitentyps, nicht eines Elements, der
Metadaten oder eines Eintrags, und hat kein `required`, `min`, `max`, `default`, `fill` oder `translate`. Der Editor
listet die Seiten im Formular, jede mit einem Link zu ihrem eigenen Formular, fügt eine über die Auswahl hinzu (nur
Seiten jenes Typs, eine Übersetzung für ihr Original) und nimmt eine heraus; eine solche Änderung schreibt das Feld der
anderen Seite und speichert jene Seite sofort, mit den Rechten, sie zu schreiben, nicht in den Entwurf dieser Seite,
dessen Speichern herausnähme, was andere inzwischen hinzugefügt haben. Wo das andere Feld nur eine Seite nennt
(`max: 1`), ersetzt das Hinzufügen dort die Seite, die es vorher nannte; eine Änderung, die es über sein `max` füllen
oder unter seinem `min` oder leer lassen würde, wo es verlangt ist, wird abgelehnt. Eine Übersetzung zeigt die Seiten,
die ihr Original nennen, und ändert keine. Wo ein Theme keine eigene Ansicht hat, zeigt die Seite sie wie Verweise,
unter der Beschriftung; ein Template liest sie mit `.Env.Referring`. So hat der Veranstaltungsort des Kerns seine Events
(`events`, von `event.venue`), der Referent der Erweiterung Conference seine Programmpunkte:

```yaml
# extensions/conference/types.yaml
types:
  speaker:
    fields:
      - {name: sessions, label: Sessions, type: referring, of: event.speakers}
```

**Eine Liste von Einträgen** (`type: list`) enthält Einträge, die jeder die Felder haben, die `fields` für sie nennt:
die Mitglieder eines Vorstands, jedes mit Namen, Rolle und Foto, oder die Öffnungszeiten eines Ortes, je ein Tag und die
Zeiten. Ihre Einträge können die Arten von Feldern oben haben außer einem Ordner und dem, was nur zu einem Bild oder
einem Event gehört, eigene Listen und Objekte (höchstens drei tief) und Inhaltselemente (siehe unten). `max` erlaubt so
viele Einträge (höchstens 100), `min` verlangt so viele, sobald es Einträge gibt, `required` mindestens einen; eine
Liste hat keinen `default`, und `id` ist kein Name eines Felds ihrer Einträge. Jeder Eintrag hat eine eigene ID (`id`:
ein kleiner Buchstabe, dann drei bis fünfzehn kleine Buchstaben oder Ziffern), die ihm der Editor gibt, wenn er
hinzukommt, und der Server, wenn ein Eintrag über den Editor oder die API ohne eine kommt (ein Agent); ein Eintrag, der
von Hand in die Dateien geschrieben wird, braucht eine, die mit ihm geschrieben ist, denn das Veröffentlichen lehnt
einen Eintrag ohne ab; das Veröffentlichen prüft jeden Eintrag, seine ID, seine Felder nach ihrer Art und die Listen
darin, und nennt den Eintrag, in dem ein Problem steckt ("Members entry 2: "Name" is required"). Eine Übersetzung hat
die Texte der Einträge ihres Originals (die Felder, die übersetzt werden, auch die der Listen darin), nach ihren IDs:
Welche Einträge es gibt, ihre Reihenfolge und jeder andere Wert kommen aus dem Original, und ein Eintrag ohne eigenen
Text zeigt den des Originals; eine Liste, deren Einträge keinen Text haben, ist als Ganzes in jeder Sprache gleich.
`schema` an einem Feld der Einträge macht jeden Eintrag zu einem Objekt der Eigenschaft, die die Liste nennt (etwa
`member` mit `name` und `roleName`).

```yaml
types:
  board:
    title: Board
    fields:
      - name: members
        label: Members
        type: list
        max: 20
        schema: member
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false, schema: name}
          - {name: role, label: Role, type: text, schema: roleName}
          - {name: photo, label: Photo, type: image}
```

```yaml
fields:
  members:
    - id: anna1
      name: Anna Berg
      role: Chair
      photo: ref:/media/anna.jpg
```

Das Formular zeigt die Einträge als Karten, die sich zu ihren Feldern öffnen, oder als Tabelle; in der Seite werden sie
wie die Inhaltselemente bearbeitet (siehe [*Direkt in der Seite
bearbeiten*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)). Die Suche findet die Texte der Einträge, und eine Seite
zeigt sie mit dem eingebauten Template `field-list`, wenn ihre Ansicht sie nicht selbst zeigt.

**Ein Objekt** (`type: object`) ist eine Gruppe von Feldern, die zusammengehören und die `fields` nennt, so wie eine
Adresse eine Straße, einen Ort und Öffnungszeiten hat: Eine Seite hält es als eine Zuordnung ihrer Werte, ohne ID. Seine
Felder können die Arten haben, die ein Eintrag haben kann, darunter eine Liste und ein Objekt (Listen und Objekte
höchstens drei tief ineinander), und die Bedingung eines von ihnen (`when`) nennt ein anderes desselben Objekts; ein
Objekt hat kein `min`, `max` und keinen `default`. Ein Objekt, von dessen Feldern keines einen Wert hat, ist leer:
`required` verlangt einen Wert, und die Pflichtfelder eines Objekts werden verlangt, sobald es einen hat ("Office":
"Street" is required). Eine Übersetzung hat ein Objekt als Ganzes für sich, wie einen Text, wenn eines seiner Felder
übersetzt wird, und teilt eines ohne ein solches Feld mit ihrem Original. `schema` am Objekt und an seinen Feldern macht
es zu einem Objekt von schema.org (etwa `address` mit `streetAddress`).

```yaml
- name: office
  label: Office
  type: object
  schema: address
  fields:
    - {name: street, label: Street, type: text, required: true, schema: streetAddress}
    - {name: town, label: Town, type: text, schema: addressLocality}
    - {name: open, label: Open to visitors, type: boolean}
    - {name: hours, label: Opening hours, type: text, when: {open: true}}
```

```yaml
fields:
  office: {street: 12 Linden Road, town: Lindenhain, open: true, hours: "Tuesdays, 5 to 7 pm"}
```

Das Formular zeigt die Felder eines Objekts in einer Gruppe unter seiner Bezeichnung; in der Seite wird jedes von ihnen
dort bearbeitet, wo es steht, und das kleine Formular eines Eintrags enthält die Felder eines Objekts. Eine Seite zeigt
ein Objekt mit dem eingebauten Template `field-object`: seine Bezeichnung als Überschrift und seine Felder so, wie die
einer Seite gezeigt werden.

**Inhaltselemente in einem Eintrag oder einem Objekt** (`type: elements` unter seinen Feldern) sind eine eigene Liste
von Inhaltselementen unter einem eigenen Namen, so wie ein Bereich der Seite sie enthält (siehe
[*Content-Elemente*](#content-elemente)): etwa ein Ausschuss eines Vorstands mit einem Text und einer Schaltfläche unter
seiner Aufgabe. `types` nennt die Elemente, die sie enthält (ohne: jedes Element außer denen eines Formulars); sie wird
nicht vererbt. Das Veröffentlichen prüft sie wie die eines Bereichs ("Committees" entry 3: "More"[0] (text): "Text" is
required). Eine Übersetzung hat sie als Ganzes selbst, Eintrag für Eintrag, wie einen Text; ein Eintrag, dessen Elemente
sie noch nicht hat, zeigt die des Originals. In der Seite hat jede solche Liste ihre Schaltfläche, um ein Element
hinzuzufügen, benannt nach ihrem Feld; ihre Elemente werden verschoben, auch von einem Eintrag in einen anderen und aus
den Bereichen der Seite und in sie, eingestellt und entfernt wie die eines Bereichs. Das kleine Formular eines Eintrags
überlässt sie der Seite, und das Formular bearbeitet sie im Eintrag. Eine Seite zeigt sie im Eintrag, und in einem
Objekt mit dem eingebauten Template `field-elements`; die Suche findet ihre Texte.

#### Der Aufbau des Formulars

Ein Typ mit vielen Feldern kann sein Formular aufbauen: in Reitern, mit Feldern nebeneinander, manchen nur gezeigt,
solange andere bestimmte Werte haben, und Texten mit eigenen Regeln.

* `groups` (eines Typs) sind die Reiter seines Formulars, jeder mit `name`, `label` und, wenn gewünscht, einem Hilfetext
  `help` über seinen Feldern; ein Feld nennt seinen Reiter mit `group`, und ein Feld ohne steht im ersten. Das Formular
  zeigt Reiter ab zwei Gruppen, jeden mit der Zahl der Probleme darin; der gewählte Reiter bleibt, solange der
  Browser-Tab offen ist, und ein Problem, das man in den Prüfungen der Seite wählt, öffnet seinen Reiter. Eine
  Erweiterung fügt einem Typ einer anderen Quelle unter `extend` Reiter hinzu (`groups`, nach denen des Typs). Eine
  Liste von Einträgen baut das Formular eines Eintrags ebenso in eigenen Reitern auf (`groups` neben ihren `fields`, die
  sie nennen); ihre Tabelle zeigt die Felder ohne sie. Auch die Metadaten einer Seite haben Reiter: `meta_groups` oben
  in einer Quelle für die gemeinsamen Metadaten und `meta_groups` eines Typs danach für seine eigenen; ein gemeinsames
  Feld ohne Gruppe steht im ersten. Nennen zwei Quellen einen Reiter der Metadaten gleich, wird das gemeldet. Die
  kleinen Formulare in der Seite zeigen die Felder untereinander.
* `width` stellt ein Feld neben andere: `1/2`, `1/3`, `2/3`, `1/4` oder `3/4` der Breite des Formulars (`1/1`, die
  ganze, ohne Angabe). Die Felder füllen eine Zeile nacheinander; auf einem schmalen Bildschirm nimmt jedes Feld die
  ganze Breite.
* `when` zeigt ein Feld nur, solange Felder daneben (der Seite, ihrer Metadaten oder desselben Eintrags) haben, was es
  nennt: einen von einigen Werten (`when: {kind: part-time}`, `when: {kind: [part-time, full-time], open: true}`) oder,
  als Zuordnung geschrieben, einen davon (`is`), keinen davon (`not`), mehr oder weniger als eine Zahl (`more`, `less`)
  oder mehreres davon: `when: {kind: {not: volunteer}, hours: {more: 10, less: 40}}`. `{not: ""}` gilt für ein
  ausgefülltes Feld, `""` für ein leeres. Jedes genannte Feld muss passen. Eine Bedingung vergleicht einen Text, eine
  Auswahl (mit Werten aus ihren Optionen), ein Ja oder Nein oder eine Zahl, und nur eine Zahl ist mehr oder weniger als
  eine andere; ein Feld anderer Art, ein Bild, eine Liste oder die Regel eines wiederkehrenden Termins, fragt sie nur,
  ob es ausgefüllt oder leer ist: Die Hinweise zu den Terminen eines Events erscheinen, sobald es sich wiederholt
  (`when: {repeat: {not: ""}}`). Ein Feld ohne Wert zählt als leer und als `false` und ist weder mehr noch weniger als
  eine Zahl. Ein Feld, das nicht gezeigt wird, ist im Formular und in den kleinen Formularen der Seite verborgen, wird
  beim Veröffentlichen nicht geprüft, von `Env.Fields` (das die Felder einer Seite nach ihrer Art zeigt) ausgelassen und
  von der Suche nicht gefunden; sein Wert bleibt, damit er wieder da ist, sobald die Bedingung gilt. In einer
  Übersetzung wird ein Feld, dessen Bedingung ein Feld nennt, das sie mit ihrem Original teilt, im Original geprüft.
* `placeholder` zeigt die leere Eingabe eines `text`, `textarea`, `url`, `email`, `phone` oder `number`, und er ist der
  Platzhalter des Felds in der Seite.
* `min_length` und `max_length` verlangen von einem `text` oder einer `textarea` mindestens und höchstens so viele
  Zeichen (ohne die Leerzeichen darum), die das Formular beim Tippen zählt. `pattern` verlangt von einem `text` eine
  Form: einen regulären Ausdruck (RE2, die Syntax von Go), auf den der ganze Text passt, etwa `[A-Z]{2}-[0-9]{4}`.
  Veröffentlichen prüft beides; einen leeren Text überlässt es `required`.

```yaml
types:
  vacancy:
    title: Vacancy
    groups:
      - {name: offer, label: Offer}
      - {name: apply, label: Applying, help: How and until when.}
    fields:
      - {name: place, label: Place, type: text, width: 1/2, placeholder: e.g. Town hall}
      - {name: kind, label: Kind of work, type: select, options: [volunteer, part-time, full-time], width: 1/2}
      - {name: hours, label: Hours a week, type: number, required: true, when: {kind: [part-time, full-time]}}
      - {name: overtime, label: Overtime, type: text, when: {kind: {not: volunteer}, hours: {more: 10}}}
      - {name: summary, label: Summary, type: textarea, max_length: 160}
      - {name: reference, label: Reference, type: text, pattern: "[A-Z]{2}-[0-9]{4}", group: apply}
      - {name: open, label: Open, type: boolean, group: apply}
      - {name: deadline, label: Apply by, type: date, required: true, when: {open: true}, group: apply}
```

Der Typ-Editor (Erweiterungen → Typen) setzt sie alle: die Reiter eines Typs über seinen Feldern, und Reiter, Breite,
Platzhalter, Länge, Muster und die Bedingungen eines Felds unter „Mehr“, eine Zeile für jede. Das Laden der Definitionen
prüft sie: einen Reiter, den keine Gruppe des Typs definiert, eine Bedingung auf ein Feld, das nicht daneben steht, oder
auf einen Wert, den eine Auswahl nicht anbietet, mehr oder weniger als bei etwas, das keine Zahl ist, eine Bedingung,
die nie gilt, ein Muster, das kein regulärer Ausdruck ist.

#### Übersetzungen

Die Texte, die die Redaktionsoberfläche aus Definitionen zeigt (Titel und Beschreibungen der Typen und Elemente,
Beschriftungen und Hilfetexte der Felder, Anzeigetexte der Optionen, Platzhalter der Felder, Beschriftungen und
Hilfetexte der Reiter und die Platzhalter, die Templates an `Env.Field` geben), stehen in einer Sprache und werden in
einem Abschnitt `translations` übersetzt: Sprachcode → Text wie geschrieben → Übersetzung. Eine Erweiterung tut das in
ihrer `types.yaml` (auch für die Beschreibung in ihrer `extension.yaml`), ein Theme in seiner `theme.yaml`
(Beschreibungen seiner Einstellungen, Platzhalter seiner Templates und die Standardwerte seiner Texteinstellungen, die
eine Seite in ihrer Sprache zeigt, solange die Site sie behält). Der Kern (`core.yaml`, samt den Platzhaltern der
eingebauten Templates, die für jedes Theme die Ansichten des Kerns sind) ist auf Englisch geschrieben und wird von den
Sprachpaketen übersetzt (`site.yaml`, siehe [*Sprachpakete*](EDITORIAL.de.md#sprachpakete)); ihre Übersetzungen gelten
wie seine Typen für jede Site, Erweiterungen und Themes ergänzen oder ersetzen Einträge. Ein Text ohne Übersetzung
erscheint so, wie er geschrieben ist (siehe [*Sprachen*](EDITORIAL.de.md#sprachen) unter „Redaktionsoberfläche“).

```yaml
translations:
  de:
    "Ticket link": Ticket-Link
    "Add a subtitle …": Untertitel hinzufügen …
```

* **Editor:** passende Eingabefelder (Datum und Uhrzeit mit „ganztägig“, Auswahl mit Anzeigetexten, Zahl, Ja/Nein, Link
  und Bild mit Auswahl), Pflichtfelder markiert, Hinweis schon beim Tippen („Ende liegt vor Beginn“). Felder außerhalb
  des Schemas bleiben unter „Weitere Felder“ erreichbar und gehen nie verloren. „Neue Seite“ legt Pflichtfelder und
  Standardwerte an, alles Optionale erscheint erst im Editor (die Datei bleibt schlank). Leert man ein optionales Feld,
  entfällt es.
* **Veröffentlichen:** Alle Models werden gegen das Schema ihres Typs geprüft (Pflichtfelder, Art, Reihenfolge von
  Zeiten, Links nur `https`/`http`/`mailto`/`tel`/`ref:`). Verstöße lehnen den Publish ab und erscheinen mit Fundstelle
  und Link zum Bearbeiten; ein Event ohne Beginn kann also nicht live gehen. Eine Datei im Arbeitsstand darf
  unvollständig sein (Entwurf), nur das Veröffentlichen prüft.
* **Typen ohne Schema** bleiben unbeanstandet. Das Schema selbst wird beim Laden einer Erweiterung geprüft (unbekannte
  Art, `select` ohne `options`, …), `core.yaml` von den Tests.
* **Zeitangaben** schreibt Camus beim Speichern immer in Anführungszeichen (`start: "2026-11-07T20:00"`), damit andere
  Werkzeuge daraus keine mehrdeutigen Zeitstempel machen.

**Demo:** `content/sites/blog/events/` enthält zwölf erfundene IT-Veranstaltungen (Messen, Meetups, einen Hackathon,
Webinare und Community-Calls), Übersicht und Archiv (je vier pro Seite, also mit Paging), jede in `de/events/`
übersetzt. Im Blog hat jedes Event ein Bild (ein SVG) mit Beschreibung und einen längeren Text (Programm, Praktisches);
in den Listen zeigt die Karte das Bild als Teaser mit dem Datum darauf, ein Event ohne Bild behält die schlichte
Datumsbox. Die Aurora-Startseite zeigt die nächsten drei (`events: /events`). Die Termine sind fest vergeben und
rutschen mit der Zeit ins Archiv. Alle vier Themes bringen Templates mit (Aurora: Karten mit Datumsblatt; Stage: Zeilen
mit Datumskachel und Bild; eingebaut und Paper schlichter).

**Demo eines Kulturvereins:** Die Site `kulturkreis` (`content/sites/kulturkreis/`) ist der Kulturkreis Lindenhain e.V.,
ein erfundener Verein: Personen, Orte und Adressen sind ausgedacht, die E-Mail-Adressen enden auf `.example`. Er läuft
mit der Erweiterung `culture` und ihrem Theme Stage und mit der Erweiterung `club` (der Vorstand als Team, offene
Aufgaben). Jeder Arbeitskreis ist ein Ordner in `programm/`: Seine Indexseite ist der Arbeitskreis (Typ `group`), seine
übrigen Seiten sind seine Veranstaltungen, nach Jahren in Unterordnern (`programm/musik/2026/jazz-im-gewoelbe.yaml`).
`programm/index.yaml` (Programm, nach Monaten, mit dem E-Mail-Abo) und `archiv.yaml` (Archiv, nach Jahren) sind
Event-Übersichten über den ganzen Ordner; die Seite eines Arbeitskreises zeigt nur dessen Termine und einen Rückblick,
und eine Veranstaltung zeigt ihren Arbeitskreis (`Env.Parent`). Rund fünfzig Veranstaltungen von 2024 bis 2027 zeigen,
was die Erweiterung kann: Preise, Einlass, Ticket-Links, ausverkaufte Termine, Ausstellungen über Wochen,
Veranstaltungen ohne eigenes Bild (sie zeigen das ihres Arbeitskreises), Plakate (`whole`), Flyer und Formulare zum
Herunterladen. Die Startseite ist aus Inhaltselementen gebaut (Highlight, Programm, Infokästen, Abo, Kacheln der
Arbeitskreise, ein auf 21:9 zugeschnittenes Bild, Artikel). Die Fotos sind freie Fotos von Flickr (CC BY, CC BY-SA,
gemeinfrei): Das Theme nennt, wer sie gemacht hat, Lizenz und Quelle stehen in den Angaben jeder Datei
(`media/**/_meta/`). Logo, Initialen der Personen, Plakate und PDFs sind für die Demo gemacht.

**Demo einer Zeitung:** Die Site `rundschau` (`content/sites/rundschau/`, http://rundschau.localtest.me:8080/) ist die
Lindenhainer Rundschau, eine erfundene Tageszeitung derselben erfundenen Stadt: Alle Personen, Unternehmen und
Ereignisse sind ausgedacht. Sie läuft mit der Erweiterung `newspaper` und ihrem Theme Broadsheet. Jedes Ressort ist ein
Ordner mit einer Artikelübersicht als Startseite (`politik/`, `wirtschaft/`, `kultur/`, `sport/`, `meinung/` und
`lindenhain/` mit dem Unterordner `ortsteile/`), zusammen zwanzig Artikel mit Dachzeilen, Bildunterschriften und „Mehr
zum Thema“. Die Startseite ist eine Titelseite (Typ `front`): die Eilmeldung, die drei Top-Themen, die sie nennt,
daneben die neuesten Meldungen aller Ressorts und darunter die Ressorts als Blöcke in den vier Anordnungen des Elements
`news-section` (Aufmacher mit Schlagzeilen, Kommentare, Reihe, Schlagzeilen). Die Illustrationen sind für die Demo
gezeichnete SVGs.

**Demo einer Dokumentation:** Die Site `handbook` (`content/sites/handbook/`, http://handbook.localtest.me:8080/) ist
das Redaktionshandbuch als Dokumentation, auf Englisch und unter `/de` auf Deutsch. Sie läuft mit der Erweiterung `docs`
und ihrem Theme Manual. Jeder Teil des Handbuchs ist ein Ordner (`getting-started/`, `pages/`, `media-and-languages/`,
`working-together/`, `the-site/`, `reference/`) mit einer Seite je Kapitel; `_navigation.yaml` ist das
Inhaltsverzeichnis, und seine Reihenfolge die der Seiten. Die Tabellen des Handbuchs sind das Element `table`, seine
nummerierten Listen das Element `steps`; *Über diese Site* zeigt auch die Elemente `note` und `code`. Die Site wird von
`tools/handbook-site` aus `docs/HANDBOOK.md` und `docs/HANDBOOK.de.md` gemacht
(`node tools/handbook-site/handbook-site.js`, siehe dessen README): Was darin von Hand geändert wird, ist beim nächsten
Lauf weg. Links zwischen den Kapiteln werden zu Referenzen auf die Seiten und die Sprungmarken ihrer Überschriften,
sodass die Linkprüfung über sie wacht wie über jede Site.

**Demo einer Konferenz:** Die Site `fachtag` (`content/sites/fachtag/`, http://fachtag.localtest.me:8080/) ist das
Digital Municipalities Forum 2027, eine erfundene Konferenz von zwei Tagen in derselben erfundenen Stadt: Alle Personen,
Organisationen und Programmpunkte sind erfunden. Sie läuft mit der Erweiterung `conference` und ihrem Theme Podium, auf
Englisch mit einer deutschen Übersetzung in `de/` (der Fachtag Digitale Kommune, http://fachtag.localtest.me:8080/de).
`program/index.yaml` ist das Programm (Typ `schedule`) mit der Reihenfolge der vier Räume und dem Ordner der Tracks; die
Programmpunkte liegen in `program/wednesday/` und `program/thursday/`, 38 davon mit Keynotes, parallelen Vorträgen,
Werkstätten über zwei Vortragszeiten, Podien, Pausen und einem Abendempfang, dazu eine Ausstellung an beiden Tagen. Die
Referenten sind Seiten in `speakers/` (ihre Bilder sind Platzhalter mit ihren Initialen), die vier Tracks Seiten in
`tracks/`. Die Startseite ist aus den Elementen `session-list` (die Keynotes), `track-grid` und `speaker-grid` gebaut.
Ein deutscher Programmpunkt hat seinen eigenen Titel, seine Texte und seinen Raum (`de/programm/index.yaml` nennt die
Räume auf Deutsch) und nimmt Zeiten, Format, Track und Referenten vom Original.

**Demo der Leistungen einer Stadt:** Die Site `lindenhain` (`content/sites/lindenhain/`,
http://lindenhain.localtest.me:8080/) ist der Internetauftritt der erfundenen Stadt Lindenhain für ihre Bürgerinnen und
Bürger: Alle Dienststellen, Personen, Adressen und Gebühren sind erfunden, und die Links zum Online-Antrag führen in die
reservierte Domain `.example`. Sie läuft mit der Erweiterung `civic` und ihrem Theme Agora. In `leistungen/` liegen 25
Leistungen und ihr Register von A bis Z (Typ `service-index`), mit anderen Namen wie „Perso“ für den Personalausweis; in
`dienststellen/` acht Dienststellen, in `ansprechpersonen/` elf Ansprechpersonen, in `lebenslagen/` zehn Lebenslagen wie
ein Umzug oder eine Geburt, jede mit ihren Leistungen. `barrierefreiheit.yaml` ist die Erklärung zur Barrierefreiheit,
`leichte-sprache/` sind die Seiten in Leichter Sprache, `media/formulare/` die Formulare zum Herunterladen. Die
Startseite ist aus den Elementen `service-finder`, `service-tiles`, `life-event-grid` und `article-list` gebaut.

**Demo eines Podcasts:** Die Site `hoerweite` (`content/sites/hoerweite/`, http://hoerweite.localtest.me:8080/) ist
„Hörweite“, der erfundene Podcast der Stadt Lindenhain: Gespräche mit den Menschen, die die Stadt am Laufen halten. Sie
läuft mit der Erweiterung `podcast` und ihrem Theme Studio. Die Startseite ist die Show (Typ `podcast`) mit ihrem Cover,
ihrer Moderation aus zwei Personen und ihrem Feed (`/index.rss`); in `folgen/` liegen ein Trailer und sechs Folgen von
je etwa einer Minute, gesprochen von den Stimmen des Systems (synthetische Sprache, erzeugt mit `say` unter macOS), mit
Kapiteln, Shownotes und Transkript; in `stimmen/` die Moderation und die Gäste (Typ `voice`); `ueber.yaml` ist eine
Seite über den Podcast aus den Elementen `episode-player` und `podcast-subscribe`. Adressen bei Apple Podcasts, Spotify
oder YouTube hat sie nicht: Der Podcast ist nirgends gelistet.

## Medien

Alle Nicht-Model-Dateien im Site-Root werden unter ihrem Pfad ausgeliefert: `<root>/media/logo.png` →
`/media/logo.png` (auch neben den Seiten, z.B. `/news/hello/cover.jpg`). Sie sind Teil jedes Releases, also versioniert,
auditierbar und per Teil-Publish einzeln freigebbar (`{"paths": ["/sites/demo/media"]}`).
* **Erlaubt** sind nur die Endungen aus `media.extensions` (Standard: Bilder, `svg`, Video (`mp4`, `webm` und `mov`, die
  Videos von Handys und Kameras, die Safari abspielt und andere Browser nur, wenn sie H.264 enthalten), Audio, `pdf`,
  `txt`, `csv` und die Dokumente von Word, PowerPoint und OpenDocument: `docx`, `pptx`, `odt`, `odp`; nicht die mit
  Makros oder die alten Formate von Office, `.doc` und `.ppt`). Models (`.yaml`), HTML/JS/XML, Dateien in `_`/`.`-Pfaden
  und alles andere antwortet 404.
* **Streaming statt Vollread:** Dateien werden vom Store gestreamt (`resource.Opener`), mit Range-Requests (Spulen in
  Videos, Fortsetzen von Downloads), `HEAD` und 416. Gemessen: 40-MB-Datei ⇒ ~11 MB Speicher im Live-Server. Das
  Schreib-Timeout wird für Medien pro Antwort verlängert, damit langsame Downloads nicht abbrechen.
* **Caching:** Version (Hash) als `ETag`; `If-None-Match` wird beantwortet, ohne die Datei zu öffnen. Mit
  `{{ .Env.MediaURL "ref:/media/logo.png" }}` entsteht `/media/logo.png?v=<hash>`: unbegrenzt cachebar, ändert sich mit
  dem Inhalt. Fehlt die Datei, liefert `MediaURL` `""` und das Template lässt das Bild weg.
* **Linkschutz:** `ref:/media/logo.png` in Feldern zählt wie ein Model-Verweis. Ein referenziertes Medium lässt sich
  nicht löschen (409 mit Liste der Verweiser), und ein Release mit Verweis auf eine fehlende Datei wird abgelehnt (422).
* **Upload:** `PUT /_camus/api/sites/{site}/media/{pfad…}` (Rolle `editor`), Body = Dateiinhalt, Limit
  `media.max_upload_bytes` (Standard 50 MiB, sonst 413). Geprüft wird der Inhalt gegen die Endung: getarntes HTML (z.B.
  als `.png`) und SVGs mit Skripten/Event-Handlern werden mit 422 abgelehnt. Zusätzlich liefert der Server SVG mit
  `Content-Security-Policy: sandbox` und alle Medien mit `nosniff` aus. Was die Datei über sich selbst sagt, füllt die
  leeren Felder ihrer Metadaten (siehe *Medien beschreiben*). Ein Upload liegt nie ganz im Speicher: Er wartet in einer
  temporären Datei (`media.upload_dir`, Standard der temporäre Ordner des Systems; in Kubernetes ein `emptyDir` so groß
  wie der größte Upload), während er geprüft wird, und kommt als Datenstrom in den Arbeitsstand; auch Veröffentlichen,
  Wiederherstellen und Ausliefern streamen Mediendateien, sodass ein Video von einigen GB keinen Speicher kostet (nur
  Verschieben und Kopieren lesen eine Datei noch ganz). Unterwegs:
  * **HEIC:** Ein Foto eines iPhones (`.heic`, `.heif`) wird zu einem JPEG gleichen Namens, da kein Browser außer Safari
    HEIC zeigt: aufrecht, seine Farben von Display P3 nach sRGB gebracht (nach seinem ICC-Profil oder den Primärfarben,
    die es nennt), ohne seine EXIF-Daten. Einzeln oder in einem ZIP-Archiv; die Antwort sagt es (`"converted": "heic"`,
    `path` das JPEG). HEVC, der Codec in HEIC, ist in manchen Ländern patentiert: `media.convert_heic: false` lehnt HEIC
    stattdessen ab wie jeden nicht erlaubten Typ.
  * **Standort:** Die GPS-Daten eines Fotos (in EXIF und XMP; JPEG, PNG, WebP) werden an Ort und Stelle aus dem Original
    entfernt, damit die Website nicht verrät, wo es aufgenommen wurde (`media.strip_location`, Standard `true`). Die
    Antwort sagt es (`location_removed`).
  * **Duplikate:** Dateien mit demselben Inhalt in der Site und in der Bibliothek (für die Bibliothek: in jeder Site)
    nennt die Antwort (`duplicates`: Site, Pfad, `ref:/…` oder `lib:/…`); mit `?duplicates=refuse` endet der Upload dort
    (409, nichts geschrieben), und die Oberfläche fragt, ob die Datei übersprungen oder trotzdem hochgeladen werden
    soll. Gehasht werden nur Dateien gleicher Größe. Die Medienliste nennt die Zwillinge jeder Datei (`twins`), und
    „Anzeigen“ bietet sie an.
  * **Kontingent:** `media.quota` („5GB“; leer: keins) ist, wie viel die Medien einer Site zusammen belegen dürfen,
    `quota` in ihrer Definition ihr eigenes, `media.library_quota` das der Bibliothek; ein Upload darüber hinaus wird
    mit 507 abgelehnt. `GET /_camus/api/sites/{site}/storage` → `{"used", "quota", "files"}`, angezeigt unter der
    Überschrift der Medienansicht.
* **Viele Dateien auf einmal:** Ein ZIP-Archiv wird in einen Ordner entpackt, mit seinen Ordnern
  (`POST /_camus/api/sites/{site}/unpack/{ordner…}`, das Archiv als Body, bis zum Zehnfachen von `max_upload_bytes`; die
  Oberfläche tut das, wenn ein `.zip` hochgeladen wird): Jede Datei durchläuft die Prüfungen eines Uploads, ihr Name
  wird verweistauglich („Bühne 1.JPG“ → `buehne-1.jpg`); was nicht geht (ein nicht erlaubter Typ, eine versteckte Datei,
  eine zu große, ein Duplikat, das Kontingent), wird übersprungen und genannt (`{"uploaded", "skipped"}`).
  `POST /_camus/api/sites/{site}/meta` mit `{"paths", "set", "unset"}` setzt Felder der Metadaten von bis zu 2.000
  Dateien auf einmal (einen Urhebervermerk für ein ganzes Shooting; nicht die Schlagwörter, die haben `/tags`; ein Feld,
  das die Art einer Datei nicht hat, entfällt für sie); in der Oberfläche „Angaben setzen …“ für die ausgewählten
  Dateien.
* **Ein Bild zu einem neuen bearbeiten:** „Bearbeiten“ auf der Karte eines JPEG, PNG, GIF oder WebP öffnet den
  Bildeditor. Das Bild lässt sich in Vierteln drehen und spiegeln (waagerecht, senkrecht: ein Scan, der auf der Seite
  liegt). Der Ausschnitt wird mit der Maus ins Bild gezogen (zum Verschieben gezogen, an seinen acht Griffen in der
  Größe geändert, mit den Pfeiltasten bewegt) oder in Pixeln des Originals eingetippt; ein Seitenverhältnis hält ihn in
  Form (frei, das des Originals, die von `media.variants.ratios`, auch im Hochformat, oder ein eigenes wie 1200:630),
  und wer eines wählt, bekommt den größten Ausschnitt um den Fokuspunkt; oder eine Vorlage gibt Form und Größe auf
  einmal (geteilter Link 1200 × 630, Beiträge quadratisch und hochkant 1080 × 1080 und 1080 × 1350, Story 1080 × 1920,
  Breitbild 1920 × 1080; ein Bild, das kleiner ist als die Vorlage, gibt, was es hat, und der Editor sagt das). Die
  Größe des Ergebnisses wird mit einem Schieberegler gesetzt oder eingetippt (höchstens die des Ausschnitts: Bilder
  werden nicht vergrößert), das Format behalten oder gewechselt (JPEG, PNG, WebP), der Name frei vorgeschlagen. Das
  Ergebnis wird als neues Bild neben dem Original gespeichert, das bleibt, wie es ist, mit den Metadaten des Originals
  (Beschreibung, Urhebervermerk, Rechte, Ablauf, Schlagwörter; den Fokuspunkt nur, wo er im Ausschnitt liegt, an seine
  Stelle dort verschoben), und geht beim nächsten Veröffentlichen live. Oder es ersetzt das Original („Über das
  Original“, nach Rückfrage): in seinem eigenen Format und unter seinem Namen, sodass jede Seite, die es zeigt, das neue
  zeigt; seine Metadaten bleiben (der Fokuspunkt in den Ausschnitt verschoben), und die Releases behalten das alte, das
  die Historie zurückholt. Ein GIF lässt sich nicht ersetzen, da Camus keines schreibt. Ein neues Bild merkt sich, woher
  es stammt (`source: ref:/media/…`, „Ausgeschnitten aus“): Die Angaben des Originals nennen, was daraus ausgeschnitten
  wurde, und ändern sich dessen Urhebervermerk, Rechte oder Ablauf, bieten sie an, sie auf diese Bilder zu übertragen.
  Die Herkunft ist eine Notiz, keine Verwendung: Der Link-Check zählt sie nicht, das Original lässt sich also weiter
  löschen; wer es verschiebt, schreibt die Notiz mit um. Der Ausschnitt ist so gemeint, wie das Bild angezeigt wird,
  nach der EXIF-Drehung; die neue Datei steht aufrecht und hat kein EXIF. `GET /_camus/api/sites/{site}/image/{pfad…}` →
  `{"width", "height", "format", "lossy"}`; `POST` an dieselbe Adresse mit
  `{"rotate", "mirror", "crop": {"x", "y", "width", "height"}, "width", "height", "format", "target"}` (`rotate`: 0, 90,
  180 oder 270 Grad im Uhrzeigersinn, dann `mirror`, waagerecht gespiegelt; der Ausschnitt liegt im gedrehten Bild;
  `"replace": true` statt `target` schreibt über das Bild selbst, `"replaced": true` in der Antwort) → 201 mit dem neuen
  Bild (`{"site", "path", "ref", "width", "height", "format", "bytes", "meta"}`); ein Ziel, das es schon gibt, wird mit
  409 abgelehnt (`"exists": true`), ein Ausschnitt außerhalb des Bildes, eine größere Größe oder eine aus seinen
  Proportionen mit 422.
* **Barrierefreiheit als Pflicht:** Eine Site, deren Definition `accessibility: required` sagt (in der Oberfläche:
  „Fehler im Inhalt halten das Veröffentlichen auf“), lehnt ein Release ab, das eine ihrer Seiten mit einem Fehler der
  Barrierefreiheit im Inhalt ändert, darunter ein Bild ohne Beschreibung (keine eigene, keine des Mediums, kein
  Schmuck); siehe *Barrierefreiheit* in [EDITORIAL.de.md](EDITORIAL.de.md).
* **Audit:** Medienlinks tragen wie alle internen Links `release=<id>`, sodass Bilder aus demselben Release kommen.
* **Metadaten und Schlagwörter.** Eine Seite trägt ihre Metadaten selbst (`meta`); eine Datei oder ein Ordner kann das
  nicht, also liegen ihre Metadaten daneben in einem Ordner `_meta`, eine YAML-Datei je Datei: die von
  `media/fest/buehne.jpg` in `media/fest/_meta/buehne.jpg.yaml`, die des Ordners `media/fest` selbst in
  `media/fest/_meta/_folder.yaml`. Eine solche Datei enthält nur die Werte (`tags: [Sommerfest, Bühne]`). Welche Felder
  es gibt, sagt das Schema wie bei Seiten: `files.meta` und `folders.meta` in `core.yaml` (der Kern definiert für beide
  `tags` und für Dateien mehr, siehe *Medien beschreiben*) oder in der `types.yaml` einer Erweiterung, die auf dieselbe
  Weise optionale Felder ergänzt. Eine Seite hat dort keinen Eintrag, und das Hauptverzeichnis einer Site auch nicht (es
  beschreiben ihre Einstellungen).
  * **Eine Datei je Datei**, damit Datei und Metadaten zusammenbleiben: Veröffentlichen einer Datei veröffentlicht ihre
    Metadaten mit (auch wenn sich nur diese geändert haben, und ihr Löschen nimmt sie mit), Verschieben, Umbenennen und
    Kopieren einer Datei nimmt sie unter den neuen Namen mit, ein Ordner trägt seine eigenen und die von allem darin
    mit, Löschen einer Datei löscht sie, und Wiederherstellen einer Datei aus einem Release bringt sie zurück. Zwei
    Personen, die benachbarte Dateien verschlagworten, kommen sich nie in die Quere.
  * **Nur mit dem, was sie beschreiben:** sie ändern sich über die Metadaten ihrer Datei oder ihres Ordners (deren
    Details im Editor, die API unten, das Werkzeug `set_file_meta`), wo nur, wer veröffentlicht, ändert, wer etwas sehen
    darf (siehe *Wer eine Seite sehen darf* im [Handbuch](HANDBOOK.de.md)), und sie gehen mit, wenn es verschoben,
    kopiert oder gelöscht wird. Die Endpunkte, die Dateien und Ordner schreiben, verschieben, kopieren oder löschen,
    lehnen einen Pfad in einem Ordner `_meta` in jeder Schreibweise ab (`400`): für sich allein ginge eine Einstellung
    des Zugriffs einem Ordner verloren, der bleibt, oder käme auf einen anderen.
  * **Geprüft** wie eine Seite: Veröffentlichen prüft die Werte gegen ihre Felder (Schlagwörter müssen eine Liste kurzer
    Texte sein), und Verweise darin zählen für die Linkprüfung. Wie alles in `_`-Pfaden werden sie nie ausgeliefert, und
    die Inhalte-Ansicht und die Ordnerlisten zeigen sie nicht; die Änderungsübersicht nennt sie nach ihrer Datei, mit
    dem Chip „Metadaten“.
  * **API** (Rolle `editor`, Pfade site-relativ wie in der Medienliste): `GET /_camus/api/sites/{site}/meta/{pfad…}` →
    `{"path", "folder", "meta", "version"}`; `PUT` an dieselbe Adresse mit `{"meta", "version"}` schreibt sie als Ganzes
    (getrimmt, Schlagwörter ohne Dopplungen, die sich nur in Groß-/Kleinschreibung unterscheiden; bleibt nichts,
    verschwindet die Datei; eine andere Version antwortet mit 409 und dem aktuellen Stand).
    `GET /_camus/api/sites/{site}/tags` listet alle Schlagwörter der Seiten, Dateien und Ordner der Site
    (`[{"tag", "pages", "files", "folders"}]`; Schreibweisen, die sich nur in Groß-/Kleinschreibung unterscheiden, sind
    ein Schlagwort, geschrieben wie am häufigsten verwendet); `POST` an dieselbe Adresse mit
    `{"paths", "add", "remove"}` ändert die Schlagwörter von bis zu 2.000 Dateien und Ordnern auf einmal (alles wird
    vorher geprüft; lässt sich eines nicht ändern, wird keines geändert).
* **Medien beschreiben** (die erste Stufe eines schlanken DAM, siehe [DAM.de.md](DAM.de.md)). Neben den Schlagwörtern
  gibt der Kern einer Datei `alt` (eine Bildbeschreibung), `decorative` (nur Schmuck), `caption` (Bildunterschrift),
  `focus` (der Fokuspunkt, `40% 30%` von links und von oben: um ihn liegen die Zuschnitte, siehe *Bildvarianten*; die
  Angaben eines Bildes setzen ihn per Klick ins Bild oder mit den Pfeiltasten und zeigen die Zuschnitte, die er ergibt;
  Camus schlägt einen vor, gestrichelt im Bild, mit einem Klick zu übernehmen: die Mitte der Gesichter der Menschen
  darin (gefunden von pigo, einer Gesichtserkennung in reinem Go), sonst wohin das Bild den Blick zieht, nach Details,
  Farbe und Hauttönen, ohne Dienst; für eine Site, die den KI-Dienst dafür nutzt, den Punkt, den sein Modell sieht
  (siehe [*KI-Unterstützung*](AI.de.md#ki-unterstützung)); `GET …/meta/{pfad…}` liefert ihn als `suggested` (`by`:
  `camus` oder `ai`, mit dem `subject`, das das Modell nennt), und der Bildeditor geht von ihm aus, solange keiner
  gesetzt ist), `whole` (ganz zeigen: `true` passt das Bild ganz in die Seitenverhältnisse ein, die ein Template
  verlangt, und in das Bild eines geteilten Links, auf einer unscharfen Kopie seiner selbst, statt es zu beschneiden,
  für Plakate, Logos und Bilder mit Text; ein Bild im Hochformat ohne Fokuspunkt bekommt das in den Querformaten auch
  ohne; siehe `fit=contain` unter *Bildvarianten*), `credit` (Urhebervermerk, „Foto: Anna Berg“), `license` (die
  Nutzungsrechte, nur für die Redaktion) und `expires` (nutzbar bis, ein Datum). `alt`, `decorative`, `caption`, `focus`
  und `whole` gelten nur für Bilder: `kinds` beschränkt ein Feld von `files.meta` auf Arten von Dateien (`image`,
  `video`, `audio`, `document`).
  * **Was die Datei sagt:** Ein Upload liest die in der Datei eingebetteten Metadaten (IPTC-IIM und XMP in einem JPEG,
    XMP und die Textblöcke eines PNG, XMP in einem WebP) und füllt damit die leeren Felder: `alt` ← Alt Text
    (Accessibility), `caption` ← Description, `credit` ← Credit Line, sonst Creator, `license` ← Copyright Notice und
    Rights Usage Terms, `tags` ← Keywords (zu den vorhandenen dazu). Was jemand eingetragen hat, ersetzt er nie; die
    Antwort des Uploads nennt die gefüllten Felder (`imported`). `GET …/meta/{pfad…}` liefert, was eine Datei sagt, als
    `embedded`, und `POST /_camus/api/sites/{site}/embedded` mit `{"paths"}` übernimmt es für bis zu 2.000 Dateien auf
    einmal (`{"changed": {pfad: meta}}`).
  * **Auf der Website:** `Picture` nimmt die Beschreibung, die die Seite dem Bild gibt (`alt`), sonst die des Mediums;
    ein als Schmuck markiertes Medium bekommt `alt=""`, ebenso ein Bild mit der Option `decorative` (Karten und Teaser,
    in denen es den Titel daneben nur schmückt). Für eigene Templates tun `AltText ziel eigene`, `Caption ziel eigene`,
    `Credit ziel` und `MediaMeta ziel` dasselbe; `og:image:alt` und der Feed greifen ebenso auf das Medium zurück. Die
    mitgelieferten Themes zeigen Bildunterschrift und Urhebervermerk.
  * **Ablauf:** Ab dem Tag nach `expires` (in der Zeitzone der Site) verlässt eine Datei die Website von selbst, ohne
    Veröffentlichen: Templates bekommen nichts für sie (wie für eine fehlende Datei), und der Live-Server beantwortet
    sie und jede ihrer Varianten mit `410 Gone`. Eine Seite, die sie zeigt, wird nur bis dahin zwischengespeichert, und
    die Datei selbst ist nur bis dahin cachebar. Redaktions- und Audit-Server liefern sie weiter aus, und sie hält kein
    Veröffentlichen auf.
  * **Wo verwendet, was fehlt:** `GET /sites/{site}/media` liefert jede Datei mit `used_by` (die Seiten, die auf sie
    verweisen), `undescribed` (ein Bild, das eine Seite ohne eigene Beschreibung zeigt, während das Medium keine hat und
    kein Schmuck ist; eine eigene Beschreibung ist `image_alt` neben `image`, `alt` in einem Bild-Element, `<feld>_alt`
    neben `<feld>`; Einstellungen und Navigation einer Site zählen nicht), `expires_at`, `expired` und `expiring` (in
    den nächsten 30 Tagen). `GET /sites/{site}/media-notices` fasst das zusammen:
    `{"undescribed", "expired", "expiring", "files"}`.

### Die Bibliothek

Was jede Site verwenden kann, liegt in der Bibliothek (siehe [DAM.de.md](DAM.de.md), 4.2): ein Bereich des virtuellen
Dateisystems unter `/library`, ein eigener Mount (`./content/library` in der Beispielkonfiguration), veröffentlicht wie
alles andere. Sie ist aufgebaut wie das Stammverzeichnis einer Site, nur ohne Hosts und ohne Theme; `media/` hält ihre
Bilder, PDFs und Videos (das Standardziel für Uploads), und spätere Stufen legen gemeinsame Textbausteine und Daten
daneben. Ohne den Mount gibt es keine Bibliothek.
* **Verweise:** `lib:/media/logo.svg` in den Feldern und im Fließtext jeder Site; innerhalb der Bibliothek zeigt `ref:/`
  in die Bibliothek. Bild- und Linkfelder nehmen `lib:/…` ebenso an wie `ref:/…`.
* **Auslieferung:** Jede Site liefert die Mediendateien der Bibliothek unter dem reservierten Pfad `/lib/…` aus
  (`/lib/media/logo.svg`), wie `/assets/` für Theme-Dateien, mit Bildvarianten, `Picture`, der Beschreibung,
  Bildunterschrift und dem Urhebervermerk aus ihren Metadaten und ihrem Ablauf (in der Zeitzone der Site, die sie
  zeigt).
* **Über die Sites hinweg:** Link-Check, Löschschutz, „Wo verwendet?“ und die Hinweise kennen die Verweise aller Sites;
  wer eine Datei der Bibliothek verschiebt oder umbenennt, passt die `lib:`-Verweise aller Sites mit an. Verschieben
  zwischen einer Site und der Bibliothek wird abgelehnt (Kopieren geht). Keine Site kann `library` heißen.
* **API:** Die Bibliothek läuft über die Endpunkte einer Site namens `library`: `GET /_camus/api/sites/library/media`,
  `PUT …/media/{pfad…}`, `GET|PUT …/meta/{pfad…}`, `GET|POST …/tags`, `POST …/embedded`, `GET …/media-notices`,
  `GET …/folders`; `GET /_camus/api/library` beschreibt sie (404 ohne Mount). Ihre Änderungen sind eine eigene Gruppe
  (`"scope": "library"`, veröffentlicht über ihre Pfade). Die Redaktionsoberfläche zeigt ihre Dateien als
  `/_camus/preview/library/{pfad…}`.

### Bildvarianten

Rasterbilder (`jpg`, `png`, `gif`, `webp`) lassen sich in der URL verkleinern, zuschneiden und umwandeln:
`/media/foto.jpg?w=640` · `…?w=640&fmt=avif` · `…?w=640&ar=16x9` · `…?w=1280&ar=4x5&fit=contain` · `…?w=640&v=<hash>`.
Ein Release nimmt die Varianten mit, die seine Seiten zeigen (siehe *Im Release*); was ihm fehlt, entsteht beim ersten
Abruf und wird gecacht.
* **Whitelist statt freier Maße:** `w` muss in `media.variants.widths` (Standard 320, 480, 640, 800, 1024, 1280,
  1600, 1920) oder in `media.variants.thumbnail_widths` (Standard 160, für Vorschaubilder der Oberfläche) stehen,
  sonst 400. Die Vorschaubreiten dürfen angefordert werden, kommen aber **nie in ein `srcset`** und werden nie gewählt,
  wenn ein Template „ungefähr so breit“ verlangt: sonst bekäme jedes Seitenbild einen winzigen Kandidaten.
  `thumbnail_widths: []` schaltet sie ab. So lässt sich der Server nicht über Zufallsbreiten zum Rechnen und zum Füllen
  des Caches zwingen. Nie hochskalieren: ist das Original nicht breiter und das Format gleich, kommt es unverändert
  (Range, 304 wie gewohnt).
* **Format `fmt=auto|jpeg|png|webp|avif`** (Standard `auto`): JPEG bleibt JPEG (q82); **PNG/GIF-Quellen kommen als WebP,
  wenn der Browser es akzeptiert** (`Accept: image/webp`, Antwort mit `Vary: Accept`), sonst als PNG. **Ein Foto** (ein
  verlustbehaftetes Original: JPEG, verlustbehaftetes WebP) **wird zu verlustbehaftetem WebP (`webp_quality`,
  Standard 78) oder AVIF (`avif_quality`, Standard 55)**, viel kleiner als JPEG (ein Foto, 800 px breit: JPEG 183 KB,
  WebP 110 KB, AVIF 78 KB); **eine Grafik** (PNG, GIF, verlustfreies WebP: Text, Logos, Screenshots) **bleibt als WebP
  verlustfrei**, damit ihre Kanten scharf bleiben (Demo: 155 → 77 KB). `auto` macht aus einem JPEG nie etwas anderes;
  `Picture` bietet AVIF und WebP als `<source>` an, und der Browser nimmt das Beste, das er kennt. Die Encoder brauchen
  ihre Zeit (dieses Foto: WebP 0,24 s, AVIF 0,76 s), deshalb nimmt ein Release sie mit. `formats` nennt die Formate, die
  angefragt werden dürfen; ohne `avif` gibt es kein AVIF.
* **Zuschnitte `ar=16x9`:** der größte Teil des Bildes in diesem Seitenverhältnis (seine ganze Breite oder seine ganze
  Höhe), verkleinert auf `w`. Auch die Verhältnisse sind eine Whitelist, `media.variants.ratios` (Standard 16:9, 16:10,
  3:2, 4:3, 1:1; `[]` schaltet Zuschnitte ab), und die Adresse schreibt sie wie die Konfiguration (`16x10`, nicht `8x5`
  oder `16:10`), sonst 400. **Der Zuschnitt liegt um den Fokuspunkt** des Bildes (`focus` in seinen Metadaten, ohne
  einen die Mitte), so wie CSS `object-position` es tut: Der Fokuspunkt behält seinen Platz im Bild, einer ein Drittel
  von links steht auch ein Drittel von links im Zuschnitt, und so liegt er immer darin. Der Fokuspunkt ist kein
  Parameter der Adresse (niemand kann beliebige Zuschnitte rechnen lassen); er geht in den Schlüssel und das `ETag` des
  Zuschnitts ein und in sein `v=` (`v=<hash>-40-30`), sodass ein verschobener Fokuspunkt neue Adressen ergibt und kein
  Browser und kein CDN den alten Zuschnitt behält.
* **Ganz einpassen `fit=contain`** (mit `ar`): das ganze Bild im Seitenverhältnis statt eines Teils davon, in der Mitte
  und so groß es passt, auf einer Kopie seiner selbst, die den Rest füllt, vergrößert, unscharf und etwas dunkler: keine
  leeren Balken, und von einem Plakat wird nichts abgeschnitten. Der Fokuspunkt spielt keine Rolle, und die Adresse
  trägt keinen. Ein Bild, dessen Metadaten `whole: true` sagen, bekommt es in jedem Seitenverhältnis, das ein Template
  verlangt, und als Bild eines geteilten Links; die Angaben des Bildes zeigen seine Zuschnitte so, solange das Häkchen
  gesetzt ist. **Ein Bild im Hochformat ohne Fokuspunkt bekommt es in jedem Querformat** (ein Flyer in einer Zeile eines
  Programms in 3:2, 600 × 800 auf 600 × 400 beschnitten, verlöre die Hälfte seiner Höhe und mit ihr Titel und Datum):
  Ein Fokuspunkt sagt stattdessen, wo es zu beschneiden ist, wie beim Porträt eines Menschen, und in einem Hochformat
  oder einem Quadrat wird es beschnitten wie jedes Bild, weil ein Template auf einem schmalen Bildschirm ein Hochformat
  verlangt, um ihn zu füllen. Die Angaben des Bildes zeigen seine Zuschnitte so, solange es keinen Fokuspunkt hat. Die
  Feeds nehmen es für Bilder in einer Form, die Instagram ablehnt (siehe [*Feeds und soziale
  Netzwerke*](SITES.de.md#feeds-und-soziale-netzwerke)); ihre Verhältnisse 4:5 und 40:21 sind neben
  `media.variants.ratios` erlaubt, außer Zuschnitte sind abgeschaltet.
* **Korrekt statt nur klein:** EXIF-Drehung wird angewendet (Handyfotos stehen nicht auf dem Kopf; Maße und
  `width`/`height` sind die der Darstellung), Transparenz bleibt in PNG/WebP erhalten (JPEG legt sie auf Weiß),
  Metadaten wie GPS entfallen in Varianten. **Die Originale behalten ihre EXIF-Daten** und werden unverändert
  ausgeliefert. Animierte GIFs, SVG, PDF, Video, zu große oder beschädigte Bilder bekommen keine Variante: Es wird das
  Original geliefert (bzw. bei Nicht-Rasterbildern die Parameter ignoriert).
* **Caching:** Der Schlüssel enthält den Inhalts-Hash des Originals plus Breite, Format, Seitenverhältnis und Fokuspunkt
  (oder `fit=contain`), ändert sich also genau mit dem Bild; Release-Wechsel ohne Bildänderung kosten nichts. Ebenen:
  Speicher (LRU mit Byte-Budget) und optional ein Verzeichnis (`media.variants.dir`, z.B. `emptyDir` oder ein
  gemeinsames Volume; ein Janitor hält es unter `max_dir_bytes`). Gleichzeitige Anfragen derselben Variante rechnen nur
  einmal. Der `ETag` ergibt sich aus Version + Parametern: bedingte Requests (304) kosten keine Rechenzeit.
* **Im Release:** Beim Veröffentlichen rendert Camus die Seiten der Sites mit Änderungen (jede Seite einer Liste, auch
  die Feeds) und rechnet die Varianten, die ihre Bilder nennen: jede Breite des `srcset`, jedes Format des `<picture>`,
  jedes Seitenverhältnis, das die Templates verlangen, und für eine Adresse ohne Format jedes, das ein Browser bekommen
  kann. Sie liegen im Release als gewöhnliche Blobs, in einem eigenen Baum neben dem Inhalt (`variants` neben `root`),
  je Site unter `/<Site>/<Pfad des Originals>/<seine Version>/<Variante>`, etwa
  `/blog/sites/blog/media/team.jpg/3fa2c1d0e9b8a7f6/w640-16x9-40-30.avif`, auch die des HTML der Seiten in jedem Stand
  (siehe *Das HTML der Seiten*). Eine Site ohne Änderungen behält die Varianten des Releases davor; die anderen
  übernehmen, was es hat, sodass nur neue Bilder umgerechnet werden. Live- und Audit-Server liefern sie von dort aus:
  Auf einem Live-Server wird nichts umgerechnet, und was ein Besucher bekam, gehört zum Release. Mit
  `media.variants.release_only: true` liefern sie für eine Variante, die einem Release fehlt, das Original, statt es
  umzurechnen. Die Konfiguration der Varianten (`media.variants`) muss auf Redaktions- und Live-Servern dieselbe sein:
  Ein Release nennt die, mit der es gemacht wurde (`variant_profile`), und ein Live-Server mit einer anderen schreibt
  eine Warnung ins Log.
* **Veröffentlichen im Hintergrund:** Ein Veröffentlichen prüft den Arbeitsstand und übernimmt seinen Inhalt sofort (was
  im Weg steht, kommt gleich zurück), dann liest es die Wörter der Seiten für die Suche (siehe
  [*Suche*](SITES.de.md#suche)), rendert das HTML der Seiten (siehe *Das HTML der Seiten*) und rechnet die Varianten;
  erst danach wird das Release geschrieben und geht live. Veröffentlichen, Einreichen, Freigeben und das Neuaufbauen der
  Suche warten darauf `publish.wait` lang (Standard 5 s) und antworten sonst mit `202` und `"preparing": true`, während
  es im Hintergrund weiterläuft: `GET /_camus/api/preparations` (und `…/preparations/{id}`) sagt, was wartet, läuft und
  fertig ist (`state` waiting, preparing, done, failed; `progress` mit der Phase, erst die Wörter der Seiten für die
  Suche, dann das HTML der Seiten, Seiten, dann Bilder, und wie weit es ist), und die Oberfläche zeigt es unter
  **Änderungen**, **Freigaben** und **Suchen**. Releases werden nacheinander vorbereitet, jedes auf dem davor aufgebaut,
  damit ein zweites Veröffentlichen das erste nicht rückgängig macht; eines geht nur auf das Release live, auf dem es
  aufgebaut ist (sonst schlägt es fehl und wird neu veröffentlicht). Ein Antrag lässt sich freigeben, sobald sein
  Release vorbereitet ist. Ein Notfall geht sofort live, mit den Varianten des Live-Releases. Eine Vorbereitung bleibt
  bis zum Ende im Release-Store (`preparing/`): Die Garbage Collection behält, was sie geschrieben hat, und der
  Redaktionsserver nimmt sie nach einem Neustart wieder auf. **Kosten:** Das erste Release rechnet jede Variante, die
  seine Seiten zeigen, danach nur die neuer Bilder, und wieder alles nach einer Änderung von `media.variants` oder der
  Seitenverhältnisse, die ein Theme verlangt. Wo sich nichts geändert hat, bietet **Änderungen** **Neu veröffentlichen
  …** an: nach einem Update von Camus, damit das Release mitnimmt, was die neue Version aus demselben Inhalt macht.
  Gemessen mit den Demo-Inhalten: 1.623 Varianten von 361 Bildern, etwa 3 Minuten auf einem Apple-Laptop mit
  `concurrency: 2`; ein langsamerer Server braucht deutlich länger (ein höheres `media.variants.concurrency` auf dem
  Redaktionsserver, das Image `native` des Dockerfiles oder Replicas, die Varianten für den Leader machen, verkürzen es,
  siehe [*Replicas, die für den Leader arbeiten*](OPERATIONS.de.md#replicas-die-für-den-leader-arbeiten)).
  `publish.variants: false` schaltet es ab: Releases haben dann keine Varianten, und die Live-Server rechnen jede beim
  ersten Abruf.
* **Schutz vor Überlast:** `max_pixels` (Standard 40 MP: ein größeres Original wird nicht umgerechnet, und keine
  Variante hat mehr Pixel; eine, die mehr hätte, etwa ein Bild in einem Seitenverhältnis fern von seinem eigenen, kommt
  im selben Verhältnis kleiner), `concurrency` (Standard 2 gleichzeitige Umrechnungen). Der Skalierer ist streamend
  (Catmull-Rom, bildgleich zu `golang.org/x/image` mit mittlerer Abweichung 0,15/255): Speicher richtet sich nach dem
  Ergebnis, nicht nach dem Original. Gemessen mit einem 12-MP-Foto (3,9 MB): 640 px in ~0,5 s (danach 0,4 ms aus dem
  Cache), Varianten 5 KB (320 px) bis 205 KB (1600 px); Spitze 90 MB bei 24 parallelen Anfragen.
* **Im Template:** `{{ .Env.Picture ref (dict "alt" "…" "sizes" "…" "width" 1280 "ratio" "16:9" "class" "…") }}` erzeugt
  `<picture>` mit einer AVIF- und einer WebP-`source` (nur, wo sie nützen: AVIF für Fotos, WebP für alles außer WebP)
  und `<img src srcset sizes width height loading decoding>`. Mit `ratio` ist jede davon ein Zuschnitt in diesem
  Seitenverhältnis, `width`/`height` eingeschlossen; ein nicht erlaubtes Verhältnis oder eines, das das Bild schon hat,
  lässt es ganz. Mit `ratio_narrow` bekommen schmale Bildschirme einen anderen Zuschnitt (Art Direction: quadratisch auf
  dem Handy, breit am Schreibtisch), als `<source media="(max-width: 40rem)">` mit ihrer Größe vor den anderen; die
  Option `narrow` setzt eine andere Media Query. Ein Bild mit Fokuspunkt bekommt ihn als `object-position`, damit auch
  ein Zuschnitt per CSS (`object-fit: cover`) ihn im Blick behält. Mit `"placeholder" true` hat ein Bild, das nichts
  durchlässt, seinen Platzhalter als Hintergrund, solange es lädt, seine Durchschnittsfarbe und eine Kopie, 12 px breit
  (siehe *Ein Platzhalter, solange es lädt* in [DAM.de.md](DAM.de.md)); `Placeholder ref` gibt ihn (`.Color`, `.Image`,
  eine Datenadresse, `.Opaque`) einer Vorlage, die ihr eigenes Markup schreibt. Bausteine: `ImageURL ref breite
  [verhältnis]`, `SrcSet ref format [verhältnis]`, `ImageSize ref [verhältnis]`, `FocusPosition ref` (`40% 30%`). Die
  mitgelieferten Themes schneiden ihre Karten und die Bilder der Gruppen zu (Aurora 16:9 und 4:3, Stage 16:10, 16:9, 4:3
  und 1:1). Fehlt die Datei oder ist es kein Rasterbild, entsteht nichts bzw. ein schlichtes `<img>`.

## Content-Elemente und mitgelieferte Themes

### Content-Elemente

Eine Seite muss nicht ein einziger Textblock sein: Sie lässt sich aus **Elementen** bauen, den Bausteinen, die ein
Redakteur auf eine Seite setzt, umordnet und einstellt: ein Textblock, ein Bild, eine Liste von Beiträgen oder Events
(mit Ordner und Anzahl) oder ein Container, der andere Elemente in Spalten anordnet. Eine Seite hält sie als Liste in
`fields.elements`:

```yaml
fields:
  elements:
    - {type: text, body: "## Willkommen\n\nEin Absatz."}
    - {type: article-list, title: Neues, source: /posts, limit: 3, layout: cards}
    - type: columns
      layout: "2:1"                       # zwei Spalten, die erste doppelt so breit
      columns:
        - elements: [{type: text, body: "Linke Spalte"}]
        - elements: [{type: event-list, source: /events, limit: 3, layout: list}]
```

| Element | Einstellungen |
|---|---|
| `text` | `body` (die übliche Blocksyntax: Absätze, `##`, `>`, Listen, Tabellen) |
| `image` | `image` (`ref:/media/…`), `alt`, `caption`, `ratio` (ein Seitenverhältnis des Servers: das Bild darauf zugeschnitten, um seinen Fokuspunkt; leer: wie es ist), `ratio_narrow` (ein anderes auf schmalen Bildschirmen, etwa hochkant auf dem Handy) |
| `media-text` | `image`, `alt` (leer: die Beschreibung in den Medien), `body`, `side` (`left`, `right`), `share` (`third`, `half`: der Breite), `ratio` (leer: wie es ist). Eine Reihe, die umbricht: Wo für beide kein Platz ist, steht das Bild über dem Text |
| `gallery` | `title`, `images` (2–100 Verweise auf Dateien), `ratio` (der Kacheln; leer: quadratisch); ein Klick zeigt sie groß, eins nach dem anderen |
| `video` | `video` (eine Datei der Site oder die Webadresse einer Datei), `poster`, `caption`, `title` (für Screenreader) |
| `audio` | `audio` (eine Datei der Site oder die Webadresse einer Datei, am besten MP3 oder M4A), `title` (über dem Player und für Screenreader), `caption` (mit dem Nachweis aus den Medien), `transcript` (Fließtext: was gesprochen oder gesungen wird, mit einem Klick unter dem Player geöffnet, ein `<details>`). Der Browser lädt nur den Anfang, bis abgespielt wird |
| `embed` | `url` (eine Adresse von YouTube oder Vimeo, wie der Browser sie zeigt: eine Seite, ein Kurzlink, ein Short, ein Player; mit ihrer Startzeit), `title`, `poster`, `caption`, `ratio` (leer: 16:9). Bis Besucher auf den Knopf über dem Standbild klicken, wird nichts vom Dienst geladen und kein Cookie gesetzt; dann tritt sein Player an die Stelle des Knopfs, von `youtube-nocookie.com` oder mit Vimeos `dnt=1`. Eine Content-Security-Policy vor dem Server braucht dafür `frame-src https://www.youtube-nocookie.com https://player.vimeo.com` |
| `map` | `title` (auf dem Knopf und für Screenreader), `latitude`, `longitude`, `zoom` (5–19; leer: 16), `address` (neben der Karte), `ratio` (leer: 16:9). Wie bei `embed` ein Knopf, bis Besucher ihn anklicken: Erst dann tritt die Karte von OpenStreetMap mit einer Markierung am Ort an seine Stelle (die Template-Funktion `mapEmbed`); ein Link zum Ort auf openstreetmap.org geht ohne Skript. Eine Content-Security-Policy vor dem Server braucht dafür `frame-src https://www.openstreetmap.org` |
| `hero` | `image` (deckt die Bühne um seinen Fokuspunkt, sofort geladen), `title` (`h2`), `text`, `label` und `link` eines Knopfs, `height` (`low`, `medium`, `tall`). Der Text steht weiß auf einer dunklen Abschattung, die zum unteren Rand des Bildes hin zunimmt |
| `cards` | `title`, `cards` (eine Liste von bis zu 12 Einträgen mit `title`, `text`, `image`, `link`: die ganze Karte führt dorthin), `ratio` (der Bilder; leer: 3:2). Die Überschriften der Karten sind `h2`, `h3` unter dem Titel des Elements |
| `quote` | `text`, `author`, `source` (eine Rolle oder wo die Worte stehen), `image` (ein kleines rundes Porträt neben dem Namen): ein `<blockquote>` in einer `<figure>` |
| `note` | `tone` (`note`, `tip`, `important`, `warning`: je eine eigene Farbe, auf jeder Site dieselbe), `title` (leer: die Art), `body` |
| `tabs` | `title`, `body` (Fließtext: Jede Überschrift beginnt einen Teil und benennt ihn, wie bei `faq`), `look` (`tabs`: eine Tablist nach ARIA, die ein Skript einmal je Seite macht, mit den Pfeiltasten; ohne das Skript steht jeder Teil unter seiner Überschrift; `accordion`: jeder Teil ein `<details>`) |
| `faq` | `title`, `body`: Fließtext, dessen Überschriften die Fragen sind und die Blöcke darunter jeweils die Antwort (Text vor der ersten Frage steht über allen). Jede Frage ist ein `<details>`, das ein Klick ohne Skript öffnet; die Fragen mit Antwort kommen auch als schema.org-`FAQPage` in die Seite (JSON-LD, die Antworten als reiner Text) |
| `person` | `name`, `role`, `image` (ein rundes Foto), `email` und `phone` (als Links, die schreiben und wählen: `Env.MailLink`, `Env.PhoneLink`), `text`, `link` (`Env.LinkOf`). Der Name ist keine Überschrift: Die Personen einer Seite über den Vorstand stehen unter einer Überschrift der Seite |
| `stats` | `title`, `figures` (eine Liste von bis zu 8 Einträgen mit `value` und `label`): eine Beschreibungsliste, die Zahlen groß in der Akzentfarbe des Themes |
| `button` | `label`, `link` (eine Seite oder Datei der Site, eine Webadresse, `mailto:`), `look` (`filled` in der Akzentfarbe des Themes, `outline`), `center` |
| `downloads` | `title`, `files` (Verweise auf Dateien): jede mit ihrem Titel aus den Medien (sonst ihrer Bildunterschrift, sonst ihrem Namen), ihrer Art und ihrer Größe (`Env.File`) |
| `divider` | `look` (`line`, `dots`, `space`) |
| `article-list` | `title`, `source` (ein Ordner der Site; die neuesten Artikel direkt darin), `limit` (1–50), `layout` (`cards` oder `list`) |
| `event-list` | wie `article-list`, dazu `phase` (`upcoming` oder `past`) und `empty_text`; die Liste gilt genau bis zum nächsten Beginn oder Ende eines Events, wie überall |
| `page-list` | `title`, `source` (ein Ordner der Site; leer: der Ordner der Seite), `page_type` (nur Seiten dieses Typs), `sort` (`date`: die neuesten zuerst, `title`: von A bis Z, `field` und `field-desc`: nach dem Feld `sort_field`), `limit` (1–50), `layout`, `until` (ein Feld mit einem Datum: eine Seite wird bis zu diesem Tag oder Moment gelistet, danach nicht mehr; die Liste gilt, bis die nächste geht) und `empty_text` (siehe `Env.PageList`) |
| `pattern` | `pattern` (ein Verweis auf ein Muster, `ref:/_patterns/…`): seine Elemente, wie das Muster sie jetzt hat (siehe *Muster* unten). Der Dialog, der ein Element hinzufügt, bietet statt des Elements selbst die Muster an |
| `columns` | `layout` (`1:1`, `1:1:1`, `1:1:1:1`, `2:1`, `1:2`, `3:1`, `1:3`, `1:2:1`) und je Spalte eine Liste von Elementen |

* **Responsiv ohne Media Query.** Jede Spalte bekommt eine `flex-basis` im Verhältnis ihres Anteils: Wird der Container
  schmaler, rutschen die Spalten, die nicht mehr passen, unter die anderen, und auf dem Telefon stehen sie
  untereinander. Die Kern-Templates tragen das in Inline-Stilen (die Raster der Listen brechen per `auto-fill` um), es
  funktioniert also in jedem Theme, egal wie wenig CSS es mitbringt.
* **Grenzen.** Höchstens 100 Elemente je Liste, zwei bis vier Spalten, und Spalten lassen sich einmal verschachteln
  (Spalten in Spalten).
* **Anzeige.** Jedes Element außer den Feldern eines Formulars hat neben seinen eigenen Einstellungen die seiner
  Anzeige, in seinem Formular auf einem Reiter für sich (`element_display` in `core.yaml`, das die Registry jedem
  Element hinzufügt): `anchor` (Kleinbuchstaben, Ziffern und Bindestriche: die `id` des Elements, zu der ein Link mit
  `#anchor` am Ende führt; ein Formular hat seine eigene), `background` (`muted`, `accent` oder `framed`: das Attribut
  `data-el-background`, dessen Regeln mit dem geringsten Gewicht die Seite einmal bekommt, sodass ein Theme ihm mit
  eigenen Regeln ein eigenes Aussehen gibt) sowie `shown_from` und `shown_until` (Datum und Uhrzeit: außerhalb davon
  lässt die Live-Site das Element aus der Seite und ihrem JSON weg, rendert die Seite neu, wenn sich das ändert, und die
  Suche liest seinen Text nicht). Sie kommen mit `ElementAttrs`, das jede Element-Vorlage an ihr äußerstes Tag setzt;
  beim Bearbeiten zeigt ein Element mit Zeiten diese an, blass, solange es nicht angezeigt wird.
* **Listen in Elementen.** Die Karten von `cards` und die Zahlen von `stats` sind Listen von Einträgen, wie ein Feld der
  Art `list` einer Seite (siehe „Eine Liste von Einträgen“ unter [Typen mit
  Schema](#typen-mit-schema-felder-später-ergänzen)): jeder Eintrag mit einer `id`, die ihm der Editor gibt (der Server
  gibt einem Eintrag ohne eine, auch in den Elementen von Spalten), in der Seite mit einer eigenen Werkzeugleiste und
  einem Knopf, der einen hinzufügt, im Formular als Karten. Die Einstellungen eines Elements in der Seite lassen sie
  weg. Ihre Texte findet die Suche. Ein Skript, das die Elemente einer Art einmal je Seite brauchen (die Reiter, der
  Knopf, der eine Karte oder ein Video lädt), kommt einmal, wie viele davon eine Seite auch zeigt (`Env.Once`).
* **Muster.** Ein Muster hält Inhaltselemente, um sie wiederzuverwenden: eine Seite vom Typ `pattern` (Felder `synced`
  und `elements`) im Ordner `_patterns` der Site, der wie jeder Ordner, dessen Name mit `_` beginnt, nie als Seiten
  ausgeliefert wird, aber in jedes Release kommt. Der Redakteur legt eines mit **Als Muster speichern** an einem Element
  an, im Formular oder in der Seite, und ändert es im Formular wie jede Seite; der Dialog, der ein Element hinzufügt,
  bietet die Muster der Site unter einer eigenen Überschrift nach den Elementen an. Ein synchronisiertes Muster
  (`synced: true`, die Vorgabe) kommt als Element `pattern` in eine Seite, das seine Elemente zeigt, wie das Muster sie
  hat (`Env.Pattern`): in der Sprache der Seite (die Übersetzung des Musters, wo es eine hat), ohne die Markierungen des
  Editors, denn geändert werden sie im Muster; beim Bearbeiten nennt eine Zeile über ihnen das Muster, und die
  Werkzeugleiste öffnet es. Seine Texte findet die Suche mit der Seite, und wird ein geändertes Muster veröffentlicht,
  wird jede Seite, die es zeigt, neu gerendert. Ein Muster, das nicht synchronisiert ist, kommt als Kopie seiner
  Elemente in eine Seite, die die Seite dann allein ändert; **Vom Muster lösen** macht aus dem Element `pattern` eine
  solche Kopie. Ein Muster unter den Elementen eines Musters zeigt nichts, und das Veröffentlichen weist eine Seite
  zurück, deren Muster es nicht gibt (ein kaputter Link).
* **Entwurf und Veröffentlichung.** Die Struktur wird immer geprüft (bekannte Typen, ein Layout mit passender
  Spaltenzahl); die Einstellungen (Pflichtfelder, Zahlenbereiche, `source` als Ordnerpfad, Auswahl) prüft das
  **Veröffentlichen**, ein noch leeres Element lässt sich also als Entwurf speichern. Verstöße werden mit Fundstelle
  gemeldet (`elements[2] (posts): "Anzahl" must be at most 50`).
* **Ordner verschieben** passt die `source` der Elemente an, die darauf zeigen, wie jeden anderen Pfadwert.
* **Für Autoren von Erweiterungen und Themes.** Eine Erweiterung beschreibt ihre Elemente in `types.yaml` unter
  `elements` (wie `types`: `title`, `description`, `fields`; die Feldarten sind die üblichen plus `directory` und
  `ratio` (ein Seitenverhältnis, gewählt aus denen des Servers), und `min`/`max` für Zahlen) und rendert jedes mit einem
  Template `templates/element-<typ>.gohtml`; ein Theme kann für jedes Element ein eigenes Template mitbringen. Die
  Kernelemente sind in `internal/schema/core.yaml` definiert und ihre Templates liegen im eingebauten Theme, jedes Theme
  hat sie also; eine Erweiterung kann einem Element optionale Einstellungen ergänzen, ein neuer Name fügt eines hinzu.
  Ein Template bekommt `.Element` (seine Einstellungen), `.Path`, `.Env`, `.Settings`, `.Config`. Ein Seiten-Template
  rendert die Liste mit `{{.Env.Elements .Model.Fields.elements "fields.elements"}}` (`page.full` und `default.full` der
  mitgelieferten Themes tun das). Helfer an `.Env`: `Elements Liste Pfad` (rendert eine Liste; eine Spalte ruft es für
  ihre eigene erneut auf), `Columns Element` (die Spalten mit `.Weight`, `.Basis` und ihren `.Elements`),
  `RenderAny Seite "card" "teaser"` (die erste Ansicht, die das Theme hat), `Gallery Bilder` (Bilder, die kein Element
  sind, etwa die weiteren Bilder eines Events, so gezeigt, wie das Theme das Element `gallery` zeigt) und fürs direkte
  Bearbeiten `ElementAttrs Pfad Typ`, `ElementList Pfad` und `ListItem Pfad Index` (ein Eintrag einer Verweisliste)
  (Markierungen, die nur beim Bearbeiten erscheinen, wie bei `Env.Field`).
* **Kategorien.** Der Dialog, der ein Element hinzufügt, im Formular und in der Seite (`js/elementpicker.js`), zeigt die
  Elemente, die eine Liste aufnimmt, als Kacheln mit Titel und Beschreibung unter **Kategorien**. Der Kern definiert sie
  in `core.yaml` unter `element_categories` (`text`, `media`, `highlights`, `lists`, `forms`, `structure`, jede mit
  `name` und `label`, wie die Gruppen eines Formulars), und jedes Element nennt seine mit `category`. Eine Erweiterung
  kann unter `element_categories` in ihrer `types.yaml` eigene Kategorien mitbringen, die nach denen des Kerns in der
  Reihenfolge der Erweiterungen kommen (ein Name, den es schon gibt, ist ein Problem), und ihre Elemente in jede
  Kategorie der Site stellen; ein Element, dessen Kategorie keine der Quellen der Site definiert, ist ein Problem der
  Site, ebenso eine `category` an einem Typ. Elemente ohne Kategorie stehen unter **Weitere Elemente** nach den
  Kategorien, die Muster der Site zuletzt unter **Muster**. Die Suche darüber behält die Kacheln, die jedes ihrer Wörter
  in Titel, Beschreibung, Name oder Kategorie enthalten, ohne Rücksicht auf Groß- und Kleinschreibung und Akzente; die
  Pfeiltasten gehen von Kachel zu Kachel (nach oben und unten in die Reihe darüber oder darunter), Enter fügt ein
  Element hinzu, Escape schließt den Dialog.
* **Bearbeiten im Formular.** Unter **Inhaltselemente** (für Seiten vom Typ `page` und jede Seite, die schon Elemente
  hat): **+ Element** zum Hinzufügen am Ende und ein dezentes **+** vor jedem Element zum Einfügen dazwischen (auch vor
  dem ersten), beide über den Dialog der Kategorien, eine Karte je Element mit seinen Einstellungen, ein Griff und
  Pfeile zum Verschieben, ein Löschknopf und für Spalten je eine Liste pro Spalte. Der Griff arbeitet wie in der Seite:
  Eine Karte, an ihm gezogen, landet vor oder hinter einer anderen, in einer anderen Spalte (auch einer leeren, oder auf
  ihrem Kopf) oder aus den Spalten heraus, eine Linie zeigt, wo; angeklickt gibt er die Karte den Pfeiltasten (nach oben
  und unten, nach links und rechts in die Spalte daneben), markiert mit einem Rahmen, bis Escape sie loslässt. Ein
  Wechsel der Aufteilung verliert nie Inhalt (die Elemente einer entfallenen Spalte wandern in die letzte). Das
  Ordnerfeld schlägt die Ordner der Site vor, die Seiten enthalten. Ein Elementtyp, den das Theme nicht kennt, bleibt
  unverändert erhalten.
* **Bearbeiten in der Seite.** Jedes Element zeigt beim Darüberfahren eine kleine Leiste: einen **Griff**, um es
  woandershin zu ziehen, danach ein weiteres einfügen, **Einstellungen** (ein Formular aus der Definition; ein Bild
  wählt man mit demselben Auswahldialog wie die Bilder in der Seite), nach oben/unten, löschen. Am Griff gezogen, landet
  ein Element vor oder hinter dem Element, auf dem man es ablegt (je nach oberer oder unterer Hälfte), am Ende einer
  Liste oder in einer anderen Spalte, auch einer leeren, und aus den Spalten heraus in der Seite; eine Linie zeigt, wo
  es landet, und wo es nicht hindarf (in sich selbst, Spalten zu tief verschachtelt), ist keine; am Fensterrand scrollt
  die Seite mit, und Escape legt es zurück. Ein Klick auf den Griff (oder Tab dorthin) gibt das Element den Pfeiltasten,
  markiert mit einem durchgezogenen Rahmen: Sie verschieben es nach oben und unten, nach links und rechts in die Spalte
  daneben, und Escape lässt es los. Das Ziehen arbeitet mit den Pointer-Events, mit der Maus und mit dem Finger, nicht
  mit dem Drag-and-Drop des Browsers. Jede Liste (die Seite, jede Spalte) endet mit **Element** (solange sie leer ist:
  **Element hinzufügen**). Ein neues Element öffnet gleich seine Einstellungen. Text in Elementen bearbeitet man an Ort
  und Stelle wie jeden anderen. Jede Änderung landet im Entwurf des Redakteurs (siehe
  [*Entwurf*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten) unter „Direkt in der Seite bearbeiten“), getippter Text
  zuerst, damit beim Neuladen nichts verloren geht; jede ist ein Schritt, den **Rückgängig** (Strg+Z) zurücknimmt und
  **Wiederholen** wieder macht. Dahinter steht `POST /_camus/api/elements` (Rolle `editor`), Body
  `{"path", "version", "list", "op", "draft", …}` (ohne `"draft": true` ändert sich die Seite selbst) mit `op` gleich
  `insert` (`index`, `element`), `remove` (`index`), `move` (`index`, `to`: seine Position danach; mit `to_list` in eine
  andere Liste, beide so benannt, wie sie vor dem Verschieben sind), `set` (`index`, `values`; `null` entfernt eine
  Einstellung) und für Muster `insert` mit `elements` (eine Liste, statt `element`: die Kopie eines Musters) und
  `replace` (`index`, `elements`: sie treten an die Stelle des Elements, wie wenn ein Muster gelöst wird); `list` ist
  der Feldpfad der Liste (ein Bereich, `fields.elements` oder `fields.sidebar`, oder
  `fields.elements.2.columns.0.elements`). Ersetzt wird nur der Text der Einträge, die sich ändern, alles andere in der
  Datei bleibt Byte für Byte und das Ergebnis wird mit dem Original verglichen; Kommentare **innerhalb** der Elemente
  gehen verloren, und hat die Datei eine Schreibweise, die sich nicht sicher behandeln lässt, werden die Daten neu
  geschrieben und die Antwort sagt `comments_preserved: false`. Eine veraltete `version` ist ein `409`.
* **API für den Editor.** `GET /_camus/api/sites` liefert je Site die `elements` (Definitionen), ihre
  `element_categories` und die `column_layouts`;
  `GET /_camus/api/sites/{site}/folders` alle Ordner der Site, auch leere, mit der Zahl der `pages` und `media` direkt
  darin (das Ordnerfeld der Listen-Elemente bietet die mit Seiten an).
* **Mehrere Bereiche, geerbte Bereiche.** Neben `fields.elements` kann ein Typ weitere **Bereiche** haben: Jedes Feld
  der Art `elements` ist einer (etwa eine Marginalspalte: `{name: sidebar, label: Sidebar, type: elements}`), bearbeitet
  wie der eigene Bereich der Seite im Formular und in der Seite, und ein Element lässt sich von einem Bereich in einen
  anderen ziehen. Ein Bereich, der Elemente nennt (`types: [form-input, form-choice]`), nimmt nur diese auf; ein Element
  mit `named_only: true` (die Felder einer Formularseite) nur ein Bereich, der es nennt, nie `fields.elements` oder die
  Spalten. Mit `inherit: true` **erben** die Seiten darunter einen Bereich: Eine Seite zeigt, was die nächste Seite
  darüber davon zeigt (die Seite ihres Ordners, die darüber, bis zur Startseite ihrer Sprache), ohne das, was sie
  ausblendet, dann ihre eigenen Elemente. So kann die Startseite die Marginalspalte der ganzen Site tragen, und ein
  Bereich der Site kann für alles darunter etwas ergänzen oder ausblenden. Was eine Seite übernimmt, steht in ihren
  Metadaten: `inherit: {sidebar: {hide: [k3x9a1]}}` blendet Elemente aus, `inherit: {sidebar: false}` übernimmt nichts.
  Jedes Element eines solchen Bereichs hat eine `id` (4 bis 16 Kleinbuchstaben und Ziffern, die der Editor vergibt), mit
  der die Seiten darunter benennen, was sie ausblenden; das Veröffentlichen prüft sie und die Metadaten. In der Seite
  sagt ein geerbtes Element, woher es kommt, und seine Werkzeugleiste blendet es hier aus (ein ausgeblendetes bleibt
  beim Bearbeiten blass da, um es wieder einzublenden) oder führt zum Formular seiner Seite; am Ende des Bereichs steht
  **Nichts erben** / **Wieder erben**. Im Formular listet der Bereich über den eigenen Elementen, was die Seiten darüber
  weitergeben, jedes mit einem Häkchen und einem Link zu seiner Seite, dazu **Nichts erben**. Ein Template zeigt einen
  Bereich mit
  `{{$sidebar := .Env.Area "sidebar"}}{{if or $sidebar .Env.Editing}}<aside{{.Env.ElementList "fields.sidebar"}}>{{.Env.Elements $sidebar "fields.sidebar"}}</aside>{{end}}`;
  `{{if .Env.HasArea "sidebar"}}` fragt, ob der Typ der Seite den Bereich überhaupt hat
  (`{{if .Env.HasField "related"}}` dasselbe für jedes Feld). Das eingebaute Theme zeigt einen Bereich `sidebar` neben
  dem Text, wo ein Typ einen hat (beim Bearbeiten einen leeren unter dem Text, damit sich nichts verschiebt); die
  Erweiterung `demo` gibt Artikeln und Seiten der Demo-Site einen (siehe *Mitgelieferte Erweiterungen*). API:
  `POST /_camus/api/elements` mit `op` `hide` oder `show` (`id`) und `inherit` (`"inherit": false` oder `true`) auf dem
  Bereich; `GET /_camus/api/areas/{pfad}?area=sidebar` gibt dem Formular, was die Seiten darüber weitergeben (`inherit`,
  `entries` mit `id`, `element`, `hidden` und `from`).

### Mitgelieferte Themes

* `camus-default` (eingebaut): schlicht, mit Layout, vier Einstellungen. Sein Kopf zeigt die Hauptnavigation aus
  `_navigation.yaml` (mit einer Ebene darunter), seine Farben folgen der hellen oder dunklen Einstellung des Systems,
  ein Bereich `sidebar` steht neben dem Text einer Seite, deren Typ einen hat, und ein Feld `related` (Verweise auf
  Seiten) als Teaser am Ende, in der Seite bearbeitbar.
* `themes/paper`: minimales Beispiel zum Abschreiben (ein Layout, eine Ansicht für jede Seite und ihren Teaser,
  Ansichten für Events und die Übersichten von Events und Artikeln, vier Einstellungen).
* `extensions/aurora/themes/aurora`: Schaufenster für fast alles, was Themes können; es kommt mit der Erweiterung
  `aurora` (die Blog-Site der Demo nutzt es): Layout mit Partials (`partials/`), Kopf mit Navigation aus dem versteckten
  Model `_navigation.yaml` (ein Eintrag mit `children` öffnet sie als Dropdown, wie das Archiv unter „Veranstaltungen“),
  Dark Mode (Systemvorgabe oder Umschalter, Wahl bleibt im Browser), eine Ansicht des Typs `home` seiner Erweiterung mit
  Hero und neuesten Beiträgen, Karten- und Listenansicht (`card`, `teaser`; `layout: list` im Listen-Model), Artikel mit
  Cover, Tags, Lesezeit und „Weiterlesen“-Karten (das Feld `related`, das seine Erweiterung bei Artikel und Seite
  ergänzt), Fallback für unbekannte Typen, barrierefreie Navigation (`aria-current`, Skip-Link, Dropdowns mit
  `aria-expanded` und Escape), `prefers-reduced-motion`, Druckansicht, Event-Seiten und -Listen mit Teaser-Bildern,
  Kalender-Link und strukturierten Daten. Elf Einstellungen decken alle Typen ab: `site_title`, `tagline`, `footer_text`
  (text), `accent` (color), `font_pairing`, `color_scheme`, `columns` (select), `measure` (number), `hero_image` (image,
  Verweis auf eine Mediendatei), `show_hero`, `show_dates`, `show_reading_time` (boolean). Feste Werte (`default_limit`,
  `excerpt_length`) stehen unter `config`. Seitenstruktur der Demo: `index.yaml` (home), `posts/` (list + 137 Artikel
  über die Entwicklung von Camus, je mit einem SVG-Titelbild), `building-blocks.yaml` (eine Seite nur aus
  Content-Elementen), `events/` (fünfzehn Events mit Bildern), `about.yaml` (page), `media/`, `_navigation.yaml`,
  `_site.yaml`; in `de/` all das noch einmal auf Deutsch.
* `extensions/culture/themes/stage` (Stage): für ein Kulturprogramm; es kommt mit der Erweiterung `culture` (die Site
  `kulturkreis` nutzt es). Startseite mit dem nächsten Highlight von Rand zu Rand, Programm in Zeilen mit Datumskachel
  und dem Bild der Veranstaltung (in einer schmalen Liste, auf dem Telefon oder in einer Spalte neben einer
  Seitenspalte, das Datum als Zeile über dem Titel statt der Kachel) und nach Monaten (Überschriften bleiben beim
  Scrollen stehen), Archiv in kompakten Zeilen nach Jahren mit einem kleinen Bild jeder Veranstaltung, die Arbeitskreise
  als Chips über den Übersichten, jeder Arbeitskreis und seine Veranstaltungen in seiner Farbe, Veranstaltungsseiten mit
  Pfad, dem Bild und den weiteren Bildern der Veranstaltung als Diashow (eines nach dem anderen, alle sechs Sekunden,
  bis Besucher sie anhalten oder selbst blättern; ohne das Skript nebeneinander zum Wischen), Faktenkasten (Wann,
  Einlass, Wo mit Routenlink zu OpenStreetMap, Eintritt, Tickets, Kalender) und „Mehr vom Arbeitskreis“, Fußzeile aus
  dem versteckten Model `_footer.yaml` (eine Navigation: Einträge mit `children` werden Spalten, die übrigen Links
  unten), Menü als Knopf auf dem Telefon, Druckansicht. Hell und dunkel: die Einstellung `color_scheme` bestimmt, wie
  die Seite startet (`auto` folgt dem System), ein Umschalter im Kopf (`scheme_toggle`) lässt Besucher wählen, und der
  Browser merkt sich die Wahl. Im hellen Schema steht das Highlight neben seinem Bild auf der hellen Farbe des
  Arbeitskreises und die Fußzeile ist hell; im dunklen füllt das Bild das Highlight. Systemschriften, nichts wird von
  fremden Servern geladen. Einstellungen: `site_title`, `tagline`, `logo` und `logo_dark` (eine helle Fassung für das
  dunkle Schema), `favicon`, `accent`, `color_scheme`, `scheme_toggle`, `ticket_url` und `ticket_label` (Knopf im Kopf),
  `footer_text`, `social_url`, `social_label`. Eine Liste mit dem Häkchen „Ohne Bilder“ (ein Feld der Erweiterung) zeigt
  ihre Veranstaltungen als Textzeilen, in den Ansichten `row-text` und `teaser-text`: Eine Zeile sieht die Liste nicht,
  in der sie steht, also wählt die Liste ihre Ansicht.
* `extensions/newspaper/themes/broadsheet` (Broadsheet): für eine Zeitung; es kommt mit der Erweiterung `newspaper` (die
  Site `rundschau` nutzt es). Ein Zeitungskopf mit dem Namen in großer Serifenschrift, darüber das heutige Datum und die
  Ausgabe (das Skript schreibt das Datum in der Sprache der Seite, so hängen die Seiten nicht vom Tag ab), und darunter
  die Ressorts aus `_navigation.yaml` als Leiste, die beim Scrollen oben bleibt und den Namen klein zeigt, sobald der
  Zeitungskopf aus dem Blick ist (auf dem Handy scrollt die Leiste seitwärts; die Kinder eines Eintrags stehen in der
  Fußzeile). Die Titelseite: die Eilmeldung in der Akzentfarbe, der Aufmacher groß, die nächsten Top-Themen und die
  neuesten Meldungen daneben in Spalten mit Linien dazwischen, die Daten von heute als „Heute, 08:15“; die Ressorts als
  Blöcke unter einer kräftigen Linie. Ein Ressort: sein neuester Artikel als Aufmacher, die anderen als Anrisse mit
  kleinem Bild, auf breiten Bildschirmen zweispaltig. Ein Artikel: Ressort und Dachzeile über der Überschrift, der
  Vorspann, die Autorenzeile mit Datum, Uhrzeit und Lesezeit, das Titelbild mit Bildunterschrift und Urheber, eine
  Initiale, Zitate als hervorgehobene Zitate, Schlagwörter, „Mehr zum Thema“ und „Mehr aus“ dem Ressort. Ansichten eines
  Artikels: `full`, `lead`, `card`, `teaser`, `headline` und `opinion`. Hell und dunkel in einem Satz Farben, nur
  Systemschriften, eine Druckansicht. Einstellungen: `site_title`, `tagline`, `edition`, `logo` (ein Schriftzug statt
  des Namens), `favicon`, `accent`, `color_scheme`, `body_font` (Serifen- oder serifenlose Schrift für den Artikeltext),
  `show_reading_time`, `footer_text`.
* `extensions/docs/themes/manual` (Manual): für eine Dokumentation; es kommt mit der Erweiterung `docs` (die Site
  `handbook` nutzt es). Eine Leiste oben mit dem Namen, einem Etikett (`label`, etwa „Docs“), der Suche und den
  Sprachen; neben jeder Seite das Inhaltsverzeichnis der Dokumentation aus `_navigation.yaml` (ein Eintrag mit
  `children` ist ein Teil, seine Kinder sind seine Seiten), mit der aktuellen Seite und ihrem Teil markiert und im
  Blick; die Seite mit Brotkrumen, Titel und Kurzbeschreibung, Text und Elementen, dem Tag ihrer letzten Änderung
  (`show_updated`) und Zurück und Weiter in der Reihenfolge der Navigation. Ihre Überschriften sind ihr Inhalt: auf
  einem breiten Bildschirm daneben, mit der gerade gelesenen markiert, sonst zum Aufklappen über dem Text. Ein Teil
  zeigt seine Seiten als Karten mit ihren Beschreibungen, die Startseite die Suche und jeden Teil mit seinen ersten
  Seiten (`part_pages` in der Konfiguration des Themes). Hinweise in vier Tönen, Code mit einem Knopf zum Kopieren,
  Tabellen, die auf dem Handy seitlich scrollen, nummerierte Schritte. Auf dem Handy öffnet ein Knopf in der Leiste das
  Inhaltsverzeichnis. Hell und dunkel in einem Satz Farben, nur Systemschriften, eine Druckansicht. Einstellungen:
  `site_title`, `label`, `logo`, `favicon`, `accent`, `color_scheme`, `show_updated`, `footer_text`.
* `extensions/conference/themes/podium` (Podium): für eine Konferenz; es kommt mit der Erweiterung `conference` (die
  Site `fachtag` nutzt es). Eine Leiste oben, die beim Scrollen stehen bleibt, mit dem Namen und den Daten, der
  Navigation, der Suche und einem Knopf (zur Anmeldung); die Startseite beginnt mit einem Band in der Akzentfarbe mit
  den Daten, dem Ort, dem Titel und dem Knopf. Das Programm: die Tracks als Legende in ihren Farben, ein Reiter je Tag
  (das Skript zeigt den heutigen oder den ersten; ohne es stehen die Tage untereinander) und für jeden Tag ein Raster
  mit einer Spalte je Raum und einer Zeile je Zeit, zu der ein Programmpunkt beginnt oder endet; was allein läuft (eine
  Keynote, eine Pause), nimmt alle Räume ein, eine Werkstatt die Zeilen zweier Vorträge, eine ganztägige Ausstellung
  steht über dem Raster. Jeder Programmpunkt ist in der Farbe seines Tracks abgesetzt, mit seinen Referenten, seinem
  Format und Niveau, markiert, solange er läuft, und blasser, wenn er vorbei ist; auf dem Handy wird das Raster zu einer
  Liste nach Zeit, jeder Programmpunkt mit seinem Raum. Ein Programmpunkt: Format, Track und Niveau über dem Titel, wann
  und wo mit dem Kalender neben der Beschreibung, Folien und Aufzeichnung, die Referenten mit ihrer Kurzvita. Ein
  Referent: das Foto groß, die Vita und die Programmpunkte; ein Track: ein Band in seiner Farbe und seine
  Programmpunkte. Hell und dunkel in einem Satz Farben, nur Systemschriften, eine Druckansicht. Einstellungen:
  `site_title`, `dates`, `venue`, `logo`, `favicon`, `accent`, `color_scheme`, `cta_label` und `cta_url` (der Knopf),
  `footer_text`.
* `extensions/civic/themes/agora` (Agora): für die Leistungen einer Stadt oder einer anderen öffentlichen Stelle; es
  kommt mit der Erweiterung `civic` (die Site `lindenhain` nutzt es). Nüchtern, kontrastreich und allein mit der
  Tastatur bedienbar: ein Link zum Überspringen bis zum Inhalt, ein Fokus, den man nicht übersieht (gelb hinter Links,
  ein gelber Ring um Bedienelemente), Ziele von mindestens 44 Pixeln, der Brotkrumenpfad, Landmarken und Überschriften
  in ihrer Ordnung, Symbole nur neben Wörtern. Eine Leiste über dem Kopf führt zu Leichter Sprache, Gebärdensprache und
  zur Telefonnummer der Stadt. Die Startseite beginnt mit der Suche der Leistungen, den häufig gesuchten Leistungen als
  Kacheln, den Lebenslagen und den Nachrichten. Das Register: ein Filter, der behält, was zu jedem eingegebenen Wort
  passt (ohne Rücksicht auf Groß- und Kleinschreibung und auf die Zeichen über den Buchstaben; die Anzahl wird gesagt,
  sobald das Tippen pausiert), die Buchstaben und jede Leistung unter ihrem Titel und ihren anderen Namen. Eine
  Leistung: die Voraussetzungen, die Unterlagen als Liste zum Abhaken, die Gebühren, die Formulare mit Art und Größe,
  daneben auf einen Blick die Dauer, die Fristen, die Dienststellen und die Ansprechpersonen. Eine Dienststelle:
  Anschrift, Kontakt und Öffnungszeiten neben ihrem Text, ihre Ansprechpersonen und Leistungen. Die Erklärung zur
  Barrierefreiheit zeigt ihren Stand der Vereinbarkeit als Kasten. Auf dem Handy öffnet ein Knopf die Navigation. Hell
  und dunkel in einem Satz Farben, die erzwungenen Farben des Systems beachtet, nur Systemschriften, eine Druckansicht.
  Einstellungen: `site_title`, `tagline`, `logo`, `favicon`, `accent`, `color_scheme`, `easy_read` und `sign_language`
  (die Seiten in Leichter Sprache und in Gebärdensprache), `phone`, `footer_text`.
* `extensions/podcast/themes/studio` (Studio): für einen Podcast; es kommt mit der Erweiterung `podcast` (die Site
  `hoerweite` nutzt es). Die Show, eine Folge und eine Stimme beginnen in einem dunklen Band wie in einem Studio, mit
  dem Cover. Die Startseite: die Show mit ihrer Moderation und wo man sie hört (der Feed zum Kopieren in eine
  Podcast-App, der sich in der Redaktion öffnet; Apple Podcasts, Spotify, YouTube), die neueste Folge mit ihrem Player,
  darunter jede Folge als Zeile, sofort abzuspielen. Eine Zeile spielt in einer Leiste am unteren Rand, die beim
  Weiterlesen bleibt, mit eigenem Suchregler, 15 Sekunden zurück und 30 vor. Eine Folge: ein eigener Player (es spielt
  immer nur einer; er merkt sich, wo man aufgehört hat, und die Geschwindigkeit, von 0,75-fach bis doppelt so schnell),
  die Kapitel zum Springen, das laufende markiert, die Shownotes, das Transkript zum Aufklappen, Gäste und Moderation
  daneben, weitere Folgen darunter. Eine Stimme: Foto, Rolle, Vita und die Folgen. Wo keine Skripte laufen, bleibt der
  Player des Browsers. Hell und dunkel in einem Satz Farben, nur Systemschriften, eine Druckansicht. Einstellungen:
  `site_title`, `tagline`, `logo`, `favicon`, `accent`, `color_scheme`, `footer_text`.

## Veröffentlichen und Releases

### Publishing

Die Redaktion arbeitet auf dem Arbeitsstand. *Publish* friert ihn als unveränderliches **Release** ein (Verzeichnisbaum
wie in Git, siehe unten). „Live“ ist nur ein Zeiger auf ein Release; jede Umstellung steht im append-only Log
(`activations.jsonl`: wer, wann, warum). Rollback = ältere Release-ID aktivieren. `checkout` holt ein Release zurück in
den Arbeitsstand. Jede Datei des Stores wird auf die Platte geschrieben (`fsync`), bevor sie ihren Namen bekommt: nach
einem Absturz ist sie vollständig oder gar nicht da. Ein Blob wird beim Lesen gegen seinen Hash geprüft (ein
beschädigter ist ein Fehler, kein falscher Inhalt) und beim nächsten Veröffentlichen desselben Inhalts neu geschrieben.
Das neue `ACTIVE` wird vor der Log-Zeile vorbereitet und bekommt erst danach seinen Namen: das Log nennt nie eine
Aktivierung, die nicht stattfand; eine von einem Absturz abgeschnittene Log-Zeile wird beim Lesen übersprungen.

### Release-Store

Jedes Verzeichnis ist ein eigenes, content-addressed *Tree*-Objekt (Einträge: Name, Datei/Verzeichnis,
Hash); das Release enthält nur den Hash des Wurzel-Trees plus Metadaten. Unveränderte Verzeichnisse haben in jedem
Release denselben Hash und werden geteilt:

```
<publish.dir>/
  blobs/ab/abcdef…     Dateiinhalte        trees/ab/abcdef…   Verzeichnisse
  releases/<id>.json   id, Autor, Zeit, root=<Tree-Hash>, variants, search, html=<Tree-Hashes>, files   (~300 Byte)
  preparing/<id>.json  die Releases in Vorbereitung (siehe „Veröffentlichen im Hintergrund“)
  activations.jsonl    Log der Live-Umstellungen                  ACTIVE   aktueller Zeiger
  approvals.jsonl      Log der Freigabeanträge und was aus ihnen wurde
```

Gemessen mit 20.000 Dateien in 400 Verzeichnissen: ein Release mit einer geänderten Datei kostet +4 Trees
(~43 KB) statt eines vollständigen Manifests (~2 MB). Live-Pods laden Trees erst beim Zugriff und halten sie
in einem Cache, der über Release-Wechsel hinweg gültig bleibt (Hash = Identität). Sehr breite Verzeichnisse
(Zehntausende Dateien direkt in einem Ordner) bleiben ein einzelner Tree und werden bei jeder Änderung darin
neu geschrieben.

Publish arbeitet im Streaming-Verfahren: Große Dateien gehen als Stream in den Store, und es liest und schreibt 16
Dateien gleichzeitig. Gemessen mit 470 MB in 2.965 Dateien: Der Heap wuchs mit den Releases in einem Verzeichnis um
höchstens 5 MB, in S3 um 21 MB, wovon der Speicher für kleine Objekte 10 MB behält (siehe `publish.cache_size`); eine
Datei zur Zeit würde 2 bis 4 MB sparen. Vorab prüft ein Linkcheck, der nur Models liest, sodass ein abgelehntes Publish
nichts schreibt.

### Was die Server prüfen

Jede Datei und jedes Verzeichnis ist nach seinem Hash benannt, und ein Server nimmt es nur mit diesem Hash: eine kleine
Datei liest er ganz, eine große (ein Video) liest er einmal ganz für jeden Stand ihrer Datei (auf einer Platte) oder
jede Version ihres Objekts (in einem Bucket), bevor er sie in Bereichen streamt. Eine im Store geänderte Datei ist ein
Fehler, kein falscher Inhalt. Ein eigenes Programm kann die Aktivierungen siegeln (`server.RegisterSealer`, siehe
`publish.Sealer`): Der Redaktionsserver lässt dann jede Aktivierung siegeln, bevor er sie schreibt, und die Live-Server,
die Ankündigungen an die Abonnenten, die Plugins und die Arbeitsbereiche nehmen ein Release, das live ging, nur mit
einem Siegel, das passt, und nie eine frühere Aktivierung als die, die sie ausliefern. Wo sie noch keine ausliefern,
etwa nach einem Start, steht die letzte Aktivierung der Historie des Release-Stores, deren Siegel passt, für sie: eine
zurückgelegte frühere behält ihr Siegel, aber die Historie hält, was nach ihr live ging, sodass ein Live-Server, der
startet, ausliefert, was die anderen ausliefern (ein Zurückrollen ist eine eigene Aktivierung, zu ihrer Zeit). Eine
abgelehnte geht einmal ins Server-Log, wird gezählt (`camus.release.checks` mit `refused`), und sie liefern weiter aus,
was sie auslieferten; hat er nichts auszuliefern, bleibt ein Live-Server nicht bereit. Auch der Redaktionsserver baut
ein neues Release nur auf dem auf, was sie ausliefern: Ist die aktive Aktivierung früher als die letzte der Historie,
deren Siegel passt, auf deren Release; passt das Siegel einer späteren nicht, veröffentlicht er nichts (`409`), bis
wieder ein Release live ist, dessen Siegel passt (**Live schalten** auf einem, das es neu siegelt); solange nie eines
passte, auf nichts. Sonst siegelte er als eigenes Release, was an ihm vorbei geschrieben wurde: den Inhalt der Sites,
die eine Veröffentlichung lässt, wie sie live sind, und das HTML, die Varianten und die Suche, die er übernimmt. Ein
Programm kann die Live-Server die Releases auch aus einem eigenen Store ausliefern lassen (`server.RegisterArchive`, mit
`Archive.Live`), wie der Audit-Server sie zeigt.

### Das HTML der Seiten

Ein Veröffentlichen rendert jede Seite einer Site, die ein Besucher ohne Anmeldung sehen darf, in ihrer vollen Ansicht
und mit jeder Seite ihrer Listen, wie der Live-Server sie schicken würde, und hält die Bytes im Release, in einem
eigenen Baum (`html` neben `root`): je Site und Seite die Versionen jeder Seite ihrer Listen unter
`/<Site>/<Pfad der Seite>/<Seite der Liste>/<von>~<bis>`, in UTC, etwa
`/blog/sites/blog/events/index.yaml/1/20261106T101500Z~20261124T190000Z` (ohne bis: für immer). Eine Seite, die sich mit
der Zeit ändert (die Termine, die sie listet, beginnen und enden, die Rechte ihrer Bilder laufen ab), wird für jeden
Stand, den sie bis zum Ende eines Horizonts annimmt, einmal gerendert, standardmäßig ein Jahr; `html_until` im Release
sagt, wie weit ihre Versionen reichen. Eine Version beginnt mit der vollen Sekunde vor ihrem Stand: lieber eine Sekunde
zu früh als zu spät, wie es der Cache hält. Die Live-Server schicken Besuchern ohne Anmeldung diese Bytes, mit den
Headern `X-Camus-HTML` (die Version) und `X-Camus-HTML-SHA256` (der Hash des Inhalts, sein Blob im Release), und den
Tags dessen, was die Renderings lasen (siehe [*Cache-Tags*](PLUGINS.de.md#cache-tags)); der Audit-Server zeigt die
Version, die zu `?at=` galt (siehe *Audit-Links*). Was ein Besucher bekam, gehört zum Release, sein Hash unter dem
Release wie der jeder Datei.

Gehalten wird eine Seite nur, wo ihr HTML allein aus dem Release und der Zeit folgt: gerendert von den Templates des
Themes (keine Weiterleitung, keine Suche, nicht die Ansicht eines Plugins), für jeden Besucher gleich (keine Seite mit
einem Formular der Besucher, keine vom Typ `account`, `subscribe` oder `form`), nicht mit der Uhrzeit (`Env.Now`, das
eine Seite jede Minute ändert), nicht mit dem, was ein Plugin antwortet (`Env.Plugin`, siehe [*Funktionen und Routen auf
den Live-Servern*](PLUGINS.de.md#funktionen-und-routen-auf-den-live-servern)), und mit höchstens 10.000 Ständen bis zum
Ende des Horizonts; ein Veröffentlichen schreibt die Seiten ins Log, von denen es keine hält. Die anderen rendern die
Live-Server für jede Anfrage, wie bisher, und jede Seite für den, der angemeldet ist; der Redaktionsserver rendert jede
Seite.

Eine Site, deren Seiten, Theme und Bibliothek sich nicht geändert haben, behält das HTML des Releases davor, wo es
gleich gerendert wurde (`html_profile`: die Version von Camus und die Einstellungen, von denen das HTML abhängt,
`media.variants`, `visitors` und `blocker.deny`): Nur ihre Seiten, deren Versionen enden, werden neu gerendert, von
dort, wo das Release davor endete, bis zum neuen Ende. Der Redaktionsserver erneuert das HTML des Live-Releases, sobald
weniger als ein Viertel des Horizonts übrig ist (er sieht jede Stunde nach): ein Release desselben Inhalts, von `camus`,
das ohne Freigabe live geht, denn was live geht, ist schon live. Ein Live-Server warnt, wo das HTML seines Releases mit
anderen Einstellungen als seinen gerendert wurde, und 30 Tage bevor es endet; nach seinem Ende rendert er die Seiten.
**Kosten:** Eine Seite wird für jeden Stand, den sie annimmt, einmal gerendert; gemessen mit den Demo-Inhalten etwa 0,9
s für die Site kulturkreis mit ihrem Programm, 0,1 s für jede der anderen. `publish.html.enabled: false` schaltet es ab:
Releases halten dann kein HTML, und die Live-Server rendern jede Seite.

```yaml
# camus.yaml (Redaktion)
publish:
  html:
    enabled: true        # Standard
    horizon_days: 365    # wie weit die Versionen reichen; Standard ein Jahr, höchstens 3650
```

### Teil-Publish

`POST /publish` akzeptiert `sites` (Namen) und/oder `paths` (Verzeichnisse oder Dateien im
virtuellen Filesystem). Das neue Release ist das *aktive Release, in dem die gewählten Pfade durch den Stand der
Redaktion ersetzt werden*; alles andere (auch unveröffentlichte Entwürfe daneben) bleibt, wie es live ist.
Fehlt ein Pfad in der Redaktion, wird er aus dem Release entfernt. Intern werden nur die Trees entlang der Pfade
neu geschrieben. Geprüft wird das Ergebnis insgesamt: Wer eine Seite löscht, auf die eine andere noch verweist,
bekommt 422 mit Report. Weitere Regeln:
* Pfad `/` oder keine Auswahl = Voll-Publish; überlappende Pfade werden zusammengefasst; Pfade mit `.`-Segmenten sind
  ungültig (400).
* Ein Teil-Publish braucht ein aktives Release als Basis; vorher ist ein Voll-Publish nötig (sonst 409), damit nicht
  versehentlich eine fast leere Site live geht.
* Nichts zu veröffentlichen (Auswahl identisch zum Live-Stand) = 409; Pfad weder in der Redaktion noch live = 404.
* Das Release merkt sich die Auswahl (`paths`) und im Aktivierungs-Log steht sie im Grund.
* Bei Ablehnung bleiben die schon geschriebenen Objekte bis zur nächsten GC liegen (beim Voll-Publish nicht).

### Vier-Augen-Freigabe

Mit `approval.required: true` geht ein Release erst live, wenn es jemand freigegeben hat, der es weder eingereicht noch
eine seiner Änderungen geschrieben hat. Ohne diese Einstellung veröffentlicht ein Publisher direkt, und ein Redakteur
ohne die Rolle `publisher` reicht trotzdem zur Freigabe ein. Freigegeben wird ein Release, nicht der Arbeitsstand:
Einreichen erzeugt das Release (wie ein Publish mit `"activate": false`), Freigeben schaltet es live. Wer freigibt,
sieht also genau das, was live geht, und niemand kann dazwischen noch etwas ändern.
* **Wer hat was geschrieben:** Jeder Schreibvorgang des Redaktionsservers im Arbeitsstand (Speichern, Hochladen,
  Verschieben, Wiederherstellen, ein Checkout …) wird vorher im **Journal** festgehalten: der Pfad, der Benutzer und der
  SHA-256 des Inhalts davor und danach. Eine Änderung, die sich nicht festhalten lässt, findet nicht statt. Das Journal
  ist ein eigener Speicher (`journal`, konfiguriert wie die Entwürfe, Standard `./data/journal`). Beim Einreichen folgt
  Camus für jede geänderte Datei der Kette der Hashes von ihrem Stand im Release zurück bis zu ihrem Live-Stand; alle
  auf dem Weg sind Autoren, und eine zurückgenommene Änderung zählt nicht. Eine Änderung, die anderswo gemachte Arbeit
  zusammenführt (eine Änderung eines Workspace, im Arbeitsstand zusammengeführt), nennt auch die, die sie gemacht haben
  (`with`), sodass sie ebenfalls als Autoren zählen. Eine außerhalb von Camus geänderte Datei (Git, die Platte, ein
  Operator) unterbricht die Kette: Der Antrag nennt sie „außerhalb von Camus geändert“, und
  `approval.external_changes: deny` lehnt so ein Einreichen ab (`422`). So eine Änderung bleibt ohne Autor, bis sie live
  ist; um die Datei trotzdem einzureichen, setzt man sie auf den Live-Stand zurück (**Zurücknehmen**) und macht die
  Änderung in Camus neu, oder man veröffentlicht sie im Notfall.
* **Aufzeichnungen, die sich nicht an Camus vorbei ändern lassen:** Das Journal und das Freigabe-Log (`approvals.jsonl`
  im Release-Speicher) sind einfache Dateien. Wo das Audit für das bürgt, was es gehört hat (siehe
  [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse)), zählt ein an Camus vorbei ins Journal geschriebener Eintrag
  nichts (er unterbricht die Kette wie eine Änderung von außen), und die Freigabe entscheidet nichts über ein
  Freigabe-Log, das nicht dem entspricht, was das Audit gehört hat: Jeder Aufruf, der es liest, wird abgewiesen (`500`,
  Code `approvals_changed`), bis es wiederhergestellt ist. Camus selbst bürgt für keins von beiden.
* **Ein Antrag je Änderung:** Eine Änderung wartet in jeweils einem Antrag. Pfade einzureichen, die ein wartender Antrag
  enthält, wird abgelehnt (`409`); mit `"replace": true` ersetzt der neue Antrag ihn stattdessen (der alte gilt als
  `replaced`) und nimmt seine Pfade mit, im jetzigen Stand des Arbeitsstands, damit nichts Wartendes verloren geht.
  Ersetzen lässt sich nur der eigene Antrag (von einem Administrator: jeder). Ein veralteter Antrag enthält nichts mehr.
  Die Änderungsübersicht markiert, was wartet: je Datei `pending` (der Antrag) und `pending_changed` (seit dem
  Einreichen geändert), je Gruppe und Bereich `pending` und `waiting` (wie viele Änderungen so warten, wie sie
  eingereicht wurden).
* **Danach ändern:** Ein Antrag enthält den eingereichten Stand. Eine seiner Dateien im Arbeitsstand zu ändern oder
  zurückzunehmen (**Zurücknehmen**), ändert ihn nicht: Wird er freigegeben, geht er so live, wie er eingereicht wurde.
  Deshalb nennt der Dialog zum **Zurücknehmen** und zum Wiederherstellen einen wartenden Antrag, der die Datei ändert,
  und bietet an, den eigenen gleich mit zurückzuziehen (nie von selbst: der Antrag kann mehr enthalten, das live gehen
  soll); der Trockenlauf von `POST /releases/{id}/restore` nennt solche Anträge in `pending`. Unter **Freigaben** nennt
  ein Antrag die Dateien, die seit dem Einreichen erneut geändert oder zurückgenommen wurden (`diverged`,
  `diverged_count`).
* **Die Regel:** Wer einen Antrag eingereicht oder an seinen Änderungen mitgeschrieben hat, gibt ihn nicht frei (`403`);
  Freigeben braucht die Rolle `publisher` oder, bei einem Antrag aus einem Workspace mit Reviewern, einer von ihnen zu
  sein, und bei einem aus einem Workspace mit Managern, aber ohne Reviewer, wo nicht überall eine Freigabe verlangt ist,
  einer seiner Manager (siehe *Workspaces*). Ablehnen braucht dasselbe und eine Begründung; zurückziehen kann, wer
  eingereicht hat (oder ein Administrator).
* **Mehrere Freigaben:** Ein eigenes Programm kann Regeln geben, welche Freigaben ein Antrag nach den Dateien braucht,
  die er ändert (`server.RegisterApprovalRules`, siehe `admin.ApprovalRules`): so viele Freigaben von Personen mit einer
  Rolle oder Gruppe (ein Administrator nur, wo er sie auch hat) oder von dem, der ohne Regeln über ihn entscheiden darf
  (`default`). Jede Freigabe folgt der Regel oben, jede Person gibt einmal frei, und jede Freigabe zählt für eine von
  ihnen: Wer zwei Rollen hat, zählt für die, die noch fehlt. Freigeben oder Ablehnen braucht eine von ihnen. Die
  Freigaben vor der letzten werden als `agreed` aufgezeichnet, mit dem, wofür jede zählt (`as`); die letzte entscheidet
  den Antrag wie sonst eine Freigabe allein (er geht live, zu seinem Zeitpunkt, oder bestätigt einen Notfall), und mit
  ihr wird der Zeitpunkt des Antrags gewählt. Wer eine von ihnen geben darf, erfährt per E-Mail von dem Antrag. In der
  API hat ein wartender Antrag `required` (jede Anforderung mit `name`, `count`, `roles`, `by`, wer sie bisher gegeben
  hat, und `yours`) und `last` (die Freigabe des Aufrufers ist die letzte, die er braucht); die Ablehnungsgründe sind
  `rules` (keine kann er geben), `agreed` (er hat schon freigegeben) und `approved_for` (wofür er freigibt, hat seine
  Freigaben); Freigeben antwortet `{"agreed": true, "waiting": [...]}`, solange welche fehlen. Die Liste sagt
  `"rules": true`, wo Regeln gesetzt sind.
* **Fristen:** Die Regeln können jeder Freigabe Fristen geben (`admin.Requirement`: `Remind`, `Deadline`, `Escalate`),
  die zählen, seit der Antrag begann: er wurde eingereicht oder im Notfall live geschaltet. Solange er auf die Freigabe
  wartet, erfährt, wer sie geben darf, noch einmal per E-Mail davon, sobald ihre Erinnerung fällig ist; ist ihre Frist
  vorbei, ist sie überfällig: Sie erfahren das, und ebenso jede Person mit einer der Rollen oder Gruppen, an die sie
  eskaliert, mit dem, wer sie geben darf. Jedes wird einmal mitgeteilt und aufgezeichnet (`reminded`, `overdue`, siehe
  *Aufzeichnung*); was fällig wurde, während der Redaktionsserver nicht lief, wird mitgeteilt, wenn er wieder läuft. Das
  braucht die E-Mails des Redaktionsservers: ohne sie erfährt niemand etwas, und nichts wird aufgezeichnet. Die
  Oberfläche zeigt, wann jede Freigabe fällig ist, und eine überfällige; in der API hat jede Anforderung `due` und
  `overdue`, und der Antrag `reminded` und `overdue` (die Anforderungen, die bisher mitgeteilt wurden).
* **E-Mails:** Wer über einen Antrag entscheiden darf, erfährt per E-Mail davon, und wer ihn eingereicht hat, erfährt,
  was daraus wurde (siehe [*E-Mails an die Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)).
* **Prüfen:** Wer entscheidet, sieht sich einen Antrag auf einer eigenen Seite an (`#/approvals/{id}` in der Oberfläche,
  der Link der E-Mails): seine Änderungen eine nach der anderen, jede so, wie sie eingereicht wurde, gegen den Stand,
  auf dem sie aufbaut; eine Seite Feld für Feld, in ihrem YAML oder nebeneinander, wie Besucher sie sehen, ein Bild
  vorher und nachher, jede andere Datei Zeile für Zeile; und die Website, wie der Antrag sie live schaltet. API:
  `GET /_camus/api/approvals/{id}` (ein Antrag, wie die Liste ihn hat) und `GET /_camus/api/releases/{id}/files/{path}`
  (eine Datei, wie ein Release sie enthält).
* **Ohne die Rolle `editor`:** Wer über Anträge entscheidet, braucht die Rolle editor nicht (`admin.API.Decides`): wer
  etwas veröffentlicht (die Rolle `publisher`, oder ein Manager einer Site mit eigenen Leuten), und wer eine Rolle oder
  Gruppe hat, die Regeln für mehrere Freigaben nennen (`admin.ApprovalRules.Roles`), etwa Compliance. Sie lesen die
  Anträge, was ein Antrag ändert (`GET /releases/{id}/changes`, `…/models/…`, `…/files/…`, `/preparations`) und seine
  Seiten, wie sein Release sie enthält (`/_camus/preview-release/…`), und sie geben frei, lehnen ab, bestätigen und
  ändern den Zeitpunkt; vom Arbeitsstand lesen sie nichts, und sonst ändern sie nichts. `GET /_camus/api/me` sagt es mit
  `decides`; die Oberfläche zeigt ihnen dann nur **Freigaben** und die Prüfseite, und die E-Mails der Anträge erreichen
  sie auch.
* **Inzwischen ging etwas anderes live:** Ein Antrag ist ein Teil-Publish seiner Pfade (die Gruppen unter
  **Änderungen**). Ist seit dem Einreichen ein anderes Release live gegangen, werden seine Pfade beim Freigeben auf
  dieses gelegt: Ihr Inhalt ist genau das Freigegebene, nur was daneben liegt, ist der neuere Stand, und das Ergebnis
  wird insgesamt geprüft wie bei einem Teil-Publish. Hat das andere Release einen seiner Pfade geändert, oder umfasst
  der Antrag alles, ist er **veraltet** und muss neu eingereicht werden. Ist das, was live ging, genau sein Inhalt (ein
  direktes Publish derselben Änderungen, ein Notfall, sein Release von Hand live geschaltet), ist er **direkt
  veröffentlicht** (`published`), mit dem Release, das live ging.
* **Notfall:** Die Rollen in `approval.emergency_roles` (Standard `[admin]`, zusammen mit der Rolle `publisher`) können
  ein Release sofort live schalten, mit Begründung: `POST /publish` mit `{"emergency": "<Grund>"}`. Aktivierung und
  Freigabe-Log sagen das, und unter **Freigaben** wartet es, bis jemand anderes es nachträglich bestätigt (nach
  derselben Regel: nicht, wer es veröffentlicht hat, keiner, der an den Änderungen mitgeschrieben hat).
* **Rollback:** Wo eine Freigabe verlangt ist, schaltet `POST /releases/{id}/activate` nur ein Release live, das schon
  live war (es war damals freigegeben, oder veröffentlicht, als noch keine Freigabe verlangt war). Jedes andere Release
  geht nur über eine Freigabe live (`403` mit dem Code `approval_required`), ebenso ein direktes Publish.
* **Aufzeichnung:** `approvals.jsonl` im Release-Store, append-only wie das Aktivierungs-Log: eine Zeile je Ereignis
  (`submitted`, `approved`, `rejected`, `withdrawn`, `replaced`, `published`, `emergency`, `confirmed`, `agreed`, und
  für Anträge mit Zeitpunkt `scheduled`, `rescheduled`, `live`, `missed`; für Fristen `reminded` und `overdue`, von
  `camus`, mit den Anforderungen in `as` und wem es mitgeteilt wurde in `to`) mit wer, wann, der Notiz, dem Zeitpunkt
  (`live_at`), beim Einreichen oder im Notfall den Autoren und, wo er mehrere Freigaben braucht, dem, wofür eine
  Freigabe zählt (`as`). Eine Aktivierung, die eine Freigabe ausgelöst hat, nennt den Antrag (`approval`) und wer
  freigegeben hat (`by`; wo er mehrere Freigaben brauchte, alle, die eine gegeben haben, in `approvers`); eine im
  Notfall trägt `"emergency": true`. Die Garbage Collection behält die Releases wartender Anträge.
* **API:** `GET /_camus/api/approvals` (die wartenden Anträge, mit dem, was der Aufrufer mit jedem darf, `may_approve`,
  `refusal` und `may_reject`, und dem Workspace, aus dem sie kommen, `workspace_title` und `reviewed`; dann die
  entschiedenen, `?limit=`, Standard 50; `reviewed`: ein Workspace hat Reviewer), `POST /_camus/api/approvals`
  (einreichen: `{"sites", "paths", "message", "live_at", "replace", "replace_held", "dry_run"}`, Rolle `editor`; der
  Trockenlauf nennt die Anträge, die er ersetzen würde, `replaces`, jeweils mit `may_replace`, `state`, `live_at` und
  `holds`), `POST /_camus/api/approvals/{id}/approve|reject|withdraw|confirm` (`{"note"}`; Freigeben auch `{"live_at"}`
  oder `{"now": true}`) und `POST /_camus/api/approvals/{id}/reschedule` (siehe *Zeitgesteuertes Veröffentlichen*).
  Einreichen und Freigeben antworten mit `202`, solange das Release vorbereitet wird (siehe *Veröffentlichen im
  Hintergrund*); bis dahin hat ein Antrag `"preparing": true` und lässt sich nicht freigeben.

### Zeitgesteuertes Veröffentlichen

Änderungen können zu einem Zeitpunkt live gehen: als Antrag mit Zeitpunkt (`live_at`, RFC 3339 mit Offset, etwa
`2026-11-02T09:00:00+01:00`; die Oberfläche nimmt ihn in der Zeitzone des Browsers). Wo keine Freigabe verlangt ist,
plant ein Publisher sie: `POST /publish` mit `"live_at"` nimmt ihren Inhalt als Release, wie Einreichen es tut, und der
Antrag wartet unter **Freigaben** als `scheduled` auf seinen Zeitpunkt, zu dem er von selbst live geht. Wo eine Freigabe
verlangt ist, werden sie mit dem Zeitpunkt eingereicht (`POST /approvals` mit `"live_at"`): vorher freigegeben, wartet
der Antrag als `scheduled`; danach freigegeben, geht er sofort live. Beim Freigeben lässt sich auch ein anderer
Zeitpunkt setzen (`"live_at"`) oder sofort live schalten (`"now": true`).
* **Bis zu seinem Zeitpunkt** hält ein Antrag fest, was er ändert: die Dateien, die er gegenüber dem Release ändert, auf
  dem er aufbaut (einer, der mehr als 1000 ändert, die gewählten Pfade), nicht die gewählten Ordner oder Sites, damit
  ihn nicht veraltet, was daneben inzwischen live geht. Nichts anderes bringt sie vorher live: Ein Publish, ein
  Einreichen und ein Notfall lassen sie aus und behalten dort den Live-Stand. Ihr Trockenlauf nennt diese Anträge
  (`diff.held`: wer, die Notiz, der Zeitpunkt und wie viele der gewählten Änderungen jeder auslässt); eine Auswahl, die
  ganz in ihnen liegt, wird abgelehnt (`409` mit dem Code `held`). Um sie trotzdem mitzunehmen, ersetzt ein Einreichen
  oder Planen den Antrag (`"replace_held": true`; den eigenen, als Administrator jeden). Die Änderungsübersicht markiert
  sie je Datei (`pending`, `live_at`, `scheduled`: er braucht keine Freigabe mehr) und zählt sie je Gruppe und Bereich
  (`scheduled`).
* **Zu seinem Zeitpunkt** schaltet der Redaktionsserver ihn live, so wie eine Freigabe: Ist inzwischen ein anderes
  Release live gegangen, werden seine Dateien auf dieses gelegt und das Ergebnis insgesamt geprüft. Hat dieses Release
  eine seiner Dateien geändert (der Antrag ist veraltet: **Freigaben** sagt das schon vorher, und das Log warnt, sobald
  es passiert), oder besteht das Ergebnis die Prüfungen nicht, verpasst er seinen Zeitpunkt (`missed`, mit dem Grund)
  und muss neu geplant werden. Ein Zeitpunkt, der verstrichen ist, während der Redaktionsserver nicht lief, wird beim
  Start nachgeholt und mit der Verspätung geloggt. Die Aktivierung sagt das: `scheduled` ist der Zeitpunkt, zu dem er
  live gehen sollte, `at` der, zu dem er es tat, und ihr Grund nennt den Zeitpunkt.
* **Vorbereitet:** Wo kein Programm die Aktivierungen siegelt (siehe [*Was die Server prüfen*](#was-die-server-prüfen)),
  tut der Redaktionsserver das schon ab einem Tag vor seinem Zeitpunkt, nicht erst zu ihm: Er legt den Antrag auf das,
  was live ist, prüft ihn und bereitet sein Release vor (HTML, Suche, Bildvarianten), und er legt es im Release-Store
  neben das aktive (`UPCOMING`), die Anträge des Tages eines auf das andere in der Reihenfolge ihrer Zeitpunkte. Die
  Live-Server schalten es zu seinem Zeitpunkt selbst live: Die erste Anfrage danach wartet auf ihr Nachschauen,
  höchstens 3 Sekunden, ob der Redaktionsserver dann läuft oder nicht, was eine Plattform braucht, die ihn anhält,
  solange ihn niemand nutzt (siehe [*Auf null skaliert*](OPERATIONS.de.md#auf-null-skaliert)). Der Redaktionsserver
  trägt es danach ein, bei seiner nächsten Runde, mit seinem Zeitpunkt als `at`; was einer Aktivierung folgt (die
  Nachricht an die Live-Server, die Ereignisse der Plugins, die Ankündigungen an die Abonnenten), geschieht dann. Die
  Prüfungen der Plugins sehen es, wenn es vorbereitet wird, nicht zu seinem Zeitpunkt. Was vorher live geht (ein
  Publish, ein Zurückrollen, ein Notfall), nimmt es weg, ebenso das Verschieben oder Zurückziehen des Antrags; die
  nächste Runde bereitet es neu vor. Einer, der nicht auf das gehen kann, was live ist, wird nicht vorbereitet und geht
  zu seinem Zeitpunkt den Weg oben.
* **Ändern:** `POST /_camus/api/approvals/{id}/reschedule` mit `{"live_at"}` verschiebt einen wartenden Antrag,
  `{"now": true}` schaltet einen geplanten sofort live (und nimmt einem wartenden den Zeitpunkt, der dann live geht,
  sobald er freigegeben ist). Der Zeitpunkt eines freigegebenen Antrags gehört zu seiner Freigabe: Ihn ändert, wer ihn
  freigeben darf; den jedes anderen, wer ihn eingereicht oder geplant hat, oder ein Administrator (`may_reschedule`,
  sonst `403`). Einen geplanten Antrag zurückzuziehen hält ihn davon ab, live zu gehen; seine Änderungen bleiben im
  Arbeitsstand.
* **Beobachten:** `camus.publish.scheduled` zählt die Anträge, deren Zeitpunkt kam (`live`, `missed`),
  `camus.publish.scheduled.delay`, wie spät sie live gingen; der Alarm `CamusScheduledPublishMissed` schlägt an, wenn
  einer seinen Zeitpunkt verpasst hat.

### Offline zu einem Zeitpunkt

Eine Seite verlässt die Live-Site zu einem Zeitpunkt von selbst, ohne Veröffentlichen. Ihre Metadaten nennen den
Zeitpunkt (`meta.offline_at`, „Offline ab“ im Editor: ein Datum mit oder ohne Uhrzeit, ohne Offset in der Zeitzone der
Site gelesen; ein Datum allein ist der Beginn seines Tages). Auch ein Ordner kann einen haben (`offline_at` in seinen
Metadaten, `_meta/_folder.yaml`; „Offline ab …“ im Ordner unter **Inhalte**): Er nimmt jede Seite und Datei darin und in
den Ordnern darunter vom Netz, als hätte jede diesen Zeitpunkt, und eine Seite oder ein Ordner darunter mit einem
früheren Zeitpunkt geht früher, ebenso eine Datei, die nur bis zu einem früheren Tag nutzbar ist (`expires`). Wie jede
Änderung gilt der Zeitpunkt, sobald er veröffentlicht ist: Eine Freigabe sieht ihn, und was wann live war, folgt weiter
allein aus dem Release und der Zeit.
* **Ab dann** beantwortet der Live-Server die Adresse der Seite in jeder Ansicht (`.json`, `.rss` …) mit `410 Gone`; ein
  Browser bekommt dazu die Nicht-gefunden-Seite der Site mit diesem Status. Die Listen (`Children`, `Articles`,
  `Events`, die Übersichten mit ihren Feeds und Kalendern), die Sitemap und die Suche lassen die Seite weg, ein Link auf
  sie behält nur seinen Text (`Env.URL` liefert keine Adresse, wie bei einer Seite, die es nicht gibt), eine
  eingebettete Ansicht von ihr ist leer (`Env.Render`), und `Env.Parent` übergeht sie. Eine Übersetzung teilt den
  Zeitpunkt mit ihrem Original und geht mit ihm, und mit den Ordnern, in denen ihr Original liegt.
* **Die Dateien** eines solchen Ordners (Bilder, PDFs, Dokumente …) antworten ab dann ebenfalls mit `410 Gone`, ein
  Browser bekommt die Nicht-gefunden-Seite, und die Varianten eines Bildes auch; die Suche lässt sie weg. Eine Seite
  anderswo, die ein Bild des Ordners zeigt, zeigt ab dann keines, und ein Link auf eine Datei des Ordners behält nur
  seinen Text (`Env.MediaURL` und `Env.File` liefern nichts, wie bei einer Datei, deren Nutzungsrechte abgelaufen sind);
  bis dahin wird auch eine solche Seite nicht länger als bis zu dem Zeitpunkt gehalten. Eine Datei hat keinen eigenen
  Zeitpunkt, vom Netz zu gehen; sie hat `expires` (siehe *Medien beschreiben*).
* **Bis dahin** hält nichts die Seite, oder eine Seite, die sie nennt, über diesen Zeitpunkt hinaus: weder der Cache der
  Live-Server noch `Cache-Control` (`max-age` endet zu dem Zeitpunkt; bei einer Datei des Ordners auch unter einer
  versionierten Adresse `?v=`, die sonst als unveränderlich gecacht wird), und das HTML, das ein Release behält, hat ab
  dann einen eigenen Zustand. Ein CDN vor den Live-Servern muss zu dem Zeitpunkt also nichts leeren, solange es sich an
  das `Cache-Control` des Ursprungs hält: bei CloudFront eine Cache-Policy mit einer minimalen TTL von 0 (oder wenigen
  Sekunden, so lange darf eine Seite länger bleiben), bei Cloudflare eine Cache-Regel, deren Edge-TTL den
  `Cache-Control`-Header nimmt. Ein CDN, das Seiten länger hält, als der Ursprung sagt, und darauf baut, bei jedem
  Release geleert zu werden, behält sie, bis seine eigene Zeit abläuft.
* **Die Redaktion** sieht die Seite weiter, in jeder Liste des Redaktionsservers; die Inhaltsansicht markiert sie
  („offline“ oder „offline ab …“; `offline_at`, `offline` und der Ordner, dessen Zeitpunkt es ist, `offline_from`, in
  `GET /_camus/api/sites/{site}/pages`), markiert einen Ordner mit eigenem Zeitpunkt (`offline` in
  `GET /_camus/api/sites/{site}/access`) und sagt über der Liste eines Ordners, ab wann seine Seiten und Dateien gehen,
  und markiert jede seiner Dateien (`offline_at` und `offline_from` in
  `GET /_camus/api/sites/{site}/access?path=…&folder=true`). Den Zeitpunkt verschieben oder entfernen und
  veröffentlichen holt sie zurück. Der Audit-Server zeigt eine Seite oder eine Datei so, wie Besucher sie zu dem
  Zeitpunkt bekamen, nach dem gefragt wird (`?at=`).
* **Die ganze Site** hat ebenfalls einen Zeitpunkt: `meta.offline_at` ihrer Einstellungen (`_site.yaml`), den ein
  Publisher mit „Offline ab …“ in der Wurzel der Site unter **Inhalte** setzt
  (`GET|PUT /_camus/api/sites/{site}/offline`, `{"offline_at": "2027-01-10T18:00" | null}`, so wie geschrieben, `""` für
  keinen; der Zeitpunkt wird geprüft, `422` für einen, der sich nicht lesen lässt). Ab dann geht jede Seite und jede
  Datei der Site, als hätte der Ordner `/` diesen Zeitpunkt (`offline_from` ist `/`), jede Adresse antwortet mit
  `410 Gone` und der Nicht-gefunden-Seite, und Sitemap und Suche nennen nichts mehr; ein Ordner oder eine Seite mit
  früherem Zeitpunkt geht früher. Die Dateien des Themes und der Bibliothek bleiben, die Nicht-gefunden-Seite behält
  also ihr Aussehen. Das ist nicht `disabled` der Site-Definition, das ein Administrator schaltet, sofort und ohne
  Veröffentlichen, und das jeden Host der Site mit einem schlichten `404` beantwortet.
* **Links darauf** sind Hinweise (`offline`, siehe [*Hinweise*](EDITORIAL.de.md#die-redaktionsoberfläche)): Eine Seite,
  die Metadaten einer Datei oder eines Ordners oder Navigation und Einstellungen der Site, die auf eine Seite oder Datei
  mit Zeitpunkt verweisen, werden mit diesem Zeitpunkt genannt, solange sie selbst länger bleiben; ist der Zeitpunkt
  gekommen, bleibt der Hinweis, bis der Verweis weg ist. So erfährt die Redaktion, bevor es passiert, dass ein Link nur
  noch seinen Text behält und ein Bild eines Ordners, der geht, auf einer Seite fehlt, die bleibt.
* **Plugins**, die den Seiten ihres Typs folgen, erfahren zu dem Zeitpunkt, dass sie zurückgezogen ist
  (`camus.page.withdrawn`, siehe [*Plugins*](HANDBOOK.de.md#plugins)), damit etwa eine Jobbörse die Stellenanzeige
  herausnimmt.
* **Was es nicht tut:** Zu dem Zeitpunkt geht kein Release live, also kommt kein `camus.release.live`, und ein
  CDN-Plugin leert nichts (stattdessen enden dort die Caching-Header, siehe oben); der Zeitpunkt einer Seite nimmt nicht
  die Dateien, die sie zeigt, kein Plugin erfährt von einer Datei, die geht; die Typen ohne die gemeinsamen Metadaten
  (Termine, Weiterleitungen, die Such-, Abo- und Kontoseiten) haben im Editor kein Feld dafür.

### Der Kalender

Was zu einem Zeitpunkt live geht und was vom Netz geht, nebeneinander nach Monaten (**Änderungen** → **Kalender**,
`calendar.js`; die Karte **Demnächst** der Startseite nennt das Nächste). `GET
/_camus/api/calendar?month=2027-01[&site=]` listet die Einträge eines Monats, `?ahead=N` (höchstens 50) die nächsten ab
jetzt, die frühesten zuerst, für die Redaktion und wer über Anträge entscheidet (`internal/admin/calendar_api.go`):

* **live:** die Anträge mit einem Zeitpunkt (`live_at`), die geplant sind, auf ihre Freigabe warten oder ihn verpasst
  haben, und die, die in dem Monat zu einem Zeitpunkt live gingen; jeder mit seinem Stand, wer ihn eingereicht hat,
  seiner Notiz, bis zu zehn seiner Pfade und ob er veraltet ist. Nur die Anträge, die der Fragende unter **Freigaben**
  sieht.
* **offline:** die Zeitpunkte, die Seiten, Ordner und Sites sich selbst setzen (`access.Index.Times`: von einer Seite
  und einer Ordnerseite gleichen Namens die ausgelieferte), aus dem Live-Release (`published: true`) und aus dem
  Arbeitsstand, wo er abweicht (`published: false`, ein Zeitpunkt, der gilt, sobald er veröffentlicht ist); jeder mit
  seiner Adresse, seiner Datei und dem Titel der Seite, der Indexseite des Ordners oder der Site. Nichts aus der
  Bibliothek und nichts aus einem Bereich, den der Fragende nicht sieht.

Jeder Eintrag hat seinen Zeitpunkt (`at`), seinen Tag und seine Uhrzeit in der Zeitzone seiner Site (`day`, `time`,
`zone`) und ob er vorbei ist. Der Kalender liest, was die Zeitsteuerung und der Index des Zugriffs schon wissen; er
behält nichts für sich. Die Termine der Sites stehen noch nicht darin (siehe [ROADMAP](ROADMAP.de.md)).

### Workspaces

Ein Workspace ist ein Teil einer Site, den eine Gruppe von Redakteuren getrennt vom Arbeitsstand ändert, wie in einem
Branch von Git: Seine Änderungen bleiben darin, für alle anderen unsichtbar, bis sie aus ihm veröffentlicht werden. Ein
Publisher legt ihn unter **Workspaces** an (`POST /_camus/api/workspaces`): einen Titel (sein `name` entsteht daraus,
wenn keiner angegeben ist: Kleinbuchstaben, Ziffern und `-`, mit `-2`, `-3` …, solange ein anderer Workspace ihn hat),
eine Site, seine `paths` (Ordner und Seiten vom Hauptverzeichnis der Site aus, `/` für die ganze), seine Mitglieder
(`users`, `groups`, `roles`: wer genannt ist, in einer der Gruppen ist oder eine der Rollen hat; siehe
[*Gruppen*](SETUP.de.md#gruppen)), seine `managers` und seine `reviewers` (je `{"users", "groups", "roles"}`, ebenso
genannt) und ob er `exclusive` ist.
* **Auf dem Live-Stand:** Ein Workspace hält nur, was er hinzugefügt, geändert oder gelöscht hat, jede Datei mit dem
  Hash des Stands, von dem er ausging; alles andere liest er aus dem Release, das live ist, und folgt so jedem
  Veröffentlichen von selbst. Er liegt in einem eigenen Speicher (`workspaces`, konfiguriert wie die Entwürfe, Standard
  `./data/workspaces`): je Workspace seine Definition (`<name>/workspace.yaml`), die Liste seiner Änderungen und ihre
  Inhalte nach Hash.
* **Darin arbeiten:** Ein Mitglied mit der Rolle `editor`, einer seiner Manager oder Reviewer oder ein Publisher wählt
  ihn in der Kopfleiste oder unter **Workspaces** (`PUT /_camus/api/workspace` mit `{"name"}`, `""` für den
  Arbeitsstand); die Wahl steht in den Benutzereinstellungen. Von da an liest und schreibt jede seiner Anfragen den
  Workspace: die Inhalte und Medien, die Vorschau und das direkte Bearbeiten, die Änderungsübersicht, Veröffentlichen
  und Einreichen zur Freigabe. Außerhalb seiner Pfade lässt sich alles lesen und nichts ändern (`403` mit dem Code
  `outside_workspace`), und ein Verschieben, das eine Seite außerhalb umschreiben oder dort eine Weiterleitung
  hinterlassen würde, wird abgelehnt. Entwürfe und das Journal (wer was geschrieben hat) gibt es je Workspace.
* **Manager:** Die Manager eines Workspace führen ihn für die Publisher. Sie ändern, wer darin arbeitet, seinen Titel
  und seine Beschreibung (`PUT /_camus/api/workspaces/{name}`; was er umfasst, wer ihn verwaltet oder prüft und ob er
  exklusiv ist, bleibt, wie es ist; `403`, Code `not_manager`, für alle anderen ohne die Rolle `publisher`;
  `GET /_camus/api/groups` gibt ihnen die Namen der Gruppen). Nur sie oder ein Publisher übernehmen seine Änderungen in
  den Arbeitsstand (`403`, Code `not_manager`). Hat er keine Reviewer, veröffentlichen sie aus ihm, auch ohne die Rolle
  `publisher` (`POST /_camus/api/publish` darin; `approval.publish` von `GET /_camus/api/me` sagt es), und entscheiden
  über das, was seine Mitglieder einreichen, außer wenn `approval.required` an ist: Dann entscheiden die Publisher wie
  überall. Ein Mitglied verwirft nur die Änderungen, die es allein geschrieben hat (`403`, Code `others_changes`;
  `may_discard` jeder Änderung sagt es); was auch andere geschrieben haben, verwirft ein Manager oder ein Publisher. Ein
  Manager braucht die Rolle `editor` und darf den Workspace betreten. Hat er auch Reviewer, entscheiden diese, was live
  geht; ein Manager übernimmt dann nur in den Arbeitsstand, wo dieser selbst eine Freigabe verlangt
  (`approval.required`), damit eine kommt, bevor die Änderungen live gehen.
* **Reviewer:** Ein Workspace mit Reviewern veröffentlicht nur durch ihre Freigabe. Was er ändert, geht nur über einen
  Antrag live (siehe *Vier-Augen-Freigabe*), auch wenn `approval.required` aus ist: Direkt oder zu einer Zeit aus ihm zu
  veröffentlichen, wird abgelehnt (`403`, Code `approval_required`; `GET /_camus/api/me` sagt es mit `approval.required`
  und `approval.reviewed`), ebenso, ein Release aus ihm von Hand live zu machen, das nie live war. Seine Anträge gibt
  einer seiner Reviewer frei, lehnt sie ab oder bestätigt sie, nicht die Publisher (`403`, Code `not_reviewer`;
  `refusal` `reviewer`), nach derselben Regel: nicht, wer eingereicht hat, nicht, wer daran mitgeschrieben hat. Ein
  Reviewer braucht die Rolle `editor`, nicht `publisher`, und darf den Workspace betreten, um ihn anzusehen. In den
  Arbeitsstand gehen seine Änderungen ebenfalls nur durch einen Reviewer, und nur solche, die er nicht selbst
  geschrieben hat (`403`, Code `own_changes`): Dort sähe sie niemand an, bevor sie live gehen. Ohne Reviewer, oder wenn
  der Workspace nicht mehr besteht, entscheiden die Publisher wie überall.
* **Exklusiv:** Solange ein exklusiver Workspace besteht, lassen sich seine Pfade im Arbeitsstand nicht ändern (`409`,
  Code `workspace_locked`), damit nichts an zwei Stellen zugleich geändert wird.
* **Veröffentlichen:** unter **Änderungen**, im Workspace, wie überall: ein Teil-Publish seiner Änderungen auf den
  Live-Stand oder ein Antrag auf Freigabe, dessen Autoren aus dem Journal des Workspace kommen. Das Release nennt den
  Workspace (`workspace`); sobald eine Änderung live ist, lässt der Workspace sie fallen. Der Arbeitsstand zieht nach:
  Wo er genau hatte, was vorher live war, übernimmt er den neuen Stand; wo er eigene Änderungen hatte, bleiben sie, und
  die Änderungsübersicht zeigt sie gegenüber dem neuen Live-Stand.
* **Konflikte:** Eine Änderung, deren Datei in einem anderen Stand live gegangen ist, seit der Workspace sie geändert
  hat, ist ein Konflikt und wird nicht veröffentlicht, solange sie einer ist (`409`, Code `workspace_conflicts`):
  behalten (`POST /_camus/api/workspaces/{name}/resolve` mit `{"path", "keep": true}`; Veröffentlichen überschreibt
  dann, was live gegangen ist), aufgegeben (`"keep": false`) oder Feld für Feld zusammengeführt.
  `GET /_camus/api/workspaces/{name}/merge?path=` schlägt das Zusammenführen vor: Was nur die Live-Fassung geändert hat,
  wird aus ihr übernommen (`taken`), ein Text, den beide in verschiedenen Zeilen geändert haben, Zeile für Zeile
  zusammengesetzt (`combined`), und jedes Feld, das beide sonst geändert haben, ist einer der `conflicts`, mit dem, was
  vorher live war, und den beiden Fassungen jetzt; ein Text aus mehr als einer Zeile kommt in seinen `passages`, die
  Zeilen, die sich zusammenführen lassen, als `text`, die, die beide verschieden geändert haben, mit ihrem `key` und den
  Zeilen jeder Seite. `POST …/merge` mit `{"path", "state" des Vorschlags, "choices": {"<Pfad>": "ours"
  | "theirs", "<key>": "ours" | "theirs" | "both"}}` (`both`: die Zeilen des Workspace, dann die live) schreibt das Ergebnis in den Workspace,
  wo es geht in der Formatierung seiner Fassung (`409`, Code `merge_stale`, wenn sich der Konflikt inzwischen geändert
  hat; `422`, Code `merge_choices`, solange ein Feld oder eine Stelle keine Wahl hat). Mappings werden Schlüssel für
  Schlüssel zusammengeführt, Inhaltselemente mit einer `id` Element für Element, andere Listen gleicher Länge Eintrag
  für Eintrag, ein Text aus mehr als einer Zeile Zeile für Zeile (diff3: zwischen Zeilen, die beide behalten haben,
  kommt, was nur eine Seite geändert hat, von ihr); jeder andere Wert und jede andere Liste ist einer. Zusammenführen
  lassen sich Seiten und Metadaten, solange beide Fassungen sie haben (sonst `422`, Code `not_mergeable`). Was live war,
  als der Workspace die Datei zuerst geändert hat, kommt aus den Releases; sind sie gelöscht, ist jedes Feld, das die
  beiden Fassungen verschieden haben, eine Wahl, und was nur eine von ihnen hat, bleibt. Wer einen Konflikt behält oder
  zusammenführt, wird neben denen, die die Änderung geschrieben haben, im Journal des Workspace vermerkt, sodass die
  Vier-Augen-Freigabe sie als Autoren dessen nennt, was über die andere Fassung live geht.
* **In den Arbeitsstand übernehmen:** Änderungen können auch ohne Veröffentlichen in den Arbeitsstand gehen
  (`POST /_camus/api/workspaces/{name}/take` mit `{"paths"}`, keine: alle; ein Mitglied mit der Rolle `editor`, wo er
  Manager oder Reviewer hat einer von ihnen, siehe oben; `may_take` des Workspace sagt es): Sie verlassen den Workspace,
  der dort wieder den Live-Stand zeigt, und werden aus dem Arbeitsstand veröffentlicht wie jede Änderung darin. Wo der
  Arbeitsstand eine Datei geändert hat, seit der Workspace es tat, wird nichts übernommen (`409`, Code
  `working_tree_changed`, mit den Dateien unter `changed`), außer mit `"overwrite": true`; die Oberfläche fragt, ob sie
  überschrieben, nur die anderen übernommen oder eine von ihnen zusammengeführt werden soll. Zusammengeführt wird wie
  bei einem Konflikt (siehe oben), mit der Fassung des Arbeitsstands statt der live: `GET …/merge?path=…&with=tree`
  schlägt es vor, `POST …/merge` mit `"with": "tree"` schreibt das Ergebnis in den Arbeitsstand, und die Änderung
  verlässt den Workspace; das Journal des Arbeitsstands vermerkt das Zusammenführen durch den, der es tut, mit denen,
  die die Fassung des Workspace geschrieben haben. Geschrieben wird durch die Prüfungen des Arbeitsstands (ein anderer
  exklusiver Workspace, wer ändern darf, wer was sieht), und das Journal des Arbeitsstands bekommt, wer jede Änderung im
  Workspace geschrieben hat, sodass die Vier-Augen-Freigabe dieselben Autoren nennt; wer überschreibt, was der
  Arbeitsstand hatte, wird dafür ebenfalls vermerkt. Das Audit erfährt von jeder wie von jedem Schreiben
  (`content.write`, `content.delete`, ohne `workspace`), durch den, der sie übernimmt, und bewahrt ihren Inhalt auf, wo
  es die der Speicherungen aufbewahrt: Der Verlauf der Seite im Arbeitsstand zeigt dann die Speicherungen, die im
  Workspace zu ihr geführt haben, und was ein Zusammenführen geschrieben hat.
* **Verwerfen und Löschen:** `POST /_camus/api/workspaces/{name}/discard` mit `{"paths"}` (keine: alle) nimmt Änderungen
  zurück. Einen Workspace zu löschen (`DELETE /_camus/api/workspaces/{name}`, Rolle `publisher`; `?dry_run=true` sagt
  nur, wie viele Änderungen er hat) verwirft seine Änderungen; was er veröffentlicht hat, bleibt live. Eine Site mit
  Workspaces lässt sich weder umbenennen noch löschen (`409`, Code `site_has_workspaces`).
* **API:** `GET /_camus/api/workspaces` (die Workspaces, in denen der Aufrufer arbeiten darf, jeder mit der Zahl seiner
  Änderungen und Konflikte, und der, in dem er arbeitet), `POST /_camus/api/workspaces` und
  `PUT|DELETE /_camus/api/workspaces/{name}` (Rolle `publisher`), `GET /_camus/api/workspaces/{name}/changes` (mit den
  Konflikten), `POST …/discard`, `POST …/resolve`, `GET|POST …/merge`, `POST …/take`, `PUT /_camus/api/workspace`.

### Änderungsübersicht

Was unterscheidet den Arbeitsstand vom Live-Stand, und was würde ein Publish ändern?
```sh
curl localhost:8080/_camus/api/changes                    # JSON; ?format=text zeigt es wie "git status"
curl 'localhost:8080/_camus/api/changes?against=<release>&limit=200'
curl localhost:8080/_camus/api/releases/<id>/changes      # was hat dieses Release gegenüber seinem Vorgänger geändert? (Audit)
curl -XPOST localhost:8080/_camus/api/publish -d '{"sites":["blog"],"dry_run":true}'   # Trockenlauf, schreibt nichts
```
* **Inhalt:** je Datei Art (`added|modified|deleted`), Typ (`model|theme|file`), Gruppe (`site:<name>`, `theme:<name>`,
  `other`) und bei Models Titel und öffentliche URL (bei Gelöschtem aus dem alten Stand). Dazu Zähler und **Gruppen mit
  fertigem `publish`-Body** für einen Teil-Publish sowie feinere `parts` (erste Ebene unter dem Site-Root). `limit`
  (Standard 1000, max. 5000) kürzt nur die Liste, nie die Zähler.
* **Vergleich über Bäume:** Der Arbeitsstand wird zu denselben Tree-Hashes verdichtet, die Publish schreiben würde;
  gleiche Hashes überspringen ganze Unterbäume. Verglichen wird also genau das, was ein Publish veröffentlichen würde
  (versteckte `.`-Dateien und leere Verzeichnisse zählen nicht). Nach einem Publish ist der Unterschied leer, nach einem
  Teil-Publish bleibt nur der Rest der Änderungen.
* **Hash-Cache:** Dateien werden gestreamt gehasht und je Pfad gemerkt, solange (Änderungszeit, Größe) gleich bleiben;
  gespeichert in `<publish.dir>/hashcache.json`, damit er Neustarts übersteht (`publish.hash_cache` nennt eine andere
  Datei; liegen die Releases in einem Bucket, gibt es ohne sie keine, und der Cache beginnt nach einem Neustart leer).
  Der Cache beschleunigt auch **Publish**: Unveränderte Nicht-Model-Dateien, deren Inhalt schon im Store liegt, werden
  nicht erneut gelesen. Dateien, die weniger als 2 s nach ihrer Änderung gehasht wurden, werden nicht als Treffer
  gewertet (wie bei Git, "racy timestamp"). **Bekannte Grenze:** Werkzeuge, die Zeitstempel erhalten (`rsync -t`,
  `cp -p`, Backup-Restore), können eine Datei durch eine gleich große mit anderem Inhalt ersetzen; das fällt dem Cache
  nicht auf. Dafür gibt es `?rescan=true` (Vergleich) bzw. `"rescan": true` (Publish), das jede Datei neu liest.
* **Trockenlauf (`dry_run`):** prüft eine Auswahl gegen "aktives Release + gewählte Pfade aus dem Arbeitsstand", also
  genau den Stand, der danach live wäre, und meldet dieselben Fehler wie ein echtes Publish (422 kaputte Verweise/Theme,
  409 nichts zu tun, 404/400 Pfade) – ohne etwas zu schreiben. Dieselbe Prüfung läuft jetzt vor jedem Teil-Publish,
  sodass abgelehnte Teil-Publishes keine Objekte mehr zurücklassen.
* **Gemessen** (3.031 Dateien, 313 MB, davon 300 MB Medien): erster Vergleich 1,06 s (alles wird gehasht), danach 0,05
  s, auch nach einem Neustart; eine geänderte Seite wird in 0,06 s samt Titel gefunden; ein zweites Publish dauert 0,46
  s statt 2,4 s. Der Trockenlauf eines Teil-Publishs braucht 1,4 s, weil die Prüfung alle Models liest.

### Garbage Collection

Mark-and-Sweep über die Wurzel-Hashes der verbleibenden Releases (geteilte Teilbäume werden nur einmal besucht) und über
die Zeiten ihrer Aktivierungen (`Activation.Times`, siehe `/sitemap.xml`). Standard: nur verwaiste Blobs/Trees (z.B. aus
abgelehnten Publishes) entfernen; Releases bleiben. Sicherheitsnetze: Objekte jünger als `grace` (Standard 1 h, muss
länger sein als der längste Publish) werden nie gelöscht, Dedup-Treffer setzen das Alter zurück, schlägt das Markieren
fehl (fehlender Tree) wird nichts gelöscht. Ebenso wenig, solange sich eine Release-Datei nicht lesen lässt (durch einen
Absturz abgeschnitten, ein Platten- oder NFS-Fehler) oder das aktive Release fehlt: seine Objekte sähen verwaist aus.
Die Fehlermeldung nennt das Release; erst reparieren oder entfernen. Optional eine Aufbewahrungsrichtlinie für Releases:
die `keep-last` neuesten und das aktive bleiben immer; darüber hinaus lassen sich nie live gewesene
(`prune-unactivated`) und/oder alte live gewesene Releases (`prune-activated`) nach Alter löschen. Für gelöschte
Releases gibt es danach weder Audit noch Rollback. Ein Rekorder der Audit-Ereignisse, der Releases als Beleg zurückhält
(`publish.Holder`), behält die, die er zurückhält; der Bericht nennt sie (`releases_held`). Aufruf per `camus gc`
(CronJob; nur das Release-Volume oder der Bucket nötig) oder `POST /_camus/api/gc` (Rolle `admin`; Standard ist Dry-Run,
gelöscht wird nur mit `"dry_run": false`).

Weil der Cache-Key die Release-ID enthält, gibt es keine Cache-Invalidierung. Fehlt ein Eintrag, rendert ihn **nur eine
Anfrage**, auch wenn viele gleichzeitig danach fragen: Die übrigen warten auf sie und senden dasselbe Ergebnis. Das
zählt vor allem bei Event-Übersichten und Archiven, die alle zum selben festen Zeitpunkt ablaufen (Beginn oder Ende
eines Events). Endet der Render mit einem Fehler, rendert jede wartende Anfrage selbst (der Fehler kann allein zur
ersten gehören, etwa wenn ihr Client weg ist). Gebündelt wird je Prozess: Mehrere Live-Replicas rendern weiterhin je
einmal.

### Broken Links

Interne Verweise stehen als `ref:/pfad` in beliebigen String-Werten (auch im Fließtext: `[Text](ref:/pfad)`); Links auf
Sprungmarken (`#name`, `ref:/pfad#name`) zählen mit und müssen ihre Sprungmarke finden (`{#name}` am Ende eines Blocks
dieser Seite). Verweise in die Bibliothek (`lib:/pfad`) werden von jeder Site aus gegen die Bibliothek geprüft.
1. *Speichern:* Models müssen parsebar sein (sonst 422).
2. *Löschen:* Models, auf die noch verwiesen wird, lassen sich nicht löschen (409 + Liste der Verweiser).
3. *Publish:* Release wird bei kaputten Verweisen abgelehnt (422 + Report); Entwürfe dürfen sie enthalten.
4. *Rendern:* `Env.URL`/`Env.Render` lassen fehlende Ziele weg statt tote Links auszugeben.

### Audit-Links

Der Audit-Server zeigt eine Seite, wie das Release ihr HTML hält (siehe *Das HTML der Seiten*), Byte für Byte, was die
Live-Site schickte, zu `?at=`, der Zeit, zu der die Seiten gezeigt werden (sonst jetzt); `?release=<id>` wählt das
Release, `?at=…` allein das, das damals live war. Ihre Links, Styles und Bilder nennen keinen Stand: Eine Anfrage ohne
einen, die eine Seite mit einem auslöste (ihr `Referer`, vom selben Host), wird an dieselbe Adresse mit dem Stand dieser
Seite geschickt, sodass man beim Navigieren in ihm bleibt. Eine Seite, deren HTML das Release nicht hält, wird zu `?at=`
gerendert, und ihre internen Links (Teaser, Home-Link, Redirects, `url` im JSON) bekommen den Stand angehängt. Der
Mechanismus ist das Interface `resource.LinkParams`; eigene Templates sollten Links über `{{ .Env.URL … }}` bzw.
`{{ .Env.Href "/pfad" }}` erzeugen, nicht hartcodiert. Die Seiten des Servers für Besucher (`/-/subscribe`,
`/-/account/`) führen zur Live-Site.

## Sicherheit

Angemeldet wird über die eingebaute Anmeldung, mit Passwort oder über Google, Keycloak und andere OpenID-Connect-Dienste
(siehe [*Anmeldung und Benutzer*](SETUP.de.md#anmeldung-und-benutzer)), über einen vorgelagerten OIDC-Gateway
(Header-Modus, nur mit ausdrücklich gesetztem `authz.user_header`; der Gateway **muss** diese Header von außen
entfernen) oder lokal über `authz.dev_user` (nur dort verwenden). `trust_forwarded_host` nur aktivieren, wenn der Proxy
auch `X-Forwarded-Host`/`-For`/`-Proto` setzt, und seine Adressen in `trusted_proxies` eintragen (IP oder CIDR, z. B.
`[10.0.0.0/8]`): die Header aller anderen Clients werden dann entfernt, bevor etwas sie liest. Ohne die Liste wird jedem
Client geglaubt (der Server warnt beim Start); das ist nur sicher, wenn nichts außer dem Proxy den Port erreicht. Die
Beispielkonfiguration hat es ausgeschaltet. Pfade mit `_`/`.`-Segmenten sind nie öffentlich.
