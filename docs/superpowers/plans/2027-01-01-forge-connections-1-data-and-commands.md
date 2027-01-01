# Forge Connections, Step 1: Data and Commands. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One install serves any number of forge connections, each at its own address with its own data, managed with `pullabel-annotate forge …`.

**Architecture:** Forges are rows. A store scoped to one forge is the only way to reach datasets and sessions, backed by row-level security on Postgres. The existing HTTP server becomes one handler per forge; a router picks it by the first part of the path and mounts it under `/<slug>`.

**Tech Stack:** Go 1.27 (`net/http`, pgx, modernc SQLite), React with react-router, Vitest, Docker Compose, Helm.

**Spec:** `docs/superpowers/specs/2027-01-01-forge-connections-design.md`. This plan covers step 1 of its order of work. `/admin`, `ADMIN_PASSWORD`, the public Go package and menu links are later plans.

## Global Constraints

- No upgrade path from 0.6: no conversion code, redirects or aliases.
- The word is "forge" everywhere. No tenant, workspace or customer, in code or docs.
- The server never stores MR content, titles, paths, branch names, authors or tokens.
- Slug: `^[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$`; `admin`, `api`, `assets`, `callback`, `healthz`, `readyz` are refused.
- Running servers pick up forge changes within 10 seconds.
- SQLite and Postgres both pass every store test.
- Everything runs in containers: `make go-test`, `make web-test`, `make web-lint`, `make web-build`.
- Failing test first. Commits carry no AI attribution. Push nothing until asked.

## Review Focus

1. **A SQLite export while someone labels.** SQLite transactions take the write lock at `BEGIN`, so reads must not open one. Labeling during an export succeeds. (Task 2)
2. **A forge removed, then another added with the same slug.** An open tab must not send the old forge's token to the new one. (Task 5)
3. **Two slugs where one starts with the other** (`acme`, `acme-eu`). A session on `/acme` is not sent to, or accepted by, `/acme-eu`. (Task 4)
4. **A forge edited while people use it.** Narrowing its allowed groups applies from the next sign-in, as today, and doesn't break requests in flight. (Task 4)
5. **An encoded or doubled slash** (`//evil.example`, `/%2e%2e/api/config`, `/acme%2Fapi`). 404, never a redirect to another host or another forge's data. (Task 4)

## Files

| File | Responsibility |
| --- | --- |
| `internal/forge/conn.go` (new) | `Conn`: one forge connection, its rules and derived addresses |
| `internal/store/schema.sql` | The whole schema. The other `.sql` files and `instance.go` go |
| `internal/store/forges.go` (new) | Forge rows |
| `internal/store/scope.go` (new) | `ForgeStore`, read and write helpers, row-level security |
| `internal/manage/` (new) | Add, edit, remove, test and describe forges. Commands use it now, the admin page later |
| `internal/httpapi/router.go` (new) | Picks the forge, serves `/`, `/callback`, files and health checks |
| `cmd/pullabel-annotate/forge.go` (new) | The `forge` commands. Replaces `forgeapp.go` |
| `web/src/base.ts` (new) | The base path the page was served under |
| `web/src/pages/Forges.tsx` (new) | The list at `/` |

---

### Task 1: A forge connection and its rules

**Files:** Create `internal/forge/conn.go`, `internal/forge/conn_test.go`. Move the forge rules out of `internal/config/config.go` by copying; config keeps its own until Task 6.

**Interfaces, produces:**

```go
type Conn struct {
    ID, Slug, Name, Kind, URL, ClientID string
    TokenLogin    bool
    AllowedGroups []string // ["*"]: anyone with an account on the forge
    Admins        []string // "id:1234" or a username
}
func (c Conn) Normalize() Conn      // trims, lowercases kind and the URL's scheme and host, drops a trailing slash, fills in https://github.com
func (c Conn) Validate() error      // call on a normalized Conn; the message names the field by its flag
func (c Conn) APIURL() string
func (c Conn) AllowsEveryone() bool
func (c Conn) GroupsInherit() bool  // GitLab only
func (c Conn) Identity() IdentityProvider
```

