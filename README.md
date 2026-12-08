# Pullabel Annotate

Blind, multi-rater labeling of merged GitLab merge requests and GitHub, Gitea or Forgejo pull requests, without your code ever leaving your forge.

Your team defines its own label keys, members label merged MRs independently, and Pullabel Annotate exports the raw labels as a dataset. It's one half of Pullabel: Annotate builds the dataset, and [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify) will train a model on it to label new MRs.

In this README, MR means a GitLab merge request or a pull request, and project means a GitLab project or a repository. The app itself uses the words of the forge it runs against.

> **Status:** early. Works with GitLab (GitLab.com and self-managed), GitHub (GitHub.com and GitHub Enterprise Server), Gitea and Forgejo, one forge per instance. GitHub support is new and covered by tests, but hasn't yet run against a real GitHub organization. Gitea and Forgejo support is newer still.

## Why

General-purpose labeling tools such as Label Studio expect you to import the data you want labeled. For code, that means copying merge requests (diffs, titles, descriptions) into another system, and most companies won't allow that.

Pullabel Annotate never stores MR content. It stores which MR was labeled, by whom, and with which key. Everything else is fetched live from your forge, in the rater's browser, using the rater's own access.

## How it works

1. A dataset owner picks the source repos, the label keys, and the raters: GitLab groups or GitHub, Gitea or Forgejo organizations and teams, and individual people.
2. The owner adds merged MRs to the dataset: the first round while creating it, more later from its edit page, in as many rounds as they like. Each round searches the source repos by merge date range and target branch, then adds every match, a random sample, or MRs picked by hand from the list. The target branch starts as the projects' default branch.
3. Every rater labels every MR once. Raters open their queue. Each item shows the MR's metadata and links to it on the forge. They pick a key and move to the next one.
4. Labeling is blind. Raters never see each other's labels, so nobody anchors on a colleague's answer. They can change their own answers at any time.
5. The owner exports the raw labels, one row per rater per MR.

Label keys are free-form strings. `low` / `medium` / `high`, `1` to `4`, `feature` / `bugfix` / `refactor`: Pullabel Annotate doesn't care and doesn't interpret them. It computes no consensus, assumes no ordering, and writes nothing back to your forge. Whatever consumes the dataset decides what the labels mean.

## What's stored

| Stored in your database | Never stored |
| --- | --- |
| Dataset settings and label keys | Code, diffs, file contents |
| Repo ID, MR number, merge commit SHA | MR titles, descriptions, comments |
| Rater's forge user ID, chosen key, timestamp | File paths, branch names (except a target-branch filter typed when adding MRs, kept in the history) |
| How each MR entered the dataset (all, random sample or picked by hand) | Forge access tokens |
| Skips, with whether the rater couldn't open the MR | |
| The dataset's history: who changed what, and the search used to add MRs | |

Each MR is stored with the SHA of the commit it merged as, and every exported label carries it. A merged MR's diff no longer changes, but its title and description can be edited. The labeling page shows the MR as the forge has it now, together with the stored commit, linked to its diff on the forge, and warns the rater if the forge now reports a different commit for that MR. The label always refers to the stored commit.

The labeling page shows the MR itself, read from the forge in the rater's browser with their own access: its description, its changes (a file tree with counts and a filter, inline or side-by-side diffs with syntax colouring, more context on demand, files to mark as viewed or fold), its commits and its comment threads. The **Open in GitLab** (or **Open in GitHub**) button stays at the top of the screen and the labels stay at the bottom while the rater reads. Keys: `d` switches between description and changes, `n`/`p` move between files, `o` opens the MR on the forge.

## Security model

