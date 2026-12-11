# pullabel-annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever leaving your forge.

This package runs Pullabel Annotate on your own machine:

```sh
npx pullabel-annotate init   # answer a few questions; writes .env here
npx pullabel-annotate        # then open http://localhost:8080
```

Setting it up through an AI agent? It should follow [docs/agents.md](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/agents.md): `init --no-input` with flags, `forge-app`, and `check`.

With no `PUBLIC_URL`, Pullabel serves only this machine and keeps its data in SQLite under `~/.pullabel`. To run it for a team, use the container image or the Helm chart: see [Install](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/install.md).
