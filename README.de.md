# <picture><source media="(prefers-color-scheme: dark)" srcset="docs/logo/camus-mark-dark.svg"><img src="docs/logo/camus-mark-light.svg" alt="" height="26"></picture> Camus

[English](README.md) · **Deutsch**

**Direkt in der Seite bearbeiten. Veröffentlichen wie ein Commit. Zurück zu jedem Tag.**

Camus ist ein Content-Management-System in einem einzigen Go-Programm. Die Redaktion klickt in die echte Seite und
tippt, mit Entwürfen, Freigaben und mehreren Sprachen. Jede Seite ist eine Datei und jede Veröffentlichung ein Release,
adressiert über den Hash seines Inhalts wie ein Commit: zwei beliebige vergleichen, in einem Schritt zurückrollen und
die Site genau so sehen, wie Besucher sie an einem beliebigen Tag gesehen haben. Die Live-Server halten keinen Zustand
und skalieren in die Breite, und Suche, Besucherstatistik ohne Cookies, Newsletter und Besucherkonten sind eingebaut.

![Ein Beitrag des Camus Journal in der Redaktionsoberfläche: links das Formular, rechts die
Vorschau](docs/readme/editor.webp)

## Warum Camus

* **Nichts geht verloren, alles kann zurück.** Jede Seite ist eine YAML-Datei, jede Veröffentlichung ein Release,
  adressiert über den Hash seines Inhalts. Einen Teil veröffentlichen, erst als Probelauf versuchen, in einem Schritt
  zurückrollen; der Audit-Server zeigt, was zu jeder Zeit live war, mit dem Theme dieser Zeit.
* **Die Redaktion arbeitet, wo sie liest.** Sie klickt in die Überschrift der echten Seite und tippt. Inhaltselemente,
  Entwürfe, die sich mit dem zusammenführen, was andere gespeichert haben, Workspaces, die Vier-Augen-Freigabe, Aufgaben
  und eine KI-Unterstützung, die nichts allein speichert; die Oberfläche auf Deutsch und Englisch, weitere Sprachen als
  Pakete, und ein Handbuch, das sie Aufgabe für Aufgabe durchgeht.
* **Der Betrieb bleibt einfach.** Ein Programm in drei Modi: Redaktion, Live und Audit. Die Inhalte liegen in einem
  Verzeichnis oder einer Datenbank, die Releases auf einem Volume oder in S3, Azure Blob Storage oder Google Cloud
  Storage; Kubernetes, OpenTelemetry und ein Grafana-Dashboard. Suche und Besucherstatistik sind eingebaut, ohne
  Suchserver und ohne Cookie.
* **Was eine Site braucht, ist drin.** Viele Sites und Sprachen auf einer Installation, Themes und Erweiterungen
  (signierte Pakete aus einem Katalog), Veranstaltungen mit Kalender, Feeds und Podcasts, Anmeldung über OpenID
  Connect und mit Passkeys, geschützte Seiten, Besucherkonten, E-Mail-Abos.
* **Gemacht für alle, die zeigen müssen, was sie veröffentlicht haben.** Eine Vier-Augen-Freigabe, die Camus durchsetzt:
  Niemand gibt ein Release frei, das er eingereicht oder an dem er eine Änderung geschrieben hat, und Camus hält fest,
  wer was geschrieben hat. Ein Audit-Log hält jede Änderung, jede Anmeldung und jedes Veröffentlichen fest, und jeder
  vergangene Tag lässt sich so zeigen, wie Besucher ihn sahen.
