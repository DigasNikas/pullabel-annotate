# syntax=docker/dockerfile:1

# Build stages run on the build machine's architecture and cross-compile,
# so multi-arch builds don't need emulation.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN mkdir -p ../internal/webui/dist && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/pullabel ./cmd/pullabel \
 && mkdir -p /out/data

# One static binary (API + embedded web app), no shell, non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/pullabel /pullabel
# Without DATABASE_URL, data goes to SQLite in /data: mount a volume there.
COPY --from=build --chown=65532:65532 /out/data /data
ENV PULLABEL_DATA=/data
# `init` writes .env and docker-compose.yml here: docker run -v "$PWD:/work" … init
WORKDIR /work
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/pullabel", "healthcheck"]
ENTRYPOINT ["/pullabel"]
