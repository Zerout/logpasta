# Changelog

All notable changes to LogPasta are documented in this file. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and LogPasta uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The release workflow publishes each version's section below as its GitHub release notes, and refuses to release a version that has no section here.

## [Unreleased]

## [0.5.0] - 2026-12-27

LogPasta now protects new servers by default: pastes expire, storage and uploads are limited, and nothing runs as root. Updating keeps all existing pastes and links.

### Before you update

- **Uploads:** each address can now upload 100 pastes at once, and then one more per minute. To turn this off, set `LP_PER_MINUTE_LIMIT=0`. Behind a reverse proxy, check first that the log shows your visitors' addresses, or all of them share this limit.
- **Permissions:** the files in the data folder will belong to user 10001. Scripts that read them as another user may need new permissions.
- **Backups on Google Cloud Storage, Azure Blob Storage or SFTP:** if you come from LogPaste, or from LogPasta 0.4.1 or earlier, run LogPasta 0.4.6 once before this version, so that it converts your backup.

### Added

- Pastes can expire. New installations keep them for 48 hours. `LP_EXPIRE_AFTER` changes that, for example to `30d`, or to `0` to keep them forever. Expired pastes are overwritten in the database.
- All pastes together can have a maximum size. On new installations, that's 2 GiB. `LP_MAX_TOTAL_SIZE` changes it. When it is reached, LogPasta refuses new pastes until old ones expire.
- **Servers that already have pastes keep all of them**, without these two limits, until you set the variables. Then the limits also apply to old pastes.
- The container starts with `docker run --user` even without a volume, or with a new Docker volume.

### Changed

- LogPasta no longer runs as root by default. The container starts as root only to give the data folder to user 10001. If the switch isn't possible, LogPasta keeps running as root, and the log says why.
- The upload limit is on by default, with 100 uploads per address.
- Only LogPasta's own user can read new databases.
- The nginx example in the README allows 100 uploads at once.
- For a new installation with a backup on Google Cloud Storage, Azure Blob Storage or SFTP, set `DB_START_EMPTY=y` for the first start. Without it, the container stops if it finds no database and no backup, because it can't recognise backups by LogPasta 0.4.1 and earlier there.

### Removed

- Litestream 0.3.14, which only restored old backups. The Docker image is about a third smaller, and scanners no longer report CVE-2020-8911 and CVE-2020-8912, which never affected LogPasta.

## [0.4.6] - 2026-12-25

This release makes mistakes in the setup easier to notice, and links independent of the reverse proxy. Existing pastes, links and settings keep working.

### Added

- `LP_BASE_URL` sets the address that links to new pastes start with, for example `https://paste.example.com`. The links are then right even if the reverse proxy doesn't pass on the host name, and clients can't get links to other hosts. Without this setting, LogPasta takes the host name from the request, as before.
- LogPasta warns if the reverse proxy doesn't report visitors' addresses. All visitors would then share one upload limit, and the log would show only the proxy.
- LogPasta warns if `LP_MAX_SIZE` is more than 953, because the database can't store pastes of more than 953 MiB.

### Changed

- Other websites can no longer show pastes in a frame. Before, only the homepage was protected. Links to pastes, downloads and uploads from other websites keep working.

### Known issues

- `govulncheck` reports two advisories without a fix (GO-2022-0635, GO-2022-0646) for the bundled Litestream 0.3.14, in a package that Litestream doesn't use. LogPasta 0.5.0 will no longer include Litestream 0.3.14.

## [0.4.5] - 2026-12-23

This release fixes several security problems and makes LogPasta easier to run safely. Existing pastes, links and flags keep working.

### Security

