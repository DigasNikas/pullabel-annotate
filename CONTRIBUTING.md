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
| `make dev` | Run the app on http://localhost:8080 against the dev Postgres |
| `make smoke` | Start the app on an empty database, add a forge, check the endpoints deployments rely on, stop it with SIGTERM |
| `make image` | Build the production image as `pullabel-annotate:dev` |
| `make shell-go`, `make shell-node` | A shell in the Go or Node container |
| `make down` | Stop the dev containers |

`dev/image-smoke.sh` checks the production image under a read-only root filesystem, and `dev/helm-check.sh` lints and renders the Helm chart. CI runs both.

`make dev` needs no settings. While it runs, give it the forge you want to work with, from another terminal:

```sh
docker compose -f dev/compose.yml exec app /tmp/pullabel-annotate forge add gitlab --name GitLab --kind gitlab \
  --url https://gitlab.com --token-login --allowed-groups "*"
```

With `--token-login` you sign in by pasting a read-only personal access token: `read_api` on GitLab, a fine-grained one on GitHub. To use an app instead, `forge app --kind gitlab` in place of `forge add …` says how to make one for `http://localhost:8080`. [Set up your forges](docs/forges.md) has the options for each kind. Add as many as you like: they stay in the dev database, `pullabel_dev`. The other commands work the same way, `check` for example.

Settings such as `SESSION_TTL` or `LOG_FORMAT` go in `dev/.env`, if you want any.

## Ground rules

- The server must never request or store MR content. `internal/forge` is the only server code that talks to the forge. On GitLab it calls only `/api/v4/personal_access_tokens/self`, `/oauth/token/info`, `/api/v4/user` and `/api/v4/groups`; on GitHub only `/user`, `/user/orgs`, `/user/teams`, and, to relay the device flow, `/login/device/code` and `/login/oauth/access_token`. MR data is fetched in the browser, through `web/src/forge`.
- Nothing crosses from one forge to another. Datasets, answers and sessions are read and written through the store for one forge, `st.Forge(id)`, and every query there filters by `forge_id`. A new table for a forge's data needs a `forge_id` too, which also gets it row-level security on Postgres. A new dataset route needs its case in `internal/httpapi/isolation_test.go`, or the suite fails.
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
