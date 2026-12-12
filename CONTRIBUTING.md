# Contributing

All development runs in containers, so you don't need Go or Node installed. You need a Docker-compatible runtime with Compose. On macOS, [Colima](https://github.com/abiosoft/colima) works (`colima start`); Docker Desktop, OrbStack and Podman should too.

## Everyday commands

| Command | What it does |
| --- | --- |
| `make go-test` | gofmt, `go vet`, staticcheck and `go test -race` against SQLite and the dev Postgres |
| `make web-lint` | oxlint and a Prettier check of the web app |
| `make web-format` | Format the web app with Prettier |
| `make web-test` | Web unit tests (Vitest) |
| `make web-build` | Type-check and build the web app into `internal/webui/dist` |
| `make build` | Web app plus a Linux `./pullabel-annotate` binary |
| `make dev` | Run the app on http://localhost:8080 against the dev Postgres (reads `dev/.env`) |
| `make smoke` | Start the app, check the endpoints deployments rely on, stop it with SIGTERM |
| `make image` | Build the production image as `pullabel-annotate:dev` |
| `make shell-go`, `make shell-node` | A shell in the Go or Node container |
| `make down` | Stop the dev containers |

`dev/image-smoke.sh` checks the production image under a read-only root filesystem, and `dev/helm-check.sh` lints and renders the Helm chart. CI runs both.

For `make dev`, create `dev/.env` with at least `FORGE_URL` (GitLab) and `ALLOWED_GROUPS`, plus either `FORGE_CLIENT_ID` (register `http://localhost:8080/callback` as a redirect URI on your GitLab OAuth application) or `ALLOW_TOKEN_LOGIN=true` to sign in with a `read_api` personal access token. For GitHub, set `FORGE=github`, leave `FORGE_URL` empty for github.com, and give the `FORGE_CLIENT_ID` of a GitHub App with device flow enabled (no client secret), or use token sign-in with a fine-grained read-only token. For Gitea, set `FORGE=gitea`, `FORGE_URL` and the client ID of a non-confidential OAuth2 application with that redirect URI. For Forgejo, set `FORGE=forgejo`, `FORGE_URL` and `ALLOW_TOKEN_LOGIN=true` (Forgejo signs in with tokens only). Each forge gets its own dev database (`pullabel_gitlab`, `pullabel_github`, `pullabel_gitea` or `pullabel_forgejo`, picked from `FORGE`), so switching `FORGE` doesn't mix their datasets.

To run `pullabel-annotate check` against that setup, use the `app` service, which is the one that reads `dev/.env` and sets `DATABASE_URL` and `PUBLIC_URL`: `docker compose -f dev/compose.yml run --rm -T app sh -c 'go run ./cmd/pullabel-annotate check'` (set `PULLABEL_UID` and `PULLABEL_GID` as the Makefile does). The `go` service has neither.

## Ground rules

- The server must never request or store MR content. `internal/forge` is the only server code that talks to the forge. On GitLab it calls only `/api/v4/personal_access_tokens/self`, `/oauth/token/info`, `/api/v4/user` and `/api/v4/groups`; on GitHub only `/user`, `/user/orgs`, `/user/teams`, and, to relay the device flow, `/login/device/code` and `/login/oauth/access_token`. MR data is fetched in the browser, through `web/src/forge`.
- Write the failing test first.
- Release images are built and signed only by CI on `v*` tags. Don't push images from your machine.

## Releasing

Push a `vX.Y.Z` tag (`vX.Y.Z-rc1` for a pre-release). The release workflow then publishes:

- the container image to `ghcr.io/digasnikas/pullabel-annotate`, signed with cosign
- the Helm chart to `oci://ghcr.io/digasnikas/charts/pullabel-annotate`
- binaries, deb and rpm packages to the GitHub Release (GoReleaser, `.goreleaser.yaml`)
- the Homebrew cask to `DigasNikas/homebrew-tap`, if the `HOMEBREW_TAP_TOKEN` secret holds a token that can push there
- the npm packages (`pullabel-annotate` and one per platform, built by `npm/build.js`), published through npm trusted publishing, so no token is involved; pre-releases go to the `next` tag

New packages on ghcr.io start private: after the first release, make the image and the chart public in their package settings. To check the GoReleaser setup without releasing, run `make web-build`, then `docker run --rm -v "$PWD:/src" -w /src goreleaser/goreleaser release --snapshot --clean`.
