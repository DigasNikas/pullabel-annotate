# Configuration

Pullabel reads its settings from environment variables. It also reads a `.env` file from the directory it starts in; a variable set in the environment wins over the same one in `.env`. `pullabel-annotate init` writes that file for you.

Settings are read once, at startup. Restart Pullabel after changing them.

The forges people sign in with, and who may sign in, aren't settings. They're in the database, you change them on the admin page or with `pullabel-annotate forge`, and a running Pullabel picks the change up by itself: see [Set up your forges](forges.md).

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `PUBLIC_URL` | none (local mode) | The address people open, scheme and host only, e.g. `https://pullabel.example.com`. Leave it empty to run Pullabel for yourself alone (see below). |
| `DATABASE_URL` | SQLite in `PULLABEL_DATA` | `postgres://user:password@host:5432/db?sslmode=…`, or `sqlite:///absolute/path/pullabel.db`. On Postgres, connect as an [ordinary role](operations.md#how-forges-are-kept-apart). |
| `PULLABEL_DATA` | `~/.pullabel`; `/data` in the image; `/var/lib/pullabel-annotate` with the deb and rpm | The directory for the SQLite database, `pullabel.db`, when `DATABASE_URL` isn't set. |
| `LISTEN_ADDR` | `:8080`; `127.0.0.1:8080` in local mode | The address and port the server listens on. |
| `LOG_FORMAT` | `text` | `text` (`key=value` lines) or `json` (one object per line, for log collectors). See [Logs](operations.md#logs). |
| `SESSION_TTL` | `12h` | How long a sign-in lasts, from `5m` to `720h`. Groups and admin rights are read at sign-in, so this is also the longest a removal from a group takes to count. See [Sessions and access](operations.md#sessions-and-access). |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | none | A certificate (full chain) and its key, in PEM, to serve HTTPS without a proxy. Set both or neither. `PUBLIC_URL` must then start with `https://`. Pullabel reads the files again when they change, so renewals need no restart. See [HTTPS](operations.md#https). |
| `PULLABEL_COMMAND` | `pullabel-annotate` | How you run Pullabel's commands, for the ones its messages suggest. The npm package, the Compose file, the Helm chart and the deb and rpm set it. With `docker run`, set it yourself, as [Install](install.md#docker) does. |

These are used by the generated `docker-compose.yml`, not by the server:

| Variable | Meaning |
| --- | --- |
| `POSTGRES_PASSWORD` | Password for the bundled Postgres, which reads it when it first starts. Letters and digits only. `init --compose` generates one. |
| `PULLABEL_PORT` | Where to publish Pullabel's port: `127.0.0.1:8080` by default, this machine only, as with Caddy in front. A bare port such as `8080` opens plain HTTP to the network. |
| `COMPOSE_PROFILES` | `https` also starts Caddy on ports 80 and 443, with a Let's Encrypt certificate for `PUBLIC_URL`'s host name. |
| `PULLABEL_IMAGE` | The image to run, if you build your own. |

## Local mode and team mode

Without `PUBLIC_URL`, Pullabel runs in local mode, for one person on one machine. It listens on `127.0.0.1` only, takes `http://localhost:<port>` as its address, and, without `DATABASE_URL`, keeps SQLite under `~/.pullabel`.

Set `PUBLIC_URL` to run it for a team. The server then listens on every interface.

`PUBLIC_URL` must be exactly the origin people's browsers show. Pullabel refuses changes (labels, dataset edits) from any other origin, so if it sits behind a proxy at `https://pullabel.example.com`, that's the value. Session cookies get the `Secure` flag when it starts with `https://`. In a container, always set it: in local mode, Pullabel listens on the container's own `127.0.0.1`, which nothing outside the container can reach.

## Examples

For a team, behind a proxy that handles HTTPS, with Postgres:

```sh
PUBLIC_URL=https://pullabel.example.com
DATABASE_URL=postgres://pullabel:…@db.internal:5432/pullabel?sslmode=require
```

A single server serving HTTPS itself, with a certificate renewed by certbot, and SQLite:

```sh
PUBLIC_URL=https://pullabel.example.com
LISTEN_ADDR=:443
TLS_CERT_FILE=/etc/letsencrypt/live/pullabel.example.com/fullchain.pem
TLS_KEY_FILE=/etc/letsencrypt/live/pullabel.example.com/privkey.pem
```

On your own machine, none are needed.

## When a setting is wrong

Pullabel checks its settings at startup and stops with a message naming the variable, for example `pullabel-annotate: PUBLIC_URL must not have a path, got "https://example.com/pullabel"`. Pullabel has to be served from the root of its own host name; it can't live under a path.

`pullabel-annotate check` reads the same settings without starting the server, and also says whether the database and every forge will work.

## Helm values

The chart turns these values into the settings above:

| Value | Setting | Default |
| --- | --- | --- |
| `config.publicUrl` | `PUBLIC_URL` | required |
| `config.sessionTtl` | `SESSION_TTL` | `12h` |
| `config.logFormat` | `LOG_FORMAT` | `text` |
| `database.url` | `DATABASE_URL`, stored in a Secret the chart creates | |
| `database.existingSecret`, `database.existingSecretKey` | `DATABASE_URL`, from your own Secret | key `DATABASE_URL` |

Other values:

| Value | Default | Meaning |
| --- | --- | --- |
| `replicaCount` | `2` | Pods to run. More than one needs Postgres. |
| `image.repository`, `image.tag`, `image.digest` | the chart's version | `digest` (`sha256:…`) wins over `tag`. |
| `ingress.enabled`, `ingress.className`, `ingress.host`, `ingress.tls`, `ingress.annotations` | off | An Ingress for `ingress.host`. |
| `service.type`, `service.port` | `ClusterIP`, `80` | |
| `networkPolicy.enabled`, `networkPolicy.from` | off | Let only these peers reach Pullabel's port. |
| `resources` | 50m CPU and 64Mi requested, 256Mi limit | |
| `podSecurityContext`, `securityContext` | non-root user 65532, read-only root filesystem, no capabilities | |
| `nodeSelector`, `tolerations`, `affinity`, `imagePullSecrets` | empty | |

The chart refuses to render without a `config.publicUrl`, without a database, or with SQLite and more than one replica.
