# syntax=docker/dockerfile:1

# One Dockerfile serves development, CI and the playtest:
#   dev     Go toolchain, C compiler and golangci-lint. Compose bind-mounts the
#           source into it to run tests and lint (see compose.yaml).
#   bin     The Linux server and headless client binaries alone, for
#           `docker build --target bin --output bin .` and the deploy bundle.
#   client  The headless playtest client.
#   server  The game server (the default target).

ARG GO_VERSION=1.27
ARG GOLANGCI_LINT_VERSION=v2.16.0

FROM golangci/golangci-lint:${GOLANGCI_LINT_VERSION} AS golangci-lint

FROM golang:${GO_VERSION}-bookworm AS dev
COPY --from=golangci-lint /usr/bin/golangci-lint /usr/local/bin/golangci-lint
# The bind-mounted checkout belongs to the host user, not root. Without this,
# Go's VCS stamping refuses to read it.
RUN git config --system --add safe.directory '*'
# The SQLite driver uses cgo, and the race detector needs it too.
ENV CGO_ENABLED=1
WORKDIR /src

FROM dev AS build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -o /out/hotel-server ./cmd/server && \
    go build -trimpath -o /out/headless ./tests/cmd/headless

FROM scratch AS bin
COPY --from=build /out/ /

FROM debian:bookworm-slim AS client
# Root certificates, so `-url wss://YOUR_DOMAIN/ws` works against the hosted server.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/headless /usr/local/bin/headless
USER 65532:65532
# Later flags win, so `-url` can still be overridden.
ENTRYPOINT ["headless", "-url", "ws://server:3000/ws"]

FROM debian:bookworm-slim AS server
# Same layout and user as deploy/bellweather.service.
RUN useradd --system --home-dir /var/lib/bellweather bellweather && \
    install -d -o bellweather -g bellweather -m 0700 /var/lib/bellweather
COPY --from=build /out/hotel-server /opt/bellweather/hotel-server
COPY worlds /opt/bellweather/worlds
USER bellweather
WORKDIR /opt/bellweather
VOLUME /var/lib/bellweather
EXPOSE 3000
ENTRYPOINT ["/opt/bellweather/hotel-server"]
CMD ["-world", "/opt/bellweather/worlds/hotel", "-db", "/var/lib/bellweather/hotel.sqlite", "-addr", "0.0.0.0:3000"]
