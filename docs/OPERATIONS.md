# Running Camus

**English** · [Deutsch](OPERATIONS.de.md)

How Camus is built, deployed and watched: the binaries and images, one process or Kubernetes with the Helm chart, HTTPS,
object storage, several live servers, active/passive, and the log, the metrics and the traces. For whoever runs Camus;
what it does, the [README](../README.md) says, how it is set up, [SETUP.md](SETUP.md), how it works inside,
[CONCEPTS.md](CONCEPTS.md).

## Build

`go build ./cmd/camus` (Go 1.26.4 or newer). Dependencies: `goccy/go-yaml` (MIT; a copy with one change in
[third_party](../third_party/README.md)), `gen2brain/h265` (a HEIC decoder in pure Go, MIT), `gen2brain/webp` and
`gen2brain/avif` (MIT: libwebp, and libavif with aom, compiled to WebAssembly and run in pure Go, AVIF through
`tetratelabs/wazero`, in a copy with one change in [third_party](../third_party/README.md) that keeps the memory of the
module outside the heap of Go; no cgo; the licenses of the libraries are in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)),
`golang.org/x/image` (WebP decoder, BSD), `esimov/pigo` (a face finder in pure Go, for the focal point suggested, with
the face cascade of pico; MIT), `golang.org/x/crypto` (argon2id for passwords, BSD), and for the stores in S3, Azure and
Google Cloud Storage (see *Object storage (S3, Azure Blob Storage, Google Cloud Storage)*) the AWS SDK for Go v2 with
`aws/smithy-go` (Apache 2.0), the Azure SDK for Go with the Microsoft Authentication Library (MIT), and
`golang.org/x/oauth2` (BSD) with `cloud.google.com/go/compute/metadata` (Apache 2.0) for the credentials of Google. The
plugins that come with Camus are programs of their own: `go build ./cmd/camus-ai-openai`,
`go build ./cmd/camus-ai-bedrock`, which also takes the Bedrock client of the AWS SDK (`service/bedrockruntime`), and
`go build ./cmd/camus-cloudflare` and `go build ./cmd/camus-jobwall` (the standard library only), and
`go build ./cmd/camus-channel` (with `goccy/go-yaml`, as the server). Where libwebp and libavif (1.1 or newer) are
installed as shared libraries, the encoders take them instead: AVIF about ten times as fast, WebP about four times (a
photo 1280 px wide: AVIF in 0.15 s instead of 1.5 s, WebP in 0.1 s instead of 0.45 s). They look for `libwebp.so`,
`libwebpdemux.so` and `libavif.so`, the names the `-dev` packages bring, and the log says at the start which ones they
use (`image encoders`). Such a binary needs the dynamic loader of the C library (glibc); `-tags nodynamic` always takes
the built-in encoders, and the binary is static. The Dockerfile builds four images: the default one on
`distroless/static`, with the built-in encoders; with `docker build --target native .` one on Debian 13 with libwebp and
libavif of the system (186 MB instead of 60 MB, and more packages to keep up to date); with
`docker build --target platform .` that one for the platforms that mount a volume as root's (see *Platforms*); and with
`docker build --target demo .` the default one with the demo sites and
[deploy/demo/camus.yaml](../deploy/demo/camus.yaml) (see [*Try it*](../README.md#try-it)). `go.mod` names
`toolchain go1.26.12`: an older local Go downloads that release by itself (`GOTOOLCHAIN=auto`, the default), so builds
get the security fixes of the standard library. Check for known vulnerabilities with
`go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.

### Versions

Camus counts its releases with semantic versions, from 0.1.0 on. The version lives in the code, `Release` in
[internal/buildinfo](../internal/buildinfo/buildinfo.go): a release sets it there and in
[Chart.yaml](../deploy/helm/camus/Chart.yaml) of the Helm chart (`version` and `appVersion`), writes what it changes
under `## <version>` in [CHANGELOG.md](../CHANGELOG.md) and its German version, and tags its commit `v<version>`, which
publishes the images and the chart (see *Images*); the commits after it say the same until the next.
So every build knows it, also one from a shallow clone or one that builds Camus as a directory of another module.
Extensions and themes name the versions of Camus they work with against it (`camus` in their manifest, see
[*Packages*](CONCEPTS.md#packages)), and the requests to a catalog name it (`User-Agent: Camus/0.1.0`). The package for
plugins in `plugin/` is a module of its own: a release tags the same commit `plugin/v<version>` as well, and `go.mod`
requires that version of it (Camus builds with `plugin/` as it is, through a `replace`).

### Images

A version tag publishes them, through [.github/workflows/images.yml](../.github/workflows/images.yml) once the tests
have passed, to the registry of GitHub: `ghcr.io/camus-cms/camus` (the default image, the one on Debian with `-native`
after the version, and the one for the platforms with `-platform`), `ghcr.io/camus-cms/camus-demo` (see [*Try
it*](../README.md#try-it)), `ghcr.io/camus-cms/camus-content` (the content a new installation of the Helm chart starts
with, see *Helm chart*), each as `0.2.0`, `0.2` and `latest`, and the Helm chart as
`oci://ghcr.io/camus-cms/charts/camus`. Every image is for linux/amd64 and linux/arm64 (Go builds for the other platform
without emulating it) and carries an SBOM of what is in it and the provenance of its build, as BuildKit attests them
(`docker buildx imagetools inspect --format '{{json .SBOM}}' ghcr.io/camus-cms/camus:0.2.0`). The workflow refuses a tag
that is not the version of `internal/buildinfo` and of `Chart.yaml`, or that the changelog has no section of. Once the
images and the chart are there, it makes the release on GitHub, with the section of `CHANGELOG.md` as its text and its
links leading to the files of the tag.

## Deployment (sketch)

* **live**: n replicas, as many as the load asks for (see *As many live servers as the load asks for*), `publish.dir`
  mounted read-only from an RWX volume (NFS) or in a bucket (see below), `/-/readyz` as the probe. With `base_url` the
  ingress or CDN in front must pass on the visitor's host (see [*Search engines*](SITES.md#search-engines)).
* **editorial**: **one replica that works**: a single one, or several of which one works and the others stand by (see
  *Active/passive*), content mounts + `publish.dir` writable, reachable only internally or behind a login. The site
  store (`/site-store`) is a mount like the content: a volume, or a ConfigMap that an operator fills (then the sites
  cannot be changed from the UI). So is the library (`/library`, see [*The library*](CONCEPTS.md#the-library)), only in
  the editorial server; `/library/media` can have a volume of its own for large files. With the built-in login,
  `authz.local.dir` (`users.json`, `sessions.json`, `secret.key`) belongs on a **persistent volume** (the image brings
  `/data` as a volume; `dir: /data/auth`) or in a bucket (`dir: s3://bucket/editorial/auth`, see below): without it
  accounts and sessions are gone after a restart and the setup starts from scratch. The drafts of direct editing
  (`drafts.dir`) can live in an `emptyDir`, but open drafts are then lost with the pod; a volume keeps them. The same
  holds for the user settings (`user_settings.dir`, e.g. `/data/user-settings`): in an `emptyDir` everybody's color
  scheme is back to the system setting after a restart. The journal (`journal.dir`, e.g. `/data/journal`) belongs on a
  volume as well: in an `emptyDir` the authors of changes that are not live yet are unknown after a restart (they count
  as changed outside of Camus). So do the tasks (`tasks.dir`, e.g. `/data/tasks`): in an `emptyDir` they are gone after
  a restart, and the preview links (`preview_links.dir`, e.g. `/data/preview-links`) stop working. The workspaces
  (`workspaces.dir`) hold what was not published yet, and the trash (`trash.dir`, e.g. `/data/trash`) what was deleted.
  The e-mails of the editorial server that wait to be sent (`mail.queue.dir`, e.g. `/data/mail-queue`) are gone with an
  `emptyDir` as well. These eight, the accounts and the mounts of the working tree may lie in a bucket instead of on a
  volume (see below). Several replicas that work at the same time are **not possible** (see "Active/passive" below):
  they would write the same working tree and release store without a lock between them. If it fails, only editors are
  affected: the live site keeps running independently.
* **audit**: when needed, `publish.dir` read-only.
* **A proxy in front of the editorial server** gives a publish its time: the answer comes once the release is made,
  minutes for a large site or on slow storage, and Camus gives it 15 minutes beyond `publish.wait`. ingress-nginx waits
  60 seconds for an answer by default (`nginx.ingress.kubernetes.io/proxy-read-timeout`, which the Helm chart and
  `deploy/k8s/ingress.yaml` set to 960), the load balancer of AWS as long (its idle timeout), Cloud Run 5 minutes
  (`--timeout`, which `deploy/cloudrun/cloudrun.sh` sets to 960 seconds). Cut off, the release is made all the same,
  but the editor sees an error.
* **A small installation** (an association, a club) or a trial: the live server beside the editorial server, in one
  process (see *One process*); on EC2, the image of *An image for AWS* sets it up.

### One process

An editorial server with `live.listen` runs a live server beside it, in the same process, on an address of its own: one
program, one container, one unit of systemd.

```yaml
mode: editorial
listen: "127.0.0.1:8080"   # the editorial server: UI, API, the preview
live:
  listen: ":8081"           # and the live sites, as visitors see them
```

* **Two servers:** the live server is that of mode `live`, read from the same configuration: no UI, no admin API, nobody
  of the editorial server signed in, its development user neither; visitor accounts, search, statistics and protected
  pages as on every live server. It starts after the editorial server, looks for a new release in the release store the
  editorial server writes when requests come (at most once in `live.poll_interval`, see *Live servers hear of every
  release*), and hears no notices (`live.notify.listen`). Each has its probe
  (`/_camus/readyz` the editorial, `/-/readyz` the live one), and each line of the log names its server
  (`server=editorial` or `server=live`).
* **In front of it:** the proxy leads the hosts of the sites to the live port and the address of the editorial server to
  its own port (with `editorial.own_host: true`), as with two programs.
* **Or one address for both,** where nothing stands in front: `live.listen` is the address of `listen` itself (`":443"`
  for both, written alike). With `editorial.own_host: true` a request for the host of `editorial.url` goes to the
  editorial server, every other to the live server, one for an address or for no host as well; with `tls.acme` and
  `tls.redirect_listen: ":80"` that is a machine whose ports 443 and 80 are all it needs (see *An image for AWS*).
* **Or one address, split by the path:** without `editorial.own_host`, what lies below `/_camus/` goes to the editorial
  server on every host, every other path to the live server, which has nothing there (its functions for visitors lie
  below `/-/`, see [SETUP.md](SETUP.md#sites)). One name and one port are all it needs then, as on a platform that gives
  an app no more: the editorial UI is at `/_camus/`, and a page opens in its preview, `/_camus/preview/<site>/…`, since
  its own path is that of the live site. The sign-in of the editors is then on the address of the sites: once there is a
  name for it, give the editorial server a host of its own.
* **What it gives up:** the live sites do not scale out, and they stop with the editorial server (two programs keep them
  running); the process is reachable from the internet, through the live port; and it needs about the memory of both
  (`cache.max_size` counts for each). With several replicas (`editorial.leader`) each has its live server beside it,
  which serves whether the replica works or stands by.
* **One configuration for every mode:** the live and the audit server pass `live.listen` and `plugins` by.
  `-live-listen` and `CAMUS_LIVE_LISTEN` replace it, as `-listen` and `CAMUS_LISTEN` replace `listen`: a second
  editorial server on the example configuration needs both (`-listen 127.0.0.1:8090 -live-listen 127.0.0.1:8190`).

### An image without a configuration

The image `ghcr.io/camus-cms/camus` starts without a configuration of its own: it has one at `/etc/camus/camus.yaml`
([deploy/container/camus.yaml](../deploy/container/camus.yaml)), for a platform that runs a container and gives it a
name and a port, and for trying out a site of one's own.

```sh
docker run -p 8080:8080 -v camus:/data ghcr.io/camus-cms/camus
```

With Docker Compose, and so with the tools that run a compose file (Coolify, Dokploy, Portainer, Easypanel and others),
[deploy/compose/compose.yaml](../deploy/compose/compose.yaml) does the same, with a volume of its own and the first
administrator from the environment where it is set.

* **One process, one port:** the editorial server and the live server beside it on port 8080, which the path splits (see
  *One process*): the editorial UI at `/_camus/`, the sites on every other path. Until a site is published, the root
  leads to the editorial UI, so whoever opens the address of a new installation gets to its setup.
* **Everything below `/data`:** the content, the releases, the accounts and what else Camus writes (`storage: /data`,
  see *Everything in one place*); keep it on a volume, or it goes with the container. `CAMUS_STORAGE` puts it into a
  bucket instead (see *Scaled to zero*). On the first start the themes and the extensions of the image go into the empty
  working tree (`seed: /usr/share/camus`); afterwards they are the administrators'.
* **The first administrator:** the log names the address of the setup with its key (`/_camus/setup?token=…`, see *First
  start* in [SETUP.md](SETUP.md#first-start)); on a platform whose log nobody reads, `CAMUS_ADMIN_USER` and
  `CAMUS_ADMIN_PASSWORD` create it instead (let the platform make up the password, and change it after the first
  sign-in). The first site an administrator creates is the default site: it answers every address, the one the platform
  gave as well.
* **Behind the platform:** it ends TLS and says in `X-Forwarded-…` which address the browser used; the configuration
  believes the proxies of the private ranges (`trusted_proxies`), as those of the platforms and of Docker are, and of
  the link-local ones, from which Cloud Run sends, and no client of the internet.
* **A wake from outside** where `CAMUS_WAKE_TOKEN` is set (see *Scaled to zero*); without it nothing can wake it.
* **What it leaves out:** e-mails (no `mail`, so no visitor accounts or subscriptions either), a host of its own for the
  editorial server, and several live servers. For them, mount a configuration of your own at `/etc/camus/camus.yaml`
  (the example in [configs/camus.yaml](../configs/camus.yaml) names every setting), starting from this one.

### Everything in one place

`storage` names one place for everything Camus writes, a directory or a bucket (`s3://bucket/prefix`,
`azblob://container/prefix`, `gs://bucket/prefix`, see *Object storage*); `CAMUS_STORAGE` replaces it, so that a
platform sets it without a configuration of its own. Every store whose place the configuration leaves out lies below
it, in a folder of its own:

```yaml
storage: s3://camus-example/site   # or a directory: /data
```

| Below `storage` | What lies there |
|---|---|
| `content/sites`, `content/site-store`, `content/library`, `content/themes`, `content/extensions`, `content/languages` | the working tree, where the configuration names no `mounts` |
| `content/drafts`, `user-settings`, `journal`, `tasks`, `workspaces`, `preview-links`, `trash`, `mail-queue`, `plugin-data` | the storages of the editorial server |
| `releases` | the release store (`publish.dir`) |
| `auth` | the accounts of the built-in login (`authz.local.dir`) |
| `analytics`, `search-statistics` | the statistics of the visits and of the search, unless `analytics.enabled` or `search.statistics.enabled` is `false` |
| `leader` | in a bucket: the lease that decides which editorial server works (see *Scaled to zero*) |

* **What the configuration names wins:** a store with a place of its own stays there, the releases on a volume of their
  own say, and so do the `mounts`.
* **Not the accounts of the visitors:** they need e-mail and the address of a site, and so a configuration that names
  `visitors.dir` itself.
* **Live servers** with the same `storage` find the releases, keep their statistics and read the accounts where the
  editorial server does.
* **The image** has `storage: /data` (see *An image without a configuration*); its folders are those it had before.
* **The example for development** ([configs/camus.yaml](../configs/camus.yaml)) has `storage: ./data` and takes the
  working tree from the folders of the repository by its `mounts`; its drafts lie in `data/content/drafts`.

### Platforms

Render, Fly.io and Railway mount a volume as root's, where Camus, which runs as the user nonroot (65532), could not
write. Their image is the one on Debian with `-platform` after the version (`ghcr.io/camus-cms/camus:latest-platform`):
it starts as root, and its script ([deploy/container/entrypoint.sh](../deploy/container/entrypoint.sh)) gives everything
in `/data` that belongs to someone else to nonroot at every start, then starts Camus as it with `setpriv`, without
groups and capabilities; Camus itself never runs as root. A command in a shell of the platform goes through the script
as well (`/camus-entrypoint user list`): one that runs `/camus` as root leaves files behind that the server cannot read
until its next start.

The files for the platforms take this image, a volume for `/data`, the readiness of the editorial server as their check
(`/_camus/readyz`) and the first administrator from the environment (see *An image without a configuration*):

* **Render:** [deploy/render/render.yaml](../deploy/render/render.yaml) is a Blueprint: *New → Blueprint* in the
  dashboard, the repository, and the file as the path of the Blueprint. A disk needs an instance type that is paid for,
  and keeps the service to one instance. Render makes up the password of the first administrator; it stands in the
  environment of the service.
* **Fly.io:** [deploy/fly/fly.toml](../deploy/fly/fly.toml), stopped while nobody visits (see *Fly.io* below):
  `deploy/fly/fly.sh deploy <app> <region>` sets it up, or by hand the commands at the top of the file. One machine
  only: each would have a volume and so a Camus of its own.
* **Railway:** a template is made in the dashboard of Railway, not from a file (and Railway no longer reads its
  configuration as code from 2027 on): a service from the image `ghcr.io/camus-cms/camus:latest-platform` with a volume
  at `/data`, the healthcheck path `/_camus/readyz`, the variables `CAMUS_ADMIN_USER` (`admin`) and
  `CAMUS_ADMIN_PASSWORD` (`${{secret(32)}}`), and a public domain on port 8080. `RAILWAY_RUN_UID` is not needed: the
  image starts as root.
* **DigitalOcean:** App Platform keeps no files: it has no disk, and everything below `/data` would go with each
  deploy. A Droplet with Docker runs the compose file (see *An image without a configuration*), with a proxy in front of
  it that ends TLS (Caddy, Traefik, nginx).

### Scaled to zero

A platform that starts a container when requests come and stops it when none do (Cloud Run, Azure Container Apps, Fly.io
with `auto_stop_machines`) costs next to nothing while nobody looks. Camus brings what that needs, and the files that
set it up: scripts for Cloud Run and Fly.io, a button for Azure Container Apps (see below).

* **Everything in a bucket:** a stopped container keeps no files, so `CAMUS_STORAGE` puts everything into a bucket
  (see *Everything in one place*); the image needs no configuration of its own. Where a machine keeps its volume while
  it is stopped (Fly.io), `/data` may stay there.
* **Idle, it asks nothing:** a live server looks for a new release, and for the versions its catalogs switched off, only
  when requests come, at most once in `live.poll_interval`; without requests it asks the bucket nothing, and its
  statistics clear out old days once an hour. A request after a rest of twice `live.poll_interval` (a minute at most)
  waits for the look it begins, 3 seconds at most: it gets no release older than what was live two intervals before, and
  a server woken after a pause serves what is live now. Measured locally, a live server is ready 70 ms after its start,
  with 36 MB.
* **A wake from outside:** what is due at a time runs only in an editorial server that runs: the releases and the
  withdrawals set for a time, the deadlines of approvals, the e-mails and the digests, the schedules of the plugins.
  `POST /_camus/wake` with the token of `editorial.wake` wakes it: every loop that waits for a time does a round, and
  the answer, once they did, says when the next one is due.

  ```yaml
  editorial:
    wake:
      token_env: CAMUS_WAKE_TOKEN   # or token_file; without the token nothing can wake it
  ```

  ```sh
  curl -X POST -H "Authorization: Bearer $CAMUS_WAKE_TOKEN" https://www.example.org/_camus/wake
  # {"next":"2026-12-11T06:00:00Z","done":true,"loops":[{"loop":"scheduled releases","next":"2026-12-11T06:00:00Z"},…]}
  ```

  A timer of the platform calls it: Cloud Scheduler by itself, a job of Container Apps or a machine of Fly.io with a
  schedule by `camus wake <address>` in the image, which has no curl (the token from `CAMUS_WAKE_TOKEN`). A release set
  for a time is prepared at a wake in the day before it, and the live servers make it live at its time themselves, on
  the first request after it (see [*Scheduled publishing*](CONCEPTS.md#scheduled-publishing)); what follows from it,
  such as the e-mails to the subscribers, comes with the next wake. Where a program seals the activations, it goes live
  at the first wake after its time. How often depends on what a wake costs: where the platform bills only the requests
  (Cloud Run), every 5 minutes; where each wake keeps the container for minutes (Container Apps 5, Fly.io several), once
  an hour. A wake runs 2 minutes at most.
* **One editorial server at a time:** on a deploy the platform starts a new container while the old one still runs, and
  sends the requests to the new one. With `storage` in a bucket a lease there decides which one works
  (`<storage>/leader`; `editorial.leader.lease: s3://…` names another place), as the Lease of Kubernetes does
  (see *Active/passive*). The container the requests reach holds them, 90 seconds at most, and names itself in the lease
  as the one that waits; the one that works hands the lease on once it has had no request for 15 seconds, stops its work
  in the background and ends. A container the platform stops hands its lease on as well; one that is killed leaves it to
  run out, 45 seconds after it was last renewed. The times are longer than in Kubernetes, as every look is a request the
  bucket bills: a read every 10 seconds for each container that runs, and a write for the one that works (every 2
  minutes while it rests, see below).
* **Resting:** the leader that has had no request for a minute rests (a wake does not count: it comes when nobody
  works). It still reads the lease every 10 seconds, and so hands it on as soon as another container waits for it, but
  writes it only every 2 minutes, marked as resting, as a bucket bills a write ten times as much as a read. A container
  that waits for the resting lease of one that was killed takes it 6 minutes after it was last renewed, not 45 seconds.
  The first request ends the rest.
* **Woken after a pause:** a platform that gives a container a processor only while requests come (Cloud Run by
  default) pauses the renewals as well. The leader renews its lease when it wakes, as long as nobody took it
  meanwhile, and the requests wait for that instead of getting a 503.
* **One container for both servers:** in the image the editorial server and the live server share the port, and every
  container serves the live sites, whether its editorial server works or stands by. Keep such a service to one
  container at a time (`--max-instances 1` on Cloud Run): a request for the editorial server that reaches a second one
  waits for the lease. Where the sites need more, a service of live servers alone (`CAMUS_MODE=live`, the same
  `CAMUS_STORAGE`) scales on its own.

#### Cloud Run

Open [Cloud Shell](https://shell.cloud.google.com/), a terminal of Google Cloud in the browser, which is signed in as
you and has gcloud and Git, or a shell of your own that has both (`gcloud auth login`), and run:

```sh
git clone https://github.com/camus-cms/camus.git
cd camus
deploy/cloudrun/cloudrun.sh deploy
```

[deploy/cloudrun/cloudrun.sh](../deploy/cloudrun/cloudrun.sh) asks for the project, which needs a billing account, and
for the region, and makes in a few minutes:

* **a bucket** `gs://<project>-camus` for everything (`CAMUS_STORAGE`), in the region of the service, never public;
* **a service account** `camus-run` that may read and write the objects of the bucket and nothing else;
* **the image** from the Dockerfile, built by Cloud Build with BuildKit, which the Dockerfile needs
  ([deploy/cloudrun/cloudbuild.yaml](../deploy/cloudrun/cloudbuild.yaml); `gcloud run deploy --source` builds without
  it), in the repository `cloud-run-source-deploy` of Artifact Registry;
* **the service** `camus`: one container at a time, 1 GiB, open to everyone, the first administrator `admin` with a
  password made up for it;
* **a job** `camus-wake` of Cloud Scheduler that wakes the service every 5 minutes, with a token of its own
  (`CAMUS_WAKE_TOKEN`).

At the end it names the address and the password; the editorial UI is at `/_camus/`.

* **The project and the region:** the script lists the projects of the account and the regions of Cloud Run and asks for
  both, by number or by name. Enter takes what it offers: the project gcloud is set to, and the region the service is in
  already or gcloud is set to (`run/region`). With `GOOGLE_CLOUD_PROJECT` and `GOOGLE_CLOUD_REGION` both set it asks
  nothing, as a pipeline needs it.
* **What goes to Cloud Build:** only the files Git knows, as they are in the checkout, changes not yet committed
  included. A file Git does not know, such as a configuration of your own with keys in it, stays on the machine, and so
  does what Git ignores. Outside a checkout of Git the script uploads nothing.
* **Again:** the script deploys the image of the checkout and keeps the settings and the variables of the service. After
  a first deploy that failed it makes the service as a new one, with a new password, which it names at the end.
* **What it costs:** Cloud Run bills a container only while it answers requests (its CPU is allocated only then, the
  default), the wakes included; Cloud Storage bills what lies in the bucket and the requests to it, Cloud Scheduler the
  job. Their free quotas cover much of a small site; their price lists say the rest.
* **The first request after a rest** starts the container, and waits for it: the editorial server lists the working tree
  in the bucket first (`--cpu-boost` gives the start more CPU). Between requests the container gets no CPU; the leader
  renews its lease when the next one comes (see above).
* **The address** is `https://<service>-….run.app`; the first site an administrator creates is the default site and
  answers there. A domain of its own goes through a domain mapping of Cloud Run, which keeps the proxies of Cloud Run; a
  load balancer in front of it sends from public addresses of its own, which the image does not trust: a configuration
  of its own names them (`trusted_proxies`).
* **The password** stays in the variables of the service, but creates the first administrator only, at the first
  start: change it after signing in. Like the image, the service sends no e-mails; a configuration of its own adds
  `mail` (see *An image without a configuration*).
* **Deleting it all:** the job and the service first, so that nothing writes into the bucket any more, then the bucket
  with all content and accounts, the images and the service account:

  ```sh
  gcloud config set project my-project
  gcloud scheduler jobs delete camus-wake --location europe-west1
  gcloud run services delete camus --region europe-west1
  gcloud storage rm -r gs://my-project-camus
  gcloud artifacts docker images delete europe-west1-docker.pkg.dev/my-project/cloud-run-source-deploy/camus
  gcloud iam service-accounts delete camus-run@my-project.iam.gserviceaccount.com
  ```

  In a region without Cloud Scheduler the job lies in `us-central1`. The uploaded sources stay in the bucket of Cloud
  Build, `gs://my-project_cloudbuild`, which other builds of the project use as well.

#### Azure Container Apps

[![Deploy to Azure][azure-button]][azure-deploy]

[azure-button]: https://aka.ms/deploytoazurebutton
[azure-deploy]: https://portal.azure.com/#create/Microsoft.Template/uri/https%3A%2F%2Fraw.githubusercontent.com%2Fcamus-cms%2Fcamus%2Fmain%2Fdeploy%2Fazure%2Fazuredeploy.json

The button opens [deploy/azure/azuredeploy.json](../deploy/azure/azuredeploy.json) in the portal, a template that asks
for the resource group, the region and the password of the first administrator (`admin`), and creates:

* **a storage account** with a container `camus` for everything (`CAMUS_STORAGE=azblob://camus@<account>`), never
  public;
* **the container app** from the image `ghcr.io/camus-cms/camus`, with no replica while nobody visits and one at most,
  0.5 vCPU and 1 GiB, and an identity of its own that may use the blobs of the account (Storage Blob Data Contributor)
  and nothing else, so that no key of the account lies in it;
* **a job** `<name>-wake` that runs `camus wake` at the address of the app once an hour (`wakeSchedule`, cron in UTC),
  with a token the template makes up for both.

The deployment names the address of the app and that of the editorial UI as its outputs. With the Azure CLI, from a
checkout:

```sh
az group create --name camus --location westeurope
az deployment group create --resource-group camus --template-file deploy/azure/azuredeploy.json \
  --parameters adminPassword='a long sentence of your own'
```

* **Again:** a deployment of the template once more keeps the storage and the identity, and makes up a new token for the
  app and the job alike. `image=` names another image; it must be public, as the template gives the app no credentials
  for a registry.
* **What it costs:** Container Apps bills a replica for every second it runs, also after its last request, until it
  scales to zero 5 minutes after it; a wake every hour keeps it for about a twelfth of the time, which the free grant of
  a subscription (180,000 vCPU seconds and 360,000 GiB seconds a month) covers at this size, where nothing else draws on
  it. The job is billed for the seconds it runs, Blob Storage for what lies there and the requests to it.
* **Between requests** the replica keeps its CPU: what an editor began (image variants, e-mails) goes on until it scales
  in. The first request after a rest waits for the start of a replica, seconds.
* **Logs:** the environment keeps none; the log stream of the app in the portal shows them while they come. A workspace
  of Log Analytics keeps them, at a price of its own.

#### Fly.io

`deploy/fly/fly.sh deploy <app> <region>` sets Camus up on Fly.io as [deploy/fly/fly.toml](../deploy/fly/fly.toml) says:
one machine from the image for the platforms with a volume for `/data`, so without a bucket, which the proxy stops when
nobody visited for some minutes and starts at the next request. The first time the script creates the app, makes up the
password of the first administrator and the token of the wake as secrets, and adds the machine `camus-wake`, which runs
`camus wake` once an hour (Fly.io schedules a machine no more often) and stops again; at the end it names the address
and the password.

```sh
fly auth login
deploy/fly/fly.sh deploy my-camus fra
```

* **Stopped, not suspended:** `suspend` would resume the machine faster, but Fly.io says the clock of a resumed machine
  can lag until it is synced again: a sign-in through OIDC would fail on the times of its token, and a release would go
  live late. Stopped, the machine starts in a second or two, and Camus in 70 ms of them.
* **Again:** the script deploys `fly.toml` anew and keeps the secrets. `fly deploy` manages only the machines it made,
  so `camus-wake` stays as it is; one that is gone comes back with a new token.
* **More often:** a timer of your own can wake it every 15 minutes, with `camus wake` or the request of *A wake from
  outside*; each wake keeps the machine running for some minutes.
* **What it costs:** Fly.io bills a machine for the seconds it runs and the volume by the gigabyte; with a wake every
  hour the machine runs some minutes of each hour, `camus-wake` some seconds. Its price list says the rest.

### An image for AWS

For a site of its own on one machine of EC2, without a cluster or a load balancer: [deploy/aws](../deploy/aws) builds
an image (an AMI) on Amazon Linux 2023 with Camus installed and not yet set up. An instance of it runs the editorial
server and the live server beside it in one process, both on port 443 (see *One process*), with the certificates of
Let's Encrypt (see *Certificates by ACME*); everything Camus writes lies below `/srv/camus` on its disk.

1. **Launch** an instance of the image (a `t4g.small` with 2 GB of memory will do for a small site) with a security
   group that opens 80 and 443 to everyone and 22 to whoever sets it up (or to the range of EC2 Instance Connect of the
   region), and give it an Elastic IP, so that its address stays across a stop.
2. **Lead the names** to that address: an A record for each address of the site (`www.example.org`, `example.org`)
   and one for the editorial UI (`cms.example.org`). A name with an AAAA record that leads elsewhere keeps Let's Encrypt
   from giving its certificate.
3. **Sign in** (`ssh ec2-user@…`, or *Connect* in the console of EC2) and run `sudo camus-setup`. It asks for the
   addresses of the site and of the editorial UI; the title, language, time zone and theme (Aurora, Paper or the
   built-in one) of the first site; an e-mail address for Let's Encrypt and whether to accept its Subscriber Agreement;
   and the name of the first administrator. It says which names do not lead to the machine yet, writes
   `/etc/camus/camus.yaml`, makes the first site as **Sites** in the editorial UI would (its definition, a home page,
   the theme), creates the administrator with a one-time password, which it shows once, starts `camus.service` and
   waits for the certificate of the editorial UI.
4. **Open the editorial UI**, sign in with the one-time password and choose your own; write, and publish under
   **Changes**. From then on the site answers at its addresses.

Without signing in, the same goes as options into the user data of the instance, which cloud-init runs at the first
start:

```yaml
#cloud-config
runcmd:
  - [camus-setup, --site, "www.example.org,example.org", --editorial, cms.example.org, --title, Example,
     --theme, aurora, --admin, ada, --admin-email, ada@example.org, --accept-terms, --yes]
```

The one-time password then stands in the log of cloud-init (`/var/log/cloud-init-output.log`) and in the output of the
system that the console of EC2 shows (*Monitor and troubleshoot*, *Get system log*): only those who may see the instance
read it, and it serves the first sign-in only. The names may lead to the machine later: Camus asks Let's Encrypt again
with the first request for each.

* **Again:** `sudo camus-setup` changes the address of the editorial UI and the e-mail address for Let's Encrypt, the
  lines of `/etc/camus/camus.yaml` that end with `# camus-setup`; whatever else stands there stays. Further sites, and
  other addresses of a site, come in the editorial UI under **Sites**; their certificates follow by themselves, since
  the live server names the hosts of the published sites.
* **E-mail** (forgotten passwords, requests to approve, and with it visitor accounts and subscriptions): the commented
  `mail` section of `/etc/camus/camus.yaml`, with the SMTP credentials of Amazon SES, say, and the password in
  `/etc/camus/camus.env` (`CAMUS_SMTP_PASSWORD=…`); then `sudo systemctl restart camus`. AI assistance through Amazon
  Bedrock likewise (`ai`, with a role of the instance that may call Bedrock, see [AI.md](AI.md)).
* **Backups:** the content, the releases, the accounts and the certificates all lie on the disk of the instance;
  snapshots of its volume keep them (AWS Backup, or a policy of Data Lifecycle Manager). The releases go back to any
  day, but not once the disk is lost.
* **Log:** `journalctl -u camus -f`. The extensions of the catalog come with the image unsigned, which the server warns
  about at its start.
* **Updates:** Amazon Linux with `sudo dnf upgrade`; Camus with a new image, or with its programs in `/usr/local/bin`
  replaced and `sudo systemctl restart camus`.

**Building the image** takes Go, [Packer](https://developer.hashicorp.com/packer) and the credentials of an AWS account
in the environment (`AWS_PROFILE`, say):

```bash
deploy/aws/build.sh                                  # arm64 in eu-central-1; the image stays with the account
deploy/aws/build.sh -var arch=x86_64 -var region=us-east-1 -var 'ami_regions=["eu-west-1"]'
deploy/aws/build.sh -var 'ami_groups=["all"]'        # a public image
```

`build.sh` builds `camus` and the plugins of the AI assistance for Linux from the working tree, takes the theme Paper
and the extension Aurora for the first site and the catalog for the others, and hands them to Packer, which installs
them on a machine of its own (`install.sh`) and ends it again. What the build leaves behind (its key, the host keys of
SSH, the state of cloud-init) does not go into the image. `build.sh --stage <folder>` fills the folder only, without
Packer.

### HTTPS

Camus speaks HTTP unless told otherwise: TLS ends in the proxy, the ingress or the load balancer in front of it, which
says so in `X-Forwarded-Proto` (with `trust_forwarded_host`). With `tls.certs`, or with certificates by ACME
(`tls.acme`, Let's Encrypt, see below), it speaks HTTPS itself, on `listen` and, for an editorial server, on
`live.listen` as well: where nothing stands in front of it, or where TLS is to reach the pod or the machine, the proxy
speaking HTTPS to Camus in turn.

```yaml
tls:
  certs:                    # a client gets the first that is for the host it asks for, otherwise the first
    - {cert: /etc/camus/tls/sites.crt, key: /etc/camus/tls/sites.key}
    - {cert: /etc/camus/tls/editorial.crt, key: /etc/camus/tls/editorial.key}
```

* **The certificates:** each in a file of PEM, followed by those of the intermediate CAs, its key in a file of its own.
  The server reads them when it starts, and does not start without them. TLS 1.2 at least; HTTP/2 and HTTP/1.1. A
  request over TLS counts as one of `https` by itself, for the secure cookies and the addresses of the sign-in, without
  `X-Forwarded-Proto`; the address of the first setup in the log begins with `https://`.
* **Renewed without a restart:** at most every 10 seconds a server compares the files with what it read, and reads them
  again when they changed: a Secret of Kubernetes that cert-manager renews, the files of certbot or of the PKI of the
  institution. Files that make no certificate (the certificate renewed, its key not yet) or cannot be read leave the one
  before in use, and the log says so once. Every server reports when each certificate it shows expires
  (`camus.tls.certificate.expires`); the alert `CamusCertificateExpiring` fires two weeks before.
* **Ports 443 and 80:** in a container of Docker every user may listen there; under systemd the unit needs
  `AmbientCapabilities=CAP_NET_BIND_SERVICE`; in Kubernetes the Service leads 443 to the port of the pod.
* **A proxy in front** speaks HTTPS to Camus and checks its certificate where it can: nginx with `proxy_pass https://…`
  and `proxy_ssl_verify on`, ingress-nginx with the annotation `nginx.ingress.kubernetes.io/backend-protocol: HTTPS`,
  Traefik with a `ServersTransport`, the load balancer of AWS with `alb.ingress.kubernetes.io/backend-protocol: HTTPS`
  (which checks no certificate). The probes of Kubernetes ask with `scheme: HTTPS`, without checking it either.
* **The notices** of the editorial server to the live servers go over TLS with `live.notify.tls` (see *Live servers
  hear of every release*); a release store in a bucket is reached over HTTPS anyway.
* **Without any of this** a service mesh (Linkerd, Istio) encrypts what goes between the pods of a cluster, the notices
  included, while Camus speaks HTTP to it.
* **A policy of a program** built on Camus (`server.RegisterTransportPolicy`, see `server.TransportPolicy`) says which
  connections must go over TLS, and with which parameters. Every configuration of TLS of a server comes from one place
  (`internal/transport`): of its ports and of every connection it makes, to the release store, the mail server, the
  identity provider, the catalog, a plugin, the CA of ACME, the telemetry and the other servers. The policy sets the
  versions, the cipher suites and the groups of them all; without one they are Go's, TLS 1.2 at least. Which
  connections a server has, its configuration says (`config.Connections`, with those a program adds through
  `config.RegisterConnections`): a server does not start while the policy refuses one, nor does `camus gc`, which
  listens on no port. The start of a server records the policy in the audit log (`server.start`, `details.transport`).

#### Certificates by ACME (Let's Encrypt)

With `tls.acme` a server gets its certificates itself, from Let's Encrypt or another CA that speaks ACME (RFC 8555): the
certificate of a host when the first client asks for it, and anew a month before it expires. For a server that stands
on the internet by itself, with nothing in front of it.

```yaml
tls:
  acme:
    accept_terms: true             # the terms of the CA (of Let's Encrypt: its Subscriber Agreement); required
    email: webmaster@example.org   # optional
    dir: /var/lib/camus/acme       # the account and the certificates, on a volume (default ./data/acme)
  redirect_listen: ":80"           # plain HTTP: on to HTTPS, and the challenges of http-01
```

* **The hosts:** those a site names in its `hosts` (on the live server as of the release it serves; on the editorial
  server as of its working tree, unless `editorial.own_host`), the host of `editorial.url`, and those of
  `tls.acme.hosts` (an audit server, which names none of its own). Never one behind `*.`, nor one only the default site
  takes, nor an address: nobody makes the server ask for certificates of names of their choosing and use up the limits
  of the CA. A certificate of `tls.certs` for the host comes first; wildcard certificates need the challenge of DNS,
  which certbot or cert-manager answer, into `tls.certs`.
* **The challenges:** the CA checks that the host leads to the server, on port 443 (tls-alpn-01) or, with
  `redirect_listen`, on port 80 as well (http-01); one of them must be reachable from the internet under the name of the
  host. The first client of a new host waits the few seconds this takes. A host the CA refuses warns in the log, at most
  once a minute; the CA is asked again after a minute at the earliest.
* **One server per host:** an editorial server and the live server beside it share the account and the certificates.
  Several servers behind a load balancer do not: the challenge may reach another. There cert-manager gets the
  certificates; an editorial server with `editorial.leader` refuses `tls.acme`.
* **Keep `dir`:** a server that forgets it asks again at every start, and Let's Encrypt limits how often (five
  certificates for the same hosts a week). To try, its staging, whose certificates no browser trusts:
  `directory: https://acme-staging-v02.api.letsencrypt.org/directory`.
* **A CA of the institution** that speaks ACME (step-ca, HashiCorp Vault, a commercial CA): `directory` is the address
  of its directory, `ca` the roots (PEM) the certificate of that address is of, where the system does not trust them,
  and `eab` the external account binding some CAs ask for: `key_id`, and in `hmac_file` the file, or in `hmac_env` the
  variable of the environment, that holds its key (base64url).
* **`redirect_listen`** answers every request with 308 to the same path over HTTPS: the host of `editorial.url` to its
  address, every other to port 443 (in a container, the port the host maps there). One per process, with `tls.certs` as
  well; it must not share a port with `listen` or `live.listen`.
* **Monitoring:** each certificate is reported by the file it lies in, in `dir` (`camus.tls.certificate.expires`), for
  the hosts still named; the alert `CamusCertificateExpiring` fires two weeks before one expires, when its renewal, a
  month before, keeps failing. The log says when a client got a new certificate.

### A web application firewall in front

A web application firewall (the managed rules of AWS WAF, those of Cloudflare, ModSecurity with the OWASP Core Rule Set)
refuses requests that look like an attack, and the editorial server gets such requests by its nature: an editor uploads
an SVG or writes HTML into a field of code, and the help assistant draws an SVG, which comes back through the browser
when the editor allows the upload (the steps of an answer stay in the browser, see [AI.md](AI.md)). The rules against
cross-site scripting in the body (`CrossSiteScripting_BODY` of the core rule set of AWS, the rules 941… of the OWASP
CRS) refuse them, and a rule on the size of the body (`SizeRestrictions_BODY` of AWS: 8 KB) refuses a long page or an
upload.

* **What the editors see:** the editorial UI tells a refusal from in front of Camus from one of Camus. Camus answers a
  request of its API as JSON or as plain text, never with a page of HTML, as a firewall, a proxy or a load balancer
  does: such an answer is named as theirs ("A service in front of Camus, such as a proxy or a web application firewall,
  refused the request (403): Camus did not get it"), not as "Error 403". Camus logs nothing of it, for it never got the
  request; the log of the firewall names the rule.
* **What Camus keeps out of their way:** the rules against SQL injection in the body (`SQLi_BODY` of the SQL database
  rule group of AWS, the rules 942… of the OWASP CRS) take a body that begins with an SQL word as its first key and a
  value that begins with `/` or `-` for SQL, as `{"from":"/sites/…"}` was taken. The requests of Camus avoid that: a
  move, a copy and a translation name their places `source` and `target`, and the other bodies the editorial UI sends in
  its tests passed those rules of AWS. What the editors write themselves can still look like SQL to them.
* **Leave the editorial server out** of those rules, and keep them for the live sites with their forms. The editorial
  server serves signed-in editors only and checks what they write itself: an SVG with a script or an event handler is
  refused, an upload must be what its name says, texts are rendered escaped (see [THREATS.md](THREATS.md)). With AWS
  WAF: set the rule to Count in the managed rule group (a rule action override), and add a rule after the group that
  blocks the requests with its label (`awswaf:managed:aws:core-rule-set:CrossSiteScripting_Body`) whose Host is not that
  of the editorial server. With the OWASP CRS: `SecRuleRemoveById` for the host of the editorial server.

### Object storage (S3, Azure Blob Storage, Google Cloud Storage)

The release store (`publish.dir`), the accounts and subscriptions of the visitors (`visitors.dir`), what visitors search
for (`search.statistics.dir`) and the visitor statistics (`analytics.dir`) can each lie in a bucket instead of a shared
volume: in S3 (`s3://bucket/prefix`), in a container of Azure Blob Storage (`azblob://container/prefix`) or in a bucket
of Google Cloud Storage (`gs://bucket/prefix`). That is everything the live servers keep, so they need no volume at all.
The editorial server can keep its drafts, user settings, journal, tasks, preview links, workspaces, waiting e-mails
(`mail.queue`), the data of the plugins (`plugin_data`) and the accounts of the built-in login (`authz.local.dir`) there
as well (`dir: s3://bucket/prefix`, `dir: azblob://container/prefix` or `dir: gs://bucket/prefix`, or `driver: s3`,
`driver: azblob` or `driver: gs` with it), and its working tree too (see *The working tree in a bucket* below). Then no
volume of it needs to outlive the pod: the image variants of its previews (`media.variants.dir`) are made anew, an
`emptyDir` will do. AWS S3 works, and so does a service that speaks its protocol (MinIO, Ceph, Cloudflare R2 …) if it
has conditional writes (see below); Azure Blob Storage and Google Cloud Storage have them.

```yaml
# camus.yaml of the editorial, the live and the audit servers
publish:
  dir: s3://camus-example/releases
  # cache_size: 64MB              # how much of the releases in a bucket a server keeps in memory
visitors:
  dir: s3://camus-example/visitors
search:
  statistics:
    dir: s3://camus-example/search-statistics
analytics:
  dir: s3://camus-example/analytics
# only the editorial server: its storages beside the working tree
workspaces:
  dir: s3://camus-example/editorial/workspaces
journal:
  dir: s3://camus-example/editorial/journal
# drafts, user_settings, tasks, preview_links, trash and mail.queue in the same way
authz:
  local:
    dir: s3://camus-example/editorial/auth   # users.json, sessions.json, secret.key
s3:
  region: eu-central-1            # empty: AWS_REGION
  # endpoint: "https://s3.example.org"   # a service other than AWS
  # path_style: true              # the bucket in the path of the address (MinIO and most others)
```

The same in Azure, the stores below prefixes of one container (or each in a container of its own):

```yaml
publish:
  dir: azblob://camus-example/releases
visitors:
  dir: azblob://camus-example/visitors
workspaces:
  dir: azblob://camus-example/editorial/workspaces
azure:
  account: camusexample           # the storage account
  # endpoint: "http://127.0.0.1:10000/devstoreaccount1"   # Azurite, the emulator; empty: https://<account>.blob.core.windows.net
```

A location may lie in a storage account of its own: `azblob://container@account/prefix`. `azure.account` is then the
account of the locations that name none, and may be left out where each names its own. The server reaches another
account with the identity Azure gives it, since the key in `AZURE_STORAGE_KEY` is that of `azure.account`, and finds it
at the endpoint of `azure.account` with the name of the other in its place: in the host
(`https://<account>.blob.core.windows.net`, a private endpoint), for Azurite in the path.

And in Google Cloud Storage, which needs no settings: the project is the one of the bucket.

```yaml
publish:
  dir: gs://camus-example/releases
visitors:
  dir: gs://camus-example/visitors
workspaces:
  dir: gs://camus-example/editorial/workspaces
# gcs:
#   endpoint: "http://127.0.0.1:4443"   # another endpoint of the JSON API; empty: https://storage.googleapis.com
```

* **Credentials** come from the environment and are never part of the configuration. For S3 as for every AWS program:
  `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, a profile, the role of the pod (EKS Pod Identity, IRSA) or of the
  machine. For Azure the key of the account in `AZURE_STORAGE_KEY`, or without it the identity Azure gives the server: a
  workload identity of AKS, a managed identity, or `AZURE_TENANT_ID`, `AZURE_CLIENT_ID` and `AZURE_CLIENT_SECRET` (the
  `DefaultAzureCredential` of the Azure SDK). For Google the Application Default Credentials: the file of a service
  account in `GOOGLE_APPLICATION_CREDENTIALS`, the workload identity of GKE, the service account of the machine (the
  metadata server), or what `gcloud auth application-default login` left; with `STORAGE_EMULATOR_HOST` (host:port) and
  no `gcs.endpoint`, an emulator there is reached without them. A store may stay a directory while another lies in a
  bucket, and the services may be used side by side. Stores in the same bucket need prefixes of their own: overlapping
  ones are refused at the start.
* **Rights:** in S3 `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`, `s3:ListBucket` and `s3:AbortMultipartUpload` on
  the prefixes of the stores; in Azure the role *Storage Blob Data Contributor* on the container; in Google the role
  *Storage Object User* on the bucket. The live and audit servers only read the releases (`s3:GetObject` and
  `s3:ListBucket`, *Storage Blob Data Reader*, or *Storage Object Viewer*); the editorial server and `camus gc` write
  them.
* **Consistency without a lock server:** what must not get lost is written with a condition. An address of a visitor, a
  release and `secret.key` are created only where there is none yet (`If-None-Match: *`, in Google
  `ifGenerationMatch=0`); the logs (`activations.jsonl`, `approvals.jsonl`) are appended by rewriting them only if
  nobody did in between (`If-Match`, in Google `ifGenerationMatch` with the generation read), so concurrent writers lose
  no line; a change of an account or a list of subscribers waits for a lock object, which a process that stopped halfway
  leaves behind for at most 30 seconds; so does a change of the accounts of the built-in login, written only over the
  version read. The other storages of the editorial server need none of this: only the editorial server that works
  writes them (see *Active/passive*), and one that takes over reads them from the bucket, with no volume to move. AWS
  S3, MinIO, Azure and Google have both conditions (the tests ran against MinIO, against Azurite, the emulator of Azure,
  and against fake-gcs-server, an emulator of Google, which, unlike Google, does not change the time of an object when
  its metadata changes, and so fails the test of `Touch`); check any other service before relying on it:
  `CAMUS_TEST_S3=s3://bucket/prefix go test ./internal/objectstore/` runs the tests of the stores against it too (with
  `CAMUS_TEST_S3_ENDPOINT` and the credentials as above), and `go test ./internal/server/ -run Bucket` with the same
  variables an editorial server whose storages lie in it, and one whose working tree does. For Azure
  `CAMUS_TEST_AZURE=azblob://container/prefix` does the same, with the account in `AZURE_STORAGE_ACCOUNT`, its key in
  `AZURE_STORAGE_KEY` and, for Azurite, `CAMUS_TEST_AZURE_ENDPOINT`; for Google `CAMUS_TEST_GCS=gs://bucket/prefix`,
  with the credentials as above or `STORAGE_EMULATOR_HOST`, both the tests of the stores and those of the editorial
  server.
* **Requests:** a live server asks the service for `ACTIVE` while requests come, at most once in `live.poll_interval`
  (answered with `304 Not Modified` while nothing changed), and for the trees and blobs of a release only on the first
  access: it keeps them in memory up to `publish.cache_size` (the objects never change), the metadata of the releases as
  well. Files over 1 MB are not kept but read in ranges, so a video is not loaded whole, after it was read whole once
  for each version of its object, to check its hash. A publish writes the files that changed and the trees above them,
  16 at a time; what is unchanged since the release it builds on costs no request. Measured in S3 with 20 ms per request
  (800 files, 217 pages): the first publish took 6.6 s (2,100 requests), one with a changed file 0.8 s (21 requests); a
  live server rendered the pages for the first time in 38 ms (median), then from memory. The editorial server keeps the
  definitions of the workspaces and the lists of their changes in memory; a file a workspace changed, a draft, a task or
  an entry of the journal is a request each time it is read or written. A large upload into a workspace goes up in
  parts, through a temporary file.
* **The working tree in a bucket:** a mount with `dir: s3://bucket/prefix` (`azblob://…`, `gs://…`; the driver follows
  from it) keeps its files as objects below the prefix: in the example below, `/sites/blog/index.yaml` is the object
  `content/sites/blog/index.yaml`. The bucket is the truth. The editorial server keeps a listing of it in memory (every
  key with its size, time and version) and reads the models (the YAML files up to 1 MB) into memory when it starts, 32
  at a time; what goes over the whole tree (the sites, the links, the hints, the overview of changes, the search) then
  costs no request. Other files are read when they are asked for, media in ranges; those up to 1 MB stay in memory up to
  `cache` (default 256 MB), as long as the listing holds their version. Mounts in one bucket need prefixes of their own,
  apart from those of the other stores.

  ```yaml
  mounts:
    - path: /sites
      dir: s3://camus-example/content/sites
      # rescan: 5m                  # a request lists it anew where the listing is this old; 0: only at the start
      # cache: 256MB                # memory for the files up to 1 MB that were read
    - path: /site-store
      dir: s3://camus-example/content/site-store
    - path: /themes
      dir: s3://camus-example/content/themes
    # /library, /extensions and /languages in the same way
  ```

  * **Written beside it:** what another program writes into the bucket (`aws s3 sync`, a script) the server sees when it
    lists the bucket again: at a request of the editors, in the background, where the last listing is `rescan` old
    (default 5 minutes; `0` only at the start, otherwise at least 10 seconds); a new site in the site store too. While
    nobody works, and at a wake (see *Scaled to zero*), it lists nothing.
  * **No change gets lost:** every write is conditional, over the version listed (`If-Match`, in Google
    `ifGenerationMatch`), a new file only where there is none (`If-None-Match: *`). A save over a file changed beside
    the server meanwhile fails with `409` ("the file was changed elsewhere meanwhile; try again to overwrite it")
    instead of overwriting it; the server then knows the version in the bucket, and saving again overwrites it. The same
    keeps a leader that lost its lease from overwriting what the next one wrote (see *Active/passive*). A deletion is
    not conditional.
  * **Hashes:** the server knows the SHA-256 of every file it wrote or read whole. It keeps those of the files it does
    not read at the start (all but the models) in the object `.camus/hashes.json` below the prefix, so that a server
    that starts anew compares and publishes without reading every image again. The folder `.camus` is the server's own:
    no file of the working tree can be named so.
  * **Folders** exist only while they hold a file, as in a database: **New folder** answers `501`, and a folder comes
    into being with its first page or file.
  * **Moves and copies** go through the server, as in every storage: it reads each file, writes all copies first and
    then deletes the originals, so that the journal and the approvals know what moved. A large upload goes up in parts,
    through a temporary file.
  * **A replica that stands by** (see *Active/passive*) lists the bucket and reads the models while it waits, and lists
    it again every `rescan`. The one that comes to lead lists it once more and reads only the models that changed since.
    With the other storages in buckets too, a replica takes over on any node, without a volume `ReadWriteMany`.
  * **The first content:** `camus seed <folder>` copies `<folder>/sites` into the mount `/sites`, `<folder>/themes` into
    `/themes` and so on, into every mount of the configuration of the editorial server (`-config`, `CAMUS_CONFIG`) that
    holds no file yet. A mount with content stays as it is, so a second run changes nothing, and two replicas may seed
    at once. Hidden files stay behind. It works for a directory or a database as well; `aws s3 sync` does the same for a
    bucket.
* **Garbage collection:** a blob that a publish uses again is made young again, at most every 5 minutes: in S3 it is
  copied onto itself, in Azure and Google its metadata is set. `grace` (default 1 h) has to be longer than the longest
  publish plus these 5 minutes. Large files go up in parts of 32 MB. In S3 a part a publish that failed left behind is
  removed by a lifecycle rule of the bucket ("delete incomplete multipart uploads after a day"); in Azure blocks that
  were never committed vanish after a week by themselves, and in Google an upload that was never finished.
* **Immutable objects (WORM):** a bucket of S3 with Object Lock, a container of Azure with immutable storage with
  versioning and a bucket of Google with Object Retention Lock keep objects that nobody can change or delete before a
  time, the owner of the account included (`objectstore.Retaining`: in S3 in the mode `COMPLIANCE`, in Azure under a
  locked immutability policy of each blob, in Google under a locked retention of each object, which also needs
  `storage.objects.setRetention`). Google turns Object Retention Lock on only when a bucket is created
  (`gcloud storage buckets create --enable-per-object-retention`), or for one that exists in its console. A legal hold
  keeps an object beyond that, until it is lifted (`Retaining.Hold`: in S3 with `s3:PutObjectLegalHold`, in Azure the
  legal hold of a blob, in Google a temporary hold). Camus itself keeps nothing there; it is the seam for a program
  built on Camus that keeps its audit log out of reach. `CAMUS_TEST_S3_WORM`, `CAMUS_TEST_AZURE_WORM` and
  `CAMUS_TEST_GCS_WORM` name such a bucket for the tests (Azurite has no immutability, fake-gcs-server no object
  retention).

### Kubernetes

[deploy/k8s](../deploy/k8s) holds the manifests for a local cluster with one node (Rancher Desktop, k3s, minikube), as a
Kustomize directory (for a cluster in operation see *Helm chart*): the editorial server (two replicas, of which one
works, see *Active/passive*) with a volume `camus-data` for the content, the accounts, the drafts, the journal and the
user settings; two to six live servers, as many as the load asks for (see *As many live servers as the load asks for*);
the release store on a volume `camus-releases`, which the editorial server writes and the live servers mount read-only;
what visitors search for on a volume `camus-search-statistics` and the visitor statistics on a volume `camus-analytics`,
which the live servers write and the editorial server reads (see [*Search*](SITES.md#search) and [*Visitor
statistics*](SITES.md#visitor-statistics)); the accounts of the visitors on a volume `camus-visitors`, which both write
(see [*Visitor accounts*](SITES.md#visitor-accounts); without `mail.smtp` the e-mails are in the log of the pod); and an
ingress that leads `editorial.localtest.me` to the editorial server and every other host to the live servers, which
choose the site by it (`localtest.me` and its subdomains lead to 127.0.0.1). The configurations of Camus are
[config/editorial.yaml](../deploy/k8s/config/editorial.yaml) and [config/live.yaml](../deploy/k8s/config/live.yaml),
with the built-in login. Two images are built locally: `camus:dev` from the Dockerfile, and `camus-content:dev`, the
content of the working tree (the sites, the site store and the library of `content/`, `themes/`, `extensions/`), which
the editorial server copies onto its volume on the first start only.

```bash
# Rancher Desktop (container engine moby): its Kubernetes sees what docker builds. The image on Debian (--target native) takes
# libwebp and libavif of the system: image variants several times as fast as with the encoders built in (see "Build")
docker build --target native -t camus:dev .
docker build -f deploy/k8s/content.Dockerfile -t camus-content:dev .
kubectl --context rancher-desktop apply -k deploy/k8s
# the first administrator: the command prints a one-time password
kubectl --context rancher-desktop -n camus exec deploy/camus-editorial -- /camus user add admin -role admin
```

Then sign in at http://editorial.localtest.me/_camus/ui/ and publish under "Changes": the live servers serve
http://demo.localtest.me/ (the demo site), http://blog.localtest.me/, http://kulturkreis.localtest.me/,
http://rundschau.localtest.me/, http://handbook.localtest.me/, http://fachtag.localtest.me/,
http://lindenhain.localtest.me/ and http://hoerweite.localtest.me/. A router with protection against DNS rebinding (a
FRITZ!Box, say) does not resolve names to 127.0.0.1: then the names go into `/etc/hosts`
(`127.0.0.1 editorial.localtest.me blog.localtest.me …`). Other clusters take the images differently: minikube builds
them itself with `minikube image build --build-opt=target=native -t camus:dev .` (and `-f deploy/k8s/content.Dockerfile`
for the other) and needs `minikube addons enable ingress` and, for 127.0.0.1, `minikube tunnel`; k3s on Linux imports
them with `docker save camus:dev camus-content:dev | sudo k3s ctr images import -`. A newly built `camus:dev` takes
effect with `kubectl -n camus rollout restart deploy`; a new content image changes nothing on a volume that has content
already (`kubectl delete namespace camus` starts afresh, without the content, the accounts and the releases). With
several nodes, `camus-releases`, `camus-search-statistics`, `camus-analytics`, `camus-visitors` and `camus-data` need
storage that several nodes can mount (ReadWriteMany: NFS, EFS, Longhorn; see
[volumes.yaml](../deploy/k8s/volumes.yaml)); images from a registry are set in
[kustomization.yaml](../deploy/k8s/kustomization.yaml). The garbage collection of the release store runs in the
editorial pod: `kubectl -n camus exec deploy/camus-editorial -- /camus gc` reports, `-apply` deletes. Grafana with a
dashboard and alerts for Camus, and Alloy collecting its log, metrics and traces: see *Grafana: dashboard, alerts and
Alloy* under *Observability*.

### Helm chart

For a cluster in operation, [deploy/helm/camus](../deploy/helm/camus) is a Helm chart (Helm 3 or 4, Kubernetes 1.30 or
newer) with what [deploy/k8s](../deploy/k8s) has: the editorial server with two replicas, of which one works (see
*Active/passive*); the live servers, as many as the load asks for; the five volumes; the notices to the live servers
with a token of their own; and an ingress for each, with HTTPS if wanted. Its images come from the registry (see
*Images* under *Build*): `ghcr.io/camus-cms/camus` of the version of the chart, and `ghcr.io/camus-cms/camus-content`
with what a new installation starts with.

```bash
helm install camus oci://ghcr.io/camus-cms/charts/camus -n camus --create-namespace -f my-values.yaml
# the first administrator: the command prints a one-time password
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
      clusterIssuer: letsencrypt     # an Issuer or ClusterIssuer of cert-manager in the cluster
persistence:
  accessModes: [ReadWriteMany]       # several nodes: see below
  storageClass: efs-sc
config:                              # camus.yaml of both servers, over what the chart writes
  mail:
    from: "Example <cms@example.org>"
    smtp: {host: smtp.example.org, port: 587, tls: starttls, username: camus, password_env: CAMUS_SMTP_PASSWORD}
extraEnv:
  - name: CAMUS_SMTP_PASSWORD
    valueFrom: {secretKeyRef: {name: camus-smtp, key: password}}
```

* **The configuration.** The chart writes `camus.yaml` of the editorial and the live servers itself: the folders on the
  volumes, the leader election, the notices, `editorial.url` from the host of the ingress. `config` comes on top of that
  for both servers, `editorial.config` and `live.config` for one of them; a list there replaces the list of the chart. A
  changed configuration restarts the pods with the upgrade. [values.yaml](../deploy/helm/camus/values.yaml) describes
  every value, and `helm template` shows what the chart makes of them.
* **HTTPS at the ingress.** With `ingress.tls.enabled` every host gets a certificate: cert-manager makes one per host
  from the Issuer or ClusterIssuer of `ingress.tls.certManager` and renews it (with Let's Encrypt the names must lead to
  the ingress already), or the one Secret of `ingress.tls.secretName` (`kubernetes.io/tls`, a wildcard certificate say)
  serves them all. Camus learns of HTTPS from `X-Forwarded-Proto`, which it takes from `trusted_proxies`: the private
  networks by default, better only the pod network of the ingress controller. A certificate names its hosts, so TLS
  needs the hosts of the sites in `ingress.live.hosts`, and a new site its `helm upgrade`; without TLS and without hosts
  the live ingress takes every host that no other ingress takes. Whether HTTP is redirected to HTTPS is up to the
  ingress controller: ingress-nginx does so for a host with TLS, Traefik with an entry point that redirects. Camus
  itself speaking HTTPS behind the ingress: see *HTTPS*.
* **Storage.** Five claims, ReadWriteOnce unless `persistence.accessModes` says otherwise, which is enough on one node.
  With several, those that several pods mount must be ReadWriteMany (NFS, EFS, Longhorn, Azure Files, Filestore;
  `persistence.storageClass`), or the pods run only on the node of a volume; or the release store lies in a bucket
  (`persistence.releases.enabled: false` and `config.publish.dir: s3://…`, see *Object storage*), and the live pods
  mount no volume for it. So may everything of the editorial server: with
  `persistence.data.bucket: s3://camus-example/editorial` the content lies below `content/<folder>` (see *The working
  tree in a bucket*), the drafts, the accounts and the other storages below prefixes of their own, and `data` is an
  `emptyDir` of `persistence.data.size` for the image variants, no claim; a replica that stands by then takes over on
  any node. The credentials come from the identity of the pod or from `extraEnv`. `existingClaim` takes a claim that is
  there already. `helm uninstall` leaves the claims (`persistence.keep`): the content, the accounts and the releases
  stay, and an installation of the same name finds them again. A volume that ignores case (Azure Files over SMB, its
  default; NFS tells them apart) works, as macOS and Windows do: Camus keeps to the names as the disk lists them, so
  that a path in another spelling finds nothing and a name that another spelling holds cannot be written (`409`), as on
  a disk that tells them apart. That costs a look at the folders on the way of every path, which Camus remembers until a
  folder changes.
* **The content to start with.** On its first start, the editorial server copies the folders `content.folders` of the
  image `content.image` onto an empty volume: by default the themes and the extensions, and no site (the first
  administrator makes the sites under **Sites**); with `[sites, site-store, library, themes, extensions]` the eight demo
  sites of [*Try it*](../README.md#try-it). Content of your own: an image with the folders under `/content`, as
  [deploy/k8s/content.Dockerfile](../deploy/k8s/content.Dockerfile) builds it from the working tree. A new content image
  changes nothing on a volume that has content; `content.enabled: false` starts with an empty working tree. With
  `persistence.data.bucket` two init containers copy the folders of the image into the folders of the bucket that hold
  no file yet (`camus seed`).
* **Images.** `image.variant: native` takes the image on Debian (see *Build*), `image.repository` with
  `imagePullSecrets` one of your own registry.
* **The tokens of the notices and of the work** the chart makes on the first installation and keeps across upgrades;
  `notify.existingSecret` and `editorial.workers.existingSecret` take one of your own. The replicas of the editorial
  server that stand by make image variants for the leader (`editorial.workers.enabled`, see *Replicas that work for the
  leader*).
* **Metrics, alerts and dashboards** for a Prometheus that the Prometheus Operator runs (kube-prometheus-stack):
  `metrics.enabled` has both servers serve their metrics on the port `metrics` (9464), and makes a PodMonitor that names
  them `camus-editorial` and `camus-live` as through OTLP, a PrometheusRule with the alerts of
  [alerts.yaml](../deploy/monitoring/alerts.yaml) and two ConfigMaps with the dashboards, which the sidecar of Grafana
  takes by the label `grafana_dashboard` (see *Observability*). kube-prometheus-stack chooses monitors and rules by the
  label `release` of its own installation: `metrics.podMonitor.labels` and `metrics.prometheusRule.labels` give it to
  them. Through OTLP instead (to Alloy, say) `extraEnv` sets the variables, as in
  [values.yaml](../deploy/helm/camus/values.yaml).

  ```yaml
  metrics:
    enabled: true
    podMonitor: {labels: {release: kube-prometheus-stack}}
    prometheusRule: {labels: {release: kube-prometheus-stack}}
  ```
* **Not in it:** the notices over TLS (see *Live servers hear of every release*; with `live.extraVolumes`,
  `editorial.extraVolumes` and the `config` of both they can be added), the audit server, Alloy and the probes of the
  sites from outside (see *The sites from outside*).

### As many live servers as the load asks for

In Kubernetes a HorizontalPodAutoscaler ([autoscaling.yaml](../deploy/k8s/autoscaling.yaml)) sets how many live pods
run: two at least, so that one can fail or be replaced while the other serves, six at most (on a larger cluster as many
as its nodes carry). It weighs the CPU they use against what they ask for (`resources.requests.cpu` in
[live.yaml](../deploy/k8s/live.yaml), 200m): above 70 % on average it adds pods at once; once the load has stayed below
that for five minutes, it takes one away every two minutes. A live server may come and go at any time:

* **When it starts** it reads the active release and is ready once it serves it; from then on the editorial server tells
  it of every release that goes live (see *Live servers hear of every release*: the headless Service names every ready
  pod).
* **What it counts** (what visitors search for, the visits) goes into files of its own on the shared volumes, named by
  the pod, and is written once more when the pod ends; the editorial server adds up those of every pod. The accounts of
  the visitors and the key of their sessions lie on their volume: a visitor stays signed in whichever pod answers. So do
  the counters of the sign-in limits: more pods give nobody more attempts.
* **When it ends** it waits five seconds first (`preStop`, Kubernetes 1.30 or newer), as the ingress and the nodes learn
  only a moment later that the pod is gone; then it takes no new requests, writes what it counted and lets the requests
  that run finish (`terminationGracePeriodSeconds: 40`).
* **A new pod starts cold:** its cache of pages is empty, it builds the search index of a site on the first search
  there, and it makes the image variants a release lacks once more. Hence the slow way down.

Kubernetes measures the CPU with the metrics-server, which k3s, Rancher Desktop and most clusters of a cloud bring along
(minikube: `minikube addons enable metrics-server`); `kubectl -n camus get hpa` shows what the autoscaler sees and how
many pods it wants. Memory is no measure for it (a pod keeps what its page cache may hold, whatever the load), and the
editorial server is not scaled (one replica works, the others stand by, see *Active/passive*). A PodDisruptionBudget
lets a drain of a node take at most one live pod at a time. To scale by the requests instead of the CPU
(`http.server.request.duration`, see *Metrics and traces*), KEDA or the Prometheus Adapter hands their rate to the
autoscaler; Camus needs nothing for it. The Deployment names no number of replicas: the autoscaler sets it.

### Live servers hear of every release

A live server looks for a new release when requests come, at most once in `live.poll_interval` (2 seconds unless
configured); while none come it asks the release store nothing (see *Scaled to zero*). The editorial server can also
tell every live server of a release the moment it goes live, a rollback, an emergency publish and one that went
live at its time included (package `internal/livenotify`). The live servers then serve it at once, and
`live.poll_interval` can be longer, which with the release store in a bucket saves requests:

```yaml
# camus.yaml of the live servers
live:
  poll_interval: 30s
  notify:
    listen: ":8081"                 # a port of its own, which no ingress leads to
    token_env: CAMUS_NOTIFY_TOKEN

# camus.yaml of the editorial server
live:
  poll_interval: 30s                # as for the live servers: the plugins wait three times as long for one that did not answer
  notify:
    servers: ["http://camus-live-notify:8081"]
    token_env: CAMUS_NOTIFY_TOKEN
    # timeout: 15s                  # how long it tries to reach a live server
```

* **What a notice does:** it says no more than "look now" (`POST /v1/release`). The live server reads which release is
  live from the release store, as it does at every look, and answers with the release it serves then and its name (the
  host name, in Kubernetes the pod); `GET /v1/release` answers only which one it serves. A notice that is forged or old
  can make a live server serve nothing but what is live; one it missed (it was restarting, the network was away), it
  makes up for at its next look.
* **Every live server:** an entry of `servers` is the address of one live server, or a name with several addresses,
  which stands for each of them: in Kubernetes a headless Service (`clusterIP: None`) over the live pods, whose name has
  the address of every ready pod. The editorial server asks each again (after 250 ms, then twice as long each time)
  until it serves the release or `timeout` has passed; a newer release ends the asking, and is told of instead. Only the
  editorial server that works tells them (see *Active/passive*).
* **Security:** the port is not that of the pages (`listen`), so that no ingress and no CDN leads to it, and every
  request carries the token of `token_file` or of the variable `token_env` (`Authorization: Bearer`), the same on both
  sides; a live server with a wrong one answers 401 and is not asked again. The token keeps others from making the live
  servers look at the store again and again; in Kubernetes a NetworkPolicy lets only the editorial pods reach the port.
  A server reads the token when it starts, and does not start without it; a command that loads the configuration,
  `camus user` say, does without it. Without TLS the token crosses the network in clear text (see *Over TLS* below).
* **The plugins** hear of a release as soon as every live server answered that it serves it, not three times
  `live.poll_interval` later (see [*Plugins*](HANDBOOK.md#plugins)). If one does not serve it, they wait as before.
* **A longer `poll_interval`** delays only what a notice did not reach: a live server that missed one, and on the
  editorial server the site store written from outside (through its API it reads it at once). The editorial server hears
  of every release that goes live itself, a rollback too: the plugins and the e-mails of the subscriptions do not wait
  for its look.
* **Seeing it:** **Releases** shows above the list how many live servers serve the release that went live last ("2 of 2
  live servers serve …") and lists those that do not, with what they serve or why they did not answer
  (`GET /_camus/api/live-servers`). The editorial server logs each that did not, and counts the notices in
  `camus.release.notices` by result: `served`, `other` (it serves another release still) and `failed` (it did not
  answer); the alert `CamusLiveNoticesFailing` fires when no live server took one for an hour.

#### Over TLS

In a cluster whose NetworkPolicy lets only the editorial pods reach the port, or with a mesh, a token in clear text may
do; between machines the notices go over TLS:

```yaml
# camus.yaml of the live servers
live:
  notify:
    listen: ":8081"
    token_env: CAMUS_NOTIFY_TOKEN
    tls:
      cert: /etc/camus/notify/tls.crt   # its certificate, for the name in servers
      key: /etc/camus/notify/tls.key
      ca: /etc/camus/notify/ca.crt      # it hears only an editorial server with a certificate of this CA

# camus.yaml of the editorial server
live:
  notify:
    servers: ["https://camus-live-notify:8081"]
    token_env: CAMUS_NOTIFY_TOKEN
    tls:
      cert: /etc/camus/notify/tls.crt   # the certificate it shows the live servers
      key: /etc/camus/notify/tls.key
      ca: /etc/camus/notify/ca.crt      # it trusts the certificates of the live servers of this CA alone
```

* **Each side** shows the certificate of `cert` and trusts the CA of `ca`: the two sections are alike, and a Secret of
  cert-manager (`tls.crt`, `tls.key`, `ca.crt`) fits either. Without `ca` a live server hears every editorial server
  that has the token (TLS, but not mutual), and the editorial server trusts the roots of the system; without `cert` and
  `key` the editorial server shows no certificate. An entry of `servers` of `http` beside `tls` is refused.
* **The name:** the editorial server checks the certificate of every address of a name against that name, so one
  certificate for `camus-live-notify` serves every pod behind the headless Service.
* **A certificate it does not trust** (of another CA, for another name) ends the asking at once, and *Releases* shows
  why. Renewed files are read again, as those of `tls.certs` (see *HTTPS*). The token stays: TLS does not replace it.

In Kubernetes cert-manager makes the CA and the two certificates, and a projected volume puts the Secret beside the
configuration:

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
# the volume of /etc/camus in the live pods (camus-editorial-notify-tls in the editorial pods)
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

[deploy/k8s](../deploy/k8s) does it this way, with `poll_interval: 30s`: the live pods have a port `notify` (8081), the
headless Service `camus-live-notify` and a NetworkPolicy, and the token is the Secret `camus-notify` of
[kustomization.yaml](../deploy/k8s/kustomization.yaml), which is for a cluster on your own machine only; anywhere else
make one of your own and drop the generator there:

```bash
kubectl -n camus create secret generic camus-notify --from-literal=token="$(openssl rand -hex 32)"
```

### Active/passive

In Kubernetes the editorial server can run as several replicas, of which one works, the **leader**, while the others
stand by and take over when it fails (package `internal/leader`); elsewhere a lease in a bucket does the same (see
*Scaled to zero*). [deploy/k8s](../deploy/k8s) runs two:

```yaml
editorial:
  leader:
    lease: camus-editorial     # the Lease (coordination.k8s.io) in the namespace of the pods: which replica works
    service: camus-editorial   # the Service without a selector that leads to it
```

* **Who works.** The replicas campaign for the Lease. The leader renews it every 2 seconds and points the Service at
  itself: the Service has no selector, and the leader writes its EndpointSlice with its own address (`POD_IP`, from the
  downward API) and the port of `listen`. A standby builds nothing until it leads (it may make image variants for the
  leader, see *Replicas that work for the leader*); it answers the probes (alive and ready, so that a rollout goes on)
  and every other request with 503. `kubectl -n camus get lease camus-editorial` names the leader.
* **Handing over.** A leader that is stopped (an update, a drained node, a deleted pod) takes no more requests, gives
  those running 15 seconds, stops the work in the background (the preparation of releases, the requests going live at
  their time: what is unfinished waits in the store for the next leader) and then hands the lease on: a standby takes
  over as soon as its editorial server has started (in the local cluster the editors waited under 2 seconds). When the
  leader fails instead, a standby takes the lease once it has run out, 15 seconds after it was last renewed. A leader
  whose container starts again takes its lease back at once.
* **Never two at once.** The locks of the editorial server are in its process. A leader that could not renew the lease
  for 10 seconds (the API server is out of reach) stops at once, finishing nothing, and starts again as a standby; a
  standby takes a lease only when it has seen it unchanged for 15 seconds, by its own clock. A leader that was frozen
  for longer (a paused container, a stalled machine) refuses the requests it finds waiting when it wakes, and stops;
  only its work in the background may take a step in the milliseconds before.
* **What a takeover loses:** the requests running when the leader fails, the counters of the login throttle and of the
  AI assistance (they are per process), and the caches (built anew). The sessions stay (`secret.key` is on the volume or
  in the bucket), and so do the drafts, the journal, the tasks and what waits to be published or to go live.
* **Storage.** Every replica mounts the same volumes. With several nodes they must be ReadWriteMany (see above);
  otherwise both replicas run on the node of the volume and do not survive its failure. With the working tree and the
  other storages in buckets (see *The working tree in a bucket*) there is no volume to share.
* **Rights.** A service account with a Role for the Lease and the EndpointSlice of that name, nothing else (see
  [editorial.yaml](../deploy/k8s/editorial.yaml)).
* **Monitoring.** `camus.editorial.leader` is 1 on the leader and 0 on a standby; the alert `CamusNoEditorialLeader`
  fires when every replica has stood by for minutes.
* **kubectl.** `kubectl port-forward svc/camus-editorial` does not work on a Service without a selector: forward to the
  pod of the leader. `kubectl exec deploy/camus-editorial` takes either replica; `camus user` works in both, since they
  share the accounts.
* **Switching over** from a single editorial server: it does not campaign for the lease, so scale it to 0 before
  applying (`kubectl -n camus scale deploy camus-editorial --replicas 0`), or for a moment two work at once. The
  EndpointSlice Kubernetes made for the Service while it had a selector stays behind, empty:
  `kubectl -n camus delete endpointslice -l endpointslice.kubernetes.io/managed-by=endpointslice-controller.k8s.io,kubernetes.io/service-name=camus-editorial`.

### Replicas that work for the leader

The image variants are the longest part of a publish (see [*Image variants*](CONCEPTS.md#image-variants)). The replicas
that stand by make them for the leader, beside it, so that a release is ready sooner (package `internal/workers`).
[deploy/k8s](../deploy/k8s) and the Helm chart switch it on:

```yaml
editorial:
  leader: {lease: camus-editorial, service: camus-editorial}
  workers:
    listen: ":8082"                                    # a replica standing by takes work here; no ingress leads to it
    servers: ["http://camus-editorial-workers:8082"]   # where the leader finds them: a headless Service stands for every pod
    token_env: CAMUS_WORK_TOKEN                        # or token_file: the same token for all of them
    # timeout: 2m                                      # how long one variant may take at a replica before the leader makes it itself
    # tls: {cert: /certs/tls.crt, key: /certs/tls.key, ca: /certs/ca.crt}   # as for live.notify, mutual with ca on both sides
```

* **How.** The leader writes the release into the release store as before, up to its variants, and asks every address of
  `servers` (each address a name stands for) who answers: the name of the replica, the configuration of its variants and
  how many it makes at a time (`media.variants.concurrency`). Then the leader and the replicas take the variants one
  after another, the leader as many at a time as its own `concurrency`. A replica reads the picture from the release
  store, converts it, keeps the variant there, named by its hash, and answers with the hash; the leader writes the
  release. The release store is the one they share anyway (a volume, or a bucket), so nothing goes over the wire but the
  job and the hash.
* **Who.** Only a replica that stands by takes work: `listen` needs `editorial.leader`, and a replica that comes to lead
  closes the port at once. The leader's own address, which the headless Service names too, answers nothing. A replica
  whose `media.variants` differ from those of the leader gets nothing (a warning in the log of the leader): it would
  make other variants.
* **When one fails.** A replica that does not answer, answers with an error or takes longer than `timeout` gets nothing
  more for that release, and the leader makes the variant itself (a warning). A variant made twice does no harm: it is
  the same, under the same hash. What a replica stored for a release that is never written, the garbage collection
  removes after its grace.
* **Security.** Every request carries the token (`Authorization: Bearer`); in deploy/k8s and the Helm chart a
  NetworkPolicy lets only the editorial pods reach the port. A replica reads the release store and adds variants to it,
  nothing else.
* **Kubernetes.** [editorial.yaml](../deploy/k8s/editorial.yaml) has the port `work` (8082) and the headless Service
  `camus-editorial-workers`; the token is in the Secret `camus-work`, which
  [kustomization.yaml](../deploy/k8s/kustomization.yaml) generates with a fixed value for the cluster on your own
  machine only. Anywhere else make one of your own and drop the generator:

  ```bash
  kubectl -n camus create secret generic camus-work --from-literal=token="$(openssl rand -hex 32)"
  ```

  In the Helm chart `editorial.workers.enabled` (default `true`) switches it, and `editorial.workers.existingSecret`
  names a Secret of your own (key `token`); without it the chart makes one and keeps it across upgrades.
* **Watching it.** `camus.publish.variants` counts the variants of the releases by `camus.publish.by` (`self`,
  `worker`); the log of the leader names the replicas it found and, for every release, how many variants each made.
* **Measured** in the local cluster (Rancher Desktop, the image `native`, `concurrency: 2`), all of the demo content,
  1,775 variants: each pod limited to one CPU, as if each had a machine of its own: one replica made them in 106
  seconds, two in 55 (the leader 922, the other 853), and the whole publish took 78 seconds instead of 129. Where the
  replicas share the CPUs of one node and the leader does not use them up, a higher `media.variants.concurrency` does as
  much: without the limit, on the 3 CPUs of the one node, two replicas took 66 seconds and one 70.

## Observability

Camus writes its log to stdout and can send metrics and traces with OpenTelemetry (`internal/telemetry`). Nothing leaves
the server unless it is configured.

### Log

One line of JSON per event on stdout, where Kubernetes, journald and every collector of logs take it from (Grafana Alloy
into Loki, the CloudWatch agent, Fluent Bit …). In the configuration:

```yaml
log:
  level: info    # debug | info | warn | error
  format: json   # json | text (to read it yourself)
  access: true   # a line for every request; false when the proxy in front logs them already
  server_timing: false  # true: every answer says how long it took in the header Server-Timing (see below)
```

#### Access log

Every request gets a line `"msg":"request"`, the probes of Kubernetes excepted:

```json
{"time":"…","level":"INFO","msg":"request","method":"GET","host":"blog.example.org","path":"/media/hero.jpg","status":200,
 "ms":0.92,"bytes":5348,"kind":"variant","site":"blog","cache":"hit","referer":"www.google.com","trace_id":"a70d545d…"}
```

| Field | Meaning |
|---|---|
| `kind` | what was asked for: `page`, `asset` (a theme file), `media`, `variant` (an image variant), `sitefile` (robots.txt, sitemap), `notfound` (the not-found page of the site), `query` (the query of the pages, `/-/pages.json`), `api`, `ui`, `auth`, `other` |
| `site` | the site that answered |
| `cache` | for pages and theme files `hit`, `miss` or `wait` (it waited for another request rendering the same); for image variants `release` (the release holds it), `hit` or `miss` (converted now) |
| `user` | who is signed in (the editorial server) |
| `referer` | the host of the page a visitor came from, only that of another site (a search engine, a link) |
| `bot` | `true` for programs: crawlers, link previews, monitors, health checks, curl, load tests; known by a mark in their User-Agent, or by one that does not begin with `Mozilla/` as that of every browser does |
| `agent` | the name of the program, from its User-Agent without the version (`Googlebot`, `ELB-HealthChecker`, `curl`; `-` when it gives none); only for programs: of a browser nothing is logged |
| `trace_id` | the trace of the request: every other line logged for it has it as well (an error, saving, publishing), and so has its trace in Tempo or Jaeger |

The access log holds no IP address and nothing of a browser (of a program its name), and of the referrer only its host.
The sign-ins to the editorial server log the address of the client (`login`, `login failed`: whoever looks into an
attack on the accounts of the editors needs it); those of the visitors and their forms do not (see [*Visitor
accounts*](SITES.md#visitor-accounts)). Every request gets a trace ID, even without any exporter, and one that comes
with a W3C `traceparent` header from a proxy continues its trace.

#### Server-Timing

With `log.server_timing: true` every answer of the server, the probes excepted, has the header
[`Server-Timing`](https://www.w3.org/TR/server-timing/), which the developer tools of the browsers show beside the
timing of the request: `total` how long the server took before it began to send it, `render` how long of that it
rendered (only where it rendered for this request), `cache` what the cache did (as in the access log), in milliseconds:

```
Server-Timing: total;dur=41.2, render;dur=37.9, cache;desc=miss
```

What is slow on one page shows there at once, without a trace. Off by default: the header tells every visitor of the
live sites what came from the cache and how long a page took; turn it on where only you look (a staging server, the
editorial server), or for as long as you look. The traces and the metrics (OpenTelemetry) measure the same for every
request, kept and summed up.

#### Audit events

The editorial and the audit server record every action that changes the content, the rights or the operation before it
takes place, and every sign-in: a line `"msg":"audit"` with `action` (`request.start`, `content.write`,
`release.activate`, `approval.approved`, `auth.login`, `user.update` …), `actor` (user, roles, how they signed in,
session, address), `target`, the hashes `before` and `after`, `result`, `request` and `details`. Every writing request
of the editorial API begins with `request.start` and ends with `request.end`; the events in between name it. What cannot
be recorded does not happen: the request is refused. The events hold no e-mail address, no display name and no password,
and content only by its hash. The commands of the terminal (`camus user`, `camus gc -apply`) have no log of their own
and record nothing; a program of its own that runs `app.Main` registers a recorder of its own (`audit.Register`, see
`internal/audit`), which records them as well. A recorder with work of its own while a server runs (heartbeats, say) is
an `audit.Starter`: the editorial and the audit server start it. One that keeps the content of what is written
(`audit.ContentKeeper`) gets the content of every save before it is recorded, so that the states between two releases
can be read back as well: the history of a page shows them (see [*History of a page*](EDITORIAL.md#the-editorial-ui)).
Every change of the journal goes into the audit before it: a write, and every entry Camus adds to it besides
(`journal.record`: the changes taken from a workspace, and whoever keeps a conflict). So a recorder can vouch for the
journal (`journal.Witness`) and for the log of the approvals (`publish.ApprovalWitness`, which hears of an event once
more, with `result: failed`, where the log cannot take it): the four-eyes approval then decides only by what it heard.

#### The configuration at the start

Every start of a server records its configuration in `server.start` (`details.config`, see `config.Record`): the file
with its SHA-256, and each section of the file (a key at the top: `authz`, `approval`, `listen`, the section of a
package) with its value as the file writes it, before the defaults, and the SHA-256 of that value in JSON with the keys
in order; in `overrides`, what the command line or its variables gave instead of the file (`mode`, `listen`,
`live.listen`). A comment or another way of writing YAML changes the hash of the file, not that of a section. So the log
shows with which rules a server ran. A recorder that keeps the starts compares each with the one before it of the same
mode (`Record.Changes`) and names the sections that changed in `changed`, with `since`, the time of that start. The
record holds no secret, as the configuration holds none (see [*Secrets*](SETUP.md#security)).

### Metrics and traces (OpenTelemetry)

They are configured by the environment variables of OpenTelemetry, as every collector and the OpenTelemetry Operator
expect, with one difference from the specification: without an exporter in `OTEL_TRACES_EXPORTER` or
`OTEL_METRICS_EXPORTER`, nothing is exported.

| Variable | |
|---|---|
| `OTEL_TRACES_EXPORTER` | `otlp`, `console` or `none` (default) |
| `OTEL_METRICS_EXPORTER` | `otlp`, `prometheus`, `console` or `none` (default); several with commas: `otlp,prometheus` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | the collector: default `http://localhost:4318` (`:4317` with grpc); `https://…` with TLS |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` (default) or `grpc` |
| `OTEL_EXPORTER_OTLP_HEADERS` | what the collector needs to let it in, such as `Authorization=Basic …` for Grafana Cloud (from a secret) |
| `OTEL_EXPORTER_PROMETHEUS_HOST`, `OTEL_EXPORTER_PROMETHEUS_PORT` | where Prometheus scrapes `/metrics`: default `localhost:9464`, never the port of the sites; `0.0.0.0` in a pod |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | which requests are traced: default all; `parentbased_traceidratio` with `0.1` one in ten |
| `OTEL_METRIC_EXPORT_INTERVAL` | how often the metrics go out through OTLP, in milliseconds (default 60000); to Alloy less than a minute, as it closes a connection after a minute without requests and a send every minute now and then fails with "broken pipe" |
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | the service is `camus-live`, `camus-editorial` or `camus-audit`, its instance the name of the host (of the pod) |
| `OTEL_SDK_DISABLED` | `true` switches it all off |

| Metric | Attributes | |
|---|---|---|
| `http.server.request.duration` (histogram, s) | method, status, `camus.site`, `camus.kind` | every request but the probes |
| `http.server.active_requests` | method | the requests being answered |
| `camus.cache.requests` | `camus.cache.result` (hit, miss, wait), `camus.kind` | the cache of rendered pages and theme files |
| `camus.cache.entries`, `camus.cache.size` (bytes), `camus.cache.budget` (bytes), `camus.cache.evictions` | `camus.cache.name` (pages, variants, releases) | evictions: the budget is spent, for pages `cache.max_size` too small, for variants `media.variants.memory_cache_bytes` |
| `camus.render.duration` (histogram) | `camus.site`, `camus.kind` | rendering a page (not what came from the cache) |
| `camus.search.requests` | `camus.site` (`all` in the editorial UI across the sites), `camus.search.kind` (page, suggest, editorial), `camus.search.result` (found, none) | the searches (see [*Search*](SITES.md#search)) |
| `camus.search.duration` (histogram) | `camus.site`, `camus.search.kind` | running a query (not building the index) |
| `camus.variants.conversion.duration` (histogram) | `camus.image.format` | converting an image into a variant |
| `camus.variants.waiting` | | conversions waiting for a slot (`media.variants.concurrency`) |
| `camus.release.checks` | `camus.release.check` (unchanged, switched, failed, refused) | live: the checks for a new release; refused: its seal does not check, or it is earlier than the one served |
| `camus.release.active` | `camus.release` | live: the release a replica serves (value 1) |
| `camus.release.notices` | `camus.notice.result` (served, other, failed) | editorial: the notices of a release to the live servers, one per live server (see *Live servers hear of every release*) |
| `camus.editorial.leader` | | editorial, with `editorial.leader`: 1 on the replica that works, 0 on one that stands by |
| `camus.tls.certificate.expires` (s) | `camus.tls.certificate` (its file) | when each certificate of TLS a server shows expires, in seconds since 1970 (`tls.certs`, `tls.acme`, `live.notify.tls`, see *HTTPS*) |
| `camus.publish.preparation.duration` (histogram) | `camus.publish.kind`, `camus.publish.result` | preparing a release: its variants, writing it, making it live |
| `camus.publish.preparations` | `camus.publish.kind`, `camus.publish.result` (ok, failed) | releases prepared, counted from 0 for every kind when the server starts (so that the first that fails shows in `increase()`) |
| `camus.publish.preparations.queued` | | preparations waiting or running |
| `camus.publish.variants` | `camus.publish.by` (self, worker) | image variants of the releases, made by the leader or by a replica standing by (see *Replicas that work for the leader*) |
| `camus.publish.scheduled` | `camus.publish.result` (live, missed) | changes with a time whose time came (see [*Scheduled publishing*](CONCEPTS.md#scheduled-publishing)) |
| `camus.publish.scheduled.delay` (histogram, s) | | how long after its time a request went live |
| `camus.auth.logins` | `camus.auth.result` (success, failed, throttled, refused), `camus.auth.via` | sign-ins |
| `camus.ai.requests`, `camus.ai.duration`, `camus.ai.tokens` | `camus.ai.function`, `camus.ai.result`, `camus.ai.model`, `camus.ai.tier`, `camus.ai.direction` | the AI assistance |
| `camus.mail.messages` | `camus.mail.kind` (invitation, registration, approval, notification, password, signin, through, address, subscription, announcement, newsletter, form, form-copy, form-confirm, test; editorial: request, decision, task, catalog, overwritten, digest, password, through), `camus.mail.result` (sent, refused, failed, logged) | every e-mail: refused, the mail server refused the recipient for good; logged, without `mail.smtp` |
| `camus.visitor.forms` | `camus.site`, `camus.visitor.form` (register, subscribe, forgot, link, through, form), `camus.visitor.result` (accepted, bot, expired, noscript, throttled, limited, invalid, full, pending) | live: the forms of the visitors; bot, expired and noscript are what the protection against programs turned away, limited the forms to an address that got enough e-mails (answered as if taken), full the forms sent to a form page that takes no more entries, pending the entries that wait for their address to confirm them (accepted only then) |
| `camus.visitor.logins` | `camus.site`, `camus.visitor.result` (success, failed, throttled, pending) | live: the sign-ins of the visitors (see [*Visitor accounts*](SITES.md#visitor-accounts)) |
| `camus.analytics.views`, `camus.analytics.visits` | `camus.site`; the views `camus.analytics.device` (desktop, mobile, tablet) as well | live: the page views and the visits as the visitor statistics count them (with `analytics.dir`, see [*Visitor statistics*](SITES.md#visitor-statistics)) |
| `camus.analytics.events` | `camus.site`, `camus.analytics.event` (download, subscribe, form, comment, register, sign-in, outbound) | live: the files of the sites opened, the forms of the visitors taken and the links to other sites followed (with the script of the site) |
| `camus.analytics.posing` | `camus.site` | live: the requests for pages and files left out as programs posing as a browser (no `Accept-Language`, or no `Sec-Fetch-Mode: navigate` where the browser sends it); rising as the views fall, a proxy in front of the live servers drops these headers |
| `camus.analytics.visitors`, `camus.analytics.bounces` | `camus.site` | editorial: the visitors of each site today so far, and those of them who went on from no page; from the counts of every live server, read when the metrics are collected, once a minute at most, back to 0 when a day begins in the time zone of the site |
| `camus.analytics.goal.visitors` | `camus.site`, `camus.analytics.goal` | editorial: the visitors of today who reached a goal of the site |
| `camus.subscriptions` | `camus.site`, `camus.subscription.rhythm` (soon, weekly) | editorial: the subscriptions of the overviews (see [*E-mail subscriptions*](SITES.md#e-mail-subscriptions)) |
| `camus.announcements.queued`, `camus.announcements.age` (s) | | editorial: the e-mails of new entries in the outbox, and how long the oldest has waited |
| `camus.newsletter.failed` | `camus.site` | editorial: the articles of newsletters whose e-mail cannot be made (their page fails to render); they wait, and the others go |
| `camus.mail.queued`, `camus.mail.age` (s) | | editorial: the e-mails to the people of the editorial server in their queue (see [*E-mails to the editors*](SETUP.md#e-mails-to-the-editors)), and how long the oldest has waited |
| `camus.plugin.events` | `camus.plugin`, `camus.plugin.event`, `camus.plugin.result` (delivered, retried, failed) | editorial: the events sent to the plugins (see [*Plugins*](HANDBOOK.md#plugins)) |
| `camus.plugin.actions` | `camus.plugin`, `camus.plugin.action`, `camus.plugin.result` (ok, failed) | editorial: the actions started |
| `camus.plugin.checks` | `camus.plugin`, `camus.plugin.result` (answered, failed) | editorial: the requests of the checks of the plugins before a release (see [*Checks before a release*](PLUGINS.md#checks-before-a-release)); one that failed held the release |
| `camus.plugin.events.waiting`, `camus.plugin.events.failed`, `camus.plugin.up` | `camus.plugin` | editorial: the events that wait for a plugin and those it did not take; 1 while it answers (`up` on the live servers too, for the plugins with `live: true`) |
| `camus.plugin.functions` | `camus.plugin`, `camus.plugin.function`, `camus.plugin.result` (answered, kept, stale, none) | live and preview: the calls of the functions of the plugins from the templates (see [*Functions and routes on the live servers*](PLUGINS.md#functions-and-routes-on-the-live-servers)) |
| `camus.plugin.requests` | `camus.plugin`, `camus.plugin.result` (answered, limited, busy, failed) | live: the requests of visitors to the routes of the plugins |
| `camus.store.duration` (histogram, s) | `camus.store` (releases, visitors, search.statistics, analytics, drafts …), `camus.store.service` (s3, azblob, gs, dir), `camus.store.operation` (get, put, list …), `camus.store.result` (ok, failed) | every operation on a store in a bucket, and on the visitors and the statistics in a directory (see *Object storage*); failed: an error, not an answer such as "not found" |
| `go.*` | | the Go runtime: memory, goroutines, garbage collection |

Prometheus writes underscores for the dots and adds the unit: `http_server_request_duration_seconds`,
`camus_cache_requests_total`. A trace holds a span for the request (`GET page`, `GET variant`, `POST api` …), in it one
for each phase of the pipeline (`phase authz` to `phase render`; each holds those after it, its own time is the rest),
`convert image` for a variant made for the request, `publish` and `prepare release` (in the background, linked to the
request that asked for it) and `ai translate` and the like for the AI service.

What to watch: `readyz` of the live servers, the share of 5xx and the 95th percentile of `http.server.request.duration`
per site, `camus.release.checks` with `failed` and replicas whose `camus.release.active` differs for longer than a few
poll intervals, `camus.release.notices` with `failed`, `camus.cache.evictions`, `camus.variants.waiting`, failed
preparations, a burst of `camus.auth.logins` or `camus.visitor.logins` with `failed` or `throttled`,
`camus.mail.messages` with `failed`, a `camus.announcements.age` or `camus.mail.age` of more than an hour, a
`camus.newsletter.failed` above 0, a `camus.plugin.up` of 0 or a `camus.plugin.events.failed` above 0,
`camus.store.duration` with `failed` or slow, and a burst of `camus.visitor.forms` with `limited` (somebody sends forms
with addresses of others, to flood their mailboxes). And from outside, whether the sites answer at all (see *The sites
from outside*).

#### Prometheus instead of OTLP

With `OTEL_METRICS_EXPORTER=prometheus` and `OTEL_EXPORTER_PROMETHEUS_HOST=0.0.0.0` a Prometheus of your own scrapes
port 9464; an editorial and a live server on one host need two ports. The dashboard and the alerts below fit as well,
once the label `job` is the service (`camus-editorial`, `camus-live`), as through OTLP: they find the services of Camus
by `target_info`. In Kubernetes with the Prometheus Operator (kube-prometheus-stack) the Helm chart does all of it with
`metrics.enabled` (see *Helm chart*): the port `metrics`, a PodMonitor that names the jobs so, the alerts as a
PrometheusRule and the dashboards for the sidecar of Grafana.

### Grafana: dashboard, alerts and Alloy

[deploy/monitoring](../deploy/monitoring) holds what Grafana needs to show Camus, on this computer, in a Kubernetes
cluster and on a VM:

| File | |
|---|---|
| [grafana/camus.json](../deploy/monitoring/grafana/camus.json) | the dashboard *Camus*: whether the sites answer from outside and the certificates they show there, requests by site and kind, errors and durations, the cache and how much of its budget it uses, rendering, image conversions, the release of each live server, the notices to them, publishing and the requests with a time, sign-ins, which replica of the editorial server works, the certificates, the stores, the plugins with their functions and routes, the AI assistance, the search, the e-mails to the editors and the articles of newsletters that cannot be sent, the Go runtime, and the warnings, errors and failed requests from the log; every release that went live is a mark across the panels (switch *Releases*); its variables choose the data sources, the services and the sites |
| [grafana/camus-visitors.json](../deploy/monitoring/grafana/camus-visitors.json) | the dashboard *Camus visitors*: the visits, visitors and goals of the sites from the metrics, the page views, pages and sources from the access log (see *Visitors in Grafana*) |
| [alerts.yaml](../deploy/monitoring/alerts.yaml) | the alerts, a rule file of Prometheus (see below) |
| [compose.yaml](../deploy/monitoring/compose.yaml) | Grafana with Prometheus, Tempo and Loki on this computer (the image `grafana/otel-lgtm`), with the dashboard and the alerts |
| [kustomization.yaml](../deploy/monitoring/kustomization.yaml), [config.alloy](../deploy/monitoring/config.alloy) | the same in the local cluster, with Grafana Alloy, which takes the log of the pods to Loki and asks for the addresses of [sites.yaml](../deploy/monitoring/sites.yaml) (see *The sites from outside*) |
| [vm/](../deploy/monitoring/vm) | Alloy on a VM: the log from the journal, the metrics and traces, the disks, the addresses of `sites.yaml`; to Grafana Cloud or to a Grafana of your own |

**On this computer:**

```bash
docker compose -f deploy/monitoring/compose.yaml up -d
OTEL_TRACES_EXPORTER=otlp OTEL_METRICS_EXPORTER=otlp OTEL_METRIC_EXPORT_INTERVAL=5000 go run ./cmd/camus -config configs/camus.yaml
```

Then http://localhost:3000/d/camus shows the dashboard, *Explore* the traces (Tempo, service `camus-editorial`) and the
metrics. The log stays in the terminal: the panels of the log fill in the cluster and on a VM, where Alloy collects it.
`docker compose -f deploy/monitoring/compose.yaml down -v` removes it all, with what it has stored.

**In the local cluster** (see *Kubernetes*) the monitoring gets a namespace of its own, and Camus is applied with an
overlay that sets the variables (OTLP to Alloy):

```bash
kubectl --context rancher-desktop apply -k deploy/monitoring
kubectl --context rancher-desktop apply -k deploy/monitoring/camus   # instead of deploy/k8s
```

Grafana is at http://grafana.localtest.me/d/camus (where the router does not resolve it, the name goes into `/etc/hosts`
like the others): anyone may look and use Explore, changing takes the admin (admin/admin). The pod `lgtm` takes about
1.5 GB of memory. Alloy reads the log of the pods in the namespace `camus` through the API of Kubernetes, labeled with
the service (`camus-live`, `camus-editorial`) as in the metrics and traces and with the level; the trace ID becomes
structured metadata, so a line leads to its trace and a trace to its lines. `kubectl apply -k deploy/k8s` takes the
variables away again, `kubectl delete -k deploy/monitoring` the monitoring. It is meant for looking at Camus, not for
operation (one pod, no high availability): a cluster in operation takes the Helm chart `k8s-monitoring` of Grafana or
Grafana Cloud, and `config.alloy`, the dashboard and the alerts go there.

**On a VM** with the systemd units `camus-live` and `camus-editorial`, Alloy on the same machine reads their journal,
takes what Camus sends to `localhost:4318`, measures the disks, and sends it all to Grafana Cloud (its free tier is
enough for the site of an association) or to a Grafana of your own. With Alloy installed from the packages of Grafana
(see its documentation) and `deploy/monitoring/vm` copied to the VM:

```bash
sudo install -m 0644 vm/config.alloy /etc/alloy/config.alloy
sudo install -m 0644 vm/sites.yaml /etc/alloy/sites.yaml        # the addresses of your sites instead of the examples
sudo install -m 0640 -g alloy vm/alloy.env /etc/default/alloy   # the endpoints and the token filled in
sudo usermod -aG systemd-journal alloy                          # to read the journal
for unit in camus-live camus-editorial; do
  sudo install -D -m 0644 vm/otel.conf /etc/systemd/system/$unit.service.d/otel.conf
done
sudo systemctl daemon-reload && sudo systemctl enable alloy
sudo systemctl restart alloy camus-live camus-editorial
```

On Amazon Linux, RHEL and Fedora the environment of Alloy is `/etc/sysconfig/alloy` instead of `/etc/default/alloy`
(`systemctl cat alloy` names it); there Alloy comes with `dnf install alloy` from the repository `rpm.grafana.com`.

In Grafana Cloud the dashboard is imported under *Dashboards, New, Import*, the alerts as Grafana-managed rules under
*Alerting, Alert rules, Import* (or with the command at the head of `alerts.yaml` and the token of a service account).
The metrics of the machine come with the job `integrations/unix`, which the integration for Linux of Grafana Cloud
shows as well.

#### The sites from outside

Everything Camus measures comes from Camus itself: when the DNS, the load balancer, the CDN, the ingress or the
certificate in front of it fails, its metrics look healthy while no visitor reaches a site. Alloy therefore asks for
every address of a list, `sites.yaml`, every 30 seconds as a visitor would (the component
`prometheus.exporter.blackbox`): whether it answers with a 2xx after redirects (`probe_success`), with which status
(`probe_http_status_code`), how fast, and until when the certificate it shows holds (`probe_ssl_earliest_cert_expiry`),
all with the job `camus-sites` and the name of the address as `instance`. The dashboard shows them in the row *Sites
from outside*, the alerts `CamusSiteUnreachable` and `CamusSiteCertificateExpiring` watch them. A line per address:

```yaml
- name: www.example.org
  address: https://www.example.org/
```

A new site needs a line of its own; Alloy reads the file anew when it changes. On a VM it is `/etc/alloy/sites.yaml`
([vm/sites.yaml](../deploy/monitoring/vm/sites.yaml) has examples); a VM that is down asks nothing, and then
`CamusSilent` tells. In the local cluster [sites.yaml](../deploy/monitoring/sites.yaml) lists the demo sites and the
editorial server, and as `*.localtest.me` leads to 127.0.0.1 in a pod, the requests go through Traefik as a proxy
(`proxy_url` in `config.alloy`); a cluster in operation leaves that out. Better still is a place outside: the Synthetic
Monitoring of Grafana Cloud asks from several places of the world, and with checks of the job `camus-sites` the
dashboard and the alerts take its results too.

#### Alerts

[alerts.yaml](../deploy/monitoring/alerts.yaml) is a rule file of Prometheus: Prometheus loads it (`rule_files`), Mimir
and Grafana Cloud with `mimirtool rules load`, Grafana as Grafana-managed rules through its API (compose.yaml and the
cluster do that by themselves). Where they go (e-mail, chat) is set in the contact points of Grafana: by its
notification policies, or for the rules of one import with the header
`X-Grafana-Alerting-Notification-Settings: {"receiver": "<contact point>"}` of that API (the contact point has to exist
before); `severity` is `critical`, `warning` or `info`.

| Alert | Severity | When |
|---|---|---|
| `CamusSilent` | critical | a service of Camus has sent no metrics for five minutes: it is down, or does not reach the collector |
| `CamusSiteUnreachable` | critical | an address of `sites.yaml` has not answered from outside for three minutes (see *The sites from outside*) |
| `CamusNoEditorialLeader` | critical | every replica of the editorial server stands by (`editorial.leader`) |
| `CamusServerErrors` | warning | more than 5 % of the requests to a site end in a 5xx, for five minutes |
| `CamusSlowPages` | warning | the 95th percentile of the pages of a site is above a second, for a quarter of an hour |
| `CamusReleaseChecksFailing` | critical | a live server cannot read the release store, so a publication does not reach it |
| `CamusReleaseRefused` | critical | a live server refuses what the release store makes live: its seal does not check, or it is earlier than the one served; written past the editorial server, or sealed with another key |
| `CamusReplicasDisagree` | warning | the live servers have served different releases for a quarter of an hour |
| `CamusStoreFailing` | warning | more than 5 % of the operations on a store fail, for ten minutes: credentials, permissions, the service, the network, a full disk |
| `CamusStoreSlow` | warning | reading and writing single objects of a store takes more than a second at the 95th percentile, for a quarter of an hour |
| `CamusLiveNoticesFailing` | warning | no live server took the notice of a new release for an hour (`live.notify`): they switch only at their next look, and the events of the plugins wait |
| `CamusPublishFailed` | warning | preparing a release failed |
| `CamusScheduledPublishMissed` | warning | changes with a time did not go live at it (stale, or refused by the checks) |
| `CamusPluginDown` | warning | a plugin has not answered for ten minutes: its events wait, its actions fail; on the live servers its functions give the answer before or nothing, its routes fail |
| `CamusPluginEventsFailed` | warning | a plugin did not take events; they wait under *Plugins* to be sent again or discarded |
| `CamusLoginsFailing` | warning | more than 20 failed or throttled sign-ins in ten minutes: guessed passwords, or an identity provider that fails |
| `CamusVisitorLoginsFailing` | warning | the same for the visitors of a site |
| `CamusMailFailing` | warning | three or more e-mails of a kind could not be handed to the mail server in half an hour |
| `CamusAnnouncementsStuck` | warning | an e-mail of the subscriptions has waited in the outbox for more than an hour |
| `CamusEditorMailStuck` | warning | an e-mail to the editors (a request to decide, a decision, a task) has waited in its queue for more than an hour |
| `CamusNewsletterArticleWaiting` | warning | the e-mail of an article of a newsletter could not be made for half an hour; it waits, the others go |
| `CamusMailboxFlooding` | info | more than 20 forms of a site in an hour named addresses that got enough e-mails already |
| `CamusCacheTooSmall` | info | the page cache evicts more than 10 entries a minute (`cache.max_size`) |
| `CamusVariantsBacklog` | info | more than 10 image conversions have waited for a quarter of an hour |
| `CamusDiskFilling` | warning | less than 10 % free on a disk of the VM or a volume of the cluster |
| `CamusCertificateExpiring` | warning | a certificate a server shows expires within two weeks: it was not renewed, or its new files make none |
| `CamusSiteCertificateExpiring` | warning | the certificate an address of `sites.yaml` shows to visitors (of the load balancer, the CDN or the ingress) expires within two weeks |

That the sites can be reached from the internet, no alert inside can tell: a check from outside does (Synthetic
Monitoring of Grafana Cloud, the blackbox exporter, an uptime service).

### Visitors in Grafana

Beside the statistics in the editorial UI (see [*Visitor statistics*](SITES.md#visitor-statistics)), the dashboard
*Camus visitors* ([grafana/camus-visitors.json](../deploy/monitoring/grafana/camus-visitors.json), at
`/d/camus-visitors` beside the dashboard *Camus*) shows the visitors of the sites in Grafana, from two sources. Neither
needs cookies, a script in the pages or a service of others, and neither stores anything that points to a person.

**The metrics of the visitor statistics** (with `analytics.dir`; see *Metrics and traces* for their names). For the
chosen time range the dashboard shows

* the visits that began, the pages per visit, the files opened and the forms sent, which the live servers count;
* the visitors today and the bounce rate today, which the editorial server tells from the counts of every live server,
  up to two minutes behind: visitors do not add up (one whose views reach two replicas counts once), so only the server
  that reads them all can count them;
* the visits over time by site, the visitors of today by site (rising through the day, back to 0 when a day begins in
  the time zone of the site) and the visitors a day (the most the editorial server counted on each day in UTC; for a
  site in another time zone, a day of it may show the end of the site's day before);
* the goals of today with their visitors and their conversion rate (see [*Visitor
  statistics*](SITES.md#visitor-statistics)), the files opened and the forms sent by site and kind, and the page views
  by device.

The metrics name no page, no file and no source, so that they stay a handful of series per site: which pages, where
the visitors came from and the campaigns are in the editorial UI and, below, in the access log. With an editorial server
in active/passive, only the active one tells the visitors; the dashboard takes the larger value where both did for a
moment.

#### The access log in Loki

A page view is a request to a live server (`camus-live`; the variable *Service* adds the editorial server) for a page
(`kind` `page`) with `GET`, answered with `200` or `304`, by a person: programs (`bot`: crawlers, link previews,
monitors, health checks) are left out; one panel shows how many there were, a table which. The access log has no IP
address and nothing of a browser, and of the referrer only its host, so this part counts page views, not visitors. For
the chosen time range it shows

* the page views, the pages viewed, the page views that came from another site, and the requests for pages that do not
  exist;
* the page views over time by site, people against programs, and the page views a day (days in UTC);
* the pages viewed most, the sites whose links brought visitors, the addresses that do not exist (a link to correct, a
  redirect to set), where the visitors from other sites came in, and the programs by name (`agent`).

It needs the access log (`log.access: true`, the default) in Loki, where Alloy takes it in the cluster and on a VM (with
compose.yaml on this computer the log stays in the terminal), and the metrics for the variable *Site*. What a CDN or a
cache in front of Camus answers never reaches Camus and is counted by neither. How far back the dashboard goes is up to
Prometheus and Loki: the free tier of Grafana Cloud keeps the log for 14 days, a Loki of your own as long as it is set
(`retention_period`).
