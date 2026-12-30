# Die Redaktionsoberfläche

[English](EDITORIAL.md) · **Deutsch**

Die Redaktionsoberfläche, wie Administration und Entwicklung sie sehen: ihre Ansichten eine nach der anderen, ihre
Sprachen und die Sprachpakete, Seiten kopieren und verschieben, und das Bearbeiten direkt in der Seite. Wie die
Redaktion damit arbeitet, Aufgabe für Aufgabe, sagt das [Handbuch](HANDBOOK.de.md).

Wie man mit ihr arbeitet, Aufgabe für Aufgabe, steht im [Redaktionshandbuch](HANDBOOK.de.md); dieser Abschnitt
beschreibt, wie sie gebaut ist.

Im Modus `editorial` läuft unter **`/_camus/ui/`** eine Web-Oberfläche (Rolle `editor`). Sie ist reines HTML/CSS/JS ohne
Build-Schritt und ohne Abhängigkeiten, im Binary eingebettet (`internal/ui/web`) und nutzt ausschließlich die Admin-API.
Sie folgt Material Design 3 mit eigenem CSS (hell und dunkel nach der Systemeinstellung, Material-Icons als Inline-SVG):
Die Bereiche stehen in einer Navigationsleiste links, in einem schmalen Fenster und auf dem quer gehaltenen Handy
(niedriger als 500 Pixel) in einer Schublade hinter dem Menüknopf, und die Ansichten nutzen die Breite des Fensters,
nie mehr: Eine breitere Tabelle bricht zuerst die Knöpfe ihrer Zeilen um und klappt dann zusammen, jede Zeile ein Block
mit dem Kopf ihrer Spalte vor jedem Wert (nur die Inhalteliste, die eine eigene schmale Form hat, scrollt seitlich in
sich). Die Icons sind Googles Material Icons unter der Apache License 2.0; Hinweis und Lizenztext stehen in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md). Bereiche:

