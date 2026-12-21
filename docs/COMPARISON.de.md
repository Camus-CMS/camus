# Camus im Vergleich

[English](COMPARISON.md) · **Deutsch**

Wer ein Content-Management-System wählt, vergleicht es mit anderen. Dieses Dokument stellt Camus neben die Arten, wie
Content-Management-Systeme üblicherweise gebaut sind, nicht neben bestimmte Produkte: Es nennt keines, denn ein Produkt
ändert sich mit jeder Version, die Arten ändern sich langsam. Es beginnt mit dem, was Camus stark macht; dann sagt es zu
jeder Frage, wie die üblichen Arten sie beantworten, wie Camus sie beantwortet und was Camus fehlt. Wer Produkte im
Blick hat, kann jedes an den Fragen am Ende messen, in [*Fragen an jedes System*](#fragen-an-jedes-system).

Camus ist jung: Version 0.1.0, alle Key-Features in einer ersten, getesteten Form (siehe
[*Request-Pipeline*](CONCEPTS.de.md#request-pipeline)); was fehlt, steht in [ROADMAP.de.md](ROADMAP.de.md).

## Was Camus stark macht

Camus ist um eine Idee gebaut: Eine Site besteht aus Dateien, und jedes Veröffentlichen macht ein Release aus allen.
Vieles von dem, was folgt, kommt daher.

* **Jedes Veröffentlichen ist ein Release.** Die ganze Site, adressiert über den Hash ihres Inhalts wie ein Commit: zwei
  Releases verglichen, die Site in einem Schritt zurückgerollt und jeder vergangene Tag wieder gezeigt, wie Besucher ihn
  sahen, mit dem Theme jener Zeit (siehe [*Veröffentlichen und Releases*](CONCEPTS.de.md#veröffentlichen-und-releases)).
  Was wann live war, beantwortet Camus, nicht ein Backup.
* **Eine Freigabe, die in einem Audit besteht.** Mit der Vier-Augen-Freigabe geht ein Release erst live, wenn jemand es
  freigegeben hat, der es weder eingereicht noch eine seiner Änderungen geschrieben hat; Camus hält fest, wer was
  geschrieben hat, und ein Audit-Log hält jede Änderung, jede Anmeldung und jedes Veröffentlichen fest (siehe
  [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)). Gemacht für Behörden, regulierte Unternehmen und alle,
  die zeigen müssen, was sie veröffentlicht haben.
* **Live-Server, hinter denen nichts steht.** Sie liefern fertige Releases aus dem Speicher aus, ohne Backend und ohne
  Datenbank; sie halten keinen Zustand, sodass beliebig viele dasselbe Release ausliefern und ein Autoscaler sie mit der
  Last hinzufügt und wegnimmt (siehe [*So viele Live-Server, wie die Last
  verlangt*](OPERATIONS.de.md#so-viele-live-server-wie-die-last-verlangt)).
* **Eine ganze Website ab Werk.** Eine Suche mit Tippfehlern, Synonymen und dem Text von PDF- und Office-Dateien, eine
  Besucherstatistik ohne Cookies, Newsletter, Formulare mit Schritten und Dateien, Veranstaltungen, an Kalender und
  Ticketing weitergegeben, Besucherkonten mit Passkeys, Podcasts, Daten für Suchmaschinen und eine Prüfung der
  Barrierefreiheit: eingebaut, zusammen getestet und mit Camus aktualisiert, ohne für jedes ein Plugin auszuwählen
  (siehe [SITES.de.md](SITES.de.md)).
* **Viele Sites und Sprachen auf einer Installation.** Sites mit eigenen Personen, wo nötig vor anderen verborgen; ein
  Ordner und ein Host pro Sprache, Fallbacks in einer eigenen Reihenfolge und Vorübersetzung per KI (siehe [*Inhalte in
  mehreren Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)).
* **Bearbeiten, wo Leser lesen.** Die Redaktion klickt in die echte Seite und tippt oder arbeitet im Formular; sie
  sieht, wer die Seite noch offen hat, und ihre Entwürfe werden Zeile für Zeile mit dem zusammengeführt, was andere
  gespeichert haben. Typen und Felder entstehen in der Redaktionsoberfläche und gehören zu Erweiterungen, sodass Inhalte
  einen Wechsel des Themes überstehen (siehe [EDITORIAL.de.md](EDITORIAL.de.md)).
* **Plugins neben dem Kern, nicht in ihm.** Ein Plugin ist ein eigenes Programm, in jeder Sprache, über HTTP/JSON, und
  bekommt nur die Rechte, die ein Administrator ihm einzeln erteilt; Erweiterungen, Themes und Sprachpakete kommen als
  signierte Pakete (siehe [PLUGINS.de.md](PLUGINS.de.md)).
* **Leicht zu betreiben.** Ein Programm in einem Container, ohne Datenbank; HTTPS über Let's Encrypt eingebaut; Docker,
  Kubernetes mit einem Helm-Chart, ein Image für AWS, jede Cloud; OpenTelemetry, Dashboards und Alarme (siehe
  [OPERATIONS.de.md](OPERATIONS.de.md)).
* **Eine offene Lizenz, offene Inhalte.** Apache-2.0 für alles, was Camus kann, ohne eine Lizenz, die Server, Sites oder
  Benutzer zählt; in einem Ordner oder einem Bucket sind die Inhalte YAML-Dateien, die sich ohne Camus lesen, kopieren
  und umziehen lassen.
* **KI zu eigenen Bedingungen.** Die KI-Unterstützung im Editor und die Hilfe-Assistentin Merope laufen mit Ollama auf
  einer eigenen Maschine, sodass die Texte im Haus bleiben, oder mit einem Dienst in der Cloud; die KI speichert nichts
  von selbst, und ein MCP-Server lässt Agenten mit den Rechten eines Kontos arbeiten (siehe [AI.de.md](AI.de.md)).
* **Barrierefrei und sparsam mit Daten.** Die Redaktionsoberfläche und die Themes sind für WCAG 2.1 AA gemacht und mit
  axe-core geprüft, und jede Seite wird im Editor geprüft; die Statistik zählt ohne Cookies, und der Schutz vor Bots
  beim Registrieren und Abonnieren lädt nichts von anderswo (siehe
  [*Barrierefreiheit*](HANDBOOK.de.md#barrierefreiheit-was-menschen-aussperrt)).

## Die üblichen Arten

Was folgt, beschreibt Arten, keine Produkte: Ein Produkt einer Art kann mehr oder weniger, als hier steht, und viele
verbinden Arten.

* **Systeme mit einer Datenbank:** Die Inhalte liegen in einer relationalen Datenbank, und die öffentliche Site rendert
  jede Seite daraus, wenn sie aufgerufen wird. Themes und Erweiterungen sind in der Sprache des Systems geschrieben und
  laufen in seinem Prozess; das redaktionelle Backend läuft auf denselben Servern wie die öffentliche Site. Viele der
  verbreiteten Systeme sind von dieser Art, und viele Hoster installieren sie auf Webspace.
* **Enterprise-Plattformen:** getrennte Instanzen für die Redaktion und für die Auslieferung, ein eigenes Repository,
  oft in Java oder .NET, mit Modulen für digitale Assets, Personalisierung, Commerce und Marketing. Sie werden per
  Vertrag lizenziert und oft von ihrem Hersteller als Dienst betrieben.
* **Headless-Systeme:** Die Inhalte sind strukturierte Daten hinter einer API, mit einer App für die Redaktion; die
  Website oder die App, die sie zeigt, ist ein eigenes Frontend, daneben gebaut und betrieben.
* **Flat-File-Systeme:** Die Inhalte liegen in Textdateien auf dem Server, ohne Datenbank; sie sind schnell installiert
  und gesichert und werden oft für kleinere Sites eingesetzt.
* **Statische Site-Generatoren:** Seiten werden vorab aus Dateien in einem Repository gebaut und als Dateien
  ausgeliefert; die Redaktion arbeitet in einem Texteditor und mit Git oder in einer Redaktions-App, die darauf
  aufsetzt.
* **Gehostete Plattformen:** Der Hersteller betreibt die Site als Dienst, sofort bereit, so weit seine Funktionen und
  Tarife reichen.

**Camus** nimmt von mehreren etwas. Die Inhalte liegen in Dateien wie bei einem Flat-File-System; jedes Veröffentlichen
macht ein Release der ganzen Site, gehalten wie ein Commit in einem Repository; ein Redaktionsserver dient der
Redaktion, und Live-Server liefern fertige Releases aus, wie es die Auslieferungsschicht einer Plattform tut; jede Seite
gibt es auch als JSON, für eigene Frontends. Es ist ein Programm in Go, in drei Modi: Redaktion, Live und Audit (siehe
[CONCEPTS.de.md](CONCEPTS.de.md)).

## Auf einen Blick

| Frage | Übliche Antworten | Camus |
|---|---|---|
| Wo die Inhalte liegen | Eine relationale Datenbank; ein Repository der Plattform; Textdateien; Dateien in einem Repository, vorab gebaut | YAML-Dateien, in einem Ordner, einem Bucket oder einer Tabelle von PostgreSQL oder SQLite |
| Live gehen | Ein Zustand in der Datenbank, den die öffentliche Site liest; eine Kopie auf Auslieferungsserver; ein Build von Dateien | Ein Release der ganzen Site, adressiert über den Hash seines Inhalts |
| Zurückgehen | Revisionen pro Seite oder Eintrag, ein Papierkorb; die ganze Site aus einem Backup | Die ganze Site in einem Schritt; jeder Tag wieder abrufbar |
| Mehrere Sites und Sprachen | Eine Site pro Installation oder viele; Sprachen eingebaut oder über Erweiterungen | Viele Sites auf einer Installation; ein Ordner und ein Host pro Sprache, mit Fallbacks |
| Freigaben | Rollen; Workflows mit eigenen Zuständen; Workspaces | Vier-Augen-Freigabe, Workspaces, Aufgaben |
| Erweiterungen | Code im Prozess des Systems; eigens lizenzierte Module; Sandboxes | Eigene Programme in jeder Sprache, über HTTP/JSON, mit Rechten, die einzeln erteilt werden |
| Was mitkommt | Ein kleiner Kern und Erweiterungen; oder eine Suite von Produkten | Suche, Statistik, Newsletter, Formulare, Veranstaltungen, Besucherkonten, eine Prüfung der Barrierefreiheit |
| API | REST, GraphQL | Jede Seite als JSON, eine Abfrage der Seiten über eine Site hinweg, ein MCP-Server |
| Betrieb | Webspace; Applikationsserver und eine Datenbank; der Dienst des Herstellers | Ein Container ohne Datenbank; Live-Server ohne Zustand |
| Lizenz | Die GPL; eigene Lizenzen; Verträge | Apache-2.0 |
| Reife | Jahre oder Jahrzehnte im Einsatz, große Märkte an Erweiterungen | Version 0.1.0 |

## Wo die Inhalte liegen und wie sie live gehen

**Üblich:** Viele Systeme halten die Inhalte in einer Datenbank, und Veröffentlichen setzt darin einen Zustand, den die
öffentliche Site beim nächsten Aufruf einer Seite liest; Enterprise-Plattformen kopieren, was veröffentlicht ist, auf
Auslieferungsserver; statische Generatoren bauen Dateien. Eine Datenbank eignet sich für große Mengen strukturierter
Daten, für Abfragen und Berichte, und viele Werkzeuge und Menschen kennen sie. Vorab gebaute Dateien sind schnell und
bieten wenig Angriffsfläche.

**Camus:** Die Inhalte sind YAML-Dateien in einem Arbeitsstand: einem Ordner, einem Bucket oder einer Tabelle von
PostgreSQL oder SQLite (der Treiber `sql`, noch nicht gegen eine Datenbank getestet). Typen geben den Dateien ein
Schema. Jedes Veröffentlichen macht ein Release der ganzen Site, adressiert über den Hash seines Inhalts wie ein Commit;
Live-Server liefern das HTML aus, das das Release hält, aus dem Speicher, ohne Datenbank (siehe [*Veröffentlichen und
Releases*](CONCEPTS.de.md#veröffentlichen-und-releases)). Der Arbeitsstand ändert sich, ohne die Site zu ändern, bis
jemand veröffentlicht. In einem Ordner oder einem Bucket lassen sich die Inhalte ohne Camus lesen, kopieren und
umziehen.

**Was Camus fehlt:** Inhalte, die eher Daten als Seiten sind, ein Katalog von Produkten oder Datensätze, die sich
minütlich ändern, gehören in ein eigenes System, und Camus hat noch keine Konnektoren zu solchen Systemen, nur Plugins,
die man schreibt. Es gibt keine Personalisierung: Jeder Besucher bekommt die Seite des Release.

## Zurückgehen und zeigen, was live war

**Üblich:** Revisionen pro Seite oder Eintrag, einzeln wiederhergestellt, ein Papierkorb für Gelöschtes, ein Protokoll,
wer was geändert hat; die ganze Site kommt aus einem Backup zurück. Manche Systeme halten Versionen mit ihren Daten und
zeigen eine Seite, wie sie an einem Tag veröffentlicht war.

**Camus:** Die ganze Site geht in einem Schritt auf ein früheres Release zurück, und zwei Releases lassen sich
vergleichen. Der Audit-Server zeigt jeden Tag, wie Besucher ihn sahen, mit dem Theme jener Zeit; ein Audit-Log hält jede
Änderung, jede Anmeldung und jedes Veröffentlichen fest (siehe [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse)).
Was gelöscht wird, liegt zuerst im Papierkorb. Da jeder Besucher die Seite des Release bekommt, ist das, was live war,
das, was das Release hält.

## Mehrere Sites und Sprachen

**Üblich:** eine Site pro Installation, mehrere über einen eigenen Modus oder viele Sites auf einer Installation mit
eigenen Personen; Sprachen eingebaut oder über Erweiterungen ergänzt, Feld für Feld oder als ein Baum von Seiten pro
Sprache, mit oder ohne Fallback, wo eine Übersetzung fehlt; manche Systeme fügen Länder oder Zielgruppen als weitere
Dimensionen hinzu.

**Camus:** viele Sites auf einer Installation, mit Personen pro Site, und Sites, die vor denen verborgen sind, die nicht
an ihnen arbeiten (siehe [*Sites*](SETUP.de.md#sites)). Ein Ordner und ein Host pro Sprache, Fallbacks von einer Sprache
auf andere in einer eigenen Reihenfolge, für die Felder einer Seite und die Seiten einer Liste, und Vorübersetzung per
KI (siehe [*Inhalte in mehreren Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)).

**Was Camus fehlt:** keine Dimensionen neben der Sprache, etwa Länder oder Zielgruppen.

## Freigaben, Workflows und Rechte

**Üblich:** Rollen mit Berechtigungen; Workflows mit eigenen Zuständen und Übergängen, in denen eine Rolle freigibt, was
einen Zustand erreicht; Workspaces, in denen Änderungen getrennt warten, bis sie veröffentlicht werden; Rechte pro
Seite, Ordner oder Eintrag, in manchen Systemen bis zum Feld.

**Camus:** Mit der Vier-Augen-Freigabe geht ein Release erst live, wenn jemand es freigegeben hat, der es weder
eingereicht noch eine seiner Änderungen geschrieben hat; Camus hält fest, wer was geschrieben hat (siehe
[*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)). Ein Workspace hält einen Teil einer Site mit seinen
Mitgliedern, Verwaltern und Prüfern, und was er geändert hat, wird Feld für Feld und Zeile für Zeile mit dem
zusammengeführt, was sich anderswo inzwischen geändert hat (siehe [*Workspaces*](CONCEPTS.de.md#workspaces)); Aufgaben,
ein Dashboard und E-Mails sagen der Redaktion, was auf sie wartet. Seiten und Ordner werden zu einer Zeit veröffentlicht
und gehen zu einer Zeit offline (siehe [*Zeitgesteuertes
Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen)). Rechte gelten pro Site, Ordner, Seite und Datei,
auch zum Lesen, mit Gruppen auch aus OpenID Connect (siehe [*Sites*](SETUP.de.md#sites)).

**Was Camus fehlt:** keine Workflows mit eigenen Stufen auf dem Weg zum Veröffentlichen, keine Rechte je Feld, keine
Organisationseinheiten.

## Bearbeiten und Inhaltsmodell

**Üblich:** ein Block-Editor oder ein Page-Builder, Formulare aus Feldern und in manchen Systemen Bearbeiten in der
Seite; Typen und Felder, festgelegt im Code, in Konfigurationsdateien oder in der Oberfläche. Wo die Typen zum Theme
gehören, kann ein Wechsel des Themes bedeuten, Inhalte umzuziehen.

**Camus:** Die Redaktion arbeitet in der echten Seite oder im Formular, mit demselben Block-Editor für Fließtext, und
macht Schritt für Schritt durch die Änderungen eines Entwurfs rückgängig; Inhaltselemente mit eigenem Anker, eigenem
Hintergrund und eigenen Zeiten, und Muster, synchron gehalten oder kopiert. Typen mit Schema gehören zu Erweiterungen,
nicht zum Theme, sodass Inhalte einen Wechsel des Themes überstehen; sie entstehen in Dateien oder in der
Redaktionsoberfläche, und Felder lassen sich später ergänzen (siehe [*Typen mit
Schema*](CONCEPTS.de.md#typen-mit-schema-felder-später-ergänzen)). Ein Typ legt sein Formular in Reitern an, mit Feldern
nebeneinander und Feldern, die nur unter einer Bedingung erscheinen (siehe [*Der Aufbau des
Formulars*](CONCEPTS.de.md#der-aufbau-des-formulars)). Camus zeigt, wer die Seite offen hat, übernimmt, was andere
gespeichert haben, und führt Entwürfe Zeile für Zeile zusammen (siehe [EDITORIAL.de.md](EDITORIAL.de.md)).

**Was Camus fehlt:** die Arten von Feldern und die Inhaltselemente einer ersten Version, ohne einen Markt weiterer.

## Was fertig eingebaut ist

**Üblich:** ein Kern mit wenigen Funktionen der Site und der Rest über Erweiterungen, jede mit eigenem Hersteller,
eigenen Updates und eigener Lizenz; oder eine Suite, in der Suche, Formulare, Statistik und Newsletter eigens
lizenzierte Produkte sind.

**Camus:** Eine Site hat ohne Erweiterungen eine Suche mit Wortformen, Tippfehlern, Phrasen, Synonymen und dem Text von
PDF- und Office-Dateien (siehe [*Suche*](SITES.de.md#suche)); eine Besucherstatistik ohne Cookies, mit Zielen (siehe
[*Besucherstatistik*](SITES.de.md#besucherstatistik)); Abos und Newsletter mit Double-Opt-in (siehe
[*E-Mail-Abos*](SITES.de.md#e-mail-abos)); Formulare mit Schritten, Bedingungen, Dateien und einer Grenze der Einträge
(siehe [*Formulare*](SITES.de.md#formulare)); Kommentare der Besucher, moderiert, von Besuchern gemeldet und vom
KI-Dienst geprüft, wo eine Site es will (siehe [*Kommentare*](SITES.de.md#kommentare)); Veranstaltungen mit
Wiederholungen und iCal, an Kalender und Ticketing weitergegeben (siehe [*Events
(Veranstaltungen)*](SITES.de.md#events-veranstaltungen)); Besucherkonten mit Passkeys und geschützte Seiten (siehe
[*Besucherkonten*](SITES.de.md#besucherkonten)); eine Prüfung der Barrierefreiheit nach WCAG 2.1 (siehe
[*Barrierefreiheit*](HANDBOOK.de.md#barrierefreiheit-was-menschen-aussperrt)); eine Sitemap, kanonische Adressen,
JSON-LD und Open Graph (siehe [*Suchmaschinen*](SITES.de.md#suchmaschinen)); Feeds und Podcasts (siehe [*Feeds und
soziale Netzwerke*](SITES.de.md#feeds-und-soziale-netzwerke)); Vorschau-Links für Menschen ohne Konto (siehe
[*Vorschau-Links*](HANDBOOK.de.md#vor-dem-veröffentlichen-zeigen-vorschau-links)); Medien mit Rechten, einem Ablaufdatum
und einem Fokuspunkt (siehe [DAM.de.md](DAM.de.md)); eine Prüfung der Verweise, die ein Release mit kaputten ablehnt
(siehe [*Broken Links*](CONCEPTS.de.md#broken-links)); und Importe aus anderen Systemen (siehe
[EDITORIAL.de.md](EDITORIAL.de.md)).

**Was Camus fehlt:** kein Shop, keine Zahlung und keine zahlenden Mitglieder, keine Konnektoren zu fremden DAMs; der
Newsletter ist für einige hundert Abonnenten gemacht; Links auf andere Sites werden nicht geprüft.

## Erweiterungen und die Sicherheit der Architektur

**Üblich:** Erweiterungen in der Sprache des Systems, in seinem Prozess und mit seinen Rechten, und das redaktionelle
Backend auf dem öffentlichen Server; bei Enterprise-Plattformen Auslieferungsserver hinter einem Filter, die jeder das
ganze System betreiben; statische Dateien auf Webservern ohne das System; in manchen Systemen eine Sandbox für
Erweiterungen.

**Camus:** Live-Server liefern nur fertige Releases aus, ohne Backend und ohne Datenbank. Themes sind Go-Templates ohne
eigene Programmlogik. Ein Plugin ist ein eigenes Programm in jeder Sprache, über HTTP/JSON, im Container, als Sidecar
oder als Dienst, mit den Rechten, die ein Administrator ihm einzeln erteilt, aus dem, was sein Manifest verlangt (siehe
[PLUGINS.de.md](PLUGINS.de.md)). Erweiterungen, Themes und Sprachpakete kommen als signierte Pakete aus einem Katalog
(siehe [CATALOG.de.md](CATALOG.de.md)). Wo sich Redaktionsserver und Live-Server eine Maschine teilen, antwortet die
Redaktionsoberfläche nur unter einem eigenen Host (siehe [*Ein Prozess*](OPERATIONS.de.md#ein-prozess)). Die Redaktion
meldet sich über OpenID Connect oder mit Konten von Camus an, mit einem zweiten Faktor und Passkeys (siehe [*Anmeldung
und Benutzer*](SETUP.de.md#anmeldung-und-benutzer)), und wiederholtes Raten von Passwörtern wird gesperrt (siehe
[*Sicherheit*](SETUP.de.md#sicherheit)).

**Was Camus fehlt:** Sein Code ist jung und hat keine Jahre im Einsatz hinter sich; ein Plugin der Art `exec` hält seine
Sandbox nur unter Linux, und an die ihm gewährten Hosts nur, wo das System die Sandbox sein Netz halten lässt (siehe
[*Die Sandbox*](PLUGINS.de.md#die-sandbox) und [*Das Netz*](PLUGINS.de.md#das-netz)).

## Headless, API und KI

**Üblich:** REST- und GraphQL-APIs für eigene Frontends; KI-Assistenten und MCP-Server als Module, Produkte oder
Abonnements.

**Camus:** jede Seite auch als JSON (eine Endung des Pfads, der Header `Accept`, `?view=`) und eine Abfrage der Seiten
über eine Site hinweg (`/-/pages.json`: nach Ordner, Typ, Schlagwort, Feld und Datum, sortiert und seitenweise).
KI-Unterstützung im Editor (Vorübersetzung, Schreiben im Formular, Beschreibungen und Fokuspunkte von Bildern) und die
Hilfe-Assistentin Merope, mit Ollama auf einer eigenen Maschine oder einem Dienst in der Cloud (siehe
[AI.de.md](AI.de.md)). Ein MCP-Server auf dem Redaktionsserver, mit dem ein Agent Seiten mit den Rechten eines Kontos
liest, ändert und veröffentlicht (siehe [*Agenten (MCP)*](API.de.md#agenten-mcp)).

**Was Camus fehlt:** kein GraphQL; Bearbeiten in der Seite nur, wo Camus die Seite selbst rendert; ein öffentlicher
MCP-Server ist noch offen.

## Betrieb, Skalierung und Hosting

**Üblich:** ein Webserver mit der Sprache des Systems und eine Datenbank, auf Webspace oft per Skript des Hosters
installiert; bei Enterprise-Plattformen Applikationsserver und Repositories oder der Dienst des Herstellers per Vertrag;
gehostete Plattformen lassen nichts zu betreiben.

**Camus:** ein Programm in einem Container, ohne Datenbank; Redaktionsserver und Live-Server auf Wunsch in einem Prozess
und auf einem Port, mit HTTPS über Let's Encrypt eingebaut. Live-Server halten keinen eigenen Zustand: In Kubernetes
fügt ein Autoscaler sie mit der Last hinzu und nimmt sie wieder weg (siehe [*So viele Live-Server, wie die Last
verlangt*](OPERATIONS.de.md#so-viele-live-server-wie-die-last-verlangt)). Die Releases liegen auf einem Volume oder in
S3, Azure Blob Storage oder Google Cloud Storage; es gibt ein Helm-Chart und ein Image für AWS (siehe [*Ein Image für
AWS*](OPERATIONS.de.md#ein-image-für-aws)) sowie OpenTelemetry, Dashboards und Alarme (siehe
[*Beobachtbarkeit*](OPERATIONS.de.md#beobachtbarkeit-logs-metriken-traces)). Keine Lizenz zählt Server, Sites oder
Benutzer.

**Was Camus fehlt:** Auf Webspace läuft es nicht: Es braucht einen Server oder eine Plattform für Container.

## Lizenz und Kosten

**Üblich:** die GPL, mit bezahlten Erweiterungen, Themes und Hosting darum herum; eigene Lizenzen, kostenlos bis zu
einer Grenze an Benutzern, Umsatz oder Nutzung; Verträge mit Preisen auf Anfrage.

**Camus:** Apache-2.0, für alles, was dieses Dokument beschreibt; eigene Erweiterungen und Plugins dürfen jede Lizenz
haben. Was es kostet, sind der Betrieb und die Menschen, die es einrichten und pflegen.

## Reife und Ökosystem

**Üblich:** Etablierte Systeme haben Jahre oder Jahrzehnte im Einsatz hinter sich, Märkte an Themes und Erweiterungen,
Agenturen und Hoster, die sie kennen, Menschen, die man einstellen kann, Bücher und Kurse.

**Camus:** Version 0.1.0. Neun Erweiterungen kommen mit (Verein, Kultur, Zeitung, Konferenz, Gemeinde, Podcast,
Dokumentation, das Blog-Theme Aurora, die Demo) und das Theme Paper, und ein Katalog signierter Pakete wächst (siehe
[CATALOG.de.md](CATALOG.de.md)). Seine Funktionen laufen in einer ersten, getesteten Form, allein die Oberfläche mit
mehr als 400 Tests; die etablierter Systeme laufen seit Jahren. Noch kennen es wenige.

## Wo Camus passt

* Viele Sites und Sprachen auf einer Installation, mit eigenen Personen pro Site.
* Eine Freigabe durch eine zweite Person und die Pflicht zu zeigen, was wann live war: Behörden, regulierte Unternehmen,
  Vereine, Verlage, Hochschulen.
* Eine Suche, Statistik, Newsletter, Formulare, Veranstaltungen und Besucherkonten, die mit der Site kommen, ohne
  Erweiterungen, die man auswählt und aktualisiert.
* Betrieb in eigenen Containern, in jeder Cloud, unter einer offenen Lizenz.
* Blogs und kleine Firmen-Sites, die wenig Pflege wollen und einen Ort haben, einen Container zu betreiben.

## Wo eine andere Art besser passt

* Wo Reife, ein großer Markt an Erweiterungen und Agenturen am meisten zählen: ein etabliertes System mit langer
  Geschichte.
* Wo Inhalte Apps und Shops speisen und pro Besucher personalisiert werden: eine Enterprise-Plattform oder ein
  Headless-System.
* Wo die Website oder die App ein eigenes Frontend ist, von einem Team gebaut, und die Inhalte Daten sind: ein
  Headless-System.
* Wo eine Site sofort online sein soll, ohne etwas zu betreiben, oder auf Webspace: eine gehostete Plattform oder ein
  System, das Hoster per Skript installieren.
* Wo Leser für Inhalte bezahlen: eine Plattform für zahlende Mitglieder. Wo Waren verkauft werden: ein Shop-System.

## Fragen an jedes System

Wer Produkte vergleicht, Camus darunter, kann jedes fragen:

* Welche Edition, welcher Tarif, welche Lizenz braucht eine Funktion, und was kostet sie? Welche Funktionen sind
  Erweiterungen, und wer pflegt sie?
* Wie geht die ganze Site auf einen früheren Stand zurück, und wie lange dauert das?
* Kann es zeigen, was Besucher an einem bestimmten Tag sahen, und kann es das belegen?
* Kann es verlangen, dass jemand anderes als die Autoren eine Änderung freigibt, und hält es fest, wer was geschrieben
  hat?
* Wie teilen sich mehrere Sites und Sprachen Personen, Typen und Inhalte, und was geschieht, wo eine Übersetzung fehlt?
* Wo laufen Erweiterungen, mit welchen Rechten, und was kann eine von ihnen dem Rest der Site antun?
* Was läuft auf den öffentlichen Servern: das ganze System oder nur, was es ausliefert?
* Was braucht es zum Betrieb, und wer betreibt es: Webspace, eigene Server, ein Vertrag mit seinem Hersteller?
* In welcher Form verlassen die Inhalte das System, wenn man es verlässt?
* Wie lange ist die gewählte Version im Einsatz, und bis wann bekommt sie Sicherheitsupdates?

## Stand

Dezember 2026: Camus in Version 0.1.0 und so, wie diese Dokumentation es beschreibt. Die Arten von Systemen sind
allgemein beschrieben; was ein bestimmtes Produkt kann, sagt seine eigene Dokumentation.
