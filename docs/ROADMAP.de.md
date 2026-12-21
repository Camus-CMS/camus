# Bekannte Lücken und nächste Schritte

[English](ROADMAP.md) · **Deutsch**

Was Camus noch nicht tut oder nur zum Teil, Funktion für Funktion.

* Vier-Augen-Freigabe: ohne ein eigenes Programm eine Freigabe je Antrag (außer den Reviewern eines Workspace); Regeln
  für mehrere Freigaben nach den Dateien, die ein Antrag ändert, mit ihren Fristen, kommen von einem Programm, das auf
  Camus aufbaut (siehe [*Vier-Augen-Freigabe*](CONCEPTS.de.md#vier-augen-freigabe)); das Journal hält die Hashes der
  Änderungen fest (ihren Inhalt nur, wo ein Audit ihn behält, siehe
  [*Audit-Ereignisse*](OPERATIONS.de.md#audit-ereignisse)), behält die letzten 1000 Änderungen je Datei und ist, wie das
  Freigabe-Log, ohne ein Audit, das für es bürgt, nicht revisionssicher
* **Workflows:** Ein Antrag wartet, bis ihn jemand freigibt oder ablehnt (mehrere Freigaben nur über die Regeln eines
  Programms, das auf Camus aufbaut, siehe oben); keine Workflows mit eigenen Stufen (Zustände wie „Rechtsprüfung“ oder
  „Übersetzung“, die Schritte von einem zum nächsten mit den Personen, die sie gehen dürfen, eine E-Mail oder eine
  Aufgabe bei einem Schritt)
* **Rechte, noch offen** (siehe [*Sites*](SETUP.de.md#sites)): Rollen je Site, Gruppen, Ordner, Seiten und Dateien mit
  eigenen Leuten, wenn nötig vor allen anderen verborgen; keine Rechte je Feld (wer eine Seite ändern darf, ändert alle
  ihre Felder, wer sie sieht, liest sie alle), Rechte je Sprache nur über den Ordner einer Sprache mit eigenen Leuten,
  keine Organisationseinheiten, die die Personen und Gruppen eines Teils einer Organisation getrennt halten; die Leute
  eines gelöschten Teils entfernt nur die API, und ein Teil mit eigenen Leuten wird in einem Workspace nicht verschoben
* Zeitgesteuertes Veröffentlichen: keine wiederkehrenden Zeitpunkte. Eine Datei hat keinen eigenen Zeitpunkt, vom Netz
  zu gehen (nur den ihres Ordners oder ihrer Site, oder `expires`). Der Kalender dessen, was wann live geht oder vom
  Netz geht (**Änderungen** → **Kalender**), zeigt die Termine der Sites noch nicht
* Aufgaben: keine Unteraufgaben oder Abhängigkeiten; die Hinweise rechnet Camus bei jeder Anfrage aus (bei sehr großen
  Sites dauert das), und ein ausgeblendeter Hinweis bleibt im Speicher, auch wenn seine Seite gelöscht ist
* **Workspaces, noch offen** (siehe [*Workspaces*](CONCEPTS.de.md#workspaces)): Ein Text wird nach Zeilen
  zusammengeführt, nicht nach Wörtern in einer Zeile (ein Absatz ist eine Zeile), keine Workspaces auf Workspaces und
  keine persönlichen
* **E-Mails an die Redaktion, noch offen** (siehe [*E-Mails an die Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)):
  über ein Gateway nur an alle, die sich in letzter Zeit angemeldet haben (die anderen kann Camus nicht beim
  Identitätsanbieter erfragen), nichts für eine Aufgabe für eine Rolle oder Gruppe, keine E-Mail, wenn ein Antrag lange
  wartet, außer die Regeln für mehrere Freigaben geben ihm eine Frist
* **Besucherkonten, noch offen** (siehe [*Besucherkonten*](SITES.de.md#besucherkonten)): eine Datenbank für die Konten
* **Bezahlter Zugang:** Geschützte Seiten öffnen sich nur durch Anmeldung (siehe [*Geschützte
  Seiten*](SITES.de.md#geschützte-seiten)): keine Zahlung als Bedingung des Zugangs, weder für Menschen (eine
  Mitgliedschaft oder ein einzelner Artikel über einen Zahlungsdienst, der ein Besucherkonto in eine Gruppe bringt,
  solange bezahlt ist) noch für Agenten je Abruf (HTTP 402, wie x402 es macht); und eine geschützte Seite zeigt den
  anderen nichts von sich, nicht ihren Anfang mit einem Angebot zu zahlen, wie eine Paywall es tut. Offen: ein Weg, auf
  dem ein Plugin über die Auslieferung einer Seite entscheidet (erst bezahlt, dann die Seite), wie eine Prüfung eines
  Plugins über ein Release entscheidet (siehe [*Prüfungen vor einem
  Release*](PLUGINS.de.md#prüfungen-vor-einem-release)), damit jede Art zu zahlen ein eigenes Plugin ist und der Kern
  keine nennt
* **Leser einer Publikation, noch offen** (siehe [*E-Mail-Abos*](SITES.de.md#e-mail-abos)): Die Kommentare der Besucher
  (siehe [*Kommentare*](SITES.de.md#kommentare)) haben keine Zahl im JSON einer Seite, in der Abfrage der Seiten und in
  den Daten für Suchmaschinen, und die Plugins hören nichts von dem, was sich auf den Live-Servern ändert (Meldungen,
  ein Schreiber, der seinen Kommentar löscht; siehe [COMMENTS.de.md](COMMENTS.de.md#14-stufen)); keine
  Willkommens-E-Mail und keine Folge von E-Mails an einen neuen Abonnenten; nichts zählt, wer eine E-Mail öffnet oder
  darin klickt; kein Teil einer Seite nur für einige Leser (ein Block für die mit einer Rolle, ein Block nur in der
  E-Mail); nichts für das Social Web außer den Feeds, die Dienste dorthin tragen (einer Site lässt sich nicht über
  ActivityPub aus Mastodon oder Threads folgen)
* **Formulare, noch offen** (siehe [*Formulare*](SITES.de.md#formulare)): keine Prüfung der gesendeten Dateien auf Viren
  (die Scanner der Mailprogramme und Rechner der Redaktion prüfen sie), und der Eintrag für die Plugins nennt die
  Dateien ohne ihren Inhalt
* **Plugins, noch offen** (siehe [*Plugins*](PLUGINS.de.md)): Routen, die den angemeldeten Besucher kennen, andere
  Ereignisse der Live-Server als die Einträge von Formularen; kein Speicher auf den Live-Servern (ein Plugin legt seine
  Dokumente auf dem Redaktionsserver ab, siehe [*Ein eigener Speicher*](PLUGINS.de.md#ein-eigener-speicher)). Ein Plugin
  zeigt eigene Seiten und Karten im Dashboard, als Daten beschrieben, die Camus zeichnet (siehe [*Ansichten und
  Karten*](PLUGINS.de.md#ansichten-und-karten)), damit kein Code eines Plugins im Browser läuft; es prüft die Seiten
  eines Release, bevor es live geht, und kann es aufhalten (siehe [*Prüfungen vor einem
  Release*](PLUGINS.de.md#prüfungen-vor-einem-release)), und hört von den Zeiten, die sein Manifest nennt (siehe
  [*Zeiten*](PLUGINS.de.md#zeiten)). Ein Administrator gewährt einem Plugin seine Rechte einzeln (siehe
  [*Rechte*](PLUGINS.de.md#rechte)), darunter die Hosts, die es erreicht, und unter Linux hält eine Sandbox ein Plugin
  im Container (`exec`) an seine Dateien, fern von den anderen Prozessen und an die gewährten Hosts über einen Proxy von
  Camus (siehe [*Die Sandbox*](PLUGINS.de.md#die-sandbox) und [*Das Netz*](PLUGINS.de.md#das-netz)). Offen: eine
  Sandbox, wo das System kein Landlock hat (macOS, ältere Kernel), ein eigenes Netz, wo der Container Namensräume
  verweigert (die Standardprofile von Docker und Kubernetes), und der Proxy eines Plugins über einen Proxy, über den der
  Server geht
* Automatisierung: Was bei einem Ereignis geschehen soll (eine Seite veröffentlicht, ein Formular abgeschickt, ein
  Zeitpunkt erreicht), braucht ein Plugin, ein eigenes Programm; keine Schritte, in der Redaktionsoberfläche ohne Code
  zusammengestellt (eine Bedingung, eine E-Mail, eine Anfrage an einen anderen Dienst, eine Änderung an einer Seite)
* **KI-Unterstützung, noch offen** (siehe [AI.de.md](AI.de.md)): kein Glossar für Übersetzungen (die Begriffe einer
  Site, die immer gleich übersetzt werden oder gar nicht)
* **KI-Agenten, noch offen** (siehe [*Agenten (MCP)*](API.de.md#agenten-mcp)): ein öffentlicher MCP-Server auf den
  Live-Servern, der liest, was veröffentlicht ist
* **Cache-Tags, noch offen** (siehe [*Cache-Tags*](PLUGINS.de.md#cache-tags)): die schlichte Antwort 404 (an was kein
  Browser ist, eine Datei, die fehlt) trägt keine, und die Ergebnisse der Suche nennen nichts von dem, was sie fanden;
  Plugins für Fastly und Akamai
* Cache-Adapter für Redis/Infinispan; Blob-Cache für NFS-Lesezugriffe
* Objektspeicher: eine Datenbank statt der Dateien für die Releases und die Besucher (der Arbeitsstand, die Speicher der
  Live-Server und die übrigen des Redaktionsservers können in einem Bucket liegen, siehe [*Objektspeicher (S3, Azure
  Blob Storage, Google Cloud Storage)*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage))
* Linkcheck-Index persistieren (aktuell Vollscan pro Delete/Publish, liest aber nur Models)
* Links zu anderen Sites: nicht geprüft; eine Seite, deren Link zu einer anderen Site ins Leere führt, geht live, und
  nichts listet solche Links für die Redaktion auf
* Kurz-Links: Eine Seite vom Typ Weiterleitung schickt Besucher weiter, aber es gibt keine kurzen Adressen für den
  Druck, mit einem QR-Code, dessen Ziel sich später ändern lässt, und einer Zählung der Aufrufe (die Statistik lässt
  Weiterleitungen aus)
* **Weiterleitungen, noch offen:** eine Weiterleitung führt von einer Adresse weg oder von allem darunter, nicht von
  einem eigenen Muster (`/2024/*/hallo` → `/posts/hallo`); die Weiterleitungen einer Site haben keine eigene Liste,
  neben ihren Seiten
* Sehr große Dateien: Upload, Veröffentlichen, Wiederherstellen und Auslieferung streamen, aber Verschieben und Kopieren
  lesen eine Datei ganz
* Bildvarianten: Vorschaubilder für PDFs und Videos (die erste Seite, ein Standbild), beim Veröffentlichen gerechnet wie
  die Varianten
* Medien, die nächsten Stufen von [DAM.de.md](DAM.de.md): gemeinsame Inhalte in der Bibliothek (Textbausteine, Daten,
  eingebettet von den Seiten aller Sites), externe DAMs, eine Galerie der Bilder mit einem Schlagwort; eine Datei aus
  einer Site in die Bibliothek zu bringen (mit ihren Verweisen) ist vorerst Kopieren und Löschen; Schlagwörter filtern
  die Medien und die Auswahldialoge, aber nicht die Inhalte-Ansicht; keine Vererbung von einem Ordner auf seinen Inhalt;
  der Standort wird nur aus Bildern entfernt, nicht aus Videos
* Themes: Vorschau eines noch nicht aktivierten Themes ohne Wechsel, Theme-Vererbung
* Erweiterungen: noch keine Abhängigkeiten zwischen Erweiterungen, und noch keine Richtlinie der Editionen für den
  Katalog (siehe [CATALOG.de.md](CATALOG.de.md)); die Liste der Stellenangebote von Club listet ein Angebot auch nach
  seiner Frist (eine Seitenliste, gelistet bis zum Datum in `deadline`, nimmt es von selbst heraus); die `changes`
  eines Typs oder eines Elements (siehe [*Ein Typ oder ein Element, das sich
  ändert*](CONCEPTS.de.md#ein-typ-oder-ein-element-das-sich-ändert)) nennen seine eigenen Felder, nicht die in den
  Einträgen einer Liste oder eines Objekts, und keine Änderung macht ein Feld zu einer anderen Art; die Seiten der
  Workspaces, die Historie und der Papierkorb behalten die Form, in der sie geschrieben wurden (eine Seite, die von dort
  zurückkommt, ist ein Hinweis); der Typ-Editor (Erweiterungen → Typen) schreibt keine `changes` für ein Feld, das er
  umbenennt oder entfernt, und kann keinen Typ ausmustern
* **Katalog, noch offen** (siehe [CATALOG.de.md](CATALOG.de.md)): Ein Abschalten leert kein CDN; die KI-Prüfung läuft
  dort, wo ein Paket installiert wird, nicht dort, wo ein Katalog es listet: Der Katalog Dritter soll jede eingereichte
  Version ebenso prüfen und aus dem Commit, den ihr Build nennt, noch einmal packen, bevor Menschen entscheiden
* Erweiterungen, Namensräume (später, sobald Erweiterungen von Dritten dazukommen): qualifizierte Namen nur, wo nötig.
  Intern heißt der Typ `aurora:home`; eine Seite behält `type: home`, solange der Name auf ihrer Site eindeutig ist, und
  nur eine echte Doppelung muss qualifiziert geschrieben werden. Ein fester Präfix überall ist nicht geplant: Er würde
  jede Seite an den Namen der Erweiterung binden (sie umzubenennen oder zu ersetzen hieße, die Inhalte umzuschreiben;
  heute ist der Typname der Vertrag und die Erweiterung eine Umsetzung davon), und ein `:` kann nicht im Dateinamen
  eines Templates stehen (Windows), während `.` schon Typ und Ansicht trennt.
* Typen und Felder in der Redaktionsoberfläche (siehe [*Erweiterungen*](CONCEPTS.de.md#erweiterungen)): Ein Typ oder
  ein Feld, das Seiten haben, behält seinen Namen (ihn umzubenennen, schriebe die Seiten neu), eigene Inhaltselemente
  und die Ansichten eines Typs werden in den Dateien einer Erweiterung oder eines Themes geschrieben, und eine von Hand
  geschriebene oder aus einem Katalog installierte Erweiterung ändert man nur in ihren Dateien
* Arten von Feldern (siehe [*Typen mit Schema*](CONCEPTS.de.md#typen-mit-schema-felder-später-ergänzen)): keine für eine
  Person der Site (ein Verweis auf die Seite der Person genügt; die Konten der Redaktion sind kein Inhalt); höchstens
  100 Einträge in einer Liste, und Listen und Gruppen von Feldern höchstens drei tief; ein Verweis trägt keine eigenen
  Daten (die Rolle einer Sprecherin in einem Vortrag braucht eine Liste von Einträgen, jeder mit einem Verweis und einer
  Rolle, und das Gegenstück von Verweisen, `referring`, zeigt keine Verweise in Einträgen)
* Listen von Inhalten: Das Element `page-list` listet die Seiten eines Ordners, nach Typ, in einer Reihenfolge und bis
  zu einer Zahl; keine Listen, die in der Redaktionsoberfläche aus den Seiten einer ganzen Site zusammengestellt werden,
  nach ihren Feldern gefiltert und als Tabelle oder als Feed gezeigt
* Änderungsübersicht: Die Prüfung beim Trockenlauf liest alle Models (ein Cache nach Inhalts-Hash würde das auf die
  geänderten beschränken)
* Links im Fließtext: keine Sprungmarken an Listenpunkten und keine an anderer Stelle als am Ende eines Blocks
* Direktes Bearbeiten: kein Entfernen eines Bildes (nur Tauschen; Entfernen im Formular), Bilder hochladen nur im UI
  unter „Medien“, keine Bearbeitung von Listen einfacher Werte und von Werten in `{…}`-Schreibweise ohne
  Kommentarverlust; in Safari und Firefox ungeprüft (in Chromium angesehen; jsdom simuliert weder Tippen noch Layout)
* Auszeichnungen im Text: kein Unterstreichen; Farben und Größen nur als Stile des Themes, keine frei gewählten; eine
  Auszeichnung außer Hoch- und Tiefgestelltem und einem Textstil umfasst nur ganze Wörter (die Schreibweise kann keinen
  Teil eines Wortes auszeichnen); kein Bild im Fließtext (es ist ein eigenes Element); eine Zelle einer Tabelle hält
  eine Zeile, keine verbundenen Zellen
* Redaktionsoberfläche: nur in Chromium angesehen; Rückgängig geht durch die Änderungen des Entwurfs (der Text, getippt
  bis zu einer Pause, ist eine), in einem Eingabefeld des Formulars durch das des Browsers, und nicht hinter ein
  Speichern zurück; eine Sprache, die von rechts nach links geschrieben wird, dreht die Oberfläche um, aber noch nicht
  die Sites (die Themes setzen keine Richtung und sind von links nach rechts angelegt) und nicht die Felder des Inhalts
  im Formular; das Übersetzen von Camus in der Oberfläche zeigt einen Text ohne die Stelle, an der er erscheint,
  schlägt keine Übersetzung des KI-Diensts vor, und ein Text geht ins Paket, ohne dass eine zweite Person ihn ansieht
* Barrierefreiheit: Die Redaktionsoberfläche und die Themes prüft ein Programm (axe-core, siehe `tools/a11y`), noch
  nicht mit Screenreadern die Menschen, die sie benutzen; die Prüfung der Seiten (siehe
  [EDITORIAL.de.md](EDITORIAL.de.md)) erkennt keine Passage in einer anderen Sprache, die nicht als solche markiert ist,
  und nicht, ob Untertitel sagen, was gesagt wird, und sieht den Kontrast eines Themes nur, wo das Theme sagt, womit
  seine Farben stehen
* **Gleichzeitiges Bearbeiten** (weitgehend umgesetzt). Der Editor nennt, wer eine Seite sonst noch offen hat, sie
  gerade ändert oder einen Entwurf davon hat, zeigt eine Seite, die jemand gespeichert hat, so, wie sie jetzt
  gespeichert ist, wo er keine Änderungen hält, und sagt sonst, wer gespeichert hat und was (siehe [*Wer noch an der
  Seite arbeitet*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)); Speichern eines Entwurfs einer Seite, die jemand
  gespeichert hat, seit der Entwurf begann, führt beide zusammen (siehe
  [*Entwurf*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten), Paket `internal/yamlmerge`): Was nur die andere Seite
  geändert hat, bleibt, ein Text, den beide in verschiedenen Zeilen geändert haben, wird Zeile für Zeile
  zusammengesetzt, und wo beide dasselbe geändert haben, wählt der Redakteur. Offen: (1) der Rest des Drei-Wege-Merge:
  Die erste Änderung eines Entwurfs an einer Version, über die jemand gespeichert hat, und Speichern ohne Entwurf (die
  Einstellungen einer Site) bekommen weiter den Dialog „Jemand war schneller“, jetzt mit wer und was (direkt in der
  Seite werden dann nur die bearbeiteten Felder geschrieben, im Formular/YAML die ganze Datei), und zwei Änderungen in
  derselben Zeile sind eine Wahl, nicht Wort für Wort zusammengeführt, (2) wer da ist, liegt im Speicher des
  Redaktionsservers, der das UI bedient (ein Redaktionsserver aktiv/aktiv bräuchte dafür einen gemeinsamen Speicher),
  (3) ein Entwurf gehört einer Person, die Einstellungen einer Site haben keinen, (4) wer überschrieben wurde, erfährt
  das bei Seiten, die über den Editor gespeichert wurden (siehe
  [*Überschrieben*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)), nicht bei den Einstellungen einer Site, die
  trotzdem gespeichert wurden, bei einem Workspace, der mit „Überschreiben“ übernommen wurde, bei einer Seite, die über
  die API ohne `version` gespeichert wurde, oder bei einer gelöschten Seite, die wieder angelegt wurde; wo mehrere die
  überschriebenen Änderungen gemacht haben, erfährt jede Person von allen verlorenen Feldern, (5) kein gemeinsames
  Bearbeiten, während andere tippen: Was jemand anderes in der Seite oder im Formular ändert, erscheint, sobald es
  gespeichert ist, nicht Buchstabe für Buchstabe, während es getippt wird
* **Anmeldung, noch offen** (die eingebaute Anmeldung, Provider über OpenID Connect, ein Zweitfaktor und Passkeys sind
  umgesetzt, siehe [*Anmeldung und Benutzer*](SETUP.de.md#anmeldung-und-benutzer)): über einen Provider wird nur das
  ID-Token gelesen, nicht der Userinfo-Endpunkt; gemeinsam genutzter Drosselzähler (heute je Instanz)
* **Redaktionsserver mit mehreren Replicas, die gleichzeitig arbeiten** (Active/Active; nicht umgesetzt, Active/Passive
  schon: siehe [*Active/Passive*](OPERATIONS.de.md#activepassive)). Zustandslos sind Anmeldung (Header), Vorschau,
  Bearbeitungsmodus (Cookies) und die Oberfläche; Theme- und Bildvarianten-Caches liegen je Instanz. Mit gemeinsamem
  Speicher (RWX-Volume oder SQL-Treiber für den Arbeitsstand, gemeinsames `publish.dir`) läuft es an, aber **alle
  Sperren liegen im Prozess** und der Speicher kennt kein atomares „vergleichen und setzen“: (1) Speichern, direktes
  Bearbeiten und Wiederherstellen prüfen die Dateiversion und schreiben unter einem Mutex im Prozess: zwischen Replicas
  bleibt ein kurzes Fenster, in dem sich zwei Redakteure trotz Prüfung überschreiben (der SQL-Treiber schreibt zudem
  unbedingt, ohne `WHERE version = ?`; ein Arbeitsstand in einem Bucket schreibt nur über die gelistete Version); (2)
  Veröffentlichen ist nur im Prozess serialisiert und `ACTIVE` wird ohne Compare-and-Set gesetzt: bei zwei
  gleichzeitigen Veröffentlichungen auf verschiedenen Replicas kann eine überschrieben werden (die Releases bleiben,
  aber eine ist nicht live); (3) `activations.jsonl` (O_APPEND) ist auf NFS zwischen Clients nicht strikt atomar (in
  einem Bucket schon: ein bedingtes Schreiben); (4) der Hash-Cache (`hashcache.json`) wird vom letzten Schreiber
  überschrieben (nur Mehrarbeit). Active/Passive schließt diese Rennen aus; Active/Active bräuchte Compare-and-Set im
  Speicher (SQL: `WHERE version = ?`, Dateisystem: Sperre), eine verteilte Sperre fürs Veröffentlichen, die Historie in
  SQL oder einem Objektspeicher und Tests mit zwei Prozessen auf geteiltem Speicher. Ebenfalls offen: Active/Passive
  außerhalb von Kubernetes (zwei VMs auf geteiltem Speicher, mit einer Sperre darauf statt einer Lease)
* **Wiederherstellen, noch offen:** Wiederherstellen mit „Entfernen, was es im Release nicht gab“ für einen Ordner (nur
  das ganze Release kennt `prune`), eine Wiederherstellung rückgängig machen (überschriebene Änderungen im Arbeitsstand
  sind danach weg), Wiederherstellen auch ins Release hinein statt nur in den Arbeitsstand
* **Content-Elemente, offen:** in der Seite lässt sich ein neues Element hinter ein vorhandenes oder ans Ende einer
  Liste setzen, aber nicht vor das erste (das Formular kann es); nur `page` und Seiten ohne eigenen Typ rendern Elemente
  (Artikel und Events haben eigene Templates); keine Elemente, die mehrere Seiten teilen, kein Ausblenden oder
  Terminieren einzelner Elemente, keine Einstellungen je Spalte (Ausrichtung, Hintergrund), kein Blättern in einem
  Listen-Element (Ordner werden direkt gelesen, nicht ihre Unterordner); Änderungen innerhalb der Elemente verlieren
  deren Kommentare; die Rückfall-Templates nutzen Inline-Stile (ein Theme gestaltet sie mit eigenen Templates um)
* **Kopieren/Verschieben, offen:** Verschieben nur innerhalb einer Site; keine Weiterleitungen für Ordner (eine je Seite
  wäre nötig); die Änderungsübersicht erkennt Umbenennungen nicht (sie zeigt „gelöscht“ plus „neu“); Verweise in
  **Themes** (Templates mit festen Pfaden) werden nicht angepasst; nur Pfadwerte, die eine Zeile für sich sind (oder in
  einer einzeiligen `[…]`/`{…}`-Schreibweise stehen), lassen sich umschreiben, alles andere wird als „nicht sicher“
  gemeldet
* Events: keine Kalenderansicht im Browser, kein Filter nach Kategorie (nur nach Ort und Tagen), ein Termin eines
  wiederkehrenden Events hat keine eigene Seite (nur eine Änderung und einen Hinweis), und strukturierte Daten (JSON-LD)
  tragen keinen Hinweis; Audit-Abruf rechnet mit der aktuellen Zeit, nicht mit `?at=`; die Liste liest bei jedem Render
  alle Models des Ordners (für sehr viele Events wäre ein Index nötig)
* **Sites, noch offen:** Kommentare in einer Datei des Site-Stores gehen beim Speichern aus der Oberfläche verloren;
  eine Umbenennung ändert die Start-Site in den Einstellungen der Benutzer nicht (sie fällt auf die Standard-Site
  zurück); eine Site lässt sich noch nicht als Vorlage kopieren, und keine folgt einer anderen als Kopie, die deren
  Änderungen übernimmt
* Mehrere Sprachen (siehe [*Inhalte in mehreren Sprachen*](SETUP.de.md#inhalte-in-mehreren-sprachen)): Ein Fallback
  (`fallbacks`) füllt den Titel und die Felder einer Seite und die Seiten einer Liste, nicht ihre Metadaten (eine
  Beschreibung für Suchmaschinen), nicht die Texte eines Eintrags, die eine Übersetzung in einer Liste von Einträgen
  leer lässt, und nicht die Volltextsuche, die nur die Seiten der Sprache findet; und nichts außer der Sprache trennt
  Fassungen einer Seite (ein Land oder eine Zielgruppe mit eigenen Inhalten, jede mit einem Fallback auf eine andere)
* **Umzug aus einem anderen CMS, noch offen** (siehe [*Umzug von WordPress*](EDITORIAL.de.md#umzug-von-wordpress) und
  [*Umzug von TYPO3*](EDITORIAL.de.md#umzug-von-typo3)): Importe nur aus WordPress und TYPO3, keiner aus Joomla oder
  einem anderen CMS. Aus WordPress keine Kommentare über die REST-API (sie nennt die Adressen ihrer Schreiber nicht,
  eine Exportdatei schon), keine Beitragstypen von Plugins (Produkte, die Folgen eines Podcast-Plugins in den Typ der
  Erweiterung Podcast), keine eigenen Felder (ACF), keine Übersetzungen von WPML oder Polylang in die Ordner der
  Sprachen, eine Site eines Netzwerks nach der anderen. Aus TYPO3 nur der Export als XML (nicht T3D), keine Formulare
  des Form-Frameworks als Seiten vom Typ Formular, keine Besucherkonten (fe_users), keine Plugins außer der Liste der
  Nachrichten, keine alten Adressen von Nachrichten (sie hängen am Routing der Site), die Inhaltselemente anderer
  Extensions als Bootstrap Package, container und gridelements nur, soweit ihre Überschrift, ihr Text und ihre Bilder
  reichen. Ein Import läuft weiter, wenn sein Dialog geschlossen wird, aber wie er endete, sagt nur das Log
* Suchmaschinen: `lastmod` ist die Zeit, zu der die Datei einer Seite live ging, nicht die, zu der sich änderte, was sie
  zeigt (eine Übersicht, deren Liste gewachsen ist, eine Seite, deren geerbte Elemente sich geändert haben); ein Article
  hat kein `dateModified` (das HTML, das ein Release aufhebt, entsteht, bevor es live geht)
* Beobachtbarkeit, noch offen: das Log geht nach stdout, nicht per OTLP (Alloy sammelt es ein); die KI-Plugins und der
  SQL-Treiber haben keine eigenen Spans; kein Profiling (Pyroscope)
* **Besucherstatistik, noch offen** (siehe [*Besucherstatistik*](SITES.de.md#besucherstatistik)): keine Dauer eines
  Besuchs; die Zeit auf der Seite, mit der ein Besuch endet, und die Links zu anderen Sites nur mit dem Skript der Site;
  kein Verzeichnis der Einwilligungen dazu; Grafana zeigt die Summen, die Ziele und die Ereignisse, nicht die Seiten
  oder die Quellen (siehe [*Besucher in Grafana*](OPERATIONS.de.md#besucher-in-grafana); die als CSV); was ein CDN
  beantwortet, wird nicht gezählt
* Suche: kein Text von Tabellen, von den alten Formaten von Office oder von Scans (OCR), der Index einer Site im
  Speicher jedes Live-Servers (gut für Tausende Seiten, nicht für Millionen); die gesuchten Wörter nur in der
  Redaktionsoberfläche (Grafana zählt die Suchen, nach Site und ob sie etwas fanden); keine Facetten (Filter neben den
  Ergebnissen nach Typ, Ordner, Sprache oder Datum) und kein „Meinten Sie …?“ für eine Suche, die nichts findet
* **Headless, noch offen** (siehe [*Die Seiten einer Site abfragen*](API.de.md#die-seiten-einer-site-abfragen)):
  kein GraphQL; die Abfrage der Seiten behält von einer Site ihre ersten 20.000 Seiten, der Redaktionsserver liest sie
  für jede Abfrage neu, und der Audit-Server beantwortet sie nicht
* Rate-Limiting im Blocker, Markdown-Rendering
* Kubernetes: das Helm-Chart hat keine Benachrichtigungen über TLS, keinen Audit-Server, kein Alloy und keine Proben der
  Sites von außen (siehe [*Helm-Chart*](OPERATIONS.de.md#helm-chart)); die Manifeste in `deploy/k8s` sind für einen
  lokalen Cluster mit einem Node und lokal gebaute Images; der Operator aus [OPERATOR.de.md](OPERATOR.de.md) ist ein
  Konzept, nichts davon ist gebaut
* **Das Image für AWS, noch offen** (siehe [*Ein Image für AWS*](OPERATIONS.de.md#ein-image-für-aws)): noch kein Image
  gebaut und veröffentlicht, weder öffentlich noch im AWS Marketplace; `camus-setup` richtet weder E-Mail noch
  KI-Unterstützung ein; Camus auf der Maschine wird von Hand oder mit einem neuen Image aktualisiert; eine Maschine,
  ohne eine zweite, die übernimmt
* Plattformen (siehe [*Auf null skaliert*](OPERATIONS.de.md#auf-null-skaliert)): Knöpfe für Cloud Run und Azure
  Container Apps und ein Skript für Fly.io richten Camus so ein, dass es schläft, solange niemand kommt, aber die Knöpfe
  funktionieren erst, wenn das Repository öffentlich ist und seine Images veröffentlicht sind, und keiner davon lief
  schon auf seiner Plattform
* **Das Projekt, noch offen:** kein MCP-Server der Dokumente (Agenten finden sie über `llms.txt`, siehe
  [skills/](../skills/README.md)). Die Budgets für Größe und Geschwindigkeit und die Agenten als Redakteure (siehe
  [*Budgets*](../CONTRIBUTING.de.md#budgets) und
  [*Agenten als Redakteure*](../CONTRIBUTING.de.md#agenten-als-redakteure)) liefen noch nicht in der CI, die erst
  arbeitet, wenn das Repository auf GitHub liegt: Die ersten Zeiten wurden auf einem Laptop gemessen, mit Spielraum für
  einen langsameren Runner, und für die Agenten ist kein Modell genannt
