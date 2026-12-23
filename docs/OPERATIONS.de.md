# Camus betreiben

[English](OPERATIONS.md) · **Deutsch**

Wie Camus gebaut, ausgerollt und beobachtet wird: die Binaries und Images, ein Prozess oder Kubernetes mit dem
Helm-Chart, HTTPS, Objektspeicher, mehrere Live-Server, Aktiv/Passiv, und das Log, die Metriken und die Traces. Für
alle, die Camus betreiben; was es tut, sagt das [README](../README.de.md), wie man es einrichtet,
[SETUP.de.md](SETUP.de.md), wie es innen arbeitet, [CONCEPTS.de.md](CONCEPTS.de.md).

## Build

`go build ./cmd/camus` (Go 1.26.4 oder neuer). Abhängigkeiten: `goccy/go-yaml` (MIT; eine Kopie mit einer Änderung in
[third_party](../third_party/README.md)), `gen2brain/h265` (ein HEIC-Decoder in reinem Go, MIT), `gen2brain/webp` und
`gen2brain/avif` (MIT: libwebp sowie libavif mit aom, nach WebAssembly übersetzt und in reinem Go ausgeführt, AVIF über
`tetratelabs/wazero`, in einer Kopie mit einer Änderung in [third_party](../third_party/README.md), die den Speicher des
Moduls außerhalb des Heaps von Go hält; kein cgo; die Lizenzen der Bibliotheken stehen in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)), `golang.org/x/image` (WebP-Decoder, BSD), `esimov/pigo` (eine
Gesichtserkennung in reinem Go, für den vorgeschlagenen Fokuspunkt, mit der Gesichtskaskade von pico; MIT) und
`golang.org/x/crypto` (argon2id für Passwörter, BSD), für die Speicher in S3, Azure und Google Cloud Storage
(siehe *Objektspeicher (S3, Azure Blob Storage, Google Cloud Storage)*) das AWS SDK für Go v2 mit `aws/smithy-go`
(Apache 2.0), das Azure SDK für Go mit der Microsoft Authentication Library (MIT) und für die Zugangsdaten von Google
`golang.org/x/oauth2` (BSD) mit `cloud.google.com/go/compute/metadata` (Apache 2.0). Die mitgelieferten Plugins sind
eigene Programme: `go build ./cmd/camus-ai-openai`, `go build ./cmd/camus-ai-bedrock`, das zusätzlich den Bedrock-Client
des AWS SDK mitnimmt (`service/bedrockruntime`), und `go build ./cmd/camus-cloudflare` und
`go build ./cmd/camus-jobwall` (nur die Standardbibliothek) sowie `go build ./cmd/camus-channel` (mit `goccy/go-yaml`,
wie der Server). Wo libwebp und libavif (1.1 oder neuer) als Shared Library installiert sind, nehmen die Encoder diese:
AVIF etwa zehnmal so schnell, WebP etwa viermal (ein Foto, 1280 px breit: AVIF in 0,15 s statt 1,5 s, WebP in 0,1 s
statt 0,45 s). Sie suchen `libwebp.so`, `libwebpdemux.so` und `libavif.so`, die Namen, die die `-dev`-Pakete mitbringen,
und das Log sagt beim Start, welche sie nehmen (`image encoders`). Ein solches Binary braucht den dynamischen Lader der
C-Bibliothek (glibc); `-tags nodynamic` nimmt immer die eingebauten Encoder, und das Binary ist statisch. Das Dockerfile
baut vier Images: das voreingestellte auf `distroless/static`, mit den eingebauten Encodern; mit
`docker build --target native .` eines auf Debian 13 mit libwebp und libavif des Systems (186 MB statt 60 MB, und mehr
Pakete, die aktuell zu halten sind); mit `docker build --target platform .` dieses für die Plattformen, die ein Volume
als das von root einhängen (siehe *Plattformen*); und mit `docker build --target demo .` das voreingestellte mit den
Demo-Sites und [deploy/demo/camus.yaml](../deploy/demo/camus.yaml) (siehe
[*Ausprobieren*](../README.de.md#ausprobieren)). `go.mod` nennt `toolchain go1.26.12`: ein älteres lokales Go lädt
dieses Release selbst nach (`GOTOOLCHAIN=auto`, die Voreinstellung), damit Builds die Sicherheitskorrekturen der
Standardbibliothek bekommen. Bekannte Schwachstellen prüft `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.

### Versionen

Camus zählt seine Releases mit semantischen Versionen, ab 0.1.0. Die Version steht im Code, `Release` in
[internal/buildinfo](../internal/buildinfo/buildinfo.go): Ein Release setzt sie dort und in
[Chart.yaml](../deploy/helm/camus/Chart.yaml) des Helm-Charts (`version` und `appVersion`), schreibt, was es ändert,
unter `## <Version>` in [CHANGELOG.de.md](../CHANGELOG.de.md) und dessen englische Fassung und taggt seinen Commit mit
`v<Version>`, was die Images und das Chart veröffentlicht (siehe *Images*); die Commits danach sagen dieselbe bis zum
nächsten. So kennt jeder Build sie, auch einer aus einem flachen Klon oder einer, der Camus als Verzeichnis eines
anderen Moduls baut. Erweiterungen und Themes nennen daran die Versionen von Camus, mit denen sie laufen (`camus` in
ihrem Manifest, siehe [*Pakete*](CONCEPTS.de.md#pakete)), und die Anfragen an einen Katalog nennen sie
(`User-Agent: Camus/0.1.0`). Das Paket für Plugins in `plugin/` ist ein Modul für sich: Ein Release gibt demselben
Commit auch das Tag `plugin/v<Version>`, und `go.mod` verlangt diese Version davon (gebaut wird Camus mit `plugin/`, wie
es ist, über ein `replace`).

### Images

Ein Versions-Tag veröffentlicht sie, über [.github/workflows/images.yml](../.github/workflows/images.yml), sobald die
Tests bestanden sind, in die Registry von GitHub: `ghcr.io/camus-cms/camus` (das voreingestellte Image, das auf Debian
mit `-native` hinter der Version und das für die Plattformen mit `-platform`), `ghcr.io/camus-cms/camus-demo` (siehe
[*Ausprobieren*](../README.de.md#ausprobieren)), `ghcr.io/camus-cms/camus-content` (die Inhalte, mit denen eine neue
Installation des Helm-Charts beginnt, siehe *Helm-Chart*), jedes als `0.2.0`, `0.2` und `latest`, und das Helm-Chart als
`oci://ghcr.io/camus-cms/charts/camus`. Jedes Image ist für linux/amd64 und linux/arm64 (Go baut für die andere
Plattform, ohne sie zu emulieren) und trägt eine SBOM dessen, was darin ist, und die Herkunft seines Builds, wie
BuildKit sie bezeugt (`docker buildx imagetools inspect --format '{{json .SBOM}}' ghcr.io/camus-cms/camus:0.2.0`). Der
Workflow weist ein Tag zurück, das nicht die Version aus `internal/buildinfo` und aus `Chart.yaml` ist oder zu dem das
Änderungsprotokoll keinen Abschnitt hat. Sobald die Images und das Chart da sind, legt er das Release auf GitHub an, mit
dem Abschnitt aus `CHANGELOG.md` als Text, dessen Links zu den Dateien des Tags führen.

## Deployment (Skizze)

* **live**: n Replicas, so viele, wie die Last verlangt (siehe *So viele Live-Server, wie die Last verlangt*),
  `publish.dir` per RWX-Volume (NFS) read-only gemountet oder in einem Bucket (siehe unten), `/-/readyz` als Probe.
  Mit `base_url` muss der Ingress oder das CDN davor den Host des Besuchers weitergeben (siehe
  [*Suchmaschinen*](SITES.de.md#suchmaschinen)).
* **editorial**: **eine Replica, die arbeitet**: eine einzige oder mehrere, von denen eine arbeitet und die anderen
  bereitstehen (siehe *Active/Passive*), Content-Mounts + `publish.dir` beschreibbar, nur intern bzw. hinter Login
  erreichbar. Der Site-Store (`/site-store`) ist ein Mount wie die Inhalte: ein Volume oder eine ConfigMap, die ein
  Operator füllt (dann lassen sich die Sites in der Oberfläche nicht ändern). Ebenso die Bibliothek (`/library`, siehe
  [*Die Bibliothek*](CONCEPTS.de.md#die-bibliothek)), nur im Redaktionsserver; `/library/media` kann ein eigenes Volume
  für große Dateien bekommen. Bei eingebauter Anmeldung gehört `authz.local.dir` (`users.json`, `sessions.json`,
  `secret.key`) auf ein **persistentes Volume** (das Image bringt `/data` als Volume mit; `dir: /data/auth`) oder in
  einen Bucket (`dir: s3://bucket/editorial/auth`, siehe unten): ohne es sind Konten und Sitzungen nach einem Neustart
  weg und die Einrichtung beginnt von vorn. Die Entwürfe des direkten Bearbeitens (`drafts.dir`) können in einem
  `emptyDir` liegen, offene Entwürfe gehen dann aber mit dem Pod verloren; ein Volume behält sie. Dasselbe gilt für die
  Benutzereinstellungen (`user_settings.dir`, z. B. `/data/user-settings`): in einem `emptyDir` steht nach einem
  Neustart bei allen wieder die Systemeinstellung. Auch das Journal (`journal.dir`, z. B. `/data/journal`) gehört auf
  ein Volume: in einem `emptyDir` sind die Autoren noch nicht live gegangener Änderungen nach einem Neustart unbekannt
  (sie gelten als außerhalb von Camus geändert). Ebenso die Aufgaben (`tasks.dir`, z. B. `/data/tasks`): in einem
  `emptyDir` sind sie nach einem Neustart weg, und die Vorschau-Links (`preview_links.dir`, z. B. `/data/preview-links`)
  gehen nicht mehr. Die Workspaces (`workspaces.dir`) halten, was noch nicht veröffentlicht ist, und der Papierkorb
  (`trash.dir`, z. B. `/data/trash`), was gelöscht wurde. Auch die E-Mails des Redaktionsservers, die auf den Versand
  warten (`mail.queue.dir`, z. B. `/data/mail-queue`), sind mit einem `emptyDir` weg. Diese acht, die Konten und die
  Mounts des Arbeitsstands können statt auf einem Volume in einem Bucket liegen (siehe unten). Mehrere Replicas, die
  gleichzeitig arbeiten, sind **nicht möglich** (siehe „Active/Passive“ unten): sie schrieben ohne Sperre zwischen sich
  in denselben Arbeitsstand und Release-Store. Fällt er aus, betrifft das nur Redakteure: die Live-Seite läuft
  unabhängig weiter.
* **audit**: bei Bedarf, `publish.dir` read-only.
* **Ein Proxy vor dem Redaktionsserver** lässt einer Veröffentlichung ihre Zeit: Die Antwort kommt, wenn der Release
  gemacht ist, bei einer großen Site oder auf langsamem Speicher nach Minuten, und Camus gibt ihr 15 Minuten über
  `publish.wait` hinaus. ingress-nginx wartet von sich aus 60 Sekunden auf eine Antwort
  (`nginx.ingress.kubernetes.io/proxy-read-timeout`, den das Helm-Chart und `deploy/k8s/ingress.yaml` auf 960 setzen),
  der Load Balancer von AWS ebenso lange (sein Idle Timeout), Cloud Run 5 Minuten (`--timeout`, den
  `deploy/cloudrun/cloudrun.sh` auf 960 Sekunden setzt). Abgeschnitten wird der Release trotzdem gemacht, aber die
  Redaktion sieht einen Fehler.
* **Eine kleine Installation** (ein Verein, ein Club) oder ein Test: der Live-Server neben dem Redaktionsserver, in
  einem Prozess (siehe *Ein Prozess*); auf EC2 richtet ihn das Image aus *Ein Image für AWS* ein.

### Ein Prozess

Ein Redaktionsserver mit `live.listen` betreibt einen Live-Server neben sich, im selben Prozess, unter einer eigenen
Adresse: ein Programm, ein Container, eine systemd-Unit.

```yaml
mode: editorial
listen: "127.0.0.1:8080"   # der Redaktionsserver: UI, API, die Vorschau
live:
  listen: ":8081"           # und die Live-Sites, wie Besucher sie sehen
```

* **Zwei Server:** Der Live-Server ist der des Modus `live`, aus derselben Konfiguration gelesen: keine UI, keine
  Admin-API, niemand des Redaktionsservers angemeldet, auch nicht dessen Entwicklungsnutzer; Besucherkonten, Suche,
  Statistik und geschützte Seiten wie auf jedem Live-Server. Er startet nach dem Redaktionsserver, schaut im
  Release-Store, den der Redaktionsserver schreibt, nach einem neuen Release, wenn Anfragen kommen (höchstens einmal in
  `live.poll_interval`, siehe *Live-Server erfahren von jedem Release*), und hört keine Benachrichtigungen
  (`live.notify.listen`). Jeder hat seine Probe (`/_camus/readyz` der Redaktionsserver, `/-/readyz` der Live-Server),
  und jede Zeile des Logs nennt ihren Server (`server=editorial` oder `server=live`).
* **Davor:** Der Proxy führt die Hosts der Sites auf den Live-Port und die Adresse des Redaktionsservers auf dessen
  eigenen Port (mit `editorial.own_host: true`), wie bei zwei Programmen.
* **Oder eine Adresse für beide,** wo nichts davor steht: `live.listen` ist die Adresse von `listen` selbst (`":443"`
  für beide, gleich geschrieben). Mit `editorial.own_host: true` geht eine Anfrage für den Host von `editorial.url` an
  den Redaktionsserver, jede andere an den Live-Server, auch eine für eine Adresse oder ganz ohne Host; mit `tls.acme`
  und `tls.redirect_listen: ":80"` ist das eine Maschine, der die Ports 443 und 80 genügen (siehe *Ein Image für AWS*).
* **Oder eine Adresse, nach dem Pfad geteilt:** Ohne `editorial.own_host` geht, was unter `/_camus/` liegt, auf jedem
  Host an den Redaktionsserver, jeder andere Pfad an den Live-Server, der dort nichts hat (seine Funktionen für Besucher
  liegen unter `/-/`, siehe [SETUP.de.md](SETUP.de.md#sites)). Dann genügen ein Name und ein Port, wie auf einer
  Plattform, die einer App nicht mehr gibt: Die Redaktionsoberfläche liegt unter `/_camus/`, und eine Seite öffnet sich
  in ihrer Vorschau, `/_camus/preview/<site>/…`, da ihr eigener Pfad der der Live-Site ist. Die Anmeldung der Redaktion
  liegt dann auf der Adresse der Sites: Sobald es einen Namen dafür gibt, bekommt der Redaktionsserver einen eigenen
  Host.
* **Was man aufgibt:** Die Live-Sites skalieren nicht in die Breite und halten mit dem Redaktionsserver an (zwei
  Programme halten sie am Laufen); der Prozess ist aus dem Internet erreichbar, über den Live-Port; und er braucht etwa
  den Speicher beider (`cache.max_size` gilt für jeden). Mit mehreren Replikas (`editorial.leader`) hat jede ihren
  Live-Server neben sich, der ausliefert, ob sie arbeitet oder bereitsteht.
* **Eine Konfiguration für jeden Modus:** Live- und Audit-Server übergehen `live.listen` und `plugins`. `-live-listen`
  und `CAMUS_LIVE_LISTEN` ersetzen es, wie `-listen` und `CAMUS_LISTEN` `listen` ersetzen: ein zweiter Redaktionsserver
  mit der Beispielkonfiguration braucht beide (`-listen 127.0.0.1:8090 -live-listen 127.0.0.1:8190`).

### Ein Image ohne Konfiguration

Das Image `ghcr.io/camus-cms/camus` startet ohne eigene Konfiguration: Es hat eine unter `/etc/camus/camus.yaml`
([deploy/container/camus.yaml](../deploy/container/camus.yaml)), für eine Plattform, die einen Container ausführt und
ihm einen Namen und einen Port gibt, und um eine eigene Site auszuprobieren.

```sh
docker run -p 8080:8080 -v camus:/data ghcr.io/camus-cms/camus
```

Mit Docker Compose, und so mit den Werkzeugen, die eine Compose-Datei ausführen (Coolify, Dokploy, Portainer, Easypanel
und andere), tut [deploy/compose/compose.yaml](../deploy/compose/compose.yaml) dasselbe, mit einem eigenen Volume und
dem ersten Administrator aus der Umgebung, wo er dort steht.

* **Ein Prozess, ein Port:** der Redaktionsserver und der Live-Server daneben auf Port 8080, den der Pfad teilt (siehe
  *Ein Prozess*): die Redaktionsoberfläche unter `/_camus/`, die Sites auf jedem anderen Pfad. Bis eine Site
  veröffentlicht ist, führt die Wurzel zur Redaktionsoberfläche, so kommt, wer die Adresse einer neuen Installation
  öffnet, zu ihrer Einrichtung.
* **Alles unter `/data`:** der Inhalt, die Releases, die Konten und was Camus sonst schreibt (`storage: /data`,
  siehe *Alles an einem Ort*); auf einem Volume behalten, sonst geht es mit dem Container. `CAMUS_STORAGE` legt es
  stattdessen in einen Bucket (siehe *Auf null skaliert*). Beim ersten Start kommen die Themes und die Erweiterungen des
  Images in den leeren Arbeitsstand (`seed: /usr/share/camus`); danach gehören sie den Administratoren.
* **Der erste Administrator:** Das Log nennt die Adresse der Einrichtung mit ihrem Schlüssel (`/_camus/setup?token=…`,
  siehe *Erster Start* in [SETUP.de.md](SETUP.de.md#erster-start)); auf einer Plattform, deren Log niemand liest, legen
  ihn stattdessen `CAMUS_ADMIN_USER` und `CAMUS_ADMIN_PASSWORD` an (das Passwort die Plattform erfinden lassen und nach
  der ersten Anmeldung ändern). Die erste Site, die ein Administrator anlegt, ist die Standard-Site: Sie antwortet auf
  jede Adresse, auch auf die, die die Plattform vergeben hat.
* **Hinter der Plattform:** Sie beendet TLS und sagt in `X-Forwarded-…`, welche Adresse der Browser benutzt hat; die
  Konfiguration glaubt den Proxys der privaten Bereiche (`trusted_proxies`), wie die der Plattformen und von Docker es
  sind, und denen der link-lokalen, aus denen Cloud Run sendet, und keinem Client aus dem Internet.
* **Ein Weckruf von außen,** wo `CAMUS_WAKE_TOKEN` gesetzt ist (siehe *Auf null skaliert*); ohne die Variable kann ihn
  nichts wecken.
* **Was sie weglässt:** E-Mails (kein `mail`, also auch keine Besucherkonten und Abonnements), einen eigenen Host für
  den Redaktionsserver und mehrere Live-Server. Dafür eine eigene Konfiguration unter `/etc/camus/camus.yaml` einhängen
  (das Beispiel in [configs/camus.yaml](../configs/camus.yaml) nennt jede Einstellung), von dieser ausgehend.

### Alles an einem Ort

`storage` nennt einen Ort für alles, was Camus schreibt, ein Verzeichnis oder einen Bucket (`s3://bucket/prefix`,
`azblob://container/prefix`, `gs://bucket/prefix`, siehe *Objektspeicher*); `CAMUS_STORAGE` ersetzt ihn, damit eine
Plattform ihn ohne eigene Konfiguration setzt. Jeder Speicher, dessen Ort die Konfiguration auslässt, liegt darunter, in
einem eigenen Ordner:

```yaml
storage: s3://camus-example/site   # oder ein Verzeichnis: /data
```

| Unter `storage` | Was dort liegt |
|---|---|
| `content/sites`, `content/site-store`, `content/library`, `content/themes`, `content/extensions`, `content/languages` | der Arbeitsstand, wo die Konfiguration keine `mounts` nennt |
| `content/drafts`, `user-settings`, `journal`, `tasks`, `workspaces`, `preview-links`, `trash`, `mail-queue`, `plugin-data` | die Speicher des Redaktionsservers |
| `releases` | der Release-Store (`publish.dir`) |
| `auth` | die Konten der eingebauten Anmeldung (`authz.local.dir`) |
| `analytics`, `search-statistics` | die Statistiken der Besuche und der Suche, außer `analytics.enabled` oder `search.statistics.enabled` ist `false` |
| `leader` | in einem Bucket: der Lease, der entscheidet, welcher Redaktionsserver arbeitet (siehe *Auf null skaliert*) |

* **Was die Konfiguration nennt, gilt:** Ein Speicher mit eigenem Ort bleibt dort, etwa die Releases auf einem eigenen
  Volume, und ebenso die `mounts`.
* **Nicht die Konten der Besucher:** Sie brauchen E-Mail und die Adresse einer Site, also eine Konfiguration, die
  `visitors.dir` selbst nennt.
* **Live-Server** mit demselben `storage` finden die Releases, führen ihre Statistiken und lesen die Konten dort, wo der
  Redaktionsserver es tut.
* **Das Image** hat `storage: /data` (siehe *Ein Image ohne Konfiguration*); seine Ordner sind die, die es vorher hatte.
* **Das Beispiel für die Entwicklung** ([configs/camus.yaml](../configs/camus.yaml)) hat `storage: ./data` und nimmt den
  Arbeitsbaum mit seinen `mounts` aus den Ordnern des Repositorys; seine Entwürfe liegen in `data/content/drafts`.

### Plattformen

Render, Fly.io und Railway hängen ein Volume als das von root ein, wo Camus, das als Nutzer nonroot (65532) läuft, nicht
schreiben könnte. Ihr Image ist das auf Debian mit `-platform` nach der Version
(`ghcr.io/camus-cms/camus:latest-platform`): Es startet als root, und sein Script
([deploy/container/entrypoint.sh](../deploy/container/entrypoint.sh)) gibt bei jedem Start alles in `/data`, was jemand
anderem gehört, an nonroot und startet Camus dann als nonroot mit `setpriv`, ohne Gruppen und Capabilities; Camus selbst
läuft nie als root. Ein Befehl in einer Shell der Plattform geht ebenfalls durch das Script
(`/camus-entrypoint user list`): Einer, der `/camus` als root ausführt, hinterlässt Dateien, die der Server bis zu
seinem nächsten Start nicht lesen kann.

Die Dateien für die Plattformen nehmen dieses Image, ein Volume für `/data`, die Bereitschaft des Redaktionsservers als
Prüfung (`/_camus/readyz`) und den ersten Administrator aus der Umgebung (siehe *Ein Image ohne Konfiguration*):

* **Render:** [deploy/render/render.yaml](../deploy/render/render.yaml) ist ein Blueprint: *New → Blueprint* im
  Dashboard, das Repository und die Datei als Pfad des Blueprints. Eine Disk braucht einen bezahlten Instanztyp und hält
  den Dienst bei einer Instanz. Das Passwort des ersten Administrators erfindet Render; es steht in der Umgebung des
  Dienstes.
* **Fly.io:** [deploy/fly/fly.toml](../deploy/fly/fly.toml), angehalten, solange niemand kommt (siehe *Fly.io* unten):
  `deploy/fly/fly.sh deploy <app> <region>` richtet es ein, von Hand die Befehle oben in der Datei. Nur eine Maschine:
  Jede hätte ein eigenes Volume und so ein eigenes Camus.
* **Railway:** Eine Vorlage (Template) entsteht im Dashboard von Railway, nicht aus einer Datei (und seine
  Konfiguration als Code liest Railway ab 2027 nicht mehr): ein Dienst aus dem Image
  `ghcr.io/camus-cms/camus:latest-platform` mit einem Volume unter `/data`, dem Healthcheck-Pfad `/_camus/readyz`, den
  Variablen `CAMUS_ADMIN_USER` (`admin`) und `CAMUS_ADMIN_PASSWORD` (`${{secret(32)}}`) und einer öffentlichen Domain
  auf Port 8080. `RAILWAY_RUN_UID` ist nicht nötig: Das Image startet als root.
* **DigitalOcean:** App Platform behält keine Dateien: Sie hat keine Disk, und alles unter `/data` ginge mit jedem
  Deploy. Ein Droplet mit Docker führt die Compose-Datei aus (siehe *Ein Image ohne Konfiguration*), mit einem Proxy
  davor, der TLS beendet (Caddy, Traefik, nginx).

### Auf null skaliert

Eine Plattform, die einen Container startet, wenn Anfragen kommen, und ihn anhält, wenn keine kommen (Cloud Run, Azure
Container Apps, Fly.io mit `auto_stop_machines`), kostet fast nichts, solange niemand hinschaut. Camus bringt mit, was
das braucht, und die Dateien, die es einrichten: Skripte für Cloud Run und Fly.io, einen Knopf für Azure Container Apps
(siehe unten).

* **Alles in einem Bucket:** Ein angehaltener Container behält keine Dateien, also legt `CAMUS_STORAGE` alles in einen
  Bucket (siehe *Alles an einem Ort*); das Image braucht keine eigene Konfiguration. Wo eine Maschine ihr Volume behält,
  während sie angehalten ist (Fly.io), darf `/data` dort bleiben.
* **Im Leerlauf fragt er nichts:** Ein Live-Server schaut nur nach einem neuen Release und nach den Versionen, die seine
  Kataloge abgeschaltet haben, wenn Anfragen kommen, höchstens einmal in `live.poll_interval`; ohne Anfragen fragt er
  den Bucket nichts, und seine Statistiken räumen alte Tage einmal in der Stunde aus. Eine Anfrage nach einer Ruhe von
  zweimal `live.poll_interval` (höchstens einer Minute) wartet auf das Nachschauen, das sie beginnt, höchstens 3
  Sekunden: Sie bekommt kein Release, das älter ist als das, was zwei Intervalle vorher live war, und ein Server, der
  nach einer Pause aufwacht, liefert aus, was jetzt live ist. Lokal gemessen ist ein Live-Server 70 ms nach seinem Start
  bereit, mit 36 MB.
* **Ein Weckruf von außen:** Was zu einer Zeit fällig ist, läuft nur in einem Redaktionsserver, der läuft: die Releases
  und die Rücknahmen, die für eine Zeit gesetzt sind, die Fristen der Freigaben, die E-Mails und die Zusammenfassungen,
  die Zeitpläne der Plugins. `POST /_camus/wake` mit dem Token von `editorial.wake` weckt ihn: Jede Schleife, die auf
  eine Zeit wartet, macht eine Runde, und die Antwort sagt, sobald sie es taten, wann die nächste fällig ist.

  ```yaml
  editorial:
    wake:
      token_env: CAMUS_WAKE_TOKEN   # oder token_file; ohne das Token kann ihn nichts wecken
  ```

  ```sh
  curl -X POST -H "Authorization: Bearer $CAMUS_WAKE_TOKEN" https://www.example.org/_camus/wake
  # {"next":"2026-12-11T06:00:00Z","done":true,"loops":[{"loop":"scheduled releases","next":"2026-12-11T06:00:00Z"},…]}
  ```

  Ein Timer der Plattform ruft ihn auf: Cloud Scheduler selbst, ein Job von Container Apps oder eine Maschine von Fly.io
  mit Zeitplan mit `camus wake <adresse>` im Image, das kein curl hat (das Token aus `CAMUS_WAKE_TOKEN`). Ein Release,
  das für eine Zeit gesetzt ist, wird bei einem Weckruf am Tag davor vorbereitet, und die Live-Server schalten es zu
  seiner Zeit selbst live, bei der ersten Anfrage danach (siehe [*Zeitgesteuertes
  Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen)); was daraus folgt, etwa die E-Mails an die
  Abonnenten, kommt mit dem nächsten Weckruf. Wo ein Programm die Aktivierungen siegelt, geht es erst beim ersten
  Weckruf nach seiner Zeit live. Wie oft, hängt davon ab, was ein Weckruf kostet: wo die Plattform nur die Anfragen
  berechnet (Cloud Run), alle 5 Minuten; wo jeder Weckruf den Container Minuten lang hält (Container Apps 5, Fly.io
  einige), einmal in der Stunde. Ein Weckruf dauert höchstens 2 Minuten.
* **Ein Redaktionsserver zur Zeit:** Bei einem Deploy startet die Plattform einen neuen Container, während der alte noch
  läuft, und schickt die Anfragen an den neuen. Mit `storage` in einem Bucket entscheidet ein Lease dort, welcher
  arbeitet (`<storage>/leader`; `editorial.leader.lease: s3://…` nennt einen anderen Ort), wie es der Lease von
  Kubernetes tut (siehe *Active/Passive*). Der Container, den die Anfragen erreichen, hält sie fest, höchstens 90
  Sekunden, und trägt sich im Lease als der ein, der wartet; der, der arbeitet, gibt den Lease weiter, sobald er 15
  Sekunden keine Anfrage hatte, beendet seine Arbeit im Hintergrund und endet. Ein Container, den die Plattform anhält,
  gibt seinen Lease ebenso weiter; einer, der abgeschossen wird, lässt ihn ablaufen, 45 Sekunden nach der letzten
  Erneuerung. Die Zeiten sind länger als in Kubernetes, denn jedes Nachschauen ist eine Anfrage, die der Bucket
  berechnet: ein Lesen alle 10 Sekunden für jeden Container, der läuft, und ein Schreiben für den, der arbeitet (alle 2
  Minuten, während er ruht, siehe unten).
* **Ruhen:** Der Leader, der eine Minute keine Anfrage hatte, ruht (ein Weckruf zählt nicht: Er kommt, wenn niemand
  arbeitet). Er liest den Lease weiter alle 10 Sekunden und gibt ihn so weiter, sobald ein anderer Container auf ihn
  wartet, schreibt ihn aber nur alle 2 Minuten, als ruhend markiert, denn ein Bucket berechnet ein Schreiben zehnmal so
  hoch wie ein Lesen. Ein Container, der auf den ruhenden Lease eines abgeschossenen wartet, übernimmt ihn 6 Minuten
  nach der letzten Erneuerung, nicht nach 45 Sekunden. Die erste Anfrage beendet das Ruhen.
* **Nach einer Pause geweckt:** Eine Plattform, die einem Container nur Rechenzeit gibt, solange Anfragen kommen (Cloud
  Run in der Voreinstellung), hält auch die Erneuerungen an. Der Leader erneuert seinen Lease, wenn er aufwacht, solange
  niemand ihn inzwischen genommen hat, und die Anfragen warten darauf, statt eine 503 zu bekommen.
* **Ein Container für beide Server:** Im Image teilen sich Redaktionsserver und Live-Server den Port, und jeder
  Container liefert die Live-Sites aus, ob sein Redaktionsserver arbeitet oder bereitsteht. Einen solchen Dienst auf
  einen Container zur Zeit begrenzen (`--max-instances 1` bei Cloud Run): Eine Anfrage an den Redaktionsserver, die
  einen zweiten erreicht, wartet auf den Lease. Wo die Sites mehr brauchen, skaliert ein Dienst nur aus Live-Servern
  (`CAMUS_MODE=live`, dasselbe `CAMUS_STORAGE`) für sich.

#### Cloud Run

[Cloud Shell](https://shell.cloud.google.com/) öffnen, ein Terminal von Google Cloud im Browser, das schon angemeldet
ist und gcloud und Git hat, oder eine eigene Shell mit beiden (`gcloud auth login`), und ausführen:

```sh
git clone https://github.com/camus-cms/camus.git
cd camus
deploy/cloudrun/cloudrun.sh deploy
```

[deploy/cloudrun/cloudrun.sh](../deploy/cloudrun/cloudrun.sh) fragt nach dem Projekt, das ein Rechnungskonto braucht,
und nach der Region und legt in einigen Minuten an:

* **einen Bucket** `gs://<projekt>-camus` für alles (`CAMUS_STORAGE`), in der Region des Dienstes, nie öffentlich;
* **ein Dienstkonto** `camus-run`, das die Objekte des Buckets lesen und schreiben darf und sonst nichts;
* **das Image** aus dem Dockerfile, gebaut von Cloud Build mit BuildKit, das das Dockerfile braucht
  ([deploy/cloudrun/cloudbuild.yaml](../deploy/cloudrun/cloudbuild.yaml); `gcloud run deploy --source` baut ohne), im
  Repository `cloud-run-source-deploy` von Artifact Registry;
* **den Dienst** `camus`: ein Container zur Zeit, 1 GiB, offen für alle, der erste Administrator `admin` mit einem
  Passwort, das für ihn erfunden wird;
* **einen Job** `camus-wake` von Cloud Scheduler, der den Dienst alle 5 Minuten weckt, mit einem eigenen Token
  (`CAMUS_WAKE_TOKEN`).

Am Ende nennt es die Adresse und das Passwort; die Redaktionsoberfläche liegt unter `/_camus/`.

* **Das Projekt und die Region:** Das Skript listet die Projekte des Kontos und die Regionen von Cloud Run und fragt
  nach beiden, mit der Nummer oder dem Namen als Antwort. Enter nimmt, was es anbietet: das Projekt, auf das gcloud
  eingestellt ist, und die Region, in der der Dienst schon liegt oder auf die gcloud eingestellt ist (`run/region`).
  Sind `GOOGLE_CLOUD_PROJECT` und `GOOGLE_CLOUD_REGION` beide gesetzt, fragt es nichts, wie eine Pipeline es braucht.
* **Was zu Cloud Build geht:** nur die Dateien, die Git kennt, so wie sie im Checkout liegen, noch nicht committete
  Änderungen eingeschlossen. Eine Datei, die Git nicht kennt, etwa eine eigene Konfiguration mit Schlüsseln darin,
  bleibt auf dem Rechner, ebenso, was Git ignoriert. Außerhalb eines Checkouts von Git lädt das Skript nichts hoch.
* **Noch einmal:** Das Skript deployt das Image des Checkouts und behält die Einstellungen und die Variablen des
  Dienstes. Nach einem ersten Deploy, der gescheitert ist, legt es den Dienst wie einen neuen an, mit einem neuen
  Passwort, das es am Ende nennt.
* **Was es kostet:** Cloud Run berechnet einen Container nur, solange er Anfragen beantwortet (nur dann hat er CPU, die
  Voreinstellung), die Weckrufe eingeschlossen; Cloud Storage berechnet, was im Bucket liegt, und die Anfragen daran,
  Cloud Scheduler den Job. Ihre kostenlosen Kontingente decken vieles einer kleinen Site; den Rest sagen ihre
  Preislisten.
* **Die erste Anfrage nach einer Ruhe** startet den Container und wartet auf ihn: Der Redaktionsserver listet zuerst den
  Arbeitsstand im Bucket (`--cpu-boost` gibt dem Start mehr CPU). Zwischen den Anfragen bekommt der Container keine CPU;
  der Leader erneuert seinen Lease, wenn die nächste kommt (siehe oben).
* **Die Adresse** ist `https://<dienst>-….run.app`; die erste Site, die ein Administrator anlegt, ist die Standard-Site
  und antwortet dort. Eine eigene Domain geht über ein Domain-Mapping von Cloud Run, das die Proxys von Cloud Run
  behält; ein Load Balancer davor sendet von eigenen öffentlichen Adressen, denen das Image nicht glaubt: Eine eigene
  Konfiguration nennt sie (`trusted_proxies`).
* **Das Passwort** bleibt in den Variablen des Dienstes, legt den ersten Administrator aber nur beim ersten Start an:
  nach der Anmeldung ändern. Wie das Image verschickt der Dienst keine E-Mails; eine eigene Konfiguration fügt `mail`
  hinzu (siehe *Ein Image ohne Konfiguration*).
* **Alles wieder löschen:** zuerst den Job und den Dienst, damit nichts mehr in den Bucket schreibt, dann den Bucket mit
  allen Inhalten und Konten, die Images und das Dienstkonto:

  ```sh
  gcloud config set project mein-projekt
  gcloud scheduler jobs delete camus-wake --location europe-west1
  gcloud run services delete camus --region europe-west1
  gcloud storage rm -r gs://mein-projekt-camus
  gcloud artifacts docker images delete europe-west1-docker.pkg.dev/mein-projekt/cloud-run-source-deploy/camus
  gcloud iam service-accounts delete camus-run@mein-projekt.iam.gserviceaccount.com
  ```

  In einer Region ohne Cloud Scheduler liegt der Job in `us-central1`. Die hochgeladenen Quellen bleiben im Bucket von
  Cloud Build, `gs://mein-projekt_cloudbuild`, den auch andere Builds des Projekts benutzen.

#### Azure Container Apps

[![Deploy to Azure][azure-button]][azure-deploy]

[azure-button]: https://aka.ms/deploytoazurebutton
[azure-deploy]: https://portal.azure.com/#create/Microsoft.Template/uri/https%3A%2F%2Fraw.githubusercontent.com%2Fcamus-cms%2Fcamus%2Fmain%2Fdeploy%2Fazure%2Fazuredeploy.json

Der Knopf öffnet [deploy/azure/azuredeploy.json](../deploy/azure/azuredeploy.json) im Portal, eine Vorlage, die nach der
Ressourcengruppe, der Region und dem Passwort des ersten Administrators (`admin`) fragt und Folgendes anlegt:

* **ein Speicherkonto** mit einem Container `camus` für alles (`CAMUS_STORAGE=azblob://camus@<konto>`), nie öffentlich;
* **die Container App** aus dem Image `ghcr.io/camus-cms/camus`, ohne Replikat, solange niemand kommt, und mit höchstens
  einem, 0,5 vCPU und 1 GiB, und mit einer eigenen Identität, die die Blobs des Kontos nutzen darf (Storage Blob Data
  Contributor) und sonst nichts, sodass kein Schlüssel des Kontos in ihr liegt;
* **einen Job** `<name>-wake`, der einmal in der Stunde `camus wake` an der Adresse der App ausführt (`wakeSchedule`,
  Cron in UTC), mit einem Token, das die Vorlage für beide erfindet.

Das Deployment nennt die Adresse der App und die der Redaktionsoberfläche als seine Ausgaben. Mit der Azure CLI, aus
einem Checkout:

```sh
az group create --name camus --location westeurope
az deployment group create --resource-group camus --template-file deploy/azure/azuredeploy.json \
  --parameters adminPassword='ein langer eigener Satz'
```

* **Noch einmal:** Ein weiteres Deployment der Vorlage behält den Speicher und die Identität und erfindet ein neues
  Token für die App und den Job zugleich. `image=` nennt ein anderes Image; es muss öffentlich sein, denn die Vorlage
  gibt der App keine Zugangsdaten für eine Registry.
* **Was es kostet:** Container Apps berechnet ein Replikat für jede Sekunde, die es läuft, auch nach seiner letzten
  Anfrage, bis es 5 Minuten danach auf null skaliert; ein Weckruf jede Stunde hält es etwa ein Zwölftel der Zeit, was
  das kostenlose Kontingent eines Abonnements (180.000 vCPU-Sekunden und 360.000 GiB-Sekunden im Monat) in dieser Größe
  deckt, wo nichts anderes davon zehrt. Der Job wird für die Sekunden berechnet, die er läuft, Blob Storage für das, was
  dort liegt, und die Anfragen daran.
* **Zwischen den Anfragen** behält das Replikat seine CPU: Was ein Redakteur begonnen hat (Bildvarianten, E-Mails),
  läuft weiter, bis es abgebaut wird. Die erste Anfrage nach einer Ruhe wartet auf den Start eines Replikats, Sekunden.
* **Logs:** Die Umgebung behält keine; der Log-Stream der App im Portal zeigt sie, während sie kommen. Ein
  Arbeitsbereich von Log Analytics behält sie, zu einem eigenen Preis.

#### Fly.io

`deploy/fly/fly.sh deploy <app> <region>` richtet Camus auf Fly.io ein, wie
[deploy/fly/fly.toml](../deploy/fly/fly.toml) es sagt: eine Maschine aus dem Image für die Plattformen mit einem Volume
für `/data`, also ohne Bucket, die der Proxy anhält, wenn einige Minuten niemand kam, und bei der nächsten Anfrage
startet. Beim ersten Mal legt das Skript die App an, erfindet das Passwort des ersten Administrators und das Token des
Weckrufs als Secrets und fügt die Maschine `camus-wake` hinzu, die einmal in der Stunde `camus wake` ausführt (öfter
plant Fly.io keine Maschine) und wieder anhält; am Ende nennt es die Adresse und das Passwort.

```sh
fly auth login
deploy/fly/fly.sh deploy mein-camus fra
```

* **Angehalten, nicht pausiert:** `suspend` würde die Maschine schneller fortsetzen, aber Fly.io sagt, dass die Uhr
  einer fortgesetzten Maschine nachgehen kann, bis sie wieder abgeglichen ist: Eine Anmeldung über OIDC scheiterte an
  den Zeiten ihres Tokens, und ein Release ginge zu spät live. Angehalten startet die Maschine in ein, zwei Sekunden,
  und Camus in 70 ms davon.
* **Noch einmal:** Das Skript deployt `fly.toml` neu und behält die Secrets. `fly deploy` verwaltet nur die Maschinen,
  die es angelegt hat, also bleibt `camus-wake`, wie es ist; eine, die fehlt, kommt mit einem neuen Token zurück.
* **Öfter:** Ein eigener Timer kann es alle 15 Minuten wecken, mit `camus wake` oder der Anfrage aus *Ein Weckruf von
  außen*; jeder Weckruf hält die Maschine einige Minuten in Betrieb.
* **Was es kostet:** Fly.io berechnet eine Maschine für die Sekunden, die sie läuft, und das Volume nach Gigabyte; mit
  einem Weckruf jede Stunde läuft die Maschine einige Minuten jeder Stunde, `camus-wake` einige Sekunden. Den Rest sagt
  seine Preisliste.

### Ein Image für AWS

Für eine eigene Site auf einer Maschine von EC2, ohne Cluster und ohne Load Balancer: [deploy/aws](../deploy/aws) baut
ein Image (ein AMI) auf Amazon Linux 2023, auf dem Camus installiert, aber noch nicht eingerichtet ist. Eine Instanz
davon betreibt den Redaktionsserver und den Live-Server daneben in einem Prozess, beide auf Port 443 (siehe *Ein
Prozess*), mit den Zertifikaten von Let's Encrypt (siehe *Zertifikate per ACME*); alles, was Camus schreibt, liegt
unter `/srv/camus` auf ihrer Platte.

1. **Starten:** eine Instanz des Images (für eine kleine Site genügt ein `t4g.small` mit 2 GB Speicher) mit einer
   Security Group, die 80 und 443 für alle öffnet und 22 für den, der sie einrichtet (oder für den Bereich von EC2
   Instance Connect der Region), und mit einer Elastic IP, damit ihre Adresse ein Anhalten übersteht.
2. **Die Namen auf die Adresse führen:** ein A-Record für jede Adresse der Site (`www.example.org`, `example.org`) und
   einer für die Redaktionsoberfläche (`cms.example.org`). Ein Name mit einem AAAA-Record, der woandershin führt, hält
   Let's Encrypt davon ab, sein Zertifikat auszustellen.
3. **Anmelden** (`ssh ec2-user@…`, oder *Verbinden* in der Konsole von EC2) und `sudo camus-setup` aufrufen. Es fragt
   nach den Adressen der Site und der Redaktionsoberfläche; nach Titel, Sprache, Zeitzone und Theme (Aurora, Paper oder
   das eingebaute) der ersten Site; nach einer E-Mail-Adresse für Let's Encrypt und ob dessen Subscriber Agreement
   angenommen wird; und nach dem Namen des ersten Administrators. Es sagt, welche Namen noch nicht auf die Maschine
   führen, schreibt `/etc/camus/camus.yaml`, legt die erste Site so an, wie **Sites** in der Redaktionsoberfläche es
   täte (ihre Definition, eine Startseite, das Theme), legt den Administrator mit einem Einmalpasswort an, das es einmal
   zeigt, startet `camus.service` und wartet auf das Zertifikat der Redaktionsoberfläche.
4. **Die Redaktionsoberfläche öffnen**, mit dem Einmalpasswort anmelden und ein eigenes wählen; schreiben und unter
   **Änderungen** veröffentlichen. Von da an antwortet die Site unter ihren Adressen.

Ohne Anmelden geht dasselbe als Optionen in die User Data der Instanz, die cloud-init beim ersten Start ausführt:

```yaml
#cloud-config
runcmd:
  - [camus-setup, --site, "www.example.org,example.org", --editorial, cms.example.org, --title, Example,
     --theme, aurora, --admin, ada, --admin-email, ada@example.org, --accept-terms, --yes]
```

Das Einmalpasswort steht dann im Log von cloud-init (`/var/log/cloud-init-output.log`) und in der Ausgabe des Systems,
die die Konsole von EC2 zeigt (*Überwachen und Fehlerbehebung*, *Systemprotokoll abrufen*): Nur wer die Instanz sehen
darf, liest es, und es dient nur der ersten Anmeldung. Die Namen dürfen auch später auf die Maschine führen: Camus fragt
Let's Encrypt mit der ersten Anfrage für jeden erneut.

* **Noch einmal:** `sudo camus-setup` ändert die Adresse der Redaktionsoberfläche und die E-Mail-Adresse für Let's
  Encrypt, die Zeilen von `/etc/camus/camus.yaml`, die mit `# camus-setup` enden; was sonst dort steht, bleibt. Weitere
  Sites und andere Adressen einer Site kommen in der Redaktionsoberfläche unter **Sites**; ihre Zertifikate folgen von
  selbst, da der Live-Server die Hosts der veröffentlichten Sites nennt.
* **E-Mail** (vergessene Passwörter, Anträge auf Freigabe, und damit Besucherkonten und Abonnements): der
  auskommentierte Abschnitt `mail` in `/etc/camus/camus.yaml`, etwa mit den SMTP-Zugangsdaten von Amazon SES, das
  Passwort in `/etc/camus/camus.env` (`CAMUS_SMTP_PASSWORD=…`); danach `sudo systemctl restart camus`. KI-Unterstützung
  über Amazon Bedrock ebenso (`ai`, mit einer Rolle der Instanz, die Bedrock aufrufen darf, siehe [AI.de.md](AI.de.md)).
* **Sicherungen:** Inhalte, Releases, Konten und Zertifikate liegen alle auf der Platte der Instanz; Snapshots ihres
  Volumes bewahren sie (AWS Backup oder eine Richtlinie des Data Lifecycle Manager). Die Releases reichen zu jedem Tag
  zurück, aber nicht, wenn die Platte verloren ist.
* **Log:** `journalctl -u camus -f`. Die Erweiterungen des Katalogs kommen unsigniert mit dem Image, wovor der Server
  bei seinem Start warnt.
* **Updates:** Amazon Linux mit `sudo dnf upgrade`; Camus mit einem neuen Image, oder indem seine Programme in
  `/usr/local/bin` ersetzt werden und `sudo systemctl restart camus`.

**Das Image bauen** braucht Go, [Packer](https://developer.hashicorp.com/packer) und die Zugangsdaten eines AWS-Kontos
in der Umgebung (etwa `AWS_PROFILE`):

```bash
deploy/aws/build.sh                                  # arm64 in eu-central-1; das Image bleibt beim Konto
deploy/aws/build.sh -var arch=x86_64 -var region=us-east-1 -var 'ami_regions=["eu-west-1"]'
deploy/aws/build.sh -var 'ami_groups=["all"]'        # ein öffentliches Image
```

`build.sh` baut `camus` und die Plugins der KI-Unterstützung für Linux aus dem Arbeitsstand, nimmt das Theme Paper und
die Erweiterung Aurora für die erste Site und den Katalog für die anderen und gibt sie Packer, das sie auf einer eigenen
Maschine installiert (`install.sh`) und diese wieder beendet. Was der Build hinterlässt (sein Schlüssel, die Host-Keys
von SSH, der Zustand von cloud-init), kommt nicht ins Image. `build.sh --stage <Ordner>` füllt nur den Ordner, ohne
Packer.

### HTTPS

Camus spricht HTTP, solange nichts anderes eingestellt ist: TLS endet im Proxy, im Ingress oder im Load Balancer davor,
der es in `X-Forwarded-Proto` sagt (mit `trust_forwarded_host`). Mit `tls.certs`, oder mit Zertifikaten per ACME
(`tls.acme`, Let's Encrypt, siehe unten), spricht es selbst HTTPS, auf `listen` und, bei einem Redaktionsserver, auch
auf `live.listen`: wo nichts davor steht, oder wo TLS bis in den Pod oder auf die Maschine reichen soll und der Proxy
seinerseits HTTPS zu Camus spricht.

```yaml
tls:
  certs:                    # ein Client bekommt das erste, das für den Host ist, nach dem er fragt, sonst das erste
    - {cert: /etc/camus/tls/sites.crt, key: /etc/camus/tls/sites.key}
    - {cert: /etc/camus/tls/editorial.crt, key: /etc/camus/tls/editorial.key}
```

* **Die Zertifikate:** jedes in einer Datei in PEM, gefolgt von denen der Zwischen-CAs, sein Schlüssel in einer eigenen
  Datei. Der Server liest sie beim Start und startet nicht ohne sie. Mindestens TLS 1.2; HTTP/2 und HTTP/1.1. Eine
  Anfrage über TLS gilt von selbst als eine von `https`, für die sicheren Cookies und die Adressen der Anmeldung, ohne
  `X-Forwarded-Proto`; die Adresse der ersten Einrichtung im Log beginnt mit `https://`.
* **Erneuert ohne Neustart:** Höchstens alle 10 Sekunden vergleicht ein Server die Dateien mit dem, was er gelesen hat,
  und liest sie neu, wenn sie sich geändert haben: ein Secret von Kubernetes, das cert-manager erneuert, die Dateien von
  certbot oder der PKI der Institution. Dateien, die kein Zertifikat ergeben (das Zertifikat erneuert, sein Schlüssel
  noch nicht), oder die sich nicht lesen lassen, lassen das bisherige in Gebrauch, und das Log sagt es einmal. Jeder
  Server meldet, wann jedes Zertifikat abläuft, das er zeigt (`camus.tls.certificate.expires`); der Alarm
  `CamusCertificateExpiring` schlägt zwei Wochen vorher an.
* **Ports 443 und 80:** In einem Container von Docker darf jeder Nutzer dort lauschen; unter systemd braucht die Unit
  `AmbientCapabilities=CAP_NET_BIND_SERVICE`; in Kubernetes führt der Service 443 auf den Port des Pods.
* **Ein Proxy davor** spricht HTTPS zu Camus und prüft dessen Zertifikat, wo er kann: nginx mit `proxy_pass https://…`
  und `proxy_ssl_verify on`, ingress-nginx mit der Annotation `nginx.ingress.kubernetes.io/backend-protocol: HTTPS`,
  Traefik mit einem `ServersTransport`, der Load Balancer von AWS mit
  `alb.ingress.kubernetes.io/backend-protocol: HTTPS` (der kein Zertifikat prüft). Die Probes von Kubernetes fragen mit
  `scheme: HTTPS`, ohne es ebenfalls zu prüfen.
* **Die Mitteilungen** des Redaktionsservers an die Live-Server gehen mit `live.notify.tls` über TLS (siehe *Live-Server
  erfahren von jedem Release*); einen Release-Speicher in einem Bucket erreicht Camus ohnehin über HTTPS.
* **Ohne all das** verschlüsselt ein Service Mesh (Linkerd, Istio), was zwischen den Pods eines Clusters läuft, die
  Mitteilungen eingeschlossen, während Camus HTTP zu ihm spricht.
* **Eine Richtlinie eines Programms**, das auf Camus aufbaut (`server.RegisterTransportPolicy`, siehe
  `server.TransportPolicy`), sagt, welche Verbindungen über TLS gehen müssen, und mit welchen Parametern. Jede
  Konfiguration von TLS eines Servers kommt von einer Stelle (`internal/transport`): die seiner Ports und die jeder
  Verbindung, die er aufbaut, zum Release-Speicher, zum Mailserver, zum Identity Provider, zum Katalog, zu einem Plugin,
  zur CA von ACME, zur Telemetrie und zu den anderen Servern. Die Richtlinie setzt die Versionen, die Cipher Suites und
  die Gruppen von allen; ohne eine sind es die von Go, mindestens TLS 1.2. Welche Verbindungen ein Server hat, sagt
  seine Konfiguration (`config.Connections`, mit denen, die ein Programm über `config.RegisterConnections` hinzufügt):
  Ein Server startet nicht, solange die Richtlinie eine ablehnt, und `camus gc` ebenso wenig, das auf keinem Port
  lauscht. Der Start eines Servers hält die Richtlinie im Audit-Log fest (`server.start`, `details.transport`).

#### Zertifikate per ACME (Let's Encrypt)

Mit `tls.acme` holt sich ein Server seine Zertifikate selbst, bei Let's Encrypt oder einer anderen CA, die ACME spricht
(RFC 8555): das Zertifikat eines Hosts, wenn der erste Client danach fragt, und neu einen Monat, bevor es abläuft. Für
einen Server, der allein im Internet steht, ohne etwas davor.

```yaml
tls:
  acme:
    accept_terms: true             # die Bedingungen der CA (von Let's Encrypt: ihr Subscriber Agreement); Pflicht
    email: webmaster@example.org   # optional
    dir: /var/lib/camus/acme       # das Konto und die Zertifikate, auf einem Volume (Vorgabe ./data/acme)
  redirect_listen: ":80"           # einfaches HTTP: weiter zu HTTPS, und die Challenges von http-01
```

* **Die Hosts:** die, die eine Site in ihren `hosts` nennt (auf dem Live-Server nach dem Release, das er ausliefert; auf
  dem Redaktionsserver nach seinem Arbeitsstand, außer mit `editorial.own_host`), der Host von `editorial.url` und die
  von `tls.acme.hosts` (ein Audit-Server, der selbst keine nennt). Nie einer hinter `*.`, keiner, den nur die
  Standard-Site nimmt, und keine Adresse: Niemand bringt den Server dazu, nach Zertifikaten für Namen seiner Wahl zu
  fragen und die Limits der CA aufzubrauchen. Ein Zertifikat aus `tls.certs` für den Host geht vor; Wildcard-Zertifikate
  brauchen die Challenge per DNS, die certbot oder cert-manager beantworten, nach `tls.certs`.
* **Die Challenges:** Die CA prüft, dass der Host zum Server führt, auf Port 443 (tls-alpn-01) oder, mit
  `redirect_listen`, auch auf Port 80 (http-01); einer davon muss aus dem Internet unter dem Namen des Hosts erreichbar
  sein. Der erste Client eines neuen Hosts wartet die paar Sekunden, die das dauert. Ein Host, den die CA ablehnt, warnt
  im Log, höchstens einmal in der Minute; die CA wird frühestens nach einer Minute wieder gefragt.
* **Ein Server je Host:** Ein Redaktionsserver und der Live-Server daneben teilen sich Konto und Zertifikate. Mehrere
  Server hinter einem Load Balancer nicht: Die Challenge kann einen anderen erreichen. Dort holt cert-manager die
  Zertifikate; ein Redaktionsserver mit `editorial.leader` lehnt `tls.acme` ab.
* **`dir` behalten:** Ein Server, der es vergisst, fragt bei jedem Start neu, und Let's Encrypt begrenzt, wie oft (fünf
  Zertifikate für dieselben Hosts in der Woche). Zum Ausprobieren ihr Staging, dessen Zertifikaten kein Browser traut:
  `directory: https://acme-staging-v02.api.letsencrypt.org/directory`.
* **Eine CA der Institution,** die ACME spricht (step-ca, HashiCorp Vault, eine kommerzielle CA): `directory` ist die
  Adresse ihres Verzeichnisses, `ca` die Wurzeln (PEM), von denen das Zertifikat dieser Adresse ist, wo das System ihnen
  nicht traut, und `eab` das External Account Binding, das manche CAs verlangen: `key_id`, und in `hmac_file` die
  Datei oder in `hmac_env` die Umgebungsvariable mit seinem Schlüssel (base64url).
* **`redirect_listen`** beantwortet jede Anfrage mit 308 auf denselben Pfad über HTTPS: den Host von `editorial.url` auf
  dessen Adresse, jeden anderen auf Port 443 (in einem Container der Port, den der Host dorthin führt). Einer je
  Prozess, auch mit `tls.certs`; er darf sich keinen Port mit `listen` oder `live.listen` teilen.
* **Überwachung:** Jedes Zertifikat wird mit der Datei gemeldet, in der es liegt, in `dir`
  (`camus.tls.certificate.expires`), für die Hosts, die noch genannt sind; der Alarm `CamusCertificateExpiring` schlägt
  zwei Wochen vor dem Ablauf an, wenn die Erneuerung einen Monat vorher immer wieder fehlschlägt. Das Log sagt, wann ein
  Client ein neues Zertifikat bekam.

### Eine Web-Firewall davor

Eine Web-Firewall (die verwalteten Regeln von AWS WAF, die von Cloudflare, ModSecurity mit dem OWASP Core Rule Set)
weist Anfragen ab, die wie ein Angriff aussehen, und der Redaktionsserver bekommt solche Anfragen seiner Natur nach:
Eine Redakteurin lädt ein SVG hoch oder schreibt HTML in ein Feld für Code, und der Hilfe-Assistent zeichnet ein SVG,
das über den Browser zurückkommt, wenn die Redakteurin das Hochladen erlaubt (die Schritte einer Antwort bleiben im
Browser, siehe [AI.de.md](AI.de.md)). Die Regeln gegen Cross-Site-Scripting im Inhalt (`CrossSiteScripting_BODY` des
Core Rule Set von AWS, die Regeln 941… des OWASP CRS) weisen sie ab, und eine Regel über die Größe des Inhalts
(`SizeRestrictions_BODY` von AWS: 8 KB) weist eine lange Seite oder ein Hochladen ab.

* **Was die Redaktion sieht:** Die Redaktionsoberfläche unterscheidet eine Abweisung vor Camus von einer durch Camus.
  Camus beantwortet eine Anfrage an seine API als JSON oder als einfachen Text, nie mit einer Seite aus HTML, wie es
  eine Firewall, ein Proxy oder ein Load Balancer tut: Eine solche Antwort wird als deren benannt („Ein Dienst vor
  Camus, etwa ein Proxy oder eine Web-Firewall, hat die Anfrage abgewiesen (403): Camus hat sie nicht bekommen“), nicht
  als „Fehler 403“. Camus loggt davon nichts, denn es hat die Anfrage nie bekommen; das Log der Firewall nennt die
  Regel.
* **Was Camus ihnen aus dem Weg geht:** Die Regeln gegen SQL-Injection im Inhalt (`SQLi_BODY` der Regelgruppe für
  SQL-Datenbanken von AWS, die Regeln 942… des OWASP CRS) halten einen Inhalt für SQL, dessen erster Schlüssel ein Wort
  von SQL ist und dessen Wert mit `/` oder `-` beginnt, wie es `{"from":"/sites/…"}` geschah. Die Anfragen von Camus
  vermeiden das: Verschieben, Kopieren und Übersetzen nennen ihre Orte `source` und `target`, und die übrigen Inhalte,
  die die Redaktionsoberfläche in ihren Tests schickt, passierten diese Regeln von AWS. Was die Redakteure selbst
  schreiben, kann für sie trotzdem wie SQL aussehen.
* **Den Redaktionsserver ausnehmen** von diesen Regeln und sie für die Live-Sites mit ihren Formularen behalten. Der
  Redaktionsserver bedient nur angemeldete Redakteure und prüft selbst, was sie schreiben: Ein SVG mit einem Skript oder
  einem Event-Handler wird abgelehnt, ein Hochladen muss sein, was sein Name sagt, Texte werden maskiert ausgegeben
  (siehe [THREATS.de.md](THREATS.de.md)). Mit AWS WAF: die Regel in der verwalteten Regelgruppe auf Count stellen (eine
  Überschreibung der Regelaktion) und nach der Gruppe eine Regel anlegen, die die Anfragen mit ihrem Label
  (`awswaf:managed:aws:core-rule-set:CrossSiteScripting_Body`) blockt, deren Host nicht der des Redaktionsservers ist.
  Mit dem OWASP CRS: `SecRuleRemoveById` für den Host des Redaktionsservers.

### Objektspeicher (S3, Azure Blob Storage, Google Cloud Storage)

Der Release-Store (`publish.dir`), die Konten und Abonnements der Besucher (`visitors.dir`), was Besucher suchen
(`search.statistics.dir`) und die Besucherstatistik (`analytics.dir`) können jeweils statt auf einem geteilten Volume in
einem Bucket liegen: in S3 (`s3://bucket/prefix`), in einem Container von Azure Blob Storage
(`azblob://container/prefix`) oder in einem Bucket von Google Cloud Storage (`gs://bucket/prefix`). Das ist alles, was
die Live-Server ablegen; sie brauchen also gar kein Volume. Der Redaktionsserver kann seine Entwürfe,
Benutzereinstellungen, sein Journal, seine Aufgaben, Vorschau-Links, Workspaces, wartenden E-Mails (`mail.queue`), die
Daten der Plugins (`plugin_data`) und die Konten der eingebauten Anmeldung (`authz.local.dir`) ebenfalls dort ablegen
(`dir: s3://bucket/prefix`, `dir: azblob://container/prefix` oder `dir: gs://bucket/prefix`, oder `driver: s3`,
`driver: azblob` bzw. `driver: gs` damit), und seinen Arbeitsstand auch (siehe *Der Arbeitsstand in einem Bucket*
unten). Dann muss kein Volume von ihm den Pod überdauern: Die Bildvarianten seiner Vorschau (`media.variants.dir`)
entstehen neu, ein `emptyDir` genügt. AWS S3 geht, ebenso ein Dienst, der sein Protokoll spricht (MinIO, Ceph,
Cloudflare R2 …), wenn er bedingtes Schreiben kann (siehe unten); Azure Blob Storage und Google Cloud Storage können es.

```yaml
# camus.yaml des Redaktions-, der Live- und des Audit-Servers
publish:
  dir: s3://camus-example/releases
  # cache_size: 64MB              # wie viel von den Releases in einem Bucket ein Server im Speicher behält
visitors:
  dir: s3://camus-example/visitors
search:
  statistics:
    dir: s3://camus-example/search-statistics
analytics:
  dir: s3://camus-example/analytics
# nur der Redaktionsserver: seine Speicher neben dem Arbeitsstand
workspaces:
  dir: s3://camus-example/editorial/workspaces
journal:
  dir: s3://camus-example/editorial/journal
# drafts, user_settings, tasks, preview_links, trash und mail.queue ebenso
authz:
  local:
    dir: s3://camus-example/editorial/auth   # users.json, sessions.json, secret.key
s3:
  region: eu-central-1            # leer: AWS_REGION
  # endpoint: "https://s3.example.org"   # ein anderer Dienst als AWS
  # path_style: true              # der Bucket im Pfad der Adresse (MinIO und die meisten anderen)
```

Dasselbe in Azure, die Speicher unter Präfixen eines Containers (oder jeder in einem eigenen Container):

```yaml
publish:
  dir: azblob://camus-example/releases
visitors:
  dir: azblob://camus-example/visitors
workspaces:
  dir: azblob://camus-example/editorial/workspaces
azure:
  account: camusexample           # das Speicherkonto
  # endpoint: "http://127.0.0.1:10000/devstoreaccount1"   # Azurite, der Emulator; leer: https://<account>.blob.core.windows.net
```

Ein Speicherort kann in einem eigenen Speicherkonto liegen: `azblob://container@account/prefix`. `azure.account` ist
dann das Konto der Speicherorte, die keines nennen, und kann fehlen, wo jeder sein eigenes nennt. Ein anderes Konto
erreicht der Server mit der Identität, die Azure ihm gibt, denn der Schlüssel in `AZURE_STORAGE_KEY` ist der von
`azure.account`, und findet es am Endpoint von `azure.account` mit dem Namen des anderen an dessen Stelle: im Host
(`https://<account>.blob.core.windows.net`, ein privater Endpunkt), bei Azurite im Pfad.

Und in Google Cloud Storage, das keine Einstellungen braucht: Das Projekt ist das des Buckets.

```yaml
publish:
  dir: gs://camus-example/releases
visitors:
  dir: gs://camus-example/visitors
workspaces:
  dir: gs://camus-example/editorial/workspaces
# gcs:
#   endpoint: "http://127.0.0.1:4443"   # ein anderer Endpunkt der JSON-API; leer: https://storage.googleapis.com
```

* **Zugangsdaten** kommen aus der Umgebung und stehen nie in der Konfiguration. Für S3 wie bei jedem AWS-Programm:
  `AWS_ACCESS_KEY_ID` und `AWS_SECRET_ACCESS_KEY`, ein Profil, die Rolle des Pods (EKS Pod Identity, IRSA) oder der
  Maschine. Für Azure der Schlüssel des Kontos in `AZURE_STORAGE_KEY`, oder ohne ihn die Identität, die Azure dem Server
  gibt: eine Workload Identity von AKS, eine Managed Identity, oder `AZURE_TENANT_ID`, `AZURE_CLIENT_ID` und
  `AZURE_CLIENT_SECRET` (die `DefaultAzureCredential` des Azure SDK). Für Google die Application Default Credentials:
  die Datei eines Dienstkontos in `GOOGLE_APPLICATION_CREDENTIALS`, die Workload Identity von GKE, das Dienstkonto der
  Maschine (der Metadatenserver) oder was `gcloud auth application-default login` hinterlassen hat; mit
  `STORAGE_EMULATOR_HOST` (host:port) und ohne `gcs.endpoint` wird ein Emulator dort ohne sie erreicht. Ein Speicher
  kann ein Verzeichnis bleiben, während ein anderer in einem Bucket liegt, und die Dienste lassen sich nebeneinander
  nutzen. Speicher im selben Bucket brauchen eigene Präfixe: überlappende werden beim Start abgelehnt.
* **Rechte:** in S3 `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`, `s3:ListBucket` und `s3:AbortMultipartUpload` auf
  den Präfixen der Speicher; in Azure die Rolle *Storage Blob Data Contributor* auf dem Container; in Google die Rolle
  *Storage Object User* auf dem Bucket. Live- und Audit-Server lesen die Releases nur (`s3:GetObject` und
  `s3:ListBucket`, *Storage Blob Data Reader* oder *Storage Object Viewer*); der Redaktionsserver und `camus gc`
  schreiben sie.
* **Konsistenz ohne Sperrserver:** Was nicht verloren gehen darf, wird mit einer Bedingung geschrieben. Eine Adresse
  eines Besuchers, ein Release und `secret.key` entstehen nur, wo noch keins ist (`If-None-Match: *`, in Google
  `ifGenerationMatch=0`); die Logs (`activations.jsonl`, `approvals.jsonl`) werden fortgeschrieben, indem sie nur dann
  neu geschrieben werden, wenn niemand dazwischen kam (`If-Match`, in Google `ifGenerationMatch` mit der gelesenen
  Generation), so verlieren gleichzeitige Schreiber keine Zeile; eine Änderung eines Kontos oder einer Abonnentenliste
  wartet auf ein Sperrobjekt, das ein auf halbem Weg gestoppter Prozess höchstens 30 Sekunden hinterlässt; ebenso eine
  Änderung der Konten der eingebauten Anmeldung, die nur über die gelesene Version geschrieben wird. Die übrigen
  Speicher des Redaktionsservers brauchen nichts davon: Nur der Redaktionsserver, der arbeitet, schreibt sie (siehe
  *Active/Passive*), und einer, der übernimmt, liest sie aus dem Bucket, ohne dass ein Volume umziehen muss. AWS S3,
  MinIO, Azure und Google können beide Bedingungen (die Tests liefen gegen MinIO, gegen Azurite, den Emulator von Azure,
  und gegen fake-gcs-server, einen Emulator von Google, der anders als Google die Zeit eines Objekts nicht ändert, wenn
  sich seine Metadaten ändern, und daher den Test von `Touch` nicht besteht); einen anderen Dienst vor dem Einsatz
  prüfen: `CAMUS_TEST_S3=s3://bucket/prefix go test ./internal/objectstore/` lässt die Tests der Speicher auch gegen ihn
  laufen (mit `CAMUS_TEST_S3_ENDPOINT` und den Zugangsdaten wie oben), und `go test ./internal/server/ -run Bucket` mit
  denselben Variablen einen Redaktionsserver, dessen Speicher darin liegen, und einen, dessen Arbeitsstand darin liegt.
  Für Azure tut `CAMUS_TEST_AZURE=azblob://container/prefix` dasselbe, mit dem Konto in `AZURE_STORAGE_ACCOUNT`, seinem
  Schlüssel in `AZURE_STORAGE_KEY` und, für Azurite, `CAMUS_TEST_AZURE_ENDPOINT`; für Google
  `CAMUS_TEST_GCS=gs://bucket/prefix`, mit den Zugangsdaten wie oben oder `STORAGE_EMULATOR_HOST`, die Tests der
  Speicher wie die des Redaktionsservers.
* **Anfragen:** Ein Live-Server fragt den Dienst nach `ACTIVE`, solange Anfragen kommen, höchstens einmal in
  `live.poll_interval` (Antwort `304 Not Modified`, solange sich nichts geändert hat) und nach den Trees und Blobs eines
  Releases nur beim ersten Zugriff: Er behält sie bis `publish.cache_size` im Speicher (die Objekte ändern sich nie),
  die Metadaten der Releases ebenso. Dateien über 1 MB werden nicht behalten, sondern in Bereichen gelesen, ein Video
  wird also nicht ganz geladen, nachdem es einmal für jede Version seines Objekts ganz gelesen wurde, um seinen Hash zu
  prüfen. Ein Publish schreibt die geänderten Dateien und die Trees darüber, 16 gleichzeitig; was seit dem Release, auf
  dem er aufbaut, unverändert ist, kostet keine Anfrage. Gemessen in S3 mit 20 ms je Anfrage (800 Dateien, 217 Seiten):
  das erste Publish dauerte 6,6 s (2.100 Anfragen), eines mit einer geänderten Datei 0,8 s (21 Anfragen); ein
  Live-Server renderte die Seiten beim ersten Mal in 38 ms (Median), danach aus dem Speicher. Der Redaktionsserver
  behält die Definitionen der Workspaces und die Listen ihrer Änderungen im Speicher; eine Datei, die ein Workspace
  geändert hat, ein Entwurf, eine Aufgabe oder ein Eintrag des Journals ist bei jedem Lesen und Schreiben eine Anfrage.
  Ein großer Upload in einen Workspace geht in Teilen hoch, über eine temporäre Datei.
* **Der Arbeitsstand in einem Bucket:** Ein Mount mit `dir: s3://bucket/prefix` (`azblob://…`, `gs://…`; der Treiber
  folgt daraus) legt seine Dateien als Objekte unter dem Präfix ab: im Beispiel unten ist `/sites/blog/index.yaml` das
  Objekt `content/sites/blog/index.yaml`. Der Bucket ist die Wahrheit. Der Redaktionsserver hält eine Liste davon im
  Speicher (jeden Schlüssel mit Größe, Zeit und Version) und liest beim Start die Modelle (die YAML-Dateien bis 1 MB) in
  den Speicher, 32 zugleich; was über den ganzen Arbeitsstand geht (die Sites, die Links, die Hinweise, die Übersicht
  der Änderungen, die Suche), kostet dann keine Anfrage. Andere Dateien werden gelesen, wenn sie gefragt sind, Medien in
  Bereichen; die bis 1 MB bleiben bis `cache` (voreingestellt 256 MB) im Speicher, solange die Liste ihre Version hat.
  Mounts in einem Bucket brauchen eigene Präfixe, getrennt von denen der übrigen Speicher.

  ```yaml
  mounts:
    - path: /sites
      dir: s3://camus-example/content/sites
      # rescan: 5m                  # eine Anfrage listet ihn neu, wo das Listen so alt ist; 0: nur beim Start
      # cache: 256MB                # Speicher für die gelesenen Dateien bis 1 MB
    - path: /site-store
      dir: s3://camus-example/content/site-store
    - path: /themes
      dir: s3://camus-example/content/themes
    # /library, /extensions und /languages ebenso
  ```

  * **Daneben geschrieben:** Was ein anderes Programm in den Bucket schreibt (`aws s3 sync`, ein Skript), sieht der
    Server, wenn er den Bucket wieder listet: bei einer Anfrage der Redaktion, im Hintergrund, wo das letzte Listen
    `rescan` alt ist (voreingestellt 5 Minuten; `0` nur beim Start, sonst mindestens 10 Sekunden); eine neue Site im
    Site-Store auch. Solange niemand arbeitet, und bei einem Weckruf (siehe *Auf null skaliert*), listet er nichts.
  * **Keine Änderung geht verloren:** Jedes Schreiben ist bedingt, über die gelistete Version (`If-Match`, bei Google
    `ifGenerationMatch`), eine neue Datei nur, wo keine ist (`If-None-Match: *`). Ein Speichern über eine Datei, die
    neben dem Server inzwischen geändert wurde, scheitert mit `409` („the file was changed elsewhere meanwhile; try
    again to overwrite it“), statt sie zu überschreiben; der Server kennt dann die Version im Bucket, und erneutes
    Speichern überschreibt sie. Dasselbe hindert einen Leader, der seine Lease verlor, das zu überschreiben, was der
    nächste schrieb (siehe *Active/Passive*). Löschen ist nicht bedingt.
  * **Hashes:** Der Server kennt den SHA-256 jeder Datei, die er schrieb oder ganz las. Die der Dateien, die er beim
    Start nicht liest (alle außer den Modellen), hält er im Objekt `.camus/hashes.json` unter dem Präfix, damit ein neu
    startender Server vergleicht und veröffentlicht, ohne jedes Bild wieder zu lesen. Der Ordner `.camus` gehört dem
    Server: Keine Datei des Arbeitsstands kann so heißen.
  * **Ordner** gibt es nur, solange sie eine Datei enthalten, wie in einer Datenbank: **Neuer Ordner** antwortet mit
    `501`, und ein Ordner entsteht mit seiner ersten Seite oder Datei.
  * **Verschieben und Kopieren** gehen über den Server, wie bei jedem Speicher: Er liest jede Datei, schreibt erst alle
    Kopien und löscht dann die Originale, damit das Journal und die Freigaben wissen, was umzog. Ein großer Upload geht
    in Teilen hoch, über eine temporäre Datei.
  * **Eine Replica, die bereitsteht** (siehe *Active/Passive*), listet den Bucket und liest die Modelle schon, während
    sie wartet, und listet ihn alle `rescan` neu. Die, die die Führung übernimmt, listet ihn noch einmal und liest nur
    die Modelle, die sich seitdem änderten. Mit den übrigen Speichern ebenfalls in Buckets übernimmt eine Replica auf
    jedem Node, ohne Volume `ReadWriteMany`.
  * **Die ersten Inhalte:** `camus seed <ordner>` kopiert `<ordner>/sites` in den Mount `/sites`, `<ordner>/themes` nach
    `/themes` und so fort, in jeden Mount der Konfiguration des Redaktionsservers (`-config`, `CAMUS_CONFIG`), der noch
    keine Datei enthält. Ein Mount mit Inhalten bleibt, wie er ist, ein zweiter Lauf ändert also nichts, und zwei
    Replicas dürfen zugleich befüllen. Versteckte Dateien bleiben zurück. Es geht auch für ein Verzeichnis oder eine
    Datenbank; `aws s3 sync` tut für einen Bucket dasselbe.
* **Garbage Collection:** Ein Blob, den ein Publish wiederverwendet, wird wieder jung gemacht, höchstens alle 5 Minuten:
  in S3 wird er auf sich selbst kopiert, in Azure und Google werden seine Metadaten gesetzt. `grace` (Standard 1 h) muss
  länger sein als das längste Publish plus diese 5 Minuten. Große Dateien gehen in Teilen von 32 MB hoch. In S3 entfernt
  eine Lifecycle-Regel des Buckets einen Teil, den ein gescheitertes Publish zurücklässt („unvollständige
  Multipart-Uploads nach einem Tag löschen“); in Azure verschwinden Blöcke, die nie übernommen wurden, nach einer Woche
  von selbst, in Google ein Upload, der nie abgeschlossen wurde.
* **Unveränderliche Objekte (WORM):** Ein Bucket von S3 mit Object Lock, ein Container von Azure mit Immutable Storage
  with Versioning und ein Bucket von Google mit Object Retention Lock behalten Objekte, die bis zu einem Zeitpunkt
  niemand ändern oder löschen kann, auch nicht der Inhaber des Kontos (`objectstore.Retaining`: in S3 im Modus
  `COMPLIANCE`, in Azure unter einer gesperrten Immutability Policy jedes Blobs, in Google unter einer gesperrten
  Aufbewahrung jedes Objekts, die zusätzlich `storage.objects.setRetention` braucht). Google schaltet Object Retention
  Lock nur beim Anlegen eines Buckets ein (`gcloud storage buckets create --enable-per-object-retention`), für einen
  bestehenden in seiner Konsole. Ein Legal Hold behält ein Objekt darüber hinaus, bis er aufgehoben wird
  (`Retaining.Hold`: in S3 mit `s3:PutObjectLegalHold`, in Azure der Legal Hold eines Blobs, in Google ein Temporary
  Hold). Camus selbst legt dort nichts ab; es ist die Nahtstelle für ein Programm, das auf Camus aufbaut und sein
  Audit-Log außer Reichweite hält. `CAMUS_TEST_S3_WORM`, `CAMUS_TEST_AZURE_WORM` und `CAMUS_TEST_GCS_WORM` nennen einen
  solchen Bucket für die Tests (Azurite kennt keine Unveränderlichkeit, fake-gcs-server keine Aufbewahrung von
  Objekten).

### Kubernetes

[deploy/k8s](../deploy/k8s) enthält die Manifeste für einen lokalen Cluster mit einem Node (Rancher Desktop, k3s,
minikube), als Kustomize-Verzeichnis (für einen Cluster im Betrieb siehe *Helm-Chart*): den Redaktionsserver (zwei
Replicas, von denen eine arbeitet, siehe *Active/Passive*) mit einem Volume `camus-data` für die Inhalte, die Konten,
die Entwürfe, das Journal und die Benutzereinstellungen; zwei bis sechs Live-Server, so viele, wie die Last verlangt
(siehe *So viele Live-Server, wie die Last verlangt*); den Release-Store auf einem Volume `camus-releases`, das der
Redaktionsserver schreibt und die Live-Server read-only mounten; was Besucher suchen, auf einem Volume
`camus-search-statistics` und die Besucherstatistik auf einem Volume `camus-analytics`, die die Live-Server schreiben
und der Redaktionsserver liest (siehe [*Suche*](SITES.de.md#suche) und
[*Besucherstatistik*](SITES.de.md#besucherstatistik)); die Konten der Besucher auf einem Volume `camus-visitors`, das
beide schreiben (siehe [*Besucherkonten*](SITES.de.md#besucherkonten); ohne `mail.smtp` stehen die E-Mails im Log des
Pods); und einen Ingress, der `editorial.localtest.me` zum Redaktionsserver führt und jeden anderen Host zu den
Live-Servern, die danach die Site wählen (`localtest.me` und seine Subdomains führen zu 127.0.0.1). Die Konfigurationen
von Camus sind [config/editorial.yaml](../deploy/k8s/config/editorial.yaml) und
[config/live.yaml](../deploy/k8s/config/live.yaml), mit der eingebauten Anmeldung. Zwei Images werden lokal gebaut:
`camus:dev` aus dem Dockerfile und `camus-content:dev`, die Inhalte des Arbeitsverzeichnisses (die Sites, der Site-Store
und die Bibliothek aus `content/`, `themes/`, `extensions/`), die der Redaktionsserver nur beim ersten Start auf sein
Volume kopiert.

```bash
# Rancher Desktop (Container-Engine moby): sein Kubernetes sieht, was docker baut. Das Image auf Debian (--target native) nimmt
# libwebp und libavif des Systems: Bildvarianten um ein Vielfaches schneller als mit den eingebauten Encodern (siehe „Build“)
docker build --target native -t camus:dev .
docker build -f deploy/k8s/content.Dockerfile -t camus-content:dev .
kubectl --context rancher-desktop apply -k deploy/k8s
# der erste Administrator: der Befehl gibt ein Einmalpasswort aus
kubectl --context rancher-desktop -n camus exec deploy/camus-editorial -- /camus user add admin -role admin
```

Danach unter http://editorial.localtest.me/_camus/ui/ anmelden und unter „Änderungen“ veröffentlichen: die Live-Server
liefern http://demo.localtest.me/ (die Demo-Site), http://blog.localtest.me/, http://kulturkreis.localtest.me/,
http://rundschau.localtest.me/, http://handbook.localtest.me/, http://fachtag.localtest.me/,
http://lindenhain.localtest.me/ und http://hoerweite.localtest.me/ aus. Ein Router mit Schutz vor DNS-Rebinding (etwa
eine FRITZ!Box) löst keine Namen zu 127.0.0.1 auf: dann gehören die Namen in `/etc/hosts`
(`127.0.0.1 editorial.localtest.me blog.localtest.me …`). Andere Cluster bekommen die Images anders: minikube baut sie
selbst mit `minikube image build --build-opt=target=native -t camus:dev .` (und `-f deploy/k8s/content.Dockerfile` für
das andere) und braucht `minikube addons enable ingress` und, für 127.0.0.1, `minikube tunnel`; k3s unter Linux
importiert sie mit `docker save camus:dev camus-content:dev | sudo k3s ctr images import -`. Ein neu gebautes
`camus:dev` wirkt mit `kubectl -n camus rollout restart deploy`; ein neues Content-Image ändert auf einem Volume, das
schon Inhalte hat, nichts (`kubectl delete namespace camus` beginnt von vorn, ohne die Inhalte, die Konten und die
Releases). Mit mehreren Nodes brauchen `camus-releases`, `camus-search-statistics`, `camus-analytics`, `camus-visitors`
und `camus-data` Speicher, den mehrere Nodes mounten können (ReadWriteMany: NFS, EFS, Longhorn; siehe
[volumes.yaml](../deploy/k8s/volumes.yaml)); Images aus einer Registry stehen in
[kustomization.yaml](../deploy/k8s/kustomization.yaml). Die Garbage Collection des Release-Stores läuft im
Redaktions-Pod: `kubectl -n camus exec deploy/camus-editorial -- /camus gc` berichtet, `-apply` löscht. Grafana mit
Dashboard und Alerts für Camus, und Alloy, das Log, Metriken und Traces einsammelt: siehe *Grafana: Dashboard, Alerts
und Alloy* unter *Beobachtbarkeit*.


### Helm-Chart

Für einen Cluster im Betrieb ist [deploy/helm/camus](../deploy/helm/camus) ein Helm-Chart (Helm 3 oder 4, Kubernetes
1.30 oder neuer) mit dem, was [deploy/k8s](../deploy/k8s) hat: den Redaktionsserver mit zwei Replicas, von denen eine
arbeitet (siehe *Active/Passive*); die Live-Server, so viele, wie die Last verlangt; die fünf Volumes; die
Benachrichtigungen an die Live-Server mit einem eigenen Token; und je einen Ingress, auf Wunsch mit HTTPS. Seine Images
kommen aus der Registry (siehe *Images* unter *Build*): `ghcr.io/camus-cms/camus` in der Version des Charts und
`ghcr.io/camus-cms/camus-content` mit dem, womit eine neue Installation beginnt.

```bash
helm install camus oci://ghcr.io/camus-cms/charts/camus -n camus --create-namespace -f my-values.yaml
# der erste Administrator: der Befehl gibt ein Einmalpasswort aus
kubectl -n camus exec deploy/camus-editorial -- /camus user add admin -role admin
```

```yaml
# my-values.yaml
ingress:
  editorial:
    host: cms.example.org
  live:
    hosts: [www.example.org, blog.example.org]
  tls:
    enabled: true
    certManager:
      clusterIssuer: letsencrypt     # ein Issuer oder ClusterIssuer von cert-manager im Cluster
persistence:
  accessModes: [ReadWriteMany]       # mehrere Nodes: siehe unten
  storageClass: efs-sc
config:                              # camus.yaml beider Server, über dem, was das Chart schreibt
  mail:
    from: "Example <cms@example.org>"
    smtp: {host: smtp.example.org, port: 587, tls: starttls, username: camus, password_env: CAMUS_SMTP_PASSWORD}
extraEnv:
  - name: CAMUS_SMTP_PASSWORD
    valueFrom: {secretKeyRef: {name: camus-smtp, key: password}}
```

* **Die Konfiguration.** Das Chart schreibt `camus.yaml` des Redaktions- und der Live-Server selbst: die Ordner auf den
  Volumes, die Wahl des Leaders, die Benachrichtigungen, `editorial.url` aus dem Host des Ingress. `config` kommt für
  beide Server darüber, `editorial.config` und `live.config` für einen von beiden; eine Liste dort ersetzt die Liste des
  Charts. Eine geänderte Konfiguration startet die Pods mit dem Upgrade neu.
  [values.yaml](../deploy/helm/camus/values.yaml) beschreibt jeden Wert, und `helm template` zeigt, was das Chart daraus
  macht.
* **HTTPS am Ingress.** Mit `ingress.tls.enabled` bekommt jeder Host ein Zertifikat: cert-manager stellt aus dem Issuer
  oder ClusterIssuer von `ingress.tls.certManager` eines je Host aus und erneuert es (mit Let's Encrypt müssen die Namen
  schon zum Ingress führen), oder das eine Secret von `ingress.tls.secretName` (`kubernetes.io/tls`, etwa ein
  Wildcard-Zertifikat) dient allen. Von HTTPS erfährt Camus aus `X-Forwarded-Proto`, das es von `trusted_proxies`
  annimmt: voreingestellt die privaten Netze, besser nur das Pod-Netz des Ingress-Controllers. Ein Zertifikat nennt
  seine Hosts, daher braucht TLS die Hosts der Sites in `ingress.live.hosts` und eine neue Site ihr `helm upgrade`; ohne
  TLS und ohne Hosts nimmt der Live-Ingress jeden Host, den kein anderer Ingress nimmt. Ob HTTP auf HTTPS umgeleitet
  wird, entscheidet der Ingress-Controller: ingress-nginx tut es für einen Host mit TLS, Traefik mit einem Entry Point,
  der umleitet. Dass Camus hinter dem Ingress selbst HTTPS spricht: siehe *HTTPS*.
* **Speicher.** Fünf Claims, ReadWriteOnce, wenn `persistence.accessModes` nichts anderes sagt, was auf einem Node
  genügt. Mit mehreren müssen die, die mehrere Pods mounten, ReadWriteMany sein (NFS, EFS, Longhorn, Azure Files,
  Filestore; `persistence.storageClass`), sonst laufen die Pods nur auf dem Node eines Volumes; oder der Release-Store
  liegt in einem Bucket (`persistence.releases.enabled: false` und `config.publish.dir: s3://…`, siehe
  *Objektspeicher*), und die Live-Pods mounten dafür kein Volume. Ebenso alles des Redaktionsservers: Mit
  `persistence.data.bucket: s3://camus-example/editorial` liegen die Inhalte unter `content/<ordner>` (siehe *Der
  Arbeitsstand in einem Bucket*), die Entwürfe, die Konten und die übrigen Speicher unter eigenen Präfixen, und `data`
  ist ein `emptyDir` von `persistence.data.size` für die Bildvarianten, kein Claim; eine Replica, die bereitsteht,
  übernimmt dann auf jedem Node. Die Zugangsdaten kommen aus der Identität des Pods oder aus `extraEnv`. `existingClaim`
  nimmt einen Claim, den es schon gibt. `helm uninstall` lässt die Claims stehen (`persistence.keep`): die Inhalte, die
  Konten und die Releases bleiben, und eine Installation desselben Namens findet sie wieder. Ein Volume, das Groß- und
  Kleinschreibung nicht unterscheidet (Azure Files über SMB, seine Voreinstellung; NFS unterscheidet sie), geht, wie
  macOS und Windows: Camus hält sich an die Namen, wie die Platte sie listet, so dass ein Pfad in anderer Schreibweise
  nichts findet und ein Name, den eine andere Schreibweise hält, sich nicht schreiben lässt (`409`), wie auf einer
  Platte, die sie unterscheidet. Das kostet einen Blick in die Ordner auf dem Weg jedes Pfads, den Camus sich merkt, bis
  sich ein Ordner ändert.
* **Die Inhalte zum Start.** Beim ersten Start kopiert der Redaktionsserver die Ordner `content.folders` aus dem Image
  `content.image` auf ein leeres Volume: voreingestellt die Themes und die Erweiterungen und keine Site (die Sites legt
  der erste Administrator unter **Sites** an); mit `[sites, site-store, library, themes, extensions]` die acht
  Demo-Sites aus [*Ausprobieren*](../README.de.md#ausprobieren). Eigene Inhalte: ein Image mit den Ordnern unter
  `/content`, wie es [deploy/k8s/content.Dockerfile](../deploy/k8s/content.Dockerfile) aus dem Arbeitsverzeichnis baut.
  Ein neues Content-Image ändert auf einem Volume mit Inhalten nichts; `content.enabled: false` beginnt mit einem leeren
  Arbeitsverzeichnis. Mit `persistence.data.bucket` kopieren zwei Init-Container die Ordner des Images in die Ordner des
  Buckets, die noch keine Datei enthalten (`camus seed`).
* **Images.** `image.variant: native` nimmt das Image auf Debian (siehe *Build*), `image.repository` mit
  `imagePullSecrets` eines aus einer eigenen Registry.
* **Die Tokens der Benachrichtigungen und der Arbeit** erzeugt das Chart bei der ersten Installation und behält sie über
  Upgrades; `notify.existingSecret` und `editorial.workers.existingSecret` nehmen ein eigenes. Die bereitstehenden
  Replicas des Redaktionsservers machen Bildvarianten für den Leader (`editorial.workers.enabled`, siehe *Replicas, die
  für den Leader arbeiten*).
* **Metriken, Alerts und Dashboards** für ein Prometheus, das der Prometheus Operator betreibt (kube-prometheus-stack):
  `metrics.enabled` lässt beide Server ihre Metriken am Port `metrics` (9464) anbieten und legt einen PodMonitor an, der
  sie wie über OTLP `camus-editorial` und `camus-live` nennt, eine PrometheusRule mit den Alerts aus
  [alerts.yaml](../deploy/monitoring/alerts.yaml) und zwei ConfigMaps mit den Dashboards, die der Sidecar von Grafana am
  Label `grafana_dashboard` erkennt (siehe *Beobachtbarkeit*). kube-prometheus-stack wählt Monitore und Regeln am Label
  `release` seiner eigenen Installation aus: `metrics.podMonitor.labels` und `metrics.prometheusRule.labels` geben es
  ihnen. Stattdessen über OTLP (etwa an Alloy) setzt `extraEnv` die Variablen, wie in
  [values.yaml](../deploy/helm/camus/values.yaml).

  ```yaml
  metrics:
    enabled: true
    podMonitor: {labels: {release: kube-prometheus-stack}}
    prometheusRule: {labels: {release: kube-prometheus-stack}}
  ```
* **Nicht darin:** die Benachrichtigungen über TLS (siehe *Live-Server erfahren von jedem Release*; mit
  `live.extraVolumes`, `editorial.extraVolumes` und der `config` beider lassen sie sich ergänzen), der Audit-Server,
  Alloy und die Abfragen der Sites von außen (siehe *Die Sites von außen*).

### So viele Live-Server, wie die Last verlangt

In Kubernetes legt ein HorizontalPodAutoscaler ([autoscaling.yaml](../deploy/k8s/autoscaling.yaml)) fest, wie viele
Live-Pods laufen: mindestens zwei, damit einer ausfallen oder ersetzt werden kann, während der andere ausliefert,
höchstens sechs (auf einem größeren Cluster so viele, wie seine Nodes tragen). Er misst die CPU, die sie brauchen, an
dem, was sie anfordern (`resources.requests.cpu` in [live.yaml](../deploy/k8s/live.yaml), 200m): über 70 % im Schnitt
fügt er sofort Pods hinzu; ist die Last fünf Minuten darunter geblieben, nimmt er alle zwei Minuten einen weg. Ein
Live-Server darf jederzeit kommen und gehen:

* **Beim Start** liest er das aktive Release und ist bereit, sobald er es ausliefert; von da an sagt ihm der
  Redaktionsserver jedes Release, das live geht (siehe *Live-Server erfahren von jedem Release*: der Headless-Service
  nennt jeden bereiten Pod).
* **Was er zählt** (was Besucher suchen, die Besuche), kommt in eigene Dateien auf den gemeinsamen Volumes, benannt nach
  dem Pod, und wird beim Ende des Pods noch einmal geschrieben; der Redaktionsserver zählt die aller Pods zusammen. Die
  Konten der Besucher und der Schlüssel ihrer Sitzungen liegen auf ihrem Volume: Ein Besucher bleibt angemeldet, welcher
  Pod auch antwortet. Ebenso die Zähler der Anmeldegrenzen: Mehr Pods geben niemandem mehr Versuche.
* **Beim Ende** wartet er erst fünf Sekunden (`preStop`, Kubernetes 1.30 oder neuer), denn der Ingress und die Nodes
  erfahren erst einen Moment später, dass der Pod weg ist; dann nimmt er keine neuen Anfragen mehr an, schreibt, was er
  gezählt hat, und lässt die laufenden Anfragen zu Ende gehen (`terminationGracePeriodSeconds: 40`).
* **Ein neuer Pod startet kalt:** Sein Cache der Seiten ist leer, den Suchindex einer Site baut er bei der ersten Suche
  dort, und die Bildvarianten, die einem Release fehlen, macht er noch einmal. Daher der langsame Weg nach unten.

Kubernetes misst die CPU mit dem metrics-server, den k3s, Rancher Desktop und die meisten Cluster einer Cloud mitbringen
(minikube: `minikube addons enable metrics-server`); `kubectl -n camus get hpa` zeigt, was der Autoscaler sieht und wie
viele Pods er will. Der Speicher ist kein Maß dafür (ein Pod behält, was sein Seiten-Cache halten darf, wie hoch die
Last auch ist), und der Redaktionsserver wird nicht skaliert (eine Replica arbeitet, die anderen stehen bereit, siehe
*Active/Passive*). Ein PodDisruptionBudget lässt das Leeren eines Nodes höchstens einen Live-Pod auf einmal nehmen. Um
nach den Anfragen statt nach der CPU zu skalieren (`http.server.request.duration`, siehe *Metriken und Traces*), gibt
KEDA oder der Prometheus Adapter ihre Rate an den Autoscaler; Camus braucht dafür nichts. Das Deployment nennt keine
Zahl von Replicas: Der Autoscaler setzt sie.

### Live-Server erfahren von jedem Release

Ein Live-Server schaut nach einem neuen Release, wenn Anfragen kommen, höchstens einmal in `live.poll_interval` (2
Sekunden, wenn nichts anderes eingestellt ist); solange keine kommen, fragt er den Release-Store nichts (siehe *Auf null
skaliert*). Der Redaktionsserver kann außerdem jedem Live-Server ein Release mitteilen, sobald es live geht, einen
Rollback, eine Notfall-Veröffentlichung und eines, das zu seiner Zeit live ging, eingeschlossen (Paket
`internal/livenotify`). Die Live-Server liefern es dann sofort aus, und `live.poll_interval` darf länger sein, was mit
dem Release-Speicher in einem Bucket Anfragen spart:

```yaml
# camus.yaml der Live-Server
live:
  poll_interval: 30s
  notify:
    listen: ":8081"                 # ein eigener Port, zu dem kein Ingress führt
    token_env: CAMUS_NOTIFY_TOKEN

# camus.yaml des Redaktionsservers
live:
  poll_interval: 30s                # wie bei den Live-Servern: die Plugins warten dreimal so lange auf einen, der nicht antwortete
  notify:
    servers: ["http://camus-live-notify:8081"]
    token_env: CAMUS_NOTIFY_TOKEN
    # timeout: 15s                  # wie lange er versucht, einen Live-Server zu erreichen
```

* **Was eine Mitteilung tut:** Sie sagt nicht mehr als „schau jetzt nach“ (`POST /v1/release`). Der Live-Server liest
  aus dem Release-Speicher, welches Release live ist, wie bei jedem Nachschauen, und antwortet mit dem Release, das er
  dann ausliefert, und seinem Namen (dem Hostnamen, in Kubernetes dem Pod); `GET /v1/release` sagt nur, welches er
  ausliefert. Eine gefälschte oder alte Mitteilung kann einen Live-Server zu nichts anderem bringen, als auszuliefern,
  was live ist; eine, die er verpasst hat (er startete gerade neu, das Netz war weg), holt er beim nächsten Nachschauen
  nach.
* **Jeder Live-Server:** Ein Eintrag von `servers` ist die Adresse eines Live-Servers oder ein Name mit mehreren
  Adressen, der für jede davon steht: in Kubernetes ein Headless Service (`clusterIP: None`) über den Live-Pods, dessen
  Name die Adresse jedes bereiten Pods hat. Der Redaktionsserver fragt jeden erneut (nach 250 ms, dann jedes Mal doppelt
  so lange), bis er das Release ausliefert oder `timeout` vorbei ist; ein neueres Release beendet das Fragen und wird
  stattdessen mitgeteilt. Nur der Redaktionsserver, der arbeitet, teilt es mit (siehe *Active/Passive*).
* **Sicherheit:** Der Port ist nicht der der Seiten (`listen`), damit kein Ingress und kein CDN zu ihm führt, und jede
  Anfrage trägt das Token aus `token_file` oder aus der Variablen `token_env` (`Authorization: Bearer`), auf beiden
  Seiten dasselbe; ein Live-Server mit einem anderen antwortet 401 und wird nicht noch einmal gefragt. Das Token hält
  andere davon ab, die Live-Server wieder und wieder nachschauen zu lassen; in Kubernetes lässt eine NetworkPolicy nur
  die Redaktions-Pods an den Port. Ein Server liest das Token, wenn er startet, und startet nicht ohne es; ein Befehl,
  der die Konfiguration lädt, etwa `camus user`, kommt ohne es aus. Ohne TLS geht das Token im Klartext über das Netz
  (siehe *Über TLS* unten).
* **Die Plugins** erfahren von einem Release, sobald jeder Live-Server geantwortet hat, dass er es ausliefert, nicht
  erst dreimal `live.poll_interval` später (siehe [*Plugins*](HANDBOOK.de.md#plugins)). Liefert es einer nicht aus,
  warten sie wie bisher.
* **Ein längeres `poll_interval`** verzögert nur, was keine Mitteilung erreicht hat: einen Live-Server, der eine
  verpasst hat, und auf dem Redaktionsserver den von außen geschriebenen Site-Speicher (über seine API liest er ihn
  sofort). Der Redaktionsserver erfährt selbst von jedem Release, das live geht, auch von einem Rollback: Die Plugins
  und die E-Mails der Abonnements warten nicht auf sein Nachschauen.
* **Sehen:** **Releases** zeigt über der Liste, wie viele Live-Server das zuletzt live geschaltete Release ausliefern
  („2 von 2 Live-Servern liefern … aus“), und nennt die, die es nicht tun, mit dem, was sie ausliefern, oder warum sie
  nicht antworteten (`GET /_camus/api/live-servers`). Der Redaktionsserver schreibt jeden, der es nicht tut, ins Log und
  zählt die Mitteilungen in `camus.release.notices` nach Ergebnis: `served`, `other` (er liefert noch ein anderes
  Release aus) und `failed` (er antwortete nicht); der Alert `CamusLiveNoticesFailing` schlägt an, wenn eine Stunde lang
  kein Live-Server eine angenommen hat.

#### Über TLS

In einem Cluster, dessen NetworkPolicy nur die Redaktions-Pods an den Port lässt, oder mit einem Mesh mag ein Token im
Klartext genügen; zwischen Maschinen gehen die Mitteilungen über TLS:

```yaml
# camus.yaml der Live-Server
live:
  notify:
    listen: ":8081"
    token_env: CAMUS_NOTIFY_TOKEN
    tls:
      cert: /etc/camus/notify/tls.crt   # sein Zertifikat, für den Namen in servers
      key: /etc/camus/notify/tls.key
      ca: /etc/camus/notify/ca.crt      # er hört nur einen Redaktionsserver mit einem Zertifikat dieser CA

# camus.yaml des Redaktionsservers
live:
  notify:
    servers: ["https://camus-live-notify:8081"]
    token_env: CAMUS_NOTIFY_TOKEN
    tls:
      cert: /etc/camus/notify/tls.crt   # das Zertifikat, das er den Live-Servern zeigt
      key: /etc/camus/notify/tls.key
      ca: /etc/camus/notify/ca.crt      # er traut den Zertifikaten der Live-Server allein von dieser CA
```

* **Jede Seite** zeigt das Zertifikat aus `cert` und traut der CA aus `ca`: Die beiden Abschnitte gleichen sich, und ein
  Secret von cert-manager (`tls.crt`, `tls.key`, `ca.crt`) passt zu jedem. Ohne `ca` hört ein Live-Server jeden
  Redaktionsserver, der das Token hat (TLS, aber nicht gegenseitig), und der Redaktionsserver traut den Wurzeln des
  Systems; ohne `cert` und `key` zeigt der Redaktionsserver kein Zertifikat. Ein Eintrag von `servers` mit `http` neben
  `tls` wird abgelehnt.
* **Der Name:** Der Redaktionsserver prüft das Zertifikat jeder Adresse eines Namens gegen diesen Namen, also genügt ein
  Zertifikat für `camus-live-notify` für jeden Pod hinter dem Headless Service.
* **Ein Zertifikat, dem er nicht traut** (von einer anderen CA, für einen anderen Namen), beendet das Fragen sofort, und
  *Releases* zeigt, warum. Erneuerte Dateien werden neu gelesen, wie die von `tls.certs` (siehe *HTTPS*). Das Token
  bleibt: TLS ersetzt es nicht.

In Kubernetes macht cert-manager die CA und die beiden Zertifikate, und ein Projected Volume legt das Secret neben die
Konfiguration:

```yaml
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: camus-selfsigned}
spec: {selfSigned: {}}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: camus-notify-ca}
spec:
  isCA: true
  commonName: Camus notices
  secretName: camus-notify-ca
  privateKey: {algorithm: ECDSA, size: 256}
  issuerRef: {name: camus-selfsigned}
---
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: camus-notify}
spec: {ca: {secretName: camus-notify-ca}}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: camus-live-notify}
spec:
  secretName: camus-live-notify-tls
  dnsNames: [camus-live-notify, camus-live-notify.camus.svc]
  usages: [server auth]
  privateKey: {algorithm: ECDSA, size: 256}
  issuerRef: {name: camus-notify}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: camus-editorial-notify}
spec:
  secretName: camus-editorial-notify-tls
  commonName: camus-editorial
  usages: [client auth]
  privateKey: {algorithm: ECDSA, size: 256}
  issuerRef: {name: camus-notify}
```

```yaml
# das Volume von /etc/camus in den Live-Pods (camus-editorial-notify-tls in den Redaktions-Pods)
volumes:
  - name: config
    projected:
      sources:
        - configMap: {name: camus-live-config}
        - secret:
            name: camus-live-notify-tls
            items:
              - {key: tls.crt, path: notify/tls.crt}
              - {key: tls.key, path: notify/tls.key}
              - {key: ca.crt, path: notify/ca.crt}
```

[deploy/k8s](../deploy/k8s) macht es so, mit `poll_interval: 30s`: Die Live-Pods haben einen Port `notify` (8081), den
Headless Service `camus-live-notify` und eine NetworkPolicy, und das Token ist das Secret `camus-notify` aus
[kustomization.yaml](../deploy/k8s/kustomization.yaml), das nur für einen Cluster auf dem eigenen Rechner gedacht ist;
überall sonst ein eigenes anlegen und dort den Generator streichen:

```bash
kubectl -n camus create secret generic camus-notify --from-literal=token="$(openssl rand -hex 32)"
```

### Active/Passive

In Kubernetes kann der Redaktionsserver als mehrere Replicas laufen, von denen eine arbeitet, der **Leader**, während
die anderen bereitstehen und übernehmen, wenn er ausfällt (Paket `internal/leader`); anderswo tut ein Lease in einem
Bucket dasselbe (siehe *Auf null skaliert*). [deploy/k8s](../deploy/k8s) betreibt zwei:

```yaml
editorial:
  leader:
    lease: camus-editorial     # die Lease (coordination.k8s.io) im Namespace der Pods: welche Replica arbeitet
    service: camus-editorial   # der Service ohne Selektor, der zu ihr führt
```

* **Wer arbeitet.** Die Replicas bewerben sich um die Lease. Der Leader erneuert sie alle 2 Sekunden und richtet den
  Service auf sich aus: der Service hat keinen Selektor, und der Leader schreibt dessen EndpointSlice mit seiner eigenen
  Adresse (`POD_IP`, aus der Downward API) und dem Port von `listen`. Ein Standby baut nichts auf, bis er führt (er kann
  Bildvarianten für den Leader machen, siehe *Replicas, die für den Leader arbeiten*); er beantwortet die Probes
  (lebendig und bereit, damit ein Rollout weitergeht) und jede andere Anfrage mit 503.
  `kubectl -n camus get lease camus-editorial` nennt den Leader.
* **Übergabe.** Ein Leader, der beendet wird (ein Update, ein geleerter Node, ein gelöschter Pod), nimmt keine Anfragen
  mehr an, gibt den laufenden 15 Sekunden, hält die Arbeit im Hintergrund an (das Vorbereiten von Releases, die Anträge,
  die zu ihrer Zeit live gehen: Unfertiges wartet im Store auf den nächsten Leader) und gibt dann die Lease ab: ein
  Standby übernimmt, sobald sein Redaktionsserver gestartet ist (im lokalen Cluster warteten die Redakteure unter 2
  Sekunden). Fällt der Leader dagegen aus, nimmt ein Standby die Lease, sobald sie abgelaufen ist, 15 Sekunden nach der
  letzten Erneuerung. Ein Leader, dessen Container neu startet, nimmt seine Lease sofort wieder.
* **Nie zwei zugleich.** Die Sperren des Redaktionsservers liegen in seinem Prozess. Ein Leader, der die Lease 10
  Sekunden lang nicht erneuern konnte (der API-Server ist nicht erreichbar), hört sofort auf, ohne etwas zu Ende zu
  bringen, und startet als Standby neu; ein Standby nimmt eine Lease erst, wenn er sie 15 Sekunden lang unverändert
  gesehen hat, nach seiner eigenen Uhr. Ein Leader, der länger eingefroren war (ein pausierter Container, eine hängende
  Maschine), weist beim Aufwachen die wartenden Anfragen ab und hört auf; nur seine Arbeit im Hintergrund kann in den
  Millisekunden davor noch einen Schritt tun.
* **Was eine Übernahme verliert:** die Anfragen, die beim Ausfall des Leaders liefen, die Zähler der Login-Drosselung
  und der KI-Unterstützung (sie gelten je Prozess) und die Caches (neu aufgebaut). Die Sitzungen bleiben (`secret.key`
  liegt auf dem Volume oder im Bucket), ebenso die Entwürfe, das Journal, die Aufgaben und was darauf wartet,
  veröffentlicht zu werden oder live zu gehen.
* **Speicher.** Jede Replica mountet dieselben Volumes. Mit mehreren Nodes müssen sie ReadWriteMany sein (siehe oben);
  sonst laufen beide Replicas auf dem Node des Volumes und überstehen seinen Ausfall nicht. Mit dem Arbeitsstand und den
  übrigen Speichern in Buckets (siehe *Der Arbeitsstand in einem Bucket*) gibt es kein Volume zu teilen.
* **Rechte.** Ein Service-Account mit einer Role für die Lease und die EndpointSlice dieses Namens, sonst nichts (siehe
  [editorial.yaml](../deploy/k8s/editorial.yaml)).
* **Überwachung.** `camus.editorial.leader` ist 1 beim Leader und 0 bei einem Standby; der Alert
  `CamusNoEditorialLeader` schlägt an, wenn minutenlang jede Replica nur bereitsteht.
* **kubectl.** `kubectl port-forward svc/camus-editorial` geht bei einem Service ohne Selektor nicht: auf den Pod des
  Leaders weiterleiten. `kubectl exec deploy/camus-editorial` nimmt eine der beiden Replicas; `camus user` geht in
  beiden, sie teilen die Konten.
* **Umstellen** von einem einzelnen Redaktionsserver: er bewirbt sich nicht um die Lease, also vor dem Anwenden auf 0
  skalieren (`kubectl -n camus scale deploy camus-editorial --replicas 0`), sonst arbeiten einen Moment lang zwei. Die
  EndpointSlice, die Kubernetes für den Service anlegte, solange er einen Selektor hatte, bleibt leer zurück:
  `kubectl -n camus delete endpointslice -l endpointslice.kubernetes.io/managed-by=endpointslice-controller.k8s.io,kubernetes.io/service-name=camus-editorial`.

### Replicas, die für den Leader arbeiten

Die Bildvarianten sind der längste Teil einer Veröffentlichung (siehe [*Bildvarianten*](CONCEPTS.de.md#bildvarianten)).
Die Replicas, die bereitstehen, machen sie für den Leader, neben ihm, damit ein Release eher fertig ist (Paket
`internal/workers`). [deploy/k8s](../deploy/k8s) und das Helm-Chart schalten es ein:

```yaml
editorial:
  leader: {lease: camus-editorial, service: camus-editorial}
  workers:
    listen: ":8082"                                    # hier nimmt eine bereitstehende Replica Arbeit an; kein Ingress führt hin
    servers: ["http://camus-editorial-workers:8082"]   # wo der Leader sie findet: ein Headless Service steht für jeden Pod
    token_env: CAMUS_WORK_TOKEN                        # oder token_file: dasselbe Token für alle
    # timeout: 2m                                      # wie lange eine Variante bei einer Replica dauern darf, bevor der Leader sie selbst macht
    # tls: {cert: /certs/tls.crt, key: /certs/tls.key, ca: /certs/ca.crt}   # wie bei live.notify, gegenseitig mit ca auf beiden Seiten
```

* **Wie.** Der Leader schreibt das Release wie bisher in den Release-Store, bis auf seine Varianten, und fragt jede
  Adresse von `servers` (jede Adresse, für die ein Name steht), wer antwortet: den Namen der Replica, die Konfiguration
  ihrer Varianten und wie viele sie zugleich macht (`media.variants.concurrency`). Dann nehmen sich der Leader und die
  Replicas die Varianten eine nach der anderen, der Leader so viele zugleich wie sein eigenes `concurrency`. Eine
  Replica liest das Bild aus dem Release-Store, rechnet es um, legt die Variante dort ab, benannt nach ihrem Hash, und
  antwortet mit dem Hash; das Release schreibt der Leader. Der Release-Store ist der, den sie ohnehin teilen (ein Volume
  oder ein Bucket), über die Leitung geht also nur der Auftrag und der Hash.
* **Wer.** Nur eine Replica, die bereitsteht, nimmt Arbeit an: `listen` verlangt `editorial.leader`, und eine Replica,
  die zum Leader wird, schließt den Port sofort. Die eigene Adresse des Leaders, die der Headless Service ebenfalls
  nennt, antwortet nicht. Eine Replica, deren `media.variants` von denen des Leaders abweichen, bekommt nichts (eine
  Warnung im Log des Leaders): sie machte andere Varianten.
* **Wenn eine ausfällt.** Eine Replica, die nicht antwortet, mit einem Fehler antwortet oder länger als `timeout`
  braucht, bekommt für dieses Release nichts mehr, und der Leader macht die Variante selbst (eine Warnung). Eine doppelt
  gemachte Variante schadet nicht: sie ist dieselbe, unter demselben Hash. Was eine Replica für ein Release ablegte, das
  nie geschrieben wird, entfernt die Garbage Collection nach ihrer Schonfrist.
* **Sicherheit.** Jede Anfrage trägt das Token (`Authorization: Bearer`); in deploy/k8s und im Helm-Chart lässt eine
  NetworkPolicy nur die Redaktions-Pods an den Port. Eine Replica liest den Release-Store und legt Varianten darin ab,
  sonst nichts.
* **Kubernetes.** [editorial.yaml](../deploy/k8s/editorial.yaml) hat den Port `work` (8082) und den Headless Service
  `camus-editorial-workers`; das Token steht im Secret `camus-work`, das
  [kustomization.yaml](../deploy/k8s/kustomization.yaml) mit einem festen Wert erzeugt, nur für den Cluster auf dem
  eigenen Rechner. Überall sonst ein eigenes anlegen und den Generator streichen:

  ```bash
  kubectl -n camus create secret generic camus-work --from-literal=token="$(openssl rand -hex 32)"
  ```

  Im Helm-Chart schaltet `editorial.workers.enabled` (Standard `true`) es, und `editorial.workers.existingSecret` nennt
  ein eigenes Secret (Schlüssel `token`); ohne es legt das Chart eines an und behält es über Upgrades hinweg.
* **Beobachten.** `camus.publish.variants` zählt die Varianten der Releases nach `camus.publish.by` (`self`, `worker`);
  das Log des Leaders nennt die Replicas, die er gefunden hat, und für jedes Release, wie viele Varianten jede gemacht
  hat.
* **Gemessen** im lokalen Cluster (Rancher Desktop, das Image `native`, `concurrency: 2`), der ganze Demo-Inhalt, 1.775
  Varianten: jeder Pod auf eine CPU begrenzt, als hätte jeder eine Maschine für sich: eine Replica machte sie in 106
  Sekunden, zwei in 55 (der Leader 922, die andere 853), und die ganze Veröffentlichung dauerte 78 Sekunden statt 129.
  Wo die Replicas sich die CPUs eines Nodes teilen und der Leader sie nicht ausschöpft, leistet ein höheres
  `media.variants.concurrency` dasselbe: ohne die Grenze, auf den 3 CPUs des einen Nodes, brauchten zwei Replicas 66
  Sekunden und eine 70.

## Beobachtbarkeit (Logs, Metriken, Traces)

Camus schreibt sein Log nach stdout und kann Metriken und Traces mit OpenTelemetry senden (`internal/telemetry`). Nichts
verlässt den Server, solange es nicht konfiguriert ist.

### Log

Eine Zeile JSON pro Ereignis auf stdout, wo Kubernetes, journald und jeder Log-Sammler es abholen (Grafana Alloy nach
Loki, der CloudWatch-Agent, Fluent Bit …). In der Konfiguration:

```yaml
log:
  level: info    # debug | info | warn | error
  format: json   # json | text (zum selbst Lesen)
  access: true   # eine Zeile pro Anfrage; false, wenn der Proxy davor sie schon loggt
  server_timing: false  # true: jede Antwort sagt im Header Server-Timing, wie lange sie gedauert hat (siehe unten)
```

#### Access-Log

Jede Anfrage bekommt eine Zeile `"msg":"request"`, außer den Probes von Kubernetes:

```json
{"time":"…","level":"INFO","msg":"request","method":"GET","host":"blog.example.org","path":"/media/hero.jpg","status":200,
 "ms":0.92,"bytes":5348,"kind":"variant","site":"blog","cache":"hit","referer":"www.google.com","trace_id":"a70d545d…"}
```

| Feld | Bedeutung |
|---|---|
| `kind` | was angefragt wurde: `page`, `asset` (eine Theme-Datei), `media`, `variant` (eine Bildvariante), `sitefile` (robots.txt, Sitemap), `notfound` (die Nicht-gefunden-Seite der Site), `query` (die Abfrage der Seiten, `/-/pages.json`), `api`, `ui`, `auth`, `other` |
| `site` | die Site, die geantwortet hat |
| `cache` | bei Seiten und Theme-Dateien `hit`, `miss` oder `wait` (hat auf eine andere Anfrage gewartet, die dasselbe rendert); bei Bildvarianten `release` (das Release enthält sie), `hit` oder `miss` (jetzt umgerechnet) |
| `user` | wer angemeldet ist (Redaktionsserver) |
| `referer` | der Host der Seite, von der ein Besucher kam, nur der einer anderen Site (eine Suchmaschine, ein Link) |
| `bot` | `true` bei Programmen: Crawler, Link-Vorschauen, Monitore, Health-Checks, curl, Lasttests; erkannt an einem Merkmal im User-Agent oder an einem, der nicht wie der jedes Browsers mit `Mozilla/` beginnt |
| `agent` | der Name des Programms, aus seinem User-Agent ohne die Version (`Googlebot`, `ELB-HealthChecker`, `curl`; `-`, wenn er keinen nennt); nur bei Programmen: von einem Browser wird nichts geloggt |
| `trace_id` | der Trace der Anfrage: jede andere Zeile, die für sie geloggt wird, trägt ihn auch (ein Fehler, Speichern, Publizieren), ebenso ihr Trace in Tempo oder Jaeger |

Das Access-Log enthält keine IP-Adresse und nichts von einem Browser (von einem Programm seinen Namen), vom Referrer nur
den Host. Die Anmeldungen am Redaktionsserver loggen die Adresse des Clients (`login`, `login failed`: Wer einem Angriff
auf die Konten der Redaktion nachgeht, braucht sie); die der Besucher und ihre Formulare nicht (siehe
[*Besucherkonten*](SITES.de.md#besucherkonten)). Jede Anfrage bekommt eine Trace-ID, auch ohne Exporter, und eine, die
mit einem W3C-Header `traceparent` von einem Proxy kommt, setzt dessen Trace fort.

#### Server-Timing

Mit `log.server_timing: true` hat jede Antwort des Servers, die Proben ausgenommen, den Header
[`Server-Timing`](https://www.w3.org/TR/server-timing/), den die Entwicklerwerkzeuge der Browser neben den Zeiten der
Anfrage zeigen: `total`, wie lange der Server brauchte, bevor er zu senden begann, `render`, wie lange er davon
gerendert hat (nur, wo er für diese Anfrage gerendert hat), `cache`, was der Cache getan hat (wie im Access-Log), in
Millisekunden:

```
Server-Timing: total;dur=41.2, render;dur=37.9, cache;desc=miss
```

Was auf einer Seite langsam ist, zeigt sich dort sofort, ohne Trace. Standardmäßig aus: Der Header sagt jedem Besucher
der Live-Sites, was aus dem Cache kam und wie lange eine Seite gebraucht hat; schalte ihn ein, wo nur du hinschaust
(ein Staging-Server, der Redaktionsserver), oder so lange, wie du hinschaust. Die Traces und die Metriken
(OpenTelemetry) messen dasselbe für jede Anfrage, aufbewahrt und zusammengefasst.

#### Audit-Ereignisse

Der Redaktions- und der Audit-Server zeichnen jede Handlung, die Inhalte, Rechte oder den Betrieb ändert, auf, bevor sie
geschieht, und jede Anmeldung: eine Zeile `"msg":"audit"` mit `action` (`request.start`, `content.write`,
`release.activate`, `approval.approved`, `auth.login`, `user.update` …), `actor` (Benutzer, Rollen, wie er sich
angemeldet hat, Sitzung, Adresse), `target`, den Hashes `before` und `after`, `result`, `request` und `details`. Jede
schreibende Anfrage der Redaktions-API beginnt mit `request.start` und endet mit `request.end`; die Ereignisse
dazwischen nennen sie. Was sich nicht aufzeichnen lässt, geschieht nicht: die Anfrage wird abgewiesen. Die Ereignisse
enthalten keine E-Mail-Adresse, keinen Anzeigenamen und kein Passwort, Inhalte nur mit ihrem Hash. Die Befehle des
Terminals (`camus user`, `camus gc -apply`) haben kein eigenes Log und zeichnen nichts auf; ein eigenes Programm, das
`app.Main` ausführt, meldet einen eigenen Rekorder an (`audit.Register`, siehe `internal/audit`), der auch sie
aufzeichnet. Ein Rekorder mit eigener Arbeit, solange ein Server läuft (Lebenszeichen etwa), ist ein `audit.Starter`:
der Redaktions- und der Audit-Server starten ihn. Einer, der den Inhalt des Geschriebenen aufbewahrt
(`audit.ContentKeeper`), bekommt den Inhalt jeder Speicherung, bevor sie aufgezeichnet wird, sodass sich auch die Stände
zwischen zwei Releases wieder lesen lassen: Der Verlauf einer Seite zeigt sie (siehe [*Verlauf einer
Seite*](EDITORIAL.de.md#die-redaktionsoberfläche)). Jede Änderung des Journals geht vorher ins Audit: ein Schreiben, und
jeder Eintrag, den Camus ihm sonst hinzufügt (`journal.record`: die aus einem Workspace übernommenen Änderungen, und wer
einen Konflikt behält). So kann ein Rekorder für das Journal bürgen (`journal.Witness`) und für das Freigabe-Log
(`publish.ApprovalWitness`, der von einem Ereignis noch einmal hört, mit `result: failed`, wo das Freigabe-Log es nicht
aufnehmen kann): Die Vier-Augen-Freigabe entscheidet dann nur nach dem, was es gehört hat.

#### Die Konfiguration beim Start

Jeder Start eines Servers hält seine Konfiguration in `server.start` fest (`details.config`, siehe `config.Record`): die
Datei mit ihrem SHA-256, und jeden Abschnitt der Datei (einen Schlüssel ganz oben: `authz`, `approval`, `listen`, den
Abschnitt eines Pakets) mit seinem Wert, wie die Datei ihn schreibt, vor den Voreinstellungen, und dem SHA-256 dieses
Werts in JSON mit den Schlüsseln der Reihe nach; in `overrides`, was die Kommandozeile oder ihre Variablen statt der
Datei vorgaben (`mode`, `listen`, `live.listen`). Ein Kommentar oder eine andere Schreibweise des YAML ändert den Hash
der Datei, nicht den eines Abschnitts. So zeigt das Log, mit welchen Regeln ein Server lief. Ein Rekorder, der die
Starts aufbewahrt, vergleicht jeden mit dem vorigen desselben Modus (`Record.Changes`) und nennt die geänderten
Abschnitte in `changed`, mit `since`, der Zeit jenes Starts. Der Eintrag hält kein Geheimnis, da die Konfiguration
keines hält (siehe [*Geheimnisse*](SETUP.de.md#sicherheit)).

### Metriken und Traces (OpenTelemetry)

Sie werden über die Umgebungsvariablen von OpenTelemetry konfiguriert, wie es jeder Collector und der OpenTelemetry
Operator erwarten, mit einem Unterschied zur Spezifikation: Ohne Exporter in `OTEL_TRACES_EXPORTER` oder
`OTEL_METRICS_EXPORTER` wird nichts exportiert.

| Variable | |
|---|---|
| `OTEL_TRACES_EXPORTER` | `otlp`, `console` oder `none` (Standard) |
| `OTEL_METRICS_EXPORTER` | `otlp`, `prometheus`, `console` oder `none` (Standard); mehrere mit Kommas: `otlp,prometheus` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | der Collector: Standard `http://localhost:4318` (`:4317` mit grpc); `https://…` mit TLS |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` (Standard) oder `grpc` |
| `OTEL_EXPORTER_OTLP_HEADERS` | was der Collector zum Einlass braucht, etwa `Authorization=Basic …` für Grafana Cloud (aus einem Secret) |
| `OTEL_EXPORTER_PROMETHEUS_HOST`, `OTEL_EXPORTER_PROMETHEUS_PORT` | wo Prometheus `/metrics` abholt: Standard `localhost:9464`, nie der Port der Sites; `0.0.0.0` im Pod |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | welche Anfragen einen Trace bekommen: Standard alle; `parentbased_traceidratio` mit `0.1` jede zehnte |
| `OTEL_METRIC_EXPORT_INTERVAL` | wie oft die Metriken per OTLP rausgehen, in Millisekunden (Standard 60000); an Alloy weniger als eine Minute, denn es schließt eine Verbindung nach einer Minute ohne Anfragen, und ein Versand jede Minute scheitert dann ab und zu mit „broken pipe“ |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | der Service heißt `camus-live`, `camus-editorial` oder `camus-audit`, seine Instanz wie der Host (der Pod) |
| `OTEL_SDK_DISABLED` | `true` schaltet alles ab |

| Metrik | Attribute | |
|---|---|---|
| `http.server.request.duration` (Histogramm, s) | Methode, Status, `camus.site`, `camus.kind` | jede Anfrage außer den Probes |
| `http.server.active_requests` | Methode | Anfragen, die gerade beantwortet werden |
| `camus.cache.requests` | `camus.cache.result` (hit, miss, wait), `camus.kind` | der Cache gerenderter Seiten und Theme-Dateien |
| `camus.cache.entries`, `camus.cache.size` (Bytes), `camus.cache.budget` (Bytes), `camus.cache.evictions` | `camus.cache.name` (pages, variants, releases) | Verdrängungen: das Budget ist aufgebraucht, bei Seiten `cache.max_size` zu klein, bei Varianten `media.variants.memory_cache_bytes` |
| `camus.render.duration` (Histogramm) | `camus.site`, `camus.kind` | Rendern einer Seite (nicht, was aus dem Cache kam) |
| `camus.search.requests` | `camus.site` (`all` in der Redaktionsoberfläche über alle Sites), `camus.search.kind` (page, suggest, editorial), `camus.search.result` (found, none) | die Suchen (siehe [*Suche*](SITES.de.md#suche)) |
| `camus.search.duration` (Histogramm) | `camus.site`, `camus.search.kind` | eine Anfrage ausführen (nicht den Index bauen) |
| `camus.variants.conversion.duration` (Histogramm) | `camus.image.format` | Umrechnen eines Bildes in eine Variante |
| `camus.variants.waiting` | | Umrechnungen, die auf einen Platz warten (`media.variants.concurrency`) |
| `camus.release.checks` | `camus.release.check` (unchanged, switched, failed, refused) | live: die Prüfungen auf ein neues Release; refused: sein Siegel passt nicht, oder es ist früher als das ausgelieferte |
| `camus.release.active` | `camus.release` | live: das Release, das eine Replica ausliefert (Wert 1) |
| `camus.release.notices` | `camus.notice.result` (served, other, failed) | Redaktion: die Mitteilungen eines Release an die Live-Server, eine je Live-Server (siehe *Live-Server erfahren von jedem Release*) |
| `camus.editorial.leader` | | Redaktion, mit `editorial.leader`: 1 beim Replikat, das arbeitet, 0 bei einem, das bereitsteht |
| `camus.tls.certificate.expires` (s) | `camus.tls.certificate` (seine Datei) | wann jedes Zertifikat von TLS abläuft, das ein Server zeigt, in Sekunden seit 1970 (`tls.certs`, `tls.acme`, `live.notify.tls`, siehe *HTTPS*) |
| `camus.publish.preparation.duration` (Histogramm) | `camus.publish.kind`, `camus.publish.result` | Vorbereiten eines Releases: seine Varianten, Schreiben, Live-Schalten |
| `camus.publish.preparations` | `camus.publish.kind`, `camus.publish.result` (ok, failed) | vorbereitete Releases, beim Start des Servers für jede Art von 0 an gezählt (damit die erste, die fehlschlägt, in `increase()` erscheint) |
| `camus.publish.preparations.queued` | | wartende oder laufende Vorbereitungen |
| `camus.publish.variants` | `camus.publish.by` (self, worker) | Bildvarianten der Releases, vom Leader gemacht oder von einer bereitstehenden Replica (siehe *Replicas, die für den Leader arbeiten*) |
| `camus.publish.scheduled` | `camus.publish.result` (live, missed) | Änderungen mit Zeitpunkt, deren Zeitpunkt kam (siehe [*Zeitgesteuertes Veröffentlichen*](CONCEPTS.de.md#zeitgesteuertes-veröffentlichen)) |
| `camus.publish.scheduled.delay` (Histogramm, s) | | wie lange nach seinem Zeitpunkt ein Antrag live ging |
| `camus.auth.logins` | `camus.auth.result` (success, failed, throttled, refused), `camus.auth.via` | Anmeldungen |
| `camus.ai.requests`, `camus.ai.duration`, `camus.ai.tokens` | `camus.ai.function`, `camus.ai.result`, `camus.ai.model`, `camus.ai.tier`, `camus.ai.direction` | die KI-Unterstützung |
| `camus.mail.messages` | `camus.mail.kind` (invitation, registration, approval, notification, password, signin, through, address, subscription, announcement, newsletter, form, form-copy, form-confirm, test; Redaktion: request, decision, task, catalog, overwritten, digest, password, through), `camus.mail.result` (sent, refused, failed, logged) | jede E-Mail: refused, der Mailserver hat den Empfänger endgültig abgelehnt; logged, ohne `mail.smtp` |
| `camus.visitor.forms` | `camus.site`, `camus.visitor.form` (register, subscribe, forgot, link, through, form), `camus.visitor.result` (accepted, bot, expired, noscript, throttled, limited, invalid, full, pending) | live: die Formulare der Besucher; bot, expired und noscript hat der Schutz vor Programmen abgewiesen, limited sind Formulare an eine Adresse, die schon genug E-Mails bekam (beantwortet, als wären sie angenommen), full Formulare an eine Formularseite, die keine Einträge mehr annimmt, pending Einträge, die auf die Bestätigung ihrer Adresse warten (angenommen erst damit) |
| `camus.visitor.logins` | `camus.site`, `camus.visitor.result` (success, failed, throttled, pending) | live: die Anmeldungen der Besucher (siehe [*Besucherkonten*](SITES.de.md#besucherkonten)) |
| `camus.analytics.views`, `camus.analytics.visits` | `camus.site`; die Aufrufe auch `camus.analytics.device` (desktop, mobile, tablet) | live: die Seitenaufrufe und die Besuche, wie die Besucherstatistik sie zählt (mit `analytics.dir`, siehe [*Besucherstatistik*](SITES.de.md#besucherstatistik)) |
| `camus.analytics.events` | `camus.site`, `camus.analytics.event` (download, subscribe, form, comment, register, sign-in, outbound) | live: die geöffneten Dateien der Sites, die angenommenen Formulare der Besucher und die Links zu anderen Sites, denen gefolgt wurde (mit dem Skript der Site) |
| `camus.analytics.posing` | `camus.site` | live: die Anfragen nach Seiten und Dateien, die als Programme ausgelassen wurden, die sich als Browser ausgeben (ohne `Accept-Language`, oder ohne `Sec-Fetch-Mode: navigate`, wo der Browser es schickt); steigt sie, während die Aufrufe fallen, lässt ein Proxy vor den Live-Servern diese Header weg |
| `camus.analytics.visitors`, `camus.analytics.bounces` | `camus.site` | Redaktion: die Besucher jeder Site heute bisher, und die davon, die von keiner Seite weitergingen; aus den Zählungen aller Live-Server, gelesen, wenn die Metriken abgeholt werden, höchstens einmal in der Minute, zurück auf 0, wenn in der Zeitzone der Site ein Tag beginnt |
| `camus.analytics.goal.visitors` | `camus.site`, `camus.analytics.goal` | Redaktion: die Besucher von heute, die ein Ziel der Site erreicht haben |
| `camus.subscriptions` | `camus.site`, `camus.subscription.rhythm` (soon, weekly) | Redaktion: die Abos der Übersichten (siehe [*E-Mail-Abos*](SITES.de.md#e-mail-abos)) |
| `camus.announcements.queued`, `camus.announcements.age` (s) | | Redaktion: die E-Mails mit neuen Einträgen im Postausgang, und wie lange die älteste schon wartet |
| `camus.newsletter.failed` | `camus.site` | Redaktion: die Artikel von Newslettern, deren E-Mail sich nicht erstellen lässt (ihre Seite rendert nicht); sie warten, die anderen gehen raus |
| `camus.mail.queued`, `camus.mail.age` (s) | | Redaktion: die E-Mails an die Leute der Redaktion in ihrer Warteschlange (siehe [*E-Mails an die Redaktion*](SETUP.de.md#e-mails-an-die-redaktion)), und wie lange die älteste schon wartet |
| `camus.plugin.events` | `camus.plugin`, `camus.plugin.event`, `camus.plugin.result` (delivered, retried, failed) | Redaktion: die Ereignisse an die Plugins (siehe [*Plugins*](HANDBOOK.de.md#plugins)) |
| `camus.plugin.actions` | `camus.plugin`, `camus.plugin.action`, `camus.plugin.result` (ok, failed) | Redaktion: die gestarteten Aktionen |
| `camus.plugin.checks` | `camus.plugin`, `camus.plugin.result` (answered, failed) | Redaktion: die Anfragen der Prüfungen der Plugins vor einem Release (siehe [*Prüfungen vor einem Release*](PLUGINS.de.md#prüfungen-vor-einem-release)); eine, die fehlschlug, hielt das Release auf |
| `camus.plugin.events.waiting`, `camus.plugin.events.failed`, `camus.plugin.up` | `camus.plugin` | Redaktion: die Ereignisse, die auf ein Plugin warten, und die, die es nicht annahm; 1, solange es antwortet (`up` auch auf den Live-Servern, für die Plugins mit `live: true`) |
| `camus.plugin.functions` | `camus.plugin`, `camus.plugin.function`, `camus.plugin.result` (answered, kept, stale, none) | Live und Vorschau: die Aufrufe der Funktionen der Plugins aus den Templates (siehe [*Funktionen und Routen auf den Live-Servern*](PLUGINS.de.md#funktionen-und-routen-auf-den-live-servern)) |
| `camus.plugin.requests` | `camus.plugin`, `camus.plugin.result` (answered, limited, busy, failed) | Live: die Anfragen der Besucher an die Routen der Plugins |
| `camus.store.duration` (Histogramm, s) | `camus.store` (releases, visitors, search.statistics, analytics, drafts …), `camus.store.service` (s3, azblob, gs, dir), `camus.store.operation` (get, put, list …), `camus.store.result` (ok, failed) | jeder Zugriff auf einen Speicher in einem Bucket und auf Besucher und Statistiken in einem Verzeichnis (siehe *Objektspeicher*); failed: ein Fehler, keine Antwort wie „nicht gefunden“ |
| `go.*` | | die Go-Laufzeit: Speicher, Goroutinen, Garbage Collection |

Prometheus schreibt Unterstriche statt der Punkte und hängt die Einheit an: `http_server_request_duration_seconds`,
`camus_cache_requests_total`. Ein Trace enthält einen Span für die Anfrage (`GET page`, `GET variant`, `POST api` …),
darin einen pro Phase der Pipeline (`phase authz` bis `phase render`; jede umschließt die folgenden, ihre eigene Zeit
ist der Rest), `convert image` für eine Variante, die für die Anfrage entsteht, `publish` und `prepare release` (im
Hintergrund, verknüpft mit der Anfrage, die es angestoßen hat) und `ai translate` usw. für den KI-Dienst.

Was sich zu beobachten lohnt: `readyz` der Live-Server, der Anteil an 5xx und das 95. Perzentil von
`http.server.request.duration` pro Site, `camus.release.checks` mit `failed` und Replicas, deren `camus.release.active`
länger als ein paar Poll-Intervalle abweicht, `camus.release.notices` mit `failed`, `camus.cache.evictions`,
`camus.variants.waiting`, fehlgeschlagene Vorbereitungen, eine Häufung von `camus.auth.logins` oder
`camus.visitor.logins` mit `failed` oder `throttled`, `camus.mail.messages` mit `failed`, ein `camus.announcements.age`
oder `camus.mail.age` über einer Stunde, ein `camus.newsletter.failed` über 0, ein `camus.plugin.up` von 0 oder ein
`camus.plugin.events.failed` über 0, `camus.store.duration` mit `failed` oder langsam und eine Häufung von
`camus.visitor.forms` mit `limited` (jemand schickt Formulare mit fremden Adressen, um deren Postfächer zu fluten). Und
von außen, ob die Sites überhaupt antworten (siehe *Die Sites von außen*).

#### Prometheus statt OTLP

Mit `OTEL_METRICS_EXPORTER=prometheus` und `OTEL_EXPORTER_PROMETHEUS_HOST=0.0.0.0` holt ein eigenes Prometheus die
Metriken an Port 9464 ab; ein Redaktions- und ein Live-Server auf einem Host brauchen zwei Ports. Dashboard und Alerts
(unten) passen auch dazu, sobald das Label `job` der Dienst ist (`camus-editorial`, `camus-live`) wie über OTLP: Sie
finden die Dienste von Camus über `target_info`. In Kubernetes mit dem Prometheus Operator (kube-prometheus-stack)
erledigt das Helm-Chart alles mit `metrics.enabled` (siehe *Helm-Chart*): den Port `metrics`, einen PodMonitor, der die
Jobs so benennt, die Alerts als PrometheusRule und die Dashboards für den Sidecar von Grafana.

### Grafana: Dashboard, Alerts und Alloy

[deploy/monitoring](../deploy/monitoring) enthält, was Grafana braucht, um Camus zu zeigen, auf diesem Rechner, in einem
Kubernetes-Cluster und auf einer VM:

| Datei | |
|---|---|
| [grafana/camus.json](../deploy/monitoring/grafana/camus.json) | das Dashboard *Camus*: ob die Sites von außen antworten und welche Zertifikate sie dort zeigen, Anfragen nach Site und Art, Fehler und Dauer, der Cache und wie viel seines Budgets er belegt, das Rendern, Bildkonvertierungen, das Release jedes Live-Servers, die Mitteilungen an sie, Publizieren und die Anträge mit Zeitpunkt, Anmeldungen, welches Replikat des Redaktionsservers arbeitet, die Zertifikate, die Speicher, die Plugins mit ihren Funktionen und Routen, die KI-Unterstützung, die Suche, die E-Mails an die Redaktion und die Newsletter-Artikel, die nicht rausgehen können, die Go-Laufzeit sowie Warnungen, Fehler und fehlgeschlagene Anfragen aus dem Log; jedes Release, das live ging, ist eine Marke über alle Panels (Schalter *Releases*); seine Variablen wählen die Datenquellen, die Dienste und die Sites |
| [grafana/camus-visitors.json](../deploy/monitoring/grafana/camus-visitors.json) | das Dashboard *Camus visitors*: die Besuche, Besucher und Ziele der Sites aus den Metriken, die Seitenaufrufe, Seiten und Quellen aus dem Access-Log (siehe *Besucher in Grafana*) |
| [alerts.yaml](../deploy/monitoring/alerts.yaml) | die Alerts, eine Regeldatei von Prometheus (siehe unten) |
| [compose.yaml](../deploy/monitoring/compose.yaml) | Grafana mit Prometheus, Tempo und Loki auf diesem Rechner (das Image `grafana/otel-lgtm`), mit Dashboard und Alerts |
| [kustomization.yaml](../deploy/monitoring/kustomization.yaml), [config.alloy](../deploy/monitoring/config.alloy) | dasselbe im lokalen Cluster, mit Grafana Alloy, das das Log der Pods nach Loki bringt und die Adressen aus [sites.yaml](../deploy/monitoring/sites.yaml) abfragt (siehe *Die Sites von außen*) |
| [vm/](../deploy/monitoring/vm) | Alloy auf einer VM: das Log aus dem Journal, Metriken und Traces, die Platten, die Adressen aus `sites.yaml`; an Grafana Cloud oder an ein eigenes Grafana |

**Auf diesem Rechner:**

```bash
docker compose -f deploy/monitoring/compose.yaml up -d
OTEL_TRACES_EXPORTER=otlp OTEL_METRICS_EXPORTER=otlp OTEL_METRIC_EXPORT_INTERVAL=5000 go run ./cmd/camus -config configs/camus.yaml
```

Dann zeigt http://localhost:3000/d/camus das Dashboard, *Explore* die Traces (Tempo, Service `camus-editorial`) und die
Metriken. Das Log bleibt im Terminal: Die Log-Panels füllen sich im Cluster und auf einer VM, wo Alloy es einsammelt.
`docker compose -f deploy/monitoring/compose.yaml down -v` entfernt alles samt den gespeicherten Daten.

**Im lokalen Cluster** (siehe *Kubernetes*) bekommt das Monitoring einen eigenen Namespace, und Camus wird mit einem
Overlay angewendet, das die Variablen setzt (OTLP an Alloy):

```bash
kubectl --context rancher-desktop apply -k deploy/monitoring
kubectl --context rancher-desktop apply -k deploy/monitoring/camus   # statt deploy/k8s
```

Grafana liegt unter http://grafana.localtest.me/d/camus (wo der Router den Namen nicht auflöst, kommt er wie die
anderen in `/etc/hosts`): Ansehen und Explore darf jeder, Ändern nur der Admin (admin/admin). Der Pod `lgtm` braucht
etwa 1,5 GB Speicher. Alloy liest das Log der Pods im Namespace `camus` über die API von Kubernetes, mit dem Dienst
(`camus-live`, `camus-editorial`) wie in Metriken und Traces und mit dem Level als Label; die Trace-ID wird zu
Structured Metadata, so führt eine Zeile zu ihrem Trace und ein Trace zu seinen Zeilen. `kubectl apply -k deploy/k8s`
nimmt die Variablen wieder weg, `kubectl delete -k deploy/monitoring` das Monitoring. Gedacht ist es zum Anschauen von
Camus, nicht für den Betrieb (ein Pod, keine Hochverfügbarkeit): Ein Cluster im Betrieb nimmt das Helm-Chart
`k8s-monitoring` von Grafana oder Grafana Cloud, und `config.alloy`, Dashboard und Alerts kommen dorthin.

**Auf einer VM** mit den systemd-Units `camus-live` und `camus-editorial` liest Alloy auf demselben Rechner deren
Journal, nimmt an, was Camus an `localhost:4318` schickt, misst die Platten und schickt alles an Grafana Cloud (die
kostenlose Stufe reicht für die Site eines Vereins) oder an ein eigenes Grafana. Mit Alloy aus den Paketen von Grafana
(siehe dessen Dokumentation) und `deploy/monitoring/vm` auf die VM kopiert:

```bash
sudo install -m 0644 vm/config.alloy /etc/alloy/config.alloy
sudo install -m 0644 vm/sites.yaml /etc/alloy/sites.yaml        # die Adressen der eigenen Sites statt der Beispiele
sudo install -m 0640 -g alloy vm/alloy.env /etc/default/alloy   # mit Endpunkten und Token
sudo usermod -aG systemd-journal alloy                          # um das Journal zu lesen
for unit in camus-live camus-editorial; do
  sudo install -D -m 0644 vm/otel.conf /etc/systemd/system/$unit.service.d/otel.conf
done
sudo systemctl daemon-reload && sudo systemctl enable alloy
sudo systemctl restart alloy camus-live camus-editorial
```

Unter Amazon Linux, RHEL und Fedora liegt die Umgebung von Alloy in `/etc/sysconfig/alloy` statt in `/etc/default/alloy`
(`systemctl cat alloy` nennt sie); dort kommt Alloy mit `dnf install alloy` aus dem Repository `rpm.grafana.com`.

In Grafana Cloud wird das Dashboard unter *Dashboards, New, Import* importiert, die Alerts als Grafana-managed Rules
unter *Alerting, Alert rules, Import* (oder mit dem Befehl am Anfang von `alerts.yaml` und dem Token eines Service
Accounts). Die Metriken des Rechners kommen mit dem Job `integrations/unix`, den auch die Linux-Integration von Grafana
Cloud zeigt.

#### Die Sites von außen

Alles, was Camus misst, kommt aus Camus selbst: Fallen DNS, Load Balancer, CDN, Ingress oder das Zertifikat davor aus,
sehen seine Metriken gesund aus, während kein Besucher eine Site erreicht. Deshalb fragt Alloy alle 30 Sekunden jede
Adresse einer Liste, `sites.yaml`, ab, wie ein Besucher es täte (die Komponente `prometheus.exporter.blackbox`): ob sie
nach Weiterleitungen mit 2xx antwortet (`probe_success`), mit welchem Status (`probe_http_status_code`), wie schnell und
bis wann das Zertifikat hält, das sie zeigt (`probe_ssl_earliest_cert_expiry`), alles mit dem Job `camus-sites` und dem
Namen der Adresse als `instance`. Das Dashboard zeigt sie in der Zeile *Sites from outside*, die Alerts
`CamusSiteUnreachable` und `CamusSiteCertificateExpiring` überwachen sie. Eine Zeile pro Adresse:

```yaml
- name: www.example.org
  address: https://www.example.org/
```

Eine neue Site braucht eine eigene Zeile; Alloy liest die Datei neu, wenn sie sich ändert. Auf einer VM ist es
`/etc/alloy/sites.yaml` ([vm/sites.yaml](../deploy/monitoring/vm/sites.yaml) enthält Beispiele); eine VM, die aus ist,
fragt nichts ab, dann meldet sich `CamusSilent`. Im lokalen Cluster nennt [sites.yaml](../deploy/monitoring/sites.yaml)
die Demo-Sites und den Redaktionsserver, und weil `*.localtest.me` in einem Pod auf 127.0.0.1 führt, gehen die Anfragen
über Traefik als Proxy (`proxy_url` in `config.alloy`); ein Cluster im Betrieb lässt das weg. Noch besser ist ein Ort
draußen: Das Synthetic Monitoring von Grafana Cloud fragt von mehreren Orten der Welt ab, und mit Checks des Jobs
`camus-sites` nehmen Dashboard und Alerts auch dessen Ergebnisse.

#### Alerts

[alerts.yaml](../deploy/monitoring/alerts.yaml) ist eine Regeldatei von Prometheus: Prometheus lädt sie (`rule_files`),
Mimir und Grafana Cloud mit `mimirtool rules load`, Grafana als Grafana-managed Rules über seine API (compose.yaml und
der Cluster tun das von selbst). Wohin sie gehen (E-Mail, Chat), steht in den Contact Points von Grafana: über seine
Notification Policies, oder für die Regeln eines Imports mit dem Header
`X-Grafana-Alerting-Notification-Settings: {"receiver": "<contact point>"}` dieser API (der Contact Point muss vorher
bestehen); `severity` ist `critical`, `warning` oder `info`.

| Alert | Schwere | Wann |
|---|---|---|
| `CamusSilent` | critical | ein Dienst von Camus schickt seit fünf Minuten keine Metriken: er ist aus oder erreicht den Collector nicht |
| `CamusSiteUnreachable` | critical | eine Adresse aus `sites.yaml` antwortet seit drei Minuten nicht von außen (siehe *Die Sites von außen*) |
| `CamusNoEditorialLeader` | critical | jedes Replikat des Redaktionsservers steht bereit, keines arbeitet (`editorial.leader`) |
| `CamusServerErrors` | warning | mehr als 5 % der Anfragen an eine Site enden fünf Minuten lang mit 5xx |
| `CamusSlowPages` | warning | das 95. Perzentil der Seiten einer Site liegt eine Viertelstunde lang über einer Sekunde |
| `CamusReleaseChecksFailing` | critical | ein Live-Server kann den Release-Store nicht lesen, eine Veröffentlichung erreicht ihn also nicht |
| `CamusReleaseRefused` | critical | ein Live-Server lehnt ab, was der Release-Store live schaltet: sein Siegel passt nicht, oder es ist früher als das ausgelieferte; am Redaktionsserver vorbei geschrieben, oder mit einem anderen Schlüssel gesiegelt |
| `CamusReplicasDisagree` | warning | die Live-Server liefern seit einer Viertelstunde verschiedene Releases aus |
| `CamusStoreFailing` | warning | mehr als 5 % der Zugriffe auf einen Speicher schlagen zehn Minuten lang fehl: Zugangsdaten, Rechte, der Dienst, das Netz, eine volle Platte |
| `CamusStoreSlow` | warning | Lesen und Schreiben einzelner Objekte eines Speichers dauert eine Viertelstunde lang im 95. Perzentil länger als eine Sekunde |
| `CamusLiveNoticesFailing` | warning | eine Stunde lang hat kein Live-Server die Mitteilung eines neuen Release angenommen (`live.notify`): Sie wechseln erst, wenn sie das nächste Mal nachsehen, und die Ereignisse der Plugins warten |
| `CamusPublishFailed` | warning | die Vorbereitung eines Release ist fehlgeschlagen |
| `CamusScheduledPublishMissed` | warning | Änderungen mit Zeitpunkt sind nicht zu ihm live gegangen (veraltet, oder von den Prüfungen abgelehnt) |
| `CamusPluginDown` | warning | ein Plugin antwortet seit zehn Minuten nicht: Seine Ereignisse warten, seine Aktionen schlagen fehl; auf den Live-Servern geben seine Funktionen die Antwort davor oder nichts, seine Routen schlagen fehl |
| `CamusPluginEventsFailed` | warning | ein Plugin hat Ereignisse nicht angenommen; sie warten unter *Plugins* darauf, erneut gesendet oder verworfen zu werden |
| `CamusLoginsFailing` | warning | mehr als 20 fehlgeschlagene oder gedrosselte Anmeldungen in zehn Minuten: geratene Passwörter, oder ein Identitätsdienst, der versagt |
| `CamusVisitorLoginsFailing` | warning | dasselbe für die Besucher einer Site |
| `CamusMailFailing` | warning | drei oder mehr E-Mails einer Art ließen sich in einer halben Stunde nicht an den Mailserver übergeben |
| `CamusAnnouncementsStuck` | warning | eine E-Mail der Abos wartet seit mehr als einer Stunde im Ausgang |
| `CamusEditorMailStuck` | warning | eine E-Mail an die Redaktion (eine Anfrage zur Entscheidung, eine Entscheidung, eine Aufgabe) wartet seit über einer Stunde in ihrer Warteschlange |
| `CamusNewsletterArticleWaiting` | warning | die E-Mail eines Newsletter-Artikels ließ sich eine halbe Stunde lang nicht erstellen; er wartet, die anderen gehen raus |
| `CamusMailboxFlooding` | info | mehr als 20 Formulare einer Site in einer Stunde nannten Adressen, die schon genug E-Mails bekamen |
| `CamusCacheTooSmall` | info | der Seiten-Cache verdrängt mehr als 10 Einträge pro Minute (`cache.max_size`) |
| `CamusVariantsBacklog` | info | mehr als 10 Bildkonvertierungen warten seit einer Viertelstunde |
| `CamusDiskFilling` | warning | weniger als 10 % frei auf einer Platte der VM oder einem Volume des Clusters |
| `CamusCertificateExpiring` | warning | ein Zertifikat, das ein Server zeigt, läuft binnen zwei Wochen ab: Es wurde nicht erneuert, oder seine neuen Dateien ergeben keines |
| `CamusSiteCertificateExpiring` | warning | das Zertifikat, das eine Adresse aus `sites.yaml` den Besuchern zeigt (das des Load Balancers, des CDN oder des Ingress), läuft binnen zwei Wochen ab |

Ob die Sites aus dem Internet erreichbar sind, sieht kein Alert von innen: Das leistet eine Prüfung von außen (Synthetic
Monitoring von Grafana Cloud, der Blackbox-Exporter, ein Uptime-Dienst).

### Besucher in Grafana

Neben der Statistik in der Redaktionsoberfläche (siehe [*Besucherstatistik*](SITES.de.md#besucherstatistik)) zeigt das
Dashboard *Camus visitors* ([grafana/camus-visitors.json](../deploy/monitoring/grafana/camus-visitors.json), unter
`/d/camus-visitors` neben dem Dashboard *Camus*) die Besucher der Sites in Grafana, aus zwei Quellen. Keine braucht
Cookies, ein Skript in den Seiten oder einen fremden Dienst, und keine speichert etwas, was auf eine Person zeigt.

**Die Metriken der Besucherstatistik** (mit `analytics.dir`; ihre Namen unter *Metriken und Traces*). Für den
gewählten Zeitraum zeigt das Dashboard

* die begonnenen Besuche, die Seiten pro Besuch, die geöffneten Dateien und die gesendeten Formulare, die die
  Live-Server zählen;
* die Besucher heute und die Absprungrate heute, die der Redaktionsserver aus den Zählungen aller Live-Server meldet,
  bis zu zwei Minuten verzögert: Besucher lassen sich nicht addieren (wessen Aufrufe zwei Replikate erreichen, zählt
  einmal), also kann sie nur der Server zählen, der alle liest;
* die Besuche im Verlauf nach Site, die Besucher von heute nach Site (sie steigen über den Tag und fallen auf 0, wenn in
  der Zeitzone der Site ein Tag beginnt) und die Besucher pro Tag (das Meiste, was der Redaktionsserver an einem Tag in
  UTC zählte; für eine Site in einer anderen Zeitzone kann ein Tag davon das Ende ihres Tages davor zeigen);
* die Ziele von heute mit ihren Besuchern und ihrer Konversionsrate (siehe
  [*Besucherstatistik*](SITES.de.md#besucherstatistik)), die geöffneten Dateien und die gesendeten Formulare nach Site
  und Art, und die Seitenaufrufe nach Gerät.

Die Metriken nennen keine Seite, keine Datei und keine Quelle, damit es je Site eine Handvoll Zeitreihen bleiben:
welche Seiten, woher die Besucher kamen und die Kampagnen stehen in der Redaktionsoberfläche und, darunter, im
Access-Log. Mit einem Redaktionsserver in Aktiv/Passiv meldet nur der aktive die Besucher; das Dashboard nimmt den
größeren Wert, wo es für einen Moment beide taten.

#### Das Access-Log in Loki

Ein Seitenaufruf ist eine Anfrage an einen Live-Server (`camus-live`; die Variable *Service* nimmt den Redaktionsserver
hinzu) nach einer Seite (`kind` `page`) mit `GET`, beantwortet mit `200` oder `304`, von einem Menschen: Programme
(`bot`: Crawler, Link-Vorschauen, Monitore, Health-Checks) bleiben außen vor; ein Panel zeigt, wie viele es waren, eine
Tabelle, welche. Das Access-Log enthält keine IP-Adresse und nichts von einem Browser, vom Referrer nur den Host, daher
zählt dieser Teil Seitenaufrufe, keine Besucher. Für den gewählten Zeitraum zeigt er

* die Seitenaufrufe, die aufgerufenen Seiten, die Aufrufe, die von einer anderen Site kamen, und die Anfragen nach
  Seiten, die es nicht gibt;
* die Seitenaufrufe im Verlauf nach Site, Menschen gegen Programme und die Seitenaufrufe pro Tag (Tage in UTC);
* die meistaufgerufenen Seiten, die Sites, deren Links Besucher brachten, die Adressen, die es nicht gibt (ein Link
  zum Korrigieren, eine Weiterleitung zum Einrichten), wo die Besucher von anderen Sites hereinkamen, und die
  Programme mit Namen (`agent`).

Er braucht das Access-Log (`log.access: true`, die Vorgabe) in Loki, wohin Alloy es im Cluster und auf einer VM bringt
(mit compose.yaml auf diesem Rechner bleibt das Log im Terminal), und für die Variable *Site* die Metriken. Was ein CDN
oder ein Cache vor Camus beantwortet, erreicht Camus nicht und wird von keinem gezählt. Wie weit das Dashboard
zurückreicht, bestimmen Prometheus und Loki: Der kostenlose Tarif von Grafana Cloud hält das Log 14 Tage, ein eigenes
Loki so lange wie eingestellt (`retention_period`).
