# Änderungen

[English](CHANGELOG.md) · **Deutsch**

Was sich von einem Release von Camus zum nächsten geändert hat, das neueste zuerst. Camus steht bei 0.x: Ein Release
kann die Konfiguration, das Format der Inhalte oder die API noch ohne Weg zurück ändern und sagt hier, was eine
Installation dafür tun muss. Ein Versions-Tag veröffentlicht die Images und das Helm-Chart, und der Abschnitt seiner
Version wird der Text des Releases auf GitHub (siehe [*Versionen*](docs/OPERATIONS.de.md#versionen)).

## 0.1.0

Das erste öffentliche Release: Camus als ein Go-Programm, das den Redaktionsserver, die Live-Server und den
Audit-Server betreibt, mit seiner Redaktionsoberfläche auf Englisch und Deutsch, acht Demo-Sites und einem Handbuch für
die Redaktion.

### Was darin ist

* **Redaktion:** Die Redaktion klickt in die echte Seite und tippt oder füllt das Formular neben seiner Vorschau aus,
  die die Seite so breit wie ein Handy, ein Tablet oder ein Desktop zeigt. 31 Inhaltselemente und Muster, die einmal für
  viele Seiten gepflegt werden; Fließtext mit Listen, Tabellen und den Stilen des Themes; Entwürfe, die sich mit dem
  zusammenführen, was andere gespeichert haben, und sich Schritt für Schritt rückgängig machen lassen; Kommentare zu
  einem Feld oder zu Wörtern einer Seite, mit Erwähnungen; Workspaces, die Vier-Augen-Freigabe und mehrere Freigaben,
  Aufgaben, Hinweise, ein Dashboard, Vorschau-Links und ein Papierkorb; Veröffentlichen aus dem Editor, mit einer Notiz
  zum Release, die der Dialog vorschlägt. Die Redaktionsoberfläche passt auch auf Handys und Tablets. Siehe [das
  Handbuch](docs/HANDBOOK.de.md) und [EDITORIAL.de.md](docs/EDITORIAL.de.md).
* **Inhalte:** Jede Seite ist eine YAML-Datei eines Typs, mit Feldern vieler Arten, Listen von Einträgen, Gruppen von
  Feldern und Verweisen, deren anderes Ende die genannte Seite zeigt; Typen, definiert in der Redaktionsoberfläche oder
  in einer Erweiterung, deren Update die Seiten in die Form ihrer Typen bringt, und Datensätze ohne eigene Seite; eine
  Site, exportiert als ZIP-Archiv, und ein Import, der einen solchen Export oder einen aus WordPress oder TYPO3 nimmt.
  Siehe [CONCEPTS.de.md](docs/CONCEPTS.de.md).
* **Veröffentlichen:** Jede Veröffentlichung ist ein Release, adressiert über den Hash seines Inhalts. Ein Teil einer
  Site oder alles, erst ein Probelauf, ein Zurückrollen in einem Schritt, live und offline zu einer Zeit; der
  Audit-Server zeigt, was an jedem Tag live war.
* **Sites und Sprachen:** viele Sites auf einer Installation, ein Ordner je Sprache mit Ersatzsprachen, ein Host je
  Sprache, eigene Leute für einen Ordner, eine Seite oder eine Datei, und Teile, die vor allen anderen verborgen sind.
* **Besucher:** eine Volltextsuche ohne Suchserver, auch in PDF- und Office-Dateien; eine Besucherstatistik ohne
  Cookies; Besucherkonten mit Passkeys, Links per E-Mail und Anmeldung über andere Dienste; geschützte Seiten;
  E-Mail-Abos und Newsletter; Kommentare unter den Seiten, die Besucher melden und Moderatoren und der KI-Dienst prüfen;
  Formulare, in Schritten und mit Dateien; Veranstaltungen, die sich wiederholen, mit mehreren Bildern und einem Status,
  wenn sie ausfallen, verschoben oder verlegt werden, mit Feeds und Kanälen; eine Prüfung jeder Seite auf Barrieren;
  strukturierte Daten und Sitemaps für Suchmaschinen. Siehe [SITES.de.md](docs/SITES.de.md).
* **Anmeldung und Nachweise:** Die Redaktion meldet sich mit eingebauten Konten an, über OpenID Connect, mit Passkeys
  und einem zweiten Faktor; Sitzungen, die sie sieht, API-Tokens und jede Aktion im Audit-Log. Siehe
  [SETUP.de.md](docs/SETUP.de.md).
* **Erweitern:** Themes und Erweiterungen, signierte Pakete aus einem Katalog, der die Pipeline nennt, die eine Version
  gebaut hat, eine neue Version ein Mindestalter abwarten lässt und eine abschalten kann; Sprachpakete, die Freiwillige
  in der Redaktionsoberfläche übersetzen, und eine Redaktionsoberfläche, die sich für Sprachen von rechts nach links
  umdreht; Plugins über HTTP, mit Rechten, die ein Administrator einzeln gewährt (darunter die Hosts, die sie
  erreichen), auf Linux in einer Sandbox, und mit Ansichten und Dashboard-Karten, die Camus aus ihren Daten zeichnet;
  die Seiten einer Site als JSON unter `/-/pages.json`; ein MCP-Server für Agenten; eine KI-Unterstützung, die nichts
  allein speichert. Siehe [PLUGINS.de.md](docs/PLUGINS.de.md), [CATALOG.de.md](docs/CATALOG.de.md),
  [API.de.md](docs/API.de.md) und [AI.de.md](docs/AI.de.md).
* **Betrieb:** die Inhalte in einem Verzeichnis oder einer Datenbank, die Releases auf einem Volume oder in S3, Azure
  Blob Storage oder Google Cloud Storage; HTTPS von selbst; Images für Docker, ein Helm-Chart für Kubernetes mit einem
  Redaktionsserver in Bereitschaft und Live-Servern, die mit der Last skalieren, Dateien für Docker Compose, Render,
  Fly.io, Google Cloud Run und Azure sowie ein Image für AWS, gebaut mit Packer; OpenTelemetry, ein Grafana-Dashboard
  und Alarme. Siehe [OPERATIONS.de.md](docs/OPERATIONS.de.md).
* **Das Projekt:** Regeln für Beiträge mit KI, eine Governance, ein Verhaltenskodex, ein Bedrohungsmodell mit seinen
  Schweregraden, und Grenzen dafür, was eine Anfrage, ein Import, ein PDF, ein Bild oder eine YAML-Datei kosten darf;
  Skills für Coding-Agenten (ein Theme, eine Erweiterung, ein Plugin, eine Site zu Camus umziehen) mit `llms.txt`;
  Budgets für Größe und Geschwindigkeit, die die CI nur sinken lässt, und Agenten, die als Redakteure durch die
  Redaktionsoberfläche gehen. Siehe [CONTRIBUTING.de.md](CONTRIBUTING.de.md), [GOVERNANCE.de.md](GOVERNANCE.de.md),
  [THREATS.de.md](docs/THREATS.de.md) und [skills/](skills/README.md).

### Images und Module

* `ghcr.io/camus-cms/camus:0.1.0`, mit `-native` auf Debian und `-platform` für die Plattformen, die ein Volume als
  das von root einhängen
* `ghcr.io/camus-cms/camus-demo:0.1.0`, die Demo aus [*Ausprobieren*](README.de.md#ausprobieren)
* `ghcr.io/camus-cms/camus-content:0.1.0` und das Helm-Chart `oci://ghcr.io/camus-cms/charts/camus`, Version 0.1.0
* `github.com/camus-cms/camus/plugin v0.1.0`, das Paket für Plugins, die in Go geschrieben sind

### Bekannte Lücken

Jede zentrale Funktion gibt es in einer ersten, getesteten Form, und vieles davon ist bewusst schlank gehalten. Was am
meisten fehlt: Aktiv/Aktiv für den Redaktionsserver (Aktiv/Passiv geht), eine Datenbank für die
Besucherkonten statt Dateien, wiederkehrende Zeiten beim zeitgesteuerten Veröffentlichen, eine Kalenderansicht der
Events, Texterkennung (OCR) in der Suche, und die Redaktionsoberfläche ist nur in Chromium getestet.
[ROADMAP.de.md](docs/ROADMAP.de.md) führt alles auf, Funktion für Funktion.
