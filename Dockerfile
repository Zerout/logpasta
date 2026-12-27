# Version of Litestream (https://litestream.io) used for database replication.
# Litestream 0.5 can restore existing 0.3.x backups, but writes new backups in
# the LTX format.
ARG litestream_version="v0.5.21"

FROM golang:1.27.5 AS backend_builder

ARG TARGETPLATFORM

WORKDIR /app

COPY go.* ./
RUN go mod download

COPY ./cmd /app/cmd
COPY ./dev-scripts /app/dev-scripts
COPY ./handlers /app/handlers
COPY ./limit /app/limit
COPY ./random /app/random
COPY ./store /app/store
COPY ./LICENSE /app/LICENSE

RUN TARGETPLATFORM="${TARGETPLATFORM}" ./dev-scripts/build-backend "prod" && \
    ./dev-scripts/collect-licenses \
      bin/logpasta \
      bin/THIRD_PARTY_LICENSES.txt \
      handlers/static/third-party/prism/LICENSE

FROM scratch AS artifact
# hadolint ignore=DL3045
COPY --from=backend_builder \
  /app/bin/logpasta /app/LICENSE /app/bin/THIRD_PARTY_LICENSES.txt ./

# Build Litestream from its release source with the same Go toolchain as
# LogPasta, so the binary gets current Go security fixes.
FROM golang:1.27.5 AS litestream_builder

ARG litestream_version

RUN go mod download "github.com/benbjohnson/litestream@${litestream_version}" && \
    cp -R "$(go env GOMODCACHE)/github.com/benbjohnson/litestream@${litestream_version}/." /src && \
    chmod -R u+w /src

WORKDIR /src

# Litestream 0.5.21 uses go-jose 4.1.4, which has known vulnerabilities. It
# doesn't call the affected code, but image scanners report it. Remove "go get"
# once Litestream itself uses go-jose 4.1.6 or later.
RUN go get github.com/go-jose/go-jose/v4@v4.1.6 && \
    CGO_ENABLED=1 go build \
      -trimpath \
      -tags osusergo,netgo,sqlite_omit_load_extension \
      -ldflags "-s -w -X 'main.Version=${litestream_version}' -extldflags '-static'" \
      -o /go/bin/litestream \
      ./cmd/litestream

COPY ./dev-scripts/collect-licenses /usr/local/bin/
RUN mkdir /licenses && \
    collect-licenses /go/bin/litestream /licenses/THIRD_PARTY_LICENSES.txt && \
    cp LICENSE /licenses/

# TEMPORARY: remove this stage, /app/litestream-legacy and the
# litestream-legacy directory before LogPasta 0.5.0 (see
# litestream-legacy/README.md). Litestream 0.5 can only read 0.3.x backups from
# S3 and local files, so docker-entrypoint uses Litestream 0.3.14 to restore
# 0.3.x backups from other replica types. It is built from its unmodified
# release source, verified against the Go checksum database, with updated
# dependencies from litestream-legacy/go.mod and go.sum.
FROM golang:1.27.5 AS litestream_legacy_builder

WORKDIR /src

# Run outside /src, as `go mod download` needs no module of its own here.
# hadolint ignore=DL3003
RUN cd /tmp && \
    go mod download github.com/benbjohnson/litestream@v0.3.14 && \
    cp -R "$(go env GOMODCACHE)/github.com/benbjohnson/litestream@v0.3.14/." /src && \
    chmod -R u+w /src

COPY ./litestream-legacy/go.mod ./litestream-legacy/go.sum /src/

RUN CGO_ENABLED=1 go build \
      -trimpath \
      -tags osusergo,netgo,sqlite_omit_load_extension \
      -ldflags "-s -w -X 'main.Version=v0.3.14' -extldflags '-static'" \
      -o /go/bin/litestream \
      ./cmd/litestream

COPY ./dev-scripts/collect-licenses /usr/local/bin/
RUN mkdir /licenses && \
    collect-licenses /go/bin/litestream /licenses/THIRD_PARTY_LICENSES.txt && \
    cp LICENSE /licenses/

FROM alpine:3.25

# Upgrade first so the image picks up security fixes released after the
# Alpine base image was published.
# hadolint ignore=DL3017,DL3018
RUN apk upgrade --no-cache && \
    apk add --no-cache bash

COPY --from=backend_builder /app/bin/logpasta /app/logpasta
COPY --from=litestream_builder /go/bin/litestream /app/litestream
# The licenses of these programs require that their texts accompany them.
COPY --from=backend_builder \
  /app/LICENSE /app/bin/THIRD_PARTY_LICENSES.txt /app/licenses/logpasta/
COPY --from=litestream_builder /licenses /app/licenses/litestream
# TEMPORARY: remove before LogPasta 0.5.0 (see litestream-legacy/README.md).
COPY --from=litestream_legacy_builder /go/bin/litestream /app/litestream-legacy
COPY --from=litestream_legacy_builder /licenses /app/licenses/litestream-legacy
COPY ./docker-entrypoint /app/docker-entrypoint
COPY ./litestream.yml /etc/litestream.yml

# Containers without a volume use this folder, and new Docker volumes copy its
# permissions. As with /tmp, every user may create files in it, so LogPasta also
# starts with "docker run --user".
RUN mkdir -m 1777 /app/data

WORKDIR /app

# Frequency that database snapshots are replicated.
ENV DB_SYNC_INTERVAL="10s"

ENTRYPOINT ["/app/docker-entrypoint"]
