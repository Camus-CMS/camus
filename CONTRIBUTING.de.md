# Zu Camus beitragen

Camus nimmt Issues und Pull Requests auf GitHub entgegen, https://github.com/camus-cms/camus. Eine Frage zur Benutzung
von Camus gehört zu [Q&A in den Discussions](https://github.com/camus-cms/camus/discussions/categories/q-a), nicht in
ein Issue. Auch eine Sicherheitslücke gehört nicht in ein Issue: [SECURITY.de.md](SECURITY.de.md) sagt, wie man sie
meldet. Wer über eine Änderung entscheidet und wie man Maintainer wird, sagt [GOVERNANCE.de.md](GOVERNANCE.de.md), wie
wir miteinander umgehen, [CODE_OF_CONDUCT.de.md](CODE_OF_CONDUCT.de.md).

## Bevor du Code schreibst

* **Ein Fehler:** Öffne ein Issue mit dem, was du getan hast, was du erwartet hast und was stattdessen geschah, der
  Version oder dem Commit, den du betreibst, und den Zeilen des Logs drumherum.
* **Eine Funktion oder eine größere Änderung:** Öffne zuerst ein Issue und beschreibe sie, damit wir uns über den Weg
  einig sind, bevor du Zeit in den Code steckst. Camus ist für alle: Eine Funktion wird für viele Sites entworfen, nicht
  um eine herum.
* **Eine kleine Korrektur** (ein Tippfehler, ein Test, ein offensichtlicher Fehler) kann direkt ein Pull Request werden.

## Das Developer Certificate of Origin

Camus steht unter der [Apache License 2.0](LICENSE), und so auch, was du beiträgst (Abschnitt 5 der Lizenz). Es gibt
keine Contributor License Agreement. Stattdessen trägt jeder Commit eine Zeile

```
Signed-off-by: Dein Name <du@example.org>
```

mit der du das [Developer Certificate of Origin 1.1](https://developercertificate.org) bestätigst: dass du die Änderung
geschrieben hast oder sie unter der Lizenz von Camus beitragen darfst. `git commit -s` fügt die Zeile hinzu, mit Name
und Adresse aus deiner Git-Konfiguration; nimm einen Namen, unter dem man dich kennt. Ein Pull Request mit Commits ohne
diese Zeile wird nicht gemergt. Ausgenommen sind die Pull Requests von Dependabot: Ein Bot bestätigt nichts, und was sie
ändern, ist die Version einer Abhängigkeit.

## Beiträge mit KI

Beiträge, die mit Werkzeugen der KI und mit Coding-Agenten entstanden sind, sind willkommen: Code, Tests, Dokumente und
Übersetzungen. Hinter jedem steht ein Mensch, und um ihn geht es in den Regeln, nicht darum, wer die Zeilen getippt hat:

* **Du stehst für die Änderung ein.** Sieh sie dir ganz an, bevor du sie schickst, versteh, was sie tut und warum, und
  sorg dafür, dass die Tests zu dem, was sie berührt, und `tools/check.sh --quick` durchlaufen; den Rest macht die CI.
* **Ein Agent darf dir die Schritte abnehmen.** Hast du es ihm für diese eine Änderung gesagt, darf er die Commits und
  die Beschreibung schreiben, `git commit -s` ausführen und den Pull Request oder das Issue öffnen. Das Sign-off bleibt
  deins: Damit bestätigst du die Herkunft der ganzen Änderung, des erzeugten Teils eingeschlossen. Ein langes Stück, das
  bekannt aussieht, kann aus Code unter einer anderen Lizenz stammen; finde heraus, woher es kommt, oder lass es neu
  schreiben. Ein Agent, der sich selbst Arbeit sucht und sie von sich aus schickt, ist nicht willkommen.
* **Sag, was geholfen hat.** Eine Zeile im Pull Request genügt: das Werkzeug oder das Modell, und wofür. Ein Commit, den
  zum größten Teil ein Agent geschrieben hat, nennt ihn in einem Trailer, so wie der Agent ihn schreibt
  (`Co-Authored-By: <Modell> <Adresse>`), oder als `Assisted-by: <Werkzeug und Modell>`. Hilfe bei Rechtschreibung,
  Grammatik oder der Übersetzung deiner eigenen Worte musst du nicht erwähnen, hier nicht und nirgends sonst.
* **Reviews dürfen Hilfe haben.** Ein Agent darf dir helfen, auf das Review deines Pull Requests zu antworten, und den
  von jemand anderem prüfen, wenn ein Mensch darum gebeten hat. Lies, was er geschrieben hat, bevor du es abschickst,
  und unterschreib es mit seinem Namen: `🤖 <Agent> (<Modell>)`. Die Freigabe eines Maintainers ist immer die eines
  Menschen.
* **Issues und Diskussionen führen Menschen.** Sag, was du gesehen hast und was du denkst; ein Werkzeug darf dir beim
  Formulieren helfen. Einen Fehler oder eine Sicherheitslücke, die ein Werkzeug gefunden hat, hast du auf Camus, wie es
  ist, nachgestellt, und das Issue nennt die Schritte. Eines, das Code nennt, den Camus nicht hat, oder das niemand
  nachstellen kann, wird geschlossen.

Wer eine dieser Regeln übersieht, bekommt zuerst einen Hinweis und kann es richtigstellen. Nur ein Pull Request, den
sich vor dem Abschicken niemand angesehen hat (Tests, die nicht laufen, Dokumente, die beschreiben, was der Code nicht
tut), kann ohne Review im Einzelnen geschlossen werden. Die Regeln für Agenten in diesem Repository stehen in
[CLAUDE.md](CLAUDE.md), auf die [AGENTS.md](AGENTS.md) verweist.

## Bauen, testen, prüfen

Go 1.26.4 oder neuer, und Node.js 22.22.2 oder ein neueres 22, 24.15 oder ein neueres 24, oder 26 und neuer für die
Tests der Oberfläche (das verlangt jsdom) und die Prüfung von JavaScript und CSS.

```sh
# im Wurzelverzeichnis des Repositorys
go build ./cmd/camus                                     # der Server, als ./camus
go test -race ./...                                      # die Tests von Go
(cd plugin && go vet ./... && go test ./...)             # das Paket für Plugins, ein Modul für sich
(cd internal/ui/test && npm install && npm test)         # die Oberfläche gegen ./camus (jsdom, kein Browser)
golangci-lint fmt && golangci-lint run                   # formatiert und prüft Go (.golangci.yml)
npm install && npm run format && npm run lint            # formatiert und prüft JavaScript, CSS, HTML und JSON
tools/check.sh                                           # alle Prüfungen der CI (--quick: ohne die Tests)
```

Die Tests der Oberfläche nehmen `content/`, `themes/` und `extensions/` so, wie Git sie vorgemerkt hat: Merke eine
Änderung dort mit `git add` vor, bevor du sie laufen lässt. [*Konventionen*](#konventionen) unten nennt die Versionen
der Linter und die Regeln des Codes, [CLAUDE.md](CLAUDE.md) fasst die zusammen, die eine Änderung am häufigsten
verfehlt. Die CI (`.github/workflows/ci.yml`) führt dasselbe bei jedem Pull Request aus, golangci-lint nur mit den
Lintern für Sicherheit und Korrektheit, varnamelen, lll und misspell, und prüft das Sign-off jedes Commits.
`tools/check.sh` führt die Prüfungen der CI auf deinem Rechner aus, `tools/check.sh --quick` alle außer den Tests von Go
und der Oberfläche in Sekunden; nach `git config core.hooksPath tools/githooks` führt Git die schnellen vor jedem Push
aus.

## Geprüft und nicht geprüft

Die Oberfläche wird in über 400 Tests gegen ein echtes Binary geprüft (jsdom, `internal/ui/test`): alle Ansichten,
Speichern, Konflikte, Teil-Publish, Rollback, Wiederherstellen einzelner Dateien und Ordner, Event-Schema im Editor, der
Menü-Editor der Navigation (Pfeile, Tasten, Ziehen), eingebaute Anmeldung (Anmeldeseite, Einrichtung,
Benutzerverwaltung, Passwortwechsel), Kopieren/Verschieben, Uploads, Berechtigungen, XSS und das direkte Bearbeiten
(Blockeditor, Round-Trip Editor ↔ Go-Parser, Konflikte, Kommentarerhalt), die Auszeichnungen, Links und Sprungmarken im
Text (in der Seite und im Formular; 400 Zufallstexte mit Auszeichnungen und Links, die der Editor schreibt und der
Server darstellt, stimmen überein). Das Patchen von YAML ist an über 200.000 Kombinationen aus Datei, Pfad und Wert
geprüft, die aus den Demo-Inhalten stammen. Dazu prüfen Go-Tests Backend, CSRF und statisch die CSP-Konformität (jsdom
erzwingt keine CSP).

Das **Aussehen** prüft jsdom nicht (es rendert nicht). **Im Browser angesehen** (Chromium, Desktop- und Handybreite)
sind alle Ansichten auf Englisch und Deutsch und das direkte Bearbeiten: Tippen an der Einfügemarke, Entwurf (getippter
Text landet von selbst darin), Umschalter „Entwurf | Gespeichert“ samt Scrollposition, Verwerfen, die Werkzeugleisten
von Blöcken, Elementen und Spalten, die Auszeichnungen im Text (die Knöpfe, die Tasten, Tippen nach Strg/⌘+B, die Leiste
in zwei Zeilen auf Handybreite, die Knöpfe über dem Textfeld des Formulars), die Dialoge für Links und Sprungmarken in
der Seite und im Formular, Einstellungsdialog und Typ-Menü, die Werte in der Seite (Auswahl, Datum, Beginn und Ende
einer Veranstaltung, Link, samt Prüfungen), das Menü „Mehr“ in Tabellen und Event-Karten im Raster, der Menü-Editor der
Navigation (seine Ablagezonen mit Drag-Ereignissen, die die Seite selbst schickt), das Ziehen von Elementen in der Seite
mit einer echten Maus (in eine andere Spalte, mit Linie und Chip) und ihr Verschieben mit den Pfeiltasten, die
Erweiterungen (Stellen und Team des Vereins auf der Demo-Site), die Einstellungen einer Site im Formular-Editor
(Speichern, mit der Startseite als Vorschau), der Entwurf des Formular-Editors (die Vorschau folgt jeder Änderung an
ihrer Scrollposition, derselbe Entwurf in der Seite und zurück im Formular, ein YAML, das keine Seite ist, Verwerfen),
die Rückfrage beim Verlassen von Formular und Seite mit Entwurf (bleiben, behalten, verwerfen), die Ansicht „Entwürfe“,
Entwürfe und Konflikte in der Inhaltsliste, das Löschen einer Seite mit Entwurf sowie die Einstellung „Entwürfe immer
behalten“. **Ungeprüft** sind Safari und Firefox, das Ziehen eines Menüeintrags mit echter Maus (die Automatisierung
startet kein natives Ziehen), echte Touch-Eingabe (die Handy-Emulation klickt mit der Maus) und Barrierefreiheit mit
Screenreader; `node internal/ui/test/snapshot.js <Ordner>` schreibt statische Schnappschüsse der Ansichten.

Barrieren, die ein Programm erkennen kann, findet `tools/a11y`: Es lässt axe-core (die Regeln der WCAG 2.1, Stufen A und
AA) in Chrome über jede Ansicht der Redaktionsoberfläche laufen, in den hellen und den dunklen Farben, mit den am
häufigsten geöffneten Dialogen und dem Editor in der Seite, und über die Seiten, zu denen die Navigation jeder Demo-Site
führt; eine Ansicht, die es so breit wie ein Handy prüft, darf auch nicht breiter als das Fenster sein (Reflow). Erst
`go build -o camus ./cmd/camus`, dann `cd tools/a11y && npm install && npm run check` (ein paar Wörter
dahinter prüfen nur die Ansichten und Sites, deren Namen sie enthalten). Es gehört nicht zu `tools/check.sh`, da es
Chrome braucht; lass es nach einer Änderung der Oberfläche oder eines Themes laufen und behebe, was es findet. Was es
nicht erkennen kann (ob ein Text Sinn ergibt, ob die Reihenfolge des Fokus passt), wird mit Tastatur und Screenreader
ausprobiert. Ein Server der UI-Tests hat die Demo-Sites `blog` und `demo`; ein Test, der andere ansieht, nennt sie
(`sites` von `startServer`), denn ein Publish rendert jede Seite jeder Site, und mit allen bräuchten die Tests doppelt
so lange.

## Budgets

Die CI hält Camus an Budgets für Größe und Geschwindigkeit (`tools/budgets/budgets.yaml`): die Größe des Programms für
linux/amd64, wie das Image es baut, wie lange ein Redaktions- und ein Live-Server auf den Demo-Inhalten zum Start
brauchen, und wie lange ein Live-Server braucht, um Seiten (ins Release gerendert) und eine Suche (auf Anfrage
gerendert) zu beantworten, jeweils der Median mehrerer Messungen. Eine Messung über ihrem Budget lässt den Job „Budgets
of size and speed“ scheitern.

* **Sie sinken nur.** Wo die Messungen des Runners deutlich unter einem Budget liegen, nennt die Zusammenfassung des
  Jobs den niedrigeren Wert, und `go run ./tools/budgets -tighten` schreibt solche Werte in die Datei, mit Spielraum für
  das Rauschen der Maschine (einem Anteil der Messung und, bei einer Zeit, einigen Millisekunden). Zeiten werden nur auf
  dem Runner der CI geprüft (linux/amd64, mit gesetztem `CI`), die Größe überall.
* **Eines anzuheben ist eine Entscheidung.** Eine Änderung, die Camus größer oder langsamer machen muss, hebt das Budget
  im selben Commit an und sagt in dessen Nachricht, warum:
  `Budget-Raised: size.camus_bytes: the encoder of AVIF is built in`. Der Job weist ein Budget ab, das seit der Basis
  des Pull Requests (auf `main` seit dem Commit davor) ohne eine solche Zeile angehoben wurde.
* **Auf einem Rechner:** `go run ./tools/budgets` misst und vergleicht in etwa einer Minute; mit `-times` prüft es dort
  auch die Zeiten.

## Agenten als Redakteure

`tools/agent-tests` lässt ein Modell, das den Code nicht kennt, als Redakteur durch die Redaktionsoberfläche gehen: jede
Aufgabe aus `tasks.js` in Worten („Add the page … to the menu of the site …“), in Chrome, in einem eigenen Camus auf den
Demo-Inhalten. Der Agent sieht die Seite, wie ein Screenreader sie vorliest, aus dem Accessibility-Baum von Chrome, mit
einer Nummer für jedes Bedienelement, und handelt mit Klicks, Tasten und Text: Ein Bedienelement ohne Namen ist für ihn
so verloren wie für einen Menschen, der den Bildschirm nicht sieht. Ob eine Aufgabe erledigt ist, sagen die Inhalte und
die API, nicht der Agent; was ihm unterwegs unklar war, notiert er. Der Bericht sagt für jede Aufgabe, ob sie erledigt
wurde, wie der Agent aufhörte, seine Aktionen, seine Tokens und seine Notizen.

* **Das Modell** ist jeder Dienst mit den Chat Completions von OpenAI und Werkzeugen (`AGENT_MODEL_URL`, `AGENT_MODEL`,
  `AGENT_MODEL_KEY`): OpenAI, ein Gateway vor einem anderen Anbieter oder Ollama auf dem Rechner. Ein Modell auf dem
  Rechner braucht vielleicht länger als die 300 Sekunden, die eine Antwort dauern darf: `AGENT_MODEL_SECONDS` gibt ihm
  mehr. Eine Anfrage verlangt Temperatur 0 und höchstens 8192 Tokens je Antwort, damit ein Modell, das ohne Ende
  weiterschreibt, scheitert, statt ewig zu laufen; `AGENT_MODEL_OPTIONS`, ein Objekt in JSON, ändert das für einen
  Dienst, der andere Parameter will (siehe `agent.js`). Erst `go build -o camus ./cmd/camus`, dann
  `cd tools/agent-tests && npm install && npm start` (Wörter dahinter wählen die Aufgaben, `--report report.md` schreibt
  den Bericht in eine Datei).
* **In der CI** (`.github/workflows/agents.yml`) laufen die Agenten einmal in der Woche und auf Abruf, wo das Repository
  ein Modell nennt; der Selbsttest (`npm test`) mit einem Modell, das einem Skript folgt, läuft bei jeder Änderung der
  Agenten-Tests.
* **Ein Modell ist kein Mensch:** Eine Aufgabe, an der es scheitert, ist vielleicht nur für das Modell schwer, und eine,
  die es schafft, kann für Menschen trotzdem schwer sein. Seine Notizen und Aktionen zeigen, wo die Oberfläche es suchen
  ließ. Eine neue Ansicht oder ein neuer Ablauf der Oberfläche bekommt eine Aufgabe.

## Konventionen

* **Code und Dokumentation sind englisch**: Kommentare im Quellcode (Go, JavaScript, CSS, Templates, Konfiguration),
  Bezeichner, Fehlermeldungen des Servers und die Kommandozeile (`camus user`, `camus gc`). Die Oberfläche spricht
  Englisch (Ausgangssprache und Voreinstellung) und Deutsch (siehe [*Sprachen*](docs/EDITORIAL.de.md#sprachen)); die
  Demo-Inhalte sind englisch mit deutscher Übersetzung, der Kulturkreis nur deutsch. Die README, die Dokumente in
  `docs/`, CONTRIBUTING, SECURITY, GOVERNANCE und CODE_OF_CONDUCT gibt es auf Englisch (`*.md`) und Deutsch (`*.de.md`);
  beide werden gemeinsam gepflegt.
* **Kommentare erklären das Warum**: jedes Paket beginnt mit einer Übersicht (Aufgabe, Zusammenspiel), jede nicht
  triviale Funktion mit einem Satz zu Zweck und Besonderheiten.
* **Sprechende Namen**: lokale Variablen heißen nach ihrer Rolle (`contentSite`, `pageModel`, `resourcePath`), nicht
  nach ihrem Typ oder einem Buchstaben. Ein Buchstabe nur für das, was gleich verwendet wird (innerhalb von fünf
  Zeilen), und für die üblichen: Schleifenzähler (`i`, `j`, `k`), Koordinaten (`x`, `y`), Receiver, `t` in Tests, `w`
  und `r` in HTTP-Handlern, in den Skripten `h` (baut ein Element), `t` (übersetzt) und `e` (ein Ereignis oder ein
  Fehler). varnamelen (Go) und die Regel `camus/short-names` (ESLint) prüfen das, auch in der CI.
* **Skripte der Oberfläche**: klassische Skripte ohne Build-Schritt, die `window.Camus` teilen. Jedes nimmt oben, in
  einem `const { … } = C;`, was die Skripte davor hinzufügen, und fügt am Ende seines hinzu; was die App zuletzt
  hinzufügt (`js/app.js`, der Router), wird bei Bedarf als `C.name` gelesen. `index.html` lädt sie in dieser
  Reihenfolge, ein Test prüft sie. Der Editor für das direkte Bearbeiten (`inline/*.js`, gestartet von `inline.js`)
  teilt `window.Camus.inline` auf dieselbe Weise.
* **Formatierung und Linting**: Go mit golangci-lint v2 (`.golangci.yml`; Installation mit
  `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`): `golangci-lint fmt` formatiert (gofumpt,
  goimports), `golangci-lint run` prüft (unter anderem Zeilen bis 120 Zeichen). JavaScript, CSS, HTML und JSON mit
  Prettier und ESLint (`.prettierrc.json`, `eslint.config.mjs`, Versionen in `package.json`): einmal `npm install` im
  Wurzelverzeichnis des Repositorys, dann `npm run format` und `npm run lint`. Go-Templates, die Prettier nicht lesen
  kann (`{{…}}` in einem Attribut), stehen in `.prettierignore`.
* **120 Zeichen je Zeile, auch Kommentare und Dokumente**: Prettier bricht keine Kommentare um, und Markdown und YAML
  bricht niemand um. Die Kommentare der Skripte, Styles, Templates und YAML-Dateien und der Fließtext der Dokumente
  werden von Hand bei 120 Zeichen umbrochen, Markdown an einem Leerzeichen außerhalb von Code, und nie so, dass eine
  Zeile mit dem beginnt, was Markdown als Liste, Überschrift, Zitat, Tabelle oder HTML liest. Ein Kommentar, der eine
  Zeile Code länger machen würde, kommt über sie; Tabellen, Codeblöcke und ein YAML-Schlüssel mit seinem Kommentar
  dürfen länger sein. Ein Dollarzeichen in einem Dokument wird außerhalb von Code `\$` geschrieben: GitHub, GitLab und
  viele Vorschauen lesen den Text zwischen zweien als Formel, in eine Zeile gesetzt, was eine Tabelle sprengt. Tests des
  Repositorys prüfen beides (`tools/repotest/lines_test.go`).
* **Barrierefreie Oberfläche und Themes**: Die Redaktionsoberfläche und die Themes halten WCAG 2.1 ein, Stufen A und AA.
  Jeder Button, jeder Link und jedes Feld hat einen Namen, und der Name eines Buttons enthält den Text, den er zeigt;
  Text hat einen Kontrast von 4,5:1 zu seinem Hintergrund, in den hellen und den dunklen Farben; Überschriften gehen
  eine Ebene nach der anderen hinab; ein modaler Dialog hat `role="dialog"` und `aria-modal="true"`, und `js/dialogs.js`
  hält die Tastatur in ihm und macht die Seite dahinter inaktiv. Eine Farbe des dunklen Schemas kommt in einen eigenen
  Block (`@media (prefers-color-scheme: dark)`), nicht in `light-dark()`, das Safari 18 wieder nach dem System auflöste,
  sobald ein Link einen anderen Tab geöffnet hatte. Eine Spalte eines Rasters der Redaktionsoberfläche, die sich die
  Breite mit anderen teilt, ist `minmax(0, 1fr)`, nicht `1fr`, das mindestens so breit ist wie sein breitester Inhalt
  und ein schmales Formular aus seinem Bereich schob. Tests des Repositorys prüfen beides
  (`tools/repotest/styles_test.go`). `tools/a11y` findet, was ein Programm erkennen kann (siehe *Geprüft und nicht
  geprüft*).
* **CI**: [.github/workflows/ci.yml](.github/workflows/ci.yml) führt die Tests bei jedem Push nach `main` und jedem Pull
  Request aus, dazu die Linter für Sicherheit, Korrektheit, Namen, Breite und Schreibweise, Prettier und ESLint,
  `helm lint` und bei einem Pull Request das Sign-off jedes Commits (siehe [*Das Developer Certificate of
  Origin*](#das-developer-certificate-of-origin)). Dependabot schlägt einmal in der Woche die Updates von Go, npm, den
  Actions und den Basis-Images vor ([.github/dependabot.yml](.github/dependabot.yml)); die Actions sind auf den Commit
  ihres Releases festgelegt.

## Die Änderung

* **Englisch zuerst.** Code, Kommentare, Meldungen und Dokumentation sind englisch (amerikanische Schreibweise); die
  Oberfläche und die Dokumente mit einer deutschen Fassung (`*.de.md`, die deutschen Texte der Oberfläche) bekommen sie
  in derselben Änderung.
* **Kommentare erklären das Warum**, Namen sagen, was ein Ding hält (siehe *Konventionen* unten).
* **Tests:** Eine Korrektur kommt mit einem Test, der ohne sie fehlschlägt; eine Funktion mit Tests dessen, was sie
  verspricht. Was ein Test erfindet (Titel, Namen, Pfade, Texte), ist englisch, außer der Test handelt von deutschen
  Inhalten; die Tests der Oberfläche lesen ihre deutschen Texte.
* **Dokumentation:** Was sich für Administratoren ändert, kommt in das Dokument in `docs/`, zu dem es gehört (die README
  sagt nur, was Camus ist und wie man es ausprobiert, und nennt die Dokumente), was sich für Redakteure ändert, ins
  Handbuch (`docs/HANDBOOK.md`), in derselben Änderung. Ein geändertes Handbuch macht seine Site und seine PDFs neu
  (`tools/handbook-site`, `tools/handbook-pdf`), eine geänderte Ansicht der Oberfläche die Screenshots des Handbuchs
  und der README, die sie zeigen (`tools/handbook-shots`), eine geänderte Erweiterung oder ein geändertes Theme ihr
  Paket in `catalog/` (`go test ./tools/repotest -run TestTheCatalog -pack`).
* **Commits:** eine Betreffzeile, die sagt, was jetzt gilt, und ein Text, der sagt, warum, von Hand umbrochen. Ein Thema
  je Commit; ein Pull Request darf mehrere haben.
* **Abhängigkeiten:** Eine neue braucht einen Grund, eine Lizenz, die mit Apache 2.0 verträglich ist, und ihren Hinweis
  in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Eine eigene Korrektur an einer Abhängigkeit liegt in
  `third_party/` (siehe dessen README).
