# Export format

A dataset exports as JSON Lines: one row for each MR a rater labeled or skipped.

```json
{"format": 2, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1187, "merge_sha": "3f9c2e1a", "rater": "gitlab:1234", "label": "low", "labeled_at": "2026-11-30T14:02:11Z", "skipped": false, "skipped_at": null, "sampled_by": "random"}
{"format": 2, "dataset": "risk-2026", "forge": "gitlab", "project_id": 42, "mr_iid": 1188, "merge_sha": "9c41e0b7", "rater": "gitlab:1234", "label": null, "labeled_at": null, "skipped": true, "skipped_at": "2026-11-30T14:03:40Z", "sampled_by": "random"}
```

| Field | Meaning |
| --- | --- |
| `format` | `2`. Format 1 had label rows only, without `skipped` and `skipped_at`. |
| `dataset` | The dataset's name. |
| `forge` | `gitlab`, `github`, `gitea` or `forgejo`. |
| `project_id` | The GitLab project ID, or the repository ID elsewhere. |
| `mr_iid` | The MR's number within its project. |
| `merge_sha` | The commit that landed on the target branch: the merge commit if there is one, otherwise the squash commit, otherwise (fast-forward) the MR's head commit. |
| `rater` | The forge name and the rater's user ID on it. |
| `label`, `labeled_at` | The chosen key and when, or `null` on a skip row. |
| `skipped`, `skipped_at` | `true` and when, on a skip row. `skipped_at` is `null` for skips recorded before skip times were kept. |
| `sampled_by` | How the MR entered the dataset: `all`, `random` (a random sample) or `manual` (picked by hand). |

Each rater has one answer per MR, and the export holds their latest: a changed answer replaces the earlier one, with its new time. An MR with no row from a rater is one they haven't reached yet. Labels with a retired key stay in the export. Tools that only want labels can drop the skip rows.
