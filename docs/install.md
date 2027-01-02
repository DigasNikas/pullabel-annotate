# Install

Pullabel is one binary that serves both the API and the web app. Every release ships it as:

| Package | Where | Good for |
| --- | --- | --- |
| npm | `npx pullabel-annotate` | Trying it on your machine |
| Homebrew | `brew install digasnikas/tap/pullabel-annotate` | Trying it on macOS or Linux |
| Container image | `ghcr.io/digasnikas/pullabel-annotate` | Docker, Docker Compose, any container platform |
| Helm chart | `oci://ghcr.io/digasnikas/charts/pullabel-annotate` | Kubernetes |
| deb and rpm | [Releases](https://github.com/DigasNikas/pullabel-annotate/releases) | A Linux server with systemd |
| Archives | [Releases](https://github.com/DigasNikas/pullabel-annotate/releases) | Anything else: Linux, macOS and Windows on amd64 and arm64 |

Whichever you pick, the order is the same: say where people will open Pullabel, start it, then connect the GitLab, GitHub, Gitea or Forgejo they sign in with. The recipes below connect GitLab.com through an app you create there; [Set up your forges](forges.md) has the steps for each kind, and [Configuration](configuration.md) has Pullabel's own settings.

## On your own machine

Nothing to set up first. This lets you sign in to GitLab.com by pasting a read-only personal access token, with no app to create:

```sh
npx pullabel-annotate forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --token-login --allowed-groups "*"
npx pullabel-annotate
```

Then open <http://localhost:8080>. With Homebrew, `brew install digasnikas/tap/pullabel-annotate`, and leave out `npx`.

With no `PUBLIC_URL`, Pullabel runs in local mode: it listens on `127.0.0.1:8080`, where nobody else can reach it, and keeps its data in SQLite at `~/.pullabel/pullabel.db`. The npm package downloads only the binary for your platform.

## Docker Compose

```sh
mkdir pullabel-annotate && cd pullabel-annotate
npx pullabel-annotate init --compose
docker compose up -d
docker compose run --rm pullabel forge app --kind gitlab --url https://gitlab.com
```

With Homebrew, the second command is `pullabel-annotate init --compose`. The last one says what to create on GitLab, so that people can sign in. Once you have, connect it with the ID GitLab gave you:

```sh
docker compose run --rm pullabel forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --client-id <application id> --allowed-groups acme
```

`init` asks where people will open Pullabel and writes that to `.env`, with a random password for the bundled Postgres, and a `docker-compose.yml`. It won't overwrite an existing `.env` unless you pass `--force`. It only writes those two files, so it doesn't need Docker. On a machine without Node or Homebrew, run it from the image instead. The image writes into the folder you mount, and `-u` makes the files yours rather than the image's user:

```sh
docker run --rm -it -u "$(id -u):$(id -g)" -v "$PWD:/work" \
  ghcr.io/digasnikas/pullabel-annotate init --compose
```

The generated `docker-compose.yml` needs Docker Compose 2.23.1 or later. It pins the image to the version that wrote it, publishes port 8080 to this machine only (or as `PULLABEL_PORT` in `.env` says), and keeps Postgres data in a named volume.

When `PUBLIC_URL` is an `https://` address, `init` offers to put Caddy in front: it answers on ports 80 and 443, gets a certificate from Let's Encrypt for that name, and Pullabel's own port stays on the machine. That needs the name to point at the server and both ports open to the internet. Say no if you have a proxy already.

To use a Postgres you already run, set `DATABASE_URL` in `.env` (see [which role it needs](operations.md#how-forges-are-kept-apart)) and delete three things from `docker-compose.yml`: the `postgres` service, the `depends_on` that names it, and the `configs` at the end.

Each release also attaches `docker-compose.yml` and `pullabel-annotate.env.example` (save it as `.env`), if you'd rather fill them in by hand.

## Docker

```sh
docker run -d --name pullabel -p 8080:8080 -v pullabel:/data -e PUBLIC_URL=https://pullabel.example.com \
  ghcr.io/digasnikas/pullabel-annotate
docker exec pullabel /pullabel-annotate forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --client-id <application id> --allowed-groups acme
```

With no `DATABASE_URL` the container keeps SQLite in `/data`, so mount a volume there. Always set `PUBLIC_URL` in a container: without it Pullabel listens on `127.0.0.1` inside the container, where nothing outside can reach it.

The image is distroless, runs as user 65532, works with a read-only root filesystem, and is built for `linux/amd64` and `linux/arm64`. It's signed with cosign and comes with an SBOM.

## Kubernetes (Helm)

```sh
kubectl create secret generic pullabel-db \
  --from-literal=DATABASE_URL='postgres://pullabel:…@postgres:5432/pullabel'

helm install pullabel-annotate oci://ghcr.io/digasnikas/charts/pullabel-annotate --wait \
  --set config.publicUrl=https://pullabel.example.com \
  --set database.existingSecret=pullabel-db \
  --set ingress.enabled=true --set ingress.host=pullabel.example.com

kubectl exec deploy/pullabel-annotate -- /pullabel-annotate forge add gitlab --name GitLab --kind gitlab \
  --url https://gitlab.com --client-id <application id> --allowed-groups acme
```

The chart runs two replicas by default, with liveness (`/healthz`) and readiness (`/readyz`) probes and a locked-down security context. The deployment is named after the release; the notes `helm install` prints have the exact command. It needs Postgres: it refuses to render a `sqlite://` URL with more than one replica, and with one replica SQLite lives in an `emptyDir` that's lost with the pod, forges included. Connect as an ordinary role: [How forges are kept apart](operations.md#how-forges-are-kept-apart) says why, and how to make one. [Configuration](configuration.md#helm-values) lists every value.

## Linux server (deb or rpm)

Download the package for your architecture from the [releases](https://github.com/DigasNikas/pullabel-annotate/releases), and install it with `sudo apt install ./pullabel-annotate_<version>_linux_amd64.deb` or `sudo dnf install ./pullabel-annotate_<version>_linux_amd64.rpm`. Open its settings and set `PUBLIC_URL`:

```sh
sudoedit /etc/pullabel-annotate/pullabel-annotate.env
```

Then start it, and connect your forge:

```sh
sudo systemctl enable --now pullabel-annotate
cd /etc/pullabel-annotate
sudo pullabel-annotate forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --client-id <application id> --allowed-groups acme
```

The package installs `/usr/bin/pullabel-annotate` and a systemd service that reads `/etc/pullabel-annotate/pullabel-annotate.env` (kept on upgrade) and runs as a dynamic, unprivileged user. Without `DATABASE_URL`, SQLite lives in `/var/lib/pullabel-annotate`. Logs go to the journal: `journalctl -u pullabel-annotate`.

Run Pullabel's commands in `/etc/pullabel-annotate`, as root. They read `.env` in the directory they're run in, and the one there is a link to the service's settings, so they use the service's database.

For a team, serve it over HTTPS: either with your own certificate (`TLS_CERT_FILE` and `TLS_KEY_FILE`) or behind a proxy. See [HTTPS](operations.md#https).

## Plain binaries

Each release has `tar.gz` archives for Linux and macOS and `zip` archives for Windows, on amd64 and arm64, with a `checksums.txt`. Unpack, put `pullabel-annotate` on your `PATH`, and go on as [on your own machine](#on-your-own-machine), without `npx`. To run it for a team, `pullabel-annotate init` first: it asks for the address and writes the `.env` that Pullabel and its commands read in that directory.

On macOS, a binary downloaded with a browser is quarantined by Gatekeeper; `xattr -d com.apple.quarantine pullabel-annotate` clears it. The Homebrew cask does this for you.

## Checking what you downloaded

Release files, the image and the Helm chart are signed by the release workflow with Sigstore (keyless: no key to fetch, the signature names the workflow that made it). With [cosign](https://docs.sigstore.dev/cosign/system_config/installation/), for release files, where `checksums.txt` is signed and lists every file:

```sh
id='^https://github.com/DigasNikas/pullabel-annotate/'
issuer=https://token.actions.githubusercontent.com
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp "$id" --certificate-oidc-issuer "$issuer" checksums.txt
sha256sum --ignore-missing -c checksums.txt
```

For the image and the chart, with the same `id` and `issuer`:

```sh
cosign verify --certificate-identity-regexp "$id" --certificate-oidc-issuer "$issuer" \
  ghcr.io/digasnikas/pullabel-annotate:<version>
cosign verify --certificate-identity-regexp "$id" --certificate-oidc-issuer "$issuer" \
  ghcr.io/digasnikas/charts/pullabel-annotate:<version>
```

GitHub also keeps build provenance for each release file: `gh attestation verify <file> --repo DigasNikas/pullabel-annotate`. The deb and rpm packages aren't signed with a package key, so check them through `checksums.txt`.

## Commands

They work on the database the server uses, whether it's running or not, and need the same settings. How to run them depends on how you installed Pullabel:

| Installed with | Run |
| --- | --- |
| npm | `npx pullabel-annotate …` |
| Homebrew, a plain binary | `pullabel-annotate …`, in the directory with the `.env`, if there's one |
| Docker Compose | `docker compose run --rm pullabel …`, in the directory with `docker-compose.yml` |
| Docker | `docker exec pullabel /pullabel-annotate …`, with the container's name |
| Helm | `kubectl exec deploy/pullabel-annotate -- /pullabel-annotate …`, with the release's name and namespace |
| deb, rpm | `sudo pullabel-annotate …`, in `/etc/pullabel-annotate` |

`forge remove`, and `forge edit` with a new slug, ask before they go on. With `docker exec` and `kubectl exec`, add `-it` to answer, or `--yes` to the command.

```
pullabel-annotate         start the server (reads settings from the
                          environment, then from .env in this directory)
pullabel-annotate init [--public-url URL] [--compose] [--caddy y|n]
                       [--force] [--no-input]
                          ask where people will open Pullabel and write
                          .env; with --compose, also a docker-compose.yml
                          with Postgres. What's given isn't asked, and with
                          --no-input nothing is
pullabel-annotate admin   print a link to the admin page, where forges are
                          added and changed in the browser. It works once,
                          within 10 minutes
pullabel-annotate forge app --kind K [--url U]
                          say how to create the app people sign in with, on
                          their forge. K is gitlab, github, gitea or forgejo
pullabel-annotate forge add <slug> --name N --kind K [--url U]
                       [--client-id ID] [--token-login]
                       --allowed-groups G [--admins A]
                          let people sign in with a forge, at /<slug>. G is
                          who may: groups, or "*" for anyone with an account.
                          A is who sees and manages every dataset there.
                          Both are lists with commas
pullabel-annotate forge list
                          show the forges and their settings
pullabel-annotate forge edit <slug> [--slug S] [--name N] [--client-id ID]
                       [--token-login=true|false] [--allowed-groups G]
                       [--admins A] [--yes]
                          change what's given and leave the rest. A new slug
                          is asked first: old links stop working
pullabel-annotate forge remove <slug> [--yes]
                          delete a forge with its datasets, answers and
                          sessions, after asking for the slug
pullabel-annotate forge test <slug>
                          say whether the forge answers and knows the app
pullabel-annotate sign-out [--forge <slug>] <username>... | --all
                          end those users' sessions (or everyone's), so
                          they sign in again and their groups are reread.
                          --all alone ends the admin page's too
pullabel-annotate check
                          say whether the settings, the database and every
                          forge will work (changes nothing; exits 1 on a
                          problem)
pullabel-annotate healthcheck
                          exit 0 if the server running here is up
pullabel-annotate version print the version

admin, the forge commands, sign-out and check print data with --json, or
{"error": "..."} if they fail.
```