- MR data travels from your forge straight to the rater's browser. The Pullabel server never requests MR content, and the frontend's Content Security Policy only allows connections to your forge and the Pullabel API.
- At sign-in, the browser hands its forge token to the server once. On GitLab, the server calls exactly three endpoints with it, then drops it: `/api/v4/personal_access_tokens/self` to tell a personal access token from an OAuth token (so a personal token is refused when token sign-in is off, or when it can do more than read), then `/api/v4/user` and `/api/v4/groups` to learn who you are and which groups you're in. On GitHub, Gitea and Forgejo it calls `/user`, `/user/orgs` and `/user/teams`. The token is never stored or logged; the server keeps its own session cookie instead.
- On GitHub, sign-in uses GitHub's device flow: the sign-in page shows a short code, the person approves it on GitHub, and the page notices by itself. It needs only the GitHub App's client ID, no client secret, both for the token and to refresh it (GitHub App tokens expire after eight hours). GitHub's sign-in endpoints can't be called from a web page, so the server relays those calls and hands the answers straight back, without keeping or logging them.
- Access is read-only. GitLab's `read_api` is the narrowest scope that can read merge requests, but it covers every GET endpoint the user can already read, so be aware it's broader than "MRs only". On GitHub, the GitHub App asks only for read access to pull requests, contents and metadata (and organization members, for teams). A GitHub OAuth App couldn't do this: reading private repositories needs its `repo` scope, which also writes. On Gitea, the OAuth app asks for `read:repository`, `read:organization` and `read:user`. Forgejo can't limit what an OAuth token may do (its tokens can do anything the account can), so on Forgejo, Pullabel takes only personal access tokens.
- Pasted personal tokens: GitLab tells the server a token's scopes, so anything beyond `read_api` is refused. GitHub has no way to describe a token, so the server refuses classic tokens (`ghp_…`, which can't read private repositories without write access) and accepts fine-grained ones (`github_pat_…`), trusting the person who made it to have given it read access only. Gitea and Forgejo can't describe a token either, so the server accepts their personal tokens on the same trust; the sign-in page asks for read access only. On Forgejo it refuses OAuth tokens.
- Forge permissions apply as they are. A rater can only load MRs from projects they can already read on the forge, so Pullabel can't show anyone code they couldn't see before. The server doesn't check project access itself: it stores the project IDs a dataset owner picks, and the forge enforces access when each rater's browser asks for the MRs.
- You run it. It's open source, deployed on your infrastructure, writing to a database you provide.

## Concepts

**Instance.** One deployment serves one organization. Configuration names the forge and who may sign in. There's no multi-tenancy: if two departments need isolation, they run two instances. Each forge is a tenant with its own database: on first start the database records the forge and its URL, and the server refuses to start against a database another forge set up. To switch forge, give the instance a new `DATABASE_URL`.

**Teams.** Pullabel doesn't define teams. It uses your GitLab groups, or your GitHub, Gitea or Forgejo organizations and teams (written `org` and `org/team`), read from the forge when you sign in. On GitLab, members of a group also count for its subgroups; elsewhere, an organization member isn't on every team.

**Dataset.** The core entity, named after what it produces. A dataset has its own label keys, source repos, raters (groups, or organizations and teams, plus individuals), and the merged MRs added to it. Any signed-in user can create one; the form offers the projects they can see. Several datasets can cover the same repos, for example one labeling risk and one labeling change type.

**History.** Each dataset keeps its story, shown to its owner and to admins on its edit page: who created it, who renamed it, changed its projects or raters, added or retired labels, and who added MRs and how they were found (projects, merge dates, target branch, all or a random sample of how many). It's written together with each change and never appears in the export. Re-running a recorded search later won't give the same MRs, since new ones get merged and old ones deleted; the list of MRs in the dataset stays the record of what was chosen.

**Deleting a dataset.** The owner or an admin can delete a dataset from the bottom of its edit page, after typing its name back. It removes everything in it (MRs, answers, labels and history) and can't be undone, so export first if you want to keep the labels. The server log records who deleted which dataset.

**Progress.** The owner and admins see how far labeling has got: who's finished, who hasn't started, which MRs have no labels yet, which ones several people skipped, and which ones some raters couldn't open on the forge. It shows counts only, never what anyone answered.

**Label keys.** Once a key has been used it can't be renamed, because a rename would change the meaning of earlier labels. Keys can be added, or retired: a retired key is hidden from raters and kept in the data.

**Roles.**

| Role | Can |
| --- | --- |
| Instance admin | See and manage every dataset (set in configuration) |
| Dataset owner | Edit labels, sources and raters; export. Labels MRs only if listed as a rater |
| Rater | Anyone listed on a dataset, by group or by name. Labels every MR once, sees only their own labels |

Blindness keeps raters from seeing each other's labels. Owners and admins can export at any time, so an owner who also rates their own dataset can see other labels first; if that matters, have someone else own the dataset.

Authors label their own MRs like everyone else: they know best what a change was meant to do.

## Export format

JSON Lines, one row for each MR a rater labeled or skipped:

```json
{"format": 2, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1187, "merge_sha": "3f9c2e1a", "rater": "gitlab:1234", "label": "low", "labeled_at": "2026-11-30T14:02:11Z", "skipped": false, "skipped_at": null, "sampled_by": "random"}
{"format": 2, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1188, "merge_sha": "9c41e0b7", "rater": "gitlab:1234", "label": null, "labeled_at": null, "skipped": true, "skipped_at": "2026-11-30T14:03:40Z", "sampled_by": "random"}
```

