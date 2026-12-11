# Narrowing found MRs before sampling

## Intent

When adding MRs to a dataset, the owner searches (projects, merge dates, target branch), then samples the result. Owners want to narrow that result first, so raters get MRs worth labeling: ones with a description or a discussion, without bot PRs, of a reasonable size.

## Goals

In step 2 ("Choose"), between the found count and sampling, filters narrow the found MRs; sampling (all, random, by hand) then works on what's left:

- **Title**: a text box with contains / doesn't contain; comma-separated words match any of them, case ignored.
- **Author**: the authors among the found MRs, with how many each wrote; untick to leave theirs out.
- **Has a description**: a tick.
- **Comments**: a tick with a minimum (default 1).
- **Size**: files changed, a minimum and a maximum, either optional.

A line says how many match ("7 found, 4 match"). The dataset's history records which filters were used.

## Non-goals

- Filtering in the forge's own search query.
- Telling comments made before the merge from those after.

## Approaches

1. **Filter the found list in the browser; fetch per-MR counts only when a filter needs them** (picked). Title, author and description use what the search returned. Comments and size come with the search where the forge includes them (comments on GitLab and Gitea), and otherwise from each found MR, fetched once, a few at a time, with progress, only when that filter is turned on.
2. Always fetch every found MR's details after the search: simpler, but slows every search.
3. Forge search syntax: capped at 1,000 results on GitHub and not expressible on GitLab or Gitea.

## Decided

- Filters apply before sampling; random and hand-picked sampling choose among the matches.
- An MR whose comment count or size the forge doesn't report, even after fetching it, doesn't match a filter on that count; the count line says how many that was.
- History records the filters without free text, as with branches: whether a title filter was used and which way, how many authors were left out, the description tick, the comment minimum, the size range, and how many matched. Never the title words or author names.

## Builder's calls

- `MergedMR` gains `comments`, filled from GitLab's `user_notes_count`, Gitea's `comments` (plus `review_comments` where present), and GitHub's `comments + review_comments` on a single pull request. `changes_count` already exists; GitLab and GitHub lists don't carry it.
- Per-MR fetches go through the existing `forgeLookups` limiter (four at a time) and are kept for the found list, so turning a filter off and on doesn't fetch again.
- The filter logic lives in its own module with unit tests; the finder only wires it up.
