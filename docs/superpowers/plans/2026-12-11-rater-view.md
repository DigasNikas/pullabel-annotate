# What raters see: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A per-dataset list of MR parts hidden from raters, set by the owner under "Advanced" in the dataset form, honoured on the label and "Your labels" pages.

**Architecture:** The dataset stores `hidden_parts` (JSON list, `[]` default). The API validates and returns it as `hidden`, and records changes in history. The web app reads `dataset.hidden` and leaves those parts out.

**Tech Stack:** Go (store, httpapi), React + TypeScript (web), SQLite and Postgres.

**Spec:** `docs/superpowers/specs/2026-12-11-rater-view-design.md`

## Global Constraints

- Parts, exactly: `title`, `author`, `description`, `changes`, `commits`, `discussions`, `forge_links`.
- Default: nothing hidden. At least one part stays shown: hiding all seven is a 400 `invalid`.
- Not in the export.
- Tests first; commits carry no AI attribution.

## Review Focus

- An unknown part (`"diff"`) or a duplicate in `hidden`: 400, nothing saved.
- A PATCH without `hidden` leaves it unchanged (other fields still update).
- `hidden: ["title"]`: the header shows the MR number instead of the title, and the "Your labels" list shows it too.
- `forge_links` hidden: no "Open in" button, no commit link, the `o` key does nothing, and "Your labels" shows no link.
- Only one tab part left: no tab bar, and `d` doesn't switch to a hidden tab.

---

### Task 1: Store hidden parts

**Files:** Create `internal/store/hidden_parts.sql`; modify `internal/store/store.go` (migrations), `internal/store/datasets.go`; test `internal/store/datasets_test.go`.

**Interfaces:** Produces `store.Dataset.HiddenParts []string` (never nil when read).

- [ ] Test `TestDatasetHiddenParts` (eachStore): create with `HiddenParts: []string{"title","forge_links"}`, get it back equal; update to `[]string{"commits"}`, get it back; a dataset created with nil reads back `[]string{}`.
- [ ] Test `TestHiddenPartsMigrationKeepsDatasets`: open at `len(migrations)-1`, create a dataset, reopen with `Open`, it reads `HiddenParts == []string{}`.
- [ ] Run, see both fail.
- [ ] Migration `ALTER TABLE datasets ADD COLUMN hidden_parts TEXT NOT NULL DEFAULT '[]';` appended to `migrations`; insert, select and update the column (JSON).
- [ ] Run store tests, pass. Commit.

### Task 2: API

**Files:** `internal/httpapi/datasets.go`, `internal/httpapi/history.go`; tests `datasets_test.go`, `history_test.go`.

**Interfaces:** Consumes `HiddenParts`. Produces JSON `hidden: string[]` on dataset responses (not the list endpoint), input `hidden` on POST and PATCH, history kind `view_changed` with detail `{"hidden": [...]}` (the new list), and `hidden` in the `created` detail when non-empty.

- [ ] Test `TestDatasetHidden`: create with `hidden: ["title"]` gives 201 and `hidden == ["title"]`; GET as a rater shows the same; PATCH `{"hidden": []}` clears; PATCH with only `name` keeps it; `["diff"]`, `["title","title"]` and all seven are 400.
- [ ] Test in `TestDatasetHistoryTellsTheStory` style: PATCH hidden adds a `view_changed` event with the new list; a PATCH that doesn't change it adds none.
- [ ] Test the export has no `hidden` anywhere (export of a dataset with hidden parts contains no `"hidden"`).
- [ ] Run, fail. Implement `hiddenParts` validation in `applyInput` (known set, no duplicates, fewer than 7), response field, events. Run, pass. Commit.

### Task 3: Raters' pages honour it

**Files:** `web/src/api.ts` (`Dataset.hidden: string[]`, a `Part` union), `web/src/components/MRView.tsx` (prop `hidden: Part[]`), `web/src/pages/Label.tsx`, `web/src/pages/Mine.tsx`; tests alongside.

**Interfaces:** `export type Part = "title" | "author" | "description" | "changes" | "commits" | "discussions" | "forge_links"`; `export const PARTS: Part[]` in `api.ts`.

- [ ] MRView tests: with `hidden=["discussions","commits"]` only Description and Changes tabs; with three of the four tabs hidden there's no tablist and the remaining part shows; the first shown tab is selected; `d` never selects a hidden tab.
- [ ] Label tests: `hidden=["title"]` shows the MR number in the heading and not the title; `["author"]` drops the byline; `["forge_links"]` has no "Open in" link, no commit link, and `o` opens nothing.
- [ ] Mine test: `["title"]` lists MR numbers; `["forge_links"]` has no links.
- [ ] Run, fail. Implement. Run web tests, lint, `tsc -b`. Commit.

### Task 4: The form and history

**Files:** `web/src/pages/DatasetEdit.tsx` (new `RaterView` component in `web/src/components/RaterView.tsx`), styles in `web/src/styles/`, `web/src/components/History.tsx`; tests.

- [ ] Use the frontend-design skill for the "Advanced" disclosure and the checkboxes, within the existing sheet styles.
- [ ] Tests: the disclosure is closed on a new dataset and on an edit with nothing hidden, open when something is hidden; unticking parts sends `hidden` on create and on save (save counts it as a pending change); unticking the last shown part is prevented; History renders `view_changed` as "Raters now see: …" or "Raters see everything".
- [ ] Run, fail. Implement. Run web tests, lint, `tsc -b`, `make web-build`. Commit.

### Task 5: Docs and release check

- [ ] `docs/concepts.md`: one paragraph on what raters see and that the forge still shows everything.
- [ ] `make go-test`, `make web-test`, `make web-lint`; push; CI green.
