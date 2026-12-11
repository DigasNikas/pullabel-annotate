# Pullabel Annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever passing through Pullabel's server.

A dataset owner picks repositories, label keys and raters. Each rater labels every merged MR on their own, without seeing anyone else's answers, and the owner exports the raw labels as JSON Lines. Pullabel stores only which MR was labeled, at which commit, by whom and with which key. Titles, descriptions and diffs go straight from the forge to each rater's browser, with that rater's own read-only access; the server never sees them.

It's one half of Pullabel: Annotate builds the dataset, and [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify) will train a model on it.

> **Status:** early. GitLab (GitLab.com and self-managed) and GitHub (GitHub.com and Enterprise Server) have been tested end to end. Gitea and Forgejo support is covered by tests but hasn't run against a real instance yet.

## Try it

On your own machine, with nothing else to set up:

```sh
npx pullabel-annotate init     # asks which forge and how people sign in, writes .env
npx pullabel-annotate          # then open http://localhost:8080
```

Or `brew install digasnikas/tap/pullabel-annotate`, then `pullabel-annotate init` and `pullabel-annotate`. This runs Pullabel for you alone: it listens on `127.0.0.1` and keeps its data in SQLite under `~/.pullabel`.

For a team, `init --compose` also writes a `docker-compose.yml` with its own Postgres:

```sh
mkdir pullabel-annotate && cd pullabel-annotate
npx pullabel-annotate init --compose
docker compose up -d
```

No Node? `docker run --rm -it -u "$(id -u):$(id -g)" -v "$PWD:/work" ghcr.io/digasnikas/pullabel-annotate init --compose` does the same.

Setting it up through an AI agent? Point it at [docs/agents.md](docs/agents.md).

## Documentation

| | |
| --- | --- |
| [Setting up as an agent](docs/agents.md) | The short path for an AI agent installing Pullabel for someone |
| [Install](docs/install.md) | npm, Homebrew, Docker, Docker Compose, Helm, deb and rpm, plain binaries |
| [Set up your forge](docs/forges.md) | The sign-in app to create on GitLab, GitHub or Gitea, and token sign-in for Forgejo |
| [Configuration](docs/configuration.md) | Every setting, its default, and the Helm values that set it |
| [Operating Pullabel](docs/operations.md) | Databases, backups, upgrades, health checks, HTTPS, sessions, troubleshooting |
| [How it works](docs/concepts.md) | Datasets, roles, blind labeling, what's stored and the security model |
| [Export format](docs/export-format.md) | The JSON Lines file a dataset exports to |
| [Contributing](CONTRIBUTING.md) | Building, testing and releasing |

## Out of scope

Pullabel doesn't predict labels (that's Pullabel Classify), compute consensus or agreement, write anything back to the forge, or evaluate people. It labels changes, not their authors.
