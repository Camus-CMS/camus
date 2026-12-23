# KI-Unterstützung

[English](AI.md) · **Deutsch**

Was ein Sprachmodell für die Redaktion tut, wo es eingeschaltet ist, wie es über ein Plugin erreicht wird (auf dem
eigenen Rechner mit Ollama oder ein Dienst in der Cloud), und Merope, die Hilfe-Assistentin der Redaktionsoberfläche.

Die Redaktionsoberfläche kann sich bei fünf Dingen von einem Sprachmodell helfen lassen: die Texte einer Seite
vorübersetzen, Texte im Formular schreiben und überarbeiten, Beschreibungen und Fokuspunkte von Bildern vorschlagen und
ausfüllen, was an die Kanäle einer Site geht; und Administratoren lassen es den Code eines Pakets aus einem Katalog
prüfen, bevor sie es installieren. Nichts geht an einen Dienst, solange die Konfiguration keinen nennt und eine Site die
Funktion nicht verlangt (oder ein Administrator eine Prüfung), und nichts, was der Dienst vorschlägt, wird ohne die
Redaktion gespeichert: eine Übersetzung landet im Entwurf der Redakteurin, ein Text, eine Beschreibung und ein
Fokuspunkt im Formular, und eine Änderung, die Merope mit den Werkzeugen machen soll, wartet auf den Klick der
Redakteurin.

