# Pullabel Annotate

Blind, multi-rater labeling of merged merge requests and pull requests, without your code ever leaving GitLab or GitHub.

Your team defines its own label keys, members label merged MRs independently, and Pullabel Annotate exports the raw labels as a dataset. It's one half of Pullabel: Annotate builds the dataset, and [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify) will train a model on it to label new MRs.

> **Status:** design stage. There's nothing to install yet. This README describes what we're building.

## Why

General-purpose labeling tools such as Label Studio expect you to import the data you want labeled. For code, that means copying merge requests (diffs, titles, descriptions) into another system, and most companies won't allow that.

Pullabel Annotate never stores MR content. It stores which MR was labeled, by whom, and with which key. Everything else is fetched live from your forge (GitLab or GitHub), in the rater's browser, using the rater's own access.

## How it works

1. A dataset owner picks the source repos, an MR filter (merge date range, target branch), the label keys, and how many raters each MR needs.
2. Raters open their queue. Each item shows the MR's metadata and links to the diff on GitLab or GitHub. They pick a key and move to the next one.
3. Labeling is blind. Raters never see each other's labels, so nobody anchors on a colleague's answer.
4. The owner exports the raw labels, one row per rater per MR.

Label keys are free-form strings. `low` / `medium` / `high`, `1` to `4`, `feature` / `bugfix` / `refactor`: Pullabel Annotate doesn't care and doesn't interpret them. It computes no consensus, assumes no ordering, and writes nothing back to your forge. Whatever consumes the dataset decides what the labels mean.

## What's stored

| Stored in your database | Never stored |
| --- | --- |
| Dataset settings and label keys | Code, diffs, file contents |
| Repo ID, MR number, merge commit SHA | MR titles, descriptions, comments |
| Rater's forge user ID, chosen key, timestamp | File paths, branch names |
| How each MR entered the dataset (sampling method) | Forge access tokens |

The merge commit SHA pins exactly what was labeled, even if the MR is edited later. Anyone with forge access can refetch the details from it.

## Security model

- MR data travels from your forge straight to the rater's browser. The Pullabel server never requests MR content, and the frontend's Content Security Policy only allows connections to your forge and the Pullabel API.
- Access is read-only. On GitHub, a GitHub App with *Pull requests: read* and *Metadata: read*. On GitLab, the `read_api` scope.
- Forge permissions apply as they are. A rater can only load MRs from repos they can already read on the forge, so Pullabel can't show anyone code they couldn't see before.
- You run it. It's open source, deployed on your infrastructure, writing to a database you provide.

## Concepts

**Instance.** One deployment serves one organization. Configuration names the forge and who may sign in. There's no multi-tenancy: if two departments need isolation, they run two instances.

**Teams.** Pullabel doesn't define teams. It uses your GitLab groups or GitHub teams, resolved from the forge when you sign in.

**Dataset.** The core entity, named after what it produces. A dataset has its own label keys, source repos, MR filter, raters-per-MR target, and members (forge groups or teams, plus individuals). Any signed-in user can create one, limited to repos they can read. Several datasets can cover the same repos, for example one labeling risk and one labeling change type.

**Label keys.** Once a key has been used it can't be renamed, because a rename would change the meaning of earlier labels. Keys can be added, or retired: a retired key is hidden from raters and kept in the data.

**Roles.**

| Role | Can |
| --- | --- |
| Instance admin | See and manage every dataset (set in configuration) |
| Dataset owner | Edit keys, sources and members; export |
| Rater | Label MRs in their queue, see only their own labels |

By default, authors don't label their own MRs, since knowing your own intent biases the label. Owners can change this per dataset.

## Export format

JSON Lines, one row per label:

```json
{"dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1187, "merge_sha": "3f9c2e1a", "rater": "gitlab:1234", "label": "low", "labeled_at": "2026-11-30T14:02:11Z", "sampled_by": "random"}
```

The format is versioned and documented, so other tools besides Pullabel Classify can consume it.

## Deployment (planned)

A single container serves both the API and the frontend. Postgres is the default database. SQLite is supported for a single-user trial, and moving to a shared server only means changing `DATABASE_URL`.

```sh
FORGE_URL=https://gitlab.example.com
FORGE_CLIENT_ID=...
ALLOWED_GROUPS=example/engineering
ADMINS=alice,bob
DATABASE_URL=postgres://pullabel@db/pullabel
```

Docker Compose and a Helm chart will ship alongside the image.

## Out of scope

- Predicting labels for new MRs. That's [Pullabel Classify](https://github.com/DigasNikas/pullabel-classify).
- Consensus, agreement scores, or any interpretation of labels.
- Writing labels back to GitLab or GitHub.
- Evaluating people. Pullabel labels changes, not their authors.
