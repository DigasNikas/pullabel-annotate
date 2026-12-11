# syntax=docker/dockerfile:1

# Build stages run on the build machine's architecture and cross-compile,
# so multi-arch builds don't need emulation. Base images are pinned by digest;
# Dependabot moves the digests and the tags together.
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:86e5f875d14818ce8131f24a3e8936c20694140045b8f03b645e60534852424e AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN mkdir -p ../internal/webui/dist && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:cf2fc05a29c7c40e7e14c6528ed5ca016d2b82daa1104c8004d9679589c7ed4d AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/pullabel-annotate ./cmd/pullabel-annotate \
 && mkdir -p /out/data

# One static binary (API + embedded web app), no shell, non-root.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/pullabel-annotate /pullabel-annotate
# Without DATABASE_URL, data goes to SQLite in /data: mount a volume there.
COPY --from=build --chown=65532:65532 /out/data /data
ENV PULLABEL_DATA=/data
# `init` writes .env and docker-compose.yml here: docker run -v "$PWD:/work" … init
WORKDIR /work
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/pullabel-annotate", "healthcheck"]
ENTRYPOINT ["/pullabel-annotate"]
