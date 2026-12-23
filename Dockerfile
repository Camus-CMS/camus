# syntax=docker/dockerfile:1
# Four images. The default one, on distroless/static, has the encoders of WebP and AVIF built into the binary.
# The second,
#   docker build --target native .
# runs on Debian, whose libwebp and libavif the encoders take: AVIF several times faster, but a larger image with more
# packages to keep up to date (see "Build" in docs/OPERATIONS.md). The third,
#   docker build --target platform .
# is the second for the platforms that mount a volume as root's (Render, Fly.io, Railway): it starts as root only to
# give /data to the user of Camus (see "Platforms" in docs/OPERATIONS.md). The fourth,
#   docker build --target demo -t camus-demo .
# is the default one with the demo sites and a live server beside the editorial server, to try Camus with one command
# (see "Try it" in the README).
#
# A copy keeps the modes the files have in the checkout, which a umask of 027 or 077 (a hardened host, or the shell
# that runs deploy/cloudrun/cloudrun.sh) leaves to root alone: the stage build sets those of the files the images take
# from the checkout (chmod, folders 755 and files 644), and the images copy them from there, or give them to the user of
# Camus (--chown), so that Camus reads them however the image was built (see
# TestTheImagesReadTheirFilesHoweverTheyWereBuilt). Not with --chmod=u=rwX,go=rX: the Docker of Cloud Build (20.10)
# knows octal modes only and makes 000 of others, without a word; and an octal mode also goes to the folders the copy
# makes (644: an /etc/camus that nobody but root may enter).
#
# Each for linux/amd64 and linux/arm64 (docker buildx build --platform linux/amd64,linux/arm64, as the pipeline of the
# images does, .github/workflows/images.yml): Go builds for the platform of the image on that of the build, without
# emulating it, since nothing needs cgo.
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
# The toolchain of go.mod at the least, not only the Go of this image: a fix of Go goes into go.mod (toolchain), and
# from there into every build.
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY go.mod go.sum ./
# go.mod takes go-yaml, the PDF reader and the AVIF codec from there (see third_party/README.md)
COPY third_party third_party
# and the package for plugins from its own module
COPY plugin/go.mod plugin/
RUN go mod download
COPY . .
# The files the images take from here, for everybody to read (see the top)
RUN chmod -R u=rwX,go=rX LICENSE NOTICE THIRD_PARTY_NOTICES.md themes extensions catalog deploy
ARG TARGETOS TARGETARCH
ENV GOOS=$TARGETOS GOARCH=$TARGETARCH
# nodynamic: the WebP and AVIF encoders built in, never a shared library of the system (there is none in a static image)
RUN CGO_ENABLED=0 go build -trimpath -tags nodynamic -ldflags="-s -w" -o /out/camus ./cmd/camus
# The plugins of the AI assistance, programs of their own (exec: /camus-ai-openai under plugins, see docs/AI.md): for
# services with the API of OpenAI and for Amazon Bedrock
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-ai-openai ./cmd/camus-ai-openai && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-ai-bedrock ./cmd/camus-ai-bedrock
# The plugins that come with Camus (plugins: {cloudflare: {exec: /camus-cloudflare}}, see "Setting up plugins" in
# docs/PLUGINS.md); camus-channel makes a calendar, a ticket seller or a portal elsewhere a channel, by a profile
# (CHANNEL_PROFILE); camus-jobwall is the example of a plugin that follows pages, for a job board made up for it;
# camus-weather one of the live servers (live: true), whose functions show the weather on the pages
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-cloudflare ./cmd/camus-cloudflare && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-cloudfront ./cmd/camus-cloudfront && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-channel ./cmd/camus-channel && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-jobwall ./cmd/camus-jobwall && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus-weather ./cmd/camus-weather

# Data directory of the built-in login (users.json, secret.key): mount it as a volume so that accounts and sessions
# survive restarts
RUN mkdir -p /data/auth && chown 65532:65532 /data /data/auth

# The binary of the native image looks for the shared libraries: without nodynamic, and still without cgo (it only needs
# the dynamic loader of the C library)
FROM build AS build-native
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/camus ./cmd/camus

