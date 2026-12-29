# Build from the repository root: docker build -f deployments/docker/Dockerfile .
FROM --platform=$BUILDPLATFORM oven/bun:1.5.0-alpine@sha256:7e147893b5d516a55e86dddb9e2613c9ff255533f43d88ae870f5fc86e897645 AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock web/bunfig.toml ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY server/ server/
COPY --from=web /src/server/internal/web/dist/ server/internal/web/dist/
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/pavilion-server ./server/cmd/pavilion
RUN mkdir -p /rootfs/config /rootfs/certs /rootfs/data/db /rootfs/data/files /rootfs/data/backups /rootfs/data/logs

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev COMMIT=unknown
LABEL org.opencontainers.image.title="Pavilion" \
      org.opencontainers.image.description="Self-hosted, end-to-end encrypted cloud storage" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT"
COPY --from=build /out/pavilion-server /usr/local/bin/pavilion-server
# New named volumes inherit this ownership.
COPY --from=build --chown=65532:65532 /rootfs/ /
USER 65532:65532
WORKDIR /data
EXPOSE 8443
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=30s --timeout=10s --start-period=30s --retries=3 \
    CMD ["/usr/local/bin/pavilion-server", "health", "--config", "/config/config.json"]
ENTRYPOINT ["/usr/local/bin/pavilion-server"]
CMD ["serve", "--config", "/config/config.json"]
