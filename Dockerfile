# syntax=docker/dockerfile:1

ARG NODE_IMAGE=node:22-alpine
ARG GO_IMAGE=golang:1.26-alpine
ARG RUNTIME_IMAGE=alpine:3.21

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS geo-builder

ARG GEOLITE_CITY_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/download/2026.12.16/GeoLite2-City.mmdb
ARG GEOLITE_CITY_SHA256=d9255ecc72a1b13d0f0f416e15ce3c8b82207cfdb5a3d8ae81aa0fa1af22f02a
ARG GEOLITE_ASN_URL=https://github.com/P3TERX/GeoLite.mmdb/releases/download/2026.12.16/GeoLite2-ASN.mmdb
ARG GEOLITE_ASN_SHA256=f539e23a2dfedeecfafe85b188fe22e647352dd3760f469d709f3ce2e7f2ea8e
ARG GEOCN_URL=https://github.com/ljxi/GeoCN/releases/download/v26.4.19/GeoCN.mmdb
ARG GEOCN_SHA256=9d81ae1a050ab53011821739654735c2f6dd49a91903ba2ceacc30af58df3682
ARG GEOCN_DIVISIONS_URL=https://raw.githubusercontent.com/ljxi/GeoCN/v26.4.19/data/full.txt
ARG GEOCN_DIVISIONS_SHA256=ece4ad267de9b21a28349336a8b5121618bc74dbea9aee3362c95550c2150f1a

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/geomerge ./cmd/geomerge
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/geomerge ./cmd/geomerge
RUN mkdir -p /out/geo /tmp/geomerge && /out/geomerge \
    -city-url "${GEOLITE_CITY_URL}" \
    -city-sha256 "${GEOLITE_CITY_SHA256}" \
    -asn-url "${GEOLITE_ASN_URL}" \
    -asn-sha256 "${GEOLITE_ASN_SHA256}" \
    -cn-url "${GEOCN_URL}" \
    -cn-sha256 "${GEOCN_SHA256}" \
    -divisions-url "${GEOCN_DIVISIONS_URL}" \
    -divisions-sha256 "${GEOCN_DIVISIONS_SHA256}" \
    -work-dir /tmp/geomerge \
    -out /out/geo/shorturl-geo.mmdb

FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web-builder

WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN corepack enable && corepack prepare pnpm@10.34.10 --activate
RUN --mount=type=cache,target=/root/.local/share/pnpm/store pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS server-builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/server ./cmd/server
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build -trimpath -ldflags="-s -w" -o /out/shorturl ./cmd/server

FROM ${RUNTIME_IMAGE}

LABEL org.opencontainers.image.title="ShortURL" \
      org.opencontainers.image.description="Short URL service with multi-user administration and dynamic plugin targets"

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S shorturl \
    && adduser -S -G shorturl -h /app shorturl

WORKDIR /app
COPY --from=server-builder --chown=shorturl:shorturl /out/shorturl /app/shorturl
COPY --from=web-builder --chown=shorturl:shorturl /src/web/dist /app/web/dist
COPY --from=geo-builder --chown=shorturl:shorturl /out/geo/shorturl-geo.mmdb /app/geo/shorturl-geo.mmdb
COPY --chown=shorturl:shorturl LICENSE /app/LICENSE

ENV DATA_DIR=/app/data \
    GEOIP_DB=/app/geo/shorturl-geo.mmdb \
    LISTEN_ADDR=:8080

RUN mkdir -p /app/data && chown shorturl:shorturl /app/data

USER shorturl
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health >/dev/null || exit 1

ENTRYPOINT ["/app/shorturl"]
