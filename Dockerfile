# syntax=docker/dockerfile:1

# One Dockerfile serves development, CI and the playtest:
#   dev     Go toolchain, C compiler and golangci-lint. Compose bind-mounts the
#           source into it to run tests and lint (see compose.yaml).
#   bin     The Linux server and headless client binaries alone, for
#           `docker build --target bin --output bin .` and the deploy bundle.
#   client  The headless playtest client.
#   editor-ui  Type checks, tests and builds the world editor's web UI.
#   editor  The local world editor (cmd/world-editor) with its UI built in.
#   server  The game server (the default target).

ARG GO_VERSION=1.27
ARG GOLANGCI_LINT_VERSION=v2.16.0
# buf lints the world schema in proto/ and runs protoc-gen-go to generate
# internal/world/worldpb and worldpbv2. Generated code is committed.
ARG BUF_VERSION=1.76.0
ARG PROTOC_GEN_GO_VERSION=v1.36.12
# The world editor's UI (editor/) builds with Node; npm versions are locked in
# editor/package-lock.json.
ARG NODE_VERSION=24
# tsc, TypeScript 7's compiler, is a native binary: the tests type-check the
# worlds' systems.ts files with it (internal/core TestScriptsTypeCheck).
ARG TYPESCRIPT_VERSION=7.1.2

# The toolchain stages run on the build host's own platform. The build stage
# cross-compiles, so `docker build --platform linux/amd64` on an arm64 Mac
# doesn't run Go under emulation.
FROM --platform=$BUILDPLATFORM golangci/golangci-lint:${GOLANGCI_LINT_VERSION} AS golangci-lint
FROM --platform=$BUILDPLATFORM bufbuild/buf:${BUF_VERSION} AS buf

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS dev
COPY --from=golangci-lint /usr/bin/golangci-lint /usr/local/bin/golangci-lint
COPY --from=buf /usr/local/bin/buf /usr/local/bin/buf
ARG PROTOC_GEN_GO_VERSION
RUN GOBIN=/usr/local/bin go install google.golang.org/protobuf/cmd/protoc-gen-go@${PROTOC_GEN_GO_VERSION}
ARG TYPESCRIPT_VERSION
RUN arch=$(dpkg --print-architecture | sed 's/amd64/x64/') && \
    curl -fsSL "https://registry.npmjs.org/@typescript/typescript-linux-$arch/-/typescript-linux-$arch-${TYPESCRIPT_VERSION}.tgz" | tar -xz -C /opt && \
    mv /opt/package /opt/typescript && ln -s /opt/typescript/lib/tsc /usr/local/bin/tsc
# The bind-mounted checkout belongs to the host user, not root. Without this,
# Go's VCS stamping refuses to read it.
RUN git config --system --add safe.directory '*'
# The race detector needs cgo.
ENV CGO_ENABLED=1
WORKDIR /src

FROM dev AS build
ARG TARGETOS TARGETARCH
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/hotel-server ./cmd/server && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/headless ./tests/cmd/headless

FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-bookworm-slim AS editor-ui
WORKDIR /src/editor
COPY editor/package.json editor/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY editor/ ./
RUN mkdir -p ../internal/editor/dist && touch ../internal/editor/dist/.gitkeep && \
    npm run check && npm test && npm run build

FROM dev AS editor-build
ARG TARGETOS TARGETARCH
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=editor-ui /src/internal/editor/dist/ internal/editor/dist/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/world-editor ./cmd/world-editor

# The dialogue matcher's embedding model (minishlab/potion-base-8M, MIT), pinned
# and checksummed by the script. The server finds it at /opt/bellweather/models.
FROM dev AS model
COPY scripts/fetch-model.sh /usr/local/bin/fetch-model
RUN fetch-model /model

FROM scratch AS bin
COPY --from=build /out/ /

FROM debian:bookworm-slim AS client
# Root certificates, so `-url wss://YOUR_DOMAIN/ws` works against the hosted server.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/headless /usr/local/bin/headless
USER 65532:65532
# Later flags win, so `-url` can still be overridden.
ENTRYPOINT ["headless", "-url", "ws://server:3000/ws"]

FROM debian:bookworm-slim AS editor
COPY --from=editor-build /out/world-editor /usr/local/bin/world-editor
EXPOSE 4000
# Compose bind-mounts the world at /world and runs as the host user, so saved
# files keep their owner. Inside the container it listens on all interfaces;
# compose publishes it on the host's loopback only.
ENTRYPOINT ["world-editor", "-world", "/world", "-addr", "0.0.0.0:4000"]

FROM debian:bookworm-slim AS server
# Nothing is stored: games live in memory. The event log goes to -telemetry-dir.
RUN useradd --system --no-create-home bellweather
COPY --from=build /out/hotel-server /opt/bellweather/hotel-server
COPY worlds /opt/bellweather/worlds
COPY --from=model /model /opt/bellweather/models/potion-base-8M
USER bellweather
WORKDIR /opt/bellweather
EXPOSE 3000
# On SIGTERM the server drains: it refuses new players and waits up to -drain for
# connected ones to finish. Give `docker stop` a longer timeout (-t) than -drain.
STOPSIGNAL SIGTERM
ENTRYPOINT ["/opt/bellweather/hotel-server"]
# Every shipped world is offered; the hotel is the default.
CMD ["-world", "/opt/bellweather/worlds/hotel", "-worlds", "/opt/bellweather/worlds", "-addr", "0.0.0.0:3000"]
