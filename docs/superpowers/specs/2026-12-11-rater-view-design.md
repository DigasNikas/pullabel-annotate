# What raters see: a per-dataset view setting

## Intent

A dataset's owner decides which parts of an MR its raters see while labeling. Today raters always get the whole MR. Owners want to shape what's being scored: titles only, the diff without the discussion, and so on. The setting focuses raters; it isn't a secrecy boundary, since every rater can open the MR on the forge with their own account.

## Goals

- Every part of the label page's MR view can be switched off per dataset: title, author and merge date, description, changes, commits, discussions, links to the forge.
- Everything is shown by default, so existing datasets and new ones behave as today.
- The owner (and admins, as for everything else on a dataset) sets it when creating or editing the dataset.
- The controls sit under a collapsed "Advanced" disclosure in the dataset form, so the common path stays as short as it is.

## Non-goals

- The export doesn't mention the setting. Knowing what a dataset was labeled from is the owner's responsibility.
- No enforcement beyond Pullabel's own pages: the forge still shows raters everything.
- No named presets ("Title only"…) for now; they can come later as shortcuts that fill in the checkboxes.
- The progress page and other manager views are unchanged.

## Anti-goals

- A rater shouldn't land on an empty label page: at least one part stays on.

## Approaches

1. **A checkbox per part** (picked). The dataset stores which parts are hidden; the label page drops them. Most flexible, simple, and new parts can be added later without touching stored data.
2. Named views only. Simpler form, but only the combinations guessed up front.
3. Checkboxes plus named views as shortcuts. Option 1 with extra UI before anyone knows which combinations matter.

## Decided

- Parts: `title`, `author` (author and merge date), `description`, `changes`, `commits`, `discussions`, `forge_links` (the "Open in …" button, its `o` shortcut and the commit link). Comments from after the merge stay behind a click inside discussions, as today.
- Owners configure it; admins can change it like the rest of a dataset.
- Hidden from raters on the label page and on their "Your labels" page, which shows the same MR details.
- Not in the export.
- Under an "Advanced" disclosure in the create and edit forms, styled to fit the current dataset sheet (checked with the frontend-design skill).

## Builder's calls (proposed, open to change)

- Store the hidden parts, not the shown ones (`hidden_parts`, a JSON list, `[]` by default), so parts added later are shown on existing datasets. One migration adds the column.
- The API takes and returns `hidden` on create, patch and dataset responses; unknown parts and "everything hidden" are rejected with 400.
- A change is recorded in the dataset's history (managers only), so an owner can see when the view changed mid-labeling.
- With the title hidden, the header shows the MR number in its place. With one part left, the tab bar is dropped. The `d` shortcut only switches between tabs that are shown.
- The "Advanced" disclosure opens by itself on the edit page when something is already hidden, so the setting isn't easy to miss.
