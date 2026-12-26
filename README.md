# LogPasta

[![CI](https://github.com/Zerout/logpasta/actions/workflows/ci.yml/badge.svg)](https://github.com/Zerout/logpasta/actions/workflows/ci.yml)
[![Docker Pulls](https://img.shields.io/docker/pulls/zeroutin/logpasta)](https://hub.docker.com/r/zeroutin/logpasta/)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

A minimalist web service for uploading and sharing log files.

LogPasta is a fork of [LogPaste](https://github.com/mtlynch/logpaste) by Michael Lynch.

## Features

- Accept text uploads from command-line, JavaScript, and web UI
- Simple to deploy
  - Runs in a single Docker container
- Easy database management
  - Syncs persistent data to any S3-compatible cloud storage provider
- Customizable UI without changing source code

## Run LogPasta

### From source

```bash
PORT=3001 go run ./cmd/logpasta
```

### From release binaries

Releases from 0.4.4 onwards include the LogPasta server for Linux on amd64, arm64 and armv7, as a single static binary, and a `SHA256SUMS` file for verifying your download. (Earlier binaries serve their homepage only when started next to the `views/` directory from the source tree.) Since 0.4.5, the archives also contain the license texts of LogPasta and of the code it includes. In the Docker image, you'll find those in `/app/licenses`.

```bash
VERSION=0.4.6
ARCH=amd64 # or arm64, armv7

curl -fLO "https://github.com/Zerout/logpasta/releases/download/${VERSION}/logpasta-v${VERSION}-linux-${ARCH}.tar.gz"
curl -fLO "https://github.com/Zerout/logpasta/releases/download/${VERSION}/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf "logpasta-v${VERSION}-linux-${ARCH}.tar.gz"

PORT=3001 ./logpasta
```

LogPasta stores pastes in `data/store.db`, relative to the directory you start it from, so always start it from the same directory, and back up `data/` or replicate it as described below. The [environment variables](#environment-variables) are the same as with Docker. Before exposing LogPasta to the internet, read [Securing your deployment](#securing-your-deployment).

#### Replicating data without Docker

The binaries don't include [Litestream](https://litestream.io/). To replicate your data the way the Docker image does, [install Litestream 0.5](https://litestream.io/install/), then use the `litestream.yml` from the same release:

```bash
curl -fLO "https://raw.githubusercontent.com/Zerout/logpasta/${VERSION}/litestream.yml"

export DB_PATH="${PWD}/data/store.db"
export DB_REPLICA_URL=s3://your-bucket-name/db
export DB_SYNC_INTERVAL=10s
export LITESTREAM_ACCESS_KEY_ID=YOUR-ACCESS-ID
export LITESTREAM_SECRET_ACCESS_KEY=YOUR-SECRET-ACCESS-KEY
export LITESTREAM_REGION=YOUR-REGION

# If there is no local database, for example on a new machine, restore the
# newest backup first.
if [ ! -f "${DB_PATH}" ]; then
  litestream restore -config litestream.yml -if-replica-exists "${DB_PATH}"
fi

PORT=3001 litestream replicate -config litestream.yml -exec ./logpasta
```

Some notes:

- Keep `DB_REPLICA_URL` set in the environment LogPasta starts with: it tells LogPasta that Litestream manages the database's write-ahead log.
- Stop LogPasta with `Ctrl-C` or `kill` (not `kill -9`), so that Litestream performs a final sync before it exits.
- Litestream 0.5 can't restore Litestream 0.3.x backups from Google Cloud Storage, Azure Blob Storage or SFTP. To migrate one of those, run the Docker image once as described in [Upgrading Litestream replication](#upgrading-litestream-replication).

### From Docker

Prebuilt images for amd64, arm64 and armv7 are published for every release on [Docker Hub](https://hub.docker.com/r/zeroutin/logpasta) as `zeroutin/logpasta` and on the GitHub Container Registry as `ghcr.io/zerout/logpasta`. The examples below use Docker Hub; you can swap in the other name.

To run LogPasta within a Docker container, mount a volume from your local system to store the LogPasta sqlite database.

```bash
docker run \
  -e "PORT=3001" \
  -p 3001:3001/tcp \
  --volume "${PWD}/data:/app/data" \
  --name logpasta \
  zeroutin/logpasta
```

This is the quickest way to try LogPasta. For a permanent installation, use the next setup instead.

### From Docker, without root

With this setup, LogPasta runs as an ordinary user instead of root, can write only to its data folder, and can use at most 512 MB of memory. Docker keeps at most 100 MB of its log.

First, create the data folder and give it to a user ID that no account on your server uses, here 10001. Nobody else can read the folder then, which matters because logs often contain secrets:

```bash
mkdir -p data
sudo chown -R 10001:10001 data
sudo chmod 700 data
```

Then start LogPasta with `docker run`:

```bash
docker run \
  --detach \
  --restart unless-stopped \
  --user 10001:10001 \
  --read-only \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --memory 512m \
  --log-driver local \
  -e "PORT=3001" \
  -p 127.0.0.1:3001:3001/tcp \
  --volume "${PWD}/data:/app/data" \
  --name logpasta \
  zeroutin/logpasta:0.4.6
```

If you prefer [Docker Compose](https://docs.docker.com/compose/), save the same setup as `compose.yaml` instead, and start it with `docker compose up -d`:

```yaml
services:
  logpasta:
    image: zeroutin/logpasta:0.4.6
    container_name: logpasta
    user: "10001:10001"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 512m
    logging: { driver: local }
    restart: unless-stopped
    environment:
      PORT: "3001"
      # Is there a reverse proxy in front? Then add the variables from the
      # section "Behind a reverse proxy".
    ports: ["127.0.0.1:3001:3001"]
    volumes: ["./data:/app/data"]
```

Either way, LogPasta accepts connections only from the server itself. To make it available to others, put a reverse proxy in front of it, and tell LogPasta about the proxy, as explained in [Behind a reverse proxy](#behind-a-reverse-proxy).

To switch from a container that runs as root:

1. Check that its data is in a folder on your server. This command prints the folder. If it prints nothing, removing the container deletes all pastes.

   ```bash
   docker inspect -f '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Source}}{{end}}{{end}}' logpasta
   ```

2. Stop and remove the container with `docker stop logpasta` and `docker rm logpasta`.
3. Follow the steps above with that folder, and add the settings that you used before.

### From Docker + cloud data replication

If you specify settings for an S3 bucket, LogPasta will use [Litestream](https://litestream.io/) to automatically replicate your data to S3.

LogPasta 0.4.2 and later use Litestream 0.5. If you are upgrading an existing deployment that sets `DB_REPLICA_URL`, see [Upgrading Litestream replication](#upgrading-litestream-replication).

You can stop the container with `docker stop`, remove it, and start a new one later, and it will restore your data from the S3 bucket and continue as if there was no interruption. Don't use `docker kill` or `docker rm -f`: they skip the final sync, so the newest pastes could be lost.

```bash
LITESTREAM_ACCESS_KEY_ID=YOUR-ACCESS-ID
LITESTREAM_SECRET_ACCESS_KEY=YOUR-SECRET-ACCESS-KEY
LITESTREAM_REGION=YOUR-REGION
DB_REPLICA_URL=s3://your-bucket-name/db

docker run \
  -e "PORT=3001" \
  -e "LITESTREAM_ACCESS_KEY_ID=${LITESTREAM_ACCESS_KEY_ID}" \
  -e "LITESTREAM_SECRET_ACCESS_KEY=${LITESTREAM_SECRET_ACCESS_KEY}" \
  -e "LITESTREAM_REGION=${LITESTREAM_REGION}" \
  -e "DB_REPLICA_URL=${DB_REPLICA_URL}" \
  -p 3001:3001/tcp \
  --name logpasta \
  zeroutin/logpasta
```

Some notes:

- Only run one Docker container for each S3 location
  - LogPasta can't sync writes across multiple instances.

### Upgrading Litestream replication

LogPasta 0.4.2 upgraded Litestream from 0.3.x to 0.5.21. Your SQLite database and LogPasta environment variables are unchanged, but Litestream now writes new backups in the v0.5 LTX format. Existing replicas do not need to be recreated: when the local database is missing, LogPasta restores your 0.3.x backup.

Upgrade straight to LogPasta 0.4.3 or later. Litestream 0.5 can only read 0.3.x backups from S3 and local files, so for other replica types (Google Cloud Storage, Azure Blob Storage and SFTP) LogPasta 0.4.3 and later restore a 0.3.x backup with a bundled copy of Litestream 0.3.14 when there is no 0.5 backup yet. LogPasta 0.4.2 lacked this and started with an empty database on those replica types, and it failed to start with `gcs://` replica URLs. No 0.4.2 Docker images were published, so this only affects 0.4.2 images you built yourself; see [If you ran LogPasta 0.4.2](#if-you-ran-logpasta-042).

If you use `DB_REPLICA_URL`:

1. Stop the old container gracefully so Litestream performs its final sync:

   ```bash
   docker stop logpasta
   ```

2. Back up the local `/app/data` directory, and keep the old image (`zeroutin/logpasta:0.4.1`) and existing remote backup objects until you have verified the new backup.
3. Pull `zeroutin/logpasta:0.4.6` and recreate the container with the same `DB_REPLICA_URL`, `LITESTREAM_*` environment variables, and data volume. With S3, make sure `LITESTREAM_REGION` matches your bucket's region.
4. Check the container logs. Startup should show `litestream version=v0.5.21`, and new backup files will appear under `ltx/` alongside the existing `generations/` directory in your bucket. If the local database is missing, LogPasta restores the newest backup. With S3, that is the newest of the v0.3 and v0.5 backups; with other replica types, it is the newest v0.5 backup, or the newest v0.3 backup if there is no v0.5 backup yet.
5. Test a restore into a temporary directory before relying on the new backup:

   ```bash
   mkdir -p /tmp/logpasta-restore

   docker run --rm \
     --entrypoint /app/litestream \
     -e "DB_PATH=/app/data/store.db" \
     -e "DB_REPLICA_URL=${DB_REPLICA_URL}" \
     -e "LITESTREAM_ACCESS_KEY_ID=${LITESTREAM_ACCESS_KEY_ID}" \
     -e "LITESTREAM_SECRET_ACCESS_KEY=${LITESTREAM_SECRET_ACCESS_KEY}" \
     -e "LITESTREAM_REGION=${LITESTREAM_REGION}" \
     -v /tmp/logpasta-restore:/tmp/restore \
     zeroutin/logpasta:0.4.6 \
     restore -integrity-check quick -o /tmp/restore/store.db /app/data/store.db
   ```

   The restore should exit successfully. If you have `sqlite3` installed, you can inspect the restored copy:

   ```bash
   sqlite3 /tmp/logpasta-restore/store.db 'SELECT count(*) FROM entries;'
   ```

The old `generations/` backup files are left in place by Litestream 0.5. Once you have verified new backups and a successful restore, you can remove the old files at your convenience. Keep in mind that LogPasta 0.4.1 and earlier cannot read backups created by 0.5.21, so if you need to roll back after the new version has replicated data, restore with 0.4.3 or later, or keep your local `/app/data` volume intact.

#### If you ran LogPasta 0.4.2

If you built and ran LogPasta 0.4.2 with a Google Cloud Storage, Azure Blob Storage or SFTP replica, and it started without your existing pastes, they are still in the old `generations/` folder of your replica. LogPasta 0.4.3 and later won't restore them automatically, because 0.4.2 has already written a v0.5 backup, which LogPasta now prefers. To get a copy of your old pastes, restore them with the bundled Litestream 0.3.14, passing the same credentials you run LogPasta with:

```bash
mkdir -p /tmp/logpasta-restore

docker run --rm \
  --entrypoint /app/litestream-legacy \
  -v /tmp/logpasta-restore:/tmp/restore \
  zeroutin/logpasta:0.4.6 \
  restore -o /tmp/restore/store-v0.3.db "${DB_REPLICA_URL}"
```

For Google Cloud Storage, write the replica URL as `gcs://` here, which is what Litestream 0.3.14 expects.

### With custom site settings

You can customize your site with environment variables. Here's an example that uses a custom title, subtitle, and footer:

```bash
docker run \
  -e "PORT=3001" \
  -e "LP_TITLE=Example Logs" \
  -e "LP_SUBTITLE=Upload logs for our support team" \
  -e "LP_FOOTER=<h2>Notice</h2><p>Please remove passwords before you upload a log.</p>" \
  -e "LP_SHOW_DOCS=false" \
  -e "LP_PER_MINUTE_LIMIT=5" \
  -p 3001:3001/tcp \
  --name logpasta \
  zeroutin/logpasta:0.4.6
```

With Docker Compose, set the same variables under `environment`. See [all environment variables](#environment-variables).

## Securing your deployment

Anyone who knows a paste's URL can read it, and logs often contain secrets, so treat your instance like any other internet-facing service:

- **Serve it over HTTPS.** LogPasta itself only speaks plain HTTP. Put a reverse proxy that handles TLS, such as nginx or Caddy, in front of it.
- **Make the proxy the only way in.** Ports published with `docker run -p` bypass host firewalls such as UFW. If your proxy runs on the same host, publish the port on loopback only (`-p 127.0.0.1:3001:3001`), or put both containers on one Docker network and don't publish the port at all.
- **Tell LogPasta about the proxy.** Otherwise, the log and the upload limit can't tell visitors apart. [Behind a reverse proxy](#behind-a-reverse-proxy) explains what to set for which proxy.
- **Protect your proxy's logs too.** Anyone who knows a paste's link can read it. LogPasta shortens these links in its own log, but reverse proxies such as nginx log them in full.
- **Keep your data.** Mount a volume on `/app/data` or set up Litestream (`DB_REPLICA_URL`). Otherwise, removing or recreating the container, for example to upgrade it, deletes every paste.
- **Choose your limits.** On new installations, pastes expire after 48 hours, and all of them together can have up to 2 GiB. When that is reached, LogPasta refuses new pastes until old ones expire. Installations that already had pastes before 0.5.0 keep everything, without a limit, until you set `LP_EXPIRE_AFTER` and `LP_MAX_TOTAL_SIZE`. Every address can upload 100 pastes at once, and then one more per minute (`LP_PER_MINUTE_LIMIT`).
- **Limit the log.** Normally, Docker never deletes a container's log, so it can grow until the disk is full. With `--log-driver local`, as in the [setup without root](#from-docker-without-root), Docker keeps only the newest 100 MB.
- **Stop it gracefully.** Use `docker stop` (not `docker kill` or `docker rm -f`), so that with Litestream the newest pastes are synced to your bucket before the container exits.
- **Stay up to date.** For a new version, change the version number in your `docker run` command, and stop, remove and start the container. With Docker Compose, change it in `compose.yaml` and run `docker compose up -d`. If you build the image yourself, rebuild regularly with `docker build --pull` to pick up security fixes in the base image.
- **Don't run it as root.** The Docker image starts LogPasta as root inside the container unless you choose another user. The [setup without root](#from-docker-without-root) explains how.

### Behind a reverse proxy

Behind a proxy, all requests reach LogPasta from the proxy's address. Unless LogPasta knows about the proxy, all visitors look the same: the log shows only the proxy, and everyone shares one upload limit. Two environment variables change that:

- `LP_BEHIND_PROXY=y` makes LogPasta use the visitor's address that the proxy reports, instead of the proxy's own address. The links that command-line uploads get back then start with `https://`, too.
- `LP_CLIENT_IP_HEADER` names the header in which the proxy reports the visitor's address. Without it, LogPasta looks in `X-Forwarded-For`, which most proxies send.

Set exactly what the table says for your proxy:

| Proxy   | Variables for LogPasta                                  | Proxy configuration    |
| ------- | ------------------------------------------------------- | ---------------------- |
| nginx   | `LP_BEHIND_PROXY=y` and `LP_CLIENT_IP_HEADER=X-Real-IP` | See the example below  |
| Caddy   | `LP_BEHIND_PROXY=y`                                     | Nothing to add         |
| Traefik | `LP_BEHIND_PROXY=y`                                     | Nothing to add         |
| Apache  | `LP_BEHIND_PROXY=y`                                     | `ProxyPreserveHost On` |
| HAProxy | `LP_BEHIND_PROXY=y`                                     | `option forwardfor`    |

LogPasta trusts what the header says, so a wrong setting lets visitors fake their address and get around the upload limit:

- Set these variables only if visitors can't reach LogPasta without the proxy.
- Set `LP_CLIENT_IP_HEADER` only to a header that your proxy always overwrites. For example, nginx does that with `X-Real-IP` if you configure it as below, but Caddy passes on whatever the visitor sends in it.
- If a service such as Cloudflare is in front of your proxy, your proxy sees only the address of that service. Use the header that the service sets, for Cloudflare `LP_CLIENT_IP_HEADER=CF-Connecting-IP`, and make sure that nobody can reach your proxy without the service.

The links that command-line uploads get back contain the host name that the proxy passes on. If you want them to always start with the same address, set `LP_BASE_URL` to it, for example to `https://paste.example.com`. LogPasta 0.4.5 and earlier don't know this variable yet.

To check your setup, send a request with a fake address through the proxy. The log must show your own address, not `203.0.113.9`:

```bash
curl -s -o /dev/null -H 'X-Forwarded-For: 203.0.113.9' -H 'X-Real-IP: 203.0.113.9' https://paste.example.com/
docker logs logpasta 2>&1 | tail -n 1
```

If a request arrives without the visitor's address, LogPasta 0.4.6 and later also log a warning.

With `docker run`, set the variables with `-e`. For example, behind nginx on the same host, after preparing the data folder for the [setup without root](#from-docker-without-root):

```bash
docker run \
  --detach \
  --restart unless-stopped \
  --user 10001:10001 \
  --read-only \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --memory 512m \
  --log-driver local \
  -e "PORT=3001" \
  -e "LP_BEHIND_PROXY=y" \
  -e "LP_CLIENT_IP_HEADER=X-Real-IP" \
  -p 127.0.0.1:3001:3001/tcp \
  --volume "${PWD}/data:/app/data" \
  --name logpasta \
  zeroutin/logpasta:0.4.6
```

With Docker Compose, set them under `environment` instead:

```yaml
environment:
  PORT: "3001"
  LP_BEHIND_PROXY: "y"
  LP_CLIENT_IP_HEADER: X-Real-IP
```

This is the matching configuration for nginx:

```nginx
# In the http {} block: let each client IP upload 100 pastes at once, and then
# 10 per minute, and use 20 connections at the same time.
map $request_method $logpasta_upload_client {
    default "";
    POST    $binary_remote_addr;
    PUT     $binary_remote_addr;
}
limit_req_zone $logpasta_upload_client zone=logpasta_uploads:10m rate=10r/m;
limit_conn_zone $binary_remote_addr zone=logpasta_connections:10m;

server {
    # ... your listen, server_name and TLS settings ...

    location / {
        proxy_pass http://127.0.0.1:3001;
        # Use $http_host instead if nginx listens on a port other than 443,
        # so that paste URLs keep the port.
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # LogPasta accepts pastes up to 2 MiB by default (LP_MAX_SIZE).
        client_max_body_size 3m;
        limit_req zone=logpasta_uploads burst=100 nodelay;
        limit_req_status 429;
        limit_conn logpasta_connections 20;
        limit_conn_status 429;
    }
}
```

## Migrating from LogPaste

LogPasta uses the same database file, flags, and environment variables as LogPaste 0.3.5, so you can switch images without converting your SQLite database. LogPasta 0.4.2 and later use Litestream 0.5, so new backups are written in the newer LTX format. LogPasta 0.4.3 and later restore backups made by LogPaste's Litestream 0.3.x from every replica type; see [Upgrading Litestream replication](#upgrading-litestream-replication). Changes you might notice:

- Each flag now has an [environment variable](#environment-variables), such as `LP_TITLE` for `-title`. The flags keep working.
- The default site title is "LogPasta". Set `LP_TITLE` to choose your own.
- HTML in the title and subtitle is shown as text. The footer still accepts HTML.
- The homepage only loads scripts, styles, and images from your own server. Other sites can't embed the homepage or pastes in a frame. Parts of a custom footer that use inline `style` attributes or external images or scripts won't display.
- With `LP_BEHIND_PROXY`, the client IP comes from the last `X-Forwarded-For` entry instead of the first (which clients can forge), or from `LP_CLIENT_IP_HEADER` if you set it. On some hosting platforms the last entry is the platform's own address, so set `LP_CLIENT_IP_HEADER` to the client-IP header the platform provides, or to the one your first proxy sets if you run several in a row, such as Cloudflare in front of nginx. On Google Cloud Run there's no such header, so don't rely on `LP_PER_MINUTE_LIMIT` there.
- The RFC 7239 `Forwarded` header is no longer used to find client IPs. If your proxy sends only that header, make it send `X-Forwarded-For` or `X-Real-IP` as well.
- With an upload limit, IPv6 clients in the same /64 network now share one limit, since one user can usually switch between all of its addresses.
- `docker stop` now finishes within about a second instead of waiting for Docker's 10-second timeout.
- The server program is now called `logpasta`: `/app/logpasta` in the Docker image and `cmd/logpasta` in the source. If you override the image's entrypoint, update that path.
- The script for uploading from other websites is now `/static/js/logpasta.js` and defines `window.logpasta`. Pages that still load `/static/js/logpaste.js` or call `logpaste.uploadText()` keep working.

## Parameters

LogPasta reads its settings from environment variables. With `docker run`, set them with `-e`. With Docker Compose, set them under `environment`.

When LogPasta starts, it logs the settings in effect, and warns about the ones that it ignores:

```bash
docker logs logpasta 2>&1 | grep -E 'Settings|WARNING'
```

### Environment variables

| Variable                       | Meaning                                                                                                                                                                                                      | Default                                                |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------ |
| `PORT`                         | TCP port on which LogPasta accepts HTTP connections                                                                                                                                                          | `3001`                                                 |
| `LP_TITLE`                     | Title of the homepage                                                                                                                                                                                        | `LogPasta`                                             |
| `LP_SUBTITLE`                  | Subtitle of the homepage                                                                                                                                                                                     | `A minimalist, open-source debug log upload service`   |
| `LP_FOOTER`                    | Footer of the homepage, which may contain HTML                                                                                                                                                               | None                                                   |
| `LP_SHOW_DOCS`                 | Whether the homepage explains how to upload from the command line and with JavaScript                                                                                                                        | `true`                                                 |
| `LP_PER_MINUTE_LIMIT`          | Uploads that an IP may make in a burst. It then regains one per minute. IPv6 clients are grouped by /64. `0` means no limit                                                                                  | `100`                                                  |
| `LP_MAX_SIZE`                  | Maximum size of a paste in MiB, at most 953. While LogPasta saves a paste, it needs about twice that much memory                                                                                             | `2`                                                    |
| `LP_EXPIRE_AFTER`              | Time after which pastes are deleted for good, such as `48h` or `30d`. `0` keeps them forever. This also applies to pastes that already exist                                                                 | `48h`, or `0` with pastes from before 0.5.0            |
| `LP_MAX_TOTAL_SIZE`            | Maximum size of all pastes together in MiB. LogPasta then refuses new ones. `0` means no limit                                                                                                               | `2048`, or `0` with pastes from before 0.5.0           |
| `LP_BEHIND_PROXY`              | Whether visitors can reach LogPasta only through a reverse proxy. LogPasta then uses the address that the proxy reports, and returns `https://` links. See [Behind a reverse proxy](#behind-a-reverse-proxy) | `false`                                                |
| `LP_CLIENT_IP_HEADER`          | Header in which the reverse proxy reports the visitor's address. See [Behind a reverse proxy](#behind-a-reverse-proxy)                                                                                       | Last address in `X-Forwarded-For`, or else `X-Real-IP` |
| `LP_BASE_URL`                  | Address that links to new pastes start with, such as `https://paste.example.com`. See [Behind a reverse proxy](#behind-a-reverse-proxy)                                                                      | Host name in the request                               |
| `DB_REPLICA_URL`               | Where Litestream replicates the database, such as `s3://your-bucket-name/db`                                                                                                                                 | None                                                   |
| `DB_SYNC_INTERVAL`             | How often Litestream replicates changes                                                                                                                                                                      | `10s`                                                  |
| `LITESTREAM_REGION`            | AWS region of your S3 bucket                                                                                                                                                                                 | None                                                   |
| `LITESTREAM_ACCESS_KEY_ID`     | AWS access key ID of an IAM user with access to the bucket                                                                                                                                                   | None                                                   |
| `LITESTREAM_SECRET_ACCESS_KEY` | AWS secret access key that belongs to it                                                                                                                                                                     | None                                                   |

For `LP_SHOW_DOCS` and `LP_BEHIND_PROXY`, `yes`, `y`, `on` and `1` also mean `true`, and `no`, `n`, `off` and `0` also mean `false`.

### Command-line flags

If you already use flags, you can keep them. They do the same as these environment variables, which LogPasta 0.4.4 and earlier don't know yet. If you use both, the flag counts.

| Flag              | Environment variable  |
| ----------------- | --------------------- |
| `-title`          | `LP_TITLE`            |
| `-subtitle`       | `LP_SUBTITLE`         |
| `-footer`         | `LP_FOOTER`           |
| `-showdocs`       | `LP_SHOW_DOCS`        |
| `-perminutelimit` | `LP_PER_MINUTE_LIMIT` |
| `-maxsize`        | `LP_MAX_SIZE`         |

Write `-showdocs=false` with an equals sign. With a space, LogPasta ignores all flags after it.

### Building the Docker image yourself

To build the image from this repository instead of pulling it:

```bash
docker build --pull --tag logpasta .
```

Then use `logpasta` as the image name in the examples above. You can adjust the build with `docker build --build-arg`:

| Build Arg            | Meaning                                                                                                                                                  | Default Value |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------- |
| `litestream_version` | Version of [Litestream](https://litestream.io/) to build for data replication. 0.5.x can restore 0.3.x backups but writes new backups in the LTX format. | `v0.5.21`     |

## Contributing

Bug reports and pull requests are welcome; see [how to contribute](CONTRIBUTING.md). Please [report security problems privately](SECURITY.md).

## Further reading

- ["How Litestream Eliminated My Database Server for $0.03/month"](https://mtlynch.io/litestream/): Explains the motivation behind the original LogPaste
