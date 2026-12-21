# Camus-Operator: Camus auf Kubernetes mit eigenen Ressourcen

[English](OPERATOR.md) · **Deutsch**

> **Status: Konzept.** Nichts davon ist umgesetzt. Dieses Dokument beschreibt einen Operator, der neben dem Helm-Chart
> erledigt, was Kubernetes für Camus tun muss und heute nur von Hand tut: die Hosts der Sites am Ingress, mit ihren
> Zertifikaten, und die Plugins in eigenen Deployments; später die Installation selbst. Es zieht die Grenze zwischen
> dem, was Kubernetes verwaltet, und dem, was Camus verwaltet, und sagt, warum Sites, Themes und Erweiterungen auf der
> Seite von Camus bleiben.

## Inhalt

1. [Ziel](#1-ziel)
2. [Was es heute gibt](#2-was-es-heute-gibt)
3. [Grundsätze](#3-grundsätze)
4. [Die Ressourcen](#4-die-ressourcen)
5. [CamusHosts: die Hosts der Sites](#5-camushosts-die-hosts-der-sites)
6. [CamusPlugin: ein Plugin in einem eigenen Deployment](#6-camusplugin-ein-plugin-in-einem-eigenen-deployment)
7. [Camus: die Installation als Ressource](#7-camus-die-installation-als-ressource)
8. [Was Camus dafür braucht](#8-was-camus-dafür-braucht)
9. [Der Operator selbst](#9-der-operator-selbst)
10. [Stufen](#10-stufen)
11. [Was bewusst nicht kommt](#11-was-bewusst-nicht-kommt)
12. [Offene Entscheidungen](#12-offene-entscheidungen)

## 1. Ziel

Wer Camus auf Kubernetes betreibt, soll nicht von Hand tun müssen, was sich ohnehin aus Camus ergibt:

* **Eine neue Site ist erreichbar.** Ein Administrator legt unter **Sites** eine Site mit ihren Hosts an oder gibt
  einer Sprache eigene Hosts; der Ingress leitet die Hosts zu den Live-Servern, und cert-manager holt ihre
  Zertifikate, ohne `helm upgrade` und ohne Terminal. Der Administrator sieht unter **Sites**, ob das Zertifikat jedes
  Hosts da ist, und warum nicht.
* **Ein Plugin läuft mit wenigen Zeilen als Dienst.** Eine Ressource nennt das Image des Plugins; der Operator legt
  Deployment, Service, Token und Network Policy an, und die Server von Camus übernehmen das Plugin ohne Neustart.
* **Kubernetes sagt, wie es Camus geht.** `kubectl get camushosts,camusplugins` zeigt, was wartet und was fehlschlägt,
  wie es die Ressourcen von Kubernetes tun, für die Werkzeuge, die einen Cluster beobachten.

Der Operator ist eine Wahl: Das Helm-Chart bleibt der Weg, Camus zu installieren, und funktioniert ohne ihn.

## 2. Was es heute gibt

* **Das Helm-Chart** (`deploy/helm/camus`) installiert den Redaktionsserver (aktiv/passiv mit einem Lease), die
  Live-Server (mit dem Autoscaler), die Volumes oder Buckets, die Ingresses, die Tokens der Benachrichtigungen und der
  Worker und das Monitoring. Die Dateien in `deploy/k8s` tun dasselbe mit Kustomize.
* **Die Hosts der Sites** stehen im Site-Store, den die Administratoren in der Oberfläche ändern. Das Chart sieht sie
  nicht: `ingress.live.hosts` wiederholt sie, und jeder neue Host braucht ein `helm upgrade`. Ohne die Liste nimmt der
  Live-Ingress jeden Host, den kein anderer Ingress nimmt; das passt zu einer neuen Site, aber nicht zu HTTPS: Ein
  Zertifikat nennt seine Hosts (siehe *HTTPS am Ingress* unter [*Helm-Chart*](OPERATIONS.de.md#helm-chart)).
* **Ein Plugin als Dienst** ist ein Deployment von Hand ([PLUGINS.de.md](PLUGINS.de.md)), sein Token ein Secret, das
  das Plugin und die Server von Camus lesen, und ein Eintrag in `config.plugins`. Die Server lesen ihre Plugins beim
  Start: Ein neues Plugin startet die Redaktions- und die Live-Pods mit dem Upgrade neu.
* **Sites, Themes, Erweiterungen und Sprachpakete** sind Inhalt: in der Oberfläche oder in Git geändert, mit der
  Freigabe veröffentlicht, wo eine verlangt ist, im Audit festgehalten, im Papierkorb aufbewahrt. Sie brauchen nichts
  von Kubernetes.

## 3. Grundsätze

* **Camus entscheidet, was Inhalt ist, Kubernetes, was läuft.** Die Sites, Themes, Erweiterungen, Sprachpakete,
  Benutzer und Gruppen bleiben in Camus, mit dem Veröffentlichen, den Freigaben, dem Audit und dem Papierkorb. Der
  Operator verwaltet, was im Cluster läuft: Routen, Zertifikate, die Deployments der Plugins, später die Installation.
* **Alles hat einen Ort.** Nichts steht an zwei Stellen, die einander widersprechen können. Die Hosts stehen im
  Site-Store, und der Ingress folgt ihnen; die Einstellungen einer Site für ein Plugin stehen in ihrer Definition, und
  die Ressource des Plugins sagt nur, wie es läuft.
* **Camus sagt Bescheid, der Operator handelt.** Der Redaktionsserver schreibt, was der Cluster wissen muss, in eine
  ConfigMap, und der Operator liest sie. Camus bekommt in der Kubernetes-API keine Rechte über sein Lease und seinen
  EndpointSlice hinaus, die es schon hat, und zwei ConfigMaps. Es braucht auch keinen Operator: Was immer die ConfigMap
  liest, kann die Arbeit des Operators tun, ein Skript oder ein GitOps-Werkzeug.
* **Optional.** CRDs zu installieren verlangt die Rechte eines Administrators des Clusters, die viele nicht haben, die
  Camus betreiben (ein Namespace, ein kleines k3s). Das Chart bleibt ohne den Operator vollständig.
* **Nichts, was die Redakteure tun, wartet auf den Operator.** Ist er weg, bleiben die Routen und die Plugins, wie sie
  sind, und er holt nach, sobald er zurück ist.
* **Für alle.** Der Operator weiß nichts von einer bestimmten Nutzung von Camus: Ein Programm, das auf Camus aufbaut,
  ist ein anderes Image und weitere Konfiguration.

## 4. Die Ressourcen

API-Gruppe `camus.io`, Version `v1alpha1`; jede Ressource liegt im Namespace ihrer Installation.

| Ressource | was der Operator daraus macht | Stufe |
|---|---|---|
| `CamusHosts` | einen Ingress (oder eine HTTPRoute der Gateway API) für die Hosts der Sites und ein Zertifikat von cert-manager für jeden | 2 |
| `CamusPlugin` | Deployment, Service, Token, NetworkPolicy und Autoscaler eines Plugins und seine Anmeldung bei den Servern | 2 |
| `Camus` | die Installation: was das Chart heute anlegt, und ein eigenes `CamusHosts` | 3 |

Stufe 1 ist der Teil von Camus (siehe 8). Die Ressourcen der Stufe 2 arbeiten neben dem Helm-Chart: Das Chart
installiert Camus wie bisher, und sie kommen hinzu.

## 5. CamusHosts: die Hosts der Sites

### Was Camus schreibt

Der Leader des Redaktionsservers schreibt die Hosts der Sites in eine ConfigMap, nach jeder Änderung des Site-Stores und
jedem Veröffentlichen, höchstens alle paar Sekunden:

```yaml
# ConfigMap camus-state, Schlüssel hosts.yaml (der Leader schreibt sie)
release: r-20261125-0930          # das aktive Release
default_site: demo                # die Site jedes Hosts, den keine Site hat, oder keine
hosts:
  - {host: blog.example.org, site: blog, state: live}
  - {host: "*.blog.example.org", site: blog, state: live}
  - {host: blog.example.de, site: blog, state: next}      # im Arbeitsstand: live mit dem nächsten Veröffentlichen
  - {host: old.example.org, site: old, state: leaving}    # Site gelöscht: live bis zum nächsten Veröffentlichen
```

Die Hosts einer Sprache (`language_hosts`) sind Hosts wie die anderen. Eine Site, die vom Netz ist (`disabled`), behält
ihre Hosts: Die Live-Server beantworten sie mit 404, und sie kann zurückkommen.

### Die Ressource

```yaml
apiVersion: camus.io/v1alpha1
kind: CamusHosts
metadata: {name: camus, namespace: camus}
spec:
  from: {configMap: camus-state}           # was der Redaktionsserver schreibt
  backend: {service: camus-live, port: http}
  ingress:
    className: nginx
    annotations: {}
  # gateway:                               # statt ingress: eine HTTPRoute
  #   parentRefs: [{name: public, namespace: gateway}]
  tls:
    certManager: {clusterIssuer: letsencrypt}
    keepFor: 168h                          # wie lange das Zertifikat eines Hosts bleibt, der gegangen ist
status:
  conditions:
    - {type: Ready, status: "False", reason: CertificatesPending}
  hosts:
    - {host: blog.example.org, site: blog, state: live, certificate: Ready}
    - {host: blog.example.de, site: blog, state: next, certificate: Pending,
       message: "the name does not lead to the ingress yet"}
```

### Was der Operator anlegt

* **Einen Ingress** mit jedem Host der drei Zustände, jeder zu den Live-Servern. Die Hosts in `next` sind vor dem
  Veröffentlichen da, damit ihre Zertifikate bereitstehen, wenn die Site live geht; die in `leaving`, bis sie weg ist.
  Mit einer Default-Site zusätzlich eine Regel ohne Host, wie sie das Chart heute hat.
* **Ein Zertifikat je Host**, ein `Certificate` von cert-manager, das der Operator anlegt und dessen Zustand er liest:
  Ein Host, dessen Name noch nicht hierher führt, hält die anderen nicht auf. Ein Wildcard braucht einen Issuer mit
  DNS-01; der Status sagt, was cert-manager dazu sagt.
* **Ein Host, der gegangen ist,** verliert seine Regel sofort; sein Zertifikat bleibt für `keepFor`, damit eine Site,
  die von der Liste genommen und wieder daraufgesetzt wird, nicht an die Grenzen von Let's Encrypt stößt.
* **Mit der Gateway API** eine HTTPRoute mit den Hosts, angehängt an das Gateway aus `parentRefs`. Die Zertifikate
  gehören dann dem Gateway, dessen Besitzer seine Listener einrichtet (etwa mit einem Wildcard-Zertifikat); sobald
  `ListenerSet` Teil der Gateway API ist, kann der Operator selbst einen Listener je Host hinzufügen. Das
  Kubernetes-Projekt hat die Pflege von ingress-nginx im März 2026 beendet: Die Gateway API ist der Weg, der bleibt.
* **Ein Host, den schon ein anderer Ingress des Namespace hat,** bleibt draußen, und der Status nennt ihn.

### Was der Administrator sieht

Der Operator schreibt den Zustand jedes Hosts in eine zweite ConfigMap, `camus-cluster`, die der Redaktionsserver
liest. Unter **Sites** zeigt dann jeder Host, ob sein Zertifikat bereit ist, noch wartet (mit dem Grund, etwa dem
Namen, der noch nicht zum Ingress führt) oder fehlgeschlagen ist; ein Zertifikat, das seit einer Stunde fehlschlägt,
wird ein Hinweis. Ohne Operator steht dort nichts, wie heute.

## 6. CamusPlugin: ein Plugin in einem eigenen Deployment

```yaml
apiVersion: camus.io/v1alpha1
kind: CamusPlugin
metadata: {name: jobwall, namespace: camus}
spec:
  camus: camus                             # die Installation: ihr Helm-Release oder ihre Ressource Camus
  image: ghcr.io/example/camus-jobwall@sha256:3f2a…
  live: true                               # auch die Live-Server nutzen es, für seine Funktionen und Routen
  timeout: 10s
  functionTimeout: 2s
  requestsPerMinute: 60
  replicas: 2
  autoscaling: {minReplicas: 2, maxReplicas: 4, targetCPUUtilizationPercentage: 70}
  env:                                     # wie in einem Deployment
    - name: JOBWALL_API_KEY
      valueFrom: {secretKeyRef: {name: jobwall, key: api-key}}
  resources:
    requests: {cpu: 50m, memory: 64Mi}
status:
  conditions:
    - {type: Available, status: "True"}    # seine Pods sind bereit
    - {type: Registered, status: "True"}   # die Server von Camus haben es, und es hat geantwortet
  manifest: {id: jobwall, version: 1.4.0, title: Job wall}
  sites: [demo]                            # die Sites, die es nutzen
  events: {waiting: 0, failed: 2}          # sein Ausgang; failed: für einen Administrator unter Plugins aufbewahrt
```

### Was der Operator anlegt

* **Ein Deployment** des Images, mit `CAMUS_PLUGIN_LISTEN` und `CAMUS_PLUGIN_TOKEN` (siehe
  [PLUGINS.de.md](PLUGINS.de.md)) und dem Security Context von Camus (nicht root, ein schreibgeschütztes Dateisystem,
  keine Capabilities); ein PodDisruptionBudget bei mehr als einem Replikat und den Autoscaler, wo `autoscaling` ihn
  verlangt.
* **Einen Service** und **eine NetworkPolicy**, nach der nur die Pods der Installation das Plugin erreichen: die
  Redaktions-Pods und, mit `live: true`, die Live-Pods. Wohin das Plugin selbst verbindet, ist Sache des Clusters.
* **Das Token**: ein Secret, das der Operator anlegt und das Plugin und die Server von Camus lesen.
* **Die Anmeldung**: einen Eintrag in der ConfigMap `camus-plugins` (Schlüssel `jobwall.yaml`, mit der Adresse des
  Service, `token_file`, `live` und den Zeiten) und das Token im Secret `camus-plugin-tokens`. Das Chart hängt beide in
  die Redaktions- und die Live-Pods ein, und Camus liest den Ordner (siehe 8). Die Pods starten auch ohne sie.

Den `status` nimmt der Operator aus der ConfigMap `camus-state`: Der Leader schreibt dort unter `plugins.yaml` für
jedes Plugin, ob es antwortet, sein Manifest, die Sites, die es nutzen, und seinen Ausgang.

### Wer darf

Wer ein `CamusPlugin` anlegen darf, bringt ein Programm mit, das die Seiten der Sites bekommt, die es nutzen, und mit
`live: true` Besuchern auf ihren Hosts antwortet. Die Rechte an `CamusPlugin` gehören denen, die Camus administrieren,
wie die Konfiguration des Servers. Eine Anmeldung allein gibt einem Plugin nichts: Welche Site es nutzt und mit welchen
Einstellungen, entscheiden die Administratoren der Site wie bisher unter **Sites**, und ein Plugin, das keine Site
nutzt, hört kein Ereignis und bietet keine Aktion an. Der Operator warnt (eine Condition), wo das Image einen Tag, aber
keinen Digest hat.

### Sidecars und Programme im Container

Ein Plugin als Sidecar verändert die Pods von Camus: Das tut der Operator nur mit der Ressource `Camus` (Stufe 3,
`sidecar: true`). Ein Programm, das der Server selbst startet (`exec`), kommt mit dem Image und braucht keinen Operator.

## 7. Camus: die Installation als Ressource

Stufe 3, nur wo sie gefragt ist: Das Chart legt dieselben Ressourcen schon an, und was die Ressource hinzufügt, steht
unten.

```yaml
apiVersion: camus.io/v1alpha1
kind: Camus
metadata: {name: camus, namespace: camus}
spec:
  version: 0.2.0                           # die Images dieser Version; oder image
  editorial: {replicas: 2, host: editorial.example.org, workers: true}
  live: {autoscaling: {minReplicas: 2, maxReplicas: 6}}
  storage: {bucket: s3://camus/data}       # oder Volumes, wie persistence im Chart
  releases: {bucket: s3://camus/releases}
  config: {}                               # camus.yaml, wie config im Chart
  hosts:                                   # das CamusHosts, das sie anlegt
    ingress: {className: nginx}
    tls: {certManager: {clusterIssuer: letsencrypt}}
status:
  version: 0.2.0
  leader: camus-editorial-7d9f5-x2k4p
  release: r-20261125-0930
  liveServers: {serving: 4, of: 4}         # wie viele das aktive Release ausliefern
  conditions:
    - {type: Ready, status: "True"}
```

Was sie zum Chart hinzufügt:

* **Updates in der richtigen Reihenfolge.** Wo eine Version von Camus eine Reihenfolge verlangt (erst der
  Redaktionsserver oder erst die Live-Server), folgt der Operator ihr; er wartet, bis jeder Live-Server das aktive
  Release ausliefert, bevor er weitermacht, und hält an, wo einer fehlschlägt.
* **Tokens, die wechseln** (Benachrichtigungen, Worker, Plugins): Der Operator legt ein neues an, und Camus nimmt eine
  Weile das alte und das neue an.
* **Plugins als Sidecars** (`sidecar: true` in `CamusPlugin`).
* **Der Zustand an einem Ort:** die Version, der Leader, das aktive Release, wie viele Live-Server es ausliefern.

Das Chart bleibt, für alle ohne Operator, und um den Operator zu installieren.

## 8. Was Camus dafür braucht

Stufe 1, schon ohne Operator von Nutzen:

1. **Die ConfigMap des Zustands.** Der Leader schreibt `hosts.yaml` und `plugins.yaml` in die ConfigMap, die
   `editorial.leader.state` nennt (`camus-state`), und liest den Zustand der Zertifikate aus der, die
   `editorial.leader.cluster` nennt (`camus-cluster`). Das Chart legt beide leer an und gibt der Role der
   Redaktions-Pods `get` und `update` auf genau diese beiden Namen.
2. **Plugins aus einem Ordner** (`plugins_dir`): eine Datei je Plugin, mit den Feldern von `plugins.<name>` in
   `camus.yaml`. Camus schaut alle paar Sekunden in den Ordner (Kubernetes aktualisiert eine eingehängte ConfigMap
   innerhalb etwa einer Minute), startet ein Plugin, das hinzukam, stoppt eines, das ging, und übernimmt ein geändertes,
   ohne Neustart. Eine Datei dort darf nur ein Plugin unter einer Adresse nennen, nie ein Programm (`exec`): Ein Ordner,
   den andere schreiben, darf keine Programme im Container von Camus starten. Ein Name in `camus.yaml` und im Ordner ist
   ein Fehler, den **Plugins** zeigt; `camus.yaml` gewinnt. Ein Plugin, das hinzukam, hört ab dem nächsten Release, wie
   heute ein neues Plugin; eines, das ging, behält seinen Ausgang und seine Notizen in `plugin_data` und macht dort
   weiter, wenn es zurückkommt.
3. **`token_file` neu gelesen**, wenn sich die Datei ändert, damit ein Token ohne Neustart wechseln kann. Eine Anfrage
   dazwischen schlägt fehl und wird wiederholt: Die Ereignisse warten im Ausgang, und eine Funktion antwortet mit ihrer
   letzten Antwort.
4. **Das Audit** hält `plugin.registered`, `plugin.changed` und `plugin.removed` fest, mit der Adresse und `live`: Die
   Aufzeichnungen von Camus zeigen, dass ein Plugin kam, obwohl niemand `camus.yaml` geändert hat.
5. **Das Chart**: `operator.enabled` legt die beiden ConfigMaps und ihre Rechte an, hängt `camus-plugins` und
   `camus-plugin-tokens` ein (optional) und legt ein `CamusHosts` statt des Live-Ingress an.
6. **Sites** zeigt den Zustand der Zertifikate aus `camus-cluster` und einen Hinweis für eines, das fehlschlug.

Stufe 3: zwei Tokens zugleich für die Benachrichtigungen und die Worker, und eine Reihenfolge des Updates in den Notizen
einer Version.

## 9. Der Operator selbst

* **Go mit controller-runtime**, in diesem Repository (`cmd/camus-operator`, `internal/operator`), damit er sich
  zusammen mit der Konfiguration ändert, die er schreibt und liest.
* **Ein Image** `ghcr.io/camus-cms/camus-operator` aus dem Workflow der Images von Camus und **ein Chart**
  `deploy/helm/camus-operator`, mit den CRDs als Templates: Helm installiert die aus `crds/`, aktualisiert sie aber nie.
* **Namespaces:** Er beobachtet seine Ressourcen in einem Namespace, in einer Liste davon oder in allen; bei einem
  genügt neben den CRDs eine Role.
* **Seine Rechte:** Ingresses, HTTPRoutes, Certificates von cert-manager, Deployments, Services, NetworkPolicies,
  Autoscaler, PodDisruptionBudgets, die ConfigMaps und Secrets, die er anlegt (an ihrem Label erkannt), und Lesen der
  ConfigMaps des Zustands.
* **Tests:** envtest für die Controller und ein kind-Cluster in der Pipeline mit cert-manager (ein selbstsignierter
  Issuer), Camus aus dem Chart und einem Plugin der Beispiele.
* **Metriken** auf einem eigenen Port und Alarme in `deploy/monitoring`: ein Host seit einer Stunde ohne Zertifikat,
  ein Plugin, das nicht angemeldet ist.

## 10. Stufen

1. **Camus sagt dem Cluster Bescheid:** die ConfigMap des Zustands, Plugins aus einem Ordner, `token_file` neu gelesen,
   die Einträge im Audit (siehe 8). Schon ohne Operator von Nutzen: Ein Skript oder ein GitOps-Werkzeug kann die Hosts
   lesen, und eine ConfigMap in Git fügt ein Plugin ohne Neustart hinzu.
2. **Der Operator mit `CamusHosts` und `CamusPlugin`,** sein Chart, `operator.enabled` im Chart von Camus und der
   Zustand der Zertifikate unter **Sites**.
3. **Die Ressource `Camus`:** Updates in Reihenfolge, Tokens, die wechseln, Plugins als Sidecars.

Stufe 2 lässt sich mit `CamusHosts` allein ausprobieren; Stufe 3 kommt nur, wenn die, die Camus betreiben, danach
fragen.

## 11. Was bewusst nicht kommt

* **Sites als Ressourcen.** Eine Site ist Inhalt: Die Administratoren legen sie in der Oberfläche an, benennen sie um
  und löschen sie, sie geht mit einem Veröffentlichen live (mit der Freigabe, wo eine verlangt ist), das Audit hält sie
  fest, der Papierkorb bewahrt sie auf, und ihre Leute sind die Rollen und Gruppen von Camus. Eine Ressource würde die
  Oberfläche entweder sperren oder beim nächsten Abgleich überschreiben, wie es der Grafana-Operator mit einem in
  Grafana geänderten Dashboard tut, und `kubectl apply` wäre ein Weg an Freigabe und Audit vorbei. Wer die Sites in Git
  haben will, hat den Site-Store, der aus Dateien besteht. Der Keycloak-Operator hat dasselbe gelernt: Sein Nachfolger
  verwaltet den Server und importiert ein Realm einmal (`KeycloakRealmImport`), statt es abzugleichen.
* **Themes, Erweiterungen und Sprachpakete als Ressourcen.** Sie kommen signiert aus einem Katalog oder hochgeladen in
  den Arbeitsstand und gehen mit einem Veröffentlichen live (siehe [CATALOG.de.md](CATALOG.de.md)). Eine Ressource wäre
  ein zweiter Weg, an der Signatur und der Freigabe vorbei.
* **Benutzer, Gruppen und Konten:** Die haben OIDC und die Gruppen von Camus.
* **Inhalt.** Das Content-Image und `camus seed` füllen eine leere Installation; der Rest gehört den Redakteuren.
* **Backups.** Volumes und Buckets haben ihre Werkzeuge (Velero, versionierte Buckets), und der Release-Store behält
  seine Geschichte; der Operator fügt keines hinzu.
* **Mehr Rechte für Camus** in der Kubernetes-API als sein Lease, sein EndpointSlice und die beiden ConfigMaps.

## 12. Offene Entscheidungen

* **Die API-Gruppe** folgt dem Namen des Projekts: vorerst `camus.io`; ein neuer Name ändert sie, was in `v1alpha1`
  wenig kostet.
* **Ob Stufe 3 überhaupt kommt**, oder das Chart genügt.
* **Ingress und Gateway API,** oder die Gateway API allein, sobald `ListenerSet` den Operator auch dort die Zertifikate
  hinzufügen lässt.
* **OperatorHub und OLM,** wenn danach gefragt wird.
* **Wie viel von den Pods eines Plugins** die Ansicht **Plugins** zeigt (bereit, Image, Replikate), aus
  `camus-cluster`.
