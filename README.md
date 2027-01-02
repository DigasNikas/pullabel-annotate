<img src="web/public/favicon.svg" alt="" width="72" height="72">

# Pullabel Annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever passing through Pullabel's server.

A dataset owner picks repositories, label keys and raters. Each rater labels every merged MR on their own, without seeing anyone else's answers, and the owner exports the raw labels as JSON Lines. Pullabel stores only which MR was labeled, at which commit, by whom and with which key. Titles, descriptions and diffs go straight from the forge to each rater's browser, with that rater's own read-only access; the server never sees them.

It's one half of Pullabel: Annotate builds the dataset, and [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify) will train a model on it.

> **Status:** early. GitLab (GitLab.com and self-managed) and GitHub (GitHub.com and Enterprise Server) have been tested end to end. Gitea and Forgejo support is covered by tests but hasn't run against a real instance yet.

## What it looks like

An owner builds a dataset by searching the repositories for merged pull requests, narrowing what was found (here, leaving out a bot and keeping only ones with a description), and taking all of them or a sample.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/find-dark.png">
  <img alt="Adding pull requests to a dataset: search by merge date and branch, narrow the results by title, description, comments, size and author, then sample" src="docs/images/find-light.png">
</picture>

Each rater then labels one merged pull request at a time: the description and the diff as the forge shows them, and the labels at the bottom (keys `1`, `2`, `3`). The line above the labels fills as they go.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/label-dark.png">
  <img alt="The label page: a merged pull request's title and description, with the labels low, medium and high at the bottom" src="docs/images/label-light.png">
</picture>

Everyone sees their datasets and how far they've got.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/datasets-dark.png">
  <img alt="The datasets list: each dataset with its progress bar and a Label button" src="docs/images/datasets-light.png">
</picture>

## Try it

On your own machine, with nothing else to set up. This connects GitLab.com, where you sign in by pasting a read-only personal access token, and starts Pullabel:

```sh
npx pullabel-annotate forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --token-login --allowed-groups "*"
npx pullabel-annotate
```

Then open <http://localhost:8080>. With Homebrew it's `brew install digasnikas/tap/pullabel-annotate`, and the same without `npx`. This runs Pullabel for you alone: it listens on `127.0.0.1` and keeps its data in SQLite under `~/.pullabel`. [Set up your forges](docs/forges.md) has the same for GitHub, Gitea and Forgejo, and how to sign in through an app instead of a token.

For a team, `init --compose` writes the settings and a `docker-compose.yml` with its own Postgres, and ends with the commands that connect your forge, or several:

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
| [Set up your forges](docs/forges.md) | Connecting one or several, who may sign in, and the sign-in app to create on GitLab, GitHub or Gitea |
| [Configuration](docs/configuration.md) | Every setting, its default, and the Helm values that set it |
| [Operating Pullabel](docs/operations.md) | Databases, backups, upgrades, health checks, HTTPS, sessions, troubleshooting |
| [How it works](docs/concepts.md) | Datasets, roles, blind labeling, what's stored and the security model |
| [Export format](docs/export-format.md) | The JSON Lines file a dataset exports to |
| [Contributing](CONTRIBUTING.md) | Building, testing and releasing |

## Out of scope

Pullabel doesn't predict labels (that's Pullabel Classify), compute consensus or agreement, write anything back to the forge, or evaluate people. It labels changes, not their authors.
