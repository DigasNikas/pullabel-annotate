# Operating Pullabel

## Database

Pullabel supports SQLite and Postgres. SQLite is built into the binary, so there's nothing to install.

| | SQLite | Postgres |
| --- | --- | --- |
| When | One instance: your machine, a small team on one server | Several replicas, Kubernetes, or a database you already back up |
| Set | Nothing (the default), or `DATABASE_URL=sqlite:///path/pullabel.db` | `DATABASE_URL=postgres://…` |
| Replicas | One only | As many as you like |

Without `DATABASE_URL`, the SQLite file is `pullabel.db` in `PULLABEL_DATA`: `~/.pullabel` by default, `/data` in the container image, `/var/lib/pullabel-annotate` with the deb and rpm packages. The server logs the path at startup. SQLite runs in WAL mode, so you'll also see `-wal` and `-shm` files next to it.

Pullabel stores the forges people sign in with, and for each its datasets, label keys, the MRs in each dataset (project ID, MR number, merge, head and base commits), answers, history and sessions. It never stores MR content or forge tokens, so the database is small.

### How forges are kept apart

All [forges](forges.md) share one database, and every row says which forge it belongs to. Two things keep them apart.

Pullabel's own queries work on one forge's rows at a time. A label can't point at another forge's dataset either: the database refuses it.

On Postgres, row-level security backs that up. Should one of Pullabel's queries forget to say which forge it's for, Postgres gives it no rows. That doesn't apply to superusers or to roles with `BYPASSRLS`, so give Pullabel an ordinary role that owns its database:

```sql
CREATE ROLE pullabel LOGIN PASSWORD '…';
CREATE DATABASE pullabel OWNER pullabel;
```

The Compose setup does this for you. With a role that skips row-level security Pullabel still works, with a warning in the log at startup, and from `pullabel-annotate check` when there's more than one forge. SQLite has no row-level security, so there it's Pullabel's own queries alone.

### Backups

The export (one JSON Lines file per dataset) holds every label, but not the forges, the dataset settings or the history, so it doesn't replace a backup.

On SQLite, either copy the file with the server stopped (take the `-wal` file too, if there is one), or copy it live with the `sqlite3` command-line tool:

```sh
sqlite3 ~/.pullabel/pullabel.db ".backup pullabel-backup.db"
```

On Postgres, snapshots and other backups of the whole server work as for any database. `pg_dump` has to run as a superuser, or as a role with `BYPASSRLS` that may read every table (`GRANT pg_read_all_data TO …`):

```sh
pg_dump -U postgres -Fc pullabel > pullabel.dump
```

As Pullabel's own role it stops with `query would be affected by row-level security policy`. Don't add `--enable-row-security` to get past that: the dump then succeeds and has no datasets in it.

To restore, give `pg_restore` an empty database that belongs to Pullabel's role, before Pullabel starts on it:

```sh
createdb -U postgres -O pullabel pullabel
pg_restore -U postgres -d pullabel --single-transaction < pullabel.dump
```

With the Compose setup, the dump is:

```sh
docker compose exec -T postgres pg_dump -U postgres -Fc pullabel > pullabel.dump
```

And this goes back to it. It deletes what's in the database now:

```sh
docker compose stop pullabel
docker compose exec -T postgres dropdb -U postgres pullabel
docker compose exec -T postgres createdb -U postgres -O pullabel pullabel
docker compose exec -T postgres pg_restore -U postgres -d pullabel --single-transaction < pullabel.dump
docker compose start pullabel
```

## Upgrades

Install the new version and restart. Pullabel brings the database schema up to date at startup. On Postgres, the migration takes a lock, so replicas starting together during a rolling update wait for each other instead of colliding.

Migrations only go forward. Back up before upgrading: to return to an older version, restore that backup.

0.7 is different: it can't read a database from 0.6 or earlier, and nothing converts one. Export your datasets with the version you have, then start 0.7 with an empty database and [add your forge](forges.md). Without `DATABASE_URL`, that's a new file, `pullabel.db`. The old one stays beside it, named after the forge: `pullabel-gitlab.db`, for example.

With Docker Compose, the old database is in a volume. `docker compose down -v` deletes it, and Caddy's certificate, which Caddy gets again. Once you have the exports, in the directory of the install:

```sh
docker compose down -v
npx pullabel-annotate init --compose --force
docker compose up -d
```

`init --force` writes a new `.env` and `docker-compose.yml`. Keep a copy of the old ones if you changed anything in them.

## Health checks and shutdown

| Endpoint | Answers |
| --- | --- |
| `GET /healthz` | `200 ok` while the process is up. Use it for liveness. |
| `GET /readyz` | `200 ok` when the database answers, `503` otherwise, and `503` once shutdown has begun. Use it for readiness. |

