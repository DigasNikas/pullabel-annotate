# Setting Pullabel Annotate up as an agent

You're an AI agent asked to install and configure Pullabel Annotate for someone. This is the short path. Every command here also works by hand; [Install](install.md), [Set up your forges](forges.md) and [Configuration](configuration.md) have the details.

The person does one step themselves: creating the sign-in app on their forge, in their own browser. You tell them exactly what to enter (step 3) and wait for the client ID. Don't try to do it for them.

## 1. Ask the person

Ask these before running anything. Each answer is an option of a command below.

| Question | Option | Notes |
| --- | --- | --- |
| Just for them on this machine, or for a team? If a team, the address people will open | `init --public-url` | Leave out for this machine only. For a team, `https://` with no path. |
| Where it runs: npx, Docker Compose, Helm, a Linux package, or a binary | | Picks the recipe below |
| Which forge people sign in with: GitLab, GitHub, Gitea or Forgejo? | `forge add --kind` | If it's several, do steps 3 and 4 for each |
| Its address | `forge add --url` | e.g. `https://gitlab.acme.com`. Leave out for GitHub.com |
| Who may sign in: groups (GitLab) or `org` and `org/team` (GitHub, Gitea, Forgejo), or `*` for anyone on the forge | `forge add --allowed-groups` | Required. In a shell, quote the star: `"*"` |
| Who are the admins (see and manage every dataset on that forge)? | `forge add --admins` | `id:<forge user ID>` is safer than a username |

## 2. Install and start

Pick one. The last column is how to run Pullabel's commands there: in the steps after this, use it in place of `pullabel-annotate`.

| Route | Install and start | Its commands |
| --- | --- | --- |
| npx: one person, on their machine | `npx pullabel-annotate`, left running | `npx pullabel-annotate` |
| Homebrew: the same | `brew install digasnikas/tap/pullabel-annotate`, then `pullabel-annotate`, left running | `pullabel-annotate` |
| Docker Compose: a team on one server | `npx pullabel-annotate init --no-input --compose --public-url <address>`, then `docker compose up -d` | `docker compose run --rm pullabel`, in the same directory |
| Helm: Kubernetes | `helm install pullabel-annotate oci://ghcr.io/digasnikas/charts/pullabel-annotate --wait --set config.publicUrl=<address> --set database.existingSecret=<secret>` | `kubectl exec deploy/pullabel-annotate -- /pullabel-annotate` |
| deb or rpm: a Linux server with systemd | the package from the [latest release](https://github.com/DigasNikas/pullabel-annotate/releases/latest), then set `PUBLIC_URL` in `/etc/pullabel-annotate/pullabel-annotate.env` and `sudo systemctl enable --now pullabel-annotate` | `sudo pullabel-annotate`, in `/etc/pullabel-annotate` |
| A binary | `pullabel-annotate init --no-input --public-url <address>`, then `pullabel-annotate` in the same directory, left running | `pullabel-annotate`, in the same directory |

`<address>/readyz` answers `ok` when it's ready.

The person can do steps 3 and 4 in their browser instead, on the admin page, if they'd rather. Run `pullabel-annotate admin` and give them the link it prints. It works once, within 10 minutes, so don't open it yourself. Go on with step 5 when they say the forge is there.

`init` writes a `.env` in the directory it's run in, and with `--compose` a `docker-compose.yml` with its own Postgres. `--no-input` never asks anything. With `--compose` and an `https://` address, say whether Caddy should run in front, with a Let's Encrypt certificate: `--caddy y` (the name must point at the server, with ports 80 and 443 open), or `--caddy n` if there's another proxy. `init` refuses to replace an existing `.env`; add `--force` only if the person agreed.

Without Node, the image runs `init` too: `docker run --rm -u "$(id -u):$(id -g)" -v "$PWD:/work" ghcr.io/digasnikas/pullabel-annotate init …`.

With Helm, or a Postgres of your own, connect as an ordinary role, not as a superuser: [why, and how to make one](operations.md#how-forges-are-kept-apart).

## 3. The forge app (the person's step)

Print what they must enter:

```sh
pullabel-annotate forge app --kind gitlab --url https://gitlab.acme.com
```

It names the page to open and every field (redirect address, scopes or GitHub App permissions, device flow). Pass it on to the person as it is, and ask for the client ID it ends with. `--json` gives the same as data if you'd rather phrase it yourself.

On Forgejo there's no app: it says so, and people sign in with read-only personal access tokens.

If the person would rather not create an app, people can sign in with read-only personal access tokens on any forge: in the next step, leave out `--client-id` and add `--token-login`.

## 4. Add the forge

```sh
pullabel-annotate forge add acme --name "Acme GitLab" \
  --kind gitlab --url https://gitlab.acme.com \
  --client-id <the ID the person gave you> \
  --allowed-groups acme/eng --admins id:1234
```

`acme` is the first part of the forge's address: people open `https://pullabel.acme.com/acme/`. Agree on it with the person, because changing it later breaks their links. If an option is missing or wrong, `forge add` says which and adds nothing. A running server has the forge within 10 seconds.

To correct something, `forge edit acme` with the options to change. `forge remove acme` deletes its datasets and answers for good, so only when the person asks for that.

## 5. Check before anyone signs in

```sh
pullabel-annotate check
```

It reads the settings the way the server does and reports one line each: settings, database, and for every forge whether it answers and knows the app, plus warnings. It changes nothing and exits 1 if something will fail. Fix what it names and run it again.

When it passes, the person can open the address and sign in.

Every command in these steps except `init` takes `--json`. For `check` and `forge test` that's `{"ok": true, "checks": [{"name": "…", "status": "ok", "detail": "…"}]}`, with a status of `ok`, `warn`, `skip` or `fail`. A command that couldn't do what you asked prints `{"error": "…"}` and exits 1.

## Don't

- Create the forge app, or sign in, for the person in a browser.
- Open the link to the admin page: it's the person's, and works only once.
- Put a client secret anywhere: no forge app here has one.
- Put a real token in `.env` or in a command: Pullabel never needs one.
