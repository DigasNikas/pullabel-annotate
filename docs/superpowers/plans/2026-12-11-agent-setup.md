# Setting up with an agent: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rename the command to `pullabel-annotate`, give `init` flags and `--no-input`, add `forge-app` and `check`, and write a guide for agents.

**Architecture:** One Go command (`cmd/pullabel-annotate`) with subcommands. The forge-app instructions live in one function used by both `init` and `forge-app`. `check` reuses `config.Load` and the forge clients' base URLs, with a read-only database ping.

**Tech Stack:** Go, goreleaser/nfpm, Docker, systemd, npm wrapper, Markdown docs.

**Spec:** `docs/superpowers/specs/2026-12-11-agent-setup-design.md`

## Global Constraints

- Clean break: no `pullabel` command, package, cask, service or alias remains.
- `PULLABEL_*` variables, image/chart/npm package names and internal identifiers (storage keys, database file name) are unchanged.
- `check` never writes: no migrations, no files.
- Tests first; commits carry no AI attribution.

## Review Focus

- `init --no-input` with nothing given: one error naming every required flag (`--allowed-groups` when PUBLIC_URL is set), nothing written.
- A flag with an invalid value (`--forge bitbucket`, `--public-url ftp://x`) fails at once with the question's own message, under `--no-input` or not.
- `forge-app` on Forgejo, and with no PUBLIC_URL (local mode: `http://localhost:8080/callback`).
- `check` with an unreachable database or forge: a failure line and exit 1, never a hang (timeouts).
- `check --json` is valid JSON even when settings fail to load.

---

### Task 1: Rename the command

**Files:** move `cmd/pullabel` to `cmd/pullabel-annotate`; `.goreleaser.yaml`, `Dockerfile`, `dev/image-smoke.sh`, `Makefile`, `deploy/systemd/*` (renamed to `pullabel-annotate.*`), `npm/build.js`, `npm/pullabel-annotate/**`, `npm/test/**`, `README.md`, `CONTRIBUTING.md`, `docs/*.md`, `.env.example`, compose comments, usage text.

- [ ] Change tests that name the command (`init_test.go` "Then run: pullabel", npm tests) to the new name; see them fail.
- [ ] Rename everything listed; the image's entrypoint and HEALTHCHECK are `/pullabel-annotate`; nfpm installs `/usr/bin/pullabel-annotate`, `/lib/systemd/system/pullabel-annotate.service`, `/etc/pullabel-annotate/pullabel-annotate.env`.
- [ ] `go test ./...`, npm tests, `goreleaser check`, `make image` smoke in CI. Commit.

### Task 2: `init` flags and `--no-input`

**Files:** `cmd/pullabel-annotate/init.go`, `main.go`; test `init_test.go`.

**Interfaces:** `initOptions.answers map[string]string` keyed by flag name (`forge`, `forge-url`, `public-url`, `client-id`, `token-login`, `allowed-groups`, `admins`, `caddy`); `initOptions.noInput bool`.

- [ ] Tests: all flags with `--no-input` writes the same `.env` as typed answers; `--no-input` alone fails naming `--allowed-groups` (with a public URL) and writes nothing; `--forge bitbucket` fails with "pick gitlab, github, gitea or forgejo"; flags mixed with typed answers ask only the rest.
- [ ] Implement; flags parsed in `main.go` as `--name value` or `--name=value`. Commit.

### Task 3: `forge-app`

**Files:** new `cmd/pullabel-annotate/forgeapp.go` (with `forgeApp(forge, forgeURL, publicURL string) appSpec`), used by `init`; test `forgeapp_test.go`.

**Interfaces:** `appSpec{Forge, Page string; NoApp bool; Fields []field{Name, Value string}}`; `--json` prints it.

- [ ] Tests per forge: GitLab page `<forge>/-/user_settings/applications`, redirect `<public>/callback`, Confidential unchecked, scope `read_api`; GitHub page `<forge>/settings/apps/new`, device flow, webhook inactive, read-only Contents, Pull requests, Members; Gitea page `<forge>/user/settings/applications`; Forgejo NoApp; local mode redirect `http://localhost:8080/callback`; settings read from `.env` when no flags.
- [ ] Implement; `init` prints the same spec. Commit.

### Task 4: `check`

**Files:** new `cmd/pullabel-annotate/check.go`; test `check_test.go`.

**Interfaces:** `runCheck(getenv, out, json bool) (ok bool)`; each result `{Name, Status: ok|warn|fail|skip, Detail}`.

- [ ] Tests (fake forge with httptest, SQLite temp file): good setup all ok, exit 0; bad setting fails at "settings" and skips the rest; unreachable forge fails; missing SQLite directory or bad Postgres URL fails without creating anything; plain-HTTP remote PUBLIC_URL warns; `--json` parses.
- [ ] Implement with a 5-second timeout per network check; database: open read-only and ping (SQLite `mode=ro`, Postgres `SELECT 1`), never migrate. Client ID: GitLab and Gitea via an authorize request (unknown client is rejected), GitHub via the device-code endpoint; anything else "not checked". Commit.

### Task 5: The guide

**Files:** new `docs/agents.md`, `AGENTS.md`, `web/public/llms.txt`; `README.md`, npm README, usage text.

- [ ] Recipes per route (npx, Compose, Helm, deb/rpm, binary) using `init --no-input`, `forge-app`, `check`, with the words to give the person for the forge step.
- [ ] Commit; push; CI green.