* **Sicher durch seinen Aufbau.** Die Live-Server liefern fertige Releases aus dem Speicher aus, ohne Backend und ohne
  Datenbank. Plugins laufen als eigene Programme, und Camus gibt jedem nur, was ein Administrator ihm erteilt hat. Unter
  Linux begrenzt außerdem eine Sandbox die Plugins, die Camus selbst startet, soweit der Kernel und der Container es
  zulassen (siehe [*Die Sandbox*](docs/PLUGINS.de.md#die-sandbox)). Pakete sind signiert, und die Redaktion kann sich
  mit Passkeys und einem zweiten Faktor anmelden.
* **Offen und in eigener Hand.** Apache-2.0 für alles, ohne eine Lizenz, die Server, Sites oder Benutzer zählt, und
  Inhalte in YAML-Dateien, die sich ohne Camus lesen und umziehen lassen. Die KI-Unterstützung läuft auf Wunsch mit
  Ollama auf einer eigenen Maschine, sodass die Texte im Haus bleiben; ein MCP-Server lässt Agenten mit den Rechten
  eines Kontos arbeiten.
* **Barrierefrei von Anfang an.** Die Redaktionsoberfläche und die Themes sind für WCAG 2.1 AA gemacht und mit axe-core
  geprüft, und jede Seite wird im Editor und beim Veröffentlichen auf Barrieren geprüft.

![Bearbeiten direkt in der Seite: der Beitrag, wie Besucher ihn sehen, unten die Leiste des
Editors](docs/readme/in-page.webp)

## Ausprobieren

Mit Docker, in einem Befehl:

```sh
docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8081:8081 ghcr.io/camus-cms/camus-demo
```

Dann die Redaktionsoberfläche unter http://localhost:8080/ öffnen und die Demo-Site unter
http://demo.localtest.me:8080/, wo der Redaktionsserver sie zeigt, wie sie gerade bearbeitet wird. Unter **Änderungen**
veröffentlichen, und http://demo.localtest.me:8081/ zeigt sie, wie Besucher sie sehen: der Live-Server, der im selben
Prozess neben dem Redaktionsserver läuft (siehe [*Ein Prozess*](docs/OPERATIONS.de.md#ein-prozess)). Die Demo startet im
Entwicklungsmodus: ohne Anmeldung, jeder Request an den Redaktionsserver ist der Nutzer `dev` mit allen Rollen, und das
`127.0.0.1` im Befehl hält die Ports auf dem eigenen Rechner (siehe [*Anmeldung und
Benutzer*](docs/SETUP.de.md#anmeldung-und-benutzer)). Was man ändert, geht mit dem Container; `-v camus-demo:/data`
behält es.

Oder aus den Quellen, mit Go 1.26.4 oder neuer, unter denselben Adressen und im selben Modus:

```sh
git clone https://github.com/camus-cms/camus.git && cd camus
go run ./cmd/camus -config configs/camus.yaml
```

`docker build --target demo -t camus-demo .` baut das Image des ersten Wegs aus den Quellen.

Für eine eigene Site startet das Image ohne die Demo leer, meldet seine Redakteure an und behält alles in `/data`:
`docker run -p 8080:8080 -v camus:/data ghcr.io/camus-cms/camus`, dann führt http://localhost:8080/ zu seiner
Einrichtung (siehe [*Ein Image ohne Konfiguration*](docs/OPERATIONS.de.md#ein-image-ohne-konfiguration)). Render, Fly.io
und Railway führen es in einer eigenen Variante aus, mit den Dateien von
[*Plattformen*](docs/OPERATIONS.de.md#plattformen). Auf Cloud Run und Azure Container Apps schläft es, solange
niemand kommt, mit allem in einem Bucket, und kostet fast nichts; auf Fly.io hält ein Skript seine Maschine an (siehe
[*Auf null skaliert*](docs/OPERATIONS.de.md#auf-null-skaliert)):

[![Run on Google Cloud][run-button]][run-deploy] [![Deploy to Azure][azure-button]][azure-deploy]

[run-button]: https://deploy.cloud.run/button.svg
[run-deploy]: https://deploy.cloud.run/?git_repo=https://github.com/camus-cms/camus.git
[azure-button]: https://aka.ms/deploytoazurebutton
[azure-deploy]:
https://portal.azure.com/#create/Microsoft.Template/uri/https%3A%2F%2Fraw.githubusercontent.com%2Fcamus-cms%2Fcamus%2Fmain%2Fdeploy%2Fazure%2Fazuredeploy.json

Acht Demo-Sites laufen auf demselben Server, jede eine andere Art von Organisation (`*.localtest.me` führt auf
127.0.0.1, die Adressen funktionieren also ohne Einrichtung; hinter einem Router, der solche Antworten sperrt, etwa
einer FRITZ!Box, kommen die Namen in `/etc/hosts`):

| Site | Was sie zeigt | Adresse |
|---|---|---|
| `demo` | eine Tour durch Camus in vierzehn Stationen, und Veranstaltungen mit der Vorhersage des Wetter-Plugins (im Image) | http://demo.localtest.me:8080/ |
| `blog` | das Camus Journal: 137 Beiträge darüber, wie Camus entstand, und fünfzehn IT-Veranstaltungen, mit dem Theme Aurora | http://blog.localtest.me:8080/ |
| `kulturkreis` | Programm, Archiv und Arbeitskreise eines Kulturvereins (Erweiterung `culture`) | http://kulturkreis.localtest.me:8080/ |
| `rundschau` | eine Tageszeitung mit ihren Ressorts (`newspaper`) | http://rundschau.localtest.me:8080/ |
| `handbook` | das Redaktionshandbuch als Dokumentation, auf Deutsch und Englisch (`docs`) | http://handbook.localtest.me:8080/ |
| `fachtag` | eine Konferenz von zwei Tagen mit Programm, Referenten und Tracks, auf Englisch und Deutsch (`conference`) | http://fachtag.localtest.me:8080/ |
| `lindenhain` | die Leistungen einer Stadt von A bis Z, ihre Dienststellen und Lebenslagen (`civic`) | http://lindenhain.localtest.me:8080/ |
| `hoerweite` | ein Podcast mit seinen Folgen, Kapiteln und Stimmen und seinem Feed für Podcast-Apps (`podcast`) | http://hoerweite.localtest.me:8080/ |

## Dokumentation

Für die Redaktion geht **[das Redaktionshandbuch](docs/HANDBOOK.de.md)** ([PDF](docs/HANDBOOK.de.pdf)) die
Redaktionsoberfläche Aufgabe für Aufgabe durch. Für die Administration:

* **[SETUP.de.md](docs/SETUP.de.md):** wie sich die Redaktion anmeldet (eingebaut, über Google, Keycloak und andere
  Dienste, mit zweitem Faktor und Passkeys), ihre Konten, Rollen und Gruppen, die E-Mails, die sie bekommt, die Sites
  und Inhalte in mehreren Sprachen.
* **[SITES.de.md](docs/SITES.de.md):** was die Sites ihren Besuchern geben: geschützte Seiten, Besucherkonten,
  E-Mail-Abos, Events, die Suche, die Besucherstatistik, Suchmaschinen, Feeds und Podcasts.
* **[EDITORIAL.de.md](docs/EDITORIAL.de.md):** die Redaktionsoberfläche Ansicht für Ansicht, ihre Sprachen und die
  Sprachpakete, das Bearbeiten in der Seite.
* **[AI.de.md](docs/AI.de.md):** die KI-Unterstützung über ein Plugin, mit Ollama auf dem eigenen Rechner oder einem
  Dienst in der Cloud, und Merope, die Hilfe-Assistentin.
* **[OPERATIONS.de.md](docs/OPERATIONS.de.md):** Build, Deployment (Docker, Kubernetes, das Helm-Chart, ein Image für
  AWS, HTTPS, Objektspeicher, Aktiv/Passiv) und Beobachtbarkeit.
* **[API.de.md](docs/API.de.md):** die API des Redaktionsservers in Beispielen, als Befehle.

Für die Entwicklung:

* **[CONCEPTS.de.md](docs/CONCEPTS.de.md):** wie Camus innen arbeitet: die Request-Pipeline, Seiten, Metadaten und
  Typen, Themes und Erweiterungen, Medien, Veröffentlichen und Releases, Sicherheit.
* **[PLUGINS.de.md](docs/PLUGINS.de.md):** Plugins einrichten und die, die mit Camus kommen, und eines schreiben,
  Schritt für Schritt, mit dem ganzen Protokoll.
* **[DAM.de.md](docs/DAM.de.md)** zu den Medien und der Bibliothek, **[CATALOG.de.md](docs/CATALOG.de.md)** zu
  Erweiterungen, Themes und Sprachpaketen aus einem Katalog, **[OPERATOR.de.md](docs/OPERATOR.de.md)** zu einem Operator
  für Kubernetes neben dem Helm-Chart (ein Konzept), **[COMMENTS.de.md](docs/COMMENTS.de.md)** zu Kommentaren der
  Besucher unter den Seiten (das Konzept, gebaut).
* **[THREATS.de.md](docs/THREATS.de.md):** das Bedrohungsmodell: wer in Camus was darf, welche Grenzen es zwischen ihnen
  hält, und wie schwer es wiegt, wenn eine bricht.
* **[CONTRIBUTING.de.md](CONTRIBUTING.de.md):** zum Beitragen zu Camus (Issues, Pull Requests, das Developer Certificate
  of Origin, Beiträge mit KI, die Konventionen, was die Tests abdecken); **[GOVERNANCE.de.md](GOVERNANCE.de.md):** wer
  entscheidet und wie man Maintainer wird; **[CODE_OF_CONDUCT.de.md](CODE_OF_CONDUCT.de.md):** wie wir miteinander
  umgehen und wie man einen Kommentar meldet, der dagegen verstößt; **[SECURITY.de.md](SECURITY.de.md):** zum Melden
  einer Sicherheitslücke.
* **Für Coding-Agenten:** [skills/](skills/README.md) enthält Skills, um ein Theme, eine Erweiterung oder ein Plugin zu
  schreiben und eine Site von WordPress oder TYPO3 zu Camus umzuziehen, für Claude Code und die anderen Agenten, die
  Skills lesen (auf Englisch); [llms.txt](llms.txt) nennt ihnen die Dokumente.

**Merope**, die Hilfe-Assistentin der Redaktionsoberfläche, antwortet aus diesen Dokumenten, wo sie eingeschaltet ist.

Bei der Wahl eines CMS: **[COMPARISON.de.md](docs/COMPARISON.de.md)** stellt Camus neben die üblichen Arten von
Content-Management-Systemen, Frage für Frage, mit dem, was Camus fehlt, und den Fragen, die man jedem System stellen
kann.

## Stand

Camus steht bei Version 0.1.0: ein lauffähiges Grundgerüst. Alle Key-Features sind in einer ersten, getesteten Form
vorhanden (siehe die Tabelle in [*Request-Pipeline*](docs/CONCEPTS.de.md#request-pipeline); allein die Oberfläche hat
über 400 Tests); vieles ist bewusst minimal gehalten. Am meisten fehlt: Aktiv/Aktiv für den Redaktionsserver
(Aktiv/Passiv geht), eine Datenbank für die Besucherkonten statt Dateien, wiederkehrende Zeiten beim zeitgesteuerten
Veröffentlichen, eine Kalenderansicht der Events, Texterkennung (OCR) in der Suche, und die Redaktionsoberfläche ist
nur in Chromium getestet. [ROADMAP.de.md](docs/ROADMAP.de.md) nennt alles, Funktion für Funktion, und
[CHANGELOG.de.md](CHANGELOG.de.md), was jedes Release ändert.

## Lizenz

Camus steht unter der [Apache License 2.0](LICENSE), Copyright 2026 Clouds Sky GmbH (siehe [NOTICE](NOTICE)). Was Camus
an Werken anderer enthält, behält seine eigene Lizenz: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) nennt sie mit
den Lizenztexten. Die Fotos der Demo-Sites nennen Urheber, Lizenz und Quelle in der `_meta`-Datei daneben
(`content/sites/*/media/**/_meta/`), meist CC BY und CC BY-SA von Flickr; die Bilder des Katalogs (`catalog/*.webp`)
zeigen die Demo-Sites mit diesen Fotos.

Das Logo, der Stein des Sisyphos auf seinem Hang, liegt in [docs/logo](docs/logo/): das Zeichen allein und mit dem
Namen, in hellen Farben, in dunklen und in denen des Farbschemas, als SVG, und die Bilder der Organisation und des
Repositorys auf GitHub. Der Name ist mit den Buchstaben von Roboto gezeichnet (SIL Open Font License 1.1).
