# Setting Pullabel Annotate up as an agent

You're an AI agent asked to install and configure Pullabel Annotate for someone. This is the short path. Every command here also works by hand; [Install](install.md) and [Configuration](configuration.md) have the details.

The person does one step themselves: creating the sign-in app on their forge, in their own browser. You tell them exactly what to enter (step 3) and wait for the client ID. Don't try to do it for them.

## 1. Ask the person

Ask these before running anything. Each answer is a flag of `pullabel-annotate init`.

| Question | Flag | Notes |
| --- | --- | --- |
| Which forge: GitLab, GitHub, Gitea or Forgejo? | `--forge` | |
| Its address, if not GitLab.com, GitHub.com, gitea.com or Codeberg | `--forge-url` | e.g. `https://gitlab.acme.com` |
| Just for them on this machine, or for a team? If a team, the address people will open | `--public-url` | Leave out for this machine only. For a team, `https://` with no path. |
| Who may sign in: groups (GitLab) or `org` and `org/team` (GitHub, Gitea, Forgejo), or `*` for anyone on the forge | `--allowed-groups` | Required for a team |
| Who are the admins (see and manage every dataset)? | `--admins` | `id:<forge user ID>` is safer than a username |
| Where it runs: npx, Docker Compose, Helm, a Linux package, or a binary | | Picks the recipe below |

## 2. Install

Pick one. Each gives you the `pullabel-annotate` command (with npx, run it as `npx pullabel-annotate`; with Docker, as shown).

| Route | Install | Good for |
| --- | --- | --- |
| npx | nothing: `npx pullabel-annotate …` | One person, on their machine |
| Homebrew | `brew install digasnikas/tap/pullabel-annotate` | macOS or Linux, one person |
| Docker Compose | `npx pullabel-annotate init --compose …`, or the image (below) | A team on one server |
| Helm | `helm install pullabel-annotate oci://ghcr.io/digasnikas/charts/pullabel-annotate` | Kubernetes |
| deb / rpm | from the [latest release](https://github.com/DigasNikas/pullabel-annotate/releases/latest) | A Linux server with systemd |

Without Node, the image runs every command: `docker run --rm -it -u "$(id -u):$(id -g)" -v "$PWD:/work" ghcr.io/digasnikas/pullabel-annotate <command>`.

## 3. The forge app (the person's step)

Print what they must enter:

```sh
pullabel-annotate forge-app --forge gitlab --forge-url https://gitlab.acme.com --public-url https://pullabel.acme.com
```

It names the page to open and every field (redirect address, scopes or GitHub App permissions, device flow). Pass it on to the person as it is, and ask for the client ID it ends with. `--json` gives the same as data if you'd rather phrase it yourself.

On Forgejo there's no app: it says so, and people sign in with read-only personal access tokens.

If the person would rather not create an app, people can sign in with read-only personal access tokens instead: leave out `--client-id` and add `--token-login`.

## 4. Write the settings

In the directory Pullabel will run from (for Compose, the directory with `docker-compose.yml`):

```sh
pullabel-annotate init --no-input \
  --forge gitlab --forge-url https://gitlab.acme.com \
  --public-url https://pullabel.acme.com \
  --client-id <the ID the person gave you> \
  --allowed-groups acme/eng --admins id:1234
```

Add `--compose` for Docker Compose: it also writes `docker-compose.yml` with its own Postgres. With an `https://` address, add `--caddy y` to put Caddy in front with a Let's Encrypt certificate (the name must point at the server, ports 80 and 443 open), or `--caddy n` if there's another proxy.

`--no-input` never asks anything. If an answer is missing, `init` stops, names every flag it still needs, and writes nothing. It also refuses to replace an existing `.env`; add `--force` only if the person agreed.

For Helm and the Linux packages, `init` writes the values to a `.env` you then carry over: Helm takes them as `config.*` values ([Configuration](configuration.md#helm-values)), and the packages read `/etc/pullabel-annotate/pullabel-annotate.env`.

## 5. Check before anyone signs in

```sh
pullabel-annotate check          # or --json
```

It reads the settings the way the server will and reports one line each: settings, database, forge, app, plus warnings. It changes nothing and exits 1 if something will fail. Fix what it names and run it again.

Run it where the server will run, so it sees the same settings and database:

| Route | Check |
| --- | --- |
| npx, Homebrew, binary, deb / rpm | `pullabel-annotate check` in the directory with `.env` (packages: `sudo sh -c 'set -a; . /etc/pullabel-annotate/pullabel-annotate.env; pullabel-annotate check'`) |
| Docker Compose | `docker compose up -d postgres && docker compose run --rm pullabel check` |
| Helm | after installing: `kubectl exec deploy/pullabel-annotate -- /pullabel-annotate check` (the deployment is named after the release) |

When it passes, start Pullabel:

| Route | Start |
| --- | --- |
| npx, Homebrew, binary | `pullabel-annotate` in the same directory |
| Docker Compose | `docker compose up -d` |
| deb / rpm | `sudo systemctl enable --now pullabel-annotate` |
| Helm | `helm upgrade --install …` with the values |

Then `curl -fsS <address>/readyz` answers `ok` when it's ready, and the person can open the address and sign in.

## Don't

- Create the forge app, or sign in, for the person in a browser.
- Put a client secret anywhere: no forge app here has one.
- Put real tokens in `.env`: Pullabel never needs one.
