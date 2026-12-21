# Camus Operator: Camus on Kubernetes with resources of its own

**English** · [Deutsch](OPERATOR.de.md)

> **Status: concept.** Nothing of it is built. This document describes an operator that does, beside the Helm chart,
> what Kubernetes has to do for Camus and today does only by hand: the hosts of the sites at the ingress, with their
> certificates, and the plugins in deployments of their own; later the installation itself. It draws the line between
> what Kubernetes manages and what Camus manages, and says why sites, themes and extensions stay on the side of Camus.

## Contents

1. [Goal](#1-goal)
2. [What there is today](#2-what-there-is-today)
3. [Principles](#3-principles)
4. [The resources](#4-the-resources)
5. [CamusHosts: the hosts of the sites](#5-camushosts-the-hosts-of-the-sites)
6. [CamusPlugin: a plugin in a deployment of its own](#6-camusplugin-a-plugin-in-a-deployment-of-its-own)
7. [Camus: the installation as a resource](#7-camus-the-installation-as-a-resource)
8. [What Camus needs for it](#8-what-camus-needs-for-it)
9. [The operator itself](#9-the-operator-itself)
10. [Stages](#10-stages)
11. [What deliberately does not come](#11-what-deliberately-does-not-come)
12. [Open decisions](#12-open-decisions)

## 1. Goal

Whoever runs Camus on Kubernetes should not have to do by hand what follows from Camus anyway:

* **A new site is reachable.** An administrator creates a site under **Sites** with its hosts, or gives a language
  hosts of its own; the ingress leads the hosts to the live servers, and cert-manager gets their certificates, without
  a `helm upgrade` and without a terminal. The administrator sees under **Sites** whether the certificate of each host
  is there, and why not.
* **A plugin runs as a service with a few lines.** One resource names the image of the plugin; the operator makes the
  deployment, the Service, the token and the network policy, and the servers of Camus take the plugin without a
  restart.
* **Kubernetes says how Camus is.** `kubectl get camushosts,camusplugins` shows what waits and what fails, as the
  resources of Kubernetes do, for the tools that watch a cluster.

The operator is a choice: the Helm chart stays the way to install Camus and works without it.

## 2. What there is today

* **The Helm chart** (`deploy/helm/camus`) installs the editorial server (active/passive with a Lease), the live
  servers (with the autoscaler), the volumes or buckets, the ingresses, the tokens of the notices and of the workers,
  and the monitoring. The files of `deploy/k8s` do the same with Kustomize.
* **The hosts of the sites** are in the site store, which the administrators change in the UI. The chart does not see
  them: `ingress.live.hosts` repeats them, and every new host needs a `helm upgrade`. Without the list the live
  ingress takes every host that no other ingress takes, which suits a new site, but not HTTPS: a certificate names its
  hosts (see *HTTPS at the ingress* under [*Helm chart*](OPERATIONS.md#helm-chart)).
* **A plugin as a service** is a deployment written by hand ([PLUGINS.md](PLUGINS.md)), its token a Secret that both
  the plugin and the servers of Camus read, and an entry in `config.plugins`. The servers read their plugins when they
  start: a new plugin restarts the editorial and the live pods with the upgrade.
* **Sites, themes, extensions and language packs** are content: changed in the UI or in Git, published with the
  approval where one is required, recorded in the audit, kept in the trash. They need nothing from Kubernetes.

## 3. Principles

* **Camus decides what is content, Kubernetes what runs.** The sites, themes, extensions, language packs, users and
  groups stay in Camus, with the publishing, the approvals, the audit and the trash. The operator manages what runs in
  the cluster: routes, certificates, the deployments of plugins, later the installation.
* **Every thing has one place.** Nothing is written in two places that can disagree. The hosts are in the site store,
  and the ingress follows them; the settings a site has for a plugin are in its definition, and the resource of the
  plugin says only how it runs.
* **Camus tells, the operator acts.** The editorial server writes what the cluster needs to know into one ConfigMap,
  and the operator reads it. Camus gets no rights in the Kubernetes API beyond its Lease and its EndpointSlice, which it
  has already, and two ConfigMaps. It needs no operator either: whatever reads the ConfigMap can do the operator's
  work, a script or a GitOps tool.
* **Optional.** Installing CRDs takes the rights of an administrator of the cluster, which many who run Camus do not
  have (one namespace, a small k3s). The chart stays complete without the operator.
* **Nothing the editors do waits for the operator.** When it is away, the routes and the plugins stay as they are, and
  it catches up when it is back.
* **For everyone.** The operator knows nothing of a particular use of Camus: a program built on Camus is another image
  and further configuration.

## 4. The resources

API group `camus.io`, version `v1alpha1`; every resource lies in the namespace of its installation.

| resource | what the operator makes of it | stage |
|---|---|---|
| `CamusHosts` | an Ingress (or an HTTPRoute of the Gateway API) for the hosts of the sites, and a certificate of cert-manager for each | 2 |
| `CamusPlugin` | the Deployment, Service, token, NetworkPolicy and autoscaler of a plugin, and its registration with the servers | 2 |
| `Camus` | the installation: what the chart makes today, and a `CamusHosts` of its own | 3 |

Stage 1 is the part of Camus (see 8). The resources of stage 2 work beside the Helm chart: the chart installs Camus as
now, and they add to it.

## 5. CamusHosts: the hosts of the sites

### What Camus writes

The leader of the editorial server writes the hosts of the sites into a ConfigMap, after every change of the site
store and every publish, at most every few seconds:

```yaml
# ConfigMap camus-state, key hosts.yaml (the leader writes it)
release: r-20261125-0930          # the active release
default_site: demo                # the site of every host that no site has, or none
hosts:
  - {host: blog.example.org, site: blog, state: live}
  - {host: "*.blog.example.org", site: blog, state: live}
  - {host: blog.example.de, site: blog, state: next}      # in the working tree: live with the next publish
  - {host: old.example.org, site: old, state: leaving}    # its site deleted: live until the next publish
```

The hosts of a language (`language_hosts`) are hosts like the others. A site off the net (`disabled`) keeps its hosts:
the live servers answer them with 404, and it may come back.

### The resource

```yaml
apiVersion: camus.io/v1alpha1
kind: CamusHosts
metadata: {name: camus, namespace: camus}
spec:
  from: {configMap: camus-state}           # what the editorial server writes
  backend: {service: camus-live, port: http}
  ingress:
    className: nginx
    annotations: {}
  # gateway:                               # instead of ingress: an HTTPRoute
  #   parentRefs: [{name: public, namespace: gateway}]
  tls:
    certManager: {clusterIssuer: letsencrypt}
    keepFor: 168h                          # how long the certificate of a host that went is kept
status:
  conditions:
    - {type: Ready, status: "False", reason: CertificatesPending}
  hosts:
    - {host: blog.example.org, site: blog, state: live, certificate: Ready}
    - {host: blog.example.de, site: blog, state: next, certificate: Pending,
       message: "the name does not lead to the ingress yet"}
```

### What the operator makes

* **One Ingress** with every host of the three states, each leading to the live servers. The hosts in `next` are there
  before the publish, so that their certificates are ready when the site goes live; those in `leaving` until it is
  gone. With a default site, a rule without a host as well, as the chart has it today.
* **One certificate per host**, a `Certificate` of cert-manager that the operator makes and whose state it reads: a host
  whose name does not lead here yet does not hold up the others. A wildcard needs an issuer with DNS-01; the status says
  what cert-manager says of it.
* **A host that went** loses its rule at once; its certificate stays for `keepFor`, so that a site taken off the list
  and back on does not run into the limits of Let's Encrypt.
* **With the Gateway API,** an HTTPRoute with the hosts, attached to the Gateway of `parentRefs`. The certificates are
  then the Gateway's, whose owner sets up its listeners (with a wildcard certificate, say); once `ListenerSet` is part
  of the Gateway API, the operator can add a listener per host itself. The Kubernetes project ended the maintenance of
  ingress-nginx in March 2026: the Gateway API is the way that stays.
* **A host that another Ingress of the namespace has already** stays out, and the status names it.

### What the administrator sees

The operator writes the state of every host into a second ConfigMap, `camus-cluster`, which the editorial server reads.
Under **Sites** each host then shows whether its certificate is ready, still waits (with the reason, such as the name
that does not lead to the ingress yet) or failed; a certificate that has failed for an hour becomes a hint. Without the
operator, nothing shows there, as now.

## 6. CamusPlugin: a plugin in a deployment of its own

```yaml
apiVersion: camus.io/v1alpha1
kind: CamusPlugin
metadata: {name: jobwall, namespace: camus}
spec:
  camus: camus                             # the installation: its Helm release, or its Camus resource
  image: ghcr.io/example/camus-jobwall@sha256:3f2a…
  live: true                               # the live servers use it as well, for its functions and its routes
  timeout: 10s
  functionTimeout: 2s
  requestsPerMinute: 60
  replicas: 2
  autoscaling: {minReplicas: 2, maxReplicas: 4, targetCPUUtilizationPercentage: 70}
  env:                                     # as in a Deployment
    - name: JOBWALL_API_KEY
      valueFrom: {secretKeyRef: {name: jobwall, key: api-key}}
  resources:
    requests: {cpu: 50m, memory: 64Mi}
status:
  conditions:
    - {type: Available, status: "True"}    # its pods are ready
    - {type: Registered, status: "True"}   # the servers of Camus have it, and it answered
  manifest: {id: jobwall, version: 1.4.0, title: Job wall}
  sites: [demo]                            # the sites that use it
  events: {waiting: 0, failed: 2}          # its outbox; failed: kept for an administrator under Plugins
```

### What the operator makes

* **A Deployment** of the image, with `CAMUS_PLUGIN_LISTEN` and `CAMUS_PLUGIN_TOKEN` (see [PLUGINS.md](PLUGINS.md)), and
  the security context of Camus (not root, a read-only file system, no capabilities); a PodDisruptionBudget with more
  than one replica, and the autoscaler where `autoscaling` asks for it.
* **A Service**, and **a NetworkPolicy** by which only the pods of the installation reach the plugin: the editorial
  pods, and the live pods with `live: true`. Where the plugin itself connects to is the business of the cluster.
* **The token**: a Secret that the operator makes, read by the plugin and by the servers of Camus.
* **The registration**: an entry in the ConfigMap `camus-plugins` (key `jobwall.yaml`, with the address of the
  Service, `token_file`, `live` and the times) and the token in the Secret `camus-plugin-tokens`. The chart mounts both
  into the editorial and the live pods, and Camus reads the folder (see 8). The pods start without them as well.

The operator takes `status` from the ConfigMap `camus-state`: the leader writes there, under `plugins.yaml`, for every
plugin whether it answers, its manifest, the sites that use it and its outbox.

### Who may

Whoever may make a `CamusPlugin` brings a program that gets the pages of the sites that use it and, with `live: true`,
answers visitors on their hosts. The rights to `CamusPlugin` belong to those who administer Camus, like the
configuration of the server. A registration alone gives a plugin nothing: which site uses it, and with what settings,
the administrators of the site decide under **Sites** as now, and a plugin that no site uses hears no event and offers
no action. The operator warns (a condition) where the image has a tag but no digest.

### Sidecars and programs in the container

A plugin as a sidecar changes the pods of Camus: the operator does that only with the resource `Camus` (stage 3,
`sidecar: true`). A program that the server starts itself (`exec`) comes with the image and needs no operator.

## 7. Camus: the installation as a resource

Stage 3, only where it is asked for: the chart makes the same resources already, and what the resource adds is below.

```yaml
apiVersion: camus.io/v1alpha1
kind: Camus
metadata: {name: camus, namespace: camus}
spec:
  version: 0.2.0                           # the images of this version; or image
  editorial: {replicas: 2, host: editorial.example.org, workers: true}
  live: {autoscaling: {minReplicas: 2, maxReplicas: 6}}
  storage: {bucket: s3://camus/data}       # or volumes, as persistence in the chart
  releases: {bucket: s3://camus/releases}
  config: {}                               # camus.yaml, as config in the chart
  hosts:                                   # the CamusHosts it makes
    ingress: {className: nginx}
    tls: {certManager: {clusterIssuer: letsencrypt}}
status:
  version: 0.2.0
  leader: camus-editorial-7d9f5-x2k4p
  release: r-20261125-0930
  liveServers: {serving: 4, of: 4}         # how many serve the active release
  conditions:
    - {type: Ready, status: "True"}
```

What it adds to the chart:

* **Updates in the right order.** Where a version of Camus asks for an order (the editorial server first, or the live
  servers), the operator follows it; it waits until every live server serves the active release before it goes on,
  and stops where one fails.
* **Tokens that change** (the notices, the workers, the plugins): the operator makes a new one, and Camus accepts the
  old and the new one for a while.
* **Plugins as sidecars** (`sidecar: true` in `CamusPlugin`).
* **The state in one place:** the version, the leader, the active release, how many live servers serve it.

The chart stays, for whoever runs no operator, and to install the operator.

## 8. What Camus needs for it

Stage 1, of use without an operator already:

1. **The ConfigMap of the state.** The leader writes `hosts.yaml` and `plugins.yaml` into the ConfigMap that
   `editorial.leader.state` names (`camus-state`), and reads the state of the certificates from the one that
   `editorial.leader.cluster` names (`camus-cluster`). The chart makes both, empty, and gives the Role of the editorial
   pods `get` and `update` on these two names alone.
2. **Plugins from a folder** (`plugins_dir`): one file per plugin, with the fields of `plugins.<name>` in `camus.yaml`.
   Camus looks at the folder every few seconds (Kubernetes updates a mounted ConfigMap within about a minute), starts a
   plugin that came, stops one that went and takes a changed one, without a restart. A file there may name a plugin at
   an address only, never a program (`exec`): a folder that others write must not start programs in the container of
   Camus. A name in both `camus.yaml` and the folder is an error, which **Plugins** shows; `camus.yaml` wins.
   A plugin that came hears from the next release on, as a new plugin does today; one that went keeps its outbox and
   its notes in `plugin_data`, and goes on from there when it comes back.
3. **`token_file` read again** when the file changes, so that a token can change without a restart. A request in
   between fails and is repeated: the events wait in the outbox, and a function answers with its last answer.
4. **The audit** records `plugin.registered`, `plugin.changed` and `plugin.removed`, with the address and `live`: the
   records of Camus show that a plugin came, although nobody changed `camus.yaml`.
5. **The chart**: `operator.enabled` makes the two ConfigMaps and their rights, mounts `camus-plugins` and
   `camus-plugin-tokens` (optional), and makes a `CamusHosts` instead of the live Ingress.
6. **Sites** shows the state of the certificates from `camus-cluster`, and a hint for one that failed.

Stage 3: two tokens at once for the notices and the workers, and an order of the update in the notes of a version.

## 9. The operator itself

* **Go with controller-runtime**, in this repository (`cmd/camus-operator`, `internal/operator`), so that it changes
  together with the configuration it writes and reads.
* **An image** `ghcr.io/camus-cms/camus-operator` from the workflow of the images of Camus, and **a chart**
  `deploy/helm/camus-operator`, with the CRDs as templates: Helm installs those of `crds/`, but never updates them.
* **Namespaces:** it watches its resources in one namespace, in a list of them, or in all; with one, a Role is enough
  beside the CRDs.
* **Its rights:** Ingresses, HTTPRoutes, Certificates of cert-manager, Deployments, Services, NetworkPolicies,
  autoscalers, PodDisruptionBudgets, the ConfigMaps and the Secrets it makes (by their label), and reading the
  ConfigMaps of the state.
* **Tests:** envtest for the controllers, and a kind cluster in the pipeline with cert-manager (a self-signed issuer),
  Camus from the chart and a plugin of the examples.
* **Metrics** on a port of its own, and alerts in `deploy/monitoring`: a host without a certificate for an hour, a
  plugin that is not registered.

## 10. Stages

1. **Camus tells the cluster:** the ConfigMap of the state, plugins from a folder, `token_file` read again, the records
   in the audit (see 8). Of use without an operator: a script or a GitOps tool can read the hosts, and a ConfigMap kept
   in Git adds a plugin without a restart.
2. **The operator with `CamusHosts` and `CamusPlugin`,** its chart, `operator.enabled` in the chart of Camus, and the
   state of the certificates under **Sites**.
3. **The resource `Camus`:** updates in order, tokens that change, plugins as sidecars.

Stage 2 can be tried with `CamusHosts` alone; stage 3 comes only if those who run Camus ask for it.

## 11. What deliberately does not come

* **Sites as resources.** A site is content: the administrators create, rename and delete it in the UI, it goes live
  with a publish (with the approval where one is required), the audit records it, the trash keeps it, and its people are
  the roles and groups of Camus. A resource would either lock the UI or overwrite it at the next look, as the Grafana
  operator does with a dashboard changed in Grafana, and `kubectl apply` would be a way past the approval and the audit.
  Whoever wants the sites in Git has the site store, which is files. The Keycloak operator learned the same: its
  successor manages the server, and imports a realm once (`KeycloakRealmImport`) instead of keeping it.
* **Themes, extensions and language packs as resources.** They come signed from a catalog, or uploaded, into the
  working tree, and go live with a publish (see [CATALOG.md](CATALOG.md)). A resource would be a second way, past the
  signature and the approval.
* **Users, groups and accounts:** OIDC and the groups of Camus have them.
* **Content.** The content image and `camus seed` fill an empty installation; the rest is the editors'.
* **Backups.** Volumes and buckets have their tools (Velero, versioned buckets), and the release store keeps its
  history; the operator adds none.
* **More rights for Camus** in the Kubernetes API than its Lease, its EndpointSlice and the two ConfigMaps.

## 12. Open decisions

* **The API group** follows the name of the project: `camus.io` for now; a new name changes it, which costs little in
  `v1alpha1`.
* **Whether stage 3 comes** at all, or the chart stays enough.
* **Ingress and the Gateway API,** or the Gateway API alone, once `ListenerSet` lets the operator add the certificates
  there too.
* **OperatorHub and OLM,** if asked for.
* **How much of a plugin's pods** the view **Plugins** shows (ready, image, replicas), from `camus-cluster`.
