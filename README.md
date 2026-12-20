# LogPasta

[![License](http://img.shields.io/:license-mit-blue.svg?style=flat-square)](LICENSE)

A minimalist web service for uploading and sharing log files.

LogPasta is a maintained fork of [LogPaste](https://github.com/mtlynch/logpaste) by Michael Lynch.

[![LogPasta animated demo](.readme-assets/demo.gif)](.readme-assets/demo.gif)

## Features

- Accept text uploads from command-line, JavaScript, and web UI
- Simple to deploy
  - Runs in a single Docker container
  - Fits in the free tier of Heroku
- Easy database management
  - Syncs persistent data to any S3-compatible cloud storage provider
- Customizable UI without changing source code

## Run LogPasta

### From source

```bash
PORT=3001 go run cmd/logpaste/main.go
```

### From Docker

LogPasta doesn't publish a prebuilt Docker image yet, so build one from this repository first:

```bash
docker build --pull --tag logpasta .
```

To run LogPasta within a Docker container, mount a volume from your local system to store the LogPasta sqlite database.

```bash
docker run \
  -e "PORT=3001" \
  -p 3001:3001/tcp \
  --volume "${PWD}/data:/app/data" \
  --name logpasta \
  logpasta
```

### From Docker + cloud data replication

If you specify settings for an S3 bucket, LogPasta will use [Litestream](https://litestream.io/) to automatically replicate your data to S3.

You can kill the container and start it later, and it will restore your data from the S3 bucket and continue as if there was no interruption.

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
  logpasta
```

Some notes:

- Only run one Docker container for each S3 location
  - LogPasta can't sync writes across multiple instances.

### With custom site settings

LogPasta offers some options to customize the text for your site. Here's an example that uses a custom title, subtitle, and footer:

```bash
docker run \
  -e "PORT=3001" \
  -p 3001:3001/tcp \
  --name logpasta \
  logpasta \
  -title 'My Cool Log Pasting Service' \
  -subtitle 'Upload all your logs for FooBar here' \
  -footer '<h2>Notice</h2><p>Only cool users can share logs here.</p>' \
  -showdocs=false \
  -perminutelimit 5
```

## Parameters

### Command-line flags

| Flag              | Meaning                                            | Default Value                                          |
| ----------------- | -------------------------------------------------- | ------------------------------------------------------ |
| `-title`          | Title to display on homepage                       | `"LogPasta"`                                           |
| `-subtitle`       | Subtitle to display on homepage                    | `"A minimalist, open-source debug log upload service"` |
| `-footer`         | Footer to display on homepage (may include HTML)   |                                                        |
| `-showdocs`       | Whether to display usage documentation on homepage | `true`                                                 |
| `-perminutelimit` | Number of pastes to allow per IP per minute        | `0` (no limit)                                         |
| `-maxsize`        | Max file size users can upload                     | `2` (2 MiB)                                            |

### Docker environment variables

You can adjust behavior of the Docker container by passing these parameters with `docker run -e`:

| Environment Variable           | Meaning                                                                                                                                                                                                                                                                                           |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PORT`                         | TCP port on which to listen for HTTP connections (defaults to 3001)                                                                                                                                                                                                                               |
| `LP_BEHIND_PROXY`              | Set to `y` when clients can reach LogPasta only through your reverse proxy. LogPasta then uses the client IP your proxy reports (for logs and rate limiting) and generates `https://` paste URLs. Uses the last `X-Forwarded-For` entry (the one your proxy added), or `X-Real-IP`.               |
| `LP_CLIENT_IP_HEADER`          | Optional, with `LP_BEHIND_PROXY`. Name of the one header your proxy sets to the client IP, such as `X-Real-IP` (nginx with `proxy_set_header X-Real-IP $remote_addr;`), `CF-Connecting-IP` or `Fly-Client-IP`. Your proxy must overwrite this header, never pass through a value the client sent. |
| `DB_REPLICA_URL`               | S3 URL where you want to replicate the LogPasta datastore (e.g., `s3://mybucket.mydomain.com/db`)                                                                                                                                                                                                 |
| `LITESTREAM_REGION`            | AWS region where your S3 bucket is located                                                                                                                                                                                                                                                        |
| `LITESTREAM_ACCESS_KEY_ID`     | AWS access key ID for an IAM role with access to the bucket where you want to replicate data.                                                                                                                                                                                                     |
| `LITESTREAM_SECRET_ACCESS_KEY` | AWS secret access key for an IAM role with access to the bucket where you want to replicate data.                                                                                                                                                                                                 |

### Docker build args

If you rebuild the Docker image from source, you can adjust the build behavior with `docker build --build-arg`:

| Build Arg            | Meaning                                                                                                                                | Default Value |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------- | ------------- |
| `litestream_version` | Version of [Litestream](https://litestream.io/) to build for data replication. Keep it on `v0.3.x`: 0.5.x can't restore 0.3.x backups. | `v0.3.14`     |

## Deployment

LogPasta is easy to deploy to cloud services. Here are some places it works well:

- [fly.io](docs/deployment/fly.io.md) (recommended)
- [Heroku](docs/deployment/heroku.md)
- [Google Cloud Run](docs/deployment/cloud-run.md)
- [Amazon LightSail](docs/deployment/lightsail.md)

## Further reading

- ["How Litestream Eliminated My Database Server for $0.03/month"](https://mtlynch.io/litestream/): Explains the motivation behind the original LogPaste