On `SIGTERM` or `SIGINT`, Pullabel fails `/readyz` first, waits 5 seconds so load balancers stop sending traffic, then finishes in-flight requests for up to 20 seconds and exits. Rolling updates don't drop requests.

## HTTPS

On your own machine, plain `http://localhost` is fine. For a team, serve Pullabel over HTTPS: sign-in tokens and session cookies cross the network, forges expect an `https://` redirect URI, and session cookies only get the `Secure` flag when `PUBLIC_URL` starts with `https://`. There are three ways.

| | Use it when |
| --- | --- |
| A proxy or load balancer you already run | Kubernetes (an Ingress), a cloud load balancer, an existing nginx or Caddy |
| Caddy in the Compose setup | Docker Compose on a server reachable from the internet |
| Pullabel's own HTTPS | You have a certificate (your company's CA, a wildcard, certbot) and no proxy |

Whichever you pick, `PUBLIC_URL` is the `https://` address people open, at the root of its own host name: Pullabel can't live under a path.

### Behind a proxy

The proxy terminates TLS and forwards plain HTTP to Pullabel. Pass the `Origin` header through unchanged, which proxies do by default: Pullabel refuses changes whose `Origin` isn't `PUBLIC_URL`. Nothing else is needed: no sticky sessions (sessions live in the database), no WebSockets, no special headers.

With Caddy:

```
pullabel.example.com {
	reverse_proxy localhost:8080
}
```

With nginx:

```nginx
server {
    listen 443 ssl;
    server_name pullabel.example.com;
    # ssl_certificate …
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
    }
}
```

With the Helm chart, set `ingress.enabled`, `ingress.host` and `ingress.tls`.

### Caddy in the Compose setup

`pullabel-annotate init --compose` offers this when `PUBLIC_URL` is `https://` with a real host name. It sets two lines in `.env`:

```sh
COMPOSE_PROFILES=https          # also start the caddy service
PULLABEL_PORT=127.0.0.1:8080    # Pullabel's plain HTTP on this machine only
```

Caddy answers on ports 80 and 443 and gets a certificate from Let's Encrypt for `PUBLIC_URL`'s host name, and renews it. The name has to point at the server, and both ports have to be open to the internet. Certificates are kept in the `caddy-data` volume.

### Pullabel's own HTTPS

Set `TLS_CERT_FILE` and `TLS_KEY_FILE` to a certificate (with its chain) and key in PEM, and usually `LISTEN_ADDR=:443`. Pullabel then serves only HTTPS, with TLS 1.2 or later.

It reads the files again when they change, so a renewal that overwrites them takes effect at the next connection, without a restart. If the new files don't load (say, the certificate is written but not the key yet), it keeps serving the previous certificate and logs why.

The deb and rpm service runs as a dynamic user that can't read `/etc/letsencrypt` or bind to port 443 on its own. The unit already allows binding to low ports. Hand it the files with systemd credentials, in a drop-in (`sudo systemctl edit pullabel-annotate`):

```ini
[Service]
LoadCredential=cert.pem:/etc/letsencrypt/live/pullabel.example.com/fullchain.pem
LoadCredential=key.pem:/etc/letsencrypt/live/pullabel.example.com/privkey.pem
Environment=LISTEN_ADDR=:443 TLS_CERT_FILE=%d/cert.pem TLS_KEY_FILE=%d/key.pem
```

systemd copies credentials when the service starts, so with this setup restart it after a renewal, e.g. with certbot's `--deploy-hook "systemctl restart pullabel-annotate"`.

## Network access

The server itself talks to a forge's API at sign-in, to learn who's signing in and which groups they're in, and when a [server admin](#the-admin-page) presses **Test connection**, to see whether it answers and knows the app. On GitHub it also relays the device-code sign-in and token renewals, because GitHub doesn't let browsers make those calls. Everything else, MR titles, diffs and comments included, goes straight from the forge to each person's browser, using their own token. So:

- The server needs to reach each forge's API (at the forge's address, or `api.github.com` for GitHub.com). **Test connection** on the admin page tries it from the server, and `pullabel-annotate forge test <slug>` from where you run it. Both say so when what answers there isn't that kind of forge.
- Each person's browser needs to reach their forge too. A forge only reachable from the server's network won't work.
- Gitea and Forgejo need CORS on, which gitea.com and Codeberg already have. GitLab and GitHub allow it out of the box.

Pullabel's Content Security Policy only lets the browser connect to Pullabel and to the forge the page is for.

## Sessions and access