Every row has the same fields. A label row has `label` and `labeled_at`; a skip row has `"skipped": true` and `skipped_at`, which is `null` for skips recorded before skip times were kept. An MR with no row from a rater is one that rater hasn't reached yet. Tools that only want labels can drop the skip rows.

`merge_sha` is the commit that landed on the target branch: the merge commit when there is one (including squash merges that also create a merge commit), otherwise the squash commit, otherwise, for fast-forward merges, the MR's head commit.

Each rater has one answer per MR, and the export holds their current one. Raters can change their mind: **Undo** (`u`) on the labeling page takes back the last answer, and **Your labels** lists all of their own answers, where they can pick another label, label something they skipped, or take an answer back so the MR returns to their queue. A changed answer replaces the earlier one, and `labeled_at` or `skipped_at` is the time of the latest. A label stays in the export after its key is retired.

`forge` is `gitlab`, `github`, `gitea` or `forgejo`, and `rater` is the forge name and the rater's user ID on it. Outside GitLab, `project_id` is the repository ID and `mr_iid` the pull request number.

Format 1 had label rows only, without the `skipped` and `skipped_at` fields.

The format is versioned and documented, so other tools besides Pullabel Classify can consume it.

## Run it

Pullabel is one static binary that serves both the API and the web app. It comes as a container image, a Helm chart, an npm package, a Homebrew cask, deb and rpm packages, and plain binaries for Linux, macOS and Windows (amd64 and arm64), all from the [releases](https://github.com/DigasNikas/pullabel-annotate/releases).

**Try it on your own machine.** `init` asks which forge and how people sign in, and writes a `.env` in the current directory:

```sh
npx pullabel-annotate init
npx pullabel-annotate          # then open http://localhost:8080
```

Or `brew install digasnikas/tap/pullabel`, then `pullabel init` and `pullabel`. With no `PUBLIC_URL`, Pullabel serves only this machine (it listens on `127.0.0.1`), lets in anyone who signs in (only this machine can reach it), and keeps its data in SQLite under `~/.pullabel`.

**Run it for a team with Docker Compose.** `init --compose` also writes a `docker-compose.yml` with its own Postgres, and a random password for it:

```sh
mkdir pullabel && cd pullabel
docker run --rm -it --user "$(id -u):$(id -g)" -v "$PWD:/work" -w /work \
  ghcr.io/digasnikas/pullabel-annotate init --compose
docker compose up -d
```

The image runs as non-root on a distroless base, works with a read-only root filesystem, and is built for `linux/amd64` and `linux/arm64`, signed with cosign, with an SBOM. On its own, with no `DATABASE_URL`, it keeps SQLite in `/data`: `docker run -p 8080:8080 -v pullabel:/data -e PUBLIC_URL=… -e FORGE_URL=… … ghcr.io/digasnikas/pullabel-annotate`.

**On a Linux server without Docker,** install the deb or rpm from the release. It adds a systemd service that reads `/etc/pullabel/pullabel.env` and keeps SQLite in `/var/lib/pullabel` unless you set `DATABASE_URL`: fill in the file, then `systemctl enable --now pullabel`.

The rest of this section is what `init` asks about, for setting things up by hand.

**1. Create the app people sign in with.**

On **GitLab**, an OAuth application (user, group or instance level):

- Redirect URI: `<PUBLIC_URL>/callback`, e.g. `https://pullabel.example.com/callback`
- Confidential: **unchecked**. Sign-in uses PKCE in the browser, so there's no client secret.
- Scope: `read_api`

GitLab asks people to approve the app each time they sign in, including in each new tab and after the two-hour token runs out, because it only skips that screen for confidential apps or apps an instance admin marked as trusted. On self-managed GitLab, an admin can create the application at instance level (Admin → Applications) and tick **Trusted** to skip it. GitLab.com doesn't offer that.

On **GitHub**, a GitHub App (Settings → Developer settings → GitHub Apps, on your organization or account):

- Tick **Enable Device Flow**. Keep "Expire user authorization tokens" on, and leave "Request user authorization (OAuth) during installation" off. The callback URL isn't used; if GitHub asks for one, give `<PUBLIC_URL>/callback`.
- Webhook: off (untick Active). Pullabel doesn't need events.
- Repository permissions: **Contents** read-only, **Pull requests** read-only (Metadata read-only comes with them). Organization permissions: **Members** read-only, so teams can be raters. Nothing else.
- No client secret: device flow doesn't need one. Install the app on the organizations (or the repositories) you want to label.

Set `FORGE=github` and `FORGE_CLIENT_ID` to the app's client ID. That's all the server needs from GitHub, as with GitLab. A GitHub App sees private repositories only where it's installed, so a private repository missing from the dataset form usually means the app isn't installed there. Public repositories show up either way. Organizations work the same: Pullabel only learns that you belong to an organization, and to its teams, where the app is installed, so `ALLOWED_GROUPS` and organization or team raters only match those.

On **Gitea**, an OAuth2 application (Settings → Applications, for your account or an organization; or Site Administration → Applications):

- Redirect URI: `<PUBLIC_URL>/callback`
- Confidential client: **unchecked**. Sign-in uses PKCE in the browser, so there's no client secret.

Set `FORGE=gitea`, `FORGE_URL` to your Gitea (e.g. `https://gitea.com`) and `FORGE_CLIENT_ID` to the app's client ID. Pullabel asks for read-only scopes, which needs Gitea 1.23 or later. Gitea's tokens last an hour and the browser renews them by itself. The browser calls Gitea directly, so a self-hosted Gitea needs CORS on: `[cors] ENABLED = true` in `app.ini` (gitea.com has it on).

On **Forgejo** (including Codeberg), there's no app to create: Forgejo can't limit what an OAuth token may do, so people sign in with personal access tokens that only read. Set `FORGE=forgejo`, `FORGE_URL` (e.g. `https://codeberg.org`) and `ALLOW_TOKEN_LOGIN=true`, and leave `FORGE_CLIENT_ID` empty. A self-hosted Forgejo needs CORS on, as Gitea does (Codeberg has it on).

Trying it out and don't want to create an app yet? Set `ALLOW_TOKEN_LOGIN=true` and leave `FORGE_CLIENT_ID` empty. People then sign in by pasting a personal access token. On GitLab the server refuses any token whose scopes go beyond `read_api` (plus `read_user`); on GitHub it takes fine-grained tokens and refuses classic ones (see the security model). Personal tokens live much longer than OAuth tokens (up to a year, against two hours), so for a team, prefer the OAuth app. You can turn on both, and the sign-in page then offers both.

**2. Configure** with environment variables:

| Variable | Required | Meaning |
| --- | --- | --- |
| `FORGE` | no | `gitlab` (the default), `github`, `gitea` or `forgejo` |
| `FORGE_URL` | yes, except on GitHub.com | Your GitLab, Gitea or Forgejo, e.g. `https://gitlab.com`. On GitHub, leave it out for GitHub.com or set your GitHub Enterprise Server, e.g. `https://github.acme.com` |
| `FORGE_CLIENT_ID` | yes, unless token login is on | The GitLab or Gitea OAuth application's client ID, or the GitHub App's. Never set on Forgejo |
| `PUBLIC_URL` | for a team | Where people open Pullabel, without a path. Without it, Pullabel runs for you alone, on `http://localhost:8080`, listening on `127.0.0.1` only |
| `ALLOWED_GROUPS` | with `PUBLIC_URL` | Comma-separated groups allowed to sign in, or `*` for anyone on the forge. GitLab: group paths, subgroups included. GitHub, Gitea and Forgejo: `org` or `org/team` |
| `DATABASE_URL` | no | `postgres://…`, or `sqlite:///path/to/file.db` for a single instance. One database per forge. Without it, SQLite in `PULLABEL_DATA` (`/data` in the image), or else `~/.pullabel` |
| `ADMINS` | no | Comma-separated usernames who can see and manage every dataset |
| `ALLOW_TOKEN_LOGIN` | no | `true` lets people sign in with a pasted read-only personal access token. Off by default |
| `LISTEN_ADDR` | no | Defaults to `:8080` |

Settings come from the environment, then from a `.env` file in the working directory.

**3. Start it.** With Docker Compose and a bundled Postgres, from a clone of this repository:

```sh
cp .env.example .env   # fill it in
docker compose up -d
```

On Kubernetes, use the Helm chart. It runs several replicas against your Postgres, with liveness (`/healthz`) and readiness (`/readyz`) probes, and refuses to render SQLite with more than one replica:

```sh
helm install pullabel oci://ghcr.io/digasnikas/charts/pullabel-annotate \
  --set config.forgeUrl=https://gitlab.example.com \
  --set config.forgeClientId=<application id> \
  --set config.publicUrl=https://pullabel.example.com \
  --set config.allowedGroups=acme/engineering \
  --set database.existingSecret=pullabel-db
```

Migrations run at startup and are safe when several replicas start at once.

## Out of scope

- Predicting labels for new MRs. That's [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify).
- Consensus, agreement scores, or any interpretation of labels.
- Writing labels back to the forge.
- Evaluating people. Pullabel labels changes, not their authors.
