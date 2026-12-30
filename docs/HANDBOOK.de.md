# Redaktionshandbuch

[English](HANDBOOK.md) · **Deutsch**

Dieses Handbuch ist für alle, die mit Camus Inhalte pflegen: Seiten schreiben, Bilder hochladen, übersetzen und
veröffentlichen. Es beschreibt die Redaktionsoberfläche so, wie du sie siehst, mit den Namen ihrer Knöpfe. Wie man Camus
einrichtet, steht in [SETUP.de.md](SETUP.de.md), wie man es betreibt, in [OPERATIONS.de.md](OPERATIONS.de.md), wie die
Medien gedacht sind, in [DAM.de.md](DAM.de.md).

## Inhalt

1. [Das Wichtigste in Kürze](#1-das-wichtigste-in-kürze)
2. [Anmelden und Oberfläche](#2-anmelden-und-oberfläche)
3. [Seiten finden und anlegen](#3-seiten-finden-und-anlegen)
4. [Seiten bearbeiten](#4-seiten-bearbeiten)
5. [Inhaltselemente](#5-inhaltselemente)
6. [Besondere Seiten](#6-besondere-seiten)
7. [Kopieren, verschieben, löschen, zurücknehmen](#7-kopieren-verschieben-löschen-zurücknehmen)
8. [Medien](#8-medien)
9. [Inhalte in mehreren Sprachen](#9-inhalte-in-mehreren-sprachen)
10. [KI-Unterstützung](#10-ki-unterstützung)
11. [Aufgaben](#11-aufgaben)
12. [Veröffentlichen](#12-veröffentlichen)
13. [Die Einstellungen einer Site](#13-die-einstellungen-einer-site)
14. [Suchmaschinen und geteilte Links](#14-suchmaschinen-und-geteilte-links)
15. [Newsletter und E-Mail-Abos](#15-newsletter-und-e-mail-abos)
16. [Häufige Fragen](#16-häufige-fragen)
17. [Tastenkürzel](#17-tastenkürzel)
18. [Begriffe](#18-begriffe)

## 1. Das Wichtigste in Kürze

In Camus ist jede Seite eine Datei. Was du an ihr tust, durchläuft drei Stufen, und erst die letzte sehen die Besucher
der Website:

| Stufe | Wer sieht es | Wie es dorthin kommt |
|---|---|---|
| **Entwurf** | nur du | jede Änderung im Formular oder in der Seite landet von selbst darin |
| **Gespeichert** (der *Arbeitsstand*) | die ganze Redaktion, noch nicht die Besucher | **Speichern** macht deinen Entwurf zur Seite |
| **Live** (ein *Release*) | alle Besucher | **Veröffentlichen**, oder Einreichen und jemand anderes gibt frei |

Daraus folgt:

* **Es geht nichts verloren und nichts ungefragt live.** Dein Entwurf bleibt, bis du ihn speicherst oder verwirfst, auch
  über Tage und in jedem Browser.
* **Gespeichert ist noch nicht veröffentlicht.** Ob etwas auf der Website steht, entscheidet erst das Veröffentlichen
  (siehe [Kapitel 12](#12-veröffentlichen)).
* **Was einmal live war, lässt sich zurückholen.** Jedes Veröffentlichen ergibt ein Release, und Camus hebt die Releases
  auf. Was nie veröffentlicht wurde, hat dagegen keinen Papierkorb.
* **Links gehen nicht kaputt.** Camus weiß, welche Seite auf welche verweist: Eine Seite, auf die noch etwas zeigt,
  lässt sich nicht löschen, beim Verschieben ziehen die Verweise mit, und ein Release mit kaputtem Link geht nicht live.

## 2. Anmelden und Oberfläche

### Anmelden

Die Redaktionsoberfläche liegt unter `/_camus/ui/` auf der Adresse eurer Redaktion; die Adresse bekommst du von der
Person, die Camus betreut. Du meldest dich mit Name und Passwort an, oder, wo eingerichtet, über Google, Keycloak oder
einen anderen Anmeldedienst eurer Organisation. Hast du ein Einmalpasswort bekommen, wählst du bei der ersten Anmeldung
ein eigenes; vorher geht nur **Mein Konto**. Dein Passwort änderst du jederzeit unter **Mein Konto → Passwort ändern**;
**Abmelden** ist der Knopf ganz rechts in der Kopfleiste (in einem schmalen Fenster unten im Menü). Meldet ihr euch über
ein Portal eurer Organisation an, gibt es beides dort statt in Camus.

Passwort vergessen? Wo Camus E-Mails schickt, hat die Anmeldeseite **Passwort vergessen?**: Gib deinen Namen oder deine
E-Mail-Adresse an, und du bekommst per E-Mail einen Link, mit dem du innerhalb einer Stunde ein neues Passwort wählst;
danach meldest du dich damit an, wie immer mit deinem zweiten Faktor. Hat dein Konto keine E-Mail-Adresse, gibt dir die
Person, die Camus betreut, ein Einmalpasswort.

Über einen Dienst angemeldet, und die Anmeldeseite sagt, sie habe einen Link an deine Adresse geschickt? Manche Dienste
(Microsoft zum Beispiel) sagen Camus nicht, dass deine E-Mail-Adresse wirklich deine ist. Beim ersten Mal schickt Camus
deshalb einen Link an sie: Öffne ihn binnen 30 Minuten **im selben Browser** und wähle **Bestätigen und anmelden**.
Danach meldet dich der Dienst allein an.

**Passkeys und zweiter Faktor:** Unter **Mein Konto → Passkeys** fügst du einen Passkey hinzu: Du bestätigst mit deinem
Passwort, gibst ihm einen Namen, und dein Browser fragt, wo er ihn aufbewahren soll, auf diesem Computer, auf deinem
Handy oder auf einem Sicherheitsschlüssel; jedes Mal, wenn du ihn benutzt, fragt er nach deiner PIN, deinem
Fingerabdruck oder deinem Gesicht. Mit einem Passkey meldest du dich ohne dein Passwort an (**Mit Passkey anmelden** auf
der Anmeldeseite), und eine Anmeldung mit deinem Passwort fragt zusätzlich nach ihm. Statt eines Passkeys, oder dazu,
kannst du unter **Mein Konto → Authenticator-App** eine Authenticator-App auf deinem Handy einrichten (Microsoft
Authenticator, Google Authenticator, 1Password oder eine andere): Du bestätigst mit deinem Passwort, scannst den QR-Code
mit der App und gibst den Code ein, den sie zeigt. Von da an fragt eine Anmeldung mit deinem Passwort nach einem Passkey
oder einem Code der App. Die 10 Wiederherstellungscodes, die du mit der App bekommst, bewahrst du sicher auf, getrennt
von deinem Handy: Ohne die App meldet dich jeder von ihnen einmal an. Braucht dein Konto einen zweiten Faktor, fügst du
ihn bei deiner nächsten Anmeldung hinzu; braucht es einen Passkey, zählen die Codes einer App nicht. Sind deine Passkeys
und dein Handy weg und kein Wiederherstellungscode mehr übrig, entfernt ein Administrator deine zweiten Faktoren unter
**Benutzer**, und du fügst neue hinzu. Meldest du dich über einen Dienst deiner Organisation an, fragt dieser nach
seinem eigenen zweiten Faktor.

**Sitzungen:** Unter **Mein Konto → Sitzungen** siehst du, wo du angemeldet bist: den Browser, wie und wann er sich
angemeldet hat, seine letzte Anfrage und wann er ohne weitere endet. Eine Sitzung endet, wenn du dich in ihr abmeldest,
nach einer Weile ohne Anfrage (einer Stunde, wenn dein Camus nicht anders eingestellt ist) und spätestens nach
12 Stunden. **Beenden** beendet eine deiner anderen Sitzungen sofort, **Alle anderen Sitzungen beenden** alle außer der,
in der du gerade arbeitest: für einen Computer, an dem du angemeldet geblieben bist, oder wenn du glaubst, dass jemand
anderes dein Konto benutzt. Ein Administrator sieht und beendet die Sitzungen jedes Kontos unter **Benutzer →
Sitzungen**.

**API-Tokens:** Ein Skript, das für dich mit Camus arbeitet (eine Sicherung, das Veröffentlichen aus einer Pipeline),
nutzt ein API-Token, nie dein Passwort. Unter **Mein Konto → API-Tokens** fragt **Neues Token** nach seinem Namen,
seinen Rollen (deine oder weniger) und wie lange es gilt, und dein Passwort bestätigt es. Camus zeigt das Token einmal:
Kopiere es gleich in den Geheimnisspeicher des Skripts. Das Token erreicht nur die API, nicht die Oberfläche, und es
legt kein weiteres an. Es gilt, bis es abläuft oder du es **widerrufst**; ein neues Passwort beendet es nicht. Widerrufe
ein Token, das du nicht mehr brauchst, oder eines, das in falsche Hände geraten sein könnte. Ein Administrator sieht und
widerruft die Tokens jedes Kontos unter **Benutzer → Tokens**.

Wer ein Konto anlegt und welche Rollen es hat, entscheidet ein Administrator (unter **Benutzer**): eigene Rollen und
**Gruppen**, deren Rollen es zusätzlich hat. Wo du dich über einen Dienst deiner Organisation anmeldest, kann auch
dieser dich in Gruppen aufnehmen, bei jeder Anmeldung.

### Die Oberfläche im Überblick

![Das Dashboard: links die Bereiche, oben die Site und die Sprache, dazu Karten mit dem, was auf eine Entscheidung wartet, den Aufgaben und Entwürfen, den Anträgen auf Freigabe, dem noch nicht Veröffentlichten, dem, was demnächst geschieht, dem zuletzt live Gegangenen und den Hinweisen.](images/de/dashboard.webp)

* **Links die Bereiche**, in Gruppen: das **Dashboard** und die Arbeit am Inhalt mit **Inhalte**, **Medien**,
  **Entwürfe**, **Aufgaben**, **Suchen** und **Papierkorb**; unter *Veröffentlichen* der Weg zur Live-Site mit
  **Änderungen**, **Freigaben**, **Releases** und, wo die Live-Server die Besuche zählen, **Statistik**; Administratoren
  sehen dazu *Verwaltung* mit **Sites**, **Benutzer**, **Erweiterungen** und **Wartung**, die sich unter ihrer
  Überschrift einklappen lässt und dann nur den Bereich zeigt, in dem du bist. An **Entwürfe** steht, wie viele
  Entwürfe du hast, an **Aufgaben**, wie viele offene Aufgaben für dich da sind, an **Freigaben**, über wie viele
  Anträge du entscheiden darfst.
* **Der Menüknopf** links oben klappt die Spalte der Bereiche auf und zu. Aufgeklappt zeigt sie ihre Symbole mit den
  Namen, zugeklappt nur die Symbole, was dem Inhalt mehr Platz lässt; zeigst du auf ein Symbol oder erreichst es mit
  der Tastatur, steht sein Name daneben. Dein Browser merkt sich deine Wahl; bis du wählst, ist die Spalte in einem
  Fenster ab 1200 Pixeln Breite aufgeklappt. In einem schmalen Fenster und auf dem quer gehaltenen Handy öffnen sich die
  Bereiche über dem Inhalt.
* **Das Dashboard** ist, wo die Oberfläche öffnet: was auf dich wartet, auf einen Blick. **Zu entscheiden** zeigt die
  Anträge, die du freigeben darfst (wo du über welche entscheidest), **Deine Änderungen überschrieben** die Seiten, auf
  denen jemand über Änderungen von dir gespeichert hat (nur, solange es welche gibt), **Meine Aufgaben** die offenen
  Aufgaben für dich, die überfälligen zuerst, **Meine Entwürfe** deine Entwürfe, **Meine Anträge** was du eingereicht
  hast und was andere in den letzten zwei Wochen darüber entschieden haben, **Noch nicht veröffentlicht** die Änderungen
  je Site, **Demnächst** was als Nächstes zu einer Zeit live geht oder vom Netz geht (siehe [Der
  Kalender](#der-kalender)), **Live** was zuletzt live ging, **Hinweise** was Camus fehlt, und, wo die Live-Server die
  Besuche zählen, die Besuche der letzten 7 Tage, und die Karten der Plugins, die deine Sites nutzen (siehe
  [Plugins](#plugins)). Die Karten, die etwas enthalten, kommen zuerst; eine, die nichts zu zeigen hat, ist eine
  schmale Zeile am Ende (etwa *Meine Entwürfe: Du hast keine Entwürfe.*). Die Karten schließen in ihren Spalten
  aneinander an, ohne Lücken unter kurzen. Jede Karte führt zu ihrem Bereich. Kommst du aus einem anderen Tab oder
  Programm zum Dashboard zurück, wo du vielleicht etwas veröffentlicht oder eine Aufgabe erledigt hast, laden die
  Karten an Ort und Stelle neu; **Neu laden** tut es sofort.
* **Oben die Site:** Die Auswahl in der Kopfleiste bestimmt, an welcher Site du arbeitest. Sie gilt für diesen
  Browser-Tab; in einem zweiten Tab kannst du an einer anderen Site arbeiten.
* **Oben rechts:** die Sprache der Oberfläche (Deutsch, Englisch und jede weitere Sprache, die eine Administratorin als
  Sprachpaket installiert hat), das Farbschema (hell, dunkel oder wie das System) und dein Name mit **Mein Konto**. In
  einem schmalen Fenster, etwa auf dem Handy, bleibt die Kopfleiste einzeilig: Sprache, Farbschema und **Abmelden**
  stehen dort unten im Menü. Auf dem Tablet oder dem quer gehaltenen Handy zeigt sich dein Konto nur mit seinem
  Anfangsbuchstaben.
* **Listen, die zu breit für das Fenster sind,** wie die Releases, der Papierkorb oder die Sites auf dem Handy, rutschen
  nicht zur Seite: Zuerst brechen die Knöpfe ihrer Zeilen um, und wo das nicht reicht, wird jede Zeile ein Block für
  sich, jeder Wert mit dem Namen seiner Spalte davor und die Knöpfe darunter.

### Deine Einstellungen

Unter **Mein Konto** wählst du für dich:

![Mein Konto: wer mit welchen Rollen angemeldet ist, und die Einstellungen Farbschema, Sprache, Start-Site und Startbereich.](images/de/account.webp)

* das **Farbschema** und die **Sprache** der Oberfläche,
* die **Start-Site** (welche Site die Oberfläche beim Öffnen wählt) und den **Startbereich** (Dashboard, Änderungen,
  Inhalte, Medien, Aufgaben, Erweiterungen oder Releases),
* **Entwürfe beim Verlassen des Editors immer behalten**: Ohne das fragt Camus beim Verlassen einer Seite mit Entwurf,
  ob du ihn behältst oder verwirfst,
* **E-Mails**, wo der Redaktionsserver welche verschickt: Anträge auf Freigabe, über die du entscheiden darfst, was aus
  deinen Anträgen wurde (und aus denen der Workspaces, die du leitest), und Aufgaben für dich mit den Kommentaren zu
  deinen Aufgaben; für alle, die eine Site mit Kommentaren moderieren, die wartenden und die gemeldeten Kommentare von
  Besuchern; für
  Administratoren auch neue Versionen der Erweiterungen und Themes, die aus einem Katalog installiert sind, und
  zurückgezogene. Für jede Art wählst du **Sofort** (bis du etwas anderes wählst), **Einmal am Tag** oder **Gar nicht**.
  Was einmal am Tag kommt, wartet und geht in einer E-Mail hinaus, zu der Uhrzeit, die du unter den Arten einstellst
  (07:00, wenn du keine andere wählst), in der Zeitzone des Browsers, in dem du sie gewählt hast; die Seite sagt, wie
  viele E-Mails warten und wann sie hinausgehen. Sie gehen an die E-Mail-Adresse deines Kontos; fehlt sie, trägt ein
  Administrator sie unter **Benutzer** ein. Meldest du dich über die Anmeldung deiner Organisation an, gehen sie an die
  Adresse, die sie nennt, solange du dich mindestens einmal in 30 Tagen anmeldest. Ein Link in der E-Mail führt an den
  Ort in der Oberfläche, eine Aufgabe öffnet sich gleich.

Die Einstellungen gelten in jedem Browser, in dem du dich anmeldest.

### Camus in einer anderen Sprache

Camus spricht Deutsch und Englisch; weitere Sprachen kommen als **Sprachpakete**, die jeder machen und weitergeben kann.
Unter **Erweiterungen** zeigt die Karte **Sprachen** jede Sprache mit einem Balken, wie viele der Texte von Camus sie
übersetzt (fahre darüber, um es je Teil zu sehen). Was ein Paket nicht übersetzt, erscheint auf Englisch. Hat eine Site
Inhalte in einer Sprache ohne Paket, zeigt Camus das unter **Sites** und bei den Hinweisen, und beim Veröffentlichen
sagt es das.

* **Camus im Browser übersetzen:** Mit der Rolle `translator` (jede Sprache) oder `translator-fr` (nur Französisch)
  listet **Übersetzen** in der Navigation deine Sprachen und wie weit jede ist; die Administration findet **Übersetzen**
  in der Zeile einer Sprache und **Hier übersetzen** für eine neue. Eine neue Sprache bekommt zuerst ihren Namen, so wie
  sie sich selbst nennt („Français“). Dann steht jeder Text von Camus neben dem englischen und, als Hilfe, dem deutschen
  (wähle unter **Neben dem Englischen** eine andere Sprache): Tippe die Übersetzung, und sie wird gespeichert, wenn du
  das Feld verlässt. Lass die Platzhalter in geschweiften Klammern (`{name}`) so, wie sie sind; ein Text mit einer Zahl
  hat ein Feld für jede Form deiner Sprache, beschriftet mit Zahlen, für die es gilt. Was sich nicht speichern lässt,
  bleibt markiert, mit dem Grund. Die Oberfläche spricht einen Text sofort, die Websites nach dem nächsten
  Veröffentlichen. **Daten und Zahlen** ist, wie deine Sprache sie schreibt, als Ganzes.
* **In einer Datei übersetzen:** Gib das Kürzel der Sprache (`fr`, `pt-BR`) neben **Vorlage herunterladen** ein und
  übersetze die Dateien im ZIP; für eine Sprache, die schon da ist, bringt **Vorlage** in ihrer Zeile, was bisher
  übersetzt ist. Jeder darf eine Vorlage herunterladen.
* **Ein Paket installieren** ist Sache der Administration: **Sprachpaket hochladen** nimmt das ZIP; auch ein Katalog
  kann Pakete anbieten. Die Oberfläche spricht die neue Sprache sofort; die Websites zeigen sie den Besuchern nach dem
  nächsten Veröffentlichen, wie bei einem Theme. **Entfernen** nimmt es wieder heraus.

### Rollen: wer was darf

| Rolle | darf |
|---|---|
| **Redakteur** (`editor`) | Seiten und Medien bearbeiten, anlegen, verschieben, löschen, in der Seite bearbeiten, Gelöschtes wiederherstellen, Änderungen zur Freigabe einreichen, Aufgaben anlegen, übernehmen und erledigen |
| **Publisher** (`publisher`) | zusätzlich veröffentlichen, Anträge anderer freigeben oder ablehnen, ein früheres Release live schalten, die Einstellungen einer Site speichern, festlegen, wer eine Seite sehen darf (siehe [Wer eine Seite sehen darf](#wer-eine-seite-sehen-darf)), Workspaces anlegen und in jedem arbeiten (siehe [Workspaces](#workspaces-getrennt-arbeiten)) |
| **Administrator** (`admin`) | alles: dazu Sites, Benutzer, Themes und Erweiterungen verwalten, das Theme einer Site wählen |
| **Auditor** (`auditor`) | frühere Stände der Website auf dem Audit-Server ansehen |
| **Übersetzer** (`translator`, oder `translator-fr` für eine Sprache) | die Texte von Camus selbst übersetzen (siehe [Camus in einer anderen Sprache](#camus-in-einer-anderen-sprache)); ohne die Rolle Redakteur sonst nichts |

Wer nur freigibt, etwa ein Publisher oder Compliance, braucht die Rolle Redakteur nicht (siehe
[Die Vier-Augen-Freigabe](#die-vier-augen-freigabe)).

Eine Site kann **eigene Leute** haben: Ein Administrator wählt sie unter **Sites** im Dialog der Site aus (Manager und
Redakteure, je mit **Auswählen …**: Personen, Gruppen oder Rollen). Dann sehen nur sie und die Administratoren diese
Site; für alle anderen taucht sie gar nicht auf, nicht in der Auswahl der Sites, nicht in der Suche, den Änderungen, den
Anträgen, den Releases oder den Aufgaben. Ihre Redakteure arbeiten in ihr als Redakteure. Ihre Manager veröffentlichen
sie außerdem, entscheiden ihre Anträge, ändern ihre Einstellungen, wer ihre Seiten sehen darf und ihre Besucher, richten
ihre Workspaces ein und nennen unter **Sites → Leute …** ihre Redakteure. „Alles veröffentlichen“ veröffentlicht nur die
Sites, die du veröffentlichst; die anderen bleiben, wie sie live sind.

Auch ein Ordner, eine Seite oder eine Datei kann **eigene Leute** haben, für einen Teil einer Site, der nur einigen
ihrer Leute gehört, etwa die Stellenangebote oder das Impressum. Wer die Site führt (ein Administrator oder ein Manager
einer Site mit eigenen Leuten), wählt sie in der Inhalte-Ansicht mit **Leute …** aus: für einen Ordner im Menü **Ordner
▾** über seiner Liste oder unter **Mehr ▾** seiner Zeile, für eine Seite oder Datei unter **Mehr ▾** ihrer Zeile; seine
Manager nennen seine Redakteure selbst. Dann ändern nur sie ihn, und was in ihm liegt, außer denen, die die Site führen,
und den Managern der Ordner um ihn herum. Alle anderen lesen ihn weiter, außer er ist verborgen: Die Liste markiert ihn,
der Editor sagt es über dem Formular, und **In der Seite bearbeiten** zeigt ihn, ohne ihn zu bearbeiten. Seine Manager
veröffentlichen ihn außerdem. Was du verschiebst oder umbenennst, nimmt seine Leute mit.

Ein solcher Teil kann außerdem **vor allen anderen verborgen** sein: Hake es im selben Dialog an und nenne seine
**Leser**, wenn einige ihn sehen sollen, ohne ihn zu ändern. Dann sehen ihn hier im Redaktionssystem nur seine Leute und
Leser, außerdem die, die die Site führen, und die Manager der Ordner um ihn herum; für alle anderen gibt es ihn nicht,
nicht in den Listen, der Suche, den Änderungen, den Anträgen oder den Einträgen seiner Formulare, und die Liste markiert
ihn für die, die ihn sehen. Wer ihn nicht sieht, kann unter seinem Namen auch nichts anlegen („der Name ist nicht
frei“). Ein Link auf eine seiner Seiten sagt ihnen „eine Seite, die du nicht siehst“, und die Vorschau einer Seite sagt
unten, wenn sie Teile auslässt. Einen Antrag mit Änderungen darin entscheidet, wer ihn ganz sieht. In einem Workspace
wird eine Änderung darin für alle anderen gezählt, nicht gezeigt, und alle Änderungen des Workspace übernimmt oder
verwirft nur, wer sie sieht. Auf der Live-Site ist ein verborgener Teil wie jeder andere: Wer ihn dort sehen darf,
sagt **Wer es sehen darf**.

Was du nicht darfst, bietet die Oberfläche meist gar nicht an; wo doch, sagt sie, warum es nicht geht.

## 3. Seiten finden und anlegen

### Die Inhalte-Ansicht

**Inhalte** zeigt die Ordner und Seiten der gewählten Site, jede mit ihrem **Titel** und ihrer **Datei** getrennt, dazu
ihre **Art**: den Titel ihres Typs, etwa *Seite*, *Veranstaltung* oder *Startseite*. Ein Ordner hat den Titel seiner
eigenen Seite (seiner `index.yaml`); diese Seite steht im Ordner zuerst, markiert als **Seite des Ordners** (im obersten
Ordner **Startseite**), die Ordner danach. Ein Ordner, dessen Seite eine eigene Art hat, ist von dieser Art (ein
Arbeitskreis, eine Event-Übersicht), und wo Veranstaltungen in ihm oder darunter liegen, sagt er, wie viele Termine
bevorstehen (**3 kommende Termine**, gezählt wie die Listen der Website zählen). Der Pfad über der Liste nennt die
Ordner bei den Titeln ihrer Seiten, wie in *Programm › Musik › 2027*. Eine Seite mit Datum zeigt es in der
Spalte **Datum**: eine Veranstaltung ihren Beginn, ein Artikel sein Datum. Solange du keine Reihenfolge wählst,
stehen in einem Ordner, dessen Seiten meist ein Datum haben (Veranstaltungen, Artikel), und in einem Ordner mit Ordnern
für Jahre (`2026`, `2027`) die neuesten zuerst, in jedem anderen Ordner sortiert nach dem Titel. Ein Klick
auf **Titel**, **Datum** oder **Datei** oben in der Liste sortiert sie danach (das Datum vom neuesten an, die anderen ab
A), ein zweiter Klick andersherum; der Browser merkt es sich. Nach dem Datum zählt ein Ordner mit der neuesten Seite
darin, und was kein Datum hat, kommt zuletzt. Ist das Fenster schmal, steht der Name der Datei unter dem Titel. Ein
Klick auf einen Ordner öffnet ihn, ein Klick auf eine Seite den Editor. Kleine Zeichen sagen, was sich gegenüber der
Website geändert hat: **+** neu, **~** geändert, **−** gelöscht. Der Chip **Entwurf** zeigt, wo du einen Entwurf
hast; **Entwurf · Konflikt** heißt, dass jemand die Seite gespeichert hat, seit dein Entwurf begann. Ein Ordner zählt
die Entwürfe darin. Die runde Plakette vor einem Eintrag sagt mit Farbe und Symbol, was er ist: Seiten in der Farbe von
Camus (die Startseite mit einem Haus), Ordner in Ocker, der Ordner einer weiteren Sprache in Grün mit dem Zeichen fürs
Übersetzen, andere Dateien und die Einstellungen der Site in Grau; ein Bild zeigt sich selbst. Eine Seite, der ihr Typ
eine Farbe gibt, etwa ein Arbeitskreis, und ihr Ordner haben diese Farbe.

![Die Inhalte-Ansicht der Demo-Site: zuerst die Startseite, dann ihre Ordner, jeder mit Titel, Datei, Art, Sprachversionen und Status, oben die Buttons Neue Seite, Neuer Ordner und Dateien hochladen.](images/de/content.webp)

Im obersten Ordner einer Site stehen außerdem:

* **Navigation**: das Menü der Site (siehe [Navigation](#navigation)),
* **Einstellungen der Site**: Theme, Farben, Texte (siehe [Kapitel 13](#13-die-einstellungen-einer-site)),
* **404-Seite**: was Besucher sehen, wenn es eine Adresse nicht gibt (siehe [Die 404-Seite](#die-404-seite)),
* wo das Theme eines hat, ein weiteres Menü bei seinem Titel, etwa die **Fußzeile** des Themes Stage (`_footer.yaml`).

Jede Zeile hat ihre Knöpfe: **In Seite** öffnet die Seite in ihrem echten Aussehen zum Bearbeiten, **Mehr ▾** führt zu
Kopieren, Verschieben, Verlauf und Zurücknehmen (siehe [Kapitel 7](#7-kopieren-verschieben-löschen-zurücknehmen)) und
hat als letzten Punkt **Löschen**. In einer Site mit mehreren Sprachen zeigt jede Zeile ihre Sprachen (siehe [Kapitel
9](#9-inhalte-in-mehreren-sprachen)). Ein Rechtsklick auf eine Zeile öffnet ihr **Mehr ▾** dort, wo der Zeiger ist; mit
gedrückter Umschalttaste behält der Browser sein eigenes Menü. Ein Klick auf das Symbol einer Zeile, oder auf die Zeile
neben ihrem Titel und ihren Knöpfen, wählt sie aus, um mehrere auf einmal zu löschen, zu verschieben oder zu kopieren
(siehe [Mehrere auf einmal](#mehrere-auf-einmal)). Auf dem Tablet lässt die Liste die Art weg, die das Abzeichen vor
dem Titel zeigt; auf dem Handy auch **Bearbeiten** (der Titel führt ebenso dorthin), sie zeigt das Datum unter dem
Titel, und **In Seite** zeigt nur sein Symbol. Dateien, deren
Name mit einem Punkt beginnt, wie das `.DS_Store` eines Macs, sind nie öffentlich und stehen nicht in der Liste. Über
der Liste stehen **Neue Seite**, **Neue Veranstaltung** (wo Veranstaltungen im Ordner oder darunter liegen, siehe [Eine
neue Veranstaltung](#eine-neue-veranstaltung)), **Neuer Ordner** und **Dateien hochladen**, dazu das Menü **Ordner ▾**
(im obersten Ordner **Site ▾**) mit dem, was der Ordner bekommen kann: **Wer es sehen darf**, **Leute …**, **Kanäle …**
und **Offline ab …**. Das **Mehr ▾** in der Zeile eines Ordners enthält sie ebenso.

### Eine neue Seite anlegen

![Der Dialog „Neue Seite“ mit den Feldern Titel, Dateiname und Typ, in dem der Typ schon gewählt ist, den die meisten Seiten des Ordners haben.](images/de/new-page.webp)

1. Öffne in **Inhalte** den Ordner, in den die Seite gehört.
2. Klicke **Neue Seite**.
3. Gib den **Titel** ein und wähle den **Typ**. Der **Dateiname** ist optional: Ohne ihn macht Camus ihn aus dem Titel.
4. **Anlegen** öffnet die neue Seite im Editor.

**Der Dateiname ist die Adresse.** Eine Seite `mein-beitrag` im Ordner `posts` ist unter `/posts/mein-beitrag` zu
erreichen. Wähle ihn mit Bedacht; später umbenennen geht, mit einer Weiterleitung von der alten Adresse (siehe [Kapitel
7](#7-kopieren-verschieben-löschen-zurücknehmen)). Die Seite `index` eines Ordners ist seine Startseite: `posts/index`
hat die Adresse `/posts`.

Die **Typen**, die jede Site hat:

| Typ | wofür |
|---|---|
| **Artikel** | ein Beitrag mit Datum, Autor, Schlagwörtern, Kurzbeschreibung, Titelbild, Text und [Inhaltselementen](#5-inhaltselemente) |
| **Seite** | eine freie Seite mit Kurzbeschreibung, Titelbild, Text und [Inhaltselementen](#5-inhaltselemente) |
| **Veranstaltung** | ein Termin mit Beginn, Ende und Ort (siehe [Veranstaltungen](#veranstaltungen-und-ihre-übersichten)) |
| **Event-Übersicht** | listet die Veranstaltungen eines Ordners, kommende oder vergangene |
| **Veranstaltungsort** | ein Ort, an dem Veranstaltungen stattfinden, mit Adresse und Lage (siehe [Veranstaltungsorte](#veranstaltungsorte)) |
| **Artikel-Übersicht** | listet die Artikel eines Ordners, die neuesten zuerst |
| **Weiterleitung** | zeigt nichts, schickt Besucher zu einer anderen Adresse |

Ein Theme oder eine Erweiterung kann weitere Typen mitbringen (etwa Stellenanzeigen oder ein Team). Eine neue Seite ist
mit den Vorgaben ihres Typs gefüllt, ein Artikel zum Beispiel mit Datum und Uhrzeit, zu der er angelegt wird.

### Eine neue Veranstaltung

![Der Dialog „Neue Veranstaltung“ im Programm des Kulturkreises: Titel, Arbeitskreis, Tag und Uhrzeit, leer für eine ganztägige Veranstaltung.](images/de/new-event.webp)

Wo Veranstaltungen in einem Ordner oder darunter liegen, steht **Neue Veranstaltung** neben **Neue Seite**. Sie legt
die Veranstaltung dorthin, wo die Veranstaltungen der Site liegen, ohne dass du den Ordner suchen musst:

1. Klicke **Neue Veranstaltung**, zum Beispiel im Ordner des Programms.
2. Gib den **Titel** ein, den **Tag** und, wenn sie eine hat, die **Uhrzeit**; leer dauert die Veranstaltung den ganzen
   Tag.
3. Liegen die Veranstaltungen in mehr als einem Ordner (einem je Arbeitskreis, einem je Tag einer Tagung), wähle den
   Ordner. Das Feld heißt nach der Art ihrer Seiten, wenn sie alle dieselbe haben, zum Beispiel **Arbeitskreis**.
4. **Anlegen** öffnet die neue Veranstaltung im Editor. Die Zeile über den Knöpfen zeigt vorher ihre Adresse und ihre
   Datei.

Liegen die Veranstaltungen des Ordners in Ordnern für Jahre, wie in `musik/2027`, kommt die neue Veranstaltung in den
Ordner des Jahres ihres Beginns, der mit ihr entsteht.

### Ordner

**Neuer Ordner** legt in der Inhalte-Ansicht einen Ordner an; sein Name besteht aus Kleinbuchstaben, Ziffern, `-` und
`_` und wird Teil der Adresse aller Seiten darin. Ein leerer Ordner existiert nur in der Redaktion und wird nicht
veröffentlicht; liegt der Inhalt in einer Datenbank oder einem Bucket, gibt es keine, und ein Ordner entsteht mit seiner
ersten Seite. **Löschen** an einem Ordner zeigt vorher, was alles darin wegfällt, und geht nicht, solange eine Seite
außerhalb des Ordners noch auf etwas darin verweist (die Meldung nennt sie).

### Suchen

**Suchen** links findet Seiten in allen Sites oder in der, die du neben dem Feld wählst, so wie sie gespeichert sind,
auch bevor sie veröffentlicht sind. Gesucht wird in Titel, Text, Beschreibung und Schlagwörtern, Wörter werden in ihren
Formen gefunden („Konzerte“ findet „Konzert“), ebenso Wortanfänge („versam“ findet „Versammlung“) und Wörter mit einem
Tippfehler; was gefunden wurde, ist markiert. Wörter in Anführungszeichen, `„Ordentliche Mitgliederversammlung“`,
müssen genau so hintereinander stehen. Ein Klick auf den Titel öffnet den Editor, **In Seite** die Seite selbst. Der
Chip **Nicht in der Suche der Site** markiert eine Seite, die Besucher mit der Suche der Website nicht finden: eine
Weiterleitung, eine Suchseite oder eine Seite, die vor Suchmaschinen verborgen ist. Geschützte Seiten findest du
trotzdem.

Sie findet auch Dokumente, nach dem Text darin: PDFs, Word- und PowerPoint-Dateien und die von LibreOffice
(OpenDocument). Ihre Treffer sagen es (**PDF**, **DOCX**); **Datei öffnen** zeigt die Datei in den Medien, mit ihren
Angaben.

### Dateien in einen Ordner legen

**Dateien hochladen** in der Inhalte-Ansicht, oder Dateien aus dem Dateimanager auf die Liste ziehen: Sie landen in dem
geöffneten Ordner. Mehr zu Dateien in [Kapitel 8](#8-medien).

### Eine Site exportieren und importieren

**Exportieren** im Menü **Mehr** neben einer Site unter **Sites** lädt die Site als ZIP-Archiv herunter: ihre Seiten,
Dateien mit ihren Beschreibungen, Einstellungen, Muster und Navigation, wie sie jetzt sind (nicht die Entwürfe, die
Aufgaben oder den Verlauf). **Importieren …** im selben Menü nimmt ein solches Archiv in eine Site, zum Beispiel in eine
neue in einer anderen Installation von Camus: Was schon da ist, bleibt, wie es ist, eine Site, die gerade angelegt
wurde, übernimmt die Startseite des Exports, und der Bericht nennt, was der Import getan hat. Derselbe Dialog nimmt die
Exporte aus WordPress und TYPO3 (unten): Er erkennt an der Datei, welche Art es ist.

### Umzug von WordPress

Eine Site, die mit WordPress gemacht wurde, kommt mit dem, was sie hat, in Camus: Jemand aus der Administration
wählt **Sites**, dann **Mehr** neben der Site und **Importieren …** und gibt den Export der alten Site oder ihre Adresse
an. **Prüfen** sagt zuerst, was der Import tun würde. Danach findest du:

* die **Beiträge** als Artikel im Ordner **posts**, mit Datum, Autor, Kategorien und Schlagwörtern als **Schlagwörter**,
  ihrem Textauszug als **Kurzbeschreibung** und ihrem Beitragsbild als **Titelbild**;
* die **Seiten**, wo sie waren, eine Seite mit Seiten darunter als Seite ihres Ordners;
* die **Dateien** in **media**, in den Ordnern ihres Jahres und Monats, mit ihren Bildbeschreibungen und
  Bildunterschriften;
* das **Menü** als [Navigation](#navigation) und an jeder alten Adresse, die sich geändert hat, eine
  [Weiterleitung](#weiterleitungen).

Eine neue Site, für die niemand eine Sprache eingetragen hat, übernimmt die der alten; kommen die Seiten in einer
anderen Sprache, als die Site sie hat, sagt es der Bericht. Was ein Block von WordPress zeigte, wird Fließtext oder ein
[Inhaltselement](#5-inhaltselemente). Was sich nicht so übernehmen ließ, wie es war, nennt der Bericht des Imports Seite
für Seite, mit einem Link auf die alte Seite: ein Bild einer anderen Site, das ein Link wurde, ein Shortcode eines
Plugins, ein Formular (bau es als Seite vom Typ **Formular** neu). Sieh dir diese Seiten an, bevor du veröffentlichst.
Entwürfe, die mitkamen, bleiben offline, bis du ihren Zeitpunkt **Offline ab** entfernst (siehe [Eine Seite zu einem
Zeitpunkt offline nehmen](#eine-seite-zu-einem-zeitpunkt-offline-nehmen)). Ein Import, der noch einmal läuft, nimmt nur,
was noch fehlt, und lässt alles andere, wie es ist.

### Umzug von TYPO3

Eine Site, die mit TYPO3 gemacht wurde, kommt auf dieselbe Weise: **Importieren …** nimmt den Export des Moduls
Import/Export von TYPO3 (am besten als ZIP-Archiv mit dem Ordner seiner Dateien und der Konfiguration der Site).
Danach findest du:

* die **Seiten** an den Adressen, die sie hatten, eine Seite mit Seiten darunter als Seite ihres Ordners, und ihre
  **Inhaltselemente** als Fließtext und [Inhaltselemente](#5-inhaltselemente): Text mit seinen Bildern, Galerien,
  Listen, Tabellen, Downloads, Akkordeons als Fragen und Antworten, Karten als Spalten nebeneinander;
* die **Nachrichten** der Extension news als Artikel im Ordner der Seite, die sie auflistete;
* die **Dateien** in **media**, in den Ordnern, die sie in fileadmin hatten, mit ihren Alternativtexten und
  Beschreibungen;
* die **Übersetzungen** in den Ordnern ihrer Sprachen (siehe [Kapitel 9](#9-inhalte-in-mehreren-sprachen)), den
  Seitenbaum als [Navigation](#navigation) und an jeder alten Adresse, die sich geändert hat, eine
  [Weiterleitung](#weiterleitungen).

Eine neue Site, für die niemand eine Sprache eingetragen hat, übernimmt die der alten und mit ihnen die Übersetzungen.
Der Bericht nennt, was nicht so übernommen wurde, wie es war, und in welcher Sprache der Site noch Übersetzungen fehlen:
Jemand aus der Administration fügt der Site die Sprache hinzu, und der Import, der noch einmal läuft, nimmt sie.
Versteckte Seiten bleiben in TYPO3, außer **Auch versteckte Seiten und Nachrichten** ist angehakt; dann kommen sie
offline mit.

### Wer eine Seite sehen darf

Normalerweise darf jeder die Website sehen. Ein Teil davon lässt sich denen vorbehalten, die sich anmelden: ein Bereich
für die Mitglieder, die Unterlagen des Vorstands. **Ordner ▾ → Wer es sehen darf** in der Inhalte-Ansicht legt es für
den Ordner fest, in dem du bist, und **Mehr ▾** in der Zeile eines Ordners für diesen Ordner (im obersten Ordner **Site
▾**: für die ganze Site), und es gilt für alles im Ordner. Eine Seite hat in ihrem Formular einen Abschnitt **Wer es
sehen darf**, eine Datei in ihren Details (siehe [Kapitel 8](#8-medien)): Dort kann es von ihrem Ordner abweichen.

| Auswahl | Wer es auf der Website sehen darf |
|---|---|
| **Wie darüber** | wie es der Ordner darüber festlegt (die Auswahl nennt ihn); im obersten Ordner: alle |
| **Alle, auch ohne Anmeldung** | alle: etwa eine Seite in einem geschützten Ordner, die alle lesen dürfen |
| **Alle Angemeldeten** | wer sich anmeldet |
| **Nur bestimmte Rollen …** | wer eine der Rollen hat, die du nennst (etwa `mitglied, vorstand`) |

Ein Schloss in der Liste markiert, was eine eigene Einstellung hat, mit dem, für wen es ist; ein geschützter Ordner sagt
es über seinem Inhalt, und der Dialog **Wer es sehen darf** listet alle geschützten Bereiche der Site.

Gut zu wissen:

* Es gilt nur für die **Website**. In der Redaktion sieht jeder Redakteur jede Seite.
* Ändern darf es nur, wer die Rolle **Publisher** hat. Redakteure sehen es, können es aber nicht ändern; sie dürfen auch
  keine Seite oder Datei dorthin verschieben oder kopieren, wo mehr Leute sie sehen dürfen.
* Es geht wie jede Änderung mit der nächsten Veröffentlichung live. Vorher listet Camus unter **Wer was sehen darf**
  jede Seite und Datei, deren Sichtbarkeit sich ändert, was für mehr Leute sichtbar wird zuerst (siehe [Kapitel
  12](#12-veröffentlichen)).
* Eine Übersetzung ist zusätzlich wie ihr Original geschützt.

### Konten für Besucher

Wo die Website Konten für ihre Besucher hat (der Administrator des Servers schaltet sie ein), findet, wer die Rolle
**Publisher** hat, in der Leiste links **Besucher**: die Konten der Site, die oben gewählt ist. **Einladen** fragt nach
einer E-Mail-Adresse, auf Wunsch einem Namen, und nach Rollen: Angeboten werden die, die die Site unter **Wer es sehen
darf** verlangt; andere lassen sich eintippen. Eingeladene bekommen eine E-Mail mit einem Link, wählen auf der Website
ein Passwort, erstellen einen Passkey oder machen ohne beides weiter und sind dort angemeldet; von da an sehen sie, was
für alle Angemeldeten offen ist, und die Seiten für ihre Rollen.

* **Erneut einladen** schickt jemandem, der die Einladung noch nicht angenommen hat, einen neuen Link; der alte gilt
  dann nicht mehr. Ein Link hält 7 Tage.
* **Bearbeiten** ändert Namen und Rollen, **Sperren** hält jemanden fern, ohne das Konto zu löschen, **Löschen**
  entfernt es endgültig. Die Website merkt es binnen weniger Sekunden, auch wo jemand gerade angemeldet ist.
* **Anmeldung** zeigt, wie sich jemand anmeldet: Passwort, Links per E-Mail, Passkeys, Dienste wie Google. Hat jemand
  das Gerät eines Passkeys verloren oder das falsche Konto eines Dienstes verbunden, entfernt **Entfernen** oder
  **Trennen** es; jede Sitzung des Kontos endet, und die Person meldet sich anders wieder an. War es der einzige Weg,
  gilt das Konto wieder als eingeladen: **Erneut einladen** lässt einen neuen wählen.
* Ein vergessenes Passwort ersetzen Besucher selbst: Die Anmeldeseite der Website schickt einen Link für ein neues. Oder
  sie melden sich mit einem Link per E-Mail an.
* Ein Konto gehört zu seiner Site: Auf einer anderen Site des Servers braucht dieselbe Adresse eine eigene Einladung.
* Besucher bekommen nie die Rollen der Redaktion (`editor`, `publisher`, `auditor`, `admin`).

**Besucher, die sich selbst registrieren.** Der Administrator kann Besuchern einer Site erlauben, sich auf der Website
zu registrieren (unter **Sites**, *Wie Besucher ein Konto bekommen*): Entweder können sie sich gleich anmelden, oder ihr
Konto wartet auf Freigabe. Über der Liste steht, was gilt. Eine Registrierung, die wartet, steht oben in der Liste,
markiert mit *wartet*: **Freigeben** fragt nach den Rollen und lässt das Konto herein, das dazu eine E-Mail bekommt;
**Ablehnen** löscht die Registrierung, ohne dass eine Nachricht hinausgeht. Die Adressen, die der Administrator dafür
nennt, bekommen zu jeder neuen Registrierung eine E-Mail. Wer sich registriert, wählt auf der Seite des Links in der
E-Mail die Anmeldung: mit einem Passwort, einem Passkey oder jedes Mal mit einem Link per E-Mail.

**Was Besucher selbst tun.** Auf der Website, unter *Ihr Konto*, ändern Besucher ihren Namen, ihre E-Mail-Adresse (sie
gilt, sobald der Link an die neue Adresse geöffnet ist) und ihr Passwort, fügen Passkeys hinzu und entfernen sie,
abonnieren Übersichten per E-Mail oder bestellen sie ab, laden herunter, was die Website zu ihnen speichert, und löschen
ihr Konto. Mit einem Passkey melden sich Besucher statt mit dem Passwort mit dem Fingerabdruck, dem Gesicht oder der PIN
ihres Geräts an: mit dem Knopf *Mit einem Passkey anmelden* unter dem Anmeldeformular oder mit dem Passkey, den der
Browser im Adressfeld anbietet. Mit einem Link per E-Mail melden sich Besucher ohne Passwort an: *Stattdessen mit einem
Link per E-Mail anmelden* unter dem Anmeldeformular schickt einen, 15 Minuten und einmal gültig. Wer ohne Passwort
weitergemacht hat, meldet sich jedes Mal so an. Die Liste der Besucher hier sagt, wie viele Passkeys ein Konto hat und
ob es sich mit Links per E-Mail anmeldet. Wo die Website einen Dienst wie Microsoft anbietet, verbinden Besucher ihn auf
der Kontoseite (*Microsoft verbinden*, nach dem Passwort) und melden sich danach über ihn an; ein Dienst, der die
E-Mail-Adresse nicht bestätigt, schickt beim ersten Mal einen Link an sie, der im selben Browser zu öffnen ist.

**E-Mail-Abos und Newsletter.** Besucher können Event- und Artikel-Übersichten per E-Mail abonnieren, und eine
Artikel-Übersicht kann ein Newsletter sein, der jeden neuen Artikel ganz verschickt: siehe
[Kapitel 15](#15-newsletter-und-e-mail-abos).

### Kommentare von Besuchern

Wo ein Administrator eine Site Kommentare annehmen lässt (unter **Sites**, *Kommentare*: die Typen der Seiten, etwa
Artikel, wer schreiben darf und wie Kommentare moderiert werden), antworten Besucher auf der Website unter diesen
Seiten: angemeldet mit ihrem Konto, oder als Gäste mit Name und E-Mail-Adresse, deren Kommentar zählt, sobald sie ihn
über einen Link in einer E-Mail bestätigen. Ein Besucher kann sich Name und Adresse vom Browser merken lassen und
braucht dann beim nächsten Mal keinen Link. Wer die Site moderiert (wer sie veröffentlicht, und wer die Rolle
*moderator* hat), findet **Kommentare** in der Leiste links; mit der Rolle moderator allein öffnet Camus damit und zeigt
nichts anderes:

* **Wartet**, die ältesten zuerst: was Besucher geschrieben haben und auf dich wartet. **Freigeben** zeigt ihn binnen
  einer oder zwei Minuten auf der Website. **Als Spam ablehnen** oder **Ablehnen: gegen die Regeln** hält ihn zurück;
  abgelehnte Kommentare bleiben 30 Tage unter **Abgelehnt**, falls du es dir anders überlegst, und ihre Schreiber
  erfahren es nicht.
* **Sichtbar**: was die Website zeigt. **Antworten** antwortet unter einem Kommentar als Redaktion: Deine Antwort ist
  sofort sichtbar, unter deinem Namen und als *Redaktion* gekennzeichnet. **Löschen** entfernt einen Kommentar
  endgültig; einer mit Antworten bleibt als *Gelöscht* stehen, die Antworten darunter.
* **Gemeldet**: was Besucher gemeldet haben, mit dem Grund (Spam oder Werbung, gegen die Hausregeln, rechtswidrig) und
  ihren Worten. Drei Meldungen nehmen einen Kommentar von der Website, bis du entscheidest: **Freigeben** zeigt ihn
  erneut, die Ablehnungen halten ihn zurück. Ein Kommentar, der noch sichtbar ist, hat **Behalten**, was seine
  Meldungen beendet. Jede Entscheidung beendet die Meldungen eines Kommentars.
* **Schreiber sperren** lehnt jeden neuen Kommentar dieses Kontos oder dieser Adresse sofort ab. Die Sperrliste unter
  den Kommentaren zeigt, wer gesperrt ist, und **Entsperren** lässt sie wieder schreiben.
* Niemand ändert die Worte eines Kommentars.
* Die Kommentare einer Seite gehen mit ihr, wenn der Papierkorb sie endgültig gehen lässt, und ziehen mit, wenn du sie
  verschiebst.

Wie Kommentare moderiert werden, entscheidet die Site: Jeder Kommentar wartet auf dich, nur der erste eines Schreibers,
oder keiner. Ein Kommentar mit mehr als drei Links wartet immer. Von wartenden Kommentaren hörst du per E-Mail
(*Kommentare von Besuchern, die auf mich warten* unter **Mein Konto**), und das Dashboard hat eine Karte *Wartende
Kommentare*. Eine Seite sagt mehr unter **Kommentare** in ihren Metadaten (Artikel haben sie): auch nach den Tagen der
Site offen, geschlossen (die Kommentare erscheinen, das Formular nicht) oder aus. Was Besucher schreiben, sind
personenbezogene Daten: Entferne, was dort nicht hingehört, und einen Kommentar, dessen Schreiber dich darum bittet.

Unter einem Kommentar kann ein Besucher wünschen, per E-Mail von Antworten zu hören: Er bekommt eine für jede Antwort,
die darunter sichtbar wird, auch für deine, mit einem Link, der diese E-Mails beendet. Wo ein Administrator die
Kommentare einer Site vom KI-Dienst prüfen lässt, zeigt jeder neue Kommentar, was der Dienst fand (passend, gegen die
Hausregeln oder Spam), mit einem Satz warum, und die Ansicht sagt, was der Dienst tut: Er lehnt ab, was er für Spam
hält (*Entschieden von dem KI-Dienst*; schau ab und zu unter **Abgelehnt** und gib frei, was er falsch einschätzte),
und wo die Site ihn entscheiden lässt, gibt er außerdem frei, was passt, und nimmt zurück, was gegen die Regeln
verstößt. Der Dienst kann sich irren, und ein geschickter Text kann ihn täuschen: Was er durchließ, bleibt deine
Verantwortung, und die Meldungen der Besucher helfen dir, es zu finden.

Auch ein Plugin der Site kann die Kommentare prüfen: Was es fand, steht unter dem Kommentar (*Das Plugin … hält ihn für
Spam* oder *findet nichts daran auszusetzen*), und was es für Spam hält, lehnt es ab (*Entschieden von dem Plugin …*),
wie der KI-Dienst. Kommentare, die mit einer Site aus WordPress kamen, erscheinen als *Entschieden von dem Import der
Site*, wo die Person, die sie importierte, die Kommentare moderiert; hat sie jemand anderes importiert, warten sie auf
dich wie neue.

## 4. Seiten bearbeiten

### Der Editor

Der Editor einer Seite hat oben den Weg zurück in ihren Ordner, ihren Titel und die Knöpfe. Darunter stehen in einer
Zeile ihr Pfad und ihr Stand: **Gespeichert**, **Entwurf, noch nicht gespeichert** oder, wenn eine Änderung gerade nicht
in den Entwurf kam, **Noch nicht im Entwurf**; daneben, ob die Seite live ist, wie sie gespeichert ist (siehe
[Aus dem Editor veröffentlichen](#aus-dem-editor-veröffentlichen)); wo die Live-Server die Besuche zählen, auch, wie oft
die Seite in den letzten 30 Tagen aufgerufen wurde, ein Link zu ihren Aufrufen, Besuchern und Besuchen Tag für Tag
(siehe [Statistik](#statistik-wie-die-site-besucht-wird)); dann ihre Sprachen und ihre Aufgaben. Die Knöpfe:

![Der Editor eines Artikels: oben Titel, Pfad, Zustand und Sprachversionen, ein offener Kommentar und die Buttons; darunter links das Formular und rechts die Vorschau des gespeicherten Stands, in der die Wörter des Kommentars markiert sind.](images/de/editor.webp)

* **In der Seite bearbeiten**: die Seite in ihrem echten Aussehen (siehe [Direkt in der Seite
  bearbeiten](#direkt-in-der-seite-bearbeiten)),
* **Vorschau**: blendet die Vorschau neben dem Formular ein und aus (wo sie dort nicht hinpasst, ist sie ein Reiter,
  siehe unten),
* **Barrierefreiheit**: was Menschen mit Behinderungen die Seite erschwert, mit seiner Zahl (siehe
  [Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)),
* **Mehr ▾**: Duplizieren, Kopieren, Umbenennen, Verlauf (siehe [Kapitel
  7](#7-kopieren-verschieben-löschen-zurücknehmen)), einen Vorschau-Link (siehe [Vor dem Veröffentlichen
  zeigen](#vor-dem-veröffentlichen-zeigen-vorschau-links)) und zuletzt **Löschen** (siehe [Löschen](#löschen)),
* die Pfeile **Rückgängig** und **Wiederholen**, **Verwerfen**, **Speichern** und **Veröffentlichen …** (siehe
  [Aus dem Editor veröffentlichen](#aus-dem-editor-veröffentlichen)). Auf dem Handy, und in einem Fenster,
  das zu niedrig ist, damit der Kopf des Editors stehen bleibt, stehen sie in einer Leiste am Fuß des Fensters, damit du
  speicherst, ohne zurück nach oben zu scrollen.

Darunter wählst du zwischen **Formular** und **YAML**, die oben stehen bleiben, während das Formular scrollt. Die
Vorschau rechts zeigt die Seite mit deinem Entwurf; den Griff zwischen Formular und Vorschau kannst du ziehen, um die
Breite aufzuteilen (ein Doppelklick stellt sie zurück). Wo das Fenster breit genug für beide ist, scrollt das Formular
für sich, mit seinem Scrollbalken daneben, und die Vorschau bleibt neben ihm stehen:

* **Mit dem Formular scrollen**, über der Vorschau, lässt die Vorschau dem Formular folgen: Was oben im
  Formular steht, steht oben in der Vorschau, das Element, an dem du arbeitest, neben seiner Karte. Der Browser merkt
  sich die Wahl.
* **Ein Klick in die Vorschau** führt zu seiner Stelle im Formular: zum Feld eines Textes, einer Überschrift oder eines
  Bildes oder zur Karte des Elements, die kurz markiert wird; ihr Eingabefeld bekommt den Cursor. Ein Link, den du dort
  anklickst, lässt die Seite in der Vorschau; mit gedrückter Strg-Taste (auf dem Mac ⌘) öffnet er sich wie ein Link.

Wo das Fenster für die Vorschau neben dem Formular zu schmal ist, etwa auf einem Tablet oder dem Handy, ist die
Vorschau ein dritter Reiter neben **Formular** und **YAML**, an Stelle des Knopfs **Vorschau** oben. **Vorschau** zeigt
die Seite mit deinem Entwurf an Stelle des Formulars; ein Klick auf eine Stelle darin führt zurück ins Formular, zu
dieser Stelle.

Neben dem Formular ist die Vorschau oft so schmal wie ein Handy, und die Site zeigt dort ihr schmales Layout. Die vier
Knöpfe oben rechts über der Vorschau wählen, wie breit sie die Seite zeichnet: **Passend** so breit wie die Vorschau,
**Handy** 390 Pixel, **Tablet** 768 und **Desktop** 1280 (ihre Namen erscheinen, wenn du auf sie zeigst). Wo die
Vorschau schmaler ist, wird die Seite verkleinert, damit du ihr ganzes Layout siehst; ein Klick in sie und das
Mitscrollen mit dem Formular funktionieren wie sonst. Der Browser merkt sich die Wahl.

![Die Vorschau in Desktop-Breite: der Artikel verkleinert, mit der Seitenleiste der Startseite daneben, und darüber die vier Knöpfe Passend, Handy, Tablet und Desktop.](images/de/preview-desktop.webp)

### Entwurf, Speichern, Verwerfen

* **Alles, was du änderst, landet in deinem Entwurf**, kurz nach dem letzten Tastendruck und sofort, wenn du ein Feld
  verlässt. Die Vorschau folgt jeder Änderung. Niemand außer dir sieht den Entwurf.
* **Speichern** (Strg+S, auf dem Mac ⌘+S) macht den Entwurf zur Seite. Jetzt sieht ihn die Redaktion; live ist er erst
  nach dem Veröffentlichen.
* **Verwerfen** wirft den Entwurf weg und kehrt zur gespeicherten Seite zurück.
* **Rückgängig** (Strg+Z, auf dem Mac ⌘Z) nimmt deine letzte Änderung zurück, einen Schritt nach dem anderen;
  **Wiederholen** (Strg+Y oder Strg+Umschalt+Z, auf dem Mac ⇧⌘Z) macht sie wieder. Ein Schritt ist, was du bis zu einer
  Pause getippt hast, ein Element hinzugefügt, verschoben oder gelöscht, eine Einstellung. In einem Eingabefeld macht
  Strg+Z wie gewohnt dein Tippen rückgängig, im Fließtext und außerhalb der Felder einen Schritt. Die Schritte bleiben,
  bis du speicherst oder verwirfst, auch wenn du die Seite schließt und wiederkommst oder zwischen Formular und Seite
  wechselst; Camus behält die letzten 100.
* **Machst du alle Änderungen rückgängig**, sodass der Entwurf der Seite wieder gleicht, ist er von selbst weg.
* **Verlässt du den Editor** mit einem Entwurf, fragt Camus: **Entwurf behalten**, **Verwerfen** oder **Bleiben**. Mit
  „Meine Entwürfe künftig immer behalten, ohne zu fragen“ (oder der Einstellung unter **Mein Konto**) fragt er nicht
  mehr.
* **Entwürfe** listet alle deine Entwürfe, mit ihrer letzten Änderung: dort bearbeitest, speicherst oder verwirfst du
  jeden.

Derselbe Entwurf gilt im Formular und beim Bearbeiten in der Seite: Du kannst zwischen beiden wechseln.

### Wenn jemand anderes an derselben Seite arbeitet

Nichts wird gesperrt: Alle können gleichzeitig an einer Seite arbeiten, und jede Person hat ihren eigenen Entwurf. Unter
dem Titel nennt der Editor, wer die Seite sonst noch offen hat („Anna hat diese Seite offen“), wer sie gerade ändert und
wer ungespeicherte Änderungen daran hat, während er weg ist. Beim Bearbeiten in der Seite nennt sie die Leiste.

Speichert jemand die Seite, während du sie offen hast:

* **Ohne eigene Änderungen** zeigt der Editor die Seite so, wie sie jetzt gespeichert ist, und sagt dir, wer sie
  gespeichert hat.
* **Mit eigenen Änderungen** bleiben diese. Ein Hinweis über dem Formular sagt, wer gespeichert hat; **Was hat sich
  geändert?** zeigt die fremden Änderungen Feld für Feld (oder im YAML Zeile für Zeile), und **Zusammenführen …** setzt
  deinen Entwurf und den anderen zusammen und speichert.

Hat jemand die Seite gespeichert, seit dein Entwurf begann, fragt auch **Speichern**, nennt, wer es war, und zeigt, was
sich geändert hat:

* **Zusammenführen …** setzt deinen Entwurf und die Änderungen der anderen Person zusammen. Was nur sie geändert hat,
  kommt hinzu, ein Text, den ihr beide in verschiedenen Zeilen geändert habt, behält beide Änderungen, und wo ihr beide
  dasselbe geändert habt, wählst du, welche Fassung bleibt (bei einer Passage eines Texts auch beide, deine zuerst).
  Beim Bearbeiten in der Seite speichert **Zusammenführen** sofort, wo nichts zu wählen ist; sonst öffnet es das
  Formular, in dem du wählst.
* **Entwurf trotzdem speichern** ersetzt die ganze Seite durch deinen Entwurf: Die Änderungen der anderen Person gehen
  verloren, und sie erfährt davon.

Hast du die Seite in zwei Fenstern offen und eines hat den Entwurf geändert, fragt das andere, ob es neu laden
oder **Meine Fassung behalten** soll.

Speichert jemand die Seite über Änderungen von dir, ohne sie gesehen zu haben, oder führt zusammen und behält bei einem
Feld, das du geändert hast, die andere Fassung, erfährst du davon: im Editor der Seite (ein Hinweis über dem Formular,
ein Chip in der Leiste beim Bearbeiten in der Seite) und in der Karte **Deine Änderungen überschrieben** auf dem
Dashboard. Sie sagt, wer es war, wann und welche deiner Änderungen verloren sind; **Mit deiner Fassung vergleichen**
zeigt deine Fassung neben der Seite jetzt, wo ihr Verlauf sie behält. **OK** beendet den Hinweis. Außerdem bekommst du
eine E-Mail, außer du schaltest „Seiten, auf denen jemand meine Änderungen überschrieben hat“ unter **Mein Konto** ab.

### Das Formular

Das Formular zeigt die Felder des Seitentyps, jedes mit seiner Beschriftung und einem Hilfetext darunter; ein Sternchen
`*` heißt Pflichtfeld. Die Felder sind passende Eingaben: ein Datumsauswähler für ein Datum, ein Auswahlmenü für eine
Auswahl und Kästchen zum Ankreuzen für eine Auswahl von mehreren, ein Ankreuzfeld für Ja/Nein, Eingaben für eine
Uhrzeit, eine E-Mail-Adresse und eine Telefonnummer, der Code einer Farbe mit einem Farbwähler daneben, ein
Schieberegler für einen Bereich mit seiner Zahl daneben (**Leeren** nimmt die Zahl wieder weg), ein Auswahldialog für
ein Bild, eine Seite oder einen Ordner, ein Feld für Schlagwörter (durch Kommas getrennt, mit Vorschlägen). Was nicht
zum Feld passt, eine Adresse ohne @, eine Farbe, die keine ist, oder eine Zahl über der größten erlaubten, steht schon
beim Tippen darunter. Ein leeres Datum oder eine leere Uhrzeit zeigt **nicht gesetzt**, und das **×** neben einem
gesetzten leert es wieder; so auch in der Seite und in den Dialogen.

* **Metadaten**: Angaben über die Seite statt Inhalt: das **Datum** (es sortiert Listen), die **Beschreibung für
  Suchmaschinen**, **Vor Suchmaschinen verbergen**, bei Artikeln **Autor** und **Schlagwörter**.
* **Weitere Felder**: was die Datei enthält, aber der Typ nicht beschreibt; **+ Feld** legt ein neues an.
* **Typ**: oben im Formular lässt sich der Typ einer Seite wechseln. Felder, die der neue Typ nicht kennt, bleiben unter
  **Weitere Felder** erhalten.

Ein Typ mit vielen Feldern kann sein Formular für dich aufbauen:

* **Reiter** über den Feldern ordnen sie, etwa das Angebot und die Bewerbung. Ein Reiter zeigt, wie viele Probleme seine
  Felder haben, damit nichts in einem Reiter unbemerkt bleibt, den du nicht ansiehst; ein Problem, das du in den
  Prüfungen der Seite wählst, öffnet seinen Reiter. Die Pfeiltasten gehen von Reiter zu Reiter, und das Formular behält
  den gewählten Reiter, solange der Browser-Tab offen ist. Das Formular eines Eintrags einer Liste und die Metadaten
  können eigene Reiter haben.
* Manche Felder stehen **nebeneinander**, etwa der Ort neben der Art der Stelle; auf einem schmalen Bildschirm stehen
  sie untereinander.
* Manche Felder erscheinen **nur, wenn ein anderes einen bestimmten Wert hat**: die Wochenstunden nur bei Teilzeit, die
  Bewerbungsfrist nur, solange Bewerbungen offen sind. Ein Feld, das nicht erscheint, wird nicht geprüft, und was du
  hineingeschrieben hast, bleibt: Es ist wieder da, sobald der andere Wert es ist.
* Ein Text kann eine **Länge** haben (höchstens 160 Zeichen etwa), die ein Zähler darunter beim Tippen zeigt, und eine
  **Form**, die er haben muss, etwa zwei Buchstaben, einen Bindestrich und vier Ziffern für eine Kennung. Das Problem
  steht unter dem Feld, und das Veröffentlichen prüft es.

### Listen von Einträgen

Manche Typen haben eine Liste von Einträgen, jeder mit eigenen Feldern: etwa die Mitglieder eines Vorstands, jedes mit
Namen, Rolle und Foto, oder die Stationen einer Führung. Im Formular ist jeder Eintrag eine Karte, die ihn mit seinen
ersten Texten nennt; ein Klick öffnet seine Felder. **Eintrag hinzufügen** hängt einen neuen ans Ende an, die Pfeile
verschieben einen Eintrag nach oben und unten, sein Griff zieht ihn (oder verschiebt ihn, angeklickt, mit den
Pfeiltasten), und der Papierkorb löscht ihn nach einer Rückfrage. Wo die Einträge kurze Felder haben, zeigt
**Tabellenansicht** die Liste als Tabelle, eine Zeile je Eintrag; die übrigen Felder öffnen sich unter der Zeile. Das
Formular behält die Ansicht, die du gewählt hast.

![Eine Liste von Einträgen im Formular: die Mitglieder eines Vorstands als Karten, die erste geöffnet mit ihren Feldern Name und Amt, daneben die Vorschau, die die Mitglieder als Tabelle zeigt.](images/de/entries.webp)

In der Seite hat jeder Eintrag beim Darüberfahren eine eigene Leiste, wie die Inhaltselemente: ihn verschieben, alle
seine Felder in einem kleinen Formular ändern oder ihn löschen; **Eintrag hinzufügen** am Ende der Liste fügt einen an.
Seine Texte tippst du dort, wo sie stehen.

Manche Typen halten Felder, die zusammengehören, in einer Gruppe, etwa die Straße, den Ort und die Öffnungszeiten einer
Geschäftsstelle. Im Formular stehen sie zusammen unter der Bezeichnung der Gruppe, durch eine Linie abgesetzt; in der
Seite änderst du jedes dort, wo es steht, und das kleine Formular eines Eintrags enthält die Felder einer Gruppe. Eine
Gruppe, deren Felder alle leer sind, bleibt aus der Seite heraus; sobald eines einen Wert hat, werden ihre Pflichtfelder
verlangt.

Ein Eintrag oder eine Gruppe kann auch eigene Inhaltselemente haben, etwa einen Text und eine Schaltfläche eines
Ausschusses. In der Seite stehen sie im Eintrag mit ihren Leisten, wie die der Seite: **Element hinzufügen** darunter
fügt eines der Elemente an, die das Feld erlaubt, und du verschiebst sie, auch in einen anderen Eintrag oder auf die
Seite, änderst und löschst sie wie auf der Seite selbst. Das kleine Formular eines Eintrags lässt sie aus; im Formular
findest du sie unter den Feldern des Eintrags.

### Fließtext formatieren

Ein Fließtextfeld (etwa **Text** eines Artikels) bearbeitest du so, wie es aussieht, im Formular genauso wie in der
Seite. **Enter** beginnt einen neuen Absatz, und am Anfang eines Absatzes getippt macht

* `## ` ihn zur Überschrift, `### ` zur Unterüberschrift,
* `> ` zum Zitat,
* `- ` zu einem Punkt einer Liste, `1. ` zu einem Punkt einer nummerierten Liste (sie beginnt mit der Zahl, die du
  schreibst).

Die Leiste über dem Absatz macht dasselbe mit Knöpfen und verschiebt oder löscht ihn. **Tab** rückt einen Punkt einer
Liste in den Punkt davor, **Umschalt+Tab** wieder heraus. **Umschalt+Enter** bricht die Zeile im selben Absatz um (eine
Anschrift, die Zeilen eines Gedichts).

Im Text markieren die Knöpfe der Leiste (oder die Tasten) eine Auswahl:

| Auszeichnung | Schreibweise | Taste |
|---|---|---|
| fett | `**fett**` | Strg+B |
| kursiv | `_kursiv_` | Strg+I |
| durchgestrichen | `~~durchgestrichen~~` | Strg+Umschalt+X |
| hervorgehoben | `==hervorgehoben==` | Strg+Umschalt+H |
| Code | `` `Code` `` | Strg+E |
| hochgestellt | `m^2^` | Strg+. |
| tiefgestellt | `H~2~O` | Strg+, |

Eine Auszeichnung gilt immer für ganze Wörter: Beginnt deine Auswahl mitten in einem Wort, nimmt sie das ganze. Darum
bleiben `Künstler*innen` oder `snake_case` so stehen, wie sie sind. Hoch- und Tiefgestelltes markiert genau, was du
ausgewählt hast, auch einen Teil eines Worts: m², CO₂, 1ᵉʳ. Auf dem Mac gilt ⌘ statt Strg.

**Sprache der Passage** in der Leiste markiert ein Wort oder eine Passage in einer anderen Sprache als die Seite: Wähl
sie im Menü, und Screenreader lesen sie in dieser Sprache vor („Wir sagen bonjour“, ein Zitat auf Französisch). Der Text
hält sie als `[bonjour]{lang=fr}`; **Die Sprache der Seite** im Menü nimmt sie wieder weg.

Die Datei hält den Text als einfachen Text, so wie ihn der Reiter **YAML** zeigt: eine Leerzeile zwischen Absätzen,
`## ` vor einer Überschrift, eine Liste in einem Punkt so weit eingerückt, wie der Text des Punkts beginnt, und die
Auszeichnungen wie in der Spalte „Schreibweise“.

Text, den du aus Word, LibreOffice, Google Docs oder einer Webseite kopierst, behält beim Einfügen seine Überschriften,
Listen, Tabellen, Zitate, Zeilenumbrüche, Auszeichnungen und Links; Farben, Schriften und Unterstreichung kommen nicht
mit, Bilder auch nicht.

### Tabellen

Eine Tabelle schreibt man eine Reihe je Zeile, die Zellen durch `|` getrennt. Eine Zeile aus Strichen unter der ersten
Reihe macht sie zum Kopf; ein Doppelpunkt darin richtet die Spalte aus: `:-:` zentriert, `--:` rechts.
Gleichheitszeichen statt Strichen in ihrer ersten Zelle machen die erste Spalte zum Kopf jeder Reihe, wo sie benennt,
worum es in der Reihe geht; eine Zeile, die mit `: ` beginnt, über der Tabelle ist ihre Beschriftung, die sagt, was die
Tabelle enthält. Screenreader nennen die Köpfe mit jeder Zelle und lesen die Beschriftung zuerst.

```
: Öffnungszeiten
| Tag | Zeit |
|===|--:|
| Montag | 18 Uhr |
```

Eine Tabelle füllst du Zelle für Zelle aus: **Tab** geht in die nächste Zelle (nach der letzten beginnt eine neue
Reihe), **Enter** in die Zelle darunter; Enter in einer leeren letzten Reihe verlässt die Tabelle. Steht die
Einfügemarke in einer Tabelle, hat die Leiste Knöpfe, um eine Zeile oder Spalte einzufügen, sie zu löschen, für die
**Kopfzeile**, die **Kopfspalte** und die **Beschriftung der Tabelle** und um die Spalte **auszurichten**. **Block
hinzufügen** → **Tabelle** beginnt eine neue, der Knopf **Tabelle** in der Leiste macht einen Absatz oder eine Liste zur
Tabelle. Eine Tabelle, die du aus Word, Google Docs oder einer Webseite kopierst, bleibt eine Tabelle.

### Links und Sprungmarken

**Link** (Strg+K) macht die Auswahl zum Link. Der Dialog schlägt die Seiten der Site vor und versteht auch eine
Webadresse, eine E-Mail-Adresse oder eine Telefonnummer; **Seite wählen** findet eine Seite nach Ordnern oder mit einer
Suche. Ein Link kann führen

* zu einer Seite der Site: `[Programm](ref:/programm)`, auch zu einer Stelle darin: `ref:/programm#juli`,
* zu einer Datei der Site (`ref:/media/flyer.pdf`) oder der [Bibliothek](#die-bibliothek) (`lib:/media/satzung.pdf`),
* zu einer Webadresse, `mailto:` oder `tel:`,
* zu einer Stelle auf derselben Seite: `#name`.

`{target=_blank}` direkt hinter einem Link öffnet ihn in einem neuen Tab. Eine **Sprungmarke** setzt du mit `{#name}`
am Ende eines Absatzes oder einer Überschrift, oder mit dem Knopf **#**.

Den Text eines Links änderst du, indem du ihn auswählst und überschreibst: Der neue Text bleibt im Link, bis du die
Einfügemarke bewegst, zum Beispiel mit der Pfeiltaste **→**. Was du direkt hinter einem Link tippst, gehört nicht dazu.

**Verweise mit `ref:` sind sicher:** Verschiebst du die Zielseite, zieht der Link mit; löschen lässt sie sich nicht,
solange er da ist, und ein Link auf eine fehlende Seite oder Sprungmarke hält das Veröffentlichen auf. Schreibe Links
auf eigene Seiten deshalb immer mit `ref:` (der Dialog tut das), nie als volle Adresse.

### Stile

Farben und Größen kommen aus dem Theme der Site, als **Stile**: So behält die Site ihr Design. **Absatzstil** gibt dem
Absatz, der Überschrift oder dem Zitat mit der Einfügemarke einen Stil, **Textstil** dem ausgewählten Text (ohne Auswahl
dem Wort an der Einfügemarke). Beide sind Menüs in der Leiste über einem Absatz; der im Menü abgehakte Stil ist der
aktuelle, und **Kein Stil** oder ihn noch einmal zu wählen nimmt ihn weg. Jedes Theme hat diese:

| Absatzstil | geschrieben | | Textstil | geschrieben |
|---|---|---|---|---|
| Einleitung (größer) | `{.lead}` | | Akzentfarbe | `[Text]{.accent}` |
| Hinweis (ein Kasten) | `{.note}` | | Groß | `[Text]{.large}` |
| Warnung (ein Kasten) | `{.warning}` | | Klein | `[Text]{.small}` |
| Kleingedrucktes | `{.small}` | | | |
| Zentriert | `{.center}` | | | |

Das Theme kann eigene hinzufügen und diese auf seine Art zeigen. Ein Absatzstil steht am Ende des Absatzes, auch neben
einer Sprungmarke: `{#juli .lead}`; ein Textstil um den Text, auch ein Link kann einen haben:
`[Tickets](ref:/tickets){.accent}`. Enter am Ende eines Absatzes mit Stil beginnt einen neuen ohne ihn. Eine Liste hat
keinen Stil.

### Sonderzeichen

Manche Zeichen haben keine eigene Taste und entscheiden doch, wo eine Zeile umbrechen darf. Sie gehen im Formular und in
der Seite gleich, und sie bleiben beim Speichern, was sie sind:

| Zeichen | wofür | Mac | Windows | Linux |
|---|---|---|---|---|
| geschütztes Leerzeichen | hält zwei Wörter in einer Zeile: 10 km, S. 5, Frau Müller | ⌥ Wahltaste+Leertaste | Alt+0160 | Strg+Umschalt+U, `a0`, Leertaste |
| Leerzeichen ohne Breite | erlaubt dort einen Umbruch in einem langen Wort oder einer Adresse, ohne Bindestrich | Zeichenübersicht: `200B` | Zeichentabelle: U+200B | Strg+Umschalt+U, `200b`, Leertaste |
| weicher Trennstrich | erlaubt dort die Trennung eines langen Worts, mit Bindestrich | Zeichenübersicht: `00AD` | Alt+0173 | Strg+Umschalt+U, `ad`, Leertaste |
| Halbgeviertstrich – | Bereiche und Einschübe: 10–12 Uhr | ⌥ Wahltaste+Bindestrich | Alt+0150 | Strg+Umschalt+U, `2013`, Leertaste |
| Geviertstrich — | Gedankenstrich im englischen Satz | ⌥ Wahltaste+Umschalt+Bindestrich | Alt+0151 | Strg+Umschalt+U, `2014`, Leertaste |

Unter Windows tippst du die Ziffern von Alt+… auf dem Ziffernblock, während du Alt hältst. Die **Zeichenübersicht** auf
dem Mac öffnet sich mit Ctrl+⌘+Leertaste (oder 🌐+E): Suche nach dem Code und doppelklicke das Zeichen. Die
**Zeichentabelle** unter Windows ist `charmap` im Startmenü: Unter **Erweiterte Ansicht** findet **Gehe zu Unicode** den
Code; **Auswählen**, **Kopieren** und einfügen.

Im Text sind diese Zeichen schwer zu sehen: Ein geschütztes Leerzeichen sieht aus wie ein Leerzeichen, ein Leerzeichen
ohne Breite und ein weicher Trennstrich sind gar nicht zu sehen (der Trennstrich nur dort, wo er das Wort trennt). Um
eins loszuwerden, markiere über die Stelle hinweg und tippe den Text neu. Ein geschütztes Leerzeichen neben einem
normalen, oder am Anfang oder Ende eines Absatzes, zählt als normales Leerzeichen: Solche setzen Browser beim Tippen von
selbst.

### Das YAML

**YAML** zeigt die Datei der Seite, wie sie ist: für alle, die gern direkt im Text arbeiten, oder für Felder, die das
Formular nicht kennt. Du wechselst ohne Verlust zwischen Formular und YAML. Kommentare (`# …`) in der Datei bleiben beim
Speichern aus dem Formular erhalten; hast du im YAML Kommentare geändert und wechselst ins Formular, warnt Camus, dass
diese Änderungen verloren gehen. Ein YAML, das keine gültige Seite ist, kommt nicht in den Entwurf, und der Editor sagt,
warum.

### Direkt in der Seite bearbeiten

**In der Seite bearbeiten** (im Editor) und **In Seite** (in der Inhalte-Ansicht) öffnen die Seite in ihrem echten
Aussehen, unter ihrer echten Adresse. Ein Klick in Überschrift, Kurzbeschreibung oder Text genügt, und du tippst. Links
in der Seite führen ganz normal zu anderen Seiten, die du ebenso bearbeiten kannst.

![Bearbeiten in der Seite: die Seite in ihrem echten Aussehen mit einem Button, der über ihrer Bühne einen Block hinzufügt, und unten die Leiste des Editors: ob die Seite live ist, die Bildschirmgrößen, Rückgängig und Wiederholen, Speichern, Veröffentlichen, das Menü Mehr und das Auge.](images/de/in-page.webp)

* **Die Leiste unten** zeigt den Stand deines Entwurfs und daneben, ob die Seite live ist: **Live wie gespeichert**,
  **Änderungen noch nicht live**, **Noch nie veröffentlicht**, **wartet auf Freigabe**, **geht am … live** oder **wird
  veröffentlicht**. Sie hat **Rückgängig** und **Wiederholen** (Strg+Z und Strg+Y, hier auch in den Feldern),
  **Speichern** (Strg+S) und **Veröffentlichen …** (siehe [Aus dem Editor
  veröffentlichen](#aus-dem-editor-veröffentlichen)). Der Umschalter **Entwurf | Gespeichert** zeigt die gespeicherte
  Seite zum Vergleich.
* **Das Auge** am Ende der Leiste, **Ansicht ohne Bearbeiten**, blendet alles aus, und ein kleiner Knopf **Bearbeiten**
  unten rechts holt es zurück.
* **Mehr ▾** (auf dem Smartphone die drei Punkte) hat, was du seltener brauchst: **Im Formular öffnen**,
  **Seiteneinstellungen …** (siehe unten), **Vorschau-Link …** (siehe [Vor dem Veröffentlichen
  zeigen](#vor-dem-veröffentlichen-zeigen-vorschau-links)), **Verlauf**, **Kommentare** (siehe [Kommentare an einem Feld
  oder einer Textstelle](#kommentare-an-einem-feld-oder-einer-textstelle)), **Barrierefreiheit** und **Entwurf
  verwerfen**. Eine Zahl daran sagt, dass die Prüfung der [Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)
  etwas gefunden hat, rot, wo ein Fehler dabei ist. Wo die Leiste keinen Platz für den Umschalter **Entwurf |
  Gespeichert** hat, steht auch **Gespeicherte Seite ansehen** im Menü.
* **Tablet und Smartphone:** Der Umschalter **Desktop | Tablet | Smartphone** in der Leiste (ohne Bearbeiten neben dem
  Knopf **Bearbeiten**) zeigt die Seite so breit wie auf einem Tablet oder Smartphone, in einem Rahmen über der Seite.
  Du bearbeitest sie dort wie im ganzen Fenster; die Leiste steht unter dem Rahmen. **Desktop** oder Esc holt das
  ganze Fenster zurück, mit deinen Änderungen. Auf dem Smartphone selbst fehlt der Umschalter.
* **Text** bearbeitest du im Blockeditor: Enter teilt einen Absatz, Rücktaste am Anfang verbindet ihn mit dem davor,
  `## `, `### `, `> `, `- ` oder `1. ` am Anfang wandeln ihn um, Umschalt+Enter bricht die Zeile um. In einer Liste
  rückt Tab einen Punkt in die Liste des Punkts davor und Umschalt+Tab wieder heraus; Enter in einem leeren Punkt
  beendet die Liste. Die Leiste über einem Absatz wandelt ihn um, verschiebt ihn, löscht ihn und hat die Knöpfe für
  Auszeichnungen, Link, Sprungmarke und die [Stile](#stile), in einer [Tabelle](#tabellen) die für ihre Reihen und
  Spalten. Die Sprechblase darin kommentiert die Wörter, die du gewählt hast, und wo die Site den KI-Dienst zum
  Schreiben nutzt, schreibt und überarbeitet das Funkel-Symbol daneben den Absatz (siehe [Kapitel
  10](#10-ki-unterstützung)). Auch der Titel und andere kurze Texte haben eine kleine Leiste mit beidem; Alt+F10 führt
  vom Text in die Leiste, Esc zurück. **Block hinzufügen** am Ende des Textes hängt einen an: Sein Menü hat die Arten.
* **Ein Bild** und seine **Bildbeschreibung** änderst du zusammen: Ein Klick auf das Bild öffnet ein kleines Formular
  mit beidem. **Anderes Bild wählen** führt in die Bildauswahl mit Suche und Schlagwörtern; dort fügt **Hochladen** ein
  neues hinzu (siehe [Hochladen](#hochladen)). Nach einem Wechsel fragt das Formular, ob die Beschreibung noch passt,
  und **Übernehmen** legt beides in den Entwurf. Eine Bilddatei, die du von deinem Rechner auf das Bild ziehst, wird
  hochgeladen und steht im selben Formular. Ein Bild ohne eigene Beschreibung, etwa auf einer Karte oder einer Bühne,
  wählst du sofort. In einer Übersetzung (siehe [Kapitel 9](#9-inhalte-in-mehreren-sprachen)) ändert ein Klick die
  Beschreibung in ihrer Sprache; das Bild selbst änderst du im Original.
* **Womit du ein Bild beschreiben kannst**, steht im selben Formular unter seiner Beschreibung: die Beschreibung aus den
  Angaben der Datei, mit **Aus den Medien übernehmen**, und, wo die Site den KI-Dienst dafür nutzt (siehe [Kapitel
  10](#10-ki-unterstützung)), **Beschreibung vorschlagen**. Eine Seite in einer anderen Sprache zeigt außerdem die
  Beschreibung ihres Originals, sonst die der Medien, mit **Mit dem KI-Dienst übersetzen**. Jeder Knopf schreibt seinen
  Text in das Feld, wo du ihn prüfst und änderst; Strg+Z holt zurück, was dort stand.
* **Ein Datum, eine Uhrzeit, eine Auswahl, ein Link, eine E-Mail-Adresse, eine Telefonnummer, eine Farbe oder ein
  Bereich** öffnen per Klick ein kleines Formular (eine Auswahl von mehreren mit Kästchen zum Ankreuzen, ein Bereich mit
  einem Schieberegler); **Übernehmen** legt den Wert in den Entwurf, und die Seite zeigt ihn gleich so, wie die Website
  ihn zeigt.
* **Autor oder Autorin und die Schlagwörter** eines Artikels öffnen per Klick dasselbe kleine Formular, wo das Theme sie
  zeigt; ein Artikel ohne sie hat beim Bearbeiten einen Platz dafür. Schlagwörter trennst du mit Kommas; während du
  tippst, erscheinen die Schlagwörter der Site als Vorschläge.
* **Seiteneinstellungen …** im Menü **Mehr** enthält, was auf der Seite nicht zu sehen ist: die Beschreibung für
  Suchmaschinen mit der Zahl ihrer Zeichen, **Vor Suchmaschinen verbergen**, **Offline ab** und, wo das Theme sie nicht
  zeigt, Datum, Autor oder Autorin und Schlagwörter. **Übernehmen** legt alles in einem Schritt in den Entwurf. Eine
  Übersetzung hat ihre eigene Beschreibung; was in jeder Sprache gleich ist, steht mit **Original bearbeiten** dabei.
  Ein Typ ohne Metadaten, etwa eine Veranstaltung, hat keine Seiteneinstellungen.
* **Inhaltselemente** haben beim Darüberfahren eine eigene Leiste (siehe [Kapitel 5](#5-inhaltselemente)), und ebenso
  jeder Eintrag einer [Liste von Einträgen](#listen-von-einträgen).

Was sonst nicht in der Seite steht (etwa wer sie sehen darf, oder Felder, die das Theme nicht zeigt), bearbeitest du im
Formular.

### Barrierefreiheit: was Menschen aussperrt

Camus prüft jede Seite darauf, was Menschen mit Behinderungen die Nutzung erschwert: Menschen, die den Bildschirm nicht
sehen und ihn sich vorlesen lassen, die nur die Tastatur nutzen oder nicht hören können. Die Prüfung liest die Seite,
wie Besucher sie bekommen, mit deinem Entwurf. **Barrierefreiheit** im Editor zeigt, wie viel sie im Inhalt findet
(rot, wo ein Fehler dabei ist); ein Klick listet es auf, jeden Fund mit dem, was zu tun ist, und dem Erfolgskriterium
der WCAG 2.1, um das es geht. Bearbeitest du in der Seite, steht die Zahl an **Mehr ▾** in der Leiste, und
**Barrierefreiheit** in diesem Menü hat die Liste. Ein Klick auf einen Fund führt zu seinem Feld oder Inhaltselement.

| Fund | Was zu tun ist |
|---|---|
| **Bild ohne Beschreibung** | beschreib es in der Seite oder in den Angaben der Datei, oder markier es dort als **Nur Schmuck** |
| **Die Beschreibung eines Bildes ist sein Dateiname** | sag, was das Bild zeigt |
| **Linktext, der nichts sagt** | „hier“, „mehr“ oder eine bloße Adresse sagen nicht, wohin ein Link führt: Schreib, was dahinter liegt |
| **Derselbe Linktext für verschiedene Ziele** | lass jeden Text sagen, wohin er führt |
| **Link ohne Text** | gib ihm einen Text oder dem Bild darin eine Beschreibung |
| **Eine Überschrift überspringt eine Ebene** | nimm die nächste Ebene: Nach einer **Überschrift** kommt eine **Unterüberschrift** |
| **Leere Überschrift** | schreib ihren Text oder mach einen Absatz daraus |
| **Tabelle ohne Kopfzeile** | mach die erste Zeile zur Kopfzeile, und die erste Spalte auch, wo sie die Zeilen benennt (siehe [Tabellen](#tabellen)) |
| **Video ohne Untertitel** | lad seine Untertitel als WebVTT-Datei neben das Video, benannt wie es mit ihrer Sprache: `vortrag.de.vtt` für `vortrag.mp4` |
| **Eingebetteter Inhalt ohne Titel** | gib dem Video oder der Karte eine Beschreibung |
| **Feld ohne Beschriftung**, **Schaltfläche ohne Text** | gib dem Feld in einem Formular seine Beschriftung |

* **Fehler** verfehlen das Kriterium; **Warnungen** wahrscheinlich, und du beurteilst sie.
* Was das **Theme** oder eine Erweiterung schreibt, steht auch in der Liste, als solches markiert: um den Inhalt herum
  oder als fester Text eines Inhaltselements („Weiterlesen“ unter einem Anreißer). Dort kannst du es nicht ändern; die
  Administration bringt es ins Theme. Es zählt nicht mit.
* Die [Hinweise](#hinweise) nennen jede Seite mit Funden in ihrem Inhalt, und der Dialog beim Veröffentlichen nennt sie
  unter den Seiten, die er veröffentlicht. **Bericht zur Barrierefreiheit** in den Hinweisen einer Site lädt herunter,
  was die Prüfung in allen ihren Seiten findet, als CSV-Datei: für ein Audit oder die Erklärung zur Barrierefreiheit
  (siehe [Die Erklärung zur Barrierefreiheit](#die-erklärung-zur-barrierefreiheit)).
* Verlangt eine Site **Barrierefreiheit** (die Administration stellt das unter **Sites** ein), wird eine Änderung an
  einer Seite mit einem **Fehler** im Inhalt nicht veröffentlicht, bis er behoben ist. Warnungen und was das Theme
  schreibt halten sie nie auf, ebenso wenig Seiten, die niemand ändert.
* Die Prüfung findet, was das Markup der Seite zeigt. Ob eine Beschreibung sagt, was das Bild zeigt, oder ob ein Text
  leicht zu lesen ist, kann sie nicht beurteilen; den Kontrast der Farben des Themes zeigen seine Einstellungen (siehe
  [Kapitel 13](#13-die-einstellungen-einer-site)).

## 5. Inhaltselemente

Eine Seite vom Typ **Seite**, und ein **Artikel** unter seinem Text, lässt sich aus Bausteinen zusammensetzen, den
**Inhaltselementen**:

![Der Dialog, der ein Inhaltselement hinzufügt: ein Suchfeld und die Elemente nach Kategorien (Text, Medien und Dateien, Hervorhebungen), jedes mit einer kurzen Beschreibung dessen, was es zeigt.](images/de/add-element.webp)

| Element | Einstellungen |
|---|---|
| **Text** | ein Fließtext mit Absätzen, Überschriften, Zitaten, Listen und Tabellen |
| **Bild** | das Bild, seine **Bildbeschreibung** und **Bildunterschrift** (leer: die aus den Medien), ein **Format** (auf ein Seitenverhältnis zugeschnitten, um seinen Fokuspunkt) und ein anderes **Format auf schmalen Bildschirmen** |
| **Bild und Text** | ein **Bild** mit seiner **Bildbeschreibung**, ein **Text**, die Seite des Bildes (**Bild auf der Seite** links oder rechts), die **Breite des Bildes** (ein Drittel oder die Hälfte) und ein **Format**. Auf schmalen Bildschirmen steht das Bild über dem Text |
| **Galerie** | eine **Überschrift**, die **Bilder** (2 bis 100) und das **Format** ihrer Kacheln; ein Klick zeigt sie groß, eins nach dem anderen |
| **Video** | eine **Videodatei** der Site (am besten ein MP4, das jeder Browser abspielt; ein MOV vom Handy spielt Safari ab, andere Browser nur, wenn es H.264 enthält), ein **Standbild**, eine **Bildunterschrift** und eine **Beschreibung** für Screenreader. Seine Untertitel sind WebVTT-Dateien neben dem Video, benannt wie es mit ihrer Sprache (`vortrag.de.vtt`, `vortrag.en.vtt` für `vortrag.mp4`): Der Player bietet sie an, die in der Sprache der Seite eingeschaltet; verschoben oder kopiert, nimmt das Video sie mit |
| **Audio** | eine **Audiodatei** der Site (am besten MP3 oder M4A), ein **Titel** über dem Player, eine **Bildunterschrift** und ein **Transkript**: was gesprochen oder gesungen wird, als Text, für alle, die es nicht hören können; Besucher öffnen es unter dem Player |
| **Video von YouTube oder Vimeo** | die **Adresse des Videos**, wie dein Browser sie dort zeigt, eine **Beschreibung**, ein **Standbild** der Site, eine **Bildunterschrift** und ein **Format** (leer: 16:9). Besucher sehen zuerst einen Knopf mit dem Standbild: Erst wenn sie ihn anklicken, wird das Video vom Dienst geladen, der dann vom Besuch erfährt und nicht vorher |
| **Karte** | eine **Beschreibung** („Das Rathaus“), **Breitengrad** und **Längengrad** des Ortes (auf openstreetmap.org die beiden Zahlen am Ende der Adresse, während du ihn dort ansiehst: `#map=17/52.5163/13.3777`), ein **Zoom** (5 ein Land, 12 eine Stadt, 16 ihre Straßen, 19 ein Gebäude), eine **Adresse** neben der Karte und ein **Format**. Wie bei einem Video sehen Besucher zuerst einen Knopf: Erst wenn sie ihn anklicken, wird die Karte von OpenStreetMap geladen, das dann vom Besuch erfährt und nicht vorher |
| **Bühne** | ein großes **Bild** über die Breite der Seite mit **Überschrift**, kurzem **Text** und einem Button darauf (**Beschriftung des Buttons** und **Link des Buttons**), und seine **Höhe**: der Auftakt einer Seite. Der Text steht auf einer dunklen Abschattung, damit er auch auf einem hellen Bild lesbar bleibt |
| **Karten** | eine **Überschrift** und die **Karten**, jede mit Überschrift, kurzem Text, Bild und Link: Die ganze Karte führt dorthin; dazu das **Format der Bilder** (leer: 3:2). In der Seite hat jede Karte eine Werkzeugleiste, und **Eintrag hinzufügen** am Ende fügt eine hinzu |
| **Zitat** | die Worte (**Zitat**), **Wer es gesagt hat**, **Rolle oder Quelle** und ein **Porträt** neben dem Namen |
| **Hinweis** | ein vom Text abgesetzter Kasten: seine **Art** (Hinweis, Tipp, Wichtig oder Warnung, jede mit eigener Farbe), eine **Überschrift** (leer: die Art) und der **Text** |
| **Reiter** | eine **Überschrift** und die **Teile**: Schreib jeden Teil als Überschrift, seinen Namen, mit seinem Text darunter, wie bei Fragen und Antworten. Das **Aussehen**: Reiter nebeneinander oder die Teile untereinander, jeder mit einem Klick geöffnet |
| **Fragen und Antworten** | eine **Überschrift** und die **Fragen und Antworten**: Schreib jede Frage als Überschrift und ihre Antwort darunter. Besucher öffnen eine Antwort per Klick; Suchmaschinen bekommen die Fragen als solche |
| **Person** | **Name**, **Rolle**, **Foto**, **E-Mail**, **Telefon**, ein **Text** und ein **Link** zu einer Seite über die Person: Besucher schreiben und rufen mit einem Klick an |
| **Kennzahlen** | eine **Überschrift** und die **Kennzahlen**, jede mit dem, was sie zählt, etwa „120 · Mitglieder“: groß nebeneinander |
| **Button** | eine **Beschriftung** („Tickets kaufen“), der **Link** (eine Seite oder Datei der Site, eine Webadresse oder mailto:…), das **Aussehen** (in der Akzentfarbe gefüllt oder umrandet) und ob er **Zentriert** steht |
| **Downloads** | eine **Überschrift** und die **Dateien**: Jede steht mit ihrem Titel aus den Medien, ihrer Art und ihrer Größe da, etwa „Anmeldeformular (PDF, 24 KB)“ |
| **Trenner** | eine Linie, drei Punkte oder nur etwas Abstand zwischen Teilen der Seite |
| **Artikelliste** | **Überschrift**, **Ordner**, **Anzahl** (1 bis 50) und **Darstellung** (Karten oder Liste): die neuesten Artikel des Ordners |
| **Eventliste** | wie die Artikelliste, dazu **Anzeige** (Kommende Events oder Archiv) und ein **Text, wenn nichts ansteht** |
| **Seitenliste** | **Überschrift**, **Ordner** (leer: der Ordner dieser Seite), **Typ** (nur Seiten dieses Typs, etwa Stellenangebote), **Reihenfolge** (neueste zuerst, nach Titel oder nach einem Feld, kleinster oder größter Wert zuerst; das Feld dann unter **Feld zum Sortieren**), **Anzahl**, **Darstellung**, **Gelistet bis zum Datum in** (ein Feld mit einem Datum, etwa die Bewerbungsfrist eines Stellenangebots: Eine Seite wird bis zu diesem Tag gelistet, danach nicht mehr, ohne dass jemand sie herausnimmt) und ein **Text, wenn nichts aufzulisten ist**. Beim Tippen bieten Typ und Felder die Namen an, die die Site kennt |
| **E-Mail-Abo** | **Überschrift**, die **Übersicht**, die abonniert wird (sie muss das E-Mail-Abo anbieten), und ein **Text** über dem Feld für die Adresse |
| **Formular** | **Überschrift**, die **Formularseite**, deren Formular es zeigt, und ein **Text** darüber: Besucher senden das Formular dort, wo sie sind (siehe [Formulare](#formulare)) |
| **Spalten** | eine **Aufteilung** (zwei, drei oder vier Spalten, gleich breit oder etwa 2:1) und in jeder Spalte eigene Elemente |

Auf schmalen Bildschirmen stehen Spalten untereinander. Spalten lassen sich einmal verschachteln.

**Anzeige.** Neben seinen eigenen Einstellungen hat jedes Element die seiner Anzeige, im Formular auf einem Reiter
**Anzeige** und in der Seite unter seinen Einstellungen: eine **Sprungmarke**, ein Name wie `anfahrt`, zu dem ein Link
mit `#anfahrt` am Ende führt; einen **Hintergrund**, der es abhebt (eine graue Fläche, eine Fläche in der Akzentfarbe
oder ein Rahmen); und **Sichtbar ab** und **Sichtbar bis**: davor und danach steht das Element nicht auf der Live-Site,
ohne dass jemand es herausnimmt, etwa ein Button für Karten ab dem Beginn des Vorverkaufs oder ein Hinweis auf eine
Schließung bis zu ihrem Ende. In der Seite zeigt ein Element mit Zeiten diese über sich, blass, solange es nicht
angezeigt wird. Wie jede Änderung gelten die Zeiten, sobald sie veröffentlicht sind.

**Muster.** Was viele Seiten zeigen, etwa die Öffnungszeiten oder den Kasten zum nächsten Konzert, hältst du einmal als
**Muster** fest. **Als Muster speichern** an einem Element (im Formular ein Knopf auf seiner Karte, in der Seite einer
in seiner Leiste) fragt nach einem Namen und ob das Muster **Synchronisiert** ist. Von da an bietet der Dialog, der ein
Element hinzufügt, es auf jeder Seite der Site an, unter **Muster** nach den Elementen:

* Ein **synchronisiertes** Muster erscheint auf jeder Seite so, wie das Muster ist. Du änderst es im Muster, das
  **Muster bearbeiten** öffnet, und sobald es veröffentlicht ist, hat jede Seite, die es zeigt, die Änderung. In der
  Seite nennt eine Zeile über ihm das Muster; seine Texte änderst du nicht dort.
* Ein Muster, das **nicht synchronisiert** ist, ist eine Vorlage: Eine Seite, die es einfügt, erhält eine Kopie seiner
  Elemente, die du auf dieser Seite allein änderst.

**Vom Muster lösen** macht aus einem synchronisierten Muster auf einer Seite eine solche Kopie. Die Muster liegen im
Ordner **_patterns** der Site, den Besucher nie sehen; eine Seite in einer anderen Sprache zeigt die Übersetzung des
Musters, wo es eine hat.

**Im Formular** stehen die Elemente unter **Inhaltselemente**: **+ Element** fügt eines am Ende an, das dezente **+**
vor einem Element fügt davor eines ein. Jedes Element ist eine Karte mit seinen Einstellungen, einem Griff und Pfeilen
zum Verschieben und einem Knopf zum Löschen. Am Griff ziehst du eine Karte an eine andere Stelle, auch in eine andere
Spalte; ein Klick auf den Griff gibt sie den Pfeiltasten, bis Escape sie loslässt. Eine andere Aufteilung der Spalten
verliert nie Inhalt: Die Elemente einer wegfallenden Spalte wandern in die letzte.

**In der Seite** zeigt jedes Element beim Darüberfahren eine kleine Leiste: einen Griff zum Ziehen, ein weiteres Element
einfügen, **Einstellungen**, nach oben und unten, löschen. Jede Liste endet mit **Element** (oder, solange sie leer ist,
**Element hinzufügen**); ein neues Element öffnet gleich seine Einstellungen.

**Ein Element hinzufügen.** Im Formular und in der Seite öffnet sich derselbe Dialog: die Elemente, die die Stelle
aufnimmt, als Kacheln mit ihrem Namen und einer Zeile zu jedem, unter ihren Kategorien (**Text**, **Medien und
Dateien**, **Hervorheben**, **Listen**, **Formulare**, **Aufbau** und die, die eine Erweiterung mitbringt), die Elemente
ohne Kategorie unter **Weitere Elemente** und die Muster der Site am Ende unter **Muster**. Die Suche oben behält die
Kacheln, die jedes Wort enthalten, das du tippst, in ihrem Namen, ihrer Zeile oder ihrer Kategorie, gleich ob groß oder
klein und mit oder ohne Akzente: `liste team` findet **Team**. Ein Klick auf eine Kachel fügt ihr Element hinzu; Enter
in der Suche fügt die erste gezeigte Kachel hinzu. Die Pfeiltasten gehen von Kachel zu Kachel, nach oben und unten in
die Reihe darüber oder darunter; Escape schließt den Dialog, ohne etwas hinzuzufügen.

Ein Element mit fehlenden Pflichtangaben lässt sich im Entwurf und gespeichert halten; erst das Veröffentlichen
verlangt, dass alles stimmt.

Ein Element, das im Formular **Ausgemustert** trägt, bietet seine Erweiterung nicht mehr an: Der Dialog lässt es weg,
aber wo eine Seite eines hat, bleibt es, gezeigt und bearbeitet wie bisher. Ein ausgemusterter Typ steht auch unter
**Neue Seite** nicht mehr zur Wahl. Ändert eine Erweiterung ihre Elemente, bringt die Administration, die sie
aktualisiert, die Seiten in ihre neue Form (siehe [Hinweise](#hinweise) für eine Seite, die noch in einer älteren
ist).

## 6. Besondere Seiten

### Navigation

**Navigation** in der Inhalte-Ansicht öffnet das Menü der Site als Liste: eine Zeile je Eintrag, mit Bezeichnung und
Link, die Einträge eines Untermenüs eingerückt darunter.

* **+ Seite …** wählt eine Seite der Site und übernimmt ihren Titel als Bezeichnung; **+ Link** ist für eine Adresse
  außerhalb der Site.
* **↑ ↓** verschieben einen Eintrag, **→** macht ihn zum Untermenü des Eintrags darüber, **←** holt ihn heraus; dasselbe
  geht mit den Pfeiltasten auf dem Griff **⋮⋮** oder durch Ziehen am Griff.
* Jede Zeile sagt, was ihr fehlt: eine Bezeichnung, ein Link oder eine Seite unter der Adresse.

Die Vorschau zeigt die Startseite mit deinem Entwurf des Menüs. Das Menü hat eine Ebene Untermenüs. Im Theme Stage
steht jeder Eintrag in einer Zeile; passen nicht alle neben den Namen der Site, klappt das Menü wie auf dem Handy in
seinen Knopf.

### Die 404-Seite

Die Zeile **404-Seite** im obersten Ordner zeigt, was Besucher sehen, wenn sie eine Adresse aufrufen, die es nicht gibt.
Ohne eigene zeigt Camus eine eingebaute; **Anpassen** macht daraus eine eigene Seite, die du wie jede andere bearbeitest
und veröffentlichst.

Auf einer Site mit Suchseite stehen im Suchfeld der 404-Seite schon die Wörter der Adresse, die Besucher aufgerufen
haben, etwa *jazz night* für `/programm/jazz-night`: Ein Klick auf **Suchen** findet die Seite, wenn sie umgezogen ist
oder die Adresse einen Tippfehler hat. Das Theme Stage zeigt die Suche unter dem Text der Seite.

### Die Suchseite

Eine Seite vom Typ **Suchseite** gibt der Website eine Suche: Besucher tippen ein Wort und bekommen die Seiten, die es
enthalten, die besten zuerst, die gefundenen Wörter markiert. Sobald eine Site eine hat (anlegen wie jede Seite, etwa
als `/suche`), zeigt jede Seite der Site oben ein Suchfeld, das schon beim Tippen Seiten vorschlägt. Ihre Felder: eine
**Einleitung**, **Treffer pro Seite** und der **Text, wenn nichts gefunden wird**. Auf einer Site in mehreren Sprachen
übersetzt du sie, und jede Sprache hat ihre eigene Suche.

Die Suche findet, was veröffentlicht ist; eine Änderung taucht also nach dem nächsten Veröffentlichen in ihr auf. Sie
lässt Weiterleitungen und vor Suchmaschinen verborgene Seiten aus und zeigt geschützte Seiten nur Besuchern, die sie
sehen dürfen.

Sie findet auch die Dokumente der Site, nach dem Text darin: PDFs, Word- und PowerPoint-Dateien und die von LibreOffice,
wo immer sie in der Site liegen (nicht die der Bibliothek). Ein Treffer nennt das Dokument mit dem **Titel** aus seinen
Angaben (siehe [Angaben zu einer Datei](#angaben-zu-einer-datei)), sonst mit dem Namen der Datei, und sagt sein Format
(**PDF**). Ein Dokument mit **Nutzbar bis** wird ab dem Tag danach nicht mehr gefunden, eines in einem geschützten
Ordner nur von denen, die es öffnen dürfen. Ein eingescanntes PDF hat keinen Text zum Lesen: Es wird nur nach seinem
Titel gefunden.

Wörter in Anführungszeichen, `„Ordentliche Mitgliederversammlung“`, müssen genau so hintereinander stehen; auch
Besucher tippen sie so.

Über seinen Ansichten sagt **Suchen**, wie es um die Suche der Website steht. Hat sie noch keine, oder hat eine ältere
Camus-Version sie gelesen, klickt jemand mit der Rolle **Publisher** auf **Suche neu aufbauen**: Camus liest jede Seite
neu, und die Suche geht mit dem, was live ist, als eigenes Release live („Suche neu aufgebaut“ im Verlauf). Sonst ändert
sich nichts, und nichts wartet auf eine Freigabe. Nach einem Update von Camus tut das nächste Veröffentlichen das von
selbst.

**Was Besucher suchen:** Unter **Suchen** → **Was Besucher suchen** siehst du die Wörter, nach denen auf der Website am
häufigsten gesucht wurde, und die, die nichts fanden, für die letzten 7, 30 oder 90 Tage: ein Hinweis, welche Seite
fehlt oder welches Wort deine Texte nicht verwenden. Camus zählt nur die Wörter, nichts über die Besucher; eine
E-Mail-Adresse oder eine Telefonnummer wird ohne ihre Wörter gezählt, ebenso eine Suche, sobald ein Tag 10.000
verschiedene hat. Ein Klick auf ein Wort zeigt, was deine Seiten jetzt dazu sagen. Sagt die Ansicht, die Statistik sei
aus, hat die Administration sie nicht eingerichtet.

**Synonyme:** Besucher verwenden nicht immer die Wörter deiner Seiten: Sie suchen einen „PKW“, wo die Seite „Auto“ sagt.
Unter **Suchen** → **Synonyme** sagst du der Suche einer Site, welche Wörter sie füreinander nehmen soll, eine Regel pro
Zeile:

| Zeile | Was sie bewirkt |
|---|---|
| `Auto, PKW, Wagen` | jedes Wort findet die anderen |
| `Obst => Apfel, Birne` | „Obst“ findet auch Äpfel und Birnen, aber „Apfel“ kein Obst |
| `VHS, Volkshochschule` | Abkürzung und Wort finden einander |
| `NYC, New York` | zusammengehörige Wörter zählen dort, wo sie nacheinander stehen |
| `# Fahrzeuge` | eine Anmerkung für dich; die Suche übergeht sie |

Die Suche findet die Synonyme in ihren Formen („Wagens“ auch) und stellt eine Seite mit dem Wort selbst etwas vor eine
mit einem Synonym. Eine Site in mehreren Sprachen hat eine Liste je Sprache. **Synonyme …** neben einem Wort unter
**Nichts gefunden** beginnt eine Regel damit. Wer die Site veröffentlicht, ändert die Liste; eine Zeile, die keine Regel
ist, wird beim Speichern mit ihrer Nummer genannt. Die Liste gehört zu den Einstellungen der Site: Die Suchseite in der
Vorschau verwendet sie sofort, die Website, sobald sie veröffentlicht ist.

### Weiterleitungen

Eine Seite vom Typ **Weiterleitung** schickt Besucher weiter, an eine Seite der Site (`ref:/…`) oder eine Webadresse.
Der **Statuscode** sagt Suchmaschinen, ob die Seite für immer umgezogen ist (301) oder nur vorübergehend (302). Mit
**410** schickt sie niemanden weiter: Besucher erfahren, dass es das, was an der Adresse war, dauerhaft nicht mehr gibt,
und Suchmaschinen vergessen sie schneller als eine Adresse, die es nicht gibt. **Auch jede Adresse darunter** lässt sie
für einen ganzen Ordner gelten: `/alt/a/b`, das keine eigene Seite hat, geht weiter nach `/neu/a/b` oder ist ebenso
entfernt. Beim Verschieben einer Seite oder eines Ordners kann Camus eine solche Weiterleitung von selbst am alten Ort
lassen, und die Statistik legt eine für eine Adresse an, die Besucher vergeblich aufgerufen haben (siehe
[Statistik](#statistik-wie-die-site-besucht-wird)).

### Veranstaltungen und ihre Übersichten

Eine **Veranstaltung** hat **Beginn**, **Ende** (optional, nicht vor dem Beginn), **Veranstaltungsort** und **Adresse**,
dazu Kurzbeschreibung, Bild und Beschreibung. **Neue Veranstaltung** in der Inhalte-Ansicht legt eine im richtigen
Ordner an (siehe [Eine neue Veranstaltung](#eine-neue-veranstaltung)). Ihr Formular hat zwei Reiter: **Termin und Ort**
enthält die Zeiten, die Regel eines wiederkehrenden Termins und den Ort, **Text und Bilder** die Kurzbeschreibung, die
Bilder und die Beschreibung. Eine Erweiterung stellt ihre Felder dorthin oder in einen eigenen Reiter: Auf einer Site
mit der Erweiterung Culture steht die **Sparte** zuerst unter den Texten, der **Einlass** direkt nach dem Beginn,
und **Eintritt und Tickets** ist ein dritter Reiter; eine Konferenz hat einen Reiter **Programmpunkt** mit Format, Track
und Referenten.

* **Zeiten** gelten in der Zeitzone der Site. Ein Datum ohne Uhrzeit heißt: ganztägig.
* **Weitere Bilder** folgen auf der Seite der Veranstaltung dem Bild: je nach Theme als Diashow (Stage zeigt eines nach
  dem anderen und wechselt alle paar Sekunden zum nächsten, bis Besucher sie anhalten oder selbst blättern) oder als
  Galerie unter der Beschreibung. Ihre Beschreibungen, Bildunterschriften und Urhebervermerke kommen aus den Medien, wie
  bei jedem Bild dort. Listen und geteilte Links zeigen das Bild allein.
* **Vergangen** ist eine Veranstaltung mit ihrem Ende, ohne Ende mit dem Ende ihres Tages. Läuft sie gerade, steht sie
  noch bei den kommenden.
* Eine **Event-Übersicht** listet die Veranstaltungen ihres **Ordners mit den Events** (Unterordner eingeschlossen):
  **Kommende Events**, die nächste zuerst, oder das **Archiv**, die letzte zuerst, seitenweise. Die Website sortiert sie
  von selbst um, wenn eine Veranstaltung vorbei ist; dafür musst du nichts veröffentlichen.
* Jede Veranstaltung und jede Übersicht gibt es auch als Kalenderdatei: die Adresse mit `.ics` am Ende. Die
  Übersichten bieten außerdem **Im Kalender abonnieren** an: Der Kalender der Besucher holt die Termine dann selbst
  wieder ab, so kommen neue hinzu (dazu braucht die Site ihre öffentliche Adresse in ihrer Definition).
* **Filter für Besucher** setzt ein Formular über die Liste, mit dem Besucher sie nach Ort und Tagen eingrenzen: Sie
  wählen einen Ort (wo ihre Veranstaltungen an mehr als einem stattfinden) und einen ersten und letzten Tag, und
  **Alle anzeigen** nimmt den Filter wieder weg. Schalte ihn bei einer langen Liste ein; ohne den Schalter hat die
  Übersicht keinen Filter.
* **E-Mail-Abo anbieten** lässt Besucher die Übersicht abonnieren: Sie bekommen eine E-Mail, wenn darin neue Events
  erscheinen (siehe [Kapitel 15](#15-newsletter-und-e-mail-abos); dazu braucht der Server Besucherkonten).
* **Ohne Bilder** zeigt die Übersicht auf einer Site mit der Erweiterung Culture als Textzeilen. Wo das Theme in seinen
  Listen das Bild jeder Veranstaltung zeigt (Stage: neben dem Datum bei den kommenden, ein kleines im Archiv), lässt
  dieses Häkchen die Bilder weg; solange es leer ist, zeigt die Liste sie. Die **Eventliste** als Inhaltselement (als
  Liste) und die Seite eines Arbeitskreises haben dasselbe Häkchen.
* **Ohne den nächsten Termin** ist auf einer Site mit der Erweiterung Culture ein Häkchen der **Eventliste** als
  Inhaltselement, für eine Liste unter einem **Highlight** desselben Ordners, etwa auf der Startseite eines Vereins: Das
  Highlight zeigt den nächsten Termin schon, also beginnt die Liste mit dem danach. Steht sonst nichts an, sagt die
  Liste, dass weitere Termine folgen, mit dem E-Mail-Abo, wo der Ordner es anbietet.

Eine Veranstaltung ohne gültigen Beginn erscheint in keiner Liste und lässt sich nicht veröffentlichen.

#### Veranstaltungsorte

Ein Ort, an dem immer wieder Veranstaltungen stattfinden, ein Saal oder ein Vereinsheim, bekommt eine eigene Seite vom
Typ **Veranstaltungsort**: sein Name als Titel, **Straße und Hausnummer**, **Postleitzahl**, **Ort**, **Bundesland oder
Region** und **Land** (am besten als Kürzel aus zwei Buchstaben, `DE`), seine Lage (**Breitengrad** und **Längengrad**,
in Grad), seine **Website** und eine Beschreibung der Anfahrt. Seine Seite zeigt die Adresse mit einem Link zur Karte
und die Veranstaltungen, die dort anstehen.

Eine Veranstaltung nennt ihn als **Seite des Veranstaltungsorts**. Wählst du eine, trägt Camus ihren Namen als
**Veranstaltungsort** der Veranstaltung ein, solange der noch leer ist; ändere ihn in das, wie die Veranstaltung den Ort
nennt („Rathaus, kleiner Saal“). Die **Adresse** kann dann leer bleiben: Die Veranstaltung nimmt die der Seite des
Veranstaltungsorts. Kalenderdateien, Suchmaschinen und die Kanäle (siehe [Plugins](#plugins)) bekommen von ihr die ganze
Adresse und die Lage. Ein Ort, der nur einmal vorkommt, braucht keine Seite: Trag **Veranstaltungsort** und **Adresse**
allein ein.

Das Formular eines Veranstaltungsorts listet seine **Veranstaltungen**, die ihn als Seite des Veranstaltungsorts nennen,
jede mit einem Link zu ihrem eigenen Formular. **Seite hinzufügen** wählt eine Veranstaltung, die ab jetzt dort
stattfindet, und der Papierkorb neben einer Veranstaltung nimmt sie heraus. Eine solche Änderung geschieht in der
Veranstaltung, nicht im Veranstaltungsort: Die Veranstaltung wird sofort gespeichert, der Veranstaltungsort hat nichts
zu speichern, und eine Veranstaltung, die eine andere Seite des Veranstaltungsorts nannte, nennt jetzt diese. Die
anderen Felder der Veranstaltung bleiben, wie sie sind, und Camus nimmt einer Veranstaltung, die eine verlangt, nie die
letzte. Eine Übersetzung des Veranstaltungsorts zeigt die Veranstaltungen ihres Originals: Geändert werden sie dort.
Eine Konferenz macht dasselbe mit ihren Referenten: Das Formular eines Referenten listet die **Programmpunkte**, die die
Person nennen, zum Hinzufügen und Herausnehmen auf dieselbe Weise; die Person steht dann als Letzte unter ihren
Referenten.

Ein Veranstaltungsort, der auf der Website keine eigene Seite haben soll, liegt in einem Ordner, dessen Name mit `_`
beginnt, etwa `/_orte`. So eine Seite ist ein Datensatz für die Seiten, die sie nennen: Die Website liefert sie nie aus
(ihre Adresse meldet „nicht gefunden“), keine Liste, Suche oder Sitemap zeigt sie, und eine Veranstaltung zeigt ihren
Namen und ihre Adresse ohne Link darauf. **Seite des Veranstaltungsorts** bietet sie neben den anderen Orten an; die
Wahl einer Seite für einen Link im Text nicht. Das gilt für jede Seite in so einem Ordner, die eine Liste von Verweisen
nennt, etwa eine Person oder einen Sponsor.

#### Wiederkehrende Veranstaltungen

Ein Kurs jeden Dienstag, ein Markt am ersten Samstag im Monat: eine Veranstaltung mit einer Regel, keine Seite für
jeden Termin. **Wiederholung** unter dem Ende stellt sie ein:

* **Täglich**, **Wöchentlich**, **Monatlich** oder **Jährlich**, dazu der **Abstand**: 2 Wochen heißt jede zweite Woche.
* Wöchentlich: die **Wochentage**. Der Wochentag des Beginns ist immer dabei.
* Monatlich: **am 14.**, **am zweiten Dienstag** oder, wenn der Beginn in der letzten Woche seines Monats liegt, **am
  letzten Dienstag**. Die Auswahl richtet sich nach dem Beginn.
* **Endet**: **nie**, **am** letzten Tag oder **nach** einer Zahl von Terminen.
* **Außer am**: Tage, an denen sie nicht stattfindet, etwa ein Feiertag. **Tag hinzufügen** nimmt einen weiteren auf.
* **Geänderte Termine**: einzelne Termine, die ausfallen oder verlegt werden. **Termin ändern** nimmt einen auf: Wähle
  den Termin der Serie, dann **fällt aus** oder **wird verlegt auf** und den neuen Termin; er beginnt zur Uhrzeit des
  Beginns, ändere sie, wenn er auf eine andere Uhrzeit rückt.

Der **Beginn** ist der erste Termin; jeder weitere hat dieselbe Uhrzeit, auch wenn die Uhren umgestellt werden. Die
Übersichten zeigen jeden Termin einzeln, für ein Jahr im Voraus; die Seite der Veranstaltung zeigt den nächsten Termin,
nennt die Regel („Jeden Dienstag, bis 30. Juni 2027“) und listet die Termine danach. Beim Bearbeiten zeigt sie den
ersten Termin. In einem Kalender ist sie ein Eintrag mit ihrer Regel. Ein Datum, das es in einem Monat nicht gibt (der
31., der fünfte Dienstag), fällt aus und wird nicht verschoben. Ein Tag unter **Außer am** verschwindet aus den Listen;
ein geänderter Termin bleibt darin, mit „Fällt aus“ oder „Verlegt vom …“, und ein Kalender übernimmt die Änderung auch.

**Hinweise zu Terminen** erscheint unter der Regel, sobald sich die Veranstaltung wiederholt. Es gibt einzelnen Terminen
einen kurzen Hinweis: warum einer verlegt ist, dass einer mit Gebärdensprache stattfindet. Ein geänderter Termin hat
dort schon eine Zeile; **Hinweis zu einem Termin** nimmt einen weiteren Termin der Serie auf. Der Hinweis steht neben
dem Termin in den Listen, auf der Seite und im Kalender. Die Regel ist in jeder Sprache der Seite dieselbe, die Hinweise
nicht: Eine Übersetzung schreibt ihre eigenen und zeigt unter jeder Zeile den Hinweis des Originals.

In der Seite selbst klickst du auf die Regel, um sie zu ändern, oder auf einen der Termine darunter: Ein kleines
Formular lässt den Termin, sagt ihn ab oder verlegt ihn und schreibt seinen Hinweis. In einer Übersetzung lässt sich
dort nur der Hinweis ändern.

#### Wenn eine Veranstaltung ausfällt oder verlegt wird

**Status**, unter der Regel, sagt, was aus einer Veranstaltung geworden ist:

* Leer: Sie findet statt.
* **Fällt aus**: Sie bleibt an ihrem Termin in den Listen, mit „Fällt aus“ und durchgestrichener Uhrzeit, und ohne
  ihren Ticket-Knopf.
* **Verschoben, neuer Termin folgt**: ebenso, so gekennzeichnet, bis der neue Termin feststeht. Dann trägst du ihn unter
  **Beginn** ein, leerst den Status und trägst den alten Beginn unter **Verlegt vom** ein.

**Verlegt vom** nimmt den Beginn auf, den eine Veranstaltung vor der Verlegung hatte; der neue kommt unter **Beginn**.
Die Veranstaltung sagt dann „Verlegt vom Do., 3. Dezember 2026“ neben ihrem Termin und behält ihre Tickets. **Hinweis
zum Termin** setzt einen kurzen Text neben den Termin, in den Listen und auf der Seite: warum er ausfällt, dass die
Karten gültig bleiben. Jede Sprache schreibt ihren eigenen Hinweis; der Status und der alte Beginn sind in allen
dieselben.

Kalender, die die Veranstaltungen abonniert haben, erfahren es: Eine abgesagte Veranstaltung ist dort als abgesagt
gekennzeichnet, eine verschobene als vorläufig, und der Hinweis steht in ihrer Beschreibung. Suchmaschinen und die
Kanäle, an die die Veranstaltung geht, lesen es ebenso. Der Status einer Veranstaltung, die sich wiederholt, gilt für
jeden ihrer Termine; einen einzelnen Termin sagst du stattdessen unter **Geänderte Termine** ab oder verlegst ihn, und
sein Hinweis kommt unter **Hinweise zu Terminen**.

### Artikel und ihre Übersichten

Das **Datum** eines Artikels sortiert alle Listen: der neueste zuerst, die Artikel eines Tages nach ihrer Uhrzeit
(**ganztägig** lässt die Uhrzeit weg). **Eine Seite ohne Datum steht am Ende.** Die **Kurzbeschreibung** erscheint unter
der Überschrift, in Listen und auf Karten. Zum **Titelbild** gehört eine **Bildbeschreibung**, sonst nimmt Camus die aus
den Medien (siehe [Bildbeschreibung](#angaben-zu-einer-datei)). Eine **Artikel-Übersicht** listet die Artikel ihres
Ordners, die neuesten zuerst; mit **E-Mail-Abo anbieten** können Besucher sie abonnieren, wie eine Event-Übersicht, und
mit **Neue Artikel ganz verschicken (Newsletter)** ist sie ein Newsletter (siehe [Kapitel
15](#15-newsletter-und-e-mail-abos)).

### Formulare

Eine Seite vom Typ **Formularseite** ist ein Formular, das Besucher ausfüllen und senden: ein Kontaktformular, eine
Anmeldung zu einer Veranstaltung, eine Bewerbung. Sie braucht Konten für Besucher auf dem Server, die der Administrator
einrichtet.

* **Ihre Felder** sind eigene Elemente unter **Felder des Formulars**, hinzugefügt mit **+ Element** wie jedes andere:
  **Eingabefeld** (eine Zeile Text, eine E-Mail-Adresse, eine Telefonnummer, eine Zahl, ein Datum oder mehrere Zeilen),
  **Auswahl** (Optionen eine pro Zeile, für eine Wahl oder mehrere, oder aus einer aufklappenden Liste), **Dateifeld**
  (Dateien, die mit dem Formular kommen, siehe unten) und **Einwilligung** (ein Kästchen, das Besucher ankreuzen, mit
  seinem Text und einem Link zur Datenschutzerklärung). Jedes hat eine Beschriftung, kann **Pflichtfeld** sein und hat
  einen **Hinweis** darunter. Es gibt sie nur auf einer Formularseite, und dort nichts anderes.
* **Felder mit Bedingung:** Ein Feld kann sich erst zeigen, je nachdem, was Besucher in einem anderen Feld desselben
  Formulars angeben: etwa die Mitgliedsnummer, wenn sie sagen, dass sie Mitglied sind, oder die Namen der Gäste, wenn
  sie mit mehr als einer Person kommen. In seinen Einstellungen nennt **Nur wenn das Feld** das andere Feld bei seiner
  Beschriftung (es schlägt die Felder des Formulars vor), **ist** sagt, wie: **einer dieser Werte** oder **keiner dieser
  Werte** (unter **Werte**, einer pro Zeile, Groß- und Kleinschreibung gleich), **ausgefüllt**, **leer**, **mehr als**
  oder **weniger als** eine Zahl oder ein Datum wie 2026-12-24. Ein Feld, das sich nicht zeigt, wird weder geprüft noch
  gesendet. Wird das andere Feld umbenannt oder ist ein Wert keine seiner Möglichkeiten, sagt es das Formular unter der
  Einstellung, und die Seite wird so nicht veröffentlicht.
* **In Schritten:** Ein langes Formular, eine Bewerbung etwa, geht in Schritten leichter. Füge einen **Schritt des
  Formulars** mit seinem **Titel** dort ein, wo ein Schritt beginnt, wie eine Überschrift zwischen den Feldern. Besucher
  sehen dann einen Schritt nach dem anderen und gehen mit **Weiter** voran, sobald seine Felder richtig ausgefüllt sind,
  oder mit **Zurück** zurück; der Knopf des Formulars kommt im letzten Schritt. Ein Schritt, dessen Felder sich nach
  ihren Bedingungen alle nicht zeigen, wird übersprungen. Im Editor siehst du jeden Schritt unter seinem Titel.
* **Eine Grenze der Plätze:** Für einen Kurs oder eine Veranstaltung mit so vielen Plätzen setze die **Höchstzahl der
  Einträge**. Hat das Formular so viele, sehen Besucher statt des Formulars den **Text, wenn alle Plätze vergeben sind**
  (leer gelassen: dass es keine Einträge mehr annimmt). Ein Eintrag, den du unter **Besucher** → **Formulare** löschst
  oder dessen Zeit um ist, gibt seinen Platz frei. **Freie Plätze anzeigen** sagt über den Feldern, wie viele das
  Formular noch annimmt.
* **Die Adresse bestätigen:** Mit **Adresse zuerst bestätigen lassen** zählt ein Eintrag erst, wenn die Person, die ihn
  sendet, den Link einer E-Mail an die angegebene Adresse öffnet und ihn dort bestätigt, innerhalb eines Tages. Bis
  dahin steht er weder unter **Besucher** → **Formulare**, noch wird er dir geschickt, und er belegt keinen Platz. So
  kann niemand das Formular im Namen eines anderen senden. Das Formular braucht ein Feld für eine E-Mail-Adresse.
* **An andere Programme:** Nutzt deine Site ein Plugin, das die Einträge von Formularen übernimmt, etwa ein CRM oder
  eine Mailingliste, gibt **Einträge an die Plugins geben** ihm jeden Eintrag dieses Formulars. Sag es deinen Besuchern,
  im Text des Formulars oder in der Datenschutzerklärung.
* **Dateien:** Ein **Dateifeld** nimmt Dateien mit dem Formular an, etwa einen Lebenslauf mit einer Bewerbung oder ein
  Foto mit einer Nachricht. Wähle die **Arten von Dateien** (Dokumente und Bilder, nur Dokumente, nur PDF oder nur
  Bilder), **Höchstens Megabyte je Datei** (bis 10) und, wenn Besucher mehr als eine schicken dürfen, **Mehrere
  Dateien** (bis zu fünf). Die Seite sagt unter dem Feld, was es annimmt. Dateien anderer Arten werden abgewiesen, auch
  Programme, die sich als Dokument ausgeben. Die Dateien werden mit dem Eintrag aufbewahrt: Unter **Besucher** →
  **Formulare** → **Einträge** ist jede ein Link, der sie herunterlädt, und sie kommen mit der E-Mail des Eintrags als
  Anhänge, solange sie zusammen höchstens 10 MB haben. Camus prüft sie nicht auf Viren: Überlass das dem Scanner deines
  Mailprogramms oder deines Rechners, und öffne nur, was du erwartest.
* **Ihre Texte:** der Text über dem Formular, die **Schaltfläche des Formulars** und der **Text nach dem Absenden**, den
  Besucher statt des Formulars sehen. Leer gelassen sagt Camus „Senden“ und bedankt sich.
* **Wohin die Einträge gehen:** **Einträge senden an** nimmt E-Mail-Adressen, durch Kommas getrennt; jede bekommt jeden
  Eintrag, und eine Antwort geht an die Adresse im Formular. Mit **Eine Kopie an die Person schicken, die es abschickt**
  bekommt der Besucher auch eine, an das erste Feld für eine E-Mail-Adresse; füllen Sie dafür die **Fußzeile der Kopie**
  mit dem Absender aus, wie es das Gesetz verlangt. Die Kopie wiederholt das Eingegebene nur, wo die Adresse bestätigt
  ist: mit **Adresse zuerst bestätigen lassen** oder wenn der Besucher angemeldet ist und die Adresse seines Kontos
  angibt. Sonst sagt sie nur, dass der Eintrag angekommen ist, damit niemand das Formular nutzt, um einen Text von sich
  an fremde Adressen zu schicken.
* **Wie lange sie bleiben:** **Einträge aufheben (Tage)**, 90, wenn Sie nichts anderes sagen. Danach werden sie von
  selbst gelöscht.

Camus prüft, was gesendet wird: die Pflichtfelder, eine E-Mail-Adresse, eine Telefonnummer, ein Datum; ein Feld, das
sich nicht zeigt, bleibt außen vor. Was nicht stimmt, steht an seinem Feld, mit dem, was der Besucher getippt hat.
Programme, die Formulare ausfüllen, bleiben draußen, ohne ein Rätsel für die Besucher. Die Vorschau zeigt das Formular
abgeschaltet: Gesendet wird es nur auf der Website.

**Ein Formular auf einer anderen Seite:** Das Inhaltselement **Formular** zeigt das Formular einer Formularseite auf
jeder beliebigen Seite, mit eigener Überschrift und eigenem Text: Wähle die Formularseite unter **Formularseite**.
Besucher füllen es dort aus, wo sie sind, schicken es ab und sehen dort, was nicht stimmt, oder den Text nach dem
Absenden; die Einträge und E-Mails sind die der Formularseite. Eine Seite kann mehrere Formulare zeigen. Ihre Felder
änderst du in der Formularseite, so dass sich jede Seite, die es zeigt, mit ihr ändert.

Wer die Rolle **Publisher** hat, findet die Einträge unter **Besucher** → **Formulare**: die Formularseiten mit
Einträgen, wie viele, der letzte. **Einträge** zeigt sie, die neuesten zuerst, und löscht einen oder alle; **CSV** lädt
sie für eine Tabellenkalkulation herunter. Was Besucher senden, sind personenbezogene Daten: Löschen Sie, was Sie nicht
mehr brauchen.

### Die Erklärung zur Barrierefreiheit

Eine Seite vom Typ **Erklärung zur Barrierefreiheit** sagt, wie barrierefrei die Website ist, in den Teilen der
Mustererklärung der EU: Öffentliche Stellen in der EU veröffentlichen eine, und jede Site kann es. Ihre Felder sind die
**Website**, für die sie gilt, die **Vereinbarkeit** (vollständig, teilweise oder nicht) mit den **Anforderungen** (EN
301 549, also WCAG 2.1 auf Stufe AA, wenn du nichts anderes sagst), die **Nicht barrierefreien Inhalte**, der Tag, an
dem sie **Erstellt am** wurde, und ihre **Methode**, der Tag, an dem sie **Zuletzt überprüft am** wurde, wo man eine
Barriere meldet (**E-Mail**, **Telefon** oder **Formular für Rückmeldungen**), und die **Durchsetzungsstelle**, an die
man sich wendet, wenn darauf keine Antwort kommt.

**Übernehmen, was die Prüfung findet** unter dem Feld **Nicht barrierefreie Inhalte** im Formular fügt hinzu, was die
Prüfung der Barrierefreiheit in allen Seiten der Site findet (siehe
[Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)): eine Liste mit einem Punkt je Art von Barriere, ihrem
Kriterium der WCAG und Links zu den Seiten, auf denen sie ist. Sag zu jedem, warum es so ist, was man stattdessen nutzen
kann und bis wann es behoben sein soll; was die Prüfung nicht finden kann (ein nicht barrierefreies Dokument etwa),
ergänzt du selbst.

## 7. Kopieren, verschieben, löschen, zurücknehmen

### Duplizieren, kopieren, umbenennen, verschieben

**Mehr ▾** (an jeder Seite, jedem Medium und jedem Ordner in der Inhalte-Ansicht, an jeder Datei in der Medienansicht,
und im Editor; ein Rechtsklick auf eine Zeile oder eine Karte öffnet es auch) bietet:

| | |
|---|---|
| **Duplizieren** | eine Kopie neben dem Original, mit „(Kopie)“ im Titel |
| **Kopieren nach …** | eine Kopie an einer anderen Stelle, auch in einer anderen Site |
| **Umbenennen / Verschieben** | ein anderer Name oder Ort; bei einem Ordner zieht alles darin mit |

Der Dialog zeigt, bevor du bestätigst, was passiert: welche Dateien wohin gehen, welche anderen Seiten angepasst werden
und was nicht geht. **Verweise ziehen mit:** Links anderer Seiten auf das Verschobene werden angepasst, auch die Ordner
von Artikel- und Eventlisten. Beim Verschieben einer Seite kann am alten Ort eine **Weiterleitung** bleiben, damit
Lesezeichen und Suchmaschinen sie weiter finden; bei einem Ordner eine an seiner alten Adresse, die auch für jede
Adresse darunter gilt (`/alt/a` führt nach `/neu/a`). Dafür braucht der Ordner seine Indexseite, und an seiner alten
Adresse darf nichts anderes liegen.

Verschieben geht nur innerhalb einer Site (Kopieren auch in eine andere). Die Startseite, die Navigation und die
Einstellungen einer Site lassen sich nicht verschieben. Nichts wird überschrieben: Ein Ziel, das es schon gibt, lehnt
der Dialog ab. Was eigene Leute hat (siehe [Rollen](#rollen-wer-was-darf)), nimmt sie mit; in einem Workspace wird es
nicht verschoben.

### Löschen

**Löschen** fragt nach und geht nicht, solange eine andere Seite auf das Gelöschte verweist; die Meldung nennt die
Seiten, damit du ihre Links erst änderst. Löschen wirft auch die Entwürfe aller an dieser Seite weg. Live bleibt die
Seite bis zum nächsten Veröffentlichen, und was einmal live war, holst du über **Wiederherstellen** zurück (siehe
[Gelöschtes zurückholen](#gelöschtes-zurückholen)).

Was du löschst, kommt zuerst in den **Papierkorb**: Die Meldung nach dem Löschen hat **Zurücknehmen**, das es sofort
zurückholt.

### Mehrere auf einmal

In **Inhalte** wählst du Einträge aus wie bei den Dateien deines Computers oder in einem Mailprogramm; das Symbol
eines ausgewählten Eintrags wird zum Häkchen:

* **Ein Klick auf das Symbol** wählt den Eintrag aus oder nicht mehr, neben den anderen; auf dem Handy tut **ein Tippen
  auf die Zeile** dasselbe, neben ihrem Titel und ihren Knöpfen.
* **Ein Klick auf die Zeile** mit der Maus wählt sie allein aus, mit gedrückter **Strg**-Taste (auf dem Mac **⌘**)
  neben den anderen und mit gedrückter **Umschalttaste** zusammen mit den Zeilen zwischen ihr und der zuvor geklickten.
* **Die Maus auf einer Zeile drücken und über andere ziehen** wählt sie alle aus.
* **Strg+A** (**⌘A**) wählt alle Einträge des Ordners aus, **Escape** keinen.

Eine Leiste unter der Liste (wo die Liste länger ist als das Fenster, an seinem Fuß) sagt, wie viele ausgewählt sind,
und bietet:

| | |
|---|---|
| **Verschieben nach …** | alle in einen Ordner der Site, jeden mit seinem Namen |
| **Kopieren nach …** | alle in einen Ordner, auch in einer anderen Site |
| **Löschen** | alle, einen Ordner mit allem darin |

Tippe den Ordner ein oder wähle einen, den die Site hat; einen, den es noch nicht gibt, legt Camus an. Bevor du
bestätigst, zeigt der Dialog für jeden, wohin er geht und was im Weg steht, wie bei einem einzelnen: Verweise ziehen
beim Verschieben mit, und ein Name, den es im Ziel schon gibt, hält alles auf, bis du einen anderen Ordner wählst.
Löschen fragt nach und geht nicht, solange Seiten, die bleiben, auf das Gelöschte verweisen; Verweise innerhalb deiner
Auswahl zählen nicht, Seiten, die aufeinander verweisen, gehen also zusammen. Jeder kommt für sich in den Papierkorb,
und **Zurücknehmen** in der Meldung holt alle zurück. Die Einstellungen, die Navigation und die 404-Seite einer Site
lassen sich nicht auswählen.

![Der Ordner News mit zwei ausgewählten Beiträgen: Ihre Symbole sind zu Häkchen geworden, ihre Zeilen markiert, und unter der Liste steht die Leiste mit Verschieben nach, Kopieren nach, Löschen, Alle auswählen und Auswahl aufheben.](images/de/content-chosen.webp)

### Der Papierkorb

**Papierkorb** links listet, was in den letzten Tagen gelöscht wurde (30, wenn deine Administration nichts anderes
gewählt hat): Seiten, Dateien und ganze Ordner, jeweils so, wie sie beim Löschen waren, mit den Entwürfen ihrer Seiten,
wer gelöscht hat und bis wann es wartet. Das ist der Weg zurück für eine Seite, die nie veröffentlicht war und in keinem
Release steht. Administratoren finden dort auch ganze Sites.

* **Wiederherstellen** legt es dorthin zurück, wo es war, einen Ordner mit allem, was darin war, eine Site mit ihrer
  Definition und ihren Inhalten. Jeder Entwurf kommt zu dem zurück, der ihn geschrieben hat, außer er hat inzwischen
  einen neuen für diese Seite begonnen. Steht an einer dieser Stellen inzwischen eine andere Datei, kommt nichts zurück,
  und Camus nennt diese Dateien: Verschiebe oder lösche sie zuerst. Eine Site kommt nur zurück, solange die anderen
  Sites ihr Platz lassen: Hat inzwischen eine andere ihre Adresse übernommen oder ist zur Standard-Site geworden, ändere
  das zuerst.
* Ein Original, dessen Übersetzungen mit einer von ihnen als neuem Original weitergemacht haben (siehe
  [Kapitel 9](#9-inhalte-in-mehreren-sprachen)), wird wieder zum Original: Seine Übersetzungen übersetzen es wieder, das
  neue Original auch. Eine Übersetzung, die darin inzwischen geändert wurde, bleibt, wie sie ist; Camus nennt sie, und
  du verknüpfst sie selbst wieder, wenn sie es soll.
* **Endgültig entfernen** wirft es sofort weg; das darf nur, wer es gelöscht hat, oder ein Administrator.

Nach den Tagen, die es wartet, ist es endgültig weg. Der Papierkorb hat auch eine Größe: Ist er voll, gehen die ältesten
zuerst, und was größer ist als der ganze Papierkorb (ein Ordner mit großen Videos etwa), wird gar nicht aufbewahrt; die
Rückfrage vor dem Löschen eines Ordners oder einer Site sagt es, und die Meldung danach auch. In einem Workspace siehst
du, was in diesem Workspace gelöscht wurde, und dorthin kommt es zurück.

### Änderungen zurücknehmen

**Mehr ▾ → Änderungen zurücknehmen …** setzt eine geänderte Seite, ein Medium oder einen ganzen Ordner auf den Stand
zurück, der live ist, nach einer Vorschau, die die Dateien nennt. Das ist das Rückgängig für alles, was noch nicht
veröffentlicht ist. In der Änderungen-Ansicht heißt derselbe Knopf **Zurücknehmen**. Eine neue Seite, die nie live war,
hat keinen Stand, auf den sie zurückkönnte.

### Der Verlauf einer Seite

**Mehr ▾ → Verlauf** zeigt die veröffentlichten Stände einer Seite, den neuesten zuerst, jeder mit Datum, Autor und
Notiz, und welcher live ist; obenauf der Arbeitsstand und ein Stand, der auf Freigabe wartet. Zwei Stände vergleichst du

![Der Verlauf eines Artikels: links der Arbeitsstand, seit der Veröffentlichung geändert, und der veröffentlichte Stand, der live ist; rechts die Änderung der Kurzbeschreibung im Vergleich mit dem Release, das live ist, die entfernten und die hinzugefügten Wörter farbig markiert.](images/de/history.webp)

* **Feld für Feld** unter den Namen des Formulars (ein langer Text Wort für Wort),
* **Zeile für Zeile** im YAML, oder
* **nebeneinander**, so wie die Seiten aussahen, beide gemeinsam scrollend. **Änderungen hervorheben** markiert in der
  älteren Seite rot, was wegfiel, und in der neueren grün, was dazukam, Wort für Wort, und rahmt ein Bild ein, das
  wegfiel oder dazukam; daneben steht, an wie vielen Stellen sie sich unterscheiden. Die Pfeile **↑ ↓** führen von
  Änderung zu Änderung und bringen jede Seite an ihre eigene Stelle davon; die Änderung, bei der du bist, ist kräftiger
  markiert. Die Wahl bleibt für den nächsten Vergleich.

Wo eure Einrichtung jede Speicherung aufbewahrt, stehen die Speicherungen zwischen den Releases, jede mit Datum und
wer sie gespeichert hat, und du vergleichst sie wie jeden anderen Stand; in einem Workspace siehst du die des Workspace.
Sonst zählen nur veröffentlichte Stände: Was zwischen zwei Veröffentlichungen gespeichert und wieder ersetzt wurde, ist
nicht aufbewahrt.

## 8. Medien

### Die Medienansicht

**Medien** zeigt die Dateien der Site als Raster mit Vorschau. Links steht der Baum ihrer Ordner, die Dateien enthalten,
jeder mit der Zahl der Dateien darin und darunter; er bleibt stehen, während du durch die Dateien scrollst. Ein Ordner
mit Seiten und ohne Dateien steht nicht darin: Eine Datei neben eine Seite legst du mit **Dateien hochladen**
unter **Inhalte**. Ein Klick auf einen Ordner zeigt seine Dateien und die der Ordner darin (die Site ganz oben zeigt
alle), und was du hochlädst, landet dort; Camus merkt sich den Ordner je Site. Auf dem Handy öffnet sich der Baum von
der Seite wie das Menü: Die Leiste über den Dateien, die beim Scrollen stehen bleibt, nennt den gewählten Ordner und
öffnet mit ihm den Baum, daneben steht **Hochladen**; **Neuer Ordner** steht im Baum. Solange Dateien ausgewählt sind,
bleiben die Buttons für sie unten am Bildschirm. Oben findest du:

![Die Medienansicht, eingegrenzt auf das Schlagwort Photos: links der Baum der Ordner, die Suche, die Schlagwörter mit ihrer Anzahl und die Fotos als Karten, jede mit ihrer Größe, der Zahl der Seiten, auf denen sie vorkommt, ihren Schlagwörtern und ihren Buttons.](images/de/media.webp)

* die **Suche** (nach Name und Schlagwort) und **Anzeigen**, das die Ansicht auf Dateien beschränkt, die Aufmerksamkeit
  brauchen (siehe [Was einer Datei fehlt](#was-einer-datei-fehlt)); sie und die Schlagwörter suchen in allen Ordnern,
  und ein Klick auf einen Ordner im Baum beendet sie,
* **Neuer Ordner** (im gewählten Ordner) und **Hochladen** (in ihn),
* die **Bibliothek** als zweite Quelle neben der Site (siehe [Die Bibliothek](#die-bibliothek)),
* unter der Überschrift, wie viel Speicher die Medien der Site belegen, und, wo es eine Grenze gibt, wie viel erlaubt
  ist.

Jede Karte zeigt die Schlagwörter der Datei und hat zwei Knöpfe: **Angaben** (die Beschreibung der Datei) und
**Mehr ▾**. Darin stehen bei Bildern **Bild bearbeiten** (der Bildeditor), dann **Verweis kopieren** (der `ref:`-Verweis
für ein Feld oder einen Link), was die Datei umbenennt, verschiebt, kopiert oder dupliziert (siehe [Duplizieren,
kopieren, umbenennen, verschieben](#duplizieren-kopieren-umbenennen-verschieben)): Ihre Angaben ziehen mit, und die
Seiten, die sie verwenden, werden angepasst; und als Letztes **Löschen**. Eine Datei, die eine Seite verwendet, lässt
sich nicht löschen. Auf dem Handy stehen die Karten in zwei Spalten.

### Hochladen

**Hochladen** legt Dateien in den Ordner, der im Baum gewählt ist. Oder zieh sie auf die Ansicht (auf einen Ordner dort:
in diesen Ordner) oder auf einen Ordner des Baums, der sie aufnimmt und gewählt wird. Dabei

* nimmt Camus nur erlaubte Dateitypen (Bilder, Videos, Audio, PDF, Text, CSV, die Untertitel von Videos in WebVTT)
  bis zu einer Größe, die eure Einrichtung festlegt;
* entpackt ein **ZIP-Archiv** mit seinen Ordnern; Namen werden adresstauglich („Bühne 1.JPG“ wird `buehne-1.jpg`), und
  was nicht geht, nennt die Meldung;
* wird ein **iPhone-Foto** (HEIC) zu einem JPEG, weil die meisten Browser HEIC nicht zeigen;
* entfernt Camus den **Aufnahmeort** (GPS) aus Fotos, damit die Website nicht verrät, wo sie entstanden;
* fragt Camus bei einem **Duplikat** (dieselbe Datei gibt es schon in der Site oder der Bibliothek), ob du es
  überspringen oder trotzdem hochladen willst;
* füllt Camus leere Angaben mit dem, was die Datei über sich sagt (Bildbeschreibung, Bildunterschrift,
  Urhebervermerk, Rechte, Schlagwörter aus IPTC und XMP); was schon eingetragen ist, bleibt;
* bekommen Dateien, die du bei aktivem Schlagwort-Filter hochlädst, dessen Schlagwörter.

Ist der Speicher der Site voll, lehnt Camus den Upload ab und sagt, wie viel belegt ist.

**Wo du eine Datei auswählst** (ein Bildfeld des Formulars, ein Bild der Seite, ein Link auf eine Datei), kannst du
ebenso hochladen, ohne in die Medienansicht zu wechseln: **Hochladen** in der Auswahl oder Dateien, die du auf sie
ziehst, landen in dem Ordner, den sie zeigt, sonst dort, wohin die Medienansicht hochlädt; die Zeile neben dem Knopf
nennt den Ordner. Eine hochgeladene Datei ist sofort gewählt; von mehreren zeigt die Auswahl sie, damit du eine wählst.
Eine Datei, die du auf ein Bildfeld des Formulars oder auf ein Bild der Seite ziehst, wird dorthin hochgeladen, wohin
die Medienansicht hochlädt, und tritt an die Stelle des Bildes. Eine Datei, deren Inhalt es schon gibt, wird nicht noch
einmal hochgeladen: die vorhandene wird verwendet.

### Angaben zu einer Datei

**Angaben** an einer Karte öffnet, was die Datei beschreibt; jede Art von Datei hat nur ihre Felder (ein PDF hat keine
Bildbeschreibung):

![Die Angaben zu einem Foto: Bildbeschreibung, ob es nur Dekoration ist, Bildunterschrift und Fokuspunkt, gesetzt mit einem Klick ins Bild.](images/de/file-details.webp)

| Feld | wofür |
|---|---|
| **Titel** | der Titel eines Dokuments (ein PDF, eine Word-Datei) in den Treffern der Suche der Website; leer: der Name der Datei |
| **Bildbeschreibung** | was ein Screenreader vorliest und was erscheint, wenn das Bild nicht lädt; sie gilt überall, wo eine Seite das Bild ohne eigene Beschreibung zeigt |
| **Nur Schmuck** | das Bild trägt nichts zum Text bei: Screenreader überspringen es, und es braucht keine Beschreibung |
| **Bildunterschrift** | steht unter dem Bild, wo das Theme eine zeigt und die Seite keine eigene hat |
| **Fokuspunkt** | die wichtigste Stelle des Bildes (siehe [Fokuspunkt](#fokuspunkt)) |
| **Ganz zeigen** | für Plakate, Logos und Bilder mit Text: ganz gezeigt statt beschnitten (siehe [Fokuspunkt](#fokuspunkt)) |
| **Urhebervermerk** | wer es gemacht hat, wie genannt werden soll, etwa „Foto: Anna Berg“ |
| **Nutzungsrechte** | Lizenz, Vertrag oder Erlaubnis; nur für die Redaktion, nie auf der Website |
| **Nutzbar bis** | ab dem Tag danach zeigt und liefert die Website die Datei nicht mehr (siehe [Ablauf](#ablauf)) |
| **Ausgeschnitten aus** | das Bild, aus dem dieses im Bildeditor entstand |
| **Schlagwörter** | zum Wiederfinden in den Medien; nicht auf der Website |

Darunter stehen die Seiten, die die Datei verwenden, als Links. Sagt die Datei selbst etwas, das hier nicht eingetragen
ist, bietet **Übernehmen** es an. Bei mehreren ausgewählten Dateien setzt **Angaben setzen …** ein Feld für alle auf
einmal (etwa einen Urhebervermerk für ein ganzes Shooting; die Auswahl triffst du mit den Ankreuzfeldern der Karten),
und **Angaben aus den Dateien übernehmen** übernimmt, was sie über sich sagen.

**Eine gute Bildbeschreibung** sagt in einem Satz, was das Bild zeigt und was davon für die Seite zählt, ohne „Bild
von“. Eine Seite kann einem Bild eine eigene geben (das Feld **Bildbeschreibung** neben dem Titelbild, oder im Element
**Bild**); die gewinnt dann. Verlangt eine Site Barrierefreiheit, lehnt sie ein Release ab, das eine Seite mit einem
unbeschriebenen Bild ändert (siehe [Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)).

### Fokuspunkt

Wo ein Theme ein Bild in einem anderen Format zeigt (als breite Karte, als Quadrat, als geteilter Link), schneidet Camus
es zu. Der **Fokuspunkt** sorgt dafür, dass dabei das Wichtige im Bild bleibt. Du setzt ihn in den Angaben mit einem
Klick ins Bild oder mit den Pfeiltasten; die Angaben zeigen gleich die Zuschnitte, die er ergibt. Camus schlägt selbst
einen vor (gestrichelt im Bild), den du mit einem Klick übernimmst: die Mitte der Gesichter, wenn Menschen im Bild sind.
Nutzt die Site den KI-Dienst dafür, sieht er sich das Bild an, sobald die Angaben offen sind, und sein Vorschlag tritt
an die Stelle dessen von Camus, mit dem, was er sieht, neben **Vorschlag übernehmen**. Ohne Fokuspunkt gilt die Mitte.

Ein Plakat, ein Logo oder ein Bild mit Text soll gar nicht beschnitten werden: Hake **Ganz zeigen** an. Wo das Theme das
Bild in einem anderen Format zeigt, und in der Vorschau eines geteilten Links, erscheint es dann ganz, in der Mitte, auf
einer unscharfen und etwas dunkleren Kopie seiner selbst, die den Rest füllt. Die Zuschnitte in den Angaben zeigen es,
sobald du das Häkchen setzt.

Die meisten Plakate und Flyer stehen hochkant. Ein Bild im Hochformat zeigt Camus in jedem Querformat von selbst ganz,
solange es keinen Fokuspunkt hat: Ein Flyer im Programm behält Titel und Datum auch ohne Häkchen. Gib ihm einen
Fokuspunkt, wo es stattdessen beschnitten werden soll, etwa beim Gesicht im Porträt eines Menschen. In einem Hochformat
oder einem Quadrat wird es beschnitten wie jedes Bild. Die Zuschnitte in den Angaben zeigen, was geschieht.

### Was einer Datei fehlt

Chips an jeder Karte sagen, was zu tun ist:

* **Keine Bildbeschreibung**: Eine Seite zeigt das Bild, aber weder sie noch das Medium beschreibt es.
* **Nutzbar bis …**: Die Rechte enden in den nächsten 30 Tagen. **Abgelaufen**: Die Website zeigt die Datei nicht mehr.
* **Auf 1 Seite**, **Auf 3 Seiten** oder **Nicht verwendet**: wo die Datei steht.
* **Doppelt**: Dieselbe Datei liegt noch woanders (der Hinweis nennt, wo).

**Anzeigen** beschränkt die Ansicht auf solche Dateien: **Dateien mit Hinweisen**, **Bilder ohne Beschreibung**,
**Dateien, die keine Seite verwendet**, **Rechte abgelaufen oder bald zu Ende** oder **Doppelte Dateien**. Die
Änderungen-Ansicht nennt für jede Site, was ihren Medien fehlt, mit einem Link dorthin.

### Ablauf

Hat eine Datei **Nutzbar bis**, verschwindet sie am Tag danach von selbst von der Website, ohne Veröffentlichen: Seiten
zeigen sie nicht mehr, und ihre Adresse antwortet „nicht mehr da“. In der Redaktion bleibt sie sichtbar. Willst du sie
weiter nutzen, verlängere das Datum und veröffentliche.

### Schlagwörter

Schlagwörter vergibst du an der Karte einer Datei oder am Kopf eines Ordners, mit den Schlagwörtern der Site als
Vorschlägen. Mehrere ausgewählte Dateien bekommen oder verlieren Schlagwörter auf einmal. Chips über dem Raster filtern
nach Schlagwort (mehrere gewählt: Dateien, die alle haben; **Ohne Schlagwörter**: Dateien, die keine haben); ein Ordner
mit dem Schlagwort erscheint mit allem, was darin liegt. Bei vielen Schlagwörtern zeigen die Chips die zehn
meistgenutzten und jedes gewählte; **Alle … Schlagwörter** zeigt die übrigen, **Weniger** blendet sie wieder aus. Auch
die Bildauswahl im Formular und in der Seite filtert nach Schlagwörtern. Auf der Website erscheinen die Schlagwörter von
Dateien nicht.

### Der Bildeditor: drehen, zuschneiden, verkleinern

**Bild bearbeiten** im **Mehr ▾** der Karte eines JPEG, PNG, GIF oder WebP öffnet den Bildeditor:

![Der Bildeditor: das Foto mit einem Rahmen für den Ausschnitt, daneben die Vorlagen für geteilte Links und soziale Medien, Drehen und Spiegeln, die Seitenverhältnisse und der Ausschnitt in Pixeln.](images/de/image-editor.webp)

* **Drehen** in Vierteln und **Spiegeln**, waagerecht oder senkrecht.
* **Ausschnitt**: mit der Maus ins Bild ziehen, verschieben, an den Griffen in der Größe ändern, mit den Pfeiltasten
  bewegen, oder in Pixeln eintippen. Ein **Seitenverhältnis** hält ihn in Form (frei, das des Originals, die gängigen
  oder ein eigenes); wählst du eines, bekommst du den größten Ausschnitt um den Fokuspunkt.
* **Vorlagen** geben Form und Größe auf einmal: geteilter Link 1200 × 630, Beitrag quadratisch 1080 × 1080 und hochkant
  1080 × 1350, Story 1080 × 1920, Breitbild 1920 × 1080.
* **Größe** mit dem Schieberegler (höchstens die des Ausschnitts: vergrößert wird nicht), **Format** (JPEG, PNG, WebP)
  und **Name**.

Das Ergebnis wird ein **neues Bild** neben dem Original, mit dessen Angaben (Beschreibung, Urhebervermerk, Rechte,
Ablauf, Schlagwörter); das Original bleibt, wie es ist. Ändern sich später Urhebervermerk, Rechte oder Ablauf des
Originals, bietet Camus an, sie auf die daraus geschnittenen Bilder zu übertragen. Oder du schreibst das Ergebnis
**über das Original**: Dann zeigt jede Seite das neue Bild, und frühere Releases behalten das alte. Beides geht mit dem
nächsten Veröffentlichen live.

### Die Bibliothek

Die **Bibliothek** hält Dateien, die jede Site verwenden kann: ein Logo, eine Satzung, Fotos für mehrere Websites. Du
öffnest sie in der Medienansicht als eigene Quelle; sie funktioniert wie die Medien einer Site. Ein Verweis auf eine
Datei der Bibliothek beginnt mit `lib:` statt `ref:` (`lib:/media/logo.svg`); die Bildauswahl im Formular und in der
Seite bietet die Bibliothek ebenfalls an. Camus kennt ihre Verwendungen in allen Sites: Eine Datei, die irgendeine Site
nutzt, lässt sich nicht löschen. Zwischen einer Site und der Bibliothek lässt sich kopieren, aber nicht verschieben.

## 9. Inhalte in mehreren Sprachen

Eine Site kann ihre Seiten in mehreren Sprachen haben. Die Seiten der ersten Sprache liegen im obersten Ordner, die
jeder weiteren in einem Ordner mit ihrem Kürzel: Die englische Fassung von `/programm/konzert` liegt etwa unter
`/en/program/concert`, mit eigenem, übersetztem Namen. Welche Seite welche übersetzt, weiß jede Übersetzung selbst.

Welche Seiten es in jeder Sprache geben soll, legt ein Administrator für die Site fest (**Erwartete Übersetzungen**).
Welchen davon noch eine Fassung fehlt, steht dann unter **Aufgaben → Hinweise** (siehe [Kapitel 11](#11-aufgaben)).

Eine weitere Sprache kann auch eine eigene Adresse haben, `example.com` neben `example.de`: Das legt ein Administrator
für die Site fest (**Adressen der Sprachen**). Für dich ändert sich nichts: Ihre Seiten bleiben in ihrem Ordner, die
Vorschau zeigt sie dort, und die Links zwischen den Sprachen setzt Camus. Besucher erreichen sie ohne den Ordner
(`example.com/program/concert`); in der Vorschau und in **In der Seite bearbeiten** bleiben sie in ihrem Ordner, auf dem
Redaktionsserver.

### Eine Seite übersetzen

In der Inhalte-Ansicht zeigt jede Seite ihre Sprachen: ein Link je Fassung, und **+ EN** (oder das Kürzel einer anderen
Sprache), wo es noch keine gibt. Im Editor stehen dieselben Chips unter dem Titel.

![Die deutsche Übersetzung eines Artikels im Editor: unter ihrem Pfad der Hinweis, dass sie eine Übersetzung von „Hello Camus“ ist, und über dem Formular ihr aufgeklapptes Original.](images/de/translation.webp)

1. Klicke **+ EN** für eine englische Fassung.
2. Der Dialog schlägt die Adresse der Übersetzung vor: der Sprachordner, dann die Ordner, die schon eine Fassung in der
   Sprache haben (fest), und für den Rest die Namen des Originals. Übersetze die Namen, wo du willst; Camus prüft beim
   Tippen, ob die Adresse geht.
3. **Übersetzen** legt die Übersetzung an, mit den Texten des Originals zum Überschreiben, und öffnet sie.

Ordner, die es in der Sprache noch nicht gibt, legt Camus dabei an und merkt sich, welchen Ordner des Originals sie
übersetzen. Ebenso lässt sich ein Ordner allein übersetzen (**+ EN** an seiner Zeile).

### Was eine Übersetzung mit ihrem Original teilt

Was in jeder Sprache gleich ist, kommt aus dem Original: ein Datum, eine Uhrzeit, eine Zahl, eine Auswahl, ein Bild, ein
Link, ein Ordner. So beginnt ein Konzert auf Englisch nicht zu einer anderen Zeit. Das Formular einer Übersetzung zeigt
diese Felder mit dem Wert des Originals und ohne Eingabe, mit einem Link zum Original, wo du sie änderst. Texte,
Inhaltselemente und Schlagwörter hat die Übersetzung selbst; unter jedem Text steht, eingeklappt, der Text des
Originals. Eine [Liste von Einträgen](#listen-von-einträgen) zeigt die Einträge des Originals in seiner Reihenfolge: Du
übersetzt ihre Texte, und ein Eintrag, dessen Texte noch nicht übersetzt sind, sagt **Noch nicht übersetzt**. Einträge
werden im Original hinzugefügt, verschoben und gelöscht.

### Was eine Sprache aus einer anderen nimmt

Ein Administrator kann eine Sprache der Site auf andere zurückfallen lassen (**Ersatzsprachen**): Französisch auf
Englisch etwa. Dann zeigt eine französische Seite einen Text, der ihr fehlt, so, wie ihre englische Fassung ihn hat, und
eine Liste auf einer französischen Seite zeigt die englischen Seiten, die noch keine französische Fassung haben, unter
ihrer englischen Adresse. In **In der Seite bearbeiten** hat ein solcher Text einen gepunkteten Rahmen und sagt, wenn du
auf ihn zeigst, dass er noch nicht übersetzt ist; was du dort tippst, ist der französische Text. Eine Liste oder
Inhaltselemente, die so kommen, übersetzt du im Formular, das die Übersetzung zeigt, wie sie ist, ihre leeren Felder
leer.

### Wenn sich das Original ändert

Ändert jemand die Texte des Originals, sagt das Formular der Übersetzung es oben und zeigt unter jedem geänderten Text,
was sich geändert hat (sofern das Original so schon einmal veröffentlicht war). Hast du die Übersetzung nachgezogen,
markiert **Als aktuell markieren** sie als auf dem Stand des Originals (mit dem nächsten Speichern). In der
Inhalte-Ansicht ist eine solche Übersetzung markiert, und unter **Aufgaben → Hinweise** stehen alle beisammen. Wo die
Site KI-Unterstützung nutzt, kann **Geänderte Texte vorübersetzen** dir die Arbeit abnehmen (siehe [Kapitel
10](#10-ki-unterstützung)).

### Löschen und verschieben

Löschst du ein Original mit Übersetzungen, fragt Camus, was aus ihnen wird: Sie gehen mit, oder eine von ihnen wird das
neue Original. Verschiebst du ein Original, fragt Camus danach, ob die Übersetzungen in die passenden Ordner ihrer
Sprache mitwandern sollen; die Verbindung zwischen beiden bleibt so oder so.

### Einstellungen und Medien in anderen Sprachen

Die Texte in den Einstellungen einer Site (ein Untertitel, der Text der Fußzeile) und der Titel, die Bildbeschreibung,
die Bildunterschrift und der Urhebervermerk einer Datei haben je weitere Sprache einen eigenen Abschnitt (**Texte auf
EN** und so weiter). Leer gelassen, gilt der Text der ersten Sprache. Einen Text, den du auf dem Standard des Themes
lässt, zeigt jede Sprache so, wie das Theme ihn übersetzt: Mit dem Theme Paper heißt der Untertitel „Written on paper“
auf deutschen Seiten „Geschrieben auf Papier“, und so zeigt ihn auch das Formular.

Besucher sehen jede Seite in ihrer Sprache, die Navigation und die Texte des Themes eingeschlossen; das Theme zeigt
einen Sprachumschalter.

## 10. KI-Unterstützung

Wo eure Einrichtung einen KI-Dienst angebunden hat und eine Site ihn nutzt (ein Administrator schaltet das unter **Sites
→ Mehr → Bearbeiten … → KI-Unterstützung** ein), hilft er bei fünf Dingen; dazu kann Merope, die Hilfe-Assistentin,
Fragen zur Redaktionsoberfläche beantworten. **Nichts, was der Dienst vorschlägt, wird ohne dich gespeichert**: Eine
Übersetzung landet in deinem Entwurf, ein Text, eine Beschreibung oder ein Fokuspunkt im Formular. Prüfe jeden
Vorschlag, bevor du ihn übernimmst; der Dienst kann sich irren.

* **Vorübersetzen:** Im Editor einer Übersetzung übersetzt **Vorübersetzen** alle Texte des Originals in deinen Entwurf.
  Hat sich das Original geändert, übersetzt **Geänderte Texte vorübersetzen** (im Hinweis oben im Formular) nur, was
  sich geändert hat; deine eigenen Formulierungen bleiben, wo das Original gleich blieb. Der Dialog **+ EN** kann eine
  neue Übersetzung gleich mit vorübersetzen. Ein Text, bei dem der Dienst einen Link oder Verweis verändert hätte,
  bleibt im Original, und Camus sagt dir, welche das sind.
* **Schreiben und überarbeiten:** Neben einem Textfeld im Formular öffnet das Funkel-Symbol ein Menü: **Aus Notizen
  schreiben …**, **Verbessern**, **Kürzen**, **Teaser aus der Seite schreiben** (bei der Kurzbeschreibung),
  **Beschreibung aus der Seite schreiben** (bei der Beschreibung für Suchmaschinen) und **Nach meinen Vorgaben
  überarbeiten …**. Der Vorschlag erscheint in einem Dialog: ändern, **Übernehmen** oder **Abbrechen**. Übernommenes
  machst du im Feld mit Strg+Z rückgängig. In der Seite steht dasselbe Menü in der Leiste über einem Text (siehe [Direkt
  in der Seite bearbeiten](#direkt-in-der-seite-bearbeiten)): In einem Fließtext gilt es für den Absatz, die
  Überschrift, die Liste oder die Tabelle, in der du bist, nicht für den ganzen Text, und **Rückgängig** in der Leiste
  unten nimmt Übernommenes zurück. **Seiteneinstellungen …** hat **Beschreibung aus der Seite schreiben** unter der
  Beschreibung für Suchmaschinen.
* **Die Notiz eines Release:** Im Dialog vor dem Veröffentlichen schreibt **Notiz mit dem KI-Dienst schreiben** die
  Notiz für die Release-Historie aus den Änderungen, etwa „Konzert in den Mai verschoben, neues Plakat zum Sommerfest“.
  Sie ersetzt die Notiz im Feld; prüfe sie vor dem Veröffentlichen.
* **Bildbeschreibungen:** In den Angaben eines Bildes schlägt **Beschreibung vorschlagen** eine Bildbeschreibung in
  jeder Sprache der Site vor, mit dem Text eines Plakats im Wortlaut; ein SVG liest er aus seinem Code. Passt sie noch
  nicht? Ändere sie selbst, oder schreib darunter, was anders sein soll („bitte detaillierter“, „ohne die Adresse“), und
  wähle **Überarbeiten**; der Dienst merkt sich, worum du vorher gebeten hast. **Übernehmen** nimmt den letzten
  Vorschlag, so wie er dasteht. In der Seite schlägt das Formular eines Bildes die Beschreibung in der Sprache der Seite
  vor und übersetzt in einer Übersetzung die des Originals (siehe [Direkt in der Seite
  bearbeiten](#direkt-in-der-seite-bearbeiten)).
* **Fokuspunkte:** In den Angaben eines Bildes schlägt der Dienst den Fokuspunkt von selbst vor, einen Moment nachdem
  sie aufgehen (siehe [Fokuspunkt](#fokuspunkt)); du übernimmst ihn oder nicht.
* **Hilfe:** Wo der Hilfe-Assistent eingeschaltet ist, öffnet **Hilfe** (das Fragezeichen oben rechts) neben der Ansicht
  ein Fenster mit **Merope**, der Hilfe-Assistentin. Der Name ist der von Merope, der Frau des Sisyphos, dessen Stein
  das Logo von Camus ist: eine der Plejaden, die Schwester, die sich der Sage nach verbirgt; eine Helferin, die im
  Hintergrund bleibt, bis du sie fragst. Frag sie, wie etwas geht („Wie lege ich eine neue Seite an?“), und die Antwort
  kommt aus diesem Handbuch, mit den Abschnitten, aus denen sie stammt. Merope weiß, wo du gerade bist (Bereich, Seite
  und ihr Typ) und welche Fehlermeldung die Oberfläche dir zuletzt gezeigt hat; „Warum geht das hier nicht?“ ist also
  eine gute Frage. Nachfragen verstehen, was vorher gesagt wurde; **Neues Gespräch** fängt von vorn an. Das Gespräch
  bleibt in diesem Browser-Tab. Administratoren können das Fenster von **Redaktion** auf **Betrieb** umschalten: Dann
  beantwortet Merope Fragen zu Einrichtung und Betrieb von Camus, aus der README und den anderen Dokumenten von Camus.
* **Hilfe, die die Site kennt:** Wo bei einer Site **Hilfe-Assistent kennt die Site** angehakt ist, kennt Merope auch
  diese Site: die Seitentypen, die ihr Theme und ihre Erweiterungen mitbringen, und wo deren Seiten liegen, ihre Ordner,
  ihr Menü und die Texte ihrer Seiten, so wie sie gespeichert sind (nicht deine Entwürfe). Dann beantwortet sie auch
  Fragen wie „Wie lege ich einen neuen Arbeitskreis an?“ oder „Wo steht die Bankverbindung?“ und verlinkt die Seiten,
  aus denen die Antwort stammt.
* **Seiten von Merope:** Wo bei einer Site **Hilfe-Assistent legt Seiten an** angehakt ist, sag Merope, welche Seite sie
  anlegen soll: „Erstelle eine Seite über unser Sommerfest“, „Erstelle einen neuen Arbeitskreis Social Media“. Sie zeigt
  dir die Seite, die sie vorschlägt: Typ, Adresse, den Menüeintrag, den die Seite bekommt, ihre Texte und die Felder,
  die Merope dir überlässt. **Anlegen** legt sie an wie **Neue Seite** und öffnet sie im Editor, ebenso ein „Ja“ als
  Antwort; **Verwerfen** lässt sie fallen. Soll etwas anders sein? Sag es („Nimm Grün“, „Nenn ihn Social Media & Web“),
  und Merope schlägt sie neu vor. Weiß sie nicht, worum es gehen soll, fragt sie nach, und deine Antwort führt zum
  Vorschlag. Namen, Daten und Adressen erfindet sie nicht, und die Bilder überlässt sie dir. Angelegt wird erst mit
  deinem Klick oder Ja, und veröffentlicht ist die Seite erst, wenn du sie veröffentlichst.
* **Merope bei der Arbeit:** Wo bei einer Site **Hilfe-Assistent arbeitet mit den Werkzeugen** angehakt ist, liest
  Merope die Seiten der Site selbst und ändert sie, wenn du es ihr sagst: „Ändere den Teaser dieser Seite“, „Übersetze
  diese Seite ins Englische“, „Welche Veranstaltungen haben noch kein Bild?“. Sie verschiebt, kopiert und löscht auch
  Seiten, Dateien und Ordner, lädt eine Datei von einer Adresse im Web hoch, holt einen früheren Stand einer Seite oder
  Gelöschtes zurück, ändert das Menü und legt Aufgaben an, kommentiert und erledigt sie: „Verschiebe die alten Termine
  ins Archiv“, „Setz das Foto von dieser Adresse auf die Seite“. Unter der Antwort listet sie, was sie gelesen hat
  („Gelesen: /sites/…“), und was ein Löschen oder Verschieben mitnähme, was sie prüft, ohne zu fragen. Bevor sie etwas
  ändert, fragt sie: Eine Karte zeigt, was sie tun soll (die Werte, die sie ändert, die Seite, wie sie sie schreiben
  würde, was sie veröffentlichen würde), mit **Erlauben** und **Ablehnen**, und vor deinem Klick wird nichts
  geschrieben; schreibst du stattdessen eine neue Nachricht, bleibt es ungetan. Ihre Änderungen gehen in deinen Entwurf,
  wenn du nicht sagst, dass sie speichern soll, und sie veröffentlicht nur, wenn du es ihr sagst; eine Seite, die du
  ohne eigene Änderungen offen hast, zeigt die Änderung sofort. Sie arbeitet mit deinen Rechten und nur an dieser Site:
  Was du nicht darfst, darf sie auch nicht, und von den anderen Sites sieht sie nichts. Journal und Audit nennen dich,
  das Audit auch Merope. Ist das angehakt, legt Merope auch Seiten mit den Werkzeugen an, statt mit der Karte
  von **Hilfe-Assistent legt Seiten an**. Hat das Menü für jede Seite wie die neue einen Eintrag, trägt Merope die neue
  Seite gleich danach auch ins Menü ein, mit einer zweiten Karte zum Erlauben; sag es ihr, wenn die Seite nicht ins Menü
  soll. Sie braucht ein Modell, das Werkzeuge aufruft; welches eingerichtet ist, weiß deine Administration.
* **Bilder, die Merope zeichnet:** Wo Merope mit den Werkzeugen arbeitet, zeichnet sie auch ein einfaches Bild selbst,
  als SVG: ein Piktogramm, ein Icon, ein Diagramm („Zeichne ein Piktogramm eines Fahrrads für diese Seite“). Die Karte
  zeigt das Bild, bevor du es in die Medien lässt. Fotos und Gemälde kann sie nicht machen. Ein SVG der Site ändert sie
  auch („Mach die Sonne orange“): Die Karte zeigt es vorher und nachher, und sobald du es erlaubst, tritt das geänderte
  an seine Stelle.
* **Begriffe von anderswo:** Einen allgemeinen Begriff wie CMS oder SEO, den dieses Handbuch nicht erklärt, erklärt
  Merope in ein, zwei Sätzen aus ihrem Wissen. Wie Camus funktioniert, nimmt sie nur aus dem Handbuch.

* **Kanäle:** Wo bei einer Site **Hilfe bei den Kanälen** angehakt ist, haben manche Felder eines Kanals im Abschnitt
  **Kanäle** einer Seite **Vorschlagen** daneben (siehe [Plugins](#plugins)): Der Dienst liest die Texte der Seite und
  schlägt den Wert vor, etwa die Kategorie eines Kalenders für eine Lesung, die eigentlich ein Konzert ist. Er landet im
  Feld; speichere wie sonst. Für das Blatt (**Von Hand eintragen …**) schreibt der Dienst die Texte, die ein Kanal
  verlangt, etwa einen kurzen Tipp für ein Radio, markiert als **vom KI-Dienst geschrieben**, und einen Text, der länger
  ist, als das Formular nimmt, kürzer, markiert als **vom KI-Dienst gekürzt**, jeweils mit dem Text der Seite darunter:
  Lies ihn, bevor du ihn einträgst. Ein Text aus mehreren Zeilen im Blatt hat auch das Menü des Dienstes:
  **Verbessern**, **Kürzen**, **Nach meinen Vorgaben überarbeiten …** (und **Neu schreiben, wie der Kanal es verlangt**,
  wo der Kanal einen Text verlangt). Du siehst den Vorschlag neben dem Text, die Zeichen gegen das gezählt, was das
  Formular nimmt; **Übernehmen** behält ihn im Blatt, markiert als **überarbeitet**, für alle, die es öffnen, bis sich
  der Text der Seite ändert. **Überarbeitung verwerfen** geht zurück.

Ein Dienst auf einem eigenen Rechner kann für eine Antwort Minuten brauchen; der Dialog, der wartet, hat **Abbrechen**.
An den Dienst gehen nur die Texte oder das Bild, um die es geht; an den Hilfe-Assistenten einer Site, die es erlaubt,
auch, was er von der Site weiß und zur Frage passt, und was seine Werkzeuge von der Site lesen.

## 11. Aufgaben

Unter **Aufgaben** haltet ihr fest, was zu tun ist: „Bild in die Konzertseite“, „Bildbeschreibungen der Galerie
ergänzen“, „Die Seite ins Englische übersetzen“ oder ganz allgemein „Impressum vom Anwalt prüfen lassen“. Jede und jeder
in der Redaktion sieht alle Aufgaben, legt welche an, übernimmt und erledigt sie. Aufgaben gehören zur Arbeit an der
Website, nicht zu ihr: Sie werden nie veröffentlicht. Daneben stehen die **Hinweise**: was Camus selbst auffällt, etwa
ein Bild ohne Beschreibung (siehe [unten](#hinweise)).

### Eine Aufgabe anlegen

* in **Aufgaben** mit **Neue Aufgabe**,
* in der Inhalte-Ansicht an einer Seite, einer Datei oder einem Ordner über **Mehr ▾ → Aufgabe anlegen …**,
* im Editor einer Seite und in den **Angaben** einer Datei mit **+ Aufgabe** (unter dem Titel der Seite, oben in den
  Angaben). Dort stehen auch die offenen Aufgaben dazu; ein Klick öffnet eine.

| Feld | Bedeutung |
|---|---|
| **Titel** | was zu tun ist; das Einzige, was eine Aufgabe braucht |
| **Beschreibung** | Einzelheiten, so lang wie nötig |
| **Worum es geht** | **Nichts Bestimmtes**, eine Site oder die Bibliothek, und darin mit **Seite oder Datei wählen …** eine Seite oder Datei; von einem Ordner aus angelegt, der Ordner. **Die ganze Site** nimmt die Auswahl zurück. Bei einer Aufgabe, die es schon gibt, führt **Im Editor öffnen** (eine Datei: **Datei öffnen**, ein Ordner: **Ordner öffnen**) dorthin |
| **Für** | **Niemand Bestimmtes**, du selbst, eine Person oder **Alle mit der Rolle …** (etwa alle Publisher); **Jemand anderes …** nimmt einen Benutzernamen, den die Liste noch nicht kennt. **Selbst übernehmen** gibt sie dir |
| **Fällig** | der Tag, bis zu dem sie erledigt sein soll; danach ist sie rot markiert |
| **Status** | **Offen**, **In Arbeit** oder **Erledigt** (beim Anlegen ist sie offen) |

### Die Liste

Oben wählst du, was die Liste zeigt: **Für mich** (was dir oder einer deiner Rollen gegeben ist), **Alle offenen**,
**Von mir angelegt**, **Erledigt** oder die **Hinweise**; Camus merkt sich die Wahl in diesem Browser. **Wo** beschränkt
sie auf eine Site, die Bibliothek oder die Aufgaben **Ohne Bezug**. Oben steht, was zuerst fällig ist, Aufgaben ohne
Fälligkeit danach; unter **Erledigt** das zuletzt Erledigte zuerst.

![Die Liste der Aufgaben mit allen offenen: zwei Aufgaben für alex, eine mit Fälligkeit und der Seite, um die es geht, und ein Kommentar zu Wörtern eines Artikels.](images/de/tasks.webp)

* Das **Häkchen** am Anfang einer Zeile markiert die Aufgabe als erledigt, bei einer erledigten öffnet es sie wieder.
* **Worum es geht** führt dorthin, wo du die Arbeit machst: eine Seite in ihren Editor, eine Datei in ihre Angaben, ein
  Ordner in die Inhalte-Ansicht. Ist es inzwischen gelöscht, steht dort **Fehlt**.
* An **Aufgaben** in der Leiste links steht, wie viele offene Aufgaben für dich da sind.
* In der Inhalte-Ansicht zeigt ein Chip wie **2 Aufgaben**, dass es zu einer Seite, einer Datei oder in einem Ordner
  offene Aufgaben gibt; er führt zu diesen.

### Kommentare und Verlauf

Ein Klick auf den Titel öffnet die Aufgabe. Unter **Verlauf und Kommentare** steht, wer sie angelegt hat, wer wann ihren
Status, ihre Zuständigkeit, ihre Fälligkeit oder ihren Titel geändert hat, und was kommentiert wurde. **Kommentieren**
fügt deinen Kommentar gleich hinzu; ein Kommentar, der beim **Speichern** noch im Feld steht, kommt mit. Wer einen
Kommentar geschrieben hat, ändert ihn mit **Bearbeiten** und entfernt ihn mit **Löschen**; ein Administrator löscht
jeden. Löschen kann eine Aufgabe nur, wer sie angelegt hat, oder ein Administrator; ihre Kommentare sind dann mit ihr
weg. Erledigte Aufgaben bleiben unter **Erledigt**, bis jemand sie löscht.

Wem du eine Aufgabe gibst, erfährt per E-Mail davon; für wen eine Aufgabe ist, wer sie angelegt und wer sie
kommentiert hat, erfährt von den Kommentaren dazu, und wen eine Beschreibung oder ein Kommentar mit **@** nennt, erfährt
davon (siehe „Deine Einstellungen“). Eine Aufgabe für eine Rolle meldet niemandem etwas.

### Kommentare an einem Feld oder einer Textstelle

Im Editor einer Seite kommentierst du gleich dort, wo es etwas zu sagen gibt: an einem Feld oder an Wörtern seines
Textes.

![Ein Kommentar, an seinem Feld geöffnet: die Wörter, an denen er steht, der Kommentar und eine Antwort, jede mit Bearbeiten und Löschen, ein Feld für eine weitere Antwort und die Buttons Als Aufgabe öffnen, Verschieben, Erledigen, Schließen und Antworten.](images/de/comment.webp)

* Jedes Feld hat am Ende seiner Beschriftungszeile eine Sprechblase; in der Tabellenansicht einer Liste erscheint sie
  an der Zelle, auf die du zeigst oder in der du arbeitest. Ein Klick darauf kommentiert das ganze Feld; markierst du
  vorher Wörter im Feld (auch im Titel), kommentiert er diese. Strg+Alt+M (auf dem Mac ⌃⌥M) tut dasselbe in dem Feld,
  in dem du bist. Eine Auswahlliste musst du dafür nicht aufklappen. Der Dialog zitiert, was du markiert hast: Schreib
  deinen Kommentar und klick dort auf **Kommentieren**.
* Jeder offene Kommentar steht unter seinem Feld, als Chip mit dem, der ihn geschrieben hat, und seinen ersten Worten;
  die Wörter, an denen er steht, sind markiert, im Feld und in der Vorschau. Ein Klick öffnet ihn mit der Stelle, dem
  Kommentar und den Antworten; wieder geschlossen, sind seine Wörter im Feld ausgewählt. **Antworten** fügt deine
  Antwort hinzu, **Erledigen** schließt ihn ab (er verschwindet vom Feld), **Wieder öffnen** holt einen erledigten
  zurück, und **Als Aufgabe öffnen** zeigt ihn mit allen Feldern einer Aufgabe.
* **Bearbeiten** und **Löschen** neben dem Kommentar und jeder Antwort gibt es für den, der sie geschrieben hat; ein
  Administrator löscht jede. Ein geänderter Kommentar sagt **(bearbeitet)**, und wen sein neuer Text mit @ nennt,
  erfährt davon. Eine gelöschte Antwort hinterlässt **Kommentar gelöscht**, damit die anderen in ihrer Reihenfolge
  lesbar bleiben; wer den Kommentar selbst löscht, löscht ihn mit seinen Antworten.
* **Verschieben** setzt den Kommentar an andere Wörter oder ein anderes Feld: Jedes Feld zeigt jetzt anstelle der
  Sprechblase einen Pfeil (**Hierhin verschieben**). Markiere zuerst die Wörter, oder klick für das ganze Feld nur auf
  seinen Pfeil. **Abbrechen** in der Leiste unten im Fenster oder Esc lässt ihn, wo er war.
* **In der Seite selbst** (siehe [Direkt in der Seite bearbeiten](#direkt-in-der-seite-bearbeiten)) siehst und schreibst
  du dieselben Kommentare: Ihre Wörter sind markiert, und eine Sprechblase am Rand des Textes öffnet jeden, zum
  Antworten und Erledigen. Für einen neuen wählst du Wörter und klickst auf die Sprechblase in der Leiste über dem Text;
  ohne gewählte Wörter gilt der Kommentar dem ganzen Feld. Bei einem Bild, einem Datum oder Schlagwörtern steht sie oben
  in dem kleinen Formular, das ein Klick öffnet, und Strg+Alt+M geht auch hier. **Kommentare** im Menü **Mehr** sagt,
  wie viele offen sind, und listet sie auf, auch die an Feldern, die die Seite nicht zeigt. Das Auge blendet alle aus.
  Verschieben kannst du einen Kommentar im Formular.
* Ein Kommentar bleibt bei seinen Wörtern, während sich der Text um sie herum ändert, auch wenn jemand das YAML
  bearbeitet oder das Inhaltselement verschiebt: Camus findet die Wörter an ihnen selbst und an dem wieder, was davor
  und danach stand. Sind sie weg, bleibt der Kommentar an seinem Feld und sagt **Die Stelle, an der er stand, hat sich
  geändert**.
* Ein Kommentar ist eine Aufgabe zur Seite: Er steht bei den offenen Aufgaben über dem Formular und unter **Aufgaben**,
  dort mit dem Feld und den Wörtern, an denen er steht. Sein Link öffnet den Editor an seiner Stelle.
* Tipp **@** und den Anfang eines Namens, und Camus bietet die Leute an, die es kennt. Wen du so nennst (@anna),
  erfährt per E-Mail davon, mit einem Link zur Stelle. Das geht auch in der Beschreibung und den Kommentaren jeder
  Aufgabe.
* Ein Kommentar an einem Feld eines Eintrags einer Liste wandert mit dem Eintrag, wenn du ihn verschiebst; solange der
  Eintrag zugeklappt ist, steht er unter seinem Kopf. Ist der Eintrag gelöscht, steht der Kommentar an der Liste und
  sagt, dass sich seine Stelle geändert hat.

### Wenn sich die Seite ändert

* **Verschieben und Umbenennen** (einer Seite, einer Datei, eines Ordners, einer Site): Die Aufgaben gehen mit, und ihr
  Verlauf sagt es.
* **Kopieren und Duplizieren:** Die Aufgaben bleiben beim Original.
* **Löschen:** Die Aufgabe bleibt und sagt **Fehlt**. Holst du die Seite zurück, gehört die Aufgabe wieder zu ihr.

### Hinweise

Unter **Hinweise** steht, was Camus selbst auffällt; die Zahl am Reiter sagt, wie viele es sind. Camus rechnet die
Hinweise bei jedem Öffnen neu aus: Ist die Sache behoben, ist der Hinweis weg. Jeder Hinweis führt mit einem Knopf
dorthin, wo du ihn behebst.

| Hinweis | Was ihn auslöst | Der Knopf |
|---|---|---|
| **Verweis ins Leere** | eine Seite verweist auf etwas, das es nicht gibt; so lässt sich nicht veröffentlichen | **Beheben**: der Editor der Seite |
| **Seite nicht lesbar** | eine Seite, die Camus nicht lesen kann (meist außerhalb von Camus geschrieben); auch sie hält das Veröffentlichen auf | **Beheben**: der Editor, Reiter YAML |
| **Verweis auf etwas, das offline geht** oder **das offline ist** | eine Seite verweist auf eine Seite, ein Bild oder ein Dokument, das die Website zu einem Zeitpunkt verlässt (siehe [Eine Seite zu einem Zeitpunkt offline nehmen](#eine-seite-zu-einem-zeitpunkt-offline-nehmen)), und bleibt selbst länger | **Prüfen**: der Editor der Seite |
| **Kein Sprachpaket für Französisch** | die Site hat Inhalte in einer Sprache, für die Camus kein Sprachpaket hat: Ihre Besucher sehen die Texte von Camus dort auf Englisch (Suche, Formulare, Konten, Datumsangaben) | **Zu den Sprachen**: die Karte **Sprachen** unter **Erweiterungen**, wo die Administration ein Paket installiert |
| **Nutzungsrechte abgelaufen** oder **enden bald** | das Ablaufdatum einer Datei ist vorbei oder in den nächsten 30 Tagen | **Prüfen**: die Angaben der Datei |
| **Bild ohne Beschreibung** | eine Seite zeigt ein Bild ohne eigene Beschreibung, und die Datei hat auch keine | **Beschreiben**: die Angaben der Datei, wo die Site es nutzt mit Vorschlag der KI |
| **Seite in einer älteren Form** | ihr Typ oder ihre Elemente haben sich mit einer neueren Version ihrer Erweiterung geändert, und die Seite ist noch, wie sie geschrieben wurde (der Hinweis sagt, was das Migrieren ändert: ein Feld umbenannt oder weg, eine Option umbenannt, ein Element, das ein anderes wird) | **Migrieren**: bringt sie und ihre Entwürfe sofort in die neue Form, jede Änderung dort, wo sie im Text steht |
| **Barrieren auf der Seite** | die Prüfung der Barrierefreiheit findet etwas im Inhalt einer Seite (siehe [Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)) | **Beheben**: der Editor der Seite |
| **Übersetzung veraltet** | das Original hat sich seit der Übersetzung geändert | **Aktualisieren**: der Editor der Übersetzung |
| **Keine Fassung in EN** | eine Seite in einem Ordner, den die Site in jeder Sprache erwartet, hat diese Fassung noch nicht | **Übersetzen …**: der Dialog aus [Kapitel 9](#9-inhalte-in-mehreren-sprachen) |

* **Als Aufgabe übernehmen** macht aus einem Hinweis eine Aufgabe mit passendem Titel, für wen du willst. Sie erledigt
  sich von selbst, sobald der Hinweis weg ist; ihr Verlauf sagt dann „Camus hat sie erledigt“. Öffnest du sie wieder
  oder gibst ihr einen anderen Gegenstand, ist sie eine gewöhnliche Aufgabe. Hat ein Hinweis schon eine Aufgabe, steht
  sie an seiner Stelle.
* **Nicht nötig** blendet eine fehlende Übersetzung aus, die es nicht braucht, etwa die des Impressums, oder eine
  Sprache, mit der die Site ohne Paket auskommt. Die ausgeblendeten stehen eingeklappt unter der Liste; **Doch nötig**
  holt einen zurück. Die anderen Hinweise lassen sich nicht ausblenden: Sie gehen, wenn die Sache behoben ist (ein Bild,
  das nur schmückt, markierst du in seinen Angaben als **Nur Schmuck**).
* **Wo** beschränkt die Hinweise auf eine Site oder die Bibliothek. Für eine Site lädt **Bericht zur Barrierefreiheit**
  daneben herunter, was die Prüfung der Barrierefreiheit in allen ihren Seiten findet, als CSV-Datei, eine Zeile je
  Fund.

## 12. Veröffentlichen

### Arbeitsstand und Live-Stand

Was gespeichert ist, ist der **Arbeitsstand** der Redaktion. Die Website zeigt den **Live-Stand**, ein Release. Ein
Release ist ein fester Schnappschuss: Es ändert sich nie mehr, und Camus hebt jedes auf. Veröffentlichen macht aus dem
Arbeitsstand (oder einem Teil davon) ein neues Release und schaltet es live. **Entwürfe werden nie veröffentlicht**, nur
was gespeichert ist.

### Workspaces: getrennt arbeiten

Manchmal arbeitet eine Gruppe an einem Teil einer Site, der weder live gehen noch vom Rest der Redaktion gesehen werden
soll, bevor er fertig ist: die Seiten eines Vorstands, der Relaunch eines Blogs. Dafür legt ein Publisher unter
**Workspaces** einen **Workspace** an: einen Titel, die Site, die Ordner und Seiten, die sich darin ändern lassen, und
seine Mitglieder. Ordner und Seiten wählst du mit **Auswählen …** im Baum der Site (ein Ordner umfasst alles darin,
**Die ganze Site** alles); einen Ordner, den es noch nicht gibt, gibst du in der Suche als Pfad ein, etwa `/intern`. Die
Mitglieder, Manager und Reviewer wählst du ebenso aus: Personen, Gruppen und Rollen, jeweils in einem Reiter. Wen Camus
noch nicht kennt, gibst du mit Namen ein.

* **Darin arbeiten:** Wähle unter **Workspaces** **Hier arbeiten** oder den Workspace im Umschalter oben. Die Kopfleiste
  hat dann eine farbige Linie, damit du immer weißt, wohin deine Änderungen gehen. Alles, was du speicherst, geht in den
  Workspace; der Arbeitsstand und die anderen Workspaces sehen es nicht. Den Rest der Site siehst du, wie er live ist:
  Du kannst ihn lesen, aber nur die Ordner und Seiten des Workspace ändern (bei einer Seite außerhalb sagt es der
  Editor). **Zurück zum Arbeitsstand** (oder **Arbeitsstand** im Umschalter) verlässt ihn; deine Änderungen bleiben
  darin.
* **Veröffentlichen:** Solange du darin arbeitest, zeigt **Änderungen** die Änderungen des Workspace, und du
  veröffentlichst sie wie gewohnt oder reichst sie zur Freigabe ein. Was daneben liegt, bleibt, wie es live ist. Der
  Arbeitsstand übernimmt, was veröffentlicht wurde, überall dort, wo es dort niemand geändert hat.
* **Konflikte:** Ist eine Seite des Workspace inzwischen in einem anderen Stand live gegangen (jemand hat sie etwa aus
  dem Arbeitsstand veröffentlicht), markiert **Workspaces** sie als **Konflikt**. **Behalten** behält deine Fassung
  (Veröffentlichen überschreibt dann die andere); **Aufgeben** verwirft deine Änderung; **Zusammenführen …** verbindet
  die beiden Fassungen Feld für Feld: Was nur die Live-Fassung geändert hat, wird übernommen, und für jedes Feld, das
  beide geändert haben, wählst du **Workspace** oder **Live**. Ein längerer Text wird Zeile für Zeile verbunden:
  Absätze, die nur eine Seite geändert hat, kommen von ihr, und nur wo beide dieselben Zeilen geändert haben, wählst du,
  mit den Zeilen darum zur Orientierung (**Beide: erst Workspace, dann Live** behält beide). Bis dahin kann der
  Workspace sie nicht veröffentlichen.
* **In den Arbeitsstand:** Eine Änderung kann auch ohne Veröffentlichen in den Arbeitsstand gehen: **In den
  Arbeitsstand** für eine, **Alle in den Arbeitsstand …** für alle. Sie verlässt den Workspace (der dort wieder den
  Live-Stand zeigt) und wird aus dem Arbeitsstand veröffentlicht wie jede Änderung dort; geschrieben hat sie weiterhin,
  wer sie im Workspace geschrieben hat, auch für die Vier-Augen-Freigabe, und wo eure Einrichtung jede Speicherung
  aufbewahrt, zeigt ihr Verlauf im Arbeitsstand die Speicherungen aus dem Workspace. Hat jemand dieselbe Seite
  inzwischen im Arbeitsstand geändert, fragt Camus zuerst: **Überschreiben** ersetzt dessen Fassung, **Nur die anderen**
  lässt diese Seite im Workspace, und **Zusammenführen …** neben der Seite verbindet die beiden Fassungen wie bei einem
  Konflikt (**Workspace** oder **Arbeitsstand**, wo beide dasselbe geändert haben); die zusammengeführte Seite geht in
  den Arbeitsstand.
* **Verwerfen:** Unter **Workspaces** lassen sich die Änderungen eines Workspace einzeln verwerfen, oder alle auf einmal
  mit **Alle verwerfen …**.
* **Exklusiv:** Ein Workspace kann seine Ordner und Seiten halten: Solange er besteht, ändert sie niemand im
  Arbeitsstand.
* **Manager:** Ein Workspace kann Manager haben, genannt wie seine Mitglieder (sie brauchen die Rolle `editor`). Sie
  ändern, wer darin arbeitet, seinen Titel und seine Beschreibung (**Mehr ▾ → Bearbeiten …**, ohne das, was er umfasst),
  und nur sie übernehmen seine Änderungen in den Arbeitsstand. Ohne Reviewer veröffentlichen sie ihn unter
  **Änderungen**, auch ohne die Rolle `publisher`, und geben frei, was seine Mitglieder einreichen, außer wenn jedes
  Veröffentlichen eine Freigabe braucht. Ein Mitglied verwirft dann nur die Änderungen, die es allein geschrieben hat;
  die anderen verwirft ein Manager. Die Karte zeigt ihnen **Du verwaltest ihn**.
* **Reviewer:** Ein Workspace kann Reviewer haben, genannt wie seine Mitglieder (mit Namen, nach Gruppe oder nach
  Rolle; sie brauchen die Rolle `editor`). Dann geht, was er ändert, erst live, wenn einer von ihnen es freigegeben hat:
  **Änderungen** bietet **Zur Freigabe einreichen** statt **Veröffentlichen**, auch für Publisher und auch, wo
  Veröffentlichen sonst keine Freigabe braucht, und unter **Freigaben** geben nur seine Reviewer es frei oder lehnen es
  ab, nicht die Publisher; wie immer gibt niemand frei, was er selbst eingereicht oder geschrieben hat. Die Karte des
  Workspace nennt seine Reviewer und zeigt ihnen **Du prüfst ihn**; die Zahl neben **Freigaben** zählt, was auf sie
  wartet. In den Arbeitsstand gehen Änderungen ebenfalls nur durch einen Reviewer, und nur solche, die er nicht selbst
  geschrieben hat. Reviewer können mit **Hier arbeiten** in den Workspace hineinschauen.
* Ein Publisher ändert und löscht Workspaces (**Mehr ▾**). Einen zu löschen verwirft seine Änderungen; was er
  veröffentlicht hat, bleibt live.

### Vor dem Veröffentlichen zeigen: Vorschau-Links

Um eine neue oder geänderte Seite jemandem zu zeigen, der keinen Zugang zur Redaktionsoberfläche hat, bevor sie live
geht, erstellst du einen **Vorschau-Link**: eine Adresse, die die Seite allen zeigt, die sie haben, ohne Anmeldung, für
einige Tage. **Mehr ▾ → Vorschau-Link …** an einer Seite oder einem Ordner in der Inhalte-Ansicht (oder im Editor)
öffnet den Dialog: Wähle, wie lange er **gültig** ist (eine Woche, wenn du nichts anderes wählst, höchstens so lange,
wie der Server erlaubt, ohne eigene Einstellung 30 Tage), gib nach Belieben eine **Notiz** ein (für wen er ist,
etwa) und wähle **Link erstellen**. Der Link wird gleich kopiert; schicke ihn, wie du magst.

* **Was er zeigt:** die Seite im gespeicherten Stand, bei einem Ordner jede Seite darin, auch in den Ordnern darunter.
  Was du später speicherst, ist ebenfalls zu sehen, bis der Link endet; **Entwürfe** und Änderungen in der
  Direktbearbeitung, die nicht gespeichert sind, nicht. Erstellt, während du in einem Workspace arbeitest, zeigt der
  Link den Workspace.
* **Was die Empfänger sehen:** die Seite in ihrem echten Aussehen, mit einem Band oben: „Vorschau, nicht
  veröffentlicht“, bis wann der Link gilt, und der Weg zurück zum Anfang der Vorschau. Links zwischen den Seiten der
  Vorschau funktionieren. Ein Link auf eine Seite außerhalb sagt „Nicht Teil dieser Vorschau“, mit der Adresse, die die
  Seite auf der Website hat. Bilder und Dateien, die die Seiten verwenden, sind ebenfalls zu sehen, auch neue und
  geschützte; Listen, Übersichten und die Suche nennen nur die Seiten der Vorschau und was live und für alle sichtbar
  ist, damit nichts hinausgelangt, was anderswo wartet. Ein Teil der Site, der vor dir verborgen ist, erscheint auch
  nicht: Einen Ordner, der einen enthält, kannst du nicht verlinken, und ein Teil, den du nicht mehr siehst, fällt aus
  deinen Links heraus.
* **Wann er endet:** zu seiner Zeit, wenn du ihn **zurückziehst**, und von selbst, wenn du die Site nicht mehr
  bearbeiten darfst oder der Workspace, den er zeigt, gelöscht wird. Ein Link folgt seiner Seite, wenn sie verschoben
  oder umbenannt wird.
* **Deine Links:** der Dialog einer Seite listet die Links, die sie zeigen, mit ihrer Gültigkeit, ihrer Notiz und wann
  sie zuletzt geöffnet wurden, zum erneuten **Kopieren** oder **Zurückziehen**; das **Dashboard** listet alle deine
  unter **Meine Vorschau-Links**. Ein Administrator sieht die Links aller und zieht sie zurück.

Wer den Link hat, sieht, was er zeigt; ein Passwort gibt es nicht. Schicke ihn nur an die, für die er gedacht ist, und
ziehe ihn zurück, wenn er seinen Zweck erfüllt hat. Suchmaschinen wird gesagt, Vorschau-Seiten in Ruhe zu lassen.

### Die Änderungen-Ansicht

**Änderungen** zeigt, was sich gegenüber der Website geändert hat, gruppiert nach Site, Theme und Erweiterung: jede
Datei als neu, geändert oder gelöscht, Seiten mit **Verlauf** (der Vergleich mit dem Live-Stand) und
**Zurücknehmen**. Eine Seite steht mit ihrem Titel und ihrer Adresse auf der Website da, mit den Feldern, die sich in
ihr geändert haben („Geändert: Titel, Text“), ein Bereich einer Site mit dem Titel seiner Seite. Du wählst, was live
gehen soll:

![Die Änderungen-Ansicht: was live ist, ein Antrag, der auf seinen Zeitpunkt wartet, die Änderungen der Demo-Site, die sich einzeln zeigen lassen, und der Button, der sie prüft und veröffentlicht.](images/de/changes.webp)

* **Prüfen & veröffentlichen** an einer Gruppe veröffentlicht sie: Camus prüft erst, zeigt eine Zusammenfassung mit
  einer Notiz für die Release-Historie und schaltet dann live. Die Notiz sagt zuerst, was sich ändert („Neu: Sommerfest,
  2 Dateien · Geändert: Startseite“): Lass sie stehen oder schreib darüber. Wo die Site den KI-Dienst zum Schreiben
  nutzt, sagt sie mit **Notiz mit dem KI-Dienst schreiben** auch, was sich in den Seiten geändert hat. Mehrere
  angehakte Gruppen gehen zusammen live („2 Gruppen zusammen prüfen & veröffentlichen …“), etwa ein Theme und eine
  Erweiterung, die einander brauchen.
* **Nur einen Teil einer Site:** In einer Site hakst du die Bereiche ab (die Ordner und Seiten auf ihrer obersten
  Ebene) oder, in der aufgeklappten Liste, einzelne Änderungen; ein Bereich, von dem nur manche Änderungen gewählt sind,
  ist halb angehakt. **Alle abwählen** nimmt alle Haken heraus und klappt die Liste auf, damit du einzelne wählst,
  **Alle auswählen** setzt sie wieder. **Auswahl prüfen & veröffentlichen** nimmt dann nur, was angehakt ist.
* **Alles veröffentlichen …** nimmt alles auf einmal.

Was du nicht auswählst, bleibt, wie es live ist. Legt eine Änderung neu fest, wer etwas sehen darf (siehe [Wer eine
Seite sehen darf](#wer-eine-seite-sehen-darf)), nennt **Wer was sehen darf** jede Adresse, die es betrifft, in den
Änderungen wie in der Prüfung vor dem Veröffentlichen: Schau es dir an, bevor eine geschützte Seite für alle sichtbar
wird.

**Nur meine**, oben in **Änderungen** und in der Karte **Noch nicht veröffentlicht** des **Dashboards**, listet die
Änderungen, die du gespeichert hast und die noch nicht live sind, aus allen Sites, mit
**Auswahl prüfen & veröffentlichen**: dieselbe Liste wie **Alle meine Änderungen** im Editor (siehe unten). Wer eine
Änderung gespeichert hat, weiß Camus aus seinem Protokoll der Speicherungen; in einem Workspace aus dem des Workspace.
Änderungen, die niemand in Camus gespeichert hat, auf der Platte geänderte oder durch einen Import gekommene Dateien,
stehen nur unter allen Änderungen.

### Aus dem Editor veröffentlichen

Um eine Seite live zu bringen, musst du sie nicht verlassen. **Veröffentlichen …** neben **Speichern** speichert, was
noch nicht gespeichert ist, und fragt, was live gehen soll:

* **Diese Seite**, wenn du nichts anderes wählst: die Seite, wie sie gespeichert ist, mit den Bildern und Dateien, die
  sie zeigt und die noch nicht live sind, etwa einem neuen Bild. Die Seiten, auf die sie verlinkt, gehen nicht mit; ist
  eine davon noch nicht live, nennt die Prüfung sie, wie bei jedem Veröffentlichen.
* **Alle meine Änderungen**: jede Änderung, die du gespeichert hast und die noch nicht live ist, aus allen Sites, als
  Liste mit Kästchen. Eine Änderung, an der auch jemand anderes gearbeitet hat oder die auch außerhalb von Camus gemacht
  wurde, ist zuerst nicht angehakt und sagt es („auch von Anna“): Mit ihr ginge auch deren Arbeit live. Eine, die auf
  Freigabe wartet oder gerade veröffentlicht wird, ist ebenfalls nicht angehakt.

**Prüfen …** geht weiter wie unter **Änderungen**: die Prüfung, eine Notiz, der Zeitpunkt. Ohne das Recht zu
veröffentlichen heißt der Knopf **Zur Freigabe einreichen …** und reicht ein, was du gewählt hast. Danach sagt die Zeile
unter dem Titel, wie die Seite steht: **Live wie gespeichert**, **Änderungen noch nicht live**, **Noch nie
veröffentlicht**, **wartet auf Freigabe**, **geht am … live** oder **wird veröffentlicht**.

**Bearbeitest du in der Seite**, steht **Veröffentlichen …** (oder **Zur Freigabe einreichen …**) in der Leiste unten.
Dort geht es immer nur um diese Seite, mit den Bildern und Dateien, die sie zeigt: Der Knopf speichert, was noch nicht
gespeichert ist, und zeigt gleich die Prüfung, mit Notiz und Zeitpunkt, über der Seite. Hat inzwischen jemand anderes
die Seite gespeichert, fragt Camus zuerst danach und veröffentlicht nichts. Ist die Seite live wie gespeichert, sagt
eine Meldung, dass es nichts zu veröffentlichen gibt.

### Wenn es dauert

Bevor ein Release live geht, rechnet Camus jedes Bild, das seine Seiten zeigen, in die Größen und Formate um, die die
Browser verlangen, damit Besucher sie sofort bekommen, und liest die Wörter der Seiten für die Suche der Site. Meist
dauert das einen Moment: So lange dreht sich ein Kreis im angeklickten Knopf, und im Dialog lässt sich nichts mehr
ändern, denn was er schickt, steht fest. Dauert es länger, sagt eine Meldung „Das Release wird vorbereitet“, und
**Änderungen** und **Freigaben** zeigen oben, wie weit es ist („Bildvarianten 37 von 120“). Du kannst weiterarbeiten
oder das Fenster schließen; ist es fertig, geht das Release live, und eine Meldung sagt es. Das erste Veröffentlichen
nach einem Update von Camus oder einer Änderung am Theme kann eine ganze Weile dauern; danach werden nur neue Bilder
umgerechnet.

Bis dahin zeigt **Änderungen** weiter, was das Release live bringt, markiert mit **wird veröffentlicht** und ohne Knopf
dafür; **Alles veröffentlichen …** ist ausgegraut, solange alles unterwegs ist. Was du in der Zwischenzeit änderst,
veröffentlichst du wie immer: Es wartet, bis es an der Reihe ist, und baut auf dem Release auf, das gerade vorbereitet
wird. Eine Seite, die du dazwischen noch einmal geändert hast, sagt **seit dem Veröffentlichen geändert**. Dieselben
Änderungen ein zweites Mal live zu bringen, lehnt Camus ab.

Gibt es nichts zu veröffentlichen, bietet **Änderungen** **Neu veröffentlichen …** an. Nach einem Update von Camus ist
das manchmal sinnvoll: Der Inhalt bleibt, wie er ist, aber das neue Release nimmt mit, was die neue Version daraus
macht, etwa die Bildvarianten. Mit der Vier-Augen-Freigabe heißt der Knopf **Neu zur Freigabe einreichen …**.

### Was das Veröffentlichen prüft

Camus veröffentlicht nichts, was die Website kaputt machen würde. Wo du nicht veröffentlichen kannst, sagt es, warum
und was zu tun ist, mit einem Link zur Stelle:

* **Kaputte Verweise:** ein Link, ein Bild oder eine Liste zeigt auf etwas, das es nicht gibt (oder nicht mehr, weil du
  es löschst);
* **fehlende Pflichtangaben** und Werte, die nicht passen (ein Datum wie `2026-9-1`, eine Zahl außerhalb ihres
  Bereichs);
* **Veranstaltungen ohne gültigen Beginn**;
* **Fehler der Barrierefreiheit** im Inhalt der Seiten, die es ändert, darunter ein unbeschriebenes Bild, wo die Site
  Barrierefreiheit verlangt (siehe [Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt));
* **Probleme des Themes** oder einer Erweiterung.

Entwürfe und der Arbeitsstand dürfen all das enthalten: Geprüft wird erst, was live gehen soll. Der Dialog nennt auch
die Seiten, die er veröffentlicht und in denen die Prüfung der Barrierefreiheit etwas findet (siehe
[Barrierefreiheit](#barrierefreiheit-was-menschen-aussperrt)); wo die Site keine Barrierefreiheit verlangt, hält ihn das
nicht auf.

### Die Vier-Augen-Freigabe

Ist sie eingerichtet, oder hast du nicht die Rolle Publisher, veröffentlichst du nicht selbst, sondern **reichst ein**:
Die Knöpfe heißen dann **Prüfen & einreichen** und **Alles zur Freigabe einreichen …**. Ein Release geht live, sobald es
jemand freigibt, der es weder eingereicht noch eine seiner Änderungen geschrieben hat.

* **Eingereichtes** ist unter Änderungen markiert („wartet auf Freigabe“) und lässt sich nicht zweimal einreichen.
  Änderst du danach eine eingereichte Datei, ändert das den Antrag nicht: Freigegeben geht er so live, wie er
  eingereicht wurde. **Neu einreichen** ersetzt deinen Antrag durch den jetzigen Stand.
* Unter **Freigaben** stehen die wartenden Anträge, jeder mit Einreicher und den Autoren seiner Änderungen. Dort kannst
  du **Freigeben** („Freigeben und live schalten“), mit Begründung **Ablehnen** oder deinen eigenen **Zurückziehen**.
  Ein Antrag, über den du nicht entscheiden darfst, sagt, warum.
* **Prüfen** öffnet einen Antrag auf einer eigenen Seite: links seine Änderungen, rechts die gewählte, so wie sie
  eingereicht wurde, verglichen mit dem Live-Stand. Eine Seite zeigt, was sich geändert hat, Feld für Feld, im YAML oder
  **nebeneinander**, wie Besucher sie sehen; ein Bild vorher und nachher, jede andere Datei Zeile für Zeile. **Nächste**
  führt durch alle, ein Haken markiert, was du angesehen hast. **Ansehen wie live** öffnet die Website in einem neuen
  Tab so, wie der Antrag sie live bringt. Entscheiden kannst du auf derselben Seite; auch der Link in der E-Mail führt
  dorthin.
* **Mehrere Freigaben:** Manche Änderungen brauchen mehr als eine Freigabe, etwa eine aus Compliance und eine von einem
  Publisher; das richtet ein, wer Camus betreibt. Ein solcher Antrag nennt die Freigaben, die er braucht, wer sie bisher
  gegeben hat und welche du geben kannst. Er geht mit der letzten live; bis dahin sagt er, worauf er noch wartet. Hat
  eine Freigabe eine Frist, sagt der Antrag, wann sie fällig ist, und markiert sie als **überfällig**, sobald die Frist
  vorbei ist; wer sie geben kann, bekommt vorher eine Erinnerung per E-Mail.
* **Freigeben ohne die Rolle Redakteur:** Wer nur entscheidet, ein Publisher oder etwa Compliance, braucht die Rolle
  `editor` nicht. Die Redaktionsoberfläche zeigt ihm dann **Freigaben** und die Prüfseite eines Antrags, samt der
  Website, wie sie live geht, und sonst nichts: Inhalte ändert er nicht.
* Ein Antrag lässt sich freigeben, sobald sein Release vorbereitet ist (siehe „Wenn es dauert“); bis dahin sagt er es.
* Ist inzwischen etwas anderes an denselben Seiten live gegangen, ist ein Antrag veraltet und muss neu eingereicht
  werden.
* Geht genau das, was ein Antrag enthält, ohne ihn live (du veröffentlichst dieselben Änderungen selbst, oder im
  Notfall), ist er erledigt: Er steht dann unter den entschiedenen als „direkt veröffentlicht“.
* **Im Notfall** (eine falsche Telefonnummer, eine Rechtsfrage) darf, wer die Notfallrolle hat, sofort veröffentlichen,
  mit Begründung: **Notfall: sofort veröffentlichen …**. Jemand anderes bestätigt es danach unter **Freigaben**.
* **Per E-Mail** erfährst du von einem Antrag, über den du entscheiden darfst, und davon, was aus deinen wurde (siehe
  „Deine Einstellungen“).

### Zu einem Zeitpunkt veröffentlichen

Soll etwas erst später live gehen, etwa eine Pressemitteilung am Montag um 9 Uhr, wählst du im Dialog vor dem
Veröffentlichen unter **Wann geht es live?** statt **Jetzt** das Feld **Am** und darin Datum und Uhrzeit (in deiner
Zeitzone). Der Knopf heißt dann **Planen**; mit der Vier-Augen-Freigabe reichst du es für diesen Zeitpunkt ein.

![Der Dialog vor dem Veröffentlichen: das Ergebnis der Prüfung, was sich ändern würde, eine Änderung, die auf ihren Zeitpunkt wartet, eine Notiz für die Release-Historie und „Wann geht es live?“, jetzt oder zu Datum und Uhrzeit.](images/de/publish.webp)

* **Bis dahin** wartet es unter **Freigaben**, mit dem Zeitpunkt („Geht am … live.“), und unter Änderungen ist es
  markiert („geplant“, je Datei „geht am … live“). Zu seinem Zeitpunkt geht es von selbst live, auch wenn niemand
  angemeldet ist; eine Meldung sagt es, wenn du gerade in der Redaktion bist.
* **Es bleibt draußen:** Was auf seinen Zeitpunkt wartet, nimmt kein anderes Veröffentlichen vorher mit, auch nicht
  **Alles veröffentlichen …**. Der Dialog nennt es („… bleibt bis dahin draußen“). Willst du es doch mitnehmen, hakst du
  **Mitnehmen** an, wenn du selbst einreichst oder planst: Das ersetzt den Antrag, mit seinen Änderungen, wie sie jetzt
  sind.
* **Freigeben:** Ein Antrag mit Zeitpunkt, der vorher freigegeben wird, wartet danach als „geplant“ auf seine Zeit.
  Im Dialog kannst du auch **Jetzt** wählen oder einen anderen Zeitpunkt. Wird er erst nach seinem Zeitpunkt
  freigegeben, geht er sofort live.
* **Verschieben oder vorziehen:** An einem geplanten Antrag ändert **Zeitpunkt ändern …** die Zeit, **Jetzt
  veröffentlichen** schaltet ihn sofort live, **Zurückziehen** sagt ihn ab (die Änderungen bleiben im Arbeitsstand). Den
  Zeitpunkt ändert, wer ihn geplant oder eingereicht hat; ist er schon freigegeben, wer ihn freigeben darf.
* **Wenn es nicht klappt:** Geht vor dem Zeitpunkt etwas anderes an denselben Seiten live, kann der Antrag nicht mehr
  zu seiner Zeit live gehen; **Freigaben** sagt das schon vorher („veraltet“). Er steht dann unter den entschiedenen als
  „Zeitpunkt verpasst“, mit dem Grund, und du planst die Änderungen neu.

### Eine Seite zu einem Zeitpunkt offline nehmen

Soll eine Seite die Website zu einem Zeitpunkt verlassen, etwa eine Einladung, wenn ihr Abend vorbei ist, gibst du ihr
im Editor unter **Metadaten** oder in der Seite unter **Mehr ▾ → Seiteneinstellungen …** den Zeitpunkt: **Offline ab**,
ein Datum mit oder ohne Uhrzeit (ein Datum allein gilt ab Beginn dieses Tages). Speichern und veröffentlichen wie immer:
Wie jede Änderung gilt der Zeitpunkt, sobald er veröffentlicht ist.

* **Ab dann** zeigt die Website die Seite nicht mehr, von selbst und ohne dass jemand veröffentlicht: Ihre Adresse
  antwortet mit „nicht mehr vorhanden“, Listen und Übersichten lassen sie weg, ein Link auf sie behält nur seinen Text,
  und weder die Suche der Site noch die Sitemap für Suchmaschinen nennt sie. Eine Übersetzung geht mit ihrem Original.
* **Hier bleibt sie:** Die Redaktion sieht die Seite weiter, und die Liste ihres Ordners markiert sie: „offline ab …“,
  solange ihr Zeitpunkt bevorsteht, „offline“, sobald er gekommen ist.
* **Zurückholen:** Zeitpunkt verschieben oder entfernen und veröffentlichen.
* Ein Link im Menü auf eine solche Seite bleibt als Text ohne Link stehen; nimm ihn aus dem Menü, wenn du den Zeitpunkt
  setzt.
* **Ein ganzer Ordner:** Unter **Inhalte** gibt **Ordner ▾ → Offline ab …** (oder **Mehr ▾** seiner Zeile) dem Ordner
  einen Zeitpunkt. Ab dann zeigt die Website keine Seite darin und in den Ordnern darin mehr, als hätte jede diesen
  Zeitpunkt; eine Seite mit einem früheren eigenen Zeitpunkt geht früher. Die Bilder und Dokumente des Ordners gehen
  mit: Auch ihre Adressen antworten mit „nicht mehr vorhanden“, und die Suche findet sie nicht mehr; eines, das nur bis
  zu einem früheren Tag nutzbar ist (**Nutzbar bis**), geht dann. Ein Bild des Ordners, das eine Seite anderswo zeigt,
  fehlt dort ab dann, und ein Link auf eines seiner Dokumente behält nur seinen Text; lege solche Bilder und Dokumente
  also in einen Ordner, der bleibt. Die Liste des Ordners sagt es über seinen Seiten, und jede Seite und Datei darin ist
  markiert.
* **Die ganze Site:** In der Wurzel der Site unter **Inhalte** gibt **Site ▾ → Offline ab …** der Site einen Zeitpunkt,
  etwa der Site einer Tagung, wenn sie vorbei ist. Ab dann zeigt die Website keine ihrer Seiten und Dateien mehr, als
  hätte jeder Ordner diesen Zeitpunkt; was einen früheren hat, geht früher. Nur wer die Site veröffentlicht, setzt ihn,
  und wie jede Änderung gilt er, sobald er veröffentlicht ist. Eine Site sofort und ohne Veröffentlichen vom Netz zu
  nehmen, ist Sache der Administration (**Sites** → **Vom Netz nehmen …**).
* **Links darauf:** Eine Seite, die auf eine solche Seite verweist oder ein Bild oder Dokument eines solchen Ordners
  zeigt, bekommt unter **Aufgaben** → **Hinweise** den Hinweis „Verweis auf etwas, das offline geht“, solange sie selbst
  länger bleibt: So kannst du den Link rechtzeitig herausnehmen oder ändern. Ist der Zeitpunkt gekommen, heißt der
  Hinweis „Verweis auf etwas, das offline ist“, bis der Link weg ist.

Für eine Änderung, die zu einem Zeitpunkt live gehen soll, siehe
[Zu einem Zeitpunkt veröffentlichen](#zu-einem-zeitpunkt-veröffentlichen); für ein Bild oder ein Dokument, das nur bis
zu einem Tag genutzt werden darf, **Nutzbar bis** in seinen Metadaten (siehe [Ablauf](#ablauf)).

### Der Kalender

**Änderungen** → **Kalender** (oben neben **Noch nicht veröffentlicht**) zeigt Monat für Monat, was zu einem Zeitpunkt
geschieht, Tag für Tag mit der Uhrzeit:

![Der Kalender der Änderungen in einem Monat: eine Seite, die geplant um neun Uhr morgens live geht, und eine Veranstaltung, die um acht Uhr abends vom Netz geht.](images/de/calendar.webp)

* **geht live:** ein Antrag mit einem Zeitpunkt (siehe [Zu einem Zeitpunkt
  veröffentlichen](#zu-einem-zeitpunkt-veröffentlichen)), mit seinem Stand (geplant, wartet, Zeitpunkt verpasst, live
  gegangen), wer ihn eingereicht hat, seiner Notiz und dem, was er mitnimmt; der Antrag führt zu den **Freigaben**. Was
  zu einem Zeitpunkt live ging, bleibt in dem Monat, in dem es live ging.
* **geht vom Netz:** eine Seite, ein Ordner oder die ganze Site mit einem Zeitpunkt **Offline ab** (siehe [Eine Seite zu
  einem Zeitpunkt offline nehmen](#eine-seite-zu-einem-zeitpunkt-offline-nehmen)), mit einem Link auf die Seite oder
  die Indexseite des Ordners. **noch nicht veröffentlicht** markiert einen Zeitpunkt, der bisher nur im Arbeitsstand
  steht: Er gilt, sobald er veröffentlicht ist. Ist sein Zeitpunkt gekommen, heißt es **ging vom Netz**.

Die Pfeile neben dem Monat und **Dieser Monat** blättern durch die Monate, die Auswahl wählt eine Site oder alle, und
die Adresse behält beides, damit du sie jemandem schicken kannst. Die Zeiten stehen in der Zeitzone der
Site. Jeder sieht die Anträge, die er unter **Freigaben** sähe, und nichts von einer Site oder einem Bereich, die er
nicht sieht. Auf der Startseite nennt **Demnächst** das Nächste, was ansteht, mit **Zum Kalender**.

### Releases und zurückrollen

**Releases** zeigt, wann was live war, die neuesten oben, Freigaben, Notfälle und geplante Aktivierungen markiert, und
je Release seine Änderungen. Jedes sagt zuerst, ob es **live** ist, **war live** oder **nie live** war; seine Kennung
steht klein darunter, um es zu nennen, wo ihr darüber sprecht. **Live schalten** an einem früheren Release macht es
wieder zum Live-Stand: das schnelle Zurück, wenn etwas schiefging (wo eine Freigabe verlangt ist, nur zu einem Release,
das schon einmal live war). Das ändert nur, was die Website zeigt, nicht deinen Arbeitsstand.

![Die Releases: oben das, das live ist, ein Teil-Release, das live war, und das erste, jedes mit Zeitpunkt, Autor, Notiz und Links zu seinen Änderungen und Dateien; darunter, was wann live war.](images/de/releases.webp)

Wo der Redaktionsserver den Live-Servern jedes Release mitteilt, sagt ein Kasten über der Liste, wie viele von ihnen das
zuletzt live geschaltete ausliefern („2 von 2 Live-Servern liefern … aus“). Hängt einer hinterher, wird der Kasten zur
Warnung und nennt ihn: Er findet das Release in Kürze selbst; bleibt er zurück, sag es dem, der die Server betreibt.

### Gelöschtes zurückholen

**Wiederherstellen** holt eine Datei oder einen Ordner aus einem Release zurück in den Arbeitsstand, ohne das ganze
Release zurückzuspielen. Du findest es

* an jeder gelöschten Datei unter **Änderungen** (aus dem Live-Stand),
* an gelöschten Seiten und Ordnern in der Inhalte-Ansicht,
* unter **Releases → Dateien …** für jedes Release, mit dem Vergleich *fehlt*, *weicht ab* oder *gleich* je Eintrag.

Camus zeigt vorher, was passiert. **Was fehlt, kommt zurück; was sich seither geändert hat, bleibt**, außer du stimmst
dem Zurücksetzen ausdrücklich zu. Danach ist es im Arbeitsstand; live ist es mit dem nächsten Veröffentlichen. Was nie
veröffentlicht wurde, steht in keinem Release: Es kommt einige Tage lang aus dem [Papierkorb](#der-papierkorb) zurück.

### Statistik: wie die Site besucht wird

Wo die Live-Server die Besuche zählen (das schaltet deine Administration ein), zeigt **Statistik** links, wie die
Live-Sites in den letzten 7, 30 oder 90 Tagen besucht wurden, alle Sites oder die, die du wählst:

* **Seitenaufrufe**, **Besuche**, **Besucher**, die **Absprungrate** und die **Zeit auf einer Seite**, darunter ein
  Balken für jeden Tag (zeigst du auf einen, nennt er seine Zahlen; **Tag für Tag** listet sie auf). Ein Tag geht von
  Mitternacht bis Mitternacht in der Zeitzone der Site, wo immer der Server steht. Ein Besuch beginnt mit einer Seite,
  die ein Besucher nicht von einer anderen Seite der Site aus erreicht hat: von einer Suchmaschine, einer anderen Site,
  einem Link in einer E-Mail oder einem Lesezeichen. Ein Besucher zählt einmal am Tag: Wer an zwei Tagen kommt, zählt
  doppelt. Die Absprungrate ist der Anteil der Besucher, die von keiner Seite zu einer weiteren gegangen sind. Die Zeit
  auf einer Seite ist, wie lange Besucher im Schnitt auf einer Seite blieben, bevor sie zur nächsten gingen; die Seite,
  mit der ein Besuch endet, nennt keine, denn ihr folgt nichts.
* **Ziele**: was Besucher auf der Site tun sollen, mit wie vielen Besuchern jedes Ziel erreicht haben und ihrem Anteil
  an allen Besuchern, der Konversionsrate (siehe unten).
* **Am häufigsten aufgerufene Seiten**, mit den Aufrufen, den Besuchern und der Zeit auf jeder Seite: Ein Klick öffnet
  die Seite im Editor.
* **Wo Besuche begannen** und **Wo Besuche endeten**: die Seiten, auf die Besucher von außen kamen, und die, von denen
  sie zu keiner weiteren gingen. Die **Absprungrate** einer Seite, auf der Besuche begannen, ist der Anteil der
  Besucher, die dort auf die Site kamen und zu keiner weiteren Seite gingen; die **Ausstiegsrate** ist der Anteil der
  Aufrufe der Seite, mit denen ein Besuch endete: Ist sie hoch auf einer Seite, die weiterführen soll (ein Programm, ein
  Bestellformular), lohnt ein Blick.
* **Geöffnete Dateien**: die Dateien der Site (ein PDF, ein Dokument, eine Aufnahme), die Besucher über einen Link
  geöffnet oder gespeichert haben, mit wie vielen Besuchern das taten. Die Bilder, die eine Seite zeigt, sind nicht
  darin.
* **Gesendete Formulare**: Abos, Registrierungen und Anmeldungen, nach der Seite, an die das Formular ging.
* **Woher Besucher kamen**: die Site, deren Link sie gefolgt sind (eine Suchmaschine, ein soziales Netzwerk, eine andere
  Website), oder die `utm_source` der Adresse, über die sie kamen, wie ein Newsletter sie an seine Links hängen kann;
  **Kampagnen** sind die `utm_campaign` solcher Adressen. Besucher, die die Adresse eingetippt oder ein Lesezeichen
  benutzt haben, sind nicht darin.
* **Geräte**: Desktop, Smartphone oder Tablet.
* **Adressen, die es nicht gibt**: was Besucher vergeblich aufgerufen haben, etwa über einen alten Link: Korrigiere den
  Link oder lege gleich dort eine Weiterleitung an. **Weiterleiten …** fragt nach dem Ziel (einer Seite der Site oder
  einer Webadresse), ob es dauerhaft oder vorübergehend umgezogen ist und ob auch jede Adresse darunter weitergeht;
  **Entfernt (410)** sagt, dass es das, was dort war, dauerhaft nicht mehr gibt. Beide legen an der Adresse eine Seite
  vom Typ Weiterleitung an (siehe [Weiterleitungen](#weiterleitungen)), die mit dem nächsten Veröffentlichen live geht.
  **gibt es jetzt** markiert eine Adresse, die inzwischen eine Seite hat.

Der Link oben im Editor einer Seite (siehe [Der Editor](#der-editor)) öffnet ihre eigenen Zahlen: Aufrufe, Besucher,
wie viele Besuche dort begannen und endeten, ihre Absprungrate und die Zeit auf ihr, und ihre Aufrufe Tag für Tag;
**Alle Seiten** führt zu denen der ganzen Site.

**CSV** neben einer Liste lädt sie ganz herunter, nicht nur die gezeigten Zeilen, als Datei für ein Tabellenprogramm:
etwa jede Seite der gewählten Tage mit ihren Aufrufen, Besuchern, ihrer Absprungrate und Zeit.

#### Ziele

Ein Ziel ist, was Besucher tun sollen: eine Seite aufrufen (etwa die, die für eine Bestellung dankt), eine Datei öffnen,
abonnieren, sich registrieren oder anmelden. Die Ziele einer Site legt fest, wer sie veröffentlicht: Wähle die Site,
dann **Ziele festlegen**. Jedes Ziel hat einen Namen und eines davon:

* **Aufruf einer Seite**: der Pfad der Seite, etwa `/tickets/danke`.
* **Öffnen einer Datei**, **Abonnieren**, **Registrieren** oder **Anmelden**: wahlweise der Pfad, an dem es zählt, etwa
  `/media/programm.pdf` oder die Seite des Formulars; ohne Pfad zählt es, wo immer es geschieht.
* **Folgen eines Links zu einer anderen Site**: der Host dieser Site, etwa `shop.example.org` (jeder Link dorthin), oder
  ein Host mit Pfad, etwa `example.org/tickets/*`. Es zählt nur, wo die Site das Skript der Statistik hat (siehe unten).

Ein Pfad, der auf `*` endet, nimmt jeden Pfad, der so beginnt: `/veranstaltungen/*` ist jede Seite unter
`/veranstaltungen`. Ein Ziel zählt auch die Tage davor, so weit die Statistik zurückreicht: Lege heute eines an und sieh
sofort, wie oft es im letzten Monat erreicht wurde. Eine Site hat höchstens 50 Ziele. Sie zählen sofort; direkt
gespeichert, ohne Entwurf, gehören sie zur Definition der Site und kommen mit dem nächsten Veröffentlichen ins Release.

Camus zählt ohne Cookies und ohne etwas über die Besucher: keine Adresse, kein Browser, nichts, was auf eine Person
zurückführt. Einen Besuch trennt vom nächsten die Seite, von der Besucher kamen, nicht, dass man ihnen folgt. Programme
wie Suchmaschinen zählen nicht, ebenso wenig Programme, die sich als Browser ausgeben, sich aber nicht wie einer
verhalten, und was du dir in der Redaktionsoberfläche ansiehst.

#### Messen im Browser

Wer eine Site veröffentlicht, kann ihr das Skript der Statistik geben: Wähle die Site, dann am Ende der Statistik unter
**Messen im Browser** **Ändern**. Vom nächsten Veröffentlichen an messen die Seiten der Site im Browser, wie lange sie
zu sehen waren, auch die letzte Seite eines Besuchs, und die Zeit auf einer Seite ist die gemessene (zeigst du darauf,
steht es da). Sie melden auch, welchen Links zu anderen Sites Besucher gefolgt sind: **Links zu anderen Sites** listet
sie auf, und ein Ziel kann sie nennen. Das Skript setzt kein Cookie, und Browser mit Global Privacy Control senden
nichts.

Es ist aber ein Skript, das den Browser eines Besuchers etwas senden lässt, und dafür kann es in der EU vorher seine
Einwilligung brauchen: Frag, wer sich bei euch um den Datenschutz kümmert, welche der drei Arten ihr wählt.

* **Mit Einwilligung, gefragt am Fuß der Seite**: Eine Leiste unten auf jeder Seite fragt die Besucher in der Sprache
  der Seite, mit **Zustimmen** und **Ablehnen** gleichrangig, bis sie antworten; vor einem Ja wird nichts gemessen. Der
  Browser behält die Antwort ein Jahr. Gib für jede Sprache der Site die Datenschutzseite an, auf die die Frage verlinkt
  (etwa `/datenschutz`, oder `/datenschutz#statistik` für einen Abschnitt darin), und, wenn du willst, eine eigene
  Frage; ohne fragt Camus mit eigenen Worten. Ein Link auf `#camus-consent` in einer Seite, etwa als
  `[Statistik](#camus-consent)` auf der Datenschutzseite, fragt die Besucher erneut, damit sie es sich anders überlegen
  können.
* **Mit Einwilligung aus einem Consent-Tool der Site**: Wo die Site schon mit einem eigenen Werkzeug um Einwilligung
  fragt (einem Cookie-Banner), teilt dieses dem Skript die Antwort mit; das verbindet, wer eure Website technisch
  betreut.
* **Ohne zu fragen**: Das Skript misst von Anfang an.

## 13. Die Einstellungen einer Site

**Einstellungen der Site** in der Inhalte-Ansicht (oder unter **Erweiterungen → Einstellungen ✎**) öffnet die
Einstellungen des Themes als Formular, mit der Startseite als Vorschau: Farben, Texte wie Untertitel oder Fußzeile, ein
Logo, je nach Theme. Eine Markierung zeigt, was vom Standard abweicht; setzt du einen Wert auf den Standard zurück,
verschwindet er. Hat die Site mehrere Sprachen, haben die Texte je Sprache einen Abschnitt.

![Die Einstellungen der Demo-Site im Editor: das Theme und die Erweiterungen im Formular und die Startseite der Site in der Vorschau.](images/de/site-settings.webp)

Eine Farbe, die das Theme für Text nimmt oder auf die es Text setzt, zeigt ihren **Kontrast** mit dem, womit sie steht,
etwa „Weißer Text auf der Akzentfarbe: Kontrast 5,4:1“. Unter 4,5:1, was WCAG von Text verlangt, ist sie markiert:
Solcher Text ist für viele schwer zu lesen, auf dem Handy in der Sonne für alle.

Die Einstellungen werden direkt gespeichert, ohne Entwurf, und gehen mit dem nächsten Veröffentlichen live. Speichern
darf, wer Publisher ist; das Theme und die Erweiterungen einer Site wählt ein Administrator.

### Eigene Typen

Unter **Erweiterungen → Typen** findest du die Typen, die eine neue Seite haben kann, die von Camus und die der
Erweiterungen, jeden mit seinen Feldern und wie viele Seiten ihn haben. Ein Administrator kann dort eigene Typen
festlegen, etwa ein Stellenangebot mit einem Ort, einer Bewerbungsfrist und einem Weg zur Bewerbung: **Neue Erweiterung
…** legt die Erweiterung an, die sie enthält, für die angekreuzten Sites, und **Neuer Typ …** einen Typ mit seinen
Feldern, jedes mit einer Bezeichnung und einer Art, die sagt, wie eine Seite es zeigt (ein kurzer Text bei den Angaben,
ein Datum ausgeschrieben, eine Uhrzeit, eine E-Mail-Adresse als Link, der an sie schreibt, eine Telefonnummer als einer,
der sie anruft, eine Farbe mit einem Farbfeld, ein Bereich mit einem Balken, so voll wie seine Zahl, ein Link als
Schaltfläche, ein Bild mit seiner Beschreibung, Verweise als Karten, eine Liste von Einträgen als Karten oder als
Tabelle, eine Gruppe von Feldern unter ihrer Bezeichnung). Die Felder der Einträge einer Liste legst du darunter genauso
an, mit **Reiter eines Eintrags** für ihr Formular, und ebenso die einer **Gruppe von Feldern**, die zusammenhält, was
zusammengehört, etwa eine Adresse. Unter den Feldern eines Eintrags und einer Gruppe gibt **Inhaltselemente** jedem
Eintrag eigene Elemente; die Seiten des Typs haben ihre mit **Seine Seiten haben Inhaltselemente unter den
Feldern**. **Mehrere wählbar** macht aus einer Auswahl Kästchen zum Ankreuzen, etwa für die Tage, an denen ein Ort offen
ist. Eine Zahl und ein Bereich haben die Angaben **Kleinster Wert**, **Größter Wert** und **Schritte von**; ein Bereich
wird auf einem Schieberegler gewählt und nimmt 0, 100 und 1, wo sie leer sind. **In jeder Sprache gleich** hält einen
Text, etwa einen Namen, in jeder Übersetzung so, wie das Original ihn hat. **Reiter** über den Feldern bauen das
Formular in Reitern auf (ab zweien), und **Mehr** unter einem Feld enthält, wie es **Im Formular** steht: seinen Reiter,
wo es in einem Typ, dem es hinzugefügt ist, **Steht** (am Ende oder nach einem Feld des Typs dort), seine Breite neben
den anderen, den Platzhalter seiner leeren Eingabe, die Mindest- und Höchstzahl der Zeichen eines Texts, ein **Muster**,
auf das eine Zeile Text passen muss, und **Nur zeigen, wenn** ein anderes Feld des Typs einen Wert hat: etwa Ja oder
Nein, eine der Optionen einer Auswahl oder keine davon, einen Text ausgefüllt oder leer oder eine Zahl mehr oder weniger
als eine, die du nennst; **Bedingung hinzufügen** fügt eine weitere Zeile hinzu, und das Feld wird gezeigt, solange alle
gelten. **Felder zu einem Typ hinzufügen …** gibt einem Typ von Camus oder einer anderen Erweiterung weitere
Felder. **Seiten, die sie nennen** zeigt an den Seiten eines Typs die eines anderen Typs, die sie in einem Verweisfeld
nennen, etwa die Programmpunkte eines Referenten: unter **Mehr** das Verweisfeld, dessen Gegenstück es ist, als Typ,
Punkt und Feld (`event.speakers`); solche Seiten fügst du im Formular der einen wie der anderen hinzu und nimmst sie
heraus (siehe [Veranstaltungsorte](#veranstaltungsorte)). Eine Seite eines solchen Typs legst du an und füllst sie wie
jede andere, und sie zeigt ihre Felder in jedem Theme, ohne eigene Ansicht. Würde eine Änderung Seiten beim
Veröffentlichen scheitern lassen, etwa ein Feld, das Pflicht wird und das ihnen fehlt, nennt Camus sie und speichert
erst, wenn du bestätigst; einen Typ, den Seiten haben, kann man nicht löschen. Die Typen gehen mit dem nächsten
Veröffentlichen live.

### Plugins

Ein Server kann **Plugins** haben: Programme, die hinzufügen, was Camus selbst nicht tut, etwa den Cache eines CDN
leeren, wenn etwas live geht, oder ein Stellenangebot in eine Jobbörse stellen. Ein Administrator richtet sie ein und
gewährt jedem die Rechte, die es verlangt, eines nach dem anderen, unter **Plugins** in der Spalte **Rechte**: hören,
was live geht, Seiten folgen, Aktionen anbieten und so fort. Wozu ein Plugin kein Recht hat, das tut es nicht, und seine
Knöpfe dafür erscheinen nicht. Ein Plugin, das der Server selbst startet, läuft in einer Sandbox, wo das System es
zulässt; die Spalte **Läuft** sagt, wie sie es hält: *in einer Sandbox*, *Sandbox zum Teil* mit dem, was sie dort nicht
hält, oder *keine Sandbox* mit dem Grund. Welche Plugins eine Site nutzt, steht in ihrer Definition. Unter **Plugins**
in der Leiste findest du die Plugins der gewählten Site, mit den Aktionen, die du starten darfst: **Seiten leeren** des
Cloudflare-Plugins etwa, das Cloudflare die Seiten neu holen lässt, die du nennst (eine Adresse pro Zeile, etwa
`/events/summer`; ein Ordner nimmt mit, was darin liegt). Manche Aktionen fragen vor dem Start nach, und manche sind nur
für Publisher oder Administratoren. Die Antwort des Plugins erscheint unten im Fenster.

Ein Plugin kann dir auch zeigen, was es tut, auf eigenen Seiten: ein Spamschutz etwa die Kommentare, die er
zurückhielt. Die Karte des Plugins unter **Plugins** verlinkt sie; manche zeigen auch eine Karte im Dashboard, mit einer
Zahl, wo etwas auf dich wartet. Camus zeichnet diese Seiten selbst, in seinen Farben und deiner Sprache: Kennzahlen,
Hinweise, Listen und Tabellen, Links zu Seiten deiner Site (sie öffnen sich im Editor) oder zu anderen Websites (in
einem eigenen Tab), und die Knöpfe und Formulare der Aktionen des Plugins, **Freigeben** neben einem Kommentar etwa, die
vor dem Start fragen wie jede Aktion. Nach einer Aktion zeigt sich die Seite neu. **Alle Plugins der Site** führt
zurück.

Ein Plugin kann auch den Seiten eines Typs folgen. Das Jobwall-Plugin etwa schreibt jede Stellenanzeige, die live geht,
in einer Jobbörse aus, aktualisiert die Ausschreibung, wenn sich die Stellenanzeige ändert, und nimmt sie ab, wenn die
Stellenanzeige gelöscht wird oder nicht mehr für alle offen ist. Der Editor einer solchen Seite zeigt dann unter ihrem
Titel, was sich das Plugin an ihr notiert hat, **Jobwall: Ausgeschrieben** mit einem Link zur Ausschreibung, und die
Knöpfe des Plugins für die Seite: **Jetzt ausschreiben** schreibt die Stellenanzeige so aus, wie sie live ist (eine
Änderung, die du noch nicht veröffentlicht hast, geht erst mit, wenn sie live ist), **Zurückziehen** nimmt die
Ausschreibung von der Börse, während die Stellenanzeige auf der Website bleibt; sie bleibt dann weg, bis jemand sie
wieder ausschreibt.

Ein Plugin kann den Seiten auch etwas hinzufügen, das für jeden Besucher neu entsteht: das Wetter am Tag einer
Veranstaltung etwa, oder die noch freien Plätze. Wo es erscheint, bestimmt das Theme; die Karte des Plugins unter
**Plugins** sagt, was das Plugin den Seiten gibt und ob die Live-Website es ausführt. Was es zeigt, gehört nicht zu dem,
was du veröffentlichst: Niemand gibt es frei, es wird nicht mit dem Release aufbewahrt, und ein Audit-Link zeigt die
Seite ohne es. Lass ein Plugin deshalb nur zeigen, was weder eine Freigabe noch einen Nachweis braucht (das Wetter,
nicht einen Preis oder die Bedingungen eines Angebots). Ist das Plugin langsam oder weg, zeigt die Seite, was sie vorher
zeigte, oder an seiner Stelle nichts; sie scheitert nie daran. Die Vorschau zeigt es so, wie Besucher es sehen.

Ein Plugin kann auch ein **Kanal** sein: ein Ort außerhalb der Website, an den Seiten gehen, etwa ein Regionalkalender
oder ein Ticketverkäufer. Welche Seiten dorthin gehen, bestimmst du, nicht das Plugin. **Ordner ▾ → Kanäle …** in der
Inhalte-Ansicht (oder **Mehr ▾** seiner Zeile) legt es für einen Ordner fest: **Seine Seiten senden** sendet jede seiner
Seiten der Typen, die der Kanal annimmt, mit den Werten seiner Felder (etwa einer Kategorie), und die Ordner darunter
übernehmen das. Der Editor einer Seite hat einen Abschnitt **Kanäle**, der zeigt, was die Ordner für die Seite wählen,
und sie davon abweichen lässt: **Senden**, **Nicht senden** oder andere Werte für die Felder. Wie alles andere geht sie
erst dorthin, wenn sie live ist; eine Änderung der Seite oder ihrer Werte geht beim Veröffentlichen mit, und eine Seite,
die offline geht, wird dort wieder herausgenommen. Eine Veranstaltung, die vorbei ist, geht nirgendwohin: Ein Ordner
voller vergangener Veranstaltungen sendet nur die, die noch kommen.

Was der Kanal zu einer Seite notiert hat, zeigt ihr Abschnitt: **dort**, **unterwegs** oder, wo er es nicht allein
konnte, **zu tun** (mit dem, was zu tun ist, und einem Link zum Formular des Kalenders etwa), **abgelehnt** oder
**fehlgeschlagen**. Die letzten drei sind auch Hinweise, und wer veröffentlicht hat, bekommt eine Aufgabe daraus, die
sich von selbst erledigt, sobald der Kanal die Seite als dort notiert. Die Leiste der Plugins oben im Editor zeigt
dasselbe, mit den Knöpfen des Kanals, die dazu passen, wie die Seite steht. Unter **Plugins** listet die Karte
**Kanäle** jede gesendete Seite mit dem, was jeder Kanal notiert hat.

Viele Kalender nehmen Veranstaltungen nur über ein Formular auf ihrer Website an, das kein Plugin für dich ausfüllen
kann. Ein solcher Kanal gibt dir, was du dort einträgst: **Von Hand eintragen …** neben seiner Notiz öffnet ein Blatt
mit jedem Feld des Formulars, in seiner Reihenfolge, jeden Wert so, wie das Formular ihn will (das Datum in seinem
Format, den Text nicht länger, als es nimmt: vom KI-Dienst gekürzt, wo die Site ihn dafür nutzt, sonst an einem Wort
abgeschnitten, mit dem Text der Seite darunter; einen Text, den der Kanal verlangt, vom Dienst geschrieben), mit
**Kopieren** daneben, und **Formular öffnen**. Übertrag die Werte einen nach dem anderen; sobald die Veranstaltung dort
ist, sag es mit **Als eingetragen markieren** (im Blatt oder in der Leiste oben im Editor); die Notiz sagt dann
**dort**: **Im Formular eingetragen**. Ändert sich die Seite später so, dass nicht mehr stimmt, was dort steht, fragt
die Notiz wieder (**zu tun**: **Seit dem Eintragen geändert: Änderungen eintragen**), die geänderten Felder als
**geändert** markiert; trag sie ein und markiere sie wieder als eingetragen. Ein rot markiertes Feld fehlt auf der Seite
oder passt nicht zum Formular. Um eine Veranstaltung dort herauszunehmen, wähl für sie **Nicht senden** und
veröffentliche: Die Notiz bittet darum, sie dort herauszunehmen, und **Als herausgenommen markieren** sagt, dass es
erledigt ist. Jeder Knopf erscheint nur, solange er passt: **Als eingetragen markieren**, solange etwas einzutragen ist,
**Als herausgenommen markieren**, sobald sie eingetragen war. Eine Seite, die von der Website verschwunden ist, bleibt
in der Karte **Kanäle**, bis es erledigt ist; wer die Site veröffentlicht, verwirft dann mit **Notiz verwerfen**, was
der Kanal notiert hat. Ein Kanal notiert eine Seite erst neu, wenn sie sich ändert. Hat sich der Kanal selbst geändert
(eine neue Version seines Programms, ein neues Feld in seinem Formular), klickt, wer die Site veröffentlicht, in der
Karte **Kanäle** unter seinem Namen auf **Erneut senden …**: Er hört noch einmal von jeder Seite, die an ihn gesendet
wird, und notiert jede so, wie er jetzt arbeitet. Ein Kanal, der Seiten selbst übergibt, übergibt sie noch einmal.

Manche Kalender holen die Veranstaltungen selbst ab. Für einen solchen Kanal zeigen der Dialog **Kanäle …** eines
Ordners und die Karte **Kanäle** zwei Adressen: einen **Kalender (.ics)** der kommenden Veranstaltungen und eine
**Liste für Programme (.jsonld)**. Gib dem Kalender einmal eine davon; ab dann findet er dort jede Veranstaltung, die
du an ihn sendest, ein paar Minuten nachdem sie live ist.

Ein Ticketshop kann etwas zurückgeben, sobald er die Veranstaltung hat, etwa die Adresse seines Shops dafür. Die Notiz
zeigt es dann mit **Übernehmen**: Ein Klick setzt es in das Feld der Seite (etwa **Ticket-Link**), und du speicherst
und veröffentlichst wie bei jeder Änderung; ohne dich kommt nichts in die Seite. Die Ansicht der Veranstaltung auf der
Website zeigt dann von selbst, ob sie **Ausverkauft** ist oder wie wenige Tickets übrig sind (**Nur noch 12 Tickets**),
so wie der Shop es sagt; das ändert sich ohne Veröffentlichen. Um eine Veranstaltung selbst als ausverkauft zu zeigen,
hake **Ausverkauft** an, wo ihr Typ das Feld hat.

Ein Plugin kann Seiten auch **prüfen, bevor sie live gehen**: ob ein Artikel die Bedingungen dessen nennt, was er
verspricht, oder ob seine Links zu anderen Websites noch irgendwohin führen. Seine Karte unter **Plugins** sagt, was es
prüft. Wenn du Änderungen veröffentlichst oder einreichst, fragt die Prüfung im Veröffentlichen-Dialog es nach den
Seiten, die du geändert hast. Worauf es hinweist, zeigt der Dialog unter den Änderungen, und du kannst trotzdem
veröffentlichen. Was es findet und eine Seite aufhält, hält die Änderungen auf: Der Dialog nennt dann das Plugin, die
Seite mit **Bearbeiten**, was falsch ist und oft **Mehr dazu**. Ändere die Seite und veröffentliche noch einmal.
Solange ein solches Plugin nicht antwortet, geht nichts live, was es prüft; ein Administrator kann ihm das Recht zu
prüfen entziehen, und die Änderungen gehen ohne es.

Die meisten Plugins arbeiten von selbst: was live geht, erfahren sie, und manche arbeiten zu eigenen Zeiten (jede
Nacht etwa), die ihre Karte nennt. Sieht eine Seite ein paar Minuten nach dem Veröffentlichen auf der Website noch alt
aus, leere ihren Cache von Hand, oder sag einem Administrator Bescheid, der unter **Plugins** sieht, ob ein Plugin nicht
angenommen hat, was live ging.

## 14. Suchmaschinen und geteilte Links

* **Beschreibung für Suchmaschinen** (in den Metadaten oder in der Seite unter **Mehr ▾ → Seiteneinstellungen …**): was
  Suchergebnisse und geteilte Links unter dem Titel zeigen, etwa 160 Zeichen. Ohne sie nimmt Camus die Kurzbeschreibung
  oder die Einleitung, gekürzt.
* **Vor Suchmaschinen verbergen**: Die Seite bleibt erreichbar, aber Suchmaschinen nehmen sie nicht auf, und die Suche
  der Site auch nicht (siehe [Die Suchseite](#die-suchseite)).
* **Das Bild eines geteilten Links** ist das Titelbild der Seite, zugeschnitten auf das Format, das soziale Netzwerke
  zeigen (1200 × 630), um seinen Fokuspunkt; ein Bild, das ganz gezeigt werden soll (**Ganz zeigen**), und eines im
  Hochformat ohne Fokuspunkt werden auf einer unscharfen Kopie ihrer selbst darin eingepasst.
* Die **Sitemap** und die Angaben für Suchmaschinen schreibt Camus selbst, auch die Hinweise auf die Fassungen einer
  Seite in anderen Sprachen. Die Sitemap sagt, wann jede Seite zuletzt geändert wurde: wann deine Änderung daran live
  ging, auch nach einer Freigabe oder zu ihrer geplanten Zeit. Bei einem Artikel erfahren Suchmaschinen außerdem sein
  Datum und seinen **Autor**, bei jeder Seite den Weg dorthin von der Startseite.
* Die Redaktion selbst, Entwürfe und alte Releases tauchen in keiner Suchmaschine auf.

## 15. Newsletter und E-Mail-Abos

Besucher können eine Event- oder Artikel-Übersicht der Website per E-Mail abonnieren. Was darin neu ist, erfahren sie
dann auf eine von zwei Arten:

* **Hinweise:** eine E-Mail, die die neuen Einträge nennt, mit ihren Titeln als Links, bald nachdem sie erscheinen oder
  einmal pro Woche, wie jeder Abonnent es wählt. Für Event- und Artikel-Übersichten.
* **Newsletter:** jeder neue Artikel selbst, ganz, in einer eigenen E-Mail an alle Abonnenten. Für Artikel-Übersichten.

Camus verschickt diese E-Mails selbst. Dafür braucht es Besucherkonten auf dem Server und die öffentliche Adresse der
Site; beides richtet der Administrator ein. Für Tausende Abonnenten, oder für Newsletter, die unabhängig von der Website
geschrieben werden, bleibt ein Newsletter-Dienst die bessere Wahl.

### Einschalten

Öffne die Übersicht im Editor:

1. Schalte **E-Mail-Abo anbieten** ein.
2. Für einen Newsletter schalte dazu **Neue Artikel ganz verschicken (Newsletter)** ein (nur bei Artikel-Übersichten).
3. Fülle die **Fußzeile der E-Mails** aus: wer sie schickt, wie es das Gesetz verlangt, etwa Name, Postanschrift und ein
   Link zum Impressum. Sie steht unter jeder E-Mail der Übersicht; Webadressen darin werden Links.
4. Speichere und veröffentliche die Übersicht: Angeboten wird das Abo erst, wenn sie live ist.

* Jede Sprachfassung einer Übersicht ist ein eigenes Abo: Eine Übersetzung hat ihre eigenen Schalter und ihre eigenen
  Abonnenten.
* Was die Übersicht zeigt, wenn sie mit eingeschaltetem Abo live geht, gilt als bekannt: Die alten Einträge bekommt
  niemand, auch wenn der erste Besucher erst Wochen später abonniert. Ebenso, wenn du das Abo nach einer Pause wieder
  einschaltest. Was danach live geht, ist neu, auch für einen Besucher, der in der Zwischenzeit abonniert.
* Schaltest du den Newsletter bei einer Übersicht ein, die schon Abonnenten hat, bekommen von da an alle jeden neuen
  Artikel ganz, auch die, die wöchentlich gewählt hatten.

### Wie Besucher abonnieren

* Eine Übersicht, die das Abo anbietet, verweist darauf; wie und wo, entscheidet das Theme.
* Das Inhaltselement **E-Mail-Abo** setzt ein Feld für die Adresse auf eine beliebige Seite (siehe
  [Kapitel 5](#5-inhaltselemente)).
* Eine **Abo-Seite** (ein Seitentyp, unter **Neue Seite**) enthält das Formular mit allen seinen Texten: die Einleitung,
  den Hinweis unter dem Formular, die Schaltfläche, die E-Mail zum Bestätigen und was die Seite sagt, sobald das Abo
  bestätigt oder beendet ist. Sie nennt eine Übersicht, oder die Besucher wählen unter den Übersichten ihrer Sprache.
  Übersichten, die ein Abo anbieten, verweisen auf sie. Ein leeres Feld nimmt einen Text von Camus in der Sprache der
  Seite.

Besucher geben ihre E-Mail-Adresse ein (auf Wunsch auch einen Namen) und bekommen eine E-Mail mit einem Link; erst
dieser Link trägt sie ein, so kann niemand einen anderen anmelden. Sie wählen, wie oft: **Sofort** oder **Wöchentlich**;
ein Newsletter fragt nach keinem Rhythmus. Besucher, die mit einem Konto angemeldet sind, abonnieren mit einem Klick, im
Formular oder auf ihrer Kontoseite, ohne zweite E-Mail, und schalten dort zwischen Aus, Sofort und Wöchentlich um. Jede
E-Mail hat einen Link, der das Abo mit einem Klick beendet; viele Mailprogramme zeigen dafür auch eine eigene
Schaltfläche.

### Hinweise auf neue Einträge

**Sofort** sammelt die neuen Einträge etwa eine Viertelstunde, nachdem sie live gegangen sind, und schickt dann eine
E-Mail mit allen. **Wöchentlich** schickt montagmorgens eine E-Mail mit allem Neuen seit der letzten, ohne die Events,
die bis dahin vorbei sind. Die E-Mails kommen als Text und im Aussehen der Website, mit Knöpfen für das, was zu tun ist,
und den Titeln der neuen Einträge als Links; ein Theme kann ihnen einen eigenen Rahmen geben. Hinweise gibt es nur auf
Einträge, die alle sehen dürfen, und ein Eintrag, der vor seiner E-Mail wieder offline geht, wird nicht genannt.

### Was der Newsletter verschickt

Jeder neue Artikel geht in einer eigenen E-Mail an alle Abonnenten:

* der Artikel so, wie die Website ihn zeigt, mit Bildern und Text; was Mailprogramme nicht zeigen (ein Video, eine
  eingebettete Karte, ein Formular), wird ein Link zum Artikel;
* darüber ein Link zum Artikel auf der Website, darunter der Link zum Abbestellen, warum der Besucher die E-Mail
  bekommt, und die **Fußzeile der E-Mails**;
* als Betreff der Titel des Artikels und der Name der Site;
* als HTML und als Text, für Mailprogramme, die kein HTML zeigen.

Die Bilder werden von der Website geladen, nicht angehängt; viele Mailprogramme fragen, bevor sie sie zeigen.

Wann er hinausgeht:

* Etwa eine Viertelstunde, nachdem der Artikel live gegangen ist, wie auch immer: veröffentlicht, freigegeben oder zu
  seiner Zeit. Wie lange er wartet, kann der Administrator ändern.
* Mehrere Artikel auf einmal: jeder in seiner eigenen E-Mail, der älteste zuerst.
* Nur Artikel, die alle sehen dürfen: Einer nur für angemeldete Besucher oder bestimmte Rollen wird nicht verschickt.
* Nimmst du den Artikel in dieser Viertelstunde wieder offline, geht er an niemanden.
* Was du änderst, nachdem die E-Mail hinausging, wird nicht noch einmal verschickt. Lies den Artikel also vorher durch
  (siehe unten).
* Camus verschickt höchstens 60 E-Mails pro Minute, wenn der Server nichts anderes sagt: Für 600 Abonnenten dauert es
  etwa zehn Minuten.

### Bevor er hinausgeht

* **Als E-Mail ansehen** im Editor des Artikels zeigt ihn so, wie die Abonnenten ihn bekommen werden, aus der
  gespeicherten Seite (nicht aus deinem Entwurf). **Testmail an mich** schickt ihn an die E-Mail-Adresse deines Kontos,
  mit „[Test]“ im Betreff.
* Beim Veröffentlichen nennt der Dialog die Artikel, die verschickt werden, und an wie viele Abonnenten.
  **Veröffentlichen** und **Planen** (und das Veröffentlichen im Notfall) lassen sich erst drücken, wenn du
  **Ja, verschicken** angekreuzt hast. Reichst du eine Anfrage zur Freigabe ein, zeigt der Dialog dasselbe ohne das
  Kreuz: Das Einreichen verschickt nichts. Wer die Anfrage freigibt, sieht die Artikel im Dialog der Freigabe und kreuzt
  dort **Ja, verschicken** an.

### Was aus einem Artikel wurde

Im Editor eines Artikels aus dem Ordner eines Newsletters sagt eine Zeile unter seinem Pfad, was aus ihm wurde:

| Die Zeile sagt | Das heißt |
|---|---|
| Der Artikel geht …, nachdem er live gegangen ist, an die Abonnenten | er ist noch nicht live |
| Der Artikel ist live und geht gleich an die Abonnenten | er wartet seine Viertelstunde ab |
| Der Artikel wird gerade an … Adressen verschickt | die E-Mails gehen jetzt hinaus |
| Der Artikel ging am … an … Adressen | er ist verschickt; *… hat der Mailserver abgelehnt* zählt Adressen, die es nicht gibt oder die keine Post annehmen |
| Die E-Mail des Artikels lässt sich nicht erzeugen | der Artikel lässt sich nicht als E-Mail darstellen, der Grund steht dabei; er wartet und wird jede Minute neu versucht, die anderen Artikel gehen hinaus. Berichtige den Artikel oder sag dem Administrator Bescheid |
| Der Artikel ging nicht an alle, er hat zu lange gewartet | der Mailserver hat eine Woche lang keine E-Mail angenommen; wer sie bis dahin nicht bekam, bekommt sie nicht mehr |
| Der Artikel wird nicht (mehr) verschickt, die Übersicht kannte ihn schon | er stand schon in der Übersicht, bevor sie das Abo anbot, er ging live, als die Übersicht noch keine Abonnenten hatte, oder er ging bereits hinaus |
| Er hat noch keine Abonnenten | niemand bekommt ihn |

### Abonnenten und verschickte E-Mails

Wer die Rolle **Publisher** hat, findet unter **Besucher** (siehe [Konten für Besucher](#konten-für-besucher)) den
Bereich **E-Mail-Abos**: die Übersichten der Site mit Abonnenten, wie viele, davon wie viele wöchentlich, welche neuen
Einträge auf den Versand warten, und die letzten E-Mails (beim Newsletter jeder Artikel mit der Zahl der Abonnenten, an
die er ging).

* **Abonnenten** zeigt die Adressen mit dem Datum ihrer Bestätigung und ob wöchentlich; **Entfernen** nimmt eine heraus,
  etwa für jemanden, der dich telefonisch darum bittet.
* **E-Mail ansehen** zeigt die nächste E-Mail einer Übersicht, die du unter der Liste wählst, auch bevor jemand
  abonniert hat: mit den neuesten Einträgen der Live-Site, beim Newsletter mit seinem neuesten Artikel, als HTML und als
  Text (die Übersicht muss mit eingeschaltetem Abo veröffentlicht sein). **Testmail an mich** schickt sie dir.
* Lassen sich die E-Mails nicht verschicken, sagt das ein gelber Hinweis über der Liste, mit dem Fehler des Mailservers;
  sie warten und gehen hinaus, sobald es wieder klappt. Gib den Hinweis an die Server-Administration weiter: Die
  Mail-Einstellungen liegen dort.

Camus zählt nicht, wer eine E-Mail öffnet oder darin klickt. Was Besucher von ihrem Konto herunterladen, enthält ihre
Abos, und wer sein Konto löscht, beendet sie.

## 16. Häufige Fragen

### Ich habe gespeichert, aber auf der Website sehe ich nichts

Gespeichert ist noch nicht live. Unter **Änderungen** steht deine Seite; veröffentliche sie (oder reiche sie zur
Freigabe ein und warte, bis jemand freigibt). Ist sie schon veröffentlicht, lade die Seite im Browser neu.

### Wo ist mein Entwurf?

Unter **Entwürfe**. Entwürfe gehören dir allein; an einem anderen Konto siehst du sie nicht. Eine Seite, die jemand
gelöscht hat, verliert die Entwürfe an ihr.

### „Veröffentlichen abgelehnt“: ein kaputter Verweis

Eine Seite verweist auf etwas, das es nicht gibt (oder das du gerade löschst). Die Meldung nennt die Seite und den
Verweis, mit einem Link zum Bearbeiten: Korrigiere den Link, oder veröffentliche die Zielseite mit.

### „Veröffentlichen abgelehnt“: eine Prüfung eines Plugins

Ein Plugin prüft Seiten, bevor sie live gehen (siehe [Plugins](#plugins)), und es hat in einer deiner Seiten etwas
gefunden, das so nicht live gehen darf. Die Meldung nennt das Plugin, die Seite mit **Bearbeiten**, was falsch ist und
oft **Mehr dazu**: Ändere die Seite und veröffentliche noch einmal. Sagt sie, dass das Plugin nicht geantwortet hat,
versuch es später noch einmal, oder frag einen Administrator.

### Ich kann eine Seite oder ein Bild nicht löschen

Etwas verweist noch darauf; die Meldung nennt es. Ändere diese Seiten zuerst, oder verschiebe statt zu löschen.

### Jemand hat die Seite inzwischen gespeichert

Dann hat dein Entwurf eine ältere Seite als Grundlage. **Speichern** bietet **Zusammenführen …** an: Deine Änderungen
und ihre werden zusammengesetzt, und du wählst nur, wo ihr beide dasselbe geändert habt. **Entwurf trotzdem speichern**
ersetzt die Seite durch deinen Entwurf; vergleiche vorher über den Umschalter **Entwurf | Gespeichert** oder den
Verlauf, was die andere Person geändert hat.

### Ein Bild zeigt „Keine Bildbeschreibung“

Gib ihm in den **Angaben** eine Bildbeschreibung, oder markiere es als **Nur Schmuck**, wenn es nichts zum Text
beiträgt.

### Eine Veranstaltung erscheint nicht in der Liste

Sie hat keinen gültigen Beginn, sie ist vorbei (dann steht sie im Archiv), oder sie liegt nicht im Ordner, den die Liste
zeigt.

### Ein Artikel steht ganz unten in der Liste

Er hat kein Datum. Seiten ohne Datum kommen in Listen zuletzt.

### Die Datei lässt sich nicht hochladen

Der Dateityp ist nicht erlaubt (Webseiten, Skripte und Programme nimmt Camus nie), die Datei ist zu groß, oder der
Speicher der Site ist voll. Die Meldung sagt, was davon.

### Ich habe etwas gelöscht, das ich brauche

War es schon einmal live, holst du es mit **Wiederherstellen** zurück (siehe
[Gelöschtes zurückholen](#gelöschtes-zurückholen)). Was nie veröffentlicht wurde, ist weg.

### Warum kann ich nicht veröffentlichen?

Dir fehlt die Rolle Publisher, oder eure Site verlangt eine Vier-Augen-Freigabe. Reiche die Änderungen ein; jemand
anderes gibt sie frei. Sagt der Dialog, was du gewählt hast, solle später live gehen, wartet es in einem geplanten
Antrag (siehe [Zu einem Zeitpunkt veröffentlichen](#zu-einem-zeitpunkt-veröffentlichen)).

### Die Website ist kaputt, was jetzt?

Unter **Releases** das letzte gute Release **Live schalten**. Danach in Ruhe im Arbeitsstand korrigieren und neu
veröffentlichen.

## 17. Tastenkürzel

Auf dem Mac gilt ⌘ statt Strg. Zeichen ohne eigene Taste, etwa das geschützte Leerzeichen (⌥ Wahltaste+Leertaste auf
dem Mac): siehe [Sonderzeichen](#sonderzeichen).

| Taste | wo | was |
|---|---|---|
| Strg+S | Editor, in der Seite | speichern |
| Strg+B / Strg+I | Fließtext | fett / kursiv |
| Strg+Umschalt+X / Strg+Umschalt+H / Strg+E | Fließtext | durchgestrichen / hervorgehoben / Code |
| Strg+. / Strg+, | Fließtext | hochgestellt / tiefgestellt |
| Strg+K | Fließtext | Link |
| Enter / Rücktaste | Blockeditor in der Seite | Absatz teilen / mit dem davor verbinden |
| Umschalt+Enter | Blockeditor in der Seite | Zeilenumbruch in einem Absatz oder Zitat |
| Tab / Umschalt+Tab | Liste im Blockeditor | Punkt einrücken / ausrücken |
| Pfeiltasten | Griff eines Elements oder Menüeintrags, Fokuspunkt, Bildausschnitt | verschieben |
| Escape | Dialog, gegriffenes Element | schließen, loslassen |
| Tab / Umschalt+Tab | überall | zur nächsten / vorigen Schaltfläche oder zum Feld; in einem Dialog reihum in ihm |
| Enter, Pfeiltasten | ein Menü (**Mehr**) | öffnen, durch seine Einträge gehen |
| Pfeiltasten, Enter | der Dialog, der ein Element hinzufügt | von der Suche zu den Kacheln und von Kachel zu Kachel, eines hinzufügen |

### Mit Tastatur und Screenreader

Die Redaktionsoberfläche und der Editor in der Seite lassen sich allein mit der Tastatur und mit einem Screenreader
bedienen; sie sind nach WCAG 2.1, Stufe AA gebaut:

* **Zum Inhalt springen:** Der erste Druck auf Tab zeigt den Link **Zum Inhalt springen**; Enter springt über die Leiste
  und die Navigation in die Ansicht.
* **Der Fokus** ist immer als Ring um die Schaltfläche oder das Feld zu sehen. Tab geht vorwärts, Umschalt+Tab zurück.
* **Ein Dialog** hält die Tastatur: Tab geht in ihm reihum, und die Seite dahinter ist außer Reichweite, für die
  Tastatur wie für einen Screenreader. Escape schließt ihn, und der Fokus kehrt zu der Schaltfläche zurück, die ihn
  geöffnet hat.
* **Menüs** wie **Mehr** öffnen sich mit Enter; die Pfeiltasten gehen durch ihre Einträge, Escape schließt sie.
* **Namen:** Jede Schaltfläche sagt, was sie tut, auch eine, die nur ein Symbol zeigt. Eine Zahl auf einer Schaltfläche
  (die Barrieren einer Seite) gehört zu ihrem Namen, sodass du die Schaltfläche einer Software, die auf deine Stimme hin
  klickt, so nennen kannst, wie du sie siehst.
* **Meldungen** der Oberfläche wie „Gespeichert“ oder ein Fehler lesen Screenreader vor, sobald sie erscheinen.
* **Farben:** Text hebt sich von seinem Hintergrund mindestens im Verhältnis 4,5 zu 1 ab, im hellen wie im dunklen
  Farbschema (**Mein Konto**); was beiseitegestellt ist, etwa ein gesperrter Benutzer, ist gedämpft, aber lesbar.

Jede Ansicht und jedes Theme von Camus prüft ein Programm auf das, was es erkennen kann (Namen, Kontraste, die Ordnung
der Überschriften). Hält dich trotzdem etwas ab, sag es deiner Administration.

## 18. Begriffe

| Begriff | Bedeutung |
|---|---|
| **Arbeitsstand** | alles, was in der Redaktion gespeichert ist; noch nicht live |
| **Workspace** | ein Teil einer Site, den eine Gruppe getrennt vom Arbeitsstand ändert, bis sie ihn veröffentlicht |
| **Aufgabe** | was jemand in der Redaktion tun soll, zu einer Seite, einer Datei, einem Ordner, einer Site oder allgemein; wird nie veröffentlicht |
| **Hinweis** | was Camus selbst auffällt, etwa ein Bild ohne Beschreibung; verschwindet, sobald es behoben ist, und kann zur Aufgabe werden |
| **Entwurf** | deine noch nicht gespeicherten Änderungen an einer Seite; nur du siehst sie |
| **Release** | ein fester Schnappschuss des Arbeitsstands, beim Veröffentlichen gemacht; der Live-Stand ist eines davon |
| **Veröffentlichen** | ein Release machen und live schalten |
| **Einreichen, Freigabe** | bei der Vier-Augen-Freigabe: ein Release vorschlagen, das jemand anderes live schaltet |
| **Geplant** | Änderungen, die zu einem Zeitpunkt von selbst live gehen; bis dahin bleiben sie aus jedem anderen Veröffentlichen draußen |
| **Verweis** | ein Link auf eine Seite oder Datei der Site (`ref:/…`) oder der Bibliothek (`lib:/…`), den Camus kennt und schützt |
| **Site** | eine Website mit eigenen Adressen, Seiten und Medien; eine Redaktion kann mehrere betreuen |
| **Bibliothek** | Dateien, die jede Site verwenden kann |
| **Theme** | das Aussehen einer Site |
| **Erweiterung** | bringt einer Site weitere Seitentypen und Elemente, etwa Stellenanzeigen |
| **Inhaltselement** | ein Baustein einer Seite: Text, Bild, Liste, Spalten |
| **Suchseite** | die Seite einer Site, auf der Besucher sie durchsuchen; mit ihr hat jede Seite ein Suchfeld |
| **E-Mail-Abo** | Besucher bekommen eine E-Mail, wenn eine Übersicht neue Einträge hat, sofort oder einmal pro Woche |
| **Newsletter** | eine Artikel-Übersicht, die jeden neuen Artikel ganz per E-Mail an ihre Abonnenten verschickt |
| **Fokuspunkt** | die Stelle eines Bildes, die beim Zuschneiden im Bild bleibt |
| **Original, Übersetzung** | eine Seite und ihre Fassung in einer anderen Sprache |
| **Live-Stand** | das Release, das die Website gerade zeigt |
