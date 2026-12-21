# Camus-Katalog: Erweiterungen, Themes und Sprachpakete aus dem Internet

[English](CATALOG.md) · **Deutsch**

> **Status: Konzept.** Stufe 1 ist umgesetzt (siehe [*Erweiterungen*](CONCEPTS.de.md#erweiterungen),
> [*Pakete*](CONCEPTS.de.md#pakete) und [*Der Katalog*](CONCEPTS.de.md#der-katalog) in CONCEPTS.de.md): das Hochladen
> von Erweiterungen, die Felder eines Pakets in den Manifesten und `camus package`. Von Stufe 2 sind die Quellen (auch
> Ordner, unsignierte für die Entwicklung von Paketen), der Index mit den Seiten der Pakete, die Ansicht, Installieren,
> Aktualisieren und Entfernen mit `package.yaml`, `camus package withdraw` und `index`, die Suche nach neuen Versionen
> und Rückzügen mit der E-Mail, das Mindestalter einer neuen Version, die an den Hash eines Pakets gebundene Zustimmung
> und das Abschalten einer zurückgezogenen Version umgesetzt; die Nahtstelle für Editionen ist geplant, ebenso die
> Stufen 3 und 4. Dieses Dokument beschreibt, wie Camus Erweiterungen und Themes in einem Katalog im Internet findet,
> sie mit Bildern und Beschreibung zeigt, sie von dort mit geprüften Signaturen installiert und meldet, wenn eine neue
> Version erschienen ist; und wie der Katalog selbst, `catalog.camus.io`, als Camus-Site läuft, die ihre Abrufe und
> Downloads zählt.

## Inhalt

1. [Ziel](#1-ziel)
2. [Was Camus vor dem Katalog hatte](#2-was-camus-vor-dem-katalog-hatte)
3. [Grundsätze](#3-grundsätze)
4. [Pakete](#4-pakete)
5. [Signaturen](#5-signaturen)
6. [Der Katalog in Camus](#6-der-katalog-in-camus)
7. [catalog.camus.io](#7-catalogcamusio)
8. [Zählen](#8-zählen)
9. [Geschlossene Netze und Editionen](#9-geschlossene-netze-und-editionen)
10. [Stufen](#10-stufen)
11. [Was bewusst nicht kommt](#11-was-bewusst-nicht-kommt)
12. [Offene Entscheidungen](#12-offene-entscheidungen)

## 1. Ziel

Wer Camus betreibt, soll eine neue Erweiterung oder ein neues Theme, oder eine neue Version davon, ohne Terminal und
ohne Entpacken von Hand bekommen:

* **Finden:** ein Katalog mit Bildern, Beschreibung, Autor, Lizenz und Versionen, in der Redaktionsoberfläche und im Web
  unter `catalog.camus.io`.
* **Installieren:** mit einem Klick, in den Arbeitsstand, von wo es wie jede andere Änderung mit dem nächsten
  Veröffentlichen live geht.
* **Vertrauen:** jedes Paket ist signiert; aus einem Katalog installiert Camus nur, was ein Schlüssel signiert hat, den
  es für diesen Katalog kennt.
* **Aktuell bleiben:** Camus sucht nach neuen Versionen und nach zurückgezogenen und sagt es.
* **Die Nutzung kennen:** der Katalog zählt, wie oft er abgerufen und wie oft jede Version heruntergeladen wird, ohne
  etwas darüber, wer abgerufen hat.

Der offizielle Katalog ist kuratiert: Nur die Macher von Camus veröffentlichen dort. Erweiterungen anderer bekommen
später einen eigenen Katalog (siehe 12); Camus kann von Anfang an mehrere Kataloge nutzen.

## 2. Was Camus vor dem Katalog hatte

* **Themes** wurden als ZIP hochgeladen (`PUT /_camus/api/themes/{name}`, Rolle `admin`): Camus entpackt es in Grenzen
  (Anzahl und Größe der Dateien, kein Pfad nach außen, kein Symlink), übersetzt das Theme probeweise und ersetzt erst
  dann das Verzeichnis `/themes/<name>` im Arbeitsstand.
* **Erweiterungen** waren Verzeichnisse unter `/extensions/<name>` ohne Upload: Sie kamen mit dem Repository oder
  über die API für Dateien. `extension.yaml` nannte Titel, Version, Beschreibung und Autor; die Version war Pflicht,
  aber nichts verglich sie.
* **Beide liegen im Arbeitsstand** und gehen mit einem Release live. Ihre Templates laufen im Origin der
  Redaktionsoberfläche, deshalb schreibt dort nur `admin`.
* **Plugins** sind Programme: Die Konfiguration des Servers nennt sie, das Image oder ein Sidecar bringt sie mit.

## 3. Grundsätze

* **Eine Installation ist eine Änderung wie jede andere.** Installieren oder Aktualisieren schreibt das Paket in den
  Arbeitsstand. Es erscheint unter *Änderungen*, geht mit dem nächsten Veröffentlichen live (mit der
  Vier-Augen-Freigabe, wo eine verlangt ist), wird wie jede schreibende Anfrage festgehalten und durch Wiederherstellen
  zurückgenommen. Nichts aus einem Katalog geht von selbst live.
* **Nur der Redaktionsserver spricht mit einem Katalog.** Die Live-Server tun es nie, und die Browser der Redakteure
  auch nicht: Die Bilder eines Katalogs kommen über den Redaktionsserver, und die Content Security Policy der Oberfläche
  bleibt, wie sie ist (`img-src 'self'`).
* **Signiert oder abgelehnt.** Aus einem Katalog installiert Camus nur ein Paket, dessen Signatur zu einem Schlüssel
  passt, den es für diesen Katalog kennt. Ein von Hand hochgeladenes ZIP bleibt für `admin` möglich und sagt, dass es
  eines ist.
* **Nichts über die Nutzer.** Eine Anfrage an einen Katalog trägt keine Kennung der Installation und keine Liste dessen,
  was sie installiert hat; der Katalog zählt ohne Cookies und behält keine Adressen.
* **Ein Katalog sind Dateien:** ein Index und die Pakete. Wer das Internet nicht erreichen darf, kopiert sie geprüft auf
  einen eigenen Server.
* **Camus betreibt seinen eigenen Katalog.** `catalog.camus.io` ist eine Camus-Site mit der Erweiterung `catalog`; wer
  einen eigenen Katalog will, betreibt dasselbe.

## 4. Pakete

**Ein ZIP je Version** einer Erweiterung oder eines Themes, gelesen wie heute der Upload der Themes (dieselben Grenzen;
ein einzelnes Verzeichnis oben wird entfernt). Eine Erweiterung bringt ihre Themes in `themes/` mit, wie bisher; ein
Theme allein ist ein eigenes Paket.

**Das Manifest** (`extension.yaml`, `theme.yaml`) bekommt, was der Katalog und die Updates brauchen:

```yaml
title: Club
version: 1.2.0                      # eine semantische Version; Pflicht wie bisher
description: "For a club or an association: job offers and the team, each as pages and as lists to put on any page."
author: Camus
license: <SPDX-Kennung>             # neu: die Lizenz des Pakets
homepage: https://catalog.camus.io/packages/club   # neu
camus: ">=1.4"                      # neu: die Versionen von Camus, mit denen es läuft
icon: icon.svg                      # neu: eine Datei des Pakets, für die Listen
```

* `version` muss bei einem Paket aus einem Katalog eine semantische Version sein, und `camus` ist ein Bereich davon. Ein
  Paket für eine andere Version von Camus wird gezeigt, aber nicht installiert. Die Version von Camus ist eine
  semantische Version ab 0.1.0 (gebaut: `Release` in `internal/buildinfo`, und ein Release taggt seinen Commit
  `v<Version>`).
* Die Bilder und die lange Beschreibung gehören zur Seite des Pakets im Katalog, nicht ins Paket (siehe 7; bis die
  Erweiterung läuft, gibt eine Seitendatei neben den ZIPs Bilder, Schlagwörter und Änderungen).

**Die Herkunft** (umgesetzt). Die Installation aus einem Katalog schreibt `package.yaml` neben das Manifest: die
Adresse des Index, die signierte Aussage über die Version mit Schlüssel und Signatur (damit sie sich allein aus der
Datei wieder prüfen lässt), wo sie gebaut wurde, mit der Signatur ihres Builders (siehe 5), wann und von wem es
installiert wurde, und den SHA-256 jeder Datei, die es entpackt hat.
Ein ZIP, das ein eigenes `package.yaml` mitbringt, wird abgelehnt, und `camus package pack` packt keines. Die Datei
gehört zu jedem Release, so sagt jedes Release, woher seine Erweiterungen und Themes kamen; die Hashes der Dateien
zeigen, was seitdem von Hand geändert wurde (*lokal geändert*).

**Der Upload von Hand** (umgesetzt). Erweiterungen bekommen den Upload, den Themes haben:
`PUT /_camus/api/extensions/{name}` mit einem ZIP, Rolle `admin`. Die Erweiterung wird entpackt, probeweise geladen und
mit jeder Site geprüft, die sie nutzt (wie die Wahl der Erweiterungen einer Site sie prüft: Eine Version, die einer Site
ein Problem gäbe, das sie jetzt nicht hat, wird abgelehnt, `422` mit den Problemen), und erst dann wird das Verzeichnis
ersetzt. Ein Theme, das sie mitbringt, darf nicht den Namen eines anderen haben (`409`). Ein solches Paket hat kein
`package.yaml`: Es ist *lokal*, und kein Katalog bietet ihm ein Update an.

**Entfernen** (umgesetzt): `DELETE /_camus/api/extensions/{name}` und `DELETE /_camus/api/themes/{name}`, Rolle
`admin`. Eine Erweiterung oder ein Theme, das eine Site noch nutzt, wird abgelehnt (`409`, mit den Sites, die es
nutzen); ein Theme, das mit einer Erweiterung kommt, geht mit ihr.

**Sprachpakete** (umgesetzt) sind die dritte Art, `language`: Camus in einer weiteren Sprache, nur Daten (siehe
[*Sprachpakete*](EDITORIAL.de.md#sprachpakete)). Das Paket heißt nach dem Kürzel seiner Sprache (`fr`, `pt-BR`; sein ZIP
`pt-BR-1.0.0.zip`), sein Manifest ist `language.yaml` (`code`, `name` und die Felder oben, mit `version`; ohne `icon`),
und es enthält nur die Dateien eines Pakets: Ein Skript oder ein Template wird abgelehnt. `camus package pack` packt den
Ordner eines Pakets, und Signieren, Zurückziehen, der Index, das Installieren mit `package.yaml`, die Suche nach neuen
Versionen und das Hochladen von Hand (`PUT /_camus/api/languages/{code}`) gehen wie bei den anderen Arten; es landet in
`/languages/<code>`. Keine Site wählt ein Paket, also wird keine dagegen geprüft, und das Entfernen wird nie abgelehnt
(`DELETE /_camus/api/languages/{code}`); der Redaktionsserver spricht es sofort, die Live-Sites mit dem nächsten
Veröffentlichen.

## 5. Signaturen

**Signiert wird** eine kurze Aussage über eine Version, in kanonischem JSON (RFC 8785):

```json
{"type": "camus.package/v1", "catalog": "catalog.camus.io", "name": "club", "kind": "extension",
 "version": "1.2.0", "camus": ">=1.4", "size": 48213, "sha256": "9f2c…", "published": "2026-12-01T10:00:00Z"}
```

signiert mit Ed25519. Sie bindet das ZIP (über seinen Hash) an seinen Katalog, seinen Namen, seine Art und seine
Version: Ein Paket lässt sich nicht unter anderem Namen, als andere Version oder aus einem anderen Katalog anbieten. Der
Katalog wird mit seinem Namen genannt, nicht mit der Adresse, von der er abgerufen wurde, damit ein Spiegel dieselben
Aussagen ausliefert.

**Das Zurückziehen** einer Version (eine Schwachstelle, ein kaputtes Release) ist ebenfalls eine signierte Aussage
(`"type": "camus.package.withdrawn/v1"`, mit Katalog, Name, Version, Grund und Zeit; umgesetzt:
`camus package withdraw` signiert sie in `<zip>.withdrawn`). Camus installiert eine zurückgezogene Version nicht mehr
und kennzeichnet sie mit dem Grund, wo sie installiert ist.

**Das Abschalten** einer Version (umgesetzt) ist für Code, der schadet, wo er läuft: Der Rückzug sagt es mit
(`"switch_off": true`, mit ihm signiert; `camus package withdraw -switch-off`, das auch einen einfachen Rückzug der
Version einmal zu einem solchen macht). Wenn der Redaktionsserver in den Katalog schaut, vermerkt er jedes Abschalten
eines Themes oder einer Erweiterung der Kataloge, denen er vertraut, in einer Liste neben den Releases
(`catalog-switched-off.json` in `publish.dir`), die jeder Server neu liest, solange Anfragen kommen, höchstens einmal in
`live.poll_interval` (eine Anfrage nach einer längeren Ruhe wartet darauf, höchstens 3 Sekunden), und gar nicht, solange
keine kommen. Von da an wird eine Site, die diese Version aus diesem Katalog nutzt, ausgeliefert, als wäre sie nicht da:
Ein Theme weicht dem eingebauten Theme mit den Einstellungen der Site, die es kennt (auch eines, das mit einer
abgeschalteten Erweiterung kommt), eine Erweiterung bleibt weg; live und in der Vorschau, auch in ihren E-Mails, ohne
Veröffentlichen, und das HTML, das das Release von der Site hält, wird so lange nicht gesendet. Die Liste nennt die
Version, so bleibt ein Release, das sie noch hat, nach einem Update erfasst, und ein Rollback bringt sie nicht zurück.
Es gilt, bis der Katalog die Version nicht mehr abschaltet oder ein Administrator sie mit einer Begründung wieder
einschaltet (*Erweiterungen → Katalog*), und wieder ab; das Audit hält jeden Schritt fest (`package.switch_off`,
`package.switch_on`), und die Administratoren erfahren es per E-Mail. Wie bald es greift, hängt an `check` (unten,
voreingestellt eine Stunde). Ein Sprachpaket hält keinen Code: Camus schaltet keines ab. Was ein CDN von den Seiten und
Assets hält, bleibt, bis es abläuft: Ein Plugin, das es leert, erfährt von einem neuen Release, nicht von einem
Abschalten.

**Der Build** (umgesetzt). Eine Version kann sagen, wo sie gebaut wurde: aus welchem Repository, bei welchem Commit
und aus welchem Ordner darin ihr ZIP gepackt wurde, und von welchem Lauf einer Pipeline. Das ist eine eigene Aussage
neben dem ZIP (`<zip>.build`), signiert mit dem Schlüssel der Pipeline, eines *Builders*:

```json
{"type": "camus.package.build/v1", "name": "club", "kind": "extension", "version": "1.2.0", "sha256": "9f2c…",
 "repository": "https://github.com/example/club", "revision": "4e1d…", "path": "extensions/club",
 "run": "https://github.com/example/club/actions/runs/12", "built": "2026-12-01T09:58:00Z"}
```

`camus package attest -key <builder>.key -from <ordner> <zip>` macht sie in der Pipeline: Es packt den Ordner des
Pakets im Checkout noch einmal und signiert nur, wo das das ZIP Byte für Byte ergibt, damit die Aussage von dem
handelt, was das Repository bei diesem Commit enthält; sein Pfad unter der Spitze des Checkouts (wo `.git` liegt) ist
der Ordner. GitHub Actions und GitLab CI geben Repository, Commit und Lauf an, anderswo tun es `-repository`,
`-revision` und `-run`. Der Commit wird vollständig genannt, nie ein Tag oder ein Branch, die wandern. Da dieselben
Dateien dieselben Bytes ergeben, kann jeder, der den Commit auscheckt, dasselbe tun:
`camus package verify -builder <builder>.pub -from <ordner> <zip>` prüft den Build und packt den Ordner noch einmal.
Der Index trägt den Build jeder Version (`build`, mit Schlüssel und Signatur), die Ansicht zeigt ihn neben der Version
(*Gebaut aus …, Commit … · Pipeline-Lauf*), und eine Installation behält ihn in `package.yaml` und im Audit.

Die Quelle eines Katalogs nennt ihre **Builder** wie ihre Schlüssel (siehe 6): Dann bietet und installiert Camus nur
eine Version, deren Build einer von ihnen signiert hat, und lässt die anderen weg, die es unter `problems` nennt. Eine
solche Version braucht zwei Schlüssel: den des Katalogs, der sie anbietet, und den der Pipeline, der sagt, woraus sie
gebaut wurde; einer von ihnen gestohlen macht kein Paket mehr, das Camus installiert. Ohne Builder prüft ein Schlüssel
des Katalogs einen Build, und ein Build, der sich nicht prüfen lässt, fällt aus seiner Version heraus, die angeboten
bleibt. Der Build sagt nicht, dass die Pipeline nicht übernommen wurde, auch nicht, dass der Commit nichts Schädliches
enthält: Er macht den Code einer Version zu etwas, das sich ansehen und gegen das ZIP prüfen lässt, wo er öffentlich
ist.

**Die Schlüssel.** Camus kennt den Schlüssel von `catalog.camus.io` (eingebaut, mit der voreingestellten Quelle, sobald
der Katalog läuft); die Quelle eines anderen Katalogs nennt ihre Schlüssel (siehe 6). Jeder Schlüssel hat eine ID, die
die Aussagen nennen. Ein neuer Schlüssel kommt mit einer Version von Camus, bevor der alte endet, und während des
Wechsels signiert der Katalog mit beiden. `camus package sign` signiert, in der Hand dessen, der eine Version
veröffentlicht, oder in seiner Pipeline, nie auf dem Server des Katalogs: Wer die Katalog-Site schreiben kann, kann
Pakete wegnehmen oder neue zurückhalten, aber keines machen, das Camus annimmt. Vorerst bewahrt der Betreuer von
`catalog.camus.io` dessen Schlüssel offline auf und signiert als Einziger damit.

**Was die Signaturen nicht leisten:** Sie sagen nicht, dass ein Katalog alle seine Versionen zeigt, oder seine neueste.
Camus installiert nie ohne Rückfrage eine ältere Version über eine neuere, und die Rückzüge sind signiert; ein Katalog,
der eine neue Version zurückhielte, würde ein Update verzögern, kein anderes Paket einschleusen. Für den offiziellen
Katalog, kuratiert, hinter HTTPS und unter seiner eigenen Vier-Augen-Freigabe, genügt das. Ein Katalog Dritter braucht
mehr: einen Index, der mit Zeit und Ablauf signiert ist, wie es The Update Framework (TUF) beschreibt, und Schlüssel
jedes Herausgebers (siehe 12).

**Sigstore** kommt nicht als Standard: Seine Signaturen ohne Schlüssel werden gegen Dienste im Internet geprüft, die ein
geschlossenes Netz nicht erreicht. Was seine Herkunftsangabe (SLSA) über einen Build mit der Identität sagt, die die
Forge der Pipeline gibt, sagt der Build von Camus mit einem Schlüssel der Pipeline, geprüft ohne Verbindung.

## 6. Der Katalog in Camus

**Die Quellen,** in der Konfiguration des Redaktionsservers:

```yaml
catalog:
  sources:                           # Standard, sobald er läuft: der offizielle Katalog, mit eingebautem Schlüssel
    - url: https://catalog.camus.io/packages.json
  check: 1h                          # wie oft nach neuen Versionen und Abschaltungen gesucht wird (umgesetzt); 0: nur, wenn die Ansicht öffnet
# catalog: {sources: []}             # kein Katalog: keine Anfrage, keine Katalogansicht
```

Bis `catalog.camus.io` läuft, gibt es keine voreingestellte Quelle: Jede Quelle wird mit ihren Schlüsseln konfiguriert
(umgesetzt).

**Ein Ordner** der Maschine ist auch eine Quelle (umgesetzt): `dir` statt `url`, mit dem, was `camus package index`
liest (Abschnitt 7). Seinen Index macht Camus selbst, neu, sobald sich seine Dateien ändern. Für die Entwicklung von
Paketen kann ein Ordner ohne Signaturen sein:

```yaml
    - dir: ./catalog                 # die ZIPs von camus package pack -o ./catalog <Verzeichnis>, Seiten nach Wunsch
      unsigned: true                 # keine Schlüssel: die Aussagen entstehen aus den ZIPs, für den Katalog localhost
```

Seine Pakete werden so installiert, wie sie sind, sonst in allem geprüft; ihre `package.yaml` sagt `unsigned: true`, der
Server warnt beim Start, und die Ansicht zeichnet die Quelle aus. Nur ein Ordner kann unsigniert sein: Ein Katalog im
Internet braucht immer seine Schlüssel. Das Repository von Camus hat einen solchen Ordner, `catalog/`, mit seinen
eigenen Erweiterungen und Themes und Bildern von jedem auf einem Bildschirm und auf einem Handy, und die
Beispielkonfiguration nennt ihn (umgesetzt).

Die Quelle eines anderen Katalogs nennt ihre Schlüssel:

```yaml
    - url: https://extensions.example.org/packages.json
      keys: {example-2027: "MCowBQYDK2VwAyEA…"}    # ID: der öffentliche Schlüssel (Base64 seines DER)
      builders: {ci-2027: "MCowBQYDK2VwAyEA…"}     # die Schlüssel seiner Pipelines: nur, was sie bauten (5; umgesetzt)
```

**Die Ansicht** (umgesetzt). *Erweiterungen* bekommt einen Reiter **Katalog** neben den installierten Erweiterungen und
Themes: eine Karte je Paket mit Icon, erstem Bild, Titel, Kurzbeschreibung (in der Sprache der Oberfläche, wo der
Katalog sie hat), Autor, neuester Version und ob es zu diesem Camus passt; eine Suche und Filter (Erweiterungen oder
Themes, Schlagwörter). Eine Karte öffnet die Details: die Bilder, die lange Beschreibung, die Lizenz, die Versionen mit
ihren Änderungen und den Link zu seiner Seite im Katalog. Die Bilder kommen über den Redaktionsserver
(`GET /_camus/api/catalog/image`, nur die, die der Index einer Quelle nennt, und eine Weile vorgehalten). Der Reiter der
installierten Pakete nennt, woher jedes kam, und entfernt eines, das keine Site nutzt.

**Installieren** (umgesetzt: `POST /_camus/api/catalog/install` mit Quelle, Name und Version; Rolle `admin`): Der
Redaktionsserver lädt das ZIP herunter, prüft Größe, Hash, Signatur, den Build, wo die Quelle Builder nennt, und ob es
zurückgezogen wurde, entpackt es in den Grenzen, lädt es probeweise und prüft es mit jeder Site, die es nutzt, und
schreibt es erst dann mit seinem `package.yaml` in den Arbeitsstand. Er antwortet mit dem, was er geschrieben hat, und
*Änderungen* zeigt es als **„Erweiterung …“** oder **„Theme …“**. Wie jede schreibende Anfrage der Redaktions-API wird
die Installation festgehalten, hier mit Katalog, Name, Version, Hash und Schlüssel, und, wo ein Builder sie gebaut hat,
mit Repository, Commit und dem Schlüssel des Builders.

**Aktualisieren** ist dasselbe mit einer neueren Version: Das Verzeichnis wird ersetzt. Wo Dateien lokal geändert
wurden, nennt Camus sie vorher; der Stand davor bleibt in den Releases. Eine ältere Version fragt vorher, ebenso ein von
Hand oder aus einem anderen Katalog installiertes Paket (`409` mit den Gründen; dieselbe Anfrage mit
`"confirm": true` ersetzt es), und ebenso eine Version, deren `changes` Seiten ändern würden oder die Seiten beim
Veröffentlichen scheitern ließe: Die Gründe nennen sie, und ist sie installiert, bringt Camus die Seiten und ihre
Entwürfe in die Form der Version (die Antwort sagt, wie viele: `migrated`; siehe [*Ein Typ oder ein Element, das sich
ändert*](CONCEPTS.de.md#ein-typ-oder-ein-element-das-sich-ändert)). Die schon installierte Version antwortet, dass sich
nichts ändert.
`GET /_camus/api/catalog` zeigt, was jede Quelle anbietet und was davon installiert ist, mit einem Update, das sein
Katalog anbietet, und dem Grund, wo es zurückgezogen wurde (umgesetzt), und die Ansicht zeigt es (umgesetzt).

**Vertrauen vor einem Update** (umgesetzt): Eine neue Version wird erst nach dem **Mindestalter** ihres Katalogs als
Update angeboten (`min_age`, für eine Adresse 72 Stunden ohne Angabe), gezählt ab dem Moment, in dem diese
Installation sie zum ersten Mal sah, damit eine mit einem gestohlenen Schlüssel signierte oder von einer übernommenen
Pipeline gebaute Version zurückgezogen werden kann, bevor sie sich verbreitet. Sie vorher zu installieren, fragt erst,
mit dem Tag, ab dem sie angeboten würde. Eine **Zustimmung nennt ihr Paket** über den Hash des gezeigten ZIPs
(`sha256`): Wo der Katalog das Paket hinter derselben Version zwischendurch getauscht hat, hält die Installation an,
und die Ansicht bittet, noch einmal hinzusehen. Beides steht in [*Der Katalog*](CONCEPTS.de.md#der-katalog) in
CONCEPTS.de.md.

**Die KI-Prüfung** (umgesetzt): Wo der Redaktionsserver den KI-Dienst hat (siehe [AI.de.md](AI.de.md)), lässt ein
Administrator ihn eine Version prüfen, bevor er sie installiert: **Prüfen** in der Zeile der Version
(`POST /_camus/api/catalog/review` mit der Quelle, dem Namen, der Version und dem Hash ihres ZIPs; Rolle `admin`). Der
Redaktionsserver lädt das ZIP herunter und prüft es wie für eine Installation, und der Dienst liest die Textdateien des
Pakets mit nummerierten Zeilen, in Teilen von etwa 40.000 Zeichen, höchstens 25 (ein Paket mit mehr wird nicht
geprüft). Er nennt, was Daten von Besuchern oder der Redaktion anderswohin schickt, Code von einem anderen Host lädt,
die API des Redaktionsservers nutzt, verbirgt, was es tut, Besucher verfolgt, täuscht, ihre Rechner für anderes nutzt
oder Eingaben ungeschützt in eine Seite setzt, jeden Befund damit, wie ernst er ist, und den Zeilen, die er zitiert.
Camus prüft jedes Zitat an den Dateien: Ein Befund, dessen Zeilen sein Zitat nicht enthalten oder der eine Datei
nennt, die das Paket nicht hat, wird verworfen und gezählt, und die Ansicht zeigt die Zeilen der Datei, nie das Zitat
des Modells. Bilder, Schriften und minimierte Dateien (eine Zeile länger als 2.000 Zeichen) werden nicht gelesen und
genannt. Das Paket kann die Prüfung nicht lenken: Seine Dateien sind Daten, jede mit einer Marke begonnen, die in
jeder Prüfung neu ist, und Text darin, der einen Prüfer anspricht, ist selbst ein Befund. Die Befunde liegen neben den
Releases, nach dem Hash des ZIPs (`catalog-reviews/` in `publish.dir`), damit jeder Administrator sie in den
Versionen des Pakets sieht (`GET /_camus/api/catalog/review?sha256=…`); das Audit hält jede Prüfung fest
(`package.review`), und eine Version zu installieren, in der die Prüfung Ernstes fand, fragt erst. Eine Prüfung, die
nichts findet, ist ein Hinweis, kein Versprechen: Ein Modell kann übersehen, was schadet, und die Prüfung ersetzt
weder die Signatur noch das Mindestalter noch einen Blick in den Code. Ihre Anfragen zählen gegen das Tageslimit des
Administrators, eine je Teil, und `ai.functions.review` kann ihr ein eigenes Modell geben.

**Die Suche nach Updates** (umgesetzt): Der Redaktionsserver, der arbeitet (siehe
[*Active/Passive*](OPERATIONS.de.md#activepassive) in OPERATIONS.de.md), ruft den Index jeder Quelle beim Start und alle
`check` ab, mit `If-None-Match`, und immer, wenn die Ansicht öffnet. Die installierten Pakete zeigen *Update auf 1.3.0*,
*Zurückgezogen: …*, *Abgeschaltet: …* und *Lokal geändert*, und der Menüeintrag *Erweiterungen* zählt die Updates und
Rückzüge (`GET /_camus/api/catalog/news`). Wo E-Mail eingerichtet ist, erfährt jeder Administrator von jedem einmal,
einen Rückzug zuerst: Was ihm gesagt wurde, steht bei seinen Benutzereinstellungen, so sagt ein Neustart nichts doppelt,
und wer Administrator wird, erfährt, was offen ist. Dass eine installierte Version nach einem Update von Camus nicht
mehr zu ihm passt, wird noch nicht gezeigt.

**Die Anfragen** an einen Katalog gehen über den Proxy der Umgebung (`HTTPS_PROXY`) und sagen
`User-Agent: Camus/<version>`, sonst nichts über die Installation. So erreicht wird nur der Host des Index, den die
Konfiguration nennt: Ein Bild oder ein Paket, das der Index auf einem anderen Host nennt, und jeder Schritt einer
Weiterleitung weg vom Host des Index wird nur von einer Adresse im Internet und ohne den Proxy geholt, denn diese
Adressen bestimmt der Katalog, und sie führten sonst in das Netz des Servers (seine privaten Adressen, die Metadaten
seiner Cloud).

## 7. catalog.camus.io

**Eine Camus-Site mit der Erweiterung `catalog`,** die mit Camus kommt (`extensions/catalog`), sodass jeder einen
Katalog betreiben kann: ein Unternehmen für seine eigenen Erweiterungen, oder später der Katalog Dritter.

* **Der Typ `package`,** eine Seite je Paket (`/packages/club`): seine Art, die Felder des Manifests, die Bilder,
  Schlagwörter, die lange Beschreibung als Inhaltselemente, und die Versionen, jede mit ihrem ZIP (einer Datei der
  Seite), ihrer Signatur und ihren Änderungen. Die Ansichten der Erweiterung zeigen die Übersicht als Karten mit Filtern
  und die Seite mit ihren Bildern; das Theme der Site gibt ihnen ihr Aussehen.
* **Der Index** ist die JSON-Ansicht der Übersicht, `https://catalog.camus.io/packages.json`:

  ```json
  {
    "format": "camus.catalog/v1",
    "catalog": "catalog.camus.io",
    "packages": [{
      "name": "club", "kind": "extension", "title": "Club", "description": "For a club or an association: …",
      "translations": {"de": {"Club": "Verein", "For a club or an association: …": "Für einen Verein: …"}},
      "author": "Camus", "license": "…", "homepage": "…", "page": "https://catalog.camus.io/packages/club",
      "icon": "https://catalog.camus.io/packages/club/icon.svg",
      "pictures": ["https://catalog.camus.io/packages/club/jobs.webp"], "tags": ["association"],
      "versions": [{"version": "1.2.0", "camus": ">=1.4", "url": "https://catalog.camus.io/packages/club/club-1.2.0.zip",
                    "size": 48213, "sha256": "9f2c…", "published": "2026-12-01T10:00:00Z",
                    "key": "camus-2026", "signature": "…", "changes": "…"}],
      "withdrawn": [{"version": "1.1.0", "reason": "…", "time": "…", "key": "camus-2026", "signature": "…"}]
    }]
  }
  ```

  Camus bildet aus diesen Feldern die Aussagen aus Abschnitt 5 und prüft die Signaturen daran; die Adressen sind nicht
  signiert, damit ein Spiegel sie ändern kann, und dürfen relativ zur Adresse des Index sein. Eine zurückgezogene
  Version wird unter `versions` nicht mehr angeboten. Bis die Erweiterung läuft, macht `camus package index` einen
  solchen Index aus einem Ordner mit ZIPs, ihren Signaturen und Rückzügen, und der Seite jedes Pakets daneben,
  `<name>.yaml` mit Bildern, Schlagwörtern, Seite und Änderungen (umgesetzt), den jeder Webserver ausliefern kann. Für
  den Index bekommt der Core, was eine Erweiterung noch nicht kann: die JSON-Ansicht (`.json`) eines eigenen Typs aus
  einem eigenen Template, statt der eingebauten. Das dient auch anderen Erweiterungen, die ihren Typen eine eigene
  Headless-Form geben wollen.
* **Eine Version veröffentlichen:** `camus package pack <dir>` macht das ZIP (für dieselben Dateien dieselben Bytes),
  `camus package sign -key <datei>` die Signatur, `camus package attest` in der Pipeline, wo sie gebaut wurde (siehe
  Abschnitt 5), und `camus package publish -catalog <adresse>` schreibt sie über die Redaktions-API des Katalogs in die
  Seite des Pakets und legt die Seite beim ersten Mal aus dem Manifest an. Bilder, Beschreibung und Schlagwörter werden
  im Katalog bearbeitet wie auf jeder Site. Die Version geht mit einem Veröffentlichen live, das die Vier-Augen-Freigabe
  des Katalogs abdeckt; eine Pipeline kann jeden Schritt außer der Freigabe übernehmen.
* **Die Pakete von Camus selbst** (Club, Culture, Aurora, Paper …) bleiben im Repository von Camus, dessen Demo und
  Tests sie nutzen; ein Release von Camus packt, signiert und veröffentlicht sie.
* **Der Code** der Erweiterung und der Befehle ist offen, mit Camus; der Inhalt des Katalogs liegt in seinem eigenen
  Camus.

## 8. Zählen

Der Katalog zählt mit der Besucherstatistik von Camus, die kein Cookie braucht und keine Adresse behält (ein gesalzener
Hash des Tages in einem HyperLogLog):

* **Die Seiten des Katalogs:** Aufrufe, Besuche und Quellen, wie auf jeder Site.
* **Die Abrufe des Index,** je Tag und je Version von Camus aus dem `User-Agent`. Jeder Redaktionsserver, der nach
  Updates sucht, fragt etwa einmal am Tag: Das zeigt, wie viele Installationen nachsehen und welche Versionen von Camus
  laufen, ohne eine von der anderen zu unterscheiden.
* **Die Downloads,** je Paket, Version und Tag, die von Menschen und die von Programmen getrennt: Ein Download durch
  Camus ist eine Installation oder ein Update.

Heute zählt die Statistik eine Datei nur, wenn ein Browser sie geöffnet hat. Sie braucht zwei Dinge mehr, die auch
anderen Sites nützen: die Dateien, die ein Programm abruft (eine Site wählt das für ihre Downloads), und die Abrufe
einer Ansicht wie des Index, nach Programm und seiner Version.

Mehr wird nicht gesendet oder behalten: keine ID der Installation, keine Liste dessen, was sie installiert hat, keine
Adresse. Wer nicht einmal die Anfrage will, schaltet den Katalog ab oder nutzt einen Spiegel.

## 9. Geschlossene Netze und Editionen

* **Ein Spiegel:** `camus catalog mirror -from https://catalog.camus.io/packages.json -to <verzeichnis oder s3://…>`
  kopiert den Index und die Pakete, prüft unterwegs jede Signatur und schreibt die Adressen der Kopien in den Index.
  Jeder Webserver liefert das Ergebnis aus, oder eine Camus-Site. Eine Quelle mit der Adresse des Spiegels nimmt die
  Schlüssel von `catalog.camus.io`, denn ihr Index nennt weiter diesen Katalog.
* **Editionen** bekommen eine Nahtstelle für ihre Regeln: die voreingestellten Quellen (eine Edition kann ohne jede
  starten) und eine Richtlinie, die jede Installation bestehen muss (nur Schlüssel aus einer Liste, kein Upload von
  Hand). Regeln für die Freigaben, die Editionen mitbringen können, können für alles, was `/extensions` oder `/themes`
  ändert, eine weitere Freigabe verlangen.

## 10. Stufen

1. **Pakete** (umgesetzt): der Upload von Erweiterungen, die neuen Felder des Manifests, der reservierte Name
   `package.yaml`, und `camus package keygen`, `pack`, `sign` und `verify`.
2. **Der Katalog in Camus:** die Quellen, der Index, Installieren und Aktualisieren mit `package.yaml`, Entfernen,
   `camus package withdraw` und `index`, Ordner als Quellen, unsignierte für die Entwicklung von Paketen, und die
   Katalogansicht mit ihren Bildern, die Suche nach neuen Versionen und Rückzügen, die E-Mail, die KI-Prüfung und wo
   eine Version gebaut wurde (`camus package attest`, Builder) (umgesetzt); die Nahtstelle für Editionen (geplant).
3. **catalog.camus.io:** die Erweiterung `catalog`, die JSON-Ansicht der Typen einer Erweiterung, das Zählen von
   Programmen und des Index, `camus package publish`, und die Site mit den Paketen von Camus.
4. **Der Spiegel:** `camus catalog mirror`.

Stufe 1 nützt auch ohne Katalog: Sie schließt die Lücke beim Upload. Stufe 2 lässt sich vor Stufe 3 an einem Ordner
oder einem Katalog aus Dateien erproben.

## 11. Was bewusst nicht kommt

* **Plugins aus dem Katalog.** Sie sind Programme: Das Image oder ein Sidecar bringt sie mit, die Konfiguration des
  Servers nennt sie. Ein Katalog darf eines beschreiben und darauf verlinken; Camus installiert es nicht.
* **Updates, die von selbst live gehen.** Ein Update ist eine Änderung des Arbeitsstands und geht mit einem
  Veröffentlichen live.
* **Kostenpflichtige Pakete.** Der Katalog ist frei: Ein Download braucht kein Konto und keinen Lizenzschlüssel.
* **Abhängigkeiten zwischen Paketen,** vorerst: Eine Erweiterung bringt ihre Themes mit, und der Katalog installiert
  keine andere mit ihr. Eine, die einen Typ einer anderen um Felder ergänzt (`extend` in ihrer `types.yaml`), lässt sich
  nur für eine Site wählen, die jene auch nutzt.
* **Telemetrie** über das Zählen aus Abschnitt 8 hinaus.

## 12. Offene Entscheidungen

* **Wo `catalog.camus.io` läuft,** und wer es betreibt.
* **Der Schlüssel:** Vorerst bewahrt ihn sein Betreuer offline auf (siehe 5). Offen ist, wer sonst signieren darf, wann
  er wechselt, ob er in ein KMS wandert, und ob die Pipeline des Repositorys die Pakete von Camus mit dem Schlüssel
  eines Builders bezeugt, den die voreingestellte Quelle nennt.
* **Die Lizenzen** des Katalogs und der Pakete von Camus, die der Lizenz von Camus folgen.
* **Der Katalog Dritter:** sein Name, wer ein Paket prüft, bevor es gelistet wird (die Site des Katalogs könnte die
  KI-Prüfung aus Abschnitt 6 an jeder eingereichten Version laufen lassen, bevor Menschen entscheiden, und sie aus dem
  Commit, den ihr Build nennt, noch einmal packen), die Schlüssel der Herausgeber, ein Index, signiert wie TUF es
  beschreibt, und die Namensräume für Erweiterungen, die [ROADMAP.de.md](ROADMAP.de.md) für dann vorsieht.
