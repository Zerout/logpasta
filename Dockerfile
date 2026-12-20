# Version of Litestream (https://litestream.io) used for database replication.
# Stay on 0.3.x: Litestream 0.5.x uses a new backup format and can't restore
# backups made by 0.3.x.
ARG litestream_version="v0.3.14"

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
COPY --from=backend_builder /app/bin/logpaste ./

# Build Litestream from its unmodified release source with the same Go
# toolchain as LogPasta, so the binary gets current Go security fixes. The
# official Litestream 0.3.x images were built with Go 1.21 or older.
FROM golang:1.27.5 AS litestream_builder

ARG litestream_version

# The version is pinned via ${litestream_version}, which hadolint can't see.
# hadolint ignore=DL3062
RUN CGO_ENABLED=1 go install \
      -trimpath \
      -tags osusergo,netgo,sqlite_omit_load_extension \
      -ldflags "-s -w -X 'main.Version=${litestream_version}' -extldflags '-static'" \
      "github.com/benbjohnson/litestream/cmd/litestream@${litestream_version}"

FROM alpine:3.25

# Upgrade first so the image picks up security fixes released after the
# Alpine base image was published.
# hadolint ignore=DL3017,DL3018
RUN apk upgrade --no-cache && \
    apk add --no-cache bash

COPY --from=backend_builder /app/bin/logpaste /app/logpaste
COPY --from=litestream_builder /go/bin/litestream /app/litestream
COPY ./docker-entrypoint /app/docker-entrypoint
COPY ./litestream.yml /etc/litestream.yml
COPY ./views /app/views

WORKDIR /app

# Frequency that database snapshots are replicated.
ENV DB_SYNC_INTERVAL="10s"

ENTRYPOINT ["/app/docker-entrypoint"]
