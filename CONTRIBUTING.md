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

For `make dev`, create `dev/.env` with at least `FORGE_URL` and `ALLOWED_GROUPS`, plus either `FORGE_CLIENT_ID` (register `http://localhost:8080/callback` as a redirect URI on your GitLab OAuth application) or `ALLOW_TOKEN_LOGIN=true` to sign in with a `read_api` personal access token.

## Ground rules

- The server must never request or store MR content. `internal/forge` is the only server code that talks to GitLab, and it calls only `/api/v4/personal_access_tokens/self`, `/api/v4/user` and `/api/v4/groups`. MR data is fetched in the browser.
- Write the failing test first.
- Release images are built and signed only by CI on `v*` tags. Don't push images from your machine.