Signing in creates a session that lasts 12 hours (`SESSION_TTL`), kept in the database: it survives restarts and works across replicas. It's for one forge: someone who uses two signs in to each. The database holds only a hash of each session cookie, so a backup or a copy of it can't be used to sign in as anyone. Expired sessions are deleted every hour.

A person's groups, and whether they're an admin, are read when they sign in. A change on the forge, or to the forge's allowed groups or admins in Pullabel, applies from their next sign-in. Until then, someone removed from a group keeps the access their session started with. To end that at once, remove them on the forge, then sign them out:

```sh
pullabel-annotate sign-out --forge acme alice
```

Give several usernames, or `--all` to sign everyone out, say after changing the allowed groups. Without `--forge` it's on every forge, and the same username on two of them may be two people. `sign-out` works while the server runs ([how to run it](install.md#commands)). Their next sign-in reads their groups again. A shorter `SESSION_TTL` narrows the gap for everyone, at the cost of signing in more often.

Forge tokens stay in the person's browser. The server sees the token once at sign-in and doesn't store or log it.

### The admin page

`/admin` is where [forges](forges.md) are added, changed and removed. Nobody has an account or a password for it. This prints a link that opens it ([how to run it](install.md#commands)):

```sh
pullabel-annotate admin
```

The link works once, within 10 minutes, and signs that browser in for 8 hours, whatever `SESSION_TTL` says. Making one takes being able to run Pullabel's commands on the server. Without a sign-in, `/admin` shows that command to anyone who can open Pullabel, and nothing more: it's of no use without access to the server.

The link carries its secret after the `#`, which browsers don't send, so it's in no access log or proxy log. The database has only a hash of it. On your own machine, a server with no forge prints a link when it starts. A server for a team, one with a `PUBLIC_URL`, never logs a link, only the command.

**Sign out** on the page ends the sign-in. `pullabel-annotate sign-out --all` ends all of them, and every link nobody has opened yet, besides signing everyone out of every forge.

## Logs

Pullabel logs to standard error: startup (version, listen address, database), one line per request (method, path, status, size and time, without the query string), sign-in failures, dataset deletions (which dataset, by whom), sign-ins to the admin page, every change made to a forge there, and internal errors. Health checks aren't logged. Lines are `key=value` text by default; `LOG_FORMAT=json` writes one JSON object per line for a log collector. With the deb or rpm, read logs with `journalctl -u pullabel-annotate`.

## Troubleshooting

| Symptom | Cause |
| --- | --- |
| `/` leads to the admin page, though a forge was added | `/` does that while there's no forge. After `forge add`, a running server takes up to 10 seconds to see it. If it still doesn't, the command used another database: `pullabel-annotate check`, run the same way, says which. |
| The admin page says the link has been used, or is more than 10 minutes old | Make another with `pullabel-annotate admin`. If it was sent to you, something that checks links on the way may have opened it: run the command yourself, or have it pasted as text. |
| The admin page says the link has been used, and it's new | The command used another database than the server: `pullabel-annotate check`, run the same way, says which. |
| `the database is from Pullabel 0.6 or earlier` | This version can't read it: see [Upgrades](#upgrades). |
| `the database is from a newer version of Pullabel` | Run that version, or start with an empty database. |
| `the database role is a superuser or has BYPASSRLS` | Pullabel works, without Postgres's check that forges are kept apart. Connect as an [ordinary role](#how-forges-are-kept-apart). |
| `pg_dump` stops with `query would be affected by row-level security policy` | Dump as a superuser: see [Backups](#backups). |
| Can't reach the server from another machine or from outside a container | `PUBLIC_URL` isn't set, so Pullabel listens on `127.0.0.1` only. |
| `TLS_CERT_FILE makes Pullabel serve HTTPS, so PUBLIC_URL must be the https:// address` | Set `PUBLIC_URL` to `https://…`, or remove the TLS settings when a proxy handles HTTPS. |
| Caddy doesn't get a certificate | The host name doesn't point at the server yet, or ports 80 and 443 aren't open to the internet. `docker compose logs caddy` says which. |
| Sign-in says the account isn't in a group (or organization or team) allowed to use this Pullabel | The person isn't in the forge's `--allowed-groups`: `pullabel-annotate forge list` shows them. On GitHub, also check the GitHub App is installed on their organization. |
| A private repository is missing from the dataset form | On GitHub, the app isn't installed on it. Elsewhere, the person can't read it on the forge. |
| Labeling pages fail to load MRs on Gitea or Forgejo | CORS is off on the forge. |
| Saving, or opening the admin page, fails with "this server only accepts requests from …" | The browser's address isn't exactly `PUBLIC_URL`: another host name, `http` instead of `https`, or a different port. Open Pullabel at the address in the message. This doesn't use up a link to the admin page. |
