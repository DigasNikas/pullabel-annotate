# pullabel-annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever leaving your forge.

This package runs Pullabel Annotate on your own machine. Connect the GitLab, GitHub, Gitea or Forgejo you sign in with, here GitLab.com with a read-only personal access token, then start it:

```sh
npx pullabel-annotate forge add gitlab --name GitLab --kind gitlab --url https://gitlab.com \
  --token-login --allowed-groups "*"
npx pullabel-annotate        # then open http://localhost:8080
```

[Set up your forges](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/forges.md) has the options for the others, and how to sign in through an app instead.

Setting it up through an AI agent? It should follow [docs/agents.md](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/agents.md): `forge app`, `forge add` and `check`.

With no `PUBLIC_URL`, Pullabel serves only this machine and keeps its data in SQLite under `~/.pullabel`. To run it for a team, use the container image or the Helm chart: see [Install](https://github.com/DigasNikas/pullabel-annotate/blob/main/docs/install.md).