# Debian 13 has libavif 1.2 (the encoders take 1.1 or newer) and libwebp 1.5. The encoders look for the names without a
# version, which only the -dev packages bring: the links stand in for them. The licenses of the packages are in
# /usr/share/doc/*/copyright.
FROM debian:13-slim AS native
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates libavif16 libwebp7 libwebpdemux2 && \
    rm -rf /var/lib/apt/lists/* && \
    cd "/usr/lib/$(uname -m)-linux-gnu" && \
    ln -s libavif.so.16 libavif.so && ln -s libwebp.so.7 libwebp.so && ln -s libwebpdemux.so.2 libwebpdemux.so && \
    test -e libavif.so && test -e libwebp.so && test -e libwebpdemux.so && \
    groupadd --gid 65532 nonroot && \
    useradd --uid 65532 --gid 65532 --create-home --home-dir /home/nonroot --shell /usr/sbin/nologin nonroot
COPY --from=build-native /out/camus /camus
COPY --from=build /out/camus-ai-openai /camus-ai-openai
COPY --from=build /out/camus-ai-bedrock /camus-ai-bedrock
COPY --from=build /out/camus-cloudflare /camus-cloudflare
COPY --from=build /out/camus-cloudfront /camus-cloudfront
COPY --from=build /out/camus-channel /camus-channel
COPY --from=build /out/camus-jobwall /camus-jobwall
COPY --from=build /out/camus-weather /camus-weather
COPY --from=build /src/LICENSE /src/NOTICE /src/THIRD_PARTY_NOTICES.md /
# Without a configuration of its own the image runs the editorial server and the live server beside it on port 8080,
# which the path splits, with everything below /data (deploy/container/camus.yaml, see "An image without a
# configuration" in docs/OPERATIONS.md); the themes and the extensions it brings go into the empty working tree at its
# first start (seed). A configuration mounted at /etc/camus/camus.yaml takes its place.
COPY --from=build /src/themes /usr/share/camus/themes
COPY --from=build /src/extensions /usr/share/camus/extensions
COPY --from=build /src/deploy/container/camus.yaml /etc/camus/camus.yaml
COPY --from=build --chown=65532:65532 /data /data
VOLUME /data
ENV CAMUS_CONFIG=/etc/camus/camus.yaml
# The user nonroot by its number: runAsNonRoot of Kubernetes cannot check a name without runAsUser
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/camus"]

# For the platforms that mount a volume as root's, where Camus as nonroot could not write to /data (Render, Fly.io,
# Railway): the image on Debian, which has a shell, find and setpriv, starts as root, and its script gives /data to
# nonroot and starts Camus as it (deploy/container/entrypoint.sh). Camus itself never runs as root.
FROM native AS platform
COPY --chmod=755 deploy/container/entrypoint.sh /camus-entrypoint
USER 0:0
ENTRYPOINT ["/camus-entrypoint"]

# Debian 13: the images of Debian 12 no longer get the updates of its long-term support (ca-certificates, tzdata)
FROM gcr.io/distroless/static-debian13:nonroot AS static
COPY --from=build /out/camus /camus
COPY --from=build /out/camus-ai-openai /camus-ai-openai
COPY --from=build /out/camus-ai-bedrock /camus-ai-bedrock
COPY --from=build /out/camus-cloudflare /camus-cloudflare
COPY --from=build /out/camus-cloudfront /camus-cloudfront
COPY --from=build /out/camus-channel /camus-channel
COPY --from=build /out/camus-jobwall /camus-jobwall
COPY --from=build /out/camus-weather /camus-weather
# The license of Camus and its notice go along with the binaries, and so do the notices of the work of others they
# contain under their own licenses (the Material icons of the UI, the libraries of the plugin)
COPY --from=build /src/LICENSE /src/NOTICE /src/THIRD_PARTY_NOTICES.md /
# Without a configuration of its own the image runs the editorial server and the live server beside it on port 8080,
# which the path splits, with everything below /data (deploy/container/camus.yaml, see "An image without a
# configuration" in docs/OPERATIONS.md); the themes and the extensions it brings go into the empty working tree at its
# first start (seed). A configuration mounted at /etc/camus/camus.yaml takes its place.
COPY --from=build /src/themes /usr/share/camus/themes
COPY --from=build /src/extensions /usr/share/camus/extensions
COPY --from=build /src/deploy/container/camus.yaml /etc/camus/camus.yaml
COPY --from=build --chown=65532:65532 /data /data
VOLUME /data
ENV CAMUS_CONFIG=/etc/camus/camus.yaml
# The user nonroot by its number: runAsNonRoot of Kubernetes cannot check a name without runAsUser
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/camus"]
# In Kubernetes, mount the configuration as a ConfigMap at /etc/camus/camus.yaml:
#   CAMUS_CONFIG=/etc/camus/camus.yaml, CAMUS_MODE=live|editorial|audit

# The demo: the editorial server in development mode with the eight demo sites, the themes and extensions they use, and
# the catalog of their packages, all of it under /data, and the live server beside it on 8081 (deploy/demo/camus.yaml):
#   docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:8081:8081 camus-demo
FROM static AS demo
COPY --chown=65532:65532 content/sites /data/content/sites
COPY --chown=65532:65532 content/site-store /data/content/site-store
COPY --chown=65532:65532 content/library /data/content/library
COPY --chown=65532:65532 themes /data/content/themes
COPY --chown=65532:65532 extensions /data/content/extensions
COPY --from=build /src/catalog /catalog
COPY --from=build /src/deploy/demo/camus.yaml /etc/camus/camus.yaml
EXPOSE 8081

# The default image, without a --target: the last stage
FROM static
