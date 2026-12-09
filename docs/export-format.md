# Export format

A dataset exports as JSON Lines: one row for each MR a rater labeled or skipped.

```json
{"format": 3, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1187, "merge_sha": "3f9c2e1a", "head_sha": "b71d04c9", "base_sha": "e05a6f32", "rater": "gitlab:1234", "label": "low", "labeled_at": "2026-11-30T14:02:11Z", "skipped": false, "skipped_at": null, "sampled_by": "random"}
{"format": 3, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1188, "merge_sha": "9c41e0b7", "head_sha": null, "base_sha": null, "rater": "gitlab:1234", "label": null, "labeled_at": null, "skipped": true, "skipped_at": "2026-11-30T14:03:40Z", "sampled_by": "random"}
```

| Field | Meaning |
| --- | --- |
| `format` | `3`. Format 2 had no `head_sha` and `base_sha`. Format 1 had label rows only, without `skipped` and `skipped_at`. |
| `dataset` | The dataset's name. |
| `forge` | `gitlab`, `github`, `gitea` or `forgejo`. |
| `project_id` | The GitLab project ID, or the repository ID elsewhere. |
| `mr_iid` | The MR's number within its project. |
| `merge_sha` | The commit that landed on the target branch: the merge commit if there is one, otherwise the squash commit, otherwise (fast-forward) the MR's head commit. |
| `head_sha` | The MR's last commit when it was added: the diff raters read is this commit's. |
| `base_sha` | What that diff was taken against. On GitLab, Gitea and Forgejo it's the merge base. On GitHub it's the target branch's commit as the pull request last saw it, and the diff runs from where `head_sha` branched off it. |
| `rater` | The forge name and the rater's user ID on it. |
| `label`, `labeled_at` | The chosen key and when, or `null` on a skip row. |
| `skipped`, `skipped_at` | `true` and when, on a skip row. `skipped_at` is `null` for skips recorded before skip times were kept. |
| `sampled_by` | How the MR entered the dataset: `all`, `random` (a random sample) or `manual` (picked by hand). |

`head_sha` and `base_sha` are `null` for MRs added before Pullabel kept them (before format 3).

Raters can only label an MR while the forge still reports the commits it was added with. If the merge or head commit changed, the labeling page says so and offers only Skip, so every label refers to the commits in its row. Comments posted after the merge are hidden unless the rater asks to see them. Titles and descriptions are read as they are now: forges don't keep their history for Pullabel to check.

Each rater has one answer per MR, and the export holds their latest: a changed answer replaces the earlier one, with its new time. The earlier answers are kept: see [With earlier answers](#with-earlier-answers). An MR with no row from a rater is one they haven't reached yet. Labels with a retired key stay in the export. Tools that only want labels can drop the skip rows.

## With earlier answers

`/api/datasets/<id>/export?history=1` (the "with every earlier answer" link on the progress page) adds a row for every answer that was later changed or taken back, for studying how raters revise. Every row then has two more fields:

| Field | Meaning |
| --- | --- |
| `replaced_at` | When this answer was replaced, or `null` for a current answer. |
| `replaced_by` | `label` (the rater chose another label), `skip`, or `take_back` (the rater took it back, which returns the MR to their queue). `null` for a current answer. |

A rater's rows on an MR come oldest first, the current answer last. Choosing the same label again isn't a change. Answers replaced before Pullabel kept them (before format 3) aren't there.

