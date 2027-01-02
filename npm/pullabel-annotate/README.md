# pullabel-annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever leaving your forge.

This package runs Pullabel Annotate on your own machine:

```sh
npx pullabel-annotate
```

Its last line is a link to the admin page, where you add the GitLab, GitHub, Gitea or Forgejo you sign in with. Tick personal access tokens there and you can start without creating an app on the forge: you sign in by pasting a read-only token.

The link works once, within 10 minutes. `npx pullabel-annotate admin`, in another terminal, prints a new one. [Set up your forges](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/forges.md) has the details for each kind, and the commands that do the same.

Setting it up through an AI agent? It should follow [docs/agents.md](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/agents.md): `forge app`, `forge add` and `check`.

With no `PUBLIC_URL`, Pullabel serves only this machine and keeps its data in SQLite under `~/.pullabel`. To run it for a team, use the container image or the Helm chart: see [Install](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/install.md).
