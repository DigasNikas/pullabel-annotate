# Setting Pullabel Annotate up with an agent

## Intent

People will mostly install and configure Pullabel Annotate through an AI agent, not by hand. Setup is already simple, but an agent today has to read prose written for people, script answers into `pullabel init`'s questions, and learn about mistakes from a failed sign-in. The goal is a setup an agent can do quickly and exactly, with the one step it can't do (creating the forge app in a browser) handed to the person in words they can follow. The same commands make setup by hand quicker too.

The command is also renamed to `pullabel-annotate`, so `pullabel` is free for an umbrella project later.

## Goals

- An agent finds a guide written for it, and follows a short, exact recipe per install route: npx, Docker Compose, Helm, deb/rpm, plain binary.
- `pullabel-annotate init` runs without questions when given flags, and fails naming any answer that's missing.
- `pullabel-annotate forge-app` prints what the person must enter on their forge to create the app, so the agent can relay it word for word and wait for the client ID.
- `pullabel-annotate check` says whether a finished setup will work, before anyone signs in, readable by people and agents.
- The command, packages and service are called `pullabel-annotate` everywhere.

## Non-goals

- Using the app through agents (datasets, labels, export). This is about installing and configuring it.
- Driving a browser. The person creates the forge app themselves; nobody's agent needs browser access.
- Creating forge apps through forge APIs.
- An MCP server or agent-specific plugin.

## Anti-goals

- A guide that drifts from the commands: the guide shows the commands, and the commands carry the detail (what to enter on each forge), so there's one source.
- `check` changing anything: it reads and reports, and never migrates a database or writes files.

## Approaches

1. Guides only: an agent recipe per route and pointers to it. Quickest, but agents still script `init`'s prompts and find mistakes late.
2. **Guides plus agent-friendly commands** (picked): the guides, plus flags for `init`, `forge-app` and `check`. Agents run three commands instead of interpreting prose, and people setting up by hand benefit too.
3. An agent-specific plugin (MCP server, skill). Deepest, but only for agents that support it, and duplicates 1 and 2.

## Decided

- **Clean break on the name.** The next release has no `pullabel` command, package, cask or service; no alias, no transition. Nobody depends on it yet.
  - Command and binary: `pullabel-annotate` (Go module path `cmd/pullabel-annotate`).
  - Homebrew cask, deb and rpm package: `pullabel-annotate`. The old `pullabel` cask is removed from the tap.
  - systemd: `pullabel-annotate.service`, settings in `/etc/pullabel-annotate/pullabel-annotate.env`, data in `/var/lib/pullabel-annotate`.
  - Container image entrypoint and HEALTHCHECK: `/pullabel-annotate`.
  - npm: the wrapper installs only `pullabel-annotate` (it installs both names today).
  - Unchanged: `PULLABEL_*` environment variables, the image, chart and npm package names (already `pullabel-annotate`), and internal identifiers such as browser storage keys and the database file name.
- **The forge step is the person's.** The agent asks the person to create the app with the exact values `forge-app` prints, then continues with the client ID they paste back. Forgejo needs no app (token sign-in).
- **Where agents find the guide:** `docs/agents.md`, pointed to from an `AGENTS.md` at the repository root, the README, the npm package README, `pullabel-annotate --help`, and an `llms.txt` on the website.

## The commands

### `init` with flags

Every question gets a flag: `--forge`, `--forge-url`, `--public-url`, `--client-id`, `--token-login`, `--allowed-groups`, `--admins`, `--caddy` (with `--compose`), plus the existing `--compose` and `--force`. A flag answers its question; questions without a flag are still asked. With `--no-input`, nothing is asked: defaults fill what has one, and anything required without a default stops `init` with one message naming every missing flag. The same validation applies to flags as to typed answers.

### `forge-app`

Prints, for the forge being set up, where to go (the forge's own page for a new app) and exactly what to enter: name, redirect address (`<PUBLIC_URL>/callback`), whether it's confidential, and the scopes or GitHub App permissions and device flow. Reads the forge and public URL from flags or from `.env`, like `init` writes them. `--json` gives the same as data. On Forgejo it says no app is needed and to enable token sign-in.

### `check`

Reads settings the way the server does (environment, then `.env`) and reports one line per check, ok, warning or failure, and exits non-zero on any failure. `--json` gives the same as data. Checks:

- the settings load (the server's own validation);
- the database answers, with a read-only connection;
- the forge answers at its API address;
- an OAuth app exists for the client ID, where the forge can tell without signing in, and otherwise says it couldn't be checked;
- the warnings the server would log (plain HTTP across the network, admins by username).

## Builder's calls (proposed)

- `check` doesn't call the running server; whether Pullabel is up is the health check's job.
- How each forge's client ID is checked without a token (for example an authorize request that the forge rejects for an unknown client) is the builder's to find; where no reliable signal exists, `check` reports "not checked" rather than guessing.
- The guide's recipes are tested by running each command they show in CI where practical (`init --no-input`, `forge-app`, `check` against a local database).
- Release notes for the release that ships this say the command, packages and service were renamed, with the old and new names.
