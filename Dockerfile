# Version of Litestream (https://litestream.io) used for database replication.
# Litestream 0.5 can restore existing 0.3.x backups, but writes new backups in
# the LTX format.
ARG litestream_version="v0.5.21"

# Litestream 0.5 can only read 0.3.x backups from S3 and local files. For other
# replica types (Google Cloud Storage, Azure Blob Storage, SFTP), the image
# also carries Litestream 0.3.x, which docker-entrypoint uses only to restore
# an existing 0.3.x backup when Litestream 0.5 finds no backup to restore.
ARG litestream_legacy_version="v0.3.14"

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

RUN TARGETPLATFORM="${TARGETPLATFORM}" ./dev-scripts/build-backend "prod"

FROM scratch AS artifact
# hadolint ignore=DL3045
COPY --from=backend_builder /app/bin/logpasta ./

# Build Litestream from its unmodified release source with the same Go
# toolchain as LogPasta, so the binary gets current Go security fixes.
FROM golang:1.27.5 AS litestream_builder

ARG litestream_version

# The version is pinned via ${litestream_version}, which hadolint can't see.
# hadolint ignore=DL3062
RUN CGO_ENABLED=1 go install \
      -trimpath \
      -tags osusergo,netgo,sqlite_omit_load_extension \
      -ldflags "-s -w -X 'main.Version=${litestream_version}' -extldflags '-static'" \
      "github.com/benbjohnson/litestream/cmd/litestream@${litestream_version}"

FROM golang:1.27.5 AS litestream_legacy_builder

ARG litestream_legacy_version

# hadolint ignore=DL3062
RUN CGO_ENABLED=1 go install \
      -trimpath \
      -tags osusergo,netgo,sqlite_omit_load_extension \
      -ldflags "-s -w -X 'main.Version=${litestream_legacy_version}' -extldflags '-static'" \
      "github.com/benbjohnson/litestream/cmd/litestream@${litestream_legacy_version}"

FROM alpine:3.25

# Upgrade first so the image picks up security fixes released after the
# Alpine base image was published.
# hadolint ignore=DL3017,DL3018
RUN apk upgrade --no-cache && \
    apk add --no-cache bash

COPY --from=backend_builder /app/bin/logpasta /app/logpasta
COPY --from=litestream_builder /go/bin/litestream /app/litestream
COPY --from=litestream_legacy_builder /go/bin/litestream /app/litestream-legacy
COPY ./docker-entrypoint /app/docker-entrypoint
COPY ./litestream.yml /etc/litestream.yml
COPY ./views /app/views

WORKDIR /app

# Frequency that database snapshots are replicated.
ENV DB_SYNC_INTERVAL="10s"

ENTRYPOINT ["/app/docker-entrypoint"]
