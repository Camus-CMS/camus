# Camus DAM: die Medienverwaltung als Digital Asset Management

[English](DAM.md) · **Deutsch**

> **Status: Konzept.** Die Stufen 1 bis 3 sind umgesetzt (siehe [*Medien*](CONCEPTS.de.md#medien) und
> [*Bildvarianten*](CONCEPTS.de.md#bildvarianten) in CONCEPTS.de.md), bis auf die gemeinsamen Inhalte der Bibliothek
> (4.2.2) und die Vorschaubilder für PDFs und Videos (4.3); Stufe 4 ist geplant. Dieses Dokument beschreibt, wie die
> Medienverwaltung von Camus zu einem schlanken Digital Asset Management (DAM) wächst: Bilder, Dokumente und Videos
> einmal beschreiben, ihre Rechte kennen, sehen, wo sie verwendet werden, und sie über mehrere Sites hinweg nutzen.

## Inhalt

1. [Ziel](#1-ziel)
2. [Was Camus vor dem DAM hatte](#2-was-camus-vor-dem-dam-hatte)
3. [Grundsätze](#3-grundsätze)
4. [Stufen](#4-stufen)
5. [Was bewusst nicht kommt](#5-was-bewusst-nicht-kommt)
6. [Offene Entscheidungen](#6-offene-entscheidungen)
7. [TODO](#7-todo)

## 1. Ziel

Ein eigenes DAM-System neben Camus (Bynder, Fotoware, Celum, ResourceSpace …) ist für die meisten Redaktionen zu viel:
noch ein Login, noch ein Datenbestand, und das Bild auf der Website ist doch wieder eine Kopie. Camus soll das, was eine
Redaktion an einem DAM wirklich braucht, selbst können:

* **Beschreiben:** Bildbeschreibung (Alternativtext), Bildunterschrift, Urhebervermerk und Nutzungsrechte einmal am
  Medium pflegen, nicht auf jeder Seite neu.
* **Rechte kennen:** wissen, unter welcher Lizenz ein Bild steht und bis wann es genutzt werden darf, und es danach
  nicht mehr zeigen.
* **Wiederfinden:** Schlagwörter, Suche, Filter, und die Angaben, die schon in der Datei stehen (IPTC/XMP), übernehmen.
* **Überblicken:** sehen, wo ein Medium verwendet wird, was unbenutzt herumliegt und wo etwas fehlt.
* **Teilen:** ein Bild in mehreren Sites verwenden, ohne es zu kopieren, und ebenso Textbausteine und Daten.

Wer schon ein DAM hat (etwa eine große Organisation), soll es anbinden können (Stufe 4), ohne dass Camus seine Stärken
verliert: unveränderliche Releases, ein Audit-Server, der zeigt, was wann live war, und keine Abhängigkeit des
Live-Servers von fremden Diensten.

## 2. Was Camus vor dem DAM hatte

Vieles, was ein DAM ausmacht, war schon da, als dieses Konzept entstand. Es fehlte vor allem das, was ein Medium
beschreibt, und der gemeinsame Bestand; die Tabelle zeigt den Stand von damals.

| Bereich | vorhanden | fehlt |
|---|---|---|
| Ablage | Medien im Inhaltsbaum jeder Site, Ordner, Upload per Drag & Drop, Erkennung getarnter Dateien | ein gemeinsamer Bestand für mehrere Sites (Stufe 2), Streaming-Upload großer Dateien |
| Versionen | jedes Medium ist Teil jedes Releases, inhaltsadressiert (SHA-256) wie in Git; Teilveröffentlichung, Wiederherstellen, Audit | Duplikate beim Upload erkennen (Stufe 2) |
| Metadaten | eigene `_meta`-Datei neben jeder Datei, per Schema erweiterbar; Schlagwörter für Dateien und Ordner | Beschreibung, Bildunterschrift, Urheber, Rechte, Ablauf (**Stufe 1**) |
| Verwendung | Link-Check kennt jeden `ref:`-Verweis; ein verwendetes Medium kann nicht gelöscht werden | „Wo verwendet?“ in der Oberfläche (**Stufe 1**) |
| Ausspielung | Bildvarianten (Breiten-Whitelist, WebP verlustfrei, EXIF-Drehung), Streaming, Range-Requests, `<picture>` | Zuschnitte und Fokuspunkt, verlustbehaftetes WebP/AVIF (Stufe 3) |
| Anbindung | Upload-API | Schnittstelle zu externen DAMs (Stufe 4) |

## 3. Grundsätze

1. **Camus bleibt die Quelle dessen, was auf der Website steht.** Eine Datei und ihre Metadaten liegen im Inhaltsbaum,
   werden zusammen veröffentlicht, wiederhergestellt, kopiert und verschoben, und jedes Release enthält beide. Was der
   Audit-Server für einen Zeitpunkt zeigt, ist vollständig.
2. **Keine eigene Datenbank, kein eigener Dienst.** Metadaten sind YAML-Dateien wie alles andere; sie funktionieren mit
   jedem Speicher (Dateisystem, SQL, Git) und mit jeder Werkzeugkette, die Dateien schreibt.
3. **Einmal beschreiben, überall nutzen.** Was am Medium steht, gilt überall dort, wo eine Seite nichts Eigenes sagt.
   Eine Seite kann es für sich überschreiben.
4. **Kopieren, nicht verlinken.** Auch ein Bild aus einem externen DAM wird in Camus übernommen. Ein Verweis auf eine
   fremde Adresse würde Releases veränderlich machen, den Live-Server vom DAM abhängig machen und Besucher an Dritte
   weiterreichen.
5. **Whitelists statt freier Parameter.** Wie bei den Bildbreiten: Seitenverhältnisse und Formate sind festgelegt, damit
   niemand den Server mit beliebigen Varianten beschäftigen kann.
6. **Vorschlagen, nicht entscheiden.** Angaben aus der Datei (und später Vorschläge einer Bilderkennung) füllen nur
   leere Felder; was eine Redakteurin eingetragen hat, überschreibt nichts davon.
7. **Barrierefreiheit zuerst.** Ein Bild ohne Beschreibung ist ein Mangel, den Camus sichtbar macht, nicht verschweigt.

## 4. Stufen

### 4.1 Stufe 1: Metadaten, die wirken (umgesetzt)

**Felder.** Die Metadaten einer Datei (`files.meta` in `core.yaml`) bekommen neben den Schlagwörtern:

| Feld | Art | für | Bedeutung |
|---|---|---|---|
| `title` | Text | Dokumente | der Titel eines Dokuments (ein PDF, eine Word-Datei), wo die Site es nennt, etwa in den Treffern ihrer Suche; ohne ihn der Name der Datei |
| `alt` | Text | Bilder | Bildbeschreibung für Screenreader; gilt überall, wo eine Seite keine eigene hat |
| `decorative` | ja/nein | Bilder | nur Schmuck: braucht keine Beschreibung, Screenreader überspringen es |
| `caption` | Text | Bilder | Bildunterschrift, wo das Theme eine zeigt und die Seite keine eigene hat |
| `credit` | Text | alle | Urhebervermerk, so wie er genannt werden soll („Foto: Anna Berg“); je nach Theme beim Bild |
| `license` | mehrzeilig | alle | Lizenz, Vertrag, Erlaubnis („CC BY 4.0“, „nur Website, Agentur X bis 2027“); nur intern |
| `expires` | Datum | alle | nutzbar bis einschließlich diesem Tag (Zeitzone der Site); danach zeigt die Site die Datei nicht mehr |

Ein Feld kann auf Arten von Dateien beschränkt sein (`kinds: [image]`): ein PDF fragt nicht nach einer Bildbeschreibung.
Ein Theme oder eine Erweiterung fügt eigene Felder hinzu wie bisher.

**In anderen Sprachen.** Auf einer Site mit mehreren Sprachen lassen sich die Texte einer Datei (Titel, Beschreibung,
Bildunterschrift, Urhebervermerk; nicht die Rechte, die Schlagwörter oder sonst etwas, das in jeder Sprache gleich ist)
in jeder weiteren Sprache schreiben, unter `translations` in derselben Metadaten-Datei; eine Seite in dieser Sprache
zeigt sie, und den Text, wie er ist, wo es keinen gibt. Der Dialog der Metadaten hat einen Abschnitt je Sprache, unter
jedem Feld der Text, wie er ist; der einer Datei der Bibliothek bietet die weiteren Sprachen aller Sites an.

```yaml
alt: Die Bühne im Sommer
translations:
  en: {alt: The stage in summer}
```

**Angaben aus der Datei.** Beim Upload liest Camus die eingebetteten Metadaten (IPTC-IIM und XMP aus JPEG, XMP und
Textfelder aus PNG, XMP aus WebP; die gepackten Textfelder eines PNG werden zusammen höchstens auf 1 MB entpackt, ein
Feld danach wird nicht gelesen) und füllt damit die leeren Felder:

| Camus | IPTC/XMP |
|---|---|
| `alt` | *Alt Text (Accessibility)* (`Iptc4xmpCore:AltTextAccessibility`) |
| `caption` | *Description* (`dc:description`, IIM 2:120) |
| `credit` | *Credit Line* (`photoshop:Credit`, IIM 2:110), sonst *Creator* (`dc:creator`, IIM 2:80) |
| `license` | *Copyright Notice* (`dc:rights`, IIM 2:116) und *Rights Usage Terms* (`xmpRights:UsageTerms`) |
| `tags` | *Keywords* (`dc:subject`, IIM 2:25), zu den vorhandenen hinzu |

Für Dateien, die schon da sind, bietet der Dialog der Metadaten an, was in der Datei steht, und für mehrere gewählte
Dateien gibt es „Angaben aus den Dateien übernehmen“. Auch dabei werden nur leere Felder gefüllt.

**Auf der Website.** `Picture` nimmt die Bildbeschreibung der Seite, sonst die des Mediums; ein als Schmuck markiertes
Bild bekommt `alt=""`. Für Karten und Teaser, in denen das Bild neben dem Titel nur schmückt, gibt es die Option
`decorative`. Neue Bausteine für Templates: `AltText ref eigene`, `Caption ref eigene`, `Credit ref` und
`MediaMeta ref`. Die mitgelieferten Themes zeigen Bildunterschrift und Urhebervermerk; `og:image:alt` und die
Bildbeschreibung im Feed greifen ebenso auf das Medium zurück.

**Ablauf der Rechte.** Ab dem Tag nach `expires` zeigen die Seiten das Bild nicht mehr (die Templates lassen es weg wie
eine fehlende Datei), und der Live-Server liefert die Datei mit `410 Gone` nicht mehr aus, auch keine Variante. Das
geschieht von selbst, ohne dass jemand veröffentlicht: Seiten mit einem solchen Bild werden nur bis zum Ablauf
zwischengespeichert, und die Datei selbst wird nie länger als bis dahin als cachebar ausgeliefert. Die Redaktion und der
Audit-Server sehen die Datei weiterhin. Das ist bewusst kein Riegel beim Publizieren: Der würde ein abgelaufenes Bild
nicht von der Website nehmen, aber jede Veröffentlichung aufhalten, auch die, die nichts damit zu tun hat.

**Überblick.** Die Medienansicht zeigt an jeder Datei, wo sie verwendet wird (mit Links zu den Seiten), und markiert,
was fehlt oder bald endet: *keine Bildbeschreibung*, *nicht verwendet*, *läuft am … ab* (30 Tage vorher), *abgelaufen*.
Ein Filter zeigt genau diese Dateien. Die Übersicht der Änderungen nennt vor dem Veröffentlichen für jede Site mit
Änderungen, wie viele verwendete Bilder keine Beschreibung haben und wie viele Dateien abgelaufen sind oder bald
ablaufen, mit einem Link in die gefilterte Medienansicht. Ein Bild gilt als beschrieben, wenn das Medium eine
Beschreibung hat, als Schmuck markiert ist, oder jede Seite, die es zeigt, ihm eine eigene gibt (`image_alt` neben
`image`, `alt` in einem Bild-Element, `<feld>_alt` neben `<feld>`).

### 4.2 Stufe 2: die Bibliothek, ein gemeinsamer Bestand für alle Sites

Die Bibliothek ist ein Bereich des virtuellen Dateisystems unter `/library`, ein eigener Mount wie der Site-Store, und
wird mit allem anderen veröffentlicht. Sie ist aufgebaut wie das Stammverzeichnis einer Site, nur ohne Host und ohne
Theme: Sie hält, was keine eigene Adresse hat, aber von allen Sites verwendet wird. Nicht nur Medien:

| Was | Vereine | Unternehmen |
|---|---|---|
| Medien | Logos von Partnern und Sponsoren, Satzung, Beitrittsformular | Markenbilder, Formulare, Produktinformationen |
| Textbausteine | Mitgliedsbeitrag, Spendenhinweis | Impressum, Datenschutz, AGB, Disclaimer |
| Strukturierte Daten | Orte, Personen (der Vorstand auf mehreren Sites) | Filialen, Ansprechpartner, Preise |

```
/library
  media/       Bilder, PDFs, Videos (das Standardziel für Uploads, wie /media in einer Site)
  bausteine/   gemeinsame Textbausteine (Models, später)
  …            was Erweiterungen an Typen mitbringen (Orte, Personen, Filialen)
```

Ob etwas ein Medium oder ein Inhalt ist, entscheidet wie in einer Site der Dateityp, nicht der Ordner; `media/` ist eine
Konvention. Die Unterordner erlauben eigenen Speicher (ein eigener Mount für `/library/media`; das längste Präfix
gewinnt). Die Bibliothek hat keine geschützten Bereiche (`access`, siehe [*Geschützte
Seiten*](SITES.de.md#geschützte-seiten)): Was darin ist, ist für jede Site da.

#### 4.2.1 Medien in der Bibliothek (umgesetzt)

* **Verweise:** `lib:/media/logo.svg` in jeder Site, in Feldern wie im laufenden Text
  (`[Satzung](lib:/media/satzung.pdf)`). In der Bibliothek selbst zeigt `ref:/` in die Bibliothek.
* **Auslieferung** unter dem reservierten Pfad `/lib/…` jeder Site (wie `/assets/` für Theme-Dateien), mit
  Bildvarianten, Bildbeschreibung, Urhebervermerk und Ablauf wie die Medien einer Site. Das Ablaufdatum gilt in der
  Zeitzone der Site, die die Datei zeigt.
* **Über die Grenzen der Sites hinweg:** Der Link-Check, der Löschschutz und „Wo verwendet?“ kennen die Verweise aller
  Sites, und wer eine Datei in der Bibliothek umbenennt oder verschiebt, passt auf Wunsch die `lib:`-Verweise aller
  Sites an.
* **Oberfläche:** Die Bibliothek ist eine zusätzliche Quelle der Medienansicht und der Auswahl im Formular und in der
  Seite. In der Übersicht der Änderungen ist sie eine Gruppe für sich: Ihre Änderungen wirken auf alle Sites, die
  Vier-Augen-Freigabe gilt wie überall.
* **Ohne Mount** gibt es keine Bibliothek: Die Oberfläche zeigt sie nicht, und ein `lib:`-Verweis ist ein kaputter Link.
* In den Adressen der API und der Oberfläche heißt sie `library` (`/_camus/api/sites/library/media`, `#/media/library`);
  keine Site kann so heißen.

#### 4.2.2 Gemeinsame Inhalte (geplant)

Textbausteine und strukturierte Daten in der Bibliothek sind Models ohne eigene Adresse: Eine Seite bettet sie ein
(`{{ .Env.Render "lib:/bausteine/impressum" "full" }}`), gerendert mit dem Theme der Site, die sie einbettet. `ref:` in
einem Baustein zeigt in die Bibliothek. Ihre Typen kommen aus dem Kern und aus Erweiterungen, die für die Bibliothek
eingeschaltet werden. „Wo verwendet?“ zeigt vor einer Änderung, welche Seiten welcher Sites sie betrifft.

#### 4.2.3 Weiter in Stufe 2 (umgesetzt)

* **Duplikate erkennen:** Beim Upload nennt Camus die Dateien mit demselben Inhalt in der Site und in der Bibliothek;
  die Oberfläche fragt, ob die Datei übersprungen oder trotzdem hochgeladen werden soll. Gehasht werden nur Dateien
  gleicher Größe, und der Hasher merkt sich, was sich nicht geändert hat. Die Medienansicht zeigt doppelte Dateien an
  und filtert nach ihnen.
* **Große Dateien:** Ein Upload wartet in einer temporären Datei, während er geprüft wird, und kommt als Datenstrom in
  den Arbeitsstand; Veröffentlichen und Wiederherstellen streamen ebenso. Kontingente je Site (`quota` in ihrer
  Definition) und für die Bibliothek; die Medienansicht zeigt, wie viel belegt ist.
* **Viele Dateien auf einmal:** „Angaben setzen …“ setzt Felder für alle gewählten Dateien; ein ZIP-Archiv wird beim
  Upload in den gewählten Ordner entpackt, mit seinen Ordnern, und was nicht hineinpasst, wird genannt.
* **HEIC:** Ein Foto eines iPhones wird beim Upload zu einem JPEG (aufrecht, in sRGB), da kein Browser außer Safari HEIC
  zeigt (`media.convert_heic`, Standard an; HEVC ist in manchen Ländern patentiert).
* **Datenschutz beim Upload:** Die GPS-Daten eines Fotos (EXIF und XMP in JPEG, PNG und WebP) werden aus dem Original
  entfernt, an Ort und Stelle, ohne dass sich sonst etwas an der Datei ändert (`media.strip_location`, Standard an).
* **Pflicht zur Bildbeschreibung:** Wo eine Site Barrierefreiheit verlangt (`accessibility: required`; das BFSG, der
  European Accessibility Act), wird ein Release abgelehnt, das eine Seite der Site ändert, die ein Bild ohne
  Beschreibung zeigt, ebenso eines mit einem anderen Fehler der Barrierefreiheit im Inhalt. Unveränderte Seiten halten
  nichts auf, sodass sich die Regel auch für eine Site mit vielen alten Bildern einschalten lässt.

### 4.3 Stufe 3: Bildbearbeitung (umgesetzt, bis auf die Vorschaubilder)

**Fokuspunkt.** Die Metadaten eines Bildes bekommen das Feld `focus`: die Stelle, auf die es ankommt, in Prozent von
links und von oben, so wie das Bild angezeigt wird (`40% 30%`, nach der EXIF-Drehung; ohne ihn die Mitte). Die Angaben
eines Bildes setzen ihn per Klick ins Bild (Ziehen verschiebt ihn), mit den Pfeiltasten (Umschalt: in Zehnerschritten)
oder durch Eintippen beider Zahlen, und zeigen daneben die Zuschnitte, die er in den Seitenverhältnissen des Servers
ergibt, so geschnitten, wie der Server sie schneidet.

**Ein vorgeschlagener Fokuspunkt.** Camus schlägt vor, wohin ein Bild den Blick zieht, in reinem Go und ohne Dienst: die
Mitte der Gesichter der Menschen darin (pigo, eine Gesichtserkennung in reinem Go, mit der Kaskade von pico für
Gesichter von vorn), sonst was heraussticht, wenn es das Bild klein ansieht (Details, Farbe, Hauttöne). Für eine Site,
die den KI-Dienst ihre Bilder dafür ansehen lässt (`focus`, siehe [AI.de.md](AI.de.md)), schlägt stattdessen das Modell
den Punkt vor: die Gesichter, sonst das Motiv. An zwölf Fotos und Plakaten des Demo-Inhalts ausprobiert, lagen die
Gesichter bei den sechs Fotos mit groß genug abgebildeten Gesichtern richtig, das Modell bei allen zwölf (die
Handschellen auf einem Tisch, der Wagen auf einem Plakat), der alte Vorschlag nach Details und Farbe allein bei etwa
vier. Die Angaben zeigen ihn gestrichelt, mit einem Klick zu übernehmen. Wie Grundsatz 6 sagt, entscheidet er nichts: Er
ist kein Fokuspunkt, bis jemand ihn übernimmt, aber der Bildeditor geht von ihm aus, solange keiner gesetzt ist.

**Zuschnitte** in festen Seitenverhältnissen, eine Whitelist wie die Breiten: `media.variants.ratios` (Standard 16:9,
16:10, 3:2, 4:3, 1:1; `[]` schaltet sie ab), angefragt als `?w=640&ar=16x9`. Ein Zuschnitt ist der größte Teil des
Bildes in dem Verhältnis (seine ganze Breite oder seine ganze Höhe), verkleinert auf die Breite. Er liegt um den
Fokuspunkt, so wie CSS `object-position` es tut: Der Fokuspunkt behält seinen Platz im Bild (einer ein Drittel von links
steht auch ein Drittel von links im Zuschnitt), liegt also immer im Zuschnitt, und ein Theme, das per CSS mit dem
Fokuspunkt als `object-position` zuschneidet, bekommt denselben Teil. Der Fokuspunkt ist kein Parameter der Adresse,
damit niemand beliebige Zuschnitte rechnen lassen kann: Der Server nimmt ihn aus den Metadaten, und er geht in den
Schlüssel des Zuschnitts ein, in sein `ETag` und in seine Version in der Adresse (`v=<hash>-40-30`), sodass ein
verschobener Fokuspunkt neue Adressen ergibt und kein Cache den alten Zuschnitt behält. `Picture` bekommt die Option
`ratio` (`width`/`height` sind die des Zuschnitts), `ImageURL`, `SrcSet` und `ImageSize` ein optionales Verhältnis,
`FocusPosition` liefert den Fokuspunkt für CSS, und `Picture` setzt ihn als `object-position` jedes Bildes, das einen
hat. Ein nicht erlaubtes Verhältnis oder eines, das das Bild schon hat, lässt das Bild ganz. Die mitgelieferten Themes
schneiden ihre Karten und die Bilder der Gruppen zu.

**Verlustbehaftetes WebP und AVIF** (entschieden, siehe 6): libwebp und libavif (mit aom), nach WebAssembly übersetzt
und in reinem Go ausgeführt (`gen2brain/webp`, `gen2brain/avif`, AVIF über wazero). Kein cgo, das Binary bleibt also
statisch, und kein Dienst, der Live-Server hängt also von nichts anderem ab. Ein Foto (ein verlustbehaftetes Original:
JPEG, verlustbehaftetes WebP) wird zu verlustbehaftetem WebP (`webp_quality`, Standard 78) oder AVIF (`avif_quality`,
Standard 55); eine Grafik (PNG, GIF, verlustfreies WebP) bleibt als WebP verlustfrei, damit Text und Kanten scharf
bleiben. `Picture` bietet eine AVIF- und eine WebP-`<source>` an, wo sie nützen (AVIF für Fotos, WebP für alles außer
WebP). Ein Foto, 800 px breit: JPEG 183 KB, WebP 110 KB in 0,24 s, AVIF 78 KB in 0,76 s; langsamer als nativer Code,
deshalb nimmt ein Release seine Varianten mit. Wo libwebp und libavif als Shared Library installiert sind (das Image
`native` des Dockerfiles, siehe [*Build*](OPERATIONS.de.md#build) in OPERATIONS.de.md), nehmen die Encoder diese: AVIF
etwa zehnmal so schnell.

**Die Varianten im Release.** Beim Veröffentlichen rendert Camus die Seiten der Sites mit Änderungen (ihre volle
Ansicht, jede Seite einer Liste, den Feed einer Übersicht) und rechnet die Varianten, die ihre Bilder nennen, bevor das
Release geschrieben wird: jede Breite des `srcset`, jedes Format des `<picture>`, jedes Seitenverhältnis, das die
Templates verlangen, und für eine Adresse ohne Format jedes, das ein Browser bekommen kann. Das Rendern findet sie dort,
wo die Templates sie wirklich verwenden; eine Liste der Breiten würde die Verhältnisse verfehlen. Die Renderings des
HTML des Releases (siehe [*Das HTML der Seiten*](CONCEPTS.de.md#das-html-der-seiten)) nennen sie für die meisten Seiten
schon: Nur die Seiten, die sie nicht abdecken, werden dafür noch einmal gerendert, die ein Besucher ohne Anmeldung nicht
sieht, so wie sie ist oder wie eine Liste sie ihm zeigt, die Formulare und die Feeds. Sie liegen im Release als
gewöhnliche Blobs, in einem eigenen Baum neben dem Inhalt (`variants` neben `root`), je Site unter
`/<Site>/<Pfad des Originals>/<seine Version>/<Variante>`, etwa
`/blog/sites/blog/media/team.jpg/3fa2c1d0e9b8a7f6/w640-16x9-40-30.avif`: Die Version des Originals im Pfad bindet jede
Variante an die Datei, aus der sie entstand, und der Name sagt, welche sie ist. Eine Site ohne Änderungen behält die
Varianten des Releases davor; die anderen übernehmen, was es hat, sodass nur neue Bilder umgerechnet werden, und eine
geänderte Konfiguration der Varianten (ihr Profil, `variant_profile`) rechnet alle neu. Live- und Audit-Server liefern
sie aus dem Release: Ein Live-Server rechnet nichts um (mit `media.variants.release_only` nicht einmal, was einem
Release fehlt, dann liefert er das Original), alle liefern dieselben Bytes, und was ein Besucher bekam, gehört zum
Release, unter seinem Hash wie jede Datei. Das Veröffentlichen wartet auf sie: Es prüft den Arbeitsstand und übernimmt
seinen Inhalt sofort, rechnet die Varianten im Hintergrund, und erst dann wird das Release geschrieben und geht live;
die Redaktionsoberfläche zeigt, wie weit es ist (siehe „Bildvarianten“ in
[CONCEPTS.de.md](CONCEPTS.de.md#bildvarianten)). Ein Notfall geht sofort live, mit den Varianten des Live-Releases. Das
erste Release rechnet jede Variante, die seine Seiten zeigen: für die Demo-Inhalte 1.623 von 361 Bildern, etwa 3 Minuten
auf einem Apple-Laptop mit zwei Umrechnungen gleichzeitig.

**Ein Platzhalter, solange es lädt.** Neben seinen Varianten hat jedes Bild einen Platzhalter: seine Durchschnittsfarbe
und eine Kopie, 12 px auf der längeren Seite, als verlustbehaftetes WebP, eine Datenadresse von etwa hundert Bytes
(`media.Placeholder`, gemacht wie eine Variante, `placeholder.json` im Baum des Release). `Picture` mit der Option
`placeholder: true` setzt ihn als Hintergrund des `<img>` in die Seite, an seinem Fokuspunkt (`background: #7f6a55
url(data:image/webp;…) 40% 30% / cover no-repeat`): Der Browser zieht die winzige Kopie auf die Größe des Bildes, was
sie weichzeichnet, und das Bild deckt sie zu, sobald es da ist. Nur ein Bild, das nichts durchlässt, bekommt ihn: Durch
ein durchsichtiges, etwa ein Logo, schiene er hindurch. Das eingebaute Theme verlangt ihn bei seinen großen Bildern
(Bild, Galerie, Hero, Karten, Medien und Text, das Bildfeld); ein eigenes Theme tut es mit der Option oder schreibt mit
`.Env.Placeholder` sein eigenes Markup. Eine Seite mit eigener Content Security Policy braucht dafür `img-src data:`.
Wie die Varianten nimmt ein Live-Server ihn aus dem Release und macht keinen.

**Ein Bild zu einem neuen bearbeiten.** Wo ein Zuschnitt des Servers nicht genügt (ein Ausschnitt, der kein festes
Verhältnis hat, eine genaue Größe wie 1200 × 630 für einen geteilten Link, ein Ausschnitt aus einem Gruppenfoto),
schneidet der Bildeditor der Medienansicht einen Teil aus einem Bild und verkleinert ihn: mit der Maus gezogen oder
eingetippt, in einem Seitenverhältnis gehalten (frei, das des Originals, die des Servers, hochkant oder ein eigenes),
die Größe mit einem Schieberegler gesetzt oder eingetippt, nie größer als der Ausschnitt, das Format behalten oder
gewechselt; Vorlagen geben Form und Größe auf einmal (geteilter Link 1200 × 630, Beiträge, Story). Das Ergebnis ist ein
neues Bild neben dem Original, das bleibt, wie es ist, mit den Metadaten des Originals (ein abgeleitetes Bild steht
unter denselben Rechten und läuft mit ihnen ab; der Fokuspunkt wandert mit, wo er im Ausschnitt liegt). Oder es ersetzt
das Original, in seinem Format und unter seinem Namen, sodass jede Seite das neue zeigt; die Releases behalten das alte.
Ein neues Bild notiert seine Herkunft (`source`): Das Original nennt, was daraus ausgeschnitten wurde, und bietet an,
Änderungen an Urhebervermerk, Rechten und Ablauf auf diese Bilder zu übertragen, denn ein Teil steht unter den Rechten
des Ganzen. Es ist keine Variante: Es entsteht einmal, durch die Redaktion, und wird wie jedes andere Medium aufbewahrt,
veröffentlicht und beschrieben. Abschnitt 5 widerspricht das nicht: Zuschneiden und Verkleinern ist keine
Bildbearbeitung über Zuschnitte hinaus.

**Ein Zuschnitt je Verwendung.** Das Bild-Element einer Seite wählt das Seitenverhältnis seines Bildes selbst (`ratio`,
aus denen des Servers) und ein anderes für schmale Bildschirme (`ratio_narrow`), ohne neue Datei: `Picture` bietet
diesen Zuschnitt Handys als `<source media=…>` an.

**Das Bild eines geteilten Links** (`og:image`) wird auf die Form zugeschnitten, die die Dienste zeigen (40:21), um den
Fokuspunkt des Seitenbildes, statt dass die Dienste es um seine Mitte schneiden; 40:21 ist neben den konfigurierten
Verhältnissen erlaubt.

**Das Bild eines Posts** (der Feed einer Übersicht, den Dienste zu Instagram, Facebook und anderen posten) braucht eine
Form, die sie alle nehmen: Instagram nimmt 4:5 bis 1,91:1 und lehnt den Rest ab. Ein schmaleres oder breiteres Bild,
etwa ein Plakat, wird nicht beschnitten, sondern ganz in 4:5 oder 40:21 eingepasst (`?ar=4x5&fit=contain`): in der
Mitte, so groß es passt, auf einer Kopie seiner selbst, die den Rest füllt, vergrößert, unscharf und etwas dunkler, wie
die Dienste es mit Bildern in anderer Form tun. Die Unschärfe ist billig: Die Kopie wird auf einem Zweiunddreißigstel
ihrer Größe weichgezeichnet und wieder vergrößert. So eine Variante hat keinen Fokuspunkt; im Release heißt sie
`w1280-4x5-contain.jpg`. 4:5 ist wie 40:21 neben den konfigurierten Verhältnissen erlaubt.

**Ganz zeigen.** Ein Plakat, ein Logo oder ein Bild mit Text soll gar nicht beschnitten werden. Das Feld `whole` seiner
Metadaten (*Ganz zeigen*, ein Häkchen in seinen Angaben) passt es in jedes Seitenverhältnis, das ein Template verlangt,
und in das Bild eines geteilten Links genauso ein: ganz, auf einer unscharfen Kopie seiner selbst
(`?ar=16x9&fit=contain`). Solange das Häkchen gesetzt ist, zeigen die Zuschnitte in den Angaben es so (in CSS: das Bild
mit `object-fit: contain` über einer unscharfen Kopie davon). Ein Theme, das ein Bild allein in CSS beschneidet, ohne
ein Seitenverhältnis zu verlangen, beschneidet es weiterhin.

**Hochformate ganz im Querformat.** Die meisten Plakate und Flyer stehen hochkant, und wenige in der Redaktion setzen
bei jedem ein Häkchen: Ein Bild im Hochformat ohne Fokuspunkt wird auch ohne in jedes Querformat ganz eingepasst, in
einer Programmzeile in 3:2 wie auf einer Karte in 16:10 (`media.WholeIn`). Dort beschnitten, behielte ein Flyer von 600
× 800 nur 600 × 400 von sich, ohne Titel und Datum. Ein Fokuspunkt sagt stattdessen, wo es zu beschneiden ist, wie beim
Porträt eines Menschen; in einem Hochformat oder einem Quadrat wird es beschnitten wie jedes Bild, weil ein Template,
das auf dem Telefon 4:5 verlangt, den Bildschirm gefüllt haben will. Die Zuschnitte in den Angaben des Bildes zeigen es
so, solange es keinen Fokuspunkt hat.

**Vorschaubilder** für PDFs (erste Seite) und Videos (Standbild) über einen optionalen Worker, da dafür externe
Werkzeuge nötig sind (geplant).

### 4.4 Stufe 4: externe DAMs anbinden

* **Provider-Schnittstelle** nach dem Muster der Login-Provider: ein Go-Paket registriert seinen Typ
  (`dam.RegisterProvider`) und kann suchen, eine Datei mit ihren Metadaten liefern und sagen, was sich seit einem
  Zeitpunkt geändert hat. Kandidaten: Bynder, Fotoware, Celum, Canto, Aprimo, Pimcore, ResourceSpace; für Vereine
  Nextcloud oder WebDAV.
* **Auswahl:** Der Medienwähler bekommt je Provider einen Reiter. Was man wählt, wird in die Medien der Site (oder in
  die Bibliothek) kopiert, mit Quelle, ID und Version in den Metadaten.
* **Abgleich:** Ein Job holt neue Versionen in den Arbeitsstand (sie gehen mit dem nächsten Publizieren live, die
  Freigabe gilt wie immer) und übernimmt Ablaufdaten und Rechte, sodass ein im DAM gesperrtes Bild auch ohne
  Veröffentlichung von der Website verschwindet (siehe Stufe 1).
* **Vorschläge per Bilderkennung** für Schlagwörter, abschaltbar und standardmäßig aus, weil die Bilder dafür an einen
  Dienst gehen; immer als Vorschlag, den jemand bestätigt. (Bildbeschreibungen und Fokuspunkte schlägt die
  KI-Unterstützung schon vor, siehe [AI.de.md](AI.de.md).)

## 5. Was bewusst nicht kommt

* Ein eigener DAM-Dienst mit Datenbank neben Camus.
* Verweise auf Dateien in einem externen DAM (Hotlinks) statt einer Kopie.
* Frei wählbare Bildgrößen und Zuschnitte über die URL.
* Bildbearbeitung über Zuschnitte hinaus (Filter, Retusche): dafür gibt es gute Werkzeuge.

## 6. Offene Entscheidungen

* **Gemeinsame Inhalte:** welche Erweiterungen für die Bibliothek gelten, und ob ein Baustein auch eine eigene Adresse
  haben darf (Stufe 2).
* **Ablauf:** `410 Gone` (heute) oder `404`; ob ein abgelaufenes Bild in der Vorschau der Redaktion sichtbar bleiben
  soll (heute verschwindet es dort wie live).
* **Vorschaubilder für PDFs und Videos:** welche Werkzeuge (pdftoppm oder MuPDF, ffmpeg). Wo sie entstehen, entscheiden
  die Varianten: neben dem Redaktionsserver beim Veröffentlichen, abgelegt mit dem Release (Stufe 3).
* **Externe DAMs:** welche zuerst, und ob der Abgleich Dateien im Arbeitsstand ersetzen darf, ohne dass jemand zustimmt.
* **Bilderkennung:** welcher Dienst, wo die Bilder verarbeitet werden, und wer es einschaltet.

## 7. TODO

Die nächsten Schritte, in der Reihenfolge, in der sie sich anbieten. Was eine Entscheidung braucht, verweist auf
Abschnitt 6.

### 7.1 In die Bibliothek verschieben und Duplikate zusammenführen

Anlass: Eine aus einem anderen System übernommene Site hält viele Dateien doppelt oder öfter (in einer 141 von 413, ein
Logo 15-mal in den Ordnern der Veranstaltungen).

- [ ] Verschieben einer Datei oder eines Ordners aus einer Site in die Bibliothek erlauben (heute abgelehnt, nur
  Kopieren geht): nur Medien, keine Seiten; die Verweise der Site (`ref:/media/…`) werden zu `lib:/media/…`, mit der
  Vorschau der Änderungen wie beim Verschieben innerhalb einer Site, und die Metadaten wandern mit.
- [ ] Doppelte Dateien zusammenführen: für eine Gruppe von Zwillingen eine Datei behalten (eine der Site oder eine in
  der Bibliothek), die Verweise aller anderen auf sie umschreiben, die anderen löschen. Metadaten zusammenlegen (leere
  Felder aus den Zwillingen füllen, Schlagwörter vereinen).
- [ ] In der Medienansicht unter „Anzeigen → Doppelte Dateien“ eine Aktion „Zusammenführen …“ mit der Wahl des Ziels und
  der Vorschau, welche Seiten sich ändern.
- [ ] Die Kulturkreis-Site damit aufräumen und prüfen, dass Link-Check und Vorschau danach stimmen.

### 7.2 Gemeinsame Inhalte in der Bibliothek (4.2.2)

- [ ] Entscheiden (siehe 6): welche Erweiterungen für die Bibliothek gelten (Vorschlag: `/library/_site.yaml` mit
      `extensions: […]`, wie bei einer Site), und ob ein Baustein eine eigene Adresse haben darf (Vorschlag: nein).
- [ ] `lib:`-Verweise auf Models auflösen: `Env.Render "lib:/bausteine/impressum" "full"` rendert den Baustein mit dem
  Theme der einbettenden Site; `ref:` im Baustein zeigt in die Bibliothek.
- [ ] Ein Inhaltselement „Baustein“, damit eine Redakteurin einen Baustein ohne Template-Arbeit auf eine Seite setzen
  kann, mit Auswahl aus der Bibliothek.
- [ ] Die Bibliothek in der Inhalte-Ansicht und im Editor: Bausteine anlegen, bearbeiten, löschen (mit Löschschutz über
  alle Sites); die Schemas aus Kern und Erweiterungen der Bibliothek.
- [ ] „Wo verwendet?“ für Bausteine, auch vor dem Veröffentlichen: welche Seiten welcher Sites eine Änderung betrifft.
- [ ] Demo: Impressum und Datenschutzhinweis als Bausteine, verwendet von Blog und Demo-Site.

### 7.3 Stufe 3: Bildbearbeitung (4.3)

- [x] Fokuspunkt in den Metadaten (`focus`), gesetzt per Klick in die Vorschau im Dialog der Angaben.
- [x] Zuschnitte in festen Seitenverhältnissen (`media.variants.ratios`), angefragt als `?w=640&ar=16x9`, um den
  Fokuspunkt; `Picture` bekommt die Option `ratio`; der Schlüssel des Varianten-Caches nimmt das Verhältnis auf.
- [x] Entscheiden (siehe 6), wie verlustbehaftetes WebP/AVIF entsteht (cgo, WebAssembly oder externer Dienst), und es
  umsetzen: WebAssembly.
- [x] Die Varianten beim Veröffentlichen rechnen und im Release ablegen, in einem eigenen Baum neben dem Inhalt; das
  Veröffentlichen läuft im Hintergrund weiter, die Live-Server liefern sie aus dem Release.
- [x] Ein Bildeditor in der Medienansicht: ein Ausschnitt mit der Maus oder eingetippt, in einem Verhältnis,
  verkleinert, als neues Bild mit den Metadaten des Originals gespeichert.
- [ ] Optional: Vorschaubilder für PDFs und Videos über einen Worker (vorher entscheiden, siehe 6).

### 7.4 Kleinere Lücken

- [ ] Verschieben und Kopieren großer Dateien als Datenstrom (heute liest `relocate` jede Datei ganz in den Speicher).
- [ ] Standortdaten auch aus Videos entfernen (MP4/QuickTime-Metadaten).
- [ ] PNG mit komprimiertem XMP: Standortdaten auch dort entfernen (heute bleibt ein komprimierter iTXt-Block
  unverändert).
- [ ] Nur die Seiten rendern, die zeigen können, was sich geändert hat (heute rendert das Veröffentlichen jede Seite
  einer Site mit Änderungen einmal, und jede Seite jeder Site nach einer Änderung der Bibliothek, eines Themes oder
  einer Erweiterung).