- [ ] **Step 1: Write failing tests.** `TestConnValidate`, a table in which each case changes one field of a valid GitLab connection and names a word the error must contain:

| Change | Error contains |
| --- | --- |
| none | (valid) |
| slug `a`, `Acme`, `-acme`, `acme_eu`, 41 characters | `slug` |
| slug `api`, and each other refused name | `slug` |
| name empty | `--name` |
| kind `bitbucket` | `gitlab, github, gitea or forgejo` |
| URL `ftp://x`, `https://x?y`, `https://user:pw@x` | `--url` |
| no client ID and no token sign-in | `--client-id` |
| no allowed groups | `--allowed-groups` |
| `*` together with a group | `--allowed-groups` |
| admin `id:abc` | `--admins` |
| forgejo without token sign-in | `--token-login` |
| forgejo with a client ID | `--client-id` |

  `TestConnAPIURL`: gitlab.com → `/api/v4`; github.com → `https://api.github.com`; GitHub Enterprise → `/api/v3`; gitea and forgejo → `/api/v1`.
- [ ] **Step 2:** `make go-test`. Expected: build failure, `undefined: Conn`.
- [ ] **Step 3: Implement.** `Identity` takes over `identityProvider` from `main.go`.
- [ ] **Step 4:** `make go-test`. Expected: pass.
- [ ] **Step 5:** Commit `A forge connection and its rules`.

### Task 2: The new schema and a store scoped to one forge

**Files:** Rewrite `internal/store/schema.sql`. Delete `history.sql`, `skip_times.sql`, `skip_reasons.sql`, `instance.sql`, `revisions.sql`, `session_hashes.sql`, `hidden_parts.sql`, `instance.go` and their tests. Create `forges.go`, `scope.go`. Modify the rest of `internal/store`, `internal/auth/session.go`, `internal/httpapi/*.go`, `cmd/pullabel-annotate/{main,signout}.go`.

**Interfaces, consumes:** `forge.Conn`. **Produces:**

```go
func (s *Store) AddForge(ctx, c forge.Conn) (forge.Conn, error) // sets ID; ErrConflict when the slug is taken
func (s *Store) Forges(ctx) ([]forge.Conn, error)               // by name
func (s *Store) ForgeBySlug(ctx, slug string) (forge.Conn, error)
func (s *Store) UpdateForge(ctx, c forge.Conn) error            // by ID; never changes kind or url; a new slug ends the forge's sessions
func (s *Store) DeleteForge(ctx, id string) error
func (s *Store) ForgeCounts(ctx, id string) (ForgeCounts, error) // {Datasets, Answers, Sessions int}
func (s *Store) Forge(id string) *ForgeStore

func (f *ForgeStore) read(ctx, fn func(querier) error) error
func (f *ForgeStore) write(ctx, fn func(*sql.Tx) error) error

var ErrNewerSchema error // "the database is from another version of Pullabel; start with an empty one"
```

Every dataset, item, answer, report, event and session method moves from `*Store` to `*ForgeStore` with the same name and arguments. `DeleteExpiredSessions` stays on `*Store`. `httpapi.NewServer(cfg, conn forge.Conn, st *store.ForgeStore, idp, ui)` and `auth.NewAuth(cfg, conn, st, idp, now)` take the connection and the scoped store.

**Schema:**

- `forges (id PK, slug UNIQUE, name, kind, url, client_id, token_login, allowed_groups, admins, created_at)`, lists as JSON text.
- Every other table starts with `forge_id TEXT NOT NULL`, first in its primary key and in every foreign key, with `ON DELETE CASCADE` up to `forges`.
- `answers (forge_id, dataset_id, project_id, mr_iid, rater_id, key, skip_reason, answered_at)`, primary key on the first five. `key` is NULL for a skip.
- `items.head_sha` is NOT NULL, and in this same task the API stops accepting an MR without one. `items.base_sha` may be NULL.
- Keep the comment that forbids columns for MR content.

