{{/* The name of the release's objects: the release, and camus in it unless the release says so already. */}}
{{- define "camus.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 40 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "camus.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The labels of every object; with a component (editorial, live) in "component". */}}
{{- define "camus.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
{{ include "camus.selectorLabels" . }}
{{- end -}}

{{- define "camus.selectorLabels" -}}
app.kubernetes.io/name: {{ include "camus.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- with .component }}
app.kubernetes.io/component: {{ . }}
{{- end }}
{{- end -}}

{{/* The image of Camus: the tag of the version of the chart unless one is set, with the variant after it. */}}
{{- define "camus.image" -}}
{{- $tag := default .Chart.AppVersion .Values.image.tag -}}
{{- with .Values.image.variant -}}
{{- $tag = printf "%s-%s" $tag . -}}
{{- end -}}
{{- printf "%s:%s" .Values.image.repository $tag -}}
{{- end -}}

{{- define "camus.notifySecret" -}}
{{- default (printf "%s-notify" (include "camus.fullname" .)) .Values.notify.existingSecret -}}
{{- end -}}

{{- define "camus.workSecret" -}}
{{- default (printf "%s-work" (include "camus.fullname" .)) .Values.editorial.workers.existingSecret -}}
{{- end -}}

{{/* The claim of a volume: one that is there already, or that of the chart. */}}
{{- define "camus.claim" -}}
{{- $volume := index .root.Values.persistence .key -}}
{{- default (printf "%s-%s" (include "camus.fullname" .root) .name) $volume.existingClaim -}}
{{- end -}}

{{/*
The configuration of a server (camus.yaml): what follows from the chart, with .Values.config over it and the config of
the server (editorial or live) over that.
*/}}
{{- define "camus.config" -}}
{{- $root := .root -}}
{{- $chart := fromYaml (include (printf "camus.config.%s" .mode) $root) -}}
{{- $config := mustMergeOverwrite $chart (deepCopy $root.Values.config) (deepCopy (index $root.Values .mode).config) -}}
{{- if not (dig "publish" "dir" "" $config) -}}
{{- fail "persistence.releases.enabled is false: config.publish.dir must name the bucket of the release store (s3://, azblob://, gs://)" -}}
{{- end -}}
{{- toYaml $config -}}
{{- end -}}

{{/* What the chart sets for both servers: the release store and the folders the live servers write. */}}
{{- define "camus.config.shared" -}}
listen: ":8080"
{{- if .Values.persistence.releases.enabled }}
publish:
  dir: /releases
{{- end }}
search:
  statistics:
    dir: /search-statistics
analytics:
  dir: /analytics
visitors:
  dir: /visitors
{{- end -}}

{{- define "camus.config.editorial" -}}
{{- $fullname := include "camus.fullname" . -}}
mode: editorial
{{ include "camus.config.shared" . }}
editorial:
  own_host: true
  {{- if and .Values.ingress.enabled .Values.ingress.editorial.host }}
  url: {{ printf "%s://%s" (ternary "https" "http" .Values.ingress.tls.enabled) .Values.ingress.editorial.host | quote }}
  {{- end }}
  leader:
    lease: {{ $fullname }}-editorial
    service: {{ $fullname }}-editorial
  {{- if .Values.editorial.workers.enabled }}
  workers:
    listen: ":8082"
    servers: ["http://{{ $fullname }}-editorial-workers:8082"]
    token_env: CAMUS_WORK_TOKEN
  {{- end }}
{{- /* The content and the storages on the volume data, or below the prefix of persistence.data.bucket. */}}
{{- $bucket := trimSuffix "/" .Values.persistence.data.bucket }}
mounts:
  {{- range list "sites" "site-store" "library" "themes" "extensions" "languages" }}
  - path: /{{ . }}
    {{- if $bucket }}
    dir: {{ printf "%s/content/%s" $bucket . | quote }}
    {{- else }}
    driver: fs
    dir: /data/content/{{ . }}
    {{- end }}
  {{- end }}
{{- range $key, $folder := dict "drafts" "drafts" "user_settings" "user-settings" "journal" "journal" "tasks" "tasks" "workspaces" "workspaces" "preview_links" "preview-links" "trash" "trash" "plugin_data" "plugins" }}
{{- if $bucket }}
{{ $key }}: {dir: {{ printf "%s/%s" $bucket $folder | quote }}}
{{- else }}
{{ $key }}: {driver: fs, dir: /data/{{ $folder }}}
{{- end }}
{{- end }}
live:
  poll_interval: 30s
  notify:
    servers: ["http://{{ $fullname }}-live-notify:8081"]
    token_env: CAMUS_NOTIFY_TOKEN
authz:
  local:
    dir: {{ if $bucket }}{{ printf "%s/auth" $bucket | quote }}{{ else }}/data/auth{{ end }}
media:
  max_upload_bytes: 52428800
  variants:
    dir: /data/variants
mail:
  queue: {{ if $bucket }}{dir: {{ printf "%s/mail-queue" $bucket | quote }}}{{ else }}{driver: fs, dir: /data/mail-queue}{{ end }}
{{- end -}}

{{- define "camus.config.live" -}}
mode: live
{{ include "camus.config.shared" . }}
live:
  poll_interval: 30s
  notify:
    listen: ":8081"
    token_env: CAMUS_NOTIFY_TOKEN
media:
  variants:
    dir: /cache/variants
{{- end -}}

{{/* The variables of a server: the tokens of the notices and of the work, then those of the values. */}}
{{- define "camus.env" -}}
- name: CAMUS_NOTIFY_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "camus.notifySecret" .root }}
      key: token
{{- if and (eq .mode "editorial") .root.Values.editorial.workers.enabled }}
- name: CAMUS_WORK_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "camus.workSecret" .root }}
      key: token
{{- end }}
{{- with .root.Values.metrics }}
{{- if .enabled }}
- name: OTEL_METRICS_EXPORTER
  value: prometheus
- name: OTEL_EXPORTER_PROMETHEUS_HOST
  value: 0.0.0.0
- name: OTEL_EXPORTER_PROMETHEUS_PORT
  value: {{ .port | quote }}
{{- end }}
{{- end }}
{{- with .root.Values.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- with (index .root.Values .mode).extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{/* The annotations of an ingress: those of both, those of the one over them, cert-manager's; "" for none. */}}
{{- define "camus.ingressAnnotations" -}}
{{- $ingress := .root.Values.ingress -}}
{{- $annotations := mustMergeOverwrite (dict) (deepCopy $ingress.annotations) (deepCopy (index $ingress .mode).annotations) -}}
{{- if and $ingress.tls.enabled (not $ingress.tls.secretName) -}}
{{- with $ingress.tls.certManager.clusterIssuer -}}
{{- $_ := set $annotations "cert-manager.io/cluster-issuer" . -}}
{{- end -}}
{{- with $ingress.tls.certManager.issuer -}}
{{- $_ := set $annotations "cert-manager.io/issuer" . -}}
{{- end -}}
{{- end -}}
{{- with $annotations -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}

{{/* The Secret of the certificate of a host: the one of the values, or one per host, which cert-manager fills. */}}
{{- define "camus.tlsSecret" -}}
{{- $tls := .root.Values.ingress.tls -}}
{{- if $tls.secretName -}}
{{- $tls.secretName -}}
{{- else -}}
{{- printf "%s-%s-tls" (include "camus.fullname" .root) (.host | replace "*" "wildcard" | replace "." "-") | trunc 253 -}}
{{- end -}}
{{- end -}}
