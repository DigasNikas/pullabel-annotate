# Contributing

All development runs in containers, so you don't need Go or Node installed. You need a Docker-compatible runtime with Compose. On macOS, [Colima](https://github.com/abiosoft/colima) works (`colima start`); Docker Desktop, OrbStack and Podman should too.

## Everyday commands

| Command | What it does |
| --- | --- |
| `make go-test` | `go vet` and `go test -race` against SQLite and the dev Postgres |
| `make web-test` | Web unit tests (Vitest) |
| `make web-build` | Type-check and build the web app into `internal/webui/dist` |
| `make build` | Web app plus a Linux `./pullabel` binary |
| `make dev` | Run the app on http://localhost:8080 against the dev Postgres (reads `dev/.env`) |
| `make smoke` | Start the app, check the endpoints deployments rely on, stop it with SIGTERM |
| `make image` | Build the production image as `pullabel-annotate:dev` |
| `make shell-go`, `make shell-node` | A shell in the Go or Node container |
| `make down` | Stop the dev containers |

`dev/image-smoke.sh` checks the production image under a read-only root filesystem, and `dev/helm-check.sh` lints and renders the Helm chart. CI runs both.

For `make dev`, create `dev/.env` with at least `FORGE_URL` (GitLab) and `ALLOWED_GROUPS`, plus either `FORGE_CLIENT_ID` (register `http://localhost:8080/callback` as a redirect URI on your GitLab OAuth application) or `ALLOW_TOKEN_LOGIN=true` to sign in with a `read_api` personal access token. For GitHub, set `FORGE=github`, leave `FORGE_URL` empty for github.com, and give a GitHub App's `FORGE_CLIENT_ID` and `FORGE_CLIENT_SECRET` (callback `http://localhost:8080/callback`), or use token sign-in with a fine-grained read-only token.

## Ground rules

- The server must never request or store MR content. `internal/forge` is the only server code that talks to the forge. On GitLab it calls only `/api/v4/personal_access_tokens/self`, `/api/v4/user` and `/api/v4/groups`; on GitHub only `/user`, `/user/orgs`, `/user/teams`, and the sign-in token endpoint (`/login/oauth/access_token`) to trade a code or refresh token. MR data is fetched in the browser, through `web/src/forge`.
- Write the failing test first.
- Release images are built and signed only by CI on `v*` tags. Don't push images from your machine.
