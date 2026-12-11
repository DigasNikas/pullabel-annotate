# Configuration

Pullabel reads its settings from environment variables. It also reads a `.env` file from the directory it starts in; a variable set in the environment wins over the same one in `.env`. `pullabel-annotate init` writes that file for you.

Settings are read once, at startup. Restart Pullabel after changing them.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `FORGE` | `gitlab` | `gitlab`, `github`, `gitea` or `forgejo`. One forge per instance. |
| `FORGE_URL` | none; `https://github.com` on GitHub | Your forge, without a trailing path: `https://gitlab.com`, `https://gitlab.example.com`, `https://gitea.com`, `https://codeberg.org`. On GitHub, leave it out for GitHub.com or set your Enterprise Server, e.g. `https://github.acme.com`. |
| `FORGE_CLIENT_ID` | none | The client ID of the sign-in app: the GitLab or Gitea OAuth application, or the GitHub App. See [Set up your forge](forges.md). Must stay empty on Forgejo. |
| `ALLOW_TOKEN_LOGIN` | `false` | `true` lets people sign in by pasting a read-only personal access token. Required on Forgejo. |
| `PUBLIC_URL` | none (local mode) | The address people open, scheme and host only, e.g. `https://pullabel.example.com`. Leave it empty to run Pullabel for yourself alone (see below). |
| `ALLOWED_GROUPS` | `*` in local mode | Who may sign in: a comma-separated list, or `*` for anyone with an account on the forge. On GitLab, group paths (`acme/engineering`); members of subgroups count. On GitHub, Gitea and Forgejo, organizations (`acme`) or teams (`acme/backend`). |
| `ADMINS` | none | Comma-separated people who can see and manage every dataset: `id:` and a forge user ID (`id:1234`), or a username. Prefer IDs: a username can be renamed or deleted and then taken by someone else. An admin who signs in by username gets a log line with their ID. |
| `DATABASE_URL` | SQLite in `PULLABEL_DATA` | `postgres://user:password@host:5432/db?sslmode=…`, or `sqlite:///absolute/path/pullabel.db`. Use one database per forge. |
| `PULLABEL_DATA` | `~/.pullabel`; `/data` in the image; `/var/lib/pullabel` with the deb and rpm | The directory for the SQLite database when `DATABASE_URL` isn't set. The file is named `pullabel-<forge>.db`. |
| `LISTEN_ADDR` | `:8080`; `127.0.0.1:8080` in local mode | The address and port the server listens on. |
| `LOG_FORMAT` | `text` | `text` (`key=value` lines) or `json` (one object per line, for log collectors). See [Logs](operations.md#logs). |
| `SESSION_TTL` | `12h` | How long a sign-in lasts, from `5m` to `720h`. Groups and admin rights are read at sign-in, so this is also the longest a removal from a group takes to count. See [Sessions and access](operations.md#sessions-and-access). |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | none | A certificate (full chain) and its key, in PEM, to serve HTTPS without a proxy. Set both or neither. `PUBLIC_URL` must then start with `https://`. Pullabel reads the files again when they change, so renewals need no restart. See [HTTPS](operations.md#https). |

You need at least one way to sign in: `FORGE_CLIENT_ID`, `ALLOW_TOKEN_LOGIN=true`, or both, in which case the sign-in page offers both.

These are used by the generated `docker-compose.yml`, not by the server:

| Variable | Meaning |
| --- | --- |
| `POSTGRES_PASSWORD` | Password for the bundled Postgres. `init --compose` generates one. |
| `PULLABEL_PORT` | Where to publish Pullabel's port: `127.0.0.1:8080` by default, this machine only, as with Caddy in front. A bare port such as `8080` opens plain HTTP to the network. |
| `COMPOSE_PROFILES` | `https` also starts Caddy on ports 80 and 443, with a Let's Encrypt certificate for `PUBLIC_URL`'s host name. |
| `PULLABEL_IMAGE` | The image to run, if you build your own. |

## Local mode and team mode

Without `PUBLIC_URL`, Pullabel runs in local mode, for one person on one machine. It listens on `127.0.0.1` only, takes `http://localhost:<port>` as its address, lets in anyone who signs in, and, without `DATABASE_URL`, keeps SQLite under `~/.pullabel`.

Set `PUBLIC_URL` to run it for a team. `ALLOWED_GROUPS` then becomes required, and the server listens on every interface.

`PUBLIC_URL` must be exactly the origin people's browsers show. Pullabel refuses changes (labels, dataset edits) from any other origin, so if it sits behind a proxy at `https://pullabel.example.com`, that's the value. Session cookies get the `Secure` flag when it starts with `https://`. In a container, always set it: in local mode, Pullabel listens on the container's own `127.0.0.1`, which nothing outside the container can reach.

## Examples

GitLab.com, for a team, with an OAuth app:

```sh
FORGE=gitlab
FORGE_URL=https://gitlab.com
FORGE_CLIENT_ID=3f1c…
PUBLIC_URL=https://pullabel.example.com
ALLOWED_GROUPS=acme/engineering,acme/data
ADMINS=jdoe
DATABASE_URL=postgres://pullabel:…@db.internal:5432/pullabel?sslmode=require
```

GitHub.com, with a GitHub App:

```sh
FORGE=github
FORGE_CLIENT_ID=Iv23li…
PUBLIC_URL=https://pullabel.example.com
ALLOWED_GROUPS=acme/backend,acme/platform
```

A single server serving HTTPS itself, with a certificate renewed by certbot:

```sh
FORGE=gitlab
FORGE_URL=https://gitlab.example.com
FORGE_CLIENT_ID=3f1c…
PUBLIC_URL=https://pullabel.example.com
ALLOWED_GROUPS=acme
LISTEN_ADDR=:443
TLS_CERT_FILE=/etc/letsencrypt/live/pullabel.example.com/fullchain.pem
TLS_KEY_FILE=/etc/letsencrypt/live/pullabel.example.com/privkey.pem
```

Codeberg, on your own machine:

```sh
FORGE=forgejo
FORGE_URL=https://codeberg.org
ALLOW_TOKEN_LOGIN=true
```

## When a setting is wrong

Pullabel checks its settings at startup and stops with a message naming the variable, for example `pullabel-annotate: ALLOWED_GROUPS is required` or `pullabel-annotate: PUBLIC_URL must not have a path, got "https://example.com/pullabel"`. Pullabel has to be served from the root of its own host name; it can't live under a path.

It also stops if the database was set up for another forge: see [One database per forge](operations.md#one-database-per-forge).

## Helm values

The chart turns its values into the settings above:

| Value | Setting | Default |
| --- | --- | --- |
| `config.forge` | `FORGE` | `gitlab` |
| `config.forgeUrl` | `FORGE_URL` | required, except on GitHub |
| `config.forgeClientId` | `FORGE_CLIENT_ID` | required unless `config.allowTokenLogin` |
| `config.allowTokenLogin` | `ALLOW_TOKEN_LOGIN` | `false` |
| `config.publicUrl` | `PUBLIC_URL` | required |
| `config.allowedGroups` | `ALLOWED_GROUPS` | required |
| `config.admins` | `ADMINS` | empty |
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
| `resources` | 50m CPU and 64Mi requested, 256Mi limit | |
| `podSecurityContext`, `securityContext` | non-root user 65532, read-only root filesystem, no capabilities | |
| `nodeSelector`, `tolerations`, `affinity`, `imagePullSecrets` | empty | |

The chart refuses to render without a database, without a way to sign in, or with SQLite and more than one replica.
