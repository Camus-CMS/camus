# Das Bedrohungsmodell von Camus

[English](THREATS.md) · **Deutsch**

Wer in Camus was darf, womit jede Partei betraut ist, welche Grenzen Camus zwischen ihnen hält, und wie schwer es wiegt,
wenn eine bricht. Es ist der Maßstab für die Meldung einer Sicherheitslücke (siehe [SECURITY.de.md](../SECURITY.de.md)),
für das Review einer Änderung und für den Entwurf einer neuen Funktion: Eine Änderung, die eine Grenze verschiebt,
ändert dieses Dokument im selben Commit.

## Inhalt

1. [Was Camus schützt](#was-camus-schützt)
2. [Die Parteien](#die-parteien)
3. [Die Grenzen, die Camus hält](#die-grenzen-die-camus-hält)
4. [Schweregrade](#schweregrade)
5. [Keine Sicherheitslücke](#keine-sicherheitslücke)
6. [Bekannte Lücken](#bekannte-lücken)

## Was Camus schützt

* **Was live geht:** Eine Site zeigt, was ein Release enthält, und ein Release geht nur live, wie die Rechte und die
  Freigabe der Site es erlauben. Niemand sonst ändert, was Besucher sehen.
* **Was noch nicht live ist:** der Arbeitsstand, die Entwürfe, die Workspaces und die Anfragen zur Freigabe, und die
  versteckten Teile einer Site, die nur ihre Leute sehen (siehe [*Sites*](SETUP.de.md#sites)).
* **Die Aufzeichnung:** die Releases mit ihrer Geschichte, das Journal, wer was geschrieben hat, das Log der Freigaben
  und die Audit-Ereignisse. Sie sagen, wer was getan hat und auf welchem Weg (eine Person, ein Token, ein verbundener
  Agent).
* **Konten und Geheimnisse:** die Hashes der Passwörter und der API-Tokens, der Schlüssel der Sitzungen (`secret.key`),
  die Tokens verbundener Agenten, der Plugins, der Benachrichtigungen und eines Weckrufs, und die Geheimnisse der
  Dienste, mit denen Camus spricht.
* **Die Daten der Besucher:** ihre Konten, ihre Abos, die Einträge der Formulare und was die Statistik zählt (ohne
  Cookie, ohne etwas zu behalten, das auf eine Person weist).
* **Dass die Live-Sites da sind:** Die Live-Server liefern aus dem Speicher und halten keinen Zustand; der
  Redaktionsserver darf eine Weile weg sein, ohne dass ein Besucher es merkt.

## Die Parteien

| Partei | Erreicht | Ist betraut mit |
|---|---|---|
| **Jeder im Internet** | die Live-Server: die Seiten, die Funktionen unter `/-/` (Suche, Formulare, Kommentare, Abos, die Anmeldung der Besucher, die Abfrage der Seiten, die Feeds, die Routen der Plugins); auf dem Redaktionsserver die Anmeldeseiten, `/_camus/connect`, einen Vorschau-Link mit seinem Token, einen Weckruf mit seinem Token | nichts |
| **Ein Besucher mit Konto** | sein Konto, die geschützten Seiten seiner Rollen, seine Abos | seinen eigenen Daten |
| **Ein Redakteur** (ein Konto mit Rollen) | den Redaktionsserver, so weit die Rollen des Kontos, seine Gruppen, die Sites und Teile, zu denen es gehört, und seine Workspaces reichen (siehe [*Konten und Rollen*](SETUP.de.md#konten-und-rollen)) | den Inhalten, die diese Rechte nennen, nichts darüber hinaus |
| **Ein Übersetzer** (die Rolle `translator`, oder `translator-<code>` für eine Sprache) | die Texte von Camus in den Sprachen, die seine Rollen nennen, über die Ansicht *Übersetzen* des Redaktionsservers (siehe [*Übersetzen in der Redaktionsoberfläche*](EDITORIAL.de.md#übersetzen-in-der-redaktionsoberfläche)) | dem Wortlaut dieser Texte, den jede liest, die die Sprache wählt |
| **Ein Moderator** (die Rolle `moderator`) | die Kommentare der Besucher der Sites, in denen er arbeitet, mit den Adressen ihrer Schreiber, über die Ansicht *Kommentare* des Redaktionsservers (siehe [*Kommentare*](SITES.de.md#kommentare)) | dem, was unter den Seiten dieser Sites erscheint, und den Adressen der Schreiber |
| **Ein Administrator** (die Rolle `admin`) | alles in der Redaktionsoberfläche: Konten und Rollen, Sites, Themes, Erweiterungen, die Rechte der Plugins, die Wartung | der Installation, so weit Camus sie erreicht |
| **Ein Programm oder ein Agent** mit einem API-Token oder als verbundener Agent | die API oder den MCP-Server, mit den Rechten des Kontos, so weit das Token reicht (seine Rollen, nur lesen, einige Sites) | dem, was sein Token erlaubt; die Freigabe gilt für ihn wie für eine Person |
| **Die KI-Unterstützung und Merope** | die Texte, die die Sites an den KI-Dienst schicken; Merope handelt mit den Rechten der Person, die fragt | nichts: Was ein Modell antwortet, ist ein Vorschlag, und Merope schreibt erst, wenn die Person es erlaubt |
| **Ein Plugin** | was die Rechte, die ein Administrator ihm gewährt hat, ihm geben; ein Plugin im Container (`exec`) läuft unter Linux in einer Sandbox (siehe [*Die Sandbox*](PLUGINS.de.md#die-sandbox)) und erreicht das Netz über den Proxy von Camus (siehe [*Das Netz*](PLUGINS.de.md#das-netz)) | dem, was seine Rechte nennen |
| **Ein Theme oder eine Erweiterung** | seine Templates rendern jede Seite der Sites, die es nutzen, auch im Origin der Redaktionsoberfläche; seine Skripte laufen in den Browsern der Besucher und der Redakteure | so viel, wie der Administrator, der es installiert hat, ihm traut |
| **Ein Katalog** | bietet Pakete an; installiert selbst nichts; schaltet eine eigene Version, wo sie installiert ist, mit einem signierten Rückzug ab | nichts als seiner Signatur: Ein Paket wird nur so installiert, wie der Katalog es signiert hat (und, wo die Quelle Builder nennt, wie der Schlüssel seiner Pipeline seinen Build bezeugt hat), und nur seine eigenen Versionen werden abgeschaltet |
| **Der Betreiber** | die Maschine, die Konfiguration, die Speicher (den Arbeitsstand, die Releases, das Datenverzeichnis mit den Konten und `secret.key`, die Buckets), das Netz zwischen den Servern | allem; Camus verteidigt sich nicht gegen seinen Betreiber |

Einiges davon im Einzelnen:

* **Jeder im Internet** kommt nie weiter als ein Besucher: keine Seite, die nicht öffentlich ist, kein
  unveröffentlichter Inhalt, keine Daten eines anderen Besuchers, keine Datei eines Servers, kein Zustand eines
  Live-Servers, der die Anfrage überdauert. Pfade mit einem Segment, das mit `_` oder `.` beginnt, sind nie öffentlich.
* **Ein Redakteur** bekommt durch keine eigene Anfrage mehr als seine Rechte: keine versteckte Site und keinen
  versteckten Teil (auch nicht über einen Vorschau-Link, den er erstellt, der die Site so zeigt, wie er sie sieht, und
  nicht über einen Workspace, den er mit den Leuten eines versteckten Teils teilt, die Liste der Releases, die Prüfung
  vor dem Veröffentlichen oder die Einträge eines Formulars darin), kein Veröffentlichen, wo eine Anfrage zur Freigabe
  nötig ist, keine Freigabe der eigenen Änderung, keine Änderung daran, wer eine Seite, eine Datei oder einen Ordner
  sehen darf, wo er nicht veröffentlicht (auch nicht, indem er die Metadaten, die es sagen, für sich allein verschiebt,
  kopiert oder löscht), keine Rolle, die ihm fehlt, kein Theme, keine Erweiterung und kein `_site.yaml` (die laufen im
  Origin der Redaktionsoberfläche oder wählen, was dort läuft, und bleiben bei `admin`), auch keine frühere
  Site-Definition über das Holen eines Release. Mehrere Seiten, Dateien und Ordner auf einmal zu löschen
  (`POST /_camus/api/files/delete`) verlangt für jede Datei die Rechte, die ihr Löschen allein verlangt, und lehnt einen
  Ordner ab, der etwas enthält, das er nicht sieht. Die Änderungen nennen, wer sie geschrieben hat
  (`GET /_camus/api/changes` mit `authors=true`, aus dem Journal), nur unter denen, die der Redakteur sieht, wie es der
  Verlauf einer Seite tut; ein Veröffentlichen oder Einreichen mit `with_files` nimmt die Dateien dazu, die seine Seiten
  zeigen, gelesen mit den Rechten des Redakteurs, und verlangt für jede, was es verlangte, sie zu nennen. Was ein
  Redakteur schreibt, ist Inhalt, nie ein Skript: Es wird
  escaped gerendert, seine Auszeichnungen und Links sind aus einer festen Menge, und eine hochgeladene Datei, die ein
  Browser ausführen könnte (SVG), wird so ausgeliefert, dass sie nichts ausführt.
* **Ein Übersetzer** schreibt Daten, nie ein Skript: Ein Text eines Pakets wird überall, wo er erscheint, maskiert,
  behält die Platzhalter seines englischen Texts und die Pluralformen seiner Sprache und geht nur in die Dateien eines
  Pakets einer Sprache, die seine Rollen nennen; ohne die Rolle `editor` erreicht er keine Inhalte. Was er kann, ist
  irreführen: ein Knopf, beschriftet mit etwas, das er nicht tut, eine Warnung, die etwas anderes sagt. Der
  Redaktionsserver zeigt einen Text sofort, die Live-Sites mit dem nächsten Veröffentlichen durch jemanden, der
  veröffentlichen darf; das Journal verzeichnet jeden Text mit seiner Person. Die Rolle wird vergeben wie die eines
  Redakteurs, an Menschen, denen man die Worte der Oberfläche anvertraut.
* **Ein Moderator** entscheidet, was Besucher unter den Seiten lesen, nie über den Inhalt: Ohne die Rolle `editor`
  erreicht er keine Seite, Datei oder Release, und die Redaktionsoberfläche bietet ihm allein die Kommentare. Er sieht
  die Adressen der Schreiber, wie die, die die Site veröffentlichen: personenbezogene Daten, weshalb die Rolle an
  Menschen geht, denen man sie anvertraut. Ein Kommentar auf einer Seite in einem verborgenen Teil, zu dem er nicht
  gehört, erreicht ihn weder in der Liste der Kommentare noch in einer E-Mail. Jede Entscheidung behält seinen Namen und
  die Zeit beim Kommentar, und niemand ändert die Worte eines Kommentars.
* **Ein Administrator** kann über die Oberfläche kein Programm auf einem Server starten: Die Plugins und ihre Programme
  kommen aus der Konfiguration des Betreibers, und ein Administrator gewährt ihnen nur Rechte. Was der Administrator
  selbst tut, steht im Audit-Log, und nur die Rollen in `approval.emergency_roles` veröffentlichen im Notfall an der
  Freigabe vorbei, als solcher aufgezeichnet.
* **Ein Programm oder ein Agent** liest, was es bekommt, als Daten. Text in einer Seite, einem Import oder einer Mail
  kann Anweisungen an einen Agenten enthalten (eine Prompt Injection); was ein solcher Agent tun kann, begrenzt sein
  Token, darum wird ein Token mit den wenigsten Rollen und Sites gemacht, die seine Arbeit braucht.
* **Der KI-Dienst** sieht die Texte, die die Sites ihm schicken (siehe [AI.de.md](AI.de.md)). Seine Antworten werden als
  Text gezeigt und nur von einer Person in ein Feld übernommen; Meropes Werkzeuge schreiben erst, wenn die Person jede
  Änderung erlaubt, und nur mit den Rechten dieser Person. Die Beschreibung eines Bildes, die er in der Seite übersetzt,
  ist die, die das Formular der Person zeigt; er erfährt also nichts, was sie nicht sieht. Für die Notiz eines Release
  erfährt er die Änderungen, die der Probelauf der Person zeigt, nie die, die sie nicht sieht, und nur wo jede Site
  darunter ihn zum Schreiben nutzt. Er liest auch den Code eines Pakets, das ein Administrator prüfen lässt (siehe [*Die
  KI-Prüfung*](CATALOG.de.md#6-der-katalog-in-camus)): Ein Paket kann versuchen, dem Modell einen Befund auszureden,
  darum sind seine Dateien mit einer Marke eingefasst, die es nicht kennen kann, und jedes Zitat wird an ihnen geprüft;
  doch eine Prüfung, die nichts findet, beweist nichts, und nichts wird allein durch eine Prüfung installiert oder
  eingeschaltet. Wo eine Site es will, liest er die Kommentare der Besucher (siehe
  [*Kommentare*](SITES.de.md#kommentare)), Text Fremder, der versuchen kann, dem Modell einzureden, er passe: Ein
  Kommentar ist ebenso eingefasst, die Antwort ist eines von drei Wörtern, und der Dienst sieht nie die Adresse, das
  Konto oder die Netzadresse eines Schreibers. Was er für Spam hält, wird nur abgelehnt, was wer moderiert rückgängig
  macht; wo er entscheidet (`check: decide`), ist ein Kommentar, den er sich zum Freigeben überreden ließ, sichtbar, bis
  ihn wer moderiert oder die Meldungen der Besucher zurücknehmen.
* **Ein Plugin**, das mehr erreicht, als seine Rechte gewähren, bricht eine Grenze von Camus, wenn Camus ihm das Mehr
  gegeben hat. Die Hosts, die es erreicht, sind ebenfalls ein Recht (`network`), an das der Proxy seiner Sandbox es
  hält; wo das System die Sandbox nicht halten kann, begrenzt der Container, was das Programm selbst tut, nicht die
  Rechte; [PLUGINS.de.md](PLUGINS.de.md#das-netz) sagt, wo.
* **Ein Theme oder eine Erweiterung** ist Code in allem außer dem Namen: Seine Templates entscheiden, was eine Seite
  enthält, und seine Skripte laufen, wo seine Seiten gezeigt werden. Die Signatur eines Katalogs sagt, wer ein Paket
  veröffentlicht hat und dass es unverändert ist, nicht, dass es harmlos ist. Ein übernommener Schlüssel oder eine
  übernommene Pipeline eines Herausgebers signiert, was der Angreifer will: Eine neue Version wartet das Mindestalter
  ihres Katalogs ab, bevor sie als Update angeboten wird, damit der Katalog sie vorher zurückziehen kann, und die
  Zustimmung eines Administrators nennt das Paket über seinen Hash, damit ein Katalog es nicht hinter dem Dialog
  tauschen kann. Wo die Quelle die Builder ihres Katalogs nennt, braucht eine Version den Schlüssel der Pipeline, die
  sie gebaut hat, neben dem Schlüssel des Katalogs, damit ein gestohlener Schlüssel nicht reicht, und ihr Build nennt
  den Commit, den jeder noch einmal packen und mit dem ZIP vergleichen kann; eine übernommene Pipeline bezeugt, was man
  sie bauen lässt. Wo es trotzdem installiert wurde, schaltet der Katalog die Version ab: Die Sites, die sie nutzen,
  werden ohne sie ausgeliefert, in der Zeit, die die Redaktion zum Schauen braucht (`catalog.check`) und ein
  Live-Server, um die Liste zu lesen, welches Release sie auch ausliefern. Diese Macht hat auch der Schlüssel des
  Katalogs: Ein übernommener Schlüssel kann die Versionen dieses Katalogs abschalten, was die Sites ihr Theme oder ihre
  Erweiterung kostet, nicht ihre Inhalte, und ein Administrator schaltet sie mit einer Begründung wieder ein, im Audit.
  Vor dem Installieren kann ein Administrator den Code vom KI-Dienst prüfen lassen: Seine Befunde zitieren die Zeilen,
  und ein ernster lässt die Installation erst fragen; das ist ein zweiter Blick, keine Garantie.
## Die Grenzen, die Camus hält

Was eine Änderung einhalten muss und wonach ein Review sieht:

* **Rechte auf dem Server, bei jeder Anfrage.** Ein Knopf, den die Oberfläche verbirgt, ist keine Grenze. Die Rollen
  werden bei jeder Anfrage aus dem Konto und seinen Gruppen gelesen, und ein Token engt sie ein, erweitert sie nie.
* **Die Live-Server liefern nur aus.** Sie nehmen kein Schreiben in den Arbeitsstand oder ein Release an; was Besucher
  schicken (Formulare, Abos, Konten, Kommentare, die Statistik), wird getrennt von den Releases gehalten.
* **Was ein Besucher schreibt, geht nur an andere, die die Site gewählt hat.** Eine E-Mail, die ein Besucher auslöst,
  geht an eine Adresse im Formular nur mit Texten der Site, außer die Adresse ist bestätigt (durch einen Link, der
  dorthin ging, oder als Adresse des Kontos, mit dem der Besucher angemeldet ist): Ein Formular schickt nie den Text
  eines Fremden an die Adresse anderer.
* **Was ein Besucher für andere zum Lesen schreibt, erscheint nur so, wie die Site es gewählt hat.** Ein Kommentar
  erscheint maskiert, als reiner Text, seine Links mit `ugc nofollow`, und nur so, wie die Moderation der Site es sagt;
  der Kommentar eines Gastes zählt erst, wenn ein Link an seine Adresse ihn bestätigt; die Kennzeichnung der Redaktion
  an einer Antwort setzt nur der Redaktionsserver, während der Name eines Gastes freier Text ist; die Seite trägt nichts
  von einem einzelnen Besucher, und was es tut (der Stand des Formulars, die eigenen wartenden Kommentare), kommt mit
  `private, no-store`. Die wartenden Kommentare sind je Seite und je Site begrenzt, abgelehnte bleiben 30 Tage. Wer
  moderiert (wer die Site veröffentlicht, die Rolle `moderator` auf einer Site, in der sie arbeitet, und die
  Administratoren), sieht die Adressen der Schreiber, sonst niemand. Besucher melden einen Kommentar, jeder einmal,
  gespeichert als Hash mit Schlüssel, der niemanden nennt: Drei Meldungen nehmen ihn zurück, bis wer moderiert
  entscheidet, sodass wenige Konten oder Netze einen Kommentar eine Weile verbergen, nie ablehnen können. Die E-Mail
  einer Antwort geht nur an die bestätigte Adresse eines Gastes oder die Adresse eines Kontos, nur wo ihr Schreiber sie
  wollte, und mit einem Link, der sie beendet. Das JSON der Kommentare einer Seite (`/-/comments.json`) gibt jedem, was
  die Seite schon zeigt, keine Adresse und nichts, was wartet. Ein Plugin mit dem Recht `comments` liest die Kommentare
  der Sites, die es nutzen, mit den Namen ihrer Schreiber, nie ihre Adressen oder Konten, und sein Urteil `spam` lehnt
  einen neuen Kommentar ab, wie es der KI-Dienst darf: nie einen, über den eine Person entschieden hat, einen, den
  Besucher gemeldet haben, oder eine Antwort der Redaktion. Kommentare, die ein Import mitnimmt, erscheinen, wie die
  alte Site sie zeigte, und niemand hört von ihnen, nur wo die Person, die importiert, die Kommentare der Site
  moderiert: Ein Export sagt, was sein Absender will, darum warten die Kommentare aus dem Import eines anderen wie neue
  auf die, die moderieren, und geben keinen Schreiber frei.
* **Was ein Typ auf dem Server hält, bleibt dort.** Ein Feld mit `private` (die Adressen einer Formularseite) lesen nur
  die Templates: Das JSON einer Seite, die Abfrage der Seiten (ihre Felder, Filter und Ordnung) und die Suche lassen es
  weg.
* **Ein Export enthält, was sein Urheber sieht, ein Import schreibt, was sein Urheber schreiben darf.** Der Export
  einer Site (`GET …/sites/{site}/export`, Rolle `editor` in der Site) ist ihr Arbeitsstand, wie die Redaktion ihn in
  der Oberfläche liest: Ein verborgener Teil, den sie nicht sieht, bleibt draußen, und Entwürfe, Aufgaben, der Verlauf,
  die Definition der Site (Hosts, Personen, Teile) und die Konten sind nie darin. Inhalt ist er trotzdem: Wer das Archiv
  hat, hat Seiten, die noch nicht veröffentlicht sind. Der Import eines Exports (`POST …/import/camus`) durchläuft die
  Prüfungen jedes Imports: jeder Name innerhalb der Site, jede Datei als Upload (Typ, Inhalt, Größe, Kontingent), jede
  Seite und Einstellung nur, wo ihr Urheber sie schreiben darf (die Einstellungen der Site nur die Administration),
  nichts, was schon da ist, und kein Wort davon, was in einem verborgenen Teil liegt. Die Definition der Site ändert er
  in einem Punkt, und nur für die Administration, die sie ganz ändern darf: Eine neue Site, die keine Sprache nennt,
  übernimmt die der alten.
* **Eine Seite ändert eine andere nur mit den Rechten, jene zu schreiben.** Das Gegenstück von Verweisen (ein Feld
  `referring` eines Typs, `/_camus/api/referring`) schreibt das Verweisfeld der anderen Seite, nicht der Seite, die die
  Person bearbeitet, und braucht darum die Rechte, die andere Seite zu schreiben (ihre Site, ihren Teil, ihren
  Workspace), wie ein Verschieben, das die Verweise auf eine Seite anpasst. Es listet nur die Seiten, die die Seite
  nennen, die die Person sieht: Eine in einem verborgenen Teil gibt es für sie nicht, nicht einmal als Zahl. In einer
  Übersetzung ändert es nichts.
* **Ein Update ändert Seiten nur, wie seine Änderungen es sagen, und fragt vorher.** Wer eine Version einer
  Erweiterung oder eines Themes installiert oder hochlädt (Rolle `admin`), deren `changes` Seiten zu ändern finden,
  bekommt sie genannt, und erst nach der Bestätigung werden sie geschrieben, jede als Speichern dieser Person in
  *Änderungen*; die Schritte können nur die Felder seiner eigenen Typen und Elemente umbenennen, ihre Werte ersetzen,
  sie entfernen und füllen und ein ausgemustertes Element zu einem anderen der Site machen, geprüft beim Laden, sodass
  ein Paket nichts anderes in eine Seite schreiben kann. `/_camus/api/migrate` migriert eine Seite und ihre Entwürfe für
  alle, die sie schreiben dürfen, wie Speichern es täte; der Hinweis, der es anbietet, listet nur Seiten, die die Person
  sieht.
* **Was gesendet wird, kostet etwa so viel, wie es groß ist.** Eine Anfrage ist begrenzt, bevor sie gelesen wird (ein
  Formular der Besucher 16 KB, ein GET nichts), eine Suche, eine Bildvariante und die Statistik haben ihre Grenzen, und
  YAML, dessen Aliase es ausgeschrieben weit größer machen würden, als es ist (ein „Billion Laughs“), wird beim Lesen
  abgewiesen; der Text einer Datei wird höchstens fünf Sekunden lang gelesen, von einem Leser für PDF, der keinem Kreis
  folgt und nicht mehr Speicher verlangt, als er darf, und die gepackten Metadaten eines PNG werden höchstens auf 1 MB
  entpackt; die Exporte im Archiv eines Imports ergeben entpackt zusammen nicht mehr, als einer allein groß sein darf,
  und ebenso die Seiten und die Metadaten eines Exports von Camus, und eine Seite eines Imports nimmt höchstens
  tausendmal Inhalt von anderswo auf und liest jeden ihrer Shortcodes einmal; kein Export von TYPO3 führt den Import im
  Kreis oder tiefer als 64 Elemente; Fließtext wird in einer Zeit gelesen, die mit seiner Länge wächst, seine
  Auszeichnungen höchstens 64 ineinander gesucht, und ein Entwurf wird mit der Seite in einer zusammengeführt, die mit
  ihrer Größe wächst, höchstens 64 Ebenen tief; eine Frage an die Hilfe ist höchstens 10.000 Zeichen lang, und ihre
  Suche liest die ersten 1000: Keine kleine Anfrage und keine kleine Datei, die ein Redakteur speichert, hält einen
  Server lange auf.
* **Schreiben kommt aus der Oberfläche selbst.** Jede Anfrage, die auf dem Redaktionsserver schreibt, prüft
  `Sec-Fetch-Site` oder `Origin`; ein Token schickt kein Cookie und braucht keine solche Prüfung.
* **Ausgaben werden escaped.** Templates sind `html/template`, und Inhalte gelangen durch ihr Escaping in eine Seite;
  ein Wert, der unescaped in eine Seite geht (`template.HTML`), ist einer, den Camus selbst sicher gemacht hat, etwa die
  Auszeichnungen eines Textes, den es gerendert hat.
* **Anfragen, die andere nennen, bleiben im Internet.** Wo Camus eine Adresse abruft, die ein Redakteur, ein Agent oder
  eine andere Partei angegeben hat (die Dateien eines Imports, eine Datei, die ein Agent von einer Adresse hochlädt, die
  Metadaten eines OAuth-Clients), erreicht es nur Hosts im Internet: `transport.PublicOnly` weist private Adressen beim
  Verbinden ab, so dass DNS-Rebinding nicht daran vorbeikommt. `media.import_private_addresses` lässt die Importe in
  private Netze, für einen Betreiber, der das will.
* **Ein Plugin erreicht die Hosts, die ihm gewährt sind, im Internet.** Der Proxy eines Plugins in seiner Sandbox lässt
  es einen gewährten Host nur unter einer Adresse im Internet erreichen (`transport.PublicOnly`), und einen Host des
  Netzes des Servers nur, wo `sandbox.network` in der Konfiguration ihn nennt; er verlangt sein Passwort bei jeder
  Anfrage, und die Sandbox lässt dem Programm keinen anderen Weg hinaus, wo das System sie hält.
* **Ein Plugin handelt nie als Besucher.** Eine Route eines Plugins bekommt die Anfrage eines Besuchers ohne seine
  Cookies, seine Zugangsdaten und die Adressen, die ein Proxy schreibt, auch wo die Route weitere Header nennt, die sie
  braucht (die Signatur eines Webhooks); was sie antwortet, führt kein Skript an der Adresse der Site aus.
* **Ein Plugin läuft nie in der Redaktionsoberfläche.** Seine Ansichten und die Karten des Dashboards sind Daten, die
  Camus als Text zeichnet, nie HTML oder ein Skript; Camus fragt sie für die Person an, die sie öffnet (`GET
  /_camus/api/sites/<site>/plugins/<plugin>/views/<view>` und `…/card`), nur mit dem Recht `views` für eine Rolle, die
  die Person hat, und lässt aus der Antwort einen Link zu einer Ansicht weg, die sie nicht öffnen darf, zu einer Seite,
  die sie nicht sehen darf, zu einer Adresse, die nicht https oder http ist, und einen Knopf oder ein Formular einer
  Aktion, die sie nicht starten darf. Ein Link aus Camus hinaus öffnet sich in einem eigenen Tab, ohne die Adresse der
  Redaktionsoberfläche; was ein Knopf startet, ist eine Aktion, mit ihrer Frage und der Rolle, die sie braucht, die der
  Server noch einmal prüft.
* **Geheimnisse aus Dateien oder der Umgebung.** Nie in der Konfiguration, nie in einem Log, nie in einem
  Audit-Ereignis; ein Token wird als Hash gehalten, wo Camus es nur prüfen muss.
* **Alles, was etwas ändert, wird aufgezeichnet:** im Journal vor dem Schreiben, im Audit-Log danach, mit dem Akteur und
  dem Weg (`via`).
* **Die Tests sagen es:** Ein neuer Endpunkt kommt mit Tests, wer abgewiesen wird, nicht nur, wer hereinkommt.

## Schweregrade

Der Grad folgt daraus, wer nötig ist (je weniger Rechte ein Angreifer braucht, desto schwerer), was gewonnen wird, und
ob es in einer Konfiguration gelingt, wie die Dokumente sie empfehlen. Ein Fund, der eine Einstellung braucht, vor der
die Dokumente warnen (der Entwicklungsmodus, `trust_forwarded_host` ohne `trusted_proxies`), zählt niedriger oder gar
nicht.

| Grad | Was er bedeutet | Zum Beispiel |
|---|---|---|
| **Kritisch** | Jeder im Internet bringt ohne Konto und ohne Hilfe etwas unter seine Kontrolle, das Camus schützt | Code auf einem Server ausführen; `secret.key`, die Konten oder ein Token lesen; sich als jemand am Redaktionsserver anmelden; ändern, was eine Live-Site zeigt; unveröffentlichte Inhalte oder die Daten der Besucher im Großen lesen |
| **Hoch** | Ein Konto oder ein Schritt eines Opfers (ein Klick auf einen Link) ist nötig, oder die Reichweite ist kleiner | ein Redakteur veröffentlicht an der Freigabe vorbei, gibt seine eigene Änderung frei, erreicht eine versteckte Site oder einen versteckten Teil, gewinnt eine Rolle; ein Skript aus Inhalten läuft in der Sitzung eines anderen Redakteurs; ein Besucher liest die Daten eines anderen Besuchers oder eine geschützte Seite, die nicht zu seinen Rollen gehört; ein Token tut mehr, als es nennt; ein Plugin bekommt, was seine Rechte nicht gewähren, oder erreicht einen Host am Proxy vorbei, wo die Sandbox das Netz hält; ein Paket wird ohne gültige Signatur installiert; eine Anfrage, die andere nennen, erreicht eine private Adresse; Merope schreibt, ohne dass die Person es erlaubt hat; eine Änderung ohne ihre Aufzeichnung im Audit-Log |
| **Mittel** | Ein begrenzter Gewinn, oder ein Ausfall mit wenig Aufwand | eine Anfrage oder wenige, die einen Server unerreichbar machen (ein zu großer Body, eine Datei, die sich ohne Ende entpackt); verraten, welche Konten es gibt; Namen oder Titel unveröffentlichter Seiten; eine Änderung durch eine gefälschte Anfrage, bei der nichts verloren geht; eine Grenze der Anmeldungen, die nicht hält |
| **Niedrig** | Eine Verteidigung in der Tiefe fällt, während eine andere noch hält | ein Sicherheits-Header fehlt, ohne dass man es nutzen kann; ein Zeitunterschied ohne praktischen Nutzen; eine angezeigte Version |

Den Grad einer Meldung vereinbaren wir mit dem Meldenden im Advisory (siehe [SECURITY.de.md](../SECURITY.de.md)), und er
entscheidet, wie bald die Korrektur kommt: eine kritische, sobald sie fertig ist, eine hohe im nächsten Release.

## Keine Sicherheitslücke

* **Was ein Administrator darf:** Rechte gewähren, ein Theme oder eine Erweiterung installieren, deren Skripte in den
  Browsern der Besucher und der Redakteure laufen, Rollen ändern. Ein Theme, eine Erweiterung oder ein Plugin, das mit
  dem, was es bekommen hat, Schaden anrichtet, ist keine Sicherheitslücke von Camus.
* **Was der Betreiber darf** mit der Maschine, den Speichern, der Konfiguration und dem Netz.
* **Der Entwicklungsmodus** (`authz.dev_user`), und die anderen Fälle, die [SECURITY.de.md](../SECURITY.de.md#was-zählt)
  nennt.
* **Inhalte**, die ein Redakteur mit dem Recht zu veröffentlichen live stellt: Es ist seine Site.
* **Fluten von Anfragen** im Maßstab eines Botnetzes: Ein Live-Server hält seine Arbeit pro Anfrage klein, der Rest ist
  Sache eines CDN oder des Netzes davor.

## Bekannte Lücken

Wo Camus weniger hält, als es sollte, und es sagt: Ein Plugin im Container läuft außerhalb von Linux ohne Sandbox,
erreicht das Netz, das der Server erreicht, wo das System sein Netz nicht hält (siehe [*Das
Netz*](PLUGINS.de.md#das-netz)), und erreicht die Unix-Sockets des Systems, die der Benutzer des Servers schreiben darf
(siehe [*Die Sandbox*](PLUGINS.de.md#die-sandbox)); Dateien, die über Formulare geschickt werden, werden nicht auf Viren
geprüft (siehe [*Formulare*](SITES.de.md#formulare)); [ROADMAP.de.md](ROADMAP.de.md) nennt den Rest. Eine Meldung zu
einer davon ist trotzdem willkommen, wenn sie einen Weg zeigt, den die Dokumente nicht nennen.