`read` uses the database directly on SQLite and a read-only transaction on Postgres. `write` is always a transaction. Task 3 adds to both.

- [ ] **Step 1: Write failing tests.**
  - `TestForgesRoundTrip`: add, list, get, update; a changed `URL` passed to `UpdateForge` is not stored; the same slug twice gives `ErrConflict`; changing the name keeps sessions, and changing the slug ends that forge's and no other's.
  - `TestForgesShareNothing`: forges A and B each get a dataset with project 42, MR 1, rater 7, labeled on both. A table with one entry for every exported method of `ForgeStore` calls it through `s.Forge(A)` with B's dataset ID; the test uses `reflect` to fail when a method has no entry. Changes to a dataset, its keys or its MRs, and `SetLabel` and `Skip`, give `ErrNotFound`. `DeleteLabel` and `DeleteSkip` change nothing. `Queue`, `Answers`, `ItemKeys`, `ExportRows`, `ListEvents`, `Progress`, `ProgressAll` and `Report` contain nothing of B's. After each call, B's rows are the same as before.
  - `TestRowsCannotPointAcrossForges`, on both databases and with plain SQL, past the store: for every table with a parent, inserting a row with A's `forge_id` and the ID of B's dataset or MR fails on the foreign key. Row-level security can't catch this, since the row itself belongs to A.
  - `TestSessionBelongsToItsForge`: a session made on A is `ErrNotFound` on B. Signing out `alice` on A leaves B's `alice` signed in.
  - `TestDeleteForgeTakesEverything`: every table but `schema_version` is empty after, and a second forge's rows are intact. List the tables from the database, so a new one can't be missed.
  - `TestOneAnswerPerRater`: label, then skip, then label leaves one row; skipping twice keeps the first time and takes a later reason.
  - `TestAddItemsValidation` gains an MR without `head_sha`: 400. Without `base_sha` it's 200. Test helpers that add items send a head commit. In the web tests, an MR found without a head commit is left out and counted with those without a commit.
  - `TestNewerSchemaIsRefused`: `schema_version` 99 gives `ErrNewerSchema`.
  - `TestLabelDuringExport` (SQLite file): inside an `ExportRows` callback, `SetLabel` from another goroutine finishes within a second.
- [ ] **Step 2:** `make go-test`. Expected: build failure.
- [ ] **Step 3: Implement the store.** Change existing store tests to a helper `seedForge(t, s) *ForgeStore`; delete tests about old schema versions.
- [ ] **Step 4: Follow the compiler through `auth`, `httpapi` and `cmd`.** Until Task 6, `run` and `sign-out` make a `Conn` from today's configuration and add it if its slug (the kind) is missing. Task 6 deletes that. Delete `optionalSHA` for the head commit and the code, comments and types that allow for a missing one, in `labeling.go`, `web/src/api.ts`, `revision.ts` and `MRFinder.tsx`. In `internal/httpapi/export.go`, skip and label rows now always have a time.
- [ ] **Step 5:** `make go-test web-test`. Expected: pass, on both databases.
- [ ] **Step 6:** Commit `One schema, with every row under its forge`.

### Task 3: Row-level security on Postgres

**Files:** Modify `internal/store/scope.go`, `store.go`, `helpers_test.go`. Create `internal/store/rls_test.go`.

**Interfaces, produces:** `func (s *Store) BypassesRowSecurity(ctx) (bool, error)`: true on Postgres for a superuser or a role with `BYPASSRLS`; always false on SQLite.

On Postgres, after `schema.sql` and for every table with a `forge_id`:

