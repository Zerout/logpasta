# Litestream 0.3.14 with updated dependencies

> **Temporary.** This directory, the `litestream_legacy_builder` stage in the
> [Dockerfile](../Dockerfile) and `/app/litestream-legacy` must be removed
> before LogPasta 0.5.0. The release workflow refuses to publish 0.5.0 or later
> while any of them remain.

LogPasta 0.4.2 and later use Litestream 0.5, which can only restore backups made
by Litestream 0.3.x from S3 and local files. To restore 0.3.x backups from
Google Cloud Storage, Azure Blob Storage and SFTP replicas, the Docker image
also contains Litestream 0.3.14, which
[`docker-entrypoint`](../docker-entrypoint) runs only when the local database
is missing and Litestream 0.5 finds no backup to restore.

Litestream 0.3.14's own dependencies have many known vulnerabilities, so the
image builds it from its unmodified release source (downloaded through the Go
module proxy and verified against the Go checksum database) with the
`go.mod` and `go.sum` in this directory instead. They upgrade its dependencies
to current versions; Litestream's code is unchanged.

`govulncheck` reports two remaining advisories, GO-2022-0635 and GO-2022-0646,
for the client-side encryption package of `github.com/aws/aws-sdk-go` v1. They
have no fix, and Litestream doesn't use that package.

To regenerate these files, for example to pick up dependency security fixes:

```bash
go mod download -json github.com/benbjohnson/litestream@v0.3.14
# Copy the "Dir" from the output to a scratch directory, make it writable, then:
go get golang.org/x/net@latest golang.org/x/crypto@latest \
  golang.org/x/text@latest golang.org/x/oauth2@latest \
  google.golang.org/grpc@latest google.golang.org/protobuf@latest \
  google.golang.org/api@latest cloud.google.com/go/storage@latest \
  github.com/pkg/sftp@latest filippo.io/age@latest \
  github.com/mattn/go-sqlite3@latest
go mod tidy
go test ./...
# Copy go.mod and go.sum back into this directory.
```
