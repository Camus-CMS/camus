# syntax=docker/dockerfile:1
# The content an empty editorial volume starts with: the sites, the site store and the library of content/, the themes
# and the extensions, as they are in the working tree (uncommitted changes included). The init container "content" of
# the editorial server (deploy/k8s/editorial.yaml) copies them onto the volume on its first start only.
#   docker build -f deploy/k8s/content.Dockerfile -t camus-content:dev .
FROM busybox:1.38
COPY --chown=65532:65532 content/sites /content/sites
COPY --chown=65532:65532 content/site-store /content/site-store
COPY --chown=65532:65532 content/library /content/library
COPY --chown=65532:65532 themes /content/themes
COPY --chown=65532:65532 extensions /content/extensions
# the license of the themes and extensions; the photos of the sites name theirs in their _meta files
COPY LICENSE NOTICE /