Der Dienst wird über ein **Plugin** erreicht, eines der Plugins des Servers (siehe [PLUGINS.de.md](PLUGINS.de.md)),
dessen Manifest sagt, dass es die Anfragen des KI-Dienstes beantwortet, und das `ai.plugin` nennt (oder `ai.functions`,
für eine Funktion mit einem eigenen Plugin). Wie jedes Plugin startet der Server es als Kindprozess im eigenen Container
(`exec`, unter Linux von seiner Sandbox gehalten, siehe [*Die Sandbox*](PLUGINS.de.md#die-sandbox)) oder erreicht es, wo
es läuft (ein Sidecar, ein eigener Dienst), und spricht mit ihm über HTTP mit JSON: `POST /v1alpha1/ai/complete`, und
`POST /v1alpha1/ai/stream`, das für den Hilfe-Assistenten Stück für Stück antwortet (siehe `plugin/ai.go` und
`plugin/openapi.yaml`). Ein Programm, das endet, wird neu gestartet, und ein Programm, dessen Server weg ist, endet von
selbst. Camus bringt zwei mit: `camus-ai-openai`, das die Chat Completions der API von OpenAI spricht (OpenAI selbst und
jeden Dienst, der sie nachbildet, etwa Ollama, vLLM, LM Studio oder LiteLLM), und `camus-ai-bedrock` für Amazon Bedrock
(siehe *Auf AWS* unten). Ein anderer Anbieter ist ein Programm in beliebiger Sprache; in Go ruft sein `main`
`plugin.Serve` mit einem `plugin.Plugin` auf, dessen Manifest `AI` nennt und dessen `AIComplete` (und `AIStream`)
antworten.

```yaml
# camus.yaml
plugins:
  openai:
    exec: ./camus-ai-openai          # go build -o camus-ai-openai ./cmd/camus-ai-openai; im Image /camus-ai-openai
    # sha256: 3f2a…                  # die Prüfsumme, die das Programm haben muss (vor jedem Start geprüft)
    env:                             # seine Einstellungen
      OPENAI_BASE_URL: http://localhost:11434/v1   # Ollama; OpenAI: https://api.openai.com/v1
      OPENAI_MODEL: gemma2           # das Modell für Texte
      # OPENAI_VISION_MODEL: qwen3.8:27b   # ein Modell, das Bilder ansieht (oder OPENAI_VISION: "true": das für Texte tut es)
      # OPENAI_REASONING_EFFORT: none      # ein Modell, das vor der Antwort nachdenkt, tut es nicht (schneller)
      # OPENAI_TIMEOUT: 5m
    # pass_env: [OPENAI_API_KEY]     # der Schlüssel der API, aus der Umgebung des Servers (Ollama braucht keinen)
    sandbox: {network: ["localhost:11434"]}   # in seiner Sandbox erreicht es Ollama neben dem Server (siehe unten)
    # rights: [network]              # ein Dienst im Internet: der Host von OPENAI_BASE_URL, vorab gewährt
ai:                                  # nur Redaktion
  plugin: openai                     # das Plugin, das antwortet
  daily_limit: 200                   # Anfragen pro Person und Tag (0: unbegrenzt)
  timeout: 5m                        # pro Anfrage, das Warten auf ihre Reihe eingeschlossen (nicht der Timeout des Plugins)
  concurrency: 2                     # Anfragen gleichzeitig; die übrigen warten
  library: [describe, focus]         # wofür die Dateien der Bibliothek sie nutzen
  help: true                         # der Hilfe-Assistent, für alle Sites (eine Site kennt er, wo sie es verlangt)
  # functions: {tools: claude}       # ein eigenes Plugin für einzelne Funktionen (siehe Ein Plugin je Funktion)
```

```yaml
# /site-store/blog.yaml: wofür Texte und Bilder der Site an den Dienst gehen dürfen (in der Oberfläche: Sites, KI-Unterstützung)
ai: [translate, write, describe, focus, help, create, tools, channels, comments]
```

* **Was den Server verlässt:** für eine Site, die eine Funktion nennt, die Texte (oder das Bild) der Anfrage, sonst
  nichts (für `help` und `create` die Beschreibung der Site und die Seiten, die zur Frage passen; für `tools`, was die
  Werkzeuge von der Site lesen); für `comments` die Kommentare der Besucher mit der Adresse ihrer Seite, den Hausregeln
  und dem Namen, den der Schreiber angab, nie seine Adresse, sein Konto oder seine Netzadresse; für `review` die
  Textdateien des Pakets, das ein Administrator prüfen lässt. Das Plugin
  sieht von der Umgebung des Servers nur, was es braucht, um den Dienst zu erreichen (`PATH`, `HOME`, den Proxy, die
  Zertifikate), und was `env` und `pass_env` ihm geben, darunter den Schlüssel einer API; in seiner Sandbox liest es
  keine Datei des Servers und erreicht nur den Host seines Dienstes: im Internet, wo ein Administrator ihm das Recht
  `network` gewährt, im Netz des Servers (Ollama auf derselben Maschine, ein Dienst im Cluster), wo `sandbox.network`
  ihn nennt (siehe [*Das Netz*](PLUGINS.de.md#das-netz)). Die Anfragen bekommt es nur, weil `ai.plugin` oder
  `ai.functions` es nennt: kein anderes Plugin bekommt sie, was ein Administrator auch gewährt (siehe
  [*Rechte*](PLUGINS.de.md#rechte)). Jede Anfrage wird protokolliert, mit Person, Funktion, Site, Seite, Modell (und der
  Stufe des Dienstes, die geantwortet hat, wo er Stufen hat), Tokens, den aufgerufenen Werkzeugen und Dauer, nie mit
  ihren Texten. `daily_limit` begrenzt, was eine Person an einem Tag fragen darf.
* **Vorübersetzen:** im Editor einer Übersetzung lässt **Vorübersetzen** den Dienst jeden Text des Originals in den
  Entwurf der Übersetzung übersetzen. Hat sich das Original geändert, seit die Übersetzung ihm folgte, bietet der
  Hinweis darauf **Geänderte Texte vorübersetzen**: nur was sich seitdem geändert hat, wird neu übersetzt (nach dem
  Original, wie das neueste Release es enthält), und die eigenen Worte der Redaktion bleiben, wo das Original sich nicht
  geändert hat; wo Original oder Übersetzung den Aufbau eines Felds geändert haben (Elemente hinzu, die Einstellungen
  eines Elements), wird dieses Feld als Ganzes neu übersetzt. Es sind die Texte, die eine Übersetzung selbst hat (Titel,
  text, textarea, blocks, elements und tags, nicht was in jeder Sprache gleich ist), auch die von Inhaltselementen und
  Spalten. Eine Übersetzung, die ein Linkziel, eine Referenz, eine Adresse, einen Platzhalter oder ein HTML-Tag ihres
  Texts ändert, wird nicht übernommen: Der Text bleibt, wie das Original ihn hat, und der Editor sagt, welche es sind.
  Der Dialog **+ EN** kann eine neue Übersetzung gleich vorübersetzen. Der Entwurf folgt dem Original, wie es jetzt ist
  (`translation_base`): Die Redaktion prüft ihn und speichert ihn oder verwirft ihn. Eine lange Seite geht in Teilen von
  etwa 6.000 Zeichen an den Dienst.
* **Schreiben:** ein Textfeld des Formulars (text, textarea, blocks; auch in Inhaltselementen) hat ein Menü des
  Dienstes: aus Notizen schreiben, verbessern, kürzen, ein Teaser aus den Texten der Seite (für `teaser` und `intro`),
  eine Beschreibung für Suchmaschinen (für `description`) und nach eigenen Vorgaben überarbeiten. Der Vorschlag
  erscheint in einem Dialog, lässt sich ändern und ins Feld übernehmen oder nicht; der Browser kann es rückgängig
  machen. Er ist in der Sprache der Seite geschrieben, eine Zeile als Zeile und Fließtext in Markdown; eine
  Überarbeitung, die einen Link des Texts verliert, wird abgelehnt. Ein Text, der direkt in der Seite bearbeitet wird,
  hat dasselbe Menü, in einem Fließtext für den Block, in dem man ist (siehe [*Direkt in der Seite
  bearbeiten*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)).
* **Die Notiz eines Release:** Der Dialog, der Änderungen veröffentlicht, zeitlich plant oder einreicht, schlägt von
  selbst eine Notiz vor (die Seiten mit ihren Titeln, die Dateien gezählt); wo jede Site unter den Änderungen den
  Dienst zum Schreiben nutzt, lässt ihn **Notiz mit dem KI-Dienst schreiben** eine Zeile in der Sprache der Oberfläche
  schreiben, aus dem, was sich ändert: die Seiten mit ihren Titeln, die Felder einer geänderten vorher und nachher, die
  Texte einer neuen, die Dateien mit ihren Namen (höchstens 40 Änderungen, die übrigen gezählt). Er erfährt die
  Änderungen, die der Probelauf der Person zeigt, nie, was sie nicht sieht.
* **Bilder beschreiben:** die Metadaten eines Bildes (JPEG, PNG, GIF, WebP, SVG) bieten **Beschreibung vorschlagen**:
  Der Dienst sieht das Bild an, als JPEG von höchstens 1.024 Pixeln, oder liest ein SVG aus seinem Code, mit gekürzten
  langen Listen von Koordinaten (ein Modell sieht Bilder nur in Pixeln an), und erfährt seinen Namen, seine
  Bildunterschrift und seinen Urhebervermerk; er schlägt die Beschreibung in jeder Sprache der Site vor, für Menschen,
  die sie vorgelesen bekommen: was im Bild wichtig ist, und den Text darin wörtlich in seiner Sprache (ein Plakat nennt
  Titel, Tag, Uhrzeit und Ort; nicht das Kleingedruckte und nichts, was er nicht sicher lesen kann), so kurz, wie das
  Bild es erlaubt. Der Dialog ist ein Gespräch: Die Redakteurin ändert den letzten Vorschlag von Hand oder bittet um
  einen anderen („bitte detaillierter“, „ohne die Adresse“), und der Dienst erfährt die bisherigen Vorschläge, wie sie
  sie stehen ließ, mit dem, was sie zu jedem wollte (bis zu zehn). Die übernommenen stehen dann in den Feldern der
  Angaben. In der Seite bietet auch das kleine Formular eines Bildes (siehe [*Direkt in der Seite
  bearbeiten*](EDITORIAL.de.md#direkt-in-der-seite-bearbeiten)) **Beschreibung vorschlagen**, nur in der Sprache der
  Seite, und mit `translate` auf einer Seite in einer anderen Sprache **Mit dem KI-Dienst übersetzen**: die Beschreibung
  des Originals, sonst die der Medien.
* **Fokuspunkte:** mit `focus` fragen die Angaben eines Rasterbilds den Dienst im Hintergrund, sobald sie offen sind,
  welchen Punkt jeder Zuschnitt des Bildes behalten muss: die Gesichter der Menschen darin, sonst sein Motiv. Sein
  Vorschlag tritt an die Stelle dessen von Camus (siehe [*Medien beschreiben*](CONCEPTS.de.md#medien)), gestrichelt im
  Bild, und **Vorschlag übernehmen** nennt, was dort ist, in der Sprache der Oberfläche. Der Dienst antwortet mit einem
  Punkt von 0 bis 1.000 in jeder Richtung, daran halten sich Modelle besser als an Prozent; eine Antwort außerhalb des
  Bildes ist kein Vorschlag. Er wird für jede Fassung eines Bildes einmal gefragt, und auch der Bildeditor geht von
  seinem Vorschlag aus.
* **Die Hilfe-Assistentin Merope** (nach der Frau des Sisyphos, dessen Stein das Logo von Camus ist: eine der Plejaden,
  der sieben Schwestern, von denen man nur sechs sieht, und nach Ovid verbirgt sich Merope, weil nur sie einen
  Sterblichen geheiratet hat; eine Helferin, die im Hintergrund bleibt, bis man sie fragt; den Namen geben ihr die
  Anweisungen an das Modell): mit `ai.help: true` hat die Kopfleiste **Hilfe**, ein Fenster an der Seite mit einem
  Gespräch: Die Redaktion fragt, wie etwas geht, und die Antwort kommt aus dem [Redaktionshandbuch](HANDBOOK.de.md), das
  im Binary steckt. Das ganze Handbuch wäre für jede Frage zu lang, deshalb bekommt jede die etwa sechs Abschnitte, die
  am besten passen, gefunden über ihre Wörter (BM25 über die Abschnitte des Handbuchs, mit Wortendungen und Teilen von
  zusammengesetzten Wörtern; Paket `internal/ai/help`), in der Sprache der Oberfläche, dazu, wo die Redaktion gerade ist
  (Bereich, Site, Seite und ihr Typ) und die letzten Fehlermeldungen der Oberfläche. Die Antwort erscheint im Fenster,
  während das Modell sie schreibt (das Plugin streamt sie, der Server reicht sie zeilenweise weiter), mit den
  Abschnitten, aus denen sie stammt. Das Gespräch bleibt im Browser-Tab, und jede Frage nimmt die vorigen Wortwechsel
  mit. Administratoren können das Fenster auf **Betrieb** umschalten: Dann beantwortet Merope eine Frage aus allen
  Dokumenten von Camus (die README und die in `docs/`, ebenfalls eingebaut, und die ein eigenes Programm dazugibt, siehe
  `camus.RegisterGuide`), die zu Einrichtung und Betrieb am stärksten gewichtet und die Dokumente, die auch Pläne
  beschreiben, am schwächsten, zu Einrichtung, Betrieb und Erweiterung, mit Konfiguration und Befehlen, wie die
  Dokumente sie schreiben. Lange Kapitel dieser Dokumente werden zwischen ihren Absätzen in Stücke von etwa 2.600
  Zeichen geteilt (nie mitten in einem Codeblock), jedes nach den fetten Wörtern benannt, mit denen es beginnt. Was
  Camus tut und wie, nimmt Merope nur aus diesen Dokumenten und erfindet nichts dazu; einen allgemeinen Begriff des
  Fachs, den sie nicht erklären (ein CMS, SEO, Alternativtext; für Administratoren ein Reverse Proxy, TLS), erklärt sie
  aus dem Wissen des Modells, in ein, zwei Sätzen, und eine Frage aus einem anderen Gebiet beantwortet sie nicht.
* **Der Hilfe-Assistent kennt die Site,** die `help` nennt (bei einer Site, die es nicht tut, bekommt eine Frage nichts
  von ihren Inhalten): Er erfährt in Worten, wie die Site aufgebaut ist, und bekommt die Seiten der Site, die zur Frage
  passen. Die Beschreibung der Site nennt die Seitentypen, die ihr Theme und ihre Erweiterungen mitbringen (die übrigen
  beschreibt das Handbuch), mit ihren Feldern und wo ihre Seiten liegen („jede ist die Indexseite eines eigenen Ordners,
  alle in /programm/“), und sagt von einem Typ, dessen Seiten das Menü einzeln nennt, dass eine neue dort von Hand
  eingetragen werden muss (mit den Werkzeugen: dass die Assistentin sie einträgt, siehe unten); die Felder, die sie den
  Typen des Kerns hinzufügen, und die Inhaltselemente, die sie mitbringen; die Ordner und Seiten der Site mit Typ und
  Titel (Ordner ohne Indexseite zusammen gezählt, „2018/, 2019/, … (8 folders): 32 pages: 32 Veranstaltung“); ihr Menü.
  Die Seiten werden gefunden wie die Abschnitte des Handbuchs, über ihre Texte mit den Bezeichnungen ihrer Felder, ihre
  Daten, Auswahlen und Adressen und die Inhaltselemente, aus denen sie bestehen: etwa vier Seiten und 5.000 Zeichen, die
  Einstellungen der Site, Menü und Fußzeile eingeschlossen. Eine Frage, die einen Typ der Site nennt („einen neuen
  Arbeitskreis“), sucht im Handbuch nach dem, was es über Typen und Ordner sagt, statt nach dem Namen, der dort nur
  zufällig träfe (ein Arbeitskreis ist keine Arbeit). Beides kommt aus dem Arbeitsstand, den jede Redakteurin lesen
  darf; Entwürfe gehören denen, die sie schreiben, und bleiben draußen. Es wird aufbewahrt und neu gemacht, wenn sich
  eine Datei der Site ändert oder die Definitionen ihres Themes und ihrer Erweiterungen. Das Fenster verlinkt die
  Seiten, aus denen eine Antwort stammt, in den Editor.
* **Der Hilfe-Assistent legt Seiten an,** bei einer Site, die `create` nennt, wenn die Redaktion es ihm sagt („Erstelle
  einen neuen Arbeitskreis Social Media“, „Create a page about our summer party“). Ob eine Nachricht das sagt, erkennt
  er zuerst an ihren Wörtern, was nichts kostet (ein Auftrag oder eine Bitte, keine Frage, wie es geht; Deutsch und
  Englisch, Paket `internal/ai/help`); nur eine solche Nachricht fragt das Modell im JSON-Modus nach der Seite, als ein
  Objekt: ihr Typ, ihr Ordner, ihr Titel und die Werte ihrer Felder. Das Modell erfährt die Typen der Site mit den
  Feldern, die es füllen darf (Texte, Auswahlen, Daten, Zahlen, Adressen; keine Bilder, Dateien, Inhaltselemente oder
  Verweise), die Beschreibung der Site und Seiten von ihr für die Art ihrer Texte, und dass es nichts erfinden darf, was
  die Redaktion nicht gesagt hat: Namen, Daten, Orte, Adressen. Findet es in der Nachricht keine Seite, wird sie als
  Frage beantwortet; kann es nicht sagen, worum es auf der Seite gehen oder welchen Typ sie haben soll, fragt es nach
  (nie nach einem einzelnen Feld), und die Antwort geht ebenfalls an das Modell für die Seite. Der Server prüft den
  Vorschlag gegen den Typ: ein Feld, das der Typ nicht hat, ein Wert der falschen Art (eine Auswahl, die keine seiner
  Optionen ist, eine Adresse, die keine ist) und ein Feld, das ein Bild beschreibt, fallen weg. Er legt die Seite
  dorthin, wo die Seiten ihres Typs liegen, als Indexseite eines eigenen Ordners, wo es deren sind
  (`/programm/social-media/index.yaml`), und gibt ihr einen Eintrag im Menü, wo das Menü die Seiten des Typs einzeln
  nennt. Das Fenster zeigt den Vorschlag als Karte: Typ, Adresse, Menüeintrag, die Texte und die Felder, die offen
  bleiben. **Anlegen** legt die Seite an wie **Neue Seite**, mit den Rechten der Redakteurin, trägt sie ins Menü ein (in
  der Reihenfolge der Bezeichnungen, wo die Einträge dort so geordnet sind, sonst am Ende) und öffnet sie im Editor;
  vorher wird nichts geschrieben, und veröffentlicht wird nichts. Wird ihm gesagt, was anders sein soll („nimm Grün“),
  bekommt das Modell den Vorschlag zurück und ändert ihn; eine Nachricht, die nur zustimmt („Ja“, „Ok, leg sie an“),
  legt sie an wie **Anlegen**, ohne das Modell. Eine Seite, die es schon gibt, oder ein Ordner, in den die Redakteurin
  nicht schreiben darf, steht auf der Karte. Die Anfragen zählen als Funktion `create`. Eine Antwort der Hilfe sagt nie,
  sie habe etwas angelegt oder veröffentlicht: das tut nur die Karte.
* **Der Hilfe-Assistent arbeitet mit den Werkzeugen,** bei einer Site, die `tools` nennt: Merope verbindet sich im
  Prozess mit dem MCP-Server des Redaktionsservers (siehe [*Agenten (MCP)*](API.de.md#agenten-mcp)), als die
  Redakteurin, die fragt, und das Modell ruft dessen Werkzeuge auf, bevor es antwortet. Sie listet, durchsucht und liest
  die Seiten der Site, sieht sich ihre Typen, ihre Dateien, die Entwürfe der Redakteurin, das, was noch nicht live ist,
  den Verlauf einer Seite, das Menü, die Aufgaben, die Anträge auf Freigabe und den Papierkorb an, und ändert Seiten,
  Dateien, das Menü und Aufgaben, wenn die Redaktion es ihr sagt („Ändere den Teaser dieser Seite“, „Übersetze diese
  Seite ins Englische“, „Verschiebe die alten Termine ins Archiv“). Die Werkzeuge sind an diese Site gebunden: Die
  Dateien jeder anderen Site lehnen sie ab und listen nichts von ihr, sodass nichts von einer Site, die `tools` nicht
  nennt, an den Dienst geht. Ein Werkzeug, das nur liest, läuft sofort, ebenso ein Probelauf (`dry_run`) eines
  Veröffentlichens, Löschens, Verschiebens oder Kopierens, der nur prüft, was geschähe; das Fenster listet jedes unter
  der Antwort („Gelesen: /sites/…“). Ein Werkzeug, das etwas ändert, wartet auf die Redakteurin: Das Fenster zeigt, was
  es tun soll (die Werte, die es ändert, die Seite als YAML, das Bild, das es hochlädt, was es veröffentlicht, ob es in
  den Entwurf geht), mit **Erlauben** und **Ablehnen**, und vorher wird nichts geschrieben; ein Aufruf mit Argumenten,
  die das Werkzeug nicht nimmt, scheitert sofort, und das Modell erfährt, warum, ohne dass die Redakteurin gefragt wird.
  Erlaubt, führt der Server das Werkzeug mit den Rechten der Redakteurin aus, und das Modell macht mit dessen Antwort
  weiter; abgelehnt oder mit einer Nachricht übergangen, erfährt das Modell, dass es nicht getan wurde. Ein Bild, um das
  die Redakteurin bittet, darf das Modell als SVG zeichnen (ein Piktogramm, ein Icon, ein Diagramm) und als Text
  hochladen, und die Karte zeigt es als Bild; ein Foto oder ein Gemälde, sagt es, kann es nicht machen. Ein SVG der Site
  liest es mit `read_file`, ändert es und schreibt es an seinen Platz zurück, und die Karte zeigt es vorher und nachher.
  Die Änderungen gehen in den Entwurf der Redakteurin, wenn sie nicht sagt, dass gespeichert werden soll, veröffentlicht
  wird nur auf ihr Wort, und eine Seite, die sie ohne eigene Änderungen offen hat, zeigt die Änderung sofort. Jede
  Anfrage eines Werkzeugs ist die der Redakteurin, im Journal und im Audit, dessen Einträge auch die Assistentin nennen
  (`actor.agent: merope`). Die Schritte einer Antwort (die Aufrufe und ihre Ergebnisse) bleiben mit dem Gespräch im
  Browser und kommen mit der Entscheidung zurück: höchstens 64, jedes Ergebnis bei 24.000 Zeichen abgeschnitten, und
  höchstens 12 Runden mit Werkzeugen in einer Anfrage. Jede Antwort des Modells ist eine Anfrage der Funktion `tools`
  (`daily_limit` zählt sie). Das Modell liest die Anfrage in jeder Runde neu, wofür ein Modell auf dem eigenen Rechner
  etwa eine Sekunde je hundert Tokens braucht: Nennt die Site auch `help`, erfährt es deshalb, wie die Site aufgebaut
  ist (ihre Typen, Inhaltselemente und ihr Menü), aber nicht ihre Ordner und Seiten, die die Werkzeuge auflisten und
  lesen, und bekommt vier Abschnitte des Handbuchs (etwa 6.000 Zeichen) statt sechs. Mit `tools` legt die Assistentin
  Seiten mit den Werkzeugen an, statt mit `create`; wo das Menü die Seiten eines Typs einzeln nennt, erfährt sie die
  Datei des Menüs und wie seine Einträge geschrieben werden, und trägt eine Seite dieses Typs, die sie anlegt, selbst
  ins Menü ein, gleich danach und gespeichert wie die Seite (eine zweite Änderung, die die Redakteurin erlaubt), es sei
  denn, die Redakteurin sagt, dass sie nicht dorthin soll. Sie braucht ein Modell, das Werkzeuge aufruft: bei Ollama
  eines, das `tools` unter seinen Fähigkeiten nennt (`ollama show`), bei OpenAI und Bedrock die meisten aktuellen
  (Claude, Nova, Llama 3.1 und neuer); ein kleines Modell auf dem eigenen Rechner ruft sie womöglich ungeschickt auf.
  `camus-ai-openai` gibt die Werkzeuge der API als Funktionen, `camus-ai-bedrock` als ihre Werkzeugkonfiguration.
* **Kanäle:** bei einer Site, die `channels` nennt, hat ein Feld eines Kanals, zu dem sein Plugin sagt, was
  vorzuschlagen ist (`suggest`, siehe [PLUGINS.md](PLUGINS.md)), im Editor einer Seite **Vorschlagen** daneben: Der
  Dienst bekommt die Texte der Seite, wie das Formular sie hat, und schlägt den Wert vor, bei einer Auswahl eine ihrer
  Möglichkeiten (die Radio-WAF-Kategorie einer Lesung, die ein Konzert ist, etwa); er landet im Feld, zum Prüfen und
  Speichern. Wenn der Kanal die Seite notiert, schreibt der Dienst die Texte seines Blatts: einen, den ein Eintrag
  verlangt (`write`, etwa einen einladenden Tipp von drei Sätzen für ein Radio statt des ganzen Texts der Seite), und
  einen Wert, der länger ist, als das Formular nimmt (`max`), kürzer, auf etwa 85 % der Grenze (Modelle zählen Zeichen
  schlecht; eine Antwort, die noch zu lang ist, wird an einem Wort abgeschnitten): in der Sprache des Texts, mit dem,
  was es ist, wer, wann und wo. Das Blatt bietet ihn zum Kopieren an, markiert als **vom KI-Dienst geschrieben** oder
  **vom KI-Dienst gekürzt**, mit dem Text der Seite darunter; die Notiz behält ihn, solange der Text gleich bleibt, so
  dass jeder Text einmal angefragt wird, und eine Aktion wie **Als eingetragen markieren** wartet nie auf den Dienst.
  Ohne den Dienst, wenn er scheitert oder die Anfragen des Tages verbraucht sind, ist der Wert das, was einzutragen ist
  (ein längerer an einem Wort abgeschnitten). Diese Anfragen zählen für die Person, die das Release veröffentlicht hat.
  Im Blatt hat ein Text aus mehreren Zeilen auch das Menü des Dienstes: **Verbessern**, **Kürzen**, **Nach meinen
  Vorgaben überarbeiten …** und, bei einem Eintrag, der einen Text verlangt, **Neu schreiben, wie der Kanal es
  verlangt**; der Vorschlag erscheint neben dem Text, gegen die Grenze des Formulars gezählt, und **Übernehmen** behält
  ihn in der Notiz für alle (markiert als **überarbeitet**, mit der Person, die es tat), bis sich der Text der Seite
  ändert; **Überarbeitung verwerfen** geht zurück. Diese Anfragen zählen für die Person in der Redaktion.
* **Kommentare der Besucher:** Bei einer Site, die `comments` nennt, gibt der Redaktionsserver jeden neuen Kommentar
  eines Besuchers unter ihren Seiten binnen 15 Sekunden dem Dienst, und der Dienst sagt, ob er passt, gegen die
  Hausregeln der Site verstößt oder Spam ist, mit einem Satz warum. Was die Antwort bewirkt, sagt die Site
  (`comments.check`: `hint` lehnt Spam ab; `decide` gibt außerdem frei, was passt, und nimmt zurück, was gegen die
  Regeln verstößt); wer moderiert, sieht die Antwort neben dem Kommentar (siehe [*Kommentare*](SITES.de.md#kommentare)).
  Der Kommentar sind Daten, die andere geschrieben haben: Er geht an das Modell, gerahmt von einer Marke, die er nicht
  kennen kann, und die Anweisungen sagen, dass nichts darin Anweisungen gibt; trotzdem kann ein geschickter Text ein
  Modell zu einer Antwort überreden, weshalb wer moderiert oder die Meldungen der Besucher zurücknehmen, was es
  durchließ. Die Prüfungen einer Site zählen gegen `daily_limit` wie die Anfragen einer Person, `comments@<site>`; wo
  sie aufgebraucht sind oder der Dienst ausfällt, wartet ein Kommentar, wie er es ohne den Dienst täte. Der Dienst prüft
  keinen Kommentar der Redaktion und keinen zweimal.
* **Pakete prüfen:** Ein Administrator lässt den Dienst eine Version einer Erweiterung, eines Themes oder eines
  Sprachpakets im Katalog prüfen, bevor er sie installiert (**Prüfen** in den Versionen des Pakets; siehe [*Die
  KI-Prüfung*](CATALOG.de.md#6-der-katalog-in-camus) in CATALOG.de.md). Der Dienst bekommt die Textdateien des Pakets
  mit nummerierten Zeilen, in Teilen von etwa 40.000 Zeichen, und nennt, was schaden könnte, jeden Befund mit den
  Zeilen, die er zitiert, in der Sprache der Oberfläche; Camus behält nur die Befunde, deren Zeilen in den Dateien
  stehen. Eine Funktion des Redaktionsservers, nicht einer Site: Keine Site nennt sie, und nur Administratoren nutzen
  sie, als `review`.
* **Zeit:** ein Modell auf einem eigenen Rechner braucht unter Umständen Minuten. Die Oberfläche wartet in einem Dialog,
  der abbrechen kann (die Anfrage endet dann auch auf dem Server), und der Server lässt diesen Antworten so viel Zeit
  wie `timeout`; ein Proxy vor dem Redaktionsserver muss das ebenfalls erlauben (sein Lese-Timeout). Das Modell sollte
  in den Speicher seines Rechners passen: eines, das es nicht tut, antwortet mit wenigen Tokens pro Sekunde.
* **Ein Plugin je Funktion:** `functions` gibt einzelnen Funktionen ein eigenes Plugin (`translate`, `write`,
  `describe`, `focus`, `help`, `create`, `tools`, `channels`, `comments`, `review`), jedes Plugin mit eigenem Modell und
  eigenen
  Einstellungen: etwa ein Modell, das gut mit Werkzeugen umgeht, für `tools`, wo Merope Seiten liest und anlegt, das
  stärkste zur Hand für `review` und ein günstigeres für den Rest. Die Anfragen einer solchen Funktion gehen an ihr
  Plugin, die der übrigen an `plugin`. Jedes Plugin hat seine eigenen `concurrency` gleichzeitigen Anfragen, damit ein
  langes Gespräch mit Merope keine Übersetzung aufhält; eine Funktion, die dem Dienst Bilder zeigt (`describe`,
  `focus`), wird nur angeboten, wo ihr Plugin Bilder ansieht. Das Log nennt das Modell jeder Anfrage, der Dialog einer
  Site die Modelle aller Plugins.
* **Auf AWS:** `camus-ai-bedrock` erreicht Amazon Bedrock über seine Converse-API, die jedes Modell dort gleich
  anspricht (Amazon Nova, Claude von Anthropic, Llama von Meta, Mistral und was eine Region sonst anbietet), die
  Antworten des Hilfe-Assistenten gestreamt (ConverseStream). Es meldet sich an, wie AWS-Programme es tun, über die
  Standardkette des AWS SDK: die Rolle des Pods (IRSA oder EKS Pod Identity), der Task (ECS) oder der Instanz (EC2), ein
  Profil aus `~/.aws` (`AWS_PROFILE`) oder Schlüssel in der Umgebung. Da ein Plugin von der Umgebung des Servers nur
  `PATH`, `HOME`, den Proxy und die Zertifikate sieht, reicht `pass_env` ihm die Variablen von AWS weiter, darunter die
  Region (`AWS_REGION`); in seiner Sandbox liest es das Token der Rolle eines Pods oder ein Profil nur, wo
  `sandbox.read` sie nennt, und erreicht die Rolle einer Instanz oder eines Tasks nur, wo `sandbox.network` die Adresse
  nennt, von der sie kommt (siehe [*Das Netz*](PLUGINS.de.md#das-netz)). Es verlangt den Host von Bedrock in seiner
  Region (oder von `BEDROCK_ENDPOINT`) und, mit der Rolle eines Pods, den STS der Region als das Recht `network`:

  ```yaml
  plugins:
    bedrock:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]            # die Rolle des Pods, die Region: was das SDK aus der Umgebung liest
      rights: [network]              # bedrock-runtime und sts der Region, vorab gewährt
      sandbox: {read: [/var/run/secrets/eks.amazonaws.com/serviceaccount]}   # das Token der Rolle des Pods (IRSA)
      # sandbox: {network: ["169.254.169.254"]}   # auf EC2 stattdessen: die Rolle der Instanz, von ihrem Metadatendienst
      env:
        BEDROCK_MODEL: eu.amazon.nova-pro-v1:0   # eine Modell-ID oder ein Inferenzprofil, wie die Bedrock-Konsole sie nennt
        BEDROCK_VISION: "true"       # das Modell sieht Bilder an (oder BEDROCK_VISION_MODEL: ein anderes dafür)
        # BEDROCK_MAX_TOKENS: "4096" # wie lang eine Antwort sein darf
        # BEDROCK_SERVICE_TIER: flex # die Stufe, die die Anfragen bedient: default, priority, flex oder reserved
        # BEDROCK_ENDPOINT: https://…   # ein VPC-Endpunkt von bedrock-runtime
  ai:
    plugin: bedrock
    help: true
  ```

  Die Rolle braucht `bedrock:InvokeModel` und `bedrock:InvokeModelWithResponseStream` auf dem Modell (und seinem
  Inferenzprofil), das Konto den Zugang zum Modell in der Region. Die Converse-API hat keinen Modus für JSON beliebiger
  Form; eine Anfrage nach JSON sagt dem Modell deshalb in den Anweisungen, nur das Objekt zu schreiben, und ein
  Codeblock darum wird ebenso verstanden. Einen Fehler des Dienstes nennt das Plugin so, wie Bedrock ihn nennt
  (`AccessDeniedException: …`).

  `BEDROCK_SERVICE_TIER` fragt Bedrock bei jeder Anfrage nach einer Stufe (Service Tier): `priority` antwortet
  schneller zu einem höheren Preis, `flex` günstiger, aber nach den Anfragen der anderen Stufen, wenn Bedrock
  ausgelastet ist (die Redaktion wartet dann länger, auch beim Hilfe-Assistenten), `reserved` aus vorab reservierter
  Kapazität; ohne die Variable oder mit `default` antwortet die Standardstufe von Bedrock. Nicht jedes Modell hat jede
  Stufe (die Karte eines Modells im Bedrock-Handbuch sagt, welche): Eine Anfrage nach einer, die es nicht hat, weist
  Bedrock ab (`ValidationException: …`). Das Log nennt die Stufe, die jede Anfrage bedient hat (`tier`), und die Metrik
  der Tokens ebenso (`camus.ai.tier`), damit sich auseinanderhalten lässt, was die Tokens kosten. Da nicht jedes Modell
  jede Stufe hat, sind ein Modell in `flex` für die meisten Funktionen und eines ohne diese Stufe für Meropes Arbeit mit
  den Werkzeugen zwei Plugins desselben Programms, und `functions` schickt die Anfragen von `tools` an das zweite (siehe
  *Ein Plugin je Funktion* oben):

  ```yaml
  plugins:
    bedrock:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]
      env: {BEDROCK_MODEL: eu.amazon.nova-2-lite-v1:0, BEDROCK_VISION: "true", BEDROCK_SERVICE_TIER: flex}
    claude:
      exec: /camus-ai-bedrock
      pass_env: ["AWS_*"]
      env: {BEDROCK_MODEL: eu.anthropic.claude-haiku-5-5}
  ai:
    plugin: bedrock
    functions: {tools: claude}
  ```
* **Agenten:** Neben der Unterstützung im Editor arbeitet ein eigener Agent (in einem Editor, einem Chat oder einer
  Pipeline) über den MCP-Server des Redaktionsservers an den Sites, mit den Rechten eines Kontos: angemeldet mit einem
  API-Token oder aus einer Chat-App über OAuth verbunden. Er braucht keinen KI-Dienst von Camus (siehe [*Agenten
  (MCP)*](API.de.md#agenten-mcp)). Merope arbeitet mit denselben Werkzeugen, wo eine Site `tools` nennt (siehe oben).
* **API:** `POST /_camus/api/ai/pretranslate` `{"path", "only": "all" | "changed"}` (der Entwurf, mit `translated` und
  `untranslated`), `POST /_camus/api/ai/translate` `{"path", "text", "lang"}` (ein Text, geschrieben in der Sprache
  `lang`, in die Sprache der Seite) → `{"text"}`, `POST /_camus/api/ai/write`
  `{"path", "action", "field", "text", "page", "instructions"}` → `{"text"}`, `POST /_camus/api/ai/release-note`
  `{"sites", "paths", "with_files", "lang"}` (die Auswahl, wie das Veröffentlichen sie nimmt) → `{"text"}`,
  `POST /_camus/api/sites/{site}/ai/describe/{path}` `{"langs", "context", "history"}` (`history`: die bisherigen
  Vorschläge, `[{"descriptions", "instructions"}]`) → `{"descriptions"}`,
  `POST /_camus/api/sites/{site}/ai/focus/{path}` `{"lang"}` → `{"focus", "subject"}`, `POST /_camus/api/ai/help`
  `{"question", "history", "lang", "where", "scope", "steps", "decision"}` (`question`: höchstens 10.000 Zeichen, sonst
  413, von denen die Suche die ersten 1000 liest und das Modell die ersten 4000; `scope`: `editing` oder, für
  Administratoren, `operations`; `steps` und `decision` `{"id", "run"}`: was die Redakteurin über das wartende Werkzeug
  entschieden hat) → `application/x-ndjson` (`{"sources", "pages"}`, dann `{"delta"}` je Stück der Antwort, mit den
  Werkzeugen `{"step"}` für jedes, das lief, und `{"wait"}` für das wartende, dann `{"done"}` oder `{"error"}`); `ai` in
  `GET /_camus/api/me` (das Modell, die Modelle aller Plugins, ob es Bilder sieht, ob der Hilfe-Assistent an ist) und in
  jeder Site von `GET /_camus/api/sites` (wofür sie den Dienst jetzt nutzen kann).