- Slow clients use much less of the server's memory. LogPasta kept a whole paste in memory until the client had sent or received all of it, so many slow or simultaneous clients could crash it. Now, uploads larger than 64 KiB go to a temporary file in the data folder while they arrive, and downloads are read from the database in pieces. In tests, a crash took about ten times as many connections as before. The nginx example in the README limits those, too.
- Long requests can no longer fill up the disk through the log: an entry contains at most 2 KiB of each text that a client sends. The README shows how to limit the size of Docker's log.
- If `DB_REPLICA_URL` contains an encryption key, it no longer appears in the log.
- Updated the `go-jose` library in the bundled Litestream to 4.1.6, which fixes GO-2026-6810, GO-2026-6811, GO-2026-6812 and GO-2026-6813, known issues in 0.4.3 and 0.4.4. Litestream doesn't use the affected code.
- `LP_BEHIND_PROXY=false`, `no`, `0` and `off` now mean that there is no proxy. Before, any value turned proxy mode on, which let clients forge their IP address and evade the upload limit.
- New pastes get links with 10 random characters instead of 8, which makes them about 4,000 times harder to guess. Existing links keep working.
- The access log shortens links to pastes, because anyone who knows a link can read the paste. Clients can no longer write fake lines to the log when they reach LogPasta without a proxy.
- Pastes are no longer stored in browser and proxy caches, and search engines are asked not to list them. Links from the homepage to other sites no longer reveal the server's address.
- Updated the bundled SQLite from 3.45.1 to 3.55.0, which fixes known vulnerabilities ([GHSA-mm5h-fpwx-37fx](https://github.com/mattn/go-sqlite3/security/advisories/GHSA-mm5h-fpwx-37fx)). They need a crafted database or SQL text, which visitors can't supply.

### Added

- Every setting now has an environment variable, such as `LP_PER_MINUTE_LIMIT` for `-perminutelimit`, and the README uses these everywhere. The flags keep working. If you use both, the flag counts.
- Documented what to set behind nginx, Caddy, Traefik, Apache and HAProxy, so that LogPasta can tell visitors apart.
- Documented how to run the Docker image without root, with a read-only file system and a memory limit, using `docker run` or Docker Compose, and how to switch to this setup.
- LogPasta logs its settings when it starts, and warns about options that it ignores or that make no sense. For example, it ignores everything after `-showdocs false`, which must be written as `-showdocs=false`.
- LogPasta warns if a request seems to come through a reverse proxy that it hasn't been told about, or if it can't write to its database.
- LogPasta warns if the value of `LP_BEHIND_PROXY` is unclear, or if `LP_CLIENT_IP_HEADER` has no effect because `LP_BEHIND_PROXY` isn't set.
- The release archives and the Docker image contain the license texts of LogPasta, Litestream and the code they include. The archives used to contain only the binary.
- A [security policy](https://github.com/Zerout/logpasta/blob/master/SECURITY.md) and a [contribution guide](https://github.com/Zerout/logpasta/blob/master/CONTRIBUTING.md).

### Changed

- Only the highest version is now marked as the latest release on GitHub and tagged `latest` on Docker Hub and the GitHub Container Registry. Before, whichever release finished last took `latest`, even if it was an older version. Releases also run one at a time.
- If an upload form has several fields, LogPasta always uses the first text field, or the first file if there is no text. Before, it picked one at random.
- Downloads announce their size, so that clients notice if the connection breaks before the end.
- If LogPasta has no access to its data folder, the error says which user needs it.
- Release notes no longer have line breaks in the middle of sentences.
- Dependabot now proposes new versions of LogPasta's dependencies every month.

### Fixed

- With Litestream, LogPasta now leaves checkpoints of the database to Litestream even while it handles several requests at once.
- Folders of static files no longer show a listing, and malformed static paths are answered with 404 instead of 500.
- If a paste is too large, the error always says so.

### Removed

- The outdated deployment guides for Heroku and Google Cloud Run. The last version is [in the 0.4.4 source code](https://github.com/Zerout/logpasta/tree/0.4.4/docs/deployment).
- The Nix development environment and `dev-scripts/enable-multiarch-docker`, which nothing used anymore.

### Known issues

- `govulncheck` reports two advisories without a fix (GO-2022-0635, GO-2022-0646) for the bundled Litestream 0.3.14, in a package that Litestream doesn't use. LogPasta 0.5.0 will no longer include Litestream 0.3.14.

## [0.4.4] - 2026-12-21

The first release whose binaries run on their own. The Docker images are unchanged apart from the embedded homepage template.

### Fixed

- The release binaries now run on their own. The homepage template is embedded in the binary instead of being read from `views/` in the working directory, so the homepage no longer fails with an error when the binary runs outside a copy of the source tree.
- Release archives are gzip-compressed, as their `.tar.gz` names say. Earlier archives used the legacy `compress` format, which `tar -xzf` happens to open. The 0.4.3 release failed to package its binaries, so 0.4.3 has no release binaries.
- CI now checks that the release binaries can be packaged.

### Added

- Documented running LogPasta from the release binaries, verifying them with `SHA256SUMS`, and replicating data with Litestream without Docker.

## [0.4.3] - 2026-12-21

No release binaries were published for this version; use 0.4.4.

Upgrade straight to this version from 0.4.1 or earlier if you use Litestream replication (`DB_REPLICA_URL`). See [Upgrading Litestream replication](https://github.com/Zerout/logpasta#upgrading-litestream-replication).

### Fixed

- Existing Litestream 0.3.x backups are now restored from Google Cloud Storage, Azure Blob Storage and SFTP replicas. Litestream 0.5 can only read 0.3.x backups from S3 and local files, so with those replica types LogPasta 0.4.2 started with an empty database. The image now also contains Litestream 0.3.14, used only to restore a 0.3.x backup when the local database is missing and Litestream 0.5 finds no backup. If that restore fails, the container stops instead of starting with an empty database.
- `gcs://` replica URLs, which Litestream 0.3.x used and the Cloud Run guide documented, work again. Litestream 0.5 only accepts `gs://`, so LogPasta 0.4.2 failed to start with them.
- The end-to-end tests no longer start before the server is ready.

### Security

- Litestream 0.3.14 is built from its unmodified release source with updated dependencies, removing the known vulnerabilities of its original dependencies. `govulncheck` reports two advisories without a fix (GO-2022-0635, GO-2022-0646) in a package of `aws-sdk-go` v1 that Litestream doesn't use.
- Docker images carry build provenance and an SBOM. The release workflow also writes a `SHA256SUMS` file for the binaries, first published with 0.4.4.
- The release workflow no longer keeps the GitHub token in the checkout, and never replaces files already attached to a release.

### Deprecated

- The bundled Litestream 0.3.14 is temporary and will be removed in LogPasta 0.5.0. If you replicate to Google Cloud Storage, Azure Blob Storage or SFTP, run a 0.4.x version from 0.4.3 onwards at least once before upgrading to 0.5.0, so that Litestream writes a 0.5 backup.

### Changed

- The e2e tests require the Docker Compose plugin (`docker compose`); the end-of-life standalone `docker-compose` is no longer supported.

## [0.4.2] - 2026-12-21

No Docker images were published for this version. Use 0.4.3 instead.

### Changed

- Upgraded Litestream from 0.3.14 to 0.5.21, which writes new backups in the LTX format. LogPasta 0.4.1 and earlier can't read those backups.
- Updated `litestream.yml` to the Litestream 0.5 single-`replica` format.
- Documented upgrading Litestream replication in the README.

### Known issues

- With Google Cloud Storage, Azure Blob Storage and SFTP replicas, LogPasta started with an empty database instead of restoring an existing Litestream 0.3.x backup, and `gcs://` replica URLs failed. Fixed in 0.4.3.

## [0.4.1] - 2026-12-21

### Changed

- Replaced CircleCI with GitHub Actions. Version tags run the full CI suite before publishing release binaries to GitHub and multi-arch Docker images to Docker Hub (`zeroutin/logpasta`) and the GitHub Container Registry (`ghcr.io/zerout/logpasta`).
- Documented the published Docker images.
- Upgraded ESLint to 10 with a flat config, and updated development dependencies.

## [0.4.0] - 2026-12-20

The first release of LogPasta, a fork of [LogPaste](https://github.com/mtlynch/logpaste) 0.3.5 by Michael Lynch. See the [release notes](https://github.com/Zerout/logpasta/releases/tag/0.4.0).

[Unreleased]: https://github.com/Zerout/logpasta/compare/0.5.0...HEAD
[0.5.0]: https://github.com/Zerout/logpasta/compare/0.4.6...0.5.0
[0.4.6]: https://github.com/Zerout/logpasta/compare/0.4.5...0.4.6
[0.4.5]: https://github.com/Zerout/logpasta/compare/0.4.4...0.4.5
[0.4.4]: https://github.com/Zerout/logpasta/compare/0.4.3...0.4.4
[0.4.3]: https://github.com/Zerout/logpasta/compare/0.4.2...0.4.3
[0.4.2]: https://github.com/Zerout/logpasta/compare/0.4.1...0.4.2
[0.4.1]: https://github.com/Zerout/logpasta/compare/0.4.0...0.4.1
[0.4.0]: https://github.com/Zerout/logpasta/releases/tag/0.4.0
