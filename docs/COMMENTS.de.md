# Kommentare der Besucher: ein Konzept

[English](COMMENTS.md) · **Deutsch**

> **Status: gebaut, alle drei Stufen** (Dezember 2026). [*Kommentare*](SITES.de.md#kommentare) in SITES.de.md sagt,
> wie es jetzt funktioniert. Dieses Dokument bewahrt das Konzept: wie die Besucher einer Site unter ihren Seiten
> antworten, mit Threads, Moderation, einer Prüfung durch den KI-Dienst und einem Ende nach einer Frist, aufbewahrt wie
> die Einträge von Formularen außerhalb der Releases; was die gebauten Stufen anders machen als zuerst gedacht, steht an
> seiner Stelle.

## Inhalt

1. [Ziel](#1-ziel)
2. [Was es heute gibt](#2-was-es-heute-gibt)
3. [Grundsätze](#3-grundsätze)
4. [Wo Kommentare offen sind](#4-wo-kommentare-offen-sind)
5. [Wer kommentieren darf](#5-wer-kommentieren-darf)
6. [Einen Kommentar schreiben](#6-einen-kommentar-schreiben)
7. [Moderation](#7-moderation)
8. [Die Prüfung durch den KI-Dienst](#8-die-prüfung-durch-den-ki-dienst)
9. [Auf der Seite](#9-auf-der-seite)
10. [Antworten und E-Mails](#10-antworten-und-e-mails)
11. [Was aufbewahrt wird, und wie lange](#11-was-aufbewahrt-wird-und-wie-lange)
12. [Die Redaktionsoberfläche und die API](#12-die-redaktionsoberfläche-und-die-api)
13. [Was sich für das Bedrohungsmodell ändert](#13-was-sich-für-das-bedrohungsmodell-ändert)
14. [Stufen](#14-stufen)
15. [Was bewusst nicht kommt](#15-was-bewusst-nicht-kommt)
16. [Entscheidungen](#16-entscheidungen)

## 1. Ziel

Eine Site, deren Seiten zu einer Antwort einladen (ein Blog, eine Zeitung, ein Verein, der über seine Arbeit schreibt),
lässt ihre Leser unter einer Seite antworten, ohne fremden Dienst: kein Skript eines Kommentardienstes, das den Lesern
von Site zu Site folgt, kein Konto dort, nichts von anderswo geladen. Was die Leser schreiben,

* **erscheint nur so, wie die Site es gewählt hat:** sofort, nachdem jemand aus der Moderation es freigegeben hat, oder
  sofort bei denen, deren Kommentare schon einmal freigegeben wurden;
* **gehört der Site, die es aufbewahrt und löscht,** getrennt vom Inhalt: kein Teil eines Release und keines Git, wie
  die Einträge von Formularen;
* **kostet die Seiten keine Geschwindigkeit:** eine Seite bleibt für alle dieselbe und wird zwischengespeichert wie
  bisher; die Kommentare kommen hinein, wenn sie ausgeliefert wird;
* **prüft der KI-Dienst, wo die Site es will,** der Spam und Verstöße gegen die Hausregeln der Site erkennt und der
  Moderation sagt, warum;
* **endet nach einer Frist,** wenn das Gespräch über eine Seite vorbei ist und nur noch Spam kommt.

## 2. Was es heute gibt

* **Die Formulare der Besucher** (Formularseiten, Registrieren, Abos) und ihr Schutz gegen Programme: ein verstecktes
  Feld, eine Mindestzeit, ein Arbeitsnachweis im Skript des Formulars, Grenzen je Netzwerkadresse und je E-Mail-Adresse,
  die alle Live-Server über `visitors.dir` teilen (siehe [*Besucherkonten*](SITES.de.md#besucherkonten)).
* **Einträge außerhalb der Releases,** in `visitors.dir` (ein Ordner oder ein Bucket): so viele Tage aufbewahrt, mit
  einer Adresse, die ein Link und ein Knopf bestätigen (`confirm`), und vom Redaktions-Server an die Plugins
  weitergegeben (siehe [*Formulare*](SITES.de.md#formulare)).
* **Besucherkonten,** die sich mit Passwort, Passkey, Links per E-Mail oder über einen Dienst anmelden, sich offen
  registrieren oder auf einen Publisher warten und ihre Daten in einem Export mitnehmen.
* **E-Mails an die Redaktion** nach Art, sofort, einmal am Tag oder gar nicht, über eine Warteschlange, die einen
  Neustart übersteht; das Dashboard mit seinen Karten.
* **Der KI-Dienst,** den allein der Redaktions-Server erreicht, über ein Plugin, für die Funktionen, die eine Site nennt
  (`ai:`, siehe [AI.de.md](AI.de.md)).
* **Etwas, das beim Ausliefern in eine zwischengespeicherte Seite kommt:** Das Skript der Statistik kommt nach dem Cache
  in eine Seite, bevor ihr ETag gebildet wird (siehe [*Besucherstatistik*](SITES.de.md#besucherstatistik)). Die
  Kommentare nehmen denselben Weg.
* **Der Import aus WordPress,** der die Kommentare der Beiträge auslässt, weil Camus keine hat (siehe [*Umzug von
  WordPress*](EDITORIAL.de.md#umzug-von-wordpress)).

## 3. Grundsätze

* **Eine Seite bleibt eine für alle.** Was alle sehen, die angezeigten Kommentare, kommt in die Seite, wenn der
  Live-Server sie ausliefert, und die Seite behält ihr Caching (standardmäßig eine Minute, `cache.max_age`). Was vom
  Besucher abhängt (wer angemeldet ist, der Stempel des Formulars, sein eigener Kommentar, der wartet), kommt über eine
  Anfrage des Skripts der Kommentare, die kein Cache aufhebt.
* **Die Live-Server nehmen an, der Redaktions-Server entscheidet.** Ein Live-Server nimmt einen Kommentar an und legt
  ihn im Speicher der Besucher ab, wie einen Eintrag; der KI-Dienst, die E-Mails an die Moderation und die Plugins sind
  Sache des Redaktions-Servers, der allein sie erreicht. Eine Site, die Kommentare sofort zeigt (Modus `none`), braucht
  dafür nichts davon.
* **Was erscheint, lässt sich zurücknehmen,** und wer moderiert, ändert nie die Worte eines anderen: freigeben,
  ablehnen, löschen, antworten.
* **Keine Adresse erscheint.** Ein Kommentar zeigt einen Namen und seinen Text. Die E-Mail-Adresse eines Gastes und das
  Konto hinter einem Namen bleiben bei der Site; die Netzwerkadresse nicht einmal dort: Sie zählt nur für die Grenzen,
  als Hash, für eine halbe Stunde, wie bei den Formularen.
* **Reiner Text.** Ein Kommentar ist Text in Absätzen; eine Webadresse wird ein Link mit `rel="ugc nofollow"`; kein
  HTML, kein Markdown, keine Bilder.
* **Für jede Art von Site.** Ein Blog, eine Zeitung, ein Verein oder eine Behörde schaltet ein, was er braucht; nichts
  ist für einen von ihnen gemacht.

## 4. Wo Kommentare offen sind

Drei Ebenen, jede schränkt die darüber ein:

* **Die Site** schaltet Kommentare in ihrer Definition ein (unter **Sites**, *Kommentare*) und nennt die Typen, deren
  Seiten sie annehmen, etwa die Artikel eines Blogs. Die Einstellungen dieses Konzepts stehen dort:

  ```yaml
  # /site-store/blog.yaml
  comments:
    types: [article]               # die Typen, deren Seiten Kommentare annehmen
    who: guests                    # Gäste mit bestätigter Adresse und Konten; accounts: nur angemeldete Besucher
    moderation: first              # all | first | none
    close_after: 60                # Tage nach dem Datum der Seite; 0 oder leer: nie
    notify: [office@example.org]   # wer neben der Moderation von jedem wartenden Kommentar hört
    rules: "Bleiben Sie beim Thema und freundlich; keine Werbung."   # im Formular und für die KI-Prüfung
  ```

* **Die Seite** sagt in ihren Metadaten *Kommentare* (`comments`, die Artikel haben, und ein eigener Typ, wo er das Feld
  nennt): leer, wie die Site sagt (offen bis `close_after`); `open`, auch nach `close_after` offen; `closed`, die
  Kommentare erscheinen, das Formular nicht, mit einer Zeile, die das sagt; `off`, nichts erscheint. Eine Seite zählt
  `close_after` von ihrem Datum an (`date`, das Artikel haben); eine Seite ohne Datum bleibt offen, bis jemand aus der
  Redaktion sie schließt.
* **Die Sprachversion:** Jede Übersetzung einer Seite ist eine eigene Seite mit eigenen Kommentaren; ein Thread auf
  Deutsch erscheint nicht unter der englischen Version.

Eine geschützte Seite (siehe [*Geschützte Seiten*](SITES.de.md#geschützte-seiten)) würde ihre Kommentare nur denen
zeigen, die sie sehen dürfen, und nur sie dürften schreiben; für eine Seite in einem verborgenen Teil der Site gälte
dasselbe. Stufe 1 lässt sie aus: Eine solche Seite nimmt keine Kommentare.

## 5. Wer kommentieren darf

* **Besucher mit einem Konto** der Site, angemeldet: Ihr Kommentar trägt den Namen des Kontos (oder einen Namen, den sie
  einmal angeben, wo das Konto keinen hat) und braucht keine Bestätigung.
* **Gäste** (`who: guests`): mit einem Namen und einer E-Mail-Adresse. Der Kommentar eines Gastes zählt erst, wenn die
  Adresse ihn bestätigt: Eine E-Mail mit einem Link geht dorthin, der zur Seite mit einem Knopf führt, damit ein
  Programm, das jeden Link einer E-Mail öffnet, nichts bestätigt, wie bei einem Formular mit `confirm`; der Kommentar
  wartet einen Tag darauf. Mit *In diesem Browser merken* (ein Kästchen, standardmäßig nicht angekreuzt) hinterlässt der
  Knopf ein versiegeltes Cookie (`camus_commenter`, ein Jahr, auf den Hosts der Site), das die bestätigte Adresse nennt:
  Der nächste Kommentar aus diesem Browser mit dieser Adresse braucht keinen Link. Wer die Adresse eines anderen
  eintippt, kommt nicht weiter als bis zu einer E-Mail an ihren Inhaber.
* **Niemand ohne bestätigte Adresse:** Ein anonymer Kommentar würde Spam einladen und jeden im Namen eines anderen
  schreiben lassen.

Der Name eines Gastes ist freier Text. Deshalb trägt eine Antwort der Redaktion, in der Redaktionsoberfläche
geschrieben, ein Zeichen der Site (*Redaktion*, wie das Theme es zeigt), das kein Formular der Site setzen kann.

## 6. Einen Kommentar schreiben

* **Das Formular** ist Teil des Blocks der Kommentare: ein Name und eine Adresse für einen Gast, der nicht gemerkt ist,
  der Text, *In diesem Browser merken*, *Bei Antworten per E-Mail benachrichtigen* (Stufe 2), die Hausregeln über seinem
  Knopf und ein Satz mit einem Link zur Datenschutzerklärung der Site (später). Sein Skript (`comments.js`) holt seinen
  Stempel, wenn die Seite lädt, rechnet den Arbeitsnachweis, wenn der Kommentar abgeschickt wird, und sendet ihn an die
  Seite selbst (`POST /posts/hello?comment`): Nichts zeigt auf `/_camus`. Ohne JavaScript lassen sich die Kommentare
  lesen, nicht schreiben, wie auch das Registrieren JavaScript braucht.
* **Der Schutz der Formulare:** das versteckte Feld, mindestens drei Sekunden, der Arbeitsnachweis, ein Stempel, der
  einmal gilt; je Site höchstens 5 Kommentare in einer Viertelstunde von einer Netzwerkadresse und 10 von einem
  Verfasser (einem Konto oder einer Adresse), was auch die E-Mails zum Bestätigen begrenzt. Was nach einem Programm
  aussieht, wird beantwortet, als wäre es angenommen, und nirgends aufbewahrt.
* **Grenzen:** ein Name mit 80 Zeichen, ein Text mit 5.000 Zeichen und höchstens 3 Links (ein Kommentar mit mehr wartet
  in jedem Modus auf die Moderation), eine Antwort nur auf einen Kommentar; eine Seite hält höchstens 1.000 wartende
  Kommentare und eine Site 10.000, darüber wird ein Kommentar mit einem Hinweis abgelehnt, damit eine Flut keine Platte
  füllt; das Formular liest höchstens 16 KB einer Anfrage, wie die anderen Formulare der Besucher.
* **Die Antwort:** JSON, aus dem das Skript den neuen Kommentar an seinen Platz setzt: angezeigt, oder als *Wartet auf
  Freigabe* markiert, nur für den, der ihn schrieb (die Anfrage des Skripts bringt ihn), oder ein Hinweis, die E-Mails
  zu prüfen, wo die Adresse ihn noch bestätigen muss.

## 7. Moderation

* **Die Modi** (`moderation`):
  * `all`: Jeder Kommentar wartet, bis jemand aus der Moderation ihn freigibt.
  * `first`: Ein Kommentar wartet, solange sein Verfasser, das Konto oder die bestätigte Adresse, noch keinen
    freigegebenen Kommentar auf der Site hat; danach erscheinen seine Kommentare sofort.
  * `none`: Jeder Kommentar erscheint sofort, und die Moderation nimmt zurück, was nicht hingehört.
* **Die Zustände:** `waiting`, `shown` und `refused`, der letzte mit seinem Grund (`spam` oder `rules`); ein abgelehnter
  Kommentar wird 30 Tage aufbewahrt, damit die Moderation sich noch umentscheiden kann, und sein Verfasser erfährt es
  nicht. Ein gelöschter Kommentar ist sofort weg; einer mit Antworten bleibt als *Gelöscht* stehen, die Antworten
  darunter.
* **Wer moderiert:** in Stufe 1 die Publisher der Site und die Administratoren, da das, was Besucher schreiben,
  personenbezogene Daten sind, wie die Einträge von Formularen; in Stufe 2 auch die Rolle `moderator`, die die
  Kommentare der Sites moderiert, zu denen sie gehört, und sonst nichts tut.
* **Was sie tun:** freigeben, ablehnen (als Spam oder als Verstoß gegen die Regeln), löschen, als Site antworten und
  einen Verfasser auf die Sperrliste der Site setzen: ein Konto oder eine Adresse, deren Kommentare sofort abgelehnt
  werden, ohne ein Wort an ihren Verfasser. Niemand in der Moderation ändert die Worte eines Kommentars.
* **Meldungen** (Stufe 2): Unter jedem angezeigten Kommentar öffnet *Melden* ein kurzes Formular (warum, mit dem Schutz
  der Formulare). Ein Kommentar, den drei Besucher gemeldet haben, geht zurück nach `waiting`, bis die Moderation
  entscheidet, und die Moderation hört von jeder Meldung. Es ist die Art Meldung, die der Digital Services Act der EU
  von Hosting-Diensten verlangt (Artikel 16).

Stufe 2 macht es so, und außerdem: Die Rolle `moderator` moderiert auf einer offenen Site und auf einer Site mit eigenen
Leuten, wo sie zu ihnen gehört, und sieht sonst nichts vom Inhalt; eine Meldung geht an die Seite wie ein Kommentar
(`do=report`), nicht an einen eigenen Pfad; jeder Besucher zählt je Kommentar einmal, nach dem Konto, der gemerkten
Adresse oder der Netzadresse, gespeichert als Hash mit Schlüssel; für Meldungen gilt die Grenze von 5 in einer
Viertelstunde aus einer Netzadresse; und ein sichtbarer Kommentar mit Meldungen hat *Behalten*, was sie beendet, wie
jede Entscheidung.

## 8. Die Prüfung durch den KI-Dienst

Stufe 2. Eine Site, die `comments` unter den Funktionen des KI-Dienstes nennt (`ai: [comments]`), lässt den
Redaktions-Server jeden neuen Kommentar binnen zwanzig Sekunden nach seinem Eingang an den Dienst geben: seinen Text,
seinen Namen, den Titel der Seite und die Hausregeln; nie die Adresse, das Konto oder die Netzwerkadresse.

* **Die Antwort** ist eine von `fits`, `rules` (gegen die Hausregeln) und `spam`, mit einem Satz, warum. Camus bewahrt
  sie mit dem Kommentar auf, und die Moderation sieht sie.
* **Was daraus folgt** (`comments.check`): Mit `hint` (Standard) wird ein Kommentar, den das Modell für Spam hält, als
  Spam abgelehnt, und alles andere geht weiter, wie der Modus sagt, mit der Antwort daneben. Mit `decide` erscheint
  außerdem in den Modi `all` und `first` ein Kommentar, den das Modell passend findet, ohne Moderation, und einer gegen
  die Regeln wartet mit dem Grund; im Modus `none` geht ein Kommentar, den das Modell für einen Verstoß oder Spam hält,
  zurück nach `waiting`.
* **Wenn der Dienst versagt** (keine Antwort, oder eine Antwort anderer Art), ändert sich nichts: Ein wartender
  Kommentar wartet weiter, ein Fehler zeigt also nie einen Kommentar.
* **Ein Kommentar ist die Eingabe des Modells,** sein Text kann also versuchen, das Modell zu `fits` zu überreden.
  Deshalb ist `hint` der Standard, und deshalb heißt `decide`, dass die Site hinnimmt, dass ein geschickter Text
  erscheinen kann, bis die Moderation oder eine Meldung ihn zurücknimmt.

Stufe 2 macht es so, mit diesen Unterschieden: Der Server sucht alle 15 Sekunden nach neuen Kommentaren; der Dienst
bekommt die Adresse der Seite statt ihres Titels, mit dem Rest eingefasst von einer Marke, die der Kommentar nicht
kennen kann; ein Kommentar, den er für Spam hält, wird in jedem Modus abgelehnt, auch in `none`, als entschieden vom
KI-Dienst (`ai:check`), was die Moderation rückgängig macht; `check` ohne `ai: [comments]` wird beim Lesen der Site
abgewiesen, damit eine Site nie geprüft scheint, wenn sie es nicht ist; die Prüfungen einer Site zählen gegen die
Tagesgrenze des Dienstes wie die Anfragen einer Person (`comments@<site>`), sodass eine Flut von Kommentaren nicht mehr
kostet; und weder ein Kommentar, über den ein Mensch entschieden hat, noch einer, den Besucher gemeldet haben, ändert
sich durch eine Antwort, die später kommt.

Auch ein Plugin kann Kommentare prüfen (Stufe 3): Es hört von jedem mit dem Ereignis `camus.comment.posted` und
antwortet `spam`, `fits` oder nichts, so wie eine Prüfung eines Plugins über ein Release entscheidet (siehe [*Prüfungen
vor einem Release*](PLUGINS.de.md#prüfungen-vor-einem-release)); ein Dienst wie Akismet wird ein eigenes Plugin, und der
Kern nennt keinen.

Stufe 3 tut das, mit diesen Unterschieden: Das Plugin braucht das Recht `comments` und hört mit `camus.comment.decided`
auch von jeder Entscheidung auf dem Redaktions-Server, durch eine Person oder ein Plugin (was der KI-Dienst entschied,
kommt mit dem neuen Kommentar, den er zuerst prüft); von einem neuen Kommentar hört es, wenn die Moderation davon hört,
und die wartet nach dem Start des Redaktions-Servers bis zu zehn Minuten auf es, solange es sein Manifest nicht genannt
hat; ein Plugin antwortet in seiner eigenen Zeit, sodass ein Kommentar, den es ablehnt, schon in ihrer E-Mail stehen
kann. `spam` lehnt den Kommentar ab, als entschieden durch das Plugin (`plugin:<name>`), nach denselben Regeln wie beim
KI-Dienst, `fits` ist ein Hinweis daneben; die Antwort jedes Plugins wird einmal aufbewahrt, höchstens zehn je
Kommentar. Das Ereignis trägt weder die Adresse noch das Konto des Verfassers, nur, ob ein Gast, ein Konto oder die Site
ihn schrieb.

## 9. Auf der Seite

* **Das Theme** setzt den Block, wo die Kommentare hingehören: `{{.Env.Comments}}` im Template einer Seite (das
  eingebaute Theme und die Themes, die mit Camus kommen, setzen es in die Ansichten von Artikeln, Seiten und Events, von
  Folgen und von den Seiten eines Handbuchs). Camus erzeugt den Block selbst, mit den Klassen `comments`, `comment`,
  `comment-reply`, `comment-site` und `comment-form`, die die Styles eines Themes gestalten; ein eigenes Template
  `comments.gohtml` eines Themes bleibt für später.
* **Im Release** enthält der Block das Formular und einen leeren Platz für die Liste. Der Live-Server setzt die
  angezeigten Kommentare ein, wenn er die Seite ausliefert, nach seinem Cache, wie er das Skript der Statistik einsetzt,
  und bevor das ETag der Seite gebildet wird, sodass eine Seite, deren Kommentare sich geändert haben, ein neues ETag
  bekommt. Jeder Live-Server behält die Kommentare einer Seite, die er gelesen hat, eine Minute lang (und vergisst sie
  sofort, wo er sie selbst geändert hat); dass der Redaktions-Server es ihm über die Benachrichtigungen der Live-Server
  sagt (siehe [*Live-Server erfahren von jedem Release*](OPERATIONS.de.md#live-server-erfahren-von-jedem-release)),
  bleibt für später. Da Browser und CDNs eine Seite auch eine Minute behalten, erscheint ein freigegebener Kommentar
  binnen höchstens zwei Minuten.
* **Die Reihenfolge:** die ältesten zuerst, jede Antwort unter ihrem Kommentar. Über 100 Kommentaren zeigt die Seite die
  neuesten 100 mit ihren Antworten und einen Link *Frühere Kommentare* (`?comments=2`), der für seine Anfrage erzeugt
  wird.
* **Ihre Zahl** (später): das JSON einer Seite, die Abfrage der Seiten (`/-/pages.json`) und die Daten für Suchmaschinen
  (`commentCount` des Artikels) geben die Zahl der angezeigten Kommentare; die Kommentare selbst stehen weder im JSON
  der Seite noch in der Volltextsuche. Gebaut in Stufe 3: `/-/comments.json?page=…&part=…` gibt einem eigenen
  Frontend die Kommentare, wie der Block sie zeigt, in Teilen von 100 Threads, ohne die Adressen der Verfasser, für
  jeden Origin.
* **Der Redaktions-Server** würde die Kommentare in der Vorschau einer Seite wie der Live-Server zeigen und für die,
  die moderieren, die wartenden markieren; Stufe 1 sagt in der Vorschau, dass Kommentare auf der Live-Site geschrieben
  werden.

## 10. Antworten und E-Mails

* **Antworten** gehen eine Ebene tief: Eine Antwort gehört zu einem Kommentar, und eine Antwort auf eine Antwort geht an
  denselben Kommentar, beginnend mit dem Namen, dem sie antwortet. Die Redaktion antwortet aus der Redaktionsoberfläche,
  mit dem Zeichen der Site.
* **An die Moderation:** eine neue Art der E-Mails an die Redaktion, *Kommentare, die warten*, die jede Person sofort,
  einmal am Tag oder gar nicht bekommt, wie die anderen; eine Karte *Kommentare, die warten* auf dem Dashboard; und die
  Adressen von `notify` hören von jedem wartenden Kommentar.
* **An die Verfasser** (Stufe 2): Mit *Bei Antworten per E-Mail benachrichtigen* kommt eine Antwort auf ihren Kommentar
  per E-Mail, nur an eine bestätigte Adresse, mit einem Link, der das beendet. So gebaut: einmal je Antwort, wenn sie
  sichtbar wird, auch für eine Antwort der Redaktion; eine Antwort auf eine Antwort benachrichtigt den Verfasser der
  Antwort, der sie antwortet, und niemand hört von seiner eigenen Antwort.
* **Den eigenen löschen:** Jede E-Mail der Kommentare trägt einen versiegelten Link, der den Kommentar löscht, um den es
  geht (ein Jahr lang); ein Besucher mit Konto löscht seine auch auf der Seite.

## 11. Was aufbewahrt wird, und wie lange

* **Mit einem Kommentar:** seine Seite und Sprache, die Zeit, der Name, der Text, das Konto oder die bestätigte Adresse,
  der Zustand und wer ihn wann entschieden hat, die Antwort der KI-Prüfung und seine Antworten. Nicht die
  Netzwerkadresse, nicht der Browser.
* **Wie lange:** ein angezeigter Kommentar so lange wie seine Seite; ein abgelehnter 30 Tage; einer, dessen Adresse ihn
  noch bestätigen muss, einen Tag. Kommentare gehen mit ihrer Seite, wenn der Papierkorb die Seite gehen lässt, und
  kommen mit ihr aus dem Papierkorb zurück; zieht eine Seite um, nimmt der Redaktions-Server ihre Kommentare mit.
* **Die Rechte der Besucher:** Der Export eines Kontos enthält seine Kommentare; ein gelöschtes Konto nimmt seine
  Kommentare mit (ein Kommentar mit Antworten bleibt als *Gelöscht* stehen, die Antworten darunter); ein Gast löscht
  einen Kommentar über den Link seiner E-Mail; und die Moderation findet alle Kommentare einer Adresse oder eines Kontos
  und löscht sie zusammen, etwa auf eine Bitte per E-Mail.
* **Dateien:** `<dir>/sites/<site>/comments/<Hash der Adresse der Seite>/` enthält `page.json` (die Adresse und die
  Sprache), `shown.json` (was die Seite zeigt, in einem Objekt, damit ein Live-Server höchstens ein Objekt je Seite und
  Minute liest; geschrieben unter der Sperre der Seite von dem, der es ändert), `items/<Zeit>-<Zufall>.json` und
  `pending/` (die Kommentare von Gästen, die auf ihre Adresse warten); Marken in `comments-waiting/`,
  `comments-refused/`, `comments-reported/`, `comments-events/` und `comments-reports/` finden die wartenden, die
  abgelehnten, die gemeldeten und die neuen Kommentare und Meldungen, von denen noch zu erzählen ist, ohne jede Seite zu
  lesen; `comments-writers/` hält die Verfasser mit einem freigegebenen Kommentar, und
  `comments-blocked.json` ist die Sperrliste. Auch in einem Bucket (siehe
  [*Objektspeicher*](OPERATIONS.de.md#objektspeicher-s3-azure-blob-storage-google-cloud-storage)); der Speicher ist eine
  Schnittstelle, eine Datenbank kann also seinen Platz einnehmen.

## 12. Die Redaktionsoberfläche und die API

* **Die Ansicht *Kommentare*** (für die, die moderieren, die Site der Kopfleiste): *Wartend* (die ältesten zuerst, mit
  der Antwort der KI-Prüfung und den Meldungen), *Angezeigt*, *Abgelehnt*; jeder Kommentar mit seiner Seite, seinem
  Verfasser (der Name, und für die Moderation die Adresse oder das Konto), seinem Text
  und *Freigeben*, *Ablehnen*, *Löschen*, *Antworten* und *Sperren*, auch für mehrere zugleich, und Filter nach Seite
  und nach Verfasser (später: Die API filtert schon nach Seite und Verfasser).
* **Der Editor einer Seite:** die Zahl ihrer Kommentare und der wartenden, mit einem Link dorthin (später), und die
  Einstellung
  `comments` unter den Metadaten.
* **API des Redaktions-Servers:** `GET /_camus/api/sites/{site}/comments?state=waiting&page=…&by=…`,
  `PATCH …/comments/{id}` (`{"page", "state", "reason"}`), `DELETE …/comments/{id}?page=…`,
  `POST …/comments/{id}/replies` und `GET|PUT …/comments/blocked`; die Werkzeuge `list_comments` und `moderate_comment`
  des MCP-Servers, für Agenten mit dem Recht (Stufe 2). Gebaut als `list_visitor_comments` und
  `moderate_visitor_comment`, getrennt von den Kommentaren zu Aufgaben, und ohne die Adressen der Verfasser, die ein
  Agent zum Entscheiden nicht braucht.
* **Die Funktionen der Live-Server,** unter dem Pfad der Funktionen der Site (`/-/`, siehe [*Die Funktionen für
  Besucher*](SETUP.de.md#sites)): `GET /-/comments/state?page=…&lang=…` (`private, no-store`: der Stempel, wer
  angemeldet oder gemerkt ist, die eigenen wartenden Kommentare), `GET /-/comments/comments.js` (das Skript des
  Formulars) und `POST /-/comments/report` (Stufe 2); ein Kommentar selbst geht an seine Seite. So gebaut, dass auch
  eine Meldung an die Seite geht (`do=report`), und ebenso der Knopf des Links, der die E-Mails über Antworten beendet
  (`do=stop`).
* **Statistik** (Stufe 2): Jeder angenommene Kommentar zählt als Ereignis `comment`, das ein Ziel nennen kann.
* **Import** (Stufe 3): Der Import aus WordPress nimmt die freigegebenen Kommentare der Beiträge mit, mit ihren
  Antworten, Namen, Zeiten und Adressen, damit ihre Verfasser sie weiter löschen können. So gebaut: allein aus einer
  Exportdatei (die REST-API von WordPress nennt die Adressen nicht), für die Beiträge und Seiten, die der Import
  schreibt, wo die Site Kommentare auf ihrem Typ annimmt; Threads beliebiger Tiefe werden Threads einer Ebene, und
  Pingbacks und Trackbacks bleiben zurück. Wo die Person, die importiert, die Kommentare der Site moderiert, erscheinen
  sie als entschieden durch den Import (`import`), die Verfasser mit einer Adresse gelten als freigegeben, und niemand
  hört von ihnen. Ein Export sagt, was sein Absender will: Der Import eines anderen (einer Person, die bearbeitet, aber
  nicht veröffentlicht) bringt sie als wartende Kommentare, von denen die, die moderieren, hören und über die sie
  entscheiden wie über neue, und gibt keinen Verfasser frei; sein Bericht zählt sie (`comments_waiting`).

## 13. Was sich für das Bedrohungsmodell ändert

Mit Stufe 1 ist in [THREATS.de.md](THREATS.de.md) hinzugekommen:

* **Jeder im Internet** schreibt Text, den andere Besucher lesen: Er erscheint maskiert, als reiner Text, seine Links
  mit `ugc nofollow`, und nur so, wie der Modus der Site sagt.
* **Ein Kommentar löst E-Mails nur an eine bestätigte Adresse aus,** mit den Texten der Site, was die Grenze hält, dass
  das, was ein Besucher schreibt, nur dorthin an andere geht, wo die Site sie gewählt hat.
* **Das Zeichen der Site** an einer Antwort setzt allein der Redaktions-Server; die Namen von Gästen sind freier Text.
* **Die Seite trägt nichts von einem einzelnen Besucher;** was von ihm abhängt, wird mit `private, no-store`
  beantwortet.
* **Die KI-Prüfung** liest Text, den ein Fremder schrieb: Was das Modell antwortet, ist ein Vorschlag (`hint`) oder ein
  Risiko, das die Site übernommen hat (`decide`).
* **Der Speicher bleibt begrenzt:** wartende Kommentare je Seite und Site, abgelehnte für 30 Tage.
* **Wer moderiert,** sieht die Adressen der Gäste: jetzt die Publisher, ab Stufe 2 die Rolle `moderator`.

Stufe 3 fügt hinzu: Ein Plugin mit dem Recht `comments` liest die Kommentare der Sites, die es verwenden, mit den Namen
ihrer Verfasser, und lehnt die ab, die es für Spam hält; `/-/comments.json` gibt jedem, was die Seiten schon zeigen.

## 14. Stufen

1. **Kommentare** (gebaut): Sites, Typen und Seiten; Gäste mit bestätigter Adresse und Konten; Antworten eine Ebene
   tief; die Modi `all`, `first` und `none`; das Ende nach einer Frist; der Block in den Themes, nach dem Cache
   eingesetzt; die Ansicht *Kommentare* für Publisher, mit Freigeben, Ablehnen, Löschen, Antworten als Site und der
   Sperrliste; die E-Mails an die Moderation und die Karte des Dashboards; die Grenzen und der Schutz; was aufbewahrt
   wird, der Export und das Löschen per Link; die Dokumente, das Handbuch und das Bedrohungsmodell.
2. **Moderation mit Hilfe** (gebaut): die KI-Prüfung (`ai: [comments]`, `hint` und `decide`); die Meldungen der
   Besucher und die Liste *Gemeldet*; E-Mails über Antworten an die Verfasser; die Rolle `moderator`; die Werkzeuge des
   MCP-Servers; das Ereignis der Statistik.
3. **Darüber hinaus** (gebaut): die Plugins (die Ereignisse `camus.comment.*` und eine Prüfung von Kommentaren durch
   ein Plugin); `/-/comments.json` für eigene Frontends; die Kommentare von WordPress im Import.

Stufe 1 ist für sich nützlich, für eine Site, die von Hand moderiert. Aus ihr bleibt für später: die Zahl der
Kommentare im JSON einer Seite, in der Abfrage der Seiten und in den Daten für Suchmaschinen; ihre Zahl im Editor einer
Seite; die Kommentare in der Vorschau; die Benachrichtigungen der Live-Server über geänderte Kommentare; Filter und
mehrere Kommentare zugleich in der Ansicht; der Link zur Datenschutzerklärung im Formular; ein eigenes Template des
Blocks in einem Theme; Kommentare auf geschützten Seiten. Stufe 2 lässt für später: Gründe einer Meldung über die drei
Arten hinaus, ein Wort an den Meldenden, was aus ihr wurde, und die Prüfung von Kommentaren, die kamen, bevor eine Site
sie wollte. Stufe 3 lässt für später: die Ereignisse dessen, was sich auf den Live-Servern ändert (Meldungen, ein
Verfasser, der seinen Kommentar löscht), die Kommentare aus der REST-API von WordPress und aus anderen Systemen, und die
Kommentare einer Seite, die ein früherer Import schrieb.

## 15. Was bewusst nicht kommt

* **Ein fremder Kommentardienst** (Disqus und ähnliche) oder sein Skript: Das hier ersetzt sie.
* **Bilder der Verfasser von einem Dienst** wie Gravatar: Jeder Aufruf einer Seite würde dem Dienst sagen, wer sie
  liest.
* **Stimmen, Reaktionen und eine Reihenfolge danach:** Sie laden Programme zum Abstimmen ein und brauchen ein Gedächtnis
  dafür, wer abgestimmt hat.
* **HTML, Markdown und Bilder** in einem Kommentar.
* **Einen Kommentar bearbeiten, sobald er erscheint,** durch seinen Verfasser oder die Moderation: Die Änderung würde
  Worte zeigen, die niemand freigegeben hat, oder Worte, die sein Verfasser nie schrieb. Das Löschen bleibt.
* **Anonyme Kommentare,** ohne bestätigte Adresse oder Konto.
* **Kommentare in einem Release** oder in Git, und eine Liste, die sich von selbst ändert, während die Seite offen ist.

## 16. Entscheidungen

Getroffen, wie dieses Konzept sie vorschlug, am 17. Dezember 2026, bevor Stufe 1 gebaut wurde:

* **Wer kommentiert, wo die Site nichts sagt:** Gäste mit bestätigter Adresse und Konten (`guests`); `accounts` für
  Konten allein.
* **Der Modus, wo die Site nichts sagt:** `all`, damit nichts erscheint, bevor jemand es gesehen hat.
* **Wer in Stufe 1 moderiert:** wer die Site veröffentlicht, und die Administratoren; die Rolle `moderator` kommt in
  Stufe 2.
* **Ein Thread je Sprachversion** einer Seite.
* **Kommentare in der Volltextsuche:** nicht.
* **Einen Gast merken:** mit einem Kästchen, das standardmäßig nicht angekreuzt ist.
* **Meldungen** (Stufe 2): Drei nehmen einen Kommentar zurück.
* **Das Ende:** gezählt vom Datum der Seite.