| Bereich | Was man tut |
|---|---|
| **Dashboard** | Wo die Oberfläche öffnet, wenn die Einstellungen keinen anderen Startbereich nennen: was auf einen wartet, in Karten, die jede für sich laden und zu ihrem Bereich führen. **Zu entscheiden** die Anträge, die man freigeben darf, ein Notfall und Überfälliges zuerst (nur für wen, der über Anträge entscheidet); **Meine Aufgaben** die offenen Aufgaben für einen, die überfälligen zuerst, mit „Neue Aufgabe“; **Meine Entwürfe** die zuletzt geänderten Entwürfe; **Meine Anträge** was man eingereicht hat und wartet, und was andere in den letzten 14 Tagen über die eigenen Anträge entschieden haben, eine Ablehnung mit ihrem Grund (nur, wo es welche gibt); **Noch nicht veröffentlicht** die Änderungen je Site; **Live** was zu einer Zeit live geht und was zuletzt live ging; **Hinweise** was Camus fehlt, nach Art; **Meine Vorschau-Links** die eigenen Links, die noch gelten, der zuerst endende oben, zum Kopieren oder Zurückziehen (nur, wo es welche gibt); **Wartende Kommentare** die Kommentare von Besuchern, die auf Freigabe warten, die ältesten zuerst (nur für wen, der eine Site mit Kommentaren moderiert, und nur, wo es welche gibt); wo die Live-Server die Besuche zählen, die der letzten 7 Tage; und was die Ansichten zählen, die ein Programm hinzufügt (ihr `nav.count`, siehe unten *Ansichten eines eigenen Programms*), für Administratoren dazu die Neuigkeiten der Kataloge. In einem Workspace sagt eine Zeile das. |
| **Änderungen** | Was ist neu/geändert/gelöscht gegenüber dem Live-Stand? Je Site, Theme und Erweiterung gruppiert; in einer Site lassen sich ihre Bereiche (die erste Ebene unter ihrem Root) und einzelne Änderungen anhaken, ein Bereich halb angehakt, wenn nur manche seiner Änderungen es sind, mit „Alle auswählen“ und „Alle abwählen“, „Prüfen & veröffentlichen“ (Trockenlauf → Zusammenfassung mit einer Notiz, aus den Änderungen vorgeschlagen oder vom KI-Dienst geschrieben, wo die Sites ihn zum Schreiben nutzen, siehe [*KI-Unterstützung*](AI.de.md) → live), „Alles veröffentlichen“. In ihrem Titel angehakte Gruppen gehen in einem Publish zusammen live: Jeder Publish wird mit allem anderen so geprüft, wie es live ist, deshalb können ein Theme und eine Erweiterung, die einander brauchen (etwa nach einem Update, das beide geändert hat), nur zusammen live gehen, ohne den Rest. Kaputte Verweise und Theme-Probleme erscheinen mit Fundstelle und Link zum Bearbeiten. Ohne die Rolle `publisher`, und für alle, wo eine Freigabe verlangt ist, reichen dieselben Knöpfe zur Freigabe ein („Prüfen & einreichen“, „Alles zur Freigabe einreichen“); eine Notfallrolle kann trotzdem sofort veröffentlichen, mit Begründung (siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)). Eingereichtes ist markiert („wartet auf Freigabe“, je Gruppe, Bereich und Datei) und wird nicht zweimal eingereicht: Eine Gruppe, die als Ganzes wartet, führt stattdessen zu ihrem Antrag; eine seit dem Einreichen geänderte Datei lässt sich neu einreichen, was den Antrag ersetzt. Der Dialog fragt, wann es live geht: jetzt oder zu einem Zeitpunkt („Planen“, oder für diesen Zeitpunkt eingereicht; siehe [*Zeitgesteuertes Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen)). Was auf seinen Zeitpunkt wartet, ist markiert („geht am … live“, „geplant“), und ein Publish, das es auslässt, nennt es (eines, das man nicht sieht, nur mit seiner Zeit), mit der Wahl, es mitzunehmen. |
| **Workspaces** | Die Teile von Sites, die Gruppen von Redakteuren getrennt vom Arbeitsstand ändern (siehe [*Workspaces*](CONCEPTS.de.md#workspaces)), jeder mit seiner Site, seinen Ordnern und Seiten, seinen Mitgliedern und der Zahl seiner Änderungen und Konflikte: darin arbeiten („Hier arbeiten“ oder der Umschalter in der Kopfleiste, der den Rahmen markiert, solange einer gewählt ist; „Zurück zum Arbeitsstand“), seine Änderungen mit wer und wann, einen Konflikt behalten, Feld für Feld zusammenführen (einen Text Zeile für Zeile, mit einer Wahl, wo beide dieselben Zeilen geändert haben) oder aufgeben, Änderungen einzeln oder alle in den Arbeitsstand übernehmen oder verwerfen; ein Publisher legt sie an, ändert und löscht sie. Im Workspace sagt der Editor bei einer Seite außerhalb seiner Pfade, dass sie sich nur lesen lässt, und **Änderungen** zeigt die Änderungen des Workspace. Die Leiste zeigt den Eintrag Publishern und den Mitgliedern eines Workspace. |
| **Freigaben** | Die Vier-Augen-Freigabe: die wartenden Anträge, jeder mit Einreicher, den Autoren seiner Änderungen, außerhalb von Camus geänderten Dateien und dem, was er ändert (jede Änderung führt zur Prüfseite des Antrags, siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)); freigeben (er geht live), mit Begründung ablehnen, den eigenen zurückziehen; wo Regeln mehrere Freigaben verlangen, welche er braucht und wer sie bisher gegeben hat; ein Notfall zum Bestätigen; Anträge mit Zeitpunkt, die sagen, wann sie live gehen, und sich verschieben oder jetzt live schalten lassen ([*Zeitgesteuertes Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen)); darunter, was entschieden ist, ein Antrag, der seinen Zeitpunkt verpasst hat, mit dem Grund. Ein Antrag, über den man nicht entscheiden darf, sagt, warum. Die Leiste zählt die Anträge, über die der Benutzer entscheiden darf. |
| **Inhalte** | Ordneransicht je Site mit Titeln und Status (im Root auch die Navigation, die Einstellungen der Site und die 404-Seite, siehe [*Suchmaschinen*](SITES.de.md#suchmaschinen)) (neu/geändert/gelöscht, dazu der **Entwurf** des Benutzers an einer Seite, rot, wenn die Seite seit Beginn des Entwurfs gespeichert wurde oder fehlt; ein Ordner zählt die Entwürfe darin), neue Seite (jeder Typ der Site, vorbelegt aus seinem Schema), Dateien hochladen (auch per Drag & Drop), Löschen mit Verweis-Schutz. |
| **Seiten-Editor** | **Formular** (verschachtelte Felder, Listen, Gruppen, Fließtext bearbeitet, wie er aussieht, mit dem Blockeditor der Seite (siehe *Blockeditor* unten), Verweis-Dialog auf Seiten/Medien, Bildvorschau; die Navigation als Menü und die Einstellungen einer Site, siehe unten) **oder YAML**; Wechsel ohne Datenverlust. Beide behalten die Kommentare und die Formatierung der Datei: Das Formular schreibt nur die Einträge, die sich geändert haben (ein Fließtext-Block bleibt ein Block, eine Liste in eckigen Klammern bleibt in Klammern), und nur wo sich eine Änderung nicht sicher an ihrer Stelle schreiben lässt (eine ungewöhnlich aufgebaute Datei), wird die Seite neu geschrieben, was der Editor dann sagt. Jede Änderung landet kurz nach dem letzten Tastendruck (sofort, wenn der Fokus ein Feld verlässt) im **Entwurf** der Seite, und die Vorschau neben dem Formular zeigt ihn (der Griff dazwischen teilt die Breite auf, der Browser merkt sie sich; ein Doppelklick stellt die Voreinstellung wieder her; wo das Fenster für beide zu schmal ist, unter 1000 Pixeln, ist die Vorschau statt des Knopfs „Vorschau“ ein dritter Reiter neben Formular und YAML); **Speichern** (Strg+S) macht den Entwurf zur Seite, **Verwerfen** wirft ihn weg, und wer den Editor mit einem Entwurf verlässt, wird gefragt, ob er ihn behält oder verwirft (es sei denn, er behält Entwürfe immer, siehe Benutzereinstellungen). Die Einstellungen einer Site werden direkt gespeichert. Der Knopf „In der Seite bearbeiten“ öffnet die Seite in ihrer echten Ansicht, siehe unten. |
| **Entwürfe** | Jede Seite, von der der Benutzer einen Entwurf hat, aus dem Formular oder aus dem Bearbeiten in der Seite, mit letzter Änderung und ob die Seite seit Beginn des Entwurfs gespeichert wurde oder fehlt; jeden bearbeiten, in der Seite öffnen, speichern (bei einem Konflikt mit Rückfrage) oder verwerfen. Die Navigationsleiste zeigt, wie viele es sind. |
| **Aufgaben** | Was in der Redaktion zu tun ist, zu einer Seite, einer Datei, einem Ordner, einer Site oder der Bibliothek, oder ohne Bezug: für eine Person, für alle mit einer Rolle oder niemand Bestimmtes, mit Fälligkeit, Status (offen, in Arbeit, erledigt), Kommentaren und Verlauf. Listen „Für mich“, „Alle offenen“, „Von mir angelegt“ und „Erledigt“, eingeschränkt auf eine Site oder auf Aufgaben ohne Bezug; Neues anlegen auch über **Mehr ▾** einer Zeile in der Inhalte-Ansicht, im Editor und in den Angaben einer Datei (siehe *Aufgaben* unten). Die Navigationsleiste zählt die offenen Aufgaben des Benutzers. Daneben die **Hinweise**: was Camus selbst auffällt, je mit dem Weg zur Behebung, als Aufgabe zu übernehmen. |
| **Kommentare** | Was Besucher unter die Seiten einer Site geschrieben haben, für wen, der sie moderiert: wer sie veröffentlicht, die Rolle `moderator` und die Administratoren (nur, wo eine Site, die man moderiert, Kommentare annimmt, siehe [*Kommentare*](SITES.de.md#kommentare)): **Wartet**, **Sichtbar**, **Abgelehnt** und **Gemeldet**, jeder Kommentar mit seiner Seite, seinem Schreiber mit der Adresse, seinem Text und wann, was der KI-Dienst fand, wo er die Kommentare prüft, und den Meldungen der Besucher; **Freigeben**, **Behalten** (ein sichtbarer, gemeldeter), **Als Spam ablehnen**, **Ablehnen: gegen die Regeln**, **Antworten** als Redaktion, **Schreiber sperren** und **Löschen**; darunter die Sperrliste mit **Entsperren**. Wer nur moderiert, sieht allein diese Ansicht. |
| **Medien** | Raster mit Vorschau nach Ordnern, Suche (nach Name und Schlagwort), Upload, „Verweis kopieren“ (`ref:/media/…`), Löschen mit Verweis-Schutz. Uploads landen in dem Ordner, der im Baum der Ordner neben den Dateien gewählt ist, der beim Scrollen der Dateien stehen bleibt (auf dem Handy eine Schublade, die eine Leiste über den Dateien öffnet; sie bleibt beim Scrollen stehen, nennt den gewählten Ordner und hat „Hochladen“; die Leiste der ausgewählten Dateien bleibt dort unten): die Ordner, die Dateien enthalten, der Standard `/media` und der gewählte Ordner, aber keiner, der nur Seiten enthält (Dateien neben Seiten über „Dateien hochladen“ unter Inhalte); Standard `/media`, je Site im Browser gemerkt, und im Baum dorthin gerollt; „Neuer Ordner“ legt darin einen Unterordner an und wählt ihn. Oder sie landen in dem Ordner, auf den die Dateien gezogen werden. **Schlagwörter** an Dateien und Ordnern (siehe Medien unten): vergeben in einem Dialog an der Karte oder am Ordnerkopf, mit den Schlagwörtern der Seiten, Dateien und Ordner der Site als Vorschlägen; mehrere ausgewählte Dateien bekommen oder verlieren Schlagwörter auf einmal. Chips über dem Raster filtern nach Schlagwort (mehrere: alle davon; „Ohne Schlagwörter“: was keine hat); ein Ordner mit den gewählten Schlagwörtern erscheint mit allem, was darin liegt, und Dateien, die bei aktivem Filter hochgeladen werden, bekommen dessen Schlagwörter. Auch die Auswahl im Formular und die Bildauswahl in der Seite filtern nach Schlagwörtern und zeigen die Dateien als **Liste** oder **nach Ordnern** (ein Baum der Ordner, die Dateien enthalten, mit ihrer Anzahl, neben den Dateien des gewählten Ordners, darüber der Weg zurück nach oben; der Baum zeigt zunächst nur den Weg zum gewählten Ordner und was direkt darin liegt, ein Klick auf einen Ordner wählt und öffnet ihn, der Pfeil davor klappt ihn nur auf oder zu; die Suche findet Dateien in allen Ordnern). Die gewählte Ansicht und der zuletzt gewählte Ordner bleiben im Browser (je Site und für die Bibliothek). Beide sortieren die Dateien so, wie man es erwartet („Bild 2“ vor „Bild 10“, Groß- und Kleinbuchstaben zusammen, ein Ordner vor den Dateien daneben), und zeigen höchstens 200 auf einmal, mit dem Hinweis, wie viele es sind. Die Seitenauswahl (ein Link, eine verwandte Seite) zeigt die Seiten genauso, als Liste oder nach Ordnern (wo sie in der Site liegen; die Seite eines Ordners zuerst darin, die anderen nach Titel). **Bibliothek**: eine eigene Quelle neben der Site, mit derselben Ansicht, für die Dateien, die jede Site verwenden kann (siehe [*Die Bibliothek*](CONCEPTS.de.md#die-bibliothek)); die Auswahl im Formular und in der Seite bietet sie ebenfalls an. **Angaben** zu einer Datei: neben den Schlagwörtern ihr Titel (eines Dokuments, für die Suche), ihre Beschreibung, Bildunterschrift, ihr Urhebervermerk, die Nutzungsrechte und bis wann sie nutzbar ist (nur die Felder ihrer Art: ein PDF hat keine Bildbeschreibung), was die Datei selbst über sich sagt (IPTC/XMP) zum Übernehmen, und die Seiten, die sie verwenden, als Links. Chips an jeder Karte sagen, was ihr fehlt: „Keine Bildbeschreibung“ (eine Seite zeigt sie ohne Beschreibung), „Nutzbar bis …“ (die Rechte enden in den nächsten 30 Tagen) oder „Abgelaufen“, und auf wie vielen Seiten sie steht („Nicht verwendet“); „Anzeigen“ beschränkt die Ansicht auf solche Dateien (`#/media/<site>?show=attention`, `undescribed`, `unused`, `expiring`). Mehrere ausgewählte Dateien übernehmen auf einmal, was sie über sich sagen. Die Übersicht der Änderungen nennt für jede Site mit Änderungen, was ihren Medien fehlt, mit einem Link dorthin (siehe Medien unten und [DAM.de.md](DAM.de.md)). |
| **Erweiterungen** | Welche Site welches Theme und welche Erweiterungen nutzt (mit Link zu ihren Einstellungen), die vorhandenen Themes und die installierten Erweiterungen, jeweils mit dem Hochladen als ZIP (der Name kommt aus der Datei, ohne ihre Version: `club-1.2.0.zip` ist `club`), und mit Lizenz, Versionen von Camus und Homepage, die ein Paket nennt. |
| **Suchen** | Die Seiten und Dokumente (PDF, Word, …) aller Sites oder einer, die eine Anfrage findet, wie sie gespeichert sind: Titel und Textstelle mit den gefundenen Wörtern markiert, die Site, die Sprache, „Nicht in der Suche der Site“ für das, was die Suche einer Site auslässt; jede öffnet im Editor oder in der Seite. **Was Besucher suchen**: die häufigsten Anfragen auf den Live-Sites und die, die nichts fanden. Darüber, wie es um die Suche der Live-Sites steht, und **Suche neu aufbauen** (siehe [*Suche*](SITES.de.md#suche)). |
| **Releases** | Historie („wann war was live“, Freigaben, Notfälle und geplante Aktivierungen markiert), Änderungen je Release, Live schalten (Rollback; wo eine Freigabe verlangt ist, nur zu einem Release, das schon live war), im Arbeitsstand wiederherstellen. Mit `live.notify` darüber, wie viele Live-Server das zuletzt live geschaltete Release ausliefern, und welche nicht (siehe [*Live-Server erfahren von jedem Release*](OPERATIONS.de.md#live-server-erfahren-von-jedem-release)). |
| **Sites** (admin) | Die Sites des Site-Stores mit Hosts, Zeitzone, öffentlicher Adresse und Theme: anlegen, ändern, vom Netz nehmen, umbenennen und löschen (siehe [*Sites*](SETUP.de.md#sites) oben), eine exportieren und eine mit einem Export aus Camus oder dem Inhalt einer Site aus WordPress oder TYPO3 füllen (siehe [*Export und Import*](#export-und-import), [*Umzug von WordPress*](#umzug-von-wordpress) und [*Umzug von TYPO3*](#umzug-von-typo3) unten). |
| **Wartung** (admin) | Garbage Collection mit Trockenlauf. |

* **Gelöschtes wiederherstellen:** Eine einzelne Datei oder ein Ordner lässt sich aus einem Release in den Arbeitsstand
  zurückholen, ohne das ganze Release zurückzuspielen. Einstiege: bei jeder gelöschten Datei unter **Änderungen** (aus
  dem Live-Stand), bei gelöschten Seiten und Ordnern in der **Inhaltsliste**, und unter **Releases → „Dateien …“** für
  jedes beliebige Release (Ordner durchsehen, je Eintrag *fehlt* / *weicht ab* / *gleich*). Ablauf immer: Trockenlauf
  zeigt, was passiert, dann Bestätigung. Standard: **Fehlendes kommt zurück, Abweichendes bleibt unberührt**; erst eine
  ausdrückliche Zustimmung („zurücksetzen“, roter Knopf) überschreibt Änderungen im Arbeitsstand. Dateien, die es nur im
  Arbeitsstand gibt, werden nie angefasst. Vor dem ersten Schreiben werden **alle** Dateien geprüft (Berechtigung,
  gültige Models); scheitert eine, wird nichts geschrieben. Theme-Dateien und das `_site.yaml` einer Site darf nur
  `admin` zurückholen (Themes laufen im Ursprung der Redaktion, `_site.yaml` wählt das Theme). Dasselbe gilt für alle
  Bearbeitungs-Endpunkte (`/resources`, `/models`, Kopieren/Verschieben, Ordner, Elemente, Medien): allen anderen
  antworten sie mit `403`. Ebenso **Wiederherstellen** eines ganzen Release unter **Releases**
  (`POST /_camus/api/releases/{id}/checkout`, mit `?prune=true` fällt weg, was das Release nicht enthält): Wo es eine
  Site-Definition, ein Theme, eine Erweiterung oder ein `_site.yaml` ändern würde, schreibt es für alle anderen nichts
  und nennt die Dateien. Es ändert nur den Arbeitsstand: live ist es erst nach dem Veröffentlichen. API:
  `POST /_camus/api/releases/{id}/restore` (`{"path": "/sites/blog/posts", "overwrite": false, "dry_run": true}`) und
  `GET /_camus/api/releases/{id}/tree?path=…`. Was in keinem Release steht, kommt einige Tage lang aus dem Papierkorb
  zurück (siehe *Papierkorb* unten).
* **Neuer Ordner und Ordner löschen** (Inhalte-Ansicht). **Neuer Ordner** legt einen echten, leeren Ordner an (ein Name
  aus Buchstaben, Ziffern, `-` und `_`, wie ein Seitenname bereinigt); man landet darin und kann Seiten und Medien
  ablegen. Leere Ordner sind kein Inhalt: Das Veröffentlichen lässt sie weg, sie gibt es nur für die Redaktion. Ein
  Speicher ohne eigene Verzeichnisse (der SQL-Treiber, ein Bucket) antwortet mit `501`; dort entsteht ein Ordner mit
  seiner ersten Seite. **Löschen** an einer Ordnerzeile zeigt erst, was wegfällt (Seiten, Medien, die Dateien), und
  löscht dann den Ordner mit allem darin. Seiten **außerhalb** des Ordners, die noch auf etwas darin `ref:`-verweisen,
  blockieren das Löschen und werden genannt (Seiten im Ordner, die aufeinander verweisen, zählen nicht), wie bei einer
  einzelnen Seite; Seiten, die den Ordner als `source` eines Listen-Elements nutzen, blockieren nicht, werden aber als
  Warnung genannt (sie zeigten danach nichts mehr). Die Wurzel einer Site und ein Ordner mit einem `.git` darin lassen
  sich von hier aus nicht löschen. Was live war, bleibt bis zum nächsten Veröffentlichen live und lässt sich mit
  *Wiederherstellen* zurückholen; alles, was wegfiel, wartet außerdem im Papierkorb (siehe *Papierkorb* unten). API:
  `POST /_camus/api/folders` (`{"path": "/sites/blog/guides"}`, Rolle `editor`) und `POST /_camus/api/folders/delete`
  (`{"path", "dry_run"}`; die Antwort listet `files`, `pages`, `media`, `referrers`, `uses`, `blocked` und `trash` oder
  `too_large_for_trash`; `409`, solange etwas darauf verweist). Die in der Inhaltsliste ausgewählten Einträge gehen
  denselben Weg, zusammen: `POST /_camus/api/files/delete` (`{"paths", "dry_run"}`, Seiten, Dateien und Ordner)
  antwortet mit denselben Listen, den `paths`, die es löscht, und danach mit `deleted` samt dem `trash` jedes Eintrags;
  Verweise untereinander zählen nicht, und ein Pfad, der nicht gehen kann, hält alle auf.
* **Änderungen zurücknehmen (das Rückgängig für alles, was noch nicht veröffentlicht ist):** Eine geänderte Seite, ein
  geändertes Medium oder ein geänderter Ordner hat in der Inhaltsliste **Mehr ▾ → Änderungen zurücknehmen …**, und eine
  geänderte Seite in der Änderungsübersicht einen Knopf **Zurücknehmen**. Das setzt die Datei (bei einem Ordner: alles
  Geänderte darin) auf den Live-Stand zurück, nach einer Vorschau, die die Dateien nennt; es ist der
  Wiederherstellen-Ablauf von oben mit voreingestelltem Zurücksetzen. Neue Seiten (noch nicht live) haben nichts, wohin
  sie zurückkönnten, und bleiben; ohne aktives Release wird nichts angeboten. Was gelöscht wurde, kommt aus dem
  Papierkorb zurück (siehe *Papierkorb* unten); ein Rückgängig für andere Einzelaktionen gibt es nicht.
* **Verlauf einer Seite:** die veröffentlichten Stände einer Seite, der neueste zuerst: jedes Release, in dem sie
  hinzukam, sich änderte oder wegfiel, mit Datum, Autor und Notiz, und welches live ist; darüber ein zur Freigabe
  eingereichter Stand, der wartet („wartet auf Freigabe“; ein Release, das sonst nie live ging, abgelehnt, zurückgezogen
  oder ersetzt, ist kein Stand der Seite), und obenauf der Arbeitsstand („eingereicht“, wo er der wartende ist), auch wo
  er wie live ist. Arbeitsstand und wartender Stand werden zunächst mit dem Live-Stand verglichen, so wie ihre
  Beschriftung sie beschreibt (wo der Arbeitsstand wie live ist, zeigt er dann keine Unterschiede); jeder andere Stand
  mit dem davor. Stattdessen lässt sich jeder ältere Stand wählen oder nichts. Verglichen wird **Feld für Feld** unter
  den Namen des Formulars (ein Wert als alt → neu, ein langer Text Wort für Wort, Inhaltselemente, die hinzukamen,
  wegfielen, sich änderten oder verschoben wurden), **Zeile für Zeile** im YAML (zunächst so, wie das Formular es
  schreibt, damit Anführungszeichen, Zeilenumbrüche und die Form von Listen nicht zählen; „Formatierung ignorieren“
  schaltet das ab) oder **nebeneinander** über die ganze Breite, wie die Seiten aussehen: jede mit dem Theme ihres
  Releases gerendert, der Arbeitsstand als gespeicherte Seite; beide scrollen gemeinsam, solange das nicht abgeschaltet
  ist. Einstiege: **Mehr ▾ → Verlauf** im Seiteneditor und in der Inhaltsliste (für Seiten, die veröffentlicht waren,
  und für jede Seite, wo die Speicherungen aufbewahrt werden), und **Verlauf** neben einer geänderten oder gelöschten
  Seite in der Änderungsübersicht; der Weg zurück führt dorthin, wo der Verlauf geöffnet wurde (die Inhaltsliste in
  ihrem Ordner, die Änderungen, der Editor). Eine gelöschte Seite behält ihren Verlauf. Wo das Audit den Inhalt jeder
  Speicherung aufbewahrt (`audit.ContentKeeper`, siehe [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse); Camus
  selbst bewahrt keinen auf), stehen die **Speicherungen** dazwischen, nach ihrer Zeit: jede mit Datum und wer sie
  gespeichert hat, verglichen wie jeder andere Stand, nebeneinander zwischen den anderen Seiten, wie sie jetzt sind; in
  einem Workspace die des Workspace. Sonst zählen nur veröffentlichte Stände: Was zwischendurch gespeichert und vor dem
  nächsten Veröffentlichen ersetzt wurde, ist nirgends aufbewahrt. API: `GET /_camus/api/history/{path}` (die Versionen,
  die neueste zuerst, mit `live` und `working`: `same`, `modified`, `added`, `deleted` oder `absent`; `saves`, die
  neueste zuerst, jede mit `saved_at`, `user`, `kind` und `state`, dem SHA-256 dessen, was sie gespeichert hat, leer
  ohne sie), `GET /_camus/api/releases/{id}/models/{path}` (die Seite, wie das Release sie enthält, in der Form von
  `GET /models`) und `GET /_camus/api/saves/{sha256}/models/{path}` (die Seite, wie diese Speicherung sie geschrieben
  hat, gegen ihren Hash geprüft); die Seite, wie ein Release sie zeigt, steht unter
  `/_camus/preview-release/{release}/{site}/{öffentlicher Pfad}` (Rolle `editor`, oder wer über Anträge entscheidet,
  siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe); ihre Links bleiben in diesem Release, wie die des
  Audit-Servers), wie eine Speicherung sie geschrieben hat, unter
  `/_camus/preview/{site}/{öffentlicher Pfad}?camus-state={sha256}` (Rolle `editor`).
* **Menü „Mehr“:** Die Liste wird relativ zum Fenster platziert (nicht zur Zeile): Sie öffnet nach unten, bei den
  letzten Zeilen nach oben, bleibt immer im Fenster, wird nie von der Tabelle abgeschnitten und schließt beim Scrollen.
  Die **Startseite** hat das Menü ebenfalls (kopieren und duplizieren; „Verschieben“ ist ausgegraut, wie der Server es
  verlangt); `_site.yaml` und `_navigation.yaml` haben keins.
* **Parallele Bearbeitung:** Der Editor merkt sich die Version der Datei (oder des Entwurfs). Hat jemand anderes
  gespeichert, bevor der Entwurf begann, oder hat ein anderes Fenster den Entwurf geändert, kommt beim Schreiben in den
  Entwurf (409) eine Rückfrage: neu laden oder die eigene Fassung bewusst behalten; hat jemand gespeichert, seit der
  Entwurf begann, bietet Speichern an, beide zusammenzuführen (Feld für Feld, einen Text Zeile für Zeile) oder die Seite
  durch den Entwurf zu ersetzen. Neue Seiten überschreiben nie eine vorhandene.
* **Allgemeiner Editor, typisierte Eingaben:** Für einen Typ ohne Schema schaut der Editor, was ein Text ist: Ein Datum
  (`2026-09-20`) bekommt den Datumsauswähler des Browsers, eine Uhrzeit (`2026-10-24T19:00`) die Auswahl für Datum und
  Zeit, ein langer Text ein Textfeld, ein **Verweis** (ein Wert, der mit `ref:/` beginnt, oder ein Feld namens `image`,
  `url`, `link`, `href`, `src`, `cover`, `logo`, `file`, …) die Verweis-Auswahl mit Vorschaubild bei Bildern, und alles
  andere (ein Etikett, ein Name) ein einfaches Feld. Der Verweis-Knopf steht nicht mehr neben jedem Text.
* **Navigation als Menü:** Ein Modell vom Typ `navigation` (die `_navigation.yaml` einer Site: `fields.items`, jeder
  Eintrag mit `label`, `url` und ggf. `children`) bekommt einen eigenen Editor statt verschachtelter Gruppen: eine Zeile
  je Eintrag mit Bezeichnung und Link, die Einträge eines Untermenüs eingerückt unter ihrem Eintrag. **+ Seite …** wählt
  eine Seite und übernimmt ihren Titel als Bezeichnung (eine leere Bezeichnung oder der Titel der alten Seite folgt
  einer neu gewählten Seite, eine selbst geschriebene bleibt); **+ Link** ist für eine Adresse außerhalb der Site; das
  Adressfeld schlägt die Seiten der Site vor. Ein Eintrag wandert mit **↑ ↓**, **→** setzt ihn ins Untermenü des
  Eintrags darüber, **←** nimmt ihn heraus; dasselbe mit den Pfeiltasten auf seinem Griff **⋮⋮** oder durch Ziehen am
  Griff (oberer Teil einer Zeile: davor, unterer Teil: dahinter, Mitte: in ihr Untermenü; unter dem letzten Eintrag: ans
  Ende). Der Editor verschachtelt eine Ebene tief, so wie Aurora sie zeigt; tiefere Einträge in einer Datei werden
  angezeigt und lassen sich nach oben holen. Jede Zeile sagt, was fehlt: eine Bezeichnung, ein Link (ein Eintrag ohne
  wird nicht angezeigt oder öffnet nur sein Untermenü) oder eine Seite unter der Adresse (Veröffentlichen würde
  abgelehnt). Andere Schlüssel eines Eintrags als `label`, `url` und `children` und weitere Felder bleiben, wie sie
  sind. Die Vorschau zeigt die Startseite mit dem Entwurf der Navigation; Typ und gemeinsame Metadaten (ein Datum)
  werden nicht angeboten. Die Inhaltsliste nennt die Datei **Navigation**. Eine Navigation, deren Einträge nicht alle
  so aufgebaut sind, bleibt mit einem Hinweis beim allgemeinen Editor.
* **Formular ohne Datenverlust:** Der Server wandelt YAML ↔ JSON unter Erhalt der Schlüsselreihenfolge um
  (`/_camus/api/convert`); unbekannte Felder bleiben erhalten. **Kommentare gehen mit einer Änderung im Formular-Modus
  verloren** (die Oberfläche warnt davor und lässt sie im YAML-Modus unberührt). Schlüssel, die wie ganze Zahlen
  aussehen („2024“), können im Formular umsortiert werden (JavaScript-Objekte).
* **„In Seite“ öffnet die echte Adresse der Site.** `/_camus/open/{site}/{pfad}` leitet auf den **ersten konfigurierten
  Host** der Site um, mit der Query der Anfrage (Schema und Port der aktuellen Anfrage bleiben; `https` nur, wenn der
  Proxy es meldet und ihm vertraut wird). Kam der Redakteur schon über einen Host der Site, genügt der Pfad. Hat die
  Site keinen konkreten Host (keiner oder nur `*.example.org`), wählt ein Cookie die Site auf dem aktuellen Host. Mit
  der eingebauten Anmeldung gehört das Sitzungscookie zu **einem** Host: auf dem Host der Site meldet man sich einmal
  an. Ein Redaktionsserver mit eigener Adresse, bei dem die Hosts der Sites zu den Live-Servern führen
  (`editorial.own_host: true` in der Konfiguration), bleibt immer auf seiner Adresse und wählt die Site mit dem Cookie.
* **Vorschau mehrerer Sites:** Die Site wird sonst über den Host bestimmt. `/_camus/preview/{site}/{pfad}` wählt sie
  ausdrücklich, unabhängig vom Host, und jeder Link, den die Seite erzeugt (Theme-Dateien, Medien, andere Seiten), zeigt
  ebenfalls unter `/_camus/preview/{site}/`: Die Vorschau zeigt also auch dann die richtige Site, wenn die Redaktion auf
  dem Host einer anderen Site oder keiner läuft (`localhost`). Zusätzlich merkt sie sich die Site per Cookie
  `camus_site` (nur bei HTML) für einfache Pfade auf einem Host, der keiner Site zugeordnet ist, außer seiner Wurzel,
  die zur Oberfläche führt (siehe [*Sites*](SETUP.de.md#sites)); ein Host, der ausdrücklich einer Site zugeordnet ist,
  hat dort Vorrang. Die Vorschau führt das Theme der Site (also dessen Skripte) im Ursprung der Redaktion aus: Themes
  sind deshalb nur für `admin` hochladbar.
* **Sicherheit:** Strikte CSP (`script-src 'self'`, kein Inline-Code, kein `eval`); alle Inhalte werden als Text
  eingesetzt (kein `innerHTML`, per Test abgesichert). Schreibende API-Aufrufe werden gegen **CSRF** geprüft
  (`Sec-Fetch-Site`, sonst `Origin`), `curl` funktioniert unverändert. Die Berechtigungen setzt weiterhin der Server
  durch; die Oberfläche sperrt Aktionen nur zusätzlich.
* **Anmelde-Endpunkte:** `GET /_camus/login`, `GET /_camus/setup?token=…` (Seiten), `GET /_camus/auth/info`,
  `POST /_camus/auth/login|logout|password|setup` (JSON). **Benutzer** (Rolle `admin`, nur bei eingebauter Anmeldung):
  `GET|POST /_camus/api/users`, `PATCH|DELETE /_camus/api/users/{name}`, `POST /_camus/api/users/{name}/reset-password`,
  `DELETE /_camus/api/users/{name}/second-factor`. **Zweiter Faktor** (siehe [*Zweiter Faktor und
  Passkeys*](SETUP.de.md#zweiter-faktor-und-passkeys)): `POST /_camus/auth/login/code`,
  `GET /_camus/auth/second-factor`, `POST /_camus/auth/second-factor/begin`, `POST /_camus/auth/second-factor` (der
  erste Code), `POST /_camus/auth/second-factor/remove`. **Passkeys:** `POST /_camus/auth/passkey/begin|login` (ein
  Passkey allein), `POST /_camus/auth/passkey/second|second/new` (nach dem Passwort),
  `POST /_camus/auth/passkey/add/begin|add|remove` (Mein Konto). **Gruppen:** `GET /_camus/api/groups` (Rolle
  `publisher`), `POST /_camus/api/groups`, `PATCH|DELETE /_camus/api/groups/{name}` (Rolle `admin`), siehe
  [*Gruppen*](SETUP.de.md#gruppen).
* **Kopieren/Verschieben:** `POST /_camus/api/files/copy`, `POST /_camus/api/files/move` (siehe oben).
* **Benutzereinstellungen:** was jede Person für sich in der Oberfläche wählt, unter „Mein Konto“ (Farbschema und
  Sprache auch in der Kopfleiste, in einem schmalen Fenster unten im Menü, wo die Kopfleiste einzeilig bleibt): das
  **Farbschema** (Systemeinstellung, hell oder dunkel), die **Sprache** (siehe
  „Sprachen“), die **Start-Site** (die Site, die die Oberfläche beim Öffnen wählt; sonst die Default-Site der
  Konfiguration) und den **Startbereich** (Dashboard, Änderungen, Inhalte, Medien, Aufgaben, Erweiterungen oder
  Releases; Inhalte und Medien der Start-Site; das Dashboard, solange keiner gewählt ist), in dem die Oberfläche ohne
  Adresse öffnet, ob **Entwürfe beim Verlassen des Editors immer behalten** werden (sonst fragt das Verlassen des
  Formulars oder einer direkt bearbeiteten Seite mit Entwurf nach; die Rückfrage kann das auch einstellen), und, wo der
  Server welche verschickt, welche **E-Mails** sie bekommt (siehe [*E-Mails an die
  Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)). Sie werden auf dem Server beim Benutzer gespeichert, gleich wie er
  sich anmeldet (eingebaute Anmeldung, Gateway, Entwicklungsnutzer), und gelten so in jedem Browser. Farbschema und
  Sprache merkt sich der Browser zusätzlich, um sie schon vor der Antwort des Servers zu zeigen (das Farbschema in
  `localStorage`, Schlüssel `camus.theme`; die Sprache im Cookie `camus_lang`, Pfad `/_camus/`, nach dem der Server die
  Texte der Sprache schickt); die Anmeldeseiten und die Leiste des direkten Bearbeitens folgen ihnen. Die beim Arbeiten
  oben gewählte Site gehört zum Browser-Tab (`sessionStorage`, Schlüssel `camus.site`): Zwei Tabs können an zwei Sites
  arbeiten, und der nächste beginnt wieder bei der Start-Site. Speicher: `user_settings` in der Konfiguration (Standard
  `{driver: fs, dir: ./data/user-settings}`), eingerichtet wie `drafts` (`fs`, `mem`, `sql`; nicht in einem Mount, nicht
  im Speicher der Entwürfe); eine JSON-Datei je Benutzer, benannt nach dem SHA-256 des Benutzernamens.
  `GET /_camus/api/me` liefert `settings`
  (`{"theme": "system"|"light"|"dark", "language": "en"|"de"|"", "start_site": "<site>"|"", "start_view": "dashboard"|…, "keep_drafts": false, "mail_off": {…}, "mail_digest": {…}, "digest_at": "07:00", "digest_zone": ""}`,
  die E-Mails wie unter [*E-Mails an die Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)),
  `PATCH /_camus/api/me/settings` ändert sie (ohne Rolle; was fehlt, bleibt; `""` setzt Sprache, Start-Site und die
  Zeitzone der E-Mail am Tag zurück).
* **Aufgaben:** Jede Person mit der Rolle `editor` sieht alle Aufgaben, legt welche an, ändert, übernimmt, kommentiert
  und erledigt sie; löschen darf eine Aufgabe nur, wer sie angelegt hat, oder ein Administrator. Eine Aufgabe hat einen
  Titel, einen Text, einen **Bezug** (der Ressourcenpfad einer Seite, einer Datei, eines Ordners oder der Wurzel einer
  Site oder der Bibliothek; leer: ohne Bezug), eine Person (`assignee`) **oder** eine Rolle (`role`), für die sie ist,
  eine Fälligkeit (`due`, ein Tag) und einen Status (`open`, `doing`, `done`). Ihr **Verlauf** hält fest, wer sie
  angelegt, kommentiert und welches Feld geändert hat (die letzten 500 Einträge; eine Änderung des Texts ohne dessen
  Inhalt). Der Bezug muss beim Anlegen existieren; wird er verschoben oder umbenannt (auch ein Ordner darüber oder die
  Site, deren Ordner mitgeht), geht die Aufgabe mit, beim Kopieren bleibt sie beim Original, und ist er gelöscht, zeigt
  die Aufgabe das (`subject_info.missing`). „Für mich“ sind die nicht erledigten Aufgaben, die dem Benutzer oder einer
  seiner Rollen gegeben sind. Aufgaben sind Arbeit an den Inhalten, kein Inhalt: Sie gehen in kein Release. Speicher:
  `tasks` in der Konfiguration (Standard `{driver: fs, dir: ./data/tasks}`), eingerichtet wie `drafts` (`fs`, `mem`,
  `sql`; nicht in einem Mount, nicht im Speicher der Entwürfe, der Benutzereinstellungen oder des Journals); eine
  JSON-Datei je Aufgabe. API (Rolle `editor`): `GET /_camus/api/tasks` (`?state=open|done`, `?mine=true`,
  `?subject=<pfad>` und `&below=true` für alles darin; mit `subject_info` (`kind`: `page`, `file`, `folder`, `site`,
  `library`; `site`, `rel`, `title`, `missing`), `mine` und `may_delete`), `POST /_camus/api/tasks`
  (`{"title", "text", "subject", "assignee"|"role", "due"}`), `GET|PATCH|DELETE /_camus/api/tasks/{id}` (PATCH mit
  denselben Feldern und `state`; was fehlt, bleibt), `POST /_camus/api/tasks/{id}/comments` (`{"text"}`),
  `PATCH|DELETE /_camus/api/tasks/{id}/comments/{comment}` (ein Kommentar über die `id` seines Eintrags im Verlauf:
  geändert von dem, der ihn geschrieben hat, `{"text"}`, die Zeit in `edited`; gelöscht von ihm oder einem
  Administrator, sein Eintrag bleibt mit `deleted` und ohne Text, damit die Antworten danach in ihrer Reihenfolge lesbar
  bleiben; `may_delete_comments` sagt, dass der Benutzer auch die anderer löschen darf) und `GET /_camus/api/people`
  (wem eine Aufgabe gegeben werden kann: die aktiven Konten der eingebauten Anmeldung, wer in einer Aufgabe vorkommt,
  und die Rollen; mit einem Gateway kennt Camus nur diese, ein anderer Benutzername lässt sich trotzdem eintragen). Die
  Adresse `#/tasks?subject=<pfad>` zeigt die Aufgaben zu einem Bezug und dem, was darin liegt,
  `#/media/<site>?file=<pfad>` öffnet die Angaben einer Datei.
* **Kommentare:** Ein Kommentar an einem Feld einer Seite oder an einer Stelle ihres Textes ist eine Aufgabe zur Seite
  mit einem **Anker** (`anchor`: `field`, der Pfad des Felds wie `title`, `fields.body`, `meta.summary`,
  `fields.elements.2.text` oder, in einem Eintrag einer Liste, `fields.team.1.role`; `label`, wie das Formular es
  nannte; `quote`, die Wörter, mit etwas von dem, was `before` und `after` ihnen steht; `entry`, die ID des Eintrags, in
  dem das Feld liegt, die der Server aus der Seite nimmt), angegeben beim Anlegen oder später (`PATCH` mit `anchor`
  verschiebt einen Kommentar, der Verlauf sagt es mit der Art `anchor` und dem Namen des Felds) und weg, sobald die
  Aufgabe einen anderen Bezug bekommt; ihr Titel ist die erste Zeile ihres Texts, wo sie keinen hat, und folgt einer
  Änderung des Texts. Ein Kommentar an einem Feld eines Eintrags folgt dem Eintrag, wenn die Einträge verschoben werden,
  und geht mit ihm verloren, an der Liste. Die Wörter werden wiedergefunden, wo immer sie jetzt stehen, ohne Leerzeichen
  und Zeilenumbrüche, an der Stelle mit dem meisten von dem, was um sie stand, auch in einem anderen Feld, wenn
  Inhaltselemente verschoben wurden; ein Fließtext wird so durchsucht, wie er gespeichert ist und wie der Editor ihn
  zeigt, ohne seine Auszeichnungen. Die API sagt bei jedem Kommentar, wo, in der Seite, wie der Benutzer sie im Editor
  sieht (sein Entwurf, sonst die Seite): `anchor_info` (`field`, und `lost`, sobald die Wörter, der Eintrag oder die
  Seite weg sind). Der Editor markiert die Wörter in einem Fließtext, in einem einzeiligen Feld und in der Vorschau. Wen
  der Text einer Aufgabe oder ein Kommentar mit `@` nennt (`@anna`, `@anna@example.org`), erfährt per E-Mail davon, wenn
  er die Seite sieht (die Art der Mails `tasks`); die Kommentare einer Aufgabe erreichen, für wen sie ist, wer sie
  angelegt und wer sie zuvor kommentiert hat. Die Adresse `#/edit/<pfad>?comment=<id>` öffnet den Editor an der Stelle
  eines Kommentars, so verlinken ihn die E-Mails.
* **Hinweise:** Was Camus in den Sites und der Bibliothek fehlt, rechnet der Redaktionsserver bei jeder Anfrage neu aus
  und speichert es nicht; ist es behoben, ist der Hinweis weg. Arten (`kind`): `broken` (ein Verweis ins Leere, wie ihn
  die Linkprüfung meldet), `invalid` (eine Seite, die sich nicht lesen lässt; beide halten das Veröffentlichen auf),
  `offline` (ein Verweis auf eine Seite oder Datei, die zu einem Zeitpunkt vom Netz geht oder ging, aus etwas, das
  länger bleibt; mit `ref`, `offline_at`, `offline` und `offline_from`, siehe [*Offline zu einem
  Zeitpunkt*](CONCEPTS.de.md#offline-zu-einem-zeitpunkt)), `pack` (eine Sprache einer Site, für die Camus kein
  Sprachpaket hat, weder ihr eigenes noch das ihrer Grundsprache: Ihre Besucher sehen die Texte von Camus dort auf
  Englisch; zur Site, mit `lang`), `rights` (Nutzungsrechte abgelaufen oder in 30 Tagen), `undescribed` (ein Bild, das
  eine Seite ohne Beschreibung zeigt und das selbst keine hat), `accessibility` (eine Seite, in deren Inhalt die Prüfung
  der Barrierefreiheit etwas findet, siehe *Barrierefreiheit* unten), `outdated` (eine Übersetzung, deren Original sich
  geändert hat) und `untranslated` (eine Seite in einem Ordner aus `expect_translations` ohne Fassung in einer weiteren
  Sprache). Jeder Hinweis hat einen Bezug (`subject`) und einen Schlüssel (`key`: die Art, bei `untranslated` und `pack`
  mit der Sprache, `untranslated:en`, `pack:fr`, bei `broken` und `offline` mit dem Verweis, `broken:/news/a`,
  `offline:/fest`). Eine Aufgabe, die mit `"hint": "<key>"` zu ihrem Bezug angelegt wird (der Hinweis muss gelten, sonst
  409), ist **aus dem Hinweis entstanden** und wird von selbst erledigt, sobald er nicht mehr gilt (Camus prüft das,
  wenn die Aufgaben oder die Hinweise abgefragt werden; der Verlauf sagt `resolved`); öffnet sie jemand wieder oder gibt
  ihr einen anderen Bezug, ist sie eine gewöhnliche Aufgabe. Eine fehlende Übersetzung, die es nicht braucht, oder eine
  Sprache, mit der eine Site ohne Paket auskommt, lässt sich als **nicht nötig** ausblenden; das hält der Speicher der
  Aufgaben fest (`dismissed.json`), und es wandert beim Verschieben mit. API (Rolle `editor`): `GET /_camus/api/hints`
  (`?site=<name>` oder `library`; `hints` und `dismissed`, jeder mit `subject_info` und der offenen Aufgabe dazu,
  `task`), `POST /_camus/api/hints/dismiss` und `POST /_camus/api/hints/restore` (`{"subject", "hint"}`).
* **Barrierefreiheit:** Die Prüfung aus dem Paket `a11y` liest eine Seite, wie Besucher sie bekommen, das Theme mit dem
  Inhalt (`render.Renderer.PageToCheck`), und nennt, was Menschen mit Behinderungen aussperrt: Bilder, Links,
  Schaltflächen, Felder und Frames ohne Namen, Linktexte, die nichts darüber sagen, wohin sie führen („hier“, eine bloße
  Adresse; die Texte je Sprache in `vague_links` der `formats.yaml` eines Pakets), Tabellen ohne Kopfzeilen, Videos ohne
  Untertitel (ein `<track>` der Art `captions` oder `subtitles`; eines, das stumm ohne Bedienelemente läuft, braucht
  keine), Überschriften, die leer sind oder eine Ebene überspringen, eine Seite ohne Sprache, Titel oder
  Hauptüberschrift. Jeder Fund hat seine Regel (`rule`), das Erfolgskriterium der WCAG 2.1 (`wcag`), `error` oder
  `warning` (`level`) und wo er liegt: das Feld (`field`), das Inhaltselement (`element`), die Seite, von der ein
  geerbtes Element kommt (`from`), oder das Theme (`theme`: um den Inhalt herum, oder ein Text, den eine Vorlage
  außerhalb der Felder schreibt, die die Redaktion schreibt, und den sie nicht ändern kann). Die Markierungen der Felder
  und Elemente, wie sie der Editor in der Seite hat, unterscheiden das; die Bilder ohne Beschreibung kommen aus den
  Medien, wie bei `undescribed`. `GET /_camus/api/accessibility/<path>` (Rolle `editor`) prüft eine Seite mit den
  Entwürfen des Benutzers (`checked`: false für eine Seite ohne eigenes HTML; `errors` und `warnings` zählen den
  Inhalt); die Hinweise nennen jede Seite mit Funden in ihrem Inhalt (Art `accessibility`, mit `accessibility`:
  `errors`, `warnings`, `rules`; nicht ein Bild ohne Beschreibung, das `undescribed` nennt), einmal je Version der Seite
  geprüft und bis zu 10 Minuten behalten, so viele Seiten zugleich, wie es Prozessoren gibt; der Probelauf einer
  Veröffentlichung und einer Einreichung nennt sie unter den Seiten, die er hinzufügt oder ändert (`accessibility`). Bei
  einer Site, deren Definition `accessibility: required` sagt (siehe [SETUP.de.md](SETUP.de.md)), wird ein Release
  abgelehnt, das eine ihrer Seiten mit einem Fehler im Inhalt hinzufügt oder ändert (422, mit `accessibility`: den
  Seiten, jede mit `site`, `path`, `errors` und diesen `findings`), auch im Probelauf und beim Einreichen; Warnungen,
  Funde des Themes und unveränderte Seiten halten nichts auf, sodass auch eine Site mit vielen alten Seiten es verlangen
  kann. `GET /_camus/api/sites/<site>/accessibility` (Rolle `editor`) ist der Bericht einer Site, ihre Seiten, wie sie
  gespeichert sind: wie viele geprüft wurden (`pages`), die `errors` und `warnings` in ihrem Inhalt, die Funde des
  Themes (`theme`, auf jeder Seite, auf der es sie gibt), und in `found` jede Seite mit Funden (`path`, `url`, `title`,
  die Zahlen, `findings`); `?format=csv` gibt eine Zeile je Fund (Seite, Adresse, Titel, Stufe, Regel, WCAG, wo: Inhalt
  oder Theme, Feld, Text), für ein Audit oder eine Erklärung zur Barrierefreiheit; das Feld `issues` des Typs
  `accessibility-statement` übernimmt ihn im Editor als Liste (siehe
  [HANDBOOK.de.md](HANDBOOK.de.md#die-erklärung-zur-barrierefreiheit)).
* **Vorschau-Links:** eine Adresse, die Seiten oder Ordner mit allem darunter aus einer Site so zeigt, wie der
  Arbeitsstand sie hält (oder der Workspace, in dem der Link erstellt wurde), allen, die sie haben, ohne Anmeldung, bis
  zu einer Zeit: um Unveröffentlichtes jemandem ohne Zugang zur Redaktionsoberfläche zu zeigen. Erstellt in der
  Oberfläche mit **Mehr ▾ → Vorschau-Link …** einer Seite oder eines Ordners (in der Inhalte-Ansicht und im Editor); das
  Dashboard listet die eigenen (siehe das [Handbuch](HANDBOOK.de.md#vor-dem-veröffentlichen-zeigen-vorschau-links)). Die
  Adresse ist `/_camus/preview-link/<token>/<pfad>` auf dem **Redaktionsserver**, den die Empfänger also erreichen
  müssen; das Token (32 zufällige Bytes) ist alles, was es braucht, und nur sein SHA-256 benennt die Datei des Links.
  Was sie ausliefert: den gespeicherten Stand, nie Entwürfe, gerendert wie die Live-Site mit einem Band oben („Vorschau,
  nicht veröffentlicht“, bis wann), mit `Cache-Control: private, no-store`, `Referrer-Policy: no-referrer` und
  `X-Robots-Tag: noindex`; kein Cookie geht hinein oder hinaus. Gezeigt werden die Seiten des Links und die Dateien, die
  sie verwenden (auch neue und geschützte, gefunden als die Verweise dieser Seiten); jede andere Adresse antwortet mit
  einem 404-Hinweis „Nicht Teil dieser Vorschau“ und der Adresse auf der Live-Site. Listen, die Suche und die Sitemap
  nennen nur die Seiten des Links und was live und für alle sichtbar ist, damit nichts hinausgelangt, was anderswo
  wartet (ein Embargo, eine Seite eines geschützten Ordners). Ebenso wenig ein verborgener Teil der Site, den die
  Person, die den Link erstellt hat, nicht sieht (siehe *Verborgene Teile* in [SETUP](SETUP.de.md#sites)), auch
  nicht in einem seiner Ordner: Einen Ordner, der einen enthält, kann diese Person nicht verlinken (`403`), und ein
  Teil, den sie nicht mehr sieht, fällt aus ihren Links heraus. Ein Link endet zu seiner Zeit, wenn er zurückgezogen
  wird
  (von wem ihn erstellt hat oder einem Administrator), wenn wer ihn erstellt hat, seine Site nicht mehr bearbeiten darf
  (ein Konto, das gesperrt oder gelöscht ist, eine entzogene Rolle oder ein entzogener Site-Zugang; bei einer Anmeldung
  über ein Gateway prüft Camus die Rollen und Gruppen, die die Person beim Erstellen hatte), und wenn der Workspace
  gelöscht wird, den er zeigt. Er folgt seinen Seiten und Ordnern, wenn sie verschoben werden, und seiner Site, wenn sie
  umbenannt wird. Das Audit verzeichnet `preview_link.create`, `preview_link.delete` und das erste Öffnen,
  `preview_link.open` (`via: preview_link`, mit der IP-Adresse; nie das Token). Konfiguration:

  ```yaml
  preview_links:                 # wo die Links liegen (Standard {driver: fs, dir: ./data/preview-links}), eingerichtet wie drafts
    dir: ./data/preview-links
  editorial:
    preview_links:
      enabled: true              # der Standard; false: kein Menüeintrag, keine API, keine Adresse
      max_days: 30               # wie lange ein Link höchstens gilt, 1 bis 365 (Standard 30); die Oberfläche bietet zuerst eine Woche an
  ```

  Der Speicher hält die Tokens selbst (damit die Oberfläche einen Link noch einmal kopieren kann): behandle ihn wie die
  Entwürfe. Abgelaufene Links werden beim Start des Servers und alle sechs Stunden entfernt. API (Rolle `editor`):
  `GET /_camus/api/preview-links` (die eigenen, die noch gelten, die eines Administrators alle; `?path=<Ressourcenpfad>`
  nur die, die ihn zeigen; jeder mit `path`, der Adresse zum Öffnen, `author`, `mine`), `POST /_camus/api/preview-links`
  (`{"paths": [Seiten und Ordner einer Site, als Ressourcenpfade], "days", "note"}`, höchstens 50 Pfade und eine Notiz
  von 200 Zeichen; nicht die ganze Site, nicht die Bibliothek) und `DELETE /_camus/api/preview-links/{id}`.
  `GET /_camus/api/me` nennt `preview_link_days` (0: es werden keine erstellt).
* **Papierkorb:** Eine Seite, eine Datei (mit ihren Metadaten), ein Ordner (mit allem darin) oder eine ganze Site (ihre
  Definition und ihre Inhalte), die in der Redaktion gelöscht wird, kommt zuerst in den Papierkorb, so wie sie beim
  Löschen war, mit den Entwürfen ihrer Seiten, gleich von wem, und wartet dort einige Tage (standardmäßig 30). Das zählt
  vor allem für das, was nie veröffentlicht war und in keinem Release steht; was live war, kommt auch aus dem Live-Stand
  zurück (*Wiederherstellen*, oben), aber so, wie es veröffentlicht war. Die Meldung nach dem Löschen nimmt es sofort
  zurück (**Zurücknehmen**); die Ansicht **Papierkorb** (in der Leiste) listet, was gelöscht wurde, das Neueste zuerst,
  mit wer es gelöscht hat und bis wann es wartet, und holt es dorthin zurück, wo es war (**Wiederherstellen**), oder
  entfernt es endgültig (**Endgültig entfernen**: wer es gelöscht hat, oder ein Administrator). Zurückholen braucht das
  Recht, jede Stelle zu ändern, an die es zurückkommt, und dass keine dieser Stellen inzwischen von einer anderen Datei
  belegt ist (dann kommt nichts zurück, und die Antwort nennt sie); eine Datei, die so da ist, wie der Papierkorb sie
  hält (ein Löschen, das auf halbem Weg stehen blieb), gilt als zurück. Die Zugriffseinstellungen kommen zurück, wie sie
  waren, die von Ordnern zuerst. Die Entwürfe kommen zu ihren Benutzern zurück und stehen wie vorher auf der
  zurückgeholten Seite; ein Entwurf, den jemand inzwischen begonnen hat, bleibt. Eine Site im Papierkorb sehen und
  zurückholen nur Administratoren, in den Arbeitsstand, und nur, solange die anderen Sites ihrer Definition Platz lassen
  (keine andere hat inzwischen einen ihrer Hosts übernommen oder ist zur Standard-Site geworden; sonst kommt nichts
  zurück, und die Antwort nennt die Probleme). Ein Original, das mit seinen Übersetzungen gelöscht wurde, wobei eine
  davon zum Original wurde, macht die anderen wieder zu seinen Übersetzungen und das neue Original wieder zu einer,
  jeweils mit dem, was sie vom Original wussten (`translation_base`), wo die Seite noch sagt, was das Löschen sie sagen
  ließ, und das neue Original inzwischen nichts übersetzt; eine Seite, die darin geändert wurde, bleibt, wie sie ist,
  und die Antwort nennt sie. Was zurückkommt, steht im Journal als Änderung dessen, der es zurückholt. Der Papierkorb
  ist für den Arbeitsstand und jeden Workspace getrennt: Ein Löschen kommt dorthin zurück, wo es gelöscht wurde, und der
  Papierkorb zeigt die des Workspace, in dem man arbeitet. Aufgeführt werden nur die Sites, die man sieht. Würde der
  Papierkorb mehr halten als seine Größe (die Entwürfe zählen mit), gehen die ältesten Löschungen zuerst; ein Löschen,
  das größer ist als die ganze Größe, wird nicht aufbewahrt: Es ist endgültig weg, die Meldung sagt es, und die
  Rückfrage vor dem Löschen eines Ordners oder einer Site sagt es vorher. Lässt sich nichts in den Papierkorb schreiben,
  wird nichts gelöscht. Konfiguration:

  ```yaml
  trash:                         # wo der Papierkorb liegt (Standard {driver: fs, dir: ./data/trash}), eingerichtet wie drafts
    dir: ./data/trash
  editorial:
    trash:
      enabled: true              # der Standard; false: Gelöschtes ist sofort weg, und die Oberfläche hat keinen Papierkorb
      keep_days: 30              # wie lange ein Löschen wartet, 1 bis 365 (Standard 30)
      max_size: 1GB              # wie viel der Papierkorb zusammen hält (Standard 1GB)
  ```

  Abgelaufene Löschungen werden beim Start des Servers und jede Stunde entfernt. API (Rolle `editor`):
  `GET /_camus/api/trash` (jedes Löschen mit `id`, `path`, `kind` (`page`, `file`, `folder`, `site`), `title`, `site`,
  `user` und `name` dessen, der es gelöscht hat, `deleted`, `expires`, `size`, `file_count`, den ersten 50 `files`,
  `draft_count`, `may_restore`, `may_remove`; nicht, was die Entwürfe sagen), `POST /_camus/api/trash/{id}/restore`
  (antwortet mit `path`, `kind`, `site`, der Zahl der zurückgekommenen `files` und `drafts`, wie viele Seiten wieder
  verknüpft wurden (`relinked`) und den Pfaden in `not_relinked`; `409` mit `conflict: taken` und den Pfaden in `taken`
  oder mit `conflict: site` und den Problemen in `site_problems`) und `DELETE /_camus/api/trash/{id}`. Das Löschen einer
  Seite oder Datei (`DELETE /_camus/api/resources/{pfad}`, das mit `200` und JSON antwortet), eines Ordners
  (`POST /_camus/api/folders/delete`), mehrerer auf einmal (`POST /_camus/api/files/delete`, jeder ein Löschen für sich,
  in `deleted`), eines Originals mit seinen Übersetzungen (`POST /_camus/api/translations/delete`)
  oder einer Site (`POST /_camus/api/site-store/{name}/delete`; mit `keep_content` nur die Definition) antwortet mit der
  ID des Löschens im Papierkorb (`trash`) oder mit `too_large_for_trash: true`; der Trockenlauf eines Ordners oder einer
  Site sagt Letzteres vorher. `GET /_camus/api/me` nennt `trash_days` (0: es gibt keinen Papierkorb).
* **Zusätzliche API-Endpunkte** (auch per curl nutzbar): `GET /_camus/api/me`, `GET /sites`,
  `GET|PUT|PATCH /models/{pfad}` (JSON, YAML oder einzelne Werte, mit `version` und `create`), `POST /convert`,
  `GET /sites/{site}/pages`, `GET /sites/{site}/media` (mit den `meta` jeder Datei, wo sie verwendet wird und was ihr
  fehlt), `GET /sites/{site}/folders` (mit den `meta` jedes Ordners), `GET|PUT /sites/{site}/meta/{pfad…}` und
  `GET|POST /sites/{site}/tags` (die Metadaten von Dateien und Ordnern, siehe Medien), `POST /sites/{site}/embedded` und
  `GET /sites/{site}/media-notices` (was Dateien über sich sagen, was den Medien fehlt, siehe Medien).
* **Ansichten eines eigenen Programms:** Ein Programm, das `app.Main` ausführt, fügt der Redaktions-API Routen und der
  Oberfläche Ansichten hinzu: `server.RegisterAddition` gibt dem Redaktionsserver eine `admin.Addition`, mit einem
  eigenen Speicher für das, was sie aufbewahrt, und `ui.Register` ihre Dateien, ausgeliefert unter `/_camus/ui/<name>/`.
  Jede Route durchläuft die Prüfungen jeder Anfrage der API (die Rolle, die sie nennt, oder wer angemeldet ist; derselbe
  Ursprung; `request.start` und `request.end` im Audit), und was das Programm über eine Person sagt, steht in
  `GET /_camus/api/me` unter `additions`. Seine Skripte laden, bevor die Oberfläche startet, und fügen mit `addView`
  (`js/util.js`) eine Ansicht hinzu: ihre Route, ihren Eintrag in der Leiste und eine Zahl daneben, die auch das
  Dashboard zeigt. Es ändert die Definition einer Site wie die API (`API.ChangeSite`) und schreibt einer Person per
  E-Mail (`API.Tell`).

## Sprachen

Die Redaktionsoberfläche spricht **Englisch** (Voreinstellung) und **Deutsch**, weitere Sprachen über **Sprachpakete**
(siehe unten). Die Sprache wählt man in der Kopfleiste (neben der Site), unter „Mein Konto“ oder auf den Anmeldeseiten.
Sie steht in den Benutzereinstellungen (siehe oben), und der Browser merkt sie sich (im Cookie `camus_lang`, Pfad
`/_camus/`) und startet in ihr; nach dem Anmelden entscheiden die Benutzereinstellungen, ein Browser mit einer anderen
Sprache wechselt einmal. Eine eben auf der Anmeldeseite gewählte Sprache gewinnt und wandert in die
Benutzereinstellungen. Eine neue Wahl lädt die Seite neu (bei ungespeicherten Änderungen fragt sie vorher). Sie gilt
überall, wo die Oberfläche erscheint:

* in **der Oberfläche** selbst, Datumsangaben eingeschlossen, und auf **den Anmelde- und Einrichtungsseiten** (sie
  teilen sich die Wahl);
* beim **direkten Bearbeiten in der Seite:** Bearbeitungsleiste, Dialoge und Werkzeugleisten sprechen die Sprache der
  Oberfläche, die Seite behält ihre eigene (was der Editor einfügt, trägt ein `lang`-Attribut). „In der Seite
  bearbeiten“ öffnet meist den eigenen Host der Site, auf dem der Browser noch nichts gewählt hat: Der Link trägt die
  Wahl im Fragment mit (`#camus-lang=de`), die Seite setzt das Cookie, entfernt es und lädt noch einmal;
* für **die Texte von Kern, Erweiterungen und Theme** (Namen der Seitentypen und Elemente, Beschriftungen und Hilfetexte
  der Felder, Platzhalter, Einstellungen): die Sprachpakete übersetzen die des Kerns (`site.yaml`), die `types.yaml`
  einer Erweiterung und die `theme.yaml` eines Themes ihre eigenen, siehe
  [*Übersetzungen*](CONCEPTS.de.md#übersetzungen) unter „Typen mit Schema“;
* für **die E-Mails an die Redaktion** (Anfragen, Entscheidungen, Aufgaben, die tägliche Sammelmail, ein neues
  Passwort): Sie gehen in der Sprache der Person hinaus, an die sie gehen.

Eine Sprache, die **von rechts nach links** geschrieben wird (Arabisch, Hebräisch, Persisch, Urdu: Camus erkennt sie an
der Schrift, die CLDR der Sprache gibt, `langpack.Direction`), dreht die Oberfläche, die Anmeldeseiten und die Leiste
des direkten Bearbeitens um: Ihr Layout richtet sich nach Anfang und Ende einer Zeile, nicht nach links und rechts, also
steht die Navigation rechts, ein Dialog schließt links, und die Pfeile und Symbole, die entlang einer Zeile zeigen
(zurück, weiter, rückgängig, einrücken), zeigen in die andere Richtung. Die Pfeiltasten folgen: Die linke geht zum
nächsten Reiter, rückt einen Eintrag der Navigation ein und gibt dem Formular neben der Vorschau mehr Platz. Die Seite
unter der Leiste des direkten Bearbeitens behält ihre eigene Richtung.

Die Admin-API antwortet auf Englisch. Die Meldungen, die die Oberfläche kennt, gibt sie in eigener Formulierung in der
gewählten Sprache wieder (`internal/ui/web/js/api.js`); andere erscheinen so, wie der Server sie schickt, darunter die
Prüfungen beim Veröffentlichen (sie nennen Felder mit den Beschriftungen aus `core.yaml` oder `types.yaml`). Was die
Sites ihren Besuchern zeigen, folgt der Sprache der Seite, nicht der der Oberfläche (siehe [*Inhalte in mehreren
Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)); nicht übersetzt werden die Kommandozeile und das Log.

### Sprachpakete

Jede Sprache von Camus außer Englisch ist ein **Sprachpaket**: ein Ordner mit dem Kürzel der Sprache (`fr`, `pt-BR`),
nur Daten, kein Code. Auch Deutsch ist eines, in Camus eingebaut (`internal/langpack/builtin/de/`, die englischen Texte
nach Schlüssel in `builtin/en/`). Ein Paket hat eine Datei je Teil, jede davon kann fehlen:

| Datei | Übersetzt | Wie |
|---|---|---|
| `language.yaml` | das Paket selbst: `code`, `name` (in der Sprache: „Français“), dazu `version`, `description`, `author`, `license`, `homepage`, `camus` (die Versionen, zu denen es passt) | Pflicht |
| `editorial.yaml` | die Redaktionsoberfläche | englischer Text → Übersetzung |
| `signin.yaml` | die Anmelde- und Einrichtungsseiten des Redaktionsservers | englischer Text → Übersetzung |
| `site.yaml` | was der Kern auf den Sites zeigt (Suche, Formulare, eine nicht gefundene Seite), die Titel der Weiterleitungen, die er anlegt, und seine Seitentypen und Felder in der Redaktionsoberfläche | englischer Text → Übersetzung |
| `visitors.yaml` | die Kontoseiten und die E-Mails an Besucher | Schlüssel → Text |
| `editors.yaml` | die E-Mails an die Redaktion, auch die beim Anmelden | Schlüssel → Text |
| `formats.yaml` | wie die Sprache Datum, Uhrzeit, Aufzählungen und Zahlen schreibt, die Sätze eines wiederkehrenden Termins und die Texte von Links, die nichts sagen (`vague_links`, für die Prüfung der Barrierefreiheit) | Muster, vollständig oder gar nicht |

```yaml
# editorial.yaml
"Delete “{name}”?": "Supprimer « {name} » ?"
"{n} files": {"one": "{n} fichier", "other": "{n} fichiers"}
# formats.yaml (ein Teil)
full: "{weekday_long} {day} {month} {year}"
clock: "{hour2}:{minute2}"
at: "{time}"
between: "{from}–{to}"
ordinal: {"one": "{n}er", "other": "{n}e"}
```

* **Was einem Paket fehlt, erscheint auf Englisch**, Text für Text; ein Paket darf auch nur einen Teil übersetzen. Ein
  Paket für eine Region (`de-CH`) nimmt, was ihm fehlt, aus seiner Grundsprache (`de`), dann aus dem Englischen. Ein
  Paket für eine Sprache, die Camus hat, legt sich Eintrag für Eintrag darüber (ein deutsches Paket mit „du“ für die
  E-Mails etwa).
* **Platzhalter** (`{name}`) müssen die des englischen Textes bleiben; **Mehrzahlformen** folgen den Regeln von CLDR
  (`Intl.PluralRules` im Browser, `golang.org/x/text` auf dem Server): Ein Text mit einer Zahl hat eine Form je
  Kategorie der Sprache (`zero`, `one`, `two`, `few`, `many`, `other`; `other` ist Pflicht, `"=1"` gibt einer einzelnen
  Zahl eine eigene, und eine Form darf `{n}` weglassen wie „Eine Datei“). Ein Text, der das verletzt, ein Schlüssel, den
  Camus nicht kennt, und eine unvollständige `formats.yaml` sind Probleme: Der Eintrag bleibt draußen, die übrigen
  gelten.
* **Texte werden immer maskiert**, eine Übersetzung bringt kein HTML in eine Seite.
* **Nicht in einem Paket:** die Stammformen und Stoppwörter der Suche, das Handbuch und die Prompts der KI-Hilfe.

#### Eine Sprache ohne Paket

Eine Sprache einer Site, für die Camus kein Paket hat (weder ihr eigenes noch das ihrer Grundsprache: `de-CH` hat das
deutsche, Englisch braucht keins), ist ein **Hinweis** zur Site (Art `pack`, siehe *Hinweise*), steht unter **Sites**
bei der Site und, als Notiz, die niemanden am Veröffentlichen hindert, in der Prüfung vor dem Veröffentlichen der Site
oder eines Pakets (`missing_packs` in der Probe von `POST /_camus/api/publish` und `POST /_camus/api/approvals`;
`missing_packs` einer Site in `GET /_camus/api/site-store`).

**`camus language template [-o <datei>] <code>`** schreibt ein Paket zum Übersetzen als ZIP: `language.yaml` zum
Ausfüllen, jeden Text von Camus mit dem englischen und dem deutschen in einem Kommentar darüber, Formen für die
Mehrzahlkategorien der Sprache und `formats.yaml`, wie Englisch Daten schreibt, zum Anpassen; für eine Sprache, die
Camus hat, sind ihre Übersetzungen eingetragen. **`camus language check <ordner>`** liest ein Paket so, wie Camus es
liest, nennt die Probleme und sagt, wie viel jedes Teils es übersetzt (Exit-Code 1 bei einem Problem).

#### Ein Paket installieren

Pakete liegen im Arbeitsstand unter **`/languages/<code>/`** (ein Mount wie `/extensions`, siehe `configs/camus.yaml`)
und gehen mit ihm in jedes Release. In der Ansicht **Erweiterungen** listet die Karte **Sprachen** jede Sprache mit dem,
was sie übersetzt (je Datei beim Darüberfahren), ihrer Version und dem, was von ihr draußen blieb; dort lädt `admin` ein
Paket als ZIP hoch (sein Ordner darf oben liegen, wie in der Vorlage; das Kürzel kommt aus dem Dateinamen,
`pt-BR-1.0.0.zip` ergibt `pt-BR`) und entfernt es, und jede Redakteurin lädt die Vorlage einer Sprache herunter, mit
dem, was der Arbeitsstand von ihr übersetzt. Auch ein Katalog bietet Pakete an, als Art `language` (siehe
[CATALOG.de.md](CATALOG.de.md)): mit geprüfter Signatur installiert, mit `package.yaml` daneben, und aktualisiert wie
Erweiterungen.

* **Wann es gilt:** Der Redaktionsserver (die Oberfläche, die Anmeldeseiten, die E-Mails an die Redaktion, die
  Vorschau-Links) übernimmt ein Paket sofort, ein im Ordner von Hand geändertes nach zwei Sekunden; die Live-Sites mit
  dem nächsten Veröffentlichen, wie ein Theme (unter *Änderungen*: „Sprachpaket „fr““). Ein Paket zu entfernen geht
  ebenso; was es übersetzte, erscheint wieder auf Englisch oder so, wie es das eingebaute Paket hat.
* **Geprüft beim Hochladen:** Ein ZIP für eine andere Sprache als sein Kürzel (`422`), eine Datei, die nicht zu einem
  Paket gehört (kein Skript, kein Template: nur `language.yaml`, die Teile, `formats.yaml`, eine `README` und eine
  `LICENSE`) und ein Paket ohne Namen werden abgelehnt; ein Text mit einem Problem bleibt draußen, und die Antwort nennt
  ihn. Ein Ordner, dessen Name nicht das Kürzel seines Pakets ist, bleibt draußen und wird protokolliert.
* **API** (der Body ist das ZIP): `GET /_camus/api/languages` (Rolle `editor` oder wer übersetzt, siehe unten),
  `GET /_camus/api/languages/{code}/template` (ebenso, ein ZIP), `PUT /_camus/api/languages/{code}` (Rolle `admin`,
  `201` mit der Abdeckung und den Problemen), `DELETE /_camus/api/languages/{code}` (Rolle `admin`; `404` für eine
  eingebaute Sprache ohne Paket darüber).

#### Übersetzen in der Redaktionsoberfläche

Freiwillige übersetzen Camus im Browser, Text für Text, ohne eine Datei in der Hand. Die Rolle **`translator`**
übersetzt jede Sprache außer Englisch, der Quelle; **`translator-<code>`**, das Kürzel kleingeschrieben
(`translator-fr`, `translator-pt-br`), eine Sprache; `admin` jede. Auch eine Rolle einer Gruppe oder eines Claims eines
Anbieters zählt (siehe [SETUP.de.md](SETUP.de.md)). Wer eine solche Rolle ohne `editor` hat, sieht allein die Ansicht
**Übersetzen** (und die Freigaben, wo sie über Anfragen entscheidet), mit ihrem Konto; eine Redakteurin, die übersetzt,
hat sie in der Navigation, die Administration erreicht sie über die Karte **Sprachen** (**Übersetzen** in der Zeile
einer Sprache, **Hier übersetzen** für ein neues Kürzel). `/me` sagt, was die Person übersetzen darf (`translates`:
`all` oder die `languages` mit ihren Kürzeln; `null` für nichts).

* **Die Ansicht** (`#/translate`, `#/translate/<code>`) listet die Sprachen, die die Person übersetzen darf, mit einem
  Balken, wie weit jede ist, dann die Texte eines Teils des Pakets (die Redaktionsoberfläche, die Anmeldeseiten, die
  E-Mails an die Redaktion, die Sites, die E-Mails an Besucher) und wie weit dieser Teil ist: zuerst die noch nicht
  übersetzten, oder alle, oder die übersetzten, eine Suche, 50 je Seite. Jeder Text steht neben dem englischen und, als
  Hilfe, dem Text einer anderen Sprache (der Sprache der Oberfläche, sonst Deutsch), mit den Platzhaltern, die bleiben
  müssen; getippt wird er in der Sprache und der Schreibrichtung des Pakets (`lang`, `dir`), ein Text mit einer Zahl in
  einem Feld je Pluralkategorie der Sprache, beschriftet mit Zahlen, für die es steht. **Daten und Zahlen** ist
  `formats.yaml` als Ganzes, ausgehend von dem des Englischen.
* **Speichern:** Ein Text wird gespeichert, wenn sein Feld verlassen wird, geprüft wie ein Paket (die Platzhalter, die
  Formen, ein Schlüssel, den Camus kennt); einer, der es nicht besteht, behält sein Feld markiert, mit dem Grund. Ein
  leeres Feld nimmt die Übersetzung weg. Ein Text, den jemand anderes geändert hat, seit er gezeigt wurde, wird nicht
  überschrieben (`409`): Das Feld zeigt dessen Text. Der Text geht in die Datei seines Teils in `/languages/<code>/`,
  neu geschrieben (die Texte von Camus in der Reihenfolge der Vorlage, dann die dessen, was ein Programm hinzufügt;
  Kommentare bleiben nicht erhalten), im Journal mit seiner Person verzeichnet; der Redaktionsserver spricht ihn sofort,
  die Live-Sites mit dem nächsten Veröffentlichen, wie bei einem hochgeladenen Paket. Ein aus einem Katalog
  installiertes Paket lässt sich weiter übersetzen, aber sein nächstes Update ersetzt es (seine Dateien passen nicht
  mehr zu ihrer Signatur, was die Karte zeigt).
* **Eine neue Sprache** bekommt zuerst ihren Namen (in der Sprache selbst, „Français“, den der Browser vorschlägt), und
  wer sie übersetzt und unter welcher Lizenz, wenn gewünscht: Das ist ihre `language.yaml`, Version `0.1.0`. Eine in
  Camus eingebaute Sprache (Deutsch) bekommt mit ihrem ersten Text ein eigenes Paket über dem eingebauten, das es
  Eintrag für Eintrag überlagert.
* **API:** `GET /_camus/api/languages/{code}/texts?part=editorial&reference=de` (die Texte eines Teils: `key`, der
  `english` Text eines Teils nach Schlüssel, `plural`, `reference`, `text`; `parts` mit `[translated, total]`, `forms`,
  `dir`, `info`, `exists`, `problems`), `PUT /_camus/api/languages/{code}/texts/{part}` mit `{"key", "text", "was"}`
  (`text` eine Zeichenkette, ihre Formen oder `null`; `was` der Text, von dem die Änderung ausging; `409` mit dem
  gespeicherten `text`, `422` mit dem Grund), `GET` und `PUT /_camus/api/languages/{code}/formats` (`{"yaml"}`; `422`
  mit den `problems` unvollständiger Formate, leere nehmen die Formate weg), `PUT /_camus/api/languages/{code}/info`
  (die Felder von `language.yaml`, das Kürzel aus der Adresse; `201` für ein neues Paket, `422` ohne Namen). Jeder
  braucht das Recht, die Sprache zu übersetzen (`403` ohne es, `400` für Englisch oder ein Kürzel, das keines ist).

Die Tests halten das eingebaute deutsche Paket vollständig (`internal/ui/i18n_test.go`, `internal/auth/i18n_test.go`,
`internal/theme/i18n_test.go`, `internal/visitor`, `internal/admin`). **Im Code** steht jeder sichtbare Text auf
Englisch und läuft über `t()` (Platzhalter als `{name}`), `tn()` für Anzahlen (`tn(count, "One file", "{n} files")`, die
Formen unter dem Text für „other“) oder `tf()`, wenn ein Element im Text sitzt, immer als Literal: So findet ihn der
Test. Die Oberfläche lädt die Texte ihrer Sprache vom Server (`/_camus/ui/lang.js`, `/_camus/auth/assets/lang.js`, nach
dem Cookie) vor `js/i18n.js`.

## Seiten kopieren, duplizieren, umbenennen und verschieben

In der **Inhaltsliste** (bei jeder Seite, jedem Medium und jedem Ordner) und im **Editor** gibt es das Menü **„Mehr
▾“**. Es öffnet einen Dialog mit drei Möglichkeiten:

| Möglichkeit | Wirkung |
|---|---|
| **Duplizieren** | eine Kopie neben dem Original (Name `…-kopie`, Titel „… (Kopie)“) |
| **Kopieren nach …** | eine Kopie an beliebiger Stelle, auch in **einer anderen Site** |
| **Umbenennen / Verschieben …** | ändert Name oder Ort einer Seite, eines Mediums oder eines **ganzen Ordners** (alles darunter zieht mit, auch leere Ordner; ein leerer Ordner lässt sich umbenennen) |

Der Dialog **zeigt vorher, was passiert** (Trockenlauf, bei jeder Eingabe neu): welche Dateien wohin gehen, welche
anderen Seiten angepasst werden, was kollidiert und was verdächtig aussieht. Bestätigen lässt sich erst, wenn der Server
zustimmt.

* **Verweise ziehen mit.** Eine Seite, ein Medium oder ein Ordner bekommt beim Umziehen eine neue Adresse. Verweise
  anderer Seiten darauf (`ref:/…`, auch im Fließtext) werden standardmäßig angepasst, ebenso **Pfadwerte ohne `ref:`**,
  die Templates direkt auflösen (z. B. `source: /posts`, `events: /events`): Der Linkindex kennt sie nicht, ein
  umgezogener Ordner würde sie still ins Leere zeigen lassen. Es wird der **Text** geändert (Kommentare, Reihenfolge und
  Einrückung bleiben), danach wird das Ergebnis geparst und mit dem verglichen, was die Abbildung der Pfade vorhersagt.
  **Stimmt es nicht überein** (etwa weil ein mehrzeiliger Text eine Zeile enthält, die wie ein Pfad aussieht), wird die
  Seite **nicht angefasst**, der Umzug abgelehnt und die Seite genannt: lieber von Hand anpassen als still etwas
  Falsches schreiben. Wer ohne Anpassung verschiebt, bekommt gesagt, wie viele Seiten danach auf die alte Adresse zeigen
  (die Linkprüfung blockiert dann das Veröffentlichen).
* **Weiterleitung.** Beim Verschieben einer Seite kann am alten Ort eine Weiterleitung (`type: redirect`, 301) stehen
  bleiben, damit Lesezeichen und Suchmaschinen die Seite weiter finden. Ein Ordner bekommt eine neben sich, an seiner
  alten Adresse (`/alt.yaml` für `/alt`), mit `below: true`, die auch jede Adresse darunter weiterschickt (`/alt/a` →
  `/neu/a`, siehe [*Suchmaschinen*](SITES.de.md#suchmaschinen)); dafür braucht der Ordner seine Indexseite, und an
  seiner alten Adresse darf keine Seite liegen. Ihr Titel, „Verschoben von /alt“, ist in der Sprache der Seiten dort,
  wie der einer Weiterleitung, die in der Statistik entsteht.
* **Kopieren.** Eine Kopie ändert nichts an bestehenden Verweisen (sie zeigen weiter auf das Original). Bei einem
  **Ordner** werden Verweise **zwischen den kopierten Seiten** standardmäßig auf die Kopien umgebogen. Verweise einer
  Kopie, die in der Ziel-Site ins Leere zeigen, werden als Warnung genannt (sie blockieren das Veröffentlichen erst
  dort).
* **Grenzen und Schutz.** Verschieben geht nur **innerhalb einer Site** (Verwaiste Verweise ließen sich sonst nicht
  anpassen); die Startseite, `_site.yaml` und `_navigation.yaml` lassen sich nicht umziehen. Nichts wird überschrieben;
  ein Ziel, das schon existiert oder dessen Adresse eine Ordnerseite (`b/index.yaml` gegen `b.yaml`) schon belegt, ist
  ein Konflikt. Ein Medium bleibt ein erlaubtes Medium, eine Seite bleibt eine Seite (`.yaml`). Höchstens 2000 Dateien
  je Vorgang.
* **Alles oder nichts.** Planung und Ausführung laufen unter derselben Sperre wie das Speichern einer Seite. Schlägt
  mitten im Vorgang ein Schritt fehl, wird **alles zurückgenommen** (neue Dateien, angepasste Seiten, gelöschte
  Originale). Ordner, die der Umzug auf seinem Weg geleert hat, werden entfernt; leere Ordner **daneben** (mit „Neuer
  Ordner“ angelegt) bleiben. Der Arbeitsstand ändert sich nur; live ist es erst nach dem Veröffentlichen. In der
  Änderungsübersicht erscheint ein Umzug als „gelöscht“ plus „neu“ (Umbenennungen werden dort nicht erkannt).
* **API.** `POST /_camus/api/files/copy` und `POST /_camus/api/files/move` (Rolle `editor`), Body
  `{"source","target","dry_run", …}` (nicht `from` und `to`, die die Regeln einer Web-Firewall gegen SQL-Injection am
  Anfang eines Bodys als SQL lesen, siehe [OPERATIONS.de.md](OPERATIONS.de.md#eine-web-firewall-davor)); `move` kennt
  `update_references` (Standard `true`) und `leave_redirect`, `copy` kennt `new_title` (einzelne Seite) und
  `retarget_inside_copy` (Ordner, Standard `true`). Die Antwort nennt `files`, `rewrites` (mit den geänderten Werten),
  `conflicts`, `blocked`, `warnings` und, bei Erfolg, `done`. Bei Konflikten antwortet der Server `409` mit demselben
  Plan.

## Export und Import

**Exportieren** im Menü **Mehr** einer Site unter **Sites** lädt ein ZIP-Archiv der Site herunter, wie sie im
Arbeitsstand ist: ihre Seiten, ihre Dateien mit ihren Metadaten (Beschreibungen, Fokuspunkte, Übersetzungen), ihre
Einstellungen, Muster und Navigation, in einem Ordner `site/`, mit einer Datei `camus-export.yaml` vorneweg, die die
Site, ihren Titel und ihre Sprachen nennt. Entwürfe, Aufgaben, der Verlauf und die Definition der Site (ihre Hosts und
Personen) sind nicht darin: Sie gehören zur Installation. Ein verborgener Teil der Site ist nur im Export derer, die ihn
sehen.

**Importieren …** im selben Menü nimmt einen Export in die Site: aus Camus, WordPress oder TYPO3, was der Dialog an der
Datei erkennt (ein Archiv aus Camus an `camus-export.yaml`, eines aus WordPress an `wp-content/uploads`, eines aus TYPO3
am Ordner seiner Dateien oder seiner `config.yaml`, die Datei eines Exports an ihrem Inhalt); wo er es nicht erkennt,
wählt die Redaktion. Die Felder jeder Art sind die der Abschnitte unten. Ein Export aus Camus kommt hinein, wie er ist:

* Was an einer Adresse schon liegt, bleibt und wird im Bericht genannt, damit ein Import wiederholt werden kann und nur
  nimmt, was noch fehlt; eine Site, die gerade angelegt wurde, übernimmt die Startseite des Exports statt ihrer leeren
  und seine Einstellungen statt derer, die nur das Theme wählen (Einstellungen nur für die Administration, die allein
  sie schreiben darf).
* Jede Datei durchläuft die Prüfungen eines Uploads (Typ, Inhalt, Größe, das Kontingent der Site) und behält ihre
  Metadaten, wie der Export sie hat.
* **Die Sprachen:** Eine neue Site, die keine nennt, übernimmt die des Exports, wie aus WordPress und TYPO3 (siehe
  unten). Sonst bleiben Seiten im Ordner einer Sprache, die die Site nicht hat, weg, und der Bericht nennt die Sprache:
  Füg sie der Site hinzu (**Sites**, **Bearbeiten …**) und importiere noch einmal.

Um eine Site in eine andere Installation umzuziehen: Leg die Site dort an (**Sites**, **Neue Site**, mit ihren Hosts)
und importiere dann ihren Export. **Prüfen** plant den Import zuerst, ohne etwas zu schreiben; der Bericht, die Grenzen
und das Weiterlaufen allein sind die des Imports aus WordPress (siehe unten).

* **API:** `GET /_camus/api/sites/{site}/export` (Rolle `editor`, wer die Site sieht) antwortet mit dem Archiv;
  `POST /_camus/api/sites/{site}/import/camus` (Rolle `editor`, mit dem Recht, die Startseite der Site zu schreiben)
  nimmt es als Body, mit `dry_run=true` in der Query, und antwortet mit dem Strom des Imports aus WordPress.

## Umzug von WordPress

**Importieren …** im Menü **Mehr** einer Site unter **Sites**, mit dem Export aus WordPress oder der Adresse seiner Site
(für die Administration; wer in der Redaktion die Ordner einer Site schreiben darf, importiert über die API, siehe
unten), holt den Inhalt einer Site aus WordPress in sie: ihre Beiträge, Seiten, Dateien, ihr Menü und ihre alten
Adressen. Die Site wird zuerst angelegt, mit ihrem Theme; der Import füllt sie. Er nimmt eine von zwei Quellen:

* **Die Datei eines Exports:** in WordPress unter Werkzeuge → Daten exportieren, „Alle Inhalte“ (eine Datei im Format
  WXR). Die Dateien kommen dann von ihren alten Adressen, solange die alte Site online ist. Ein **ZIP-Archiv** mit dem
  Export und dem Ordner `wp-content/uploads` der alten Site (von ihrem Server oder aus einer Sicherung) bringt sie mit,
  für eine Site, die nicht mehr online ist.
* **Eine Site, die online ist,** über ihre Adresse und ihre REST-API (gefunden über den Link, den die Site nennt, auch
  wo WordPress in einem Ordner oder ohne sprechende Adressen läuft). Ohne Anmeldung nimmt der Import, was öffentlich
  ist. Mit einem Benutzer und einem **Anwendungspasswort** (in WordPress unter Benutzer → Profil; nur über HTTPS
  gesendet und nur für diesen Import verwendet) nimmt er auch Entwürfe, die Menüs, wiederverwendbare Blöcke und den
  Inhalt so, wie er geschrieben wurde, statt wie WordPress ihn zeigt.

**Prüfen** plant den Import, ohne etwas zu holen oder zu schreiben, und sagt, was er tun würde; **Importieren** tut es,
ein Balken zeigt, wie weit er ist. Was er macht:

| WordPress | Camus |
|---|---|
| Beitrag | ein Artikel im Ordner der Beiträge (`posts`, oder dem, den der Dialog nennt), `posts/<slug>.yaml`: sein Titel, Datum und Uhrzeit, sein Autor (mit dem Namen, den WordPress zeigt), seine Kategorien und Schlagwörter als Schlagwörter, sein Textauszug als Kurzbeschreibung, sein Beitragsbild als Titelbild und sein Inhalt als Text und Inhaltselemente |
| Seite | eine Seite an der Adresse, die sie hatte: `/about/team` wird `about/team.yaml`, eine Seite mit Seiten darunter die `index.yaml` ihres Ordners |
| Anhang | eine Datei im Ordner der Medien (`media`), in den Ordnern, die sie unter `wp-content/uploads` hatte (`media/2024/05/foto.jpg`), mit Bildbeschreibung, Bildunterschrift und Titel in ihren Angaben |
| Menü | die Navigation der Site (das Menü mit den meisten Einträgen; ein Eintrag für eine Kategorie führt zur Übersicht der Beiträge) |
| Adresse | eine Weiterleitung (`type: redirect`, 301) an jeder alten Adresse eines Beitrags oder einer Seite, die sich geändert hat (`/2024/05/12/hallo/` → `/posts/hallo`), damit Links und Lesezeichen weiter funktionieren |
| Beitragsseite | die Übersicht der Beiträge (`posts/index.yaml`); eine Startseite, die noch eine Seite ohne Inhalt ist, bekommt eine Liste der neuesten Beiträge |

**Der Inhalt:** Die Blöcke von Gutenberg werden Fließtext (Absätze und Überschriften mit ihren Ankern, Listen, Zitate,
Code, Tabellen) und Inhaltselemente: Bild, Galerie, Video, Video von YouTube oder Vimeo, Button, Trenner, Spalten (auch
Medien und Text nebeneinander), Downloads (der Block „Datei“), Fragen und Antworten (der Block „Details“) und die
Artikelliste (der Block „Neueste Beiträge“); ein wiederverwendbarer Block wird in die Seite geschrieben, die ihn nutzt.
Das HTML des klassischen Editors wird an seinen Leerzeilen zu Absätzen, die Shortcodes von WordPress zu dem, was ihre
Blöcke machen würden (`[caption]`, `[gallery]`, `[embed]`, `[video]`, `[audio]`). Ein Link auf die alte Site führt zur
Seite oder Datei des Imports, ein Link auf eine Stelle, für die eine Seite keinen Anker hat (eine Fußnote des
Block-Editors), zur Seite, in ihrer eigenen Seite wird er zu seinem Text, denn die Veröffentlichung lehnt einen Link auf
einen Anker ab, den es nicht gibt; ein Bild einer anderen Site, ein eingebetteter Rahmen oder Beitrag eines sozialen
Netzwerks wird ein Link auf seine Adresse, denn Camus zeigt die Bilder, die es selbst hat, und lädt nichts von anderen,
bevor ein Besucher danach fragt.

**Die Sprache:** Eine neue Site, die keine Sprache nennt, gilt als englisch. Importiert jemand aus der Administration in
sie, übernimmt sie die Sprache der alten Site, damit ihre Seiten die richtige nennen und Datumsangaben und die Wörter
des Themes in ihr stehen; der Bericht sagt es, und **Prüfen** vorher. Aus TYPO3 und Camus übernimmt sie auch die
weiteren Sprachen. Der Import ändert nichts an den Sprachen einer Site, die welche nennt, schon Seiten hat (eine
Startseite ohne Inhalt zählt nicht) oder einen Workspace hat, und auch nichts, wenn jemand aus der Redaktion importiert:
Die Definition einer Site ändert nur die Administration. Kommen die Seiten dann in einer anderen Sprache als der ersten
der Site, sagt es der Bericht.

**Die Kommentare der Besucher** kommen aus einer Exportdatei mit: die freigegebenen Kommentare der Beiträge und Seiten,
die der Import schreibt, wo die Site Kommentare auf ihrem Typ annimmt (siehe [*Kommentare*](SITES.de.md#kommentare)),
mit ihren Namen, Zeiten und Adressen, damit ihre Verfasser sie weiter löschen können; Threads beliebiger Tiefe werden
Threads einer Ebene. Sie sind sofort sichtbar, als entschieden durch den Import, wo die Person, die importiert, die
Kommentare der Site moderiert; der Import eines anderen bringt sie als wartende Kommentare, über die die, die
moderieren, entscheiden wie über neue, und der Bericht sagt, wie viele warten. Die REST-API von WordPress nennt die
Adressen der Verfasser nicht: Über sie bleiben die Kommentare zurück.

**Was er lässt**, und sagt: Kommentare, wo die Site auf dem Typ ihrer Seite keine annimmt, und die der REST-API,
Pingbacks und Trackbacks, Beitragstypen von Plugins (Produkte eines Shops, Podcasts), die eigenen Felder von Beiträgen
und Seiten (die Box „Individuelle Felder“, Advanced Custom Fields und dergleichen: Eine Seite von Camus hat kein Feld
für sie, und der Hinweis zu jedem Beitrag nennt sie), was im Papierkorb oder hinter einem Passwort liegt, die Menüs
neben der Navigation; Entwürfe, Beiträge, die auf Prüfung warten, private und geplante, außer **Auch Entwürfe und was
auf Prüfung wartet** ist angehakt, und dann bleiben sie offline (ihr Zeitpunkt „Offline ab“ ist der des Imports), bis
jemand aus der Redaktion ihn entfernt. Shortcodes von Plugins und Page-Buildern werden entfernt, ihr Text bleibt;
Skripte und Formulare werden weggelassen (ein Formular wird als Seite vom Typ Formular neu gebaut). Eine Audiodatei wird
ein Link auf ihre Datei: Camus spielt Audio nur in den Folgen eines Podcasts. Eine **statische Startseite** (in
WordPress unter Einstellungen → Lesen) steht nicht im Export: Sie kommt als Seite an ihrer eigenen Adresse
(`/willkommen`), und die Startseite bekommt die Liste der neuesten Beiträge, solange sie leer ist. **Keine
Weiterleitung** entsteht für die Archive der Kategorien, Schlagwörter, Autoren und Daten, für die Feeds und für die
alten Adressen der Dateien (`/wp-content/uploads/…`): Was Besucher dort noch aufrufen, führt die Statistik als nicht
gefunden, und die Redaktion macht dort eine Weiterleitung daraus (siehe
[*Besucherstatistik*](SITES.de.md#besucherstatistik)).

**Der Bericht** am Ende zählt die Seiten, Weiterleitungen und Dateien und nennt je Seite, was nicht so übernommen wurde,
wie es war (ein Hinweis für jedes, mit einem Link auf die alte Adresse), was sich nicht holen ließ (eine Datei, die die
Prüfungen eines Uploads nicht besteht oder nicht erreichbar ist, zeigt keine Seite, und ein Link darauf führt zu ihrer
alten Adresse) und was schon da war. **Was an einer Adresse schon liegt, bleibt, wie es ist:** Ein Import lässt sich
nach einer Korrektur wiederholen und nimmt nur, was noch fehlt, und er überschreibt nichts, was die Redaktion gemacht
hat. Nichts geht live, bevor es veröffentlicht wird.

* **Holen:** Die Dateien kommen aus dem Archiv, sonst von ihren alten Adressen, vier zugleich, durch die Prüfungen eines
  Uploads (Typ, Größe, Kontingent; siehe [*Medien*](CONCEPTS.de.md#medien)). Gefragt werden nur Adressen im Internet,
  damit ein Export den Server nicht lesen lassen kann, was hinter seiner Firewall liegt;
  `media.import_private_addresses: true` lässt den Import auch von einer Site im Intranet oder auf demselben Rechner
  holen. Ein Foto in HEIC wird ein JPEG, wie beim Hochladen; eine Datei eines Typs, den die Installation nicht annimmt
  (`media.extensions`), nennt schon die Prüfung, sie wird nicht geholt, und ein Link darauf führt zu ihrer alten
  Adresse.
* **Grenzen:** ein Export oder ein Archiv bis zum Zehnfachen von `media.max_upload_bytes`, und ebenso viel für das, was
  die Exporte eines Archivs mit den Konfigurationen daneben zusammen entpackt ergeben; 100.000 Einträge in einem Archiv.
  Eine Seite wird aus höchstens 16 MB HTML gemacht und nimmt höchstens tausendmal Inhalt von anderswo auf (einen
  wiederverwendbaren Block, ein Element von TYPO3, das andere zeigt); von den Shortcodes von WordPress werden 100.000 in
  einem Text genommen, 32 ineinander. Der Rest bleibt weg oder so, wie er geschrieben ist, und wird im Bericht genannt.
  Ein Export von TYPO3, dessen Elemente mehr als 64 Ebenen tief gehen, wird abgelehnt.
* **Läuft allein weiter:** Den Dialog zu schließen hält einen Import nicht an; das Log sagt, was er getan hat („imported
  a site“, mit `from` WordPress).
* **API:** `POST /_camus/api/sites/{site}/import/wordpress` (Rolle `editor`, mit dem Recht, den Ordner der Beiträge zu
  schreiben; eine Datei, die das Konto im Ordner der Medien nicht schreiben darf, steht unter denen, die sich nicht
  holen ließen), mit `posts`, `media`, `drafts=true` und `dry_run=true` in der Query. Der Body ist der Export oder das
  Archiv, oder als JSON (`Content-Type: application/json`) `{"address", "user", "password"}`. Die Antwort ist ein Strom
  von JSON-Zeilen (NDJSON), solange er arbeitet (`{"step": "read", …}`, `"planned"`, `"files"`, `"pages"`), dann
  `{"report": {…}}` und `{"done": true}`, oder `{"error": …}`, wo er aufhören musste. Der Bericht nennt die Sprache der
  alten Site (`language`), mit `languages_taken` die Sprachen, die die Site von ihr übernahm, und mit `site_language`
  die erste Sprache der Site, wo die Seiten in einer anderen kommen.

## Umzug von TYPO3

**Importieren …** im Menü **Mehr** einer Site unter **Sites**, mit dem Export aus TYPO3 (für die Administration; wer in
der Redaktion die Startseite einer Site schreiben darf, importiert über die API, siehe unten), holt eine Site aus TYPO3
in sie: ihren Seitenbaum mit seinen Inhaltselementen, ihre Dateien, die Nachrichten der Extension news, ihre
Übersetzungen und ihre alten Adressen. Die Site wird zuerst angelegt, mit ihrem Theme; der Import füllt sie, und wo die
neue Site keine Sprache nennt, übernimmt sie die der alten (siehe [*Umzug von WordPress*](#umzug-von-wordpress)).

**Der Export** kommt aus dem Modul Import/Export von TYPO3 (der Systemextension `impexp`, die eventuell erst aktiviert
werden muss): im Seitenbaum über das Kontextmenü der Startseite der Site, mit allen Ebenen, allen Tabellen und den
Relationen zu allen Tabellen, im Dateiformat XML. Die Dateien kommen in den Export, oder, wo er in eine Datei auf dem
Server gespeichert wird, in einen Ordner daneben (`<name>.xml.files`). Auf der Kommandozeile von TYPO3 (1 die Nummer
der Startseite; die Datei landet in `fileadmin/user_upload/_temp_/importexport/`):

```bash
vendor/bin/typo3 impexp:export --type=xml --pid=1 --levels=999 --table=_ALL --include-related=_ALL garden
```

Der Dialog nimmt die Datei des Exports oder ein **ZIP-Archiv** mit ihr, dem Ordner ihrer Dateien und der Konfiguration
der Site (`config/sites/<site>/config.yaml`), die die Adresse der alten Site und ihre Sprachen nennt. Wo nichts sie
nennt (TYPO3 11 und älter, ein Export ohne die Konfiguration), fragt der Dialog nach der **Adresse der alten Site**, von
der die Dateien geholt werden, die der Export nicht enthält, und nach den **Sprachen** mit ihren Nummern in TYPO3 und
ihren Codes (`0:en, 1:de`). **Prüfen** plant den Import, ohne etwas zu holen oder zu schreiben; **Importieren** tut es.
Was er macht:

| TYPO3 | Camus |
|---|---|
| Seite | eine Seite an der Adresse, die sie hatte (ihr URL-Segment): `/about-us/our-beds` wird `about-us/our-beds.yaml`, eine Seite mit Seiten darunter die `index.yaml` ihres Ordners; die Wurzelseite der Site wird die Startseite und ersetzt die leere, mit der eine neue Site beginnt. Ihr Titel, ihre Beschreibung, „No index“ und ihr Stopp-Zeitpunkt kommen mit |
| Inhaltselement | Fließtext und Inhaltselemente seiner Seite, in der Reihenfolge der Hauptspalte, die anderen Spalten danach: Text, Text & Bilder, Text & Medien und Überschrift als Text mit ihren Bildern (darüber, darunter oder als zwei Spalten neben dem Text), Bilder als Bild oder Galerie, Aufzählung als Liste, Tabelle als Tabelle, Dateilinks als Downloads, Trenner als Trenner, Medien von YouTube oder Vimeo als Video, ein Menü der Unterseiten als Seitenliste, Datensatz einfügen als das, was er einfügt |
| Bootstrap Package | auch seine Elemente: Text mit Icon oder Teaser, ein Panel als Hinweis, ein Zitat, eine Listengruppe, ein Akkordeon als Fragen und Antworten, Tabs, eine Zeitleiste, Gruppen von Icons und von Karten (zwei bis vier Karten als Spalten nebeneinander) und Karussells mit ihren Texten und Bildern |
| Container | der Extensions container und gridelements: zwei bis vier Spalten als das Element Spalten |
| Nachricht (Extension news) | Artikel im Ordner der Seite, die sie auflistet (sonst `news`, oder dem, den der Dialog nennt): Titel, Datum, Autor, Teaser, Kategorien und Tags als Schlagwörter, das erste Bild als Titelbild, weitere Bilder, verknüpfte Dateien und Inhaltselemente; die Liste der Nachrichten auf jener Seite wird die Artikelliste |
| Datei | eine Datei im Ordner der Medien (`media`), in den Ordnern, die sie in ihrem Speicher hatte (`fileadmin/photos/tomatoes.jpg` wird `media/photos/tomatoes.jpg`), mit Alternativtext, Beschreibung und Titel in ihren Angaben |
| Übersetzung | eine Seite im Ordner ihrer Sprache (`de/ueber-uns.yaml`) mit `translation_of`; Nachrichten und die Navigation ebenso |
| Verweis, externe URL | eine Weiterleitung (302) auf die Seite oder Adresse, zu der sie führte |
| Weiterleitung, alte Adresse | eine Weiterleitung (301) für jede Weiterleitung des Moduls Redirects und jede alte Adresse einer Seite, die sich geändert hat |
| Seitenbaum | die Navigation der Site: die Seiten, die in Menüs stehen, mit den Titeln, die sie dort haben |

**Links:** Ein Link von TYPO3 (`t3://page`, `t3://file`, `t3://record`, auch die älteren `12`, `12#34`, `file:7` und
`record:tx_news:3`), ein Link auf die alte Site und einer auf eine Größe eines Bildes, die TYPO3 gemacht hat
(`_processed_`), führen zur Seite oder Datei des Imports; ein Link auf ein Inhaltselement (`#c34`) führt zu seiner
Überschrift oder seinem ersten Absatz, die den Anker `c34` behalten. Ein Link auf nicht Übernommenes wird zu seinem
Text.

**Was er lässt**, und sagt: versteckte Seiten, Nachrichten und Inhaltselemente, solche, deren Zeit noch nicht gekommen
oder abgelaufen war, und solche, die nur Angemeldete sahen (mit **Auch versteckte Seiten und Nachrichten** kommen Seiten
und Nachrichten mit und bleiben offline, bis jemand aus der Redaktion ihren Zeitpunkt „Offline ab“ entfernt); Ordner für
Datensätze, Abstandhalter, Mount-Points und was im Papierkorb liegt; Nachrichten, die Links sind; Weiterleitungen nach
einem Muster; Formulare (eines wird als Seite vom Typ Formular neu gebaut), die Anmeldung (Camus hat eigene
[Besucherkonten](SITES.de.md#besucherkonten)), die Suche (leg eine Suchseite an), andere Plugins und die Menüs, die
Camus auf andere Weise macht (eine Sitemap, Abschnitte, Kategorien). **Übersetzungen in einer Sprache, die die Site
nicht hat,** bleiben weg, und der Bericht nennt die Sprache: Füg sie den Sprachen der Site hinzu (**Sites**,
**Bearbeiten …**) und importiere dann noch einmal.

Der Bericht, die Prüfungen der Dateien, die Grenzen, was bleibt, wie es ist, und das Weiterlaufen sind die des Imports
aus WordPress (siehe oben).

* **API:** `POST /_camus/api/sites/{site}/import/typo3` (Rolle `editor`, mit dem Recht, die Startseite der Site zu
  schreiben), mit `news`, `media`, `address`, `languages` (`0:en,1:de`), `hidden=true` und `dry_run=true` in der Query.
  Der Body ist der Export oder das Archiv; die Antwort ist der Strom des Imports aus WordPress, dessen Bericht auch
  `languages` und `languages_missing` nennt.

## Direkt in der Seite bearbeiten

Auf dem **Redaktionsserver** ist jede Seite für angemeldete Redakteure (Rolle `editor`) **in ihrer echten Ansicht
bearbeitbar**: unter ihrer normalen Adresse (`/posts/mein-beitrag`), im Look des Themes, ohne Schalter, ohne
Redaktions-UI und ohne Umleitung. Ein Klick in Überschrift, Teaser oder Text genügt; eine Leiste unten, im
Material-Design-3-Look des Redaktions-UI, zeigt den Stand, speichert (Strg+S) und veröffentlicht; in schmaleren Fenstern
bilden ihre Knöpfe eine zweite Zeile. Links innerhalb der Seite führen ganz normal zu den nächsten Seiten, die ebenfalls
bearbeitbar sind. Wer nur lesen darf, sieht die Seite unverändert; live gibt es nichts davon.

* **Ohne Bearbeiten ansehen:** „Ansicht ohne Bearbeiten“, das Auge in der Leiste, blendet alles aus (die Seite ist dann,
  bis auf eine eingebundene Datei, byte-identisch mit der Live-Seite; mit einem Entwurf zeigt sie den Entwurf, siehe
  unten). Ein kleiner „Bearbeiten“-Knopf unten rechts schaltet zurück. Das merkt sich das Cookie `camus_edit=0` (30
  Tage); Standard ist „an“. Technisch: `/_camus/edit?mode=on|off&to=<pfad>`.
* **Geräte:** Der Umschalter Desktop | Tablet | Smartphone (Symbole, in der Leiste und neben dem „Bearbeiten“-Knopf;
  nicht unter 40rem, auf dem Handy) zeigt die Seite in einem Rahmen in der Größe eines Tablets (768 × 1024) oder eines
  Smartphones (390 × 844) über der Seite, soweit das Fenster Platz hat; das Theme legt sie also für diese Breite an.
  Getippter Text geht zuerst in den Entwurf; der Rahmen öffnet die Seite an derselben Stelle, und sie wird darin
  bearbeitet wie im Fenster (der Rahmen heißt `camus-device`; die Vorschau der Redaktionsoberfläche bleibt eine Seite
  ohne Editor). Ihre Leiste, oder ihr „Bearbeiten“-Knopf, steht unter dem Rahmen, außerhalb der Seite, mit dem
  Umschalter und der Größe darin. Der Editor der Seite darum schweigt solange (kein Herzschlag, siehe unten), und Links
  in die Redaktionsoberfläche verlassen den Rahmen. „Desktop“ oder Escape bringt das im Rahmen Getippte in den Entwurf
  und lädt die Seite, die der Rahmen zeigt, im ganzen Fenster: mit ihren Änderungen, in dem Modus, in dem der Rahmen war
  (Bearbeiten oder Ansicht), an der Stelle, die er zeigte.
* **Veröffentlichen:** Ein Chip in der Leiste sagt, ob die Seite live ist, wie sie gespeichert ist (`GET
  /_camus/api/changes?path=…`, mit den Worten des Formular-Editors), und „Veröffentlichen …“ (für alle, die das nicht
  dürfen, oder wo die Regeln eine Freigabe verlangen, „Zur Freigabe einreichen …“) speichert den Entwurf und
  veröffentlicht diese Seite mit den Bildern und Dateien, die sie zeigt (`with_files`), im Dialog des UI: die Prüfung,
  die Notiz, der Zeitpunkt. Muss das Speichern erst fragen, weil jemand anderes die Seite inzwischen gespeichert hat,
  wird nichts veröffentlicht. Alle eigenen Änderungen veröffentlicht man aus dem Formular-Editor oder unter
  „Änderungen“.
* **Die Dialoge des UI über der Seite** (Veröffentlichen, ein Vorschau-Link, ein Kommentar, der KI-Dienst): Die Seite
  öffnet das UI in einem Rahmen, so groß wie das Fenster, und sagt ihm als Eigenschaft des Elements des Rahmens, was sie
  möchte; an die kommt nur eine Seite desselben Ursprungs. Das UI zeichnet dort nichts als diesen Dialog
  (`js/page-dialog.js`, `inline/ui-dialog.js`). So gibt es einen solchen Dialog, mit einem Satz Regeln. Ein Link darin
  öffnet seine Ansicht des UI im Fenster.
* **Das Menü „Mehr“** hat „Im Formular öffnen“, „Seiteneinstellungen …“, „Vorschau-Link …“, „Verlauf“, „Kommentare“,
  „Barrierefreiheit“ und „Entwurf verwerfen“; was die Prüfung der Barrierefreiheit gefunden hat, steht als Zahl auch an
  seinem Knopf. In Fenstern von etwa 77 bis 89rem und unter 49rem, wo der Umschalter Entwurf | Gespeichert (siehe unten)
  keinen Platz hat, bietet es stattdessen die gespeicherte Seite an.
* **Die Seiteneinstellungen** (`inline/settings.js`) sind die Felder der Metadaten des Typs (`meta` in seiner
  Definition, sonst die gemeinsamen), für die die Seite keine Markierung hat oder die sie versteckt: in einem kleinen
  Formular, mit den Eingaben, Regeln und Bedingungen der anderen, und als ein Schritt in den Entwurf. Eine Übersetzung
  hat ihre eigenen; was sie mit ihrem Original teilt, ist genannt, mit einem Link dorthin. Felder, die einen eigenen
  Editor brauchen (`blocks`, `list`, `elements`, `date-notes`, `referring`), sind genannt und werden im Formular
  geändert, ebenso, wer die Seite sehen darf, und die Kanäle, an die sie geht. Ein Typ ohne Metadaten
  (`inherit_meta: false`) hat den Eintrag im Menü nicht.
* **Die Kommentare in der Seite** (`inline/comments.js`) sind die offenen des Formulars (siehe *Aufgaben*): Ihre Wörter
  sind als Hervorhebung des Browsers markiert (`::highlight(camus-comment)`, ohne ein Element im Text), und eine
  Sprechblase am Rand des Felds öffnet jeden im Dialog der Oberfläche. Ein neuer steht an den gewählten Wörtern oder am
  ganzen Feld: aus der Leiste eines Textes (`inline/texttools.js`), aus dem Kopf eines kleinen Formulars oder mit
  Strg+Alt+M. Was getippt ist, geht zuerst in den Entwurf, dort sucht der Server die Wörter. Gelesen werden sie beim
  Laden der Seite, nach einer Änderung des Entwurfs und wenn das Fenster wieder nach vorn kommt. „Kommentare“ im Menü
  listet alle auf; verschoben wird einer im Formular.
* **Der KI-Dienst in der Seite** (`inline/write.js`, wo die Site ihn zum Schreiben nutzt, `ai: [write]`): Das
  Funkel-Symbol in der Leiste eines Textes hat das Menü des Formulars (siehe [*KI-Unterstützung*](AI.de.md)), dessen
  Dialoge sich über der Seite öffnen. In einem Fließtext gilt es für den Block, in dem man ist; er geht in der
  Block-Syntax an den Dienst und behält seine Sprungmarke und seinen Stil. Was getippt ist, geht zuerst in den Entwurf
  und ein übernommener Vorschlag danach, sodass „Rückgängig“ nur den Vorschlag zurücknimmt.
* **Entwurf:** Keine Änderung in der Seite ändert die Seite selbst, sondern den **Entwurf** des Redakteurs: eine Kopie
  je Benutzer und Seite in einem eigenen Speicher: `drafts` in der Konfiguration (Standard
  `{driver: fs, dir: ./content/drafts}`), eingerichtet wie ein Mount (`fs`, `mem`, `sql`), aber nicht ins virtuelle
  Dateisystem eingehängt; Veröffentlichen, Checkout, die Übersicht der Änderungen und die Ressourcen-API sehen also
  keinen Entwurf. Liegt der Speicher in (oder um) einem Mount oder in `publish.dir`, startet der Server nicht. Getippter
  Text landet kurz nach dem letzten Tastendruck im Entwurf, sofort, wenn der Fokus das Feld verlässt, man einem Link
  folgt oder die Ansicht wechselt; ein Element einfügen, verschieben, löschen, seine Einstellungen und die Werte landen
  gleich dort. Beim Bearbeiten zeigt die Seite den Entwurf, die Leiste sagt „Entwurf, noch nicht gespeichert“,
  **Speichern** macht den Entwurf zur Seite, **Entwurf verwerfen** wirft ihn (nach Rückfrage) weg: Es geht nichts
  verloren, und nichts wird ungefragt gespeichert. Eine Änderung, die rückgängig gemacht wird, beendet den Entwurf (er
  würde nichts ändern). **Rückgängig** und **Wiederholen** (zwei Knöpfe in der Leiste und im Kopf des Formular-Editors;
  Strg+Z, Strg+Umschalt+Z oder Strg+Y, auf dem Mac ⌘Z und ⇧⌘Z) gehen die Änderungen des Entwurfs einzeln zurück und
  wieder vor: Jede Änderung ist ein Schritt (der Text, getippt bis zu einer Pause, ein Element eingefügt, verschoben
  oder gelöscht, seine Einstellungen, ein Wert, eine Änderung im Formular). Der Server hält die Schritte neben dem
  Entwurf, die letzten 100 und davon nicht mehr als 4 MB Text, sie gelten also über ein Neuladen hinweg und zwischen
  Seite und Formular; die erste Änderung rückgängig zu machen beendet den Entwurf, sie zu wiederholen legt ihn neu an,
  eine neue Änderung nach einem Rückgängig verwirft, was rückgängig gemacht war, und Speichern oder Verwerfen des
  Entwurfs beendet die Schritte. In der Seite macht Strg+Z auch in ihren Feldern einen Schritt rückgängig (die Seite
  zeigt dann den Entwurf neu, an derselben Stelle); im Formular tut Fließtext dasselbe (er ist der Blockeditor der
  Seite), ein Eingabefeld und das YAML behalten das eigene Rückgängig des Browsers fürs Tippen, und Strg+Z macht
  außerhalb davon einen Schritt rückgängig. Der **Formular-Editor** arbeitet am selben Entwurf (siehe
  „Redaktionsoberfläche“), eine Seite lässt sich also in beiden zugleich bearbeiten. Der Umschalter **Entwurf |
  Gespeichert** zeigt die gespeicherte Seite neben dem Entwurf, zum Vergleichen (`?camus-draft=off`; dort ist nichts
  bearbeitbar). „Ansicht ohne Bearbeiten“ zeigt ebenfalls den Entwurf, ohne Bearbeitungsmöglichkeiten, und hat neben
  ihrem „Bearbeiten“-Knopf (der immer den Entwurf öffnet) denselben Umschalter. Seine Entwürfe anderer Seiten sieht der
  Redakteur ebenfalls, wo die Seite sie zeigt (die Navigation, die Teaser einer Liste), ebenso die Vorschau des
  Formular-Editors (`?camus-draft=on`); Theme und Einstellungen der Site kommen immer aus dem gespeicherten Stand.
  Niemand sonst sieht einen Entwurf: keine anderen Redakteure, nicht die Übersicht der Änderungen, nicht das
  Veröffentlichen. Hat jemand die Seite gespeichert, seit der Entwurf begann, sagen das die Leiste und der
  Formular-Editor, und Speichern fragt: **Zusammenführen …** führt den Entwurf mit dem zusammen, was seit seinem Beginn
  gespeichert wurde (was nur die gespeicherte Seite geändert hat, kommt hinzu, ein Text, den beide in verschiedenen
  Zeilen geändert haben, wird Zeile für Zeile zusammengesetzt, und für jedes Feld und jede Passage eines Texts, die
  beide geändert haben, wählt der Redakteur eine Fassung; in der Seite führt es sofort zusammen, wo nichts zu wählen
  ist, sonst führt es zum Formular-Editor), **Entwurf trotzdem speichern** ersetzt die ganze Seite. Wer einem Link weg
  von einer Seite mit Entwurf folgt, wird gefragt, ob er den Entwurf behält oder verwirft (oder bleibt), wie beim
  Verlassen des Formular-Editors, es sei denn, er behält Entwürfe immer (Benutzereinstellungen); die Ansicht „Entwürfe“
  listet sie alle. Löschen einer Seite oder eines Ordners verwirft die Entwürfe aller Benutzer daran, Verschieben nimmt
  sie mit (ein Entwurf, dessen Seite das Verschieben umgeschrieben hat, weil sich Verweise darin änderten, gilt als
  hinter der Seite); Entwürfe von Seiten, die anders verschwunden sind (ein Checkout, das Dateisystem), sind unter
  „Entwürfe“ so markiert und werden beim Serverstart entfernt. `GET /_camus/api/drafts` listet die Entwürfe des
  Benutzers (`path`, `site`, `title`, `type`, `url`, `updated`, `version`, `stale`, `gone`). API:
  `PATCH /_camus/api/models/{pfad}`, `PUT /_camus/api/models/{pfad}` (die ganze Seite, `yaml` oder `data`; `data` wird
  in die Seite geschrieben, wie sie ist, nur was sich geändert hat, und `"rewritten": true` sagt, wann die Seite neu
  geschrieben werden musste) und `POST /_camus/api/elements` mit `"draft": true` ändern den Entwurf (die erste Änderung
  legt ihn an; die Antwort sagt mit `"draft"`, ob es jetzt einen gibt; bei `data`, das weder Kommentare noch eine
  Schreibweise kennt, gilt ein Entwurf, der dasselbe sagt wie die Seite, als rückgängig gemacht),
  `GET /_camus/api/models/{pfad}?draft=1` liefert ihn (`"draft": true`, `"stale": true`, wenn die Seite gespeichert
  wurde, seit er begann, `undo` und `redo` die Zahl der Schritte; ohne den Parameter sagt `"has_draft": true`, dass es
  einen gibt), `POST /_camus/api/drafts/undo` und `POST /_camus/api/drafts/redo` (`{"path", "version"}`: die Antwort hat
  `version`, `draft` und die übrigen Schritte, `undo` und `redo`; `409` mit `"nothing": true`, wenn es nichts rückgängig
  zu machen oder zu wiederholen gibt, sonst ein Konflikt wie bei einer Änderung des Entwurfs, `"conflict"` `draft` oder
  `changed`), `POST /_camus/api/drafts/save` (`{"path", "version", "force"}`; `409` mit `"conflict"` `changed`, `gone`
  oder `draft`), `GET /_camus/api/drafts/merge?path=` (das Zusammenführen des Entwurfs, der Seite, wie sie bei seinem
  Beginn war, und der Seite jetzt, vorgeschlagen wie bei einem Konflikt eines Workspace: `conflicts`, `taken`,
  `combined`, `state` und `base_known`, false für einen Entwurf, der nicht weiß, wie die Seite bei seinem Beginn war, wo
  jedes Feld, das beide verschieden halten, eine Wahl ist; `409` `no_conflict`, wenn niemand die Seite seither
  gespeichert hat), `POST /_camus/api/drafts/merge` (`{"path", "state", "choices"}`: speichert das Zusammengeführte in
  die Seite und verwirft den Entwurf; `409` `merge_stale`, wenn sich Entwurf oder Seite seit dem Vorschlag geändert
  haben, `422` `merge_choices`, solange eine Wahl fehlt) und `POST /_camus/api/drafts/discard` (`{"path"}`).
* **Wer noch an der Seite arbeitet:** Nichts wird gesperrt, aber ein offener Editor (der Formular-Editor und die Leiste
  in der Seite) sagt dem Redaktionsserver alle 15 Sekunden, dass er offen ist und ob er Änderungen hält. Der Kopf des
  Formular-Editors nennt, wer die Seite sonst noch offen hat, wer sie gerade ändert und wer einen Entwurf davon hat,
  während er weg ist („Anna hat ungespeicherte Änderungen an dieser Seite vom …“); die Leiste in der Seite nennt den
  Ersten davon. Speichert jemand die Seite inzwischen, zeigt ein Editor ohne Änderungen sie so, wie sie jetzt
  gespeichert ist, und sagt, wer sie gespeichert hat (die Seite in ihrer echten Ansicht lädt neu, an derselben Stelle);
  einer mit Änderungen behält sie, sein Entwurf gilt als hinter der Seite, und ein Hinweis sagt, wer gespeichert hat,
  mit **Was hat sich geändert?** (die fremden Änderungen, Feld für Feld oder Zeile für Zeile, von der Seite, wie die
  Änderungen hier begannen, bis zur Seite jetzt) und **Zusammenführen …**. Auch die Rückfragen beim Speichern nennen,
  wer die Seite gespeichert oder gelöscht hat, und zeigen, was sich geändert hat. Wer gespeichert hat, kommt aus dem
  Journal (siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)): Eine Änderung an Camus vorbei nennt
  niemanden. `GET /_camus/api/presence/{pfad}?window=&version=&changing=1` ist der Herzschlag (`window`: der Editor, vom
  UI ausgedacht; `version`: die Version der Seite, an der er arbeitet, oder des Entwurfs des Benutzers, dessen Beginn
  dann zählt; mit `&drafts=1` nennt die Antwort auch die Entwürfe der anderen, was jeden Entwurf liest, darum fragt das
  UI nur ab und zu danach):
  `{"every", "others": [{"user", "name", "open", "changing", "since", "draft"}], "elsewhere", "version", "gone", "behind", "by": {"user", "name", "at", "you"}}`;
  `&leave=1` beendet ihn. Er ist ein `GET`, obwohl er etwas vermerkt: Was er vermerkt, liegt im Speicher und ändert
  keinen Inhalt, darum hört das Audit, das von jeder schreibenden Anfrage hört, nicht alle 15 Sekunden von einem
  Herzschlag; wie eine schreibende Anfrage kommt er nur vom eigenen Origin des UI. Ein Editor, von dem 90 Sekunden
  nichts kam, gilt als geschlossen. Der Redaktionsserver, der das UI bedient, ist jeweils einer (siehe
  [*Active/Passive*](OPERATIONS.de.md#activepassive)); nach einem Wechsel sind die Editoren mit ihrem nächsten
  Herzschlag wieder bekannt. Ein `409` beim Speichern (`changed`, `gone`, `deleted`) trägt `by`, bei `changed` die
  Seite, wie sie jetzt ist (`yaml`; beim Speichern eines Entwurfs auch `origin`, die Seite bei seinem Beginn), und
  `GET /_camus/api/models/{pfad}?draft=1` liefert `origin` ebenfalls.
* **Überschrieben:** Wer Änderungen gemacht hat, über die jemand anderes gespeichert hat, ohne sie gesehen zu haben,
  erfährt davon. Das ist ein Entwurf, der trotzdem gespeichert wird, obwohl die Seite seit seinem Beginn gespeichert
  wurde, ein Entwurf, der mit **Meine Fassung behalten** über einer Version begann, die der Editor nicht gesehen hatte,
  und ein Zusammenführen, das bei einem Feld, das beide geändert haben, die andere Fassung behielt. Der Server
  vergleicht die Seite, von der die gespeicherte Fassung ausging, die Seite, die sie ersetzt, und die Seite, wie sie
  gespeichert wird (`yamlmerge.Lost`): Es zählen nur Felder, deren Änderung wirklich weg ist (ein Text, den beide in
  verschiedenen Zeilen geändert haben und der mit beiden Zeilen zusammengeführt wurde, behält sie), und niemand erfährt
  etwas, wo das Speichern alles behält. Wer die Änderungen gemacht hat, kommt aus dem Journal (die Speicherungen
  zwischen beiden Seiten; wo diese Kette abreißt, nur wer zuletzt gespeichert hat). Sie sehen es im Editor der Seite
  (ein Hinweis über dem Formular, ein Chip in der Leiste in der Seite) und in der Karte **Deine Änderungen
  überschrieben** auf dem Dashboard, mit dem, was verloren ist, und, wo der Verlauf ihre Fassung behält (siehe *Verlauf
  einer Seite*), **Mit deiner Fassung vergleichen**, bis sie auf **OK** klicken; auch per E-Mail, wo sie das anlassen
  (die Art `overwritten`, siehe [*E-Mails an die Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)). Die Rückfrage vor
  dem Überschreiben sagt, dass die andere Person davon erfährt. Die Hinweise liegen in den Benutzereinstellungen
  (höchstens 50 je Person, keiner älter als 30 Tage). `GET /_camus/api/notices` listet sie, den neuesten zuerst
  (`[{"id", "kind": "overwritten", "at", "by", "by_name", "path", "workspace", "title", "site", "fields": [{"path", "field"}], "merged", "state"}]`,
  `state` ist das SHA-256 der überschriebenen Fassung, für `#/history/<pfad>?with=<state>`),
  `POST /_camus/api/notices/dismiss` (`{"ids"}`) beendet sie, und der Herzschlag trägt die seiner Seite (`notices`). Wer
  in einen Entwurf schreibt, der über einer nicht gesehenen Version beginnt, schickt mit, wovon die Änderungen
  ausgingen: `origin` (die Seite, `PUT /_camus/api/models/{pfad}`) oder `was` (die Werte der Felder von `set` davor,
  `PATCH`).
* **Aus dem Redaktions-UI:** Im Seiten-Editor („In der Seite bearbeiten“) und in der Inhaltsliste („In Seite“) öffnet
  `/_camus/open/<site>/<pfad>` die Seite in ihrer echten Ansicht. Die Vorschau im UI selbst ist eine reine Vorschau
  (`?camus-view=plain`, ohne Leiste) der Entwürfe des Redakteurs (`&camus-draft=on`). Für das Formular einer Seite trägt
  sie außerdem die Markierungen der Felder und Content-Elemente (`&camus-marks=on`, `data-camus-field` und
  `data-camus-element` mit ihren Pfaden, sonst nichts vom Editor; nie gecacht): Über sie folgt die Vorschau dem Formular
  beim Scrollen (zwischen zwei Stellen, die beide zeigen, im Gleichschritt), und ein Klick in die Vorschau führt zur
  Stelle im Formular (`js/formpreview.js`).
* **Mehrere Sites:** Welche Site unter einer Adresse erscheint, bestimmt der Host; hat der Redaktionsserver keine
  Zuordnung dafür, merkt sich das Cookie `camus_site` die zuletzt geöffnete.

| Feldart | Bearbeiten |
|---|---|
| `text` | Überschriften, Teaser: ein Klick, tippen. Enter beendet die Zeile. |
| `plain` | Mehrzeiliger Text ohne Auszeichnung (z. B. der Fließtext des eingebauten Themes). |
| `blocks` | **Blockeditor** (siehe unten) für Texte, die das Theme mit `blocks` und `inline` ausgibt; das Formular hat denselben. |
| `image` | Ein Klick öffnet ein **kleines Formular mit dem Bild und seiner Beschreibung**, wo der Typ ein Feld dafür hat (`<feld>_alt` neben `<feld>`, oder `alt` neben `image`): das Bild groß, ein Knopf zur **Medienauswahl in der Seite** (Bilder der Site mit Vorschau, Suche, als Liste oder nach Ordnern, Hochladen) und darunter die Beschreibung. Ist ein anderes Bild gewählt, fragt das Formular, ob die Beschreibung noch passt; „Übernehmen“ legt beides in einem Schritt in den Entwurf, und die Seite lädt neu. Unter der Beschreibung steht, womit sich das Bild beschreiben lässt: die Beschreibung, die die Medien in der Sprache der Seite haben, zum Übernehmen; auf einer Seite in einer anderen Sprache die ihres Originals, sonst die der Medien in deren Hauptsprache, zum Übersetzen durch den KI-Dienst; und ein Vorschlag des KI-Dienstes (wo die Site, für Bilder der Bibliothek die Bibliothek, ihn dafür nutzt, siehe [AI.de.md](AI.de.md)). Jeder Text kommt in das Eingabefeld, nie von selbst in den Entwurf. Eine leere Stelle fragt zuerst nach dem Bild; eine Bilddatei, die auf die Stelle gezogen wird, wird hochgeladen und steht im Formular. Ein Bild ohne ein solches Feld (eine Karte, eine Bühne) wird sofort in der Medienauswahl gewählt und erscheint an Ort und Stelle. Eine Übersetzung zeigt das Bild ihres Originals: Dort markiert `Env.Field` die Stelle mit der Beschreibung, die die Übersetzung selbst hat (`image-alt`), und ein Klick ändert nur diese. |
| `select`, `date`, `datetime`, `url` | Werte, die die Seite anders zeigt, als sie gespeichert sind („Teilzeit“ für `part-time`, „30. November 2026“ für `2026-11-30`, ein Button für einen Link): Ein Klick öffnet ein **kleines Formular** mit der Eingabe des Feldes aus seiner Definition (die Optionen mit ihren Bezeichnungen, ein Datum, ein Datum mit Uhrzeit und „ganztägig“, ein Link). Das Ende einer Veranstaltung (`not_before: start`) steht im selben Formular wie ihr Beginn. „Übernehmen“ legt den Wert zusammen mit dem getippten Text in den Entwurf, und die Seite lädt neu und zeigt ihn so, wie das Theme ihn darstellt; ein geleertes optionales Feld entfällt, wie im Formular. |
| `value` | Der Wert eines Feldes einer anderen Art, wie auch immer die Seite ihn zeigt: ein mehrzeiliger Text mit einem Eintrag pro Zeile als Liste, Schlagwörter als kleine Schilder oder in einem Satz, ein Text mitten in einem Satz („gilt für …“), eine Zahl („Folge 3“), ein Ja oder Nein, eine Uhrzeit, eine E-Mail-Adresse, eine Telefonnummer, eine Farbe, die Optionen einer Auswahl von mehreren. Ein Klick öffnet das **kleine Formular** mit der Eingabe des Feldes aus seiner Definition (ein Textfeld bei mehrzeiligem Text, eine Zeile bei Schlagwörtern, durch Kommas getrennt, mit den Schlagwörtern der Site als Vorschlägen wie im Formular, ein Zahlenfeld bei einer Zahl, ein Häkchen bei Ja oder Nein, die Eingaben ihrer Art für eine Uhrzeit, eine Adresse und eine Nummer, der Code einer Farbe mit einem Farbwähler, ein Kästchen zum Ankreuzen je Option); „Übernehmen“ legt ihn in den Entwurf, und die Seite lädt neu und zeigt ihn. |
| `references` | Eine Verweisliste (ein Feld `references`), wie auch immer die Seite sie zeigt (Aurora: die Karten unter einem Artikel), bearbeitet **wie die Inhaltselemente**: Jeder Eintrag, den das Theme markiert (`Env.ListItem`), bekommt die Werkzeugleiste eines Elements (ein Griff zum Ziehen an eine andere Stelle der Liste oder, angeklickt, zum Verschieben mit den Pfeiltasten; weiter nach vorn, weiter nach hinten, entfernen), und am Ende der Liste wählt „Seite hinzufügen“ eine der Seiten der Site (nur die der Typen, die das Feld nennt, `types`), „Datei hinzufügen“ eine Datei der Site oder der Bibliothek, so wie das Feld es zulässt (`only`), bis es so viele sind, wie es erlaubt (`max`). Jede Änderung geht sofort in den Entwurf, und die Seite lädt neu. Ein Eintrag, der ins Leere führt, zeigt an seiner Stelle, was fehlt. „Liste bearbeiten“ öffnet die ganze Liste im **kleinen Formular** der Werte, jede Seite mit ihrem Titel und jede Datei mit ihrem Namen, um mehreres auf einmal zu ändern. Die Karten führen beim Bearbeiten nicht weg. |
| `list` | Eine Liste von Einträgen (ein Feld `list`), wie auch immer die Seite sie zeigt (das eingebaute Template: Karten, oder eine Tabelle, wo die Einträge nur kurze Werte haben), ebenfalls **wie die Inhaltselemente** bearbeitet: Jeder Eintrag, den das Theme markiert (`Env.ListItem`), bekommt die Werkzeugleiste eines Elements (der Griff, früher, später, alle seine Felder in einem kleinen Formular ändern, nach einer Rückfrage löschen), und am Ende der Liste öffnet „Eintrag hinzufügen“ dasselbe Formular für einen neuen, bis es so viele sind, wie das Feld erlaubt (`max`). Die Werte eines Eintrags sind eigene Felder (`fields.members.2.role`), an Ort und Stelle getippt oder im kleinen Formular der Werte gewählt. Jede Änderung geht sofort in den Entwurf, und die Seite lädt neu; einen neuen Eintrag gibt der Server seine ID. In einer Übersetzung sind nur die Texte der Einträge markiert, an ihren Stellen in der Übersetzung, nach den IDs der Einträge. |

**Blockeditor** (Bedienung wie bei Editor.js, aber ohne Abhängigkeit und ohne HTML im Inhalt): Absatz, Überschrift
(`##`), Unterüberschrift (`###`), Zitat (`>`), Liste (`-`), nummerierte Liste (`1.`), Tabelle (`|`, siehe *Tabellen im
Text* unten). *Enter* teilt den Block, am Anfang eines Absatzes wandeln `## `, `### `, `> `, `- ` und `1. ` (jede Zahl:
die Liste beginnt mit ihr) ihn um, sobald sie getippt sind, die Leiste über dem Block wandelt um, verschiebt (↑ ↓) und
löscht, *Rücktaste* am Anfang verbindet mit dem Vorgänger, „Block hinzufügen“ am Ende des Textes hängt einen der Art an,
die in seinem Menü gewählt wird. *Umschalt+Enter* bricht die Zeile in einem Absatz oder Zitat um; im Text endet die
Zeile auf `\` (wie bei CommonMark), die Seite zeigt `<br>`. **Listen in Listen:** *Tab* rückt einen Punkt in die Liste
des Punkts davor, *Umschalt+Tab* wieder heraus (mit den Punkten darin), ebenso die beiden Einzug-Knöpfe der Leiste; im
Text ist ein Punkt in einem anderen so weit eingerückt, wie dessen Text beginnt (`- `: zwei Leerzeichen, `1. `: drei),
höchstens fünf Ebenen. *Enter* in einem leeren Punkt rückt ihn eine Ebene heraus, auf der äußeren beendet es die Liste;
*Rücktaste* am Anfang eines Punkts rückt ihn eine Ebene heraus, der erste Punkt einer Liste wird ein Absatz. Die Knöpfe
der beiden Listenarten ändern die Liste, in der die Einfügemarke steht; in der Seite gibt die Template-Funktion `list`
eine Liste mit den Listen in ihren Punkten aus (`<ol start="3">` für eine, die mit 3 beginnt). Der Inhalt bleibt Text
mit der bekannten Syntax; ein Absatz, der selbst mit `## `, `### `, `> `, `- ` oder `1. ` beginnen soll, wird mit `\`
geschützt (`\## kein Titel`; der Editor erledigt das selbst, `blocks` entfernt ihn wieder). **Auszeichnungen im Text**
(fett, kursiv, durchgestrichen, hervorgehoben, Code, hochgestellt, tiefgestellt) bleiben ebenfalls Text, in einer
Schreibweise wie bei Markdown: `**fett**`, `_kursiv_` (oder `*kursiv*`), `~~durchgestrichen~~`, `==hervorgehoben==`,
`` `Code` ``, `m^2^`, `H~2~O`; die Template-Funktion `inline` zeigt sie als `<strong>`, `<em>`, `<s>`, `<mark>`,
`<code>`, `<sup>` und `<sub>`. Die Leiste über dem Block hat für jede einen Knopf, dazu gibt es Tasten (Strg/⌘ + B, I,
E, Strg/⌘ + Umschalt + X und H, Strg/⌘ + . für hochgestellt und Strg/⌘ + , für tiefgestellt): Eine Auswahl bekommt die
Auszeichnung oder verliert sie, wenn sie sie schon ganz hat; eine Auswahl, die in einem Wort beginnt oder endet, und
eine Einfügemarke in einem Wort nehmen das ganze Wort (wie in einer Textverarbeitung); an einer Einfügemarke anderswo
gilt die Auszeichnung für das, was dort als Nächstes getippt wird. Beim Teilen, Verbinden und Umwandeln von Blöcken
bleiben die Auszeichnungen erhalten, und eingefügter Text in der Schreibweise behält sie. Eine Auszeichnung beginnt nur
vor einem Wort und endet nur nach einem, nie mitten im Wort: `Künstler*innen`, `snake_case`, ``Käpt`n``, `a == b` und
`5 * 3` bleiben, wie sie sind, und ein Backslash macht ein Zeichen der Schreibweise zu Text (`\*`; das erledigt der
Editor selbst). Deshalb kann eine Auszeichnung nicht einen Teil eines Wortes umfassen: Der Editor gibt ihr das ganze
Wort und zeigt das, sobald der Text verlassen wird. Hoch- und tiefgestellt sind die Ausnahme: Sie zeichnen aus, was
ausgewählt ist, auch einen Teil eines Wortes (`m^2^`, `CO~2~`, `1^st^`), enthalten kein Leerzeichen (eine Auswahl
mehrerer Wörter bekommt sie um jedes Wort) und schließen einander aus; `~~` ist immer durchgestrichen, und `x^2 + y^2`
bleibt Text. Kursiv schreibt der Editor mit `_`, damit zwei Auszeichnungen nebeneinander nie dasselbe Zeichen teilen
(`**fett**_kursiv_` kann nur eines bedeuten). **Einfügen:** Text in der Blocksyntax wird zu Blöcken, mit seinen
Auszeichnungen; was eine Textverarbeitung (Word, LibreOffice), Google Docs oder eine Webseite als HTML in die
Zwischenablage legt, kommt als die Blöcke und Auszeichnungen, die die Syntax dafür hat: Überschriften, Absätze, Zitate,
Zeilenumbrüche, Listen in Listen (auch die Listenabsätze von Word und die Ebenen von Google Docs), Tabellen, fett,
kursiv, durchgestrichen, hervorgehoben, Code, hoch- und tiefgestellt und Links auf Web- und E-Mail-Adressen und
Telefonnummern; alles andere wird schlichter Text (Farben, Schriften, Unterstreichung; eine Tabelle mit einer Spalte ein
Absatz je Zeile), Bilder und Skripte bleiben weg, und nichts vom HTML bleibt im Inhalt. HTML, das nicht mehr sagt als
sein Text (etwa aus einem Code-Editor), wird als sein Text eingefügt, in der Blocksyntax. Eine Liste, eingefügt in einen
Punkt, schließt sich dieser Liste an. **Im Formular** ist ein Fließtextfeld derselbe Blockeditor, in einem eigenen
Kasten: dieselben Blöcke, dieselbe Leiste, dieselben Tasten und dasselbe Einfügen, alles Folgende wie in der Seite; das
Feld hält seinen Text in der Blocksyntax, die der YAML-Reiter zeigt, und wird er dort gesetzt, zeichnet es die Blöcke
neu.

### Links und Sprungmarken im Text

Ein Link hat einen eigenen Text: `[Tickets](https://…)`, `{target=_blank}` direkt dahinter öffnet ihn in einem neuen Tab
(`target="_blank" rel="noopener"`). Er führt zu einer Webadresse, `mailto:…`, `tel:…`, einer Seite oder Datei der Site
(`ref:/seite`, auch `ref:/seite#name`; `ref:/media/flyer.pdf`), einer Datei der Bibliothek (`lib:/media/satzung.pdf`,
siehe [*Die Bibliothek*](CONCEPTS.de.md#die-bibliothek)) oder einer Sprungmarke auf der Seite selbst (`#name`); alles
andere bleibt Text. `{#name}` am Ende eines Absatzes, einer Überschrift oder eines Zitats ist eine Sprungmarke: Der
Block bekommt die id `name`. Ein Verweis wird beim Darstellen der Seite zur Adresse der Seite (in der Vorschau mit ihrem
Präfix, im Audit-Modus mit dem Release); ein Link auf eine Seite, die es nicht mehr gibt, behält nur seinen Text. Die
Linkprüfung kennt diese Links: Das Veröffentlichen wartet bei einem Link auf eine fehlende Seite oder Sprungmarke
(`#name` auf der Seite selbst, `ref:/seite#name` anderswo), eine Seite, auf die Fließtext verlinkt, lässt sich nicht
löschen, und Verschieben passt die Links an. In der Seite macht „Link“ (Strg/⌘ + K) in der Leiste eines Blocks die
Auswahl zum Link, ohne Auswahl einen eigenen Text; der Dialog schlägt die Seiten der Site und die Sprungmarken der Seite
vor und versteht `/seite`, `www.…`, eine E-Mail-Adresse oder eine Nummer als das, was sie meinen; mit der Einfügemarke
in einem Link ändert oder entfernt er ihn. „#“ gibt dem Block eine Sprungmarke (nach seinem Text benannt, auf der Seite
nur einmal). Ein Link auf eine verschwundene Seite ist beim Bearbeiten durchgestrichen. „Seite wählen“ im Dialog sucht
das Ziel nach Ordnern und mit einer Suche aus, so wie ein Verweis der Seite (`ref:/…`).

### Tabellen im Text

Ein Block, dessen Zeilen alle mit `|` beginnen, ist eine Tabelle, wie Markdown Tabellen schreibt: eine Reihe je Zeile,
ihre Zellen durch `|` getrennt (`\|` ist ein `|` in einer Zelle). Eine Zeile aus Strichen unter der ersten Reihe macht
sie zum Kopf (`<th>`), und ihre Zellen sagen, wie die Spalten ausgerichtet sind: `:--` links, `:-:` zentriert, `--:`
rechts, `---` wie das Theme es hat; eine über der ersten Reihe richtet die Spalten einer Tabelle ohne Kopf aus. Eine
Zelle hält eine Zeile Text mit Auszeichnungen, Links und Textstilen; eine Reihe mit weniger Zellen als die anderen wird
mit leeren aufgefüllt. Ein Absatz, der selbst mit `|` beginnt, wird mit `\` geschützt.

```
| Tag | Zeit | Ort |
|---|--:|:-:|
| Montag | 18 Uhr | Saal |
| Dienstag | 19 Uhr | [Garten](ref:/orte/garten) |
```

Die Seite zeigt sie als `<table>` in `<div class="text-table">`, das seitlich scrollt, wo die Tabelle breiter ist als
der Text, mit Linien zwischen den Reihen, wo das Theme kein eigenes Aussehen für Tabellen hat. In der Seite wird jede
Zelle an Ort und Stelle bearbeitet, als Raster: *Tab* geht in die nächste Zelle (nach der letzten in eine neue Reihe),
*Umschalt+Tab* zurück, *Enter* in die Zelle darunter (nach der letzten Reihe in eine neue; in einer leeren letzten Reihe
verlässt es die Tabelle für einen Absatz danach), die Pfeile nach oben und unten am Rand einer Zelle in die Zelle
darüber oder darunter und weiter aus der Tabelle hinaus. Die Leiste einer Tabelle fügt eine Reihe unter der mit der
Einfügemarke und eine Spalte nach ihr ein, löscht sie (die letzte löscht die Tabelle), schaltet die Kopfzeile an und aus
und richtet die Spalte aus (wie das Theme es hat, zentriert, rechts). „Tabelle“ in der Leiste macht einen Absatz oder
eine Liste zur Tabelle (eine Reihe je Zeile oder Punkt, sein Text in der ersten Zelle) und eine Tabelle zu einem Absatz
oder einer Liste (ein Block oder Punkt je Reihe); „Block hinzufügen“ fügt eine neue mit zwei Spalten und zwei Reihen an,
die erste der Kopf; *Rücktaste* in einer leeren Tabelle macht sie wieder zum Absatz. Eine Tabelle hat keine Sprungmarke
und keinen Stil. Eine Tabelle, eingefügt aus einer Textverarbeitung, Google Docs oder einer Webseite, kommt als Tabelle
(eine Zelle behält ihre Auszeichnungen und Links, ihre Absätze und Listen als eine Zeile; eine Tabelle mit einer Spalte,
die eine Seite gestaltet, als ihr Text); in eine Zelle eingefügter Text kommt als eine Zeile hinein. Die Suche liest
jede Zelle, die Linkprüfung jeden Link in einer Zelle.

### Stile im Text

Ein Absatz, eine Überschrift oder ein Zitat kann einen **Absatzstil** des Themes haben, ein Stück Text darin einen
**Textstil**: `{.lead}` am Ende des Blocks (neben einer Sprungmarke: `{#name .lead}`), `[Text]{.accent}` um das Stück
(auch einen Teil eines Worts; ein Link kann einen haben: `[Tickets](https://…){.accent}`, neben einem neuen Tab:
`{.accent target=_blank}`). Die Seite bekommt die Klasse `style-<name>` am Element des Blocks oder an einem `<span>`
(einem `<a>`) um das Stück, und das Theme sagt, wie es aussieht. Jedes Theme hat die Stile des Kerns: für Absätze
*Einleitung* (`lead`, größer), *Hinweis* (`note`, ein Kasten in der Akzentfarbe), *Warnung* (`warning`, ein
bernsteinfarbener Kasten), *Kleingedrucktes* (`small`) und *Zentriert* (`center`); für Text *Akzentfarbe* (`accent`),
*Groß* (`large`) und *Klein* (`small`). Ein Theme fügt eigene hinzu und kann denen des Kerns ein eigenes Aussehen geben
(siehe [*Seiten, Themes und Erweiterungen*](CONCEPTS.de.md#seiten-themes-und-erweiterungen)). Farben und Größen kommen
so aus dem Theme, nie aus dem Text: Eine Site bleibt in ihrem Design, und ein anderes Theme ändert sie alle auf einmal.
In der Seite hat die Leiste eines Blocks „Absatzstil“ (nach „#“) und „Textstil“ (nach „Link“), jeweils ein Menü mit den
Stilen des Themes, „Kein Stil“ zuerst und der aktuelle abgehakt. Der Textstil gilt für die Auswahl, ohne eine für das
Stück mit Stil, in dem die Einfügemarke steht, sonst für das Wort an der Einfügemarke; den Stil zu wählen, den ein Stück
hat, oder „Kein Stil“, nimmt ihn weg. Ein Stück mit Stil enthält Auszeichnungen, aber keinen Link und kein anderes
Stück. *Enter* am Ende eines Blocks mit Stil beginnt einen Absatz ohne ihn; ihn in der Mitte zu teilen, lässt den Stil
an beiden Teilen. Eine Liste hat keinen Stil. Eingefügter Text behält die Stile, die er in der Schreibweise hat, und
HTML von einer anderen Seite von Camus behält seine Klassen `style-<name>`. Ein Stil, den das Theme nicht kennt, bleibt
im Text und behält seine Klasse.

### Gespeichert wird nur, was du geändert hast, und die Datei bleibt, wie sie war

`PATCH /_camus/api/models/{pfad}` ersetzt ausschließlich den Textbereich der geänderten Werte; Kommentare, Reihenfolge
und Formatierung alles Übrigen bleiben Byte für Byte erhalten (die YAML-Bibliothek selbst verliert beim Ersetzen
Kommentare und kann ungültiges YAML erzeugen, deshalb ersetzt Camus den Text selbst). Jede Änderung wird danach
semantisch geprüft: Das Ergebnis muss genau dem alten Inhalt plus dem einen neuen Wert entsprechen. Wo das nicht sicher
geht (Werte in `{…}`-Schreibweise), wird die Datei neu geschrieben, und die Oberfläche sagt ausdrücklich, dass dabei
Kommentare verloren gingen (`comments_preserved: false`). Ein Text, der mit einem Zeilenumbruch endet wie ein Block im
YAML (`body: |`), behält ihn, wenn der neue ohne ihn kommt: Die Seite zeigt diesen Zeilenumbruch nicht, und so zeigt Git
nur die Zeilen, die jemand geändert hat. Wurde die Seite inzwischen von jemand anderem gespeichert (Versionsprüfung),
fragt der Editor nach; ein Überschreiben betrifft nur die bearbeiteten Felder. Fehlende Felder (z. B. ein leerer Teaser)
werden beim Speichern an der passenden Stelle angelegt. Ein Eintrag `{"path": "fields.deadline", "remove": true}` lässt
ein geleertes Feld weg: Nur seine Zeilen verschwinden (für Felder der Seite und ihrer Metadaten, nie für Titel oder
Typ). Ein Eintrag `{"path": "fields.related", "list": ["ref:/a", …]}` setzt eine Liste von Texten (bis 100, für ein Feld
der Seite oder ihrer Metadaten): Nur die Zeilen dieses Eintrags werden neu geschrieben. Ein `value` ist ein Text, oder
eine Zahl oder `true`/`false` für ein Feld der Seite oder ihrer Metadaten (`{"path": "fields.episode", "value": 3}`),
geschrieben in die Zeile seines Eintrags, oder eine Zuordnung für ein Feld der Seite
(`{"path": "fields.repeat", "value": {"every": "week", "interval": 2}}`), als YAML unter seinen Namen geschrieben, die
Schlüssel in der Reihenfolge, in der sie kommen.

**Für Theme-Autoren:** Der Editor weiß nur, was das Theme markiert. `{{ .Env.Field "<pfad>" "<art>" }}` gibt im
Bearbeitungsmodus die Attribute aus und sonst **nichts**: das ausgelieferte HTML bleibt unverändert (gemessen: alle
Seiten der Demo-Sites live byte-identisch vor und nach dem Markieren).

```gotemplate
<h1{{.Env.Field "title" "text"}}>{{.Model.Title}}</h1>
{{with .Model.Fields.teaser}}<p class="lead"{{$.Env.Field "fields.teaser" "text"}}>{{.}}</p>
{{else}}{{if $.Env.Editing}}<p class="lead"{{$.Env.Field "fields.teaser" "text" "Kurzbeschreibung hinzufügen …"}}></p>{{end}}{{end}}
<div class="prose"{{.Env.Field "fields.body" "blocks" "Text schreiben …"}}>{{template "prose" .Model.Fields.body}}</div>
<figure{{$.Env.Field "fields.image" "image"}}>…</figure>
{{with .Model.Fields.employment}}<span{{$.Env.Field "fields.employment" "select"}}>{{template "employment" .}}</span>{{end}}
<time datetime="{{.Env.Fmt "iso" .Model.Fields.start}}"{{.Env.Field "fields.start" "datetime"}}>{{.Env.When .Model.Fields.start .Model.Fields.end}}</time>
<a class="button" href="{{.Env.URL .Model.Fields.apply_url}}"{{.Env.Field "fields.apply_url" "url"}}>Jetzt bewerben</a>
```

Ein Wert (`select`, `date`, `datetime`, `url`, `value`, `references`) braucht die Definition seines Feldes, im Typ der
Seite (`fields.…`, `meta.…`) oder des Inhaltselements um ihn herum; das Formular folgt dieser Definition. Auch die Regel
eines wiederkehrenden Events ist ein Wert (`{{.Env.Field "fields.repeat" "value"}}` an dem, was `Env.Repeats` schreibt;
ihr Formular hat die Eingaben des Editors), und jeder Termin, den `Env.Dates` listet, wird mit `Env.DateField` markiert
(siehe [*Events*](SITES.de.md#events-veranstaltungen)). Ein so markierter Link führt beim Bearbeiten nicht weg. Eine
Verweisliste ist ein Feld der Seite oder ihrer Metadaten. Das Template markiert die Liste mit `Field` und jeden Eintrag
mit `ListItem`, an einem Element, das es selbst um den Eintrag schreibt, auch dort, wo der Eintrag nichts zeigt (eine
Seite, die es nicht gibt); ohne Einträge zeigt es die Stelle nur dort, wo sie sich bearbeiten lässt (`Field` ist
außerhalb des Bearbeitens leer und in einer Übersetzung, die die Liste ihres Originals zeigt):

```gohtml
{{with .Model.Fields.related}}
<section class="related"{{$.Env.Field "fields.related" "references"}}>
  {{range $i, $ref := .}}<div{{$.Env.ListItem "fields.related" $i}}>{{$.Env.Render $ref "card"}}</div>{{end}}
</section>
{{else}}{{with .Env.Field "fields.related" "references"}}<section class="related"{{.}}></section>{{end}}{{end}}
```

Eine Liste von Einträgen (`list`) wird genauso markiert, mit ihren Einträgen; die Werte eines Eintrags sind Felder mit
ihrem Pfad in der Liste, und eine Liste in einem Eintrag ist eine eigene Liste (`fields.members.0.links`).
`{{.Env.Fields .Model}}` erledigt das alles mit dem eingebauten Template `field-list`:

```gohtml
{{with .Model.Fields.members}}
<ul class="board"{{$.Env.Field "fields.members" "list"}}>
  {{range $i, $member := .}}<li{{$.Env.ListItem "fields.members" $i}}>
    <strong{{$.Env.Field (printf "fields.members.%d.name" $i) "text"}}>{{$member.name}}</strong>
    <span{{$.Env.Field (printf "fields.members.%d.role" $i) "text"}}>{{$member.role}}</span>
  </li>{{end}}
</ul>
{{end}}
```
Pfade sind Feldpfade (`fields.items.0.label`); der dritte Parameter ist ein Platzhalter für leere Felder (`Env.Editing`
zeigt leere, sonst ausgeblendete Elemente an). Nur die **Hauptseite** ist bearbeitbar: Teaser und Karten anderer Seiten,
die per `Env.Render` eingebettet werden, sind nie markiert (ihre Felder gehören zu anderen Dateien). Das Skript wird
unabhängig vom Theme in die Vollansicht eingebunden (`render.InjectEditor`); die mitgelieferten Themes (`camus-default`,
`paper` und die der Erweiterungen: `aurora`, `stage`, `broadsheet`, `manual`, `podium`, `agora`) sind markiert. Wie bei
der Vorschau läuft das Theme dabei im Ursprung der Redaktion.