```sql
ALTER TABLE t ENABLE ROW LEVEL SECURITY;
ALTER TABLE t FORCE ROW LEVEL SECURITY;
CREATE POLICY one_forge ON t
  USING      (current_setting('pullabel.forge_id', true) IN (forge_id, '*'))
  WITH CHECK (current_setting('pullabel.forge_id', true) IN (forge_id, '*'));
```

`read` and `write` begin with `SELECT set_config('pullabel.forge_id', $1, true)`. Migrations, `DeleteExpiredSessions` and `ForgeCounts` use `'*'`.

- [ ] **Step 1: Make the Postgres tests connect as an ordinary role.** `postgresDSN` creates the login role `pullabel_app` if missing (ignore the error when another package's tests created it first) and gives it the test's schema with `CREATE SCHEMA … AUTHORIZATION pullabel_app`.
- [ ] **Step 2: Write failing tests** (Postgres only).
  - `TestUnfilteredQuerySeesOneForge`: two forges with data. For each table with a `forge_id`, `SELECT COUNT(DISTINCT forge_id)` inside `read` is 1, and straight on the pool, with nothing set, 0.
  - `TestCannotWriteToAnotherForge`: inside A's `write`, inserting a dataset with B's `forge_id` fails.
  - `TestEveryTableIsProtected`: every table with a `forge_id` column has `relrowsecurity` and `relforcerowsecurity` in `pg_class`.
  - `TestSettingDoesNotOutliveTheTransaction`: with one pooled connection, a count after `read` returns is 0.
- [ ] **Step 3:** `make go-test`. Expected: the four fail.
- [ ] **Step 4: Implement.** At startup, log a warning when `BypassesRowSecurity` is true.
- [ ] **Step 5:** `make go-test`. Expected: pass.
- [ ] **Step 6:** Commit `Postgres keeps forges apart too`.

### Task 4: Each forge at its own address

**Files:** Create `internal/httpapi/router.go`, `router_test.go`, `isolation_test.go`. Modify `server.go`, `helpers_test.go`, `ui_test.go`, `internal/auth/session.go`, `main.go`.

**Interfaces, consumes:** `Store.Forges`, `Store.Forge`, `Conn.Identity`. **Produces:**

```go
func NewRouter(cfg config.Config, st *store.Store, ui fs.FS, opts RouterOptions) http.Handler
type RouterOptions struct {
    Identity func(forge.Conn) forge.IdentityProvider // nil: Conn.Identity
    Now      func() time.Time
}
```

- `/healthz`, `/readyz` and built files are served at the root. A forge comes before a file: `web/public/home/` puts a folder `home` among them, and `home` is an allowed slug.
- `/`: with one forge, 302 to `/<slug>/`; otherwise the web app with an empty base. `/callback`: the web app with an empty base. Both with `connect-src 'self'` only.
- `GET /api/forges`: `[{"slug","name","kind","host"}]`, nothing else about them.
- `/<slug>` redirects to `/<slug>/`. `/<slug>/…` goes to that forge's handler with the slug stripped. Unknown slugs and everything else: 404.
- The slug is matched against the escaped path, and redirects are built only from a known slug.
- Forges are reread when the last read is 10 seconds old. A handler is rebuilt only when its `Conn` changed. If rereading fails, the last list stays in use, the error is logged, and the next try is 10 seconds later.
- The list and its handlers are one immutable snapshot behind an `atomic.Pointer`. A mutex lets one request reread; others that find the snapshot too old wait for it and use the result, so nobody is served a forge removed long ago. The reread has a 5-second limit and doesn't stop when the request that started it is cancelled.
- `index.html` has `<meta name="pullabel-base" content="">`; the server fills in `/<slug>`.
- The session cookie is `pullabel_session` with path `/<slug>`, also when clearing it.
- `/<slug>/api/config` gains `id`, `slug` and `name`.

- [ ] **Step 1: Write failing tests.**
  - `TestRoot`: no forges and two forges give the web app; one gives 302 to `/acme/`.
  - `TestBaseAndPolicyPerForge`: the page at `/acme/datasets/x` has base `/acme` and a policy that names only Acme's forge.
  - `TestCookieStaysOnItsForge`, with slugs `acme` and `acme-eu`: signing in on one gives 401 on the other, also with the cookie's value copied by hand.
  - `TestOddPaths`: `//evil.example`, `/%2e%2e/api/config`, `/acme%2Fapi/config`, `/ACME/` are 404 with no `Location`.
  - `TestForgeComesBeforeFiles`: with a folder `home` in the built files and a forge with the slug `home`, `/home` and `/home/` are the forge's.
  - `TestForgeChangesArePickedUp`, with a fake clock: an added forge is 404 at 0 seconds and served at 10; an edited one refuses a user outside its new groups at sign-in, while a session opened before still works; a removed one is 404.
  - `TestRefreshUnderLoad` (`make go-test` runs with `-race`): 50 requests at once just after the 10 seconds are up cause one reread, and all see the new list.
  - `TestEveryDatasetRouteIsIsolated`: keep route patterns in a slice as they're registered. For each pattern with `{id}`, an admin of forge B calls it with A's dataset ID and a valid body, and gets 404. The test fails for a pattern that has no body listed.
- [ ] **Step 2:** `make go-test`. Expected: build failure.
- [ ] **Step 3: Implement.** `newTestServer` makes one forge, `test`, and its client prefixes `/test`, so existing tests keep their paths.
- [ ] **Step 4:** `make go-test`. Expected: pass.
- [ ] **Step 5:** Commit `Serve each forge at its own address`.

### Task 5: The web app under a forge

**Files:** Create `web/src/base.ts`, `web/src/pages/Forges.tsx`, and tests. Modify `index.html`, `main.tsx`, `App.tsx`, `api.ts`, `config.ts`, `oauth.ts`, `pages/Callback.tsx`, `pages/Home.tsx`, `pages/Datasets.tsx`, `pages/DatasetEdit.tsx`, `.github/workflows/pages.yml`, and tests.

**Interfaces, consumes:** the meta tag, `/api/forges` and the config fields of Task 4. **Produces:** `base(): string` (`""` or `/acme`); `Config` gains `id`, `slug`, `name`.

- The router's `basename` is `base()`. `api.ts` puts it before every path, and so do the full-page moves in `oauth.ts` and `Callback.tsx`.
- Plain links need it too, since neither the router nor `api.ts` touches them: Export in `Datasets.tsx` and `DatasetEdit.tsx`, and Try again in `Callback.tsx`.
- With an empty base: `/callback` reads `pullabel.signin_base` from `sessionStorage` and replaces the address with `<base>/callback` and the same query, only if it matches the slug pattern; any other path shows `Forges`.
- `redirect_uri` stays `<origin>/callback`.
- `TOKEN`, `REFRESH` and `SIGNED_IN` keys end in `.<config id>`. Sign-in state keys don't need to.
- The header shows the forge's name. With more than one forge it links to `/?choose`, which the server answers with the list even when there's one.
- `Forges` with none: `No forge is set up yet. Whoever runs this server can add one with: pullabel-annotate forge add`.
- A signed-out visitor at `/<slug>/` gets sign-in, not the marketing page. `Home` loses `onSignIn` and is rendered only when `import.meta.env.VITE_WEBSITE` is set, which `pages.yml` does.

- [ ] **Step 1: Write failing tests.** `api` and OAuth calls carry the base. Under `/acme`, both Export links go to `/acme/api/datasets/<id>/export`, and Try again to `/acme/`. `/callback` goes to `/acme/callback?code=1&state=2`, and to `/` when the stored base is missing or `//evil.example`. `forgeToken()` is null after the config ID changes under the same slug. `Forges` lists two with their hosts, and shows the text above for none. With `VITE_WEBSITE`, `Home` renders and nothing is fetched.
- [ ] **Step 2:** `make web-test`. Expected: the new tests fail.
- [ ] **Step 3: Implement.** Add the `?choose` case to `TestRoot` in Task 4's file.
- [ ] **Step 4:** `make web-test && make web-lint && make web-build && make go-test`. Expected: pass.
- [ ] **Step 5:** Commit `The web app works under a forge's address`.

### Task 6: The `forge` commands

**Files:** Create `internal/manage/manage.go`, `app.go` (from `forgeapp.go`), `probe.go` (`checkForge` and `checkApp` from `check.go`), and tests. Create `cmd/pullabel-annotate/forge.go`, `forge_test.go`. Delete `forgeapp.go` and its test. Modify `main.go`, `check.go`, `signout.go`, `init.go`, `internal/config/config.go`, `compose.yml`, `.env.example`, and tests.

**Interfaces, consumes:** the forge methods of Task 2. **Produces:**

```go
package manage
type Manager struct{ … }
func New(st *store.Store, publicURL string) *Manager
func (m *Manager) List(ctx) ([]forge.Conn, error)
func (m *Manager) Add(ctx, c forge.Conn) (forge.Conn, error)
func (m *Manager) Edit(ctx, slug string, ch Changes) (forge.Conn, error)
func (m *Manager) Counts(ctx, slug string) (store.ForgeCounts, error)
func (m *Manager) Remove(ctx, slug string) error
func (m *Manager) Test(ctx, slug string) ([]Result, error)
type Changes struct { Slug, Name, ClientID *string; TokenLogin *bool; AllowedGroups, Admins *[]string } // nil: leave as is
type Result struct { Name, Status, Detail string } // ok, warn, fail or skip
func AppFor(kind, url, publicURL string) AppSpec
```

Commands, each with `--json`:

```
forge list
forge add <slug> --name N --kind K [--url U] [--client-id ID] [--token-login] --allowed-groups G [--admins A]
forge edit <slug> [--slug S] [--name N] [--client-id ID] [--token-login=true|false] [--allowed-groups G] [--admins A] [--yes]
forge remove <slug> [--yes]
forge test <slug>
forge app --kind K [--url U]
sign-out [--forge <slug>] <username>... | --all
```

- `add` prints the forge's address. `remove` prints `This deletes 3 datasets, 412 answers and 5 sessions.` and reads the slug from standard input.
- `edit --slug` changes the forge's address, so old links stop working and everyone on it signs in again. It says so, with the number of sessions, and asks; `--yes` skips that.
- `edit --kind` and `edit --url` fail: `a forge's kind and address can't change: its datasets belong to it. Add another forge instead`.
- `config.Config` loses `Forge`, `ForgeURL`, `ForgeAPIURL`, `ForgeClientID`, `AllowedGroups`, `AllowAll`, `Admins`, `AllowTokenLogin` and `GroupsInherit`. The SQLite file is `pullabel.db`.
- `init` keeps `--public-url`, `--caddy`, `--compose`, `--force` and `--no-input`, and ends by showing `forge app` and `forge add`.
- `check` reports settings, database, then `forge <slug>` and `app <slug>` for each forge, `warn` for no forges, and `warn` when row-level security is bypassed and there are two or more. It reads the forges without migrating or creating a database; before the first start it says `no forges yet`.
- The Compose file's Postgres creates an ordinary role `pullabel` from an inline init script (`configs` with `content`) and Pullabel connects as it, not as `POSTGRES_USER`.

- [ ] **Step 1: Write failing tests.**
  - `TestForgeCommands` through `dispatch` with a SQLite file: add, list, edit, list shows the change, remove with the wrong slug typed deletes nothing, remove with the right one does.
  - `TestForgeJSON`: each command's `--json` output parses, also when it fails (`{"error": "…"}`, exit 1).
  - `TestEditLeavesTheRest`: editing only `--name` keeps groups and admins.
  - `TestForgeTest` with an `httptest` forge: answering and known, unknown app, and not answering within 5 seconds.
  - `TestCheckChangesNothing`: no file exists after `check` with a new SQLite path.
  - `TestSignOutOneForge`, and `init` tests rewritten without forge questions.
- [ ] **Step 2:** `make go-test`. Expected: build failure.
- [ ] **Step 3: Implement**, and delete Task 2's stopgap.
- [ ] **Step 4:** `make go-test`. Expected: pass.
- [ ] **Step 5:** Commit `Manage forges from the command line`.

### Task 7: Export format 4, and leftovers

**Files:** Modify `internal/httpapi/export.go`, `web/src/App.tsx`, `docs/export-format.md`, and tests.

- [ ] **Step 1: Write failing tests.** An export row has `"format":4` and `"forge_url":"https://gitlab.example.com"` right after `forge`. An MR added without `base_sha` exports it as `null`.
- [ ] **Step 2:** `make go-test web-test`. Expected: those fail.
- [ ] **Step 3: Implement.** Delete `OldAddMRs` and its route. `docs/export-format.md` describes only format 4.
- [ ] **Step 4:** `make go-test web-test web-lint`. Expected: pass.
- [ ] **Step 5:** Commit `Export format 4 says which forge`.

### Task 8: Deployment, dev setup and docs

**Files:** `deploy/helm/**`, `deploy/systemd/pullabel-annotate.env`, `docker-compose.yml`, `dev/**`, `Makefile`, `npm/pullabel-annotate/README.md`, `web/public/llms.txt`, `README.md`, `AGENTS.md`, `CONTRIBUTING.md`, `docs/{agents,concepts,configuration,forges,install,operations}.md`.

- Helm loses the forge values. `NOTES.txt` shows `kubectl exec … forge add`.
- Dev uses one database, `pullabel_dev`, owned by an ordinary role, and `make dev` works with no `dev/.env`. `dev/initdb/02-tenants.sql` becomes `02-dev.sql`.
- The smoke tests start with no forge, run `forge add`, and check `/` redirects to it, `/<slug>/api/config` answers, and a stop is graceful.
- `concepts.md` replaces "One instance, one forge", and `operations.md` replaces "One database per forge" with how forges are kept apart and how to make an ordinary Postgres role.
- `operations.md`, Backups: `pg_dump` as Pullabel's own role fails, because row-level security would hide rows from it. Dump as a superuser or a role with `BYPASSRLS`. Try the documented command against the dev database, and restore it into an empty one.

- [ ] **Step 1: Change `dev/smoke.sh`, `dev/image-smoke.sh` and `dev/helm-check.sh` first** and run `make smoke`. Expected: fails.
- [ ] **Step 2: Update the setup files**, then `make smoke`, `dev/helm-check.sh`, and `make image && dev/image-smoke.sh`. Expected: every line `ok`.
- [ ] **Step 3: Update the docs.** Then this prints nothing:

  ```bash
  git grep -nP '\b(FORGE|FORGE_URL|FORGE_CLIENT_ID|ALLOW_TOKEN_LOGIN|ALLOWED_GROUPS|ADMINS)\b|forge-app|pullabel-(gitlab|github)\.db' -- ':!docs/superpowers'
  ```

- [ ] **Step 4:** Commit `Set up forges after installing: deployment and docs`.

### Task 9: Try it for real

- [ ] **Step 1:** `make go-test web-test web-lint smoke`. Expected: pass.
- [ ] **Step 2:** On a dev server, add GitLab.com twice (`gitlab` and `gitlab-2`, same app) and GitHub.com once.
- [ ] **Step 3:** In a browser: sign in to both GitLab forges, make a dataset on each, label one MR on each. Neither shows the other's. Sign out of one; the other still works. Sign in to GitHub with its code.
- [ ] **Step 4:** Open one GitLab dataset's address under the other slug. Expected: not found.
- [ ] **Step 5:** Report what passed and failed before fixing anything.
