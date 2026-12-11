# Operating Pullabel

## Database

Pullabel supports SQLite and Postgres. SQLite is built into the binary, so there's nothing to install.

| | SQLite | Postgres |
| --- | --- | --- |
| When | One instance: your machine, a small team on one server | Several replicas, Kubernetes, or a database you already back up |
| Set | Nothing (the default), or `DATABASE_URL=sqlite:///path/pullabel.db` | `DATABASE_URL=postgres://…` |
| Replicas | One only | As many as you like |

Without `DATABASE_URL`, the SQLite file is `pullabel-<forge>.db` in `PULLABEL_DATA`: `~/.pullabel` by default, `/data` in the container image, `/var/lib/pullabel` with the deb and rpm packages. The server logs the path at startup. SQLite runs in WAL mode, so you'll also see `-wal` and `-shm` files next to it.

Pullabel stores datasets, label keys, the MRs in each dataset (project ID, MR number, merge, head and base commits), answers, history and sessions. It never stores MR content or forge tokens, so the database is small.

### One database per forge

Each forge (kind and URL) is a tenant with its own database. On first start, Pullabel records the forge in the database, and from then on it refuses to start against a database that belongs to another one:

```
pullabel-annotate: database: database belongs to another forge (gitlab https://gitlab.com), configuration says github https://github.com; give each forge its own DATABASE_URL
```

To run Pullabel for two forges, run two instances with two databases. The default SQLite file name already includes the forge, so the local default can't mix them up. Changing `FORGE_URL` only in the scheme, letter case or a trailing slash doesn't count as a different forge.

### Backups

On Postgres, use your usual tooling, e.g. `pg_dump`.

On SQLite, either copy the file with the server stopped (take the `-wal` file too, if there is one), or copy it live with the `sqlite3` command-line tool:

```sh
sqlite3 ~/.pullabel/pullabel-gitlab.db ".backup pullabel-backup.db"
```

The export (one JSON Lines file per dataset) holds every label, but not the dataset settings or history, so it doesn't replace a backup.

## Upgrades

Install the new version and restart. Pullabel brings the database schema up to date at startup. On Postgres, the migration takes a lock, so replicas starting together during a rolling update wait for each other instead of colliding.

Migrations only go forward. Back up before upgrading: to return to an older version, restore that backup.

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

The server itself talks to the forge's API only at sign-in, to learn who's signing in and which groups they're in. On GitHub it also relays the device-code sign-in and token renewals, because GitHub doesn't let browsers make those calls. Everything else, MR titles, diffs and comments included, goes straight from the forge to each person's browser, using their own token. So:

- The server needs to reach the forge's API (`FORGE_URL`, or `api.github.com` for GitHub.com).
- Each person's browser needs to reach the forge too. A forge only reachable from the server's network won't work.
- Gitea and Forgejo need CORS on, which gitea.com and Codeberg already have. GitLab and GitHub allow it out of the box.

Pullabel's Content Security Policy only lets the browser connect to Pullabel and to the forge.

## Sessions and access

Signing in creates a session that lasts 12 hours (`SESSION_TTL`), kept in the database: it survives restarts and works across replicas. The database holds only a hash of each session cookie, so a backup or a copy of it can't be used to sign in as anyone. Expired sessions are deleted every hour.

A person's groups, and whether they're an admin, are read when they sign in. A change on the forge, or to `ALLOWED_GROUPS` or `ADMINS`, applies from their next sign-in. Until then, someone removed from a group keeps the access their session started with. To end that at once, remove them on the forge, then sign them out:

```sh
pullabel-annotate sign-out alice                      # deb, rpm, Homebrew
npx pullabel-annotate sign-out alice         # npx
docker compose exec pullabel /pullabel-annotate sign-out alice
kubectl exec deploy/<release>-pullabel-annotate -- /pullabel-annotate sign-out alice
```

`sign-out` reads the same settings as the server (the environment, then `.env`) and works while it runs. Give several usernames, or `--all` to sign everyone out, say after changing `ALLOWED_GROUPS`. Their next sign-in reads their groups again. A shorter `SESSION_TTL` narrows the gap for everyone, at the cost of signing in more often.

Forge tokens stay in the person's browser. The server sees the token once at sign-in and doesn't store or log it.

## Logs

Pullabel logs to standard error: startup (version, listen address, database), one line per request (method, path, status, size and time, without the query string), sign-in failures, dataset deletions (which dataset, by whom) and internal errors. Health checks aren't logged. Lines are `key=value` text by default; `LOG_FORMAT=json` writes one JSON object per line for a log collector. With the deb or rpm, read logs with `journalctl -u pullabel`.

## Troubleshooting

| Symptom | Cause |
| --- | --- |
| `pullabel-annotate: ALLOWED_GROUPS is required` | `PUBLIC_URL` is set, so Pullabel runs for a team and needs to know who may sign in. Set it, or `*`. |
| `FORGE=forgejo signs in with personal access tokens only` | Set `ALLOW_TOKEN_LOGIN=true` and remove `FORGE_CLIENT_ID`. |
| `database belongs to another forge` | The database was set up for another forge or URL. Give this forge its own `DATABASE_URL`. |
| Can't reach the server from another machine or from outside a container | `PUBLIC_URL` isn't set, so Pullabel listens on `127.0.0.1` only. |
| `TLS_CERT_FILE makes Pullabel serve HTTPS, so PUBLIC_URL must be the https:// address` | Set `PUBLIC_URL` to `https://…`, or remove the TLS settings when a proxy handles HTTPS. |
| Caddy doesn't get a certificate | The host name doesn't point at the server yet, or ports 80 and 443 aren't open to the internet. `docker compose logs caddy` says which. |
| Sign-in says the account isn't in a group (or organization or team) allowed to use this Pullabel | The person isn't in `ALLOWED_GROUPS`. On GitHub, also check the GitHub App is installed on their organization. |
| A private repository is missing from the dataset form | On GitHub, the app isn't installed on it. Elsewhere, the person can't read it on the forge. |
| Labeling pages fail to load MRs on Gitea or Forgejo | CORS is off on the forge. |
| Saving fails with "this server only accepts requests from …" | The browser's address isn't exactly `PUBLIC_URL`: another host name, `http` instead of `https`, or a different port. |
